package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

type tacbKind int

const (
	tacbMap tacbKind = iota
	tacbFilter
	tacbForEach
	tacbSome
	tacbEvery
	tacbFind
	tacbFindIndex
	tacbFindLast
	tacbFindLastIndex
	tacbReduce
	tacbReduceRight
)

type tacbMethod struct {
	name, def string
	kind      tacbKind
	which     uint64
}

func init() {
	for _, m := range []tacbMethod{
		{"map", "TypedArrayMap", tacbMap, coreout.WholeTypedArrayMap},
		{"filter", "TypedArrayFilter", tacbFilter, coreout.WholeTypedArrayFilter},
		{"forEach", "TypedArrayForEach", tacbForEach, coreout.WholeTypedArrayForEach},
		{"some", "TypedArraySome", tacbSome, coreout.WholeTypedArraySome},
		{"every", "TypedArrayEvery", tacbEvery, coreout.WholeTypedArrayEvery},
		{"find", "TypedArrayFind", tacbFind, coreout.WholeTypedArrayFind},
		{"findIndex", "TypedArrayFindIndex", tacbFindIndex, coreout.WholeTypedArrayFindIndex},
		{"findLast", "TypedArrayFindLast", tacbFindLast, coreout.WholeTypedArrayFindLast},
		{"findLastIndex", "TypedArrayFindLastIndex", tacbFindLastIndex, coreout.WholeTypedArrayFindLastIndex},
		{"reduce", "TypedArrayReduce", tacbReduce, coreout.WholeTypedArrayReduce},
		{"reduceRight", "TypedArrayReduceRight", tacbReduceRight, coreout.WholeTypedArrayReduceRight},
	} {
		kbuild.Register(kbuild.Def{Name: m.def, Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: m.name}},
			Build: func(b *kbuild.B) { typedArrayCallback(b, m) }})
	}
}

// taElementPair sets k and p to the element i of view t as a value: undefined past the end, which a
// callback that shrank the buffer makes the end.
func taElementPair(b *kbuild.B, t *taView, i kbuild.V, k, p *kbuild.Var) {
	k.Set(b.Const(value.KindUndefined))
	p.Set(b.Const(0))
	b.If(b.LtU(i, t.length.Get()), func() {
		for kind := uint32(0); kind < value.TABigInt64; kind++ {
			b.If(b.Eq(t.kind, b.Const(uint64(kind))), func() {
				v := b.Var(elemNumber(b, kind, taLoad(b, taElemAt(b, t, i), taWidths[kind])))
				if kind == value.TAFloat64 {
					b.If(jsIsNaN(b, v.Get()), func() { v.Set(b.Const(jsNaN)) })
				}
				p.Set(v.Get())
			})
		}
		k.Set(b.Const(value.KindNumber))
	})
}

// taStoreNumber stores the Number bits x, converted for kind k (not BigInt), at index i from address data.
func taStoreNumber(b *kbuild.B, k, data, i, x kbuild.V) {
	for kind := uint32(0); kind < value.TABigInt64; kind++ {
		b.If(b.Eq(k, b.Const(uint64(kind))), func() {
			w := taWidths[kind]
			taStore(b, b.Add(data, b.Mul(i, b.Const(uint64(w)))), w, taEncode(b, kind, x))
		})
	}
}

// taOwnData is the address of element 0 of the typed array object obj a kernel made.
func taOwnData(b *kbuild.B, obj kbuild.V) kbuild.V {
	ta := b.Load32(obj, objCell)
	ab := b.Load32(b.Load32(ta, cellBody+value.TABufferOff), objCell)
	return b.Add(ab, b.Const(cellBody+value.ABDataOff))
}

// typedArrayCallback is a typed array method that calls its callback on the elements one at a time:
// each call is a callback (CallTAEach and its kin) that ends the run, which the next run resumes with
// the call's answer, rereading the receiver as the specification does. State is the index plus 2
// (below 2 is for whole), aux the length at the start and, for filter, the count kept. map and filter
// hold their new array as the first operand; reduce its accumulator. Typed arrays of BigInts, shared
// buffers and species constructors are all of the method in Go, asked for before any callback; a
// caller that cannot make callbacks is declined first. filter
// keeps elements in an array of the receiver's kind, which cannot hold undefined: from an element past
// the receiver's end, or when the species constructor changed, the rest of it is Go's.
func typedArrayCallback(b *kbuild.B, m tacbMethod) {
	b.If(b.NotC(b.InGo()), b.Decline)
	wholeAnswer(b)
	method := taAnyMethod
	if m.kind == tacbMap || m.kind == tacbFilter {
		method = "TypedArray.prototype." + m.name
	}
	reverse := m.kind == tacbFindLast || m.kind == tacbFindLastIndex || m.kind == tacbReduceRight
	st := b.Resume()
	if m.kind == tacbFilter {
		b.If(b.NonZero(b.And(st, b.Const(coreout.TATailState))), func() {
			a := b.CallAnswer()
			b.Answer(a.Kind, a.Payload)
		})
	}
	t := typedArrayView(b, thisTypedArray(b, method), m.which)
	n := b.Var(b.Const(0))
	idx := b.Var(b.Const(0))
	cnt := b.Var(b.Const(0))
	carK, carP := b.Var(b.Const(value.KindUndefined)), b.Var(b.Const(0))
	elK, elP := b.Var(b.Const(0)), b.Var(b.Const(0))
	car := func() kbuild.Pair { return kbuild.Pair{Kind: carK.Get(), Payload: carP.Get()} }
	stepFrom := func(i kbuild.V) kbuild.V {
		if reverse {
			return b.Sub(i, b.Const(1))
		}
		return b.Add(i, b.Const(1))
	}
	recvObj := func() kbuild.V { return b.And(b.Recv().Payload, b.Const(0xffffffff)) }
	filterRest := func(from kbuild.V) {
		b.Callback(coreout.CallTAFilterTail, b.Const(coreout.TATailState), b.Or(n.Get(), b.Shl(cnt.Get(), 32)), car(),
			kbuild.Pair{Kind: b.Const(value.KindNumber), Payload: b.I2F(from)})
	}

	b.If(b.Zero(st), func() {
		b.If(b.NonZero(t.oob.Get()), func() { b.Raise("TypeError", method+" called on a detached or out-of-bounds TypedArray") })
		ok := b.Var(b.Const(0))
		b.If(b.GtU(b.Argc(), b.Const(0)), func() {
			b.If(b.Eq(b.Arg(0).Kind, b.Const(value.KindFunction)), func() { ok.Set(b.Const(1)) })
		})
		b.If(b.Zero(ok.Get()), func() { whole(b, m.which) })
		b.If(b.GeU(t.kind, b.Const(uint64(value.TABigInt64))), func() { whole(b, m.which) })
		n.Set(t.length.Get())
		switch m.kind {
		case tacbMap, tacbFilter:
			b.If(b.NotC(taDefaultSpecies(b, recvObj(), t.kind)), func() { whole(b, m.which) })
			b.Poll()
			out, _ := allocTypedArray(b, t.kind, n.Get(), t.width, func() { whole(b, m.which) })
			carK.Set(b.Const(value.KindObject))
			carP.Set(out)
		}
		start := b.Const(0)
		if reverse {
			start = b.Sub(n.Get(), b.Const(1))
		}
		idx.Set(start)
		if m.kind == tacbReduce || m.kind == tacbReduceRight {
			b.IfElse(b.GtU(b.Argc(), b.Const(1)), func() {
				a := b.Arg(1)
				carK.Set(a.Kind)
				carP.Set(a.Payload)
			}, func() {
				b.If(b.Zero(n.Get()), func() { b.Raise("TypeError", "Reduce of empty array with no initial value") })
				taElementPair(b, t, start, carK, carP)
				idx.Set(stepFrom(start))
			})
		}
	})

	b.If(b.NonZero(st), func() {
		aux := b.ResumeAux()
		n.Set(b.And(aux, b.Const(0xffffffff)))
		cnt.Set(b.ShrU(aux, 32))
		prev := b.Sub(b.And(st, b.Const(0xffffffff)), b.Const(2))
		ans := b.CallAnswer()
		first := b.CallFirst()
		switch m.kind {
		case tacbMap, tacbFilter:
			carK.Set(first.Kind)
			carP.Set(first.Payload)
		}
		data := func() kbuild.V { return taOwnData(b, b.And(carP.Get(), b.Const(0xffffffff))) }
		switch m.kind {
		case tacbMap:
			bits := b.Var(b.Const(0))
			b.IfElse(b.NonZero(b.And(st, b.Const(coreout.TACoerceState))), func() { bits.Set(ans.Payload) }, func() {
				b.If(b.Eq(ans.Kind, b.Const(value.KindNumber)), func() { bits.Set(ans.Payload) })
				b.If(b.Eq(ans.Kind, b.Const(value.KindSmi)), func() { bits.Set(b.I2F(ans.Payload)) })
				b.If(b.And2(b.Ne(ans.Kind, b.Const(value.KindNumber)), b.Ne(ans.Kind, b.Const(value.KindSmi))), func() {
					b.Callback(coreout.CallTANumeric, b.Or(b.Add(prev, b.Const(2)), b.Const(coreout.TACoerceState)), aux, first, ans)
				})
			})
			taStoreNumber(b, t.kind, data(), prev, bits.Get())
		case tacbFilter:
			b.If(b.Ne(ans.Kind, b.Const(value.KindMissing)), func() {
				bits := b.Var(ans.Payload)
				b.If(b.Eq(ans.Kind, b.Const(value.KindUndefined)), func() { bits.Set(b.Const(jsNaN)) })
				taStoreNumber(b, t.kind, data(), cnt.Get(), bits.Get())
				cnt.Set(b.Add(cnt.Get(), b.Const(1)))
			})
		case tacbSome:
			b.If(b.NonZero(ans.Payload), func() { b.AnswerKind(value.KindBool, b.Const(1)) })
		case tacbEvery:
			b.If(b.Zero(ans.Payload), func() { b.AnswerKind(value.KindBool, b.Const(0)) })
		case tacbFind, tacbFindLast:
			b.If(b.NonZero(ans.Payload), func() { b.Answer(first.Kind, first.Payload) })
		case tacbFindIndex, tacbFindLastIndex:
			b.If(b.NonZero(ans.Payload), func() { jsAnswerNumber(b, b.I2F(prev)) })
		case tacbReduce, tacbReduceRight:
			carK.Set(ans.Kind)
			carP.Set(ans.Payload)
		}
		idx.Set(stepFrom(prev))
	})

	done := b.Ge(idx.Get(), n.Get())
	if reverse {
		done = b.Lt(idx.Get(), b.Const(0))
	}
	b.If(done, func() {
		switch m.kind {
		case tacbMap:
			b.Answer(carK.Get(), carP.Get())
		case tacbFilter:
			scratch := b.And(carP.Get(), b.Const(0xffffffff))
			b.If(b.NotC(taDefaultSpecies(b, recvObj(), t.kind)), func() { filterRest(n.Get()) })
			b.If(b.Eq(cnt.Get(), n.Get()), func() { b.Answer(carK.Get(), carP.Get()) })
			out, dst := allocTypedArray(b, t.kind, cnt.Get(), t.width, b.Decline)
			copyBytes(b, dst, taOwnData(b, scratch), b.Mul(cnt.Get(), t.width))
			b.AnswerKind(value.KindObject, out)
		case tacbForEach, tacbFind, tacbFindLast:
			b.AnswerKind(value.KindUndefined, b.Const(0))
		case tacbSome:
			b.AnswerKind(value.KindBool, b.Const(0))
		case tacbEvery:
			b.AnswerKind(value.KindBool, b.Const(1))
		case tacbFindIndex, tacbFindLastIndex:
			jsAnswerNumber(b, b.Const(jsMinusOne))
		case tacbReduce, tacbReduceRight:
			b.Answer(carK.Get(), carP.Get())
		}
	})

	if m.kind == tacbFilter {
		b.If(b.GeU(idx.Get(), t.length.Get()), func() { filterRest(idx.Get()) })
	}
	taElementPair(b, t, idx.Get(), elK, elP)
	el := kbuild.Pair{Kind: elK.Get(), Payload: elP.Get()}
	call, x := coreout.CallTAPred, el
	switch m.kind {
	case tacbMap:
		call, x = coreout.CallTAEach, car()
	case tacbForEach:
		call = coreout.CallTAEach
	case tacbFilter:
		call, x = coreout.CallTAFilter, car()
	case tacbReduce, tacbReduceRight:
		call, x = coreout.CallTAReduce, car()
	}
	b.Callback(call, b.Add(idx.Get(), b.Const(2)), b.Or(n.Get(), b.Shl(cnt.Get(), 32)), x, el)
}
