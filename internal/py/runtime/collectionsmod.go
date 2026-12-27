package runtime

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// _collections is docs/56 §7.78, Modules/_collectionsmodule.c: deque and its iterators, defaultdict,
// and, unless Options.NoAccelerators, _count_elements and _tuplegetter, which collections/__init__.py
// replaces with Python code when they are absent. collections' OrderedDict is its Python class: the
// C one (Objects/odictobject.c) is an accelerator warp does not provide.
//
// A deque's items are a ring in a tuple cell of its record, grown and shrunk by doubling: the record
// holds the ring, the index of the leftmost item, the length, maxlen (-1 for none) and the state
// count every mutation bumps, which iterators and comparisons check as CPython's do.

const (
	dqRing   = iota // the ring: a tuple cell
	dqHead          // the ring index of the leftmost item
	dqLen           // the number of items
	dqMaxlen        // maxlen, -1 for none
	dqState         // the mutation count
)

// The fields of a deque iterator's record.
const (
	diDeque   = iota // the deque
	diPos            // the next item's index from the deque's left (reverse: from its right)
	diState          // the deque's state when the iterator was made
	diCounter        // the items left to produce
	diReverse        // 1 for __reversed__'s iterator
)

const dequeMinRing = 8

func (r *Runtime) dqInt(st mem.Ref, f int) int       { return r.ioInt(st, f) }
func (r *Runtime) dqSetInt(st mem.Ref, f int, n int) { r.ioSetInt(st, f, n) }
func (r *Runtime) dqRingRef(st mem.Ref) mem.Ref      { return mem.Ref(r.ioField(st, dqRing).Payload) }
func (r *Runtime) dqBump(st mem.Ref)                 { r.dqSetInt(st, dqState, r.dqInt(st, dqState)+1) }

// dqAt is item i from the left.
func (r *Runtime) dqAt(st mem.Ref, i int) Value {
	ring := r.dqRingRef(st)
	return r.elemAt(ring, (r.dqInt(st, dqHead)+i)%r.tupleLen(ring))
}

func (r *Runtime) dqSet(st mem.Ref, i int, v Value) {
	ring := r.dqRingRef(st)
	r.setElem(ring, (r.dqInt(st, dqHead)+i)%r.tupleLen(ring), v)
}

// dqResize moves the items to a ring of capacity n, the leftmost first.
func (r *Runtime) dqResize(st mem.Ref, n int) error {
	size := r.dqInt(st, dqLen)
	items := make([]Value, n)
	for i := range items {
		if i < size {
			items[i] = r.dqAt(st, i)
		} else {
			items[i] = None
		}
	}
	ring, err := r.newTuple(items)
	if err != nil {
		return err
	}
	r.ioSetField(st, dqRing, ring)
	r.dqSetInt(st, dqHead, 0)
	return nil
}

// dqPush adds v at one end without trimming.
func (r *Runtime) dqPush(st mem.Ref, v Value, left bool) error {
	n := r.dqInt(st, dqLen)
	if c := r.tupleLen(r.dqRingRef(st)); n == c {
		r.hold(v)
		if err := r.dqResize(st, max(2*c, dequeMinRing)); err != nil {
			return err
		}
	}
	if left {
		c := r.tupleLen(r.dqRingRef(st))
		r.dqSetInt(st, dqHead, (r.dqInt(st, dqHead)+c-1)%c)
		r.dqSetInt(st, dqLen, n+1)
		r.dqSet(st, 0, v)
	} else {
		r.dqSetInt(st, dqLen, n+1)
		r.dqSet(st, n, v)
	}
	return nil
}

// dqTake removes and returns the item at one end; the deque is not empty.
func (r *Runtime) dqTake(st mem.Ref, left bool) (Value, error) {
	n := r.dqInt(st, dqLen)
	i := n - 1
	if left {
		i = 0
	}
	v := r.dqAt(st, i)
	r.dqSet(st, i, None)
	if left {
		c := r.tupleLen(r.dqRingRef(st))
		r.dqSetInt(st, dqHead, (r.dqInt(st, dqHead)+1)%c)
	}
	r.dqSetInt(st, dqLen, n-1)
	r.dqBump(st)
	if c := r.tupleLen(r.dqRingRef(st)); c > dequeMinRing && n-1 < c/4 {
		r.hold(v)
		if err := r.dqResize(st, c/2); err != nil {
			return Value{}, err
		}
	}
	return v, nil
}

// dqAppend is deque_append_internal and deque_appendleft_internal: add, then trim the other end
// past maxlen.
func (r *Runtime) dqAppend(st mem.Ref, v Value, left bool, maxlen int) error {
	if err := r.dqPush(st, v, left); err != nil {
		return err
	}
	if maxlen >= 0 && r.dqInt(st, dqLen) > maxlen {
		_, err := r.dqTake(st, !left)
		return err
	}
	r.dqBump(st)
	return nil
}

func (r *Runtime) dqClear(st mem.Ref) error {
	if r.dqInt(st, dqLen) == 0 {
		return nil
	}
	ring, err := r.newTuple([]Value{None, None, None, None, None, None, None, None})
	if err != nil {
		return err
	}
	r.ioSetField(st, dqRing, ring)
	r.dqSetInt(st, dqHead, 0)
	r.dqSetInt(st, dqLen, 0)
	r.dqBump(st)
	return nil
}

// dqItems is the items, leftmost first.
func (r *Runtime) dqItems(st mem.Ref) []Value {
	out := make([]Value, r.dqInt(st, dqLen))
	for i := range out {
		out[i] = r.dqAt(st, i)
	}
	return out
}

// dqExtend is deque_extend and deque_extendleft.
func (r *Runtime) dqExtend(self Value, st mem.Ref, iterable Value, left bool) error {
	if r.isSameObject(self, iterable) {
		items := r.dqItems(st)
		l, err := r.newList(items)
		if err != nil {
			return err
		}
		iterable = l
	}
	r.hold(iterable)
	it, err := r.getIter(iterable)
	if err != nil {
		return err
	}
	r.hold(it)
	maxlen := r.dqInt(st, dqMaxlen)
	for {
		v, ok, err := r.next(it)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		if maxlen == 0 {
			continue
		}
		if err := r.dqAppend(st, v, left, maxlen); err != nil {
			return err
		}
	}
}

// dqRotate is _deque_rotate: n steps to the right, left when negative.
func (r *Runtime) dqRotate(st mem.Ref, n int) {
	size := r.dqInt(st, dqLen)
	if size <= 1 {
		return
	}
	half := size >> 1
	if n > half || n < -half {
		n %= size
		if n > half {
			n -= size
		} else if n < -half {
			n += size
		}
	}
	r.dqBump(st)
	if n == 0 {
		return
	}
	c := r.tupleLen(r.dqRingRef(st))
	if size == c {
		r.dqSetInt(st, dqHead, ((r.dqInt(st, dqHead)-n)%c+c)%c)
		return
	}
	items := r.dqItems(st)
	for i := range items {
		r.dqSet(st, ((i+n)%size+size)%size, items[i])
	}
}

func (r *Runtime) dqDelItem(st mem.Ref, i int) error {
	r.dqRotate(st, -i)
	if _, err := r.dqTake(st, true); err != nil {
		return err
	}
	r.dqRotate(st, i)
	return nil
}

func (r *Runtime) dequeSelf(self Value, method string) (mem.Ref, error) {
	if st, k, ok := r.ioKind(self); ok && k == ioDeque {
		return st, nil
	}
	return 0, raise("TypeError", "descriptor '%s' for 'collections.deque' objects doesn't apply to a '%s' object", method, r.typeName(self))
}

func (r *Runtime) isDeque(v Value) bool {
	_, k, ok := r.ioKind(v)
	return ok && k == ioDeque
}

func (r *Runtime) isSameObject(a, b Value) bool { return a == b }

// isDequeLen reports whether fn is deque's __len__.
func isDequeLen(fn Value) bool {
	if fn.Kind != model.KBuiltin {
		return false
	}
	for _, m := range ioMembers["collections.deque"] {
		if m.name == "__len__" {
			return fn.Payload == uint64(m.id)
		}
	}
	return false
}

// dequeMutated is the RuntimeError CPython raises when a deque changes under a scan.
func dequeMutated() error { return raise("RuntimeError", "deque mutated during iteration") }

// dequeIndex is an int key of a deque's sequence slots: __index__, negative from the end.
func (r *Runtime) dequeIndex(st mem.Ref, key Value) (int, error) {
	if !isIntLike(r.unwrap(key)) {
		if _, ok := r.special(key, "__index__"); !ok {
			return 0, raise("TypeError", "sequence index must be integer, not '%s'", r.typeName(key))
		}
	}
	iv, err := r.toIndex(key)
	if err != nil {
		return 0, err
	}
	n := r.bigOf(iv)
	if !n.IsInt64() {
		return 0, raise("IndexError", "cannot fit '%s' into an index-sized integer", r.typeName(key))
	}
	i := int(n.Int64())
	if i < 0 {
		i += r.dqInt(st, dqLen)
	}
	return i, nil
}

func lazyInit13() {
	dq := "collections.deque"
	meth := func(name string, lo, hi int, fn func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error)) {
		ioDef(dq, name, func(r *Runtime, args []Value) (Value, error) {
			if len(args) == 0 {
				return Value{}, raise("TypeError", "unbound method deque.%s() needs an argument", name)
			}
			st, err := r.dequeSelf(args[0], name)
			if err != nil {
				return Value{}, err
			}
			n := len(args) - 1
			switch {
			case lo == 1 && hi == 1 && n != 1:
				return Value{}, raise("TypeError", "deque.%s() takes exactly one argument (%d given)", name, n)
			case lo == 0 && hi == 0 && n != 0:
				return Value{}, raise("TypeError", "deque.%s() takes no arguments (%d given)", name, n)
			}
			return fn(r, args[0], st, args[1:])
		})
	}
	ioNewDef(dq, func(r *Runtime, args []Value) (Value, error) {
		ring, err := r.newTuple([]Value{None, None, None, None, None, None, None, None})
		if err != nil {
			return Value{}, err
		}
		return r.ioNew(args[0], ioDeque, ring, rawInt(0), rawInt(0), rawInt(-1), rawInt(0))
	})
	ioKw(dq, "__init__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		st, err := r.dequeSelf(args[0], "__init__")
		if err != nil {
			return Value{}, err
		}
		var iterable, maxlenObj Value
		rest := args[1:]
		if len(kwn) == 0 && len(rest) <= 2 {
			if len(rest) > 0 {
				iterable = rest[0]
			}
			if len(rest) > 1 {
				maxlenObj = rest[1]
			}
		} else {
			if len(rest)+len(kwn) > 2 {
				return Value{}, raise("TypeError", "deque() takes at most 2 arguments (%d given)", len(rest)+len(kwn))
			}
			a := make([]Value, 2)
			copy(a, rest)
			for i, k := range kwn {
				j := indexOf([]string{"iterable", "maxlen"}, k)
				if j < 0 {
					return Value{}, raise("TypeError", "'%s' is an invalid keyword argument for deque()", k)
				}
				if j < len(rest) {
					return Value{}, raise("TypeError", "argument for deque() given by name ('%s') and position (%d)", k, j+1)
				}
				a[j] = kwv[i]
			}
			iterable, maxlenObj = a[0], a[1]
		}
		maxlen := -1
		if maxlenObj.Kind != 0 && maxlenObj.Kind != model.KNone {
			u := r.unwrap(maxlenObj)
			if !isIntLike(u) {
				return Value{}, raise("TypeError", "an integer is required")
			}
			n := r.bigOf(u)
			if !n.IsInt64() {
				return Value{}, raise("OverflowError", "Python int too large to convert to C ssize_t")
			}
			if maxlen = int(n.Int64()); maxlen < 0 {
				return Value{}, raise("ValueError", "maxlen must be non-negative")
			}
		}
		r.dqSetInt(st, dqMaxlen, maxlen)
		if err := r.dqClear(st); err != nil {
			return Value{}, err
		}
		if iterable.Kind != 0 {
			if err := r.dqExtend(args[0], st, iterable, false); err != nil {
				return Value{}, err
			}
		}
		return None, nil
	})
	for _, end := range []struct {
		name string
		left bool
	}{{"append", false}, {"appendleft", true}} {
		meth(end.name, 1, 1, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
			return None, r.dqAppend(st, args[0], end.left, r.dqInt(st, dqMaxlen))
		})
	}
	meth("clear", 0, 0, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		return None, r.dqClear(st)
	})
	dequeCopy := func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		cls := r.classOf(self)
		if cls == r.hostClasses[dq] {
			res, err := r.call(cls, nil)
			if err != nil {
				return Value{}, err
			}
			r.hold(res)
			nst, err := r.dequeSelf(res, "copy")
			if err != nil {
				return Value{}, err
			}
			r.dqSetInt(nst, dqMaxlen, r.dqInt(st, dqMaxlen))
			return res, r.dqExtend(res, nst, self, false)
		}
		var res Value
		var err error
		if m := r.dqInt(st, dqMaxlen); m < 0 {
			res, err = r.call(cls, []Value{self})
		} else {
			res, err = r.call(cls, []Value{self, Int(int64(m))})
		}
		if err != nil {
			return Value{}, err
		}
		if !r.isDeque(res) {
			return Value{}, raise("TypeError", "%s() must return a deque, not %s", r.tpName(cls), r.typeName(res))
		}
		return res, nil
	}
	meth("__copy__", 0, 0, dequeCopy)
	meth("copy", 0, 0, dequeCopy)
	meth("count", 1, 1, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		state, count := r.dqInt(st, dqState), 0
		for i, n := 0, r.dqInt(st, dqLen); i < n; i++ {
			eq, err := r.equal(r.dqAt(st, i), args[0])
			if err != nil {
				return Value{}, err
			}
			if eq {
				count++
			}
			if r.dqInt(st, dqState) != state {
				return Value{}, dequeMutated()
			}
		}
		return Int(int64(count)), nil
	})
	for _, end := range []struct {
		name string
		left bool
	}{{"extend", false}, {"extendleft", true}} {
		meth(end.name, 1, 1, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
			return None, r.dqExtend(self, st, args[0], end.left)
		})
	}
	meth("index", -1, -1, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		if len(args) < 1 || len(args) > 3 {
			how, n := "at least", 1
			if len(args) > 3 {
				how, n = "at most", 3
			}
			return Value{}, raise("TypeError", "index() takes %s %d argument%s (%d given)", how, n, plural(n), len(args))
		}
		size := r.dqInt(st, dqLen)
		start, stop := 0, size
		for k, p := range []*int{&start, &stop} {
			if len(args) > k+1 {
				n, err := r.sliceIndexNotNone(args[k+1])
				if err != nil {
					return Value{}, err
				}
				*p = n
			}
		}
		if start < 0 {
			start = max(start+size, 0)
		}
		if stop < 0 {
			stop = max(stop+size, 0)
		}
		stop = min(stop, size)
		start = min(start, stop)
		state := r.dqInt(st, dqState)
		for i := start; i < stop; i++ {
			eq, err := r.equal(r.dqAt(st, i), args[0])
			if err != nil {
				return Value{}, err
			}
			if eq {
				return Int(int64(i)), nil
			}
			if r.dqInt(st, dqState) != state {
				return Value{}, dequeMutated()
			}
		}
		return Value{}, raise("ValueError", "%s is not in deque", r.repr(args[0]))
	})
	meth("insert", -1, -1, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		if len(args) != 2 {
			return Value{}, raise("TypeError", "insert() takes exactly 2 arguments (%d given)", len(args))
		}
		iv, err := r.toIndex(args[0])
		if err != nil {
			return Value{}, err
		}
		bi := r.bigOf(iv)
		if !bi.IsInt64() {
			return Value{}, raise("OverflowError", "Python int too large to convert to C ssize_t")
		}
		index, n := int(bi.Int64()), r.dqInt(st, dqLen)
		maxlen := r.dqInt(st, dqMaxlen)
		if maxlen == n {
			return Value{}, raise("IndexError", "deque already at its maximum size")
		}
		switch {
		case index >= n:
			return None, r.dqAppend(st, args[1], false, maxlen)
		case index <= -n || index == 0:
			return None, r.dqAppend(st, args[1], true, maxlen)
		}
		r.dqRotate(st, -index)
		if err := r.dqAppend(st, args[1], index > 0, r.dqInt(st, dqMaxlen)); err != nil {
			return Value{}, err
		}
		r.dqRotate(st, index)
		return None, nil
	})
	for _, end := range []struct {
		name string
		left bool
	}{{"pop", false}, {"popleft", true}} {
		meth(end.name, 0, 0, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
			if r.dqInt(st, dqLen) == 0 {
				return Value{}, raise("IndexError", "pop from an empty deque")
			}
			return r.dqTake(st, end.left)
		})
	}
	meth("__reduce__", 0, 0, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		state, err := r.objectState(self, false)
		if err != nil {
			return Value{}, err
		}
		r.hold(state)
		it, err := r.getIter(self)
		if err != nil {
			return Value{}, err
		}
		r.hold(it)
		empty, err := r.newTuple(nil)
		if err != nil {
			return Value{}, err
		}
		cargs := empty
		if m := r.dqInt(st, dqMaxlen); m >= 0 {
			if cargs, err = r.newTuple([]Value{empty, Int(int64(m))}); err != nil {
				return Value{}, err
			}
		}
		return r.newTuple([]Value{r.classOf(self), cargs, state, it})
	})
	meth("remove", 1, 1, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		state, n := r.dqInt(st, dqState), r.dqInt(st, dqLen)
		i := 0
		for ; i < n; i++ {
			eq, err := r.equal(r.dqAt(st, i), args[0])
			if err != nil {
				return Value{}, err
			}
			if r.dqInt(st, dqState) != state {
				return Value{}, raise("IndexError", "deque mutated during iteration")
			}
			if eq {
				break
			}
		}
		if i == n {
			return Value{}, raise("ValueError", "%s is not in deque", r.repr(args[0]))
		}
		return None, r.dqDelItem(st, i)
	})
	meth("__reversed__", 0, 0, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		return r.dequeIter(self, st, true)
	})
	meth("reverse", 0, 0, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		for i, j := 0, r.dqInt(st, dqLen)-1; i < j; i, j = i+1, j-1 {
			a, b := r.dqAt(st, i), r.dqAt(st, j)
			r.dqSet(st, i, b)
			r.dqSet(st, j, a)
		}
		return None, nil
	})
	meth("rotate", -1, -1, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		if len(args) > 1 {
			return Value{}, checkPositional("deque.rotate", len(args), 0, 1)
		}
		n := 1
		if len(args) == 1 {
			iv, err := r.toIndex(args[0])
			if err != nil {
				return Value{}, err
			}
			bi := r.bigOf(iv)
			if !bi.IsInt64() {
				return Value{}, raise("OverflowError", "Python int too large to convert to C ssize_t")
			}
			n = int(bi.Int64())
		}
		r.dqRotate(st, n)
		return None, nil
	})
	meth("__sizeof__", 0, 0, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		// CPython's: the object, then 64-slot blocks of 8-byte pointers plus their two links.
		const blockLen, blockSize = 64, 64*8 + 16
		blocks := (blockLen/2 + r.dqInt(st, dqLen) + blockLen - 1) / blockLen
		return Int(int64(96 + blocks*blockSize)), nil
	})
	ioDef(dq, "__class_getitem__", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 2 {
			return Value{}, raise("TypeError", "deque.__class_getitem__() takes exactly one argument (%d given)", max(len(args)-1, 0))
		}
		return r.call(typeValue(tyGenericAlias), args)
	})
	meth("__len__", 0, 0, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		return Int(int64(r.dqInt(st, dqLen))), nil
	})
	meth("__iter__", 0, 0, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		return r.dequeIter(self, st, false)
	})
	meth("__getitem__", 1, 1, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		i, err := r.dequeIndex(st, args[0])
		if err != nil {
			return Value{}, err
		}
		if i < 0 || i >= r.dqInt(st, dqLen) {
			return Value{}, raise("IndexError", "deque index out of range")
		}
		return r.dqAt(st, i), nil
	})
	ioDef(dq, "__setitem__", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 3 {
			return Value{}, raise("TypeError", "expected 2 arguments, got %d", max(len(args)-1, 0))
		}
		st, err := r.dequeSelf(args[0], "__setitem__")
		if err != nil {
			return Value{}, err
		}
		i, err := r.dequeIndex(st, args[1])
		if err != nil {
			return Value{}, err
		}
		if i < 0 || i >= r.dqInt(st, dqLen) {
			return Value{}, raise("IndexError", "deque index out of range")
		}
		r.dqSet(st, i, args[2])
		return None, nil
	})
	meth("__delitem__", 1, 1, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		i, err := r.dequeIndex(st, args[0])
		if err != nil {
			return Value{}, err
		}
		if i < 0 || i >= r.dqInt(st, dqLen) {
			return Value{}, raise("IndexError", "deque index out of range")
		}
		return None, r.dqDelItem(st, i)
	})
	meth("__contains__", 1, 1, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		state := r.dqInt(st, dqState)
		for i, n := 0, r.dqInt(st, dqLen); i < n; i++ {
			eq, err := r.equal(r.dqAt(st, i), args[0])
			if err != nil || eq {
				return Bool(eq), err
			}
			if r.dqInt(st, dqState) != state {
				return Value{}, dequeMutated()
			}
		}
		return Bool(false), nil
	})
	// deque has sq_concat and sq_repeat, no number slots: another operand's __radd__ or __rmul__
	// runs first (markSeqSlots).
	meth("__add__", 1, 1, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		if !r.isDeque(args[0]) {
			return Value{}, raise("TypeError", "can only concatenate deque (not \"%s\") to deque", r.typeName(args[0]))
		}
		res, err := dequeCopy(r, self, st, nil)
		if err != nil {
			return Value{}, err
		}
		r.hold(res)
		nst, err := r.dequeSelf(res, "__add__")
		if err != nil {
			return Value{}, err
		}
		return res, r.dqExtend(res, nst, args[0], false)
	})
	repeat := func(r *Runtime, self Value, st mem.Ref, count Value) (Value, error) {
		n, err := r.repeatCount(count)
		if err != nil {
			return Value{}, err
		}
		size := r.dqInt(st, dqLen)
		if size == 0 || n == 1 {
			return self, nil
		}
		if n <= 0 {
			return self, r.dqClear(st)
		}
		maxlen := r.dqInt(st, dqMaxlen)
		if size == 1 {
			if maxlen >= 0 && n > maxlen {
				n = maxlen
			}
			r.dqBump(st)
			v := r.dqAt(st, 0)
			for i := 0; i < n-1; i++ {
				if err := r.dqPush(st, v, false); err != nil {
					return Value{}, err
				}
			}
			return self, nil
		}
		if n > r.opts.MemCap/size {
			return Value{}, raise("MemoryError", "")
		}
		items, err := r.newList(r.dqItems(st))
		if err != nil {
			return Value{}, err
		}
		r.hold(items)
		if maxlen >= 0 && n*size > maxlen {
			n = (maxlen + size - 1) / size
		}
		for i := 0; i < n-1; i++ {
			if err := r.dqExtend(self, st, items, false); err != nil {
				return Value{}, err
			}
		}
		return self, nil
	}
	for _, name := range []string{"__mul__", "__rmul__"} {
		meth(name, 1, 1, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
			res, err := dequeCopy(r, self, st, nil)
			if err != nil {
				return Value{}, err
			}
			r.hold(res)
			nst, err := r.dequeSelf(res, name)
			if err != nil {
				return Value{}, err
			}
			return repeat(r, res, nst, args[0])
		})
	}
	meth("__iadd__", 1, 1, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		return self, r.dqExtend(self, st, args[0], false)
	})
	meth("__imul__", 1, 1, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		return repeat(r, self, st, args[0])
	})
	markSeqSlots(dq, "__add__", "__mul__", "__rmul__", "__iadd__", "__imul__")
	for _, c := range []struct {
		name string
		op   bytecode.Op
	}{{"__lt__", bytecode.OpPyLt}, {"__le__", bytecode.OpPyLe}, {"__eq__", bytecode.OpPyEq}, {"__ne__", bytecode.OpPyNe},
		{"__gt__", bytecode.OpPyGt}, {"__ge__", bytecode.OpPyGe}} {
		meth(c.name, 1, 1, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
			return r.dequeCompare(self, args[0], c.op)
		})
	}
	meth("__repr__", 0, 0, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		if r.reprActive[self] {
			return r.newStr("[...]")
		}
		if r.reprActive == nil {
			r.reprActive = map[Value]bool{}
		}
		r.reprActive[self] = true
		defer delete(r.reprActive, self)
		l, err := r.newList(r.dqItems(st))
		if err != nil {
			return Value{}, err
		}
		s, err := r.toRepr(l)
		if err != nil {
			return Value{}, err
		}
		name := r.className(r.classOf(self))
		if m := r.dqInt(st, dqMaxlen); m >= 0 {
			return r.newStr(name + "(" + s + ", maxlen=" + itoa(m) + ")")
		}
		return r.newStr(name + "(" + s + ")")
	})
	ioProp(dq, "maxlen", func(r *Runtime, self Value) (Value, error) {
		st, err := r.dequeSelf(self, "maxlen")
		if err != nil {
			return Value{}, err
		}
		if m := r.dqInt(st, dqMaxlen); m >= 0 {
			return Int(int64(m)), nil
		}
		return None, nil
	})

	for _, rev := range []bool{false, true} {
		cls := "collections._deque_iterator"
		if rev {
			cls = "collections._deque_reverse_iterator"
		}
		ioNewDef(cls, func(r *Runtime, args []Value) (Value, error) {
			rest := args[1:]
			if len(rest) < 1 || len(rest) > 2 {
				how, n := "at least", 1
				if len(rest) > 2 {
					how, n = "at most", 2
				}
				return Value{}, raise("TypeError", "function takes %s %d argument%s (%d given)", how, n, plural(n), len(rest))
			}
			st, err := r.dequeSelf(rest[0], "__new__")
			if err != nil {
				return Value{}, raise("TypeError", "argument 1 must be collections.deque, not %s", r.typeName(rest[0]))
			}
			index := 0
			if len(rest) == 2 {
				iv, err := r.toIndex(rest[1])
				if err != nil {
					return Value{}, err
				}
				index = int(r.bigOf(iv).Int64())
			}
			it, err := r.dequeIter(rest[0], st, rev)
			if err != nil {
				return Value{}, err
			}
			r.hold(it)
			for i := 0; i < index; i++ {
				if _, ok, err := r.dequeIterNext(it); err != nil {
					return Value{}, err
				} else if !ok {
					break
				}
			}
			return it, nil
		})
		ioDef(cls, "__iter__", func(r *Runtime, args []Value) (Value, error) { return args[0], nil })
		ioDef(cls, "__next__", func(r *Runtime, args []Value) (Value, error) {
			v, ok, err := r.dequeIterNext(args[0])
			if err != nil {
				return Value{}, err
			}
			if !ok {
				return Value{}, raise("StopIteration", "")
			}
			return v, nil
		})
		ioDef(cls, "__length_hint__", func(r *Runtime, args []Value) (Value, error) {
			st, err := r.ioState(args[0], ioDequeIter, "__length_hint__")
			if err != nil {
				return Value{}, err
			}
			return Int(int64(r.ioInt(st, diCounter))), nil
		})
		ioDef(cls, "__reduce__", func(r *Runtime, args []Value) (Value, error) {
			st, err := r.ioState(args[0], ioDequeIter, "__reduce__")
			if err != nil {
				return Value{}, err
			}
			d := r.ioField(st, diDeque)
			dst, err := r.dequeSelf(d, "__reduce__")
			if err != nil {
				return Value{}, err
			}
			a, err := r.newTuple([]Value{d, Int(int64(r.dqInt(dst, dqLen) - r.ioInt(st, diCounter)))})
			if err != nil {
				return Value{}, err
			}
			return r.newTuple([]Value{r.classOf(args[0]), a})
		})
	}

	dd := "collections.defaultdict"
	ioKw(dd, "__init__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		self, rest := args[0], args[1:]
		factory := Value{}
		if len(rest) > 0 {
			factory, rest = rest[0], rest[1:]
			if factory.Kind != model.KNone && !r.isCallable(factory) {
				return Value{}, raise("TypeError", "first argument must be callable or None")
			}
		}
		if err := r.setFnProp(self, pkDefaultFactory, factory); err != nil {
			return Value{}, err
		}
		_, err := r.callKw(Value{Kind: model.KBuiltin, Payload: uint64(typeMethods[typeKey{tyDict, "__init__"}])}, append([]Value{self}, rest...), kwn, kwv)
		return None, err
	})
	ioDef(dd, "__missing__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__missing__", args, 2, 2); err != nil {
			return Value{}, err
		}
		factory := r.defaultFactory(args[0])
		if factory.Kind == model.KNone {
			t, err := r.newTuple([]Value{args[1]})
			if err != nil {
				return Value{}, err
			}
			exc, err := r.call(typeValue(typeIDs["KeyError"]), []Value{args[1]})
			if err != nil {
				return Value{}, err
			}
			r.hold(t)
			return Value{}, r.excError(exc)
		}
		v, err := r.call(factory, nil)
		if err != nil {
			return Value{}, err
		}
		r.hold(v)
		return v, r.setItem(args[0], args[1], v)
	})
	ddCopy := func(r *Runtime, args []Value) (Value, error) {
		if err := arity("copy", args, 1, 1); err != nil {
			return Value{}, err
		}
		return r.call(r.classOf(args[0]), []Value{r.defaultFactory(args[0]), args[0]})
	}
	ioDef(dd, "copy", ddCopy)
	ioDef(dd, "__copy__", ddCopy)
	ioDef(dd, "__reduce__", func(r *Runtime, args []Value) (Value, error) {
		self := args[0]
		var fargs Value
		var err error
		if f := r.defaultFactory(self); f.Kind == model.KNone {
			fargs, err = r.newTuple(nil)
		} else {
			fargs, err = r.newTuple([]Value{f})
		}
		if err != nil {
			return Value{}, err
		}
		r.hold(fargs)
		items, err := r.callMethod(self, "items")
		if err != nil {
			return Value{}, err
		}
		r.hold(items)
		it, err := r.getIter(items)
		if err != nil {
			return Value{}, err
		}
		r.hold(it)
		return r.newTuple([]Value{r.classOf(self), fargs, None, None, it})
	})
	ioDef(dd, "__class_getitem__", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 2 {
			return Value{}, raise("TypeError", "defaultdict.__class_getitem__() takes exactly one argument (%d given)", max(len(args)-1, 0))
		}
		return r.call(typeValue(tyGenericAlias), args)
	})
	ioDef(dd, "__repr__", func(r *Runtime, args []Value) (Value, error) {
		self := args[0]
		base, err := r.toRepr(r.unwrap(self))
		if err != nil {
			return Value{}, err
		}
		def := "None"
		if f, ok := r.fnProp(self, pkDefaultFactory); ok && f.Kind != 0 {
			if r.reprActive[f] {
				def = "..."
			} else {
				if r.reprActive == nil {
					r.reprActive = map[Value]bool{}
				}
				r.reprActive[f] = true
				def, err = r.toRepr(f)
				delete(r.reprActive, f)
				if err != nil {
					return Value{}, err
				}
			}
		}
		return r.newStr(r.className(r.classOf(self)) + "(" + def + ", " + base + ")")
	})
	ddOr := func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__or__", args, 2, 2); err != nil {
			return Value{}, err
		}
		left, right := args[0], args[1]
		self, other := left, right
		if !r.isDefaultDict(left) {
			self, other = right, left
		}
		if r.unwrap(other).Kind != model.KDict {
			return Value{Kind: model.KNotImplemented, Payload: 0}, nil
		}
		res, err := r.call(r.classOf(self), []Value{r.defaultFactory(self), left})
		if err != nil {
			return Value{}, err
		}
		r.hold(res)
		if _, err := r.callMethod(res, "update", right); err != nil {
			return Value{}, err
		}
		return res, nil
	}
	ioDef(dd, "__or__", ddOr)
	ioDef(dd, "__ror__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__ror__", args, 2, 2); err != nil {
			return Value{}, err
		}
		return ddOr(r, []Value{args[1], args[0]})
	})
	ioMemberObj(dd, "default_factory", func(r *Runtime, self Value) (Value, error) {
		return r.defaultFactory(self), nil
	}, func(r *Runtime, self, v Value) error {
		return r.setFnProp(self, pkDefaultFactory, v)
	})

	collectionsCountElements = len(builtins)
	builtinModuleOf[collectionsCountElements] = "_collections"
	builtins = append(builtins, builtin{name: "_count_elements", fn: func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 2 {
			return Value{}, checkPositional("_count_elements", len(args), 2, 2)
		}
		mapping := args[0]
		it, err := r.getIter(args[1])
		if err != nil {
			return Value{}, err
		}
		r.hold(it)
		// A dict reads and writes its table; anything else, a dict subclass included, goes through
		// its bound get and __setitem__, as _count_elements' general path.
		var get Value
		if mapping.Kind != model.KDict {
			if get, err = r.getAttr(mapping, "get"); err != nil {
				return Value{}, err
			}
			r.hold(get)
		}
		one := Int(1)
		mark := len(r.roots)
		for {
			r.loopPoint(mark)
			k, ok, err := r.next(it)
			if err != nil {
				return Value{}, err
			}
			if !ok {
				return None, nil
			}
			r.hold(k)
			cur := Int(0)
			if mapping.Kind == model.KDict {
				if v, found, err := r.dictGet(mem.Ref(mapping.Payload), k); err != nil {
					return Value{}, err
				} else if found {
					cur = v
				}
			} else if cur, err = r.call(get, []Value{k, Int(0)}); err != nil {
				return Value{}, err
			}
			n, err := r.binary(bytecode.OpPyAdd, cur, one)
			if err != nil {
				return Value{}, err
			}
			r.hold(n) // across the key's __hash__ and __eq__
			if err := r.setItem(mapping, k, n); err != nil {
				return Value{}, err
			}
		}
	}})

	tg := "collections._tuplegetter"
	ioNewDef(tg, func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 3 {
			return Value{}, raise("TypeError", "_tuplegetter expected 2 arguments, got %d", len(args)-1)
		}
		iv, err := r.toIndex(args[1])
		if err != nil {
			return Value{}, err
		}
		return r.ioNew(args[0], ioTupleGetter, iv, args[2])
	})
	tgIndex := func(r *Runtime, self Value) (mem.Ref, int, error) {
		st, err := r.ioState(self, ioTupleGetter, "__get__")
		if err != nil {
			return 0, 0, err
		}
		return st, int(r.bigOf(r.ioField(st, 0)).Int64()), nil
	}
	ioDef(tg, "__get__", func(r *Runtime, args []Value) (Value, error) {
		_, index, err := tgIndex(r, args[0])
		if err != nil {
			return Value{}, err
		}
		obj := args[1]
		u := r.unwrap(obj)
		if u.Kind != model.KTuple {
			if obj.Kind == model.KNone {
				return args[0], nil
			}
			return Value{}, raise("TypeError", "descriptor for index '%d' for tuple subclasses doesn't apply to '%s' object", index, r.typeName(obj))
		}
		if index < 0 || index >= r.tupleLen(mem.Ref(u.Payload)) {
			return Value{}, raise("IndexError", "tuple index out of range")
		}
		return r.elemAt(mem.Ref(u.Payload), index), nil
	})
	ioDef(tg, "__set__", func(r *Runtime, args []Value) (Value, error) {
		return Value{}, raise("AttributeError", "can't set attribute")
	})
	ioDef(tg, "__delete__", func(r *Runtime, args []Value) (Value, error) {
		return Value{}, raise("AttributeError", "can't delete attribute")
	})
	ioDef(tg, "__reduce__", func(r *Runtime, args []Value) (Value, error) {
		st, _, err := tgIndex(r, args[0])
		if err != nil {
			return Value{}, err
		}
		a, err := r.newTuple([]Value{r.ioField(st, 0), r.ioField(st, 1)})
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{r.classOf(args[0]), a})
	})
	ioMemberSet(tg, "__doc__", func(r *Runtime, self Value) (Value, error) {
		st, _, err := tgIndex(r, self)
		if err != nil {
			return Value{}, err
		}
		return r.ioField(st, 1), nil
	}, func(r *Runtime, self, v Value) error {
		st, _, err := tgIndex(r, self)
		if err != nil {
			return err
		}
		r.ioSetField(st, 1, v)
		return nil
	})

	spec("_collections").consts = func(r *Runtime) ([]moduleConst, error) {
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		var out []moduleConst
		for _, c := range []struct {
			name  string
			base  Value
			final bool
			accel bool
		}{
			{"deque", typeValue(tyObject), false, false},
			{"_deque_iterator", typeValue(tyObject), true, false},
			{"_deque_reverse_iterator", typeValue(tyObject), true, false},
			{"defaultdict", typeValue(tyDict), false, false},
			{"_tuplegetter", typeValue(tyObject), true, true},
		} {
			if c.accel && r.opts.NoAccelerators {
				continue
			}
			full := "collections." + c.name
			members := ioMembers[full]
			var extra []moduleConst
			for i, m := range members {
				if m.name == "__class_getitem__" {
					cm, err := r.newDesc(descClass, Value{Kind: model.KBuiltin, Payload: uint64(m.id)}, None, None)
					if err != nil {
						return nil, err
					}
					r.hold(cm)
					extra = append(extra, moduleConst{"__class_getitem__", cm})
					members = append(members[:i:i], members[i+1:]...)
					break
				}
			}
			if c.name == "deque" {
				extra = append(extra, moduleConst{"__hash__", None})
			}
			cls, err := r.goClass("collections", c.name, c.base, members, extra...)
			if err != nil {
				return nil, err
			}
			r.hold(cls)
			if err := r.addNativeAttrs(cls, ioPropIDs[full]); err != nil {
				return nil, err
			}
			r.forever(cls)
			r.hostClasses[full] = cls
			if c.final {
				r.markFinal(cls, full)
			}
			if err := r.markNative(cls); err != nil {
				return nil, err
			}
			if err := r.markNoDict(cls); err != nil {
				return nil, err
			}
			if c.name == "deque" {
				if err := r.markWeakList(cls); err != nil {
					return nil, err
				}
			}
			out = append(out, moduleConst{c.name, cls})
		}
		if !r.opts.NoAccelerators {
			out = append(out, moduleConst{"_count_elements", Value{Kind: model.KBuiltin, Payload: uint64(collectionsCountElements)}})
		}
		return out, nil
	}
}

const pkDefaultFactory = "\x00PyDefaultFactory"

var collectionsCountElements int

// defaultFactory is a defaultdict's default_factory, None when unset.
func (r *Runtime) defaultFactory(self Value) Value {
	if f, ok := r.fnProp(self, pkDefaultFactory); ok && f.Kind != 0 {
		return f
	}
	return None
}

func (r *Runtime) isDefaultDict(v Value) bool {
	cls, ok := r.hostClasses["collections.defaultdict"]
	if !ok || !isInstance(v) {
		return false
	}
	is, _ := r.isinstance(v, cls)
	return is
}

// dequeIter makes a deque's iterator, reverse for __reversed__.
func (r *Runtime) dequeIter(self Value, st mem.Ref, reverse bool) (Value, error) {
	cls := r.hostClasses["collections._deque_iterator"]
	if reverse {
		cls = r.hostClasses["collections._deque_reverse_iterator"]
	}
	return r.ioNew(cls, ioDequeIter, self, rawInt(0), rawInt(int64(r.dqInt(st, dqState))), rawInt(int64(r.dqInt(st, dqLen))), rawInt(int64(b2i(reverse))))
}

// dequeIterNext is dequeiter_next and dequereviter_next.
func (r *Runtime) dequeIterNext(it Value) (Value, bool, error) {
	st, err := r.ioState(it, ioDequeIter, "__next__")
	if err != nil {
		return Value{}, false, err
	}
	reverse := r.ioInt(st, diReverse) != 0
	counter := r.ioInt(st, diCounter)
	if reverse && counter == 0 {
		return Value{}, false, nil
	}
	dst, err := r.dequeSelf(r.ioField(st, diDeque), "__next__")
	if err != nil {
		return Value{}, false, err
	}
	if r.dqInt(dst, dqState) != r.ioInt(st, diState) {
		r.ioSetInt(st, diCounter, 0)
		return Value{}, false, dequeMutated()
	}
	if counter == 0 {
		return Value{}, false, nil
	}
	pos := r.ioInt(st, diPos)
	i := pos
	if reverse {
		i = r.dqInt(dst, dqLen) - 1 - pos
	}
	r.ioSetInt(st, diPos, pos+1)
	r.ioSetInt(st, diCounter, counter-1)
	return r.dqAt(dst, i), true, nil
}

// dequeCompare is deque_richcompare.
func (r *Runtime) dequeCompare(v, w Value, op bytecode.Op) (Value, error) {
	if !r.isDeque(v) || !r.isDeque(w) {
		return Value{Kind: model.KNotImplemented, Payload: 0}, nil
	}
	vst, _, _ := r.ioKind(v)
	wst, _, _ := r.ioKind(w)
	vs, ws := r.dqInt(vst, dqLen), r.dqInt(wst, dqLen)
	switch op {
	case bytecode.OpPyEq:
		if v == w {
			return Bool(true), nil
		}
		if vs != ws {
			return Bool(false), nil
		}
	case bytecode.OpPyNe:
		if v == w {
			return Bool(false), nil
		}
		if vs != ws {
			return Bool(true), nil
		}
	}
	it1, err := r.getIter(v)
	if err != nil {
		return Value{}, err
	}
	r.hold(it1)
	it2, err := r.getIter(w)
	if err != nil {
		return Value{}, err
	}
	r.hold(it2)
	var x, y Value
	var xok, yok bool
	// Each pair is held across the other's __next__, __eq__, its answer's __bool__ and the ordering:
	// all can run Python, which may let go of an item (a deque cleared).
	mark := len(r.roots)
	for {
		r.dropRoots(mark)
		if x, xok, err = r.next(it1); err != nil {
			return Value{}, err
		}
		if xok {
			r.hold(x)
		}
		if y, yok, err = r.next(it2); err != nil {
			return Value{}, err
		}
		if !xok || !yok {
			break
		}
		r.hold(y)
		eq, err := r.equal(x, y)
		if err != nil {
			return Value{}, err
		}
		if !eq {
			res, err := r.compare(op, x, y)
			return Bool(res), err
		}
	}
	var res bool
	switch op {
	case bytecode.OpPyLt:
		res = yok
	case bytecode.OpPyLe:
		res = !xok
	case bytecode.OpPyEq:
		res = xok == yok
	case bytecode.OpPyNe:
		res = xok != yok
	case bytecode.OpPyGt:
		res = xok
	case bytecode.OpPyGe:
		res = !yok
	}
	return Bool(res), nil
}

// sliceIndexNotNone is _PyEval_SliceIndexNotNone: an int or __index__, clamped to the native size.
func (r *Runtime) sliceIndexNotNone(v Value) (int, error) {
	if !r.indexable(v) {
		return 0, raise("TypeError", "slice indices must be integers or have an __index__ method")
	}
	iv, err := r.toIndex(v)
	if err != nil {
		return 0, err
	}
	n := r.bigOf(iv)
	switch {
	case n.IsInt64():
		return int(n.Int64()), nil
	case n.Sign() < 0:
		return -int(^uint(0) >> 1), nil
	}
	return int(^uint(0) >> 1), nil
}

// indexable is PyIndex_Check: an int, or an object with __index__.
func (r *Runtime) indexable(v Value) bool {
	if isIntLike(r.unwrap(v)) {
		return true
	}
	_, ok := r.special(v, "__index__")
	return ok
}

// repeatCount is a sequence repeat's count, PyNumber_AsSsize_t(n, OverflowError).
func (r *Runtime) repeatCount(v Value) (int, error) {
	iv, err := r.toIndex(v)
	if err != nil {
		return 0, err
	}
	if iv.Kind == model.KInt {
		return int(int64(iv.Payload)), nil
	}
	n := r.bigOf(iv)
	if !n.IsInt64() {
		return 0, raise("OverflowError", "cannot fit '%s' into an index-sized integer", r.typeName(iv))
	}
	return int(n.Int64()), nil
}

func init() { lazyInits = append(lazyInits, lazyInit13) }
