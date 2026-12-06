package regexp2

import (
	"encoding/binary"

	"github.com/samyfodil/warp/internal/regexp2/syntax"
)

// The tagged DFA (docs/47): a leftmost-first search that learns the captures in the same forward pass
// that finds the match, so a capturing exec runs one pass over the subject instead of three (forward
// DFA, reverse DFA, anchored backtracker).
//
// It is the lazy DFA of dfa.go run over syntax.CompileCaptureNFA, with one addition: every thread of a
// state owns a register file (two per group: where it starts and where it ends, -1 unset), and every
// cached transition carries the program that maps the source state's register files onto the target's:
// which source thread each target thread continues (or a fresh seed), and the NSave / NReset operations
// on the closure path that took it there. When the closure reached NMatch, the transition also records
// which source thread matched and the operations on its path, and the search copies that register file
// out as the match so far -- a later match of a higher-priority thread replaces it, exactly as in the
// forward DFA. A transition that keeps every thread where it was with no operation (the steady state
// inside a loop) has no program at all, and costs what the plain DFA step costs.
//
// Exactness is the Pike VM's: threads are explored in priority order, a thread that reaches a pc
// another thread already reached at this position is dropped (same future, lower priority; with no
// backreference its captures cannot change what matches), and a match cuts every lower-priority thread.
// For the regular subset that is backtracking's leftmost-first result; the ECMAScript capture reset is
// NReset, and the one rule a Pike VM cannot express, the RepeatMatcher's empty-iteration check, cannot
// arise: CompileCaptureNFA refuses every pattern with a quantified group that can match empty.
//
// Anything the engine cannot finish -- a state with more than tdfaMaxThreads threads, a cache overflow
// -- makes the search report !ok, and the caller runs the existing pipeline, which gives the same answer.

const (
	tdfaMaxThreads = 32 // threads in one state; past it the search falls back (a give-up)
	tdfaMaxGroups  = 32 // capture groups, group 0 included; a pattern with more never uses the engine

	// A cached transition is the target's row offset in flat (state * stride) plus flags: tdfaProg, the
	// transition has a program (tdfa.fprog at the same index); tdfaStop, the target is dead or idle (the
	// scan loop's only other per-character question); tdfaDead, with tdfaStop, it is dead. -1: not
	// computed yet. Row offsets stay far below tdfaDead (dfaMaxStates x at most 129 ASCII classes).
	tdfaProg = 1 << 29
	tdfaStop = 1 << 28
	tdfaDead = 1 << 27
	tdfaRow  = tdfaDead - 1
)

// tdfaOn gates the engine; SetTaggedDFAForTest is its only writer.
var tdfaOn = true

// SetTaggedDFAForTest turns the tagged DFA on or off and returns the function that restores the
// previous setting. Tests use it to time or compare against the existing pipeline; not for concurrent
// use with searches.
func SetTaggedDFAForTest(on bool) (restore func()) {
	old := tdfaOn
	tdfaOn = on
	return func() { tdfaOn = old }
}

// ZZTaggedHook, when set, reports every search the tagged DFA was asked to run and whether it answered
// (false: the caller fell back). Probe seam, nil in production.
var ZZTaggedHook func(answered bool)

// tdop is one register operation: set register a to the current position, or unset registers a..b-1.
type tdop struct {
	reset bool
	a, b  int16
}

// tprog is a transition's register program.
type tprog struct {
	src     []int16 // per target thread: the source thread it continues, -1 a fresh seed
	opOff   []int32 // target thread m's operations are ops[opOff[m]:opOff[m+1]]
	ops     []tdop
	threads bool   // the target's register files must be rebuilt (false: they are the source's)
	inPlace bool   // every target thread is fresh or continues the source thread at its own index
	flatOps []tdop // inPlace: every target thread's operations on the whole register array (a fresh
	// thread's first unsets its registers), applied in one pass
	match    bool  // the closure reached NMatch: a match ends at this position
	matchSrc int16 // the thread that matched, -1 a fresh seed
	matchOps []tdop
	// set1 is the register a program that is exactly one in-place "register = position" (no
	// match, no reset, nothing else) writes, which fast applies itself; -1 otherwise.
	set1 int16
}

type tstate struct {
	kernel []int32
	prev   uint16
	flags  uint8
	trans  []int32 // classes >= stride: the cached transition (as in flat), -1 not computed
	progs  []*tprog
}

// tentry is a character instruction the closure reached: pc, the thread it came from and its path's
// operations (arena[a:b]).
type tentry struct {
	pc   int32
	src  int16
	a, b int32
}

type tframe struct {
	pc   int32
	nops int32
}

type tdfa struct {
	nfa     *syntax.NFA
	cm      *classMap
	w       int // registers per thread
	seeding bool

	states []tstate
	index  map[string]int32
	starts []int32

	first   *[128]bool
	firstBR *byteRanges

	flushes int
	failed  bool
	cells   int

	stride int
	flat   []int32
	fprog  []*tprog
	sflag  []uint8

	visited  []uint32
	gen      uint32
	stack    []tframe
	ops      []tdop
	arena    []tdop
	list     []tentry
	next     []int32
	key      []byte
	matchSrc int16
	matchOps []tdop

	ra, rb []int // the register files of the current state's threads, and the next state's
	res    []int // the registers of the match found so far
	found  bool  // res holds a match
}

func newTDFA(nfa *syntax.NFA, groups int, seeding bool) *tdfa {
	cm := newClassMap(nfa)
	d := &tdfa{nfa: nfa, cm: cm, w: 2 * groups, seeding: seeding, visited: make([]uint32, len(nfa.Insts))}
	d.stride = len(cm.info)
	d.ra = make([]int, tdfaMaxThreads*d.w)
	d.rb = make([]int, tdfaMaxThreads*d.w)
	d.res = make([]int, d.w)
	d.flush()
	if seeding {
		d.first = firstChars(nfa, cm)
		if d.first != nil {
			d.firstBR = newByteRanges(d.first)
		}
	}
	return d
}

func (d *tdfa) flush() {
	d.states = d.states[:0]
	d.index = map[string]int32{}
	clear(d.starts)
	d.cells = 0
	d.flat = d.flat[:0]
	d.fprog = d.fprog[:0]
	d.sflag = d.sflag[:0]
}

func (d *tdfa) giveUp() {
	d.flush()
	d.flushes++
	if d.flushes >= dfaMaxFlushes {
		d.failed = true
	}
}

func (d *tdfa) bump() {
	d.gen++
	if d.gen == 0 { // wrapped: stale marks could collide
		clear(d.visited)
		d.gen = 1
	}
}

func (d *tdfa) intern(kernel []int32, prev uint16, flags uint8) int32 {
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
	st := tstate{kernel: append([]int32(nil), kernel...), prev: prev, flags: flags}
	i := int32(len(d.states))
	d.states = append(d.states, st)
	d.index[string(d.key)] = i
	var sf uint8
	if flags&dfaMatchHere != 0 {
		sf |= sfMatch
	}
	if len(kernel) == 0 && (!d.seeding || flags&dfaMatched != 0) {
		sf |= sfDead
	}
	if len(kernel) == 0 && d.seeding && flags&dfaMatched == 0 {
		sf |= sfIdle
	}
	d.sflag = append(d.sflag, sf)
	for k := 0; k < d.stride; k++ {
		d.flat = append(d.flat, -1)
		d.fprog = append(d.fprog, nil)
	}
	d.cells += d.stride
	return i
}

func (d *tdfa) start(prev uint16) int32 {
	if int(prev) < len(d.starts) && d.starts[prev] != 0 {
		return d.starts[prev] - 1
	}
	var s int32
	if d.seeding {
		s = d.intern(nil, prev, 0)
	} else {
		s = d.intern([]int32{d.nfa.Fwd}, prev, 0)
	}
	if s >= 0 {
		if int(prev) >= len(d.starts) {
			d.starts = append(d.starts, make([]int32, int(prev)+1-len(d.starts))...)
		}
		d.starts[prev] = s + 1
	}
	return s
}

// closure explores, in priority order, everything thread src reaches from pc without consuming a
// character, appending each character instruction it reaches (with its path's operations) to d.list.
// It reports whether NMatch was reached, and then stops: everything after it has lower priority.
func (d *tdfa) closure(pc int32, src int16, left, right uint16) bool {
	insts := d.nfa.Insts
	d.ops = d.ops[:0]
	d.stack = append(d.stack[:0], tframe{pc: pc})
	for len(d.stack) > 0 {
		f := d.stack[len(d.stack)-1]
		d.stack = d.stack[:len(d.stack)-1]
		if d.visited[f.pc] == d.gen {
			continue
		}
		d.visited[f.pc] = d.gen
		d.ops = d.ops[:f.nops]
		in := &insts[f.pc]
		switch in.Op {
		case syntax.NMatch:
			d.matchSrc = src
			d.matchOps = append(d.matchOps[:0], d.ops...)
			return true
		case syntax.NChar:
			a := int32(len(d.arena))
			d.arena = append(d.arena, d.ops...)
			d.list = append(d.list, tentry{pc: f.pc, src: src, a: a, b: int32(len(d.arena))})
		case syntax.NSplit:
			d.stack = append(d.stack, tframe{in.Out1, f.nops}, tframe{in.Out, f.nops})
		case syntax.NNop:
			d.stack = append(d.stack, tframe{in.Out, f.nops})
		case syntax.NAssert:
			if d.cm.assert(in.Arg, left, right) {
				d.stack = append(d.stack, tframe{in.Out, f.nops})
			}
		case syntax.NSave:
			d.ops = append(d.ops, tdop{a: int16(in.Arg)})
			d.stack = append(d.stack, tframe{in.Out, int32(len(d.ops))})
		case syntax.NReset:
			d.ops = append(d.ops, tdop{reset: true, a: int16(2 * in.Arg), b: int16(2*in.Out1 + 2)})
			d.stack = append(d.stack, tframe{in.Out, int32(len(d.ops))})
		}
	}
	return false
}

// step computes (and caches) the transition from state si on class c (the encoded entry, see tdfaProg)
// and its program. -1: the cache is full, or the target would hold more than tdfaMaxThreads threads.
func (d *tdfa) step(si int32, c uint16) (int32, *tprog) {
	s := &d.states[si]
	left, right := s.prev, c
	d.bump()
	d.list, d.arena = d.list[:0], d.arena[:0]
	matched := false
	for k, pc := range s.kernel {
		if d.closure(pc, int16(k), left, right) {
			matched = true
			break
		}
	}
	if !matched && d.seeding && s.flags&dfaMatched == 0 && d.closure(d.nfa.Fwd, -1, left, right) {
		matched = true
	}
	p := &tprog{}
	d.next = d.next[:0]
	if c != 0 {
		d.bump()
		for _, e := range d.list {
			in := &d.nfa.Insts[e.pc]
			if d.cm.holds(in.Arg, c) && d.visited[in.Out] != d.gen {
				d.visited[in.Out] = d.gen
				d.next = append(d.next, in.Out)
				p.src = append(p.src, e.src)
				p.opOff = append(p.opOff, int32(len(p.ops)))
				p.ops = append(p.ops, d.arena[e.a:e.b]...)
			}
		}
	}
	if len(d.next) > tdfaMaxThreads {
		return -1, nil
	}
	p.opOff = append(p.opOff, int32(len(p.ops)))
	// The target's register files must be rebuilt unless every target thread continues the source
	// thread at its own index with no operation -- or there is no target thread at all.
	p.threads = len(p.ops) != 0 || len(d.next) != len(s.kernel)
	for m, src := range p.src {
		if int(src) != m {
			p.threads = true
		}
	}
	if len(d.next) == 0 {
		p.threads = false
	}
	p.inPlace = true
	for m, src := range p.src {
		if src >= 0 && int(src) != m {
			p.inPlace = false
		}
	}
	if p.threads && p.inPlace {
		w := int16(d.w)
		for m, src := range p.src {
			base := int16(m) * w
			if src < 0 {
				p.flatOps = append(p.flatOps, tdop{reset: true, a: base, b: base + w})
			}
			for _, op := range p.ops[p.opOff[m]:p.opOff[m+1]] {
				p.flatOps = append(p.flatOps, tdop{reset: op.reset, a: base + op.a, b: base + op.b})
			}
		}
	}
	if matched {
		p.match, p.matchSrc = true, d.matchSrc
		p.matchOps = append([]tdop(nil), d.matchOps...)
	}
	p.set1 = -1
	if p.threads && p.inPlace && !p.match && len(p.flatOps) == 1 && !p.flatOps[0].reset {
		p.set1 = p.flatOps[0].a
	}
	flags := s.flags &^ dfaMatchHere
	if matched {
		flags |= dfaMatchHere
		if d.seeding {
			flags |= dfaMatched
		}
	}
	t := d.intern(d.next, c, flags)
	if t < 0 || d.cells > 2*dfaMaxCells {
		return -1, nil
	}
	if d.sflag[t]&sfDead != 0 {
		t = t*int32(d.stride) | tdfaStop | tdfaDead
	} else if d.sflag[t]&sfIdle != 0 {
		t = t*int32(d.stride) | tdfaStop
	} else {
		t *= int32(d.stride)
	}
	if !p.threads && !p.match {
		p = nil
	} else {
		t |= tdfaProg
	}
	s = &d.states[si] // intern may have grown the slice
	if int(c) < d.stride {
		d.flat[int(si)*d.stride+int(c)] = t
		d.fprog[int(si)*d.stride+int(c)] = p
		return t, p
	}
	if int(c) >= len(s.trans) {
		n := len(d.cm.info)
		if n <= int(c) {
			n = int(c) + 1
		}
		if d.cells += n - len(s.trans); d.cells > 2*dfaMaxCells {
			return -1, nil
		}
		grown := make([]int32, n)
		copy(grown, s.trans)
		for i := len(s.trans); i < n; i++ {
			grown[i] = -1
		}
		s.trans = grown
		gp := make([]*tprog, n)
		copy(gp, s.progs)
		s.progs = gp
	}
	s.trans[c] = t
	s.progs[c] = p
	return t, p
}

// apply runs operations ops on register file r at position pos.
func apply(r []int, ops []tdop, pos int) {
	for _, op := range ops {
		if op.reset {
			for k := op.a; k < op.b; k++ {
				r[k] = -1
			}
		} else {
			r[op.a] = pos
		}
	}
}

// search is the leftmost-first search from p (only AT p when the automaton does not seed). found:
// d.res holds the match's registers. ok false: the engine gave up and the caller must search another
// way. pf, when not nil, is consulted only in an idle state, where it may skip positions at which no
// match can start (searchFwd's rule). It polls sub every scanBlock positions, and finds nothing once
// sub stopped.
func (d *tdfa) search(sub *Subject, p int, pf *prefilter) (found, ok bool) {
	all := sub.Runes
	cm := d.cm
	si := d.start(d.classAt(all, p-1))
	if si < 0 || cm.overflow {
		d.giveUp()
		return false, false
	}
	d.found = false
	if !d.seeding {
		for k := 0; k < d.w; k++ { // the one thread, entering at p: nothing captured yet
			d.ra[k] = -1
		}
	}
	i := p
	stride := d.stride
	if d.sflag[si]&sfIdle != 0 {
		if i, si = d.skip(sub, i, si, pf); si < 0 {
			return false, si == -1
		}
	}
	s := int(si) * stride // the current state's row offset in flat (state * stride)
	// text is the subject up to where the next poll is due; the scan stops at its end as at the
	// subject's, and goes on after a poll.
	text := all[:min(len(all), i+scanBlock)]
	for {
		// Every cached transition on an ASCII character runs in fast; it returns at a character it cannot
		// take (t < 0), or after a transition into a dead state or an idle stretch (t: that transition).
		var t int32
		i, s, t = d.fast(text, i, s)
		if t < 0 {
			// The character at i (non-ASCII, the end of the subject, or not cached yet), the long way.
			var c uint16
			if i < len(text) {
				if r := text[i]; uint32(r) < 128 {
					c = cm.ascii[r]
				} else if c = cm.class(r); cm.overflow {
					d.giveUp()
					return false, false
				}
			} else if i < len(all) {
				if sub.poll() {
					return false, true
				}
				text = all[:min(len(all), i+scanBlock)]
				continue
			}
			if int(c) < stride {
				t = d.flat[s+int(c)]
			} else if tr := d.states[s/stride].trans; int(c) < len(tr) {
				t = tr[c]
			}
			var pr *tprog
			if t < 0 {
				if t, pr = d.step(int32(s/stride), c); t < 0 || cm.overflow {
					d.giveUp()
					return false, false
				}
			} else if t&tdfaProg != 0 {
				if int(c) < stride {
					pr = d.fprog[s+int(c)]
				} else {
					pr = d.states[s/stride].progs[c]
				}
			}
			if pr != nil {
				d.run(pr, i)
			}
			s = int(t & tdfaRow)
			if i >= len(text) { // the end of the subject: the end of a block went round above
				return d.found, true
			}
			i++
			if t&tdfaStop == 0 {
				continue
			}
		}
		// t took the scan into a dead state, or into an idle one at a position the next character cannot
		// start a match from.
		if t&tdfaDead != 0 || i >= len(all) {
			if i >= len(all) && t&tdfaDead == 0 {
				continue // the end-of-subject transition still has to run
			}
			return d.found, true
		}
		if i, si = d.skip(sub, i, int32(s/stride), pf); si < 0 {
			if si == -1 {
				return d.found, true
			}
			return false, false
		}
		if i >= len(text) {
			if sub.poll() {
				return false, true
			}
			text = all[:min(len(all), i+scanBlock)]
		}
		s = int(si) * stride
	}
}

// fast runs the scan from position i in row s for as long as the next character is ASCII and its
// transition is cached, running each transition's program as it goes. It stops at a character it cannot
// take (returning t = -1, i and s at that character), and after a transition into a dead state or into
// an idle state whose next character cannot start a match (returning that transition, i past it and s
// the target). An idle state whose next character can start a match (the separator between two words)
// is just scanned on: it is the start state for that position.
func (d *tdfa) fast(text []rune, i, s int) (int, int, int32) {
	flat, fprog, ascii, first := d.flat, d.fprog, &d.cm.ascii, d.first
	for i < len(text) {
		r := text[i]
		if uint32(r) >= 128 {
			break
		}
		k := s + int(ascii[r])
		t := flat[k]
		if t < 0 {
			break
		}
		if t&(tdfaProg|tdfaStop) != 0 {
			if t&tdfaProg != 0 {
				if pr := fprog[k]; pr.set1 >= 0 {
					d.ra[pr.set1] = i // the common one-operation program, without the call
				} else {
					d.run(pr, i)
				}
			}
			if t&tdfaStop != 0 {
				i++
				if t&tdfaDead != 0 || i >= len(text) || first == nil || uint32(text[i]) >= 128 || !first[text[i]] {
					return i, int(t & tdfaRow), t
				}
			} else {
				i++
			}
			s = int(t & tdfaRow)
			continue
		}
		s = int(t)
		i++
	}
	return i, s, -1
}

// run executes program pr at position i: the match it records, then the target's register files.
func (d *tdfa) run(pr *tprog, i int) {
	w := d.w
	cur := d.ra
	if pr.match {
		res := d.res[:w]
		if pr.matchSrc >= 0 {
			src := cur[int(pr.matchSrc)*w:][:w]
			for k := range res {
				res[k] = src[k]
			}
		} else {
			for k := range res {
				res[k] = -1
			}
		}
		apply(res, pr.matchOps, i)
		d.found = true
	}
	if pr.threads && pr.inPlace {
		apply(cur, pr.flatOps, i)
	} else if pr.threads {
		nxt := d.rb
		for m, from := range pr.src {
			r := nxt[m*w:][:w]
			if from >= 0 {
				src := cur[int(from)*w:][:w]
				for k := range r {
					r[k] = src[k]
				}
			} else {
				for k := range r {
					r[k] = -1
				}
			}
			apply(r, pr.ops[pr.opOff[m]:pr.opOff[m+1]], i)
		}
		d.ra, d.rb = nxt, cur
	}
}

// skip moves an idle search (state si, no thread) from i to the next position where a match could
// start: the first-character set, then the prefilter. It returns the new position and state; state -1
// when no match can start at or after i (or sub stopped), -2 when the cache overflowed (the search
// gives up).
func (d *tdfa) skip(sub *Subject, i int, si int32, pf *prefilter) (int, int32) {
	text := sub.Runes
	n := len(text)
	if d.first != nil && i < n {
		j := i
		for {
			w := min(n, j+scanBlock)
			if sub.IsASCII && d.firstBR != nil {
				j = d.firstBR.index(sub.ASCII[:w], j)
			} else {
				for j < w && uint32(text[j]) < 128 && !d.first[text[j]] {
					j++
				}
			}
			if j < w || w == n {
				break
			}
			if sub.poll() {
				return i, -1
			}
		}
		if j > i {
			i = j
			if si = d.start(d.classAt(text, i-1)); si < 0 || d.cm.overflow {
				d.giveUp()
				return i, -2
			}
		}
	}
	if pf != nil && d.sflag[si]&sfIdle != 0 {
		j := pf.next(sub, i)
		if j < 0 {
			return i, -1
		}
		if j > i {
			i = j
			if si = d.start(d.classAt(text, i-1)); si < 0 || d.cm.overflow {
				d.giveUp()
				return i, -2
			}
		}
	}
	return i, si
}

func (d *tdfa) classAt(text []rune, i int) uint16 {
	if i < 0 || i >= len(text) {
		return 0
	}
	return d.cm.class(text[i])
}

// tagged runs the tagged DFA for a search from startAt (only at startAt when anchored). handled false:
// the engine does not apply or gave up, and the caller must search another way. Otherwise found reports
// a match, whose registers are r.tagRes() until the next search on r.
func (r *runner) tagged(s *Subject, startAt int, anchored bool) (found, handled bool) {
	fp := r.re.fast
	if !tdfaOn || fp == nil || fp.cnfa == nil || startAt < 0 || startAt > len(s.Runes) {
		return false, false
	}
	var pf *prefilter
	if !anchored {
		if fp.run != nil && s.IsASCII && leadingRunOn {
			var at int
			if found, handled, at = r.taggedRun(s, startAt); handled || at < 0 {
				if ZZTaggedHook != nil {
					ZZTaggedHook(handled)
				}
				return found, handled
			}
			startAt = at // no match starts before at: the plain search from there
		}
		pf = fp.pf
		if pf != nil && pf.required != nil && pf.required != pf.prefix && r.requiredAbsent(pf.required, s, startAt) {
			return false, true
		}
	}
	d := r.tagDFA(anchored)
	if d.failed {
		return false, false
	}
	found, ok := d.search(s, startAt, pf)
	if ZZTaggedHook != nil {
		ZZTaggedHook(ok)
	}
	if !ok {
		return false, false
	}
	r.tagLast = d
	return found, true
}

// tagDFA is the runner's tagged DFA for an unanchored (seeding) or an anchored search, built on first use.
func (r *runner) tagDFA(anchored bool) *tdfa {
	d := r.tag
	if anchored {
		d = r.tagA
	}
	if d == nil {
		fp := r.re.fast
		d = newTDFA(fp.cnfa, fp.groups, !anchored)
		if anchored {
			r.tagA = d
		} else {
			r.tag = d
		}
	}
	return d
}

// leadingTailOn gates taggedRun's tail search (SetLeadingTailForTest); off, the anchored search starts
// at the run's start and reads the run again.
var leadingTailOn = true

// SetLeadingTailForTest toggles the tail search.
func SetLeadingTailForTest(on bool) (restore func()) {
	old := leadingTailOn
	leadingTailOn = on
	return func() { leadingTailOn = old }
}

// leadingRunOn gates taggedRun (SetLeadingRunForTest).
var leadingRunOn = true

// SetLeadingRunForTest toggles the leading-run start (taggedRun); off, every unanchored tagged search
// seeds at every position.
func SetLeadingRunForTest(on bool) (restore func()) {
	old := leadingRunOn
	leadingRunOn = on
	return func() { leadingRunOn = old }
}

// ZZLeadingRunHook reports each taggedRun: whether its anchored attempt answered the search. Probe
// seam, nil in production.
var ZZLeadingRunHook func(answered bool)

// taggedRun is an unanchored tagged search from startAt for a pattern that begins with a class run
// and a literal (syntax.LeadingRun), over an all-ASCII subject. Every match starting at or before f,
// the first occurrence of the literal's first character at or after startAt, has its run end exactly
// at f (the run's class excludes that character, so the run can neither cross nor stop short of it,
// and the literal must start where the run stops). Whether such a match exists therefore depends on
// its start s only through "the run fits in [s, f)"; the leftmost match starting at or before f, if
// any, starts at the smallest such s -- the start of the run of class characters ending at f, cut to
// the run's maximum and to startAt -- and the anchored search there finds it, captures and all
// (the anchored tagged DFA is exact at a given start). So:
//
//   - no f: no match at all (handled, not found);
//   - the run before f too short, or the anchored search at s fails: no match starts at or before f,
//     and the caller continues with the plain search from f+1 (at = f+1);
//   - otherwise: the match (handled, found).
//
// One attempt only, then the plain search: a failed anchored attempt can scan far past f, so trying
// again at each later f could cost quadratic time. at < 0 when the anchored automaton gave up.
func (r *runner) taggedRun(s *Subject, startAt int) (found, handled bool, at int) {
	lr := r.re.fast.run
	t := s.ASCII
	f := s.indexByte(t, startAt, lr.Lit)
	if f < 0 {
		if ZZLeadingRunHook != nil {
			ZZLeadingRunHook(true)
		}
		return false, true, 0
	}
	lo := startAt
	if lr.Max >= 0 && f-lr.Max > lo {
		lo = f - lr.Max
	}
	st := f
	for st > lo {
		w := max(lo, st-scanBlock)
		for st > w && lr.In[t[st-1]] {
			st--
		}
		if st > w || st == lo {
			break
		}
		if s.poll() {
			return false, true, 0
		}
	}
	if f-st >= lr.Min {
		if lr.Tail != nil && leadingTailOn {
			// The run is fixed -- it is exactly [st, f), whatever its greediness, since the literal can
			// only start at f -- so the match from st is the run followed by the tail's match from f:
			// run the tail anchored at f (its start state sees the run's last character as the previous
			// one, as the whole pattern's would) and put the run back into the registers: group 0 starts
			// at st, and every group wrapping the run captured exactly [st, f).
			d := r.tagTail
			if d == nil {
				d = newTDFA(lr.Tail, r.re.fast.groups, false)
				r.tagTail = d
			}
			if d.failed {
				return false, false, -1
			}
			found, ok := d.search(s, f, nil)
			if !ok {
				return false, false, -1
			}
			if found {
				if ZZLeadingRunHook != nil {
					ZZLeadingRunHook(true)
				}
				d.res[0] = st
				for _, g := range lr.Groups {
					d.res[2*g], d.res[2*g+1] = st, f
				}
				r.tagLast = d
				return true, true, 0
			}
		} else {
			d := r.tagDFA(true)
			if d.failed {
				return false, false, -1
			}
			found, ok := d.search(s, st, nil)
			if !ok {
				return false, false, -1
			}
			if found {
				if ZZLeadingRunHook != nil {
					ZZLeadingRunHook(true)
				}
				r.tagLast = d
				return true, true, 0
			}
		}
	}
	if s.stopped {
		return false, true, 0
	}
	if ZZLeadingRunHook != nil {
		ZZLeadingRunHook(false)
	}
	return false, false, f + 1
}

// tagRes is the registers of the match the last tagged search found.
func (r *runner) tagRes() []int { return r.tagLast.res }
