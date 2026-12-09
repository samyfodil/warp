package mem

import (
	"fmt"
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
// bump in an allocation buffer Go installed (installLAB records it) or at the frontier (past the
// frontier the last collection left), and pop the arena's free lists, which hold only blocks of that
// memory: what inline code freed and what Go freed of its young cells since the last collection, the
// remainders of blocks Go handed out, and the runs of their classes a minor sweep listed (freeRun). Go
// makes young memory of a block it lists there from elsewhere: an old cell's it frees, and those it
// moves from its own lists (refillArena). So a free block of a list's class in the young memory is on
// that list, and a minor collection rebuilds the lists: it joins such a block to the dead cells around
// it and lists the first refillBlocks runs of each list's class again, as young memory (sweepYoung).
// Go puts every other block on its own lists (freePushGo), whose takes it records, and notes those of
// the young memory (youngGo), which the minor sweep, reading no dead cell, must leave where they are.
// A young cell is unmarked, so a free of one, inline or Go's, leaves no mark behind; inline code frees
// only a cell whose header has no flag, so no old, pinned or demoted one.

// span is a range of heap offsets [lo, hi) that starts at a block.
type span struct{ lo, hi uintptr }

// SetGenerational turns generational mode on or off. It must be set before the first allocation. A
// prefix Tenure seals later is old for good: the marker skips it, and what its cells come to hold is
// found through the remembered set, which keeps them across collections.
func (m *Memory) SetGenerational(on bool) {
	if !m.Fresh() {
		panic("mem: SetGenerational after the first allocation")
	}
	m.generational = on
	m.frontierAtGC = m.heapBase
	m.SetInlineFree(false)
}

// Fresh reports whether nothing was allocated in the memory yet.
func (m *Memory) Fresh() bool { return m.heapNext() == m.heapBase && !m.Tenured() }

// Generational reports whether the memory keeps marks across collections.
func (m *Memory) Generational() bool { return m.generational }

// FullDue reports whether the next collection should be a full one (pace).
func (m *Memory) FullDue() bool { return m.fullDue }

// pace sets the next collection after one that left liveAfter, whose trigger finishSweep set. A
// minor collection's cost follows what was allocated since the last one, so the next comes a young
// budget later. The next full one comes once the old cells grew past what the last full one left by
// their allowance (oldAllowance), or at the trigger the full one set, whichever is first (fullAt): a
// minor collection makes old whatever it finds live, the working set of what the program was in the
// middle of, which soon dies old, where only a full collection frees it. A Django server's minor
// collections made 190 KB old each, and with the heap controller's factor of 4 its old cells grew
// from 19 to 68 MB before a full one, one every 30000 requests; with the allowance a full one comes
// every 5000, and the server held 100 MB less for the same CPU. The next collection is a full one
// when the heap has no young budget's room before fullAt, the watermark or the room for large cells.
func (m *Memory) pace(liveAfter uintptr, minor bool) {
	young := m.youngRoom()
	if !minor {
		if m.fullDue && m.fullLive != 0 {
			m.gradeOld(liveAfter)
		}
		m.fullLive = liveAfter
		m.fullAt = min(m.gcNextAt, liveAfter+m.oldAllowance(liveAfter)+young)
	}
	m.gcNextAt = min(m.gcNextAt, liveAfter+young, max(m.fullAt, liveAfter))
	m.fullDue = m.gcNextAt < liveAfter+young
}

// youngMax is the most a young budget grows to (adaptYoung), at most a quarter of the cap: what the
// program may allocate between collections stays within the room the triggers leave anyway (pace,
// finishSweep), and a Next.js server in the default 256 MB arena ran its fastest at 64 MB.
const youngMax = 64 << 20

// youngShare is the share of the time minor collections may take before adaptYoung grows the young
// budget: half of what the heap controller lets collections take (gcTargetMutatorUtilization), the
// full collections' half being the other. A minor collection costs more than its own time: what it
// promotes, the in-flight requests' cells, the full collections mark and free. With all 3% to
// itself, a Next.js server on a 4-core Atom stopped at 32 MB, its minor collections taking 1.9% of
// its time; at 64 MB it runs 1.5% fewer cycles a request with a 17 MB lower peak.
const youngShare = (1 - gcTargetMutatorUtilization) / 2

// youngRoom is the young budget: the allocation between minor collections.
func (m *Memory) youngRoom() uintptr {
	if youngPinned {
		return youngBudget
	}
	return max(m.youngGrown, youngBudget)
}

// adaptYoung sizes the young budget by what the minor collections cost, as the heap controller sizes
// the full collections' limit by their speed. A minor collection's time follows what survives it and
// how many spans the young memory makes more than the budget: a Next.js server, ten requests in
// flight, kept 15000 cells of each 8 MB, and its minor collections took a fifth of its time. Each one
// that took gcNs, gcNs+mutatorNs since the collection before it, goes in minorShare; once
// gcSpeedSamples of them took over youngShare of the time the budget doubles, up to youngMax, and
// once they took under a quarter of that it halves, down to youngBudget. Then the samples start over,
// to measure the new budget. Time the program waited counts as the mutator's, so a server that idles
// shrinks its budget back.
func (m *Memory) adaptYoung(gcNs, elapsedNs float64) {
	if youngPinned {
		return
	}
	m.minorShare.add(gcNs, elapsedNs)
	if m.minorShare.n < gcSpeedSamples {
		return
	}
	young, most := m.youngRoom(), max(youngBudget, min(youngMax, m.cap/4))
	switch share := m.minorShare.speed(); {
	case share > youngShare && young < most:
		m.youngGrown = min(2*young, most)
	case share < youngShare/4 && young > youngBudget:
		m.youngGrown = max(young/2, youngBudget)
	default:
		return
	}
	m.minorShare = speedRing{}
}

// oldShiftMax is the most times gradeOld doubles the old cells' allowance: to four times what is
// live, the heap controller's largest factor.
const oldShiftMax = 3

// oldAllowance is how far the old cells may grow past live, what a full collection left, before the
// next full one: half of it, doubled oldShift times, and at least half a young budget. CPython
// collects its oldest generation once a quarter more is long-lived; a quarter here ran twice the full
// collections of a half for the same CPU on the Django server, and the doublings its full collections
// earned while the server started up left a heap half again as large (77 MB, 51 MB with a half).
func (m *Memory) oldAllowance(live uintptr) uintptr {
	return max(live>>1<<m.oldShift, youngBudget/2)
}

// gradeOld sets the old cells' allowance by the full collection it brought on, which left liveAfter:
// when at least half of the allowance's growth lived, the old cells were growing, not dying (a program
// building its data), and the allowance doubles, so such a program does not pay a full collection for
// each quarter its heap grows; when most of it died, it is a quarter again.
func (m *Memory) gradeOld(liveAfter uintptr) {
	if 2*(liveAfter-min(liveAfter, m.fullLive)) >= m.oldAllowance(m.fullLive) {
		m.oldShift = min(m.oldShift+1, oldShiftMax)
	} else {
		m.oldShift = 0
	}
}

// IsOld reports whether ref is an old cell: in the sealed prefix, or marked in generational mode.
func (m *Memory) IsOld(ref Ref) bool {
	return uintptr(ref) < m.tenureBase || m.generational && m.IsMarked(ref)
}

// recordYoung notes that the block [lo, hi) was handed out since the last collection, as part of the
// last one noted when it follows it.
func (m *Memory) recordYoung(lo, hi uintptr) {
	if !m.generational {
		return
	}
	if n := len(m.young); n > 0 {
		if last := unpackSpan(m.young[n-1]); last.hi == lo {
			m.young[n-1] = packSpan(last.lo, hi)
			return
		}
	}
	m.young = append(m.young, packSpan(lo, hi))
}

// packSpan is [lo, hi) as the young memory is noted (Memory.young), which sorts as numbers by lo: an
// arena offset and a size each fit 32 bits.
func packSpan(lo, hi uintptr) uint64 { return uint64(lo)<<32 | uint64(hi-lo) }

// sortSpans sorts the packed spans s by their starts and returns tmp, the buffer it used: the young
// memory may hold a block for each Go allocation since the last collection, which a comparison sort
// made a few percent of an allocating program's time, so a large s takes a radix sort of the starts,
// a byte at a time.
func sortSpans(s, tmp []uint64) []uint64 {
	if len(s) < 256 {
		slices.Sort(s)
		return tmp
	}
	tmp = slices.Grow(tmp[:0], len(s))[:len(s)]
	src, dst := s, tmp
	for shift := 32; shift < 64; shift += 8 {
		var count [257]int
		for _, x := range src {
			count[x>>shift&0xff+1]++
		}
		if slices.Contains(count[1:], len(src)) {
			continue // every start has this byte
		}
		for i := 1; i < len(count); i++ {
			count[i] += count[i-1]
		}
		for _, x := range src {
			d := x >> shift & 0xff
			dst[count[d]] = x
			count[d]++
		}
		src, dst = dst, src
	}
	if &src[0] != &s[0] {
		copy(s, src)
	}
	return tmp
}

func unpackSpan(x uint64) span {
	lo := uintptr(x >> 32)
	return span{lo, lo + uintptr(uint32(x))}
}

// BeginMinor starts a minor collection: unlike BeginCollection, it keeps the marks.
func (m *Memory) BeginMinor() {
	if m.marking {
		panic("mem: a minor collection while marking")
	}
	m.FinishSweep()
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
	m.clearArenaFree() // sweepYoung rebuilds them
	clear(m.listed[:])
	liveBefore := m.liveHeap()
	m.promoteDemoted()
	var oracle *Memory
	if sweepOracle {
		oracle = m.cloneForOracle()
	}
	keep := m.sweepYoung(m.keepBuf[:0])
	if oracle != nil {
		want := oracle.sweepYoungWalk(nil)
		if msg := m.diffSweep(oracle); msg != "" {
			panic("mem: bitmap minor sweep diverged from the header-walk oracle: " + msg)
		}
		if !slices.Equal(keep, want) {
			panic(fmt.Sprintf("mem: bitmap minor sweep kept %v young, the header-walk oracle %v", keep, want))
		}
	}
	m.keepBuf = keep
	m.minor = false
	m.endCycle(keep)
	m.finishSweep(liveBefore, true)
}

// sweepYoung frees the dead cells of the young memory, each run of them as one free block with the
// free blocks of the arena's lists' classes among them, makes the live ones old, the pinned ones too
// (a Next.js server kept 50000 pinned cells young, which every collection walked again), and appends
// to keep the runs it lists on the arena's lists (freeRun), which stay young memory. It finds what
// lives by the mark and pin bitmaps and the free
// blocks Go's lists hold by youngGo, so it reads neither a dead cell nor a block of the arena's lists:
// every block they held is young memory and joins a run (their heads are cleared by SweepMinor), and
// what is free besides Go's lists is the runs it makes. A Django server's minor sweeps walked every
// block of 8 MB of young memory, 0.9 of a minor's 2.4 ms. sweepYoungWalk is its oracle.
func (m *Memory) sweepYoung(keep []span) []span {
	m.freeBytes = m.goFree
	gos := m.youngGoBlocks()
	for _, s := range m.youngSpans() {
		keep, gos = m.sweepYoungSpan(s.lo, s.hi, keep, gos)
	}
	return keep
}

// youngGoBlocks is the blocks youngGo names, in heap order, each once, without the blocks Go took off
// its lists since: such a block holds a cell now or is free on an arena list. Only a sweep joins
// blocks, so each still starts a block of the size read here. They sort as the young spans do
// (sortSpans): a comparison sort of a Next.js server's 10000 a collection was 0.3% of its time.
func (m *Memory) youngGoBlocks() []span {
	m.youngTmp = sortSpans(m.youngGo, m.youngTmp)
	out := m.youngGoOut[:0]
	prev := uintptr(0)
	for _, x := range m.youngGo {
		ref := unpackSpan(x).lo
		if ref == prev {
			continue
		}
		prev = ref
		if h := m.cellAt(ref); h.Tag == TagFree && m.arenaHead(int(h.Size>>3)) == 0 {
			out = append(out, span{ref, ref + uintptr(h.Size)})
		}
	}
	m.youngGoOut = out
	return out
}

// sweepYoungSpan is sweepYoung over the young span [lo, hi); gos is the Go-listed blocks from lo on,
// and it returns those past hi.
func (m *Memory) sweepYoungSpan(lo, hi uintptr, keep []span, gos []span) ([]span, []span) {
	run := lo // the start of the run of dead cells being gathered
	end := func(at uintptr) {
		if m.freeRun(run, at) {
			keep = append(keep, span{run, at})
		}
	}
	for off := lo; off < hi; {
		for len(gos) > 0 && gos[0].lo < off {
			gos = gos[1:]
		}
		at := m.nextLive(off, hi)
		if len(gos) > 0 && gos[0].lo < hi && gos[0].lo+m.prefix <= at {
			// A free block on Go's list stays there, between two runs.
			g := gos[0]
			end(g.lo)
			m.clearMarks(g.lo, g.hi) // a stale ref's mark must not make the cell born there old
			run, off = g.hi, g.hi
			continue
		}
		if at >= hi {
			break
		}
		h := m.cellAt(at)
		next := at + uintptr(h.Size)
		if h.Size < cellHeaderSize || h.Size&7 != 0 || next > hi {
			panic("mem: a minor sweep found a mark or pin bit that does not start a cell")
		}
		switch block := at - m.prefix; {
		case h.Tag == TagFree:
			m.clearMarks(block, next) // a stale ref's mark on a cell freed onto an arena list, which joins the run
		default:
			// A cell kept by its pin alone is old from here on too (markPinned).
			end(block)
			m.Mark(Ref(at))
			h.GCFlags |= FlagOld
			run = next
		}
		off = next
	}
	end(hi)
	return keep, gos
}

// youngSpans is what was handed out since the last collection, sorted, overlaps merged: the recorded
// blocks and the frontier's advance. Blocks only split between collections, so a merged span still
// starts at a block and walks block by block to its end.
func (m *Memory) youngSpans() []span {
	s := m.young
	if f := m.frontier(); f > m.frontierAtGC {
		s = append(s, packSpan(m.frontierAtGC, f))
	}
	m.youngTmp = sortSpans(s, m.youngTmp)
	out := m.youngOut[:0]
	for _, x := range s {
		x := unpackSpan(x)
		if n := len(out); n > 0 && x.lo <= out[n-1].hi {
			out[n-1].hi = max(out[n-1].hi, x.hi)
			continue
		}
		out = append(out, x)
	}
	m.young = s[:0]
	for _, x := range out {
		m.young = append(m.young, packSpan(x.lo, x.hi))
	}
	m.youngOut = out
	return out
}

// endCycle ends a collection in generational mode: the remembered set starts over, as every survivor
// is marked, and the young memory is what keep holds (the young cells that survived unmarked) until
// allocation adds to it.
func (m *Memory) endCycle(keep []span) {
	if !m.generational {
		return
	}
	m.clearRemembered()
	m.young = m.young[:0]
	for _, x := range keep {
		m.young = append(m.young, packSpan(x.lo, x.hi))
	}
	m.youngGo = m.youngGo[:0]
	m.frontierAtGC = m.frontier()
}

// clearRemembered empties the remembered set but for the sealed prefix's cells, which no marking
// reaches: only the set finds what they hold. Its cells are live: a cell leaves the set as it is
// freed (forget), and a collection that sweeps begins with only the prefix's (BeginCollection) or
// keeps every cell in it marked (a minor one).
func (m *Memory) clearRemembered() {
	kept := m.remembered[:0]
	for _, ref := range m.remembered {
		if uintptr(ref) < m.tenureBase {
			kept = append(kept, ref)
			continue
		}
		m.cellAt(uintptr(ref)).GCFlags &^= FlagRemembered
	}
	m.remembered = kept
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
// although it died must not stay old. An old one is demoted: it is young now but lies outside the
// young memory.
func (m *Memory) Unmark(ref Ref) {
	m.clearMark(ref)
	if h := m.cellAt(uintptr(ref)); h.GCFlags&FlagOld != 0 {
		h.GCFlags = h.GCFlags&^FlagOld | FlagDemoted
		m.demoted = append(m.demoted, ref)
	}
}

// MakeOld makes the cell at ref old outside a collection: in generational mode, a cell a runtime
// takes back from death.
func (m *Memory) MakeOld(ref Ref) {
	m.Mark(ref)
	h := m.cellAt(uintptr(ref))
	h.GCFlags = h.GCFlags&^FlagDemoted | FlagOld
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

// markPinned marks the cells a full collection keeps by their pin alone: a pinned cell is old once a
// collection kept it, as a marked one, and promoteYoung and promoteDemoted give it FlagOld. Unmarked,
// an old one's FlagOld would make it old to the barrier and young to the collector once the pin goes.
// It reads the bitmaps alone, and drops the summary bits of the words Unpin emptied.
func (m *Memory) markPinned() {
	for s, sum := range m.pinSum {
		for b := sum; b != 0; b &= b - 1 {
			w := s<<6 + bits.TrailingZeros64(b)
			pin := m.pinBits[w]
			switch {
			case pin == 0:
				m.pinSum[s] &^= b & -b
			case pin&^m.markBits[w] != 0:
				m.markBits[w] |= pin
				m.markSum[w>>6] |= 1 << (w & 63)
			}
		}
	}
}

// promoteYoung makes old the marked cells handed out since the last collection, before a full
// sweep in generational mode rebuilds the free blocks over the dead ones; markPinned marked the
// pinned ones, so no young cell is left. As sweepYoung, it finds them by the mark bitmap and reads no
// dead cell: promoteYoungWalk, its oracle, read every block of the young memory, which took as long
// as the sweep after it on a Next.js server.
func (m *Memory) promoteYoung() {
	for _, s := range m.youngSpans() {
		for off := s.lo; off < s.hi; {
			at := m.nextLive(off, s.hi)
			if at >= s.hi {
				break
			}
			h := m.cellAt(at)
			next := at + uintptr(h.Size)
			switch {
			case h.Size < cellHeaderSize || h.Size&7 != 0:
				panic("mem: a full sweep found a mark or pin bit that does not start a young cell")
			case h.Tag == TagFree:
			case next > s.hi:
				panic("mem: a full sweep found a young cell past its span")
			default:
				h.GCFlags |= FlagOld
			}
			off = next
		}
	}
	m.promoteDemoted()
}

// promoteDemoted makes old again the demoted cells the collection marked. A mark only ever starts a
// live cell, so an entry whose cell was freed since, or whose block holds another cell now, is old
// exactly when the cell starting there is marked.
func (m *Memory) promoteDemoted() {
	for _, ref := range m.demoted {
		if m.IsMarked(ref) {
			h := m.cellAt(uintptr(ref))
			h.GCFlags = h.GCFlags&^FlagDemoted | FlagOld
		}
	}
	m.demoted = m.demoted[:0]
}

// clearMark unmarks the cell at ref, which is being freed: a mark kept past a collection must never
// outlive its cell, as the block may be split differently when it is taken again. While a mark of
// generational mode is in progress the cell loses both its old bit and the mark's.
func (m *Memory) clearMark(ref Ref) {
	off := uintptr(ref)
	if off < m.heapBase {
		return
	}
	w, mask := m.markBit(off)
	clearBit(m.markBits, m.markSum, w, mask)
	if m.marking && m.generational {
		clearBit(m.spareBits, m.spareSum, w, mask)
	}
}

func clearBit(bits, sum []uint64, w int, mask uint64) {
	if bits[w]&mask == 0 {
		return
	}
	bits[w] &^= mask
	if bits[w] == 0 {
		sum[w>>6] &^= 1 << (uint(w) & 63)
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
	m.FinishSweep()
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
