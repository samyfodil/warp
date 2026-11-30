package runtime

import (
	"testing"
	"time"

	"github.com/samyfodil/warp/internal/mem"
)

// TestParseNumericExactness: parseFloat and parseInt must produce the same Number as ToNumber does for
// the same digits — parseFloat(s) === Number(s) for every string both accept.
//
// parseFloat (19.2.4 → StringNumericValue): a literal whose mathematical value overflows the double
// range ROUNDS to ±∞, it is not unparsable. Go signals that with ErrRange while still returning the
// correctly rounded ±Inf, so parseFloat("1e1000") must be Infinity.
//
// parseInt (19.2.5 steps 17-18): mathInt is ONE exact integer and 𝔽(mathInt) rounds it ONCE, so
// parseInt("999999999999999999999999") is 1e+24, not the compounded error of a float64 digit loop.
//
// radixDigitsToFloat keeps the cheap uint64 accumulation but abandons it the moment the running value
// could leave the exactly-representable integers, and redoes the whole digit string in big.Int; a
// 15-digit input therefore costs no allocation.
//
// Ablate: restore `if err != nil { return NaN }` in hostParseFloat — the parsefloat_overflow rows fail;
// restore `n, any = n*float64(radix)+float64(d), true` — the parseint_long rows fail.
// Every row checked against node 23.11 and bun 1.3.13; where they disagree the row says so.
func TestParseNumericExactness(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// ── parseFloat: overflow rounds to ±Infinity ──
		{"parsefloat_overflow_is_infinity", `String(parseFloat("1e1000"))`, "Infinity"},
		{"parsefloat_overflow_family",
			`[parseFloat("1e400"), parseFloat("-2e999"), parseFloat("1e309"), parseFloat("1".repeat(400))].join(",")`,
			"Infinity,-Infinity,Infinity,Infinity"},
		{"parsefloat_agrees_with_number",
			`["1e1000","1e400","-2e999","1e309","1e-1000"].map(function (s) { return parseFloat(s) === Number(s) }).join(",")`,
			"true,true,true,true,true"},
		// Underflow rounds the other way, to a signed zero — 1/x exposes the sign.
		{"parsefloat_underflow_is_zero",
			`[1/parseFloat("1e-1000"), 1/parseFloat("-1e-1000"), parseFloat("5e-324")].join(",")`,
			"Infinity,-Infinity,5e-324"},
		// NEGATIVE rows: a string with no parsable prefix is still NaN, and a parsable prefix still
		// wins over the junk after it. Accepting ErrRange must not have turned into accepting garbage.
		{"parsefloat_junk_is_still_nan",
			`[parseFloat("abc"), parseFloat(""), parseFloat("e5"), parseFloat("+"), parseFloat(".")].join(",")`,
			"NaN,NaN,NaN,NaN,NaN"},
		{"parsefloat_prefix_still_wins",
			`[parseFloat("3.14xyz"), parseFloat("  1.5e2z"), parseFloat("0x10"), parseFloat("1e")].join(",")`,
			"3.14,150,0,1"},
		// Past 800 digits strconv misplaces the point of an integer mantissa; value.ParseFloat does not.
		// h is the midpoint between the largest double and 2**1024, which rounds to even: overflow.
		{"long_decimal_rounds_correctly",
			`(function () { var h = (2n**1024n - 2n**970n) * 10n**600n, at = h + "e-600", below = (h - 1n) + "e-600";
			   return [Number(at), Number(below), parseFloat(below), JSON.parse(below), eval(below), Number("1" + "0".repeat(900) + "e-900")].join(",") })()`,
			"Infinity,1.7976931348623157e+308,1.7976931348623157e+308,1.7976931348623157e+308,1.7976931348623157e+308,1"},

		// ── parseInt: the exact integer is formed first, then rounded once ──
		{"parseint_long_decimal_rounds_once", `String(parseInt("999999999999999999999999"))`, "1e+24"},
		{"parseint_long_decimal_family",
			`["12345678901234567890","99999999999999999999","10000000000000000000000000","1234567890123456789"]
			   .map(function (s) { return String(parseInt(s)) }).join("|")`,
			"12345678901234567000|100000000000000000000|1e+25|1234567890123456800"},
		{"parseint_agrees_with_number",
			`["999999999999999999999999","12345678901234567890","99999999999999999999","1234567890123456789","9007199254740993"]
			   .map(function (s) { return parseInt(s) === Number(s) }).join(",")`,
			"true,true,true,true,true"},
		// The sign is applied to the rounded magnitude (step 19), so it cannot change the digits.
		{"parseint_sign_is_applied_after_rounding",
			`String(parseInt("-1234567890123456789"))`, "-1234567890123456800"},
		{"parseint_other_radices_exact",
			`[String(parseInt("ffffffffffffffffffffffff", 16)), String(parseInt("777777777777777777777777777", 8))].join("|")`,
			"7.922816251426434e+28|2.4178516392292583e+24"},
		// 36^18-1 exactly; node agrees, bun 1.3.13 says 1.0314424798490534e+28 and is the one drifting.
		{"parseint_base36_exact",
			`String(parseInt("zzzzzzzzzzzzzzzzzz", 36))`, "1.0314424798490537e+28"},
		{"parseint_overflow_is_infinity", `String(parseInt("9".repeat(400)))`, "Infinity"},

		// ── REGRESSION: the exact path must be bounded by the ANSWER, not by the input ──
		// big.Int.SetString is super-linear in the digit count, so a long attacker-supplied string would be a
		// CPU-DoS (see TestParseIntLongStringIsLinear). radixDigitsToFloat decides those arithmetically: m
		// significant radix-R digits denote at least R^(m-1), so past (m-1)·log2(R) ≥ 1024 the answer is ±∞
		// regardless of the digits. These rows pin that the early-out never changes ANY answer.
		{"parseint_huge_string_is_infinity",
			`[String(parseInt("9".repeat(100000))), String(parseInt("-9".repeat(1) + "9".repeat(99999))),
			  String(parseInt("z".repeat(50000), 36)), String(parseInt("1".repeat(50000), 2))].join("|")`,
			"Infinity|-Infinity|Infinity|Infinity"},
		// Leading zeros are not significant digits: a long run of them must NOT trip the ∞ short-circuit.
		{"parseint_leading_zeros_are_not_digits",
			`[String(parseInt("0".repeat(50000) + "42")), String(parseInt("0".repeat(2000) + "1e3")),
			  String(parseInt("0".repeat(5000), 36)), String(parseInt("-" + "0".repeat(3000) + "255", 16))].join("|")`,
			"42|1|0|-597"},
		// The widest still-FINITE inputs must survive the cutoff and stay exactly rounded: MAX_VALUE is
		// 309 decimal digits, 2^1023 is 1024 binary digits, 36^198 is 199 base-36 digits. Expected values
		// are the exact integers rounded once, from Python; node gets the base-36 one wrong
		// (1.4057081148316915e+308), which is the digit-by-digit rounding.
		{"parseint_widest_finite_values_survive",
			`[String(parseInt("17976931348623157" + "0".repeat(292))),
			  String(parseInt("1" + "0".repeat(1023), 2)),
			  String(parseInt("1" + "0".repeat(198), 36))].join("|")`,
			"1.7976931348623157e+308|8.98846567431158e+307|1.405708114831692e+308"},
		// One digit past the widest finite width is ∞ on both sides of the cutoff, so the boundary
		// cannot be observed: 310 decimal digits and 1026 binary digits are already out of range.
		{"parseint_one_past_finite_is_infinity",
			`[String(parseInt("1" + "0".repeat(309))), String(parseInt("1" + "0".repeat(1025), 2)),
			  String(parseInt("1" + "0".repeat(199), 36))].join("|")`,
			"Infinity|Infinity|Infinity"},
		// NEGATIVE rows: short inputs must be bit-identical, the prefix/radix rules are untouched, and
		// parseInt("-0") is still -0.
		{"parseint_short_inputs_unchanged",
			`[parseInt("0"), parseInt("42"), parseInt("-7"), parseInt("0x1f"), parseInt("123abc"), parseInt("1e3")].join(",")`,
			"0,42,-7,31,123,1"},
		{"parseint_junk_and_negative_zero",
			`[String(parseInt("abc")), String(parseInt("")), String(1/parseInt("-0"))].join(",")`,
			"NaN,NaN,-Infinity"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestParseIntLongStringIsLinear pins the COST of the exactness above, which the rows in
// TestParseNumericExactness cannot see.
//
// big.Int.SetString is super-linear in the digit count, so handing it the whole digit run would make
// parseInt on an attacker-supplied string a CPU-DoS (cf. TestArenaCapPacingIsNotQuadratic). With the ±∞
// early-out SetString never sees more than ~309 decimal (~1025 binary) digits, the only widths whose
// value can still be finite, so the time is flat in the input size.
//
// The bound is far above the early-out time and far below the quadratic time, so a loaded box cannot
// flake it while losing the early-out fails it outright.
// Ablation: drop the TrimLeft/maxDigits block in radixDigitsToFloat and this takes >9 s.
func TestParseIntLongStringIsLinear(t *testing.T) {
	v := New(mem.New(64<<20, 128<<10))
	defer v.Close()
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, src, want string }{
		{"3M decimal digits", `String(parseInt("9".repeat(3000000)))`, "Infinity"},
		{"1M base-36 digits", `String(parseInt("z".repeat(1000000), 36))`, "Infinity"},
		{"1M binary digits", `String(parseInt("1".repeat(1000000), 2))`, "Infinity"},
		// Leading zeros are stripped, not counted — this one must stay cheap AND stay finite.
		{"3M leading zeros", `String(parseInt("0".repeat(3000000) + "12345678901234567890"))`, "12345678901234567000"},
	} {
		start := time.Now()
		res, err := v.EvalScript(c.src)
		el := time.Since(start)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := v.ToString(res); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		if el > 2*time.Second {
			t.Errorf("%s: parseInt took %v — the exact path is handing the whole digit string to "+
				"big.Int again, which is a CPU-DoS on attacker-supplied input", c.name, el)
		}
		t.Logf("%-20s %v", c.name, el)
	}
}
