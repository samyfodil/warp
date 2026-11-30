package fdlibm

var (
	twoOverPi = [...]int64{
		0xA2F983, 0x6E4E44, 0x1529FC, 0x2757D1, 0xF534DD, 0xC0DB62, 0x95993C,
		0x439041, 0xFE5163, 0xABDEBB, 0xC561B7, 0x246E3A, 0x424DD2, 0xE00649,
		0x2EEA09, 0xD1921C, 0xFE1DEB, 0x1CB129, 0xA73EE8, 0x8235F5, 0x2EBB44,
		0x84E99C, 0x7026B4, 0x5F7E41, 0x3991D6, 0x398353, 0x39F49C, 0x845F8B,
		0xBDF928, 0x3B1FF8, 0x97FFDE, 0x05980F, 0xEF2F11, 0x8B5A0A, 0x6D1F6D,
		0x367ECF, 0x27CB09, 0xB74F46, 0x3F669E, 0x5FEA2D, 0x7527BA, 0xC7EBE5,
		0xF17B3D, 0x0739F7, 0x8A5292, 0xEA6BFB, 0x5FB11F, 0x8D5D08, 0x560330,
		0x46FC7B, 0x6BABF0, 0xCFBC20, 0x9AF436, 0x1DA9E3, 0x91615E, 0xE61B08,
		0x659985, 0x5F14A0, 0x68408D, 0xFFD880, 0x4D7327, 0x310606, 0x1556CA,
		0x73A8C9, 0x60E27B, 0xC08C6B,
	}
	// npio2Hw[n-1] is the high word of n*pi/2.
	npio2Hw = []int64{
		0x3FF921FB, 0x400921FB, 0x4012D97C, 0x401921FB, 0x401F6A7A, 0x4022D97C,
		0x4025FDBB, 0x402921FB, 0x402C463A, 0x402F6A7A, 0x4031475C, 0x4032D97C,
		0x40346B9C, 0x4035FDBB, 0x40378FDB, 0x403921FB, 0x403AB41B, 0x403C463A,
		0x403DD85A, 0x403F6A7A, 0x40407E4C, 0x4041475C, 0x4042106C, 0x4042D97C,
		0x4043A28C, 0x40446B9C, 0x404534AC, 0x4045FDBB, 0x4046C6CB, 0x40478FDB,
		0x404858EB, 0x404921FB,
	}
	pio2Parts = [...]float64{
		1.57079625129699707031e+00, 7.54978941586159635335e-08, 5.39030252995776476554e-15,
		3.28200341580791294123e-22, 1.27065575308067607349e-29, 1.22933308981111328932e-36,
		2.73370053816464559624e-44, 2.16741683877804819444e-51,
	}
)

const (
	invpio2 = 6.36619772367581382433e-01
	pio2_1  = 1.57079632673412561417e+00
	pio2_1t = 6.07710050650619224932e-11
	pio2_2  = 6.07710050630396597660e-11
	pio2_2t = 2.02226624879595063154e-21
	pio2_3  = 2.02226624871116645580e-21
	pio2_3t = 8.47842766036889956997e-32
	two24   = 1.67772160000000000000e+07
	twon24  = 5.96046447753906250000e-08
)

// remPio2 is x less n times pi/2, nearest to zero, as y0 + y1, and n (its low three bits for a
// large x), for a finite x past pi/4.
func (m M[V, C, L]) remPio2(x V) (n, y0, y1 V) {
	o := m.O
	r := m.fns(3, func(ret func(...V)) {
		hx := m.hi(x)
		ix := o.And(hx, m.W(0x7fffffff))
		o.If(o.Lt(ix, m.W(0x4002d97c)), func() {
			// near is x less s times pi/2, to within 33 + 53 bits of pi/2, or 33 + 33 + 53 by x's
			// side of it.
			near := func(s float64, n int64) {
				step := func(z V, ct float64) {
					y0 := m.add(z, m.F(s*ct))
					ret(m.W(n), y0, m.add(m.sub(z, y0), m.F(s*ct)))
				}
				z := m.sub(x, m.F(s*pio2_1))
				o.If(o.Ne(ix, m.W(0x3ff921fb)), func() { step(z, -pio2_1t) })
				step(m.sub(z, m.F(s*pio2_2)), -pio2_2t)
			}
			o.If(o.Gt(hx, m.W(0)), func() { near(1, 1) })
			near(-1, -1)
		})
		o.If(o.Le(ix, m.W(0x413921fb)), func() {
			t := m.abs(x)
			n := o.F2I(m.add(m.mul(t, m.F(invpio2)), m.F(0.5)))
			fn := o.I2F(n)
			r, w := o.Var(m.sub(t, m.mul(fn, m.F(pio2_1)))), o.Var(m.mul(fn, m.F(pio2_1t)))
			y0 := o.Var(m.sub(r.Get(), w.Get()))
			o.If(o.Or2(o.GeU(n, m.W(32)), o.Eq(ix, m.table(o.Sub(n, m.W(1)), npio2Hw))), func() {
				j := o.ShrU(ix, 20)
				exp := func(y V) V { return o.And(o.ShrU(y, 52), m.W(0x7ff)) }
				// again takes off fn times the next 33 bits of pi/2, c, whose rest is ct.
				again := func(c, ct float64) {
					t := r.Get()
					wv := m.mul(fn, m.F(c))
					r.Set(m.sub(t, wv))
					w.Set(m.sub(m.mul(fn, m.F(ct)), m.sub(m.sub(t, r.Get()), wv)))
					y0.Set(m.sub(r.Get(), w.Get()))
				}
				o.If(o.Gt(o.Sub(j, exp(y0.Get())), m.W(16)), func() {
					again(pio2_2, pio2_2t)
					o.If(o.Gt(o.Sub(j, exp(y0.Get())), m.W(49)), func() { again(pio2_3, pio2_3t) })
				})
			})
			y1 := m.sub(m.sub(r.Get(), y0.Get()), w.Get())
			o.If(o.Lt(hx, m.W(0)), func() { ret(o.Sub(m.W(0), n), m.neg(y0.Get()), m.neg(y1)) })
			ret(n, y0.Get(), y1)
		})
		n, y0, y1 := m.remPio2Large(x, ix)
		o.If(o.Lt(hx, m.W(0)), func() { ret(o.Sub(m.W(0), n), m.neg(y0), m.neg(y1)) })
		ret(n, y0, y1)
	})
	return r[0], r[1], r[2]
}

// remPio2Large is remPio2 of |x| from 2^19 pi/2 on, ix the high word of |x|: Payne and Hanek's
// reduction by 24-bit pieces of 2/pi, as fdlibm's __kernel_rem_pio2 does at two words of precision.
func (m M[V, C, L]) remPio2Large(x, ix V) (n, y0, y1 V) {
	o := m.O
	const jk, size = 4, 24
	mem := o.Scratch(4*size + len(twoOverPi) + len(pio2Parts))
	xs, f, q, fq, iq := mem, o.Add(mem, m.W(8*size)), o.Add(mem, m.W(16*size)), o.Add(mem, m.W(24*size)), o.Add(mem, m.W(32*size))
	ipio2 := o.Add(mem, m.W(8*(4*size)))
	pio2 := o.Add(ipio2, m.W(int64(8*len(twoOverPi))))
	for i, v := range twoOverPi {
		o.Store(ipio2, int32(8*i), m.W(v))
	}
	for i, v := range pio2Parts {
		o.Store(pio2, int32(8*i), m.F(v))
	}
	at := func(base, i V) V { return o.Add(base, o.Shl(i, 3)) }
	ld := func(base, i V) V { return o.Load(at(base, i), 0) }
	st := func(base, i, v V) { o.Store(at(base, i), 0, v) }
	one := m.W(1)
	inc := func(v Var[V], d int64) { v.Set(o.Add(v.Get(), m.W(d))) }
	// trunc is the integer part of a word between -2^63 and 2^63, a word.
	trunc := func(z V) V { return o.F2I(z) }

	e0 := o.Sub(o.ShrU(ix, 20), m.W(1046))
	z := m.insert(o.Sub(ix, o.Shl(e0, 20)), m.lo(x))
	nx := o.Var(m.W(3))
	for i := range 2 {
		t := o.I2F(trunc(z))
		o.Store(xs, int32(8*i), t)
		z = m.mul(m.sub(z, t), m.F(two24))
	}
	o.Store(xs, 16, z)
	o.If(o.FEq(z, m.F(0)), func() {
		nx.Set(m.W(2))
		o.If(o.FEq(o.Load(xs, 8), m.F(0)), func() { nx.Set(one) })
	})
	jx := o.Sub(nx.Get(), one)
	jv := o.Var(m.W(0))
	o.If(o.Ge(e0, m.W(3)), func() { jv.Set(o.DivU(o.Sub(e0, m.W(3)), m.W(24))) })
	q0 := o.Var(o.Sub(e0, o.Add(o.Shl(o.Add(jv.Get(), one), 4), o.Shl(o.Add(jv.Get(), one), 3))))
	// qAt sets q[i] to the sum of x[j] f[jx+i-j].
	qAt := func(i V) {
		fw, j := o.Var(m.F(0)), o.Var(m.W(0))
		o.Loop(func(brk, _ func()) {
			o.If(o.Gt(j.Get(), jx), brk)
			fw.Set(m.add(fw.Get(), m.mul(ld(xs, j.Get()), ld(f, o.Sub(o.Add(jx, i), j.Get())))))
			inc(j, 1)
		})
		st(q, i, fw.Get())
	}
	{
		i, j := o.Var(m.W(0)), o.Var(o.Sub(jv.Get(), jx))
		o.Loop(func(brk, _ func()) {
			o.If(o.Gt(i.Get(), o.Add(jx, m.W(jk))), brk)
			v := o.Var(m.F(0))
			o.If(o.Ge(j.Get(), m.W(0)), func() { v.Set(o.I2F(ld(ipio2, j.Get()))) })
			st(f, i.Get(), v.Get())
			inc(i, 1)
			inc(j, 1)
		})
		i.Set(m.W(0))
		o.Loop(func(brk, _ func()) {
			o.If(o.Gt(i.Get(), m.W(jk)), brk)
			qAt(i.Get())
			inc(i, 1)
		})
	}
	jz := o.Var(m.W(jk))
	nv, ih, zv := o.Var(m.W(0)), o.Var(m.W(0)), o.Var(m.F(0))
	o.Loop(func(brk, recompute func()) {
		i, j := o.Var(m.W(0)), o.Var(jz.Get())
		zv.Set(ld(q, jz.Get()))
		o.Loop(func(brk, _ func()) {
			o.If(o.Le(j.Get(), m.W(0)), brk)
			fw := o.I2F(trunc(m.mul(m.F(twon24), zv.Get())))
			st(iq, i.Get(), trunc(m.sub(zv.Get(), m.mul(m.F(two24), fw))))
			zv.Set(m.add(ld(q, o.Sub(j.Get(), one)), fw))
			inc(i, 1)
			inc(j, -1)
		})
		zz := m.mul(zv.Get(), m.twoPow(q0.Get()))
		zz = m.sub(zz, m.mul(m.F(8), o.I2F(trunc(m.mul(zz, m.F(0.125))))))
		nv.Set(trunc(zz))
		zv.Set(m.sub(zz, o.I2F(nv.Get())))
		ih.Set(m.W(0))
		top := o.Sub(jz.Get(), one)
		o.IfElse(o.Gt(q0.Get(), m.W(0)), func() {
			sh := o.Sub(m.W(24), q0.Get())
			k := m.shrv(ld(iq, top), sh)
			nv.Set(o.Add(nv.Get(), k))
			st(iq, top, o.Sub(ld(iq, top), m.shlv(k, sh)))
			ih.Set(m.shrv(ld(iq, top), o.Sub(sh, one)))
		}, func() {
			o.IfElse(o.Eq(q0.Get(), m.W(0)), func() { ih.Set(o.ShrU(ld(iq, top), 23)) }, func() {
				o.If(o.FGe(zv.Get(), m.F(0.5)), func() { ih.Set(m.W(2)) })
			})
		})
		o.If(o.Gt(ih.Get(), m.W(0)), func() {
			inc(nv, 1)
			carry, i := o.Var(m.W(0)), o.Var(m.W(0))
			o.Loop(func(brk, _ func()) {
				o.If(o.Ge(i.Get(), jz.Get()), brk)
				j := ld(iq, i.Get())
				o.IfElse(o.Eq(carry.Get(), m.W(0)), func() {
					o.If(o.Ne(j, m.W(0)), func() {
						carry.Set(one)
						st(iq, i.Get(), o.Sub(m.W(0x1000000), j))
					})
				}, func() { st(iq, i.Get(), o.Sub(m.W(0xffffff), j)) })
				inc(i, 1)
			})
			o.If(o.Eq(q0.Get(), m.W(1)), func() { st(iq, top, o.And(ld(iq, top), m.W(0x7fffff))) })
			o.If(o.Eq(q0.Get(), m.W(2)), func() { st(iq, top, o.And(ld(iq, top), m.W(0x3fffff))) })
			o.If(o.Eq(ih.Get(), m.W(2)), func() {
				zv.Set(m.sub(m.F(1), zv.Get()))
				o.If(o.Ne(carry.Get(), m.W(0)), func() { zv.Set(m.sub(zv.Get(), m.twoPow(q0.Get()))) })
			})
		})
		o.If(o.FEq(zv.Get(), m.F(0)), func() {
			acc, i := o.Var(m.W(0)), o.Var(top)
			o.Loop(func(brk, _ func()) {
				o.If(o.Lt(i.Get(), m.W(jk)), brk)
				acc.Set(o.Or(acc.Get(), ld(iq, i.Get())))
				inc(i, -1)
			})
			o.If(o.Eq(acc.Get(), m.W(0)), func() {
				k := o.Var(one)
				o.Loop(func(brk, _ func()) {
					o.If(o.Gt(k.Get(), m.W(jk)), brk)
					o.If(o.Ne(ld(iq, o.Sub(m.W(jk), k.Get())), m.W(0)), brk)
					inc(k, 1)
				})
				i := o.Var(o.Add(jz.Get(), one))
				o.Loop(func(brk, _ func()) {
					o.If(o.Gt(i.Get(), o.Add(jz.Get(), k.Get())), brk)
					st(f, o.Add(jx, i.Get()), o.I2F(ld(ipio2, o.Add(jv.Get(), i.Get()))))
					qAt(i.Get())
					inc(i, 1)
				})
				jz.Set(o.Add(jz.Get(), k.Get()))
				recompute()
			})
		})
		brk()
	})
	o.IfElse(o.FEq(zv.Get(), m.F(0)), func() {
		inc(jz, -1)
		inc(q0, -24)
		o.Loop(func(brk, _ func()) {
			o.If(o.Ne(ld(iq, jz.Get()), m.W(0)), brk)
			inc(jz, -1)
			inc(q0, -24)
		})
	}, func() {
		zz := m.mul(zv.Get(), m.twoPow(o.Sub(m.W(0), q0.Get())))
		o.IfElse(o.FGe(zz, m.F(two24)), func() {
			fw := o.I2F(trunc(m.mul(m.F(twon24), zz)))
			st(iq, jz.Get(), trunc(m.sub(zz, m.mul(m.F(two24), fw))))
			inc(jz, 1)
			inc(q0, 24)
			st(iq, jz.Get(), trunc(fw))
		}, func() { st(iq, jz.Get(), trunc(zz)) })
	})
	{
		fw, i := o.Var(m.twoPow(q0.Get())), o.Var(jz.Get())
		o.Loop(func(brk, _ func()) {
			o.If(o.Lt(i.Get(), m.W(0)), brk)
			st(q, i.Get(), m.mul(fw.Get(), o.I2F(ld(iq, i.Get()))))
			fw.Set(m.mul(fw.Get(), m.F(twon24)))
			inc(i, -1)
		})
		i.Set(jz.Get())
		o.Loop(func(brk, _ func()) {
			o.If(o.Lt(i.Get(), m.W(0)), brk)
			fw, k := o.Var(m.F(0)), o.Var(m.W(0))
			o.Loop(func(brk, _ func()) {
				o.If(o.Or2(o.Gt(k.Get(), m.W(jk)), o.Gt(k.Get(), o.Sub(jz.Get(), i.Get()))), brk)
				fw.Set(m.add(fw.Get(), m.mul(ld(pio2, k.Get()), ld(q, o.Add(i.Get(), k.Get())))))
				inc(k, 1)
			})
			st(fq, o.Sub(jz.Get(), i.Get()), fw.Get())
			inc(i, -1)
		})
	}
	fw, i := o.Var(m.F(0)), o.Var(jz.Get())
	o.Loop(func(brk, _ func()) {
		o.If(o.Lt(i.Get(), m.W(0)), brk)
		fw.Set(m.add(fw.Get(), ld(fq, i.Get())))
		inc(i, -1)
	})
	hi := fw.Get()
	fw.Set(m.sub(o.Load(fq, 0), hi))
	i.Set(one)
	o.Loop(func(brk, _ func()) {
		o.If(o.Gt(i.Get(), jz.Get()), brk)
		fw.Set(m.add(fw.Get(), ld(fq, i.Get())))
		inc(i, 1)
	})
	lo := fw.Get()
	r := m.fns(2, func(ret func(...V)) {
		o.If(o.Eq(ih.Get(), m.W(0)), func() { ret(hi, lo) })
		ret(m.neg(hi), m.neg(lo))
	})
	return o.And(nv.Get(), m.W(7)), r[0], r[1]
}

// kernelTan is tan(x + y) for |x| up to about pi/4, y the tail of x, or -1/tan(x + y) for an iy of -1
// (iy is 1 or -1).
func (m M[V, C, L]) kernelTan(x, y, iy V) V {
	o := m.O
	const pio4, pio4lo = 7.85398163397448278999e-01, 3.06161699786838301793e-17
	// recip is -1/(x+r) carefully, w being x+r.
	recip := func(w, r, x V) V {
		z := m.setLo(w, m.W(0))
		v := m.sub(r, m.sub(z, x))
		a := m.div(m.F(-1), w)
		t := m.setLo(a, m.W(0))
		s := m.add(m.F(1), m.mul(t, z))
		return m.add(t, m.mul(a, m.add(s, m.mul(t, v))))
	}
	tan := o.Eq(iy, m.W(1))
	return m.fn(func(ret func(V)) {
		hx := m.hi(x)
		ix := o.And(hx, m.W(0x7fffffff))
		o.If(o.Lt(ix, m.W(0x3e300000)), func() {
			o.If(tan, func() { ret(x) })
			o.If(o.Eq(o.Or(ix, m.lo(x)), m.W(0)), func() { ret(m.div(m.F(1), m.abs(x))) })
			ret(recip(m.add(x, y), y, x))
		})
		xv, yv := o.Var(x), o.Var(y)
		o.If(o.Ge(ix, m.W(0x3fe59428)), func() {
			o.If(o.Lt(hx, m.W(0)), func() {
				xv.Set(m.neg(x))
				yv.Set(m.neg(y))
			})
			xv.Set(m.add(m.sub(m.F(pio4), xv.Get()), m.sub(m.F(pio4lo), yv.Get())))
			yv.Set(m.F(0))
		})
		xx, yy := xv.Get(), yv.Get()
		z := m.mul(xx, xx)
		w := m.mul(z, z)
		r := m.poly(w, 1.33333333333201242699e-01, 2.18694882948595424599e-02, 3.59207910759131235356e-03,
			5.88041240820264096874e-04, 7.81794442939557092300e-05, -1.85586374855275456654e-05)
		v := m.mul(z, m.poly(w, 5.39682539762260521377e-02, 8.86323982359930005737e-03, 1.45620945432529025516e-03,
			2.46463134818469906812e-04, 7.14072491382608190305e-05, 2.59073051863633712884e-05))
		s := m.mul(z, xx)
		r = m.add(yy, m.mul(z, m.add(m.mul(s, m.add(r, v)), yy)))
		r = m.add(r, m.mul(m.F(3.33333333333334091986e-01), s))
		w = m.add(xx, r)
		o.If(o.Ge(ix, m.W(0x3fe59428)), func() {
			fv := o.I2F(iy)
			res := m.sub(fv, m.mul(m.F(2), m.sub(xx, m.sub(m.div(m.mul(w, w), m.add(w, fv)), r))))
			o.If(o.Lt(hx, m.W(0)), func() { ret(m.neg(res)) })
			ret(res)
		})
		o.If(tan, func() { ret(w) })
		ret(recip(w, r, xx))
	})
}

// Tan is the tangent.
func (m M[V, C, L]) Tan(x V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		ix := o.And(m.hi(x), m.W(0x7fffffff))
		xv, yv, iy := o.Var(x), o.Var(m.F(0)), o.Var(m.W(1))
		o.If(o.Gt(ix, m.W(0x3fe921fb)), func() {
			o.If(o.Ge(ix, m.W(0x7ff00000)), func() { ret(m.sub(x, x)) })
			n, y0, y1 := m.remPio2(x)
			xv.Set(y0)
			yv.Set(y1)
			iy.Set(o.Sub(m.W(1), o.Shl(o.And(n, m.W(1)), 1)))
		})
		ret(m.kernelTan(xv.Get(), yv.Get(), iy.Get()))
	})
}
