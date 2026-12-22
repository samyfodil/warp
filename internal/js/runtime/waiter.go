package runtime

// The Atomics waiter table: the spec's WaiterList (ECMA-262 "Waiter Lists"), one per
// (block, byteIndexInBuffer) pair, plus SuspendThisAgent / NotifyWaiter / RemoveWaiters.
//
// Process-global, like the store registry it keys off: a wait and the notify that ends it happen
// in different agents (VMs on different goroutines), and neither may touch the other's arena, so
// the rendezvous is Go state (a mutex, channels, a map).
//
// FIFO is the observable contract: Atomics.notify(ta, i, count) wakes the first count waiters in
// arrival order (test/built-ins/Atomics/notify/notify-in-order.js). The list is a slice; append is
// arrival order.
//
// One mutex is the critical section. The spec brackets [read the element ... AddWaiter] in
// EnterCriticalSection/LeaveCriticalSection because a notify landing in that window would be lost.
// waiterTab.mu spans it; it is coarser than one lock per list and strictly stronger.
//
// Nothing here calls JS. A record carries a promise cell, and a notify only sets a flag and pokes
// a channel. The promise is resolved on the owning agent's goroutine (drainAfterMain), or
// synchronously inside Atomics.notify when the notifier is the owner (NotifyWaiter step 2).

import (
	"math"
	"sync"
	"time"
)

// waiterKey names one WaiterList. The block is identified by its off-arena store HANDLE rather than by
// a pointer or an arena cell ref: a handle is process-global, monotonic and never recycled
// (sabstore.go), so a key can never come to mean a different buffer, and two agents holding the same
// store necessarily compute the same key. byteOff is the spec's byteIndexInBuffer — i × elementSize +
// the view's byteOffset — so two views of different shapes that address the same byte share one list.
type waiterKey struct {
	handle  uint32
	byteOff uint32
}

// waiterRecord is the spec's Waiter Record. Every field is guarded by waiterTab.mu except the
// immutable ones (key, owner, async, promCell, wake), which are written before the record is published
// by waiterAdd and only read after — the lock that publishes it is the happens-before edge.
type waiterRecord struct {
	key   waiterKey
	owner *VM // the agent that is waiting; only it may settle promCell

	// wake is signalled (non-blocking send on a buffered channel) when a notify removes this record. A
	// SYNC waiter owns its channel and blocks on it directly. Every ASYNC waiter of one agent SHARES
	// that agent's channel, because what has to wake is the agent's event loop, not the individual
	// wait: a coalesced signal is harmless, since the loop rescans all of its outstanding waits.
	wake chan struct{}

	onList   bool   // still on its WaiterList
	notified bool   // removed BY A NOTIFY, as opposed to by a timeout or a teardown
	result   string // [[Result]]: "ok" at birth, "timed-out" if the timeout wins

	async    bool
	promCell uint32    // async: the TagPromise cell this wait settles (a GC root while outstanding)
	deadline time.Time // async: [[TimeoutTime]]; zero ⇒ +∞
}

// waiterTab is the process-global table. A key with no waiters holds no entry, so a program that never
// waits never grows the map.
var waiterTab = struct {
	mu    sync.Mutex
	lists map[waiterKey][]*waiterRecord
}{lists: map[waiterKey][]*waiterRecord{}}

// waiterAdd is AddWaiter(WL, W): append, which is arrival order. Caller holds waiterTab.mu.
func waiterAdd(w *waiterRecord) {
	w.onList = true
	waiterTab.lists[w.key] = append(waiterTab.lists[w.key], w)
}

// waiterRemove is RemoveWaiter(WL, W), a no-op for a record a notify has already taken off the list.
// Caller holds waiterTab.mu.
func waiterRemove(w *waiterRecord) {
	if !w.onList {
		return
	}
	w.onList = false
	list := waiterTab.lists[w.key]
	for i, x := range list {
		if x == w {
			list = append(list[:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(waiterTab.lists, w.key)
	} else {
		waiterTab.lists[w.key] = list
	}
}

// waiterNotify is RemoveWaiters(WL, count) followed by NotifyWaiter on each: it takes the first count
// records in arrival order, marks and signals them, and returns them in that order. count is the
// spec's c — +∞ when the argument was omitted, so the default takes the whole list.
func waiterNotify(key waiterKey, count float64) []*waiterRecord {
	waiterTab.mu.Lock()
	defer waiterTab.mu.Unlock()
	list := waiterTab.lists[key]
	n := len(list)
	if !math.IsInf(count, 1) && count < float64(n) {
		n = int(count)
	}
	if n <= 0 {
		return nil
	}
	woken := append([]*waiterRecord(nil), list[:n]...)
	if rest := list[n:]; len(rest) == 0 {
		delete(waiterTab.lists, key)
	} else {
		// Copy rather than reslice: the tail keeps the original backing array alive along with the
		// pointers to the records just woken, which the owner agents are about to drop.
		waiterTab.lists[key] = append([]*waiterRecord(nil), rest...)
	}
	for _, w := range woken {
		w.onList = false
		w.notified = true // [[Result]] stays "ok"
		select {
		case w.wake <- struct{}{}:
		default: // already signalled: the receiver rescans under the lock, so one poke is enough
		}
	}
	return woken
}

// waitDuration converts a spec timeout t (ms, possibly +∞) to a Go duration. An overflowing t is reported as infinite rather than wrapped into a short wait.
func waitDuration(t float64) (d time.Duration, finite bool) {
	if math.IsInf(t, 1) || t >= float64(math.MaxInt64)/float64(time.Millisecond) {
		return 0, false
	}
	return time.Duration(t * float64(time.Millisecond)), true
}

// setTimeoutTime records [[TimeoutTime]] for an async record: now + t, or the zero Time for +∞.
func (w *waiterRecord) setTimeoutTime(t float64) {
	if d, finite := waitDuration(t); finite {
		w.deadline = time.Now().Add(d)
	}
}

// deadlineTimer arms a timer for this VM's cooperative deadline, or returns nil when none is set. A blocking wait never reaches the dispatch loop's safe point, so without it the deadline would be ignored. The stop func is always non-nil.
func (vm *VM) deadlineTimer() (<-chan time.Time, func()) {
	if vm.deadline.IsZero() {
		return nil, func() {}
	}
	t := time.NewTimer(time.Until(vm.deadline))
	return t.C, func() { t.Stop() }
}

// waiterSuspend is SuspendThisAgent(WL, W): block this goroutine until the record is notified, its
// timeout expires, the VM's deadline passes or an Interrupt stops it, then settle its [[Result]]. The
// callbacks RequestInterrupt queues meanwhile run, and the wait goes on, as V8 handles interrupts in a
// futex wait. Called with the critical section NOT held (the record is already on the list).
func (vm *VM) waiterSuspend(w *waiterRecord, t float64) error {
	var timeout <-chan time.Time
	if d, finite := waitDuration(t); finite {
		tm := time.NewTimer(d)
		defer tm.Stop()
		timeout = tm.C
	}
	deadline, stop := vm.deadlineTimer()
	defer stop()

	wake := vm.hostIntr.wakeChan()
	expired, interrupted := false, false
wait:
	for {
		if vm.mem.InterruptRequested() {
			interrupted = true
			break
		}
		vm.RunInterrupts()
		select {
		case <-w.wake:
			break wait
		case <-timeout:
			break wait
		case <-deadline:
			expired = true
			break wait
		case <-wake:
		}
	}
	// Whatever woke us, the record's fate is decided under the lock. A notify that lands between the
	// timer firing and this acquire still counts as a notify — that is the spec's "if notified is true,
	// W is no longer on the list; otherwise RemoveWaiter" — so the loser of that race sleeps zero extra
	// time and still reports "ok".
	waiterTab.mu.Lock()
	if !w.notified {
		w.result = "timed-out"
	}
	waiterRemove(w)
	notified := w.notified
	waiterTab.mu.Unlock()
	switch {
	case notified:
	case interrupted:
		return vm.interruptErr()
	case expired:
		return ErrDeadlineExceeded
	}
	return nil
}

// ── the async side: outstanding Atomics.waitAsync of THIS agent ───────────────────

// asyncWakeChan lazily creates this VM's shared wake channel. Buffered by one and only ever poked
// non-blockingly, so a notifying agent never blocks on an agent that is busy.
func (vm *VM) asyncWakeChan() chan struct{} {
	if vm.asyncWake == nil {
		vm.asyncWake = make(chan struct{}, 1)
	}
	return vm.asyncWake
}

// settleAsyncWait retires one of this VM's outstanding waitAsync records and fulfills its promise with
// [[Result]]. Only the owning agent ever calls it — a promise cell belongs to one arena.
func (vm *VM) settleAsyncWait(w *waiterRecord) error {
	s, err := vm.AllocString(w.result)
	if err != nil {
		return err
	}
	for i, x := range vm.asyncWaits {
		if x == w {
			vm.asyncWaits = append(vm.asyncWaits[:i], vm.asyncWaits[i+1:]...)
			break
		}
	}
	vm.fulfillPromise(w.promCell, s)
	return nil
}

// settleReadyWaits settles every outstanding waitAsync that has been notified (by this agent or
// another) or whose [[TimeoutTime]] has passed — the spec's EnqueueAtomicsWaitAsyncTimeoutJob, run
// from the event loop rather than from a timer thread that would have to touch this arena. Returns how
// many it settled. Must run at a quiescent point: it allocates and enqueues microtasks.
func (vm *VM) settleReadyWaits() (int, error) {
	if len(vm.asyncWaits) == 0 {
		return 0, nil
	}
	now := time.Now()
	var ready []*waiterRecord
	waiterTab.mu.Lock()
	for _, w := range vm.asyncWaits {
		switch {
		case w.notified:
			ready = append(ready, w)
		case vm.taskRunner != nil: // its timeout's own task times it out (timeOut)
		case !w.deadline.IsZero() && !now.Before(w.deadline):
			w.result = "timed-out"
			waiterRemove(w)
			ready = append(ready, w)
		}
	}
	waiterTab.mu.Unlock()
	// Off the list, a record is unreachable to every other agent, so its fields are ours alone now.
	for _, w := range ready {
		if err := vm.settleAsyncWait(w); err != nil {
			return len(ready), err
		}
	}
	return len(ready), nil
}

// awaitAsyncWaits blocks the agent until at least one outstanding waitAsync can make progress — a
// notify from any agent, or the earliest timeout. Reports false when there is nothing outstanding,
// which is what lets Run finally return.
func (vm *VM) awaitAsyncWaits() (bool, error) {
	if len(vm.asyncWaits) == 0 {
		return false, nil
	}
	var earliest time.Time
	waiterTab.mu.Lock()
	ready := false
	for _, w := range vm.asyncWaits {
		if w.notified {
			ready = true
			break
		}
		if !w.deadline.IsZero() && (earliest.IsZero() || w.deadline.Before(earliest)) {
			earliest = w.deadline
		}
	}
	waiterTab.mu.Unlock()
	if ready {
		return true, nil
	}
	var timeout <-chan time.Time
	if !earliest.IsZero() {
		tm := time.NewTimer(time.Until(earliest))
		defer tm.Stop()
		timeout = tm.C
	}
	deadline, stop := vm.deadlineTimer()
	defer stop()
	select {
	case <-vm.asyncWake:
	case <-timeout:
	case <-deadline:
		return true, ErrDeadlineExceeded
	}
	return true, nil
}

// releaseWaiters drops every outstanding waitAsync of this VM from the table. Part of Close: a record
// left behind names a dead arena's promise cell, and a later notify would go looking for an agent that
// no longer exists. A sync waiter can never be outstanding here — its goroutine is the one calling
// Close, and it is blocked inside waiterSuspend until it is not.
func (vm *VM) releaseWaiters() {
	if len(vm.asyncWaits) == 0 {
		return
	}
	waiterTab.mu.Lock()
	for _, w := range vm.asyncWaits {
		waiterRemove(w)
	}
	waiterTab.mu.Unlock()
	vm.asyncWaits = nil
}

// waitsPending reports whether an outstanding waitAsync is work the job drain must wait for: it is
// unless a foreground task runner settles them (SetForegroundTaskRunner).
func (vm *VM) waitsPending() bool { return vm.taskRunner == nil && len(vm.asyncWaits) != 0 }

// postSettle posts to the foreground task runner the task that settles this VM's notified waits
// (V8's ResolveAsyncWaiterPromisesTask), unless it is posted already. A notifying agent's
// goroutine calls it.
func (vm *VM) postSettle() {
	if vm.settlePosted.Swap(true) {
		return
	}
	vm.taskRunner(func() error {
		vm.settlePosted.Store(false)
		_, err := vm.settleReadyWaits()
		return err
	}, 0)
}

// timeOut is the delayed task of w's timeout (V8's AsyncWaiterTimeoutTask): a wait no notify took
// is timed out and settled.
func (vm *VM) timeOut(w *waiterRecord) error {
	waiterTab.mu.Lock()
	expired := w.onList
	if expired {
		w.result = "timed-out"
		waiterRemove(w)
	}
	waiterTab.mu.Unlock()
	if !expired {
		return nil
	}
	return vm.settleAsyncWait(w)
}
