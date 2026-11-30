package syntax

import "math"

// Literal extraction for the match prefilter (after coregex's literal extractor, github.com/coregx/coregex,
// MIT; see internal/regexp2/ATTRIB). From the parsed tree it derives a small set of literal strings L
// with one of two guarantees:
//
//	prefix:   every match of the pattern BEGINS with some l in L
//	required: every match of the pattern CONTAINS some l in L
//
// Either lets a search reject a subject that holds no l after the search position without running the
// matcher, and a prefix set also says where the next possible start is. Both are statements about the
// characters a match consumes, so they must be exact about which subject characters an atom accepts:
// only CASE-SENSITIVE atoms contribute (a case-insensitive atom accepts every character that
// Canonicalizes to its operand, which is not a literal), and a class contributes only when it is a
// plain enumerable handful of characters. Everything else is "unknown", which only ever weakens the
// result. Zero-width constructs (assertions, lookaround) consume nothing and so contribute the empty
// string; the contents of a lookaround never contribute. A set that would contain the empty string
// guarantees nothing and is dropped.

const (
	litMaxSet = 16 // literals in one set
	litMaxLen = 32 // runes in one literal (truncating a prefix or required literal keeps it sound)
)

// Literals is the prefilter a pattern admits; either set is nil when it guarantees nothing.
type Literals struct {
	Prefix   [][]rune // every match starts with an element
	Required [][]rune // every match contains an element
}

// litInfo describes one node. exact: the node matches exactly the strings in the set (nil = not a
// small finite language). prefix / req: nil = unknown.
type litInfo struct {
	exact, prefix, req [][]rune
}

// ExtractLiterals returns the prefilter literals of tree.
func ExtractLiterals(tree *RegexTree) Literals {
	if tree.options&ECMAScript == 0 || tree.options&RightToLeft != 0 {
		return Literals{}
	}
	li := litNode(tree.root)
	return Literals{Prefix: usable(li.prefix), Required: usable(better(li.prefix, li.req))}
}

// usable drops a set that cannot filter anything: empty, containing "", or too large.
func usable(s [][]rune) [][]rune {
	if len(s) == 0 || len(s) > litMaxSet {
		return nil
	}
	for _, l := range s {
		if len(l) == 0 {
			return nil
		}
	}
	return s
}

// better picks the more selective of two required sets: the one whose shortest literal is longer.
func better(a, b [][]rune) [][]rune {
	if usable(a) == nil {
		return b
	}
	if usable(b) == nil {
		return a
	}
	if minLen(b) > minLen(a) {
		return b
	}
	return a
}

func minLen(s [][]rune) int {
	m := -1
	for _, l := range s {
		if m < 0 || len(l) < m {
			m = len(l)
		}
	}
	return m
}

// cross is {x+y : x in a, y in b}, or nil when that grows past the bounds.
func cross(a, b [][]rune) [][]rune {
	if len(a)*len(b) > litMaxSet {
		return nil
	}
	out := make([][]rune, 0, len(a)*len(b))
	for _, x := range a {
		for _, y := range b {
			if len(x)+len(y) > litMaxLen {
				return nil
			}
			out = append(out, append(append(make([]rune, 0, len(x)+len(y)), x...), y...))
		}
	}
	return out
}

// truncated caps every literal at litMaxLen (sound for prefix and required sets, never for exact).
func truncated(s [][]rune) [][]rune {
	out := s
	for i, l := range s {
		if len(l) > litMaxLen {
			if &out[0] == &s[0] {
				out = append([][]rune(nil), s...)
			}
			out[i] = l[:litMaxLen]
		}
	}
	return out
}

func union(sets ...[][]rune) [][]rune {
	var out [][]rune
	for _, s := range sets {
		if s == nil {
			return nil
		}
		out = append(out, s...)
		if len(out) > litMaxSet {
			return nil
		}
	}
	return out
}

var emptyLit = [][]rune{{}}

func exactInfo(s [][]rune) litInfo { return litInfo{exact: s, prefix: s, req: s} }

// smallSet enumerates a plain class of at most four characters, or reports !ok.
func smallSet(c *CharSet) ([]rune, bool) {
	if c.op != opNone || c.negate || c.anything || len(c.categories) > 0 || c.sub != nil || len(c.strings) > 0 {
		return nil, false
	}
	var out []rune
	for _, r := range c.ranges {
		if r.last-r.first >= 4 || len(out)+int(r.last-r.first)+1 > 4 {
			return nil, false
		}
		for ch := r.first; ch <= r.last; ch++ {
			out = append(out, ch)
		}
	}
	return out, len(out) > 0
}

func litNode(n *regexNode) litInfo {
	ci := n.options&IgnoreCase != 0
	switch n.t {
	case ntOne:
		if ci {
			return litInfo{}
		}
		return exactInfo([][]rune{{n.ch}})
	case ntMulti:
		if ci {
			return litInfo{}
		}
		return exactInfo([][]rune{append([]rune(nil), n.str...)})
	case ntSet:
		if ci {
			return litInfo{}
		}
		chars, ok := smallSet(n.set)
		if !ok {
			return litInfo{}
		}
		s := make([][]rune, len(chars))
		for i, ch := range chars {
			s[i] = []rune{ch}
		}
		return exactInfo(s)
	case ntEmpty, ntBol, ntEol, ntBeginning, ntStart, ntEndZ, ntEnd, ntBoundary, ntNonboundary,
		ntECMABoundary, ntNonECMABoundary, ntRequire, ntPrevent:
		return exactInfo(emptyLit) // zero-width: consumes nothing
	case ntCapture, ntGroup, ntGreedy:
		// An atomic group narrows which paths are tried, never what a successful one consumed.
		return litNode(n.children[0])
	case ntOneloop, ntOnelazy, ntSetloop, ntSetlazy:
		if n.m == 0 {
			return litInfo{}
		}
		var one litInfo
		if n.t == ntOneloop || n.t == ntOnelazy {
			one = litNode(&regexNode{t: ntOne, ch: n.ch, options: n.options})
		} else {
			one = litNode(&regexNode{t: ntSet, set: n.set, options: n.options})
		}
		if one.exact == nil {
			return litInfo{}
		}
		if n.m == n.n && n.m <= litMaxLen { // x{k}: exactly k copies
			e := emptyLit
			for i := 0; i < n.m && e != nil; i++ {
				e = cross(e, one.exact)
			}
			if e != nil {
				return exactInfo(e)
			}
		}
		return litInfo{prefix: one.exact, req: one.exact}
	case ntLoop, ntLazyloop:
		if n.m == 0 {
			return litInfo{}
		}
		c := litNode(n.children[0])
		if n.m == 1 && n.n == 1 {
			return c
		}
		return litInfo{prefix: c.prefix, req: c.req}
	case ntAlternate:
		ex, pre, req := [][]rune{}, [][]rune{}, [][]rune{} // non-nil: union treats nil as "unknown"
		exOK, preOK, reqOK := true, true, true
		for _, ch := range n.children {
			c := litNode(ch)
			if exOK {
				if ex = union(ex, c.exact); ex == nil {
					exOK = false
				}
			}
			if preOK {
				if pre = union(pre, truncated(c.prefix)); pre == nil {
					preOK = false
				}
			}
			if reqOK {
				if req = union(req, truncated(c.req)); req == nil {
					reqOK = false
				}
			}
		}
		var li litInfo
		if exOK {
			li.exact = ex
		}
		if preOK {
			li.prefix = pre
		}
		if reqOK {
			li.req = req
		}
		return li
	case ntConcatenate:
		var li litInfo
		cur := emptyLit // the exact strings of the children consumed so far
		prefixDone := false
		for _, ch := range n.children {
			c := litNode(ch)
			li.req = better(li.req, truncated(c.req))
			if cur != nil && c.exact != nil {
				if next := cross(cur, c.exact); next != nil {
					cur = next
					li.req = better(li.req, cur)
					continue
				}
				// Too many or too long to stay exact: what is known so far is still a prefix.
				li.prefix, prefixDone = truncated(cur), true
				cur = nil
			} else {
				if cur != nil && !prefixDone {
					if c.prefix != nil {
						if p := cross(cur, truncated(c.prefix)); p != nil {
							li.prefix = p
						} else {
							li.prefix = truncated(cur)
						}
					} else {
						li.prefix = truncated(cur)
					}
					prefixDone = true
				}
				cur = nil
			}
		}
		if cur != nil {
			return litInfo{exact: cur, prefix: cur, req: better(li.req, cur)}
		}
		if !prefixDone {
			li.prefix = nil
		}
		return li
	}
	// Notone, the large classes, backreferences, conditionals: unknown.
	return litInfo{}
}

// PureLiterals reports whether the pattern is a fixed, case-sensitive, non-empty string -- `/,/`,
// `/foo/`, `/a(?:bc)/` -- or an alternation of such strings -- `/cat|dog|bird/` -- returning the
// strings in alternative order. Such a pattern matches at a start position exactly when one of the
// strings occurs there, and then (leftmost-first, the backtracker's order) as the FIRST alternative
// in source order that occurs there; so a search is a substring search. Any capture group other than
// the implicit group 0, any quantifier, class, assertion or empty alternative, and any
// case-insensitive or right-to-left atom refuses.
func PureLiterals(tree *RegexTree) ([][]rune, bool) {
	if tree.options&ECMAScript == 0 || tree.options&RightToLeft != 0 {
		return nil, false
	}
	root := tree.root
	if root == nil || root.t != ntCapture || root.m != 0 || len(root.children) != 1 || root.options&(IgnoreCase|RightToLeft) != 0 {
		return nil, false
	}
	n := root.children[0]
	for n.t == ntGroup && len(n.children) == 1 && n.options&(IgnoreCase|RightToLeft) == 0 {
		n = n.children[0]
	}
	alts := []*regexNode{n}
	if n.t == ntAlternate {
		if n.options&(IgnoreCase|RightToLeft) != 0 || len(n.children) == 0 {
			return nil, false
		}
		alts = n.children
	}
	out := make([][]rune, 0, len(alts))
	for _, a := range alts {
		var lit []rune
		if !pureLiteral(a, &lit) || len(lit) == 0 {
			return nil, false
		}
		out = append(out, lit)
	}
	return out, true
}

// pureLiteral appends n's text to out when n matches exactly one fixed case-sensitive string.
func pureLiteral(n *regexNode, out *[]rune) bool {
	if n.options&(IgnoreCase|RightToLeft) != 0 {
		return false
	}
	switch n.t {
	case ntOne:
		*out = append(*out, n.ch)
		return true
	case ntMulti:
		*out = append(*out, n.str...)
		return true
	case ntGroup:
		return len(n.children) == 1 && pureLiteral(n.children[0], out)
	case ntConcatenate:
		for _, c := range n.children {
			if !pureLiteral(c, out) {
				return false
			}
		}
		return true
	}
	return false
}

// LeadingRun describes a pattern that BEGINS with a run of one character class followed by a literal
// whose first character the class cannot match: `(\w+)@(\w+)\.com`, `[a-z]+:\/\/`, `\d{3}-\d{4}`,
// `[^=]+=`. A match of such a pattern starting at s consumes class characters up to the first
// occurrence f of the literal's first character at or after s (the run cannot step over it), so every
// match starting at or before f puts the literal at f -- and whether one exists depends on s only
// through "the run fits in [s, f)". A search can then find f with a byte search, walk the run back
// from f and try one anchored match there, instead of seeding a thread at every class character of
// the subject (regexp2's taggedRun).
type LeadingRun struct {
	In       [128]bool // the ASCII characters the run's class matches
	Min, Max int       // the run's repetition bounds; Max < 0: unbounded
	Lit      byte      // the literal's first character: ASCII, and not in the class
	Groups   []int     // the capture groups wrapping the run, which capture exactly the run
	// Tail is the capture NFA of the pattern after the run (the literal and everything after it),
	// with the pattern's own group numbers, or nil when it cannot be built (CompileCaptureNFA's
	// refusals). A search can then run it anchored at the literal instead of re-reading the run.
	Tail *NFA
}

// ExtractLeadingRun returns tree's LeadingRun, or nil when the pattern does not have that shape. The
// run is a single-character loop (greedy or lazy: inside one run the literal can only start at f, so
// both agree on whether a match exists at s), optionally inside capture or non-capturing groups, as
// the first element of the top-level concatenation; the literal is the second element. Every atom
// involved must be case-sensitive, so its characters are exactly the ones its class lists.
func ExtractLeadingRun(tree *RegexTree) *LeadingRun {
	if tree.options&ECMAScript == 0 || tree.options&RightToLeft != 0 {
		return nil
	}
	n := tree.root
	if n.t == ntCapture && len(n.children) == 1 { // group 0
		n = n.children[0]
	}
	if n.t != ntConcatenate || len(n.children) < 2 {
		return nil
	}
	concat := n
	run, lit := n.children[0], n.children[1]
	var groups []int
	for (run.t == ntCapture || run.t == ntGroup) && len(run.children) == 1 {
		if run.t == ntCapture {
			groups = append(groups, run.m)
		}
		run = run.children[0]
	}
	if run.options&(IgnoreCase|RightToLeft) != 0 || lit.options&(IgnoreCase|RightToLeft) != 0 {
		return nil
	}
	lr := &LeadingRun{Min: run.m, Max: run.n}
	if run.n == math.MaxInt32 {
		lr.Max = -1
	}
	switch run.t {
	case ntSetloop, ntSetlazy:
		for b := 0; b < 128; b++ {
			lr.In[b] = run.set.CharIn(rune(b))
		}
	case ntOneloop, ntOnelazy:
		if run.ch < 0 || run.ch >= 128 {
			return nil
		}
		lr.In[run.ch] = true
	case ntNotoneloop, ntNotonelazy:
		for b := 0; b < 128; b++ {
			lr.In[b] = rune(b) != run.ch
		}
	default:
		return nil
	}
	var c rune
	switch lit.t {
	case ntOne:
		c = lit.ch
	case ntMulti:
		if len(lit.str) == 0 {
			return nil
		}
		c = lit.str[0]
	default:
		return nil
	}
	if c < 0 || c >= 128 || lr.In[c] {
		return nil
	}
	lr.Lit = byte(c)
	lr.Groups = groups
	if tree.root.t == ntCapture && tree.root.m == 0 {
		tail := *tree
		body := &regexNode{t: ntConcatenate, children: concat.children[1:], options: concat.options}
		tail.root = &regexNode{t: ntCapture, m: 0, n: tree.root.n, children: []*regexNode{body}, options: tree.root.options}
		if nfa, g, ok := CompileCaptureNFA(&tail); ok && g == tree.captop {
			lr.Tail = nfa
		}
	}
	return lr
}
