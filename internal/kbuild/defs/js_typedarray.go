package defs

import (
	"math"
	"strings"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

const (
	taHolder   = "%TypedArray%.prototype"
	jsMinusOne = 0xbff0000000000000
)

// taWidths are the element widths of the typed array kinds, by kind.
var taWidths = [value.TAKindCount]int{1, 1, 1, 2, 2, 4, 4, 4, 8, 2, 8, 8}

func init() {
	for _, g := range []struct {
		name, prop string
		which      uint64
		get        func(b *kbuild.B, t *taView)
	}{
		{"TypedArrayLength", "length", coreout.WholeTypedArrayLength, func(b *kbuild.B, t *taView) {
			jsAnswerNumber(b, b.I2F(t.length.Get()))
		}},
		{"TypedArrayByteLength", "byteLength", coreout.WholeTypedArrayByteLength, func(b *kbuild.B, t *taView) {
			jsAnswerNumber(b, b.I2F(b.Mul(t.length.Get(), t.width)))
		}},
		{"TypedArrayByteOffset", "byteOffset", coreout.WholeTypedArrayByteOffset, func(b *kbuild.B, t *taView) {
			b.If(b.NonZero(t.oob.Get()), func() { jsAnswerNumber(b, b.I2F(b.Const(0))) })
			jsAnswerNumber(b, b.I2F(t.off))
		}},
	} {
		kbuild.Register(kbuild.Def{Name: g.name, Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: "get " + g.prop}},
			Build: func(b *kbuild.B) {
				wholeAnswer(b)
				g.get(b, typedArrayExtent(b, thisTypedArray(b, "get "+g.prop), g.which))
			}})
	}
	kbuild.Register(kbuild.Def{Name: "TypedArrayBuffer", Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: "get buffer"}},
		Build: func(b *kbuild.B) {
			ta := thisTypedArray(b, "get buffer")
			b.AnswerKind(value.KindObject, b.Load32(ta, cellBody+value.TABufferOff))
		}})
	kbuild.Register(kbuild.Def{Name: "TypedArrayAt", Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: "at"}}, Build: typedArrayAt})
	kbuild.Register(kbuild.Def{Name: "TypedArrayFill", Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: "fill"}}, Build: typedArrayFill})
	kbuild.Register(kbuild.Def{Name: "TypedArrayReverse", Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: "reverse"}}, Build: typedArrayReverse})
	kbuild.Register(kbuild.Def{Name: "TypedArraySet", Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: "set"}}, Build: typedArraySet})
	kbuild.Register(kbuild.Def{Name: "TypedArrayIncludes", Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: "includes"}},
		Build: func(b *kbuild.B) { typedArraySearch(b, taIncludes) }})
	kbuild.Register(kbuild.Def{Name: "TypedArrayIndexOf", Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: "indexOf"}},
		Build: func(b *kbuild.B) { typedArraySearch(b, taIndexOf) }})
	kbuild.Register(kbuild.Def{Name: "TypedArrayLastIndexOf", Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: "lastIndexOf"}},
		Build: func(b *kbuild.B) { typedArraySearch(b, taLastIndexOf) }})
}

// thisTypedArray is the cell of this typed array; anything else is V8's TypeError for
// %TypedArray%.prototype method name ("at", "get length"), as the runtime's notTypedArrayError has it.
func thisTypedArray(b *kbuild.B, name string) kbuild.V {
	p := b.Recv()
	ta := internalCell(b, p.Kind, p.Payload, value.TagTypedArray)
	b.If(b.Zero(ta), func() {
		switch name {
		case "get buffer":
			incompatibleReceiver(b, "get %TypedArray%.prototype.buffer")
		case "get byteLength", "get byteOffset", "get length":
			incompatibleReceiver(b, "get TypedArray.prototype."+strings.TrimPrefix(name, "get "))
		case "at", "join", "slice", "sort", "subarray", "toLocaleString", "toReversed", "toSorted":
			incompatibleReceiver(b, "%TypedArray%.prototype."+name)
		default:
			b.Raise("TypeError", "this is not a typed array.")
		}
	})
	return ta
}

// A taView is a typed array as its kind, element width, byte offset, backing buffer cell and current
// length, and whether it is out of bounds (detached, or past the end of a buffer that shrank).
type taView struct {
	ta, kind, width, off, ab kbuild.V
	length, oob              *kbuild.Var
}

// typedArrayView is the view of typed array cell ta, for a kernel that reads or writes its elements.
// One over a shared buffer, or over an external one that is not detached, whose bytes are not in the
// arena cell taElemAt addresses, is all of builtin which in Go.
func typedArrayView(b *kbuild.B, ta kbuild.V, which uint64) *taView {
	t := typedArrayExtent(b, ta, which)
	b.If(b.NonZero(t.ab), func() {
		flags := b.And(b.Load32(t.ab, cellBody+value.ABFlagsOff), b.Const(uint64(value.ABExternal|value.ABDetached)))
		b.If(b.Eq(flags, b.Const(uint64(value.ABExternal))), func() { whole(b, which) })
	})
	return t
}

// typedArrayExtent is the view of typed array cell ta, for a kernel that reads only its length and
// offset. One over a shared buffer, whose length lives outside the arena, is all of builtin which in Go.
func typedArrayExtent(b *kbuild.B, ta kbuild.V, which uint64) *taView {
	t := &taView{ta: ta, kind: b.Load32(ta, cellBody+value.TAKindOff), off: b.Load32(ta, cellBody+value.TAOffsetOff),
		ab: b.Load32(b.Load32(ta, cellBody+value.TABufferOff), objCell), length: b.Var(b.Const(0)), oob: b.Var(b.Const(1))}
	t.width = taWidth(b, t.kind)
	b.If(b.NonZero(t.ab), func() {
		flags := b.Load32(t.ab, cellBody+value.ABFlagsOff)
		b.If(b.NonZero(b.And(flags, b.Const(uint64(value.ABShared)))), func() { whole(b, which) })
		b.If(b.Zero(b.And(flags, b.Const(uint64(value.ABDetached)))), func() {
			bufLen := b.Load32(t.ab, cellBody+value.ABByteLenOff)
			b.IfElse(b.NonZero(b.And(b.Load32(ta, cellBody+value.TAFlagsOff), b.Const(uint64(value.TALengthTracking)))), func() {
				b.If(b.LeU(t.off, bufLen), func() {
					t.oob.Set(b.Const(0))
					t.length.Set(b.DivU(b.Sub(bufLen, t.off), t.width))
				})
			}, func() {
				stored := b.Load32(ta, cellBody+value.TALengthOff)
				b.If(b.LeU(b.Add(t.off, b.Mul(stored, t.width)), bufLen), func() {
					t.oob.Set(b.Const(0))
					t.length.Set(stored)
				})
			})
		})
	})
	return t
}

// taWidth is the element width of typed array kind k.
func taWidth(b *kbuild.B, k kbuild.V) kbuild.V {
	w := b.Var(b.Const(1))
	b.If(b.GeU(k, b.Const(uint64(value.TAInt16))), func() { w.Set(b.Const(2)) })
	b.If(b.GeU(k, b.Const(uint64(value.TAInt32))), func() { w.Set(b.Const(4)) })
	b.If(b.GeU(k, b.Const(uint64(value.TAFloat64))), func() { w.Set(b.Const(8)) })
	b.If(b.Eq(k, b.Const(uint64(value.TAFloat16))), func() { w.Set(b.Const(2)) })
	return w.Get()
}

// taValidate is ValidateTypedArray over this: a typed array in bounds, else a TypeError for
// %TypedArray%.prototype method name.
func taValidate(b *kbuild.B, which uint64, name string) *taView {
	t := typedArrayView(b, thisTypedArray(b, name), which)
	b.If(b.NonZero(t.oob.Get()), func() { taDetached(b, name) })
	return t
}

// taDetached raises V8's TypeError for %TypedArray%.prototype method name on a view that is detached
// or out of bounds.
func taDetached(b *kbuild.B, name string) {
	switch name {
	case "findLastIndex":
		name = "findIndexLast" // sic, V8's
	case "keys", "reduce":
		b.Raise("TypeError", "Cannot perform %%TypedArray%%.prototype."+name+" on a detached ArrayBuffer") // V8's older text
		return
	}
	b.Raise("TypeError", "Cannot perform %%TypedArray%%.prototype."+name+" on a detached or out-of-bounds ArrayBuffer")
}

// taValidateWrite is taValidate for a method that writes: a view of an immutable buffer is a TypeError.
func taValidateWrite(b *kbuild.B, which uint64, name string) *taView {
	t := taValidate(b, which, name)
	b.If(b.NonZero(b.And(b.Load32(t.ab, cellBody+value.ABFlagsOff), b.Const(uint64(value.ABImmutable)))), func() {
		b.Raise("TypeError", "%%TypedArray%%.prototype."+name+" called on a TypedArray backed by an immutable ArrayBuffer")
	})
	return t
}

// taLoad is the element of width bytes at address at, little-endian.
func taLoad(b *kbuild.B, at kbuild.V, width int) kbuild.V {
	switch width {
	case 1:
		return b.Load8(at, 0)
	case 2:
		return b.Load16(at, 0)
	case 4:
		return b.Load32(at, 0)
	}
	return b.Load64(at, 0)
}

// taStore stores the low width bytes of raw at address at, little-endian.
func taStore(b *kbuild.B, at kbuild.V, width int, raw kbuild.V) {
	switch width {
	case 1:
		b.Store8(at, 0, raw)
	case 2:
		b.Store8(at, 0, raw)
		b.Store8(at, 1, b.ShrU(raw, 8))
	case 4:
		b.Store32(at, 0, raw)
	default:
		b.Store64(at, 0, raw)
	}
}

// taEach calls do with each kind and the element of that kind at byte address at, read little-endian,
// the one of kind k running.
func taEach(b *kbuild.B, k, at kbuild.V, do func(kind uint32, raw kbuild.V)) {
	for kind := range value.TAKindCount {
		b.If(b.Eq(k, b.Const(uint64(kind))), func() {
			do(kind, taLoad(b, at, taWidths[kind]))
		})
	}
}

// taElemAt is the byte address of element i of view t.
func taElemAt(b *kbuild.B, t *taView, i kbuild.V) kbuild.V {
	return b.Add(b.Add(t.ab, b.Const(cellBody+value.ABDataOff)), b.Add(t.off, b.Mul(i, t.width)))
}

// numericArgOrWhole sends the call to Go when argument i would run code to convert.
func numericArgOrWhole(b *kbuild.B, i int, which uint64) {
	b.If(b.GtU(b.Argc(), b.Const(uint64(i))), func() {
		k := b.Arg(i).Kind
		b.If(b.NotC(b.Or2(b.Eq(k, b.Const(value.KindUndefined)), b.Eq(k, b.Const(value.KindNumber)), b.Eq(k, b.Const(value.KindSmi)))), func() {
			whole(b, which)
		})
	})
}

// typedArrayAt is at(index): the element ToIntegerOrInfinity of the index makes, counted from the end
// when negative, undefined past either end. An index that would run code to convert is the Go builtin's.
func typedArrayAt(b *kbuild.B) {
	wholeAnswer(b)
	numericArgOrWhole(b, 0, coreout.WholeTypedArrayAt)
	t := taValidate(b, coreout.WholeTypedArrayAt, "at")
	n := t.length.Get()
	k := b.Var(jsIntArg(b, 0, b.Const(0)))
	b.If(b.Lt(k.Get(), b.Const(0)), func() { k.Set(b.Add(k.Get(), n)) })
	b.If(b.Or2(b.Lt(k.Get(), b.Const(0)), b.Ge(k.Get(), n)), func() { b.AnswerKind(value.KindUndefined, b.Const(0)) })
	taEach(b, t.kind, taElemAt(b, t, k.Get()), func(kind uint32, raw kbuild.V) { answerElement(b, kind, raw) })
	b.AnswerKind(value.KindUndefined, b.Const(0))
}

const (
	taIncludes = iota
	taIndexOf
	taLastIndexOf
)

// typedArraySearch is includes, indexOf or lastIndexOf (search, fromIndex): the first index, from the
// start ToIntegerOrInfinity makes of fromIndex, of an element the search value equals — strictly,
// or for includes as SameValueZero (a NaN finds a NaN) — counted from the end when negative; -1, or
// false, when none does. A fromIndex that would run code to convert is the Go builtin's.
func typedArraySearch(b *kbuild.B, op int) {
	which := []uint64{coreout.WholeTypedArrayIncludes, coreout.WholeTypedArrayIndexOf, coreout.WholeTypedArrayLastIndexOf}[op]
	notFound := func() {
		if op == taIncludes {
			answerBool(b, b.Const(0))
		} else {
			jsAnswerNumber(b, b.Const(jsMinusOne))
		}
	}
	wholeAnswer(b)
	numericArgOrWhole(b, 1, which)
	t := taValidate(b, which, []string{"includes", "indexOf", "lastIndexOf"}[op])
	n := t.length.Get()
	b.If(b.Zero(n), notFound)
	k := b.Var(b.Const(0))
	if op == taLastIndexOf {
		k.Set(b.Sub(n, b.Const(1)))
		b.If(b.GtU(b.Argc(), b.Const(1)), func() {
			from := b.Var(b.Const(0))
			b.If(b.Ne(b.Arg(1).Kind, b.Const(value.KindUndefined)), func() { from.Set(jsIntArg(b, 1, b.Const(0))) })
			b.IfElse(b.Ge(from.Get(), b.Const(0)), func() {
				b.If(b.Lt(from.Get(), n), func() { k.Set(from.Get()) })
			}, func() { k.Set(b.Add(n, from.Get())) })
		})
	} else {
		from := jsIntArg(b, 1, b.Const(0))
		b.IfElse(b.Ge(from, b.Const(0)), func() { k.Set(from) }, func() {
			k.Set(b.Add(n, from))
			b.If(b.Lt(k.Get(), b.Const(0)), func() { k.Set(b.Const(0)) })
		})
	}
	b.Poll()
	found := func(i kbuild.V) {
		if op == taIncludes {
			answerBool(b, b.Const(1))
		} else {
			jsAnswerNumber(b, b.I2F(i))
		}
	}
	scan := func(kind uint32, match func(raw kbuild.V) kbuild.C) {
		b.If(b.Eq(t.kind, b.Const(uint64(kind))), func() {
			i := b.Var(k.Get())
			b.Loop(func(l *kbuild.Loop) {
				if op == taLastIndexOf {
					b.If(b.Lt(i.Get(), b.Const(0)), l.Break)
				} else {
					b.If(b.Ge(i.Get(), n), l.Break)
				}
				at := taElemAt(b, t, i.Get())
				b.If(match(taLoad(b, at, taWidths[kind])), func() { found(i.Get()) })
				if op == taLastIndexOf {
					i.Set(b.Sub(i.Get(), b.Const(1)))
				} else {
					i.Set(b.Add(i.Get(), b.Const(1)))
				}
				b.Poll()
			})
			notFound()
		})
	}
	b.If(b.Zero(b.Argc()), notFound)
	x := b.Arg(0)
	num := b.Var(x.Payload)
	b.If(b.Eq(x.Kind, b.Const(value.KindSmi)), func() { num.Set(b.I2F(x.Payload)) })
	b.If(b.Or2(b.Eq(x.Kind, b.Const(value.KindNumber)), b.Eq(x.Kind, b.Const(value.KindSmi))), func() {
		xf := num.Get()
		nan := b.Var(b.Const(0))
		if op == taIncludes {
			b.If(jsIsNaN(b, xf), func() { nan.Set(b.Const(1)) })
		}
		for kind := range value.TABigInt64 {
			scan(kind, func(raw kbuild.V) kbuild.C {
				f := elemNumber(b, kind, raw)
				if op != taIncludes || kind < value.TAFloat32 {
					return b.FEq(f, xf)
				}
				return b.Or2(b.FEq(f, xf), b.And2(b.NonZero(nan.Get()), jsIsNaN(b, f)))
			})
		}
		notFound()
	})
	b.If(b.Eq(x.Kind, b.Const(value.KindBigInt)), func() {
		c := b.And(x.Payload, b.Const(0xffffffff))
		long := b.GtU(b.Load32(c, cellBody+value.BigLenOff), b.Const(8))
		neg := b.Eq(b.Load32(c, cellBody+value.BigSignOff), b.Const(uint64(value.BigNeg)))
		w := bigIntLow64(b, c)
		b.If(b.Eq(t.kind, b.Const(uint64(value.TABigInt64))), func() {
			b.If(b.Or2(long, b.NotC(b.Eq(b.ShrU(w, 63), b.ShrU(b.Load32(c, cellBody+value.BigSignOff), 1)))), notFound)
			scan(value.TABigInt64, func(raw kbuild.V) kbuild.C { return b.Eq(raw, w) })
		})
		b.If(b.Or2(long, neg), notFound)
		scan(value.TABigUint64, func(raw kbuild.V) kbuild.C { return b.Eq(raw, w) })
	})
	notFound()
}

// relativeArg is argument i as an index relative to n, counted from the end when negative and clamped
// to [0, n]; dflt when it is missing or undefined.
func relativeArg(b *kbuild.B, i int, n, dflt kbuild.V) kbuild.V {
	r := jsIntArg(b, i, dflt)
	k := b.Var(r)
	b.IfElse(b.Lt(r, b.Const(0)), func() {
		k.Set(b.Add(n, r))
		b.If(b.Lt(k.Get(), b.Const(0)), func() { k.Set(b.Const(0)) })
	}, func() {
		b.If(b.Gt(r, n), func() { k.Set(n) })
	})
	return k.Get()
}

// taEncode is the element bytes of kind a Number x (as bits) stores as.
func taEncode(b *kbuild.B, kind uint32, x kbuild.V) kbuild.V {
	switch kind {
	case value.TAFloat64:
		return x
	case value.TAFloat32:
		return f64ToF32(b, x)
	case value.TAFloat16:
		return f64ToF16(b, x)
	case value.TAUint8Clamped:
		r := b.Var(b.Const(0))
		b.If(b.FGt(x, b.Const(0)), func() {
			b.IfElse(b.FGe(x, b.Const(math.Float64bits(255))), func() { r.Set(b.Const(255)) }, func() {
				i := b.F2I(x)
				f := b.FSub(x, b.I2F(i))
				half := b.Const(math.Float64bits(0.5))
				r.Set(i)
				b.If(b.FGt(f, half), func() { r.Set(b.Add(i, b.Const(1))) })
				b.If(b.FEq(f, half), func() { r.Set(b.Add(i, b.And(i, b.Const(1)))) })
			})
		})
		return r.Get()
	}
	return jsUint32(b, x)
}

// typedArrayFill is fill(value, start, end): the value, converted for the element type, at each index
// from start up to end, each relative to the length; it answers the receiver. A value or index that
// would run code to convert, or that does not convert to the element type, is the Go builtin's.
func typedArrayFill(b *kbuild.B) {
	const method = "fill"
	wholeAnswer(b)
	numericArgOrWhole(b, 1, coreout.WholeTypedArrayFill)
	numericArgOrWhole(b, 2, coreout.WholeTypedArrayFill)
	t := taValidateWrite(b, coreout.WholeTypedArrayFill, method)
	n := t.length.Get()
	bigint := b.GeU(t.kind, b.Const(uint64(value.TABigInt64)))
	x := b.Var(b.Const(jsNaN))
	b.IfElse(b.Zero(b.Argc()), func() {
		b.If(bigint, func() { whole(b, coreout.WholeTypedArrayFill) })
	}, func() {
		a := b.Arg(0)
		x.Set(a.Payload)
		b.IfElse(bigint, func() {
			b.If(b.Ne(a.Kind, b.Const(value.KindBigInt)), func() { whole(b, coreout.WholeTypedArrayFill) })
			x.Set(bigIntLow64(b, b.And(a.Payload, b.Const(0xffffffff))))
		}, func() {
			b.If(b.Eq(a.Kind, b.Const(value.KindSmi)), func() { x.Set(b.I2F(a.Payload)) })
			b.If(b.NotC(b.Or2(b.Eq(a.Kind, b.Const(value.KindNumber)), b.Eq(a.Kind, b.Const(value.KindSmi)), b.Eq(a.Kind, b.Const(value.KindUndefined)))), func() {
				whole(b, coreout.WholeTypedArrayFill)
			})
			b.If(b.Eq(a.Kind, b.Const(value.KindUndefined)), func() { x.Set(b.Const(jsNaN)) })
		})
	})
	start := relativeArg(b, 1, n, b.Const(0))
	end := relativeArg(b, 2, n, n)
	for kind := range value.TAKindCount {
		b.If(b.Eq(t.kind, b.Const(uint64(kind))), func() {
			raw := x.Get()
			if kind < value.TABigInt64 {
				raw = taEncode(b, kind, raw)
			}
			w := taWidths[kind]
			i := b.Var(start)
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.Ge(i.Get(), end), l.Break)
				// the run made again after a poll stores what this one stored
				b.If(b.Or2(b.Eq(i.Get(), start), b.Zero(b.And(i.Get(), b.Const(1<<16-1)))), b.Poll)
				taStore(b, taElemAt(b, t, i.Get()), w, raw)
				i.Set(b.Add(i.Get(), b.Const(1)))
			})
		})
	}
	this := b.Recv()
	b.Answer(this.Kind, this.Payload)
}

// typedArrayReverse is reverse(): the elements in reverse order, in place; it answers the receiver.
func typedArrayReverse(b *kbuild.B) {
	wholeAnswer(b)
	t := taValidateWrite(b, coreout.WholeTypedArrayReverse, "reverse")
	n := t.length.Get()
	from := pollFrom(b, b.ShrU(n, 1))
	for kind := range value.TAKindCount {
		b.If(b.Eq(t.kind, b.Const(uint64(kind))), func() {
			w := taWidths[kind]
			i := b.Var(from)
			j := b.Var(b.Sub(b.Sub(n, b.Const(1)), from))
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.Ge(i.Get(), j.Get()), l.Break)
				pollEvery(b, i.Get(), from)
				p, q := taElemAt(b, t, i.Get()), taElemAt(b, t, j.Get())
				u, v := taLoad(b, p, w), taLoad(b, q, w)
				taStore(b, p, w, v)
				taStore(b, q, w, u)
				i.Set(b.Add(i.Get(), b.Const(1)))
				j.Set(b.Sub(j.Get(), b.Const(1)))
			})
		})
	}
	this := b.Recv()
	b.Answer(this.Kind, this.Payload)
}

// A long loop of a builtin that writes as it goes polls every pollChunk steps (or chunks of that
// many elements), and the run made again resumes at polledAt where the one before stopped.
const (
	pollChunk = 1 << 16
	polledAt  = wholeAsked + 1
)

// pollFrom is the step a loop of the given steps starts from: where the run before stopped, when the
// run is made again after a poll, else 0 once it has polled before any write. A run from machine code declines a loop longer than
// pollChunk before it writes, so only a run from the Go entry polls having written.
func pollFrom(b *kbuild.B, steps kbuild.V) kbuild.V {
	b.If(b.And2(b.NotC(b.InGo()), b.GtU(steps, b.Const(pollChunk))), b.Decline)
	from := b.Var(b.Const(0))
	b.IfElse(b.Eq(b.Resume(), b.Const(polledAt)), func() { from.Set(b.ResumeAux()) }, func() {
		b.PollAt(b.Const(polledAt), b.Const(0))
	})
	return from.Get()
}

// pollEvery polls at step i, a loop's from pollFrom, every pollChunk steps past from.
func pollEvery(b *kbuild.B, i, from kbuild.V) {
	b.If(b.Zero(b.And(i, b.Const(pollChunk-1))), func() {
		b.If(b.Ne(i, from), func() { b.PollAt(b.Const(polledAt), i) })
	})
}

// moveBytes copies n bytes from arena offset src to arena offset dst, which may overlap, as if
// through a buffer.
func moveBytes(b *kbuild.B, dst, src, n kbuild.V) {
	b.IfElse(b.LeU(dst, src), func() { copyBytes(b, dst, src, n) }, func() {
		e := b.Var(n)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.LtU(e.Get(), b.Const(8)), l.Break)
			e.Set(b.Sub(e.Get(), b.Const(8)))
			b.Store64(b.Add(dst, e.Get()), 0, b.Load64(b.Add(src, e.Get()), 0))
		})
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Zero(e.Get()), l.Break)
			e.Set(b.Sub(e.Get(), b.Const(1)))
			b.Store8(b.Add(dst, e.Get()), 0, b.Load8(b.Add(src, e.Get()), 0))
		})
	})
}

// typedArraySet is set(source, offset) of a typed array source: its elements, converted for the
// element type, at the indexes from offset on, the bytes moved as they are when the element types
// are the same. Any other source, an offset that would run code to convert, a BigInt source for
// Numbers or one of Numbers for BigInts, and a source of another element type over the same buffer
// are the Go builtin's.
func typedArraySet(b *kbuild.B) {
	const method = "set"
	which := uint64(coreout.WholeTypedArraySet)
	wholeAnswer(b)
	numericArgOrWhole(b, 1, which)
	t := taValidateWrite(b, which, method)
	off := jsIntArg(b, 1, b.Const(0))
	b.If(b.Or2(b.Lt(off, b.Const(0)), b.Gt(off, b.Const(1<<53-1))), func() { b.Raise("RangeError", "offset is out of bounds") })
	b.If(b.Zero(b.Argc()), func() { whole(b, which) })
	src := b.Arg(0)
	sta := internalCell(b, src.Kind, src.Payload, value.TagTypedArray)
	b.If(b.Zero(sta), func() { whole(b, which) })
	s := typedArrayView(b, sta, which)
	b.If(b.NonZero(s.oob.Get()), func() { taDetached(b, method) })
	n := s.length.Get()
	b.If(b.GtU(b.Add(off, n), t.length.Get()), func() { b.Raise("RangeError", "offset is out of bounds") })
	big := b.Const(uint64(value.TABigInt64))
	b.If(b.Or2(b.And2(b.GeU(t.kind, big), b.LtU(s.kind, big)), b.And2(b.LtU(t.kind, big), b.GeU(s.kind, big))), func() { whole(b, which) })
	from := pollFrom(b, n)
	b.If(b.Or2(b.Eq(t.kind, s.kind), b.GeU(t.kind, big)), func() {
		dst, src := taElemAt(b, t, off), taElemAt(b, s, b.Const(0))
		// a chunk at a time from the end the overlap reads first, polling between chunks
		k := b.Var(from)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(k.Get(), n), l.Break)
			b.If(b.Ne(k.Get(), from), func() { b.PollAt(b.Const(polledAt), k.Get()) })
			c := b.Var(b.Sub(n, k.Get()))
			b.If(b.GtU(c.Get(), b.Const(pollChunk)), func() { c.Set(b.Const(pollChunk)) })
			at := b.Var(k.Get())
			b.If(b.GtU(dst, src), func() { at.Set(b.Sub(b.Sub(n, k.Get()), c.Get())) })
			moveBytes(b, b.Add(dst, b.Mul(at.Get(), t.width)), b.Add(src, b.Mul(at.Get(), t.width)), b.Mul(c.Get(), t.width))
			k.Set(b.Add(k.Get(), c.Get()))
		})
		b.AnswerKind(value.KindUndefined, b.Const(0))
	})
	b.If(b.Eq(b.Load32(t.ta, cellBody+value.TABufferOff), b.Load32(sta, cellBody+value.TABufferOff)), func() { whole(b, which) })
	for dk := range value.TABigInt64 {
		b.If(b.Eq(t.kind, b.Const(uint64(dk))), func() {
			i := b.Var(from)
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.GeU(i.Get(), n), l.Break)
				pollEvery(b, i.Get(), from)
				at := taElemAt(b, s, i.Get())
				x := b.Var(b.Const(0))
				for sk := range value.TABigInt64 {
					b.If(b.Eq(s.kind, b.Const(uint64(sk))), func() { x.Set(elemNumber(b, sk, taLoad(b, at, taWidths[sk]))) })
				}
				if dk != value.TAFloat64 {
					b.If(jsIsNaN(b, x.Get()), func() { x.Set(b.Const(jsNaN)) }) // the element is read as a Number
				}
				taStore(b, taElemAt(b, t, b.Add(off, i.Get())), taWidths[dk], taEncode(b, dk, x.Get()))
				i.Set(b.Add(i.Get(), b.Const(1)))
			})
		})
	}
	b.AnswerKind(value.KindUndefined, b.Const(0))
}
