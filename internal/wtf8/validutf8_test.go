package wtf8

import (
	"testing"
	"unicode/utf8"
)

// AppendValidUTF8 keeps well-formed UTF-8 and replaces each maximal subpart of an ill-formed
// sequence with one U+FFFD (the Encoding Standard's examples and their neighbours): a byte that
// cannot lead, a lead without its continuations, a truncated sequence at the end, overlongs,
// surrogates and code points past U+10FFFF.
func TestAppendValidUTF8(t *testing.T) {
	const r = "�"
	for _, c := range []struct{ in, want string }{
		{"", ""},
		{"plain ascii", "plain ascii"},
		{"héllo € \U0001F600", "héllo € \U0001F600"},
		{"a\xffb", "a" + r + "b"},
		{"\x80", r},
		{"\xc0\xaf", r + r},
		{"\xe0\x80\xaf", r + r + r},
		{"\xed\xa0\x80", r + r + r},
		{"\xed\x9f\xbf", "퟿"},
		{"\xf0\x80\x80", r + r + r},
		{"\xf4\x90\x80\x80", r + r + r + r},
		{"\xf0\x9f\x98", r},
		{"\xf0\x9f\x98x", r + "x"},
		{"\xe2\x82", r},
		{"\xe2\x82\xe2\x82\xac", r + "€"},
		{"\xf5\x80", r + r},
		{"\xf0\x9f\x98\x80\xe2", "\U0001F600" + r},
	} {
		got := string(AppendValidUTF8([]byte("pre"), []byte(c.in)))
		if got != "pre"+c.want {
			t.Errorf("AppendValidUTF8(%q) = %q, want %q", c.in, got[3:], c.want)
		}
		if !utf8.ValidString(got) {
			t.Errorf("AppendValidUTF8(%q) = %q, not UTF-8", c.in, got)
		}
	}
}
