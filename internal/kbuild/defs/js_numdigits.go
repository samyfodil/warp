package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

// digitsCap is the bytes a digit generator may write: at most 100 digits and the integer part of a
// fixed-point Number, and the 1100-odd bits a shortest binary form needs fall under it as digits
// of radix 2 only for a Number with a 53-bit significand.
const digitsCap = 160

// A digitState holds a positive finite Number as the fraction r/s of bignums, scaled so that its
// digits come one by one: r times the radix, divided by s. mp and mm are the distances to the
// neighbouring Numbers, half way, in the same scale.
type digitState struct {
	b                 *kbuild.B
	radix             kbuild.V
	r, s, mp, mm, tmp bignum
	digits            kbuild.V
	even              kbuild.C
	k                 *kbuild.Var
}

// newDigitState sets up the digits of the Number bits m (positive, finite) in the radix over a
// scratch cell, as Burger and Dybvig do, and scales it by a lower bound of its point position k,
// which the generators raise as they need.
func newDigitState(b *kbuild.B, m, radix kbuild.V) *digitState {
	bexp := b.ShrU(m, 52)
	frac := b.And(m, b.Const(jsMantBit-1))
	f := b.Var(b.Or(frac, b.Const(jsMantBit)))
	e := b.Var(b.Sub(bexp, b.Const(1075)))
	b.If(b.Zero(bexp), func() {
		f.Set(frac)
		e.Set(b.ConstI(-1074))
	})
	ae := b.Var(e.Get())
	b.If(b.Lt(e.Get(), b.Const(0)), func() { ae.Set(b.Sub(b.Const(0), e.Get())) })
	n := b.Add(b.ShrU(b.Add(ae.Get(), b.Const(96)), 5), b.Const(1))
	stride := b.Shl(n, 2)
	scratch := allocASCII(b, b.Add(b.Const(digitsCap), b.Mul(stride, b.Const(5))))
	digits := b.Add(scratch, b.Const(strBytes))
	arr := func(j uint64) bignum {
		return bignum{b: b, base: b.Add(digits, b.Add(b.Const(digitsCap), b.Mul(stride, b.Const(j)))), n: n}
	}
	st := &digitState{b: b, radix: radix, r: arr(0), s: arr(1), mp: arr(2), mm: arr(3), tmp: arr(4), digits: digits}
	r, s, mp, mm := st.r, st.s, st.mp, st.mm

	st.even = b.Zero(b.And(f.Get(), b.Const(1)))
	edge := b.And2(b.Eq(f.Get(), b.Const(jsMantBit)), b.GtU(bexp, b.Const(1)))
	b.IfElse(b.Ge(e.Get(), b.Const(0)), func() {
		b.IfElse(edge, func() {
			r.setShifted(f.Get(), b.Add(e.Get(), b.Const(2)))
			s.setSmall(b.Const(4))
			mp.setPow2(b.Add(e.Get(), b.Const(1)))
			mm.setPow2(e.Get())
		}, func() {
			r.setShifted(f.Get(), b.Add(e.Get(), b.Const(1)))
			s.setSmall(b.Const(2))
			mp.setPow2(e.Get())
			mm.setPow2(e.Get())
		})
	}, func() {
		b.IfElse(edge, func() {
			r.setShifted(f.Get(), b.Const(2))
			s.setPow2(b.Add(ae.Get(), b.Const(2)))
			mp.setSmall(b.Const(2))
			mm.setSmall(b.Const(1))
		}, func() {
			r.setShifted(f.Get(), b.Const(1))
			s.setPow2(b.Add(ae.Get(), b.Const(1)))
			mp.setSmall(b.Const(1))
			mm.setSmall(b.Const(1))
		})
	})

	lg := b.Add(e.Get(), b.Sub(jsBits64(b, f.Get()), b.Const(1)))
	st.k = b.Var(b.Sar(b.Mul(lg, logInv(b, radix)), 16))
	b.IfElse(b.Ge(st.k.Get(), b.Const(0)), func() { s.mulPow(radix, st.k.Get()) }, func() {
		neg := b.Sub(b.Const(0), st.k.Get())
		r.mulPow(radix, neg)
		mp.mulPow(radix, neg)
		mm.mulPow(radix, neg)
	})
	return st
}

// nextDigit multiplies r and the distances by the radix and takes the digit of r over s, leaving
// the remainder in r.
func (st *digitState) nextDigit(distances bool) kbuild.V {
	b := st.b
	st.r.mulSmall(st.radix)
	if distances {
		st.mp.mulSmall(st.radix)
		st.mm.mulSmall(st.radix)
	}
	d := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(st.r.cmp(st.s), b.Const(cmpLt)), l.Break)
		st.r.sub(st.s)
		d.Set(b.Add(d.Get(), b.Const(1)))
	})
	return d.Get()
}

func (st *digitState) store(i, d kbuild.V) { st.b.Store8(st.b.Add(st.digits, i), 0, d) }

// shortest generates the fewest digits that read back as the Number, the nearest of those: the count
// and the point position, which puts the point after that many digits. A tie in the last digit goes
// to the even one.
func (st *digitState) shortest() (nd, k kbuild.V) {
	b := st.b
	b.Loop(func(l *kbuild.Loop) {
		st.tmp.add(st.r, st.mp)
		c := st.tmp.cmp(st.s)
		b.If(b.Or2(b.Eq(c, b.Const(cmpLt)), b.And2(b.Eq(c, b.Const(cmpEq)), b.NotC(st.even))), l.Break)
		st.s.mulSmall(st.radix)
		st.k.Set(b.Add(st.k.Get(), b.Const(1)))
	})
	count := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		d := st.nextDigit(true)
		c1 := st.r.cmp(st.mm)
		low := b.Or2(b.Eq(c1, b.Const(cmpLt)), b.And2(b.Eq(c1, b.Const(cmpEq)), st.even))
		st.tmp.add(st.r, st.mp)
		c2 := st.tmp.cmp(st.s)
		high := b.Or2(b.Eq(c2, b.Const(cmpGt)), b.And2(b.Eq(c2, b.Const(cmpEq)), st.even))
		digit := b.Var(d)
		b.IfElse(b.Or2(low, high), func() {
			b.IfElse(low, func() {
				b.If(high, func() {
					st.tmp.add(st.r, st.r)
					c3 := st.tmp.cmp(st.s)
					b.If(b.Eq(c3, b.Const(cmpGt)), func() { digit.Set(b.Add(d, b.Const(1))) })
					b.If(b.And2(b.Eq(c3, b.Const(cmpEq)), b.NonZero(b.And(d, b.Const(1)))), func() { digit.Set(b.Add(d, b.Const(1))) })
				})
			}, func() { digit.Set(b.Add(d, b.Const(1))) })
			st.store(count.Get(), digit.Get())
			count.Set(b.Add(count.Get(), b.Const(1)))
			l.Break()
		}, func() {
			st.store(count.Get(), d)
			count.Set(b.Add(count.Get(), b.Const(1)))
		})
	})
	return count.Get(), st.k.Get()
}

// pointPosition raises the lower bound to the point position k of the Number: the least k with the
// Number below radix^k.
func (st *digitState) pointPosition() kbuild.V {
	b := st.b
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(st.r.cmp(st.s), b.Const(cmpLt)), l.Break)
		st.s.mulSmall(st.radix)
		st.k.Set(b.Add(st.k.Get(), b.Const(1)))
	})
	return st.k.Get()
}

// generate writes the n leading digits (after pointPosition) rounded to the nearest, a tie
// upward, and answers how many digits there are: n, or one for a carry into a position n has no
// digit for, or none. A carry out of the leading digit raises the point position.
func (st *digitState) generate(n kbuild.V) kbuild.V {
	b := st.b
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		st.store(i.Get(), st.nextDigit(false))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	nd := b.Var(n)
	st.tmp.add(st.r, st.r)
	b.If(b.NotC(b.Eq(st.tmp.cmp(st.s), b.Const(cmpLt))), func() {
		roundUp(b, st.digits, n, b.Sub(st.radix, b.Const(1)), st.k, nd)
	})
	return nd.Get()
}

// roundUp adds one to the n digits at digits, whose greatest digit is top: a carry out of the leading
// one makes a leading 1 and raises the point position k; when n is 0 the 1 is the only digit.
func roundUp(b *kbuild.B, digits, n, top kbuild.V, k, nd *kbuild.Var) {
	j := b.Var(n)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Zero(j.Get()), func() {
			b.Store8(digits, 0, b.Const(1))
			b.If(b.Zero(n), func() { nd.Set(b.Const(1)) })
			k.Set(b.Add(k.Get(), b.Const(1)))
			l.Break()
		})
		j.Set(b.Sub(j.Get(), b.Const(1)))
		dj := b.Load8(b.Add(digits, j.Get()), 0)
		b.IfElse(b.Eq(dj, top), func() { b.Store8(b.Add(digits, j.Get()), 0, b.Const(0)) }, func() {
			b.Store8(b.Add(digits, j.Get()), 0, b.Add(dj, b.Const(1)))
			l.Break()
		})
	})
}

// A strWriter writes a fresh ASCII string cell from the front.
type strWriter struct {
	b    *kbuild.B
	cell kbuild.V
	pos  *kbuild.Var
}

func newStrWriter(b *kbuild.B, size kbuild.V) *strWriter {
	return &strWriter{b: b, cell: allocASCII(b, size), pos: b.Var(b.Const(0))}
}

func (w *strWriter) put(c kbuild.V) {
	w.b.Store8(w.b.Add(w.cell, w.pos.Get()), strBytes, c)
	w.pos.Set(w.b.Add(w.pos.Get(), w.b.Const(1)))
}

// putDigits writes the digits dig[from:to] as characters.
func (w *strWriter) putDigits(dig, from, to kbuild.V) {
	b := w.b
	j := b.Var(from)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(j.Get(), to), l.Break)
		w.put(digitChar(b, b.Load8(b.Add(dig, j.Get()), 0)))
		j.Set(b.Add(j.Get(), b.Const(1)))
	})
}

func (w *strWriter) putZeros(count kbuild.V) {
	b := w.b
	j := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(j.Get(), count), l.Break)
		w.put(b.Const('0'))
		j.Set(b.Add(j.Get(), b.Const(1)))
	})
}

// decWidth is the number of decimal digits of v below 1000.
func decWidth(b *kbuild.B, v kbuild.V) kbuild.V {
	w := b.Var(b.Const(3))
	b.If(b.LtU(v, b.Const(100)), func() { w.Set(b.Const(2)) })
	b.If(b.LtU(v, b.Const(10)), func() { w.Set(b.Const(1)) })
	return w.Get()
}

// absWord is the magnitude of the signed word v.
func absWord(b *kbuild.B, v kbuild.V) kbuild.V {
	a := b.Var(v)
	b.If(b.Lt(v, b.Const(0)), func() { a.Set(b.Sub(b.Const(0), v)) })
	return a.Get()
}

// putExponent writes the exponent e, below 1000 in magnitude, with its sign.
func (w *strWriter) putExponent(e kbuild.V) {
	b := w.b
	b.IfElse(b.Lt(e, b.Const(0)), func() { w.put(b.Const('-')) }, func() { w.put(b.Const('+')) })
	t := b.Var(absWord(b, e))
	at := b.Var(b.Add(w.pos.Get(), decWidth(b, t.Get())))
	w.pos.Set(at.Get())
	b.Loop(func(l *kbuild.Loop) {
		q := divu10(b, t.Get())
		at.Set(b.Sub(at.Get(), b.Const(1)))
		b.Store8(b.Add(w.cell, at.Get()), strBytes, b.Add(b.Sub(t.Get(), b.Mul(q, b.Const(10))), b.Const('0')))
		t.Set(q)
		b.If(b.Zero(t.Get()), l.Break)
	})
}

// answerDigits answers the string of nd digits at dig (values below the radix) with the point after
// the first k, a minus sign when neg: ToString's layout in radix 10, which may take the exponent
// form, and the positional one for any other radix.
func answerDigits(b *kbuild.B, neg, nd, k, dig, radix kbuild.V) {
	b.If(b.And2(b.Eq(radix, b.Const(10)), b.Or2(b.Gt(k, b.Const(21)), b.Le(k, b.ConstI(-6)))), func() {
		answerExponential(b, neg, nd, b.Sub(k, b.Const(1)), dig)
	})
	answerPositional(b, neg, nd, k, dig)
}

// answerPositional answers nd digits with the point after the first k: zeros fill out the digits
// when k is beyond them, and a zero point before them when k is not above 0.
func answerPositional(b *kbuild.B, neg, nd, k, dig kbuild.V) {
	size := b.Var(k)
	b.If(b.Lt(k, nd), func() {
		b.IfElse(b.Gt(k, b.Const(0)), func() { size.Set(b.Add(nd, b.Const(1))) }, func() {
			size.Set(b.Add(b.Add(nd, b.Sub(b.Const(0), k)), b.Const(2)))
		})
	})
	w := newStrWriter(b, b.Add(size.Get(), neg))
	b.If(b.NonZero(neg), func() { w.put(b.Const('-')) })
	b.IfElse(b.Ge(k, nd), func() {
		w.putDigits(dig, b.Const(0), nd)
		w.putZeros(b.Sub(k, nd))
	}, func() {
		b.IfElse(b.Gt(k, b.Const(0)), func() {
			w.putDigits(dig, b.Const(0), k)
			w.put(b.Const('.'))
			w.putDigits(dig, k, nd)
		}, func() {
			w.put(b.Const('0'))
			w.put(b.Const('.'))
			w.putZeros(b.Sub(b.Const(0), k))
			w.putDigits(dig, b.Const(0), nd)
		})
	})
	b.AnswerKind(value.KindString, w.cell)
}

// answerExponential answers nd digits as d.ddde+x with the decimal exponent e.
func answerExponential(b *kbuild.B, neg, nd, e, dig kbuild.V) {
	size := b.Add(b.Add(b.Add(nd, neg), b.Const(2)), decWidth(b, absWord(b, e)))
	more := b.Var(b.Const(0))
	b.If(b.GtU(nd, b.Const(1)), func() { more.Set(b.Const(1)) })
	w := newStrWriter(b, b.Add(size, more.Get()))
	b.If(b.NonZero(neg), func() { w.put(b.Const('-')) })
	w.putDigits(dig, b.Const(0), b.Const(1))
	b.If(b.NonZero(more.Get()), func() {
		w.put(b.Const('.'))
		w.putDigits(dig, b.Const(1), nd)
	})
	w.put(b.Const('e'))
	w.putExponent(e)
	b.AnswerKind(value.KindString, w.cell)
}

// answerZero answers "0", then a point and count zeros when count is not 0, then suffix.
func answerZero(b *kbuild.B, count kbuild.V, suffix string) {
	more := b.Var(b.Const(0))
	b.If(b.NonZero(count), func() { more.Set(b.Add(count, b.Const(1))) })
	w := newStrWriter(b, b.Add(b.Add(b.Const(1), more.Get()), b.Const(uint64(len(suffix)))))
	w.put(b.Const('0'))
	b.If(b.NonZero(count), func() {
		w.put(b.Const('.'))
		w.putZeros(count)
	})
	for i := range len(suffix) {
		w.put(b.Const(uint64(suffix[i])))
	}
	b.AnswerKind(value.KindString, w.cell)
}

// answerFixed answers the nd digits (the leading ones of an integer count that is the point position
// kout plus f, the rest zeros) as that integer over 10^f: f digits after a point, and a 0 when there is
// no digit before it.
func answerFixed(b *kbuild.B, neg, nd, kout, f, dig kbuild.V) {
	t := b.Var(b.Const(0))
	b.If(b.NonZero(nd), func() { t.Set(b.Add(kout, f)) })
	ip := b.Var(b.Const(0))
	b.If(b.GtU(t.Get(), f), func() { ip.Set(b.Sub(t.Get(), f)) })
	whole := b.Var(ip.Get())
	b.If(b.Zero(ip.Get()), func() { whole.Set(b.Const(1)) })
	frac := b.Var(b.Const(0))
	b.If(b.NonZero(f), func() { frac.Set(b.Add(f, b.Const(1))) })
	w := newStrWriter(b, b.Add(b.Add(whole.Get(), frac.Get()), neg))
	b.If(b.NonZero(neg), func() { w.put(b.Const('-')) })
	digitAt := func(idx kbuild.V) kbuild.V {
		c := b.Var(b.Const('0'))
		b.If(b.And2(b.Ge(idx, b.Const(0)), b.Lt(idx, nd)), func() { c.Set(digitChar(b, b.Load8(b.Add(dig, idx), 0))) })
		return c.Get()
	}
	b.IfElse(b.Zero(ip.Get()), func() { w.put(b.Const('0')) }, func() {
		j := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(j.Get(), ip.Get()), l.Break)
			w.put(digitAt(j.Get()))
			j.Set(b.Add(j.Get(), b.Const(1)))
		})
	})
	b.If(b.NonZero(f), func() {
		w.put(b.Const('.'))
		j := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(j.Get(), f), l.Break)
			w.put(digitAt(b.Add(b.Sub(t.Get(), f), j.Get())))
			j.Set(b.Add(j.Get(), b.Const(1)))
		})
	})
	b.AnswerKind(value.KindString, w.cell)
}

// jsFixedLimit is 1e21 as Number bits: toFixed answers ToString from there.
const jsFixedLimit = 0x444b1ae4d6e2ef50

// numberToFixed is Number.prototype.toFixed(digits).
func numberToFixed(b *kbuild.B) {
	x := jsThisNumber(b)
	f := jsIntArg(b, 0, b.Const(0))
	b.If(b.Or2(b.Lt(f, b.Const(0)), b.Gt(f, b.Const(100))), func() {
		b.Raise("RangeError", "toFixed() digits argument must be between 0 and 100")
	})
	b.If(jsIsNaN(b, x), func() { answerLiteral(b, "NaN") })
	m := b.And(x, b.Const(jsMagMask))
	b.If(b.GeU(m, b.Const(jsFixedLimit)), func() { numberString(b, x, b.Const(10)) })
	b.If(b.Zero(m), func() { answerZero(b, f, "") })
	nd, k, dig := exactDigits(b, m, func(k kbuild.V) kbuild.V { return b.Add(k, f) })
	answerFixed(b, b.ShrU(x, 63), nd, k, f, dig)
}

// numberToExponential is Number.prototype.toExponential(fractionDigits).
func numberToExponential(b *kbuild.B) {
	x := jsThisNumber(b)
	f := jsIntArg(b, 0, b.Const(0))
	has := b.Var(b.Const(0))
	b.If(b.GtU(b.Argc(), b.Const(0)), func() {
		b.If(b.Ne(b.Arg(0).Kind, b.Const(value.KindUndefined)), func() { has.Set(b.Const(1)) })
	})
	answerNonFinite(b, x)
	b.If(b.And2(b.NonZero(has.Get()), b.Or2(b.Lt(f, b.Const(0)), b.Gt(f, b.Const(100)))), func() {
		b.Raise("RangeError", "toExponential() argument must be between 0 and 100")
	})
	m := b.And(x, b.Const(jsMagMask))
	b.If(b.Zero(m), func() {
		count := b.Var(b.Const(0))
		b.If(b.NonZero(has.Get()), func() { count.Set(f) })
		answerZero(b, count.Get(), "e+0")
	})
	nd, k, dig := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
	b.IfElse(b.NonZero(has.Get()), func() {
		n, p, d := exactDigits(b, m, func(_ kbuild.V) kbuild.V { return b.Add(f, b.Const(1)) })
		nd.Set(n)
		k.Set(p)
		dig.Set(d)
	}, func() {
		n, p, d := shortestDigits(b, m, b.Const(10))
		nd.Set(n)
		k.Set(p)
		dig.Set(d)
	})
	answerExponential(b, b.ShrU(x, 63), nd.Get(), b.Sub(k.Get(), b.Const(1)), dig.Get())
}

// numberToPrecision is Number.prototype.toPrecision(precision).
func numberToPrecision(b *kbuild.B) {
	x := jsThisNumber(b)
	b.If(b.Zero(b.Argc()), func() { numberString(b, x, b.Const(10)) })
	b.If(b.Eq(b.Arg(0).Kind, b.Const(value.KindUndefined)), func() { numberString(b, x, b.Const(10)) })
	p := jsIntArg(b, 0, b.Const(0))
	answerNonFinite(b, x)
	b.If(b.Or2(b.Lt(p, b.Const(1)), b.Gt(p, b.Const(100))), func() {
		b.Raise("RangeError", "toPrecision() argument must be between 1 and 100")
	})
	m := b.And(x, b.Const(jsMagMask))
	b.If(b.Zero(m), func() { answerZero(b, b.Sub(p, b.Const(1)), "") })
	nd, k, dig := exactDigits(b, m, func(_ kbuild.V) kbuild.V { return p })
	e := b.Sub(k, b.Const(1))
	neg := b.ShrU(x, 63)
	b.If(b.Or2(b.Lt(e, b.ConstI(-6)), b.Ge(e, p)), func() { answerExponential(b, neg, nd, e, dig) })
	answerPositional(b, neg, nd, k, dig)
}
