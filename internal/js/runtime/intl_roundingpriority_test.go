package runtime

import "testing"

// roundingPriority "morePrecision"/"lessPrecision" must be applied, not just stored:
// FormatNumericToString step 5
// computes BOTH ToRawPrecision and ToRawFixed and picks by rounding magnitude — e − maxSig + 1 against
// −maxFrac — so neither constraint alone determines the output.
func TestNumberFormatRoundingPriority(t *testing.T) {
	cases := []struct{ src, want string }{
		// maximumSignificantDigits defaults to 21, so ToRawPrecision keeps far more places than the
		// default maximumFractionDigits of 3: morePrecision takes it, lessPrecision takes the fixed one.
		{`new Intl.NumberFormat("en", {roundingPriority:"morePrecision", minimumSignificantDigits:2, minimumFractionDigits:2}).format(1)`, "1.0"},
		{`new Intl.NumberFormat("en", {roundingPriority:"lessPrecision", minimumSignificantDigits:2, minimumFractionDigits:2}).format(1)`, "1.00"},
		// Explicit maxima on both sides, ToRawFixed the more precise of the two.
		{`new Intl.NumberFormat("en", {roundingPriority:"morePrecision", maximumSignificantDigits:2, maximumFractionDigits:2}).format(1.23)`, "1.23"},
		{`new Intl.NumberFormat("en", {roundingPriority:"lessPrecision", maximumSignificantDigits:2, maximumFractionDigits:2}).format(1.23)`, "1.2"},
		// …and the other way round: ToRawPrecision the more precise.
		{`new Intl.NumberFormat("en", {roundingPriority:"morePrecision", maximumSignificantDigits:3, maximumFractionDigits:1}).format(1.234)`, "1.23"},
		{`new Intl.NumberFormat("en", {roundingPriority:"lessPrecision", maximumSignificantDigits:3, maximumFractionDigits:1}).format(1.234)`, "1.2"},
		// The magnitude is the exponent of the ROUNDED result, so a value below 1 shifts it.
		{`new Intl.NumberFormat("en", {roundingPriority:"morePrecision", maximumSignificantDigits:2, maximumFractionDigits:2}).format(0.01234)`, "0.012"},
		{`new Intl.NumberFormat("en", {roundingPriority:"lessPrecision", maximumSignificantDigits:2, maximumFractionDigits:2}).format(0.01234)`, "0.01"},
		// "auto" is unchanged: significant digits win when present, else fraction digits.
		{`new Intl.NumberFormat("en", {minimumSignificantDigits:2, minimumFractionDigits:2}).format(1)`, "1.0"},
		{`new Intl.NumberFormat("en", {minimumFractionDigits:2}).format(1)`, "1.00"},
		// Both rounding types still report all four digit fields from resolvedOptions.
		{`new Intl.NumberFormat("en", {roundingPriority:"morePrecision"}).resolvedOptions().roundingPriority`, "morePrecision"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
}
