package fdlibm

const (
	signBit  = 1 << 63
	expInf   = 0x7ff0000000000000
	quietBit = 1 << 51
	mantMask = 1<<52 - 1
)

// nanOf is the NaN glibc's nextafter answers for x and y, one of them a NaN, as gcc orders its x+y
// on x86-64: y's made quiet when y is one, else x's.
func (m M[V, C, L]) nanOf(x, y V) V {
	o := m.O
	r := o.Var(o.Or(x, o.Const(quietBit)))
	o.If(o.GtU(m.abs(y), o.Const(expInf)), func() { r.Set(o.Or(y, o.Const(quietBit))) })
	return r.Get()
}

// fmodNaN is the NaN glibc's fmod answers on x86-64 for x and y, one of them a NaN, as the x87
// remainder picks it: the NaN made quiet; of two, the one of the larger significand, the positive
// one of equal significands and opposite signs.
func (m M[V, C, L]) fmodNaN(x, y V) V {
	o := m.O
	qx, qy := o.Or(x, o.Const(quietBit)), o.Or(y, o.Const(quietBit))
	r := o.Var(qx)
	o.If(o.GtU(m.abs(y), o.Const(expInf)), func() {
		o.IfElse(o.GtU(m.abs(x), o.Const(expInf)), func() {
			o.If(o.GtU(m.abs(qy), m.abs(qx)), func() { r.Set(qy) })
			o.If(o.Eq(m.abs(qy), m.abs(qx)), func() { r.Set(o.And(qx, qy)) })
		}, func() { r.Set(qy) })
	})
	return r.Get()
}

// Fmod is C's fmod(x, y) as musl computes it: x less the multiple of y that truncates x/y toward
// zero, exact, with x's sign; a NaN where an argument is one (fmodNaN), y is zero or x infinite.
func (m M[V, C, L]) Fmod(x, y V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		ax, ay := m.abs(x), m.abs(y)
		o.If(o.Or2(o.GtU(ax, o.Const(expInf)), o.GtU(ay, o.Const(expInf))), func() { ret(m.fmodNaN(x, y)) })
		o.If(o.Or2(o.Eq(ay, o.Const(0)), o.Eq(ax, o.Const(expInf))), func() { ret(m.F(nan)) })
		o.If(o.GeU(ay, ax), func() {
			o.If(o.Eq(ax, ay), func() { ret(o.And(x, o.Const(signBit))) })
			ret(x)
		})
		// The significand of a magnitude as an integer below 2**53 at or above 2**52, its exponent
		// lowered for a subnormal.
		norm := func(a V) (V, V) {
			e := o.ShrU(a, 52)
			mv, ev := o.Var(o.Or(o.And(a, o.Const(mantMask)), o.Const(1<<52))), o.Var(e)
			o.If(o.Eq(e, o.Const(0)), func() {
				i := o.Var(o.Shl(a, 12))
				ev.Set(o.Const(0))
				o.Loop(func(brk, _ func()) {
					o.If(o.Ne(o.ShrU(i.Get(), 63), o.Const(0)), brk)
					ev.Set(o.Sub(ev.Get(), o.Const(1)))
					i.Set(o.Shl(i.Get(), 1))
				})
				mv.Set(m.shlv(a, o.Sub(o.Const(1), ev.Get())))
			})
			return mv.Get(), ev.Get()
		}
		mx, ex := norm(ax)
		my, ey := norm(ay)
		ux, e := o.Var(mx), o.Var(ex)
		sub := func() {
			i := o.Sub(ux.Get(), my)
			o.If(o.Eq(o.ShrU(i, 63), o.Const(0)), func() {
				o.If(o.Eq(i, o.Const(0)), func() { ret(o.And(x, o.Const(signBit))) })
				ux.Set(i)
			})
		}
		o.Loop(func(brk, _ func()) {
			o.If(o.Le(e.Get(), ey), brk)
			sub()
			ux.Set(o.Shl(ux.Get(), 1))
			e.Set(o.Sub(e.Get(), o.Const(1)))
		})
		sub()
		o.Loop(func(brk, _ func()) {
			o.If(o.Ne(o.ShrU(ux.Get(), 52), o.Const(0)), brk)
			ux.Set(o.Shl(ux.Get(), 1))
			e.Set(o.Sub(e.Get(), o.Const(1)))
		})
		r := o.Var(o.Const(0))
		o.IfElse(o.Gt(e.Get(), o.Const(0)), func() {
			r.Set(o.Or(o.Sub(ux.Get(), o.Const(1<<52)), o.Shl(e.Get(), 52)))
		}, func() {
			r.Set(m.shrv(ux.Get(), o.Sub(o.Const(1), e.Get())))
		})
		ret(o.Or(r.Get(), o.And(x, o.Const(signBit))))
	})
}

// Remainder is CPython's m_remainder: x less the multiple of y nearest x/y, a tie to the even
// multiple, with x's sign where it is zero; x or y where it is a NaN, the default NaN where y is zero or x
// infinite, x where y is.
func (m M[V, C, L]) Remainder(x, y V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		ax, ay := m.abs(x), m.abs(y)
		o.If(o.And2(o.LtU(ax, o.Const(expInf)), o.LtU(ay, o.Const(expInf))), func() {
			o.If(o.Eq(ay, o.Const(0)), func() { ret(m.F(nan)) })
			mod := m.Fmod(ax, ay)
			c := m.sub(ay, mod)
			r := o.Var(mod)
			o.If(o.NotC(o.FLt(mod, c)), func() {
				o.IfElse(o.FGt(mod, c), func() { r.Set(m.neg(c)) }, func() {
					r.Set(m.sub(mod, m.mul(m.F(2), m.Fmod(m.mul(m.F(0.5), m.sub(ax, mod)), ay))))
				})
			})
			ret(m.mul(o.Or(o.And(x, o.Const(signBit)), m.F(1)), r.Get()))
		})
		o.If(o.GtU(ax, o.Const(expInf)), func() { ret(x) })
		o.If(o.GtU(ay, o.Const(expInf)), func() { ret(y) })
		o.If(o.Eq(ax, o.Const(expInf)), func() { ret(m.F(nan)) })
		ret(x)
	})
}

// NextAfter is C's nextafter(x, y): the float next to x toward y, y where they are equal; a NaN
// where either is one (nanOf).
func (m M[V, C, L]) NextAfter(x, y V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		ax := m.abs(x)
		o.If(o.Or2(o.GtU(ax, o.Const(expInf)), o.GtU(m.abs(y), o.Const(expInf))), func() { ret(m.nanOf(x, y)) })
		o.If(o.FEq(x, y), func() { ret(y) })
		o.If(o.Eq(ax, o.Const(0)), func() { ret(o.Or(o.And(y, o.Const(signBit)), o.Const(1))) })
		// One ulp away from zero where y is beyond x, else one toward it.
		step := o.Var(o.Const(1<<64 - 1))
		o.IfElse(o.Eq(o.And(x, o.Const(signBit)), o.Const(0)), func() {
			o.If(o.FGt(y, x), func() { step.Set(o.Const(1)) })
		}, func() {
			o.If(o.FLt(y, x), func() { step.Set(o.Const(1)) })
		})
		ret(o.Add(x, step.Get()))
	})
}

// Modf is CPython's math.modf of x: its fractional and integral parts, each with x's sign; an
// infinity's are zero and itself, a NaN's itself twice.
func (m M[V, C, L]) Modf(x V) (frac, whole V) {
	o := m.O
	r := m.fns(2, func(ret func(...V)) {
		ax := m.abs(x)
		sign := o.And(x, o.Const(signBit))
		o.If(o.GtU(ax, o.Const(expInf)), func() { ret(x, x) })
		e := o.Sub(o.ShrU(ax, 52), o.Const(1023))
		o.If(o.Ge(e, o.Const(52)), func() { ret(sign, x) })
		o.If(o.Lt(e, o.Const(0)), func() { ret(x, sign) })
		frac := m.shrv(o.Const(mantMask), e)
		o.If(o.Eq(o.And(x, frac), o.Const(0)), func() { ret(sign, x) })
		i := o.And(x, o.Xor(frac, o.Const(1<<64-1)))
		ret(m.sub(x, i), i)
	})
	return r[0], r[1]
}

// Frexp is C's frexp of x: a significand in [0.5, 1) with x's sign and the power of two, a signed
// word, it scales to x; zero, an infinity or a NaN is itself with 0.
func (m M[V, C, L]) Frexp(x V) (frac, exp V) {
	o := m.O
	r := m.fns(2, func(ret func(...V)) {
		ax := m.abs(x)
		o.If(o.Or2(o.Eq(ax, o.Const(0)), o.GeU(ax, o.Const(expInf))), func() { ret(x, o.Const(0)) })
		v, bias := o.Var(x), o.Var(o.Const(1022))
		o.If(o.LtU(ax, o.Const(1<<52)), func() {
			v.Set(m.mul(x, m.F(0x1p54)))
			bias.Set(o.Const(1022 + 54))
		})
		e := o.Sub(o.And(o.ShrU(v.Get(), 52), o.Const(0x7ff)), bias.Get())
		ret(o.Or(o.And(v.Get(), o.Const(signBit|mantMask)), o.Const(0x3fe<<52)), e)
	})
	return r[0], r[1]
}
