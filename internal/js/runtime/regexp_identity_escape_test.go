package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/regexp2"
)

// TestRegExpDotNetAnchorEscapesAreIdentityEscapes: `\A`, `\G`, `\Z` and `\z` are .NET zero-width anchors
// with no counterpart in the ECMAScript grammar. 22.2.1 AtomEscape lists only `b` and `B`; the rest reach
// IdentityEscape, and in a non-unicode pattern Annex B B.1.2's SourceCharacterIdentityEscape admits any
// SourceCharacter but `c`. So /a\z/ is the two characters "az".
//
// Ablate: fold 'A','G','Z','z' back into the `case 'b', 'B':` arm of scanBackslash
// (internal/regexp2/syntax/parser.go) — every literal_* row fails.
func TestRegExpDotNetAnchorEscapesAreIdentityEscapes(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// Each of the four is the plain letter.
		{"literal_lower_z", `"" + /a\z/.test("az")`, "true"},
		{"literal_upper_a", `"" + /\Aa/.test("Aa")`, "true"},
		{"literal_upper_z", `"" + /a\Z/.test("aZ")`, "true"},
		{"literal_upper_g", `"" + /\Ga/.test("Ga")`, "true"},
		// …which means it is NOT an anchor: as an anchor \z would match the end of "a".
		{"literal_not_an_end_anchor", `"" + /a\z/.test("a")`, "false"},
		// A letter is quantifiable and combines with the real anchors around it.
		{"literal_is_quantifiable", `"" + /\A+/.test("AAA")`, "true"},
		{"literal_between_real_anchors", `"" + /^\Az$/.test("Az")`, "true"},
		{"literal_is_replaceable", `"aZb".replace(/\Z/, "Q")`, "aQb"},
		// The class spelling of the same escape agrees.
		{"class_spelling_agrees", `"" + /[\z]/.test("z")`, "true"},

		// --- NEGATIVE: what must NOT change ---
		// `b` and `B` ARE ECMAScript CharacterClassEscapes and stay word-boundary assertions.
		{"word_boundary_still_asserts", `"" + /\bfoo/.test("foo")`, "true"},
		{"word_boundary_still_fails_mid_word", `"" + /\bfoo/.test("xfoo")`, "false"},
		{"non_word_boundary_still_asserts", `"" + /\Bfoo/.test("xfoo")`, "true"},
		{"trailing_word_boundary", `"" + /a\b/.test("a b")`, "true"},
		// Under `u` the Annex B relaxation does not apply: IdentityEscape is a SyntaxCharacter or '/',
		// so these are early errors, not letters. (Enforced by validateUnicodeEscapes in regexp.go.)
		{"unicode_mode_rejects_backslash_z",
			`var r; try { new RegExp("a\\z", "u"); r = "no throw" } catch (e) { r = e.constructor.name } r`,
			"SyntaxError"},
		{"unicode_mode_rejects_backslash_a",
			`var r; try { new RegExp("\\Aa", "u"); r = "no throw" } catch (e) { r = e.constructor.name } r`,
			"SyntaxError"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestDotNetAnchorEscapesStayAnchors pins the other side of the gate: internal/regexp2 is a .NET
// engine, and a pattern compiled WITHOUT the ECMAScript option must keep \A/\G/\Z/\z as the anchors
// .NET defines. Without this table the fix above could be turned into an unconditional identity
// escape, which would quietly break every non-ECMAScript caller of the library.
func TestDotNetAnchorEscapesStayAnchors(t *testing.T) {
	for _, c := range []struct {
		name, pattern, input string
		opts                 regexp2.RegexOptions
		want                 bool
	}{
		{"dotnet_backslash_z_is_end_anchor", `a\z`, "a", 0, true},
		{"dotnet_backslash_z_is_not_a_letter", `a\z`, "az", 0, false},
		{"dotnet_backslash_A_is_start_anchor", `\Aa`, "a", 0, true},
		{"ecma_backslash_z_is_a_letter", `a\z`, "az", regexp2.ECMAScript, true},
		{"ecma_backslash_z_is_not_an_anchor", `a\z`, "a", regexp2.ECMAScript, false},
	} {
		re, err := regexp2.Compile(c.pattern, c.opts)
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
