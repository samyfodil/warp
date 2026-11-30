package buffer

import (
	"testing"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/wtf8"
)

// TestWriteUTF8 writes WTF-8 strings as UTF-8 into buffers of every size: surrogate-free ones take
// the direct copy when they fit, lone surrogates become U+FFFD, and a short buffer stops at a
// character boundary.
func TestWriteUTF8(t *testing.T) {
	lone := wtf8.Encode([]uint16{'a', 0xD800, 'b'})
	cases := []struct{ in, want string }{
		{"plain ascii", "plain ascii"},
		{"héllo 한글 \U0001F600", "héllo 한글 \U0001F600"},
		{lone, "a�b"},
		{"", ""},
	}
	for _, c := range cases {
		for size := 0; size <= len(c.want)+2; size++ {
			dst := make([]byte, size)
			n := write(dst, c.in, encUTF8)
			want := c.want
			for len(want) > size {
				_, w := utf8.DecodeLastRuneInString(want)
				want = want[:len(want)-w]
			}
			if got := string(dst[:n]); got != want {
				t.Errorf("%q into %d bytes: %q, want %q", c.in, size, got, want)
			}
		}
	}
}

// TestDecodeAppendUTF8 is the codec's UTF-8 append, the stream writes' bytes: a surrogate-free
// string as itself after what is already there, a lone surrogate as U+FFFD.
func TestDecodeAppendUTF8(t *testing.T) {
	c := StringCodecByName("utf8")
	lone := wtf8.Encode([]uint16{'x', 0xDC00})
	for _, tc := range []struct{ in, want string }{
		{"abc", "pre:abc"},
		{"hé 한글 \U0001F600", "pre:hé 한글 \U0001F600"},
		{lone, "pre:x�"},
		{"", "pre:"},
	} {
		if got := string(c.DecodeAppend(tc.in, []byte("pre:"))); got != tc.want {
			t.Errorf("%q: %q, want %q", tc.in, got, tc.want)
		}
	}
}
