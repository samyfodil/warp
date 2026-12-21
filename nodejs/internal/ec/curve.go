// Package ec is OpenSSL 3.0's elliptic curves: its built-in curves (crypto/ec/ec_curve.c) and those
// explicit parameters give, over prime fields, y² = x³ + ax + b, and over binary fields,
// y² + xy = x³ + ax² + b, with the point encodings, scalar multiplication and ECDSA OpenSSL has for
// them. Multiplying a secret scalar takes the same operations whatever its value, as OpenSSL's
// ladder does.
package ec

import (
	"bytes"
	"math/big"
	"sync"
)

// curveData is a curve as ec_curve.c holds it.
type curveData struct {
	NID                         int
	Name, OID                   string // short name, and the OID's encoded content
	Binary                      bool
	Cofactor, SeedLen, ParamLen int
	Data                        string
}

// Curve is an EC_GROUP: a built-in curve, or one explicit parameters give (NID 0).
type Curve struct {
	NID  int
	Name string // OBJ_nid2sn's; "" for a curve of explicit parameters
	OID  string // the object identifier's DER content
	// Binary is whether the field is GF(2^m) (NID_X9_62_characteristic_two_field), not GF(p).
	Binary bool
	// P is a prime field's p, or a binary field's reduction polynomial, bit i the coefficient of
	// x^i. A, B are the curve's coefficients, Gx, Gy its base point, N the base point's order, H
	// the cofactor (0 when unknown); Seed is the seed the curve was made from (nil for none).
	P, A, B, Gx, Gy, N, H *big.Int
	Seed                  []byte
	// FieldLen is a coordinate's length in bytes, Degree EC_GROUP_get_degree's: p's bits, or m.
	FieldLen, Degree int

	pf     *primeField
	bf     *binaryField
	a, b   fe // a prime curve's a and b in Montgomery form
	ba, bb fe // a binary curve's a and b
	card   *big.Int
	ladder int
	// paramLen is a built-in curve's: the bytes each of its parameters is padded to.
	paramLen int
}

var curves = sync.OnceValue(func() []*Curve {
	out := make([]*Curve, len(builtinCurves))
	for i := range builtinCurves {
		out[i] = newBuiltin(&builtinCurves[i])
	}
	return out
})

// Curves is EC_get_builtin_curves: every built-in curve, in OpenSSL's order.
func Curves() []*Curve { return curves() }

// ByNID is EC_GROUP_new_by_curve_name's curve, nil for a NID no curve has.
func ByNID(nid int) *Curve {
	for _, c := range curves() {
		if c.NID == nid {
			return c
		}
	}
	return nil
}

// ByName is the curve whose short name is name, nil for none.
func ByName(name string) *Curve {
	for _, c := range curves() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// ByOID is the curve whose object identifier has the DER content oid, nil for none.
func ByOID(oid string) *Curve {
	if oid == "" {
		return nil
	}
	for _, c := range curves() {
		if c.OID == oid {
			return c
		}
	}
	return nil
}

func newBuiltin(d *curveData) *Curve {
	data := []byte(d.Data)
	param := func(i int) *big.Int {
		off := d.SeedLen + i*d.ParamLen
		return new(big.Int).SetBytes(data[off : off+d.ParamLen])
	}
	c, err := NewCurve(d.Binary, param(0), param(1), param(2))
	if err != nil {
		panic("ec: " + d.Name + ": " + err.Error())
	}
	c.NID, c.Name, c.OID, c.paramLen = d.NID, d.Name, d.OID, d.ParamLen
	if d.SeedLen > 0 {
		c.Seed = data[:d.SeedLen]
	}
	if err := c.SetGenerator(Point{X: param(3), Y: param(4)}, param(5), big.NewInt(int64(d.Cofactor))); err != nil {
		panic("ec: " + d.Name + ": " + err.Error())
	}
	return c
}

// NewCurve is EC_GROUP_new_curve_GFp (OpenSSL's Montgomery method) or EC_GROUP_new_curve_GF2m:
// the curve of a and b, reduced, over the field of p, a prime field's prime or a binary field's
// reduction polynomial, a trinomial or a pentanomial. It has no generator yet.
func NewCurve(binary bool, p, a, b *big.Int) (*Curve, error) {
	c := &Curve{Binary: binary, P: new(big.Int).Set(p)}
	if binary {
		if p.BitLen()-1 > MaxFieldBits {
			return nil, ErrFieldTooLarge
		}
		if terms(p) != 3 && terms(p) != 5 {
			return nil, ErrUnsupportedField
		}
		c.Degree = p.BitLen() - 1
		c.bf = newBinaryField(c.P)
		g := gf2{c.bf}
		c.A, c.B = g.mod(a), g.mod(b)
		c.bf.fromBig(&c.ba, c.A)
		c.bf.fromBig(&c.bb, c.B)
	} else {
		if p.BitLen() > MaxFieldBits {
			return nil, ErrFieldTooLarge
		}
		// BN_MONT_CTX_set inverts 2^64 modulo p's low word: none for an even p, and a division by
		// zero for a low word of 0.
		switch {
		case p.Sign() > 0 && p.Bits()[0] == 0:
			return nil, ErrDivByZero
		case p.Bit(0) == 0:
			return nil, ErrNoInverse
		case p.BitLen() <= 2:
			return nil, ErrInvalidField
		}
		c.Degree = p.BitLen()
		c.pf = newPrimeField(c.P)
		c.A, c.B = new(big.Int).Mod(a, p), new(big.Int).Mod(b, p)
		c.pf.toMont(&c.a, c.A)
		c.pf.toMont(&c.b, c.B)
	}
	c.FieldLen = (c.Degree + 7) / 8
	return c, nil
}

func terms(p *big.Int) int {
	n := 0
	for i := range p.BitLen() {
		n += int(p.Bit(i))
	}
	return n
}

// SetGenerator is EC_GROUP_set_generator: g of order n, the cofactor h, or the one
// ec_guess_cofactor finds for a nil or zero h (0 when n is too small to tell it).
func (c *Curve) SetGenerator(g Point, n, h *big.Int) error {
	if n.Cmp(big.NewInt(1)) <= 0 || n.BitLen() > c.P.BitLen()+1 {
		return ErrInvalidGroupOrder
	}
	if h != nil && h.Sign() < 0 {
		return ErrUnknownCofactor
	}
	c.Gx, c.Gy, c.N = g.X, g.Y, new(big.Int).Set(n)
	if h != nil && h.Sign() != 0 {
		c.H = new(big.Int).Set(h)
	} else {
		c.H = c.guessCofactor()
	}
	c.card = new(big.Int).Mul(c.N, c.H)
	// ec_scalar_mul_ladder walks the bits of k + h·n or k + 2h·n, whichever has one bit more than
	// the cardinality h·n.
	c.ladder = c.card.BitLen() + 1
	return nil
}

// guessCofactor is ec_guess_cofactor: ⌊(q + 1 + n/2)/n⌋ for the field's q elements, 0 for an order
// of too few bits to tell it by the Hasse bound.
func (c *Curve) guessCofactor() *big.Int {
	if c.N.BitLen() <= (c.P.BitLen()+1)/2+3 {
		return new(big.Int)
	}
	q := new(big.Int).Set(c.P)
	if c.Binary {
		q = new(big.Int).Lsh(big.NewInt(1), uint(c.P.BitLen()-1))
	}
	h := new(big.Int).Rsh(c.N, 1)
	h.Add(h, q).Add(h, big.NewInt(1))
	return h.Quo(h, c.N)
}

// Builtin is ossl_ec_curve_nid_from_params: the first built-in curve whose field, coefficients,
// generator and order are c's, and whose cofactor and seed are when c has them; nil for none.
func (c *Curve) Builtin() *Curve {
	paramLen := max((c.N.BitLen()+7)/8, (c.P.BitLen()+7)/8)
	for _, b := range curves() {
		if b.Binary != c.Binary || b.paramLen != paramLen || c.NID > 0 && c.NID != b.NID ||
			c.H.Sign() != 0 && c.H.Cmp(b.H) != 0 ||
			len(b.Seed) != 0 && len(c.Seed) != 0 && !bytes.Equal(b.Seed, c.Seed) {
			continue
		}
		if c.P.Cmp(b.P) == 0 && c.A.Cmp(b.A) == 0 && c.B.Cmp(b.B) == 0 && c.Gx.Cmp(b.Gx) == 0 &&
			c.Gy.Cmp(b.Gy) == 0 && c.N.Cmp(b.N) == 0 {
			return b
		}
	}
	return nil
}

func (c *Curve) cardinality() *big.Int { return c.card }

// Discriminant is EC_GROUP_check_discriminant: false for a singular curve, b = 0 for a binary one,
// and for a prime one a = b = 0 or 4a³ + 27b² ≡ 0 with b nonzero.
func (c *Curve) Discriminant() bool {
	switch {
	case c.Binary, c.A.Sign() == 0:
		return c.B.Sign() != 0
	case c.B.Sign() == 0:
		return true
	}
	a3 := new(big.Int).Exp(c.A, big.NewInt(3), c.P)
	b2 := new(big.Int).Exp(c.B, big.NewInt(2), c.P)
	d := a3.Lsh(a3, 2).Add(a3, b2.Mul(b2, big.NewInt(27)))
	return d.Mod(d, c.P).Sign() != 0
}
