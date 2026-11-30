package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// newResult is a new plain object of the running realm of layout l (value.ResultKeys), its data
// properties holding vals in order, as the VM's newResult makes it: of %Object.prototype%, with the
// shape the realm publishes for the layout. With no room in the allocation buffer the path ends for
// Go to make some, and the kernel runs again.
func newResult(b *kbuild.B, l int, vals ...kbuild.Pair) kbuild.V {
	total := (uint64(mem.CellHeaderSize) + uint64(value.PlainBodySize(value.PlainCap(len(vals)))) + 7) &^ 7
	obj := b.Load64(b.Const(0), mem.HdrHeapNext)
	b.If(b.GtU(b.Add(obj, b.Const(total)), b.Load64(b.Const(0), mem.HdrHeapLimit)), func() { b.Room(b.Const(total)) })
	b.Store64(b.Const(0), mem.HdrHeapNext, b.Add(obj, b.Const(total)))
	b.Store64(obj, 0, b.Const(uint64(value.TagObject)|total<<32))
	for off := int32(8); off < int32(total); off += 8 {
		b.Store64(obj, off, b.Const(0))
	}
	zero := b.Const(0)
	slot := value.ResultSlot(l)
	b.Store32(obj, cellBody+value.ObjCountOff, b.Const(uint64(len(vals))))
	b.Store32(obj, cellBody+value.ObjProtoOff, b.Load32(b.Const(0), mem.HdrObjectProto))
	b.Store32(obj, cellBody+value.ObjShapeOff, b.Load32(realmSlot(b, slot, zero), cellBody))
	for i, v := range vals {
		e := int32(cellBody + value.ObjEntriesOff + i*value.PropEntrySize)
		b.Store32(obj, e+value.PropNameOff, b.Load32(realmSlot(b, slot+1+uint32(i), zero), cellBody))
		b.Store32(obj, e+value.PropFlagsOff, b.Const(uint64(value.DefaultDataAttrs)))
		b.Store64(obj, e+value.PropValueOff, v.Kind)
		b.Store64(obj, e+value.PropValueOff+8, v.Payload)
	}
	return obj
}
