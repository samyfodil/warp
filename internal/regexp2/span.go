package regexp2

import (
	"strings"

	"github.com/samyfodil/warp/internal/regexp2/syntax"
)

// litMaxAlts bounds the alternation a literal search takes over: litSet.index tries every
// alternative at each candidate position, so past a handful the DFA tier is the better scanner.
const litMaxAlts = 16

// FindSpan is FindSubject for a caller that needs only the match's extent: the start rune index and
// the length in runes of the leftmost match at or after startAt (only AT startAt when anchored), or
// start -1 when there is none. It returns the same extent FindSubject's Match would carry, without
// allocating that Match: the runner records group 0's capture and keeps its match buffers for the
// next search.
func (re *Regexp) FindSpan(s *Subject, startAt int, anchored bool) (start, length int, err error) {
	if re.lits != nil {
		k, n := re.litFind(s, startAt, anchored)
		return k, n, s.done(nil)
	}
	runner := re.getRunner()
	start, length, err = runner.findSpan(s, startAt, anchored)
	re.putRunner(runner)
	return start, length, err
}

// findSpan is FindSpan on runner r (re.lits == nil).
func (r *runner) findSpan(s *Subject, startAt int, anchored bool) (start, length int, err error) {
	if found, ok := r.tagged(s, startAt, anchored); ok {
		if err := s.done(nil); !found || err != nil {
			return -1, 0, err
		}
		res := r.tagRes()
		return res[0], res[1] - res[0], nil
	}
	r.spanOnly = true
	m, err := r.runSubject(false, startAt, s, anchored)
	start, length = r.spanIdx, r.spanLen
	r.spanOnly = false
	if m == nil || err != nil {
		return -1, 0, err
	}
	return start, length, nil
}

// litFind is the leftmost match of a pure-literal pattern (re.lits) at or after at (only at `at`
// when anchored): its start and length, or -1 (also when the search stopped). At a position the pattern matches exactly when one
// of its strings occurs there, and the match is the FIRST such string in alternative order -- the
// backtracker tries the alternatives in that order and stops at the first that succeeds.
func (re *Regexp) litFind(s *Subject, at int, anchored bool) (int, int) {
	if at < 0 || at > len(s.Runes) {
		return -1, 0
	}
	if re.litSet == nil { // one string
		lit := re.lits[0]
		if s.IsASCII {
			if re.litASCII == "" { // a non-ASCII rune cannot occur in an all-ASCII subject
				return -1, 0
			}
			if anchored {
				if strings.HasPrefix(s.ASCII[at:], re.litASCII) {
					return at, len(lit)
				}
				return -1, 0
			}
			// One byte (`/,/` in a split, `/a/g` in a replace: a search per match) goes straight to the
			// vectorized byte search; the word filter only pays for a longer literal.
			if len(re.litASCII) == 1 {
				if k := s.indexByte(s.ASCII, at, re.litASCII[0]); k >= 0 {
					return k, 1
				}
				return -1, 0
			}
			if k := s.indexBlocks(s.ASCII, at, len(re.litASCII), re.indexLit); k >= 0 {
				return k, len(lit)
			}
			return -1, 0
		}
		text := s.Runes
		last := len(text) - len(lit)
		if anchored {
			if at <= last && runesHavePrefix(text[at:], lit) {
				return at, len(lit)
			}
			return -1, 0
		}
		for k := at; k <= last; {
			for w := min(last+1, k+scanBlock); k < w; k++ {
				if text[k] == lit[0] && runesHavePrefix(text[k:], lit) {
					return k, len(lit)
				}
			}
			if k <= last && s.poll() {
				return -1, 0
			}
		}
		return -1, 0
	}
	k := at
	if !anchored {
		if k = re.litSet.index(s, at); k < 0 {
			return -1, 0
		}
	}
	text := s.Runes[k:]
	for _, lit := range re.lits {
		if len(text) >= len(lit) && runesHavePrefix(text, lit) {
			return k, len(lit)
		}
	}
	return -1, 0 // anchored, and no alternative occurs at `at`
}

// indexLit is indexASCII of re's one ASCII literal.
func (re *Regexp) indexLit(t string, i int) int { return indexASCII(t, re.litASCII, i) }

// IsLiteralSet reports whether re is a pure-literal pattern (a fixed case-sensitive string or an
// alternation of such strings), which ContainsASCII answers.
func (re *Regexp) IsLiteralSet() bool { return re.lits != nil }

// Simple is re's byte-scan form (syntax.Simple) for an all-ASCII subject, or nil.
func (re *Regexp) Simple() *syntax.Simple { return re.simple }

// ContainsASCII reports, for a pure-literal pattern (re.lits), whether one of its strings occurs in
// the all-ASCII string s -- an unanchored search's whole answer for such a pattern, with no Subject
// decoding. ok false when re is not such a pattern. It polls interrupt as a search does, and fails
// with ErrInterrupted once it is raised.
func (re *Regexp) ContainsASCII(s string, interrupt *uint32) (found, ok bool, err error) {
	if re.lits == nil {
		return false, false, nil
	}
	sub := Subject{ASCII: s, IsASCII: true, Interrupt: interrupt}
	var k int
	switch {
	case re.litSet != nil:
		k = re.litSet.index(&sub, 0) // the ASCII scans verify each candidate in full
	case re.litASCII == "": // a non-ASCII rune cannot occur in an all-ASCII subject
		return false, true, nil
	case len(re.litASCII) == 1:
		k = sub.indexByte(s, 0, re.litASCII[0])
	default:
		k = sub.indexBlocks(s, 0, len(re.litASCII), re.indexLit)
	}
	return k >= 0, true, sub.done(nil)
}

// litMatch is runSubject for a pure-literal pattern: quickHit (quick) or a Match with group 0 only.
func (re *Regexp) litMatch(quick bool, textstart int, s *Subject, anchored bool) (*Match, error) {
	k, n := re.litFind(s, textstart, anchored)
	if k < 0 {
		return nil, s.done(nil)
	}
	if quick {
		return quickHit, nil
	}
	m := newMatch(re, 1, s.Runes, textstart)
	m.matches[0][0], m.matches[0][1] = k, n
	m.matchcount[0] = 1
	m.tidy(k + n)
	return m, nil
}

// GroupCount is the number of capture groups a match of re carries, group 0 included (what
// Match.GroupCount reports for every match of re).
func (re *Regexp) GroupCount() int { return re.capsize }

// NamedGroups reports whether the pattern declares a capture group whose name is not its number.
func (re *Regexp) NamedGroups() bool { return re.namedGroups }

// FindGroupSpans is FindSubject for a caller that needs each group's extent and nothing else: dst
// (reused, appended from empty) gets, for i in [0, GroupCount), the pair (start, length) in runes of
// what GroupByNumber(i) of FindSubject's Match would report as its value -- its last capture -- or
// (-1, 0) for a group that did not participate. nil when there is no match. No Match and no Group
// objects are built: the runner's match buffers are read in place, after the same capture fix-up
// Match.tidy applies, and kept for the next search.
func (re *Regexp) FindGroupSpans(s *Subject, startAt int, anchored bool, dst []int) ([]int, error) {
	dst = dst[:0]
	if re.lits != nil { // no groups but group 0
		k, n := re.litFind(s, startAt, anchored)
		if k < 0 {
			return nil, s.done(nil)
		}
		return append(dst, k, n), nil
	}
	runner := re.getRunner()
	dst, err := runner.findGroupSpans(s, startAt, anchored, dst)
	re.putRunner(runner)
	return dst, err
}

// findGroupSpans is FindGroupSpans on runner r (re.lits == nil); dst is already empty.
func (r *runner) findGroupSpans(s *Subject, startAt int, anchored bool, dst []int) ([]int, error) {
	if found, ok := r.tagged(s, startAt, anchored); ok {
		if err := s.done(nil); !found || err != nil {
			return nil, err
		}
		res := r.tagRes()
		for g := 0; g+1 < len(res); g += 2 {
			if st, en := res[g], res[g+1]; st >= 0 && en >= 0 {
				dst = append(dst, st, en-st)
			} else {
				dst = append(dst, -1, 0)
			}
		}
		return dst, nil
	}
	r.spanOnly = true
	m, err := r.runSubject(false, startAt, s, anchored)
	r.spanOnly = false
	if m == nil || err != nil {
		return nil, err
	}
	rm := r.runmatch
	rm.compactCaptures()
	n := len(rm.matchcount)
	for i := 0; i < n; i++ {
		num := i
		if rm.sparseCaps != nil {
			if nn, ok := rm.sparseCaps[i]; ok {
				num = nn
			}
		}
		if num >= n {
			dst = append(dst, -1, 0)
			continue
		}
		c := rm.matchcount[num]
		if c == 0 {
			dst = append(dst, -1, 0)
			continue
		}
		dst = append(dst, rm.matches[num][(c-1)*2], rm.matches[num][c*2-1])
	}
	return dst, nil
}

// Owned is a matcher state for one Regexp that a SINGLE-THREADED caller keeps for itself, so a
// search takes it with no atomic swap or lock (getRunner/putRunner cost two atomics per search,
// measured at ~7% of a short test()). Its methods are the Regexp's own of the same name and give
// identical results. Never use one Owned from two goroutines, and never start a search on it from
// inside another search on it (a matcher never calls out, so a caller that only searches from its
// own thread cannot).
type Owned struct {
	re *Regexp
	r  *runner
}

// Own returns a fresh Owned for re.
func (re *Regexp) Own() *Owned { return &Owned{re: re, r: &runner{re: re, code: re.code}} }

// release drops the runner's references to the subject, as putRunner does, so an idle Owned keeps
// no subject alive.
func (o *Owned) release() {
	o.r.runtext = nil
	if o.r.runmatch != nil {
		o.r.runmatch.text = nil
	}
}

// MatchSubject is Regexp.MatchSubject.
func (o *Owned) MatchSubject(s *Subject, startAt int) (bool, error) {
	if o.re.lits != nil && startAt >= 0 {
		m, err := o.re.litMatch(true, startAt, s, false)
		return m != nil, err
	}
	m, err := o.r.runSubject(true, startAt, s, false)
	o.release()
	return m != nil, err
}

// FindSubject is Regexp.FindSubject.
func (o *Owned) FindSubject(s *Subject, startAt int, anchored bool) (*Match, error) {
	if o.re.lits != nil && startAt >= 0 {
		return o.re.litMatch(false, startAt, s, anchored)
	}
	m, err := o.r.runSubject(false, startAt, s, anchored)
	o.release()
	return m, err
}

// FindSpan is Regexp.FindSpan.
func (o *Owned) FindSpan(s *Subject, startAt int, anchored bool) (start, length int, err error) {
	if o.re.lits != nil {
		k, n := o.re.litFind(s, startAt, anchored)
		return k, n, s.done(nil)
	}
	start, length, err = o.r.findSpan(s, startAt, anchored)
	o.release()
	return start, length, err
}

// FindGroupSpans is Regexp.FindGroupSpans.
func (o *Owned) FindGroupSpans(s *Subject, startAt int, anchored bool, dst []int) ([]int, error) {
	if o.re.lits != nil {
		return o.re.FindGroupSpans(s, startAt, anchored, dst)
	}
	dst, err := o.r.findGroupSpans(s, startAt, anchored, dst[:0])
	o.release()
	return dst, err
}
