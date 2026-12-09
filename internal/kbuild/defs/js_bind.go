package defs

import (
	"math"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "FunctionPrototypeBind", Core: true, JS: []kbuild.Binding{{Holder: "Function.prototype", Name: "bind"}},
		Build: functionBind})
}

// The cells a bind bumps in one block, at these offsets from its start: the function object, the
// bound this's box, the bound cell, then the bound arguments and the name.
const (
	bindFnTotal    = (mem.CellHeaderSize + value.FuncObjBodySize + 7) &^ 7
	bindBox        = bindFnTotal
	bindBoxTotal   = (mem.CellHeaderSize + value.BoxBodySize + 7) &^ 7
	bindCell       = bindBox + bindBoxTotal
	bindCellTotal  = (mem.CellHeaderSize + value.BoundBodySize + 7) &^ 7
	bindArgs       = bindCell + bindCellTotal
	bindNamePrefix = "bound "
)

// functionBind is Function.prototype.bind(thisArg, ...args) of a function whose first two own
// properties are its data length, a Number above -1 and below 2^31, and its data name, a flat ASCII
// string, as a function's own are made: the bound function BoundFunctionCreate makes, of the target's
// prototype, its length the target's truncated less the arguments bound (not below 0) and its name
// "bound " and the target's. Reading them runs no code. Any other receiver is the Go builtin's.
//
// A function born with its length and name deferred (value.FuncFlagLazyMeta) has them in its native
// table entry (mem.FnTabBindOff) once the Go builtin's first bind of it noted them there; till then,
// and past the table, it is the Go builtin's. Every other function's object has room for
// two direct entries, and one past its count is named 0 (heap.RemoveEntry clears the one it vacates),
// so the names alone tell its own length and name: a
// private entry is never named either, and a deleted one holds 0, which is no string and, as a
// length, the 0 Go gives a function with none. A proxy owns no property, so its prototype, which a
// trap would answer, is never read. A length of a kind other than Number holds a payload below 2^32
// (a ref, a boolean, 0), which read as a Number is below 1 and truncates to the 0 Go gives a length
// that is not a Number.
func functionBind(b *kbuild.B) {
	other := func() { whole(b, uint64(coreout.WholeFunctionPrototypeBind)) }
	wholeAnswer(b)
	t := b.Recv()
	b.If(b.Ne(t.Kind, b.Const(value.KindFunction)), other)
	target := objRef(b, t.Payload)
	lengthKey := b.Load32(b.Const(0), mem.HdrLengthKey)
	n, name := b.Var(b.Const(0)), b.Var(b.Const(0))
	lazy := b.Var(b.Const(0))
	fcell := b.Load32(target, objCell)
	b.If(b.And2(b.NonZero(fcell), b.Eq(b.Load8(fcell, 0), b.Const(uint64(value.TagFuncCell)))), func() {
		lazy.Set(b.And(b.Load32(fcell, cellBody+value.FuncFlagsOff), b.Const(uint64(value.FuncFlagLazyMeta))))
	})
	b.IfElse(b.NonZero(lazy.Get()), func() {
		idx := b.Load32(fcell, cellBody+value.FuncTargetOff)
		tab := b.Load64(b.Const(0), mem.HdrFnTable)
		b.If(b.GeU(idx, b.ShrU(tab, 32)), other)
		meta := b.Load64(b.Add(b.Zext32(tab), b.Shl(idx, mem.FnTabEntryShift)), mem.FnTabBindOff)
		b.If(b.Zero(b.ShrU(meta, 32)), other)
		n.Set(b.Zext32(meta))
		name.Set(b.ShrU(meta, 32))
	}, func() {
		b.If(b.LtU(b.Load32(target, 4), b.Const(bindFnTotal)), other)
		e0 := b.Add(target, b.Const(cellBody+value.ObjEntriesOff))
		data := func(e, key kbuild.V) kbuild.Pair {
			b.If(b.Ne(b.Load32(e, value.PropNameOff), key), other)
			b.If(b.NonZero(b.And(b.Load32(e, value.PropFlagsOff), b.Const(uint64(value.PropAccessor)))), other)
			return kbuild.Pair{Kind: b.Load64(e, value.PropValueOff), Payload: b.Load64(e, value.PropValueOff+8)}
		}
		lenBits := arrNumBits(b, data(e0, lengthKey))
		b.If(b.NotC(b.And2(b.FLt(b.Const(math.Float64bits(-1)), lenBits), b.FLt(lenBits, b.Const(math.Float64bits(1<<31))))), other)
		n.Set(b.F2I(lenBits))
		nv := data(b.Add(e0, b.Const(value.PropEntrySize)), b.Load32(b.Const(0), mem.HdrNameKey))
		b.If(b.Ne(nv.Kind, b.Const(value.KindString)), other)
		name.Set(objRef(b, nv.Payload))
	})
	b.If(b.Eq(b.Load8(name.Get(), 0), b.Const(uint64(value.TagConsString))), func() {
		b.If(b.NonZero(b.Load32(name.Get(), consRight)), other)
		name.Set(b.Load32(name.Get(), consLeft))
	})
	b.If(b.NotC(isASCII(b, name.Get())), other)

	nargs := b.Var(b.Const(0))
	b.If(b.GtU(b.Argc(), b.Const(1)), func() { nargs.Set(b.Sub(b.Argc(), b.Const(1))) })
	length := b.Var(b.Const(0))
	b.If(b.GtU(n.Get(), nargs.Get()), func() { length.Set(b.Sub(n.Get(), nargs.Get())) })
	argsTotal := b.Add(b.Shl(nargs.Get(), 4), b.Const(elemCellBase))
	nameBytes := b.Load32(name.Get(), cellBody)
	strLen := b.Add(nameBytes, b.Const(uint64(len(bindNamePrefix))))
	fixed := b.Add(argsTotal, b.Const(bindArgs))
	need := b.Add(fixed, b.And(b.Add(strLen, b.Const(strBytes+7)), b.Const(^uint64(7))))
	fn := b.Load64(b.Const(0), mem.HdrHeapNext)
	b.If(b.GtU(b.Add(fn, need), b.Load64(b.Const(0), mem.HdrHeapLimit)), func() { b.Room(need) })
	b.Store64(b.Const(0), mem.HdrHeapNext, b.Add(fn, fixed))

	str := allocASCIIUnchecked(b, strLen)
	at := b.Add(str, b.Const(strBytes))
	for i := 0; i < len(bindNamePrefix); i++ {
		b.Store8(at, int32(i), b.Const(uint64(bindNamePrefix[i])))
	}
	copyBytes(b, b.Add(at, b.Const(uint64(len(bindNamePrefix)))), b.Add(name.Get(), b.Const(strBytes)), nameBytes)

	box := b.Add(fn, b.Const(bindBox))
	b.Store64(box, 0, b.Const(uint64(value.TagValueBox)|bindBoxTotal<<32))
	b.Store64(box, cellBody, b.Const(value.KindUndefined))
	b.Store64(box, cellBody+8, b.Const(0))
	b.If(b.NonZero(b.Argc()), func() {
		a := b.Arg(0)
		b.Store64(box, cellBody, a.Kind)
		b.Store64(box, cellBody+8, a.Payload)
	})

	args := b.Add(fn, b.Const(bindArgs))
	b.Store64(args, cellBody+value.ElemLengthOff, b.Or(b.Shl(nargs.Get(), 32), nargs.Get()))
	b.Store64(args, cellBody+value.ElemFlagsOff, b.Const(0))
	header := b.Var(b.Or(b.Shl(argsTotal, 32), b.Const(uint64(value.ElemTagWord(value.ElemFmtPacked)))))
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), nargs.Get()), l.Break)
		a := b.ArgAt(b.Add(i.Get(), b.Const(1)))
		slot := b.Add(args, b.Shl(i.Get(), 4))
		b.Store64(slot, elemCellBase, a.Kind)
		b.Store64(slot, elemCellBase+8, a.Payload)
		b.IfElse(b.Eq(a.Kind, b.Const(value.KindSmi)), func() {
			b.Store64(slot, elemCellBase, b.Const(value.KindNumber))
			b.Store64(slot, elemCellBase+8, arrNumBits(b, a))
		}, func() {
			b.If(b.Ne(a.Kind, b.Const(value.KindNumber)), func() {
				header.Set(b.Or(header.Get(), b.Const(uint64(value.ElemFmtHoleyBit)<<value.ElemFmtTagShift)))
			})
		})
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.Store64(args, 0, header.Get())

	cell := b.Add(fn, b.Const(bindCell))
	b.Store64(cell, 0, b.Const(uint64(value.TagBound)|bindCellTotal<<32))
	b.Store32(cell, cellBody+value.BoundTargetOff, target)
	b.Store32(cell, cellBody+value.BoundThisOff, box)
	b.Store32(cell, cellBody+value.BoundArgsOff, args)
	b.Store32(cell, cellBody+value.BoundBodySize, b.Const(0))

	b.Store64(fn, 0, b.Const(uint64(value.TagObject)|bindFnTotal<<32))
	for off := int32(8); off < bindFnTotal; off += 8 {
		b.Store64(fn, off, b.Const(0))
	}
	b.Store32(fn, cellBody+value.ObjCountOff, b.Const(2))
	b.Store32(fn, cellBody+value.ObjProtoOff, b.Load32(target, cellBody+value.ObjProtoOff))
	b.Store32(fn, objCell, cell)
	b.Store32(fn, cellBody+value.ObjEntriesOff+value.PropNameOff, lengthKey)
	b.Store32(fn, cellBody+value.ObjEntriesOff+value.PropFlagsOff, b.Const(uint64(value.PropConfigurable)))
	b.Store64(fn, cellBody+value.ObjEntriesOff+value.PropValueOff, b.Const(value.KindNumber))
	b.Store64(fn, cellBody+value.ObjEntriesOff+value.PropValueOff+8, b.I2F(length.Get()))
	e := int32(cellBody + value.ObjEntriesOff + value.PropEntrySize)
	b.Store32(fn, e+value.PropNameOff, b.Load32(b.Const(0), mem.HdrNameKey))
	b.Store32(fn, e+value.PropFlagsOff, b.Const(uint64(value.PropConfigurable)))
	b.Store64(fn, e+value.PropValueOff, b.Const(value.KindString))
	b.Store64(fn, e+value.PropValueOff+8, str)
	b.AnswerKind(value.KindFunction, fn)
}
