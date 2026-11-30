package runtime

import "testing"

// TestNumberFormatTiesAwayFromZero: toFixed and toPrecision must break an EXACT decimal tie by picking
// the larger n, and toFixed must decide its sign with "x < 0" rather than with the sign bit.
//
// strconv.FormatFloat rounds half-to-EVEN and formats -0 from the sign bit, so:
//
//	(8.125).toFixed(2)      // "8.13": 8.125 is exactly 65/8, a tie; toFixed step 10.a picks the larger n
//	(-0).toFixed(2)         // "0.00": step 9 is "If x < 0", and -0 < 0 is false
//
// The tie is only visible on the float's exact value, so formatFixed rounds over a big.Rat, as
// toExponential does (exponentialDigitsHalfUp), which also feeds toPrecision. dyadicExp keeps the cost
// off the common path: x × 10^f is a half-integer only when x is m × 2^-(f+1) with m odd.
//
// The shared rounder seeds the decimal exponent as floor(log10 x) corrected against the exact value, not
// from the SHORTEST form, which is one too high when it rounds up across a power of ten:
// (1e-21).toPrecision(16) must be "9.999999999999999e-22".
//
// Ablate: restore `strconv.FormatFloat(x, 'f', int(f), 64)` in hostNumberToFixed — the eight toFixed
// rows fail; restore `strconv.FormatFloat(math.Abs(x), 'e', p-1, 64)` in formatPrecision — the
// toPrecision tie rows fail.
// Every row checked against node 23.11 and bun 1.3.13, which agree on all of them.
func TestNumberFormatTiesAwayFromZero(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// ── toFixed: an exact tie goes UP (away from zero, after the sign is split off) ──
		{"exact_tie_rounds_up", `(8.125).toFixed(2)`, "8.13"},
		{"half_integer_ties",
			`[(0.5).toFixed(0), (1.5).toFixed(0), (2.5).toFixed(0), (3.5).toFixed(0)].join(",")`,
			"1,2,3,4"}, // half-to-even would give 0,2,2,4
		{"negative_ties_go_away_from_zero",
			`[(-0.5).toFixed(0), (-2.5).toFixed(0), (-8.125).toFixed(2)].join(",")`, "-1,-3,-8.13"},
		{"quarter_and_eighth_ties",
			`[(1.25).toFixed(1), (0.125).toFixed(2), (0.375).toFixed(2), (2.675).toFixed(2)].join(",")`,
			"1.3,0.13,0.38,2.67"}, // 2.675 is NOT a tie: the double is just below 2.675
		{"eighths_sweep",
			`var a = []; for (var i = 0; i < 16; i++) a.push((i/8).toFixed(2)); a.join(",")`,
			"0.00,0.13,0.25,0.38,0.50,0.63,0.75,0.88,1.00,1.13,1.25,1.38,1.50,1.63,1.75,1.88"},
		// NEGATIVE rows: a value that only LOOKS like a tie in decimal is not one in binary, and must
		// keep strconv's correctly-rounded answer. "Round .5 up" applied to the decimal text would
		// wrongly give 1.01 / 1.5 / 0.62 here.
		{"not_a_tie_is_unchanged",
			`[(1.005).toFixed(2), (1.45).toFixed(1), (8.135).toFixed(2), (0.615).toFixed(2)].join(",")`,
			"1.00,1.4,8.13,0.61"},

		// ── toFixed: -0 is not negative ──
		{"negative_zero_has_no_sign", `[(-0).toFixed(0), (-0).toFixed(2)].join(",")`, "0,0.00"},
		{"underflow_to_negative_zero",
			`[Math.round(-0.2).toFixed(1), (-1e-400).toFixed(2), (-0).toFixed(20)].join(",")`,
			"0.0,0.00,0.00000000000000000000"},
		// NEGATIVE row: a genuinely negative value that merely ROUNDS to zero keeps its "-".
		{"tiny_negative_keeps_its_sign",
			`[(-0.0001).toFixed(2), (-0.004).toFixed(2)].join(",")`, "-0.00,-0.00"},

		// ── toFixed: the paths around the rounding, untouched ──
		{"large_and_wide",
			`[(1e20).toFixed(2), (1e21).toFixed(2), (1234.5678).toFixed(6), (0.1).toFixed(20)].join(",")`,
			"100000000000000000000.00,1e+21,1234.567800,0.10000000000000000555"},
		{"zero_and_integers",
			`[(0).toFixed(0), (0).toFixed(3), (1).toFixed(0), (100).toFixed(2)].join(",")`,
			"0,0.000,1,100.00"},

		// ── toPrecision: same tie rule (step 10.b, "n × 10^(e-p+1) is larger") ──
		{"toprecision_exact_tie_rounds_up",
			`[(1.25).toPrecision(2), (8.125).toPrecision(3), (1.25e21).toPrecision(2)].join(",")`,
			"1.3,8.13,1.3e+21"},
		{"toprecision_not_a_tie_is_unchanged",
			`[(1.35).toPrecision(2), (123.5).toPrecision(3), (0.000001255).toPrecision(3)].join(",")`,
			"1.4,124,0.00000126"},
		// The exponent is x's OWN leading-digit exponent, not the shortest form's.
		{"toprecision_leading_digit_exponent",
			`[(1e-21).toPrecision(16), (1e-21).toPrecision(17), (1e-21).toPrecision(1)].join(",")`,
			"9.999999999999999e-22,9.9999999999999991e-22,1e-21"},
		{"toprecision_carry_bumps_the_exponent",
			`[(9.99).toPrecision(2), (999.9).toPrecision(3), (0.0000099).toPrecision(1)].join(",")`,
			"10,1.00e+3,0.00001"},
		{"toprecision_negative_zero_and_zero",
			`[(-0).toPrecision(3), (0).toPrecision(1), (0).toPrecision(3)].join(",")`, "0.00,0,0.00"},

		// ── toExponential shares the rounder and is ties-away ──
		{"toexponential_ties_still_away_from_zero",
			`[(25).toExponential(0), (8.5).toExponential(0), (1.25).toExponential(1)].join(",")`,
			"3e+1,9e+0,1.3e+0"},
		{"toexponential_leading_digit_exponent",
			`[(1e-21).toExponential(15), (9.99).toExponential(1)].join(",")`,
			"9.999999999999999e-22,1.0e+1"},

		// NEGATIVE row: ToString(x) is a different algorithm and must not have moved.
		{"tostring_radix_10_unchanged",
			`[(8.125).toString(), (1e21).toString(), (0.1).toString()].join(",")`, "8.125,1e+21,0.1"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
