package mem

import (
	"testing"
	"unsafe"
)

// ── helpers ──────────────────────────────────────────────────────────────────

func newMem(cap, stack int) *Memory { return New(cap, stack) }

// mustAlloc panics if Alloc returns an error.
func mustAlloc(t *testing.T, m *Memory, tag uint8, bodyBytes uint32) Ref {
	t.Helper()
	ref, err := m.Alloc(tag, bodyBytes)
	if err != nil {
		t.Fatalf("Alloc(tag=%d, body=%d): unexpected error: %v", tag, bodyBytes, err)
	}
	return ref
}

// mustPush panics if PushFrame returns an error.
func mustPush(t *testing.T, m *Memory, slots uint32) Ref {
	t.Helper()
	ref, err := m.PushFrame(slots)
	if err != nil {
		t.Fatalf("PushFrame(%d): unexpected error: %v", slots, err)
	}
	return ref
}

// ── Layout / construction ─────────────────────────────────────────────────────

func TestCellHeaderSize(t *testing.T) {
	if got := unsafe.Sizeof(CellHeader{}); got != cellHeaderSize {
		t.Fatalf("CellHeader size = %d, want %d", got, cellHeaderSize)
	}
}

func TestNewPanicsOnBadArgs(t *testing.T) {
	cases := []struct {
		cap, stack int
	}{
		{0, 0},
		{-1, 0},
		{100, -1},
		{10, 100}, // stack > cap
	}
	for _, c := range cases {
		func() {
			defer func() {
				if r := recover(); r == nil {
					t.Errorf("New(%d,%d): expected panic, got none", c.cap, c.stack)
				}
			}()
			New(c.cap, c.stack)
		}()
	}
}

func TestNewZeroStack(t *testing.T) {
	m := New(1<<20, 0)
	if m.heapBase != nullZone {
		t.Fatalf("heapBase = %d, want %d", m.heapBase, nullZone)
	}
	if m.StackUsed() != 0 {
		t.Fatalf("StackUsed non-zero on fresh Memory")
	}
}

// ── Alloc / Free ──────────────────────────────────────────────────────────────

func TestAllocReturnsNonNullRef(t *testing.T) {
	m := New(1<<20, 0)
	ref := mustAlloc(t, m, 1, 16)
	if ref == 0 {
		t.Fatal("Alloc returned null Ref")
	}
	if ref < nullZone {
		t.Fatalf("Alloc returned Ref %d inside null zone", ref)
	}
}

func TestAllocBodyZeroed(t *testing.T) {
	m := New(1<<20, 0)
	ref := mustAlloc(t, m, 1, 32)
	for i := range m.Body(ref) {
		if m.Body(ref)[i] != 0 {
			t.Fatalf("body byte %d != 0", i)
		}
	}
}

func TestAllocBodyLength(t *testing.T) {
	m := New(1<<20, 0)
	ref := mustAlloc(t, m, 1, 24)
	body := m.Body(ref)
	if len(body) < 24 {
		t.Fatalf("body len = %d, want >= 24", len(body))
	}
}

func TestAllocDistinctRefs(t *testing.T) {
	m := New(1<<20, 0)
	seen := map[Ref]bool{}
	for i := range 100 {
		ref := mustAlloc(t, m, 1, 16)
		if seen[ref] {
			t.Fatalf("duplicate Ref %d at iteration %d", ref, i)
		}
		seen[ref] = true
	}
}

func TestAllocOOMAtCap(t *testing.T) {
	const cap = 4096
	m := New(cap, 0)

	var lastErr error
	for {
		_, err := m.Alloc(1, 8)
		if err != nil {
			lastErr = err
			break
		}
	}
	if lastErr != ErrOutOfMemory {
		t.Fatalf("expected ErrOutOfMemory, got %v", lastErr)
	}
}

func TestAllocOOMDoesNotMutate(t *testing.T) {
	const cap = nullZone + cellHeaderSize + 8 // room for exactly one 8-byte-body cell
	m := New(cap, 0)

	ref1, err := m.Alloc(1, 8)
	if err != nil {
		t.Fatalf("first Alloc: %v", err)
	}
	usedBefore := m.Used()

	// Second Alloc should fail.
	ref2, err := m.Alloc(1, 8)
	if err != ErrOutOfMemory {
		t.Fatalf("expected ErrOutOfMemory, got ref=%d err=%v", ref2, err)
	}
	// Memory must be unchanged.
	if m.Used() != usedBefore {
		t.Fatalf("Used() changed after failed Alloc: %d → %d", usedBefore, m.Used())
	}
	_ = ref1
}

func TestFreeListReuse(t *testing.T) {
	m := New(1<<20, 0)
	ref1 := mustAlloc(t, m, 1, 16)
	m.Free(ref1)

	ref2 := mustAlloc(t, m, 2, 16)
	if ref2 != ref1 {
		t.Fatalf("expected reuse of freed ref %d, got %d", ref1, ref2)
	}
	if m.Cell(ref2).Tag != 2 {
		t.Fatalf("reused cell tag = %d, want 2", m.Cell(ref2).Tag)
	}
}

func TestFreeListBodyZeroedOnReuse(t *testing.T) {
	m := New(1<<20, 0)
	ref := mustAlloc(t, m, 1, 24)
	// Write non-zero bytes into the body.
	for i := range m.Body(ref) {
		m.Body(ref)[i] = 0xff
	}
	m.Free(ref)

	ref2 := mustAlloc(t, m, 1, 24)
	if ref2 != ref {
		t.Skip("free-list reuse did not happen; test inconclusive")
	}
	for i, b := range m.Body(ref2) {
		if b != 0 {
			t.Fatalf("reused body byte %d = %d, want 0", i, b)
		}
	}
}

func TestFreeTagSet(t *testing.T) {
	m := New(1<<20, 0)
	ref := mustAlloc(t, m, 7, 8)
	m.Free(ref)
	if m.Cell(ref).Tag != TagFree {
		t.Fatalf("freed cell Tag = %d, want TagFree(%d)", m.Cell(ref).Tag, TagFree)
	}
}

// ── Best-fit allocation and splitting ────────────────────────────────────────

func TestAllocBestFitLargerBlock(t *testing.T) {
	// Alloc a 32-byte-body cell, free it, then alloc a 16-byte-body cell.
	// The allocator must reuse the larger freed block (split it) rather than bumping.
	m := New(1<<20, 0)
	nextBefore := m.frontier()
	big := mustAlloc(t, m, 1, 32)
	m.Free(big)

	small := mustAlloc(t, m, 2, 16)
	if m.frontier() != nextBefore+align8(cellHeaderSize+32) {
		// the frontier advanced only for the original big alloc; small must come from the free block
		t.Fatalf("small alloc bumped the frontier unexpectedly")
	}
	if small != big {
		// The split takes the front of the freed block.
		t.Fatalf("best-fit did not return the front of the freed block: got %d want %d", small, big)
	}
}

func TestAllocSplitReturnRemainder(t *testing.T) {
	// After a small alloc from a larger free block, the remainder must serve a
	// subsequent alloc of the remainder's body size without growing the heap.
	m := New(1<<20, 0)
	big := mustAlloc(t, m, 1, 64) // total = 8+64 = 72 bytes
	m.Free(big)

	first := mustAlloc(t, m, 2, 8) // total = 16 bytes; remainder = 56 bytes
	_ = first

	// Now alloc 48-byte body → total = 56 bytes → should come from the remainder.
	heapBefore := m.frontier()
	second := mustAlloc(t, m, 3, 48)
	if m.frontier() != heapBefore {
		t.Fatalf("second alloc bumped the frontier; remainder not reused (second=%d)", second)
	}
}

func TestAllocNoBumpWhenFreeListSuffices(t *testing.T) {
	// Alloc many small dead cells followed by a marked anchor.
	// Sweep coalesces the dead cells into a non-trailing free block (the anchor
	// prevents heapNext shrinking past the dead region).
	// The subsequent large alloc must come from the free-list, not by bumping.
	const n = 4
	const bodyEach = 8 // each dead cell = 16 bytes total
	m := New(1<<20, 0)

	for range n {
		mustAlloc(t, m, 1, bodyEach) // dead (not marked)
	}
	anchor := mustAlloc(t, m, 2, 0) // live anchor — prevents trailing shrink
	m.Mark(anchor)
	m.Sweep()

	hnAfterSweep := m.frontier()
	// The coalesced dead block is n*16 = 64 bytes. Alloc something that fits it.
	big := mustAlloc(t, m, 3, uint32(n*bodyEach+(n-1)*cellHeaderSize))
	_ = big
	if m.frontier() != hnAfterSweep {
		t.Fatalf("alloc bumped the frontier after Sweep: %d → %d", hnAfterSweep, m.frontier())
	}
}

// ── Sweep coalescing and heapNext shrinking ───────────────────────────────────

func TestSweepCoalesces(t *testing.T) {
	// Alloc several adjacent cells; sweep them (none marked).
	// Resulting free-list must contain a single block larger than any individual cell.
	m := New(1<<20, 0)
	const n = 4
	for range n {
		mustAlloc(t, m, 1, 8)
	}
	hnBefore := m.heapNext()
	m.Sweep()

	if m.heapNext() != m.heapBase {
		// All cells freed → trailing run → heapNext should have shrunk to heapBase.
		t.Fatalf("heapNext after sweeping all cells = %d, want %d (heapBase)", m.heapNext(), m.heapBase)
	}
	_ = hnBefore
}

func TestSweepShrinksHeapNext(t *testing.T) {
	// Alloc a cell and a guard (marked), then alloc more cells after the guard.
	// Sweep with only the guard marked → trailing cells freed → heapNext shrinks.
	m := New(1<<20, 0)
	guard := mustAlloc(t, m, 1, 8)
	for range 4 {
		mustAlloc(t, m, 2, 8) // these are dead (not marked)
	}
	hnWithTrailing := m.heapNext()

	m.Mark(guard)
	m.Sweep()

	if m.heapNext() >= hnWithTrailing {
		t.Fatalf("heapNext did not shrink after sweeping trailing cells: %d", m.heapNext())
	}
	// The guard must still be live.
	if m.Cell(guard).Tag == TagFree {
		t.Fatal("marked guard was swept")
	}
}

func TestSweepCoalescesNonTrailing(t *testing.T) {
	// Alloc dead, live, dead, live, dead, then a marked anchor.
	// The anchor keeps all dead cells non-trailing so they enter the free-list.
	m := New(1<<20, 0)
	d1 := mustAlloc(t, m, 1, 8)
	l1 := mustAlloc(t, m, 2, 8)
	d2 := mustAlloc(t, m, 3, 8)
	l2 := mustAlloc(t, m, 4, 8)
	d3 := mustAlloc(t, m, 5, 8)
	anchor := mustAlloc(t, m, 6, 8)

	m.Mark(l1)
	m.Mark(l2)
	m.Mark(anchor)
	m.Sweep()

	// d1, d2, d3 must be TagFree (all non-trailing because anchor follows d3).
	for _, ref := range []Ref{d1, d2, d3} {
		if m.Cell(ref).Tag != TagFree {
			t.Errorf("dead cell %d not freed", ref)
		}
	}
	// l1, l2, anchor must still be alive.
	for _, ref := range []Ref{l1, l2, anchor} {
		if m.Cell(ref).Tag == TagFree {
			t.Errorf("marked cell %d was swept", ref)
		}
	}
	if len(m.free) == 0 {
		t.Fatal("free-list empty after sweep; expected non-trailing dead cells")
	}
}

func TestSweepRebuildsFreeList(t *testing.T) {
	// After Sweep, the free-list must reflect the coalesced state, not stale entries.
	m := New(1<<20, 0)
	a := mustAlloc(t, m, 1, 8)
	b := mustAlloc(t, m, 1, 8)
	_ = b

	// Manually add 'a' to the free-list (simulating a pre-sweep Free call).
	m.Free(a)
	freeBytesBefore := m.freeBytes

	// Now Sweep rebuilds the free-list from scratch. Both a (TagFree) and b (dead,
	// adjacent to a) should be coalesced.
	m.Sweep()

	// freeBytes after sweep may differ from before (coalesced, not two entries).
	_ = freeBytesBefore
	if len(m.free) == 0 && m.heapNext() != m.heapBase {
		t.Fatal("free-list empty but heapNext not at heapBase after sweeping all")
	}
}

// ── Walk ──────────────────────────────────────────────────────────────────────

func TestWalkVisitsAll(t *testing.T) {
	m := New(1<<20, 0)
	refs := make([]Ref, 5)
	for i := range refs {
		refs[i] = mustAlloc(t, m, uint8(i+1), 8)
	}

	visited := map[Ref]bool{}
	m.Walk(func(ref Ref, h *CellHeader) bool {
		visited[ref] = true
		return true
	})
	for _, ref := range refs {
		if !visited[ref] {
			t.Fatalf("Walk did not visit ref %d", ref)
		}
	}
}

func TestWalkIncludesFreeHoles(t *testing.T) {
	m := New(1<<20, 0)
	ref1 := mustAlloc(t, m, 1, 8)
	mustAlloc(t, m, 2, 8)
	m.Free(ref1)

	freeCount := 0
	m.Walk(func(ref Ref, h *CellHeader) bool {
		if h.Tag == TagFree {
			freeCount++
		}
		return true
	})
	if freeCount == 0 {
		t.Fatal("Walk did not visit any TagFree cells after Free")
	}
}

func TestWalkEarlyStop(t *testing.T) {
	m := New(1<<20, 0)
	for range 10 {
		mustAlloc(t, m, 1, 8)
	}
	count := 0
	m.Walk(func(ref Ref, h *CellHeader) bool {
		count++
		return count < 3
	})
	if count != 3 {
		t.Fatalf("Walk visited %d cells after early stop, want 3", count)
	}
}

// ── Grow preserves refs ───────────────────────────────────────────────────────

func TestGrowClampsToCapp(t *testing.T) {
	// Cap = 3 pages. Initial backing = 1 page. First grow → 2 pages (fits).
	// Second grow → would double to 4 pages > cap → must clamp to cap.
	// Verify all allocations succeed and no panic occurs.
	const cap = 3 * pageSize
	m := New(cap, 0)
	for m.heapNext() < uintptr(2*pageSize) {
		mustAlloc(t, m, 1, 64)
	}
	// This alloc forces the second grow, triggering the cap clamp.
	mustAlloc(t, m, 1, 64)
	if uintptr(len(m.mem)) > uintptr(cap) {
		t.Fatalf("backing exceeded cap: len=%d cap=%d", len(m.mem), cap)
	}
}

func TestGrowPreservesRefs(t *testing.T) {
	// Use a cap larger than one page to force at least one grow.
	m := New(4<<20, 0)

	const sentinel = uint64(0xdeadbeefcafebabe)
	type entry struct {
		ref  Ref
		want uint64
	}
	var entries []entry

	// Allocate until we have gone past the initial backing (pageSize = 64KiB).
	for m.Used() < uintptr(pageSize)*2 {
		ref := mustAlloc(t, m, 1, 8)
		v := sentinel ^ uint64(ref)
		m.WriteUint64(Ref(int(ref)+cellHeaderSize), v)
		entries = append(entries, entry{ref, v})
	}

	for _, e := range entries {
		got := m.ReadUint64(Ref(int(e.ref) + cellHeaderSize))
		if got != e.want {
			t.Fatalf("ref %d: value after grow = %x, want %x", e.ref, got, e.want)
		}
	}
}

// ── Used / Cap ────────────────────────────────────────────────────────────────

func TestUsedAccountsForAlloc(t *testing.T) {
	m := New(1<<20, 0)
	before := m.Used()
	mustAlloc(t, m, 1, 24)
	after := m.Used()
	if after <= before {
		t.Fatalf("Used() did not increase after Alloc: %d → %d", before, after)
	}
}

func TestUsedDecreasesAfterSweep(t *testing.T) {
	m := New(1<<20, 0)
	ref := mustAlloc(t, m, 1, 24)
	usedAfterAlloc := m.Used()

	// Do NOT mark ref; sweep will free it.
	m.Sweep()
	if m.Used() >= usedAfterAlloc {
		t.Fatalf("Used() did not decrease after sweeping unmarked cell: %d → %d",
			usedAfterAlloc, m.Used())
	}
	_ = ref
}

func TestCapReturnsHardCeiling(t *testing.T) {
	const cap = 1 << 20
	m := New(cap, 0)
	if m.Cap() != cap {
		t.Fatalf("Cap() = %d, want %d", m.Cap(), cap)
	}
}

// ── Mark / Sweep ─────────────────────────────────────────────────────────────

func TestSweepReclaimsUnmarked(t *testing.T) {
	// dead before live so dead is non-trailing; Sweep must add it to the free-list.
	m := New(1<<20, 0)
	dead := mustAlloc(t, m, 2, 8)
	live := mustAlloc(t, m, 1, 8)

	m.Mark(live)
	m.Sweep()

	if m.Cell(live).Tag == TagFree {
		t.Fatal("marked cell was swept (should survive)")
	}
	if m.Cell(dead).Tag != TagFree {
		t.Fatal("unmarked cell was not swept")
	}
}

func TestSweepPinnedSurvives(t *testing.T) {
	m := New(1<<20, 0)
	ref := mustAlloc(t, m, 1, 8)
	m.Pin(ref)

	m.Sweep() // not marked, but pinned

	if m.Cell(ref).Tag == TagFree {
		t.Fatal("pinned cell was swept")
	}
}

func TestSweepClearsMark(t *testing.T) {
	m := New(1<<20, 0)
	ref := mustAlloc(t, m, 1, 8)
	m.Mark(ref)
	m.Sweep()

	if m.IsMarked(ref) {
		t.Fatal("mark not cleared by Sweep on survivor")
	}
}

func TestMarkSweepCycle(t *testing.T) {
	// n=21 so refs[20] (even, marked) is the last cell, making all odd dead cells
	// non-trailing → each gets TagFree in the free-list rather than heapNext shrink.
	m := New(1<<20, 0)
	const n = 21
	refs := make([]Ref, n)
	for i := range refs {
		refs[i] = mustAlloc(t, m, uint8(i+1), 16)
	}

	// Mark only even-indexed refs.
	for i, ref := range refs {
		if i%2 == 0 {
			m.Mark(ref)
		}
	}
	m.Sweep()

	for i, ref := range refs {
		h := m.Cell(ref)
		if i%2 == 0 {
			if h.Tag == TagFree {
				t.Errorf("ref[%d] (marked) was swept", i)
			}
			if m.IsMarked(ref) {
				t.Errorf("ref[%d] still marked after Sweep", i)
			}
		} else {
			if h.Tag != TagFree {
				t.Errorf("ref[%d] (unmarked) was not swept", i)
			}
		}
	}
}

func TestMarkIdempotent(t *testing.T) {
	m := New(1<<20, 0)
	ref := mustAlloc(t, m, 1, 8)
	m.Mark(ref)
	m.Mark(ref)
	if !m.IsMarked(ref) {
		t.Fatal("not marked after double Mark")
	}
}

// ── Stack region ──────────────────────────────────────────────────────────────

func TestPushPopBalance(t *testing.T) {
	m := New(1<<20, 1<<16)
	const depth = 50
	frames := make([]Ref, depth)
	for i := range frames {
		frames[i] = mustPush(t, m, 4)
	}
	for i := depth - 1; i >= 0; i-- {
		m.PopFrame(frames[i])
	}
	if m.StackUsed() != 0 {
		t.Fatalf("StackUsed() = %d after balanced push/pop, want 0", m.StackUsed())
	}
}

func TestPushFrameWindowZeroed(t *testing.T) {
	m := New(1<<20, 1<<16)
	ref := mustPush(t, m, 8)
	for i := range m.Window(ref) {
		if m.Window(ref)[i] != 0 {
			t.Fatalf("window byte %d != 0", i)
		}
	}
}

func TestPushFrameWindowLength(t *testing.T) {
	m := New(1<<20, 1<<16)
	const slots = 7
	ref := mustPush(t, m, slots)
	if got := len(m.Window(ref)); got != slots*SlotSize {
		t.Fatalf("Window len = %d, want %d", got, slots*SlotSize)
	}
}

func TestWindowReadWrite(t *testing.T) {
	m := New(1<<20, 1<<16)
	ref := mustPush(t, m, 4)
	win := m.Window(ref)
	// Write through Bytes() (simulates native code path).
	m.WriteUint64(Ref(int(ref)+frameHeaderSize), 0xabcdef1234567890)
	// Read back through Window.
	got := m.ReadUint64(Ref(int(ref) + frameHeaderSize))
	if got != 0xabcdef1234567890 {
		t.Fatalf("round-trip through window: got %x", got)
	}
	_ = win
}

func TestStackOverflow(t *testing.T) {
	const maxStack = 256
	m := New(1<<20, maxStack)

	var lastErr error
	for {
		_, err := m.PushFrame(0)
		if err != nil {
			lastErr = err
			break
		}
	}
	if lastErr != ErrStackOverflow {
		t.Fatalf("expected ErrStackOverflow, got %v", lastErr)
	}
}

func TestStackHeapNonOverlap(t *testing.T) {
	const maxStack = 1 << 16
	m := New(1<<20, maxStack)

	// Push a frame and get its window address range.
	frameRef := mustPush(t, m, 4)
	winStart := uintptr(frameRef) + frameHeaderSize
	winEnd := winStart + 4*SlotSize

	// Alloc a heap cell and check its range.
	heapRef := mustAlloc(t, m, 1, 16)
	heapStart := uintptr(heapRef)
	heapEnd := heapStart + uintptr(m.Cell(heapRef).Size)

	// Ranges must not overlap.
	if winEnd > heapStart && winStart < heapEnd {
		t.Fatalf("stack window [%d,%d) overlaps heap cell [%d,%d)",
			winStart, winEnd, heapStart, heapEnd)
	}

	// Heap Ref must be at or above heapBase.
	if uintptr(heapRef) < m.heapBase {
		t.Fatalf("heap Ref %d is below heapBase %d", heapRef, m.heapBase)
	}

	// Stack window must be below heapBase.
	if winStart >= m.heapBase {
		t.Fatalf("stack window start %d is at or above heapBase %d", winStart, m.heapBase)
	}
}

func TestPopFrameErasesAll(t *testing.T) {
	// A is the first frame; B is pushed on top. PopFrame(A) must reclaim both A and B
	// by rewinding stackSP to before A was allocated (= stackBase → StackUsed == 0).
	m := New(1<<20, 1<<16)
	frameA := mustPush(t, m, 2)
	mustPush(t, m, 2) // B on top of A

	m.PopFrame(frameA)
	if m.StackUsed() != 0 {
		t.Fatalf("StackUsed after PopFrame(A) = %d, want 0 (A+B not reclaimed)",
			m.StackUsed())
	}
}

// ── ReadUint64 / WriteUint64 / Bytes ─────────────────────────────────────────

func TestReadWriteUint64RoundTrip(t *testing.T) {
	m := New(1<<20, 0)
	ref := mustAlloc(t, m, 1, 8)
	off := Ref(int(ref) + cellHeaderSize) // first slot of the body

	const want = uint64(0xfeedface_deadbeef)
	m.WriteUint64(off, want)
	if got := m.ReadUint64(off); got != want {
		t.Fatalf("ReadUint64 = %x, want %x", got, want)
	}
}

// A register slot is two words; ReadSlot/WriteSlot round-trip both, and the word
// order matches the byte layout (word 0 at +0, word 1 at +8) the native backend
// addresses.
func TestReadWriteSlotRoundTrip(t *testing.T) {
	m := New(1<<20, 0)
	ref := mustAlloc(t, m, 1, SlotSize)
	off := Ref(int(ref) + cellHeaderSize)

	want := [2]uint64{0x1122334455667788, 0x99aabbccddeeff00}
	m.WriteSlot(off, want)
	if got := m.ReadSlot(off); got != want {
		t.Fatalf("ReadSlot = %x, want %x", got, want)
	}
	// Word 0 lives at +0, word 1 at +8 — the layout disp()/movsd rely on.
	if got := m.ReadUint64(off); got != want[0] {
		t.Fatalf("word0 = %#x, want %#x", got, want[0])
	}
	if got := m.ReadUint64(off + 8); got != want[1] {
		t.Fatalf("word1 = %#x, want %#x", got, want[1])
	}
}

func TestBytesMatchesDirectAccess(t *testing.T) {
	m := New(1<<20, 0)
	ref := mustAlloc(t, m, 1, 8)
	off := Ref(int(ref) + cellHeaderSize)

	m.WriteUint64(off, 0x1234)
	bs := m.Bytes()
	// Read the same value via the raw slice.
	var got uint64
	for i := range 8 {
		got |= uint64(bs[int(off)+i]) << (i * 8)
	}
	if got != 0x1234 {
		t.Fatalf("Bytes() slice read = %x, want 0x1234", got)
	}
}

// ── strings ──────────────────────────────────────────────────────────────────

func TestAllocStringRoundTrip(t *testing.T) {
	cases := []string{"", "x", "foobar", "héllo, wörld", string(make([]byte, 300))}
	for _, want := range cases {
		m := New(1<<20, 0)
		ref, err := m.AllocString(1, want, uint32(len(want)))
		if err != nil {
			t.Fatalf("AllocString(%q): %v", want, err)
		}
		if got := m.ReadString(ref); got != want {
			t.Fatalf("ReadString = %q, want %q", got, want)
		}
	}
}

// A capacity larger than the content reserves spare room (cap is recorded, the
// content region is sized to cap) yet ReadString returns only the live bytes.
func TestAllocStringReservesCapacity(t *testing.T) {
	m := New(1<<20, 0)
	const s = "hi"
	ref, err := m.AllocString(1, s, 256)
	if err != nil {
		t.Fatalf("AllocString: %v", err)
	}
	body := m.Body(ref)
	gotLen := uint32(body[0]) | uint32(body[1])<<8 | uint32(body[2])<<16 | uint32(body[3])<<24
	gotCap := uint32(body[4]) | uint32(body[5])<<8 | uint32(body[6])<<16 | uint32(body[7])<<24
	if gotLen != uint32(len(s)) {
		t.Fatalf("recorded len = %d, want %d", gotLen, len(s))
	}
	if gotCap != 256 {
		t.Fatalf("recorded cap = %d, want 256", gotCap)
	}
	if len(body) < stringHeaderSize+256 {
		t.Fatalf("body len = %d, want >= %d", len(body), stringHeaderSize+256)
	}
	if got := m.ReadString(ref); got != s {
		t.Fatalf("ReadString = %q, want %q", got, s)
	}
}

// A capacity smaller than the content is clamped up to len(s) so the content fits.
func TestAllocStringClampsCapacityToLen(t *testing.T) {
	m := New(1<<20, 0)
	const s = "abcdef"
	ref, err := m.AllocString(1, s, 2) // 2 < len(s)
	if err != nil {
		t.Fatalf("AllocString: %v", err)
	}
	body := m.Body(ref)
	gotCap := uint32(body[4]) | uint32(body[5])<<8 | uint32(body[6])<<16 | uint32(body[7])<<24
	if gotCap != uint32(len(s)) {
		t.Fatalf("recorded cap = %d, want %d (clamped to len)", gotCap, len(s))
	}
	if got := m.ReadString(ref); got != s {
		t.Fatalf("ReadString = %q, want %q", got, s)
	}
}

func TestAllocStringOOM(t *testing.T) {
	// Cap only large enough for the stack + a tiny heap; a big string overflows.
	m := New(nullZone+64, 0)
	if _, err := m.AllocString(1, string(make([]byte, 4096)), 4096); err == nil {
		t.Fatalf("AllocString past cap: want ErrOutOfMemory, got nil")
	}
}

// Tenure is ONE-SHOT: the lowered tiers store refs inline into post-tenure (young) cells with no
// write barrier, which is sound only while "allocated after Tenure" implies "young forever". A
// second Tenure would silently seal live user data and break that — it must panic, not proceed.
func TestTenureIsOneShot(t *testing.T) {
	m := New(1<<20, 0)
	if _, err := m.AllocString(1, "builtin-era cell", 0); err != nil {
		t.Fatalf("AllocString: %v", err)
	}
	m.Tenure()
	if !m.Tenured() {
		t.Fatalf("Tenured() = false after Tenure")
	}
	defer func() {
		if recover() == nil {
			t.Fatalf("second Tenure did not panic — re-tenuring would break the young-target barrier exemption")
		}
	}()
	m.Tenure()
}

// The heap bump pointer and inline-alloc ceiling live in the machine-visible header
// (HdrHeapNext/HdrHeapLimit) so lowered code can bump-allocate cells without exiting to Go.
// Pin the contract: New publishes both, Alloc moves the pointer through the header word,
// grow refreshes the limit, and a pointer moved by an EXTERNAL bump (what lowered code does)
// is visible to AllocsSinceSweep even though the Go counter never ticked.
func TestHeapHeaderWords(t *testing.T) {
	m := New(1<<22, 0)
	if got := m.heapNext(); uintptr(*m.hdrU64(HdrHeapNext)) != got || got != m.heapBase {
		t.Fatalf("HdrHeapNext after New = %d (accessor %d), want heapBase %d", *m.hdrU64(HdrHeapNext), got, m.heapBase)
	}
	if got := uintptr(*m.hdrU64(HdrHeapLimit)); got != uintptr(len(m.mem)) {
		t.Fatalf("HdrHeapLimit after New = %d, want len(mem) %d", got, len(m.mem))
	}

	before := m.heapNext()
	if _, err := m.Alloc(1, 32); err != nil {
		t.Fatalf("Alloc: %v", err)
	}
	if m.heapNext() != before+align8(cellHeaderSize+32) {
		t.Fatalf("Alloc did not bump the header word: %d -> %d", before, m.heapNext())
	}

	// Force a grow past the initial page: the limit word must track the new backing length.
	if _, err := m.Alloc(1, 2*pageSize); err != nil {
		t.Fatalf("Alloc(grow): %v", err)
	}
	if got := uintptr(*m.hdrU64(HdrHeapLimit)); got != uintptr(len(m.mem)) {
		t.Fatalf("HdrHeapLimit after grow = %d, want len(mem) %d", got, len(m.mem))
	}

	// Simulate a lowered-tier inline bump: write a valid cell header at heapNext and advance the
	// pointer via the header word only. AllocsSinceSweep must report it (else a collect could
	// wrongly skip), and the next Sweep must reclaim the unmarked cell and re-snapshot.
	m.Sweep() // nothing marked: everything above tenureBase is reclaimed
	if m.AllocsSinceSweep() != 0 {
		t.Fatalf("AllocsSinceSweep right after Sweep = %d, want 0", m.AllocsSinceSweep())
	}
	next := m.heapNext()
	h := m.cellAt(next)
	h.Tag = 1
	h.GCFlags = 0
	h.Size = 64
	m.setHeapNext(next + 64)
	if m.AllocsSinceSweep() == 0 {
		t.Fatalf("AllocsSinceSweep = 0 after an external bump — a collect would wrongly skip")
	}
	m.Sweep() // the unmarked bumped cell is a trailing run: heapNext shrinks back over it
	if m.heapNext() != next {
		t.Fatalf("Sweep did not reclaim the externally bumped cell: heapNext %d, want %d", m.heapNext(), next)
	}
	if m.AllocsSinceSweep() != 0 {
		t.Fatalf("AllocsSinceSweep after reclaiming Sweep = %d, want 0", m.AllocsSinceSweep())
	}
}
