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
// what it gave back with Free meanwhile. A lazy sweep under way ends first.
func (m *Memory) BeginCollection() {
	m.FinishSweep()
	m.collectRequested = false
	switch {
	case !m.generational || m.minor:
	case m.marking:
		// The final pause of a mark: its marks are the collection's.
		m.swapBitmaps()
		m.markIn = true
	default:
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
// its time against the mutator's sizes the young budget (adaptYoung). A lazy sweep's collection took
// its pause and its chunks, not the program's time between them.
func (m *Memory) endCollection(liveBefore, liveAfter uintptr, minor bool) {
	now := gcClock()
	took := now - m.gcBegan
	if m.sw.pauseNs != 0 {
		took, m.sw.pauseNs = m.sw.pauseNs+m.sw.ns, 0
	}
	switch {
	case m.gcBegan == 0:
	case !minor:
		m.gcSpeed.add(float64(liveBefore), float64(took+m.markNs))
		if m.sweepBegan > m.gcBegan {
			m.markSpeed.add(float64(liveAfter), float64(m.sweepBegan-m.gcBegan+m.markNs))
		}
	case m.gcEnded != 0:
		m.adaptYoung(float64(now-m.gcBegan), float64(now-m.gcEnded))
	}
	m.gcBegan, m.gcEnded, m.gcLiveLast, m.markNs = 0, now, m.liveHeap(), 0
}

// BeginMarking starts an incremental mark (docs/83): the runtime marks the roots and then traces in
// steps between which the program runs, and a collection (BeginCollection, marking, Sweep) ends it.
// A cell marked meanwhile is old to the barrier, and one freed loses its mark. In generational mode
// the mark's marks start empty in the spare bitmap, which MarkDue readied, and the old generation's
// and the remembered set stay as they are for the program.
func (m *Memory) BeginMarking() {
	m.FinishSweep()
	if m.generational {
		if !m.readySpare() {
			panic("mem: no memory for the mark bitmap of an incremental mark")
		}
		clearBitmap(m.spareBits, m.spareSum)
	}
	m.marking, m.markNs, m.markScanned, m.markBegan = true, 0, 0, m.liveHeap()
	if m.markEndAt == 0 {
		m.markEndAt, m.markWork = m.gcNextAt, m.liveHeap()
	}
	m.nextStep()
}

// Marking reports whether an incremental mark is in progress.
func (m *Memory) Marking() bool { return m.marking }

// DropMarking discards the marks of the mark in progress and what the barrier remembered for it, for
// a collection that marks afresh in one pause: one asked for in full frees what died since the mark
// began. In the default mode the mark stays in progress for the sweep, which ends it as it ends any;
// in generational mode the collection is a full one as any, which clears the marks and the set.
func (m *Memory) DropMarking() {
	if m.generational {
		m.marking = false
		return
	}
	m.ClearMarks()
	m.clearRemembered()
}

// BeginStep and EndStep time a marking step: the collector's speed counts the steps' time, not the
// program's between them. The next step is due once the program has allocated markStepAlloc more.
// In generational mode the mark's bitmap is the mark bitmap from one to the other.
func (m *Memory) BeginStep() {
	m.stepBegan = gcClock()
	if m.generational {
		m.swapBitmaps()
		m.markIn = true
	}
}

func (m *Memory) EndStep() {
	if m.generational {
		m.swapBitmaps()
		m.markIn = false
	}
	m.markNs += gcClock() - m.stepBegan
	m.markScanned += m.stepBudget
	m.stepBudget = 0
	m.nextStep()
}

// Incremental marking's pacing (docs/83 §6).
const markStepNs = 500_000 // a step's scanning time at the measured marking speed

var (
	markStepAlloc         uintptr = 256 << 10 // what the program allocates between two steps
	markStepBudgetForTest uintptr             // when not 0, every step's budget
)

// SetMarkPacingForTest sets markStepAlloc and every step's budget in cell bytes, which also marks
// in steps a heap smaller than one, and returns the restore func.
func SetMarkPacingForTest(stepAlloc, stepBudget uintptr) (restore func()) {
	oldAlloc, oldBudget := markStepAlloc, markStepBudgetForTest
	markStepAlloc, markStepBudgetForTest = stepAlloc, stepBudget
	return func() { markStepAlloc, markStepBudgetForTest = oldAlloc, oldBudget }
}

// SetIncremental makes full collections mark in steps (docs/83): the sweep before one sets an
// earlier trigger, at which the runtime begins marking (MarkDue), and the collection's own becomes
// the point by which the mark ends (MarkEndDue). Their sweeps are lazy (lazysweep.go).
func (m *Memory) SetIncremental(on bool) { m.incremental, m.lazySweep = on, on }

// MarkDue reports whether the pressure the runtime sees asks to begin an incremental mark rather
// than to collect in full. In generational mode it readies the spare bitmap the mark needs, and is
// false when the system has no memory to commit for it.
func (m *Memory) MarkDue() bool {
	return m.markEndAt != 0 && !m.marking && m.liveHeap() < m.markEndAt && (!m.generational || m.readySpare())
}

// readySpare readies the spare bitmap a mark of generational mode keeps its marks in, false when the
// system has no memory to commit for it.
func (m *Memory) readySpare() bool {
	if m.spareOn {
		return true
	}
	m.spareOn = true
	if !m.fitBitmaps(len(m.markBits)) {
		m.spareOn = false
		return false
	}
	return true
}

// MarkEndDue reports whether an incremental mark must end now, the heap at its collection's trigger.
func (m *Memory) MarkEndDue() bool { return m.liveHeap() >= m.markEndAt }

// StepBudget is how many cell bytes the step about to run scans: markStepNs at the marking speed
// measured so far (baseStepBudget), or more when what is left of the mark's work, spread over the
// steps left before its end, is more, so the final pause has little left to scan, as V8 keeps its
// marking up with the allocation. The step is taken to scan its whole budget (EndStep).
func (m *Memory) StepBudget() uintptr {
	b := m.baseStepBudget()
	if markStepBudgetForTest == 0 {
		if left := m.markWork - min(m.markWork, m.markScanned); left > b {
			steps := (m.markEndAt - min(m.markEndAt, m.liveHeap())) / markStepAlloc
			b = max(b, left/max(steps, 1))
		}
	}
	m.stepBudget = b
	return b
}

func (m *Memory) baseStepBudget() uintptr {
	if markStepBudgetForTest != 0 {
		return markStepBudgetForTest
	}
	if s := m.markSpeed.speed(); s > 0 {
		return max(uintptr(s*markStepNs), 64<<10)
	}
	return 1 << 20
}

// nextStep sets the trigger to the next step's allocation point, at most the mark's end.
func (m *Memory) nextStep() {
	m.gcNextAt, m.unpaced = min(m.markEndAt, m.liveHeap()+markStepAlloc), false
	m.publishLimit(m.bufferEnd())
	m.syncGCAttention()
}

// paceMarking moves the trigger of a full collection a sweep just set (finishSweep) to where an
// incremental mark begins, and keeps it as the point the mark must end by (markEndAt): early enough
// that its steps, a baseStepBudget each markStepAlloc allocated, scan what the sweep left live in
// half the room, and at least a quarter of the way from it. A heap one step scans is marked in one
// pause. In generational mode that is when the next collection is a full one (pace), or any under
// the stress option, whose runtime picks it.
func (m *Memory) paceMarking(liveAfter uintptr) {
	m.markEndAt = 0
	if !m.incremental || m.gcNextAt <= liveAfter || m.generational && !m.fullDue && !m.gcStress {
		return
	}
	step := m.baseStepBudget()
	if liveAfter <= step && !m.gcStress && markStepBudgetForTest == 0 {
		return
	}
	room := m.gcNextAt - liveAfter
	alloc := 2 * (liveAfter/step + 1) * markStepAlloc
	m.markEndAt, m.markWork = m.gcNextAt, liveAfter
	m.gcNextAt = max(m.gcNextAt-min(alloc, room), liveAfter+room/4)
}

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
// controller's factor, at least youngBudget past it and at most halfway from it to the cap. A young
// budget grown past youngBudget (adaptYoung) needs itself and the old cells' allowance past
// liveAfter: with less, pace finds no room for a minor collection and makes the next one full.
func (m *Memory) nextLimit(liveAfter uintptr) uintptr {
	next := uintptr(float64(liveAfter) * m.growingFactor())
	room := m.youngRoom()
	if room > youngBudget {
		room += m.oldAllowance(liveAfter)
	}
	next = max(next, liveAfter+room)
	return min(next, liveAfter+(m.cap-min(liveAfter, m.cap))/2)
}
