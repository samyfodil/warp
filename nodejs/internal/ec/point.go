package ec

import (
	"math/big"
	"math/bits"
)

// Point is an affine point; a nil X is the point at infinity.
type Point struct{ X, Y *big.Int }

func (p Point) Infinity() bool { return p.X == nil }

// Error is an EC reason OpenSSL raises (EC_R_*).
type Error string

func (e Error) Error() string { return string(e) }

const (
	ErrBufferTooSmall      Error = "buffer too small"
	ErrInvalidEncoding     Error = "invalid encoding"
	ErrNotOnCurve          Error = "point is not on curve"
	ErrInvalidCompressed   Error = "invalid compressed point"
	ErrInvalidCompressBit  Error = "invalid compression bit"
	ErrPointAtInfinity     Error = "point at infinity"
	ErrInvalidPrivateKey   Error = "invalid private key"
	ErrBadSignature        Error = "bad signature"
	ErrRandomNumberFailure Error = "random number generation failed"
	// ErrBNLib is ERR_R_BN_LIB, which ECDSA raises when it cannot invert modulo the order: an
	// order with a factor of 2, for which OpenSSL sets no Montgomery context.
	ErrBNLib             Error = "BN lib"
	ErrInvalidField      Error = "invalid field"
	ErrUnsupportedField  Error = "unsupported field"
	ErrFieldTooLarge     Error = "field too large"
	ErrInvalidGroupOrder Error = "invalid group order"
	ErrUnknownCofactor   Error = "unknown cofactor"
	// ErrNoInverse is BN_MONT_CTX_set's failure for an even prime: BN_R_NO_INVERSE, then
	// ERR_R_BN_LIB.
	ErrNoInverse Error = "no inverse"
	// ErrDivByZero is BN_MONT_CTX_set's failure for a prime of low word 0: BN_R_DIV_BY_ZERO,
	// then ERR_R_BN_LIB.
	ErrDivByZero Error = "div by zero"
)

// The point conversion forms of POINT_CONVERSION_*.
const (
	Compressed   = 2
	Uncompressed = 4
	Hybrid       = 6
)

// G is the base point.
func (c *Curve) G() Point { return Point{X: c.Gx, Y: c.Gy} }

// Neg is -P: (x, -y) on a prime curve, (x, x + y) on a binary one.
func (c *Curve) Neg(p Point) Point {
	if p.Infinity() {
		return p
	}
	if c.Binary {
		return Point{X: p.X, Y: new(big.Int).Xor(p.X, p.Y)}
	}
	y := new(big.Int).Neg(p.Y)
	return Point{X: p.X, Y: y.Mod(y, c.P)}
}

// IsOnCurve is EC_POINT_is_on_curve of an affine point.
func (c *Curve) IsOnCurve(p Point) bool {
	if p.Infinity() {
		return true
	}
	if c.Binary {
		g := gf2{c.bf}
		// y² + xy = x³ + ax² + b
		x2 := g.sqr(p.X)
		lhs := new(big.Int).Xor(g.sqr(p.Y), g.mul(p.X, p.Y))
		rhs := new(big.Int).Xor(g.mul(x2, p.X), g.mul(c.A, x2))
		return lhs.Cmp(rhs.Xor(rhs, c.B)) == 0
	}
	y2 := new(big.Int).Mul(p.Y, p.Y)
	return y2.Mod(y2, c.P).Cmp(c.rhs(p.X)) == 0
}

// rhs is x³ + ax + b mod p.
func (c *Curve) rhs(x *big.Int) *big.Int {
	r := new(big.Int).Mul(x, x)
	r.Add(r, c.A).Mul(r, x).Add(r, c.B)
	return r.Mod(r, c.P)
}

// Add is P + Q, for public points.
func (c *Curve) Add(p, q Point) Point {
	if c.Binary {
		return c.addAffineB(p, q)
	}
	return c.addAffineP(p, q)
}

// Decode is EC_POINT_oct2point: the point buf encodes, a point of the curve.
func (c *Curve) Decode(buf []byte) (Point, error) {
	if len(buf) == 0 {
		return Point{}, ErrBufferTooSmall
	}
	form, yBit := buf[0]&^1, uint(buf[0]&1)
	switch {
	case form != 0 && form != Compressed && form != Uncompressed && form != Hybrid,
		(form == 0 || form == Uncompressed) && yBit == 1:
		return Point{}, ErrInvalidEncoding
	case form == 0:
		if len(buf) != 1 {
			return Point{}, ErrInvalidEncoding
		}
		return Point{}, nil
	}
	want := 1 + 2*c.FieldLen
	if form == Compressed {
		want = 1 + c.FieldLen
	}
	if len(buf) != want {
		return Point{}, ErrInvalidEncoding
	}
	x := new(big.Int).SetBytes(buf[1 : 1+c.FieldLen])
	if !c.inField(x) {
		return Point{}, ErrInvalidEncoding
	}
	if form == Compressed {
		return c.decompress(x, yBit)
	}
	y := new(big.Int).SetBytes(buf[1+c.FieldLen:])
	if !c.inField(y) {
		return Point{}, ErrInvalidEncoding
	}
	if form == Hybrid && c.yBit(x, y) != yBit {
		return Point{}, ErrInvalidEncoding
	}
	p := Point{X: x, Y: y}
	if !c.IsOnCurve(p) {
		return Point{}, ErrNotOnCurve
	}
	return p, nil
}

func (c *Curve) inField(x *big.Int) bool {
	if c.Binary {
		return x.BitLen() <= c.Degree
	}
	return x.Cmp(c.P) < 0
}

// yBit is the bit a compressed or hybrid encoding gives y: y's lowest on a prime curve, y/x's on a
// binary one (0 for x 0).
func (c *Curve) yBit(x, y *big.Int) uint {
	if !c.Binary {
		return y.Bit(0)
	}
	if x.Sign() == 0 {
		return 0
	}
	g := gf2{c.bf}
	return g.mul(y, g.inv(x)).Bit(0)
}

// decompress is EC_POINT_set_compressed_coordinates.
func (c *Curve) decompress(x *big.Int, yBit uint) (Point, error) {
	if c.Binary {
		g := gf2{c.bf}
		if x.Sign() == 0 {
			return Point{X: x, Y: g.sqrt(c.B)}, nil
		}
		// z² + z = x + a + b/x², y = xz
		t := g.mul(c.B, g.inv(g.sqr(x)))
		t.Xor(t, c.A).Xor(t, x)
		z, ok := g.solveQuad(t)
		if !ok {
			return Point{}, ErrInvalidCompressed
		}
		y := g.mul(x, z)
		if z.Bit(0) != yBit {
			y.Xor(y, x)
		}
		return Point{X: x, Y: y}, nil
	}
	y, err := modSqrt(c.rhs(x), c.P)
	switch {
	case err == errNotASquare:
		return Point{}, ErrInvalidCompressed
	case err != nil:
		return Point{}, err
	}
	if y.Bit(0) != yBit {
		if y.Sign() == 0 {
			// ossl_ec_GFp_simple_set_compressed_coordinates tells the two apart by x's symbol.
			if big.Jacobi(x, c.P) == 1 {
				return Point{}, ErrInvalidCompressBit
			}
			return Point{}, ErrInvalidCompressed
		}
		y.Sub(c.P, y)
	}
	return Point{X: x, Y: y}, nil
}

// Encode is EC_POINT_point2oct in form: a lone 0 for the point at infinity.
func (c *Curve) Encode(p Point, form int) []byte {
	if p.Infinity() {
		return []byte{0}
	}
	n := 1 + c.FieldLen
	if form != Compressed {
		n += c.FieldLen
	}
	out := make([]byte, n)
	out[0] = byte(form)
	if form != Uncompressed {
		out[0] |= byte(c.yBit(p.X, p.Y))
	}
	p.X.FillBytes(out[1 : 1+c.FieldLen])
	if form != Compressed {
		p.Y.FillBytes(out[1+c.FieldLen:])
	}
	return out
}

// Mul is k·P (EC_POINT_mul of one point), k big-endian: OpenSSL's ladder, its operations the same
// whatever k is.
func (c *Curve) Mul(p Point, k []byte) (Point, error) {
	if p.Infinity() {
		return p, nil
	}
	if c.H.Sign() == 0 {
		// ossl_ec_wNAF_mul takes the ladder only with a known cofactor: otherwise k·P plainly,
		// its operations depending on k.
		r := Point{}
		n := new(big.Int).SetBytes(k)
		for i := n.BitLen() - 1; i >= 0; i-- {
			r = c.Add(r, r)
			if n.Bit(i) == 1 {
				r = c.Add(r, p)
			}
		}
		return r, nil
	}
	padded := c.pad(k)
	if c.Binary {
		return c.mulB(p, padded)
	}
	return c.mulP(p, padded)
}

// BaseMul is k·G.
func (c *Curve) BaseMul(k []byte) (Point, error) { return c.Mul(c.G(), k) }

// pad is ossl_ec_scalar_mul_ladder's scalar: k mod h·n when it has more bits than h·n, then
// k + h·n or k + 2h·n, whichever has bit ladder-1 set, ladder bits, big-endian. The sums and the
// choice take the same operations whatever k is.
func (c *Curve) pad(k []byte) []byte {
	card := c.cardinality()
	cardBits := card.BitLen()
	if n := new(big.Int).SetBytes(k); n.BitLen() > cardBits {
		k = n.Mod(n, card).Bytes()
	}
	w := (cardBits + 1 + 63) / 64
	kl := make([]uint64, w)
	// Bytes past w words are leading zeros: k has no more bits than h·n.
	for i := range min(len(k), 8*w) {
		kl[i/8] |= uint64(k[len(k)-1-i]) << (8 * (i % 8))
	}
	cl := make([]uint64, w)
	for i, word := range card.Bits() {
		cl[i] = uint64(word)
	}
	lambda, k2 := make([]uint64, w), make([]uint64, w)
	var c1, c2 uint64
	for i := range w {
		lambda[i], c1 = bits.Add64(kl[i], cl[i], c1)
		k2[i], c2 = bits.Add64(lambda[i], cl[i], c2)
	}
	use := -(lambda[cardBits/64] >> (cardBits % 64) & 1)
	out := make([]byte, 8*w)
	for i := range w {
		v := lambda[i]&use | k2[i]&^use
		for j := range 8 {
			out[len(out)-1-8*i-j] = byte(v >> (8 * j))
		}
	}
	return out
}

func (g gf2) sqrt(x *big.Int) *big.Int {
	// √x = x^(2^(m-1))
	r := new(big.Int).Set(x)
	for range g.f.m - 1 {
		r = g.sqr(r)
	}
	return r
}

func (g gf2) trace(x *big.Int) uint {
	t, s := new(big.Int).Set(x), new(big.Int).Set(x)
	for range g.f.m - 1 {
		s = g.sqr(s)
		t.Xor(t, s)
	}
	return t.Bit(0)
}

// solveQuad is BN_GF2m_mod_solve_quad_arr: a z with z² + z = a, false when there is none: the
// half-trace for an odd m, and for an even one IEEE 1363's construction from an element of trace 1.
func (g gf2) solveQuad(a *big.Int) (*big.Int, bool) {
	m := g.f.m
	var z *big.Int
	if m%2 == 1 {
		z = new(big.Int).Set(a)
		for range (m - 1) / 2 {
			z = g.sqr(g.sqr(z))
			z.Xor(z, a)
		}
	} else {
		rho := big.NewInt(2)
		for g.trace(rho) == 0 {
			rho = g.mul(rho, big.NewInt(2))
		}
		z = new(big.Int)
		w := new(big.Int).Set(rho)
		for range m - 1 {
			w2 := g.sqr(w)
			z = g.sqr(z)
			z.Xor(z, g.mul(w2, a))
			w = w2.Xor(w2, rho)
		}
	}
	check := g.sqr(z)
	if check.Xor(check, z).Cmp(a) != 0 {
		return nil, false
	}
	return z, true
}
