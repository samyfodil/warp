package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "ArrayBufferResize", Core: true, JS: []kbuild.Binding{{Holder: "ArrayBuffer.prototype", Name: "resize"}}, Build: arrayBufferResize})
	kbuild.Register(kbuild.Def{Name: "ArrayBufferTransfer", Core: true, JS: []kbuild.Binding{{Holder: "ArrayBuffer.prototype", Name: "transfer"}},
		Build: func(b *kbuild.B) { arrayBufferTransfer(b, coreout.WholeArrayBufferTransfer, true, false) }})
	kbuild.Register(kbuild.Def{Name: "ArrayBufferTransferToFixedLength", Core: true, JS: []kbuild.Binding{{Holder: "ArrayBuffer.prototype", Name: "transferToFixedLength"}},
		Build: func(b *kbuild.B) { arrayBufferTransfer(b, coreout.WholeArrayBufferTransferToFixedLength, false, false) }})
	kbuild.Register(kbuild.Def{Name: "ArrayBufferTransferToImmutable", Core: true, JS: []kbuild.Binding{{Holder: "ArrayBuffer.prototype", Name: "transferToImmutable"}},
		Build: func(b *kbuild.B) { arrayBufferTransfer(b, coreout.WholeArrayBufferTransferToImmutable, false, true) }})
	kbuild.Register(kbuild.Def{Name: "ArrayBufferSlice", Core: true, JS: []kbuild.Binding{{Holder: "ArrayBuffer.prototype", Name: "slice"}}, Build: arrayBufferSlice})
	kbuild.Register(kbuild.Def{Name: "ArrayBufferSliceToImmutable", Core: true, JS: []kbuild.Binding{{Holder: "ArrayBuffer.prototype", Name: "sliceToImmutable"}}, Build: arrayBufferSliceToImmutable})
}

const abAwkward = uint64(value.ABDetached | value.ABImmutable | value.ABExternal)

// allocArrayBuffer is a new ArrayBuffer object of the running realm, of byteLength bytes over a cell
// reserving reserve bytes, with the flags and max byte length given, and the address of its byte 0.
// Its bytes from copied on are zeroed; the first copied are for the caller to write. More than
// taNewMax reserved bytes is big's, which ends the run.
func allocArrayBuffer(b *kbuild.B, byteLength, reserve, flags, maxLen, copied kbuild.V, big func()) (obj, data kbuild.V) {
	b.If(b.GtU(reserve, b.Const(taNewMax)), big)
	abTotal := b.And(b.Add(reserve, b.Const(mem.CellHeaderSize+value.ABHeaderSize+7)), b.Const(^uint64(7)))
	total := b.Add(abTotal, b.Const(exoObjTotal))
	obj = b.Load64(b.Const(0), mem.HdrHeapNext)
	b.If(b.GtU(b.Add(obj, total), b.Load64(b.Const(0), mem.HdrHeapLimit)), func() { b.Room(total) })
	b.Store64(b.Const(0), mem.HdrHeapNext, b.Add(obj, total))
	ab := b.Add(obj, b.Const(exoObjTotal))
	initExoObj(b, obj, b.Load32(realmSlot(b, value.RealmABProtoSlot, b.Const(0)), cellBody), ab)
	b.Store64(ab, 0, b.Or(b.Shl(abTotal, 32), b.Const(uint64(value.TagArrayBuffer))))
	data = b.Add(ab, b.Const(cellBody+value.ABDataOff))
	zeroBytes(b, b.Add(data, copied), b.Sub(b.Add(ab, abTotal), b.Add(data, copied)))
	b.Store64(ab, cellBody+value.ABByteLenOff, b.Or(byteLength, b.Shl(flags, 32)))
	b.Store32(ab, cellBody+value.ABMaxByteLenOff, maxLen)
	return obj, data
}

// arrayBufferResize is resize(newLength) of a resizable buffer: the bytes the new length exposes are
// zeroed. A length that is not a Number in range, a buffer that is detached or not resizable, and a
// length over the maximum are the Go builtin's.
func arrayBufferResize(b *kbuild.B) {
	which := uint64(coreout.WholeArrayBufferResize)
	wholeAnswer(b)
	numericArgOrWhole(b, 0, which)
	ab := thisArrayBuffer(b, "ArrayBuffer.prototype.resize")
	flags := b.Load32(ab, cellBody+value.ABFlagsOff)
	b.If(b.Zero(b.And(flags, b.Const(uint64(value.ABResizable)))), func() { whole(b, which) })
	b.If(b.NonZero(b.And(flags, b.Const(uint64(value.ABDetached)))), func() { whole(b, which) })
	n := jsIntArg(b, 0, b.Const(0)) // a negative one is over the maximum, as an unsigned word
	b.If(b.GtU(n, b.Load32(ab, cellBody+value.ABMaxByteLenOff)), func() { whole(b, which) })
	old := b.Load32(ab, cellBody+value.ABByteLenOff)
	b.If(b.GtU(n, old), func() {
		data := b.Add(ab, b.Const(cellBody+value.ABDataOff))
		zeroBytes(b, b.Add(data, old), b.Sub(n, old))
	})
	b.Store32(ab, cellBody+value.ABByteLenOff, n)
	b.AnswerKind(value.KindUndefined, b.Const(0))
}

// arrayBufferTransfer is transfer, transferToFixedLength and transferToImmutable: the bytes move to
// a new buffer of the length given (default the current one), resizable like the source when keep,
// immutable when immutable, and the source is detached. A length that is not a Number in range, a
// source that is detached, immutable or not the arena's, and a buffer of more than taNewMax bytes
// are the Go builtin's.
func arrayBufferTransfer(b *kbuild.B, which uint64, keep, immutable bool) {
	wholeAnswer(b)
	numericArgOrWhole(b, 0, which)
	method := "ArrayBuffer.prototype.transfer"
	switch {
	case immutable:
		method = "ArrayBuffer.prototype.transferToImmutable"
	case !keep:
		method = "ArrayBuffer.prototype.transferToFixedLength"
	}
	ab := thisArrayBuffer(b, method)
	flags := b.Load32(ab, cellBody+value.ABFlagsOff)
	b.If(b.NonZero(b.And(flags, b.Const(abAwkward))), func() { whole(b, which) })
	old := b.Load32(ab, cellBody+value.ABByteLenOff)
	n := jsIntArg(b, 0, old) // a negative one is over every limit, as an unsigned word
	newFlags := b.Var(b.Const(0))
	reserve := b.Var(n)
	maxLen := b.Var(n)
	if keep {
		b.If(b.NonZero(b.And(flags, b.Const(uint64(value.ABResizable)))), func() {
			m := b.Load32(ab, cellBody+value.ABMaxByteLenOff)
			b.If(b.GtU(n, m), func() { whole(b, which) })
			newFlags.Set(b.Const(uint64(value.ABResizable)))
			reserve.Set(m)
			maxLen.Set(m)
		})
	}
	if immutable {
		newFlags.Set(b.Const(uint64(value.ABImmutable)))
	}
	b.Poll()
	copied := b.Var(n)
	b.If(b.GtU(n, old), func() { copied.Set(old) })
	out, data := allocArrayBuffer(b, n, reserve.Get(), newFlags.Get(), maxLen.Get(), copied.Get(), func() { whole(b, which) })
	copyBytes(b, data, b.Add(ab, b.Const(cellBody+value.ABDataOff)), copied.Get())
	b.Store32(ab, cellBody+value.ABFlagsOff, b.Or(flags, b.Const(uint64(value.ABDetached))))
	b.Store32(ab, cellBody+value.ABByteLenOff, b.Const(0))
	b.AnswerKind(value.KindObject, out)
}

// arrayBufferSliceToImmutable is sliceToImmutable(start, end): the bytes from start up to end,
// each relative to the length, in a new immutable buffer. An index that would run code to convert,
// a source that is detached or not the arena's, and more than taNewMax bytes are the Go builtin's.
func arrayBufferSliceToImmutable(b *kbuild.B) {
	which := uint64(coreout.WholeArrayBufferSliceToImmutable)
	wholeAnswer(b)
	numericArgOrWhole(b, 0, which)
	numericArgOrWhole(b, 1, which)
	ab := thisArrayBuffer(b, "ArrayBuffer.prototype.sliceToImmutable")
	flags := b.Load32(ab, cellBody+value.ABFlagsOff)
	b.If(b.NonZero(b.And(flags, b.Const(uint64(value.ABDetached|value.ABExternal)))), func() { whole(b, which) })
	n := b.Load32(ab, cellBody+value.ABByteLenOff)
	start := relativeArg(b, 0, n, b.Const(0))
	end := relativeArg(b, 1, n, n)
	count := b.Var(b.Const(0))
	b.If(b.Gt(end, start), func() { count.Set(b.Sub(end, start)) })
	b.Poll()
	out, data := allocArrayBuffer(b, count.Get(), count.Get(), b.Const(uint64(value.ABImmutable)), count.Get(), count.Get(), func() { whole(b, which) })
	copyBytes(b, data, b.Add(b.Add(ab, b.Const(cellBody+value.ABDataOff)), start), count.Get())
	b.AnswerKind(value.KindObject, out)
}

// arrayBufferSlice is slice(start, end): the bytes from start up to end, each relative to the length,
// in a new buffer of the realm's %ArrayBuffer%. A buffer whose species constructor may be another (a
// property of its own, another prototype, or the realm's species protector tripped), an index that
// would run code to convert, a source that is detached or not the arena's, and more than taNewMax
// bytes are the Go builtin's.
func arrayBufferSlice(b *kbuild.B) {
	which := uint64(coreout.WholeArrayBufferSlice)
	wholeAnswer(b)
	numericArgOrWhole(b, 0, which)
	numericArgOrWhole(b, 1, which)
	ab := thisArrayBuffer(b, "ArrayBuffer.prototype.slice")
	flags := b.Load32(ab, cellBody+value.ABFlagsOff)
	b.If(b.NonZero(b.And(flags, b.Const(uint64(value.ABDetached|value.ABExternal)))), func() { whole(b, which) })
	obj := b.And(b.Recv().Payload, b.Const(0xffffffff))
	zero := b.Const(0)
	b.If(b.Zero(b.Load32(realmSlot(b, value.RealmABSpeciesSlot, zero), cellBody)), func() { whole(b, which) })
	b.If(b.Ne(b.Load32(obj, cellBody+value.ObjProtoOff), b.Load32(realmSlot(b, value.RealmABProtoSlot, zero), cellBody)), func() { whole(b, which) })
	b.If(b.NonZero(b.Load32(obj, cellBody+value.ObjCountOff)), func() { whole(b, which) })
	n := b.Load32(ab, cellBody+value.ABByteLenOff)
	start := relativeArg(b, 0, n, b.Const(0))
	end := relativeArg(b, 1, n, n)
	count := b.Var(b.Const(0))
	b.If(b.Gt(end, start), func() { count.Set(b.Sub(end, start)) })
	b.Poll()
	out, data := allocArrayBuffer(b, count.Get(), count.Get(), b.Const(0), count.Get(), count.Get(), func() { whole(b, which) })
	copyBytes(b, data, b.Add(b.Add(ab, b.Const(cellBody+value.ABDataOff)), start), count.Get())
	b.AnswerKind(value.KindObject, out)
}
