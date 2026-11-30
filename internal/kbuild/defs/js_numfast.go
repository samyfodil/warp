package defs

import "github.com/samyfodil/warp/internal/kbuild"

// A Number with a fractional part and its bits within 2^-58 of the unit (the exponent e of its
// significand below zero and no more than 58 down) has its fraction as a word over 2^-e, and the
// digit generators need no bignum: a digit is the word times ten, shifted down.
const (
	fastMinExp = 1075 - 58
	fastMaxExp = 1074
)

// A fastNumber is a Number of that range as its integer part and the numerator of its fraction
// over 2^sh.
type fastNumber struct {
	f, sh, ip, fp, bexp kbuild.V
}

func splitFast(b *kbuild.B, m kbuild.V) fastNumber {
	bexp := b.ShrU(m, 52)
	f := b.Or(b.And(m, b.Const(jsMantBit-1)), b.Const(jsMantBit))
	sh := b.Sub(b.Const(1075), bexp)
	return fastNumber{f: f, sh: sh, ip: shrv(b, f, sh), fp: b.And(f, b.Sub(shlv(b, b.Const(1), sh), b.Const(1))), bexp: bexp}
}

// fastRange is whether the Number bits m of the positive finite Number is in the range; a fraction
// is needed for the shortest digits, where an integer's trailing zeros are another matter.
func fastRange(b *kbuild.B, m, radix kbuild.V, fraction bool) kbuild.C {
	bexp := b.ShrU(m, 52)
	in := b.And2(b.Eq(radix, b.Const(10)), b.GeU(bexp, b.Const(fastMinExp)), b.LeU(bexp, b.Const(fastMaxExp)))
	if !fraction {
		return in
	}
	r := b.Var(b.Const(0))
	b.If(in, func() { r.Set(splitFast(b, m).fp) })
	return b.NonZero(r.Get())
}

// putInt writes the decimal digits of the word v at dig and answers how many.
func putInt(b *kbuild.B, dig, v kbuild.V) kbuild.V {
	n := b.Var(b.Const(1))
	p := uint64(1)
	for range 15 {
		p *= 10
		b.If(b.GeU(v, b.Const(p)), func() { n.Set(b.Add(n.Get(), b.Const(1))) })
	}
	at := b.Var(n.Get())
	t := b.Var(v)
	b.Loop(func(l *kbuild.Loop) {
		q := divu10(b, t.Get())
		at.Set(b.Sub(at.Get(), b.Const(1)))
		b.Store8(b.Add(dig, at.Get()), 0, b.Sub(t.Get(), b.Mul(q, b.Const(10))))
		t.Set(q)
		b.If(b.Zero(t.Get()), l.Break)
	})
	return n.Get()
}

func fastCell(b *kbuild.B) kbuild.V {
	return b.Add(allocASCII(b, b.Const(digitsCap)), b.Const(strBytes))
}

// fastShortest is digitState.shortest for a Number of the range with a fraction, radix 10.
func fastShortest(b *kbuild.B, m kbuild.V) (nd, k, dig kbuild.V) {
	s := splitFast(b, m)
	dig = fastCell(b)
	even := b.Zero(b.And(s.f, b.Const(1)))
	edge := b.Var(b.Const(0))
	b.If(b.And2(b.Eq(s.f, b.Const(jsMantBit)), b.GtU(s.bexp, b.Const(1))), func() { edge.Set(b.Const(1)) })
	sh := b.Add(b.Add(s.sh, b.Const(1)), edge.Get())
	r := b.Var(shlv(b, b.Shl(s.fp, 1), edge.Get()))
	size := shlv(b, b.Const(1), sh)
	mask := b.Sub(size, b.Const(1))
	mp := b.Var(b.Add(b.Const(1), edge.Get()))
	mm := b.Var(b.Const(1))
	count := b.Var(b.Const(0))
	kz := b.Var(b.Const(0))
	ni := b.Var(b.Const(0))
	b.If(b.NonZero(s.ip), func() {
		ni.Set(putInt(b, dig, s.ip))
		count.Set(ni.Get())
	})
	b.Loop(func(l *kbuild.Loop) {
		r.Set(b.Mul(r.Get(), b.Const(10)))
		mp.Set(b.Mul(mp.Get(), b.Const(10)))
		mm.Set(b.Mul(mm.Get(), b.Const(10)))
		d := shrv(b, r.Get(), sh)
		r.Set(b.And(r.Get(), mask))
		low := b.Or2(b.LtU(r.Get(), mm.Get()), b.And2(b.Eq(r.Get(), mm.Get()), even))
		sum := b.Add(r.Get(), mp.Get())
		high := b.Or2(b.GtU(sum, size), b.And2(b.Eq(sum, size), even))
		digit := b.Var(d)
		b.IfElse(b.Or2(low, high), func() {
			b.IfElse(low, func() {
				b.If(high, func() {
					twice := b.Shl(r.Get(), 1)
					b.If(b.GtU(twice, size), func() { digit.Set(b.Add(d, b.Const(1))) })
					b.If(b.And2(b.Eq(twice, size), b.NonZero(b.And(d, b.Const(1)))), func() { digit.Set(b.Add(d, b.Const(1))) })
				})
			}, func() { digit.Set(b.Add(d, b.Const(1))) })
			b.Store8(b.Add(dig, count.Get()), 0, digit.Get())
			count.Set(b.Add(count.Get(), b.Const(1)))
			l.Break()
		}, func() {
			b.IfElse(b.And2(b.Zero(count.Get()), b.Zero(d)), func() { kz.Set(b.Add(kz.Get(), b.Const(1))) }, func() {
				b.Store8(b.Add(dig, count.Get()), 0, d)
				count.Set(b.Add(count.Get(), b.Const(1)))
			})
		})
	})
	pos := b.Var(ni.Get())
	b.If(b.Zero(ni.Get()), func() { pos.Set(b.Sub(b.Const(0), kz.Get())) })
	return count.Get(), pos.Get(), dig
}

// fastExact is digitState.pointPosition and generate for a Number of the range, radix 10: the digits
// count n gives for the point position, rounded half up; nd is 0 for a count below 0.
func fastExact(b *kbuild.B, m kbuild.V, count func(k kbuild.V) kbuild.V) (nd, k, dig kbuild.V) {
	s := splitFast(b, m)
	dig = fastCell(b)
	mask := b.Sub(shlv(b, b.Const(1), s.sh), b.Const(1))
	r := b.Var(s.fp)
	have := b.Var(b.Const(0))
	pos := b.Var(b.Const(0))
	next := func() kbuild.V {
		r.Set(b.Mul(r.Get(), b.Const(10)))
		d := shrv(b, r.Get(), s.sh)
		r.Set(b.And(r.Get(), mask))
		return d
	}
	b.IfElse(b.NonZero(s.ip), func() {
		have.Set(putInt(b, dig, s.ip))
		pos.Set(have.Get())
	}, func() {
		kz := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			d := next()
			b.If(b.NonZero(d), func() {
				b.Store8(dig, 0, d)
				have.Set(b.Const(1))
				l.Break()
			})
			kz.Set(b.Add(kz.Get(), b.Const(1)))
		})
		pos.Set(b.Sub(b.Const(0), kz.Get()))
	})
	n := count(pos.Get())
	out := b.Var(b.Const(0))
	b.If(b.Ge(n, b.Const(0)), func() {
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GtU(have.Get(), n), l.Break)
			b.Store8(b.Add(dig, have.Get()), 0, next())
			have.Set(b.Add(have.Get(), b.Const(1)))
		})
		out.Set(n)
		b.If(b.GeU(b.Load8(b.Add(dig, n), 0), b.Const(5)), func() {
			roundUp(b, dig, n, b.Const(9), pos, out)
		})
	})
	return out.Get(), pos.Get(), dig
}

// shortestDigits generates the shortest digits of the positive finite Number bits m in the radix:
// the count, the point position and the digits' address.
func shortestDigits(b *kbuild.B, m, radix kbuild.V) (nd, k, dig kbuild.V) {
	ndv, kv, dv := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
	b.IfElse(fastRange(b, m, radix, true), func() {
		n, p, d := fastShortest(b, m)
		ndv.Set(n)
		kv.Set(p)
		dv.Set(d)
	}, func() {
		st := newDigitState(b, m, radix)
		n, p := st.shortest()
		ndv.Set(n)
		kv.Set(p)
		dv.Set(st.digits)
	})
	return ndv.Get(), kv.Get(), dv.Get()
}

// exactDigits generates the digits of the positive finite Number bits m in radix 10 that a count of
// them, which count gives for the point position, asks for, rounded half up (digitState.generate).
func exactDigits(b *kbuild.B, m kbuild.V, count func(k kbuild.V) kbuild.V) (nd, k, dig kbuild.V) {
	ndv, kv, dv := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
	b.IfElse(fastRange(b, m, b.Const(10), false), func() {
		n, p, d := fastExact(b, m, count)
		ndv.Set(n)
		kv.Set(p)
		dv.Set(d)
	}, func() {
		st := newDigitState(b, m, b.Const(10))
		p := st.pointPosition()
		n := count(p)
		out := b.Var(b.Const(0))
		b.If(b.Ge(n, b.Const(0)), func() { out.Set(st.generate(n)) })
		ndv.Set(out.Get())
		kv.Set(st.k.Get())
		dv.Set(st.digits)
	})
	return ndv.Get(), kv.Get(), dv.Get()
}
