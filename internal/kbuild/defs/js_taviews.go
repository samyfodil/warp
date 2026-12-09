package defs

import (
	"math/bits"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "TypedArraySubarray", Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: "subarray"}}, Build: typedArraySubarray})
}

// allocTAView is a new typed array object of kind k and prototype proto, a view of length elements
// from byte offset off of the ArrayBuffer object ab, length tracking when tracking is not 0.
func allocTAView(b *kbuild.B, k, proto, ab, off, length, tracking kbuild.V) kbuild.V {
	total := b.Const(exoObjTotal + taCellTotal)
	obj := b.Load64(b.Const(0), mem.HdrHeapNext)
	b.If(b.GtU(b.Add(obj, total), b.Load64(b.Const(0), mem.HdrHeapLimit)), func() { b.Room(total) })
	b.Store64(b.Const(0), mem.HdrHeapNext, b.Add(obj, total))
	ta := b.Add(obj, b.Const(exoObjTotal))
	initExoObj(b, obj, proto, ta)
	b.Store64(ta, 0, b.Const(taCellHeader))
	for o := int32(8); o < taCellTotal; o += 8 {
		b.Store64(ta, o, b.Const(0))
	}
	b.Store32(ta, cellBody+value.TAOffsetOff, off)
	b.Store32(ta, cellBody+value.TALengthOff, length)
	b.Store32(ta, cellBody+value.TABufferOff, ab)
	b.Store32(ta, cellBody+value.TAKindOff, k)
	b.Store32(ta, cellBody+value.TAFlagsOff, tracking)
	return obj
}

// typedArraySubarray is subarray(begin, end): a view of the kind over the same buffer from begin up to
// end, each relative to the length; a length-tracking source with no end makes a length-tracking view.
// A species constructor that is not the kind's, an index that would run code to convert and a shared
// buffer are the Go builtin's.
func typedArraySubarray(b *kbuild.B) {
	which := uint64(coreout.WholeTypedArraySubarray)
	const method = "TypedArray.prototype.subarray"
	wholeAnswer(b)
	numericArgOrWhole(b, 0, which)
	numericArgOrWhole(b, 1, which)
	t := typedArrayView(b, thisTypedArray(b, method), which)
	n := t.length.Get()
	begin := relativeArg(b, 0, n, b.Const(0))
	end := relativeArg(b, 1, n, n)
	count := b.Var(b.Const(0))
	b.If(b.Gt(end, begin), func() { count.Set(b.Sub(end, begin)) })
	obj := b.And(b.Recv().Payload, b.Const(0xffffffff))
	b.If(b.NotC(taDefaultSpecies(b, obj, t.kind)), func() { whole(b, which) })
	b.If(b.Zero(t.ab), func() { b.Raise("TypeError", "Cannot perform Construct on a detached ArrayBuffer") })
	b.If(b.NonZero(b.And(b.Load32(t.ab, cellBody+value.ABFlagsOff), b.Const(uint64(value.ABDetached)))), func() {
		b.Raise("TypeError", "Cannot perform Construct on a detached ArrayBuffer")
	})
	off := b.Add(t.off, b.Mul(begin, t.width))
	bufLen := b.Load32(t.ab, cellBody+value.ABByteLenOff)
	tracking := b.Var(b.Const(0))
	b.If(b.NonZero(b.And(b.Load32(t.ta, cellBody+value.TAFlagsOff), b.Const(uint64(value.TALengthTracking)))), func() {
		tracking.Set(b.Const(1))
	})
	b.If(b.GtU(b.Argc(), b.Const(1)), func() {
		b.If(b.Ne(b.Arg(1).Kind, b.Const(value.KindUndefined)), func() { tracking.Set(b.Const(0)) })
	})
	b.IfElse(b.NonZero(tracking.Get()), func() {
		b.If(b.GtU(off, bufLen), func() { b.Raise("RangeError", "Start offset %d is outside the bounds of the buffer", off) })
	}, func() {
		b.If(b.GtU(b.Add(off, b.Mul(count.Get(), t.width)), bufLen), func() {
			b.Raise("RangeError", "Invalid typed array length: %d", count.Get())
		})
	})
	b.Poll()
	out := allocTAView(b, t.kind, taProto(b, t.kind), b.Load32(t.ta, cellBody+value.TABufferOff), off, count.Get(), tracking.Get())
	b.AnswerKind(value.KindObject, out)
}

// taCtorNames are the names of the typed array constructors, by kind.
var taCtorNames = [value.TAKindCount]string{"Int8Array", "Uint8Array", "Uint8ClampedArray", "Int16Array", "Uint16Array", "Int32Array",
	"Uint32Array", "Float32Array", "Float64Array", "Float16Array", "BigInt64Array", "BigUint64Array"}

func init() {
	for k, name := range taCtorNames {
		kbuild.Register(kbuild.Def{Name: name + "New", Core: true, JS: []kbuild.Binding{{Holder: name, Name: ""}},
			Build: func(b *kbuild.B) { typedArrayNew(b, uint32(k), name) }})
	}
	kbuild.Register(kbuild.Def{Name: "TypedArrayOf", Core: true, JS: []kbuild.Binding{{Holder: "%TypedArray%", Name: "of"}}, Build: typedArrayOf})
}

// zeroBytes clears n bytes at arena offset dst.
func zeroBytes(b *kbuild.B, dst, n kbuild.V) {
	q := b.Var(dst)
	end := b.Add(dst, n)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.LtU(b.Sub(end, q.Get()), b.Const(8)), l.Break)
		b.Store64(q.Get(), 0, b.Const(0))
		q.Set(b.Add(q.Get(), b.Const(8)))
	})
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(q.Get(), end), l.Break)
		b.Store8(q.Get(), 0, b.Const(0))
		q.Set(b.Add(q.Get(), b.Const(1)))
	})
}

// typedArrayNew is new <name>(...) of kind k, new.target the Go entry gives as an object in the
// callee's place (a call has the function there, or undefined): a call is a TypeError. The typed array's
// prototype is the realm's of the kind for the kind's own constructor, and for any other new.target
// (a subclass, node's FastBuffer) the object its own "prototype" data property holds, which
// GetPrototypeFromConstructor reads running no code. Of the arguments it makes a typed array from a
// length (ToIndex of a Number, one of a zero-filled new buffer), from a typed array of the same or
// another numeric type (its elements converted), and from an ArrayBuffer, with a byte offset and a
// length, a view of it. A new.target whose "prototype" is no own data property holding an object
// (one a getter or a proxy answers, or of another realm's default), any other argument, buffer
// (shared, detached, an offset or length the Go builtin rejects) and more than taNewMax bytes are the
// Go builtin's.
func typedArrayNew(b *kbuild.B, kind uint32, name string) {
	which := uint64(coreout.WholeTypedArrayNew) + uint64(kind)
	width := uint64(taWidths[kind])
	wholeAnswer(b)
	fn := b.Fn()
	b.If(b.Ne(fn.Kind, b.Const(value.KindObject)), func() { b.Raise("TypeError", "Constructor "+name+" requires 'new'") })
	k := b.Const(uint64(kind))
	big := func() { whole(b, which) }
	proto := b.Var(taProto(b, k))
	nt := objRef(b, fn.Payload)
	b.If(b.Ne(nt, b.Load32(realmSlot(b, value.RealmTACtorSlot, k), cellBody)), func() {
		e := anyOwnEntry(b, nt, b.Load32(b.Const(0), mem.HdrPrototypeKey), value.PropPrivate|value.PropAccessor, 0)
		b.If(b.Zero(e), big)
		b.If(b.NotC(isObjectKind(b, b.Load64(e, value.PropValueOff))), big)
		proto.Set(objRef(b, b.Load64(e, value.PropValueOff+8)))
	})
	lengthPath := func(n kbuild.V) {
		b.If(b.Or2(b.Lt(n, b.Const(0)), b.Gt(n, b.Const(taNewMax/width))), big)
		b.Poll()
		out, data := allocTypedArrayOf(b, k, proto.Get(), n, b.Const(width), big)
		zeroBytes(b, data, b.Mul(n, b.Const(width)))
		b.AnswerKind(value.KindObject, out)
	}
	b.If(b.Zero(b.Argc()), func() { lengthPath(b.Const(0)) })
	a := b.Arg(0)
	b.If(b.Eq(a.Kind, b.Const(value.KindUndefined)), func() { lengthPath(b.Const(0)) })
	b.If(b.Eq(a.Kind, b.Const(value.KindSmi)), func() { lengthPath(a.Payload) })
	b.If(b.Eq(a.Kind, b.Const(value.KindNumber)), func() { lengthPath(jsToInt(b, a.Payload)) })
	b.If(b.Ne(a.Kind, b.Const(value.KindObject)), big)

	ab := internalCell(b, a.Kind, a.Payload, value.TagArrayBuffer)
	b.If(b.NonZero(ab), func() {
		numericArgOrWhole(b, 1, which)
		numericArgOrWhole(b, 2, which)
		flags := b.Load32(ab, cellBody+value.ABFlagsOff)
		b.If(b.NonZero(b.And(flags, b.Const(uint64(value.ABShared|value.ABDetached)))), big)
		off := jsIntArg(b, 1, b.Const(0))
		bufLen := b.Load32(ab, cellBody+value.ABByteLenOff)
		b.If(b.Or2(b.Lt(off, b.Const(0)), b.Gt(off, bufLen), b.NonZero(b.And(off, b.Const(width-1)))), big)
		length := b.Var(b.Const(0))
		tracking := b.Var(b.Const(0))
		hasLen := b.Var(b.Const(0))
		b.If(b.GtU(b.Argc(), b.Const(2)), func() {
			b.If(b.Ne(b.Arg(2).Kind, b.Const(value.KindUndefined)), func() { hasLen.Set(b.Const(1)) })
		})
		b.IfElse(b.NonZero(hasLen.Get()), func() {
			n := jsIntArg(b, 2, b.Const(0))
			b.If(b.Or2(b.Lt(n, b.Const(0)), b.Gt(n, bufLen)), big)
			b.If(b.GtU(b.Add(off, b.Mul(n, b.Const(width))), bufLen), big)
			length.Set(n)
		}, func() {
			b.IfElse(b.NonZero(b.And(flags, b.Const(uint64(value.ABResizable)))), func() { tracking.Set(b.Const(1)) }, func() {
				b.If(b.NonZero(b.And(bufLen, b.Const(width-1))), big)
				length.Set(b.ShrU(b.Sub(bufLen, off), uint8(bits.TrailingZeros64(width))))
			})
		})
		b.Poll()
		out := allocTAView(b, k, proto.Get(), b.And(a.Payload, b.Const(0xffffffff)), off, length.Get(), tracking.Get())
		b.AnswerKind(value.KindObject, out)
	})

	sta := internalCell(b, a.Kind, a.Payload, value.TagTypedArray)
	b.If(b.Zero(sta), big)
	s := typedArrayView(b, sta, which)
	b.If(b.NonZero(s.oob.Get()), big)
	n := s.length.Get()
	bigint := b.Const(uint64(value.TABigInt64))
	if kind >= value.TABigInt64 {
		b.If(b.LtU(s.kind, bigint), big)
	} else {
		b.If(b.GeU(s.kind, bigint), big)
	}
	b.If(b.GtU(n, b.Const(taNewMax/width)), big)
	b.Poll()
	out, dst := allocTypedArrayOf(b, k, proto.Get(), n, b.Const(width), big)
	b.IfElse(b.Or2(b.Eq(s.kind, k), b.GeU(k, bigint)), func() {
		copyBytes(b, dst, taElemAt(b, s, b.Const(0)), b.Mul(n, b.Const(width)))
	}, func() {
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(i.Get(), n), l.Break)
			b.If(b.Zero(b.And(i.Get(), b.Const(0xffff))), func() { b.Poll() })
			at := taElemAt(b, s, i.Get())
			x := b.Var(b.Const(0))
			for sk := range value.TABigInt64 {
				b.If(b.Eq(s.kind, b.Const(uint64(sk))), func() { x.Set(elemNumber(b, sk, taLoad(b, at, taWidths[sk]))) })
			}
			if kind != value.TAFloat64 {
				b.If(jsIsNaN(b, x.Get()), func() { x.Set(b.Const(jsNaN)) })
			}
			taStore(b, b.Add(dst, b.Mul(i.Get(), b.Const(width))), int(width), taEncode(b, kind, x.Get()))
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	})
	b.AnswerKind(value.KindObject, out)
}

// typedArrayOf is %TypedArray%.of(...items) called on the running realm's constructor of a kind: a
// typed array of the kind of the items, each converted. A this that is not one, an item that would run
// code to convert or is of the wrong numeric type, and more than taNewMax bytes are the Go builtin's.
func typedArrayOf(b *kbuild.B) {
	which := uint64(coreout.WholeTypedArrayOf)
	wholeAnswer(b)
	this := b.Recv()
	kind := b.Var(b.Const(uint64(value.TAKindCount)))
	b.If(b.Eq(this.Kind, b.Const(value.KindFunction)), func() {
		for k := range value.TAKindCount {
			b.If(b.Eq(b.And(this.Payload, b.Const(0xffffffff)), b.Load32(realmSlot(b, value.RealmTACtorSlot, b.Const(uint64(k))), cellBody)), func() {
				kind.Set(b.Const(uint64(k)))
			})
		}
	})
	b.If(b.Eq(kind.Get(), b.Const(uint64(value.TAKindCount))), func() { whole(b, which) })
	n := b.Argc()
	b.If(b.GtU(n, b.Const(taNewMax)), func() { whole(b, which) })
	width := taWidth(b, kind.Get())
	b.Poll()
	out, dst := allocTypedArray(b, kind.Get(), n, width, func() { whole(b, which) })
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		b.If(b.Zero(b.And(i.Get(), b.Const(0xffff))), func() { b.Poll() })
		a := b.ArgAt(i.Get())
		x := b.Var(b.Const(0))
		isBig := b.GeU(kind.Get(), b.Const(uint64(value.TABigInt64)))
		b.IfElse(isBig, func() {
			b.If(b.Ne(a.Kind, b.Const(value.KindBigInt)), func() { whole(b, which) })
			x.Set(bigIntLow64(b, b.And(a.Payload, b.Const(0xffffffff))))
		}, func() {
			b.If(b.NotC(b.Or2(b.Eq(a.Kind, b.Const(value.KindNumber)), b.Eq(a.Kind, b.Const(value.KindSmi)))), func() { whole(b, which) })
			x.Set(a.Payload)
			b.If(b.Eq(a.Kind, b.Const(value.KindSmi)), func() { x.Set(b.I2F(a.Payload)) })
		})
		at := b.Add(dst, b.Mul(i.Get(), width))
		for k := range value.TAKindCount {
			b.If(b.Eq(kind.Get(), b.Const(uint64(k))), func() {
				raw := x.Get()
				if k < value.TABigInt64 {
					raw = taEncode(b, k, raw)
				}
				taStore(b, at, taWidths[k], raw)
			})
		}
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.AnswerKind(value.KindObject, out)
}
