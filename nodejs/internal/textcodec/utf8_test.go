package textcodec

import (
	"strings"
	"testing"
)

// TestUTF8DecoderPieces decodes inputs whole and split at every byte, well-formed ones (which take the
// decoder's no-copy path) next to ill-formed ones, with and without a leading BOM, and checks each
// against the Encoding Standard's answer.
func TestUTF8DecoderPieces(t *testing.T) {
	cases := []struct {
		in, want  string
		ignoreBOM bool
	}{
		{"plain ascii", "plain ascii", false},
		{"héllo 世界 \U0001F600", "héllo 世界 \U0001F600", false},
		{"\xEF\xBB\xBFbom", "bom", false},
		{"\xEF\xBB\xBFbom", "\uFEFFbom", true},
		{"\xEF\xBB\xBF", "", false},
		{"a\xFFb", "a\uFFFDb", false},
		{"a\xED\xA0\x80b", "a\uFFFD\uFFFD\uFFFDb", false},
		{"a\xE2\x82", "a\uFFFD", false},
		{"\xC0\xAF", "\uFFFD\uFFFD", false},
		{"x\xF0\x9F\x98", "x\uFFFD", false},
		{"", "", false},
	}
	for _, c := range cases {
		d := UTF8Decoder{IgnoreBOM: c.ignoreBOM}
		if got, ok := d.Decode([]byte(c.in), true); !ok || got != c.want {
			t.Errorf("%q whole: %q, want %q", c.in, got, c.want)
		}
		for cut := 0; cut <= len(c.in); cut++ {
			d := UTF8Decoder{IgnoreBOM: c.ignoreBOM}
			a, _ := d.Decode([]byte(c.in[:cut]), false)
			b, _ := d.Decode([]byte(c.in[cut:]), true)
			if a+b != c.want {
				t.Errorf("%q cut at %d: %q + %q, want %q", c.in, cut, a, b, c.want)
			}
		}
	}
	d := UTF8Decoder{}
	first, _ := d.Decode([]byte("\xEF\xBB\xBFone"), false)
	second, _ := d.Decode([]byte("\xEF\xBB\xBFtwo"), false)
	if first+second != "one\uFEFFtwo" {
		t.Errorf("a BOM past the stream's start: %q", first+second)
	}
	f := UTF8Decoder{Fatal: true}
	if _, ok := f.Decode([]byte("ok\xFF"), true); ok {
		t.Error("fatal decoder accepted ill-formed input")
	}
	if got, ok := f.Decode([]byte(strings.Repeat("ok", 3)), true); !ok || got != "okokok" {
		t.Errorf("fatal decoder on well-formed input: %q %v", got, ok)
	}
}
