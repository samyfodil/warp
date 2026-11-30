package value

import "testing"

// TestParseNumberJSWhiteSpace pins StringNumericLiteral's trimming against the two characters where
// ECMAScript WhiteSpace and Go's unicode.IsSpace disagree: U+FEFF (ZWNBSP) is WhiteSpace but not
// White_Space in Unicode, and U+0085 (NEL) is the reverse.
//
// The padding characters are written as escapes on purpose: a literal U+FEFF anywhere but the first
// byte of a Go file is "illegal byte order mark", even inside a string.
func TestParseNumberJSWhiteSpace(t *testing.T) {
	for _, tc := range []struct {
		name string
		pad  string
	}{
		{"tab", "\t"},
		{"nbsp", " "},
		{"zwnbsp", "\ufeff"}, // WhiteSpace :: <ZWNBSP> — the one unicode.IsSpace omits
		{"ogham", " "},       // Zs
		{"ideographic", "　"}, // Zs
		{"lineSep", " "},     // LineTerminator
	} {
		if got := ParseNumber(tc.pad + "1" + tc.pad); got != 1 {
			t.Errorf("ParseNumber(%s-padded %q) = %v, want 1", tc.name, "1", got)
		}
	}
	// U+0085 NEL is Unicode White_Space but not ECMAScript WhiteSpace, so it does not trim and the
	// string is not a numeric literal.
	if got := ParseNumber("\u00851"); got == got {
		t.Errorf("ParseNumber(NEL+%q) = %v, want NaN", "1", got)
	}
}
