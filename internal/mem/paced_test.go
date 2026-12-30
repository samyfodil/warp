package mem

import "testing"

// inlineBumpUntilMiss allocates cells of total bytes the way the lowered tiers' inline allocator does
// (HdrHeapNext against HdrHeapLimit, no Go call) and stops at the first miss, returning how many fit.
func inlineBumpUntilMiss(m *Memory, total uintptr) int {
	n := 0
	for {
		next, lim := m.heapNext(), uintptr(*m.hdrU64(HdrHeapLimit))
		if next+total > lim {
			return n
		}
		*m.cellAt(next) = CellHeader{Tag: 1, Size: uint32(total)}
		m.setHeapNext(next + total)
		n++
	}
}

// TestPacedLimitMissesAtTheTrigger: the inline allocator misses exactly where the heap reaches the
// collection trigger, in both buffer states, so its service exit is where the collector runs.
func TestPacedLimitMissesAtTheTrigger(t *testing.T) {
	defer SetYoungBudgetForTest(4096)()
	t.Run("tail", func(t *testing.T) {
		m := New(1<<22, 1<<16)
		if m.HeapPressure() {
			t.Fatal("pressure on a fresh heap")
		}
		n := inlineBumpUntilMiss(m, 64)
		if n == 0 || !m.HeapPressure() {
			t.Fatalf("inline bump of %d cells stopped without reaching the trigger (pressure %v)", n, m.HeapPressure())
		}
		if lim := uintptr(*m.hdrU64(HdrHeapLimit)); lim >= uintptr(len(m.mem)) {
			t.Fatalf("limit %d is the buffer end %d: not paced", lim, len(m.mem))
		}
		m.setHeapNext(m.heapNext() - 64)
		if m.HeapPressure() {
			t.Fatal("pressure one cell before the miss: the limit is below the trigger, so the inline path exits early")
		}
	})
	t.Run("interior", func(t *testing.T) {
		m, _, _ := labFixture(t, 400) // a 25 KB reclaimed run becomes the buffer
		if m.labEnd() == 0 {
			t.Fatal("no interior buffer")
		}
		n := inlineBumpUntilMiss(m, 64)
		if !m.HeapPressure() || m.heapNext()+64 > m.labEnd() && n*64 >= int(m.labEnd()-m.top) {
			t.Fatalf("interior bump of %d cells: pressure %v, cursor %d, buffer end %d", n, m.HeapPressure(), m.heapNext(), m.labEnd())
		}
		if uintptr(*m.hdrU64(HdrHeapLimit)) >= m.labEnd() {
			t.Fatal("the interior buffer's limit is its block end: not paced")
		}
	})
}

// TestPacedLimitHoldsPastTheTrigger: the cells the service of a paced miss allocates, and a Room a
// kernel opens, cross the trigger without lifting the ceiling, so the next inline allocation misses
// and its exit collects. DeferPacing, for an exit that cannot, lifts it until the next sweep.
//
// Ablate: lift past the trigger in publishLimit (drop its m.prefix == 0 case), in allocCell (drop its
// m.prefix != 0 guard), or keep Room's lift after CloseRoom.
func TestPacedLimitHoldsPastTheTrigger(t *testing.T) {
	defer SetYoungBudgetForTest(4096)()
	m := New(1<<22, 1<<16)
	missing := func(when string) {
		t.Helper()
		if n := inlineBumpUntilMiss(m, 64); n != 0 {
			t.Fatalf("%s: %d inline cells past the trigger", when, n)
		}
	}
	inlineBumpUntilMiss(m, 64)
	for range 2 { // the service of one instruction: an array and its elements
		if _, err := m.Alloc(1, 56); err != nil {
			t.Fatal(err)
		}
	}
	missing("after the service")
	if err := m.Room(1 << 12); err != nil {
		t.Fatal(err)
	}
	if lim := uintptr(*m.hdrU64(HdrHeapLimit)); lim != m.bufferEnd() {
		t.Fatalf("in a Room the limit is %d, want the buffer end %d", lim, m.bufferEnd())
	}
	m.CloseRoom()
	missing("after the Room")
	m.DeferPacing()
	if lim := uintptr(*m.hdrU64(HdrHeapLimit)); lim != m.bufferEnd() {
		t.Fatalf("deferred: limit %d, want the buffer end %d", lim, m.bufferEnd())
	}
	m.Sweep() // nothing marked: everything is reclaimed and the trigger is set afresh
	if lim := uintptr(*m.hdrU64(HdrHeapLimit)); lim >= m.bufferEnd() {
		t.Fatalf("after a sweep the limit %d is the buffer end again: not repaced", lim)
	}
}

// TestPacedLimitFutile: a sweep that leaves the heap past its own trigger paces nothing, or every
// inline allocation would collect again for nothing.
//
// Ablate: drop setTrigger's m.unpaced.
func TestPacedLimitFutile(t *testing.T) {
	defer SetYoungBudgetForTest(4096)()
	m := New(1<<20, 1<<12)
	alloc := func() Ref {
		ref, err := m.Alloc(1, 1000)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	for range 180 { // garbage enough that the sweep is not futile, which would raise the trigger
		alloc()
	}
	for m.liveHeap() < m.gcHiWater+180<<10+1<<12 {
		m.Pin(alloc())
	}
	m.Sweep()
	if !m.HeapPressure() {
		t.Fatalf("no pressure: live %d, trigger %d", m.liveHeap(), m.gcNextAt)
	}
	if n := inlineBumpUntilMiss(m, 64); n == 0 {
		t.Fatal("the inline allocators miss at once after a sweep that could free nothing")
	}
}

// TestPacedLimitOff: with the knob off the limit is the buffer's end.
func TestPacedLimitOff(t *testing.T) {
	defer SetYoungBudgetForTest(4096)()
	defer SetPacedLimitForTest(false)()
	m := New(1<<22, 1<<16)
	if lim := uintptr(*m.hdrU64(HdrHeapLimit)); lim != m.bufferEnd() {
		t.Fatalf("knob off: limit %d, want the buffer end %d", lim, m.bufferEnd())
	}
}

// TestSweepClearsEveryMark: the bounded bitmap reset (finishSweep clears [heapBase, markHi) only) still
// leaves no mark behind, including one on the last cell below the frontier, after the backing has grown
// far past the live heap.
func TestSweepClearsEveryMark(t *testing.T) {
	m := New(1<<26, 1<<16)
	var refs []Ref
	for range 4000 {
		r, err := m.Alloc(1, 56)
		if err != nil {
			t.Fatal(err)
		}
		refs = append(refs, r)
	}
	for _, r := range []Ref{refs[0], refs[1234], refs[len(refs)-1]} {
		m.Mark(r)
	}
	m.Sweep()
	for w, bits := range m.markBits {
		if bits != 0 {
			t.Fatalf("mark word %d is %#x after a sweep", w, bits)
		}
	}
}

// fragmented fills the arena to frontier `to` with 64-byte cells and sweeps every other one away, so
// its free blocks are 64-byte holes, except 1500 cells from index runAt, all swept: one 96 KB run.
func fragmented(t *testing.T, m *Memory, to uintptr, runAt int) {
	t.Helper()
	var refs []Ref
	for m.frontier() < to {
		ref, err := m.Alloc(1, 48)
		if err != nil {
			t.Fatal(err)
		}
		refs = append(refs, ref)
	}
	for i, ref := range refs {
		if i%2 == 0 && (i < runAt || i >= runAt+1500) {
			m.Mark(ref)
		}
	}
	m.Sweep()
}

// pressesBeforeOOM allocates 1 KB cells, which no hole fits, until the heap is under pressure, and
// fails if an allocation fails first.
func pressesBeforeOOM(t *testing.T, m *Memory) {
	t.Helper()
	for !m.HeapPressure() {
		if _, err := m.Alloc(1, 1000); err != nil {
			t.Fatalf("%v with no pressure: frontier %d of cap %d, live %d, trigger %d, free %d", err, m.frontier(), m.cap, m.liveHeap(), m.gcNextAt, m.freeBytes)
		}
	}
}

// TestFragmentedHeapPresses: a heap whose free blocks are too small for what it allocates runs out of
// room with its live bytes under the trigger, as a Next.js server's arena did. The trigger a sweep
// sets fits in the room, so the heap presses for a collection first: with the room at the frontier,
// near the cap, and in an allocation buffer the sweep made of a freed run.
//
// Ablate: drop the room cap from finishSweep, and each allocates to ErrOutOfMemory unpressed.
func TestFragmentedHeapPresses(t *testing.T) {
	defer SetYoungBudgetForTest(4096)()
	t.Run("frontier", func(t *testing.T) {
		m := New(1<<22, 1<<12)
		fragmented(t, m, m.heapBase+3*(m.cap-m.heapBase)/4, 1<<30)
		pressesBeforeOOM(t, m)
	})
	t.Run("near_the_cap", func(t *testing.T) {
		m := New(1<<22, 1<<12)
		fragmented(t, m, m.limit()-1<<12, 1<<30)
		pressesBeforeOOM(t, m)
	})
	t.Run("buffer", func(t *testing.T) {
		m := New(1<<22, 1<<12)
		fragmented(t, m, m.limit()-64, int((m.cap-m.heapBase)/128))
		if m.labEnd() == 0 {
			t.Fatal("the swept run did not become the allocation buffer")
		}
		pressesBeforeOOM(t, m)
	})
}
