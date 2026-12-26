package defs

import (
	"math"

	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The kernels op templates run on operands their own paths leave (pyOpKernel): the two operands
// are the arguments.
func init() {
	kbuild.Register(kbuild.Def{Name: "PyOpAdd", Build: pyOpAdd})
	kbuild.Register(kbuild.Def{Name: "PyOpMod", Build: pyOpMod})
	kbuild.Register(kbuild.Def{Name: "PyStrSubscr", Build: pyStrSubscr})
	kbuild.Register(kbuild.Def{Name: "PyGetSlice", Build: pyGetSlice})
	kbuild.Register(kbuild.Def{Name: "PyOpPow", Build: pyOpPow(false), NoFMA: pyOpPow(true)})
}

// pyCopyCounted copies n values from elements slots at src to those at dst, each counted one
// reference more.
func pyCopyCounted(b *kbuild.B, dst, src, n kbuild.V) {
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), n), l.Break)
		off := b.Shl(i.Get(), 4)
		k, p := b.Load64(b.Add(src, off), 0), b.Load64(b.Add(src, off), 8)
		b.Store64(b.Add(dst, off), 0, k)
		b.Store64(b.Add(dst, off), 8, p)
		pyIncRef(b, k, b.And(p, b.Const(0xffffffff)))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
}

// pyOpAdd is + of two exact strs, lists or tuples, as py/runtime seqBinary concatenates them: an
// immutable operand itself when the other is empty, else a fresh sequence of both's items.
func pyOpAdd(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(2)), b.Decline)
	x, y := b.Arg(0), b.Arg(1)
	b.If(b.Ne(x.Kind, y.Kind), b.Decline)
	b.If(b.Eq(x.Kind, b.Const(value.KindString)), func() {
		s, t := pyExactStr(b, x), pyExactStr(b, y)
		n, m := b.Load32(s, cellBody), b.Load32(t, cellBody)
		b.If(b.Zero(m), func() { b.Answer(x.Kind, x.Payload) })
		b.If(b.Zero(n), func() { b.Answer(y.Kind, y.Payload) })
		b.If(b.GtU(b.Add(n, m), b.Const(pyJoinMax)), b.Decline)
		yes := b.Const(uint64(value.StrAsciiYes))
		aux := b.Var(b.Const(uint64(value.StrSlot)))
		b.If(b.And2(b.Eq(asciiState(b, s), yes), b.Eq(asciiState(b, t), yes)), func() {
			aux.Set(b.Const(uint64(value.StrSlot | value.StrAsciiYes)))
		})
		d := pyNewStr(b, b.Add(n, m), aux.Get())
		copyBytes(b, pyStrBytes(b, d), pyStrBytes(b, pyStrText(b, x)), n)
		copyBytes(b, b.Add(pyStrBytes(b, d), n), pyStrBytes(b, pyStrText(b, y)), m)
		b.AnswerKind(value.KindString, d)
	})
	b.If(b.Eq(x.Kind, b.Const(model.KTuple)), func() {
		s, t := b.And(x.Payload, b.Const(0xffffffff)), b.And(y.Payload, b.Const(0xffffffff))
		n, m := b.Load32(s, pyElemLen), b.Load32(t, pyElemLen)
		b.If(b.Zero(m), func() { b.Answer(x.Kind, x.Payload) })
		b.If(b.Zero(n), func() { b.Answer(y.Kind, y.Payload) })
		b.If(b.GtU(b.Add(n, m), b.Const(pyStrMax)), b.Decline)
		v := pyNewTuple(b, b.Add(n, m))
		dst := b.Add(v, b.Const(pyElemSlots))
		pyCopyCounted(b, dst, b.Add(s, b.Const(pyElemSlots)), n)
		pyCopyCounted(b, b.Add(dst, b.Shl(n, 4)), b.Add(t, b.Const(pyElemSlots)), m)
		b.AnswerKind(model.KTuple, v)
	})
	b.If(b.Eq(x.Kind, b.Const(model.KList)), func() {
		s, t := b.And(x.Payload, b.Const(0xffffffff)), b.And(y.Payload, b.Const(0xffffffff))
		b.If(b.Or2(b.Zero(b.Load32(s, objCell)), b.Zero(b.Load32(t, objCell))), b.Decline)
		_, n := pyListSlots(b, s)
		_, m := pyListSlots(b, t)
		k := b.Add(n, m)
		b.If(b.GtU(k, b.Const(pyStrMax)), b.Decline)
		v := pyNewList(b, k, pyListCap(b, k))
		dst, _ := pyListSlots(b, v)
		xs, _ := pyListSlots(b, s)
		ys, _ := pyListSlots(b, t)
		pyCopyCounted(b, dst, xs, n)
		pyCopyCounted(b, b.Add(dst, b.Shl(n, 4)), ys, m)
		b.AnswerKind(model.KList, v)
	})
	b.Decline()
}

// pyStrSubscr is s[i] of an ASCII str and an int index, negative from the end: a fresh str of the
// one character, as py/runtime getItem makes it. An index out of range declines (the IndexError).
func pyStrSubscr(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(2)), b.Decline)
	x, y := b.Arg(0), b.Arg(1)
	s := pyExactStr(b, x)
	b.If(b.Ne(y.Kind, b.Const(model.KInt)), b.Decline)
	n := pyASCIILen(b, s)
	i := b.Var(y.Payload)
	b.If(b.Lt(y.Payload, b.Const(0)), func() { i.Set(b.Add(y.Payload, n)) })
	b.If(b.GeU(i.Get(), n), b.Decline)
	d := pyNewStr(b, b.Const(1), b.Const(uint64(value.StrSlot|value.StrAsciiYes)))
	b.Store8(pyStrBytes(b, d), 0, b.Load8(b.Add(pyStrBytes(b, pyStrText(b, x)), i.Get()), 0))
	b.AnswerKind(value.KindString, d)
}

// pyPow10 is 10 to the power of each of 18 down to 1: the places of a small int's decimal digits.
var pyPow10 = func() []uint64 {
	ps := make([]uint64, 18)
	p := uint64(10)
	for i := range ps {
		ps[len(ps)-1-i] = p
		p *= 10
	}
	return ps
}()

// pyAbs is the magnitude of small int v and whether it is negative.
func pyAbs(b *kbuild.B, v kbuild.V) (kbuild.V, kbuild.C) {
	neg := b.Lt(v, b.Const(0))
	m := b.Var(v)
	b.If(neg, func() { m.Set(b.Sub(b.Const(0), v)) })
	return m.Get(), neg
}

// pyDecLen is the length of small int v's decimal text, its sign included.
func pyDecLen(b *kbuild.B, v kbuild.V) kbuild.V {
	m, neg := pyAbs(b, v)
	n := b.Var(b.Const(1))
	for _, p := range pyPow10 {
		b.If(b.GeU(m, b.Const(p)), func() { n.Set(b.Add(n.Get(), b.Const(1))) })
	}
	b.If(neg, func() { n.Set(b.Add(n.Get(), b.Const(1))) })
	return n.Get()
}

// pyWriteDec writes small int v's decimal text at w, which it moves past it.
func pyWriteDec(b *kbuild.B, w *kbuild.Var, v kbuild.V) {
	m, neg := pyAbs(b, v)
	b.If(neg, func() {
		b.Store8(w.Get(), 0, b.Const('-'))
		w.Set(b.Add(w.Get(), b.Const(1)))
	})
	left := b.Var(m)
	started := b.Var(b.Const(0))
	for _, p := range pyPow10 {
		d := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.LtU(left.Get(), b.Const(p)), l.Break)
			left.Set(b.Sub(left.Get(), b.Const(p)))
			d.Set(b.Add(d.Get(), b.Const(1)))
		})
		b.If(b.Or2(b.NonZero(started.Get()), b.NonZero(d.Get())), func() {
			b.Store8(w.Get(), 0, b.Add(d.Get(), b.Const('0')))
			w.Set(b.Add(w.Get(), b.Const(1)))
			started.Set(b.Const(1))
		})
	}
	b.Store8(w.Get(), 0, b.Add(left.Get(), b.Const('0')))
	w.Set(b.Add(w.Get(), b.Const(1)))
}

// pyOpMod is format % args of an exact str format whose conversions are %s, %d, %i, %u and %%, with
// no flag, width, precision or key, over an exact str, an int or a tuple of them (an int for %s too,
// a str only for %s): a fresh str, as py/runtime percent formats it. Any other conversion or
// argument, and too few or too many arguments (the TypeErrors), decline.
func pyOpMod(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(2)), b.Decline)
	x, y := b.Arg(0), b.Arg(1)
	f := pyExactStr(b, x)
	n := b.Load32(f, cellBody)
	slots, cnt := b.Var(b.Const(0)), b.Var(b.Const(1))
	b.IfElse(b.Eq(y.Kind, b.Const(model.KTuple)), func() {
		t := b.And(y.Payload, b.Const(0xffffffff))
		slots.Set(b.Add(t, b.Const(pyElemSlots)))
		cnt.Set(b.Load32(t, pyElemLen))
	}, func() {
		b.If(b.And2(b.Ne(y.Kind, b.Const(value.KindString)), b.Ne(y.Kind, b.Const(model.KInt))), b.Decline)
	})
	item := func(j kbuild.V) kbuild.Pair {
		k, p := b.Var(y.Kind), b.Var(y.Payload)
		b.If(b.NonZero(slots.Get()), func() {
			e := b.Add(slots.Get(), b.Shl(j, 4))
			k.Set(b.Load64(e, 0))
			p.Set(b.Load64(e, 8))
		})
		return kbuild.Pair{Kind: k.Get(), Payload: p.Get()}
	}
	yes := b.Const(uint64(value.StrAsciiYes))
	ascii := b.Var(b.Const(1))
	b.If(b.Ne(asciiState(b, f), yes), func() { ascii.Set(b.Const(0)) })
	// scan runs lit with each byte to copy, val with each conversion's item: a str's text or an int.
	scan := func(lit func(at kbuild.V), str func(s kbuild.V), num func(v kbuild.V)) {
		i, j := b.Var(b.Const(0)), b.Var(b.Const(0))
		fb := pyStrBytes(b, f)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(i.Get(), n), l.Break)
			c := b.Load8(b.Add(fb, i.Get()), 0)
			b.IfElse(b.Ne(c, b.Const('%')), func() {
				lit(b.Add(fb, i.Get()))
				i.Set(b.Add(i.Get(), b.Const(1)))
			}, func() {
				b.If(b.GeU(b.Add(i.Get(), b.Const(1)), n), b.Decline)
				conv := b.Load8(b.Add(fb, i.Get()), 1)
				i.Set(b.Add(i.Get(), b.Const(2)))
				b.IfElse(b.Eq(conv, b.Const('%')), func() { lit(b.Add(fb, b.Sub(i.Get(), b.Const(1)))) }, func() {
					isS := b.Eq(conv, b.Const('s'))
					isD := b.Or2(b.Eq(conv, b.Const('d')), b.Eq(conv, b.Const('i')), b.Eq(conv, b.Const('u')))
					b.If(b.NotC(b.Or2(isS, isD)), b.Decline)
					b.If(b.GeU(j.Get(), cnt.Get()), b.Decline)
					v := item(j.Get())
					j.Set(b.Add(j.Get(), b.Const(1)))
					b.IfElse(b.Eq(v.Kind, b.Const(model.KInt)), func() { num(v.Payload) }, func() {
						b.If(b.Ne(conv, b.Const('s')), b.Decline)
						str(pyExactStr(b, v))
					})
				})
			})
		})
		b.If(b.Ne(j.Get(), cnt.Get()), b.Decline)
	}
	total := b.Var(b.Const(0))
	scan(func(kbuild.V) { total.Set(b.Add(total.Get(), b.Const(1))) }, func(s kbuild.V) {
		b.If(b.Ne(asciiState(b, s), yes), func() { ascii.Set(b.Const(0)) })
		total.Set(b.Add(total.Get(), b.Load32(s, cellBody)))
		b.If(b.GtU(total.Get(), b.Const(pyJoinMax)), b.Decline)
	}, func(v kbuild.V) { total.Set(b.Add(total.Get(), pyDecLen(b, v))) })
	b.If(b.GtU(total.Get(), b.Const(pyJoinMax)), b.Decline)
	aux := b.Var(b.Const(uint64(value.StrSlot)))
	b.If(b.NonZero(ascii.Get()), func() { aux.Set(b.Const(uint64(value.StrSlot | value.StrAsciiYes))) })
	d := pyNewStr(b, total.Get(), aux.Get())
	w := b.Var(pyStrBytes(b, d))
	scan(func(at kbuild.V) {
		b.Store8(w.Get(), 0, b.Load8(at, 0))
		w.Set(b.Add(w.Get(), b.Const(1)))
	}, func(s kbuild.V) {
		sn := b.Load32(s, cellBody)
		copyBytes(b, w.Get(), pyStrBytes(b, s), sn)
		w.Set(b.Add(w.Get(), sn))
	}, func(v kbuild.V) { pyWriteDec(b, w, v) })
	b.AnswerKind(value.KindString, d)
}

// pySliceBound is a slice bound of a sequence of n items, as py/runtime sliceIndices adjusts it for
// a step of 1: None is def, a negative int counts from the end, clamped to 0 and n. Any other bound
// declines.
func pySliceBound(b *kbuild.B, x kbuild.Pair, n kbuild.V, def kbuild.V) kbuild.V {
	v := b.Var(def)
	b.If(b.Ne(x.Kind, b.Const(model.KNone)), func() {
		b.If(b.Ne(x.Kind, b.Const(model.KInt)), b.Decline)
		v.Set(x.Payload)
		b.If(b.Lt(x.Payload, b.Const(0)), func() {
			v.Set(b.Add(x.Payload, n))
			b.If(b.Lt(v.Get(), b.Const(0)), func() { v.Set(b.Const(0)) })
		})
		b.If(b.Gt(v.Get(), n), func() { v.Set(n) })
	})
	return v.Get()
}

// pyGetSlice is obj[start:stop:step] of an ASCII str, bytes, a list or a tuple, its step None or 1,
// its bounds None or ints, as py/runtime getSlice takes it: a str, bytes or a tuple itself when the
// slice is all of it, the one empty bytes for an empty bytes slice, else a fresh str, bytes, list or
// tuple. An empty tuple slice (the one empty tuple) declines.
func pyGetSlice(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(4)), b.Decline)
	x, lo, hi, st := b.Arg(0), b.Arg(1), b.Arg(2), b.Arg(3)
	b.If(b.Ne(st.Kind, b.Const(model.KNone)), func() {
		b.If(b.Or2(b.Ne(st.Kind, b.Const(model.KInt)), b.Ne(st.Payload, b.Const(1))), b.Decline)
	})
	bounds := func(n kbuild.V) (kbuild.V, kbuild.V, kbuild.C) {
		start := pySliceBound(b, lo, n, b.Const(0))
		stop := pySliceBound(b, hi, n, n)
		length := b.Var(b.Const(0))
		b.If(b.Gt(stop, start), func() { length.Set(b.Sub(stop, start)) })
		return start, length.Get(), b.And2(b.Zero(start), b.Eq(length.Get(), n))
	}
	b.If(b.Eq(x.Kind, b.Const(value.KindString)), func() {
		s := pyExactStr(b, x)
		n := pyASCIILen(b, s)
		start, length, whole := bounds(n)
		b.If(whole, func() { b.Answer(x.Kind, x.Payload) })
		d := pyNewStr(b, length, b.Const(uint64(value.StrSlot|value.StrAsciiYes)))
		copyBytes(b, pyStrBytes(b, d), b.Add(pyStrBytes(b, pyStrText(b, x)), start), length)
		b.AnswerKind(value.KindString, d)
	})
	b.If(b.Eq(x.Kind, b.Const(model.KBytes)), func() {
		s := pyExactBytes(b, x)
		start, length, whole := bounds(b.Load32(s, cellBody))
		b.If(whole, func() { b.Answer(x.Kind, x.Payload) })
		b.If(b.Zero(length), func() { b.AnswerKind(model.KBytes, pyEmptyBytes(b)) })
		size := pyBytesTotal(b, length)
		d := pyBytesAt(b, pyBlocks(b, size)[0], size, length)
		copyBytes(b, pyStrBytes(b, d), b.Add(pyStrBytes(b, s), start), length)
		b.AnswerKind(model.KBytes, d)
	})
	b.If(b.Eq(x.Kind, b.Const(model.KTuple)), func() {
		t := b.And(x.Payload, b.Const(0xffffffff))
		start, length, whole := bounds(b.Load32(t, pyElemLen))
		b.If(whole, func() { b.Answer(x.Kind, x.Payload) })
		b.If(b.Zero(length), b.Decline)
		v := pyNewTuple(b, length)
		pyCopyCounted(b, b.Add(v, b.Const(pyElemSlots)), b.Add(b.Add(t, b.Const(pyElemSlots)), b.Shl(start, 4)), length)
		b.AnswerKind(model.KTuple, v)
	})
	b.If(b.Eq(x.Kind, b.Const(model.KList)), func() {
		obj := b.And(x.Payload, b.Const(0xffffffff))
		b.If(b.Zero(b.Load32(obj, objCell)), b.Decline)
		_, n := pyListSlots(b, obj)
		start, length, _ := bounds(n)
		v := pyNewList(b, length, pyListCap(b, length))
		dst, _ := pyListSlots(b, v)
		src, _ := pyListSlots(b, obj)
		pyCopyCounted(b, dst, b.Add(src, b.Shl(start, 4)), length)
		b.AnswerKind(model.KList, v)
	})
	b.Decline()
}

// pyOpIrOps is irOps for an op kernel, which has no builtin for Go to run whole: a huge argument's
// reduction declines.
type pyOpIrOps struct{ irOps }

func (o pyOpIrOps) Scratch(int) kbuild.V {
	o.Decline()
	return o.Const(0)
}

// pyOpPow is ** of two floats, as py/runtime floatPow: libm's pow, its special cases first. What
// raises there (a zero to a negative power, an overflow) declines, and so does a negative base, whose
// non-integral powers are complex.
func pyOpPow(unfused bool) func(b *kbuild.B) {
	return func(b *kbuild.B) {
		b.If(b.Ne(b.Argc(), b.Const(2)), b.Decline)
		xa, ya := b.Arg(0), b.Arg(1)
		b.If(b.Ne(xa.Kind, b.Const(model.KFloat)), b.Decline)
		b.If(b.Ne(ya.Kind, b.Const(model.KFloat)), b.Decline)
		x, y := xa.Payload, ya.Payload
		xm, ym := b.And(x, b.Const(pyMathMag)), b.And(y, b.Const(pyMathMag))
		one := b.Const(math.Float64bits(1))
		b.If(b.Zero(ym), func() { b.AnswerKind(model.KFloat, one) })
		b.If(b.GtU(xm, b.Const(pyMathInf)), func() { b.AnswerKind(model.KFloat, x) })
		b.If(b.GtU(ym, b.Const(pyMathInf)), func() {
			b.If(b.Eq(x, one), func() { b.AnswerKind(model.KFloat, one) })
			b.AnswerKind(model.KFloat, y)
		})
		b.If(b.Zero(xm), func() { b.If(b.NonZero(b.ShrU(y, 63)), b.Decline) })
		b.If(b.And2(b.NonZero(xm), b.NonZero(b.ShrU(x, 63))), b.Decline)
		r := irM{O: pyOpIrOps{irOps{b}}, Unfused: unfused}.Pow(x, y)
		rm := b.And(r, b.Const(pyMathMag))
		b.If(b.And2(b.Eq(rm, b.Const(pyMathInf)), b.And2(b.Ne(xm, b.Const(pyMathInf)), b.Ne(ym, b.Const(pyMathInf)))), b.Decline)
		b.AnswerKind(model.KFloat, r)
	}
}
