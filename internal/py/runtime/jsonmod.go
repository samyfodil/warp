package runtime

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// _json, the accelerator CPython's json package uses when present (docs/56 §7.62): Modules/_json.c
// at v3.12.3, scanstring, encode_basestring, encode_basestring_ascii and the Scanner and Encoder
// types (make_scanner, make_encoder). json itself is CPython's package; with
// Options.NoAccelerators it runs its pure-Python scanner and encoder.

func jsonString(sb *strings.Builder, s string, ascii bool) {
	sb.WriteByte('"')
	for _, c := range runes(s) {
		switch {
		case c == '"':
			sb.WriteString(`\"`)
		case c == '\\':
			sb.WriteString(`\\`)
		case c == '\n':
			sb.WriteString(`\n`)
		case c == '\r':
			sb.WriteString(`\r`)
		case c == '\t':
			sb.WriteString(`\t`)
		case c == '\b':
			sb.WriteString(`\b`)
		case c == '\f':
			sb.WriteString(`\f`)
		case c < 0x20 || ascii && c >= 0x7f && c < 0x10000:
			fmt.Fprintf(sb, `\u%04x`, c)
		case ascii && c >= 0x10000:
			a, b := utf16.EncodeRune(c)
			fmt.Fprintf(sb, `\u%04x\u%04x`, a, b)
		default:
			writeRune(sb, c)
		}
	}
	sb.WriteByte('"')
}

var jsonEscapes = map[rune]rune{'b': '\b', 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t'}

// jsonDec scans a string literal of a document in code points, so positions are CPython's
// character indexes.
type jsonDec struct {
	s      []rune
	strict bool
}

type jsonErr struct {
	msg string
	pos int
}

func (e *jsonErr) Error() string { return e.msg }

func (d *jsonDec) fail(msg string, pos int) error { return &jsonErr{msg, pos} }

func hexRune(s []rune) (rune, bool) {
	if len(s) < 4 {
		return 0, false
	}
	v, err := strconv.ParseUint(string(s[:4]), 16, 32)
	return rune(v), err == nil
}

// str scans a string body after its opening quote: its value and the index after the close.
func (d *jsonDec) str(i int) (string, int, error) {
	begin := i - 1
	var sb strings.Builder
	for {
		if i >= len(d.s) {
			return "", begin, d.fail("Unterminated string starting at", begin)
		}
		c := d.s[i]
		switch {
		case c == '"':
			return sb.String(), i + 1, nil
		case c < 0x20 && d.strict:
			return "", i, d.fail("Invalid control character at", i)
		case c != '\\':
			writeRune(&sb, c)
			i++
			continue
		}
		i++
		if i >= len(d.s) {
			return "", begin, d.fail("Unterminated string starting at", begin)
		}
		switch esc := d.s[i]; esc {
		case '"', '\\', '/':
			writeRune(&sb, esc)
			i++
			continue
		case 'b', 'f', 'n', 'r', 't':
			writeRune(&sb, jsonEscapes[esc])
			i++
			continue
		case 'u':
		default:
			return "", i - 1, d.fail("Invalid \\escape", i-1)
		}
		u, ok := hexRune(d.s[i+1:])
		if !ok {
			return "", i - 1, d.fail("Invalid \\uXXXX escape", i-1)
		}
		i += 5
		if utf16.IsSurrogate(u) && u < 0xDC00 && i+1 < len(d.s) && d.s[i] == '\\' && d.s[i+1] == 'u' {
			if lo, ok := hexRune(d.s[i+2:]); ok && lo >= 0xDC00 && lo <= 0xDFFF {
				u = utf16.DecodeRune(u, lo)
				i += 6
			}
		}
		writeRune(&sb, u)
	}
}

// jsonDecodeError raises json.decoder.JSONDecodeError(msg, doc, pos), which works out the line and
// column itself.
func (r *Runtime) jsonDecodeError(msg string, doc Value, pos int) error {
	mod, err := r.importModule("json.decoder")
	if err != nil {
		return err
	}
	cls, err := r.getAttr(mod, "JSONDecodeError")
	if err != nil {
		return err
	}
	m, err := r.newStr(msg)
	if err != nil {
		return err
	}
	exc, err := r.call(cls, []Value{m, doc, Int(int64(pos))})
	if err != nil {
		return err
	}
	return r.excError(exc)
}

func lazyInit34() {
	spec("_json").accelerator = true
	modKw("_json", "scanstring", []string{"strict"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("scanstring", args, 2, 3); err != nil {
			return Value{}, err
		}
		end, err := r.clinicSsize(args[1])
		if err != nil {
			return Value{}, err
		}
		if r.unwrap(args[0]).Kind != value.KindString {
			return Value{}, raise("TypeError", "first argument must be a string, not %s", r.typeName(args[0]))
		}
		strict := true
		if v := kwOr(kw, args, 2, "strict", Value{}); v.Kind != model.KUnbound {
			if strict, err = r.truth(v); err != nil {
				return Value{}, err
			}
		}
		text, _ := r.strValue(args[0])
		d := &jsonDec{s: runes(text), strict: strict}
		if end < 0 || int(end) > len(d.s) {
			return Value{}, raise("ValueError", "end is out of bounds")
		}
		str, next, err := d.str(int(end))
		if je, ok := err.(*jsonErr); ok {
			return Value{}, r.jsonDecodeError(je.msg, args[0], je.pos)
		}
		if err != nil {
			return Value{}, err
		}
		sv, err := r.newStr(str)
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{sv, Int(int64(next))})
	})
	for _, name := range []string{"encode_basestring", "encode_basestring_ascii"} {
		ascii := name == "encode_basestring_ascii"
		jsonFastEncoders[name] = modFn("_json", name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args, 1, 1); err != nil {
				return Value{}, err
			}
			text, ok := r.strValue(args[0])
			if !ok {
				return Value{}, raise("TypeError", "first argument must be a string, not %s", r.typeName(args[0]))
			}
			var sb strings.Builder
			jsonString(&sb, text, ascii)
			return r.newStr(sb.String())
		})
	}
	jsonScannerInit()
	jsonEncoderInit()
	spec("_json").consts = func(r *Runtime) ([]moduleConst, error) {
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		var out []moduleConst
		for _, c := range []struct{ cls, name, export, doc string }{
			{"_json.Scanner", "Scanner", "make_scanner", "JSON scanner object"},
			{"_json.Encoder", "Encoder", "make_encoder", "_iterencode(obj, _current_indent_level) -> iterable"},
		} {
			doc, err := r.newStr(c.doc)
			if err != nil {
				return nil, err
			}
			k, err := r.goClass("_json", c.name, typeValue(tyObject), ioMembers[c.cls], moduleConst{"__doc__", doc})
			if err != nil {
				return nil, err
			}
			r.hold(k)
			if err := r.addNativeAttrs(k, ioPropIDs[c.cls]); err != nil {
				return nil, err
			}
			r.forever(k)
			r.hostClasses[c.cls] = k
			r.markFinal(k, c.cls)
			if err := r.markNative(k); err != nil {
				return nil, err
			}
			if err := r.markNoDict(k); err != nil {
				return nil, err
			}
			out = append(out, moduleConst{c.export, k})
		}
		return out, nil
	}
}

// jsonFastEncoders are encode_basestring's and encode_basestring_ascii's builtin ids: an Encoder
// whose encoder is one of them escapes strings itself (fast_encode).
var jsonFastEncoders = map[string]int{}

// The fields of a Scanner's record (PyScannerObject).
const (
	jsStrict = iota // 1 when strict
	jsObjectHook
	jsPairsHook
	jsParseFloat
	jsParseInt
	jsParseConstant
)

var (
	jsonScannerParser = &clinicParser{"make_scanner", 0, []string{"context"}}
	jsonScanParser    = &clinicParser{"scan_once", 0, []string{"string", "idx"}}
)

// jsonScannerInit is _json.make_scanner, the Scanner type: scanner_new, scanner_call and the
// members.
func jsonScannerInit() {
	cls := "_json.Scanner"
	ioKw(cls, "__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "Scanner.__new__(): not enough arguments")
		}
		a, err := jsonScannerParser.unpack(args[1:], kwn, kwv, 1, 1)
		if err != nil {
			return Value{}, err
		}
		f := make([]Value, jsParseConstant+1)
		strict, err := r.getAttr(a[0], "strict")
		if err != nil {
			return Value{}, err
		}
		on, err := r.truth(strict)
		if err != nil {
			return Value{}, err
		}
		f[jsStrict] = rawInt(0)
		if on {
			f[jsStrict] = rawInt(1)
		}
		for i, name := range []string{"object_hook", "object_pairs_hook", "parse_float", "parse_int", "parse_constant"} {
			if f[jsObjectHook+i], err = r.getAttr(a[0], name); err != nil {
				return Value{}, err
			}
			r.hold(f[jsObjectHook+i])
		}
		return r.ioNew(args[0], ioJSONScanner, f...)
	})
	ioKw(cls, "__call__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		st, err := r.ioState(args[0], ioJSONScanner, "__call__")
		if err != nil {
			return Value{}, err
		}
		a, err := jsonScanParser.unpack(args[1:], kwn, kwv, 2, 2)
		if err != nil {
			return Value{}, err
		}
		idx, err := r.clinicSsize(a[1])
		if err != nil {
			return Value{}, err
		}
		u := r.unwrap(a[0])
		if u.Kind != value.KindString {
			return Value{}, raise("TypeError", "first argument must be a string, not %.80s", r.typeName(a[0]))
		}
		s := &jsonScan{r: r, st: st, doc: a[0], memo: map[string]Value{}}
		s.d = jsonDec{s: runes(r.m.ReadString(mem.Ref(u.Payload))), strict: r.ioInt(st, jsStrict) != 0}
		v, next, err := s.once(idx)
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{v, Int(int64(next))})
	})
	ioMember(cls, "strict", func(r *Runtime, self Value) (Value, error) {
		st, err := r.ioState(self, ioJSONScanner, "strict")
		if err != nil {
			return Value{}, err
		}
		return Bool(r.ioInt(st, jsStrict) != 0), nil
	})
	for i, name := range []string{"object_hook", "object_pairs_hook", "parse_float", "parse_int", "parse_constant"} {
		field := jsObjectHook + i
		ioMember(cls, name, func(r *Runtime, self Value) (Value, error) {
			st, err := r.ioState(self, ioJSONScanner, name)
			if err != nil {
				return Value{}, err
			}
			return r.ioField(st, field), nil
		})
	}
}

// jsonScan is one call of a Scanner (scan_once_unicode and the parsers under it). memo shares each
// object key's str across the document, as the scanner's memo dict does for the call.
type jsonScan struct {
	r    *Runtime
	st   mem.Ref
	doc  Value
	d    jsonDec
	memo map[string]Value
}

func (s *jsonScan) errmsg(msg string, pos int) error { return s.r.jsonDecodeError(msg, s.doc, pos) }

// jsonStop is raise_stop_iteration: the StopIteration json.decoder turns into "Expecting value".
func jsonStop(idx int) error { return &PyError{Type: "StopIteration", Args: []Value{Int(int64(idx))}} }

func (s *jsonScan) skipSpace(i int) int {
	for i < len(s.d.s) {
		switch s.d.s[i] {
		case ' ', '\t', '\n', '\r':
			i++
			continue
		}
		break
	}
	return i
}

// at says whether lit is at index i.
func (s *jsonScan) at(i int, lit string) bool {
	if i+len(lit) > len(s.d.s) {
		return false
	}
	for k := 0; k < len(lit); k++ {
		if s.d.s[i+k] != rune(lit[k]) {
			return false
		}
	}
	return true
}

func (s *jsonScan) text(i int) (string, int, error) {
	t, next, err := s.d.str(i)
	if je, ok := err.(*jsonErr); ok {
		return "", 0, s.errmsg(je.msg, je.pos)
	}
	return t, next, err
}

func (s *jsonScan) once(idx int) (Value, int, error) {
	r := s.r
	if idx < 0 {
		return Value{}, 0, raise("ValueError", "idx cannot be negative")
	}
	if idx >= len(s.d.s) {
		return Value{}, 0, jsonStop(idx)
	}
	switch s.d.s[idx] {
	case '"':
		t, next, err := s.text(idx + 1)
		if err != nil {
			return Value{}, 0, err
		}
		v, err := r.newStr(t)
		return v, next, err
	case '{':
		if err := r.enterC(" while decoding a JSON object from a unicode string"); err != nil {
			return Value{}, 0, err
		}
		v, next, err := s.object(idx + 1)
		r.leaveC()
		return v, next, err
	case '[':
		if err := r.enterC(" while decoding a JSON array from a unicode string"); err != nil {
			return Value{}, 0, err
		}
		v, next, err := s.array(idx + 1)
		r.leaveC()
		return v, next, err
	case 'n':
		if s.at(idx, "null") {
			return None, idx + 4, nil
		}
	case 't':
		if s.at(idx, "true") {
			return Bool(true), idx + 4, nil
		}
	case 'f':
		if s.at(idx, "false") {
			return Bool(false), idx + 5, nil
		}
	case 'N', 'I', '-':
		for _, c := range []string{"NaN", "Infinity", "-Infinity"} {
			if s.at(idx, c) {
				return s.constant(c, idx)
			}
		}
	}
	return s.number(idx)
}

// object is _parse_object_unicode: idx is just past the '{'.
func (s *jsonScan) object(idx int) (Value, int, error) {
	r, str := s.r, s.d.s
	pairsHook := r.ioField(s.st, jsPairsHook)
	pairs := pairsHook.Kind != model.KNone
	var rval Value
	var err error
	if pairs {
		rval, err = r.newList(nil)
	} else {
		rval, err = r.newDict()
	}
	if err != nil {
		return Value{}, 0, err
	}
	idx = s.skipSpace(idx)
	if idx >= len(str) || str[idx] != '}' {
		for {
			if idx >= len(str) || str[idx] != '"' {
				return Value{}, 0, s.errmsg("Expecting property name enclosed in double quotes", idx)
			}
			t, next, err := s.text(idx + 1)
			if err != nil {
				return Value{}, 0, err
			}
			key, ok := s.memo[t]
			if !ok {
				if key, err = r.newStr(t); err != nil {
					return Value{}, 0, err
				}
				s.memo[t] = key
			}
			idx = s.skipSpace(next)
			if idx >= len(str) || str[idx] != ':' {
				return Value{}, 0, s.errmsg("Expecting ':' delimiter", idx)
			}
			val, next, err := s.once(s.skipSpace(idx + 1))
			if err != nil {
				return Value{}, 0, err
			}
			if pairs {
				item, err := r.newTuple([]Value{key, val})
				if err != nil {
					return Value{}, 0, err
				}
				if err := r.listAppend(mem.Ref(rval.Payload), item); err != nil {
					return Value{}, 0, err
				}
			} else if err := r.dictSet(mem.Ref(rval.Payload), key, val); err != nil {
				return Value{}, 0, err
			}
			idx = s.skipSpace(next)
			if idx < len(str) && str[idx] == '}' {
				break
			}
			if idx >= len(str) || str[idx] != ',' {
				return Value{}, 0, s.errmsg("Expecting ',' delimiter", idx)
			}
			idx = s.skipSpace(idx + 1)
		}
	}
	if pairs {
		v, err := r.call(pairsHook, []Value{rval})
		return v, idx + 1, err
	}
	if hook := r.ioField(s.st, jsObjectHook); hook.Kind != model.KNone {
		v, err := r.call(hook, []Value{rval})
		return v, idx + 1, err
	}
	return rval, idx + 1, nil
}

// array is _parse_array_unicode: idx is just past the '['.
func (s *jsonScan) array(idx int) (Value, int, error) {
	r, str := s.r, s.d.s
	rval, err := r.newList(nil)
	if err != nil {
		return Value{}, 0, err
	}
	idx = s.skipSpace(idx)
	if idx >= len(str) || str[idx] != ']' {
		for {
			val, next, err := s.once(idx)
			if err != nil {
				return Value{}, 0, err
			}
			if err := r.listAppend(mem.Ref(rval.Payload), val); err != nil {
				return Value{}, 0, err
			}
			idx = s.skipSpace(next)
			if idx < len(str) && str[idx] == ']' {
				break
			}
			if idx >= len(str) || str[idx] != ',' {
				return Value{}, 0, s.errmsg("Expecting ',' delimiter", idx)
			}
			idx = s.skipSpace(idx + 1)
		}
	}
	if idx >= len(str) || str[idx] != ']' {
		return Value{}, 0, s.errmsg("Expecting value", len(str)-1)
	}
	return rval, idx + 1, nil
}

// constant is _parse_constant: parse_constant of NaN, Infinity or -Infinity.
func (s *jsonScan) constant(c string, idx int) (Value, int, error) {
	cv, err := s.r.newStr(c)
	if err != nil {
		return Value{}, 0, err
	}
	v, err := s.r.call(s.r.ioField(s.st, jsParseConstant), []Value{cv})
	return v, idx + len(c), err
}

func jsonDigit(c rune) bool { return c >= '0' && c <= '9' }

// number is _match_number_unicode: an int or float, or what parse_int or parse_float make of its
// text when they are not int and float.
func (s *jsonScan) number(start int) (Value, int, error) {
	r, str := s.r, s.d.s
	end := len(str) - 1
	idx := start
	if str[idx] == '-' {
		idx++
		if idx > end {
			return Value{}, 0, jsonStop(start)
		}
	}
	switch c := str[idx]; {
	case c >= '1' && c <= '9':
		idx++
		for idx <= end && jsonDigit(str[idx]) {
			idx++
		}
	case c == '0':
		idx++
	default:
		return Value{}, 0, jsonStop(start)
	}
	isFloat := false
	if idx < end && str[idx] == '.' && jsonDigit(str[idx+1]) {
		isFloat = true
		idx += 2
		for idx <= end && jsonDigit(str[idx]) {
			idx++
		}
	}
	if idx < end && (str[idx] == 'e' || str[idx] == 'E') {
		eStart := idx
		idx++
		if idx < end && (str[idx] == '-' || str[idx] == '+') {
			idx++
		}
		for idx <= end && jsonDigit(str[idx]) {
			idx++
		}
		if jsonDigit(str[idx-1]) {
			isFloat = true
		} else {
			idx = eStart
		}
	}
	text := string(str[start:idx])
	custom, builtin := r.ioField(s.st, jsParseInt), typeValue(tyInt)
	if isFloat {
		custom, builtin = r.ioField(s.st, jsParseFloat), typeValue(tyFloat)
	}
	if custom != builtin {
		t, err := r.newStr(text)
		if err != nil {
			return Value{}, 0, err
		}
		v, err := r.call(custom, []Value{t})
		return v, idx, err
	}
	if isFloat {
		f, err := value.ParseFloat(text)
		if err != nil && !errors.Is(err, strconv.ErrRange) {
			return Value{}, 0, err
		}
		return Float(f), idx, nil
	}
	if n, err := strconv.ParseInt(text, 10, 64); err == nil && model.IsSmall(n) {
		return Int(n), idx, nil
	}
	if err := r.checkStrDigits(len(strings.TrimPrefix(text, "-"))); err != nil {
		return Value{}, 0, err
	}
	b, _ := new(big.Int).SetString(text, 10)
	v, err := r.newBig(b)
	return v, idx, err
}

// The fields of an Encoder's record (PyEncoderObject).
const (
	jeMarkers = iota
	jeDefault
	jeEncoder
	jeIndent
	jeKeySep
	jeItemSep
	jeSortKeys // 1 when set, as the two after it
	jeSkipKeys
	jeAllowNaN
)

var (
	jsonEncoderParser = &clinicParser{"make_encoder", 0, []string{"markers", "default", "encoder", "indent", "key_separator", "item_separator", "sort_keys", "skipkeys", "allow_nan"}}
	jsonEncodeParser  = &clinicParser{"_iterencode", 0, []string{"obj", "_current_indent_level"}}
)

// jsonEncoderInit is _json.make_encoder, the Encoder type: encoder_new, encoder_call and the
// members.
func jsonEncoderInit() {
	cls := "_json.Encoder"
	ioKw(cls, "__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "Encoder.__new__(): not enough arguments")
		}
		a, err := jsonEncoderParser.unpack(args[1:], kwn, kwv, 9, 9)
		if err != nil {
			return Value{}, err
		}
		for i := jeKeySep; i <= jeItemSep; i++ {
			if _, ok := r.strValue(a[i]); !ok {
				return Value{}, raise("TypeError", "make_encoder() argument %d must be str, not %.50s", i+1, r.typeName(a[i]))
			}
		}
		f := append([]Value(nil), a[:jeSortKeys]...)
		for i := jeSortKeys; i <= jeAllowNaN; i++ {
			on, err := r.truth(a[i])
			if err != nil {
				return Value{}, err
			}
			f = append(f, rawInt(0))
			if on {
				f[i] = rawInt(1)
			}
		}
		if m := a[jeMarkers]; m.Kind != model.KNone && r.unwrap(m).Kind != model.KDict {
			return Value{}, raise("TypeError", "make_encoder() argument 1 must be dict or None, not %.200s", r.typeName(m))
		}
		return r.ioNew(args[0], ioJSONEncoder, f...)
	})
	ioKw(cls, "__call__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		st, err := r.ioState(args[0], ioJSONEncoder, "__call__")
		if err != nil {
			return Value{}, err
		}
		a, err := jsonEncodeParser.unpack(args[1:], kwn, kwv, 2, 2)
		if err != nil {
			return Value{}, err
		}
		if _, err := r.clinicSsize(a[1]); err != nil {
			return Value{}, err
		}
		e := r.jsonEncoder(st)
		if err := e.obj(a[0]); err != nil {
			return Value{}, err
		}
		doc, err := r.newStr(e.sb.String())
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{doc})
	})
	for i, name := range []string{"markers", "default", "encoder", "indent", "key_separator", "item_separator", "sort_keys", "skipkeys"} {
		field := jeMarkers + i
		ioMember(cls, name, func(r *Runtime, self Value) (Value, error) {
			st, err := r.ioState(self, ioJSONEncoder, name)
			if err != nil {
				return Value{}, err
			}
			if field >= jeSortKeys {
				return Bool(r.ioInt(st, field) != 0), nil
			}
			return r.ioField(st, field), nil
		})
	}
}

// jsonEnc is one call of an Encoder (encoder_listencode_obj and the encoders under it), building
// the document in sb. markers is the markers dict's storage, 0 when they are None.
type jsonEnc struct {
	r                            *Runtime
	markers                      mem.Ref
	deflt, encoder               Value
	keySep, itemSep              string
	sortKeys, skipKeys, allowNaN bool
	fast, ascii                  bool
	sb                           strings.Builder
}

func (r *Runtime) jsonEncoder(st mem.Ref) *jsonEnc {
	e := &jsonEnc{r: r, deflt: r.ioField(st, jeDefault), encoder: r.ioField(st, jeEncoder)}
	if m := r.ioField(st, jeMarkers); m.Kind != model.KNone {
		e.markers = mem.Ref(r.unwrap(m).Payload)
	}
	e.keySep, _ = r.strValue(r.ioField(st, jeKeySep))
	e.itemSep, _ = r.strValue(r.ioField(st, jeItemSep))
	e.sortKeys, e.skipKeys, e.allowNaN = r.ioInt(st, jeSortKeys) != 0, r.ioInt(st, jeSkipKeys) != 0, r.ioInt(st, jeAllowNaN) != 0
	if e.encoder.Kind == model.KBuiltin {
		e.ascii = int(e.encoder.Payload) == jsonFastEncoders["encode_basestring_ascii"]
		e.fast = e.ascii || int(e.encoder.Payload) == jsonFastEncoders["encode_basestring"]
	}
	return e
}

// mark enters o in the markers, a ValueError when it is there already; unmark takes it out.
func (e *jsonEnc) mark(o Value) (Value, error) {
	if e.markers == 0 {
		return Value{}, nil
	}
	ident, err := e.r.idOf(o)
	if err != nil {
		return Value{}, err
	}
	if _, found, err := e.r.dictGet(e.markers, ident); err != nil || found {
		if err == nil {
			err = raise("ValueError", "Circular reference detected")
		}
		return Value{}, err
	}
	return ident, e.r.dictSet(e.markers, ident, o)
}

func (e *jsonEnc) unmark(ident Value) error {
	if ident.Kind == 0 {
		return nil
	}
	found, err := e.r.dictDelete(e.markers, ident)
	if err == nil && !found {
		err = e.r.keyError(ident)
	}
	return err
}

// str is encoder_encode_string.
func (e *jsonEnc) str(o Value) error {
	if e.fast {
		t, _ := e.r.strValue(o)
		jsonString(&e.sb, t, e.ascii)
		return nil
	}
	enc, err := e.r.call(e.encoder, []Value{o})
	if err != nil {
		return err
	}
	t, ok := e.r.strValue(enc)
	if !ok {
		return raise("TypeError", "encoder() must return a string, not %.80s", e.r.typeName(enc))
	}
	e.sb.WriteString(t)
	return nil
}

// int is int.__repr__ of an int's value u.
func (e *jsonEnc) int(u Value) (string, error) {
	if u.Kind == model.KInt {
		return strconv.FormatInt(int64(u.Payload), 10), nil
	}
	return e.r.bigDecimal(e.r.bigOf(u))
}

// float is encoder_encode_float of o, whose value is f.
func (e *jsonEnc) float(o Value, f float64) (string, error) {
	if !math.IsInf(f, 0) && !math.IsNaN(f) {
		return model.FloatRepr(f), nil
	}
	if !e.allowNaN {
		rep, err := e.r.toRepr(o)
		if err != nil {
			return "", err
		}
		return "", raise("ValueError", "Out of range float values are not JSON compliant: %s", rep)
	}
	switch {
	case math.IsNaN(f):
		return "NaN", nil
	case f > 0:
		return "Infinity", nil
	}
	return "-Infinity", nil
}

func jsonBool(b Value) string {
	if b.Payload != 0 {
		return "true"
	}
	return "false"
}

// obj is encoder_listencode_obj.
func (e *jsonEnc) obj(o Value) error {
	r := e.r
	switch o.Kind {
	case model.KNone:
		e.sb.WriteString("null")
		return nil
	case model.KBool:
		e.sb.WriteString(jsonBool(o))
		return nil
	}
	switch u := r.unwrap(o); u.Kind {
	case value.KindString:
		return e.str(o)
	case model.KInt, value.KindBigInt:
		t, err := e.int(u)
		e.sb.WriteString(t)
		return err
	case model.KFloat:
		t, err := e.float(o, math.Float64frombits(u.Payload))
		e.sb.WriteString(t)
		return err
	case model.KList, model.KTuple:
		if err := r.enterC(" while encoding a JSON object"); err != nil {
			return err
		}
		defer r.leaveC()
		return e.list(o)
	case model.KDict:
		if err := r.enterC(" while encoding a JSON object"); err != nil {
			return err
		}
		defer r.leaveC()
		return e.dict(o, mem.Ref(u.Payload))
	}
	ident, err := e.mark(o)
	if err != nil {
		return err
	}
	newobj, err := r.call(e.deflt, []Value{o})
	if err != nil {
		return err
	}
	r.hold(newobj)
	if err := r.enterC(" while encoding a JSON object"); err != nil {
		return err
	}
	err = e.obj(newobj)
	r.leaveC()
	if err != nil {
		return err
	}
	return e.unmark(ident)
}

// list is encoder_listencode_list: a list or tuple, or what a subclass's iteration gives
// (PySequence_Fast). A list is walked live, its length read at each item, as C reads it.
func (e *jsonEnc) list(o Value) error {
	r := e.r
	var items []Value
	n := func() int { return len(items) }
	at := func(i int) Value { return items[i] }
	if o.Kind == model.KList {
		ref := mem.Ref(o.Payload)
		n = func() int { return r.listLen(ref) }
		at = func(i int) Value { return r.listAt(ref, i) }
	} else {
		var err error
		if items, err = r.items(o); err != nil {
			return err
		}
	}
	if n() == 0 {
		e.sb.WriteString("[]")
		return nil
	}
	ident, err := e.mark(o)
	if err != nil {
		return err
	}
	e.sb.WriteByte('[')
	for i := 0; i < n(); i++ {
		if i > 0 {
			e.sb.WriteString(e.itemSep)
		}
		it := at(i)
		r.hold(it)
		if err := e.obj(it); err != nil {
			return err
		}
	}
	if err := e.unmark(ident); err != nil {
		return err
	}
	e.sb.WriteByte(']')
	return nil
}

// dict is encoder_listencode_dict of o, whose dict storage is ref: its own entries in order, or
// the items() of a subclass or with sort_keys, sorted then.
func (e *jsonEnc) dict(o Value, ref mem.Ref) error {
	r := e.r
	if r.dictLen(ref) == 0 {
		e.sb.WriteString("{}")
		return nil
	}
	ident, err := e.mark(o)
	if err != nil {
		return err
	}
	e.sb.WriteByte('{')
	first := true
	if e.sortKeys || o.Kind != model.KDict {
		items, err := e.mappingItems(o, ref)
		if err != nil {
			return err
		}
		if e.sortKeys {
			if err := r.sortValues(items); err != nil {
				return err
			}
		}
		for _, it := range items {
			tu := r.unwrap(it)
			if tu.Kind != model.KTuple || r.tupleLen(mem.Ref(tu.Payload)) != 2 {
				return raise("ValueError", "items must return 2-tuples")
			}
			if err := e.keyValue(&first, r.tupleAt(mem.Ref(tu.Payload), 0), r.tupleAt(mem.Ref(tu.Payload), 1)); err != nil {
				return err
			}
		}
	} else {
		keys, vals := r.dictPairs(ref)
		for i := range keys {
			if err := e.keyValue(&first, keys[i], vals[i]); err != nil {
				return err
			}
		}
	}
	if err := e.unmark(ident); err != nil {
		return err
	}
	e.sb.WriteByte('}')
	return nil
}

// mappingItems is PyMapping_Items: a dict's (key, value) tuples, else list(o.items()).
func (e *jsonEnc) mappingItems(o Value, ref mem.Ref) ([]Value, error) {
	r := e.r
	if o.Kind == model.KDict {
		keys, vals := r.dictPairs(ref)
		out := make([]Value, len(keys))
		for i := range keys {
			t, err := r.newTuple([]Value{keys[i], vals[i]})
			if err != nil {
				return nil, err
			}
			out[i] = t
		}
		return out, nil
	}
	res, err := r.callMethod(o, "items")
	if err != nil {
		return nil, err
	}
	r.hold(res)
	if res.Kind == model.KList {
		return r.items(res)
	}
	it, err := r.getIter(res)
	if err != nil {
		if r.errIs(err, "TypeError") {
			return nil, raise("TypeError", "%.200s.items() returned a non-iterable (type %.200s)", r.typeName(o), r.typeName(res))
		}
		return nil, err
	}
	r.hold(it)
	var out []Value
	for {
		v, ok, err := r.next(it)
		if err != nil {
			return nil, err
		}
		if !ok {
			return out, nil
		}
		r.hold(v)
		out = append(out, v)
	}
}

// keyValue is encoder_encode_key_value.
func (e *jsonEnc) keyValue(first *bool, k, v Value) error {
	r := e.r
	key := k
	ku := r.unwrap(k)
	var text string
	var err error
	switch {
	case ku.Kind == value.KindString:
	case ku.Kind == model.KFloat:
		text, err = e.float(k, math.Float64frombits(ku.Payload))
	case k.Kind == model.KBool:
		text = jsonBool(k)
	case k.Kind == model.KNone:
		text = "null"
	case ku.Kind == model.KInt || ku.Kind == value.KindBigInt:
		text, err = e.int(ku)
	case e.skipKeys:
		return nil
	default:
		return raise("TypeError", "keys must be str, int, float, bool or None, not %.100s", r.typeName(k))
	}
	if err != nil {
		return err
	}
	if ku.Kind != value.KindString {
		if key, err = r.newStr(text); err != nil {
			return err
		}
	}
	if *first {
		*first = false
	} else {
		e.sb.WriteString(e.itemSep)
	}
	if err := e.str(key); err != nil {
		return err
	}
	e.sb.WriteString(e.keySep)
	return e.obj(v)
}

// dictPairs is a dict's keys and values in order, as PyDict_Next walks them.
func (r *Runtime) dictPairs(ref mem.Ref) ([]Value, []Value) {
	st := r.dictEntries(ref)
	var keys, vals []Value
	for i, n := 0, r.dictUsed(ref); i < n; i++ {
		k := r.recKey(st, i)
		if k.Kind == 0 {
			continue
		}
		keys = append(keys, k)
		vals = append(vals, r.recVal(st, i))
	}
	return keys, vals
}

func init() { lazyInits = append(lazyInits, lazyInit34) }
