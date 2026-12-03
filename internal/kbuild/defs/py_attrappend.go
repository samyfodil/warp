package defs

import (
	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(mutating(kbuild.Def{Name: "PyAttrAppend", Build: pyAttrAppend}, 1, model.KObj))
}

// pyExtTotal is a property extension cell's block, its prefix included.
const pyExtTotal = (mem.CellPrefixSize + mem.CellHeaderSize + value.ExtBodySize + 7) &^ 7

// PyEntryFlags are the flags of an instance's entry a store appends (py/runtime dictEntryFlags).
const PyEntryFlags = value.PropWritable | value.PropEnumerable | value.PropConfigurable

// pyAttrAppend is the attribute template's store that appends (pySetAttr), past the receiver's
// direct block: Arg(0) the arena offset of the shaped PyICInstStore cache entry (an int), Arg(1) the
// instance, of the shape before the entry's append, Arg(2) the value. The entry is appended as
// heap.AppendShaped does it, in the extension cell the chain has for it or a fresh one at its end,
// the value counted one more, and the instance takes the entry's shape. A box, an instance a cache
// holds as a prototype link (ObjAppendProto), one not of a plain object cell's size, and one with a
// property index or one the append would give one (PropHashThreshold) decline.
func pyAttrAppend(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(3)), b.Decline)
	e := b.Zext32(b.Arg(0).Payload)
	b.If(b.Ne(b.Arg(1).Kind, b.Const(model.KObj)), b.Decline)
	obj := b.Zext32(b.Arg(1).Payload)
	v := b.Arg(2)
	b.If(b.Eq(v.Kind, b.Const(value.KindBox)), b.Decline)
	b.If(b.Ne(b.Load32(obj, cellBody+value.ObjShapeOff), b.Load32(e, value.PyICPrevOff)), b.Decline)
	b.If(b.NonZero(b.And(b.Load32(obj, cellBody+value.ObjFlagsOff), b.Const(uint64(value.ObjAppendProto)))), b.Decline)
	count := b.Load32(obj, cellBody+value.ObjCountOff)
	b.If(b.GeU(b.Add(count, b.Const(1)), b.Const(heap.PropHashThreshold)), b.Decline)
	b.If(b.Ne(b.Load32(obj, 4), b.Const(heap.PlainObjCellTotal)), b.Decline)
	direct := b.Const(value.DirectProps)
	b.If(b.LtU(count, direct), b.Decline)
	first := b.Load32(obj, cellBody+value.ObjNextOff)
	b.If(b.And2(b.NonZero(first), b.NonZero(b.Load32(first, cellBody+value.ExtHashOff))), b.Decline)
	j := b.Sub(count, direct)
	block, at := b.ShrU(j, 3), b.And(j, b.Const(value.ExtProps-1))
	// The walk to the block's cell: link is the address of the word that names it (0: one to come).
	link := b.Var(b.Add(obj, b.Const(cellBody+value.ObjNextOff)))
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		next := b.Load32(link.Get(), 0)
		b.If(b.Or2(b.Eq(i.Get(), block), b.Zero(next)), l.Break)
		link.Set(b.Add(next, b.Const(cellBody+value.ExtNextOff)))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	cell := b.Var(b.Load32(link.Get(), 0))
	b.If(b.Zero(cell.Get()), func() {
		b.If(b.Or2(b.Ne(i.Get(), block), b.NonZero(at)), b.Decline)
		p := pyBlocks(b, b.Const(pyExtTotal))[0]
		b.Store64(p, 0, b.Const(uint64(mem.TagPrefix)))
		ext := b.Add(p, b.Const(mem.CellPrefixSize))
		b.Store64(ext, 0, b.Const(uint64(value.TagPropExt)|uint64(pyExtTotal-mem.CellPrefixSize)<<32))
		// The whole body, as Go's allocator gives it: a block off a free list still holds a dead
		// cell's entries, which the appends to come would read as the values they overwrite.
		for off := int32(0); off < value.ExtBodySize; off += 8 {
			b.Store64(ext, cellBody+off, b.Const(0))
		}
		b.Store32(link.Get(), 0, ext)
		cell.Set(ext)
	})
	ent := b.Add(cell.Get(), b.Add(b.Mul(at, b.Const(value.PropEntrySize)), b.Const(cellBody+value.ExtEntriesOff)))
	pyIncRef(b, v.Kind, b.Zext32(v.Payload))
	b.Store32(ent, value.PropNameOff, b.Load32(e, value.PyICKeyOff))
	b.Store32(ent, value.PropFlagsOff, b.Const(PyEntryFlags))
	b.Store64(ent, value.PropValueOff, v.Kind)
	b.Store64(ent, value.PropValueOff+8, v.Payload)
	b.Store32(obj, cellBody+value.ObjCountOff, b.Add(count, b.Const(1)))
	b.Store32(obj, cellBody+value.ObjShapeOff, b.Load32(e, value.PyICAuxOff))
	b.AnswerKind(model.KNone, b.Const(0))
}
