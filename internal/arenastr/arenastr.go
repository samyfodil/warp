// Package arenastr is the string operations on the arena's string cells, shared by the JavaScript and
// Python runtimes. A string is a flat value.TagString cell, { u32 len | u32 cap | WTF-8 bytes }, whose
// Aux carries the ASCII state (value.StrAscii*) and the interned and canonical-numeric flags, or a
// value.TagConsString node { u32 len | left | right } that flattens in place on its first read.
//
// The operations read the bytes where they lie and write results straight into new cells: none builds
// a Go string. Allocation never collects, so a view taken after every flatten an operation needs stays
// valid until the operation returns. Indices are UTF-16 code units, as JavaScript counts them.
package arenastr

import (
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

const hdr = mem.StringHeaderSize

// IsCons reports whether ref is a cons node rather than a flat cell.
func IsCons(m *mem.Memory, ref uint32) bool {
	return m.Cell(mem.Ref(ref)).Tag == value.TagConsString
}

// Len is ref's length in bytes: a flat cell's live length, or a cons node's recorded total, which is
// an upper bound until the node flattens (a surrogate pair split across two leaves joins in 4 bytes,
// not 6).
func Len(m *mem.Memory, ref uint32) uint32 {
	if IsCons(m, ref) {
		return m.ReadU32(mem.Ref(ref), value.ConsLenOff)
	}
	return m.ReadU32(mem.Ref(ref), 0)
}

// Flatten returns a flat cell with ref's bytes: ref itself when it is flat, else the node's bytes,
// copied the first time it is read and cached in the node (left = the flat cell, right =
// value.ConsFlattened). The walk is iterative, so a rope a million nodes deep does not overflow the Go
// stack.
func Flatten(m *mem.Memory, ref uint32) (uint32, error) {
	if !IsCons(m, ref) {
		return ref, nil
	}
	if m.ReadU32(mem.Ref(ref), value.ConsRightOff) == value.ConsFlattened {
		return m.ReadU32(mem.Ref(ref), value.ConsLeftOff), nil
	}
	total := m.ReadU32(mem.Ref(ref), value.ConsLenOff)
	flat, err := m.AllocStringN(value.TagString, total, total)
	if err != nil {
		return 0, err
	}
	flatRef := uint32(flat)
	dst := m.Body(flat)[hdr:]
	off := uint32(0)
	var buf [64]uint32
	stack := append(buf[:0], ref)
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if IsCons(m, n) {
			// An interior node an earlier read flattened is a leaf now: its left is the flat cell and
			// its right the ConsFlattened sentinel, which must not be pushed as a ref.
			if m.ReadU32(mem.Ref(n), value.ConsRightOff) == value.ConsFlattened {
				n = m.ReadU32(mem.Ref(n), value.ConsLeftOff)
			} else {
				stack = append(stack, m.ReadU32(mem.Ref(n), value.ConsRightOff), m.ReadU32(mem.Ref(n), value.ConsLeftOff))
				continue
			}
		}
		ln := m.ReadU32(mem.Ref(n), 0)
		src := m.Body(mem.Ref(n))[hdr : hdr+int(ln)]
		// String identity is byte identity, so a lone high surrogate meeting a lone low one at a leaf
		// boundary is rewritten as the pair's 4-byte form. Every leaf is canonical, so a boundary is the
		// only place a pair can appear.
		if fix, join := wtf8.JoinPair(dst[:off], src); join {
			copy(dst[off-3:off+1], fix[:])
			off++
			src = src[3:]
		}
		copy(dst[off:], src)
		off += uint32(len(src))
	}
	if off != total {
		// A joined pair made the result shorter than the node's recorded length: the cell keeps the
		// spare room, its live length and the node's length become exact.
		m.WriteU32(flat, 0, off)
		m.WriteU32(mem.Ref(ref), value.ConsLenOff, off)
	}
	m.Barrier(mem.Ref(ref))
	m.WriteU32(mem.Ref(ref), value.ConsLeftOff, flatRef)
	m.WriteU32(mem.Ref(ref), value.ConsRightOff, value.ConsFlattened)
	if asciiKnown(m, ref) {
		setState(m, flatRef, value.StrAsciiYes)
	}
	return flatRef, nil
}

// View flattens ref and returns its bytes in place. The view aliases the arena: it serves a scan that
// ends before the next collection and must never be kept.
func View(m *mem.Memory, ref uint32) (string, error) {
	flat, err := Flatten(m, ref)
	if err != nil {
		return "", err
	}
	return m.ViewString(mem.Ref(flat)), nil
}

func asciiKnown(m *mem.Memory, ref uint32) bool {
	return m.Cell(mem.Ref(ref)).Aux&value.StrAsciiMask == value.StrAsciiYes
}

func setState(m *mem.Memory, ref uint32, st uint16) {
	c := m.Cell(mem.Ref(ref))
	c.Aux = (c.Aux &^ value.StrAsciiMask) | st
}

// ASCIIState is the flat cell's value.StrAscii state, settled by one scan the first time it is asked.
func ASCIIState(m *mem.Memory, flat uint32) uint16 {
	c := m.Cell(mem.Ref(flat))
	st := c.Aux & value.StrAsciiMask
	if st == value.StrAsciiUnknown {
		st = value.StrAsciiNo
		if wtf8.IsASCII(m.ViewString(mem.Ref(flat))) {
			st = value.StrAsciiYes
		}
		c.Aux = (c.Aux &^ value.StrAsciiMask) | st
	}
	return st
}

// SetASCII records a new cell's ASCII state from the bytes its maker wrote.
func SetASCII(m *mem.Memory, ref uint32, ascii bool) {
	st := value.StrAsciiNo
	if ascii {
		st = value.StrAsciiYes
	}
	setState(m, ref, st)
}

// IsASCII reports whether every byte of ref is ASCII, so that byte i is code unit i.
func IsASCII(m *mem.Memory, ref uint32) (bool, error) {
	if asciiKnown(m, ref) {
		return true, nil
	}
	flat, err := Flatten(m, ref)
	if err != nil {
		return false, err
	}
	return ASCIIState(m, flat) == value.StrAsciiYes, nil
}

func interned(m *mem.Memory, ref uint32) bool {
	c := m.Cell(mem.Ref(ref))
	return c.Tag == value.TagString && c.Aux&value.StrInterned != 0
}

// Equal reports whether a and b hold the same text. Two distinct interned cells never do.
func Equal(m *mem.Memory, a, b uint32) (bool, error) {
	if a == b {
		return true, nil
	}
	if interned(m, a) && interned(m, b) {
		return false, nil
	}
	// A cons node's length is only an upper bound, so the length screen waits for both to be flat.
	fa, err := Flatten(m, a)
	if err != nil {
		return false, err
	}
	fb, err := Flatten(m, b)
	if err != nil {
		return false, err
	}
	if fa == fb {
		return true, nil
	}
	if Len(m, fa) != Len(m, fb) {
		return false, nil
	}
	return m.ViewString(mem.Ref(fa)) == m.ViewString(mem.Ref(fb)), nil
}

// EqualString reports whether ref holds the text s.
func EqualString(m *mem.Memory, ref uint32, s string) (bool, error) {
	v, err := View(m, ref)
	return v == s, err
}

// Compare orders a and b by their UTF-16 code units (IsLessThan's string order): -1, 0 or +1.
func Compare(m *mem.Memory, a, b uint32) (int, error) {
	fa, err := Flatten(m, a)
	if err != nil {
		return 0, err
	}
	fb, err := Flatten(m, b)
	if err != nil {
		return 0, err
	}
	va, vb := m.ViewString(mem.Ref(fa)), m.ViewString(mem.Ref(fb))
	// Byte order is code point order, which is code unit order unless a supplementary character is
	// involved.
	if ASCIIState(m, fa) == value.StrAsciiYes || ASCIIState(m, fb) == value.StrAsciiYes ||
		!wtf8.HasSupplementary(va) && !wtf8.HasSupplementary(vb) {
		return strings.Compare(va, vb), nil
	}
	return wtf8.Compare(va, vb), nil
}

// Hash is the FNV-1a hash of ref's bytes, HashString's hash of its text.
func Hash(m *mem.Memory, ref uint32) (uint32, error) {
	v, err := View(m, ref)
	if err != nil {
		return 0, err
	}
	return HashString(v), nil
}

// HashString is the FNV-1a hash (32-bit) of s: the intern table's and the Map and Set tables' string
// hash, which the native kernels compute too.
func HashString(s string) uint32 {
	h := uint32(2166136261)
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	return h
}

// UnitLen is ref's length in UTF-16 code units. A cell (flat or cons) known to be ASCII answers from
// its byte length without a flatten; otherwise the state learned on the flat cell is recorded on ref
// too, so the next read is a byte count. A long string's count is kept at the string cursor.
func UnitLen(m *mem.Memory, ref uint32) (int, error) {
	if asciiKnown(m, ref) {
		return int(Len(m, ref)), nil
	}
	flat, err := Flatten(m, ref)
	if err != nil {
		return 0, err
	}
	if ASCIIState(m, flat) == value.StrAsciiYes {
		if flat != ref {
			setState(m, ref, value.StrAsciiYes)
		}
		return int(Len(m, flat)), nil
	}
	v := m.ViewString(mem.Ref(flat))
	if len(v) < mem.StrCursorMin {
		return wtf8.CountUnits(v), nil
	}
	c := cursorOn(m, flat, v)
	if n := uint32(c[2]); n != 0 {
		return int(n), nil
	}
	n := wtf8.CountUnits(v)
	c[2] = uint64(n)
	return n, nil
}

// UnitAt is the code unit at index i of ref, false when i is out of range. A long string is walked
// from the code point last read in it, at the string cursor, or from its start when that is nearer,
// so that reading its units in order costs a step each.
func UnitAt(m *mem.Memory, ref uint32, i int) (uint16, bool, error) {
	flat, err := Flatten(m, ref)
	if err != nil {
		return 0, false, err
	}
	v := m.ViewString(mem.Ref(flat))
	if ASCIIState(m, flat) == value.StrAsciiYes {
		if i < 0 || i >= len(v) {
			return 0, false, nil
		}
		return uint16(v[i]), true, nil
	}
	if i < 0 {
		return 0, false, nil
	}
	if len(v) < mem.StrCursorMin {
		u, ok := wtf8.UnitAt(v, i)
		return u, ok, nil
	}
	c := cursorOn(m, flat, v)
	u, off := int(uint32(c[1])), int(c[1]>>32)
	if i < u && i < u-i {
		u, off = 0, 0
	}
	u, off = wtf8.Seek(v, u, off, i)
	c[1] = uint64(u) | uint64(off)<<32
	if off >= len(v) {
		return 0, false, nil
	}
	hi, lo, pair := wtf8.PointUnits(v, off)
	if u == i {
		return hi, true, nil
	}
	return lo, pair, nil
}

// cursorOn is the string cursor, moved to flat cell flat of bytes v from its start unless it is
// there already. It is valid until the next allocation.
func cursorOn(m *mem.Memory, flat uint32, v string) *[3]uint64 {
	c := m.StrCursor()
	if key := uint64(flat) | uint64(len(v))<<32; c[0] != key {
		*c = [3]uint64{key, 0, 0}
	}
	return c
}

// unitOffset is the byte offset in s of code unit u: mid when u is the low half of a surrogate pair,
// whose 4 bytes then start at off. A u past the end answers len(s).
func unitOffset(s string, u int) (off int, mid bool) {
	for off < len(s) && u > 0 {
		c := s[off]
		switch {
		case c < 0x80:
			off++
			u--
		case c < 0xE0:
			off += 2
			u--
		case c < 0xF0:
			off += 3
			u--
		default:
			if u == 1 {
				return off, true
			}
			off += 4
			u -= 2
		}
	}
	return min(off, len(s)), false
}

// unitsAt reports whether the code units of n start where it stands.
func unitsAt(it wtf8.Units, n string) bool {
	nt := wtf8.NewUnits(n, 0)
	for {
		nu, ok := nt.Next()
		if !ok {
			return true
		}
		hu, ok := it.Next()
		if !ok || hu != nu {
			return false
		}
	}
}

// unitsFrom is a stream over s from code unit u.
func unitsFrom(s string, u int) wtf8.Units {
	off, mid := unitOffset(s, u)
	it := wtf8.NewUnits(s, off)
	if mid {
		it.Next()
	}
	return it
}

// byteSearchable reports whether a byte match of needle in a canonical haystack is exactly a code unit
// match: the needle neither starts with a lone low surrogate nor ends with a lone high one, either of
// which can match half of a pair the haystack spells in 4 bytes.
func byteSearchable(n string) bool {
	return !wtf8.StartsWithLowSurrogate(n) && !wtf8.EndsWithHighSurrogate(n)
}

type pair struct {
	h, n        string
	hLen, nLen  int
	hASCII, nOK bool
}

// views flattens both strings and views them, with their unit lengths.
func views(m *mem.Memory, hay, needle uint32) (p pair, err error) {
	fh, err := Flatten(m, hay)
	if err != nil {
		return p, err
	}
	fn, err := Flatten(m, needle)
	if err != nil {
		return p, err
	}
	p.h, p.n = m.ViewString(mem.Ref(fh)), m.ViewString(mem.Ref(fn))
	p.hASCII = ASCIIState(m, fh) == value.StrAsciiYes
	nASCII := ASCIIState(m, fn) == value.StrAsciiYes
	p.hLen, p.nLen = len(p.h), len(p.n)
	if !p.hASCII {
		p.hLen = wtf8.CountUnits(p.h)
	}
	if !nASCII {
		p.nLen = wtf8.CountUnits(p.n)
	}
	// A needle with a non-ASCII byte never occurs in an ASCII haystack.
	p.nOK = nASCII || !p.hASCII
	return p, nil
}

// IndexOf is the first code unit index at or after from (clamped to the string) where needle occurs
// in hay, or -1: String.prototype.indexOf.
func IndexOf(m *mem.Memory, hay, needle uint32, from int) (int, error) {
	p, err := views(m, hay, needle)
	if err != nil {
		return -1, err
	}
	from = max(0, min(from, p.hLen))
	if p.nLen == 0 {
		return from, nil
	}
	if !p.nOK || from+p.nLen > p.hLen {
		return -1, nil
	}
	if p.hASCII {
		if i := strings.Index(p.h[from:], p.n); i >= 0 {
			return from + i, nil
		}
		return -1, nil
	}
	if byteSearchable(p.n) {
		off, mid := unitOffset(p.h, from)
		if mid {
			off += 4
			from++
		}
		i := strings.Index(p.h[off:], p.n)
		if i < 0 {
			return -1, nil
		}
		return from + wtf8.CountUnits(p.h[off:off+i]), nil
	}
	it := unitsFrom(p.h, from)
	for u := from; u+p.nLen <= p.hLen; u++ {
		if unitsAt(it, p.n) {
			return u, nil
		}
		it.Next()
	}
	return -1, nil
}

// LastIndexOf is the last code unit index at or before from (clamped to the string) where needle
// occurs in hay, or -1: String.prototype.lastIndexOf. A non-ASCII haystack is compared unit by unit
// from its start, O(len(hay)*len(needle)) at worst.
func LastIndexOf(m *mem.Memory, hay, needle uint32, from int) (int, error) {
	p, err := views(m, hay, needle)
	if err != nil {
		return -1, err
	}
	from = max(0, min(from, p.hLen-p.nLen))
	if !p.nOK || p.nLen > p.hLen {
		return -1, nil
	}
	if p.hASCII {
		return strings.LastIndex(p.h[:from+p.nLen], p.n), nil
	}
	last := -1
	it := wtf8.NewUnits(p.h, 0)
	for u := 0; u <= from; u++ {
		if unitsAt(it, p.n) {
			last = u
		}
		it.Next()
	}
	return last, nil
}

// Includes reports whether needle occurs in hay at or after from.
func Includes(m *mem.Memory, hay, needle uint32, from int) (bool, error) {
	i, err := IndexOf(m, hay, needle, from)
	return i >= 0, err
}

// StartsWith reports whether needle occurs in hay at code unit pos (clamped to the string):
// String.prototype.startsWith.
func StartsWith(m *mem.Memory, hay, needle uint32, pos int) (bool, error) {
	p, err := views(m, hay, needle)
	if err != nil {
		return false, err
	}
	pos = max(0, min(pos, p.hLen))
	if !p.nOK || pos+p.nLen > p.hLen {
		return false, nil
	}
	if p.hASCII {
		return p.h[pos:pos+p.nLen] == p.n, nil
	}
	return unitsAt(unitsFrom(p.h, pos), p.n), nil
}

// EndsWith reports whether needle ends in hay at code unit end (clamped to the string):
// String.prototype.endsWith.
func EndsWith(m *mem.Memory, hay, needle uint32, end int) (bool, error) {
	p, err := views(m, hay, needle)
	if err != nil {
		return false, err
	}
	end = max(0, min(end, p.hLen))
	start := end - p.nLen
	if !p.nOK || start < 0 {
		return false, nil
	}
	if p.hASCII {
		return p.h[start:end] == p.n, nil
	}
	return unitsAt(unitsFrom(p.h, start), p.n), nil
}
