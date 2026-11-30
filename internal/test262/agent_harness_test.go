package test262

// $262.agent: the test262 concurrency host API (INTERPRETING.md "agent"). atomicsHelper.js's waitUntil
// spins in the MAIN agent with no yield point, so it terminates only on another thread's write; a
// sequential fake hangs rather than fails.
//
// SHAPE:
//
//   - One agent = one fresh jsruntime.New over its own arena on its own goroutine, with the full harness
//     installed.
//   - A SharedArrayBuffer crosses agents as its off-arena store HANDLE (a u32), never as a Ref or a Go
//     pointer: a Ref is arena-relative and mem.grow reallocates the backing slice. The receiver adopts
//     via jsruntime.NewSharedArrayBufferFromHandle, which takes that VM's refcount before the receipt is
//     acknowledged; the sender is blocked in broadcast (a host call, so its collector cannot run) until
//     every ack, so the store is referenced at every instant of the handoff.
//   - Reports cross as Go strings under a mutex; a heap cell lives in exactly one arena.
//   - Every agent VM is Closed by its own goroutine's defer on every path: Close releases the VM's
//     adopted store refs and there is no finalizer backstop.
//
// LIFECYCLE. The controller registers itself (keyed by the MAIN VM) only when a test calls
// $262.agent.start. runOne tears it down on every exit path: close(done) unblocks any agent parked in
// receiveBroadcast, and wg.Wait() joins the workers. The join is bounded because every way an agent can
// block is bounded: receiveBroadcast selects on done, sleeps are finite, and JS execution (including a
// blocking Atomics.wait) is cut off by the deadline each worker arms at spawn. Under
// TEST262_DEADLINE_MS=0 agents are as unbounded as the main VM.

import (
	"fmt"
	"sync"
	"time"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// agentEpoch anchors monotonicNow for EVERY agent in the process: the values are DOMHighResTimeStamps
// on one shared monotonic clock, so timestamps taken in different agents are comparable — which is
// what the waitAsync duration tests do with them.
var agentEpoch = time.Now()

// agentMessage is one broadcast: the SAB's store handle plus the optional second value.
// INTERPRETING.md allows that second value to be an Int32 or a BigInt; it crosses here as a float64,
// which covers every Int32. No file in the corpus's Atomics tree passes a second value at all
// (verified over the 112 agent files), and a BigInt is a heap cell that cannot cross arenas — a
// non-number second argument is therefore delivered as undefined rather than half-translated.
type agentMessage struct {
	handle uint32
	num    float64
	hasNum bool
}

// agentWorker is the controller's view of one started agent.
type agentWorker struct {
	bcast   chan agentMessage // cap 1: the pending broadcast (sent at most once per test)
	ack     chan struct{}     // cap 1: receipt signal — sent only AFTER the worker VM adopted the handle
	started chan struct{}     // closed when the worker is loaded and about to Run ($262.agent.start blocks on it)
	exited  chan struct{}     // closed when the worker goroutine returns (its VM is closed by then)
}

// agentController is the per-main-VM hub the $262.agent host functions meet at.
type agentController struct {
	mu      sync.Mutex
	agents  []*agentWorker
	reports []string      // FIFO; getReport pops the front ("reads an incoming string from any agent")
	done    chan struct{} // closed by agentTeardown — the "test is over" signal every worker selects on
	wg      sync.WaitGroup
}

// agentCtls maps a MAIN VM to its controller. Populated lazily by the first $262.agent.start (see
// LIFECYCLE above); read by the sibling host functions and consumed by agentTeardown.
var (
	agentCtlMu sync.Mutex
	agentCtls  = map[*jsruntime.VM]*agentController{}
)

// agentCtl returns v's controller, creating and registering it on first use.
func agentCtl(v *jsruntime.VM) *agentController {
	agentCtlMu.Lock()
	defer agentCtlMu.Unlock()
	c := agentCtls[v]
	if c == nil {
		c = &agentController{done: make(chan struct{})}
		agentCtls[v] = c
	}
	return c
}

// agentCtlLookup returns v's controller or nil — for the host functions that are meaningful without
// one (getReport before any start returns null; broadcast with no agents has nobody to wait for).
func agentCtlLookup(v *jsruntime.VM) *agentController {
	agentCtlMu.Lock()
	defer agentCtlMu.Unlock()
	return agentCtls[v]
}

// agentTeardown ends v's agent world: signal, join, forget. Runs on EVERY runOne exit path (a defer
// right next to the main VM's Close). A VM that never started an agent pays one map lookup.
func agentTeardown(v *jsruntime.VM) {
	agentCtlMu.Lock()
	c := agentCtls[v]
	delete(agentCtls, v)
	agentCtlMu.Unlock()
	if c == nil {
		return
	}
	close(c.done)
	c.wg.Wait() // bounded — see LIFECYCLE at the top of this file
}

// installAgent builds the MAIN-side $262.agent object (start/broadcast/getReport/sleep/monotonicNow)
// onto d262. The worker-side flavor is installAgentSide — a different member set by contract.
func installAgent(v *jsruntime.VM, d262 value.Value) error {
	ag, err := v.NewObject()
	if err != nil {
		return err
	}
	for name, fn := range map[string]jsruntime.HostFunc{
		"start":        hostAgentStart,
		"broadcast":    hostAgentBroadcast,
		"getReport":    hostAgentGetReport,
		"sleep":        hostAgentSleep,
		"monotonicNow": hostAgentMonotonicNow,
	} {
		gv, err := v.DefineHostFunc(fn)
		if err != nil {
			return err
		}
		if err := v.SetProperty(ag, name, gv); err != nil {
			return err
		}
	}
	return v.SetProperty(d262, "agent", ag)
}

// hostAgentStart is $262.agent.start(src): run src concurrently in a fresh agent. The source is
// parsed and compiled HERE, on the calling goroutine, so a broken agent script surfaces as this
// test's engine error instead of a silent forever-mute agent. Per INTERPRETING.md it blocks until
// the agent is running — i.e. loaded, harness installed, about to enter Run.
func hostAgentStart(v *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
	src := v.ToString(argAt(args, 0))
	prog, err := parser.Parse("agent.js", src)
	if err != nil {
		return value.Undefined, fmt.Errorf("$262.agent.start: agent source does not parse: %w", err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		return value.Undefined, fmt.Errorf("$262.agent.start: agent source does not compile: %w", err)
	}
	c := agentCtl(v)
	w := &agentWorker{
		bcast:   make(chan agentMessage, 1),
		ack:     make(chan struct{}, 1),
		started: make(chan struct{}),
		exited:  make(chan struct{}),
	}
	c.mu.Lock()
	c.agents = append(c.agents, w)
	c.mu.Unlock()
	c.wg.Add(1)
	go runAgent(c, w, art)
	select {
	case <-w.started:
	case <-w.exited: // died before Run (load/harness failure) — the test will fail on its own silence
	}
	return value.Undefined, nil
}

// runAgent is one agent's whole life, on its own goroutine. The defers are the contract: exited
// closes and wg releases no matter what, and the VM is Closed on success, error, and panic paths
// alike (a deferred Close runs during a panic's unwind; the recover then stops the panic from
// killing the process — the corpus treats an adversarial file's panic as that file's problem, and
// an agent's panic must not be louder than a main VM's, which runOne already recovers).
func runAgent(c *agentController, w *agentWorker, art *bytecode.Artifact) {
	defer c.wg.Done()
	defer close(w.exited)
	defer func() { recover() }()
	av := jsruntime.New(mem.New(arenaMB()<<20, corpusStackBytes), tierOpts()...)
	defer av.Close() // releases this VM's adopted store refs; there is no finalizer backstop
	deadline := time.Time{}
	if d := perFileDeadline(); d > 0 {
		deadline = time.Now().Add(d)
		av.SetDeadline(deadline) // bounds Atomics.wait and busy JS loops alike — what makes teardown's join finite
	}
	err := func() error {
		if err := av.LoadProgram(art); err != nil {
			return err
		}
		if err := installHarness(av); err != nil {
			return err
		}
		return installAgentSide(av, c, w, deadline)
	}()
	close(w.started)
	if err != nil {
		return
	}
	// The outcome is deliberately dropped: an agent that throws (or hits its deadline) simply goes
	// quiet, and the main agent observes that as a missing report / an un-bumped counter — the same
	// signal a crashed d8 worker gives its main thread.
	av.Run()
}

// installAgentSide replaces the worker VM's $262.agent (installHarness put the main flavor there)
// with the member set an agent script sees: receiveBroadcast/report/leaving/sleep/monotonicNow.
func installAgentSide(av *jsruntime.VM, c *agentController, w *agentWorker, deadline time.Time) error {
	// receiveBroadcast(cb): block until the broadcast arrives, adopt the SAB into THIS VM, ack, then
	// run cb(sab, id). Blocking in place is within contract ("no code should follow the call").
	// Adopt-BEFORE-ack is the load-bearing order: the sender stays blocked — holding its own store
	// ref, unable to collect — until the ack, so the store's refcount can never touch zero mid-handoff.
	receive := func(v *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
		var timeout <-chan time.Time
		if !deadline.IsZero() {
			tm := time.NewTimer(time.Until(deadline))
			defer tm.Stop()
			timeout = tm.C
		}
		select {
		case msg := <-w.bcast:
			sab, err := v.NewSharedArrayBufferFromHandle(msg.handle)
			if err != nil {
				return value.Undefined, err
			}
			w.ack <- struct{}{} // cap 1, sent once: never blocks even if broadcast already gave up
			second := value.Undefined
			if msg.hasNum {
				second = value.Number(msg.num)
			}
			if cb := argAt(args, 0); cb.IsFunction() {
				return v.Call(cb, value.Undefined, []value.Value{sab, second})
			}
			return value.Undefined, nil
		case <-c.done: // the test is over and nobody will ever broadcast — unwind promptly
			return value.Undefined, jsruntime.ErrDeadlineExceeded
		case <-timeout:
			return value.Undefined, jsruntime.ErrDeadlineExceeded
		}
	}
	report := func(v *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
		s := v.ToString(argAt(args, 0)) // "converted to a string" — INTERPRETING.md makes this explicit
		c.mu.Lock()
		c.reports = append(c.reports, s)
		c.mu.Unlock()
		return value.Undefined, nil
	}
	// leaving() only signals that the agent MAY be terminated; termination here is the script simply
	// ending, so there is nothing to do.
	leaving := func(_ *jsruntime.VM, _ value.Value, _ []value.Value) (value.Value, error) {
		return value.Undefined, nil
	}
	ag, err := av.NewObject()
	if err != nil {
		return err
	}
	for name, fn := range map[string]jsruntime.HostFunc{
		"receiveBroadcast": receive,
		"report":           report,
		"leaving":          leaving,
		"sleep":            hostAgentSleep,
		"monotonicNow":     hostAgentMonotonicNow,
	} {
		gv, err := av.DefineHostFunc(fn)
		if err != nil {
			return err
		}
		if err := av.SetProperty(ag, name, gv); err != nil {
			return err
		}
	}
	d262, err := av.GetProperty(av.GlobalThis(), "$262")
	if err != nil {
		return err
	}
	return av.SetProperty(d262, "agent", ag)
}

// hostAgentBroadcast is $262.agent.broadcast(sab, id): hand the SAB to every started agent and block
// until all have retrieved it. "Retrieved" here means ADOPTED — each worker's ack comes only after
// its VM holds its own store ref — which is what lets the main test drop the buffer the moment this
// returns. The wait is bounded by the per-file deadline: an agent that dies before receiving would
// otherwise hang this host call, and a host call is invisible to the main VM's own deadline (the
// dispatch loop isn't running). An agent that has EXITED is not waited for — it can never retrieve,
// the test is already broken, and letting the main continue turns a would-be hang into a real
// failure signal.
func hostAgentBroadcast(v *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
	h, ok := v.SharedArrayBufferHandle(argAt(args, 0))
	if !ok {
		return throwTest262(v, "$262.agent.broadcast requires a SharedArrayBuffer")
	}
	msg := agentMessage{handle: h}
	if a := argAt(args, 1); a.IsNumber() {
		msg.num, msg.hasNum = v.ToNumber(a), true
	}
	c := agentCtlLookup(v)
	if c == nil {
		return value.Undefined, nil // no agents were ever started; nobody to hand it to
	}
	c.mu.Lock()
	workers := append([]*agentWorker(nil), c.agents...)
	c.mu.Unlock()
	var timeout <-chan time.Time
	if d := perFileDeadline(); d > 0 {
		tm := time.NewTimer(d)
		defer tm.Stop()
		timeout = tm.C
	}
	for _, w := range workers {
		select {
		case w.bcast <- msg:
		case <-w.exited:
		case <-timeout:
			return value.Undefined, jsruntime.ErrDeadlineExceeded
		}
	}
	for _, w := range workers {
		select {
		case <-w.ack:
		case <-w.exited:
		case <-timeout:
			return value.Undefined, jsruntime.ErrDeadlineExceeded
		}
	}
	return value.Undefined, nil
}

// hostAgentGetReport is $262.agent.getReport(): the oldest unread report, or null. Never blocks —
// atomicsHelper.js paves over it with a JS sleep-loop wrapper, which is where the blocking lives.
func hostAgentGetReport(v *jsruntime.VM, _ value.Value, _ []value.Value) (value.Value, error) {
	c := agentCtlLookup(v)
	if c == nil {
		return value.Null, nil
	}
	c.mu.Lock()
	var s string
	ok := len(c.reports) > 0
	if ok {
		s, c.reports = c.reports[0], c.reports[1:]
	}
	c.mu.Unlock()
	if !ok {
		return value.Null, nil
	}
	return v.AllocString(s)
}

// hostAgentSleep is $262.agent.sleep(ms), on both sides of the boundary. A plain blocking sleep:
// the corpus's sleeps are all small (atomicsHelper's yield is 100ms, its polling loops 1ms), so no
// teardown shortcut is worth the extra select.
func hostAgentSleep(v *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
	if ms := v.ToNumber(argAt(args, 0)); ms > 0 {
		time.Sleep(time.Duration(ms * float64(time.Millisecond)))
	}
	return value.Undefined, nil
}

// hostAgentMonotonicNow is $262.agent.monotonicNow(): milliseconds (fractional — DOMHighResTimeStamp)
// on the process-wide monotonic clock shared by every agent.
func hostAgentMonotonicNow(_ *jsruntime.VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return value.Number(float64(time.Since(agentEpoch)) / float64(time.Millisecond)), nil
}
