package regexp2

import (
	"sync/atomic"

	"github.com/samyfodil/warp/internal/regexp2/syntax"
)

// The fast tier in front of the backtracker. Compile derives, from the parsed tree:
//
//   - a literal prefilter (prefilter.go), for every ECMAScript pattern whose matches provably begin with
//     or contain one of a few literals -- including patterns with backreferences or lookaround;
//   - a Thompson NFA and, per runner, a lazy DFA over it (dfa.go), for patterns in the regular subset.
//
// Neither ever produces a match. The prefilter proves a subject holds no match (or that none starts
// before some position); the DFA finds the one position s at which the leftmost match starts. The
// backtracker then runs exactly as before -- once, anchored at s, when the DFA answered -- so every
// observable result (positions, captures and their per-iteration reset, lastIndex) is the
// backtracker's own. Whenever the fast tier cannot answer (a right-to-left pattern, a sticky search, a
// DFA whose cache keeps overflowing) the scan runs as it always has.

// fastPath is what Compile derived for the fast tier; nil fields are absent tiers.
type fastPath struct {
	nfa *syntax.NFA
	pf  *prefilter
	// cnfa is the capture NFA the tagged DFA runs (tdfa.go, docs/47), nil when the pattern is outside
	// its subset; groups is its number of capture groups, group 0 included.
	cnfa   *syntax.NFA
	groups int
	// run, when the pattern begins with a class run and a literal (syntax.LeadingRun), lets an
	// unanchored tagged search start from the literal instead of from every class character
	// (taggedRun). Only set with cnfa.
	run *syntax.LeadingRun
}

func newFastPath(tree *syntax.RegexTree) *fastPath {
	fp := &fastPath{pf: newPrefilter(syntax.ExtractLiterals(tree))}
	if nfa, ok := syntax.CompileNFA(tree); ok {
		fp.nfa = nfa
		if cnfa, groups, ok := syntax.CompileCaptureNFA(tree); ok && groups <= tdfaMaxGroups {
			fp.cnfa, fp.groups = cnfa, groups
			fp.run = syntax.ExtractLeadingRun(tree)
		}
	}
	if fp.nfa == nil && fp.pf == nil {
		return nil
	}
	return fp
}

// quickHit is the non-nil result a quick (bool-only) search returns when the DFA alone decided a
// match exists; quick callers test it against nil and nothing else.
var quickHit = &Match{}

// fastMisses counts DFA-proposed starts at which the anchored backtracker then found no match. Each one
// is a DFA bug the fallback scan hides from the result, so the differential test asserts it stays 0.
var fastMisses atomic.Int64

// fastState is a runner's per-search cache for the fast tier.
type fastState struct {
	cm       *classMap
	fwd, rev *dfa
	// The last required-literal hit: a later search of the same subject from at or before it knows the
	// literal is there without scanning again, so a global loop over one subject scans it once.
	reqText *rune
	reqLen  int
	reqAt   int
}

// requiredAbsent reports whether no required literal occurs at or after p.
func (r *runner) requiredAbsent(ls *litSet, s *Subject, p int) bool {
	fs := &r.fast
	if len(s.Runes) > 0 && fs.reqText == &s.Runes[0] && fs.reqLen == len(s.Runes) && p <= fs.reqAt {
		return false
	}
	k := ls.index(s, p)
	if k < 0 {
		return true
	}
	if len(s.Runes) > 0 {
		fs.reqText, fs.reqLen, fs.reqAt = &s.Runes[0], len(s.Runes), k
	}
	return false
}

// fastScan runs the fast tier for a forward, unanchored search from p. handled false: the caller
// runs the ordinary scan (from start, which fastScan may have moved past positions where no match can
// begin).
func (r *runner) fastScan(s *Subject, p int, quick bool) (m *Match, start int, handled bool, err error) {
	fp := r.re.fast
	if pf := fp.pf; pf != nil && pf.required != nil && pf.required != pf.prefix && r.requiredAbsent(pf.required, s, p) {
		return nil, p, true, nil
	}
	if fp.nfa != nil {
		fs := &r.fast
		if fs.fwd == nil {
			fs.cm = newClassMap(fp.nfa)
			fs.fwd = newDFA(fp.nfa, fs.cm, false)
			fs.rev = newDFA(fp.nfa, fs.cm, true)
		}
		if !fs.fwd.failed && !fs.rev.failed {
			end, ok := fs.fwd.searchFwd(s, p, quick, fp.pf)
			if ok && end < 0 {
				return nil, p, true, nil
			}
			if ok && quick {
				return quickHit, p, true, nil
			}
			if ok {
				if st, ok := fs.rev.searchRev(s, end, p); ok && st >= 0 {
					m, err := r.scan(s.Runes, st, false, true, r.re.MatchTimeout)
					if m != nil || err != nil {
						return m, st, true, err
					}
					fastMisses.Add(1)
				}
			}
		}
		if s.stopped {
			return nil, p, true, nil
		}
	}
	if pf := fp.pf; pf != nil && pf.prefix != nil {
		q := pf.prefix.index(s, p)
		if q < 0 {
			return nil, p, true, nil
		}
		return nil, q, false, nil
	}
	return nil, p, false, nil
}
