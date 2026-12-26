package runtime

import (
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// String formatting is docs/56 §7.7: the format-spec mini-language, f-strings, str % args and
// str.format.

type fmtSpec struct {
	fill      rune
	fillSet   bool
	align     byte // 0, '<', '>', '=', '^'
	sign      byte // 0, '+', '-', ' '
	z, alt    bool
	zero      bool
	width     int
	grouping  byte // 0, ',', '_'
	precision int  // -1 when absent
	typ       byte // 0 when absent
}

func parseSpec(s string) (fmtSpec, error) {
	sp := fmtSpec{fill: ' ', precision: -1}
	i := 0
	isAlign := func(b byte) bool { return b == '<' || b == '>' || b == '=' || b == '^' }
	if r, n := decodeRune(s); n > 0 && n < len(s) && isAlign(s[n]) {
		sp.fill, sp.fillSet, sp.align, i = r, true, s[n], n+1
	} else if len(s) > 0 && isAlign(s[0]) {
		sp.align, i = s[0], 1
	}
	if i < len(s) && (s[i] == '+' || s[i] == '-' || s[i] == ' ') {
		sp.sign = s[i]
		i++
	}
	if i < len(s) && s[i] == 'z' {
		sp.z = true
		i++
	}
	if i < len(s) && s[i] == '#' {
		sp.alt = true
		i++
	}
	if i < len(s) && s[i] == '0' {
		sp.zero = true
		i++
	}
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i > start {
		w, err := specInt(s[start:i])
		if err != nil {
			return sp, err
		}
		sp.width = w
	}
	if i < len(s) && s[i] == ',' {
		sp.grouping = ','
		i++
	}
	if i < len(s) && s[i] == '_' {
		if sp.grouping != 0 {
			return sp, raise("ValueError", "Cannot specify both ',' and '_'.")
		}
		sp.grouping = '_'
		i++
	}
	if i < len(s) && s[i] == ',' && sp.grouping == '_' {
		return sp, raise("ValueError", "Cannot specify both ',' and '_'.")
	}
	if i < len(s) && s[i] == '.' {
		i++
		start = i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == start {
			return sp, raise("ValueError", "Format specifier missing precision")
		}
		p, err := specInt(s[start:i])
		if err != nil {
			return sp, err
		}
		sp.precision = p
	}
	if i < len(s) {
		sp.typ = s[i]
		i++
	}
	if i < len(s) {
		return sp, raise("ValueError", "Invalid format specifier '%s' for object of type '%%s'", s)
	}
	return sp, nil
}

// format is format(v, spec).
// specInt is get_integer: a width or precision past Py_ssize_t is an error.
func specInt(s string) (int, error) {
	n := 0
	for i := 0; i < len(s); i++ {
		d := int(s[i] - '0')
		if n > (math.MaxInt-d)/10 {
			return 0, raise("ValueError", "Too many decimal digits in format string")
		}
		n = n*10 + d
	}
	return n, nil
}

func (r *Runtime) format(v Value, spec string) (string, error) {
	if v.Kind == model.KComplex {
		s, err := r.formatComplex(r.cplxOf(v), spec)
		if err != nil {
			return "", err
		}
		return r.m.ReadString(mem.Ref(s.Payload)), nil
	}
	if fn, ok := r.special(v, "__format__"); ok {
		s, err := r.newStr(spec)
		if err != nil {
			return "", err
		}
		res, err := r.callSpecial(fn, v, s)
		if err != nil {
			return "", err
		}
		text, ok := r.strValue(res)
		if !ok {
			return "", raise("TypeError", "__format__ must return a str, not %s", r.typeName(res))
		}
		return text, nil
	}
	if spec == "" {
		return r.toStr(v)
	}
	sp, err := parseSpec(spec)
	if err != nil {
		if pe, ok := err.(*PyError); ok && strings.Contains(pe.Msg, "%s") {
			pe.Msg = strings.Replace(pe.Msg, "%s", r.typeName(v), 1)
		}
		return "", err
	}
	def := byte(0)
	switch v.Kind {
	case model.KInt, value.KindBigInt, model.KBool:
		def = 'd'
	case value.KindString:
		def = 's'
	}
	if err := sp.checkGrouping(def); err != nil {
		return "", err
	}
	switch v.Kind {
	case model.KInt, value.KindBigInt, model.KBool:
		return r.formatInt(v, sp)
	case model.KFloat:
		return r.formatFloat(math.Float64frombits(v.Payload), sp)
	case value.KindString:
		return r.formatStr(r.m.ReadString(mem.Ref(v.Payload)), sp)
	}
	return "", raise("TypeError", "unsupported format string passed to %s.__format__", r.typeName(v))
}

// checkGrouping is parse_internal_render_format_spec's check of a ',' or '_' against the
// presentation type, def when the spec gives none: '_' groups bin, oct and hex by four.
func (sp fmtSpec) checkGrouping(def byte) error {
	if sp.grouping == 0 {
		return nil
	}
	t := sp.typ
	if t == 0 {
		t = def
	}
	switch t {
	case 'd', 'e', 'f', 'g', 'E', 'G', '%', 'F', 0:
		return nil
	case 'b', 'o', 'x', 'X':
		if sp.grouping == '_' {
			return nil
		}
	}
	if t > 32 && t < 128 {
		return raise("ValueError", "Cannot specify '%c' with '%c'.", sp.grouping, t)
	}
	return raise("ValueError", "Cannot specify '%c' with '\\x%x'.", sp.grouping, t)
}

func (r *Runtime) formatStr(s string, sp fmtSpec) (string, error) {
	if sp.typ != 0 && sp.typ != 's' {
		return "", raise("ValueError", "Unknown format code '%c' for object of type 'str'", sp.typ)
	}
	// format_string_internal's checks, in its order.
	switch sp.sign {
	case 0:
	case ' ':
		return "", raise("ValueError", "Space not allowed in string format specifier")
	default:
		return "", raise("ValueError", "Sign not allowed in string format specifier")
	}
	if sp.z {
		return "", raise("ValueError", "Negative zero coercion (z) not allowed in string format specifier")
	}
	if sp.alt {
		return "", raise("ValueError", "Alternate form (#) not allowed in string format specifier")
	}
	if sp.align == '=' {
		return "", raise("ValueError", "'=' alignment not allowed in string format specifier")
	}
	if sp.precision >= 0 && runeCount(s) > sp.precision {
		s = runeStr(runes(s)[:sp.precision])
	}
	return r.pad(s, "", sp, '<')
}

// pad fills body to the width: prefix (a sign, a base prefix) stays in front of '=' padding.
func (r *Runtime) pad(body, prefix string, sp fmtSpec, def byte) (string, error) {
	// '0' fills with zeros where no fill is given, and pads after the sign where numbers would
	// otherwise align right (parse_internal_render_format_spec).
	align, fill := sp.align, sp.fill
	if sp.zero && !sp.fillSet {
		fill = '0'
		if align == 0 && def == '>' {
			align = '='
		}
	}
	if align == 0 {
		align = def
	}
	n := sp.width - runeCount(prefix+body)
	if n <= 0 {
		return prefix + body, nil
	}
	fs := string(fill)
	if n > (r.opts.MemCap-len(prefix)-len(body))/len(fs) {
		return "", raise("MemoryError", "")
	}
	f := strings.Repeat(fs, n)
	switch align {
	case '<':
		return prefix + body + f, nil
	case '^':
		return f[:n/2*len(fs)] + prefix + body + f[n/2*len(fs):], nil
	case '=':
		return prefix + f + body, nil
	}
	return f + prefix + body, nil
}

// zeroGroup is the digits zero-filled until, grouped every n by sep, they reach width w.
func zeroGroup(digits string, sep byte, n, w int) string {
	k := max(len(digits), w-w/(n+1)-1, 1)
	for k+(k-1)/n < w {
		k++
	}
	if k <= len(digits) {
		return digits
	}
	return strings.Repeat("0", k-len(digits)) + digits
}

// group inserts sep every n digits from the right of an unsigned digit string.
func group(digits string, sep byte, n int) string {
	if sep == 0 || len(digits) <= n {
		return digits
	}
	var b strings.Builder
	first := len(digits) % n
	if first > 0 {
		b.WriteString(digits[:first])
	}
	for i := first; i < len(digits); i += n {
		if b.Len() > 0 {
			b.WriteByte(sep)
		}
		b.WriteString(digits[i : i+n])
	}
	return b.String()
}

func signOf(neg bool, sign byte) string {
	switch {
	case neg:
		return "-"
	case sign == '+':
		return "+"
	case sign == ' ':
		return " "
	}
	return ""
}

func (r *Runtime) formatInt(v Value, sp fmtSpec) (string, error) {
	switch sp.typ {
	case 'e', 'E', 'f', 'F', 'g', 'G', '%':
		return r.formatFloat(r.toFloat(v), sp)
	case 0, 'd', 'n', 'b', 'o', 'x', 'X', 'c':
	default:
		return "", raise("ValueError", "Unknown format code '%c' for object of type 'int'", sp.typ)
	}
	if sp.precision >= 0 {
		return "", raise("ValueError", "Precision not allowed in integer format specifier")
	}
	n := r.bigOf(v)
	if sp.typ == 'c' {
		if sp.sign != 0 {
			return "", raise("ValueError", "Sign not allowed with integer format specifier 'c'")
		}
		if !n.IsInt64() || n.Int64() < 0 || n.Int64() > 0x10FFFF {
			return "", raise("OverflowError", "%%c arg not in range(0x110000)")
		}
		return r.pad(runeString(rune(n.Int64())), "", sp, '>')
	}
	base, prefix, gsize := 10, "", 3
	switch sp.typ {
	case 'b':
		base, prefix, gsize = 2, "0b", 4
	case 'o':
		base, prefix, gsize = 8, "0o", 4
	case 'x', 'X':
		base, prefix, gsize = 16, "0x", 4
	}
	digits := new(big.Int).Abs(n).Text(base)
	if base == 10 {
		if _, err := r.bigDecimal(n); err != nil {
			return "", err
		}
	}
	if sp.typ == 'X' {
		digits, prefix = strings.ToUpper(digits), "0X"
	}
	if !sp.alt {
		prefix = ""
	}
	if sp.zero && sp.align == 0 && sp.grouping != 0 {
		// Zero padding is grouped too: pad the digits before grouping them.
		w := sp.width - len(signOf(n.Sign() < 0, sp.sign)+prefix)
		if err := r.sizeLimit(int64(w)); err != nil {
			return "", err
		}
		digits = zeroGroup(digits, sp.grouping, gsize, w)
	}
	return r.pad(group(digits, sp.grouping, gsize), signOf(n.Sign() < 0, sp.sign)+prefix, sp, '>')
}

// maxExact bounds the digits strconv is asked for: a float64's exact decimal expansion ends within
// 767 significant digits, 1074 after the point, so every digit past it is a zero.
const maxExact = 1100

// floatText is strconv.FormatFloat for 'e' and 'f' without Go reserving prec bytes first: past
// maxExact the zeros are appended.
func floatText(a float64, fmt byte, prec int) string {
	if prec <= maxExact {
		return strconv.FormatFloat(a, fmt, prec, 64)
	}
	s := strconv.FormatFloat(a, fmt, maxExact, 64)
	zeros := strings.Repeat("0", prec-maxExact)
	if i := strings.IndexByte(s, 'e'); i >= 0 {
		return s[:i] + zeros + s[i:]
	}
	return s + zeros
}

func (r *Runtime) formatFloat(f float64, sp fmtSpec) (string, error) {
	typ := sp.typ
	switch typ {
	case 0, 'e', 'E', 'f', 'F', 'g', 'G', 'n', '%':
	default:
		return "", raise("ValueError", "Unknown format code '%c' for object of type 'float'", typ)
	}
	// format_float_internal's limit; the buffer CPython then sizes by the precision must fit.
	if sp.precision > math.MaxInt32 {
		return "", raise("ValueError", "precision too big")
	}
	if err := r.sizeLimit(int64(sp.precision)); err != nil {
		return "", err
	}
	neg := math.Signbit(f) && !math.IsNaN(f)
	if sp.z && f == 0 {
		neg = false
	}
	a := math.Abs(f)
	var body string
	switch {
	case math.IsInf(a, 0):
		body = "inf"
	case math.IsNaN(a):
		body = "nan"
	default:
		prec := sp.precision
		switch typ {
		case 'f', 'F':
			if prec < 0 {
				prec = 6
			}
			body = floatText(a, 'f', prec)
			if sp.alt && !strings.Contains(body, ".") {
				body += "."
			}
		case '%':
			if prec < 0 {
				prec = 6
			}
			body = floatText(a*100, 'f', prec)
			if sp.alt && !strings.Contains(body, ".") {
				body += "."
			}
		case 'e', 'E':
			if prec < 0 {
				prec = 6
			}
			body = floatText(a, 'e', prec)
			if sp.alt && prec == 0 {
				body = strings.Replace(body, "e", ".e", 1)
			}
		case 'g', 'G', 'n':
			if prec < 0 {
				prec = 6
			}
			body = gFormat(a, max(prec, 1), sp.alt, false)
		default:
			if prec < 0 {
				body = model.FloatRepr(a)
			} else {
				body = gFormat(a, max(prec, 1), sp.alt, true)
			}
		}
	}
	if typ == 'E' || typ == 'F' || typ == 'G' {
		body = strings.ToUpper(body)
	}
	if typ == '%' {
		body += "%"
	}
	if sp.grouping != 0 && !math.IsInf(a, 0) && !math.IsNaN(a) {
		intPart, rest := body, ""
		if i := strings.IndexAny(body, ".eE%"); i >= 0 {
			intPart, rest = body[:i], body[i:]
		}
		if sp.zero && sp.align == 0 {
			w := sp.width - len(signOf(neg, sp.sign)) - len(rest)
			if err := r.sizeLimit(int64(w)); err != nil {
				return "", err
			}
			intPart = zeroGroup(intPart, sp.grouping, 3, w)
		}
		body = group(intPart, sp.grouping, 3) + rest
	}
	return r.pad(body, signOf(neg, sp.sign), sp, '>')
}

// gFormat is the 'g' presentation of a non-negative finite float with p significant digits:
// scientific when the exponent is below -4 or at least p, trailing zeros dropped unless alt. general
// is the no-type presentation with a precision, which keeps one digit after a fixed point.
func gFormat(a float64, p int, alt, general bool) string {
	if !alt {
		// The digits past maxExact are zeros that would be dropped.
		p = min(p, maxExact)
	}
	if a == 0 {
		switch {
		case alt:
			return "0." + strings.Repeat("0", p-1)
		case general:
			return "0.0"
		}
		return "0"
	}
	e := floatText(a, 'e', p-1)
	exp, _ := strconv.Atoi(e[strings.IndexByte(e, 'e')+1:])
	var s string
	if exp < -4 || exp >= p {
		mant, ex := e[:strings.IndexByte(e, 'e')], e[strings.IndexByte(e, 'e'):]
		if !alt {
			mant = trimZeros(mant)
		}
		s = mant + ex
	} else {
		s = floatText(a, 'f', p-1-exp)
		if !alt {
			s = trimZeros(s)
		}
		if general && !strings.Contains(s, ".") {
			s += ".0"
		}
	}
	return s
}

func trimZeros(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}

// convert applies an f-string or str.format conversion: 's', 'r' or 'a'.
func (r *Runtime) convert(v Value, conv byte) (Value, error) {
	switch conv {
	case 's':
		if v.Kind == value.KindString {
			return v, nil
		}
		return r.textOf(v, "__str__", false)
	case 'r':
		return r.textOf(v, "__repr__", false)
	case 'a':
		return r.textOf(v, "__repr__", true)
	}
	return v, nil
}

func asciiEscape(s string) string {
	var b strings.Builder
	for _, c := range runes(s) {
		switch {
		case c < 0x80:
			writeRune(&b, c)
		case c <= 0xFF:
			b.WriteString("\\x" + leftPad(strconv.FormatInt(int64(c), 16), 2))
		case c <= 0xFFFF:
			b.WriteString("\\u" + leftPad(strconv.FormatInt(int64(c), 16), 4))
		default:
			b.WriteString("\\U" + leftPad(strconv.FormatInt(int64(c), 16), 8))
		}
	}
	return b.String()
}

func leftPad(s string, n int) string { return strings.Repeat("0", max(n-len(s), 0)) + s }

// percent is str % args, printf-style.
func (r *Runtime) percent(format string, args Value) (Value, error) {
	var items []Value
	var mapping Value
	// PyUnicode_Format: a tuple (a subclass's too) is the arguments; any other mapping, one that is
	// not a str, also serves %(key)s.
	base := r.unwrap(args)
	_, getitem := r.special(args, "__getitem__")
	switch {
	case base.Kind == model.KTuple:
		items, _ = r.items(base)
	case base.Kind == model.KDict || isInstance(args) && base.Kind != value.KindString && getitem:
		mapping, items = args, []Value{args}
	default:
		items = []Value{args}
	}
	next := 0
	take := func() (Value, error) {
		if next >= len(items) {
			return Value{}, raise("TypeError", "not enough arguments for format string")
		}
		next++
		return items[next-1], nil
	}
	var b strings.Builder
	usedMapping := false
	for i := 0; i < len(format); i++ {
		c := format[i]
		if c != '%' {
			b.WriteByte(c)
			continue
		}
		i++
		if i >= len(format) {
			return Value{}, raise("ValueError", "incomplete format")
		}
		var v Value
		haveV := false
		if format[i] == '(' {
			if mapping.Kind == 0 {
				return Value{}, raise("TypeError", "format requires a mapping")
			}
			// The key runs to the ')' closing the '(', nested parentheses included.
			end, depth := 1, 1
			for ; i+end < len(format) && depth > 0; end++ {
				switch format[i+end] {
				case '(':
					depth++
				case ')':
					depth--
				}
			}
			if depth > 0 {
				return Value{}, raise("ValueError", "incomplete format key")
			}
			end--
			key, err := r.newStr(format[i+1 : i+end])
			if err != nil {
				return Value{}, err
			}
			if v, err = r.getItem(mapping, key); err != nil {
				return Value{}, err
			}
			haveV, usedMapping = true, true
			i += end + 1
		}
		sp := fmtSpec{fill: ' ', precision: -1}
		for ; i < len(format) && strings.IndexByte("-+ #0", format[i]) >= 0; i++ {
			switch format[i] {
			case '-':
				sp.align = '<'
			case '+':
				sp.sign = '+'
			case ' ':
				if sp.sign == 0 {
					sp.sign = ' '
				}
			case '#':
				sp.alt = true
			case '0':
				sp.zero = true
			}
		}
		// unicode_format_arg_parse: a width to Py_ssize_t, a precision to a C int; '*' takes either
		// from the arguments.
		num := func(limit int, tooBig string, conv func(Value) (int, error)) (int, error) {
			if i < len(format) && format[i] == '*' {
				i++
				w, err := take()
				if err != nil {
					return 0, err
				}
				if !isIntLike(r.unwrap(w)) {
					return 0, raise("TypeError", "* wants int")
				}
				return conv(r.unwrap(w))
			}
			n := 0
			for ; i < len(format) && format[i] >= '0' && format[i] <= '9'; i++ {
				d := int(format[i] - '0')
				if n > (limit-d)/10 {
					return 0, raise("ValueError", "%s", tooBig)
				}
				n = n*10 + d
			}
			return n, nil
		}
		w, err := num(math.MaxInt, "width too big", r.clinicSsize)
		if err != nil {
			return Value{}, err
		}
		if w < 0 {
			sp.align, w = '<', -w
		}
		sp.width = w
		if i < len(format) && format[i] == '.' {
			i++
			if sp.precision, err = num(math.MaxInt32, "precision too big", r.clinicInt); err != nil {
				return Value{}, err
			}
			sp.precision = max(sp.precision, 0)
		}
		for i < len(format) && strings.IndexByte("hlL", format[i]) >= 0 {
			i++
		}
		if i >= len(format) {
			return Value{}, raise("ValueError", "incomplete format")
		}
		conv := format[i]
		if conv == '%' {
			b.WriteByte('%')
			continue
		}
		if !haveV {
			if v, err = take(); err != nil {
				return Value{}, err
			}
		}
		if sp.zero && sp.align == '<' {
			sp.zero = false
		}
		var s string
		switch conv {
		case 's', 'r', 'a':
			if s, err = r.percentText(v, conv); err == nil {
				if sp.precision >= 0 && runeCount(s) > sp.precision {
					s = runeStr(runes(s)[:sp.precision])
				}
				sp.zero = false
				s, err = r.pad(s, "", sp, '>')
			}
		case 'd', 'i', 'u':
			if !r.numberCheck(v) {
				return Value{}, raise("TypeError", "%%%c format: a real number is required, not %s", conv, r.typeName(v))
			}
			iv, ierr := r.toInt(v)
			if r.errIs(ierr, "TypeError") {
				return Value{}, raise("TypeError", "%%%c format: a real number is required, not %s", conv, r.typeName(v))
			}
			if err = ierr; err == nil {
				sp.typ = 'd'
				s, err = r.percentInt(iv, sp)
			}
		case 'x', 'X', 'o':
			if !r.indexable(v) {
				return Value{}, raise("TypeError", "%%%c format: an integer is required, not %s", conv, r.typeName(v))
			}
			if v, err = r.toIndex(v); err != nil {
				return Value{}, err
			}
			sp.typ = conv
			s, err = r.percentInt(v, sp)
		case 'e', 'E', 'f', 'F', 'g', 'G':
			f, ferr := r.floatArg(v)
			if ferr != nil {
				return Value{}, ferr
			}
			sp.typ = conv
			if sp.precision < 0 {
				sp.precision = 6
			}
			s, err = r.formatFloat(f, sp)
		case 'c':
			if t, ok := r.strValue(v); ok {
				if runeCount(t) != 1 {
					return Value{}, raise("TypeError", "%%c requires int or char")
				}
				s = t
			} else {
				iv, err := r.toIndex(v)
				if err != nil {
					if r.errIs(err, "TypeError") {
						return Value{}, raise("TypeError", "%%c requires int or char")
					}
					return Value{}, err
				}
				if iv.Kind != model.KInt || int64(iv.Payload) < 0 || int64(iv.Payload) > 0x10FFFF {
					return Value{}, raise("OverflowError", "%%c arg not in range(0x110000)")
				}
				s = runeString(rune(int64(iv.Payload)))
			}
			s, err = r.pad(s, "", sp, '>')
		default:
			return Value{}, raise("ValueError", "unsupported format character '%c' (0x%x) at index %d", conv, conv, i)
		}
		if err != nil {
			return Value{}, err
		}
		if err := r.sizeLimit(int64(b.Len() + len(s))); err != nil {
			return Value{}, err
		}
		b.WriteString(s)
	}
	if next < len(items) && !usedMapping && args.Kind != model.KDict {
		return Value{}, raise("TypeError", "not all arguments converted during string formatting")
	}
	return r.newStr(b.String())
}

func (r *Runtime) percentText(v Value, conv byte) (string, error) {
	cv, err := r.convert(v, conv)
	if err != nil {
		return "", err
	}
	// A __repr__ may return a str subclass.
	s, _ := r.strValue(cv)
	return s, nil
}

// longPrecision is _PyUnicode_FormatLong's limit on the zero padding a precision asks for, and the
// room for it.
func (r *Runtime) longPrecision(prec int) error {
	if prec > math.MaxInt32-3 {
		return raise("OverflowError", "precision too large")
	}
	return r.sizeLimit(int64(prec))
}

// percentInt is %d, %x, %X and %o: a precision pads the digits with zeros, # adds the base prefix.
func (r *Runtime) percentInt(v Value, sp fmtSpec) (string, error) {
	n := r.bigOf(v)
	base, prefix := 10, ""
	switch sp.typ {
	case 'x':
		base, prefix = 16, "0x"
	case 'X':
		base, prefix = 16, "0X"
	case 'o':
		base, prefix = 8, "0o"
	}
	digits := new(big.Int).Abs(n).Text(base)
	if base == 10 {
		if _, err := r.bigDecimal(n); err != nil {
			return "", err
		}
	}
	if sp.typ == 'X' {
		digits = strings.ToUpper(digits)
	}
	if err := r.longPrecision(sp.precision); err != nil {
		return "", err
	}
	if sp.precision > len(digits) {
		digits = strings.Repeat("0", sp.precision-len(digits)) + digits
	}
	if !sp.alt {
		prefix = ""
	}
	sp.precision = -1
	return r.pad(digits, signOf(n.Sign() < 0, sp.sign)+prefix, sp, '>')
}

// strFormat is str.format (build_string): keyword fields from kw, or from mapping (format_map)
// when it is set. A field is looked up, converted, then formatted with its spec, the spec's own
// fields expanded first; specs nest two deep.
func (r *Runtime) strFormat(format string, args []Value, kw map[string]Value, mapping Value) (Value, error) {
	auto, manual := 0, false
	var build func(f string, depth int) (string, error)
	build = func(f string, depth int) (string, error) {
		if depth <= 0 {
			return "", raise("ValueError", "Max string recursion exceeded")
		}
		var out strings.Builder
		it := markupIter{s: []rune(f)}
		for {
			p, ok, err := it.next()
			if err != nil {
				return "", err
			}
			if !ok {
				return out.String(), nil
			}
			out.WriteString(p.literal)
			if !p.hasField {
				continue
			}
			mark := len(r.roots)
			v, err := r.formatField(p.field, args, kw, mapping, &auto, &manual)
			if err != nil {
				return "", err
			}
			if p.hasConvert {
				if v, err = r.convertField(v, []rune(p.convert)[0]); err != nil {
					return "", err
				}
			}
			spec := p.spec
			if p.expand {
				r.hold(v) // across the spec's own fields, which can run Python
				if spec, err = build(spec, depth-1); err != nil {
					return "", err
				}
			}
			s, err := r.format(v, spec)
			r.dropRoots(mark)
			if err != nil {
				return "", err
			}
			if err := r.sizeLimit(int64(out.Len() + len(s))); err != nil {
				return "", err
			}
			out.WriteString(s)
		}
	}
	s, err := build(format, 2)
	if err != nil {
		return Value{}, err
	}
	return r.newStr(s)
}

// convertField is do_conversion: !s, !r or !a.
func (r *Runtime) convertField(v Value, conv rune) (Value, error) {
	switch conv {
	case 's', 'r', 'a':
		return r.convert(v, byte(conv))
	}
	if conv > 32 && conv < 127 {
		return Value{}, raise("ValueError", "Unknown conversion specifier %c", conv)
	}
	return Value{}, raise("ValueError", "Unknown conversion specifier \\x%x", conv)
}

// formatField resolves a str.format field name: an index or keyword, then .attr and [key] parts.
func (r *Runtime) formatField(name string, args []Value, kw map[string]Value, mapping Value, auto *int, manual *bool) (Value, error) {
	head, parts, perr := fieldNameSplit(name)
	var v Value
	switch {
	case head == "":
		if *manual {
			return Value{}, raise("ValueError", "cannot switch from manual field specification to automatic field numbering")
		}
		if mapping.Kind != model.KUnbound {
			return Value{}, raise("ValueError", "Format string contains positional fields")
		}
		if *auto >= len(args) {
			return Value{}, raise("IndexError", "Replacement index %d out of range for positional args tuple", *auto)
		}
		v = args[*auto]
		*auto++
	case strings.Trim(head, "0123456789") == "":
		if *auto > 0 {
			return Value{}, raise("ValueError", "cannot switch from automatic field numbering to manual field specification")
		}
		*manual = true
		n, err := specInt(head)
		if err != nil {
			return Value{}, err
		}
		if mapping.Kind != model.KUnbound {
			return Value{}, raise("ValueError", "Format string contains positional fields")
		}
		if n >= len(args) {
			return Value{}, raise("IndexError", "Replacement index %d out of range for positional args tuple", n)
		}
		v = args[n]
	case mapping.Kind != model.KUnbound:
		k, err := r.newStr(head)
		if err != nil {
			return Value{}, err
		}
		if v, err = r.getItem(mapping, k); err != nil {
			return Value{}, err
		}
	default:
		var ok bool
		if v, ok = kw[head]; !ok {
			k, err := r.newStr(head)
			if err != nil {
				return Value{}, err
			}
			return Value{}, r.keyError(k)
		}
	}
	// The rest is looked up as FieldNameIterator yields it, its error where the parts stop.
	for _, part := range parts {
		var err error
		if part.attr {
			v, err = r.getAttr(v, part.key)
		} else {
			var k Value
			if k, err = r.fieldKey(part.key); err == nil {
				v, err = r.getItem(v, k)
			}
		}
		if err != nil {
			return Value{}, err
		}
	}
	if perr != nil {
		return Value{}, perr
	}
	return v, nil
}
