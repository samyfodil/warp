package mem

import (
	"slices"
	"testing"
	"unsafe"
)

func TestCellPrefixLayout(t *testing.T) {
	m := New(1<<20, 1<<12)
	m.SetCellPrefix()
	if m.CellPrefix() != CellPrefixSize {
		t.Fatalf("CellPrefix %d", m.CellPrefix())
	}
	a := mustAlloc(t, m, 7, 24)
	b := mustAlloc(t, m, 9, 8)
	if b-a != Ref(CellPrefixSize+m.Cell(a).Size) {
		t.Fatalf("b at %d, a at %d (size %d): a block is the prefix and the cell", b, a, m.Cell(a).Size)
	}
	if m.Cell(a).Size != CellTotal(24) {
		t.Fatalf("a's Size %d, want CellTotal(24) = %d: the prefix is not part of the cell", m.Cell(a).Size, CellTotal(24))
	}
	for _, r := range []Ref{a, b} {
		if w := *m.CellPrefixWord(r); w != uint64(TagPrefix) {
			t.Fatalf("prefix word of %d is %#x", r, w)
		}
	}
	*m.CellPrefixWord(a) = uint64(TagPrefix) | 5<<16
	if m.Cell(a).Tag != 7 || m.Cell(b).Tag != 9 {
		t.Fatal("a prefix write reached a header")
	}
}

func TestCellPrefixFreeReuses(t *testing.T) {
	m := New(1<<20, 1<<12)
	m.SetCellPrefix()
	a := mustAlloc(t, m, 7, 40)
	mustAlloc(t, m, 8, 8) // keeps a off the frontier
	*m.CellPrefixWord(a) = uint64(TagPrefix) | 1<<20
	m.Free(a)
	if m.cellAt(uintptr(a)-CellPrefixSize).Tag != TagFree || m.Cell(a).Tag != TagFree {
		t.Fatal("Free leaves the block and the old header TagFree")
	}
	c := mustAlloc(t, m, 3, 40)
	if c != a {
		t.Fatalf("the freed block was not reused: %d, want %d", c, a)
	}
	if w := *m.CellPrefixWord(c); w != uint64(TagPrefix) {
		t.Fatalf("a reused block's prefix word is %#x: the old owner's bits survived", w)
	}
}

func TestCellPrefixAllocCells(t *testing.T) {
	m := New(1<<20, 1<<12)
	m.SetCellPrefix()
	totals := []uint32{CellTotal(16), CellTotal(0), CellTotal(40)}
	ref, err := m.AllocCells([]uint8{4, 5, 6}, totals)
	if err != nil {
		t.Fatal(err)
	}
	var refs []Ref
	m.Walk(func(r Ref, h *CellHeader) bool {
		if h.Tag != TagFree {
			refs = append(refs, r)
		}
		return true
	})
	off := ref
	for k, tot := range totals {
		if refs[k] != off || m.Cell(off).Tag != uint8(4+k) || m.Cell(off).Size != tot {
			t.Fatalf("cell %d: walk has %v, want %d with tag %d size %d", k, refs, off, 4+k, tot)
		}
		if w := *m.CellPrefixWord(off); w != uint64(TagPrefix) {
			t.Fatalf("cell %d prefix word %#x", k, w)
		}
		off += Ref(tot) + CellPrefixSize
	}
}

func TestCellPrefixNoInlineRoom(t *testing.T) {
	m := New(1<<20, 1<<12)
	m.SetCellPrefix()
	mustAlloc(t, m, 7, 24)
	m.Mark(mustAlloc(t, m, 7, 24))
	m.Sweep()
	if lim := *m.hdrU64(HdrHeapLimit); lim != 0 {
		t.Fatalf("HdrHeapLimit %d: an inline allocator would write a cell without its prefix", lim)
	}
}

func TestCellPrefixAfterAllocPanics(t *testing.T) {
	m := New(1<<20, 1<<12)
	mustAlloc(t, m, 7, 8)
	defer func() {
		if recover() == nil {
			t.Fatal("SetCellPrefix after an allocation did not panic")
		}
	}()
	m.SetCellPrefix()
}

// TestAllocBlackSurvivesSweep: what is born while allocation is black is marked, so a sweep keeps it,
// AllocCells' later cells included; once off, an unmarked cell is swept.
func TestAllocBlackSurvivesSweep(t *testing.T) {
	for _, prefix := range []bool{false, true} {
		m := New(1<<20, 1<<12)
		if prefix {
			m.SetCellPrefix()
		}
		m.SetAllocBlack(true)
		a := mustAlloc(t, m, 7, 24)
		cs, err := m.AllocCells([]uint8{8, 9}, []uint32{CellTotal(16), CellTotal(8)})
		if err != nil {
			t.Fatal(err)
		}
		c2 := cs + Ref(CellTotal(16)) + Ref(m.CellPrefix())
		m.SetAllocBlack(false)
		d := mustAlloc(t, m, 10, 8)
		m.Mark(mustAlloc(t, m, 11, 8)) // keeps d off the frontier
		for _, r := range []Ref{a, cs, c2} {
			if !m.IsMarked(r) {
				t.Fatalf("prefix %v: cell %d born black is unmarked", prefix, r)
			}
		}
		if m.IsMarked(d) {
			t.Fatalf("prefix %v: cell born after allocation black ended is marked", prefix)
		}
		m.Sweep()
		for _, r := range []Ref{a, cs, c2} {
			if m.Cell(r).Tag == TagFree {
				t.Fatalf("prefix %v: the sweep freed cell %d born black", prefix, r)
			}
		}
		if blk := m.cellAt(uintptr(d) - uintptr(m.CellPrefix())); blk.Tag != TagFree {
			t.Fatalf("prefix %v: the sweep kept unmarked cell %d (block tag %d)", prefix, d, blk.Tag)
		}
	}
}

// TestBirthsListsTrackedTags: the memory lists the cells born with a tracked tag, AllocCells' later
// cells included, in birth order, until ResetBirths; no tag tracked lists none.
func TestBirthsListsTrackedTags(t *testing.T) {
	m := New(1<<20, 1<<12)
	m.SetCellPrefix()
	mustAlloc(t, m, 7, 8)
	if len(m.Births()) != 0 {
		t.Fatal("births listed with no tag tracked")
	}
	m.SetBirthTags([]uint8{7, 9})
	a := mustAlloc(t, m, 7, 8)
	mustAlloc(t, m, 8, 8)
	cs, err := m.AllocCells([]uint8{8, 9}, []uint32{CellTotal(16), CellTotal(8)})
	if err != nil {
		t.Fatal(err)
	}
	c2 := cs + Ref(CellTotal(16)) + Ref(m.CellPrefix())
	if got := m.Births(); len(got) != 2 || got[0] != a || got[1] != c2 {
		t.Fatalf("births %v, want [%d %d]", got, a, c2)
	}
	m.ResetBirths()
	if len(m.Births()) != 0 {
		t.Fatal("ResetBirths left births")
	}
}

// TestBirthLog: the cells inline allocators log at HdrBirthLog join the births list in birth order,
// ahead of a cell Go lists after them, and go with ResetBirths. The inline ceiling for cells with a
// prefix is published once the log exists, and is 0 while allocation is black.
func TestBirthLog(t *testing.T) {
	m := New(1<<20, 1<<12)
	m.SetCellPrefix()
	m.SetBirthTags([]uint8{7})
	if m.ReadUint64(HdrPrefixLimit) != 0 {
		t.Fatal("an inline ceiling for prefixed cells before the births log")
	}
	if err := m.SetBirthLog(5); err != nil {
		t.Fatal(err)
	}
	if m.ReadUint64(HdrPrefixLimit) <= m.ReadUint64(HdrHeapNext) || m.ReadUint64(HdrHeapLimit) != 0 {
		t.Fatalf("ceilings %d and %d, heap next %d", m.ReadUint64(HdrPrefixLimit), m.ReadUint64(HdrHeapLimit), m.ReadUint64(HdrHeapNext))
	}
	logged := func(refs ...Ref) {
		w := m.ReadUint64(HdrBirthLog)
		for _, r := range refs {
			n := w >> 32
			m.WriteU32(0, int(uint32(w))+4*int(n)-cellHeaderSize, uint32(r))
			w += 1 << 32
		}
		m.WriteUint64(HdrBirthLog, w)
	}
	a := mustAlloc(t, m, 7, 8)
	logged(0x1000, 0x2000)
	c := mustAlloc(t, m, 7, 8)
	logged(0x3000)
	if got := m.Births(); !slices.Equal(got, []Ref{a, 0x1000, 0x2000, c, 0x3000}) {
		t.Fatalf("births %v", got)
	}
	logged(0x4000)
	m.ResetBirths()
	if len(m.Births()) != 0 {
		t.Fatal("ResetBirths left the log's cells")
	}
	m.SetAllocBlack(true)
	if m.ReadUint64(HdrPrefixLimit) != 0 {
		t.Fatal("an inline ceiling while allocation is black")
	}
	m.SetAllocBlack(false)
	if m.ReadUint64(HdrPrefixLimit) == 0 {
		t.Fatal("no inline ceiling after allocation is black")
	}
}

// TestArenaFreeLists: with a births log, the free lists of the classes from FreeArenaMin to
// FreeArenaMax live in the arena, linked through their blocks, for the inline allocators to pop: Free
// and a sweep push there, alloc pops there first, the free lists held before the log move there, and
// what an inline allocator takes off them (counted at BirthLogFreePopped) leaves Used as an
// allocation does. A larger class stays Go's.
func TestArenaFreeLists(t *testing.T) {
	m := New(1<<20, 1<<12)
	m.SetCellPrefix()
	early := mustAlloc(t, m, 7, 24)
	mustAlloc(t, m, 7, 8)
	m.Free(early)
	if err := m.SetBirthLog(5); err != nil {
		t.Fatal(err)
	}
	const total = 8 + 32 // a body of 24 bytes: its header and prefix
	head := m.freeArena + 4*(total/8-FreeArenaMin)
	if got := *m.u32At(head); got != uint32(early)-CellPrefixSize {
		t.Fatalf("head %d after the log, want the block freed before it at %d", got, early-CellPrefixSize)
	}
	if r := mustAlloc(t, m, 7, 24); r != early || *m.u32At(head) != 0 {
		t.Fatalf("alloc got %d, head %d: want the block freed before the log", r, *m.u32At(head))
	}
	a, b := mustAlloc(t, m, 7, 24), mustAlloc(t, m, 7, 24)
	big := mustAlloc(t, m, 7, 8*FreeArenaMax)
	mustAlloc(t, m, 7, 8)
	used := m.Used()
	m.Free(a)
	m.Free(b)
	m.Free(big)
	if *m.u32At(head) != uint32(b)-CellPrefixSize || *m.u32At(uintptr(b) - CellPrefixSize + FreeLinkOff) != uint32(a)-CellPrefixSize {
		t.Fatalf("list %d -> %d, want b then a", *m.u32At(head), *m.u32At(uintptr(b) - CellPrefixSize + FreeLinkOff))
	}
	if g := (8*FreeArenaMax + 16) / 8; len(m.free[g]) != 1 {
		t.Fatalf("class %d's Go list %v, want the large block", g, m.free[g])
	}
	// An inline allocator's pop.
	blk := *m.u32At(head)
	*m.u32At(head) = *m.u32At(uintptr(blk) + FreeLinkOff)
	popped := (*uint64)(unsafe.Pointer(&m.mem[m.freeArena-BirthLogFreeHeads+BirthLogFreePopped]))
	*popped += total
	if got, want := m.Used(), used-(8*FreeArenaMax+16)-total; got != want {
		t.Fatalf("Used %d after the pop, want %d", got, want)
	}
	if *popped != 0 {
		t.Fatal("the popped bytes were not taken into freeBytes")
	}
	if r := mustAlloc(t, m, 7, 24); r != a {
		t.Fatalf("alloc got %d, want the block left on the list (%d)", r, a)
	}
	// A sweep rebuilds the lists: a dead cell of the class goes back on the arena's.
	m = New(1<<20, 1<<12)
	m.SetCellPrefix()
	if err := m.SetBirthLog(5); err != nil {
		t.Fatal(err)
	}
	head = m.freeArena + 4*(total/8-FreeArenaMin)
	x, y, z := mustAlloc(t, m, 7, 24), mustAlloc(t, m, 7, 24), mustAlloc(t, m, 7, 8)
	m.Mark(x)
	m.Mark(z)
	m.Sweep()
	if got := *m.u32At(head); got != uint32(y)-CellPrefixSize {
		t.Fatalf("head %d after the sweep, want the dead cell's block at %d", got, y-CellPrefixSize)
	}
}

// TestInlineFree: the floor SetInlineFree publishes is above every cell while off and the tenure
// base while on; a pin sets FlagPinned and an unpin clears it; and a block inline code puts on an
// arena list (counted at BirthLogFreePushed and BirthLogFreed) leaves Used as Free does, the next
// alloc of its size taking it.
func TestInlineFree(t *testing.T) {
	m := New(1<<20, 1<<12)
	m.SetCellPrefix()
	if err := m.SetBirthLog(5); err != nil {
		t.Fatal(err)
	}
	floor := m.birthLogWord(BirthLogFreeFloor)
	if *floor != ^uint64(0) {
		t.Fatalf("floor %#x with inline frees never turned on", *floor)
	}
	m.SetInlineFree(true)
	if *floor != uint64(m.tenureBase) {
		t.Fatalf("floor %#x, want the tenure base %#x", *floor, m.tenureBase)
	}
	m.SetInlineFree(false)
	if *floor != ^uint64(0) {
		t.Fatalf("floor %#x after turning inline frees off", *floor)
	}
	const total = 8 + 32
	a := mustAlloc(t, m, 7, 24)
	mustAlloc(t, m, 7, 8)
	m.Pin(a)
	if m.Cell(a).GCFlags&FlagPinned == 0 {
		t.Fatal("a pinned cell lacks FlagPinned")
	}
	m.Unpin(a)
	if m.Cell(a).GCFlags&FlagPinned != 0 {
		t.Fatal("an unpinned cell keeps FlagPinned")
	}
	used := m.Used()
	head := m.freeArena + 4*(total/8-FreeArenaMin)
	blk := uint32(a) - CellPrefixSize
	m.Cell(a).Tag = TagFree
	*m.cellAt(uintptr(blk)) = CellHeader{Tag: TagFree, Size: total}
	*m.u32At(uintptr(blk) + FreeLinkOff) = *m.u32At(head)
	*m.u32At(head) = blk
	*m.birthLogWord(BirthLogFreePushed) += total
	*m.birthLogWord(BirthLogFreed) += 1
	if got := m.Used(); got != used-total {
		t.Fatalf("Used %d after the inline free, want %d", got, used-total)
	}
	if *m.birthLogWord(BirthLogFreePushed) != 0 {
		t.Fatal("the pushed bytes were not taken into freeBytes")
	}
	if n := m.TakeInlineFreed(); n != 1 || m.TakeInlineFreed() != 0 {
		t.Fatalf("%d cells taken as freed, want 1 then none", n)
	}
	if r := mustAlloc(t, m, 7, 24); r != a {
		t.Fatalf("alloc got %d, want the block freed inline (%d)", r, a)
	}
}

// TestInlineFreeSync: a block inline code puts on an arena free list (as the kernels' pyCellFree
// does), its class marked at BirthLogFreeDirty, is what Go's best fit takes for a smaller cell whose
// own class has no block, once Go brings its free bookkeeping up to the lists.
func TestInlineFreeSync(t *testing.T) {
	m := New(1<<20, 1<<12)
	m.SetCellPrefix()
	if err := m.SetBirthLog(5); err != nil {
		t.Fatal(err)
	}
	for _, body := range []uint32{120, 600} {
		a := mustAlloc(t, m, 7, body)
		block := uintptr(m.Cell(a).Size) + CellPrefixSize
		g := int(block >> 3)
		m.freeBits[g>>6] &^= uint64(1) << (uint(g) & 63)
		free := uintptr(a) - CellPrefixSize
		*(*uint64)(unsafe.Pointer(&m.mem[uintptr(a)])) = uint64(m.Cell(a).Size)<<32 | uint64(TagFree)
		*(*uint64)(unsafe.Pointer(&m.mem[free])) = uint64(block)<<32 | uint64(TagFree)
		*m.u32At(free + FreeLinkOff) = *m.u32At(m.arenaHead(g))
		*m.u32At(m.arenaHead(g)) = uint32(free)
		*m.birthLogWord(BirthLogFreePushed) += uint64(block)
		m.mem[m.freeArena-BirthLogFreeHeads+BirthLogFreeDirty+uintptr(g)] = 1
		if b := mustAlloc(t, m, 7, body-80); b != a {
			t.Fatalf("a %d-byte cell after an inline free of class %d is at %d, not in its block at %d", body-80, g, b, a)
		}
	}
}
