package mem

import (
	"encoding/binary"
	"fmt"
	"slices"
	"testing"
)

// A lazy sweep frees in chunks and steps between the mutator's what the collection found dead, and
// nothing else: with and without generational mode, cell prefixes, incremental marks and a sealed
// prefix, while the mutator frees cells the sweep has yet to reach, kills old ones by count (Unmark)
// and brings them back, and hands pinned cells nothing else held over to the graph.
func TestLazySweepRandom(t *testing.T) {
	defer smallSweepChunks()()
	for _, gen := range []bool{false, true} {
		for _, prefix := range []bool{false, true} {
			for _, inc := range []bool{false, true} {
				for _, tenure := range []int{0, 400} {
					for seed := range uint64(6) {
						w := newGenWorld(t, prefix, seed)
						w.m.SetGenerational(gen)
						w.incremental, w.lazy, w.tenure = inc, true, tenure
						if err := w.run(3000); err != nil {
							t.Fatalf("gen %v prefix %v incremental %v tenure %d seed %d: %v", gen, prefix, inc, tenure, seed, err)
						}
					}
				}
			}
		}
	}
}

// A pinned 4 KB cell outside the graph, allocated right after Tenure as a runtime's own buffer is,
// shifts the heap so that a young cell revived (MakeOld) and freed again before a minor sweep is one
// the sweep frees a second time: the block was listed twice, and a live cell was born over another.
//
// Ablate: as TestFreeRevivedYoungCell — seed 3 fails.
func TestLazySweepRandomPinnedAfterTenure(t *testing.T) {
	defer smallSweepChunks()()
	for _, inc := range []bool{false, true} {
		for seed := range uint64(6) {
			w := newGenWorld(t, false, seed)
			w.incremental, w.lazy, w.tenure, w.pinAfterTenure = inc, true, 400, 4096
			if err := w.run(3000); err != nil {
				t.Fatalf("incremental %v seed %d: %v", inc, seed, err)
			}
		}
	}
}

// smallSweepChunks makes a lazy sweep's chunks small, so that a test's small heap takes many, and
// returns the restore func.
func smallSweepChunks() (restore func()) {
	old := sweepChunk
	sweepChunk = 256
	return func() { sweepChunk = old }
}

// Swept to its end at once, a lazy sweep leaves the heap and the free lists an eager one does.
func TestLazySweepMatchesEager(t *testing.T) {
	defer smallSweepChunks()()
	for _, gen := range []bool{false, true} {
		for _, prefix := range []bool{false, true} {
			for seed := range uint64(6) {
				w := newGenWorld(t, prefix, seed)
				w.m.SetGenerational(gen)
				if err := w.run(1000 + 7*int(seed)); err != nil {
					t.Fatal(err)
				}
				w.mark()
				eager := w.m.cloneForOracle()
				w.m.lazySweep = true
				w.m.Sweep()
				if !w.m.Sweeping() {
					t.Fatalf("gen %v prefix %v seed %d: the sweep was not lazy", gen, prefix, seed)
				}
				w.m.FinishSweep()
				eager.Sweep()
				if msg := sameHeap(w.m, eager); msg != "" {
					t.Fatalf("gen %v prefix %v seed %d: %s", gen, prefix, seed, msg)
				}
			}
		}
	}
}

// mark begins a full collection and marks from the roots, as collect does.
func (w *genWorld) mark() {
	w.m.BeginCollection()
	stack := slices.Clone(w.roots)
	for len(stack) > 0 {
		r := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if r == 0 || w.m.IsTenured(r) || !w.m.TryMark(r) {
			continue
		}
		for i := range genSlots {
			stack = append(stack, w.slot(r, i))
		}
	}
}

// sameHeap reports how the blocks and free lists of a and b differ, but for the pages given back.
func sameHeap(a, b *Memory) string {
	type block struct {
		ref        Ref
		tag, flags uint8
		size       uint32
	}
	walk := func(m *Memory) (out []block) {
		m.Walk(func(ref Ref, h *CellHeader) bool {
			out = append(out, block{ref, h.Tag, h.GCFlags &^ flagReleased, h.Size})
			return true
		})
		return out
	}
	if wa, wb := walk(a), walk(b); !slices.Equal(wa, wb) {
		for i := range min(len(wa), len(wb)) {
			if wa[i] != wb[i] {
				return fmt.Sprintf("block %d: lazy %+v, eager %+v", i, wa[i], wb[i])
			}
		}
		return fmt.Sprintf("lazy %d blocks, eager %d", len(wa), len(wb))
	}
	if a.freeBytes != b.freeBytes || a.frontier() != b.frontier() {
		return fmt.Sprintf("free bytes %d, frontier %d; eager %d, %d", a.freeBytes, a.frontier(), b.freeBytes, b.frontier())
	}
	for g := range a.free {
		if x, y := slices.Sorted(slices.Values(a.free[g])), slices.Sorted(slices.Values(b.free[g])); !slices.Equal(x, y) {
			return fmt.Sprintf("free[%d]: lazy %v, eager %v", g, x, y)
		}
	}
	for c := range a.freeLarge {
		x, y := slices.Clone(a.freeLarge[c]), slices.Clone(b.freeLarge[c])
		cmp := func(p, q largeBlock) int { return int(p.ref) - int(q.ref) }
		slices.SortFunc(x, cmp)
		slices.SortFunc(y, cmp)
		if !slices.Equal(x, y) {
			return fmt.Sprintf("freeLarge[%d]: lazy %v, eager %v", c, x, y)
		}
	}
	return ""
}

// lazyHeap is a memory of n live cells, each followed by 40 KB of dead ones: a lazy sweep's first
// chunk reaches its third live cell, and the sweep has yet to reach those from lazyUnswept on.
type lazyHeap struct {
	m     *Memory
	chain []Ref
}

const lazyUnswept = 3

func newLazyHeap(t *testing.T, gen bool, n int) *lazyHeap {
	m := New(8<<20, 1<<12)
	m.SetGenerational(gen)
	h := &lazyHeap{m: m}
	for i := range n {
		ref, err := m.Alloc(1, 8)
		if err != nil {
			t.Fatal(err)
		}
		binary.LittleEndian.PutUint32(m.Body(ref), uint32(1000+i))
		h.chain = append(h.chain, ref)
		for range 40 << 10 / 56 {
			if _, err := m.Alloc(1, 48); err != nil {
				t.Fatal(err)
			}
		}
	}
	return h
}

// collect marks the chain's cells but those in skip, which a pin may keep, and begins a lazy sweep.
func (h *lazyHeap) collect(t *testing.T, skip ...Ref) {
	h.m.BeginCollection()
	for _, r := range h.chain {
		if !slices.Contains(skip, r) {
			h.m.Mark(r)
		}
	}
	h.m.lazySweep = true
	h.m.Sweep()
	if !h.m.Sweeping() || h.m.sw.at > uintptr(h.chain[lazyUnswept]) {
		t.Fatalf("the lazy sweep is on %v, its cursor at %d, past live cell %d", h.m.Sweeping(), h.m.sw.at, h.chain[lazyUnswept])
	}
}

func (h *lazyHeap) intact(t *testing.T, what string, refs ...Ref) {
	for _, r := range refs {
		i := slices.Index(h.chain, r)
		if c := h.m.Cell(r); c.Tag != 1 || binary.LittleEndian.Uint32(h.m.Body(r)) != uint32(1000+i) {
			t.Fatalf("%s: cell %d has tag %d, stamp %d", what, r, c.Tag, binary.LittleEndian.Uint32(h.m.Body(r)))
		}
	}
	if err := checkFreeLists(h.m); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

// What the program does to the bitmaps while the sweep is under way does not change what it frees:
// an old cell a runtime keeps although it died (Unmark) and a cell only a pin kept, unpinned since,
// survive it, as they would an eager sweep.
func TestLazySweepKeepsWhatThePauseFoundLive(t *testing.T) {
	h := newLazyHeap(t, true, lazyUnswept+2)
	kept, pinned := h.chain[lazyUnswept], h.chain[lazyUnswept+1]
	h.m.Pin(pinned)
	h.collect(t, pinned)
	h.m.Unmark(kept)
	h.m.Unpin(pinned)
	h.m.FinishSweep()
	h.intact(t, "generational", kept, pinned)

	h = newLazyHeap(t, false, lazyUnswept+1)
	pinned = h.chain[lazyUnswept]
	h.m.Pin(pinned)
	h.collect(t, pinned)
	h.m.Unpin(pinned)
	h.m.FinishSweep()
	h.intact(t, "default mode", pinned)
}

// A cell freed before the sweep reaches it goes on no free list: the sweep frees it with the dead
// cells around it, once.
func TestLazySweepFreeUnswept(t *testing.T) {
	for _, gen := range []bool{false, true} {
		h := newLazyHeap(t, gen, lazyUnswept+2)
		h.collect(t)
		dead := h.chain[lazyUnswept]
		before := h.m.freeBytes
		h.m.Free(dead)
		if h.m.freeBytes != before || h.m.Cell(dead).Tag != TagFree {
			t.Fatalf("gen %v: freeing an unswept cell listed %d bytes, left tag %d", gen, h.m.freeBytes-before, h.m.Cell(dead).Tag)
		}
		h.m.FinishSweep()
		h.intact(t, fmt.Sprintf("gen %v", gen), h.chain[lazyUnswept-1], h.chain[lazyUnswept+1])
		h.m.Walk(func(ref Ref, c *CellHeader) bool {
			if ref == dead {
				t.Fatalf("gen %v: the freed cell %d still starts a block", gen, dead)
			}
			return ref < dead
		})
	}
}

// A young cell only its pin kept is old once the pause kept it, so freed before the sweep reaches it,
// it is in no young memory: the sweep frees it with the dead cells after it as one block, which the
// next minor collection must not split, or the dead cells' headers would be cells again.
func TestLazySweepFreeUnsweptPinned(t *testing.T) {
	h := newLazyHeap(t, true, lazyUnswept+2)
	pinned := h.chain[lazyUnswept]
	h.m.Pin(pinned)
	h.collect(t, pinned)
	if !h.m.IsMarked(pinned) || h.m.Cell(pinned).GCFlags&FlagOld == 0 {
		t.Fatalf("the pause left the cell its pin kept young (flags %#x)", h.m.Cell(pinned).GCFlags)
	}
	h.m.Free(pinned)
	h.m.FinishSweep()
	h.m.BeginMinor()
	h.m.SweepMinor()
	var live []Ref
	h.m.Walk(func(ref Ref, c *CellHeader) bool {
		if c.Tag != TagFree {
			live = append(live, ref)
		}
		return true
	})
	want := slices.Delete(slices.Clone(h.chain), lazyUnswept, lazyUnswept+1)
	if !slices.Equal(live, want) {
		t.Fatalf("the heap's cells are %v, want %v", live, want)
	}
	h.intact(t, "after a minor collection", want...)
}

// An allocation while the sweep is under way takes a block the sweep frees for it, not the frontier.
func TestLazySweepAllocates(t *testing.T) {
	h := newLazyHeap(t, false, 12)
	h.collect(t)
	front := h.m.frontier()
	for range 1500 {
		if _, err := h.m.Alloc(1, 200); err != nil {
			t.Fatal(err)
		}
	}
	if h.m.frontier() != front {
		t.Fatalf("the frontier moved from %d to %d with free blocks left to sweep", front, h.m.frontier())
	}
	if h.m.sw.at <= uintptr(h.chain[lazyUnswept]) {
		t.Fatalf("the allocations swept nothing: cursor %d", h.m.sw.at)
	}
	h.m.FinishSweep()
	h.intact(t, "after allocating", h.chain...)
}

// A sweep step is asked for once the program has allocated markStepAlloc, though the blocks it
// allocates from are the ones the sweep frees for it, and the heap does not grow.
//
// Ablate: drop sweepLazy's lowering of the trigger by what it frees — no step is asked for.
func TestLazySweepStepsByAllocation(t *testing.T) {
	h := newLazyHeap(t, false, 24)
	h.collect(t)
	if h.m.HeapPressure() {
		t.Fatal("a step is asked for right after the pause")
	}
	const body = 200
	for n := uintptr(0); n <= markStepAlloc; n += body {
		if _, err := h.m.Alloc(1, body); err != nil {
			t.Fatal(err)
		}
	}
	if !h.m.Sweeping() {
		t.Fatal("the sweep ended: the heap is too small for the test")
	}
	if !h.m.HeapPressure() {
		t.Fatalf("no step asked for after %d bytes allocated", markStepAlloc)
	}
}

// The trigger a lazy sweep sets at its end comes from what the collection left live, as an eager
// sweep's does: what the program allocated meanwhile is the next collection's to free. Counted in,
// it made a collection that freed most of the heap look futile, and the back-off set the next mark's
// end past the room the arena had: a 32 MB JavaScript heap with 20 MB live ran out of memory.
//
// Ablate: pass liveHeap() to setTrigger in endLazySweep.
func TestLazySweepTriggerFromLive(t *testing.T) {
	lazy, eager := newLazyHeap(t, false, 24), newLazyHeap(t, false, 24)
	lazy.collect(t)
	eager.m.BeginCollection()
	for _, r := range eager.chain {
		eager.m.Mark(r)
	}
	eager.m.Sweep()
	alloc := func(m *Memory) {
		for range 1000 {
			if _, err := m.Alloc(1, 200); err != nil {
				t.Fatal(err)
			}
		}
	}
	alloc(lazy.m)
	if !lazy.m.Sweeping() {
		t.Fatal("the sweep ended: the heap is too small for the test")
	}
	lazy.m.FinishSweep()
	alloc(eager.m)
	if lazy.m.gcNextAt != eager.m.gcNextAt {
		t.Fatalf("the lazy sweep's trigger is %d, the eager one's %d", lazy.m.gcNextAt, eager.m.gcNextAt)
	}
}

// Room for more than the frontier has left comes, during a lazy sweep, from the garbage the sweep has
// yet to free, as an allocation in Go does: a kernel's large string asked for it in a 16 MB arena
// whose sweep had covered a fifth of its span, and ran out of memory.
//
// Ablate: return roomTail(need) at once in roomBuffer — ErrOutOfMemory.
func TestLazySweepRoom(t *testing.T) {
	m := New(8<<20, 1<<12)
	var live []Ref
	for range 2 * sweepChunk / 56 {
		live = append(live, mustAlloc(t, m, 1, 48))
	}
	for range 3 << 20 / 56 {
		mustAlloc(t, m, 1, 48)
	}
	for m.frontier() < 7<<20 {
		live = append(live, mustAlloc(t, m, 1, 48))
	}
	m.BeginCollection()
	for _, r := range live {
		m.Mark(r)
	}
	m.lazySweep = true
	m.Sweep()
	if !m.Sweeping() {
		t.Fatal("no lazy sweep")
	}
	front := m.frontier()
	const need = 2 << 20
	if err := m.Room(need); err != nil {
		t.Fatal(err)
	}
	if next, end := m.heapNext(), m.bufferEnd(); next+need > end || m.frontier() != front {
		t.Fatalf("room for %d: buffer [%d, %d), frontier %d, was %d", need, next, end, m.frontier(), front)
	}
	m.FinishSweep()
}

// A lazy sweep ends before the program has allocated past the trigger its end sets, as an eager
// sweep's heap never passes its own, though the program allocates inline at the frontier, as a
// kernel does, and no allocation of its sweeps a chunk. Stepped only every markStepAlloc, the sweep
// let a 16 MB arena with 13 MB live grow to 15.3 MB, and an array's 2 MB of storage ran out of
// memory before a collection could run.
//
// Ablate: return the base span from sweepStepSpan and markStepAlloc on from sweepStepAt — the arena
// runs out of memory mid-sweep.
func TestLazySweepEndsWithinTrigger(t *testing.T) {
	defer SetMarkPacingForTest(64<<10, 1<<10)()
	m := New(8<<20, 1<<12)
	var live []Ref
	for m.frontier() < 5<<20 {
		live = append(live, mustAlloc(t, m, 1, 48))
		mustAlloc(t, m, 1, 48)
	}
	m.BeginCollection()
	for _, r := range live {
		m.Mark(r)
	}
	m.lazySweep = true
	m.Sweep()
	if !m.Sweeping() {
		t.Fatal("no lazy sweep")
	}
	const total = 1 << 10
	steps := 0
	for m.Sweeping() {
		if m.HeapPressure() {
			m.SweepStep()
			steps++
			continue
		}
		if next := m.heapNext(); next+total <= uintptr(*m.hdrU64(HdrHeapLimit)) {
			*m.cellAt(next) = CellHeader{Tag: 1, Size: total}
			m.setHeapNext(next + total)
		} else if err := m.Room(total); err != nil {
			t.Fatalf("after %d steps, heap %d: %v", steps, m.liveHeap(), err)
		}
	}
	if steps < 2 {
		t.Fatalf("the sweep took %d steps", steps)
	}
	if m.liveHeap() > m.gcNextAt {
		t.Fatalf("the heap is %d at the sweep's end, past the trigger %d its end set", m.liveHeap(), m.gcNextAt)
	}
}
