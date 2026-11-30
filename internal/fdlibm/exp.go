package fdlibm

const (
	invln2   = 1.44269504088896338700e+00 // 0x3FF71547, 0x652B82FE
	huge     = 1.0e+300
	twom1000 = 9.33263618503218878990e-302 // 2**-1000
	two1023  = 8.988465674311579539e307    // 0x1p1023
)

// twoPow is INSERT_WORDS(2^k): 0x3FF00000 + (k << 20) as the high word.
func (m M[V, C, L]) twoPow(k V) V {
	return m.insert(m.O.Add(m.W(0x3ff00000), m.O.Shl(k, 20)), m.W(0))
}

// Exp is e to the power x.
func (m M[V, C, L]) Exp(x V) V {
	o := m.O
	const oThreshold, uThreshold = 7.09782712893383973096e+02, -7.45133219101941108420e+02
	return m.fn(func(ret func(V)) {
		h := o.ShrU(x, 32)
		xsb := o.And(o.ShrU(h, 31), m.W(1))
		hx := o.And(h, m.W(0x7fffffff))
		neg := o.Ne(xsb, m.W(0))
		o.If(o.GeU(hx, m.W(0x40862e42)), func() {
			o.If(o.GeU(hx, m.W(0x7ff00000)), func() {
				o.If(o.Ne(o.Or(o.And(hx, m.W(0xfffff)), m.lo(x)), m.W(0)), func() { ret(m.add(x, x)) })
				o.If(neg, func() { ret(m.F(0)) })
				ret(x)
			})
			o.If(o.FGt(x, m.F(oThreshold)), func() { ret(m.mul(m.F(huge), m.F(huge))) })
			o.If(o.FLt(x, m.F(uThreshold)), func() { ret(m.mul(m.F(twom1000), m.F(twom1000))) })
		})
		k, hi, lo, xr := o.Var(m.W(0)), o.Var(m.F(0)), o.Var(m.F(0)), o.Var(x)
		o.IfElse(o.Gt(hx, m.W(0x3fd62e42)), func() {
			o.IfElse(o.Lt(hx, m.W(0x3ff0a2b2)), func() {
				o.If(o.FEq(x, m.F(1)), func() { ret(m.F(2.718281828459045)) })
				o.IfElse(neg, func() {
					hi.Set(m.sub(x, m.F(-ln2Hi)))
					lo.Set(m.F(-ln2Lo))
					k.Set(m.W(-1))
				}, func() {
					hi.Set(m.sub(x, m.F(ln2Hi)))
					lo.Set(m.F(ln2Lo))
					k.Set(m.W(1))
				})
			}, func() {
				half := o.Var(m.F(0.5))
				o.If(neg, func() { half.Set(m.F(-0.5)) })
				k.Set(o.F2I(m.add(m.mul(m.F(invln2), x), half.Get())))
				t := o.I2F(k.Get())
				hi.Set(m.sub(x, m.mul(t, m.F(ln2Hi))))
				lo.Set(m.mul(t, m.F(ln2Lo)))
			})
			xr.Set(m.sub(hi.Get(), lo.Get()))
		}, func() {
			o.If(o.Lt(hx, m.W(0x3e300000)), func() {
				o.If(o.FGt(m.add(m.F(huge), x), m.F(1)), func() { ret(m.add(m.F(1), x)) })
			})
		})
		xv, kv := xr.Get(), k.Get()
		t := m.mul(xv, xv)
		kLow := o.Lt(kv, m.W(-1021))
		twopk := o.Var(m.twoPow(kv))
		o.If(kLow, func() { twopk.Set(m.twoPow(o.Add(kv, m.W(1000)))) })
		c := m.sub(xv, m.mul(t, m.poly(t, 1.66666666666666019037e-01, -2.77777777770155933842e-03,
			6.61375632143793436117e-05, -1.65339022054652515390e-06, 4.13813679705723846039e-08)))
		o.If(o.Eq(kv, m.W(0)), func() {
			ret(m.sub(m.F(1), m.sub(m.div(m.mul(xv, c), m.sub(c, m.F(2))), xv)))
		})
		y := m.sub(m.F(1), m.sub(m.sub(lo.Get(), m.div(m.mul(xv, c), m.sub(m.F(2), c))), hi.Get()))
		o.If(kLow, func() { ret(m.mul(m.mul(y, twopk.Get()), m.F(twom1000))) })
		o.If(o.Eq(kv, m.W(1024)), func() { ret(m.mul(m.mul(y, m.F(2)), m.F(two1023))) })
		ret(m.mul(y, twopk.Get()))
	})
}

// Expm1 is e to the power x, minus 1, accurate for x near 0.
func (m M[V, C, L]) Expm1(x V) V {
	o := m.O
	const oThreshold, tiny = 7.09782712893383973096e+02, 1.0e-300
	return m.fn(func(ret func(V)) {
		h := o.ShrU(x, 32)
		neg := o.Ne(o.And(h, m.W(0x80000000)), m.W(0))
		hx := o.And(h, m.W(0x7fffffff))
		o.If(o.GeU(hx, m.W(0x4043687a)), func() {
			o.If(o.GeU(hx, m.W(0x40862e42)), func() {
				o.If(o.GeU(hx, m.W(0x7ff00000)), func() {
					o.If(o.Ne(o.Or(o.And(hx, m.W(0xfffff)), m.lo(x)), m.W(0)), func() { ret(m.add(x, x)) })
					o.If(neg, func() { ret(m.F(-1)) })
					ret(x)
				})
				o.If(o.FGt(x, m.F(oThreshold)), func() { ret(m.mul(m.F(huge), m.F(huge))) })
			})
			o.If(neg, func() {
				o.If(o.FLt(m.add(x, m.F(tiny)), m.F(0)), func() { ret(m.sub(m.F(tiny), m.F(1))) })
			})
		})
		k, xr, c := o.Var(m.W(0)), o.Var(x), o.Var(m.F(0))
		o.IfElse(o.Gt(hx, m.W(0x3fd62e42)), func() {
			hi, lo := o.Var(m.F(0)), o.Var(m.F(0))
			o.IfElse(o.Lt(hx, m.W(0x3ff0a2b2)), func() {
				o.IfElse(neg, func() {
					hi.Set(m.add(x, m.F(ln2Hi)))
					lo.Set(m.F(-ln2Lo))
					k.Set(m.W(-1))
				}, func() {
					hi.Set(m.sub(x, m.F(ln2Hi)))
					lo.Set(m.F(ln2Lo))
					k.Set(m.W(1))
				})
			}, func() {
				half := o.Var(m.F(0.5))
				o.If(neg, func() { half.Set(m.F(-0.5)) })
				k.Set(o.F2I(m.add(m.mul(m.F(invln2), x), half.Get())))
				t := o.I2F(k.Get())
				hi.Set(m.sub(x, m.mul(t, m.F(ln2Hi))))
				lo.Set(m.mul(t, m.F(ln2Lo)))
			})
			xr.Set(m.sub(hi.Get(), lo.Get()))
			c.Set(m.sub(m.sub(hi.Get(), xr.Get()), lo.Get()))
		}, func() {
			o.If(o.Lt(hx, m.W(0x3c900000)), func() {
				t := m.add(m.F(huge), x)
				ret(m.sub(x, m.sub(t, m.add(m.F(huge), x))))
			})
		})
		xv, kv := xr.Get(), k.Get()
		hfx := m.mul(m.F(0.5), xv)
		hxs := m.mul(xv, hfx)
		r1 := m.add(m.F(1), m.mul(hxs, m.poly(hxs, -3.33333333333331316428e-02, 1.58730158725481460165e-03,
			-7.93650757867487942473e-05, 4.00821782732936239552e-06, -2.01099218183624371326e-07)))
		t := m.sub(m.F(3), m.mul(r1, hfx))
		e := m.mul(hxs, m.div(m.sub(r1, t), m.sub(m.F(6), m.mul(xv, t))))
		o.If(o.Eq(kv, m.W(0)), func() { ret(m.sub(xv, m.sub(m.mul(xv, e), hxs))) })
		twopk := m.twoPow(kv)
		e = m.sub(m.mul(xv, m.sub(e, c.Get())), c.Get())
		e = m.sub(e, hxs)
		o.If(o.Eq(kv, m.W(-1)), func() { ret(m.sub(m.mul(m.F(0.5), m.sub(xv, e)), m.F(0.5))) })
		o.If(o.Eq(kv, m.W(1)), func() {
			o.If(o.FLt(xv, m.F(-0.25)), func() { ret(m.mul(m.F(-2), m.sub(e, m.add(xv, m.F(0.5))))) })
			ret(m.add(m.F(1), m.mul(m.F(2), m.sub(xv, e))))
		})
		o.If(o.Or2(o.Le(kv, m.W(-2)), o.Gt(kv, m.W(56))), func() {
			y := o.Var(m.sub(m.F(1), m.sub(e, xv)))
			o.IfElse(o.Eq(kv, m.W(1024)), func() { y.Set(m.mul(m.mul(y.Get(), m.F(2)), m.F(8.98846567431158e+307))) },
				func() { y.Set(m.mul(y.Get(), twopk)) })
			ret(m.sub(y.Get(), m.F(1)))
		})
		o.If(o.Lt(kv, m.W(20)), func() {
			t := m.setHi(m.F(1), o.Sub(m.W(0x3ff00000), m.shrv(m.W(0x200000), kv)))
			ret(m.mul(m.sub(t, m.sub(e, xv)), twopk))
		})
		t2 := m.setHi(m.F(1), o.Shl(o.Sub(m.W(0x3ff), kv), 20))
		y := m.add(m.sub(xv, m.add(e, t2)), m.F(1))
		ret(m.mul(y, twopk))
	})
}
