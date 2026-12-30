package mem

import (
	"math"
	"testing"
	"time"
)

// The heap controller's factor is V8's F = R(1-MU)/(R(1-MU)-MU) for R = collector over mutator speed,
// the maximum with no speeds measured and wherever the formula exceeds it, and at least the
// minimum; the trigger is at least youngBudget past the live bytes and at most halfway to the cap.
func TestHeapControllerFactor(t *testing.T) {
	m := New(64<<20, 1<<16)
	if f := m.growingFactor(); f != gcMaxGrowingFactor {
		t.Fatalf("no speeds: factor %v, want the maximum %v", f, gcMaxGrowingFactor)
	}
	for _, c := range []struct {
		r, want float64
	}{
		{100, 100 * 0.03 / (100*0.03 - 0.97)}, // 1.48
		{50, 50 * 0.03 / (50*0.03 - 0.97)},    // 2.83
		{40, gcMaxGrowingFactor},              // 5.2 by the formula
		{30, gcMaxGrowingFactor},              // R(1-MU) < MU: no factor reaches the target
		{1000, gcMinGrowingFactor},            // 1.03 by the formula
	} {
		m.gcSpeed, m.mutSpeed = speedRing{}, speedRing{}
		m.gcSpeed.add(c.r, 1)
		m.mutSpeed.add(1, 1)
		if f := m.growingFactor(); math.Abs(f-c.want) > 1e-9 {
			t.Fatalf("R=%v: factor %v, want %v", c.r, f, c.want)
		}
	}

	defer SetGrowingFactorForTest(2)()
	if got, want := m.nextLimit(10<<20), uintptr(20<<20); got != want {
		t.Fatalf("10 MB live at factor 2: limit %d, want %d", got, want)
	}
	if got, want := m.nextLimit(1<<20), uintptr(1<<20)+youngBudget; got != want {
		t.Fatalf("1 MB live: limit %d, want youngBudget past it, %d", got, want)
	}
	if got, want := m.nextLimit(50<<20), uintptr(50<<20)+(m.cap-50<<20)/2; got != want {
		t.Fatalf("50 MB live of a 64 MB cap: limit %d, want halfway to the cap, %d", got, want)
	}
}

// A full collection leaves room for the young budget minor collections grew (adaptYoung) and for the
// old cells' allowance past it, so minor collections follow it, whose survivors use the allowance.
//
// Ablate: have nextLimit add youngBudget alone, and the next collection is full again; leave out
// oldAllowance, and the one after the first minor collection is.
func TestFullTriggerHoldsGrownYoungBudget(t *testing.T) {
	defer SetGrowingFactorForTest(2)()
	m := New(256<<20, 1<<16)
	m.SetGenerational(true)
	m.youngGrown = 4 * youngBudget
	m.BeginCollection()
	m.Sweep()
	live := m.liveHeap()
	if want := live + m.oldAllowance(live) + m.youngGrown; m.FullDue() || m.gcNextAt != live+m.youngGrown || m.fullAt != want {
		t.Fatalf("after a full collection: full due %v, trigger %d, full at %d; live %d, young budget %d", m.FullDue(), m.gcNextAt, m.fullAt, live, m.youngGrown)
	}
}

// A collection's speeds come from its own timing: the mutator's from the bytes allocated since the
// last one ended, the collector's from the heap it started with.
func TestHeapControllerMeasures(t *testing.T) {
	m := New(64<<20, 1<<16)
	m.BeginCollection()
	time.Sleep(time.Millisecond)
	m.endCollection(4<<20, 1<<20, false)
	if m.gcSpeed.n != 1 || m.mutSpeed.n != 0 {
		t.Fatalf("first collection: %d collector and %d mutator samples, want 1 and 0", m.gcSpeed.n, m.mutSpeed.n)
	}
	m.gcLiveLast = 0 // what the next collection finds in use was all allocated since
	if _, err := m.Alloc(2, 4096); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
	m.BeginCollection()
	if m.mutSpeed.n != 1 || m.mutSpeed.speed() <= 0 {
		t.Fatalf("second collection: mutator samples %d, speed %v", m.mutSpeed.n, m.mutSpeed.speed())
	}
}

// The marking speed is a full collection's live bytes over its time to the sweep: the sweep's time,
// which the collector's speed counts, is not marking (docs/83 §6).
func TestMarkSpeedLeavesOutTheSweep(t *testing.T) {
	m := New(64<<20, 1<<16)
	m.BeginCollection()
	time.Sleep(time.Millisecond)
	m.sweepBegan = gcClock()
	// Waited out on gcClock: on Windows it is the performance counter, which a sleep timed by Go's
	// coarser clock can end short of.
	for gcClock()-m.sweepBegan < int64(6*time.Millisecond) {
		time.Sleep(time.Millisecond)
	}
	m.endCollection(8<<20, 2<<20, false)
	if m.markSpeed.n != 1 || m.markSpeed.bytes[0] != 2<<20 {
		t.Fatalf("marking samples %d, bytes %v: want one of what the collection left live", m.markSpeed.n, m.markSpeed.bytes[0])
	}
	if sweep := m.gcSpeed.ns[0] - m.markSpeed.ns[0]; sweep < float64(6*time.Millisecond) {
		t.Fatalf("the marking time leaves out %v of the collection, want the sweep's 6 ms", time.Duration(sweep))
	}
}
