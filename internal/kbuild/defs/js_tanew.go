package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "TypedArraySlice", Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: "slice"}}, Build: typedArraySlice})
	kbuild.Register(kbuild.Def{Name: "TypedArrayToReversed", Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: "toReversed"}}, Build: typedArrayToReversed})
	kbuild.Register(kbuild.Def{Name: "TypedArrayWith", Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: "with"}}, Build: typedArrayWith})
}

// taNewMax is the most bytes a kernel's new ArrayBuffer holds; a bigger one is the Go builtin's, which
// clears it in chunks that poll.
const taNewMax = 1 << 20

const (
	taCellTotal  = (mem.CellHeaderSize + value.TABodySize + 7) &^ 7
	taCellHeader = uint64(value.TagTypedArray) | taCellTotal<<32
)

// realmSlot is the address of word slot of the running realm's cell (value.RealmProtoCellSize) plus
// 4*i, for the load at cellBody.
func realmSlot(b *kbuild.B, slot uint32, i kbuild.V) kbuild.V {
	return b.Add(b.Load32(b.Const(0), mem.HdrRealmProtos), b.Add(b.Shl(i, 2), b.Const(uint64(4*slot))))
}

// taDefaultSpecies is whether TypedArraySpeciesCreate of the typed array object obj of kind k makes
// one of kind k with no code run: the realm's species protector stands, obj has no own properties and
// its prototype is the realm's prototype of the kind, whose constructor's prototype is %TypedArray%.
func taDefaultSpecies(b *kbuild.B, obj, k kbuild.V) kbuild.C {
	zero := b.Const(0)
	ok := b.Var(b.Const(0))
	b.If(b.NonZero(b.Load32(realmSlot(b, value.RealmTASpeciesSlot, zero), cellBody)), func() {
		proto := b.Load32(realmSlot(b, value.RealmTAProtoSlot, k), cellBody)
		ctor := b.Load32(realmSlot(b, value.RealmTACtorSlot, k), cellBody)
		ta := b.Load32(realmSlot(b, value.RealmTypedArraySlot, zero), cellBody)
		b.If(b.And2(b.Eq(b.Load32(obj, cellBody+value.ObjProtoOff), proto), b.Zero(b.Load32(obj, cellBody+value.ObjCountOff))), func() {
			b.If(b.Eq(b.Load32(ctor, cellBody+value.ObjProtoOff), ta), func() { ok.Set(b.Const(1)) })
		})
	})
	return b.NonZero(ok.Get())
}

// initExoObj makes the exotic object cell at obj, its prototype proto and its internal cell cell, as
// mem.Alloc and newObjectSized would: every other word of its body zero.
func initExoObj(b *kbuild.B, obj, proto, cell kbuild.V) {
	b.Store64(obj, 0, b.Const(exoObjHeader))
	for off := int32(8); off < exoObjTotal; off += 8 {
		b.Store64(obj, off, b.Const(0))
	}
	b.Store32(obj, cellBody+value.ObjProtoOff, proto)
	b.Store32(obj, objCell, cell)
}

// taProto is the running realm's prototype of typed arrays of kind k.
func taProto(b *kbuild.B, k kbuild.V) kbuild.V {
	return b.Load32(realmSlot(b, value.RealmTAProtoSlot, k), cellBody)
}

// allocTypedArray is a new typed array object of kind k, the running realm's, of n elements of width
// bytes over a new ArrayBuffer of its own, and the address of its element 0: the bytes are for the
// caller to write, every one. More than taNewMax bytes is big's, which ends the run.
func allocTypedArray(b *kbuild.B, k, n, width kbuild.V, big func()) (obj, data kbuild.V) {
	return allocTypedArrayOf(b, k, taProto(b, k), n, width, big)
}

// allocTypedArrayOf is allocTypedArray's of the prototype proto.
func allocTypedArrayOf(b *kbuild.B, k, proto, n, width kbuild.V, big func()) (obj, data kbuild.V) {
	bytes := b.Mul(n, width)
	b.If(b.GtU(bytes, b.Const(taNewMax)), big)
	abTotal := b.And(b.Add(bytes, b.Const(mem.CellHeaderSize+value.ABHeaderSize+7)), b.Const(^uint64(7)))
	total := b.Add(abTotal, b.Const(2*exoObjTotal+taCellTotal))
	abObj := b.Load64(b.Const(0), mem.HdrHeapNext)
	b.If(b.GtU(b.Add(abObj, total), b.Load64(b.Const(0), mem.HdrHeapLimit)), func() { b.Room(total) })
	b.Store64(b.Const(0), mem.HdrHeapNext, b.Add(abObj, total))
	ab := b.Add(abObj, b.Const(exoObjTotal))
	taObj := b.Add(ab, abTotal)
	ta := b.Add(taObj, b.Const(exoObjTotal))
	zeroK := b.Const(0)
	initExoObj(b, abObj, b.Load32(realmSlot(b, value.RealmABProtoSlot, zeroK), cellBody), ab)
	b.Store64(ab, 0, b.Or(b.Shl(abTotal, 32), b.Const(uint64(value.TagArrayBuffer))))
	b.Store64(taObj, -8, b.Const(0))                  // the last word, which a small buffer's header shares
	b.Store64(ab, cellBody+value.ABByteLenOff, bytes) // and no flags
	b.Store32(ab, cellBody+value.ABMaxByteLenOff, bytes)
	initExoObj(b, taObj, proto, ta)
	b.Store64(ta, 0, b.Const(taCellHeader))
	for off := int32(8); off < taCellTotal; off += 8 {
		b.Store64(ta, off, b.Const(0))
	}
	b.Store32(ta, cellBody+value.TALengthOff, n)
	b.Store32(ta, cellBody+value.TABufferOff, abObj)
	b.Store32(ta, cellBody+value.TAKindOff, k)
	return taObj, b.Add(ab, b.Const(cellBody+value.ABDataOff))
}

// typedArraySlice is slice(start, end): the elements from start up to end, each relative to the
// length, copied as bytes into a new typed array of the kind. A species constructor that is not the
// kind's, an index that would run code to convert, and more than taNewMax bytes are the Go builtin's.
func typedArraySlice(b *kbuild.B) {
	which := uint64(coreout.WholeTypedArraySlice)
	wholeAnswer(b)
	numericArgOrWhole(b, 0, which)
	numericArgOrWhole(b, 1, which)
	t := taValidate(b, which, "TypedArray.prototype.slice")
	n := t.length.Get()
	start := relativeArg(b, 0, n, b.Const(0))
	end := relativeArg(b, 1, n, n)
	count := b.Var(b.Const(0))
	b.If(b.Gt(end, start), func() { count.Set(b.Sub(end, start)) })
	obj := b.And(b.Recv().Payload, b.Const(0xffffffff))
	b.If(b.NotC(taDefaultSpecies(b, obj, t.kind)), func() { whole(b, which) })
	b.Poll()
	out, dst := allocTypedArray(b, t.kind, count.Get(), t.width, func() { whole(b, which) })
	copyBytes(b, dst, taElemAt(b, t, start), b.Mul(count.Get(), t.width))
	b.AnswerKind(value.KindObject, out)
}

// typedArrayToReversed is toReversed(): a new typed array of the kind of the elements in reverse
// order. More than taNewMax bytes is the Go builtin's.
func typedArrayToReversed(b *kbuild.B) {
	which := uint64(coreout.WholeTypedArrayToReversed)
	wholeAnswer(b)
	t := taValidate(b, which, "TypedArray.prototype.toReversed")
	n := t.length.Get()
	b.Poll()
	out, dst := allocTypedArray(b, t.kind, n, t.width, func() { whole(b, which) })
	src := taElemAt(b, t, b.Const(0))
	for _, w := range []int{1, 2, 4, 8} {
		b.If(b.Eq(t.width, b.Const(uint64(w))), func() {
			i := b.Var(b.Const(0))
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.GeU(i.Get(), n), l.Break)
				from := b.Add(src, b.Mul(b.Sub(b.Sub(n, b.Const(1)), i.Get()), b.Const(uint64(w))))
				taStore(b, b.Add(dst, b.Mul(i.Get(), b.Const(uint64(w)))), w, taLoad(b, from, w))
				i.Set(b.Add(i.Get(), b.Const(1)))
			})
		})
	}
	b.AnswerKind(value.KindObject, out)
}

// typedArrayWith is with(index, value): a new typed array of the kind, the elements copied as bytes
// but at the index, relative to the length, value converted to the element. An index or value that
// would run code to convert, a value of the wrong numeric type, and more than taNewMax bytes are the
// Go builtin's.
func typedArrayWith(b *kbuild.B) {
	which := uint64(coreout.WholeTypedArrayWith)
	wholeAnswer(b)
	numericArgOrWhole(b, 0, which)
	t := taValidate(b, which, "TypedArray.prototype.with")
	n := t.length.Get()
	idx := b.Var(jsIntArg(b, 0, b.Const(0)))
	b.If(b.Lt(idx.Get(), b.Const(0)), func() { idx.Set(b.Add(idx.Get(), n)) })
	bigint := b.GeU(t.kind, b.Const(uint64(value.TABigInt64)))
	x := b.Var(b.Const(jsNaN))
	b.IfElse(b.LtU(b.Argc(), b.Const(2)), func() {
		b.If(bigint, func() { whole(b, which) })
	}, func() {
		a := b.Arg(1)
		x.Set(a.Payload)
		b.IfElse(bigint, func() {
			b.If(b.Ne(a.Kind, b.Const(value.KindBigInt)), func() { whole(b, which) })
			x.Set(bigIntLow64(b, b.And(a.Payload, b.Const(0xffffffff))))
		}, func() {
			b.If(b.Eq(a.Kind, b.Const(value.KindSmi)), func() { x.Set(b.I2F(a.Payload)) })
			b.If(b.NotC(b.Or2(b.Eq(a.Kind, b.Const(value.KindNumber)), b.Eq(a.Kind, b.Const(value.KindSmi)), b.Eq(a.Kind, b.Const(value.KindUndefined)))), func() {
				whole(b, which)
			})
			b.If(b.Eq(a.Kind, b.Const(value.KindUndefined)), func() { x.Set(b.Const(jsNaN)) })
		})
	})
	b.If(b.Or2(b.Lt(idx.Get(), b.Const(0)), b.Ge(idx.Get(), n)), func() { b.Raise("RangeError", "Invalid typed array index") })
	b.Poll()
	out, dst := allocTypedArray(b, t.kind, n, t.width, func() { whole(b, which) })
	copyBytes(b, dst, taElemAt(b, t, b.Const(0)), b.Mul(n, t.width))
	for kind := range value.TAKindCount {
		b.If(b.Eq(t.kind, b.Const(uint64(kind))), func() {
			raw := x.Get()
			if kind < value.TABigInt64 {
				raw = taEncode(b, kind, raw)
			}
			w := taWidths[kind]
			taStore(b, b.Add(dst, b.Mul(idx.Get(), b.Const(uint64(w)))), w, raw)
		})
	}
	b.AnswerKind(value.KindObject, out)
}
