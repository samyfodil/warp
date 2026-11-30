package fdlibm

import "math"

// LibmLog is glibc's log (since 2.28): near 1 a polynomial of r = x-1 with its square's leading
// term exact, elsewhere x = 2^k z, z near a table center c, log(c) + k*ln2 + log1p(z/c - 1).
func (m M[V, C, L]) LibmLog(x V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		lo1, hi1 := math.Float64bits(1-0x1p-4), math.Float64bits(1+0x1.09p-4)
		o.If(o.LtU(o.Sub(x, o.Const(lo1)), o.Const(hi1-lo1)), func() {
			b := libmLogPoly1
			r := m.sub(x, m.F(1))
			r2 := m.mul(r, r)
			r3 := m.mul(r, r2)
			inner := m.ma(r3, m.F(b[10]), m.ma(r2, m.F(b[9]), m.ma(r, m.F(b[8]), m.F(b[7]))))
			mid := m.ma(r3, inner, m.ma(r2, m.F(b[6]), m.ma(r, m.F(b[5]), m.F(b[4]))))
			outer := m.ma(r3, mid, m.ma(r2, m.F(b[3]), m.ma(r, m.F(b[2]), m.F(b[1]))))
			w := m.mul(r, m.F(0x1p27))
			rhi := m.sub(m.add(r, w), w)
			rlo := m.sub(r, rhi)
			w = m.mul(m.mul(rhi, rhi), m.F(b[0]))
			hi := m.add(r, w)
			lo := m.add(m.sub(r, hi), w)
			lo = m.ma(m.mul(m.F(b[0]), rlo), m.add(rhi, r), lo)
			ret(m.add(m.ma(r3, outer, lo), hi))
		})
		ix := o.Var(x)
		top := o.ShrU(x, 48)
		o.If(o.GeU(o.Sub(top, m.W(0x0010)), m.W(0x7ff0-0x0010)), func() {
			o.If(o.Eq(o.Shl(x, 1), m.W(0)), func() { ret(o.Const(math.Float64bits(math.Inf(-1)))) })
			o.If(o.Eq(x, o.Const(expInf)), func() { ret(x) })
			o.If(o.GtU(m.abs(x), o.Const(expInf)), func() { ret(o.Or(x, o.Const(quietBit))) })
			o.If(o.Ne(o.ShrU(x, 63), m.W(0)), func() { ret(m.F(nan)) })
			ix.Set(o.Sub(m.mul(x, m.F(0x1p52)), o.Const(52<<52)))
		})
		tmp := o.Sub(ix.Get(), o.Const(libmLogOff))
		row := o.Add(o.Tab(), o.Shl(o.And(o.ShrU(tmp, 45), m.W(127)), 5))
		kd := o.I2F(o.Sar(tmp, 52))
		z := o.Sub(ix.Get(), o.And(tmp, o.Const(0xfff<<52)))
		invc, logc := o.Load(row, int32(tabLog)), o.Load(row, int32(tabLog+8))
		var r V
		if m.Unfused {
			r = m.mul(m.sub(m.sub(z, o.Load(row, int32(tabLog+16))), o.Load(row, int32(tabLog+24))), invc)
		} else {
			r = o.FMA(z, invc, m.F(-1))
		}
		w := m.ma(kd, m.F(libmLogLn2hi), logc)
		hi := m.add(w, r)
		lo := m.ma(kd, m.F(libmLogLn2lo), m.add(m.sub(w, hi), r))
		r2 := m.mul(r, r)
		a := libmLogPoly
		p := m.ma(r2, m.ma(r, m.F(a[4]), m.F(a[3])), m.ma(r, m.F(a[2]), m.F(a[1])))
		ret(m.add(m.ma(m.mul(r, r2), p, m.ma(r2, m.F(a[0]), lo)), hi))
	})
}

// LibmLog10 is glibc's log10: fdlibm's, of glibc's log, x = 2^k m with m in [1, 2) where k >= 0
// and in [0.5, 1) where k < 0, k*log10(2) split in two.
func (m M[V, C, L]) LibmLog10(x V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		hx, k := o.Var(x), o.Var(m.W(0))
		o.If(o.Lt(x, m.W(0x0010000000000000)), func() {
			o.If(o.Eq(m.abs(x), m.W(0)), func() { ret(o.Const(math.Float64bits(math.Inf(-1)))) })
			o.If(o.Lt(x, m.W(0)), func() {
				o.If(o.GtU(m.abs(x), o.Const(expInf)), func() { ret(o.Or(x, o.Const(quietBit))) })
				ret(m.F(nan))
			})
			k.Set(m.W(-54))
			hx.Set(m.mul(x, m.F(0x1p54)))
		})
		o.If(o.GeU(hx.Get(), o.Const(expInf)), func() { ret(m.add(hx.Get(), hx.Get())) })
		e := o.Add(k.Get(), o.Sub(o.ShrU(hx.Get(), 52), m.W(1023)))
		i := o.ShrU(e, 63)
		y := o.I2F(o.Add(e, i))
		z := o.Or(o.And(hx.Get(), o.Const(mantMask)), o.Shl(o.Sub(m.W(0x3ff), i), 52))
		t := m.add(m.mul(y, m.F(3.69423907715893078616e-13)), m.mul(m.F(4.34294481903251816668e-01), m.LibmLog(z)))
		ret(m.add(t, m.mul(y, m.F(3.01029995663611771306e-01))))
	})
}
