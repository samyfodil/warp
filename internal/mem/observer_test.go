package mem

import "testing"

// testObserver steps every step bytes, noting each step's size and each Made.
type testObserver struct {
	t     *testing.T
	m     *Memory
	step  uintptr
	steps []uint32
	refs  []Ref
	made  map[Ref]uint32
}

func (o *testObserver) Step(ref Ref, size uint32) uintptr {
	if size != 0 && o.m.cellAt(uintptr(ref)).Size != size {
		o.t.Errorf("step for a cell of %d bytes says %d", o.m.cellAt(uintptr(ref)).Size, size)
	}
	o.steps, o.refs = append(o.steps, size), append(o.refs, ref)
	return o.step
}

func (o *testObserver) Made(ref Ref, size uint32) { o.made[ref] = size }

func observe(t *testing.T, m *Memory, step uintptr) *testObserver {
	o := &testObserver{t: t, m: m, step: step, made: map[Ref]uint32{}}
	m.ObserveAllocations(o, step)
	return o
}

// TestObserverSteps: the observer gets the allocation that crosses each step, Go's cells and the
// inline allocators' counted alike; the inline bump that would cross a step misses into Go's alloc,
// which makes the crossing cell; with the observer gone the ceiling is the buffer's again.
func TestObserverSteps(t *testing.T) {
	defer SetPacedLimitForTest(false)()
	m := New(1<<22, 1<<16)
	o := observe(t, m, 1000)
	for i := range 21 { // 20 cells of 48 bytes are 960, the 21st crosses the step
		if _, err := m.Alloc(1, 48-cellHeaderSize); err != nil {
			t.Fatal(err)
		}
		if want := i / 20; len(o.steps) != want {
			t.Fatalf("after %d cells %d steps, want %d", i+1, len(o.steps), want)
		}
	}
	if n := inlineBumpUntilMiss(m, 64); n != 15 { // 15 make 960 of the next step
		t.Fatalf("inline cells before the step: %d, want 15", n)
	}
	if len(o.steps) != 1 {
		t.Fatalf("inline cells stepped: %v", o.steps)
	}
	if _, err := m.Alloc(1, 64-cellHeaderSize); err != nil || len(o.steps) != 2 || o.steps[1] != 64 {
		t.Fatalf("the missed inline cell: steps %v, %v", o.steps, err)
	}
	m.ObserveAllocations(nil, 0)
	if lim := uintptr(*m.hdrU64(HdrHeapLimit)); lim != uintptr(len(m.mem)) {
		t.Fatalf("limit %d with no observer, want the buffer end %d", lim, len(m.mem))
	}
}

// TestObserverRoom: room readied past the step steps for the cell the inline allocators make first,
// and is theirs whole; Made tells of that cell once Go next looks, or that none was made.
func TestObserverRoom(t *testing.T) {
	defer SetPacedLimitForTest(false)()
	m := New(1<<22, 1<<16)
	o := observe(t, m, 1000)
	at := Ref(m.heapNext())
	if err := m.Room(4096); err != nil {
		t.Fatal(err)
	}
	if len(o.steps) != 1 || o.steps[0] != 0 || o.refs[0] != at {
		t.Fatalf("room's step: sizes %v at %v, want one of 0 at %d", o.steps, o.refs, at)
	}
	if n := inlineBumpUntilMiss(m, 64); n < 4096/64 {
		t.Fatalf("%d inline cells fit the room of 4096 bytes", n)
	}
	if len(o.made) != 0 {
		t.Fatalf("made before Go looked: %v", o.made)
	}
	if _, err := m.Alloc(1, 48-cellHeaderSize); err != nil {
		t.Fatal(err)
	}
	if size, ok := o.made[at]; !ok || size != 64 {
		t.Fatalf("made %v, want the 64-byte cell at %d", o.made, at)
	}

	at = Ref(m.heapNext())
	if err := m.Room(1 << 20); err != nil {
		t.Fatal(err)
	}
	m.ObserveAllocations(nil, 0)
	if size, ok := o.made[at]; !ok || size != 0 {
		t.Fatalf("made %v, want none made at %d", o.made, at)
	}
}

// TestObserverBufferMove: the bytes the inline allocators bumped in a buffer count when Go moves the
// cursor away from it, and the step left is then counted from the new cursor.
func TestObserverBufferMove(t *testing.T) {
	defer SetPacedLimitForTest(false)()
	m, _, _ := labFixture(t, 400)
	if m.labEnd() == 0 {
		t.Fatal("no interior buffer")
	}
	observe(t, m, 1<<20)
	n := inlineBumpUntilMiss(m, 64)
	if n == 0 {
		t.Fatal("no inline cell fit the buffer")
	}
	m.retireLAB()
	if want := uintptr(1<<20 - 64*n); m.obs.left != want || m.obs.mark != m.heapNext() {
		t.Fatalf("after the buffer's %d cells: left %d mark %d, want %d at the cursor %d", n, m.obs.left, m.obs.mark, want, m.heapNext())
	}
	if lim, want := uintptr(*m.hdrU64(HdrHeapLimit)), min(uintptr(len(m.mem)), (m.heapNext()+m.obs.left)&^7); lim != want {
		t.Fatalf("limit %d, want %d: the step at %d or the backing's end", lim, want, m.heapNext()+m.obs.left)
	}
}
