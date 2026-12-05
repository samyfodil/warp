//go:build (!amd64 && !arm64) || coreoracle

package runtime

import (
	"math"
	"strings"

	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The Go bodies of the str search, strip, split, replace and join builtins jitcore implements (docs/80),
// for the architectures it has no machine code for and for the tests that check its machine code
// against them (coreoracle).

// The argument parsers of str's methods, whose arity errors differ.
const (
	strArgsTuple  = iota // PyArg_ParseTuple (and a keyword parser's positional count)
	strArgsO             // METH_O
	strArgsClinic        // _PyArg_CheckPositional
)

// strArity is the error CPython's parser style raises for str method name called with args (self
// first) outside lo to hi arguments after self.
func strArity(name string, args []Value, lo, hi, style int) error {
	if len(args) == 0 {
		return raise("TypeError", "unbound method str.%s() needs an argument", name)
	}
	n := len(args) - 1
	if n >= lo && n <= hi {
		return nil
	}
	switch style {
	case strArgsO:
		return raise("TypeError", "str.%s() takes exactly one argument (%d given)", name, n)
	case strArgsClinic:
		return checkPositional(name, n, lo, hi)
	}
	return arity(name, args[1:], lo, hi)
}

// strMust is the text of str argument v, ensure_unicode's TypeError for any other value.
func strMust(r *Runtime, v Value) (string, error) {
	s, ok := r.strValue(v)
	if !ok {
		return "", raise("TypeError", "must be str, not %s", r.typeName(v))
	}
	return s, nil
}

func strSelf(r *Runtime, args []Value) string {
	s, _ := r.strValue(args[0])
	return s
}

func strFindAt(r *Runtime, args []Value, name string, last, raises bool) (Value, error) {
	if err := strArity(name, args, 1, 3, strArgsTuple); err != nil {
		return Value{}, err
	}
	rs := runes(strSelf(r, args))
	lo, hi, err := r.window(args[2:], len(rs))
	if err != nil {
		return Value{}, err
	}
	sub, err := strMust(r, args[1])
	if err != nil {
		return Value{}, err
	}
	i := runeIndex(rs, sub, lo, hi, last)
	if i < 0 && raises {
		return Value{}, raise("ValueError", "substring not found")
	}
	return Int(int64(i)), nil
}

func strFindGo(r *Runtime, args []Value) (Value, error) {
	return strFindAt(r, args, "find", false, false)
}
func strRfindGo(r *Runtime, args []Value) (Value, error) {
	return strFindAt(r, args, "rfind", true, false)
}
func strIndexGo(r *Runtime, args []Value) (Value, error) {
	return strFindAt(r, args, "index", false, true)
}
func strRindexGo(r *Runtime, args []Value) (Value, error) {
	return strFindAt(r, args, "rindex", true, true)
}

func strCountGo(r *Runtime, args []Value) (Value, error) {
	if err := strArity("count", args, 1, 3, strArgsTuple); err != nil {
		return Value{}, err
	}
	rs := runes(strSelf(r, args))
	lo, hi, err := r.window(args[2:], len(rs))
	if err != nil {
		return Value{}, err
	}
	sub, err := strMust(r, args[1])
	if err != nil {
		return Value{}, err
	}
	if hi-lo < runeCount(sub) {
		return Int(0), nil
	}
	if sub == "" {
		return Int(int64(hi - lo + 1)), nil
	}
	return Int(int64(strings.Count(runeStr(rs[lo:hi]), sub))), nil
}

func strAffixAt(r *Runtime, args []Value, name string, test func(s, p string) bool) (Value, error) {
	if err := strArity(name, args, 1, 3, strArgsTuple); err != nil {
		return Value{}, err
	}
	rs := runes(strSelf(r, args))
	lo, hi, err := r.window(args[2:], len(rs))
	if err != nil {
		return Value{}, err
	}
	s := ""
	if lo <= hi {
		s = runeStr(rs[lo:hi])
	}
	if u := r.unwrap(args[1]); u.Kind != value.KindString && u.Kind != model.KTuple {
		return Value{}, raise("TypeError", "%s first arg must be str or a tuple of str, not %s", name, r.typeName(args[1]))
	}
	cands := []Value{args[1]}
	if r.unwrap(args[1]).Kind == model.KTuple {
		cands, _ = r.items(r.unwrap(args[1]))
	}
	for _, c := range cands {
		cs, ok := r.strValue(c)
		if !ok {
			return Value{}, raise("TypeError", "tuple for %s must only contain str, not %s", name, r.typeName(c))
		}
		if lo <= hi && test(s, cs) {
			return Bool(true), nil
		}
	}
	return Bool(false), nil
}

func strStartswithGo(r *Runtime, args []Value) (Value, error) {
	return strAffixAt(r, args, "startswith", strings.HasPrefix)
}

func strEndswithGo(r *Runtime, args []Value) (Value, error) {
	return strAffixAt(r, args, "endswith", strings.HasSuffix)
}

func strStripAt(r *Runtime, args []Value, name string, left, right bool) (Value, error) {
	if err := strArity(name, args, 0, 1, strArgsClinic); err != nil {
		return Value{}, err
	}
	s := strSelf(r, args)
	cut := func(c rune) bool { return isPySpace(c) }
	if len(args) == 2 && args[1].Kind != model.KNone {
		chars, ok := r.strValue(args[1])
		if !ok {
			return Value{}, raise("TypeError", "%s arg must be None or str", name)
		}
		cut = func(c rune) bool { return strings.ContainsRune(chars, c) }
	}
	if left {
		s = strings.TrimLeftFunc(s, cut)
	}
	if right {
		s = strings.TrimRightFunc(s, cut)
	}
	return r.newStr(s)
}

func strStripGo(r *Runtime, args []Value) (Value, error) {
	return strStripAt(r, args, "strip", true, true)
}

func strLstripGo(r *Runtime, args []Value) (Value, error) {
	return strStripAt(r, args, "lstrip", true, false)
}

func strRstripGo(r *Runtime, args []Value) (Value, error) {
	return strStripAt(r, args, "rstrip", false, true)
}

func strPartitionAt(r *Runtime, args []Value, name string, last bool) (Value, error) {
	if err := strArity(name, args, 1, 1, strArgsO); err != nil {
		return Value{}, err
	}
	sep, err := strMust(r, args[1])
	if err != nil {
		return Value{}, err
	}
	if sep == "" {
		return Value{}, raise("ValueError", "empty separator")
	}
	s := strSelf(r, []Value{r.unwrap(args[0])})
	i := strings.Index(s, sep)
	if last {
		i = strings.LastIndex(s, sep)
	}
	parts := [3]string{s, "", ""}
	if last {
		parts = [3]string{"", "", s}
	}
	if i >= 0 {
		parts = [3]string{s[:i], sep, s[i+len(sep):]}
	}
	vals := make([]Value, 3)
	for k, p := range parts {
		switch {
		case i >= 0 && k == 1:
			vals[k] = args[1]
		case i < 0 && (k == 0 && !last || k == 2 && last):
			vals[k] = args[0]
		default:
			if vals[k], err = r.newStr(p); err != nil {
				return Value{}, err
			}
			r.hold(vals[k])
		}
	}
	return r.newTuple(vals)
}

func strPartitionGo(r *Runtime, args []Value) (Value, error) {
	return strPartitionAt(r, args, "partition", false)
}

func strRpartitionGo(r *Runtime, args []Value) (Value, error) {
	return strPartitionAt(r, args, "rpartition", true)
}

func strRemoveAt(r *Runtime, args []Value, name string, prefix bool) (Value, error) {
	if err := strArity(name, args, 1, 1, strArgsO); err != nil {
		return Value{}, err
	}
	x, ok := r.strValue(args[1])
	if !ok {
		return Value{}, raise("TypeError", "%s() argument must be str, not %s", name, r.argTypeName(args[1]))
	}
	s := strSelf(r, args)
	if prefix {
		s = strings.TrimPrefix(s, x)
	} else {
		s = strings.TrimSuffix(s, x)
	}
	return r.newStr(s)
}

func strRemoveprefixGo(r *Runtime, args []Value) (Value, error) {
	return strRemoveAt(r, args, "removeprefix", true)
}

func strRemovesuffixGo(r *Runtime, args []Value) (Value, error) {
	return strRemoveAt(r, args, "removesuffix", false)
}

func strReplaceGo(r *Runtime, args []Value) (Value, error) {
	if err := strArity("replace", args, 2, 3, strArgsClinic); err != nil {
		return Value{}, err
	}
	old, err := r.strArgAt(args[1], "replace", 1)
	if err != nil {
		return Value{}, err
	}
	repl, err := r.strArgAt(args[2], "replace", 2)
	if err != nil {
		return Value{}, err
	}
	n := -1
	if len(args) == 4 {
		if n, err = r.clinicSsize(args[3]); err != nil {
			return Value{}, err
		}
	}
	s := strSelf(r, args)
	if n == 0 || args[1] == args[2] || old == "" && repl == "" || old != "" && !strings.Contains(s, old) {
		return args[0], nil
	}
	if old != "" {
		if k := strings.Count(s, old); len(repl) > len(old) {
			if n >= 0 {
				k = min(k, n)
			}
			if err := r.sizeLimit(int64(len(s)) + int64(k)*int64(len(repl)-len(old))); err != nil {
				return Value{}, err
			}
		}
		return r.newStr(strings.Replace(s, old, repl, n))
	}
	var sb strings.Builder
	k := 0
	for i := 0; ; k++ {
		if n >= 0 && k >= n {
			sb.WriteString(s[i:])
			break
		}
		sb.WriteString(repl)
		if i >= len(s) {
			break
		}
		_, size := decodeRune(s[i:])
		sb.WriteString(s[i : i+size])
		i += size
	}
	return r.newStr(sb.String())
}

func strSplitAt(r *Runtime, args []Value, name string, last bool) (Value, error) {
	if err := strArity(name, args, 0, 2, strArgsTuple); err != nil {
		return Value{}, err
	}
	n := -1
	if len(args) == 3 {
		var err error
		if n, err = r.clinicSsize(args[2]); err != nil {
			return Value{}, err
		}
	}
	s := strSelf(r, args)
	var parts []string
	if len(args) == 1 || args[1].Kind == model.KNone {
		if last {
			parts = rsplit(s, "", isPySpace, n)
		} else {
			parts = splitWhitespace(s, n, isPySpace)
		}
	} else {
		sp, ok := r.strValue(args[1])
		if !ok {
			return Value{}, raise("TypeError", "must be str or None, not %s", r.typeName(args[1]))
		}
		if sp == "" {
			return Value{}, raise("ValueError", "empty separator")
		}
		switch {
		case last:
			parts = rsplit(s, sp, nil, n)
		case n < 0 || n == math.MaxInt:
			parts = strings.Split(s, sp)
		default:
			parts = strings.SplitN(s, sp, n+1)
		}
	}
	return r.strPieces(args[0], s, parts)
}

func strSplitGo(r *Runtime, args []Value) (Value, error)  { return strSplitAt(r, args, "split", false) }
func strRsplitGo(r *Runtime, args []Value) (Value, error) { return strSplitAt(r, args, "rsplit", true) }

func strJoinGo(r *Runtime, args []Value) (Value, error) {
	if err := strArity("join", args, 1, 1, strArgsO); err != nil {
		return Value{}, err
	}
	seq := args[1]
	if seq.Kind != model.KList && seq.Kind != model.KTuple {
		var err error
		if seq, err = r.joinSeq(seq); err != nil {
			return Value{}, err
		}
	}
	xs, err := r.items(seq)
	if err != nil {
		return Value{}, err
	}
	if len(xs) == 1 && xs[0].Kind == value.KindString {
		return xs[0], nil
	}
	parts := make([]string, len(xs))
	for i, x := range xs {
		p, ok := r.strValue(x)
		if !ok {
			return Value{}, raise("TypeError", "sequence item %d: expected str instance, %s found", i, r.typeName(x))
		}
		parts[i] = p
	}
	return r.newStr(strings.Join(parts, strSelf(r, args)))
}
