package fdlibm

const (
	ln2Hi = 6.93147180369123816490e-01 // 3fe62e42 fee00000
	ln2Lo = 1.90821492927058770002e-10 // 3dea39ef 35793c76
	two54 = 1.80143985094819840000e+16 // 43500000 00000000
)

// lg are the coefficients of log's and k_log1p's polynomial, Lg1 to Lg7.
var lg = [8]float64{0, 6.666666666666735130e-01, 3.999999999940941908e-01, 2.857142874366239149e-01,
	2.222219843214978396e-01, 1.818357216161805012e-01, 1.531383769920937332e-01, 1.479819860511658591e-01}

// logR is t2 + t1 of log and k_log1p: the polynomial in z = s*s, by its even and odd terms.
func (m M[V, C, L]) logR(z V) V {
	w := m.mul(z, z)
	t1 := m.mul(w, m.poly(w, lg[2], lg[4], lg[6]))
	t2 := m.mul(z, m.poly(w, lg[1], lg[3], lg[5], lg[7]))
	return m.add(t2, t1)
}

// Log is the natural logarithm.
func (m M[V, C, L]) Log(x V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		hx, xv, k := o.Var(m.hi(x)), o.Var(x), o.Var(m.W(0))
		lx := m.lo(x)
		o.If(o.Lt(hx.Get(), m.W(0x00100000)), func() {
			o.If(o.Eq(o.Or(o.And(hx.Get(), m.W(0x7fffffff)), lx), m.W(0)), func() { ret(m.F(-inf)) })
			o.If(o.Lt(hx.Get(), m.W(0)), func() { ret(m.F(nan)) })
			k.Set(m.W(-54))
			xv.Set(m.mul(xv.Get(), m.F(two54)))
			hx.Set(m.hi(xv.Get()))
		})
		o.If(o.Ge(hx.Get(), m.W(0x7ff00000)), func() { ret(m.add(xv.Get(), xv.Get())) })
		kk := o.Add(k.Get(), o.Sub(o.Sar(hx.Get(), 20), m.W(1023)))
		h := o.And(hx.Get(), m.W(0x000fffff))
		i := o.And(o.Add(h, m.W(0x95f64)), m.W(0x100000))
		xn := m.setHi(xv.Get(), o.Or(h, o.Xor(i, m.W(0x3ff00000))))
		kk = o.Add(kk, o.Sar(i, 20))
		f := m.sub(xn, m.F(1))
		dk := o.I2F(kk)
		kZero := o.Eq(kk, m.W(0))
		o.If(o.Lt(o.And(m.W(0x000fffff), o.Add(m.W(2), h)), m.W(3)), func() {
			o.If(o.FEq(f, m.F(zero)), func() {
				o.If(kZero, func() { ret(m.F(zero)) })
				ret(m.add(m.mul(dk, m.F(ln2Hi)), m.mul(dk, m.F(ln2Lo))))
			})
			r := m.mul(m.mul(f, f), m.sub(m.F(0.5), m.mul(m.F(0.33333333333333333), f)))
			o.If(kZero, func() { ret(m.sub(f, r)) })
			ret(m.sub(m.mul(dk, m.F(ln2Hi)), m.sub(m.sub(r, m.mul(dk, m.F(ln2Lo))), f)))
		})
		s := m.div(f, m.add(m.F(2), f))
		r := m.logR(m.mul(s, s))
		i2 := o.Or(o.Sub(h, m.W(0x6147a)), o.Sub(m.W(0x6b851), h))
		o.If(o.Gt(i2, m.W(0)), func() {
			hfsq := m.mul(m.mul(m.F(0.5), f), f)
			o.If(kZero, func() { ret(m.sub(f, m.sub(hfsq, m.mul(s, m.add(hfsq, r))))) })
			ret(m.sub(m.mul(dk, m.F(ln2Hi)), m.sub(m.sub(hfsq, m.add(m.mul(s, m.add(hfsq, r)), m.mul(dk, m.F(ln2Lo)))), f)))
		})
		o.If(kZero, func() { ret(m.sub(f, m.mul(s, m.sub(f, r)))) })
		ret(m.sub(m.mul(dk, m.F(ln2Hi)), m.sub(m.sub(m.mul(s, m.sub(f, r)), m.mul(dk, m.F(ln2Lo))), f)))
	})
}

// Log1p is log(1 + x), accurate for x near 0.
func (m M[V, C, L]) Log1p(x V) V {
	o := m.O
	lp := []float64{6.666666666666735130e-01, 3.999999999940941908e-01, 2.857142874366239149e-01,
		2.222219843214978396e-01, 1.818357216161805012e-01, 1.531383769920937332e-01, 1.479819860511658591e-01}
	return m.fn(func(ret func(V)) {
		hx := m.hi(x)
		ax := o.And(hx, m.W(0x7fffffff))
		k, f, hu, c := o.Var(m.W(1)), o.Var(m.F(0)), o.Var(m.W(0)), o.Var(m.F(0))
		o.If(o.Lt(hx, m.W(0x3fda827a)), func() {
			o.If(o.Ge(ax, m.W(0x3ff00000)), func() {
				o.If(o.FEq(x, m.F(-1)), func() { ret(m.F(-inf)) })
				ret(m.F(nan))
			})
			o.If(o.Lt(ax, m.W(0x3e200000)), func() {
				o.If(o.And2(o.FGt(m.add(m.F(two54), x), m.F(zero)), o.Lt(ax, m.W(0x3c900000))), func() { ret(x) })
				ret(m.sub(x, m.mul(m.mul(x, x), m.F(0.5))))
			})
			o.If(o.Or2(o.Gt(hx, m.W(0)), o.Le(hx, m.W(int64(int32(-0x402d413c))))), func() {
				k.Set(m.W(0))
				f.Set(x)
				hu.Set(m.W(1))
			})
		})
		o.If(o.Ge(hx, m.W(0x7ff00000)), func() { ret(m.add(x, x)) })
		o.If(o.Ne(k.Get(), m.W(0)), func() {
			u := o.Var(x)
			o.IfElse(o.Lt(hx, m.W(0x43400000)), func() {
				u.Set(m.add(m.F(1), x))
				hu.Set(m.hi(u.Get()))
				k.Set(o.Sub(o.Sar(hu.Get(), 20), m.W(1023)))
				o.IfElse(o.Gt(k.Get(), m.W(0)), func() { c.Set(m.sub(m.F(1), m.sub(u.Get(), x))) },
					func() { c.Set(m.sub(x, m.sub(u.Get(), m.F(1)))) })
				c.Set(m.div(c.Get(), u.Get()))
			}, func() {
				hu.Set(m.hi(u.Get()))
				k.Set(o.Sub(o.Sar(hu.Get(), 20), m.W(1023)))
				c.Set(m.F(0))
			})
			hu.Set(o.And(hu.Get(), m.W(0x000fffff)))
			o.IfElse(o.Lt(hu.Get(), m.W(0x6a09e)), func() {
				u.Set(m.setHi(u.Get(), o.Or(hu.Get(), m.W(0x3ff00000))))
			}, func() {
				k.Set(o.Add(k.Get(), m.W(1)))
				u.Set(m.setHi(u.Get(), o.Or(hu.Get(), m.W(0x3fe00000))))
				hu.Set(o.Sar(o.Sub(m.W(0x00100000), hu.Get()), 2))
			})
			f.Set(m.sub(u.Get(), m.F(1)))
		})
		fv := f.Get()
		hfsq := m.mul(m.mul(m.F(0.5), fv), fv)
		dk := o.I2F(k.Get())
		kZero := o.Eq(k.Get(), m.W(0))
		o.If(o.Eq(hu.Get(), m.W(0)), func() {
			o.If(o.FEq(fv, m.F(zero)), func() {
				o.If(kZero, func() { ret(m.F(zero)) })
				cc := m.add(c.Get(), m.mul(dk, m.F(ln2Lo)))
				ret(m.add(m.mul(dk, m.F(ln2Hi)), cc))
			})
			r := m.mul(hfsq, m.sub(m.F(1), m.mul(m.F(0.66666666666666666), fv)))
			o.If(kZero, func() { ret(m.sub(fv, r)) })
			ret(m.sub(m.mul(dk, m.F(ln2Hi)), m.sub(m.sub(r, m.add(m.mul(dk, m.F(ln2Lo)), c.Get())), fv)))
		})
		s := m.div(fv, m.add(m.F(2), fv))
		z := m.mul(s, s)
		r := m.mul(z, m.poly(z, lp...))
		o.If(kZero, func() { ret(m.sub(fv, m.sub(hfsq, m.mul(s, m.add(hfsq, r))))) })
		ret(m.sub(m.mul(dk, m.F(ln2Hi)), m.sub(m.sub(hfsq, m.add(m.mul(s, m.add(hfsq, r)), m.add(m.mul(dk, m.F(ln2Lo)), c.Get()))), fv)))
	})
}

// kLog1p is fdlibm's k_log1p: log(1+f) - f + f*f/2 for 1+f in [sqrt(2)/2, sqrt(2)].
func (m M[V, C, L]) kLog1p(f V) V {
	s := m.div(f, m.add(m.F(2), f))
	r := m.logR(m.mul(s, s))
	hfsq := m.mul(m.mul(m.F(0.5), f), f)
	return m.mul(s, m.add(hfsq, r))
}

// logParts is the start log2 and log10 share: x's subnormal scaling and special values, which it
// answers by ret; then x's exponent k and the words of x.
func (m M[V, C, L]) logParts(x V, ret func(V), nanVal float64) (k, hx, lx, xs V) {
	o := m.O
	hv, lv, kv, xv := o.Var(m.hi(x)), o.Var(m.lo(x)), o.Var(m.W(0)), o.Var(x)
	o.If(o.Lt(hv.Get(), m.W(0x00100000)), func() {
		o.If(o.Eq(o.Or(o.And(hv.Get(), m.W(0x7fffffff)), lv.Get()), m.W(0)), func() { ret(m.F(-inf)) })
		o.If(o.Lt(hv.Get(), m.W(0)), func() { ret(m.F(nanVal)) })
		kv.Set(m.W(-54))
		xv.Set(m.mul(xv.Get(), m.F(two54)))
		hv.Set(m.hi(xv.Get()))
		lv.Set(m.lo(xv.Get()))
	})
	o.If(o.Ge(hv.Get(), m.W(0x7ff00000)), func() { ret(m.add(xv.Get(), xv.Get())) })
	o.If(o.And2(o.Eq(hv.Get(), m.W(0x3ff00000)), o.Eq(lv.Get(), m.W(0))), func() { ret(m.F(0)) })
	return o.Add(kv.Get(), o.Sub(o.Sar(hv.Get(), 20), m.W(1023))), hv.Get(), lv.Get(), xv.Get()
}

// Log2 is the base 2 logarithm.
func (m M[V, C, L]) Log2(x V) V {
	o := m.O
	const ivln2hi, ivln2lo = 1.44269504072144627571e+00, 1.67517131648865118353e-10
	return m.fn(func(ret func(V)) {
		k, hx, _, xs := m.logParts(x, ret, nan)
		h := o.And(hx, m.W(0x000fffff))
		i := o.And(o.Add(h, m.W(0x95f64)), m.W(0x100000))
		xn := m.setHi(xs, o.Or(h, o.Xor(i, m.W(0x3ff00000))))
		y := o.I2F(o.Add(k, o.Sar(i, 20)))
		f := m.sub(xn, m.F(1))
		hfsq := m.mul(m.mul(m.F(0.5), f), f)
		r := m.kLog1p(f)
		hi := m.setLo(m.sub(f, hfsq), m.W(0))
		lo := m.add(m.sub(m.sub(f, hi), hfsq), r)
		valHi := m.mul(hi, m.F(ivln2hi))
		valLo := m.add(m.mul(m.add(lo, hi), m.F(ivln2lo)), m.mul(lo, m.F(ivln2hi)))
		w := m.add(y, valHi)
		valLo = m.add(valLo, m.add(m.sub(y, w), valHi))
		ret(m.add(valLo, w))
	})
}

// Log10 is the base 10 logarithm.
func (m M[V, C, L]) Log10(x V) V {
	o := m.O
	const ivln10, log10_2hi, log10_2lo = 4.34294481903251816668e-01, 3.01029995663611771306e-01, 3.69423907715893078616e-13
	return m.fn(func(ret func(V)) {
		k, hx, lx, xs := m.logParts(x, ret, nan)
		i := o.ShrU(o.And(k, m.W(0x80000000)), 31)
		h := o.Or(o.And(hx, m.W(0x000fffff)), o.Shl(o.Sub(m.W(0x3ff), i), 20))
		y := o.I2F(o.Add(k, i))
		xn := m.setLo(m.setHi(xs, h), lx)
		z := m.add(m.mul(y, m.F(log10_2lo)), m.mul(m.F(ivln10), m.Log(xn)))
		ret(m.add(z, m.mul(y, m.F(log10_2hi))))
	})
}
