package runtime

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The iterator types' pickling protocol (docs/56 §7.60): __reduce__, __setstate__ and
// __length_hint__, as Objects/listobject.c, tupleobject.c, unicodeobject.c, bytesobject.c,
// rangeobject.c, dictobject.c, setobject.c, iterobject.c and enumobject.c give them. An iterator
// that has run out stays out (CPython drops its sequence): its position is iterDone.

const iterDone = -1

func iterPickleMethods() {
	reduce := func(names ...string) {
		for _, n := range names {
			defType(typeIDs[n], "__reduce__", func(r *Runtime, args []Value) (Value, error) {
				if err := arity("__reduce__", args, 1, 1); err != nil {
					return Value{}, err
				}
				return r.iterReduce(args[0])
			})
		}
	}
	setstate := func(names ...string) {
		for _, n := range names {
			defType(typeIDs[n], "__setstate__", func(r *Runtime, args []Value) (Value, error) {
				if err := arity("__setstate__", args, 2, 2); err != nil {
					return Value{}, err
				}
				return None, r.iterSetState(args[0], args[1])
			})
		}
	}
	hint := func(names ...string) {
		for _, n := range names {
			defType(typeIDs[n], "__length_hint__", func(r *Runtime, args []Value) (Value, error) {
				if err := arity("__length_hint__", args, 1, 1); err != nil {
					return Value{}, err
				}
				return r.iterLengthHint(args[0])
			})
		}
	}
	indexed := []string{"list_iterator", "list_reverseiterator", "tuple_iterator", "str_iterator", "str_ascii_iterator",
		"bytes_iterator", "bytearray_iterator", "range_iterator", "longrange_iterator", "iterator", "reversed"}
	copied := []string{"dict_keyiterator", "dict_valueiterator", "dict_itemiterator", "dict_reversekeyiterator",
		"dict_reversevalueiterator", "dict_reverseitemiterator", "set_iterator"}
	reduce(indexed...)
	reduce(copied...)
	reduce("callable_iterator", "enumerate", "map", "filter", "zip")
	setstate(indexed...)
	setstate("zip")
	hint(indexed...)
	hint(copied...)
}

func (r *Runtime) builtinRef(name string) Value {
	return Value{Kind: model.KBuiltin, Payload: uint64(globalBuiltins[name])}
}

// iterReduce is an iterator's __reduce__.
func (r *Runtime) iterReduce(it Value) (Value, error) {
	ref := mem.Ref(it.Payload)
	iter := r.builtinRef("iter")
	switch r.variant(ref) {
	case model.RecEnumerate:
		return r.reduceTuple(typeValue(tyEnumerate), []Value{r.field(ref, 0), r.field(ref, 1)})
	case model.RecMap:
		return r.reduceTuple(typeValue(tyMap), r.fields(ref))
	case model.RecFilter:
		return r.reduceTuple(typeValue(tyFilter), r.fields(ref))
	case model.RecZip:
		args := []Value{typeValue(tyZip)}
		its, err := r.newTuple(r.fields(ref)[1:])
		if err != nil {
			return Value{}, err
		}
		args = append(args, its)
		if r.intField(ref, 0) != 0 {
			args = append(args, Bool(true))
		}
		return r.newTuple(args)
	case model.RecTool:
		if fn := r.ts(ref, 0); fn.Kind != model.KNone {
			return r.reduceTuple(iter, []Value{fn, r.ts(ref, 1)})
		}
		return r.reduceEmpty(iter, typeValue(tyTuple))
	}
	seq, pos := r.field(ref, 0), int(r.intField(ref, 1))
	name := r.iterName(ref)
	switch name {
	case "range_iterator", "longrange_iterator":
		rng, err := r.remainingRange(ref)
		if err != nil {
			return Value{}, err
		}
		return r.reduceTupleState(iter, []Value{rng}, None)
	case "dict_keyiterator", "dict_valueiterator", "dict_itemiterator", "dict_reversekeyiterator",
		"dict_reversevalueiterator", "dict_reverseitemiterator", "set_iterator":
		rest, err := r.remainingItems(ref)
		if err != nil {
			return Value{}, err
		}
		return r.reduceTuple(iter, []Value{rest})
	}
	reversed := r.variant(ref) == model.RecRevIter
	head := iter
	if reversed {
		head = typeValue(tyReversed)
	}
	if pos == iterDone {
		switch name {
		case "list_iterator", "list_reverseiterator":
			return r.reduceEmpty(iter, typeValue(tyList))
		case "str_iterator", "str_ascii_iterator":
			return r.reduceEmpty(iter, typeValue(tyStr))
		}
		return r.reduceEmpty(head, typeValue(tyTuple))
	}
	index := pos
	switch {
	case reversed:
		index = pos - 1
	case seq.Kind == value.KindString:
		index = runeCount(r.m.ReadString(mem.Ref(seq.Payload))[:pos])
	}
	if o := r.iterOwner(ref); !reversed && o >= 0 {
		seq = r.field(ref, o) // the instance itself, as CPython's iterator holds it
	}
	return r.reduceTupleState(head, []Value{seq}, Int(int64(index)))
}

// reduceTuple is (head, tuple(args)).
func (r *Runtime) reduceTuple(head Value, args []Value) (Value, error) {
	a, err := r.newTuple(args)
	if err != nil {
		return Value{}, err
	}
	return r.newTuple([]Value{head, a})
}

func (r *Runtime) reduceTupleState(head Value, args []Value, state Value) (Value, error) {
	a, err := r.newTuple(args)
	if err != nil {
		return Value{}, err
	}
	return r.newTuple([]Value{head, a, state})
}

// reduceEmpty is (head, (t(),)): the reduction of an iterator that has run out.
func (r *Runtime) reduceEmpty(head, t Value) (Value, error) {
	e, err := r.call(t, nil)
	if err != nil {
		return Value{}, err
	}
	return r.reduceTuple(head, []Value{e})
}

func (r *Runtime) fields(ref mem.Ref) []Value {
	out := make([]Value, r.nfields(ref))
	for i := range out {
		out[i] = r.field(ref, i)
	}
	return out
}

// remainingRange is a range iterator's items yet to come, as a range.
func (r *Runtime) remainingRange(ref mem.Ref) (Value, error) {
	seq, pos := r.field(ref, 0), int64(r.intField(ref, 1))
	sref := mem.Ref(seq.Payload)
	start, stop, step := r.field(sref, 0), r.field(sref, 1), r.field(sref, 2)
	if r.variant(ref) == model.RecRevIter {
		// pos items remain: start+(pos-1)*step down to start.
		last, err := r.rangePoint(start, step, pos-1)
		if err != nil {
			return Value{}, err
		}
		end, err := r.binary(bytecode.OpPySub, start, step)
		if err != nil {
			return Value{}, err
		}
		neg, err := r.neg(step)
		if err != nil {
			return Value{}, err
		}
		return r.call(typeValue(tyRange), []Value{last, end, neg})
	}
	n, err := r.rangeLenV(start, stop, step)
	if err != nil {
		return Value{}, err
	}
	end, err := r.rangePointV(start, step, n)
	if err != nil {
		return Value{}, err
	}
	first := end
	if pos != iterDone {
		if less, err := r.compare(bytecode.OpPyLt, Int(pos), n); err != nil {
			return Value{}, err
		} else if less {
			if first, err = r.rangePoint(start, step, pos); err != nil {
				return Value{}, err
			}
		}
	}
	return r.call(typeValue(tyRange), []Value{first, end, step})
}

// rangeLenV is len(range(start, stop, step)) over unbounded ints.
func (r *Runtime) rangeLenV(start, stop, step Value) (Value, error) {
	lo, hi, st := start, stop, step
	if neg, err := r.compare(bytecode.OpPyLt, step, Int(0)); err != nil {
		return Value{}, err
	} else if neg {
		lo, hi = stop, start
		var err error
		if st, err = r.neg(step); err != nil {
			return Value{}, err
		}
	}
	if more, err := r.compare(bytecode.OpPyLt, lo, hi); err != nil || !more {
		return Int(0), err
	}
	d, err := r.binary(bytecode.OpPySub, hi, lo)
	if err != nil {
		return Value{}, err
	}
	if d, err = r.binary(bytecode.OpPyAdd, d, st); err != nil {
		return Value{}, err
	}
	if d, err = r.binary(bytecode.OpPySub, d, Int(1)); err != nil {
		return Value{}, err
	}
	return r.binary(bytecode.OpPyFloorDiv, d, st)
}

// rangePoint is start + i*step.
func (r *Runtime) rangePoint(start, step Value, i int64) (Value, error) {
	return r.rangePointV(start, step, Int(i))
}

func (r *Runtime) rangePointV(start, step, i Value) (Value, error) {
	off, err := r.binary(bytecode.OpPyMul, i, step)
	if err != nil {
		return Value{}, err
	}
	return r.binary(bytecode.OpPyAdd, start, off)
}

// remainingItems drains a copy of a dict or set iterator into a list, leaving it where it was.
func (r *Runtime) remainingItems(ref mem.Ref) (Value, error) {
	pos := r.intField(ref, 1)
	var out []Value
	if pos != iterDone {
		cref, err := r.newRecord(r.variant(ref), r.fields(ref)...)
		if err != nil {
			return Value{}, err
		}
		cp := r.held(Value{Kind: model.KIter, Payload: uint64(cref)})
		for {
			v, ok, err := r.next(cp)
			if err != nil {
				return Value{}, err
			}
			if !ok {
				break
			}
			out = append(out, v)
			r.hold(v)
		}
	}
	return r.newList(out)
}

// iterSetState is __setstate__(index): the position, clamped to the sequence as CPython clamps it;
// zip's is its strict flag.
func (r *Runtime) iterSetState(it, state Value) error {
	ref := mem.Ref(it.Payload)
	if r.variant(ref) == model.RecZip {
		t, err := r.truth(state)
		if err != nil {
			return err
		}
		r.setIntField(ref, 0, int64(b2i(t)))
		return nil
	}
	// PyLong_AsSsize_t: an int, its subclasses' included, and no __index__.
	state = r.unwrap(state)
	if !isIntLike(state) {
		return raise("TypeError", "an integer is required")
	}
	idx64, ok := r.int64Of(state)
	if !ok {
		return raise("OverflowError", "Python int too large to convert to C ssize_t")
	}
	pos := r.intField(ref, 1)
	if pos == iterDone {
		return nil
	}
	seq := r.field(ref, 0)
	name := r.iterName(ref)
	n := 0
	if name != "iterator" {
		var err error
		if n, err = r.length(seq); err != nil {
			return err
		}
	}
	idx := int(idx64)
	switch {
	case name == "range_iterator" || name == "longrange_iterator":
		if r.variant(ref) == model.RecRevIter {
			idx = min(max(idx, 0), int(pos))
			r.setIntField(ref, 1, pos-int64(idx))
			return nil
		}
		idx = min(max(idx, 0), n-int(pos))
		r.setIntField(ref, 1, pos+int64(idx))
	case r.variant(ref) == model.RecRevIter:
		idx = min(max(idx, -1), n-1)
		r.setIntField(ref, 1, int64(idx+1))
	case seq.Kind == value.KindString:
		s := r.m.ReadString(mem.Ref(seq.Payload))
		idx = min(max(idx, 0), runeCount(s))
		r.setIntField(ref, 1, int64(runeOffset(s, idx)))
	case name == "iterator":
		r.setIntField(ref, 1, int64(max(idx, 0)))
	default:
		r.setIntField(ref, 1, int64(min(max(idx, 0), n)))
	}
	return nil
}

// iterLengthHint is __length_hint__: the items left.
func (r *Runtime) iterLengthHint(it Value) (Value, error) {
	ref := mem.Ref(it.Payload)
	pos := int(r.intField(ref, 1))
	if pos == iterDone {
		return Int(0), nil
	}
	seq := r.field(ref, 0)
	name := r.iterName(ref)
	switch name {
	case "dict_keyiterator", "dict_valueiterator", "dict_itemiterator", "dict_reversekeyiterator",
		"dict_reversevalueiterator", "dict_reverseitemiterator":
		// dictiter_len: the items left while the size holds, else none.
		if r.intField(ref, dictIterUsed) != int64(r.dictLen(r.iterDict(seq))) {
			return Int(0), nil
		}
		return Int(r.intField(ref, dictIterLeft)), nil
	case "set_iterator":
		if pos>>32 != r.setUsed(mem.Ref(seq.Payload)) {
			return Int(0), nil
		}
		rest, err := r.remainingItems(ref)
		if err != nil {
			return Value{}, err
		}
		n, err := r.length(rest)
		return Int(int64(n)), err
	case "range_iterator", "longrange_iterator":
		rng, err := r.remainingRange(ref)
		if err != nil {
			return Value{}, err
		}
		return r.call(r.builtinRef("len"), []Value{rng})
	case "iterator":
		if _, ok := r.special(seq, "__len__"); !ok {
			return Value{Kind: model.KNotImplemented, Payload: 0}, nil
		}
	}
	n, err := r.length(seq)
	if err != nil {
		return Value{}, err
	}
	if r.variant(ref) == model.RecRevIter {
		if n < pos {
			return Int(0), nil
		}
		return Int(int64(pos)), nil
	}
	if seq.Kind == value.KindString {
		pos = runeCount(r.m.ReadString(mem.Ref(seq.Payload))[:pos])
	}
	return Int(int64(max(n-pos, 0))), nil
}

// runeOffset is the byte offset of code point i of s.
func runeOffset(s string, i int) int {
	off := 0
	for ; i > 0 && off < len(s); i-- {
		_, w := decodeRune(s[off:])
		off += w
	}
	return off
}

// int64Of is an int's value when it fits 64 bits.
func (r *Runtime) int64Of(v Value) (int64, bool) {
	if v.Kind == model.KInt || v.Kind == model.KBool {
		return int64(v.Payload), true
	}
	b := r.bigOf(v)
	return b.Int64(), b.IsInt64()
}
