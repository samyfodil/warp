package runtime

import (
	"math"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/unicodedb"
	"github.com/samyfodil/warp/internal/value"
)

// The str methods. Indexes are code points, as in Python; a str is UTF-8 in the arena, so a method
// that takes or returns positions works on runes.

func (r *Runtime) strArg(v Value, method string) (string, error) {
	s, ok := r.strValue(v)
	if !ok {
		return "", raise("TypeError", "%s() argument must be str, not %s", method, r.typeName(v))
	}
	return s, nil
}

// strArgAt is strArg for a method whose argument errors name the argument's position, as argument
// clinic's do.
func (r *Runtime) strArgAt(v Value, method string, pos int) (string, error) {
	s, ok := r.strValue(v)
	if !ok {
		return "", raise("TypeError", "%s() argument %d must be str, not %s", method, pos, r.argTypeName(v))
	}
	return s, nil
}

// strSplitlines is str.splitlines of s as a list, the line ends kept when keep (PyUnicode_Splitlines).
func (r *Runtime) strSplitlines(s string, keep bool) (Value, error) {
	var out []Value
	for s != "" {
		i := strings.IndexAny(s, "\n\r\v\f\x1c\x1d\x1e\u0085\u2028\u2029")
		line, rest := s, ""
		if i >= 0 {
			n := 1
			if s[i] == '\r' && strings.HasPrefix(s[i:], "\r\n") {
				n = 2
			} else if s[i] >= 0x80 {
				_, n = decodeRune(s[i:])
			}
			line, rest = s[:i], s[i+n:]
			if keep {
				line = s[:i+n]
			}
		}
		v, err := r.newStr(line)
		if err != nil {
			return Value{}, err
		}
		out = append(out, v)
		s = rest
	}
	return r.newList(out)
}

// window resolves optional start and end arguments (args[0], args[1]) against n items as
// stringlib's ADJUST_INDICES does: end clamped to n, a negative one counted from the end and floored
// at 0; start may stay past n or past end, which each method takes as finding nothing.
func (r *Runtime) window(args []Value, n int) (int, int, error) {
	start, end := 0, n
	conv := func(v Value, dst *int) error {
		if v.Kind == model.KNone {
			return nil
		}
		if !r.indexable(v) {
			return raise("TypeError", "slice indices must be integers or None or have an __index__ method")
		}
		iv, err := r.toIndex(v)
		if err != nil {
			return err
		}
		// _PyEval_SliceIndex saturates to the ssize_t range.
		b := r.bigOf(iv)
		switch {
		case b.IsInt64():
			*dst = int(b.Int64())
		case b.Sign() < 0:
			*dst = math.MinInt64
		default:
			*dst = math.MaxInt64
		}
		return nil
	}
	if len(args) > 0 {
		if err := conv(args[0], &start); err != nil {
			return 0, 0, err
		}
	}
	if len(args) > 1 {
		if err := conv(args[1], &end); err != nil {
			return 0, 0, err
		}
	}
	if end > n {
		end = n
	} else if end < 0 {
		end = max(end+n, 0)
	}
	if start < 0 {
		start = max(start+n, 0)
	}
	return start, end, nil
}

// runeIndex is find and rfind of sub in rs[from:to], as a code point index: the window's encoded
// text searched with strings.Index or LastIndex (Rabin-Karp for a long sub, linear where comparing
// at every position is quadratic), whose byte offset is a code point boundary because the encoding
// synchronizes itself.
func runeIndex(rs []rune, sub string, from, to int, last bool) int {
	if runeCount(sub) > to-from {
		return -1
	}
	window := runeStr(rs[from:to])
	var i int
	if last {
		i = strings.LastIndex(window, sub)
	} else {
		i = strings.Index(window, sub)
	}
	if i < 0 {
		return -1
	}
	return from + runeCount(window[:i])
}

func strMethods() {
	self := func(r *Runtime, args []Value) string { return r.m.ReadString(mem.Ref(args[0].Payload)) }
	def("find", value.KindString, strFindFn)
	def("rfind", value.KindString, strRfindFn)
	def("index", value.KindString, strIndexFn)
	def("rindex", value.KindString, strRindexFn)
	def("count", value.KindString, strCountFn)
	def("startswith", value.KindString, strStartswithFn)
	def("endswith", value.KindString, strEndswithFn)
	def("strip", value.KindString, strStripFn)
	def("lstrip", value.KindString, strLstripFn)
	def("rstrip", value.KindString, strRstripFn)
	for _, m := range []struct {
		name string
		fn   func(*Runtime, []Value) (Value, error)
	}{{"ljust", strLjustFn}, {"rjust", strRjustFn}, {"center", strCenterFn}, {"zfill", strZfillFn}} {
		def(m.name, value.KindString, m.fn)
	}
	for _, m := range []struct {
		name string
		fn   func(*Runtime, []Value) (Value, error)
	}{{"casefold", strCasefoldFn}, {"swapcase", strSwapcaseFn}, {"capitalize", strCapitalizeFn}, {"title", strTitleFn}} {
		def(m.name, value.KindString, m.fn)
	}
	for _, m := range []struct {
		name string
		fn   func(*Runtime, []Value) (Value, error)
	}{
		{"isdigit", strIsdigitFn}, {"isdecimal", strIsdecimalFn}, {"isnumeric", strIsnumericFn}, {"isalpha", strIsalphaFn},
		{"isalnum", strIsalnumFn}, {"isspace", strIsspaceFn}, {"isascii", strIsasciiFn}, {"isprintable", strIsprintableFn},
		{"isupper", strIsupperFn}, {"islower", strIslowerFn}, {"istitle", strIstitleFn}, {"isidentifier", strIsidentifierFn},
	} {
		def(m.name, value.KindString, m.fn)
	}
	def("partition", value.KindString, strPartitionFn)
	builtins[methods[methodKey{value.KindString, "partition"}]].instSelf = true
	def("rpartition", value.KindString, strRpartitionFn)
	builtins[methods[methodKey{value.KindString, "rpartition"}]].instSelf = true
	def("splitlines", value.KindString, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("splitlines", args[1:], 0, 1); err != nil {
			return Value{}, err
		}
		keep := false
		if len(args) == 2 {
			var err error
			if keep, err = r.truth(args[1]); err != nil {
				return Value{}, err
			}
		}
		return r.strSplitlines(self(r, args), keep)
	})
	def("expandtabs", value.KindString, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("expandtabs", args[1:], 0, 1); err != nil {
			return Value{}, err
		}
		size := 8
		if len(args) > 1 {
			var err error
			if size, err = r.clinicInt(args[1]); err != nil {
				return Value{}, err
			}
		}
		var b strings.Builder
		col := 0
		for _, c := range runes(self(r, args)) {
			switch c {
			case '\t':
				if size > 0 {
					n := size - col%size
					if err := r.sizeLimit(int64(b.Len()) + int64(n)); err != nil {
						return Value{}, err
					}
					b.WriteString(strings.Repeat(" ", n))
					col += n
				}
			case '\n', '\r':
				writeRune(&b, c)
				col = 0
			default:
				writeRune(&b, c)
				col++
			}
		}
		return r.newStr(b.String())
	})
	def("removeprefix", value.KindString, strRemoveprefixFn)
	def("removesuffix", value.KindString, strRemovesuffixFn)
	def("replace", value.KindString, strReplaceFn)
	def("rsplit", value.KindString, strRsplitFn)
}

// joinSeq is a list of the items of iterable v, PySequence_Fast's: join's own TypeError for a value
// that is not one.
func (r *Runtime) joinSeq(v Value) (Value, error) {
	it, err := r.getIter(v)
	if err != nil {
		if pe, ok := err.(*PyError); ok && pe.Type == "TypeError" {
			return Value{}, raise("TypeError", "can only join an iterable")
		}
		return Value{}, err
	}
	var xs []Value
	for {
		x, ok, err := r.next(it)
		if err != nil {
			return Value{}, err
		}
		if !ok {
			return r.newList(xs)
		}
		r.hold(x)
		xs = append(xs, x)
	}
}

// isPySpace is str.isspace's whitespace (Py_UNICODE_ISSPACE).
func isPySpace(c rune) bool { return unicodedb.IsSpace(c) }
