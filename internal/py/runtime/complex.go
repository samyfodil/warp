package runtime

import (
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/fdlibm"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Complex numbers are docs/56 §7.24: a record of two floats, with CPython's arithmetic
// (complexobject.c's _Py_c_quot, c_powi and _Py_c_pow), repr and hash.

type cplx struct{ re, im float64 }

func (r *Runtime) newComplex(c cplx) (Value, error) {
	ref, err := r.newRecord(model.RecComplex, Float(c.re), Float(c.im))
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: model.KComplex, Payload: uint64(ref)}), nil
}

func (r *Runtime) cplxOf(v Value) cplx {
	ref := mem.Ref(v.Payload)
	return cplx{math.Float64frombits(r.field(ref, 0).Payload), math.Float64frombits(r.field(ref, 1).Payload)}
}

// asCplx is a complex operand: a complex, or an int or float as complex(x, 0).
func (r *Runtime) asCplx(v Value) (cplx, bool, error) {
	switch {
	case v.Kind == model.KComplex:
		return r.cplxOf(v), true, nil
	case v.Kind == model.KFloat:
		return cplx{math.Float64frombits(v.Payload), 0}, true, nil
	case isIntLike(v):
		f, err := r.toFloatChecked(v)
		return cplx{f, 0}, true, err
	}
	return cplx{}, false, nil
}

// toFloatChecked is an int or float as a float, OverflowError past the float range.
func (r *Runtime) toFloatChecked(v Value) (float64, error) {
	if v.Kind == model.KFloat {
		return math.Float64frombits(v.Payload), nil
	}
	if v.Kind != value.KindBigInt {
		return float64(int64(v.Payload)), nil
	}
	f, _ := new(big.Float).SetInt(r.bigOf(v)).Float64()
	if math.IsInf(f, 0) {
		return 0, raise("OverflowError", "int too large to convert to float")
	}
	return f, nil
}

func cprod(a, b cplx) cplx { return cplx{a.re*b.re - a.im*b.im, a.re*b.im + a.im*b.re} }

// cquot is _Py_c_quot, Smith's method; ok is false for a zero divisor.
func cquot(a, b cplx) (cplx, bool) {
	absRe, absIm := math.Abs(b.re), math.Abs(b.im)
	switch {
	case absRe >= absIm:
		if absRe == 0 {
			return cplx{}, false
		}
		ratio := b.im / b.re
		denom := b.re + b.im*ratio
		return cplx{(a.re + a.im*ratio) / denom, (a.im - a.re*ratio) / denom}, true
	case absIm >= absRe:
		ratio := b.re / b.im
		denom := b.re*ratio + b.im
		return cplx{(a.re*ratio + a.im) / denom, (a.im*ratio - a.re) / denom}, true
	}
	return cplx{math.NaN(), math.NaN()}, true
}

func cpowu(x cplx, n int64) cplx {
	r, p := cplx{1, 0}, x
	for mask := int64(1); mask > 0 && n >= mask; mask <<= 1 {
		if n&mask != 0 {
			r = cprod(r, p)
		}
		p = cprod(p, p)
	}
	return r
}

// cpow is complex_pow: repeated squaring for a small integral exponent, else _Py_c_pow's polar form.
func cpow(a, b cplx) (cplx, error) {
	if b.im == 0 && b.re == math.Floor(b.re) && math.Abs(b.re) <= 100 {
		n := int64(b.re)
		if n >= 0 {
			return cpowu(a, n), nil
		}
		q, ok := cquot(cplx{1, 0}, cpowu(a, -n))
		if !ok {
			return cplx{}, raise("ZeroDivisionError", "0.0 to a negative or complex power")
		}
		return q, nil
	}
	switch {
	case b.re == 0 && b.im == 0:
		return cplx{1, 0}, nil
	case a.re == 0 && a.im == 0:
		if b.im != 0 || b.re < 0 {
			return cplx{}, raise("ZeroDivisionError", "0.0 to a negative or complex power")
		}
		return cplx{}, nil
	}
	vabs := math.Hypot(a.re, a.im)
	length := fdlibm.Pow(vabs, b.re)
	at := atan2(a.im, a.re)
	phase := at * b.re
	if b.im != 0 {
		length /= math.Exp(at * b.im)
		phase += b.im * math.Log(vabs)
	}
	res := cplx{length * math.Cos(phase), length * math.Sin(phase)}
	if math.IsInf(res.re, 0) || math.IsInf(res.im, 0) {
		return cplx{}, raise("OverflowError", "complex exponentiation")
	}
	return res, nil
}

// complexBinary is an arithmetic operator with a complex operand; ok is false when the other
// operand is not a number.
func (r *Runtime) complexBinary(op bytecode.Op, a, b Value) (Value, bool, error) {
	x, okA, err := r.asCplx(a)
	if err != nil {
		return Value{}, true, err
	}
	y, okB, err := r.asCplx(b)
	if err != nil || !okA || !okB {
		return Value{}, err != nil, err
	}
	var c cplx
	switch op {
	case bytecode.OpPyAdd:
		c = cplx{x.re + y.re, x.im + y.im}
	case bytecode.OpPySub:
		c = cplx{x.re - y.re, x.im - y.im}
	case bytecode.OpPyMul:
		c = cprod(x, y)
	case bytecode.OpPyTrueDiv:
		q, ok := cquot(x, y)
		if !ok {
			return Value{}, true, raise("ZeroDivisionError", "complex division by zero")
		}
		c = q
	case bytecode.OpPyPow:
		if c, err = cpow(x, y); err != nil {
			return Value{}, true, err
		}
	default:
		return Value{}, true, raise("TypeError", "unsupported operand type(s) for %s: '%s' and '%s'", binNames[op], r.typeName(a), r.typeName(b))
	}
	v, err := r.newComplex(c)
	return v, true, err
}

// cplxPart formats one part as complex's repr does: the shortest repr, no ".0" on an integral value.
func cplxPart(f float64, sign bool) string {
	var s string
	switch {
	case math.IsNaN(f):
		s = "nan"
	case math.IsInf(f, 1):
		s = "inf"
	case math.IsInf(f, -1):
		s = "-inf"
	default:
		s = strings.TrimSuffix(model.FloatRepr(f), ".0")
	}
	if sign && !strings.HasPrefix(s, "-") {
		s = "+" + s
	}
	return s
}

func complexRepr(c cplx) string {
	if c.re == 0 && !math.Signbit(c.re) {
		return cplxPart(c.im, false) + "j"
	}
	return "(" + cplxPart(c.re, false) + cplxPart(c.im, true) + "j)"
}

// complexHash is complex_hash: hash(real) + 1000003*hash(imag).
func complexHash(c cplx) uint64 {
	h := floatHash(c.re) + 1000003*floatHash(c.im)
	if h == ^uint64(0) {
		h--
	}
	return h
}

// parseComplex is complex(str): [ws] ['('] [ws] real [sign imag j] | imag j [ws] [')'] [ws].
func parseComplex(s string) (cplx, bool) {
	s = strings.TrimSpace(numericText(s))
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "" || strings.ContainsAny(s, " \t\n") {
		return cplx{}, false
	}
	num := func(t string) (float64, bool) {
		switch strings.ToLower(strings.TrimLeft(t, "+-")) {
		case "", "_":
			return 0, false
		}
		f, err := value.ParseFloat(strings.ReplaceAll(t, "_", ""))
		return f, err == nil || strings.Contains(err.Error(), "range")
	}
	if !strings.HasSuffix(strings.ToLower(s), "j") {
		f, ok := num(s)
		return cplx{f, 0}, ok
	}
	body := s[:len(s)-1]
	// The split between real and imaginary parts is the last sign not part of an exponent.
	for i := len(body) - 1; i > 0; i-- {
		if (body[i] == '+' || body[i] == '-') && body[i-1] != 'e' && body[i-1] != 'E' {
			re, ok1 := num(body[:i])
			im, ok2 := 1.0, true
			switch body[i:] {
			case "+":
			case "-":
				im = -1
			default:
				im, ok2 = num(body[i:])
			}
			return cplx{re, im}, ok1 && ok2
		}
	}
	switch body {
	case "", "+":
		return cplx{0, 1}, true
	case "-":
		return cplx{0, -1}, true
	}
	im, ok := num(body)
	return cplx{0, im}, ok
}

// complexNew is complex(real=0, imag=0).
func (r *Runtime) complexNew(args []Value, kw map[string]Value) (Value, error) {
	if err := arity("complex", args, 0, 2); err != nil {
		return Value{}, err
	}
	re, okRe := kw["real"]
	if len(args) > 0 {
		re, okRe = args[0], true
	}
	im, okIm := kw["imag"]
	if len(args) > 1 {
		im, okIm = args[1], true
	}
	if okRe && re.Kind == value.KindString {
		if okIm {
			return Value{}, raise("TypeError", "complex() can't take second arg if first is a string")
		}
		c, ok := parseComplex(r.m.ReadString(mem.Ref(re.Payload)))
		if !ok {
			return Value{}, raise("ValueError", "complex() arg is a malformed string")
		}
		return r.newComplex(c)
	}
	// As complex_new: the first argument through its __complex__, the second never; either one a
	// complex as it is, else its float. The bool reports a complex part.
	part := func(v Value, first bool) (cplx, bool, error) {
		var err error
		if fn, ok := r.special(v, "__complex__"); ok && first {
			res, err := r.callSpecial(fn, v)
			if err != nil {
				return cplx{}, false, err
			}
			if u := r.unwrap(res); u.Kind == model.KComplex {
				return r.cplxOf(u), true, nil
			}
			return cplx{}, false, raise("TypeError", "__complex__ returned non-complex (type %s)", r.typeName(res))
		}
		if u := r.unwrap(v); u.Kind == model.KComplex {
			return r.cplxOf(u), true, nil
		}
		if fn, ok := r.special(v, "__float__"); ok {
			if v, err = r.callSpecial(fn, v); err != nil {
				return cplx{}, false, err
			}
		}
		c, ok, err := r.asCplx(v)
		if err == nil && !ok {
			which := "second argument must be a number"
			if first {
				which = "first argument must be a string or a number"
			}
			err = raise("TypeError", "complex() %s, not '%s'", which, r.typeName(v))
		}
		return c, false, err
	}
	// The cross terms only when a part is complex, so a signed zero survives.
	var a cplx
	var aComplex bool
	var err error
	if okRe {
		if a, aComplex, err = part(re, true); err != nil {
			return Value{}, err
		}
	}
	if okIm {
		if im.Kind == value.KindString {
			return Value{}, raise("TypeError", "complex() second arg can't be a string")
		}
		b, bComplex, err := part(im, false)
		if err != nil {
			return Value{}, err
		}
		res := cplx{a.re, b.re}
		if bComplex {
			res.re -= b.im
		}
		if aComplex {
			res.im += a.im
		}
		return r.newComplex(res)
	}
	return r.newComplex(a)
}

// formatComplex is format(c, spec), as complex_format does: each part through the float format
// (the imaginary one always signed), parentheses when no type is given, then the width, fill and
// alignment applied to the whole.
func (r *Runtime) formatComplex(c cplx, spec string) (Value, error) {
	if spec == "" {
		return r.newStr(complexRepr(c))
	}
	sp, err := parseSpec(spec)
	if err != nil {
		return Value{}, err
	}
	if err := sp.checkGrouping(0); err != nil {
		return Value{}, err
	}
	inner := func(sign byte) string {
		var b strings.Builder
		if sign != 0 {
			b.WriteByte(sign)
		}
		if sp.z {
			b.WriteByte('z')
		}
		if sp.alt {
			b.WriteByte('#')
		}
		if sp.grouping != 0 {
			b.WriteByte(sp.grouping)
		}
		if sp.precision >= 0 {
			b.WriteString("." + strconv.Itoa(sp.precision))
		}
		switch {
		case sp.typ != 0:
			b.WriteByte(sp.typ)
		case sp.precision >= 0:
			b.WriteByte('g')
		}
		return b.String()
	}
	part := func(f float64, sign byte) (string, error) {
		if sp.typ == 0 && sp.precision < 0 {
			s := cplxPart(f, sign == '+')
			if sign == ' ' && !strings.HasPrefix(s, "-") {
				s = " " + s
			}
			return s, nil
		}
		return r.format(Float(f), inner(sign))
	}
	reSign := sp.sign
	if reSign == '-' {
		reSign = 0
	}
	var body string
	if sp.typ == 0 && c.re == 0 && !math.Signbit(c.re) {
		im, err := part(c.im, reSign)
		if err != nil {
			return Value{}, err
		}
		body = im + "j"
	} else {
		re, err := part(c.re, reSign)
		if err != nil {
			return Value{}, err
		}
		im, err := part(c.im, '+')
		if err != nil {
			return Value{}, err
		}
		body = re + im + "j"
		if sp.typ == 0 {
			body = "(" + body + ")"
		}
	}
	sp.zero = false
	s, err := r.pad(body, "", sp, '>')
	if err != nil {
		return Value{}, err
	}
	return r.newStr(s)
}

func complexMethods() {
	def("conjugate", model.KComplex, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("conjugate", args[1:], 0, 0); err != nil {
			return Value{}, err
		}
		c := r.cplxOf(args[0])
		return r.newComplex(cplx{c.re, -c.im})
	})
	def("complex", 0, nil)
	defKw(0, "complex", []string{"real", "imag"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		return r.complexNew(args, kw)
	})
}
