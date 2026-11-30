package runtime

import (
	"math/big"
	"testing"
)

// ECMA-402 ToIntlMathematicalValue reads a String argument with the StringNumericValue of its
// StringNumericLiteral — an exact MATHEMATICAL value. Routing it through a float64 caps the result at
// 17 significant digits, so the whole format
// pipeline has to carry the exact rational.
func TestNumberFormatDecimalStringIsExact(t *testing.T) {
	cases := []struct{ src, want string }{
		// 22 digits survive only if nothing round-trips through a double.
		{`new Intl.NumberFormat("en-US").format("1234567890123456789012")`, "1,234,567,890,123,456,789,012"},
		{`new Intl.NumberFormat("en-US",{maximumFractionDigits:20}).format("1.0000000000000001")`, "1.0000000000000001"},
		{`new Intl.NumberFormat("en-US",{maximumFractionDigits:20}).format("-1.0000000000000001")`, "-1.0000000000000001"},
		{`new Intl.NumberFormat("en-US",{maximumFractionDigits:20}).format("987654321987654321")`, "987,654,321,987,654,321"},
		{`new Intl.NumberFormat("en-US",{maximumFractionDigits:20}).format("-987654321987654321")`, "-987,654,321,987,654,321"},
		// "100000" must not be confused with Infinity, and the small/simple forms must not regress.
		{`new Intl.NumberFormat("en-US").format("100000")`, "100,000"},
		{`new Intl.NumberFormat("en-US").format("-100000")`, "-100,000"},
		{`new Intl.NumberFormat("en-US").format("1e3")`, "1,000"},
		{`new Intl.NumberFormat("en-US",{maximumFractionDigits:20}).format("0.000001")`, "0.000001"},
		// A BigInt is ℝ(primValue), likewise exact.
		{`new Intl.NumberFormat("en-US").format(12345678901234567890123n)`, "12,345,678,901,234,567,890,123"},
		// Non-numeric strings are not-a-number; "Infinity"/"-Infinity" are the only infinite spellings.
		{`new Intl.NumberFormat("en-US").format("nonsense")`, "NaN"},
		{`new Intl.NumberFormat("en-US").format("Infinity")`, "∞"},
		{`new Intl.NumberFormat("en-US").format("-Infinity")`, "-∞"},
		{`new Intl.NumberFormat("en-US").format("")`, "0"},
		// The exact value drives significant-digit and scientific rendering too.
		{`new Intl.NumberFormat("en-US",{maximumSignificantDigits:21}).format("123456789012345678901")`, "123,456,789,012,345,678,901"},
		{`new Intl.NumberFormat("en-US",{notation:"scientific",maximumFractionDigits:20}).format("1234567890123456789012")`, "1.23456789012345678901E21"},
		// Number arguments keep the pre-existing shortest-round-trip decimal semantics: 1.075 is stored
		// as 1.07499…, but the spec rounds the DECIMAL "1.075", so the 0.05 increment lands on 1.10.
		{`new Intl.NumberFormat("en-US",{minimumFractionDigits:2,maximumFractionDigits:2,roundingIncrement:5}).format(1.075)`, "1.10"},
		{`new Intl.NumberFormat("en-US").format(-0)`, "-0"},
		{`new Intl.NumberFormat("en-US").format(NaN)`, "NaN"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
}

// mvFromString is the StringNumericValue evaluator: it must reject exactly what the JS grammar
// rejects (underscores, trailing junk, hex floats) and evaluate what it accepts without loss.
func TestMVFromString(t *testing.T) {
	rat := func(s string) *big.Rat {
		r, ok := new(big.Rat).SetString(s)
		if !ok {
			t.Fatalf("bad test rational %q", s)
		}
		return r
	}
	exact := map[string]*big.Rat{
		"1234567890123456789012":  rat("1234567890123456789012"),
		"  42  ":                  rat("42"),
		"1e3":                     rat("1000"),
		"1E-3":                    rat("1/1000"),
		".5":                      rat("1/2"),
		"5.":                      rat("5"),
		"+7":                      rat("7"),
		"-7":                      rat("-7"),
		"0x10":                    rat("16"),
		"0b101":                   rat("5"),
		"0o17":                    rat("15"),
		"0.000000000000000000001": rat("1/1000000000000000000000"),
		// "1e400" overflows a double to +∞ but its mathematical value is finite.
		"1e30": rat("1000000000000000000000000000000"),
	}
	for in, want := range exact {
		got := mvFromString(in)
		if got.kind != mvFinite {
			t.Errorf("mvFromString(%q).kind = %v, want finite", in, got.kind)
			continue
		}
		if got.r.Cmp(want) != 0 {
			t.Errorf("mvFromString(%q) = %s, want %s", in, got.r.RatString(), want.RatString())
		}
	}
	for _, in := range []string{"abc", "1_000", "0x1p3", "1 2", "--1", "1e", "Inf", "NaN", "0x"} {
		if got := mvFromString(in); got.kind != mvNaN {
			t.Errorf("mvFromString(%q).kind = %v, want NaN", in, got.kind)
		}
	}
	if got := mvFromString("-0"); got.kind != mvNegZero {
		t.Errorf(`mvFromString("-0").kind = %v, want negative-zero`, got.kind)
	}
	if got := mvFromString("Infinity"); got.kind != mvPosInf {
		t.Errorf(`mvFromString("Infinity").kind = %v, want +inf`, got.kind)
	}
	// Past the digit budget the magnitude saturates rather than allocating an unbounded integer.
	if got := mvFromString("1e999999999999999999999"); got.kind != mvPosInf {
		t.Errorf("huge exponent kind = %v, want +inf", got.kind)
	}
	if got := mvFromString("-1e999999999999999999999"); got.kind != mvNegInf {
		t.Errorf("huge negative exponent kind = %v, want -inf", got.kind)
	}
	if got := mvFromString("1e-999999999999999999999"); got.kind != mvFinite || got.r.Sign() <= 0 {
		t.Errorf("tiny exponent must stay finite and strictly positive, got kind %v", got.kind)
	}
}

// ratExponent is floor(log10(|r|)) computed exactly — math.Log10 cannot see a value that overflows a
// double, and the scientific-notation mantissa depends on getting it right.
func TestRatExponentExact(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"1", 0}, {"9", 0}, {"10", 1}, {"999", 2}, {"1000", 3},
		{"1/2", -1}, {"1/1000", -3}, {"999/1000", -1},
		{"1234567890123456789012", 21},
	}
	for _, c := range cases {
		r, _ := new(big.Rat).SetString(c.in)
		if got := ratExponent(r, false); got != c.want {
			t.Errorf("ratExponent(%s) = %d, want %d", c.in, got, c.want)
		}
	}
	// engineering floors to a multiple of 3, including on the negative side
	r, _ := new(big.Rat).SetString("1/2")
	if got := ratExponent(r, true); got != -3 {
		t.Errorf("ratExponent(0.5, engineering) = %d, want -3", got)
	}
}
