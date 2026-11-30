package regexp2

// TestDFA is a pattern's complete forward DFA for ONE question -- does a match start at position 0
// or later in an all-ASCII subject? -- materialized for a code generator, which turns each state into
// a block of machine code (internal/compile's inline arm for `/re/.test(s)`).
//
// It is the lazy DFA searchFwd runs for MatchSubject (dfa.go, seeding mode), with every reachable
// state and transition over the 128 ASCII characters computed up front, so the generated code answers
// exactly what MatchSubject(s, 0) answers on such a subject:
//
//	state s at position i < len: read byte b, go to Next[s][b]; TestDFAMatch means a match ends at i
//	(searchFwd's dfaMatchHere, the earliest-mode return), TestDFADead that no match can follow;
//	state s at position len: the answer is AtEnd[s] (searchFwd's final step on "no character").
//
// Only an ANCHORED shape is materialized: every state the search can still need, other than the
// start, must have a thread in progress. A pattern a match can start in the MIDDLE of the subject (an
// idle seeding state that can still lead to a match) is refused -- the generated code would be a
// per-byte loop over the whole subject, which the Go matcher's word-at-a-time scans already beat.
// Leading `^` without the m flag is the common anchored shape: after the first character no new
// thread can pass the assertion, so every idle state left is dead.
type TestDFA struct {
	Next  [][128]int16 // per state: the successor per ASCII byte, or TestDFAMatch / TestDFADead
	AtEnd []bool       // per state: a match ends at the end of the subject
	// Start is the state at position 0 (index 0).
}

const (
	TestDFAMatch int16 = -1
	TestDFADead  int16 = -2
)

// JSLiteralTestDFA, set by the embedding JS engine (internal/js/runtime, at init), is the TestDFA for the
// regexp LITERAL /source/flags with at most maxStates states, or nil when the engine would reject the
// literal or the literal has no such DFA. The engine owns literal validation and compilation; the
// code generator (internal/compile) only asks. It must be a pure function of its arguments. It lives
// here because both sides import this package and the engine cannot import the code generator.
var JSLiteralTestDFA func(source, flags string, maxStates int) *TestDFA

// JSLiteralSet, set by the embedding JS engine (internal/js/runtime, at init) like JSLiteralTestDFA, is the
// regexp LITERAL /source/flags's alternatives as bytes (InlineLiterals) for a search a code generator
// emits inline, or nil when the engine would reject the literal or it is not such a set.
var JSLiteralSet func(source, flags string) [][]byte

// InlineLiterals is re's strings, in alternative order, when re matches exactly the case-sensitive
// strings of a pure literal set (re.lits) and every one is ASCII: then re matches at a position iff
// one of them occurs there, and whether re matches a subject at all is whether one occurs anywhere.
// nil otherwise.
func (re *Regexp) InlineLiterals() [][]byte {
	if re.lits == nil || re.RightToLeft() {
		return nil
	}
	out := make([][]byte, len(re.lits))
	for i, l := range re.lits {
		b := make([]byte, len(l))
		for k, r := range l {
			if r < 0 || r >= 0x80 {
				return nil
			}
			b[k] = byte(r)
		}
		out[i] = b
	}
	return out
}

// InlineTestDFA materializes re's TestDFA, or returns nil when re has no DFA (outside the regular
// subset, right-to-left), is not anchored in the sense above, or needs more than maxStates states.
func (re *Regexp) InlineTestDFA(maxStates int) *TestDFA {
	if re.fast == nil || re.fast.nfa == nil || re.RightToLeft() {
		return nil
	}
	cm := newClassMap(re.fast.nfa)
	d := newDFA(re.fast.nfa, cm, false)
	start := d.start(0)
	if start < 0 {
		return nil
	}
	// Distinct ASCII classes, so each state steps once per class rather than once per byte.
	var classes []uint16
	seenClass := map[uint16]bool{}
	for b := 0; b < 128; b++ {
		if c := cm.ascii[b]; !seenClass[c] {
			seenClass[c] = true
			classes = append(classes, c)
		}
	}
	const unseen = -3
	idx := map[int32]int{start: 0}
	order := []int32{start}
	var steps []map[uint16]int32
	var atEnd []bool
	// Explore every state a byte can reach (a matched or dead transition is a leaf, never entered).
	for k := 0; k < len(order); k++ {
		if len(order) > 4*maxStates { // live-state pruning comes later; bound the exploration too
			return nil
		}
		s := order[k]
		nx := map[uint16]int32{}
		for _, c := range classes {
			t := d.step(s, c)
			if t < 0 || cm.overflow {
				return nil
			}
			nx[c] = t
			if d.states[t].flags&dfaMatchHere != 0 || d.states[t].dead {
				continue
			}
			if _, ok := idx[t]; !ok {
				idx[t] = len(order)
				order = append(order, t)
			}
		}
		e := d.step(s, 0)
		if e < 0 || cm.overflow {
			return nil
		}
		steps = append(steps, nx)
		atEnd = append(atEnd, d.states[e].flags&dfaMatchHere != 0)
	}
	// live[k]: a match can still be reached from state k (at the end, or through some byte).
	n := len(order)
	live := make([]bool, n)
	for changed := true; changed; {
		changed = false
		for k := 0; k < n; k++ {
			if live[k] {
				continue
			}
			ok := atEnd[k]
			for _, t := range steps[k] {
				if ok {
					break
				}
				if d.states[t].flags&dfaMatchHere != 0 {
					ok = true
				} else if j, in := idx[t]; in && !d.states[t].dead && live[j] {
					ok = true
				}
			}
			if ok {
				live[k], changed = true, true
			}
		}
	}
	// Anchored: no live state but the start may be idle (a search that could begin a match anywhere).
	for k := 1; k < n; k++ {
		if live[k] && d.states[order[k]].idle {
			return nil
		}
	}
	// Renumber the live states (the start first, live or not) and build the tables.
	num := make([]int, n)
	for k := range num {
		num[k] = unseen
	}
	live[0] = true
	var keep []int
	for k := 0; k < n; k++ {
		if live[k] {
			num[k] = len(keep)
			keep = append(keep, k)
		}
	}
	if len(keep) > maxStates {
		return nil
	}
	td := &TestDFA{Next: make([][128]int16, len(keep)), AtEnd: make([]bool, len(keep))}
	for i, k := range keep {
		td.AtEnd[i] = atEnd[k]
		for b := 0; b < 128; b++ {
			t := steps[k][cm.ascii[b]]
			switch j, in := idx[t]; {
			case d.states[t].flags&dfaMatchHere != 0:
				td.Next[i][b] = TestDFAMatch
			case d.states[t].dead || !in || num[j] == unseen:
				td.Next[i][b] = TestDFADead
			default:
				td.Next[i][b] = int16(num[j])
			}
		}
	}
	return td
}

// Matches runs td over an all-ASCII subject: the reference semantics the generated code must have,
// and what the differential tests compare against MatchSubject.
func (td *TestDFA) Matches(s string) bool {
	st := 0
	for i := 0; i < len(s); i++ {
		switch t := td.Next[st][s[i]]; t {
		case TestDFAMatch:
			return true
		case TestDFADead:
			return false
		default:
			st = int(t)
		}
	}
	return td.AtEnd[st]
}
