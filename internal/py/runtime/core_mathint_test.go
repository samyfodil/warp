//go:build amd64 || arm64

package runtime

import (
	"errors"
	"testing"

	"github.com/samyfodil/warp/internal/coreout"
)

// TestCoreMathInt runs math's gcd, lcm, isqrt, factorial, comb, perm, prod, dist and sumprod (machine code, docs/80)
// on values whose answers are stated here, not taken from the Go bodies: results at the edges of a
// word and of a small int, results past them that Go computes, and the errors CPython 3.12 raises.
func TestCoreMathInt(t *testing.T) {
	r, _ := kernelRuntime(t)
	if err := r.Exec("<core-math>", numCoreChecks+"import math\n"); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{"gcd": `
check('math.gcd()', 0); check('math.gcd(-5)', 5); check('math.gcd(True)', 1); check('math.gcd(12, 18)', 6); check('math.gcd(0, 0)', 0)
check('math.gcd(-2**62, 2**62)', 2**62); check('math.gcd(2**62-1, 2**31-1)', 2**31-1); check('math.gcd(2**70, 2**65)', 2**65)
check('math.gcd(6, 10, 15)', 1); check('math.gcd(*[6] * 70000)', 6); check('math.gcd(12, 2**70 + 12)', 4)
fails('math.gcd(1.5)', TypeError, "'float' object cannot be interpreted as an integer"); fails("math.gcd(4, 'a')", TypeError, "'str' object cannot be interpreted as an integer")
`, "lcm": `
check('math.lcm()', 1); check('math.lcm(-5)', 5); check('math.lcm(4, 6)', 12); check('math.lcm(0, 5)', 0); check('math.lcm(5, 0, 7)', 0)
check('math.lcm(2**31, 2**31)', 2**31); check('math.lcm(2**31, 2**31 + 1)', 2**31 * (2**31 + 1)); check('math.lcm(2**62, 3)', 3 * 2**62)
check('math.lcm(2**32 + 1, 2**32 - 1)', 2**64 - 1); check('math.lcm(2**33, 2**33 - 1)', 2**33 * (2**33 - 1)); check('math.lcm(-3, 2**62 - 2)', 3 * (2**62 - 2))
check('math.lcm(2**40, 2**40 + 1, 2**41 + 3)', 2**40 * (2**40 + 1) * (2**41 + 3))
fails("math.lcm(0, 'a')", TypeError, "'str' object cannot be interpreted as an integer"); fails('math.lcm(1.5)', TypeError, "'float' object cannot be interpreted as an integer")
`, "isqrt": `
for n in [0, 1, 2, 3, 4, 15, 16, 17, 2**52 + 1, (2**26 + 1)**2, (2**26 + 1)**2 - 1, (2**31 - 1)**2, (2**31 - 1)**2 - 1, (2**31)**2 - 1, 2**62 - 1, 2**62, 2**63, 10**30]:
    r = math.isqrt(n); assert r * r <= n < (r + 1) * (r + 1), n
check('math.isqrt((2**31 - 1)**2)', 2**31 - 1); check('math.isqrt(2**62 - 1)', 2**31 - 1); check('math.isqrt(True)', 1)
fails('math.isqrt(-1)', ValueError, 'isqrt() argument must be nonnegative'); fails('math.isqrt(-2**62)', ValueError, 'isqrt() argument must be nonnegative')
fails('math.isqrt(1.5)', TypeError, "'float' object cannot be interpreted as an integer")
`, "factorial": `
check('math.factorial(0)', 1); check('math.factorial(20)', 2432902008176640000); check('math.factorial(21)', 51090942171709440000)
check('math.factorial(True)', 1); check('math.factorial(25)', 15511210043330985984000000)
fails('math.factorial(-1)', ValueError, 'factorial() not defined for negative values'); fails('math.factorial(2**64)', OverflowError, 'factorial() argument should not exceed 9223372036854775807')
fails('math.factorial(2.0)', TypeError, "'float' object cannot be interpreted as an integer")
`, "comb": `
check('math.comb(5, 2)', 10); check('math.comb(5, 0)', 1); check('math.comb(5, 6)', 0); check('math.comb(0, 0)', 1); check('math.comb(66, 33)', 7219428434016265740)
check('math.comb(67, 33)', 14226520737620288370); check('math.comb(68, 34)', 28453041475240576740); check('math.comb(100, 50)', 100891344545564193334812497256)
check('math.comb(2**62, 1)', 2**62); check('math.comb(2**62, 2)', 2**61 * (2**62 - 1)); check('math.comb(2**70, 0)', 1); check('math.comb(2**70, 2**70 + 1)', 0)
check('math.comb(10**6, 3)', 166666166667000000); check('math.comb(10**6, 999997)', 166666166667000000); check('math.comb(True, True)', 1)
fails('math.comb(-1, 0)', ValueError, 'n must be a non-negative integer'); fails('math.comb(1, -1)', ValueError, 'k must be a non-negative integer')
fails('math.comb(-1, 1.5)', TypeError, "'float' object cannot be interpreted as an integer"); fails('math.comb(2**70, 2**64)', OverflowError, 'min(n - k, k) must not exceed 9223372036854775807')
`, "perm": `
check('math.perm(5)', 120); check('math.perm(5, None)', 120); check('math.perm(5, 2)', 20); check('math.perm(5, 0)', 1); check('math.perm(5, 6)', 0)
check('math.perm(20, 20)', 2432902008176640000); check('math.perm(21, 21)', 51090942171709440000); check('math.perm(2**62, 2)', 2**62 * (2**62 - 1))
check('math.perm(2**62, 1)', 2**62); check('math.perm(60, 12)', 60 * 59 * 58 * 57 * 56 * 55 * 54 * 53 * 52 * 51 * 50 * 49); check('math.perm(2**70, 2)', 2**70 * (2**70 - 1))
fails('math.perm(-1)', ValueError, 'factorial() not defined for negative values'); fails('math.perm(-1, 1)', ValueError, 'n must be a non-negative integer')
fails('math.perm(1, -1)', ValueError, 'k must be a non-negative integer'); fails('math.perm(2**70, 2**64)', OverflowError, 'k must not exceed 9223372036854775807')
fails('math.perm(2**64)', OverflowError, 'factorial() argument should not exceed 9223372036854775807'); fails('math.perm(5.5, 2)', TypeError, "'float' object cannot be interpreted as an integer")
`, "prod": `
check('math.prod([])', 1); check('math.prod([], start=2.5)', 2.5); check('math.prod([2, 3, 4])', 24); check('math.prod((2, 3), start=5)', 30)
check('math.prod([2**31, 2**30])', 2**61); check('math.prod([2**31, 2**31])', 2**62); check('math.prod([-2**31, 2**31])', -2**62)
check('math.prod([2**62 - 1, 1])', 2**62 - 1); check('math.prod([2**62 - 1, -1])', -(2**62 - 1)); check('math.prod([2**62 - 1, 0])', 0)
check('math.prod([3] * 39)', 3**39); check('math.prod([3] * 40)', 3**40); check('math.prod([-3] * 39)', -3**39); check('math.prod([2**31, 2**31, 2**31])', 2**93)
check('math.prod([1.5, 2])', 3.0); check('math.prod([2, 1.5, 3])', 9.0); check('math.prod([2, 3], start=1.5)', 9.0); check('math.prod([0, 1.5])', 0.0)
check('math.prod([-0.0, 1])', -0.0); check('math.prod([0, -1.5])', -0.0); check('math.prod([1.5, 2**70])', 1.5 * 2**70); check('math.prod([True, 2])', 2)
check('math.prod([1, 2], start=True)', 2); check('math.prod([2, 3], **{})', 6); check('math.prod((2, 2.5), start=-1)', -5.0); check('math.prod([], start=True)', True); check("math.prod(['a', 2], start=1)", 'aa'); check('math.prod(i for i in range(1, 6))', 120)
check('math.prod(iter([2, 3]))', 6); check('math.prod({2: 1, 3: 1})', 6); check('math.prod([[1, 2], 2], start=1)', [1, 2, 1, 2])
fails("math.prod([1, 'a'], start=None)", TypeError, "unsupported operand type(s) for *: 'NoneType' and 'int'")
fails('math.prod(5)', TypeError, "'int' object is not iterable"); fails('math.prod([1.5, 2**1100])', OverflowError, 'int too large to convert to float')
`, "dist": `
check('math.dist((0.0, 0.0), (2.0**1022, 1.0))', 2.0**1022); check('math.dist([2.0**1022, 0.5], [-2.0**1022, 0.0])', 2.0**1023)
check('math.dist((3.0, 0.0), (0.0, 4.0))', 5.0); check('math.dist((2.0**1020 * 3, 0.0), (0.0, 2.0**1020 * 4))', 2.0**1020 * 5)
`, "sumprod": `
check('math.sumprod([1.0, 1e16, -1e16], [1.0, 1.0, 1.0])', 1.0); check('math.sumprod([1, 2.5, 1e16, -1e16], [3, 1.0, 1.0, 1.0])', 5.5)
check('math.sumprod([True, 0.5, 1e16, -1e16], [1, 1.0, 1.0, 1.0])', 2.0); check('math.sumprod([2**62, 1.0, 1e100, -1e100], [1, 1.0, 1.0, 1.0])', 2.0**62 if __import__('struct').calcsize('l') == 8 else 0.0)
check('math.sumprod([True, True, 1.0, 1e100, -1e100], [True, 1, 1.0, 1.0, 1.0])', 0.0); check('math.sumprod([2, 3], [4, 5])', 23)
check('math.sumprod([2**62, -2**62], [1, 1])', 0); check('math.sumprod([], [])', 0)
fails('math.sumprod([1], [1, 2])', ValueError, 'Inputs are not the same length')
`} {
		t.Run(name, func(t *testing.T) {
			if err := r.Exec("<core-math-"+name+">", src); err != nil {
				t.Error(err)
			}
		})
	}
}

// TestCoreMathPoll runs math's kernels over 70000 items with an interrupt pending: each polls in its
// loop and ends the call with the interrupt's error. Over three items no poll comes, and they answer.
func TestCoreMathPoll(t *testing.T) {
	r, list := kernelRuntime(t)
	if err := r.Exec("<core-math-poll>", "sixes = [6] * 70000\nones = ([1] * 70000,)\nfloats = ([1.5] * 70000, [2.0] * 70000)\n"+
		"ints = ([3] * 70000, [5] * 70000)\nshort = ([1.5] * 3, [2.0] * 3)\n"); err != nil {
		t.Fatal(err)
	}
	sixes, ones, floats, ints, short := list("sixes"), list("ones"), list("floats"), list("ints"), list("short")
	for _, c := range []struct {
		name        string
		fn          func(*Runtime, []Value) (Value, error)
		long, brief []Value
	}{
		{"gcd", mathGcdFn, sixes, sixes[:3]},
		{"lcm", mathLcmFn, sixes, sixes[:3]},
		{"prod", mathProdFn, ones, short[:1]},
		{"prod floats", mathProdFn, floats[:1], short[:1]},
		{"prod start", mathProdKwFn, []Value{ones[0], Int(2)}, []Value{short[0], Int(2)}},
		{"dist", mathDistFn, floats, short},
		{"sumprod", mathSumprodFn, ints, short},
		{"sumprod floats", mathSumprodFn, floats, short},
	} {
		r.Interrupt()
		if _, err := c.fn(r, c.long); !errors.Is(err, ErrInterrupted) {
			t.Errorf("%s over 70000 items: %v, want the interrupt", c.name, err)
		}
		if _, err := c.fn(r, c.brief); err != nil {
			t.Errorf("%s over three items: %v", c.name, err)
		}
		r.m.ClearInterrupt()
	}
}

// TestCoreFsum runs math.fsum's machine code on sums whose answers are stated here and counts the
// calls it left to Go: none for a list or tuple of floats and small ints whose partials fit the
// header's scratch words (a zero partial is never kept), one for each other iterable or item and for
// a sum of more partials.
func TestCoreFsum(t *testing.T) {
	r, _ := kernelRuntime(t)
	if err := r.Exec("<core-fsum>", numCoreChecks+"import math\n"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		src   string
		whole int
	}{
		{`check('math.fsum([])', 0.0); check('math.fsum([-0.0])', 0.0); check('math.fsum((1, 2, True))', 4.0); check('math.fsum([0.1] * 10)', 1.0)`, 0},
		{`check('math.fsum([2.0**53, -0.5, -2.0**-54])', 2.0**53 - 1.0); check('math.fsum([2.0**53, 1.0, 2.0**-100])', 2.0**53 + 2.0)`, 0},
		{`check('math.fsum([1e16, 1., 1e-16])', 10000000000000002.0); check('math.fsum([0.5] * 70000)', 35000.0)`, 0},
		{`check('math.fsum([2.0**(60*k) for k in range(-16, 16)])', 2.0**900); check('math.fsum([(-1)**k * 2.0**(60*k) for k in range(-16, 16)])', -2.0**900)`, 0},
		{`check('math.fsum([float("inf"), 1.5])', float('inf')); fails('math.fsum([1e308, 1e308])', OverflowError, 'intermediate overflow in fsum')`, 0},
		{`fails('math.fsum([float("inf"), float("-inf")])', ValueError, '-inf + inf in fsum')`, 0},
		{`check('math.fsum([2.0**(60*k) for k in range(-17, 16)])', 2.0**900)`, 1},
		{`check('math.fsum(iter([1.5, 2]))', 3.5)`, 1},
		{`check('math.fsum([2**70, 1.5])', 2.0**70 + 1.5)`, 1},
	} {
		before := r.Stats.MathWhole[coreout.MathFsum]
		if err := r.Exec("<core-fsum>", c.src+"\n"); err != nil {
			t.Fatalf("%s: %s", c.src, r.FormatException(err))
		}
		if got := r.Stats.MathWhole[coreout.MathFsum] - before; got != c.whole {
			t.Errorf("%s: the kernel left %d calls to Go, want %d", c.src, got, c.whole)
		}
	}
}
