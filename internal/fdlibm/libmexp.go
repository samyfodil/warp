package fdlibm

import "math"

// glibc's exp2 (since 2.28): its shift of x to a multiple of 1/128 and the polynomial of 2^r.
const exp2Shift = 0x1.8p45

var exp2Poly = [5]float64{0x1.62e42fefa39efp-1, 0x1.ebfbdff82c424p-3, 0x1.c6b08d70cf4b5p-5, 0x1.3b2abd24650ccp-7, 0x1.5d7e09b4e3a84p-10}

// libmExpSpecial answers x, a NaN, an infinity or of magnitude at least 1024, or below 2^-54, as
// glibc's exp and exp2 do; under is the bits of the least x whose result is not zero (exp's
// underflow for any negative x past 1024).
func (m M[V, C, L]) libmExpSpecial(x V, abstop V, under uint64, ret func(V)) {
	o := m.O
	o.If(o.LtU(abstop, m.W(0x3c9)), func() { ret(m.add(m.F(1), x)) })
	o.If(o.GeU(abstop, m.W(0x409)), func() {
		o.If(o.Eq(x, o.Const(math.Float64bits(math.Inf(-1)))), func() { ret(m.F(0)) })
		o.If(o.GeU(abstop, m.W(0x7ff)), func() { ret(m.add(m.F(1), x)) })
		o.If(o.Eq(o.ShrU(x, 63), m.W(0)), func() { ret(m.F(inf)) })
		o.If(o.GeU(x, o.Const(under)), func() { ret(m.F(0)) })
	})
}

// LibmExp is glibc's exp (since 2.28): Pow's exp, of x alone.
func (m M[V, C, L]) LibmExp(x V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		abstop := o.And(o.ShrU(x, 52), m.W(0x7ff))
		o.If(o.GeU(o.Sub(abstop, m.W(0x3c9)), m.W(0x408-0x3c9)), func() {
			m.libmExpSpecial(x, abstop, 1<<63, ret)
		})
		ret(m.powExp(x, m.F(0), m.W(0)))
	})
}

// Exp2 is glibc's exp2 (since 2.28): 2^x as 2^(k/128) from the exp table times a polynomial of the
// rest r, |r| <= 1/256.
func (m M[V, C, L]) Exp2(x V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		abstop := o.And(o.ShrU(x, 52), m.W(0x7ff))
		big := o.Var(m.W(0))
		o.If(o.GeU(o.Sub(abstop, m.W(0x3c9)), m.W(0x408-0x3c9)), func() {
			m.libmExpSpecial(x, abstop, math.Float64bits(-1075), ret)
			o.If(o.GtU(o.Shl(x, 1), o.Const(math.Float64bits(928)<<1)), func() { big.Set(m.W(1)) })
		})
		kd := m.add(x, m.F(exp2Shift))
		ki := kd
		r := m.sub(x, m.sub(kd, m.F(exp2Shift)))
		row := o.Add(o.Tab(), o.Shl(o.And(ki, m.W(127)), 4))
		tail := o.Load(row, int32(tabExp))
		sbits := o.Add(o.Load(row, int32(tabExp+8)), o.Shl(ki, 45))
		r2 := m.mul(r, r)
		p := exp2Poly
		tmp := m.ma(m.mul(r2, r2), m.ma(r, m.F(p[4]), m.F(p[3])),
			m.ma(r2, m.ma(r, m.F(p[2]), m.F(p[1])), m.ma(r, m.F(p[0]), tail)))
		o.If(o.Ne(big.Get(), m.W(0)), func() {
			o.If(o.Eq(o.And(ki, m.W(0x80000000)), m.W(0)), func() {
				scale := o.Sub(sbits, o.Const(1<<52))
				ret(m.mul(m.F(2), m.ma(scale, tmp, scale)))
			})
			scale := o.Add(sbits, o.Const(1022<<52))
			st := m.mul(scale, tmp)
			y := o.Var(m.add(scale, st))
			o.If(o.FLt(y.Get(), m.F(1)), func() {
				yv := y.Get()
				lo := m.add(m.sub(scale, yv), st)
				hi := m.add(m.F(1), yv)
				lo = m.add(m.add(m.sub(m.F(1), hi), yv), lo)
				y.Set(m.sub(m.add(hi, lo), m.F(1)))
				o.If(o.FEq(y.Get(), m.F(0)), func() { y.Set(m.F(0)) })
			})
			ret(m.mul(m.F(0x1p-1022), y.Get()))
		})
		ret(m.ma(sbits, tmp, sbits))
	})
}
