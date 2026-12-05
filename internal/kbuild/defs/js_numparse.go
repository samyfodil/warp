package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "NumberParseInt", Core: true, JS: []kbuild.Binding{{Holder: "Number", Name: "parseInt"}}, Build: numberParseInt})
	kbuild.Register(kbuild.Def{Name: "NumberParseFloat", Core: true, JS: []kbuild.Binding{{Holder: "Number", Name: "parseFloat"}}, Build: numberParseFloat})
}

// addSmall adds the word v below 2^32 to x.
func (x bignum) addSmall(v kbuild.V) {
	b := x.b
	carry := b.Var(v)
	x.each(func(_, p kbuild.V) {
		t := b.Add(b.Load32(p, 0), carry.Get())
		b.Store32(p, 0, t)
		carry.Set(b.ShrU(t, 32))
	})
}

// bit is bit i of x.
func (x bignum) bit(i kbuild.V) kbuild.V {
	b := x.b
	return b.And(shrv(b, b.Load32(x.at(b.ShrU(i, 5)), 0), b.And(i, b.Const(31))), b.Const(1))
}

// digitValue is the value of the ASCII digit c in base 36, or 255 for a byte that is none.
func digitValue(b *kbuild.B, c kbuild.V) kbuild.V {
	d := b.Var(b.Const(255))
	b.If(b.LtU(b.Sub(c, b.Const('0')), b.Const(10)), func() { d.Set(b.Sub(c, b.Const('0'))) })
	letter := b.Sub(b.Or(c, b.Const(0x20)), b.Const('a'))
	b.If(b.And2(b.Ge(c, b.Const('A')), b.LtU(letter, b.Const(26))), func() { d.Set(b.Add(letter, b.Const(10))) })
	return d.Get()
}

// numberParseInt is parseInt(string, radix): ToString of the first argument, white space and a sign
// skipped, 0x for radix 16 or none, then the longest run of the radix's digits as the integer they
// denote, rounded once. A run whose value stays within 2^53 accumulates in a word; a longer one is
// a bignum rounded to the nearest, ties to even, or an infinity.
func numberParseInt(b *kbuild.B) {
	b.If(b.Zero(b.Argc()), func() { jsAnswerNumber(b, b.Const(jsNaN)) })
	s := jsStrCell(b, b.Arg(0), func() { b.JSCoerceArg(b.Const(0), coreout.CoerceString) })
	u := jsUint32(b, jsNumArg(b, 1))
	radix := b.Sar(b.Shl(u, 32), 32)
	i, n, sign := skipSpaceSign(b, s)
	rd := b.Var(radix)
	strip := b.Var(b.Const(1))
	b.IfElse(b.NonZero(radix), func() {
		b.If(b.Or2(b.Lt(radix, b.Const(2)), b.Gt(radix, b.Const(36))), func() { jsAnswerNumber(b, b.Const(jsNaN)) })
		b.If(b.Ne(radix, b.Const(16)), func() { strip.Set(b.Const(0)) })
	}, func() { rd.Set(b.Const(10)) })
	b.If(b.NonZero(strip.Get()), func() {
		b.If(b.LtU(b.Add(i.Get(), b.Const(1)), n), func() {
			b.If(b.And2(b.Eq(b.Load8(b.Add(s, i.Get()), strBytes), b.Const('0')),
				b.Eq(b.Or(b.Load8(b.Add(s, i.Get()), strBytes+1), b.Const(0x20)), b.Const('x'))), func() {
				i.Set(b.Add(i.Get(), b.Const(2)))
				rd.Set(b.Const(16))
			})
		})
	})
	start := b.Var(i.Get())
	acc := b.Var(b.Const(0))
	wide := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		d := digitValue(b, b.Load8(b.Add(s, i.Get()), strBytes))
		b.If(b.GeU(d, rd.Get()), l.Break)
		next := b.Add(b.Mul(acc.Get(), rd.Get()), d)
		b.IfElse(b.GtU(next, b.Const(1<<53)), func() { wide.Set(b.Const(1)) }, func() { acc.Set(next) })
		i.Set(b.Add(i.Get(), b.Const(1)))
		b.Poll()
	})
	b.If(b.Eq(i.Get(), start.Get()), func() { jsAnswerNumber(b, b.Const(jsNaN)) })
	b.If(b.Zero(wide.Get()), func() { jsAnswerNumber(b, b.Or(b.I2F(acc.Get()), sign.Get())) })
	parseBigDigits(b, s, start.Get(), i.Get(), rd.Get(), sign.Get())
}

// parseBigDigits answers the integer of the digits of string cell s from byte start to end in the
// radix rd, rounded to the nearest Number (a tie to the even one), with sign. The integer has digits
// past what a word holds: one of more than 1024 / log2(radix) of them is an infinity whatever they
// are, the rest fit a bignum.
func parseBigDigits(b *kbuild.B, s, start, end, rd, sign kbuild.V) {
	z := b.Var(start)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Ne(b.Load8(b.Add(s, z.Get()), strBytes), b.Const('0')), l.Break)
		z.Set(b.Add(z.Get(), b.Const(1)))
		b.Poll()
	})
	sig := b.Sub(end, z.Get())
	bl := jsBits64(b, rd)
	inf := b.Or(sign, b.Const(jsInf))
	b.If(b.GeU(b.Mul(b.Sub(sig, b.Const(1)), b.Sub(bl, b.Const(1))), b.Const(1024)), func() { jsAnswerNumber(b, inf) })
	limbs := b.Add(b.ShrU(b.Add(b.Mul(sig, bl), b.Const(31)), 5), b.Const(1))
	scratch := allocASCII(b, b.Shl(limbs, 2))
	big := bignum{b: b, base: b.Add(scratch, b.Const(strBytes)), n: limbs}
	big.zero()
	at := b.Var(z.Get())
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(at.Get(), end), l.Break)
		big.mulSmall(rd)
		big.addSmall(digitValue(b, b.Load8(b.Add(s, at.Get()), strBytes)))
		at.Set(b.Add(at.Get(), b.Const(1)))
	})
	top := b.Var(limbs)
	b.Loop(func(l *kbuild.Loop) {
		top.Set(b.Sub(top.Get(), b.Const(1)))
		b.If(b.NonZero(b.Load32(big.at(top.Get()), 0)), l.Break)
	})
	length := b.Add(b.Shl(top.Get(), 5), jsBits64(b, b.Load32(big.at(top.Get()), 0)))
	b.If(b.GtU(length, b.Const(1024)), func() { jsAnswerNumber(b, inf) })
	shift := b.Var(b.Sub(length, b.Const(53)))
	mant := b.Var(b.Const(0))
	j := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(j.Get(), b.Const(53)), l.Break)
		mant.Set(b.Or(b.Shl(mant.Get(), 1), big.bit(b.Sub(b.Sub(length, b.Const(1)), j.Get()))))
		j.Set(b.Add(j.Get(), b.Const(1)))
	})
	below := b.Sub(shift.Get(), b.Const(1))
	round := big.bit(below)
	sticky := b.Var(b.Const(0))
	q := b.ShrU(below, 5)
	b.If(b.NonZero(b.And(b.Load32(big.at(q), 0), b.Sub(shlv(b, b.Const(1), b.And(below, b.Const(31))), b.Const(1)))), func() { sticky.Set(b.Const(1)) })
	k := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(k.Get(), q), l.Break)
		b.If(b.NonZero(b.Load32(big.at(k.Get()), 0)), func() { sticky.Set(b.Const(1)) })
		k.Set(b.Add(k.Get(), b.Const(1)))
	})
	b.If(b.NonZero(round), func() {
		b.If(b.Or2(b.NonZero(sticky.Get()), b.NonZero(b.And(mant.Get(), b.Const(1)))), func() {
			mant.Set(b.Add(mant.Get(), b.Const(1)))
		})
	})
	b.If(b.Eq(mant.Get(), b.Const(1<<53)), func() {
		mant.Set(b.Const(jsMantBit))
		shift.Set(b.Add(shift.Get(), b.Const(1)))
	})
	field := b.Add(shift.Get(), b.Const(jsExpBias+52))
	b.If(b.GeU(field, b.Const(2047)), func() { jsAnswerNumber(b, inf) })
	jsAnswerNumber(b, b.Or(b.Or(b.Shl(field, 52), b.And(mant.Get(), b.Const(jsMantBit-1))), sign))
}

// skipSpaceSign skips the white space and a sign at the start of string cell s: the index past them,
// the length, and the sign bit of a minus.
func skipSpaceSign(b *kbuild.B, s kbuild.V) (i *kbuild.Var, n kbuild.V, sign *kbuild.Var) {
	n = b.Load32(s, cellBody)
	i = b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		cp, w := decodeAt(b, s, i.Get())
		b.If(b.NotC(isSpace(b, cp)), l.Break)
		i.Set(b.Add(i.Get(), w))
		b.Poll()
	})
	sign = b.Var(b.Const(0))
	b.If(b.LtU(i.Get(), n), func() {
		c := b.Load8(b.Add(s, i.Get()), strBytes)
		b.If(b.Or2(b.Eq(c, b.Const('-')), b.Eq(c, b.Const('+'))), func() {
			b.If(b.Eq(c, b.Const('-')), func() { sign.Set(b.Const(jsSignBit)) })
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	})
	return i, n, sign
}

// bitLen is the length of x in bits, 0 for 0.
func (x bignum) bitLen() kbuild.V {
	b := x.b
	top := b.Var(x.n)
	res := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Zero(top.Get()), l.Break)
		top.Set(b.Sub(top.Get(), b.Const(1)))
		v := b.Load32(x.at(top.Get()), 0)
		b.If(b.NonZero(v), func() {
			res.Set(b.Add(b.Shl(top.Get(), 5), jsBits64(b, v)))
			l.Break()
		})
	})
	return res.Get()
}

// shlBits shifts x left by sh bits in place (the bits shifted past its limbs are lost).
func (x bignum) shlBits(sh kbuild.V) {
	b := x.b
	q := b.ShrU(sh, 5)
	r := b.And(sh, b.Const(31))
	i := b.Var(x.n)
	limbAt := func(j kbuild.V) kbuild.V {
		v := b.Var(b.Const(0))
		b.If(b.Ge(j, b.Const(0)), func() { v.Set(b.Load32(x.at(j), 0)) })
		return v.Get()
	}
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Zero(i.Get()), l.Break)
		i.Set(b.Sub(i.Get(), b.Const(1)))
		src := b.Sub(i.Get(), q)
		hi := limbAt(src)
		lo := limbAt(b.Sub(src, b.Const(1)))
		w := b.Or(b.Shl(hi, 32), lo)
		b.Store32(x.at(i.Get()), 0, shrv(b, w, b.Sub(b.Const(32), r)))
	})
}

// shr1 shifts x right by one bit in place.
func (x bignum) shr1() {
	b := x.b
	x.each(func(i, p kbuild.V) {
		next := b.Var(b.Const(0))
		b.If(b.LtU(b.Add(i, b.Const(1)), x.n), func() { next.Set(b.Load32(x.at(b.Add(i, b.Const(1))), 0)) })
		b.Store32(p, 0, b.Or(b.ShrU(b.Load32(p, 0), 1), b.Shl(b.And(next.Get(), b.Const(1)), 31)))
	})
}

// parseFloatDigits is how many significant digits parseFloat reads: more than 767 never change
// which Number a decimal rounds to, and any nonzero digit past them is one more, last, digit 1.
const parseFloatDigits = 800

// numberParseFloat is parseFloat(string): ToString of the argument, white space skipped, then the
// longest prefix that is a decimal literal (or an infinity with a sign): the nearest Number to
// D x 10^E, from the exact quotient of bignums, D x 5^E over 1 or D over 5^-E, scaled by 2^E.
func numberParseFloat(b *kbuild.B) {
	b.If(b.Zero(b.Argc()), func() { jsAnswerNumber(b, b.Const(jsNaN)) })
	s := jsStrCell(b, b.Arg(0), func() { b.JSCoerceArg(b.Const(0), coreout.CoerceString) })
	i, n, sign := skipSpaceSign(b, s)
	b.If(b.LeU(b.Add(i.Get(), b.Const(8)), n), func() {
		b.If(b.Eq(b.Load64(b.Add(s, i.Get()), strBytes), b.Const(infinityWord)), func() {
			jsAnswerNumber(b, b.Or(sign.Get(), b.Const(jsInf)))
		})
	})
	isDigit := func(at kbuild.V) kbuild.C {
		return b.And2(b.LtU(at, n), b.LtU(b.Sub(b.Load8(b.Add(s, at), strBytes), b.Const('0')), b.Const(10)))
	}
	digitRun := func(from kbuild.V) kbuild.V {
		j := b.Var(from)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.NotC(isDigit(j.Get())), l.Break)
			j.Set(b.Add(j.Get(), b.Const(1)))
			b.Poll()
		})
		return b.Sub(j.Get(), from)
	}
	intStart := i.Get()
	intCnt := digitRun(intStart)
	at := b.Var(b.Add(intStart, intCnt))
	fracStart := b.Var(b.Const(0))
	fracCnt := b.Var(b.Const(0))
	b.If(b.And2(b.LtU(at.Get(), n), b.Eq(b.Load8(b.Add(s, at.Get()), strBytes), b.Const('.'))), func() {
		fracStart.Set(b.Add(at.Get(), b.Const(1)))
		fracCnt.Set(digitRun(fracStart.Get()))
		b.If(b.Zero(b.Add(intCnt, fracCnt.Get())), func() { jsAnswerNumber(b, b.Const(jsNaN)) })
		at.Set(b.Add(fracStart.Get(), fracCnt.Get()))
	})
	b.If(b.Zero(b.Add(intCnt, fracCnt.Get())), func() { jsAnswerNumber(b, b.Const(jsNaN)) })
	exp := b.Var(b.Const(0))
	expNeg := b.Var(b.Const(0))
	b.If(b.And2(b.LtU(at.Get(), n), b.Eq(b.Or(b.Load8(b.Add(s, at.Get()), strBytes), b.Const(0x20)), b.Const('e'))), func() {
		j := b.Var(b.Add(at.Get(), b.Const(1)))
		neg := b.Var(b.Const(0))
		b.If(b.LtU(j.Get(), n), func() {
			c := b.Load8(b.Add(s, j.Get()), strBytes)
			b.If(b.Or2(b.Eq(c, b.Const('-')), b.Eq(c, b.Const('+'))), func() {
				b.If(b.Eq(c, b.Const('-')), func() { neg.Set(b.Const(1)) })
				j.Set(b.Add(j.Get(), b.Const(1)))
			})
		})
		b.If(isDigit(j.Get()), func() {
			expNeg.Set(neg.Get())
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.NotC(isDigit(j.Get())), l.Break)
				b.If(b.LtU(exp.Get(), b.Const(100000)), func() {
					exp.Set(b.Add(b.Mul(exp.Get(), b.Const(10)), b.Sub(b.Load8(b.Add(s, j.Get()), strBytes), b.Const('0'))))
				})
				j.Set(b.Add(j.Get(), b.Const(1)))
				b.Poll()
			})
		})
	})
	total := b.Add(intCnt, fracCnt.Get())
	digitAt := func(k kbuild.V) kbuild.V {
		c := b.Var(b.Const(0))
		b.IfElse(b.LtU(k, intCnt), func() { c.Set(b.Load8(b.Add(s, b.Add(intStart, k)), strBytes)) }, func() {
			c.Set(b.Load8(b.Add(s, b.Add(fracStart.Get(), b.Sub(k, intCnt))), strBytes))
		})
		return c.Get()
	}
	z := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(z.Get(), total), func() { jsAnswerNumber(b, sign.Get()) })
		b.If(b.Ne(digitAt(z.Get()), b.Const('0')), l.Break)
		z.Set(b.Add(z.Get(), b.Const(1)))
		b.Poll()
	})
	sd := b.Sub(total, z.Get())
	kept := b.Var(sd)
	b.If(b.GtU(sd, b.Const(parseFloatDigits)), func() { kept.Set(b.Const(parseFloatDigits)) })
	end := b.Add(z.Get(), kept.Get())
	sticky := b.Var(b.Const(0))
	k := b.Var(end)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(k.Get(), total), l.Break)
		b.If(b.Ne(digitAt(k.Get()), b.Const('0')), func() { sticky.Set(b.Const(1)) })
		k.Set(b.Add(k.Get(), b.Const(1)))
		b.Poll()
	})
	e := b.Var(b.Sub(b.Add(exp.Get(), intCnt), end))
	b.If(b.NonZero(expNeg.Get()), func() { e.Set(b.Sub(b.Sub(b.Const(0), exp.Get()), b.Sub(end, intCnt))) })
	nd := b.Var(kept.Get())
	b.If(b.NonZero(sticky.Get()), func() {
		nd.Set(b.Add(nd.Get(), b.Const(1)))
		e.Set(b.Sub(e.Get(), b.Const(1)))
	})
	b.If(b.And2(b.Zero(sticky.Get()), b.LeU(nd.Get(), b.Const(18))), func() {
		parseFloatWord(b, digitAt, z.Get(), end, e.Get(), sign.Get())
	})
	mag := b.Add(nd.Get(), e.Get())
	b.If(b.Gt(mag, b.Const(310)), func() { jsAnswerNumber(b, b.Or(sign.Get(), b.Const(jsInf))) })
	b.If(b.Lt(mag, b.ConstI(-325)), func() { jsAnswerNumber(b, sign.Get()) })
	absE := absWord(b, e.Get())
	limbs := b.Add(b.ShrU(b.Add(b.Shl(nd.Get(), 2), b.Mul(absE, b.Const(3))), 5), b.Const(6))
	scratch := allocASCII(b, b.Shl(b.Shl(limbs, 1), 2))
	num := bignum{b: b, base: b.Add(scratch, b.Const(strBytes)), n: limbs}
	den := bignum{b: b, base: b.Add(b.Add(scratch, b.Const(strBytes)), b.Shl(limbs, 2)), n: limbs}
	num.zero()
	at2 := b.Var(z.Get())
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(at2.Get(), end), l.Break)
		num.mulSmall(b.Const(10))
		num.addSmall(b.Sub(digitAt(at2.Get()), b.Const('0')))
		at2.Set(b.Add(at2.Get(), b.Const(1)))
	})
	b.If(b.NonZero(sticky.Get()), func() {
		num.mulSmall(b.Const(10))
		num.addSmall(b.Const(1))
	})
	den.setSmall(b.Const(1))
	b.IfElse(b.Ge(e.Get(), b.Const(0)), func() { num.mulPow(b.Const(5), e.Get()) }, func() { den.mulPow(b.Const(5), absE) })
	a := b.Sub(num.bitLen(), den.bitLen())
	b.IfElse(b.Ge(a, b.Const(0)), func() { den.shlBits(a) }, func() { num.shlBits(b.Sub(b.Const(0), a)) })
	below := b.Var(b.Const(0))
	b.If(b.Eq(num.cmp(den), b.Const(cmpLt)), func() { below.Set(b.ConstI(-1)) })
	ex := b.Add(b.Add(a, below.Get()), e.Get())
	u := b.Var(b.Sub(ex, b.Const(52)))
	b.If(b.Lt(u.Get(), b.ConstI(-1074)), func() { u.Set(b.ConstI(-1074)) })
	s2 := b.Add(a, b.Sub(e.Get(), u.Get()))
	b.IfElse(b.Ge(s2, b.Const(0)), func() { num.shlBits(s2) }, func() { den.shlBits(b.Sub(b.Const(0), s2)) })
	den.shlBits(b.Const(52))
	q := b.Var(b.Const(0))
	j := b.Var(b.Const(52))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.NotC(b.Eq(num.cmp(den), b.Const(cmpLt))), func() {
			num.sub(den)
			q.Set(b.Or(q.Get(), shlv(b, b.Const(1), j.Get())))
		})
		b.If(b.Zero(j.Get()), l.Break)
		den.shr1()
		j.Set(b.Sub(j.Get(), b.Const(1)))
	})
	num.add(num, num)
	c := num.cmp(den)
	b.If(b.Or2(b.Eq(c, b.Const(cmpGt)), b.And2(b.Eq(c, b.Const(cmpEq)), b.NonZero(b.And(q.Get(), b.Const(1))))), func() {
		q.Set(b.Add(q.Get(), b.Const(1)))
	})
	bits := b.Var(b.Add(b.Shl(b.Add(u.Get(), b.Const(1074)), 52), q.Get()))
	b.If(b.GeU(bits.Get(), b.Const(jsInf)), func() { bits.Set(b.Const(jsInf)) })
	jsAnswerNumber(b, b.Or(bits.Get(), sign.Get()))
}

// parseFloatWord answers the Number nearest w * 10^e, w the at most 18 digits from from to end, when
// e is within 18 of 0: w * 10^e is then an integer below 2^63, or w / 10^-e is a quotient of words
// below 2^60, divided bit by bit to 55 bits and a sticky remainder and rounded to nearest, ties to
// even. Outside that range it answers nothing.
func parseFloatWord(b *kbuild.B, digitAt func(kbuild.V) kbuild.V, from, end, e, sign kbuild.V) {
	w := b.Var(b.Const(0))
	at := b.Var(from)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(at.Get(), end), l.Break)
		w.Set(b.Add(b.Mul(w.Get(), b.Const(10)), b.Sub(digitAt(at.Get()), b.Const('0'))))
		at.Set(b.Add(at.Get(), b.Const(1)))
	})
	b.If(b.And2(b.Ge(e, b.Const(0)), b.LeU(b.Add(b.Sub(end, from), e), b.Const(18))), func() {
		p := b.Var(w.Get())
		k := b.Var(e)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Zero(k.Get()), l.Break)
			p.Set(b.Mul(p.Get(), b.Const(10)))
			k.Set(b.Sub(k.Get(), b.Const(1)))
		})
		jsAnswerNumber(b, b.Or(b.I2F(p.Get()), sign))
	})
	b.If(b.And2(b.Lt(e, b.Const(0)), b.Ge(e, b.ConstI(-18))), func() {
		d := b.Var(b.Const(1))
		k := b.Var(b.Sub(b.Const(0), e))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Zero(k.Get()), l.Break)
			d.Set(b.Mul(d.Get(), b.Const(10)))
			k.Set(b.Sub(k.Get(), b.Const(1)))
		})
		bw, bd := jsBits64(b, w.Get()), jsBits64(b, d.Get())
		r := b.Var(shlv(b, w.Get(), b.Sub(b.Const(60), bw)))
		dn := shlv(b, d.Get(), b.Sub(b.Const(60), bd))
		q := b.Var(b.Const(0))
		i := b.Var(b.Const(55))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Zero(i.Get()), l.Break)
			q.Set(b.Shl(q.Get(), 1))
			b.If(b.GeU(r.Get(), dn), func() {
				q.Set(b.Or(q.Get(), b.Const(1)))
				r.Set(b.Sub(r.Get(), dn))
			})
			r.Set(b.Shl(r.Get(), 1))
			i.Set(b.Sub(i.Get(), b.Const(1)))
		})
		drop := b.Var(b.Const(1))
		b.If(b.GeU(q.Get(), b.Const(1<<54)), func() { drop.Set(b.Const(2)) })
		mant := b.Var(shrv(b, q.Get(), drop.Get()))
		half := shlv(b, b.Const(1), b.Sub(drop.Get(), b.Const(1)))
		rest := b.Or(b.And(q.Get(), b.Sub(half, b.Const(1))), r.Get())
		b.If(b.NonZero(b.And(q.Get(), half)), func() {
			b.If(b.Or2(b.NonZero(rest), b.NonZero(b.And(mant.Get(), b.Const(1)))), func() {
				mant.Set(b.Add(mant.Get(), b.Const(1)))
			})
		})
		field := b.Var(b.Add(b.Sub(b.Add(drop.Get(), bw), bd), b.Const(jsExpBias+52-54)))
		b.If(b.Eq(mant.Get(), b.Const(1<<53)), func() {
			mant.Set(b.Const(jsMantBit))
			field.Set(b.Add(field.Get(), b.Const(1)))
		})
		jsAnswerNumber(b, b.Or(b.Or(b.Shl(field.Get(), 52), b.And(mant.Get(), b.Const(jsMantBit-1))), sign))
	})
}

// infinityWord is "Infinity" as the word its bytes make.
const infinityWord = 0x7974696e69666e49
