// Package punycode is Node.js's deprecated "punycode" core module: punycode.js 2.1.0 as node ships
// it (lib/punycode.js, v23.11.1), in Go over the UTF-16 code units JS strings are.
package punycode

import (
	"math"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

type units = []uint16

// Bootstring parameters.
const (
	maxInt        = 2147483647
	base          = 36
	tMin          = 1
	tMax          = 26
	skew          = 38
	damp          = 700
	initialBias   = 72
	initialN      = 128
	delimiter     = '-'
	baseMinusTMin = base - tMin
)

var messages = map[string]string{
	"overflow":      "Overflow: input needs wider integers to process",
	"not-basic":     "Illegal input >= 0x80 (not a basic code point)",
	"invalid-input": "Invalid input",
}

type mod struct {
	r *js.Runtime
	// split, replace, lastIndexOf and charCodeAt are String.prototype's: a String object's methods
	// are these, and run as on the string it holds.
	split, lastIndexOf, charCodeAt js.Value
}

func (m *mod) fail(kind string) error {
	e, err := m.r.NewError("RangeError", messages[kind])
	if err != nil {
		return err
	}
	return m.r.Throw(e)
}

// stringOf is the string a punycode function works on: a string, or a String object whose method
// method is String.prototype's. Anything else throws what node's code throws reading through it:
// a TypeError naming how it was used.
func (m *mod) stringOf(v js.Value, name, method string, proto js.Value) (units, error) {
	if v.IsString() {
		return wtf8.Decode(v.String()), nil
	}
	f, err := goutil.Get(m.r, v, mustValue(m.r, method))
	if err != nil {
		return nil, err
	}
	if !f.IsFunction() {
		return nil, m.r.ThrowTypeError("%s.%s is not a function", name, method)
	}
	if f.SameAs(proto) {
		s, err := v.ToString()
		return wtf8.Decode(s), err
	}
	res, err := f.Call(v)
	if err != nil {
		return nil, err
	}
	s, err := res.ToString()
	return wtf8.Decode(s), err
}

func mustValue(r *js.Runtime, x any) js.Value {
	v, err := r.ToValue(x)
	if err != nil {
		return js.Value{}
	}
	return v
}

func basicToDigit(c int) int {
	switch {
	case c >= 0x30 && c < 0x3A:
		return 26 + (c - 0x30)
	case c >= 0x41 && c < 0x5B:
		return c - 0x41
	case c >= 0x61 && c < 0x7B:
		return c - 0x61
	}
	return base
}

func digitToBasic(digit int, flag bool) int {
	d := digit + 22
	if digit < 26 {
		d += 75
	}
	if flag {
		d -= 32
	}
	return d
}

func adapt(delta, numPoints int, firstTime bool) int {
	k := 0
	if firstTime {
		delta /= damp
	} else {
		delta >>= 1
	}
	delta += delta / numPoints
	for ; delta > baseMinusTMin*tMax>>1; k += base {
		delta /= baseMinusTMin
	}
	return int(math.Floor(float64(k) + float64((baseMinusTMin+1)*delta)/float64(delta+skew)))
}

func threshold(k, bias int) int {
	switch {
	case k <= bias:
		return tMin
	case k >= bias+tMax:
		return tMax
	}
	return k - bias
}

// ucs2decode is the code points of s, a lone surrogate standing for itself.
func ucs2decode(s units) []int {
	var out []int
	for i := 0; i < len(s); {
		v := int(s[i])
		i++
		if v >= 0xD800 && v <= 0xDBFF && i < len(s) {
			extra := int(s[i])
			i++
			if extra&0xFC00 == 0xDC00 {
				out = append(out, (v&0x3FF)<<10+(extra&0x3FF)+0x10000)
				continue
			}
			out = append(out, v)
			i--
			continue
		}
		out = append(out, v)
	}
	return out
}

// fromCodePoint is String.fromCodePoint, looked up when called as node's code does.
func (m *mod) fromCodePoint() (js.Value, error) {
	str, err := m.r.Get("String")
	if err != nil {
		return js.Value{}, err
	}
	return goutil.Get(m.r, str, mustValue(m.r, "fromCodePoint"))
}

func (m *mod) decode(input units) (js.Value, error) {
	basic := -1
	for j := len(input) - 1; j >= 0; j-- {
		if input[j] == delimiter {
			basic = j
			break
		}
	}
	return m.decodeWith(float64(len(input)), float64(basic), func(i int) (float64, error) { return float64(input[i]), nil })
}

// decodeWith is punycode's decode over input as node's code reads it: its length, the index of its
// last delimiter, and its code units one at a time (NaN past the end, as charCodeAt gives).
func (m *mod) decodeWith(inputLength, basicIndex float64, at func(int) (float64, error)) (js.Value, error) {
	var output []float64
	i, n, bias := 0, initialN, initialBias
	basic := 0
	if basicIndex > 0 {
		basic = int(basicIndex)
	}
	for j := 0; j < basic; j++ {
		c, err := at(j)
		if err != nil {
			return js.Value{}, err
		}
		if c >= 0x80 {
			return js.Value{}, m.fail("not-basic")
		}
		output = append(output, c)
	}
	index := 0
	if basic > 0 {
		index = basic + 1
	}
	for float64(index) < inputLength {
		oldi := i
		for w, k := 1, base; ; k += base {
			if float64(index) >= inputLength {
				return js.Value{}, m.fail("invalid-input")
			}
			c, err := at(index)
			if err != nil {
				return js.Value{}, err
			}
			index++
			digit := base
			if c == math.Trunc(c) && c >= 0 && c < 0x7B {
				digit = basicToDigit(int(c))
			}
			if digit >= base {
				return js.Value{}, m.fail("invalid-input")
			}
			if digit > (maxInt-i)/w {
				return js.Value{}, m.fail("overflow")
			}
			i += digit * w
			t := threshold(k, bias)
			if digit < t {
				break
			}
			baseMinusT := base - t
			if w > maxInt/baseMinusT {
				return js.Value{}, m.fail("overflow")
			}
			w *= baseMinusT
		}
		out := len(output) + 1
		bias = adapt(i-oldi, out, oldi == 0)
		if i/out > maxInt-n {
			return js.Value{}, m.fail("overflow")
		}
		n += i / out
		i %= out
		output = append(output[:i], append([]float64{float64(n)}, output[i:]...)...)
		i++
	}
	f, err := m.fromCodePoint()
	if err != nil {
		return js.Value{}, err
	}
	args := make([]js.Value, len(output))
	for k, c := range output {
		args[k] = mustValue(m.r, c)
	}
	return f.Call(js.Value{}, args...)
}

// decodeValue is decode(input) for whatever input is: a string, a String object, or a value whose
// own lastIndexOf and charCodeAt node's code calls.
func (m *mod) decodeValue(input js.Value) (js.Value, error) {
	r := m.r
	if input.IsString() {
		return m.decode(wtf8.Decode(input.String()))
	}
	lengthV, err := goutil.Get(r, input, mustValue(r, "length"))
	if err != nil {
		return js.Value{}, err
	}
	lastIndexOf, err := goutil.Get(r, input, mustValue(r, "lastIndexOf"))
	if err != nil {
		return js.Value{}, err
	}
	if !lastIndexOf.IsFunction() {
		return js.Value{}, r.ThrowTypeError("input.lastIndexOf is not a function")
	}
	if lastIndexOf.SameAs(m.lastIndexOf) {
		s, err := input.ToString()
		if err != nil {
			return js.Value{}, err
		}
		return m.decode(wtf8.Decode(s))
	}
	basicV, err := lastIndexOf.Call(input, mustValue(r, "-"))
	if err != nil {
		return js.Value{}, err
	}
	length, _ := lengthV.ToNumber()
	basic, _ := basicV.ToNumber()
	return m.decodeWith(length, basic, func(i int) (float64, error) {
		charCodeAt, err := goutil.Get(r, input, mustValue(r, "charCodeAt"))
		if err != nil {
			return 0, err
		}
		if !charCodeAt.IsFunction() {
			return 0, r.ThrowTypeError("input.charCodeAt is not a function")
		}
		c, err := charCodeAt.Call(input, mustValue(r, i))
		if err != nil {
			return 0, err
		}
		return c.ToNumber()
	})
}

func (m *mod) encode(input units) (units, error) {
	var output units
	cps := ucs2decode(input)
	inputLength := len(cps)
	n, delta, bias := initialN, 0, initialBias
	for _, c := range cps {
		if c < 0x80 {
			output = append(output, uint16(c))
		}
	}
	basicLength := len(output)
	handled := basicLength
	if basicLength > 0 {
		output = append(output, delimiter)
	}
	for handled < inputLength {
		mn := maxInt
		for _, c := range cps {
			if c >= n && c < mn {
				mn = c
			}
		}
		handledPlusOne := handled + 1
		if mn-n > (maxInt-delta)/handledPlusOne {
			return nil, m.fail("overflow")
		}
		delta += (mn - n) * handledPlusOne
		n = mn
		for _, c := range cps {
			if c < n {
				if delta++; delta > maxInt {
					return nil, m.fail("overflow")
				}
			}
			if c == n {
				q := delta
				for k := base; ; k += base {
					t := threshold(k, bias)
					if q < t {
						break
					}
					qMinusT := q - t
					baseMinusT := base - t
					output = append(output, uint16(digitToBasic(t+qMinusT%baseMinusT, false)))
					q = qMinusT / baseMinusT
				}
				output = append(output, uint16(digitToBasic(q, false)))
				bias = adapt(delta, handledPlusOne, handled == basicLength)
				delta = 0
				handled++
			}
		}
		delta++
		n++
	}
	if output == nil {
		output = units{}
	}
	return output, nil
}

func isSeparator(c uint16) bool { return c == 0x2E || c == 0x3002 || c == 0xFF0E || c == 0xFF61 }

func hasNonASCII(s units) bool {
	for _, c := range s {
		if c > 0x7F {
			return true
		}
	}
	return false
}

func splitUnits(s units, sep uint16) []units {
	var out []units
	start := 0
	for i, c := range s {
		if c == sep {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// mapDomain applies label to each label of domain, the local part of an email address left as it is.
func (m *mod) mapDomain(input js.Value, label func(units) (units, error)) (js.Value, error) {
	domain, err := m.stringOf(input, "domain", "split", m.split)
	if err != nil {
		return js.Value{}, err
	}
	var result units
	if parts := splitUnits(domain, '@'); len(parts) > 1 {
		result = append(append(result, parts[0]...), '@')
		domain = parts[1]
	}
	normalized := make(units, len(domain))
	for i, c := range domain {
		if isSeparator(c) {
			c = '.'
		}
		normalized[i] = c
	}
	labels := splitUnits(normalized, '.')
	mapped := make([]units, len(labels))
	for i := len(labels) - 1; i >= 0; i-- {
		if mapped[i], err = label(labels[i]); err != nil {
			return js.Value{}, err
		}
	}
	for i, l := range mapped {
		if i > 0 {
			result = append(result, '.')
		}
		result = append(result, l...)
	}
	return m.r.ToValue(wtf8.Encode(result))
}

func (m *mod) toUnicode(call js.FunctionCall) (js.Value, error) {
	return m.mapDomain(call.Argument(0), func(s units) (units, error) {
		if len(s) < 4 || s[0] != 'x' || s[1] != 'n' || s[2] != '-' || s[3] != '-' {
			return s, nil
		}
		lower, err := m.lowerCase(s[4:])
		if err != nil {
			return nil, err
		}
		v, err := m.decode(lower)
		if err != nil {
			return nil, err
		}
		return wtf8.Decode(v.String()), nil
	})
}

func (m *mod) lowerCase(s units) (units, error) {
	v := mustValue(m.r, wtf8.Encode(s))
	f, err := v.Get("toLowerCase")
	if err != nil {
		return nil, err
	}
	out, err := f.Call(v)
	if err != nil {
		return nil, err
	}
	return wtf8.Decode(out.String()), nil
}

func (m *mod) toASCII(call js.FunctionCall) (js.Value, error) {
	return m.mapDomain(call.Argument(0), func(s units) (units, error) {
		if !hasNonASCII(s) {
			return s, nil
		}
		out, err := m.encode(s)
		if err != nil {
			return nil, err
		}
		return append(units{'x', 'n', '-', '-'}, out...), nil
	})
}

// ucs2Input is ucs2decode's and encode's view of its argument: node's reads string.length, then
// string.charCodeAt for each code unit, so a value whose length is not a positive number reads as
// empty.
func (m *mod) ucs2Input(v js.Value) (units, error) {
	if v.IsString() {
		return wtf8.Decode(v.String()), nil
	}
	l, err := goutil.Get(m.r, v, mustValue(m.r, "length"))
	if err != nil {
		return nil, err
	}
	if n, _ := l.ToNumber(); !(n > 0) {
		return units{}, nil
	}
	return m.stringOf(v, "string", "charCodeAt", m.charCodeAt)
}

func Require(r *js.Runtime, module js.Value) error {
	if !builtin.IsInsideNodeModules(r, 100, true) {
		process, err := require.Require(r, "process")
		if err != nil {
			return err
		}
		emit, err := process.Get("emitWarning")
		if err != nil {
			return err
		}
		if _, err := emit.Call(process, mustValue(r, "The `punycode` module is deprecated. Please use a userland alternative instead."),
			mustValue(r, "DeprecationWarning"), mustValue(r, "DEP0040")); err != nil {
			return err
		}
	}
	proto, err := goutil.Global(r, "String", "prototype")
	if err != nil {
		return err
	}
	m := &mod{r: r}
	for _, f := range []struct {
		name string
		dst  *js.Value
	}{{"split", &m.split}, {"lastIndexOf", &m.lastIndexOf}, {"charCodeAt", &m.charCodeAt}} {
		if *f.dst, err = proto.Get(f.name); err != nil {
			return err
		}
	}
	fn := func(name string, f js.Func) (js.Value, error) { return goutil.Function(r, name, 1, f) }
	ucs2decodeFn, err := fn("ucs2decode", func(call js.FunctionCall) (js.Value, error) {
		s, err := m.ucs2Input(call.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		cps := ucs2decode(s)
		vals := make([]js.Value, len(cps))
		for i, c := range cps {
			vals[i] = mustValue(r, c)
		}
		return r.NewArray(vals...)
	})
	if err != nil {
		return err
	}
	ucs2encodeFn, err := r.NewMethod("ucs2encode", 1, func(call js.FunctionCall) (js.Value, error) {
		items, err := r.Iterate(call.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		f, err := m.fromCodePoint()
		if err != nil {
			return js.Value{}, err
		}
		return f.Call(js.Value{}, items...)
	})
	if err != nil {
		return err
	}
	decodeFn, err := fn("decode", func(call js.FunctionCall) (js.Value, error) { return m.decodeValue(call.Argument(0)) })
	if err != nil {
		return err
	}
	encodeFn, err := fn("encode", func(call js.FunctionCall) (js.Value, error) {
		in, err := m.ucs2Input(call.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		out, err := m.encode(in)
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(wtf8.Encode(out))
	})
	if err != nil {
		return err
	}
	toASCIIFn, err := fn("toASCII", m.toASCII)
	if err != nil {
		return err
	}
	toUnicodeFn, err := fn("toUnicode", m.toUnicode)
	if err != nil {
		return err
	}
	ucs2, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := ucs2.Set("decode", ucs2decodeFn); err != nil {
		return err
	}
	if err := ucs2.Set("encode", ucs2encodeFn); err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, kv := range []struct {
		k string
		v any
	}{{"version", "2.1.0"}, {"ucs2", ucs2}, {"decode", decodeFn}, {"encode", encodeFn}, {"toASCII", toASCIIFn}, {"toUnicode", toUnicodeFn}} {
		if err := exports.Set(kv.k, kv.v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

func init() {
	require.RegisterCoreModule("punycode", Require)
}
