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
	// Interrupt, when set, is a flag the backtracker polls every few thousand steps; once it reads
	// nonzero the search fails with ErrInterrupted.
	Interrupt *uint32
}

type litSet struct {
	lits  [][]rune
	bytes []string // the ASCII spelling of each literal; "" when it holds a non-ASCII rune
	ascii []string // the non-empty entries of bytes: the literals an all-ASCII subject can hold
	first [256]bool
}

func newLitSet(lits [][]rune) *litSet {
	if len(lits) == 0 {
		return nil
	}
	ls := &litSet{lits: lits, bytes: make([]string, len(lits))}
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
			ls.first[b[0]] = true
		}
	}
	return ls
}

// index is the smallest k >= i at which some literal occurs in s, or -1.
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
			if k := strings.IndexByte(t[i:], ls.ascii[0][0]); k >= 0 {
				return i + k
			}
			return -1
		case n == 1:
			return indexASCII(t, ls.ascii[0], i)
		case n <= litSetSWARMax:
			return indexAnyASCII(t, ls.ascii, i)
		}
		for k := i; k < len(t); k++ {
			if !ls.first[t[k]] {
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
	text := s.Runes
	for k := i; k < len(text); k++ {
		r := text[k]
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
