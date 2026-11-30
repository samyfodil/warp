package regexp2

import (
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"testing"

	"github.com/samyfodil/warp/internal/regexp2/syntax"
)

// leadingRunTable is the shape taggedRun takes (syntax.LeadingRun): a class run as the pattern's first
// element, then a literal whose first character the class excludes -- greedy and lazy runs, bounded
// and unbounded, inside capture and non-capturing groups, with tails that can fail after the literal.
var leadingRunTable = []string{
	`(\w+)@(\w+)\.com`, `\w+@\w+`, `[a-z]+:\/\/\w+`, `\d{3}-\d{4}`, `\d{2,3}-x`, `[^=]+=(\w*)`, `a*b`,
	`a+?b+`, `(a{0,2})b(c|d)`, `([ab]+)c(?:a|b)*c`, `(?:(\w+))@(x|\w+\.)`, `x*?y`, `(\d+)-(\d+)`,
	`[^@]+@`, `\w+@\w+\.com\b`, `(\w{2,})@`, `(a{2})b`, `a{1,2}?bc`, `\s*,`, `[^,]*,(a)?`, `\d+\.\d+`,
	`(\w+)@(\w+)\.com|z`, `a+ba+b`,
}

// leadingRunInputs are subjects with several literal occurrences, runs of every length before them, and
// tails that succeed only at some of them.
func leadingRunInputs(rng *rand.Rand, pat string) [][]rune {
	var out [][]rune
	for _, s := range []string{
		"please write to john.smith_42@example.com before friday", "a@b@c.com", "@@x.com", "x@", "@",
		"ab@cd ef@gh.com", "555-1234 12-x 1234-x", "aab aaab ab b", "k=v, x=, =y", "1.5 22.75 .5 3.",
		"abc,ab,,a", "xy xxy y", "aabaab ab", "a.b@c.d@e.com", "1-2-3", "  ,  , ,", "", "ab", "aaaa",
	} {
		out = append(out, []rune(s))
	}
	alpha := []rune("ab@.cxy-=,1 9:/")
	for i := 0; i < 8; i++ {
		in := make([]rune, rng.Intn(14))
		for j := range in {
			in[j] = alpha[rng.Intn(len(alpha))]
		}
		out = append(out, in)
	}
	return out
}

// randomLeadingRun builds a random pattern of the leading-run shape: a class run, a literal the class
// excludes, and a random regular tail.
func randomLeadingRun(rng *rand.Rand) string {
	runs := []struct{ class, excl string }{
		{`\w`, "@.-=, "}, {`[ab]`, "@.c-x"}, {`\d`, "-.@x"}, {`[^@]`, "@"}, {`a`, "b@."}, {`[^,]`, ","},
	}
	r := runs[rng.Intn(len(runs))]
	qs := []string{"+", "*", "{2,}", "{1,3}", "+?", "*?", "{2}", "{0,2}"}
	run := r.class + qs[rng.Intn(len(qs))]
	switch rng.Intn(3) {
	case 0:
		run = "(" + run + ")"
	case 1:
		run = "(?:" + run + ")"
	}
	lit := string(r.excl[rng.Intn(len(r.excl))])
	if strings.ContainsRune(`.-`, rune(lit[0])) {
		lit = `\` + lit
	}
	if rng.Intn(2) == 0 {
		lit += "a"
	}
	return run + lit + randomRegular(rng, 2)
}

// TestLeadingRunMatchesBacktracker is the differential for taggedRun: every leading-run pattern x input x
// start position searched with the engine (taggedRun in front of the tagged DFA) and with the
// backtracker alone, through FindGroupSpans (unanchored and sticky), FindSpan and a global walk. The
// leading-run start has to answer most unanchored searches (ZZLeadingRunHook), or nothing was tested.
func TestLeadingRunMatchesBacktracker(t *testing.T) {
	for _, tail := range []bool{true, false} {
		restore := SetLeadingTailForTest(tail)
		testLeadingRunMatchesBacktracker(t)
		restore()
	}
}

func testLeadingRunMatchesBacktracker(t *testing.T) {
	var answered, passed int
	ZZLeadingRunHook = func(ok bool) {
		if ok {
			answered++
		} else {
			passed++
		}
	}
	defer func() { ZZLeadingRunHook = nil }()
	rng := rand.New(rand.NewSource(20261015))
	type pcase struct{ pat, flags string }
	var cases []pcase
	for _, p := range leadingRunTable {
		for _, f := range []string{"", "m", "s", "u", "su"} {
			cases = append(cases, pcase{p, f})
		}
	}
	for i := 0; i < 400; i++ {
		cases = append(cases, pcase{randomLeadingRun(rng), []string{"", "m", "s", "u"}[rng.Intn(4)]})
	}
	var withRun, withTail, checks, divergences int
	for _, c := range cases {
		re, err := Compile(c.pat, fastDiffOpts(c.flags))
		if err != nil {
			continue
		}
		if re.fast == nil || re.fast.run == nil {
			continue
		}
		withRun++
		if re.fast.run.Tail != nil {
			withTail++
		}
		plain := *re
		plain.fast = nil
		plain.muRun = &sync.Mutex{}
		plain.runner = nil
		plain.idle = nil
		for _, runes := range leadingRunInputs(rng, c.pat) {
			subj := subjectOf(runes)
			for start := 0; start <= len(runes); start++ {
				checks++
				if got, want := describeTagged(re, subj, start), describeTagged(&plain, subj, start); got != want {
					divergences++
					if divergences <= 20 {
						t.Errorf("/%s/%s on %q from %d\n  engine: %s\n  plain:  %s", c.pat, c.flags, string(runes), start, got, want)
					}
				}
			}
			checks++
			if got, want := describeTaggedGlobal(re, subj), describeTaggedGlobal(&plain, subj); got != want {
				divergences++
				if divergences <= 20 {
					t.Errorf("/%s/%sg on %q\n  engine: %s\n  plain:  %s", c.pat, c.flags, string(runes), got, want)
				}
			}
		}
	}
	t.Logf("%d leading-run patterns; %d checks, %d divergences; the run start answered %d searches and passed %d on",
		withRun, checks, divergences, answered, passed)
	if withTail < withRun*3/4 {
		t.Fatalf("only %d of %d leading-run patterns have a tail automaton", withTail, withRun)
	}
	if withRun < len(leadingRunTable) || answered < checks/2 {
		t.Fatalf("leading-run patterns %d (table %d), answered %d of ~%d checks: the differential tested little",
			withRun, len(leadingRunTable), answered, checks)
	}
}

// TestLeadingRunAdmission pins which patterns get a LeadingRun: the shape needs a case-sensitive run
// as the FIRST element and a case-sensitive literal right after it that the run's class excludes.
func TestLeadingRunAdmission(t *testing.T) {
	for _, c := range []struct {
		pat, flags string
		want       string // "" = refused, else "lit min max"
	}{
		{`(\w+)@(\w+)\.com`, "", "@ 1 -1"},
		{`\d{3}-\d{4}`, "", "- 3 3"},
		{`[^=]*=`, "", "= 0 -1"},
		{`(?:(a+?))b`, "", "b 1 -1"},
		{`\w+@x`, "i", ""},     // case-insensitive: the class is not what it lists
		{`^\w+@`, "", ""},      // an assertion first
		{`\w+\w@`, "", ""},     // no literal after the run
		{`[a-z@]+@`, "", ""},   // the class holds the literal
		{`(\w+)?@`, "", ""},    // the run inside an optional group
		{`\w+|x@`, "", ""},     // an alternation at the top
		{`é+x`, "", ""},        // a non-ASCII run
		{`\w+é`, "", ""},       // a non-ASCII literal
		{`(\w+)(@)`, "", ""},   // the literal inside a group
		{`\w+@`, "", "@ 1 -1"}, // the minimal shape
	} {
		tree, err := syntax.Parse(c.pat, syntax.RegexOptions(fastDiffOpts(c.flags)))
		if err != nil {
			t.Fatalf("/%s/: %v", c.pat, err)
		}
		got := ""
		if lr := syntax.ExtractLeadingRun(tree); lr != nil {
			got = fmt.Sprintf("%c %d %d", lr.Lit, lr.Min, lr.Max)
		}
		if got != c.want {
			t.Errorf("/%s/%s: leading run %q, want %q", c.pat, c.flags, got, c.want)
		}
	}
}

// TestLeadingRunAnswers proves the exec shape takes the leading-run start, and that the knob turns it off.
func TestLeadingRunAnswers(t *testing.T) {
	re := MustCompile(`(\w+)@(\w+)\.com`, fastDiffOpts(""))
	s := subjectOf([]rune("please write to john.smith_42@example.com before friday"))
	var hits int
	ZZLeadingRunHook = func(ok bool) {
		if ok {
			hits++
		}
	}
	defer func() { ZZLeadingRunHook = nil }()
	want := "[21 20 21 8 30 7]"
	o := re.Own()
	if sp, _ := o.FindGroupSpans(s, 0, false, nil); fmt.Sprint(sp) != want || hits != 1 {
		t.Fatalf("on: spans %v, run start answered %d", sp, hits)
	}
	restore := SetLeadingRunForTest(false)
	sp, _ := o.FindGroupSpans(s, 0, false, nil)
	restore()
	if fmt.Sprint(sp) != want || hits != 1 {
		t.Fatalf("off: spans %v, run start answered %d", sp, hits)
	}
}
