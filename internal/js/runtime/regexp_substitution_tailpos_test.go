package runtime

import "testing"

// TestGetSubstitutionTailPosClamped: GetSubstitution (22.1.3.19.1) specifies `$'` as "the substring of
// str from min(tailPos, stringLength)", where tailPos = position + matchLength. The min is normative
// because `matched` need not come from str: RegExp.prototype[@@replace] takes the matched text and index
// from the exec RESULT, so a user exec can report a match longer than what is left after position.
// An unclamped `s[tailPos:]` is a Go panic, which takes the whole process:
//
//	var re = /x/; re.exec = function () { return {0: "zz", index: 1, length: 1} };
//	"ab".replace(re, "$'")
//
// Ablate: restore `tailPos := position + len(matched)` in regexp.go — the first rows PANIC (they do not
// merely fail).
func TestGetSubstitutionTailPosClamped(t *testing.T) {
	// fake(res) is a RegExp whose exec reports res — the extension point the spec's min exists for.
	const prelude = `function t(f) { try { return "" + f() } catch (e) { return "E:" + e.constructor.name } }
		function fake(res) { var re = /x/; re.exec = function () { return res }; return re } `
	for _, c := range []struct{ name, src, want string }{
		// index 1 + a 2-unit "match" over a 2-unit subject ⇒ tailPos 3 > stringLength 2.
		{"tail_past_end", prelude + `t(function () { return "ab".replace(fake({0: "zz", index: 1, length: 1}), "$'") })`, "a"},
		// Same overrun reached through a subclass's exec, with the index itself past the end too.
		{"tail_past_end_via_subclass",
			prelude + `class R extends RegExp { exec(s) { return {0: "ab", index: s.length + 3, length: 1} } }
			 t(function () { return "abcdef".replace(new R("x"), "$'") })`, "abcdef"},
		{"tail_past_end_matched_longer_than_subject",
			prelude + `t(function () { return "ab".replace(fake({0: "abcdef", index: 0, length: 1}), "[$']") })`, "[]"},
		// A huge index is clamped to stringLength by the caller, and tailPos follows it.
		{"index_past_end_empty_match", prelude + `t(function () { return "ab".replace(fake({0: "", index: 99, length: 1}), "[$']") })`, "ab[]"},
		// NEGATIVE rows: the patterns that never overran must be unchanged, and the clamp must not
		// shorten a legitimate `$'`.
		{"amp_over_same_result", prelude + `t(function () { return "ab".replace(fake({0: "zz", index: 1, length: 1}), "[$&]") })`, "a[zz]"},
		{"backtick_over_same_result", prelude + "t(function () { return \"ab\".replace(fake({0: \"zz\", index: 1, length: 1}), \"[$`]\") })", "a[a]"},
		{"all_three_over_same_result", prelude + "t(function () { return \"ab\".replace(fake({0: \"zz\", index: 1, length: 1}), \"[$`|$&|$']\") })", "a[a|zz|]"},
		{"honest_result_keeps_full_tail", prelude + `t(function () { return "abcdef".replace(fake({0: "cd", index: 2, length: 1}), "[$']") })`, "ab[ef]ef"},
		{"real_match_all_patterns", prelude + "t(function () { return \"abcdef\".replace(/cd/, \"[$`|$&|$']\") })", "ab[ab|cd|ef]ef"},
		{"numbered_groups_and_dollar", prelude + `t(function () { return "abcdef".replace(/(c)(d)/, "[$1$2$$]") })`, "ab[cd$]ef"},
		{"named_group_with_tail", prelude + `t(function () { return "abcdef".replace(/(?<g>cd)/, "[$<g>|$']") })`, "ab[cd|ef]ef"},
		{"global_replace_tails", prelude + `t(function () { return "aaa".replace(/a/g, "[$']") })`, "[aa][a][]"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
