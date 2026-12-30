package mem

import (
	"sync/atomic"
)

// RoomAgain is Room for a kernel that ran out of room after bumping from start, and runs again from
// where it began: what it made there is lost, so it readies room for that and need bytes more, and at
// least twice last, the room the call's previous such request asked for (0 at its first). A kernel
// that makes many cells one after another, a split's pieces, then runs a number of times logarithmic
// in what it makes, not once per free block too small to hold it all, each left full of pieces made
// for nothing. It returns the room it asked for, the call's next last.
func (m *Memory) RoomAgain(need, start, last uintptr) (uintptr, error) {
	room := need
	if next := m.heapNext(); next > start {
		room += next - start
	}
	room = max(room, 2*last)
	return room, m.Room(room)
}

// HeapNext is where the inline allocators bump from next, the start a RoomAgain names.
func (m *Memory) HeapNext() uintptr { return m.heapNext() }

// Room readies a memory's inline allocators, which only bump, for need bytes more (docs/80): what an
// allocation of them in Go readies Go's allocator for. The births log moves into the births list, a
// paced ceiling below them is lifted until CloseRoom (the collection it stands for is asked for,
// AttnGC, as a Go allocation past the trigger asks for it), and a buffer that cannot hold them gives way to a free
// block that can or to the tail, grown, and an allocation observer's step they would cross is taken
// there (obsRoom). While allocation is black the allocators allocate until CloseRoom, which marks
// what they made. A memory with cell prefixes but no births log has no inline allocation.
func (m *Memory) Room(need uintptr) error {
	if m.prefix != 0 && !m.birthLog {
		return ErrNoInlineAlloc
	}
	m.syncFree()
	m.flushBirthLog()
	need = align8(need)
	if need > 1<<32-8 {
		m.reserveOpen = true
		return ErrOutOfMemory
	}
	if m.liveHeap()+need >= m.gcNextAt && atomic.LoadUint32(&m.attnReq)&AttnGC == 0 {
		m.SetAttention(AttnGC)
	}
	if m.heapNext()+need > m.bufferEnd() {
		if err := m.roomBuffer(need); err != nil {
			return err
		}
	}
	if m.obs.o != nil {
		m.obsRoom(need)
	}
	if m.allocBlack {
		// The cells the allocators make are marked by a walk of the bytes they bump, so they take
		// none off the free lists, whose heads Go keeps until CloseRoom.
		m.roomBlack = true
		m.roomStart = m.heapNext()
		if m.freeArena != 0 {
			for g := range m.roomHeads {
				h := m.freeArena + 4*uintptr(g)
				m.roomHeads[g] = *m.u32At(h)
				*m.u32At(h) = 0
			}
		}
		*m.hdrU64(HdrPrefixLimit) = uint64(min(m.obsCap(m.bufferEnd()), 1<<32-8))
		return nil
	}
	m.roomLifted = m.prefix == 0
	m.setHeapLimit(m.bufferEnd())
	return nil
}

// roomBuffer makes the allocation buffer one that holds need bytes: a free block that does, or the
// tail, grown. A lazy sweep under way frees more blocks first, as for an allocation in Go (alloc): a
// chunk at a time, allocSweepChunks of them, then the whole sweep when the frontier has no room for
// need. Failing with garbage the sweep had yet to free left a kernel's large string out of memory in
// a 16 MB arena whose sweep had covered a fifth of its span.
func (m *Memory) roomBuffer(need uintptr) error {
	for chunks := 0; ; chunks++ {
		if sz, ref, ok := m.takeLABBlock(uint32(need)); ok {
			m.installLAB(ref, sz)
			m.fillLABBatch()
			return nil
		}
		switch {
		case !m.sw.on || chunks >= allocSweepChunks && m.frontier()+need <= m.limit():
			return m.roomTail(need)
		case chunks < allocSweepChunks:
			if m.sweepLazy(m.sw.at + sweepChunk) {
				m.endLazySweep()
			}
		default:
			m.FinishSweep()
		}
	}
}

// roomTail makes the tail the allocation buffer, its backing grown to hold need bytes.
func (m *Memory) roomTail(need uintptr) error {
	if m.labEnd() != 0 {
		if m.top+need > m.limit() {
			m.reserveOpen = true
			return ErrOutOfMemory
		}
		m.retireLAB()
	}
	next := m.heapNext()
	if next+need > m.limit() {
		m.reserveOpen = true
		return ErrOutOfMemory
	}
	if next+need > uintptr(len(m.mem)) && !m.grow(next+need) {
		m.reserveOpen = true
		return ErrOutOfMemory
	}
	return nil
}

// CloseRoom ends what Room opened while allocation was black, after one run of the code it opened
// it for: the cells the inline allocators bumped since are marked, the free lists come back behind
// what that code freed onto them, and the allocators stop again.
func (m *Memory) CloseRoom() {
	if m.roomLifted {
		m.roomLifted = false
		m.publishLimit(m.bufferEnd())
	}
	if !m.roomBlack {
		return
	}
	m.roomBlack = false
	for off := m.roomStart; off < m.heapNext(); {
		ref := off + m.prefix
		m.Mark(Ref(ref))
		off = ref + uintptr(m.cellAt(ref).Size)
	}
	if m.freeArena != 0 {
		for g, saved := range m.roomHeads {
			link := m.freeArena + 4*uintptr(g)
			for *m.u32At(link) != 0 {
				link = uintptr(*m.u32At(link)) + FreeLinkOff
			}
			*m.u32At(link) = saved
		}
	}
	m.flushBirthLog()
	m.setHeapLimit(m.bufferEnd())
}
