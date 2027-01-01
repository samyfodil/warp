// Package vm is the register bytecode VM: the cold execution path that runs a
// compiled *bytecode.Artifact over a mem-backed register window.
//
// With WithEmulator and a program that carries lowered visa (LoadProgram), Run executes the entry
// function on the visa emulator; with WithNative it lowers that visa to host machine code and runs it,
// sharing the same mem frame window as its register file. A function with no visa, or one the backend
// refuses, runs on the bytecode dispatch loop, so the result is identical regardless of tier.
package runtime

import (
	"errors"
	"fmt"
	shared "github.com/samyfodil/warp/internal/vm"
	"io"
	"math"
	"runtime"
	"slices"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/arenastr"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/regexp2"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/warpfile"
	"github.com/samyfodil/warp/internal/wtf8"
)

// Errors returned by Run. All are matchable with errors.Is.
var (
	// ErrNoProgram is returned when Run is called before any successful Load*.
	ErrNoProgram = errors.New("vm: no program loaded")
	// ErrUnknownOpcode is returned when the dispatch loop meets an opcode this
	// slice does not implement; it is wrapped with the opcode and pc.
	ErrUnknownOpcode = errors.New("vm: unknown opcode")
	// ErrNoReturn is returned when a function body ends without an OpReturn.
	// The compiler always emits a trailing return, so this signals malformed bytecode.
	ErrNoReturn = errors.New("vm: ran off end of function without return")
	// ErrDeadlineExceeded is returned when a deadline set by SetDeadline passes mid-run: a cooperative
	// wall-clock bound, off by default.
	ErrDeadlineExceeded = errors.New("vm: execution deadline exceeded")
	// ErrInterrupted is returned when Interrupt aborts a run (docs/08 "Bounded execution"). Like
	// ErrDeadlineExceeded it is a Go error, not a JS exception: no try/catch observes it.
	ErrInterrupted = errors.New("vm: execution interrupted")
)

// ThrownError is the error Run returns when the program throws a value no in-program handler
// catches. A thrown error is a normal program outcome, not an engine fault, so callers match it with
// errors.As.
type ThrownError struct {
	Value value.Value
	// Cause is the engine sentinel this JS throw stands for, or nil for an ordinary `throw`. Call-stack
	// exhaustion sets it to mem.ErrStackOverflow: JS sees a catchable RangeError while errors.Is still
	// finds the condition through Unwrap.
	Cause error
	sited bool // its throw site is recorded (noteThrow)
	// inResolve: a direct eval's source check threw it (resolveDirectEval), where the frame making
	// the eval is (frameEvalResolve).
	inResolve bool
	// Site is, for the SyntaxError a compile throws, where its source is wrong: V8's Message for
	// it, which an embedder draws the source line from. nil for any other throw.
	Site *parser.Site
}

func (e *ThrownError) Error() string { return "uncaught exception" }

// Unwrap exposes Cause so errors.Is(err, mem.ErrStackOverflow) works on the RangeError that carries it.
func (e *ThrownError) Unwrap() error { return e.Cause }

// regBase is the byte offset of register 0 within a frame: it equals the mem
// frame-header size (mem.frameHeaderSize, which is unexported). Register i of a
// frame at frameRef lives at frameRef + regBase + i*mem.SlotSize.
const regBase = 8

// payloadOff is the byte offset of the payload word within a register slot (word 0 is the kind tag).
const payloadOff = 8

const tagString = value.TagString

// VM executes a loaded bytecode Artifact over a mem-backed register window. The Memory is supplied
// by the caller so the whole engine shares one memory cap and stack limit.
type VM struct {
	callbackArgs []value.Value       // RunCallbacks's argument buffer, kept between runs
	interned     [internSlots]string // short strings handed to Go, shared by content (StringContent)
	// realmFields is the running realm's: its number and intrinsics, which a realm switch replaces whole.
	realmFields
	// realmTab is the realm table cell (mem.HdrRealmTab) and realmRecs the realms' records by number,
	// the ones realmsByGlobal holds; both are made with the second realm (realm.go).
	realmTab  uint32
	realmRecs []*realmFields

	mem *mem.Memory        // register-window substrate (GC-scannable roots)
	art *bytecode.Artifact // loaded program; nil until a Load* succeeds

	// host is the system the program sees (host.go); zone and zoneID its local zone and that zone's
	// SystemTimeZoneIdentifier, locale its DefaultLocale (intl_default_locale.go).
	host   *hostos.Host
	zone   *time.Location
	zoneID string
	locale string

	// args holds the reused argument vectors of call boundaries (argstack.go).
	args argStack
	// exitScratch holds the native driver's call-exit operands (argstack.go).
	exitScratch exitScratch
	// keyScratch is plainObjectKeys' reused buffer of entry name refs.
	keyScratch []uint32
	// internalKey is the private key a host object's internal fields are under (internal.go), 0 until
	// the first object gets some, and internalAt the entry index they were found at last.
	internalKey uint32
	internalAt  uint32
	// fieldsCache remembers the context cell of the objects whose internal fields were read last,
	// and their count, direct-mapped by ref: an object keeps its fields' cell for life, and a sweep,
	// which may free one and let its ref be reused, empties the cache (fieldsGen is the sweep it was
	// filled after).
	fieldsCache [fieldsCacheSize]fieldsEntry
	fieldsGen   uint64
	// jsonFree holds recycled JSON.stringify state (json.go), and jsonActive the running stringifiers,
	// whose held values are roots. jsonKeys are the interned "toJSON" and "" (0 until first used).
	jsonFree, jsonActive []*jsonStringifier
	jsonKeys             [2]uint32
	// valStack is scratch for builtins that collect a variable number of values: each takes a mark
	// (len), appends through vm.valStack, and truncates back to the mark before returning. A nested
	// builtin (JS run in between) pushes above the mark, so holders never overlap; a holder keeps
	// using its own slice header if a nested append moved the backing array.
	valStack []value.Value
	// entryLocs is plainStringKeysOnStack's entries, in step with the keys it pushes on valStack.
	entryLocs []entryLoc
	// byteStack is valStack's counterpart for bytes (Array.prototype.join's result).
	byteStack []byte
	// refStack is the same for uint32 refs (object spread's key snapshot).
	refStack []uint32
	// jsonRecs and jsonKids are JSON.parse's reviver records and the children of the containers it
	// is still parsing (jsonRec), stacks a reviver's own JSON.parse pushes above.
	jsonRecs, jsonKids []jsonRec
	// indexKeys caches the interned keys of the small array indexes (indexKey).
	indexKeys []uint32
	// idxKeys is appendOwnStringKeys' stack of integer keys, gathered apart from the named ones.
	idxKeys []idxKeyRef

	// constsRef is the mem ref of the per-VM resolved constant pool: a pinned TagConsts cell of numConsts
	// tagged Values. The VM, emulator and native code (RDX = the cell body) all index it.
	constsRef uint32
	// icRef mirrors the current module's per-name property IC cell (module.icRef).
	icRef     uint32
	numConsts uint32
	// nat is the baseline code (internal/vm): each function's code and frame, index-parallel to the
	// flat function ids (nil = bytecode only), the native fn table and the parked-exit registry.
	nat shared.Native

	// modules is the table of loaded compiled units: index 0 is the main program, eval appends one per
	// distinct source. art/constsRef/numConsts mirror modules[curMid]; useModule switches them at a module
	// boundary. A function value carries a FLAT function id (module.go's fnRef block) whose owning module
	// is fnMid[id].
	modules []*module
	curMid  int
	// templateCache is the realm's GetTemplateObject cache: a tagged-template site (module id + site
	// index) maps to its one frozen template object. The objects are GC roots (markRoots).
	templateCache map[uint64]uint32
	// moduleByArt memoizes the module index of an eval'd artifact so a repeated eval reuses its module.
	// Reset on reload.
	moduleByArt map[*bytecode.Artifact]int
	// evalMod memoizes an eval module by its artifact-cache key, so a source whose artifact was evicted
	// and recompiled reuses its module. See registerEvalModule.
	evalMod map[evalModKey]int
	// callees memoizes the callee text of the call sites a TypeError was thrown at (calleetext.go).
	callees map[calleeKey]calleeText
	// collators are the collators Intl.Collator compares with (intl_collator.go).
	collators colCache
	// throwSites are the sites of the throws no catch has taken (throwsite.go), ordered by throwSeq.
	throwSites [throwSiteRing]throwSite
	throwSeq   uint64
	// captureDetail has messages keep a stack trace of up to detailLimit frames
	// (SetCaptureStackTraceForUncaughtExceptions, messagestack.go).
	captureDetail bool
	detailLimit   int

	// importResolver maps a (referrer, specifier, attrs) request to a runnable module artifact and a
	// stable resolvedPath, used as the dedup key (the realm's moduleByPath) and as the referrer for nested
	// imports. A resolver that wants different attribute values of the SAME specifier to be different
	// modules must fold attrs into resolvedPath itself. nil means dynamic import is unsupported.
	importResolver func(referrerPath, specifier string, attrs bytecode.ImportAttrs) (*bytecode.Artifact, string, error)
	// classCallHook gives the error a class constructor called without new throws (SetClassCallHook).
	classCallHook func(class value.Value) error
	// importMetaHook is the host's HostGetImportMetaProperties/HostFinalizeImportMeta (SetImportMetaHook).
	importMetaHook func(path string, meta value.Value) error
	// syntheticHook evaluates a Synthetic module record (SetSyntheticModuleHook).
	syntheticHook func(art *bytecode.Artifact, path string, set func(local string, v value.Value) error) error
	// dynamicImportHook is the host's HostLoadImportedModule for import() (SetDynamicImportHook).
	dynamicImportHook func(mid int, specifier string, attrs bytecode.ImportAttrs) (value.Value, error)
	// anyDeferredNs records that this VM has ever created a deferred module namespace (`import defer`);
	// it gates the namespace MOP's evaluation trigger so other programs pay one bool load.
	anyDeferredNs bool
	// anyProxy records that this VM has ever constructed a Proxy, so for-in's per-iteration visit check
	// skips the chain walk otherwise. Monotonic: a stale true only costs that walk.
	anyProxy bool

	// fnMid maps a FLAT function id to the module that owns it (module.go's fnRef block); the local index
	// is id-module.fnBase. Reset by load().
	fnMid []uint32

	// loweredConts counts the native activations a catch or a return through finally finished on the
	// bytecode tier (dispatchLoweredContinuation): baseline code takes its catches itself. Test signal.
	loweredConts uint64
	// entryLoweredRuns counts suspendable ENTRY segments driven on baseline code (runEntry); test signal.
	entryLoweredRuns uint64
	// genBaselineRuns counts the resumes of suspendable bodies on baseline code (genRunBaseline,
	// docs/68); test signal.
	genBaselineRuns uint64
	// genCallGoEnds counts the ends of machine-code generator resumes Go made (genCallEnd, genCallOp);
	// test signal.
	genCallGoEnds uint64
	// derivedBaselineRuns counts derived constructors construct ran on baseline code
	// (runBaselineDerived); test signal.
	derivedBaselineRuns uint64

	useNative bool           // set by WithNative: functions run baseline code
	shapes    bool           // set by WithShapes: plain objects take hidden classes (docs/45)
	base      *baselineState // the baseline tier's state (baseline_native.go), nil until it links a function
	// perfMapHost (WithPerfMap, WithPerfBasicProf), when set, is the host each function's machine code
	// is named for perf on (perfmap.go); perfBasic names it as V8's --perf-basic-prof does.
	perfMapHost *hostos.Host
	perfBasic   bool
	// census (WithHandoffCensus) counts machine code's handoffs, nil when off. censusWhy is why the
	// host call about to hand off was not made in place (goCallRefusal), for its count.
	census    map[string]int
	censusWhy string
	// t2 is the second tier (docs/74, tier2.go) the compiler named t2name runs, nil for none.
	t2name string
	t2     *tier2State
	// jit (WithJIT) links a function's baseline code once it is hot: hot counts each flat function's
	// calls and loop back edges since its last link attempt. Off, a unit links whole as it loads.
	jit bool
	hot []uint32
	// osrFrames are the bytecode activations a hot loop moved onto baseline code, innermost last, each
	// with the call record its native sentinel replaced (osrEnter); osrEntries counts the moves.
	osrFrames  []osrFrame
	osrEntries uint64
	// deoptCaller{Frame,Func} carry the native driver's current (frame, funcIdx) across ONE deopt call:
	// bindArgsAndDispatch consumes them once so the bytecode callee gets the same caller linkage as the
	// dispatch OpCall arm. Cleared on every exotic (host/bound/proxy/wrapped) route.
	deoptCallerFrame mem.Ref
	deoptCallerFunc  uint32
	lastRanNative    bool // whether the most recent Run used native code

	// evalThis identifies the frame that owns the `this` binding the running direct eval shares with its
	// caller (evalThisOwner, eval.go). Zero when no direct eval is on the Go stack; runDirectEval saves and
	// restores it. Read only by superCall.
	evalThis evalThisOwner
	// evalResolve is the frame whose direct eval is checking and compiling its source
	// (resolveDirectEval), 0 for none.
	evalResolve mem.Ref
	// annexBEval is the direct eval currently on top of the stack: the interned key of each of its Annex B
	// B.3.2.3 block-function names whose step-9.b.ii veto passed (annexBEvalVerdict). EvalDeclarationInstantiation
	// decides, the reached-position copy in the eval body acts (envAssignVarEnv), and the decision needs
	// the caller's env chain, which no longer exists then. runDirectEval saves and restores it.
	annexBEval map[uint32]bool

	// heldRealms is the numbers of the realms Go code has set aside to run another (holdRealm), which
	// stay live until restored. realmFreeIDs is the numbers of collected realms, for CreateRealm to
	// give again. realmSweep is set while a full mark may collect realms: realmLive is then the
	// realms it found live, and realmReached those a marked function belongs to (realm_collect.go).
	heldRealms              []uint8
	realmFreeIDs            []uint8
	realmSweep              bool
	realmLive, realmReached [256]bool
	// ownPins collects the cells pinOwned pins while buildModule builds a module.
	ownPins *[]uint32

	// heap is the shared arena code's view of this VM's memory (docs/56 §7.44): the intern table
	// and the routines over the shared cell layouts.
	heap heap.Heap
	// tracer marks through the shared layouts; its Hook traces generator frames and the SAB census.
	tracer heap.Tracer
	// gcObserver hears each collection begin (true) and end (false), with its type. It runs no JS.
	gcObserver func(start bool, typ GCType)
	// gcPrologue runs at the start of each collection, before marking (SetGCPrologue).
	gcPrologue func()
	// prepareStackTrace is the host's stack formatting callback (SetPrepareStackTrace); formattingStack
	// is set while a stack hook runs. callSiteProto, capturedStackGet and capturedStackSet are made on
	// first use (callsite.go). All are roots.
	prepareStackTrace                  value.Value
	formattingStack                    bool
	callSiteProto                      uint32
	capturedStackGet, capturedStackSet uint32
	// finRegHead heads the weak list of every live FinalizationRegistry's TagFinRegistry cell (linked
	// through value.FRNextOff; weakref.go). It is not a root: the weak pass drops an unmarked registry.
	// finRegPending is the queued cleanup job: a record's target was collected and its callback is due.
	finRegHead uint32
	// weakRefHead heads the weak list of every WeakRef's one-record TagFinRegistry cell; keptObjects is
	// the spec's [[KeptAlive]] list, roots until ClearKeptObjects at the end of the job.
	weakRefHead   uint32
	keptObjects   []value.Value
	finRegPending bool
	// finRegDue is the cleanup job's queue: the collected records it took out of their registries,
	// run from finRegDueAt on. Its callbacks, held values and tokens are roots while queued.
	finRegDue   []finRegDueRec
	finRegDueAt int
	// interceptors maps the handler of an intercepted realm's global proxy or of an intercepted object
	// to its embedder handlers (interceptor.go). Realms live as long as the VM; a dead object's entry
	// goes at the collector's weak pass.
	interceptors map[uint32]*interceptorEntry
	// globalWatch is the objects a forwarded global box cache entry rests on (watchForGlobals).
	globalWatch map[uint32]bool
	unitCache   UnitCache // the embedder's store of compiled units (unitcache.go)
	// profiled is the cached units whose profile records the second tier reads and writes
	// (tier2_profile.go).
	profiled map[*bytecode.Artifact]*profiledUnit

	consoleDelegate  ConsoleDelegate
	consoleContextID int
	// gcLowered is one collection's precise-walk inputs (gc_lowered.go); non-nil only inside a collect()
	// that runs under lowered activations.
	gcLowered *shared.ParkedScan
	// deoptFrames are the lowered frames currently running a BYTECODE continuation
	// (dispatchLoweredContinuation), innermost last. See deoptFrame.
	deoptFrames []deoptFrame
	// pendHost is a native host call whose bookkeeping is not made yet (flushHost); hostSaves is what
	// each flushed one replaced.
	pendHost  pendingHost
	hostSaves []hostSave

	// sabAdopted maps every off-arena SharedArrayBuffer store handle this VM holds to its store, ONE
	// reference per handle (sabstore.go): the ownership record and the lock-free lookup. sabCensus is the
	// per-mark-cycle set of live handles; collect() releases adopted minus census after Sweep.
	sabAdopted map[uint32]*sabStore
	sabCensus  map[uint32]struct{}
	// extStores are the embedder's bytes behind this VM's external ArrayBuffers, by handle
	// (extbuffer.go); extCensus is their mark census.
	extStores map[uint32][]byte
	extCensus map[uint32]struct{}
	extNext   uint32

	// asyncWaits is this agent's outstanding Atomics.waitAsync records (waiter.go). It is a GC root and
	// the reason Run cannot stop at an empty job queue. asyncWake is the channel any agent pokes to say
	// one of them made progress.
	asyncWaits []*waiterRecord
	asyncWake  chan struct{}
	// taskRunner is the embedder's foreground task runner (SetForegroundTaskRunner); settlePosted is
	// set while the task that settles ready waits is posted to it.
	taskRunner   func(task func() error, delay time.Duration)
	settlePosted atomic.Bool

	// jobErrorHandler gets what a callable job (QueueJob) throws; nil lets it end the job run.
	jobErrorHandler func(value.Value) error

	// rejectCallback is the embedder's promise reject callback (SetPromiseRejectCallback), a GC root.
	rejectCallback value.Value

	// cannotBlock is the agent's [[CanBlock]], inverted so the zero VM is suspendable. Set by
	// WithCannotBlock; Atomics.wait throws a TypeError on such an agent.
	cannotBlock bool

	// initialStackTraceLimit is the Error.stackTraceLimit each realm starts with (WithStackTraceLimit).
	initialStackTraceLimit int

	// exposeGC is the global name V8's gc extension takes in each realm made from now on, "" for
	// none (gcext.go); gcForced the collection it asked for, which the next collection is;
	// gcAsync its async collections not yet run, whose promises are GC roots; gcForcedPrologue
	// and gcSnapshot the embedder's hooks (SetForcedGCHooks). extDeferred holds the first realm's
	// extensions back (WithDeferredExtensions); extPending says InstallExtensions has them to install.
	exposeGC         string
	extDeferred      bool
	extPending       bool
	gcForced         gcForce
	gcAsync          []asyncGC
	gcForcedPrologue func()
	gcSnapshot       func(filename string)

	// smallIntStrs caches the canonical string ref for each small integer ("0".."255"), filled lazily
	// from internPropKey; the refs are pinned interned strings so they survive every sweep.
	smallIntStrs [256]uint32

	// hostFuncs is the host (Go) builtin table: a KindFunction value's payload indexes it. hostTraits
	// says, per entry, which shared builtin it is, for the calls that answer without running it.
	// hostOwner is, per entry, the function cell that carries its id, 0 for an entry kept for good;
	// the collector frees the entries whose cells it swept (reclaimHostFuncs) into hostFree, and
	// hostYoung lists the entries made since the last collection, hostOld those it kept, which only
	// a full collection checks. hostFast is, per entry, its fast variant (DefineFastHostFunc), nil
	// for most. hostFnObj is, per entry, the function object made for it, which names a builtin's
	// frame in a stack trace (builtinframe.go). hostBody is, per entry, the embedder's form of its body
	// (SetHostBody), nil for most. hostCallback is, per entry, whether the embedder made it
	// (DefineCallback).
	hostFuncs    []HostFunc
	hostFast     []FastHostFunc
	hostTraits   []uint8
	hostOwner    []uint32
	hostFnObj    []uint32
	hostBody     []any
	hostCallback []bool
	hostFree     []uint32
	hostYoung    []uint32
	hostOld      []uint32
	// hostStackNames are the names V8's Builtins::NameForStackTrace gives some builtins' frames, by
	// host-table entry (nameStackBuiltins).
	hostStackNames map[uint32]string
	// installingBuiltins > 0 while installBuiltins runs: the host functions it makes are the engine's
	// builtins (FuncFlagBuiltinFrame).
	installingBuiltins int

	// goCallee names the VM in its arena's header, for the host calls machine code makes in place
	// (jitcore's handGoCall); goCallLeft is what such a call leaves its exit, goCallErr the throw.
	// goArgs holds, as a stack, the arguments of the forwarded calls in flight (jitcore.GoCallForward).
	goCallee   jitcore.GoCalleeHolder
	goCallLeft uint8
	goCallErr  error
	goArgs     []value.Value

	// fast is the fast variant's call in flight (GoCall), for the machine-code entry that catches a
	// panic out of it (enterCaught), the innermost lowered one when fastCatchAt is loweredDepth+1, and
	// fastOuter the calls in flight under the entries above (fastNest). fastArm is, per function, whether
	// its entries from Go catch; fastEntryFn the function+1 of the innermost entry from Go that does
	// not, which a call catching its own panic arms (fastGuarded). fastPanic is the throw such a panic
	// makes (SetFastPanic).
	fast        fastLive
	fastOuter   []fastLive
	fastCatchAt int
	fastArm     []bool
	fastEntryFn uint32
	fastPanic   func(p any) error

	// try/catch handler stack: the records live in a pinned TagHandlers mem cell and the control words
	// (depth, capacity, cell ref) in the mem header (HdrHandlerSP / HdrHandlerStack) so a lowered push/pop
	// is plain stores. The accessors in handler.go are the only Go-side door.

	// stagedVal is the rtVal-receiver store dance's staging slot (SvcStageVal, consumed by the completing
	// SvcSetPropStaged/SvcSetIndexStaged): exit-protocol state alive only between two adjacent service
	// exits. If it holds a heap ref the GC cannot see it; sound only because GC is deferred under lowered
	// activations (loweredDepth).
	stagedVal value.Value

	// sweepMirrorRef is a VM-wide 1-word pinned cell mirroring mem.SweepGen() as a u32, published at
	// SweepGenMirrorConst and refreshed by publishSweepGen after each Sweep. Guards the ext-slot property
	// read IC's cached extension-cell refs. 0 until the first buildConsts.
	sweepMirrorRef uint32
	// keyedICRef is the keyed inline cache's cell (value.KeyedICEntries, mem.HdrKeyedIC), made with the
	// first module's constants.
	keyedICRef uint32
	// megaICRef is the megamorphic cache's cell (value.MegaICSize, mem.HdrMegaIC), made with the keyed
	// cache on a VM with shapes.
	megaICRef  uint32
	forOfEpoch uint32 // see bumpForOfEpoch; never reset, so a value never repeats across realms
	chainEpoch uint32 // see bumpChainEpoch
	chainCache [1 << chainCacheBits][2]chainEntry
	names      [1 << nameCacheBits]nameEntry
	keys       [1 << keyCacheBits]keyEntry
	// iterScratchMirrorRef is a VM-wide 1-word pinned cell mirroring vm.iterScratch's ref (the for-of
	// dense-iterator fast step's reused {value,done:false} result object, see scratchIterResult),
	// published at IterScratchMirrorConst and refreshed by publishIterScratch. iterScratch stays 0 until
	// the first for-of step runs; the lowered step's mirror-load guard misses until then and the fallback
	// builds and publishes it.
	iterScratchMirrorRef uint32
	// enumCacheRef is the VM-wide for-in enum cache cell (value.EnumCacheSlots u32 key-array refs),
	// published at EnumCacheConst. Written only by fillEnumCache; every non-zero slot is a GC root.
	enumCacheRef uint32
	// charTableRef is the VM-wide single-character string cache (value.TagCharTable), published at
	// CharTableConst. Pinned, never written after its first buildConsts.
	charTableRef uint32

	iterScratch       uint32                  // pinned reused {value, done} result for the lowered for-of fast step
	symbolRegistry    uint32                  // null-proto object: key string -> symbol; shared across realms
	wellKnownSyms     map[string]uint32       // shared across realms (a child realm's Symbol reuses these)
	realmsByGlobal    map[uint32]*realmFields // child realms by global ref (EvalInRealm); see realm.go
	realms            uint8                   // the last realm number given (realm.go)
	realmByFuncProto  map[uint32]uint32       // realm %Function.prototype% ref -> that realm's global ref (GetFunctionRealm)
	codeGenDisallowed map[uint32]bool         // realms (by global ref) that refuse code generation from strings
	modifyCodeGen     ModifyCodeGenHook       // the host's code generation callback, or nil
	realmSaves        []realmSave             // caller realms parked by an in-loop cross-realm [[Call]] (10.2.1); see realm.go
	symIterator       uint32
	symAsyncIterator  uint32
	symToPrimitive    uint32
	symToStringTag    uint32
	symHasInstance    uint32
	symDispose        uint32
	symAsyncDispose   uint32
	symConcatSpread   uint32
	symUnscopables    uint32
	symSpecies        uint32
	symMatch          uint32
	symMatchAll       uint32
	symReplace        uint32
	symSearch         uint32
	symSplit          uint32

	// callCtx holds the running activation and the host call state a host call saves and puts back.
	callCtx
	// Stack-trace bookkeeping (errorstack.go), read only when an Error is constructed. stackSegs is one
	// entry per vm.dispatch on the Go stack; callCtx has the rest. emuFunc names the function the
	// emulator is running. stackFix is a capture whose top instruction dispatch's catch must fill in.
	stackSegs []stackSeg
	// ctorRoots are the frames Go constructed a JavaScript function in (construct), oldest first: a
	// frame whose caller is JavaScript says so by its call instruction.
	ctorRoots []mem.Ref
	// hostFrames are the pushed host frames, oldest first (PushHostFrame); hostFrameMods the unit
	// each stands for, hostFrameIdx their index by script and name.
	hostFrames    []hostFrame
	hostFrameMods []*module
	hostFrameIdx  map[string]uint32
	// scriptSource is the host's source of the scripts its host frames name (WithScriptSource), and
	// hostSites the site of each host frame site found from it (hostSite).
	scriptSource func(script string) (string, bool)
	hostSites    map[uint32]hostSiteEntry
	// scriptIDs is the last script id given (V8's Script::Id): to each unit registered, and to each
	// script a host frame site names; hostScriptIDs is the latter's, by script name.
	scriptIDs     int
	hostScriptIDs map[string]int
	// callFrames maps a host function whose fast path calls a function in place to the host frame
	// site of that call (SetCallFrame).
	callFrames map[uint32]uint32
	emuFunc    uint32
	stackFix   stackFix
	// The interned keys of the realm's legacyCallerAcc / legacyArgumentsAcc, the two shared pinned accessor
	// cells every non-strict ordinary function of the realm points its own caller/arguments entries at.
	// The entries are non-configurable and read as data properties (isLegacyAcc), so no redefine
	// replaces a cell and sharing is invisible to JS.
	legacyCallerKey    uint32
	legacyArgumentsKey uint32
	// legacyAccs are every realm's legacyCallerAcc and legacyArgumentsAcc.
	legacyAccs []uint32

	notCtorKey   uint32         // interned private key marking a function as non-constructable (combinator element fns)
	notCtorBox   uint32         // the pinned box (true) every notCtorKey marker shares
	undefThisBox uint32         // the pinned box (undefined) every function bound to undefined shares
	anonName     uint32         // the interned "", the name of every anonymous bound function
	lengthKey    uint32         // cached interned "length" ref, so an array's .length read is a ref compare (no ReadString)
	taGetterKeys [3]uint32      // interned "byteLength", "byteOffset", "buffer": with lengthKey, the TypedArray getter protector's keys
	realmFree    []*realmFields // snapshots calleeRealmSwitch reuses (restoreCallerRealm returns them)
	typeofVals   [8]value.Value // cached typeof result strings (pinned interned refs), indexed per typeOf's switch
	// joinStack holds the receivers of the Array.prototype.join / toLocaleString invocations on the stack:
	// the cycle guard that makes String() of a self-referencing array terminate (joinEnter). It is not a
	// GC root: it is non-empty only inside a host builtin, where hostCallDepth suppresses collection, and
	// a deferred joinLeave pops every entry.
	joinStack    []uint32
	doneKey      uint32     // cached interned "done" ref (iterator protocol, see doneKeyRef)
	valueKey     uint32     // cached interned "value" ref (iterator protocol)
	nextKey      uint32     // cached interned "next" ref (iterator protocol)
	returnKey    uint32     // cached interned "return" ref (IteratorClose's GetMethod)
	setKey       uint32     // cached interned "set" ref (the Map constructor's adder)
	addKey       uint32     // cached interned "add" ref (the Set constructor's adder)
	trapKeys     [11]uint32 // cached interned proxy trap names but "get" and "set" (getTrap)
	getKey       uint32     // cached interned "get" ref (the proxy and interceptor get trap)
	lastIndexKey uint32     // cached interned "lastIndex" ref (the RegExp fast paths, regexp_fast.go)
	reIndexKey   uint32     // cached interned "index" / "input" / "groups" refs (buildMatchResultPlain)
	reInputKey   uint32
	reGroupsKey  uint32
	// collIterKeys are the Map and the Set iterator slot keys (collIterKeysOf); iterSlotKeys the
	// Array and String iterator ones (cachedKey).
	collIterKeys [2]collIterKeys
	iterSlotKeys [5]uint32
	// mapIterNextHost and setIterNextHost are the host indexes of the first realm's
	// %MapIteratorPrototype%.next and %SetIteratorPrototype%.next (builtinIterStep).
	mapIterNextHost, setIterNextHost uint32
	// mapEntriesHost and setValuesHost are the host indexes of the first realm's Map and Set
	// @@iterator methods (builtinCollectionIterator).
	mapEntriesHost, setValuesHost uint32
	// iterReturnDefined goes true (and stays true) once a `return` property is defined on
	// %ArrayIteratorPrototype%, %IteratorPrototype% or %Object.prototype%, the three objects a for-of
	// iterator's GetMethod(iterator, "return") can find one on. The for-of array fast path skips
	// IteratorClose, sound only while no such method exists. Sticky: a later delete just leaves the loop on
	// the slow path.
	//
	// It is mirrored into %ArrayIteratorPrototype%'s ObjFlagsOff word as value.ObjIterReturnDefined
	// (markIterReturnDefined) because the lowered ENTRY guard reproduces the predicate inline. The two are
	// always set together, so a clear bit implies a false flag.
	iterReturnDefined bool
	// forOfProtoPatched goes true (and stays true) once anything could have made
	// %Array.prototype%[@@iterator] or %ArrayIteratorPrototype%.next no longer the pristine intrinsic: see
	// value.ObjForOfProtoPatched for the invalidation list and markForOfProtoPatched for the mirror.
	// Checked by forOfArrayFastEligible.
	forOfProtoPatched bool
	// forOfMapProtoPatched is forOfProtoPatched for the Map protocol: set (never cleared) once
	// %Map.prototype%[@@iterator] or %MapIteratorPrototype%.next could have stopped being the intrinsic.
	// Mirrored as value.ObjForOfProtoPatched on %MapIteratorPrototype% (markForOfMapProtoPatched).
	// Checked by forOfMapFastEligible.
	forOfMapProtoPatched bool
	// forOfSetProtoPatched is forOfMapProtoPatched for the Set protocol (%Set.prototype%[@@iterator],
	// %SetIteratorPrototype%.next), mirrored on %SetIteratorPrototype% (markForOfSetProtoPatched).
	forOfSetProtoPatched bool

	// entryWatchBits filters the entry addresses the realms' latches watch (watchEntry): every for-of
	// anchor's, promise watch's and species watch's probe. An entry write whose bit is clear is to none
	// of them. Bits are only added, so a dropped watch's stay set.
	entryWatchBits [16]uint64

	// forOfAnchors are every realm's for-of latch anchors (forof_latch.go): a write from any realm to any
	// realm's watched prototype must latch. Shared state, not a realm's.
	forOfAnchors  []forOfAnchor
	nameKey       uint32
	protoKey      uint32
	ctorKey       uint32
	calleeKey     uint32
	resultKeys    [value.ResultLayouts][value.ResultMaxKeys]uint32
	tailKeyCaller uint32 // lazy-func-tail gate
	tailKeyArgs   uint32

	// pendingNewTarget is the newTarget construct() staged for the NEXT host invocation. Single-use: the
	// host-call sites move it into hostNewTarget for exactly the callee they invoke and leave it
	// Undefined, so a host constructor that calls back into JS (the Promise executor) cannot leak its
	// newTarget into the plain calls that callback makes. Not a GC root, like hostNewTarget:
	// hostCallDepth suppresses collection for the whole host invocation.
	pendingNewTarget value.Value

	// taMethodThis is the receiver ref of the %TypedArray%.prototype method currently on the stack (0 when
	// none). The generic iteration methods are shared between Array.prototype and %TypedArray%.prototype;
	// on a TA receiver they must visit every index of the captured length (Get yields undefined for one a
	// resize/detach put out of bounds), whereas Array.prototype.X.call(ta) must honor live HasProperty.
	// iterHas keys off this. Saved/restored by taGuard so nested calls stay correct.
	taMethodThis uint32

	// promiseHooks are the embedder's promise hooks (V8's Context::SetPromiseHooks): init(promise,
	// parent) when a promise is made, before(promise) and after(promise) around a reaction job, and
	// resolve(promise) when it is resolved or rejected. A hook's exception is kept for the embedder
	// (PromiseHookErrors), never thrown into the code that made the promise. inPromiseHook keeps a
	// hook's own promises from running the hooks again.
	promiseHooks   [4]value.Value
	promiseHooksOn bool
	inPromiseHook  bool
	promiseHookErr []error
	// promiseHook is the isolate's promise hook (SetPromiseHook), run with promiseHooks' in V8's
	// order (runPromiseHook, settledHooks).
	promiseHook func(kind PromiseHookType, promise, parent value.Value)
	// promiseWatches are every realm's promise protectors (watchPromise).
	promiseWatches []promiseWatch
	// reWatches are every realm's regexp protectors (watchRegExpGuards).
	reWatches []reWatch
	// thenKey is the interned "then" key's ref, the then machine code looks up (DrainState.ThenKey).
	thenKey uint32
	// speciesWatches are every realm's Uint8Array species protectors (armKinds).
	speciesWatches []speciesWatch

	// runningJobs counts the drains of the job queue on the stack, so a checkpoint from inside one
	// (RunNestedJobs) does nothing, as V8's microtask checkpoint does.
	runningJobs int

	// curGen is the TagGenerator state cell of the generator currently executing (0 = none); OpYield
	// records its resume point there. suspendKind is set by OpYield so the resume driver can tell a yield
	// from an await from a return. Both are saved/restored around stepFrame so nested drivers work.
	curGen      uint32
	suspendKind uint8 // suspendNone | suspendYield | suspendAwait (after a stepFrame)

	// genRoots is the LIFO of every generator/async state cell currently being DRIVEN, one entry per
	// runEntry / runEntryLowered / stepFrame activation, so curGen is its top. It is the GC root set for
	// them, because those three save curGen into a Go local and a suspendable's entry segment or body can
	// drive another suspendable. In two windows nothing in the arena names the outer state cell and its
	// heap TagFrame: a generator still inside its ENTRY segment (makeGenerator creates the object only
	// after runEntry returns) and an async function's synchronous first segment. A collection there would
	// sweep the outer frame while the entry code keeps writing registers into it. Re-rooting a cell that
	// is otherwise reachable is harmless.
	genRoots []uint32
	// genDrives are the steps from Go in flight of the frames genRoots names, one each.
	genDrives []genDrive

	// closeRoots pins values Go code holds only in locals while the script it calls runs: the
	// ArrayIterator closeElidedArrayIterator materializes and its source array while return() runs, and
	// an embedder iteration's iterator (holdRoots). LIFO; marked by markRoots.
	closeRoots []heldRoot

	// coreCalls counts the callbacks a core builtin's machine code has asked for (docs/80).
	coreCalls uint64
	// kernelCont is one more than the flat id of the function a kernel's continuation frame is a frame
	// of (mem.HdrKernelCont, docs/94), 0 until installKernelCont made it; kernelContTried that it tried.
	kernelCont      uint32
	kernelContTried bool

	// mapIters lists the Map and Set Iterators made over each collection, by its object ref, and mapWalks
	// the Go walks running over one: what a grow that packs a table must move (remapMapCursors). Weak:
	// a collection drops what the mark did not reach (pruneMapIters).
	mapIters map[uint32][]uint32
	mapWalks []mapWalk

	// disabled are the features the VM was made without (WithoutFeatures).
	disabled Feature

	// lazyGetters are the host-function ids of the realms' lazy getter targets; lazyFuncs the embedder
	// getters of the lazy data properties not yet read, by the id their accessors are bound with
	// (lazydata.go).
	lazyGetters map[uint32]struct{}
	lazyFuncs   map[uint32]func() (value.Value, error)
	lazyNext    uint32
	// nativeSetters are the setters of the native data properties (SetNativeDataProperty), by id.
	nativeSetters map[uint32]func(value.Value) error

	// In-flight promise-machinery roots (stacks, LIFO; the machinery nests via host re-entry):
	//
	//   - liveReacts: TagReaction records runReaction is CURRENTLY executing. A record is popped off the
	//     job queue before it runs, so the queue root no longer covers it, yet it holds the derived/result
	//     promise until the completion writes it somewhere reachable.
	//   - livePromCells: TagPromise cells alive only in Go locals while JS runs (makeAsync's result
	//     promise during the body's synchronous first segment, import()'s while it loads).
	//   - drains: the states of the jitcore.DrainJobs calls running. Each names the record its machine
	//     code took off the queue (DrainState.React), whose handler or async body a host call made in
	//     place may collect under: an await's resume runs in its generator's heap frame, which only the
	//     record reaches, and the handler stack the resume set aside (DrainState.HStack).
	liveReacts    []uint32
	livePromCells []uint32
	drains        []*jitcore.DrainState
	// curJob is the reaction record of the job running (currentJob), jobInNative while machine code
	// drains the queue.
	curJob uint32

	// drainStates holds a DrainState for each depth of native drains (drainState), drainDepth the
	// depth in use: a drain reuses its depth's state instead of making one, which drains keeps.
	drainStates []*jitcore.DrainState
	drainDepth  int

	// reactArgs backs the arguments runBoundReaction calls a handler with (the reaction's bound
	// values, then the settled value), a stack: what the handler runs nests above its window. The
	// running reaction, a liveReacts root, keeps the values alive.
	reactArgs []value.Value

	// reProgs is this VM's table of matchers, each compiled at its first search, indexed by a TagRegExp
	// cell's ReProgOff slot (minus one), so an exec reaches its program with one load instead of
	// compileRegex's global lock and map probe. reProgIdx dedups it. reExecHosts holds the host-table ids of every realm's
	// %RegExp.prototype.exec% (ids kept for good by keepHostID, unlike object refs). reLastSubj is the last subject a
	// RegExp builtin decoded (vm.newSubject).
	reProgs     []reProgEntry
	reOwned     []*regexp2.Owned           // per reProgs entry: this VM's own matcher state, built on first search (regExpOwned)
	reLitMemo   [reLitMemoN]reLitMemoEntry // reLitLookup's memo in front of reLitCache
	reProgIdx   map[regexCacheKey]uint32
	reExecHosts []uint32
	reLastSubj  reSubject                // the memo itself, updated in place (dec == nil: unset)
	reScr       reScratch                // first-sight subject decode buffers (regexp.go)
	reScan      reScanBuf                // reScanInputOf's input and buffers
	reSubjRing  [reSubjRingN]reSubjEntry // recent short subjects, by content (regexp_fast.go)
	reSubjNext  int
	reSubjFree  []*reSubject  // recycled reSubjects (reSubjTake / reSubjDone)
	reVals      []value.Value // reFastSplit's element buffer, reused
	rePieces    []int         // reFastSplitPieces' piece-extent buffer, reused
	reSpans     []int         // execRegExp's group-extent buffer (execRegExpCore's spans mode), reused
	reScanSpans []int         // reSimpleReplace's match extents, reused
	reWideRunes []rune        // reASCIIInput's buffer, reused
	reWideInput regexp2.Subject
	reWideRef   uint32 // the flat cell reWideInput widened, and mem.SweepGen() then (0: none)
	reWideGen   uint64
	reText      []byte // reSimpleExec's copy of a matched subject, reused
	reInitCache map[reInitKey]reInitEntry
	reLitCache  map[[2]uint32]reLitEntry // regexp literals by their pinned const refs (newRegExpConst)
	reLitTable  uint32                   // reLitCache's machine-readable copy (value.TagReLitTable), 0 until its first entry

	// buildingOverflowErr guards throwStackOverflow against re-entering itself: constructing the RangeError
	// runs a [[Set]], and a user setter on the prototype chain would push a frame into the full stack.
	buildingOverflowErr bool
	// loweredDepth > 0 means a lowered-tier activation (the native driver, or an emulator run) is on the
	// stack. GC is suppressed there too: the frame scan reads each slot as a {kind, payload} pair, but a
	// lowered frame keeps a value's kind in a DIFFERENT register's payload lane (slot kind lanes are
	// stale), and the emulator's register file is a Go slice the arena GC never sees. A fresh ref held only
	// in lowered registers across a bytecode callee's safe point would be swept and reused. The precise
	// successor is per-exit-site ref maps (see exitStackRef).
	loweredDepth int
	// hook is the host call exit the native code makes into Go (HostExit); run is the innermost native
	// driver's state it reads and leaves for the driver.
	hook load.HostHook
	run  nativeRun
	// stagedArgs holds the arguments of CallStaged calls Call takes, as a stack of them: a nested
	// call's above its caller's.
	stagedArgs []value.Value

	// idxMemo caches "does this receiver's prototype chain carry indexed properties" for the hole-skipping
	// array methods (idxHas), so a sparse array is O(real elements) not O(length). It is invalidated
	// whenever vm.Call runs (the only way a chain mutation can happen between two idxHas calls), and keyed
	// on the prototype ref, not the receiver, so arrays sharing Array.prototype share one entry.
	idxMemoProto uint32
	idxMemoVal   bool
	idxMemoOK    bool
	// pressureSeen is the heap cursor (mem.HdrHeapNext) of HostExit's last check for heap pressure
	// that found none (pressureAt).
	pressureSeen uint64

	// deadline is a cooperative bound (zero: none), on the monotonic clock as the embedder's context's,
	// checked at the dispatch safe point, sampled every few thousand ops via deadlineTick. Set via
	// SetDeadline (see ErrDeadlineExceeded).
	deadline     time.Time
	deadlineTick uint32

	// OpArrayMethodGuard's table (installArrayMethodTable): per bytecode.ArrayMethod* id, the interned
	// key and the intrinsic fn ref %Array.prototype% holds under it.
	arrayMethodKeys [bytecode.NumArrayMethods]uint32

	// ctorProtoCache maps a host constructor ref to its immutable .prototype (hostCtorProto); dropped at
	// every collection.
	ctorProtoCache map[uint32]uint32

	// shapeBirths holds the roots births install and whether literal templates carry shapes (shape.go).
	shapeBirths shapeBirths

	// intrArmed makes the bytecode tier's sampled safe point check the interrupt word (EnableInterrupt,
	// SetDeadline). intrTimer requests the interrupt when the deadline passes, which is what stops native
	// code: its loops poll the word, never the clock.
	intrArmed bool
	intrTimer *time.Timer
	hostIntr  hostInterrupts
	// prof is the CPU profile being recorded (StartCPUProfile), profiling whether one is, profHost the
	// innermost host function running and profHostAt the depth of JS entries it runs at.
	prof       *profiler
	profiling  bool
	profHost   value.Value
	profHostAt int
	heapProf   *heapProfiler // StartSamplingHeapProfiler's
	// gcHold > 0 defers every collection (HoldCollection).
	gcHold int
	// gcCycles counts the collections that marked; gcVerify checks minor ones (tests, verifyDue), and
	// verifySkipped counts those since the last check. incVerify checks every incremental mark's
	// final pause (verifyMarking); incMarks counts the incremental marks begun, incSteps their steps.
	gcCycles      uint64
	gcVerify      bool
	verifySkipped uint64
	incVerify     bool
	incMarks      uint64
	incSteps      uint64
	// gcFull makes every collection a full one (tests that count what a collection leaves).
	gcFull bool
	// pollTick counts down the Go-side builtin loop steps between reads of the interrupt word (poll).
	pollTick int32
	// intrSet: intrTimer is armed for the current deadline. intrFired counts the timer's callbacks that
	// have finished, intrSeen is its value when the timer was armed, and intrFiredAt is when the last
	// callback ran (written before it counts itself).
	intrSet     bool
	intrFired   atomic.Uint32
	intrSeen    uint32
	intrFiredAt time.Time

	// objToStringHosts and errToStringHosts are the host-table ids of every realm's
	// Object.prototype.toString and Error.prototype.toString, which NoSideEffectsToString recognizes.
	objToStringHosts, errToStringHosts []uint32

	// hostRoots are values the embedder holds (the js package's pinned Values), by slot: roots of every
	// collection until cleared.
	hostRoots []value.Value
	// objTemplates are the boilerplates of the embedder's object templates (TemplateBoilerplate): roots
	// of every collection until released (ReleaseTemplateBoilerplate).
	objTemplates []uint32
	// hostLocals are the local Values of the embedder's scoped host calls running (the js package's
	// HandleScope), a stack each call truncates on return: roots of every collection.
	hostLocals []value.Value
	// entryArgs are the arguments calls from Go passed the sloppy functions they run (legacyargs.go),
	// a stack each call truncates when its frame is popped: roots of every collection.
	entryArgs []entryArgs
	// boundArgs is the reused stack the arguments a call gathers live on (callBound's, regArgs'), a
	// window per call.
	boundArgs []value.Value
	// weakHostRoots are the embedder's weak references (V8's Global made weak): not roots; the weak
	// pass clears one whose object died (weakhost.go).
	weakHostRoots []value.Value
	// hostDataRefs are the objects with embedder data, by slot (0 for a free slot); not roots: the weak
	// pass moves the slot of one that died to hostDataDead, which the embedder takes (weakhost.go).
	hostDataRefs, hostDataDead, hostDataFree []uint32
	// privateSyms are the private symbols (privatesym.go), rooted for the VM's lifetime, and
	// privateSymLo..privateSymHi the range of their refs.
	privateSyms                []value.Value
	privateSymLo, privateSymHi uint32
}

// callCtx is the VM state a host call saves on entry and puts back as a whole when it returns.
type callCtx struct {
	// Legacy Function.prototype.caller support. activeFrame/activeFunc track the currently-executing
	// bytecode frame and its packed (module,index) function ref, updated at each frame transition and
	// saved/restored across a nested dispatch. A non-strict function's .caller getter walks the frame's
	// call record.
	activeFrame mem.Ref
	activeFunc  uint32
	// callIPFrame/callIP publish the instruction the running bytecode frame is calling out to Go from,
	// cleared when the call returns (stack traces, errorstack.go). dispFrame/dispPC are the innermost
	// dispatch's frame and the pc just past the instruction it is stepping (-1 before the first).
	callIPFrame mem.Ref
	callIP      int32
	dispFrame   mem.Ref
	// hostCell is the function cell of the host builtin the host-call sites invoke last: a builtin
	// whose state lives in its own cell (NewSlotAccessor's) reads it at entry. hostActs are the calls
	// of builtins with a frame running, innermost last (builtinframe.go).
	hostCell uint32
	hostActs []hostAct
	// boundResolving is the call of a promise resolving function callBound is making: V8's are
	// closures, called on their receiver, so the builtin frame of the host function a resolving
	// function is bound over shows the resolving function and that receiver (pushHostAct).
	boundResolving boundCall
	// jsEntry names the innermost entry from Go into JS, out of the jsEntries made; builtinEntries are
	// the ones builtins made themselves (enterJS).
	jsEntry, jsEntries uint64
	builtinEntries     []builtinEntry
	genSteps           []genStep
	dispPC             int
	// hostCallDepth > 0 means a host (Go) builtin is on the stack. GC is suppressed there: a host function
	// may hold a freshly allocated cell in a Go local, which is not a markable root.
	hostCallDepth int
	// hostLifted is how many of the host builtins on the stack (hostCallDepth) lifted its GC hold for the
	// call into JS they are making,
	// holding nothing unrooted (forwardCall, LeaveHostCall): a collection may run when every one has.
	hostLifted int
	// handlerGrows counts the handler stacks a push freed for a larger one (ensureHandlerCap).
	handlerGrows uint32
	// hostFrameMark is mem.StackUsed() as of the innermost host (Go builtin) activation: the watermark
	// enterHostActivation uses to tell a pure-Go hop, charged to the call stack, from a lap that already
	// pushed a JS frame. Only read while hostCallDepth > 0.
	hostFrameMark uintptr
	// hostNewTarget carries the active [[Construct]] newTarget into a host constructor invocation: construct()
	// sets it just before vm.Call(ctor,...) and clears it after, so a host ctor reading it at entry knows
	// it was called with `new`. Needed by non-global host ctors (Temporal.*), whose plain-call `this` is
	// the namespace object. Capture it at entry only.
	hostNewTarget value.Value
}

// SetHostRoot keeps v alive in the embedder's root slot i until ClearHostRoot(i).
func (vm *VM) SetHostRoot(i int, v value.Value) {
	for len(vm.hostRoots) <= i {
		vm.hostRoots = append(vm.hostRoots, value.Undefined)
	}
	vm.hostRoots[i] = v
}

// HostRoot is the embedder's root slot i.
func (vm *VM) HostRoot(i int) value.Value {
	if i < len(vm.hostRoots) {
		return vm.hostRoots[i]
	}
	return value.Undefined
}

// ClearHostRoot releases the embedder's root slot i.
func (vm *VM) ClearHostRoot(i int) {
	if i < len(vm.hostRoots) {
		vm.hostRoots[i] = value.Undefined
	}
}

// PushHostLocal roots v on the local stack of the embedder's scoped host calls and returns its index.
func (vm *VM) PushHostLocal(v value.Value) int {
	vm.hostLocals = append(vm.hostLocals, v)
	return len(vm.hostLocals) - 1
}

// PushHostLocals is PushHostLocal of each of vs, in one push: the index of the first.
func (vm *VM) PushHostLocals(vs []value.Value) int {
	n := len(vm.hostLocals)
	vm.hostLocals = append(vm.hostLocals, vs...)
	return n
}

// HostLocalCount is the depth of the local stack.
func (vm *VM) HostLocalCount() int { return len(vm.hostLocals) }

// HostLocal is the local at index i, which must be below HostLocalCount.
func (vm *VM) HostLocal(i int) value.Value { return vm.hostLocals[i] }

// TruncateHostLocals pops the local stack to depth n.
func (vm *VM) TruncateHostLocals(n int) { vm.hostLocals = vm.hostLocals[:n] }

// ZZDeadlineFireDelay delays the deadline timer's interrupt request (tests widen the window in which
// the timer races a run's other limits).
var ZZDeadlineFireDelay time.Duration

// SetDeadline arms (or, with the zero Time, disarms) a cooperative wall-clock bound: once t passes, a
// run in progress aborts at the next dispatch safe point with ErrDeadlineExceeded. Off by default.
//
// Native code never reads the clock: a timer sets the interrupt word when t passes, and every native
// loop back edge polls that word (docs/08). The one timer is re-armed rather than reallocated.
// Disarming a timer that already fired waits for its callback, so its request lands before the caller
// clears the interrupt word, never on the next run.
func (vm *VM) SetDeadline(t time.Time) {
	if vm.intrSet {
		vm.intrSet = false
		if !vm.intrTimer.Stop() {
			for vm.intrFired.Load() == vm.intrSeen {
				runtime.Gosched()
			}
		}
	}
	vm.deadline = t
	if t.IsZero() {
		return
	}
	vm.intrArmed = true
	vm.intrSeen = vm.intrFired.Load()
	vm.intrSet = true
	if vm.intrTimer == nil {
		vm.intrTimer = time.AfterFunc(time.Until(t), vm.fireDeadline)
	} else {
		vm.intrTimer.Reset(time.Until(t))
	}
}

// fireDeadline is intrTimer's callback: the interrupt request, then the count SetDeadline waits on.
func (vm *VM) fireDeadline() {
	if d := ZZDeadlineFireDelay; d > 0 {
		time.Sleep(d)
	}
	vm.intrFiredAt = time.Now()
	vm.mem.RequestInterrupt()
	vm.intrFired.Add(1)
}

// DeadlineFiredAt reports when the timer of the deadline SetDeadline last armed fired, false if it has
// not: when the interrupt word asked the run that deadline bounded to stop. Native code polls only that
// word, so it stops when the timer fires, which on a loaded machine can be well after the deadline. The
// owner goroutine, between runs.
func (vm *VM) DeadlineFiredAt() (time.Time, bool) {
	if vm.intrFired.Load() == vm.intrSeen {
		return time.Time{}, false
	}
	return vm.intrFiredAt, true
}

// EnableInterrupt arms the bytecode tier's check of the interrupt word, so Interrupt stops code on
// every tier; native loops poll it regardless. The owner goroutine only, before running.
func (vm *VM) EnableInterrupt() { vm.intrArmed = true }

// Interrupt aborts the run in progress, or the next one, with ErrInterrupted (ErrDeadlineExceeded if
// the deadline has passed). Safe from any goroutine. The request stays until ClearInterrupt, so code
// that a layer converts the error into an exception for cannot run on. An Atomics.wait it blocks in
// wakes for it.
func (vm *VM) Interrupt() {
	vm.mem.RequestInterrupt()
	vm.hostIntr.poke()
}

// ClearInterrupt withdraws an Interrupt (or an expired deadline's request). The owner goroutine.
func (vm *VM) ClearInterrupt() { vm.mem.ClearInterrupt() }

// InterruptPending reports whether ClearInterrupt has a request to clear.
func (vm *VM) InterruptPending() bool { return vm.mem.InterruptPending() }

// interruptErr is the error an observed interrupt request aborts with: the deadline's, once its timer
// fired or its time has passed.
func (vm *VM) interruptErr() error {
	if vm.intrSet && vm.intrFired.Load() != vm.intrSeen || vm.deadlinePassed() {
		return ErrDeadlineExceeded
	}
	return ErrInterrupted
}

// builtinPollEvery is how many Go-side builtin loop steps pass between reads of the interrupt word.
const builtinPollEvery = 4096

// poll is the safe point of a Go builtin loop whose trip count one JS call controls (a sort, a JSON
// walk, a generic array method over a huge length): every builtinPollEvery calls it reads the
// interrupt word, which SetDeadline's timer and Interrupt raise, and returns the error the dispatch
// loop would. The common case is a decrement and a branch.
func (vm *VM) poll() error {
	if vm.pollTick--; vm.pollTick >= 0 {
		return nil
	}
	return vm.pollSlow()
}

// pollBlock is the block size of a tight Go loop (a few ns a step), which reads the interrupt word once
// per block (pollBlockAt) rather than counting down on every step. A loop whose iteration costs tens
// to hundreds of ns reads the flag itself on every iteration (vm.mem.InterruptFlag with
// atomic.LoadUint32).
const pollBlock = 1024

// pollBlockAt is the poll of a tight loop that works through n steps in blocks of pollBlock. Called
// with the start of a block, it returns the block's end and, before every block but the first, reads
// the interrupt word. The first block is free: a call over at most pollBlock steps ends in
// microseconds, and that is the common one.
func (vm *VM) pollBlockAt(lo, n int) (hi int, err error) {
	hi = min(lo+pollBlock, n)
	if lo > 0 {
		err = vm.pollSlow()
	}
	return hi, err
}

// pollBy is poll for a loop that charges its steps in groups, a stride of iterations or a chunk of bytes
// of linear work: the interrupt word is read as often as it would be after n single polls. A charge of
// builtinPollEvery or more reads it every time.
func (vm *VM) pollBy(n int) error {
	if n < builtinPollEvery {
		if vm.pollTick -= int32(n); vm.pollTick >= 0 {
			return nil
		}
	}
	return vm.pollSlow()
}

// pollSlow stays a call: inlined into poll and pollBy it takes them past the inliner's budget. Under a
// deadline it also reads the clock, as the dispatch safe point does, so a builtin stops at the deadline
// when a loaded machine runs the deadline's timer late.
//
//go:noinline
func (vm *VM) pollSlow() error {
	vm.pollTick = builtinPollEvery
	if vm.mem.InterruptRequested() {
		return vm.interruptErr()
	}
	if vm.deadlinePassed() {
		return ErrDeadlineExceeded
	}
	vm.RunInterrupts()
	if vm.profiling {
		vm.profSample(nil, 0, vm.profHostHere())
	}
	return nil
}

// deadlinePassed reports whether a deadline is set and its time has come.
func (vm *VM) deadlinePassed() bool {
	return !vm.deadline.IsZero() && !time.Now().Before(vm.deadline)
}

// How the running frame last parked (or that it ran to completion), set by OpYield and read by the
// resume drivers. `await` and `yield` both park via OpYield (await sets the C operand).
const (
	suspendNone    uint8 = iota // ran to OpReturn (completed)
	suspendYield                // parked at `yield`
	suspendAwait                // parked at `await`
	suspendInitial              // parked at OpGenStart — after eager parameter instantiation, before the body
)

// How stepFrame resumes a parked frame: deliver the value to the `yield`/`await` (the .next() case),
// inject it as a thrown exception (gen.throw / await rejection), or inject a return completion that
// runs any finally on the way out (gen.return).
const (
	resumeNext uint8 = iota
	resumeThrow
	resumeReturn
)

// Option configures a VM at construction.
type Option func(*VM)

// WithNative runs a program's functions on baseline code (docs/71), linked from hand-written templates
// ahead of time: every function of a unit as the unit first runs. Without it every function runs on
// the bytecode tier.
func WithNative() Option {
	return func(vm *VM) { vm.useNative = true }
}

// WithJIT runs baseline code only where it is hot: a function links once its calls and loop back
// edges reach jitThreshold, and a hot loop moves its running activation onto the new code.
func WithJIT() Option {
	return func(vm *VM) { vm.useNative, vm.jit = true, true }
}

// WithShapes gives the realms' plain objects hidden classes (docs/45). On by default.
func WithShapes() Option {
	return func(vm *VM) { vm.shapes = true }
}

// WithoutShapes leaves the realms' plain objects without hidden classes: every receiver is unshaped.
func WithoutShapes() Option {
	return func(vm *VM) { vm.shapes = false }
}

// registerICShapes has the heap empty the ways of cell's n value.ICEntrySize entries that name a dead
// cell (heap.RegisterShapeRefs), on a VM with shapes: a way left naming a freed shape could match the
// next shape born at its ref.
func (vm *VM) registerICShapes(cell, n uint32) {
	if vm.shapes {
		var ways [value.ICWays]uint32
		for w := range ways {
			ways[w] = uint32(value.ICWayShapeOff + w*value.ICWaySize)
		}
		vm.heap.RegisterShapeRefs(cell, value.ICEntrySize, n, ways[:]...)
	}
}

// newICCell makes a TagInlineCache cell of size bytes whose first n value.ICEntrySize entries are born
// cold, their ways empty (value.ICWayEmpty), registered with the collector (registerICShapes).
func (vm *VM) newICCell(size, n uint32) (mem.Ref, error) {
	cell, err := vm.mem.Alloc(value.TagInlineCache, size)
	if err != nil {
		return 0, err
	}
	for i := range int(n) {
		for w := range value.ICWays {
			vm.writeU32(uint32(cell), i*value.ICEntrySize+value.ICWayShapeOff+w*value.ICWaySize, value.ICWayEmpty)
		}
	}
	vm.registerICShapes(uint32(cell), n)
	return cell, nil
}

// WithCannotBlock gives this agent [[CanBlock]] = false: Atomics.wait throws a TypeError on it rather
// than suspending (AgentCanSuspend). Atomics.waitAsync is unaffected.
func WithCannotBlock() Option {
	return func(vm *VM) { vm.cannotBlock = true }
}

// defaultStackTraceLimit is V8's --stack-trace-limit default (JSC's is 100).
const defaultStackTraceLimit = 10

// WithStackTraceLimit makes n the Error.stackTraceLimit every realm starts with, as V8's
// --stack-trace-limit does.
func WithStackTraceLimit(n int) Option {
	return func(vm *VM) { vm.initialStackTraceLimit = n }
}

// SetStackTraceLimit makes n the Error.stackTraceLimit of the realms made from now on, as setting
// V8's --stack-trace-limit while it runs (V8::SetFlagsFromString) does.
func (vm *VM) SetStackTraceLimit(n int) { vm.initialStackTraceLimit = n }

// New constructs a VM over the given Memory substrate, applying any options.
func New(m *mem.Memory, opts ...Option) *VM {
	vm := &VM{mem: m, shapes: enableShapes, hostNewTarget: value.Undefined, pendingNewTarget: value.Undefined,
		initialStackTraceLimit: defaultStackTraceLimit}
	// The embedder's continuation-preserved data (V8's ContinuationPreservedEmbedderData) lives in the
	// arena header (mem.HdrContinuation), where the native builtins read it: each reaction captures it
	// when made and runs with it restored. Node's AsyncContextFrame is it.
	vm.SetContinuationData(value.Undefined)
	f := newRealmFields(0)
	vm.moduleByPath, vm.moduleSources, vm.hostSlot = f.moduleByPath, f.moduleSources, f.hostSlot
	vm.nat.M = m
	vm.nat.SiteMiss = siteMiss()
	vm.heap.Mem = m
	vm.heap.ChainLinkAppended = vm.chainLinkAppended
	vm.tracer.H, vm.tracer.Hook = &vm.heap, vm.traceHook
	vm.hook.Handler = vm
	m.WriteUint64(mem.HdrJitCore, jitcore.Table())
	vm.goCallee.C = vm
	jitcore.SetGoCallee(unsafe.Pointer(unsafe.SliceData(m.Bytes())), &vm.goCallee)
	jitcore.SetLabCall(unsafe.Pointer(unsafe.SliceData(m.Bytes())))
	if genForTest && m.Fresh() {
		m.SetGenerational(true)
		m.SetSweepPoison(genVerifyForTest)
	}
	vm.gcVerify = genVerifyForTest && m.Generational()
	if incForTest {
		m.SetIncremental(true)
		if incVerifyForTest {
			m.SetSweepPoison(true)
		}
		vm.incVerify = incVerifyForTest
	}
	for _, opt := range opts {
		opt(vm)
	}
	m.WriteUint8(mem.HdrLegacyPow, vm.legacyPowFlag())
	vm.initTier2()
	return vm
}

// ensureGlobals returns the global object's ref, allocating and seeding it on first use with the
// language globals (undefined/NaN/Infinity).
func (vm *VM) ensureGlobals() (uint32, error) {
	if vm.globalObj != 0 {
		return vm.globalObj, nil
	}
	o, err := vm.newObject()
	if err != nil {
		return 0, err
	}
	vm.globalObj = o.Ref()
	// Scope objects keep their data properties BOXED (shared slots): the global box cache
	// (TagGlobalCache) hands lowered code a binding's box ref, which must survive overwrites.
	// appendPropAt honors this flag.
	vm.writeU32(vm.globalObj, value.ObjFlagsOff, vm.readU32(vm.globalObj, value.ObjFlagsOff)|value.ObjBoxedProps)
	vm.shapeDemote(vm.globalObj)
	// The global lexical environment record: a bare null-prototype object; only compiler-routed lexical
	// names are looked up on it, each hoisted, so a prototype chain is never walked.
	lex, lerr := vm.newObject()
	if lerr != nil {
		return 0, lerr
	}
	vm.globalLexicalObj = lex.Ref()
	vm.writeU32(vm.globalLexicalObj, value.ObjProtoOff, 0)
	vm.shapeDemote(vm.globalLexicalObj)
	vm.writeU32(vm.globalLexicalObj, value.ObjFlagsOff, vm.readU32(vm.globalLexicalObj, value.ObjFlagsOff)|value.ObjBoxedProps)
	vm.shapeDemote(vm.globalLexicalObj)
	seeds := []struct {
		name string
		val  value.Value
	}{
		{"undefined", value.Undefined},
		{"NaN", value.Number(math.NaN())},
		{"Infinity", value.Number(math.Inf(1))},
	}
	for _, s := range seeds {
		// Non-writable, non-enumerable, non-configurable per spec.
		k, err := vm.internPropKey(s.name)
		if err != nil {
			return 0, err
		}
		if err := vm.defineOwnProp(vm.globalObj, k, s.val, 0); err != nil {
			return 0, err
		}
	}
	return vm.globalObj, nil
}

// putGlobal is the PutValue of an unqualified reference. In strict mode an assignment to an
// unresolvable reference is a ReferenceError, and a failed [[Set]] on a non-writable global
// (undefined/NaN/Infinity) is a TypeError. Sloppy mode creates the binding / silently ignores.
func (vm *VM) putGlobal(name string, v value.Value, strict bool) error {
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return err
	}
	return vm.putGlobalRef(keyRef, v, strict)
}

// putGlobalRef is putGlobal with the key already interned (the OpSetGlobal C=1 hot path).
func (vm *VM) putGlobalRef(keyRef uint32, v value.Value, strict bool) error {
	// Global environment SetMutableBinding: the declarative (lexical) record first, then the object
	// record. The compiler routes a known lexical to OpSetGlobalLex, so this branch only fires for names
	// it could not resolve statically (indirect-eval / `with` assignment to a script-level let/const).
	if _, bound := vm.getProp(vm.globalLexicalObj, keyRef); bound {
		return vm.putGlobalOnRef(vm.globalLexicalObj, keyRef, v, strict)
	}
	if e, target := vm.globalInterceptor(); e != nil {
		return vm.icPutGlobal(e, target, keyRef, v, strict)
	}
	return vm.putGlobalOnRef(vm.globalObj, keyRef, v, strict)
}

// readGlobalResolved is the general global READ (OpGetGlobal): GetBindingValue checks the declarative
// (lexical) record first, then the object record. It lets indirect-eval / `with` code see a
// script-level let/const.
func (vm *VM) readGlobalResolved(name string) (value.Value, error) {
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return value.Undefined, err
	}
	return vm.readGlobalResolvedRef(keyRef)
}

// readGlobalResolvedRef is readGlobalResolved with the key already interned (the OpGetGlobal hot path).
func (vm *VM) readGlobalResolvedRef(keyRef uint32) (value.Value, error) {
	if v, bound := vm.getProp(vm.globalLexicalObj, keyRef); bound { // lexical record (null proto, own only)
		if v.IsMissing() {
			return value.Undefined, vm.throwRef("Cannot access '" + vm.strContentBE(keyRef) + "' before initialization")
		}
		return v, nil
	}
	if e, target := vm.globalInterceptor(); e != nil {
		return vm.icReadGlobal(e, target, keyRef, false)
	}
	return vm.readGlobalFromRef(vm.globalObj, keyRef)
}

// readGlobalForTypeof is the OpGetGlobal typeof-mode read (operand C=1): an unresolvable name yields
// undefined rather than a ReferenceError. A bound-but-Missing lexical (TDZ) still throws.
func (vm *VM) readGlobalForTypeof(name string) (value.Value, error) {
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return value.Undefined, err
	}
	return vm.readGlobalForTypeofRef(keyRef)
}

// readGlobalForTypeofRef is readGlobalForTypeof with the key already interned.
func (vm *VM) readGlobalForTypeofRef(keyRef uint32) (value.Value, error) {
	if v, bound := vm.getProp(vm.globalLexicalObj, keyRef); bound { // lexical record: own data slot, never an accessor
		if v.IsMissing() {
			return value.Undefined, vm.throwRef("Cannot access '" + vm.strContentBE(keyRef) + "' before initialization")
		}
		return v, nil
	}
	if e, target := vm.globalInterceptor(); e != nil {
		return vm.icReadGlobal(e, target, keyRef, true)
	}
	has, err := vm.globalHasRef(vm.globalObj, keyRef)
	if err != nil {
		return value.Undefined, err
	}
	if has {
		return vm.readBoundGlobal(vm.globalObj, keyRef)
	}
	return value.Undefined, nil // unresolvable: typeof yields "undefined"
}

// putGlobalOn is putGlobal against an explicit backing object: vm.globalObj for OpSetGlobal C=1, or
// vm.globalLexicalObj for OpSetGlobalLex C=1 (the binding is always present, so the
// strict-unresolvable branch never trips).
func (vm *VM) putGlobalOn(obj uint32, name string, v value.Value, strict bool) error {
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return err
	}
	return vm.putGlobalOnRef(obj, keyRef, v, strict)
}

// putGlobalOnRef is putGlobalOn with the key already interned.
func (vm *VM) putGlobalOnRef(obj, keyRef uint32, v value.Value, strict bool) error {
	if strict {
		has, err := vm.globalHasRef(obj, keyRef)
		if err != nil {
			return err
		}
		if !has {
			thrown, err := vm.referenceError(vm.strContentBE(keyRef))
			if err != nil {
				return err
			}
			return &ThrownError{Value: thrown}
		}
	}
	if cur, bound := vm.getProp(obj, keyRef); bound && cur.IsMissing() {
		// Assignment to a script-level let/const before its declaration ran (TDZ): the binding exists as the
		// sentinel but is uninitialized. The declaration's own initializer stores via setGlobal (C=0), which
		// skips this check.
		return vm.throwRef("Cannot access '" + vm.strContentBE(keyRef) + "' before initialization")
	}
	ok, err := vm.setPropResult(obj, keyRef, v)
	if err != nil {
		return err
	}
	if !ok {
		// The global lexical record only holds let/const, so a failed [[Set]] there is an assignment to a
		// non-writable const: a TypeError in both strict and sloppy mode. This catches a const assignment the
		// compiler could not (declared in another script / indirect eval).
		if obj == vm.globalLexicalObj {
			return vm.throwType("Assignment to constant variable.")
		}
		return vm.strictSetFail(strict, vm.refValue(obj), keyRef)
	}
	return nil
}

// setGlobal stores name -> v as a property of the global object. It is the OpSetGlobal C=0 path: a
// DECLARED global binding (var/function hoist + initializer, the let/const TDZ sentinel + initializer),
// writable and enumerable but non-configurable per spec, unlike a sloppy implicit global created by
// putGlobal (C=1). defineOwnProp reuses an existing property's box, so a cached box ref
// (TagGlobalCache) survives an overwrite.
func (vm *VM) setGlobal(name string, v value.Value) error {
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return err
	}
	return vm.setGlobalRef(keyRef, v)
}

// setGlobalRef is setGlobal with the key already interned.
func (vm *VM) setGlobalRef(keyRef uint32, v value.Value) error {
	g := vm.globalObj
	if e, target := vm.globalInterceptor(); e != nil {
		// V8 initializes a declared global with a store, which the setter sees before the global does.
		hit, err := vm.icCallSet(e.named, value.NewObject(e.global), vm.keyValue(keyRef), v, true, false)
		if err != nil || hit {
			return err
		}
		g = target
	}
	// CreateGlobalVar/FunctionBinding: an existing non-configurable global keeps its attributes; only its
	// value is updated.
	if _, _, flags, found := vm.ownEntry(g, keyRef); found && flags&value.PropConfigurable == 0 {
		return vm.defineOwnProp(g, keyRef, v, flags)
	}
	flags := uint32(value.PropWritable | value.PropEnumerable)
	// eval code's top-level var/function bindings are configurable (deletable); a Script's are not.
	if vm.curMid < len(vm.modules) && vm.modules[vm.curMid].deletable {
		flags |= value.PropConfigurable
	}
	return vm.defineOwnProp(g, keyRef, v, flags)
}

// setGlobalOn is setGlobal against an explicit backing object: vm.globalObj, or vm.globalLexicalObj
// for the OpSetGlobalLex C=0 define path.
func (vm *VM) setGlobalOn(obj uint32, name string, v value.Value) error {
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return err
	}
	return vm.setGlobalOnRef(obj, keyRef, v)
}

// setGlobalOnRef is setGlobalOn with the key already interned.
func (vm *VM) setGlobalOnRef(obj, keyRef uint32, v value.Value) error {
	return vm.defineOwnProp(obj, keyRef, v, value.PropWritable|value.PropEnumerable)
}

// readGlobalFrom implements OpGetGlobal / OpGetGlobalLex: read `name` off obj (the global object or the
// global lexical record). An unbound name is a ReferenceError; a bound-but-Missing one is a let/const
// read in its TDZ (also a ReferenceError).
func (vm *VM) readGlobalFrom(obj uint32, name string) (value.Value, error) {
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return value.Undefined, err
	}
	return vm.readGlobalFromRef(obj, keyRef)
}

// readGlobalFromRef is readGlobalFrom with the key already interned.
func (vm *VM) readGlobalFromRef(obj, keyRef uint32) (value.Value, error) {
	has, err := vm.globalHasRef(obj, keyRef)
	if err != nil {
		return value.Undefined, err
	}
	if !has { // GetBindingValue: an absent binding is a ReferenceError
		thrown, terr := vm.referenceError(vm.strContentBE(keyRef))
		if terr != nil {
			return value.Undefined, terr
		}
		return value.Undefined, &ThrownError{Value: thrown}
	}
	return vm.readBoundGlobal(obj, keyRef)
}

// readBoundGlobal is GetBindingValue of a binding HasBinding found on obj (the global object or the
// global lexical record).
func (vm *VM) readBoundGlobal(obj, keyRef uint32) (value.Value, error) {
	// Read through readMember so an accessor binding on the global object runs its getter.
	v, rerr := vm.readMember(value.NewObject(obj), obj, keyRef)
	if rerr != nil {
		return value.Undefined, rerr
	}
	if v.IsMissing() { // a let/const read before its declaration ran (TDZ)
		return value.Undefined, vm.throwRef("Cannot access '" + vm.strContentBE(keyRef) + "' before initialization")
	}
	return v, nil
}

// hoistGlobalVar is the OpSetGlobal C=2 path: CreateGlobalVarBinding for a `var` hoist. It defines a
// writable, enumerable, non-configurable undefined global only if the global object has no own binding
// already: a `var Object` must not clobber the builtin. It is load-bearing for imported modules, whose
// top-level bindings are created on the global object at runtime.
func (vm *VM) hoistGlobalVar(name string) error {
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return err
	}
	return vm.hoistGlobalVarRef(keyRef)
}

// hoistGlobalVarRef is hoistGlobalVar with the key already interned.
func (vm *VM) hoistGlobalVarRef(keyRef uint32) error {
	g := vm.globalBacking() // a var declaration skips an interceptor (V8's OWN_SKIP_INTERCEPTOR)
	if _, _, _, found := vm.ownEntry(g, keyRef); found {
		return nil // already bound: don't clobber a builtin or an earlier declaration
	}
	return vm.defineOwnProp(g, keyRef, value.Undefined, value.PropWritable|value.PropEnumerable)
}

// DefineGlobal binds name to v as a property of the global object, creating or replacing the binding.
// It is how the host injects globals. A string/object/function value passed here must already live in
// (or reference) the VM's mem.
func (vm *VM) DefineGlobal(name string, v value.Value) error {
	if _, err := vm.ensureGlobals(); err != nil {
		return err
	}
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return err
	}
	// A built-in / host-injected global is writable and configurable but non-enumerable; user
	// `var`/`function` globals stay enumerable, so this host-injection path is where the distinction is drawn.
	return vm.defineOwnProp(vm.globalBacking(), keyRef, v, value.PropWritable|value.PropConfigurable)
}

// GlobalThis returns the global object as a value, or undefined if it is not yet allocated.
func (vm *VM) GlobalThis() value.Value {
	if vm.globalObj == 0 {
		return value.Undefined
	}
	return value.NewObject(vm.globalObj)
}

// LoadByteCode loads an in-process artifact, making it the program Run executes. Load is its on-disk
// sibling; both funnel into the same load seam.
func (vm *VM) LoadByteCode(art *bytecode.Artifact) error { return vm.load(art) }

// Load reads a .warp blob from r, decodes it into an artifact, and makes it the program Run executes.
// A decode failure is returned unwrapped from warpfile and leaves any previously loaded program untouched.
func (vm *VM) Load(r io.Reader) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	art, err := warpfile.DecodeCode(data)
	if err != nil {
		return err
	}
	return vm.LoadProgram(art)
}

// LoadProgram makes art the program Run executes: its functions run baseline code from their first
// call on a native VM (WithNative), the bytecode tier otherwise.
func (vm *VM) LoadProgram(art *bytecode.Artifact) error {
	if err := vm.load(art); err != nil {
		return err
	}
	vm.growFnTables()
	return vm.installNativeTable()
}

// EvalProgram registers an additional PRE-COMPILED unit in a live vm and runs its <main> as global
// Script code against the global scope. The artifact arrives with its index-parallel visa programs
// (exactly what LoadProgram takes), the unit claims a block of flat function ids, and its functions
// become ordinary members of vm.nat.Progs / nativeFns / nativeOK and of the native fn table the
// direct-call stub dispatches through, so eval, `new Function` and harness code can lower.
// Otherwise it is indirect eval except that a Script's top-level var/function bindings are
// non-deletable, its early errors run before any binding is created, and a repeat of the same
// artifact reuses the registered module.
func (vm *VM) EvalProgram(art *bytecode.Artifact) (value.Value, error) {
	return vm.evalUnit(art, false, nil, "", unitOrigin{}) // no source key: the caller supplies a prebuilt artifact
}

// load is the single internal install point shared by every Load* entry point. It frees the previous
// program's baseline code, so a reload never runs machine code linked from the previous program.
func (vm *VM) load(art *bytecode.Artifact) error {
	// Pre-allocate the global object: its ref (plus each declared var's box ref) is published in the const
	// pool below. It persists across reloads and is module 0's scope object.
	obj, err := vm.ensureGlobals()
	if err != nil {
		return err
	}
	// GlobalDeclarationInstantiation early errors, before any binding is created, so a rejected script
	// binds nothing.
	if derr := vm.checkGlobalDeclarations(art); derr != nil {
		return derr
	}
	// Build module 0 (pre-create its globals, resolve its constant pool); on failure the prior program's
	// state stays intact.
	m0, err := vm.buildModule(art, obj, false) // a Script: vars are non-configurable
	if err != nil {
		return err
	}
	// a reload's artifact is a fresh program; eval units and the flat function-id space are gone
	// (registerModule re-claims module 0's block from zero).
	vm.modules = nil
	vm.fnMid = nil
	vm.moduleByArt = nil
	vm.callees = nil
	vm.forgetModulePaths()   // the modules and their [[ModuleSource]] objects went with the table
	vm.anyDeferredNs = false // the deferred namespaces went with the module table
	// Retire the native fn table BEFORE freeing the pages: an entry is a raw absolute address into an
	// mmap'd page, and a stale one after munmap would be a wild jmp.
	vm.mem.WriteUint64(mem.HdrFnTable, 0)
	if vm.nat.Tab != 0 {
		vm.mem.Unpin(vm.nat.Tab) // reclaimed by the next sweep
		vm.nat.Tab, vm.nat.TabCap = 0, 0
	}
	vm.nat.Release()
	vm.hot = vm.hot[:0]
	vm.base = nil         // its refusals name flat ids, which a reload hands out again
	vm.registerModule(m0) // claims flat ids [0, len(Funcs)) and sizes the native tables
	vm.useModule(0)       // points art/constsRef/numConsts at module 0
	return nil
}

// buildConsts resolves art.Constants into a constant pool held IN MEM as a pinned TagConsts cell: each
// StringConst placeholder becomes a live, pinned heap string; index len(Constants) is the scope object
// ref (GlobalObjConst), followed by the per-VM runtime cells (ICCacheConst onward). It returns the cell
// ref and N; the caller stores them on the module. scopeObj is the object globals resolve against for
// this unit.
func (vm *VM) buildConsts(art *bytecode.Artifact, scopeObj uint32) (constsRef, numConsts, gcacheRef, nameIC uint32, err error) {
	n := len(art.Constants) + 1 + 20 // +20 trailing runtime-cell slots (ICCacheConst .. TierCountersConst)
	// The wide constants follow them (WideConstBase): no name is one, so the per-name tables stop at n.
	cell, err := vm.mem.Alloc(value.TagConsts, uint32(n+len(art.WideConstants))*uint32(mem.SlotSize))
	if err != nil {
		return 0, 0, 0, 0, err
	}
	vm.pinOwned(cell)
	put := func(idx int, v value.Value) {
		vm.mem.WriteSlot(cell+mem.Ref(mem.CellHeaderSize)+mem.Ref(idx)*mem.SlotSize, v.Pair())
	}
	resolve := func(k value.Value) (value.Value, error) {
		if k.IsBigIntConst() {
			bi := k.BigIntConstIndex()
			if int(bi) >= len(art.BigInts) {
				return value.Value{}, fmt.Errorf("vm: bigint const #%d out of range (have %d bigints)", bi, len(art.BigInts))
			}
			z, ok, err := vm.stringToBigInt(art.BigInts[bi])
			if err != nil {
				return value.Value{}, err
			}
			if !ok {
				return value.Value{}, fmt.Errorf("vm: malformed bigint literal %q", art.BigInts[bi])
			}
			bv, berr := vm.newBigInt(z)
			if berr != nil {
				return value.Value{}, berr
			}
			vm.pinOwned(mem.Ref(bv.Ref())) // a const survives GC, like const strings
			return bv, nil
		}
		if !k.IsStringConst() {
			return k, nil
		}
		si := k.StringConstIndex()
		if int(si) >= len(art.Strings) {
			return value.Value{}, fmt.Errorf("vm: string const #%d out of range (have %d strings)", si, len(art.Strings))
		}
		// Intern through the table (not a bare AllocString): a const's ref is its canonical interned ref, so a
		// lowered object's const-ref entry names and a VM-tier read agree and identical literals dedup.
		ref, serr := vm.internPropKey(art.Strings[si])
		if serr != nil {
			return value.Value{}, serr
		}
		return value.NewString(ref), nil
	}
	for i, k := range art.Constants {
		v, err := resolve(k)
		if err != nil {
			return 0, 0, 0, 0, err
		}
		put(i, v)
	}
	for i, k := range art.WideConstants {
		v, err := resolve(k)
		if err != nil {
			return 0, 0, 0, 0, err
		}
		put(art.WideConstBase()+i, v)
	}
	put(len(art.Constants), value.NewObject(scopeObj)) // GlobalObjConst
	put(art.ICCacheConst(), value.Undefined)           // no per-site cache: the per-name one is at NameICConst
	// Typeof table (TagTypeofTable): TypeofSlots u32 interned type-name refs indexed by a value's kind
	// word (masked to TypeofSlots-1, so a lowered load is always in bounds), the same table vm.typeOf
	// interns through. Pinned and untraced.
	toCell, terr := vm.mem.Alloc(value.TagTypeofTable, value.TypeofSlots*4)
	if terr != nil {
		return 0, 0, 0, 0, terr
	}
	vm.pinOwned(toCell)
	for k := 0; k < value.TypeofSlots; k++ {
		ref, ierr := vm.internPropKey(value.TypeofNameForKind(uint64(k)))
		if ierr != nil {
			return 0, 0, 0, 0, ierr
		}
		vm.mem.WriteU32(toCell, k*4, ref)
	}
	put(art.TypeofTableConst(), value.NewObject(uint32(toCell)))
	// Single-character string cache (TagCharTable): CharTableSlots u32 refs, one per ASCII code point, each
	// an interned one-character string; the lowered `s[i]` fast path reads it by byte value instead of
	// allocating per read. Built like the typeof table (every ref is already pinned, so no tracing).
	// Identical for every module, so ONE VM-wide cell serves them all.
	if vm.charTableRef == 0 {
		ctCell, cterr := vm.mem.Alloc(value.TagCharTable, value.CharTableSlots*4)
		if cterr != nil {
			return 0, 0, 0, 0, cterr
		}
		vm.mem.Pin(ctCell)
		for k := 0; k < value.CharTableSlots; k++ {
			ref, ierr := vm.internPropKey(string(rune(k)))
			if ierr != nil {
				return 0, 0, 0, 0, ierr
			}
			vm.mem.WriteU32(ctCell, k*4, ref)
		}
		vm.charTableRef = uint32(ctCell)
		vm.mem.WriteUint32(mem.HdrCharTable, uint32(ctCell))
	}
	put(art.CharTableConst(), value.NewObject(vm.charTableRef))
	// for-in enum cache (EnumCacheConst): ONE VM-wide pinned cell of value.EnumCacheSlots u32 key-array
	// refs. Born zero, so every lowered ENUMKEYS misses to SvcEnumKeys until that service fills its slot
	// (fillEnumCache). Untraced as a cell (TagInlineCache class); markRoots marks each array it holds.
	if vm.enumCacheRef == 0 {
		ecCell, ecErr := vm.mem.Alloc(value.TagInlineCache, value.EnumCacheSlots*4)
		if ecErr != nil {
			return 0, 0, 0, 0, ecErr
		}
		vm.mem.Pin(ecCell)
		vm.enumCacheRef = uint32(ecCell)
	}
	put(art.EnumCacheConst(), value.NewObject(vm.enumCacheRef))
	// Object-literal template directory (LitTemplateConst): one u32 per function of this artifact, born
	// zero; SvcNewObjectLit stores function i's template cell there on its first literal miss. Pinned and
	// untraced: every cell it names is pinned too.
	ltCell, ltErr := vm.mem.Alloc(value.TagInlineCache, uint32(max(len(art.Funcs), 1))*4)
	if ltErr != nil {
		return 0, 0, 0, 0, ltErr
	}
	vm.pinOwned(ltCell)
	put(art.LitTemplateConst(), value.NewObject(uint32(ltCell)))
	// The per-name property inline cache (NameICConst, module.icRef): one value.ICEntrySize entry per
	// name-const, born cold. Pinned and ref-free.
	icNames, icErr := vm.newICCell(uint32(n)*value.ICEntrySize, uint32(n))
	if icErr != nil {
		return 0, 0, 0, 0, icErr
	}
	vm.pinOwned(icNames)
	put(art.NameICConst(), value.NewObject(uint32(icNames)))
	counters, cErr := vm.tier2Counters(art)
	if cErr != nil {
		return 0, 0, 0, 0, cErr
	}
	put(art.TierCountersConst(), counters)
	// Global box cache (TagGlobalCache): liveGen + one {boxRef, genSeen} entry per name-const, the lowered
	// tiers' free-global fast path (layout in value.go). liveGen starts at 1 so the zeroed entries are
	// born invalid; SvcResolveGlobal recaches, vm.bumpGlobalGen invalidates. Pinned and untraced.
	gcCell, gerr := vm.mem.Alloc(value.TagGlobalCache, uint32(value.GCacheEntriesOff)+uint32(n)*uint32(value.GCacheEntrySize))
	if gerr != nil {
		return 0, 0, 0, 0, gerr
	}
	vm.pinOwned(gcCell)
	vm.mem.WriteU32(gcCell, value.GCacheGenOff, 1)
	put(art.GlobalCacheConst(), value.NewObject(uint32(gcCell)))
	if serr := vm.seedGlobalCache(uint32(gcCell), uint32(n), art, scopeObj); serr != nil {
		return 0, 0, 0, 0, serr
	}
	// Function-meta table (TagFnMeta): 6 fixed property-key refs + one interned .name ref per artifact
	// function, which an inline function birth (lowerMakeFunc) stamps into a fresh function object.
	// Interned through internPropKey, so each ref is the canonical key/name ref. Pinned and untraced.
	fmCell, ferr := vm.mem.Alloc(value.TagFnMeta, value.FnMetaBodySize(len(art.Funcs)))
	if ferr != nil {
		return 0, 0, 0, 0, ferr
	}
	vm.pinOwned(fmCell)
	for off, key := range map[int]string{
		value.FnMetaKeyLength: "length", value.FnMetaKeyName: "name",
		value.FnMetaKeyPrototype: "prototype", value.FnMetaKeyConstructor: "constructor",
		value.FnMetaKeyCaller: "caller", value.FnMetaKeyArguments: "arguments",
	} {
		ref, kerr := vm.internPropKey(key)
		if kerr != nil {
			return 0, 0, 0, 0, kerr
		}
		vm.mem.WriteU32(fmCell, off, ref)
	}
	for i := range art.Funcs {
		ref, nerr := vm.internPropKey(art.Funcs[i].Name)
		if nerr != nil {
			return 0, 0, 0, 0, nerr
		}
		vm.mem.WriteU32(fmCell, value.FnMetaNamesOff+i*4, ref)
	}
	put(art.FnMetaConst(), value.NewObject(uint32(fmCell)))
	// %String% constructor ref (IntrinsicStringConst) for the lowered `String(x).length` guard. For the
	// MAIN module this runs before InstallBuiltins, so the ref is still 0: a placeholder that never equals
	// a real ctor ref, so the guard misses and the safe path runs; installCtor("String") patches module 0's
	// slot. A module loaded after builtins (eval) sees the live ref.
	put(art.IntrinsicStringConst(), value.NewFunction(vm.stringCtorRef))
	// %Math% unary-method ref table (IntrinsicMathTableConst) for the lowered `Math.<m>(x)` guards: a
	// pinned TagMathMethods cell of 5 u32 refs. For the MAIN module it is born zeroed (each guard misses to
	// the real call) and installMath patches it; a module loaded after builtins sees the live refs.
	mmCell, mmErr := vm.mem.Alloc(value.TagMathMethods, value.MathTableBodySize)
	if mmErr != nil {
		return 0, 0, 0, 0, mmErr
	}
	vm.pinOwned(mmCell)
	for i := 0; i < value.MathTableSlots; i++ {
		vm.mem.WriteU32(mmCell, i*4, vm.mathMethodRefs[i])
	}
	put(art.IntrinsicMathTableConst(), value.NewObject(uint32(mmCell)))
	// sweepGen mirror (SweepGenMirrorConst): a VM-wide 1-word pinned cell holding a u32 copy of
	// mem.SweepGen(), guarding the ext-slot property-read IC's cached extension-cell refs. Every module's
	// slot points at the SAME cell; publishSweepGen keeps it current after each Sweep.
	if err := vm.ensureSweepMirror(); err != nil {
		return 0, 0, 0, 0, err
	}
	put(art.SweepGenMirrorConst(), value.NewObject(vm.sweepMirrorRef))
	if vm.keyedICRef == 0 {
		kiCell, kiErr := vm.newICCell(value.KeyedICSize, value.KeyedICEntries)
		if kiErr != nil {
			return 0, 0, 0, 0, kiErr
		}
		vm.mem.Pin(kiCell)
		vm.keyedICRef = uint32(kiCell)
		vm.mem.WriteUint32(mem.HdrKeyedIC, uint32(kiCell))
	}
	if vm.megaICRef == 0 && vm.shapes {
		mc, err := vm.mem.Alloc(value.TagInlineCache, value.MegaICSize)
		if err != nil {
			return 0, 0, 0, 0, err
		}
		vm.mem.Pin(mc)
		vm.heap.RegisterShapeRefs(uint32(mc), value.MegaSlotSize, value.MegaSlots, value.MegaShapeOff)
		vm.megaICRef = uint32(mc)
		vm.mem.WriteUint32(mem.HdrMegaIC, uint32(mc)+mem.CellHeaderSize)
	}
	// Predicate-method ref table (IntrinsicPredTableConst) for the lowered `Array.isArray(x)` /
	// `Number.isInteger(x)` guards: a pinned TagPredMethods cell of 2 u32 refs, born zeroed for the MAIN
	// module and patched by InstallBuiltins; a module loaded after builtins sees the live refs.
	pmCell, pmErr := vm.mem.Alloc(value.TagPredMethods, value.PredTableBodySize)
	if pmErr != nil {
		return 0, 0, 0, 0, pmErr
	}
	vm.pinOwned(pmCell)
	for i := 0; i < value.PredTableSlots; i++ {
		vm.mem.WriteU32(pmCell, i*4, vm.predMethodRefs[i])
	}
	put(art.IntrinsicPredTableConst(), value.NewObject(uint32(pmCell)))
	// %Number% constructor ref (IntrinsicNumberConst) for the lowered `Number(x)` guard; a zero placeholder
	// for the MAIN module as with IntrinsicStringConst, patched by installCtor("Number").
	put(art.IntrinsicNumberConst(), value.NewFunction(vm.numberCtorRef))
	// Array-push fold ref table (IntrinsicPushTableConst) for the lowered `arr.push(x)` guard: a pinned
	// TagPushMethods cell of 3 u32 refs (push fn, Array.prototype, Object.prototype), born zeroed for the
	// MAIN module and patched by InstallBuiltins.
	puCell, puErr := vm.mem.Alloc(value.TagPushMethods, value.PushTableBodySize)
	if puErr != nil {
		return 0, 0, 0, 0, puErr
	}
	vm.pinOwned(puCell)
	for i := 0; i < value.PushTableSlots; i++ {
		vm.mem.WriteU32(puCell, i*4, vm.pushMethodRefs[i])
	}
	put(art.IntrinsicPushTableConst(), value.NewObject(uint32(puCell)))
	// For-of dense-array-iterator fast-step ref table (IntrinsicForOfTableConst): a pinned TagForOfMethods
	// cell of u32 refs (%ArrayIteratorPrototype%.next + the 3 private key string refs). Born zeroed for the
	// MAIN module (the guard misses to the SvcIterNextCached fallback) and patched by installForOfTable.
	foCell, foErr := vm.mem.Alloc(value.TagForOfMethods, value.ForOfTableBodySize)
	if foErr != nil {
		return 0, 0, 0, 0, foErr
	}
	vm.pinOwned(foCell)
	for i := 0; i < value.ForOfTableSlots; i++ {
		vm.mem.WriteU32(foCell, i*4, vm.forOfMethodRefs[i])
	}
	put(art.IntrinsicForOfTableConst(), value.NewObject(uint32(foCell)))
	// for-of iterator-result scratch mirror (IterScratchMirrorConst): a VM-wide 1-word pinned cell holding
	// vm.iterScratch's ref (0 until the first for-of step builds it, see scratchIterResult). Every
	// module's slot points at the SAME cell; publishIterScratch keeps it current. The lowered dense fast
	// step reuses that one {value,done:false} object; a zero mirror misses to the fallback, which builds
	// and publishes it.
	if vm.iterScratchMirrorRef == 0 {
		isCell, isErr := vm.mem.Alloc(value.TagInlineCache, 4)
		if isErr != nil {
			return 0, 0, 0, 0, isErr
		}
		vm.mem.Pin(isCell)
		vm.iterScratchMirrorRef = uint32(isCell)
		vm.publishIterScratch()
	}
	put(art.IterScratchMirrorConst(), value.NewObject(vm.iterScratchMirrorRef))
	// Realm wrapper-prototype mirror (RealmProtoTableConst): the running realm's pinned TagRealmProtos
	// cell of value.RealmProtoSlots u32 object refs indexed by value KIND, the lowered primitive-holder
	// property IC's holder source. A module's slot points at the cell of the realm it is built in, whose
	// code it holds. For the MAIN module it is born all-zero (every probe misses to the service) and the
	// end of InstallBuiltins fills it.
	if err := vm.ensureRealmProtoMirror(); err != nil {
		return 0, 0, 0, 0, err
	}
	put(art.RealmProtoTableConst(), value.NewObject(vm.realmProtoMirrorRef))
	// Builtin fold table (IntrinsicFoldTableConst): ONE pinned value.TagFoldMethods cell of
	// bytecode.FoldTableSlots() u32 refs holding every fold row's intrinsic identities at
	// bytecode.FoldRefSlot(id, i). For the MAIN module it is born zeroed (every row's ref-compare misses,
	// i.e. the real call) and installFoldTable patches it. Pinned and untraced.
	fdCell, fdErr := vm.mem.Alloc(value.TagFoldMethods, uint32(bytecode.FoldTableBodySize()))
	if fdErr != nil {
		return 0, 0, 0, 0, fdErr
	}
	vm.pinOwned(fdCell)
	for i := 0; i < bytecode.FoldTableSlots(); i++ {
		vm.mem.WriteU32(fdCell, i*4, vm.foldRef(i))
	}
	put(art.IntrinsicFoldTableConst(), value.NewObject(uint32(fdCell)))
	// Method-guard registry (MethodGuardTableConst): ONE pinned value.TagMethodGuards cell of
	// bytecode.MethodGuardTableSlots() u32 words, four per row at bytecode.MethodGuardSlot(id, i). For the
	// MAIN module it is born zeroed (every row's ARMING word is 0, so every probe misses and the ordinary
	// MOV+GETPROP pair runs) and installMethodGuardTable patches it. Pinned and untraced.
	mgCell, mgErr := vm.mem.Alloc(value.TagMethodGuards, uint32(bytecode.MethodGuardTableBodySize()))
	if mgErr != nil {
		return 0, 0, 0, 0, mgErr
	}
	vm.pinOwned(mgCell)
	for i := 0; i < bytecode.MethodGuardTableSlots(); i++ {
		vm.mem.WriteU32(mgCell, i*4, vm.methodGuardWord(i/bytecode.MGSlotsPerRow, i%bytecode.MGSlotsPerRow))
	}
	put(art.MethodGuardTableConst(), value.NewObject(uint32(mgCell)))
	return uint32(cell), uint32(n), uint32(gcCell), uint32(icNames), nil
}

// publishIterScratch refreshes the IterScratchMirrorConst cell with the live vm.iterScratch ref (0
// until scratchIterResult first allocates the shared result object).
func (vm *VM) publishIterScratch() {
	if vm.iterScratchMirrorRef != 0 {
		vm.mem.WriteU32(mem.Ref(vm.iterScratchMirrorRef), 0, vm.iterScratch)
	}
}

// publishRealmProtos rewrites the RealmProtoTableConst cell with the ACTIVE realm's primitive wrapper
// prototypes, indexed by value kind. Called from publishRealmHeader (every loadRealm) and once at the
// end of InstallBuiltins.
//
// It writes EVERY slot, including the zeroes. The table is a mirror, not a cache: a realm whose
// %Symbol.prototype% is not built yet must leave that slot 0 (a guard miss), not the previous realm's.
// The lowered probe also re-reads the slot per read and identity-compares the cached holder, so even a
// mid-flight switch only costs a miss.
func (vm *VM) publishRealmProtos() {
	if vm.realmProtoMirrorRef == 0 {
		return
	}
	var slots [value.RealmProtoSlots]uint32
	slots[value.KindNumber] = vm.numberProto
	slots[value.KindSmi] = vm.numberProto // a Smi IS a number (value.Value.IsNumber covers both)
	slots[value.KindBool] = vm.boolProto
	slots[value.KindString] = vm.stringProto
	slots[value.KindSymbol] = vm.symbolProto
	slots[value.KindBigInt] = vm.bigintProto
	for k := 0; k < value.RealmProtoSlots; k++ {
		vm.mem.WriteU32(mem.Ref(vm.realmProtoMirrorRef), k*4, slots[k])
	}
	var args [value.RealmArgsIndexSlot + value.RealmArgsIndexKeys - value.RealmProtoSlots]uint32
	args[value.RealmArgsCalleeSlot-value.RealmProtoSlots] = vm.calleeKey
	args[value.RealmArgsIterSlot-value.RealmProtoSlots] = vm.symIterator
	if vm.arrayValuesFn.IsFunction() {
		args[value.RealmArgsValuesSlot-value.RealmProtoSlots] = vm.arrayValuesFn.Ref()
	}
	for i := range value.RealmArgsIndexKeys {
		if i < len(vm.indexKeys) {
			args[value.RealmArgsIndexSlot-value.RealmProtoSlots+i] = vm.indexKeys[i]
		}
	}
	armed := true
	for i, w := range args {
		if w == 0 && i != value.RealmArgsThrowerSlot-value.RealmProtoSlots {
			armed = false
		}
	}
	if !armed {
		args = [len(args)]uint32{}
	} else if vm.throwTypeErrorFn.IsFunction() {
		args[value.RealmArgsThrowerSlot-value.RealmProtoSlots] = vm.throwTypeErrorFn.Ref()
	}
	for i, w := range args {
		vm.mem.WriteU32(mem.Ref(vm.realmProtoMirrorRef), (value.RealmProtoSlots+i)*4, w)
	}
	tas := [value.RealmTASpeciesSlot - value.RealmABProtoSlot]uint32{vm.arrayBufferProto}
	copy(tas[value.RealmTAProtoSlot-value.RealmABProtoSlot:], vm.taProtos[:])
	copy(tas[value.RealmTACtorSlot-value.RealmABProtoSlot:], vm.taCtors[:])
	tas[value.RealmTypedArraySlot-value.RealmABProtoSlot] = vm.typedArrayCtor
	for i, w := range tas {
		vm.mem.WriteU32(mem.Ref(vm.realmProtoMirrorRef), (int(value.RealmABProtoSlot)+i)*4, w)
	}
	iters := [value.RealmIterWords]uint32{value.IterProtoArray: vm.arrayIterProto, value.IterProtoString: vm.stringIterProto,
		value.IterProtoMap: vm.mapIterProto, value.IterProtoSet: vm.setIterProto, value.IterCtor: vm.iteratorCtor}
	for i, w := range iters {
		vm.mem.WriteU32(mem.Ref(vm.realmProtoMirrorRef), (int(value.RealmIterProtoSlot)+i)*4, w)
	}
	vm.mem.WriteU32(mem.Ref(vm.realmProtoMirrorRef), int(value.RealmArrayCtorSlot)*4, vm.arrayIntrinsicCtor)
	for l := range value.ResultLayouts {
		at := int(value.ResultSlot(l)) * 4
		vm.mem.WriteU32(mem.Ref(vm.realmProtoMirrorRef), at, vm.resultShapes[l])
		for i, k := range vm.resultKeys[l] {
			vm.mem.WriteU32(mem.Ref(vm.realmProtoMirrorRef), at+4+4*i, k)
		}
	}
	vm.mem.WriteU32(mem.Ref(vm.realmProtoMirrorRef), int(value.RealmReProtoSlot)*4, vm.regexpProto)
	vm.mem.WriteU32(mem.Ref(vm.realmProtoMirrorRef), int(value.RealmReLitSlot)*4, vm.reLitTable)
	vm.publishRegExpWords()
	var coll [2 * value.CollFields]uint32
	vm.collCopyBlock(coll[:value.CollFields], vm.forOfMethodRefs[value.ForOfMapProtoID], vm.mapIterProto, "set", hostTraitMapSet)
	vm.collCopyBlock(coll[value.CollFields:], vm.forOfMethodRefs[value.ForOfSetProtoID], vm.setIterProto, "add", hostTraitSetAdd)
	for i, w := range coll {
		vm.mem.WriteU32(mem.Ref(vm.realmProtoMirrorRef), (int(value.RealmCollSlot)+i)*4, w)
	}
	for i, name := range [value.PrimStrs]string{value.PrimUndefined: "undefined", value.PrimNull: "null", value.PrimFalse: "false", value.PrimTrue: "true"} {
		ref, err := vm.internPropKey(name)
		if err != nil {
			ref = 0
		}
		vm.mem.WriteU32(mem.Ref(vm.realmProtoMirrorRef), (int(value.RealmPrimStrSlot)+i)*4, ref)
	}
	var arr [value.CollArrFields]uint32
	if vm.forOfMethodRefs[value.ForOfAPIterProbeID] != 0 {
		arr = [...]uint32{value.CollArrProto: vm.forOfMethodRefs[value.ForOfArrayProtoID], value.CollArrIterProto: vm.forOfMethodRefs[value.ForOfArrayIterProtoID],
			value.CollArrIteratorProto: vm.forOfMethodRefs[value.ForOfIteratorProtoID], value.CollArrObjectProto: vm.forOfMethodRefs[value.ForOfObjectProtoID]}
	}
	for i, w := range arr {
		vm.mem.WriteU32(mem.Ref(vm.realmProtoMirrorRef), (int(value.RealmCollArrSlot)+i)*4, w)
	}
}

// collCopyBlock fills w, a collection copy block (value.CollFields), for the prototype proto of an
// armed for-of block, whose adder is its own data property name holding a host function of trait t.
// It leaves w zero otherwise.
func (vm *VM) collCopyBlock(w []uint32, proto, iterProto uint32, name string, t uint8) {
	if proto == 0 || iterProto == 0 {
		return
	}
	key, err := vm.internPropKey(name)
	if err != nil {
		return
	}
	cell, off, flags, found := vm.ownEntry(proto, key)
	if !found || flags&(value.PropAccessor|value.PropPrivate|value.PropDeleted) != 0 || vm.entryRaw(cell, off).IsBox() {
		return
	}
	fn := vm.entryValue(cell, off)
	if vm.hostTrait(fn) != t {
		return
	}
	w[value.CollProto], w[value.CollIterProto] = proto, iterProto
	w[value.CollAdderProbe], w[value.CollAdderKey], w[value.CollAdderFn] = cell+uint32(off), key, fn.Ref()
}

// publishSweepGen refreshes the SweepGenMirrorConst cell with the live mem.SweepGen() (truncated to u32)
// and the tenure base. Called at build and after every mem.Sweep(), so the ext-slot IC's extGen guard
// sees a current value at each native activation entry; Sweep is safepoint-only and self-defers under
// lowered activations.
func (vm *VM) publishSweepGen() {
	if vm.sweepMirrorRef != 0 {
		vm.mem.WriteU32(mem.Ref(vm.sweepMirrorRef), 0, uint32(vm.mem.SweepGen()))
		vm.mem.WriteU32(mem.Ref(vm.sweepMirrorRef), 8, uint32(vm.mem.TenureBase()))
	}
	vm.bumpForOfEpoch() // a Sweep may free a cached for-of receiver and hand its address to a new object
	vm.bumpChainEpoch() // ... and a deep way's prototype or holder
}

// ensureSweepMirror makes the mirror cell if the VM has none: machine code reads the young/tenured
// boundary from it, and a core builtin that stores a reference into an array outside a loaded module
// needs it to know whether the store takes mem.Barrier.
func (vm *VM) ensureSweepMirror() error {
	if vm.sweepMirrorRef != 0 {
		return nil
	}
	smCell, err := vm.mem.Alloc(value.TagInlineCache, mirrorWords*4)
	if err != nil {
		return err
	}
	vm.mem.Pin(smCell)
	vm.sweepMirrorRef = uint32(smCell)
	vm.mem.WriteUint32(mem.HdrSweepMirror, uint32(smCell))
	vm.publishSweepGen()
	vm.publishPlainRoots()
	return nil
}

// The sweep-gen mirror cell (SweepGenMirrorConst) carries the u32 words lowered code reads: the sweep
// generation (word 0), an unused word 1, the young/tenured boundary (word 2), the for-of
// epoch (word 3, bumpForOfEpoch), the chain epoch (word 4, bumpChainEpoch), then the plain roots by
// capacity (value.MirrorPlainRootsOff, publishPlainRoots) and the null-prototype root
// (value.MirrorNullRootOff).
const mirrorWords = value.MirrorNullRootOff/4 + 1

// bumpChainEpoch retires every deep and absent inline cache way (value.ICGuardOff; word 4 of the
// mirror cell): every sweep, and a new entry or a new prototype on an object a way recorded as a chain
// link (value.ObjAppendProto). The first bump, when the mirror cell is made, makes the epoch 1, which
// no cold entry's guard is.
func (vm *VM) bumpChainEpoch() {
	vm.chainEpoch++
	if vm.sweepMirrorRef != 0 {
		vm.mem.WriteU32(mem.Ref(vm.sweepMirrorRef), value.MirrorChainEpochOff, vm.chainEpoch)
	}
}

// noteProtoChange is told that the existing object objRef is getting a new [[Prototype]]: a chain link
// some arm recorded retires the arms, and one a forwarded global read rests on the global box caches.
func (vm *VM) noteProtoChange(objRef uint32) {
	if vm.readU32(objRef, value.ObjFlagsOff)&value.ObjWatched != 0 {
		vm.noteArrayChainObject(objRef)
	}
	if vm.readU32(objRef, value.ObjFlagsOff)&value.ObjAppendProto != 0 {
		vm.bumpChainEpoch()
		if vm.globalWatch[objRef] {
			vm.bumpGlobalGen()
		}
	}
}

// chainLinkAppended is told that objRef, a chain link (value.ObjAppendProto), is about to gain an
// entry: it retires the deep and absent ways, and the global box caches when a forwarded global read rests on
// objRef, whose new entry may shadow the name.
func (vm *VM) chainLinkAppended(objRef uint32) {
	vm.bumpChainEpoch()
	if vm.globalWatch[objRef] {
		vm.bumpGlobalGen()
	}
}

// bumpForOfEpoch retires every lowered for-of entry proof (word 3 of the mirror cell). The entry guard
// caches the receiver it last proved together with this epoch, so the epoch must change on every write
// that could make a proven receiver ineligible or the protocol non-pristine: every sweep, a named
// own-property append to an exotic object (an own @@iterator on an array), any [[Prototype]] change of
// an existing object, replacing an object's internal cell (dense -> dict), and the two protocol
// latches. Invalidation lives on the write side, so it is immune to the order the compiler emitted
// things in.
func (vm *VM) bumpForOfEpoch() {
	vm.forOfEpoch++
	if vm.sweepMirrorRef != 0 {
		vm.mem.WriteU32(mem.Ref(vm.sweepMirrorRef), 12, vm.forOfEpoch)
	}
}

// bumpGlobalGen invalidates every module's global box cache; called on the rare structural ops that can
// change a free global's meaning: a delete or flags-repurpose (accessor conversion, writable flip,
// freeze) on the global object, or a new binding on the global lexical record (which shadows the
// object record).
func (vm *VM) bumpGlobalGen() {
	for _, m := range vm.modules {
		if m.gcacheRef != 0 {
			gen := (vm.mem.ReadU32(mem.Ref(m.gcacheRef), value.GCacheGenOff) + 1) & value.GCacheGenMask
			if gen == 0 { // an Alloc-zeroed entry must never be of the live generation
				gen = 1
			}
			vm.mem.WriteU32(mem.Ref(m.gcacheRef), value.GCacheGenOff, gen)
		}
	}
}

// readGlobalConst is readGlobalResolvedRef of keyRef, the current module's name-const constIdx, read
// from the module's global box cache when its entry is live, as the kernels read it: a data entry's
// box, or a forwarded entry's slot (cacheForwardedGlobal), the forward object reading as the global.
func (vm *VM) readGlobalConst(keyRef, constIdx uint32) (value.Value, error) {
	if m := vm.modules[vm.curMid]; m.gcacheRef != 0 && constIdx < m.numConsts {
		c := mem.Ref(m.gcacheRef)
		gen := vm.mem.ReadU32(c, value.GCacheGenOff)
		off := value.GCacheEntriesOff + int(constIdx)*value.GCacheEntrySize
		if seen := vm.mem.ReadU32(c, off+4); seen&value.GCacheDataMask == gen || seen == gen|value.GCacheForwardBits {
			v := vm.heap.ReadBox(vm.mem.ReadU32(c, off))
			if seen&value.GCacheAccessorBit != 0 && v.IsObject() && v.Ref() == vm.mem.ReadU32(c, value.GCacheForwardOff) {
				return value.NewObject(vm.globalObj), nil
			}
			if !v.IsMissing() {
				return v, nil
			}
		}
	}
	return vm.readGlobalResolvedRef(keyRef)
}

// maybeCacheGlobal recaches the current module's global-box-cache entry for name-const constIdx after
// SvcResolveGlobal resolved keyRef, but only when the fast path would be correct: the name is not bound
// on the global LEXICAL record (which shadows the object record) and resolves to an own entry of the
// global object, a plain-data still-BOXED one or an accessor. genSeen carries the writable bit so the
// lowered write path can require it with one compare, and the accessor bit, which keeps the entry
// off the data probes and sends a read to the getter.
func (vm *VM) maybeCacheGlobal(keyRef, constIdx uint32) {
	m := vm.modules[vm.curMid]
	vm.cacheGlobalEntry(m.gcacheRef, m.numConsts, keyRef, constIdx)
}

// cacheGlobalEntry is maybeCacheGlobal against an explicit cache cell: the loader seeds a unit's
// declared vars through it (seedGlobalCache) before the unit is registered as a module.
func (vm *VM) cacheGlobalEntry(gcacheRef, numConsts, keyRef, constIdx uint32) {
	if gcacheRef == 0 || constIdx >= numConsts {
		return
	}
	if _, bound := vm.getProp(vm.globalLexicalObj, keyRef); bound {
		return
	}
	if e, target := vm.globalInterceptor(); e != nil {
		vm.cacheForwardedGlobal(gcacheRef, constIdx, e, target, keyRef)
		return
	}
	eCell, eOff, flags, found := vm.ownEntry(vm.globalObj, keyRef)
	if !found || flags&value.PropDeleted != 0 {
		return
	}
	raw := vm.entryRaw(eCell, eOff)
	genSeen := vm.mem.ReadU32(mem.Ref(gcacheRef), value.GCacheGenOff)
	switch {
	case flags&value.PropAccessor != 0:
		genSeen |= value.GCacheAccessorBit
	case !raw.IsBox():
		return
	case flags&value.PropWritable != 0:
		genSeen |= value.GCacheWritableBit
	}
	off := value.GCacheEntriesOff + int(constIdx)*value.GCacheEntrySize
	vm.mem.WriteU32(mem.Ref(gcacheRef), off, raw.Ref())
	vm.mem.WriteU32(mem.Ref(gcacheRef), off+4, genSeen)
}

// seedGlobalCache fills a fresh global box cache with the entry of every name-const that names one of
// the unit's declared vars, so lowered code hits from the first access (writes do not recache). An
// entry is written only under maybeCacheGlobal's conditions. A unit whose globals resolve against
// another scope object has nothing to seed.
func (vm *VM) seedGlobalCache(gcacheRef uint32, numConsts uint32, art *bytecode.Artifact, scopeObj uint32) error {
	if len(art.GlobalVars) == 0 || scopeObj != vm.globalObj || vm.globalObj == 0 {
		return nil
	}
	declared := make(map[uint32]bool, len(art.GlobalVars)) // string-pool index -> declared var
	for i, s := range art.Strings {
		if slices.Contains(art.GlobalVars, s) {
			declared[uint32(i)] = true
		}
	}
	for i, k := range art.Constants {
		if !k.IsStringConst() || !declared[k.StringConstIndex()] {
			continue
		}
		keyRef, err := vm.internPropKey(art.Strings[k.StringConstIndex()])
		if err != nil {
			return err
		}
		vm.cacheGlobalEntry(gcacheRef, numConsts, keyRef, uint32(i))
	}
	return nil
}

// maybeCacheGlobalLex is maybeCacheGlobal for the global LEXICAL record (SvcGetGlobalLex's recache). A
// name-const is statically one flavor per program, so the flavors share the cell without collision.
// No shadow check (the lexical record is the front of the GetBindingValue order), lexicals are always
// data, and a TDZ (Missing-valued) box is cacheable: the probe's kind check routes it to the service.
func (vm *VM) maybeCacheGlobalLex(keyRef, constIdx uint32) {
	m := vm.modules[vm.curMid]
	if m.gcacheRef == 0 || constIdx >= m.numConsts {
		return
	}
	eCell, eOff, flags, found := vm.ownEntry(vm.globalLexicalObj, keyRef)
	if !found || flags&(value.PropAccessor|value.PropDeleted) != 0 {
		return
	}
	raw := vm.entryRaw(eCell, eOff)
	if !raw.IsBox() {
		return
	}
	genSeen := vm.mem.ReadU32(mem.Ref(m.gcacheRef), value.GCacheGenOff)
	if flags&value.PropWritable != 0 { // a const never gets the bit: its assignments stay on the service
		genSeen |= value.GCacheWritableBit
	}
	off := value.GCacheEntriesOff + int(constIdx)*value.GCacheEntrySize
	vm.mem.WriteU32(mem.Ref(m.gcacheRef), off, raw.Ref())
	vm.mem.WriteU32(mem.Ref(m.gcacheRef), off+4, genSeen)
}

// extGenMirror is the sweep-generation word the lowered ext-IC probe compares against, read from the
// same place the lowered code reads it so a Go-side fill and an inline recache agree.
func (vm *VM) extGenMirror() uint32 {
	if vm.sweepMirrorRef == 0 {
		return 0
	}
	return vm.mem.ReadU32(mem.Ref(vm.sweepMirrorRef), 0)
}

// icFill makes key's way the first of the inline cache entry at body offset disp of cell ref, with
// handler h and data d: the way holding key moves to the front, else every way moves down one and the
// last drops out, as the kernels' ICFILL does. A way's handler and data are written before its shape.
func (vm *VM) icFill(ref uint32, disp int, key, h, d uint32) {
	way := func(w int) int { return disp + value.ICWayShapeOff + w*value.ICWaySize }
	k := value.ICWays - 1
	for w := range value.ICWays - 1 {
		if vm.readU32(ref, way(w)) == key {
			k = w
			break
		}
	}
	for w := k; w > 0; w-- {
		from, to := way(w-1), way(w)
		vm.writeU32(ref, to+4, vm.readU32(ref, from+4))
		vm.writeU32(ref, to+8, vm.readU32(ref, from+8))
		vm.writeU32(ref, to, vm.readU32(ref, from))
	}
	vm.writeU32(ref, way(0)+4, h)
	vm.writeU32(ref, way(0)+8, d)
	vm.writeU32(ref, way(0), key)
}

// icWay is the handler of the way of the inline cache entry at body offset disp of cell ref whose
// shape word is key; ok false when no way's is.
func (vm *VM) icWay(ref uint32, disp int, key uint32) (h uint32, ok bool) {
	for w := range value.ICWays {
		if o := disp + value.ICWayShapeOff + w*value.ICWaySize; vm.readU32(ref, o) == key {
			return vm.readU32(ref, o+4), true
		}
	}
	return 0, false
}

// toNumber applies JS ToNumber: a boxed primitive is first unwrapped (ToPrimitive), a heap string's
// bytes are read via mem, and every primitive defers to value.ToNumber.
func (vm *VM) toNumber(v value.Value) float64 {
	if v.Kind == value.KindNumber {
		return math.Float64frombits(v.Payload)
	}
	v = vm.toPrimitive(v)
	if v.IsString() {
		return value.ParseNumber(vm.strContentBE(v.Ref()))
	}
	return value.ToNumber(v)
}

// toString applies JS ToString: a boxed primitive is first unwrapped (ToPrimitive), a heap string
// reads its bytes, and every primitive uses its value.String() rendering.
func (vm *VM) toString(v value.Value) string {
	v = vm.toPrimitive(v)
	if v.IsString() {
		s, _ := vm.StringContent(v)
		return s
	}
	if v.IsSymbol() {
		return vm.symbolString(v) // spec ToString(symbol) throws; we render it (Symbol.prototype.toString)
	}
	if v.IsBigInt() {
		return vm.bigIntString(v) // decimal, no trailing "n"
	}
	return v.String()
}

// symbolString renders a symbol as "Symbol(desc)" (the Symbol.prototype.toString form).
func (vm *VM) symbolString(sym value.Value) string {
	desc := ""
	if d := vm.readU32(sym.Ref(), value.SymDescOff); d != 0 {
		desc = vm.strContentBE(d) // a description can be a cons (Symbol("x" + big))
	}
	return "Symbol(" + desc + ")"
}

// toBoolean applies JS ToBoolean, reading a heap string's length via mem and delegating every
// primitive to value.ToBoolean.
func (vm *VM) toBoolean(v value.Value) bool {
	if v.IsString() {
		return vm.strLen(v.Ref()) > 0 // length only — no need to flatten a cons
	}
	if v.IsSymbol() {
		return true
	}
	if v.IsBigInt() {
		return vm.readU32(v.Ref(), value.BigSignOff) != value.BigZero // 0n is false
	}
	if v.IsObjectLike() {
		return !vm.undetectable(v)
	}
	return value.ToBoolean(v)
}

// undetectable reports whether v is an object with the [[IsHTMLDDA]] slot (docs/81).
func (vm *VM) undetectable(v value.Value) bool {
	return v.IsObjectLike() && vm.mem.Cell(mem.Ref(v.Ref())).Aux&value.ObjUndetectableAux != 0
}

// kindBit is the bit v tests as in a kind-set mask (OpNullishTest): its kind's, or
// value.KindBitUndetectable for an undetectable object.
func (vm *VM) kindBit(v value.Value) uint {
	if vm.undetectable(v) {
		return value.KindBitUndetectable
	}
	return uint(v.Kind)
}

// toInt32 / toUint32 apply JS ToInt32 / ToUint32: ToNumber the value, then reduce to 32 bits.
func (vm *VM) toInt32(v value.Value) int32   { return value.ToInt32(vm.toNumber(v)) }
func (vm *VM) toUint32(v value.Value) uint32 { return value.ToUint32(vm.toNumber(v)) }

// toUint32Err is the fallible ToUint32: the ToNumber inside it runs an object's valueOf (whose throw
// must propagate) and rejects Symbol/BigInt with a TypeError. Spec steps spelled "? ToUint32(x)" need
// this form; toUint32 is the operator-path shortcut for primitive operands.
func (vm *VM) toUint32Err(v value.Value) (uint32, error) {
	n, err := vm.toNumberErr(v)
	if err != nil {
		return 0, err
	}
	return value.ToUint32(n), nil
}

// strictEquals implements JS `===`: numbers by f64 value (NaN!=NaN, +0===-0), strings by content, and
// every other pair by identical (kind, payload) bits.
func (vm *VM) strictEquals(a, b value.Value) bool {
	switch {
	case a.IsNumber() && b.IsNumber():
		return a.Number() == b.Number()
	case a.IsString() && b.IsString():
		return vm.sameStringContent(a.Ref(), b.Ref())
	case a.IsBigInt() && b.IsBigInt(): // distinct cells with the same value are === (compare by value)
		return vm.bigIntOf(a).Cmp(vm.bigIntOf(b)) == 0
	default:
		return a == b
	}
}

// StrictEquals is a === b.
func (vm *VM) StrictEquals(a, b value.Value) bool { return vm.strictEquals(a, b) }

// AbstractEquals is IsLooselyEqual(a, b), the == operator.
func (vm *VM) AbstractEquals(a, b value.Value) (bool, error) { return vm.abstractEquals(a, b) }

// abstractEquals implements JS `==`: same kind defers to ===; null and undefined equal only each
// other; a boolean operand is ToNumber-coerced and re-compared; a number/string mix compares as numbers.
func (vm *VM) abstractEquals(a, b value.Value) (bool, error) {
	if a.Kind == b.Kind {
		return vm.strictEquals(a, b), nil
	}
	aNullish := a == value.Null || a == value.Undefined
	bNullish := b == value.Null || b == value.Undefined
	if aNullish || bNullish {
		return aNullish && bNullish || aNullish && vm.undetectable(b) || bNullish && vm.undetectable(a), nil
	}
	// BigInt == Number/String/Boolean compares by mathematical value. A BigInt vs an OBJECT operand must
	// not take this path: spec Abstract Equality ToPrimitive's the object (steps 9-10) before the
	// BigInt/Number compare (step 11).
	if (a.IsBigInt() && !b.IsObjectLike()) || (b.IsBigInt() && !a.IsObjectLike()) {
		return vm.bigIntEquals(a, b)
	}
	if a.IsBool() {
		return vm.abstractEquals(value.Number(value.ToNumber(a)), b)
	}
	if b.IsBool() {
		return vm.abstractEquals(a, value.Number(value.ToNumber(b)))
	}
	// Object vs primitive: ToPrimitive the object and recompare. Two objects of the same kind already
	// returned ref-equality above; a different-kind object pair is never equal and falls to the NaN compare.
	if a.IsObjectLike() && !b.IsObjectLike() {
		p, err := vm.toPrimitiveInline(a, hintDefault)
		if err != nil {
			return false, err
		}
		return vm.abstractEquals(p, b)
	}
	if b.IsObjectLike() && !a.IsObjectLike() {
		p, err := vm.toPrimitiveInline(b, hintDefault)
		if err != nil {
			return false, err
		}
		return vm.abstractEquals(a, p)
	}
	// Remaining mixed pairs are number/string: compare as numbers.
	return vm.toNumber(a) == vm.toNumber(b), nil
}

// relational implements the abstract relational comparison for `< <= > >=`: two strings compare
// lexicographically (by stored UTF-8 bytes), otherwise both sides ToNumber and compare numerically.
func (vm *VM) relational(op bytecode.Op, a, b value.Value) (bool, error) {
	if a.IsNumber() && b.IsNumber() { // fast path: numeric comparison (Go float compare is NaN-false, as JS)
		x, y := a.Number(), b.Number()
		switch op {
		case bytecode.OpLt:
			return x < y, nil
		case bytecode.OpLte:
			return x <= y, nil
		case bytecode.OpGt:
			return x > y, nil
		default: // OpGte
			return x >= y, nil
		}
	}
	var err error
	if a, err = vm.toPrimitiveErr(a, hintNumber); err != nil { // ToPrimitive(number): user valueOf/toString
		return false, err
	}
	if b, err = vm.toPrimitiveAfter(a, b, hintNumber); err != nil {
		return false, err
	}
	if a.IsSymbol() || b.IsSymbol() { // a symbol operand is not a string, so it reaches ToNumber and throws
		return false, vm.throwType("Cannot convert a Symbol value to a number")
	}
	if a.IsBigInt() || b.IsBigInt() { // BigInt vs BigInt/Number/String compares by value
		cmp, ok, err := vm.bigIntCmp(a, b)
		if !ok {
			return false, err // an incomparable operand (NaN) makes every relation false
		}
		return relCmp(op, cmp, 0), nil
	}
	if a.IsString() && b.IsString() {
		cmp, err := arenastr.Compare(vm.mem, a.Ref(), b.Ref())
		if err != nil {
			return false, err
		}
		return relCmp(op, cmp, 0), nil
	}
	x, y := vm.toNumber(a), vm.toNumber(b)
	switch op {
	case bytecode.OpLt:
		return x < y, nil
	case bytecode.OpLte:
		return x <= y, nil
	case bytecode.OpGt:
		return x > y, nil
	default: // OpGte
		return x >= y, nil
	}
}

// relCmp maps a sign(comparison) to the relational operator's boolean (shared by the BigInt path).
func relCmp(op bytecode.Op, cmp, _ int) bool {
	switch op {
	case bytecode.OpLt:
		return cmp < 0
	case bytecode.OpLte:
		return cmp <= 0
	case bytecode.OpGt:
		return cmp > 0
	default: // OpGte
		return cmp >= 0
	}
}

// typeOf returns the JS `typeof` string for v as an interned heap string. The result names are
// allocated once and pinned.
func (vm *VM) typeOf(v value.Value) (value.Value, error) {
	idx, name := vm.typeClass(v)
	if c := vm.typeofVals[idx]; c.IsString() { // the interned result refs are pinned, so a cached hit skips the intern probe
		return c, nil
	}
	tv, err := vm.internType(name)
	if err == nil {
		vm.typeofVals[idx] = tv
	}
	return tv, err
}

// typeClass is v's `typeof` name and its index in typeofVals.
func (vm *VM) typeClass(v value.Value) (idx int, name string) {
	switch {
	case v.IsNumber():
		idx, name = 0, value.TypeNameNumber
	case v.IsString():
		idx, name = 1, value.TypeNameString
	case v.IsBool():
		idx, name = 2, value.TypeNameBoolean
	case v == value.Undefined || vm.undetectable(v):
		idx, name = 3, value.TypeNameUndefined
	case v.IsSymbol():
		idx, name = 4, value.TypeNameSymbol
	case v.IsBigInt():
		idx, name = 5, value.TypeNameBigInt
	case v.IsFunction():
		idx, name = 6, value.TypeNameFunction
	default: // null and objects
		idx, name = 7, value.TypeNameObject
	}
	return idx, name
}

// internType returns the interned, pinned heap string value for a typeof result name; it shares the
// property-name intern table.
func (vm *VM) internType(name string) (value.Value, error) {
	ref, err := vm.internPropKey(name)
	if err != nil {
		return value.Undefined, err
	}
	return value.NewString(ref), nil
}

// resolveGlobalSentinel completes a native/emulator result that may be the not-found-global sentinel. A
// KindMissing value (payload: the unbound name's heap-string ref) means the lowered direct-block scan
// did not find the name; the authoritative resolution runs here (the global object's full property
// chain, then a ReferenceError if still unbound) so the tiers match the register VM's eager throw. A
// normal value or a prior error passes through unchanged.
func (vm *VM) resolveGlobalSentinel(v value.Value, err error) (value.Value, error) {
	if err != nil || !v.IsMissing() {
		return v, err
	}
	name := vm.strContentBE(v.Ref())
	keyRef, kerr := vm.internPropKey(name)
	if kerr != nil {
		return value.Undefined, kerr
	}
	if val, bound := vm.getProp(vm.globalBacking(), keyRef); bound {
		return val, nil // a global in the extension chain the direct-block scan skipped
	}
	thrown, terr := vm.referenceError(name)
	if terr != nil {
		return value.Undefined, terr
	}
	return value.Undefined, &ThrownError{Value: thrown}
}

// referenceError builds the value thrown when an unbound global is read.
func (vm *VM) referenceError(name string) (value.Value, error) {
	return vm.newError("ReferenceError", name+" is not defined")
}

// collectAtExit is the lowered tiers' GC trigger. vm.dispatch's loop is the bytecode tier's safe point;
// without this a lowered function that allocates without returning to it could never collect.
//
// Where it may be called from, and why only the two SERVICE entry points:
//
//   - Position. Every caller has just registered its parked activation with pushExit, so this runs
//     inside the [pushExit, Perform* entry] window: the window is authoritative there (promoted
//     registers are spilled before the exit ret, everything else is memory-homed) and the exit map
//     describes exactly the live payload lanes. It must NOT move after the Perform* body: the result
//     lives only in a Go local until the driver writes Dst, and would be swept.
//
//   - Service exits ONLY. hoist.go's memSweepGen class hoists the ext-slot IC's staleness guard out
//     of loops, and its soundness argument is that a sweep "runs ONLY in an excluded block (every
//     service exit; the inline bump-allocator's overflow arm branches to SvcAlloc)". A GC point at a
//     CALL exit (PerformCall/Construct/CallSpread/MapReduce) would make the hoisted guard go stale
//     inside a clean iteration, and the clone would trust a freed-and-reused ext cell.
//
// This is sufficient for the starvation it fixes: a lowered loop cannot exhaust the arena without its
// inline bump allocator overflowing into SvcAlloc, which is a service exit. collect() self-defers when
// anything parked is unmapped.
func (vm *VM) collectAtExit() {
	switch {
	case !vm.mem.HeapPressure():
	case vm.hostCallDepth == vm.hostLifted:
		vm.collect()
	default:
		vm.mem.DeferPacing()
	}
}

// inValue is the value-to-value core of the `in` operator (OpIn), shared by the register VM and the
// SvcIn exit: HasProperty(ToPropertyKey(key)) on obj, proxy-aware, with a non-object base a TypeError.
// A symbol key keeps its identity.
func (vm *VM) inValue(key, obj value.Value) (bool, error) {
	if obj.IsObjectLike() && vm.isPrivateSymbol(key) {
		return vm.privateSymHas(obj, key), nil
	}
	if !obj.IsObjectLike() {
		return false, vm.throwType("Cannot use 'in' operator to search for '" + vm.NoSideEffectsToString(key) + "' in " + vm.NoSideEffectsToString(obj))
	}
	if keyRef, name, ok := vm.internedHasKey(key); ok {
		return vm.hasPropertyRef(obj.Ref(), keyRef, name)
	}
	keyRef, name, kerr := vm.propKeyArg(key)
	if kerr != nil {
		return false, kerr
	}
	return vm.hasPropertyRef(obj.Ref(), keyRef, name)
}

// internedHasKey is propKeyArg for hasPropertyRef without copying the key's text, for a string key
// whose text an interned key has (the key itself, or the one the intern table finds for its text)
// that is not a canonical numeric one: the name is "length" for that key, else "", which no index or
// length case of [[HasProperty]] matches, as the text would not.
func (vm *VM) internedHasKey(k value.Value) (uint32, string, bool) {
	if vm.lengthKey == 0 {
		return 0, "", false
	}
	ref, ok := vm.stringKeyRef(k)
	if !ok || vm.mem.Cell(mem.Ref(ref)).Aux&value.StrCanonNumeric != 0 {
		return 0, "", false
	}
	if ref == vm.lengthKey {
		return ref, "length", true
	}
	return ref, "", true
}

// stringKeyRef is propKeyArg's key for the string k without copying its text: k itself when it is
// interned, else the interned key with its text. It is false when k is no string or no key has its
// text.
func (vm *VM) stringKeyRef(k value.Value) (uint32, bool) {
	if !k.IsString() {
		return 0, false
	}
	ref := k.Ref()
	if c := vm.mem.Cell(mem.Ref(ref)); c.Tag == value.TagString && c.Aux&value.StrInterned != 0 {
		return ref, true
	}
	return vm.lookupKeyText(ref)
}

// lookupKeyText is the interned key whose text is the string ref's, looked up in place: the text is
// not copied, and nothing is interned when no key has it.
func (vm *VM) lookupKeyText(ref uint32) (uint32, bool) {
	flat, err := vm.flattenStr(ref)
	if err != nil {
		return 0, false
	}
	key, ok, err := vm.heap.LookupPropKey(vm.mem.ViewString(mem.Ref(flat)))
	return key, ok && err == nil
}

// jsAdd applies JS `+`: ToPrimitive both operands, then string concatenation if either is a string,
// else numeric add. Shared by the OpAdd dispatch and the SvcAdd value-service.
func (vm *VM) jsAdd(l, r value.Value) (value.Value, error) {
	if l.IsNumber() && r.IsNumber() { // fast path: numeric addition, no ToPrimitive
		return value.Number(l.Number() + r.Number()), nil
	}
	lhs, err := vm.toPrimitiveInline(l, hintDefault)
	if err != nil {
		return value.Undefined, err
	}
	rhs, err := vm.toPrimitiveAfter(lhs, r, hintDefault)
	if err != nil {
		return value.Undefined, err
	}
	if lhs.IsString() || rhs.IsString() {
		// Resolve each side to a string cell ref (a string keeps its own cell, flat or cons, so a chain a+b+c
		// stays lazy; any other primitive is ToString'd to a flat cell). A Symbol operand is a TypeError;
		// lhs/rhs are already primitive, so no user code runs.
		lref, err := vm.toStringRef(lhs)
		if err != nil {
			return value.Undefined, err
		}
		rref, err := vm.toStringRef(rhs)
		if err != nil {
			return value.Undefined, err
		}
		ref, err := vm.concatStrRefs(lref, rref)
		if err != nil {
			return value.Undefined, err
		}
		return value.NewString(ref), nil
	}
	if lhs.IsBigInt() || rhs.IsBigInt() { // both BigInt: add; BigInt + Number: TypeError
		return vm.bigIntArith(bytecode.OpAdd, lhs, rhs)
	}
	ln, err := vm.toNumberErr(lhs) // toNumberErr so `Symbol() + 1` is a TypeError, not NaN
	if err != nil {
		return value.Undefined, err
	}
	rn, err := vm.toNumberErr(rhs)
	if err != nil {
		return value.Undefined, err
	}
	return value.Number(ln + rn), nil
}

// ConcatStrings is the string a + b for two strings a and b, as the + operator makes it.
func (vm *VM) ConcatStrings(a, b value.Value) (value.Value, error) {
	ref, err := vm.concatStrRefs(a.Ref(), b.Ref())
	if err != nil {
		return value.Undefined, err
	}
	return value.NewString(ref), nil
}

// concatStrRefs joins two string refs (each flat or cons) into one result ref. Small results stay flat
// (a cons node + later flatten would cost more than one copy); large results become an O(1) cons, so
// repeated concatenation is O(n) overall instead of O(n^2). Shared by jsAdd and SvcConcatStr.
func (vm *VM) concatStrRefs(lref, rref uint32) (uint32, error) {
	if vm.strLen(lref)+vm.strLen(rref) >= consThreshold {
		// A cons defers the join, so a surrogate pair split across it stays non-canonical (see the flat path
		// below and wtf8.JoinPair) and that result is not === to its own literal. Upgrade path: cache "starts
		// with a lone low / ends with a lone high" as two bits on the cons cell, derivable in O(1) from the
		// children, and splice here as the flat path does; walking to the edge leaves would be O(depth), which
		// an adversarial rope makes quadratic. Reachable only for a >=32-byte result whose join lands exactly
		// on a pair.
		return vm.makeCons(lref, rref)
	}
	// Small result: a fresh flat cell filled by two direct byte copies, with no Go-string temp. Flatten any
	// cons operand FIRST (that may alloc); after the destination is allocated no alloc happens, so the Body
	// slices stay valid.
	lflat, err := vm.flattenStr(lref)
	if err != nil {
		return 0, err
	}
	rflat, err := vm.flattenStr(rref)
	if err != nil {
		return 0, err
	}
	ll, rl := vm.strLen(lflat), vm.strLen(rflat)
	// A lone high surrogate meeting a lone low one spells a pair that WTF-8 canonically writes in four
	// bytes, not 3+3. Both operands are canonical, so the join is the only place that can happen, and it
	// must be repaired here because string identity downstream is byte identity: otherwise '\uD834' +
	// '\uDF06' is not === to '\u{1D306}' and hashes to a different property key. Computed BEFORE the
	// allocation below, which invalidates every Body slice.
	fix, join := wtf8.JoinPair(
		vm.mem.Body(lflat)[mem.StringHeaderSize:mem.StringHeaderSize+int(ll)],
		vm.mem.Body(rflat)[mem.StringHeaderSize:mem.StringHeaderSize+int(rl)])
	total := ll + rl
	if join {
		total -= 2 // six bytes of split pair become four
	}
	// Both operands are small and flat, so their ASCII states are cheap to settle, and the result's
	// is known at birth: ASCII exactly when both are.
	ascii := vm.stringAsciiState(lflat) == value.StrAsciiYes && vm.stringAsciiState(rflat) == value.StrAsciiYes
	// Tight capacity (cap == len): a small concat result is an immutable one-shot; a builder grows past
	// ConsThreshold into a cons node, never a flat in-place append.
	dst, err := vm.mem.AllocStringN(tagString, total, total)
	if err != nil {
		return 0, err
	}
	dstRef := uint32(dst)
	vm.heap.SetStrASCII(dstRef, ascii)
	out := vm.mem.Body(dstRef)[mem.StringHeaderSize:]
	lb := vm.mem.Body(lflat)[mem.StringHeaderSize : mem.StringHeaderSize+int(ll)]
	rb := vm.mem.Body(rflat)[mem.StringHeaderSize : mem.StringHeaderSize+int(rl)]
	if join {
		copy(out, lb[:ll-3])
		copy(out[ll-3:], fix[:])
		copy(out[ll+1:], rb[3:])
		return dstRef, nil
	}
	copy(out, lb)
	copy(out[ll:], rb)
	return dstRef, nil
}

// getReg reads register i of the frame at frame as a value.Value.
// regArgs is the n call arguments in registers from.. on vm.boundArgs, a reused stack: the slice
// stays valid while the call it is for runs (a nested call grows the stack past it), and the caller
// ends it with vm.boundArgs = vm.boundArgs[:top] once the call returns.
func (vm *VM) regArgs(frame mem.Ref, from uint16, n int) (args []value.Value, top int) {
	top = len(vm.boundArgs)
	for i := range n {
		vm.boundArgs = append(vm.boundArgs, vm.getReg(frame, from+uint16(i)))
	}
	return vm.boundArgs[top:len(vm.boundArgs):len(vm.boundArgs)], top
}

func (vm *VM) getReg(frame mem.Ref, i uint16) value.Value {
	return value.FromPair(vm.mem.ReadSlot(frame + regBase + mem.Ref(i)*mem.SlotSize))
}

// setReg writes v into register i of the frame at frame.
func (vm *VM) setReg(frame mem.Ref, i uint16, v value.Value) {
	vm.mem.WriteSlot(frame+regBase+mem.Ref(i)*mem.SlotSize, v.Pair())
}

// constBodyRef is the mem offset of resolved constant 0, the const cell's body (native reads it through
// RDX). constSlot is the offset of constant idx within that pool.
func (vm *VM) constBodyRef() mem.Ref        { return mem.Ref(vm.constsRef) + mem.Ref(mem.CellHeaderSize) }
func (vm *VM) constSlot(idx uint32) mem.Ref { return vm.constBodyRef() + mem.Ref(idx)*mem.SlotSize }

// mainConstBodyRef is module 0's resolved const pool body. The drivers must not use it as "the" pool:
// each activation indexes ITS OWN unit's pool (driveNative's useFnModule + constBodyRef, and the fn
// table's FnTabConstsOff for direct calls). It survives for the builtins' module-0 const patching only.
func (vm *VM) mainConstBodyRef() mem.Ref {
	return mem.Ref(vm.modules[0].constsRef) + mem.Ref(mem.CellHeaderSize)
}

// mainFuncs is module 0's function protos.
func (vm *VM) mainFuncs() []bytecode.FuncProto { return vm.modules[0].art.Funcs }

// readConst reads resolved constant idx from the in-mem const pool.
func (vm *VM) readConst(idx uint16) value.Value {
	return value.FromPair(vm.mem.ReadSlot(vm.constSlot(uint32(idx))))
}

// readWideConst is the running module's WideConstants[low | high<<16].
func (vm *VM) readWideConst(low, high uint16) value.Value {
	return value.FromPair(vm.mem.ReadSlot(vm.constSlot(uint32(vm.art.WideConstBase()) + (uint32(low) | uint32(high)<<16))))
}

// concatTemplate builds an untagged template literal (OpConcatTemplate): the N+1 constant string
// segments of Concats[siteIdx] interleaved with the N already-ToString'd substitution strings in
// R[base..base+N), as a strictly left-leaning concatStrRefs chain.
func (vm *VM) concatTemplate(frame mem.Ref, siteIdx, base uint16) (value.Value, error) {
	segs := vm.art.Concats[siteIdx].SegConsts
	acc := vm.readConst(segs[0]).Ref()
	for i := 1; i < len(segs); i++ {
		subRef := vm.getReg(frame, base+uint16(i-1)).Ref()
		r, err := vm.concatStrRefs(acc, subRef)
		if err != nil {
			return value.Undefined, err
		}
		if acc, err = vm.concatStrRefs(r, vm.readConst(segs[i]).Ref()); err != nil {
			return value.Undefined, err
		}
	}
	return value.NewString(acc), nil
}

// entryThisValue is the top-level program's `this` binding: the global object for a sloppy Script, or
// undefined for a Module (or before the global object is installed). The entry's `this` is immutable,
// so the lowered SvcLoadThisEntry recomputes exactly what Run() writes to the entry frame.
func (vm *VM) entryThisValue() value.Value {
	if vm.globalObj != 0 && (len(vm.modules) == 0 || vm.modules[0].art.ModuleRecord == nil) {
		return value.NewObject(vm.globalObj)
	}
	return value.Undefined
}

// Run executes the loaded program's entry function (<main>, Funcs[0]) with no arguments and returns its
// result. On any error it returns value.Undefined.
func (vm *VM) Run() (value.Value, error) {
	if vm.art == nil || len(vm.art.Funcs) == 0 {
		return value.Undefined, ErrNoProgram
	}
	// Link the top-level module before evaluating it (spec Link precedes Evaluate). The static
	// ResolveExport check rejects an ambiguous/unresolvable re-export or an unresolved named import
	// anywhere in the graph with a SyntaxError. For a module main this is the only point it runs (dynamic
	// import() roots run it in resolveModule).
	if len(vm.modules) > 0 && vm.modules[0].art.ModuleRecord != nil {
		if lerr := vm.linkCheck(vm.modules[0].path, vm.modules[0].art); lerr != nil {
			return value.Undefined, lerr
		}
	}
	vm.lastRanNative = false
	if len(vm.modules) > 0 {
		vm.perfBasicUnit(0)
	}

	// A top-level-await module's <main> is an async function: drive it as a parked heap frame whose body
	// can suspend at an await, blocking (draining the microtask loop) until evaluation settles. This MUST
	// come before the dispatch: its entry is a parked heap frame at OpGenStart, which runAsyncMain's
	// runEntry drives with the generator state in place.
	//
	// A request-bearing module main (suspendableModuleMain) parks at OpGenStart too (its dep-await loop
	// may suspend on a dependency still parked past ITS top-level await), so it takes the same drive.
	if vm.art.Funcs[0].IsAsync || suspendableModuleMain(vm.art) {
		return vm.runAsyncMain()
	}

	// The bytecode tier runs a FLAT dispatch loop over an in-mem call stack (vm.dispatch); every suspended
	// caller's resume point lives in a call record inside its callee's frame, so recursion keeps its state
	// in mem, nothing rides the Go stack.
	curFunc := 0
	fn := &vm.art.Funcs[curFunc]
	slots := frameSlots(fn) // register window + metadata slots
	cf, native := vm.callCf(curFunc)
	if native {
		slots = max(slots, cf.FrameSlots())
	}
	frame, err := vm.pushFrame(slots)
	if err != nil {
		return value.Undefined, err // the stack-limit RangeError (no handler exists yet at <main>'s entry)
	}
	defer vm.mem.PopFrame(frame) // unwinds the whole stack on return or error
	// Script-level `this` is the global object (a sloppy-mode script), so `this.x = ...` writes a global and
	// `this === globalThis`. A MODULE's top-level `this` is undefined; the runModuleMain/async paths set
	// this already, but a module run as the top-level program (LoadProgram+Run) reaches here.
	thisVal := vm.entryThisValue()
	vm.writeThis(frame, fn.NumRegs, thisVal)
	if len(vm.modules) > 0 && vm.modules[0].art.ModuleRecord != nil {
		if e := vm.installModuleFrameEnv(frame, fn, fn.NumRegs, 0); e != nil { // a module main publishes its bindings to module.envRef
			return value.Undefined, e
		}
	} else {
		if e := vm.installFrameEnv(frame, fn, fn.NumRegs, value.Undefined); e != nil { // env-participating only
			return value.Undefined, e
		}
		if e := vm.installGlobalEnv(frame, fn, fn.NumRegs); e != nil { // a top-level direct eval borrows the global env record
			return value.Undefined, e
		}
	}
	vm.setHandlerSP(0) // no try handlers active at entry
	if native {
		vm.writeNativeSentinelRecord(frame, fn.NumRegs)
		vm.lastRanNative = true
		return vm.drainAfterMain(vm.driveNative(frame, frame, curFunc, 0))
	}
	return vm.drainAfterMain(vm.dispatch(frame, curFunc, int(fn.Entry), 0))
}

// drainAfterMain drains the microtask queue (promise reactions, async-frame resumptions) the main
// frame enqueued, then any they enqueue in turn, until empty: the single-goroutine event loop. A drain
// fault is an engine error; JS throws inside reactions become promise rejections. EVERY tier's Run
// tail must pass through here.
//
// An empty job queue is not the end of the agent's work. An outstanding Atomics.waitAsync is pending
// work no queue holds: its promise settles when another agent notifies that address, or when its
// timeout expires, neither of which enqueues anything here. So the loop alternates draining with
// settling (and, when nothing is settleable yet, BLOCKING on the waiter table) and stops only once the
// queue is empty AND no wait is outstanding. The main's result and the error it threw are only held
// by Go while the jobs run, so they are roots until the drain ends.
func (vm *VM) drainAfterMain(res value.Value, err error) (value.Value, error) {
	vm.clearKeptObjects() // the main script's job is done
	if !vm.JobsPending() {
		return res, err // nothing queued or outstanding: each helper below would return at once
	}
	held := res
	if err != nil {
		var thrown *ThrownError // escapes into errors.As: made only for an error
		if errors.As(err, &thrown) {
			held = thrown.Value
		}
	}
	defer vm.releaseRoots(vm.holdRoots(res, held))
	for {
		if derr := vm.drainMicrotasks(); derr != nil {
			if err == nil {
				err = derr
			}
			break
		}
		// The FinalizationRegistry cleanup job a collection queued (finRegWeakPass). Its callbacks may queue
		// promise jobs, so drain again after it.
		if vm.finRegPending {
			if cerr := vm.runFinRegCleanups(); cerr != nil {
				if err == nil {
					err = cerr
				}
				break
			}
			continue
		}
		if vm.taskRunner != nil {
			break // the runner's tasks settle the waits and run the gc extension's async collections
		}
		// The gc extension's async collections, the tasks V8 posts, run once the queue is empty.
		if len(vm.gcAsync) > 0 {
			if gerr := vm.runAsyncGC(vm.gcAsync[0].cell); gerr != nil {
				if err == nil {
					err = gerr
				}
				break
			}
			continue
		}
		n, serr := vm.settleReadyWaits()
		if serr != nil {
			if err == nil {
				err = serr
			}
			break
		}
		if n > 0 {
			continue // settling enqueued reactions: drain them before deciding we are done
		}
		more, werr := vm.awaitAsyncWaits()
		if werr != nil {
			if err == nil {
				err = werr
			}
			break
		}
		if !more {
			break
		}
	}
	return res, err
}

// dispatch runs the bytecode tier's flat loop from `frame` (function curFunc, starting at byte offset
// pc) until that frame returns, yielding its result. handlerBase is the try-handler floor: a throw this
// invocation does not catch at or above it is returned as a *ThrownError instead of unwinding past it,
// the host-to-JS re-entrancy boundary (see Call). Run drives the top-level frame (handlerBase 0); Call
// drives a nested frame.
func (vm *VM) dispatch(frame mem.Ref, funcRef, pc int, handlerBase uint32) (value.Value, error) {
	return vm.dispatchSteps(frame, funcRef, pc, handlerBase, nil)
}

// dispatchSteps is dispatch, or with step set, one instruction of frame: the calls it makes run to
// their return, and *step is the byte offset in its function where frame continues.
func (vm *VM) dispatchSteps(frame mem.Ref, funcRef, pc int, handlerBase uint32, step *int) (value.Value, error) {
	// funcRef packs (module, FuncProto index). Save the caller's module so a nested dispatch (a host->JS
	// re-entry, a generator step) restores it on return, then switch to funcRef's module.
	vm.flushHost()
	savedMid, savedArt, savedConsts, savedNum, savedIC := vm.curMid, vm.art, vm.constsRef, vm.numConsts, vm.icRef
	savedActiveFrame, savedActiveFunc := vm.activeFrame, vm.activeFunc
	// A throw this invocation does not catch returns straight to Go, skipping every OpReturn that would
	// have popped a cross-realm activation, so the realm is unwound at the same boundary as the module and
	// active frame. The watermark is 0 in every program that never built a second realm. Callers that also
	// bracket (bindArgsAndDispatch, tryEmulatorCallee) release to their own, earlier mark afterwards; the
	// two are idempotent.
	realmMark := len(vm.realmSaves)
	// A stack trace (errorstack.go) needs where the code this dispatch interrupted stood: the frame that was
	// active and the call it was making. Both live in Go locals of the outer loop, so record them, and the
	// registry depth that orders this entry against native segments' parked exits.
	if vm.profiling {
		vm.profEnter()
	}
	vm.pushStackSeg(savedActiveFrame, savedActiveFunc)
	jsEntry, builtinEntries := vm.enterJS(frame)
	defer func() {
		vm.curMid, vm.art, vm.constsRef, vm.numConsts, vm.icRef = savedMid, savedArt, savedConsts, savedNum, savedIC
		vm.activeFrame, vm.activeFunc = savedActiveFrame, savedActiveFunc // restore the caller's active frame
		vm.leaveJS(jsEntry, builtinEntries)
		vm.popStackSeg()
		vm.realmSaveRelease(realmMark)
	}()
	return vm.dispatchLoop(frame, funcRef, pc, handlerBase, step)
}

// dispatchLoop is dispatchSteps inside its bracket. The loop's many returns live here and the
// bracket's defer in dispatchSteps, so that defer stays open-coded: past 15 defers times returns, Go
// runs a function's defers through deferprocStack and deferreturn on every call.
func (vm *VM) dispatchLoop(frame mem.Ref, funcRef, pc int, handlerBase uint32, step *int) (value.Value, error) {
	vm.useModule(int(vm.fnRefMid(uint32(funcRef))))
	curFunc := int(vm.fnRefIdx(uint32(funcRef)))
	vm.activeFrame, vm.activeFunc = frame, uint32(funcRef) // this dispatch's frame is now the active one
	vm.dispFrame, vm.dispPC = frame, -1
	if FuncEntryHook != nil && step == nil {
		// A bytecode-tier activation begins here: dispatch is the only bytecode loop, so every one starts
		// either at this entry or at the inline OpCall arm below.
		FuncEntryHook(vm.fnRefMid(uint32(funcRef)), vm.fnRefIdx(uint32(funcRef)), false)
	}

	stopFrame := frame
	code := vm.art.Code
	entry := int(vm.art.Funcs[curFunc].Entry) // byte offset of curFunc in Code (jump targets are relative to it)
	end := entry + int(vm.art.Funcs[curFunc].Length)

	// catch routes a runtime error to the innermost active try handler at or above handlerBase. For a
	// catchable *ThrownError with such a handler, it unwinds to the catch block (updating
	// frame/curFunc/pc/entry/end by reference, switching module if the handler lives in another one) and
	// returns true so the loop resumes there; an engine fault, or no in-range handler, returns false and
	// dispatch propagates it (the deferred PopFrame of Run or Call then reclaims every frame above
	// stopFrame).
	catch := func(err error) bool {
		var te *ThrownError
		if !errors.As(err, &te) {
			return false
		}
		throwIP := (pc - bytecode.InstrSize - entry) / bytecode.InstrSize // pc is already past the thrower
		vm.noteThrow(te, vm.fnRef(vm.curMid, uint32(curFunc)), int32(throwIP))
		if vm.stackFix.obj != 0 {
			vm.applyStackFix(te.Value, frame, throwIP) // an error captured here, before its position was known
		}
		f, fr, p, en, ed, ok := vm.catchThrow(te.Value, frame, int(vm.fnRef(vm.curMid, uint32(curFunc))), handlerBase, throwIP)
		if !ok {
			if vm.promiseHooksOn && vm.curGen != 0 {
				vm.noteGenThrow(stopFrame, frame, vm.fnRef(vm.curMid, uint32(curFunc)), int32(throwIP), func(fr mem.Ref, fn uint32) (mem.Ref, uint32, int32) {
					c, rf, rpc, _ := vm.readCallRecord(fr, vm.protoRef(fn).NumRegs)
					return c, rf, int32(vm.callerCallIP(rf, rpc))
				})
			}
			// No handler in this segment: every frame from here down to stopFrame is about to be reclaimed by the
			// deferred PopFrame, so close any for-of fast path the throw leaves in them now, innermost first, while
			// their registers are still there.
			if vm.iterReturnDefined {
				fr, fnr, ip := frame, vm.fnRef(vm.curMid, uint32(curFunc)), throwIP
				for {
					if step != nil && fr == stopFrame {
						break // a stepped baseline frame: the native driver's catch closes its regions
					}
					vm.closeFastForOfOnThrow(fr, fnr, ip, -1, te.Value)
					if fr == stopFrame {
						break
					}
					caller, retFunc, retPC, _ := vm.readCallRecord(fr, vm.protoRef(fnr).NumRegs)
					fr, fnr, ip = caller, retFunc, vm.callerCallIP(retFunc, retPC)
				}
			}
			return false
		}
		frame, pc, entry, end = f, p, en, ed
		if m := int(vm.fnRefMid(uint32(fr))); m != vm.curMid {
			vm.useModule(m)
			code = vm.art.Code
		}
		curFunc = int(vm.fnRefIdx(uint32(fr)))
		vm.activeFrame, vm.activeFunc = frame, uint32(fr) // unwound to the catching frame (.caller)
		vm.dispFrame, vm.dispPC = frame, -1
		return true
	}

	// Operands are coerced with JS semantics: the arithmetic ops apply ToNumber, and `+` is polymorphic. A
	// string operand can only reach here on the bytecode path: a function with a string constant is not
	// lowerable, so the VM == emulator == native oracle stays bit-identical on numeric programs.
	if tier2Hook != nil && step == nil && pc == entry {
		if ip, herr, ok := tier2Hook(vm, frame, uint32(funcRef)); ok {
			pc = entry + ip*bytecode.InstrSize
			if herr != nil {
				pc += bytecode.InstrSize
				if !catch(herr) {
					return value.Undefined, herr
				}
			}
		}
	}
	stepped := false
	for pc < end {
		if step != nil && frame == stopFrame {
			if stepped {
				*step = pc - entry
				return value.Undefined, nil
			}
			stepped = true
		}
		// Safe point: between instructions every live value is in a register or a root field, so a collection
		// here can't sweep a mid-construction Go-local cell. Skipped while a host builtin is on the stack (its
		// Go-local accumulators aren't roots) or a lowered-tier activation is (its registers aren't scannable,
		// see loweredDepth). This is the GC's only trigger; mem.Alloc never collects on its own.
		if vm.hostCallDepth == vm.hostLifted && vm.mem.HeapPressure() { // collect() self-defers under unmapped lowered activations
			vm.collect()
		}
		// Cooperative deadline: sample the clock every 8192 ops (one branch when unarmed; a deadline arms it).
		if vm.intrArmed || vm.profiling {
			if vm.deadlineTick++; vm.deadlineTick&8191 == 0 {
				if vm.mem.InterruptRequested() {
					return value.Undefined, vm.interruptErr()
				}
				if vm.deadlinePassed() {
					return value.Undefined, ErrDeadlineExceeded
				}
				vm.RunInterrupts()
				if vm.profiling {
					vm.profSample(nil, 0, false)
				}
			}
		}
		op, a, b, c := bytecode.DecodeAt(code, pc)
		pc += bytecode.InstrSize
		vm.dispPC = pc
		switch op {
		case bytecode.OpNop:
			// no operation
		case bytecode.OpLoadConst:
			vm.setReg(frame, a, vm.readConst(b))
		case bytecode.OpLoadWideConst:
			vm.setReg(frame, a, vm.readWideConst(b, c))
		case bytecode.OpLoadUndef:
			vm.setReg(frame, a, value.Undefined)
		case bytecode.OpLoadSmallInt:
			vm.setReg(frame, a, value.Number(float64(int16(b))))
		case bytecode.OpLoadHole:
			vm.setReg(frame, a, value.Hole)
		case bytecode.OpNewRegExp:
			re, err := vm.newRegExpConst(vm.readConst(b).Ref(), vm.readConst(c).Ref())
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, re)
		case bytecode.OpMov:
			vm.setReg(frame, a, vm.getReg(frame, b))
		case bytecode.OpGetGlobal:
			keyRef, ok := vm.propKeyRef(b)
			if !ok {
				return value.Undefined, fmt.Errorf("%w: global name index %d at pc %d", ErrUnknownOpcode, b, pc-bytecode.InstrSize)
			}
			read := vm.readGlobalResolvedRef
			if c == 1 { // typeof-mode read: an unresolvable name is undefined, not a ReferenceError
				read = vm.readGlobalForTypeofRef
			}
			v, err := read(keyRef)
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, v)
		case bytecode.OpGetEnvName:
			v, err := vm.opGetEnvName(frame, vm.art.Funcs[curFunc].NumRegs, b, c == 1, vm.art.Funcs[curFunc].Strict)
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, v)
		case bytecode.OpGetEnvNameForCall:
			fn, thisVal, err := vm.envResolveNameForCall(frame, vm.art.Funcs[curFunc].NumRegs, b, vm.art.Funcs[curFunc].Strict)
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, thisVal) // this (the with object, or undefined)
			vm.setReg(frame, a+1, fn)    // the callee function
		case bytecode.OpSetEnvName:
			if err := vm.opSetEnvName(frame, vm.art.Funcs[curFunc].NumRegs, a, b, c, vm.art.Funcs[curFunc].Strict); err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
		case bytecode.OpGetEnvRef:
			v, err := vm.opGetEnvRef(frame, vm.art.Funcs[curFunc].NumRegs, b)
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, v)
		case bytecode.OpSetEnvRef:
			if err := vm.opSetEnvRef(frame, vm.art.Funcs[curFunc].NumRegs, a, b, c, vm.art.Funcs[curFunc].Strict); err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
		case bytecode.OpEnvDefine:
			if err := vm.opEnvDefine(frame, vm.art.Funcs[curFunc].NumRegs, a, vm.getReg(frame, b)); err != nil {
				return value.Undefined, err
			}
		case bytecode.OpGetGlobalLex:
			keyRef, ok := vm.propKeyRef(b)
			if !ok {
				return value.Undefined, fmt.Errorf("%w: global name index %d at pc %d", ErrUnknownOpcode, b, pc-bytecode.InstrSize)
			}
			v, err := vm.readGlobalFromRef(vm.globalLexicalObj, keyRef)
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, v)
		case bytecode.OpSetGlobal:
			keyRef, ok := vm.propKeyRef(a)
			if !ok {
				return value.Undefined, fmt.Errorf("%w: global name index %d at pc %d", ErrUnknownOpcode, a, pc-bytecode.InstrSize)
			}
			if c == 1 { // a user assignment to a bare identifier, strict-checked (C=0 = a binding define/hoist)
				if err := vm.putGlobalRef(keyRef, vm.getReg(frame, b), vm.art.Funcs[curFunc].Strict); err != nil {
					if catch(err) {
						continue
					}
					return value.Undefined, err
				}
			} else if c == 2 { // var-hoist (CreateGlobalVarBinding): define-if-absent, non-clobbering
				if err := vm.hoistGlobalVarRef(keyRef); err != nil {
					return value.Undefined, err
				}
			} else if err := vm.setGlobalRef(keyRef, vm.getReg(frame, b)); err != nil {
				return value.Undefined, err
			}
		case bytecode.OpSetGlobalLex:
			keyRef, ok := vm.propKeyRef(a)
			if !ok {
				return value.Undefined, fmt.Errorf("%w: global name index %d at pc %d", ErrUnknownOpcode, a, pc-bytecode.InstrSize)
			}
			if c == 1 { // a let assignment: TDZ-checked and strict-checked
				if err := vm.putGlobalOnRef(vm.globalLexicalObj, keyRef, vm.getReg(frame, b), vm.art.Funcs[curFunc].Strict); err != nil {
					if catch(err) {
						continue
					}
					return value.Undefined, err
				}
			} else if c == 2 { // a const initializer: define the binding NON-writable (assignment is a TypeError)
				if err := vm.defineOwnProp(vm.globalLexicalObj, keyRef, vm.getReg(frame, b), value.PropEnumerable); err != nil {
					return value.Undefined, err
				}
			} else if err := vm.setGlobalOnRef(vm.globalLexicalObj, keyRef, vm.getReg(frame, b)); err != nil { // C=0 define (hoist sentinel + let initializer)
				return value.Undefined, err
			}
		case bytecode.OpNewObject:
			var v value.Value
			var err error
			if vm.shapes {
				v, err = vm.newObjectAt(int(b), uint32(curFunc), pc-bytecode.InstrSize-entry)
			} else {
				v, err = vm.newObjectCap(int(b))
			}
			if err != nil {
				return value.Undefined, err
			}
			vm.setReg(frame, a, v)
		case bytecode.OpFinishNamespace:
			ns := vm.getReg(frame, a)
			if !ns.IsObjectLike() {
				return value.Undefined, badOperand(op, "of no object")
			}
			if err := vm.opFinishNamespace(ns.Ref()); err != nil {
				return value.Undefined, err
			}
		case bytecode.OpRequireModule:
			ns, rerr := vm.opRequireModule(vm.getReg(frame, b), c)
			if rerr != nil {
				if catch(rerr) {
					continue
				}
				return value.Undefined, rerr
			}
			vm.setReg(frame, a, ns)
		case bytecode.OpModuleDepPending:
			vm.setReg(frame, a, vm.moduleDepPending(vm.curMid))
		case bytecode.OpReexportStar:
			ns, src := vm.getReg(frame, a), vm.getReg(frame, b)
			if !ns.IsObjectLike() || !src.IsObjectLike() {
				return value.Undefined, badOperand(op, "of no object")
			}
			if err := vm.opReexportStar(ns.Ref(), src.Ref()); err != nil {
				return value.Undefined, err
			}
		case bytecode.OpAliasImport:
			if err := vm.opAliasImport(frame, a, b, c); err != nil {
				return value.Undefined, err
			}
		case bytecode.OpNsRawGet:
			// The raw own-entry value behind an indirect export; see the opcode's declaration.
			keyRef, ok := vm.propKeyRef(c)
			if !ok {
				return value.Undefined, badNameIndex(c)
			}
			v := value.Undefined
			if src := vm.getReg(frame, b); src.IsObjectLike() {
				if eCell, eOff, _, found := vm.ownEntry(src.Ref(), keyRef); found {
					v = vm.entryValue(eCell, eOff)
				}
			}
			vm.setReg(frame, a, v)
		case bytecode.OpGetProp:
			if err := vm.opGetProp(frame, a, b, c); err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
		case bytecode.OpSetProp:
			if err := vm.opSetProp(frame, a, b, c, vm.art.Funcs[curFunc].Strict); err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
		case bytecode.OpCall:
			fnVal := vm.getReg(frame, b+1)
			if !fnVal.IsFunction() {
				te := vm.notCallableError(fnVal, vm.siteAt(curFunc, pc, entry))
				if catch(te) {
					continue
				}
				return value.Undefined, te
			}
			cell := vm.objInternal(uint32(fnVal.Payload)) // function value -> object -> [[Call]] FuncCell
			if vm.mem.Cell(mem.Ref(cell)).Tag == value.TagBound {
				// A bound function: gather the call args and dispatch through callBound (which prepends the bound args
				// and re-enters with the bound this), like a host call.
				args, top := vm.regArgs(frame, b+2, int(c))
				vm.pubCall(frame, pc, entry)
				res, berr := vm.callBound(fnVal, vm.getReg(frame, b), cell, args)
				vm.boundArgs = vm.boundArgs[:top]
				vm.callIPFrame = 0
				if berr != nil {
					if catch(berr) {
						continue
					}
					return value.Undefined, berr
				}
				vm.setReg(frame, a, res)
			} else if vm.mem.Cell(mem.Ref(cell)).Tag == value.TagProxy {
				// A callable proxy: gather the args and divert to the apply trap (this = R[b]).
				args, mark := vm.argTake(int(c))
				for i := range args {
					args[i] = vm.getReg(frame, b+2+uint16(i))
				}
				vm.pubCall(frame, pc, entry)
				res, perr := vm.proxyCall(vm.readU32(cell, value.ProxyTargetOff), vm.readU32(cell, value.ProxyHandlerOff), vm.getReg(frame, b), args)
				vm.argRelease(mark)
				vm.callIPFrame = 0
				if perr != nil {
					if catch(perr) {
						continue
					}
					return value.Undefined, perr
				}
				vm.setReg(frame, a, res)
			} else if vm.mem.Cell(mem.Ref(cell)).Tag == value.TagWrappedFunc {
				// A ShadowRealm wrapped function: gather the args and forward across the realm boundary.
				args, mark := vm.argTake(int(c))
				for i := range args {
					args[i] = vm.getReg(frame, b+2+uint16(i))
				}
				vm.pubCall(frame, pc, entry)
				res, werr := vm.callWrapped(cell, args)
				vm.argRelease(mark)
				vm.callIPFrame = 0
				if werr != nil {
					if catch(werr) {
						continue
					}
					return value.Undefined, werr
				}
				vm.setReg(frame, a, res)
			} else if vm.readU32(cell, value.FuncKindOff) == value.FuncKindHost {
				vm.pubCall(frame, pc, entry)
				err := vm.callHost(frame, a, b, c, cell)
				vm.callIPFrame = 0
				if err != nil {
					if catch(err) {
						continue
					}
					return value.Undefined, err
				}
			} else {
				// JS call: push the callee's frame (NumRegs + one call-record slot), bind the arguments into its
				// parameter registers (extras dropped, missing are undefined by the zeroed window), record where to
				// resume, and transfer control in.
				target := vm.readU32(cell, value.FuncTargetOff)
				calleeMid := int(vm.fnRefMid(target))
				callee := vm.protoRef(target)
				if callee.IsClassCtor {
					// A class constructor has no [[Call]] behavior: invoking it without `new` is a TypeError, built in the
					// CALLEE's realm (10.2.1 step 4 NOTE); see classCtorCallError.
					te := vm.classCtorCallError(fnVal, callee.Name)
					if _, ok := te.(*ThrownError); !ok {
						return value.Undefined, te // an engine fault building the error
					}
					if catch(te) {
						continue
					}
					return value.Undefined, te
				}
				if callee.IsGenerator || callee.IsAsync {
					// Calling a generator builds a generator object; calling an async function returns a result Promise and
					// drives its parked frame to the first await. Neither runs inline.
					args := make([]value.Value, c)
					for i := range args {
						args[i] = vm.getReg(frame, b+2+uint16(i))
					}
					this := vm.getReg(frame, b)
					var res value.Value
					var rerr error
					vm.pubCall(frame, pc, entry) // an async body runs to its first await right here
					switch {
					case callee.IsAsync && callee.IsGenerator:
						res, rerr = vm.makeAsyncGen(fnVal, args, this)
					case callee.IsAsync:
						res, rerr = vm.makeAsync(fnVal, args, this)
					default:
						res, rerr = vm.makeGenerator(fnVal, args, this)
					}
					vm.callIPFrame = 0
					if rerr != nil {
						if catch(rerr) {
							continue
						}
						return value.Undefined, rerr
					}
					vm.setReg(frame, a, res)
					break
				}
				// In native mode, run a lowered + emittable callee as MACHINE CODE instead of pushing a bytecode frame
				// and continuing in-loop; otherwise a bytecode activation calling a native-capable callee would
				// interpret it, and one unlowerable function would pin its whole call subtree to the interpreter.
				// nativeCalleeCf memoizes both the admission (nativeOK) and the compile, so a refusal (nativeOK==2)
				// costs a bounds check and a switch and falls through to the bytecode arm below.
				//
				// No module test: the flat function id IS the vcode index, so nativeCalleeCf's bounds+nil check admits
				// a lowered callee from ANY registered unit and declines the rest.
				if vm.useNative {
					if cf, ok := vm.callCf(int(target)); ok {
						vm.pubCall(frame, pc, entry)
						res, nerr := vm.callNativeInLoop(fnVal, target, callee, cf, frame, b, c)
						vm.callIPFrame = 0
						if nerr != nil {
							if catch(nerr) {
								continue
							}
							return value.Undefined, nerr
						}
						vm.setReg(frame, a, res)
						break
					}
				}
				f, ferr := vm.pushFrame(frameSlots(callee)) // register window + metadata slots
				if ferr != nil {
					// The stack limit is a JS-observable RangeError, so it takes the same handler walk as any other throw
					// from this arm: a `try` around the recursive call catches it.
					if catch(ferr) {
						continue
					}
					return value.Undefined, ferr
				}
				// 10.2.1: the CALLEE's realm is the running one for its body.
				//
				// This has to happen HERE, before the frame is furnished. PrepareForOrdinaryCall (which sets
				// calleeContext's Realm) is [[Call]] step 5, and FunctionDeclarationInstantiation, where the arguments
				// object is built, does not run until step 6's OrdinaryCallEvaluateBody. Swapping after makeArguments
				// would give the arguments object the CALLER's realm intrinsics, including its `callee` poison
				// (vm.throwTypeErrorFn), so a strict function of another realm would hand out THIS realm's
				// %ThrowTypeError% (built-ins/ThrowTypeError/distinct-cross-realm.js). The native and emulator tiers
				// reach a callee through bindArgsAndDispatch, whose swap is already at the top.
				//
				// makeArguments/makeRest read their values out of the CALLER's registers, which is realm-independent;
				// what moves with the realm is where the objects they allocate get their intrinsics.
				vm.pushCalleeRealm(f, fnVal)
				nargs := min(c, callee.NumParams)
				for i := range nargs {
					vm.setReg(f, i, vm.getReg(frame, b+2+i))
				}
				// Unpassed parameters are undefined, not the zeroed window's Number(0).
				for i := nargs; i < callee.NumParams; i++ {
					vm.setReg(f, i, value.Undefined)
				}
				if callee.UsesArguments {
					// Materialize the arguments object (all c args, incl. extras) into the callee's reserved arguments
					// slot, read from the caller frame. A mapped callee's parameter slots are boxed in f here and shared
					// with the matching indices.
					argv, aerr := vm.makeArguments(frame, b, c, f, callee, fnVal)
					if aerr != nil {
						return value.Undefined, aerr
					}
					vm.setReg(f, callee.ArgumentsReg, argv)
				}
				if callee.HasRest {
					rv, rerr := vm.makeRest(frame, b, callee.NumParams, c)
					if rerr != nil {
						return value.Undefined, rerr
					}
					vm.setReg(f, callee.RestReg, rv)
				}
				boundThis, berr := vm.bindThisArg(callee.Strict, vm.getReg(frame, b), fnVal) // R[base] is the call's `this`
				if berr != nil {
					return value.Undefined, berr
				}
				vm.writeThis(f, callee.NumRegs, boundThis)
				vm.writeFuncObj(f, callee.NumRegs, fnVal)
				if callee.UsesSuper || callee.UsesNewTarget {
					vm.writeNewTarget(f, callee.NumRegs, value.Undefined) // a plain call has no new.target
				}
				if eerr := vm.installFrameEnv(f, callee, callee.NumRegs, fnVal); eerr != nil { // env-participating only
					// The realm was already swapped for f, but f is not linked into the frame chain yet, so catchThrow's
					// unwind walk cannot reach it: put the caller's realm back by hand before resuming in its handler. (The
					// bare `return` paths above need no such care: dispatch's exit defer releases to its own watermark.)
					vm.popCalleeRealm(f)
					if catch(eerr) {
						continue
					}
					return value.Undefined, eerr
				}
				// The call record stores the caller's PACKED func ref, so OpReturn restores its module too.
				vm.writeCallRecord(f, callee.NumRegs, frame, vm.fnRef(vm.curMid, uint32(curFunc)), uint32(pc), a)
				frame = f
				if calleeMid != vm.curMid { // the callee lives in another module (an eval'd unit): switch to it
					vm.useModule(calleeMid)
					code = vm.art.Code
				}
				curFunc = int(vm.fnRefIdx(target))
				entry = int(callee.Entry)
				pc = entry
				end = entry + int(callee.Length)
				vm.activeFrame, vm.activeFunc = frame, target // the callee is now the active frame (.caller)
				vm.dispFrame, vm.dispPC = frame, -1
				if FuncEntryHook != nil {
					FuncEntryHook(vm.fnRefMid(target), vm.fnRefIdx(target), false) // bytecode-to-bytecode activation
				}
				if tier2Hook != nil {
					if ip, herr, ok := tier2Hook(vm, frame, target); ok {
						pc = entry + ip*bytecode.InstrSize
						if herr != nil {
							pc += bytecode.InstrSize
							if catch(herr) {
								continue
							}
							return value.Undefined, herr
						}
					}
				}
			}
		case bytecode.OpMakeFunc:
			fnv, err := vm.newFunction(value.FuncKindJS, vm.fnRef(vm.curMid, uint32(bytecode.FuncAt(code, pc-bytecode.InstrSize))))
			if err != nil {
				return value.Undefined, err
			}
			vm.setReg(frame, a, fnv)
		case bytecode.OpMakeClosure:
			fnv, err := vm.makeClosure(vm.fnRef(vm.curMid, uint32(bytecode.FuncAt(code, pc-bytecode.InstrSize))), frame, &vm.art.Funcs[curFunc], c)
			if err != nil {
				return value.Undefined, err
			}
			vm.setReg(frame, a, fnv)
		case bytecode.OpDirectEval:
			cf := &vm.art.Funcs[curFunc]
			vm.pubCall(frame, pc, entry)
			res, err := vm.opDirectEval(frame, a, c, cf)
			vm.callIPFrame = 0
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, res)
		case bytecode.OpDirectEvalSpread:
			cf := &vm.art.Funcs[curFunc]
			vm.pubCall(frame, pc, entry)
			res, err := vm.opDirectEvalSpread(frame, a, cf)
			vm.callIPFrame = 0
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, res)
		case bytecode.OpEnvPublish:
			vm.opEnvPublish(frame, curFunc) // alias this env-mode function's bindings into its activation env
		case bytecode.OpExitParamScope:
			vm.opExitParamScope(frame, vm.art.Funcs[curFunc].NumRegs) // lexEnv = varEnv (end the parameter scope)
		case bytecode.OpEnterBodyEnv:
			if err := vm.opEnterBodyEnv(frame, vm.art.Funcs[curFunc].NumRegs, a); err != nil {
				return value.Undefined, err
			}
		case bytecode.OpEnterLexEnv:
			if err := vm.opEnterLexEnv(frame, vm.art.Funcs[curFunc].NumRegs, a); err != nil {
				return value.Undefined, err
			}
		case bytecode.OpDeleteName:
			v, err := vm.opDeleteName(frame, vm.art.Funcs[curFunc].NumRegs, b)
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, v)
		case bytecode.OpDeleteGlobal:
			v, err := vm.opDeleteGlobal(b)
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, v)
		case bytecode.OpPushBlockEnv:
			if err := vm.opPushBlockEnv(frame, vm.art.Funcs[curFunc].NumRegs, a); err != nil {
				return value.Undefined, err
			}
		case bytecode.OpPopBlockEnv:
			vm.opPopBlockEnv(frame, vm.art.Funcs[curFunc].NumRegs)
		case bytecode.OpPushWithEnv:
			if err := vm.opPushWithEnv(frame, vm.art.Funcs[curFunc].NumRegs, a); err != nil {
				return value.Undefined, err
			}
		case bytecode.OpSaveLexEnv:
			// Park the whole chain in an ordinary register so an abrupt exit from an unknown depth can put it back
			// (see the opcode doc). A plain slot copy: the value is a KindEnv the frame walker already traces.
			vm.setReg(frame, a, vm.readLexEnv(frame, vm.art.Funcs[curFunc].NumRegs))
		case bytecode.OpRestoreLexEnv:
			vm.writeLexEnv(frame, vm.art.Funcs[curFunc].NumRegs, vm.getReg(frame, a))
		case bytecode.OpBoxLocal:
			// Idempotent: a mapped-arguments parameter slot is already boxed by the caller (makeArguments shared
			// its box with arguments[i]); re-boxing would orphan that box and break the alias.
			if !vm.getReg(frame, a).IsBox() {
				box, err := vm.allocBox(vm.getReg(frame, a))
				if err != nil {
					return value.Undefined, err
				}
				vm.setReg(frame, a, value.NewBox(box))
			}
		case bytecode.OpBoxLocals:
			for r := a; r < a+b; r++ {
				if !vm.getReg(frame, r).IsBox() {
					box, err := vm.allocBox(vm.getReg(frame, r))
					if err != nil {
						return value.Undefined, err
					}
					vm.setReg(frame, r, value.NewBox(box))
				}
			}
		case bytecode.OpLoadTDZ:
			vm.setReg(frame, a, value.Missing(0)) // uninitialized lexical binding (TDZ sentinel)
		case bytecode.OpCheckTDZ:
			if vm.getReg(frame, a).IsMissing() {
				name, _ := vm.propName(b)
				terr := vm.throwRef("Cannot access '" + name + "' before initialization")
				if catch(terr) {
					continue
				}
				return value.Undefined, terr
			}
		case bytecode.OpThrowTypeError:
			msg, _ := vm.propName(a)
			terr := vm.throwType(msg) // a statically-known TypeError (e.g. assignment to a const)
			if catch(terr) {
				continue
			}
			return value.Undefined, terr
		case bytecode.OpThrowReferenceError:
			msg, _ := vm.propName(a)
			rerr := vm.throwRef(msg) // a statically-known ReferenceError (e.g. `delete super.x`)
			if catch(rerr) {
				continue
			}
			return value.Undefined, rerr
		case bytecode.OpDisposeMethod:
			// Capture a `using`/`await using` resource's dispose method at declaration time (TypeError here if the
			// value is non-nullish but not disposable). C=1 selects @@asyncDispose (sync fallback).
			method, derr := vm.getDisposeMethod(vm.getReg(frame, b), c == 1)
			if derr != nil {
				if catch(derr) {
					continue
				}
				return value.Undefined, derr
			}
			vm.setReg(frame, a, method)
		case bytecode.OpDisposeMerge:
			// Fold a dispose error R[B] into the scope's pending completion (kind in R[A], value in R[A+1]): if
			// already a throw, wrap as new SuppressedError(disposeErr, prior); else become a throw of the dispose error.
			disposeErr := vm.getReg(frame, b)
			if k := vm.getReg(frame, a); k.IsNumber() && k.Number() == 1 { // already throwing
				se, serr := vm.newSuppressedError(disposeErr, vm.getReg(frame, a+1))
				if serr != nil {
					return value.Undefined, serr
				}
				vm.setReg(frame, a+1, se)
			} else {
				vm.setReg(frame, a, value.Number(1)) // completion kind = throw
				vm.setReg(frame, a+1, disposeErr)
			}
		case bytecode.OpGetBox:
			bv := vm.readBox(vm.getReg(frame, b).Ref())
			if bv.IsMissing() { // a let/const captured before its initializer ran: TDZ
				terr := vm.holeError(vm.siteAt(curFunc, pc, entry))
				if catch(terr) {
					continue
				}
				return value.Undefined, terr
			}
			vm.setReg(frame, a, bv)
		case bytecode.OpSetBox:
			vm.writeBox(vm.getReg(frame, a).Ref(), vm.getReg(frame, b))
		case bytecode.OpGetUpval:
			uv := vm.readBox(vm.upvalBoxAt(vm.currentUpvals(frame, vm.art.Funcs[curFunc].NumRegs), b))
			if uv.IsMissing() { // a let/const captured by a nested function before initialization: TDZ
				terr := vm.holeError(vm.siteAt(curFunc, pc, entry))
				if catch(terr) {
					continue
				}
				return value.Undefined, terr
			}
			vm.setReg(frame, a, uv)
		case bytecode.OpSetUpval:
			box := vm.upvalBoxAt(vm.currentUpvals(frame, vm.art.Funcs[curFunc].NumRegs), a)
			if vm.readBox(box).IsMissing() { // assigning a captured let/const before its initialization: TDZ
				terr := vm.holeError(vm.siteAt(curFunc, pc, entry))
				if catch(terr) {
					continue
				}
				return value.Undefined, terr
			}
			vm.writeBox(box, vm.getReg(frame, b))
		case bytecode.OpNewCtx:
			ctx, err := vm.heap.AllocContext(vm.contextRef(vm.getReg(frame, b)), c)
			if err != nil {
				return value.Undefined, err
			}
			vm.setReg(frame, a, value.NewContext(ctx))
		case bytecode.OpCopyCtx:
			ctx, err := vm.heap.CopyContext(vm.getReg(frame, b).Ref())
			if err != nil {
				return value.Undefined, err
			}
			vm.setReg(frame, a, value.NewContext(ctx))
		case bytecode.OpCtxParent:
			vm.setReg(frame, a, contextValue(vm.heap.ContextParent(vm.getReg(frame, b).Ref())))
		case bytecode.OpLoadClosureCtx:
			vm.setReg(frame, a, vm.closureContext(frame, vm.art.Funcs[curFunc].NumRegs))
		case bytecode.OpLoadUpvals:
			vm.setReg(frame, a, value.FromPair([2]uint64{value.KindNumber, uint64(vm.currentUpvals(frame, vm.art.Funcs[curFunc].NumRegs))}))
		case bytecode.OpGetCtx:
			cv := vm.heap.ReadContextSlot(vm.getReg(frame, b).Ref(), c)
			if cv.IsMissing() { // a captured let/const read before its initializer ran: TDZ
				terr := vm.holeError(vm.siteAt(curFunc, pc, entry))
				if catch(terr) {
					continue
				}
				return value.Undefined, terr
			}
			vm.setReg(frame, a, cv)
		case bytecode.OpSetCtx:
			vm.heap.WriteContextSlot(vm.getReg(frame, a).Ref(), c, vm.getReg(frame, b))
		case bytecode.OpClosureUpvalBox:
			// The box of upvalue C of the CLOSURE in R[B]: the closure splice's view of a callee's captured
			// variable. The compiler emits it only behind an OpFuncIs on R[B].
			up := vm.closureUpvals(vm.getReg(frame, b))
			if up == 0 || c >= vm.mem.Cell(mem.Ref(up)).Aux {
				return value.Undefined, badOperand(op, "of no function with that upvalue")
			}
			vm.setReg(frame, a, value.NewBox(vm.upvalBoxAt(up, c)))
		case bytecode.OpLoadUpvalBox:
			// The raw box of upvalue B (a KindBox value), vs OpGetUpval which reads through it. Lets an arrow hand
			// its captured `this` box to OpSuperCallT so super() binds the shared `this`.
			boxRef := vm.upvalBoxAt(vm.currentUpvals(frame, vm.art.Funcs[curFunc].NumRegs), b)
			vm.setReg(frame, a, value.NewBox(boxRef))
		case bytecode.OpLoadFuncObj:
			vm.setReg(frame, a, vm.readFuncObj(frame, vm.art.Funcs[curFunc].NumRegs))
		case bytecode.OpLoadThis:
			this := vm.readThis(frame, vm.art.Funcs[curFunc].NumRegs)
			if this.IsMissing() { // a derived constructor's `this` before super() ran: TDZ
				terr := vm.throwRef(superNotCalled)
				if catch(terr) {
					continue
				}
				return value.Undefined, terr
			}
			vm.setReg(frame, a, this)
		case bytecode.OpLoadNewTarget:
			vm.setReg(frame, a, vm.readNewTarget(frame, vm.art.Funcs[curFunc].NumRegs))
		case bytecode.OpNewArray:
			// Unfilled: the loop below writes every slot, so the hole prefill would only cost stores and mark a
			// plain-number literal holey (see newArrayUnfilled).
			arr, err := vm.newArrayUnfilled(uint32(c))
			if err != nil {
				return value.Undefined, err
			}
			elems := vm.arrayElements(arr.Ref())
			// An all-number literal is born PACKED, matching the lowered literal fill so the tiers agree on the
			// format. Unlike the lowering this cannot decide statically, so it scans the values first.
			allNum, allInt := c > 0, c > 0
			for i := range c {
				v := vm.getReg(frame, b+i)
				if v.Kind != value.KindNumber {
					allNum, allInt = false, false
					break
				}
				if allInt {
					if _, ok := int32ExactBits(v.Payload); !ok {
						allInt = false
					}
				}
			}
			if allNum && packed8Births {
				// An all-int32 literal can be born in the INTEGER domain, where a load yields an integer directly
				// instead of an f64 every consumer must convert; the double form stays the fallback for any literal
				// with a fraction, a big magnitude, or a -0.
				if allInt && elemFmtInt32Births {
					vm.setElemFmt(elems, value.ElemFmtInt32)
				} else {
					vm.setElemFmt(elems, value.ElemFmtDouble)
				}
			}
			for i := range c {
				vm.setElemAt(elems, uint32(i), vm.getReg(frame, b+i))
			}
			vm.setReg(frame, a, arr)
		case bytecode.OpNewArrayRes:
			arr, err := vm.newArrayReserve(uint32(b))
			if err != nil {
				return value.Undefined, err
			}
			vm.setReg(frame, a, arr)
		case bytecode.OpGetIndex:
			if err := vm.opGetIndex(frame, a, b, c); err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
		case bytecode.OpSetIndex:
			if err := vm.opSetIndex(frame, a, b, c, vm.art.Funcs[curFunc].Strict); err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
		case bytecode.OpDefineIndex:
			if err := vm.opDefineIndex(frame, a, b, c); err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
		case bytecode.OpDefineProp:
			// Object-literal data property: CreateDataProperty {writable, enumerable, configurable} on the fresh
			// object, a direct own-property store (defineOwnProp), NOT [[Set]], so an inherited read-only/accessor
			// name on the prototype neither blocks it nor fires a setter.
			keyRef, ok := vm.propKeyRef(b)
			if !ok {
				return value.Undefined, badNameIndex(b)
			}
			if obj := vm.getReg(frame, a); obj.IsObjectLike() {
				if err := vm.defineOwnProp(obj.Ref(), keyRef, vm.getReg(frame, c), value.DefaultDataAttrs); err != nil {
					if catch(err) {
						continue
					}
					return value.Undefined, err
				}
			}
		case bytecode.OpTemplateObject:
			to, terr := vm.templateObject(b)
			if terr != nil {
				if catch(terr) {
					continue
				}
				return value.Undefined, terr
			}
			vm.setReg(frame, a, to)
		case bytecode.OpConcatTemplate:
			s, cerr := vm.concatTemplate(frame, b, c)
			if cerr != nil {
				if catch(cerr) {
					continue
				}
				return value.Undefined, cerr
			}
			vm.setReg(frame, a, s)
		case bytecode.OpToStringLength:
			n, lerr := vm.toStringLength(vm.getReg(frame, b))
			if lerr != nil {
				if catch(lerr) {
					continue
				}
				return value.Undefined, lerr
			}
			vm.setReg(frame, a, value.Number(n))
		case bytecode.OpAddStrLength:
			v, lerr := vm.addStrLength(vm.getReg(frame, b), vm.getReg(frame, c))
			if lerr != nil {
				if catch(lerr) {
					continue
				}
				return value.Undefined, lerr
			}
			vm.setReg(frame, a, v)
		case bytecode.OpStrCallLen:
			// String(R[b]).length; C is the "String" name-const index (not a register).
			v, lerr := vm.strCallLength(vm.getReg(frame, b), c)
			if lerr != nil {
				if catch(lerr) {
					continue
				}
				return value.Undefined, lerr
			}
			vm.setReg(frame, a, v)
		case bytecode.OpStrCall:
			// String(R[b]) used as a value; C is the "String" name-const index (not a register).
			v, lerr := vm.strCall(vm.getReg(frame, b), c)
			if lerr != nil {
				if catch(lerr) {
					continue
				}
				return value.Undefined, lerr
			}
			vm.setReg(frame, a, v)
		case bytecode.OpNumCall:
			// Number(R[b]) used as a value; C is the "Number" name-const index (not a register).
			v, lerr := vm.numCall(vm.getReg(frame, b), c)
			if lerr != nil {
				if catch(lerr) {
					continue
				}
				return value.Undefined, lerr
			}
			vm.setReg(frame, a, v)
		case bytecode.OpMathFloor, bytecode.OpMathCeil, bytecode.OpMathTrunc, bytecode.OpMathAbs, bytecode.OpMathSqrt,
			bytecode.OpMathRound:
			// Math.<m>(R[b+2]) over the method-call frame [this=R[b], fn=R[b+1], x=R[b+2]]. The fold's fast/slow
			// choice lives in mathUnary; a=b=base, the result folds onto R[base].
			methodID := int(op - bytecode.OpMathFloor) // OpMathFloor..OpMathSqrt map to 0..4 == value.Math*ID
			if op == bytecode.OpMathRound {
				methodID = value.MathRoundID // appended after max/min, so NOT its distance from OpMathFloor
			}
			v, lerr := vm.mathUnary(vm.getReg(frame, b), vm.getReg(frame, b+1), vm.getReg(frame, b+2), methodID)
			if lerr != nil {
				if catch(lerr) {
					continue
				}
				return value.Undefined, lerr
			}
			vm.setReg(frame, a, v)
		case bytecode.OpMathMax, bytecode.OpMathMin:
			// Math.max/min(R[b+2], R[b+3]) over the method-call frame [this=R[b], fn=R[b+1], a, b]. The fold's
			// fast/slow choice lives in mathBinary; a=b=base, the result folds onto R[base].
			methodID := value.MathMaxID
			if op == bytecode.OpMathMin {
				methodID = value.MathMinID
			}
			v, lerr := vm.mathBinary(vm.getReg(frame, b), vm.getReg(frame, b+1), vm.getReg(frame, b+2), vm.getReg(frame, b+3), methodID)
			if lerr != nil {
				if catch(lerr) {
					continue
				}
				return value.Undefined, lerr
			}
			vm.setReg(frame, a, v)
		case bytecode.OpIsArray, bytecode.OpIsInteger, bytecode.OpIsFinite, bytecode.OpIsNaN:
			// Array.isArray / Number.isInteger / Number.isFinite / Number.isNaN over the method-call frame
			// [this=R[b], fn=R[b+1], x=R[b+2]]. The fold's fast/slow choice lives in predUnary; a=b=base, the
			// result folds onto R[base].
			predID := value.PredIsArrayID
			switch op {
			case bytecode.OpIsInteger:
				predID = value.PredIsIntegerID
			case bytecode.OpIsFinite:
				predID = value.PredIsFiniteID
			case bytecode.OpIsNaN:
				predID = value.PredIsNaNID
			}
			v, lerr := vm.predUnary(vm.getReg(frame, b), vm.getReg(frame, b+1), vm.getReg(frame, b+2), predID)
			if lerr != nil {
				if catch(lerr) {
					continue
				}
				return value.Undefined, lerr
			}
			vm.setReg(frame, a, v)
		case bytecode.OpArrayPush:
			// arr.push(R[b+2]) over the method-call frame [this=R[b], fn=R[b+1], x=R[b+2]]. The fold's fast/slow
			// choice lives in arrayPushFold; a=b=base, the result folds onto R[base].
			v, lerr := vm.arrayPushFold(vm.getReg(frame, b), vm.getReg(frame, b+1), vm.getReg(frame, b+2))
			if lerr != nil {
				if catch(lerr) {
					continue
				}
				return value.Undefined, lerr
			}
			vm.setReg(frame, a, v)
		case bytecode.OpStrCharCodeAt:
			// s.charCodeAt(R[b+2]) over the method-call frame [this=R[b], fn=R[b+1], i=R[b+2]]. The fold's
			// fast/slow choice lives in strCharCodeAtFold; a=b=base, the result folds onto R[base].
			v, lerr := vm.strCharCodeAtFold(vm.getReg(frame, b), vm.getReg(frame, b+1), vm.getReg(frame, b+2))
			if lerr != nil {
				if catch(lerr) {
					continue
				}
				return value.Undefined, lerr
			}
			vm.setReg(frame, a, v)
		case bytecode.OpBuiltinFold:
			// The generic fold arm (internal/bytecode/builtinfold.go): C names the row, which fixes the argument
			// count, over the method-call frame [this=R[b], fn=R[b+1], args...=R[b+2...]]. a==b==base and the
			// result folds onto R[base]. Every fast/slow choice lives in vm.builtinFold, the tier oracle; a miss
			// runs the real fn(args...), which names a callee that is not callable as the call's source has it.
			if fn := vm.getReg(frame, b+1); !fn.IsFunction() {
				te := vm.notCallableError(fn, vm.siteAt(curFunc, pc, entry))
				if catch(te) {
					continue
				}
				return value.Undefined, te
			}
			fargs, top := vm.regArgs(frame, b+2, bytecode.BuiltinFoldRowOf(int(c)).Argc)
			v, lerr := vm.builtinFold(vm.getReg(frame, b), vm.getReg(frame, b+1), fargs, int(c))
			vm.boundArgs = vm.boundArgs[:top]
			if lerr != nil {
				if catch(lerr) {
					continue
				}
				return value.Undefined, lerr
			}
			vm.setReg(frame, a, v)
		case bytecode.OpMethodGuard:
			// The method-guard probe (internal/bytecode/methodguard.go): R[a] = the registered intrinsic
			// %Holder.Method% when R[b]'s lookup of it provably resolves there with no observable effect, else
			// undefined, on which the compiler's fall-through performs the real GETPROP. C is a ROW ID. Cannot throw.
			vm.setReg(frame, a, vm.methodGuardResolve(vm.getReg(frame, b), int(c)))
		case bytecode.OpRegExpLitTest, bytecode.OpRegExpLitExec:
			// `/K[b]/K[c].test(R[a+2])` / `.exec(R[a+2])` on the arm where the method guard proved the
			// unmaterialized literal's GET (R[a] is the undefined marker): vm.regExpLitCall, which every tier runs.
			v, lerr := vm.regExpLitCall(op == bytecode.OpRegExpLitExec, vm.readConst(b).Ref(), vm.readConst(c).Ref(), vm.getReg(frame, a+2))
			if lerr != nil {
				if catch(lerr) {
					continue
				}
				return value.Undefined, lerr
			}
			vm.setReg(frame, a, v)
		case bytecode.OpRegExpLitSplit:
			// `R[a].split(/K[b]/K[c])` on the arm where the method guard proved R[a] a String whose split is the
			// intrinsic: vm.regExpLitSplit, which every tier runs.
			v, lerr := vm.regExpLitSplit(vm.readConst(b).Ref(), vm.readConst(c).Ref(), vm.getReg(frame, a))
			if lerr != nil {
				if catch(lerr) {
					continue
				}
				return value.Undefined, lerr
			}
			vm.setReg(frame, a, v)
		case bytecode.OpMapReduce:
			// a.map(R[b+2]).reduce(R[b+3], R[b+4]) over the frame [a=R[b], fnMap=R[b+1], f=R[b+2], h=R[b+3],
			// init=R[b+4]]: the two-pass deforestation when its guards hold, the result onto R[b]. R[a] is
			// whether it folded; the real chain after the op runs when it did not.
			ip := int32((pc-entry)/bytecode.InstrSize - 1)
			v, folded, lerr := vm.mapReduceFold(frame, ip+int32(c&0xff), ip+int32(c>>8), vm.getReg(frame, b), vm.getReg(frame, b+1), vm.getReg(frame, b+2), vm.getReg(frame, b+3), vm.getReg(frame, b+4))
			if lerr != nil {
				if catch(lerr) {
					continue
				}
				return value.Undefined, lerr
			}
			if folded {
				vm.setReg(frame, b, v)
			}
			vm.setReg(frame, a, value.Bool(folded))
		case bytecode.OpForOfFastClose:
			// IteratorClose for an ELIDED array iterator, at a break/return/labeled exit out of the for-of fast
			// path. A no-op unless a `return` became reachable after the entry guard passed.
			if cerr := vm.closeElidedForOfIterator(vm.getReg(frame, a), vm.getReg(frame, b).Number(), false); cerr != nil {
				if catch(cerr) {
					continue
				}
				return value.Undefined, cerr
			}
		case bytecode.OpForOfFastGuard:
			// R[A] = Bool(for-of over R[B] is the pristine Array-values protocol). Entry-only guard for the
			// for-of to indexed-loop fast path; a non-invoking data-property peek that cannot throw.
			vm.setReg(frame, a, value.Bool(vm.forOfArrayFastEligible(vm.getReg(frame, b))))
		case bytecode.OpForOfMapGuard:
			// R[A] = Bool(for-of over R[B] is the pristine Map-entries protocol); cannot throw.
			vm.setReg(frame, a, value.Bool(vm.forOfMapFastEligible(vm.getReg(frame, b))))
		case bytecode.OpMapIterNext:
			vm.setReg(frame, a, vm.mapIterAdvance(vm.getReg(frame, b), vm.getReg(frame, c)))
		case bytecode.OpMapEntryKV:
			k, v := vm.mapEntryKV(vm.getReg(frame, b), vm.getReg(frame, c))
			vm.setReg(frame, a, k)
			vm.setReg(frame, a+1, v)
		case bytecode.OpDeleteProp:
			if err := vm.opDeleteProp(frame, a, b, c, vm.art.Funcs[curFunc].Strict); err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
		case bytecode.OpDeleteIndex:
			if err := vm.opDeleteIndex(frame, a, b, c, vm.art.Funcs[curFunc].Strict); err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
		case bytecode.OpEnumKeys:
			keys, err := vm.enumKeys(vm.getReg(frame, b))
			if err != nil {
				// Enumeration CAN throw: a proxy ownKeys/getOwnPropertyDescriptor trap, or a module namespace with an
				// uninitialized export. Without the catch() route the error would unwind the WHOLE dispatch
				// invocation, bypassing every JS handler below it (a JS-to-JS call stays in this one loop).
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, keys)
		case bytecode.OpDefineGetter, bytecode.OpDefineSetter:
			keyRef, ok := vm.propKeyRef(b)
			if !ok {
				return value.Undefined, badNameIndex(b)
			}
			if obj := vm.getReg(frame, a); obj.IsObjectLike() {
				// A TypeError here (`static get prototype(){}` over the constructor's non-configurable prototype) is a
				// JS throw: route it to a handler like every other throwing arm.
				if err := vm.defineAccessorHalf(obj.Ref(), keyRef, vm.getReg(frame, c), op == bytecode.OpDefineGetter); err != nil {
					if catch(err) {
						continue
					}
					return value.Undefined, err
				}
			}
		case bytecode.OpDefineGetterIndex, bytecode.OpDefineSetterIndex:
			// { get [k]() {} }: the key is the runtime value R[B], ToString'd to a property name.
			if err := vm.defineAccessorIndex(vm.getReg(frame, a), vm.getReg(frame, b), vm.getReg(frame, c), op == bytecode.OpDefineGetterIndex); err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
		case bytecode.OpClearEnum:
			// Class-member finalize: clear the [[Enumerable]] bit of the just-installed own property.
			keyRef, ok := vm.propKeyRef(b)
			if !ok {
				return value.Undefined, badNameIndex(b)
			}
			if obj := vm.getReg(frame, a); obj.IsObjectLike() {
				vm.clearOwnEnum(obj.Ref(), keyRef)
			}
		case bytecode.OpClearEnumIndex:
			// Computed-key member: the key is the runtime value R[B], ToString'd to a property name.
			if err := vm.clearOwnEnumIndex(vm.getReg(frame, a), vm.getReg(frame, b)); err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
		case bytecode.OpDefineMethod:
			// Class data method: [[DefineOwnProperty]] {writable, configurable, non-enumerable}. Unlike OpSetProp
			// ([[Set]]) it overrides a non-writable own prop, e.g. `static name(){}` over the constructor's
			// auto-created non-writable `.name`.
			keyRef, ok := vm.propKeyRef(b)
			if !ok {
				return value.Undefined, badNameIndex(b)
			}
			if obj := vm.getReg(frame, a); obj.IsObjectLike() {
				if err := vm.defineOwnProp(obj.Ref(), keyRef, vm.getReg(frame, c), value.PropWritable|value.PropConfigurable); err != nil {
					if catch(err) { // `static prototype(){}`: a TypeError, catchable
						continue
					}
					return value.Undefined, err
				}
			}
		case bytecode.OpConstruct:
			// new R[B+1](args R[B+2..]); new.target = the constructor.
			ctor := vm.getReg(frame, b+1)
			if !vm.isConstructor(ctor) {
				te := vm.notConstructorError(ctor, vm.siteAt(curFunc, pc, entry))
				if catch(te) {
					continue
				}
				return value.Undefined, te
			}
			args, top := vm.regArgs(frame, b+2, int(c))
			vm.pubCall(frame, pc, entry)
			res, cerr := vm.construct(ctor, args, ctor)
			vm.boundArgs = vm.boundArgs[:top]
			vm.callIPFrame = 0
			if cerr != nil {
				if catch(cerr) {
					continue
				}
				return value.Undefined, cerr
			}
			vm.setReg(frame, a, res)
		case bytecode.OpConstructSpread:
			// new R[B+1](...R[B+2]); new.target = the constructor, args from the spread array R[B+2].
			ctorS := vm.getReg(frame, b+1)
			if !vm.isConstructor(ctorS) {
				te := vm.notConstructorError(ctorS, vm.siteAt(curFunc, pc, entry))
				if catch(te) {
					continue
				}
				return value.Undefined, te
			}
			vm.pubCall(frame, pc, entry)
			resS, cerr := vm.construct(ctorS, vm.arrayToValues(vm.getReg(frame, b+2)), ctorS)
			vm.callIPFrame = 0
			if cerr != nil {
				if catch(cerr) {
					continue
				}
				return value.Undefined, cerr
			}
			vm.setReg(frame, a, resS)
		case bytecode.OpSetProtoObj:
			// R[A].[[Prototype]] = R[B]: class static inheritance (C=1) and the object-literal `__proto__: value`
			// prototype-setter (C=0). See opSetProtoObj.
			vm.opSetProtoObj(vm.getReg(frame, a), vm.getReg(frame, b), c == 1)
		case bytecode.OpSetHome:
			// Stamp R[A]'s [[HomeObject]] = R[B] so super.x resolves from R[B].[[Prototype]].
			vm.setHome(vm.getReg(frame, a), vm.getReg(frame, b))
		case bytecode.OpCheckSuperCtor:
			// `class C extends R[A]`: the heritage must be null or a constructor. See checkSuperCtor.
			if terr := vm.checkSuperCtor(vm.getReg(frame, a)); terr != nil {
				if catch(terr) {
					continue
				}
				return value.Undefined, terr
			}
		case bytecode.OpInheritHome:
			// R[A]'s (a just-created arrow's) [[HomeObject]] = the running function's [[HomeObject]], so super.x
			// inside the arrow resolves against the enclosing method's home (super is lexical).
			if fn := vm.getReg(frame, a); fn.IsObjectLike() {
				if cell := vm.objInternal(fn.Ref()); cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagFuncCell {
					vm.writeU32(cell, value.FuncHomeOff, vm.homeObject(vm.readFuncObj(frame, vm.art.Funcs[curFunc].NumRegs)))
				}
			}
		case bytecode.OpSuperCall:
			args, mark := vm.argTake(int(c))
			for i := range args {
				args[i] = vm.getReg(frame, b+uint16(i))
			}
			vm.pubCall(frame, pc, entry)
			serr := vm.superCall(frame, vm.art.Funcs[curFunc].NumRegs, args)
			vm.argRelease(mark)
			vm.callIPFrame = 0
			if serr != nil {
				if catch(serr) {
					continue
				}
				return value.Undefined, serr
			}
			vm.setReg(frame, a, vm.readThis(frame, vm.art.Funcs[curFunc].NumRegs)) // super() evaluates to the now-bound `this`
		case bytecode.OpSuperCallSpread:
			vm.pubCall(frame, pc, entry)
			serr := vm.superCall(frame, vm.art.Funcs[curFunc].NumRegs, vm.arrayToValues(vm.getReg(frame, b)))
			vm.callIPFrame = 0
			if serr != nil {
				if catch(serr) {
					continue
				}
				return value.Undefined, serr
			}
			vm.setReg(frame, a, vm.readThis(frame, vm.art.Funcs[curFunc].NumRegs)) // super() evaluates to the now-bound `this`
		case bytecode.OpSuperCallT:
			// super(args) from inside an arrow: ctor funcObj R[B], shared `this` box R[B+1], new.target
			// R[B+2], args array R[B+3]. Constructs the super-constructor and binds the captured `this`.
			vm.pubCall(frame, pc, entry)
			serr := vm.superCallThruBox(vm.getReg(frame, b), vm.getReg(frame, b+1), vm.getReg(frame, b+2), vm.arrayToValues(vm.getReg(frame, b+3)), vm.art.Funcs[curFunc].Name)
			vm.callIPFrame = 0
			if serr != nil {
				if catch(serr) {
					continue
				}
				return value.Undefined, serr
			}
			vm.setReg(frame, a, value.Undefined)
		case bytecode.OpSuperGet:
			// C=1: computed key in R[B]; else name const B. The key operand stays RAW here: its ToPropertyKey
			// runs inside superGet, AFTER GetSuperBase (see superRefBase).
			k := superNameKey(b)
			if c == 1 {
				k = superComputedKey(vm.getReg(frame, b))
			}
			val, serr := vm.superGet(frame, &vm.art.Funcs[curFunc], k)
			if serr != nil {
				if catch(serr) {
					continue
				}
				return value.Undefined, serr
			}
			vm.setReg(frame, a, val)
		case bytecode.OpSuperSet:
			k := superNameKey(a) // C=1: computed key in R[A]; else name const A
			if c == 1 {
				k = superComputedKey(vm.getReg(frame, a))
			}
			if serr := vm.superSet(frame, &vm.art.Funcs[curFunc], k, vm.getReg(frame, b), vm.art.Funcs[curFunc].Strict); serr != nil {
				if catch(serr) {
					continue
				}
				return value.Undefined, serr
			}
		case bytecode.OpSuperBase:
			// The super Reference's [[Base]], captured ONCE so a compound assignment / update uses the same one
			// for its GetValue and its PutValue.
			bv, berr := vm.superBaseValue(frame, &vm.art.Funcs[curFunc])
			if berr != nil {
				if catch(berr) {
					continue
				}
				return value.Undefined, berr
			}
			vm.setReg(frame, a, bv)
		case bytecode.OpSuperGetB:
			val, serr := vm.superGetFrom(frame, &vm.art.Funcs[curFunc], vm.getReg(frame, b), vm.getReg(frame, c))
			if serr != nil {
				if catch(serr) {
					continue
				}
				return value.Undefined, serr
			}
			vm.setReg(frame, a, val)
		case bytecode.OpSuperSetB:
			if serr := vm.superSetFrom(frame, &vm.art.Funcs[curFunc], vm.getReg(frame, a), vm.getReg(frame, b),
				vm.getReg(frame, c), vm.art.Funcs[curFunc].Strict); serr != nil {
				if catch(serr) {
					continue
				}
				return value.Undefined, serr
			}
		case bytecode.OpAddPrivate:
			keyRef, ok := vm.regKeyRef(frame, b)
			if !ok {
				return value.Undefined, badNameIndex(b)
			}
			if obj := vm.getReg(frame, a); obj.IsObjectLike() {
				// PrivateFieldAdd / PrivateMethodOrAccessorAdd: a field already present on O (e.g. a derived ctor
				// whose super() returned an object this class had already constructed) is a TypeError. A
				// non-extensible O is NOT: private elements are not properties.
				if err := vm.privateAddGuard(obj.Ref(), keyRef); err != nil {
					if catch(err) {
						continue
					}
					return value.Undefined, err
				}
				if err := vm.addPrivate(obj.Ref(), keyRef, vm.getReg(frame, c)); err != nil {
					return value.Undefined, err
				}
			}
		case bytecode.OpGetPrivate:
			keyRef, ok := vm.regKeyRef(frame, c)
			if !ok {
				return value.Undefined, badNameIndex(c)
			}
			v, perr := vm.getPrivate(vm.getReg(frame, b), keyRef)
			if perr != nil {
				if catch(perr) {
					continue
				}
				return value.Undefined, perr
			}
			vm.setReg(frame, a, v)
		case bytecode.OpSetPrivate:
			keyRef, ok := vm.regKeyRef(frame, b)
			if !ok {
				return value.Undefined, badNameIndex(b)
			}
			if perr := vm.setPrivate(vm.getReg(frame, a), keyRef, vm.getReg(frame, c)); perr != nil {
				if catch(perr) {
					continue
				}
				return value.Undefined, perr
			}
		case bytecode.OpHasPrivate:
			keyRef, ok := vm.regKeyRef(frame, c)
			if !ok {
				return value.Undefined, badNameIndex(c)
			}
			obj := vm.getReg(frame, b)
			if !obj.IsObjectLike() { // `#x in <non-object>` is a TypeError (PrivateIn step 2)
				err := vm.privateInError(obj, keyRef)
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, value.Bool(vm.hasPrivate(obj, keyRef)))
		case bytecode.OpGetPrivateMethod:
			keyRef, ok := vm.regKeyRef(frame, c)
			if !ok {
				return value.Undefined, badNameIndex(c)
			}
			v, perr := vm.getPrivateMethod(vm.getReg(frame, b), keyRef)
			if perr != nil {
				if catch(perr) {
					continue
				}
				return value.Undefined, perr
			}
			vm.setReg(frame, a, v)
		case bytecode.OpHasPrivateMethod:
			keyRef, ok := vm.regKeyRef(frame, c)
			if !ok {
				return value.Undefined, badNameIndex(c)
			}
			obj := vm.getReg(frame, b)
			if !obj.IsObjectLike() { // `#m in <non-object>` is a TypeError (PrivateIn step 2)
				err := vm.privateInError(obj, keyRef)
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, value.Bool(vm.hasPrivateMethod(obj, keyRef)))
		case bytecode.OpSetPrivateMethod:
			keyRef, ok := vm.regKeyRef(frame, b)
			if !ok {
				return value.Undefined, badNameIndex(b)
			}
			if perr := vm.setPrivateMethod(vm.getReg(frame, a), keyRef, vm.getReg(frame, c)); perr != nil {
				if catch(perr) {
					continue
				}
				return value.Undefined, perr
			}
		case bytecode.OpFreshPrivateKey:
			content, _ := vm.StringContent(vm.readConst(b)) // the readable mangled #name (cosmetic; identity is what matters)
			fresh, ferr := vm.AllocString(content)
			if ferr != nil {
				return value.Undefined, ferr
			}
			vm.setReg(frame, a, fresh)
		case bytecode.OpDefinePrivateGetter, bytecode.OpDefinePrivateSetter:
			keyRef, ok := vm.regKeyRef(frame, b) // the per-evaluation key's REF directly (no ToPropertyKey intern)
			if !ok {
				return value.Undefined, badNameIndex(b)
			}
			if obj := vm.getReg(frame, a); obj.IsObjectLike() {
				// Not defineAccessorHalf: the ordinary half-merge looks the key up through ownEntry, which is
				// blind to private entries, so the setter half would not see the getter half this op already
				// flagged private (see definePrivateAccessorHalf).
				if err := vm.definePrivateAccessorHalf(obj.Ref(), keyRef, vm.getReg(frame, c), op == bytecode.OpDefinePrivateGetter); err != nil {
					return value.Undefined, err
				}
			}
		case bytecode.OpInstallPrivAccessor:
			keyRef, ok := vm.regKeyRef(frame, b)
			if !ok {
				return value.Undefined, badNameIndex(b)
			}
			if obj := vm.getReg(frame, a); obj.IsObjectLike() {
				// PrivateMethodOrAccessorAdd: a TypeError only when the element is already present on O (a
				// non-extensible O does not block it: a private element is not a property).
				if err := vm.privateAddGuard(obj.Ref(), keyRef); err != nil {
					if catch(err) {
						continue
					}
					return value.Undefined, err
				}
				cell, cerr := vm.makeAccessor(vm.getReg(frame, c), vm.getReg(frame, c+1))
				if cerr != nil {
					return value.Undefined, cerr
				}
				if err := vm.appendPropBox(obj.Ref(), keyRef, cell, value.PropPrivate|value.PropAccessor); err != nil {
					return value.Undefined, err
				}
			}
		case bytecode.OpYield:
			// Suspend the running generator: record the resume pc (already advanced past this op) and the
			// register the resume value will land in, then exit the loop with the yielded value. The frame is the
			// generator's heap frame, not popped, so all locals persist.
			if vm.curGen == 0 {
				return value.Undefined, fmt.Errorf("%w: yield outside a generator", ErrUnknownOpcode)
			}
			vm.writeU32(vm.curGen, value.GenPcOff, uint32(pc))
			vm.writeU32(vm.curGen, value.GenYieldOff, uint32(a))
			vm.suspendKind = suspendYield
			if c == 1 { // OpYield C=1 is `await`; the driver resumes it from a promise, not a .next()
				vm.suspendKind = suspendAwait
			}
			return vm.getReg(frame, b), nil
		case bytecode.OpYieldStar:
			// A DELEGATING yield (inside a `yield*` loop): parks like OpYield, but the delegating bit on the saved
			// yield-dst tells stepFrame to deliver the resume value AND mode (.next/.throw/.return) into
			// R[A]/R[A+1] for any mode, never auto-injecting a throw or running a finally.
			if vm.curGen == 0 {
				return value.Undefined, fmt.Errorf("%w: yield* outside a generator", ErrUnknownOpcode)
			}
			vm.writeU32(vm.curGen, value.GenPcOff, uint32(pc))
			vm.writeU32(vm.curGen, value.GenYieldOff, uint32(a)|genYieldStarBit)
			vm.suspendKind = suspendYield
			return vm.getReg(frame, b), nil
		case bytecode.OpYieldStarResume:
			// One inner next/throw/return step of a `yield*`: forward R[C] (value) in mode R[C+1] to the inner
			// iterator R[B] using its cached [[NextMethod]] R[B+1] (for resumeNext; throw/return are fetched on
			// demand). Write the inner result to R[A] and a status to R[A+1] (0 = normal result, 1 =
			// return-with-no-inner-method: R[A] is the pass-through value to return).
			res, status, yerr := vm.yieldStarResume(vm.getReg(frame, b), vm.getReg(frame, b+1), vm.getReg(frame, c), vm.getReg(frame, c+1),
				vm.siteAt(curFunc, pc, entry), vm.art.Funcs[curFunc].IsAsync)
			if yerr != nil {
				if catch(yerr) {
					continue
				}
				return value.Undefined, yerr
			}
			vm.setReg(frame, a, res)
			vm.setReg(frame, a+1, value.Number(float64(status)))
		case bytecode.OpGenStart:
			// Eager parameter instantiation is done; park before the body. runEntry ran us here at call time; the
			// first resume continues from the saved pc into the body.
			if vm.curGen == 0 {
				return value.Undefined, fmt.Errorf("%w: OpGenStart outside a suspendable frame", ErrUnknownOpcode)
			}
			if vm.readU32(vm.curGen, value.GenStateOff) == value.GenRunning {
				continue // an async function's start runs on into its body (makeAsync)
			}
			vm.writeU32(vm.curGen, value.GenPcOff, uint32(pc))
			vm.suspendKind = suspendInitial
			return value.Undefined, nil
		case bytecode.OpToObject:
			o, oerr := vm.toObject(vm.getReg(frame, b))
			if oerr != nil {
				if catch(oerr) {
					continue
				}
				return value.Undefined, oerr
			}
			vm.setReg(frame, a, o)
		case bytecode.OpToString:
			s, serr := vm.toStringValueInline(vm.getReg(frame, b))
			if serr != nil {
				if catch(serr) {
					continue
				}
				return value.Undefined, serr
			}
			vm.setReg(frame, a, s)
		case bytecode.OpImport:
			// import(specifier [, options]) never throws synchronously: a bad specifier, bad options, or a module
			// that throws rejects the returned promise (handled inside opImport). Engine fault: return.
			prom, ierr := vm.opImport(vm.getReg(frame, b), vm.getReg(frame, c))
			if ierr != nil {
				return value.Undefined, ierr
			}
			vm.setReg(frame, a, prom)
		case bytecode.OpImportSource:
			// import.source(specifier [, options]): the source-phase sibling of OpImport, same protocol.
			prom, ierr := vm.opImportSource(vm.getReg(frame, b), vm.getReg(frame, c))
			if ierr != nil {
				return value.Undefined, ierr
			}
			vm.setReg(frame, a, prom)
		case bytecode.OpImportDefer:
			// import.defer(specifier [, options]): the defer-phase sibling of OpImport, same protocol.
			prom, ierr := vm.opImportDefer(vm.getReg(frame, b), vm.getReg(frame, c))
			if ierr != nil {
				return value.Undefined, ierr
			}
			vm.setReg(frame, a, prom)
		case bytecode.OpImportMeta:
			meta, merr := vm.importMetaObject()
			if merr != nil {
				return value.Undefined, merr
			}
			vm.setReg(frame, a, meta)
		case bytecode.OpGetIterator:
			get := vm.getIteratorAt
			if c&1 != 0 { // for-await-of: prefer @@asyncIterator, else the sync iterator (await unwraps each step)
				get = vm.getAsyncIteratorAt
			}
			it, ierr := get(vm.getReg(frame, b), vm.siteAt(curFunc, pc, entry))
			if ierr != nil {
				if catch(ierr) {
					continue
				}
				return value.Undefined, ierr
			}
			vm.setReg(frame, a, it)
			if c&2 != 0 { // cache the [[NextMethod]] into a+1 (GetIterator reads iter.next exactly once)
				next, nerr := vm.iterNextMethod(it)
				if nerr != nil {
					if catch(nerr) {
						continue
					}
					return value.Undefined, nerr
				}
				vm.setReg(frame, a+1, next)
			}
		case bytecode.OpIterNext:
			// c is the cached [[NextMethod]] register (the for-of path caches it at GetIterator).
			res, ierr := vm.iterCallNext(vm.getReg(frame, b), vm.getReg(frame, c), vm.siteAt(curFunc, pc, entry))
			if ierr != nil {
				if catch(ierr) {
					continue
				}
				return value.Undefined, ierr
			}
			vm.setReg(frame, a, res)
		case bytecode.OpCheckCoercible:
			v := vm.getReg(frame, a)
			if v == value.Null || v == value.Undefined {
				terr := vm.destructureError(v, vm.siteAt(curFunc, pc, entry))
				if catch(terr) {
					continue
				}
				return value.Undefined, terr
			}
		case bytecode.OpIterStep:
			// B is the iterator; the Iterator Record's [[NextMethod]] rides at B+1 (OpGetIterator C&2 put it there),
			// so a `get next` accessor runs once per pattern, not once per element.
			val, done, ierr := vm.iterBindStepAt(vm.getReg(frame, b), vm.getReg(frame, b+1), vm.toBoolean(vm.getReg(frame, c)), vm.siteAt(curFunc, pc, entry))
			if ierr != nil {
				vm.setReg(frame, c, value.Bool(true)) // [[Done]] = true on a step throw, so a wrapping IteratorClose skips the dead iterator
				if catch(ierr) {
					continue
				}
				return value.Undefined, ierr
			}
			vm.setReg(frame, a, val)
			vm.setReg(frame, c, value.Bool(done))
		case bytecode.OpIterToArray:
			arr, ierr := vm.iterToArray(vm.getReg(frame, b), vm.getReg(frame, b+1), vm.toBoolean(vm.getReg(frame, c)), vm.siteAt(curFunc, pc, entry))
			if ierr != nil {
				vm.setReg(frame, c, value.Bool(true)) // [[Done]] = true on a drain throw too (OpIterStep's rule)
				if catch(ierr) {
					continue
				}
				return value.Undefined, ierr
			}
			vm.setReg(frame, a, arr)
			vm.setReg(frame, c, value.Bool(true))
		case bytecode.OpIterClose:
			// C is a bitmask: bit0 = force (close regardless of `done` B, a for-of mid-iteration), bit1 = swallow
			// (a THROW completion: per IteratorClose, return()'s own error/non-object result is discarded so the
			// original throw wins). Default (C=0) closes only if not done and propagates.
			if c&1 != 0 || !vm.toBoolean(vm.getReg(frame, b)) {
				if ierr := vm.iterClose(vm.getReg(frame, a)); ierr != nil {
					var te *ThrownError
					if c&2 != 0 && errors.As(ierr, &te) {
						break // swallow a JS throw from return() (engine faults still propagate)
					}
					if catch(ierr) {
						continue
					}
					return value.Undefined, ierr
				}
			}
		case bytecode.OpAsyncCloseCall:
			res, skip, ierr := vm.asyncCloseCall(vm.getReg(frame, b))
			if ierr != nil {
				if catch(ierr) {
					continue
				}
				return value.Undefined, ierr
			}
			vm.setReg(frame, c, value.Bool(skip))
			vm.setReg(frame, a, res)
		case bytecode.OpAsyncCloseCheck:
			// AsyncIteratorClose step 6, after the Await of step 3.d: a non-Object innerResult is a TypeError. On a
			// throw completion the compiler wraps this in a discard handler, so step 4 still wins; `catch` here is
			// that handler.
			if r := vm.getReg(frame, a); !r.IsObjectLike() {
				ierr := vm.iterResultError(r)
				if catch(ierr) {
					continue
				}
				return value.Undefined, ierr
			}
		case bytecode.OpIterResultCheck:
			// ForIn/OfBodyEvaluation 7.c (and the same test in every `yield *` resumption arm), after the Await of
			// 7.b: the SETTLED step result must be an Object. The pre-await test the step itself runs only saw the
			// promise. A throw here is a step failure, not a body completion, so it propagates with `?` and no
			// IteratorClose, which the for-await close handler's prologue flag already arranges.
			if r := vm.getReg(frame, a); !r.IsObjectLike() {
				ierr := vm.iterResultError(r)
				if catch(ierr) {
					continue
				}
				return value.Undefined, ierr
			}
		case bytecode.OpAppendElem:
			if err := vm.opAppendElem(vm.getReg(frame, a), vm.getReg(frame, b)); err != nil {
				// Offer the error to the handler chain: an abrupt completion in 13.2.4.1 is an ordinary throw (the one
				// JS throw here, ArrayAccumulation's Set(array, "length", ...) past 2^32-1 over an ELISION, needs a
				// 4-billion-element source to reach).
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
		case bytecode.OpAppendSpread:
			s := vm.siteAt(curFunc, pc, entry)
			s.spread = true
			if err := vm.opAppendSpread(vm.getReg(frame, a), vm.getReg(frame, b), s); err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
		case bytecode.OpCallSpread:
			args, err := vm.spreadArgs(vm.getReg(frame, b+2))
			var res value.Value
			if callee := vm.getReg(frame, b+1); err == nil && !callee.IsFunction() {
				err = vm.notCallableError(callee, vm.siteAt(curFunc, pc, entry))
			}
			if err == nil {
				// A lone f(...x) reads x's own elements, which x need not keep: script run before a
				// callee frame takes them (a proxy's trap lookup) can empty x.
				mark := vm.holdRoots(args...)
				vm.pubCall(frame, pc, entry)
				res, err = vm.Call(vm.getReg(frame, b+1), vm.getReg(frame, b), args)
				vm.callIPFrame = 0
				vm.releaseRoots(mark)
			}
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, res)
		case bytecode.OpSpread:
			// C != 0: R[C-1] is an array of keys to exclude (object rest's excludedNames); 0: none.
			var excluded []value.Value
			if c != 0 {
				excluded = vm.arrayToValues(vm.getReg(frame, c-1))
			}
			if err := vm.opSpread(vm.getReg(frame, a), vm.getReg(frame, b), excluded); err != nil {
				// CopyDataProperties runs USER code (a getter's body, a proxy ownKeys/getOwnPropertyDescriptor/get
				// trap) and 7.3.25 spreads each of those with `?`, so an abrupt completion here is an ordinary JS
				// throw that 14.15 requires the enclosing Catch/Finally to receive. Returning it straight out of
				// dispatch would skip the frame's handler chain.
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
		case bytecode.OpSetProto:
			if err := vm.opSetProto(vm.getReg(frame, a), vm.getReg(frame, b)); err != nil {
				if catch(err) { // a throwing `prototype` getter / proxy trap routes through a JS try/catch
					continue
				}
				return value.Undefined, err
			}
		case bytecode.OpInstanceof:
			res, err := vm.instanceOf(vm.getReg(frame, b), vm.getReg(frame, c))
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, value.Bool(res))
		case bytecode.OpArrayPlainLen:
			vm.setReg(frame, a, value.Number(vm.arrayPlainLen(vm.getReg(frame, b))))
		case bytecode.OpFuncIs:
			vm.setReg(frame, a, value.Bool(vm.funcRuns(vm.getReg(frame, b), vm.fnRef(vm.curMid, uint32(c)))))
		case bytecode.OpIntrinsicIs:
			v, ref := vm.getReg(frame, b), vm.pushMethodRefs[c]
			vm.setReg(frame, a, value.Bool(ref != 0 && v.IsFunction() && v.Ref() == ref))
		case bytecode.OpArrayMethodGuard:
			vm.setReg(frame, a, value.Bool(vm.arrayMethodPristine(vm.getReg(frame, b), c)))
		case bytecode.OpArrayCreate:
			arr, aerr := vm.arrayCreate(vm.getReg(frame, b))
			if aerr != nil {
				if catch(aerr) {
					continue
				}
				return value.Undefined, aerr
			}
			vm.setReg(frame, a, arr)
		case bytecode.OpArrayLen:
			n := uint32(0)
			if arr := vm.getReg(frame, b); arr.IsObject() {
				if elems := vm.arrayElements(arr.Ref()); elems != 0 && vm.elemFmt(elems)&(value.ElemFmtHoleyBit|value.ElemFmtIntBit) == 0 {
					n = vm.readU32(elems, value.ElemLengthOff)
				}
			}
			vm.setReg(frame, a, value.Number(float64(n)))
		case bytecode.OpArrayChainInert:
			vm.setReg(frame, a, value.Bool(vm.arrayChainInert()))
		case bytecode.OpArrayNumGet:
			v := vm.arrayNumAt(vm.getReg(frame, b), vm.getReg(frame, c))
			if !v.IsNumber() {
				v = value.Number(math.NaN()) // the dominating OpArrayLen's contract was broken
			}
			vm.setReg(frame, a, v)
		case bytecode.OpArrayHas:
			has, herr := vm.inValue(vm.getReg(frame, c), vm.getReg(frame, b)) // key C, object B
			if herr != nil {
				if catch(herr) {
					continue
				}
				return value.Undefined, herr
			}
			vm.setReg(frame, a, value.Bool(has))
		case bytecode.OpIn:
			has, herr := vm.inValue(vm.getReg(frame, b), vm.getReg(frame, c))
			if herr != nil {
				if catch(herr) {
					continue
				}
				return value.Undefined, herr
			}
			vm.setReg(frame, a, value.Bool(has))
		case bytecode.OpForInAlive:
			alive, aerr := vm.forInAlive(vm.getReg(frame, b), vm.getReg(frame, c))
			if aerr != nil {
				if catch(aerr) {
					continue
				}
				return value.Undefined, aerr
			}
			vm.setReg(frame, a, alive)
		case bytecode.OpWithSet:
			// SetMutableBinding on the with object: HasProperty again, then the Set. See withSetBindingValue.
			wobj := vm.getReg(frame, a)
			wkey, wkerr := vm.propKeyOf(vm.getReg(frame, b))
			if wkerr != nil {
				if catch(wkerr) {
					continue
				}
				return value.Undefined, wkerr
			}
			if serr := vm.withSetBindingValue(wobj.Ref(), wkey, vm.getReg(frame, c), vm.art.Funcs[curFunc].Strict); serr != nil {
				if catch(serr) {
					continue
				}
				return value.Undefined, serr
			}
		case bytecode.OpWithGet:
			// GetBindingValue on the with object: HasProperty AGAIN (the @@unscopables getter OpWithHas ran can
			// have deleted the property), then the Get. See withGetBindingValue.
			obj := vm.getReg(frame, c)
			keyRef, kerr := vm.propKeyOf(vm.getReg(frame, b))
			if kerr != nil {
				if catch(kerr) {
					continue
				}
				return value.Undefined, kerr
			}
			v, gerr := vm.withGetBindingValue(obj.Ref(), keyRef, vm.art.Funcs[curFunc].Strict)
			if gerr != nil {
				if catch(gerr) {
					continue
				}
				return value.Undefined, gerr
			}
			vm.setReg(frame, a, v)
		case bytecode.OpWithHas:
			// `with`-environment HasBinding: present AND not blocked by @@unscopables. The with-object is always
			// object-like (ToObject'd at `with` entry); mirror OpIn's membership, then if the name is present
			// consult obj[@@unscopables][name].
			obj := vm.getReg(frame, c)
			keyRef, name, kerr := vm.propKeyArg(vm.getReg(frame, b))
			if kerr != nil {
				if catch(kerr) {
					continue
				}
				return value.Undefined, kerr
			}
			has, herr := vm.hasPropertyRef(obj.Ref(), keyRef, name)
			if herr != nil {
				if catch(herr) {
					continue
				}
				return value.Undefined, herr
			}
			if has && vm.symUnscopables != 0 {
				u, uerr := vm.readMember(obj, obj.Ref(), vm.symUnscopables)
				if uerr != nil {
					if catch(uerr) {
						continue
					}
					return value.Undefined, uerr
				}
				if u.IsObjectLike() {
					blocked, berr := vm.readMember(u, u.Ref(), keyRef)
					if berr != nil {
						if catch(berr) {
							continue
						}
						return value.Undefined, berr
					}
					if vm.toBoolean(blocked) {
						has = false
					}
				}
			}
			vm.setReg(frame, a, value.Bool(has))
		case bytecode.OpToPropertyKey:
			// Coerce a computed key to a property key ONCE (run user toString/valueOf at most once), so a
			// subsequent get+set on the same key (compound/update assignment) does not coerce it twice.
			k := vm.getReg(frame, b)
			if k.IsObjectLike() {
				p, perr := vm.toPrimitiveInline(k, hintString)
				if perr != nil {
					if catch(perr) {
						continue
					}
					return value.Undefined, perr
				}
				k = p
			}
			vm.setReg(frame, a, k)
		case bytecode.OpSetFnName:
			// Named Evaluation for a computed key: set the anonymous function/class R[A]'s .name from the property
			// key R[B] (a symbol gives "[desc]"/""; else its string), with a get/set prefix per C.
			if fn := vm.getReg(frame, a); fn.IsObjectLike() {
				name := vm.funcNameFromKey(vm.getReg(frame, b))
				switch c {
				case 1:
					name = "get " + name
				case 2:
					name = "set " + name
				}
				if err := vm.setFuncName(fn.Ref(), name); err != nil {
					return value.Undefined, err
				}
			}
		case bytecode.OpNeg:
			if v := vm.getReg(frame, b); v.IsNumber() { // inline the number fast path: skip the toNumeric call
				vm.setReg(frame, a, value.Number(-v.Number()))
				break
			}
			// Unary minus is ToNumeric first (so an object that ToPrimitives to a BigInt negates as one), then
			// dispatch on the resulting numeric type.
			nv, err := vm.toNumeric(vm.getReg(frame, b))
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			if nv.IsBigInt() {
				res, nerr := vm.bigIntNeg(nv)
				if nerr != nil {
					if catch(nerr) {
						continue
					}
					return value.Undefined, nerr
				}
				vm.setReg(frame, a, res)
			} else {
				vm.setReg(frame, a, value.Number(-nv.Number()))
			}
		case bytecode.OpAdd:
			bv, cv := vm.getReg(frame, b), vm.getReg(frame, c)
			if bv.IsNumber() && cv.IsNumber() { // inline: skip the jsAdd call + ToPrimitive on the hot number path
				vm.setReg(frame, a, value.Number(bv.Number()+cv.Number()))
				break
			}
			res, err := vm.jsAdd(bv, cv)
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, res)
		case bytecode.OpSub, bytecode.OpMul, bytecode.OpDiv, bytecode.OpMod, bytecode.OpPow:
			// Number arithmetic, or BigInt when either operand is one (mixed BigInt/Number throws).
			bv, cv := vm.getReg(frame, b), vm.getReg(frame, c)
			if bv.IsNumber() && cv.IsNumber() { // inline the number fast path: no numericBinop call per op
				x, y := bv.Number(), cv.Number()
				var r float64
				switch op {
				case bytecode.OpSub:
					r = x - y
				case bytecode.OpMul:
					r = x * y
				case bytecode.OpDiv:
					r = x / y
				case bytecode.OpMod:
					r = value.Mod(x, y)
				default: // OpPow
					r = vm.pow(x, y)
				}
				vm.setReg(frame, a, value.Number(r))
				break
			}
			res, err := vm.numericBinop(op, bv, cv)
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, res)
		case bytecode.OpNot:
			vm.setReg(frame, a, value.Bool(!vm.toBoolean(vm.getReg(frame, b))))
		case bytecode.OpBitNot:
			if v := vm.getReg(frame, b); v.IsNumber() { // inline the number fast path: skip the toNumeric call
				vm.setReg(frame, a, value.Number(float64(^value.ToInt32(v.Number()))))
				break
			}
			// ~ is ToNumeric first (an object that ToPrimitives to a BigInt is complemented as one).
			nv, err := vm.toNumeric(vm.getReg(frame, b))
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			if nv.IsBigInt() {
				res, nerr := vm.bigIntNot(nv)
				if nerr != nil {
					if catch(nerr) {
						continue
					}
					return value.Undefined, nerr
				}
				vm.setReg(frame, a, res)
			} else {
				vm.setReg(frame, a, value.Number(float64(^vm.toInt32(nv))))
			}
		case bytecode.OpToNum:
			if v := vm.getReg(frame, b); v.IsBigInt() { // unary + on a BigInt throws (no implicit ToNumber)
				terr := vm.throwType("Cannot convert a BigInt value to a number")
				if catch(terr) {
					continue
				}
				return value.Undefined, terr
			} else {
				n, err := vm.toNumberErr(v) // ToPrimitive(number): user valueOf/@@toPrimitive
				if err != nil {
					if catch(err) {
						continue
					}
					return value.Undefined, err
				}
				vm.setReg(frame, a, value.Number(n))
			}
		case bytecode.OpToNumeric:
			nv, err := vm.toNumeric(vm.getReg(frame, b))
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, nv)
		case bytecode.OpInc:
			nv, err := vm.incDec(vm.getReg(frame, b), c != 0)
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, nv)
		case bytecode.OpTypeof:
			tv, err := vm.typeOf(vm.getReg(frame, b))
			if err != nil {
				return value.Undefined, err
			}
			vm.setReg(frame, a, tv)
		case bytecode.OpTypeofIs:
			// typeof R[b] === Strings[c] as an integer KIND test: no type-name string is built and no string
			// compare runs. TypeofNameForKind is the single source of truth behind vm.typeOf, so it equals the
			// target literal iff typeof matches (a non-typeof-name literal never does). Pure/total, cannot throw.
			got := value.TypeofNameForKind(uint64(vm.kindBit(vm.getReg(frame, b))))
			vm.setReg(frame, a, value.Bool(got == vm.art.Strings[c]))
		case bytecode.OpNullishTest:
			// R[b] === null / === undefined / == null / == undefined as a KIND test: no null/undefined operand is
			// materialized and no equality service runs. C is an immediate kind-bitmask (bit k set iff kind k
			// satisfies the comparison): `=== null` is {KindNull}, `=== undefined` {KindUndefined}, loose
			// `== null`/`== undefined` {KindNull, KindUndefined}. Cannot throw.
			vm.setReg(frame, a, value.Bool((uint(1)<<vm.kindBit(vm.getReg(frame, b)))&uint(c) != 0))
		case bytecode.OpBitAnd, bytecode.OpBitOr, bytecode.OpBitXor, bytecode.OpShl, bytecode.OpShr:
			bv, cv := vm.getReg(frame, b), vm.getReg(frame, c)
			if bv.IsNumber() && cv.IsNumber() { // inline the number fast path: skip bitBinop's ToPrimitive/BigInt dispatch
				x, y := value.ToInt32(bv.Number()), value.ToInt32(cv.Number())
				var r int32
				switch op {
				case bytecode.OpBitAnd:
					r = x & y
				case bytecode.OpBitOr:
					r = x | y
				case bytecode.OpBitXor:
					r = x ^ y
				case bytecode.OpShl:
					r = x << (uint32(y) & 31)
				default: // OpShr
					r = x >> (uint32(y) & 31)
				}
				vm.setReg(frame, a, value.Number(float64(r)))
				break
			}
			res, err := vm.bitBinop(op, bv, cv)
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, res)
		case bytecode.OpUShr:
			if bv, cv := vm.getReg(frame, b), vm.getReg(frame, c); bv.IsNumber() && cv.IsNumber() {
				vm.setReg(frame, a, value.Number(float64(value.ToUint32(bv.Number())>>(value.ToUint32(cv.Number())&31))))
				break
			}
			// ToNumeric BOTH operands first (in order), THEN reject BigInt: >>> is undefined for BigInt, so an
			// object that ToPrimitives to a BigInt is a TypeError too (not a ToNumber NaN).
			lnum, lerr := vm.toNumeric(vm.getReg(frame, b))
			if lerr != nil {
				if catch(lerr) {
					continue
				}
				return value.Undefined, lerr
			}
			rnum, rerr := vm.toNumeric(vm.getReg(frame, c))
			if rerr != nil {
				if catch(rerr) {
					continue
				}
				return value.Undefined, rerr
			}
			if lnum.IsBigInt() || rnum.IsBigInt() { // BigInts have no unsigned right shift
				terr := vm.throwType("BigInts have no unsigned right shift, use >> instead")
				if catch(terr) {
					continue
				}
				return value.Undefined, terr
			}
			vm.setReg(frame, a, value.Number(float64(vm.toUint32(lnum)>>(vm.toUint32(rnum)&31))))
		case bytecode.OpEq, bytecode.OpNeq:
			bv, cv := vm.getReg(frame, b), vm.getReg(frame, c)
			if bv.IsNumber() && cv.IsNumber() { // inline the number fast path: skip the abstractEquals call
				vm.setReg(frame, a, value.Bool((bv.Number() == cv.Number()) == (op == bytecode.OpEq)))
				break
			}
			eq, err := vm.abstractEquals(bv, cv)
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, value.Bool(eq == (op == bytecode.OpEq)))
		case bytecode.OpStrictEq:
			vm.setReg(frame, a, value.Bool(vm.strictEquals(vm.getReg(frame, b), vm.getReg(frame, c))))
		case bytecode.OpStrictNeq:
			vm.setReg(frame, a, value.Bool(!vm.strictEquals(vm.getReg(frame, b), vm.getReg(frame, c))))
		case bytecode.OpLt, bytecode.OpLte, bytecode.OpGt, bytecode.OpGte:
			rel, err := vm.relational(op, vm.getReg(frame, b), vm.getReg(frame, c))
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, a, value.Bool(rel))
		case bytecode.OpJump:
			// Targets are relative to the function entry, so they stay function-local even when this function
			// sits far into the shared Code blob. bytecode.TargetAt reassembles one from the instruction just
			// consumed (pc was already advanced past it); operand A alone is only its low half.
			t := entry + bytecode.TargetAt(code, pc-bytecode.InstrSize)
			if t < pc && vm.jit && (step == nil || frame != stopFrame) && vm.backEdgeHot(curFunc) {
				pc = t
				goto osr
			}
			pc = t
		case bytecode.OpJumpIfTrue:
			if vm.toBoolean(vm.getReg(frame, b)) {
				t := entry + bytecode.TargetAt(code, pc-bytecode.InstrSize)
				if t < pc && vm.jit && (step == nil || frame != stopFrame) && vm.backEdgeHot(curFunc) {
					pc = t
					goto osr
				}
				pc = t
			}
		case bytecode.OpJumpIfFalse:
			if !vm.toBoolean(vm.getReg(frame, b)) {
				t := entry + bytecode.TargetAt(code, pc-bytecode.InstrSize)
				if t < pc && vm.jit && (step == nil || frame != stopFrame) && vm.backEdgeHot(curFunc) {
					pc = t
					goto osr
				}
				pc = t
			}
		case bytecode.OpJumpIfNotNullish:
			// `??` keeps its left operand (jumps over the right) unless that operand is null or undefined.
			v := vm.getReg(frame, b)
			if v.Kind != value.KindNull && v.Kind != value.KindUndefined {
				pc = entry + bytecode.TargetAt(code, pc-bytecode.InstrSize)
			}
		case bytecode.OpJumpIfStrictEq, bytecode.OpJumpIfStrictNeq:
			if vm.strictEquals(vm.getReg(frame, b), vm.getReg(frame, c)) == (op == bytecode.OpJumpIfStrictEq) {
				pc = entry + bytecode.TargetAt(code, pc-bytecode.InstrSize)
			}
		case bytecode.OpJumpIfNotLt, bytecode.OpJumpIfNotLte, bytecode.OpJumpIfNotGt, bytecode.OpJumpIfNotGte:
			// Fused relational + branch (the loop-test/if shape): one dispatch instead of OpLt+OpJumpIfFalse and no
			// bool temp. Same comparison semantics; jump when false.
			bv, cv := vm.getReg(frame, b), vm.getReg(frame, c)
			var cond bool
			if bv.IsNumber() && cv.IsNumber() { // inline the number fast path (the hot loop counter)
				x, y := bv.Number(), cv.Number()
				switch op {
				case bytecode.OpJumpIfNotLt:
					cond = x < y
				case bytecode.OpJumpIfNotLte:
					cond = x <= y
				case bytecode.OpJumpIfNotGt:
					cond = x > y
				default: // OpJumpIfNotGte
					cond = x >= y
				}
			} else {
				var err error
				cond, err = vm.relational(bytecode.FusedRelOp(op), bv, cv)
				if err != nil {
					if catch(err) {
						continue
					}
					return value.Undefined, err
				}
			}
			if !cond {
				t := entry + bytecode.TargetAt(code, pc-bytecode.InstrSize)
				if t < pc && vm.jit && (step == nil || frame != stopFrame) && vm.backEdgeHot(curFunc) {
					pc = t
					goto osr
				}
				pc = t
			}
		case bytecode.OpPushHandler:
			// Install a try handler: a throw while it is active transfers to the block the target names
			// (entry-relative). C=0 a catch (binds the thrown value into R[B]); C=1 a finally. The handler record
			// stores a BYTE offset, which is what catchThrow adds to fn.Entry.
			blockPC := uint32(bytecode.TargetAt(code, pc-bytecode.InstrSize))
			if err := vm.pushHandler(frame, vm.fnRef(vm.curMid, uint32(curFunc)), blockPC, uint32(b), c == 1); err != nil {
				return value.Undefined, err // growing the handler stack failed (out of memory)
			}
		case bytecode.OpPopHandler:
			vm.popHandler() // the try completed normally
		case bytecode.OpThrow:
			// A throw is delivered to the innermost active try handler (a synchronous unwind of the in-mem call
			// stack); with no handler it propagates out of Run.
			te := &ThrownError{Value: vm.getReg(frame, a)}
			if catch(te) {
				continue
			}
			return value.Undefined, te
		case bytecode.OpReturn:
			ret := vm.getReg(frame, a)
			// A return inside a try exits without OpPopHandler; pop this frame's handlers as we leave them. A
			// FINALLY handler intercepts: the finally block must run before the return completes, so route to it
			// with a return completion (it re-raises at its end, which may re-intercept an outer finally); a plain
			// catch handler is just discarded.
			if hRef, npc, ok := vm.returnThroughFinally(frame, ret); ok {
				if m := int(vm.fnRefMid(uint32(hRef))); m != vm.curMid { // a finally normally shares the module
					vm.useModule(m)
					code = vm.art.Code
				}
				curFunc = int(vm.fnRefIdx(uint32(hRef)))
				hf := vm.art.Funcs[curFunc]
				entry = int(hf.Entry)
				end = entry + int(hf.Length)
				pc = npc
				continue
			}
			if frame == stopFrame {
				vm.noteGenExit(frame, uint32(pc))
				return ret, nil // this invocation's root returns to Go; its deferred PopFrame unwinds
			}
			// Pop back to the caller recorded in this frame, deliver the result to its dst. retFunc is the caller's
			// PACKED func ref, so switch module if the caller lives in another unit.
			caller, retFunc, retPC, dst := vm.readCallRecord(frame, vm.art.Funcs[curFunc].NumRegs)
			vm.popCalleeRealm(frame) // 10.2.1: calleeContext is popped, the caller's realm is running again
			vm.mem.PopFrame(frame)
			frame = caller
			if m := int(vm.fnRefMid(retFunc)); m != vm.curMid {
				vm.useModule(m)
				code = vm.art.Code
			}
			curFunc = int(vm.fnRefIdx(retFunc))
			pc = int(retPC)
			callerFn := vm.art.Funcs[curFunc]
			entry = int(callerFn.Entry)
			end = entry + int(callerFn.Length)
			vm.setReg(frame, dst, ret)
			vm.activeFrame, vm.activeFunc = frame, retFunc // returned to the caller frame (.caller)
			vm.dispFrame, vm.dispPC = frame, -1
		default:
			return value.Undefined, fmt.Errorf("%w: %s at pc %d", ErrUnknownOpcode, op, pc-bytecode.InstrSize)
		}
		continue
	osr:
		// A hot loop's back edge (WithJIT): the activation moves onto baseline code at the loop's target
		// and comes back having returned or thrown, which leaves its frame as OpReturn does.
		if res, ran, err := vm.osrEnter(frame, curFunc, (pc-entry)/bytecode.InstrSize); ran {
			if frame == stopFrame {
				if err != nil {
					return value.Undefined, err
				}
				return res, nil
			}
			caller, retFunc, retPC, dst := vm.readCallRecord(frame, vm.art.Funcs[curFunc].NumRegs)
			vm.popCalleeRealm(frame)
			vm.mem.PopFrame(frame)
			frame = caller
			if m := int(vm.fnRefMid(retFunc)); m != vm.curMid {
				vm.useModule(m)
				code = vm.art.Code
			}
			curFunc = int(vm.fnRefIdx(retFunc))
			pc = int(retPC)
			callerFn := vm.art.Funcs[curFunc]
			entry = int(callerFn.Entry)
			end = entry + int(callerFn.Length)
			vm.activeFrame, vm.activeFunc = frame, retFunc
			vm.dispFrame, vm.dispPC = frame, -1
			if err != nil {
				if catch(err) {
					continue
				}
				return value.Undefined, err
			}
			vm.setReg(frame, dst, res)
		}
	}
	if step != nil && frame == stopFrame {
		*step = pc - entry
		return value.Undefined, nil
	}
	return value.Undefined, ErrNoReturn
}

// stopNativeDirectCalls raises FnTabFlagNoDirect on every ALREADY-PUBLISHED fn-table entry. Entries
// filled later pick the flag up from fillNativeTabEntry's realmsByGlobal test; this covers the ones a
// warm program published before its first CreateRealm.
//
// The bound is the TABLE's own entry count, published in HdrFnTable's high half, NOT len(vm.nat.Progs): an
// eval unit loaded later grows that slice without resizing the table, so walking vcode would write past
// the cell.
func (vm *VM) stopNativeDirectCalls() { vm.nat.StopAllDirect() }

// ZZPoisonOutArea, set only by tests, fills the stack past the top frame with a pattern at every exit
// the driver handles, once what the exit passed there is read: a register kept there (docs/66 §3,
// scratch) that an exit outlives then reads the pattern.
var ZZPoisonOutArea bool

func (vm *VM) poisonOutArea() {
	if !ZZPoisonOutArea {
		return
	}
	sp := vm.mem.OutSlot(0) - mem.FrameHeaderSize
	for off := mem.Ref(0); off < mem.OutReserve; off += 8 {
		vm.mem.WriteUint64(sp+off, 0xA5A5A5A5A5A5A5A5)
	}
}

// ZZYieldExitHook (test-only) is called at every loop yield exit.
var ZZYieldExitHook func()
