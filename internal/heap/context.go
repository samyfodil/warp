package heap

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// AllocContext allocates a closure context of n slots under parent (0 = none), every slot undefined
// (docs/72).
func (h *Heap) AllocContext(parent uint32, n uint16) (uint32, error) {
	ref, err := h.Mem.Alloc(value.TagContext, value.CtxBodySize(n))
	if err != nil {
		return 0, err
	}
	h.Mem.WriteU32(ref, value.CtxParentOff, parent)
	h.Mem.WriteU32(ref, value.CtxLenOff, uint32(n))
	for i := range n {
		h.Mem.WriteSlot(ref+mem.CellHeaderSize+mem.Ref(value.CtxSlotOff(i)), value.Undefined.Pair())
	}
	return uint32(ref), nil
}

// CopyContext allocates a copy of the context at ref: the same parent and slot values.
func (h *Heap) CopyContext(ref uint32) (uint32, error) {
	n := h.ContextLen(ref)
	cp, err := h.Mem.Alloc(value.TagContext, value.CtxBodySize(n))
	if err != nil {
		return 0, err
	}
	h.Mem.WriteU32(cp, value.CtxParentOff, h.ContextParent(ref))
	h.Mem.WriteU32(cp, value.CtxLenOff, uint32(n))
	for i := range n {
		h.Mem.WriteSlot(cp+mem.CellHeaderSize+mem.Ref(value.CtxSlotOff(i)), h.ReadContextSlot(ref, i).Pair())
	}
	return uint32(cp), nil
}

// ContextParent is the enclosing context of the context at ref, 0 at the outermost.
func (h *Heap) ContextParent(ref uint32) uint32 {
	return h.Mem.ReadU32(mem.Ref(ref), value.CtxParentOff)
}

// ContextLen is the slot count of the context at ref.
func (h *Heap) ContextLen(ref uint32) uint16 {
	return uint16(h.Mem.ReadU32(mem.Ref(ref), value.CtxLenOff))
}

// ReadContextSlot is slot i of the context at ref.
func (h *Heap) ReadContextSlot(ref uint32, i uint16) value.Value {
	return value.FromPair(h.Mem.ReadSlot(mem.Ref(ref) + mem.CellHeaderSize + mem.Ref(value.CtxSlotOff(i))))
}

// WriteContextSlot stores v into slot i of the context at ref, through the write barrier (a tenured
// context may receive a young value) and the refcount hook, as WriteBox does.
func (h *Heap) WriteContextSlot(ref uint32, i uint16, v value.Value) {
	h.Mem.Barrier(mem.Ref(ref))
	at := mem.Ref(ref) + mem.CellHeaderSize + mem.Ref(value.CtxSlotOff(i))
	if h.Count != nil {
		h.Count(value.FromPair(h.Mem.ReadSlot(at)), v)
	}
	h.Mem.WriteSlot(at, v.Pair())
}
