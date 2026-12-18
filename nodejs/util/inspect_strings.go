package util

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"golang.org/x/text/unicode/norm"
)

// escapeMeta is node's meta: the escape of each code unit below 0xa0 that strEscape escapes.
var escapeMeta = func() (m [0xa0]string) {
	for c := range m {
		switch {
		case c == '\b':
			m[c] = `\b`
		case c == '\t':
			m[c] = `\t`
		case c == '\n':
			m[c] = `\n`
		case c == '\f':
			m[c] = `\f`
		case c == '\r':
			m[c] = `\r`
		case c == '\'':
			m[c] = `\'`
		case c == '\\':
			m[c] = `\\`
		case c < 0x20 || c >= 0x7f:
			m[c] = `\x` + strings.ToUpper(strconv.FormatInt(int64(c)|0x100, 16)[1:])
		}
	}
	return m
}()

// needsEscape is whether s has a code unit escape escapes: a control character, a backslash, the
// quote when quote is 39, or a lone surrogate.
func needsEscape(s string, quote int) bool {
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c < 0x20 || c == '\\' || c == 0x7f || c == '\'' && quote == 39:
			return true
		case c == 0xC2 && i+1 < len(s) && s[i+1] < 0xA0:
			return true
		case c == 0xED && i+1 < len(s) && s[i+1] >= 0xA0:
			return true
		}
	}
	return false
}

// escape is s with node's escapes: escapeFn's for the code units strEscapeSequencesReplacer matches,
// the single quote among them when quote is 39.
func escape(s string, quote int) string {
	if !needsEscape(s, quote) {
		return s
	}
	var b strings.Builder
	last := 0
	for i := 0; i < len(s); {
		c, n := wtf8.DecodeRuneInString(s[i:])
		var esc string
		switch {
		case c < 0xa0 && (c < 0x20 || c == '\\' || c >= 0x7f || c == '\'' && quote == 39):
			esc = escapeMeta[c]
		case c >= 0xD800 && c <= 0xDFFF:
			esc = `\u` + strconv.FormatInt(int64(c), 16)
		}
		if esc != "" {
			b.WriteString(s[last:i])
			b.WriteString(esc)
			last = i + n
		}
		i += n
	}
	b.WriteString(s[last:])
	return b.String()
}

// strEscape is node's strEscape(str): str quoted, with the quote it does not hold if it holds a
// single quote, and escaped.
func strEscape(s string) string {
	quote := 39
	if strings.Contains(s, "'") {
		if !strings.Contains(s, `"`) {
			quote = -1
		} else if !strings.Contains(s, "`") && !strings.Contains(s, "${") {
			quote = -2
		}
	}
	s = escape(s, quote)
	switch quote {
	case -1:
		return `"` + s + `"`
	case -2:
		return "`" + s + "`"
	}
	return "'" + s + "'"
}

// unitRange is StringPrototypeSlice(s, from, to) for code-unit indices within s's length.
func unitRange(s string, from, to int) string {
	if wtf8.IsASCII(s) {
		return s[from:to]
	}
	return wtf8.Encode(wtf8.Decode(s)[from:to])
}

// sliceEnd is the end String.prototype.slice takes from end f for a string of n units.
func sliceEnd(f float64, n int) int {
	switch {
	case math.IsNaN(f):
		return 0
	case f < 0:
		return max(n+int(math.Max(math.Trunc(f), float64(-n))), 0)
	case f >= float64(n):
		return n
	}
	return int(f)
}

// formatPrimitive is node's formatPrimitive(fn, value, ctx), fn called as callee.
func (m *inspectMod) formatPrimitive(ctx *inspectCtx, fn js.Value, callee string, value js.Value) (string, error) {
	var out string
	err := m.in("formatPrimitive", 1686, 22, func() (err error) {
		out, err = m.formatPrimitiveIn(ctx, fn, callee, value)
		return err
	})
	return out, err
}

func (m *inspectMod) formatPrimitiveIn(ctx *inspectCtx, fn js.Value, callee string, value js.Value) (string, error) {
	const name = "formatPrimitive"
	r := m.r
	switch {
	case value.IsString():
		s := value.String()
		trailer := ""
		n := ulen(s)
		maxLen := ctx.opt[optMaxStringLength]
		over, err := m.greater(float64(n), maxLen, name, 1686, 22)
		if err != nil {
			return "", err
		}
		if over {
			var remaining float64
			if f, ok := num(maxLen); ok {
				remaining = float64(n) - f
				s = unitRange(s, 0, sliceEnd(f, n))
			} else {
				m.at(name, 1687, 38)
				rem, err := goutil.Sub(r, r.Number(float64(n)), maxLen)
				if err != nil {
					return "", err
				}
				remaining, _ = rem.ToNumber()
				m.at(name, 1688, 15)
				sv, err := m.u.callPrimordial("StringPrototypeSlice", value, r.Number(0), maxLen)
				if err != nil {
					return "", err
				}
				s = sv.String()
			}
			trailer = "... " + m.fmtNum(remaining) + " more character"
			if remaining > 1 {
				trailer += "s"
			}
			n = ulen(s)
		}
		if !isTrue(ctx.opt[optCompact]) && n > 16 {
			var limit float64
			bl := ctx.opt[optBreakLength]
			if f, ok := num(bl); ok {
				limit = f - float64(ctx.indentationLvl) - 4
			} else {
				m.at(name, 1696, 40)
				x, err := goutil.Sub(r, bl, r.Number(float64(ctx.indentationLvl)))
				if err != nil {
					return "", err
				}
				if x, err = goutil.Sub(r, x, r.Number(4)); err != nil {
					return "", err
				}
				limit, _ = x.ToNumber()
			}
			if float64(n) > limit {
				return m.formatLines(ctx, fn, callee, s, trailer)
			}
		}
		m.at(name, 1705, 12)
		out, err := m.stylize(ctx, fn, callee, strEscape(s), "string")
		return out + trailer, err
	case value.IsNumber():
		m.at(name, 1708, 12)
		return m.formatNumber(ctx, fn, callee, value, ctx.opt[optNumericSeparator].ToBoolean())
	case value.IsBigInt():
		m.at(name, 1710, 12)
		return m.formatBigInt(fn, callee, ctx, value, ctx.opt[optNumericSeparator].ToBoolean())
	case value.IsBool():
		m.at(name, 1712, 12)
		return m.stylize(ctx, fn, callee, value.String(), "boolean")
	case value.IsUndefined():
		m.at(name, 1714, 12)
		return m.stylize(ctx, fn, callee, "undefined", "undefined")
	}
	m.at(name, 1716, 10)
	return m.stylize(ctx, fn, callee, value.String(), "symbol")
}

// formatLines is formatPrimitive's long string: one stylized, escaped string per line, joined with
// " +" and a newline.
func (m *inspectMod) formatLines(ctx *inspectCtx, fn js.Value, callee, s, trailer string) (string, error) {
	var lines []string
	for i := 0; i < len(s); {
		j := strings.IndexByte(s[i:], '\n')
		if j < 0 || i+j+1 == len(s) {
			lines = append(lines, s[i:])
			break
		}
		lines = append(lines, s[i:i+j+1])
		i += j + 1
	}
	sep := " +\n" + spaces(ctx.indentationLvl+2)
	if fn.SameAs(m.stylizeNoColorFn) || fn.SameAs(m.stylizeWithColorFn) {
		for i, l := range lines {
			x, err := m.stylize(ctx, fn, callee, strEscape(l), "string")
			if err != nil {
				return "", err
			}
			lines[i] = x
		}
		return strings.Join(lines, sep) + trailer, nil
	}
	items := make([]js.Value, len(lines))
	for i, l := range lines {
		items[i] = m.str(l)
	}
	arr, err := m.r.NewArray(items...)
	if err != nil {
		return "", err
	}
	each, err := goutil.ScopedFunction(m.r, "", 1, func(c js.FunctionCall) (js.Value, error) {
		var out string
		err := m.in("", 1700, 21, func() (err error) {
			out, err = m.stylize(ctx, fn, callee, strEscape(c.Argument(0).String()), "string")
			return err
		})
		return m.str(out), err
	})
	if err != nil {
		return "", err
	}
	m.at("formatPrimitive", 1698, 9)
	mapped, err := m.u.callPrimordial("ArrayPrototypeMap", arr, each)
	if err != nil {
		return "", err
	}
	m.at("formatPrimitive", 1697, 14)
	joined, err := m.u.callPrimordial("ArrayPrototypeJoin", mapped, m.str(sep))
	if err != nil {
		return "", err
	}
	return joined.String() + trailer, nil
}

// formatNumber is node's formatNumber(fn, number, numericSeparator), in its frame.
func (m *inspectMod) formatNumber(ctx *inspectCtx, fn js.Value, callee string, number js.Value, sep bool) (string, error) {
	var out string
	err := m.in("formatNumber", 1653, 12, func() error {
		f, isNum := num(number)
		if !sep {
			if isNum && f == 0 && math.Signbit(f) {
				m.at("formatNumber", 1651, 14)
				var err error
				out, err = m.stylize(ctx, fn, callee, "-0", "number")
				return err
			}
			s := ""
			if isNum {
				s = m.fmtNum(f)
			} else {
				var err error
				if s, err = number.ToString(); err != nil {
					return err
				}
			}
			var err error
			out, err = m.stylize(ctx, fn, callee, s, "number")
			return err
		}
		integer := math.Trunc(f)
		s := m.fmtNum(integer)
		var str string
		switch {
		case integer == f && (math.IsInf(f, 0) || strings.Contains(s, "e")):
			m.at("formatNumber", 1659, 14)
			str = s
		case integer == f:
			m.at("formatNumber", 1661, 12)
			str = addNumericSeparator(s)
		case math.IsNaN(f):
			m.at("formatNumber", 1664, 12)
			str = s
		default:
			m.at("formatNumber", 1666, 10)
			whole := m.fmtNum(f)
			frac := ""
			if len(s)+1 < len(whole) {
				frac = whole[len(s)+1:]
			}
			str = addNumericSeparator(s) + "." + addNumericSeparatorEnd(frac)
		}
		var err error
		out, err = m.stylize(ctx, fn, callee, str, "number")
		return err
	})
	return out, err
}

// formatBigInt is node's formatBigInt(fn, bigint, numericSeparator), in its frame.
func (m *inspectMod) formatBigInt(fn js.Value, callee string, ctx *inspectCtx, bigint js.Value, sep bool) (string, error) {
	var out string
	s := bigint.ToBigInt().String()
	if !sep {
		err := m.in("formatBigInt", 1678, 12, func() (err error) {
			out, err = m.stylize(ctx, fn, callee, s+"n", "bigint")
			return err
		})
		return out, err
	}
	err := m.in("formatBigInt", 1680, 10, func() (err error) {
		out, err = m.stylize(ctx, fn, callee, addNumericSeparator(s)+"n", "bigint")
		return err
	})
	return out, err
}

func addNumericSeparator(s string) string {
	i := len(s)
	start := 0
	if s[0] == '-' {
		start = 1
	}
	result := ""
	for ; i >= start+4; i -= 3 {
		result = "_" + s[i-3:i] + result
	}
	if i == len(s) {
		return s
	}
	return s[:i] + result
}

func addNumericSeparatorEnd(s string) string {
	result := ""
	i := 0
	for ; i < len(s)-3; i += 3 {
		result += s[i:i+3] + "_"
	}
	if i == 0 {
		return s
	}
	return result + s[i:]
}

var keyStrRegExp = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*$`)

// formatProperty is node's formatProperty(ctx, value, recurseTimes, key, type, desc, original): key
// and its value as inspect lists them. desc, when not nil, is the property's descriptor.
func (m *inspectMod) formatProperty(ctx *inspectCtx, value js.Value, recurseTimes float64, key js.Value, typ int, desc *js.PropertyDescriptor, original js.Value) (string, error) {
	var out string
	err := m.in("formatProperty", 2003, 12, func() (err error) {
		out, err = m.formatPropertyIn(ctx, value, recurseTimes, key, typ, desc, original)
		return err
	})
	return out, err
}

func (m *inspectMod) formatPropertyIn(ctx *inspectCtx, value js.Value, recurseTimes float64, key js.Value, typ int, desc *js.PropertyDescriptor, original js.Value) (string, error) {
	const fn = "formatProperty"
	r := m.r
	if desc == nil {
		d, ok, err := m.ownDescriptor(value, key, "getOwnPropertyDescriptor")
		if err != nil {
			return "", err
		}
		if !ok {
			m.at(fn, 2004, 19)
			v, err := goutil.Get(r, value, key)
			if err != nil {
				return "", err
			}
			d = js.PropertyDescriptor{Value: v, Enumerable: true}
		}
		desc = &d
	}
	extra := " "
	var str string
	var err error
	switch {
	case !desc.Accessor && !desc.Value.IsUndefined():
		diff := 2
		if isTrue(ctx.opt[optCompact]) && typ == kObjectType {
			diff = 3
		}
		ctx.indentationLvl += diff
		m.at(fn, 2008, 11)
		if str, err = m.formatValue(ctx, desc.Value, recurseTimes, false); err != nil {
			return "", err
		}
		if diff == 3 {
			w := m.getStringWidth(str, ctx.opt[optColors].ToBoolean())
			below, err := m.below(ctx.opt[optBreakLength], float64(w), fn, 2009, 39)
			if err != nil {
				return "", err
			}
			if below {
				extra = "\n" + spaces(ctx.indentationLvl)
			}
		}
		ctx.indentationLvl -= diff
	case desc.Accessor && !desc.Get.IsUndefined():
		label := "Getter"
		if !desc.Set.IsUndefined() {
			label = "Getter/Setter"
		}
		s := ctx.stylize
		getters := ctx.opt[optGetters]
		call := getters.ToBoolean() && (isTrue(getters) ||
			getters.IsString() && getters.String() == "get" && desc.Set.IsUndefined() ||
			getters.IsString() && getters.String() == "set" && !desc.Set.IsUndefined())
		if !call {
			m.at(fn, 2037, 17)
			if str, err = m.stylize(ctx, s, "ctx.stylize", "["+label+"]", "special"); err != nil {
				return "", err
			}
			break
		}
		if str, err = m.callGetter(ctx, s, label, desc.Get, original, recurseTimes); err != nil {
			return "", err
		}
	case desc.Accessor && !desc.Set.IsUndefined():
		m.at(fn, 2040, 15)
		if str, err = m.stylize(ctx, ctx.stylize, "ctx.stylize", "[Setter]", "special"); err != nil {
			return "", err
		}
	default:
		m.at(fn, 2042, 15)
		if str, err = m.stylize(ctx, ctx.stylize, "ctx.stylize", "undefined", "undefined"); err != nil {
			return "", err
		}
	}
	if typ == kArrayType {
		return str, nil
	}
	var name string
	switch {
	case key.IsSymbol():
		m.at(fn, 2053, 20)
		s, err := m.stylize(ctx, ctx.stylize, "ctx.stylize", escape(key.String(), 39), "symbol")
		if err != nil {
			return "", err
		}
		name = "[" + s + "]"
	default:
		k, err := m.callString(key)
		if err != nil {
			return "", err
		}
		switch {
		case k == "__proto__":
			name = "['__proto__']"
		case !desc.Enumerable:
			name = "[" + escape(k, 39) + "]"
		case keyStrRegExp.MatchString(k):
			m.at(fn, 2064, 16)
			if name, err = m.stylize(ctx, ctx.stylize, "ctx.stylize", k, "name"); err != nil {
				return "", err
			}
		default:
			m.at(fn, 2066, 16)
			if name, err = m.stylize(ctx, ctx.stylize, "ctx.stylize", strEscape(k), "string"); err != nil {
				return "", err
			}
		}
	}
	return name + ":" + extra + str, nil
}

// callGetter is formatProperty's call of a getter that the getters option asks for: its value, or
// what it threw, labelled with label and stylized with s.
func (m *inspectMod) callGetter(ctx *inspectCtx, s js.Value, label string, get, original js.Value, recurseTimes float64) (string, error) {
	const fn = "formatProperty"
	sty := func(line, col int, str, style string) (string, error) {
		m.at(fn, line, col)
		return m.stylize(ctx, s, "s", str, style)
	}
	str, err := func() (string, error) {
		m.at(fn, 2021, 21)
		tmp, err := m.r.Call(get, original)
		if err != nil {
			return "", err
		}
		ctx.indentationLvl += 2
		var str string
		switch {
		case tmp.IsNull():
			a, err := sty(2024, 11, "["+label+":", "special")
			if err != nil {
				return "", err
			}
			b, err := sty(2024, 20, "null", "null")
			if err != nil {
				return "", err
			}
			c, err := sty(2024, 36, "]", "special")
			if err != nil {
				return "", err
			}
			str = a + " " + b + c
		case tmp.IsObject():
			a, err := sty(2026, 11, "["+label+"]", "special")
			if err != nil {
				return "", err
			}
			m.at(fn, 2026, 43)
			b, err := m.formatValue(ctx, tmp, recurseTimes, false)
			if err != nil {
				return "", err
			}
			str = a + " " + b
		default:
			m.at(fn, 2028, 29)
			primitive, err := m.formatPrimitive(ctx, s, "fn", tmp)
			if err != nil {
				return "", err
			}
			a, err := sty(2029, 11, "["+label+":", "special")
			if err != nil {
				return "", err
			}
			c, err := sty(2029, 20, "]", "special")
			if err != nil {
				return "", err
			}
			str = a + " " + primitive + c
		}
		ctx.indentationLvl -= 2
		return str, nil
	}()
	if err == nil {
		return str, nil
	}
	e, ok := thrown(err)
	if !ok {
		return "", err
	}
	m.at(fn, 2033, 15)
	if e.IsNullish() {
		return "", m.r.ThrowTypeError("Cannot read properties of %s (reading 'message')", e.String())
	}
	msgV, err := goutil.Get(m.r, e, m.str("message"))
	if err != nil {
		return "", err
	}
	msg, err := msgV.ToString()
	if err != nil {
		return "", err
	}
	a, err := sty(2034, 9, "["+label+":", "special")
	if err != nil {
		return "", err
	}
	c, err := sty(2034, 18, "]", "special")
	if err != nil {
		return "", err
	}
	return a + " <Inspection threw (" + msg + ")>" + c, nil
}

// isBelowBreakLength is node's isBelowBreakLength(ctx, output, start, base).
func (m *inspectMod) isBelowBreakLength(ctx *inspectCtx, output []string, start int, base string) (bool, error) {
	var out bool
	err := m.in("isBelowBreakLength", 2079, 35, func() error {
		bl := ctx.opt[optBreakLength]
		totalLength := float64(len(output) + start)
		over, err := m.greater(totalLength+float64(len(output)), bl, "isBelowBreakLength", 2079, 35)
		if err != nil || over {
			return err
		}
		colors := ctx.opt[optColors].ToBoolean()
		for _, o := range output {
			if colors {
				o = removeColors(o)
			}
			totalLength += float64(ulen(o))
			if over, err = m.greater(totalLength, bl, "isBelowBreakLength", 2087, 21); err != nil || over {
				return err
			}
		}
		out = base == "" || !strings.Contains(base, "\n")
		return nil
	})
	return out, err
}

// reduceToSingleString is node's reduceToSingleString(ctx, output, base, braces, extrasType,
// recurseTimes, value): output on one line when it fits, else one entry a line.
func (m *inspectMod) reduceToSingleString(ctx *inspectCtx, output []string, base string, braces [2]string, extrasType int, recurseTimes float64, value js.Value) (string, error) {
	var out string
	err := m.in("reduceToSingleString", 2128, 13, func() error {
		compact := ctx.opt[optCompact]
		if !isTrue(compact) {
			if c, ok := num(compact); ok && c >= 1 {
				entries := len(output)
				if extrasType == kArrayExtrasType && entries > 6 {
					m.at("reduceToSingleString", 2105, 18)
					var err error
					if output, err = m.groupArrayElements(ctx, output, value); err != nil {
						return err
					}
				}
				if ctx.currentDepth-recurseTimes < c && entries == len(output) {
					start := len(output) + ctx.indentationLvl + ulen(braces[0]) + ulen(base) + 10
					m.at("reduceToSingleString", 2128, 13)
					below, err := m.isBelowBreakLength(ctx, output, start, base)
					if err != nil {
						return err
					}
					if below {
						joined := strings.Join(output, ", ")
						if !strings.Contains(joined, "\n") {
							if base != "" {
								out = base + " "
							}
							out += braces[0] + " " + joined + " " + braces[1]
							return nil
						}
					}
				}
			}
			indentation := "\n" + spaces(ctx.indentationLvl)
			if base != "" {
				out = base + " "
			}
			out += braces[0] + indentation + "  " + strings.Join(output, ","+indentation+"  ") + indentation + braces[1]
			return nil
		}
		m.at("reduceToSingleString", 2144, 7)
		below, err := m.isBelowBreakLength(ctx, output, 0, base)
		if err != nil {
			return err
		}
		if below {
			out = braces[0]
			if base != "" {
				out += " " + base
			}
			out += " " + strings.Join(output, ", ") + " " + braces[1]
			return nil
		}
		indentation := spaces(ctx.indentationLvl)
		ln := " "
		if base != "" || ulen(braces[0]) != 1 {
			ln = "\n" + indentation + "  "
			if base != "" {
				ln = " " + base + ln
			}
		}
		out = braces[0] + ln + strings.Join(output, ",\n"+indentation+"  ") + " " + braces[1]
		return nil
	})
	return out, err
}

// groupArrayElements is node's groupArrayElements(ctx, output, value): a long list of short
// entries in aligned columns.
func (m *inspectMod) groupArrayElements(ctx *inspectCtx, output []string, value js.Value) ([]string, error) {
	var out []string
	err := m.in("groupArrayElements", 1506, 26, func() error {
		out = output
		const fn = "groupArrayElements"
		totalLength, maxLength := 0, 0
		outputLength := len(output)
		cut, err := m.below(ctx.opt[optMaxArrayLength], float64(len(output)), fn, 1506, 26)
		if err != nil {
			return err
		}
		if cut {
			outputLength--
		}
		const separatorSpace = 2
		colors := ctx.opt[optColors].ToBoolean()
		dataLen := make([]int, outputLength)
		for i := 0; i < outputLength; i++ {
			l := m.getStringWidth(output[i], colors)
			dataLen[i] = l
			totalLength += l + separatorSpace
			if maxLength < l {
				maxLength = l
			}
		}
		actualMax := maxLength + separatorSpace
		bl := ctx.opt[optBreakLength]
		fits, err := m.less(float64(actualMax*3+ctx.indentationLvl), bl, fn, 1529, 42)
		if err != nil {
			return err
		}
		if !fits || !(float64(totalLength)/float64(actualMax) > 5 || maxLength <= 6) {
			return nil
		}
		averageBias := math.Sqrt(float64(actualMax) - float64(totalLength)/float64(len(output)))
		biasedMax := jsMax(float64(actualMax)-3-averageBias, 1)
		var width float64
		if f, ok := num(bl); ok {
			width = math.Floor((f - float64(ctx.indentationLvl)) / float64(actualMax))
		} else {
			m.at(fn, 1548, 22)
			x, err := goutil.Sub(m.r, bl, m.r.Number(float64(ctx.indentationLvl)))
			if err != nil {
				return err
			}
			f, _ := x.ToNumber()
			width = math.Floor(f / float64(actualMax))
		}
		c, _ := num(ctx.opt[optCompact])
		columns := jsMin(jsMin(jsMin(jsRound(math.Sqrt(2.5*biasedMax*float64(outputLength))/biasedMax), width), c*4), 15)
		if columns <= 1 {
			return nil
		}
		if math.IsNaN(columns) {
			// node's loops then take one row of the first entry alone.
			out = []string{output[0]}
			if cut {
				out = append(out, output[outputLength])
			}
			return nil
		}
		cols := int(columns)
		maxLineLength := make([]int, cols)
		for i := 0; i < cols; i++ {
			lineMaxLength := 0
			for j := i; j < len(output); j += cols {
				if j < len(dataLen) && dataLen[j] > lineMaxLength {
					lineMaxLength = dataLen[j]
				}
			}
			maxLineLength[i] = lineMaxLength + separatorSpace
		}
		padStart := true
		if !value.IsUndefined() {
			for i := range output {
				m.at(fn, 1573, 25)
				x, err := value.GetIndex(int64(i))
				if err != nil {
					return err
				}
				if !x.IsNumber() && !x.IsBigInt() {
					padStart = false
					break
				}
			}
		}
		tmp := make([]string, 0, (outputLength+cols-1)/cols+1)
		for i := 0; i < outputLength; i += cols {
			end := min(i+cols, outputLength)
			var b strings.Builder
			j := i
			for ; j < end-1; j++ {
				padding := maxLineLength[j-i] + ulen(output[j]) - dataLen[j]
				b.WriteString(padUnits(output[j]+", ", padding, padStart))
			}
			if padStart {
				padding := maxLineLength[j-i] + ulen(output[j]) - dataLen[j] - separatorSpace
				b.WriteString(padUnits(output[j], padding, true))
			} else {
				b.WriteString(output[j])
			}
			tmp = append(tmp, b.String())
		}
		if cut {
			tmp = append(tmp, output[outputLength])
		}
		out = tmp
		return nil
	})
	return out, err
}

// jsRound is Math.round.
func jsRound(f float64) float64 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return f
	}
	return math.Floor(f + 0.5)
}

// padUnits is StringPrototypePadStart (start) or PadEnd of s to n units with spaces.
func padUnits(s string, n int, start bool) string {
	l := ulen(s)
	if n <= l {
		return s
	}
	if start {
		return spaces(n-l) + s
	}
	return s + spaces(n-l)
}

var colorCodeRegExp = regexp.MustCompile(`\x1b\[\d\d?m`)

// removeColors is internal/util's removeColors(str).
func removeColors(s string) string {
	if !strings.Contains(s, "\x1b") {
		return s
	}
	return colorCodeRegExp.ReplaceAllString(s, "")
}

var ansiRegExp = regexp.MustCompile(`[\x1b\x{9b}][[\]()#;?]*` +
	`(?:(?:(?:(?:;[-a-zA-Z\d\/\#&.:=?%@~_]+)*` +
	`|[a-zA-Z\d]+(?:;[-a-zA-Z\d\/\#&.:=?%@~_]*)*)?` +
	`(?:\x07|\x1b\\|\x{9c}))` +
	`|(?:(?:\d{1,4}(?:;\d{0,4})*)?` +
	`[\dA-PR-TZcf-nq-uy=><~]))`)

// StripVT is node's stripVTControlCharacters(str) of a string.
func StripVT(s string) string { return stripVT(s) }

func stripVT(s string) string {
	if !strings.Contains(s, "\x1b") && !strings.Contains(s, "\u009b") {
		return s
	}
	return ansiRegExp.ReplaceAllString(s, "")
}

func (m *inspectMod) getStringWidth(s string, removeControlChars bool) int {
	return GetStringWidth(s, removeControlChars)
}

// GetStringWidth is node's getStringWidth(str, removeControlChars) of a string, as ICU builds have it.
func GetStringWidth(s string, removeControlChars bool) int {
	if removeControlChars {
		s = stripVT(s)
	}
	width := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 127 {
			return width + builtin.StringWidth(nfc(s[i:]))
		}
		if c >= 32 {
			width++
		}
	}
	return width
}

func nfc(s string) string { return norm.NFC.String(s) }
