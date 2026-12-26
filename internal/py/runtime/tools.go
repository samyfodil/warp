package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// functools and operator are docs/56 §7.12; the itertools iterators share the record (itertoolsmod.go).

const (
	toolCount = iota
	toolCycle
	toolRepeat
	toolAccumulate
	toolChain
	toolCompress
	toolDropWhile
	toolTakeWhile
	toolFilterFalse
	toolISlice
	toolStarMap
	toolZipLongest
	toolProduct
	toolPermutations
	toolCombinations
	toolCombinationsRepl
	toolPairwise
	toolBatched
	toolGroupBy
	toolGrouper
	toolCallIter
	toolTee
	toolTeeData
)

var toolNames = [...]string{"count", "cycle", "repeat", "accumulate", "chain", "compress", "dropwhile",
	"takewhile", "filterfalse", "islice", "starmap", "zip_longest", "product", "permutations", "combinations",
	"combinations_with_replacement", "pairwise", "batched", "groupby", "_grouper", "callable_iterator", "_tee",
	"_tee_dataobject"}

// An itertools iterator (or iter(callable, sentinel)) is a record of its kind, an integer and its slots.
func (r *Runtime) newTool(kind int, n int64, slots ...Value) (Value, error) {
	ref, err := r.newRecord(model.RecTool, append([]Value{rawInt(int64(kind)), rawInt(n)}, slots...)...)
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: model.KIter, Payload: uint64(ref)}), nil
}

func (r *Runtime) toolKind(ref mem.Ref) int          { return int(r.intField(ref, 0)) }
func (r *Runtime) toolInt(ref mem.Ref) int64         { return r.intField(ref, 1) }
func (r *Runtime) setToolInt(ref mem.Ref, n int64)   { r.setIntField(ref, 1, n) }
func (r *Runtime) ts(ref mem.Ref, i int) Value       { return r.field(ref, 2+i) }
func (r *Runtime) setTS(ref mem.Ref, i int, v Value) { r.setField(ref, 2+i, v) }

// listInts reads a list of small ints (an itertools index state).
func (r *Runtime) listInts(l Value) []int {
	ref := mem.Ref(l.Payload)
	out := make([]int, r.listLen(ref))
	for i := range out {
		out[i] = int(int64(r.listAt(ref, i).Payload))
	}
	return out
}

func (r *Runtime) setListInts(l Value, xs []int) {
	ref := mem.Ref(l.Payload)
	for i, x := range xs {
		r.listSet(ref, i, Int(int64(x)))
	}
}

func (r *Runtime) pick(pool Value, idx []int) (Value, error) {
	ref := mem.Ref(pool.Payload)
	vals := make([]Value, len(idx))
	for i, j := range idx {
		vals[i] = r.tupleAt(ref, j)
	}
	return r.newTuple(vals)
}

func (r *Runtime) nextTool(ref mem.Ref) (Value, bool, error) {
	if r.toolKind(ref) != toolCallIter {
		return r.nextItertool(ref)
	}
	fn := r.ts(ref, 0)
	if fn.Kind == model.KNone {
		return Value{}, false, nil
	}
	// As calliter_iternext: a StopIteration from the callable ends the iteration as the sentinel does,
	// and either lets go of both.
	v, err := r.call(fn, nil)
	if r.errIs(err, "StopIteration") {
		r.setTS(ref, 0, None)
		r.setTS(ref, 1, None)
		return Value{}, false, nil
	}
	if err != nil {
		return Value{}, false, err
	}
	// The result is held across the comparison, which can run Python; the sentinel's __eq__ goes
	// first, as calliter_iternext compares.
	mark := len(r.roots)
	r.hold(v)
	eq, err := r.equal(r.ts(ref, 1), v)
	r.dropRoots(mark)
	if err != nil {
		return Value{}, false, err
	}
	if eq {
		r.setTS(ref, 0, None)
		r.setTS(ref, 1, None)
		return Value{}, false, nil
	}
	return v, true, nil
}

// Callables: partial, the lru_cache wrapper, cmp_to_key's keys and the operator getters share one
// cell shape: kind u32 | pad u32 | int i64 | three slots.

const (
	getItem = iota
	getAttr
	callMethod
)

// partialBuiltin is the builtin that makes a functools.partial, the type's constructor.
var partialBuiltin int

func lazyInit102() {
	// _functools is the accelerator CPython's functools.py uses when present (docs/56 §7.62).
	spec("_functools").accelerator = true
	spec("_functools").consts = func(r *Runtime) ([]moduleConst, error) {
		return []moduleConst{{"partial", typeValue(typeIDs["partial"])}}, nil
	}
}

func (r *Runtime) newCallable(kind uint64, sub int, n int64, a, b, c Value) (Value, error) {
	ref, err := r.newRecord(model.RecCallable, rawInt(int64(sub)), rawInt(0), rawInt(n), a, b, c)
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: kind, Payload: uint64(ref)}), nil
}

// A callable's record: its sub-kind, a hit count (an lru_cache's), an integer, then three slots.
const (
	callSubF = iota
	callHitsF
	callIntF
	callSlotF
)

func (r *Runtime) cs(v Value, i int) Value { return r.field(mem.Ref(v.Payload), callSlotF+i) }

// callCallable calls one of the callable cells.
func (r *Runtime) callCallable(f Value, pos []Value, kwn []string, kwv []Value) (Value, error) {
	switch f.Kind {
	case model.KPartial:
		return r.partialCall(f, pos, kwn, kwv)
	case model.KCached:
		return r.cachedCall(f, pos, kwn, kwv)
	case model.KCmpKey:
		if len(pos) != 1 || len(kwn) > 0 {
			return Value{}, raise("TypeError", "K() takes exactly one argument")
		}
		return r.newCallable(model.KCmpKey, 0, 1, r.cs(f, 0), pos[0], None)
	case model.KGetter:
		if len(pos) != 1 {
			return Value{}, raise("TypeError", "expected 1 argument, got %d", len(pos))
		}
		return r.getterCall(f, pos[0])
	}
	return Value{}, raise("TypeError", "'%s' object is not callable", r.typeName(f))
}

func (r *Runtime) cachedCall(f Value, pos []Value, kwn []string, kwv []Value) (Value, error) {
	key := append([]Value(nil), pos...)
	if len(kwn) > 0 {
		key = append(key, Value{Kind: model.KNotImplemented, Payload: 1})
		for i, k := range kwn {
			s, err := r.newStr(k)
			if err != nil {
				return Value{}, err
			}
			key = append(key, s, kwv[i])
		}
	}
	k, err := r.newTuple(key)
	if err != nil {
		return Value{}, err
	}
	cache := mem.Ref(r.cs(f, 1).Payload)
	if v, ok, err := r.dictGet(cache, k); err != nil || ok {
		if ok {
			// Re-inserting hashes the key, which may run Python and collect: v is held meanwhile.
			r.hold(v)
			r.setIntField(mem.Ref(f.Payload), callHitsF, r.intField(mem.Ref(f.Payload), callHitsF)+1)
			// Most recently used goes last.
			r.dictDelete(cache, k)
			err = r.dictSet(cache, k, v)
		}
		return v, err
	}
	misses := r.cs(f, 2)
	if misses.Kind != model.KInt {
		misses = Int(0)
	}
	r.setField(mem.Ref(f.Payload), callSlotF+2, Int(int64(misses.Payload)+1))
	v, err := r.callKw(r.cs(f, 0), pos, kwn, kwv)
	if err != nil {
		return Value{}, err
	}
	r.hold(v)
	if err := r.dictSet(cache, k, v); err != nil {
		return Value{}, err
	}
	if max := r.intField(mem.Ref(f.Payload), callIntF); max >= 0 && int64(r.dictLen(cache)) > max {
		keys, _ := r.dictRecords(cache)
		r.dictDelete(cache, keys[0])
	}
	return v, nil
}

func (r *Runtime) getterCall(f Value, obj Value) (Value, error) {
	args, err := r.items(r.cs(f, 0))
	if err != nil {
		return Value{}, err
	}
	switch r.intField(mem.Ref(f.Payload), callSubF) {
	case callMethod:
		name := r.m.ReadString(mem.Ref(r.unwrap(args[0]).Payload))
		fn, self, err := r.loadMethod(obj, name)
		if err != nil {
			return Value{}, err
		}
		call := args[1:]
		if self.Kind != model.KUnbound {
			call = append([]Value{self}, call...)
		}
		var kwn []string
		var kwv []Value
		if kw := r.cs(f, 1); kw.Kind == model.KDict {
			keys, vals := r.dictRecords(mem.Ref(kw.Payload))
			for i, k := range keys {
				name, _ := r.strValue(k)
				kwn, kwv = append(kwn, name), append(kwv, vals[i])
			}
		}
		return r.callKw(fn, call, kwn, kwv)
	}
	one := func(a Value) (Value, error) {
		if r.intField(mem.Ref(f.Payload), callSubF) == getItem {
			return r.getItem(obj, a)
		}
		v := obj
		for _, part := range strings.Split(r.m.ReadString(mem.Ref(a.Payload)), ".") {
			var err error
			if v, err = r.getAttr(v, part); err != nil {
				return Value{}, err
			}
		}
		return v, nil
	}
	if len(args) == 1 {
		return one(args[0])
	}
	vals := make([]Value, len(args))
	for i, a := range args {
		if vals[i], err = one(a); err != nil {
			return Value{}, err
		}
		r.hold(vals[i]) // across the next item's or attribute's lookup, which can run Python
	}
	return r.newTuple(vals)
}

func functoolsModule() {
	modFn("_functools", "reduce", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("reduce", args, 2, 3); err != nil {
			return Value{}, err
		}
		it, err := r.getIter(args[1])
		if err != nil {
			return Value{}, err
		}
		// The result so far and the last call's arguments, which CPython's args tuple keeps until the
		// next call, are held across the iterator's __next__ and the function: both run Python, which
		// can collect.
		mark := len(r.roots)
		acc, started := Value{}, len(args) == 3
		if started {
			acc = args[2]
		}
		for {
			x, ok, err := r.next(it)
			if err != nil {
				return Value{}, err
			}
			if !ok {
				break
			}
			if !started {
				acc, started = x, true
				r.keepRoots(mark, acc)
				continue
			}
			r.keepRoots(mark, acc, x)
			if r.gcDue() {
				r.autoGC()
			}
			if acc, err = r.call(args[0], []Value{acc, x}); err != nil {
				return Value{}, err
			}
			r.hold(acc)
		}
		if !started {
			return Value{}, raise("TypeError", "reduce() of empty iterable with no initial value")
		}
		return acc, nil
	})
	partial := modFn("_functools", "partial", nil)
	partialBuiltin = partial
	builtins[partial].fn = func(r *Runtime, args []Value) (Value, error) {
		return builtins[partial].kw(r, args, nil, nil)
	}
	builtins[partial].kw = func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		return r.partialNew(args, kwn, kwv)
	}
	modFn("_functools", "cmp_to_key", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("cmp_to_key", args, 1, 1); err != nil {
			return Value{}, err
		}
		return r.newCallable(model.KCmpKey, 0, 0, args[0], Value{}, None)
	})
}

func (r *Runtime) isCallable(v Value) bool {
	switch v.Kind {
	case value.KindFunction, model.KBuiltin, model.KType, model.KClass, model.KMeth,
		model.KPartial, model.KCached, model.KCmpKey, model.KGetter, model.KAlias, model.KWeakRef:
		return true
	case model.KDesc:
		return r.descKind(v) == descStatic
	}
	_, ok := r.special(v, "__call__")
	return ok
}

// operatorModule is _operator, the accelerator CPython's operator.py uses when present
// (docs/56 §7.62).
func operatorModule() {
	spec("_operator").accelerator = true
	bin := map[string]bytecode.Op{"add": bytecode.OpPyAdd, "sub": bytecode.OpPySub, "mul": bytecode.OpPyMul,
		"truediv": bytecode.OpPyTrueDiv, "floordiv": bytecode.OpPyFloorDiv, "mod": bytecode.OpPyMod, "pow": bytecode.OpPyPow,
		"lshift": bytecode.OpPyLShift, "rshift": bytecode.OpPyRShift, "and_": bytecode.OpPyAnd, "or_": bytecode.OpPyOr,
		"xor": bytecode.OpPyXor, "concat": bytecode.OpPyAdd, "matmul": bytecode.OpPyMatMul}
	for name, op := range bin {
		modFn("_operator", name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args, 2, 2); err != nil {
				return Value{}, err
			}
			return r.binary(op, args[0], args[1])
		})
	}
	// The in-place forms, as an augmented assignment runs them.
	inplace := map[string]bytecode.Op{"iadd": bytecode.OpPyInPlaceAdd, "isub": bytecode.OpPyInPlaceSub,
		"imul": bytecode.OpPyInPlaceMul, "ior": bytecode.OpPyInPlaceOr, "iand": bytecode.OpPyInPlaceAnd,
		"ixor": bytecode.OpPyInPlaceXor, "iconcat": bytecode.OpPyInPlaceAdd, "imatmul": bytecode.OpPyInPlaceMatMul,
		"itruediv": bytecode.OpPyInPlaceTrueDiv, "ifloordiv": bytecode.OpPyInPlaceFloorDiv, "imod": bytecode.OpPyInPlaceMod,
		"ipow": bytecode.OpPyInPlacePow, "ilshift": bytecode.OpPyInPlaceLShift, "irshift": bytecode.OpPyInPlaceRShift}
	for name, op := range inplace {
		modFn("_operator", name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args, 2, 2); err != nil {
				return Value{}, err
			}
			return r.inPlace(op, args[0], args[1])
		})
	}
	cmp := map[string]bytecode.Op{"lt": bytecode.OpPyLt, "le": bytecode.OpPyLe, "gt": bytecode.OpPyGt,
		"ge": bytecode.OpPyGe, "eq": bytecode.OpPyEq, "ne": bytecode.OpPyNe}
	for name, op := range cmp {
		modFn("_operator", name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args, 2, 2); err != nil {
				return Value{}, err
			}
			return r.cmpValue(op, args[0], args[1])
		})
	}
	modFn("_operator", "_compare_digest", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_compare_digest", args, 2, 2); err != nil {
			return Value{}, err
		}
		return r.compareDigest(args[0], args[1])
	})
	// Fixed-arity functions, each checked before it reads its arguments.
	fixed := func(name string, n int, fn func(r *Runtime, args []Value) (Value, error)) {
		modFn("_operator", name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args, n, n); err != nil {
				return Value{}, err
			}
			return fn(r, args)
		})
	}
	for _, name := range []string{"neg", "pos", "invert", "inv"} {
		dunder := map[string]string{"neg": "__neg__", "pos": "__pos__", "invert": "__invert__", "inv": "__invert__"}[name]
		fixed(name, 1, func(r *Runtime, args []Value) (Value, error) {
			switch dunder {
			case "__neg__":
				return r.neg(args[0])
			case "__invert__":
				return r.invert(args[0])
			}
			return r.unaryPos(args[0])
		})
	}
	fixed("not_", 1, func(r *Runtime, args []Value) (Value, error) {
		t, err := r.truth(args[0])
		return Bool(!t), err
	})
	fixed("truth", 1, func(r *Runtime, args []Value) (Value, error) {
		t, err := r.truth(args[0])
		return Bool(t), err
	})
	fixed("is_", 2, func(r *Runtime, args []Value) (Value, error) { return Bool(args[0] == args[1]), nil })
	fixed("is_not", 2, func(r *Runtime, args []Value) (Value, error) { return Bool(args[0] != args[1]), nil })
	fixed("contains", 2, func(r *Runtime, args []Value) (Value, error) {
		ok, err := r.contains(args[1], args[0])
		return Bool(ok), err
	})
	fixed("getitem", 2, func(r *Runtime, args []Value) (Value, error) { return r.getItem(args[0], args[1]) })
	fixed("setitem", 3, func(r *Runtime, args []Value) (Value, error) {
		return None, r.setItem(args[0], args[1], args[2])
	})
	fixed("delitem", 2, func(r *Runtime, args []Value) (Value, error) { return None, r.delItem(args[0], args[1]) })
	fixed("abs", 1, func(r *Runtime, args []Value) (Value, error) {
		return r.call(Value{Kind: model.KBuiltin, Payload: uint64(globalBuiltins["abs"])}, args)
	})
	fixed("index", 1, func(r *Runtime, args []Value) (Value, error) { return r.indexValue(args[0]) })
	fixed("countOf", 2, func(r *Runtime, args []Value) (Value, error) {
		xs, err := r.items(args[0])
		if err != nil {
			return Value{}, err
		}
		n := 0
		for _, x := range xs {
			if x == args[1] {
				n++
				continue
			}
			eq, err := r.equal(x, args[1])
			if err != nil {
				return Value{}, err
			}
			if eq {
				n++
			}
		}
		return Int(int64(n)), nil
	})
	fixed("indexOf", 2, func(r *Runtime, args []Value) (Value, error) {
		xs, err := r.items(args[0])
		if err != nil {
			return Value{}, err
		}
		for i, x := range xs {
			if x == args[1] {
				return Int(int64(i)), nil
			}
			eq, err := r.equal(x, args[1])
			if err != nil {
				return Value{}, err
			}
			if eq {
				return Int(int64(i)), nil
			}
		}
		return Value{}, raise("ValueError", "sequence.index(x): x not in sequence")
	})
	for name, kind := range map[string]int{"itemgetter": getItem, "attrgetter": getAttr} {
		modFn("_operator", name, func(r *Runtime, args []Value) (Value, error) {
			if len(args) == 0 {
				return Value{}, raise("TypeError", "%s expected 1 argument, got 0", name)
			}
			t, err := r.newTuple(args)
			if err != nil {
				return Value{}, err
			}
			return r.newCallable(model.KGetter, kind, 0, t, None, None)
		})
	}
	mc := modFn("_operator", "methodcaller", nil)
	builtins[mc].fn = func(r *Runtime, args []Value) (Value, error) { return builtins[mc].kw(r, args, nil, nil) }
	builtins[mc].kw = func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) == 0 || r.unwrap(args[0]).Kind != value.KindString {
			return Value{}, raise("TypeError", "method name must be a string")
		}
		t, err := r.newTuple(args)
		if err != nil {
			return Value{}, err
		}
		d, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		for i, k := range kwn {
			if err := r.dictSetStr(mem.Ref(d.Payload), k, kwv[i]); err != nil {
				return Value{}, err
			}
		}
		return r.newCallable(model.KGetter, callMethod, 0, t, d, None)
	}
}

func lazyInit103() {
	functoolsModule()
	operatorModule()
}

func init() { lazyInits = append(lazyInits, lazyInit102, lazyInit103) }
