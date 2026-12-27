package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// str.maketrans and str.translate: docs/56 §7.19 (the string module is frozen Python).

func lazyInit90() {
	defType(tyStr, "maketrans", func(r *Runtime, args []Value) (Value, error) { return r.strMaketrans(args) })
	def("translate", value.KindString, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("translate", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		return r.strTranslate(r.m.ReadString(mem.Ref(args[0].Payload)), args[1])
	})
}

// strMaketrans is str.maketrans: a dict from code points to code points, strings or None.
func (r *Runtime) strMaketrans(args []Value) (Value, error) {
	if err := arity("maketrans", args, 1, 3); err != nil {
		return Value{}, err
	}
	d, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	ref := mem.Ref(d.Payload)
	if len(args) == 1 {
		if args[0].Kind != model.KDict {
			return Value{}, raise("TypeError", "if you give only one argument to maketrans it must be a dict")
		}
		keys, vals := r.dictRecords(mem.Ref(args[0].Payload))
		for i, k := range keys {
			switch {
			case k.Kind == value.KindString:
				rs := runes(r.m.ReadString(mem.Ref(k.Payload)))
				if len(rs) != 1 {
					return Value{}, raise("ValueError", "string keys in translate table must be of length 1")
				}
				k = Int(int64(rs[0]))
			case !isIntLike(k):
				return Value{}, raise("TypeError", "keys in translate table must be strings or integers")
			}
			if err := r.dictSet(ref, k, vals[i]); err != nil {
				return Value{}, err
			}
		}
		return d, nil
	}
	from, err := r.strArg(args[0], "maketrans")
	if err != nil {
		return Value{}, err
	}
	to, err := r.strArg(args[1], "maketrans")
	if err != nil {
		return Value{}, err
	}
	fr, tr := runes(from), runes(to)
	if len(fr) != len(tr) {
		return Value{}, raise("ValueError", "the first two maketrans arguments must have equal length")
	}
	for i := range fr {
		if err := r.dictSet(ref, Int(int64(fr[i])), Int(int64(tr[i]))); err != nil {
			return Value{}, err
		}
	}
	if len(args) == 3 {
		drop, err := r.strArg(args[2], "maketrans")
		if err != nil {
			return Value{}, err
		}
		for _, c := range drop {
			if err := r.dictSet(ref, Int(int64(c)), None); err != nil {
				return Value{}, err
			}
		}
	}
	return d, nil
}

// strTranslate is str.translate: each code point looked up in table, kept on a LookupError.
func (r *Runtime) strTranslate(s string, table Value) (Value, error) {
	var sb strings.Builder
	for _, c := range runes(s) {
		v, err := r.getItem(table, Int(int64(c)))
		if err != nil {
			if pe, ok := err.(*PyError); ok && (pe.Type == "LookupError" || pe.Type == "KeyError" || pe.Type == "IndexError") {
				writeRune(&sb, c)
				continue
			}
			return Value{}, err
		}
		switch {
		case v.Kind == model.KNone:
		case r.unwrap(v).Kind == value.KindString:
			s, _ := r.strValue(v)
			sb.WriteString(s)
		case isIntLike(v) && v.Kind != value.KindBigInt && int64(v.Payload) >= 0 && int64(v.Payload) <= 0x10FFFF:
			writeRune(&sb, rune(v.Payload))
		case isIntLike(v):
			return Value{}, raise("ValueError", "character mapping must be in range(0x110000)")
		default:
			return Value{}, raise("TypeError", "character mapping must return integer, None or str")
		}
	}
	return r.newStr(sb.String())
}

func init() { lazyInits = append(lazyInits, lazyInit90) }
