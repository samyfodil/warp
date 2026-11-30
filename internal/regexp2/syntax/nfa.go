package syntax

import "math"

// A Thompson NFA for the REGULAR subset of an ECMAScript pattern: characters, classes, concatenation,
// alternation, greedy and lazy quantifiers, capture and non-capture groups, and the zero-width
// assertions ^ $ \b \B. It exists to drive the lazy DFA in the parent package, which answers "is there
// a match at or after p, and where does the leftmost one start" in time linear in the subject; the
// backtracker then runs once, anchored at that start, and produces every observable result itself.
//
// So the NFA never has to reproduce JS capture semantics (group reset per iteration, the RepeatMatcher
// empty-iteration check) -- only the SET of (start, end) positions a match can span, which those rules
// do not change: dropping an iteration that consumed nothing from a match path leaves every position
// on it where it was. What it does have to reproduce exactly is which subject characters each atom
// accepts, so every character test here is the runner's own: the operand compared with the subject
// character after Canonicalize when the node is case-insensitive (runner.forwardcharnext), CharSet.CharIn
// for a class, IsECMALineTerminator for ^ $ under `m`, and IsECMAWordCharMod for \b \B.
//
// Anything outside the subset -- backreferences, lookaround, atomic groups, balancing groups, .NET
// anchors, right-to-left nodes, a non-ECMAScript pattern -- makes CompileNFA report !ok, and the
// pattern keeps running on the backtracker alone.
//
// Design after coregex (github.com/coregx/coregex, MIT), which picks a lazy DFA over a Thompson NFA
// for patterns in the RE2 subset; see internal/regexp2/ATTRIB.

// NOp is an NFA instruction opcode.
type NOp uint8

const (
	NFail   NOp = iota // no way forward
	NMatch             // the whole pattern matched here
	NChar              // consume one character accepted by Preds[Arg], then Out
	NSplit             // try Out, then Out1 (Out has priority)
	NNop               // continue at Out
	NAssert            // continue at Out when assertion Arg holds between the two neighbouring characters
	NSave              // capture NFA only: record the current position in register Arg, then Out
	NReset             // capture NFA only: unset the registers of groups Arg..Out1 (inclusive), then Out
)

// Assertion kinds (NAssert's Arg).
const (
	AssertBol        = iota // ^ under m: at the start, or after a line terminator
	AssertEol               // $ under m: at the end, or before a line terminator
	AssertBegin             // ^ without m: at the start of the subject
	AssertEnd               // $ without m: at the end of the subject
	AssertWordB             // \b
	AssertNotWordB          // \B
	AssertWordBCi           // \b inside an `i` scope (unicode adds U+017F and U+212A to the word set)
	AssertNotWordBCi        // \B inside an `i` scope
)

// NInst is one NFA instruction.
type NInst struct {
	Op   NOp
	Arg  int32
	Out  int32
	Out1 int32
}

// CharPred is one character test, exactly as the runner performs it for a One/Notone/Set opcode.
type CharPred struct {
	Kind uint8 // PredOne, PredNotOne, PredSet
	Ci   bool  // compare the subject character after Canonicalize
	Ch   rune
	Set  *CharSet
}

// CharPred kinds.
const (
	PredOne = iota
	PredNotOne
	PredSet
)

// Holds reports whether subject character c passes the test.
func (p *CharPred) Holds(mode CaseMode, c rune) bool {
	if p.Ci {
		c = mode.Canonicalize(c)
	}
	switch p.Kind {
	case PredOne:
		return c == p.Ch
	case PredNotOne:
		return c != p.Ch
	}
	return p.Set.CharIn(c)
}

// NFA is a compiled regular pattern. Fwd reads the subject left to right; Rev is the same language
// read right to left (for finding where a match that ends at a known position begins). Both share Preds.
type NFA struct {
	Insts    []NInst
	Fwd, Rev int32 // entry points
	Preds    []CharPred
	Mode     CaseMode
	// Nullable: the pattern can match the empty string at some position (so no character is required
	// to start a match, and a first-character prefilter does not apply).
	Nullable bool
	// NullableLoop: some quantified group can match empty. Only there does the JS RepeatMatcher (which
	// rejects an empty optional iteration) prefer a different path than plain leftmost-first priority,
	// so only there may this NFA's leftmost-first END differ from the backtracker's; the match START
	// the DFA derives does not depend on it.
	NullableLoop bool
}

// nfaMaxInsts bounds an NFA: counted repetition copies its body, so /(?:x{50}){50}/ would otherwise
// expand into thousands of states. Past this the pattern stays on the backtracker.
const nfaMaxInsts = 20000

type nfaBuilder struct {
	nfa      *NFA
	preds    map[CharPred]int32
	fail     int32
	tooLarge bool
	caps     bool // CompileCaptureNFA: emit NSave / NReset
}

// CompileNFA builds the NFA for tree, or reports !ok when the pattern is outside the regular subset.
func CompileNFA(tree *RegexTree) (*NFA, bool) {
	if tree.options&ECMAScript == 0 || tree.options&RightToLeft != 0 || !regularNode(tree.root) {
		return nil, false
	}
	b := &nfaBuilder{nfa: &NFA{Mode: CaseModeFor(tree.options)}, preds: map[CharPred]int32{}}
	b.fail = b.add(NInst{Op: NFail})
	match := b.add(NInst{Op: NMatch})
	b.nfa.Fwd = b.node(tree.root, match, false)
	b.nfa.Rev = b.node(tree.root, match, true)
	if b.tooLarge {
		return nil, false
	}
	b.nfa.Nullable = nullable(tree.root)
	b.nfa.NullableLoop = hasNullableLoop(tree.root)
	return b.nfa, true
}

// CompileCaptureNFA builds the forward NFA of tree WITH its captures, for the tagged DFA in the parent
// package (docs/47): a capture group g records where it starts and ends in registers 2g and 2g+1 (NSave;
// the whole pattern is group 0), and every iteration of a quantified group that holds captures begins by
// unsetting them (NReset) -- ECMAScript RepeatMatcher steps 3-4, at exactly the place the writer emits
// Resetcaps for the backtracker. Rev is not built. groups is the number of capture groups, group 0
// included. !ok outside CompileNFA's subset, and also for:
//
//   - a quantified group that can match empty (NullableLoop): there the RepeatMatcher's empty check
//     can make backtracking prefer a path plain leftmost-first priority would not;
//   - a sparse or duplicated capture numbering (named groups numbered out of source order, ES2025
//     duplicate names): a group's registers are then not simply 2g, 2g+1.
func CompileCaptureNFA(tree *RegexTree) (nfa *NFA, groups int, ok bool) {
	if tree.options&ECMAScript == 0 || tree.options&RightToLeft != 0 || !regularNode(tree.root) {
		return nil, 0, false
	}
	if dense := tree.capnumlist == nil || tree.captop == len(tree.capnumlist); !dense || len(tree.DupSlots) != 0 || hasNullableLoop(tree.root) || tree.root.t != ntCapture || tree.root.m != 0 {
		return nil, 0, false
	}
	b := &nfaBuilder{nfa: &NFA{Mode: CaseModeFor(tree.options)}, preds: map[CharPred]int32{}, caps: true}
	b.fail = b.add(NInst{Op: NFail})
	match := b.add(NInst{Op: NMatch})
	b.nfa.Fwd = b.node(tree.root, match, false)
	b.nfa.Rev = -1
	if b.tooLarge {
		return nil, 0, false
	}
	b.nfa.Nullable = nullable(tree.root)
	return b.nfa, tree.captop, true
}

// capRange is the inclusive range of capture group numbers defined under n; ok false when none is.
// Group numbers follow source order, so the groups inside one atom are contiguous (the writer's
// bodyCapRange makes the same observation for Resetcaps).
func capRange(n *regexNode) (lo, hi int, ok bool) {
	if n.t == ntCapture {
		lo, hi, ok = n.m, n.m, true
	}
	for _, c := range n.children {
		if l, h, k := capRange(c); k {
			if !ok || l < lo {
				lo = l
			}
			if !ok || h > hi {
				hi = h
			}
			ok = true
		}
	}
	return lo, hi, ok
}

// regularNode reports whether every node under n is in the subset CompileNFA accepts.
func regularNode(n *regexNode) bool {
	if n.options&RightToLeft != 0 {
		return false
	}
	switch n.t {
	case ntOne, ntNotone, ntSet, ntMulti,
		ntOneloop, ntNotoneloop, ntSetloop, ntOnelazy, ntNotonelazy, ntSetlazy,
		ntEmpty, ntNothing, ntBol, ntEol, ntBeginning, ntEndZ, ntEnd,
		ntECMABoundary, ntNonECMABoundary:
		return true
	case ntConcatenate, ntAlternate, ntGroup, ntLoop, ntLazyloop:
	case ntCapture:
		if n.n != -1 { // a balancing group (?<a-b>...) is not regular
			return false
		}
	default: // ntRef, ntRequire, ntPrevent, ntGreedy, ntTestref, ntTestgroup, ntStart, ntBoundary, ...
		return false
	}
	for _, c := range n.children {
		if !regularNode(c) {
			return false
		}
	}
	return true
}

// nullable reports whether n can match without consuming a character (assertions are ignored, so this
// over-approximates, which is the safe direction for its one use: disabling a prefilter).
func nullable(n *regexNode) bool {
	switch n.t {
	case ntOne, ntNotone, ntSet, ntMulti:
		return false
	case ntOneloop, ntNotoneloop, ntSetloop, ntOnelazy, ntNotonelazy, ntSetlazy:
		return n.m == 0
	case ntNothing:
		return false
	case ntConcatenate:
		for _, c := range n.children {
			if !nullable(c) {
				return false
			}
		}
		return true
	case ntAlternate:
		for _, c := range n.children {
			if nullable(c) {
				return true
			}
		}
		return false
	case ntLoop, ntLazyloop:
		return n.m == 0 || nullable(n.children[0])
	case ntCapture, ntGroup:
		return nullable(n.children[0])
	}
	return true // empty and the assertions
}

func hasNullableLoop(n *regexNode) bool {
	if (n.t == ntLoop || n.t == ntLazyloop) && nullable(n.children[0]) {
		return true
	}
	for _, c := range n.children {
		if hasNullableLoop(c) {
			return true
		}
	}
	return false
}

func (b *nfaBuilder) add(in NInst) int32 {
	if len(b.nfa.Insts) >= nfaMaxInsts {
		b.tooLarge = true
		return b.fail
	}
	b.nfa.Insts = append(b.nfa.Insts, in)
	return int32(len(b.nfa.Insts) - 1)
}

func (b *nfaBuilder) pred(p CharPred) int32 {
	if p.Kind != PredSet { // a set is keyed by pointer; equal chars share one entry
		p.Set = nil
	}
	if i, ok := b.preds[p]; ok {
		return i
	}
	i := int32(len(b.nfa.Preds))
	b.nfa.Preds = append(b.nfa.Preds, p)
	b.preds[p] = i
	return i
}

func (b *nfaBuilder) char(p CharPred, next int32) int32 {
	return b.add(NInst{Op: NChar, Arg: b.pred(p), Out: next})
}

// node compiles n so that a successful traversal continues at next, and returns n's entry. rev
// compiles the right-to-left reading: a concatenation's children are entered last-first.
func (b *nfaBuilder) node(n *regexNode, next int32, rev bool) int32 {
	if b.tooLarge {
		return b.fail
	}
	ci := n.options&IgnoreCase != 0
	switch n.t {
	case ntEmpty:
		return next
	case ntNothing:
		return b.fail
	case ntOne:
		return b.char(CharPred{Kind: PredOne, Ci: ci, Ch: n.ch}, next)
	case ntNotone:
		return b.char(CharPred{Kind: PredNotOne, Ci: ci, Ch: n.ch}, next)
	case ntSet:
		return b.char(CharPred{Kind: PredSet, Ci: ci, Set: n.set}, next)
	case ntMulti:
		if rev {
			for _, ch := range n.str {
				next = b.char(CharPred{Kind: PredOne, Ci: ci, Ch: ch}, next)
			}
			return next
		}
		for i := len(n.str) - 1; i >= 0; i-- {
			next = b.char(CharPred{Kind: PredOne, Ci: ci, Ch: n.str[i]}, next)
		}
		return next
	case ntConcatenate:
		if rev {
			for _, c := range n.children {
				next = b.node(c, next, rev)
			}
			return next
		}
		for i := len(n.children) - 1; i >= 0; i-- {
			next = b.node(n.children[i], next, rev)
		}
		return next
	case ntAlternate:
		entry := b.node(n.children[len(n.children)-1], next, rev)
		for i := len(n.children) - 2; i >= 0; i-- {
			entry = b.add(NInst{Op: NSplit, Out: b.node(n.children[i], next, rev), Out1: entry})
		}
		return entry
	case ntCapture:
		if b.caps {
			end := b.add(NInst{Op: NSave, Arg: int32(2*n.m + 1), Out: next})
			body := b.node(n.children[0], end, rev)
			return b.add(NInst{Op: NSave, Arg: int32(2 * n.m), Out: body})
		}
		return b.node(n.children[0], next, rev)
	case ntGroup:
		return b.node(n.children[0], next, rev)
	case ntLoop, ntLazyloop:
		body := n.children[0]
		if lo, hi, ok := capRange(body); ok && b.caps {
			return b.repeat(func(nx int32) int32 {
				return b.add(NInst{Op: NReset, Arg: int32(lo), Out: b.node(body, nx, rev), Out1: int32(hi)})
			}, n.m, n.n, n.t == ntLazyloop, next)
		}
		return b.repeat(func(nx int32) int32 { return b.node(body, nx, rev) }, n.m, n.n, n.t == ntLazyloop, next)
	case ntOneloop, ntOnelazy:
		p := CharPred{Kind: PredOne, Ci: ci, Ch: n.ch}
		return b.repeat(func(nx int32) int32 { return b.char(p, nx) }, n.m, n.n, n.t == ntOnelazy, next)
	case ntNotoneloop, ntNotonelazy:
		p := CharPred{Kind: PredNotOne, Ci: ci, Ch: n.ch}
		return b.repeat(func(nx int32) int32 { return b.char(p, nx) }, n.m, n.n, n.t == ntNotonelazy, next)
	case ntSetloop, ntSetlazy:
		p := CharPred{Kind: PredSet, Ci: ci, Set: n.set}
		return b.repeat(func(nx int32) int32 { return b.char(p, nx) }, n.m, n.n, n.t == ntSetlazy, next)
	case ntBol:
		return b.add(NInst{Op: NAssert, Arg: AssertBol, Out: next})
	case ntEol:
		return b.add(NInst{Op: NAssert, Arg: AssertEol, Out: next})
	case ntBeginning:
		return b.add(NInst{Op: NAssert, Arg: AssertBegin, Out: next})
	case ntEndZ, ntEnd: // ECMAScript $ is "at the end" (runner: EndZ under ECMAScript, End)
		return b.add(NInst{Op: NAssert, Arg: AssertEnd, Out: next})
	case ntECMABoundary:
		if ci {
			return b.add(NInst{Op: NAssert, Arg: AssertWordBCi, Out: next})
		}
		return b.add(NInst{Op: NAssert, Arg: AssertWordB, Out: next})
	case ntNonECMABoundary:
		if ci {
			return b.add(NInst{Op: NAssert, Arg: AssertNotWordBCi, Out: next})
		}
		return b.add(NInst{Op: NAssert, Arg: AssertNotWordB, Out: next})
	}
	b.tooLarge = true // unreachable: regularNode vetted the tree
	return b.fail
}

// repeat compiles body{min,max} (max == MaxInt32: unbounded) continuing at next. Greedy prefers one
// more iteration, lazy one fewer, the same order the backtracker tries them in.
func (b *nfaBuilder) repeat(body func(next int32) int32, min, max int, lazy bool, next int32) int32 {
	split := func(iter, exit int32) NInst {
		if lazy {
			return NInst{Op: NSplit, Out: exit, Out1: iter}
		}
		return NInst{Op: NSplit, Out: iter, Out1: exit}
	}
	if min > nfaMaxInsts || (max != math.MaxInt32 && max > nfaMaxInsts) {
		b.tooLarge = true
		return b.fail
	}
	var entry int32
	if max == math.MaxInt32 {
		loop := b.add(NInst{Op: NSplit}) // patched below, once the body knows where to come back to
		if b.tooLarge {
			return b.fail
		}
		b.nfa.Insts[loop] = split(body(loop), next)
		entry = loop
	} else {
		// x{0,k} is (?:x(?:x(?:...)?)?)?: each optional iteration may stop and leave for next.
		entry = next
		for i := 0; i < max-min && !b.tooLarge; i++ {
			entry = b.add(split(body(entry), next))
		}
	}
	for i := 0; i < min && !b.tooLarge; i++ {
		entry = body(entry)
	}
	return entry
}
