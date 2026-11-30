package runtime

import "testing"

// TestBalanceTimeDurationDoesNotWrap pins that balancing an internal time duration goes through
// big.Float rather than big.Int.Int64(), which wraps once the quotient leaves int64.
func TestBalanceTimeDurationDoesNotWrap(t *testing.T) {
	runR4(t, []r4Case{
		{"milliseconds at the limit, doubled",
			`var d = Temporal.Duration.from({milliseconds: 9007199254740991487}); d.add(d);`,
			"throws:RangeError"},
		{"microseconds at the limit, doubled",
			`var d = Temporal.Duration.from({microseconds: 9007199254740991475711}); d.add(d);`,
			"throws:RangeError"},
		{"nanoseconds at the limit, doubled",
			`var d = Temporal.Duration.from({nanoseconds: 9007199254740991463129087}); d.add(d);`,
			"throws:RangeError"},
		{"and negatively",
			`var d = Temporal.Duration.from({milliseconds: -9007199254740991487}); d.subtract(d.negated());`,
			"throws:RangeError"},
		{"a balanced nanosecond component past the limit",
			`new Temporal.Duration(0,0,0,0,0,0,Number.MAX_SAFE_INTEGER,488).round(
			   {largestUnit:"nanoseconds", roundingIncrement:1});`,
			"throws:RangeError"},
		{"an in-range balance keeps full float64 precision",
			`String(new Temporal.Duration(0,0,0,0,0,0,8692288669465520,513).round(
			   {largestUnit:"milliseconds"}).milliseconds);`,
			"8692288669465520000"},
	})
}
