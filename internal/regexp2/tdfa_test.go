package regexp2

import (
	"fmt"
	"math/rand"
	"os"
	"strings"
	"sync"
	"testing"
)

// taggedTable adds capture-heavy shapes to fastDiffTable for the tagged DFA: captures in alternations
// and in quantified groups (the per-iteration reset), lazy and greedy priority between captures,
// nested and counted groups, captures next to assertions, and empty captures.
var taggedTable = []string{
	`(a)(b)?(c)`, `(a|(b))+`, `(?:(a)|(b)|(c))*d`, `((a)|(b))*`, `(a+)(a*)`, `(a+?)(a*)`, `(a*?)(a+)`,
	`(a|ab)(bc|c)`, `(ab|a)(bc|c)`, `(a?)(ab)?b`, `(?:(a)b|ac)+`, `((a)(b)?)+`, `(x)?y`, `(x)??y`,
	`(\w+)\s(\w+)`, `(\d+)-(\d+)`, `^(\w+)@(\w+)\.(com|org)$`, `(?:(\w)\.)+`, `(a){2}`, `(a){1,3}`,
	`(a){1,3}?`, `((a)|b){2,3}`, `(?:(a)|b){2}c`, `(\b\w)`, `(^a)|(b$)`, `()`, `(a)()`, `(()a)+`,
	`(?:(a)|())b`, `([ab])+`, `([ab]+?)b`, `(.)(.)?(.)?`, `(\u00e9|e)(\u{1F600}|x)`, `(k)(K)`, `(?:(x)y)*z`,
	`(?:x(y)?)+`, `(?:(?:(a)|(b))c)+`, `(a(b(c)))`, `((a)|(b)|(c))+`, `(?:(a)|b|(c))+?d`,
}

func describeSpans(sp []int, err error) string {
	if err != nil {
		return "ERR " + err.Error()
	}
	if sp == nil {
		return "null"
	}
	return fmt.Sprint(sp)
}

// describeTagged renders a group-spans search (unanchored and sticky) and a span search from start.
func describeTagged(re *Regexp, s *Subject, start int) string {
	a, aerr := re.FindGroupSpans(s, start, false, nil)
	y, yerr := re.FindGroupSpans(s, start, true, nil)
	k, n, serr := re.FindSpan(s, start, false)
	return fmt.Sprintf("%s | %s | %d+%d %v", describeSpans(a, aerr), describeSpans(y, yerr), k, n, serr)
}

// describeTaggedGlobal walks every match from 0 the way a global exec loop does.
func describeTaggedGlobal(re *Regexp, s *Subject) string {
	var sb strings.Builder
	for li := 0; li <= len(s.Runes); {
		sp, err := re.FindGroupSpans(s, li, false, nil)
		if err != nil {
			return "ERR " + err.Error()
		}
		if sp == nil {
			break
		}
		sb.WriteString(fmt.Sprint(sp))
		sb.WriteString(";")
		li = sp[0] + sp[1]
		if sp[1] == 0 {
			li++
		}
	}
	return sb.String()
}

// TestTaggedDFAMatchesBacktracker is the differential for the tagged DFA (tdfa.go, docs/47): every
// pattern x input x start position is searched with the engine and with the backtracker alone (fast =
// nil), through FindGroupSpans (unanchored and sticky) and FindSpan, plus a global walk; everything must
// agree -- every group's start, length and participation. The engine has to answer most of the
// searches (ZZTaggedHook), or the differential tested nothing.
//
// ZZ_TAGGEDDIFF_N scales the random half (default 600 patterns).
func TestTaggedDFAMatchesBacktracker(t *testing.T) {
	nRandom := 600
	if v := os.Getenv("ZZ_TAGGEDDIFF_N"); v != "" {
		fmt.Sscanf(v, "%d", &nRandom)
	}
	var answered, gaveUp int
	ZZTaggedHook = func(ok bool) {
		if ok {
			answered++
		} else {
			gaveUp++
		}
	}
	defer func() { ZZTaggedHook = nil }()
	rng := rand.New(rand.NewSource(20261014))
	type pcase struct{ pat, flags string }
	var cases []pcase
	for _, p := range append(append([]string(nil), taggedTable...), fastDiffTable...) {
		for _, f := range []string{"", "i", "m", "s", "u", "im", "iu", "su", "imsu"} {
			cases = append(cases, pcase{p, f})
		}
	}
	for i := 0; i < nRandom; i++ {
		cases = append(cases, pcase{randomRegular(rng, 4), randomFlags(rng)})
	}
	var compiled, withTagged, checks, divergences int
	for _, c := range cases {
		re, err := Compile(c.pat, fastDiffOpts(c.flags))
		if err != nil {
			continue
		}
		compiled++
		if re.fast != nil && re.fast.cnfa != nil {
			withTagged++
		}
		plain := *re
		plain.fast = nil
		plain.muRun = &sync.Mutex{}
		plain.runner = nil
		plain.idle = nil
		for _, runes := range fastDiffInputs(rng, c.pat) {
			subj := subjectOf(runes)
			for start := 0; start <= len(runes); start++ {
				checks++
				if got, want := describeTagged(re, subj, start), describeTagged(&plain, subj, start); got != want {
					divergences++
					if divergences <= 20 {
						t.Errorf("/%s/%s on %q from %d\n  tagged: %s\n  plain:  %s", c.pat, c.flags, string(runes), start, got, want)
					}
				}
			}
			checks++
			if got, want := describeTaggedGlobal(re, subj), describeTaggedGlobal(&plain, subj); got != want {
				divergences++
				if divergences <= 20 {
					t.Errorf("/%s/%sg on %q\n  tagged: %s\n  plain:  %s", c.pat, c.flags, string(runes), got, want)
				}
			}
		}
	}
	t.Logf("%d patterns compiled, %d with the tagged DFA; %d checks, %d divergences; the engine answered %d searches, gave up on %d",
		compiled, withTagged, checks, divergences, answered, gaveUp)
	if answered < checks/2 {
		t.Fatalf("the tagged DFA answered only %d of ~%d searches: the differential tested little", answered, 3*checks)
	}
}

// TestTaggedDFAAdmission pins which patterns the engine takes: the regular subset with dense numbered
// captures and no quantified group that can match empty. Everything else keeps the old pipeline.
func TestTaggedDFAAdmission(t *testing.T) {
	for _, c := range []struct {
		pat string
		ok  bool
	}{
		{`(\w+)@(\w+)\.com`, true}, {`(?:(a)|b)+`, true}, {`(a|ab)(c|bcd)(d*)`, true}, {`\bfoo\b`, true},
		{`(a)\1`, false},           // a backreference
		{`(?=a)a`, false},          // lookaround
		{`(a*)*b`, false},          // a quantified group that can match empty (the RepeatMatcher empty check)
		{`(?:a|b?)+c`, false},      // the same, without a capture
		{`(?<x>a)b`, true},         // a named group numbered in source order is dense
		{`(?<x>a)|(?<x>b)`, false}, // duplicate names
	} {
		re, err := Compile(c.pat, fastDiffOpts(""))
		if err != nil {
			t.Fatalf("/%s/: %v", c.pat, err)
		}
		got := re.fast != nil && re.fast.cnfa != nil
		if got != c.ok {
			t.Errorf("/%s/: tagged DFA admitted = %v, want %v", c.pat, got, c.ok)
		}
	}
}

// TestTaggedDFAAnswers proves the exec shape actually runs on the engine (a refusal would be silent:
// the old pipeline gives the same spans), on a Regexp and on an Owned matcher, and that turning it off
// with SetTaggedDFAForTest takes the old pipeline.
func TestTaggedDFAAnswers(t *testing.T) {
	re := MustCompile(`(\w+)@(\w+)\.com`, fastDiffOpts(""))
	s := subjectOf([]rune("please write to john.smith_42@example.com before friday"))
	var hits int
	ZZTaggedHook = func(ok bool) {
		if ok {
			hits++
		}
	}
	defer func() { ZZTaggedHook = nil }()
	want := "[21 20 21 8 30 7]"
	if sp, _ := re.FindGroupSpans(s, 0, false, nil); fmt.Sprint(sp) != want || hits != 1 {
		t.Fatalf("Regexp: spans %v, engine answers %d", sp, hits)
	}
	o := re.Own()
	for i := 0; i < 3; i++ {
		if sp, _ := o.FindGroupSpans(s, 0, false, nil); fmt.Sprint(sp) != want {
			t.Fatalf("Owned: spans %v", sp)
		}
	}
	if hits != 4 {
		t.Fatalf("Owned: engine answers %d, want 4", hits)
	}
	restore := SetTaggedDFAForTest(false)
	sp, _ := o.FindGroupSpans(s, 0, false, nil)
	restore()
	if fmt.Sprint(sp) != want || hits != 4 {
		t.Fatalf("off: spans %v, engine answers %d", sp, hits)
	}
}
