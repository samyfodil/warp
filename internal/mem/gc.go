package mem

import (
	"encoding/binary"
	"math/bits"
	"os"
)

// Mark records the heap cell at ref as live by setting its bit in the mark bitmap (markBits) — off-cell,
// so no write to the cell header. Idempotent. A ref below heapBase is never a heap cell (a number, a
// stack offset misread as a value, …) and is ignored.
//
// Called by the runtime root tracer for every live Ref it finds (frame windows, value stack, closure
// bindings, …). The mem package does not know what roots exist — root tracing is the runtime's job.
// ref must be the start of a cell: Sweep reads a header at every set bit it finds between live cells.
func (m *Memory) Mark(ref Ref) {
	off := uintptr(ref)
	if off < m.heapBase {
		return
	}
	w, mask := m.markBit(off)
	m.markBits[w] |= mask
	m.markSum[w>>6] |= 1 << (w & 63)
}

// TryMark marks the heap cell at ref and reports whether it was unmarked: IsMarked and Mark in one
// bit lookup, for a tracer that visits each cell once. A ref below heapBase is no heap cell: false.
func (m *Memory) TryMark(ref Ref) bool {
	off := uintptr(ref)
	if off < m.heapBase {
		return false
	}
	w, mask := m.markBit(off)
	if m.markBits[w]&mask != 0 {
		return false
	}
	m.markBits[w] |= mask
	m.markSum[w>>6] |= 1 << (w & 63)
	return true
}

// MarkOld and TryMarkOld are Mark and TryMark for an incremental mark's start and steps, after which
// the program runs on (docs/83 §2). The cell gets FlagOld, so the barrier remembers a store into it
// from now on, as it does an old cell's. A free block is left unmarked: a stale ref to a cell freed
// since must not leave a mark to the cell born there, its contents unscanned. The final pause, which
// the sweep follows, marks with Mark and TryMark. MarkOld returns the bytes of the cell it made old.
func (m *Memory) MarkOld(ref Ref) uintptr {
	switch {
	case uintptr(ref) < m.heapBase:
	case m.markOld(uintptr(ref)):
		m.Mark(ref)
		return uintptr(m.cellAt(uintptr(ref)).Size)
	default:
		m.clearMark(ref)
	}
	return 0
}

func (m *Memory) TryMarkOld(ref Ref) bool {
	return uintptr(ref) >= m.heapBase && !m.IsMarked(ref) && m.markOld(uintptr(ref)) && m.TryMark(ref)
}

// markOld makes the cell at off old for a mark's start or step, in generational mode in the old
// generation's bitmap too, which the spare one is meanwhile: a cell the mark scanned must stay old
// when the program runs (docs/83 §4).
func (m *Memory) markOld(off uintptr) bool {
	h := m.cellAt(off)
	if h.Tag == TagFree {
		return false
	}
	h.GCFlags = h.GCFlags&^FlagDemoted | FlagOld
	if m.markIn {
		w, mask := m.markBit(off)
		m.spareBits[w] |= mask
		m.spareSum[w>>6] |= 1 << (w & 63)
	}
	return true
}

// ClearMarks unmarks every cell, as a sweep leaves the bitmap: for a walk of the heap graph that
// marked cells outside a collection.
func (m *Memory) ClearMarks() { clearBitmap(m.markBits, m.markSum) }

func clearBitmap(words, sum []uint64) {
	for i, s := range sum {
		for s != 0 {
			b := bits.TrailingZeros64(s)
			s &^= 1 << b
			words[i<<6+b] = 0
		}
		sum[i] = 0
	}
}

// IsMarked reports whether the heap cell at ref is marked live in the current cycle. Used by the runtime
// tracer to break reference cycles (an already-marked object is not re-entered).
func (m *Memory) IsMarked(ref Ref) bool {
	off := uintptr(ref)
	if off < m.heapBase {
		return false
	}
	w, mask := m.markBit(off)
	return m.markBits[w]&mask != 0
}

// Pin makes the cell at ref survive every sweep whether or not it is marked, until Unpin. The pin is a
// bit in pinBits (the mark bitmap's twin, which Sweep ORs into the live set), not a header flag, so a
// sweep finds pinned cells without reading any dead cell's header. Pinning does NOT mark: a pinned
// cell's referents must be kept alive by the runtime's own roots. A ref below heapBase is ignored.
func (m *Memory) Pin(ref Ref) {
	off := uintptr(ref)
	if off < m.heapBase {
		return
	}
	w, mask := m.markBit(off)
	m.pinBits[w] |= mask
	m.pinSum[w>>6] |= 1 << (w & 63) // never cleared by Unpin: a summary bit only promises "maybe"
	m.cellAt(off).GCFlags |= FlagPinned
}

// PinTable copies data into a pinned cell of tag (one the collector finds no references in) and
// leaves its body's address at header word word, where machine code reads the table.
func (m *Memory) PinTable(tag uint8, data []byte, word Ref) error {
	ref, err := m.Alloc(tag, uint32(len(data)))
	if err != nil {
		return err
	}
	m.Pin(ref)
	body := ref + CellHeaderSize
	copy(m.Bytes()[body:], data)
	m.WriteUint64(word, uint64(body))
	return nil
}

// SetAllocBlack turns allocation black on or off: while on, every cell born is marked, so the next
// Sweep keeps it. A collection that runs code between its marking and its sweep (V8's allocation
// during marking) keeps what that code makes.
func (m *Memory) SetAllocBlack(on bool) {
	if on {
		m.settleLAB() // CloseRoom walks the cells made from where Room left the cursor
	}
	m.allocBlack = on
	if m.prefix != 0 && m.birthLog {
		m.publishLimit(m.bufferEnd())
	}
}

// SetBirthTags makes the memory list each cell born with one of tags (none: stop), for a runtime
// that keeps a young generation: Births is what was born since the last ResetBirths. The list is
// the runtime's to reset at each sweep, which may free what it names.
func (m *Memory) SetBirthTags(tags []uint8) {
	m.birthTag = [256]bool{}
	for _, t := range tags {
		m.birthTag[t] = true
	}
	m.births = m.births[:0]
	m.clearBirthLog()
}

// SetBirthLog gives the inline allocators of a memory with cell prefixes a births log, a pinned cell
// of tag, which must be one the collector finds no references in: they log each cell they make there
// (HdrBirthLog) and allocate from then on (HdrPrefixLimit). Go moves the log into the births list
// before it lists a cell itself or hands the list out, so the list stays in birth order. The cell also
// holds the free lists of the classes from FreeArenaMin to FreeArenaMax, which the inline allocators
// take blocks from as Go's allocator does.
func (m *Memory) SetBirthLog(tag uint8) error {
	if m.prefix == 0 {
		panic("mem: SetBirthLog without cell prefixes")
	}
	ref, err := m.alloc(tag, birthLogBytes, true)
	if err != nil {
		return err
	}
	m.Pin(ref)
	body := uintptr(ref) + cellHeaderSize
	*m.hdrU64(HdrBirthLog) = uint64(body)
	m.freeArena = body + BirthLogFreeHeads
	m.SetInlineFree(false)
	for g := FreeArenaMin; g <= FreeArenaMax; g++ {
		for _, b := range m.free[g] {
			m.freePush(uint32(g)<<3, b)
		}
		m.goFree -= uintptr(len(m.free[g])) * uintptr(g) << 3
		m.free[g] = m.free[g][:0]
	}
	m.birthLog = true
	m.publishBirthRoom()
	m.publishLimit(m.bufferEnd())
	return nil
}

// flushBirthLog moves the cells the inline allocators logged into the births list.
func (m *Memory) flushBirthLog() {
	if !m.birthLog {
		return
	}
	w := *m.hdrU64(HdrBirthLog)
	n := int(w >> 32)
	if n == 0 {
		m.publishBirthRoom()
		return
	}
	body := int(uint32(w))
	for i := range n {
		m.births = append(m.births, Ref(binary.LittleEndian.Uint32(m.mem[body+4*i:])))
		if len(m.births) == m.birthMark {
			m.SetAttention(AttnYoung)
		}
	}
	*m.hdrU64(HdrBirthLog) = uint64(uint32(w))
	m.publishBirthRoom()
}

// publishBirthRoom writes BirthLogRoom: the cells the births list takes before it reaches the birth
// mark, when that is fewer than BirthLogCap. Go's own births since only bring the mark nearer, and
// birth raises AttnYoung for those.
func (m *Memory) publishBirthRoom() {
	if !m.birthLog {
		return
	}
	room := BirthLogCap
	if n := m.birthMark - len(m.births); m.birthMark >= 0 && n > 0 && n < room {
		room = n
	}
	body := uintptr(uint32(*m.hdrU64(HdrBirthLog)))
	binary.LittleEndian.PutUint64(m.mem[body+BirthLogRoom:], uint64(room))
}

// clearBirthLog drops what the births log holds.
func (m *Memory) clearBirthLog() {
	if m.birthLog {
		*m.hdrU64(HdrBirthLog) &= 1<<32 - 1
	}
}

// Births is the cells of a tracked tag born since the last ResetBirths, in birth order.
func (m *Memory) Births() []Ref {
	m.flushBirthLog()
	return m.births
}

// ResetBirths empties the list Births returns.
func (m *Memory) ResetBirths() {
	m.births = m.births[:0]
	m.clearBirthLog()
	m.publishBirthRoom()
}

// KeepBirths keeps the first n cells of the list Births returns, which the caller compacted in place.
func (m *Memory) KeepBirths(n int) {
	m.births = m.births[:n]
	m.publishBirthRoom()
}

// Unpin drops a Pin: the cell is reclaimed by the next sweep that finds it unmarked.
func (m *Memory) Unpin(ref Ref) {
	off := uintptr(ref)
	if off < m.heapBase {
		return
	}
	w, mask := m.markBit(off)
	m.pinBits[w] &^= mask
	m.cellAt(off).GCFlags &^= FlagPinned
}

// IsPinned reports whether the cell at ref is pinned.
func (m *Memory) IsPinned(ref Ref) bool {
	off := uintptr(ref)
	if off < m.heapBase {
		return false
	}
	w, mask := m.markBit(off)
	return m.pinBits[w]&mask != 0
}

// Sweep performs one non-moving mark-sweep pass over the heap with coalescing:
//
//  1. The free-list is cleared and rebuilt from scratch.
//  2. The LIVE cells are found from the bitmaps, not from the heap: a cell is live when its first
//     granule's bit is set in markBits (marked this cycle) or pinBits (pinned, see Pin). Every gap
//     between two live cells — dead cells and old TagFree cells alike — becomes ONE free block: one
//     TagFree header at its start and one free-list push, without reading a single dead cell.
//  3. A trailing free run (running up to heapNext) shrinks heapNext rather than entering the
//     free-list, so the bump region contracts after a heavy collection.
//  4. The mark bitmap is cleared at the end, ready for the next cycle (one memset rather than a
//     header write on every survivor). pinBits persist: a pin outlives any number of cycles.
//
// Sweep must be called only after the runtime has finished marking all live roots, and the runtime
// may Mark only a cell ref. Its cost is one header read per LIVE cell plus a bitmap scan of one word
// per 64 granules (512 heap bytes); dead cells are never touched. sweepHeaderWalk (sweep_oracle.go)
// is kept as a differential oracle (SetSweepOracleForTest).
func (m *Memory) Sweep() {
	m.sweepBegan = gcClock()
	m.sweepGen++ // invalidates cell-ref caches held above this layer (see SweepGen)
	*m.StrCursor() = [3]uint64{}
	m.allocsSinceSweep = 0
	m.retireLAB()              // the scan needs the buffer's unallocated bytes sealed; the tail is the buffer again
	liveBefore := m.liveHeap() // for the pacing decision at the end (the buffer is retired: this is heapNext-based)
	m.markHi = m.heapNext()    // no cell, so no mark, lies at or above the retired frontier
	if m.marking {
		// The barrier remembered marked and unmarked cells while marking; the runtime has traced them.
		// The set keeps the sealed prefix's, while the headers of those about to die are still cells.
		m.clearRemembered()
	}
	if m.lazyDue() {
		m.beginLazySweep(liveBefore)
		return
	}
	var oracle *Memory
	if sweepOracle {
		oracle = m.cloneForOracle()
	}
	if m.generational {
		m.markPinned()
		m.promoteYoung()
		if oracle != nil {
			oracle.markPinned()
			oracle.promoteYoungWalk()
		}
	}
	m.resetFreeList()
	m.sweepBitmap()
	if oracle != nil {
		oracle.resetFreeList()
		oracle.sweepHeaderWalk()
		if msg := m.diffSweep(oracle); msg != "" {
			panic("mem: bitmap sweep diverged from the header-walk oracle: " + msg)
		}
	}
	m.minor = false
	m.marking, m.markIn = false, false
	m.endCycle(nil)
	m.finishSweep(liveBefore, false)
	m.reducerCollected(m.gcEnded, m.HeapSize())
	m.trimTail()
}

// resetFreeList empties the free-list, which a sweep rebuilds from scratch. Every class resets with
// [:0] to retain its backing array (no per-cycle re-allocation).
func (m *Memory) resetFreeList() {
	for g := range m.free {
		m.free[g] = m.free[g][:0]
	}
	m.clearArenaFree()
	clear(m.freeBits[:])
	m.resetLarge()
	m.freeBytes, m.goFree = 0, 0
}

// resetLarge empties freeLarge, keeping each class's backing array.
func (m *Memory) resetLarge() {
	for c := range m.freeLarge {
		m.freeLarge[c] = m.freeLarge[c][:0]
	}
	clear(m.largeBits[:])
}

// freeRun returns the gap [start, end) between live cells to the allocator: a run that abuts heapNext
// shrinks the frontier (unless noShrink), any other becomes ONE TagFree cell on the free-list. Only the
// run's first header is written; the dead cells inside it are never read. A run that is the
// block the last sweep made, which a whole cycle left free, gives its pages back; one the program
// reuses at once keeps them, as Go's scavenger keeps what the heap will soon use again. The tail's
// pages are trimTail's. A sweep that reduces memory gives back the pages of every run, the tail's too.
// In generational mode a run goes on Go's lists, but a minor sweep puts the first refillBlocks runs
// of each arena free list's class there, as many as refillArena moves, and reports them: they stay
// young memory (sweepYoung), which the inline allocators take and each minor sweep sweeps again. Every
// run listed so stayed young until a cell of its size took it, and runs of sizes the program seldom
// makes piled up there: a Django server's minor sweeps walked 75 MB of them, a quarter of its time.
func (m *Memory) freeRun(start, end uintptr) (listed bool) {
	if end == start {
		return false
	}
	// Only a run that may give pages back reads its first header, a dead cell's that nothing has read
	// since it was handed out: the flag it keeps is releasePages' alone.
	mayRelease := m.reduceMemory || end-start >= releaseMin
	var was CellHeader
	if mayRelease {
		was = *m.cellAt(start)
	}
	if m.sweepPoison {
		for i := start; i < end; i++ {
			m.mem[i] = 0xA5
		}
	}
	if !m.noShrink && !m.sw.on && end == m.heapNext() {
		m.moveHeapNext(start)
		if m.reduceMemory {
			m.releasePages(start, end)
		}
		return false
	}
	sz := uint32(end - start)
	flags := flagSwept
	idle := mayRelease && was.Tag == TagFree && was.Size == sz && was.GCFlags&flagSwept != 0
	if idle {
		flags |= was.GCFlags & flagReleased
	}
	if (idle || m.reduceMemory) && flags&flagReleased == 0 && m.releasePages(start+FreeLinkOff+4, end) {
		flags |= flagReleased
	}
	*m.cellAt(start) = CellHeader{Tag: TagFree, Size: sz, GCFlags: flags} // one header store; Aux zeroed
	switch {
	case !m.generational:
		m.freePush(sz, Ref(start))
	case m.minor && m.arenaHead(int(sz>>3)) != 0 && m.listed[sz>>3-FreeArenaMin] < refillBlocks:
		m.listed[sz>>3-FreeArenaMin]++
		m.freePush(sz, Ref(start))
		listed = true
	default:
		m.freePushGo(sz, Ref(start))
	}
	m.freeBytes += end - start
	return listed
}

// releaseMin is the smallest free run whose pages a sweep gives back to the system, unless it reduces
// memory (SetReduceMemory).
const releaseMin = 64 << 10

var sysPageSize = uintptr(os.Getpagesize())

// releasePages queues the whole pages of [start, end) to be given back to the system once the sweep
// ends, or a lazy sweep's chunk does (flushReleases), as V8 and Go's scavenger give back the pages of
// free spans, so that what a heap's collections free stops counting toward the process's memory. They
// read as zero, or as they were, when next touched. Only a reservation's pages can be given back. It
// reports whether it queued any.
func (m *Memory) releasePages(start, end uintptr) bool {
	if m.reserve == nil || m.sweepPoison || sweepOracle || end-start < releaseMin && !m.reduceMemory {
		return false
	}
	lo, hi := (start+sysPageSize-1)&^(sysPageSize-1), end&^(sysPageSize-1)
	if lo >= hi {
		return false
	}
	m.releaseQ = append(m.releaseQ, span{lo, hi})
	return true
}

// flushReleases gives back the pages the sweep queued, after the collection's time is taken: the
// heap controller paces by the collector's speed, which giving pages back, many times a sweep's own
// cost, would otherwise count in.
func (m *Memory) flushReleases() {
	for _, s := range m.releaseQ {
		release(m.mem[s.lo:s.hi])
	}
	m.releaseQ = m.releaseQ[:0]
}

// nextLive returns the offset of the first granule at or after off whose markBits|pinBits bit is set,
// or hi when there is none below hi. off and hi are cell-aligned heap offsets (>= heapBase), off < hi.
func (m *Memory) nextLive(off, hi uintptr) uintptr {
	g := (off - m.heapBase) >> 3
	w := int(g >> 6)
	lastW := int(((hi - 1 - m.heapBase) >> 3) >> 6)                   // the word holding hi's last granule
	word := (m.markBits[w] | m.pinBits[w]) &^ (uint64(1)<<(g&63) - 1) // drop granules below off
	for word == 0 {
		// Skip to the next mark word the summaries say may be non-zero: a young sweep over a mostly
		// dead heap then costs its live words plus one summary word per 32 KiB, not a word per 512 B.
		w++
		s := w >> 6
		if s >= len(m.markSum) {
			return hi
		}
		sum := (m.markSum[s] | m.pinSum[s]) &^ (uint64(1)<<(w&63) - 1)
		for sum == 0 {
			if s++; s >= len(m.markSum) || s<<6 > lastW {
				return hi
			}
			sum = m.markSum[s] | m.pinSum[s]
		}
		if w = s<<6 + bits.TrailingZeros64(sum); w > lastW {
			return hi
		}
		word = m.markBits[w] | m.pinBits[w]
	}
	if at := m.heapBase + uintptr(w<<6+bits.TrailingZeros64(word))<<3; at < hi {
		return at
	}
	return hi
}

// sweepBitmap frees every gap between live cells in [tenureBase, heapNext). The scan starts at the
// tenured boundary (== heapBase before Tenure): the sealed prefix is immortal by construction, so its
// cells are never inspected, freed, or coalesced again.
func (m *Memory) sweepBitmap() {
	hi := m.heapNext()
	runStart := m.tenureBase // start of the current gap: the end of the last live cell
	w, word := -1, uint64(0) // the bitmap word the last live cell started in, and its live bits
	young := m.youngAgain()
	for off := runStart; off < hi; {
		// The next live cell is most often in the word the last one started in: take it from there
		// before nextLive's search.
		var at uintptr
		if g := (off - m.heapBase) >> 3; int(g>>6) == w {
			if rest := word &^ (uint64(1)<<(g&63) - 1); rest != 0 {
				at = m.heapBase + uintptr(w<<6+bits.TrailingZeros64(rest))<<3
			}
		}
		if at == 0 {
			at = m.nextLive(off, hi)
			w = int((at - m.heapBase) >> 3 >> 6)
			if w < len(m.markBits) {
				word = m.markBits[w] | m.pinBits[w]
			}
		}
		if at >= hi {
			break
		}
		h := m.cellAt(at)
		size := uintptr(h.Size)
		if size < cellHeaderSize || size&7 != 0 || at+size > hi {
			panic("mem: Sweep found a mark or pin bit that does not start a cell (a non-cell ref was marked)")
		}
		off = at + size // a live cell's interior bits (none, for a correct marker) are skipped with it
		if h.Tag == TagFree {
			// A free cell a stale ref marked: it stays free, inside the gap (as the header walk did). A
			// generational memory keeps marks, and the cell taken from that block would be born old.
			if m.generational {
				m.clearMark(Ref(at))
			}
			continue
		}
		if young {
			h.GCFlags &^= FlagOld
		}
		m.freeRun(runStart, at-m.prefix)
		runStart = off
	}
	m.freeRun(runStart, hi)
}

// youngAgain reports whether a sweep's survivors past the sealed prefix lose FlagOld: the marks of an
// incremental mark set it (markOld), and outside generational mode no such cell is old.
func (m *Memory) youngAgain() bool { return m.marking && !m.generational }

// finishSweep is the part of a sweep after the free runs are rebuilt: the bitmap reset, the LAB
// install, and the pacing decision.
func (m *Memory) finishSweep(liveBefore uintptr, minor bool) {
	// A generational memory keeps the marks: they are what is old.
	if !m.generational {
		m.clearMarkWords()
	}
	// Make a reclaimed block the allocation buffer at once (the one a refill would take), so inline
	// allocation resumes in freed memory instead of growing the frontier toward the cap first.
	if sz, ref, ok := m.takeLABBlock(0); ok {
		m.installLAB(ref, sz)
	}
	// Snapshot the bump pointer: lowered-tier inline bump allocations move HdrHeapNext without
	// ticking allocsSinceSweep, so AllocsSinceSweep also reports the pointer having moved.
	m.heapNextAtSweep = m.heapNext()
	m.setTrigger(liveBefore, m.liveHeap(), minor)
	m.closeReserve()
	m.fillLABBatch()
	m.publishLimit(m.bufferEnd()) // pace the inline allocators to the trigger just set
	m.syncGCAttention()
}

// clearMarkWords resets the mark bitmap for the next cycle: only the words a mark can have set,
// [heapBase, markHi), so a young collection does not pay for the arena's high-water mark.
func (m *Memory) clearMarkWords() {
	if hi := m.markWords(m.markHi); hi > 0 {
		for s, sum := range m.markSum[:min((hi+63)>>6, len(m.markSum))] {
			for sum != 0 {
				m.markBits[s<<6+bits.TrailingZeros64(sum)] = 0
				sum &= sum - 1
			}
			m.markSum[s] = 0
		}
	}
}

// setTrigger records the collection that began with liveBefore and left liveAfter live
// (endCollection) and sets the next one's trigger from it.
func (m *Memory) setTrigger(liveBefore, liveAfter uintptr, minor bool) {
	// Pacing. A fixed watermark polled at every instruction would, once the live set passes it with
	// nothing reclaimable, run a full mark-sweep per instruction (O(cap^2) to reach ErrOutOfMemory).
	// So a FUTILE collection buys headroom: the next pressure-triggered collect waits until the heap
	// has grown by cap/16 beyond what this sweep left live.
	//
	// The back-off keys on futility, not on how much is live: the VM collects-and-retries only a
	// kernel's request for room, never a failed Alloc (mem is JS-agnostic and cannot find the roots),
	// so the watermark doubles as the safety net. A large live set that still churns keeps collecting; only a sweep that reclaimed
	// almost nothing, where collecting again cannot help, backs off.
	freed := uintptr(0)
	if liveBefore > liveAfter {
		freed = liveBefore - liveAfter
	}
	// A collection that ends an incremental mark frees nothing the program allocated while it marked,
	// which was born marked, so it is futile by the heap the mark began with: by liveBefore a
	// collection that freed what was garbage when the mark began looked futile once the program had
	// allocated an eighth more, and the back-off left the old generation to grow by cap/16.
	basis := liveBefore
	if !minor {
		if m.markBegan != 0 {
			basis = min(basis, m.markBegan)
		}
		m.markBegan = 0
	}
	// The next collection comes when the heap controller says (heapcontrol.go): liveAfter grown by a
	// factor of the collector's and the mutator's measured speeds, at least youngBudget past it, not
	// when the arena is 3/4 full, so allocation reuses a warm region instead of walking cold memory.
	m.endCollection(liveBefore, liveAfter, minor)
	m.flushReleases()
	next := m.nextLimit(liveAfter)
	if minor {
		next = liveAfter + m.youngRoom()
	}
	// What the trigger lets the program allocate must also fit in the room a cell bigger than the small
	// classes can be allocated from (the small free blocks take only small cells): a fragmented heap
	// whose large blocks and frontier run out first fails such an allocation before its live bytes reach
	// the trigger, and nothing collects and retries it. A Next.js server's arena died that way, 166 MB
	// free in small blocks, no large block, the frontier at the cap.
	next = min(next, liveAfter+m.room()*7/8)
	m.gcNextAt = min(m.gcHiWater, next)
	// A futile collection (it reclaimed under 1/8 of what was in use) still buys cap/16 of headroom,
	// so a retained allocation loop reaches ErrOutOfMemory promptly.
	if !minor && freed*8 < basis {
		m.gcNextAt = max(m.gcNextAt, liveAfter+m.cap/16)
	}
	if m.generational {
		m.pace(liveAfter, minor)
	}
	m.paceMarking(liveAfter)
	// Past its own trigger (a full heap), the collection that would pace to it cannot do better.
	m.unpaced = m.prefix == 0 && liveAfter >= m.gcNextAt
}

// youngBudget is the least allocation volume between collections (heapcontrol.go's nextLimit), as
// V8's kMinimumAllocationLimitGrowingStep, and the young budget a minor collection paces by until
// adaptYoung grows it.
var youngBudget uintptr = 8 << 20

// youngPinned keeps the young budget at youngBudget (SetYoungBudgetForTest).
var youngPinned bool

// SetYoungBudgetForTest pins the young budget at b, which adaptYoung then leaves; it returns the
// restore func.
func SetYoungBudgetForTest(b uintptr) (restore func()) {
	old, oldPinned := youngBudget, youngPinned
	youngBudget, youngPinned = b, true
	return func() { youngBudget, youngPinned = old, oldPinned }
}
