package mem

// An AllocationObserver is told of the allocation that crosses each of its steps, as V8's
// AllocationObserver is. It is called inside the allocation, so it must neither allocate in the
// memory nor collect, nor change the observer.
type AllocationObserver interface {
	// Step is told of the allocation that crosses a step: the cell made at ref, of size bytes (its
	// header's Size); or,
	// with size 0, the first cell the inline allocators are about to make in the room they were
	// given (Room), at ref, the soon object V8's observer may be told of. It returns the bytes to the
	// next step.
	Step(ref Ref, size uint32) (next uintptr)
	// Made is told of the cell a Step of size 0 named once the memory next looks: its size, or 0
	// when no cell was made there.
	Made(ref Ref, size uint32)
}

// allocObserver is the observer's state. The bytes counted are every cell's whole size: Go's
// allocations as they are made, the inline allocators' as the cursor's advance past mark, which
// moves to the cursor whenever Go looks (obsCount) or moves it elsewhere (moveHeapNext). The step
// left is then at the address mark+left, which caps the inline allocators' ceiling (setHeapLimit),
// so the bump that would cross it misses into Go's alloc, which counts it and steps; or into the
// room their kernels ask for (Room), which steps for the cell they make first (soon) and grants
// them the room past the step. The refill batch stays off while one observes (fillLABBatch): the
// inline allocators moving the buffer on to its next block would leave the step behind.
type allocObserver struct {
	o          AllocationObserver
	mark, left uintptr
	soon       Ref
}

// ObserveAllocations has the memory step o for the allocation that crosses each step, the first
// first bytes from now, as V8's AddAllocationObserver does; nil stops it.
func (m *Memory) ObserveAllocations(o AllocationObserver, first uintptr) {
	if m.obs.o != nil {
		m.obsCount()
	}
	m.settleLAB()
	m.obs = allocObserver{o: o, mark: m.heapNext(), left: max(first, 8)}
	m.setHeapLimit(m.limBase)
}

// allocObserved is alloc, counted toward the observer's step.
func (m *Memory) allocObserved(tag uint8, bodyBytes uint32, zero bool) (Ref, error) {
	m.obsCount()
	ref, err := m.allocCell(tag, bodyBytes, zero)
	m.obs.mark = m.heapNext()
	if err != nil {
		return 0, err
	}
	size := m.cellAt(uintptr(ref)).Size
	if total := uintptr(size) + m.prefix; total < m.obs.left {
		m.obs.left -= total
	} else {
		m.obs.left = m.obsStep(ref, size)
	}
	m.setHeapLimit(m.limBase)
	return ref, nil
}

// obsRoom counts the room Room readies toward the step. When the inline allocators would cross it
// there, the cell they make first, at the cursor, is the step's, and the room is theirs past it.
func (m *Memory) obsRoom(need uintptr) {
	m.obsCount()
	if need < m.obs.left {
		return
	}
	m.obs.soon = Ref(m.heapNext() + m.prefix)
	m.obs.left = m.obsStep(m.obs.soon, 0) + need
}

// obsStep steps the observer, unobserved itself, and returns the bytes to its next step.
func (m *Memory) obsStep(ref Ref, size uint32) uintptr {
	o := m.obs.o
	m.obs.o = nil
	next := o.Step(ref, size)
	m.obs.o = o
	return max(next, 8)
}

// obsCount counts toward the step the bytes the inline allocators bumped since the observer last
// looked, and looks again: at the cell a room's step named too, made if the cursor passed its
// header in the same buffer.
func (m *Memory) obsCount() {
	next := m.heapNext()
	if s := m.obs.soon; s != 0 {
		m.obs.soon = 0
		var size uint32
		if uintptr(s) >= m.obs.mark+m.prefix && uintptr(s) < next {
			size = m.cellAt(uintptr(s)).Size
		}
		m.obs.o.Made(s, size)
	}
	if next > m.obs.mark {
		m.obs.left -= min(next-m.obs.mark, m.obs.left)
	}
	m.obs.mark = next
}

// obsCap is the inline allocators' ceiling n, below the observer's next step.
func (m *Memory) obsCap(n uintptr) uintptr {
	if m.obs.o != nil && n > m.obs.mark && n-m.obs.mark > m.obs.left {
		return (m.obs.mark + m.obs.left) &^ 7
	}
	return n
}

// moveHeapNext moves the cursor to n, away from the bytes before it: those the inline allocators
// bumped since the observer last looked count first, and the step left is then n's.
func (m *Memory) moveHeapNext(n uintptr) {
	if m.obs.o == nil {
		m.setHeapNext(n)
		return
	}
	m.obsCount()
	m.obs.mark = n
	m.setHeapNext(n)
	m.setHeapLimit(m.limBase)
}
