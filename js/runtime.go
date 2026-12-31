// Package js is the public embedding API of warp for JavaScript: a thin facade over internal/js/runtime for hosts that
// live outside this module (the Node.js compatibility layer in nodejs/ is the first).
//
// In brief: New makes a Runtime (the JIT where the platform has one, WithMemoryLimit for the heap cap,
// WithTimeout for a wall-clock bound on every call into JS); RunString/RunScript run code, or Compile once and
// RunProgram in many Runtimes; Set/ToValue bring Go values and functions in by reflection, and
// Export/ExportTo take JS values out into plain or typed Go values; Call and NewFunction cross in
// either direction. The generic forms skip reflection where the types allow: Fn0..Fn3 (and Fn1E..
// Fn3E) expose a typed Go function, ExportAs[T] and CallAs[R] return typed results. Conversion plans
// are built once per Go type and cached. Interrupt (from any goroutine), WithTimeout and RunContext stop runaway code on
// every tier with an error no script can catch (ErrInterrupted, ErrTimeout), and the Runtime stays
// usable afterwards.
//
// A Runtime owns one VM. It is not safe for concurrent use: every method, and every method of a Value
// it produced, must be called from one goroutine at a time (an event loop serializes this).
//
// Everything here is a name for a mechanism the VM already has. Scripts run through jsruntime.EvalScript,
// host functions are jsruntime.DefineHostFunc, property access is jsruntime.GetProperty/SetProperty, the job queue
// is jsruntime.RunJobs. The operations the VM exposes no Go entry for (construct, defineProperty, symbols,
// promises, iteration) go through a small JS helper object compiled once per Runtime, so they have
// exactly the engine's semantics rather than a Go re-implementation of them.
//
// Garbage collection. The arena collector only knows about roots it can see, and a Go variable is not
// one. Every Value that references the heap therefore holds a pin: a slot in a JS array the helper
// object roots, released once the Go collector finds the Value unreachable from Go (its pin's weak
// pointer goes nil).
// A Value is thus safe to keep across calls, timers and event-loop turns, like a goja.Value.
//
// A scoped host function (NewScopedFunction) is the exception, V8's HandleScope: the Values its body
// is given and makes are its locals, rooted on a stack the call pops when it returns, with no pin and
// no Go allocation. A local kept past the call must be made a pinned Value first (Value.Keep); using
// one after its call returned panics instead of reading what the collector may have reclaimed.
package js

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
	"weak"

	"github.com/samyfodil/warp/hostmod"
	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/bytecode"
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/unitcache"
	"github.com/samyfodil/warp/internal/value"
)

// Runtime is one JS realm with its own heap.
type Runtime struct {
	// The weak root slots Globals made weak (global.go), and the Globals Go dropped: a queue of its
	// own, as a pending cleanup's argument is a root and must not reach the Runtime.
	freeWeak       []int
	nextWeak       int
	globalReleased *globalReleases
	compileCaches  []*unitcache.Dir // WithCompileCache's and SetCompileCache's stores, flushed by Close
	unitCache      *unitcache.Dir   // WithCompileCache's
	onGC           func(start bool) // OnGC's
	gcCallbacks    []*gcCallback    // AddGCCallback's
	vm             *jsruntime.VM
	memBytes       int // WithMemoryLimit's cap

	privKeys []privKey // each Private's interned key and entry index hint, by its id (privateKey)

	freeSlots []int
	nextSlot  int
	// batches are the pin batches not yet released; cur is the one new pins go to (nil to start one),
	// and curRec its record.
	batches []*batchRecord
	cur     *pinGroup
	curRec  *batchRecord
	// goCycle goes nil when a Go collection has run since the pins were last swept; goCycleDone is set
	// by the cleanup that collection runs, so a sweep before it reads one flag (nil: no mark yet).
	goCycle     weak.Pointer[cycleMark]
	goCycleDone *atomic.Bool
	// pinsAtGoGC is the live pin count when releasePins last ran the Go collector.
	pinsAtGoGC int
	// snapshotFile writes the heap snapshot the gc extension asks for (SetHeapSnapshotFile).
	snapshotFile func(name string)

	depth   int      // host functions currently on the Go stack
	scripts []string // names of the scripts being run, innermost last
	// bodies says what the Go now running is: a host function's body, which holds only pinned Values
	// or its locals, or other Go (see enterJS).
	bodies []body
	// localRecs are the records the local Values hold, by index on the VM's local stack, made once
	// and reused (each new under ZZStrictLocals); args backs the scoped calls' Arguments, a stack.
	localRecs []*pin
	args      []Value
	rawBuf    []value.Value // rawArgs' stack

	data     map[dataKey]any
	dataHot  [32]dataEntry // Data's cache of data, by the key's type
	hostData []any         // SetHostData's data, by the object's engine slot
	closed   bool
	// newWasmMemory is the embedder's WebAssembly.Memory over a shared buffer (SetWasmMemoryMaker).
	newWasmMemory func(buffer Value, maximumPages int32, memory64 bool) (Value, error)

	postMu sync.Mutex
	posted []func() error // Post, run on the VM goroutine
	wake   chan struct{}
	postTo func(func() error) // WithPost

	manualJobs bool // WithManualJobs: leave() does not drain the job queue
	native     bool // not WithInterpreterOnly
	memCap     int  // WithMemoryLimit

	modHost      *ModuleHost                    // SetModuleHost
	modGen       int                            // SetModuleHost calls, which empty every realm's moduleMemo
	modCompiled  map[string]compiledModule      // module key → what its last Load compiled to
	synth        map[string]*syntheticDef       // DefineModule, by specifier
	synthRecords map[*bytecode.Artifact]*Module // NewSyntheticModule, by artifact
	records      map[string]*Module             // module records, by key
	recordSeq    int
	recordMeta   func(*Module, Value) error // SetImportMeta
	hostmods     *hostBinding               // SetHostModules

	timeout  time.Duration     // WithTimeout / SetTimeout: the bound on each outermost Go→JS call
	ctx      context.Context   // RunContext's context while it runs, else nil
	bounds   []context.Context // the contexts of the RunContext calls made from host functions, innermost last
	stopCtx  func() bool       // disarms ctx's interrupt hook for the call in progress
	deadline time.Time         // the deadline armed for the call in progress (zero: none)
	awaitDL  time.Time         // Await's deadline while it runs: it bounds every outermost call made meanwhile
	ctxHook  func()            // ctx's interrupt hook: it interrupts the VM, then counts itself in ctxFired
	ctxFired atomic.Uint32     // hook runs finished; ctxSeen is its value when the hook was armed
	ctxSeen  uint32

	interrupts     atomic.Uint64 // Interrupt calls; interruptsSeen is their count as of the last outermost call's end
	interruptsSeen uint64

	faultErr  *EngineError      // set once native code faulted, or by Close: the Runtime refuses all further work
	faultOn   bool              // panic-on-fault is armed by the outermost call in progress
	faultPrev bool              // the goroutine's setting before it was armed
	outer     jsruntime.GoEntry // what the outermost call in progress found (armFault)

	builders []*StringBuilder // BuildString's builders, one per nesting depth
	building int              // the builders in use
}

// zzCtxHookDelay delays RunContext's interrupt hook (tests: it widens the window in which the hook
// races the call's other limits).
var zzCtxHookDelay time.Duration

type config struct {
	memBytes   int
	stackBytes int // 0: memBytes/2048
	interpOnly bool
	jit        bool   // WithJIT
	perfMap    bool   // WithPerfMap
	perfBasic  bool   // WithPerfBasicProf
	perfDir    string // WithPerfBasicProf
	census     bool   // WithHandoffCensus
	tier2      string // WithTier2
	shapes     bool   // WithShapes
	noShapes   bool   // WithoutShapes
	gen        bool   // WithGenerational
	inc        bool   // WithIncrementalMarking
	manualJobs bool
	postTo     func(func() error)
	taskRunner func(func() error, time.Duration) // WithTaskRunner
	timeout    time.Duration
	host       *hostos.Host
	hostmods   *hostmod.Registry
	disabled   Feature
	zzVMOpts   []jsruntime.Option // tests: extra VM options

	stackTraceLimit *int                               // WithStackTraceLimit
	exposeGC        string                             // WithExposeGC
	deferExt        bool                               // WithDeferredExtensions
	scriptSource    func(script string) (string, bool) // WithScriptSource
	data            map[dataKey]any

	compileCache    bool
	compileCacheDir string
}

// Option configures New.
type Option func(*config)

// Feature is a language feature a Runtime can be made without, as V8 leaves one out behind its flag
// (see the constants for which flag each is).
type Feature = jsruntime.Feature

// The features WithoutFeatures can leave out.
const (
	FeatureTemporal                   = jsruntime.FeatureTemporal
	FeatureShadowRealm                = jsruntime.FeatureShadowRealm
	FeatureExplicitResourceManagement = jsruntime.FeatureExplicitResourceManagement
	FeatureFloat16Array               = jsruntime.FeatureFloat16Array
	FeatureErrorIsError               = jsruntime.FeatureErrorIsError
	FeatureAtomicsPause               = jsruntime.FeatureAtomicsPause
	FeatureIteratorSequencing         = jsruntime.FeatureIteratorSequencing
	FeatureJointIteration             = jsruntime.FeatureJointIteration
	FeatureMathSumPrecise             = jsruntime.FeatureMathSumPrecise
	FeaturePromiseAllKeyed            = jsruntime.FeaturePromiseAllKeyed
	FeatureRegExpEscape               = jsruntime.FeatureRegExpEscape
	FeatureUint8ArrayBase64           = jsruntime.FeatureUint8ArrayBase64
	FeatureImmutableArrayBuffer       = jsruntime.FeatureImmutableArrayBuffer
	FeatureUpsert                     = jsruntime.FeatureUpsert
	FeatureIntlLocaleInfoFunctions    = jsruntime.FeatureIntlLocaleInfoFunctions
	FeatureIntlLocaleVariants         = jsruntime.FeatureIntlLocaleVariants
	FeatureErrorStackAccessor         = jsruntime.FeatureErrorStackAccessor
	FeatureStdMathPow                 = jsruntime.FeatureStdMathPow
	FeatureIteratorHelpers            = jsruntime.FeatureIteratorHelpers
	FeatureSetMethods                 = jsruntime.FeatureSetMethods
	FeaturePromiseTry                 = jsruntime.FeaturePromiseTry
	FeatureIntlDurationFormat         = jsruntime.FeatureIntlDurationFormat
	FeatureImportAttributes           = jsruntime.FeatureImportAttributes
	FeatureRegExpModifiers            = jsruntime.FeatureRegExpModifiers
	FeatureRegExpDuplicateNamedGroups = jsruntime.FeatureRegExpDuplicateNamedGroups
	FeatureSourcePhaseImports         = jsruntime.FeatureSourcePhaseImports
	FeatureImportDefer                = jsruntime.FeatureImportDefer
	FeatureFunctionNames              = jsruntime.FeatureFunctionNames
)

// WithoutFeatures makes a Runtime without the features f names: their builtins are not there and
// their syntax is a syntax error, as in an engine that predates them. A later WithoutFeatures
// replaces an earlier one, as a flag's last value is its value: a Worker's options, after the ones
// its parent was made with, give it the features of the parent's flags now.
func WithoutFeatures(f Feature) Option { return func(c *config) { c.disabled = f } }

// WithStackTraceLimit makes n the Error.stackTraceLimit every realm starts with (default 10), as
// V8's --stack-trace-limit does.
func WithStackTraceLimit(n int) Option { return func(c *config) { c.stackTraceLimit = &n } }

// WithExposeGC installs V8's gc extension in every realm as the global name ("" for none), as V8's
// --expose-gc ("gc") and --expose-gc-as do: a function that collects at once with no argument, and
// as its options object says otherwise (type "minor", "major" or "major-snapshot", execution "sync"
// or "async", flavor "regular" or "last-resort", and the snapshot's filename). A snapshot is written
// through the host's file system (WithHost), unless SetHeapSnapshotFile says otherwise.
func WithExposeGC(name string) Option { return func(c *config) { c.exposeGC = name } }

// WithScriptSource gives the Runtime the source of the scripts its InFrame sites name, the library a
// host writes in Go in place of JS: source(script) is the script's text, false for one the host has
// none of. A throw from a host function then has the line of its frame's site as its place, which an
// uncaught exception's report shows, as V8 places a throw in the script of the innermost frame.
func WithScriptSource(source func(script string) (string, bool)) Option {
	return func(c *config) { c.scriptSource = source }
}

// SetExposeGC is WithExposeGC for the realms made from now on, as setting V8's --expose-gc while it
// runs is: a realm made before keeps what it has.
func (r *Runtime) SetExposeGC(name string) { r.vm.SetExposeGC(name) }

// WithDeferredExtensions has the Runtime's extensions (WithExposeGC) wait for InstallExtensions in
// its first realm, as V8 installs them in a context it deserializes from a snapshot after the
// globals the snapshot holds: for an embedder that makes those globals once the Runtime is made.
func WithDeferredExtensions() Option { return func(c *config) { c.deferExt = true } }

// InstallExtensions installs the extensions WithDeferredExtensions held back.
func (r *Runtime) InstallExtensions() error { return r.vm.InstallExtensions() }

// SetStackTraceLimit is WithStackTraceLimit for the realms made from now on.
func (r *Runtime) SetStackTraceLimit(n int) { r.vm.SetStackTraceLimit(n) }

// SetWithoutFeatures makes f the features the realms made and the code parsed from now on are
// without, in place of WithoutFeatures's: a realm made before keeps what it has.
func (r *Runtime) SetWithoutFeatures(f Feature) { r.vm.SetWithoutFeatures(f) }

// SetHeapSnapshotFile sets what writes the heap snapshot the gc extension's major-snapshot
// collection asks for to the file name (nil: none is written).
func (r *Runtime) SetHeapSnapshotFile(write func(name string)) { r.snapshotFile = write }

// forcedGC runs before a collection the gc extension asks for: the pins of the Values Go dropped
// are released first, as V8's forced collections run the embedder's weak callbacks.
func (r *Runtime) forcedGC() {
	if r.faultErr == nil {
		r.releaseDropped()
	}
}

func (r *Runtime) gcSnapshot(name string) {
	if r.snapshotFile != nil && r.faultErr == nil {
		r.snapshotFile(name)
	}
}

// hostSnapshotFile writes a heap snapshot to the file name of h's file system, a relative name
// against its working directory. A failure writes none, as V8's gc extension treats none as fatal.
func (r *Runtime) hostSnapshotFile(h *hostos.Host) func(string) {
	return func(name string) {
		if !filepath.IsAbs(name) {
			wd, err := h.Proc.Getwd()
			if err != nil {
				return
			}
			name = filepath.Join(wd, name)
		}
		f, err := h.FS.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666)
		if err != nil {
			return
		}
		r.WriteHeapSnapshot(f, true)
		f.Close()
	}
}

// WithMemoryLimit sets the arena cap in bytes (default 256 MiB, at most 4 GiB). The call-stack budget
// scales with it, in the ratio the warp CLI and the conformance runner use.
func WithMemoryLimit(bytes int) Option { return func(c *config) { c.memBytes = bytes } }

// WithStackLimit sets the call-stack budget in bytes, which by default is 1/2048 of the arena (128 KiB
// of the default 256 MiB, the warp CLI's ratio). The budget is part of the arena, so it must leave
// room for the heap. An embedder that runs deeply nested library code (node's lib) sets a larger
// one, as V8's ~1 MB stack is larger than the CLI's.
func WithStackLimit(bytes int) Option { return func(c *config) { c.stackBytes = bytes } }

// WithInterpreterOnly keeps all code on the bytecode tier. Without it a Runtime runs baseline machine
// code where the platform has a backend (NativeSupported), linked ahead of time: every function of a
// unit as the unit first runs.
func WithInterpreterOnly() Option { return func(c *config) { c.interpOnly = true } }

// WithJIT links baseline machine code only for hot functions, those called or looping often, and
// runs the rest on the bytecode tier.
func WithJIT() Option { return func(c *config) { c.jit = true } }

// WithPerfMap has the runtime name the machine code it installs for Linux perf: /tmp/perf-PID.map
// (start, size, function name), with each function's opcode counts in /tmp/perf-PID.ops, made on the
// host WithHost gives, for its process.
func WithPerfMap() Option { return func(c *config) { c.perfMap = true } }

// WithPerfBasicProf has the runtime name the machine code it installs for Linux perf as V8's
// --perf-basic-prof does: in perf-PID.map alone, in dir (V8's --perf-basic-prof-path, /tmp unless
// set), on the host WithHost gives, for its process, each function's code named as V8 names it,
// "JS:^fib /app/a.js:1:13". New makes the map, which the runtimes of the process share, the first
// one's: it fails with ErrPerfMap when the map cannot be made. It takes the place of WithPerfMap.
func WithPerfBasicProf(dir string) Option {
	return func(c *config) { c.perfBasic, c.perfDir = true, dir }
}

// ErrPerfMap matches the error of New for a perf map WithPerfBasicProf's that cannot be made.
var ErrPerfMap = errors.New("js: the perf map cannot be made")

// WithHandoffCensus has the runtime count the instructions machine code hands to Go (HandoffCensus),
// at a cost to every handoff.
func WithHandoffCensus() Option { return func(c *config) { c.census = true } }

// HandoffCensus is what WithHandoffCensus counted: machine code's handoffs by op, a call's or a
// construct's by its callee. Nil without the option.
func (r *Runtime) HandoffCensus() map[string]int { return r.vm.HandoffCensus() }

// WithTier2 runs a second tier for hot functions (docs/74) with the compiler registered as name: a
// function that gets hot compiles again in the background and its calls and loops move onto the new
// code. Off by default. "relink" links the baseline code again, a check of the machinery.
func WithTier2(name string) Option { return func(c *config) { c.tier2 = name } }

// Tier2Stats counts what the second tier did: functions that got warm, went hot, got their tier-2
// code or kept their baseline code, and calls and loops moved onto tier-2 code.
type Tier2Stats = jsruntime.Tier2Stats

// Tier2Stats reports what the second tier did; ok is false when the runtime runs none (WithTier2).
func (r *Runtime) Tier2Stats() (s Tier2Stats, ok bool) { return r.vm.Tier2Stats() }

// WithShapes gives plain objects hidden classes (docs/45), which property sites test with one
// compare. On by default.
func WithShapes() Option { return func(c *config) { c.shapes = true } }

// WithoutShapes leaves plain objects without hidden classes.
func WithoutShapes() Option { return func(c *config) { c.noShapes = true } }

// WithGenerational sets whether garbage is collected by generations (docs/82), as V8 collects it,
// on by default: most collections are minor ones, which mark from the roots and the old objects
// stored into since the last collection and sweep only what was allocated since, so their cost
// follows the allocation, not the heap. Off, every collection is a full one.
func WithGenerational(on bool) Option { return func(c *config) { c.gen = on } }

// WithIncrementalMarking sets whether a full collection marks the live objects in steps between
// the program's own and sweeps lazily, leaving it a pause of a rescan (docs/83), as V8's does, on by
// default. Off, it marks and sweeps in one pause.
func WithIncrementalMarking(on bool) Option { return func(c *config) { c.inc = on } }

// ZZEagerCollection makes the Runtimes made from now on collect in one generation and one pause
// unless an option says otherwise (tests: the collector's other mode).
var ZZEagerCollection bool

// WithManualJobs leaves the promise job queue to the host: RunScript, Call and the other Go→JS
// entries no longer drain it on their way out, and no promise reaction runs until the host calls
// RunJobs. An event loop that interleaves a queue of its own with the job queue (Node runs its
// nextTick queue ahead of promise jobs) needs the drain as a step of its own.
func WithManualJobs() Option { return func(c *config) { c.manualJobs = true } }

// WithPost hands each function Post queues to post, for an event loop that runs them itself, on the
// Runtime's goroutine and outside any call into JS, and reports their errors. RunJobs and Await then
// run none.
func WithPost(post func(fn func() error)) Option { return func(c *config) { c.postTo = post } }

// WithTaskRunner gives the Runtime post, its foreground task runner, as V8's platform gives an
// isolate one: the host runs each task it posts on the Runtime's goroutine, outside any call into
// JS, delay after it is posted (0: as soon as it can), and reports its error. An Atomics.waitAsync
// is then settled as V8 settles one, by a task posted when an agent notifies it or by its timeout's
// delayed task, and no drain waits for an outstanding one. post is called from any goroutine.
func WithTaskRunner(post func(task func() error, delay time.Duration)) Option {
	return func(c *config) { c.taskRunner = post }
}

// WithTimeout bounds every outermost call from Go into JS (RunScript, Call, a module evaluation, the
// promise jobs drained after it, and each drain RunJobs makes) to d of wall-clock time. A call that runs past it fails with an
// error matching ErrTimeout, which JS cannot catch. SetTimeout changes it later.
func WithTimeout(d time.Duration) Option { return func(c *config) { c.timeout = d } }

// WithHost sets the host the program reaches the system through (docs/57): its local time zone, and
// for the Node.js layer everything else. Without it the host is hostos.None(), which grants nothing:
// an embedder that lets a program reach the system passes hostos.Real() or its own.
func WithHost(h *hostos.Host) Option { return func(c *config) { c.host = h } }

// WithHostModules makes each provided interface of reg an importable module (SetHostModules).
func WithHostModules(reg *hostmod.Registry) Option { return func(c *config) { c.hostmods = reg } }

// WithData sets the runtime's data for key (SetData) before anything runs, for what reads it while
// the runtime is being set up.
func WithData(key, v any) Option {
	return func(c *config) {
		if c.data == nil {
			c.data = map[dataKey]any{}
		}
		c.data[dataKeyOf(key)] = v
	}
}

// Host is the runtime's host (WithHost), which the Node.js layer reaches the system through.
func (r *Runtime) Host() *hostos.Host { return r.vm.Host() }

// New creates a Runtime with the ECMAScript builtins installed.
func New(opts ...Option) (*Runtime, error) {
	c := config{memBytes: 256 << 20, gen: !ZZEagerCollection, inc: !ZZEagerCollection}
	for _, o := range opts {
		o(&c)
	}
	var vmOpts []jsruntime.Option
	switch {
	case c.interpOnly:
	case c.jit:
		vmOpts = append(vmOpts, jsruntime.WithJIT())
	default:
		vmOpts = append(vmOpts, jsruntime.WithNative())
	}
	if c.perfMap || c.perfBasic {
		h := c.host
		if h == nil {
			h = hostos.None()
		}
		if c.perfBasic {
			if err := jsruntime.OpenPerfMap(h, c.perfDir); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrPerfMap, err)
			}
			vmOpts = append(vmOpts, jsruntime.WithPerfBasicProf(h))
		} else {
			vmOpts = append(vmOpts, jsruntime.WithPerfMap(h))
		}
	}
	if c.census {
		vmOpts = append(vmOpts, jsruntime.WithHandoffCensus())
	}
	if c.tier2 != "" {
		vmOpts = append(vmOpts, jsruntime.WithTier2(c.tier2))
	}
	if c.shapes {
		vmOpts = append(vmOpts, jsruntime.WithShapes())
	}
	if c.noShapes {
		vmOpts = append(vmOpts, jsruntime.WithoutShapes())
	}
	if c.gen {
		vmOpts = append(vmOpts, jsruntime.WithGenerational())
	}
	if c.inc {
		vmOpts = append(vmOpts, jsruntime.WithIncrementalMarking())
	}
	if c.host != nil {
		vmOpts = append(vmOpts, jsruntime.WithHost(c.host))
	}
	if c.disabled != 0 {
		vmOpts = append(vmOpts, jsruntime.WithoutFeatures(c.disabled))
	}
	if c.stackTraceLimit != nil {
		vmOpts = append(vmOpts, jsruntime.WithStackTraceLimit(*c.stackTraceLimit))
	}
	if c.exposeGC != "" {
		vmOpts = append(vmOpts, jsruntime.WithExposeGC(c.exposeGC))
	}
	if c.scriptSource != nil {
		vmOpts = append(vmOpts, jsruntime.WithScriptSource(c.scriptSource))
	}
	if c.deferExt {
		vmOpts = append(vmOpts, jsruntime.WithDeferredExtensions())
	}
	vmOpts = append(vmOpts, c.zzVMOpts...)
	// 256 MiB : 128 KiB stack is the CLI's ratio (cmd/warp).
	stack := c.memBytes / 2048
	if c.stackBytes != 0 {
		stack = c.stackBytes
	}
	if err := mem.CheckSizes(c.memBytes, stack); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConfig, err)
	}
	v := jsruntime.New(mem.New(c.memBytes, stack), vmOpts...)
	// Every script runs as a unit added to the VM (jsruntime.EvalScriptNamed); there is no main program.
	if err := v.InstallBuiltins(); err != nil {
		return nil, err
	}
	r := &Runtime{
		globalReleased: &globalReleases{},
		vm:             v,
		memBytes:       c.memBytes,
		data:           map[dataKey]any{},
		wake:           make(chan struct{}, 1),
	}
	for k, v := range c.data {
		r.data[k] = v
	}
	r.ctxHook = func() {
		if d := zzCtxHookDelay; d > 0 {
			time.Sleep(d)
		}
		r.vm.Interrupt()
		r.ctxFired.Add(1)
	}
	v.SetGCPrologue(r.releasePins)
	v.SetForcedGCHooks(r.forcedGC, r.gcSnapshot)
	if c.host != nil {
		r.snapshotFile = r.hostSnapshotFile(c.host)
	}
	v.SetFastPanic(r.fastPanicked)
	r.manualJobs = c.manualJobs
	r.postTo = c.postTo
	if c.taskRunner != nil {
		v.SetForegroundTaskRunner(c.taskRunner)
	}
	r.native = !c.interpOnly
	r.memCap = c.memBytes
	r.timeout = c.timeout
	v.EnableInterrupt()
	if c.compileCache {
		h := c.host
		if h == nil {
			h = hostos.Real()
		}
		d := unitcache.Open(h, c.compileCacheDir)
		r.compileCaches = append(r.compileCaches, d)
		r.unitCache = d
		v.SetUnitCache(d)
	}
	if c.hostmods != nil {
		if err := r.SetHostModules(c.hostmods); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// NativeSupported reports whether this build has a native backend (amd64 or arm64, the architectures
// internal/load has a code generator for). Elsewhere every Runtime runs bytecode.
func NativeSupported() bool {
	return runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64"
}

// Native reports whether this Runtime runs the native tier: the backend exists and WithInterpreterOnly
// was not given.
func (r *Runtime) Native() bool { return r.native && NativeSupported() }

// Close releases what the VM holds, its arena's memory included. Every later call on the Runtime, or on
// a Value it made, returns ErrClosed without running.
func (r *Runtime) Close() {
	if !r.closed {
		r.closed = true
		if r.hostmods != nil {
			r.hostmods.close()
		}
		r.vm.Close()
		r.FlushCompileCache()
		r.faultErr = &EngineError{ErrClosed}
	}
}

// ── values and pins ─────────────────────────────────────────────────────────────────────────────

// pin is what a pinned Value holds, one per Value: its slot is needed while Go can reach the pin. The
// pins made from one outermost JS run to the next (host calls, and Go's own code between runs) share a
// batch, pinBatch at a time, and one weak pointer to it: weak.Make's cost grows with the weak handles
// in a span, so one per batch keeps it off the path of every Value. A batch and its pins point at each
// other, so the batch is unreachable once Go holds none of its Values, and its slots are released
// together.
//
// A batch that outlives its run is kept by a Value Go kept, and must not keep the rest alive with it:
// Go keeps values whose release waits on the collection of an object a batch-mate pins (host data,
// released when the object is collected), a cycle no collection breaks. So a batch that survives
// splitBatchAfter sweeps after its run moved on is split: each pin gets a weak pointer of its own and
// the batch lets go of them, and each slot is released when Go drops its own Value, as V8 releases
// each Global on its own.
type pin struct {
	batch *pinGroup
	local int32 // a local Value's index on the local stack plus one, 0 for a pinned Value
}

// body is what the Go now running is, innermost on Runtime.bodies.
type body uint8

const (
	// goCode is Go the VM called mid-instruction, a typed host function's body, or JS Go called.
	goCode body = iota
	// pinnedBody is a host function's body: every Value it holds is pinned.
	pinnedBody
	// scopedBody is a scoped host function's body: the Values it makes are its locals.
	scopedBody
	// lentBody is a lent host function's body: the Values it makes are lent, rooted on the local
	// stack until it returns as a scoped body's locals are, with no record to check on each use.
	lentBody
	// handleScope is a HandleScope's Go: the Values it makes are its locals, as a scoped body's are.
	// It is no host call of its own: the body around it decides what calling JS or collecting may do.
	handleScope
)

// innerBody is the innermost body that is not a handle scope, and false when there is none.
func (r *Runtime) innerBody() (body, bool) {
	for i := len(r.bodies) - 1; i >= 0; i-- {
		if b := r.bodies[i]; b != handleScope {
			return b, true
		}
	}
	return goCode, false
}

// lentRec is every lent Value's record: Keep pins a lent Value, and nothing checks one.
var lentRec = &pin{local: -1}

// ZZStrictLocals gives every local Value a record of its own (tests): a local kept past its call
// then panics on its first use, even when its index was reused for the same value.
var ZZStrictLocals bool

// pinGroup is a batch's pins. They are inline: the group is then one allocation of a size class
// whose spans hold few objects, and weak.Make, whose cost grows with the weak handles in the object's
// span, stays cheap even while the groups of finished runs wait for the Go collector.
type pinGroup struct {
	pins [pinBatch]*pin
	n    int
}

// batchRecord is a batch's slots and its group, weakly: nil once the Go collector found every Value of
// the batch unreachable. A split batch has pins instead: its slots' pins, weakly, in step with slots.
type batchRecord struct {
	ref   weak.Pointer[pinGroup]
	slots []int
	pins  []weak.Pointer[pin]
	swept int // sweeps the batch survived after its run moved on to another
}

// splitBatchAfter is how many sweeps a batch survives, its run having moved on, before it is split: by
// then the Values still holding it are kept, not the locals of a host call that is about to return.
const splitBatchAfter = 2

const pinBatch = 32

// unpinned is the kinds of value that reference nothing on the heap, which a Value holds with no root.
const unpinned = 1<<value.KindNumber | 1<<value.KindSmi | 1<<value.KindBool | 1<<value.KindUndefined | 1<<value.KindNull

func needsPin(v value.Value) bool { return unpinned>>v.Kind&1 == 0 }

// plain is the kinds of value a Value holds as they are: a Smi becomes the Number it stands for.
const plain = unpinned &^ (1 << value.KindSmi)

// keepAlive keeps what roots v reachable to Go up to here: a raw value taken from v and held across
// JS, which may collect, stays rooted.
func (v Value) keepAlive() { runtime.KeepAlive(v.p) }

// wrap turns a raw engine value into a Value, rooting it when it references the heap: in a scoped
// host function's body it becomes one of the call's locals, elsewhere it is pinned, one of the VM's
// host roots until Go drops the Value.
func (r *Runtime) wrap(v value.Value) (Value, error) {
	if plain>>v.Kind&1 != 0 {
		return Value{r: r, v: v}, nil
	}
	return r.valueSlow(v), nil
}

// value is wrap of v, which cannot fail.
func (r *Runtime) value(v value.Value) Value {
	if plain>>v.Kind&1 != 0 {
		return Value{r: r, v: v}
	}
	return r.valueSlow(v)
}

// valueSlow is value of a Smi or of a value that references the heap.
func (r *Runtime) valueSlow(v value.Value) Value {
	if v.Kind == value.KindSmi {
		return Value{r: r, v: v.SmiToNumber()}
	}
	if n := len(r.bodies); n > 0 {
		switch r.bodies[n-1] {
		case scopedBody, handleScope:
			return r.local(v)
		case lentBody:
			r.vm.PushHostLocal(v)
			return Value{r: r, v: v, p: lentRec}
		}
	}
	return r.pinned(v)
}

// local makes v, which references the heap, a local of the innermost scoped host call.
func (r *Runtime) local(v value.Value) Value {
	i := r.vm.PushHostLocal(v)
	for len(r.localRecs) <= i {
		r.localRecs = append(r.localRecs, &pin{local: int32(len(r.localRecs)) + 1})
	}
	if ZZStrictLocals {
		r.localRecs[i] = &pin{local: int32(i) + 1}
	}
	return Value{r: r, v: v, p: r.localRecs[i]}
}

// errLocalEscaped is the panic of a local Value used after its scoped host call returned.
var errLocalEscaped = errors.New("js: a scoped host function's local Value used after the call returned (keep it with Value.Keep)")

// val is v's engine value, for an operation that reads what it references.
func (v Value) val() value.Value {
	if v.p != nil && v.p.local > 0 {
		v.r.checkLocal(v)
	}
	return v.v
}

// checkLocal panics unless the local v is still on the local stack.
func (r *Runtime) checkLocal(v Value) {
	if !r.liveLocal(v) {
		panic(errLocalEscaped)
	}
}

// Unscoped runs fn as Go outside the scoped host call running, if one is: the Values fn makes are
// pinned, so state built lazily inside a scoped call (a class made on first use, whose closures
// capture what it made) may keep them. Values fn is given keep what they are.
func (r *Runtime) Unscoped(fn func() error) error {
	n := len(r.bodies)
	if n == 0 || r.bodies[n-1] != scopedBody && r.bodies[n-1] != lentBody && r.bodies[n-1] != handleScope {
		return fn()
	}
	r.bodies = append(r.bodies, pinnedBody)
	defer func() { r.bodies = r.bodies[:n] }()
	return fn()
}

// HandleScope runs fn with the Values it makes as locals that die when it returns, as V8's
// HandleScope: Go that calls into JS from outside a host call, an event loop dispatching a callback,
// then pins nothing for the Values it only passes on. A Value fn keeps past its return is kept with
// Keep; the value of an *Exception it returns is kept for it.
func (r *Runtime) HandleScope(fn func() error) error {
	_, err := r.EscapableHandleScope(func() (Value, error) { return Value{}, fn() })
	return err
}

// EscapableHandleScope is HandleScope for an fn whose result outlives the scope, as V8's
// EscapableHandleScope: a local result becomes a Value of what encloses the scope, a local of an
// enclosing scope or scoped call, else pinned.
func (r *Runtime) EscapableHandleScope(fn func() (Value, error)) (Value, error) {
	frames, locals := len(r.bodies), r.vm.HostLocalCount()
	r.bodies = append(r.bodies, handleScope)
	open := true
	defer func() {
		if open {
			r.vm.TruncateHostLocals(locals)
			r.bodies = r.bodies[:frames]
		}
	}()
	res, err := fn()
	if err != nil {
		var ex *Exception
		if errors.As(err, &ex) {
			ex.val = ex.val.Keep()
		}
	}
	escapes := res.p != nil && int(res.p.local) > locals
	raw := res.val()
	r.vm.TruncateHostLocals(locals)
	r.bodies = r.bodies[:frames]
	open = false
	if !escapes {
		return res, err
	}
	out, werr := r.wrap(raw)
	if werr != nil {
		return Value{}, werr
	}
	return out, err
}

// Keep returns v as a Value Go may keep past the scoped host call that made it, pinned as every
// other Value is. Any Value but a local is returned as it is.
func (v Value) Keep() Value {
	if v.p == nil || v.p.local == 0 {
		return v
	}
	return v.r.pinned(v.val())
}

// HostRoots is the number of host root slots in use: the pinned Values and Globals Go holds.
func (r *Runtime) HostRoots() int { return r.nextSlot - len(r.freeSlots) }

// pinned makes v, which references the heap, a pinned Value.
func (r *Runtime) pinned(v value.Value) Value {
	slot := r.nextSlot
	if n := len(r.freeSlots); n > 0 {
		slot = r.freeSlots[n-1]
		r.freeSlots = r.freeSlots[:n-1]
	} else {
		r.nextSlot++
	}
	r.vm.SetHostRoot(slot, v)
	if r.cur == nil || r.cur.n == pinBatch {
		r.cur = &pinGroup{}
		r.curRec = &batchRecord{ref: weak.Make(r.cur), slots: make([]int, 0, pinBatch)}
		r.batches = append(r.batches, r.curRec)
	}
	p := &pin{batch: r.cur}
	r.cur.pins[r.cur.n] = p
	r.cur.n++
	r.curRec.slots = append(r.curRec.slots, slot)
	return Value{r: r, v: v, p: p}
}

// engineErr wraps an error of the facade's own (an allocation failure) as the engine fault it is.
func (r *Runtime) engineErr(err error) error {
	var ee *EngineError
	if errors.As(err, &ee) {
		return ee
	}
	return &EngineError{err}
}

// sweepPins clears the slots of every Value Go no longer holds, so the collector may reclaim them.
// maybeCollect lets Go-side allocation collect, which otherwise happens only while JS runs: dead pins
// are released and, under heap pressure, the arena is collected. Called at the top of the public
// constructors, before they allocate, and only at the outermost level: every value they then build is
// a pinned Value.
//
// A Value Go dropped keeps its cells alive until the GO collector has run, so a host that makes little
// Go garbage could fill the arena with pinned garbage first. Pressure that survives a collection is
// that case. Once a collection leaves more than half the cap live, the live set is mostly pins: the Go
// collector runs, the pins it found dead are released, and the arena collects again. Only then: a full
// Go GC is not cheap.
//
// Inside a host function's body (a Func) every value Go holds is a pinned Value or a local, so the
// body is a safe point too: a host whose script runs inside one long outer call collects there instead of filling the
// arena.
func (r *Runtime) maybeCollect() {
	if r.depth != 0 {
		if b, ok := r.innerBody(); !ok || b == goCode {
			return
		}
		r.sweepPins()
		if !r.vm.HeapPressure() {
			return
		}
		r.vm.LeaveHostCall()
		r.collectPressured()
		r.vm.ReenterHostCall()
		return
	}
	r.sweepPins()
	if !r.vm.HeapPressure() {
		return
	}
	r.collectPressured()
}

func (r *Runtime) collectPressured() {
	r.vm.CollectIfPressured()
	// Only a finished collection tells what the pins of dropped Values keep: a mark step or a lazy
	// sweep's chunk leaves the arena holding what the collection has yet to free, and a Go collection
	// at each of them took 13% of a Next.js server's CPU.
	if r.vm.Collecting() || r.MemoryUsed() < r.memCap/2 {
		return
	}
	r.goGC()
	r.sweepPins()
	r.vm.CollectIfPressured()
}

// releasePins is the collector's prologue (the engine's GC hook): every collection first releases the
// pins of the Values Go dropped, which only a Go collection can find. The Go collector runs first when
// many more pins live than at the last such point and either the arena is past half its cap or the
// pins have doubled: a host that makes Values faster than Go garbage, a server's bindings, would
// otherwise fill the arena with cells only dead Values hold. Past 3/4 of the cap any pin made since
// runs it (V8's near-heap-limit handling): a few dropped results can hold most of the arena.
func (r *Runtime) releasePins() {
	r.dropDeadHostData() // first: the pins of a dropped data go with the Go collection below
	if live := r.nextSlot - len(r.freeSlots); live > r.pinsAtGoGC+pinGCStep && (r.MemoryUsed() >= r.memCap/2 || live > 2*r.pinsAtGoGC && live > pinGCFloor) ||
		live > r.pinsAtGoGC && r.MemoryUsed() >= r.memCap/4*3 {
		r.goGC()
		r.pinsAtGoGC = live
	}
	r.sweepPins()
	if live := r.nextSlot - len(r.freeSlots); live < r.pinsAtGoGC {
		r.pinsAtGoGC = live
	}
}

// pinGCStep is how many more live pins than at the last forced Go collection make releasePins force
// another.
const pinGCStep = 4096

// pinGCFloor is the live pin count below which doubling alone does not run the Go collector.
const pinGCFloor = 1 << 16

// alloc runs a constructor, collecting first when the heap asks for it.
func (r *Runtime) alloc(op func() (Value, error)) (Value, error) {
	r.maybeCollect()
	return op()
}

// cycleMark is what goCycle points at: an object nothing else holds, so the Go collector frees it on
// its next cycle. It holds a pointer to stay out of the tiny allocator, whose blocks die together.
type cycleMark struct {
	_ *int
	_ [8]byte
}

// sweepPins clears the slots of every Value Go no longer holds, so the arena collector may reclaim
// what they referenced. Only a Go collection can find one, so it scans only after a Go cycle ran.
func (r *Runtime) sweepPins() { r.sweep(false) }

// sweep is sweepPins; split splits every batch now, the running one included.
func (r *Runtime) sweep(split bool) {
	r.releaseDroppedGlobals()
	if d := r.goCycleDone; d != nil && !d.Load() || r.goCycle.Value() != nil {
		return
	}
	live := r.batches[:0]
	for _, b := range r.batches {
		if r.sweepBatch(b, split) {
			live = append(live, b)
		}
	}
	clear(r.batches[len(live):])
	r.batches = live
	mark := new(cycleMark)
	r.goCycle = weak.Make(mark)
	r.goCycleDone = new(atomic.Bool)
	runtime.AddCleanup(mark, func(d *atomic.Bool) { d.Store(true) }, r.goCycleDone)
}

// goGC runs the Go collector. The pins it found dropped are sweepable as soon as it returns, before
// the cleanup that marks the cycle runs.
func (r *Runtime) goGC() {
	runtime.GC()
	if d := r.goCycleDone; d != nil {
		d.Store(true)
	}
}

// sweepBatch releases the slots of b's Values Go dropped, splits b when it has outlived its run long
// enough (see pin) or split asks, and reports whether any of its slots remain.
func (r *Runtime) sweepBatch(b *batchRecord, split bool) bool {
	if b.pins == nil {
		g := b.ref.Value()
		if g == nil {
			r.releaseSlots(b.slots)
			return false
		}
		switch {
		case split && g == r.cur:
			r.cur, r.curRec = nil, nil
		case split:
		case g == r.cur:
			return true
		default:
			if b.swept++; b.swept < splitBatchAfter {
				return true
			}
		}
		b.pins = make([]weak.Pointer[pin], g.n)
		for i, p := range g.pins[:g.n] {
			b.pins[i] = weak.Make(p)
			p.batch = nil
		}
		g.pins, g.n = [pinBatch]*pin{}, 0
		b.ref = weak.Pointer[pinGroup]{}
		return true
	}
	n := 0
	for i, w := range b.pins {
		if w.Value() == nil {
			r.releaseSlots(b.slots[i : i+1])
			continue
		}
		b.pins[n], b.slots[n] = w, b.slots[i]
		n++
	}
	clear(b.pins[n:])
	b.pins, b.slots = b.pins[:n], b.slots[:n]
	return n > 0
}

// releaseSlots clears host root slots and makes them free for new pins.
func (r *Runtime) releaseSlots(slots []int) {
	for _, slot := range slots {
		r.vm.ClearHostRoot(slot)
		r.freeSlots = append(r.freeSlots, slot)
	}
}

// ErrForeignValue matches the error of a call given a Value from another Runtime.
var ErrForeignValue = errors.New("a Value from another Runtime")

// ErrZeroValue is returned by a Value method that needs a Runtime when called on the zero Value
// (undefined with no Runtime, such as an Argument past the end).
var ErrZeroValue = errors.New("js: operation on the zero Value (undefined)")

// MemoryLimit is the arena cap in bytes (WithMemoryLimit): no single JS value can be larger.
func (r *Runtime) MemoryLimit() int { return r.memBytes }

// ErrConfig is returned by New for options it cannot build a Runtime from, such as a memory size too
// small for the stack.
var ErrConfig = errors.New("js: invalid configuration")

func (r *Runtime) raw(v Value) (value.Value, error) {
	if v.r == r && (v.p == nil || v.p.local <= 0 || r.liveLocal(v)) {
		return v.v, nil
	}
	return r.rawSlow(v)
}

// liveLocal is whether the local v is still on the local stack.
func (r *Runtime) liveLocal(v Value) bool {
	i := int(v.p.local) - 1
	return i < r.vm.HostLocalCount() && r.localRecs[i] == v.p && r.vm.HostLocal(i) == v.v
}

func (r *Runtime) rawSlow(v Value) (value.Value, error) {
	if v.r == nil {
		return value.Undefined, nil
	}
	if v.r != r {
		return value.Undefined, &EngineError{ErrForeignValue}
	}
	return v.val(), nil
}

// own is v's raw value for the readers that cannot fail: undefined for a Value of another Runtime,
// which answers no to every question asked of it.
func (r *Runtime) own(v Value) value.Value {
	if v.r != r {
		return value.Undefined
	}
	return v.val()
}

// rawArgs is args as raw values, in a window of a reused stack, for the VM to read; the caller pops
// it with popRaw(top) once the VM is done with it.
func (r *Runtime) rawArgs(args []Value) (raw []value.Value, top int, err error) {
	top = len(r.rawBuf)
	for _, a := range args {
		x, err := r.raw(a)
		if err != nil {
			r.rawBuf = r.rawBuf[:top]
			return nil, top, err
		}
		r.rawBuf = append(r.rawBuf, x)
	}
	return r.rawBuf[top:len(r.rawBuf):len(r.rawBuf)], top, nil
}

// popRaw pops rawArgs' stack to top.
func (r *Runtime) popRaw(top int) { r.rawBuf = r.rawBuf[:top] }

// rawSlice is args as raw values in a slice of their own, for the VM to keep.
func (r *Runtime) rawSlice(args []Value) ([]value.Value, error) {
	out := make([]value.Value, len(args))
	for i, a := range args {
		var err error
		if out[i], err = r.raw(a); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ── errors ──────────────────────────────────────────────────────────────────────────────────────

// Exception is a JS value thrown and not caught. Error() is the value's string conversion followed by
// the frames it recorded when it was created, for an Error: "TypeError: message\n    at f
// (file.js:3:9)\n    ...". The string conversion is the value's own (a toString override shows, as
// in goja), so it can differ from the header of Stack().
//
// One made by Throw, or by a JS throw that reaches Go, renders these on the first call of Error,
// Message or Stack, as V8 formats a stack only when it is read: a throw that JS catches never pays for
// them. Call them on the runtime's goroutine, before Close; after it, a JS throw's still has its
// message.
type Exception struct {
	val    Value
	msg    string
	frames string
	stack  string
	lazy   *Runtime
	site   *parser.Site
}

func (e *Exception) render() {
	if r := e.lazy; r != nil {
		e.lazy = nil
		if !r.closed {
			*e = *r.exception(e.val)
		}
	}
}

func (e *Exception) Error() string {
	e.render()
	return e.msg + e.frames
}

// Value returns the thrown value.
func (e *Exception) Value() Value { return e.val }

// Stack returns the thrown value's "stack" property when it is a string (V8's format: the "Name:
// message" line, then one "    at ..." line per frame, as captured when the error was created), or
// "" when it has none.
func (e *Exception) Stack() string {
	e.render()
	return e.stack
}

// Message returns the thrown value's string conversion ("TypeError: message" for an Error), without
// the frames Error() appends.
func (e *Exception) Message() string {
	e.render()
	return e.msg
}

// EngineError is a fault of the engine itself (heap exhausted, unsupported construct), not a JS throw.
// JS cannot catch it; it unwinds to the outermost Go caller.
type EngineError struct{ Err error }

func (e *EngineError) Error() string { return "js: " + e.Err.Error() }
func (e *EngineError) Unwrap() error { return e.Err }

// convertErr maps an error out of the VM onto the facade's two kinds.
func (r *Runtime) convertErr(err error) error {
	if err == nil {
		return nil
	}
	var te *jsruntime.ThrownError
	if errors.As(err, &te) {
		val, werr := r.wrap(te.Value)
		if werr != nil {
			return werr
		}
		// V8 formats a stack when it is first read, its frames' method names looked up on their
		// receivers then: a throw that Go hands back to JS never pays for it. The message is kept now,
		// for a caller that reads it after Close.
		return &Exception{val: val, msg: r.describe(r.own(val)), lazy: r, site: te.Site}
	}
	var ee *EngineError
	if errors.As(err, &ee) {
		return ee
	}
	return &EngineError{err}
}

// exception builds the Exception for thrown value v: its message and, for an Error, its stack.
func (r *Runtime) exception(v Value) *Exception {
	raw := r.own(v)
	ex := &Exception{val: v, msg: r.describe(raw)}
	ex.frames, _ = r.vm.ErrorStackFrames(raw)
	if raw.IsObjectLike() {
		if k, err := r.str("stack"); err == nil {
			if s, err := r.vm.ObjectGet(raw, k); err == nil {
				if str, ok := r.vm.StringContent(s); ok {
					ex.stack = str
				}
			}
		}
	}
	return ex
}

// describe renders a thrown value the way String(v) would, falling back to name/message when the
// value's own conversion is unusable.
func (r *Runtime) describe(v value.Value) string {
	if v.IsObjectLike() {
		if s, err := r.vm.DescriptiveString(v); err == nil {
			return s
		}
	}
	return r.vm.ToString(v)
}

// toThrow maps an error a host function returned onto what the VM expects: a *jsruntime.ThrownError for a JS
// throw, anything else for an engine fault. A plain Go error becomes a thrown JS Error carrying its
// message (goja's GoError), so JS can catch it.
func (r *Runtime) toThrow(err error) error {
	var ex *Exception
	if errors.As(err, &ex) {
		return r.thrown(ex.val)
	}
	var ee *EngineError
	if errors.As(err, &ee) {
		return ee.Err
	}
	e, cerr := r.newErrorRaw("Error", err.Error())
	if cerr != nil {
		return cerr
	}
	return &jsruntime.ThrownError{Value: e}
}

func (r *Runtime) newErrorRaw(ctorName, msg string) (value.Value, error) {
	m, err := r.str(msg)
	if err != nil {
		return value.Undefined, err
	}
	return r.vm.ConstructError(ctorName, m, value.Undefined)
}

// Throw returns an error that, returned from (or panicked in) a host function, throws v in JS.
func (r *Runtime) Throw(v Value) *Exception {
	if r.faultErr != nil {
		return &Exception{msg: r.faultErr.Error()}
	}
	return &Exception{val: v, lazy: r}
}

// NewError is a new error of the current realm's constructor ctorName (Error, TypeError, RangeError,
// ...) with message msg, as v8::Exception::Error and its kin make one: the intrinsic, never the
// global binding of that name, which a script may have replaced. It returns ErrOutOfMemory on a full
// arena.
func (r *Runtime) NewError(ctorName, msg string) (Value, error) {
	return r.NewErrorWithOptions(ctorName, msg, Value{})
}

// NewErrorWithOptions is NewError with the constructor's options argument ({ cause }), which an
// undefined options leaves out.
func (r *Runtime) NewErrorWithOptions(ctorName, msg string, options Value) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) {
		opts, err := r.raw(options)
		if err != nil {
			return Value{}, err
		}
		m, err := r.str(msg)
		if err != nil {
			return r.wrapErr(m, err)
		}
		return r.wrapErr(r.vm.ConstructError(ctorName, m, opts))
	})
}

// RegExpLiteral is what the regular expression literal /source/flags evaluates to: a new RegExp each
// time, sharing one compiled matcher with every other evaluation of it, as V8 makes a literal's
// object from its boilerplate. A host porting a library's JS keeps the literal's cost, with no parse
// or compile after the first. A bad pattern throws its SyntaxError here, where a script's literal
// throws it when parsed.
func (r *Runtime) RegExpLiteral(source, flags string) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) { return r.wrapErr(r.vm.NewRegExpLiteral(source, flags)) })
}

// NewTypeError is NewError("TypeError", fmt.Sprintf(format, args...)).
func (r *Runtime) NewTypeError(format string, args ...any) (Value, error) {
	return r.NewError("TypeError", fmt.Sprintf(format, args...))
}

// NewGoError wraps a Go error as a JS Error whose message is err.Error().
func (r *Runtime) NewGoError(err error) (Value, error) { return r.NewError("Error", err.Error()) }

// ThrowTypeError returns the error that throws NewTypeError(format, args...) from a host function, or
// the error that kept it from being built.
func (r *Runtime) ThrowTypeError(format string, args ...any) error {
	e, err := r.NewTypeError(format, args...)
	if err != nil {
		return err
	}
	return r.Throw(e)
}

// ── running code ────────────────────────────────────────────────────────────────────────────────

// enter/leave bracket every call from Go into JS. At the outermost level the pins Go dropped are
// released first, and the job queue is drained after, so a promise reaction runs once the synchronous
// code that queued it is done (goja's semantics for RunString and for a Go call into a JS function).
// WithManualJobs leaves that drain to the host's RunJobs.
func (r *Runtime) enter() {
	if r.depth == 0 {
		// One outermost run's pins share batches; the next run starts its own, so a batch outlives
		// the run that filled it by at most the time to the next.
		r.cur, r.curRec = nil, nil
		if r.sweepDue() || r.limited() {
			r.enterSlow()
		}
	}
}

func (r *Runtime) enterSlow() {
	if r.sweepDue() {
		r.sweepPins()
	}
	if r.limited() {
		r.armLimits()
	}
}

// limited reports whether an outermost call is bounded (armLimits).
func (r *Runtime) limited() bool { return r.timeout > 0 || r.ctx != nil || !r.awaitDL.IsZero() }

// sweepDue reports whether sweepPins may have anything to do: a Go cycle ran since the last sweep, or
// the first is still to come, or a dropped global waits for its slot's release.
func (r *Runtime) sweepDue() bool {
	d := r.goCycleDone
	return d == nil || d.Load() || r.globalReleased.queued.Load()
}

// armLimits arms the bounds of an outermost Go→JS call: the timeout, Await's deadline, and
// RunContext's context (its deadline, and an interrupt when it is cancelled).
func (r *Runtime) armLimits() {
	dl := r.awaitDL
	if r.timeout > 0 {
		if d := time.Now().Add(r.timeout); dl.IsZero() || d.Before(dl) {
			dl = d
		}
	}
	if r.ctx != nil {
		if d, ok := r.ctx.Deadline(); ok && (dl.IsZero() || d.Before(dl)) {
			dl = d
		}
		r.ctxSeen = r.ctxFired.Load()
		r.stopCtx = context.AfterFunc(r.ctx, r.ctxHook)
	}
	r.deadline = dl
	if !dl.IsZero() {
		r.vm.SetDeadline(dl)
	}
}

// disarmLimits undoes armLimits and withdraws any interrupt request the call left behind, so the next
// call starts clean. A hook or timer that already fired is waited out first (SetDeadline waits for its
// own): its request would otherwise land after the clear, on the next call.
func (r *Runtime) disarmLimits() {
	if r.stopCtx != nil || !r.deadline.IsZero() {
		r.disarmArmed()
	}
	r.vm.ClearInterrupt()
}

// disarmArmed is disarmLimits' undoing of what armLimits armed.
func (r *Runtime) disarmArmed() {
	if r.stopCtx != nil {
		if !r.stopCtx() {
			for r.ctxFired.Load() == r.ctxSeen {
				runtime.Gosched()
			}
		}
		r.stopCtx = nil
	}
	if !r.deadline.IsZero() {
		r.vm.SetDeadline(time.Time{})
		r.deadline = time.Time{}
	}
}

func (r *Runtime) leave(err error) error {
	if err == nil && r.depth == 0 && r.faultErr == nil && r.ctx == nil && r.stopCtx == nil && r.deadline.IsZero() &&
		(r.manualJobs || r.vm.Idle()) && !r.vm.InterruptPending() {
		return nil
	}
	return r.leaveSlow(err)
}

func (r *Runtime) leaveSlow(err error) error {
	if r.faultErr != nil {
		if r.depth == 0 {
			r.disarmLimits()
		}
		return r.faultErr
	}
	if r.depth == 0 {
		if !r.manualJobs && !isLimitErr(err) {
			if jerr := r.vm.RunJobs(); jerr != nil && err == nil {
				err = jerr
			}
		}
		if r.ctx != nil {
			err = r.limitErr(err)
		}
		err = r.endInterrupts(err)
	}
	if err == nil {
		return nil
	}
	return r.convertErr(err)
}

// endInterrupts disarms the outermost call's limits, which withdraws any interrupt request (the
// deadline's timer and the context's hook can fire as the call ends). An Interrupt made during a call
// that then completed came after its last check of the word: it fails that call (err nil) instead of
// vanishing with the withdrawal. One that lands while the word is cleared is made again, for the
// next call.
func (r *Runtime) endInterrupts(err error) error {
	n := r.interrupts.Load()
	r.disarmLimits()
	if r.interrupts.Load() != n {
		r.vm.Interrupt()
	}
	if err == nil && n != r.interruptsSeen {
		err = jsruntime.ErrInterrupted
	}
	r.interruptsSeen = n
	return err
}

// isLimitErr reports whether err is an interrupt or a timeout.
func isLimitErr(err error) bool {
	return err != nil && (errors.Is(err, jsruntime.ErrInterrupted) || errors.Is(err, jsruntime.ErrDeadlineExceeded))
}

// limitErr adds RunContext's cause to an interrupt it produced, so the error also matches
// context.Canceled or context.DeadlineExceeded.
func (r *Runtime) limitErr(err error) error {
	if r.ctx == nil || !isLimitErr(err) {
		return err
	}
	cause := r.ctx.Err()
	// The VM's timer and the context's can fire in either order: a deadline that has passed is the
	// cause even while ctx.Err() still reads nil.
	if d, ok := r.ctx.Deadline(); ok && cause == nil && errors.Is(err, jsruntime.ErrDeadlineExceeded) && !time.Now().Before(d) {
		cause = context.DeadlineExceeded
	}
	if cause == nil {
		return err
	}
	return &EngineError{fmt.Errorf("%w (%w)", err, cause)}
}

// ErrFault matches the error of a call during which native code took a memory fault. JS cannot catch
// it, and the Runtime is dead afterwards: the fault may have left its heap inconsistent, so every
// later call returns the same error without running. A method with no error result returns its
// zero or "no" answer instead. Close still releases it.
var ErrFault = errors.New("memory fault in native code")

// ErrClosed matches the error of every call made on a Runtime after Close, through it or through a
// Value it made. A method with no error result returns its zero or "no" answer instead.
var ErrClosed = errors.New("the Runtime is closed")

// armFault turns panic-on-fault on for the outermost call, so a fault in native code unwinds as a
// panic endFault can recover instead of killing the process. It reports whether this call armed it.
func (r *Runtime) armFault() bool {
	if r.faultOn {
		return false
	}
	r.faultOn = true
	r.faultPrev = debug.SetPanicOnFault(true)
	r.outer = r.vm.MarkEntry()
	return true
}

// unwindOuter puts back what the outermost call found (MarkEntry): a panic no host function recovered,
// which leaves the call to the embedder's recover, skipped the ends of every call it unwound. The call
// ends as it began (faultEnd), so the next one collects, drains its jobs and pins as one does after a
// return. The facade's own bodies and locals end in deferred calls.
func (r *Runtime) unwindOuter() {
	r.vm.UnwindEntry(r.outer)
	r.depth, r.args, r.rawBuf, r.scripts = 0, r.args[:0], r.rawBuf[:0], r.scripts[:0]
	r.disarmLimits()
}

// endFault is armFault's deferred half: it turns a fault panic into ErrFault and restores the
// goroutine's setting.
func (r *Runtime) endFault(armed bool, err *error) { r.faultEnd(armed, recover(), err) }

// faultEnd is endFault with p, what recover returned. Any other panic goes on to the embedder, the
// outermost call it leaves put back as it began (unwindOuter).
func (r *Runtime) faultEnd(armed bool, p any, err *error) {
	r.disarmFault(armed)
	if p == nil {
		return
	}
	if !isFault(p) {
		if armed {
			r.unwindOuter()
		}
		panic(p)
	}
	*err = r.fault(p)
	if r.depth == 0 {
		r.disarmLimits()
	}
}

// disarmFault restores the goroutine's panic-on-fault setting armFault changed.
func (r *Runtime) disarmFault(armed bool) {
	if armed {
		r.faultOn = false
		debug.SetPanicOnFault(r.faultPrev)
	}
}

// isFault reports whether a recovered panic is a memory fault: a wild address under panic-on-fault
// (the error carries Addr), or a nil dereference.
func isFault(p any) bool {
	re, ok := p.(runtime.Error)
	if !ok {
		return false
	}
	if _, ok := p.(interface{ Addr() uintptr }); ok {
		return true
	}
	return strings.HasPrefix(re.Error(), "runtime error: invalid memory address")
}

func (r *Runtime) fault(p any) *EngineError {
	if r.faultErr == nil {
		r.faultErr = &EngineError{fmt.Errorf("%w: %v", ErrFault, p)}
	}
	return r.faultErr
}

// ErrInterrupted matches the error of a call that Interrupt or a cancelled RunContext stopped.
// ErrTimeout matches the error of one that ran past WithTimeout or the context's deadline. Neither is
// a JS exception: no try/catch or promise handler in the script can intercept it.
var (
	ErrInterrupted = jsruntime.ErrInterrupted
	ErrTimeout     = jsruntime.ErrDeadlineExceeded
)

// ErrOutOfMemory matches the error of a call that needed more than WithMemoryLimit's cap. The Runtime stays
// closable, and usable once the garbage is collectable.
var ErrOutOfMemory = mem.ErrOutOfMemory

// Interrupt stops the JS running on this Runtime, or the next call if none is: it fails with an error
// matching ErrInterrupted. It is safe to call from any goroutine. Native-compiled loops check for it
// at every iteration, so it takes effect promptly even in a tight loop.
func (r *Runtime) Interrupt() {
	r.interrupts.Add(1)
	r.vm.Interrupt()
}

// RequestInterrupt runs fn on the goroutine running this Runtime's JS at its next safe point (a
// loop's back edge, the interpreter's sampled check, a long builtin's poll), after which the JS goes
// on: V8's Isolate::RequestInterrupt. With no JS running, fn waits for the next run or for
// RunInterrupts. fn must not run JS; it may read the Runtime's state, as CurrentStack and
// HeapStatistics do. Safe from any goroutine; after Close, fn is dropped.
func (r *Runtime) RequestInterrupt(fn func()) { r.vm.RequestInterrupt(fn) }

// RunInterrupts runs the callbacks RequestInterrupt queued, now. The owner goroutine, between runs: a
// host whose loop waits for events runs them when it wakes, as no JS runs to reach a safe point.
func (r *Runtime) RunInterrupts() { r.vm.RunInterrupts() }

// MemoryUsed reports the bytes the Runtime's heap holds: live cells (as of the last collection, plus
// what was allocated since) and the current stack. WithMemoryLimit caps it.
func (r *Runtime) MemoryUsed() int {
	if r.faultErr != nil {
		return 0
	}
	return int(r.vm.HeapUsed())
}

// HeapSize reports the bytes of heap the Runtime has laid out, live or free (V8's total heap size);
// MemoryUsed is the live part.
func (r *Runtime) HeapSize() int {
	if r.faultErr != nil {
		return 0
	}
	return int(r.vm.HeapSize())
}

// SetTimeout replaces WithTimeout's bound for later calls (0: none).
func (r *Runtime) SetTimeout(d time.Duration) { r.timeout = d }

// RunContext calls f with ctx bounding every outermost call into JS f makes, RunJobs's drains
// included: cancelling ctx interrupts it (the error matches ErrInterrupted and ctx.Err()), and ctx's
// deadline acts as a timeout (ErrTimeout and context.DeadlineExceeded). An Await in f also stops
// waiting when ctx is done. It returns f's error.
//
// Called from a host function, while JS runs, it bounds the calls into JS that f makes, as node's
// Watchdog bounds a vm script with V8's TerminateExecution: the stop ends at f, which gets the error
// an outermost call would, and the JS around it runs on (CancelTerminateExecution) unless something
// stopped that too.
func (r *Runtime) RunContext(ctx context.Context, f func() error) error {
	if r.depth > 0 {
		return r.runContextNested(ctx, f)
	}
	saved := r.ctx
	r.ctx = ctx
	defer func() { r.ctx = saved }()
	return f()
}

// runContextNested is RunContext from a host function. ctx's deadline, when it comes first, replaces
// the VM's for f, and its cancellation interrupts the VM. Once f returns, the timer and the hook are
// disarmed (a firing one waited out), an interrupt ctx asked for is withdrawn, and the outer deadline
// is armed again, which asks again for an interrupt it is owed; so do an Interrupt made meanwhile and
// an enclosing context that is done.
func (r *Runtime) runContextNested(ctx context.Context, f func() error) error {
	outer := r.deadline
	dl := outer
	if d, ok := ctx.Deadline(); ok && (dl.IsZero() || d.Before(dl)) {
		dl = d
	}
	if !dl.Equal(outer) {
		r.setDeadline(dl)
	}
	var fired atomic.Bool
	stop := context.AfterFunc(ctx, func() {
		r.vm.Interrupt()
		fired.Store(true)
	})
	interrupts := r.interrupts.Load()
	r.bounds = append(r.bounds, ctx)
	err := f()
	r.bounds = r.bounds[:len(r.bounds)-1]
	if !stop() {
		for !fired.Load() {
			runtime.Gosched()
		}
	}
	if !dl.Equal(outer) {
		r.setDeadline(time.Time{})
	}
	cause := ctx.Err()
	if d, ok := ctx.Deadline(); ok && cause == nil && !time.Now().Before(d) {
		cause = context.DeadlineExceeded
	}
	if cause == nil {
		if !dl.Equal(outer) {
			r.setDeadline(outer)
		}
		return err
	}
	r.vm.ClearInterrupt()
	r.setDeadline(outer)
	if r.interrupts.Load() != interrupts || r.ctx != nil && r.ctx.Err() != nil || r.boundDone() {
		r.vm.Interrupt()
	}
	if !isLimitErr(err) {
		return err
	}
	return &EngineError{fmt.Errorf("%w (%w)", err, cause)}
}

func (r *Runtime) setDeadline(t time.Time) {
	r.vm.SetDeadline(t)
	r.deadline = t
}

// boundDone reports whether the context of an enclosing RunContext made from a host function is done.
func (r *Runtime) boundDone() bool {
	for _, c := range r.bounds {
		if c.Err() != nil {
			return true
		}
	}
	return false
}

// RunScriptContext is RunScript bounded by ctx (see RunContext).
func (r *Runtime) RunScriptContext(ctx context.Context, name, src string) (Value, error) {
	var v Value
	err := r.RunContext(ctx, func() error {
		var err error
		v, err = r.RunScript(name, src)
		return err
	})
	return v, err
}

// RunString runs src as a global Script.
func (r *Runtime) RunString(src string) (Value, error) { return r.RunScript("", src) }

// RunScript runs src as a global Script. name is the file name its stack frames report, and what
// CurrentScript reports while it runs, which is how require() resolves a relative path at the top
// level.
func (r *Runtime) RunScript(name, src string) (_ Value, err error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	defer r.endFault(r.armFault(), &err)
	r.enter()
	entry := r.enterJS()
	r.scripts = append(r.scripts, name)
	res, err := r.vm.EvalScriptNamed(name, src)
	r.leaveJS(entry)
	r.scripts = r.scripts[:len(r.scripts)-1]
	var out Value
	if err == nil {
		out, err = r.wrap(res) // before leave(): the jobs it runs may collect
	}
	if err = r.leave(err); err != nil {
		return Value{}, err
	}
	return out, nil
}

// RunScriptWith is RunScript for a script that carries hostDefined: what the import() hook
// (SetDynamicImport) is told for an import() in its code, as ImportReferrer.HostDefined.
func (r *Runtime) RunScriptWith(name, src string, hostDefined Value) (_ Value, err error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	hd, err := r.raw(hostDefined)
	if err != nil {
		return Value{}, err
	}
	defer r.endFault(r.armFault(), &err)
	r.enter()
	entry := r.enterJS()
	r.scripts = append(r.scripts, name)
	res, err := r.vm.EvalScriptHostDefined(name, src, hd)
	r.leaveJS(entry)
	hostDefined.keepAlive()
	r.scripts = r.scripts[:len(r.scripts)-1]
	var out Value
	if err == nil {
		out, err = r.wrap(res)
	}
	if err = r.leave(err); err != nil {
		return Value{}, err
	}
	return out, nil
}

// CurrentScript is the name given to the innermost RunScript still running ("" when none is).
func (r *Runtime) CurrentScript() string {
	if n := len(r.scripts); n > 0 {
		return r.scripts[n-1]
	}
	return ""
}

// RunJobs drains the promise job queue and the functions queued by Post: every queued reaction runs,
// and the ones they queue, until both are empty. RunScript and a top-level Call already do this on return, unless the Runtime was made
// WithManualJobs; an event loop calls it after resolving a promise from Go, or, WithManualJobs, at
// each of its microtask checkpoints. Inside a host function it does nothing. Each drain of the job
// queue is an outermost call, bounded by WithTimeout, RunContext's context and Await's deadline; a
// posted function's own calls into JS are bounded each on its own.
func (r *Runtime) RunJobs() error {
	if r.faultErr != nil {
		return r.faultErr
	}
	if r.depth > 0 {
		return nil // the outermost Go→JS call drains on its way out (or, WithManualJobs, the host)
	}
	// The jobs and the posted work are Go of their own, not the Values of a handle scope around the call.
	defer func(n int) { r.bodies = r.bodies[:n] }(len(r.bodies))
	r.bodies = append(r.bodies, goCode)
	for {
		if r.faultErr != nil {
			return r.faultErr
		}
		r.sweepPins()
		if r.vm.JobsPending() { // an event loop checkpoints far more often than it has jobs to run
			if err := r.drainJobs(); err != nil {
				return err
			}
		} else {
			// V8's checkpoint ends with ClearKeptObjects, jobs or none: the WeakRef targets the
			// macrotask kept are its no longer.
			r.vm.ClearKeptObjects()
		}
		if ran, err := r.runPosted(); !ran || err != nil {
			return err
		}
	}
}

// SetClassCallCallback installs fn, asked for the error to throw when class, a class constructor,
// is called without new, in the realm class was made in: an error fn returns is thrown in place of
// the spec's TypeError, which a nil one leaves, so that a host whose constructors are classes can
// throw what its other constructors throw. nil removes fn.
func (r *Runtime) SetClassCallCallback(fn func(class Value) error) {
	if fn == nil {
		r.vm.SetClassCallHook(nil)
		return
	}
	r.vm.SetClassCallHook(func(class value.Value) error {
		c, err := r.wrap(class)
		if err != nil {
			return err
		}
		r.asHostCode(func() { err = fn(c) })
		if err == nil {
			return nil
		}
		return r.hostErr(r.hostThrow(err))
	})
}

// SetPromiseHooks installs promise hooks, as V8's Context::SetPromiseHooks: init(promise, parent)
// when a promise is made (parent is the promise a then derives it from), before(promise) and
// after(promise) around each reaction job, resolve(promise) when it is resolved or rejected. A
// non-function leaves its hook off. What a hook throws is kept for PromiseHookErrors.
func (r *Runtime) SetPromiseHooks(init, before, after, resolve Value) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	r.vm.SetPromiseHooks(r.own(init), r.own(before), r.own(after), r.own(resolve))
	return nil
}

// PromiseHookType is V8's PromiseHookType: the event a promise hook is called for.
type PromiseHookType = jsruntime.PromiseHookType

// The events of SetPromiseHook.
const (
	PromiseHookInit    = jsruntime.PromiseHookInit    // a promise is made
	PromiseHookResolve = jsruntime.PromiseHookResolve // it is resolved or rejected
	PromiseHookBefore  = jsruntime.PromiseHookBefore  // a reaction job of it is about to run
	PromiseHookAfter   = jsruntime.PromiseHookAfter   // the job has run
)

// SetPromiseHook installs fn (nil: none) as the isolate's promise hook, V8's
// Isolate::SetPromiseHook: after the hooks of SetPromiseHooks, each event calls fn with the
// promise and, for an init, the promise it derives from (undefined for none). The values are locals
// of the call, as in a HandleScope, and no collection runs while fn does. Node's --trace-promises is
// built on it.
func (r *Runtime) SetPromiseHook(fn func(kind PromiseHookType, promise, parent Value)) {
	if fn == nil {
		r.vm.SetPromiseHook(nil)
		return
	}
	r.vm.SetPromiseHook(func(kind jsruntime.PromiseHookType, promise, parent value.Value) {
		r.HandleScope(func() error {
			r.asHostCode(func() { fn(kind, r.value(promise), r.value(parent)) })
			return nil
		})
	})
}

// PromiseHookErrors returns what the promise hooks and the promise reject callback threw since the
// last call, each as the error a call into JS returns (an *Exception for a throw).
func (r *Runtime) PromiseHookErrors() []error {
	errs := r.vm.TakePromiseHookErrors()
	for i, err := range errs {
		errs[i] = r.convertErr(err)
	}
	return errs
}

// PerformMicrotaskCheckpoint drains the promise job queue, and the jobs those queue, the way V8's
// microtask checkpoint does: unlike RunJobs it runs from inside a host function (node's
// runMicrotasks, called from JS, is one), and it does nothing while jobs are already running
// further up the stack. Outside any call it is RunJobs.
func (r *Runtime) PerformMicrotaskCheckpoint() error {
	if r.depth == 0 {
		return r.RunJobs()
	}
	if r.faultErr != nil {
		return r.faultErr
	}
	entry := r.enterJS()
	err := r.vm.RunNestedJobs()
	r.leaveJS(entry)
	return r.convertErr(err)
}

// enterJS begins a call into JS from the Go now running. When that Go is a host function's body,
// the function's own hold on collection (the VM counts each running host function, since a
// builtin's Go locals are not roots) is lifted for the call: a body holds only pinned Values and
// locals, so the JS it calls collects as JS called from JS does. Other Go keeps the hold: a typed host function,
// whose arguments are raw, and Go the VM calls mid-instruction (a hook, from inside a call's JS).
// A builtin further up the stack keeps its own.
// With no body at all there is nothing to push: every reader of the bodies takes an empty stack as
// it takes goCode.
func (r *Runtime) enterJS() jsEntry {
	if len(r.bodies) == 0 {
		return 0
	}
	b, ok := r.innerBody()
	r.bodies = append(r.bodies, goCode)
	if ok && b != goCode {
		r.vm.LeaveHostCall()
		return jsPushed | jsLifted
	}
	return jsPushed
}

func (r *Runtime) leaveJS(e jsEntry) {
	if e&jsLifted != 0 {
		r.vm.ReenterHostCall()
	}
	if e&jsPushed != 0 {
		r.bodies = r.bodies[:len(r.bodies)-1]
	}
}

// A jsEntry is what enterJS did, for leaveJS to undo: pushed goCode, and lifted a host function's
// hold on collection.
type jsEntry uint8

const (
	jsPushed jsEntry = 1 << iota
	jsLifted
)

func (r *Runtime) drainJobs() (err error) {
	defer r.endFault(r.armFault(), &err)
	r.armLimits()
	err = r.limitErr(r.vm.RunJobs())
	r.disarmLimits()
	if r.faultErr != nil {
		return r.faultErr
	}
	return r.convertErr(err)
}

// PromiseRejectEvent is what a promise reject callback is told of, V8's v8::PromiseRejectEvent.
type PromiseRejectEvent int

const (
	// PromiseRejectWithNoHandler: a promise rejected while it had no handler (the ECMAScript
	// HostPromiseRejectionTracker's "reject"); the value is the reason.
	PromiseRejectWithNoHandler PromiseRejectEvent = jsruntime.PromiseRejectWithNoHandler
	// PromiseHandlerAddedAfterReject: a handler attached to such a promise later ("handle"); the
	// value is undefined.
	PromiseHandlerAddedAfterReject PromiseRejectEvent = jsruntime.PromiseHandlerAddedAfterReject
	// PromiseRejectAfterResolved: a promise's reject function called after it was resolved; the value
	// is the reason.
	PromiseRejectAfterResolved PromiseRejectEvent = jsruntime.PromiseRejectAfterResolved
	// PromiseResolveAfterResolved: its resolve function called after it was resolved; the value is
	// the resolution.
	PromiseResolveAfterResolved PromiseRejectEvent = jsruntime.PromiseResolveAfterResolved
)

// SetPromiseRejectCallback installs fn (nil: none) as the promise reject callback, V8's
// Isolate::SetPromiseRejectCallback: fn is called with the event, the promise and the value at once,
// from inside the operation that reports it (a reject, a then, an await, a resolving function's call),
// as the stack of that operation's caller stands. No collection runs while it does. The promise, the
// value and every Value fn makes are local to the call, as a scoped host function's are: fn Keeps
// what it holds after it returns. What it throws is kept for PromiseHookErrors. Node's
// 'unhandledRejection', 'rejectionHandled' and 'multipleResolves' are built on it.
func (r *Runtime) SetPromiseRejectCallback(fn func(event PromiseRejectEvent, promise, v Value) error) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	if fn == nil {
		r.vm.SetPromiseRejectCallback(value.Undefined)
		return nil
	}
	cb, err := r.NewScopedFunction("", func(c FunctionCall) (Value, error) {
		event, _ := c.Argument(0).ToNumber()
		return Value{}, fn(PromiseRejectEvent(event), c.Argument(1), c.Argument(2))
	})
	if err != nil {
		return err
	}
	r.vm.SetPromiseRejectCallback(r.own(cb))
	return nil
}

// Call calls fn with the given this and arguments.
func (r *Runtime) Call(fn, this Value, args ...Value) (Value, error) {
	if r.depth > 0 {
		if fn.r == r && r.vm.MaybeHostFunction(fn.v) {
			if d := r.directOf(fn, this); d != nil {
				return r.callDirect(d, fn, this, args)
			}
		}
	} else if this.r == nil && r.plainOuter() && fn.r == r && (fn.p == nil || fn.p.local <= 0) && fn.v.IsFunction() {
		if st := r.vm.CallStage(len(args)); st != nil && r.stage(st, args) {
			return r.callTop(fn.v, len(args))
		}
	}
	return r.callAny(fn, this, args)
}

// plainOuter reports whether a call now is an outermost one around which enter and leave have nothing
// to arm, sweep or drain but what callTop looks at.
func (r *Runtime) plainOuter() bool {
	return r.depth == 0 && !r.faultOn && r.faultErr == nil && !r.limited() && !r.sweepDue()
}

// stage writes args into st, false when one is not a value of r that raw reads as it is.
func (r *Runtime) stage(st []value.Value, args []Value) bool {
	st = st[:len(args)]
	for i := range args {
		a := &args[i]
		if a.r != r || a.p != nil && a.p.local > 0 {
			return false
		}
		st[i] = a.v
	}
	return true
}

// callTop is callOuter of fn, with this undefined and the n arguments staged, for a call plainOuter
// takes.
func (r *Runtime) callTop(fn value.Value, n int) (_ Value, err error) {
	r.faultOn, r.faultPrev = true, debug.SetPanicOnFault(true)
	r.outer = r.vm.MarkEntry()
	done := false
	defer func() {
		if !done {
			r.faultEnd(true, recover(), &err)
		}
	}()
	r.cur, r.curRec = nil, nil
	entry := r.enterJS()
	var res value.Value
	res, err = r.vm.CallStaged(fn, value.Undefined, n)
	r.leaveJS(entry)
	var out Value
	if err == nil {
		out = r.value(res)
	}
	if err != nil || r.faultErr != nil || !r.manualJobs && !r.vm.Idle() || r.vm.InterruptPending() {
		err = r.leaveSlow(err)
	}
	done = true
	r.disarmFault(true)
	if err != nil {
		return Value{}, err
	}
	return out, nil
}

// callAny is Call of any call.
func (r *Runtime) callAny(fn, this Value, args []Value) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	f, err := r.raw(fn)
	if err != nil {
		return Value{}, err
	}
	t := value.Undefined
	if this.r != nil {
		if t, err = r.raw(this); err != nil {
			return Value{}, err
		}
	}
	if !f.IsFunction() {
		return Value{}, r.ThrowTypeError("%s is not a function", r.vm.ToString(f))
	}
	st := r.vm.CallStage(len(args))
	if st == nil {
		a, top, err := r.rawArgs(args)
		if err != nil {
			return Value{}, err
		}
		res, err := r.call(f, t, a, -1)
		r.popRaw(top)
		return res, err
	}
	for i, a := range args {
		if a.r == r && (a.p == nil || a.p.local <= 0) {
			st[i] = a.v
		} else if st[i], err = r.raw(a); err != nil {
			return Value{}, err
		}
	}
	if r.depth == 0 || !r.faultOn {
		return r.callOuter(f, t, nil, len(args))
	}
	return r.call(f, t, nil, len(args))
}

// call calls function fn with this and args, or, n >= 0, the n arguments staged (VM.CallStage). A
// call from a host function's body runs with no defer of its own: the outer call's recovers a fault.
func (r *Runtime) call(fn, this value.Value, args []value.Value, n int) (Value, error) {
	if r.depth == 0 || !r.faultOn {
		return r.callOuter(fn, this, args, n)
	}
	entry := r.enterJS()
	var res value.Value
	var err error
	if n >= 0 {
		res, err = r.vm.CallStaged(fn, this, n)
	} else {
		res, err = r.vm.Call(fn, this, args)
	}
	r.leaveJS(entry)
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	if err != nil {
		return Value{}, r.convertErr(err)
	}
	return r.wrap(res)
}

// callOuter is call bracketed as a call from Go into JS (enter, leave) and armed against faults in
// native code (armFault).
func (r *Runtime) callOuter(fn, this value.Value, args []value.Value, n int) (_ Value, err error) {
	armed, done := r.armFault(), false
	defer func() {
		if !done {
			r.faultEnd(armed, recover(), &err)
		}
	}()
	r.enter()
	entry := r.enterJS()
	var res value.Value
	if n >= 0 {
		res, err = r.vm.CallStaged(fn, this, n)
	} else {
		res, err = r.vm.Call(fn, this, args)
	}
	r.leaveJS(entry)
	var out Value
	if err == nil {
		out, err = r.wrap(res)
	}
	err = r.leave(err)
	done = true
	r.disarmFault(armed)
	if err != nil {
		return Value{}, err
	}
	return out, nil
}

// op runs f, a VM operation that may run script (a getter, a proxy's trap), as callRaw runs a call.
func (r *Runtime) op(f func() (value.Value, error)) (_ Value, err error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	defer r.endFault(r.armFault(), &err)
	r.enter()
	entry := r.enterJS()
	res, err := f()
	r.leaveJS(entry)
	var out Value
	if err == nil {
		out, err = r.wrap(res)
	}
	if err = r.leave(err); err != nil {
		return Value{}, err
	}
	return out, nil
}

// opCallback is opErr for an operation that calls Go back (ForIn, ForOf): f gets what entering JS
// did, for asCaller.
func (r *Runtime) opCallback(f func(e jsEntry) error) (err error) {
	if r.faultErr != nil {
		return r.faultErr
	}
	defer r.endFault(r.armFault(), &err)
	r.enter()
	e := r.enterJS()
	err = f(e)
	r.leaveJS(e)
	return r.leave(err)
}

// asCaller runs fn on v as the Go of the body that began the operation calling it back (e is what
// its enterJS did): v and the Values fn makes are that body's, a scoped host call's locals, as V8
// puts a callback's handles in its caller's HandleScope, not pinned as Go the VM calls mid-instruction
// pins them.
func (r *Runtime) asCaller(e jsEntry, v value.Value, fn func(Value) error) error {
	r.leaveJS(e)
	x, err := r.wrap(v)
	if err == nil {
		err = fn(x)
	}
	if e&jsPushed != 0 {
		r.bodies = append(r.bodies, goCode)
	}
	if e&jsLifted != 0 {
		r.vm.LeaveHostCall()
	}
	return err
}

// opErr is op for an operation with no result.
func (r *Runtime) opErr(f func() error) error {
	_, err := r.op(func() (value.Value, error) { return value.Undefined, f() })
	return err
}

// New is `new ctor(...args)`.
func (r *Runtime) New(ctor Value, args ...Value) (Value, error) {
	return r.Construct(ctor, Value{}, args...)
}

// Construct is Reflect.construct(ctor, args, newTarget); an undefined newTarget means ctor.
func (r *Runtime) Construct(ctor, newTarget Value, args ...Value) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	c, err := r.raw(ctor)
	if err != nil {
		return Value{}, err
	}
	nt, err := r.raw(newTarget)
	if err != nil {
		return Value{}, err
	}
	if nt.Kind == value.KindUndefined {
		nt = c
	}
	a, top, err := r.rawArgs(args)
	if err != nil {
		return Value{}, err
	}
	defer r.popRaw(top)
	return r.op(func() (value.Value, error) { return r.vm.Construct(c, a, nt) })
}

func (r *Runtime) construct(ctor, newTarget value.Value, args []value.Value) (value.Value, error) {
	if newTarget.Kind == value.KindUndefined {
		newTarget = ctor
	}
	return r.vm.Construct(ctor, args, newTarget)
}

// ── host functions ──────────────────────────────────────────────────────────────────────────────

// FunctionCall is what a host function receives.
type FunctionCall struct {
	This      Value
	Arguments []Value
	// NewTarget is new.target for a function made by NewConstructor, undefined otherwise.
	NewTarget Value
	// Data is the data of a function of a FunctionTemplate, undefined otherwise.
	Data Value
}

// Argument returns the i'th argument, or undefined.
func (c FunctionCall) Argument(i int) Value {
	if i < len(c.Arguments) {
		return c.Arguments[i]
	}
	return Value{}
}

// Func is a host function. Returning an error throws: an *Exception throws its value, an
// *EngineError unwinds as an engine fault, and any other error throws a JS Error carrying its
// message. Panicking with an *Exception (or a Value) throws too, which keeps goja-style code short;
// any other panic becomes an engine fault rather than tearing through the VM's own frames.
type Func func(call FunctionCall) (Value, error)

func (r *Runtime) hostFunc(fn Func, withNewTarget bool) jsruntime.HostFunc {
	return func(_ *jsruntime.VM, this value.Value, args []value.Value) (res value.Value, err error) {
		depth, frames := r.depth, len(r.bodies)
		r.depth++
		defer func() {
			r.bodies = r.bodies[:frames]
			r.depth = depth
			if p := recover(); p != nil {
				res, err = value.Undefined, r.fromPanic(p)
			}
		}()
		r.bodies = append(r.bodies, pinnedBody) // the receiver and the arguments are pinned too, whatever called
		var call FunctionCall
		var werr error
		if call.This, werr = r.wrap(this); werr != nil {
			return value.Undefined, r.toThrow(werr)
		}
		if withNewTarget {
			if call.NewTarget, werr = r.wrap(r.vm.HostNewTarget()); werr != nil {
				return value.Undefined, r.toThrow(werr)
			}
		}
		call.Arguments = make([]Value, len(args))
		for i, a := range args {
			if call.Arguments[i], werr = r.wrap(a); werr != nil {
				return value.Undefined, r.toThrow(werr)
			}
		}
		out, ferr := fn(call)
		r.bodies = r.bodies[:frames]
		if ferr != nil {
			return value.Undefined, r.toThrow(ferr)
		}
		res, ferr = r.raw(out)
		if ferr != nil {
			return value.Undefined, r.toThrow(ferr)
		}
		return res, nil
	}
}

// scopedHostFunc is hostFunc for a scoped host function (NewScopedFunction): the receiver, the
// arguments and every Value the body makes are the call's locals, and its Arguments are a window of a
// stack; the call pops both when it returns.
func (r *Runtime) scopedHostFunc(fn Func, withNewTarget bool) jsruntime.HostFunc {
	return r.localHostFunc(fn, withNewTarget, scopedBody)
}

// lentHostFunc is hostFunc for a lent host function (NewLentFunction): scopedHostFunc with lent
// Values, or with locals under ZZStrictLocals, so the tests catch a lent Value kept past its call.
func (r *Runtime) lentHostFunc(fn Func, withNewTarget bool) jsruntime.HostFunc {
	if ZZStrictLocals {
		return r.localHostFunc(fn, withNewTarget, scopedBody)
	}
	return r.localHostFunc(fn, withNewTarget, lentBody)
}

// localHostFunc is a host function whose body is kind, scoped or lent.
func (r *Runtime) localHostFunc(fn Func, withNewTarget bool, kind body) jsruntime.HostFunc {
	return func(_ *jsruntime.VM, this value.Value, args []value.Value) (res value.Value, err error) {
		depth, frames, locals, argTop := r.depth, len(r.bodies), r.vm.HostLocalCount(), len(r.args)
		r.depth++
		defer func() {
			if p := recover(); p != nil {
				res, err = value.Undefined, r.fromPanic(p)
			}
			r.args = r.args[:argTop]
			r.vm.TruncateHostLocals(locals)
			r.bodies = r.bodies[:frames]
			r.depth = depth
		}()
		r.bodies = append(r.bodies, kind)
		call := FunctionCall{This: r.localOf(kind, this)}
		if withNewTarget {
			call.NewTarget = r.localOf(kind, r.vm.HostNewTarget())
		}
		r.args = r.localsOf(kind, r.args, args)
		call.Arguments = r.args[argTop:len(r.args):len(r.args)]
		if ZZStrictLocals {
			call.Arguments = append([]Value(nil), call.Arguments...)
		}
		out, ferr := fn(call)
		if ferr != nil {
			return value.Undefined, r.toThrow(ferr)
		}
		if out.r == nil {
			return value.Undefined, nil
		}
		if res, ferr = r.raw(out); ferr != nil {
			return value.Undefined, r.toThrow(ferr)
		}
		return res, nil
	}
}

// localOf is v as a local of the innermost host call, whose body is kind (lent or scoped): a direct
// call, where a method value picked once would be an indirect one per value.
func (r *Runtime) localOf(kind body, v value.Value) Value {
	if plain>>v.Kind&1 != 0 {
		return Value{r: r, v: v}
	}
	return r.localSlow(kind, v)
}

// localsOf appends to dst each of args as localOf makes it, the args on the local stack in one push.
func (r *Runtime) localsOf(kind body, dst []Value, args []value.Value) []Value {
	if len(args) == 0 {
		return dst
	}
	base := r.vm.PushHostLocals(args)
	n := len(dst)
	dst = slices.Grow(dst, len(args))[:n+len(args)]
	out := dst[n:]
	recs := lentRecs[:]
	if kind != lentBody {
		for len(r.localRecs) < base+len(args) {
			r.localRecs = append(r.localRecs, &pin{local: int32(len(r.localRecs)) + 1})
		}
		if ZZStrictLocals {
			for i := range args {
				r.localRecs[base+i] = &pin{local: int32(base+i) + 1}
			}
		}
		recs = r.localRecs[base:]
	} else if len(args) > len(recs) {
		recs = slices.Repeat(recs[:1], len(args))
	}
	recs = recs[:len(args)]
	for i, a := range args {
		var p *pin
		if needsPin(a) {
			p = recs[i]
		} else if a.Kind == value.KindSmi {
			a = a.SmiToNumber()
		}
		out[i] = Value{r: r, v: a, p: p}
	}
	return dst
}

// CallFunc runs fn, the Go body of a host function, with this and args as a scoped host function's
// call passes them: Arguments is a window of the runtime's argument stack, valid during the call and
// cleared after it, so the caller's args stay on its own stack.
func (r *Runtime) CallFunc(fn Func, this Value, args ...Value) (Value, error) {
	top := len(r.args)
	r.args = append(r.args, args...)
	v, err := fn(FunctionCall{This: this, Arguments: r.args[top:len(r.args):len(r.args)]})
	clear(r.args[top:])
	r.args = r.args[:top]
	return v, err
}

// lentRecs is lentRec once for each argument of a lent body's call of up to its length.
var lentRecs = [...]*pin{lentRec, lentRec, lentRec, lentRec, lentRec, lentRec, lentRec, lentRec}

// localSlow is localOf of a Smi or of a value that references the heap.
func (r *Runtime) localSlow(kind body, v value.Value) Value {
	if !needsPin(v) {
		return Value{r: r, v: v.SmiToNumber()}
	}
	if kind == lentBody {
		r.vm.PushHostLocal(v)
		return Value{r: r, v: v, p: lentRec}
	}
	return r.local(v)
}

// scoped is v as a local of the innermost scoped host call when it references the heap.
func (r *Runtime) scoped(v value.Value) Value {
	if v.IsSmi() {
		v = v.SmiToNumber()
	}
	if !needsPin(v) {
		return Value{r: r, v: v}
	}
	return r.local(v)
}

// thrown is the VM's form of a JS throw of v.
func (r *Runtime) thrown(v Value) error {
	raw, err := r.raw(v)
	if err != nil {
		return ErrForeignValue
	}
	return &jsruntime.ThrownError{Value: raw}
}

func (r *Runtime) fromPanic(p any) error {
	switch x := p.(type) {
	case *Exception:
		return r.thrown(x.val)
	case Value:
		return r.thrown(x)
	case *EngineError:
		return x.Err
	}
	if isFault(p) {
		return r.fault(p).Err
	}
	return fmt.Errorf("js: host function panicked: %v\n%s", p, debug.Stack())
}

// asHostCode runs fn, the embedder's Go the VM calls other than as a host function (a hook, a module
// host, a data property's accessor), counted in the call depth, so what it calls into JS drains no
// jobs. The depth and the bodies are put back also when fn panics, or recovered a panic out of the JS
// it called.
func (r *Runtime) asHostCode(fn func()) {
	depth, frames := r.depth, len(r.bodies)
	r.depth++
	defer func() { r.depth, r.bodies = depth, r.bodies[:frames] }()
	fn()
}

// NewFunction makes a callable host function with the given name. It returns ErrOutOfMemory on a full
// arena.
func (r *Runtime) NewFunction(name string, fn Func) (Value, error) {
	return r.newHostFunction(name, r.hostFunc(fn, false))
}

// NewScopedFunction is NewFunction for a host function whose Values are local to each call, V8's
// HandleScope: its receiver, its arguments and every Value its body makes are rooted until the call
// returns, with no pin and no allocation. A Value the body keeps for later, in Go state or a Go
// closure, it makes a pinned Value with Keep. The Arguments slice too is valid only during the call.
func (r *Runtime) NewScopedFunction(name string, fn Func) (Value, error) {
	return r.newDirectFunction(name, r.scopedHostFunc(fn, false), &direct{fn: fn, kind: scopedBody})
}

// A direct is the body of a scoped or lent host function, which a call from Go runs itself
// (callDirect).
type direct struct {
	fn   Func
	kind body
}

// newDirectFunction makes h the host function name, with d its body for a call from Go.
func (r *Runtime) newDirectFunction(name string, h jsruntime.HostFunc, d *direct) (Value, error) {
	f, err := r.newHostFunction(name, h)
	if err == nil {
		r.vm.SetHostBody(f.v, d)
	}
	return f, err
}

// directOf is the body of fn, a function of r, when a call of it with this from the body of a host
// call runs it itself (callDirect): fn is a scoped or lent host function, nil otherwise.
func (r *Runtime) directOf(fn, this Value) *direct {
	if !r.faultOn || r.faultErr != nil || this.r != r && this.r != nil || ZZStrictLocals {
		return nil
	}
	d, _ := r.vm.HostBody(fn.val()).(*direct)
	return d
}

// callDirect is Call of the scoped or lent host function fn, whose body is d, from the body of a host
// call: what a call of fn does around its body (VM.EnterHostCall) with the body run here, the
// receiver and the arguments handed over as they are, not made the engine's values and Values again.
func (r *Runtime) callDirect(d *direct, fn, this Value, args []Value) (Value, error) {
	for i := range args {
		if args[i].r != r && args[i].r != nil {
			return r.callAny(fn, this, args)
		}
	}
	if this.r == nil {
		this = Value{r: r, v: value.Undefined}
	}
	t := this.val()
	entry := r.enterJS()
	var hc jsruntime.HostCall
	if err := r.vm.EnterHostCall(&hc, fn.v, t); err != nil {
		r.leaveJS(entry)
		return Value{}, r.convertErr(err)
	}
	locals, argTop, frames := r.vm.HostLocalCount(), len(r.args), len(r.bodies)
	for _, a := range args {
		if a.r == nil {
			a = Value{r: r, v: value.Undefined}
		}
		r.args = append(r.args, a)
	}
	r.bodies = append(r.bodies, d.kind)
	depth := r.depth
	r.depth++
	out, panicked, ferr := r.runDirect(d, FunctionCall{This: this, Arguments: r.args[argTop:len(r.args):len(r.args)]})
	r.depth = depth
	var res value.Value
	if ferr == nil {
		res, ferr = r.raw(out)
	}
	if ferr != nil && !panicked {
		ferr = r.toThrow(ferr) // while the body's locals, which a throw's value may be, are live
	}
	r.bodies = r.bodies[:frames]
	r.args = r.args[:argTop]
	r.vm.TruncateHostLocals(locals)
	r.vm.EndHostCall(&hc)
	r.leaveJS(entry)
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	if ferr != nil {
		return Value{}, r.convertErr(ferr)
	}
	return r.wrap(res)
}

// runDirect runs d's body as the VM's call of a host function does (localHostFunc): a body that
// throws by panicking gives back what that call would have thrown, converted while the body's locals
// are live, so the direct call ends as the VM's would and Call returns the throw as its error.
func (r *Runtime) runDirect(d *direct, call FunctionCall) (out Value, panicked bool, err error) {
	defer func() {
		if p := recover(); p != nil {
			out, panicked, err = Value{}, true, r.fromPanic(p)
		}
	}()
	out, err = d.fn(call)
	return out, false, err
}

// newHostFunction makes a function named name for a host function in the VM's form.
func (r *Runtime) newHostFunction(name string, h jsruntime.HostFunc) (Value, error) {
	return r.newFastHostFunction(name, h, nil)
}

// newFastHostFunction is newHostFunction for a function with a fast variant (nil for none).
func (r *Runtime) newFastHostFunction(name string, h jsruntime.HostFunc, fast jsruntime.FastHostFunc) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) {
		mark := r.vm.HostFuncCount()
		v, err := r.wrapErr(r.newNamedFastHost(name, h, fast))
		if err != nil {
			r.vm.TruncateHostFuncs(mark)
		}
		return v, err
	})
}

// NewMethod makes a host function `new` refuses, with its own length and then name, as V8's
// Function::New with ConstructorBehavior::kThrow makes one (node's SetMethod).
func (r *Runtime) NewMethod(name string, length int, fn Func) (Value, error) {
	f, err := r.NewFunction(name, fn)
	if err != nil {
		return Value{}, err
	}
	return r.asMethod(f, length)
}

// NewScopedMethod is NewMethod for a scoped host function (NewScopedFunction).
func (r *Runtime) NewScopedMethod(name string, length int, fn Func) (Value, error) {
	f, err := r.NewScopedFunction(name, fn)
	if err != nil {
		return Value{}, err
	}
	return r.asMethod(f, length)
}

// NewLentFunction makes a lent host function, the raw mode of docs/70 for the Value API: the
// receiver, the arguments and every Value its body makes are the engine's values lent to the call,
// rooted until it returns, with no handle behind them. It is NewScopedFunction without the check on
// each use that a local was not kept past its call; the rule is the same (Keep what Go keeps), and
// under ZZStrictLocals a lent function is a scoped one, so the tests still catch a kept Value.
func (r *Runtime) NewLentFunction(name string, fn Func) (Value, error) {
	return r.newDirectFunction(name, r.lentHostFunc(fn, false), &direct{fn: fn, kind: lentBody})
}

// NewLentMethod is NewScopedMethod in lent mode (NewLentFunction).
func (r *Runtime) NewLentMethod(name string, length int, fn Func) (Value, error) {
	f, err := r.NewLentFunction(name, fn)
	if err != nil {
		return Value{}, err
	}
	return r.asMethod(f, length)
}

// asMethod gives the host function f its length and makes `new` refuse it.
func (r *Runtime) asMethod(f Value, length int) (Value, error) {
	x, err := r.raw(f)
	if err != nil {
		return Value{}, err
	}
	if err := r.opErr(func() error { return r.vm.SetFunctionLength(x, float64(length)) }); err != nil {
		return Value{}, err
	}
	r.vm.MarkNonConstructor(x)
	return f, nil
}

// newNamedHost registers h and gives it length 0 and name, both own as on every V8 function (an
// empty name included); on failure the registration is rolled back.
func (r *Runtime) newNamedHost(name string, h jsruntime.HostFunc) (value.Value, error) {
	return r.newNamedFastHost(name, h, nil)
}

// newNamedFastHost is newNamedHost for a function with a fast variant (nil for none).
func (r *Runtime) newNamedFastHost(name string, h jsruntime.HostFunc, fast jsruntime.FastHostFunc) (value.Value, error) {
	mark := r.vm.HostFuncCount()
	f, err := r.vm.DefineCallback(h, fast)
	if err == nil {
		err = r.nameFunction(f, name)
	}
	if err != nil {
		r.vm.TruncateHostFuncs(mark)
		return value.Undefined, err
	}
	return f, nil
}

// newFunctionRaw registers fn and names it; on failure the registration is rolled back.
func (r *Runtime) newFunctionRaw(name string, fn Func) (value.Value, error) {
	mark := r.vm.HostFuncCount()
	f, err := r.vm.DefineCallback(r.hostFunc(fn, false), nil)
	if err == nil && name != "" {
		err = r.nameFunction(f, name)
	}
	if err != nil {
		r.vm.TruncateHostFuncs(mark)
		return value.Undefined, err
	}
	return f, nil
}

// nameFunction gives the host function f an own length 0 and name, configurable only.
func (r *Runtime) nameFunction(f value.Value, name string) error {
	n, err := r.str(name)
	if err != nil {
		return err
	}
	return r.vm.SetFunctionMeta(f, n, 0)
}

// makeConstructor names the host function f and gives it a prototype object whose constructor is f,
// as a class has; an API function (api) also owns arguments and caller, null, between its name and
// its prototype.
func (r *Runtime) makeConstructor(f value.Value, name string, api bool) error {
	if err := r.nameFunction(f, name); err != nil {
		return err
	}
	if api {
		for _, k := range []string{"arguments", "caller"} {
			key, err := r.str(k)
			if err != nil {
				return err
			}
			if err := r.vm.DefineOwnProperty(f, key, jsruntime.PropertyDescriptor{Value: value.Null, HasValue: true,
				HasWritable: true, HasEnumerable: true, HasConfigurable: true}); err != nil {
				return err
			}
		}
	}
	return r.vm.MakeConstructor(f)
}

// MakeConstructor gives the host function f the length and the prototype a function expression of
// that length is born with: SetFunctionLength(f, length), then MakeConstructor(f), whose prototype is
// an ordinary object with f as its constructor.
func (r *Runtime) MakeConstructor(f Value, length int) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	x, err := r.raw(f)
	if err != nil {
		return err
	}
	if !x.IsFunction() {
		return r.ThrowTypeError("MakeConstructor: not a function")
	}
	return r.opErr(func() error {
		if err := r.vm.SetFunctionLength(x, float64(length)); err != nil {
			return err
		}
		return r.vm.MakeConstructor(x)
	})
}

// NewConstructor makes a constructor named name, shaped as a strict function declaration (own length,
// name and prototype): `new` gives fn a fresh This whose prototype is newTarget.prototype, and
// ctor.prototype is an ordinary object to put methods on. fn sees NewTarget undefined on a plain
// call; returning an object from fn replaces This as the result, as in JS. A nil fn is a V8
// FunctionTemplate without a call handler, whose function returns This (the global object on a plain
// call) and is an API function, as NewAPIConstructor's. It returns ErrOutOfMemory on a full arena.
func (r *Runtime) NewConstructor(name string, fn Func) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) { return r.newConstructor(name, fn, pinnedBody, fn == nil) })
}

// NewScopedConstructor is NewConstructor for a scoped host function (NewScopedFunction).
func (r *Runtime) NewScopedConstructor(name string, fn Func) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) { return r.newConstructor(name, fn, scopedBody, fn == nil) })
}

// NewLentConstructor is NewScopedConstructor in lent mode (NewLentFunction).
func (r *Runtime) NewLentConstructor(name string, fn Func) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) { return r.newConstructor(name, fn, lentBody, fn == nil) })
}

// NewAPIConstructor is NewConstructor as V8's FunctionTemplate makes the constructor: an API function,
// which also owns arguments and caller, both null, as a sloppy function's.
func (r *Runtime) NewAPIConstructor(name string, fn Func) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) { return r.newConstructor(name, fn, pinnedBody, true) })
}

// NewScopedAPIConstructor is NewAPIConstructor for a scoped host function (NewScopedFunction).
func (r *Runtime) NewScopedAPIConstructor(name string, fn Func) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) { return r.newConstructor(name, fn, scopedBody, true) })
}

// newConstructor makes the constructor name running fn in a body of kind pinnedBody, scopedBody or
// lentBody, an API function when api.
func (r *Runtime) newConstructor(name string, fn Func, kind body, api bool) (Value, error) {
	if fn == nil {
		fn = func(call FunctionCall) (Value, error) {
			if call.This.IsNullish() {
				return r.GlobalObject()
			}
			return call.This, nil
		}
	}
	h := r.hostFunc(fn, true)
	switch kind {
	case scopedBody:
		h = r.scopedHostFunc(fn, true)
	case lentBody:
		h = r.lentHostFunc(fn, true)
	}
	return r.newHostConstructor(name, h, nil, api)
}

// newHostConstructor makes h the constructor name, with fast its calls' fast variant when not nil,
// an API function when api.
func (r *Runtime) newHostConstructor(name string, h jsruntime.HostFunc, fast jsruntime.FastHostFunc, api bool) (Value, error) {
	mark := r.vm.HostFuncCount()
	f, err := r.vm.DefineCallback(h, fast)
	if err != nil {
		return Value{}, r.convertErr(err)
	}
	if err := r.makeConstructor(f, name, api); err != nil {
		r.vm.TruncateHostFuncs(mark)
		return Value{}, r.convertErr(err)
	}
	v, err := r.wrap(f)
	if err != nil {
		r.vm.TruncateHostFuncs(mark)
	}
	return v, err
}

// ── globals and constructors of values ─────────────────────────────────────────────────────────

// GlobalObject returns globalThis. It returns ErrOutOfMemory on a full arena.
func (r *Runtime) GlobalObject() (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.wrap(r.vm.GlobalThis())
}

// Get reads a global binding: a property of the global object, or else a global let/const/class.
// It returns undefined when there is none, or when reading it throws; an engine fault
// (ErrOutOfMemory) is returned.
func (r *Runtime) Get(name string) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	g := r.vm.GlobalThis()
	var v value.Value
	has, err := r.vm.HasProperty(g, name)
	switch {
	case err == nil && has:
		v, err = r.vm.GetProperty(g, name)
	case !isIdentifier(name):
		return Value{}, nil
	default:
		var bound bool
		if v, bound, err = r.vm.GlobalLexical(name); err == nil && !bound {
			return Value{}, nil
		}
	}
	if err != nil {
		var ex *Exception
		if err = r.convertErr(err); errors.As(err, &ex) {
			return Value{}, nil
		}
		return Value{}, err
	}
	return r.wrap(v)
}

// Set binds a global: a writable, configurable property of the global object. v goes through ToValue.
func (r *Runtime) Set(name string, v any) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	x, err := r.ToValue(v)
	if err != nil {
		return err
	}
	return r.convertErr(r.vm.DefineGlobal(name, x.val()))
}

// NewObject returns a new plain object. It returns ErrOutOfMemory on a full arena.
func (r *Runtime) NewObject() (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) { return r.wrapErr(r.vm.NewObject()) })
}

// NewIterResult returns a new iterator result { value: v, done } (CreateIterResultObject), made
// with its two properties in place and no property set run. It returns ErrOutOfMemory on a full
// arena.
func (r *Runtime) NewIterResult(v Value, done bool) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	x, err := r.raw(v)
	if err != nil {
		return Value{}, err
	}
	res, err := r.alloc(func() (Value, error) { return r.wrapErr(r.vm.NewIterResult(x, done)) })
	v.keepAlive()
	return res, err
}

// NewArray returns a new array holding items. It returns ErrOutOfMemory on a full arena.
func (r *Runtime) NewArray(items ...Value) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	raw, top, err := r.rawArgs(items)
	if err != nil {
		return Value{}, err
	}
	defer r.popRaw(top)
	return r.alloc(func() (Value, error) { return r.wrapErr(r.newArrayRaw(raw)) })
}

// NewArrayLength is new Array(n) for a number n (V8's Array::New(isolate, length)): an array of
// length n with no elements, room made for a short one; a RangeError unless n is an array length.
func (r *Runtime) NewArrayLength(n float64) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) { return r.wrapErr(r.vm.NewArrayLength(n)) })
}

func (r *Runtime) newArrayRaw(items []value.Value) (value.Value, error) {
	return r.vm.NewArrayFromValues(items)
}

// NewPromise returns a pending promise and the functions settling it. resolve and reject may be
// called later, from the Runtime's goroutine (an event loop's RunOnLoop); outside a host function
// they drain the job queue, so the reactions run before they return (unless the Runtime was made
// WithManualJobs: then the reactions wait for the host's RunJobs). It returns ErrOutOfMemory on a full
// arena, and so may resolve and reject when converting their argument fails.
func (r *Runtime) NewPromise() (promise Value, resolve, reject func(v any) error, err error) {
	if r.faultErr != nil {
		return Value{}, nil, nil, r.faultErr
	}
	var parts [3]Value
	t, err := r.alloc(func() (Value, error) {
		p, res, rej, err := r.vm.NewPromiseCapability()
		if err != nil {
			return Value{}, r.convertErr(err)
		}
		for i, v := range []value.Value{p, res, rej} {
			if parts[i], err = r.wrap(v); err != nil {
				return Value{}, err
			}
		}
		return parts[0], nil
	})
	if err != nil {
		return Value{}, nil, nil, err
	}
	parts[0] = t
	settle := func(f Value) func(any) error {
		return func(v any) error {
			x, err := r.ToValue(v)
			if err != nil {
				return err
			}
			_, err = r.Call(f, Value{}, x)
			return err
		}
	}
	return parts[0], settle(parts[1]), settle(parts[2]), nil
}

// NewBigInt returns a BigInt with the value of n. It returns ErrOutOfMemory on a full arena.
func (r *Runtime) NewBigInt(n *big.Int) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) { return r.wrapErr(r.newBigIntRaw(n)) })
}

func (r *Runtime) newBigIntRaw(n *big.Int) (value.Value, error) {
	return r.vm.NewBigInt(n)
}

// errBufferTooLong is NewArrayBuffer's error for data past the 32-bit backing limit.
var errBufferTooLong = errors.New("ArrayBuffer length past the 4 GiB limit")

// NewArrayBuffer returns a new ArrayBuffer holding a copy of data. It returns ErrOutOfMemory on a full
// arena.
func (r *Runtime) NewArrayBuffer(data []byte) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	if uint64(len(data)) > math.MaxUint32 {
		return Value{}, &EngineError{errBufferTooLong}
	}
	ab, err := r.alloc(func() (Value, error) { return r.wrapErr(r.vm.NewArrayBuffer(uint32(len(data)))) })
	if err != nil {
		return Value{}, err
	}
	if b, ok := r.vm.BufferBytes(ab.val()); ok {
		copy(b, data)
	}
	return ab, nil
}

// SetPrepareStackTrace installs fn as the stack formatting callback (V8's
// SetPrepareStackTraceCallback): an error's stack, when first read, is fn(global, error, callSites),
// callSites being V8's CallSite objects for its frames. Undefined removes it.
func (r *Runtime) SetPrepareStackTrace(fn Value) {
	if r.faultErr != nil {
		return
	}
	r.vm.SetPrepareStackTrace(r.own(fn))
}

// A ThrowSite is a line of a script and a place on it: its script's name ("" for a script with no
// name: eval code, a Function's body, a JSON text), its line as a stack trace numbers it, its text,
// and the place in the text in UTF-16 code units from 0.
type ThrowSite = jsruntime.ThrowSite

// ThrowSite is where v was thrown, while no catch has taken that throw (V8's message location of a
// throw): the throw statement, the instruction that raised it, the call of the builtin that threw
// it, or the place in the text JSON.parse rejected. A throw that goes on through a builtin or out of
// a finally keeps its site.
func (r *Runtime) ThrowSite(v Value) (ThrowSite, bool) {
	if r.faultErr != nil {
		return ThrowSite{}, false
	}
	return r.vm.ThrowSite(r.own(v))
}

// ErrorSite is where a report of the error v points when no throw of it is known, a rejection's:
// the first frame of its stack trace that has a script (V8's ComputeLocationFromSimpleStackTrace).
func (r *Runtime) ErrorSite(v Value) (ThrowSite, bool) {
	if r.faultErr != nil {
		return ThrowSite{}, false
	}
	return r.vm.ErrorSite(r.own(v))
}

// CurrentSite is where a report of a value points when neither a throw of it nor its stack trace
// places it: the innermost frame a stack trace would show now, when its script's source is known
// (V8's ComputeLocation, which Exception::CreateMessage falls back to).
func (r *Runtime) CurrentSite() (ThrowSite, bool) {
	if r.faultErr != nil {
		return ThrowSite{}, false
	}
	return r.vm.CurrentSite()
}

// ErrorFrames returns the frames of the Error v's stack (those Error.captureStackTrace last took for
// it, else those it recorded when it was created), rendered the way its "stack" renders them after
// the header line ("\n    at f (file.js:1:2)" per frame). ok is false when v is not an Error. A host
// building its own header (Node's "TypeError [CODE]: message") puts it in front of these.
func (r *Runtime) ErrorFrames(v Value) (string, bool) {
	if r.faultErr != nil {
		return "", false
	}
	return r.vm.ErrorStackFrames(r.own(v))
}

// ConstructorName is the name of the object v's constructor as V8's Object::GetConstructorName
// finds it, running no JS: the function v was made by, an own @@toStringTag or a data "constructor"
// on its prototype chain, else its class name ("Object").
func (r *Runtime) ConstructorName(v Value) string {
	if r.faultErr != nil {
		return ""
	}
	return r.vm.ConstructorName(r.own(v))
}

// SetClassName names the objects of prototype proto name, as V8 names the instances of a
// FunctionTemplate whose class name is name (v8::FunctionTemplate::SetClassName): ConstructorName
// is name, and so is the type of a method call on them in a stack trace. It is for objects the host
// makes with prototype proto to stand for those a function of its JS library makes, such as the
// generator objects of an async generator function it implements, named by that function.
func (r *Runtime) SetClassName(proto Value, name string) error {
	p, err := r.raw(proto)
	if err != nil {
		return err
	}
	return r.opErr(func() error { return r.vm.SetClassName(p, name) })
}

// NoSideEffectsToString is a string for v that runs no JS (V8's Object::NoSideEffectsToString): a
// primitive's string, an error's "Name: message", else "#<Ctor>".
func (r *Runtime) NoSideEffectsToString(v Value) string {
	if r.faultErr != nil {
		return ""
	}
	return r.vm.NoSideEffectsToString(r.own(v))
}

// StackFrame is one frame of the call stack: its function's name ("" for top-level and anonymous
// code), its script's name and id (V8's StackFrame::GetScriptId: a host frame site's script has one
// too, shared by every site naming it), and its 1-based line and column (0 when unknown).
type StackFrame = jsruntime.StackFrame

// IncumbentGlobal is the global object of the context whose code is running: that of the innermost
// JS function on the stack, or of its script for top-level code, the running context's with none
// (V8's Isolate::GetIncumbentContext). A host function, which runs in the context it was made in,
// learns from it which context called it.
func (r *Runtime) IncumbentGlobal() (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.wrap(r.vm.IncumbentGlobal())
}

// SetCaptureStackTraceForUncaughtExceptions is V8's Isolate::SetCaptureStackTraceForUncaughtExceptions:
// with capture, the messages of the throws and the errors from now on keep a stack trace of up to
// limit frames (MessageStack).
func (r *Runtime) SetCaptureStackTraceForUncaughtExceptions(capture bool, limit int) {
	r.vm.SetCaptureStackTraceForUncaughtExceptions(capture, limit)
}

// MessageStack is the stack trace of V8's message of v (Message::GetStackTrace), false when
// SetCaptureStackTraceForUncaughtExceptions has messages keep none: an Error's own, taken as it was
// made or by Error.captureStackTrace; else, when v is thrown (a message of its throw), the stack it was
// thrown on; else the stack now, as Exception::CreateMessage makes one of a value nothing threw.
func (r *Runtime) MessageStack(v Value, thrown bool) ([]StackFrame, bool) {
	if r.faultErr != nil {
		return nil, false
	}
	return r.vm.MessageStack(r.own(v), thrown)
}

// CurrentStack is the JS call stack now, innermost frame first, at most limit frames (V8's
// StackTrace::CurrentStackTrace).
func (r *Runtime) CurrentStack(limit int) []StackFrame {
	if r.faultErr != nil {
		return nil
	}
	return r.vm.CurrentStack(limit)
}

// FunctionSource is where a JS function is defined: the name of the script whose source defines
// it, the function's name as its stack frames show it, and the offset in that source, in UTF-16
// code units, of where V8 starts the function: its parameter list's opening parenthesis, or for an
// arrow function of one bare parameter, that parameter.
type FunctionSource = jsruntime.FunctionSource

// FunctionSource is where function fn is defined, a bound function's target's for one (V8's
// Function::GetScriptOrigin, GetDebugName and GetScriptStartPosition). ok is false for a value that
// is not a function a script defined, such as a host function.
func (r *Runtime) FunctionSource(fn Value) (FunctionSource, bool) {
	if r.faultErr != nil {
		return FunctionSource{}, false
	}
	return r.vm.FunctionSource(r.own(fn))
}

// FunctionSourceMappingURL is the `//# sourceMappingURL=` comment of the script that defines fn, a
// bound function's target (V8's Function::GetScriptOrigin().SourceMapUrl()): "" for none, or for a
// value that is not a function a script defined.
func (r *Runtime) FunctionSourceMappingURL(fn Value) string {
	if r.faultErr != nil {
		return ""
	}
	return r.vm.FunctionSourceMappingURL(r.own(fn))
}

// FrameSite is a call a function of the host's own JS library makes, a frame InFrame shows.
type FrameSite struct{ id uint32 }

// FrameSite is the site of the call function name of script makes at line and column (1-based; 0 for
// a frame that shows no position): node's emit calling its listener is ("emit", "node:events", 507,
// 28).
func (r *Runtime) FrameSite(name, script string, line, column int) FrameSite {
	return FrameSite{r.vm.HostSite(name, script, line, column)}
}

// ConstructFrameSite is FrameSite for a constructor new called: InFrame at it shows "new name
// (script:line:column)", as V8 shows node's `new Event` frame ("Event", "node:internal/event_target",
// 116, 13). this is the object being made.
func (r *Runtime) ConstructFrameSite(name, script string, line, column int) FrameSite {
	return FrameSite{r.vm.HostConstructSite(name, script, line, column)}
}

// MethodFrameSite is FrameSite for a function installed as the method key method, not under its
// name: a method call of it shows as "Type.name [as method]", as V8 shows node's Transform.prototype
// ._final, the function final.
func (r *Runtime) MethodFrameSite(name, method, script string, line, column int) FrameSite {
	return FrameSite{r.vm.HostMethodSite(name, method, script, line, column)}
}

// CalleeFrameSite is FrameSite for a function whose frames V8 names as it names a JS function's: by
// the function itself, its "name" when a script set one to a string (node's timerify defines its
// functions' "name" as "timerified f"). InFrameOf with that function as callee shows "name
// (script:line:column)"; construct makes the frame "new name".
func (r *Runtime) CalleeFrameSite(script string, line, column int, construct bool) FrameSite {
	return FrameSite{r.vm.HostCalleeSite(script, line, column, construct)}
}

// InFrame runs fn as the host's own JS function would run at site with receiver this (the zero Value
// for none): stack traces taken while it runs show "at Type.name (script:line:column)" above the JS
// frames below it and below the JS frames fn enters, the receiver's type naming a method call as V8
// names one. It is for host code that implements a function of the host's library, so that what JS
// sees of the stack is what that function written in JS would have shown. The function is strict, as
// a library's JS is: the stack trace API shows the receiver and function of no frame from it down.
func (r *Runtime) InFrame(site FrameSite, this Value, fn func() error) error {
	return r.InFrameOf(site, this, Value{}, fn)
}

// InFrameOf is InFrame for the frame of callee, the host function being called (the zero Value when
// not known): its method call is named as V8 names one, by the key the receiver's prototype chain
// holds callee under ("Object.readFileSync [as read]"), and Error.captureStackTrace(e, callee) leaves
// out the frames from it up. With no callee the site's method key names it.
func (r *Runtime) InFrameOf(site FrameSite, this, callee Value, fn func() error) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	recv, err := r.raw(this)
	if err != nil {
		return err
	}
	fnObj, err := r.raw(callee)
	if err != nil {
		return err
	}
	if !fnObj.IsFunction() {
		fnObj = value.Undefined
	}
	r.vm.PushHostFrame(site.id, recv, fnObj)
	defer r.vm.PopHostFrame()
	err = fn()
	if err != nil {
		r.noteHostThrow(err)
	}
	return err
}

// noteHostThrow places err, a throw leaving the innermost host frame, at that frame's site, unless
// it goes on with a throw JS made (jsruntime.VM.NoteHostThrow).
func (r *Runtime) noteHostThrow(err error) {
	var ex *Exception
	if errors.As(err, &ex) {
		if ex.val.r == r {
			if v, err := r.raw(ex.val); err == nil {
				r.vm.NoteHostThrow(v)
			}
		}
		return
	}
	var te *jsruntime.ThrownError
	if errors.As(err, &te) {
		r.vm.NoteHostThrow(te.Value)
	}
}

// MoveFrame moves the innermost InFrame frame to site, another call its function makes.
func (r *Runtime) MoveFrame(site FrameSite) { r.vm.MoveHostFrame(site.id) }

// SetCallFrame gives host function fn, whose fast path (SetFastPath) calls a function in place as
// Function.prototype.call's does, the frame of site for that call: a stack trace shows it, with the
// call's receiver, between the called function's frame and its caller's, as it shows the frame of
// fn's Go making the call in InFrame(site, this, ...).
func (r *Runtime) SetCallFrame(fn Value, site FrameSite) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	f, err := r.raw(fn)
	if err != nil {
		return err
	}
	if !f.IsFunction() {
		return r.ThrowTypeError("SetCallFrame: not a function")
	}
	r.vm.SetCallFrame(f, site.id)
	return nil
}

// AsyncFrame marks st as the state of host code that implements an async function of the host's own
// JS library, parked at the await at site with receiver this (the zero Value for none), the promise
// the function returned being promise. A trace that meets a reaction React made with st as its one
// argument shows "at async Type.name (script:line:column)" there and goes on along promise's
// reactions, as V8's async trace goes through the await of an async function written in JS; a trace
// taken while such a reaction runs goes on from promise, as from a resumed async function's. Marking
// st again moves it to another await; the zero FrameSite unmarks it, for a wait that is no await (a
// promise's then).
func (r *Runtime) AsyncFrame(st Value, site FrameSite, this, promise Value) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	s, err := r.raw(st)
	if err != nil {
		return err
	}
	recv, err := r.raw(this)
	if err != nil {
		return err
	}
	p, err := r.raw(promise)
	if err != nil {
		return err
	}
	return r.convertErr(r.vm.SetHostAsync(s, site.id, recv, p))
}

// PromiseState is a promise's [[PromiseState]].
type PromiseState int

const (
	PromisePending PromiseState = iota
	PromiseFulfilled
	PromiseRejected
)

// ContinuationData is the continuation-preserved data current now (V8's
// ContinuationPreservedEmbedderData): every promise reaction captures the value current when it is
// made and runs with it restored. Node's AsyncContextFrame is built on it.
func (r *Runtime) ContinuationData() (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.wrap(r.vm.ContinuationData())
}

// SetContinuationData makes v the current continuation-preserved data.
func (r *Runtime) SetContinuationData(v Value) { r.vm.SetContinuationData(r.own(v)) }

// PromiseState returns the state of the promise v and its result (undefined while pending), read
// from its internal slots: nothing runs, and a rejection is not marked handled. ok is false when v
// is not a promise. Wrapping the result can fail (ErrOutOfMemory).
func (r *Runtime) PromiseState(v Value) (state PromiseState, result Value, ok bool, err error) {
	if r.faultErr != nil {
		return 0, Value{}, false, r.faultErr
	}
	s, res, ok := r.vm.PromiseState(r.own(v))
	if !ok {
		return 0, Value{}, false, nil
	}
	switch s {
	case value.PromiseFulfilled:
		state = PromiseFulfilled
	case value.PromiseRejected:
		state = PromiseRejected
	}
	if result, err = r.wrap(res); err != nil {
		return 0, Value{}, false, err
	}
	return state, result, true, nil
}

// ProxyParts returns the target and handler of the Proxy v without running a trap; both are null
// for a revoked proxy. ok is false when v is not a Proxy. Wrapping them can fail (ErrOutOfMemory).
func (r *Runtime) ProxyParts(v Value) (target, handler Value, ok bool, err error) {
	if r.faultErr != nil {
		return Value{}, Value{}, false, r.faultErr
	}
	t, h, ok := r.vm.ProxyParts(r.own(v))
	if !ok {
		return Value{}, Value{}, false, nil
	}
	if target, err = r.wrap(t); err != nil {
		return Value{}, Value{}, false, err
	}
	if handler, err = r.wrap(h); err != nil {
		return Value{}, Value{}, false, err
	}
	return target, handler, true, nil
}

// IsProxy reports whether v is a Proxy, revoked or not (V8's Value::IsProxy).
func (r *Runtime) IsProxy(v Value) bool {
	if r.faultErr != nil {
		return false
	}
	_, _, ok := r.vm.ProxyParts(r.own(v))
	return ok
}

// IsArgumentsObject reports whether v is an arguments object.
func (r *Runtime) IsArgumentsObject(v Value) bool {
	if r.faultErr != nil {
		return false
	}
	return r.vm.IsArgumentsObject(r.own(v))
}

// IsModuleNamespace reports whether v is a module namespace object.
func (r *Runtime) IsModuleNamespace(v Value) bool {
	if r.faultErr != nil {
		return false
	}
	return r.vm.IsModuleNamespace(r.own(v))
}

// InternalClass names the internal state the object v carries ("Date", "Map", "Generator",
// "ArrayIterator", "Proxy", "Function", ...), or "" for an ordinary object and for a primitive.
func (r *Runtime) InternalClass(v Value) string {
	if r.faultErr != nil {
		return ""
	}
	return r.vm.InternalClass(r.own(v))
}

// CollectionKind is what CollectionEntries found v to be.
type CollectionKind int

const (
	CollectionNone        CollectionKind = jsruntime.CollNone
	CollectionMap         CollectionKind = jsruntime.CollMap
	CollectionSet         CollectionKind = jsruntime.CollSet
	CollectionWeakMap     CollectionKind = jsruntime.CollWeakMap
	CollectionWeakSet     CollectionKind = jsruntime.CollWeakSet
	CollectionMapIterator CollectionKind = jsruntime.CollMapIterator
	CollectionSetIterator CollectionKind = jsruntime.CollSetIterator
)

// CollectionEntries reads the live entries of a Map, Set, WeakMap or WeakSet, or the entries a Map
// or Set Iterator has yet to yield, without running any JS or advancing the iterator. Entries of a
// map, and of an entries iterator, come as key, value pairs flattened into one list (pairs true).
// kind is CollectionNone, with no entries, for any other value. Wrapping the entries can fail
// (ErrOutOfMemory).
func (r *Runtime) CollectionEntries(v Value) (entries []Value, pairs bool, kind CollectionKind, err error) {
	if r.faultErr != nil {
		return nil, false, 0, r.faultErr
	}
	raw, pairs, k := r.vm.CollectionEntries(r.own(v))
	entries = make([]Value, len(raw))
	for i, e := range raw { // the collection v holds keeps them alive while they are wrapped
		if entries[i], err = r.wrap(e); err != nil {
			return nil, false, CollectionNone, err
		}
	}
	return entries, pairs, CollectionKind(k), nil
}

// Bytes returns the bytes of a TypedArray's view, or of a whole ArrayBuffer, ALIASING the buffer: a
// write through the slice writes the buffer. The slice is valid only until the next allocation or JS
// call; fetch it again after either.
func (r *Runtime) Bytes(v Value) ([]byte, bool) {
	if r.faultErr != nil {
		return nil, false
	}
	return r.vm.BufferBytes(r.own(v))
}

// Intrinsic returns one of the realm's intrinsics by V8's v8::Intrinsic name: "ArrayPrototype",
// "AsyncIteratorPrototype", "ErrorPrototype", "IteratorPrototype" or "ArrayProto_values", or
// "AsyncFunctionPrototype" (%AsyncFunction.prototype%), "AsyncGeneratorFunctionPrototype"
// (%AsyncGeneratorFunction.prototype%), "GeneratorFunctionPrototype" (%GeneratorFunction.prototype%)
// or "GeneratorPrototype" (%GeneratorPrototype%); undefined for another name.
func (r *Runtime) Intrinsic(name string) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) {
		v, ok := r.vm.Intrinsic(name)
		if !ok {
			return Value{}, nil
		}
		return r.wrap(v)
	})
}

// Symbol returns the well-known symbol Symbol[name] ("iterator", "toStringTag", ...). It returns
// ErrOutOfMemory on a full arena.
func (r *Runtime) Symbol(name string) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) {
		sym, ok, err := r.vm.WellKnownSymbol(name)
		if err != nil || !ok {
			return Value{}, r.convertErr(err)
		}
		return r.wrap(sym)
	})
}

// NewSymbol returns a fresh symbol with the given description. It returns ErrOutOfMemory on a full
// arena.
func (r *Runtime) NewSymbol(desc string) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) { return r.wrapErr(r.vm.NewSymbol(desc)) })
}

// NewPrivateSymbol makes a private symbol described desc, as V8's v8::Private: a property keyed by it
// is the object's own hidden element, reached only through the symbol, invisible to reflection, spread
// and proxies. It lives as long as the Runtime.
func (r *Runtime) NewPrivateSymbol(desc string) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) { return r.wrapErr(r.vm.NewPrivateSymbol(desc)) })
}

// InstanceOf is `v instanceof ctor`.
func (r *Runtime) InstanceOf(v, ctor Value) (bool, error) {
	if r.faultErr != nil {
		return false, r.faultErr
	}
	x, err := r.raw(v)
	if err != nil {
		return false, err
	}
	c, err := r.raw(ctor)
	if err != nil {
		return false, err
	}
	ok, err := r.vm.InstanceOf(x, c)
	return ok, r.convertErr(err)
}

// Equals is `a == b`, the abstract equality of the == operator (V8's Value::Equals): an object
// compared with a primitive is converted by ToPrimitive, which may run its valueOf or toString, and a
// throw from one of them is returned as its *Exception.
func (r *Runtime) Equals(a, b Value) (bool, error) {
	if r.faultErr != nil {
		return false, r.faultErr
	}
	x, err := r.raw(a)
	if err != nil {
		return false, err
	}
	y, err := r.raw(b)
	if err != nil {
		return false, err
	}
	var eq bool
	_, err = r.op(func() (value.Value, error) {
		var err error
		eq, err = r.vm.AbstractEquals(x, y)
		return value.Undefined, err
	})
	return eq, err
}

// ToPrimitive is ToPrimitive(v) with no hint, the conversion the + and == operators apply: a
// primitive is returned as it is; an object's Symbol.toPrimitive is called with "default", else its
// valueOf then its toString. A throw from one of them is returned as its *Exception. It is V8's
// Value::ToPrimitive but for one message: a Symbol.toPrimitive that is no function throws the
// operators' TypeError ("number 1 is not a function"), where V8's C++ conversions name the property.
func (r *Runtime) ToPrimitive(v Value) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	x, err := r.raw(v)
	if err != nil {
		return Value{}, err
	}
	if !x.IsObjectLike() {
		return v, nil
	}
	return r.op(func() (value.Value, error) { return r.vm.ToPrimitive(x) })
}

// ToNumeric is ToNumeric(v), the conversion the arithmetic operators apply (V8's
// Value::ToNumeric): a Number or a BigInt is returned as it is, an object goes through
// ToPrimitive with the hint "number" and a BigInt it gives stays one, and anything else becomes
// its ToNumber. A Symbol throws a TypeError; a throw from an object's conversion is returned as
// its *Exception.
func (r *Runtime) ToNumeric(v Value) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	x, err := r.raw(v)
	if err != nil {
		return Value{}, err
	}
	switch {
	case v.IsNumber(), v.IsBigInt():
		return v, nil
	case x.IsObjectLike(), x.IsSymbol():
		return r.op(func() (value.Value, error) { return r.vm.ToNumeric(x) })
	}
	return r.value(value.Number(r.vm.ToNumber(x))), nil
}

// LessThan is a < b, IsLessThan: both through ToPrimitive with the hint "number", a first; two
// strings compare by their code units, anything else by numeric value, a BigInt by its own; a NaN
// makes it false. A throw from a conversion is returned as its *Exception (V8's Object::LessThan).
func (r *Runtime) LessThan(a, b Value) (bool, error) { return r.relational(a, b, r.vm.LessThan) }

// GreaterThan is a > b, as LessThan is a < b, a converted first.
func (r *Runtime) GreaterThan(a, b Value) (bool, error) { return r.relational(a, b, r.vm.GreaterThan) }

// LessThanOrEqual is a <= b, as LessThan is a < b, a converted first: false when either is NaN.
func (r *Runtime) LessThanOrEqual(a, b Value) (bool, error) {
	return r.relational(a, b, r.vm.LessThanOrEqual)
}

// GreaterThanOrEqual is a >= b, as LessThan is a < b, a converted first: false when either is NaN.
func (r *Runtime) GreaterThanOrEqual(a, b Value) (bool, error) {
	return r.relational(a, b, r.vm.GreaterThanOrEqual)
}

func (r *Runtime) relational(a, b Value, op func(x, y value.Value) (bool, error)) (bool, error) {
	if r.faultErr != nil {
		return false, r.faultErr
	}
	x, err := r.raw(a)
	if err != nil {
		return false, err
	}
	y, err := r.raw(b)
	if err != nil {
		return false, err
	}
	var out bool
	err = r.opErr(func() (err error) {
		out, err = op(x, y)
		return err
	})
	return out, err
}

// Iterate collects the values an iterable yields ([...v]).
func (r *Runtime) Iterate(v Value) ([]Value, error) {
	if r.faultErr != nil {
		return nil, r.faultErr
	}
	x, err := r.raw(v)
	if err != nil {
		return nil, err
	}
	arr, err := r.op(func() (value.Value, error) { return r.vm.IterableToArray(x) })
	if err != nil {
		return nil, err
	}
	return r.arrayItems(arr.val())
}

// BreakLoop, returned by a ForOf or ForOfAt callback, ends the loop as `break` does: the iterator
// is closed with a normal completion, so a throw from its return() propagates, and the loop returns
// nil otherwise.
var BreakLoop = jsruntime.ErrBreak

// ForIn runs fn on each key `for (const key in v)` visits, in its order: the enumerable string keys
// of v and of its prototype chain (V8's Object::GetPropertyNames with its defaults), taken first, each
// visited only if v still has it when it comes up, as the statement does. BreakLoop from fn ends the
// loop; another error ends it and is returned.
func (r *Runtime) ForIn(v Value, fn func(key Value) error) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	x, err := r.raw(v)
	if err != nil {
		return err
	}
	return r.opCallback(func(e jsEntry) error {
		return r.vm.ForIn(x, func(key value.Value) error { return r.asCaller(e, key, fn) })
	})
}

// ArrayIterationIntact reports whether a for-of or a spread over an array the runtime made runs no
// JS, as V8's Protectors::IsArrayIteratorLookupChainIntact does: %Array.prototype%[@@iterator] and
// %ArrayIteratorPrototype%.next are the realm's own and no iterator has a return method. While it
// holds, a host function written as JS that spreads or loops over its own array may read the elements
// itself.
func (r *Runtime) ArrayIterationIntact() bool {
	return r.faultErr == nil && r.vm.ArrayIterationIntact()
}

// DefaultLocale is the locale Intl falls back to, the host's as ICU reads it (v8::Isolate::GetDefaultLocale):
// from Windows's user locale, else LC_ALL, LC_MESSAGES or LANG, "en-US" when they name none.
func (r *Runtime) DefaultLocale() string { return r.vm.DefaultLocale() }

// RegExpExecUnmodified reports whether RegExp.prototype.exec and test run on rx run no JS, as V8's
// RegExpUtils::IsUnmodifiedRegExp tells: rx is a RegExp of the running realm whose only own property
// is its lastIndex, holding a Number, and %RegExp.prototype%.exec is the realm's own. While it holds,
// a host function that tests its own RegExp may answer as the RegExp would.
func (r *Runtime) RegExpExecUnmodified(rx Value) bool {
	if r.faultErr != nil {
		return false
	}
	x, err := r.raw(rx)
	return err == nil && r.vm.RegExpExecUnmodified(x)
}

// RegExpReplaceUnmodified is RegExpExecUnmodified for RegExp.prototype[Symbol.replace], which reads
// rx's flags as well: %RegExp.prototype%'s flag getters are the realm's own too.
func (r *Runtime) RegExpReplaceUnmodified(rx Value) bool {
	if r.faultErr != nil {
		return false
	}
	x, err := r.raw(rx)
	return err == nil && r.vm.RegExpReplaceUnmodified(x)
}

// ForOf runs fn on each value an iterable yields, one after another as `for (const x of v)` does;
// an error from fn stops the loop and closes the iterator.
func (r *Runtime) ForOf(v Value, fn func(item Value) error) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	x, err := r.raw(v)
	if err != nil {
		return err
	}
	return r.opCallback(func(e jsEntry) error {
		return r.vm.ForOf(x, func(item value.Value) error { return r.asCaller(e, item, fn) })
	})
}

// ForOfNamed is ForOf of the expression name, as the code a host function stands for would write it:
// a v that is not iterable throws V8's "<name> is not iterable" (V8 names the iterable at its call
// site).
func (r *Runtime) ForOfNamed(v Value, name string, fn func(item Value) error) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	x, err := r.raw(v)
	if err != nil {
		return err
	}
	return r.opCallback(func(e jsEntry) error {
		return r.vm.ForOfNamed(x, name, func(item value.Value) error { return r.asCaller(e, item, fn) })
	})
}

// ForOfSites are a for-of loop's positions in a host function: where it gets the iterator, where it
// steps it, and where it closes it.
type ForOfSites struct{ Iterator, Next, Close FrameSite }

// ForOfAt is ForOf in an InFrame frame: the frame moves to at's sites as the loop gets its iterator,
// steps it and closes it, as V8 shows each part of a for-of at its own position. fn may move the
// frame to the calls it makes; the next step moves it back.
func (r *Runtime) ForOfAt(v Value, at ForOfSites, fn func(item Value) error) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	x, err := r.raw(v)
	if err != nil {
		return err
	}
	return r.opCallback(func(e jsEntry) error {
		return r.vm.ForOfMoving(x, at.Iterator.id, at.Next.id, at.Close.id, func(item value.Value) error {
			return r.asCaller(e, item, fn)
		})
	})
}

// arrayItems reads the elements of a plain array the helpers built; reading one runs no JS.
func (r *Runtime) arrayItems(arr value.Value) ([]Value, error) {
	n, err := r.vm.GetProperty(arr, "length")
	if err != nil {
		return nil, r.convertErr(err)
	}
	out := make([]Value, int(r.vm.ToNumber(n)))
	for i := range out {
		v, err := r.vm.GetProperty(arr, strconv.Itoa(i))
		if err != nil {
			return nil, r.convertErr(err)
		}
		if out[i], err = r.wrap(v); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ── Go data attached to the runtime and to objects ──────────────────────────────────────────────

// SetData stores host data on the Runtime under key (a module keeps its per-runtime state here). A
// Value is kept (Value.Keep), so a local stored here stays valid.
func (r *Runtime) SetData(key, v any) {
	if x, ok := v.(Value); ok {
		v = x.Keep()
	}
	r.data[dataKeyOf(key)] = v
	*r.dataSlot(key) = dataEntry{key: key, v: v, ok: true}
}

// Data returns what SetData stored under key.
func (r *Runtime) Data(key any) any {
	e := r.dataSlot(key)
	if e.ok && e.key == key {
		return e.v
	}
	v := r.data[dataKeyOf(key)]
	*e = dataEntry{key: key, v: v, ok: true}
	return v
}

// A dataEntry is a key and its data in Data's cache, which saves the common lookup, a module's of its
// state on each call, from hashing the key's type and value. Most keys are a struct{} type of their
// own, so the type picks the slot.
type dataEntry struct {
	key, v any
	ok     bool
}

func (r *Runtime) dataSlot(key any) *dataEntry {
	typ := uint64(uintptr((*[2]unsafe.Pointer)(unsafe.Pointer(&key))[0]))
	return &r.dataHot[typ*0x9E3779B97F4A7C15>>59]
}

// dataKey is a SetData key with its dynamic type. Go hashes an interface by its value alone, and all
// values of zero-size types (the struct{} key types modules use) hash alike: keyed by the bare key,
// every such key would share one probe sequence, each lookup comparing its way along it.
type dataKey struct {
	t   reflect.Type
	key any
}

func dataKeyOf(key any) dataKey { return dataKey{reflect.TypeOf(key), key} }

// SetHostData attaches Go data to the object obj, brand-checkably: HostData(obj) returns it, and
// nothing else answers to it, an object inheriting from obj included; nil data is none. The Go side
// is dropped once obj is collected: obj's data has an engine slot (VM.NewHostDataSlot) that the
// collection finding obj dead frees, as V8 frees an embedder's object from a weak handle's callback,
// with no JS run and no wait for a job. data must not hold a Value that reaches obj, since a held
// Value is a root and obj would then never be collected.
func (r *Runtime) SetHostData(obj Value, data any) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	o, err := r.raw(obj)
	if err != nil {
		return err
	}
	if !o.IsObjectLike() {
		return r.ThrowTypeError("SetHostData: not an object")
	}
	k, err := r.privSlot(hostDataKey)
	if err != nil {
		return r.engineErr(err)
	}
	if s, ok := r.vm.GetPrivateAt(o, k.ref, &k.at); ok && s.IsNumber() {
		r.hostData[int(s.Number())] = data
		return nil
	}
	r.dropDeadHostData()
	s := r.vm.NewHostDataSlot(o)
	if err := r.vm.SetPrivate(o, k.ref, value.Number(float64(s))); err != nil {
		r.vm.ReleaseHostDataSlot(s)
		return r.convertErr(err)
	}
	for int(s) >= len(r.hostData) {
		r.hostData = append(r.hostData, nil)
	}
	r.hostData[s] = data
	return nil
}

// dropDeadHostData drops the Go data of the objects collections found dead.
func (r *Runtime) dropDeadHostData() {
	for _, s := range r.vm.DeadHostData() {
		if int(s) < len(r.hostData) {
			r.hostData[s] = nil
		}
	}
	r.vm.FreeDeadHostData()
}

// HostData returns the Go data SetHostData attached to v itself.
func (r *Runtime) HostData(v Value) (any, bool) {
	if r.faultErr != nil {
		return nil, false
	}
	if !v.IsObject() {
		return nil, false
	}
	k, err := r.privSlot(hostDataKey)
	if err != nil {
		return nil, false
	}
	s, ok := r.vm.GetPrivateAt(v.val(), k.ref, &k.at)
	if !ok || !s.IsNumber() || int(s.Number()) >= len(r.hostData) {
		return nil, false
	}
	d := r.hostData[int(s.Number())]
	return d, d != nil
}

// NewHostObject returns a new object with the given prototype carrying data (see SetHostData). It
// returns ErrOutOfMemory on a full arena.
func (r *Runtime) NewHostObject(proto Value, data any) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	p, err := r.raw(proto)
	if err != nil {
		return Value{}, err
	}
	o, err := r.alloc(func() (Value, error) { return r.op(func() (value.Value, error) { return r.vm.ObjectCreate(p) }) })
	if err != nil {
		return Value{}, err
	}
	if err := r.SetHostData(o, data); err != nil {
		return Value{}, err
	}
	return o, nil
}

// ── conversion from Go ──────────────────────────────────────────────────────────────────────────

// ToValue converts a Go value: nil → null; Value; string; bool; every integer and float kind;
// *big.Int → BigInt; Func or func(FunctionCall) Value → a host function; error → Error. Through
// reflection (convert.go): a slice or array → array; a map → plain object (keys formatted with fmt);
// a struct or pointer to one → plain object of its exported fields, named by a `js:"name"` tag when
// present (`js:"-"` skips one); time.Time → Date; any other func → a host function converting its
// arguments with ExportTo and returning its result (a trailing error result throws). Containers are
// COPIED: a later change on either side is not seen by the other. A type with no JS form (a channel,
// a complex number) is an error. It returns ErrOutOfMemory on a full arena; the host functions a
// failed conversion registered are dropped again.
func (r *Runtime) ToValue(x any) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	switch v := x.(type) {
	case float64:
		return Value{r: r, v: value.Number(v)}, nil
	case int:
		return Value{r: r, v: value.Number(float64(v))}, nil
	case bool:
		return Value{r: r, v: value.Bool(v)}, nil
	case nil:
		return Value{r: r, v: value.Null}, nil
	case string:
		return r.String(v)
	}
	r.maybeCollect()
	return r.toValue(x)
}

func (r *Runtime) toValue(x any) (Value, error) {
	r.vm.HoldCollection()
	defer r.vm.ReleaseCollection()
	mark := r.vm.HostFuncCount()
	v, err := r.wrapErr(r.toRaw(x))
	if err != nil {
		r.vm.TruncateHostFuncs(mark)
	}
	return v, err
}

// ── internals ──────────────────────────────────────────────────────────────────────────────────

func (r *Runtime) str(s string) (value.Value, error) { return r.vm.AllocString(s) }

func (r *Runtime) wrapErr(v value.Value, err error) (Value, error) {
	if err != nil {
		return Value{}, r.convertErr(err)
	}
	return r.wrap(v)
}

func isIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i, c := range s {
		switch {
		case c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c > 0x7f:
		case i > 0 && c >= '0' && c <= '9':
		default:
			return false
		}
	}
	return true
}

func toInteger(f float64) int64 {
	switch {
	case math.IsNaN(f):
		return 0
	case f >= math.MaxInt64:
		return math.MaxInt64
	case f <= math.MinInt64:
		return math.MinInt64
	}
	return int64(f)
}

// hostDataKey is the private key an object's SetHostData id is kept under, out of every script's
// sight as a V8 internal field is.
var hostDataKey = NewPrivate("warp.host")

// IsNativeError reports whether v is an Error object, one with the internal slot every native error
// has (V8's Value::IsNativeError).
func (r *Runtime) IsNativeError(v Value) bool {
	return r.faultErr == nil && r.vm.IsNativeError(r.own(v))
}

// BoxedPrimitive is the primitive the Number, String, Boolean, Symbol or BigInt object v wraps (V8's
// NumberObject::ValueOf and its kin); ok is false for anything else.
func (r *Runtime) BoxedPrimitive(v Value) (prim Value, ok bool, err error) {
	if r.faultErr != nil {
		return Value{}, false, r.faultErr
	}
	p, ok := r.vm.BoxedPrimitive(r.own(v))
	if !ok {
		return Value{}, false, nil
	}
	prim, err = r.wrap(p)
	return prim, err == nil, err
}

// FunctionKind reports whether the function v is a generator function and whether it is async (V8's
// Value::IsGeneratorFunction and Value::IsAsyncFunction).
func (r *Runtime) FunctionKind(v Value) (generator, async bool) {
	if r.faultErr != nil {
		return false, false
	}
	return r.vm.FunctionKind(r.own(v))
}

// IsSharedArrayBuffer reports whether v is a SharedArrayBuffer (V8's Value::IsSharedArrayBuffer).
func (r *Runtime) IsSharedArrayBuffer(v Value) bool {
	return r.faultErr == nil && r.vm.IsSharedArrayBuffer(r.own(v))
}

// TypedArrayName is the typed array v's [[TypedArrayName]] ("Uint8Array", "Float64Array", ...), as
// V8's Value::IsUint8Array and its kin tell kinds apart; "" for anything else.
func (r *Runtime) TypedArrayName(v Value) string {
	if r.faultErr != nil {
		return ""
	}
	return r.vm.TypedArrayName(r.own(v))
}
