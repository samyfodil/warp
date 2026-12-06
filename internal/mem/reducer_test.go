package mem

import (
	"testing"
	"time"
)

// The memory reducer steps as V8's: a collection that grew the heap starts a wait, at whose end it
// collects twice if the mutator allocates slowly, the second reducerShortDelay after the first, and
// waits again if not; done, it waits for the heap to grow past what its last run left.
func TestMemoryReducerSteps(t *testing.T) {
	m := New(64<<20, 1<<16)
	r := &m.reducer
	due := func() { r.next = gcClock() - 1 }
	m.gcSpeed.add(1<<30, 1)
	m.gcEnded, m.gcLiveLast = gcClock()-int64(time.Second), m.liveHeap()

	m.reducerCollected(gcClock(), 5<<20)
	if r.state != reducerDone {
		t.Fatalf("a heap under reducerGrowthMin started a wait")
	}
	m.reducerCollected(gcClock(), 20<<20)
	if d, ok := m.ReducerNext(); !ok || d < reducerDelay-time.Second || d > reducerDelay {
		t.Fatalf("after a heap of 20 MB: next %v %v, want about %v", d, ok, reducerDelay)
	}
	if m.ReducerTimer(true) {
		t.Fatalf("collected before the wait ended")
	}
	due()
	if m.ReducerTimer(false) {
		t.Fatalf("collected when the caller cannot")
	}
	if r.state != reducerWait || r.next < gcClock()+int64(reducerDelay-time.Second) {
		t.Fatalf("a timer that could not collect did not wait again: %+v", *r)
	}
	for i := 1; i <= reducerGCs; i++ {
		due()
		if !m.ReducerTimer(true) || r.state != reducerRun || r.started != i {
			t.Fatalf("collection %d not started: %+v", i, *r)
		}
		m.reducerCollected(gcClock(), 20<<20)
		if i < reducerGCs {
			if d, ok := m.ReducerNext(); !ok || d > reducerShortDelay {
				t.Fatalf("after collection %d: next %v %v, want within %v", i, d, ok, reducerShortDelay)
			}
		}
	}
	if r.state != reducerDone || r.sizeRun != 20<<20 {
		t.Fatalf("not done after %d collections: %+v", reducerGCs, *r)
	}
	if _, ok := m.ReducerNext(); ok {
		t.Fatalf("done, yet a timer is due")
	}
	m.reducerCollected(gcClock(), 25<<20)
	if r.state != reducerDone {
		t.Fatalf("a heap 5 MB past the last run started a wait")
	}
	m.reducerCollected(gcClock(), 31<<20)
	if r.state != reducerWait {
		t.Fatalf("a heap 11 MB past the last run did not start a wait")
	}
	m.gcSpeed = speedRing{}
	m.gcSpeed.add(1, 1)
	if _, err := m.Alloc(2, 1<<20); err != nil {
		t.Fatal(err)
	}
	m.gcLiveLast, m.gcEnded = 0, gcClock()-int64(time.Millisecond)
	due()
	if m.ReducerTimer(true) {
		t.Fatalf("collected while the mutator allocates fast")
	}
}
