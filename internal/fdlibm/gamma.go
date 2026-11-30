package fdlibm

// CPython's Lanczos approximation of Gamma (Modules/mathmodule.c): N = 13, g = 6.024680040776729583740234375,
// the sum as a rational function.
const (
	lanczosG          = 6.024680040776729583740234375
	lanczosGMinusHalf = 5.524680040776729583740234375
	gammaPi           = 3.141592653589793238462643383279502884197
	gammaLogPi        = 1.144729885849400174143427351353058711647
)

var (
	lanczosNum = [13]float64{
		23531376880.410759688572007674451636754734846804940, 42919803642.649098768957899047001988850926355848959,
		35711959237.355668049440185451547166705960488635843, 17921034426.037209699919755754458931112671403265390,
		6039542586.3520280050642916443072979210699388420708, 1439720407.3117216736632230727949123939715485786772,
		248874557.86205415651146038641322942321632125127801, 31426415.585400194380614231628318205362874684987640,
		2876370.6289353724412254090516208496135991145378768, 186056.26539522349504029498971604569928220784236328,
		8071.6720023658162106380029022722506138218516325024, 210.82427775157934587250973392071336271166969580291,
		2.5066282746310002701649081771338373386264310793408}
	lanczosDen = [13]float64{0.0, 39916800.0, 120543840.0, 150917976.0, 105258076.0, 45995730.0, 13339535.0, 2637558.0, 357423.0,
		32670.0, 1925.0, 66.0, 1.0}
)

// The errno CPython's gamma functions leave: a domain error or a result out of range (an infinite one).
const (
	GammaEDOM   = 1
	GammaERANGE = 2
)

// lanczosSum is CPython's lanczos_sum(x), x > 0: the rational function in x below 5, in 1/x from 5.
func (m M[V, C, L]) lanczosSum(x V) V {
	o := m.O
	num, den := o.Var(m.F(0)), o.Var(m.F(0))
	o.IfElse(o.FLt(x, m.F(5)), func() {
		for i := len(lanczosNum) - 1; i >= 0; i-- {
			num.Set(m.add(m.mul(num.Get(), x), m.F(lanczosNum[i])))
			den.Set(m.add(m.mul(den.Get(), x), m.F(lanczosDen[i])))
		}
	}, func() {
		for i := range lanczosNum {
			num.Set(m.add(m.div(num.Get(), x), m.F(lanczosNum[i])))
			den.Set(m.add(m.div(den.Get(), x), m.F(lanczosDen[i])))
		}
	})
	return m.div(num.Get(), den.Get())
}

// isInt is 1 where the finite x is an integer, else 0.
func (m M[V, C, L]) isInt(x V) V {
	o := m.O
	r := o.Var(m.W(1))
	o.If(o.LtU(m.abs(x), m.F(0x1p52)), func() {
		o.If(o.NotC(o.FEq(o.I2F(o.F2I(x)), x)), func() { r.Set(m.W(0)) })
	})
	return r.Get()
}

// sinPi is CPython's m_sinpi of the finite x: sin(pi*x), reduced to [0, 2) and to the octant where
// sin or cos is accurate.
func (m M[V, C, L]) sinPi(x V) V {
	o := m.O
	y := m.Fmod(m.abs(x), m.F(2))
	// n = round(2y), halves away from zero; 0 <= 2y <= 4.
	y2 := m.mul(m.F(2), y)
	n := o.Var(o.F2I(y2))
	o.If(o.FGe(m.sub(y2, o.I2F(n.Get())), m.F(0.5)), func() { n.Set(o.Add(n.Get(), m.W(1))) })
	r := m.fn(func(ret func(V)) {
		o.If(o.Eq(n.Get(), m.W(0)), func() { ret(m.Sin(m.mul(m.F(gammaPi), y))) })
		o.If(o.Eq(n.Get(), m.W(1)), func() { ret(m.Cos(m.mul(m.F(gammaPi), m.sub(y, m.F(0.5))))) })
		o.If(o.Eq(n.Get(), m.W(2)), func() { ret(m.Sin(m.mul(m.F(gammaPi), m.sub(m.F(1), y)))) })
		o.If(o.Eq(n.Get(), m.W(3)), func() { ret(m.neg(m.Cos(m.mul(m.F(gammaPi), m.sub(y, m.F(1.5)))))) })
		ret(m.Sin(m.mul(m.F(gammaPi), m.sub(y, m.F(2)))))
	})
	return m.mul(o.Or(o.And(x, o.Const(signBit)), m.F(1)), r)
}

// Tgamma is CPython's m_tgamma: Gamma(x) and the errno it leaves (GammaEDOM, GammaERANGE or 0).
func (m M[V, C, L]) Tgamma(x V) (r, errno V) {
	o := m.O
	res := m.fns(2, func(ret func(...V)) {
		ax := m.abs(x)
		o.If(o.GeU(ax, o.Const(expInf)), func() {
			o.If(o.Or2(o.GtU(ax, o.Const(expInf)), o.Eq(o.ShrU(x, 63), m.W(0))), func() { ret(x, m.W(0)) })
			ret(m.F(nan), m.W(GammaEDOM))
		})
		o.If(o.Eq(ax, m.W(0)), func() { ret(o.Or(o.And(x, o.Const(signBit)), o.Const(expInf)), m.W(GammaEDOM)) })
		o.If(o.Ne(m.isInt(x), m.W(0)), func() {
			o.If(o.FLt(x, m.F(0)), func() { ret(m.F(nan), m.W(GammaEDOM)) })
			o.If(o.FLe(x, m.F(23)), func() {
				// (x-1)!, each product a factorial and exact, as CPython's gamma_integral holds them.
				f, i := o.Var(m.F(1)), o.Var(m.F(2))
				o.Loop(func(brk, _ func()) {
					o.If(o.FGe(i.Get(), x), brk)
					f.Set(m.mul(f.Get(), i.Get()))
					i.Set(m.add(i.Get(), m.F(1)))
				})
				ret(f.Get(), m.W(0))
			})
		})
		o.If(o.FLt(ax, m.F(1e-20)), func() {
			q := m.div(m.F(1), x)
			o.If(o.Eq(m.abs(q), o.Const(expInf)), func() { ret(q, m.W(GammaERANGE)) })
			ret(q, m.W(0))
		})
		neg := o.Ne(o.ShrU(x, 63), m.W(0))
		o.If(o.FGt(ax, m.F(200)), func() {
			o.If(neg, func() { ret(m.div(m.F(0), m.sinPi(x)), m.W(0)) })
			ret(m.F(inf), m.W(GammaERANGE))
		})
		y := m.add(ax, m.F(lanczosGMinusHalf))
		z := o.Var(m.W(0))
		o.IfElse(o.FGt(ax, m.F(lanczosGMinusHalf)), func() {
			z.Set(m.sub(m.sub(y, ax), m.F(lanczosGMinusHalf)))
		}, func() {
			z.Set(m.sub(m.sub(y, m.F(lanczosGMinusHalf)), ax))
		})
		zz := m.div(m.mul(z.Get(), m.F(lanczosG)), y)
		out := o.Var(m.W(0))
		o.IfElse(neg, func() {
			v := m.div(m.mul(m.div(m.div(m.F(-gammaPi), m.sinPi(ax)), ax), m.LibmExp(y)), m.lanczosSum(ax))
			v = m.sub(v, m.mul(zz, v))
			o.IfElse(o.FLt(ax, m.F(140)), func() {
				out.Set(m.div(v, m.Pow(y, m.sub(ax, m.F(0.5)))))
			}, func() {
				sp := m.Pow(y, m.sub(m.div(ax, m.F(2)), m.F(0.25)))
				out.Set(m.div(m.div(v, sp), sp))
			})
		}, func() {
			v := m.div(m.lanczosSum(ax), m.LibmExp(y))
			v = m.add(v, m.mul(zz, v))
			o.IfElse(o.FLt(ax, m.F(140)), func() {
				out.Set(m.mul(v, m.Pow(y, m.sub(ax, m.F(0.5)))))
			}, func() {
				sp := m.Pow(y, m.sub(m.div(ax, m.F(2)), m.F(0.25)))
				out.Set(m.mul(m.mul(v, sp), sp))
			})
		})
		o.If(o.Eq(m.abs(out.Get()), o.Const(expInf)), func() { ret(out.Get(), m.W(GammaERANGE)) })
		ret(out.Get(), m.W(0))
	})
	return res[0], res[1]
}

// Lgamma is CPython's m_lgamma: log|Gamma(x)| and the errno it leaves (GammaEDOM, GammaERANGE or 0).
func (m M[V, C, L]) Lgamma(x V) (r, errno V) {
	o := m.O
	res := m.fns(2, func(ret func(...V)) {
		ax := m.abs(x)
		o.If(o.GeU(ax, o.Const(expInf)), func() {
			o.If(o.GtU(ax, o.Const(expInf)), func() { ret(x, m.W(0)) })
			ret(m.F(inf), m.W(0))
		})
		o.If(o.And2(o.Ne(m.isInt(x), m.W(0)), o.FLe(x, m.F(2))), func() {
			o.If(o.FLe(x, m.F(0)), func() { ret(m.F(inf), m.W(GammaEDOM)) })
			ret(m.F(0), m.W(0))
		})
		o.If(o.FLt(ax, m.F(1e-20)), func() { ret(m.neg(m.LibmLog(ax)), m.W(0)) })
		v := m.sub(m.LibmLog(m.lanczosSum(ax)), m.F(lanczosG))
		v = m.add(v, m.mul(m.sub(ax, m.F(0.5)), m.sub(m.LibmLog(m.sub(m.add(ax, m.F(lanczosG)), m.F(0.5))), m.F(1))))
		out := o.Var(v)
		o.If(o.Ne(o.ShrU(x, 63), m.W(0)), func() {
			out.Set(m.sub(m.sub(m.sub(m.F(gammaLogPi), m.LibmLog(m.abs(m.sinPi(ax)))), m.LibmLog(ax)), v))
		})
		o.If(o.Eq(m.abs(out.Get()), o.Const(expInf)), func() { ret(out.Get(), m.W(GammaERANGE)) })
		ret(out.Get(), m.W(0))
	})
	return res[0], res[1]
}
