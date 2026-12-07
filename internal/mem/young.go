package mem

import (
	"math/bits"
	"slices"
)

// Generational mode (SetGenerational) keeps the marks a collection leaves: a cell the marking reached
// stays marked, and a marked cell is old. A minor collection (BeginMinor, SweepMinor) marks from the
// roots and the remembered set and stops at old cells, which TryMark already does, then sweeps only
// the memory handed out since the last collection, so its cost follows what was allocated since, not
// the heap. A full collection (BeginCollection, Sweep) clears the marks first and marks everything.
//
// A cell's mark is what makes it old, so a store of a young ref into a marked cell goes through
// Barrier, which remembers the cell, and the marking of the next minor collection traces the
// remembered cells. Every collection, minor or full, ends with every survivor marked, so the
// remembered set starts over.
//
// What was handed out since the last collection is found without the inline allocators' help: they
// only bump, in an allocation buffer Go installed (installLAB records it) or at the frontier (past
// the frontier the last collection left). Go's own takes of a free block are recorded as they happen.
// The arena's free lists, which inline code pops without Go, are not kept in this mode (arenaHead),
// and inline code frees nothing (SetInlineFree), since a free must clear the cell's mark.

// span is a range of heap offsets [lo, hi) that starts at a block.
type span struct{ lo, hi uintptr }

// SetGenerational turns generational mode on or off. It must be set before the first allocation and
// is incompatible with Tenure.
func (m *Memory) SetGenerational(on bool) {
	if m.heapNext() != m.heapBase || m.Tenured() {
		panic("mem: SetGenerational after the first allocation")
	}
	m.generational = on
	m.frontierAtGC = m.heapBase
	m.SetInlineFree(false)
}

// Generational reports whether the memory keeps marks across collections.
func (m *Memory) Generational() bool { return m.generational }

// IsOld reports whether ref is an old cell: marked in generational mode, in the sealed prefix
// otherwise.
func (m *Memory) IsOld(ref Ref) bool {
	if m.generational {
		return m.IsMarked(ref)
	}
	return uintptr(ref) < m.tenureBase
}

// recordYoung notes that the block [lo, hi) was handed out since the last collection.
func (m *Memory) recordYoung(lo, hi uintptr) {
	if m.generational {
		m.young = append(m.young, span{lo, hi})
	}
}

// BeginMinor starts a minor collection: unlike BeginCollection, it keeps the marks.
func (m *Memory) BeginMinor() {
	m.minor = true
	m.BeginCollection()
}

// SweepMinor ends a minor collection: every unmarked, unpinned cell handed out since the last
// collection is freed, a run of them as one free block, and what lived is old from now on. The free
// blocks that were already free stay as they are, on the free-list; a full collection coalesces them.
func (m *Memory) SweepMinor() {
	if !m.generational {
		panic("mem: SweepMinor without generational mode")
	}
	m.sweepGen++
	*m.StrCursor() = [3]uint64{}
	m.allocsSinceSweep = 0
	m.retireLAB()
	liveBefore := m.liveHeap()
	m.promoteDemoted()
	var keep []span
	for _, s := range m.youngSpans() {
		keep = m.sweepSpan(s.lo, s.hi, keep)
	}
	m.minor = false
	m.endCycle(keep)
	m.finishSweep(liveBefore)
}

// youngSpans is what was handed out since the last collection, sorted, overlaps merged: the recorded
// blocks and the frontier's advance. Blocks only split between collections, so a merged span still
// starts at a block and walks block by block to its end.
func (m *Memory) youngSpans() []span {
	s := m.young
	if f := m.frontier(); f > m.frontierAtGC {
		s = append(s, span{m.frontierAtGC, f})
	}
	slices.SortFunc(s, func(a, b span) int {
		switch {
		case a.lo < b.lo:
			return -1
		case a.lo > b.lo:
			return 1
		}
		return 0
	})
	out := s[:0]
	for _, x := range s {
		if n := len(out); n > 0 && x.lo <= out[n-1].hi {
			out[n-1].hi = max(out[n-1].hi, x.hi)
			continue
		}
		out = append(out, x)
	}
	m.young = out
	return out
}

// sweepSpan frees the dead cells of [lo, hi), each run of them as one free block, makes the marked
// ones old, and appends to keep the cells that live unmarked (pinned): they stay young.
func (m *Memory) sweepSpan(lo, hi uintptr, keep []span) []span {
	run := uintptr(0) // the block start of the run of dead cells being gathered, or 0
	for off := lo; off < hi; {
		ref, h, next := m.blockAt(off)
		if next <= off || next > m.frontier() {
			panic("mem: a young span does not walk by blocks")
		}
		switch {
		case h.Tag == TagFree:
			run = m.endRun(run, off)
			m.clearMarks(off, next) // a stale ref's mark must not make the cell born there old
		case m.IsMarked(ref):
			run = m.endRun(run, off)
			h.GCFlags |= FlagOld
		case m.IsPinned(ref):
			run = m.endRun(run, off)
			keep = append(keep, span{off, next})
		default:
			if run == 0 {
				run = off
			}
		}
		off = next
	}
	m.endRun(run, hi)
	return keep
}

// endRun frees the run of dead cells [run, end), if any, and reports that none is being gathered.
func (m *Memory) endRun(run, end uintptr) uintptr {
	if run != 0 {
		m.freeRun(run, end)
	}
	return 0
}

// endCycle ends a collection in generational mode: the remembered set starts over, as every survivor
// is marked, and the young memory is what keep holds (the young cells that survived unmarked) until
// allocation adds to it.
func (m *Memory) endCycle(keep []span) {
	if !m.generational {
		return
	}
	m.clearRemembered()
	m.young = append(m.young[:0], keep...)
	m.frontierAtGC = m.frontier()
}

// clearRemembered empties the remembered set. Its cells are live: a cell leaves the set as it is
// freed (forget), and a collection that sweeps begins with an empty set (BeginCollection) or keeps
// every cell in it marked (a minor one).
func (m *Memory) clearRemembered() {
	for _, ref := range m.remembered {
		m.cellAt(uintptr(ref)).GCFlags &^= FlagRemembered
	}
	m.remembered = m.remembered[:0]
}

// Forget takes the cell at ref out of the remembered set, if it is in it: what it holds no longer
// keeps anything (its owner died).
func (m *Memory) Forget(ref Ref) {
	if m.cellAt(uintptr(ref)).GCFlags&FlagRemembered != 0 {
		m.forget(ref)
	}
}

// forget takes ref out of the remembered set: the cell dies. The set is scanned from its end, where
// the cells remembered last are; it holds what was stored into since the last collection.
func (m *Memory) forget(ref Ref) {
	m.cellAt(uintptr(ref)).GCFlags &^= FlagRemembered
	for i := len(m.remembered) - 1; i >= 0; i-- {
		if m.remembered[i] == ref {
			last := len(m.remembered) - 1
			m.remembered[i] = m.remembered[last]
			m.remembered = m.remembered[:last]
			return
		}
	}
}

// Unmark unmarks the cell at ref: in generational mode, a cell a runtime keeps from the free-list
// although it died must not stay old.
func (m *Memory) Unmark(ref Ref) {
	m.clearMark(ref)
	if h := m.cellAt(uintptr(ref)); h.GCFlags&FlagOld != 0 {
		h.GCFlags &^= FlagOld
		m.demoted = append(m.demoted, ref)
	}
}

// MakeOld makes the cell at ref old outside a collection: in generational mode, a cell a runtime
// takes back from death.
func (m *Memory) MakeOld(ref Ref) {
	m.Mark(ref)
	m.cellAt(uintptr(ref)).GCFlags |= FlagOld
}

// OldFlagMismatch is the first live cell past the sealed prefix whose FlagOld is not its being old
// (IsOld), for a stress check outside a collection.
func (m *Memory) OldFlagMismatch() (Ref, bool) {
	var bad Ref
	found := false
	m.Walk(func(ref Ref, h *CellHeader) bool {
		if h.Tag == TagFree {
			return true
		}
		if old := h.GCFlags&FlagOld != 0; old != m.IsOld(ref) {
			bad, found = ref, true
		}
		return !found
	})
	return bad, found
}

// markPinnedOld marks the old cells a full collection keeps by their pin alone. A pin keeps a cell as
// it was, so such a cell stays old: unmarked, its FlagOld would make it old to the barrier and young
// to the collector once the pin goes.
func (m *Memory) markPinnedOld() {
	for s, sum := range m.pinSum {
		for ; sum != 0; sum &= sum - 1 {
			w := s<<6 + bits.TrailingZeros64(sum)
			for bit := m.pinBits[w] &^ m.markBits[w]; bit != 0; bit &= bit - 1 {
				ref := Ref(m.heapBase + uintptr(w<<6+bits.TrailingZeros64(bit))<<3)
				if m.cellAt(uintptr(ref)).GCFlags&FlagOld != 0 {
					m.Mark(ref)
				}
			}
		}
	}
}

// promoteYoung makes old the marked cells handed out since the last collection, before a full
// sweep in generational mode rebuilds the free blocks over the dead ones. It returns the cells among
// them that live unmarked (pinned): they stay young, as a minor sweep keeps them (sweepSpan).
func (m *Memory) promoteYoung() []span {
	var keep []span
	for _, s := range m.youngSpans() {
		for off := s.lo; off < s.hi; {
			ref, h, next := m.blockAt(off)
			switch {
			case h.Tag == TagFree:
			case m.IsMarked(ref):
				h.GCFlags |= FlagOld
			case m.IsPinned(ref):
				keep = append(keep, span{off, next})
			}
			off = next
		}
	}
	m.promoteDemoted()
	return keep
}

// promoteDemoted makes old again the demoted cells the collection marked. A mark only ever starts a
// live cell, so an entry whose cell was freed since, or whose block holds another cell now, is old
// exactly when the cell starting there is marked.
func (m *Memory) promoteDemoted() {
	for _, ref := range m.demoted {
		if m.IsMarked(ref) {
			m.cellAt(uintptr(ref)).GCFlags |= FlagOld
		}
	}
	m.demoted = m.demoted[:0]
}

// clearMark unmarks the cell at ref, which is being freed: a mark kept past a collection must never
// outlive its cell, as the block may be split differently when it is taken again.
func (m *Memory) clearMark(ref Ref) {
	off := uintptr(ref)
	if off < m.heapBase {
		return
	}
	w, mask := m.markBit(off)
	if m.markBits[w]&mask == 0 {
		return
	}
	m.markBits[w] &^= mask
	if m.markBits[w] == 0 {
		m.markSum[w>>6] &^= 1 << (uint(w) & 63)
	}
}

// clearMarks unmarks every granule of [lo, hi), a bitmap word at a time where the word is clear.
func (m *Memory) clearMarks(lo, hi uintptr) {
	for off := lo; off < hi; {
		w, mask := m.markBit(off)
		switch {
		case m.markBits[w] == 0:
			off = m.heapBase + uintptr(w+1)<<9
			continue
		case m.markBits[w]&mask != 0:
			m.clearMark(Ref(off))
		}
		off += 8
	}
}

// Minor reports whether a minor collection is in progress.
func (m *Memory) Minor() bool { return m.minor }

// collectedSpans is the heap the collection in progress may reclaim, retiring the allocation buffer
// first: in a minor collection what was handed out since the last collection, otherwise everything
// above the sealed prefix.
func (m *Memory) collectedSpans() []span {
	m.retireLAB()
	if m.minor {
		return m.youngSpans()
	}
	m.whole[0] = span{m.tenureBase, m.heapNext()}
	return m.whole[:]
}

// WalkCollected is Walk over the heap the collection in progress may reclaim (collectedSpans).
func (m *Memory) WalkCollected(visit func(ref Ref, h *CellHeader) bool) {
	for _, s := range m.collectedSpans() {
		for off := s.lo; off < s.hi; {
			ref, h, next := m.blockAt(off)
			if !visit(ref, h) {
				return
			}
			off = next
		}
	}
}

// markedCount is the number of marked cells: what a generational memory holds old.
func (m *Memory) markedCount() int {
	n := 0
	for _, w := range m.markBits {
		n += bits.OnesCount64(w)
	}
	return n
}
