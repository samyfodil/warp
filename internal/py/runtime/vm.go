// Package runtime runs Python on the shared engine (docs/56 §7): the interpreter over the shared
// bytecode (core ops and Python ops) and the object model on the mem arena.
package runtime

import (
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"math/bits"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/unitcache"
	"github.com/samyfodil/warp/internal/value"
	shared "github.com/samyfodil/warp/internal/vm"
)

// PyError is a Python exception: one the runtime raised (Type and Msg, and Args when they are not
// just Msg), or a raised exception object (Exc) while it unwinds to a handler or the host.
type PyError struct {
	Type, Msg string
	Args      []Value
	Exc       Value
	// TB lists the frames the error has unwound since it was last caught, innermost first; Context
	// is the exception being handled where it was raised (docs/56 §7.38).
	TB      []tbEntry
	tb1     [1]tbEntry // TB's first entry, without a slice of its own
	Context Value
	reraise bool // a bare raise: the frame that re-raises is not recorded again
	depth   int  // the stack depth of the last frame recorded
	// attrName and attrObj are the name (and object) an AttributeError or NameError is about,
	// for its exception's name and obj once it is made.
	attrName string
	attrObj  Value
}

func (e *PyError) Error() string {
	if e.Msg == "" {
		return e.Type
	}
	return e.Type + ": " + e.Msg
}

func raise(typ, format string, a ...any) error {
	return &PyError{Type: typ, Msg: sprintf(format, a)}
}

// sprintf is fmt.Sprintf(format, a...) made without fmt where the format has only %s of strings,
// %d of ints and %%, as most messages raise makes do.
func sprintf(format string, a []any) string {
	var b strings.Builder
	b.Grow(len(format) + 16*len(a))
	next := 0
	for i := 0; i < len(format); i++ {
		c := format[i]
		if c != '%' {
			b.WriteByte(c)
			continue
		}
		if i++; i == len(format) {
			return fmt.Sprintf(format, a...)
		}
		switch verb := format[i]; {
		case verb == '%':
			b.WriteByte('%')
		case next == len(a):
			return fmt.Sprintf(format, a...)
		case verb == 's':
			s, ok := a[next].(string)
			if !ok {
				return fmt.Sprintf(format, a...)
			}
			b.WriteString(s)
			next++
		case verb == 'd':
			n, ok := a[next].(int)
			if !ok {
				return fmt.Sprintf(format, a...)
			}
			b.WriteString(strconv.Itoa(n))
			next++
		default:
			return fmt.Sprintf(format, a...)
		}
	}
	if next != len(a) {
		return fmt.Sprintf(format, a...)
	}
	return b.String()
}

// ErrInterrupted is returned when Interrupt stops a running program.
var ErrInterrupted = errors.New("py: interrupted")

type Options struct {
	MemCap   int
	MaxStack int
	Out      io.Writer
	GCStress bool      // collect at every call and back edge (tests: makes a missing root fail every time)
	Err      io.Writer // sys.stderr; discarded when nil
	// StartedUp, when set, runs once start-up (the import system, site) is done, before the program.
	StartedUp func()
	// GCStressFull makes every collection of GCStress a full one, over a start-up heap sealed as the
	// tenured prefix (tenure.go), with no generations in the arena. Without it the stress option's
	// collections are minor ones (younggen.go), of what was allocated since the last, but every
	// stressGenFullEvery-th, which is full.
	GCStressFull bool
	// GCStressVerify checks every collection rather than the stress option's sample: a minor one against
	// a full marking before its sweep (verifyMinor), and with GCStressFull the sealed prefix against the
	// marking (verifyBarriers). Without GCStress it checks the minor collections the heap's pressure
	// starts.
	GCStressVerify bool
	// IncrementalMarking marks a full collection's live objects in steps between the program's own,
	// leaving it a pause of a rescan, the counts' marks and the sweep (docs/83). Without generations
	// in the arena (GCStressFull) it does nothing.
	IncrementalMarking bool
	// MaxThreads bounds the live threads besides the main one (default 256): a thread's goroutine
	// stack is outside the arena and its budget (docs/56 §7.46).
	MaxThreads int
	// Host is the operating system the program reaches (docs/57); nil is hostos.None(), which grants
	// nothing.
	Host *hostos.Host
	// In is the program's standard input, descriptor 0; nil reads as empty.
	In io.Reader
	// Config is the start-up configuration CPython's command line and environment give.
	Config Config
	// NoAccelerators disables the native accelerator modules (_json, _heapq, _bisect, _operator,
	// _functools): CPython's pure-Python implementations run, as on an interpreter built without them.
	NoAccelerators bool
	// Rewarn, when set, compiles the program again with warn, at start-up: the compile-time warnings
	// of a program compiled before the runtime existed go through the warnings module, and one its
	// filters make an error fails the run with the SyntaxError it is.
	Rewarn func(warn func(category, msg string, lineno int) (bool, error)) error
	// Modules are the built-in modules an embedding adds, by name: each function fills its module's
	// namespace when the module is first imported.
	Modules map[string]func(mod Value) error
	// NativeEager links each function's baseline code at its first run, not once it is hot:
	// everything that runs, start-up included, runs native (the corpus gate's forced leg).
	NativeEager bool
	// CallStats counts why call instructions' code left calls to Go (Stats.CallHandoffs), at a cost
	// to every handoff: warp py -X jitstats.
	CallStats bool
	// NoNative keeps the program's functions on the interpreter. By default hot ones run on the
	// baseline tier JavaScript runs on (docs/75): the instructions with templates run as machine
	// code, the rest on the interpreter.
	NoNative bool
	// NoShapes turns instance hidden classes (docs/45) off: instances keep their attributes in
	// dictionaries, which attribute sites cache by dictionary epoch.
	NoShapes bool
	// UnitStore keeps the compiled code of the embedded standard library and the frozen modules
	// for later runs (nil: none, they are compiled once per process).
	UnitStore unitcache.Store
}

type Runtime struct {
	m         *mem.Memory
	art       *bytecode.Artifact
	constsRef mem.Ref // the resolved constant pool, a pinned TagConsts cell
	globals   mem.Ref
	opts      Options
	frames    []activeFrame
	hsFree    [][]handler // handler stacks no frame is using (takeHandlers)
	genLive   []genLive   // the generators running, innermost last
	Stats     Stats

	// quickNative is whether the exec running quickOps has machine code for its function.
	quickNative bool

	// roots holds values Go code keeps across a call back into Python (hold); each instruction and
	// each builtin call truncates it to where it started.
	roots []Value
	// cells are cells Go reads again after a call back into Python (keepCell), which no collection
	// frees meanwhile: a lookup that tells a table the call replaced by its ref must not find the new
	// one where the old one was. Per thread, as roots.
	cells []uint32
	// pend is what the frames errors unwound held when they were popped (keepUnwound), pendVals the
	// values, counted; pendNext the last snapshot id given. Per thread, as roots.
	pend     []pendLocals
	pendVals []Value
	pendNext uint64
	// zero is the zero table: objects whose count reached zero, for the next death point (rc.go).
	// Per thread, as roots, with the counts below it; zeroOrphans is what a thread that ended left
	// there, for the next thread to take the GIL.
	zero        []Value
	zeroOrphans []Value
	inDeaths    bool
	// finThread is the thread running a finalizer from a death point, whose own death points take
	// the zero table's entries from zeroFloor on: those below wait for the death point that runs it.
	finThread *pyThread
	zeroFloor int
	// zeroKept is how many objects the last death point left queued because something held them,
	// and zeroRoots the length of roots then: those are looked at again once a new object is queued,
	// a kept one reaches zero again (zeroDue) or roots has let go of something.
	zeroKept, zeroRoots int
	zeroDue             bool
	// heldBuf is heldRefs' buffer, kept from one death point to the next.
	heldBuf   []mem.Ref
	gcScratch gcScratch
	// keepBuf is deaths' buffer of the entries it keeps.
	keepBuf []Value
	// freeBuf is freeDead's buffer of the cells it frees; zzFreed is what it kept out of the free
	// list under zzFreeQuarantine.
	freeBuf []mem.Ref
	zzFreed map[mem.Ref]bool
	// sealedOwner is the sealed object that holds each sealed storage cell (tenureStartup).
	sealedOwner map[mem.Ref]mem.Ref
	// sealedWeak is the sealed cells of the lists that hold objects weakly (the finalizer and view
	// lists as tenureStartup found them): a list that grows later moves to a young cell.
	sealedWeak map[mem.Ref]bool
	// minorNext makes the next collection a minor one (younggen.go); uncounted is markRemembered's
	// buffer of the values a storage cell holds without a count.
	minorNext bool
	uncounted []Value
	// An incremental mark (incremental.go): incUnitPass is whether its final pause runs the unit
	// pass, incVerify checks every final pause (tests), and incMarks and incSteps count the marks
	// and their steps.
	incUnitPass, incVerify bool
	incMarks, incSteps     int
	// zzMarkCheck makes every marking step mark again without the tracer's kind rules and compare
	// (zzMarkDiff); zzMarkChecks counts the comparisons. Tests set it.
	zzMarkCheck  bool
	zzMarkChecks int

	emptyTup Value
	heldSet  map[mem.Ref]bool
	// dying is the object deaths is releasing the children of; releaseVisit and decRefVisit are the
	// visitors deaths and releaseCell walk children with, made once rather than a closure a call.
	dying                     mem.Ref
	releaseVisit, decRefVisit func(value.Value)
	// modules holds each module imported so far; strIndex maps a name to its Strings index.
	modules  map[string]Value
	strIndex map[string]int
	// sysModules is sys.modules' dict, made when sys is imported; each import enters itself there.
	sysModules mem.Ref
	// gcDisabled is gc.disable()'s state: a collection the heap asks for (autoGC) then frees only
	// what died by count, and cycles wait for gc.collect(). gcAuto marks such a collection running;
	// gcFound is how many unreachable objects the last one found (gc.collect's result).
	gcDisabled, gcAuto bool
	gcFound            int
	gcs                gcState
	groupFree          []*groupMaps      // killGroup's maps, kept for the next group
	finDue             []mem.Ref         // unreachableFinalizers' scratch
	srePats            map[int64]*srePat // decoded patterns, by serial (srePattern)
	sreSerial          int64             // the last pattern's serial
	sreRuns            []*sreRun         // engine runs kept for the next match
	sreMs              []*sreM           // matches read in place, kept for the next (sreMatch)
	// collecting is set while a collection runs: Python code its cycle collector runs collects
	// nothing more until it ends. gcBusy is CPython's collecting: set from a collection's first
	// callback to its last.
	collecting, gcBusy bool
	// weakHead is the first cell of the weak list (docs/56 §7.45); weakDue is set when a collection
	// cleared a reference whose callback has not run.
	weakHead uint32
	weakDue  bool
	// weakOf lists, per referent, the weak references made to it: what its death by count clears.
	weakOf map[mem.Ref][]uint32
	// weakPending are the references deaths cleared, newest first, for weakCallbacks, which hold them.
	weakPending []uint32
	// weakBasic holds each object's basic reference and basic proxy, the ones without a callback
	// that ref() and proxy() give back again (weakproxy.go).
	weakBasic map[weakKey]uint32
	// atexit holds atexit.register's callbacks in order, nil where unregister removed one
	// (atexitmod.go).
	atexit []*atexitCB
	// tz is the program's local zone (timemod.go), read from its TZ at first use and by tzset.
	tz *time.Location
	// ucrtTZ is the C runtime's zone on a Windows host, set once as _tzset sets it.
	ucrtTZ *ucrtZone
	// csvDialects is _csv's dialect registry, csvFieldLimit its field size limit (csvmod.go).
	csvDialects   Value
	csvFieldLimit int64
	// sig is the program's signal state, made at first use; sigPending its pending signals (bit
	// sig-1), sigInterrupt those tripped without a system signal (_thread.interrupt_main),
	// sigTripped set while any unblocked one waits for a safe point, sigWake woken for a waiting
	// thread, sigArrive closed when any signal becomes pending (sigArrival), sigRan counting the
	// handlers run, sigAwaited those the main thread's sigwait takes, sigMu guarding the mask and
	// sigArrive (signalmod.go).
	sig          *sigState
	sigPending   atomic.Uint64
	sigInterrupt atomic.Uint64
	sigTripped   atomic.Bool
	sigWake      chan struct{}
	sigArrive    chan struct{}
	sigRan       uint64
	sigAwaited   uint64
	sigMu        sync.Mutex
	// sigHook, when a test sets it, runs inside pause and Signal, at the point it names.
	sigHook func(at string)
	// sigFatal are the signals whose arrival ends the process at once, as the system's default
	// action would: SIG_DFL with a terminating default, not blocked (SignalFatal).
	sigFatal atomic.Uint64
	// sigCaught are the signals whose handler is the program's, which a trip writes to the wakeup
	// descriptor for.
	sigCaught atomic.Uint64
	// locales are _locale's categories, textDomain gettext's (localemod.go).
	locales    []string
	textDomain string
	// structCache is _struct's cache of parsed formats.
	structCache map[string]*structFormat
	// noNewClasses are the native classes without a tp_new, which a call cannot instantiate.
	noNewClasses map[Value]bool
	// ctors is each class's ctorInfo, made at its first call; instKeys the interned keys of an
	// instance's leading entries (newInstance).
	ctors    map[mem.Ref]*ctorInfo
	instKeys [2]uint32
	// excKeys are the interned keys of an exception's private fields (excFieldNames).
	excKeys [excFields]uint32
	// nameErrKey is the interned key of an AttributeError's or NameError's name fields (pkNameError).
	nameErrKey uint32
	// lazyTBs are the lazy tracebacks (lazytb.go), lazyFree their unused indexes.
	lazyTBs  []lazyTB
	lazyFree []int
	// kwMaps are the keyword maps keyword builtins are done with (takeKwMap).
	kwMaps []map[string]Value
	// names caches the text of short strings by ref (nameString).
	names [256]struct {
		ref mem.Ref
		s   string
	}
	// hostStrs are the texts of the short strs StrOf read last, by content.
	hostStrs [hostStrSlots]string
	// warnState is _warnings' state (warningsmod.go); warnVersion its filters version.
	warnState   [wsFields]Value
	warnVersion int64
	// mcache is the method cache (lookup); plans the megamorphic attribute sites' (attrByPlan).
	mcache *[mcacheSize]mcacheEntry
	plans  *[mcacheSize]attrPlan
	// mega is the megamorphic cache (megacache.go), its cell 0 before it is made.
	mega icSites
	// dictOwn is dict's own special method of each subscript kind (fillSubscr), once looked up.
	dictOwn [subscrKinds]Value
	// planNames counts the attribute plan table's (attrplans.go) entries that hold each name's cell,
	// pinned while one does.
	planNames map[mem.Ref]int
	// finalClasses are the native classes CPython does not let a class derive from, with the type
	// names its error gives.
	finalClasses map[Value]string
	// nativeModules are the native classes' modules, which type_module reads from tp_name: a class
	// whose dict holds a __module__ getset (TypeAliasType) still has its module.
	nativeModules map[Value]string
	// threadLocals are weak references to every _thread._local instance, whose dicts a thread that ends
	// leaves behind (threadlocal.go).
	threadLocals []Value
	// tbClasses are the traceback, frame and code classes, made at first use (docs/56 §7.38).
	tbClasses [3]Value
	// slotsKey is the interned name of the private entry holding an instance's slot record, 0 until
	// first made.
	slotsKey uint32
	// heap is the shared arena code over m, tracer its tracer (docs/56 §7.44).
	heap   heap.Heap
	tracer heap.Tracer
	// extraGlobals is the dict of globals set through globals() under names the code never names.
	extraGlobals mem.Ref
	// mainGone holds the __main__ attributes a program deleted that no global slot holds.
	mainGone map[string]bool
	// pyModules maps a compiled-in Python module's name to its index, pyModuleFunc each index to
	// its module function (docs/56 §7.25).
	pyModules    map[string]int
	pyModuleFunc []int
	// codeObjs holds each function's code object once made.
	codeObjs map[int]Value
	// builtinsMod is the builtins module once imported, builtinsDict its dict, which global lookups
	// then read (docs/56 §7.56).
	builtinsMod  Value
	builtinsDict mem.Ref
	// emptyBytes is the one empty bytes object, as CPython has it.
	emptyBytes Value
	// makingNative is set while goClassBases makes a native class, which type_new's layout skips.
	makingNative bool
	// hashK0 and hashK1 key str and bytes hashing (initHashSecret), expatSalt pyexpat's parsers;
	// hashBuf is strHash's scratch.
	hashK0, hashK1 uint64
	expatSalt      uint64
	hashBuf        []byte
	// nameKeys is nameKey's memo of interned keys.
	nameKeys [1 << nameKeyBits]nameKeySlot
	// units are the compiled code: the program's artifact first, then each compiled at run time
	// (docs/56 §7.57).
	units     []*codeUnit
	unitCache map[unitKey]*codeUnit
	// lastExec is the unit compile() last compiled in exec mode from each file, and its spec:
	// importlib's SourceLoader.get_code caches that unit's .pyc (stubPyc).
	lastExec map[string]execUnit
	// unitAt is the unit of each function index past the program's (unitOf).
	unitAt []*codeUnit
	// attrEpoch is the class epoch (classChanged), clsMetaKey the key of a class cell's first entry
	// (isClassCell), 0 until a class exists.
	attrEpoch  uint32
	clsMetaKey uint32
	// dictEpoch moves on when a dict an attribute cache watches gains an entry (watchDict);
	// nextVersion is the last class version tag given (assignVersion).
	dictEpoch   uint32
	nextVersion uint32
	// epochCell mirrors dictEpoch in the arena for native code (epochWord); 0 until a link needs it.
	epochCell mem.Ref
	// unitsAtPass is how many units there were after the last pass that dropped unreferenced ones.
	unitsAtPass int
	// srcModules are the modules imported from source at run time, by name; initializing names the
	// modules whose body is running.
	srcModules   map[string]srcModule
	initializing map[string]bool
	// mainPath is the program's file name as its code objects carry it (mainFile).
	mainPath string
	// cacheInfo is functools' CacheInfo named tuple class, made at first use.
	cacheInfo Value
	// Threads (docs/56 §7.46): the GIL holder, every live thread by ident, and lock waiters by the
	// lock's cell. finalize is closed when the main thread finishes; exited is signalled as each
	// other thread ends.
	gil        gil
	cur        *pyThread
	mainThread *pyThread
	threads    map[int64]*pyThread
	// jumpHS are the handler stacks of the activations a trace function jumped (activeFrame.jumping),
	// by stack entry.
	jumpHS map[int][]handler
	// cpuClock is set once a thread's CPU time was read (threadTime): only from then on does a take
	// of the GIL note when (pyThread.since), and its release add what the holder ran (cpu), as
	// thread_time's reference point is undefined.
	cpuClock   bool
	nextIdent  int64
	stackSize  int
	parked     map[mem.Ref][]chan struct{}
	finalizing bool
	finalize   chan struct{}
	exited     chan struct{}
	// agFinList lists the async generators with a finalizer (an elements cell, not traced); agDue
	// holds those a collection resurrected until their finalizers run (docs/56 §7.47).
	agFinList weakList
	agDue     []Value
	// delFinList lists the instances whose class defines __del__, as agFinList does async
	// generators; delDue holds those a collection resurrected until their __del__ runs.
	delFinList weakList
	delDue     []Value
	// structSeqs are the struct sequence types made so far, by module.name; structSeqNames the names
	// each one's repr shows and structSeqExtra its named-only fields, by class.
	structSeqs     map[string]Value
	structSeqNames map[uint64][]string
	structSeqExtra map[uint64][]string
	// typeDescCache holds the descriptors and plain values of builtin types' dicts made so far, so
	// each keeps its identity (typedesc.go).
	typeDescCache map[typeKey]Value
	// subclasses holds weak references to each class's direct subclasses, by the base's identity,
	// in creation order (type.__subclasses__); an entry does not hold its base.
	subclasses map[Value][]Value
	// recLimit is sys.setrecursionlimit's (0 for the default); strDigits sys.set_int_max_str_digits's;
	// coroOriginDepth sys.set_coroutine_origin_tracking_depth's; dlopenFlags sys.setdlopenflags's.
	recLimit        int
	strDigits       int
	strDigitsSet    bool
	coroOriginDepth int
	dlopenFlags     int
	dlopenSet       bool
	// runErr is the exception a run ended with, kept alive for the embedder (ExitCode reads it) while
	// the end of the run calls back into Python.
	runErr *PyError
	// flying are the exceptions Go code holds, uncounted, while code runs: across a death point
	// (deathPointWith) and while caught makes one. Every thread's: they interleave.
	flying []flight
	// tracers counts the threads with a trace or profile function: while it is not zero the
	// interpreter sends events (tracing.go).
	tracers int
	// opcodeTraceSet records that a frame's f_trace_opcodes was ever set, as the interpreter's
	// f_opcode_trace_set; opcodeArmed that the last sys.settrace saw it, which "opcode" events need.
	opcodeTraceSet, opcodeArmed bool
	// jumpCodes holds, per function, what setting a frame's f_lineno reads (jump.go).
	jumpCodes map[int]*jumpCode
	// abcInvalidation is _abc's abc_invalidation_counter, which each registration bumps; abcData
	// its _abc_data type, which the module's state holds, not its namespace.
	abcInvalidation int64
	abcData         Value
	// cwd is the program's working directory, read from the host at first use; fds its descriptors,
	// every one below fdLow in use.
	cwd string
	// driveDirs is each drive's working directory on Windows, where the program changed to one.
	driveDirs map[string]string
	fds       map[int]*pyFD
	fdLow     int
	// strTexts are the code points of the last long non-ASCII strings strTextOf decoded, each kept
	// with its string (collect marks both).
	strTexts [4]strText
	// specClass is the class specInitializing found its instances answer _initializing from their
	// own namespace, as of class epoch specEpoch.
	specClass   Value
	specEpoch   uint32
	strTextNext int
	// host is the host with the standard library mounted (hostOS).
	host *hostos.Host
	// plat is the host's platform (platform), once asked.
	plat string
	// lineIndex is each source's line starts (lineStarts), by its text.
	lineIndex map[*byte][]int
	// failedSpawns are the pids fork_exec gave children whose exec failed (posixsubprocess.go);
	// pumps copy a child's output into a program stream that is no host file.
	failedSpawns map[int]bool
	pumps        sync.WaitGroup
	// hostClasses are the native classes made on first use (posix's, SimpleNamespace), by name.
	hostClasses map[string]Value
	// pins are the values an embedding holds (embed.go), pinFree their free slots; hostFuncs the Go
	// functions it gave the program, by the slot their bound tuple holds, hostFuncFree their free slots.
	pins         []Value
	pinFree      []int
	hostFuncs    []hostFunc
	hostFuncFree []int
	// entrySP is the main thread's stack top with no call under way, where unwindIdle puts it back.
	entrySP mem.Ref
	// xmlParsers are the Go side of pyexpat's parsers, by the id their records hold
	// (pyexpatmod.go); xmlParserID numbers them.
	xmlParsers  map[int]*xmlParser
	xmlParserID int
	// hostHeld are the objects that hold a host resource (a winreg PyHKEY's handle, a _winapi
	// Overlapped's operation), each with what lets it go when the object dies (hostheld.go).
	hostHeld map[mem.Ref]hostResource
	// winLastError is the system error code the last _winapi call set, its GetLastError.
	winLastError uint32
	// crtLastErrno is the errno the program's C runtime calls last set on Windows: a failure that
	// sets none reports it, as CPython reads errno.
	crtLastErrno int64
	// newOwners maps a native class's __new__ to the class, its __self__.
	newOwners map[uint64]Value
	// sockTimeout is _socket's default timeout in nanoseconds, when sockTimeoutSet.
	sockTimeout    int64
	sockTimeoutSet bool
	// reprActive holds the namespaces whose repr is being made, for the recursive ones.
	reprActive map[Value]bool
	// importLock is _imp's re-entrant import lock: the thread holding it, how deep, and a channel
	// closed when it is let go. multiInterpCheck is _override_multi_interp_extensions_check's setting.
	importLockOwner  *pyThread
	importLockLevel  int
	importLockFree   chan struct{}
	multiInterpCheck int64
	// importlibReady is set once the import bootstrap ran: modules get importlib's specs from then on.
	importlibReady bool
	// foundSpecs are the specs sys.meta_path gave the modules being loaded natively, which
	// specModule uses instead of finding them again.
	foundSpecs map[string]Value
	// auditHooks are sys.addaudithook's hooks, in the order added.
	auditHooks []Value
	// codecSearch are the codec search functions, codecCache what they found by normalized name,
	// errorHandlers the error handlers codecs.register_error added (docs/56 §7.51).
	codecSearch   []Value
	codecCache    map[string]Value
	errorHandlers map[string]Value
	// viewList lists the memoryviews of bytearrays (an elements cell, not traced), so a collection
	// can stop counting the exports of those the program dropped.
	viewList mem.Ref
	// unbound is the units' unbound globals table, of unboundLen slots (bindUnbound).
	unbound    mem.Ref
	unboundLen uint32
	// linker links the functions the runtime runs on the baseline tier; ptab is the Python function
	// table call templates enter callees through (publishNative), natChain materialize's scratch.
	linker   nativeLinker
	ptab     shared.Native
	natChain []natFrame
	// hook is the host call hook of runNative's entries (HostExit). hostDone is set when HostExit or
	// GoCall made a call the code cannot go on past, hostErr what it raised. goCallee names the
	// runtime in its arena's header, for the host calls machine code makes in place (GoCall).
	hook     load.HostHook
	hostDone bool
	hostErr  error
	goCallee jitcore.GoCalleeHolder
	// goCode is the code callIn enters (goEntryCode), its way of n arguments at goOffs[n]: none
	// without the native tier or under GC stress.
	goCode *load.CompiledFn
	goOffs []int
	// goGenOff is the way genIn enters, a generator's step (-1: none).
	goGenOff int
	// defaultCells holds the pinned cell of each published function's positional defaults
	// (linkDefaults); ownDefaults marks the functions an object of which has held defaults of its own.
	defaultCells map[int]mem.Ref
	ownDefaults  map[int]bool
}

// activeFrame is one live call.
type activeFrame struct {
	frame mem.Ref
	fi    int
	// inGen is a parked generator level running in its generator's own registers, which the
	// generator holds.
	inGen bool
	pc    int // the instruction running, or the call a callee runs for
	// globals is the frame's globals dict, 0 for the program's slot table (docs/56 §7.56); locals is
	// the mapping a module body exec runs reads and binds names in first, when it is not globals
	// (docs/56 §7.57).
	globals mem.Ref
	locals  Value
	// builtins is what a name the globals lack reads: the function's captured builtins, or the
	// namespace's for a body run against one; 0 is the builtins module's (docs/56 §7.96).
	builtins mem.Ref
	// flocals is the dict locals() returns in a function frame, made at its first call.
	flocals mem.Ref
	// fobj is the frame object, made at its first use and kept for the activation's life; while
	// tracing, traceEntered marks the activation's "call" event done, lastPC is the instruction it
	// ran last, lastLine the last line it ran and runPC where its run of that line began
	// (tracing.go). jumping asks it to continue at jumpPC with the handlers Runtime.jumpHS keeps for
	// it, which a trace function set f_lineno for (jump.go). The record holds no Go pointer, so that
	// a push writes it with plain stores.
	fobj         Value
	traceEntered bool
	lastPC       int
	lastLine     int
	runPC        int
	jumping      bool
	// handlerFrom is the instruction that entered the last handler this activation ran, which a
	// cleanup handler's re-raise leaves the frame at (CPython's lasti, RERAISE's oparg).
	handlerFrom int32
	jumpPC      int
	// lazyTB counts the lazy tracebacks (lazytb.go) waiting on this activation.
	lazyTB int
}

type Stats struct {
	Collections int
	// MinorCollections is how many of the collections were minor ones (younggen.go), Verified how many
	// of them the stress option checked against a full marking (verifyMinor, verifyBarriers), and
	// Remembered how many old cells they traced again for what was stored into them.
	MinorCollections, Verified, Remembered int
	// NativeRuns counts runNative's invocations (docs/75), Linked the functions given some;
	// Handoffs the exits that hand an instruction to Go, Materialized the frames call templates
	// pushed that an exit gave records (materializeFrames), CallsDone the calls Go finished after a
	// return in machine code.
	NativeRuns, Linked, Handoffs, Materialized, CallsDone int
	// Resumed counts the handoffs whose instruction Go finished (quickStep) and the code went on
	// after, in frames a call template pushed without giving the frames records, Owed the owed exits: instructions whose machine
	// code left Go the references they let go of.
	Resumed, Owed int
	// Entries counts the entries into machine code (runNative's NativeRuns counts its invocations,
	// each of which may enter the code many times), QuickStepped the handoffs quickStep finished that
	// exec went on after, Dispatched the instructions exec's loop ran itself (its switch and
	// quickOps), DispatchedNative those of functions with machine code.
	Entries, QuickStepped, Dispatched, DispatchedNative int
	// Returned counts the returns of activations Go entered that their machine code left to Go.
	Returned int
	// GoEntered counts Go's calls of functions whose code ran from the Go entry's (callIn).
	GoEntered int
	// HandlerSyncs counts the exits from code with try blocks after which exec took the handler stack
	// from the code's map, the exit's stack not the entry's.
	HandlerSyncs int
	// CallHandoffs counts the call instructions' handoffs by why their template left the call to Go
	// (CallBuiltin...).
	CallHandoffs [NumCallReasons]int
	// OpHandoffs counts the handoffs of instructions other than calls by op, an attribute instruction's by its cache entry.
	OpHandoffs map[string]int
	// OwedExits counts the owed exits by op, the old value's kind and the deaths' kinds (noteOwed).
	OwedExits map[string]int
	// KernelDeclines counts the calls a builtin's kernel declined, by its kernel table index
	// (nativebuiltins.go).
	KernelDeclines map[int]int
	// BuiltinHandoffs counts the calls of builtins with no kernel handed to Go, by the builtin's name.
	BuiltinHandoffs map[string]int
	// MathWhole counts the calls a math function's kernel left whole to its Go body (CallMath), by
	// the function.
	MathWhole [coreout.NumMath]int
}

// New loads a Python artifact.
func New(art *bytecode.Artifact, opts Options) (*Runtime, error) {
	registered()
	if art.Lang != bytecode.LangPy {
		return nil, fmt.Errorf("py: a %v artifact", art.Lang)
	}
	ensureTypeDescs()
	applyBuiltinSigs()
	if opts.MemCap == 0 {
		opts.MemCap = 1 << 30
	}
	// site needs a working directory, which hostos.None() refuses: a run without a host has -S
	// (docs/57).
	if opts.Host == nil {
		opts.Config.Flags.NoSite = 1
	}
	if opts.MaxStack == 0 {
		// Small beside the heap: mem triggers a collection at 3/4 of the cap, which the heap must be
		// able to reach.
		opts.MaxStack = min(8<<20, opts.MemCap/16)
	}
	if opts.MaxStack >= opts.MemCap {
		return nil, fmt.Errorf("py: a %d-byte stack does not fit a %d-byte memory cap", opts.MaxStack, opts.MemCap)
	}
	if err := mem.CheckSizes(opts.MemCap, opts.MaxStack); err != nil {
		return nil, fmt.Errorf("py: %w", err)
	}
	if opts.MaxThreads == 0 {
		opts.MaxThreads = 256
	}
	// A writer that is no host file may be written by a pump goroutine as well as the program
	// (a child's output, posixsubprocess.go): one lock serves both, which may be the same writer.
	var stdMu sync.Mutex
	if _, ok := opts.Out.(*os.File); opts.Out != nil && !ok {
		opts.Out = &lockedWriter{mu: &stdMu, w: opts.Out}
	}
	if _, ok := opts.Err.(*os.File); opts.Err != nil && !ok {
		opts.Err = &lockedWriter{mu: &stdMu, w: opts.Err}
	}
	opts.NoNative = opts.NoNative || noNativeTier
	opts.NoShapes = opts.NoShapes || noShapesTier
	r := &Runtime{m: mem.New(opts.MemCap, opts.MaxStack), art: art, opts: opts, modules: map[string]Value{},
		csvFieldLimit: 128 * 1024, sigWake: make(chan struct{}, 1), attrEpoch: 1, dictEpoch: 1}
	r.hook.Handler = r
	r.goGenOff = -1
	if !opts.NoNative && !opts.GCStress {
		r.goCode, r.goOffs = goEntryCode()
		if n := len(r.goOffs); n > 0 {
			r.goOffs, r.goGenOff = r.goOffs[:n-1], r.goOffs[n-1]
		}
	}
	r.m.SetCellPrefix() // the reference count's word (docs/65)
	if !opts.GCStress || !opts.GCStressFull {
		r.m.SetGenerational(true)
		r.m.SetIncremental(opts.IncrementalMarking || incForTest)
		r.incVerify = incVerifyForTest
		if incVerifyForTest {
			r.m.SetSweepPoison(true)
		}
	}
	r.m.SetGCStress(opts.GCStress) // the back edges' attention word carries the stress option
	r.gcs.threshold = [3]int{700, 10, 10}
	r.m.SetBirthTags(youngTags)
	r.armYoung()
	r.heap.Mem = r.m
	r.heap.Count = func(old, v value.Value) { r.recount(old, v) }
	r.initHashSecret()
	r.sigs()
	r.tracer.H = &r.heap
	r.tracer.Hook = func(tag uint8, ref uint32) {
		if tag == value.TagGenerator {
			r.markGen(ref)
		}
	}
	r.tracer.WeakInternal = func(obj uint32) bool { return r.isDictView(mem.Ref(obj)) }
	setKindRules(&r.tracer)
	r.pyModules = map[string]int{}
	for fi, pf := range art.PyFuncs {
		if pf.Module != "" {
			r.pyModules[pf.Module] = len(r.pyModuleFunc)
			r.pyModuleFunc = append(r.pyModuleFunc, fi)
		}
	}
	// Machine code makes tuples and iterators, logging their births (mem.SetBirthLog).
	if err := r.m.SetBirthLog(value.TagHandlers); err != nil {
		return nil, err
	}
	gc, err := r.heap.NewStorage(uint32(len(art.Strings)), uint32(len(art.Strings)), value.ElemFmtHoley)
	if err != nil {
		return nil, err
	}
	g := mem.Ref(gc)
	r.m.Pin(g)
	r.globals = g
	if err := r.initBuiltinKernels(); err != nil {
		return nil, err
	}
	for i := range art.Strings {
		r.setGlobalAt(i, Value{})
	}
	r.initThreads()
	u := &codeUnit{art: art, calls: fnCalls(art)}
	r.units = []*codeUnit{u}
	if err := r.resolvePool(u); err != nil {
		return nil, err
	}
	r.constsRef = u.consts
	r.dropRoots(0)
	return r, nil
}

// Run executes the module body. When it ends normally or with a Python exception, it reports that
// exception on Options.Err, joins the non-daemon threads and runs the atexit handlers, in CPython's
// order; the exception is also returned. The run's other threads end before Run returns.
func (r *Runtime) Run() error {
	if err := r.startUp(); err != nil {
		return err
	}
	if rewarn := r.opts.Rewarn; rewarn != nil {
		if err := rewarn(r.parseOptions(r.mainFile()).Warn); err != nil {
			return r.finish(r.syntaxErr(err, r.mainFile(), r.art.Source, false))
		}
	}
	main, err := r.newFunction(0, 0)
	if err != nil {
		return err
	}
	_, err = r.call(main, nil)
	// A file or standard input runs through pyrun_simple_file, which flushes the streams before it
	// reports the exception; a -c program does not. A stream's flush can run code, where the
	// exception, which nothing counts, stays alive.
	if r.mainFile() != "<string>" {
		pe := r.fly(err)
		r.flushIO()
		r.landed(pe)
	}
	if err == nil || r.opts.Config.Flags.Inspect == 0 {
		return r.finish(err)
	}
	// -i: the uncaught exception is reported, then the REPL runs in what the program left.
	if pe, ok := err.(*PyError); ok && pe.Type != "SystemExit" {
		r.reportUncaught(pe)
		return r.finish(r.interact())
	}
	return r.finish(err)
}

// flushIO is flush_io: sys.stderr, then sys.stdout, flushed, what that raises ignored.
func (r *Runtime) flushIO() {
	for _, name := range []string{"stderr", "stdout"} {
		if f, err := r.sysStream(name); err == nil && f.Kind != model.KNone {
			r.callMethod(f, "flush")
		}
	}
}

// RunModule runs module name as __main__, as `python -m name` does: runpy._run_module_as_main finds
// and runs it in the __main__ module the program began with, with sys.argv[0] its file.
func (r *Runtime) RunModule(name string) error {
	if err := r.startUp(); err != nil {
		return err
	}
	runpy, err := r.importModule("runpy")
	if err != nil {
		return r.finish(err)
	}
	fn, err := r.getAttr(runpy, "_run_module_as_main")
	if err != nil {
		return r.finish(err)
	}
	n, err := r.newStr(name)
	if err != nil {
		return r.finish(err)
	}
	_, err = r.call(fn, []Value{n, Bool(true)})
	if err == nil && r.opts.Config.Flags.Inspect != 0 {
		err = r.interact()
	}
	return r.finish(err)
}

// Interact runs the interactive interpreter on Options.In, as `python` with no program does.
func (r *Runtime) Interact() error {
	if err := r.startUp(); err != nil {
		return err
	}
	return r.finish(r.interact())
}

// startUp does CPython's start-up before the program: the import system, then site unless -S.
func (r *Runtime) startUp() error {
	r.mainFile() // fixed before the program can change directory
	if err := r.preliminaryStderr(); err != nil {
		return r.fatalStartUp("_PySys_Create: can't initialize sys module", err)
	}
	if err := r.bootstrapImport(); err != nil {
		return r.fatalStartUp("_PyImport_InitCore: failed to initialize importlib", err)
	}
	// The codec registry, then the standard streams, as init_interp_main does.
	if _, err := r.importModule("encodings"); err != nil {
		return r.fatalStartUp("init_fs_encoding: failed to get the Python codec of the filesystem encoding", err)
	}
	if err := r.initStdio(); err != nil {
		return r.fatalStartUp("init_sys_streams: can't initialize sys standard streams", err)
	}
	if r.opts.Config.Flags.NoSite == 0 {
		if _, err := r.importModule("site"); err != nil {
			if pe, ok := err.(*PyError); ok {
				r.reportUncaught(pe)
			}
			return err
		}
	}
	if p, ok := r.pathZero(); ok {
		sys, err := r.importModule("sys")
		if err != nil {
			return err
		}
		path, err := r.getAttr(sys, "path")
		if err != nil {
			return err
		}
		s, err := r.newStr(p)
		if err != nil {
			return err
		}
		if _, err := r.callMethod(path, "insert", Int(0), s); err != nil {
			return err
		}
	}
	r.tenureStartup()
	if f := r.opts.StartedUp; f != nil {
		r.opts.StartedUp = nil
		f()
	}
	return nil
}

// fatalStartUp reports a start-up step that failed as Py_ExitStatusException does, on the C
// stderr: the step and its error, then the exception.
func (r *Runtime) fatalStartUp(msg string, err error) error {
	if r.opts.Err != nil {
		fmt.Fprint(r.opts.Err, "Fatal Python error: "+msg+"\n"+r.FormatException(err))
	}
	return err
}

// finish ends a run as CPython's Py_RunMain does: the uncaught exception reported, the non-daemon
// threads joined, the atexit handlers run.
func (r *Runtime) finish(err error) error {
	if pe, ok := err.(*PyError); ok {
		r.runErr = pe
		if pe.Msg == "" && (pe.Args != nil || pe.Exc.Kind == model.KExc) {
			// The embedder's message is the exception's str(), made only now as CPython makes it.
			v := pe.Exc
			if v.Kind != model.KExc {
				v, _ = r.excOf(pe)
			}
			if v.Kind == model.KExc {
				pe.Msg = r.excMessage(v)
			}
		}
	}
	defer r.finishThreads()
	if _, isPy := err.(*PyError); err != nil && !isPy {
		return err
	}
	if pe, ok := err.(*PyError); ok {
		r.reportUncaught(pe)
	}
	if m, ok := r.modules["threading"]; ok {
		if fn, ok := r.dictGetStr(r.moduleDict(m), "_shutdown"); ok {
			if _, xerr := r.call(fn, nil); xerr != nil {
				if _, isPy := xerr.(*PyError); !isPy {
					return xerr
				}
				r.unraisable(fn, xerr)
			}
		}
	}
	if xerr := r.atexitCallFuncs(); xerr != nil {
		return xerr
	}
	r.beginFinalizing()
	r.flushStdio()
	r.pumps.Wait()
	r.finalizeAll()
	return err
}

// Interrupt stops the running program at its next back edge or call, from any goroutine.
func (r *Runtime) Interrupt() { r.m.RequestInterrupt() }

func slotOff(frame mem.Ref, i int) mem.Ref {
	return frame + mem.FrameHeaderSize + mem.Ref(i*mem.SlotSize)
}

func (r *Runtime) get(frame mem.Ref, i int) Value { return value.FromPair(r.m.FrameSlot(frame, i)) }

// regs is the frame's first n registers, read and written in place. It is valid until the arena next
// allocates; letting go of a reference (decRef) does not allocate.
func (r *Runtime) regs(frame mem.Ref, n int) []Value {
	if n <= 0 {
		return nil
	}
	w := r.m.WindowSlots(frame, n)
	return unsafe.Slice((*Value)(unsafe.Pointer(&w[0])), n)
}
func (r *Runtime) set(frame mem.Ref, i int, v Value) {
	p := r.slotPtr(slotOff(frame, i))
	old := *p
	*p = v
	if mayCount(v.Kind) {
		r.incRef(v)
	}
	if mayCount(old.Kind) {
		r.decRef(old)
	}
}

// liveRegs is how many of function fi's registers can hold a live value while instruction pc runs
// (PyFunc.LiveRegs); the rest are dead temporaries, not roots.
func (r *Runtime) liveRegs(fi, pc int) int {
	n := int(r.fn(fi).NumRegs)
	if lr := r.pyFunc(fi).LiveRegs; pc < len(lr) {
		n = min(n, int(lr[pc]))
	}
	return n
}

// clearRegs unbinds n registers from i: a call's argument region once the call returned, which the
// compiler allocates as temporaries no later instruction reads, so the collector does not keep what
// they held alive (docs/56 §7.45).
func (r *Runtime) clearRegs(frame mem.Ref, i, n int) {
	for j, regs := 0, r.regs(frame, i+n); j < n; j++ {
		old := regs[i+j]
		regs[i+j] = Value{}
		if mayCount(old.Kind) {
			r.decRef(old)
		}
	}
}

// call is callee(*args). args is only read: a Python function's call copies them into its frame
// and any other callee is given a copy, so a caller's slice can stay on its own stack.
func (r *Runtime) call(callee Value, args []Value) (Value, error) {
	switch {
	case callee.Kind == value.KindFunction:
		if err := r.callPoint(); err != nil {
			return Value{}, err
		}
		return r.callFunc(callee, args, nil, nil)
	case callee.Kind == model.KMeth && r.methFunc(callee).Kind == value.KindFunction:
		if err := r.callPoint(); err != nil {
			return Value{}, err
		}
		var buf [4]Value
		return r.callFunc(r.methFunc(callee), append(append(buf[:0], r.methSelf(callee)), args...), nil, nil)
	}
	// The callee gets its own window of the thread's argument stack, a full slice that an append
	// copies out of.
	t := r.cur
	if t == nil {
		return r.callObject(callee, slices.Clone(args))
	}
	base := len(t.args)
	t.args = append(t.args, args...)
	v, err := r.callObject(callee, t.args[base:len(t.args):len(t.args)])
	t.args = t.args[:base]
	return v, err
}

// callRegs calls callee, not a function, with registers first to first+n of frame, stack entry top.
func (r *Runtime) callRegs(top int, callee Value, frame mem.Ref, first, n int) (Value, error) {
	if callee.Kind == model.KBuiltin && r.tracers == 0 && r.cur != nil {
		return r.callBuiltinRegs(callee.Payload, frame, first, n)
	}
	// call copies what it keeps: the arguments are read from this array.
	var buf [8]Value
	args := buf[:0]
	if n > len(buf) {
		args = make([]Value, 0, n)
	}
	for i := range n {
		args = append(args, r.get(frame, first+i))
	}
	if r.tracers != 0 && callee.Kind == model.KBuiltin {
		held := slices.Clone(args)
		return r.profileC(top, callee, func() (Value, error) { return r.call(callee, held) })
	}
	return r.call(callee, args)
}

// callKwRegs is a call with keywords of the callee in register b of frame: its npos positional
// arguments follow it from first on (the first is skipped when a method call left it unbound),
// then the nkw keyword values and their names. A Python function's call reads them into arrays on
// the stack; any other callee may keep them and takes slices.
func (r *Runtime) callKwRegs(top int, frame mem.Ref, b, first, npos, nkw int) (Value, error) {
	callee := r.get(frame, b)
	n := b + 1 + npos - first
	var pbuf, kbuf [8]Value
	var nbuf [8]string
	if callee.Kind == value.KindFunction && n <= len(pbuf) && nkw <= len(kbuf) {
		pos, kwv, kwn := pbuf[:n], kbuf[:nkw], nbuf[:nkw]
		r.kwArgs(frame, b, first, npos, pos, kwv, kwn)
		if r.m.InterruptRequested() {
			return Value{}, ErrInterrupted
		}
		return r.callFunc(callee, pos, kwn, kwv)
	}
	if callee.Kind == model.KBuiltin && r.tracers == 0 && r.cur != nil && builtins[callee.Payload].kw != nil {
		return r.callBuiltinKwRegs(callee.Payload, frame, b, first, npos, nkw)
	}
	pos, kwv, kwn := make([]Value, n), make([]Value, nkw), make([]string, nkw)
	r.kwArgs(frame, b, first, npos, pos, kwv, kwn)
	if r.tracers != 0 && callee.Kind == model.KBuiltin {
		return r.profileC(top, callee, func() (Value, error) { return r.callKw(callee, pos, kwn, kwv) })
	}
	return r.callKw(callee, pos, kwn, kwv)
}

// kwArgs reads a keyword call's arguments from frame's registers (see callKwRegs).
func (r *Runtime) kwArgs(frame mem.Ref, b, first, npos int, pos, kwv []Value, kwn []string) {
	for i := range pos {
		pos[i] = r.get(frame, first+i)
	}
	nkw := len(kwv)
	for i := range kwv {
		kwv[i] = r.get(frame, b+1+npos+i)
		kwn[i] = r.nameString(mem.Ref(r.get(frame, b+1+npos+nkw+i).Payload))
	}
}

// callBuiltinKwRegs is callKw's call of builtin id, which takes keywords, with the arguments of
// callKwRegs's call: they go on the thread's argument stacks, as callBuiltinRegs's do.
func (r *Runtime) callBuiltinKwRegs(id uint64, frame mem.Ref, b, first, npos, nkw int) (Value, error) {
	if r.m.InterruptRequested() {
		return Value{}, ErrInterrupted
	}
	t := r.cur
	base, kbase, nbase := len(t.args), len(t.args)+b+1+npos-first, len(t.kwn)
	for i := first; i < b+1+npos; i++ {
		t.args = append(t.args, r.get(frame, i))
	}
	for i := range nkw {
		t.args = append(t.args, r.get(frame, b+1+npos+i))
		t.kwn = append(t.kwn, r.nameString(mem.Ref(r.get(frame, b+1+npos+nkw+i).Payload)))
	}
	end := len(t.args)
	pos, kwv, kwn := t.args[base:kbase:kbase], t.args[kbase:end:end], t.kwn[nbase:len(t.kwn):len(t.kwn)]
	v, err := r.callBuiltinKw(id, pos, kwn, kwv)
	t.args, t.kwn = t.args[:base], t.kwn[:nbase]
	return v, err
}

// callBuiltinKw is callKw of builtin id.
func (r *Runtime) callBuiltinKw(id uint64, pos []Value, kwn []string, kwv []Value) (Value, error) {
	if err := r.selfCheck(id, pos); err != nil {
		return Value{}, err
	}
	pos = r.valueSelf(id, pos)
	mark := len(r.roots)
	v, err := builtins[id].kw(r, pos, kwn, kwv)
	if len(r.roots) != mark {
		r.dropRoots(mark)
	}
	return v, err
}

// callBuiltinRegs is callObject's call of builtin id with the n arguments in frame's registers from
// first on, copied straight into the thread's argument stack.
// Its caller's safe point follows the call: CPython's CALL checks the eval breaker once a builtin
// returned, not before.
func (r *Runtime) callBuiltinRegs(id uint64, frame mem.Ref, first, n int) (Value, error) {
	if uint32(r.m.Attention()) != 0 {
		return Value{}, ErrInterrupted
	}
	t := r.cur
	base := len(t.args)
	for i := range n {
		t.args = append(t.args, r.get(frame, first+i))
	}
	args := t.args[base:len(t.args):len(t.args)]
	if err := r.selfCheck(id, args); err != nil {
		t.args = t.args[:base]
		return Value{}, err
	}
	args = r.valueSelf(id, args)
	mark := len(r.roots)
	v, err := builtins[id].fn(r, args)
	if len(r.roots) != mark {
		r.dropRoots(mark)
	}
	t.args = t.args[:base]
	return v, err
}

func (r *Runtime) callPoint() error {
	if r.m.InterruptRequested() {
		return ErrInterrupted
	}
	return r.switchPoint()
}

func (r *Runtime) callObject(callee Value, args []Value) (Value, error) {
	if r.m.InterruptRequested() {
		return Value{}, ErrInterrupted
	}
	if err := r.switchPoint(); err != nil {
		return Value{}, err
	}
	switch callee.Kind {
	case value.KindFunction:
		return r.callFunc(callee, args, nil, nil)
	case model.KBuiltin:
		if err := r.selfCheck(callee.Payload, args); err != nil {
			return Value{}, err
		}
		args = r.valueSelf(callee.Payload, args)
		mark := len(r.roots)
		v, err := builtins[callee.Payload].fn(r, args)
		if len(r.roots) != mark {
			r.dropRoots(mark)
		}
		return v, err
	case model.KType:
		return r.construct(int(callee.Payload), args)
	case model.KClass:
		return r.callClass(callee, args)
	case model.KAlias:
		return r.aliasCall(callee, args, nil, nil)
	case model.KMeth:
		f, self := r.methFunc(callee), r.methSelf(callee)
		if f == hostCallee() {
			return r.callHostFunc(self, args, nil, nil)
		}
		t := r.cur
		if t == nil {
			return r.call(f, append([]Value{self}, args...))
		}
		base := len(t.args)
		t.args = append(append(t.args, self), args...)
		v, err := r.call(f, t.args[base:len(t.args):len(t.args)])
		t.args = t.args[:base]
		return v, err
	case model.KPartial, model.KCached, model.KCmpKey, model.KGetter:
		return r.callCallable(callee, args, nil, nil)
	case model.KWeakRef:
		if err := arity("weakref", args, 0, 0); err != nil {
			return Value{}, err
		}
		return r.weakTarget(callee), nil
	case model.KDesc:
		// A staticmethod is callable (Python 3.10).
		if r.descKind(callee) == descStatic {
			return r.call(r.descFn(callee, 0), args)
		}
	}
	if fn, ok := r.special(callee, "__call__"); ok {
		if err := r.enterC(" while calling a Python object"); err != nil {
			return Value{}, err
		}
		defer r.leaveC()
		return r.callSpecial(fn, callee, args...)
	}
	return Value{}, raise("TypeError", "'%s' object is not callable", r.typeName(callee))
}

// pushFrame pushes function fi's frame, its registers unbound.
func (r *Runtime) pushFrame(fi int, g, b mem.Ref) (mem.Ref, error) {
	slots := r.callOf(fi).slots
	frame, err := r.pushFrameNoZero(fi, g, b, slots)
	if err != nil {
		return 0, err
	}
	clear(r.m.WindowSlots(frame, slots))
	return frame, nil
}

// pushFrameNoZero is pushFrame with a window of the given size, left as the stack had it.
func (r *Runtime) pushFrameNoZero(fi int, g, b mem.Ref, slots int) (mem.Ref, error) {
	if len(r.frames) >= r.recursionLimit() {
		return 0, raise("RecursionError", "maximum recursion depth exceeded")
	}
	frame, err := r.m.PushFrameNoZero(uint32(slots))
	if err != nil {
		if frame, err = r.pushChunk(slots); err != nil {
			return 0, err
		}
	}
	n := len(r.frames)
	if n == cap(r.frames) {
		r.frames = append(r.frames, activeFrame{})
	}
	r.frames = r.frames[:n+1]
	f := &r.frames[n]
	*f = activeFrame{frame: frame, fi: fi, globals: g, builtins: b}
	r.holdRecord(f)
	return frame, nil
}

func (r *Runtime) popFrame(frame mem.Ref) {
	r.popFrameRegs(frame, r.frameRegs(&r.frames[len(r.frames)-1]))
}

// popFrameRegs is popFrame of a frame of n registers.
func (r *Runtime) popFrameRegs(frame mem.Ref, n int) {
	if top := len(r.frames) - 1; r.frames[top].lazyTB != 0 {
		r.forceLazyAt(top)
		if r.frames[top].fobj.Kind != 0 {
			r.settleFrame(top, false)
		}
	}
	f := &r.frames[len(r.frames)-1]
	for _, v := range r.regs(frame, n) {
		if mayCount(v.Kind) {
			r.decRef(v)
		}
	}
	r.releaseRecord(f)
	r.frames = r.frames[:len(r.frames)-1]
	r.m.PopFrame(frame)
	if t := r.cur; len(t.chunks) > 0 && frame == t.chunks[len(t.chunks)-1].cell+mem.CellHeaderSize {
		r.popChunk(t)
	}
}

// stackChunk is a stack a thread's frames went on to: its TagStack cell and the stack below it.
type stackChunk struct {
	cell mem.Ref
	prev mem.Stack
}

// pushChunk pushes a frame of slots slots on a new stack, the current one being full, as
// _PyThreadState_PushFrame takes a new data stack chunk: frames nest as deep as the recursion limit
// and the memory allow. Machine code pushes only within the current stack, so a chunk's first frame
// is always pushed, and popped, here.
func (r *Runtime) pushChunk(slots int) (mem.Ref, error) {
	t := r.cur
	size := uint32(max(r.opts.MaxStack, slots*mem.SlotSize+2*mem.OutReserve))
	cell := t.spare
	if cell == 0 || r.m.Cell(cell).Size < size+mem.CellHeaderSize {
		var err error
		if cell, err = r.m.Alloc(value.TagStack, size); err != nil {
			return 0, raise("MemoryError", "")
		}
		if t.spare != 0 {
			r.m.Free(t.spare)
		}
	}
	t.spare = 0
	t.chunks = append(t.chunks, stackChunk{cell, r.m.SwitchStack(r.m.CellStack(cell))})
	frame, err := r.m.PushFrameNoZero(uint32(slots))
	if err != nil {
		r.popChunk(t)
		return 0, raise("MemoryError", "")
	}
	return frame, nil
}

// popChunk goes back to the stack below t's innermost chunk, whose frames are all popped.
func (r *Runtime) popChunk(t *pyThread) {
	c := t.chunks[len(t.chunks)-1]
	t.chunks = t.chunks[:len(t.chunks)-1]
	r.m.SwitchStack(c.prev)
	if t.spare != 0 {
		r.m.Free(t.spare)
	}
	t.spare = c.cell
}

// frameRegs is how many of frame f's slots are its registers, which count.
func (r *Runtime) frameRegs(f *activeFrame) int {
	return min(r.callOf(f.fi).slots, len(r.m.Window(f.frame))/mem.SlotSize)
}

// kindRules is collect's mark as tracer rules (setKindRules): what it does with each kind the shared
// tracer does not know, and the kinds that hold no ref. A kind it does not name goes to Other, so a
// kind mark learns is never a silent leaf. mark keeps its own switch, the path the rules are checked
// against (zzMarkDiff).
var kindRules = func() (rules [256]heap.KindRule) {
	for _, k := range []uint64{value.KindNumber, value.KindSmi, value.KindUndefined, value.KindMissing, value.KindStringConst,
		value.KindBigIntConst, value.KindElemDesc, model.KNone, model.KBool, model.KInt, model.KFloat, model.KFunc, model.KBuiltin,
		model.KType, model.KNotImplemented, model.KEllipsis, model.KGlobals, model.KBytesConst, model.KImagConst,
		model.KComplexConst, model.KLiveConst, model.KTupleConst, model.KFrozenSetConst} {
		rules[k] = heap.KindLeaf
	}
	rules[model.KBytes] = heap.KindMark
	for _, k := range []uint64{model.KList, model.KDict, model.KObj, model.KClass, model.KExc, model.KSet, model.KFrozenSet,
		model.KGen, model.KCoro, model.KAsyncGen, model.KModule, model.KByteArray} {
		rules[k] = heap.KindObject
	}
	rules[model.KProxy] = heap.KindBoxed
	for _, k := range []uint64{model.KTuple, model.KIter, model.KRange, model.KComplex, model.KAlias, model.KUnion, model.KMeth,
		model.KSuper, model.KDesc, model.KPartial, model.KCached, model.KCmpKey, model.KGetter, model.KSlice, model.KDictView,
		model.KWeakRef, model.KLock, model.KRLock, model.KAGenAwait, model.KMemView} {
		rules[k] = heap.KindCell
	}
	return rules
}()

// setKindRules gives the tracer collect's mark as rules, so the drain dispatches a container's elements
// itself instead of through Other.
func setKindRules(t *heap.Tracer) {
	for k, r := range kindRules {
		if r != heap.KindDispatch {
			t.SetKindRule(uint64(k), r)
		}
	}
}

// markValue marks the cell a live value names and schedules what it holds. Every Python value is on
// a shared layout (docs/56 §7.44): the shared tracer follows it, handing back through Other the
// values whose kind only Python knows.
func (r *Runtime) markValue(v Value) {
	if zzFreeQuarantine {
		if c, ok := counted(v); ok && r.zzFreed[c] {
			panic(fmt.Sprintf("py: a root names an object freed at count zero: kind %#x", v.Kind))
		}
	}
	switch v.Kind {
	case value.KindBigInt, value.KindString, model.KBytes:
		r.tracer.Mark(mem.Ref(v.Payload))
	case value.KindFunction, value.KindObject, value.KindBox:
		r.tracer.MarkPush(v)
	case model.KList, model.KDict, model.KObj, model.KClass, model.KExc, model.KSet, model.KFrozenSet, model.KGen, model.KCoro, model.KAsyncGen, model.KModule, model.KByteArray:
		r.tracer.MarkPush(value.NewObject(uint32(v.Payload)))
	case model.KProxy:
		r.tracer.MarkPush(value.Value{Kind: value.KindBox, Payload: v.Payload})
	case model.KTuple, model.KIter, model.KRange, model.KComplex, model.KAlias, model.KUnion, model.KMeth, model.KSuper, model.KDesc,
		model.KPartial, model.KCached, model.KCmpKey, model.KGetter, model.KSlice, model.KDictView, model.KWeakRef, model.KLock, model.KRLock, model.KAGenAwait, model.KMemView:
		r.tracer.MarkCell(uint32(v.Payload))
	}
}

// markRoots marks the roots: the code units' pools (with unitPass only the start-up units', the unit
// pass marks the others), the globals, the Go side's tables, the remembered cells, the exceptions
// being raised, the zero table, the threads and every frame's live registers.
func (r *Runtime) markRoots(unitPass bool) {
	mark := r.markValue
	for _, u := range r.units {
		if u.art != nil && (u.base == 0 || !unitPass) {
			r.markPool(u, mark)
		}
	}
	for i := range r.art.Strings {
		mark(r.globalAt(i))
	}
	for _, v := range r.roots {
		mark(v)
	}
	for _, c := range r.cells {
		r.tracer.Mark(mem.Ref(c))
	}
	for _, v := range r.pendVals {
		mark(v)
	}
	for i := range r.lazyTBs {
		for _, v := range r.lazyTBs[i].vals {
			mark(v)
		}
	}
	r.goRoots(mark, unitPass)
	r.markRemembered()
	if pe := r.runErr; pe != nil {
		pe.eachValue(mark)
	}
	for _, fl := range r.flying {
		fl.pe.eachValue(mark)
	}
	for _, t := range r.strTexts {
		if t.cps != 0 {
			r.tracer.Mark(t.ref)
			r.tracer.Mark(t.cps)
		}
	}
	// What waits below a running finalizer's floor dies when the finalizer returns, in its order.
	for _, v := range r.zero[:r.zeroFloor] {
		mark(v)
	}
	for _, t := range r.threads {
		if t.cell != 0 {
			r.tracer.Mark(t.cell)
		}
		for _, c := range t.chunks {
			r.tracer.Mark(c.cell)
		}
		if t.spare != 0 {
			r.tracer.Mark(t.spare)
		}
		if t != r.cur {
			for _, v := range t.roots {
				mark(v)
			}
			for _, c := range t.cells {
				r.tracer.Mark(mem.Ref(c))
			}
			for _, v := range t.pendVals {
				mark(v)
			}
			for _, v := range t.zero {
				mark(v)
			}
		}
	}
	for _, v := range r.agDue {
		mark(v)
	}
	for _, v := range r.delDue {
		mark(v)
	}
	r.markFrames(r.frames)
	for _, t := range r.threads {
		if t != r.cur {
			r.markFrames(t.frames)
		}
	}
}

// markFrames marks what frames hold: their namespaces, function objects and live registers.
func (r *Runtime) markFrames(frames []activeFrame) {
	for _, f := range frames {
		if f.globals != 0 {
			r.markValue(globalsValue(f.globals))
		}
		if f.builtins != 0 {
			r.markValue(Value{Kind: model.KDict, Payload: uint64(f.builtins)})
		}
		r.markValue(f.locals)
		r.markValue(f.fobj)
		if f.flocals != 0 {
			r.markValue(Value{Kind: model.KDict, Payload: uint64(f.flocals)})
		}
		// The registers above the live bound are dead temporaries: unbound now, so a scan that later
		// reads them (a growing bound, a generator's parked frame) never follows a ref to a cell this
		// collection frees.
		live := r.liveRegs(f.fi, f.pc)
		for i := range live {
			r.markValue(r.get(f.frame, i))
		}
		r.clearRegs(f.frame, live, int(r.fn(f.fi).NumRegs)-live)
	}
}

// collect marks every cell a live value names and sweeps the rest. It runs at an interpreter safe
// point, between instructions, where every live value is in a frame register or a module global.
// With cycles, Python may run, and the cycle collector frees the cycles the marking found; without,
// they wait for a collection that may (docs/65 §5.1).
func (r *Runtime) collect(cycles bool) {
	finishing := r.m.Marking()
	minor := r.minorNext && !finishing
	r.minorNext = false
	if r.collecting {
		return
	}
	r.collecting = true
	defer func() { r.collecting = false }()
	// An incremental mark (docs/83, incremental.go) ends with a collection the heap's pressure or the
	// generations' counts start, its final pause. One asked for otherwise (gc.collect) or reducing
	// memory drops it and marks afresh: it frees what died since the mark began.
	if finishing && (!r.gcAuto || r.m.ReducingMemory()) {
		r.dropMarking()
		finishing = false
	}
	// What the zero table names dies by count first, in its order, as collectYoung's does: the
	// marking would take it for garbage and finalize it in heap order.
	r.deaths()
	if minor && r.minorVerifyDue() {
		if c, bad := r.m.OldFlagMismatch(); bad {
			panic(fmt.Sprintf("py: cell %d (tag %d, flags %#x, marked %v) has an old bit that is not its generation",
				c, r.m.Cell(c).Tag, r.m.Cell(c).GCFlags, r.m.IsMarked(c)))
		}
	}
	if minor {
		r.m.BeginMinor()
	} else {
		r.m.BeginCollection()
	}
	mark := r.markValue
	r.tracer.Other = mark
	// A pass that drops unreferenced units marks their pools only once it knows which are live. An
	// incremental mark decided at its start.
	unitPass := !minor && r.unitPassDue()
	if finishing {
		unitPass = r.incUnitPass
	}
	roots := func() { r.markRoots(unitPass) }
	if finishing {
		r.tracer.Finish()
	}
	pre, preWeak := r.zzMarks()
	roots()
	r.tracer.Drain()
	r.zzMarkDiff(pre, preWeak, roots)
	var live map[*codeUnit]bool
	if unitPass {
		live = r.markUnits(mark)
	}
	r.gcFound = 0
	ran := false
	if !cycles || r.gcAuto && r.gcDisabled {
		r.markCounted(false)
	} else {
		if r.gcs.frozen != 0 {
			r.markCounted(true)
		}
		ran = r.collectCycles()
	}
	r.weakPass()
	r.viewPass()
	due := len(r.agDue) + len(r.delDue)
	r.finalizePass()
	r.xmlParserPass()
	r.hostHeldPass()
	r.hostFuncPass()
	if unitPass {
		if ran {
			// Python ran between the marking and the sweep: no unit is known dead this time.
			var revived []*codeUnit
			for _, u := range r.units {
				if u.art != nil && !live[u] {
					live[u] = true
					revived = append(revived, u)
				}
			}
			pools := func() {
				for _, u := range revived {
					if u.base != 0 {
						r.markPool(u, mark)
					}
				}
			}
			pre, preWeak := r.zzMarks()
			pools()
			r.tracer.Drain()
			r.zzMarkDiff(pre, preWeak, pools)
		}
		// What a finalizer runs keeps its unit.
		r.dropUnits(live, len(r.agDue)+len(r.delDue) > due, mark)
	}
	// The zero table names only what the sweep keeps: an entry whose object died with this
	// collection (a group it killed while deaths ran around it) leaves.
	kept := r.zero[:0]
	for _, v := range r.zero {
		if c, _ := counted(v); r.marked(c) {
			kept = append(kept, v)
		}
	}
	r.zero = kept
	r.zeroKept = min(r.zeroKept, len(kept))
	if !r.opts.NoShapes {
		// A class's shape tree lives while the class does; a dead tree leaves the root table first.
		r.tracer.MarkShapeRoots()
		r.tracer.ClearDeadShapes()
	}
	if finishing && r.incVerify {
		// What the sweep keeps: a counted object stored into a cell a step scanned skipped the
		// barrier, and its count keeps it; an object a finalizer made was born marked, and its
		// shape lives with its class's tree.
		r.verifyMarking(roots)
	}
	if zzFreeQuarantine {
		r.zzCheckFreed()
	}
	verified := false
	if r.opts.GCStress && r.m.Tenured() && (r.opts.GCStressVerify || r.Stats.Collections%stressFullEvery == 0) {
		r.verifyBarriers()
		verified = true
	}
	if minor {
		if r.minorVerifyDue() {
			r.verifyMinor(roots)
			verified = true
		}
		r.Stats.Remembered += len(r.m.Remembered())
		r.m.SweepMinor()
		r.Stats.MinorCollections++
	} else {
		r.m.Sweep()
	}
	if verified {
		r.Stats.Verified++
	}
	r.sweptGenerations()
	r.Stats.Collections++
}

// goRoots calls mark with each value the runtime's Go side keeps between instructions in its tables:
// what the collector marks besides the frames, the globals, the code units, the Go roots of a running
// builtin (roots) and the exception being raised. Each table counts what it holds, or holds it
// immortal (docs/65). With unitPass, the code objects of added units are left to the unit pass.
func (r *Runtime) goRoots(mark func(Value), unitPass bool) {
	for _, v := range r.pins {
		mark(v)
	}
	mark(r.specClass)
	for _, t := range r.threads {
		for _, h := range t.imports {
			mark(h.lock)
		}
		if t != r.cur {
			for _, v := range t.sentinels {
				mark(v)
			}
		}
	}
	for _, v := range r.cur.sentinels {
		mark(v)
	}
	for _, t := range r.threads {
		for _, v := range t.agHooks {
			mark(v)
		}
		mark(t.trace)
		mark(t.profile)
		if t.ctx.Kind != 0 {
			mark(t.ctx)
		}
	}
	for _, v := range r.structSeqs {
		mark(v)
	}
	for _, v := range r.typeDescCache {
		mark(v)
	}
	for _, ws := range r.subclasses {
		for _, w := range ws {
			mark(w)
		}
	}
	for _, ci := range r.ctors {
		for _, cell := range ci.plans {
			for _, fn := range r.planFuncs(cell) {
				mark(fn)
			}
		}
	}
	for _, v := range r.hostClasses {
		mark(v)
	}
	for _, w := range r.threadLocals {
		mark(w)
	}
	for _, s := range r.foundSpecs {
		mark(s)
	}
	if r.emptyBytes.Kind != 0 {
		mark(r.emptyBytes)
	}
	for _, u := range r.units {
		for _, v := range u.live {
			mark(v)
		}
	}
	for _, v := range r.newOwners {
		mark(v)
	}
	if r.csvDialects.Kind != 0 {
		mark(r.csvDialects)
	}
	if r.sig != nil {
		for _, h := range r.sig.handlers {
			mark(h)
		}
	}
	for _, cb := range r.atexit {
		if cb != nil {
			mark(cb.fn)
			mark(cb.args)
			mark(cb.kwargs)
		}
	}
	for _, v := range r.auditHooks {
		mark(v)
	}
	for _, v := range r.warnState {
		if v.Kind != 0 {
			mark(v)
		}
	}
	for _, v := range r.codecSearch {
		mark(v)
	}
	for _, v := range r.codecCache {
		mark(v)
	}
	for _, v := range r.errorHandlers {
		mark(v)
	}
	for _, v := range r.modules {
		mark(v)
	}
	if r.sysModules != 0 {
		mark(Value{Kind: model.KDict, Payload: uint64(r.sysModules)})
	}
	for _, c := range r.tbClasses {
		mark(c)
	}
	for fi, c := range r.codeObjs {
		if fi < len(r.art.Funcs) || !unitPass {
			mark(c)
		}
	}
	mark(r.builtinsMod)
	mark(r.cacheInfo)
	if r.abcData.Kind != 0 {
		mark(r.abcData)
	}
	if r.extraGlobals != 0 {
		mark(Value{Kind: model.KDict, Payload: uint64(r.extraGlobals)})
	}
}

// invoke runs a call whose arguments are already in frame. A function whose baseline code begins
// with a template's runs from it, as the code's own call templates enter it, however small its
// islands; the interpreter goes on where the code hands the activation back, as exec does after it.
func (r *Runtime) invoke(fi int, frame mem.Ref) (Value, error) {
	u := r.unitOf(fi)
	k := fi - u.base
	if u.natDone == nil || !u.natDone[k] || r.tracers != 0 || len(r.zero) > r.zeroKept || r.zeroDue || r.zeroKept != 0 || r.gcDue() || r.gil.drop.Load() {
		return r.run(fi, frame, 0)
	}
	f := &r.frames[len(r.frames)-1]
	n := r.nativeIn(u, fi, r.execOf(u, fi).deaths, f.globals, f.builtins, f.locals.Kind != 0)
	if n == nil || !n.entry {
		return r.run(fi, frame, 0)
	}
	return r.runEntered(n, u, fi, frame)
}

// runEntered runs function fi's activation in frame, the top one, in its baseline code n from its
// entry, and on where the code hands it back (invoke).
func (r *Runtime) runEntered(n *nativeFn, u *codeUnit, fi int, frame mem.Ref) (Value, error) {
	roots, pend := len(r.roots), len(r.pend)
	return r.runEnteredFrom(n, u, fi, frame, r.enterNative(n, u, fi, frame, int(n.offs[0]), 0), roots, pend)
}

// runEnteredFrom is runEntered whose code exited with code, the held values and the pending releases
// roots and pend long when it was entered.
func (r *Runtime) runEnteredFrom(n *nativeFn, u *codeUnit, fi int, frame mem.Ref, code uint64, roots, pend int) (Value, error) {
	top := len(r.frames) - 1
	// A return at once, the frame's own (only the activation exits so), with nothing left to see to.
	if load.IsReturnHandoff(code) && !r.hostDone && len(r.roots) == roots && len(r.pend) == pend && len(r.zero) == 0 &&
		!r.zeroDue && r.zeroKept == 0 && r.tracers == 0 {
		r.Stats.NativeRuns++
		r.Stats.Returned++
		h := int(load.HandoffPC(code))
		r.frames[top].pc = h
		return r.get(frame, int(uint16(r.execOf(u, fi).words[h]>>16))), nil
	}
	h, exit, err := r.runNativeFrom(n, u, frame, 0, code)
	if err == nil && exit == nativeReturned && len(r.roots) == roots && len(r.pend) == pend && len(r.zero) == 0 &&
		!r.zeroDue && r.zeroKept == 0 && r.tracers == 0 {
		r.frames[top].pc = h
		return r.get(frame, int(uint16(r.execOf(u, fi).words[h]>>16))), nil
	}
	// exec's own steps after the code: the handler stack where it stopped, and, unless it raised,
	// the prologue's release of what the code's exit left held.
	at := h
	if err != nil {
		at = r.frames[top].pc
	} else {
		if len(r.roots) != roots {
			r.dropRoots(roots)
		}
		if len(r.pend) != pend {
			r.dropPending(pend)
		}
	}
	hs := r.takeHandlers()
	if n.hmap != nil {
		hs = n.handlersAt(hs, at)
	}
	v, err := r.resumeMarked(fi, frame, at, &hs, err, roots)
	r.putHandlers(hs)
	return v, err
}

// A handler is an installed except or finally block: where to continue and the register that
// receives the exception.
type handler struct {
	pc  int
	reg uint16
}

// run interprets function fi in frame from instruction pc to its return. It is also where a deopt
// resumes. An exception raised while a handler is installed continues at the innermost one.
func (r *Runtime) run(fi int, frame mem.Ref, pc int) (Value, error) {
	hs := r.takeHandlers()
	v, err := r.runFrom(fi, frame, pc, pc, &hs, nil)
	r.putHandlers(hs)
	return v, err
}

// takeHandlers is an empty handler stack from the free list, which keeps a frame's pushes from
// allocating once the list has grown to the call depth.
func (r *Runtime) takeHandlers() []handler {
	if n := len(r.hsFree); n > 0 {
		hs := r.hsFree[n-1]
		r.hsFree = r.hsFree[:n-1]
		return hs[:0]
	}
	return make([]handler, 0, 4)
}

func (r *Runtime) putHandlers(hs []handler) {
	r.hsFree = append(r.hsFree, hs)
}

// runFrom is run with the caller's handler stack, which a generator keeps across suspensions, and an
// exception to raise before anything runs (a generator's throw). The frame is entered at pc and
// raises pending at instruction at: the yield before pc, where the generator still stands.
func (r *Runtime) runFrom(fi int, frame mem.Ref, pc, at int, handlers *[]handler, pending error) (Value, error) {
	if r.tracers != 0 {
		top := len(r.frames) - 1
		r.frames[top].pc = pc
		// The call event runs code, where the exception to raise, which nothing counts, stays alive.
		pe := r.fly(pending)
		err := r.traceEnter(top)
		r.landed(pe)
		if err != nil {
			pending = err
		}
		if r.frames[top].jumping {
			pc = r.jumped(top, handlers)
			at = pc
		}
	}
	if pending == nil {
		at = pc
	}
	return r.resumeFrom(fi, frame, at, handlers, pending)
}

// resumeFrom is runFrom for an activation already entered: no call event, while tracing.
func (r *Runtime) resumeFrom(fi int, frame mem.Ref, pc int, handlers *[]handler, pending error) (Value, error) {
	return r.resumeMarked(fi, frame, pc, handlers, pending, len(r.roots))
}

// resumeMarked is resumeFrom whose first instruction's roots begin at base: what a handler that
// catches pending lets go of, when code that raised it ran first (invoke).
func (r *Runtime) resumeMarked(fi int, frame mem.Ref, pc int, handlers *[]handler, pending error, base int) (Value, error) {
	hs := *handlers
	top := len(r.frames) - 1
	for first := true; ; first = false {
		var v Value
		err := pending
		pending = nil
		if !first {
			base = len(r.roots)
		}
		if err == nil {
			v, err = r.exec(fi, frame, pc, &hs)
		} else {
			r.frames[len(r.frames)-1].pc = pc
		}
		if err != nil {
			reraise := false
			if pe, ok := err.(*PyError); ok {
				reraise = pe.reraise
			}
			r.traceHere(err, fi, r.frames[len(r.frames)-1].pc)
			if r.tracers != 0 && !reraise {
				err = r.traceException(top, err)
			}
		}
		if err == nil || len(hs) == 0 {
			if err == nil && (r.frames[top].fobj.Kind != 0 || r.frames[top].lazyTB != 0) {
				r.popHandlers(top, v)
			}
			if r.tracers != 0 {
				err = r.leaveTraced(top, v, err, &hs)
			}
			if r.frames[top].fobj.Kind != 0 {
				r.settleFrame(top, err == nil)
			}
			if err != nil {
				r.keepUnwound(err)
			}
			*handlers = hs
			return v, err
		}
		exc, ok := r.caught(err)
		if !ok {
			if r.tracers != 0 {
				err = r.leaveTraced(top, v, err, &hs)
			}
			if r.frames[top].fobj.Kind != 0 {
				r.settleFrame(top, false)
			}
			r.keepUnwound(err)
			*handlers = hs
			return Value{}, err
		}
		h := hs[len(hs)-1]
		hs = hs[:len(hs)-1]
		r.frames[top].handlerFrom = int32(r.frames[top].pc)
		r.set(frame, int(h.reg), exc)
		// The handler's register now holds the exception and its traceback; what the instruction that
		// raised held, and what unwinding and building them held, is garbage once it is there, as
		// exec lets go of an instruction's roots when it ends.
		r.dropRoots(base)
		pc = h.pc
	}
}

func (r *Runtime) exec(fi int, frame mem.Ref, pc int, hs *[]handler) (Value, error) {
	rootMark, pendMark := len(r.roots), len(r.pend)
	// A call's destination temporary is dead until the call returns (a local destination keeps its
	// value if the call raises): it is unbound first, so a collection the call runs does not keep
	// what it held from an earlier use.
	u := r.unitOf(fi)
	x := r.execOf(u, fi)
	pf, f, words, qruns, deaths, dws, ic := x.pf, x.f, x.words, x.qruns, x.deaths, x.dws, x.ic
	nlocals := len(pf.Locals)
	g, loc := r.frames[len(r.frames)-1].globals, r.frames[len(r.frames)-1].locals
	strs := u.art.Strings
	top := len(r.frames) - 1
	last := -1
	lr, hi := pf.LiveRegs, int(f.NumRegs)
	// nat is the function's baseline code (docs/75), once it is hot, entered at each instruction with a
	// template; the instruction its exit names, hand, is stepped here.
	nat, hand := r.nativeIn(u, fi, deaths, g, r.frames[top].builtins, loc.Kind != 0), -1
	if nat == nil && r.opts.CallStats {
		r.noteInterpreted(u, fi, deaths, loc.Kind != 0)
	}
	for {
		if len(r.roots) != rootMark {
			r.dropRoots(rootMark)
		}
		// A temporary lets go of what it held after the last instruction that touches it, where
		// CPython's value stack pops it (docs/65); without liveness, past the live bound.
		switch {
		case deaths != nil:
			if last >= 0 && dws[last] != 0 {
				r.releaseDeaths(x, frame, last)
			}
			last = pc
		case pc < len(lr):
			b := int(lr[pc])
			if b < hi {
				r.clearRegs(frame, b, hi-b)
			}
			hi = b
		}
		if len(r.pend) != pendMark {
			r.dropPending(pendMark)
		}
		if len(r.zero) > r.zeroKept || r.zeroDue || r.zeroKept != 0 {
			r.deathPoint()
		}
		fr := &r.frames[top]
		prior := fr.pc
		fr.pc = pc
		if r.tracers != 0 {
			if err := r.traceStep(fi, top, pc, prior); err != nil {
				return Value{}, err
			}
			if r.frames[top].jumping {
				pc = r.jumped(top, hs)
			}
		}
		// fast holds while nothing between instructions needs the prologue: an instruction that
		// finishes quick (no roots, pending values, zero counts or tracing made, no code run) goes
		// straight on to the next. The prologue just ran the death point, which, with the zero table
		// and roots as they are, has nothing more to do. In a function with baseline code, the
		// instructions between its islands run so too.
		untraced := r.tracers == 0
		fast := deaths != nil && untraced
		// A switch or signal request made in Go reaches machine code only through a Go preemption,
		// which Go's own calls since may have used up: the interpreter runs on to its next safe point.
		if nat != nil && pc != hand && nat.start[pc] && untraced && !r.gcDue() && !r.gil.drop.Load() {
			h, exit, err := r.runNative(nat, u, frame, pc)
			if nat.hmap != nil {
				at := h
				if err != nil {
					at = r.frames[top].pc
				}
				// The code ran from pc, where hs is its stack, to at: one with the same stack keeps it.
				if !nat.hmap.Same(pc, at) {
					r.Stats.HandlerSyncs++
					*hs = nat.handlersAt(*hs, at)
				}
			}
			if err != nil {
				return Value{}, err
			}
			// The code's instructions released their own deaths, and the driver those of a call it
			// finished: none is owed at h. A handoff's h is stepped here, at once when the code left
			// nothing for the prologue to do; after a finished call, the code may be entered at h
			// again. A return the code left to Go returns so too.
			pc, hand, last = h, -1, -1
			if exit != nativeNext {
				if fast && len(r.roots) == rootMark && len(r.pend) == pendMark && len(r.zero) == 0 && !r.zeroDue && r.zeroKept == 0 && r.tracers == 0 {
					fr = &r.frames[top]
					fr.pc = pc
					if exit == nativeReturned && bytecode.WordOp(words[pc]) == bytecode.OpReturn {
						return r.get(frame, int(uint16(words[pc]>>16))), nil
					}
					last = pc
					goto dispatch
				}
				hand = h
			}
			continue
		}
		hand = -1
	dispatch:
		if fast && qruns[pc] >= minQuick {
			r.quickNative = nat != nil
			next, owed := r.quickOps(u, words, dws, frame, pc, ic, g, fr.builtins, loc.Kind != 0)
			if owed < 0 {
				r.Stats.Dispatched-- // the instruction it stopped at, which the switch counts
				if nat != nil {
					r.Stats.DispatchedNative--
				}
			}
			if owed >= 0 {
				pc, last = next, owed
				continue
			}
			if next != pc {
				pc, last = next, next
				fr.pc = pc
			}
		}
		at := pc
		w := words[pc]
		op, a, b, c := bytecode.WordOp(w), uint16(w>>16), uint16(w>>32), uint16(w>>48)
		pc++
		r.Stats.Dispatched++
		if nat != nil {
			r.Stats.DispatchedNative++
		}
		quick := false
		switch op {
		case bytecode.OpNop:
			quick = true
		case bytecode.OpLoadConst, bytecode.OpPyLoadConstW:
			k := int(b)
			if op == bytecode.OpPyLoadConstW {
				k |= int(c) << 16
			}
			if u.art.Constants[k].Kind == model.KFunc {
				v, err := r.defFunc(u, k, g)
				if err != nil {
					return Value{}, err
				}
				r.set(frame, int(a), v)
				break
			}
			v := u.constAt(r, k)
			if p := r.slotPtr(slotOff(frame, int(a))); !mayCount(v.Kind) && !mayCount((*p).Kind) {
				*p = v
				quick = true
				break
			}
			r.set(frame, int(a), v)
		case bytecode.OpMov:
			v := r.get(frame, int(b))
			if p := r.slotPtr(slotOff(frame, int(a))); *p == v || !mayCount(v.Kind) && !mayCount((*p).Kind) {
				*p = v
				quick = true
				break
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyAdd, bytecode.OpPySub, bytecode.OpPyMul, bytecode.OpPyTrueDiv, bytecode.OpPyFloorDiv, bytecode.OpPyMod,
			bytecode.OpPyPow, bytecode.OpPyLShift, bytecode.OpPyRShift, bytecode.OpPyAnd, bytecode.OpPyOr, bytecode.OpPyXor, bytecode.OpPyMatMul:
			x, y := r.get(frame, int(b)), r.get(frame, int(c))
			if x.Kind == model.KInt && y.Kind == model.KInt && (op == bytecode.OpPyAdd || op == bytecode.OpPySub) {
				s := int64(x.Payload) + int64(y.Payload)
				if op == bytecode.OpPySub {
					s = int64(x.Payload) - int64(y.Payload)
				}
				if model.IsSmall(s) {
					// An int holds no reference: only what the register held is let go of.
					p := r.slotPtr(slotOff(frame, int(a)))
					old := *p
					*p = Int(s)
					if mayCount(old.Kind) {
						r.decRef(old)
					} else {
						quick = true
					}
					break
				}
			}
			if v, ok := floatArith(op, x, y); ok {
				r.set(frame, int(a), v)
				break
			}
			v, err := r.binary(op, x, y)
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyLt, bytecode.OpPyLe, bytecode.OpPyGt, bytecode.OpPyGe, bytecode.OpPyEq, bytecode.OpPyNe:
			x, y := r.get(frame, int(b)), r.get(frame, int(c))
			if x.Kind == model.KInt && y.Kind == model.KInt {
				i, j := int64(x.Payload), int64(y.Payload)
				var res bool
				switch op {
				case bytecode.OpPyLt:
					res = i < j
				case bytecode.OpPyLe:
					res = i <= j
				case bytecode.OpPyGt:
					res = i > j
				case bytecode.OpPyGe:
					res = i >= j
				case bytecode.OpPyEq:
					res = i == j
				default:
					res = i != j
				}
				p := r.slotPtr(slotOff(frame, int(a)))
				old := *p
				*p = Bool(res)
				if mayCount(old.Kind) {
					r.decRef(old)
				} else {
					quick = true
				}
				break
			}
			if isInstance(x) || isInstance(y) {
				v, err := r.richCompare(op, x, y)
				if err != nil {
					return Value{}, err
				}
				r.set(frame, int(a), v)
				break
			}
			v, err := r.compare(op, x, y)
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), Bool(v))
		case bytecode.OpPyPos:
			v, err := r.unaryPos(r.get(frame, int(b)))
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyNeg:
			v, err := r.neg(r.get(frame, int(b)))
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyInvert:
			v, err := r.invert(r.get(frame, int(b)))
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyNot:
			t, err := r.truth(r.get(frame, int(b)))
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), Bool(!t))
		case bytecode.OpJump:
			t := bytecode.WordTarget(w)
			pc = t
			quick = true
			if t <= at {
				// The back edge's safe point. A thread switch or a collection leaves the next
				// instruction to the prologue.
				if w := r.m.Attention(); w != 0 {
					if uint32(w) != 0 {
						return Value{}, ErrInterrupted
					}
					if w&mem.AttnWord(mem.AttnSwitch) != 0 {
						if err := r.switchPoint(); err != nil {
							return Value{}, err
						}
						quick = false
					}
					if r.gcDue() {
						r.autoGC()
						quick = false
					}
				}
				if nat == nil && !r.opts.NoNative {
					nat = r.nativeIn(u, fi, deaths, g, fr.builtins, loc.Kind != 0) // a loop makes the function hot
					quick = quick && nat == nil
				}
			}
		case bytecode.OpPyJumpIfFalse:
			v := r.get(frame, int(b))
			t := v.Payload != 0
			if quick = v.Kind == model.KBool || v.Kind == model.KInt; !quick {
				var err error
				if t, err = r.truth(v); err != nil {
					return Value{}, err
				}
			}
			if !t {
				pc = bytecode.WordTarget(w)
			}
		case bytecode.OpPyJumpIfTrue:
			v := r.get(frame, int(b))
			t := v.Payload != 0
			if quick = v.Kind == model.KBool || v.Kind == model.KInt; !quick {
				var err error
				if t, err = r.truth(v); err != nil {
					return Value{}, err
				}
			}
			if t {
				pc = bytecode.WordTarget(w)
			}
		case bytecode.OpPyGetGlobal:
			if loc.Kind != 0 && c == 0 {
				if v, ok, err := r.nameGet(loc, strs[b]); err != nil {
					return Value{}, err
				} else if ok {
					r.set(frame, int(a), v)
					break
				}
			}
			e := ic.entry(at)
			if e >= 0 {
				if v, ok := r.globalFast(ic, e, u, g, fr.builtins, int(b)); ok {
					if p := r.slotPtr(slotOff(frame, int(a))); uncounted2(v.Kind, p.Kind) || r.quickStore(p, v) {
						*p = v
						quick = true
					} else {
						r.set(frame, int(a), v)
					}
					break
				}
			}
			v, err := r.globalCached(ic, e, u, g, int(b))
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPySetupAnnotations:
			name := strs[a]
			var has bool
			switch {
			case loc.Kind != 0:
				_, ok, err := r.nameGet(loc, name)
				if err != nil {
					return Value{}, err
				}
				has = ok
			case g != 0:
				_, has = r.dictGetStr(g, name)
			case u.base != 0:
				v, err := r.globalGet(name)
				if err != nil {
					return Value{}, err
				}
				has = v.Kind != 0
			default:
				v := r.globalAt(int(a))
				has = v.Kind != 0 && v.Kind != model.KUnbound
			}
			if has {
				break
			}
			d, err := r.newDict()
			if err != nil {
				return Value{}, err
			}
			if err := r.setName(u, g, loc, strs, int(a), d); err != nil {
				return Value{}, err
			}
		case bytecode.OpPySetGlobal:
			if loc.Kind != 0 && c == 0 {
				k, err := r.newStr(strs[a])
				if err != nil {
					return Value{}, err
				}
				if err := r.setItem(loc, k, r.get(frame, int(b))); err != nil {
					return Value{}, err
				}
				break
			}
			if g != 0 {
				if err := r.setGlobalIn(ic, ic.entry(pc-1), g, strs[a], r.get(frame, int(b))); err != nil {
					return Value{}, err
				}
				break
			}
			if u.base != 0 {
				k, err := r.newStr(strs[a])
				if err != nil {
					return Value{}, err
				}
				if err := r.globalsSetItem(k, r.get(frame, int(b))); err != nil {
					return Value{}, err
				}
				break
			}
			r.setGlobalAt(int(a), r.get(frame, int(b)))
		case bytecode.OpPyCall:
			if k := r.get(frame, int(b)).Kind; r.tracers == 0 && (k == model.KBuiltin || k == model.KType) {
				if v, ok := r.quickCallRegs(frame, b, c); ok {
					if r.quickCallDone(unsafe.Pointer(r.slotPtr(slotOff(frame, 0))), a, b, c, v) {
						quick = true
						break
					}
					// Letting go of the call's registers drops a last reference, as of a
					// tuple made for isinstance(x, (A, B)): released as after any call, the
					// deaths queued.
					r.clearRegs(frame, int(b), int(c)+1)
					r.set(frame, int(a), v)
					break
				}
			}
			if int(a) >= nlocals && r.get(frame, int(a)).Kind != 0 {
				r.set(frame, int(a), Value{})
			}
			if r.gcDue() {
				r.autoGC()
			}
			var v Value
			var err error
			if callee := r.get(frame, int(b)); callee.Kind == value.KindFunction {
				v, err = r.callFuncFrom(callee, frame, int(b)+1, int(c))
			} else {
				v, err = r.callRegs(top, callee, frame, int(b)+1, int(c))
			}
			if err != nil {
				return Value{}, err
			}
			r.clearRegs(frame, int(b), int(c)+1)
			r.set(frame, int(a), v)
			// CPython's CALL checks the eval breaker once the call returned, as well as on entry.
			if r.gil.drop.Load() {
				if err := r.switchPoint(); err != nil {
					return Value{}, err
				}
			}
		case bytecode.OpPyBuildList, bytecode.OpPyBuildTuple:
			v, err := r.buildSeq(op == bytecode.OpPyBuildList, frame, int(b), int(c))
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyBuildDict:
			d, err := r.dictFromItems(frame, int(b), int(c))
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), d)
		case bytecode.OpPyBuildSet:
			n := int(c &^ 0x8000)
			vals := make([]Value, n)
			for i := range vals {
				vals[i] = r.get(frame, int(b)+i)
			}
			var s Value
			var err error
			if c&0x8000 != 0 {
				s, err = r.constSet(vals)
			} else if s, err = r.newSet(); err == nil {
				for _, v := range vals {
					if err = r.setAdd(mem.Ref(s.Payload), v); err != nil {
						break
					}
				}
			}
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), s)
		case bytecode.OpPySetAdd:
			if err := r.setAdd(mem.Ref(r.get(frame, int(a)).Payload), r.get(frame, int(b))); err != nil {
				return Value{}, err
			}
		case bytecode.OpPyListAppend:
			if err := r.listAppend(mem.Ref(r.get(frame, int(a)).Payload), r.get(frame, int(b))); err != nil {
				return Value{}, err
			}
		case bytecode.OpPyGetItem:
			obj := r.get(frame, int(b))
			v, err := r.getItem(obj, r.get(frame, int(c)))
			if err != nil {
				return Value{}, err
			}
			if obj.Kind == model.KObj {
				r.fillSubscr(ic, ic.entry(at), obj, subscrGet)
			}
			r.set(frame, int(a), v)
		case bytecode.OpPySetItem:
			obj := r.get(frame, int(a))
			if err := r.setItem(obj, r.get(frame, int(b)), r.get(frame, int(c))); err != nil {
				return Value{}, err
			}
			if obj.Kind == model.KObj {
				r.fillSubscr(ic, ic.entry(at), obj, subscrSet)
			}
		case bytecode.OpPyGetIter:
			v, err := r.getIter(r.get(frame, int(b)))
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyForIter:
			var v Value
			var ok bool
			var err error
			if r.tracers != 0 {
				v, ok, err = r.nextTraced(top, r.get(frame, int(b)))
			} else {
				v, ok, err = r.next(r.get(frame, int(b)))
			}
			if err != nil {
				return Value{}, err
			}
			if !ok {
				pc = bytecode.WordTarget(w)
				break
			}
			r.set(frame, int(c), v)
		case bytecode.OpPyUnpack:
			src, n := r.get(frame, int(b)), int(c)
			if n <= unpackMax && (src.Kind == model.KTuple && r.tupleLen(mem.Ref(src.Payload)) == n || src.Kind == model.KList && r.listLen(mem.Ref(src.Payload)) == n) {
				var xs [unpackMax]Value
				for i := range n {
					if src.Kind == model.KTuple {
						xs[i] = r.tupleAt(mem.Ref(src.Payload), i)
					} else {
						xs[i] = r.listAt(mem.Ref(src.Payload), i)
					}
					r.incRef(xs[i])
				}
				for i := range n {
					r.set(frame, int(a)+i, xs[i])
				}
				for i := range n {
					r.decRef(xs[i])
				}
				break
			}
			xs, err := r.unpackExact(src, n)
			if err != nil {
				return Value{}, err
			}
			for i, x := range xs {
				r.set(frame, int(a)+i, x)
			}
		case bytecode.OpPyContains:
			obj := r.get(frame, int(c))
			in, err := r.contains(r.get(frame, int(b)), obj)
			if err != nil {
				return Value{}, err
			}
			if obj.Kind == model.KObj {
				r.fillSubscr(ic, ic.entry(at), obj, subscrContains)
			}
			r.set(frame, int(a), Bool(in))
		case bytecode.OpPyGetSlice:
			v, err := r.getSlice(r.get(frame, int(b)), r.get(frame, int(c)), r.get(frame, int(c)+1), r.get(frame, int(c)+2))
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyBuildSlice:
			v, err := r.newSlice(r.get(frame, int(b)), r.get(frame, int(b)+1), r.get(frame, int(b)+2))
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPySetSlice:
			if err := r.setSlice(r.get(frame, int(a)), r.get(frame, int(b)), r.get(frame, int(b)+1), r.get(frame, int(b)+2), r.get(frame, int(c))); err != nil {
				return Value{}, err
			}
		case bytecode.OpPyInPlaceAdd, bytecode.OpPyInPlaceMul, bytecode.OpPyInPlaceSub, bytecode.OpPyInPlaceOr, bytecode.OpPyInPlaceAnd, bytecode.OpPyInPlaceXor,
			bytecode.OpPyInPlaceMatMul, bytecode.OpPyInPlaceTrueDiv, bytecode.OpPyInPlaceFloorDiv, bytecode.OpPyInPlaceMod,
			bytecode.OpPyInPlacePow, bytecode.OpPyInPlaceLShift, bytecode.OpPyInPlaceRShift:
			x, y := r.get(frame, int(b)), r.get(frame, int(c))
			if x.Kind == model.KInt && y.Kind == model.KInt && (op == bytecode.OpPyInPlaceAdd || op == bytecode.OpPyInPlaceSub) {
				s := int64(x.Payload) + int64(y.Payload)
				if op == bytecode.OpPyInPlaceSub {
					s = int64(x.Payload) - int64(y.Payload)
				}
				if model.IsSmall(s) {
					p := r.slotPtr(slotOff(frame, int(a)))
					old := *p
					*p = Int(s)
					if mayCount(old.Kind) {
						r.decRef(old)
					}
					break
				}
			}
			if v, ok := floatArith(inPlaceBinary[op], x, y); ok {
				r.set(frame, int(a), v)
				break
			}
			v, err := r.inPlace(op, x, y)
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpBoxLocal:
			v, err := r.newBox(r.get(frame, int(a)))
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpGetBox:
			v := r.boxGet(uint32(r.get(frame, int(b)).Payload))
			if v.Kind == model.KUnbound {
				return Value{}, raise("UnboundLocalError", "cannot access local variable '%s' where it is not associated with a value", strs[c])
			}
			r.set(frame, int(a), v)
		case bytecode.OpSetBox:
			r.boxSet(uint32(r.get(frame, int(a)).Payload), r.get(frame, int(b)))
		case bytecode.OpGetUpval:
			v := r.boxGet(r.upvalBox(r.get(frame, int(r.pyFunc(fi).ClosureReg)), int(b)))
			if v.Kind == model.KUnbound {
				return Value{}, nameError(strs[c], fmt.Sprintf("cannot access free variable '%s' where it is not associated with a value in enclosing scope", strs[c]))
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyClassNS:
			r.set(frame, int(a), loc)
		case bytecode.OpPyClassDeref:
			if loc.Kind != 0 {
				if v, ok, err := r.nameGet(loc, strs[c]); err != nil {
					return Value{}, err
				} else if ok {
					r.set(frame, int(a), v)
					break
				}
			}
			v := r.boxGet(r.upvalBox(r.get(frame, int(r.pyFunc(fi).ClosureReg)), int(b)))
			if v.Kind == model.KUnbound {
				return Value{}, nameError(strs[c], fmt.Sprintf("cannot access free variable '%s' where it is not associated with a value in enclosing scope", strs[c]))
			}
			r.set(frame, int(a), v)
		case bytecode.OpSetUpval:
			r.boxSet(r.upvalBox(r.get(frame, int(r.pyFunc(fi).ClosureReg)), int(a)), r.get(frame, int(b)))
		case bytecode.OpPushHandler:
			*hs = append(*hs, handler{bytecode.WordTarget(w), b})
		case bytecode.OpPopHandler:
			if len(*hs) > 0 {
				*hs = (*hs)[:len(*hs)-1]
			}
		case bytecode.OpThrow:
			v := r.get(frame, int(a))
			if v.Kind != model.KExc {
				// A bare raise outside an except clause of its own function re-raises the
				// exception a caller is handling, as RAISE_VARARGS 0 reads the topmost one.
				if v = r.handledException(); v.Kind != model.KExc {
					return Value{}, raise("RuntimeError", "No active exception to reraise")
				}
			}
			if b != 0 {
				r.frames[top].pc = int(r.frames[top].handlerFrom)
			}
			return Value{}, r.reraise(v)
		case bytecode.OpPyAssertFail:
			var args []Value
			if b == 1 {
				args = []Value{r.get(frame, int(a))}
			}
			e, err := r.newExc(typeIDs["AssertionError"], args)
			if err != nil {
				return Value{}, err
			}
			return Value{}, r.excError(e)
		case bytecode.OpPyRaise:
			return Value{}, r.raiseValue(r.get(frame, int(a)), r.get(frame, int(b)), c == 1)
		case bytecode.OpPyExcMatch:
			ok, err := r.excMatch(r.get(frame, int(b)), r.get(frame, int(c)))
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), Bool(ok))
		case bytecode.OpPyGetAttr:
			e := ic.entry(at)
			if e >= 0 {
				if v, ok := r.attrFast(ic, e, r.get(frame, int(b))); ok {
					if p := r.slotPtr(slotOff(frame, int(a))); uncounted2(v.Kind, p.Kind) || r.quickStore(p, v) {
						*p = v
						quick = true
					} else {
						r.set(frame, int(a), v)
					}
					break
				}
			}
			v, err := r.getAttrAt(ic, e, r.get(frame, int(b)), strs[c])
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyIs:
			r.set(frame, int(a), Bool(r.get(frame, int(b)) == r.get(frame, int(c))))
		case bytecode.OpPyLoadMethod:
			e := ic.entry(at)
			if e >= 0 {
				if fn, self, ok := r.methodFast(ic, e, r.get(frame, int(b))); ok {
					p, q := r.slotPtr(slotOff(frame, int(a))), r.slotPtr(slotOff(frame, int(a)+1))
					if quick = (uncounted2(fn.Kind, p.Kind) || r.quickStore(p, fn)) && (uncounted2(self.Kind, q.Kind) || r.quickStore(q, self)); quick {
						*p, *q = fn, self
						break
					}
					r.set(frame, int(a), fn)
					r.set(frame, int(a)+1, self)
					break
				}
			}
			fn, self, err := r.loadMethodAt(ic, e, r.get(frame, int(b)), strs[c])
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), fn)
			r.set(frame, int(a)+1, self)
		case bytecode.OpPyCallMethod:
			if int(a) >= nlocals {
				r.set(frame, int(a), Value{})
			}
			if r.gcDue() {
				r.autoGC()
			}
			first := int(b) + 1
			if r.get(frame, first).Kind == model.KUnbound {
				first++
			}
			var v Value
			var err error
			if callee := r.get(frame, int(b)); callee.Kind == value.KindFunction {
				v, err = r.callFuncFrom(callee, frame, first, int(b)+1+int(c)-first)
			} else {
				v, err = r.callRegs(top, callee, frame, first, int(b)+1+int(c)-first)
			}
			if err != nil {
				return Value{}, err
			}
			r.clearRegs(frame, int(b), int(c)+1)
			r.set(frame, int(a), v)
			if err := r.switchPoint(); err != nil {
				return Value{}, err
			}
		case bytecode.OpPyCallKw:
			if int(a) >= nlocals {
				r.set(frame, int(a), Value{})
			}
			if r.gcDue() {
				r.autoGC()
			}
			npos, nkw := int(c&0xFF), int(c>>8&0x7F)
			first := int(b) + 1
			if c&0x8000 != 0 && r.get(frame, first).Kind == model.KUnbound {
				first++
			}
			r.fillCallKw(ic, ic.entry(at), frame, int(b), first, npos, nkw)
			v, err := r.callKwRegs(top, frame, int(b), first, npos, nkw)
			if err != nil {
				return Value{}, err
			}
			r.clearRegs(frame, int(b), 1+npos+2*nkw)
			r.set(frame, int(a), v)
			if err := r.switchPoint(); err != nil {
				return Value{}, err
			}
		case bytecode.OpPyCallEx:
			if int(a) >= nlocals {
				r.set(frame, int(a), Value{})
			}
			if r.gcDue() {
				r.autoGC()
			}
			var v Value
			var err error
			if callee := r.get(frame, int(b)); r.tracers != 0 && callee.Kind == model.KBuiltin {
				v, err = r.profileC(top, callee, func() (Value, error) { return r.callEx(callee, r.get(frame, int(b)+1), r.get(frame, int(b)+2)) })
			} else {
				v, err = r.callEx(callee, r.get(frame, int(b)+1), r.get(frame, int(b)+2))
			}
			if err != nil {
				return Value{}, err
			}
			r.clearRegs(frame, int(b), 3)
			r.set(frame, int(a), v)
			if err := r.switchPoint(); err != nil {
				return Value{}, err
			}
		case bytecode.OpPyMakeFunc:
			v, err := r.makeFunc(fi, frame, u.base+int(b), r.get(frame, int(c)), r.get(frame, int(c)+1))
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyListExtend:
			xs, err := r.items(r.get(frame, int(b)))
			if err != nil {
				if pe, ok := err.(*PyError); ok && pe.Type == "TypeError" {
					return Value{}, raise("TypeError", "Value after * must be an iterable, not %s", r.typeName(r.get(frame, int(b))))
				}
				return Value{}, err
			}
			l := mem.Ref(r.get(frame, int(a)).Payload)
			for _, x := range xs {
				if err := r.listAppend(l, x); err != nil {
					return Value{}, err
				}
			}
		case bytecode.OpPyFormat:
			v, err := r.convert(r.get(frame, int(b)), " sra"[c&3])
			if err != nil {
				return Value{}, err
			}
			spec := ""
			if c&4 != 0 {
				spec = r.m.ReadString(mem.Ref(r.get(frame, int(b)+1).Payload))
			}
			s, err := r.format(v, spec)
			if err != nil {
				return Value{}, err
			}
			if v, err = r.newStr(s); err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyBuildString:
			var sb strings.Builder
			for i := 0; i < int(c); i++ {
				sb.WriteString(r.m.ReadString(mem.Ref(r.get(frame, int(b)+i).Payload)))
			}
			v, err := r.newStr(sb.String())
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyYield:
			y := yieldSignal{v: r.get(frame, int(b)), pc: pc, wrapped: c&bytecode.PyYieldWrapped != 0}
			if nat != nil && nat.native[at] && len(*hs) == 0 && r.tracers == 0 && pf.Generator && !pf.Coroutine {
				// Its template parks the frame so too: machine code can resume it there.
				y.native, y.dst = uint32(nat.offs[pc]), a
			}
			return Value{}, r.yielded(y)
		case bytecode.OpPyYieldFrom:
			sub := r.get(frame, int(b))
			v, done, err := r.delegate(sub, r.get(frame, int(a)))
			if err != nil {
				return Value{}, err
			}
			if !done {
				return Value{}, r.yielded(yieldSignal{v: v, pc: pc - 1, from: true})
			}
			r.set(frame, int(a), v)
			if r.tracers != 0 && (isGenLike(sub) || sub.Kind == model.KAGenAwait) {
				if err := r.traceStopIteration(top, v); err != nil {
					return Value{}, err
				}
			}
		case bytecode.OpPyMatchSeq:
			v, err := r.matchSeq(r.get(frame, int(b)), int(c&0x7F), int(c>>7&0x7F), int(c>>14))
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyMatchMap:
			v, err := r.matchMap(r.get(frame, int(b)), r.get(frame, int(c)), r.get(frame, int(c)+1).Payload != 0)
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyMatchClass:
			v, err := r.matchClass(r.get(frame, int(b)), r.get(frame, int(b)+1), int(int64(r.get(frame, int(b)+2).Payload)), r.get(frame, int(b)+3))
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyUnpackEx:
			src := r.get(frame, int(a))
			xs, err := r.items(src)
			if err != nil {
				if pe, ok := err.(*PyError); ok && pe.Type == "TypeError" {
					return Value{}, raise("TypeError", "cannot unpack non-iterable %s object", r.typeName(src))
				}
				return Value{}, err
			}
			before, after := int(c), int(b)
			if len(xs) < before+after {
				return Value{}, raise("ValueError", "not enough values to unpack (expected at least %d, got %d)", before+after, len(xs))
			}
			mid, err := r.newList(append([]Value(nil), xs[before:len(xs)-after]...))
			if err != nil {
				return Value{}, err
			}
			for i, x := range xs[:before] {
				r.set(frame, int(a)+i, x)
			}
			r.set(frame, int(a)+before, mid)
			for i, x := range xs[len(xs)-after:] {
				r.set(frame, int(a)+before+1+i, x)
			}
		case bytecode.OpPyToTuple:
			xs, err := r.items(r.get(frame, int(b)))
			if err != nil {
				return Value{}, err
			}
			t, err := r.newTuple(xs)
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), t)
		case bytecode.OpPySetUpdate:
			if err := r.setUpdate(mem.Ref(r.get(frame, int(a)).Payload), r.get(frame, int(b))); err != nil {
				return Value{}, err
			}
		case bytecode.OpPyDictUpdate:
			if err := r.mappingUpdate(mem.Ref(r.get(frame, int(a)).Payload), r.get(frame, int(b))); err != nil {
				return Value{}, err
			}
		case bytecode.OpPyAwaitable:
			v, err := r.awaitable(r.get(frame, int(b)))
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyGetAIter:
			v, err := r.getAIter(r.get(frame, int(b)))
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyGetANext:
			v, err := r.asyncCall(r.get(frame, int(b)), "__anext__", "'async for' requires an iterator with __anext__ method, got %s")
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyAWithEnter:
			aw, exit, err := r.aWithEnter(r.get(frame, int(b)))
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(c), exit)
			r.set(frame, int(a), aw)
		case bytecode.OpPyAWithExit:
			v, err := r.callAwaitable(r.get(frame, int(b)), []Value{None, None, None})
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyAWithExc:
			exc := r.get(frame, int(c))
			v, err := r.callAwaitable(r.get(frame, int(b)), []Value{r.classOf(exc), exc, r.excField(mem.Ref(exc.Payload), excTracebackF)})
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
			// The await may suspend, so OpPyReraise finds the handler's entry in the register
			// after the exception's.
			r.set(frame, int(c)+1, Int(int64(r.frames[top].handlerFrom)))
		case bytecode.OpPyIntrinsic:
			in := bytecode.PyIntrinsics[c]
			args := make([]Value, in.Argc)
			for i := range args {
				args[i] = r.get(frame, int(b)+i)
			}
			if fn, ok := globalBuiltins[in.Name]; ok && strings.HasPrefix(in.Name, "__exceptstar_") {
				v, err := r.call(Value{Kind: model.KBuiltin, Payload: uint64(fn)}, args)
				if err != nil {
					return Value{}, err
				}
				r.set(frame, int(a), v)
				break
			}
			if c == bytecode.PyIntrBaseException {
				r.set(frame, int(a), typeValue(typeIDs["BaseException"]))
				break
			}
			if c == bytecode.PyIntrFrozenSet {
				v := args[0]
				v.Kind = model.KFrozenSet
				r.set(frame, int(a), v)
				break
			}
			v, err := r.typingIntrinsic(c, args)
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyReraise:
			suppress, err := r.truth(r.get(frame, int(a)))
			if err != nil {
				return Value{}, err
			}
			if !suppress {
				r.frames[top].pc = int(int64(r.get(frame, int(b)+1).Payload))
				return Value{}, r.reraise(r.get(frame, int(b)))
			}
		case bytecode.OpPyImport:
			name := strs[b]
			if strings.HasPrefix(name, ".") {
				var err error
				if name, err = r.resolveRelative(name, g); err != nil {
					return Value{}, err
				}
			}
			m, err := r.importModule(name)
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), m)
		case bytecode.OpPyImportFrom:
			v, err := r.importFrom(r.get(frame, int(b)), strs[c])
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpPyImportStar:
			if err := r.importStar(r.get(frame, int(a)), g, loc); err != nil {
				return Value{}, err
			}
		case bytecode.OpPyDelItem:
			if err := r.delItem(r.get(frame, int(a)), r.get(frame, int(b))); err != nil {
				return Value{}, err
			}
		case bytecode.OpPyDelSlice:
			if err := r.delSlice(r.get(frame, int(a)), r.get(frame, int(b)), r.get(frame, int(b)+1), r.get(frame, int(b)+2)); err != nil {
				return Value{}, err
			}
		case bytecode.OpPyDelAttr:
			if err := r.delAttr(r.get(frame, int(a)), strs[b]); err != nil {
				return Value{}, err
			}
		case bytecode.OpPyDelGlobal:
			if loc.Kind != 0 && c == 0 {
				k, err := r.newStr(strs[a])
				if err != nil {
					return Value{}, err
				}
				if err := r.delItem(loc, k); err != nil {
					if r.errIs(err, "KeyError") {
						err = nameError(strs[a], fmt.Sprintf("name '%s' is not defined", strs[a]))
					}
					return Value{}, err
				}
				break
			}
			if g != 0 {
				k, err := r.newStr(strs[a])
				if err != nil {
					return Value{}, err
				}
				if ok, err := r.dictDelete(g, k); err != nil || !ok {
					if err == nil {
						err = nameError(strs[a], fmt.Sprintf("name '%s' is not defined", strs[a]))
					}
					return Value{}, err
				}
				break
			}
			if u.base != 0 {
				k, err := r.newStr(strs[a])
				if err != nil {
					return Value{}, err
				}
				if err := r.globalsDelItem(k); err != nil {
					return Value{}, nameError(strs[a], fmt.Sprintf("name '%s' is not defined", strs[a]))
				}
				break
			}
			if !r.bound(int(a)) {
				return Value{}, nameError(strs[a], fmt.Sprintf("name '%s' is not defined", strs[a]))
			}
			r.setGlobalAt(int(a), Value{})
		case bytecode.OpPyWithEnter:
			mgr := r.get(frame, int(b))
			enter, ok1 := r.special(mgr, "__enter__")
			exit, ok2 := r.special(mgr, "__exit__")
			if !ok1 && !ok2 {
				enter, ok1 = r.builtinSpecial(mgr, "__enter__")
				exit, ok2 = r.builtinSpecial(mgr, "__exit__")
			}
			if !ok1 {
				return Value{}, raise("TypeError", "'%s' object does not support the context manager protocol", r.typeName(mgr))
			}
			if !ok2 {
				return Value{}, raise("TypeError", "'%s' object does not support the context manager protocol (missed __exit__ method)", r.typeName(mgr))
			}
			v, bound, err := r.withEnter(mgr, enter, exit)
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(c), bound)
			r.set(frame, int(a), v)
		case bytecode.OpPyWithExit:
			if _, err := r.call(r.get(frame, int(a)), []Value{None, None, None}); err != nil {
				return Value{}, err
			}
		case bytecode.OpPyWithExc:
			exc := r.get(frame, int(b))
			res, err := r.call(r.get(frame, int(a)), []Value{r.classOf(exc), exc, r.excField(mem.Ref(exc.Payload), excTracebackF)})
			if err != nil {
				return Value{}, err
			}
			suppress, err := r.truth(res)
			if err != nil {
				return Value{}, err
			}
			if !suppress {
				r.frames[top].pc = int(r.frames[top].handlerFrom)
				return Value{}, r.reraise(exc)
			}
		case bytecode.OpPyDictMerge:
			if err := r.dictMerge(mem.Ref(r.get(frame, int(a)).Payload), r.get(frame, int(b)), r.get(frame, int(a)-2)); err != nil {
				return Value{}, err
			}
		case bytecode.OpPySetAttr:
			if err := r.setAttrAt(ic, ic.entry(pc-1), r.get(frame, int(a)), strs[b], r.get(frame, int(c))); err != nil {
				return Value{}, err
			}
		case bytecode.OpPyMakeClass:
			var kw Value
			if c == 1 {
				kw = r.get(frame, int(b)+3)
			}
			cls, err := r.classStatement(r.get(frame, int(b)), r.get(frame, int(b)+1), r.get(frame, int(b)+2), kw)
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), cls)
		case bytecode.OpPyNamespace:
			d, err := r.newDict()
			if err != nil {
				return Value{}, err
			}
			for i := 0; i < int(c); i++ {
				if v := r.get(frame, int(b)+2*i+1); v.Kind != model.KUnbound {
					if err := r.dictSet(mem.Ref(d.Payload), r.get(frame, int(b)+2*i), v); err != nil {
						return Value{}, err
					}
				}
			}
			r.set(frame, int(a), d)
		case bytecode.OpPyClassGet:
			v := r.get(frame, int(b))
			if v.Kind == model.KUnbound {
				var err error
				if v, err = r.globalIn(u, g, int(c)); err != nil {
					return Value{}, err
				}
			}
			r.set(frame, int(a), v)
		case bytecode.OpPySuperMethod:
			fn, self, err := r.superMethod(ic, ic.entry(at), r.get(frame, int(b)), r.get(frame, int(b)+1), r.get(frame, int(b)+2), strs[c])
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), fn)
			r.set(frame, int(a)+1, self)
		case bytecode.OpPySuper:
			if fn := r.get(frame, int(b)); fn != typeValue(tySuper) {
				v, err := r.call(fn, nil)
				if err != nil {
					return Value{}, err
				}
				r.set(frame, int(a), v)
				break
			}
			if c == 0 {
				return Value{}, raise("RuntimeError", "super(): no arguments")
			}
			cls := r.get(frame, int(b)+2)
			if cls == None {
				return Value{}, raise("RuntimeError", "super(): __class__ cell not found")
			}
			if !isClass(cls) {
				return Value{}, raise("RuntimeError", "super(): __class__ is not a type (%s)", r.typeName(cls))
			}
			self := r.get(frame, int(b)+1)
			if !r.isSubclass(r.classOf(self), cls) && !(isClass(self) && r.isSubclass(self, cls)) {
				return Value{}, raise("TypeError", "super(type, obj): obj must be an instance or subtype of type")
			}
			v, err := r.newMethod(model.KSuper, cls, self)
			if err != nil {
				return Value{}, err
			}
			r.set(frame, int(a), v)
		case bytecode.OpReturn:
			return r.get(frame, int(a)), nil
		case bytecode.OpPyRangeGuard:
			if r.get(frame, int(b)) != typeValue(tyRange) || !isIntLike(r.get(frame, int(b)+1)) || !isIntLike(r.get(frame, int(b)+2)) {
				pc = bytecode.WordTarget(w)
			}
		case bytecode.OpPyCheckBound:
			if r.get(frame, int(a)).Kind == model.KUnbound {
				return Value{}, raise("UnboundLocalError", "cannot access local variable '%s' where it is not associated with a value", strs[b])
			}
		default:
			return Value{}, fmt.Errorf("py: %v cannot run here", op)
		}
		if quick && fast {
			// The prologue's work for the next instruction, when only uncounted temporaries die; a
			// counted one leaves the rest to it.
			done := true
			for d := dws[at]; d != 0; d >>= 16 {
				if d&0xFFFF == 0xFFFF {
					done = false
					break
				}
				p := r.slotPtr(slotOff(frame, int(d&0xFFFF)-1))
				if mayCount((*p).Kind) {
					done = false
					break
				}
				*p = Value{}
			}
			if done {
				if nat == nil || !nat.start[pc] {
					last = pc
					fr.pc = pc
					goto dispatch
				}
				last = -1 // released: the prologue enters the island at pc
			}
		}
	}
}

// The program's globals are an elements cell with a slot per name of the artifact's Strings, an
// unbound name a hole there (docs/56 §7.44 step 8b); here an unbound name reads as the zero Value.
func (r *Runtime) globalAt(name int) Value {
	v := value.FromPair(r.m.ReadSlot(heap.ElemAddr(uint32(r.globals), uint32(name))))
	if v.IsMissing() {
		return Value{}
	}
	return v
}

func (r *Runtime) setGlobalAt(name int, v Value) {
	if v.Kind == model.KUnbound {
		v = value.Hole
	}
	r.barrier(r.globals, v)
	at := heap.ElemAddr(uint32(r.globals), uint32(name))
	r.recount(value.FromPair(r.m.ReadSlot(at)), v)
	r.m.WriteSlot(at, v.Pair())
}

// globalIn reads global name (an index into unit u's strings) from globals g, 0 for the program's
// slot table (by index from the program's own code, by name from other units), then the builtins.
// setName stores v as name Strings[name] in the running code's namespace: the locals mapping exec
// or a class body runs in, else its globals.
func (r *Runtime) setName(u *codeUnit, g mem.Ref, loc Value, strs []string, name int, v Value) error {
	switch {
	case loc.Kind != 0:
		k, err := r.newStr(strs[name])
		if err != nil {
			return err
		}
		return r.setItem(loc, k, v)
	case g != 0:
		return r.dictSetStr(g, strs[name], v)
	case u.base != 0:
		k, err := r.newStr(strs[name])
		if err != nil {
			return err
		}
		return r.globalsSetItem(k, v)
	}
	r.setGlobalAt(name, v)
	return nil
}

func (r *Runtime) globalIn(u *codeUnit, g mem.Ref, name int) (Value, error) {
	if g == 0 {
		if u.base == 0 {
			return r.global(name)
		}
		v, err := r.globalGet(u.art.Strings[name])
		if err != nil || v.Kind != 0 {
			return v, err
		}
		return r.frameBuiltin(u.art.Strings[name])
	}
	if v, ok := r.dictGetStr(g, u.art.Strings[name]); ok {
		return v, nil
	}
	return r.frameBuiltin(u.art.Strings[name])
}

func (r *Runtime) global(name int) (Value, error) {
	if v := r.globalAt(name); v.Kind != model.KUnbound {
		return v, nil
	}
	if v, ok, err := r.mainDefault(r.art.Strings[name]); ok || err != nil {
		return v, err
	}
	return r.frameBuiltin(r.art.Strings[name])
}

// frameBuiltin is what a name the running frame's globals lack reads: its builtins (docs/56 §7.96).
func (r *Runtime) frameBuiltin(name string) (Value, error) {
	if len(r.frames) > 0 {
		if b := r.frames[len(r.frames)-1].builtins; b != 0 {
			if v, ok := r.dictGetStr(b, name); ok {
				return v, nil
			}
			return Value{}, nameError(name, fmt.Sprintf("name '%s' is not defined", name))
		}
	}
	return r.builtinGlobal(name)
}

// builtinGlobal is what an unbound global name reads: the builtins module's dict once the module
// exists, so what a program assigns or deletes there counts, else the builtin type, constant or
// function of that name. The compiler's own helpers are always the native ones.
func (r *Runtime) builtinGlobal(name string) (Value, error) {
	if r.builtinsDict != 0 && !strings.HasPrefix(name, "__exceptstar_") {
		if v, ok := r.dictGetStr(r.builtinsDict, name); ok {
			return v, nil
		}
		return Value{}, nameError(name, fmt.Sprintf("name '%s' is not defined", name))
	}
	return r.nativeBuiltin(name)
}

// nativeBuiltin is the builtin type, constant or function a name reads.
func (r *Runtime) nativeBuiltin(name string) (Value, error) {
	if id, ok := typeIDs[name]; ok && isBuiltinType(name, id) {
		return typeValue(id), nil
	}
	switch name {
	case "NotImplemented":
		return Value{Kind: model.KNotImplemented, Payload: 0}, nil
	case "Ellipsis":
		return Value{Kind: model.KEllipsis, Payload: 0}, nil
	case "__debug__":
		return Bool(true), nil
	}
	if id, ok := globalBuiltins[name]; ok {
		return Value{Kind: model.KBuiltin, Payload: uint64(id)}, nil
	}
	return Value{}, nameError(name, fmt.Sprintf("name '%s' is not defined", name))
}

// bound reports whether module name is bound.
func (r *Runtime) bound(name int) bool { return r.globalAt(name).Kind != model.KUnbound }

var binNames = map[bytecode.Op]string{
	bytecode.OpPyAdd: "+", bytecode.OpPySub: "-", bytecode.OpPyMul: "*",
	bytecode.OpPyTrueDiv: "/", bytecode.OpPyFloorDiv: "//", bytecode.OpPyMod: "%",
	bytecode.OpPyPow: "** or pow()", bytecode.OpPyLShift: "<<", bytecode.OpPyRShift: ">>",
	bytecode.OpPyAnd: "&", bytecode.OpPyOr: "|", bytecode.OpPyXor: "^", bytecode.OpPyMatMul: "@",
}

func (r *Runtime) binary(op bytecode.Op, a, b Value) (Value, error) {
	if v, ok, err := r.proxyBinary(op, a, b); ok {
		return v, err
	}
	if a.Kind == model.KInt && b.Kind == model.KInt {
		x, y := int64(a.Payload), int64(b.Payload)
		switch op {
		case bytecode.OpPyAdd:
			if s := x + y; model.IsSmall(s) {
				return Int(s), nil
			}
		case bytecode.OpPySub:
			if s := x - y; model.IsSmall(s) {
				return Int(s), nil
			}
		case bytecode.OpPyMul:
			hi, lo := bits.Mul64(uint64(abs(x)), uint64(abs(y)))
			if hi == 0 && lo <= model.MaxSmall {
				p := int64(lo)
				if (x < 0) != (y < 0) {
					p = -p
				}
				return Int(p), nil
			}
		case bytecode.OpPyFloorDiv, bytecode.OpPyMod:
			if y == 0 {
				return Value{}, raise("ZeroDivisionError", intDivZeroMsg(op))
			}
			q, m := x/y, x%y
			if m != 0 && (m < 0) != (y < 0) {
				q--
				m += y
			}
			if op == bytecode.OpPyMod {
				return Int(m), nil
			}
			if model.IsSmall(q) {
				return Int(q), nil
			}
		case bytecode.OpPyTrueDiv:
			if y == 0 {
				return Value{}, raise("ZeroDivisionError", "division by zero")
			}
			if abs(x) < 1<<53 && abs(y) < 1<<53 {
				return Float(float64(x) / float64(y)), nil
			}
		}
	}
	// A subclass's own __rmod__ goes before str's and bytes' % (binary_op1).
	if op == bytecode.OpPyMod && (a.Kind == value.KindString || a.Kind == model.KBytes || a.Kind == model.KByteArray) &&
		isInstance(b) && r.isSubclass(r.classOf(b), r.classOf(a)) {
		if rev, ok := r.special(b, "__rmod__"); ok && rev.Kind != model.KBuiltin {
			if v, err := r.callSpecial(rev, b, a); err != nil || v.Kind != model.KNotImplemented {
				return v, err
			}
		}
	}
	if op == bytecode.OpPyMod && a.Kind == value.KindString {
		return r.percent(r.m.ReadString(mem.Ref(a.Payload)), b)
	}
	if op == bytecode.OpPyMod && (a.Kind == model.KBytes || a.Kind == model.KByteArray) {
		s, err := r.bytesPercent(r.bytesOf(a), b)
		if err != nil {
			return Value{}, err
		}
		return r.newBytesKind(a.Kind, s)
	}
	if isInstance(a) || isInstance(b) {
		if v, ok, err := r.objBinary(op, a, b); ok {
			return v, err
		}
		if op == bytecode.OpPyAdd && isBytesLike(a) && r.isBuffer(b) {
			v, _, err := r.bytesBinary(op, a, b)
			return v, err
		}
		return Value{}, r.binaryTypeError(op, a, b)
	}
	if op == bytecode.OpPyMatMul {
		// No builtin type implements @.
		return Value{}, r.binaryTypeError(op, a, b)
	}
	if a.Kind == model.KComplex || b.Kind == model.KComplex {
		if v, ok, err := r.complexBinary(op, a, b); ok {
			return v, err
		}
	}
	if op == bytecode.OpPyOr {
		if v, ok, err := r.union(a, b); ok {
			return v, err
		}
	}
	if isBitOp(op) {
		switch {
		case a.Kind == model.KBool && b.Kind == model.KBool && op != bytecode.OpPyLShift && op != bytecode.OpPyRShift:
			v, _, err := smallBits(op, int64(a.Payload), int64(b.Payload))
			return Bool(v.Payload != 0), err
		case a.Kind != value.KindBigInt && b.Kind != value.KindBigInt && isIntLike(a) && isIntLike(b):
			if v, ok, err := smallBits(op, int64(a.Payload), int64(b.Payload)); ok {
				return v, err
			}
			fallthrough
		case isIntLike(a) && isIntLike(b):
			return r.bigBits(op, r.bigOf(a), r.bigOf(b))
		}
	} else if op == bytecode.OpPyPow {
		if (a.Kind == model.KFloat || isIntLike(a)) && (b.Kind == model.KFloat || isIntLike(b)) {
			return r.pow(a, b)
		}
	} else if isIntLike(a) && isIntLike(b) {
		return r.bigBinary(op, r.bigOf(a), r.bigOf(b))
	}
	if (a.Kind == model.KFloat || isIntLike(a)) && (b.Kind == model.KFloat || isIntLike(b)) && !isBitOp(op) && op != bytecode.OpPyPow {
		x, err := r.floatOperand(a)
		if err != nil {
			return Value{}, err
		}
		y, err := r.floatOperand(b)
		if err != nil {
			return Value{}, err
		}
		return floatBinary(op, x, y)
	}
	if v, ok, err := r.viewBinary(op, a, b); ok {
		return v, err
	}
	if v, ok, err := r.seqBinary(op, a, b); ok {
		return v, err
	}
	switch {
	case isAnySet(a) && isAnySet(b) && (op == bytecode.OpPyOr || op == bytecode.OpPyAnd || op == bytecode.OpPySub || op == bytecode.OpPyXor):
		return r.setBinary(binNames[op], a, b, false)
	case (a.Kind == model.KDict || a.Kind == model.KGlobals) && (b.Kind == model.KDict || b.Kind == model.KGlobals) && op == bytecode.OpPyOr:
		d, err := r.dictCopyOf(a)
		if err != nil {
			return Value{}, err
		}
		return d, r.update(mem.Ref(d.Payload), b)
	}
	return Value{}, r.binaryTypeError(op, a, b)
}

// repeatLimit refuses seq repeated n times, units long (CPython's length) and size bytes each
// time: a length past PY_SSIZE_T_MAX is an OverflowError for str and bytes and a MemoryError for
// the rest, as their sq_repeat say, and a result past the memory budget is a MemoryError.
func (r *Runtime) repeatLimit(seq Value, n, units, size int64) error {
	if units > 0 && n > math.MaxInt64/units {
		switch seq.Kind {
		case value.KindString:
			return raise("OverflowError", "repeated string is too long")
		case model.KBytes:
			return raise("OverflowError", "repeated bytes are too long")
		}
		return raise("MemoryError", "")
	}
	if size > 0 && n > int64(r.opts.MemCap)/size {
		return raise("MemoryError", "")
	}
	return nil
}

// sizeLimit refuses a result of size bytes past the memory budget, a MemoryError, before Go builds it.
func (r *Runtime) sizeLimit(size int64) error {
	if size > int64(r.opts.MemCap) {
		return raise("MemoryError", "")
	}
	return nil
}

// isBuiltinSeq says v is a value of a builtin type with sq_repeat.
func isBuiltinSeq(v Value) bool {
	switch v.Kind {
	case value.KindString, model.KList, model.KTuple, model.KBytes, model.KByteArray:
		return true
	}
	return false
}

// binaryTypeError is the TypeError for operands no implementation took: a sequence repeated by a
// non-int says so, as CPython's sq_repeat does.
func (r *Runtime) binaryTypeError(op bytecode.Op, a, b Value) error {
	if op == bytecode.OpPyAdd {
		// The left operand's sq_concat refuses the right one, as CPython's do.
		switch {
		case a.Kind == model.KList || a.Kind == model.KTuple || a.Kind == value.KindString:
			return raise("TypeError", "can only concatenate %s (not \"%s\") to %s", r.typeName(a), r.typeName(b), r.typeName(a))
		case a.Kind == model.KBytes || a.Kind == model.KByteArray:
			return raise("TypeError", "can't concat %s to %s", r.typeName(b), r.typeName(a))
		}
	}
	if op == bytecode.OpPyMul {
		switch {
		case isBuiltinSeq(a) && !isIntLike(b):
			return raise("TypeError", "can't multiply sequence by non-int of type '%s'", r.typeName(b))
		case isBuiltinSeq(b) && !isIntLike(a):
			return raise("TypeError", "can't multiply sequence by non-int of type '%s'", r.typeName(a))
		}
	}
	return raise("TypeError", "unsupported operand type(s) for %s: '%s' and '%s'", binNames[op], r.typeName(a), r.typeName(b))
}

// seqBinary is + on two sequences of one type and * of a sequence by an int, in either order.
func (r *Runtime) seqBinary(op bytecode.Op, a, b Value) (Value, bool, error) {
	if op == bytecode.OpPyMul && (isBuiltinSeq(a) && b.Kind == value.KindBigInt || isBuiltinSeq(b) && a.Kind == value.KindBigInt) {
		seq, count := a, b
		if b.Kind != value.KindBigInt {
			seq, count = b, a
		}
		n := r.bigOf(count)
		switch {
		case !n.IsInt64():
			return Value{}, true, raise("OverflowError", "cannot fit 'int' into an index-sized integer")
		case n.Sign() < 0:
			return r.seqBinary(op, seq, Int(0))
		}
		units, err := r.length(seq)
		if err != nil {
			return Value{}, true, err
		}
		if units == 0 {
			return r.seqBinary(op, seq, Int(1))
		}
		return Value{}, true, r.repeatLimit(seq, n.Int64(), int64(units), int64(units))
	}
	if v, ok, err := r.bytesBinary(op, a, b); ok {
		return v, true, err
	}
	seq := func(v Value) bool {
		return v.Kind == value.KindString || v.Kind == model.KList || v.Kind == model.KTuple
	}
	build := func(kind uint64, xs []Value) (Value, error) {
		if kind == model.KList {
			return r.newList(xs)
		}
		return r.newTuple(xs)
	}
	switch {
	case op == bytecode.OpPyAdd && seq(a) && a.Kind == b.Kind:
		// An immutable sequence concatenated with an empty one is the other operand itself, as in CPython.
		if a.Kind != model.KList {
			if n, _ := r.length(b); n == 0 {
				return a, true, nil
			}
			if n, _ := r.length(a); n == 0 {
				return b, true, nil
			}
		}
		if a.Kind == value.KindString {
			v, err := r.newStr(r.m.ReadString(mem.Ref(a.Payload)) + r.m.ReadString(mem.Ref(b.Payload)))
			return v, true, err
		}
		x, _ := r.items(a)
		y, _ := r.items(b)
		v, err := build(a.Kind, append(append([]Value(nil), x...), y...))
		return v, true, err
	case op == bytecode.OpPyMul && seq(a) && (b.Kind == model.KInt || b.Kind == model.KBool):
	case op == bytecode.OpPyMul && seq(b) && (a.Kind == model.KInt || a.Kind == model.KBool):
		a, b = b, a
	default:
		return Value{}, false, nil
	}
	n := max(int64(b.Payload), 0)
	if n == 1 && a.Kind != model.KList {
		return a, true, nil
	}
	if a.Kind == value.KindString {
		s := r.m.ReadString(mem.Ref(a.Payload))
		if err := r.repeatLimit(a, n, int64(runeCount(s)), int64(len(s))); err != nil {
			return Value{}, true, err
		}
		v, err := r.newStr(strings.Repeat(s, int(n)))
		return v, true, err
	}
	x, _ := r.items(a)
	if err := r.repeatLimit(a, n, int64(len(x)), int64(len(x))*mem.SlotSize); err != nil {
		return Value{}, true, err
	}
	out := make([]Value, 0, int(n)*len(x))
	for range n {
		out = append(out, x...)
	}
	v, err := build(a.Kind, out)
	return v, true, err
}

func abs(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

func (r *Runtime) bigBinary(op bytecode.Op, x, y *big.Int) (Value, error) {
	z := new(big.Int)
	switch op {
	case bytecode.OpPyAdd:
		z.Add(x, y)
	case bytecode.OpPySub:
		z.Sub(x, y)
	case bytecode.OpPyMul:
		z.Mul(x, y)
	case bytecode.OpPyFloorDiv, bytecode.OpPyMod:
		if y.Sign() == 0 {
			return Value{}, raise("ZeroDivisionError", intDivZeroMsg(op))
		}
		m := new(big.Int)
		z.DivMod(x, y, m) // Euclidean: m >= 0
		if m.Sign() != 0 && y.Sign() < 0 {
			z.Sub(z, big.NewInt(1))
			m.Add(m, y)
		}
		if op == bytecode.OpPyMod {
			z = m
		}
	case bytecode.OpPyTrueDiv:
		if y.Sign() == 0 {
			return Value{}, raise("ZeroDivisionError", "division by zero")
		}
		f, _ := new(big.Rat).SetFrac(x, y).Float64()
		if math.IsInf(f, 0) {
			return Value{}, raise("OverflowError", "integer division result too large for a float")
		}
		if f == 0 && (x.Sign() < 0) != (y.Sign() < 0) {
			f = math.Copysign(0, -1)
		}
		return Float(f), nil
	}
	return r.newBig(z)
}

func (r *Runtime) toFloat(v Value) float64 {
	switch v.Kind {
	case model.KFloat:
		return math.Float64frombits(v.Payload)
	case model.KInt, model.KBool:
		return float64(int64(v.Payload))
	}
	f, _ := new(big.Float).SetInt(r.bigOf(v)).Float64()
	return f
}

// floatOperand is v, an int or a float, as the float an arithmetic operator takes it as: an int past
// the range of a float raises OverflowError, as PyLong_AsDouble does.
func (r *Runtime) floatOperand(v Value) (float64, error) {
	if v.Kind != value.KindBigInt {
		return r.toFloat(v), nil
	}
	f, acc := new(big.Float).SetInt(r.bigOf(v)).Float64()
	if math.IsInf(f, 0) && acc != big.Exact {
		return 0, raise("OverflowError", "int too large to convert to float")
	}
	return f, nil
}

func floatBinary(op bytecode.Op, x, y float64) (Value, error) {
	switch op {
	case bytecode.OpPyAdd:
		return Float(x + y), nil
	case bytecode.OpPySub:
		return Float(x - y), nil
	case bytecode.OpPyMul:
		return Float(x * y), nil
	case bytecode.OpPyTrueDiv:
		if y == 0 {
			return Value{}, raise("ZeroDivisionError", "float division by zero")
		}
		return Float(x / y), nil
	}
	if y == 0 {
		if op == bytecode.OpPyFloorDiv {
			return Value{}, raise("ZeroDivisionError", "float floor division by zero")
		}
		return Value{}, raise("ZeroDivisionError", "float modulo")
	}
	mod := math.Mod(x, y)
	div := (x - mod) / y
	if mod != 0 {
		if (y < 0) != (mod < 0) {
			mod += y
			div -= 1
		}
	} else {
		mod = math.Copysign(0, y)
	}
	if op == bytecode.OpPyMod {
		return Float(mod), nil
	}
	if div == 0 {
		return Float(math.Copysign(0, x/y)), nil
	}
	fd := math.Floor(div)
	if div-fd > 0.5 {
		fd++
	}
	return Float(fd), nil
}

func (r *Runtime) compare(op bytecode.Op, a, b Value) (bool, error) {
	num := func(v Value) bool { return v.Kind == model.KFloat || isIntLike(v) }
	if isInstance(a) || isInstance(b) {
		if err := r.enterC(" in comparison"); err != nil {
			return false, err
		}
		defer r.leaveC()
		v, err := r.richCompare(op, a, b)
		if err != nil {
			return false, err
		}
		return r.truth(v)
	}
	if res, ok, err := r.viewCompare(op, a, b); ok {
		return res, err
	}
	if a.Kind == value.KindBox && b.Kind == value.KindBox {
		return r.cellCompare(op, a, b)
	}
	if (op == bytecode.OpPyEq || op == bytecode.OpPyNe) && !(num(a) && num(b)) {
		eq, err := r.equal(a, b)
		return eq == (op == bytecode.OpPyEq), err
	}
	var c int
	switch {
	case a.Kind == model.KInt && b.Kind == model.KInt:
		x, y := int64(a.Payload), int64(b.Payload)
		c = cmp3(x < y, x > y)
	case isIntLike(a) && isIntLike(b):
		c = r.bigOf(a).Cmp(r.bigOf(b))
	case (a.Kind == model.KFloat || isIntLike(a)) && (b.Kind == model.KFloat || isIntLike(b)):
		x, y := r.exactFloat(a), r.exactFloat(b)
		if x == nil || y == nil { // NaN: unordered
			return op == bytecode.OpPyNe, nil
		}
		c = x.Cmp(y)
	case a.Kind == value.KindString && b.Kind == value.KindString:
		c = strings.Compare(r.m.ReadString(mem.Ref(a.Payload)), r.m.ReadString(mem.Ref(b.Payload)))
	case isBytesLike(a) && isBytesLike(b):
		c = strings.Compare(r.bytesOf(a), r.bytesOf(b))
	case a.Kind == model.KComplex || b.Kind == model.KComplex:
		return false, raise("TypeError", "'%s' not supported between instances of '%s' and '%s'", cmpNames[op], r.typeName(a), r.typeName(b))
	case isAnySet(a) && isAnySet(b):
		return r.setCompare(cmpNames[op], a, b)
	case a.Kind == model.KCmpKey && b.Kind == model.KCmpKey:
		res, err := r.call(r.cs(a, 0), []Value{r.cs(a, 1), r.cs(b, 1)})
		if err != nil {
			return false, err
		}
		return r.compare(op, res, Int(0))
	case a.Kind == model.KList && b.Kind == model.KList:
		i, la, lb, err := r.listMismatch(a, b)
		if err != nil {
			return false, err
		}
		if i < la && i < lb {
			x, y := r.listAt(mem.Ref(a.Payload), i), r.listAt(mem.Ref(b.Payload), i)
			r.hold(x, y)
			return r.compare(op, x, y)
		}
		c = cmp3(la < lb, la > lb)
	case a.Kind == model.KTuple && b.Kind == model.KTuple:
		// Lexicographic: the first unequal pair decides, else the shorter sequence is less.
		x, _ := r.items(a)
		y, _ := r.items(b)
		for i := 0; i < len(x) && i < len(y); i++ {
			eq, err := r.equal(x[i], y[i])
			if err != nil {
				return false, err
			}
			if !eq {
				return r.compare(op, x[i], y[i])
			}
		}
		c = cmp3(len(x) < len(y), len(x) > len(y))
	default:
		switch op {
		case bytecode.OpPyEq:
			return a == b, nil
		case bytecode.OpPyNe:
			return a != b, nil
		}
		return false, raise("TypeError", "'%s' not supported between instances of '%s' and '%s'", cmpNames[op], r.typeName(a), r.typeName(b))
	}
	switch op {
	case bytecode.OpPyLt:
		return c < 0, nil
	case bytecode.OpPyLe:
		return c <= 0, nil
	case bytecode.OpPyGt:
		return c > 0, nil
	case bytecode.OpPyGe:
		return c >= 0, nil
	case bytecode.OpPyEq:
		return c == 0, nil
	}
	return c != 0, nil
}

var cmpNames = map[bytecode.Op]string{
	bytecode.OpPyLt: "<", bytecode.OpPyLe: "<=", bytecode.OpPyGt: ">", bytecode.OpPyGe: ">=",
}

func cmp3(lt, gt bool) int {
	if lt {
		return -1
	}
	if gt {
		return 1
	}
	return 0
}

// exactFloat converts an int or float without rounding, so int/float comparisons are exact.
func (r *Runtime) exactFloat(v Value) *big.Float {
	if v.Kind == model.KFloat {
		f := math.Float64frombits(v.Payload)
		if math.IsNaN(f) {
			return nil
		}
		return new(big.Float).SetFloat64(f)
	}
	return new(big.Float).SetPrec(0).SetInt(r.bigOf(v))
}

// unaryPos is +v: an int, float or complex as it is (a bool its int), else v's __pos__, else the
// builtin number an instance of a subclass carries.
func (r *Runtime) unaryPos(v Value) (Value, error) {
	switch v.Kind {
	case model.KBool:
		return Int(int64(v.Payload)), nil
	case model.KInt, value.KindBigInt, model.KFloat, model.KComplex:
		return v, nil
	}
	if fn, ok := r.special(v, "__pos__"); ok {
		return r.callSpecial(fn, v)
	}
	if b, ok := r.baseOf(v); ok && (isIntLike(b) || b.Kind == model.KFloat || b.Kind == model.KComplex) {
		return r.unaryPos(b)
	}
	return Value{}, raise("TypeError", "bad operand type for unary +: '%s'", r.typeName(v))
}

func (r *Runtime) neg(v Value) (Value, error) {
	switch v.Kind {
	case model.KInt, model.KBool:
		if x := -int64(v.Payload); model.IsSmall(x) {
			return Int(x), nil
		}
		return r.newBig(new(big.Int).Neg(r.bigOf(v)))
	case value.KindBigInt:
		return r.newBig(new(big.Int).Neg(r.bigOf(v)))
	case model.KFloat:
		return Float(-math.Float64frombits(v.Payload)), nil
	case model.KComplex:
		c := r.cplxOf(v)
		return r.newComplex(cplx{-c.re, -c.im})
	}
	if fn, ok := r.special(v, "__neg__"); ok {
		return r.callSpecial(fn, v)
	}
	return Value{}, raise("TypeError", "bad operand type for unary -: '%s'", r.typeName(v))
}

// unpackMax is the longest tuple or list OpPyUnpack unpacks without going through unpackExact.
const unpackMax = 8

// floatArith is x op y for + - * when one operand is a float and the other a float or a small int:
// no error and no type's override is possible.
func floatArith(op bytecode.Op, x, y Value) (Value, bool) {
	var f, g float64
	switch {
	case x.Kind == model.KFloat && y.Kind == model.KFloat:
		f, g = math.Float64frombits(x.Payload), math.Float64frombits(y.Payload)
	case x.Kind == model.KFloat && y.Kind == model.KInt:
		f, g = math.Float64frombits(x.Payload), float64(int64(y.Payload))
	case x.Kind == model.KInt && y.Kind == model.KFloat:
		f, g = float64(int64(x.Payload)), math.Float64frombits(y.Payload)
	default:
		return Value{}, false
	}
	switch op {
	case bytecode.OpPyAdd:
		return Float(f + g), true
	case bytecode.OpPySub:
		return Float(f - g), true
	case bytecode.OpPyMul:
		return Float(f * g), true
	}
	return Value{}, false
}

// intDivZeroMsg is the ZeroDivisionError message of int // 0 and int % 0.
func intDivZeroMsg(op bytecode.Op) string {
	if op == bytecode.OpPyMod {
		return "integer modulo by zero"
	}
	return "integer division or modulo by zero"
}
