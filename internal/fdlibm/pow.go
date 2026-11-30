package fdlibm

// glibc's pow (Szabolcs Nagy's, since glibc 2.28), which V8 calls by std::pow. Built for a machine
// with fused multiply-add, the compiler fuses each product whose one use is a sum with that sum;
// ma is such a sum.
const (
	powLn2hi       = 0x1.62e42fefa3800p-1
	powLn2lo       = 0x1.ef35793c76730p-45
	powOff         = 0x3fe6955500000000
	expInvLn2N     = 0x1.71547652b82fep+7
	expNegLn2hiN   = -0x1.62e42fefa0000p-8
	expNegLn2loN   = -0x1.cf79abc9e3b3ap-47
	expShift       = 0x1.8p52
	powSignBias    = 0x800 << 7
	powInfBits     = 0x7ff0000000000000
	powOneBits     = 0x3ff0000000000000
	powHiMask27    = 0xfffffffff8000000
	powSpecialStep = 0x43e - 0x3be
)

var (
	powA    = [7]float64{-0x1p-1, 0x1.555555555556p-2 * -2, -0x1.0000000000006p-2 * -2, 0x1.999999959554ep-3 * 4, -0x1.555555529a47ap-3 * 4, 0x1.2495b9b4845e9p-3 * -8, -0x1.0002b8b263fc3p-3 * -8}
	expPoly = [4]float64{0x1.ffffffffffdbdp-2, 0x1.555555555543cp-3, 0x1.55555cf172b91p-5, 0x1.1111167a4d017p-7}
)

// ma is a*b + c, rounded once unless Unfused.
func (m M[V, C, L]) ma(a, b, c V) V {
	if m.Unfused {
		return m.add(m.mul(a, b), c)
	}
	return m.O.FMA(a, b, c)
}

// powLog is log(x), x's bits ix normalized, as hi + lo with about 15 more bits.
func (m M[V, C, L]) powLog(ix V) (hi, lo V) {
	o := m.O
	tmp := o.Sub(ix, o.Const(powOff))
	row := o.Add(o.Tab(), o.Shl(o.And(o.ShrU(tmp, 45), m.W(127)), 5))
	kd := o.I2F(o.Sar(tmp, 52))
	iz := o.Sub(ix, o.And(tmp, o.Const(0xfff<<52)))
	invc, logc, logctail := o.Load(row, int32(tabPowLog)), o.Load(row, int32(tabPowLog+16)), o.Load(row, int32(tabPowLog+24))
	var r, rhi, rlo V
	if m.Unfused {
		zhi := o.And(o.Add(iz, o.Const(1<<31)), o.Const(0xffffffff00000000))
		zlo := m.sub(iz, zhi)
		rhi = m.sub(m.mul(zhi, invc), m.F(1))
		rlo = m.mul(zlo, invc)
		r = m.add(rhi, rlo)
	} else {
		r = o.FMA(iz, invc, m.F(-1))
	}
	t1 := m.ma(kd, m.F(powLn2hi), logc)
	t2 := m.add(t1, r)
	lo1 := m.ma(kd, m.F(powLn2lo), logctail)
	lo2 := m.add(m.sub(t1, t2), r)
	ar := m.mul(m.F(powA[0]), r)
	ar2 := m.mul(r, ar)
	ar3 := m.mul(r, ar2)
	var lo3, lo4 V
	if m.Unfused {
		arhi := m.mul(m.F(powA[0]), rhi)
		arhi2 := m.mul(rhi, arhi)
		hi = m.add(t2, arhi2)
		lo3 = m.mul(rlo, m.add(ar, arhi))
		lo4 = m.add(m.sub(t2, hi), arhi2)
	} else {
		hi = m.add(t2, ar2)
		lo3 = o.FMA(ar, r, m.neg(ar2))
		lo4 = m.add(m.sub(t2, hi), ar2)
	}
	p := m.mul(ar3, m.ma(ar2, m.ma(ar2, m.ma(r, m.F(powA[6]), m.F(powA[5])), m.ma(r, m.F(powA[4]), m.F(powA[3]))),
		m.ma(r, m.F(powA[2]), m.F(powA[1]))))
	l := m.add(m.add(m.add(m.add(lo1, lo2), lo3), lo4), p)
	y := m.add(hi, l)
	return y, m.add(m.sub(hi, y), l)
}

// powExp is exp(x + xtail), negated for a sign of powSignBias.
func (m M[V, C, L]) powExp(x, xtail, sign V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		signed := func(v V) V {
			r := o.Var(v)
			o.If(o.Ne(sign, m.W(0)), func() { r.Set(m.neg(v)) })
			return r.Get()
		}
		abstop := o.And(o.ShrU(x, 52), m.W(0x7ff))
		special := o.GeU(o.Sub(abstop, m.W(0x3c9)), m.W(0x408-0x3c9))
		o.If(special, func() {
			o.If(o.LtU(abstop, m.W(0x3c9)), func() { ret(signed(m.F(1))) })
			o.If(o.GeU(abstop, m.W(0x409)), func() {
				o.If(o.Ne(o.ShrU(x, 63), m.W(0)), func() { ret(signed(m.F(0))) })
				ret(signed(m.F(inf)))
			})
		})
		kd := m.ma(m.F(expInvLn2N), x, m.F(expShift))
		ki := kd
		kd = m.sub(kd, m.F(expShift))
		r := m.add(m.ma(kd, m.F(expNegLn2loN), m.ma(kd, m.F(expNegLn2hiN), x)), xtail)
		row := o.Add(o.Tab(), o.Shl(o.And(ki, m.W(127)), 4))
		top := o.Shl(o.Add(ki, sign), 45)
		tail := o.Load(row, int32(tabExp))
		sbits := o.Add(o.Load(row, int32(tabExp+8)), top)
		r2 := m.mul(r, r)
		tmp := m.ma(m.mul(r2, r2), m.ma(r, m.F(expPoly[3]), m.F(expPoly[2])),
			m.ma(r2, m.ma(r, m.F(expPoly[1]), m.F(expPoly[0])), m.add(tail, r)))
		o.If(special, func() {
			// The scale's exponent may have left the range: the result is made at a scale 2^1009
			// apart (k > 0) or 2^-1022 apart (k < 0), rounded once in the subnormal range.
			o.If(o.Eq(o.And(ki, m.W(0x80000000)), m.W(0)), func() {
				scale := o.Sub(sbits, o.Const(1009<<52))
				ret(m.mul(m.F(0x1p1009), m.ma(scale, tmp, scale)))
			})
			scale := o.Add(sbits, o.Const(1022<<52))
			st := m.mul(scale, tmp)
			y := o.Var(m.add(scale, st))
			o.If(o.FLt(m.abs(y.Get()), m.F(1)), func() {
				yv := y.Get()
				one := o.Var(m.F(1))
				o.If(o.FLt(yv, m.F(0)), func() { one.Set(m.F(-1)) })
				lo := m.add(m.sub(scale, yv), st)
				hi := m.add(one.Get(), yv)
				lo = m.add(m.add(m.sub(one.Get(), hi), yv), lo)
				y.Set(m.sub(m.add(hi, lo), one.Get()))
				o.If(o.FEq(y.Get(), m.F(0)), func() { y.Set(o.And(scale, o.Const(1<<63))) })
			})
			ret(m.mul(m.F(0x1p-1022), y.Get()))
		})
		ret(m.ma(sbits, tmp, sbits))
	})
}

// checkint is 0 when y's bits iy are no integer, 1 for an odd integer and 2 for an even one, iy
// finite and nonzero.
func (m M[V, C, L]) checkint(iy V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		e := o.And(o.ShrU(iy, 52), m.W(0x7ff))
		o.If(o.LtU(e, m.W(0x3ff)), func() { ret(m.W(0)) })
		o.If(o.GtU(e, m.W(0x3ff+52)), func() { ret(m.W(2)) })
		bit := m.shlv(m.W(1), o.Sub(m.W(0x3ff+52), e))
		o.If(o.Ne(o.And(iy, o.Sub(bit, m.W(1))), m.W(0)), func() { ret(m.W(0)) })
		o.If(o.Ne(o.And(iy, bit), m.W(0)), func() { ret(m.W(1)) })
		ret(m.W(2))
	})
}

// Pow is glibc's pow.
func (m M[V, C, L]) Pow(x, y V) V {
	o := m.O
	zeroInfNaN := func(i V) C { return o.GeU(o.Sub(o.Shl(i, 1), m.W(1)), o.Const(2*powInfBits-1)) }
	signaling := func(i V) C { return o.GtU(o.Shl(o.Xor(i, o.Const(1<<51)), 1), o.Const(2*0x7ff8000000000000)) }
	return m.fn(func(ret func(V)) {
		sign, ix, topx := o.Var(m.W(0)), o.Var(x), o.Var(o.ShrU(x, 52))
		topy := o.ShrU(y, 52)
		ytop := o.And(topy, m.W(0x7ff))
		yOut := o.GeU(o.Sub(ytop, m.W(0x3be)), m.W(powSpecialStep))
		o.If(o.Or2(o.GeU(o.Sub(topx.Get(), m.W(1)), m.W(0x7fe)), yOut), func() {
			o.If(zeroInfNaN(y), func() {
				o.If(o.Eq(o.Shl(y, 1), m.W(0)), func() {
					o.If(signaling(x), func() { ret(m.add(x, y)) })
					ret(m.F(1))
				})
				o.If(o.Eq(x, o.Const(powOneBits)), func() {
					o.If(signaling(y), func() { ret(m.add(x, y)) })
					ret(m.F(1))
				})
				o.If(o.Or2(o.GtU(o.Shl(x, 1), o.Const(2*powInfBits)), o.GtU(o.Shl(y, 1), o.Const(2*powInfBits))), func() { ret(m.add(x, y)) })
				o.If(o.Eq(o.Shl(x, 1), o.Const(2*powOneBits)), func() { ret(m.F(1)) })
				below := o.LtU(o.Shl(x, 1), o.Const(2*powOneBits))
				o.If(o.Or2(o.And2(below, o.Eq(o.ShrU(y, 63), m.W(0))), o.And2(o.NotC(below), o.Ne(o.ShrU(y, 63), m.W(0)))), func() { ret(m.F(0)) })
				ret(m.mul(y, y))
			})
			o.If(zeroInfNaN(x), func() {
				x2 := o.Var(m.mul(x, x))
				o.If(o.Ne(o.ShrU(x, 63), m.W(0)), func() {
					o.If(o.Eq(m.checkint(y), m.W(1)), func() { x2.Set(m.neg(x2.Get())) })
				})
				o.If(o.Ne(o.ShrU(y, 63), m.W(0)), func() { ret(m.div(m.F(1), x2.Get())) })
				ret(x2.Get())
			})
			o.If(o.Ne(o.ShrU(x, 63), m.W(0)), func() {
				yint := m.checkint(y)
				o.If(o.Eq(yint, m.W(0)), func() {
					d := m.sub(x, x)
					ret(m.div(d, d))
				})
				o.If(o.Eq(yint, m.W(1)), func() { sign.Set(m.W(powSignBias)) })
				ix.Set(m.abs(x))
				topx.Set(o.And(topx.Get(), m.W(0x7ff)))
			})
			o.If(yOut, func() {
				o.If(o.Eq(ix.Get(), o.Const(powOneBits)), func() { ret(m.F(1)) })
				o.If(o.LtU(ytop, m.W(0x3be)), func() {
					o.If(o.GtU(ix.Get(), o.Const(powOneBits)), func() { ret(m.add(m.F(1), y)) })
					ret(m.sub(m.F(1), y))
				})
				above := o.GtU(ix.Get(), o.Const(powOneBits))
				up := o.LtU(topy, m.W(0x800))
				o.If(o.Or2(o.And2(above, up), o.And2(o.NotC(above), o.NotC(up))), func() { ret(m.F(inf)) })
				ret(m.F(0))
			})
			o.If(o.Eq(topx.Get(), m.W(0)), func() {
				ix.Set(o.Sub(m.abs(m.mul(x, m.F(0x1p52))), o.Const(52<<52)))
			})
		})
		hi, lo := m.powLog(ix.Get())
		var ehi, elo V
		if m.Unfused {
			yhi := o.And(y, o.Const(powHiMask27))
			ylo := m.sub(y, yhi)
			lhi := o.And(hi, o.Const(powHiMask27))
			llo := m.add(m.sub(hi, lhi), lo)
			ehi = m.mul(yhi, lhi)
			elo = m.add(m.mul(ylo, lhi), m.mul(y, llo))
		} else {
			ehi = m.mul(y, hi)
			elo = o.FMA(y, lo, o.FMA(y, hi, m.neg(ehi)))
		}
		ret(m.powExp(ehi, elo, sign.Get()))
	})
}

// JSPow is V8's Math.pow and **: NaN for a NaN exponent and for an infinite one of a base of
// magnitude 1; x*x for an exponent of 2, the root of x + 0 for one of 0.5 (Infinity for an infinite
// x), as V8's compilers make them; else glibc's pow.
func (m M[V, C, L]) JSPow(x, y V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		o.If(o.GtU(m.abs(y), o.Const(powInfBits)), func() { ret(m.F(nan)) })
		o.If(o.And2(o.Eq(m.abs(y), o.Const(powInfBits)), o.Eq(m.abs(x), o.Const(powOneBits))), func() { ret(m.F(nan)) })
		o.If(o.Eq(y, o.Const(0x4000000000000000)), func() { ret(m.mul(x, x)) })
		o.If(o.Eq(y, o.Const(0x3fe0000000000000)), func() {
			o.If(o.Eq(m.abs(x), o.Const(powInfBits)), func() { ret(m.F(inf)) })
			ret(m.FSqrt(m.add(x, m.F(0))))
		})
		ret(m.Pow(x, y))
	})
}
