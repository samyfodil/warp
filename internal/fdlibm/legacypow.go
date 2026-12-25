package fdlibm

import "math"

// V8's own pow, base::ieee754::legacy::pow (fdlibm's e_pow.c): Math.pow and ** of V8 before 13,
// which made them glibc's (--use-std-math-pow), and of a V8 run with --no-use-std-math-pow.
const (
	lpTwo53  = 9007199254740992.0
	lpL1     = 5.99999999999994648725e-01
	lpL2     = 4.28571428578550184252e-01
	lpL3     = 3.33333329818377432918e-01
	lpL4     = 2.72728123808534006489e-01
	lpL5     = 2.30660745775561754067e-01
	lpL6     = 2.06975017800338417784e-01
	lpP1     = 1.66666666666666019037e-01
	lpP2     = -2.77777777770155933842e-03
	lpP3     = 6.61375632143793436117e-05
	lpP4     = -1.65339022054652515390e-06
	lpP5     = 4.13813679705723846039e-08
	lpLg2    = 6.93147180559945286227e-01
	lpLg2H   = 6.93147182464599609375e-01
	lpLg2L   = -1.90465429995776804525e-09
	lpOvt    = 8.0085662595372944372e-17
	lpCp     = 9.61796693925975554329e-01
	lpCpH    = 9.61796700954437255859e-01
	lpCpL    = -7.02846165095275826516e-09
	lpIvln2  = 1.44269504088896338700e+00
	lpIvln2H = 1.44269502162933349609e+00
	lpIvln2L = 1.92596299112661746887e-08
	lpDpH1   = 5.84962487220764160156e-01
	lpDpL1   = 1.35003920212974897128e-08
	// lpScale is the exponent scalbn's two steps meet at: z·2^(n+lpScale) is exact for the n of a
	// subnormal result, and ·2^-lpScale rounds it once.
	lpScale = 600
)

// LegacyPow is x**y as V8's own pow computes it.
func (m M[V, C, L]) LegacyPow(x, y V) V {
	o := m.O
	return m.fn(func(ret func(V)) {
		hx, lx, hy, ly := m.hi(x), m.lo(x), m.hi(y), m.lo(y)
		ix, iy := o.And(hx, m.W(0x7fffffff)), o.And(hy, m.W(0x7fffffff))
		o.If(o.Eq(m.abs(y), m.W(0)), func() { ret(m.F(1)) })
		o.If(o.Or2(o.GtU(m.abs(x), o.Const(powInfBits)), o.GtU(m.abs(y), o.Const(powInfBits))), func() { ret(m.add(x, y)) })
		xNeg := o.Lt(hx, m.W(0))
		yisint := o.Var(m.W(0))
		o.If(xNeg, func() { yisint.Set(m.checkint(y)) })
		o.If(o.Eq(ly, m.W(0)), func() {
			o.If(o.Eq(iy, m.W(0x7ff00000)), func() {
				o.If(o.Eq(m.abs(x), o.Const(powOneBits)), func() { ret(m.sub(y, y)) })
				o.If(o.Ge(ix, m.W(0x3ff00000)), func() {
					o.If(o.Ge(hy, m.W(0)), func() { ret(y) })
					ret(m.F(0))
				})
				o.If(o.Lt(hy, m.W(0)), func() { ret(m.neg(y)) })
				ret(m.F(0))
			})
			o.If(o.Eq(iy, m.W(0x3ff00000)), func() {
				o.If(o.Lt(hy, m.W(0)), func() { ret(m.div(m.F(1), x)) })
				ret(x)
			})
			o.If(o.Eq(hy, m.W(0x40000000)), func() { ret(m.mul(x, x)) })
			o.If(o.And2(o.Eq(hy, m.W(0x3fe00000)), o.NotC(xNeg)), func() { ret(o.FSqrt(x)) })
		})
		ax := o.Var(m.abs(x))
		o.If(o.And2(o.Eq(lx, m.W(0)), o.Or2(o.Eq(ix, m.W(0x7ff00000)), o.Eq(ix, m.W(0)), o.Eq(ix, m.W(0x3ff00000)))), func() {
			z := o.Var(ax.Get())
			o.If(o.Lt(hy, m.W(0)), func() { z.Set(m.div(m.F(1), z.Get())) })
			o.If(xNeg, func() {
				o.IfElse(o.And2(o.Eq(ix, m.W(0x3ff00000)), o.Eq(yisint.Get(), m.W(0))), func() { z.Set(m.F(nan)) }, func() {
					o.If(o.Eq(yisint.Get(), m.W(1)), func() { z.Set(m.neg(z.Get())) })
				})
			})
			ret(z.Get())
		})
		o.If(o.And2(xNeg, o.Eq(yisint.Get(), m.W(0))), func() { ret(m.F(nan)) })
		s := o.Var(m.F(1))
		o.If(o.And2(xNeg, o.Eq(yisint.Get(), m.W(1))), func() { s.Set(m.F(-1)) })
		over := func() { ret(m.mul(s.Get(), m.F(inf))) }
		under := func() { ret(m.mul(s.Get(), m.F(0))) }
		t1, t2 := o.Var(m.F(0)), o.Var(m.F(0))
		o.IfElse(o.Gt(iy, m.W(0x41e00000)), func() {
			o.If(o.Gt(iy, m.W(0x43f00000)), func() {
				o.If(o.Le(ix, m.W(0x3fefffff)), func() {
					o.If(o.Lt(hy, m.W(0)), func() { ret(m.F(inf)) })
					ret(m.F(0))
				})
				o.If(o.Gt(hy, m.W(0)), func() { ret(m.F(inf)) })
				ret(m.F(0))
			})
			o.If(o.Lt(ix, m.W(0x3fefffff)), func() {
				o.If(o.Lt(hy, m.W(0)), over)
				under()
			})
			o.If(o.Gt(ix, m.W(0x3ff00000)), func() {
				o.If(o.Gt(hy, m.W(0)), over)
				under()
			})
			t := m.sub(ax.Get(), m.F(1))
			w := m.mul(m.mul(t, t), m.sub(m.F(0.5), m.mul(t, m.sub(m.F(0.3333333333333333333333), m.mul(t, m.F(0.25))))))
			u := m.mul(m.F(lpIvln2H), t)
			v := m.sub(m.mul(t, m.F(lpIvln2L)), m.mul(w, m.F(lpIvln2)))
			t1.Set(m.setLo(m.add(u, v), m.W(0)))
			t2.Set(m.sub(v, m.sub(t1.Get(), u)))
		}, func() {
			n, iv := o.Var(m.W(0)), o.Var(ix)
			o.If(o.Lt(ix, m.W(0x00100000)), func() {
				ax.Set(m.mul(ax.Get(), m.F(lpTwo53)))
				n.Set(m.W(-53))
				iv.Set(m.hi(ax.Get()))
			})
			n.Set(o.Add(n.Get(), o.Sub(o.Sar(iv.Get(), 20), m.W(0x3ff))))
			j := o.And(iv.Get(), m.W(0x000fffff))
			iv.Set(o.Or(j, m.W(0x3ff00000)))
			k, bp, dpH, dpL := o.Var(m.W(0)), o.Var(m.F(1)), o.Var(m.F(0)), o.Var(m.F(0))
			o.If(o.Gt(j, m.W(0x3988E)), func() {
				o.IfElse(o.Lt(j, m.W(0xBB67A)), func() {
					k.Set(m.W(1))
					bp.Set(m.F(1.5))
					dpH.Set(m.F(lpDpH1))
					dpL.Set(m.F(lpDpL1))
				}, func() {
					n.Set(o.Add(n.Get(), m.W(1)))
					iv.Set(o.Sub(iv.Get(), m.W(0x00100000)))
				})
			})
			a := m.setHi(ax.Get(), iv.Get())
			u := m.sub(a, bp.Get())
			v := m.div(m.F(1), m.add(a, bp.Get()))
			ss := m.mul(u, v)
			sH := m.setLo(ss, m.W(0))
			tH := o.Shl(o.Add(o.Add(o.Or(o.Sar(iv.Get(), 1), m.W(0x20000000)), m.W(0x00080000)), o.Shl(k.Get(), 18)), 32)
			tL := m.sub(a, m.sub(tH, bp.Get()))
			sL := m.mul(v, m.sub(m.sub(u, m.mul(sH, tH)), m.mul(sH, tL)))
			s2 := m.mul(ss, ss)
			r := m.mul(m.mul(s2, s2), m.poly(s2, lpL1, lpL2, lpL3, lpL4, lpL5, lpL6))
			r = m.add(r, m.mul(sL, m.add(sH, ss)))
			s2 = m.mul(sH, sH)
			tH = m.setLo(m.add(m.add(m.F(3), s2), r), m.W(0))
			tL = m.sub(r, m.sub(m.sub(tH, m.F(3)), s2))
			u = m.mul(sH, tH)
			v = m.add(m.mul(sL, tH), m.mul(tL, ss))
			pH := m.setLo(m.add(u, v), m.W(0))
			pL := m.sub(v, m.sub(pH, u))
			zH := m.mul(m.F(lpCpH), pH)
			zL := m.add(m.add(m.mul(m.F(lpCpL), pH), m.mul(pL, m.F(lpCp))), dpL.Get())
			t := o.I2F(n.Get())
			t1.Set(m.setLo(m.add(m.add(m.add(zH, zL), dpH.Get()), t), m.W(0)))
			t2.Set(m.sub(zL, m.sub(m.sub(m.sub(t1.Get(), t), dpH.Get()), zH)))
		})
		y1 := m.setLo(y, m.W(0))
		pL := m.add(m.mul(m.sub(y, y1), t1.Get()), m.mul(y, t2.Get()))
		pH := o.Var(m.mul(y1, t1.Get()))
		z := m.add(pL, pH.Get())
		j := m.hi(z)
		o.IfElse(o.Ge(j, m.W(0x40900000)), func() {
			o.If(o.Ne(z, o.Const(0x4090000000000000)), over)
			o.If(o.FGt(m.add(pL, m.F(lpOvt)), m.sub(z, pH.Get())), over)
		}, func() {
			o.If(o.Ge(o.And(j, m.W(0x7fffffff)), m.W(0x4090cc00)), func() {
				o.If(o.Ne(z, o.Const(0xc090cc0000000000)), under)
				o.If(o.FLe(pL, m.sub(z, pH.Get())), under)
			})
		})
		i := o.And(j, m.W(0x7fffffff))
		n := o.Var(m.W(0))
		o.If(o.Gt(i, m.W(0x3fe00000)), func() {
			k := o.Sub(o.Sar(i, 20), m.W(0x3ff))
			nj := o.Add(j, m.shrv(m.W(0x00100000), o.Add(k, m.W(1))))
			k = o.Sub(o.Sar(o.And(nj, m.W(0x7fffffff)), 20), m.W(0x3ff))
			t := o.Shl(o.And(nj, o.Xor(m.shrv(m.W(0x000fffff), k), m.W(-1))), 32)
			nv := m.shrv(o.Or(o.And(nj, m.W(0x000fffff)), m.W(0x00100000)), o.Sub(m.W(20), k))
			o.IfElse(o.Lt(j, m.W(0)), func() { n.Set(o.Sub(m.W(0), nv)) }, func() { n.Set(nv) })
			pH.Set(m.sub(pH.Get(), t))
		})
		t := m.setLo(m.add(pL, pH.Get()), m.W(0))
		u := m.mul(t, m.F(lpLg2H))
		v := m.add(m.mul(m.sub(pL, m.sub(t, pH.Get())), m.F(lpLg2)), m.mul(t, m.F(lpLg2L)))
		z = m.add(u, v)
		w := m.sub(v, m.sub(z, u))
		t = m.mul(z, z)
		t1v := m.sub(z, m.mul(t, m.poly(t, lpP1, lpP2, lpP3, lpP4, lpP5)))
		r := m.div(m.mul(z, t1v), m.sub(m.sub(t1v, m.F(2)), m.add(w, m.mul(z, w))))
		z = m.sub(m.F(1), m.sub(r, z))
		hz := o.Add(m.hi(z), o.Shl(n.Get(), 20))
		o.If(o.Le(o.Sar(hz, 20), m.W(0)), func() {
			ret(m.mul(s.Get(), m.mul(m.mul(z, m.twoPow(o.Add(n.Get(), m.W(lpScale)))), m.F(0x1p-600))))
		})
		ret(m.mul(s.Get(), m.setHi(z, hz)))
	})
}

// LegacyPow is x**y as V8's own pow computes it, the Go of M.LegacyPow: every product its own
// rounding, as the C has it.
func LegacyPow(x, y float64) float64 {
	hx, lx := words(x)
	hy, ly := words(y)
	ix, iy := hx&0x7fffffff, hy&0x7fffffff
	switch {
	case iy == 0 && ly == 0:
		return 1
	case math.Float64bits(x)&^(1<<63) > powInfBits || math.Float64bits(y)&^(1<<63) > powInfBits:
		return x + y
	}
	yisint := 0
	if hx < 0 {
		yisint = checkint(y)
	}
	if ly == 0 {
		switch {
		case iy == 0x7ff00000:
			switch {
			case ix == 0x3ff00000 && lx == 0:
				return y - y
			case ix >= 0x3ff00000:
				if hy >= 0 {
					return y
				}
				return 0
			case hy < 0:
				return -y
			}
			return 0
		case iy == 0x3ff00000:
			if hy < 0 {
				return 1 / x
			}
			return x
		case hy == 0x40000000:
			return x * x
		case hy == 0x3fe00000 && hx >= 0:
			return math.Sqrt(x)
		}
	}
	ax := math.Abs(x)
	if lx == 0 && (ix == 0x7ff00000 || ix == 0 || ix == 0x3ff00000) {
		z := ax
		if hy < 0 {
			z = 1 / z
		}
		if hx < 0 {
			if ix == 0x3ff00000 && yisint == 0 {
				return nan
			}
			if yisint == 1 {
				z = -z
			}
		}
		return z
	}
	if hx < 0 && yisint == 0 {
		return nan
	}
	s := 1.0
	if hx < 0 && yisint == 1 {
		s = -1
	}
	var t1, t2 float64
	if iy > 0x41e00000 {
		if iy > 0x43f00000 {
			if ix <= 0x3fefffff == (hy < 0) {
				return inf
			}
			return 0
		}
		if ix < 0x3fefffff {
			if hy < 0 {
				return s * inf
			}
			return s * 0
		}
		if ix > 0x3ff00000 {
			if hy > 0 {
				return s * inf
			}
			return s * 0
		}
		t := ax - 1
		w := float64(t*t) * (0.5 - float64(t*(0.3333333333333333333333-float64(t*0.25))))
		u := float64(lpIvln2H * t)
		v := float64(t*lpIvln2L) - float64(w*lpIvln2)
		t1 = setLo(u+v, 0)
		t2 = v - (t1 - u)
	} else {
		n := int32(0)
		if ix < 0x00100000 {
			ax *= lpTwo53
			n = -53
			ix, _ = words(ax)
		}
		n += ix>>20 - 0x3ff
		j := ix & 0x000fffff
		ix = j | 0x3ff00000
		k, bp, dpH, dpL := int32(0), 1.0, 0.0, 0.0
		switch {
		case j <= 0x3988E:
		case j < 0xBB67A:
			k, bp, dpH, dpL = 1, 1.5, lpDpH1, lpDpL1
		default:
			n++
			ix -= 0x00100000
		}
		ax = setHi(ax, ix)
		u := ax - bp
		v := 1 / (ax + bp)
		ss := float64(u * v)
		sH := setLo(ss, 0)
		tH := setHi(0, (ix>>1|0x20000000)+0x00080000+k<<18)
		tL := ax - (tH - bp)
		sL := v * ((u - float64(sH*tH)) - float64(sH*tL))
		s2 := ss * ss
		r := float64(float64(s2*s2) * (lpL1 + float64(s2*(lpL2+float64(s2*(lpL3+float64(s2*(lpL4+float64(s2*(lpL5+float64(s2*lpL6)))))))))))
		r += float64(sL * (sH + ss))
		s2 = float64(sH * sH)
		tH = setLo(3+s2+r, 0)
		tL = r - ((tH - 3) - s2)
		u = float64(sH * tH)
		v = float64(sL*tH) + float64(tL*ss)
		pH := setLo(u+v, 0)
		pL := v - (pH - u)
		zH := float64(lpCpH * pH)
		zL := float64(lpCpL*pH) + float64(pL*lpCp) + dpL
		t := float64(n)
		t1 = setLo(((zH+zL)+dpH)+t, 0)
		t2 = zL - (((t1 - t) - dpH) - zH)
	}
	y1 := setLo(y, 0)
	pL := float64((y-y1)*t1) + float64(y*t2)
	pH := float64(y1 * t1)
	z := pL + pH
	j, _ := words(z)
	if j >= 0x40900000 {
		if math.Float64bits(z) != 0x4090000000000000 || pL+lpOvt > z-pH {
			return s * inf
		}
	} else if j&0x7fffffff >= 0x4090cc00 {
		if math.Float64bits(z) != 0xc090cc0000000000 || pL <= z-pH {
			return s * 0
		}
	}
	i := j & 0x7fffffff
	n := int32(0)
	if i > 0x3fe00000 {
		k := i>>20 - 0x3ff
		nj := j + 0x00100000>>(k+1)
		k = nj&0x7fffffff>>20 - 0x3ff
		pH -= setHi(0, nj&^(0x000fffff>>k))
		n = (nj&0x000fffff | 0x00100000) >> (20 - k)
		if j < 0 {
			n = -n
		}
	}
	t := setLo(pL+pH, 0)
	u := float64(t * lpLg2H)
	v := float64((pL-(t-pH))*lpLg2) + float64(t*lpLg2L)
	z = u + v
	w := v - (z - u)
	t = z * z
	t1 = z - float64(t*(lpP1+float64(t*(lpP2+float64(t*(lpP3+float64(t*(lpP4+float64(t*lpP5)))))))))
	r := float64(z*t1) / ((t1 - 2) - (w + float64(z*w)))
	z = 1 - (r - z)
	hz, _ := words(z)
	hz += int32(uint32(n) << 20)
	if hz>>20 <= 0 {
		return s * (z * math.Float64frombits(uint64(0x3ff+n+lpScale)<<52) * 0x1p-600)
	}
	return s * setHi(z, hz)
}

// words are the high word of x, signed, and its low word (EXTRACT_WORDS).
func words(x float64) (int32, uint32) {
	b := math.Float64bits(x)
	return int32(b >> 32), uint32(b)
}

// setHi and setLo are SET_HIGH_WORD and SET_LOW_WORD of x.
func setHi(x float64, h int32) float64 {
	return math.Float64frombits(math.Float64bits(x)&0xffffffff | uint64(uint32(h))<<32)
}

func setLo(x float64, l uint32) float64 {
	return math.Float64frombits(math.Float64bits(x)&^0xffffffff | uint64(l))
}

// checkint is M.checkint of the bits of y: 0 for no integer, 1 for an odd one, 2 for an even one.
func checkint(y float64) int {
	iy := math.Float64bits(y)
	e := int(iy >> 52 & 0x7ff)
	switch {
	case e < 0x3ff:
		return 0
	case e > 0x3ff+52:
		return 2
	}
	bit := uint64(1) << (0x3ff + 52 - e)
	switch {
	case iy&(bit-1) != 0:
		return 0
	case iy&bit != 0:
		return 1
	}
	return 2
}
