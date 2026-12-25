package parser

import (
	"testing"

	"github.com/samyfodil/warp/internal/regexp2"
)

// reForTest compiles pattern with the same ECMAScript options a non-flagged literal gets.
func reForTest(pattern string) (*regexp2.Regexp, error) {
	return regexp2.Compile(pattern, regexp2.ECMAScript)
}

// Annex B.1.2 (ParsePattern): a NON-unicode pattern is parsed first with +NamedCaptureGroups and, if
// that fails, re-parsed with ~NamedCaptureGroups — a grammar where `AtomEscape :: k GroupName` does not
// exist, so `k` is a plain SourceCharacterIdentityEscape. The observable rule: `\k` is a named
// backreference only when the pattern declares at least one GroupName, and ALWAYS under /u or /v (where
// the Annex B fallback parse does not apply).
//
// Two independent things are asserted here, because both are load-bearing and each fails on its own:
//   - the "has a GroupName" test itself, and
//   - that /u reaches the regexp compiler as the Unicode option, so the stricter grammar is the one the
//     parse-phase early-error check runs (the corpus cannot witness this: its negative-parse bucketing
//     credits ANY throw, including $DONOTEVALUATE's own).
func TestAnnexBIdentityEscapeK(t *testing.T) {
	cases := []struct {
		pattern, flags string
		wantErr        bool
	}{
		// No GroupName anywhere → \k is an IdentityEscape (the literal "k").
		{`\k<a>`, "", false},
		{`\k`, "", false},
		{`\k<a`, "", false},
		{`\k<a>(<a>x)`, "", false},  // an UNNAMED group is not a GroupName
		{`\k<a>(?<=>)a`, "", false}, // nor is a lookbehind
		{`\k<a>(?<!a)a`, "", false}, // nor a negative lookbehind
		{`"x".split`, "", false},    // control: an ordinary pattern
		// At least one GroupName → \k is a named backreference, and an undefined name is a SyntaxError.
		{`(?<a>x)\k<a>`, "", false},
		{`(?<a>x)\k<b>`, "", true},
		{`\k<b>(?<a>x)`, "", true}, // the declaration may come AFTER the reference
		{`(?<a>x)\k`, "", true},
		// Unicode mode: no Annex B fallback, so \k is always a named backreference.
		{`\k<a>`, "u", true},
		{`\k`, "u", true},
		{`\k<a>`, "v", true},
		{`(?<a>x)\k<a>`, "u", false},
	}
	for _, c := range cases {
		msg, _ := validateRegExp(c.pattern, c.flags, 0)
		if (msg != "") != c.wantErr {
			t.Errorf("validateRegExp(%q, %q) = %v, wantErr=%v", c.pattern, c.flags, msg, c.wantErr)
		}
	}
}

// ECMAScript's ControlEscape is exactly `f n r t v`, so \a and \e are IdentityEscapes matching the
// literal letters — not .NET's BEL/ESC.
func TestECMAScriptHasNoBellOrEscapeEscape(t *testing.T) {
	for _, c := range []struct {
		pattern, subject string
		want             bool
	}{
		{`(?<a>\a)`, "a", true},
		{`\a`, "\a", false},
		{`\e`, "e", true},
		{`\e`, "\x1b", false},
	} {
		if msg, _ := validateRegExp(c.pattern, "", 0); msg != "" {
			t.Errorf("validateRegExp(%q): %v", c.pattern, msg)
			continue
		}
		re, err := reForTest(c.pattern)
		if err != nil {
			t.Errorf("compile %q: %v", c.pattern, err)
			continue
		}
		got, merr := re.MatchString(c.subject)
		if merr != nil {
			t.Errorf("match %q: %v", c.pattern, merr)
			continue
		}
		if got != c.want {
			t.Errorf("/%s/.test(%q) = %v, want %v", c.pattern, c.subject, got, c.want)
		}
	}
}
