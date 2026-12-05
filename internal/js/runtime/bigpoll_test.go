package runtime

import (
	"math/big"
	"math/bits"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// randBig is a BigInt of words random words, negative at random.
func randBig(rng *rand.Rand, words int) *big.Int {
	w := make([]big.Word, words)
	for i := range w {
		w[i] = big.Word(rng.Uint64())
	}
	z := new(big.Int).SetBits(w)
	if rng.IntN(2) == 0 {
		z.Neg(z)
	}
	return z
}

// The polled BigInt arithmetic answers what math/big does, at sizes on both sides of its leaves:
// products balanced and not, quotients longer and shorter than a leaf over divisors short and long
// (the truncated estimate one off either way), powers, and digits in radixes with and without a
// power of two.
func TestBigPolledMatchesMathBig(t *testing.T) {
	vm := New(mem.New(1<<20, 1<<16))
	rng := rand.New(rand.NewPCG(1, 2))
	sizes := []int{1, 3, 100, bigLeafWords - 1, bigLeafWords + 1, 2*bigLeafWords + 3, 3 * bigLeafWords, 5*bigLeafWords + 7}
	for _, a := range sizes {
		for _, b := range sizes {
			x, y := randBig(rng, a), randBig(rng, b)
			got, err := vm.bigMul(x, y)
			if err != nil {
				t.Fatal(err)
			}
			if want := new(big.Int).Mul(x, y); got.Cmp(want) != 0 {
				t.Fatalf("%d×%d words: product differs", a, b)
			}
			for _, d := range []*big.Int{y, new(big.Int).Rsh(x, uint(x.BitLen()/3))} {
				if d.Sign() == 0 {
					continue
				}
				q, r, err := vm.bigQuoRem(x, d)
				if err != nil {
					t.Fatal(err)
				}
				wq, wr := new(big.Int).QuoRem(x, d, new(big.Int))
				if q.Cmp(wq) != 0 || r.Cmp(wr) != 0 {
					t.Fatalf("%d / %d words: quotient or remainder differs", a, len(d.Bits()))
				}
			}
		}
	}
	// A divisor just over a power of two words makes the truncated quotient one too large; one just
	// under, one too small.
	for _, y := range []*big.Int{
		new(big.Int).Add(new(big.Int).Lsh(bigOne, 3*bigLeafBits), bigOne),
		new(big.Int).Sub(new(big.Int).Lsh(bigOne, 3*bigLeafBits), bigOne),
	} {
		for _, x := range []*big.Int{
			new(big.Int).Sub(new(big.Int).Lsh(bigOne, 3*bigLeafBits+bigLeafBits/2), bigOne),
			new(big.Int).Lsh(bigOne, 3*bigLeafBits+bigLeafBits/2),
			new(big.Int).Mul(y, new(big.Int).Lsh(bigOne, bigLeafBits/2)),
		} {
			q, r, err := vm.bigQuoRem(x, y)
			if err != nil {
				t.Fatal(err)
			}
			wq, wr := new(big.Int).QuoRem(x, y, new(big.Int))
			if q.Cmp(wq) != 0 || r.Cmp(wr) != 0 {
				t.Fatalf("edge quotient differs")
			}
		}
	}
	// Divisors of an odd length, which bigDiv2n1n makes even, and dividends one under the divisor
	// times a power of two, whose quotients are all ones (bigDiv3n2n's top halves equal).
	for _, n := range []int{3*bigLeafBits + 1, 2*bigLeafBits + 5*bits.UintSize + 3} {
		b := bigLow(new(big.Int).Abs(randBig(rng, n/bits.UintSize+1)), uint(n-1))
		b.SetBit(b, n-1, 1)
		for _, a := range []*big.Int{
			bigLow(new(big.Int).Abs(randBig(rng, 2*n/bits.UintSize+1)), uint(2*n-1)),
			new(big.Int).Sub(new(big.Int).Lsh(b, uint(n)), bigOne),
		} {
			q, r, err := vm.bigDiv2n1n(a, b, n)
			if err != nil {
				t.Fatal(err)
			}
			wq, wr := new(big.Int).QuoRem(a, b, new(big.Int))
			if q.Cmp(wq) != 0 || r.Cmp(wr) != 0 {
				t.Fatalf("%d bits: recursive quotient or remainder differs", n)
			}
		}
		for _, k := range []uint{uint(n), uint(3*n + 17)} {
			x := new(big.Int).Sub(new(big.Int).Lsh(b, k), bigOne)
			q, r, err := vm.bigQuoRem(x, b)
			if err != nil {
				t.Fatal(err)
			}
			wq, wr := new(big.Int).QuoRem(x, b, new(big.Int))
			if q.Cmp(wq) != 0 || r.Cmp(wr) != 0 {
				t.Fatalf("%d bits shifted %d: quotient or remainder differs", n, k)
			}
		}
	}
	for _, c := range []struct{ x, y int64 }{{3, 200000}, {-7, 99999}, {2, 1 << 20}, {1, 1 << 30}, {-1, 1<<30 + 1}, {0, 5}, {12, 0}} {
		got, err := vm.bigExp(big.NewInt(c.x), c.y)
		if err != nil {
			t.Fatal(err)
		}
		if want := new(big.Int).Exp(big.NewInt(c.x), big.NewInt(c.y), nil); got.Cmp(want) != 0 {
			t.Fatalf("%d ** %d differs", c.x, c.y)
		}
	}
	for _, radix := range []int{10, 7, 36, 16, 2} {
		for _, words := range []int{1, bigLeafWords + 1, 3*bigLeafWords + 5} {
			x := randBig(rng, words)
			s, err := vm.bigText(x, radix)
			if err != nil {
				t.Fatal(err)
			}
			if want := x.Text(radix); s != want {
				t.Fatalf("radix %d, %d words: digits differ", radix, words)
			}
			back, err := vm.bigParse(strings.TrimPrefix(s, "-"), radix)
			if err != nil {
				t.Fatal(err)
			}
			if back.Cmp(new(big.Int).Abs(x)) != 0 {
				t.Fatalf("radix %d, %d words: parsed back differs", radix, words)
			}
		}
		// A power of the radix splits into low parts of all zeros.
		x := new(big.Int).Exp(big.NewInt(int64(radix)), big.NewInt(int64(bigDigitsPer(radix)*3*bigLeafWords)), nil)
		s, err := vm.bigText(x, radix)
		if err != nil {
			t.Fatal(err)
		}
		if s != x.Text(radix) {
			t.Fatalf("radix %d power: digits differ", radix)
		}
		back, err := vm.bigParse("000"+s, radix)
		if err != nil {
			t.Fatal(err)
		}
		if back.Cmp(x) != 0 {
			t.Fatalf("radix %d power: parsed back differs", radix)
		}
	}
}
