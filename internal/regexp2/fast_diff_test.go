package regexp2

import (
	"fmt"
	"math/rand"
	"os"
	"strings"
	"sync"
	"testing"
)

// TestFastTierMatchesBacktracker is the differential for the fast tier (engine.go): every pattern x
// input x start position is searched twice, once with the tier and once with it removed (re.fast = nil,
// the backtracker alone), and the two must agree on EVERYTHING a caller can observe -- whether there is
// a match, every group's index/length/participation, the match end (lastIndex) -- for a plain search,
// a boolean search, a sticky search, and a global walk that advances past empty matches the way
// RegExpBuiltinExec's callers do.
//
// The pattern set is a hand-picked table (regular patterns, prefilter-only patterns with backreferences
// and lookaround, flag combinations) plus a seeded random generator over the regular subset. The
// inputs are generated from each pattern's own alphabet so that matches are frequent.
//
// ZZ_FASTDIFF_N scales the random half (default 400 patterns; the campaign reported in the commit ran 3000).
func TestFastTierMatchesBacktracker(t *testing.T) {
	fastMisses.Store(0)
	nRandom := 400
	if v := os.Getenv("ZZ_FASTDIFF_N"); v != "" {
		fmt.Sscanf(v, "%d", &nRandom)
	}
	rng := rand.New(rand.NewSource(20260926))
	type pcase struct{ pat, flags string }
	var cases []pcase
	for _, p := range fastDiffTable {
		for _, f := range []string{"", "i", "m", "s", "u", "im", "iu", "su", "imsu"} {
			cases = append(cases, pcase{p, f})
		}
	}
	for i := 0; i < nRandom; i++ {
		cases = append(cases, pcase{randomRegular(rng, 4), randomFlags(rng)})
	}
	var compiled, withNFA, withPF, checks, divergences, endChecks, endDiffs int
	for _, c := range cases {
		re, err := Compile(c.pat, fastDiffOpts(c.flags))
		if err != nil {
			continue
		}
		compiled++
		if re.fast == nil {
			continue
		}
		if re.fast.nfa != nil {
			withNFA++
		}
		if re.fast.pf != nil {
			withPF++
		}
		plain := *re
		plain.fast = nil
		plain.muRun = &sync.Mutex{}
		plain.runner = nil
		for _, runes := range fastDiffInputs(rng, c.pat) {
			in := string(runes)
			subj := subjectOf(runes)
			for start := 0; start <= len(runes); start++ {
				checks++
				got := describeFind(re, subj, start)
				want := describeFind(&plain, subj, start)
				if re.fast.nfa != nil {
					if e, ok := dfaEnd(re, subj, start); ok {
						m, _ := plain.FindSubject(subj, start, false)
						be := -1
						if m != nil {
							be = m.Index + m.Length
						}
						endChecks++
						if e != be {
							endDiffs++
							if !re.fast.nfa.NullableLoop {
								t.Errorf("leftmost-first end differs without a nullable loop: /%s/%s on %q from %d: dfa %d, backtracker %d",
									c.pat, c.flags, in, start, e, be)
							} else if endDiffs <= 3 {
								t.Logf("leftmost-first end differs: /%s/%s on %q from %d: dfa %d, backtracker %d",
									c.pat, c.flags, in, start, e, be)
							}
						}
					}
				}
				if got != want {
					divergences++
					if divergences <= 20 {
						t.Errorf("/%s/%s on %q from %d\n  fast: %s\n  plain: %s", c.pat, c.flags, in, start, got, want)
					}
				}
			}
			checks++
			if got, want := describeGlobal(re, subj), describeGlobal(&plain, subj); got != want {
				divergences++
				if divergences <= 20 {
					t.Errorf("/%s/%sg on %q\n  fast: %s\n  plain: %s", c.pat, c.flags, in, got, want)
				}
			}
		}
	}
	if m := fastMisses.Load(); m != 0 {
		t.Errorf("%d DFA-proposed starts had no backtracker match (hidden by the fallback)", m)
	}
	t.Logf("DFA leftmost-first end vs the backtracker's end: %d of %d differ, all in patterns with a nullable quantified group", endDiffs, endChecks)
	t.Logf("%d patterns compiled (%d with an NFA, %d with a prefilter), %d checks, %d divergences",
		compiled, withNFA, withPF, checks, divergences)
	if withNFA == 0 || withPF == 0 {
		t.Fatal("the fast tier never engaged: the differential tested nothing")
	}
}

// dfaEnd is the forward DFA's own leftmost-first match end from start (-1: none).
func dfaEnd(re *Regexp, s *Subject, start int) (int, bool) {
	r := re.getRunner()
	defer re.putRunner(r)
	fs := &r.fast
	if fs.fwd == nil {
		fs.cm = newClassMap(re.fast.nfa)
		fs.fwd = newDFA(re.fast.nfa, fs.cm, false)
		fs.rev = newDFA(re.fast.nfa, fs.cm, true)
	}
	return fs.fwd.searchFwd(s, start, false, nil)
}

func fastDiffOpts(flags string) RegexOptions {
	opts := RegexOptions(ECMAScript)
	for _, f := range flags {
		switch f {
		case 'i':
			opts |= IgnoreCase
		case 'm':
			opts |= Multiline
		case 's':
			opts |= Singleline
		case 'u':
			opts |= Unicode
		}
	}
	return opts
}

func subjectOf(runes []rune) *Subject {
	s := &Subject{Runes: runes, IsASCII: true}
	b := make([]byte, 0, len(runes))
	for _, r := range runes {
		if r < 0 || r >= 0x80 {
			s.IsASCII = false
			break
		}
		b = append(b, byte(r))
	}
	if s.IsASCII {
		s.ASCII = string(b)
	}
	return s
}

func describeMatch(m *Match) string {
	if m == nil {
		return "null"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "end=%d", m.Index+m.Length)
	for _, g := range m.Groups() {
		if len(g.Captures) == 0 {
			sb.WriteString(" -")
		} else {
			fmt.Fprintf(&sb, " %d+%d", g.Index, g.Length)
		}
	}
	return sb.String()
}

// describeFind renders a plain, a boolean and a sticky search from start.
func describeFind(re *Regexp, s *Subject, start int) string {
	m, err := re.FindSubject(s, start, false)
	if err != nil {
		return "ERR " + err.Error()
	}
	ok, err := re.MatchSubject(s, start)
	if err != nil {
		return "ERR " + err.Error()
	}
	y, err := re.FindSubject(s, start, true)
	if err != nil {
		return "ERR " + err.Error()
	}
	return fmt.Sprintf("%s | %v | %s", describeMatch(m), ok, describeMatch(y))
}

// describeGlobal walks every match from 0 the way a global replace does: lastIndex = end, and an
// empty match advances by one position.
func describeGlobal(re *Regexp, s *Subject) string {
	var sb strings.Builder
	for li := 0; li <= len(s.Runes); {
		m, err := re.FindSubject(s, li, false)
		if err != nil {
			return "ERR " + err.Error()
		}
		if m == nil {
			break
		}
		sb.WriteString(describeMatch(m))
		sb.WriteString(";")
		li = m.Index + m.Length
		if m.Length == 0 {
			li++
		}
	}
	return sb.String()
}

// fastDiffTable: regular patterns first, then patterns the NFA refuses but the prefilter accepts.
var fastDiffTable = []string{
	`foo`, `a`, `ab|cd`, `cat|dog|bird`, `(cat|category)`, `[0-9]+`, `\d{3}-\d{4}`, `^\d{3}-\d{4}$`,
	`(\w+)@(\w+)\.com`, `a*`, `a+?`, `(a|ab)(c|bcd)(d*)`, `(?:a|b)*c`, `(a*)*b`, `(a*)+`, `(a|b)*?b`,
	`(?:(a)|b)+`, `(?:(a)|(b))+`, `((a)|b)+`, `(a)|b`, `x*`, `^`, `$`, `^$`, `\b`, `\B`, `\bfoo\b`,
	`\Bo\B`, `^a|b$`, `(?:^|,)(\w*)`, `a{2,3}`, `a{2,3}?`, `(?:ab){2,}`, `(ab|a)(bc|c)?`, `.`, `.+`,
	`.*?x`, `[^a]+`, `[a-c]{2}`, `(?:x|y|z)+q`, `[\s\S]`, `\s+`, `\S+`, `\W`, `k`, `K`, `s`, `ſ`,
	`K`, `ß`, `é`, `[é-ë]+`, `😀`, `\ud83d`, `\u{1F600}`, `.{2}`, `^.$`, `(a|)+`, `(|a)+`,
	`(?:)`, `a|`, `|a`, `(a?)+?b`, `(?:a?b?)*c`, `(?:a*?)*`, `ab*c`, `a.c`, `\n`, `^b`, `a$`, `a\r?$`,
	`foo|foobar`, `foobar|foo`, `(?:foo|bar)baz`, `x(?:foo|bar)`, `[ab]c`, `-`, `a{0}`, `(a){0}b`,
	`(a{2}){2}`, `(?:a{0,2}b){2}`, `\bé`, `(?i:a)b`, `(?-i:a)b`, `a(?i:b)c`,
	// prefilter only: backreferences and lookaround keep the backtracker
	`(a)\1`, `(\w)\1foo`, `(?=foo)f`, `(?!a)\w`, `(?<=a)b`, `(?<!a)b`, `foo(?=bar)`, `(?<x>a)\k<x>`,
	`(?:(a)|b)\1c`, `a(?=b)|c`, `(?=.*d)abc`,
}

// randomRegular draws a pattern from the regular subset, depth-bounded.
func randomRegular(rng *rand.Rand, depth int) string {
	atoms := []string{"a", "b", "c", "ab", ".", "[ab]", "[^a]", "\\d", "\\w", "\\s", "\\b", "\\B", "^", "$",
		"é", "k", "K", "-", "\\n", "[a-c]", "(?:)", "\\u212a"}
	if depth <= 0 || rng.Intn(3) == 0 {
		return atoms[rng.Intn(len(atoms))]
	}
	var s string
	switch rng.Intn(6) {
	case 0, 1:
		n := 2 + rng.Intn(2)
		for i := 0; i < n; i++ {
			s += randomRegular(rng, depth-1)
		}
	case 2:
		s = randomRegular(rng, depth-1) + "|" + randomRegular(rng, depth-1)
	case 3:
		s = "(" + randomRegular(rng, depth-1) + ")"
	case 4:
		s = "(?:" + randomRegular(rng, depth-1) + ")"
	default:
		s = "(" + randomRegular(rng, depth-1) + ")"
	}
	if rng.Intn(3) == 0 {
		qs := []string{"*", "+", "?", "{2}", "{1,2}", "{0,3}", "*?", "+?", "??", "{1,}?"}
		s = "(?:" + s + ")" + qs[rng.Intn(len(qs))]
	}
	return s
}

func randomFlags(rng *rand.Rand) string {
	f := ""
	for _, c := range "imsu" {
		if rng.Intn(3) == 0 {
			f += string(c)
		}
	}
	return f
}

// fastDiffInputs builds inputs from the characters the pattern mentions plus a fixed set of
// boundary-probing characters.
func fastDiffInputs(rng *rand.Rand, pat string) [][]rune {
	alpha := []rune{'a', 'b', 'c', ' ', '\n', '\r', 'x', 'é', 'K', 'k', 'K', 'ſ', 's', 'S', '1', '-',
		'\U0001F600', 0xD83D, 'f', 'o', 'd', 'g'}
	for _, r := range pat {
		if r != '\\' && r != '(' && r != ')' && r != '[' && r != ']' && r != '|' && r != '?' && r != '*' && r != '+' {
			alpha = append(alpha, r)
		}
	}
	var out [][]rune
	for _, s := range []string{"", "a", "foo", "cat dog bird", "555-1234", "john.smith_42@example.com", "aaa",
		"abab", "foobarbaz", "ab\ncd", "éKk"} {
		out = append(out, []rune(s))
	}
	out = append(out, []rune{0xD83D, 0xDE00, 'a'}, []rune{'a', 0xD83D})
	for i := 0; i < 6; i++ {
		n := rng.Intn(9)
		in := make([]rune, n)
		for j := range in {
			in[j] = alpha[rng.Intn(len(alpha))]
		}
		out = append(out, in)
	}
	return out
}
