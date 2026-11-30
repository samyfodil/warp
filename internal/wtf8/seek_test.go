package wtf8

import "testing"

// Seek reaches every unit of a string mixing ASCII, two-, three- and four-byte characters and lone
// surrogates from the start of every code point, forwards and backwards, as Decode counts them.
func TestSeek(t *testing.T) {
	s := "aé中\xf0\x9f\x98\x80\xed\xa0\xbdb\xed\xb8\x80\xf0\x9f\x98\x80z"
	units := Decode(s)
	type at struct{ u, off int }
	var starts []at
	for u, off := 0, 0; off <= len(s); {
		starts = append(starts, at{u, off})
		if off == len(s) {
			break
		}
		_, w := DecodeRuneInString(s[off:])
		if s[off] >= 0xF0 {
			u += 2
		} else {
			u++
		}
		off += w
	}
	for _, from := range starts {
		for to := 0; to <= len(units)+1; to++ {
			u, off := Seek(s, from.u, from.off, to)
			if to >= len(units) {
				if u != len(units) || off != len(s) {
					t.Fatalf("Seek from %v to %d = %d %d, want the end", from, to, u, off)
				}
				continue
			}
			hi, lo, pair := PointUnits(s, off)
			got := hi
			if u == to-1 && pair {
				got = lo
			} else if u != to {
				t.Fatalf("Seek from %v to %d stopped at unit %d", from, to, u)
			}
			if got != units[to] {
				t.Fatalf("Seek from %v to %d reads %x, want %x", from, to, got, units[to])
			}
		}
	}
}
