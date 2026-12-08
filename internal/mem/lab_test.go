package mem

import "testing"

// The interior allocation buffer: after a collection frees a run below a live cell, that run becomes
// the bump region the inline allocators share (HdrHeapNext/HdrHeapLimit), instead of a free-list
// block only Go can reach.

// labFixture fills the heap with n 64-byte cells, marks only the last one live, and sweeps: every
// other cell coalesces into one free run BELOW a survivor, so the frontier cannot shrink over it.
func labFixture(t *testing.T, n int) (m *Memory, survivor Ref, runStart uintptr) {
	t.Helper()
	m = New(1<<22, 1<<12)
	runStart = m.heapNext()
	for i := range n {
		ref, err := m.Alloc(1, 56)
		if err != nil {
			t.Fatal(err)
		}
		if i == n-1 {
			survivor = ref
		}
	}
	m.Mark(survivor)
	m.Sweep()
	return m, survivor, runStart
}

// freeListBytes sums every block on the free-list.
func freeListBytes(m *Memory) uintptr {
	var n uintptr
	for g, lst := range m.free {
		n += uintptr(g<<3) * uintptr(len(lst))
	}
	for _, lst := range m.freeLarge {
		for _, b := range lst {
			n += uintptr(b.size)
		}
	}
	for g := FreeArenaMin; g <= FreeArenaMax; g++ {
		if h := m.arenaHead(g); h != 0 {
			for ref := *m.u32At(h); ref != 0; ref = *m.u32At(uintptr(ref) + FreeLinkOff) {
				n += uintptr(g << 3)
			}
		}
	}
	return n
}

func TestLABSweepInstallsTheFreedRun(t *testing.T) {
	m, survivor, runStart := labFixture(t, 200) // 199 dead cells = 12736 B, a freeLarge block
	top := uintptr(survivor) + 64
	if m.labEnd() == 0 {
		t.Fatal("Sweep left the tail as the buffer with a 12 KB free run below the frontier")
	}
	if got, want := m.heapNext(), runStart; got != want {
		t.Fatalf("HdrHeapNext = %d, want the run's start %d", got, want)
	}
	if got, want := uintptr(*m.hdrU64(HdrHeapLimit)), uintptr(survivor); got != want {
		t.Fatalf("HdrHeapLimit = %d, want the run's end %d (the survivor)", got, want)
	}
	if m.frontier() != top || m.top != top {
		t.Fatalf("frontier = %d, top = %d, want %d", m.frontier(), m.top, top)
	}
	if got := m.Used() - m.StackUsed(); got != 64 {
		t.Fatalf("live heap = %d, want 64 (the survivor): the buffer's free bytes must not count", got)
	}
	if m.freeBytes != 0 || freeListBytes(m) != 0 {
		t.Fatalf("freeBytes %d / list %d, want 0: the run is the buffer, not a free block", m.freeBytes, freeListBytes(m))
	}

	// Go's alloc bumps inside the buffer, at the run's start, and the live count rises by the cell.
	ref, err := m.Alloc(2, 24)
	if err != nil {
		t.Fatal(err)
	}
	if uintptr(ref) != runStart || m.heapNext() != runStart+32 {
		t.Fatalf("Alloc = %d (next %d), want %d (next %d)", ref, m.heapNext(), runStart, runStart+32)
	}
	if got := m.Used() - m.StackUsed(); got != 96 {
		t.Fatalf("live heap = %d, want 96", got)
	}
}

func TestLABInlineBumpIsAHeapCell(t *testing.T) {
	m, survivor, runStart := labFixture(t, 200)
	// What the lowered tiers do: read next/limit, write one header word, advance HdrHeapNext.
	next := uintptr(*m.hdrU64(HdrHeapNext))
	if next+48 > uintptr(*m.hdrU64(HdrHeapLimit)) {
		t.Fatal("no room in the buffer")
	}
	*m.cellAt(next) = CellHeader{Tag: 3, Size: 48}
	*m.hdrU64(HdrHeapNext) = uint64(next + 48)
	if m.AllocsSinceSweep() == 0 {
		t.Fatal("an inline bump in the interior buffer is invisible to AllocsSinceSweep")
	}

	// A heap walk sees exactly: the inline cell, the sealed remainder, the survivor.
	var seen []CellHeader
	var refs []Ref
	m.Walk(func(ref Ref, h *CellHeader) bool {
		seen, refs = append(seen, *h), append(refs, ref)
		return true
	})
	if m.labEnd() != 0 {
		t.Fatal("Walk did not retire the buffer")
	}
	if len(seen) != 3 || refs[0] != Ref(runStart) || seen[0].Tag != 3 || seen[1].Tag != TagFree ||
		uintptr(refs[1])+uintptr(seen[1].Size) != uintptr(survivor) || refs[2] != survivor {
		t.Fatalf("walk = %v at %v; want [inline cell @%d, free remainder, survivor @%d]", seen, refs, runStart, survivor)
	}
	if m.heapNext() != uintptr(survivor)+64 || uintptr(*m.hdrU64(HdrHeapLimit)) != uintptr(len(m.mem)) {
		t.Fatalf("retired buffer: next %d limit %d, want the frontier %d and len(mem) %d",
			m.heapNext(), *m.hdrU64(HdrHeapLimit), uintptr(survivor)+64, len(m.mem))
	}
	if m.freeBytes != freeListBytes(m) {
		t.Fatalf("freeBytes %d != free-list total %d", m.freeBytes, freeListBytes(m))
	}

	// Marked, the inline cell survives the next collection; unmarked, it is reclaimed with the run.
	m.Mark(Ref(runStart))
	m.Mark(survivor)
	m.Sweep()
	if m.Cell(Ref(runStart)).Tag != 3 {
		t.Fatal("a marked inline-born cell in the buffer was swept")
	}
	m.Mark(survivor)
	m.Sweep()
	if got := m.Used() - m.StackUsed(); got != 64 {
		t.Fatalf("live heap = %d after the inline cell died, want 64", got)
	}
}

// A Sweep that starts with the buffer interior must still walk (and so reclaim) the WHOLE heap, up
// to the frontier, not stop at HdrHeapNext.
func TestLABSweepWalksPastTheBuffer(t *testing.T) {
	m, survivor, _ := labFixture(t, 200)
	if m.labEnd() == 0 {
		t.Fatal("no interior buffer")
	}
	if _, err := m.Alloc(1, 56); err != nil { // one live-but-unmarked cell inside the buffer
		t.Fatal(err)
	}
	m.Sweep() // nothing marked: the survivor above the buffer dies too
	if got := m.Used() - m.StackUsed(); got != 0 {
		t.Fatalf("live heap after an all-dead Sweep = %d, want 0 (survivor at %d not reached)", got, survivor)
	}
	if m.freeBytes != freeListBytes(m) {
		t.Fatalf("freeBytes %d != free-list total %d", m.freeBytes, freeListBytes(m))
	}
}

func TestLABGrowKeepsTheBufferLimit(t *testing.T) {
	m, survivor, _ := labFixture(t, 200)
	limit := *m.hdrU64(HdrHeapLimit)
	// Larger than any free block: bumps the frontier (retiring the buffer) and grows the backing.
	if _, err := m.Alloc(1, 3*pageSize); err != nil {
		t.Fatal(err)
	}
	if m.labEnd() != 0 {
		// The retired buffer's run is back on the free-list; the tail is the buffer.
		t.Fatal("a frontier bump left the buffer interior")
	}
	if got := uintptr(*m.hdrU64(HdrHeapLimit)); got != uintptr(len(m.mem)) {
		t.Fatalf("tail buffer limit = %d, want len(mem) %d", got, len(m.mem))
	}
	// The next small alloc refills the buffer from that run, and a grow under it keeps the run's end.
	if _, err := m.Alloc(1, 56); err != nil {
		t.Fatal(err)
	}
	if m.labEnd() == 0 || *m.hdrU64(HdrHeapLimit) != limit {
		t.Fatalf("refill: labEnd %d limit %d, want the run ending at the survivor %d", m.labEnd(), *m.hdrU64(HdrHeapLimit), survivor)
	}
	m.grow(uintptr(len(m.mem)) * 2)
	if *m.hdrU64(HdrHeapLimit) != limit {
		t.Fatalf("grow overwrote an interior buffer's limit: %d, want %d", *m.hdrU64(HdrHeapLimit), limit)
	}
}

// TestTailAllocLeavesRoom: Go's alloc at the tail leaves at least labMin bytes before the backing's
// end, so an inline allocator that missed there, asking for room for a larger cell than Go then makes,
// does not miss again on the next one.
func TestTailAllocLeavesRoom(t *testing.T) {
	m := New(1<<22, 1<<12)
	start := len(m.mem)
	for len(m.mem) < 8*start {
		if _, err := m.Alloc(1, 56); err != nil {
			t.Fatal(err)
		}
		if left := uintptr(len(m.mem)) - m.heapNext(); left < labMin {
			t.Fatalf("%d bytes left past the cursor in a backing of %d, want at least %d", left, len(m.mem), labMin)
		}
	}
}

func TestLABTenureRetiresTheBuffer(t *testing.T) {
	m, survivor, _ := labFixture(t, 200)
	m.Tenure()
	if m.labEnd() != 0 || m.tenureBase != uintptr(survivor)+64 || m.heapNext() != m.tenureBase {
		t.Fatalf("Tenure: labEnd %d tenureBase %d next %d, want the frontier %d", m.labEnd(), m.tenureBase, m.heapNext(), uintptr(survivor)+64)
	}
	ref, err := m.Alloc(1, 8)
	if err != nil {
		t.Fatal(err)
	}
	if m.IsTenured(ref) {
		t.Fatal("a post-Tenure allocation reads as tenured: the free run below the frontier was reused")
	}
}

// Exhausting the buffer with nothing else free and the frontier at the cap is ErrOutOfMemory, and it
// leaves the buffer as it was.
func TestLABOutOfMemoryLeavesStateUnchanged(t *testing.T) {
	m := New(1<<16+4096, 1<<12) // one page of heap and change
	var refs []Ref
	for {
		ref, err := m.Alloc(1, 56)
		if err != nil {
			break
		}
		refs = append(refs, ref)
	}
	// Free a >= labMin run in the middle and keep everything else.
	for i, r := range refs {
		if i < 20 || i >= 40 {
			m.Mark(r)
		}
	}
	m.Sweep()
	if m.labEnd() == 0 {
		// 20 cells = 1280 B is a small-class block; the sweep only installs from the >4 KB tail.
		if _, err := m.Alloc(1, 56); err != nil {
			t.Fatal(err)
		}
	}
	if m.labEnd() == 0 {
		t.Fatal("no interior buffer after freeing a 1280 B run")
	}
	for m.heapNext()+64 <= m.labEnd() {
		if _, err := m.Alloc(1, 56); err != nil {
			t.Fatal(err)
		}
	}
	next, end, top, fb := m.heapNext(), m.labEnd(), m.top, m.freeBytes
	if _, err := m.Alloc(1, 56); err != ErrOutOfMemory {
		t.Fatalf("Alloc past a full heap = %v, want ErrOutOfMemory", err)
	}
	if m.heapNext() != next || m.labEnd() != end || m.top != top || m.freeBytes != fb {
		t.Fatal("a failed Alloc changed the buffer")
	}
}

// Holes of half a KiB between live cells are taken as the buffer before a larger block, as every
// refill takes the smallest block that fits, rather than staying free while a block of 1 KiB or more
// is left.
func TestLABRefillsFromHalfKiBHoles(t *testing.T) {
	m := New(1<<22, 1<<12)
	const holes, perHole = 8, 9 // 9 cells of 64 B: a 576 B hole
	var live []Ref
	alloc := func() Ref {
		ref, err := m.Alloc(1, 56)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	for range holes {
		for range perHole {
			alloc()
		}
		live = append(live, alloc())
	}
	big := alloc()
	for range 127 {
		alloc()
	}
	live = append(live, alloc())
	for _, r := range live {
		m.Mark(r)
	}
	m.Sweep()
	for i := range holes * perHole {
		if r := alloc(); r >= big {
			t.Fatalf("cell %d went to the 8 KiB block at %d, not a 576 B hole below it", i, r)
		}
	}
}
