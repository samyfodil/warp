package runtime

import (
	"sync"
	"time"

	"github.com/samyfodil/warp/internal/mem"
)

// hostInterrupts are the callbacks RequestInterrupt queued for the VM's owner, the frame a stack walk
// starts at while they run at a loop's yield exit, and the channel that wakes an owner blocked in
// Atomics.wait for them or for Interrupt, as V8 wakes an isolate waiting on a futex.
type hostInterrupts struct {
	mu      sync.Mutex
	fns     []func()
	nudging bool
	closed  bool
	wake    chan struct{}
	topRef  mem.Ref
	top     *traceFrame
}

// wakeChan is the channel poke signals, made on first use.
func (h *hostInterrupts) wakeChan() chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.wake == nil {
		h.wake = make(chan struct{}, 1)
	}
	return h.wake
}

// poke wakes an owner blocked in Atomics.wait. Safe from any goroutine.
func (h *hostInterrupts) poke() {
	h.mu.Lock()
	if h.wake != nil {
		select {
		case h.wake <- struct{}{}:
		default:
		}
	}
	h.mu.Unlock()
}

// hostNudgeEvery is how often the runner is asked again for a yield exit while callbacks wait.
const hostNudgeEvery = time.Millisecond

// RequestInterrupt queues fn to run on the goroutine running this VM's JS at its next safe point (a
// loop's back edge in native code, the bytecode tier's sampled safe point, a long Go builtin's poll),
// after which the JS goes on: V8's Isolate::RequestInterrupt. With no JS running, fn waits for the
// next run, or for RunInterrupts. fn must not run JS. Safe from any goroutine; after Close, fn is
// dropped.
func (vm *VM) RequestInterrupt(fn func()) {
	h := &vm.hostIntr
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.fns = append(h.fns, fn)
	vm.mem.SetAttention(mem.AttnHost)
	vm.mem.PreemptRunner()
	if !h.nudging {
		h.nudging = true
		go vm.nudgeRunner()
	}
	if h.wake != nil {
		select {
		case h.wake <- struct{}{}:
		default:
		}
	}
}

// nudgeRunner asks the runner for a yield exit again every hostNudgeEvery while callbacks wait, as
// the profiler's ticker does: Go code the runner runs between a request and its next native entry can
// clear the ask, and that entry checks no attention bit.
func (vm *VM) nudgeRunner() {
	t := time.NewTicker(hostNudgeEvery)
	defer t.Stop()
	h := &vm.hostIntr
	for range t.C {
		h.mu.Lock()
		if len(h.fns) == 0 || h.closed {
			h.nudging = false
			h.mu.Unlock()
			return
		}
		vm.mem.PreemptRunner()
		h.mu.Unlock()
	}
}

// RunInterrupts runs the callbacks RequestInterrupt queued, in request order. The owner goroutine: a
// host whose loop waits for events runs them when it wakes, as no JS runs to reach a safe point.
func (vm *VM) RunInterrupts() {
	if !vm.mem.AttentionRequested(mem.AttnHost) {
		return
	}
	h := &vm.hostIntr
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	vm.mem.ClearAttention(mem.AttnHost)
	fns := h.fns
	h.fns = nil
	h.mu.Unlock()
	e := vm.enterGoCallback()
	for _, fn := range fns {
		fn()
	}
	vm.leaveGoCallback(&e)
}

// runInterruptsAt is RunInterrupts at a loop's yield exit, where native frame topRef runs in place and
// no exit names it: a stack walk in a callback starts at it.
func (vm *VM) runInterruptsAt(topRef mem.Ref, top traceFrame) {
	h := &vm.hostIntr
	h.topRef, h.top = topRef, &top
	defer func() { h.top = nil }()
	vm.RunInterrupts()
}

// closeInterrupts drops the waiting callbacks and refuses new ones, before Close gives the memory back:
// nothing asks its runner for a yield exit after.
func (vm *VM) closeInterrupts() {
	h := &vm.hostIntr
	h.mu.Lock()
	h.closed = true
	h.fns = nil
	h.mu.Unlock()
}
