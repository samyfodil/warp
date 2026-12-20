package querystring

import (
	"math"
	"strconv"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/require"
)

// unhexTable is each hex digit's value, -1 for anything else.
var unhexTable = func() (t [256]int8) {
	for i := range t {
		t[i] = -1
	}
	for i, c := range "0123456789" {
		t[c] = int8(i)
	}
	for i, c := range "abcdef" {
		t[c] = int8(10 + i)
		t[c-'a'+'A'] = int8(10 + i)
	}
	return
}()

// noEscape marks what a query string leaves as it is: ! - . _ ~ ' ( ) * digits and letters.
var noEscape = func() (t [128]int8) {
	for _, c := range "!-._~'()*0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz" {
		t[c] = 1
	}
	return
}()

func isNoEscape(c uint16) bool { return int(c) < len(noEscape) && noEscape[c] == 1 }

func hexOf(i int) string { return hexTable[i] }

type mod struct {
	r *js.Runtime
	// exports is the module object, through which node's querystring calls its own escape,
	// unescape and unescapeBuffer, so that a program replacing them is heard.
	exports js.Value
	// qsEscape and qsUnescape are the module's own functions, which node tells from replacements.
	qsEscape, qsUnescape js.Value
	// decodeURIComponent and Buffer are as querystring found them.
	decodeURIComponent, buffer js.Value
}

func (m *mod) str(u units) (js.Value, error) { return m.r.ToValue(wtf8.Encode(u)) }

func (m *mod) val(x any) js.Value {
	v, err := m.r.ToValue(x)
	if err != nil {
		return js.Value{}
	}
	return v
}

// own is the module's current exports[name].
func (m *mod) own(name string) (js.Value, error) { return m.exports.Get(name) }

// unescapeBuffer is node's: s with %XX sequences decoded into bytes (and + made a space when
// decodeSpaces), in a Buffer.
func (q *mod) unescapeBuffer(call js.FunctionCall) (js.Value, error) {
	r := q.r
	s, decodeSpaces := call.Argument(0), call.Argument(1).ToBoolean()
	length, err := s.Get("length")
	if err != nil {
		return js.Value{}, err
	}
	alloc, err := q.buffer.Get("allocUnsafe")
	if err != nil {
		return js.Value{}, err
	}
	out, err := alloc.Call(q.buffer, length)
	if err != nil {
		return js.Value{}, err
	}
	str, err := s.ToString()
	if err != nil {
		return js.Value{}, err
	}
	in := wtf8.Decode(str)
	n, _ := length.ToNumber()
	size := int(n)
	charAt := func(i int) (int, bool) {
		if i < len(in) {
			return int(in[i]), true
		}
		return 0, false
	}
	b, _ := r.Bytes(out)
	outIndex := 0
	hasHex := false
	maxLength := float64(size - 2)
	for index := 0; index < size; {
		c, ok := charAt(index)
		if c == '+' && ok && decodeSpaces {
			b[outIndex] = ' '
			outIndex++
			index++
			continue
		}
		if c == '%' && ok && float64(index) < maxLength {
			index++
			hc, hok := charAt(index)
			hi := int8(-1)
			if hok && hc < 256 {
				hi = unhexTable[hc]
			}
			if hi < 0 {
				b[outIndex] = '%'
				outIndex++
				continue
			}
			index++
			lc, lok := charAt(index)
			lo := int8(-1)
			if lok && lc < 256 {
				lo = unhexTable[lc]
			}
			if lo < 0 {
				b[outIndex] = '%'
				outIndex++
				index--
				c, ok = hc, hok
			} else {
				hasHex = true
				c, ok = int(hi)*16+int(lo), true
			}
		}
		if ok {
			b[outIndex] = byte(c)
		} else {
			b[outIndex] = 0
		}
		outIndex++
		index++
	}
	if !hasHex {
		return out, nil
	}
	slice, err := out.Get("slice")
	if err != nil {
		return js.Value{}, err
	}
	return slice.Call(out, q.val(0), q.val(outIndex))
}

func (q *mod) qsUnescapeImpl(s, decodeSpaces js.Value) (js.Value, error) {
	v, err := q.decodeURIComponent.Call(js.Value{}, s)
	if err == nil {
		return v, nil
	}
	if _, isJS := err.(*js.Exception); !isJS {
		return js.Value{}, err
	}
	ub, err := q.own("unescapeBuffer")
	if err != nil {
		return js.Value{}, err
	}
	buf, err := ub.Call(q.exports, s, decodeSpaces)
	if err != nil {
		return js.Value{}, err
	}
	toString, err := buf.Get("toString")
	if err != nil {
		return js.Value{}, err
	}
	return toString.Call(buf)
}

func (q *mod) qsEscapeImpl(v js.Value) (js.Value, error) {
	if v.IsSymbol() {
		return js.Value{}, q.r.ThrowTypeError("Cannot convert a Symbol value to a string")
	}
	s, err := v.ToString()
	if err != nil {
		return js.Value{}, err
	}
	out, changed, err := encodeStr(q.r, wtf8.Decode(s), isNoEscape, hexOf)
	if err != nil {
		return js.Value{}, err
	}
	if !changed {
		return q.r.ToValue(s)
	}
	return q.str(out)
}

func isFinite(v js.Value) (float64, bool) {
	f, _ := v.ToNumber()
	return f, v.IsNumber() && !math.IsInf(f, 0) && !math.IsNaN(f)
}

// stringifyPrimitive and encodeStringified are node's renderings of a key or value.
func (q *mod) stringifyPrimitive(v js.Value) string {
	switch {
	case v.IsString():
		return v.String()
	case v.IsBigInt():
		return v.String()
	case v.IsBool():
		return v.String()
	}
	if _, ok := isFinite(v); ok {
		return v.String()
	}
	return ""
}

func (q *mod) convert(v, encode js.Value, own bool) (string, error) {
	call := func(s string) (string, error) {
		if own {
			out, err := q.qsEscapeImpl(q.val(s))
			return out.String(), err
		}
		out, err := encode.Call(js.Value{}, q.val(s))
		if err != nil {
			return "", err
		}
		return out.ToString()
	}
	if !own {
		return call(q.stringifyPrimitive(v))
	}
	switch {
	case v.IsString():
		if v.EqualsString("") {
			return "", nil
		}
		return call(v.String())
	case v.IsBigInt(), v.IsBool():
		return v.String(), nil
	}
	if f, ok := isFinite(v); ok {
		if math.Abs(f) < 1e21 {
			return v.String(), nil
		}
		return call(v.String())
	}
	return "", nil
}

func (q *mod) stringify(call js.FunctionCall) (js.Value, error) {
	r := q.r
	obj, sep, eq, options := call.Argument(0), call.Argument(1), call.Argument(2), call.Argument(3)
	if !sep.ToBoolean() {
		sep = q.val("&")
	}
	if !eq.ToBoolean() {
		eq = q.val("=")
	}
	encode, err := q.own("escape")
	if err != nil {
		return js.Value{}, err
	}
	if options.ToBoolean() {
		if encode, err = q.option(options, "encodeURIComponent", encode); err != nil {
			return js.Value{}, err
		}
	}
	own := encode.SameAs(q.qsEscape)
	if obj.IsNull() || !obj.IsObject() || obj.IsFunction() {
		return r.ToValue("")
	}
	keys, err := obj.Keys()
	if err != nil {
		return js.Value{}, err
	}
	var fields string
	add := func(v js.Value) error {
		s, err := v.ToString()
		fields += s
		return err
	}
	for _, k := range keys {
		v, err := obj.Get(k)
		if err != nil {
			return js.Value{}, err
		}
		ks, err := q.convert(q.val(k), encode, own)
		if err != nil {
			return js.Value{}, err
		}
		eqs, err := eq.ToString()
		if err != nil {
			return js.Value{}, err
		}
		ks += eqs
		if v.IsArray() {
			lv, err := v.Get("length")
			if err != nil {
				return js.Value{}, err
			}
			n, _ := lv.ToNumber()
			if n == 0 {
				continue
			}
			if fields != "" {
				if err := add(sep); err != nil {
					return js.Value{}, err
				}
			}
			for j := 0; j < int(n); j++ {
				if j > 0 {
					if err := add(sep); err != nil {
						return js.Value{}, err
					}
				}
				e, err := v.Get(strconv.Itoa(j))
				if err != nil {
					return js.Value{}, err
				}
				s, err := q.convert(e, encode, own)
				if err != nil {
					return js.Value{}, err
				}
				fields += ks + s
			}
		} else {
			if fields != "" {
				if err := add(sep); err != nil {
					return js.Value{}, err
				}
			}
			s, err := q.convert(v, encode, own)
			if err != nil {
				return js.Value{}, err
			}
			fields += ks + s
		}
	}
	return r.ToValue(fields)
}

// option is options[name] when that is a function, read twice as node's `typeof options[name] ===
// 'function'` and then the assignment read it; def otherwise.
func (q *mod) option(options js.Value, name string, def js.Value) (js.Value, error) {
	v, err := goutil.Get(q.r, options, q.val(name))
	if err != nil || !v.IsFunction() {
		return def, err
	}
	return goutil.Get(q.r, options, q.val(name))
}

func charCodes(s units) []int {
	out := make([]int, len(s))
	for i, c := range s {
		out[i] = int(c)
	}
	return out
}

func (q *mod) decodeStr(s units, decode js.Value) (js.Value, error) {
	sv, err := q.str(s)
	if err != nil {
		return js.Value{}, err
	}
	v, err := decode.Call(js.Value{}, sv)
	if err == nil {
		return v, nil
	}
	if _, isJS := err.(*js.Exception); !isJS {
		return js.Value{}, err
	}
	un, err := q.own("unescape")
	if err != nil {
		return js.Value{}, err
	}
	return un.Call(q.exports, sv, q.val(true))
}

func (q *mod) addKeyVal(obj js.Value, key, value units, keyEncoded, valEncoded bool, decode js.Value) error {
	k, err := q.str(key)
	if err != nil {
		return err
	}
	v, err := q.str(value)
	if err != nil {
		return err
	}
	if len(key) > 0 && keyEncoded {
		if k, err = q.decodeStr(key, decode); err != nil {
			return err
		}
	}
	if len(value) > 0 && valEncoded {
		if v, err = q.decodeStr(value, decode); err != nil {
			return err
		}
	}
	cur, err := obj.GetKey(k)
	if err != nil {
		return err
	}
	if cur.IsUndefined() {
		return obj.SetKey(k, v)
	}
	pop, err := goutil.Get(q.r, cur, q.val("pop"))
	if err != nil {
		return err
	}
	if pop.ToBoolean() {
		l, err := cur.Get("length")
		if err != nil {
			return err
		}
		return goutil.Set(q.r, cur, l, v)
	}
	pair, err := q.r.NewArray(cur, v)
	if err != nil {
		return err
	}
	return obj.SetKey(k, pair)
}

func (q *mod) parse(call js.FunctionCall) (js.Value, error) {
	r := q.r
	qsV, sep, eq, options := call.Argument(0), call.Argument(1), call.Argument(2), call.Argument(3)
	obj, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := obj.SetPrototype(q.val(nil)); err != nil {
		return js.Value{}, err
	}
	if !qsV.IsString() || qsV.EqualsString("") {
		return obj, nil
	}
	codesOf := func(v js.Value, def int) ([]int, error) {
		if !v.ToBoolean() {
			return []int{def}, nil
		}
		s, err := v.ToString()
		if err != nil {
			return nil, err
		}
		return charCodes(wtf8.Decode(s)), nil
	}
	sepCodes, err := codesOf(sep, '&')
	if err != nil {
		return js.Value{}, err
	}
	eqCodes, err := codesOf(eq, '=')
	if err != nil {
		return js.Value{}, err
	}
	sepLen, eqLen := len(sepCodes), len(eqCodes)
	pairs := 1000.0
	if options.ToBoolean() {
		// options.maxKeys is read as node reads it: for its type, for its sign, then for its value.
		get := func() (js.Value, error) { return goutil.Get(r, options, q.val("maxKeys")) }
		mk, err := get()
		if err != nil {
			return js.Value{}, err
		}
		if mk.IsNumber() {
			if mk, err = get(); err != nil {
				return js.Value{}, err
			}
			pairs = -1
			if n, _ := mk.ToNumber(); n > 0 {
				if mk, err = get(); err != nil {
					return js.Value{}, err
				}
				pairs, _ = mk.ToNumber()
			}
		}
	}
	decode, err := q.own("unescape")
	if err != nil {
		return js.Value{}, err
	}
	if options.ToBoolean() {
		if decode, err = q.option(options, "decodeURIComponent", decode); err != nil {
			return js.Value{}, err
		}
	}
	customDecode := !decode.SameAs(q.qsUnescape)
	qs := wtf8.Decode(qsV.String())
	lastPos, sepIdx, eqIdx := 0, 0, 0
	var key, value units
	keyEncoded, valEncoded := customDecode, customDecode
	plusChar := units{' '}
	if customDecode {
		plusChar = units{'%', '2', '0'}
	}
	encodeCheck := 0
	codeAt := func(codes []int, i int) int {
		if i < len(codes) {
			return codes[i]
		}
		return -1
	}
	for i := 0; i < len(qs); i++ {
		code := int(qs[i])
		if code == codeAt(sepCodes, sepIdx) {
			if sepIdx++; sepIdx == sepLen {
				end := i - sepIdx + 1
				if eqIdx < eqLen {
					if lastPos < end {
						key = append(key, qs[lastPos:end]...)
					} else if len(key) == 0 {
						if pairs--; pairs == 0 {
							return obj, nil
						}
						lastPos = i + 1
						sepIdx, eqIdx = 0, 0
						continue
					}
				} else if lastPos < end {
					value = append(value, qs[lastPos:end]...)
				}
				if err := q.addKeyVal(obj, key, value, keyEncoded, valEncoded, decode); err != nil {
					return js.Value{}, err
				}
				if pairs--; pairs == 0 {
					return obj, nil
				}
				keyEncoded, valEncoded = customDecode, customDecode
				key, value = nil, nil
				encodeCheck = 0
				lastPos = i + 1
				sepIdx, eqIdx = 0, 0
			}
			continue
		}
		sepIdx = 0
		if eqIdx < eqLen {
			if code == codeAt(eqCodes, eqIdx) {
				if eqIdx++; eqIdx == eqLen {
					end := i - eqIdx + 1
					if lastPos < end {
						key = append(key, qs[lastPos:end]...)
					}
					encodeCheck = 0
					lastPos = i + 1
				}
				continue
			}
			eqIdx = 0
			if !keyEncoded {
				if code == '%' {
					encodeCheck = 1
					continue
				} else if encodeCheck > 0 {
					if code < 256 && isHexTable[code] == 1 {
						if encodeCheck++; encodeCheck == 3 {
							keyEncoded = true
						}
						continue
					}
					encodeCheck = 0
				}
			}
			if code == '+' {
				if lastPos < i {
					key = append(key, qs[lastPos:i]...)
				}
				key = append(key, plusChar...)
				lastPos = i + 1
				continue
			}
		}
		if code == '+' {
			if lastPos < i {
				value = append(value, qs[lastPos:i]...)
			}
			value = append(value, plusChar...)
			lastPos = i + 1
		} else if !valEncoded {
			if code == '%' {
				encodeCheck = 1
			} else if encodeCheck > 0 {
				if code < 256 && isHexTable[code] == 1 {
					if encodeCheck++; encodeCheck == 3 {
						valEncoded = true
					}
				} else {
					encodeCheck = 0
				}
			}
		}
	}
	if lastPos < len(qs) {
		if eqIdx < eqLen {
			key = append(key, qs[lastPos:]...)
		} else if sepIdx < sepLen {
			value = append(value, qs[lastPos:]...)
		}
	} else if eqIdx == 0 && len(key) == 0 {
		return obj, nil
	}
	return obj, q.addKeyVal(obj, key, value, keyEncoded, valEncoded, decode)
}

func Require(r *js.Runtime, module js.Value) error {
	decodeURI, err := r.Get("decodeURIComponent")
	if err != nil {
		return err
	}
	buf, err := require.Require(r, "buffer")
	if err != nil {
		return err
	}
	bufferCtor, err := buf.Get("Buffer")
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	q := &mod{r: r, exports: exports, decodeURIComponent: decodeURI, buffer: bufferCtor}
	fn := func(name string, length int, f js.Func) (js.Value, error) {
		return goutil.Function(r, name, length, f)
	}
	unescapeBuffer, err := fn("unescapeBuffer", 2, q.unescapeBuffer)
	if err != nil {
		return err
	}
	if q.qsUnescape, err = fn("qsUnescape", 2, func(call js.FunctionCall) (js.Value, error) {
		return q.qsUnescapeImpl(call.Argument(0), call.Argument(1))
	}); err != nil {
		return err
	}
	if q.qsEscape, err = fn("qsEscape", 1, func(call js.FunctionCall) (js.Value, error) {
		return q.qsEscapeImpl(call.Argument(0))
	}); err != nil {
		return err
	}
	stringify, err := fn("stringify", 4, q.stringify)
	if err != nil {
		return err
	}
	parse, err := fn("parse", 4, q.parse)
	if err != nil {
		return err
	}
	for _, kv := range []struct {
		k string
		v js.Value
	}{{"unescapeBuffer", unescapeBuffer}, {"unescape", q.qsUnescape}, {"escape", q.qsEscape},
		{"stringify", stringify}, {"encode", stringify}, {"parse", parse}, {"decode", parse}} {
		if err := exports.Set(kv.k, kv.v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

func init() {
	require.RegisterCoreModule("querystring", Require)
}
