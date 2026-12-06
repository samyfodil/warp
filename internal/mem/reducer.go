package mem

import "time"

// The memory reducer is V8's MemoryReducer (src/heap/memory-reducer.cc): a collection that leaves the
// heap reducerGrowth times, and reducerGrowthMin, larger than the reducer's last run left it starts a
// wait of reducerDelay, at whose end the reducer collects, reducing memory (SetReduceMemory), if the
// mutator now allocates slowly or nothing has collected for reducerWatchdog, and otherwise waits
// again. A second collection follows the first by reducerShortDelay; then it is done until the heap
// grows again. So a heap the program grew while busy gives back what it no longer holds once the
// program idles, which the heap controller alone would not collect until it allocates again.
const (
	reducerDelay      = 8 * time.Second
	reducerShortDelay = 500 * time.Millisecond
	reducerWatchdog   = 100 * time.Second
	reducerGCs        = 2
	reducerGrowth     = 1.1
	reducerGrowthMin  = 10 << 20
	// highMutatorUtilization is V8's bar for a low allocation rate: collecting what the mutator
	// allocates would take under 0.7% of its time.
	highMutatorUtilization = 0.993
)

type reducerState uint8

const (
	reducerDone reducerState = iota
	reducerWait
	reducerRun
)

type reducer struct {
	state   reducerState
	started int   // the collections it started since it was last done
	next    int64 // when a wait ends (gcClock)
	lastGC  int64 // when a collection last ended while it waited or ran
	sizeRun uintptr
}

// reducerCollected is V8's kMarkCompact event: a full collection ended at now, leaving the heap size
// big. A minor one is not.
func (m *Memory) reducerCollected(now int64, size uintptr) {
	r := &m.reducer
	switch r.state {
	case reducerDone:
		if float64(size) >= max(float64(r.sizeRun)*reducerGrowth, float64(r.sizeRun+reducerGrowthMin)) {
			*r = reducer{state: reducerWait, next: now + int64(reducerDelay), lastGC: now, sizeRun: r.sizeRun}
		}
	case reducerWait:
		r.next, r.lastGC = now+int64(reducerDelay), now
	case reducerRun:
		if r.started < reducerGCs {
			r.state, r.next, r.lastGC = reducerWait, now+int64(reducerShortDelay), now
		} else {
			*r = reducer{lastGC: now, sizeRun: size}
		}
	}
}

// ReducerTimer is the reducer's timer at the time it reads: it reports whether the caller is to
// collect now, reducing memory, and must do so if it is. canCollect is whether it can.
func (m *Memory) ReducerTimer(canCollect bool) bool {
	now := gcClock()
	r := &m.reducer
	if r.state != reducerWait || now < r.next {
		return false
	}
	if r.started >= reducerGCs {
		*r = reducer{lastGC: r.lastGC, sizeRun: m.HeapSize()}
		return false
	}
	watchdog := r.lastGC != 0 && now > r.lastGC+int64(reducerWatchdog)
	if canCollect && (m.lowAllocationRate(now) || watchdog) {
		r.state = reducerRun
		r.started++
		return true
	}
	r.next = now + int64(reducerDelay)
	return false
}

// ReducerNext is how long until the reducer's timer is due, false while it waits for a collection.
func (m *Memory) ReducerNext() (time.Duration, bool) {
	if m.reducer.state != reducerWait {
		return 0, false
	}
	return max(time.Duration(m.reducer.next-gcClock()), 0), true
}

// ReducingMemory reports whether sweeps reduce memory now (SetReduceMemory).
func (m *Memory) ReducingMemory() bool { return m.reduceMemory }

// lowAllocationRate is V8's Heap::HasLowAllocationRate: what the mutator allocated since the last
// collection ended, at the collector's measured speed, would take it under 1-highMutatorUtilization
// of the time.
func (m *Memory) lowAllocationRate(now int64) bool {
	gc := m.gcSpeed.speed()
	if gc == 0 || m.gcEnded == 0 || now <= m.gcEnded {
		return false
	}
	allocated := 0.0
	if used := m.liveHeap() + m.freedSince; used > m.gcLiveLast {
		allocated = float64(used - m.gcLiveLast)
	}
	rate := allocated / float64(now-m.gcEnded)
	return gc/(gc+rate) > highMutatorUtilization
}
