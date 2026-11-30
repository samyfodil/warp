package wtf8

import (
	"strings"
	"testing"
)

// TestIsASCIIEveryPosition puts one non-ASCII byte at every position of strings of every length up
// to a few words, so both the word loop and the tail see it.
func TestIsASCIIEveryPosition(t *testing.T) {
	for n := 0; n <= 40; n++ {
		s := strings.Repeat("a", n)
		if !IsASCII(s) {
			t.Fatalf("len %d all ASCII: false", n)
		}
		for i := 0; i < n; i++ {
			for _, c := range []byte{0x80, 0xED, 0xFF} {
				b := []byte(s)
				b[i] = c
				if IsASCII(string(b)) {
					t.Fatalf("len %d, %#x at %d: true", n, c, i)
				}
			}
		}
	}
}
