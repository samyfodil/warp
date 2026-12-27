package runtime

import (
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/py/model"
)

// float.hex, float.fromhex and float.__getformat__, as Objects/floatobject.c has them.

// floatHex is float_hex: 0x, one hex digit before the point and thirteen after, and a decimal
// binary exponent; a subnormal keeps a 0 before the point.
func floatHex(x float64) string {
	switch {
	case math.IsNaN(x):
		return "nan"
	case math.IsInf(x, 0):
		if x < 0 {
			return "-inf"
		}
		return "inf"
	case x == 0:
		if math.Signbit(x) {
			return "-0x0.0p+0"
		}
		return "0x0.0p+0"
	}
	m, e := math.Frexp(math.Abs(x))
	shift := 1 - max(-1021-e, 0)
	m = math.Ldexp(m, shift)
	e -= shift
	var b strings.Builder
	if x < 0 {
		b.WriteByte('-')
	}
	b.WriteString("0x")
	d := int(m)
	b.WriteByte("0123456789abcdef"[d])
	m -= float64(d)
	b.WriteByte('.')
	for range 13 {
		m *= 16
		d = int(m)
		b.WriteByte("0123456789abcdef"[d])
		m -= float64(d)
	}
	b.WriteByte('p')
	if e >= 0 {
		b.WriteByte('+')
	}
	b.WriteString(strconv.Itoa(e))
	return b.String()
}

// floatFromHex is float_fromhex: optional whitespace and sign, inf or nan, or hex digits with an
// optional point, 0x prefix and p exponent, rounded half to even.
func floatFromHex(s string) (float64, error) {
	invalid := raise("ValueError", "invalid hexadecimal floating-point string")
	t := strings.TrimSpace(s)
	neg := false
	if t != "" && (t[0] == '+' || t[0] == '-') {
		neg, t = t[0] == '-', t[1:]
	}
	switch strings.ToLower(t) {
	case "inf", "infinity":
		return math.Copysign(math.Inf(1), map[bool]float64{false: 1, true: -1}[neg]), nil
	case "nan":
		return math.NaN(), nil
	}
	if strings.HasPrefix(t, "0x") || strings.HasPrefix(t, "0X") {
		t = t[2:]
	}
	mant, exp, hasExp := strings.Cut(strings.ToLower(t), "p")
	digits := 0
	for i := 0; i < len(mant); i++ {
		switch c := mant[i]; {
		case hexVal(c) >= 0:
			digits++
		case c == '.' && strings.IndexByte(mant[i+1:], '.') < 0:
		default:
			return 0, invalid
		}
	}
	if digits == 0 {
		return 0, invalid
	}
	if !hasExp {
		exp = "0"
	} else {
		e := exp
		if e != "" && (e[0] == '+' || e[0] == '-') {
			e = e[1:]
		}
		if e == "" || strings.Trim(e, "0123456789") != "" {
			return 0, invalid
		}
	}
	f, err := strconv.ParseFloat("0x"+mant+"p"+exp, 64)
	if err != nil {
		var ne *strconv.NumError
		if !errors.As(err, &ne) || ne.Err != strconv.ErrRange {
			return 0, invalid
		}
		if math.IsInf(f, 0) {
			return 0, raise("OverflowError", "hexadecimal value too large to represent as a float")
		}
	}
	if neg {
		f = -f
	}
	return f, nil
}

func lazyInit21() {
	def("hex", model.KFloat, selfUnwrapped(floatHexFn))
	defType(tyFloat, "fromhex", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("fromhex", args, 2, 2); err != nil {
			return Value{}, err
		}
		text, ok := r.strValue(args[1])
		if !ok {
			return Value{}, raise("TypeError", "fromhex() argument must be str, not %s", r.typeName(args[1]))
		}
		f, err := floatFromHex(text)
		if err != nil {
			return Value{}, err
		}
		return r.ofClass(args[0], tyFloat, Float(f))
	})
	defType(tyFloat, "__getformat__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__getformat__", args, 2, 2); err != nil {
			return Value{}, err
		}
		text, ok := r.strValue(args[1])
		if !ok {
			return Value{}, raise("TypeError", "__getformat__() argument must be str, not %s", r.typeName(args[1]))
		}
		switch text {
		case "double", "float":
			return r.newStr("IEEE, little-endian")
		}
		return Value{}, raise("ValueError", "__getformat__() argument 1 must be 'double' or 'float'")
	})
}

func init() { lazyInits = append(lazyInits, lazyInit21) }
