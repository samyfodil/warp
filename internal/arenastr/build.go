package arenastr

import (
	"encoding/binary"
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// alloc is a new flat cell of n bytes for the caller to fill, frozen (cap == len).
func alloc(m *mem.Memory, n int) (uint32, []byte, error) {
	ref, err := m.AllocStringN(value.TagString, uint32(n), uint32(n))
	if err != nil {
		return 0, nil, err
	}
	return uint32(ref), m.Body(ref)[hdr : hdr+n], nil
}

// FromBytes is a new cell holding b, its ASCII state settled.
func FromBytes(m *mem.Memory, b []byte) (uint32, error) {
	ref, dst, err := alloc(m, len(b))
	if err != nil {
		return 0, err
	}
	copy(dst, b)
	SetASCII(m, ref, asciiBytes(dst))
	return ref, nil
}

func asciiBytes(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 {
			return false
		}
	}
	return true
}

// appendUnit3 writes the 3-byte form of a lone surrogate u.
func appendUnit3(b []byte, u uint16) []byte {
	return append(b, 0xE0|byte(u>>12), 0x80|byte(u>>6)&0x3F, 0x80|byte(u)&0x3F)
}

// pairUnits is the high and low surrogate of the 4-byte sequence s[0:4].
func pairUnits(s string) (hi, lo uint16) {
	r := rune(s[0]&0x07)<<18 | rune(s[1]&0x3F)<<12 | rune(s[2]&0x3F)<<6 | rune(s[3]&0x3F) - 0x10000
	return uint16(0xD800 + r>>10), uint16(0xDC00 + r&0x3FF)
}

// Slice is a new cell with code units [lo, hi) of ref, both clamped to the string; a bound inside a
// surrogate pair leaves that half as a lone surrogate.
func Slice(m *mem.Memory, ref uint32, lo, hi int) (uint32, error) {
	flat, err := Flatten(m, ref)
	if err != nil {
		return 0, err
	}
	s := m.ViewString(mem.Ref(flat))
	ascii := ASCIIState(m, flat) == value.StrAsciiYes
	n := len(s)
	if !ascii {
		n = wtf8.CountUnits(s)
	}
	lo, hi = max(0, min(lo, n)), max(0, min(hi, n))
	if lo == 0 && hi == n {
		return ref, nil
	}
	if hi < lo {
		hi = lo
	}
	if ascii {
		out, dst, err := alloc(m, hi-lo)
		if err != nil {
			return 0, err
		}
		copy(dst, m.ViewString(mem.Ref(flat))[lo:hi])
		setState(m, out, value.StrAsciiYes)
		return out, nil
	}
	if lo == hi {
		out, _, err := alloc(m, 0)
		if err == nil {
			setState(m, out, value.StrAsciiYes)
		}
		return out, err
	}
	offL, midL := unitOffset(s, lo)
	offH, midH := unitOffset(s, hi)
	size := offH - offL
	if midL {
		size += 3 - 4 // the low half alone, then what follows the pair
	}
	if midH {
		size += 3
	}
	out, dst, err := alloc(m, size)
	if err != nil {
		return 0, err
	}
	s = m.ViewString(mem.Ref(flat))
	b := dst[:0]
	start := offL
	if midL {
		_, low := pairUnits(s[offL:])
		b = appendUnit3(b, low)
		start = offL + 4
	}
	b = append(b, s[start:offH]...)
	if midH {
		high, _ := pairUnits(s[offH:])
		b = appendUnit3(b, high)
	}
	SetASCII(m, out, asciiBytes(b))
	return out, nil
}

// Concat is a new flat cell with a's text then b's, a pair split across the seam joined.
func Concat(m *mem.Memory, a, b uint32) (uint32, error) {
	fa, err := Flatten(m, a)
	if err != nil {
		return 0, err
	}
	fb, err := Flatten(m, b)
	if err != nil {
		return 0, err
	}
	var bl Builder
	bl.Init(m)
	if err := bl.Grow(int(Len(m, fa) + Len(m, fb))); err != nil {
		return 0, err
	}
	if err := bl.WriteRef(fa); err != nil {
		return 0, err
	}
	if err := bl.WriteRef(fb); err != nil {
		return 0, err
	}
	return bl.Finish()
}

// A Builder writes a string straight into an arena cell, growing it by doubling. The cell is
// unrooted until Finish returns it, which holds because allocation never collects; a builder must
// not be kept across a collection.
type Builder struct {
	m     *mem.Memory
	ref   uint32
	n     int
	cap   int
	ascii bool
}

// Init starts an empty builder over m.
func (b *Builder) Init(m *mem.Memory) { *b = Builder{m: m, ascii: true} }

// Len is the number of bytes written.
func (b *Builder) Len() int { return b.n }

func (b *Builder) bytes() []byte { return b.m.Body(mem.Ref(b.ref))[hdr : hdr+b.cap] }

// Grow makes room for n more bytes.
func (b *Builder) Grow(n int) error {
	if b.n+n <= b.cap && b.ref != 0 {
		return nil
	}
	c := max(2*b.cap, b.n+n, 16)
	ref, err := b.m.AllocStringN(value.TagString, 0, uint32(c))
	if err != nil {
		return err
	}
	if b.ref != 0 {
		copy(b.m.Body(ref)[hdr:], b.bytes()[:b.n])
	}
	b.ref, b.cap = uint32(ref), c
	return nil
}

// WriteString appends s, which may be a view of the arena.
func (b *Builder) WriteString(s string) error { return b.write(s) }

// Write appends p.
func (b *Builder) Write(p []byte) error { return b.write(unsafe.String(unsafe.SliceData(p), len(p))) }

func (b *Builder) write(s string) error {
	if err := b.Grow(len(s)); err != nil {
		return err
	}
	dst := b.bytes()
	old := b.n
	copy(dst[old:], s)
	b.n += len(s)
	if b.ascii {
		b.ascii = asciiBytes(dst[old:b.n])
	}
	if fix, join := wtf8.JoinPair(dst[:old], dst[old:b.n]); join {
		copy(dst[old-3:old+1], fix[:])
		copy(dst[old+1:], dst[old+3:b.n])
		b.n -= 2
	}
	return nil
}

// WriteRef appends the text of the string cell ref.
func (b *Builder) WriteRef(ref uint32) error {
	flat, err := Flatten(b.m, ref)
	if err != nil {
		return err
	}
	if err := b.Grow(int(Len(b.m, flat))); err != nil {
		return err
	}
	return b.WriteString(b.m.ViewString(mem.Ref(flat)))
}

// WriteByte appends one ASCII byte.
func (b *Builder) WriteByte(c byte) error {
	if err := b.Grow(1); err != nil {
		return err
	}
	b.bytes()[b.n] = c
	b.n++
	if c >= 0x80 {
		b.ascii = false
	}
	return nil
}

// WriteUnit appends one UTF-16 code unit; a low surrogate after a high one joins it into a pair.
func (b *Builder) WriteUnit(u uint16) error {
	var tmp [3]byte
	switch {
	case u < 0x80:
		return b.WriteByte(byte(u))
	case u < 0x800:
		tmp[0], tmp[1] = 0xC0|byte(u>>6), 0x80|byte(u)&0x3F
		return b.Write(tmp[:2])
	}
	return b.Write(appendUnit3(tmp[:0], u))
}

// WriteSlice appends code units [lo, hi) of ref, both clamped to the string; a bound inside a
// surrogate pair writes that half as a lone surrogate.
func (b *Builder) WriteSlice(ref uint32, lo, hi int) error {
	flat, err := Flatten(b.m, ref)
	if err != nil {
		return err
	}
	if ASCIIState(b.m, flat) == value.StrAsciiYes {
		n := int(Len(b.m, flat))
		lo, hi = max(0, min(lo, n)), max(0, min(hi, n))
		if hi <= lo {
			return nil
		}
		if err := b.Grow(hi - lo); err != nil {
			return err
		}
		return b.WriteString(b.m.ViewString(mem.Ref(flat))[lo:hi])
	}
	if hi <= max(lo, 0) {
		return nil
	}
	s := b.m.ViewString(mem.Ref(flat))
	offL, midL := unitOffset(s, max(lo, 0))
	offH, midH := unitOffset(s, hi)
	if err := b.Grow(offH - offL + 6); err != nil {
		return err
	}
	s = b.m.ViewString(mem.Ref(flat))
	if midL {
		_, low := pairUnits(s[offL:])
		if err := b.WriteUnit(low); err != nil {
			return err
		}
		offL += 4
	}
	if err := b.WriteString(s[offL:offH]); err != nil {
		return err
	}
	if midH {
		high, _ := pairUnits(s[offH:])
		return b.WriteUnit(high)
	}
	return nil
}

// Finish freezes the cell (cap == len) and returns it. The builder is empty afterwards.
func (b *Builder) Finish() (uint32, error) {
	if b.ref == 0 {
		if err := b.Grow(0); err != nil {
			return 0, err
		}
	}
	body := b.m.Body(mem.Ref(b.ref))
	binary.LittleEndian.PutUint32(body[0:4], uint32(b.n))
	binary.LittleEndian.PutUint32(body[4:8], uint32(b.n))
	ref := b.ref
	SetASCII(b.m, ref, b.ascii)
	b.Init(b.m)
	return ref, nil
}

// FromUnit is a new cell holding the one code unit u.
func FromUnit(m *mem.Memory, u uint16) (uint32, error) {
	var b Builder
	b.Init(m)
	if err := b.WriteUnit(u); err != nil {
		return 0, err
	}
	return b.Finish()
}

// FromNumber is a new cell with Number::toString(f).
func FromNumber(m *mem.Memory, f float64) (uint32, error) {
	var buf [32]byte
	d := value.AppendNumber(buf[:0], f)
	ref, dst, err := alloc(m, len(d))
	if err != nil {
		return 0, err
	}
	copy(dst, d)
	setState(m, ref, value.StrAsciiYes)
	return ref, nil
}

// ToNumber is StringToNumber of ref's text.
func ToNumber(m *mem.Memory, ref uint32) (float64, error) {
	v, err := View(m, ref)
	if err != nil {
		return 0, err
	}
	return value.ParseNumber(v), nil
}

// Trim is ref without its leading (start) and trailing (end) JavaScript white space and line
// terminators: ref itself when there are none.
func Trim(m *mem.Memory, ref uint32, start, end bool) (uint32, error) {
	flat, err := Flatten(m, ref)
	if err != nil {
		return 0, err
	}
	s := m.ViewString(mem.Ref(flat))
	lo, hi := 0, len(s)
	for start && lo < hi {
		r, n := wtf8.DecodeRuneInString(s[lo:])
		if !value.IsJSWhiteSpace(r) {
			break
		}
		lo += n
	}
	for end && hi > lo {
		i := hi - 1
		for i > lo && s[i]&0xC0 == 0x80 {
			i--
		}
		r, _ := wtf8.DecodeRuneInString(s[i:hi])
		if !value.IsJSWhiteSpace(r) {
			break
		}
		hi = i
	}
	if lo == 0 && hi == len(s) {
		return ref, nil
	}
	out, dst, err := alloc(m, hi-lo)
	if err != nil {
		return 0, err
	}
	copy(dst, m.ViewString(mem.Ref(flat))[lo:hi])
	SetASCII(m, out, ASCIIState(m, flat) == value.StrAsciiYes || asciiBytes(dst))
	return out, nil
}

// ASCIICase maps every ASCII letter of ref to lower case (upper false) or upper case (true): ref itself
// when nothing changes. ok is false when ref is not all ASCII, which needs the full Unicode mapping.
func ASCIICase(m *mem.Memory, ref uint32, upper bool) (out uint32, ok bool, err error) {
	flat, err := Flatten(m, ref)
	if err != nil {
		return 0, false, err
	}
	if ASCIIState(m, flat) != value.StrAsciiYes {
		return 0, false, nil
	}
	lo, hi := byte('A'), byte('Z')
	if upper {
		lo, hi = 'a', 'z'
	}
	s := m.ViewString(mem.Ref(flat))
	first := -1
	for i := 0; i < len(s); i++ {
		if s[i] >= lo && s[i] <= hi {
			first = i
			break
		}
	}
	if first < 0 {
		return ref, true, nil
	}
	out, dst, err := alloc(m, len(s))
	if err != nil {
		return 0, false, err
	}
	s = m.ViewString(mem.Ref(flat))
	copy(dst, s[:first])
	for i := first; i < len(s); i++ {
		c := s[i]
		if c >= lo && c <= hi {
			c ^= 0x20
		}
		dst[i] = c
	}
	setState(m, out, value.StrAsciiYes)
	return out, true, nil
}
