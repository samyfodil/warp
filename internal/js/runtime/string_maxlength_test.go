package runtime

import "testing"

// TestStringMaximumLength: every String producer that sizes a buffer from a caller-supplied length must
// check that length against the implementation-defined maximum string length (6.1.4) FIRST, and report
// the overflow as a catchable RangeError rather than a Go panic or OOM:
//
//	"a".padStart(Infinity, "z")
//	"a".padEnd(2 ** 40, "xy")
//	"ab".repeat(4611686018427387904)
//
// A repeat count past the maximum is a RangeError, never a shorter string. The rows past 2^31 are
// ones node (max 2^29-24) and bun (max 2^31-1) both reject, so they pin the behaviour and not warp's
// particular limit.
//
// The last three rows pin StringPaddingBuiltinsImpl's ORDER: step 4 returns S before step 6's
// ToString(fillString), so a filler is coerced when padding will happen (its toString runs BEFORE the
// RangeError) and not at all when the receiver already reaches maxLength, so
// `"abc".padStart(1, Symbol())` returns "abc".
//
// Ablate: drop either maxStringLength check in string_methods.go and the whole test binary dies.
// Every row checked against node 23.11 and bun 1.3.13.
func TestStringMaximumLength(t *testing.T) {
	// try_ evaluates src and reports a thrown error as its constructor name, the way the differential
	// driver does — a RangeError has to be OBSERVABLE from JS for the fix to mean anything.
	const try_ = `function t(f) { try { return "" + f() } catch (e) { return "E:" + e.constructor.name } } `
	for _, c := range []struct{ name, src, want string }{
		// ── String.prototype.repeat (22.1.3.16) ──────────────────────────────────────────────
		{"repeat_2_62", try_ + `t(function () { return "ab".repeat(4611686018427387904).length })`, "E:RangeError"},
		{"repeat_2_40", try_ + `t(function () { return "a".repeat(1099511627776).length })`, "E:RangeError"},
		{"repeat_maxint32", try_ + `t(function () { return "ab".repeat(2147483647).length })`, "E:RangeError"},
		{"repeat_2_32", try_ + `t(function () { return "a".repeat(4294967296).length })`, "E:RangeError"},
		// An empty receiver has no length to overflow, however absurd the count.
		{"repeat_empty_receiver_huge_count", try_ + `t(function () { return "".repeat(4611686018427387904).length })`, "0"},
		// NEGATIVE rows: the ordinary cases and the two pre-existing RangeErrors must be untouched.
		{"repeat_normal", try_ + `t(function () { return "ab".repeat(3) })`, "ababab"},
		{"repeat_truncates_fraction", try_ + `t(function () { return "ab".repeat(2.9) })`, "abab"},
		{"repeat_zero", try_ + `t(function () { return "[" + "ab".repeat(0) + "]" })`, "[]"},
		{"repeat_nan", try_ + `t(function () { return "[" + "ab".repeat(NaN) + "]" })`, "[]"},
		{"repeat_negative", try_ + `t(function () { return "a".repeat(-1) })`, "E:RangeError"},
		{"repeat_infinity", try_ + `t(function () { return "a".repeat(Infinity) })`, "E:RangeError"},
		{"repeat_negative_infinity", try_ + `t(function () { return "a".repeat(-Infinity) })`, "E:RangeError"},
		{"repeat_count_coercion_throws", try_ + `t(function () { return "a".repeat({valueOf: function () { throw new TypeError("x") }}) })`, "E:TypeError"},
		{"repeat_large_but_legal", try_ + `t(function () { return "ab".repeat(1000).length })`, "2000"},
		// The limit is in UTF-16 code units, so a multi-BYTE receiver is measured by its length, not
		// by its WTF-8 size.
		{"repeat_non_ascii_counts_units", try_ + `t(function () { return "é".repeat(4).length })`, "4"},

		// ── String.prototype.padStart / padEnd (22.1.3.17.1 StringPad) ───────────────────────
		{"padstart_infinity", try_ + `t(function () { return "a".padStart(Infinity, "z").length })`, "E:RangeError"},
		{"padstart_max_safe_integer", try_ + `t(function () { return "a".padStart(Number.MAX_SAFE_INTEGER, "z").length })`, "E:RangeError"},
		{"padend_2_40", try_ + `t(function () { return "a".padEnd(1099511627776, "xy").length })`, "E:RangeError"},
		{"padstart_2_32", try_ + `t(function () { return "a".padStart(4294967296, "z").length })`, "E:RangeError"},
		{"padend_2_31", try_ + `t(function () { return "a".padEnd(2147483648, "z").length })`, "E:RangeError"},
		// An empty filler pads nothing (StringPad step 3), so the length is never reached and there is
		// no RangeError however large it is.
		{"padstart_empty_fill_never_overflows", try_ + `t(function () { return "a".padStart(Infinity, "") })`, "a"},
		// NEGATIVE rows: ordinary padding, the default filler, and a maxLength that needs no padding.
		{"padstart_normal", try_ + `t(function () { return "a".padStart(5, "z") })`, "zzzza"},
		{"padend_normal", try_ + `t(function () { return "a".padEnd(5, "xy") })`, "axyxy"},
		{"pad_default_filler_is_space", try_ + `t(function () { return "[" + "a".padStart(4) + "]" })`, "[   a]"},
		{"pad_max_length_below_string", try_ + `t(function () { return "abc".padStart(2, "z") })`, "abc"},
		{"pad_explicit_empty_filler", try_ + `t(function () { return "abc".padStart(5, "") })`, "abc"},
		{"pad_max_length_coercion_throws", try_ + `t(function () { return "a".padStart({valueOf: function () { throw new TypeError("x") }}, "z") })`, "E:TypeError"},

		// ── StringPaddingBuiltinsImpl order: step 4 precedes step 6's ToString(fillString) ───
		{"pad_symbol_filler_throws_when_padding", try_ + `t(function () { return "abc".padStart(10, Symbol()) })`, "E:TypeError"},
		{"pad_symbol_filler_ignored_when_not_padding", try_ + `t(function () { return "abc".padStart(1, Symbol()) })`, "abc"},
		{"pad_filler_coerced_before_range_error",
			try_ + `var log = []; var fill = {toString: function () { log.push("fill"); return "z" }};
			 var r = t(function () { return "a".padStart(Infinity, fill) });
			 var r2 = t(function () { return "abc".padStart(1, fill) });
			 [r, r2, log.join("+")].join("|")`,
			"E:RangeError|abc|fill"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
