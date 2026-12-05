package runtime

import (
	"math/big"
	"math/bits"
	"strings"
)

// bigLeafWords is the length, in words, of the operands math/big multiplies or divides in one call:
// such a product takes well under a millisecond, so splitting the work past it lets a long BigInt
// operation poll between the parts, as V8's does.
const bigLeafWords = 1 << 12

const bigLeafBits = bigLeafWords * bits.UintSize

// bigParseLeafWords is the length, in words, of a value math/big reads from its digits in one call,
// which takes time quadratic in it.
const bigParseLeafWords = 1 << 9

// bigNat is the BigInt of the words w, a little-endian magnitude; it shares w.
func bigNat(w []big.Word) *big.Int { return new(big.Int).SetBits(w) }

// addWordsAt adds x into z from word off on, carrying past x's end. z is long enough for the sum.
func addWordsAt(z, x []big.Word, off int) {
	var c uint
	i := 0
	for ; i < len(x); i++ {
		var s uint
		s, c = bits.Add(uint(z[off+i]), uint(x[i]), c)
		z[off+i] = big.Word(s)
	}
	for ; c != 0; i++ {
		var s uint
		s, c = bits.Add(uint(z[off+i]), 0, c)
		z[off+i] = big.Word(s)
	}
}

// bigMul is x*y. Past bigLeafWords it is Karatsuba over math/big's Mul, polling at each split: x =
// x1·2^s + x0 and y = y1·2^s + y0 make x·y = x1·y1·2^2s + ((x0+x1)(y0+y1) - x1·y1 - x0·y0)·2^s +
// x0·y0. An operand more than twice the other's length is taken the other's length at a time. A
// square stays one down to math/big, which squares faster than it multiplies.
func (vm *VM) bigMul(x, y *big.Int) (*big.Int, error) {
	z, err := vm.bigMulAbs(x.Bits(), y.Bits())
	if err != nil {
		return nil, err
	}
	if x.Sign()*y.Sign() < 0 {
		z.Neg(z)
	}
	return z, nil
}

func (vm *VM) bigMulAbs(x, y []big.Word) (*big.Int, error) {
	if len(x) < len(y) {
		x, y = y, x
	}
	if len(y) == 0 {
		return new(big.Int), nil
	}
	sq := len(x) == len(y) && &x[0] == &y[0]
	if len(x) <= bigLeafWords {
		if sq {
			n := bigNat(x)
			return new(big.Int).Mul(n, n), nil
		}
		return new(big.Int).Mul(bigNat(x), bigNat(y)), nil
	}
	if err := vm.pollSlow(); err != nil {
		return nil, err
	}
	z := make([]big.Word, len(x)+len(y)+1)
	if len(x) > 2*len(y) {
		step := max(len(y), bigLeafWords)
		for lo := 0; lo < len(x); lo += step {
			if err := vm.pollSlow(); err != nil {
				return nil, err
			}
			p, err := vm.bigMulAbs(x[lo:min(lo+step, len(x))], y)
			if err != nil {
				return nil, err
			}
			addWordsAt(z, p.Bits(), lo)
		}
		return bigNat(z), nil
	}
	s := len(x) / 2
	x0, x1 := bigNat(x[:s]), bigNat(x[s:])
	y0, y1 := bigNat(y[:s]), bigNat(y[s:])
	z0, err := vm.bigMulAbs(x0.Bits(), y0.Bits())
	if err != nil {
		return nil, err
	}
	z2, err := vm.bigMulAbs(x1.Bits(), y1.Bits())
	if err != nil {
		return nil, err
	}
	xs := new(big.Int).Add(x0, x1)
	ys := xs
	if !sq {
		ys = new(big.Int).Add(y0, y1)
	}
	z1, err := vm.bigMulAbs(xs.Bits(), ys.Bits())
	if err != nil {
		return nil, err
	}
	z1.Sub(z1, z0)
	z1.Sub(z1, z2)
	copy(z, z0.Bits())
	addWordsAt(z, z1.Bits(), s)
	addWordsAt(z, z2.Bits(), 2*s)
	return bigNat(z), nil
}

// bigExp is x**y for a y the caller bounded: square and multiply over bigMul, from y's top bit.
func (vm *VM) bigExp(x *big.Int, y int64) (*big.Int, error) {
	if int64(x.BitLen())*y <= bigLeafBits {
		return new(big.Int).Exp(x, big.NewInt(y), nil), nil
	}
	z := big.NewInt(1)
	for i := bits.Len64(uint64(y)) - 1; i >= 0; i-- {
		var err error
		if z, err = vm.bigMul(z, z); err != nil {
			return nil, err
		}
		if y>>i&1 != 0 {
			if z, err = vm.bigMul(z, x); err != nil {
				return nil, err
			}
		}
	}
	return z, nil
}

// bigQuoRem is x/y truncated toward zero and the remainder, of x's sign, as math/big's QuoRem; y is
// not zero.
func (vm *VM) bigQuoRem(x, y *big.Int) (q, r *big.Int, err error) {
	q, r, err = vm.bigQuoRemAbs(new(big.Int).Abs(x), new(big.Int).Abs(y))
	if err != nil {
		return nil, nil, err
	}
	if x.Sign() < 0 {
		r.Neg(r)
	}
	if x.Sign()*y.Sign() < 0 {
		q.Neg(q)
	}
	return q, r, nil
}

// bigQuoRemAbs divides x by y, both positive. A quotient of bigLeafBits bits or fewer of a divisor
// past 2·bigLeafWords is the quotient of their top bits, the divisor's cut to the quotient's length
// and two words more, which is at most one off: the remainder x - q·y, a bigMul, puts it right. A
// longer quotient is found a block at a time from the top, with both shifted to give the divisor a
// whole number of words: a block of the divisor's length (bigDiv2n1n) when it is past bigLeafBits,
// else of bigLeafBits, which math/big divides.
func (vm *VM) bigQuoRemAbs(x, y *big.Int) (q, r *big.Int, err error) {
	if x.Cmp(y) < 0 {
		return new(big.Int), x, nil
	}
	qbits := x.BitLen() - y.BitLen() + 1
	if qbits <= bigLeafBits && len(y.Bits()) <= 2*bigLeafWords {
		q, r := new(big.Int).QuoRem(x, y, new(big.Int))
		return q, r, nil
	}
	if err := vm.pollSlow(); err != nil {
		return nil, nil, err
	}
	if qbits <= bigLeafBits {
		cut := uint(y.BitLen() - qbits - 2*bits.UintSize)
		q = new(big.Int).Quo(new(big.Int).Rsh(x, cut), new(big.Int).Rsh(y, cut))
		qy, err := vm.bigMul(q, y)
		if err != nil {
			return nil, nil, err
		}
		r = qy.Sub(x, qy)
		for r.Sign() < 0 {
			q.Sub(q, bigOne)
			r.Add(r, y)
		}
		for r.Cmp(y) >= 0 {
			q.Add(q, bigOne)
			r.Sub(r, y)
		}
		return q, r, nil
	}
	s := uint(-y.BitLen() & (bits.UintSize - 1))
	x, y = new(big.Int).Lsh(x, s), new(big.Int).Lsh(y, s)
	n := y.BitLen()
	block := max(n, bigLeafBits)
	bw := block / bits.UintSize
	xw := x.Bits()
	k := (len(xw) + bw - 1) / bw
	qw := make([]big.Word, k*bw)
	r = new(big.Int)
	for i := k - 1; i >= 0; i-- {
		if err := vm.pollSlow(); err != nil {
			return nil, nil, err
		}
		a := new(big.Int).Lsh(r, uint(block))
		a.Or(a, bigNat(xw[i*bw:min((i+1)*bw, len(xw))]))
		var qi *big.Int
		switch {
		case n <= bigLeafBits:
			qi, r = new(big.Int).QuoRem(a, y, new(big.Int))
		case r.Sign() == 0:
			// A block of n bits over a divisor of n holds it once at most.
			qi, r = new(big.Int), a
			if a.Cmp(y) >= 0 {
				qi.SetInt64(1)
				r.Sub(a, y)
			}
		default:
			if qi, r, err = vm.bigDiv2n1n(a, y, n); err != nil {
				return nil, nil, err
			}
		}
		copy(qw[i*bw:], qi.Bits())
	}
	return bigNat(qw), r.Rsh(r, s), nil
}

// bigLow is x's low h bits.
func bigLow(x *big.Int, h uint) *big.Int {
	w := x.Bits()
	n := int((h + bits.UintSize - 1) / bits.UintSize)
	z := make([]big.Word, min(n, len(w)))
	copy(z, w)
	if rem := h % bits.UintSize; rem != 0 && len(z) == n {
		z[n-1] &= 1<<rem - 1
	}
	return bigNat(z)
}

// bigDiv2n1n is a/b and the remainder, for b of n bits and a below b·2^n: Burnikel and Ziegler's
// recursive division, two steps of three halves by two (bigDiv3n2n), polling at each level; math/big
// divides at bigLeafBits bits and below. An odd n is made even, a and b doubled.
func (vm *VM) bigDiv2n1n(a, b *big.Int, n int) (q, r *big.Int, err error) {
	if n <= bigLeafBits {
		q, r := new(big.Int).QuoRem(a, b, new(big.Int))
		return q, r, nil
	}
	if err := vm.pollSlow(); err != nil {
		return nil, nil, err
	}
	if n%2 != 0 {
		q, r, err := vm.bigDiv2n1n(new(big.Int).Lsh(a, 1), new(big.Int).Lsh(b, 1), n+1)
		if err != nil {
			return nil, nil, err
		}
		return q, r.Rsh(r, 1), nil
	}
	h := uint(n / 2)
	q1, r1, err := vm.bigDiv3n2n(new(big.Int).Rsh(a, h), b, h)
	if err != nil {
		return nil, nil, err
	}
	q2, r, err := vm.bigDiv3n2n(r1.Lsh(r1, h).Or(r1, bigLow(a, h)), b, h)
	if err != nil {
		return nil, nil, err
	}
	return q1.Lsh(q1, h).Or(q1, q2), r, nil
}

// bigDiv3n2n is a/b and the remainder, for b of 2h bits and a below b·2^h. The quotient of a's top 2h
// bits by b's top h (bigDiv2n1n), or 2^h-1 when a's top h equal b's, is at most two over: the
// product of it and b's low h, taken from what that division left, finds by how much.
func (vm *VM) bigDiv3n2n(a, b *big.Int, h uint) (q, r *big.Int, err error) {
	b1 := new(big.Int).Rsh(b, h)
	a12 := new(big.Int).Rsh(a, h)
	var r1 *big.Int
	if new(big.Int).Rsh(a12, h).Cmp(b1) < 0 {
		if q, r1, err = vm.bigDiv2n1n(a12, b1, int(h)); err != nil {
			return nil, nil, err
		}
	} else {
		q = new(big.Int).Sub(new(big.Int).Lsh(bigOne, h), bigOne)
		r1 = new(big.Int).Sub(a12, new(big.Int).Lsh(b1, h))
		r1.Add(r1, b1)
	}
	d, err := vm.bigMul(q, bigLow(b, h))
	if err != nil {
		return nil, nil, err
	}
	r = r1.Lsh(r1, h)
	r.Or(r, bigLow(a, h)).Sub(r, d)
	for r.Sign() < 0 {
		q.Sub(q, bigOne)
		r.Add(r, b)
	}
	return q, r, nil
}

// bigDigitsPer is how many digits of radix 64 bits hold whole.
func bigDigitsPer(radix int) int {
	n := 0
	for p := uint64(1); p <= ^uint64(0)/uint64(radix); p *= uint64(radix) {
		n++
	}
	return n
}

// bigPowers are radix^(per·2^i), i from 0, up to the first past half of bits: the divisors of
// bigText and the multipliers of bigParse.
func (vm *VM) bigPowers(radix, per, bitLen int) ([]*big.Int, error) {
	p := new(big.Int).Exp(big.NewInt(int64(radix)), big.NewInt(int64(per)), nil)
	pows := []*big.Int{p}
	for p.BitLen()*2 <= bitLen {
		var err error
		if p, err = vm.bigMul(p, p); err != nil {
			return nil, err
		}
		pows = append(pows, p)
	}
	return pows, nil
}

// bigText is x's digits in radix, a "-" before a negative x. A long x is split by bigQuoRem at
// radix^(per·2^i), the low part's digits padded to per·2^i, polling at each split; math/big writes the
// parts of bigLeafWords words or fewer, and the whole of an x in a power of two radix, a pass over
// its bits.
func (vm *VM) bigText(x *big.Int, radix int) (string, error) {
	if len(x.Bits()) <= bigLeafWords || radix&(radix-1) == 0 {
		return x.Text(radix), nil
	}
	var sb strings.Builder
	if x.Sign() < 0 {
		sb.WriteByte('-')
	}
	per := bigDigitsPer(radix)
	pows, err := vm.bigPowers(radix, per, x.BitLen())
	if err != nil {
		return "", err
	}
	if err := vm.bigTextParts(&sb, new(big.Int).Abs(x), radix, per, pows, len(pows)-1, 0); err != nil {
		return "", err
	}
	return sb.String(), nil
}

// bigTextParts writes x ≥ 0 in radix, padded with zeros to width digits, splitting it at pows[i]
// and below.
func (vm *VM) bigTextParts(sb *strings.Builder, x *big.Int, radix, per int, pows []*big.Int, i, width int) error {
	for i >= 0 && x.Cmp(pows[i]) < 0 {
		i--
	}
	if i < 0 || len(x.Bits()) <= bigLeafWords {
		t := x.Text(radix)
		if width > 0 && t == "0" {
			t = ""
		}
		for range width - len(t) {
			sb.WriteByte('0')
		}
		sb.WriteString(t)
		return nil
	}
	q, r, err := vm.bigQuoRemAbs(x, pows[i])
	if err != nil {
		return err
	}
	low := per << i
	if err := vm.bigTextParts(sb, q, radix, per, pows, i-1, max(width-low, 0)); err != nil {
		return err
	}
	return vm.bigTextParts(sb, r, radix, per, pows, i-1, low)
}

// bigParse is the BigInt of digits, valid in radix and not empty. A long run is split where its low
// part is per·2^i digits, the high part's value times radix^(per·2^i) plus the low's, polling at each
// split; math/big reads the parts of bigParseLeafWords words or fewer, and the whole of a run in a
// power of two radix, a pass over its digits.
func (vm *VM) bigParse(digits string, radix int) (*big.Int, error) {
	per := bigDigitsPer(radix)
	if len(digits) <= per*bigParseLeafWords || radix&(radix-1) == 0 {
		z, _ := new(big.Int).SetString(digits, radix)
		return z, nil
	}
	pows, err := vm.bigPowers(radix, per, len(digits)/per*bits.UintSize)
	if err != nil {
		return nil, err
	}
	return vm.bigParseParts(digits, radix, per, pows)
}

func (vm *VM) bigParseParts(digits string, radix, per int, pows []*big.Int) (*big.Int, error) {
	if len(digits) <= per*bigParseLeafWords {
		z, _ := new(big.Int).SetString(digits, radix)
		return z, nil
	}
	if err := vm.pollSlow(); err != nil {
		return nil, err
	}
	i := len(pows) - 1
	for per<<i >= len(digits) {
		i--
	}
	cut := len(digits) - per<<i
	hi, err := vm.bigParseParts(digits[:cut], radix, per, pows)
	if err != nil {
		return nil, err
	}
	lo, err := vm.bigParseParts(digits[cut:], radix, per, pows)
	if err != nil {
		return nil, err
	}
	z, err := vm.bigMul(hi, pows[i])
	if err != nil {
		return nil, err
	}
	return z.Add(z, lo), nil
}
