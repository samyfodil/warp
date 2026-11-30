package wtf8

import (
	"slices"
	"testing"
	"unicode/utf8"
)

func TestRoundTrip(t *testing.T) {
	cases := [][]uint16{
		{},
		{'a', 'b', 'c'},
		{0x00, 0x7F, 0x80, 0x7FF, 0x800, 0xFFFF},
		{0xD834, 0xDF06},                 // valid pair → U+1D306 (𝌆)
		{0xD834},                         // lone high surrogate
		{0xDF06},                         // lone low surrogate
		{0xD834, 0xD834, 0xDF06, 0xD834}, // lone, pair, lone
		{'x', 0xDF06, 'y'},
	}
	for _, units := range cases {
		got := Decode(Encode(units))
		if !slices.Equal(got, units) {
			t.Errorf("round-trip %v -> %q -> %v", units, Encode(units), got)
		}
		if n := CountUnits(Encode(units)); n != len(units) {
			t.Errorf("CountUnits(%v) = %d, want %d", units, n, len(units))
		}
	}
}

func TestValidPairIsCanonical(t *testing.T) {
	// A valid surrogate pair must encode as the 4-byte scalar (so astral text stays valid UTF-8).
	s := Encode([]uint16{0xD834, 0xDF06})
	if !utf8.ValidString(s) || s != "\U0001D306" {
		t.Errorf("Encode(pair) = %q, want valid 4-byte %q", s, "\U0001D306")
	}
}

func TestLoneSurrogateBytes(t *testing.T) {
	// U+D834 -> ED A0 B4 (3-byte WTF-8), and is NOT valid UTF-8.
	s := Encode([]uint16{0xD834})
	if []byte(s)[0] != 0xED || []byte(s)[1] != 0xA0 || []byte(s)[2] != 0xB4 {
		t.Errorf("Encode(lone) = % x, want ED A0 B4", []byte(s))
	}
	if utf8.ValidString(s) {
		t.Error("lone surrogate should not be valid UTF-8")
	}
}

func TestConcatNonCanonical(t *testing.T) {
	// Byte-concatenating two lone-surrogate strings (what native concat does) must decode to the
	// same units as the canonical pair — observable string semantics are identical.
	concat := Encode([]uint16{0xD834}) + Encode([]uint16{0xDF06})
	if got := Decode(concat); !slices.Equal(got, []uint16{0xD834, 0xDF06}) {
		t.Errorf("Decode(concat) = %v, want [D834 DF06]", got)
	}
}

func TestCompareCodeUnitOrder(t *testing.T) {
	// supplementary char sorts by its lead surrogate (0xD800), so it is LESS than a
	// BMP char in 0xE000..0xFFFF even though its code point is larger — the case a raw
	// byte/code-point compare gets wrong.
	cases := []struct {
		a, b string
		want int
	}{
		{"\U00010000", "￿", -1}, // D800.. < FFFF  (the failing test262 case)
		{"￿", "\U00010000", 1},
		{"퟿", "\U00010000", -1}, // D7FF < D800
		{"\U00010000", "\U00012345", -1},
		{"abc", "abd", -1},
		{"abc", "abc", 0},
		{"ab", "abc", -1},
		{"abc", "ab", 1},
		{"", "a", -1},
		{"", "", 0},
		{Encode([]uint16{0xD800}), Encode([]uint16{0xDC00}), -1}, // lone surrogates, by unit
	}
	for _, c := range cases {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%q,%q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestUnitAt(t *testing.T) {
	cases := [][]uint16{
		{},
		{'a', 'b', 'c'},
		{'a', 0xE9, 'b'},              // 2-byte é after ASCII
		{0x4E16, 0xD83D, 0xDE00, 'z'}, // CJK + surrogate pair + ASCII
		{0xD800, 'x'},                 // lone surrogate
	}
	for _, units := range cases {
		s := Encode(units)
		for i, want := range units {
			got, ok := UnitAt(s, i)
			if !ok || got != want {
				t.Errorf("UnitAt(%v, %d) = %#x, %v; want %#x, true", units, i, got, ok, want)
			}
		}
		if _, ok := UnitAt(s, len(units)); ok {
			t.Errorf("UnitAt(%v, len) should be out of range", units)
		}
		if _, ok := UnitAt(s, -1); ok {
			t.Errorf("UnitAt(%v, -1) should be out of range", units)
		}
	}
}
