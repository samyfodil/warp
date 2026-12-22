package wtf8

import (
	"strings"
	"testing"
)

// TestCountUnitsEveryPosition puts a character of each WTF-8 length at every position of ASCII
// strings up to a few words long, so the word loop, the byte loop and the switch between them all
// count it.
func TestCountUnitsEveryPosition(t *testing.T) {
	chars := []string{"é", "€", "\U0001F600", Encode([]uint16{0xD800})}
	for n := 0; n <= 40; n++ {
		for i := 0; i <= n; i++ {
			for _, c := range chars {
				s := strings.Repeat("a", i) + c + strings.Repeat("b", n-i)
				if got, want := CountUnits(s), len(Decode(s)); got != want {
					t.Fatalf("CountUnits(%q) = %d, want %d", s, got, want)
				}
				s += c + strings.Repeat("c", 9)
				if got, want := CountUnits(s), len(Decode(s)); got != want {
					t.Fatalf("CountUnits(%q) = %d, want %d", s, got, want)
				}
			}
		}
	}
}
