package regexp2

import (
	"encoding/binary"
	"math/bits"
	"strings"
	"unsafe"
)

// Word-at-a-time (SWAR) scans over an all-ASCII subject's byte string, eight positions per step.
// Every one of them only PROPOSES candidate positions -- each candidate is then checked in full by
// the caller's exact test -- and never skips a position that could be one, so they change how fast
// a search runs, never what it finds.
//
// Why not strings.Index / IndexByte, which are vectorized: they pay a call and a setup per hit, and
// a literal whose first byte is common in the text (`/foo/` over English, `/cat|dog|bird/` over
// anything with a b, c or d in it) takes one hit every few bytes -- measured on the Xeon, a 3-byte
// literal over a 203-byte subject spent 238 ns in strings.Index for 21 false hits. Filtering on the
// FIRST AND LAST byte of the literal together drops almost all of those, and doing it on whole words
// keeps the cost per byte flat.

const (
	swarLo = 0x0101010101010101
	swarHi = 0x8080808080808080
)

func swarBroadcast(b byte) uint64 { return swarLo * uint64(b) }

// swarZero has the high bit of every zero byte of v set, and possibly of a 0x01 byte above a zero
// byte (the borrow): the LOWEST set bit is always exact, the others only candidates.
func swarZero(v uint64) uint64 { return (v - swarLo) &^ v & swarHi }

// word is the little-endian word at p+k, read with no bounds check: every caller's loop condition
// has already proved p+k+8 <= the end of the string p points into. binary.LittleEndian compiles to
// one unaligned load on a little-endian CPU and stays correct on a big-endian one.
func word(p unsafe.Pointer, k int) uint64 {
	return binary.LittleEndian.Uint64((*[8]byte)(unsafe.Add(p, k))[:])
}

// indexASCII is strings.Index(t[from:], lit)+from (or -1) for a non-empty lit. It starts with the
// vectorized search and moves to the first/last-byte word filter once the first byte proves common.
func indexASCII(t, lit string, from int) int {
	n := len(lit)
	if n == 1 || len(t)-from < 64 {
		if k := strings.Index(t[from:], lit); k >= 0 {
			return from + k
		}
		return -1
	}
	c0 := lit[0]
	k := from
	for fails := 0; fails < 4; fails++ {
		j := strings.IndexByte(t[k:], c0)
		if j < 0 || k+j+n > len(t) {
			return -1
		}
		k += j
		if t[k:k+n] == lit {
			return k
		}
		k++
	}
	return indexASCIISWAR(t, lit, k)
}

// indexASCIISWAR is indexASCII by the word filter alone (n >= 1, 0 <= k <= len(t)).
func indexASCIISWAR(t, lit string, k int) int {
	n := len(lit)
	b0, b1 := swarBroadcast(lit[0]), swarBroadcast(lit[n-1])
	p := unsafe.Pointer(unsafe.StringData(t))
	for end := len(t) - 8 - (n - 1); k <= end; k += 8 {
		m := swarZero((word(p, k) ^ b0) | (word(p, k+n-1) ^ b1))
		for m != 0 {
			j := k + bits.TrailingZeros64(m)>>3
			if t[j:j+n] == lit {
				return j
			}
			m &= m - 1
		}
	}
	for ; k+n <= len(t); k++ {
		if t[k] == lit[0] && t[k+n-1] == lit[n-1] && t[k:k+n] == lit {
			return k
		}
	}
	return -1
}

// litSetSWARMax is the most literals litSet.index filters by words at once (one load per literal
// per word, unrolled, so past a few the per-byte table is as fast).
const litSetSWARMax = 4

// indexAnyASCII is the smallest k >= from at which one of lits (all non-empty ASCII, between 1 and
// litSetSWARMax of them) occurs in t, or -1. The filter is unrolled for four literals; fewer are
// padded with copies of the first, which only repeats a test.
func indexAnyASCII(t string, lits []string, from int) int {
	switch len(lits) {
	case 2:
		return indexTwoASCII(t, lits[0], lits[1], from)
	case 3:
		if len(lits[0]) > 1 && len(lits[1]) > 1 && len(lits[2]) > 1 {
			return indexThreeASCII(t, lits, from)
		}
	}
	return indexAnyASCIIFour(t, lits, from)
}

// indexAnyASCIIFour is indexAnyASCII's general filter, unrolled for four literals; fewer are padded
// with copies of the first, which only repeats a test.
func indexAnyASCIIFour(t string, lits []string, from int) int {
	var l [litSetSWARMax]string
	for i := range l {
		l[i] = lits[0]
		if i < len(lits) {
			l[i] = lits[i]
		}
	}
	a0, a1, ao := swarBroadcast(l[0][0]), swarBroadcast(l[0][len(l[0])-1]), len(l[0])-1
	b0, b1, bo := swarBroadcast(l[1][0]), swarBroadcast(l[1][len(l[1])-1]), len(l[1])-1
	c0, c1, co := swarBroadcast(l[2][0]), swarBroadcast(l[2][len(l[2])-1]), len(l[2])-1
	d0, d1, do := swarBroadcast(l[3][0]), swarBroadcast(l[3][len(l[3])-1]), len(l[3])-1
	maxOff := max(ao, bo, co, do)
	p := unsafe.Pointer(unsafe.StringData(t))
	k := from
	three := len(lits) == 3
	for end := len(t) - 8 - maxOff; k <= end; k += 8 {
		x := word(p, k)
		m := swarZero((x^a0)|(word(p, k+ao)^a1)) | swarZero((x^b0)|(word(p, k+bo)^b1)) |
			swarZero((x^c0)|(word(p, k+co)^c1))
		if !three {
			m |= swarZero((x ^ d0) | (word(p, k+do) ^ d1))
		}
		for m != 0 {
			j := k + bits.TrailingZeros64(m)>>3
			for _, s := range lits {
				if len(t)-j >= len(s) && t[j:j+len(s)] == s {
					return j
				}
			}
			m &= m - 1
		}
	}
	for ; k < len(t); k++ {
		for _, s := range lits {
			if len(t)-k >= len(s) && t[k:k+len(s)] == s {
				return k
			}
		}
	}
	return -1
}

// indexThreeASCII is indexAnyASCII for exactly three literals of at least two bytes each, filtering
// on each literal's first TWO bytes, so two loads per word serve all three. Written apart from the
// four-way loop, with the candidate check in its own function, so that the compiler can keep the
// filter in registers: the shared loop, with the literals' strings, a fourth literal's constants and a
// mode flag live across it, spilled the subject word itself and ran ~21 cycles a word on the Xeon.
func indexThreeASCII(t string, lits []string, from int) int {
	a0, a1 := swarBroadcast(lits[0][0]), swarBroadcast(lits[0][1])
	b0, b1 := swarBroadcast(lits[1][0]), swarBroadcast(lits[1][1])
	c0, c1 := swarBroadcast(lits[2][0]), swarBroadcast(lits[2][1])
	p := unsafe.Pointer(unsafe.StringData(t))
	k, end := from, len(t)-9
	for k <= end {
		// The filter loop holds no call, so nothing in it is spilled; a candidate leaves it.
		var m uint64
		for ; k <= end; k += 8 {
			x, y := word(p, k), word(p, k+1)
			if m = swarZero((x^a0)|(y^a1)) | swarZero((x^b0)|(y^b1)) | swarZero((x^c0)|(y^c1)); m != 0 {
				break
			}
		}
		if m == 0 {
			break
		}
		if j := firstOfAny(t, lits, k, m); j >= 0 {
			return j
		}
		k += 8
	}
	for ; k < len(t); k++ {
		for _, s := range lits {
			if len(t)-k >= len(s) && t[k:k+len(s)] == s {
				return k
			}
		}
	}
	return -1
}

// firstOfAny is the first candidate position k+i (byte i's high bit set in m) at which one of lits
// occurs in t, or -1.
//
//go:noinline
func firstOfAny(t string, lits []string, k int, m uint64) int {
	for ; m != 0; m &= m - 1 {
		j := k + bits.TrailingZeros64(m)>>3
		for _, s := range lits {
			if len(t)-j >= len(s) && t[j:j+len(s)] == s {
				return j
			}
		}
	}
	return -1
}

// indexTwoASCII is indexAnyASCII for exactly two literals: the four-way filter would test the first
// one twice more per word.
func indexTwoASCII(t, la, lb string, from int) int {
	a0, a1, ao := swarBroadcast(la[0]), swarBroadcast(la[len(la)-1]), len(la)-1
	b0, b1, bo := swarBroadcast(lb[0]), swarBroadcast(lb[len(lb)-1]), len(lb)-1
	p := unsafe.Pointer(unsafe.StringData(t))
	k := from
	for end := len(t) - 8 - max(ao, bo); k <= end; k += 8 {
		x := word(p, k)
		m := swarZero((x^a0)|(word(p, k+ao)^a1)) | swarZero((x^b0)|(word(p, k+bo)^b1))
		for m != 0 {
			j := k + bits.TrailingZeros64(m)>>3
			if (len(t)-j >= len(la) && t[j:j+len(la)] == la) || (len(t)-j >= len(lb) && t[j:j+len(lb)] == lb) {
				return j
			}
			m &= m - 1
		}
	}
	for ; k < len(t); k++ {
		if (len(t)-k >= len(la) && t[k:k+len(la)] == la) || (len(t)-k >= len(lb) && t[k:k+len(lb)] == lb) {
			return k
		}
	}
	return -1
}

// byteRanges is a set of ASCII bytes as at most four inclusive ranges, for the word-at-a-time
// membership scan; nil when the set needs more.
type byteRanges struct {
	n      int
	lo, hi [4]uint64 // per range: broadcast(0x80-lo), broadcast(0x7F-hi); unused ranges repeat range 0
}

func newByteRanges(set *[128]bool) *byteRanges {
	br := &byteRanges{}
	for c := 0; c < 128; {
		if !set[c] {
			c++
			continue
		}
		e := c
		for e+1 < 128 && set[e+1] {
			e++
		}
		if br.n == len(br.lo) {
			return nil
		}
		br.lo[br.n], br.hi[br.n] = swarBroadcast(byte(0x80-c)), swarBroadcast(byte(0x7F-e))
		br.n++
		c = e + 1
	}
	if br.n == 0 {
		return nil
	}
	for r := br.n; r < len(br.lo); r++ {
		br.lo[r], br.hi[r] = br.lo[0], br.hi[0]
	}
	return br
}

// index is the smallest j >= i with t[j] in the set (t all ASCII), or len(t). Per byte b < 0x80:
// b + (0x80-lo) has its high bit set exactly when b >= lo, b + (0x7F-hi) exactly when b > hi, and
// neither sum carries into the next byte. All four ranges are tested unrolled (unused ones repeat
// range 0).
func (br *byteRanges) index(t string, i int) int {
	l0, l1, l2, l3 := br.lo[0], br.lo[1], br.lo[2], br.lo[3]
	h0, h1, h2, h3 := br.hi[0], br.hi[1], br.hi[2], br.hi[3]
	p := unsafe.Pointer(unsafe.StringData(t))
	end := len(t) - 8
	// One or two ranges -- \d, [a-z], \s's ASCII part, a letter class -- get their own loop: the four-way
	// form would repeat range 0's test for every unused slot, on every word.
	switch br.n {
	case 1:
		for ; i <= end; i += 8 {
			x := word(p, i)
			if m := (x + l0) &^ (x + h0) & swarHi; m != 0 {
				return i + bits.TrailingZeros64(m)>>3
			}
		}
	case 2:
		for ; i <= end; i += 8 {
			x := word(p, i)
			if m := ((x + l0) &^ (x + h0)) | ((x + l1) &^ (x + h1)); m&swarHi != 0 {
				return i + bits.TrailingZeros64(m&swarHi)>>3
			}
		}
	default:
		for ; i <= end; i += 8 {
			x := word(p, i)
			m := ((x + l0) &^ (x + h0)) | ((x + l1) &^ (x + h1)) | ((x + l2) &^ (x + h2)) | ((x + l3) &^ (x + h3))
			if m &= swarHi; m != 0 {
				return i + bits.TrailingZeros64(m)>>3
			}
		}
	}
	for ; i < len(t); i++ {
		b := uint64(t[i])
		for r := 0; r < br.n; r++ {
			if (b+br.lo[r]&0xFF)&^(b+br.hi[r]&0xFF)&0x80 != 0 {
				return i
			}
		}
	}
	return len(t)
}
