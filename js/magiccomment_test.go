package js

import "testing"

// The magic comments a Program carries, read as V8's scanner reads them: the last of each kind
// wins, a value ends at whitespace and anything after it but whitespace clears it, and a comment
// inside a string or template is no comment. The answers are node 23.11.1's.
//
// Ablate: drop the magicComment call in the lexer's `//` case.
func TestMagicComments(t *testing.T) {
	for _, c := range []struct{ src, url, mapURL string }{
		{"1\n//# sourceURL=a.js", "a.js", ""},
		{"1\n//@ sourceURL=a.js\n//# sourceMappingURL=m.map", "a.js", "m.map"},
		{"1\n/*# sourceURL=a.js */", "", ""},
		{"1\n//#sourceURL=a.js", "", ""},
		{"1\n//# sourceURL = a.js", "", ""},
		{"1\n//#\tsourceURL=  a.js  ", "a.js", ""},
		{"1\n//# sourceURL=\"a.js\"", "\"a.js\"", ""},
		{"1\n//# sourceURL=a.js junk", "", ""},
		{"1\n//# sourceURL=a.js\n//# sourceURL=b.js", "b.js", ""},
		{"1\n//# sourceURL=a.js\n//# sourceURL=", "", ""},
		{"1\n//# sourceURL=a.js\n//# sourceURL x", "a.js", ""},
		{"1\n//# sourceURL=a.js\n//# sourceURLx=b.js", "a.js", ""},
		{"\"//# sourceURL=s.js\"", "", ""},
		{"`\n//# sourceURL=t.js\n`", "", ""},
		{"1\n//# sourceURL=\u00a0a.js", "a.js", ""},
		{"1\n//# sourceURL=a\u00a0b.js", "", ""},
		{"1\n//# sourceURL=a\u2028", "a", ""},
		{"(function () {\n//# sourceURL=inner.js\n});", "inner.js", ""},
	} {
		p, err := Compile("m.js", c.src)
		if err != nil {
			t.Fatalf("%q: %v", c.src, err)
		}
		if p.SourceURL() != c.url || p.SourceMappingURL() != c.mapURL {
			t.Errorf("%q: SourceURL %q, SourceMappingURL %q; want %q, %q", c.src, p.SourceURL(), p.SourceMappingURL(), c.url, c.mapURL)
		}
	}
}

// A stack names code by its sourceURL, and eval code that has one by it alone, with no origin.
func TestSourceURLFrames(t *testing.T) {
	r := newRT(t)
	v, err := r.RunScript("s.js", `[
  new Error("x").stack.split("\n")[1].trim(),
  eval('new Error("y")\n//# sourceURL=e.js').stack.split("\n")[1].trim(),
].join(" | ")
//# sourceURL=named.js`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "at named.js:2:3 | at eval (e.js:1:1)"; got != want {
		t.Errorf("stack lines %q, want %q", got, want)
	}
}
