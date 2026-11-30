package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/regexp2"
)

// TestRegExpDotNetSyntaxIsAnEarlyError: ECMAScript's Atom :: ( GroupSpecifier_opt Disjunction )
// admits exactly (?:…) (?=…) (?!…) (?<=…) (?<!…) (?<name>…) and the ES2025 modifier form (?flags:…) /
// (?flags-flags:…). Anything else spelled `(?` is an early error (22.2.1.1), so the .NET constructs
// (?>…), (?#…), (?'a'…), (?(1)…) and (?i) must throw. `[a-[b]]` is a reversed range, not a
// subtraction, and `[\w-[b]]` ends at the first `]`.
// Ablate: drop the `p.useOptionE()` guard from any one arm of scanGroupOpen, scanBlank or scanCharSet
// (internal/regexp2/syntax/parser.go) — the matching row below fails.
func TestRegExpDotNetSyntaxIsAnEarlyError(t *testing.T) {
	// mk reports the constructor name of whatever new RegExp(p, f) throws, or the test() result.
	const mk = `function t(p, f, s) {
	  try { return String(new RegExp(p, f).test(s)) } catch (e) { return "E:" + e.constructor.name }
	}; `
	for _, c := range []struct{ name, src, want string }{
		{"atomic_group", `t("x(?>y)", "", "xy")`, "E:SyntaxError"},
		{"inline_comment", `t("(?#c)x", "", "x")`, "E:SyntaxError"},
		{"inline_comment_alone", `t("(?#c)", "", "")`, "E:SyntaxError"},
		{"inline_comment_mid_pattern", `t("a(?#c)b", "", "ab")`, "E:SyntaxError"},
		{"quoted_group_name", `t("(?'a'x)", "", "x")`, "E:SyntaxError"},
		{"bare_option_group", `t("(?i)a", "", "a")`, "E:SyntaxError"},
		{"bare_option_group_x", `t("(?x) a", "", "a")`, "E:SyntaxError"},
		{"conditional_group", `t("(a)(?(1)a|b)", "", "a")`, "E:SyntaxError"},
		// Class subtraction: one spelling is a reversed range, the other is a plain member list.
		{"class_subtraction_is_a_reversed_range", `t("[a-[b]]", "", "a")`, "E:SyntaxError"},
		{"class_escape_subtraction_is_a_member_list", `t("[\\w-[b]]", "", "a")`, "false"},
		{"range_then_subtraction_is_a_member_list", `t("[a-z-[b]]", "", "c")`, "false"},

		// --- NEGATIVE: the ECMAScript grammar must be untouched ---
		{"non_capturing_group", `t("(?:ab)+", "", "abab")`, "true"},
		{"lookahead", `t("a(?=b)", "", "ab")`, "true"},
		{"negative_lookahead", `t("a(?!b)", "", "ac")`, "true"},
		{"lookbehind", `t("(?<=a)b", "", "ab")`, "true"},
		{"negative_lookbehind", `t("(?<!a)b", "", "cb")`, "true"},
		{"named_group_and_backreference", `t("(?<n>a)\\k<n>", "", "aa")`, "true"},
		{"numeric_backreference", `t("(a)\\1", "", "aa")`, "true"},
		{"nested_groups", `t("((?:a))", "", "a")`, "true"},
		{"named_group_replacement", `"ab".replace(/(?<n>a)/, "[$<n>]")`, "[a]b"},
		// The ES2025 scoped modifiers are the one `(?flags…` form that IS in the grammar.
		{"modifier_group_adds_i", `t("(?i:a)", "", "A")`, "true"},
		{"modifier_group_removes_i", `t("(?-i:a)", "i", "A")`, "false"},
		{"modifier_group_multiple", `t("(?ims:a)", "", "A")`, "true"},
		{"modifier_group_add_and_remove", `t("(?i-s:a)", "", "A")`, "true"},
		// Classes with a `-` or a `[` that are NOT subtraction, plus a genuinely reversed range.
		{"plain_range", `t("[a-z]", "", "m")`, "true"},
		{"leading_dash_is_a_member", `t("[-a]", "", "-")`, "true"},
		{"trailing_dash_is_a_member", `t("[a-]", "", "-")`, "true"},
		{"dash_after_a_class_escape", `t("[\\w-]", "", "-")`, "true"},
		{"annexb_class_escape_range_bound", `t("[\\d-x]", "", "-")`, "true"},
		{"reversed_range_still_throws", `t("[b-a]", "", "a")`, "E:SyntaxError"},
		{"empty_negated_class", `t("[^]", "", "a")`, "true"},
		{"empty_class", `t("[]", "", "a")`, "false"},
		{"bracket_is_a_member", `t("[[]", "", "[")`, "true"},
	} {
		if got := evalStr(t, mk+c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestDotNetGroupSyntaxStillCompiles pins the other side of the gate: without the ECMAScript option
// internal/regexp2 is still a .NET engine, and every construct rejected above must keep working there.
// A gate that is really an unconditional removal would pass the table above and fail this one.
func TestDotNetGroupSyntaxStillCompiles(t *testing.T) {
	for _, c := range []struct {
		name, pattern, input string
		want                 bool
	}{
		{"dotnet_atomic_group", `x(?>y)`, "xy", true},
		{"dotnet_inline_comment", `(?#c)x`, "x", true},
		{"dotnet_quoted_group_name", `(?'a'x)`, "x", true},
		{"dotnet_bare_option_group", `(?i)a`, "A", true},
		{"dotnet_class_subtraction", `[a-z-[b]]`, "c", true},
		{"dotnet_class_subtraction_excludes", `[a-z-[b]]`, "b", false},
	} {
		re, err := regexp2.Compile(c.pattern, 0)
		if err != nil {
			t.Fatalf("%s: compile: %v", c.name, err)
		}
		got, err := re.MatchString(c.input)
		if err != nil {
			t.Fatalf("%s: match: %v", c.name, err)
		}
		if got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
