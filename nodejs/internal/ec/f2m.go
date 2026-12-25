package ec

import (
	"math/big"
	"math/bits"
)

// binaryField is GF(2^m) in polynomial basis modulo a trinomial or pentanomial, every operation
// constant time when the polynomial's terms below m are all below m-64, as every built-in curve's
// are.
type binaryField struct {
	m, n  int   // degree, and limbs of an element
	terms []int // the reduction polynomial's exponents below m, descending, 0 last
	poly  *big.Int
	// near is whether a term is within a word of m, so that a word folds partly onto itself.
	near bool
}

func newBinaryField(poly *big.Int) *binaryField {
	f := &binaryField{m: poly.BitLen() - 1, poly: poly}
	f.n = (f.m + 63) / 64
	for i := f.m - 1; i >= 0; i-- {
		if poly.Bit(i) == 1 {
			f.terms = append(f.terms, i)
		}
	}
	f.near = f.m-f.terms[0] < 64
	return f
}

func (f *binaryField) fromBig(z *fe, x *big.Int) { limbsOf(z, x) }

func (f *binaryField) toBig(x *fe) *big.Int { return bigOf(x, f.n) }

// bmul64 is the low 64 bits of the carryless product of x and y, by integer multiplications of
// their bits four apart, whose carries fall on the bits masked off (BearSSL's ghash_ctmul64).
func bmul64(x, y uint64) uint64 {
	const m0, m1, m2, m3 = 0x1111111111111111, 0x2222222222222222, 0x4444444444444444, 0x8888888888888888
	x0, x1, x2, x3 := x&m0, x&m1, x&m2, x&m3
	y0, y1, y2, y3 := y&m0, y&m1, y&m2, y&m3
	z0 := x0*y0 ^ x1*y3 ^ x2*y2 ^ x3*y1
	z1 := x0*y1 ^ x1*y0 ^ x2*y3 ^ x3*y2
	z2 := x0*y2 ^ x1*y1 ^ x2*y0 ^ x3*y3
	z3 := x0*y3 ^ x1*y2 ^ x2*y1 ^ x3*y0
	return z0&m0 | z1&m1 | z2&m2 | z3&m3
}

// clmul is the 128-bit carryless product of x and y: its high half is the low half of the bit
// reversals' product, reversed, one bit down.
func clmul(x, y uint64) (hi, lo uint64) {
	lo = bmul64(x, y)
	hi = bits.Reverse64(bmul64(bits.Reverse64(x), bits.Reverse64(y))) >> 1
	return hi, lo
}

func (f *binaryField) add(z, x, y *fe) {
	for j := range f.n {
		z[j] = x[j] ^ y[j]
	}
}

func (f *binaryField) mul(z, x, y *fe) {
	var t [2 * maxLimbs]uint64
	for i := range f.n {
		for j := range f.n {
			hi, lo := clmul(x[i], y[j])
			t[i+j] ^= lo
			t[i+j+1] ^= hi
		}
	}
	f.reduce(z, t[:2*f.n])
}

func (f *binaryField) sqr(z, x *fe) { f.mul(z, x, x) }

// reduce is z = t mod the polynomial (BN_GF2m_mod_arr), whatever bits t has set: each word above
// the degree's folded down at every term, then the degree's own word's bits above it. With every
// term below m-64, a word folds below itself and the last round below m, so no round repeats.
func (f *binaryField) reduce(z *fe, t []uint64) {
	if f.near {
		f.reduceNear(z, t)
		return
	}
	dN := f.m / 64
	for j := len(t) - 1; j > dN; j-- {
		zz := t[j]
		t[j] = 0
		for _, k := range f.terms {
			f.fold(t, j, f.m-k, zz)
		}
	}
	d0 := uint(f.m % 64)
	zz := t[dN] >> d0
	t[dN] &= 1<<d0 - 1
	for _, k := range f.terms {
		n, s := k/64, uint(k%64)
		t[n] ^= zz << s
		if s != 0 {
			t[n+1] ^= zz >> (64 - s)
		}
	}
	*z = fe{}
	copy(z[:f.n], t[:f.n])
}

// reduceNear is BN_GF2m_mod_arr as it is, for a polynomial with a term within a word of its
// degree: a word folds partly onto itself, so each is folded until it is clear, and the last round
// repeats until no bit above the degree is left. The rounds taken depend on t.
func (f *binaryField) reduceNear(z *fe, t []uint64) {
	dN := f.m / 64
	for j := len(t) - 1; j > dN; {
		zz := t[j]
		if zz == 0 {
			j--
			continue
		}
		t[j] = 0
		for _, k := range f.terms {
			f.fold(t, j, f.m-k, zz)
		}
	}
	d0 := uint(f.m % 64)
	for {
		zz := t[dN] >> d0
		if zz == 0 {
			break
		}
		t[dN] &= 1<<d0 - 1
		for _, k := range f.terms {
			n, s := k/64, uint(k%64)
			t[n] ^= zz << s
			if s != 0 {
				t[n+1] ^= zz >> (64 - s)
			}
		}
	}
	*z = fe{}
	copy(z[:f.n], t[:f.n])
}

// fold adds zz, t's word j, at d bits below it.
func (f *binaryField) fold(t []uint64, j, d int, zz uint64) {
	n, d0 := d/64, uint(d%64)
	t[j-n] ^= zz >> d0
	if d0 != 0 {
		t[j-n-1] ^= zz << (64 - d0)
	}
}

// inv is z = x⁻¹ (0 for 0): x^(2^m - 2), m-1 squarings and the products of x^(2^i - 1).
func (f *binaryField) inv(z, x *fe) {
	// x^(2^m-2) = (x^(2^(m-1)-1))², x^(2^(i+1)-1) = (x^(2^i-1))²·x.
	r := *x
	for range f.m - 2 {
		f.sqr(&r, &r)
		f.mul(&r, &r, x)
	}
	f.sqr(z, &r)
}

func (f *binaryField) isZero(x *fe) uint64 {
	var acc uint64
	for j := range f.n {
		acc |= x[j]
	}
	return 1 ^ (acc|-acc)>>63
}
