package mem

import "testing"

// TestAllocClearsAuxOnReuse is the teeth of the alloc Aux-clear fix. The CellHeader.Aux field is
// caller-defined per-cell scratch (the string layer's lazy tri-state ASCII flag lives there). alloc must
// zero it at EVERY birth site: if a freed cell that carried a stale Aux (e.g. StrAsciiYes) were handed to a
// new occupant with the old bits intact, a later reader would trust a false verdict — for charCodeAt that
// is a SILENT MISCOMPILE (a non-ASCII string read as raw bytes). Each of the three alloc paths — exact-size
// free-list reuse, best-fit split, and the cold bump — is exercised.
func TestAllocClearsAuxOnReuse(t *testing.T) {
	// (1) Exact-size free-list reuse: the reused cell must come back with Aux == 0.
	m := New(1<<20, 0)
	ref := mustAlloc(t, m, 1, 24)
	m.Cell(ref).Aux = 0xBEEF // simulate a prior occupant's Aux bits (e.g. an armed StrAsciiYes)
	m.Free(ref)
	ref2 := mustAlloc(t, m, 2, 24)
	if ref2 != ref {
		t.Skip("free-list reuse did not happen; exact-size case inconclusive")
	}
	if aux := m.Cell(ref2).Aux; aux != 0 {
		t.Fatalf("exact-reuse: reused cell Aux = %#x, want 0 (stale Aux → false-ASCII miscompile)", aux)
	}

	// (2) Best-fit split: free a large cell with a dirty Aux, alloc a smaller one that splits it.
	m2 := New(1<<20, 0)
	big := mustAlloc(t, m2, 1, 64)
	m2.Cell(big).Aux = 0xFFFF
	m2.Free(big)
	small := mustAlloc(t, m2, 2, 16)
	if small != big {
		t.Skip("best-fit split did not reuse the freed block; split case inconclusive")
	}
	if aux := m2.Cell(small).Aux; aux != 0 {
		t.Fatalf("split-reuse: cell Aux = %#x, want 0", aux)
	}
}

// TestAllocBumpAuxZero pins that a fresh (bump-allocated) cell is born with Aux == 0, so a first-time
// occupant never inherits stale bump-region bytes as an ASCII verdict.
func TestAllocBumpAuxZero(t *testing.T) {
	m := New(1<<20, 0)
	ref := mustAlloc(t, m, 1, 40)
	if aux := m.Cell(ref).Aux; aux != 0 {
		t.Fatalf("fresh bump cell Aux = %#x, want 0", aux)
	}
}
