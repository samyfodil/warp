//go:build (!amd64 && !arm64) || coreoracle

package runtime

import (
	"math"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// The Go bodies of the list builtins jitcore implements (docs/80), for the architectures it has no
// machine code for and for the tests that check its machine code against them (coreoracle).

func listAppendGo(r *Runtime, args []Value) (Value, error) {
	if len(args) != 2 {
		return Value{}, raise("TypeError", "list.append() takes exactly one argument (%d given)", len(args)-1)
	}
	return None, r.listAppend(mem.Ref(args[0].Payload), args[1])
}

func listPopGo(r *Runtime, args []Value) (Value, error) {
	if len(args) > 2 {
		return Value{}, raise("TypeError", "pop expected at most 1 argument, got %d", len(args)-1)
	}
	ref := mem.Ref(args[0].Payload)
	n := r.listLen(ref)
	i, err := r.popIndex(args[1:], n, "pop from empty list")
	if err != nil {
		return Value{}, err
	}
	v := r.held(r.listAt(ref, i))
	return v, r.listDelete(ref, i, i+1)
}

func listInsertGo(r *Runtime, args []Value) (Value, error) {
	if len(args) != 3 {
		return Value{}, raise("TypeError", "insert expected 2 arguments, got %d", len(args)-1)
	}
	ref := mem.Ref(args[0].Payload)
	at, err := r.clinicSsize(args[1])
	if err != nil {
		return Value{}, err
	}
	n := r.listLen(ref)
	i := int64(at)
	if i < 0 {
		i = max(i+int64(n), 0)
	}
	i = min(i, int64(n))
	if err := r.listInsert(ref, int(i), args[2]); err != nil {
		return Value{}, err
	}
	return None, nil
}

func listCopyGo(r *Runtime, args []Value) (Value, error) {
	if len(args) != 1 {
		return Value{}, raise("TypeError", "list.copy() takes no arguments (%d given)", len(args)-1)
	}
	xs, _ := r.items(args[0])
	return r.newList(xs)
}

func listClearGo(r *Runtime, args []Value) (Value, error) {
	if len(args) != 1 {
		return Value{}, raise("TypeError", "list.clear() takes no arguments (%d given)", len(args)-1)
	}
	r.setListLen(mem.Ref(args[0].Payload), 0)
	return None, nil
}

func listIndexGo(r *Runtime, args []Value) (Value, error) { return seqIndexGo(r, args) }

func tupleIndexGo(r *Runtime, args []Value) (Value, error) { return seqIndexGo(r, args) }

// seqIndexGo is list.index and tuple.index (list_index_impl): start and stop taken once, a negative
// one from the end, the length read again on every round.
func seqIndexGo(r *Runtime, args []Value) (Value, error) {
	if len(args) < 2 {
		return Value{}, raise("TypeError", "index expected at least 1 argument, got %d", len(args)-1)
	}
	if len(args) > 4 {
		return Value{}, raise("TypeError", "index expected at most 3 arguments, got %d", len(args)-1)
	}
	bounds := [2]int{0, math.MaxInt}
	for k := range bounds {
		if len(args) > 2+k {
			v, err := r.sliceIndexNotNone(args[2+k])
			if err != nil {
				return Value{}, err
			}
			bounds[k] = v
		}
	}
	n, at := r.seqAccess(args[0])
	for k := range bounds {
		if bounds[k] < 0 {
			bounds[k] = max(bounds[k]+n, 0)
		}
	}
	for i := bounds[0]; i < bounds[1]; i++ {
		if n, _ = r.seqAccess(args[0]); i >= n {
			break
		}
		if eq, err := r.equalItem(at(i), args[1]); err != nil || eq {
			return Int(int64(i)), err
		}
	}
	if args[0].Kind == model.KTuple {
		return Value{}, raise("ValueError", "tuple.index(x): x not in tuple")
	}
	return Value{}, raise("ValueError", "%s is not in list", r.repr(args[1]))
}

func listCountGo(r *Runtime, args []Value) (Value, error) { return seqCountGo(r, "list", args) }

func tupleCountGo(r *Runtime, args []Value) (Value, error) { return seqCountGo(r, "tuple", args) }

func seqCountGo(r *Runtime, holder string, args []Value) (Value, error) {
	if len(args) != 2 {
		return Value{}, raise("TypeError", "%s.count() takes exactly one argument (%d given)", holder, len(args)-1)
	}
	count := int64(0)
	for i := 0; ; i++ {
		n, at := r.seqAccess(args[0])
		if i >= n {
			break
		}
		eq, err := r.equalItem(at(i), args[1])
		if err != nil {
			return Value{}, err
		}
		if eq {
			count++
		}
	}
	return Int(count), nil
}

func listRemoveGo(r *Runtime, args []Value) (Value, error) {
	if len(args) != 2 {
		return Value{}, raise("TypeError", "list.remove() takes exactly one argument (%d given)", len(args)-1)
	}
	ref := mem.Ref(args[0].Payload)
	for i := 0; i < r.listLen(ref); i++ {
		eq, err := r.equalItem(r.listAt(ref, i), args[1])
		if err != nil {
			return Value{}, err
		}
		if eq {
			if i >= r.listLen(ref) {
				return None, nil
			}
			return None, r.listDelete(ref, i, i+1)
		}
	}
	return Value{}, raise("ValueError", "list.remove(x): x not in list")
}

// equalItem is PyObject_RichCompareBool(item, x, Py_EQ) with item counted for the comparison, as
// CPython counts a sequence's item it compares.
func (r *Runtime) equalItem(item, x Value) (bool, error) {
	r.incRef(item)
	defer r.decRef(item)
	return r.equal(item, x)
}

// listExtendGo is list_extend: a list or tuple copied in at once (the list itself as it was), any
// other iterable appended an item at a time as it yields them.
func listExtendGo(r *Runtime, args []Value) (Value, error) {
	if len(args) != 2 {
		return Value{}, raise("TypeError", "list.extend() takes exactly one argument (%d given)", len(args)-1)
	}
	ref := mem.Ref(args[0].Payload)
	if k := args[1].Kind; k == model.KList || k == model.KTuple {
		xs, err := r.items(args[1])
		if err != nil {
			return Value{}, err
		}
		for _, x := range xs {
			if err := r.listAppend(ref, x); err != nil {
				return Value{}, err
			}
		}
		return None, nil
	}
	it, err := r.getIter(args[1])
	if err != nil {
		return Value{}, err
	}
	r.hold(it)
	for {
		x, ok, err := r.next(it)
		if err != nil || !ok {
			return None, err
		}
		if err := r.listAppend(ref, x); err != nil {
			return Value{}, err
		}
	}
}

func listReverseGo(r *Runtime, args []Value) (Value, error) {
	if len(args) != 1 {
		return Value{}, raise("TypeError", "list.reverse() takes no arguments (%d given)", len(args)-1)
	}
	ref := mem.Ref(args[0].Payload)
	for i, j := 0, r.listLen(ref)-1; i < j; i, j = i+1, j-1 {
		a, b := r.listAt(ref, i), r.listAt(ref, j)
		r.listSet(ref, i, b)
		r.listSet(ref, j, a)
	}
	return None, nil
}
