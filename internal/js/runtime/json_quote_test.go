package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/wtf8"
)

// quoteJSONUnits is QuoteJSONString over the string's UTF-16 code units, as the spec states it: the
// reference writeQuoteJSON's byte-wise copy must match.
func quoteJSONUnits(s string) string {
	b := &jsonBuf{}
	units := wtf8.Decode(s)
	b.writeByte('"')
	for i := 0; i < len(units); i++ {
		u := units[i]
		switch u {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			switch {
			case u < 0x20:
				writeHex4(b, u)
			case u >= 0xD800 && u <= 0xDBFF && i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] <= 0xDFFF:
				b.WriteRune(0x10000 + (rune(u-0xD800) << 10) + rune(units[i+1]-0xDC00))
				i++
			case u >= 0xD800 && u <= 0xDFFF:
				writeHex4(b, u)
			default:
				b.WriteRune(rune(u))
			}
		}
	}
	b.writeByte('"')
	return string(b.b)
}

func wholeString(lo, n int) (int, error) { return n, nil }

func byteAtATime(lo, n int) (int, error) { return lo + 1, nil }

func TestWriteQuoteJSON(t *testing.T) {
	lone := func(u ...uint16) string { return wtf8.Encode(u) }
	cases := []string{
		"", "plain", `say "hi"`, `back\slash`, "tab\there\nline\r\x00\x01\x1f\x7f end",
		"\b\f", "café", "日本語 \"quoted\"", "emoji 😀 and \n", "😀", "  ",
		lone(0xD800), lone(0xDFFF), "a" + lone(0xDBFF) + "b", lone(0xDC00) + lone(0xD800),
		lone(0xD83D) + "x", "x" + lone(0xDE00), lone(0xD83D, 0xDE00), lone(0xD83D) + lone(0xDE00) + "z", "tail" + lone(0xD800),
		"<div class=\"a\">\n\t<p>héllo</p>\n</div>", "\x7f\x80"[:1],
	}
	for _, s := range cases {
		b := &jsonBuf{}
		writeQuoteJSON(b, s, wholeString)
		if got, want := string(b.b), quoteJSONUnits(s); got != want {
			t.Errorf("quote %q: %q, want %q", s, got, want)
		}
		split := &jsonBuf{}
		writeQuoteJSON(split, s, byteAtATime)
		if string(split.b) != string(b.b) || split.wide != b.wide {
			t.Errorf("quote %q a byte at a time: %q, want %q", s, split.b, b.b)
		}
		ascii := true
		for i := 0; i < len(b.b); i++ {
			if b.b[i] >= 0x80 {
				ascii = false
			}
		}
		if !ascii && !b.wide {
			t.Errorf("quote %q: non-ASCII output %q not marked wide", s, b.b)
		}
	}
}

// TestWriteQuoteJSONAllocs: a string with escapes, non-ASCII text and a lone surrogate is quoted
// into the buffer as it is, without decoding it to code units first.
func TestWriteQuoteJSONAllocs(t *testing.T) {
	s := "<p class=\"x\">héllo 😀\n</p>" + wtf8.Encode([]uint16{0xD800}) + "\t日本"
	b := &jsonBuf{b: make([]byte, 0, 256)}
	if n := testing.AllocsPerRun(100, func() { b.Reset(); writeQuoteJSON(b, s, wholeString) }); n != 0 {
		t.Fatalf("%v allocations per quote", n)
	}
}

// TestASCIINoEscapeWords checks the word-at-a-time test against the byte one for every byte value at
// every position of strings 1 to 24 bytes long, so each lands in a word and in the tail, beside
// neighbours that sit at each boundary the word test compares against.
func TestASCIINoEscapeWords(t *testing.T) {
	ref := func(s []byte) bool {
		for _, c := range s {
			if c < 0x20 || c >= 0x80 || c == '"' || c == '\\' {
				return false
			}
		}
		return true
	}
	for _, fill := range []byte{'a', ' ', '~', '!', '#', '[', ']', 0x1f, 0x7f, 0x80, 0xff} {
		for n := 1; n <= 24; n++ {
			for p := range n {
				for c := range 256 {
					s := make([]byte, n)
					for i := range s {
						s[i] = fill
					}
					s[p] = byte(c)
					if got, want := asciiNoEscape(string(s)), ref(s); got != want {
						t.Fatalf("asciiNoEscape(%q) = %v, want %v", s, got, want)
					}
				}
			}
		}
	}
}
