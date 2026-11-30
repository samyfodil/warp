package fdlibm

const (
	pio2Hi = 1.57079632679489655800e+00 // 0x3FF921FB, 0x54442D18
	pio2Lo = 6.12323399573676603587e-17 // 0x3C91A626, 0x33145C07
	pio4Hi = 7.85398163397448278999e-01 // 0x3FE921FB, 0x54442D18
	pi     = 3.14159265358979311600e+00 // 0x400921FB, 0x54442D18
	ln2    = 6.93147180559945286227e-01 // 0x3FE62E42, 0xFEFA39EF
	tiny   = 1.0e-300
)

// asinPQ is p/q of asin and acos at t: R(t), their rational approximation.
func (m M[V, C, L]) asinPQ(t V) (p, q V) {
	p = m.mul(t, m.poly(t, 1.66666666666666657415e-01, -3.25565818622400915405e-01, 2.01212532134862925881e-01,
		-4.00555345006794114027e-02, 7.91534994289814532176e-04, 3.47933107596021167570e-05))
	q = m.add(m.F(1), m.mul(t, m.poly(t, -2.40339491173441421878e+00, 2.02094576023350569471e+00,
		-6.88283971605453293030e-01, 7.70381505559019352791e-02)))
	return p, q
}

// Cbrt is the cube root.
func (m M[V, C, L]) Cbrt(x V) V {
	o := m.O
	const b1, b2 = 715094163, 696219795
	return m.fn(func(ret func(V)) {
		h := o.ShrU(x, 32)
		sign := o.And(h, m.W(0x80000000))
		hx := o.Xor(h, sign)
		o.If(o.GeU(hx, m.W(0x7ff00000)), func() { ret(m.add(x, x)) })
		t := o.Var(m.F(0))
		o.IfElse(o.LtU(hx, m.W(0x00100000)), func() {
			o.If(o.Eq(o.Or(hx, m.lo(x)), m.W(0)), func() { ret(x) })
			tt := m.mul(m.setHi(m.F(0), m.W(0x43500000)), x)
			high := o.ShrU(tt, 32)
			t.Set(m.insert(o.Or(sign, o.Add(o.DivU(o.And(high, m.W(0x7fffffff)), m.W(3)), m.W(b2))), m.W(0)))
		}, func() {
			t.Set(m.insert(o.Or(sign, o.Add(o.DivU(hx, m.W(3)), m.W(b1))), m.W(0)))
		})
		tv := t.Get()
		r := m.mul(m.mul(tv, tv), m.div(tv, x))
		tv = m.mul(tv, m.add(m.poly(r, 1.87595182427177009643, -1.88497979543377169875, 1.621429720105354466140),
			m.mul(m.mul(m.mul(r, r), r), m.poly(r, -0.758397934778766047437, 0.145996192886612446982))))
		tv = o.And(o.Add(tv, m.W(0x80000000)), o.Const(0xffffffffc0000000))
		s := m.mul(tv, tv)
		r = m.div(x, s)
		w := m.add(tv, tv)
		r = m.div(m.sub(r, tv), m.add(w, r))
		ret(m.add(tv, m.mul(tv, r)))
	})
}

// Asin is the arc sine.
func (m M[V, C, L]) Asin(x V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		hx := m.hi(x)
		ix := o.And(hx, m.W(0x7fffffff))
		o.If(o.Ge(ix, m.W(0x3ff00000)), func() {
			o.If(o.Eq(o.Or(o.Sub(ix, m.W(0x3ff00000)), m.lo(x)), m.W(0)), func() {
				ret(m.add(m.mul(x, m.F(pio2Hi)), m.mul(x, m.F(pio2Lo))))
			})
			ret(m.F(nan))
		})
		o.If(o.Lt(ix, m.W(0x3fe00000)), func() {
			t := o.Var(m.F(0))
			o.IfElse(o.Lt(ix, m.W(0x3e400000)), func() {
				o.If(o.FGt(m.add(m.F(huge), x), m.F(1)), func() { ret(x) })
			}, func() { t.Set(m.mul(x, x)) })
			p, q := m.asinPQ(t.Get())
			ret(m.add(x, m.mul(x, m.div(p, q))))
		})
		w := m.sub(m.F(1), m.abs(x))
		t := m.mul(w, m.F(0.5))
		p, q := m.asinPQ(t)
		s := m.FSqrt(t)
		res := o.Var(m.F(0))
		o.IfElse(o.Ge(ix, m.W(0x3fef3333)), func() {
			w := m.div(p, q)
			res.Set(m.sub(m.F(pio2Hi), m.sub(m.mul(m.F(2), m.add(s, m.mul(s, w))), m.F(pio2Lo))))
		}, func() {
			w := m.setLo(s, m.W(0))
			c := m.div(m.sub(t, m.mul(w, w)), m.add(s, w))
			r := m.div(p, q)
			p2 := m.sub(m.mul(m.mul(m.F(2), s), r), m.sub(m.F(pio2Lo), m.mul(m.F(2), c)))
			q2 := m.sub(m.F(pio4Hi), m.mul(m.F(2), w))
			res.Set(m.sub(m.F(pio4Hi), m.sub(p2, q2)))
		})
		o.If(o.Gt(hx, m.W(0)), func() { ret(res.Get()) })
		ret(m.neg(res.Get()))
	})
}

// FSqrt is the square root, an operation of its own.
func (m M[V, C, L]) FSqrt(x V) V { return m.O.FSqrt(x) }

// Acos is the arc cosine.
func (m M[V, C, L]) Acos(x V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		hx := m.hi(x)
		ix := o.And(hx, m.W(0x7fffffff))
		o.If(o.Ge(ix, m.W(0x3ff00000)), func() {
			o.If(o.Eq(o.Or(o.Sub(ix, m.W(0x3ff00000)), m.lo(x)), m.W(0)), func() {
				o.If(o.Gt(hx, m.W(0)), func() { ret(m.F(0)) })
				ret(m.add(m.F(pi), m.mul(m.F(2), m.F(pio2Lo))))
			})
			ret(m.F(nan))
		})
		o.If(o.Lt(ix, m.W(0x3fe00000)), func() {
			o.If(o.Le(ix, m.W(0x3c600000)), func() { ret(m.add(m.F(pio2Hi), m.F(pio2Lo))) })
			p, q := m.asinPQ(m.mul(x, x))
			r := m.div(p, q)
			ret(m.sub(m.F(pio2Hi), m.sub(x, m.sub(m.F(pio2Lo), m.mul(x, r)))))
		})
		o.If(o.Lt(hx, m.W(0)), func() {
			z := m.mul(m.add(m.F(1), x), m.F(0.5))
			p, q := m.asinPQ(z)
			s := m.FSqrt(z)
			r := m.div(p, q)
			w := m.sub(m.mul(r, s), m.F(pio2Lo))
			ret(m.sub(m.F(pi), m.mul(m.F(2), m.add(s, w))))
		})
		z := m.mul(m.sub(m.F(1), x), m.F(0.5))
		s := m.FSqrt(z)
		df := m.setLo(s, m.W(0))
		c := m.div(m.sub(z, m.mul(df, df)), m.add(s, df))
		p, q := m.asinPQ(z)
		r := m.div(p, q)
		w := m.add(m.mul(r, s), c)
		ret(m.mul(m.F(2), m.add(df, w)))
	})
}

var (
	atanHi = [4]float64{4.63647609000806093515e-01, 7.85398163397448278999e-01, 9.82793723247329054082e-01, 1.57079632679489655800e+00}
	atanLo = [4]float64{2.26987774529616870924e-17, 3.06161699786838301793e-17, 1.39033110312309984516e-17, 6.12323399573676603587e-17}
	aT     = [11]float64{3.33333333333329318027e-01, -1.99999999998764832476e-01, 1.42857142725034663711e-01,
		-1.11111104054623557880e-01, 9.09088713343650656196e-02, -7.69187620504482999495e-02, 6.66107313738753120669e-02,
		-5.83357013379057348645e-02, 4.97687799461593236017e-02, -3.65315727442169155270e-02, 1.62858201153657823623e-02}
)

// Atan is the arc tangent.
func (m M[V, C, L]) Atan(x V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		hx := m.hi(x)
		ix := o.And(hx, m.W(0x7fffffff))
		o.If(o.Ge(ix, m.W(0x44100000)), func() {
			o.If(o.GtU(m.abs(x), m.W(0x7ff0000000000000)), func() { ret(m.add(x, x)) })
			o.If(o.Gt(hx, m.W(0)), func() { ret(m.add(m.F(atanHi[3]), m.F(atanLo[3]))) })
			ret(m.sub(m.F(-atanHi[3]), m.F(atanLo[3])))
		})
		// id is -1 for no reduction, else which of atan(0.5), atan(1), atan(1.5) and atan(inf) x is
		// reduced around.
		id, xr := o.Var(m.W(-1)), o.Var(x)
		o.IfElse(o.Lt(ix, m.W(0x3fdc0000)), func() {
			o.If(o.Lt(ix, m.W(0x3e400000)), func() {
				o.If(o.FGt(m.add(m.F(huge), x), m.F(1)), func() { ret(x) })
			})
		}, func() {
			ax := m.abs(x)
			o.IfElse(o.Lt(ix, m.W(0x3ff30000)), func() {
				o.IfElse(o.Lt(ix, m.W(0x3fe60000)), func() {
					id.Set(m.W(0))
					xr.Set(m.div(m.sub(m.mul(m.F(2), ax), m.F(1)), m.add(m.F(2), ax)))
				}, func() {
					id.Set(m.W(1))
					xr.Set(m.div(m.sub(ax, m.F(1)), m.add(ax, m.F(1))))
				})
			}, func() {
				o.IfElse(o.Lt(ix, m.W(0x40038000)), func() {
					id.Set(m.W(2))
					xr.Set(m.div(m.sub(ax, m.F(1.5)), m.add(m.F(1), m.mul(m.F(1.5), ax))))
				}, func() {
					id.Set(m.W(3))
					xr.Set(m.div(m.F(-1), ax))
				})
			})
		})
		xv := xr.Get()
		z := m.mul(xv, xv)
		w := m.mul(z, z)
		s1 := m.mul(z, m.poly(w, aT[0], aT[2], aT[4], aT[6], aT[8], aT[10]))
		s2 := m.mul(w, m.poly(w, aT[1], aT[3], aT[5], aT[7], aT[9]))
		o.If(o.Lt(id.Get(), m.W(0)), func() { ret(m.sub(xv, m.mul(xv, m.add(s1, s2)))) })
		hi, lo := o.Var(m.F(atanHi[0])), o.Var(m.F(atanLo[0]))
		for i := 1; i < 4; i++ {
			o.If(o.Eq(id.Get(), m.W(int64(i))), func() {
				hi.Set(m.F(atanHi[i]))
				lo.Set(m.F(atanLo[i]))
			})
		}
		zz := m.sub(hi.Get(), m.sub(m.sub(m.mul(xv, m.add(s1, s2)), lo.Get()), xv))
		o.If(o.Lt(hx, m.W(0)), func() { ret(m.neg(zz)) })
		ret(zz)
	})
}

// Atan2 is the angle of the point (x, y) from the x axis.
func (m M[V, C, L]) Atan2(y, x V) V {
	o := m.O
	const piO4, piO2, piLo = 7.8539816339744827900e-01, 1.5707963267948965580e+00, 1.2246467991473531772e-16
	return m.fn(func(ret func(V)) {
		hx, hy := m.hi(x), m.hi(y)
		ix, iy := o.And(hx, m.W(0x7fffffff)), o.And(hy, m.W(0x7fffffff))
		lx, ly := m.lo(x), m.lo(y)
		inf := m.W(0x7ff0000000000000)
		o.If(o.Or2(o.GtU(m.abs(x), inf), o.GtU(m.abs(y), inf)), func() { ret(m.add(x, y)) })
		o.If(o.Eq(x, m.W(0x3ff0000000000000)), func() { ret(m.Atan(y)) })
		mm := o.Or(o.And(o.ShrU(hy, 31), m.W(1)), o.And(o.Sar(hx, 30), m.W(2)))
		// pick answers a, b, c, d for m = 0, 1, 2, 3.
		pick := func(a, b, c, d func() V) {
			o.IfElse(o.Eq(mm, m.W(0)), func() { ret(a()) }, func() {
				o.IfElse(o.Eq(mm, m.W(1)), func() { ret(b()) }, func() {
					o.IfElse(o.Eq(mm, m.W(2)), func() { ret(c()) }, func() { ret(d()) })
				})
			})
		}
		piPlus := func() V { return m.add(m.F(pi), m.F(tiny)) }
		piMinus := func() V { return m.sub(m.F(-pi), m.F(tiny)) }
		o.If(o.Eq(o.Or(iy, ly), m.W(0)), func() {
			pick(func() V { return y }, func() V { return y }, piPlus, piMinus)
		})
		halfPi := func() {
			o.If(o.Lt(hy, m.W(0)), func() { ret(m.sub(m.F(-piO2), m.F(tiny))) })
			ret(m.add(m.F(piO2), m.F(tiny)))
		}
		o.If(o.Eq(o.Or(ix, lx), m.W(0)), halfPi)
		o.If(o.Eq(ix, m.W(0x7ff00000)), func() {
			o.IfElse(o.Eq(iy, m.W(0x7ff00000)), func() {
				pick(func() V { return m.add(m.F(piO4), m.F(tiny)) }, func() V { return m.sub(m.F(-piO4), m.F(tiny)) },
					func() V { return m.add(m.mul(m.F(3), m.F(piO4)), m.F(tiny)) },
					func() V { return m.sub(m.mul(m.F(-3), m.F(piO4)), m.F(tiny)) })
			}, func() {
				pick(func() V { return m.F(0) }, func() V { return m.F(-zero * 1) }, piPlus, piMinus)
			})
		})
		o.If(o.Eq(iy, m.W(0x7ff00000)), halfPi)
		k := o.Sar(o.Sub(iy, ix), 20)
		z, mv := o.Var(m.F(0)), o.Var(mm)
		o.IfElse(o.Gt(k, m.W(60)), func() {
			z.Set(m.add(m.F(piO2), m.mul(m.F(0.5), m.F(piLo))))
			mv.Set(o.And(mm, m.W(1)))
		}, func() {
			o.IfElse(o.And2(o.Lt(hx, m.W(0)), o.Lt(k, m.W(-60))), func() { z.Set(m.F(0)) }, func() {
				z.Set(m.Atan(m.abs(m.div(y, x))))
			})
		})
		zv, mf := z.Get(), mv.Get()
		o.If(o.Eq(mf, m.W(0)), func() { ret(zv) })
		o.If(o.Eq(mf, m.W(1)), func() { ret(m.neg(zv)) })
		o.If(o.Eq(mf, m.W(2)), func() { ret(m.sub(m.F(pi), m.sub(zv, m.F(piLo)))) })
		ret(m.sub(m.sub(zv, m.F(piLo)), m.F(pi)))
	})
}
