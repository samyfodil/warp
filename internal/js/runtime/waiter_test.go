package runtime

// The Atomics waiter table: blocking, timing out, FIFO wake order, notify(count), and waitAsync —
// including the cross-agent case, where the notify arrives on another goroutine and the promise can
// only be settled by the owning agent's own event loop. Helpers (newAgent, shareInto, …) live in
// atomics_shared_test.go.

import (
	"fmt"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/samyfodil/warp/internal/mem"
)

// ── the waiter table ──────────────────────────────────────────────────────────────

// storeView is a direct handle on a shared store for a test DRIVER — the notifying/releasing side,
// which needs no JS at all. It talks to the same waiter table Atomics.notify does.
type storeView struct {
	t *testing.T
	h uint32
	s *sabStore
}

func newStoreView(t *testing.T, h uint32) *storeView {
	t.Helper()
	s := sabLookup(h)
	if s == nil {
		t.Fatalf("handle %d does not resolve", h)
	}
	return &storeView{t: t, h: h, s: s}
}

// store writes an Int32 element with the same seq-cst store Atomics.store uses.
func (d *storeView) store(idx uint32, v int32) {
	atomicRef{store: d.s, off: idx * 4, width: 4}.storeBits(uint64(uint32(v)))
}

// notify wakes up to count waiters on Int32 element idx, returning how many.
func (d *storeView) notify(idx uint32, count float64) int {
	return len(waiterNotify(waiterKey{handle: d.h, byteOff: idx * 4}, math.Max(count, 0)))
}

// waitForListLen blocks until the waiter list for (h, Int32 index idx) holds exactly n records. It is
// what makes the FIFO tests deterministic: without it the agents race to join the list and "expected
// order" would be a guess rather than a fact.
func waitForListLen(t *testing.T, h, idx uint32, n int) {
	t.Helper()
	key := waiterKey{handle: h, byteOff: idx * 4}
	deadline := time.Now().Add(10 * time.Second)
	for {
		waiterTab.mu.Lock()
		got := len(waiterTab.lists[key])
		waiterTab.mu.Unlock()
		if got == n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("waiter list for index %d holds %d records, want %d", idx, got, n)
		}
		time.Sleep(200 * time.Microsecond)
	}
}

// startOrderedWaiters launches n agents that each spin on their own gate cell (Int32 index 1+i) and
// then Atomics.wait on index 0, releasing them ONE AT A TIME and confirming each has reached the
// waiter list before the next is released. Arrival order is therefore 0,1,…,n-1 by construction, which
// is what makes a FIFO assertion a fact rather than a guess. The returned channel carries each agent's
// index as its wait returns "ok"; the cleanup func releases anyone still blocked (so a failed
// assertion cannot strand a goroutine), waits for them all, and closes them.
func startOrderedWaiters(t *testing.T, h uint32, n int) (<-chan int, func()) {
	t.Helper()
	woke := make(chan int, n)
	var wg sync.WaitGroup
	vms := make([]*VM, n)
	for i := 0; i < n; i++ {
		vms[i] = newAgent(t, fmt.Sprintf(
			`var a=new Int32Array(sab); while (Atomics.load(a,%d)===0) {} Atomics.wait(a,0,0)`, 1+i))
		shareInto(t, vms[i], h, "sab")
		wg.Add(1)
		go func(i int, v *VM) {
			defer wg.Done()
			if v.ToString(runAgent(t, v, "waiter")) == "ok" {
				woke <- i
			}
		}(i, vms[i])
	}
	driver := newStoreView(t, h)
	for i := 0; i < n; i++ {
		driver.store(uint32(1+i), 1)
		waitForListLen(t, h, 0, i+1)
	}
	return woke, func() {
		waiterNotify(waiterKey{handle: h, byteOff: 0}, math.Inf(1))
		wg.Wait()
		for _, v := range vms {
			v.Close()
		}
	}
}

// collectWoken reads n agent indices off the wake channel and returns them as a SET. When one notify
// wakes several agents at once their goroutines resume concurrently, so the channel order is the Go
// scheduler's, not the waiter list's — the identities are the observable fact, and the ORDER is
// asserted separately by TestAtomicsNotifyIsFIFO, which wakes one at a time.
func collectWoken(t *testing.T, woke <-chan int, n int, what string) map[int]bool {
	t.Helper()
	got := map[int]bool{}
	for i := 0; i < n; i++ {
		select {
		case a := <-woke:
			got[a] = true
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: only %d of %d agents woke (%v)", what, i, n, got)
		}
	}
	return got
}

// TestAtomicsWaitWakesOnNotify: an agent blocked in Atomics.wait with an INFINITE timeout returns "ok"
// only because another agent notified it. Nothing else can end that wait, so the assertion is exactly
// "the block and the wake both work".
//
// ABLATION: make hostAtomicsNotify return 0 and touch nothing and this hangs to the test timeout; drop the critical section around [load, waiterAdd] and it hangs whenever the notify lands inside that window.
func TestAtomicsWaitWakesOnNotify(t *testing.T) {
	h, release := newSharedStore(t, 16)
	defer release()
	waiter := newAgent(t, `var a=new Int32Array(sab); Atomics.wait(a,0,0)`)
	defer waiter.Close()
	shareInto(t, waiter, h, "sab")
	notifier := newAgent(t, `var a=new Int32Array(sab); var n=0; while (n===0) { n=Atomics.notify(a,0,1); } n`)
	defer notifier.Close()
	shareInto(t, notifier, h, "sab")

	var got string
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); got = waiter.ToString(runAgent(t, waiter, "waiter")) }()
	go func() { defer wg.Done(); runAgent(t, notifier, "notifier") }()
	wg.Wait()
	if got != "ok" {
		t.Fatalf("Atomics.wait returned %q, want \"ok\"", got)
	}
}

// TestAtomicsWaitTimesOut: a wait nobody notifies returns "timed-out", and not before its timeout.
func TestAtomicsWaitTimesOut(t *testing.T) {
	h, release := newSharedStore(t, 16)
	defer release()
	v := newAgent(t, `var a=new Int32Array(sab); Atomics.wait(a,0,0,40)`)
	defer v.Close()
	shareInto(t, v, h, "sab")
	start := time.Now()
	got := v.ToString(runAgent(t, v, "waiter"))
	if got != "timed-out" {
		t.Fatalf("Atomics.wait(…, 40) returned %q, want \"timed-out\"", got)
	}
	if elapsed := time.Since(start); elapsed < 30*time.Millisecond {
		t.Fatalf("Atomics.wait(…, 40) returned after %v — it did not actually suspend", elapsed)
	}
}

// TestAtomicsWaitPerAddress: waiters on DIFFERENT indices are on different lists, so notifying one
// address leaves the other waiting. Views of different shapes that address the same byte share a list.
func TestAtomicsWaitPerAddress(t *testing.T) {
	h, release := newSharedStore(t, 32)
	defer release()
	one := newAgent(t, `var a=new Int32Array(sab); Atomics.wait(a,1,0,3000)`)
	defer one.Close()
	shareInto(t, one, h, "sab")
	var got string
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); got = one.ToString(runAgent(t, one, "waiter@1")) }()
	waitForListLen(t, h, 1, 1)

	driver := newStoreView(t, h)
	if n := driver.notify(0, 1); n != 0 {
		t.Fatalf("notify(index 0) woke %d, want 0 — the waiter is on index 1", n)
	}
	// A BigInt64Array element 0 covers bytes 0..7, so its wait address is byte 0, not byte 4: only the
	// Int32 index 1 shares a byte offset with it, and that is the list our waiter is on.
	if n := len(waiterNotify(waiterKey{handle: h, byteOff: 4}, 1)); n != 1 {
		t.Fatalf("notify(byte offset 4) woke %d, want 1", n)
	}
	wg.Wait()
	if got != "ok" {
		t.Fatalf("waiter on index 1 returned %q, want \"ok\"", got)
	}
}

// TestAtomicsNotifyIsFIFO is the ordering contract: N agents join one waiter list in a known order,
// then a single notify(1) at a time must wake them in exactly that order.
//
// ABLATION: make waiterNotify take the LAST count records instead of the first (or sort the list, or
// range a map) and this fails; prepending in waiterAdd fails it too.
func TestAtomicsNotifyIsFIFO(t *testing.T) {
	const agents = 5
	h, release := newSharedStore(t, 4*(agents+2))
	defer release()
	woke, closeAll := startOrderedWaiters(t, h, agents)
	defer closeAll()
	driver := newStoreView(t, h)
	for i := 0; i < agents; i++ {
		if n := driver.notify(0, 1); n != 1 {
			t.Fatalf("notify #%d woke %d agents, want 1", i, n)
		}
		// One at a time, so the channel order IS the wake order.
		select {
		case got := <-woke:
			if got != i {
				t.Fatalf("notify #%d woke agent %d — the waiter list is not FIFO", i, got)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("notify #%d woke nobody", i)
		}
	}
}

// TestAtomicsNotifyCountWakesExactlyThatMany: notify(count) wakes the first `count` in arrival order
// and leaves the rest waiting; count is clamped at 0, and the default (+∞) then takes everyone left.
//
// ABLATION: ignore count in waiterNotify (wake the whole list) and the first assertion fails; drop
// the clamp and notify(-1) wakes agents.
func TestAtomicsNotifyCountWakesExactlyThatMany(t *testing.T) {
	const agents = 4
	h, release := newSharedStore(t, 4*(agents+2))
	defer release()
	woke, closeAll := startOrderedWaiters(t, h, agents)
	defer closeAll()
	driver := newStoreView(t, h)
	if n := driver.notify(0, 2); n != 2 {
		t.Fatalf("notify(count=2) woke %d, want 2", n)
	}
	if got := collectWoken(t, woke, 2, "notify(count=2)"); !got[0] || !got[1] {
		t.Fatalf("notify(count=2) woke %v, want agents {0,1} — not the FIFO prefix", got)
	}
	waitForListLen(t, h, 0, agents-2) // the rest are still waiting
	if n := driver.notify(0, -1); n != 0 {
		t.Fatalf("notify(count=-1) woke %d, want 0 (count is clamped at 0)", n)
	}
	if n := len(waiterNotify(waiterKey{handle: h, byteOff: 0}, math.Inf(1))); n != agents-2 {
		t.Fatalf("notify(default count) woke %d, want %d", n, agents-2)
	}
	if got := collectWoken(t, woke, agents-2, "notify(default count)"); !got[2] || !got[3] {
		t.Fatalf("notify(default count) woke %v, want the remaining agents {2,3}", got)
	}
}

// TestAtomicsNotifyCountFromJS drives the same clamping through the JS surface, where count goes
// through ToIntegerOrInfinity: undefined means +∞, NaN and negatives mean 0.
func TestAtomicsNotifyCountFromJS(t *testing.T) {
	for _, c := range []struct{ name, count, want string }{
		{"undefined", "", "3"},
		{"explicit undefined", ", undefined", "3"},
		{"one", ", 1", "1"},
		{"two", ", 2", "2"},
		{"zero", ", 0", "0"},
		{"negative", ", -1", "0"},
		{"nan", ", NaN", "0"},
		{"fractional truncates", ", 1.9", "1"},
		{"infinity", ", Infinity", "3"},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := fmt.Sprintf(`var a=new Int32Array(new SharedArrayBuffer(8));
				Atomics.waitAsync(a,0,0); Atomics.waitAsync(a,0,0); Atomics.waitAsync(a,0,0);
				var n = Atomics.notify(a,0%s);
				Atomics.notify(a,0);   // retire whatever is left so the agent can finish
				"" + n`, c.count)
			if got := runString(t, src); got != c.want {
				t.Fatalf("Atomics.notify(a,0%s) = %s, want %s", c.count, got, c.want)
			}
		})
	}
}

// ── waitAsync ─────────────────────────────────────────────────────────────────────

// TestAtomicsWaitAsyncSameAgentResolvesOK is the shape the four corpus files use: waitAsync then, in
// the SAME agent and the same turn, notify. NotifyWaiter resolves such a waiter synchronously, and the
// reactions run in the drain after the main frame.
//
// ABLATION: drop the `w.owner == vm` arm in hostAtomicsNotify and the promises settle one drain pass later through the polling path; drop the drain-loop change too and they never settle.
func TestAtomicsWaitAsyncSameAgentResolvesOK(t *testing.T) {
	v := newAgent(t, `
		var a = new Int32Array(new SharedArrayBuffer(8));
		var log = "";
		Atomics.waitAsync(a, 0, 0).value.then(function(v) { log += "A:" + v + ";"; });
		Atomics.waitAsync(a, 0, 0).value.then(function(v) { log += "B:" + v + ";"; });
		woken = Atomics.notify(a, 0);
		0`)
	defer v.Close()
	runAgent(t, v, "same-agent waitAsync")
	if got := globalString(t, v, "log"); got != "A:ok;B:ok;" {
		t.Fatalf("log = %q, want \"A:ok;B:ok;\" (both waits resolve to ok, reactions in FIFO order)", got)
	}
	if got := globalString(t, v, "woken"); got != "2" {
		t.Fatalf("notify woke %s agents, want 2", got)
	}
}

// TestAtomicsWaitAsyncTimesOut: with nobody to notify, the promise resolves to "timed-out" from the event loop after the main frame returned, so Run must not stop at an empty job queue.
//
// ABLATION: revert drainAfterMain to a single drainMicrotasks and this fails with an empty log — the
// promise is still pending when Run returns.
func TestAtomicsWaitAsyncTimesOut(t *testing.T) {
	v := newAgent(t, `
		var a = new Int32Array(new SharedArrayBuffer(8));
		var log = "";
		Atomics.waitAsync(a, 0, 0, 30).value.then(function(v) { log += v; });
		0`)
	defer v.Close()
	start := time.Now()
	runAgent(t, v, "waitAsync timeout")
	if got := globalString(t, v, "log"); got != "timed-out" {
		t.Fatalf("log = %q, want \"timed-out\"", got)
	}
	if elapsed := time.Since(start); elapsed < 20*time.Millisecond {
		t.Fatalf("resolved after %v — the timeout was not honoured", elapsed)
	}
}

// TestAtomicsWaitAsyncCrossAgentNotify: agent A registers a waitAsync with an INFINITE timeout and its
// main frame returns; agent B, on another goroutine, notifies. Only A's event loop may touch A's
// arena, so the resolution has to travel through the waiter table and be picked up by A's drain.
//
// ABLATION: revert drainAfterMain and A's Run returns immediately with an unsettled promise (the log
// stays empty); resolve the promise from inside waiterNotify instead and -race reports A's arena being
// written from B's goroutine.
func TestAtomicsWaitAsyncCrossAgentNotify(t *testing.T) {
	h, release := newSharedStore(t, 16)
	defer release()
	a := newAgent(t, `
		var t = new Int32Array(sab);
		var log = "";
		Atomics.waitAsync(t, 0, 0).value.then(function(v) { log += v; });
		Atomics.store(t, 1, 1);   // tell B the wait is registered
		0`)
	defer a.Close()
	shareInto(t, a, h, "sab")
	b := newAgent(t, `var t=new Int32Array(sab); while (Atomics.load(t,1)===0) {} Atomics.notify(t,0)`)
	defer b.Close()
	shareInto(t, b, h, "sab")

	var wg sync.WaitGroup
	var woken string
	wg.Add(2)
	go func() { defer wg.Done(); runAgent(t, a, "A") }()
	go func() { defer wg.Done(); woken = b.ToString(runAgent(t, b, "B")) }()
	wg.Wait()
	if got := globalString(t, a, "log"); got != "ok" {
		t.Fatalf("A's log = %q, want \"ok\" — the cross-agent notify did not reach A's event loop", got)
	}
	if woken != "1" {
		t.Fatalf("B's notify woke %s, want 1", woken)
	}
}

// TestAtomicsWaitAsyncNotEqualAndImmediateTimeout: the two outcomes that never join a waiter list.
func TestAtomicsWaitAsyncNotEqualAndImmediateTimeout(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"not-equal", `Atomics.waitAsync(a,0,9)`, "false/not-equal"},
		{"zero timeout", `Atomics.waitAsync(a,0,0,0)`, "false/timed-out"},
		{"negative timeout", `Atomics.waitAsync(a,0,0,-1)`, "false/timed-out"},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := `var a=new Int32Array(new SharedArrayBuffer(8)); var r=` + c.src + `; "" + r.async + "/" + r.value`
			if got := runString(t, src); got != c.want {
				t.Fatalf("%s = %s, want %s", c.src, got, c.want)
			}
		})
	}
}

// ── the deadline ──────────────────────────────────────────────────────────────────

// TestAtomicsWaitHonoursDeadline: a blocking wait never reaches the dispatch loop's safe point, so the cooperative deadline needs an explicit arm to bound it; otherwise a corpus sweep hangs on an infinite wait.
func TestAtomicsWaitHonoursDeadline(t *testing.T) {
	for _, c := range []struct{ name, src string }{
		{"sync wait", `var a=new Int32Array(new SharedArrayBuffer(8)); Atomics.wait(a,0,0)`},
		{"waitAsync", `var a=new Int32Array(new SharedArrayBuffer(8)); Atomics.waitAsync(a,0,0); 0`},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := newAgent(t, c.src)
			defer v.Close()
			v.SetDeadline(time.Now().Add(40 * time.Millisecond))
			start := time.Now()
			if _, err := v.Run(); err != ErrDeadlineExceeded {
				t.Fatalf("run = %v, want ErrDeadlineExceeded", err)
			}
			if elapsed := time.Since(start); elapsed > 5*time.Second {
				t.Fatalf("the deadline fired after %v", elapsed)
			}
		})
	}
}

// ── GC ────────────────────────────────────────────────────────────────────────────

// TestWaitAsyncPromiseSurvivesCollect: the promise of an outstanding waitAsync is reachable from
// NOTHING in the arena — userland dropped the result object, and the record that will settle it lives
// in process-global Go state — so markRoots has to root it explicitly. Run under gcStress, which
// collects at every safe point.
//
// ABLATION: remove the vm.asyncWaits loop from markRoots and this fails under gcStress: the promise
// cell is swept and the later fulfill writes into a reclaimed cell.
func TestWaitAsyncPromiseSurvivesCollect(t *testing.T) {
	m := mem.New(1<<21, 1<<16)
	v := loadVM(t, m, `
		var a = new Int32Array(new SharedArrayBuffer(8));
		var log = "";
		Atomics.waitAsync(a, 0, 0, 20).value.then(function(x) { log += x; });
		for (var i = 0; i < 400; i++) { var junk = {n: i, s: "x" + i}; }
		0`)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	defer v.Close()
	m.SetGCStress(true)
	runAgent(t, v, "gcStress waitAsync")
	m.SetGCStress(false)
	if got := globalString(t, v, "log"); got != "timed-out" {
		t.Fatalf("log = %q, want \"timed-out\" — the pending promise did not survive collection", got)
	}
	checkSABInvariant(t, v, "after a waitAsync under gcStress")
}

// TestWaitAsyncCloseRetiresWaiters: tearing a VM down must take its outstanding records off the table,
// or a later notify from another agent would try to settle a promise in a freed arena.
func TestWaitAsyncCloseRetiresWaiters(t *testing.T) {
	h, release := newSharedStore(t, 16)
	defer release()
	v := newAgent(t, `var a=new Int32Array(sab); Atomics.waitAsync(a,0,0); 0`)
	shareInto(t, v, h, "sab")
	// An infinite waitAsync is outstanding work, so Run would block; the deadline is how a host takes
	// its agent back.
	v.SetDeadline(time.Now().Add(30 * time.Millisecond))
	if _, err := v.Run(); err != ErrDeadlineExceeded {
		t.Fatalf("run = %v, want ErrDeadlineExceeded", err)
	}
	if len(v.asyncWaits) != 1 {
		t.Fatalf("outstanding waits = %d, want 1", len(v.asyncWaits))
	}
	waitForListLen(t, h, 0, 1)
	v.Close()
	waitForListLen(t, h, 0, 0)
	if len(v.asyncWaits) != 0 {
		t.Fatalf("outstanding waits = %d after Close, want 0", len(v.asyncWaits))
	}
}
