package fdlibm

// overflow is where cosh and sinh overflow.
const overflow = 710.4758600739439

// Acosh is the inverse hyperbolic cosine.
func (m M[V, C, L]) Acosh(x V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		hx := m.hi(x)
		o.If(o.Lt(hx, m.W(0x3ff00000)), func() { ret(m.F(nan)) })
		o.If(o.Ge(hx, m.W(0x41b00000)), func() {
			o.If(o.Ge(hx, m.W(0x7ff00000)), func() { ret(m.add(x, x)) })
			ret(m.add(m.Log(x), m.F(ln2)))
		})
		o.If(o.Eq(o.Or(o.Sub(hx, m.W(0x3ff00000)), m.lo(x)), m.W(0)), func() { ret(m.F(0)) })
		o.If(o.Gt(hx, m.W(0x40000000)), func() {
			t := m.mul(x, x)
			ret(m.Log(m.sub(m.mul(m.F(2), x), m.div(m.F(1), m.add(x, m.FSqrt(m.sub(t, m.F(1))))))))
		})
		t := m.sub(x, m.F(1))
		ret(m.Log1p(m.add(t, m.FSqrt(m.add(m.mul(m.F(2), t), m.mul(t, t))))))
	})
}

// Asinh is the inverse hyperbolic sine.
func (m M[V, C, L]) Asinh(x V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		hx := m.hi(x)
		ix := o.And(hx, m.W(0x7fffffff))
		o.If(o.Ge(ix, m.W(0x7ff00000)), func() { ret(m.add(x, x)) })
		o.If(o.Lt(ix, m.W(0x3e300000)), func() {
			o.If(o.FGt(m.add(m.F(huge), x), m.F(1)), func() { ret(x) })
		})
		ax := m.abs(x)
		w := o.Var(m.F(0))
		o.IfElse(o.Gt(ix, m.W(0x41b00000)), func() { w.Set(m.add(m.Log(ax), m.F(ln2))) }, func() {
			o.IfElse(o.Gt(ix, m.W(0x40000000)), func() {
				w.Set(m.Log(m.add(m.mul(m.F(2), ax), m.div(m.F(1), m.add(m.FSqrt(m.add(m.mul(x, x), m.F(1))), ax)))))
			}, func() {
				t := m.mul(x, x)
				w.Set(m.Log1p(m.add(ax, m.div(t, m.add(m.F(1), m.FSqrt(m.add(m.F(1), t)))))))
			})
		})
		o.If(o.Gt(hx, m.W(0)), func() { ret(w.Get()) })
		ret(m.neg(w.Get()))
	})
}

// Atanh is the inverse hyperbolic tangent.
func (m M[V, C, L]) Atanh(x V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		hx := m.hi(x)
		ix := o.And(hx, m.W(0x7fffffff))
		low := o.Var(m.W(0))
		o.If(o.Ne(m.lo(x), m.W(0)), func() { low.Set(m.W(1)) })
		o.If(o.Gt(o.Or(ix, low.Get()), m.W(0x3ff00000)), func() { ret(m.F(nan)) })
		o.If(o.Eq(ix, m.W(0x3ff00000)), func() {
			o.If(o.FGt(x, m.F(0)), func() { ret(m.F(inf)) })
			ret(m.F(-inf))
		})
		o.If(o.Lt(ix, m.W(0x3e300000)), func() {
			o.If(o.FGt(m.add(m.F(huge), x), m.F(0)), func() { ret(x) })
		})
		ax := m.abs(x)
		t := o.Var(m.F(0))
		o.IfElse(o.Lt(ix, m.W(0x3fe00000)), func() {
			tt := m.add(ax, ax)
			t.Set(m.mul(m.F(0.5), m.Log1p(m.add(tt, m.div(m.mul(tt, ax), m.sub(m.F(1), ax))))))
		}, func() {
			t.Set(m.mul(m.F(0.5), m.Log1p(m.div(m.add(ax, ax), m.sub(m.F(1), ax)))))
		})
		o.If(o.Ge(hx, m.W(0)), func() { ret(t.Get()) })
		ret(m.neg(t.Get()))
	})
}

// Cosh is the hyperbolic cosine.
func (m M[V, C, L]) Cosh(x V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		ix := o.And(m.hi(x), m.W(0x7fffffff))
		ax := m.abs(x)
		o.If(o.Lt(ix, m.W(0x3fd62e43)), func() {
			t := m.Expm1(ax)
			w := m.add(m.F(1), t)
			o.If(o.Lt(ix, m.W(0x3c800000)), func() { ret(w) })
			ret(m.add(m.F(1), m.div(m.mul(t, t), m.add(w, w))))
		})
		o.If(o.Lt(ix, m.W(0x40360000)), func() {
			t := m.Exp(ax)
			ret(m.add(m.mul(m.F(0.5), t), m.div(m.F(0.5), t)))
		})
		o.If(o.Lt(ix, m.W(0x40862e42)), func() { ret(m.mul(m.F(0.5), m.Exp(ax))) })
		o.If(o.FLe(ax, m.F(overflow)), func() {
			w := m.Exp(m.mul(m.F(0.5), ax))
			ret(m.mul(m.mul(m.F(0.5), w), w))
		})
		o.If(o.Ge(ix, m.W(0x7ff00000)), func() { ret(m.mul(x, x)) })
		ret(m.F(inf))
	})
}

// Sinh is the hyperbolic sine.
func (m M[V, C, L]) Sinh(x V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		h := o.Var(m.F(0.5))
		o.If(o.FLt(x, m.F(0)), func() { h.Set(m.F(-0.5)) })
		hv := h.Get()
		ax := m.abs(x)
		o.If(o.FLt(ax, m.F(22)), func() {
			o.If(o.FLt(ax, m.F(0x1p-28)), func() { ret(x) })
			t := m.Expm1(ax)
			o.If(o.FLt(ax, m.F(1)), func() {
				ret(m.mul(hv, m.sub(m.mul(m.F(2), t), m.div(m.mul(t, t), m.add(t, m.F(1))))))
			})
			ret(m.mul(hv, m.add(t, m.div(t, m.add(t, m.F(1))))))
		})
		o.If(o.FLt(ax, m.F(709.7822265625)), func() { ret(m.mul(hv, m.Exp(ax))) })
		o.If(o.FLe(ax, m.F(overflow)), func() {
			w := m.Exp(m.mul(m.F(0.5), ax))
			ret(m.mul(m.mul(hv, w), w))
		})
		ret(m.mul(x, m.F(1e307)))
	})
}

// Tanh is the hyperbolic tangent.
func (m M[V, C, L]) Tanh(x V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		jx := m.hi(x)
		ix := o.And(jx, m.W(0x7fffffff))
		o.If(o.Ge(ix, m.W(0x7ff00000)), func() {
			o.If(o.Ge(jx, m.W(0)), func() { ret(m.add(m.div(m.F(1), x), m.F(1))) })
			ret(m.sub(m.div(m.F(1), x), m.F(1)))
		})
		z := o.Var(m.F(1 - tiny))
		o.If(o.Lt(ix, m.W(0x40360000)), func() {
			o.If(o.Lt(ix, m.W(0x3e300000)), func() {
				o.If(o.FGt(m.add(m.F(huge), x), m.F(1)), func() { ret(x) })
			})
			ax := m.abs(x)
			o.IfElse(o.Ge(ix, m.W(0x3ff00000)), func() {
				t := m.Expm1(m.mul(m.F(2), ax))
				z.Set(m.sub(m.F(1), m.div(m.F(2), m.add(t, m.F(2)))))
			}, func() {
				t := m.Expm1(m.mul(m.F(-2), ax))
				z.Set(m.div(m.neg(t), m.add(t, m.F(2))))
			})
		})
		o.If(o.Ge(jx, m.W(0)), func() { ret(z.Get()) })
		ret(m.neg(z.Get()))
	})
}
