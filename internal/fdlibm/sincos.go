package fdlibm

// kernelSin is sin(x + y) for |x| up to about pi/4, y the tail of x: for an iy of 0, y is taken to
// be 0.
func (m M[V, C, L]) kernelSin(x, y, iy V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		o.If(o.Lt(o.And(m.hi(x), m.W(0x7fffffff)), m.W(0x3e400000)), func() { ret(x) })
		z := m.mul(x, x)
		v := m.mul(z, x)
		r := m.poly(z, 8.33333333332248946124e-03, -1.98412698298579493134e-04, 2.75573137070700676789e-06,
			-2.50507602534068634195e-08, 1.58969099521155010221e-10)
		const s1 = -1.66666666666666324348e-01
		o.If(o.Eq(iy, m.W(0)), func() { ret(m.add(x, m.mul(v, m.add(m.F(s1), m.mul(z, r))))) })
		ret(m.sub(x, m.sub(m.sub(m.mul(z, m.sub(m.mul(m.F(0.5), y), m.mul(v, r))), y), m.mul(v, m.F(s1)))))
	})
}

// kernelCos is cos(x + y) for |x| up to about pi/4, y the tail of x.
func (m M[V, C, L]) kernelCos(x, y V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		ix := o.And(m.hi(x), m.W(0x7fffffff))
		o.If(o.Lt(ix, m.W(0x3e400000)), func() { ret(m.F(1)) })
		z := m.mul(x, x)
		r := m.mul(z, m.poly(z, 4.16666666666666019037e-02, -1.38888888888741095749e-03, 2.48015872894767294178e-05,
			-2.75573143513906633035e-07, 2.08757232129817482790e-09, -1.13596475577881948265e-11))
		zr := m.sub(m.mul(z, r), m.mul(x, y))
		o.If(o.Lt(ix, m.W(0x3fd33333)), func() { ret(m.sub(m.F(1), m.sub(m.mul(m.F(0.5), z), zr))) })
		qx := o.Var(m.F(0.28125))
		o.If(o.Le(ix, m.W(0x3fe90000)), func() { qx.Set(m.insert(o.Sub(ix, m.W(0x00200000)), m.W(0))) })
		iz := m.sub(m.mul(m.F(0.5), z), qx.Get())
		ret(m.sub(m.sub(m.F(1), qx.Get()), m.sub(iz, zr)))
	})
}

// sinCos is sin of x, or cos for cos: of x less n times pi/2, in quadrant n (n+1 for cos), the sine
// or the cosine, negated in the quadrants past the second.
func (m M[V, C, L]) sinCos(x V, cos bool) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		ix := o.And(m.hi(x), m.W(0x7fffffff))
		q, a, b, iy := o.Var(m.W(0)), o.Var(x), o.Var(m.F(0)), o.Var(m.W(0))
		o.If(o.Gt(ix, m.W(0x3fe921fb)), func() {
			o.If(o.Ge(ix, m.W(0x7ff00000)), func() { ret(m.sub(x, x)) })
			n, y0, y1 := m.remPio2(x)
			q.Set(n)
			a.Set(y0)
			b.Set(y1)
			iy.Set(m.W(1))
		})
		qv := q.Get()
		if cos {
			qv = o.Add(qv, m.W(1))
		}
		r := o.Var(m.F(0))
		o.IfElse(o.Ne(o.And(qv, m.W(1)), m.W(0)), func() { r.Set(m.kernelCos(a.Get(), b.Get())) },
			func() { r.Set(m.kernelSin(a.Get(), b.Get(), iy.Get())) })
		o.If(o.Ne(o.And(qv, m.W(2)), m.W(0)), func() { ret(m.neg(r.Get())) })
		ret(r.Get())
	})
}

// Sin is the sine.
func (m M[V, C, L]) Sin(x V) V { return m.sinCos(x, false) }

// Cos is the cosine.
func (m M[V, C, L]) Cos(x V) V { return m.sinCos(x, true) }
