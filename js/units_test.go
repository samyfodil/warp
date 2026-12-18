package js

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// A string's code units come out of the arena and go back in unchanged: ASCII, BMP, a pair split
// across a rope's leaves, and lone surrogates at either end.
func TestStringUnitsRoundTrip(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	v, err := r.RunString(`let big = ""; for (let i = 0; i < 40; i++) big += "abcdefgh"; "\uDE00aé\uD83D" + "\uDE00" + big + "\uD83D"`)
	if err != nil {
		t.Fatal(err)
	}
	units, err := v.AppendUnits([]uint16{1})
	if err != nil {
		t.Fatal(err)
	}
	want := []uint16{1, 0xDE00, 'a', 0xE9, 0xD83D, 0xDE00}
	if !slices.Equal(units[:len(want)], want) || len(units) != len(want)+320+1 || units[len(units)-1] != 0xD83D {
		t.Fatalf("units = %x", units[:min(len(units), 8)])
	}
	back, err := r.StringFromUnits(units[1:])
	if err != nil {
		t.Fatal(err)
	}
	if back.String() != v.String() {
		t.Fatalf("round trip = %q, want %q", back.String(), v.String())
	}
	if n, err := (Value{}).AppendUnits(nil); n != nil || err != nil {
		t.Fatalf("a zero Value appended %v, %v", n, err)
	}
}

// Concat joins two strings as + does, a short pair into a flat copy and a long one lazily, lone
// surrogates meeting across the join included; anything but two strings is a TypeError.
// UTF8Length counts a lone surrogate as U+FFFD's three bytes.
func TestConcatAndUTF8Length(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("x", 100)
	for _, c := range []struct{ a, b string }{{"HTTP/1.1 200 OK\r\n", "body"}, {"", ""}, {long, "é" + long}} {
		a, b := must(t)(r.ToValue(c.a)), must(t)(r.ToValue(c.b))
		v, err := r.Concat(a, b)
		if err != nil {
			t.Fatal(err)
		}
		if got := v.String(); got != c.a+c.b {
			t.Errorf("Concat(%q, %q) = %q", c.a, c.b, got)
		}
		n, err := r.UTF8Length(v)
		if err != nil {
			t.Fatal(err)
		}
		if n != len(c.a+c.b) {
			t.Errorf("UTF8Length(%q) = %d, want %d", c.a+c.b, n, len(c.a+c.b))
		}
	}
	hi, lo := must(t)(r.RunString(`"a\uD83D"`)), must(t)(r.RunString(`"\uDE00b"`))
	pair := must(t)(r.Concat(hi, lo))
	if err := r.Set("pair", pair); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(r.RunString(`pair === "a\u{1F600}b" && pair.length === 4`)); !got.ToBoolean() {
		t.Error("a lone high and a lone low surrogate joined do not make the pair")
	}
	if n, err := r.UTF8Length(hi); err != nil || n != 4 {
		t.Errorf("UTF8Length of a lone high surrogate after a = %d, want 4", n)
	}
	if n, err := r.UTF8Length(r.Number(12)); err != nil || n != 0 {
		t.Errorf("UTF8Length(12) = %d, want 0", n)
	}
	if _, err := r.Concat(hi, r.Number(1)); err == nil || !strings.Contains(err.Error(), "number is not a string") {
		t.Errorf("Concat(string, 1) = %v, want a TypeError", err)
	}
}

// Substring is s.substring(from, to), checked against the builtin on an ASCII string, a rope, a
// string with BMP and supplementary characters (pairs cut at either end) and lone surrogates, for
// every pair of ends from before the start to past the end; anything but a string is a TypeError.
func TestSubstring(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{
		`"the quick brown fox"`,
		`let rope = ""; for (let i = 0; i < 30; i++) rope += "ab" + i; rope`,
		`"aé\u{1F600}b\u{1F601}\u{1F602}c"`,
		`"\uDE00x\uD83Dy\uD83D"`,
		`""`,
	} {
		s := must(t)(r.RunString(src))
		if err := r.Set("s", s); err != nil {
			t.Fatal(err)
		}
		n64, err := must(t)(r.RunString(`s.length`)).ToInteger()
		if err != nil {
			t.Fatal(err)
		}
		n := int(n64)
		for from := -2; from <= n+2; from++ {
			for to := -2; to <= n+2; to++ {
				got, err := r.Substring(s, from, to)
				if err != nil {
					t.Fatal(err)
				}
				if err := r.Set("got", got); err != nil {
					t.Fatal(err)
				}
				ok := must(t)(r.RunString(fmt.Sprintf(`got === s.substring(%d, %d)`, from, to)))
				if !ok.ToBoolean() {
					t.Fatalf("Substring(%s, %d, %d) = %q, want s.substring's", src, from, to, got.String())
				}
			}
		}
	}
	if _, err := r.Substring(r.Number(1), 0, 1); err == nil || !strings.Contains(err.Error(), "number is not a string") {
		t.Errorf("Substring(1, 0, 1) = %v, want a TypeError", err)
	}
}

// A string made from ASCII units is born ASCII: its slices and charCodeAt agree with one made in JS.
func TestStringFromUnitsASCII(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	v := must(t)(r.StringFromUnits([]uint16{'h', 'i', ' ', 0x7f, 0}))
	if err := r.Set("v", v); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(r.RunString(`v === "hi \x7f\0" && v.slice(1, 3) === "i " && v.charCodeAt(3) === 127 && v.indexOf("\0") === 4`)); !got.ToBoolean() {
		t.Errorf("ASCII StringFromUnits = %q", v.String())
	}
}
