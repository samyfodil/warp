package ec

import (
	"errors"
	"math/big"
)

// ErrCannotInvert is EC_R_CANNOT_INVERT: the ladder's result has a coordinate the field cannot
// invert, as for a point of order 2.
var ErrCannotInvert = errors.New("cannot invert")

// xz is a ladder's point, x-only: (X:Z), Z = 0 the point at infinity.
type xz struct{ x, z fe }

// ladderPreP is ossl_ec_GFp_simple_ladder_pre without its blinding (λ = 1, the same projective
// point): r = 2P, s = P, for P = (px, ·) affine.
func (c *Curve) ladderPreP(r, s *xz, px *fe) {
	f := c.pf
	var t1, t2, t3, t4, t5 fe
	f.sqr(&t3, px)
	f.sub(&t4, &t3, &c.a)
	f.sqr(&t4, &t4)
	f.mul(&t5, px, &c.b)
	f.lshift(&t5, &t5, 3)
	f.sub(&r.x, &t4, &t5)
	f.add(&t1, &t3, &c.a)
	f.mul(&t2, px, &t1)
	f.add(&t2, &c.b, &t2)
	f.lshift(&r.z, &t2, 2)
	s.x, s.z = *px, f.one
}

// ladderStepP is ossl_ec_GFp_simple_ladder_step: s = r + s (their difference P), r = 2r.
func (c *Curve) ladderStepP(r, s *xz, px, b4 *fe) {
	f := c.pf
	var t0, t1, t3, t4, t5, t6 fe
	f.mul(&t6, &r.x, &s.x)
	f.mul(&t0, &r.z, &s.z)
	f.mul(&t4, &r.x, &s.z)
	f.mul(&t3, &r.z, &s.x)
	f.mul(&t5, &c.a, &t0)
	f.add(&t5, &t6, &t5)
	f.add(&t6, &t3, &t4)
	f.mul(&t5, &t6, &t5)
	f.sqr(&t0, &t0)
	f.mul(&t0, b4, &t0)
	f.lshift(&t5, &t5, 1)
	f.sub(&t3, &t4, &t3)
	f.sqr(&s.z, &t3)
	f.mul(&t4, &s.z, px)
	f.add(&t0, &t0, &t5)
	f.sub(&s.x, &t0, &t4)
	f.sqr(&t4, &r.x)
	f.sqr(&t5, &r.z)
	f.mul(&t6, &t5, &c.a)
	f.add(&t1, &r.x, &r.z)
	f.sqr(&t1, &t1)
	f.sub(&t1, &t1, &t4)
	f.sub(&t1, &t1, &t5)
	f.sub(&t3, &t4, &t6)
	f.sqr(&t3, &t3)
	f.mul(&t0, &t5, &t1)
	f.mul(&t0, b4, &t0)
	f.sub(&r.x, &t3, &t0)
	f.add(&t3, &t4, &t6)
	f.sqr(&t4, &t5)
	f.mul(&t4, &t4, b4)
	f.mul(&t1, &t1, &t3)
	f.lshift(&t1, &t1, 1)
	f.add(&r.z, &t4, &t1)
}

// ladderPostP is ossl_ec_GFp_simple_ladder_post: the affine r, from r and s = r + P.
func (c *Curve) ladderPostP(r, s *xz, px, py *fe) (Point, error) {
	f := c.pf
	if f.isZero(&r.z) == 1 {
		return Point{}, nil
	}
	if f.isZero(&s.z) == 1 {
		return c.Neg(Point{X: f.fromMont(px), Y: f.fromMont(py)}), nil
	}
	var t0, t1, t2, t3, t4, t5, t6 fe
	f.lshift(&t4, py, 1)
	f.mul(&t6, &r.x, &t4)
	f.mul(&t6, &s.z, &t6)
	f.mul(&t5, &r.z, &t6)
	f.lshift(&t1, &c.b, 1)
	f.mul(&t1, &s.z, &t1)
	f.sqr(&t3, &r.z)
	f.mul(&t2, &t3, &t1)
	f.mul(&t6, &r.z, &c.a)
	f.mul(&t1, px, &r.x)
	f.add(&t1, &t1, &t6)
	f.mul(&t1, &s.z, &t1)
	f.mul(&t0, px, &r.z)
	f.add(&t6, &r.x, &t0)
	f.mul(&t6, &t6, &t1)
	f.add(&t6, &t6, &t2)
	f.sub(&t0, &t0, &r.x)
	f.sqr(&t0, &t0)
	f.mul(&t0, &t0, &s.x)
	f.sub(&t0, &t6, &t0)
	f.mul(&t1, &s.z, &t4)
	f.mul(&t1, &t3, &t1)
	if f.isZero(&t1) == 1 {
		return Point{}, ErrCannotInvert
	}
	f.inv(&t1, &t1)
	var x, y fe
	f.mul(&x, &t5, &t1)
	f.mul(&y, &t0, &t1)
	return Point{X: f.fromMont(&x), Y: f.fromMont(&y)}, nil
}

func (c *Curve) cswapXZ(r, s *xz, bit uint64, n int) {
	cswap(&r.x, &s.x, bit, n)
	cswap(&r.z, &s.z, bit, n)
}

// mulP is ossl_ec_scalar_mul_ladder on a prime curve: k·P for the padded k, every bit's operations
// the same whatever it is.
func (c *Curve) mulP(pt Point, k []byte) (Point, error) {
	f := c.pf
	var px, py, b4 fe
	f.toMont(&px, pt.X)
	f.toMont(&py, pt.Y)
	f.lshift(&b4, &c.b, 2)
	var r, s xz
	c.ladderPreP(&r, &s, &px)
	pbit := uint64(1)
	for i := c.ladder - 2; i >= 0; i-- {
		kbit := bitAt(k, i) ^ pbit
		c.cswapXZ(&r, &s, kbit, f.n)
		c.ladderStepP(&r, &s, &px, &b4)
		pbit ^= kbit
	}
	c.cswapXZ(&r, &s, pbit, f.n)
	return c.ladderPostP(&r, &s, &px, &py)
}

// bitAt is bit i of the big-endian k (0 past its end).
func bitAt(k []byte, i int) uint64 {
	j := len(k) - 1 - i/8
	if j < 0 {
		return 0
	}
	return uint64(k[j]>>(i%8)) & 1
}

// invP is x⁻¹ mod p by Fermat's little theorem, as OpenSSL's Montgomery fields invert: explicit
// parameters need p only odd, and one not prime makes the inverse wrong, not the inversion fail.
func (c *Curve) invP(x *big.Int) *big.Int {
	x = new(big.Int).Mod(x, c.P)
	return x.Exp(x, new(big.Int).Sub(c.P, big.NewInt(2)), c.P)
}

// addAffineP is P + Q in affine coordinates, by the chord and tangent rules, for public points.
func (c *Curve) addAffineP(p, q Point) Point {
	switch {
	case p.Infinity():
		return q
	case q.Infinity():
		return p
	}
	P := c.P
	var l *big.Int
	if p.X.Cmp(q.X) == 0 {
		if s := new(big.Int).Add(p.Y, q.Y); s.Mod(s, P).Sign() == 0 {
			return Point{}
		}
		// λ = (3x² + a) / 2y
		num := new(big.Int).Mul(p.X, p.X)
		num.Mul(num, big.NewInt(3)).Add(num, c.A)
		den := new(big.Int).Lsh(p.Y, 1)
		l = num.Mul(num, c.invP(den))
	} else {
		num := new(big.Int).Sub(q.Y, p.Y)
		den := new(big.Int).Sub(q.X, p.X)
		l = num.Mul(num, c.invP(den))
	}
	l.Mod(l, P)
	x := new(big.Int).Mul(l, l)
	x.Sub(x, p.X).Sub(x, q.X).Mod(x, P)
	y := new(big.Int).Sub(p.X, x)
	y.Mul(y, l).Sub(y, p.Y).Mod(y, P)
	return Point{X: x, Y: y}
}
