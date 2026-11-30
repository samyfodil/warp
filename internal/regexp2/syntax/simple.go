package syntax

import (
	"math"
	"strings"
)

// Simple describes a capture-free, case-sensitive pattern whose matches in an all-ASCII subject a
// byte scan finds without any matcher: an ASCII literal (`%5F`, `\/route`) or a greedy run of one
// character class (`["'&<>]`, `\/+`, `[\w-]{2,}`), optionally anchored at the start (`^` without the m
// flag) and/or at the end (`$` without the m flag). Only the class's ASCII members matter: an
// all-ASCII subject holds no other unit.
type Simple struct {
	Lit        string    // the literal; "" for a class run
	In         [128]bool // the run's class over ASCII
	Min, Max   int       // the run's bounds; Max < 0: unbounded
	Begin, End bool      // anchored at the start / at the end of the subject
}

// ExtractSimple returns tree's Simple, or nil when the pattern does not have one of those shapes.
func ExtractSimple(tree *RegexTree) *Simple {
	if tree.options&ECMAScript == 0 || tree.options&RightToLeft != 0 {
		return nil
	}
	root := tree.root
	if root == nil || root.t != ntCapture || root.m != 0 || len(root.children) != 1 {
		return nil
	}
	n := root.children[0]
	for n.t == ntGroup && len(n.children) == 1 {
		n = n.children[0]
	}
	parts := []*regexNode{n}
	if n.t == ntConcatenate {
		parts = n.children
	}
	sp := &Simple{}
	if len(parts) > 0 && parts[0].t == ntBeginning {
		sp.Begin, parts = true, parts[1:]
	}
	if k := len(parts) - 1; k >= 0 && (parts[k].t == ntEndZ || parts[k].t == ntEnd) {
		sp.End, parts = true, parts[:k]
	}
	if len(parts) == 0 {
		return nil
	}
	for _, p := range parts {
		if p.options&(IgnoreCase|RightToLeft) != 0 {
			return nil
		}
	}
	var lit []rune
	allLit := true
	for _, p := range parts {
		if !pureLiteral(p, &lit) {
			allLit = false
			break
		}
	}
	if allLit {
		if len(lit) == 0 {
			return nil
		}
		b := make([]byte, len(lit))
		for i, r := range lit {
			if r < 0 || r >= 0x80 {
				return nil
			}
			b[i] = byte(r)
		}
		sp.Lit = string(b)
		return sp
	}
	if len(parts) != 1 {
		return nil
	}
	c := parts[0]
	sp.Min, sp.Max = 1, 1
	switch c.t {
	case ntSetloop, ntOneloop, ntNotoneloop:
		sp.Min, sp.Max = c.m, c.n
		if c.n == math.MaxInt32 {
			sp.Max = -1
		}
		if sp.Max == 0 {
			return nil
		}
	case ntSet, ntOne, ntNotone:
	default:
		return nil
	}
	for b := range 128 {
		switch c.t {
		case ntSet, ntSetloop:
			sp.In[b] = c.set.CharIn(rune(b))
		case ntOne, ntOneloop:
			sp.In[b] = rune(b) == c.ch
		default:
			sp.In[b] = rune(b) != c.ch
		}
	}
	return sp
}

// Find is the leftmost match at or after from in the all-ASCII subject s, as the pattern's matcher
// finds it: its extent [start, end), or start -1 when there is none.
func (sp *Simple) Find(s string, from int) (start, end int) {
	if from < 0 || from > len(s) {
		return -1, -1
	}
	if sp.Lit != "" {
		return sp.findLit(s, from)
	}
	switch {
	case sp.Begin:
		if from != 0 {
			return -1, -1
		}
		k := sp.run(s, 0)
		if k < sp.Min || sp.End && k != len(s) {
			return -1, -1
		}
		return 0, k
	case sp.End:
		t := len(s)
		for t > from && sp.In[s[t-1]] {
			t--
		}
		if sp.Max >= 0 {
			t = max(t, len(s)-sp.Max)
		}
		if len(s)-t < sp.Min {
			return -1, -1
		}
		return t, len(s)
	case sp.Max == 1 && sp.Min == 1:
		for p := from; p < len(s); p++ {
			if sp.In[s[p]] {
				return p, p + 1
			}
		}
		return -1, -1
	}
	for p := from; p <= len(s); {
		k := sp.run(s, p)
		if k >= sp.Min {
			return p, p + k
		}
		p += k + 1
	}
	return -1, -1
}

// run is the length of the class run at p, capped at Max: a cap is only ever reached by a run long
// enough for Min, so a shorter result is the whole run.
func (sp *Simple) run(s string, p int) int {
	k := 0
	for p+k < len(s) && sp.In[s[p+k]] && (sp.Max < 0 || k < sp.Max) {
		k++
	}
	return k
}

func (sp *Simple) findLit(s string, from int) (int, int) {
	l := sp.Lit
	switch {
	case sp.Begin:
		if from != 0 || len(s) < len(l) || s[:len(l)] != l || sp.End && len(s) != len(l) {
			return -1, -1
		}
		return 0, len(l)
	case sp.End:
		at := len(s) - len(l)
		if at < from || s[at:] != l {
			return -1, -1
		}
		return at, len(s)
	}
	at := strings.Index(s[from:], l)
	if at < 0 {
		return -1, -1
	}
	return from + at, from + at + len(l)
}
