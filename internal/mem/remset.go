package mem

import "unsafe"

// The remembered set lives in the arena (docs/95): a pinned TagRemSet cell whose body is the refs of
// the cells remembered, a u32 each, its cursor and end at HdrRemSet and its first ref's offset at
// HdrRemBase, so machine code pushes a cell as Barrier does. Barrier grows the buffer when the cursor
// reaches the end; while the arena has no room for a bigger one, it lists the cell in remSpill.

// remSetMin is the slots of the first buffer.
const remSetMin = 1024

func (m *Memory) remBase() uintptr { return uintptr(uint32(*m.hdrU64(HdrRemBase))) }

// remSet is the buffer's refs, a view of the arena.
func (m *Memory) remSet() []Ref {
	base := m.remBase()
	n := (uintptr(uint32(*m.hdrU64(HdrRemSet))) - base) / 4
	if n == 0 {
		return nil
	}
	return unsafe.Slice((*Ref)(unsafe.Pointer(&m.mem[base])), n)
}

// setRemLen keeps the first n refs of the buffer.
func (m *Memory) setRemLen(n int) {
	w := m.hdrU64(HdrRemSet)
	*w = *w&^(1<<32-1) | uint64(m.remBase()+uintptr(4*n))
}

// dropRemSet forgets the buffer.
func (m *Memory) dropRemSet() {
	*m.hdrU64(HdrRemSet) = 0
	*m.hdrU64(HdrRemBase) = 0
}

// remPush puts ref at the cursor of the buffer, whose HdrRemSet word w has room.
func (m *Memory) remPush(w uint64, ref Ref) {
	*(*Ref)(unsafe.Pointer(&m.mem[uint32(w)])) = ref
	*m.hdrU64(HdrRemSet) = w + 4
	m.cellAt(uintptr(ref)).GCFlags |= FlagRemembered
}

// remember puts the old cell at ref, not yet remembered, in the remembered set.
func (m *Memory) remember(ref Ref) {
	if w := *m.hdrU64(HdrRemSet); uint32(w) < uint32(w>>32) {
		m.remPush(w, ref)
		return
	}
	grown := m.growRemSet()
	h := m.cellAt(uintptr(ref))
	if h.GCFlags&(FlagOld|FlagRemembered) != FlagOld {
		return // the allocation's lazy sweep made the cell young again
	}
	if !grown {
		h.GCFlags |= FlagRemembered
		m.remSpill = append(m.remSpill, ref)
		return
	}
	m.remPush(*m.hdrU64(HdrRemSet), ref)
}

// growRemSet moves the remembered set to a buffer twice the size of what it and the spill list hold,
// the spill list's refs moved in; false when the arena has no room for it. The old buffer is
// unpinned for the collector to free, its bytes left as they are until then.
func (m *Memory) growRemSet() bool {
	slots := max(remSetMin, 2*(len(m.remSet())+len(m.remSpill)))
	ref, err := m.alloc(TagRemSet, uint32(4*slots), false)
	if err != nil {
		return false
	}
	m.Pin(ref)
	// The allocation may have ended a lazy sweep, which cleared the set: copy what it holds now.
	body := uintptr(ref) + cellHeaderSize
	to := unsafe.Slice((*Ref)(unsafe.Pointer(&m.mem[body])), slots)
	n := copy(to, m.remSet())
	n += copy(to[n:], m.remSpill)
	m.remSpill = m.remSpill[:0]
	if old := m.remBase(); old != 0 {
		m.Unpin(Ref(old - cellHeaderSize))
	}
	*m.hdrU64(HdrRemSet) = uint64(body+uintptr(4*n)) | uint64(body+uintptr(4*slots))<<32
	*m.hdrU64(HdrRemBase) = uint64(body)
	return true
}

// Remembered returns the old cells stored into since the last collection, and every cell of the
// sealed prefix stored into since Tenure — the marker's extra trace roots. The slice is a view of the
// arena, good until the next Barrier or collection.
func (m *Memory) Remembered() []Ref {
	set := m.remSet()
	if len(m.remSpill) == 0 {
		return set
	}
	m.remJoin = append(append(m.remJoin[:0], set...), m.remSpill...)
	return m.remJoin
}

// clearRemembered empties the remembered set but for the sealed prefix's cells, which no marking
// reaches: only the set finds what they hold. Its cells are live: a cell leaves the set as it is
// freed (forget), and a collection that sweeps begins with only the prefix's (BeginCollection) or
// keeps every cell in it marked (a minor one).
func (m *Memory) clearRemembered() {
	set := m.remSet()
	kept := 0
	for _, ref := range set {
		if uintptr(ref) < m.tenureBase {
			set[kept] = ref
			kept++
			continue
		}
		m.cellAt(uintptr(ref)).GCFlags &^= FlagRemembered
	}
	m.setRemLen(kept)
	spill := m.remSpill
	m.remSpill = spill[:0]
	for _, ref := range spill {
		switch w := *m.hdrU64(HdrRemSet); {
		case uintptr(ref) >= m.tenureBase:
			m.cellAt(uintptr(ref)).GCFlags &^= FlagRemembered
		case uint32(w) < uint32(w>>32):
			m.remPush(w, ref)
		default:
			m.remSpill = append(m.remSpill, ref)
		}
	}
}

// Forget takes the cell at ref out of the remembered set, if it is in it: what it holds no longer
// keeps anything (its owner died).
func (m *Memory) Forget(ref Ref) {
	if m.cellAt(uintptr(ref)).GCFlags&FlagRemembered != 0 {
		m.forget(ref)
	}
}

// forget takes ref out of the remembered set: the cell dies. The set is scanned from its end, where
// the cells remembered last are; it holds what was stored into since the last collection.
func (m *Memory) forget(ref Ref) {
	m.cellAt(uintptr(ref)).GCFlags &^= FlagRemembered
	set := m.remSet()
	for i := len(set) - 1; i >= 0; i-- {
		if set[i] == ref {
			set[i] = set[len(set)-1]
			m.setRemLen(len(set) - 1)
			return
		}
	}
	for i := len(m.remSpill) - 1; i >= 0; i-- {
		if m.remSpill[i] == ref {
			last := len(m.remSpill) - 1
			m.remSpill[i] = m.remSpill[last]
			m.remSpill = m.remSpill[:last]
			return
		}
	}
}
