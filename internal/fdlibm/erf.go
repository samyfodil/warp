package fdlibm

// The coefficients of fdlibm's s_erf.c.
const (
	erx = 8.45062911510467529297e-01
	efx = 1.28379167095512586316e-01
)

var (
	erfPP = [5]float64{1.28379167095512558561e-01, -3.25042107247001499370e-01, -2.84817495755985104766e-02, -5.77027029648944159157e-03, -2.37630166566501626084e-05}
	erfQQ = [6]float64{1, 3.97917223959155352819e-01, 6.50222499887672944485e-02, 5.08130628187576562776e-03, 1.32494738004321644526e-04, -3.96022827877536812320e-06}
	erfPA = [7]float64{-2.36211856075265944077e-03, 4.14856118683748331666e-01, -3.72207876035701323847e-01, 3.18346619901161753674e-01,
		-1.10894694282396677476e-01, 3.54783043256182359371e-02, -2.16637559486879084300e-03}
	erfQA = [7]float64{1, 1.06420880400844228286e-01, 5.40397917702171048937e-01, 7.18286544141962662868e-02, 1.26171219808761642112e-01,
		1.36370839120290507362e-02, 1.19844998467991074170e-02}
	erfRA = [8]float64{-9.86494403484714822705e-03, -6.93858572707181764372e-01, -1.05586262253232909814e+01, -6.23753324503260060396e+01,
		-1.62396669462573470355e+02, -1.84605092906711035994e+02, -8.12874355063065934246e+01, -9.81432934416914548592e+00}
	erfSA = [9]float64{1, 1.96512716674392571292e+01, 1.37657754143519042600e+02, 4.34565877475229228821e+02, 6.45387271733267880336e+02,
		4.29008140027567833386e+02, 1.08635005541779435134e+02, 6.57024977031928170135e+00, -6.04244152148580987438e-02}
	erfRB = [7]float64{-9.86494292470009928597e-03, -7.99283237680523006574e-01, -1.77579549177547519889e+01, -1.60636384855821916062e+02,
		-6.37566443368389627722e+02, -1.02509513161107724954e+03, -4.83519191608651397019e+02}
	erfSB = [8]float64{1, 3.03380607434824582924e+01, 3.25792512996573918826e+02, 1.53672958608443695994e+03, 3.19985821950859553908e+03,
		2.55305040643316442583e+03, 4.74528541206955367215e+02, -2.24409524465858183362e+01}
)

// erfSmall is the R/S of z = x² for |x| < 0.84375 and erfMid the P/Q of s = |x|-1 for 0.84375 <=
// |x| < 1.25, as fdlibm evaluates them.
func (m M[V, C, L]) erfSmall(z V) V { return m.div(m.poly(z, erfPP[:]...), m.poly(z, erfQQ[:]...)) }

func (m M[V, C, L]) erfMid(s V) V { return m.div(m.poly(s, erfPA[:]...), m.poly(s, erfQA[:]...)) }

// erfTail is erfc(x) for 1.25 <= x < 28 as fdlibm makes it: exp(-z*z - 0.5625) * exp((z-x)*(z+x) +
// R/S) / x, z being x with its low word cleared, R/S of s = 1/x² from the first set below 1/0.35 (ix,
// x's high word, below edge).
func (m M[V, C, L]) erfTail(x, ix V, edge int64) V {
	o := m.O
	s := m.div(m.F(1), m.mul(x, x))
	rs := o.Var(m.W(0))
	o.IfElse(o.LtU(ix, m.W(edge)), func() {
		rs.Set(m.div(m.poly(s, erfRA[:]...), m.poly(s, erfSA[:]...)))
	}, func() {
		rs.Set(m.div(m.poly(s, erfRB[:]...), m.poly(s, erfSB[:]...)))
	})
	z := o.And(x, o.Const(0xffffffff00000000))
	e1 := m.LibmExp(m.sub(m.mul(m.neg(z), z), m.F(0.5625)))
	e2 := m.LibmExp(m.add(m.mul(m.sub(z, x), m.add(z, x)), rs.Get()))
	return m.div(m.mul(e1, e2), x)
}

// Erf is fdlibm's erf over glibc's exp.
func (m M[V, C, L]) Erf(x V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		ix := o.And(o.ShrU(x, 32), m.W(0x7fffffff))
		neg := o.Ne(o.ShrU(x, 63), m.W(0))
		o.If(o.GeU(ix, m.W(0x7ff00000)), func() {
			// erf(nan) = nan, erf(±inf) = ±1: (1 - (sign<<1)) + 1/x.
			one := o.Var(m.F(1))
			o.If(neg, func() { one.Set(m.F(-1)) })
			ret(m.add(one.Get(), m.div(m.F(1), x)))
		})
		o.If(o.LtU(ix, m.W(0x3feb0000)), func() {
			o.If(o.LtU(ix, m.W(0x3e300000)), func() {
				o.If(o.LtU(ix, m.W(0x00800000)), func() {
					ret(m.mul(m.F(0.0625), m.add(m.mul(m.F(16), x), m.mul(m.F(16*efx), x))))
				})
				ret(m.add(x, m.mul(m.F(efx), x)))
			})
			ret(m.add(x, m.mul(x, m.erfSmall(m.mul(x, x)))))
		})
		ax := m.abs(x)
		o.If(o.LtU(ix, m.W(0x3ff40000)), func() {
			pq := m.erfMid(m.sub(ax, m.F(1)))
			o.If(neg, func() { ret(m.sub(m.F(-erx), pq)) })
			ret(m.add(m.F(erx), pq))
		})
		o.If(o.GeU(ix, m.W(0x40180000)), func() {
			o.If(neg, func() { ret(m.F(-1)) })
			ret(m.F(1))
		})
		r := m.erfTail(ax, ix, 0x4006DB6E)
		o.If(neg, func() { ret(m.sub(r, m.F(1))) })
		ret(m.sub(m.F(1), r))
	})
}

// Erfc is fdlibm's erfc over glibc's exp.
func (m M[V, C, L]) Erfc(x V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		ix := o.And(o.ShrU(x, 32), m.W(0x7fffffff))
		hx := m.hi(x)
		neg := o.Ne(o.ShrU(x, 63), m.W(0))
		o.If(o.GeU(ix, m.W(0x7ff00000)), func() {
			// erfc(nan) = nan, erfc(+inf) = 0, erfc(-inf) = 2: (sign<<1) + 1/x.
			two := o.Var(m.F(0))
			o.If(neg, func() { two.Set(m.F(2)) })
			ret(m.add(two.Get(), m.div(m.F(1), x)))
		})
		o.If(o.LtU(ix, m.W(0x3feb0000)), func() {
			o.If(o.LtU(ix, m.W(0x3c700000)), func() { ret(m.sub(m.F(1), x)) })
			y := m.erfSmall(m.mul(x, x))
			o.If(o.Lt(hx, m.W(0x3fd00000)), func() { ret(m.sub(m.F(1), m.add(x, m.mul(x, y)))) })
			ret(m.sub(m.F(0.5), m.add(m.mul(x, y), m.sub(x, m.F(0.5)))))
		})
		ax := m.abs(x)
		o.If(o.LtU(ix, m.W(0x3ff40000)), func() {
			pq := m.erfMid(m.sub(ax, m.F(1)))
			o.If(neg, func() { ret(m.add(m.F(1), m.add(m.F(erx), pq))) })
			ret(m.sub(m.sub(m.F(1), m.F(erx)), pq))
		})
		o.If(o.LtU(ix, m.W(0x403c0000)), func() {
			o.If(o.And2(neg, o.GeU(ix, m.W(0x40180000))), func() { ret(m.F(2)) })
			t := m.erfTail(ax, ix, 0x4006DB6D)
			o.If(neg, func() { ret(m.sub(m.F(2), t)) })
			ret(t)
		})
		o.If(neg, func() { ret(m.F(2)) })
		ret(m.F(0))
	})
}
