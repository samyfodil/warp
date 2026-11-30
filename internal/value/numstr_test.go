package value

import "math"

import "testing"

// NumberToString implements ECMAScript Number::toString (radix 10): shortest round-tripping digits
// with JS's own exponential thresholds (n > 21 or n <= -6), which differ from Go's 'g' format.
func TestNumberToString(t *testing.T) {
	cases := []struct {
		f    float64
		want string
	}{
		{0, "0"}, {math.Copysign(0, -1), "0"}, // +0 and -0 both "0"
		{1, "1"}, {-1, "-1"}, {100, "100"}, {255, "255"},
		{1.5, "1.5"}, {0.1, "0.1"}, {12345.678, "12345.678"},
		{1e9, "1000000000"},             // Go 'g' gives "1e+09"
		{1e20, "100000000000000000000"}, // last non-exponential integer form
		{1e21, "1e+21"},                 // first exponential (n > 21)
		{1e22, "1e+22"},
		{0.0001, "0.0001"}, {1e-6, "0.000001"}, // last non-exponential fraction (n > -6)
		{1e-7, "1e-7"}, // first exponential fraction (n <= -6)
		{5e-324, "5e-324"}, {9007199254740991, "9007199254740991"},
		{-1e9, "-1000000000"},
		{math.NaN(), "NaN"}, {math.Inf(1), "Infinity"}, {math.Inf(-1), "-Infinity"},
	}
	for _, c := range cases {
		if got := NumberToString(c.f); got != c.want {
			t.Errorf("NumberToString(%v) = %q, want %q", c.f, got, c.want)
		}
	}
}
