package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/regexp2"
)

// TestRegExpMultilineLineTerminators: with the `m` flag, `^` asserts after a LineTerminator and `$`
// before one (22.2.2.6, Assertion :: ^ and $ step 3.b). LineTerminator (12.3) is FOUR characters: <LF>,
// <CR>, <LS> U+2028, <PS> U+2029; so /^b/m.test("a\rb") is true, and CRLF is two line terminators.
//
// Ablate: restore `!= '\n'` in the syntax.Bol / syntax.Eol arms of internal/regexp2/runner.go -- the
// cr_*, ls_* and ps_* rows fail.
func TestRegExpMultilineLineTerminators(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// `^` after each of the four LineTerminators.
		{"cr_starts_a_line", `"" + /^b/m.test("a\rb")`, "true"},
		{"ls_starts_a_line", `"" + /^b/m.test("a\u2028b")`, "true"},
		{"ps_starts_a_line", `"" + /^b/m.test("a\u2029b")`, "true"},
		{"lf_starts_a_line", `"" + /^b/m.test("a\nb")`, "true"},
		// `$` before each of them.
		{"cr_ends_a_line", `"" + /a$/m.test("a\rb")`, "true"},
		{"ls_ends_a_line", `"" + /a$/m.test("a\u2028b")`, "true"},
		{"ps_ends_a_line", `"" + /a$/m.test("a\u2029b")`, "true"},
		// CRLF is TWO LineTerminators, not one: `$` asserts before the CR and again before the LF.
		{"crlf_gives_two_end_positions",
			`"a\r\nb".replace(/$/gm, "!").replace(/\r/g, "R").replace(/\n/g, "N")`, "a!R!Nb!"},
		// The consequences on ordinary CR-separated text.
		{"cr_separated_lines_are_matched",
			`"alpha\rbeta\rgamma".replace(/^(\w+)$/gm, "[$1]").replace(/\r/g, "R")`, "[alpha]R[beta]R[gamma]"},
		{"cr_gives_two_line_starts", `"x\ry".match(/^./gm).join("|")`, "x|y"},
		{"split_on_line_start_sees_cr", `"" + "a\rb".split(/^/m).length`, "2"},

		// --- NEGATIVE: what must NOT change ---
		// Without `m`, ^ and $ are Beginning/End of INPUT; a CR or LF must not create a position.
		{"no_m_flag_caret_is_input_start", `"" + /^b/.test("a\rb")`, "false"},
		{"no_m_flag_dollar_is_input_end", `"" + /a$/.test("a\nb")`, "false"},
		{"dollar_still_matches_at_input_end", `"" + /a$/m.test("a")`, "true"},
		// Characters that look line-ish but are NOT ECMAScript LineTerminators. NEL is the one .NET
		// itself would also reject, VT and FF the ones a "whitespace" reading would wrongly admit.
		{"nel_u0085_is_not_a_line_terminator", `"" + /^b/m.test("a\u0085b")`, "false"},
		{"vertical_tab_is_not_a_line_terminator", `"" + /^b/m.test("a\vb")`, "false"},
		{"form_feed_is_not_a_line_terminator", `"" + /^b/m.test("a\fb")`, "false"},
		// The `.` half of the same definition, which was already right, stays right.
		{"dot_still_excludes_cr", `"" + /^.$/.test("\r")`, "false"},
		{"dotall_still_matches_cr", `"" + /^.$/s.test("\r")`, "true"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestDotNetMultilineAnchorsStayLFOnly pins the OTHER side of the gate: internal/regexp2 is a .NET
// engine that warp drives in ECMAScript mode, and a .NET-mode pattern must keep .NET's line model,
// where a line ends at LF and nothing else. Without this table the fix above could be "simplified"
// into an unconditional four-character test, silently changing the library for every other caller.
func TestDotNetMultilineAnchorsStayLFOnly(t *testing.T) {
	for _, c := range []struct {
		name  string
		opts  regexp2.RegexOptions
		input string
		want  bool
	}{
		{"dotnet_lf_starts_a_line", regexp2.Multiline, "a\nb", true},
		{"dotnet_cr_does_not", regexp2.Multiline, "a\rb", false},
		{"dotnet_ls_does_not", regexp2.Multiline, "a\u2028b", false},
		{"ecma_cr_does", regexp2.Multiline | regexp2.ECMAScript, "a\rb", true},
	} {
		re, err := regexp2.Compile("^b", c.opts)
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
