package util

import (
	"math/big"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// export runs fn in the frame of the export callee called on this, as a call of node's function
// at name's line:col.
func (m *inspectMod) export(name string, line, col int, this, callee js.Value, fn func() error) error {
	return m.u.in(m.site(name, line, col), this, callee, fn)
}

func (m *inspectMod) formatCall(c js.FunctionCall) (js.Value, error) {
	var out string
	err := m.export("format", 2223, 10, c.This, m.formatFn, func() (err error) {
		out, err = m.formatWithOptionsInternal(js.Value{}, c.Arguments)
		return err
	})
	if err != nil {
		return js.Value{}, err
	}
	return m.str(out), nil
}

func (m *inspectMod) formatWithOptionsCall(c js.FunctionCall) (js.Value, error) {
	var out string
	err := m.export("formatWithOptions", 2227, 3, c.This, m.formatWithOptionsFn, func() error {
		opts := c.Argument(0)
		if _, err := Validate(m.r, ValidateObject, opts, m.str("inspectOptions"), m.r.Number(2)); err != nil {
			return err
		}
		var args []js.Value
		if len(c.Arguments) > 1 {
			args = c.Arguments[1:]
		}
		m.at("formatWithOptions", 2228, 10)
		var err error
		out, err = m.formatWithOptionsInternal(opts, args)
		return err
	})
	if err != nil {
		return js.Value{}, err
	}
	return m.str(out), nil
}

// Format is util.format(...args) for a Go caller.
func Format(r *js.Runtime, args ...js.Value) (string, error) {
	m, err := inspectOf(r)
	if err != nil {
		return "", err
	}
	return m.formatWithOptionsInternal(js.Value{}, args)
}

// formatWithOptionsInternal is node's formatWithOptionsInternal(inspectOptions, args), in its
// frame.
func (m *inspectMod) formatWithOptionsInternal(inspectOptions js.Value, args []js.Value) (string, error) {
	if len(args) == 1 && args[0].IsString() {
		return args[0].String(), nil
	}
	var out string
	err := m.in("formatWithOptionsInternal", 2366, 40, func() (err error) {
		out, err = m.formatArgs(inspectOptions, args)
		return err
	})
	return out, err
}

func (m *inspectMod) formatArgs(inspectOptions js.Value, args []js.Value) (string, error) {
	const fn = "formatWithOptionsInternal"
	r := m.r
	a := 0
	var str strings.Builder
	join := ""
	arg := func() js.Value {
		a++
		return args[a]
	}
	if len(args) > 0 && args[0].IsString() {
		first := args[0].String()
		lastPos := 0
		for i := 0; i < len(first)-1; i++ {
			if first[i] != '%' {
				continue
			}
			i++
			nextChar := first[i]
			if a+1 == len(args) {
				if nextChar == '%' {
					str.WriteString(first[lastPos:i])
					lastPos = i + 1
				}
				continue
			}
			var tempStr string
			var err error
			switch nextChar {
			case 's':
				tempArg := arg()
				switch {
				case tempArg.IsNumber():
					m.at(fn, 2268, 27)
					tempStr, err = m.formatNumberNoColor(tempArg, inspectOptions)
				case tempArg.IsBigInt():
					m.at(fn, 2270, 27)
					tempStr, err = m.formatBigIntNoColor(tempArg, inspectOptions)
				default:
					builtinToString := false
					if tempArg.IsObject() && !tempArg.IsFunction() {
						m.at(fn, 2273, 27)
						if builtinToString, err = m.hasBuiltInToString(tempArg); err != nil {
							return "", err
						}
					}
					if !builtinToString {
						m.at(fn, 2274, 27)
						tempStr, err = m.callString(tempArg)
						break
					}
					var opts js.Value
					if opts, err = m.spreadOptions(inspectOptions, 2277, 22, "compact", r.Number(3), "colors", r.Bool(false), "depth", r.Number(0)); err != nil {
						return "", err
					}
					m.at(fn, 2276, 27)
					tempStr, err = m.inspect(js.Value{}, m.inspectFn, []js.Value{tempArg, opts})
				}
			case 'j':
				m.at(fn, 2286, 25)
				tempStr, err = m.tryStringify(arg())
			case 'd':
				tempNum := arg()
				switch {
				case tempNum.IsBigInt():
					m.at(fn, 2291, 27)
					tempStr, err = m.formatBigIntNoColor(tempNum, inspectOptions)
				case tempNum.IsSymbol():
					tempStr = "NaN"
				default:
					tempStr, err = m.formatNumberOf(inspectOptions, "Number", tempNum, 2295, 47, 2295, 27)
				}
			case 'O':
				m.at(fn, 2300, 25)
				tempStr, err = m.inspect(js.Value{}, m.inspectFn, []js.Value{arg(), inspectOptions})
			case 'o':
				v := arg()
				var opts js.Value
				if opts, err = m.spreadOptions(inspectOptions, 2304, 20, "showHidden", r.Bool(true), "showProxy", r.Bool(true), "depth", r.Number(4)); err != nil {
					return "", err
				}
				m.at(fn, 2303, 25)
				tempStr, err = m.inspect(js.Value{}, m.inspectFn, []js.Value{v, opts})
			case 'i':
				tempInteger := arg()
				switch {
				case tempInteger.IsBigInt():
					m.at(fn, 2313, 27)
					tempStr, err = m.formatBigIntNoColor(tempInteger, inspectOptions)
				case tempInteger.IsSymbol():
					tempStr = "NaN"
				default:
					tempStr, err = m.formatNumberOf(inspectOptions, "NumberParseInt", tempInteger, 2318, 19, 2317, 27)
				}
			case 'f':
				tempFloat := arg()
				if tempFloat.IsSymbol() {
					tempStr = "NaN"
				} else {
					tempStr, err = m.formatNumberOf(inspectOptions, "NumberParseFloat", tempFloat, 2328, 19, 2327, 27)
				}
			case 'c':
				a++
			case '%':
				str.WriteString(first[lastPos:i])
				lastPos = i + 1
				continue
			default:
				continue
			}
			if err != nil {
				return "", err
			}
			if lastPos != i-1 {
				str.WriteString(first[lastPos : i-1])
			}
			str.WriteString(tempStr)
			lastPos = i + 1
		}
		if lastPos != 0 {
			a++
			join = " "
			if lastPos < len(first) {
				str.WriteString(first[lastPos:])
			}
		}
	}
	for ; a < len(args); a++ {
		value := args[a]
		str.WriteString(join)
		if value.IsString() {
			str.WriteString(value.String())
		} else {
			m.at(fn, 2366, 40)
			s, err := m.inspect(js.Value{}, m.inspectFn, []js.Value{value, inspectOptions})
			if err != nil {
				return "", err
			}
			str.WriteString(s)
		}
		join = " "
	}
	return str.String(), nil
}

// spreadOptions is `{ ...inspectOptions, k: v, ... }`, the spread's getters run at line:col.
func (m *inspectMod) spreadOptions(inspectOptions js.Value, line, col int, kv ...any) (js.Value, error) {
	o, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if !inspectOptions.IsNullish() {
		m.at("formatWithOptionsInternal", line, col)
		if err := o.CopyDataProperties(inspectOptions); err != nil {
			return js.Value{}, err
		}
	}
	for i := 0; i < len(kv); i += 2 {
		if err := o.SetValue(kv[i].(string), kv[i+1].(js.Value)); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// formatNumberOf is formatNumberNoColor(conv(v), inspectOptions), conv the Number, parseInt or
// parseFloat builtin called at line:col, formatNumberNoColor at fline:fcol.
func (m *inspectMod) formatNumberOf(inspectOptions js.Value, conv string, v js.Value, line, col, fline, fcol int) (string, error) {
	var n js.Value
	if conv == "Number" && v.IsNumber() {
		n = v
	} else {
		m.at("formatWithOptionsInternal", line, col)
		var err error
		if n, err = m.u.callPrimordial(conv, v); err != nil {
			return "", err
		}
	}
	m.at("formatWithOptionsInternal", fline, fcol)
	return m.formatNumberNoColor(n, inspectOptions)
}

// numericSeparator is `options?.numericSeparator ?? inspectDefaultOptions.numericSeparator`.
func (m *inspectMod) numericSeparator(options js.Value) (bool, error) {
	var sep js.Value
	if !options.IsNullish() {
		var err error
		if sep, err = options.Get("numericSeparator"); err != nil {
			return false, err
		}
	}
	if sep.IsNullish() {
		var err error
		if sep, err = m.defaults.Get("numericSeparator"); err != nil {
			return false, err
		}
	}
	return sep.ToBoolean(), nil
}

// formatNumberNoColor is node's formatNumberNoColor(number, options).
func (m *inspectMod) formatNumberNoColor(number, options js.Value) (string, error) {
	var out string
	err := m.in("formatNumberNoColor", 2235, 12, func() error {
		sep, err := m.numericSeparator(options)
		if err != nil {
			return err
		}
		m.at("formatNumberNoColor", 2232, 10)
		out, err = m.formatNumber(nil, m.stylizeNoColorFn, "fn", number, sep)
		return err
	})
	return out, err
}

// formatBigIntNoColor is node's formatBigIntNoColor(bigint, options).
func (m *inspectMod) formatBigIntNoColor(bigint, options js.Value) (string, error) {
	var out string
	err := m.in("formatBigIntNoColor", 2243, 12, func() error {
		sep, err := m.numericSeparator(options)
		if err != nil {
			return err
		}
		m.at("formatBigIntNoColor", 2240, 10)
		out, err = m.formatBigInt(m.stylizeNoColorFn, "fn", nil, bigint, sep)
		return err
	})
	return out, err
}

// hasBuiltInToString is node's hasBuiltInToString(value): whether value's toString is one a
// builtin's prototype gives it.
func (m *inspectMod) hasBuiltInToString(value js.Value) (bool, error) {
	var out bool
	err := m.in("hasBuiltInToString", 2170, 19, func() error {
		const fn = "hasBuiltInToString"
		target, _, isProxy, err := m.r.ProxyParts(value)
		if err != nil {
			return err
		}
		if isProxy {
			if target.IsNull() {
				out = true
				return nil
			}
			value = target
		}
		m.at(fn, 2170, 19)
		tp, err := value.GetKey(m.symToPrimitive)
		if err != nil || tp.IsFunction() {
			return err
		}
		m.at(fn, 2175, 20)
		ts, err := value.Get("toString")
		if err != nil {
			return err
		}
		if !ts.IsFunction() {
			out = true
			return nil
		}
		key := m.str("toString")
		m.at(fn, 2180, 7)
		own, err := m.hasOwn(value, key)
		if err != nil || own {
			return err
		}
		pointer := value
		for {
			m.at(fn, 2188, 15)
			if pointer, err = m.prototypeOf(pointer); err != nil {
				return err
			}
			m.at(fn, 2189, 13)
			if pointer.IsNull() {
				_, err := m.u.callPrimordial("ObjectPrototypeHasOwnProperty", pointer, key)
				return err
			}
			if own, err = m.hasOwn(pointer, key); err != nil {
				return err
			}
			if own {
				break
			}
		}
		m.at(fn, 2192, 22)
		d, ok, err := m.ownDescriptor(pointer, m.str("constructor"), "getOwnPropertyDescriptor")
		if err != nil || !ok || d.Accessor || !d.Value.IsFunction() {
			return err
		}
		m.at(fn, 2195, 41)
		name, err := d.Value.Get("name")
		if err != nil {
			return err
		}
		out = name.IsString() && builtInObjects[name.String()]
		return nil
	})
	return out, err
}

// tryStringify is node's tryStringify(arg): JSON.stringify(arg), or '[Circular]' when arg is
// circular.
func (m *inspectMod) tryStringify(arg js.Value) (string, error) {
	var out string
	err := m.in("tryStringify", 2202, 12, func() error {
		const fn = "tryStringify"
		s, err := m.u.callPrimordial("JSONStringify", arg)
		if err == nil {
			out, err = toStr(s)
			return err
		}
		e, ok := thrown(err)
		if !ok {
			return err
		}
		if !m.circularKnown || m.circularMsg == "" {
			a, aerr := m.r.NewObject()
			if aerr != nil {
				return aerr
			}
			if aerr := a.SetValue("a", a); aerr != nil {
				return aerr
			}
			m.at(fn, 2209, 9)
			_, cerr := m.u.callPrimordial("JSONStringify", a)
			if ce, ok := thrown(cerr); ok {
				m.at(fn, 2211, 34)
				msg, ferr := m.firstErrorLine(ce)
				if ferr != nil {
					return ferr
				}
				m.circularMsg, m.circularKnown = msg, true
			} else if cerr != nil {
				return cerr
			}
		}
		m.at(fn, 2214, 13)
		name, nerr := goutil.Get(m.r, e, m.str("name"))
		if nerr != nil {
			return nerr
		}
		if name.IsString() && name.String() == "TypeError" {
			m.at(fn, 2215, 9)
			line, ferr := m.firstErrorLine(e)
			if ferr != nil {
				return ferr
			}
			if m.circularKnown && line == m.circularMsg {
				out = "[Circular]"
				return nil
			}
		}
		return err
	})
	return out, err
}

// firstErrorLine is node's firstErrorLine(error): the first line of its message.
func (m *inspectMod) firstErrorLine(e js.Value) (string, error) {
	var out string
	err := m.in("firstErrorLine", 2198, 62, func() error {
		msg, err := goutil.Get(m.r, e, m.str("message"))
		if err != nil {
			return err
		}
		if msg.IsString() {
			out, _, _ = strings.Cut(msg.String(), "\n")
			return nil
		}
		m.at("firstErrorLine", 2198, 35)
		parts, err := m.u.callPrimordial("StringPrototypeSplit", msg, m.str("\n"), m.r.Number(1))
		if err != nil {
			return err
		}
		first, err := parts.GetIndex(0)
		if err != nil {
			return err
		}
		out, err = toStr(first)
		return err
	})
	return out, err
}

func (m *inspectMod) getStringWidthCall(c js.FunctionCall) (js.Value, error) {
	str := c.Argument(0)
	remove := c.Argument(1)
	removeControlChars := remove.IsUndefined() || remove.ToBoolean()
	var w int
	err := m.export("getStringWidth", 2396, 13, c.This, m.getStringWidthFn, func() error {
		if removeControlChars {
			if _, err := m.stripVTValue(js.Value{}, js.Value{}, str); err != nil {
				return err
			}
		}
		if str.IsString() {
			w = m.getStringWidth(str.String(), removeControlChars)
			return nil
		}
		m.at("getStringWidth", 2398, 29)
		l, err := goutil.Get(m.r, str, m.str("length"))
		if err != nil {
			return err
		}
		positive, err := m.greaterThan(l, 0, "getStringWidth", 2398, 25)
		if err != nil || !positive {
			return err
		}
		return m.r.ThrowTypeError("str.charCodeAt is not a function")
	})
	if err != nil {
		return js.Value{}, err
	}
	return m.r.Number(float64(w)), nil
}

// stripVTValue is node's stripVTControlCharacters(str), in its frame: a method's of this when
// callee is set.
func (m *inspectMod) stripVTValue(this, callee, str js.Value) (string, error) {
	var out string
	err := m.export("stripVTControlCharacters", 2480, 3, this, callee, func() error {
		if _, err := Validate(m.r, ValidateString, str, m.str("str")); err != nil {
			return err
		}
		out = stripVT(str.String())
		return nil
	})
	return out, err
}

func (m *inspectMod) stripVTCall(c js.FunctionCall) (js.Value, error) {
	s, err := m.stripVTValue(c.This, m.stripVTFn, c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	return m.str(s), nil
}

// zeroWidthRanges are isZeroWidthCodePoint's ranges, with the columns of their comparisons.
var zeroWidthRanges = [...]struct {
	lo, hi             int64
	line, loCol, hiCol int
}{
	{-1, 0x1F, 2374, 0, 15}, {0x7F, 0x9F, 2375, 11, 27}, {0x300, 0x36F, 2376, 11, 28},
	{0x200B, 0x200F, 2377, 11, 29}, {0x20D0, 0x20FF, 2379, 11, 29}, {0xFE00, 0xFE0F, 2380, 11, 29},
	{0xFE20, 0xFE2F, 2381, 11, 29}, {0xE0100, 0xE01EF, 2382, 11, 30},
}

// isZeroWidthCall is node's isZeroWidthCodePoint(code); an operand that is no number converts at
// each comparison, as node's do.
func (m *inspectMod) isZeroWidthCall(c js.FunctionCall) (js.Value, error) {
	code := c.Argument(0)
	if f, ok := num(code); ok {
		for _, z := range zeroWidthRanges {
			if (z.lo < 0 || f >= float64(z.lo)) && f <= float64(z.hi) {
				return m.r.Bool(true), nil
			}
		}
		return m.r.Bool(false), nil
	}
	var out bool
	err := m.in("isZeroWidthCodePoint", 2374, 15, func() error {
		cmp := func(bound int64, line, col int) (int, bool, error) {
			m.at("isZeroWidthCodePoint", line, col)
			n, err := m.r.ToNumeric(code)
			if err != nil {
				return 0, false, err
			}
			if n.IsBigInt() {
				return n.ToBigInt().Cmp(big.NewInt(bound)), true, nil
			}
			f, _ := n.ToNumber()
			switch {
			case f != f:
				return 0, false, nil
			case f < float64(bound):
				return -1, true, nil
			case f > float64(bound):
				return 1, true, nil
			}
			return 0, true, nil
		}
		for _, z := range zeroWidthRanges {
			if z.lo >= 0 {
				c, ok, err := cmp(z.lo, z.line, z.loCol)
				if err != nil {
					return err
				}
				if !ok || c < 0 {
					continue
				}
			}
			c, ok, err := cmp(z.hi, z.line, z.hiCol)
			if err != nil {
				return err
			}
			if ok && c <= 0 {
				out = true
				return nil
			}
		}
		return nil
	})
	if err != nil {
		return js.Value{}, err
	}
	return m.r.Bool(out), nil
}

// identicalSequenceRangeCall is the export identicalSequenceRange(a, b) on arrays.
func (m *inspectMod) identicalSequenceRangeCall(c js.FunctionCall) (js.Value, error) {
	r := m.r
	a, b := c.Argument(0), c.Argument(1)
	var l, offset float64
	err := m.u.in(m.site("identicalSequenceRange", 1268, 25), c.This, m.isrFn, func() error {
		const fn = "identicalSequenceRange"
		get := func(o js.Value, i float64, line, col int) (js.Value, error) {
			m.at(fn, line, col)
			return goutil.Get(r, o, r.Number(i))
		}
		length := func(o js.Value, line, col int) (js.Value, error) {
			m.at(fn, line, col)
			return goutil.Get(r, o, m.str("length"))
		}
		for i := 0.0; ; i++ {
			al, err := length(a, 1268, 25)
			if err != nil {
				return err
			}
			bound, err := m.sub(al, r.Number(3), fn, 1268, 32)
			if err != nil {
				return err
			}
			if !(i < bound) {
				return nil
			}
			ai, err := get(a, i, 1270, 43)
			if err != nil {
				return err
			}
			m.at(fn, 1270, 17)
			posV, err := m.u.callPrimordial("ArrayPrototypeIndexOf", b, ai)
			if err != nil {
				return err
			}
			pos, _ := posV.ToNumber()
			if pos == -1 {
				continue
			}
			bl, err := length(b, 1272, 22)
			if err != nil {
				return err
			}
			rest, err := m.sub(bl, posV, fn, 1272, 29)
			if err != nil {
				return err
			}
			if !(rest > 3) {
				continue
			}
			n := 1.0
			if al, err = length(a, 1275, 34); err != nil {
				return err
			}
			left, err := m.sub(al, r.Number(i), fn, 1275, 41)
			if err != nil {
				return err
			}
			maxLen := jsMin(left, rest)
			for maxLen > n {
				x, err := get(a, i+n, 1277, 33)
				if err != nil {
					return err
				}
				y, err := get(b, pos+n, 1277, 48)
				if err != nil {
					return err
				}
				if !x.StrictEquals(y) {
					break
				}
				n++
			}
			if n > 3 {
				l, offset = n, i
				return nil
			}
		}
	})
	if err != nil {
		return js.Value{}, err
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := o.SetValue("len", r.Number(l)); err != nil {
		return js.Value{}, err
	}
	return o, o.SetValue("offset", r.Number(offset))
}
