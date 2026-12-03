package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// match's destructuring is docs/56 §7.14: each returns what the patterns read, or None.

// The ways compiler_pattern_sequence reads a matched sequence (OpPyMatchSeq's C>>14).
const (
	seqUnpack    = iota // UNPACK_SEQUENCE: no star, iterated for exactly before items
	seqUnpackEx         // UNPACK_EX: a starred name, the middle gathered into a list
	seqSubscr           // a wildcard star: only the items read, subscripted
	seqWildcards        // only wildcards: no item read; after is 1 when there is a star
)

// matchSeq is a sequence pattern's view of subj (MATCH_SEQUENCE, GET_LEN, then what mode reads):
// the items the patterns read at their positions, a wildcard star's position holding None.
func (r *Runtime) matchSeq(subj Value, before, after, mode int) (Value, error) {
	if !r.isMatchSequence(subj) {
		return None, nil
	}
	star := mode == seqUnpackEx || mode == seqSubscr || mode == seqWildcards && after == 1
	if mode == seqWildcards && star && before == 0 {
		// [*_]: no length to check.
		return r.newList(nil)
	}
	n, err := r.length(subj)
	if err != nil {
		return Value{}, err
	}
	if mode == seqWildcards {
		after = 0
	}
	if !star && n != before || star && n < before+after {
		return None, nil
	}
	switch mode {
	case seqWildcards:
		return r.newList(nil)
	case seqUnpack:
		xs, err := r.unpackExact(subj, before)
		if err != nil {
			return Value{}, err
		}
		return r.newList(xs)
	case seqUnpackEx:
		xs, err := r.unpackEx(subj, before, after)
		if err != nil {
			return Value{}, err
		}
		return r.newList(xs)
	}
	out := make([]Value, 0, before+after+1)
	at := func(i int) error {
		v, err := r.getItem(subj, Int(int64(i)))
		if err != nil {
			return err
		}
		out = append(out, r.held(v))
		return nil
	}
	for i := 0; i < before; i++ {
		if err := at(i); err != nil {
			return Value{}, err
		}
	}
	out = append(out, None)
	for i := n - after; i < n; i++ {
		if err := at(i); err != nil {
			return Value{}, err
		}
	}
	return r.newList(out)
}

// unpackExact is UNPACK_SEQUENCE's read of src: exactly n items, an exact list or tuple directly,
// anything else iterated no further than one item past n.
func (r *Runtime) unpackExact(src Value, n int) ([]Value, error) {
	var xs []Value
	if src.Kind == model.KList || src.Kind == model.KTuple {
		var err error
		if xs, err = r.items(src); err != nil {
			return nil, err
		}
		if len(xs) > n {
			return nil, raise("ValueError", "too many values to unpack (expected %d)", n)
		}
	} else {
		it, err := r.unpackIter(src)
		if err != nil {
			return nil, err
		}
		for {
			v, ok, err := r.next(it)
			if err != nil {
				return nil, err
			}
			if !ok {
				break
			}
			if len(xs) == n {
				return nil, raise("ValueError", "too many values to unpack (expected %d)", n)
			}
			xs = append(xs, r.held(v))
		}
	}
	if len(xs) < n {
		return nil, raise("ValueError", "not enough values to unpack (expected %d, got %d)", n, len(xs))
	}
	return xs, nil
}

// unpackEx is UNPACK_EX's read of src: every item, the ones between the first before and the last
// after gathered into a list in their place.
func (r *Runtime) unpackEx(src Value, before, after int) ([]Value, error) {
	it, err := r.unpackIter(src)
	if err != nil {
		return nil, err
	}
	xs, err := r.items(it)
	if err != nil {
		return nil, err
	}
	if len(xs) < before+after {
		return nil, raise("ValueError", "not enough values to unpack (expected at least %d, got %d)", before+after, len(xs))
	}
	mid, err := r.newList(append([]Value(nil), xs[before:len(xs)-after]...))
	if err != nil {
		return nil, err
	}
	r.hold(mid)
	return append(append(append([]Value(nil), xs[:before]...), mid), xs[len(xs)-after:]...), nil
}

// unpackIter is iter(src) for unpacking, whose TypeError names what could not be unpacked.
func (r *Runtime) unpackIter(src Value) (Value, error) {
	it, err := r.getIter(src)
	if err != nil {
		if pe, ok := err.(*PyError); ok && pe.Type == "TypeError" {
			return Value{}, raise("TypeError", "cannot unpack non-iterable %s object", r.typeName(src))
		}
		return Value{}, err
	}
	return r.held(it), nil
}

// isMatchSequence is MATCH_SEQUENCE's test: Py_TPFLAGS_SEQUENCE, which the builtin sequences but
// str, bytes and bytearray have, and the classes collections.abc.Sequence counts by derivation or
// registration (_abc).
func (r *Runtime) isMatchSequence(subj Value) bool {
	return r.typeFlags(r.classOf(subj))&tpSequence != 0
}

// matchMap is a mapping pattern's view of subj (MATCH_MAPPING, then MATCH_KEYS): the values of keys,
// through subj.get(key, dummy) but for a dict, and the remaining items as a dict when rest.
func (r *Runtime) matchMap(subj, keys Value, rest bool) (Value, error) {
	if r.typeFlags(r.classOf(subj))&tpMapping == 0 {
		return None, nil
	}
	ks, err := r.items(keys)
	if err != nil {
		return Value{}, err
	}
	exact := subj.Kind == model.KDict
	var get, dummy Value
	if !exact && len(ks) > 0 {
		if get, err = r.getAttr(subj, "get"); err != nil {
			return Value{}, err
		}
		if dummy, err = r.call(typeValue(tyObject), nil); err != nil {
			return Value{}, err
		}
		r.hold(get, dummy)
	}
	vals := make([]Value, 0, len(ks)+1)
	for i, k := range ks {
		// match_keys: a key equal to an earlier one is the pattern's error.
		for _, prev := range ks[:i] {
			if eq, err := r.equal(prev, k); err != nil {
				return Value{}, err
			} else if eq {
				return Value{}, raise("ValueError", "mapping pattern checks duplicate key (%s)", r.repr(k))
			}
		}
		var v Value
		if exact {
			var ok bool
			if v, ok, err = r.dictGet(mem.Ref(subj.Payload), k); err != nil || !ok {
				return None, err
			}
		} else {
			if v, err = r.call(get, []Value{k, dummy}); err != nil {
				return Value{}, err
			}
			if v == dummy {
				return None, nil
			}
		}
		r.hold(v)
		vals = append(vals, v)
	}
	if rest {
		// dict(subj) less the keys matched.
		rd, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		r.hold(rd)
		if err := r.update(mem.Ref(rd.Payload), subj); err != nil {
			return Value{}, err
		}
		for _, k := range ks {
			if ok, err := r.dictDelete(mem.Ref(rd.Payload), k); err != nil {
				return Value{}, err
			} else if !ok {
				return Value{}, r.keyError(k)
			}
		}
		vals = append(vals, rd)
	}
	return r.newTuple(vals)
}

// selfMatching are the builtin types whose one positional sub-pattern matches the subject itself
// (_Py_TPFLAGS_MATCH_SELF), which their subclasses inherit.
var selfMatching = map[int]bool{tyBool: true, tyBytearray: true, tyBytes: true, tyDict: true, tyFloat: true,
	tyFrozenset: true, tyInt: true, tyList: true, tySet: true, tyStr: true, tyTuple: true}

// matchesSelf reports whether cls has _Py_TPFLAGS_MATCH_SELF.
func (r *Runtime) matchesSelf(cls Value) bool {
	for _, c := range r.linearization(cls) {
		if c.Kind == model.KType && selfMatching[int(c.Payload)] {
			return true
		}
	}
	return false
}

// matchClass is match_class: a class pattern's view of subj, npos positional attributes through
// __match_args__ (or the subject itself), then the named ones; None when it does not match.
func (r *Runtime) matchClass(subj, cls Value, npos int, names Value) (Value, error) {
	if !isClass(cls) {
		return Value{}, raise("TypeError", "called match pattern must be a class")
	}
	if ok, err := r.isinstance(subj, cls); err != nil || !ok {
		return None, err
	}
	seen := map[string]bool{}
	attr := func(name string) (Value, bool, error) {
		if seen[name] {
			return Value{}, false, raise("TypeError", "%s() got multiple sub-patterns for attribute %s", r.className(cls), strRepr(name))
		}
		seen[name] = true
		v, err := r.getAttr(subj, name)
		if err != nil {
			if r.errIs(err, "AttributeError") {
				return Value{}, false, nil
			}
			return Value{}, false, err
		}
		return v, true, nil
	}
	var vals []Value
	if npos > 0 {
		var args []Value
		self := false
		ma, err := r.getAttr(cls, "__match_args__")
		switch {
		case err == nil:
			if ma.Kind != model.KTuple {
				return Value{}, raise("TypeError", "%s.__match_args__ must be a tuple (got %s)", r.className(cls), r.typeName(ma))
			}
			if args, err = r.items(ma); err != nil {
				return Value{}, err
			}
		case r.errIs(err, "AttributeError"):
			self = r.matchesSelf(cls)
		default:
			return Value{}, err
		}
		allowed := len(args)
		if self {
			allowed = 1
		}
		if allowed < npos {
			return Value{}, raise("TypeError", "%s() accepts %d positional sub-pattern%s (%d given)", r.className(cls), allowed, plural(allowed), npos)
		}
		if self {
			vals = append(vals, subj)
		} else {
			for _, a := range args[:npos] {
				if a.Kind != value.KindString {
					return Value{}, raise("TypeError", "__match_args__ elements must be strings (got %s)", r.typeName(a))
				}
				v, ok, err := attr(r.m.ReadString(mem.Ref(a.Payload)))
				if err != nil || !ok {
					return None, err
				}
				vals = append(vals, v)
			}
		}
	}
	ns, err := r.items(names)
	if err != nil {
		return Value{}, err
	}
	for _, n := range ns {
		v, ok, err := attr(r.m.ReadString(mem.Ref(n.Payload)))
		if err != nil || !ok {
			return None, err
		}
		vals = append(vals, v)
	}
	return r.newTuple(vals)
}
