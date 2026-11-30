package errors

import (
	"math"
	"math/big"
	"strings"
	"unicode/utf16"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
)

// Node's coded errors (lib/internal/errors.js) with their exact messages, for core modules written
// in Go.

// Coded throws the realm's ctorName error carrying code, as node's NodeError does.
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

// inspectWith is util.inspect(v, opts) with opts built from key/value pairs.
func inspectWith(r *js.Runtime, v js.Value, kv ...any) (string, error) {
	opts, err := r.NewObject()
	if err != nil {
		return "", err
	}
	for i := 0; i+1 < len(kv); i += 2 {
		if err := opts.Set(kv[i].(string), kv[i+1]); err != nil {
			return "", err
		}
	}
	return Inspect(r, v, opts)
}

// units16 is a string's length in UTF-16 code units, as JS counts it.
func units16(s string) int { return wtf8.CountUnits(s) }

// sliceUnits is s.slice(0, n) in code units.
func sliceUnits(s string, n int) string { return wtf8.Encode(wtf8.Decode(s)[:n]) }

// SpecificType is node's determineSpecificType(v): how ERR_INVALID_ARG_TYPE and its kin name the
// value they received. It reads v as node does (a constructor's name through getters, `in`), so it
// throws what that throws.
func SpecificType(r *js.Runtime, v js.Value) (string, error) {
	switch {
	case v.IsNull():
		return "null", nil
	case v.IsUndefined():
		return "undefined", nil
	case v.IsBigInt():
		return "type bigint (" + v.String() + "n)", nil
	case v.IsNumber():
		if f, _ := v.ToNumber(); f == 0 && math.Signbit(f) {
			return "type number (-0)", nil
		}
		return "type number (" + v.String() + ")", nil
	case v.IsBool():
		return "type boolean (" + v.String() + ")", nil
	case v.IsSymbol():
		return "type symbol (" + v.String() + ")", nil
	case v.IsFunction():
		n, err := v.Get("name")
		if err != nil {
			return "", err
		}
		name, err := n.ToString()
		return "function " + name, err
	case v.IsObject():
		c, err := v.Get("constructor")
		if err != nil {
			return "", err
		}
		if c.ToBoolean() {
			has, err := c.Has("name")
			if err != nil {
				return "", err
			}
			if has {
				n, err := c.Get("name")
				if err != nil {
					return "", err
				}
				name, err := n.ToString()
				return "an instance of " + name, err
			}
		}
		return inspectWith(r, v, "depth", -1)
	}
	str := v.String()
	if units16(str) > 28 {
		str = sliceUnits(str, 25) + "..."
	}
	if !strings.Contains(str, "'") {
		return "type string ('" + str + "')", nil
	}
	return "type string (" + QuoteJSON(str) + ")", nil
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

var kTypes = []string{"string", "function", "number", "object", "Function", "Object", "boolean", "bigint", "symbol"}

// isClassName is /^([A-Z][a-z0-9]*)+$/.
func isClassName(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z':
		case i > 0 && (c >= 'a' && c <= 'z' || c >= '0' && c <= '9'):
		default:
			return false
		}
	}
	return true
}

func formatList(list []string, kind string) string {
	if len(list) < 3 {
		return strings.Join(list, " "+kind+" ")
	}
	return strings.Join(list[:len(list)-1], ", ") + ", " + kind + " " + list[len(list)-1]
}

// ArgTypeMessage is ERR_INVALID_ARG_TYPE's message for name, which must be one of expected (type
// names, class names or descriptions) and is actual.
func ArgTypeMessage(r *js.Runtime, name string, expected []string, actual js.Value) (string, error) {
	msg := "The "
	if strings.HasSuffix(name, " argument") {
		msg += name + " "
	} else if strings.Contains(name, ".") {
		msg += `"` + name + `" property `
	} else {
		msg += `"` + name + `" argument `
	}
	msg += "must be "
	var types, instances, other []string
	for _, v := range expected {
		switch {
		case contains(kTypes, v):
			types = append(types, strings.ToLower(v))
		case isClassName(v):
			instances = append(instances, v)
		default:
			other = append(other, v)
		}
	}
	if len(instances) > 0 {
		for i, t := range types {
			if t == "object" {
				types = append(types[:i:i], types[i+1:]...)
				instances = append(instances, "Object")
				break
			}
		}
	}
	if len(types) > 0 {
		if len(types) > 1 {
			msg += "one of type "
		} else {
			msg += "of type "
		}
		msg += formatList(types, "or")
		if len(instances) > 0 || len(other) > 0 {
			msg += " or "
		}
	}
	if len(instances) > 0 {
		msg += "an instance of " + formatList(instances, "or")
		if len(other) > 0 {
			msg += " or "
		}
	}
	if len(other) > 0 {
		if len(other) > 1 {
			msg += "one of " + formatList(other, "or")
		} else {
			if strings.ToLower(other[0]) != other[0] {
				msg += "an "
			}
			msg += other[0]
		}
	}
	t, err := SpecificType(r, actual)
	if err != nil {
		return "", err
	}
	return msg + ". Received " + t, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// ArgType throws ERR_INVALID_ARG_TYPE.
func ArgType(r *js.Runtime, name string, expected []string, actual js.Value) error {
	msg, err := ArgTypeMessage(r, name, expected, actual)
	if err != nil {
		return err
	}
	return Coded(r, "TypeError", ErrCodeInvalidArgType, msg)
}

// ArgValue throws ERR_INVALID_ARG_VALUE ("is invalid" for an empty reason).
func ArgValue(r *js.Runtime, name string, value js.Value, reason string) error {
	return argValue(r, "TypeError", name, value, reason)
}

// ArgValueRange is ArgValue as ERR_INVALID_ARG_VALUE.RangeError throws it.
func ArgValueRange(r *js.Runtime, name string, value js.Value, reason string) error {
	return argValue(r, "RangeError", name, value, reason)
}

func argValue(r *js.Runtime, ctor, name string, value js.Value, reason string) error {
	msg, err := ArgValueMessage(r, name, value, reason)
	if err != nil {
		return err
	}
	return Coded(r, ctor, ErrCodeInvalidArgValue, msg)
}

// ArgValueMessage is ERR_INVALID_ARG_VALUE's message ("is invalid" for an empty reason).
func ArgValueMessage(r *js.Runtime, name string, value js.Value, reason string) (string, error) {
	if reason == "" {
		reason = "is invalid"
	}
	inspected, err := Inspect(r, value)
	if err != nil {
		return "", err
	}
	if units16(inspected) > 128 {
		inspected = sliceUnits(inspected, 128) + "..."
	}
	kind := "argument"
	if strings.Contains(name, ".") {
		kind = "property"
	}
	return "The " + kind + " '" + name + "' " + reason + ". Received " + inspected, nil
}

// addNumericalSeparator writes an integer's digits in groups of three, as node's message does.
func addNumericalSeparator(val string) string {
	res := ""
	i := len(val)
	start := 0
	if strings.HasPrefix(val, "-") {
		start = 1
	}
	for ; i >= start+4; i -= 3 {
		res = "_" + val[i-3:i] + res
	}
	return val[:i] + res
}

// OutOfRange throws ERR_OUT_OF_RANGE: "The value of "<name>" is out of range. It must be <rng>.
// Received <input>", or name itself as the first sentence when replaceDefault is set.
func OutOfRange(r *js.Runtime, name, rng string, input js.Value, replaceDefault bool) error {
	msg, err := OutOfRangeMessage(r, name, rng, input, replaceDefault)
	if err != nil {
		return err
	}
	return Coded(r, "RangeError", ErrCodeOutOfRange, msg)
}

// OutOfRangeMessage is ERR_OUT_OF_RANGE's message.
func OutOfRangeMessage(r *js.Runtime, name, rng string, input js.Value, replaceDefault bool) (string, error) {
	msg := name
	if !replaceDefault {
		msg = `The value of "` + name + `" is out of range.`
	}
	var received string
	switch {
	case input.IsNumber():
		f, _ := input.ToNumber()
		if f == math.Trunc(f) && !math.IsInf(f, 0) && math.Abs(f) > 1<<32 {
			received = addNumericalSeparator(input.String())
			break
		}
		s, err := Inspect(r, input)
		if err != nil {
			return "", err
		}
		received = s
	case input.IsBigInt():
		received = input.String()
		lim := new(big.Int).Lsh(big.NewInt(1), 32)
		if n := input.ToBigInt(); n.CmpAbs(lim) > 0 {
			received = addNumericalSeparator(received)
		}
		received += "n"
	default:
		s, err := Inspect(r, input)
		if err != nil {
			return "", err
		}
		received = s
	}
	return msg + " It must be " + rng + ". Received " + received, nil
}

// UnknownEncoding throws ERR_UNKNOWN_ENCODING.
func UnknownEncoding(r *js.Runtime, enc js.Value) error {
	s, err := FormatS(r, enc)
	if err != nil {
		return err
	}
	return Coded(r, "TypeError", "ERR_UNKNOWN_ENCODING", "Unknown encoding: "+s)
}

// InvalidThis throws ERR_INVALID_THIS.
func InvalidThis(r *js.Runtime, typ string) error {
	return Coded(r, "TypeError", ErrCodeInvalidThis, `Value of "this" must be of type `+typ)
}

// MissingArgs throws ERR_MISSING_ARGS; a name of the form "a|b" stands for either of them.
func MissingArgs(r *js.Runtime, names ...string) error {
	wrapped := make([]string, len(names))
	for i, n := range names {
		alts := strings.Split(n, "|")
		for j, a := range alts {
			alts[j] = `"` + a + `"`
		}
		wrapped[i] = strings.Join(alts, " or ")
	}
	msg := "The " + formatList(wrapped, "and") + " argument"
	if len(names) > 1 {
		msg += "s"
	}
	return Coded(r, "TypeError", ErrCodeMissingArgs, msg+" must be specified")
}

// MissingOption throws ERR_MISSING_OPTION.
func MissingOption(r *js.Runtime, name string) error {
	return Coded(r, "TypeError", "ERR_MISSING_OPTION", name+" is required")
}

// InvalidReturnValue throws ERR_INVALID_RETURN_VALUE.
func InvalidReturnValue(r *js.Runtime, input, name string, value js.Value) error {
	t, err := SpecificType(r, value)
	if err != nil {
		return err
	}
	return Coded(r, "TypeError", "ERR_INVALID_RETURN_VALUE", "Expected "+input+` to be returned from the "`+name+`" function but got `+t+".")
}
