package regexp2

import (
	"strings"

	"github.com/samyfodil/warp/internal/regexp2/syntax"
)

// The literal prefilter (after coregex's prefilters, github.com/coregx/coregex, MIT; see ATTRIB).
// syntax.ExtractLiterals proves, from the pattern alone, that every match begins with one of a few
// literals (prefix) and/or contains one (required). The matcher runs over runes, and so does the
// rune path here; but a subject whose every rune is ASCII is also handed over as its byte string,
// where rune index == byte index, so the scans can use the stdlib's vectorized strings.Index. A
// literal holding a non-ASCII rune can never occur in such a subject.
//
// A multi-literal prefix set is scanned with a first-byte table: each byte of the subject is looked up
// once, and only a byte that begins some literal is verified (Teddy's bucketing idea, without the SIMD
// shuffles, which Go cannot express without assembly).

// Subject is a search subject: its runes and, when every rune is below 0x80, the same text as bytes.
type Subject struct {
	Runes   []rune
	ASCII   string
	IsASCII bool
	// Interrupt, when set, is a flag the search polls every few thousand steps or scanBlock positions
	// scanned; once it reads nonzero the search fails with ErrInterrupted.
	Interrupt *uint32
	// stopped is set by the poll that read Interrupt raised. The scan that polled returns as if it found
	// nothing, and its callers on up to the search's entry point, which reports ErrInterrupted (done).
	stopped bool
}

const scanBlock = syntax.ScanBlock

// poll reads Interrupt, and reports whether the search is to stop.
func (s *Subject) poll() bool {
	if syntax.Interrupted(s.Interrupt) {
		s.stopped = true
	}
	return s.stopped
}

// block is s's runes up to scanBlock past i: what a scan at i covers before its next poll.
func (s *Subject) block(i int) []rune { return s.Runes[:min(len(s.Runes), i+scanBlock)] }

// done is the error a search of s that ended with err fails with: ErrInterrupted when a scan stopped.
func (s *Subject) done(err error) error {
	if s.stopped {
		s.stopped = false
		return ErrInterrupted
	}
	return err
}

// indexByte is the first k >= i with t[k] == c, or -1, polling between blocks.
func (s *Subject) indexByte(t string, i int, c byte) int {
	for {
		w := min(i+scanBlock, len(t))
		if k := strings.IndexByte(t[i:w], c); k >= 0 {
			return i + k
		}
		if w == len(t) || s.poll() {
			return -1
		}
		i = w
	}
}

// indexBlocks is find(t, i), the first k >= i at which one of the strings find looks for occurs in t, or
// -1, searched a block at a time with a poll between blocks. width is the longest of the strings: each
// block's window reaches that far past it, so a string that starts in the block is seen whole.
func (s *Subject) indexBlocks(t string, i, width int, find func(t string, i int) int) int {
	for {
		w := i + scanBlock
		if w+width > len(t) {
			return find(t, i)
		}
		if k := find(t[:w+width-1], i); k >= 0 && k < w {
			return k
		}
		if s.poll() {
			return -1
		}
		i = w
	}
}

type litSet struct {
	lits  [][]rune
	bytes []string // the ASCII spelling of each literal; "" when it holds a non-ASCII rune
	ascii []string // the non-empty entries of bytes: the literals an all-ASCII subject can hold
	width int      // the length of the longest of ascii
	first [256]bool
	// pair has the bit pairKey gives the first two runes of each literal, or is nil when one of them is a
	// single rune: a position whose pair's bit is clear starts none of them. Its key is exact for two
	// ASCII runes.
	pair *[pairBits / 64]uint64
}

const pairBits = 1 << 14

func pairKey(r0, r1 rune) uint32 { return (uint32(r0)<<7 ^ uint32(r1)) & (pairBits - 1) }

func (ls *litSet) pairIn(r0, r1 rune) bool {
	k := pairKey(r0, r1)
	return ls.pair[k>>6]&(1<<(k&63)) != 0
}

func newLitSet(lits [][]rune) *litSet {
	if len(lits) == 0 {
		return nil
	}
	ls := &litSet{lits: lits, bytes: make([]string, len(lits)), pair: new([pairBits / 64]uint64)}
	for _, l := range lits {
		if len(l) < 2 {
			ls.pair = nil
			break
		}
		k := pairKey(l[0], l[1])
		ls.pair[k>>6] |= 1 << (k & 63)
	}
	for i, l := range lits {
		ascii := true
		for _, r := range l {
			if r >= 0x80 || r < 0 {
				ascii = false
			}
		}
		if ascii {
			b := make([]byte, len(l))
			for k, r := range l {
				b[k] = byte(r)
			}
			ls.bytes[i] = string(b)
			ls.ascii = append(ls.ascii, ls.bytes[i])
			ls.width = max(ls.width, len(b))
			ls.first[b[0]] = true
		}
	}
	return ls
}

// index is the smallest k >= i at which some literal occurs in s, or -1 (also when the search stopped).
func (ls *litSet) index(s *Subject, i int) int {
	if s.IsASCII {
		t := s.ASCII
		if i > len(t) {
			return -1
		}
		switch n := len(ls.ascii); {
		case n == 0:
			return -1
		case n == 1 && len(ls.ascii[0]) == 1:
			return s.indexByte(t, i, ls.ascii[0][0])
		case n == 1:
			lit := ls.ascii[0]
			return s.indexBlocks(t, i, len(lit), func(t string, i int) int { return indexASCII(t, lit, i) })
		case n <= litSetSWARMax:
			return s.indexBlocks(t, i, ls.width, func(t string, i int) int { return indexAnyASCII(t, ls.ascii, i) })
		}
		for k := i; k < len(t); k += scanBlock {
			end := min(len(t), k+scanBlock)
			if j := ls.indexBytes(t, k, end); j >= 0 {
				return j
			}
			if end < len(t) && s.poll() {
				return -1
			}
		}
		return -1
	}
	text := s.Runes
	for k := i; k < len(text); k += scanBlock {
		end := min(len(text), k+scanBlock)
		if j := ls.indexRunes(text, k, end); j >= 0 {
			return j
		}
		if end < len(text) && s.poll() {
			return -1
		}
	}
	return -1
}

// indexBytes is the smallest k in [i, end) at which some literal occurs in t, or -1. The scans of a
// block are functions of their own: in index's loop the subject polled between blocks takes a register
// the scan needs.
//
//go:noinline
func (ls *litSet) indexBytes(t string, i, end int) int {
	blk := t[:end]
	for k := i; k < len(blk); k++ {
		c := blk[k]
		if !ls.first[c] {
			continue
		}
		if ls.pair != nil && (k+1 >= len(t) || !ls.pairIn(rune(c), rune(t[k+1]))) {
			continue
		}
		for _, b := range ls.bytes {
			if b != "" && strings.HasPrefix(t[k:], b) {
				return k
			}
		}
	}
	return -1
}

// indexRunes is indexBytes on runes.
//
//go:noinline
func (ls *litSet) indexRunes(text []rune, i, end int) int {
	blk := text[:end]
	for k := i; k < len(blk); k++ {
		r := blk[k]
		if ls.pair != nil {
			if k+1 >= len(text) {
				return -1 // no literal is a single rune
			}
			if !ls.pairIn(r, text[k+1]) {
				continue
			}
		}
		for _, l := range ls.lits {
			if l[0] == r && len(text)-k >= len(l) && runesHavePrefix(text[k:], l) {
				return k
			}
		}
	}
	return -1
}

func runesHavePrefix(t, l []rune) bool {
	for i := range l {
		if t[i] != l[i] {
			return false
		}
	}
	return true
}

// prefilter is a pattern's literal filters; either half may be nil.
type prefilter struct {
	prefix   *litSet // every match starts with one of these
	required *litSet // every match contains one of these
}

func newPrefilter(lits syntax.Literals) *prefilter {
	pf := &prefilter{prefix: newLitSet(lits.Prefix), required: newLitSet(lits.Required)}
	if pf.prefix == nil && pf.required == nil {
		return nil
	}
	return pf
}

// next is the smallest position >= i at which a match could start, or -1 when none can.
func (pf *prefilter) next(s *Subject, i int) int {
	if pf.prefix == nil {
		return i
	}
	return pf.prefix.index(s, i)
}
