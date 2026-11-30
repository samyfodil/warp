package runtime

import (
	"strings"
	"unicode/utf8"
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// A str is held as generalized UTF-8 (docs/56 §7.50): UTF-8, plus a lone surrogate in the 3-byte
// form UTF-8 forbids, the bytes the JS side's WTF-8 uses for one. Unlike JS, two surrogates side by
// side stay two code points; nothing here joins them. These stand in for Go's rune decoding, which
// reads a surrogate's three bytes as three U+FFFD.

func isSurrogate(c rune) bool { return c >= 0xd800 && c <= 0xdfff }

// plainUTF8 reports that s holds no surrogate, so Go's own decoding reads it right: every
// surrogate starts with 0xED.
func plainUTF8(s string) bool { return strings.IndexByte(s, 0xed) < 0 }

func decodeRune(s string) (rune, int) { return wtf8.DecodeRuneInString(s) }

func decodeLastRune(s string) (rune, int) {
	if n := len(s); n >= 3 {
		if c, k := wtf8.DecodeRuneInString(s[n-3:]); k == 3 && isSurrogate(c) {
			return c, 3
		}
	}
	return utf8.DecodeLastRuneInString(s)
}

func runes(s string) []rune {
	if plainUTF8(s) {
		return []rune(s)
	}
	out := make([]rune, 0, len(s))
	for i := 0; i < len(s); {
		c, n := decodeRune(s[i:])
		out = append(out, c)
		i += n
	}
	return out
}

func runeCount(s string) int {
	if plainUTF8(s) {
		return utf8.RuneCountInString(s)
	}
	k := 0
	for i := 0; i < len(s); k++ {
		_, n := decodeRune(s[i:])
		i += n
	}
	return k
}

func appendRune(b []byte, c rune) []byte {
	if isSurrogate(c) {
		return append(b, 0xed, 0x80|byte(c>>6&0x3f), 0x80|byte(c&0x3f))
	}
	return utf8.AppendRune(b, c)
}

func writeRune(sb *strings.Builder, c rune) {
	if isSurrogate(c) {
		sb.Write([]byte{0xed, 0x80 | byte(c>>6&0x3f), 0x80 | byte(c&0x3f)})
		return
	}
	sb.WriteRune(c)
}

func runeString(c rune) string {
	if isSurrogate(c) {
		return string(appendRune(nil, c))
	}
	return string(c)
}

func runeStr(rs []rune) string {
	b := make([]byte, 0, len(rs))
	for _, c := range rs {
		b = appendRune(b, c)
	}
	return string(b)
}

// mapRunes is strings.Map for a str: f sees every code point, a surrogate included, and a
// negative result drops it.
func mapRunes(f func(rune) rune, s string) string {
	if plainUTF8(s) {
		return strings.Map(f, s)
	}
	var sb strings.Builder
	for i := 0; i < len(s); {
		c, n := decodeRune(s[i:])
		i += n
		if m := f(c); m >= 0 {
			writeRune(&sb, m)
		}
	}
	return sb.String()
}

// warningsReady reports whether a warning can go to the warnings module: it is loaded, or the
// import system is up to load it (a warning during importlib's own bootstrap has nowhere to go).
func (r *Runtime) warningsReady() bool {
	_, loaded := r.modules["warnings"]
	return loaded || r.importlibReady
}

// warn is PyErr_WarnEx(category, msg, 1).
func (r *Runtime) warn(category, msg string) error { return r.warnGo(category, msg, Value{}) }

// warnGo is PyErr_WarnEx, and PyErr_ResourceWarning with a source: from the calling frame.
func (r *Runtime) warnGo(category, msg string, source Value) error {
	if _, ok := r.modules["sys"]; !ok {
		return nil
	}
	mark := len(r.roots)
	defer r.dropRoots(mark)
	m, err := r.newStr(msg)
	if err != nil {
		return err
	}
	r.hold(m)
	return r.doWarn(m, typeValue(typeIDs[category]), 1, source, nil)
}

// strText reads a str's code points: from its own bytes when they are all ASCII (the cell's ASCII
// state), else from cps, a ref-free arena cell of them as uint32s a long string keeps in strTexts,
// else from rs, decoded for this use only.
type strText struct {
	ref   mem.Ref
	n     int
	ascii bool
	cps   mem.Ref
	rs    []rune
}

func (t strText) len() int { return t.n }

// strTextMin and strTextMax bound the cells of code points kept for non-ASCII strings (strTexts): a
// program that walks a long string by index, slice or regex position decodes it once, and a huge
// one does not spend the arena on it.
const (
	strTextMin = 64
	strTextMax = 1 << 24
)

// strTextOf is the text of str cell ref.
func (r *Runtime) strTextOf(ref mem.Ref) strText {
	if ref == 0 || r.heap.StrASCIIState(uint32(ref)) == value.StrAsciiYes {
		return strText{ref: ref, n: len(r.m.ViewString(ref)), ascii: true}
	}
	for _, t := range r.strTexts {
		if t.ref == ref {
			return t
		}
	}
	rs := runes(r.m.ViewString(ref))
	t := strText{ref: ref, n: len(rs), rs: rs}
	if len(rs)*4 < strTextMin || len(rs)*4 > strTextMax {
		return t
	}
	cps, err := r.m.AllocStringN(value.TagString, uint32(4*len(rs)), uint32(4*len(rs)))
	if err != nil {
		return t
	}
	copy(unsafe.Slice((*rune)(unsafe.Pointer(&r.m.Body(cps)[mem.StringHeaderSize])), len(rs)), rs)
	t.cps, t.rs = cps, nil
	r.strTexts[r.strTextNext] = t
	r.strTextNext = (r.strTextNext + 1) % len(r.strTexts)
	return t
}

// bytes is an ASCII string's bytes, a view of its cell: read it before the next collection.
func (t strText) bytes(r *Runtime) []byte {
	s := r.m.ViewString(t.ref)
	return unsafe.Slice(unsafe.StringData(s), len(s))
}

// runes is a non-ASCII string's code points: a view of its kept cell (read before the next
// collection), or the ones decoded for this use.
func (t strText) runes(r *Runtime) []rune {
	if t.cps == 0 {
		return t.rs
	}
	return unsafe.Slice((*rune)(unsafe.Pointer(&r.m.Body(t.cps)[mem.StringHeaderSize])), t.n)
}

// at is code point i.
func (t strText) at(r *Runtime, i int) rune {
	if t.ascii {
		return rune(t.bytes(r)[i])
	}
	return t.runes(r)[i]
}
