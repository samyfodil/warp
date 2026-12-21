package ec

import "math/big"

// ladderPreB is ec_GF2m_simple_ladder_pre without its blinding: s = P, r = 2P, in López-Dahab
// x-only coordinates (X:Z).
func (c *Curve) ladderPreB(r, s *xz, px *fe) {
	f := c.bf
	s.x = *px
	s.z = fe{}
	s.z[0] = 1
	f.sqr(&r.z, px)
	f.sqr(&r.x, &r.z)
	f.add(&r.x, &r.x, &c.bb)
}

// ladderStepB is ec_GF2m_simple_ladder_step: s = r + s, r = 2r (mladd-2003-s).
func (c *Curve) ladderStepB(r, s *xz, px *fe) {
	f := c.bf
	var ry, sy fe
	f.mul(&ry, &r.z, &s.x)
	f.mul(&s.x, &r.x, &s.z)
	f.sqr(&sy, &r.z)
	f.sqr(&r.z, &r.x)
	f.add(&s.z, &ry, &s.x)
	f.sqr(&s.z, &s.z)
	f.mul(&s.x, &ry, &s.x)
	f.mul(&ry, &s.z, px)
	f.add(&s.x, &s.x, &ry)
	f.sqr(&ry, &r.z)
	f.mul(&r.z, &r.z, &sy)
	f.sqr(&sy, &sy)
	f.mul(&sy, &sy, &c.bb)
	f.add(&r.x, &ry, &sy)
}

// ladderPostB is ec_GF2m_simple_ladder_post: the affine r from r and s = r + P (López and Dahab's
// Mxy).
func (c *Curve) ladderPostB(r, s *xz, px, py *fe) (Point, error) {
	f := c.bf
	if f.isZero(&r.z) == 1 {
		return Point{}, nil
	}
	if f.isZero(&s.z) == 1 {
		return c.Neg(Point{X: f.toBig(px), Y: f.toBig(py)}), nil
	}
	var t0, t1, t2, rz fe
	f.mul(&t0, &r.z, &s.z)
	f.mul(&t1, px, &r.z)
	f.add(&t1, &r.x, &t1)
	f.mul(&t2, px, &s.z)
	f.mul(&rz, &r.x, &t2)
	f.add(&t2, &t2, &s.x)
	f.mul(&t1, &t1, &t2)
	f.sqr(&t2, px)
	f.add(&t2, py, &t2)
	f.mul(&t2, &t2, &t0)
	f.add(&t1, &t2, &t1)
	f.mul(&t2, px, &t0)
	if f.isZero(&t2) == 1 {
		return Point{}, ErrCannotInvert
	}
	f.inv(&t2, &t2)
	f.mul(&t1, &t1, &t2)
	var x, y fe
	f.mul(&x, &rz, &t2)
	f.add(&t2, px, &x)
	f.mul(&t2, &t2, &t1)
	f.add(&y, py, &t2)
	return Point{X: f.toBig(&x), Y: f.toBig(&y)}, nil
}

// mulB is ossl_ec_scalar_mul_ladder on a binary curve.
func (c *Curve) mulB(pt Point, k []byte) (Point, error) {
	f := c.bf
	var px, py fe
	f.fromBig(&px, pt.X)
	f.fromBig(&py, pt.Y)
	var r, s xz
	c.ladderPreB(&r, &s, &px)
	pbit := uint64(1)
	for i := c.ladder - 2; i >= 0; i-- {
		kbit := bitAt(k, i) ^ pbit
		c.cswapXZ(&r, &s, kbit, f.n)
		c.ladderStepB(&r, &s, &px)
		pbit ^= kbit
	}
	c.cswapXZ(&r, &s, pbit, f.n)
	return c.ladderPostB(&r, &s, &px, &py)
}

// gf2 is GF(2^m) arithmetic on big.Ints, field elements, for public points.
type gf2 struct{ f *binaryField }

func (g gf2) mul(x, y *big.Int) *big.Int {
	var a, b, z fe
	g.f.fromBig(&a, x)
	g.f.fromBig(&b, y)
	g.f.mul(&z, &a, &b)
	return g.f.toBig(&z)
}

func (g gf2) sqr(x *big.Int) *big.Int { return g.mul(x, x) }

// mod is BN_GF2m_mod_arr of a polynomial of any degree.
func (g gf2) mod(x *big.Int) *big.Int {
	r, t := new(big.Int).Set(x), new(big.Int)
	for r.BitLen() > g.f.m {
		r.Xor(r, t.Lsh(g.f.poly, uint(r.BitLen()-1-g.f.m)))
	}
	return r
}

// inv is x⁻¹ by the extended Euclidean algorithm over GF(2)[x], quicker than the field's
// constant-time inversion; x is public.
func (g gf2) inv(x *big.Int) *big.Int {
	u, v := new(big.Int).Set(x), new(big.Int).Set(g.f.poly)
	g1, g2 := big.NewInt(1), new(big.Int)
	t := new(big.Int)
	for u.BitLen() > 1 {
		j := u.BitLen() - v.BitLen()
		if j < 0 {
			u, v = v, u
			g1, g2 = g2, g1
			j = -j
		}
		u.Xor(u, t.Lsh(v, uint(j)))
		g1.Xor(g1, t.Lsh(g2, uint(j)))
	}
	return g1
}

// addAffineB is P + Q on y² + xy = x³ + ax² + b, for public points.
func (c *Curve) addAffineB(p, q Point) Point {
	switch {
	case p.Infinity():
		return q
	case q.Infinity():
		return p
	}
	g := gf2{c.bf}
	var l *big.Int
	if p.X.Cmp(q.X) == 0 {
		// -P = (x, x + y): Q = -P sums to infinity, as does doubling a point of x 0.
		if new(big.Int).Xor(p.X, p.Y).Cmp(q.Y) == 0 || p.X.Sign() == 0 {
			return Point{}
		}
		// λ = x + y/x, x₃ = λ² + λ + a, y₃ = x² + (λ + 1)x₃
		l = new(big.Int).Xor(p.X, g.mul(p.Y, g.inv(p.X)))
		x := new(big.Int).Xor(g.sqr(l), l)
		x.Xor(x, c.A)
		y := new(big.Int).Xor(l, big.NewInt(1))
		y = g.mul(y, x)
		y.Xor(y, g.sqr(p.X))
		return Point{X: x, Y: y}
	}
	// λ = (y₁ + y₂)/(x₁ + x₂), x₃ = λ² + λ + x₁ + x₂ + a, y₃ = λ(x₁ + x₃) + x₃ + y₁
	dx := new(big.Int).Xor(p.X, q.X)
	l = g.mul(new(big.Int).Xor(p.Y, q.Y), g.inv(dx))
	x := new(big.Int).Xor(g.sqr(l), l)
	x.Xor(x, dx).Xor(x, c.A)
	y := g.mul(l, new(big.Int).Xor(p.X, x))
	y.Xor(y, x).Xor(y, p.Y)
	return Point{X: x, Y: y}
}
