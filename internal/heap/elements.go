package heap

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// SetElemFmt stamps an elements cell's format code, leaving the rest of Aux alone. Aux is metadata
// the collector never traces, so no write barrier.
func (h *Heap) SetElemFmt(elemsRef uint32, fmt uint16) {
	c := h.Mem.Cell(mem.Ref(elemsRef))
	c.Aux = (c.Aux &^ value.ElemFmtAuxMask) | value.ElemAux(fmt)
}

// NewElements allocates a 16-byte-slot elements cell of format fmt holding length elements in room
// for capacity, its slack [length, capacity) holes.
func (h *Heap) NewElements(capacity, length uint32, fmt uint16) (uint32, error) {
	ref, err := h.Mem.Alloc(value.TagElements, value.ElemBodySize(capacity))
	if err != nil {
		return 0, err
	}
	return h.initElements(ref, capacity, length, fmt), nil
}

// NewStorage is NewElements of a vector that is storage another cell owns, no object of its own
// (mem.AllocStorage).
func (h *Heap) NewStorage(capacity, length uint32, fmt uint16) (uint32, error) {
	ref, err := h.Mem.AllocStorage(value.TagElements, value.ElemBodySize(capacity))
	if err != nil {
		return 0, err
	}
	return h.initElements(ref, capacity, length, fmt), nil
}

func (h *Heap) initElements(ref mem.Ref, capacity, length uint32, fmt uint16) uint32 {
	e := uint32(ref)
	h.Mem.WriteU32(ref, value.ElemLengthOff, length)
	h.Mem.WriteU32(ref, value.ElemCapOff, capacity)
	h.SetElemFmt(e, fmt)
	for i := length; i < capacity; i++ {
		h.Mem.WriteSlot(ElemAddr(e, i), value.Hole.Pair())
	}
	return e
}

// MarkCell marks an internal-data cell reached without an owning object (a bare elements cell) and
// schedules its outgoing refs.
func (t *Tracer) MarkCell(ref uint32) {
	if t.Marked(mem.Ref(ref)) {
		return
	}
	t.Mark(mem.Ref(ref))
	t.MarkInternalCell(ref)
}

// Drain traces everything scheduled with MarkPush or MarkCell.
func (t *Tracer) Drain() {
	if t.Sink != nil {
		buf := t.buf
		t.buf = t.buf[:0]
		for _, v := range buf {
			t.Sink(v)
		}
		return
	}
	for n := len(t.buf); n > 0; n = len(t.buf) {
		next := t.buf[n-1]
		t.buf = t.buf[:n-1]
		if t.hasRules && next.Kind < ruleKinds {
			if r := t.rules[next.Kind]; r != KindDispatch {
				t.TableEdges++
				switch r {
				case KindLeaf:
					continue
				case KindMark:
					t.Mark(mem.Ref(next.Payload))
					continue
				case KindCell:
					t.MarkCell(uint32(next.Payload))
					continue
				case KindObject:
					next = value.NewObject(uint32(next.Payload))
				case KindBoxed:
					next = value.Value{Kind: value.KindBox, Payload: next.Payload}
				}
			}
		}
		t.MarkOne(next)
	}
}
