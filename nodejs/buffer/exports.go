package buffer

import (
	"encoding/base64"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
)

// installExports puts the module's exports on in node's order: Buffer, SlowBuffer, transcode,
// isUtf8, isAscii, kMaxLength, kStringMaxLength, btoa, atob, then constants and INSPECT_MAX_BYTES,
// then the lazy Blob, resolveObjectURL and File.
func (s *state) installExports() error {
	r, ex := s.r, s.exports
	slow, err := s.jsFn("SlowBuffer", 1, func(call js.FunctionCall) (js.Value, error) {
		if _, err := s.validateSize(call.Argument(0), call.This, sSlowBufferSize); err != nil {
			return js.Value{}, err
		}
		return s.newFast(call.Argument(0))
	})
	if err != nil {
		return err
	}
	if err := slow.SetPrototype(s.uint8Array); err != nil {
		return err
	}
	slowProto, err := slow.Get("prototype")
	if err != nil {
		return err
	}
	if err := slowProto.SetPrototype(s.uint8Proto); err != nil {
		return err
	}
	fns := []struct {
		name   string
		length int
		f      js.Func
	}{
		{"transcode", 3, s.transcode},
		{"isUtf8", 1, func(call js.FunctionCall) (js.Value, error) {
			return s.check(call.This, call.Argument(0), utf8.Valid, sIsUtf8Input, sIsUtf8Binding)
		}},
		{"isAscii", 1, func(call js.FunctionCall) (js.Value, error) {
			return s.check(call.This, call.Argument(0), func(b []byte) bool {
				for _, c := range b {
					if c >= 0x80 {
						return false
					}
				}
				return true
			}, sIsAsciiInput, sIsAsciiBinding)
		}},
	}
	if err := ex.Set("Buffer", s.buffer); err != nil {
		return err
	}
	if err := ex.Set("SlowBuffer", slow); err != nil {
		return err
	}
	for _, f := range fns {
		fn, err := s.jsFn(f.name, f.length, f.f)
		if err := s.assign(ex, f.name, fn, err); err != nil {
			return err
		}
	}
	if err := ex.Set("kMaxLength", float64(kMaxLength)); err != nil {
		return err
	}
	if err := ex.Set("kStringMaxLength", kStringMaxLength); err != nil {
		return err
	}
	btoa, err := s.jsFn("btoa", 1, s.btoa)
	if err := s.assign(ex, "btoa", btoa, err); err != nil {
		return err
	}
	atob, err := s.jsFn("atob", 1, s.atob)
	if err := s.assign(ex, "atob", atob, err); err != nil {
		return err
	}
	constants, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := constants.DefineDataProperty("MAX_LENGTH", s.num(kMaxLength), false, true, false); err != nil {
		return err
	}
	if err := constants.DefineDataProperty("MAX_STRING_LENGTH", s.num(kStringMaxLength), false, true, false); err != nil {
		return err
	}
	if err := ex.DefineDataProperty("constants", constants, false, true, false); err != nil {
		return err
	}
	get, err := s.jsFn("get", 0, func(js.FunctionCall) (js.Value, error) { return r.ToValue(s.inspectMaxBytes) })
	if err != nil {
		return err
	}
	set, err := s.jsFn("set", 1, func(call js.FunctionCall) (js.Value, error) {
		min := 0.0
		if err := errors.ValidateNumber(r, call.Argument(0), "INSPECT_MAX_BYTES", &min, nil); err != nil {
			return js.Value{}, err
		}
		s.inspectMaxBytes, _ = call.Argument(0).ToNumber()
		return js.Value{}, nil
	})
	if err != nil {
		return err
	}
	if err := ex.DefineAccessorProperty("INSPECT_MAX_BYTES", get, set, true, true); err != nil {
		return err
	}
	// node's order: internal/blob's Blob and resolveObjectURL, then internal/file's File.
	rank := map[string]int{"Blob": 0, "resolveObjectURL": 1, "File": 2}
	lazy := append(lazyExports[:0:0], lazyExports...)
	sort.SliceStable(lazy, func(i, j int) bool { return rank[lazy[i].name] < rank[lazy[j].name] })
	for _, e := range lazy {
		if err := defineLazyExport(r, ex, e.name, e.get); err != nil {
			return err
		}
	}
	return nil
}

func defineLazyExport(r *js.Runtime, exports js.Value, name string, get func(*js.Runtime) (js.Value, error)) error {
	return exports.SetLazyDataProperty(name, func() (js.Value, error) { return get(r) }, true)
}

// check is isUtf8 / isAscii over a TypedArray or ArrayBuffer, a wrong type thrown at input and a
// detached buffer by the binding's call at binding.
func (s *state) check(this, v js.Value, ok func([]byte) bool, input, binding bsite) (js.Value, error) {
	r := s.r
	buf := v
	if v.IsArrayBufferView() && r.TypedArrayName(v) != "" {
		buf, _ = r.ViewBuffer(v)
	} else if !s.isAnyArrayBuffer(v) {
		return js.Value{}, s.thrown(errors.ArgType(r, "input", []string{"ArrayBuffer", "Buffer", "TypedArray"}, v), this, input)
	}
	if r.WasDetached(buf) {
		err := errors.Throw(errors.NewNativeError(r, "Error", "ERR_INVALID_STATE", "Cannot validate on a detached buffer"))
		return js.Value{}, s.thrown(err, this, binding)
	}
	return r.ToValue(ok(s.bytes(v)))
}

// templateString is `${v}`, in the frames of chain when that can run the program's code or throw.
func (s *state) templateString(v, this js.Value, chain ...bsite) (string, error) {
	if !mayRun(v) {
		return v.ToString()
	}
	var str string
	err := s.within(this, chain, func() (err error) {
		str, err = v.ToString()
		return err
	})
	return str, err
}

// domException throws a DOMException named name.
func (s *state) domException(msg, name string) error {
	r := s.r
	ctor, err := r.Get("DOMException")
	if err != nil {
		return err
	}
	m, err := r.ToValue(msg)
	if err != nil {
		return err
	}
	n, err := r.ToValue(name)
	if err != nil {
		return err
	}
	e, err := r.New(ctor, m, n)
	if err != nil {
		return err
	}
	return r.Throw(e)
}

// btoa is the forgiving btoa: latin1 characters only, base64-encoded.
func (s *state) btoa(call js.FunctionCall) (js.Value, error) {
	r := s.r
	this := call.This
	if len(call.Arguments) == 0 {
		return js.Value{}, s.thrown(errors.MissingArgs(r, "input"), this, sBtoaArgs)
	}
	str, err := s.templateString(call.Argument(0), this, sBtoaInput)
	if err != nil {
		return js.Value{}, err
	}
	if wtf8.IsASCII(str) {
		return r.ToValue(base64.StdEncoding.EncodeToString([]byte(str)))
	}
	b := make([]byte, 0, len(str))
	for it := wtf8.NewUnits(str, 0); ; {
		u, ok := it.Next()
		if !ok {
			break
		}
		if u > 0xFF {
			return js.Value{}, s.thrown(s.domException("Invalid character", "InvalidCharacterError"), this, sBtoaInvalid)
		}
		b = append(b, byte(u))
	}
	return r.ToValue(base64.StdEncoding.EncodeToString(b))
}

// atob is the WHATWG forgiving-base64 decode, as a latin1 string.
func (s *state) atob(call js.FunctionCall) (js.Value, error) {
	r := s.r
	this := call.This
	if len(call.Arguments) == 0 {
		return js.Value{}, s.thrown(errors.MissingArgs(r, "input"), this, sAtobArgs)
	}
	str, err := s.templateString(call.Argument(0), this, sAtobInput)
	if err != nil {
		return js.Value{}, err
	}
	// The string's bytes: a character outside ASCII, whose bytes all are, fails the alphabet's check
	// before the length's matters, as the character does.
	data := make([]byte, 0, len(str))
	for i := 0; i < len(str); i++ {
		switch c := str[i]; c {
		case '\t', '\n', '\f', '\r', ' ':
		default:
			data = append(data, c)
		}
	}
	if len(data)%4 == 0 && len(data) > 0 && data[len(data)-1] == '=' {
		data = data[:len(data)-1]
		if len(data) > 0 && data[len(data)-1] == '=' {
			data = data[:len(data)-1]
		}
	}
	for _, u := range data {
		if !(u >= 'A' && u <= 'Z' || u >= 'a' && u <= 'z' || u >= '0' && u <= '9' || u == '+' || u == '/') {
			return js.Value{}, s.thrown(s.domException("Invalid character", "InvalidCharacterError"), this, sAtobInvalid)
		}
	}
	if len(data)%4 == 1 {
		err := s.domException("The string to be decoded is not correctly encoded.", "InvalidCharacterError")
		return js.Value{}, s.thrown(err, this, sAtobRemainder)
	}
	out, err := base64.RawStdEncoding.DecodeString(string(data))
	if err != nil {
		// A final group with bits set past its last byte decodes anyway, as the spec's algorithm does.
		out, _ = base64.RawStdEncoding.WithPadding(base64.NoPadding).Strict().DecodeString(string(data))
	}
	return r.ToValue(latin1String(out, 0xFF))
}

// transcode is buffer.transcode(source, fromEncoding, toEncoding): source decoded from one of
// node's ICU encodings and encoded in another; a character the target cannot hold becomes '?'.
func (s *state) transcode(call js.FunctionCall) (js.Value, error) {
	r := s.r
	this := call.This
	source, fromV, toV := call.Argument(0), call.Argument(1), call.Argument(2)
	if !s.isUint8Array(source) {
		return js.Value{}, s.thrown(errors.ArgType(r, "source", []string{"Buffer", "Uint8Array"}, source), this, sTranscodeSource)
	}
	if len(s.bytes(source)) == 0 {
		return s.newFast()
	}
	// The binding parses only a string encoding; any other value is its default, which transcode
	// does not support.
	norm := func(v js.Value) string {
		if e, ok := normalizeEncoding(v); ok {
			return encNames[e]
		}
		if v.IsString() {
			return v.String()
		}
		return ""
	}
	from, to := norm(fromV), norm(toV)
	supported := map[string]bool{"ascii": true, "latin1": true, "ucs2": true, "utf16le": true, "utf8": true}
	if !supported[from] || !supported[to] {
		ex, err := r.NewError("Error", "Unable to transcode Buffer [U_ILLEGAL_ARGUMENT_ERROR]")
		if err != nil {
			return js.Value{}, err
		}
		if err := ex.Set("code", "U_ILLEGAL_ARGUMENT_ERROR"); err != nil {
			return js.Value{}, err
		}
		if err := ex.Set("errno", 1); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, s.thrown(r.Throw(ex), this, sGenericNodeError, sWrappedFn, sTranscodeError)
	}
	src := s.bytes(source)
	var str string
	switch from {
	case "utf8":
		str = slice(src, encUTF8)
	case "ucs2", "utf16le":
		str = slice(src, encUCS2)
	default:
		str = latin1String(src, 0xFF)
	}
	var out []byte
	switch to {
	case "utf8":
		out = needleBytes(str, encUTF8)
	case "ucs2", "utf16le":
		out = needleBytes(str, encUCS2)
	default:
		limit := rune(0xFF)
		if to == "ascii" {
			limit = 0x7F
		}
		for _, c := range strings.ToValidUTF8(str, "�") {
			if c > limit {
				out = append(out, '?')
			} else {
				out = append(out, byte(c))
			}
		}
	}
	return s.fromBytes(out)
}
