package runtime

import (
	"fmt"
	"math"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// parseTuple is PyArg_ParseTuple (Python/getargs.c) over a tuple's items, for the codes the
// runtime's callers use: b h i n into *int; B H I k K into *uint64; p into *bool; s and y* into
// *string; S, U and O into *Value; O& takes a func(Value) error that converts and stores; et takes
// the encoding, then a *string. "|" starts the optional ones, which leave their destination as it
// was; the format ends in ":fname" or ";message".
func (r *Runtime) parseTuple(items []Value, format string, dst ...any) error {
	return r.parseItems(items, format, false, dst...)
}

// parseArg is PyArg_Parse of one object, whose errors name the argument without its number.
func (r *Runtime) parseArg(v Value, format string, dst ...any) error {
	return r.parseItems([]Value{v}, format, true, dst...)
}

func (r *Runtime) parseItems(items []Value, format string, single bool, dst ...any) error {
	var fname, message string
	if i := strings.IndexAny(format, ":;"); i >= 0 {
		if format[i] == ':' {
			fname = format[i+1:]
		} else {
			message = format[i+1:]
		}
		format = format[:i]
	}
	minArgs, maxArgs := -1, 0
	for i := 0; i < len(format); i++ {
		switch c := format[i]; {
		case c == '(':
			i = groupEnd(format, i)
			maxArgs++
		case c == '|':
			minArgs = maxArgs
		case c == '*' || c == '&' || c == 't' && i > 0 && format[i-1] == 'e':
		default:
			maxArgs++
		}
	}
	if minArgs < 0 {
		minArgs = maxArgs
	}
	if n := len(items); n < minArgs || n > maxArgs {
		if message != "" {
			return raise("TypeError", "%s", message)
		}
		name := "function"
		if fname != "" {
			name = fname + "()"
		}
		how, want := "exactly", minArgs
		switch {
		case minArgs == maxArgs:
		case n < minArgs:
			how = "at least"
		default:
			how, want = "at most", maxArgs
		}
		return raise("TypeError", "%s takes %s %d argument%s (%d given)", name, how, want, plural(want), n)
	}
	d := 0
	for i, arg := 0, 0; i < len(format) && arg < len(items); i++ {
		c := format[i]
		if c == '|' {
			continue
		}
		v := items[arg]
		arg++
		var msg string
		var err error
		switch {
		case c == '(':
			end := groupEnd(format, i)
			var used int
			msg, used, err = r.convertTuple(v, format[i+1:end], dst[d:])
			i, d = end, d+used-1
		case c == 'e':
			msg, err = r.convertEncoded(v, dst[d].(string), dst[d+1].(*string))
			d++
		default:
			msg, err = r.convertSimple(c, format[i+1:], v, dst[d])
		}
		if c == 'e' || c == 'y' || c == 'O' && strings.HasPrefix(format[i+1:], "&") {
			i++
		}
		d++
		if err != nil {
			return err
		}
		if msg != "" {
			if message != "" {
				return raise("TypeError", "%s", message)
			}
			prefix := ""
			if fname != "" {
				prefix = fname + "() "
			}
			sep := " "
			if strings.HasPrefix(msg, ",") {
				sep = ""
			}
			if single {
				return raise("TypeError", "%sargument%s%s", prefix, sep, msg)
			}
			return raise("TypeError", "%sargument %d%s%s", prefix, arg, sep, msg)
		}
	}
	return nil
}

// groupEnd is the index of the ')' closing the group format[open] begins.
func groupEnd(format string, open int) int {
	depth := 0
	for i := open; i < len(format); i++ {
		switch format[i] {
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return len(format) - 1
}

// convertTuple is converttuple: v a sequence (not bytes) of one item for each unit of format sub
// (single-letter codes and groups), converted into dst in turn. A failed item's message is prefixed
// ", item N", as seterror names it; used is how many of dst it filled.
func (r *Runtime) convertTuple(v Value, sub string, dst []any) (msg string, used int, err error) {
	var units []string
	for i := 0; i < len(sub); i++ {
		end := i
		if sub[i] == '(' {
			end = groupEnd(sub, i)
		}
		units = append(units, sub[i:end+1])
		i = end
	}
	if !r.sequenceCheck(v) || r.unwrap(v).Kind == model.KBytes {
		return fmt.Sprintf("must be %d-item sequence, not %s", len(units), r.argTypeName(v)), 0, nil
	}
	items, err := r.items(v)
	if err != nil {
		return "", 0, err
	}
	r.hold(items...)
	if len(items) != len(units) {
		return fmt.Sprintf("must be sequence of length %d, not %d", len(units), len(items)), 0, nil
	}
	for i, unit := range units {
		if unit[0] == '(' {
			var n int
			msg, n, err = r.convertTuple(items[i], unit[1:len(unit)-1], dst[used:])
			used += n
		} else {
			msg, err = r.convertSimple(unit[0], "", items[i], dst[used])
			used++
		}
		if err != nil {
			return "", used, err
		}
		if msg != "" {
			sep := " "
			if strings.HasPrefix(msg, ",") {
				sep = ""
			}
			return fmt.Sprintf(", item %d%s%s", i, sep, msg), used, nil
		}
	}
	return "", used, nil
}

// argTypeName is how CPython's argument errors name v's type (_PyArg_BadArgument): None by itself.
func (r *Runtime) argTypeName(v Value) string {
	if v.Kind == model.KNone {
		return "None"
	}
	return r.typeName(v)
}

// convertSimple is convertsimple: an error already raised, or converterr's message.
func (r *Runtime) convertSimple(c byte, rest string, v Value, dst any) (string, error) {
	u := r.unwrap(v)
	mustBe := func(want string) string {
		return fmt.Sprintf("must be %s, not %s", want, r.argTypeName(v))
	}
	switch c {
	case 'b', 'h', 'i':
		n, err := r.clinicLong(v)
		if err != nil {
			return "", err
		}
		lo, hi, what := int64(math.MinInt32), int64(math.MaxInt32), "signed integer"
		switch c {
		case 'b':
			lo, hi, what = 0, math.MaxUint8, "unsigned byte integer"
		case 'h':
			lo, hi, what = math.MinInt16, math.MaxInt16, "signed short integer"
		}
		if n < lo {
			return "", raise("OverflowError", "%s is less than minimum", what)
		}
		if n > hi {
			return "", raise("OverflowError", "%s is greater than maximum", what)
		}
		*dst.(*int) = int(n)
	case 'B', 'H', 'I', 'k', 'K':
		if (c == 'k' || c == 'K') && !isIntLike(u) {
			return mustBe("int"), nil
		}
		n, err := r.longMask(v)
		if err != nil {
			return "", err
		}
		switch {
		case c == 'B':
			n &= math.MaxUint8
		case c == 'H':
			n &= math.MaxUint16
		case c == 'I', c == 'k' && r.cLongSize() == 4:
			n &= math.MaxUint32
		}
		*dst.(*uint64) = n
	case 'p':
		b, err := r.truth(v)
		if err != nil {
			return "", err
		}
		*dst.(*bool) = b
	case 's':
		if u.Kind != value.KindString {
			return mustBe("str"), nil
		}
		s, err := r.utf8Arg(u)
		if err != nil {
			return "", err
		}
		if strings.IndexByte(s, 0) >= 0 {
			return "", raise("ValueError", "embedded null character")
		}
		*dst.(*string) = s
	case 'y':
		if !strings.HasPrefix(rest, "*") {
			return "", raise("SystemError", "parseTuple: unsupported format y%s", rest)
		}
		// getbuffer's failure is PyObject_GetBuffer's TypeError, which converterr leaves as it is.
		if u.Kind == value.KindString || !isBytesLike(u) && u.Kind != model.KMemView && !r.isBuffer(u) {
			return "", raise("TypeError", "a bytes-like object is required, not '%s'", r.typeName(v))
		}
		b, err := r.ioBuffer(v, "")
		if err != nil {
			return "", err
		}
		*dst.(*string) = string(b)
	case 'n':
		n, err := r.clinicSsize(v)
		if err != nil {
			return "", err
		}
		*dst.(*int) = n
	case 'U':
		if u.Kind != value.KindString {
			return mustBe("str"), nil
		}
		*dst.(*Value) = v
	case 'S':
		if u.Kind != model.KBytes {
			return mustBe("bytes"), nil
		}
		*dst.(*Value) = v
	case 'O':
		if strings.HasPrefix(rest, "&") {
			return "", dst.(func(Value) error)(v)
		}
		*dst.(*Value) = v
	default:
		return "", raise("SystemError", "parseTuple: unsupported format %c", c)
	}
	return "", nil
}

// convertEncoded is the "et" converter: bytes and bytearray as they are, a str encoded with enc.
func (r *Runtime) convertEncoded(v Value, enc string, dst *string) (string, error) {
	u := r.unwrap(v)
	var b string
	switch u.Kind {
	case model.KBytes, model.KByteArray:
		b = r.bytesOf(u)
	case value.KindString:
		e, err := r.encodeTo(r.m.ReadString(mem.Ref(u.Payload)), enc, "strict")
		if err != nil {
			return "", err
		}
		b = r.bytesOf(e)
	default:
		return "must be str, bytes or bytearray, not " + r.argTypeName(v), nil
	}
	if strings.IndexByte(b, 0) >= 0 {
		got := r.typeName(v)
		return "must be encoded string without null bytes, not " + got, nil
	}
	*dst = b
	return "", nil
}
