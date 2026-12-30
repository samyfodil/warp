package mem

import (
	"testing"
	"unsafe"
)

// The refill batch (fillLABBatch): the free blocks an interior buffer moves on to when it runs out,
// which the inline allocators do without Go (jitcore labRefill) and Go's alloc does as they do
// (advanceLAB).

const (
	holeCells  = 9
	holeBytes  = holeCells * 64
	holeGroups = 40
)

// holeFixture leaves holeGroups free blocks of holeBytes, each below a live 64-byte cell, and the
// buffer in one of them, setup run on the memory before its first allocation.
func holeFixture(t *testing.T, generational bool, setup ...func(*Memory)) (m *Memory, live []Ref) {
	t.Helper()
	m = New(1<<22, 1<<12)
	m.SetGenerational(generational)
	for _, s := range setup {
		s(m)
	}
	for range holeGroups {
		for range holeCells {
			if _, err := m.Alloc(1, 56); err != nil {
				t.Fatal(err)
			}
		}
		ref, err := m.Alloc(1, 56)
		if err != nil {
			t.Fatal(err)
		}
		live = append(live, ref)
	}
	markAll(m, live)
	m.Sweep()
	return m, live
}

func markAll(m *Memory, refs []Ref) {
	m.BeginCollection()
	for _, r := range refs {
		m.Mark(r)
	}
}

type batchEntry struct {
	start, size uintptr
}

func batchEntries(m *Memory) []batchEntry {
	next, last := m.batch()
	var out []batchEntry
	for e := next; e < last; e += LabEntrySize {
		out = append(out, batchEntry{uintptr(*m.u32At(e)), uintptr(*m.u32At(e + 4))})
	}
	return out
}

// checkFreeCount fails unless the free lists hold exactly the bytes freeBytes counts.
func checkFreeCount(t *testing.T, m *Memory, when string) {
	t.Helper()
	if got := freeListBytes(m); got != m.freeBytes {
		t.Fatalf("%s: the free lists hold %d bytes, freeBytes counts %d", when, got, m.freeBytes)
	}
}

func TestLABBatchFillsBehindTheBuffer(t *testing.T) {
	m, live := holeFixture(t, false)
	es := batchEntries(m)
	if len(es) != LabBatchMax {
		t.Fatalf("the batch holds %d blocks, want %d of the %d holes", len(es), LabBatchMax, holeGroups)
	}
	for _, e := range es {
		h := m.cellAt(e.start)
		if h.Tag != TagFree || uintptr(h.Size) != e.size || e.size < labMin {
			t.Fatalf("entry [%d, +%d): header %+v, want a free block of at least %d", e.start, e.size, *h, labMin)
		}
		for _, r := range m.free[e.size>>3] {
			if uintptr(r) == e.start {
				t.Fatalf("the block at %d is in the batch and on the free lists", e.start)
			}
		}
	}
	checkFreeCount(t, m, "after the fill")
	if got, want := m.Used()-m.StackUsed(), uintptr(len(live))*64+LabBatchMax*holeBytes; got != want {
		t.Fatalf("live heap = %d, want %d: the batch counts as allocated", got, want)
	}
	if got, want := uintptr(*m.hdrU64(HdrHeapLimit)), m.labEnd(); got != want {
		t.Fatalf("ceiling = %d, want the buffer's end %d: the inline allocators move on only from there", got, want)
	}
}

// With holes below labMin the only free blocks, an allocation makes the smallest one that holds it
// the buffer and the next ones its batch, which the inline allocators bump through.
func TestLABFromSmallHoles(t *testing.T) {
	const cells = 3
	m := New(1<<22, 1<<12)
	m.SetGenerational(false)
	var live []Ref
	for range holeGroups {
		for range cells {
			if _, err := m.Alloc(1, 56); err != nil {
				t.Fatal(err)
			}
		}
		ref, err := m.Alloc(1, 56)
		if err != nil {
			t.Fatal(err)
		}
		live = append(live, ref)
	}
	markAll(m, live)
	m.Sweep()
	if m.labEnd() != 0 {
		t.Fatalf("after the sweep the buffer ends at %d, want the tail: no hole has labMin bytes", m.labEnd())
	}
	ref, err := m.Alloc(1, 56)
	if err != nil {
		t.Fatal(err)
	}
	if end := m.labEnd(); end == 0 || uintptr(ref) != end-cells*64 {
		t.Fatalf("the cell at %d, the buffer ends at %d: want the cell's hole of %d bytes the buffer", ref, end, cells*64)
	}
	es := batchEntries(m)
	if len(es) != LabBatchMax {
		t.Fatalf("the batch holds %d blocks, want %d of the %d holes", len(es), LabBatchMax, holeGroups)
	}
	for _, e := range es {
		if e.size != cells*64 {
			t.Fatalf("entry [%d, +%d), want a hole of %d bytes", e.start, e.size, cells*64)
		}
	}
	checkFreeCount(t, m, "after the fill")
}

func TestLABBatchMovesOnAndSettles(t *testing.T) {
	defer SetSweepOracleForTest(true)()
	m, live := holeFixture(t, false)
	es := batchEntries(m)
	// 80-byte cells: 7 to a hole, 16 bytes left in each.
	const cell, perHole, rem = 80, holeBytes / 80, holeBytes % 80
	for range perHole {
		if _, err := m.Alloc(1, cell-8); err != nil {
			t.Fatal(err)
		}
	}
	prevEnd := m.labEnd()
	for i, e := range es {
		for j := range perHole {
			ref, err := m.Alloc(1, cell-8)
			if err != nil {
				t.Fatal(err)
			}
			if want := e.start + uintptr(j*cell); uintptr(ref) != want {
				t.Fatalf("cell %d of block %d at %d, want %d", j, i, ref, want)
			}
		}
		if got := *m.u32At(HdrLabEntries + uintptr(i)*LabEntrySize + 8); got != rem {
			t.Fatalf("block %d's entry notes %d bytes left behind, want %d", i, got, rem)
		}
		if h := m.cellAt(prevEnd - rem); h.Tag != TagFree || h.Size != rem {
			t.Fatalf("the remainder before block %d: header %+v, want a free block of %d", i, *h, rem)
		}
		prevEnd = e.start + e.size
	}
	if next, last := m.batch(); next != last {
		t.Fatalf("batch next %d, end %d: want it used up", next, last)
	}
	if _, err := m.Alloc(1, cell-8); err != nil { // a new buffer: the batch settles
		t.Fatal(err)
	}
	checkFreeCount(t, m, "after the settle")
	if small := len(m.free[rem>>3]); small < LabBatchMax+1 {
		t.Fatalf("%d free blocks of %d bytes, want the %d remainders listed", small, rem, LabBatchMax+1)
	}
	markAll(m, live)
	m.Sweep()
	checkFreeCount(t, m, "after the sweep")
	if got, want := m.Used()-m.StackUsed(), uintptr(len(live))*64+uintptr(len(batchEntries(m)))*holeBytes; got != want {
		t.Fatalf("live heap = %d, want %d", got, want)
	}
}

func TestLABBatchBlocksAreYoung(t *testing.T) {
	m, live := holeFixture(t, true)
	n := holeCells * (1 + len(batchEntries(m))) // the buffer and every block of the batch, full
	for range n {
		if _, err := m.Alloc(1, 56); err != nil {
			t.Fatal(err)
		}
	}
	if next, last := m.batch(); next != last {
		t.Fatalf("batch next %d, end %d: want it used up", next, last)
	}
	m.BeginMinor()
	m.SweepMinor()
	if got, want := m.Used()-m.StackUsed(), uintptr(len(live))*64+uintptr(len(batchEntries(m)))*holeBytes; got != want {
		t.Fatalf("live heap after a minor = %d, want %d: the %d cells made in the batch's blocks are garbage", got, want, n)
	}
	checkFreeCount(t, m, "after the minor")
}

func TestLABBatchOff(t *testing.T) {
	defer SetLABBatchForTest(false)()
	m, _ := holeFixture(t, false)
	if next, last := m.batch(); next != 0 || last != 0 {
		t.Fatalf("batch [%d, %d) with labBatch off", next, last)
	}
}

// TestLABBatchPrefixCeiling: a memory with cell prefixes fills the batch only once its inline
// allocators allocate (a births log), with their ceiling (HdrPrefixLimit) the word labRefill checks
// against the buffer's end, and Go's alloc moves on into the batch's first block, the cell past its
// prefix word.
func TestLABBatchPrefixCeiling(t *testing.T) {
	for _, log := range []bool{false, true} {
		m, _ := holeFixture(t, false, func(m *Memory) {
			m.SetCellPrefix()
			if log {
				if err := m.SetBirthLog(5); err != nil {
					t.Fatal(err)
				}
			}
		})
		es := batchEntries(m)
		if !log {
			if len(es) != 0 {
				t.Fatalf("no births log: the batch holds %d blocks", len(es))
			}
			continue
		}
		if len(es) != LabBatchMax {
			t.Fatalf("the batch holds %d blocks, want %d", len(es), LabBatchMax)
		}
		if off := *(*uint16)(unsafe.Pointer(&m.mem[HdrLabFlags+2])); off != HdrPrefixLimit {
			t.Fatalf("ceiling word at %d, want HdrPrefixLimit (%d)", off, HdrPrefixLimit)
		}
		if lim := uintptr(*m.hdrU64(HdrPrefixLimit)); lim != m.labEnd() {
			t.Fatalf("prefix ceiling %d, buffer end %d", lim, m.labEnd())
		}
		end := m.labEnd()
		var last Ref
		for m.labEnd() == end {
			ref, err := m.Alloc(1, 56)
			if err != nil {
				t.Fatal(err)
			}
			last = ref
		}
		if uintptr(last) != es[0].start+CellPrefixSize {
			t.Fatalf("the cell that moved on is at %d, want %d past the first block's start %d", last, CellPrefixSize, es[0].start)
		}
		checkFreeCount(t, m, "after moving on")
	}
}

// TestLABBatchGivesBackYoung: in generational mode, the blocks the batch gives back unused, which a
// full collection had left outside the young memory, go on the arena's lists only as young memory. A
// cell made in one from there, as the inline allocators make it (no record), and kept by a minor
// collection is old after it.
func TestLABBatchGivesBackYoung(t *testing.T) {
	m, _ := holeFixture(t, true, func(m *Memory) {
		m.SetCellPrefix()
		if err := m.SetBirthLog(5); err != nil {
			t.Fatal(err)
		}
	})
	es := batchEntries(m)
	if len(es) == 0 {
		t.Fatal("no batch")
	}
	m.retireLAB() // the batch settles with no block used
	h := m.arenaHead(int(es[0].size >> 3))
	if h == 0 || *m.u32At(h) == 0 {
		t.Fatalf("no block of %d bytes on the arena's lists", es[0].size)
	}
	// A cell in the buffer's block and in each of the batch's, popped off the arena's list as the inline
	// allocators pop it, recording nothing.
	var made []Ref
	for range 1 + len(es) {
		ref, err := m.Alloc(1, uint32(es[0].size-m.prefix-cellHeaderSize))
		if err != nil {
			t.Fatal(err)
		}
		made = append(made, ref)
	}
	m.BeginMinor()
	for _, ref := range made {
		m.Mark(ref)
	}
	m.SweepMinor()
	if c, bad := m.OldFlagMismatch(); bad {
		t.Fatalf("cell %d is marked with FlagOld %v: a block outside the young memory went on the arena's lists",
			c, m.Cell(c).GCFlags&FlagOld != 0)
	}
}

// A Room that moves the buffer to another block fills the batch behind it, as a Go allocation does:
// without one the inline allocators leave for Go at that block's end.
func TestLABBatchFillsAfterRoom(t *testing.T) {
	m, _ := holeFixture(t, false)
	if _, err := m.Alloc(1, 56); err != nil {
		t.Fatal(err)
	}
	end := m.labEnd()
	if err := m.Room(holeBytes); err != nil {
		t.Fatal(err)
	}
	if m.labEnd() == end || m.labEnd() == 0 {
		t.Fatalf("the buffer ends at %d as before at %d: want another block", m.labEnd(), end)
	}
	if n := len(batchEntries(m)); n != LabBatchMax {
		t.Fatalf("the batch holds %d blocks, want %d", n, LabBatchMax)
	}
	if got, want := uintptr(*m.hdrU64(HdrHeapLimit)), m.labEnd(); got != want {
		t.Fatalf("ceiling = %d, want the buffer's end %d", got, want)
	}
	checkFreeCount(t, m, "after the room")
}
