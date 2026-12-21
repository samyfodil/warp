package ec

import (
	"math/big"
	"math/bits"
)

// MaxFieldBits is OPENSSL_ECC_MAX_FIELD_BITS: the widest field explicit parameters may have.
const MaxFieldBits = 661

// maxLimbs is the 64-bit words of the widest field element.
const maxLimbs = (MaxFieldBits + 63) / 64

// fe is a field element, little-endian 64-bit limbs; a prime field's in Montgomery form.
type fe [maxLimbs]uint64

// primeField is GF(p) in Montgomery form, R = 2^(64n), every operation constant time.
type primeField struct {
	n    int // limbs
	p    fe
	pinv uint64 // -p⁻¹ mod 2^64
	r2   fe     // R² mod p
	one  fe     // R mod p, 1 in Montgomery form
	pm2  []byte // p-2, the exponent of inversion, big-endian
}

func newPrimeField(p *big.Int) *primeField {
	f := &primeField{n: (p.BitLen() + 63) / 64}
	limbsOf(&f.p, p)
	// Newton's iteration for p[0]⁻¹ mod 2^64, then its negation.
	inv := uint64(1)
	for range 6 {
		inv *= 2 - f.p[0]*inv
	}
	f.pinv = -inv
	r := new(big.Int).Lsh(big.NewInt(1), uint(64*f.n))
	limbsOf(&f.one, new(big.Int).Mod(r, p))
	limbsOf(&f.r2, new(big.Int).Mod(new(big.Int).Mul(r, r), p))
	f.pm2 = new(big.Int).Sub(p, big.NewInt(2)).Bytes()
	return f
}

func limbsOf(z *fe, x *big.Int) {
	*z = fe{}
	for i, w := range x.Bits() {
		z[i] = uint64(w)
	}
}

func bigOf(x *fe, n int) *big.Int {
	w := make([]big.Word, n)
	for i := range n {
		w[i] = big.Word(x[i])
	}
	return new(big.Int).SetBits(w)
}

// mul is z = x·y·R⁻¹ mod p (CIOS Montgomery multiplication).
func (f *primeField) mul(z, x, y *fe) {
	var t [maxLimbs + 2]uint64
	n := f.n
	for i := range n {
		var c uint64
		for j := range n {
			hi, lo := bits.Mul64(x[j], y[i])
			var cc uint64
			lo, cc = bits.Add64(lo, t[j], 0)
			hi += cc
			lo, cc = bits.Add64(lo, c, 0)
			hi += cc
			t[j], c = lo, hi
		}
		var cc uint64
		t[n], cc = bits.Add64(t[n], c, 0)
		t[n+1] = cc
		m := t[0] * f.pinv
		hi, lo := bits.Mul64(m, f.p[0])
		_, cc = bits.Add64(lo, t[0], 0)
		c = hi + cc
		for j := 1; j < n; j++ {
			hi, lo = bits.Mul64(m, f.p[j])
			lo, cc = bits.Add64(lo, t[j], 0)
			hi += cc
			lo, cc = bits.Add64(lo, c, 0)
			hi += cc
			t[j-1], c = lo, hi
		}
		t[n-1], cc = bits.Add64(t[n], c, 0)
		t[n] = t[n+1] + cc
	}
	f.reduce(z, t[:n+1])
}

// reduce is z = t mod p for a t below 2p, its last limb the carry.
func (f *primeField) reduce(z *fe, t []uint64) {
	n := f.n
	var d fe
	var b uint64
	for j := range n {
		d[j], b = bits.Sub64(t[j], f.p[j], b)
	}
	_, b = bits.Sub64(t[n], 0, b)
	keep := -b // t < p
	for j := range n {
		z[j] = t[j]&keep | d[j]&^keep
	}
}

func (f *primeField) add(z, x, y *fe) {
	var t [maxLimbs + 1]uint64
	var c uint64
	for j := range f.n {
		t[j], c = bits.Add64(x[j], y[j], c)
	}
	t[f.n] = c
	f.reduce(z, t[:f.n+1])
}

func (f *primeField) sub(z, x, y *fe) {
	var t fe
	var b uint64
	for j := range f.n {
		t[j], b = bits.Sub64(x[j], y[j], b)
	}
	mask := -b
	var c uint64
	for j := range f.n {
		z[j], c = bits.Add64(t[j], f.p[j]&mask, c)
	}
}

func (f *primeField) sqr(z, x *fe) { f.mul(z, x, x) }

// lshift is z = x·2^n mod p.
func (f *primeField) lshift(z, x *fe, n int) {
	*z = *x
	for range n {
		f.add(z, z, z)
	}
}

// inv is z = x⁻¹ (0 for 0), x^(p-2), the same operations whatever x.
func (f *primeField) inv(z, x *fe) {
	r := f.one
	for _, b := range f.pm2 {
		for i := 7; i >= 0; i-- {
			f.sqr(&r, &r)
			var t fe
			f.mul(&t, &r, x)
			cmov(&r, &t, uint64(b>>i)&1, f.n)
		}
	}
	*z = r
}

// toMont is x, an integer below p, in Montgomery form.
func (f *primeField) toMont(z *fe, x *big.Int) {
	var t fe
	limbsOf(&t, x)
	f.mul(z, &t, &f.r2)
}

// fromMont is x out of Montgomery form.
func (f *primeField) fromMont(x *fe) *big.Int {
	var t, one fe
	one[0] = 1
	f.mul(&t, x, &one)
	return bigOf(&t, f.n)
}

func (f *primeField) isZero(x *fe) uint64 {
	var acc uint64
	for j := range f.n {
		acc |= x[j]
	}
	return 1 ^ (acc|-acc)>>63
}

// cmov is z = x when c is 1, z unchanged when it is 0.
func cmov(z, x *fe, c uint64, n int) {
	mask := -c
	for j := range n {
		z[j] ^= (z[j] ^ x[j]) & mask
	}
}

// cswap swaps x and y when c is 1.
func cswap(x, y *fe, c uint64, n int) {
	mask := -c
	for j := range n {
		t := (x[j] ^ y[j]) & mask
		x[j] ^= t
		y[j] ^= t
	}
}
