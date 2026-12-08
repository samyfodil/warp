package runtime

import (
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// bytes and bytearray are docs/56 §7.16: bytes is a str cell of raw bytes; a bytearray is a JS
// ArrayBuffer's shape (§7.44 step 9), an object cell whose internal cell is a resizable
// TagArrayBuffer whose max byte length is its room, replaced by a larger one when it outgrows it.

func isBytesLike(v Value) bool { return v.Kind == model.KBytes || v.Kind == model.KByteArray }

func (r *Runtime) baData(ref mem.Ref) mem.Ref { return mem.Ref(r.heap.ObjInternal(uint32(ref))) }

// bytesOf is the content of a bytes or bytearray.
func (r *Runtime) bytesOf(v Value) string {
	if v.Kind == model.KByteArray {
		ab := r.baData(mem.Ref(v.Payload))
		n := int(r.m.ReadU32(ab, value.ABByteLenOff))
		return string(r.m.Body(ab)[value.ABDataOff : value.ABDataOff+n])
	}
	return r.m.ReadString(mem.Ref(v.Payload))
}

func (r *Runtime) newBytes(s string) (Value, error) {
	if s == "" && r.emptyBytes.Kind != 0 {
		return r.emptyBytes, nil
	}
	ref, err := r.m.AllocString(value.TagString, s, uint32(len(s)))
	if err != nil {
		return Value{}, err
	}
	v := r.held(Value{Kind: model.KBytes, Payload: uint64(ref)})
	if s == "" {
		r.emptyBytes = v
	}
	return v, nil
}

func (r *Runtime) newByteArray(s string) (Value, error) {
	obj, err := r.heap.NewObject(value.ObjEntriesOff, 0)
	if err != nil {
		return Value{}, err
	}
	v := r.held(Value{Kind: model.KByteArray, Payload: uint64(obj)})
	return v, r.baStore(mem.Ref(obj), s)
}

// newBytesKind makes a bytes or a bytearray, as kind says.
func (r *Runtime) newBytesKind(kind uint64, s string) (Value, error) {
	if kind == model.KByteArray {
		return r.newByteArray(s)
	}
	return r.newBytes(s)
}

// newByteArrayN makes bytearray(n): n zero bytes, made in the arena.
func (r *Runtime) newByteArrayN(n int) (Value, error) {
	obj, err := r.heap.NewObject(value.ObjEntriesOff, 0)
	if err != nil {
		return Value{}, err
	}
	v := r.held(Value{Kind: model.KByteArray, Payload: uint64(obj)})
	_, err = r.baSized(mem.Ref(obj), n)
	return v, err
}

// newBytesPrefix makes a bytes of a bytearray's first n bytes, copied within the arena.
func (r *Runtime) newBytesPrefix(ba mem.Ref, n int) (Value, error) {
	if n == 0 {
		return r.newBytes("")
	}
	ref, err := r.m.AllocStringN(value.TagString, uint32(n), uint32(n))
	if err != nil {
		return Value{}, err
	}
	copy(r.m.StringBytes(ref), r.m.Body(r.baData(ba))[value.ABDataOff:value.ABDataOff+n])
	return r.held(Value{Kind: model.KBytes, Payload: uint64(ref)}), nil
}

// baStore replaces a bytearray's content.
func (r *Runtime) baStore(ref mem.Ref, s string) error {
	d, err := r.baSized(ref, len(s))
	if err != nil {
		return err
	}
	copy(r.m.Body(d)[value.ABDataOff:], s)
	return nil
}

// baSized gives a bytearray n bytes of content, in its buffer when they fit, else in a new one with
// at least twice the room, and returns the buffer. Writing them is the caller's: a new buffer's are
// zero, the old buffer's what they were.
func (r *Runtime) baSized(ref mem.Ref, n int) (mem.Ref, error) {
	d := r.baData(ref)
	if d != 0 && n != int(r.m.ReadU32(d, value.ABByteLenOff)) {
		if err := r.resizeCheck(Value{Kind: model.KByteArray, Payload: uint64(ref)}); err != nil {
			return 0, err
		}
	}
	room := 0
	if d != 0 {
		room = int(r.m.ReadU32(d, value.ABMaxByteLenOff))
	}
	if d == 0 || n > room {
		room = max(n, 2*room, 8)
		nd, err := r.m.Alloc(value.TagArrayBuffer, uint32(value.ABDataOff+room))
		if err != nil {
			return 0, err
		}
		r.m.WriteU32(nd, value.ABFlagsOff, value.ABResizable)
		r.m.WriteU32(nd, value.ABMaxByteLenOff, uint32(room))
		r.heap.SetInternal(uint32(ref), uint32(nd))
		d = nd
	}
	r.m.WriteU32(d, value.ABByteLenOff, uint32(n))
	return d, nil
}

// baLen is a bytearray's length.
func (r *Runtime) baLen(ref mem.Ref) int {
	d := r.baData(ref)
	if d == 0 {
		return 0
	}
	return int(r.m.ReadU32(d, value.ABByteLenOff))
}

// baSlice copies bytes lo to hi of a bytearray out of the arena.
func (r *Runtime) baSlice(ref mem.Ref, lo, hi int) []byte {
	d := r.baData(ref)
	if d == 0 || lo >= hi {
		return nil
	}
	return append([]byte(nil), r.m.Body(d)[value.ABDataOff+lo:value.ABDataOff+hi]...)
}

// baReserve makes room for n bytes in a bytearray's buffer, keeping its content: a new buffer with
// at least twice the room when it does not fit, as list growth does.
func (r *Runtime) baReserve(ref mem.Ref, n int) (mem.Ref, error) {
	d := r.baData(ref)
	room := 0
	if d != 0 {
		room = int(r.m.ReadU32(d, value.ABMaxByteLenOff))
	}
	if d != 0 && n <= room {
		return d, nil
	}
	old := r.baSlice(ref, 0, r.baLen(ref))
	room = max(n, 2*room, 8)
	nd, err := r.m.Alloc(value.TagArrayBuffer, uint32(value.ABDataOff+room))
	if err != nil {
		return 0, err
	}
	r.m.WriteU32(nd, value.ABFlagsOff, value.ABResizable)
	r.m.WriteU32(nd, value.ABMaxByteLenOff, uint32(room))
	copy(r.m.Body(nd)[value.ABDataOff:], old)
	r.m.WriteU32(nd, value.ABByteLenOff, uint32(len(old)))
	r.heap.SetInternal(uint32(ref), uint32(nd))
	return nd, nil
}

// baWriteAt writes data into a bytearray at pos, zero-filling up to pos and growing it as needed: the
// in-place write BytesIO and StringIO build on, amortized O(len(data)).
func (r *Runtime) baWriteAt(ref mem.Ref, pos int, data []byte) error {
	n := r.baLen(ref)
	end := max(n, pos+len(data))
	if end != n {
		if err := r.resizeCheck(Value{Kind: model.KByteArray, Payload: uint64(ref)}); err != nil {
			return err
		}
	}
	d, err := r.baReserve(ref, end)
	if err != nil {
		return err
	}
	body := r.m.Body(d)[value.ABDataOff:]
	clear(body[n:max(n, pos)])
	copy(body[pos:], data)
	r.m.WriteU32(d, value.ABByteLenOff, uint32(end))
	return nil
}

// baTruncate shortens a bytearray to n bytes.
func (r *Runtime) baTruncate(ref mem.Ref, n int) error {
	if n >= r.baLen(ref) {
		return nil
	}
	if err := r.resizeCheck(Value{Kind: model.KByteArray, Payload: uint64(ref)}); err != nil {
		return err
	}
	r.m.WriteU32(r.baData(ref), value.ABByteLenOff, uint32(n))
	return nil
}

func bytesRepr(s string) string {
	q := byte('\'')
	if strings.IndexByte(s, '\'') >= 0 && strings.IndexByte(s, '"') < 0 {
		q = '"'
	}
	var sb strings.Builder
	sb.WriteByte('b')
	sb.WriteByte(q)
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == q || c == '\\':
			sb.WriteByte('\\')
			sb.WriteByte(c)
		case c == '\t':
			sb.WriteString(`\t`)
		case c == '\n':
			sb.WriteString(`\n`)
		case c == '\r':
			sb.WriteString(`\r`)
		case c < 0x20 || c >= 0x7f:
			fmt.Fprintf(&sb, `\x%02x`, c)
		default:
			sb.WriteByte(c)
		}
	}
	sb.WriteByte(q)
	return sb.String()
}

func (r *Runtime) bytesReprOf(v Value) string {
	if v.Kind == model.KByteArray {
		return "bytearray(" + bytesRepr(r.bytesOf(v)) + ")"
	}
	return bytesRepr(r.bytesOf(v))
}

// byteValue is an int that must fit a byte.
func (r *Runtime) byteValue(v Value) (byte, error) {
	v, err := r.toIndex(v)
	if err != nil {
		return 0, err
	}
	if v.Kind != model.KInt || int64(v.Payload) < 0 || int64(v.Payload) > 255 {
		return 0, raise("ValueError", "byte must be in range(0, 256)")
	}
	return byte(v.Payload), nil
}

// bytesObject is PyObject_Bytes: x's __bytes__, else the bytes of a bytes-like object or an iterable
// of ints; a str or an int is not one, as bytesFrom takes it for bytes(x).
func (r *Runtime) bytesObject(x Value) (string, error) {
	if u := r.unwrap(x); u.Kind != model.KBytes {
		if fn, ok := r.special(x, "__bytes__"); ok {
			b, err := r.callSpecial(fn, x)
			if err != nil {
				return "", err
			}
			if r.unwrap(b).Kind != model.KBytes {
				return "", raise("TypeError", "__bytes__ returned non-bytes (type %s)", r.typeName(b))
			}
			return r.bytesOf(r.unwrap(b)), nil
		}
		if u.Kind == value.KindString || r.indexable(x) {
			return "", raise("TypeError", "cannot convert '%s' object to bytes", r.typeName(x))
		}
	}
	return r.bytesFrom(x)
}

// bytesFrom is the content bytes(x) and bytearray(x) build from x: a count of zero bytes, a
// bytes-like object's bytes, or an iterable's ints.
func (r *Runtime) bytesFrom(x Value) (string, error) {
	if r.unwrap(x).Kind == value.KindString {
		return "", raise("TypeError", "string argument without an encoding")
	}
	if r.indexable(x) {
		n, err := r.repeatCount(x)
		if err != nil {
			return "", err
		}
		if n < 0 {
			return "", raise("ValueError", "negative count")
		}
		if err := r.sizeLimit(int64(n)); err != nil {
			return "", err
		}
		return string(make([]byte, n)), nil
	}
	x, err := r.bufferOf(x)
	if err != nil {
		return "", err
	}
	switch {
	case isBytesLike(x):
		return r.bytesOf(x), nil
	case x.Kind == model.KMemView:
		b, err := r.mvToBytes(x)
		return string(b), err
	}
	xs, err := r.items(x)
	if err != nil {
		if pe, ok := err.(*PyError); ok && pe.Type == "TypeError" {
			return "", raise("TypeError", "cannot convert '%s' object to bytes", r.typeName(x))
		}
		return "", err
	}
	out := make([]byte, len(xs))
	for i, v := range xs {
		iv, err := r.toIndex(v)
		if err != nil {
			return "", err
		}
		if iv.Kind != model.KInt || int64(iv.Payload) < 0 || int64(iv.Payload) > 255 {
			return "", raise("ValueError", "bytes must be in range(0, 256)")
		}
		out[i] = byte(iv.Payload)
	}
	return string(out), nil
}

// bytesArg is a bytes-like argument's content.
func (r *Runtime) bytesArg(v Value) (string, error) {
	v, err := r.bufferOf(v)
	if err != nil {
		return "", err
	}
	if v.Kind == model.KMemView {
		b, err := r.mvToBytes(v)
		return string(b), err
	}
	if !isBytesLike(v) {
		return "", raise("TypeError", "a bytes-like object is required, not '%s'", r.typeName(v))
	}
	return r.bytesOf(v), nil
}

// subArg is the needle of count, find and their kin: a bytes-like object, or an int as one byte.
func (r *Runtime) subArg(v Value) (string, error) {
	if isIntLike(v) {
		b, err := r.byteValue(v)
		return string([]byte{b}), err
	}
	v, err := r.bufferOf(v)
	if err != nil {
		return "", err
	}
	if v.Kind == model.KMemView {
		b, err := r.mvToBytes(v)
		return string(b), err
	}
	if isBytesLike(v) {
		return r.bytesOf(v), nil
	}
	if r.indexable(v) {
		b, err := r.byteValue(v)
		return string([]byte{b}), err
	}
	return "", raise("TypeError", "argument should be integer or bytes-like object, not '%s'", r.typeName(v))
}

// fillByte is the pad character of ljust, rjust or center: bytes or a bytearray of length one.
func (r *Runtime) fillByte(v Value, name string) (byte, error) {
	if u := r.unwrap(v); u.Kind == model.KBytes || u.Kind == model.KByteArray {
		if s := r.bytesOf(u); len(s) == 1 {
			return s[0], nil
		}
	}
	what := r.typeName(v)
	if v.Kind == model.KNone {
		what = "None"
	}
	return 0, raise("TypeError", "%s() argument 2 must be a byte string of length 1, not %s", name, what)
}

// joinItems is the items of bytes.join's argument, PySequence_Fast's way.
func (r *Runtime) joinItems(v Value) ([]Value, error) {
	if v.Kind == model.KTuple || v.Kind == model.KList {
		return r.items(v)
	}
	it, err := r.getIter(v)
	if err != nil {
		if r.errIs(err, "TypeError") {
			return nil, raise("TypeError", "can only join an iterable")
		}
		return nil, err
	}
	var out []Value
	for {
		x, ok, err := r.next(it)
		if err != nil || !ok {
			return out, err
		}
		r.hold(x)
		out = append(out, x)
	}
}

// extendFrom is the bytes bytearray.extend(x) appends: a bytes-like object's, or an iterable's ints.
func (r *Runtime) extendFrom(x Value) (string, error) {
	if isBytesLike(x) || x.Kind == model.KMemView || r.isBuffer(x) {
		return r.bytesArg(x)
	}
	it, err := r.getIter(x)
	if err != nil {
		if r.errIs(err, "TypeError") {
			return "", raise("TypeError", "can't extend bytearray with %s", r.typeName(x))
		}
		return "", err
	}
	var out []byte
	for {
		v, ok, err := r.next(it)
		if err != nil || !ok {
			return string(out), err
		}
		c, err := r.byteValue(v)
		if err != nil {
			return "", err
		}
		out = append(out, c)
	}
}

func (r *Runtime) bytesGetItem(obj, key Value) (Value, error) {
	s := r.bytesOf(obj)
	what := "byte"
	if obj.Kind == model.KByteArray {
		what = "bytearray"
	}
	i, err := r.seqIndex(key, len(s), what)
	if err != nil {
		if obj.Kind == model.KBytes && r.errIs(err, "IndexError") {
			return Value{}, raise("IndexError", "index out of range")
		}
		return Value{}, err
	}
	return Int(int64(s[i])), nil
}

func (r *Runtime) bytesSlice(obj, lo, hi, st Value) (Value, error) {
	s := r.bytesOf(obj)
	start, _, step, length, err := r.sliceIndices(lo, hi, st, len(s))
	if err != nil {
		return Value{}, err
	}
	if obj.Kind == model.KBytes && step == 1 && start == 0 && length == len(s) {
		return obj, nil
	}
	out := make([]byte, length)
	for i := range out {
		out[i] = s[start+int64(i)*step]
	}
	return r.newBytesKind(obj.Kind, string(out))
}

func (r *Runtime) baSetItem(obj, key, val Value) error {
	ref := mem.Ref(obj.Payload)
	s := []byte(r.bytesOf(obj))
	i, err := r.seqIndex(key, len(s), "bytearray")
	if err != nil {
		return err
	}
	b, err := r.byteValue(val)
	if err != nil {
		return err
	}
	s[i] = b
	return r.baStore(ref, string(s))
}

func (r *Runtime) baSetSlice(obj, lo, hi, st, val Value) error {
	s := r.bytesOf(obj)
	var with string
	var err error
	if isIntLike(val) {
		return raise("TypeError", "can assign only bytes, buffers, or iterables of ints in range(0, 256)")
	}
	if with, err = r.bytesFrom(val); err != nil {
		return err
	}
	start, stop, step, length, err := r.sliceIndices(lo, hi, st, len(s))
	if err != nil {
		return err
	}
	if step == 1 {
		stop = max(stop, start)
		return r.baStore(mem.Ref(obj.Payload), s[:start]+with+s[stop:])
	}
	if len(with) != length {
		return raise("ValueError", "attempt to assign bytes of size %d to extended slice of size %d", len(with), length)
	}
	b := []byte(s)
	for i := range length {
		b[start+int64(i)*step] = with[i]
	}
	return r.baStore(mem.Ref(obj.Payload), string(b))
}

func (r *Runtime) baDelItem(obj, key Value) error {
	s := r.bytesOf(obj)
	i, err := r.seqIndex(key, len(s), "bytearray")
	if err != nil {
		return err
	}
	return r.baStore(mem.Ref(obj.Payload), s[:i]+s[i+1:])
}

func (r *Runtime) baDelSlice(obj, lo, hi, st Value) error {
	s := r.bytesOf(obj)
	start, _, step, length, err := r.sliceIndices(lo, hi, st, len(s))
	if err != nil {
		return err
	}
	drop := make(map[int64]bool, length)
	for i := range length {
		drop[start+int64(i)*step] = true
	}
	out := make([]byte, 0, len(s)-length)
	for i := 0; i < len(s); i++ {
		if !drop[int64(i)] {
			out = append(out, s[i])
		}
	}
	return r.baStore(mem.Ref(obj.Payload), string(out))
}

// bytesContains is `item in seq`: an int byte, or a subsequence.
func (r *Runtime) bytesContains(item, seq Value) (bool, error) {
	sub, err := r.subArg(item)
	if err != nil {
		if isIntLike(item) {
			return false, err
		}
		return false, raise("TypeError", "a bytes-like object is required, not '%s'", r.typeName(item))
	}
	return strings.Contains(r.bytesOf(seq), sub), nil
}

// bytesBinary is + and * where a bytes-like operand is involved; ok is false when it is not.
func (r *Runtime) bytesBinary(op bytecode.Op, a, b Value) (Value, bool, error) {
	count := func(v Value) bool { return v.Kind == model.KInt || v.Kind == model.KBool }
	if op == bytecode.OpPyAdd && isBytesLike(a) {
		var err error
		if b, err = r.bufferOf(b); err != nil {
			return Value{}, true, err
		}
		if b.Kind == model.KMemView {
			s, err := r.bytesArg(b)
			if err != nil {
				return Value{}, true, err
			}
			v, err := r.newBytesKind(a.Kind, r.bytesOf(a)+s)
			return v, true, err
		}
	}
	switch {
	case op == bytecode.OpPyAdd && isBytesLike(a) && isBytesLike(b):
		v, err := r.newBytesKind(a.Kind, r.bytesOf(a)+r.bytesOf(b))
		return v, true, err
	case op == bytecode.OpPyAdd && isBytesLike(a) && !isInstance(b):
		return Value{}, true, raise("TypeError", "can't concat %s to %s", r.typeName(b), r.typeName(a))
	case op == bytecode.OpPyMul && isBytesLike(a) && count(b):
	case op == bytecode.OpPyMul && isBytesLike(b) && count(a):
		a, b = b, a
	default:
		return Value{}, false, nil
	}
	s, n := r.bytesOf(a), max(int64(b.Payload), 0)
	if err := r.repeatLimit(a, n, int64(len(s)), int64(len(s))); err != nil {
		return Value{}, true, err
	}
	v, err := r.newBytesKind(a.Kind, strings.Repeat(s, int(n)))
	return v, true, err
}

// charRepr is how a codec error names one character: '\xe9', '€' or '\U0001f600'.
func charRepr(c rune) string {
	switch {
	case c < 0x100:
		return fmt.Sprintf(`'\x%02x'`, c)
	case c < 0x10000:
		return fmt.Sprintf(`'\u%04x'`, c)
	}
	return fmt.Sprintf(`'\U%08x'`, c)
}

// escapeRune is backslashreplace's spelling of c: \xNN, \uNNNN or \UNNNNNNNN.
func escapeRune(c rune) string {
	switch {
	case c < 0x100:
		return fmt.Sprintf(`\x%02x`, c)
	case c < 0x10000:
		return fmt.Sprintf(`\u%04x`, c)
	}
	return fmt.Sprintf(`\U%08x`, c)
}

// utf8Error finds the invalid sequence starting at s[i], as CPython's decoder reports it: its
// length and the reason.
func utf8Error(s string, i int) (int, string) {
	c := s[i]
	var need int
	lo, hi := byte(0x80), byte(0xBF)
	switch {
	case c >= 0xC2 && c <= 0xDF:
		need = 1
	case c >= 0xE0 && c <= 0xEF:
		need = 2
		if c == 0xE0 {
			lo = 0xA0
		} else if c == 0xED {
			hi = 0x9F
		}
	case c >= 0xF0 && c <= 0xF4:
		need = 3
		if c == 0xF0 {
			lo = 0x90
		} else if c == 0xF4 {
			hi = 0x8F
		}
	default:
		return 1, "invalid start byte"
	}
	for k := 1; k <= need; k++ {
		if i+k >= len(s) {
			return len(s) - i, "unexpected end of data"
		}
		b := s[i+k]
		if k > 1 {
			lo, hi = 0x80, 0xBF
		}
		if b < lo || b > hi {
			return k, "invalid continuation byte"
		}
	}
	return 0, ""
}

// codecArgs reads (encoding, errors) from positional args after skip and the keywords.
func (r *Runtime) codecArgs(name string, args []Value, kw map[string]Value) (string, string, error) {
	vals := []string{"utf-8", "strict"}
	for i, k := range []string{"encoding", "errors"} {
		v, ok := kw[k]
		if i < len(args) {
			v, ok = args[i], true
		}
		if !ok {
			continue
		}
		s, isStr := r.strValue(v)
		if !isStr {
			return "", "", raise("TypeError", "%s() argument '%s' must be str, not %s", name, k, r.typeName(v))
		}
		vals[i] = s
	}
	return vals[0], vals[1], nil
}

// defBoth defines a method that bytes and bytearray have one core builtin each for.
func defBoth(name string, bytesFn, arrayFn func(*Runtime, []Value) (Value, error)) {
	def(name, model.KBytes, bytesFn)
	def(name, model.KByteArray, arrayFn)
}

func bytesSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f'
}

// bytesSplit is bytes.split without a separator: runs of ASCII whitespace separate.
func bytesSplit(s string, max int) []string { return splitWhitespace(s, max, bytesSpaceRune) }

// bytesSpaceRune is bytesSpace over a byte string read as runes: only ASCII is space.
func bytesSpaceRune(c rune) bool { return c < 0x80 && bytesSpace(byte(c)) }

func bytesMap(s string, f func(byte) byte) string {
	b := []byte(s)
	for i := range b {
		b[i] = f(b[i])
	}
	return string(b)
}

func bytesAll(s string, f func(byte) bool) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !f(s[i]) {
			return false
		}
	}
	return true
}

func isLowerByte(c byte) bool { return c >= 'a' && c <= 'z' }
func isUpperByte(c byte) bool { return c >= 'A' && c <= 'Z' }
func isDigitByte(c byte) bool { return c >= '0' && c <= '9' }

// fromHex is bytes.fromhex: pairs of hex digits, whitespace between pairs skipped.
func fromHex(s string) (string, error) {
	var out []byte
	digit := func(c byte) int {
		switch {
		case c >= '0' && c <= '9':
			return int(c - '0')
		case c >= 'a' && c <= 'f':
			return int(c-'a') + 10
		case c >= 'A' && c <= 'F':
			return int(c-'A') + 10
		}
		return -1
	}
	for i := 0; i < len(s); {
		if bytesSpace(s[i]) {
			i++
			continue
		}
		hi := digit(s[i])
		if hi < 0 {
			return "", raise("ValueError", "non-hexadecimal number found in fromhex() arg at position %d", i)
		}
		if i+1 >= len(s) || digit(s[i+1]) < 0 {
			return "", raise("ValueError", "non-hexadecimal number found in fromhex() arg at position %d", i+1)
		}
		out = append(out, byte(hi<<4|digit(s[i+1])))
		i += 2
	}
	return string(out), nil
}

// bytesMethods defines the methods bytes and bytearray share, each result taking the receiver's
// kind, then bytearray's mutators.
func bytesMethods() {
	both := func(name string, fn func(r *Runtime, args []Value) (Value, error)) {
		def(name, model.KBytes, fn)
		def(name, model.KByteArray, fn)
	}
	defBoth("upper", bytesUpperFn, bytearrayUpperFn)
	defBoth("lower", bytesLowerFn, bytearrayLowerFn)
	defBoth("swapcase", bytesSwapcaseFn, bytearraySwapcaseFn)
	defBoth("isdigit", bytesIsdigitFn, bytearrayIsdigitFn)
	defBoth("isalpha", bytesIsalphaFn, bytearrayIsalphaFn)
	defBoth("isalnum", bytesIsalnumFn, bytearrayIsalnumFn)
	defBoth("isspace", bytesIsspaceFn, bytearrayIsspaceFn)
	defBoth("islower", bytesIslowerFn, bytearrayIslowerFn)
	defBoth("isupper", bytesIsupperFn, bytearrayIsupperFn)
	hexFn, hexKw := hexMethod(func(r *Runtime, v Value) (string, error) { return r.bytesOf(v), nil })
	both("hex", hexFn)
	builtins[methods[methodKey{model.KBytes, "hex"}]].kw = hexKw
	builtins[methods[methodKey{model.KByteArray, "hex"}]].kw = hexKw
	defBoth("split", bytesSplitFn, bytearraySplitFn)
	defBoth("rsplit", bytesRsplitFn, bytearrayRsplitFn)
	defBoth("join", bytesJoinFn, bytearrayJoinFn)
	defBoth("find", bytesFindFn, bytearrayFindFn)
	defBoth("rfind", bytesRfindFn, bytearrayRfindFn)
	defBoth("index", bytesIndexFn, bytearrayIndexFn)
	defBoth("rindex", bytesRindexFn, bytearrayRindexFn)
	defBoth("count", bytesCountFn, bytearrayCountFn)
	defBoth("startswith", bytesStartswithFn, bytearrayStartswithFn)
	defBoth("endswith", bytesEndswithFn, bytearrayEndswithFn)
	defBoth("replace", bytesReplaceFn, bytearrayReplaceFn)
	defBoth("translate", bytesTranslateFn, bytearrayTranslateFn)
	defBoth("strip", bytesStripFn, bytearrayStripFn)
	defBoth("lstrip", bytesLstripFn, bytearrayLstripFn)
	defBoth("rstrip", bytesRstripFn, bytearrayRstripFn)
	defBoth("partition", bytesPartitionFn, bytearrayPartitionFn)
	defBoth("rpartition", bytesRpartitionFn, bytearrayRpartitionFn)
	for _, kind := range []uint64{model.KBytes, model.KByteArray} {
		builtins[methods[methodKey{kind, "partition"}]].instSelf = true
		builtins[methods[methodKey{kind, "rpartition"}]].instSelf = true
	}
	defBoth("ljust", bytesLjustFn, bytearrayLjustFn)
	defBoth("rjust", bytesRjustFn, bytearrayRjustFn)
	defBoth("center", bytesCenterFn, bytearrayCenterFn)

	def("append", model.KByteArray, bytearrayAppendFn)
	def("extend", model.KByteArray, bytearrayExtendFn)
	def("pop", model.KByteArray, bytearrayPopFn)
	def("insert", model.KByteArray, bytearrayInsertFn)
	def("remove", model.KByteArray, bytearrayRemoveFn)
	def("clear", model.KByteArray, bytearrayClearFn)
	def("reverse", model.KByteArray, bytearrayReverseFn)
	def("copy", model.KByteArray, bytearrayCopyFn)

	for _, t := range []int{tyBytes, tyBytearray} {
		kind := typeKinds[t]
		defType(t, "fromhex", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("fromhex", args, 2, 2); err != nil {
				return Value{}, err
			}
			text, ok := r.strValue(args[1])
			if !ok {
				return Value{}, raise("TypeError", "fromhex() argument must be str, not %s", r.typeName(args[1]))
			}
			s, err := fromHex(text)
			if err != nil {
				return Value{}, err
			}
			v, err := r.newBytesKind(kind, s)
			if err != nil {
				return Value{}, err
			}
			return r.ofClass(args[0], t, v)
		})
	}
	def("bytes", 0, nil)
	def("bytearray", 0, nil)
	def("encode", value.KindString, nil)
	def("to_bytes", model.KInt, nil)
	def("to_bytes", value.KindBigInt, nil)
	defType(tyInt, "from_bytes", nil)
}

// bytesKeywordMethods gives the methods that take keywords their implementations.
func bytesKeywordMethods() {
	ctor := func(name string, kind uint64) {
		defKw(0, name, []string{"source", "encoding", "errors"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
			if err := arity(name, args, 0, 3); err != nil {
				return Value{}, err
			}
			src, ok := kw["source"]
			if len(args) > 0 {
				src, ok = args[0], true
			}
			if !ok {
				return r.newBytesKind(kind, "")
			}
			if kind == model.KBytes && src.Kind == model.KBytes {
				return src, nil
			}
			_, hasEnc := kw["encoding"]
			if len(args) > 1 || hasEnc || kw["errors"].Kind != 0 {
				text, ok := r.strValue(src)
				if !ok {
					return Value{}, raise("TypeError", "encoding without a string argument")
				}
				enc, errs, err := r.codecArgs(name, args[min(len(args), 1):], kw)
				if err != nil {
					return Value{}, err
				}
				b, err := r.encodeTo(text, enc, errs)
				if err != nil || kind == model.KBytes {
					return b, err
				}
				return r.newByteArray(r.bytesOf(b))
			}
			if kind == model.KBytes {
				// bytes_new asks __bytes__ before it takes x as a count or a bytes-like object.
				if fn, ok := r.special(src, "__bytes__"); ok {
					b, err := r.callSpecial(fn, src)
					if err != nil {
						return Value{}, err
					}
					if r.unwrap(b).Kind != model.KBytes {
						return Value{}, raise("TypeError", "__bytes__ returned non-bytes (type %s)", r.typeName(b))
					}
					return b, nil
				}
			}
			s, err := r.bytesFrom(src)
			if err != nil {
				return Value{}, err
			}
			return r.newBytesKind(kind, s)
		})
	}
	ctor("bytes", model.KBytes)
	ctor("bytearray", model.KByteArray)
	defKw(value.KindString, "encode", []string{"encoding", "errors"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("encode", args[1:], 0, 2); err != nil {
			return Value{}, err
		}
		enc, errs, err := r.codecArgs("encode", args[1:], kw)
		if err != nil {
			return Value{}, err
		}
		return r.encodeTo(r.m.ReadString(mem.Ref(args[0].Payload)), enc, errs)
	})
	defBoth("decode", bytesDecodeFn, bytearrayDecodeFn)
	toBytes := func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("to_bytes", args[1:], 0, 2); err != nil {
			return Value{}, err
		}
		length, order, signed, err := r.intBytesArgs("to_bytes", args[1:], kw, "length")
		if err != nil {
			return Value{}, err
		}
		ln, err := r.clinicSsize(length)
		if err != nil {
			return Value{}, err
		}
		n := int64(ln)
		if n < 0 {
			return Value{}, raise("ValueError", "length argument must be non-negative")
		}
		if err := r.sizeLimit(n); err != nil {
			return Value{}, err
		}
		x := new(big.Int)
		if args[0].Kind == value.KindBigInt {
			x.Set(r.bigOf(args[0]))
		} else {
			x.SetInt64(int64(args[0].Payload))
		}
		if x.Sign() < 0 && !signed {
			return Value{}, raise("OverflowError", "can't convert negative int to unsigned")
		}
		span := new(big.Int).Lsh(big.NewInt(1), uint(8*n))
		lo, hi := new(big.Int), new(big.Int).Set(span)
		if signed {
			hi.Rsh(span, 1)
			lo.Neg(hi)
		}
		if x.Cmp(lo) < 0 || x.Cmp(hi) >= 0 {
			return Value{}, raise("OverflowError", "int too big to convert")
		}
		if x.Sign() < 0 {
			x.Add(x, span)
		}
		out := make([]byte, n)
		x.FillBytes(out)
		if order == "little" {
			for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
				out[i], out[j] = out[j], out[i]
			}
		}
		return r.newBytes(string(out))
	}
	defKw(model.KInt, "to_bytes", []string{"length", "byteorder", "signed"}, toBytes)
	defKw(value.KindBigInt, "to_bytes", []string{"length", "byteorder", "signed"}, toBytes)
	setTypeKw(tyInt, "from_bytes", []string{"bytes", "byteorder", "signed"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("from_bytes", args, 1, 3); err != nil {
			return Value{}, err
		}
		cls := args[0]
		src, order, signed, err := r.intBytesArgs("from_bytes", args[1:], kw, "bytes")
		if err != nil {
			return Value{}, err
		}
		s, err := r.bytesObject(src)
		if err != nil {
			return Value{}, err
		}
		b := []byte(s)
		if order == "little" {
			for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
				b[i], b[j] = b[j], b[i]
			}
		}
		x := new(big.Int).SetBytes(b)
		if signed && len(b) > 0 && b[0]&0x80 != 0 {
			x.Sub(x, new(big.Int).Lsh(big.NewInt(1), uint(8*len(b))))
		}
		v, err := r.newBig(x)
		if err != nil {
			return Value{}, err
		}
		return r.ofClass(cls, tyInt, v)
	})
}

// intBytesArgs reads to_bytes' and from_bytes' (first, byteorder, *, signed).
func (r *Runtime) intBytesArgs(name string, args []Value, kw map[string]Value, first string) (Value, string, bool, error) {
	v0 := Int(1)
	if first == "bytes" {
		v0 = Value{}
	}
	if v, ok := kw[first]; ok {
		v0 = v
	}
	if len(args) > 0 {
		v0 = args[0]
	}
	if v0.Kind == 0 {
		return Value{}, "", false, raise("TypeError", "%s() missing required argument '%s' (pos 1)", name, first)
	}
	order := "big"
	ov, ok := kw["byteorder"]
	if len(args) > 1 {
		ov, ok = args[1], true
	}
	if ok {
		text, isStr := r.strValue(ov)
		if !isStr {
			return Value{}, "", false, raise("TypeError", "%s() argument 'byteorder' must be str, not %s", name, r.typeName(ov))
		}
		order = text
		if order != "big" && order != "little" {
			return Value{}, "", false, raise("ValueError", "byteorder must be either 'little' or 'big'")
		}
	}
	signed := false
	if v, ok := kw["signed"]; ok {
		t, err := r.truth(v)
		if err != nil {
			return Value{}, "", false, err
		}
		signed = t
	}
	return v0, order, signed, nil
}

// strhex is Python/pystrhex.c's _Py_strhex_impl: the hex digits of b, with sep (the zero Value for
// none) between every perSep bytes counted from the right, from the left when perSep is negative. A
// str sep must be ASCII, and so must a bytes one unless the result is bytes (binascii's).
func (r *Runtime) strhex(b string, sep Value, perSep int, returnBytes bool) (string, error) {
	var sepChar byte
	if sep.Kind != 0 {
		n, err := r.length(sep)
		if err != nil {
			return "", err
		}
		if n != 1 {
			return "", raise("ValueError", "sep must be length 1.")
		}
		switch u := r.unwrap(sep); {
		case u.Kind == value.KindString:
			c := []rune(r.m.ReadString(mem.Ref(u.Payload)))[0]
			if c > 0xff {
				return "", raise("ValueError", "sep must be ASCII.")
			}
			sepChar = byte(c)
		case u.Kind == model.KBytes:
			sepChar = r.bytesOf(u)[0]
		default:
			return "", raise("TypeError", "sep must be str or bytes.")
		}
		if sepChar > 127 && !returnBytes {
			return "", raise("ValueError", "sep must be ASCII.")
		}
	} else {
		perSep = 0
	}
	h := hex.EncodeToString([]byte(b))
	if perSep == 0 || len(b) == 0 {
		return h, nil
	}
	n := perSep
	if n < 0 {
		n = -n
	}
	var out strings.Builder
	if perSep > 0 {
		first := len(b) % n
		if first == 0 {
			first = n
		}
		out.WriteString(h[:2*first])
		for i := first; i < len(b); i += n {
			out.WriteByte(sepChar)
			out.WriteString(h[2*i : 2*(i+n)])
		}
	} else {
		for i := 0; i < len(b); i += n {
			if i > 0 {
				out.WriteByte(sepChar)
			}
			out.WriteString(h[2*i : 2*min(i+n, len(b))])
		}
	}
	return out.String(), nil
}

// hexArgs parses the hex methods' (sep=<unrepresentable>, bytes_per_sep=1).
func (r *Runtime) hexArgs(fname string, args []Value, kwn []string, kwv []Value) (Value, int, error) {
	a, err := (&clinicParser{fname, 0, []string{"sep", "bytes_per_sep"}}).unpack(args, kwn, kwv, 0, 2)
	if err != nil {
		return Value{}, 0, err
	}
	per := 1
	if a[1].Kind != 0 {
		if per, err = r.clinicInt(a[1]); err != nil {
			return Value{}, 0, err
		}
	}
	return a[0], per, nil
}

// hexMethod is bytes.hex, bytearray.hex and memoryview.hex over the receiver's bytes.
func hexMethod(data func(r *Runtime, self Value) (string, error)) (func(r *Runtime, args []Value) (Value, error), func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error)) {
	kw := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		sep, per, err := r.hexArgs("hex", args[1:], kwn, kwv)
		if err != nil {
			return Value{}, err
		}
		b, err := data(r, args[0])
		if err != nil {
			return Value{}, err
		}
		s, err := r.strhex(b, sep, per, false)
		if err != nil {
			return Value{}, err
		}
		return r.newStr(s)
	}
	return func(r *Runtime, args []Value) (Value, error) { return kw(r, args, nil, nil) }, kw
}

// bytesPartition is partition or rpartition (last) of bytes or bytearray self by sep. bytes packs the
// separator object itself, or self when it is not found, as stringlib's partition does; bytearray's
// pieces are all new.
func (r *Runtime) bytesPartition(self, sepArg Value, last bool) (Value, error) {
	sep, err := r.bytesArg(sepArg)
	if err != nil {
		return Value{}, err
	}
	if sep == "" {
		return Value{}, raise("ValueError", "empty separator")
	}
	base := r.unwrap(self)
	s := r.bytesOf(base)
	i := strings.Index(s, sep)
	if last {
		i = strings.LastIndex(s, sep)
	}
	pieces := []string{s, "", ""}
	if last {
		pieces = []string{"", "", s}
	}
	if i >= 0 {
		pieces = []string{s[:i], sep, s[i+len(sep):]}
	}
	vals := make([]Value, 3)
	for k, p := range pieces {
		switch {
		case base.Kind == model.KBytes && i >= 0 && k == 1:
			vals[k] = sepArg
		case base.Kind == model.KBytes && i < 0 && (k == 0 && !last || k == 2 && last):
			vals[k] = self
		default:
			if vals[k], err = r.newBytesKind(base.Kind, p); err != nil {
				return Value{}, err
			}
			r.hold(vals[k])
		}
	}
	return r.newTuple(vals)
}

// decodeBytes is bytes.decode(encoding='utf-8', errors='strict'); a keyword not given is an unbound
// argument.
func (r *Runtime) decodeBytes(args []Value) (Value, error) {
	if err := arity("decode", args[1:], 0, 2); err != nil {
		return Value{}, err
	}
	vals := []string{"utf-8", "strict"}
	for i, k := range []string{"encoding", "errors"} {
		if i+1 >= len(args) || args[i+1].Kind == model.KUnbound {
			continue
		}
		s, isStr := r.strValue(args[i+1])
		if !isStr {
			return Value{}, raise("TypeError", "decode() argument '%s' must be str, not %s", k, r.typeName(args[i+1]))
		}
		vals[i] = s
	}
	return r.decodeFrom(r.bytesOf(args[0]), vals[0], vals[1])
}
