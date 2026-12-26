package runtime

import (
	"strconv"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/unicodedb"
	"github.com/samyfodil/warp/internal/value"
)

// unicodedata as Modules/unicodedata.c has it, over internal/unicodedb: the module's functions
// answer for the current Unicode version, the same methods of ucd_3_2_0 (a UCD) for 3.2.0, which
// idna and stringprep ask.

// ucdChar is a one-character str argument.
func (r *Runtime) ucdChar(fn string, v Value) (rune, error) {
	if v.Kind == value.KindString {
		if rs := runes(r.m.ReadString(mem.Ref(v.Payload))); len(rs) == 1 {
			return rs[0], nil
		}
	}
	return 0, raise("TypeError", "%s() argument must be a unicode character, not %s", fn, r.typeName(v))
}

// ucdOld is ucd_3_2_0's field i of c (unicodedb.Old's order), ok false where it agrees with today's.
func ucdOld(old bool, c rune, i int) (string, bool) {
	if !old {
		return "", false
	}
	rec, _, ok := unicodedb.Old(c)
	return rec[i], ok
}

type ucdFunc struct {
	name     string
	min, max int
	impl     func(r *Runtime, old bool, args []Value) (Value, error)
}

var ucdMembers []member

func lazyInit112() {
	char := func(name string, f func(r *Runtime, old bool, c rune, args []Value) (Value, error), min, max int) ucdFunc {
		return ucdFunc{name, min, max, func(r *Runtime, old bool, args []Value) (Value, error) {
			c, err := r.ucdChar(name, args[0])
			if err != nil {
				return Value{}, err
			}
			return f(r, old, c, args[1:])
		}}
	}
	strField := func(i int, cur func(rune) string) func(r *Runtime, old bool, c rune, args []Value) (Value, error) {
		return func(r *Runtime, old bool, c rune, args []Value) (Value, error) {
			if s, ok := ucdOld(old, c, i); ok {
				return r.newStr(s)
			}
			return r.newStr(cur(c))
		}
	}
	number := func(i int, msg string, cur func(rune) (Value, bool)) func(r *Runtime, old bool, c rune, args []Value) (Value, error) {
		return func(r *Runtime, old bool, c rune, args []Value) (Value, error) {
			v, ok := cur(c)
			if s, changed := ucdOld(old, c, i); changed {
				switch {
				case s == "" || s == "-1":
					ok = false
				case i == 8:
					f, _ := strconv.ParseFloat(s, 64)
					v, ok = Float(f), true
				default:
					n, _ := strconv.Atoi(s)
					v, ok = Int(int64(n)), true
				}
			}
			if ok {
				return v, nil
			}
			if len(args) > 0 {
				return args[0], nil
			}
			return Value{}, raise("ValueError", "%s", msg)
		}
	}
	fns := []ucdFunc{
		char("category", strField(0, unicodedb.Category), 1, 1),
		char("bidirectional", strField(1, unicodedb.Bidirectional), 1, 1),
		char("east_asian_width", strField(3, unicodedb.EastAsianWidth), 1, 1),
		char("decomposition", strField(5, unicodedb.Decomposition), 1, 1),
		char("combining", func(r *Runtime, old bool, c rune, args []Value) (Value, error) {
			if s, ok := ucdOld(old, c, 2); ok {
				n, _ := strconv.Atoi(s)
				return Int(int64(n)), nil
			}
			return Int(int64(unicodedb.Combining(c))), nil
		}, 1, 1),
		char("mirrored", func(r *Runtime, old bool, c rune, args []Value) (Value, error) {
			if s, ok := ucdOld(old, c, 4); ok {
				return Int(int64(s[0] - '0')), nil
			}
			if unicodedb.Mirrored(c) {
				return Int(1), nil
			}
			return Int(0), nil
		}, 1, 1),
		char("decimal", number(6, "not a decimal", func(c rune) (Value, bool) {
			d, ok := unicodedb.Decimal(c)
			return Int(int64(d)), ok
		}), 1, 2),
		char("digit", number(7, "not a digit", func(c rune) (Value, bool) {
			d, ok := unicodedb.Digit(c)
			return Int(int64(d)), ok
		}), 1, 2),
		char("numeric", number(8, "not a numeric character", func(c rune) (Value, bool) {
			f, ok := unicodedb.Numeric(c)
			return Float(f), ok
		}), 1, 2),
		char("name", func(r *Runtime, old bool, c rune, args []Value) (Value, error) {
			_, unassigned, _ := unicodedb.Old(c)
			if n, ok := unicodedb.Name(c); ok && !(old && unassigned) {
				return r.newStr(n)
			}
			if len(args) > 0 {
				return args[0], nil
			}
			return Value{}, raise("ValueError", "no such name")
		}, 1, 2),
		{"lookup", 1, 1, func(r *Runtime, old bool, args []Value) (Value, error) {
			var name string
			switch {
			case args[0].Kind == value.KindString:
				name = r.m.ReadString(mem.Ref(args[0].Payload))
			case isBytesLike(args[0]):
				name = r.bytesOf(args[0])
			default:
				return Value{}, raise("TypeError", "lookup() argument must be str, not %s", r.typeName(args[0]))
			}
			if len(name) > 256 {
				return Value{}, raise("KeyError", "name too long")
			}
			s, ok := unicodedb.Lookup(name, !old, !old)
			if ok && old {
				if rs := []rune(s); len(rs) == 1 {
					if _, unassigned, _ := unicodedb.Old(rs[0]); unassigned {
						ok = false
					}
				}
			}
			if !ok {
				n, err := r.newStr("undefined character name '" + name + "'")
				if err != nil {
					return Value{}, err
				}
				e, err := r.newExc(typeIDs["KeyError"], []Value{n})
				if err != nil {
					return Value{}, err
				}
				return Value{}, r.excError(e)
			}
			return r.newStr(s)
		}},
		{"normalize", 2, 2, func(r *Runtime, old bool, args []Value) (Value, error) {
			out, err := r.ucdNormalize("normalize", old, args)
			if err != nil {
				return Value{}, err
			}
			if string(out) == r.m.ReadString(mem.Ref(args[1].Payload)) {
				return args[1], nil
			}
			return r.newStr(runesString(out))
		}},
		{"is_normalized", 2, 2, func(r *Runtime, old bool, args []Value) (Value, error) {
			out, err := r.ucdNormalize("is_normalized", old, args)
			if err != nil {
				return Value{}, err
			}
			return Bool(runesString(out) == r.m.ReadString(mem.Ref(args[1].Payload))), nil
		}},
	}
	for _, f := range fns {
		modFn("unicodedata", f.name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(f.name, args, f.min, f.max); err != nil {
				return Value{}, err
			}
			return f.impl(r, false, args)
		})
		ucdMembers = append(ucdMembers, member{f.name, methodFn(f.name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(f.name, args[1:], f.min, f.max); err != nil {
				return Value{}, err
			}
			return f.impl(r, true, args[1:])
		})})
	}
	ucdNew := methodFn("__new__", func(r *Runtime, args []Value) (Value, error) {
		return Value{}, raise("TypeError", "cannot create 'unicodedata.UCD' instances")
	})
	spec("unicodedata").consts = func(r *Runtime) ([]moduleConst, error) {
		cls, err := r.goClass("unicodedata", "UCD", typeValue(tyObject), append(ucdMembers, member{"__new__", ucdNew}))
		if err != nil {
			return nil, err
		}
		old, err := r.newObject(cls)
		if err != nil {
			return nil, err
		}
		ver32, err := r.newStr("3.2.0")
		if err != nil {
			return nil, err
		}
		if err := r.setAttr(old, "unidata_version", ver32); err != nil {
			return nil, err
		}
		ver, err := r.newStr(unicodedb.Version)
		if err != nil {
			return nil, err
		}
		capi, err := r.newCapsule("unicodedata._ucnhash_CAPI")
		if err != nil {
			return nil, err
		}
		return []moduleConst{{"unidata_version", ver}, {"UCD", cls}, {"ucd_3_2_0", old}, {"_ucnhash_CAPI", capi}}, nil
	}
}

// ucdNormalize is normalize(form, unistr)'s normal form of unistr.
func (r *Runtime) ucdNormalize(fn string, old bool, args []Value) ([]rune, error) {
	texts := make([]string, len(args))
	for i, a := range args {
		t, ok := r.strValue(a)
		if !ok {
			return nil, raise("TypeError", "%s() argument %d must be str, not %s", fn, i+1, r.typeName(a))
		}
		texts[i] = t
	}
	form, s := texts[0], runes(texts[1])
	var out []rune
	var ok bool
	if old {
		out, ok = unicodedb.NormalizeOld(form, s)
	} else {
		out, ok = unicodedb.Normalize(form, s)
	}
	if !ok {
		return nil, raise("ValueError", "invalid normalization form")
	}
	return out, nil
}

// runesString is code points as a str's text, lone surrogates in the 3-byte form.
func runesString(rs []rune) string {
	var b []byte
	for _, c := range rs {
		b = appendRune(b, c)
	}
	return string(b)
}

func init() { lazyInits = append(lazyInits, lazyInit112) }
