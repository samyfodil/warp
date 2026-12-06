package syntax

import (
	"errors"
	"math"
	"strings"
	"sync/atomic"
)

// ErrInterrupted is the error a search fails with once its interrupt flag is raised.
var ErrInterrupted = errors.New("regexp2: interrupted")

// ScanBlock is the most positions a scan of a subject covers between two polls of its interrupt flag.
const ScanBlock = 1 << 16

// Interrupted reports whether the interrupt flag intr is raised.
func Interrupted(intr *uint32) bool { return intr != nil && atomic.LoadUint32(intr) != 0 }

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
// finds it: its extent [start, end), or start -1 when there is none. It polls intr every ScanBlock
// bytes and fails with ErrInterrupted once it is raised.
func (sp *Simple) Find(s string, from int, intr *uint32) (start, end int, err error) {
	if from < 0 || from > len(s) {
		return -1, -1, nil
	}
	if sp.Lit != "" {
		return sp.findLit(s, from, intr)
	}
	switch {
	case sp.Begin:
		if from != 0 {
			return -1, -1, nil
		}
		k := sp.run(s, intr)
		if k < 0 {
			return -1, -1, ErrInterrupted
		}
		if k < sp.Min || sp.End && k != len(s) {
			return -1, -1, nil
		}
		return 0, k, nil
	case sp.End:
		t := len(s)
		for t > from {
			lim := max(from, t-ScanBlock)
			for t > lim && sp.In[s[t-1]] {
				t--
			}
			if t > lim {
				break
			}
			if t > from && Interrupted(intr) {
				return -1, -1, ErrInterrupted
			}
		}
		if sp.Max >= 0 {
			t = max(t, len(s)-sp.Max)
		}
		if len(s)-t < sp.Min {
			return -1, -1, nil
		}
		return t, len(s), nil
	case sp.Max == 1 && sp.Min == 1:
		for lo := from; lo < len(s); lo += ScanBlock {
			if lo > from && Interrupted(intr) {
				return -1, -1, ErrInterrupted
			}
			for p := lo; p < min(lo+ScanBlock, len(s)); p++ {
				if sp.In[s[p]] {
					return p, p + 1, nil
				}
			}
		}
		return -1, -1, nil
	}
	n := 0 // the length of the class run that ends before p, capped at Max
	for lo := from; lo < len(s); lo += ScanBlock {
		if lo > from && Interrupted(intr) {
			return -1, -1, ErrInterrupted
		}
		for p := lo; p < min(lo+ScanBlock, len(s)); p++ {
			if sp.In[s[p]] {
				if n++; n == sp.Max {
					return p + 1 - n, p + 1, nil
				}
				continue
			}
			if n >= sp.Min {
				return p - n, p, nil
			}
			n = 0
		}
	}
	if n >= sp.Min {
		return len(s) - n, len(s), nil
	}
	return -1, -1, nil
}

// run is the length of the class run at the start of s, capped at Max, or -1 when intr was raised.
func (sp *Simple) run(s string, intr *uint32) int {
	end := len(s)
	if sp.Max >= 0 {
		end = min(end, sp.Max)
	}
	k := 0
	for {
		w := min(end, k+ScanBlock)
		for k < w && sp.In[s[k]] {
			k++
		}
		if k < w || k == end {
			return k
		}
		if Interrupted(intr) {
			return -1
		}
	}
}

func (sp *Simple) findLit(s string, from int, intr *uint32) (int, int, error) {
	l := sp.Lit
	switch {
	case sp.Begin:
		if from != 0 || len(s) < len(l) || s[:len(l)] != l || sp.End && len(s) != len(l) {
			return -1, -1, nil
		}
		return 0, len(l), nil
	case sp.End:
		at := len(s) - len(l)
		if at < from || s[at:] != l {
			return -1, -1, nil
		}
		return at, len(s), nil
	}
	for {
		w := from + ScanBlock
		if w+len(l) > len(s) {
			at := strings.Index(s[from:], l)
			if at < 0 {
				return -1, -1, nil
			}
			return from + at, from + at + len(l), nil
		}
		if at := strings.Index(s[from:w+len(l)-1], l); at >= 0 {
			return from + at, from + at + len(l), nil
		}
		if Interrupted(intr) {
			return -1, -1, ErrInterrupted
		}
		from = w
	}
}
