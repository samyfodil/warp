// Package wtf8 encodes JS string values (sequences of UTF-16 code units, which may include
// unpaired surrogates) as bytes for the byte-oriented mem string cells, and decodes them back.
//
// The encoding is WTF-8: identical to UTF-8 for every scalar value, plus lone surrogates
// (U+D800..U+DFFF) encoded as the 3-byte form UTF-8 would use if it permitted them. A valid
// surrogate pair encodes to the supplementary scalar's canonical 4-byte UTF-8 — so BMP and
// astral text are byte-identical to plain UTF-8, and only lone surrogates differ. That keeps the
// mem layer and the native string path (which concatenate bytes) unchanged.
//
// Concatenation can leave the encoding non-canonical: a string starting with a lone low surrogate
// appended to one ending with a lone high surrogate spells a valid pair as 3+3 bytes instead of 4.
// String identity here is byte identity (sameStringContent, property-key interning), so JoinPair (one
// seam) and Canonicalize (a whole buffer) keep the invariant.
package wtf8

import (
	"bytes"
	"math/bits"
	"strings"
	"unicode/utf8"
)

// Encode converts UTF-16 code units to WTF-8 bytes.
func Encode(units []uint16) string {
	return string(AppendEncode(make([]byte, 0, len(units)), units)) // ≥1 byte per unit; exact for ASCII
}

// AppendEncode appends the WTF-8 bytes of units to b. A pair split between two calls encodes as two
// lone surrogates, so a caller that encodes in pieces does not end one between the halves of a pair.
func AppendEncode(b []byte, units []uint16) []byte {
	for i := 0; i < len(units); i++ {
		u := units[i]
		switch {
		case u >= 0xD800 && u <= 0xDBFF && i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] <= 0xDFFF:
			// A valid surrogate pair → the supplementary scalar as canonical 4-byte UTF-8.
			r := 0x10000 + (rune(u-0xD800) << 10) + rune(units[i+1]-0xDC00)
			b = utf8.AppendRune(b, r)
			i++
		case u >= 0xD800 && u <= 0xDFFF:
			// A lone surrogate → the 3-byte form (utf8.AppendRune would emit U+FFFD here).
			b = append(b, 0xE0|byte(u>>12), 0x80|byte((u>>6)&0x3F), 0x80|byte(u&0x3F))
		default:
			b = utf8.AppendRune(b, rune(u))
		}
	}
	return b
}

// DecodeRuneInString decodes like utf8.DecodeRuneInString, except that a lone surrogate (the 3-byte
// form ED A0..BF 80..BF) decodes to its own code point rather than (RuneError, 1). eval(s) parses
// UTF-16 code units, so a lone surrogate is an ordinary SourceCharacter: legal in a comment, string or
// regular-expression literal, a SyntaxError elsewhere (test262 S7.4_A5/A6, S7.8.5_A*_T2).
func DecodeRuneInString(s string) (rune, int) {
	if r, n := utf8.DecodeRuneInString(s); r != utf8.RuneError || n != 1 {
		return r, n
	}
	if len(s) >= 3 && s[0] == 0xED && s[1] >= 0xA0 && s[1] <= 0xBF && s[2]&0xC0 == 0x80 {
		return rune(0xD000) | rune(s[1]&0x3F)<<6 | rune(s[2]&0x3F), 3
	}
	return utf8.RuneError, 1
}

// JoinPair reports whether concatenating left and right would spell a valid surrogate pair as two
// 3-byte lone surrogates, and if so returns the canonical 4-byte encoding that must replace those
// six bytes. Both operands are assumed canonical, so the join is the only place a pair can appear.
func JoinPair(left, right []byte) (fix [4]byte, ok bool) {
	if len(left) < 3 || len(right) < 3 {
		return fix, false
	}
	l, r := left[len(left)-3:], right[:3]
	return fuse(l[0], l[1], l[2], r[0], r[1], r[2])
}

// EndsWithHighSurrogate reports whether s ends in a lone HIGH surrogate (ED A0..AF 80..BF), the LEFT
// half of the 3+3 spelling fuse repairs. A caller that splices canonical pieces but cannot repair the
// result afterwards (compile.emitConcatTemplateFused byte-copies in generated code, where Canonicalize
// cannot reach) uses it to fall back to the pairwise concat, which repairs each seam through JoinPair.
func EndsWithHighSurrogate(s string) bool {
	if len(s) < 3 {
		return false // too short to hold a 3-byte sequence, so it cannot end in one
	}
	t := s[len(s)-3:]
	return t[0] == 0xED && t[1] >= 0xA0 && t[1] <= 0xAF && t[2]&0xC0 == 0x80
}

// StartsWithLowSurrogate reports whether s begins with a lone LOW surrogate (ED B0..BF 80..BF), the
// RIGHT half of the 3+3 spelling and the mirror of EndsWithHighSurrogate.
func StartsWithLowSurrogate(s string) bool {
	if len(s) < 3 {
		return false
	}
	return s[0] == 0xED && s[1] >= 0xB0 && s[1] <= 0xBF && s[2]&0xC0 == 0x80
}

// fuse reports whether the six bytes b0..b5 are a lone HIGH surrogate followed by a lone LOW one —
// the 3+3 spelling of a valid surrogate pair — and if so returns the canonical 4-byte encoding of
// the supplementary scalar they denote. The one place the surrogate arithmetic lives; JoinPair reads
// its six bytes across a seam, Canonicalize reads them out of a single buffer.
func fuse(b0, b1, b2, b3, b4, b5 byte) (fix [4]byte, ok bool) {
	// A lone high surrogate is ED A0..AF 80..BF; a lone low surrogate is ED B0..BF 80..BF.
	if b0 != 0xED || b1 < 0xA0 || b1 > 0xAF || b2&0xC0 != 0x80 {
		return fix, false
	}
	if b3 != 0xED || b4 < 0xB0 || b4 > 0xBF || b5&0xC0 != 0x80 {
		return fix, false
	}
	hi := uint16(0xD000) | uint16(b1&0x3F)<<6 | uint16(b2&0x3F) // 0xD800..0xDBFF
	lo := uint16(0xD000) | uint16(b4&0x3F)<<6 | uint16(b5&0x3F) // 0xDC00..0xDFFF
	utf8.EncodeRune(fix[:], 0x10000+(rune(hi-0xD800)<<10)+rune(lo-0xDC00))
	return fix, true
}

// Canonicalize repairs a WTF-8 buffer assembled by splicing canonical pieces (what JoinPair does for one
// known seam), the shape every host builtin building a result with a strings.Builder, `+` or
// strings.Repeat produces. Only the representation changes, but string identity here is byte identity,
// so it must happen.
//
// Returns s itself, with no allocation, when there is nothing to fuse (no 0xED lead byte): a single
// IndexByte scan.
func Canonicalize(s string) string {
	var b []byte // stays nil until the first repair; nil at the end means "nothing to do, return s"
	prev := 0    // bytes before this offset are already copied into b
	for i := 0; i+6 <= len(s); {
		j := indexHighSurrogate(s[i:])
		if j < 0 {
			break
		}
		i += j
		if i+6 > len(s) {
			break // a lone high surrogate within 6 bytes of the end has no room for a low one after it
		}
		// fuse's rejection test for the RIGHT half, hoisted inline: fuse is too big to inline.
		// indexHighSurrogate already settled the left half.
		if s[i+3] != 0xED {
			i += 3
			continue
		}
		fix, ok := fuse(s[i], s[i+1], s[i+2], s[i+3], s[i+4], s[i+5])
		if !ok {
			i += 3 // that 0xED leads a 3-byte sequence either way; the next candidate starts after it
			continue
		}
		if b == nil {
			b = make([]byte, 0, len(s)) // a fusion only ever shrinks, so len(s) is an exact upper bound
		}
		b = append(b, s[prev:i]...)
		b = append(b, fix[:]...)
		i += 6
		prev = i
	}
	if b == nil {
		return s
	}
	return string(append(b, s[prev:]...))
}

// Word-at-a-time constants for indexHighSurrogate. loBits/hiBits/lowSeven are the usual SWAR trio;
// edWord and a0Word are 0xED and 0xA0 broadcast to all eight lanes, f0Word the nibble mask that turns
// "second byte is 0xA0..0xAF" into a zero-byte test.
const (
	loBits   = 0x0101010101010101
	hiBits   = 0x8080808080808080
	lowSeven = 0x7f7f7f7f7f7f7f7f
	edWord   = 0xED * loBits
	a0Word   = 0xA0 * loBits
	f0Word   = 0xF0 * loBits
)

// zeroBytes returns a mask with bit 7 of every lane set exactly when that lane of v is zero. The
// shorter idiom (v-lo) &^ v & hi is NOT used: a borrow escaping a zero lane can set the bit for a later
// NON-zero one, and this mask is consumed by TrailingZeros, i.e. by lane position and not just as a
// boolean. ((v & 0x7f..) + 0x7f..) | v cannot carry across lanes, so this form is exact.
func zeroBytes(v uint64) uint64 {
	return ^(((v & lowSeven) + lowSeven) | v) & hiBits
}

// indexHighSurrogate returns the offset of the first byte in s that begins a lone HIGH surrogate (0xED
// followed by 0xA0..0xAF) or -1. Requiring both bytes lets the scan skip Hangul (U+D000..U+D7FF encode
// as 0xED with a second byte below 0xA0), where a plain 0xED scan would stop every three bytes.
//
// Two scans: strings.IndexByte is a fast AVX2 loop but a call, so it takes stretches with no 0xED; a
// lane-parallel word test carries the 0xED-dense stretches 7 bytes a step.
func indexHighSurrogate(s string) int {
	// strings.IndexByte settles the whole string in one call when it holds no 0xED. Only once one turns up
	// does the word loop start, from that byte; a short string just walks, since the call costs more.
	i := 0
	if len(s) >= 16 {
		if i = strings.IndexByte(s, 0xED); i < 0 {
			return -1
		}
	}
	for i+8 <= len(s) {
		// Take the window as a fixed-length slice FIRST. Indexing s directly emitted a bounds check
		// per byte — eight compare-and-branch pairs that cost more than the whole word test — because
		// nothing tied s[i+1]…s[i+6] to the one hint on s[i+7]. With len(b) statically 8 they all fold
		// away, and the eight loads fold into a single MOVQ.
		b := s[i : i+8]
		w := uint64(b[0]) | uint64(b[1])<<8 | uint64(b[2])<<16 | uint64(b[3])<<24 |
			uint64(b[4])<<32 | uint64(b[5])<<40 | uint64(b[6])<<48 | uint64(b[7])<<56
		ed := zeroBytes(w ^ edWord)
		if ed == 0 {
			// The 0xED-dense stretch ended — hand the rest back to the fast scan.
			k := strings.IndexByte(s[i+8:], 0xED)
			if k < 0 {
				return -1
			}
			i += 8 + k
			continue
		}
		// Lane p of hs is zero exactly when byte p is 0xA0..0xAF; shifting it down one lane lines each
		// pair's SECOND byte up with its first, so ed & (hs >> 8) marks every 0xED that a high
		// surrogate's continuation follows. The shift feeds a zero lane in at the top, so lane 7 could
		// only ever match on its own 0xED — the 7-byte step is what covers that pair, in the next
		// window, and it is also why the top lane never produces a false hit here: `ed`'s lane 7 is
		// ANDed with `hs`'s (absent) lane 8, which the shift left as zero, i.e. "not A0..AF".
		hs := zeroBytes((w & f0Word) ^ a0Word)
		if m := ed & (hs >> 8); m != 0 {
			return i + bits.TrailingZeros64(m)/8
		}
		i += 7
	}
	for ; i+1 < len(s); i++ {
		if s[i] == 0xED && s[i+1]&0xF0 == 0xA0 {
			return i
		}
	}
	return -1
}

// Decode converts WTF-8 bytes to UTF-16 code units: a 4-byte scalar becomes a surrogate pair, a
// 3-byte lone surrogate becomes one unit. A truncated trailing sequence yields U+FFFD.
func Decode(s string) []uint16 {
	return AppendDecode(make([]uint16, 0, len(s)), s)
}

// AppendDecode is Decode appending to units.
func AppendDecode(units []uint16, s string) []uint16 {
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c < 0x80:
			units = append(units, uint16(c))
			i++
		case c < 0xE0:
			if i+1 >= len(s) {
				units = append(units, 0xFFFD)
				i++
				continue
			}
			units = append(units, uint16(rune(c&0x1F)<<6|rune(s[i+1]&0x3F)))
			i += 2
		case c < 0xF0:
			if i+2 >= len(s) {
				units = append(units, 0xFFFD)
				i++
				continue
			}
			units = append(units, uint16(rune(c&0x0F)<<12|rune(s[i+1]&0x3F)<<6|rune(s[i+2]&0x3F)))
			i += 3
		default:
			if i+3 >= len(s) {
				units = append(units, 0xFFFD)
				i++
				continue
			}
			r := rune(c&0x07)<<18 | rune(s[i+1]&0x3F)<<12 | rune(s[i+2]&0x3F)<<6 | rune(s[i+3]&0x3F) - 0x10000
			units = append(units, uint16(0xD800+(r>>10)), uint16(0xDC00+(r&0x3FF)))
			i += 4
		}
	}
	return units
}

// Compare orders two WTF-8 strings by their UTF-16 code-unit sequences — the ECMAScript
// String comparison (IsLessThan: code-unit-wise lexicographic). Returns -1, 0, or +1.
// This differs from a raw byte/code-point compare only when a supplementary character
// (lead surrogate 0xD800-0xDBFF) meets a BMP character in 0xE000-0xFFFF: by code point the
// supplementary is larger, by code unit it is smaller. Zero-alloc streaming decode.
func Compare(a, b string) int {
	ia, ib := u16iter{s: a}, u16iter{s: b}
	for {
		ua, oka := ia.next()
		ub, okb := ib.next()
		if !oka || !okb {
			switch {
			case !oka && !okb:
				return 0
			case !oka:
				return -1
			default:
				return 1
			}
		}
		if ua != ub {
			if ua < ub {
				return -1
			}
			return 1
		}
	}
}

// HasSupplementary reports whether s contains a supplementary character (U+10000 and above), i.e. a
// 4-byte sequence. That is exactly the condition under which a WTF-8 BYTE compare stops being the
// code-unit compare Compare performs: byte order over WTF-8 is code-POINT order, and the two coincide
// on every string whose characters are all BMP, because there each code point IS one code unit.
//
// It lets a caller that compares the same string many times (the default sort comparator) scan once
// and then use Go's `<` instead of Compare's per-code-unit decode.
func HasSupplementary(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0xF0 {
			return true
		}
	}
	return false
}

// u16iter streams the UTF-16 code units of a WTF-8 string (a 4-byte scalar yields a
// surrogate pair across two next() calls). Mirrors Decode's byte handling, including its
// truncated-tail → U+FFFD behavior, but without allocating a slice.
type u16iter struct {
	s    string
	i    int
	pend uint16 // buffered trail surrogate
	has  bool
}

func (it *u16iter) next() (uint16, bool) {
	if it.has {
		it.has = false
		return it.pend, true
	}
	if it.i >= len(it.s) {
		return 0, false
	}
	c := it.s[it.i]
	switch {
	case c < 0x80:
		it.i++
		return uint16(c), true
	case c < 0xE0:
		if it.i+1 >= len(it.s) {
			it.i++
			return 0xFFFD, true
		}
		u := uint16(rune(c&0x1F)<<6 | rune(it.s[it.i+1]&0x3F))
		it.i += 2
		return u, true
	case c < 0xF0:
		if it.i+2 >= len(it.s) {
			it.i++
			return 0xFFFD, true
		}
		u := uint16(rune(c&0x0F)<<12 | rune(it.s[it.i+1]&0x3F)<<6 | rune(it.s[it.i+2]&0x3F))
		it.i += 3
		return u, true
	default:
		if it.i+3 >= len(it.s) {
			it.i++
			return 0xFFFD, true
		}
		r := rune(c&0x07)<<18 | rune(it.s[it.i+1]&0x3F)<<12 | rune(it.s[it.i+2]&0x3F)<<6 | rune(it.s[it.i+3]&0x3F) - 0x10000
		it.i += 4
		it.pend = uint16(0xDC00 + (r & 0x3FF))
		it.has = true
		return uint16(0xD800 + (r >> 10)), true
	}
}

// Units streams the UTF-16 code units of a WTF-8 string, as Compare and UnitAt walk it, without
// allocating.
type Units struct{ it u16iter }

// NewUnits starts a stream over s at byte offset off, which must begin a code point.
func NewUnits(s string, off int) Units { return Units{u16iter{s: s, i: off}} }

// Next is the next code unit, false at the end.
func (u *Units) Next() (uint16, bool) { return u.it.next() }

// IsASCII reports whether every byte of s is ASCII — the case where byte offsets and UTF-16
// code-unit offsets coincide, so string methods can work on the WTF-8 bytes directly.
func IsASCII(s string) bool {
	i := 0
	for ; i+8 <= len(s); i += 8 {
		b := s[i : i+8] // a fixed-length window: the eight loads fold into one (see indexHighSurrogate)
		w := uint64(b[0]) | uint64(b[1])<<8 | uint64(b[2])<<16 | uint64(b[3])<<24 |
			uint64(b[4])<<32 | uint64(b[5])<<40 | uint64(b[6])<<48 | uint64(b[7])<<56
		if w&0x8080808080808080 != 0 {
			return false
		}
	}
	for ; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// AppendValidUTF8 appends p to dst with each ill-formed sequence replaced by U+FFFD, one for each
// maximal subpart: the Encoding Standard's UTF-8 decode, which V8's String::NewFromUtf8 does. A
// surrogate's 3-byte form is ill-formed, so what it appends is UTF-8 (canonical WTF-8).
func AppendValidUTF8(dst, p []byte) []byte {
	for i := 0; i < len(p); {
		c := p[i]
		if c < utf8.RuneSelf {
			dst = append(dst, c)
			i++
			continue
		}
		n, lo, hi := seqLen(c)
		j := 1
		for ; j < n && i+j < len(p); j++ {
			b := p[i+j]
			if j == 1 && (b < lo || b > hi) || j > 1 && (b < 0x80 || b > 0xBF) {
				break
			}
		}
		if j == n {
			dst = append(dst, p[i:i+n]...)
		} else {
			dst = append(dst, "�"...)
		}
		i += j
	}
	return dst
}

// ReplaceSurrogates rewrites each lone surrogate of canonical WTF-8 b as U+FFFD, which is as long:
// b is then UTF-8.
func ReplaceSurrogates(b []byte) {
	for i := 0; i < len(b); {
		j := bytes.IndexByte(b[i:], 0xED)
		if j < 0 {
			return
		}
		i += j
		if i+2 < len(b) && b[i+1] >= 0xA0 {
			b[i], b[i+1], b[i+2] = 0xEF, 0xBF, 0xBD
			i += 3
			continue
		}
		i++
	}
}

// seqLen is a UTF-8 lead byte's sequence length and the range its second byte must fall in; n is 0
// for a byte that cannot start one.
func seqLen(c byte) (n int, lo, hi byte) {
	switch {
	case c >= 0xC2 && c <= 0xDF:
		return 2, 0x80, 0xBF
	case c == 0xE0:
		return 3, 0xA0, 0xBF
	case c >= 0xE1 && c <= 0xEC, c == 0xEE, c == 0xEF:
		return 3, 0x80, 0xBF
	case c == 0xED:
		return 3, 0x80, 0x9F
	case c == 0xF0:
		return 4, 0x90, 0xBF
	case c >= 0xF1 && c <= 0xF3:
		return 4, 0x80, 0xBF
	case c == 0xF4:
		return 4, 0x80, 0x8F
	}
	return 0, 0, 0
}

// UnitAt returns the UTF-16 code unit at index idx of WTF-8 bytes and whether idx is in range,
// without decoding the whole string. Zero-alloc; an O(idx) byte walk (with a direct index when the
// prefix is ASCII).
func UnitAt(s string, idx int) (uint16, bool) {
	if idx < 0 {
		return 0, false
	}
	it := u16iter{s: s}
	if idx < len(s) && s[idx] < 0x80 {
		// The unit at byte offset idx is ASCII; if every byte before it is too, offsets match.
		ascii := true
		for i := 0; i < idx; i++ {
			if s[i] >= 0x80 {
				ascii = false
				break
			}
		}
		if ascii {
			return uint16(s[idx]), true
		}
	}
	for {
		u, ok := it.next()
		if !ok {
			return 0, false
		}
		if idx == 0 {
			return u, true
		}
		idx--
	}
}

// Seek walks s from code unit u, at byte offset off where a code point starts, to the code point that
// holds unit to, forwards or backwards, and returns that code point's first unit and byte offset: to
// itself, or to-1 when to is the low half of a surrogate pair. A to past the end stops at the end, at
// the unit count and len(s). From the unit last read, a read of the next costs one step rather than a
// walk from the start.
func Seek(s string, u, off, to int) (int, int) {
	for u < to && off < len(s) {
		w, n := 1, 1
		switch c := s[off]; {
		case c < 0x80:
		case c < 0xE0:
			w = 2
		case c < 0xF0:
			w = 3
		default:
			w, n = 4, 2
		}
		if u+n > to {
			break
		}
		u, off = u+n, off+w
	}
	for u > to && off > 0 {
		off--
		for off > 0 && s[off]&0xC0 == 0x80 {
			off--
		}
		u--
		if s[off] >= 0xF0 {
			u--
		}
	}
	return u, off
}

// PointUnits is the code point that starts at byte offset off of s as code units: hi alone, or the
// high and low halves of a surrogate pair.
func PointUnits(s string, off int) (hi, lo uint16, pair bool) {
	it := u16iter{s: s, i: off}
	hi, _ = it.next()
	if it.has {
		return hi, it.pend, true
	}
	return hi, 0, false
}

// CountUnits returns the UTF-16 code-unit length of WTF-8 bytes without allocating, eight ASCII bytes
// at a time.
func CountUnits(s string) int {
	n := 0
	for i := 0; i < len(s); {
		if i+8 <= len(s) {
			b := s[i : i+8] // a fixed-length window: the eight loads fold into one (see IsASCII)
			w := uint64(b[0]) | uint64(b[1])<<8 | uint64(b[2])<<16 | uint64(b[3])<<24 |
				uint64(b[4])<<32 | uint64(b[5])<<40 | uint64(b[6])<<48 | uint64(b[7])<<56
			if w&0x8080808080808080 == 0 {
				i += 8
				n += 8
				continue
			}
		}
		switch c := s[i]; {
		case c < 0x80:
			i++
			n++
		case c < 0xE0:
			i += 2
			n++
		case c < 0xF0:
			i += 3
			n++
		default:
			i += 4
			n += 2
		}
	}
	return n
}
