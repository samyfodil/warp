package js

import (
	"slices"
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
