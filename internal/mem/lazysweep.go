package mem

import "math/bits"

// A lazy sweep (docs/83 §8) frees a full collection's dead cells after its pause, as V8's sweeper
// does: the pause rebuilds no free list but takes the cells the collection found live, a copy of the
// mark and pin bitmaps in the spare bitmap, and the sweep walks it from the sealed prefix on, behind
// a cursor, a chunk at a time, from the allocator's slow path (alloc) and in steps the runtime takes
// at its safe points (SweepStep) as the program allocates. A cell the cursor has not reached keeps
// its block until the sweep frees it with the dead cells around it: Free leaves it to the sweep, and
// the inline frees stop below the sweep's end (SetInlineFree). What the program does to the bitmaps
// meanwhile (Unmark, Unpin, MakeOld) does not change what the sweep frees: a cell a runtime keeps
// although it died, or one only a pin kept, survives this sweep as it would an eager one. A
// collection, a mark, a minor collection and a walk of the heap finish the sweep first
// (FinishSweep). The heap controller's pacing waits for the sweep's end.
type sweepState struct {
	on bool
	// The sweep frees the dead cells of [at, hi); run is where the run of dead cells before at began.
	at, run, hi uintptr
	// young: the survivors lose FlagOld (youngAgain).
	young bool
	// liveBefore is the heap the collection began with; pauseNs the time from its start to the end
	// of its pause, ns the time its chunks took after; span the heap the sweep covers.
	liveBefore uintptr
	pauseNs    int64
	ns         int64
	span       uintptr
	// live is the heap the pause left the sweep and freed what the sweep has freed of it: what the
	// collection left live is their difference, not counting what the program allocated meanwhile.
	live, freed uintptr
	// budget is what the program may allocate before the sweep ends (sweepBudget).
	budget uintptr
}

// sweepChunk is how much heap a chunk of a lazy sweep covers in the allocator's slow path and in the
// pause (a variable for tests), and allocSweepChunks how many it sweeps for one allocation before the
// frontier serves it.
var sweepChunk uintptr = 64 << 10

const allocSweepChunks = 8

// Sweeping reports whether a lazy sweep is under way.
func (m *Memory) Sweeping() bool { return m.sw.on }

// lazyDue reports whether the full sweep beginning now is lazy: with incremental collection on, and
// not while reducing memory, whose sweep gives pages back at once, or checked against the header-walk
// oracle. The spare bitmap must be there to hold the live cells.
func (m *Memory) lazyDue() bool {
	return m.lazySweep && !m.reduceMemory && !sweepOracle && m.readySpare()
}

// beginLazySweep is the pause of a lazy sweep: what an eager one does before it frees anything,
// the copy of the live cells, the run past the last live cell, which shrinks the frontier at once,
// and a first chunk, whose free blocks the allocation buffer takes. The pacing waits for the sweep's
// end; until then the program's allocation asks for its steps.
func (m *Memory) beginLazySweep(liveBefore uintptr) {
	if m.generational {
		m.markPinned()
		m.promoteYoung()
	}
	m.resetFreeList()
	young := m.youngAgain()
	m.minor = false
	m.marking, m.markIn = false, false
	m.markEndAt = 0
	hi := m.heapNext()
	m.copyLive(m.tenureBase, hi)
	if !m.generational {
		m.clearMarkWords()
	}
	end := m.lastLiveEnd(hi)
	m.freeRun(end, hi)
	m.sw = sweepState{on: true, at: m.tenureBase, run: m.tenureBase, hi: end, young: young,
		liveBefore: liveBefore, span: end - m.tenureBase, live: m.liveHeap()}
	m.endCycle(nil)
	done := m.sweepLazy(m.tenureBase + sweepChunk)
	if sz, ref, ok := m.takeLABBlock(0); ok {
		m.installLAB(ref, sz)
	}
	m.heapNextAtSweep = m.heapNext()
	m.closeReserve()
	m.trimTail()
	if done {
		m.endLazySweep()
		return
	}
	m.sw.budget = m.sweepBudget()
	m.publishFreeFloor()
	if m.gcBegan != 0 {
		m.sw.pauseNs = gcClock() - m.gcBegan
	}
	m.gcNextAt, m.unpaced = m.sweepStepAt(), false
	m.fillLABBatch()
	m.publishLimit(m.bufferEnd())
	m.syncGCAttention()
}

// copyLive copies the mark and pin bitmaps' words over [lo, hi) into the spare bitmap, whose other
// words it clears: the cells the sweep keeps.
func (m *Memory) copyLive(lo, hi uintptr) {
	if hi <= lo {
		return
	}
	sLo := m.wordOf(lo) >> 6
	sHi := m.wordOf(hi-1)>>6 + 1
	for s, sum := range m.spareSum {
		for ; sum != 0; sum &= sum - 1 {
			m.spareBits[s<<6+bits.TrailingZeros64(sum)] = 0
		}
		m.spareSum[s] = 0
	}
	for s := sLo; s < sHi; s++ {
		sum := m.markSum[s] | m.pinSum[s]
		m.spareSum[s] = sum
		for ; sum != 0; sum &= sum - 1 {
			w := s<<6 + bits.TrailingZeros64(sum)
			m.spareBits[w] = m.markBits[w] | m.pinBits[w]
		}
	}
}

// wordOf is the bitmap word of the granule at heap offset off.
func (m *Memory) wordOf(off uintptr) int { return int((off - m.heapBase) >> 3 >> 6) }

// lastLiveEnd is the end of the last cell below hi the sweep keeps, the sealed prefix's end when
// none: the dead run past it is the frontier's. A free block a stale ref marked is no cell; in
// generational mode its mark goes, as the sweep's arm for it does.
func (m *Memory) lastLiveEnd(hi uintptr) uintptr {
	for hi > m.tenureBase {
		at, ok := m.lastSet(m.spareBits, m.spareSum, hi)
		if !ok || at < m.tenureBase {
			break
		}
		h := m.cellAt(at)
		if h.Tag != TagFree {
			return at + uintptr(h.Size)
		}
		if m.generational {
			m.clearMark(Ref(at))
		}
		w, mask := m.markBit(at)
		clearBit(m.spareBits, m.spareSum, w, mask)
		hi = at - m.prefix
	}
	return m.tenureBase
}

// lastSet is the offset of the last granule below hi whose bit is set in bits (sum its summary).
func (m *Memory) lastSet(bitmap, sum []uint64, hi uintptr) (uintptr, bool) {
	if hi <= m.heapBase {
		return 0, false
	}
	g := (hi - 1 - m.heapBase) >> 3
	w := int(g >> 6)
	word := bitmap[w] & (2<<(g&63) - 1)
	for word == 0 {
		if w--; w < 0 {
			return 0, false
		}
		s := w >> 6
		sm := sum[s] & (2<<(w&63) - 1)
		for sm == 0 {
			if s--; s < 0 {
				return 0, false
			}
			sm = sum[s]
		}
		w = s<<6 + 63 - bits.LeadingZeros64(sm)
		word = bitmap[w]
	}
	return m.heapBase + uintptr(w<<6+63-bits.LeadingZeros64(word))<<3, true
}

// nextSet is the offset of the first granule at or after off whose bit is set in bits (sum its
// summary), or hi when there is none below hi: nextLive over one bitmap.
func (m *Memory) nextSet(bitmap, sum []uint64, off, hi uintptr) uintptr {
	g := (off - m.heapBase) >> 3
	w := int(g >> 6)
	lastW := int(((hi - 1 - m.heapBase) >> 3) >> 6)
	word := bitmap[w] &^ (uint64(1)<<(g&63) - 1)
	for word == 0 {
		w++
		s := w >> 6
		if s >= len(sum) {
			return hi
		}
		sm := sum[s] &^ (uint64(1)<<(w&63) - 1)
		for sm == 0 {
			if s++; s >= len(sum) || s<<6 > lastW {
				return hi
			}
			sm = sum[s]
		}
		if w = s<<6 + bits.TrailingZeros64(sm); w > lastW {
			return hi
		}
		word = bitmap[w]
	}
	if at := m.heapBase + uintptr(w<<6+bits.TrailingZeros64(word))<<3; at < hi {
		return at
	}
	return hi
}

// sweepLazy sweeps from the cursor on, a live cell at a time, until the cursor passes limit, and
// reports whether it reached the sweep's end, which its caller ends (endLazySweep). It is sweepBitmap
// over the copy of the live cells, which leaves the frontier where it is (freeRun): an inline
// allocator parked at a service exit may own cells past it (SetNoShrink).
//
// What it frees lowers the trigger as much, so the next step comes once the program has allocated
// markStepAlloc, as it would were the sweep done: the allocator takes the blocks a chunk frees for
// it, and a heap that does not grow while the sweep hands it the garbage asked for no step, and the
// sweep ended only once the program had allocated as much as the garbage.
//
// The pages of the runs it gives back go before the program can take the blocks, untimed as an
// eager sweep's: queued to the sweep's end, they zeroed the cells allocated there meanwhile.
func (m *Memory) sweepLazy(limit uintptr) bool {
	began := gcClock()
	freeBefore := m.freeBytes
	hi, off, run := m.sw.hi, m.sw.at, m.sw.run
	for off < limit && off < hi {
		at := m.nextSet(m.spareBits, m.spareSum, off, hi)
		if at >= hi {
			off = hi
			break
		}
		h := m.cellAt(at)
		size := uintptr(h.Size)
		if size < cellHeaderSize || size&7 != 0 || at+size > hi {
			panic("mem: a lazy sweep found a live bit that does not start a cell (a non-cell ref was marked)")
		}
		off = at + size
		if h.Tag == TagFree {
			if m.generational {
				m.clearMark(Ref(at))
			}
			continue
		}
		if m.sw.young {
			h.GCFlags &^= FlagOld
		}
		m.freeRun(run, at-m.prefix)
		run = off
	}
	m.sw.at, m.sw.run = off, run
	if off >= hi {
		m.freeRun(run, hi)
	}
	freed := m.freeBytes - freeBefore
	m.sw.freed += freed
	m.gcNextAt -= min(freed, m.gcNextAt)
	m.sw.ns += gcClock() - began
	m.flushReleases()
	return off >= hi
}

// endLazySweep ends a lazy sweep: the inline frees resume, the remembered cells its survivors took
// while they were still old go (default mode), and the heap controller paces from what the
// collection left live, as V8's from the bytes its mark found live: what the program allocated
// during the sweep is the next collection's to free.
func (m *Memory) endLazySweep() {
	m.sw.on = false
	m.publishFreeFloor()
	if m.sw.young {
		m.clearRemembered()
	}
	if m.sw.ns > 0 {
		m.sweepSpeed.add(float64(m.sw.span), float64(m.sw.ns))
	}
	m.setTrigger(m.sw.liveBefore, min(m.sw.live-min(m.sw.freed, m.sw.live), m.liveHeap()), false)
	m.freedSince = 0
	m.fillLABBatch()
	m.publishLimit(m.bufferEnd())
	m.syncGCAttention()
	m.reducerCollected(m.gcEnded, m.HeapSize())
}

// FinishSweep ends a lazy sweep under way, sweeping what is left of it.
func (m *Memory) FinishSweep() {
	if m.sw.on && m.sweepLazy(m.sw.hi) {
		m.endLazySweep()
	}
}

// SweepStep sweeps a step of a lazy sweep under way: the runtime calls it where the pressure that
// asks for a collection finds one, as it steps an incremental mark. It reports whether the sweep is
// done; until then the next step is due once the program has allocated markStepAlloc more, or its
// sweep's budget.
func (m *Memory) SweepStep() bool {
	if !m.sw.on {
		return true
	}
	if m.sweepLazy(m.sw.at + m.sweepStepSpan()) {
		m.endLazySweep()
		return true
	}
	m.gcNextAt, m.unpaced = m.sweepStepAt(), false
	m.publishLimit(m.bufferEnd())
	m.syncGCAttention()
	return false
}

// sweepStepSpan is how much heap a sweep step covers: markStepNs at the sweeping speed measured so
// far, or more when what is left of the sweep, spread over the steps left before the program has
// allocated the sweep's budget, is more, so the sweep ends within it, as StepBudget keeps a mark up
// with the allocation; all that is left once the program has.
func (m *Memory) sweepStepSpan() uintptr {
	span := uintptr(4 << 20)
	if markStepBudgetForTest != 0 {
		span = 16 * markStepBudgetForTest
	} else if s := m.sweepSpeed.speed(); s > 0 {
		span = max(uintptr(s*markStepNs), 256<<10)
	}
	left := m.sw.hi - m.sw.at
	if a := m.sweepAllocated(); a < m.sw.budget {
		left /= max((m.sw.budget-a)/markStepAlloc, 1)
	}
	return max(span, left)
}

// sweepBudget is what the program may allocate during the lazy sweep beginning now: as much past the
// heap the pause left as the trigger an eager sweep sets lets it allocate past what it left live, the
// heap's growth by the controller's factor, at most half its distance to the cap, and no more than
// the room (setTrigger). The trigger the sweep's end sets comes from what the collection left live
// (endLazySweep), and the program's allocation is not checked against it until then: the steps came
// once the program had allocated markStepAlloc and each swept markStepNs of the heap, so a 16 MB
// arena with 13 MB live grew to 15.3 MB during one sweep, past its next trigger, and an array's 2 MB
// of storage ran out of memory before a collection could run.
func (m *Memory) sweepBudget() uintptr {
	h := m.sw.live
	next := min(m.nextLimit(h), m.gcHiWater)
	if next <= h {
		return 0
	}
	return min(next-h, m.room()*7/8)
}

// sweepStepAt is the trigger of the lazy sweep's next step: once the program has allocated
// markStepAlloc more, or the rest of the sweep's budget if less.
func (m *Memory) sweepStepAt() uintptr {
	return m.liveHeap() + min(markStepAlloc, m.sw.budget-min(m.sweepAllocated(), m.sw.budget))
}

// sweepAllocated is what the program has allocated since the lazy sweep's pause, net of what it freed:
// the heap in use but for what the collection left live and the garbage the sweep has yet to free.
func (m *Memory) sweepAllocated() uintptr {
	if u := m.liveHeap() + m.sw.freed; u > m.sw.live {
		return u - m.sw.live
	}
	return 0
}

// freeUnswept frees a cell the lazy sweep has yet to reach: the sweep frees it with the dead cells
// around it, so it goes on no free list now. No such cell is young: the pause made old every cell it
// kept, the pinned ones too, and the program allocates behind the cursor or past the sweep's end.
func (m *Memory) freeUnswept(ref Ref, h *CellHeader) {
	if h.GCFlags&FlagRemembered != 0 {
		m.forget(ref)
	}
	m.clearMark(ref)
	w, mask := m.markBit(uintptr(ref))
	clearBit(m.spareBits, m.spareSum, w, mask)
	h.Tag, h.GCFlags = TagFree, 0
	m.Unpin(ref)
}

// unswept reports whether ref is a cell the lazy sweep under way has yet to reach.
func (m *Memory) unswept(ref Ref) bool {
	return m.sw.on && uintptr(ref) >= m.sw.at && uintptr(ref) < m.sw.hi
}
