package regexp2

import (
	"math/rand"
	"strings"
	"testing"
)

// TestInlineTestDFADifferential: for random patterns over a small grammar, every TestDFA that
// InlineTestDFA materializes answers, on random ASCII subjects, exactly what MatchSubject(s, 0)
// answers. The grammar leans anchored (most patterns start with ^) so most patterns materialize;
// the rest check that refusal leaves nothing to compare.
func TestInlineTestDFADifferential(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	atoms := []string{"a", "b", "ab", `\d`, "[a-c]", "[^a]", ".", `\w`, `\W`, "(?:a|bc)", "x", `\.`, "-", " ", "(a)", `\s`, "[0-9a-f]", `\b`, `\B`, "$"}
	quants := []string{"", "", "*", "+", "?", "{2}", "{1,3}", "*?", "+?"}
	flagSets := []RegexOptions{0, IgnoreCase, Multiline, Singleline, Unicode, IgnoreCase | Unicode}
	alpha := "abcx-. 09AZf_\n\t"
	built, refused, checks := 0, 0, 0
	for iter := 0; iter < 3000; iter++ {
		var b strings.Builder
		if rng.Intn(5) != 0 {
			b.WriteString("^")
		}
		for k := 0; k < 1+rng.Intn(4); k++ {
			b.WriteString(atoms[rng.Intn(len(atoms))])
			b.WriteString(quants[rng.Intn(len(quants))])
		}
		if rng.Intn(2) == 0 {
			b.WriteString("$")
		}
		pat := b.String()
		opts := ECMAScript | flagSets[rng.Intn(len(flagSets))]
		re, err := Compile(pat, opts)
		if err != nil {
			continue
		}
		td := re.InlineTestDFA(32)
		if td == nil {
			refused++
			continue
		}
		built++
		// The backtracker alone, as an independent second reference: MatchSubject runs the very DFA
		// this materializes whenever the fast tier applies.
		bt, _ := Compile(pat, opts)
		bt.fast = nil
		for k := 0; k < 40; k++ {
			sb := make([]byte, rng.Intn(12))
			for i := range sb {
				sb[i] = alpha[rng.Intn(len(alpha))]
			}
			s := string(sb)
			want, _ := re.MatchSubject(&Subject{Runes: []rune(s), ASCII: s, IsASCII: true}, 0)
			wantBT, _ := bt.MatchSubject(&Subject{Runes: []rune(s), ASCII: s, IsASCII: true}, 0)
			if got := td.Matches(s); got != want || got != wantBT {
				t.Fatalf("/%s/ (opts %v) on %q: TestDFA %v, MatchSubject %v, backtracker %v", pat, opts, s, got, want, wantBT)
			}
			checks++
		}
	}
	if built < 500 {
		t.Fatalf("only %d patterns materialized (%d refused): the grammar no longer exercises the DFA", built, refused)
	}
	t.Logf("%d materialized, %d refused, %d subject checks", built, refused, checks)
}

// TestInlineTestDFARefusesUnanchored: a pattern whose match can start mid-subject is not
// materialized; neither is one with a backreference (outside the regular subset).
func TestInlineTestDFARefusesUnanchored(t *testing.T) {
	for _, pat := range []string{"foo", "cat|dog", "[0-9]+", "^a|b", `(a)\1`} {
		re := MustCompile(pat, ECMAScript)
		if td := re.InlineTestDFA(32); td != nil {
			t.Fatalf("/%s/ materialized", pat)
		}
	}
	for _, pat := range []string{`^\d{3}-\d{4}$`, "^a", "^(?:ab)+$", `^\w+@\w+$`} {
		re := MustCompile(pat, ECMAScript)
		if td := re.InlineTestDFA(32); td == nil {
			t.Fatalf("/%s/ refused", pat)
		}
	}
}
