package mem

import (
	"errors"
	"testing"
)

// TestAllocCellsAdjacent: AllocCells births the cells back to back with their own tags and sizes,
// and Walk sees each of them as a cell of its own.
func TestAllocCellsAdjacent(t *testing.T) {
	m := New(1<<20, 0)
	before := mustAlloc(t, m, 1, 8)
	totals := []uint32{CellTotal(216), CellTotal(64), CellTotal(13), CellTotal(0)}
	tags := []uint8{2, 3, 4, 5}
	first, err := m.AllocCells(tags, totals)
	if err != nil {
		t.Fatal(err)
	}
	after := mustAlloc(t, m, 1, 8)
	off := first
	for k := range totals {
		h := m.Cell(off)
		if h.Tag != tags[k] || h.Size != totals[k] || h.GCFlags != 0 || h.Aux != 0 {
			t.Fatalf("cell %d at %d: %+v, want tag %d size %d", k, off, *h, tags[k], totals[k])
		}
		off += Ref(totals[k])
	}
	if after != off {
		t.Fatalf("the next allocation lands at %d, want %d (right after the block)", after, off)
	}
	var seen []Ref
	m.Walk(func(ref Ref, h *CellHeader) bool {
		if ref > before && ref < after {
			seen = append(seen, ref)
		}
		return true
	})
	if len(seen) != len(totals) || seen[0] != first {
		t.Fatalf("Walk saw %v inside the block, want %d cells from %d", seen, len(totals), first)
	}
}

// TestAllocCellsSweptIndependently: a block's cells live and die one by one -- marking one keeps only
// that one, and the freed neighbours are reused by ordinary allocations.
func TestAllocCellsSweptIndependently(t *testing.T) {
	m := New(1<<20, 0)
	totals := []uint32{CellTotal(40), CellTotal(40), CellTotal(40)}
	first, err := m.AllocCells([]uint8{1, 2, 3}, totals)
	if err != nil {
		t.Fatal(err)
	}
	mid := first + Ref(totals[0])
	tail := mustAlloc(t, m, 1, 8) // keeps the block off the frontier, so the sweep frees, not shrinks
	m.Mark(mid)
	m.Mark(tail)
	m.Sweep()
	if m.Cell(first).Tag != TagFree || m.Cell(mid).Tag != 2 || m.Cell(mid+Ref(totals[1])).Tag != TagFree {
		t.Fatalf("after the sweep: %d %d %d, want free, 2, free",
			m.Cell(first).Tag, m.Cell(mid).Tag, m.Cell(mid+Ref(totals[1])).Tag)
	}
	if r := mustAlloc(t, m, 7, 40); r != first && r != mid+Ref(totals[1]) {
		t.Fatalf("a same-size allocation went to %d, not to a freed neighbour (%d or %d)", r, first, mid+Ref(totals[1]))
	}
}

// TestAllocCellsOOM: a block past the cap fails whole and leaves Memory unchanged.
func TestAllocCellsOOM(t *testing.T) {
	m := New(1<<16, 0)
	used := m.Used()
	_, err := m.AllocCells([]uint8{1, 1}, []uint32{CellTotal(1 << 15), CellTotal(1 << 15)})
	if !errors.Is(err, ErrOutOfMemory) {
		t.Fatalf("err = %v, want ErrOutOfMemory", err)
	}
	if m.Used() != used {
		t.Fatalf("Used %d -> %d after a failed AllocCells", used, m.Used())
	}
}
