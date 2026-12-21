package ec

import (
	"io"
	"math/big"

	"filippo.io/bigmod"
)

// digestInt is the digest as ECDSA takes it: its leftmost bits, as many as n has.
func (c *Curve) digestInt(digest []byte) *big.Int {
	nbits := c.N.BitLen()
	if 8*len(digest) > nbits {
		digest = digest[:(nbits+7)/8]
	}
	e := new(big.Int).SetBytes(digest)
	if excess := 8*len(digest) - nbits; excess > 0 {
		e.Rsh(e, uint(excess))
	}
	return e
}

// RandomScalar is a scalar uniformly in [1, n), big-endian, n's length.
func (c *Curve) RandomScalar(rand io.Reader) ([]byte, error) {
	size := (c.N.BitLen() + 7) / 8
	excess := uint(8*size - c.N.BitLen())
	for {
		b := make([]byte, size)
		if _, err := io.ReadFull(rand, b); err != nil {
			return nil, err
		}
		b[0] &= 0xff >> excess
		if k := new(big.Int).SetBytes(b); k.Sign() > 0 && k.Cmp(c.N) < 0 {
			return b, nil
		}
	}
}

// Sign is ossl_ecdsa_simple_sign_sig: r = x(kG) mod n and s = k⁻¹(e + rd) mod n for d, the private
// key, big-endian, and a random k, drawn again while either is 0.
func (c *Curve) Sign(rand io.Reader, d, digest []byte) (r, s *big.Int, err error) {
	if c.N.Bit(0) == 0 {
		return nil, nil, ErrBNLib
	}
	n, err := bigmod.NewModulus(c.N.Bytes())
	if err != nil {
		return nil, nil, err
	}
	size := n.Size()
	dn, err := bigmod.NewNat().SetBytes(leftPad(new(big.Int).SetBytes(d).Bytes(), size), n)
	if err != nil {
		return nil, nil, ErrInvalidPrivateKey
	}
	e, err := bigmod.NewNat().SetOverflowingBytes(leftPad(c.digestInt(digest).Bytes(), size), n)
	if err != nil {
		return nil, nil, err
	}
	nm2 := new(big.Int).Sub(c.N, big.NewInt(2)).Bytes()
	for {
		kb, err := c.RandomScalar(rand)
		if err != nil {
			return nil, nil, ErrRandomNumberFailure
		}
		R, err := c.BaseMul(kb)
		if err != nil {
			return nil, nil, err
		}
		if R.Infinity() {
			continue
		}
		rb := new(big.Int).Mod(R.X, c.N)
		if rb.Sign() == 0 {
			continue
		}
		k, err := bigmod.NewNat().SetBytes(kb, n)
		if err != nil {
			return nil, nil, err
		}
		kinv := bigmod.NewNat().Exp(k, nm2, n)
		rn, err := bigmod.NewNat().SetBytes(leftPad(rb.Bytes(), size), n)
		if err != nil {
			return nil, nil, err
		}
		sn := bigmod.NewNat().Mod(rn, n)
		sn.Mul(dn, n).Add(e, n).Mul(kinv, n)
		if sn.IsZero() == 1 {
			continue
		}
		return rb, new(big.Int).SetBytes(sn.Bytes(n)), nil
	}
}

// Verify is ossl_ecdsa_simple_verify_sig: whether (r, s) signs the digest for the public key q.
// It fails (ErrBadSignature) for r or s outside [1, n), and when u₁G + u₂q is the point at
// infinity (ErrPointAtInfinity).
func (c *Curve) Verify(q Point, digest []byte, r, s *big.Int) (bool, error) {
	if r.Sign() <= 0 || r.Cmp(c.N) >= 0 || s.Sign() <= 0 || s.Cmp(c.N) >= 0 {
		return false, ErrBadSignature
	}
	if c.N.Bit(0) == 0 {
		return false, ErrBNLib
	}
	// ec_field_inverse_mod_ord inverts by Fermat's little theorem: an order not prime makes w wrong,
	// not the inversion fail.
	w := new(big.Int).Exp(s, new(big.Int).Sub(c.N, big.NewInt(2)), c.N)
	u1 := new(big.Int).Mul(c.digestInt(digest), w)
	u1.Mod(u1, c.N)
	u2 := new(big.Int).Mul(r, w)
	u2.Mod(u2, c.N)
	p1, err := c.BaseMul(u1.Bytes())
	if err != nil {
		return false, err
	}
	p2, err := c.Mul(q, u2.Bytes())
	if err != nil {
		return false, err
	}
	x := c.Add(p1, p2)
	if x.Infinity() {
		return false, ErrPointAtInfinity
	}
	return new(big.Int).Mod(x.X, c.N).Cmp(r) == 0, nil
}

func leftPad(b []byte, n int) []byte {
	if len(b) >= n {
		return b
	}
	out := make([]byte, n)
	copy(out[n-len(b):], b)
	return out
}
