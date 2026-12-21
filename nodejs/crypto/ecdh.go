package crypto

import (
	"crypto/ecdh"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"io"
	"math/big"
	"sync"
)

// Elliptic curve points and keys as OpenSSL 3.0's EC_POINT and EC_KEY have them, for node's ECDH.

// ecCurve is a named curve y² = x³ + ax + b over GF(p), its base point G of order n.
type ecCurve struct {
	name           string // OpenSSL's short name
	p, a, b, n     *big.Int
	gx, gy         *big.Int
	ecdh           ecdh.Curve // crypto/ecdh's implementation of the curve
	fieldLen, bits int        // p's length in bytes, and in bits (EC_GROUP_get_degree)
}

// ecPoint is an affine point; a nil x is the point at infinity.
type ecPoint struct{ x, y *big.Int }

func (pt ecPoint) infinity() bool { return pt.x == nil }

const (
	pointCompressed   = 2
	pointUncompressed = 4
	pointHybrid       = 6
)

var errPoint = errors.New("invalid EC point")

var ecCurves = sync.OnceValue(func() map[string]*ecCurve {
	m := map[string]*ecCurve{}
	for _, c := range []struct {
		name string
		std  elliptic.Curve
		ecdh ecdh.Curve
	}{{"prime256v1", elliptic.P256(), ecdh.P256()}, {"secp384r1", elliptic.P384(), ecdh.P384()},
		{"secp521r1", elliptic.P521(), ecdh.P521()}} {
		params := c.std.Params()
		m[c.name] = &ecCurve{name: c.name, p: params.P, a: new(big.Int).Sub(params.P, big.NewInt(3)), b: params.B,
			n: params.N, gx: params.Gx, gy: params.Gy, ecdh: c.ecdh, fieldLen: (params.BitSize + 7) / 8, bits: params.BitSize}
	}
	return m
})

// curveByName is the curve OBJ_sn2nid and EC_GROUP_new_by_curve_name find for name.
func curveByName(name string) *ecCurve { return ecCurves()[name] }

// rhs is x³ + ax + b mod p.
func (c *ecCurve) rhs(x *big.Int) *big.Int {
	r := new(big.Int).Mul(x, x)
	r.Add(r, c.a).Mul(r, x).Add(r, c.b)
	return r.Mod(r, c.p)
}

func (c *ecCurve) onCurve(x, y *big.Int) bool {
	y2 := new(big.Int).Mul(y, y)
	return y2.Mod(y2, c.p).Cmp(c.rhs(x)) == 0
}

// decodePoint is EC_POINT_oct2point (ossl_ec_GFp_simple_oct2point).
func (c *ecCurve) decodePoint(buf []byte) (ecPoint, error) {
	if len(buf) == 0 {
		return ecPoint{}, errPoint
	}
	form, yBit := buf[0]&^1, uint(buf[0]&1)
	switch {
	case form != 0 && form != pointCompressed && form != pointUncompressed && form != pointHybrid,
		(form == 0 || form == pointUncompressed) && yBit == 1:
		return ecPoint{}, errPoint
	case form == 0:
		if len(buf) != 1 {
			return ecPoint{}, errPoint
		}
		return ecPoint{}, nil
	}
	want := 1 + 2*c.fieldLen
	if form == pointCompressed {
		want = 1 + c.fieldLen
	}
	if len(buf) != want {
		return ecPoint{}, errPoint
	}
	x := new(big.Int).SetBytes(buf[1 : 1+c.fieldLen])
	if x.Cmp(c.p) >= 0 {
		return ecPoint{}, errPoint
	}
	if form == pointCompressed {
		y := new(big.Int).ModSqrt(c.rhs(x), c.p)
		if y == nil || (y.Sign() == 0 && yBit == 1) {
			return ecPoint{}, errPoint
		}
		if y.Bit(0) != yBit {
			y.Sub(c.p, y)
		}
		return ecPoint{x, y}, nil
	}
	y := new(big.Int).SetBytes(buf[1+c.fieldLen:])
	if y.Cmp(c.p) >= 0 || (form == pointHybrid && y.Bit(0) != yBit) || !c.onCurve(x, y) {
		return ecPoint{}, errPoint
	}
	return ecPoint{x, y}, nil
}

// encodePoint is EC_POINT_point2oct in form: a lone 0 for the point at infinity.
func (c *ecCurve) encodePoint(pt ecPoint, form int) []byte {
	if pt.infinity() {
		return []byte{0}
	}
	n := 1 + c.fieldLen
	if form != pointCompressed {
		n += c.fieldLen
	}
	out := make([]byte, n)
	out[0] = byte(form)
	if form != pointUncompressed {
		out[0] |= byte(pt.y.Bit(0))
	}
	pt.x.FillBytes(out[1 : 1+c.fieldLen])
	if form != pointCompressed {
		pt.y.FillBytes(out[1+c.fieldLen:])
	}
	return out
}

// privateKey is k as crypto/ecdh's private key, for a k in [1, n).
func (c *ecCurve) privateKey(k *big.Int) (*ecdh.PrivateKey, error) {
	return c.ecdh.NewPrivateKey(k.FillBytes(make([]byte, (c.n.BitLen()+7)/8)))
}

// mulBase is kG, for a k in [1, n).
func (c *ecCurve) mulBase(k *big.Int) (ecPoint, error) {
	priv, err := c.privateKey(k)
	if err != nil {
		return ecPoint{}, err
	}
	return c.decodePoint(priv.PublicKey().Bytes())
}

// sharedX is the x coordinate of k·peer, (bits+7)/8 bytes, for a k in [1, n) (ECDH_compute_key).
func (c *ecCurve) sharedX(k *big.Int, peer ecPoint) ([]byte, error) {
	if peer.infinity() {
		return nil, errPoint
	}
	priv, err := c.privateKey(k)
	if err != nil {
		return nil, err
	}
	pub, err := c.ecdh.NewPublicKey(c.encodePoint(peer, pointUncompressed))
	if err != nil {
		return nil, err
	}
	return priv.ECDH(pub)
}

// ecdhState is an EC_KEY of node's ECDH: its curve and keys, either key unset (nil).
type ecdhState struct {
	c    *ecCurve
	priv *big.Int
	pub  *ecPoint
}

// validPrivate is ECDH::IsKeyValidForCurve: k in [1, n).
func (s *ecdhState) validPrivate(k *big.Int) bool {
	return k.Sign() > 0 && k.Cmp(s.c.n) < 0
}

// generateKeys is EC_KEY_generate_key: a new private key and its public key.
func (s *ecdhState) generateKeys(rnd io.Reader) error {
	for {
		k, err := rand.Int(rnd, s.c.n)
		if err != nil {
			return err
		}
		if k.Sign() == 0 {
			continue
		}
		pub, err := s.c.mulBase(k)
		if err != nil {
			return err
		}
		s.priv, s.pub = k, &pub
		return nil
	}
}

// checkKey is EC_KEY_check_key: a public key that is a point of order n, and a private key in
// [1, n) whose public key it is.
func (s *ecdhState) checkKey() bool {
	if s.pub == nil || s.pub.infinity() || !s.c.onCurve(s.pub.x, s.pub.y) {
		return false
	}
	if s.priv == nil {
		return true
	}
	if !s.validPrivate(s.priv) {
		return false
	}
	pub, err := s.c.mulBase(s.priv)
	return err == nil && pub.x.Cmp(s.pub.x) == 0 && pub.y.Cmp(s.pub.y) == 0
}
