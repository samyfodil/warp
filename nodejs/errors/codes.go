package errors

import (
	"fmt"
	"strings"
	"unicode/utf16"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
)

// Node's coded errors (internal/errors), for core modules written in Go.

// Coded throws NewKind's error of ctorName and code whose message is message.
func Coded(r *js.Runtime, ctorName, code, message string) error {
	return Throw(NewKind(r, ctorName, code, "%s", message))
}

// Inspect is util.inspect(v, ...opts).
func Inspect(r *js.Runtime, v js.Value, opts ...js.Value) (string, error) {
	f, err := utilInspect(r)
	if err != nil {
		return "", err
	}
	s, err := f.Call(js.Value{}, append([]js.Value{v}, opts...)...)
	if err != nil {
		return "", err
	}
	return s.String(), nil
}

// DetermineSpecificType is internal/errors' determineSpecificType(v). nodejs/util, which has
// internal/errors, sets it.
var DetermineSpecificType func(r *js.Runtime, v js.Value) (string, error)

// SpecificType is how ERR_INVALID_ARG_TYPE and its kin name the value they received, reading v as
// node does (a constructor's name through getters, `in`).
func SpecificType(r *js.Runtime, v js.Value) (string, error) {
	if DetermineSpecificType == nil {
		return "", fmt.Errorf("internal error: determineSpecificType needs internal/errors (nodejs/util)")
	}
	return DetermineSpecificType(r, v)
}

// QuoteJSON is JSON.stringify of a string: its code units, with the quote, the backslash, the
// controls and every lone surrogate escaped.
func QuoteJSON(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	const hex = "0123456789abcdef"
	escape := func(u uint16) {
		b.WriteString(`\u`)
		b.WriteByte(hex[u>>12])
		b.WriteByte(hex[u>>8&15])
		b.WriteByte(hex[u>>4&15])
		b.WriteByte(hex[u&15])
	}
	units := wtf8.Decode(s)
	for i := 0; i < len(units); i++ {
		u := units[i]
		switch {
		case u == '"':
			b.WriteString(`\"`)
		case u == '\\':
			b.WriteString(`\\`)
		case u == '\b':
			b.WriteString(`\b`)
		case u == '\f':
			b.WriteString(`\f`)
		case u == '\n':
			b.WriteString(`\n`)
		case u == '\r':
			b.WriteString(`\r`)
		case u == '\t':
			b.WriteString(`\t`)
		case u < 0x20:
			escape(u)
		case utf16.IsSurrogate(rune(u)):
			if u < 0xdc00 && i+1 < len(units) && units[i+1] >= 0xdc00 && units[i+1] <= 0xdfff {
				b.WriteString(wtf8.Encode(units[i : i+2]))
				i++
				continue
			}
			escape(u)
		default:
			b.WriteString(wtf8.Encode(units[i : i+1]))
		}
	}
	b.WriteByte('"')
	return b.String()
}

// FormatS is util.format('%s', v).
func FormatS(r *js.Runtime, v js.Value) (string, error) {
	req, err := RequireFunc(r)
	if err != nil {
		return "", err
	}
	name, err := r.ToValue("util")
	if err != nil {
		return "", err
	}
	util, err := r.Call(req, js.Value{}, name)
	if err != nil {
		return "", err
	}
	format, err := util.Get("format")
	if err != nil {
		return "", err
	}
	spec, err := r.ToValue("%s")
	if err != nil {
		return "", err
	}
	s, err := format.Call(util, spec, v)
	if err != nil {
		return "", err
	}
	return s.String(), nil
}

// values are Go values as JS values, the arguments of a code's class.
func values(r *js.Runtime, vs ...any) ([]js.Value, error) {
	out := make([]js.Value, len(vs))
	for i, v := range vs {
		if jv, ok := v.(js.Value); ok {
			out[i] = jv
			continue
		}
		var err error
		if out[i], err = r.ToValue(v); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ThrowNew throws `new codes[code](...args)` (of its class of kind, when kind is not empty), args Go
// values ToValue converts.
func ThrowNew(r *js.Runtime, kind, code string, args ...any) error {
	vs, err := values(r, args...)
	if err != nil {
		return err
	}
	return Throw(New(r, kind, code, vs...))
}

// stringArray is a JS array of ss.
func stringArray(r *js.Runtime, ss []string) (js.Value, error) {
	vs := make([]any, len(ss))
	for i, s := range ss {
		vs[i] = s
	}
	list, err := values(r, vs...)
	if err != nil {
		return js.Value{}, err
	}
	return r.NewArray(list...)
}

// ArgType throws ERR_INVALID_ARG_TYPE: name must be one of expected (type names, class names or
// descriptions), and is actual.
func ArgType(r *js.Runtime, name string, expected []string, actual js.Value) error {
	arr, err := stringArray(r, expected)
	if err != nil {
		return err
	}
	return ThrowNew(r, "", ErrCodeInvalidArgType, name, arr, actual)
}

// ArgValue throws ERR_INVALID_ARG_VALUE, whose reason is "is invalid" when empty.
func ArgValue(r *js.Runtime, name string, value js.Value, reason string) error {
	return argValue(r, "", name, value, reason)
}

// ArgValueRange is ArgValue as ERR_INVALID_ARG_VALUE.RangeError throws it.
func ArgValueRange(r *js.Runtime, name string, value js.Value, reason string) error {
	return argValue(r, "RangeError", name, value, reason)
}

func argValue(r *js.Runtime, kind, name string, value js.Value, reason string) error {
	if reason == "" {
		return ThrowNew(r, kind, ErrCodeInvalidArgValue, name, value)
	}
	return ThrowNew(r, kind, ErrCodeInvalidArgValue, name, value, reason)
}

// OutOfRange throws ERR_OUT_OF_RANGE: "The value of "<name>" is out of range. It must be <rng>.
// Received <input>", or name itself as the first sentence when replaceDefault is set.
func OutOfRange(r *js.Runtime, name, rng string, input js.Value, replaceDefault bool) error {
	return ThrowNew(r, "", ErrCodeOutOfRange, name, rng, input, replaceDefault)
}

// UnknownEncoding throws ERR_UNKNOWN_ENCODING.
func UnknownEncoding(r *js.Runtime, enc js.Value) error {
	return ThrowNew(r, "", "ERR_UNKNOWN_ENCODING", enc)
}

// InvalidThis throws ERR_INVALID_THIS.
func InvalidThis(r *js.Runtime, typ string) error {
	return ThrowNew(r, "", ErrCodeInvalidThis, typ)
}

// MissingArgs throws ERR_MISSING_ARGS; a name of the form "a|b" stands for either of them, as an
// array of the names does for node's.
func MissingArgs(r *js.Runtime, names ...string) error {
	args := make([]any, len(names))
	for i, n := range names {
		if !strings.Contains(n, "|") {
			args[i] = n
			continue
		}
		var err error
		if args[i], err = stringArray(r, strings.Split(n, "|")); err != nil {
			return err
		}
	}
	return ThrowNew(r, "", ErrCodeMissingArgs, args...)
}

// MissingOption throws ERR_MISSING_OPTION.
func MissingOption(r *js.Runtime, name string) error {
	return ThrowNew(r, "", "ERR_MISSING_OPTION", name)
}

// InvalidReturnValue throws ERR_INVALID_RETURN_VALUE.
func InvalidReturnValue(r *js.Runtime, input, name string, value js.Value) error {
	return ThrowNew(r, "", "ERR_INVALID_RETURN_VALUE", input, name, value)
}
