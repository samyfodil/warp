package runtime

import (
	"math/big"
	"slices"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Builtins that take keyword arguments (docs/56 §7.5). Each is one implementation reached both
// positionally (fn) and with keywords (kw), the keywords checked against its parameter names.

type kwImpl func(r *Runtime, args []Value, kw map[string]Value) (Value, error)

// defKw replaces builtin name of owner (0 for a function) with impl, accepting the keywords named
// (any keyword when names is nil).
// A rejected keyword's message names the function as CPython does (sorted reports itself as sort).
func defKw(owner uint64, name string, names []string, impl kwImpl) {
	shown := name
	if name == "sorted" {
		shown = "sort"
	}
	id, ok := globalBuiltins[name]
	if owner != 0 {
		id, ok = methods[methodKey{owner, name}]
	}
	if !ok {
		panic("defKw: no builtin " + name)
	}
	setKw(id, shown, names, impl)
}

// setTypeKw gives builtin type typeID's method name (from defType) impl, accepting the keywords named.
func setTypeKw(typeID int, name string, names []string, impl kwImpl) {
	setKw(typeMethods[typeKey{typeID, name}], name, names, impl)
}

func setKw(id int, shown string, names []string, impl kwImpl) {
	builtins[id].fn = func(r *Runtime, args []Value) (Value, error) { return impl(r, args, nil) }
	builtins[id].kw = func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		kw := r.takeKwMap()
		for i, k := range kwn {
			if names != nil && !slices.Contains(names, k) {
				r.putKwMap(kw)
				return Value{}, raise("TypeError", "'%s' is an invalid keyword argument for %s()", k, shown)
			}
			kw[k] = kwv[i]
		}
		v, err := impl(r, args, kw)
		r.putKwMap(kw)
		return v, err
	}
}

// kwMapKeep is the most keywords a map putKwMap keeps may have held: a map never shrinks, and a
// call with many keywords (format(**table)) would leave its buckets behind for good.
const kwMapKeep = 8

// takeKwMap is an empty keyword map for one call of a keyword builtin; putKwMap gives it back when
// the call is done, so that the next call, nested ones included, reuses it.
func (r *Runtime) takeKwMap() map[string]Value {
	if n := len(r.kwMaps); n > 0 {
		m := r.kwMaps[n-1]
		r.kwMaps = r.kwMaps[:n-1]
		return m
	}
	return make(map[string]Value, 4)
}

func (r *Runtime) putKwMap(m map[string]Value) {
	if len(m) > kwMapKeep {
		return
	}
	clear(m)
	r.kwMaps = append(r.kwMaps, m)
}

func keywordBuiltins() {
	str := builtins[globalBuiltins["str"]].fn
	defKw(0, "str", []string{"object", "encoding", "errors"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("str", args, 0, 3); err != nil {
			return Value{}, err
		}
		obj := kwOr(kw, args, 0, "object", Value{})
		encv, errv := kwOr(kw, args, 1, "encoding", Value{}), kwOr(kw, args, 2, "errors", Value{})
		if encv.Kind == 0 && errv.Kind == 0 {
			if obj.Kind == 0 {
				return str(r, nil)
			}
			return str(r, []Value{obj})
		}
		enc, errs := "utf-8", "strict"
		for i, v := range []Value{encv, errv} {
			if v.Kind == 0 {
				continue
			}
			s, ok := r.strValue(v)
			if !ok {
				return Value{}, raise("TypeError", "str() argument '%s' must be str, not %s", []string{"encoding", "errors"}[i], r.typeName(v))
			}
			*[]*string{&enc, &errs}[i] = s
		}
		if obj.Kind == 0 {
			return r.newStr("")
		}
		if obj.Kind == value.KindString {
			return Value{}, raise("TypeError", "decoding str is not supported")
		}
		data, err := r.bytesArg(obj)
		if err != nil {
			return Value{}, raise("TypeError", "decoding to str: need a bytes-like object, %s found", r.typeName(obj))
		}
		return r.decodeFrom(data, enc, errs)
	})
	splitlines := builtins[methods[methodKey{value.KindString, "splitlines"}]].fn
	defKw(value.KindString, "splitlines", []string{"keepends"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if v, ok := kw["keepends"]; ok {
			if len(args) > 1 {
				return Value{}, raise("TypeError", "argument for splitlines() given by name ('keepends') and position (1)")
			}
			args = append(args, v)
		}
		return splitlines(r, args)
	})
	defKw(value.KindString, "format", nil, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		return r.strFormat(r.m.ReadString(mem.Ref(args[0].Payload)), args[1:], kw, Value{})
	})
	defKw(0, "property", []string{"fget", "fset", "fdel", "doc"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("property", args, 0, 4); err != nil {
			return Value{}, err
		}
		fs := [3]Value{None, None, None}
		for i := range min(len(args), 3) {
			fs[i] = args[i]
		}
		for i, k := range []string{"fget", "fset", "fdel"} {
			if v, ok := kw[k]; ok {
				fs[i] = v
			}
		}
		doc := kwOr(kw, args, 3, "doc", None)
		return r.newProperty(fs[0], fs[1], fs[2], doc)
	})
	sortKw := func(id int, argsErr func(n int) error, kernel func(r *Runtime, args []Value) (Value, error)) {
		builtins[id].kw = func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			key, reverse := None, false
			for i, k := range kwn {
				switch k {
				case "key":
					if kwv[i].Kind != model.KUnbound {
						key = kwv[i]
					}
				case "reverse":
					rev, err := r.truth(kwv[i])
					if err != nil {
						return Value{}, err
					}
					reverse = rev
				default:
					return Value{}, raise("TypeError", "'%s' is an invalid keyword argument for sort()", k)
				}
			}
			if err := argsErr(len(args)); err != nil {
				return Value{}, err
			}
			return kernel(r, []Value{args[0], key, Bool(reverse)})
		}
	}
	sortKw(globalBuiltins["sorted"], func(n int) error {
		if n != 1 {
			return raise("TypeError", "sorted expected 1 argument, got %d", n)
		}
		return nil
	}, sortedKwFn)
	sortKw(methods[methodKey{model.KList, "sort"}], func(n int) error {
		if n != 1 {
			return raise("TypeError", "sort() takes no positional arguments")
		}
		return nil
	}, listSortKwFn)
	for _, mm := range []struct {
		name string
		want bytecode.Op
	}{{"min", bytecode.OpPyLt}, {"max", bytecode.OpPyGt}} {
		defKw(0, mm.name, []string{"key", "default"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
			return r.minMax(mm.name, mm.want, args, kw)
		})
	}
	builtins[globalBuiltins["min"]].fn = minFn
	builtins[globalBuiltins["max"]].fn = maxFn
	builtins[globalBuiltins["enumerate"]].kw = func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		return r.enumerateCall(args, kwn, kwv)
	}
	defKw(0, "int", []string{"base"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if b, ok := kw["base"]; ok {
			args = append(args, b)
		}
		if err := arity("int", args, 0, 2); err != nil {
			return Value{}, err
		}
		switch len(args) {
		case 0:
			return Int(0), nil
		case 1:
			return r.toInt(args[0])
		}
		return r.intBase(args[0], args[1])
	})
	// dict(**kw) keeps the keywords in call order, as Python's dict does.
	dictKw := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if err := arity("dict", args, 0, 1); err != nil {
			return Value{}, err
		}
		d, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		if len(args) == 1 {
			if err := r.update(mem.Ref(d.Payload), args[0]); err != nil {
				return Value{}, err
			}
		}
		for i, k := range kwn {
			if err := r.dictSetStr(mem.Ref(d.Payload), k, kwv[i]); err != nil {
				return Value{}, err
			}
		}
		return d, nil
	}
	builtins[globalBuiltins["dict"]].fn = func(r *Runtime, args []Value) (Value, error) { return dictKw(r, args, nil, nil) }
	builtins[globalBuiltins["dict"]].kw = dictKw
	for _, m := range []struct {
		name string
		fn   func(r *Runtime, args []Value) (Value, error)
	}{{"split", strSplitFn}, {"rsplit", strRsplitFn}} {
		defKw(value.KindString, m.name, []string{"sep", "maxsplit"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
			if len(kw) == 0 {
				return m.fn(r, args)
			}
			if err := arity(m.name, args[1:], 0, 2); err != nil {
				return Value{}, err
			}
			sep, maxsplit := None, Int(-1)
			if len(args) > 1 {
				sep = args[1]
			}
			if len(args) > 2 {
				maxsplit = args[2]
			}
			if v, ok := kw["sep"]; ok {
				sep = v
			}
			if v, ok := kw["maxsplit"]; ok {
				maxsplit = v
			}
			return m.fn(r, []Value{args[0], sep, maxsplit})
		})
	}
}

// strPieces is the list of the parts of str self (s), a part that is all of s self itself, as
// CPython's stringlib answers one.
func (r *Runtime) strPieces(self Value, s string, parts []string) (Value, error) {
	out := make([]Value, len(parts))
	for i, p := range parts {
		if len(p) == len(s) {
			out[i] = self
			continue
		}
		var err error
		if out[i], err = r.newStr(p); err != nil {
			return Value{}, err
		}
	}
	return r.newList(out)
}

// splitWhitespace is split() with no separator: runs of space, at most max splits (all when
// negative), the remainder keeping its inner and trailing whitespace.
func splitWhitespace(s string, max int, space func(rune) bool) []string {
	var out []string
	for {
		s = strings.TrimLeftFunc(s, space)
		if s == "" {
			return out
		}
		if max >= 0 && len(out) == max {
			return append(out, s)
		}
		i := strings.IndexFunc(s, space)
		if i < 0 {
			return append(out, s)
		}
		out = append(out, s[:i])
		s = s[i:]
	}
}

// sortKeys is each item's key: key(item), or the item itself when key is absent or None.
func (r *Runtime) sortKeys(xs []Value, key Value) ([]Value, error) {
	if key.Kind == model.KUnbound || key.Kind == model.KNone {
		return xs, nil
	}
	keys := make([]Value, len(xs))
	for i, x := range xs {
		k, err := r.call(key, []Value{x})
		if err != nil {
			return nil, err
		}
		r.hold(k)
		keys[i] = k
	}
	return keys, nil
}

// intBase is int(s, base): a str in base 2-36, or base 0 reading a 0x/0o/0b prefix.
func (r *Runtime) intBase(v, base Value) (Value, error) {
	base, err := r.indexValue(base)
	if err != nil {
		return Value{}, err
	}
	b64, fits := r.int64Of(base)
	if !fits || b64 != 0 && (b64 < 2 || b64 > 36) {
		return Value{}, raise("ValueError", "int() base must be >= 2 and <= 36, or 0")
	}
	b := int(b64)
	var s string
	switch u := r.unwrap(v); u.Kind {
	case value.KindString:
		s = strings.TrimSpace(numericText(r.m.ReadString(mem.Ref(u.Payload))))
	case model.KBytes, model.KByteArray:
		s = strings.Trim(r.bytesOf(u), " \t\n\r\v\f")
	default:
		return Value{}, raise("TypeError", "int() can't convert non-string with explicit base")
	}
	body, neg := s, false
	if strings.HasPrefix(body, "-") || strings.HasPrefix(body, "+") {
		neg, body = body[0] == '-', body[1:]
	}
	lower := strings.ToLower(body)
	for _, p := range []struct {
		prefix string
		base   int
	}{{"0x", 16}, {"0o", 8}, {"0b", 2}} {
		if strings.HasPrefix(lower, p.prefix) && (b == 0 || b == p.base) {
			b, body = p.base, strings.TrimPrefix(body[2:], "_")
		}
	}
	if b == 0 {
		b = 10
		if len(body) > 1 && body[0] == '0' && strings.Trim(body, "0_") != "" {
			body = "!"
		}
	}
	digits, ok := intDigits(body, b)
	if !ok {
		return Value{}, raise("ValueError", "invalid literal for int() with base %d: %.200s", b64, r.repr(v))
	}
	if b&(b-1) != 0 {
		if err := r.checkStrDigits(digits); err != nil {
			return Value{}, err
		}
	}
	n, _ := new(big.Int).SetString(strings.ReplaceAll(body, "_", ""), b)
	if neg {
		n.Neg(n)
	}
	return r.newBig(n)
}
