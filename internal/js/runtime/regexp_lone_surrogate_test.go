package runtime

import "testing"

// TestRegExpLoneSurrogatePattern: a RegExp pattern is a sequence of UTF-16 code units (22.2.1
// PatternCharacter, 22.2.2.2 with [[Unicode]] false), so an unpaired surrogate in it is an ordinary
// character that must match the same unit in the subject. The pattern is WTF-8 in mem and Go's []rune
// turns a 3-byte lone-surrogate form into THREE U+FFFD, so rePatternForMatcher (regexp_engine.go)
// re-spells every surrogate (and astral rune) as a \uXXXX escape before compiling.
//
// Ablate: make rePatternForMatcher's `needs` predicate ignore surrogates (`return !unicode && r >
// 0xFFFF`) — every lone_* row fails.
func TestRegExpLoneSurrogatePattern(t *testing.T) {
	// The lone surrogates are built in JS so this file stays ASCII and the units are unambiguous.
	const prelude = `var h = String.fromCharCode(0xD800); var l = String.fromCharCode(0xDC00); `
	for _, c := range []struct{ name, src, want string }{
		{"lone_high_matches_itself", `"" + new RegExp(h).test(h)`, "true"},
		{"lone_low_matches_inside_text", `"" + new RegExp(l).test("a" + l + "b")`, "true"},
		{"lone_surrogate_in_a_class", `"" + new RegExp("[" + h + "]").test(h)`, "true"},
		{"lone_surrogate_under_u_flag", `"" + new RegExp(h, "u").test(h)`, "true"},
		{"lone_surrogate_under_i_flag", `"" + new RegExp(h, "i").test(h)`, "true"},
		{"lone_surrogate_replaces", `("x" + h + "y").replace(new RegExp(h), "Q")`, "xQy"},
		{"lone_surrogate_alternative", `"" + new RegExp(h + "|z").test("z")`, "true"},
		{"class_of_both_halves_matches_the_low_one", `"" + new RegExp("[" + h + l + "]").test(l)`, "true"},
		// `\` + a surrogate is an IdentityEscape, i.e. the surrogate itself; `\\` + a surrogate is an
		// escaped backslash FOLLOWED by the surrogate. These pin that the rewrite drops the first
		// backslash and keeps the second pair intact.
		{"identity_escaped_surrogate", `"" + new RegExp("\\" + h).test(h)`, "true"},
		{"escaped_backslash_then_surrogate", `"" + new RegExp("\\\\" + h).test("\\" + h)`, "true"},
		// `.source` already round-tripped the unit; it must still be ONE unit, not three U+FFFD.
		{"source_is_still_one_code_unit", `"" + new RegExp(h).source.length`, "1"},
		{"source_is_still_d800", `"" + new RegExp(h).source.charCodeAt(0)`, "55296"},

		// --- NEGATIVE: what must NOT change ---
		// A high surrogate is not a low surrogate: the rewrite must not collapse them to one class.
		{"high_does_not_match_low", `"" + new RegExp("a" + h + "b").test("a" + l + "b")`, "false"},
		// The astral half of the same rewrite (formerly reEncodeNonUnicodePattern).
		{"astral_literal_matches_non_unicode", `"" + new RegExp("\u{1F600}").test("a\u{1F600}b")`, "true"},
		{"astral_literal_replaces", `"a\u{1F600}b".replace(/\u{1F600}/u, "X")`, "aXb"},
		{"astral_is_one_char_under_u", `"" + /^.$/u.test("\u{1F600}")`, "true"},
		{"astral_is_two_units_without_u", `"" + /^..$/.test("\u{1F600}")`, "true"},
		{"astral_in_a_class_under_u", `"" + /[\u{1F600}]/u.test("\u{1F600}")`, "true"},
		// A pattern with nothing to rewrite takes the identity fast path and is unaffected.
		{"plain_pattern_unaffected", `"" + new RegExp("a+b").test("aab")`, "true"},
	} {
		if got := evalStr(t, prelude+c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestRePatternForMatcher pins the rewrite itself, which the JS rows above can only observe
// indirectly. The interesting cases are the ones where a backslash decides whether a character is
// rewritten at all: `\` + X is an IdentityEscape and must become the escape for X ALONE, while `\\` +
// X is an escaped backslash that must keep its backslash and rewrite only X.
func TestRePatternForMatcher(t *testing.T) {
	const hi, lo = "\xed\xa0\x80", "\xed\xb0\x80" // WTF-8 for the unpaired U+D800 / U+DC00
	for _, c := range []struct {
		name, in string
		unicode  bool
		want     string
	}{
		{"nothing_to_do", `a+b`, false, `a+b`},
		{"nothing_to_do_unicode", `a+b`, true, `a+b`},
		{"lone_high", hi, false, `\uD800`},
		{"lone_low_in_context", "a" + lo + "b", false, `a\uDC00b`},
		{"lone_high_unicode_too", hi, true, `\uD800`},
		{"identity_escape_drops_the_backslash", `\` + hi, false, `\uD800`},
		{"escaped_backslash_keeps_it", `\\` + hi, false, `\\\uD800`},
		{"astral_splits_into_units", "\U0001F600", false, `\uD83D\uDE00`},
		{"astral_kept_whole_under_u", "\U0001F600", true, "\U0001F600"},
		{"non_rewritten_escape_kept_as_is", `\n` + hi, false, `\n\uD800`},
	} {
		if got := rePatternForMatcher(c.in, c.unicode); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
