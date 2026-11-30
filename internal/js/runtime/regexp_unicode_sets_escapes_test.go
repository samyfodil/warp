package runtime

import (
	"strconv"
	"testing"
)

// TestRegExpUnicodeSetsEarlyErrors: the `v` flag sets [+UnicodeMode] exactly as `u` does (22.2.3.4
// RegExpInitialize step 4), so every UnicodeMode early error applies to a /v pattern too, enforced by
// validateUnicodeEscapes (regexp.go) over the lenient regexp2 parser. Inside a class /v swaps ClassRanges
// for ClassSetExpression, so the scan knows four differences: classes NEST (membership is a depth, not a
// flag); `\q{a|bc}` is a class atom whose body is ClassString; ClassSetCharacter may escape a
// ClassSetReservedPunctuator (`[\&]`); and it excludes unescaped ClassSetSyntaxCharacters (`[(]`) and
// doubled ClassSetReservedDoublePunctuators (`[a!!b]`) that `u` accepts. A named backreference `\k` has no
// ClassAtom counterpart, so `[\k<a>]` is an early error under `u` and `v`.
//
// Ablate: restore internal/js/runtime/regexp.go from the merge-base — the v_* and cls_k_* rows fail with
// `got "ok", want "SyntaxError"`.
func TestRegExpUnicodeSetsEarlyErrors(t *testing.T) {
	for _, c := range []struct{ name, pattern, flags, want string }{
		// --- the cluster: UnicodeMode strictness a /v pattern must not skip ---
		{"v_identity_escape_z", `a\z`, "v", "SyntaxError"},
		{"v_identity_escape_Z", `a\Z`, "v", "SyntaxError"},
		{"v_identity_escape_G", `\Ga`, "v", "SyntaxError"},
		{"v_identity_escape_A", `\Aa`, "v", "SyntaxError"},
		{"v_identity_escape_e", `\e`, "v", "SyntaxError"},
		{"v_incomplete_quantifier", `a{`, "v", "SyntaxError"},
		{"v_lone_rbracket", `]`, "v", "SyntaxError"},
		{"v_lone_rbrace", `a}`, "v", "SyntaxError"},
		{"v_legacy_octal", `\01`, "v", "SyntaxError"},
		{"v_bad_control_escape", `\c1`, "v", "SyntaxError"},
		{"v_bad_hex_escape", `\xZZ`, "v", "SyntaxError"},
		{"v_bad_unicode_escape", `\uZZZZ`, "v", "SyntaxError"},
		{"v_bare_property_escape", `\pL`, "v", "SyntaxError"},
		{"v_backref_no_group", `\1`, "v", "SyntaxError"},
		{"v_backref_in_class", `[\1]`, "v", "SyntaxError"},
		{"v_word_boundary_in_class", `[\B]`, "v", "SyntaxError"},
		{"v_quantified_assertion", `(?=a)*`, "v", "SyntaxError"},
		// `\q` is a class atom and nothing else: outside a class it is a bare IdentityEscape.
		{"v_q_escape_outside_class", `a\q`, "v", "SyntaxError"},
		{"v_q_disjunction_outside_class", `\q{ab}`, "v", "SyntaxError"},
		// A ClassSetReservedPunctuator is escapable inside a class only; the Pattern grammar outside is
		// the plain UnicodeMode one, where `\&` and `\-` are not IdentityEscapes.
		{"v_reserved_punct_outside_class", `a\&b`, "v", "SyntaxError"},
		{"v_dash_escape_outside_class", `a\-b`, "v", "SyntaxError"},

		// --- the same strictness reaching INSIDE a v class, including a nested one ---
		{"v_cls_identity_escape", `[\z]`, "v", "SyntaxError"},
		{"v_cls_nested_identity_escape", `[[a\z]]`, "v", "SyntaxError"},
		{"v_cls_legacy_octal", `[\01]`, "v", "SyntaxError"},
		{"v_cls_bad_control_escape", `[\c1]`, "v", "SyntaxError"},
		{"v_cls_bad_hex_escape", `[\xZZ]`, "v", "SyntaxError"},

		// --- v-only class rules: ClassSetSyntaxCharacter must be escaped ---
		{"v_cls_unescaped_lparen", `[(]`, "v", "SyntaxError"},
		{"v_cls_unescaped_rparen", `[)]`, "v", "SyntaxError"},
		{"v_cls_unescaped_lbrace", `[{]`, "v", "SyntaxError"},
		{"v_cls_unescaped_rbrace", `[}]`, "v", "SyntaxError"},
		{"v_cls_unescaped_slash", `[/]`, "v", "SyntaxError"},
		{"v_cls_unescaped_pipe", `[|]`, "v", "SyntaxError"},
		// …and `[]` is the EMPTY class, so a third `]` has nothing to close.
		{"v_empty_class_then_rbracket", `[]]`, "v", "SyntaxError"},

		// --- v-only class rules: ClassSetReservedDoublePunctuator ---
		{"v_double_bang", `[a!!b]`, "v", "SyntaxError"},
		{"v_double_hash", `[a##b]`, "v", "SyntaxError"},
		{"v_double_dollar", `[a$$b]`, "v", "SyntaxError"},
		{"v_double_percent", `[a%%b]`, "v", "SyntaxError"},
		{"v_double_star", `[a**b]`, "v", "SyntaxError"},
		{"v_double_plus", `[a++b]`, "v", "SyntaxError"},
		{"v_double_comma", `[a,,b]`, "v", "SyntaxError"},
		{"v_double_dot", `[a..b]`, "v", "SyntaxError"},
		{"v_double_colon", `[a::b]`, "v", "SyntaxError"},
		{"v_double_semi", `[a;;b]`, "v", "SyntaxError"},
		{"v_double_lt", `[a<<b]`, "v", "SyntaxError"},
		{"v_double_eq", `[a==b]`, "v", "SyntaxError"},
		{"v_double_gt", `[a>>b]`, "v", "SyntaxError"},
		{"v_double_question", `[a??b]`, "v", "SyntaxError"},
		{"v_double_at", `[a@@b]`, "v", "SyntaxError"},
		{"v_double_caret", `[a^^b]`, "v", "SyntaxError"},
		{"v_double_backtick", "[a``b]", "v", "SyntaxError"},
		{"v_double_tilde", `[a~~b]`, "v", "SyntaxError"},
		{"v_double_in_nested_class", `[[a!!b]]`, "v", "SyntaxError"},
		{"v_double_in_difference_operand", `[[a]--[b!!c]]`, "v", "SyntaxError"},
		// `&&` is the ClassIntersection operator, and an operand is never empty.
		{"v_intersection_no_left_operand", `[&&]`, "v", "SyntaxError"},
		{"v_intersection_no_left_operand_class", `[&&[a]]`, "v", "SyntaxError"},
		{"v_intersection_no_left_operand_char", `[&&a]`, "v", "SyntaxError"},
		{"v_intersection_no_left_operand_neg", `[^&&]`, "v", "SyntaxError"},

		// --- v-only class rules: \q{} bodies are ClassString, not class-body text ---
		{"v_q_not_followed_by_brace", `[\qab]`, "v", "SyntaxError"},
		{"v_q_unterminated", `[\q{ab]`, "v", "SyntaxError"},
		{"v_q_bad_escape_inside", `[\q{a\zb}]`, "v", "SyntaxError"},
		{"v_q_bad_unicode_escape_inside", `[\q{\uZZ}]`, "v", "SyntaxError"},
		{"v_q_unescaped_dash", `[\q{a-b}]`, "v", "SyntaxError"},
		{"v_q_unescaped_lparen", `[\q{a(b}]`, "v", "SyntaxError"},
		{"v_q_unescaped_lbrace", `[\q{a{b}]`, "v", "SyntaxError"},
		{"v_q_unescaped_rbracket", `[\q{a]b}]`, "v", "SyntaxError"},
		{"v_q_double_punctuator", `[\q{a!!b}]`, "v", "SyntaxError"},

		// --- `\k` in a class, an error under BOTH u and v ---
		{"cls_k_backref_v", `[\k<a>]`, "v", "SyntaxError"},
		{"cls_k_backref_u", `[\k<a>]`, "u", "SyntaxError"},

		// ══ NEGATIVE ROWS — what must NOT change ═════════════════════════════════════
		// Legal /v class-set syntax. Rejecting any of these is the failure mode a plain widening of the
		// gate would have produced: the scan would read the inner `]` as closing the class.
		{"ok_v_nested_class", `[[a]]`, "v", "ok"},
		{"ok_v_difference", `[[a-z]--[aeiou]]`, "v", "ok"},
		{"ok_v_intersection", `[[a-z]&&[aeiou]]`, "v", "ok"},
		{"ok_v_nested_three_deep", `[[[a]--[b]]&&[c]]`, "v", "ok"},
		{"ok_v_negated_nested", `[^[a]]`, "v", "ok"},
		{"ok_v_doubly_negated", `[^[^a]]`, "v", "ok"},
		{"ok_v_bare_difference", `[a--b]`, "v", "ok"},
		// A CharacterClassEscape / property escape is a ClassSetOperand, so the `-` after it belongs to
		// the `--` difference operator and is NOT a range dash. Reading it as one rejected all 18
		// test262 RegExp/unicodeSets/generated/*-difference-* files (see reClassEscRangeLow).
		{"ok_v_class_escape_difference_char", `[\d--_]`, "v", "ok"},
		{"ok_v_class_escape_difference_class", `[\d--[a]]`, "v", "ok"},
		{"ok_v_class_escape_difference_escape", `[\w--\d]`, "v", "ok"},
		{"ok_v_property_difference_char", `[\p{L}--a]`, "v", "ok"},
		{"ok_v_property_difference_property", `[\p{L}--\p{Lu}]`, "v", "ok"},
		{"ok_v_property_difference_string", `[\p{L}--\q{ab}]`, "v", "ok"},
		{"ok_v_strings_property_difference", `[\p{RGI_Emoji}--\q{ab}]`, "v", "ok"},
		{"ok_v_class_escape_intersection", `[\d&&\w]`, "v", "ok"},
		// …but a SINGLE dash after one still is a range low bound, which UnicodeMode forbids in both modes.
		{"v_class_escape_range_low", `[\d-a]`, "v", "SyntaxError"},
		{"u_class_escape_range_low", `[\d-a]`, "u", "SyntaxError"},
		{"v_property_range_low", `[\p{L}-a]`, "v", "SyntaxError"},
		{"u_property_range_low", `[\p{L}-a]`, "u", "SyntaxError"},
		{"u_class_escape_double_dash", `[\d--_]`, "u", "SyntaxError"},
		{"ok_u_class_escape_trailing_dash", `[\d-]`, "u", "ok"}, // the literal trailing dash, not a range
		{"ok_v_bare_intersection", `[a&&b]`, "v", "ok"},
		{"ok_v_range", `[a-z]`, "v", "ok"},
		{"ok_v_empty_class", `[]`, "v", "ok"},
		{"ok_v_empty_negated_class", `[^]`, "v", "ok"},
		// A leading `^` is the negation, so the second `^` here is a lone ClassSetCharacter, not a
		// doubled punctuator; `__` and `--` are not in the reserved-double list at all.
		{"ok_v_negation_then_caret", `[^^]`, "v", "ok"},
		{"ok_v_double_underscore", `[a__b]`, "v", "ok"},
		{"ok_v_single_bang", `[a!b]`, "v", "ok"},
		{"ok_v_single_amp", `[a&b]`, "v", "ok"},
		{"ok_v_single_caret", `[a^b]`, "v", "ok"},
		{"ok_v_escaped_then_punct", `[a\!!b]`, "v", "ok"},
		// \q{} disjunctions, alone and as set operands.
		{"ok_v_q_string", `[\q{abc}]`, "v", "ok"},
		{"ok_v_q_alternatives", `[\q{a|bc|def}]`, "v", "ok"},
		{"ok_v_q_empty", `[\q{}]`, "v", "ok"},
		{"ok_v_q_escaped_pipe", `[\q{a\|b}]`, "v", "ok"},
		{"ok_v_q_escaped_backslash", `[\q{a\\b}]`, "v", "ok"},
		{"ok_v_q_reserved_punct", `[\q{a\&b}]`, "v", "ok"},
		{"ok_v_q_caret_and_amp", `[\q{a^b&c}]`, "v", "ok"},
		{"ok_v_q_nested_class", `[[\q{ab}]]`, "v", "ok"},
		{"ok_v_q_difference", `[\q{ab}--\q{a}]`, "v", "ok"},
		{"ok_v_q_intersection", `[\q{a}&&\q{a}]`, "v", "ok"},
		{"ok_v_q_then_chars", `[\q{ab}cd]`, "v", "ok"},
		// ClassSetReservedPunctuators are escapable inside a v class (and only there).
		{"ok_v_escaped_amp", `[\&]`, "v", "ok"},
		{"ok_v_escaped_bang", `[\!]`, "v", "ok"},
		{"ok_v_escaped_hash", `[\#]`, "v", "ok"},
		{"ok_v_escaped_percent", `[\%]`, "v", "ok"},
		{"ok_v_escaped_comma", `[\,]`, "v", "ok"},
		{"ok_v_escaped_colon", `[\:]`, "v", "ok"},
		{"ok_v_escaped_semi", `[\;]`, "v", "ok"},
		{"ok_v_escaped_lt", `[\<]`, "v", "ok"},
		{"ok_v_escaped_eq", `[\=]`, "v", "ok"},
		{"ok_v_escaped_gt", `[\>]`, "v", "ok"},
		{"ok_v_escaped_at", `[\@]`, "v", "ok"},
		{"ok_v_escaped_backtick", "[\\`]", "v", "ok"},
		{"ok_v_escaped_tilde", `[\~]`, "v", "ok"},
		{"ok_v_escaped_dash", `[\-]`, "v", "ok"},
		{"ok_v_escaped_lparen", `[\(]`, "v", "ok"},
		{"ok_v_escaped_pipe", `[\|]`, "v", "ok"},
		{"ok_v_escaped_rbrace", `[\}]`, "v", "ok"},
		{"ok_v_escaped_slash", `[\/]`, "v", "ok"},
		{"ok_v_escaped_lbracket", `[\[]`, "v", "ok"},
		// Ordinary UnicodeMode constructs still build under v.
		{"ok_v_property_escape", `[\p{L}]`, "v", "ok"},
		{"ok_v_property_of_strings", `\p{RGI_Emoji}`, "v", "ok"},
		{"ok_v_named_group_and_backref", `(?<a>x)\k<a>`, "v", "ok"},
		{"ok_v_numeric_backref", `(a)\1`, "v", "ok"},
		{"ok_v_backspace_in_class", `[\b]`, "v", "ok"},
		{"ok_v_dollar_in_class", `[$]`, "v", "ok"},
		{"ok_v_dot_in_class", `[.]`, "v", "ok"},
		{"ok_v_double_punct_outside_class", `a$$b`, "v", "ok"},
		{"ok_v_double_amp_outside_class", `a&&b`, "v", "ok"},

		// The v-only relaxations must NOT leak into u: there a class does not nest, `\q` is not an
		// escape, and `&` is not escapable.
		{"u_nested_class_is_lone_rbracket", `[[a]]`, "u", "SyntaxError"},
		{"u_q_disjunction", `[\q{ab}]`, "u", "SyntaxError"},
		{"u_escaped_amp_in_class", `[\&]`, "u", "SyntaxError"},
		{"u_identity_escape_z", `a\z`, "u", "SyntaxError"},
		{"u_lbrace_in_class_is_fine", `[{]`, "u", "ok"},
		{"u_double_punct_in_class_is_fine", `[a!!b]`, "u", "ok"},
		{"u_pipe_in_class_is_fine", `[|]`, "u", "ok"},
		{"u_caret_pair_is_fine", `[a^^b]`, "u", "ok"},

		// …nor into a pattern with NEITHER flag, where Annex B B.1.2 admits every one of these.
		{"annexb_identity_escape_z", `a\z`, "", "ok"},
		{"annexb_lone_lbrace", `a{`, "", "ok"},
		{"annexb_legacy_octal", `\01`, "", "ok"},
		{"annexb_k_in_class", `[\k<a>]`, "", "ok"},
		{"annexb_lone_rbracket", `]`, "", "ok"},
	} {
		src := "var r; try { new RegExp(" + strconv.Quote(c.pattern) + ", " + strconv.Quote(c.flags) +
			"); r = \"ok\" } catch (e) { r = e.constructor.name } r"
		for _, tr := range []struct {
			name string
			opts []Option
		}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
			if got := evalStrTier(t, src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: /%s/%s got %q, want %q", c.name, tr.name, c.pattern, c.flags, got, c.want)
			}
		}
	}
}

// TestRegExpUnicodeSetsStillMatches pins the other half: the early-error scan added above is a
// validator, not a rewrite, so every /v pattern that still constructs must match exactly what it
// matched before. Without these rows the scan could be tightened into something that accepts a pattern
// and quietly changes its meaning. Every row checked against node 23.11 and bun 1.3.13.
func TestRegExpUnicodeSetsStillMatches(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"difference_excludes", `"" + /[[a-z]--[aeiou]]/v.test("e")`, "false"},
		{"difference_includes", `"" + /[[a-z]--[aeiou]]/v.test("z")`, "true"},
		{"intersection", `"" + /[[a-z]&&[aeiou]]/v.test("e")`, "true"},
		{"intersection_excludes", `"" + /[[a-z]&&[aeiou]]/v.test("z")`, "false"},
		{"nested_class", `"" + /[[abc]]/v.test("b")`, "true"},
		{"q_string_matches_whole", `"xabcy".replace(/[\q{abc}]/v, "-")`, "x-y"},
		{"q_string_alternative", `"xdy".replace(/[\q{abc|d}]/v, "-")`, "x-y"},
		{"q_string_prefers_longest", `"abcd".replace(/[\q{a|abc}]/v, "-")`, "-d"},
		{"escaped_reserved_punct", `"" + /[\&]/v.test("&")`, "true"},
		{"escaped_reserved_punct_only", `"" + /[\&]/v.test("a")`, "false"},
		{"escaped_dash_is_literal", `"" + /[\-]/v.test("-")`, "true"},
		{"negated_nested", `"" + /[^[a]]/v.test("b")`, "true"},
		{"caret_after_negation", `"" + /[^^]/v.test("^")`, "false"},
		{"double_underscore_is_two_members", `"" + /[a__b]/v.test("_")`, "true"},
		{"range_still_a_range", `"" + /[a-c]/v.test("b")`, "true"},
		// u-mode and flagless patterns the widened gate must leave alone.
		{"u_mode_class_unaffected", `"" + /[{]/u.test("{")`, "true"},
		{"annexb_identity_escape_unaffected", `"" + /a\z/.test("az")`, "true"},
	} {
		for _, tr := range []struct {
			name string
			opts []Option
		}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
			if got := evalStrTier(t, c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}
