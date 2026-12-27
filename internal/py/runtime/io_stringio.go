package runtime

import (
	"encoding/binary"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// _io.StringIO, as Modules/_io/stringio.c, and _io.IncrementalNewlineDecoder (textio.c). StringIO's
// text is a bytearray of UTF-32 code points, so a position is an index and a write in the middle
// overwrites in place; its newline argument sets universal reading, translation and the newline
// written, as the C type's readuniversal, readtranslate and writenl.

// StringIO's state fields.
const (
	sioBuf       = iota // a bytearray of little-endian UTF-32 code points
	sioPos              // the position, in code points
	sioClosed           // 1 once closed; -1 before __init__ ran
	sioReadNL           // newline as given: None, '', '\n', '\r' or '\r\n'
	sioWriteNL          // what '\n' becomes when written, None for itself
	sioUniversal        // 1 for universal newlines reading (newline None or '')
	sioTranslate        // 1 when \r and \r\n read as \n (newline None)
	sioSeenNL           // the newlines decoded, as IncrementalNewlineDecoder's seennl
	sioPendingCR        // 1 when a trailing \r waits for the next write
)

// The kinds of newline IncrementalNewlineDecoder records.
const (
	nlLF   = 1
	nlCR   = 2
	nlCRLF = 4
)

// newlineState is IncrementalNewlineDecoder's decode over Go strings: pendingcr held back from a
// chunk ending in \r, the kinds seen, \r and \r\n translated when translate is set.
func newlineDecode(output string, final, translate bool, pendingCR *bool, seen *int) string {
	if *pendingCR && (output != "" || final) {
		output = "\r" + output
		*pendingCR = false
	}
	if strings.HasSuffix(output, "\r") && !final {
		output = output[:len(output)-1]
		*pendingCR = true
	}
	crlf := strings.Count(output, "\r\n")
	cr := strings.Count(output, "\r") - crlf
	lf := strings.Count(output, "\n") - crlf
	if lf > 0 {
		*seen |= nlLF
	}
	if cr > 0 {
		*seen |= nlCR
	}
	if crlf > 0 {
		*seen |= nlCRLF
	}
	if translate {
		if crlf > 0 {
			output = strings.ReplaceAll(output, "\r\n", "\n")
		}
		if cr > 0 {
			output = strings.ReplaceAll(output, "\r", "\n")
		}
	}
	return output
}

// newlinesValue is the newlines attribute for the kinds seen.
func (r *Runtime) newlinesValue(seen int) (Value, error) {
	sets := [][]string{nil, {"\n"}, {"\r"}, {"\r", "\n"}, {"\r\n"}, {"\n", "\r\n"}, {"\r", "\r\n"}, {"\r", "\n", "\r\n"}}
	set := sets[seen&7]
	switch len(set) {
	case 0:
		return None, nil
	case 1:
		return r.newStr(set[0])
	}
	items := make([]Value, len(set))
	for i, s := range set {
		v, err := r.newStr(s)
		if err != nil {
			return Value{}, err
		}
		items[i] = r.held(v)
	}
	return r.newTuple(items)
}

func utf32(rs []rune) []byte {
	out := make([]byte, 4*len(rs))
	for i, c := range rs {
		binary.LittleEndian.PutUint32(out[4*i:], uint32(c))
	}
	return out
}

func fromUTF32(b []byte) []rune {
	out := make([]rune, len(b)/4)
	for i := range out {
		out[i] = rune(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return out
}

func (r *Runtime) stringIOState(self Value, method string) (mem.Ref, error) {
	st, err := r.ioState(self, ioString, method)
	if err != nil {
		return 0, err
	}
	switch r.ioInt(st, sioClosed) {
	case 1:
		return 0, raise("ValueError", "I/O operation on closed file")
	case -1:
		return 0, raise("ValueError", "I/O operation on uninitialized object")
	}
	return st, nil
}

// sioText is code points lo to hi of the buffer.
func (r *Runtime) sioText(st mem.Ref, lo, hi int) []rune {
	return fromUTF32(r.baSlice(mem.Ref(r.ioField(st, sioBuf).Payload), 4*lo, 4*hi))
}

func (r *Runtime) sioLen(st mem.Ref) int { return r.baLen(mem.Ref(r.ioField(st, sioBuf).Payload)) / 4 }

// sioWrite writes s at the position after universal-newline decoding and writenl, as
// write_str does, and returns the code points it was given.
func (r *Runtime) sioWrite(st mem.Ref, s string) (int, error) {
	n := runeCount(s)
	if r.ioInt(st, sioUniversal) != 0 {
		pending, seen := r.ioInt(st, sioPendingCR) != 0, r.ioInt(st, sioSeenNL)
		s = newlineDecode(s, true, r.ioInt(st, sioTranslate) != 0, &pending, &seen)
		r.ioSetInt(st, sioPendingCR, b2i(pending))
		r.ioSetInt(st, sioSeenNL, seen)
	}
	if nl := r.ioField(st, sioWriteNL); nl.Kind == value.KindString {
		s = strings.ReplaceAll(s, "\n", r.m.ReadString(mem.Ref(nl.Payload)))
	}
	rs := runes(s)
	if len(rs) == 0 {
		return n, nil
	}
	pos := r.ioInt(st, sioPos)
	if err := r.baWriteAt(mem.Ref(r.ioField(st, sioBuf).Payload), 4*pos, utf32(rs)); err != nil {
		return 0, err
	}
	r.ioSetInt(st, sioPos, pos+len(rs))
	return n, nil
}

// sioLine reads the line at the position, through the newline the object reads, at most limit code
// points when limit >= 0.
func (r *Runtime) sioLine(st mem.Ref, limit int) []rune {
	pos, size := r.ioInt(st, sioPos), r.sioLen(st)
	if pos >= size {
		return nil
	}
	rest := r.sioText(st, pos, size)
	if limit >= 0 && limit < len(rest) {
		rest = rest[:limit]
	}
	end := len(rest)
	nl := r.ioField(st, sioReadNL)
	switch {
	case r.ioInt(st, sioTranslate) != 0 || nl.Kind == value.KindString && r.m.ReadString(mem.Ref(nl.Payload)) == "\n":
		for i, c := range rest {
			if c == '\n' {
				end = i + 1
				break
			}
		}
	case r.ioInt(st, sioUniversal) != 0:
		for i, c := range rest {
			if c == '\n' {
				end = i + 1
				break
			}
			if c == '\r' {
				end = i + 1
				if i+1 < len(rest) && rest[i+1] == '\n' {
					end = i + 2
				}
				break
			}
		}
	default:
		sep := runes(r.m.ReadString(mem.Ref(nl.Payload)))
		for i := 0; i+len(sep) <= len(rest); i++ {
			if string(rest[i:i+len(sep)]) == string(sep) {
				end = i + len(sep)
				break
			}
		}
	}
	r.ioSetInt(st, sioPos, pos+end)
	return rest[:end]
}

func lazyInit32() {
	ioNewDef("StringIO", func(r *Runtime, args []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "StringIO.__new__(): not enough arguments")
		}
		buf, err := r.newByteArray("")
		if err != nil {
			return Value{}, err
		}
		return r.ioNew(args[0], ioString, buf, rawInt(0), rawInt(-1), None, None, rawInt(0), rawInt(0), rawInt(0), rawInt(0))
	})
	ioKw("StringIO", "__init__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		names := []string{"initial_value", "newline"}
		vals := []Value{{}, {}}
		if len(args) > 3 {
			return Value{}, raise("TypeError", "StringIO() takes at most 2 arguments (%d given)", len(args)-1)
		}
		copy(vals, args[1:])
		for i, k := range kwn {
			j := indexOf(names, k)
			if j < 0 {
				return Value{}, raise("TypeError", "'%s' is an invalid keyword argument for StringIO()", k)
			}
			vals[j] = kwv[i]
		}
		st, err := r.ioState(args[0], ioString, "__init__")
		if err != nil {
			return Value{}, err
		}
		init, newline := vals[0], vals[1]
		if newline.Kind == model.KUnbound {
			if newline, err = r.newStr("\n"); err != nil {
				return Value{}, err
			}
		}
		nl := ""
		switch {
		case newline.Kind == model.KNone:
		case r.unwrap(newline).Kind == value.KindString:
			newline = r.unwrap(newline)
			nl = r.m.ReadString(mem.Ref(newline.Payload))
			if nl != "" && nl != "\n" && nl != "\r" && nl != "\r\n" {
				return Value{}, raise("ValueError", "illegal newline value: %s", r.repr(newline))
			}
		default:
			return Value{}, raise("TypeError", "newline must be str or None, not %s", r.typeName(newline))
		}
		if init.Kind != model.KUnbound && init.Kind != model.KNone && r.unwrap(init).Kind != value.KindString {
			return Value{}, raise("TypeError", "initial_value must be str or None, not %s", r.typeName(init))
		}
		r.ioSetField(st, sioReadNL, newline)
		writeNL := None
		if newline.Kind == value.KindString && strings.HasPrefix(nl, "\r") {
			writeNL = newline
		}
		r.ioSetField(st, sioWriteNL, writeNL)
		r.ioSetInt(st, sioUniversal, b2i(newline.Kind == model.KNone || nl == ""))
		r.ioSetInt(st, sioTranslate, b2i(newline.Kind == model.KNone))
		r.ioSetInt(st, sioSeenNL, 0)
		r.ioSetInt(st, sioPendingCR, 0)
		if err := r.baTruncate(mem.Ref(r.ioField(st, sioBuf).Payload), 0); err != nil {
			return Value{}, err
		}
		r.ioSetInt(st, sioPos, 0)
		r.ioSetInt(st, sioClosed, 0)
		if text, ok := r.strValue(init); ok {
			if _, err := r.sioWrite(st, text); err != nil {
				return Value{}, err
			}
			r.ioSetInt(st, sioPos, 0)
		}
		return None, nil
	})
	ioDef("StringIO", "getvalue", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.stringIOState(args[0], "getvalue")
		if err != nil {
			return Value{}, err
		}
		return r.newStr(runeStr(r.sioText(st, 0, r.sioLen(st))))
	})
	ioDef("StringIO", "read", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("read", args, 1, 2); err != nil {
			return Value{}, err
		}
		st, err := r.stringIOState(args[0], "read")
		if err != nil {
			return Value{}, err
		}
		n, err := r.sizeArg(args, 1)
		if err != nil {
			return Value{}, err
		}
		pos, size := r.ioInt(st, sioPos), r.sioLen(st)
		avail := max(size-pos, 0)
		if n < 0 || n > avail {
			n = avail
		}
		r.ioSetInt(st, sioPos, pos+n)
		return r.newStr(runeStr(r.sioText(st, pos, pos+n)))
	})
	ioDef("StringIO", "readline", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("readline", args, 1, 2); err != nil {
			return Value{}, err
		}
		st, err := r.stringIOState(args[0], "readline")
		if err != nil {
			return Value{}, err
		}
		limit, err := r.sizeArg(args, 1)
		if err != nil {
			return Value{}, err
		}
		return r.newStr(runeStr(r.sioLine(st, limit)))
	})
	ioDef("StringIO", "write", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("write", args, 2, 2); err != nil {
			return Value{}, err
		}
		st, err := r.stringIOState(args[0], "write")
		if err != nil {
			return Value{}, err
		}
		text, ok := r.strValue(args[1])
		if !ok {
			return Value{}, raise("TypeError", "string argument expected, got '%s'", r.typeName(args[1]))
		}
		n, err := r.sioWrite(st, text)
		return Int(int64(n)), err
	})
	ioDef("StringIO", "seek", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("seek", args, 2, 3); err != nil {
			return Value{}, err
		}
		st, err := r.stringIOState(args[0], "seek")
		if err != nil {
			return Value{}, err
		}
		pos, err := r.sizeArg(args, 1)
		if err != nil {
			return Value{}, err
		}
		whence := 0
		if len(args) == 3 {
			if whence, err = r.sizeArg(args, 2); err != nil {
				return Value{}, err
			}
		}
		switch {
		case whence < 0 || whence > 2:
			return Value{}, raise("ValueError", "Invalid whence (%d, should be 0, 1 or 2)", whence)
		case whence == 0 && pos < 0:
			return Value{}, raise("ValueError", "Negative seek position %d", pos)
		case whence != 0 && pos != 0:
			return Value{}, raise("OSError", "Can't do nonzero cur-relative seeks")
		case whence == 1:
			pos = r.ioInt(st, sioPos)
		case whence == 2:
			pos = r.sioLen(st)
		}
		r.ioSetInt(st, sioPos, pos)
		return Int(int64(pos)), nil
	})
	ioDef("StringIO", "tell", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.stringIOState(args[0], "tell")
		if err != nil {
			return Value{}, err
		}
		return Int(int64(r.ioInt(st, sioPos))), nil
	})
	ioDef("StringIO", "truncate", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("truncate", args, 1, 2); err != nil {
			return Value{}, err
		}
		st, err := r.stringIOState(args[0], "truncate")
		if err != nil {
			return Value{}, err
		}
		size := r.ioInt(st, sioPos)
		if len(args) == 2 && args[1].Kind != model.KNone {
			if size, err = r.sizeArg(args, 1); err != nil {
				return Value{}, err
			}
			if size < 0 {
				return Value{}, raise("ValueError", "Negative size value %d", size)
			}
		}
		if size < r.sioLen(st) {
			if err := r.baTruncate(mem.Ref(r.ioField(st, sioBuf).Payload), 4*size); err != nil {
				return Value{}, err
			}
		}
		return Int(int64(size)), nil
	})
	for _, name := range []string{"readable", "writable", "seekable"} {
		ioDef("StringIO", name, func(r *Runtime, args []Value) (Value, error) {
			_, err := r.stringIOState(args[0], name)
			return Bool(true), err
		})
	}
	ioDef("StringIO", "close", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.ioState(args[0], ioString, "close")
		if err != nil {
			return Value{}, err
		}
		r.ioSetInt(st, sioClosed, 1)
		return None, nil
	})
	ioDef("StringIO", "__next__", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.stringIOState(args[0], "__next__")
		if err != nil {
			return Value{}, err
		}
		var line Value
		if c, cerr := r.ioClass("StringIO"); cerr == nil && r.classOf(args[0]) == c {
			if line, err = r.newStr(runeStr(r.sioLine(st, -1))); err != nil {
				return Value{}, err
			}
		} else {
			if line, err = r.callMethod(args[0], "readline"); err != nil {
				return Value{}, err
			}
			if r.unwrap(line).Kind != value.KindString {
				return Value{}, raise("OSError", "readline() should have returned a str object, not '%s'", r.typeName(line))
			}
		}
		if n, _ := r.length(line); n == 0 {
			return Value{}, raise("StopIteration", "")
		}
		return line, nil
	})
	ioProp("StringIO", "closed", func(r *Runtime, self Value) (Value, error) {
		st, err := r.ioState(self, ioString, "closed")
		if err != nil {
			return Value{}, err
		}
		if r.ioInt(st, sioClosed) == -1 {
			return Value{}, raise("ValueError", "I/O operation on uninitialized object")
		}
		return Bool(r.ioInt(st, sioClosed) == 1), nil
	})
	ioProp("StringIO", "newlines", func(r *Runtime, self Value) (Value, error) {
		st, err := r.stringIOState(self, "newlines")
		if err != nil {
			return Value{}, err
		}
		if r.ioInt(st, sioUniversal) == 0 {
			return None, nil
		}
		return r.newlinesValue(r.ioInt(st, sioSeenNL))
	})
	ioProp("StringIO", "line_buffering", func(r *Runtime, self Value) (Value, error) {
		_, err := r.stringIOState(self, "line_buffering")
		return Bool(false), err
	})
	ioDef("StringIO", "__getstate__", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.stringIOState(args[0], "__getstate__")
		if err != nil {
			return Value{}, err
		}
		v, err := r.newStr(runeStr(r.sioText(st, 0, r.sioLen(st))))
		if err != nil {
			return Value{}, err
		}
		r.hold(v)
		d, err := r.instanceStateDict(args[0])
		if err != nil {
			return Value{}, err
		}
		if d.Kind != model.KNone {
			if d, err = r.callMethod(d, "copy"); err != nil {
				return Value{}, err
			}
		}
		return r.newTuple([]Value{v, r.ioField(st, sioReadNL), Int(int64(r.ioInt(st, sioPos))), d})
	})
	ioDef("StringIO", "__setstate__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__setstate__", args, 2, 2); err != nil {
			return Value{}, err
		}
		state := args[1]
		if state.Kind != model.KTuple || r.tupleLen(mem.Ref(state.Payload)) < 4 {
			return Value{}, raise("TypeError", "%s.__setstate__ argument should be 4-tuple, got %s", r.typeName(args[0]), r.typeName(state))
		}
		item := func(i int) Value { return r.tupleAt(mem.Ref(state.Payload), i) }
		if _, err := r.callKw(r.builtinMethodOf(args[0], "__init__"), []Value{args[0], None, item(1)}, nil, nil); err != nil {
			return Value{}, err
		}
		st, err := r.ioState(args[0], ioString, "__setstate__")
		if err != nil {
			return Value{}, err
		}
		text, ok := r.strValue(item(0))
		if !ok {
			return Value{}, raise("TypeError", "initial_value must be str, not %s", r.typeName(item(0)))
		}
		if err := r.baWriteAt(mem.Ref(r.ioField(st, sioBuf).Payload), 0, utf32(runes(text))); err != nil {
			return Value{}, err
		}
		pv := item(2)
		if !isIntLike(pv) {
			return Value{}, raise("TypeError", "third item of state must be an integer, got %s", r.typeName(pv))
		}
		pos, _ := r.int64Of(pv)
		if pos < 0 {
			return Value{}, raise("ValueError", "position value cannot be negative")
		}
		r.ioSetInt(st, sioPos, int(pos))
		if d := item(3); d.Kind != model.KNone {
			if r.unwrap(d).Kind != model.KDict {
				return Value{}, raise("TypeError", "fourth item of state should be a dict, got a %s", r.typeName(d))
			}
			own, err := r.instDictValue(args[0])
			if err != nil {
				return Value{}, err
			}
			if _, err := r.callMethod(own, "update", d); err != nil {
				return Value{}, err
			}
		}
		return None, nil
	})

	// IncrementalNewlineDecoder's state: the wrapped decoder, translate, seennl, pendingcr, errors.
	const (
		nldDecoder = iota
		nldTranslate
		nldSeen
		nldPendingCR
		nldErrors
	)
	ioNewDef("IncrementalNewlineDecoder", func(r *Runtime, args []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "IncrementalNewlineDecoder.__new__(): not enough arguments")
		}
		return r.ioNew(args[0], ioNLDecoder, None, rawInt(0), rawInt(0), rawInt(0), None)
	})
	ioKw("IncrementalNewlineDecoder", "__init__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		names := []string{"decoder", "translate", "errors"}
		vals := []Value{{}, {}, {}}
		if len(args) > 4 {
			return Value{}, raise("TypeError", "IncrementalNewlineDecoder() takes at most 3 arguments (%d given)", len(args)-1)
		}
		copy(vals, args[1:])
		for i, k := range kwn {
			j := indexOf(names, k)
			if j < 0 {
				return Value{}, raise("TypeError", "'%s' is an invalid keyword argument for IncrementalNewlineDecoder()", k)
			}
			vals[j] = kwv[i]
		}
		for i, v := range vals[:2] {
			if v.Kind == model.KUnbound {
				return Value{}, raise("TypeError", "IncrementalNewlineDecoder() missing required argument '%s' (pos %d)", names[i], i+1)
			}
		}
		st, err := r.ioState(args[0], ioNLDecoder, "__init__")
		if err != nil {
			return Value{}, err
		}
		translate, err := r.truth(vals[1])
		if err != nil {
			return Value{}, err
		}
		errs := vals[2]
		if errs.Kind == model.KUnbound {
			if errs, err = r.newStr("strict"); err != nil {
				return Value{}, err
			}
		}
		r.ioSetField(st, nldDecoder, vals[0])
		r.ioSetInt(st, nldTranslate, b2i(translate))
		r.ioSetInt(st, nldSeen, 0)
		r.ioSetInt(st, nldPendingCR, 0)
		r.ioSetField(st, nldErrors, errs)
		return None, nil
	})
	ioKw("IncrementalNewlineDecoder", "decode", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) < 2 || len(args) > 3 {
			return Value{}, raise("TypeError", "decode() takes from 1 to 2 positional arguments but %d were given", len(args)-1)
		}
		final := Bool(false)
		if len(args) == 3 {
			final = args[2]
		}
		for i, k := range kwn {
			if k != "final" {
				return Value{}, raise("TypeError", "'%s' is an invalid keyword argument for decode()", k)
			}
			final = kwv[i]
		}
		st, err := r.ioState(args[0], ioNLDecoder, "decode")
		if err != nil {
			return Value{}, err
		}
		fin, err := r.truth(final)
		if err != nil {
			return Value{}, err
		}
		output := args[1]
		if dec := r.ioField(st, nldDecoder); dec.Kind != model.KNone && dec.Kind != model.KUnbound {
			if output, err = r.callKw(r.attrOrNil(dec, "decode"), []Value{args[1]}, []string{"final"}, []Value{Bool(fin)}); err != nil {
				return Value{}, err
			}
		}
		text, ok := r.strValue(output)
		if !ok {
			return Value{}, raise("TypeError", "decoder should return a string result, not '%s'", r.typeName(output))
		}
		pending, seen := r.ioInt(st, nldPendingCR) != 0, r.ioInt(st, nldSeen)
		out := newlineDecode(text, fin, r.ioInt(st, nldTranslate) != 0, &pending, &seen)
		r.ioSetInt(st, nldPendingCR, b2i(pending))
		r.ioSetInt(st, nldSeen, seen)
		return r.newStr(out)
	})
	ioDef("IncrementalNewlineDecoder", "getstate", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.ioState(args[0], ioNLDecoder, "getstate")
		if err != nil {
			return Value{}, err
		}
		buf, flag := Value{}, int64(0)
		if dec := r.ioField(st, nldDecoder); dec.Kind != model.KNone {
			state, err := r.callMethod(dec, "getstate")
			if err != nil {
				return Value{}, err
			}
			if state.Kind != model.KTuple || r.tupleLen(mem.Ref(state.Payload)) != 2 {
				return Value{}, raise("TypeError", "illegal decoder state")
			}
			buf = r.tupleAt(mem.Ref(state.Payload), 0)
			f, err := r.indexValue(r.tupleAt(mem.Ref(state.Payload), 1))
			if err != nil {
				return Value{}, err
			}
			flag, _ = r.int64Of(f)
		} else if buf, err = r.newBytes(""); err != nil {
			return Value{}, err
		}
		flag <<= 1
		if r.ioInt(st, nldPendingCR) != 0 {
			flag |= 1
		}
		return r.newTuple([]Value{buf, Int(flag)})
	})
	ioDef("IncrementalNewlineDecoder", "setstate", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("setstate", args, 2, 2); err != nil {
			return Value{}, err
		}
		st, err := r.ioState(args[0], ioNLDecoder, "setstate")
		if err != nil {
			return Value{}, err
		}
		state := args[1]
		if state.Kind != model.KTuple || r.tupleLen(mem.Ref(state.Payload)) != 2 {
			return Value{}, raise("TypeError", "state argument must be a tuple")
		}
		f, err := r.indexValue(r.tupleAt(mem.Ref(state.Payload), 1))
		if err != nil {
			return Value{}, err
		}
		flag, _ := r.int64Of(f)
		r.ioSetInt(st, nldPendingCR, int(flag&1))
		if dec := r.ioField(st, nldDecoder); dec.Kind != model.KNone {
			inner, err := r.newTuple([]Value{r.tupleAt(mem.Ref(state.Payload), 0), Int(flag >> 1)})
			if err != nil {
				return Value{}, err
			}
			if _, err := r.callMethod(dec, "setstate", inner); err != nil {
				return Value{}, err
			}
		}
		return None, nil
	})
	ioDef("IncrementalNewlineDecoder", "reset", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.ioState(args[0], ioNLDecoder, "reset")
		if err != nil {
			return Value{}, err
		}
		r.ioSetInt(st, nldSeen, 0)
		r.ioSetInt(st, nldPendingCR, 0)
		if dec := r.ioField(st, nldDecoder); dec.Kind != model.KNone {
			if _, err := r.callMethod(dec, "reset"); err != nil {
				return Value{}, err
			}
		}
		return None, nil
	})
	ioProp("IncrementalNewlineDecoder", "newlines", func(r *Runtime, self Value) (Value, error) {
		st, err := r.ioState(self, ioNLDecoder, "newlines")
		if err != nil {
			return Value{}, err
		}
		return r.newlinesValue(r.ioInt(st, nldSeen))
	})
}

// attrOrNil is v.name, or a value whose call raises the AttributeError.
func (r *Runtime) attrOrNil(v Value, name string) Value {
	a, err := r.getAttr(v, name)
	if err != nil {
		return None
	}
	return a
}

// builtinMethodOf is the native class's own method of self's class name, found through its MRO.
func (r *Runtime) builtinMethodOf(self Value, name string) Value {
	v, _ := r.lookup(r.classOf(self), name)
	return v
}

func init() { lazyInits = append(lazyInits, lazyInit32) }
