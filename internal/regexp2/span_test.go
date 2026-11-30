package regexp2

import (
	"math/rand"
	"testing"
)

// TestLiteralSearchMatchesBacktracker is the differential for the pure-literal search (litFind) and
// for FindSpan: on every subject and start, anchored and not, the literal path and the span path must
// report exactly the extent the backtracker's own Match carries.
func TestLiteralSearchMatchesBacktracker(t *testing.T) {
	pats := []struct {
		src string
		lit bool // must take the literal path
	}{
		{",", true}, {"foo", true}, {"aa", true}, {"a(?:bc)", true}, {"cat|dog|bird", true},
		{"a|ab", true}, {"ab|a", true}, {"b|ab|abc", true}, {"é", true}, {"é|e", false}, {"é|ée", true},
		{"(?:x|yz)", true}, {"\U0001F600|q", false}, {"\U0001F600|qq", true},
		{"a|", false}, {"(a)", false}, {"a*", false}, {"[ab]", false}, {"a|b+", false}, {"^a", false},
		{"(?i:a)", false}, {"a\\b", false},
	}
	alpha := []rune{'a', 'b', 'c', 'd', 'o', 'g', 't', 'i', 'r', 'f', ',', 'x', 'y', 'z', 'q', 'é', 'e', 0x1F600}
	rng := rand.New(rand.NewSource(1))
	subjects := []string{"", "a", "ab", "abc", "aaa", "the cat and dog and bird", "xyzyz"}
	for i := 0; i < 300; i++ {
		n := rng.Intn(12)
		r := make([]rune, n)
		for j := range r {
			r[j] = alpha[rng.Intn(len(alpha))]
		}
		subjects = append(subjects, string(r))
	}
	for _, p := range pats {
		fast, err := Compile(p.src, ECMAScript)
		if err != nil {
			t.Fatalf("%q: %v", p.src, err)
		}
		if (fast.lits != nil) != p.lit {
			t.Fatalf("%q: literal path = %v, want %v", p.src, fast.lits != nil, p.lit)
		}
		slow, _ := Compile(p.src, ECMAScript)
		slow.lits, slow.litSet, slow.litASCII = nil, nil, ""
		slow.fast = nil // the plain backtracker
		for _, str := range subjects {
			runes := []rune(str)
			subj := &Subject{Runes: runes}
			ascii := true
			for _, c := range runes {
				if c >= 0x80 {
					ascii = false
				}
			}
			if ascii {
				subj.ASCII, subj.IsASCII = str, true
			}
			for at := 0; at <= len(runes); at++ {
				for _, anchored := range []bool{false, true} {
					want, _ := slow.FindSubject(&Subject{Runes: runes}, at, anchored)
					got, _ := fast.FindSubject(subj, at, anchored)
					ws, wl := -1, 0
					if want != nil {
						ws, wl = want.Index, want.Length
					}
					gs, gl := -1, 0
					if got != nil {
						gs, gl = got.Index, got.Length
					}
					ss, sl, _ := fast.FindSpan(subj, at, anchored)
					if ss < 0 {
						sl = 0
					}
					if gs != ws || gl != wl || ss != ws || sl != wl {
						t.Fatalf("%q on %q at %d anchored=%v: match (%d,%d) span (%d,%d), backtracker (%d,%d)",
							p.src, str, at, anchored, gs, gl, ss, sl, ws, wl)
					}
					q, _ := fast.MatchSubject(subj, at)
					if !anchored && q != (want != nil) {
						t.Fatalf("%q on %q at %d: quick %v, backtracker %v", p.src, str, at, q, want != nil)
					}
				}
			}
		}
	}
}

// TestGroupSpansMatchGroups is the differential for FindGroupSpans: every group's extent must be what
// FindSubject's Match reports through GroupByNumber -- including the ECMAScript capture reset of a
// quantified group, optional and nested groups, alternation, backreferences, lookaround captures and
// named groups.
func TestGroupSpansMatchGroups(t *testing.T) {
	pats := []string{
		`(\w+)@(\w+)\.com`, `(a)|(b)`, `((a)|b)+`, `(z)((a+)?(b+)?(c))*`, `(a)?b`, `(?:(a)|(b))*c`,
		`(a)(?=(b))`, `(a)\1`, `(?<x>a)(?<y>b)?`, `((\d)(\d)?)-`, `(.)(.)?(.)?`, `,`, `cat|dog`, `x*`,
		`(?:a(b)?)+`, `(a*)*b`, `(a|ab)(c|bcd)(d*)`,
	}
	alpha := []rune{'a', 'b', 'c', 'd', 'z', 'x', '@', '.', 'm', 'o', '1', '2', '-', ',', 'w'}
	rng := rand.New(rand.NewSource(2))
	subjects := []string{"", "please write to john.smith_42@example.com now", "zaacbbbcac", "aab", "12-3-", "abcd"}
	for i := 0; i < 200; i++ {
		r := make([]rune, rng.Intn(14))
		for j := range r {
			r[j] = alpha[rng.Intn(len(alpha))]
		}
		subjects = append(subjects, string(r))
	}
	var buf []int
	for _, p := range pats {
		re, err := Compile(p, ECMAScript)
		if err != nil {
			t.Fatalf("%q: %v", p, err)
		}
		for _, str := range subjects {
			runes := []rune(str)
			for at := 0; at <= len(runes); at++ {
				for _, anchored := range []bool{false, true} {
					m, _ := re.FindSubject(&Subject{Runes: runes}, at, anchored)
					sp, _ := re.FindGroupSpans(&Subject{Runes: runes}, at, anchored, buf)
					if (m == nil) != (sp == nil) {
						t.Fatalf("%q on %q at %d: match %v, spans %v", p, str, at, m != nil, sp)
					}
					if m == nil {
						continue
					}
					buf = sp
					if len(sp) != 2*m.GroupCount() {
						t.Fatalf("%q on %q: %d spans for %d groups", p, str, len(sp)/2, m.GroupCount())
					}
					for g := 0; g < m.GroupCount(); g++ {
						ws, wl := -1, 0
						if gr := m.GroupByNumber(g); gr != nil && len(gr.Captures) != 0 {
							ws, wl = gr.Index, gr.Length
						}
						if sp[2*g] != ws || (ws >= 0 && sp[2*g+1] != wl) {
							t.Fatalf("%q on %q at %d anchored=%v group %d: span (%d,%d), Match (%d,%d)",
								p, str, at, anchored, g, sp[2*g], sp[2*g+1], ws, wl)
						}
					}
				}
			}
		}
	}
}
