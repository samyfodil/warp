package parser

import (
	"strings"
	"testing"
)

// Annex B's HTML-like comments in a script: <!-- anywhere, --> at the start of a line (after the input's
// start or a line break, with only whitespace and comments before it on its line); a module has none,
// as V8 reports.
func TestHTMLLikeComments(t *testing.T) {
	for _, c := range []struct {
		src string
		ok  bool
	}{
		{"var x = 1 <!-- comment\nx", true},
		{"--> first line\n2", true},
		{"  --> after space\n3", true},
		{"var a = 4\n--> a comment\na", true},
		{"var b = 5; /*\n*/ --> after a multi-line comment\nb", true},
		{"var g = 1;\n /* a */ /* b */ --> two comments\ng", true},
		{"(function () {\n--> in a body\n})", true},
		{"var c = 6 /* */ --> not at a line start\nc", false},
		{"var d = 7; d --> 0", true}, // d-- > 0
	} {
		_, err := Parse("s.js", c.src)
		if (err == nil) != c.ok {
			t.Errorf("script %q: %v", c.src, err)
		}
	}
	for _, src := range []string{"let x = 1; export default 1 <!-- x", "let y = 1;\n--> y"} {
		if _, err := ParseModule("m.mjs", src); err == nil || !strings.Contains(err.Error(), "HTML comments are not allowed in modules") {
			t.Errorf("module %q: %v", src, err)
		}
	}
}
