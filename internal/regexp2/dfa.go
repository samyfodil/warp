package regexp2

import (
	"encoding/binary"

	"github.com/samyfodil/warp/internal/regexp2/syntax"
)

// A lazy DFA over syntax.NFA (after coregex's lazy DFA, github.com/coregx/coregex, MIT; see ATTRIB).
//
// It answers two questions in time linear in the subject, for a pattern in the regular subset:
//
//   - forward, unanchored, from p: does a match start at or after p, and where does the LEFTMOST-FIRST
//     one end? A state is an ORDERED list of NFA threads (priority order, which puts earlier starts
//     first); new starts are seeded at the lowest priority until the first match is seen, and a Match
//     reached in a closure drops every thread behind it. So the last recorded end belongs to the
//     highest-priority matching thread, whose start is the leftmost position any match starts at.
//   - reverse, anchored at that end e: what is the smallest s >= p with [s, e) a match? Every thread
//     survives (longest). Since a match starts at s_min and ends at e, and no match starts before
//     s_min, the answer is s_min.
//
// The backtracker then runs once, anchored at s_min, and every observable result -- captures, their
// reset per iteration, the match end, lastIndex -- is its own.
//
// Assertions are resolved at transition time, when both neighbouring characters are known: a state
// records the class of the character before it, the transition symbol is the class of the character
// after, and a closure evaluates ^ $ \b \B from those two. Class 0 is "no character" (either end of the
// subject). A state's flags also record whether the closure that produced it reached Match, i.e. a match
// ends at the position the state was entered at (the classic one-character match delay).
//
// All of it is per-runner mutable cache, so a search takes no lock: a runner is owned by one match at a
// time (getRunner/putRunner).

const (
	dfaMatched   = 1 << 0 // a match has been seen: new starts are no longer seeded
	dfaMatchHere = 1 << 1 // the closure that entered this state reached Match

	dfaMaxStates  = 4096    // per direction, before the cache is flushed
	dfaMaxCells   = 1 << 19 // transition-table entries per direction (2 MiB), before the cache is flushed; the flat rows (searchFwd's view) count against a second such budget
	dfaMaxClasses = 2048    // distinct character classes before the DFA gives up for this runner
	dfaMaxFlushes = 8       // flushes (or class overflows) before the DFA gives up for this runner
)

type dstate struct {
	kernel []int32 // NFA pcs reached by the last character, in priority order (before closure)
	prev   uint16  // class of the character before this position
	flags  uint8
	dead   bool    // no thread left and none will be seeded: no further match can end
	idle   bool    // no thread yet and still seeding: nothing is in progress (a prefilter may skip)
	trans  []int32 // by class: next state, or -1 before it is computed
}

// classMap assigns each subject character a class: two characters share one exactly when every
// character predicate of the NFA, the line-terminator test and both word-character tests agree on them,
// so no transition and no assertion can tell them apart.
type classMap struct {
	nfa   *syntax.NFA
	ascii [128]uint16
	sigs  map[string]uint16
	info  []classInfo
	cache [512]struct {
		r  rune
		c  uint16
		ok bool
	}
	sig      []byte
	overflow bool
}

type classInfo struct {
	preds       []uint64 // bit i: Preds[i] holds
	lt, w, wci  bool     // line terminator; word char outside / inside an `i` scope
	notBoundary bool     // false only for class 0
}

func newClassMap(nfa *syntax.NFA) *classMap {
	cm := &classMap{nfa: nfa, sigs: map[string]uint16{}}
	cm.info = append(cm.info, classInfo{preds: make([]uint64, (len(nfa.Preds)+63)/64)}) // class 0: no character
	for r := rune(0); r < 128; r++ {
		cm.ascii[r] = cm.compute(r)
	}
	return cm
}

func (cm *classMap) class(r rune) uint16 {
	if uint32(r) < 128 {
		return cm.ascii[r]
	}
	slot := &cm.cache[uint32(r)%uint32(len(cm.cache))]
	if slot.ok && slot.r == r {
		return slot.c
	}
	c := cm.compute(r)
	slot.r, slot.c, slot.ok = r, c, true
	return c
}

func (cm *classMap) compute(r rune) uint16 {
	n := len(cm.nfa.Preds)
	words := (n + 63) / 64
	bits := make([]uint64, words)
	for i := range cm.nfa.Preds {
		if cm.nfa.Preds[i].Holds(cm.nfa.Mode, r) {
			bits[i/64] |= 1 << (i % 64)
		}
	}
	ci := classInfo{
		preds:       bits,
		lt:          syntax.IsECMALineTerminator(r),
		w:           syntax.IsECMAWordCharMod(r, false, cm.nfa.Mode),
		wci:         syntax.IsECMAWordCharMod(r, true, cm.nfa.Mode),
		notBoundary: true,
	}
	cm.sig = cm.sig[:0]
	for _, b := range bits {
		cm.sig = binary.LittleEndian.AppendUint64(cm.sig, b)
	}
	var f byte
	if ci.lt {
		f |= 1
	}
	if ci.w {
		f |= 2
	}
	if ci.wci {
		f |= 4
	}
	cm.sig = append(cm.sig, f)
	if id, ok := cm.sigs[string(cm.sig)]; ok {
		return id
	}
	if len(cm.info) >= dfaMaxClasses {
		cm.overflow = true
		return 0
	}
	id := uint16(len(cm.info))
	cm.info = append(cm.info, ci)
	cm.sigs[string(cm.sig)] = id
	return id
}

func (cm *classMap) holds(pred int32, c uint16) bool {
	return cm.info[c].preds[pred/64]>>(pred%64)&1 != 0
}

// dfa is one direction's lazily built automaton.
type dfa struct {
	nfa     *syntax.NFA
	cm      *classMap
	entry   int32
	rev     bool // reads right to left: the state's class is the character AFTER the position
	seeding bool // unanchored: seed a new start at every position until the first match
	longest bool // keep every thread past a Match (reverse search)

	states []dstate
	index  map[string]int32
	// starts holds the initial state by the class of the neighbouring character, as state+1 (0: not
	// built yet). A slice, not a map: every search looks one up, and a skip re-derives it, so a hash
	// per lookup was a tenth of a short search.
	starts []int32

	// first[c] (c < 128): some match could start with c. Forward only; nil when a match can start
	// with no character at all. Built from the entry closure with every assertion taken as passable,
	// which can only add characters, so skipping a character outside it never skips a match start.
	first *[128]bool
	// firstBR is first as at most four byte ranges, for the word-at-a-time skip over an all-ASCII
	// subject (scan.go); nil when first is nil or needs more ranges.
	firstBR *byteRanges

	flushes int
	failed  bool
	cells   int // transition entries allocated since the last flush

	// The hot loops' view of the cache, so a step costs one dependent load: flat[s*stride+c] is the
	// cached successor of state s on class c (-1 until step computes it) for every class below stride
	// -- class 0 and the ASCII classes, which newClassMap assigns first; a class a non-ASCII character
	// adds later is past stride and goes through dstate.trans -- and sflag[s] is s's dfaMatchHere /
	// dead / idle bits (sf*).
	stride int
	flat   []int32
	sflag  []uint8

	visited []uint32
	gen     uint32
	stack   []int32
	list    []int32
	next    []int32
	key     []byte
}

func newDFA(nfa *syntax.NFA, cm *classMap, rev bool) *dfa {
	d := &dfa{nfa: nfa, cm: cm, rev: rev, seeding: !rev, longest: rev, visited: make([]uint32, len(nfa.Insts))}
	d.entry = nfa.Fwd
	if rev {
		d.entry = nfa.Rev
	}
	d.stride = len(cm.info)
	d.flush()
	if !rev {
		d.first = firstChars(nfa, cm)
		if d.first != nil {
			d.firstBR = newByteRanges(d.first)
		}
	}
	return d
}

func firstChars(nfa *syntax.NFA, cm *classMap) *[128]bool {
	var first [128]bool
	seen := make([]bool, len(nfa.Insts))
	stack := []int32{nfa.Fwd}
	for len(stack) > 0 {
		pc := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[pc] {
			continue
		}
		seen[pc] = true
		in := &nfa.Insts[pc]
		switch in.Op {
		case syntax.NMatch:
			return nil
		case syntax.NChar:
			for c := 0; c < 128; c++ {
				if cm.holds(in.Arg, cm.ascii[c]) {
					first[c] = true
				}
			}
		case syntax.NSplit:
			stack = append(stack, in.Out, in.Out1)
		case syntax.NNop, syntax.NAssert, syntax.NSave, syntax.NReset:
			stack = append(stack, in.Out)
		}
	}
	return &first
}

func (d *dfa) flush() {
	d.states = d.states[:0]
	d.index = map[string]int32{}
	clear(d.starts)
	d.cells = 0
	d.flat = d.flat[:0]
	d.sflag = d.sflag[:0]
}

// sflag bits.
const (
	sfMatch = 1 << iota // dfaMatchHere
	sfDead
	sfIdle
)

func (d *dfa) assert(kind int32, left, right uint16) bool { return d.cm.assert(kind, left, right) }

// assert evaluates assertion kind between a character of class left and one of class right (class 0:
// either end of the subject).
func (cm *classMap) assert(kind int32, left, right uint16) bool {
	switch kind {
	case syntax.AssertBol:
		return left == 0 || cm.info[left].lt
	case syntax.AssertEol:
		return right == 0 || cm.info[right].lt
	case syntax.AssertBegin:
		return left == 0
	case syntax.AssertEnd:
		return right == 0
	case syntax.AssertWordB, syntax.AssertNotWordB:
		b := cm.info[left].w != cm.info[right].w
		return b == (kind == syntax.AssertWordB)
	case syntax.AssertWordBCi, syntax.AssertNotWordBCi:
		b := cm.info[left].wci != cm.info[right].wci
		return b == (kind == syntax.AssertWordBCi)
	}
	return false
}

// closure adds the threads reachable from pc without consuming a character to d.list, in priority
// order, and reports whether Match was reached. Outside longest mode it stops at Match: everything the
// thread would have tried after it has lower priority than the match itself.
func (d *dfa) closure(pc int32, left, right uint16) bool {
	insts := d.nfa.Insts
	matched := false
	d.stack = append(d.stack[:0], pc)
	for len(d.stack) > 0 {
		pc := d.stack[len(d.stack)-1]
		d.stack = d.stack[:len(d.stack)-1]
		if d.visited[pc] == d.gen {
			continue
		}
		d.visited[pc] = d.gen
		in := &insts[pc]
		switch in.Op {
		case syntax.NMatch:
			if !d.longest {
				return true
			}
			matched = true
		case syntax.NChar:
			d.list = append(d.list, pc)
		case syntax.NSplit:
			d.stack = append(d.stack, in.Out1, in.Out)
		case syntax.NNop:
			d.stack = append(d.stack, in.Out)
		case syntax.NAssert:
			if d.assert(in.Arg, left, right) {
				d.stack = append(d.stack, in.Out)
			}
		}
	}
	return matched
}

// intern returns the state for (kernel, prev, flags), creating it; -1 when the cache is full.
func (d *dfa) intern(kernel []int32, prev uint16, flags uint8) int32 {
	d.key = binary.LittleEndian.AppendUint16(d.key[:0], prev)
	d.key = append(d.key, flags)
	for _, pc := range kernel {
		d.key = binary.LittleEndian.AppendUint32(d.key, uint32(pc))
	}
	if i, ok := d.index[string(d.key)]; ok {
		return i
	}
	if len(d.states) >= dfaMaxStates {
		return -1
	}
	st := dstate{kernel: append([]int32(nil), kernel...), prev: prev, flags: flags}
	st.dead = len(kernel) == 0 && (!d.seeding || flags&dfaMatched != 0)
	st.idle = len(kernel) == 0 && d.seeding && flags&dfaMatched == 0
	i := int32(len(d.states))
	d.states = append(d.states, st)
	d.index[string(d.key)] = i
	var sf uint8
	if flags&dfaMatchHere != 0 {
		sf |= sfMatch
	}
	if st.dead {
		sf |= sfDead
	}
	if st.idle {
		sf |= sfIdle
	}
	d.sflag = append(d.sflag, sf)
	for k := 0; k < d.stride; k++ {
		d.flat = append(d.flat, -1)
	}
	// The flat row counts against the same budget as the per-state transition slices, so the two
	// together stay under dfaMaxCells; past it the next step reports a full cache and flushes.
	d.cells += d.stride
	return i
}

func (d *dfa) start(prev uint16) int32 {
	if int(prev) < len(d.starts) && d.starts[prev] != 0 {
		return d.starts[prev] - 1
	}
	var s int32
	if d.seeding {
		s = d.intern(nil, prev, 0)
	} else {
		s = d.intern([]int32{d.entry}, prev, 0)
	}
	if s >= 0 {
		if int(prev) >= len(d.starts) {
			d.starts = append(d.starts, make([]int32, int(prev)+1-len(d.starts))...)
		}
		d.starts[prev] = s + 1
	}
	return s
}

// step is the transition from state si on class c; -1 when the cache is full.
func (d *dfa) step(si int32, c uint16) int32 {
	if t := d.states[si].trans; int(c) < len(t) && t[c] >= 0 {
		return t[c]
	}
	s := &d.states[si]
	left, right := s.prev, c
	if d.rev {
		left, right = c, s.prev
	}
	d.gen++
	if d.gen == 0 { // wrapped: stale marks could collide
		clear(d.visited)
		d.gen = 1
	}
	d.list = d.list[:0]
	matched := false
	for _, pc := range s.kernel {
		if d.closure(pc, left, right) {
			matched = true
			if !d.longest {
				break
			}
		}
	}
	if !(matched && !d.longest) && d.seeding && s.flags&dfaMatched == 0 {
		if d.closure(d.entry, left, right) {
			matched = true
		}
	}
	d.next = d.next[:0]
	if c != 0 {
		d.gen++
		if d.gen == 0 {
			clear(d.visited)
			d.gen = 1
		}
		for _, pc := range d.list {
			in := &d.nfa.Insts[pc]
			if d.cm.holds(in.Arg, c) && d.visited[in.Out] != d.gen {
				d.visited[in.Out] = d.gen
				d.next = append(d.next, in.Out)
			}
		}
	}
	flags := s.flags &^ dfaMatchHere
	if matched {
		flags |= dfaMatchHere
		if d.seeding {
			flags |= dfaMatched
		}
	}
	t := d.intern(d.next, c, flags)
	if t < 0 {
		return -1
	}
	s = &d.states[si] // intern may have grown the slice
	if int(c) >= len(s.trans) {
		n := len(d.cm.info)
		if n <= int(c) {
			n = int(c) + 1
		}
		if d.cells += n - len(s.trans); d.cells > 2*dfaMaxCells {
			return -1
		}
		grown := make([]int32, n)
		copy(grown, s.trans)
		for i := len(s.trans); i < n; i++ {
			grown[i] = -1
		}
		s.trans = grown
	}
	s.trans[c] = t
	if int(c) < d.stride {
		d.flat[int(si)*d.stride+int(c)] = t
	}
	return t
}

// giveUp records a cache overflow; a DFA that keeps overflowing stops being used.
func (d *dfa) giveUp() {
	d.flush()
	d.flushes++
	if d.flushes >= dfaMaxFlushes {
		d.failed = true
	}
}

func (d *dfa) classAt(text []rune, i int) uint16 {
	if i < 0 || i >= len(text) {
		return 0
	}
	return d.cm.class(text[i])
}

// searchFwd scans text from p. It returns the end of the leftmost-first match starting at or after p
// (-1: none), or, with earliest, the first position at which ANY match ends. ok is false when the
// cache overflowed and the caller must fall back to the backtracker. pf, when not nil, is only ever
// consulted in an idle state, where it may skip positions at which no match can start. It polls sub
// every scanBlock positions, and returns -1 once sub stopped.
func (d *dfa) searchFwd(sub *Subject, p int, earliest bool, pf *prefilter) (end int, ok bool) {
	s := d.start(d.classAt(sub.Runes, p-1))
	end = -1
	if s < 0 || d.cm.overflow {
		d.giveUp()
		return -1, false
	}
	// fwdRun takes every transition it can; this loop takes the one it stops at, into a state that
	// wants more than a step: an idle one a skip may leave, a dead one, a match the caller wants now.
	stop := uint8(sfDead)
	if d.first != nil || pf != nil {
		stop |= sfIdle
	}
	if earliest {
		stop |= sfMatch
	}
	// text is the subject up to where the next poll is due.
	text := sub.block(p)
	i := p
	for {
		if d.sflag[s]&sfIdle != 0 {
			if d.first != nil && i < len(text) {
				j := i
				if sub.IsASCII && d.firstBR != nil {
					j = d.firstBR.index(sub.ASCII[:len(text)], i)
				} else {
					for j < len(text) && uint32(text[j]) < 128 && !d.first[text[j]] {
						j++
					}
				}
				if j > i {
					i = j
					if s = d.start(d.classAt(sub.Runes, i-1)); s < 0 || d.cm.overflow {
						d.giveUp()
						return -1, false
					}
				}
			}
			if pf != nil && d.sflag[s]&sfIdle != 0 {
				j := pf.next(sub, i)
				if j < 0 {
					return -1, true
				}
				if j > i {
					i = j
					if s = d.start(d.classAt(sub.Runes, i-1)); s < 0 || d.cm.overflow {
						d.giveUp()
						return -1, false
					}
				}
			}
		}
		i, s, end = d.fwdRun(text, i, s, stop, end)
		if i >= len(text) && i < len(sub.Runes) {
			if sub.poll() {
				return -1, true
			}
			text = sub.block(i)
			continue
		}
		var c uint16
		if i < len(text) {
			if r := text[i]; uint32(r) < 128 {
				c = d.cm.ascii[r]
			} else if c = d.cm.class(r); d.cm.overflow {
				d.giveUp()
				return -1, false
			}
		}
		t := int32(-1)
		if int(c) < d.stride {
			t = d.flat[int(s)*d.stride+int(c)]
		}
		if t < 0 {
			if t = d.step(s, c); t < 0 || d.cm.overflow {
				d.giveUp()
				return -1, false
			}
		}
		s = t
		f := d.sflag[s]
		if f&sfMatch != 0 {
			end = i
			if earliest {
				return end, true
			}
		}
		if i >= len(sub.Runes) || f&sfDead != 0 {
			return end, true
		}
		i++
	}
}

// fwdRun takes the cached transitions on the ASCII characters of text from i in state s, for as long
// as none leads to a state with a flag in stop, setting end to the position of each that leads to a
// match. It returns where it stopped, at the end of text or at the character whose transition the
// caller takes, the state it stopped in, and end. It calls nothing, so that its loop keeps all it
// needs in registers.
func (d *dfa) fwdRun(text []rune, i int, s int32, stop uint8, end int) (int, int32, int) {
	flat, sflag, stride, ascii := d.flat, d.sflag, d.stride, &d.cm.ascii
	for ; i < len(text); i++ {
		r := text[i]
		if uint32(r) >= 128 {
			break
		}
		c := int(ascii[r])
		if c >= stride {
			break
		}
		t := flat[int(s)*stride+c]
		if t < 0 {
			break
		}
		f := sflag[t]
		if f&stop != 0 {
			break
		}
		if f&sfMatch != 0 {
			end = i
		}
		s = t
	}
	return i, s, end
}

// searchRev scans sub's runes leftwards from e, anchored there, and returns the smallest s >= p such
// that [s, e) is a match (-1: none, also once sub stopped).
func (d *dfa) searchRev(sub *Subject, e, p int) (start int, ok bool) {
	text := sub.Runes
	s := d.start(d.classAt(text, e))
	start = -1
	lo := max(p, e-scanBlock)
	for j := e; ; j-- {
		if s < 0 || d.cm.overflow {
			d.giveUp()
			return -1, false
		}
		var c uint16
		if j-1 >= 0 && j-1 < len(text) {
			if r := text[j-1]; uint32(r) < 128 {
				c = d.cm.ascii[r]
			} else {
				c = d.cm.class(r)
			}
		}
		t := int32(-1)
		if int(c) < d.stride {
			t = d.flat[int(s)*d.stride+int(c)]
		}
		if t < 0 {
			if t = d.step(s, c); t < 0 {
				d.giveUp()
				return -1, false
			}
		}
		s = t
		f := d.sflag[s]
		if f&sfMatch != 0 {
			start = j
		}
		if j <= lo || f&sfDead != 0 {
			if j <= p || f&sfDead != 0 {
				return start, !d.cm.overflow
			}
			if sub.poll() {
				return -1, true
			}
			lo = max(p, j-scanBlock)
		}
	}
}
