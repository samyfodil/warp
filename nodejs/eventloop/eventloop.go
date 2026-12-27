// Package eventloop runs a warp Runtime on Node.js's event loop: setTimeout, setInterval,
// setImmediate, queueMicrotask, process.nextTick's queue, and the I/O callbacks of the core modules
// (RunAsync). The API follows goja_nodejs/eventloop's; the semantics are Node's own.
//
// One turn of the loop is libuv's uv_run: the timers phase (node's own lib/internal/timers.js runs
// every expired timer when the loop's one timer handle fires, as src/timers.cc has it), the poll phase
// (the completed I/O requests and the RunOnLoop jobs, waiting for one when nothing else is due), and
// the check phase (the immediates queued before it began). After every callback comes the checkpoint
// Node runs when a callback scope closes (processTicksAndRejections in lib/internal/process/
// task_queues.js): the nextTick queue until it is empty, then every promise job, then the promise
// rejections to report, again and again until all three are empty. The end of the script Run runs
// is a checkpoint too.
//
// An exception no JS code catches, thrown by any callback, tick, queueMicrotask callback or
// 'unhandledRejection' listener, is Node's uncaught exception: process emits 'uncaughtException'
// (err, origin), and with no listener the loop prints the error to its stderr the way node does and
// stops, Run returning an *ExitError. A promise rejected with no handler by the end of a checkpoint
// is Node's default --unhandled-rejections=throw: 'unhandledRejection', and without a listener, an
// uncaught exception. process.exit() and process.exitCode end the loop the same way.
package eventloop

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/require"
)

// NodeVersion is the node release whose behavior this package matches, and what the report of a
// fatal exception names (node ends it with "Node.js <version>").
const NodeVersion = "v23.11.1"

// StackBytes is the call-stack budget of the loop's Runtime unless WithEngineOptions sets one
// (js.WithStackLimit). Node's lib nests deeply (a pipe's write runs through a dozen stream and event
// functions per stage) and V8 gives it about 1 MB; warp's default is 1/2048 of the arena (128 KiB),
// and a native-tier frame is several times its bytecode one.
const StackBytes = 8 << 20

// ExitError is what Run returns when the process ended the loop before it ran out of work:
// process.exit() (Err nil), or an uncaught exception or unhandled rejection nothing handled (Err is
// the *js.Exception; the loop has already printed it to its stderr). Code is the exit code node
// would have exited with. Signal, when not 0, is the signal node's process ends by instead, SIGABRT
// as it aborts (abort.go), for the embedder to end the process by (hostos.DieBySignal); Code is then
// the status a shell reports for it.
type ExitError struct {
	Code   int
	Err    error
	Signal int
}

func (e *ExitError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("exit code %d: %v", e.Code, e.Err)
	}
	return fmt.Sprintf("exit code %d", e.Code)
}

// rendered is ex as text made now: an exit error is read after the loop, maybe after Close.
func (loop *EventLoop) rendered(ex *js.Exception) error { return errors.New(ex.Error()) }

// ExitError deliberately has no Unwrap: it travels through the engine as an uncatchable fault, and
// the engine would turn an *js.Exception found in its chain back into a JS throw.

// ── timers ───────────────────────────────────────────────────────────────────────────────────────

// ── the loop ─────────────────────────────────────────────────────────────────────────────────────

type EventLoop struct {
	vm *js.Runtime
	// bootstrapped runs once, when node's bootstrap is complete (WithBootstrapped).
	bootstrapped func()
	// frame is the async context frame currentFrame kept last, which the handles and requests made
	// in the same context share instead of a pin each.
	frame js.Value

	// The timers (timerlib.go) and their C++ side (src/timers.cc and Environment's timer handle,
	// immediate check and idle handles).
	tl               *Timers
	immediateInfo    js.View    // Uint32Array: kCount, kRefCount, kHasOutstanding
	timeoutInfo      js.View    // Int32Array: the refed timers
	timer            uvTimer    // Environment's timer handle: processTimers' (scheduleTimer, toggleTimerRef)
	uvTimers         []*uvTimer // the started libuv timers, the timer handle among them (uv__run_timers' heap)
	timerSeq         uint64     // libuv's timer_counter: the start order that breaks an expiry tie
	immediateIdle    bool       // toggleImmediateRef: refed immediates keep the loop from blocking or ending
	nativeImmediates []func() error
	refedNatives     int            // the native immediates that keep the loop alive (SetImmediate)
	io               *poller        // the descriptors IOWatchers wait on (io.go)
	closing          []func() error // close callbacks, run in the closing phase (uv__run_closing_handles)
	feeds            []func() error // libuv's pending queue (uv__io_feed), run by runFeeds
	async            *asyncHooks    // Environment::AsyncHooks, made with internalBinding('async_wrap')
	collected        js.Value       // the FinalizationRegistry behind OnCollect, and its register
	collectRegister  js.Value
	collectFns       map[float64]func() error
	collectSeq       float64
	cleanupHooks     map[uint64]func() // Environment's cleanup queue (cleanup.go)
	cleanupSeq       uint64
	freed            bool
	mainResource     js.Value     // the resource of the main script's callback scope
	cpuProf          *cpuProfile  // --cpu-prof's, while it runs (cpuprof.go)
	heapProf         *heapProfile // --heap-prof's, while it runs

	// performance: the milestones (ns on the hrtime clock, -1 unset) and the arrays node's lib
	// reads them through; the loop metrics libuv keeps (uv_metrics_idle_time, uv_metrics_info).
	// idleNs and loopStart, the LOOP_START milestone, are read off the loop too (a worker's parent).
	marks          [numMilestones]float64
	milestones     js.Value
	observerCounts js.Value
	gc             gcTracking
	idleNs         atomic.Int64
	loopStart      atomic.Int64
	loopCount      int64
	events         int64
	eventsWaiting  int64

	pendingAsync int // RunAsync requests in flight
	asyncHandles int // NewAsyncHandle's so far
	handleRefs   int // referenced Handles

	// The poll phase's queue: RunOnLoop jobs and completed requests, in arrival order. Other
	// goroutines append to it and wake the loop.
	pendingLock sync.Mutex
	pending     []pollJob
	terminated  bool
	wakeupChan  chan struct{}
	sleeping    atomic.Pointer[poller] // the queue the loop waits in, which wakeup must wake

	base int64   // the Hrtime the loop was made at (Environment's timer_base)
	now  float64 // uv_now: the loop time in ms since base, updated once per phase that needs it

	stopLock   sync.Mutex
	stopCond   *sync.Cond
	running    bool
	canRun     int32
	background int

	process            js.Value // the process object (AttachProcess)
	rejections         rejections
	handleWraps        resources
	reqWraps           resources
	early              bool                         // in BeforeLibuv
	promiseTraceID     uint32                       // the number TracePromise gives the next promise
	signals            [maxSignal + 1][]*signalWrap // the started Signal handles, by signal
	signalCount        [maxSignal + 1]atomic.Int32  // how many, read off the loop (HasSignalHandler)
	hasRejectionToWarn bool
	// The nextTick queue (a js callback queue) and process.nextTick, whose native builtin queues on
	// it while the process is not exiting and no init hook needs to see each tick (tickFast); the
	// async contexts of the calls queued.
	ticks, nextTick js.Value
	tickFast        bool
	tickCtx         *tickContexts
	// The calls processTicksAndRejections makes (lib/internal/process/task_queues.js): a tick's
	// callback, by its count of arguments up to four and then any more; runMicrotasks;
	// processPromiseRejections. And runNextTicks's: runMicrotasks, processTicksAndRejections.
	tickSites                    []js.FrameSite
	microtaskSite, rejectionSite js.FrameSite
	nextTicksSites               [2]js.FrameSite
	// queueMicrotask, which queues a callable job of runMicrotask (installQueueMicrotask).
	queueMicrotask js.Value
	microtasks     microtasks
	errorToString  js.Value // %Error.prototype.toString%, for the fatal report

	// process.exitCode, process._exiting, and why the loop must stop now.
	exitCode    int
	hasExitCode bool
	exiting     bool
	traceSync   bool // --trace-sync-io while the loop spins (Environment's trace_sync_io_)
	fatal       error
	aborted     atomic.Pointer[ExitError] // AbortFrom's, which Run returns

	stdout, stderr io.Writer
	enableConsole  bool
	registry       *require.Registry
	req            *require.RequireModule
	engineOpts     []js.Option
}

type pollJob struct {
	fn      func() error
	w       *IOWatcher // instead of fn: a ready descriptor's callback, with its revents
	revents int16
	async   bool // a RunAsync completion: pendingAsync counts it, and a throw from it skips the checkpoint
	io      bool // a Handle's callback: it runs in a poll phase, which a loop that is not alive never reaches
	clear   bool // a ClearTimeout or ClearInterval from Go: it still runs when Stop ends the loop first
	task    bool // a foreground task of the Runtime's (postTask): a poll phase or drainTasks runs it
	order   int  // the libuv async handle that delivers it (asyncThreadpool...), 0 for none
}

// The async handles libuv's loop and node make before any of the program's, in that order; the
// ones NewAsyncHandle makes follow. libuv's async handles share one wakeup, and the poll that sees
// it runs every signaled handle's callback in the order the handles were made (uv__async_io).
const (
	asyncThreadpool = 1 + iota // uv_loop_init's wq_async: the thread pool's completions
	asyncPlatform              // NodePlatform's per-isolate flush_tasks_: the foreground tasks
	asyncEnvTasks              // Environment's task_queues_async_: SetImmediateThreadsafe
	asyncHandles               // the first NewAsyncHandle's
)

// orderAsync runs the async handles' callbacks of jobs, one poll's, as uv__async_io does: together,
// where the first was signaled, in the order their handles were made, each handle's in the order
// they were signaled.
func orderAsync(jobs []pollJob) []pollJob {
	first, last, gap, grouped := -1, 0, false, true
	for i := range jobs {
		o := jobs[i].order
		if o == 0 {
			gap = first >= 0
			continue
		}
		if first < 0 {
			first = i
		} else if o < last || gap {
			grouped = false
		}
		last = o
	}
	if grouped {
		return jobs
	}
	out := make([]pollJob, 0, len(jobs))
	out = append(out, jobs[:first]...)
	for _, j := range jobs[first:] {
		if j.order != 0 {
			out = append(out, j)
		}
	}
	slices.SortStableFunc(out[first:], func(a, b pollJob) int { return cmp.Compare(a.order, b.order) })
	for _, j := range jobs[first:] {
		if j.order == 0 {
			out = append(out, j)
		}
	}
	return out
}

func (j *pollJob) run() error {
	if j.w == nil {
		return j.fn()
	}
	if !j.w.active() {
		return nil
	}
	return j.w.cb(j.revents)
}

// NewEventLoop creates a loop over a new Runtime. It returns the error that kept the Runtime or the
// globals the loop installs from being made (an arena that cannot hold the builtins, say), an
// *ExitError when node's process would have ended there.
func NewEventLoop(opts ...Option) (*EventLoop, error) {
	loop := &EventLoop{
		wakeupChan:    make(chan struct{}, 1),
		enableConsole: true,
		base:          nodehost.Hrtime(),
		stdout:        os.Stdout,
		stderr:        os.Stderr,
	}
	loop.stopCond = sync.NewCond(&loop.stopLock)
	loop.timer.cb = loop.runTimerHandle
	for i := range loop.marks {
		loop.marks[i] = -1
	}
	loop.marks[milestoneTimeOriginTimestamp] = float64(nodehost.StartTime().UnixMicro())
	loop.marks[milestoneTimeOrigin] = 0
	loop.marks[milestoneNodeStart] = float64(nodehost.Hrtime())

	for _, opt := range opts {
		opt(loop)
	}
	// The loop runs the promise job queue itself, at its checkpoints (js.WithManualJobs).
	// node's call-stack budget (see StackBytes) first, so that an embedder's own WithStackLimit wins.
	engineOpts := append([]js.Option{js.WithStackLimit(StackBytes)}, loop.engineOpts...)
	loop.marks[milestoneV8Start] = float64(nodehost.Hrtime())
	vm, err := js.New(append(engineOpts, js.WithManualJobs(), js.WithPost(loop.post), js.WithTaskRunner(loop.postTask))...)
	if errors.Is(err, js.ErrPerfMap) {
		// There is no runtime to ask for process.execPath; the backtrace needs the file that has
		// warp's code, which is this process's, whatever host the embedder gave.
		var exe string
		if a, ok := hostos.Real().Proc.(hostos.Argver); ok {
			exe, _ = a.Executable()
		}
		return nil, v8Fatal(loop.stderr, exe, "Check failed: (perf_output_handle_) != nullptr.")
	}
	if err != nil {
		return nil, err
	}
	loop.vm = vm
	loop.marks[milestoneEnvironment] = float64(nodehost.Hrtime())
	if err := loop.setup(); err != nil {
		vm.Close()
		return nil, err
	}
	return loop, nil
}

func (loop *EventLoop) setup() error {
	vm := loop.vm
	var err error
	vm.SetData(loopKey{}, loop)
	if err := loop.listenForRejections(); err != nil {
		return err
	}
	if loop.registry == nil {
		loop.registry = new(require.Registry)
	}
	if loop.req, err = loop.registry.Enable(vm); err != nil {
		return err
	}
	if loop.enableConsole {
		vm.SetConsoleDelegate(shellConsole{loop})
	}
	if err := loop.installTaskQueue(); err != nil {
		return err
	}
	if err := loop.installAsyncHooks(); err != nil {
		return err
	}
	if err := loop.installTimers(); err != nil {
		return err
	}
	loop.mark(milestoneBootstrapComplete) // the bootstrap is done; user code runs next
	return loop.drainStartup()
}

// drainStartup runs the promise jobs the setup above queued, so they cannot land in the
// embedder's first checkpoint.
func (loop *EventLoop) drainStartup() error {
	return loop.vm.RunJobs()
}

type Option func(*EventLoop)

type loopKey struct{}

// Get returns the EventLoop running r, or nil when r was not created by NewEventLoop. A core
// module whose callbacks run on the loop (fs, process) finds it here.
func Get(r *js.Runtime) *EventLoop {
	loop, _ := r.Data(loopKey{}).(*EventLoop)
	return loop
}

// EnableConsole controls whether the console V8 gives every context prints, as d8's does (on by
// default): node's console, which nodejs/node installs, replaces it either way.
func EnableConsole(enableConsole bool) Option {
	return func(loop *EventLoop) {
		loop.enableConsole = enableConsole
	}
}

func WithRegistry(registry *require.Registry) Option {
	return func(loop *EventLoop) {
		loop.registry = registry
	}
}

// WithEngineOptions passes options to js.New for the loop's Runtime (memory, tier).
func WithEngineOptions(opts ...js.Option) Option {
	return func(loop *EventLoop) {
		loop.engineOpts = append(loop.engineOpts, opts...)
	}
}

// WithStderr sets where the loop, and the process module on it, write what node writes to its
// stderr: the report of a fatal exception, and warnings. The default is os.Stderr.
func WithStderr(w io.Writer) Option {
	return func(loop *EventLoop) { loop.stderr = w }
}

// WithStdout sets where the process module on the loop writes fd 1 (process.stdout, and so
// console.log). The default is os.Stdout.
func WithStdout(w io.Writer) Option {
	return func(loop *EventLoop) { loop.stdout = w }
}

// WithBootstrapped calls f once, on the loop, when node's bootstrap is complete (its
// markBootstrapComplete), just before the program's own code runs.
func WithBootstrapped(f func()) Option {
	return func(loop *EventLoop) { loop.bootstrapped = f }
}

// Stdout is the writer WithStdout set.
func (loop *EventLoop) Stdout() io.Writer { return loop.stdout }

// Options make a loop as loop was made, for another environment of its program (a worker's): its
// registry, its engine's options and its stdout and stderr.
func (loop *EventLoop) Options() []Option {
	return []Option{WithRegistry(loop.registry), WithEngineOptions(loop.engineOpts...), WithStdout(loop.stdout), WithStderr(loop.stderr)}
}

// IdleTime is how long the loop has waited for events (uv_metrics_idle_time). Any goroutine may
// call it.
func (loop *EventLoop) IdleTime() time.Duration { return time.Duration(loop.idleNs.Load()) }

// LoopStartTime is when the loop first ran, in hrtime nanoseconds (the LOOP_START milestone), or
// -1 before it has. Any goroutine may call it.
func (loop *EventLoop) LoopStartTime() int64 {
	if t := loop.loopStart.Load(); t > 0 {
		return t
	}
	return -1
}

// Exit ends the environment from any goroutine, as node's Environment::ExitEnv does for a worker
// its parent terminates: the JS running on the loop stops with an error no script catches, no other
// callback runs, and Run returns.
func (loop *EventLoop) Exit() {
	loop.vm.Interrupt()
	loop.StopNoWait()
}

// Stderr is the writer WithStderr set.
func (loop *EventLoop) Stderr() io.Writer { return loop.stderr }

// Redirect is where the embedder took fd 1 or 2 (WithStdout, WithStderr), nil for an fd it did not
// take: what the program writes to the fd goes there, which is no descriptor of the process's.
func Redirect(r *js.Runtime, fd int) io.Writer {
	loop := Get(r)
	if loop == nil {
		return nil
	}
	var w io.Writer
	switch fd {
	case 1:
		w = loop.stdout
	case 2:
		w = loop.stderr
	default:
		return nil
	}
	if f, ok := w.(*os.File); ok && (f == os.Stdout || f == os.Stderr) {
		return nil
	}
	return w
}

// WriteStderr writes s to r's fd 2 as V8 and node's C++ print a message, through the C library
// (builtin.CStdio): where the embedder took the fd (Redirect), else to the descriptor.
func WriteStderr(r *js.Runtime, s string) { writeFd(r, 2, builtin.CStdio(s)) }

// WriteStdout is WriteStderr for fd 1.
func WriteStdout(r *js.Runtime, s string) { writeFd(r, 1, builtin.CStdio(s)) }

// writeFd writes all of p to fd: a descriptor libuv made non-blocking (a pipe process.stdout opened)
// is waited on while it is full, as the C library's writes reach a reader that keeps up.
func writeFd(r *js.Runtime, fd int, p []byte) {
	if w := Redirect(r, fd); w != nil {
		w.Write(p)
		return
	}
	d, err := nodehost.Of(r).Get(fd)
	if err != nil {
		return
	}
	pl, _ := r.Host().Proc.(hostos.Poller)
	f, _ := d.File.(hostos.Fder)
	for len(p) > 0 {
		n, err := d.File.Write(p)
		p = p[n:]
		if !errors.Is(err, syscall.EAGAIN) || pl == nil || f == nil {
			return
		}
		if _, err := pl.Poll([]hostos.PollFd{{Fd: int(f.Fd()), Events: hostos.PollOut}}, -1); err != nil && !errors.Is(err, syscall.EINTR) {
			return
		}
	}
}

// ExitCode is the exit code node would exit with now: process.exitCode, or what process.exit() or a
// fatal exception set (1 for the latter unless an 'exit' listener changed process.exitCode), 0 when
// nothing did.
func (loop *EventLoop) ExitCode() int {
	var ee *ExitError
	if errors.As(loop.fatal, &ee) {
		return ee.Code
	}
	if loop.hasExitCode {
		return loop.exitCode
	}
	return 0
}

// ── callbacks and their async context ────────────────────────────────────────────────────────────

// callback wraps a JS callback with its this and arguments, to run in the async context frame
// current now, as node's Timeout and Immediate capture it.
func (loop *EventLoop) callback(fn, this js.Value, args []js.Value) (func() error, error) {
	frame, err := loop.vm.ContinuationData()
	if err != nil {
		return nil, err
	}
	return func() error {
		return loop.inFrame(frame, func() error {
			_, err := fn.Call(this, args...)
			return err
		})
	}, nil
}

// inFrame runs fn with frame as the current async context frame (node's
// AsyncContextFrame.exchange around a callback), and restores the frame current before.
func (loop *EventLoop) inFrame(frame js.Value, fn func() error) error {
	prior, err := loop.vm.ContinuationData()
	if err != nil {
		return err
	}
	loop.vm.SetContinuationData(frame)
	err = fn()
	loop.vm.SetContinuationData(prior)
	return err
}

// currentFrame is the async context frame current now, for a handle or request made now (kept, as
// they hold it past the host call that made them; the handles of one context share one pin); a fault
// reading it leaves undefined and surfaces at the loop's next call into the Runtime.
func (loop *EventLoop) currentFrame() js.Value {
	f, err := loop.vm.ContinuationData()
	switch {
	case err != nil:
		return js.Value{}
	case !f.IsObject():
		return f.Keep()
	case !f.SameAs(loop.frame):
		loop.frame = f.Keep()
	}
	return loop.frame
}

// QueueMicrotask is the loop's queueMicrotask, whatever the program did to the global: V8's
// EnqueueMicrotask as node's bindings use it, whose callback's exception is an uncaught exception.
func (loop *EventLoop) QueueMicrotask() (js.Value, error) { return loop.queueMicrotask, nil }

// ── the Go API ───────────────────────────────────────────────────────────────────────────────────

// RunAsync runs work on the thread pool (QueueWork) and then done on the loop, the way libuv's
// thread pool runs Node's fs requests: done is a poll-phase callback, followed by a checkpoint.
// work must not touch the Runtime or any Value; done gets the Runtime. The pending request keeps the loop alive,
// as a pending timer does: Run does not return before done has run. RunAsync must be called on the
// loop (from JS, or from a function the loop runs). If the loop is terminated first, done is
// dropped, but work still runs to completion.
func (loop *EventLoop) RunAsync(work func(), done func(*js.Runtime)) {
	loop.RunAsyncErr(work, func(r *js.Runtime) error { done(r); return nil })
}

// RunAsyncErr is RunAsync with a done that returns the error its JS callback threw, which the loop
// treats as Node treats an exception thrown by an I/O callback. done is libuv's after-work callback,
// in no callback scope: it calls JS in one, MakeCallback's or CallbackScope's, as node's bindings do,
// so the ticks run before it lets its request go.
func (loop *EventLoop) RunAsyncErr(work func(), done func(*js.Runtime) error) {
	loop.pendingAsync++
	frame := loop.currentFrame()
	pool.submit(func() {
		work()
		loop.pendingLock.Lock()
		loop.pending = append(loop.pending, pollJob{fn: func() error {
			return loop.inFrame(frame, func() error { return done(loop.vm) })
		}, async: true, order: asyncThreadpool})
		loop.pendingLock.Unlock()
		loop.wakeup()
	})
}

// A Handle is a long-lived source of work for the loop, as a libuv handle is node's (a pipe being
// read, a child process being waited on): while it is referenced it keeps the loop alive, as a
// refed timer does, and other goroutines deliver its callbacks with Post. A new Handle is
// referenced. Ref, Unref and Close must be called on the loop; Post may be called from anywhere.
type Handle struct {
	loop   *EventLoop
	frame  js.Value // the async context frame its callbacks run in: the one current when it was made
	order  int      // an async handle's (NewAsyncHandle), 0 for others
	refed  bool
	closed bool
}

// NewHandle returns a referenced Handle. It must be called on the loop.
func (loop *EventLoop) NewHandle() *Handle {
	h := &Handle{loop: loop, frame: loop.currentFrame()}
	h.Ref()
	return h
}

// NewAsyncHandle returns a referenced Handle whose Post is uv_async_send: what other goroutines
// post to the async handles made before it runs first when a poll sees them all (orderAsync). It
// must be called on the loop.
func (loop *EventLoop) NewAsyncHandle() *Handle {
	h := loop.NewHandle()
	h.order = asyncHandles + loop.asyncHandles
	loop.asyncHandles++
	return h
}

// Ref makes the handle keep the loop alive (uv_ref). A closed handle stays unreferenced.
func (h *Handle) Ref() {
	if !h.refed && !h.closed {
		h.refed = true
		h.loop.handleRefs++
	}
}

// Unref lets the loop end while the handle is open (uv_unref).
func (h *Handle) Unref() {
	if h.refed {
		h.refed = false
		h.loop.handleRefs--
	}
}

// HasRef reports whether the handle keeps the loop alive (uv_has_ref).
func (h *Handle) HasRef() bool { return h.refed }

// Close unreferences the handle for good; a Post after it still runs.
func (h *Handle) Close() {
	h.Unref()
	h.closed = true
}

// Post runs fn on the loop as a poll-phase callback, followed by a checkpoint; an error it returns
// (what its JS threw) is an uncaught exception, as an I/O callback's is. It reports false when the
// loop is terminated, and fn is then dropped. fn's own calls into JS are in no callback scope: use
// PostCallback for those, and Post for fn that enters JS through MakeCallback or CallbackScope.
func (h *Handle) Post(fn func(*js.Runtime) error) bool { return h.post(fn, h.order) }

// SetImmediateThreadsafe is Post as node's Environment::SetImmediateThreadsafe delivers fn: by the
// environment's task-queue async handle, which runs before any async handle the program made.
func (h *Handle) SetImmediateThreadsafe(fn func(*js.Runtime) error) bool {
	return h.post(fn, asyncEnvTasks)
}

func (h *Handle) post(fn func(*js.Runtime) error, order int) bool {
	loop := h.loop
	loop.pendingLock.Lock()
	if loop.terminated {
		loop.pendingLock.Unlock()
		return false
	}
	loop.pending = append(loop.pending, pollJob{fn: func() error {
		return loop.inFrame(h.frame, func() error { return fn(loop.vm) })
	}, io: true, order: order})
	loop.pendingLock.Unlock()
	loop.wakeup()
	return true
}

// Feed runs fn on the loop in its pending phase, as libuv's uv__io_feed queues a watcher's
// callback (uv_shutdown with nothing left to write): after the poll phase's callbacks and before
// the check phase, or at the start of the next iteration; a checkpoint follows it. It must be called
// on the loop.
func (h *Handle) Feed(fn func(*js.Runtime) error) {
	loop := h.loop
	loop.feeds = append(loop.feeds, func() error {
		return loop.inFrame(h.frame, func() error { return fn(loop.vm) })
	})
}

// runFeeds is uv__run_pending: the callbacks fed so far, each a callback of its own.
func (loop *EventLoop) runFeeds() {
	cbs := loop.feeds
	loop.feeds = nil
	for k, fn := range cbs {
		if loop.stopping() {
			loop.feeds = append(cbs[k:], loop.feeds...)
			return
		}
		loop.afterCallback(fn(), true)
	}
}

// PostCallback is Post with fn in a callback scope (CallbackScope), as a native completion that
// calls into JS itself is in node.
func (h *Handle) PostCallback(fn func(*js.Runtime) error) bool {
	return h.Post(func(r *js.Runtime) error {
		return h.loop.CallbackScope(func() error { return fn(r) })
	})
}

// ErrAlreadyStarted is what Run, Start and StartInForeground return for a loop that is running.
var ErrAlreadyStarted = errors.New("Loop is already started")

func (loop *EventLoop) setRunning() error {
	loop.stopLock.Lock()
	defer loop.stopLock.Unlock()
	if loop.running {
		return ErrAlreadyStarted
	}
	loop.running = true
	atomic.StoreInt32(&loop.canRun, 1)
	loop.fatal = nil
	loop.pendingLock.Lock()
	loop.terminated = false
	loop.pendingLock.Unlock()
	return nil
}

// Run calls fn, runs the checkpoint that follows a script (the nextTick queue and the promise jobs
// it queued), and then runs the loop until it has nothing left to do, as node runs a program. When
// the process module is loaded it then emits 'beforeExit' (running the loop again for whatever its
// listeners schedule) and 'exit', as node does. It returns nil when the loop ran out of work (the
// exit code is ExitCode()), an *ExitError when process.exit() or a fatal exception stopped it, and
// an engine fault that stopped it as it is.
//
// fn should hand an exception its script throws to HandleError, which is what node does with one
// thrown by the main module. The instance of js.Runtime that is passed to fn and any Values
// derived from it must not be used outside fn.
// Do NOT use this function while the loop is already running. Use RunOnLoop() instead.
// If the loop is already started it returns ErrAlreadyStarted.
func (loop *EventLoop) Run(fn func(*js.Runtime)) error {
	if err := loop.setRunning(); err != nil {
		return err
	}
	loop.updateTime()
	loop.startProfilers()
	// node's StartExecution: the main script runs in a callback scope with async id 1.
	loop.HandleError(loop.CallbackScope(func() error {
		if err := loop.pushAsyncContext(1, 0, loop.mainResource); err != nil {
			return err
		}
		fn(loop.vm)
		_, err := loop.popAsyncContext(1)
		return err
	}))
	loop.traceSync = builtin.OptionBool(loop.vm, "--trace-sync-io")
	loop.run(false)
	loop.runDrained()
	loop.spinExit()
	loop.setStopped()
	if ee := loop.aborted.Load(); ee != nil {
		loop.fatal = ee
	}
	loop.endProfilers()
	return loop.fatal
}

// AbortFrom ends the environment from any goroutine as ee, a signal's end (ExitError.Signal),
// which a worker's abort is for node's whole process: the JS running stops, as Exit stops it, and
// Run returns ee.
func (loop *EventLoop) AbortFrom(ee *ExitError) {
	if loop.aborted.CompareAndSwap(nil, ee) {
		loop.Exit()
	}
}

// ExitSignal is the signal the process ends by, 0 for none: the embedder ends its process so
// (hostos.DieBySignal) once Run returned.
func (loop *EventLoop) ExitSignal() int {
	var ee *ExitError
	if errors.As(loop.fatal, &ee) {
		return ee.Signal
	}
	return 0
}

// RunMain runs file (an absolute path) as node's main entry point, from Run's function, as node
// does: process.argv[1] becomes file, and node's internal/main/run_main_module.js runs it through
// node's own loaders (CommonJS, or an ES module: .mjs, .js under "type": "module", or ES module
// syntax). For an ES module, an evaluation that throws (or rejects, after top-level await) is an
// uncaught exception, and an evaluation still waiting on top-level await when the loop runs out
// of work ends the process with node's exit code 13 and its warning.
func (loop *EventLoop) RunMain(file string) {
	if err := loop.runMain(file); err != nil {
		loop.HandleError(err)
	}
}

// StartExecution runs the program, from Run's function, as node's StartExecution picks it from its
// options and process.argv: --eval's code, the file process.argv[1] names, or what stdin gives.
func (loop *EventLoop) StartExecution() {
	if err := builtin.StartExecution(loop.vm); err != nil {
		loop.HandleError(err)
	}
}

func (loop *EventLoop) runMain(file string) error {
	vm := loop.vm
	proc, err := vm.Get("process")
	if err != nil {
		return err
	}
	if proc.IsObject() {
		argv, err := proc.Get("argv")
		if err != nil {
			return err
		}
		if err := argv.Set("1", file); err != nil {
			return err
		}
	}
	return builtin.RunMainModule(vm)
}

// unsettledMain is node's CheckUnsettledTopLevelAwait: at exit, a main ES module whose evaluation
// (globalThis[entry_point_promise_private_symbol], which run_main sets) is still pending sets exit
// code 13 (unless one is set) and warns.
func (loop *EventLoop) unsettledMain() {
	sym, err := builtin.PrivateSymbol(loop.vm, "entry_point_promise_private_symbol")
	if err != nil {
		return
	}
	g, err := loop.vm.GlobalObject()
	if err != nil {
		return
	}
	p, err := g.GetKey(sym)
	if err != nil || !p.IsObject() {
		return
	}
	if st, _, ok, err := loop.vm.PromiseState(p); err != nil || !ok || st != js.PromisePending {
		return
	}
	if !loop.hasExitCode {
		loop.exitCode, loop.hasExitCode = 13, true
	}
	io.WriteString(loop.stderr, "Warning: Detected unsettled top-level await\n")
}

// HandleError hands the loop an error from JS that nothing caught, as node handles an exception
// the main module throws: an *js.Exception is an uncaught exception ('uncaughtException', or
// the fatal report), and any other error stops the loop with that error. Call it on the loop.
func (loop *EventLoop) HandleError(err error) {
	loop.afterCallback(err, false)
}

// Start the event loop in the background. The loop continues to run until Stop() is called.
// If the loop is already started it returns ErrAlreadyStarted.
func (loop *EventLoop) Start() error {
	if err := loop.setRunning(); err != nil {
		return err
	}
	go func() {
		loop.run(true)
		loop.runPendingClears()
		loop.setStopped()
	}()
	return nil
}

// StartInForeground starts the event loop in the current goroutine. The loop continues to run until Stop() is called.
// If the loop is already started it returns ErrAlreadyStarted.
// Use this instead of Start if you want to recover from panics that may occur while calling native Go functions from
// within setInterval and setTimeout callbacks.
func (loop *EventLoop) StartInForeground() error {
	if err := loop.setRunning(); err != nil {
		return err
	}
	loop.run(true)
	loop.runPendingClears()
	loop.setStopped()
	return nil
}

// Stop stops a loop started with Start; no jobs run after it returns, and Start or Run can resume
// it. It does not cancel active timeouts (see Terminate). It must not run concurrently with
// Start, Run, Stop or Terminate, nor be called from the loop (it is synchronous): use StopNoWait.
// It returns the number of jobs remaining; on a non-running loop it has no effect.
func (loop *EventLoop) Stop() int {
	loop.stopLock.Lock()
	for loop.running {
		atomic.StoreInt32(&loop.canRun, 0)
		loop.wakeup()
		loop.stopCond.Wait()
	}
	loop.stopLock.Unlock()
	return loop.refs()
}

// StopNoWait tells the loop to stop and returns immediately. Can be used inside the loop. Calling it on a
// non-running loop has no effect.
func (loop *EventLoop) StopNoWait() {
	loop.stopLock.Lock()
	if loop.running {
		atomic.StoreInt32(&loop.canRun, 0)
		loop.wakeup()
	}
	loop.stopLock.Unlock()
}

// Terminate stops the loop and clears all timers and intervals; afterwards RunOnLoop, SetTimeout
// and SetInterval fail, until Start or Run restarts it. It must not run concurrently with Stop*,
// Start or Run.
func (loop *EventLoop) Terminate() {
	loop.Stop()

	loop.pendingLock.Lock()
	loop.terminated = true
	loop.pendingLock.Unlock()

	// Run the jobs already submitted (a SetTimeout's insert, so it is cleared below), and drop the
	// completions of requests, waiting for the ones in flight.
	for {
		for _, j := range loop.takePending() {
			if j.async {
				loop.pendingAsync--
			} else {
				j.run()
			}
		}
		if loop.pendingAsync == 0 {
			break
		}
		<-loop.wakeupChan
	}
	if err := loop.clearTimers(); err != nil {
		loop.HandleError(err)
	}
	for len(loop.uvTimers) > 0 {
		loop.stopTimer(loop.uvTimers[0])
	}
	loop.immediateIdle, loop.nativeImmediates, loop.refedNatives = false, nil, 0
	loop.closeIO()
}

// RunOnLoop runs fn on the loop as soon as possible, in call order. The Runtime passed to fn and
// Values derived from it must not be used outside fn. Safe to call inside or outside the loop.
// It reports false if the loop is terminated.
func (loop *EventLoop) RunOnLoop(fn func(*js.Runtime)) bool {
	return loop.addAuxJob(func() { fn(loop.vm) })
}

// RequestInterrupt runs fn on the loop's goroutine soon, as node's Environment::RequestInterrupt: at
// the next safe point of the JS running then (js.Runtime.RequestInterrupt), or from the loop when no
// JS runs. fn must not run JS. Safe from any goroutine. It reports false if the loop is terminated;
// fn may then never run.
func (loop *EventLoop) RequestInterrupt(fn func(*js.Runtime)) bool {
	vm := loop.vm
	vm.RequestInterrupt(func() { fn(vm) })
	return loop.RunOnLoop(func(r *js.Runtime) { r.RunInterrupts() })
}

func (loop *EventLoop) addAuxJob(fn func()) bool {
	return loop.addJob(func() error { fn(); return nil }, false)
}

// addJob queues fn; its error is a callback's (afterCallback).
func (loop *EventLoop) addJob(fn func() error, clear bool) bool {
	loop.pendingLock.Lock()
	if loop.terminated {
		loop.pendingLock.Unlock()
		return false
	}
	loop.pending = append(loop.pending, pollJob{fn: fn, clear: clear})
	loop.pendingLock.Unlock()
	loop.wakeup()
	return true
}

// runPendingClears runs the clears submitted before Stop ended the loop, so a timer cleared before
// Stop holds no reference after it; every other job waits for the next run.
func (loop *EventLoop) runPendingClears() {
	if loop.fatal != nil {
		return
	}
	var keep []pollJob
	for _, j := range loop.takePending() {
		if j.clear {
			loop.afterCallback(j.run(), false)
		} else {
			keep = append(keep, j)
		}
	}
	loop.pendingLock.Lock()
	loop.pending = append(keep, loop.pending...)
	loop.pendingLock.Unlock()
}

// post runs a function the Runtime posts (js.WithPost) as an I/O callback: an async host call's
// completion. A terminated loop keeps it for its next run, as the Runtime keeps the call.
func (loop *EventLoop) post(fn func() error) {
	loop.pendingLock.Lock()
	loop.pending = append(loop.pending, pollJob{fn: fn, io: true})
	loop.pendingLock.Unlock()
	loop.wakeup()
}

// postTask queues a foreground task of the Runtime's (js.WithTaskRunner), as node's platform
// queues one: a poll phase runs it, as node's flushes its tasks from an unreferenced async handle,
// and drainTasks before the loop is done, so it keeps the loop alive no more than node's does. A
// delayed one starts its unreferenced timer when it is flushed, as node's does.
func (loop *EventLoop) postTask(fn func() error, delay time.Duration) {
	if delay > 0 {
		task := fn
		fn = func() error {
			t := &uvTimer{}
			t.cb = func() { loop.afterCallback(task(), true) }
			loop.startTimer(t, math.Round(float64(delay)/float64(time.Millisecond)), 0)
			return nil
		}
	}
	loop.pendingLock.Lock()
	loop.pending = append(loop.pending, pollJob{fn: fn, task: true, order: asyncPlatform})
	loop.pendingLock.Unlock()
	loop.wakeup()
}

// drainTasks is node's NodePlatform::DrainTasks after each uv_run: the foreground tasks run, and
// the ones they post, until none is queued. It reports whether any ran.
func (loop *EventLoop) drainTasks() bool {
	ran := false
	for !loop.stopping() {
		var tasks, rest []pollJob
		for _, j := range loop.takePending() {
			if j.task {
				tasks = append(tasks, j)
			} else {
				rest = append(rest, j)
			}
		}
		if len(rest) > 0 {
			loop.pendingLock.Lock()
			loop.pending = append(rest, loop.pending...)
			loop.pendingLock.Unlock()
		}
		if len(tasks) == 0 {
			break
		}
		ran = true
		for _, j := range tasks {
			loop.afterCallback(j.run(), true)
		}
	}
	return ran
}

// runDrained ends a uv_run as node's SpinEventLoop does: the platform's tasks drained, and the
// loop run again while they left it alive.
func (loop *EventLoop) runDrained() {
	for loop.drainTasks() && !loop.stopping() && loop.alive() {
		loop.run(false)
	}
}

func (loop *EventLoop) takePending() []pollJob {
	loop.pendingLock.Lock()
	jobs := loop.pending
	loop.pending = nil
	loop.pendingLock.Unlock()
	return jobs
}

func (loop *EventLoop) wakeup() {
	select {
	case loop.wakeupChan <- struct{}{}:
	default:
	}
	if loop.sleeping.Load() != nil {
		if p := loop.sleeping.Swap(nil); p != nil {
			p.wake()
		}
	}
}

func (loop *EventLoop) setStopped() {
	loop.stopLock.Lock()
	loop.running = false
	loop.stopLock.Unlock()
	loop.stopCond.Broadcast()
}

// refs is what keeps the loop alive: refed timers and immediates, requests and host calls in flight.
func (loop *EventLoop) refs() int {
	n := loop.pendingAsync + loop.handleRefs + len(loop.closing) + len(loop.feeds) + loop.refedNatives + loop.vm.PendingHostCalls()
	for _, t := range loop.uvTimers {
		if t.refed {
			n++
		}
	}
	if loop.immediateIdle {
		n++
	}
	return n
}

func (loop *EventLoop) alive() bool { return loop.refs()+loop.background > 0 }

// stopping reports that the loop must not run another callback: Stop, or a fatal error.
func (loop *EventLoop) stopping() bool {
	return loop.fatal != nil || atomic.LoadInt32(&loop.canRun) == 0
}

// updateTime sets the loop time to the whole milliseconds since base, and returns the exact time
// since base it read. It reads Hrtime, as libuv reads uv_hrtime: Go's own monotonic clock moves in
// steps of up to 15.6ms on Windows, which make a short timer due before an immediate queued with it.
func (loop *EventLoop) updateTime() time.Duration {
	since := time.Duration(nodehost.Hrtime() - loop.base)
	loop.now = float64(since.Milliseconds())
	return since
}

// run is uv_run(UV_RUN_DEFAULT): timers, then (pending, poll, check, closing, timers) while the
// loop is alive.
func (loop *EventLoop) run(inBackground bool) {
	if inBackground {
		loop.background++
		defer func() { loop.background-- }()
	}
	if loop.marks[milestoneLoopStart] < 0 {
		loop.mark(milestoneLoopStart)
		loop.loopStart.Store(int64(loop.marks[milestoneLoopStart]))
	}
	loop.updateTime()
	loop.runPending(true) // the jobs submitted while the loop was stopped (a Go SetTimeout's insert)
	if loop.stopping() {
		return
	}
	loop.updateTime()
	loop.runTimers()
	for loop.alive() && !loop.stopping() {
		loop.runFeeds()
		if loop.stopping() {
			return
		}
		loop.loopCount++
		loop.poll()
		if loop.stopping() {
			return
		}
		loop.runCheck()
		if loop.stopping() {
			return
		}
		loop.runClosing()
		if loop.stopping() {
			return
		}
		loop.updateTime()
		loop.runTimers()
	}
}

// Closing runs fn in the closing phase of this loop iteration, after the check phase, as libuv
// runs a closed handle's callback; until then it keeps the loop alive. It must be called on the
// loop.
func (loop *EventLoop) Closing(fn func() error) {
	loop.closing = append(loop.closing, fn)
}

// runClosing is uv__run_closing_handles: the close callbacks queued so far, each a callback scope
// of its own.
func (loop *EventLoop) runClosing() {
	cbs := loop.closing
	loop.closing = nil
	for k, fn := range cbs {
		if loop.stopping() {
			loop.closing = append(cbs[k:], loop.closing...)
			return
		}
		loop.afterCallback(fn(), true)
	}
}

// spinExit is the end of node's SpinEventLoop: 'beforeExit' while its listeners schedule more
// work, then 'exit'. Only with the process module loaded; with process.exit() or a fatal exception
// the 'exit' event has already been emitted.
func (loop *EventLoop) spinExit() {
	if loop.stopping() {
		return
	}
	if !loop.process.IsObject() {
		return
	}
	for {
		if loop.Exiting() {
			break
		}
		loop.afterCallback(loop.emitBeforeExit(), true)
		if loop.stopping() || !loop.alive() {
			break
		}
		loop.run(false)
		loop.runDrained()
		if loop.stopping() {
			return
		}
	}
	if loop.stopping() {
		return
	}
	loop.traceSync = false
	loop.mark(milestoneLoopExit)
	loop.unsettledMain()
	loop.afterCallback(loop.emitExit(), true)
}

// poll is the poll phase: wait for work when nothing else is due, then run what arrived.
func (loop *EventLoop) poll() {
	loop.pendingLock.Lock()
	loop.eventsWaiting = int64(len(loop.pending))
	loop.pendingLock.Unlock()
	timeout, block := loop.pollTimeout()
	if p := loop.io; p != nil && p.q != nil {
		if !block {
			timeout = 0
		}
		loop.pollQueue(p, timeout)
	} else if block {
		idle := nodehost.Hrtime()
		if timeout < 0 {
			<-loop.wakeupChan
		} else if timeout > 0 {
			t := time.NewTimer(timeout)
			select {
			case <-loop.wakeupChan:
			case <-t.C:
			}
			t.Stop()
		}
		loop.idleNs.Add(nodehost.Hrtime() - idle)
	}
	loop.updateTime() // uv__io_poll updates the loop time once the wait returns
	loop.events += int64(loop.runPending(false))
	// uv_run runs what the poll phase fed (write and shutdown callbacks) up to eight times.
	for i := 0; i < 8 && len(loop.feeds) > 0 && !loop.stopping(); i++ {
		loop.runFeeds()
	}
}

// pollTimeout is uv__backend_timeout: no wait when an immediate is due or the loop is stopping,
// until the next timer's expiry when there is one, else until something arrives (negative).
func (loop *EventLoop) pollTimeout() (time.Duration, bool) {
	if loop.stopping() || loop.immediateIdle || loop.refedNatives > 0 || len(loop.closing) > 0 || len(loop.feeds) > 0 || !loop.alive() {
		return 0, false
	}
	next := loop.nextTimer()
	if next == nil {
		return -1, true
	}
	since := loop.updateTime()
	ms := next.expiry - loop.now
	if ms <= 0 {
		return 0, false
	}
	// uv_now is whole milliseconds; waiting to the next one boundary past the expiry is what
	// libuv's timer does. The fraction past uv_now comes from the same clock reading: a second
	// reading, taken after the goroutine was descheduled, can make the wait negative: poll then
	// waits forever.
	elapsed := since - time.Duration(loop.now)*time.Millisecond
	return time.Duration(ms)*time.Millisecond - elapsed, true
}

// runPending runs the poll queue's jobs, each followed by a checkpoint, and returns how many ran.
// Stop does not hold them back (a ClearTimeout submitted before it still clears), a fatal error does.
//
// At the start of a run (startup) a Handle's callbacks stay queued for the poll phase: libuv
// delivers I/O only there, so an unreferenced handle's completion does not run when nothing else
// keeps the loop alive.
func (loop *EventLoop) runPending(startup bool) int {
	jobs := orderAsync(loop.takePending())
	if startup {
		var io, rest []pollJob
		for _, j := range jobs {
			if j.io || j.task {
				io = append(io, j)
			} else {
				rest = append(rest, j)
			}
		}
		if len(io) > 0 {
			loop.pendingLock.Lock()
			loop.pending = append(io, loop.pending...)
			loop.pendingLock.Unlock()
		}
		jobs = rest
	}
	for k, j := range jobs {
		if loop.fatal != nil {
			// What is left runs next time the loop runs (the requests' completions are dropped).
			var keep []pollJob
			for _, r := range jobs[k:] {
				if r.async {
					loop.pendingAsync--
				} else {
					keep = append(keep, r)
				}
			}
			loop.pendingLock.Lock()
			loop.pending = append(keep, loop.pending...)
			loop.pendingLock.Unlock()
			return k
		}
		if j.async {
			loop.pendingAsync--
		}
		loop.afterCallback(j.run(), true)
	}
	return len(jobs)
}

// afterCallback finishes a callback the way node's InternalCallbackScope does: an exception it
// threw is an uncaught exception, and otherwise the checkpoint runs. withCheckpoint false is for a
// caller that runs its own checkpoint (Run's script end, which the checkpoint itself is).
func (loop *EventLoop) afterCallback(err error, withCheckpoint bool) {
	if err == nil && withCheckpoint {
		err = loop.CallbackScope(func() error { return nil }) // the checkpoint is a scope's close
	}
	if err != nil && err != errUncaught {
		loop.uncaught(err) // a failed scope runs no checkpoint; the next callback's will
	}
}

// errUncaught is the error of a callback scope whose exception was uncaught in it (CallbackScope).
var errUncaught = errors.New("eventloop: the callback's exception was uncaught in its scope")

// CallbackScope runs fn in node's callback scope (InternalCallbackScope, with no async resource),
// one level deeper: the scopes fn's calls open are nested, and their close leaves the ticks and
// promise jobs alone. The outermost scope's close runs them, still inside it, as
// InternalCallbackScope::Close does at depth 1, and an exception fn or they throw there is uncaught
// inside it, as V8 reports one with no JS below: then CallbackScope returns errUncaught, which
// HandleError takes as handled. A nested scope returns fn's error to the JS below. It must be called
// on the loop.
func (loop *EventLoop) CallbackScope(fn func() error) error {
	h, err := loop.hooks()
	if err != nil {
		return err
	}
	h.scopeDepth++
	defer func() { h.scopeDepth-- }()
	if err = fn(); h.scopeDepth > 1 {
		return err
	}
	if err == nil && !loop.stopping() {
		err = loop.checkpoint()
	}
	if err != nil {
		loop.HandleError(err)
		return errUncaught
	}
	return nil
}

// ── the task queues ──────────────────────────────────────────────────────────────────────────────

func (loop *EventLoop) installTaskQueue() error {
	vm := loop.vm
	if err := loop.installNextTick(); err != nil {
		return err
	}
	if err := loop.installQueueMicrotask(); err != nil {
		return err
	}
	g, err := vm.GlobalObject()
	if err != nil {
		return err
	}
	errCtor, err := g.Get("Error")
	if err != nil {
		return err
	}
	errProto, err := errCtor.Get("prototype")
	if err != nil {
		return err
	}
	toString, err := errProto.Get("toString")
	if err != nil {
		return err
	}
	loop.errorToString = toString.Keep()
	return nil
}

// AttachProcess makes process (the process module's object) the loop's: the loop emits its
// 'uncaughtException', 'unhandledRejection', 'beforeExit' and 'exit' events and calls its
// _fatalException. The process module calls it, and puts the loop's members on process (process.go).
func (loop *EventLoop) AttachProcess(process js.Value) error {
	loop.process = process
	return nil
}

// runMicrotasks is V8's microtask checkpoint.
func (loop *EventLoop) runMicrotasks() error {
	if err := loop.vm.PerformMicrotaskCheckpoint(); err != nil {
		return err
	}
	// A promise hook's exception is an uncaught exception, as V8's message listener reports it.
	for _, err := range loop.vm.PromiseHookErrors() {
		var ex *js.Exception
		if !errors.As(err, &ex) {
			return err
		}
		if err := loop.TriggerUncaughtException(ex.Value(), false); err != nil {
			return err
		}
	}
	return nil
}

// checkpoint is what node runs when a callback scope closes (InternalCallbackScope::Close, and
// runNextTicks between two timers or immediates): the microtasks when no tick is queued, and then,
// when there are ticks or rejections to report, processTicksAndRejections.
func (loop *EventLoop) checkpoint() error { return loop.checkpointIn(false) }

// runNextTicks is the checkpoint as JS calls it, in a frame of node's runNextTicks called on this.
func (loop *EventLoop) runNextTicks(this js.Value) error {
	return loop.vm.InFrame(loop.nextTicksSites[0], this, func() error { return loop.checkpointIn(true) })
}

// checkpointIn is checkpoint, inRunNextTicks when the newest host frame is runNextTicks's.
func (loop *EventLoop) checkpointIn(inRunNextTicks bool) error {
	if !loop.vm.CallbacksQueued(loop.ticks) {
		if err := loop.runMicrotasks(); err != nil {
			return err
		}
	}
	if !loop.vm.CallbacksQueued(loop.ticks) && !loop.hasRejectionToWarn {
		return nil
	}
	this := loop.process // node's C++ calls processTicksAndRejections on process, runNextTicks plainly
	if inRunNextTicks {
		loop.vm.MoveFrame(loop.nextTicksSites[1])
		this = js.Value{}
	}
	return loop.vm.InFrame(loop.tickSites[0], this, func() error {
		for {
			if err := loop.runTicks(); err != nil {
				return err
			}
			loop.vm.MoveFrame(loop.microtaskSite)
			if err := loop.runMicrotasks(); err != nil {
				return err
			}
			if loop.vm.CallbacksQueued(loop.ticks) {
				continue
			}
			loop.vm.MoveFrame(loop.rejectionSite)
			more, err := loop.processPromiseRejections()
			if err != nil {
				return err
			}
			if !more {
				break
			}
		}
		loop.hasRejectionToWarn = false
		return nil
	})
}

// ── uncaught exceptions ──────────────────────────────────────────────────────────────────────────

// uncaught handles an error a callback returned: an exception nothing caught goes to node's
// uncaught-exception handling; an exit (process.exit, a fatal exception reported deeper down) or
// an engine fault stops the loop.
func (loop *EventLoop) uncaught(err error) {
	var ex *js.Exception
	var ee *ExitError
	switch {
	case errors.As(err, &ee):
		loop.fatal = ee
	case errors.As(err, &ex):
		loop.triggerUncaught(ex.Value(), false)
	default:
		loop.fatal = err
	}
}

// triggerUncaught is node's TriggerUncaughtException: process._fatalException (taskqueue.js's
// fatalException) emits 'uncaughtException'; when nothing handled it, the error is reported and
// the loop stops with process.exitCode (1 unless an 'exit' listener changed it). It reports
// whether the exception was handled.
func init() {
	builtin.TriggerUncaught = func(r *js.Runtime, err js.Value, fromPromise bool) error {
		if loop := Get(r); loop != nil {
			return loop.TriggerUncaughtException(err, fromPromise)
		}
		return r.Throw(err)
	}
}

// TriggerUncaughtException is node's triggerUncaughtException(err, fromPromise): nil when an
// 'uncaughtException' listener handled err; otherwise the process is over, and the returned error
// unwinds every JS frame.
func (loop *EventLoop) TriggerUncaughtException(errVal js.Value, fromPromise bool) error {
	if loop.triggerUncaught(errVal, fromPromise) {
		return nil
	}
	return &js.EngineError{Err: loop.fatal}
}

func (loop *EventLoop) triggerUncaught(errVal js.Value, fromPromise bool) bool {
	site := loop.throwSite(errVal, fromPromise)
	handled, err := loop.fatalException(errVal, fromPromise, site)
	if err != nil {
		var ee *ExitError
		var ex *js.Exception
		switch {
		case errors.As(err, &ee): // process.exit() in a listener
			loop.fatal = ee
		case errors.As(err, &ex): // the handler threw: kExceptionInFatalExceptionHandler
			loop.report(ex.Value(), loop.throwSite(ex.Value(), false))
			loop.traceExit(7)
			loop.fatal = &ExitError{Code: 7, Err: loop.rendered(ex)}
		default:
			loop.fatal = err
		}
		return false
	}
	if handled.ToBoolean() {
		return true
	}
	loop.report(errVal, site)
	code := 1
	if loop.hasExitCode {
		code = loop.exitCode
	}
	loop.traceExit(code)
	loop.fatal = &ExitError{Code: code, Err: loop.rendered(loop.vm.Throw(errVal))}
	return false
}

// fatalException calls process._fatalException(err, fromPromise), which code may replace; without a
// function there, the error is reported and the process ends with code 6, as node's
// TriggerUncaughtException ends it (kInvalidFatalExceptionMonkeyPatching).
func (loop *EventLoop) fatalException(errVal js.Value, fromPromise bool, site fatalSite) (js.Value, error) {
	if !loop.process.IsObject() {
		return loop.vm.ToValue(false)
	}
	fn, err := loop.process.Get("_fatalException")
	if err != nil {
		return js.Value{}, err
	}
	if !fn.IsFunction() {
		loop.report(errVal, site)
		loop.traceExit(6)
		return js.Value{}, &ExitError{Code: 6, Err: loop.vm.Throw(errVal)}
	}
	promised, err := loop.vm.ToValue(fromPromise)
	if err != nil {
		return js.Value{}, err
	}
	return loop.vm.Call(fn, loop.process, errVal, promised)
}

// fatalSite is where the message of an exception a fatal report is about points, when it points
// anywhere, and the message's stack trace, when it keeps one (--trace-uncaught).
type fatalSite struct {
	js.ThrowSite
	ok      bool
	stack   []js.StackFrame
	stackOK bool
}

// throwSite is where the message of errVal points (V8's message location): the site of its throw,
// unless it is a rejection's, whose message is made from the error itself (Exception::CreateMessage),
// as is that of a value no JS threw: at the first frame of its stack trace with a script, else at
// the frame running now (promises.js calling triggerUncaughtException).
func (loop *EventLoop) throwSite(errVal js.Value, fromPromise bool) fatalSite {
	var s fatalSite
	thrown := false
	if !fromPromise {
		s.ThrowSite, s.ok = loop.vm.ThrowSite(errVal)
		thrown = s.ok
	}
	if !s.ok {
		s.ThrowSite, s.ok = loop.vm.ErrorSite(errVal)
	}
	if !s.ok {
		s.ThrowSite, s.ok = loop.vm.CurrentSite()
	}
	s.stack, s.stackOK = loop.vm.MessageStack(errVal, thrown)
	return s
}

// ReportFatal writes the diagnostic report of a fatal exception, when r's options ask for one
// (--report-uncaught-exception): message is its event. The process package sets it.
var ReportFatal = func(r *js.Runtime, message string, err js.Value) {}

// Argv0 is the name r's program was run by (node's env->argv()[0], process.argv0), "" for none. The
// process package sets it.
var Argv0 = func(r *js.Runtime) string { return "" }

// programName is how node's --trace-uncaught hint names the program: argv0's file name without its
// extension (std::filesystem's replace_extension, then filename), "node" for none.
func programName(argv0 string) string {
	if argv0 == "" {
		argv0 = "node"
	}
	seps := "/"
	if filepath.Separator == '\\' {
		seps = `\/`
	}
	name := argv0[strings.LastIndexAny(argv0, seps)+1:]
	if name != "." && name != ".." {
		if i := strings.LastIndexByte(name, '.'); i > 0 {
			name = name[:i]
		}
	}
	return name
}

// report writes node's report of a fatal exception to stderr (ReportFatalException): the error's
// arrow message -- the one it has (a compile's), else, for a native error, the line its message
// points at with a caret under the place (AppendExceptionLine) -- unless its stack has it already
// (DecorateErrorStack), then the error as util.inspect shows it. With no such text (a primitive) it
// is fatalText and node's --trace-uncaught hint. Then the diagnostic report, if one is asked for,
// with --trace-uncaught the message's stack trace ("Thrown at:"), which replaces the hint, and the
// node version, unless --no-extra-info-on-fatal-exception. For a value that is not a native
// error, the line goes out at once (AppendExceptionLine), with no blank line after.
func (loop *EventLoop) report(errVal js.Value, site fatalSite) {
	var b strings.Builder
	arrow, decorated := loop.arrowOf(errVal)
	var src string
	if site.ok && arrow == "" {
		src = builtin.ThrowSource(loop.vm, site.ThrowSite)
	}
	if errVal.IsObject() && loop.vm.IsNativeError(errVal) && arrow == "" {
		arrow = src
	} else if src != "" {
		b.WriteString("\n" + src)
	}
	if decorated {
		arrow = ""
	}
	message := "Exception"
	traceUncaught := builtin.OptionBool(loop.vm, "--trace-uncaught")
	if trace, ok := loop.formatFatal(errVal); ok {
		b.WriteString(arrowLine(arrow) + trace + "\n")
	} else {
		text, msg, named := fatalText(errVal)
		if named {
			message = msg
			text = arrowLine(arrow) + text
		}
		b.WriteString(text + "\n")
		if !traceUncaught {
			b.WriteString("(Use `" + programName(Argv0(loop.vm)) + " --trace-uncaught ...` to show where the exception was thrown)\n")
		}
	}
	loop.stderr.Write(builtin.CStdio(b.String()))
	ReportFatal(loop.vm, message, errVal)
	if traceUncaught && site.stackOK {
		loop.stderr.Write(builtin.CStdio("Thrown at:\n" + builtin.FormatStackTrace(site.stack, false) + "\n"))
	}
	if v, _ := builtin.RuntimeOptions(loop.vm).Value("--extra-info-on-fatal-exception").(bool); v {
		loop.stderr.Write(builtin.CStdio("\nNode.js " + NodeVersion + "\n"))
	}
}

// arrowLine is the line an arrow message takes before the error, "" for none.
func arrowLine(arrow string) string {
	if arrow == "" {
		return ""
	}
	return arrow + "\n"
}

// arrowOf is the arrow message err has (node's arrow_message_private_symbol), "" for none, and
// whether its stack starts with it (decorated_private_symbol).
func (loop *EventLoop) arrowOf(err js.Value) (arrow string, decorated bool) {
	if !err.IsObject() {
		return "", false
	}
	if sym, serr := builtin.PrivateSymbol(loop.vm, "arrow_message_private_symbol"); serr == nil {
		if v, gerr := err.GetKey(sym); gerr == nil && v.IsString() {
			arrow = v.String()
		}
	}
	if sym, serr := builtin.PrivateSymbol(loop.vm, "decorated_private_symbol"); serr == nil {
		if v, gerr := err.GetKey(sym); gerr == nil {
			decorated = v.ToBoolean()
		}
	}
	return arrow, decorated
}
