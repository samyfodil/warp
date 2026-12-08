package mem

import "github.com/samyfodil/warp/hostos"

// The heap controller sets how far the heap grows past what a collection left live before the next
// one starts, as V8's MemoryController does (src/heap/heap-controller.cc). With R the collector's
// speed over the mutator's allocation speed and MU the target mutator utilization, the growing factor
//
//	F = R(1-MU) / (R(1-MU) - MU)
//
// spends 1-MU of the time collecting if both speeds hold until the next collection. It is clamped to
// [gcMinGrowingFactor, gcMaxGrowingFactor]; with no speeds measured yet it is the maximum. The
// collector's speed is the heap a collection started with over its duration (its time grows with the
// limit), the mutator's the bytes allocated between collections over the time between them, each
// averaged over the last gcSpeedSamples collections as total bytes over total time.
const (
	gcTargetMutatorUtilization = 0.97
	gcMinGrowingFactor         = 1.1
	gcMaxGrowingFactor         = 4.0
	gcSpeedSamples             = 8
)

// speedRing is the last gcSpeedSamples (bytes, nanoseconds) of one speed.
type speedRing struct {
	bytes, ns [gcSpeedSamples]float64
	n, next   int
}

func (r *speedRing) add(bytes, ns float64) {
	if ns <= 0 {
		return
	}
	r.bytes[r.next], r.ns[r.next] = bytes, ns
	r.next = (r.next + 1) % gcSpeedSamples
	r.n = min(r.n+1, gcSpeedSamples)
}

// speed is the average in bytes per nanosecond, 0 with no samples.
func (r *speedRing) speed() float64 {
	var b, ns float64
	for i := range r.n {
		b, ns = b+r.bytes[i], ns+r.ns[i]
	}
	if ns == 0 {
		return 0
	}
	return b / ns
}

// gcClock is a monotonic nanosecond clock fine enough to time a collection.
func gcClock() int64 { return hostos.Monotonic() }

// growingFactorForTest, when nonzero, replaces the controller's factor.
var growingFactorForTest float64

// SetGrowingFactorForTest pins the heap controller's growing factor (0: the controller's own), for a
// test that counts collections; it returns the restore func.
func SetGrowingFactorForTest(f float64) (restore func()) {
	old := growingFactorForTest
	growingFactorForTest = f
	return func() { growingFactorForTest = old }
}

// BeginCollection marks the start of a collection: the mutator ran from the end of the last one to
// here. A collection that does not call it (a sweep alone) still paces from the speeds measured so far.
// The mutator's speed is what it allocated, as V8's allocation throughput: the heap's growth plus
// what it gave back with Free meanwhile.
func (m *Memory) BeginCollection() {
	if m.generational && !m.minor && !m.marking {
		m.ClearMarks()
		m.clearRemembered()
	}
	now := gcClock()
	if m.gcEnded != 0 {
		if used := m.liveHeap() + m.freedSince; used > m.gcLiveLast {
			m.mutSpeed.add(float64(used-m.gcLiveLast), float64(now-m.gcEnded))
		}
	}
	m.gcBegan = now
	m.freedSince = 0
}

// endCollection records the collection that started with liveBefore and left liveAfter. The
// collector's speed is a full collection's: a minor one marks and sweeps only part of liveBefore, and
// its time against the mutator's sizes the young budget (adaptYoung).
func (m *Memory) endCollection(liveBefore, liveAfter uintptr, minor bool) {
	now := gcClock()
	switch {
	case m.gcBegan == 0:
	case !minor:
		m.gcSpeed.add(float64(liveBefore), float64(now-m.gcBegan+m.markNs))
	case m.gcEnded != 0:
		m.adaptYoung(float64(now-m.gcBegan), float64(now-m.gcEnded))
	}
	m.gcBegan, m.gcEnded, m.gcLiveLast, m.markNs = 0, now, liveAfter, 0
}

// BeginMarking starts an incremental mark (docs/83): the runtime marks the roots and then traces in
// steps between which the program runs, and a collection (BeginCollection, marking, Sweep) ends it.
// A cell marked meanwhile is old to the barrier, and one freed loses its mark.
func (m *Memory) BeginMarking() {
	if m.generational {
		m.ClearMarks()
		m.clearRemembered()
	}
	m.marking, m.markNs = true, 0
}

// Marking reports whether an incremental mark is in progress.
func (m *Memory) Marking() bool { return m.marking }

// BeginStep and EndStep time a marking step: the collector's speed counts the steps' time, not the
// program's between them.
func (m *Memory) BeginStep() { m.stepBegan = gcClock() }

func (m *Memory) EndStep() { m.markNs += gcClock() - m.stepBegan }

// growingFactor is the controller's factor for the next limit.
func (m *Memory) growingFactor() float64 {
	if growingFactorForTest != 0 {
		return growingFactorForTest
	}
	gc, mut := m.gcSpeed.speed(), m.mutSpeed.speed()
	if gc == 0 || mut == 0 {
		return gcMaxGrowingFactor
	}
	a := gc / mut * (1 - gcTargetMutatorUtilization)
	b := a - gcTargetMutatorUtilization
	if a >= b*gcMaxGrowingFactor {
		return gcMaxGrowingFactor
	}
	return max(a/b, gcMinGrowingFactor)
}

// nextLimit is the heap use at which the next collection starts: liveAfter grown by the
// controller's factor, at least youngBudget past it and at most halfway from it to the cap.
func (m *Memory) nextLimit(liveAfter uintptr) uintptr {
	next := uintptr(float64(liveAfter) * m.growingFactor())
	next = max(next, liveAfter+youngBudget)
	return min(next, liveAfter+(m.cap-min(liveAfter, m.cap))/2)
}
