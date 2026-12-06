package syntax

import (
	"errors"
	"strings"
	"testing"
)

// Each of Find's scans polls the interrupt flag between blocks: with it raised, a search over a
// subject many blocks long fails with ErrInterrupted, where one that did not poll would read the
// subject to the end and report no match.
func TestSimpleFindPollsTheInterrupt(t *testing.T) {
	ab := strings.Repeat("ab", 1<<18)
	cases := []struct{ name, pattern, subject string }{
		{"literal", `zq`, ab},
		{"one class char", `[xz]`, ab},
		{"class run", `[xz]{2,}`, ab},
		{"class run of the whole subject", `[ab]{2,}`, ab + "z"},
		{"run at the start", `^[ab]+$`, ab + "z"},
		{"run at the end", `[ab]{3}$`, "z" + ab},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tree, err := Parse(c.pattern, ECMAScript)
			if err != nil {
				t.Fatal(err)
			}
			sp := ExtractSimple(tree)
			if sp == nil {
				t.Fatalf("%q has no Simple form", c.pattern)
			}
			want, wantEnd, err := sp.Find(c.subject, 0, nil)
			if err != nil {
				t.Fatal(err)
			}
			raised := uint32(1)
			st, en, err := sp.Find(c.subject, 0, &raised)
			if !errors.Is(err, ErrInterrupted) {
				t.Fatalf("Find = %d, %d, %v; want ErrInterrupted (uninterrupted: %d, %d)", st, en, err, want, wantEnd)
			}
		})
	}
}
