package syntax

import (
	"fmt"
	"testing"
)

// TestExtractLiterals pins what the prefilter is allowed to assume for a handful of shapes, including
// the ones it must refuse: a case-insensitive atom is never a literal, and a nullable pattern
// guarantees nothing.
func TestExtractLiterals(t *testing.T) {
	for _, c := range []struct{ pat, flags, prefix, required string }{
		{`foo`, "", `["foo"]`, `["foo"]`},
		{`cat|dog|bird`, "", `["cat" "dog" "bird"]`, `["cat" "dog" "bird"]`},
		{`(\w+)@(\w+)\.com`, "", `[]`, `[".com"]`},
		{`[0-9]+`, "", `[]`, `[]`},
		{`^\d{3}-\d{4}$`, "", `[]`, `["-"]`},
		{`foo`, "i", `[]`, `[]`},
		{`(?i:f)oo`, "", `[]`, `["oo"]`},
		{`a*`, "", `[]`, `[]`},
		{`a|\d`, "", `[]`, `[]`},
		{`(a)\1foo`, "", `["a"]`, `["foo"]`},
		{`(?=x)ab`, "", `["ab"]`, `["ab"]`},
		{`[ab]c`, "", `["ac" "bc"]`, `["ac" "bc"]`},
		{`x+y`, "", `["x"]`, `["x"]`},
		{`(?:foo|bar)baz`, "", `["foobaz" "barbaz"]`, `["foobaz" "barbaz"]`},
		{`a?b`, "", `[]`, `["b"]`},
	} {
		opt := RegexOptions(ECMAScript)
		if c.flags == "i" {
			opt |= IgnoreCase
		}
		tree, err := Parse(c.pat, opt)
		if err != nil {
			t.Fatalf("%s: %v", c.pat, err)
		}
		l := ExtractLiterals(tree)
		if got := litString(l.Prefix); got != c.prefix {
			t.Errorf("/%s/%s prefix = %s, want %s", c.pat, c.flags, got, c.prefix)
		}
		if got := litString(l.Required); got != c.required {
			t.Errorf("/%s/%s required = %s, want %s", c.pat, c.flags, got, c.required)
		}
	}
}

func litString(s [][]rune) string {
	out := make([]string, len(s))
	for i, l := range s {
		out[i] = string(l)
	}
	return fmt.Sprintf("%q", out)
}
