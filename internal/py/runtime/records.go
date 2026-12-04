package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Records (docs/56 §7.44 step 9b): Python's small fixed cells (iterators, ranges, slices, bound
// methods, descriptors, callables, aliases, dict views, complex numbers) are shared elements cells
// holding only Values. Element 0 is the record's variant (a model.Rec* id), the rest its fields; a
// raw integer field is an int Value, whatever its width.

func (r *Runtime) newRecord(variant uint8, fields ...Value) (mem.Ref, error) {
	n := uint32(len(fields) + 1)
	e, err := r.heap.NewElements(n, n, value.ElemFmtHoley)
	if err != nil {
		return 0, err
	}
	ref := mem.Ref(e)
	r.setElem(ref, 0, rawInt(int64(variant)))
	for i, f := range fields {
		r.setElem(ref, i+1, f)
	}
	return ref, nil
}

// rawInt carries a Go integer in a record field; unlike Int it may be outside the small range,
// because Python never sees it.
func rawInt(n int64) Value { return Value{Kind: model.KInt, Payload: uint64(n)} }

func (r *Runtime) variant(ref mem.Ref) uint8            { return uint8(r.elemAt(ref, 0).Payload) }
func (r *Runtime) field(ref mem.Ref, i int) Value       { return r.elemAt(ref, i+1) }
func (r *Runtime) setField(ref mem.Ref, i int, v Value) { r.setElem(ref, i+1, v) }
func (r *Runtime) intField(ref mem.Ref, i int) int64    { return int64(r.field(ref, i).Payload) }
func (r *Runtime) nfields(ref mem.Ref) int              { return r.tupleLen(ref) - 1 }

// setIntField stores a raw integer. When the field holds no counted value there is nothing to count.
func (r *Runtime) setIntField(ref mem.Ref, i int, n int64) {
	off := value.ElemSlotsOff + mem.SlotSize*(i+1)
	if mayCount(r.m.ReadU64(ref, off)) {
		r.setField(ref, i, rawInt(n))
		return
	}
	r.m.WriteU64(ref, off, model.KInt)
	r.m.WriteU64(ref, off+8, uint64(n))
}
