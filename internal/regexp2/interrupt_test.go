package regexp2

import (
	"errors"
	"strings"
	"testing"
)

// interruptSubject is s as a Subject whose interrupt flag is already raised.
func interruptSubject(s string) *Subject {
	raised := uint32(1)
	sub := &Subject{Runes: []rune(s), Interrupt: &raised}
	if len(sub.Runes) == len(s) {
		sub.ASCII, sub.IsASCII = s, true
	}
	return sub
}

// Every scan of a subject polls its interrupt flag between blocks: with the flag raised, a search
// over a subject many blocks long fails with ErrInterrupted on each tier, where a scan that did not
// poll would read it to the end and report no match. The backtracker's own poll (checkTimeout) never
// comes due in these, as none of them takes more than a few steps.
func TestScansPollTheInterrupt(t *testing.T) {
	ascii := strings.Repeat("ab", 1<<18)
	wide := strings.Repeat("aé", 1<<18)
	cases := []struct {
		name, pattern string
		opts          RegexOptions
		subject       string
		tier          func(re *Regexp) bool
	}{
		{"literal byte", `z`, 0, ascii, isLiteral},
		{"literal", `zq`, 0, ascii, isLiteral},
		{"literal runes", `zq`, 0, wide, isLiteral},
		{"literal pair", `zq|xy`, 0, ascii, isLiteral},
		{"literal set", `zq|xy|wv|ut|sr|po`, 0, ascii, isLiteral},
		{"literal set runes", `zq|xy`, 0, wide, isLiteral},
		{"dfa first char", `[xz][yq]`, 0, ascii, hasDFA},
		{"dfa first char runes", `[xz][yq]`, 0, wide, hasDFA},
		{"dfa steps", `[ab][xz]`, 0, ascii, hasDFA},
		{"dfa steps runes", `[aé][xz]`, 0, wide, hasDFA},
		{"tagged first char", `([xz])([yq])`, 0, ascii, hasTagged},
		{"tagged steps", `([ab])([xz])`, 0, ascii, hasTagged},
		{"tagged steps runes", `([aé])([xz])`, 0, wide, hasTagged},
		{"leading run", `[ab]+z`, 0, ascii, hasLeadingRun},
		{"first char set", `([^ab])\1`, 0, ascii, hasFirstCharSet},
		{"boyer-moore prefix", `(?<=a)zq`, IgnoreCase, ascii, hasBoyerMoore},
		{"set loop", `^(?=[ab]*)[^ab]`, 0, ascii, backtrackerOnly},
		{"one loop", `^(?=a*)[^a]`, 0, strings.Repeat("a", 1<<19), backtrackerOnly},
		{"not-one loop", `^(?=[^z]*)[^a-y]`, 0, ascii, backtrackerOnly},
		{"set repeat", `^(?=[ab]{500000})[^ab]`, 0, ascii, backtrackerOnly},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			re, err := Compile(c.pattern, ECMAScript|c.opts)
			if err != nil {
				t.Fatal(err)
			}
			if !c.tier(re) {
				t.Fatalf("%q does not take the tier the case is for (literal %v, fast %v, bm %v, fc %v)", c.pattern, re.lits != nil, re.fast != nil, re.code.BmPrefix != nil, re.code.FcPrefix != nil)
			}
			plain := interruptSubject(c.subject)
			plain.Interrupt = nil
			if m, err := re.FindSubject(plain, 0, false); m != nil || err != nil {
				t.Fatalf("uninterrupted: %v, %v; want no match", m, err)
			}
			searches := []struct {
				name string
				run  func(*Subject) error
			}{
				{"MatchSubject", func(s *Subject) error { _, err := re.MatchSubject(s, 0); return err }},
				{"FindSubject", func(s *Subject) error { _, err := re.FindSubject(s, 0, false); return err }},
				{"FindSpan", func(s *Subject) error { _, _, err := re.FindSpan(s, 0, false); return err }},
				{"FindGroupSpans", func(s *Subject) error { _, err := re.FindGroupSpans(s, 0, false, nil); return err }},
				{"Owned.FindSpan", func(s *Subject) error { _, _, err := re.Own().FindSpan(s, 0, false); return err }},
			}
			for _, s := range searches {
				sub := interruptSubject(c.subject)
				if err := s.run(sub); !errors.Is(err, ErrInterrupted) {
					t.Errorf("%s: err = %v, want ErrInterrupted", s.name, err)
				}
				if sub.stopped {
					t.Errorf("%s: the subject is left stopped", s.name)
				}
			}
			if re.IsLiteralSet() && c.subject == ascii {
				raised := uint32(1)
				if _, ok, err := re.ContainsASCII(c.subject, &raised); !ok || !errors.Is(err, ErrInterrupted) {
					t.Errorf("ContainsASCII: ok %v, err = %v, want ErrInterrupted", ok, err)
				}
			}
		})
	}
}

func isLiteral(re *Regexp) bool       { return re.lits != nil }
func hasDFA(re *Regexp) bool          { return re.lits == nil && re.fast != nil && re.fast.nfa != nil }
func hasTagged(re *Regexp) bool       { return hasDFA(re) && re.fast.cnfa != nil }
func hasLeadingRun(re *Regexp) bool   { return hasTagged(re) && re.fast.run != nil }
func backtrackerOnly(re *Regexp) bool { return re.lits == nil && re.fast == nil }

// The reverse DFA, which finds a match's start from its end, polls as the forward one does.
func TestReverseDFAPollsTheInterrupt(t *testing.T) {
	re, err := Compile(`a[ab]*`, ECMAScript)
	if err != nil {
		t.Fatal(err)
	}
	nfa := re.fast.nfa
	sub := interruptSubject(strings.Repeat("ab", 1<<18))
	rev := newDFA(nfa, newClassMap(nfa), true)
	if st, ok := rev.searchRev(sub, len(sub.Runes), 0); st >= 0 || !ok || !sub.stopped {
		t.Fatalf("searchRev = %d, %v, stopped %v; want -1, true, stopped", st, ok, sub.stopped)
	}
	sub.Interrupt = nil
	sub.stopped = false
	if st, ok := rev.searchRev(sub, len(sub.Runes), 0); st != 0 || !ok {
		t.Fatalf("uninterrupted searchRev = %d, %v; want 0, true", st, ok)
	}
}

func hasFirstCharSet(re *Regexp) bool {
	return backtrackerOnly(re) && re.code.BmPrefix == nil && re.code.FcPrefix != nil
}

func hasBoyerMoore(re *Regexp) bool { return backtrackerOnly(re) && re.code.BmPrefix != nil }
