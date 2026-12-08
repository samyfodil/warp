package mem

import (
	"encoding/binary"
	"fmt"
	"math/rand"
	"testing"
)

// The bitmap sweep (gc.go) against the header-walking sweep (sweep_oracle.go). Every
// Sweep here runs with the oracle on, which sweeps a clone with the header walk and panics unless the
// two leave byte-identical heaps and identical free-lists, buffers and pacing. On top of that, each
// test checks the heap itself: every byte from heapBase to the frontier is covered by exactly one cell,
// the non-free cells are exactly the survivors the test expects, and the free-list is exactly the
// TagFree cells.

// sweepChecked runs one oracle-checked Sweep and reports a divergence as a test failure.
func sweepChecked(t *testing.T, m *Memory) {
	t.Helper()
	defer SetSweepOracleForTest(true)()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("%v", r)
		}
	}()
	m.Sweep()
}

// cellInfo is what a test remembers about a live cell.
type cellInfo struct {
	tag  uint8
	size uint32
	word uint64 // the prefix word, in a memory with SetCellPrefix
}

// checkCoverage walks the heap (retiring the buffer first, as every heap walk does) and asserts that
// the cells tile [heapBase, frontier) exactly, that the non-free cells at or above tenureBase are
// exactly `live`, and that the free-list holds exactly the TagFree cells above tenureBase.
func checkCoverage(t *testing.T, m *Memory, live map[Ref]cellInfo) {
	t.Helper()
	m.retireLAB()
	free := map[Ref]uint32{}
	seen := 0
	off := m.heapBase
	for off < m.heapNext() {
		ref, h, next := m.blockAt(off)
		if h.Size < cellHeaderSize || h.Size&7 != 0 || next > m.heapNext() {
			t.Fatalf("malformed cell at %d: size %d (frontier %d)", off, h.Size, m.heapNext())
		}
		if off >= m.tenureBase {
			if h.Tag == TagFree {
				free[ref] = h.Size
			} else {
				want, ok := live[ref]
				if !ok {
					t.Fatalf("cell %d (tag %d, size %d) is neither free nor a survivor", ref, h.Tag, h.Size)
				}
				if want.tag != h.Tag || want.size != h.Size {
					t.Fatalf("survivor %d: tag/size %d/%d, want %d/%d", ref, h.Tag, h.Size, want.tag, want.size)
				}
				if m.prefix != 0 && *m.CellPrefixWord(ref) != want.word {
					t.Fatalf("survivor %d: prefix word %#x, want %#x", ref, *m.CellPrefixWord(ref), want.word)
				}
				seen++
			}
		}
		off = next
	}
	if off != m.heapNext() {
		t.Fatalf("cells end at %d, frontier is %d", off, m.heapNext())
	}
	if seen != len(live) {
		t.Fatalf("%d survivors on the heap, want %d", seen, len(live))
	}
	var onList uintptr
	listed := 0
	for g, lst := range m.free {
		for _, r := range lst {
			if free[r] != uint32(g<<3) {
				t.Fatalf("free-list class %d holds %d, which is not a free cell of that size (%d)", g, r, free[r])
			}
			onList += uintptr(g << 3)
			listed++
		}
	}
	for c, lst := range m.freeLarge {
		for _, b := range lst {
			if free[b.ref] != b.size {
				t.Fatalf("freeLarge holds %d/%d, which is not a free cell of that size", b.ref, b.size)
			}
			if largeClass(b.size) != c {
				t.Fatalf("freeLarge class %d holds a block of %d bytes, class %d", c, b.size, largeClass(b.size))
			}
			onList += uintptr(b.size)
			listed++
		}
	}
	if listed != len(free) || onList != m.freeBytes {
		t.Fatalf("free-list: %d blocks / %d B, heap has %d free cells; freeBytes %d", listed, onList, len(free), m.freeBytes)
	}
}

// scribble fills a cell's body with junk, so a sweep that read a dead cell's body as a header would
// see garbage rather than a convenient zero. A draw fills eight bytes: drawing each byte made the
// test's own filling most of its time.
func scribble(m *Memory, ref Ref, rng *rand.Rand) {
	b := m.Body(ref)
	var w [8]byte
	for len(b) > 0 {
		binary.LittleEndian.PutUint64(w[:], rng.Uint64())
		b = b[copy(b, w[:]):]
	}
}

// TestSweepBitmapMatchesHeaderWalk is the randomized differential test: alloc/free/pin/unpin/mark
// patterns over an arena that grows, with interior allocation buffers, noShrink cycles and a Tenure
// part-way through some seeds.
// With a cell prefix, every survivor's prefix word carries owner bits the sweeps must leave alone.
func TestSweepBitmapMatchesHeaderWalk(t *testing.T) {
	seeds, rounds := 200, 40
	if testing.Short() {
		seeds = 40
	}
	sweeps := 0
	for _, prefix := range []bool{false, true} {
		for seed := range seeds {
			t.Run(fmt.Sprintf("prefix=%v/%d", prefix, seed), func(t *testing.T) {
				rng := rand.New(rand.NewSource(int64(seed)))
				m := New(8<<20, 1<<12) // starts at one 64 KiB page: the arena grows under the test
				if prefix {
					m.SetCellPrefix()
				}
				live := map[Ref]cellInfo{}
				pinned := map[Ref]bool{}
				tenureAt := -1
				if seed%4 == 3 {
					tenureAt = rng.Intn(rounds)
				}
				for round := range rounds {
					n := rng.Intn(400)
					for range n {
						var body uint32
						switch r := rng.Intn(100); {
						case r < 70:
							body = uint32(rng.Intn(120))
						case r < 95:
							body = uint32(rng.Intn(4000))
						default:
							body = uint32(4096 + rng.Intn(20000)) // freeLarge sizes
						}
						tag := uint8(1 + rng.Intn(255))
						ref, err := m.Alloc(tag, body)
						if err != nil {
							break // at the cap: sweep and carry on
						}
						scribble(m, ref, rng)
						var word uint64
						if prefix {
							if w := *m.CellPrefixWord(ref); w != uint64(TagPrefix) {
								t.Fatalf("a new cell's prefix word is %#x, want %#x", w, TagPrefix)
							}
							word = uint64(TagPrefix) | rng.Uint64()<<8
							*m.CellPrefixWord(ref) = word
						}
						live[ref] = cellInfo{tag, m.Cell(ref).Size, word}
					}
					// Explicit frees (the handler stack's path), pins and unpins.
					for ref := range live {
						switch r := rng.Intn(100); {
						case r < 3:
							m.Free(ref)
							delete(live, ref)
							delete(pinned, ref)
						case r < 6:
							m.Pin(ref)
							pinned[ref] = true
						case r < 8 && pinned[ref]:
							m.Unpin(ref)
							delete(pinned, ref)
						}
					}
					// Mark a random share of the rest; the unmarked, unpinned ones die.
					keep := rng.Float64()
					for ref := range live {
						if pinned[ref] {
							continue // pinned but (usually) unmarked: must survive on the pin alone
						}
						if rng.Float64() < keep {
							m.Mark(ref)
						} else {
							delete(live, ref)
						}
					}
					for ref := range pinned {
						if rng.Intn(4) == 0 {
							m.Mark(ref) // pinned AND marked
						}
					}
					m.SetNoShrink(rng.Intn(5) == 0)
					sweepChecked(t, m)
					m.SetNoShrink(false)
					sweeps++
					if round == tenureAt {
						for ref := range live {
							m.Mark(ref)
						}
						sweepChecked(t, m)
						m.Tenure()
						clear(live)
						clear(pinned)
					}
					if rng.Intn(3) == 0 {
						checkCoverage(t, m, live) // retires the buffer, so only on some rounds
					}
				}
				checkCoverage(t, m, live)
			})
		}
	}
	t.Logf("%d seeds, %d oracle-checked sweeps", seeds, sweeps)
}

// buildHeap allocates cells of the given body sizes back to back and returns their refs.
func buildHeap(t *testing.T, m *Memory, bodies ...uint32) []Ref {
	t.Helper()
	refs := make([]Ref, len(bodies))
	for i, b := range bodies {
		refs[i] = mustAlloc(t, m, uint8(i%250+1), b)
	}
	return refs
}

func liveOf(m *Memory, refs ...Ref) map[Ref]cellInfo {
	out := map[Ref]cellInfo{}
	for _, r := range refs {
		out[r] = cellInfo{tag: m.Cell(r).Tag, size: m.Cell(r).Size}
		if m.prefix != 0 {
			out[r] = cellInfo{m.Cell(r).Tag, m.Cell(r).Size, *m.CellPrefixWord(r)}
		}
	}
	return out
}

// A pinned cell that is never marked survives; its unmarked neighbours on both sides coalesce around it.
func TestSweepBitmapPinnedUnmarked(t *testing.T) {
	m := New(1<<20, 0)
	r := buildHeap(t, m, 8, 8, 8, 8, 8)
	m.Pin(r[2])
	m.Mark(r[4])
	sweepChecked(t, m)
	checkCoverage(t, m, liveOf(m, r[2], r[4]))
	if h := m.Cell(r[0]); h.Tag != TagFree || h.Size != 32 {
		t.Fatalf("gap before the pinned cell: tag %d size %d, want one 32-byte free cell", h.Tag, h.Size)
	}
	sweepChecked(t, m) // the pin outlives a cycle; the mark does not
	checkCoverage(t, m, liveOf(m, r[2]))
	m.Unpin(r[2])
	sweepChecked(t, m)
	checkCoverage(t, m, nil)
	if m.heapNext() != m.heapBase {
		t.Fatalf("heap not empty after the last pin dropped: frontier %d, base %d", m.heapNext(), m.heapBase)
	}
}

// Neighbouring live cells leave no gap between them; a gap of exactly one granule-aligned dead cell
// between two live ones is one free cell of that size.
func TestSweepBitmapNeighbours(t *testing.T) {
	m := New(1<<20, 0)
	r := buildHeap(t, m, 0, 8, 16, 0, 24, 8)
	m.Mark(r[0])
	m.Mark(r[1])
	m.Pin(r[2])
	m.Mark(r[4])
	m.Mark(r[5])
	sweepChecked(t, m)
	checkCoverage(t, m, liveOf(m, r[0], r[1], r[2], r[4], r[5]))
	if h := m.Cell(r[3]); h.Tag != TagFree || h.Size != 8 {
		t.Fatalf("single dead cell: tag %d size %d, want an 8-byte free cell", h.Tag, h.Size)
	}
}

// A gap that runs to the heap end shrinks the frontier; under noShrink it is a free block instead.
func TestSweepBitmapGapAtHeapEnd(t *testing.T) {
	for _, noShrink := range []bool{false, true} {
		m := New(1<<20, 0)
		r := buildHeap(t, m, 8, 100, 200, 300)
		m.Mark(r[0])
		m.SetNoShrink(noShrink)
		sweepChecked(t, m)
		m.SetNoShrink(false)
		if !noShrink && m.heapNext() != uintptr(r[1]) {
			t.Fatalf("trailing gap did not shrink the frontier: %d, want %d", m.heapNext(), r[1])
		}
		checkCoverage(t, m, liveOf(m, r[0]))
	}
}

// A gap that ends where the allocation buffer's unallocated tail begins: the sealed remainder is a
// TagFree cell, and the gap and it coalesce into one block.
func TestSweepBitmapGapEndsAtLAB(t *testing.T) {
	m, survivor, _ := labFixture(t, 200) // the freed run below survivor is now the buffer
	if m.labEnd() == 0 {
		t.Fatal("fixture did not install an interior buffer")
	}
	a := mustAlloc(t, m, 7, 56) // bumps the buffer
	b := mustAlloc(t, m, 8, 56)
	mustAlloc(t, m, 9, 56)
	m.Mark(survivor)
	m.Mark(a)
	// b and the third cell die; the gap [b, buffer's cursor) runs into the sealed remainder [cursor, survivor).
	sweepChecked(t, m)
	if m.labEnd() == 0 || m.heapNext() != uintptr(b) || m.labEnd() != uintptr(survivor) {
		t.Fatalf("buffer = [%d, %d), want the coalesced gap [%d, %d)", m.heapNext(), m.labEnd(), b, survivor)
	}
	checkCoverage(t, m, liveOf(m, survivor, a)) // retires the buffer: after the buffer check
}

// Every bitmap word boundary: a live cell as the last granule of a word, the first of the next, and
// a gap that spans several all-zero words.
func TestSweepBitmapWordBoundaries(t *testing.T) {
	m := New(1<<20, 0)
	var refs []Ref
	for range 64*4 + 3 {
		refs = append(refs, mustAlloc(t, m, 3, 0)) // one granule each: cell i is bit i
	}
	keep := []Ref{refs[63], refs[64], refs[127], refs[255], refs[258]}
	for _, r := range keep {
		m.Mark(r)
	}
	sweepChecked(t, m)
	checkCoverage(t, m, liveOf(m, keep...))
}

// A mark left on a free cell (a stale ref the tracer followed) keeps it free, as the header walk did.
func TestSweepBitmapMarkedFreeCellStaysFree(t *testing.T) {
	m := New(1<<20, 0)
	r := buildHeap(t, m, 8, 8, 8)
	m.Free(r[1])
	m.Mark(r[0])
	m.Mark(r[1])
	m.Mark(r[2])
	sweepChecked(t, m)
	checkCoverage(t, m, liveOf(m, r[0], r[2]))
}

// Free drops a pin: the freed cell's memory is reused unpinned.
func TestFreeDropsPin(t *testing.T) {
	m := New(1<<20, 0)
	r := buildHeap(t, m, 8, 8)
	m.Pin(r[0])
	m.Free(r[0])
	if m.IsPinned(r[0]) {
		t.Fatal("Free left the pin bit set")
	}
	m.Mark(r[1])
	sweepChecked(t, m)
	checkCoverage(t, m, liveOf(m, r[1]))
}

// A sweep of the heap the arena grew into: cells in the later pages keep their pins and marks.
func TestSweepBitmapAfterGrow(t *testing.T) {
	m := New(1<<24, 0)
	before := len(m.mem)
	var refs []Ref
	for len(m.mem) < 4*before {
		refs = append(refs, mustAlloc(t, m, 5, 1000))
	}
	var keep []Ref
	for i, r := range refs {
		switch i % 7 {
		case 0:
			m.Pin(r)
			keep = append(keep, r)
		case 3:
			m.Mark(r)
			keep = append(keep, r)
		}
	}
	sweepChecked(t, m)
	checkCoverage(t, m, liveOf(m, keep...))
}
