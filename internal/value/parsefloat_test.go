package value

import (
	"math"
	"math/big"
	"math/rand"
	"strconv"
	"strings"
	"testing"
)

// exact is s rounded to the nearest binary64 through big.Rat, which is exact at any length.
func exact(t *testing.T, s string) float64 {
	t.Helper()
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		t.Fatalf("big.Rat cannot parse %.40s", s)
	}
	f, _ := r.Float64()
	if strings.HasPrefix(s, "-") && f == 0 {
		f = math.Copysign(0, -1)
	}
	return f
}

// halfway is the midpoint between f and the next float64 up, exactly, as m*10**e.
func halfway(f float64) (*big.Int, int64) {
	m := new(big.Rat).Add(new(big.Rat).SetFloat64(f), new(big.Rat).SetFloat64(math.Nextafter(f, math.Inf(1))))
	m.Quo(m, big.NewRat(2, 1))
	e := int64(0)
	for !m.IsInt() {
		m.Mul(m, big.NewRat(10, 1))
		e--
	}
	return m.Num(), e
}

func TestParseFloatLong(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	digits := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte('0' + rng.Intn(10))
		}
		b[0] = byte('1' + rng.Intn(9))
		return string(b)
	}
	cases := []string{
		// what test_strtod's boundaries build: an integer part past 800 digits and a negative exponent
		"17976931348623158076026537841779089884321521909226052775319988319653368568928416247615265922507727" + strings.Repeat("3", 780) + "e-559",
		"22250738585072013831" + strings.Repeat("0", 900) + "e-1247",
		"-" + strings.Repeat("9", 1000) + "e-1000",
		"0." + strings.Repeat("0", 900) + "1e900",
		strings.Repeat("0", 900) + "1.5",
		"1" + strings.Repeat("0", 1000),
		"1" + strings.Repeat("0", 1000) + "e-1000",
	}
	for range 200 {
		n := 801 + rng.Intn(400)
		e := rng.Intn(1400) - n - 300
		cases = append(cases, digits(n)+"e"+strconv.Itoa(e))
		cut := 1 + rng.Intn(n-1)
		s := digits(n)
		cases = append(cases, s[:cut]+"."+s[cut:]+"E+"+strconv.Itoa(rng.Intn(300)))
	}
	// test_strtod's boundaries: a 20-digit approximation of a power of two, the overflow bound or the
	// smallest normal, scaled by 10**j with digits added below; their leading digits leave strconv's
	// fast path undecided, so it parses them as a decimal.
	for _, b := range []struct {
		n    string
		e, u int64
	}{{"10000000000000000000", -19, 1110}, {"17976931348623159077", 289, 1995}, {"22250738585072013831", -327, 4941}} {
		for _, j := range []int64{790, 801, 850, 900, 999} {
			scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(j), nil)
			n, _ := new(big.Int).SetString(b.n, 10)
			n.Mul(n, scale)
			span := new(big.Int).Mul(big.NewInt(6*b.u), scale)
			n.Add(n, new(big.Int).Sub(new(big.Int).Rand(rng, span), new(big.Int).Rsh(span, 1)))
			cases = append(cases, n.String()+"e"+strconv.FormatInt(b.e-j, 10))
		}
	}
	// A midpoint decides the rounding: these are one at, below and above it, as integers longer than
	// strconv's 800 digits.
	for _, f := range []float64{1, 0x1.fffffffffffffp+1023 / 2, 0x1.ffffffffffffep+1023, 0x1p-1022, 5e-324, 1e23, 0x1.0000000000001p+0} {
		m, e := halfway(f)
		k := int64(900 - len(m.String()))
		m.Mul(m, new(big.Int).Exp(big.NewInt(10), big.NewInt(k), nil))
		for _, d := range []int64{0, -1, 1} {
			cases = append(cases, new(big.Int).Add(m, big.NewInt(d)).String()+"e"+strconv.FormatInt(e-k, 10))
		}
	}
	for _, s := range cases {
		got, err := ParseFloat(s)
		if want := exact(t, s); got != want || math.Signbit(got) != math.Signbit(want) {
			t.Errorf("ParseFloat(%.30s…%d digits) = %x (%v), want %x", s, len(s), got, err, want)
		}
	}
	for _, s := range []string{strings.Repeat("1", 900) + "x", strings.Repeat("1", 900) + "e", "+" + strings.Repeat(".", 900)} {
		if _, err := ParseFloat(s); err == nil {
			t.Errorf("ParseFloat(%.30s…) accepted it", s)
		}
	}
}
