package runtime

import (
	"math/big"
	"strings"

	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// bytesPercent is bytes % args and bytearray % args (PEP 461), Objects/bytesobject.c's
// _PyBytes_FormatEx: format is the left operand's content, the result the formatted bytes.
func (r *Runtime) bytesPercent(format string, args Value) (string, error) {
	const (
		fLJust = 1 << iota
		fSign
		fBlank
		fAlt
		fZero
	)
	arglen, argidx := -1, -2
	base := r.unwrap(args)
	var items []Value
	if base.Kind == model.KTuple {
		var err error
		if items, err = r.items(base); err != nil {
			return "", err
		}
		arglen, argidx = len(items), 0
	}
	var dict Value
	// A type with mp_subscript other than tuple, bytes, str and bytearray serves %(key)s.
	switch base.Kind {
	case model.KTuple, model.KBytes, value.KindString, model.KByteArray:
	case model.KDict, model.KList, model.KMemView, model.KRange:
		dict = args
	default:
		if _, getitem := r.special(args, "__getitem__"); getitem {
			dict = args
		}
	}
	cur := args
	nextArg := func() (Value, error) {
		if argidx < arglen {
			argidx++
			if arglen < 0 {
				return cur, nil
			}
			return items[argidx-1], nil
		}
		return Value{}, raise("TypeError", "not enough arguments for format string")
	}
	var res strings.Builder
	i := 0
	for i < len(format) {
		if format[i] != '%' {
			j := strings.IndexByte(format[i+1:], '%')
			if j < 0 {
				res.WriteString(format[i:])
				break
			}
			res.WriteString(format[i : i+1+j])
			i += 1 + j
			continue
		}
		i++
		if i < len(format) && format[i] == '%' {
			res.WriteByte('%')
			i++
			continue
		}
		if i < len(format) && format[i] == '(' {
			if dict.Kind == 0 {
				return "", raise("TypeError", "format requires a mapping")
			}
			i++
			start, depth := i, 1
			for depth > 0 && i < len(format) {
				switch format[i] {
				case ')':
					depth--
				case '(':
					depth++
				}
				i++
			}
			if depth > 0 {
				return "", raise("ValueError", "incomplete format key")
			}
			key, err := r.newBytes(format[start : i-1])
			if err != nil {
				return "", err
			}
			if cur, err = r.getItem(dict, key); err != nil {
				return "", err
			}
			r.hold(cur)
			arglen, argidx, items = -1, -2, nil
		}
		flags, width, prec := 0, -1, -1
		c := byte(0)
		end := func() bool { return i >= len(format) }
		for !end() {
			c = format[i]
			i++
			switch c {
			case '-':
				flags |= fLJust
				continue
			case '+':
				flags |= fSign
				continue
			case ' ':
				flags |= fBlank
				continue
			case '#':
				flags |= fAlt
				continue
			case '0':
				flags |= fZero
				continue
			}
			break
		}
		// "fmtcnt < 0" in C: the format ran out before the conversion character.
		ranOut := c == 0 || end() && strings.IndexByte("-+ #0", c) >= 0
		if !ranOut && c == '*' {
			v, err := nextArg()
			if err != nil {
				return "", err
			}
			if !isIntLike(r.unwrap(v)) {
				return "", raise("TypeError", "* wants int")
			}
			if width, err = r.clinicSsize(r.unwrap(v)); err != nil {
				return "", err
			}
			if width < 0 {
				flags |= fLJust
				width = -width
			}
			if ranOut = end(); !ranOut {
				c = format[i]
				i++
			}
		} else if !ranOut && c >= '0' && c <= '9' {
			width = int(c - '0')
			ranOut = true
			for !end() {
				c = format[i]
				i++
				if c < '0' || c > '9' {
					ranOut = false
					break
				}
				if width > (int(^uint(0)>>1)-int(c-'0'))/10 {
					return "", raise("ValueError", "width too big")
				}
				width = width*10 + int(c-'0')
			}
		}
		if !ranOut && c == '.' {
			prec = 0
			if ranOut = end(); !ranOut {
				c = format[i]
				i++
			}
			if !ranOut && c == '*' {
				v, err := nextArg()
				if err != nil {
					return "", err
				}
				if !isIntLike(r.unwrap(v)) {
					return "", raise("TypeError", "* wants int")
				}
				if prec, err = r.clinicInt(r.unwrap(v)); err != nil {
					return "", err
				}
				prec = max(prec, 0)
				if ranOut = end(); !ranOut {
					c = format[i]
					i++
				}
			} else if !ranOut && c >= '0' && c <= '9' {
				prec = int(c - '0')
				ranOut = true
				for !end() {
					c = format[i]
					i++
					if c < '0' || c > '9' {
						ranOut = false
						break
					}
					if prec > (1<<31-1-int(c-'0'))/10 {
						return "", raise("ValueError", "prec too big")
					}
					prec = prec*10 + int(c-'0')
				}
			}
		}
		if !ranOut && (c == 'h' || c == 'l' || c == 'L') {
			if ranOut = end(); !ranOut {
				c = format[i]
				i++
			}
		}
		if ranOut {
			return "", raise("ValueError", "incomplete format")
		}
		v, err := nextArg()
		if err != nil {
			return "", err
		}
		var pbuf string
		sign := false
		fill := byte(' ')
		switch c {
		case 'r', 'a':
			s, err := r.toRepr(v)
			if err != nil {
				return "", err
			}
			pbuf = asciiEscape(s)
			if prec >= 0 && len(pbuf) > prec {
				pbuf = pbuf[:prec]
			}
		case 's', 'b':
			if pbuf, err = r.bytesFormatObj(v); err != nil {
				return "", err
			}
			if prec >= 0 && len(pbuf) > prec {
				pbuf = pbuf[:prec]
			}
		case 'i', 'd', 'u', 'o', 'x', 'X':
			if pbuf, err = r.bytesFormatLong(v, flags&fAlt != 0, prec, c); err != nil {
				return "", err
			}
			sign = true
			if flags&fZero != 0 {
				fill = '0'
			}
		case 'e', 'E', 'f', 'F', 'g', 'G':
			x, err := r.floatArg(v)
			if err != nil {
				return "", raise("TypeError", "float argument required, not %s", r.typeName(v))
			}
			if prec < 0 {
				prec = 6
			}
			if pbuf, err = r.formatFloat(x, fmtSpec{typ: c, precision: prec, alt: flags&fAlt != 0}); err != nil {
				return "", err
			}
			sign = true
			if flags&fZero != 0 {
				fill = '0'
			}
		case 'c':
			b, err := r.byteConverter(v)
			if err != nil {
				return "", err
			}
			pbuf = string([]byte{b})
		default:
			return "", raise("ValueError", "unsupported format character '%c' (0x%x) at index %d", c, c, i-1)
		}
		signCh := byte(0)
		if sign {
			switch {
			case pbuf != "" && (pbuf[0] == '-' || pbuf[0] == '+'):
				signCh, pbuf = pbuf[0], pbuf[1:]
			case flags&fSign != 0:
				signCh = '+'
			case flags&fBlank != 0:
				signCh = ' '
			}
		}
		n := len(pbuf)
		width = max(width, n)
		if err := r.sizeLimit(int64(res.Len() + width + 1)); err != nil {
			return "", err
		}
		if signCh != 0 {
			if fill != ' ' {
				res.WriteByte(signCh)
			}
			if width > n {
				width--
			}
		}
		alt := flags&fAlt != 0 && (c == 'o' || c == 'x' || c == 'X')
		if alt {
			if fill != ' ' {
				res.WriteString(pbuf[:2])
				pbuf = pbuf[2:]
			}
			width = max(width-2, 0)
			n -= 2
		}
		if width > n && flags&fLJust == 0 {
			res.WriteString(strings.Repeat(string(fill), width-n))
			width = n
		}
		if fill == ' ' {
			if signCh != 0 {
				res.WriteByte(signCh)
			}
			if alt {
				res.WriteString(pbuf[:2])
				pbuf = pbuf[2:]
			}
		}
		res.WriteString(pbuf)
		if width > n {
			res.WriteString(strings.Repeat(" ", width-n))
		}
		if dict.Kind != 0 && argidx < arglen {
			return "", raise("TypeError", "not all arguments converted during bytes formatting")
		}
	}
	if argidx < arglen && dict.Kind == 0 {
		return "", raise("TypeError", "not all arguments converted during bytes formatting")
	}
	return res.String(), nil
}

// bytesFormatObj is format_obj, %b and %s: a bytes-like object's content, or what __bytes__ gives.
func (r *Runtime) bytesFormatObj(v Value) (string, error) {
	if u := r.unwrap(v); u.Kind == model.KBytes || u.Kind == model.KByteArray {
		return r.bytesOf(u), nil
	}
	if fn, ok := r.special(v, "__bytes__"); ok {
		res, err := r.callSpecial(fn, v)
		if err != nil {
			return "", err
		}
		if u := r.unwrap(res); u.Kind != model.KBytes {
			return "", raise("TypeError", "__bytes__ returned non-bytes (type %s)", r.typeName(res))
		}
		return r.bytesOf(r.unwrap(res)), nil
	}
	if u := r.unwrap(v); u.Kind == model.KMemView || r.isBuffer(u) {
		b, err := r.ioBuffer(v, "")
		return string(b), err
	}
	return "", raise("TypeError", "%%b requires a bytes-like object, or an object that implements __bytes__, not '%s'", r.typeName(v))
}

// bytesFormatLong is formatlong: %d, %i, %u, %o, %x and %X through _PyUnicode_FormatLong.
func (r *Runtime) bytesFormatLong(v Value, alt bool, prec int, typ byte) (string, error) {
	if typ == 'i' || typ == 'u' {
		typ = 'd'
	}
	iv := v
	if !isIntLike(r.unwrap(v)) {
		var err error
		if r.numberCheck(v) {
			if typ == 'o' || typ == 'x' || typ == 'X' {
				iv, err = r.toIndex(v)
			} else {
				iv, err = r.toInt(v)
			}
			if err != nil && !r.errIs(err, "TypeError") {
				return "", err
			}
		}
		if err != nil || !r.numberCheck(v) {
			what := "a real number"
			if typ == 'o' || typ == 'x' || typ == 'X' {
				what = "an integer"
			}
			return "", raise("TypeError", "%%%c format: %s is required, not %s", typ, what, r.typeName(v))
		}
	}
	return r.formatLong(r.bigOf(r.unwrap(iv)), alt, prec, typ)
}

// formatLong is _PyUnicode_FormatLong: the digits of n in typ's base, zero-padded to prec digits,
// after the sign and, for alt, the base prefix.
func (r *Runtime) formatLong(n *big.Int, alt bool, prec int, typ byte) (string, error) {
	var digits, prefix string
	switch typ {
	case 'd':
		s, err := r.bigDecimal(new(big.Int).Abs(n))
		if err != nil {
			return "", err
		}
		digits = s
	case 'o':
		digits, prefix = new(big.Int).Abs(n).Text(8), "0o"
	default:
		digits, prefix = new(big.Int).Abs(n).Text(16), "0x"
	}
	if err := r.longPrecision(prec); err != nil {
		return "", err
	}
	if prec > len(digits) {
		digits = strings.Repeat("0", prec-len(digits)) + digits
	}
	if !alt {
		prefix = ""
	}
	s := prefix + digits
	if typ == 'X' {
		s = strings.ToUpper(s)
	}
	if n.Sign() < 0 {
		s = "-" + s
	}
	return s, nil
}

// numberCheck is PyNumber_Check: an int, float or complex, or an object with __index__, __int__ or
// __float__.
func (r *Runtime) numberCheck(v Value) bool {
	switch r.unwrap(v).Kind {
	case model.KInt, value.KindBigInt, model.KBool, model.KFloat, model.KComplex:
		return true
	}
	for _, name := range []string{"__index__", "__int__", "__float__"} {
		if _, ok := r.special(v, name); ok {
			return true
		}
	}
	return false
}

// byteConverter is byte_converter, %c: a one-byte bytes or bytearray, or an int in range(256).
func (r *Runtime) byteConverter(v Value) (byte, error) {
	if (v.Kind == model.KBytes || v.Kind == model.KByteArray) && len(r.bytesOf(v)) == 1 {
		return r.bytesOf(v)[0], nil
	}
	iv, err := r.toIndex(v)
	if err != nil {
		if r.errIs(err, "TypeError") {
			return 0, raise("TypeError", "%%c requires an integer in range(256) or a single byte")
		}
		return 0, err
	}
	n := r.bigOf(iv)
	if !n.IsInt64() || n.Int64() < 0 || n.Int64() > 255 {
		return 0, raise("OverflowError", "%%c arg not in range(256)")
	}
	return byte(n.Int64()), nil
}
