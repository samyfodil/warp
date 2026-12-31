package runtime

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Threads are docs/56 §7.46: each is a goroutine, and they share the arena under a global
// interpreter lock. The GIL holder's frame stack, frames and held values are the runtime's; the
// others' are saved in their pyThread until they take the GIL back.

type pyThread struct {
	ident  int64
	frames []activeFrame
	roots  []Value
	cells  []uint32
	// args holds the arguments of the calls call runs on the thread, innermost last: a callee's
	// arguments live only for its call.
	args []Value
	// kwn holds the keyword names of the keyword calls running on the thread, as args holds their values.
	kwn []string
	// pend and pendVals are the thread's unwound frames' snapshots while another thread runs.
	pend     []pendLocals
	pendVals []Value
	// zero and the counts beside it are the thread's zero table while another thread runs (vm.go):
	// the objects it let go of, which its own next death point takes. Its Go code may still hold one
	// it is about to pass on, as a call's result, so no other thread's death point frees them.
	zero                           []Value
	zeroFloor, zeroKept, zeroRoots int
	zeroDue                        bool
	// stack is the thread's frame stack while another thread runs; cell is the TagStack cell it
	// lives in (0 for the main thread, whose stack is the arena's own).
	stack mem.Stack
	cell  mem.Ref
	// chunks are the stacks the thread's frames went on to when the one below was full, innermost
	// last, as CPython's data stack chunks; spare is the last one let go, kept for the next.
	chunks []stackChunk
	spare  mem.Ref
	// sentinels are the _set_sentinel locks, released (if the thread acquired them) when it ends.
	sentinels []Value
	// agHooks are sys.set_asyncgen_hooks' firstiter and finalizer, per thread as in CPython.
	agHooks [2]Value
	// ctx is the thread's current contextvars.Context, made empty at first use (ctxvars.go).
	ctx Value
	// cDepth is how deep the calls CPython guards with _Py_EnterRecursiveCall nest (calls through
	// __call__, repr, str, comparisons), against the C recursion limit.
	cDepth int
	// hostDepth counts the calls of Go functions under way, and found records what those that entered
	// Python found (hostunwind.go).
	hostDepth int
	found     []hostFound
	// ysig is the yield exec hands its resume (yielded); parked are the generators runParked keeps
	// on the frame stack, innermost last.
	ysig   yieldSignal
	parked []parkedLevel
	// imports are the imports the thread has under way, innermost last (enterImport).
	imports []moduleHold
	// cpu is how long the thread held the GIL before its last take, since when it took it last
	// (time.thread_time).
	cpu   time.Duration
	since time.Time
	// trace and profile are sys.settrace's and sys.setprofile's functions (zero for none); tracing
	// counts the hooks running, which are not traced themselves (tracing.go). jumpErr is why the
	// event a hook runs for, of stack entry jumpAt, forbids setting a frame's f_lineno, "" when it
	// allows it (jump.go); yielding marks a "return" event a yield sends.
	trace, profile Value
	tracing        int
	jumpErr        string
	jumpAt         int
	yielding       bool
	// holdSignals keeps a wait from running the main thread's signal handlers (bufEnter).
	holdSignals bool
}

// gil is the global interpreter lock. changed is closed and replaced at each take and release that
// a goroutine waits on (listen counts them); drop asks the holder to let a waiter run at its next safe point, and native code is asked through
// its loop poll (PreemptRunner), whose stop is SvcPySwitch.
type gil struct {
	mu       sync.Mutex
	held     bool
	waiters  int
	listen   int
	taken    uint64
	changed  chan struct{}
	drop     atomic.Bool
	interval atomic.Int64 // microseconds, as CPython keeps it
	// owner is the goroutine holding it (load.Goroutine), 0 while none does, with gilIdle set while
	// the holder is outside the runtime, its facade call over (Leave): any goroutine takes the GIL
	// from it as from no holder, and the holder takes it back with one CAS (Enter). One word, so
	// that no goroutine sees itself the holder while another takes the GIL from it. waiting counts the
	// goroutines in takeGIL's wait, each counted before it looks at owner, as Leave sets gilIdle
	// before it looks at waiting: one of the two sees the other.
	owner   atomic.Uintptr
	waiting atomic.Int32
}

// gilIdle is owner's mark of an idle holder, its top bit, which no load.Goroutine has: a user-space
// g pointer, or a goroutine id where there is no backend.
const gilIdle = ^(^uintptr(0) >> 1)

const defaultSwitchInterval = 5000 // microseconds

// errThreadExit unwinds a thread that took the GIL after the main thread finished: it runs no more
// Python, as CPython's daemon threads at finalization.
var errThreadExit = errors.New("py: thread exit")

// setDrop sets or withdraws the GIL's drop request, and with it the attention bit the back edges poll.
// The bit follows the flag: a request that races the withdrawal sets it again.
func (r *Runtime) setDrop(on bool) {
	r.gil.drop.Store(on)
	if on {
		r.m.SetAttention(mem.AttnSwitch)
		return
	}
	r.m.ClearAttention(mem.AttnSwitch)
	if r.gil.drop.Load() {
		r.m.SetAttention(mem.AttnSwitch)
	}
}

// takeIdle takes the GIL from an idle holder (Leave) for the running goroutine, false when the
// holder is not idle.
func (g *gil) takeIdle() bool {
	o := g.owner.Load()
	return o&gilIdle != 0 && g.owner.CompareAndSwap(o, load.Goroutine())
}

func (g *gil) broadcast() {
	if g.listen > 0 {
		close(g.changed)
		g.changed = make(chan struct{})
	}
}

func (r *Runtime) initThreads() {
	main := &pyThread{ident: 1}
	r.cur, r.mainThread = main, main
	r.publishIdent()
	r.publishContext()
	r.threads = map[int64]*pyThread{1: main}
	r.nextIdent = 2
	r.gil.held = true
	r.gil.owner.Store(load.Goroutine())
	r.gil.changed = make(chan struct{})
	r.gil.interval.Store(defaultSwitchInterval)
	r.finalize = make(chan struct{})
	r.exited = make(chan struct{}, 1)
	r.parked = map[mem.Ref][]chan struct{}{}
}

// HoldsGIL reports whether the running goroutine holds the GIL: a call into the runtime from it is
// a Go function the program called calling back.
func (r *Runtime) HoldsGIL() bool { return r.HeldBy(load.Goroutine()) }

// HeldBy reports whether goroutine me (Goroutine) holds the GIL.
func (r *Runtime) HeldBy(me uintptr) bool { return r.gil.owner.Load() == me }

// Goroutine names the running goroutine while it lives.
func Goroutine() uintptr { return load.Goroutine() }

// handIdle gives the GIL Leave left idle to the goroutines waiting for it, unless one took it.
func (g *gil) handIdle(idle uintptr) {
	g.mu.Lock()
	if g.owner.CompareAndSwap(idle, 0) {
		g.held = false
		g.broadcast()
	}
	g.mu.Unlock()
}

// clockOut adds the running thread's time since clockIn to its CPU time.
func (r *Runtime) clockOut() { r.cur.cpu += time.Since(r.cur.since) }

// clockIn starts the running thread's CPU clock.
func (r *Runtime) clockIn() { r.cur.since = time.Now() }

// releaseGIL lets another thread run; the caller's state stays in the runtime until another thread
// takes the GIL, which saves it in the caller's pyThread.
func (r *Runtime) releaseGIL() uint64 {
	if r.cpuClock {
		r.clockOut()
	}
	g := &r.gil
	g.mu.Lock()
	g.held = false
	g.owner.Store(0)
	n := g.taken
	g.broadcast()
	g.mu.Unlock()
	return n
}

// allowThreads runs fn with the GIL released, as Py_BEGIN_ALLOW_THREADS brackets a system call.
func (r *Runtime) allowThreads(fn func() error) error {
	t := r.cur
	r.releaseGIL()
	err := fn()
	if terr := r.takeGIL(t); terr != nil {
		return terr
	}
	return err
}

// takeGIL waits for the GIL and installs t's state. A waiter that sees no handoff for a switch
// interval asks the holder to drop it. Once the main thread has finished, any other thread that
// takes it gets errThreadExit.
func (r *Runtime) takeGIL(t *pyThread) error {
	g := &r.gil
	var timer *time.Timer
	g.mu.Lock()
	waiting := g.held
	if waiting {
		g.waiting.Add(1)
	}
	for g.held && !g.takeIdle() {
		ch, n := g.changed, g.taken
		g.waiters++
		g.listen++
		g.mu.Unlock()
		d := time.Duration(max(1, g.interval.Load())) * time.Microsecond
		if timer == nil {
			timer = time.NewTimer(d)
		} else {
			timer.Reset(d)
		}
		select {
		case <-ch:
			timer.Stop()
		case <-timer.C:
			g.mu.Lock()
			if g.held && g.taken == n {
				r.setDrop(true)
				r.m.PreemptRunner()
			}
			g.mu.Unlock()
		}
		g.mu.Lock()
		g.waiters--
		g.listen--
	}
	if waiting {
		g.waiting.Add(-1)
	}
	g.held = true
	g.owner.Store(load.Goroutine())
	g.taken++
	// A signal still waiting for the main thread keeps the next safe point looking, one posted
	// while the request was withdrawn too. With neither a request nor its bit up, nothing changes.
	if sig := r.sigTripped.Load(); sig || r.gil.drop.Load() || uint32(r.m.Attention()>>32)&mem.AttnSwitch != 0 {
		r.setDrop(sig)
		if r.sigTripped.Load() {
			r.setDrop(true)
		}
	}
	g.broadcast()
	g.mu.Unlock()
	if r.cur != t {
		r.cur.frames, r.cur.roots, r.cur.cells = r.frames, r.roots, r.cells
		r.cur.pend, r.cur.pendVals = r.pend, r.pendVals
		r.cur.zero, r.cur.zeroFloor, r.cur.zeroKept, r.cur.zeroRoots, r.cur.zeroDue = r.zero, r.zeroFloor, r.zeroKept, r.zeroRoots, r.zeroDue
		r.cur.stack = r.m.SwitchStack(t.stack)
		r.frames, r.roots, r.cells = t.frames, t.roots, t.cells
		r.pend, r.pendVals = t.pend, t.pendVals
		r.zero, r.zeroFloor, r.zeroKept, r.zeroRoots, r.zeroDue = t.zero, t.zeroFloor, t.zeroKept, t.zeroRoots, t.zeroDue
		if len(r.zeroOrphans) != 0 {
			r.zero = append(r.zero, r.zeroOrphans...)
			r.zeroOrphans = r.zeroOrphans[:0]
		}
		r.cur = t
		r.publishIdent()
		r.publishContext()
	}
	if r.cpuClock {
		t.since = time.Now()
	}
	if r.finalizing && t.ident != 1 {
		return errThreadExit
	}
	return nil
}

// switchPoint is a safe point's check for a waiting thread: the holder drops the GIL, waits until
// another thread has taken it (CPython's forced switching), and takes it back.
func (r *Runtime) switchPoint() error {
	if !r.gil.drop.Load() {
		return nil
	}
	if r.sigTripped.Load() && r.cur.ident == 1 {
		// A handler is Python, which a Go function calling another enters here (EnterHostCall).
		r.Reentered()
		if err := r.sigDispatch(); err != nil {
			return err
		}
	}
	t := r.cur
	n := r.releaseGIL()
	g := &r.gil
	g.mu.Lock()
	for g.taken == n && g.waiters > 0 {
		ch := g.changed
		g.listen++
		g.mu.Unlock()
		<-ch
		g.mu.Lock()
		g.listen--
	}
	g.mu.Unlock()
	return r.takeGIL(t)
}

// block releases the GIL while the thread waits for ch, until deadline (none when zero). It reports
// whether ch fired. The wait checks for an interrupt every 10ms, and a thread other than the main one
// stops waiting when the main thread finishes.
func (r *Runtime) block(ch <-chan struct{}, deadline time.Time) (bool, error) {
	t := r.cur
	r.releaseGIL()
	var expire <-chan time.Time
	if !deadline.IsZero() {
		tm := time.NewTimer(time.Until(deadline))
		defer tm.Stop()
		expire = tm.C
	}
	// Only the main thread reads sigWake: another's wait would take the wakeup from it.
	fin, wake := r.finalize, r.sigWake
	if t.ident == 1 {
		fin = nil
	}
	if t.ident != 1 || t.holdSignals {
		wake = nil
	}
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	fired := false
wait:
	for !r.m.InterruptRequested() {
		select {
		case <-ch:
			fired = true
			break wait
		case <-expire:
			break wait
		case <-fin:
			break wait
		case <-wake:
			// A signal: the main thread takes the GIL, runs its handler, and waits on (PEP 475).
			if !r.sigTripped.Load() {
				continue
			}
			if err := r.takeGIL(t); err != nil {
				return false, err
			}
			if err := r.sigDispatch(); err != nil {
				return false, err
			}
			r.releaseGIL()
		case <-tick.C:
		}
	}
	if err := r.takeGIL(t); err != nil {
		return fired, err
	}
	// A timer due while the thread waited has fired by now, however late its goroutine runs.
	if r.sig != nil {
		r.fireDue(r.sig)
	}
	if r.m.InterruptRequested() {
		return fired, ErrInterrupted
	}
	return fired, nil
}

// startThread is _thread.start_new_thread: a goroutine that takes the GIL and calls fn.
func (r *Runtime) startThread(fn, args, kwargs Value) (int64, error) {
	if r.finalizing {
		return 0, raise("RuntimeError", "can't create new thread at interpreter shutdown")
	}
	if err := r.holdImportLocks(); err != nil {
		return 0, err
	}
	if len(r.threads) > r.opts.MaxThreads {
		return 0, raise("RuntimeError", "can't start new thread")
	}
	size := r.stackSize
	if size == 0 {
		size = r.opts.MaxStack / 8
	}
	cell, err := r.m.Alloc(value.TagStack, uint32(size))
	if err != nil {
		return 0, raise("RuntimeError", "can't start new thread")
	}
	r.incRef(fn)
	r.incRef(args)
	r.incRef(kwargs)
	t := &pyThread{ident: r.nextIdent, cell: cell, stack: r.m.CellStack(cell), roots: []Value{fn, args, kwargs}}
	r.nextIdent++
	r.threads[t.ident] = t
	go r.threadMain(t)
	return t.ident, nil
}

func (r *Runtime) threadMain(t *pyThread) {
	err := r.takeGIL(t)
	if err == nil {
		fn := r.roots[0]
		_, err = r.callEx(fn, r.roots[1], r.roots[2])
		if pe, ok := err.(*PyError); ok && !r.isSystemExit(pe) {
			r.unraisableMsg(fn, err, "Exception ignored in thread started by")
		}
	}
	for _, l := range t.sentinels {
		if r.lockHeld(l) {
			r.lockRelease(l)
		}
	}
	r.dropLocals(t.ident)
	for _, v := range t.sentinels {
		r.disown(v)
	}
	for _, v := range t.agHooks {
		r.disown(v)
	}
	r.disown(t.ctx)
	t.ctx = Value{}
	r.publishContext()
	r.disown(t.trace)
	r.disown(t.profile)
	delete(r.threads, t.ident)
	r.dropRoots(0)
	r.dropPending(0)
	r.zeroOrphans = append(r.zeroOrphans, r.zero...)
	r.frames, r.roots, r.cells = nil, nil, nil
	r.pend, r.pendVals = nil, nil
	r.zero, r.zeroFloor, r.zeroKept, r.zeroRoots, r.zeroDue = nil, 0, 0, 0, false
	r.m.ForgetRunner()
	r.releaseGIL()
	select {
	case r.exited <- struct{}{}:
	default:
	}
}

// beginFinalizing is _PyRuntimeState_SetFinalizing, once the atexit callbacks ran: from here each
// thread but the main one unwinds when it next takes the GIL, so daemon threads stop before the
// standard streams are flushed and objects finalized.
func (r *Runtime) beginFinalizing() {
	if r.finalizing {
		return
	}
	r.finalizing = true
	close(r.finalize)
}

// finishThreads ends the run's threads once the main thread is done: threading._shutdown has joined
// the non-daemon ones; each other thread unwinds when it next takes the GIL.
func (r *Runtime) finishThreads() {
	r.beginFinalizing()
	main := r.cur
	for len(r.threads) > 1 {
		r.releaseGIL()
		<-r.exited
		r.takeGIL(main)
	}
}

// isSystemExit reports a SystemExit, which ends a thread silently.
func (r *Runtime) isSystemExit(pe *PyError) bool {
	exc, ok := r.caught(pe)
	if !ok {
		return false
	}
	is, err := r.isinstance(exc, typeValue(typeIDs["SystemExit"]))
	return err == nil && is
}

// Locks: a record in the arena, read and written under the GIL. A thread that has to wait parks a
// channel in r.parked under the record's cell; a release wakes the first.

func (r *Runtime) newLock(variant uint8) (Value, error) {
	var ref mem.Ref
	var err error
	if variant == model.RecLock {
		ref, err = r.newRecord(variant, rawInt(0))
	} else {
		ref, err = r.newRecord(variant, rawInt(0), rawInt(0))
	}
	if err != nil {
		return Value{}, err
	}
	kind := model.KLock
	if variant == model.RecRLock {
		kind = model.KRLock
	}
	return r.held(Value{Kind: kind, Payload: uint64(ref)}), nil
}

func isLock(v Value) bool { return v.Kind == model.KLock || v.Kind == model.KRLock }

func (r *Runtime) isRLock(l Value) bool { return l.Kind == model.KRLock }

func (r *Runtime) lockHeld(l Value) bool { return r.intField(mem.Ref(l.Payload), 0) != 0 }

// lockRelease frees l and wakes its first waiter.
func (r *Runtime) lockRelease(l Value) {
	ref := mem.Ref(l.Payload)
	r.setIntField(ref, 0, 0)
	if r.isRLock(l) {
		r.setIntField(ref, 1, 0)
	}
	if q := r.parked[ref]; len(q) > 0 {
		q[0] <- struct{}{}
		if len(q) == 1 {
			delete(r.parked, ref)
		} else {
			r.parked[ref] = q[1:]
		}
	}
}

// lockAcquire takes l for the current thread, waiting up to timeout seconds (forever when
// negative, not at all when blocking is false).
func (r *Runtime) lockAcquire(l Value, blocking bool, timeout float64) (bool, error) {
	ref := mem.Ref(l.Payload)
	rlock := r.isRLock(l)
	if rlock && r.intField(ref, 0) == r.cur.ident {
		n := r.intField(ref, 1)
		if n == math.MaxUint32 {
			return false, raise("OverflowError", "Internal lock count overflowed")
		}
		r.setIntField(ref, 1, n+1)
		return true, nil
	}
	var deadline time.Time
	if blocking && timeout >= 0 {
		deadline = time.Now().Add(time.Duration(timeout * float64(time.Second)))
	}
	r.held(l)
	for r.intField(ref, 0) != 0 {
		if !blocking || !deadline.IsZero() && !time.Now().Before(deadline) {
			return false, nil
		}
		ch := make(chan struct{}, 1)
		r.parked[ref] = append(r.parked[ref], ch)
		woke, err := r.block(ch, deadline)
		if !woke {
			r.unpark(ref, ch)
		}
		if err != nil {
			return false, err
		}
	}
	if rlock {
		r.setIntField(ref, 0, r.cur.ident)
		r.setIntField(ref, 1, 1)
	} else {
		r.setIntField(ref, 0, 1)
	}
	return true, nil
}

// unpark removes a waiter that gave up; one that a release already woke passes the wakeup on.
func (r *Runtime) unpark(ref mem.Ref, ch chan struct{}) {
	q := r.parked[ref]
	for i, c := range q {
		if c == ch {
			q = append(q[:i:i], q[i+1:]...)
			if len(q) == 0 {
				delete(r.parked, ref)
			} else {
				r.parked[ref] = q
			}
			return
		}
	}
	select {
	case <-ch:
		if r.intField(ref, 0) == 0 {
			if q := r.parked[ref]; len(q) > 0 {
				q[0] <- struct{}{}
				r.parked[ref] = q[1:]
				if len(q) == 1 {
					delete(r.parked, ref)
				}
			}
		}
	default:
	}
}

// acquireArgs parses acquire(blocking=True, timeout=-1) as CPython does.
func (r *Runtime) acquireArgs(args []Value, kw map[string]Value) (bool, float64, error) {
	if len(args) > 2 {
		return false, 0, raise("TypeError", "acquire() takes at most 2 arguments (%d given)", len(args))
	}
	blocking, timeout := Bool(true), Float(-1)
	if len(args) > 0 {
		blocking = args[0]
	}
	if len(args) > 1 {
		timeout = args[1]
	}
	if v, ok := kw["blocking"]; ok {
		blocking = v
	}
	if v, ok := kw["timeout"]; ok {
		timeout = v
	}
	b, err := r.truth(blocking)
	if err != nil {
		return false, 0, err
	}
	t, err := r.floatArg(timeout)
	if err != nil {
		return false, 0, err
	}
	switch {
	case !b && t != -1:
		return false, 0, raise("ValueError", "can't specify a timeout for a non-blocking call")
	case t < 0 && t != -1:
		return false, 0, raise("ValueError", "timeout value must be a non-negative number")
	case t > timeoutMax:
		return false, 0, raise("OverflowError", "timeout value is too large")
	}
	return b, t, nil
}

const timeoutMax = 9223372036.0

func (r *Runtime) lockRepr(l Value) string {
	ref := mem.Ref(l.Payload)
	state := "unlocked"
	if r.lockHeld(l) {
		state = "locked"
	}
	if r.isRLock(l) {
		return fmt.Sprintf("<%s _thread.RLock object owner=%d count=%d at %s>", state, r.intField(ref, 0), r.intField(ref, 1), idHex(l))
	}
	return fmt.Sprintf("<%s _thread.lock object at %s>", state, idHex(l))
}

var tyLock, tyRLock int

func threadModule() {
	tyLock, tyRLock = typeIDs["lock"], typeIDs["RLock"]
	typeModules["lock"], typeModules["RLock"] = "_thread", "_thread"
	valueBases[tyRLock] = true
	typeKinds[tyLock], typeKinds[tyRLock] = model.KLock, model.KRLock
	lockSelf := func(r *Runtime, args []Value, name string, t int) (Value, error) {
		if len(args) > 0 {
			if l := r.unwrap(args[0]); l.Kind == typeKinds[t] {
				return l, nil
			}
		}
		return Value{}, raise("TypeError", "descriptor '%s' requires a '_thread.%s' object", name, types[t].name)
	}
	for _, t := range []int{tyLock, tyRLock} {
		kind := typeKinds[t]
		acquire := func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
			l, err := lockSelf(r, args, "acquire", t)
			if err != nil {
				return Value{}, err
			}
			b, timeout, err := r.acquireArgs(args[1:], kw)
			if err != nil {
				return Value{}, err
			}
			ok, err := r.lockAcquire(l, b, timeout)
			return Bool(ok), err
		}
		names := []string{"acquire", "__enter__"}
		if t == tyLock {
			names = append(names, "acquire_lock")
		}
		for _, n := range names {
			def(n, kind, func(r *Runtime, args []Value) (Value, error) { return acquire(r, args, nil) })
			defKw(kind, n, []string{"blocking", "timeout"}, acquire)
		}
		release := func(r *Runtime, args []Value) (Value, error) {
			l, err := lockSelf(r, args, "release", t)
			if err != nil {
				return Value{}, err
			}
			ref := mem.Ref(l.Payload)
			if t == tyRLock {
				if r.intField(ref, 0) != r.cur.ident {
					return Value{}, raise("RuntimeError", "cannot release un-acquired lock")
				}
				if n := r.intField(ref, 1); n > 1 {
					r.setIntField(ref, 1, n-1)
					return None, nil
				}
			} else if !r.lockHeld(l) {
				return Value{}, raise("RuntimeError", "release unlocked lock")
			}
			r.lockRelease(l)
			return None, nil
		}
		def("release", kind, release)
		def("__exit__", kind, release)
		def("_at_fork_reinit", kind, func(r *Runtime, args []Value) (Value, error) {
			l, err := lockSelf(r, args, "_at_fork_reinit", t)
			if err == nil {
				r.setIntField(mem.Ref(l.Payload), 0, 0)
				if t == tyRLock {
					r.setIntField(mem.Ref(l.Payload), 1, 0)
				}
			}
			return None, err
		})
		def("__repr__", kind, func(r *Runtime, args []Value) (Value, error) {
			l, err := lockSelf(r, args, "__repr__", t)
			if err != nil {
				return Value{}, err
			}
			return r.newStr(r.lockRepr(l))
		})
	}
	def("release_lock", model.KLock, builtins[methods[methodKey{model.KLock, "release"}]].fn)
	for _, n := range []string{"locked", "locked_lock"} {
		def(n, model.KLock, func(r *Runtime, args []Value) (Value, error) {
			l, err := lockSelf(r, args, n, tyLock)
			if err != nil {
				return Value{}, err
			}
			return Bool(r.lockHeld(l)), nil
		})
	}
	defType(tyLock, "__new__", func(r *Runtime, args []Value) (Value, error) {
		return Value{}, raise("TypeError", "cannot create '_thread.lock' instances")
	})
	defType(tyRLock, "__new__", func(r *Runtime, args []Value) (Value, error) {
		v, err := r.newLock(model.RecRLock)
		if err != nil || len(args) == 0 || args[0].Kind == model.KType {
			return v, err
		}
		return r.newInstance(args[0], v)
	})
	def("_is_owned", model.KRLock, func(r *Runtime, args []Value) (Value, error) {
		l, err := lockSelf(r, args, "_is_owned", tyRLock)
		if err != nil {
			return Value{}, err
		}
		return Bool(r.intField(mem.Ref(l.Payload), 0) == r.cur.ident), nil
	})
	def("_recursion_count", model.KRLock, func(r *Runtime, args []Value) (Value, error) {
		l, err := lockSelf(r, args, "_recursion_count", tyRLock)
		if err != nil {
			return Value{}, err
		}
		if r.intField(mem.Ref(l.Payload), 0) != r.cur.ident {
			return Int(0), nil
		}
		return Int(r.intField(mem.Ref(l.Payload), 1)), nil
	})
	def("_release_save", model.KRLock, func(r *Runtime, args []Value) (Value, error) {
		l, err := lockSelf(r, args, "_release_save", tyRLock)
		if err != nil {
			return Value{}, err
		}
		ref := mem.Ref(l.Payload)
		if r.intField(ref, 1) == 0 {
			return Value{}, raise("RuntimeError", "cannot release un-acquired lock")
		}
		state, err := r.newTuple([]Value{Int(r.intField(ref, 1)), Int(r.intField(ref, 0))})
		if err == nil {
			r.lockRelease(l)
		}
		return state, err
	})
	def("_acquire_restore", model.KRLock, func(r *Runtime, args []Value) (Value, error) {
		l, err := lockSelf(r, args, "_acquire_restore", tyRLock)
		if err != nil {
			return Value{}, err
		}
		if len(args) != 2 || args[1].Kind != model.KTuple || r.tupleLen(mem.Ref(args[1].Payload)) != 2 {
			return Value{}, raise("TypeError", "_acquire_restore() argument must be a (count, owner) tuple")
		}
		count, owner := r.tupleAt(mem.Ref(args[1].Payload), 0), r.tupleAt(mem.Ref(args[1].Payload), 1)
		if _, err := r.lockAcquire(l, true, -1); err != nil {
			return Value{}, err
		}
		r.setIntField(mem.Ref(l.Payload), 0, int64(owner.Payload))
		r.setIntField(mem.Ref(l.Payload), 1, int64(count.Payload))
		return None, nil
	})

	spec("_thread").consts = func(r *Runtime) ([]moduleConst, error) {
		lock := typeValue(tyLock)
		doc, err := r.newStr("Thread-local data")
		if err != nil {
			return nil, err
		}
		local, err := r.goClass("_thread", "_local", typeValue(tyObject), localMembers, moduleConst{"__doc__", doc})
		if err != nil {
			return nil, err
		}
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		r.forever(local)
		r.hostClasses["_thread._local"] = local
		hookArgs, err := r.exceptHookArgsType()
		if err != nil {
			return nil, err
		}
		return []moduleConst{{"LockType", lock}, {"RLock", typeValue(tyRLock)}, {"_local", local},
			{"TIMEOUT_MAX", Float(timeoutMax)}, {"error", typeValue(typeIDs["RuntimeError"])}, {"_ExceptHookArgs", hookArgs}}, nil
	}
	start := func(r *Runtime, args []Value) (Value, error) {
		if len(args) < 2 || len(args) > 3 {
			return Value{}, raise("TypeError", "start_new_thread expected at least 2 arguments, got %d", len(args))
		}
		if !r.isCallable(args[0]) {
			return Value{}, raise("TypeError", "first arg must be callable")
		}
		if r.unwrap(args[1]).Kind != model.KTuple {
			return Value{}, raise("TypeError", "2nd arg must be a tuple")
		}
		kwargs := None
		if len(args) == 3 {
			if r.unwrap(args[2]).Kind != model.KDict {
				return Value{}, raise("TypeError", "optional 3rd arg must be a dictionary")
			}
			kwargs = args[2]
		}
		id, err := r.startThread(args[0], args[1], kwargs)
		return Int(id), err
	}
	modFn("_thread", "start_new_thread", start)
	modFn("_thread", "start_new", start)
	alloc := func(r *Runtime, args []Value) (Value, error) {
		if err := arity("allocate_lock", args, 0, 0); err != nil {
			return Value{}, err
		}
		return r.newLock(model.RecLock)
	}
	modFn("_thread", "allocate_lock", alloc)
	modFn("_thread", "allocate", alloc)
	ident := func(r *Runtime, args []Value) (Value, error) {
		if err := arity("get_ident", args, 0, 0); err != nil {
			return Value{}, err
		}
		return Int(r.cur.ident), nil
	}
	// interrupt_main is PyErr_SetInterruptEx: the signal arrives as if the system sent it, its handler
	// running in the main thread at its next check, unless the handler is SIG_IGN or SIG_DFL.
	modFn("_thread", "interrupt_main", func(r *Runtime, args []Value) (Value, error) {
		// PyArg_ParseTuple's "|i:signum" names its function signum.
		if len(args) > 1 {
			return Value{}, raise("TypeError", "signum() takes at most 1 argument (%d given)", len(args))
		}
		s := r.sigNum("SIGINT")
		if len(args) == 1 {
			n, err := r.parseInt(args[0])
			if err != nil {
				return Value{}, err
			}
			s = n
		}
		if s < 1 || s >= r.nsig() {
			return Value{}, raise("ValueError", "signal number out of range")
		}
		st := r.sigs()
		r.sigMu.Lock()
		h := st.handlers[s]
		r.sigMu.Unlock()
		if h != Int(0) && h != Int(1) {
			r.interruptMain(s)
		}
		return None, nil
	})
	modFn("_thread", "get_ident", ident)
	modFn("_thread", "get_native_id", ident)
	modFn("_thread", "_count", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_count", args, 0, 0); err != nil {
			return Value{}, err
		}
		return Int(int64(len(r.threads) - 1)), nil
	})
	yes := func(r *Runtime, args []Value) (Value, error) { return Bool(true), nil }
	modFn("_thread", "daemon_threads_allowed", yes)
	modFn("_thread", "_is_main_interpreter", yes)
	exit := func(r *Runtime, args []Value) (Value, error) {
		if err := arity("exit", args, 0, 0); err != nil {
			return Value{}, err
		}
		return Value{}, raise("SystemExit", "")
	}
	modFn("_thread", "exit", exit)
	modFn("_thread", "exit_thread", exit)
	modFn("_thread", "_set_sentinel", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_set_sentinel", args, 0, 0); err != nil {
			return Value{}, err
		}
		l, err := r.newLock(model.RecLock)
		if err != nil {
			return Value{}, err
		}
		r.own(l)
		r.cur.sentinels = append(r.cur.sentinels, l)
		return l, nil
	})
	modFn("_thread", "stack_size", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("stack_size", args, 0, 1); err != nil {
			return Value{}, err
		}
		old := r.stackSize
		if len(args) == 1 {
			size, err := r.clinicSsize(args[0])
			if err != nil {
				return Value{}, err
			}
			n := int64(size)
			switch {
			case n == 0:
			case n < 32768:
				return Value{}, raise("ValueError", "size not valid: %d bytes", n)
			case n > int64(r.opts.MaxStack):
				return Value{}, raise("ValueError", "size not valid: %d bytes", n)
			}
			r.stackSize = int(n)
		}
		return Int(int64(old)), nil
	})
	modFn("sys", "setswitchinterval", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("setswitchinterval", args, 1, 1); err != nil {
			return Value{}, err
		}
		s, err := r.floatArg(args[0])
		if err != nil {
			return Value{}, err
		}
		if s <= 0 {
			return Value{}, raise("ValueError", "switch interval must be strictly positive")
		}
		r.gil.interval.Store(int64(1e6 * s))
		return None, nil
	})
	modFn("sys", "getswitchinterval", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("getswitchinterval", args, 0, 0); err != nil {
			return Value{}, err
		}
		return Float(1e-6 * float64(r.gil.interval.Load())), nil
	})
}
