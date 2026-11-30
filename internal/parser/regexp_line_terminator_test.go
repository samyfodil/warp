package parser

import "testing"

// TestRegExpLiteralLineTerminator: a regular expression literal holds no line terminator, inside a
// class as outside one (RegularExpressionNonTerminator / RegularExpressionClassChar), and none after a
// backslash either; node rejects every bad one with "Invalid regular expression: missing /".
func TestRegExpLiteralLineTerminator(t *testing.T) {
	for _, s := range []string{"/a /", "/[a ]/", "/[a b]/", "/[a\n]/", "/[a\r]/", "/[a\\\n]/", "/a\\ /", "/[a\\ ]/"} {
		if _, err := Parse("t.js", s); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
	for _, s := range []string{"/[\\u2028]/", "/[/]/", "/a[/]b/g", "/[\\]]/", "'a b'"} {
		if _, err := Parse("t.js", s); err != nil {
			t.Errorf("rejected %q: %v", s, err)
		}
	}
}
