package runtime

import (
	"math"
	"math/big"
	"strconv"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// itertools is docs/56 §7.79, Modules/itertoolsmodule.c. Its types are builtin types whose values
// are the iterator record (RecTool), so the VM steps them natively, and a class may derive from them
// (the instance carries the record). Each record keeps the state its C object does, so __reduce__
// and __setstate__ round-trip as CPython's do, with 3.12's DeprecationWarning:
//
//	count        n cnt (math.MaxInt64 in slow mode); long_cnt (zero in fast mode), long_step
//	cycle        n index; it (None once exhausted), saved, firstpass
//	repeat       n cnt (-1 forever); element
//	accumulate   it, binop (None for addition), total (zero before the first), initial
//	chain        source (None once exhausted), active (None between iterables)
//	compress     data, selectors
//	dropwhile    n start; func, it          takewhile  n stop; func, it
//	filterfalse  func, it                   starmap    func, it
//	islice       n cnt; it (None once done), next, stop (-1 for none), step
//	zip_longest  n numactive; iterators (None once exhausted), fillvalue
//	product      n stopped; pools, indices, result (None before the first)
//	permutations n stopped; pool, indices, cycles, result, r
//	combinations, combinations_with_replacement  n stopped; pool, indices, result, r
//	pairwise     it (None once done), old (zero before the first)
//	batched      n batch size; it (None once done)
//	groupby      it, keyfunc, tgtkey, currkey, currvalue (zero for NULL), currgrouper
//	_grouper     parent, tgtkey
//	_tee         n index; the data object
//	_tee_dataobject  n numread; it, nextlink (None), values (LINKCELLS slots), running

const teeLinkCells = 57

var itertoolsTypeNames = []string{"accumulate", "batched", "chain", "combinations", "combinations_with_replacement",
	"compress", "count", "cycle", "dropwhile", "filterfalse", "groupby", "islice", "pairwise", "permutations",
	"product", "repeat", "starmap", "takewhile", "zip_longest", "_grouper", "_tee", "_tee_dataobject"}

// typeCtors are the constructors of builtin types made in Go modules, by type id: construct and a
// keyword call of the type run them.
var typeCtors = map[int]int{}

func (r *Runtime) itertoolsPickle() error {
	return r.warn("DeprecationWarning", "Pickle, copy, and deepcopy support will be removed from itertools in Python 3.14.")
}

// itool is the record of an itertools value (or of the instance of a class deriving from one) of
// one of kinds.
func (r *Runtime) itool(v Value, method string, kinds ...int) (mem.Ref, error) {
	if u := r.unwrap(v); u.Kind == model.KIter && r.variant(mem.Ref(u.Payload)) == model.RecTool {
		ref := mem.Ref(u.Payload)
		for _, k := range kinds {
			if r.toolKind(ref) == k {
				return ref, nil
			}
		}
	}
	return 0, raise("TypeError", "descriptor '%s' for 'itertools.%s' objects doesn't apply to a '%s' object", method, toolNames[kinds[0]], r.typeName(v))
}

func (r *Runtime) toolNull(v Value) bool { return v.Kind == 0 }

func (r *Runtime) listVals(l mem.Ref) []Value {
	out := make([]Value, r.listLen(l))
	for i := range out {
		out[i] = r.listAt(l, i)
	}
	return out
}

// ofToolType wraps rec, a fresh record, in an instance when cls derives from its builtin type.
func (r *Runtime) ofToolType(cls Value, rec Value) (Value, error) {
	if cls.Kind == model.KClass {
		r.hold(rec)
		return r.newInstance(cls, rec)
	}
	return rec, nil
}

// noKeywords is _PyArg_NoKeywords for a constructor called on its own type.
func noKeywords(name string, kwn []string) error {
	if len(kwn) > 0 {
		return raise("TypeError", "%s() takes no keyword arguments", name)
	}
	return nil
}

func (r *Runtime) toolTuple(v Value) (Value, error) {
	xs, err := r.items(v)
	if err != nil {
		return Value{}, err
	}
	return r.newTuple(xs)
}

func (r *Runtime) intsList(n int, f func(i int) int) (Value, error) {
	vals := make([]Value, n)
	for i := range vals {
		vals[i] = Int(int64(f(i)))
	}
	return r.newList(vals)
}

func (r *Runtime) intsTuple(l Value) (Value, error) {
	xs := r.listInts(l)
	vals := make([]Value, len(xs))
	for i, x := range xs {
		vals[i] = Int(int64(x))
	}
	return r.newTuple(vals)
}

func (r *Runtime) newTeeData(it Value) (Value, error) {
	vals := make([]Value, teeLinkCells)
	for i := range vals {
		vals[i] = None
	}
	l, err := r.newList(vals)
	if err != nil {
		return Value{}, err
	}
	return r.newTool(toolTeeData, 0, it, None, l, Int(0))
}

// teeFromIterable is tee_fromiterable.
func (r *Runtime) teeFromIterable(iterable Value) (Value, error) {
	it, err := r.getIter(iterable)
	if err != nil {
		return Value{}, err
	}
	if u := r.unwrap(it); u.Kind == model.KIter && r.variant(mem.Ref(u.Payload)) == model.RecTool && r.toolKind(mem.Ref(u.Payload)) == toolTee {
		return r.teeCopy(it)
	}
	r.hold(it)
	data, err := r.newTeeData(it)
	if err != nil {
		return Value{}, err
	}
	return r.newTool(toolTee, 0, data)
}

func (r *Runtime) teeCopy(t Value) (Value, error) {
	ref := mem.Ref(r.unwrap(t).Payload)
	return r.newTool(toolTee, r.toolInt(ref), r.ts(ref, 0))
}

func itertoolsTypes() {
	ctor := func(name string, fn func(r *Runtime, cls Value, args []Value, kwn []string, kwv []Value) (Value, error)) {
		id := typeIDs[name]
		typeModules[name] = "itertools"
		impl := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			return fn(r, typeValue(id), args, kwn, kwv)
		}
		typeCtors[id] = len(builtins)
		builtins = append(builtins, builtin{name: name, fn: func(r *Runtime, args []Value) (Value, error) { return impl(r, args, nil, nil) }, kw: impl})
		if cpythonBaseTypes[name] {
			valueBases[id] = true
		}
	}
	tool := func(r *Runtime, cls Value, kind int, n int64, slots ...Value) (Value, error) {
		v, err := r.newTool(kind, n, slots...)
		if err != nil {
			return Value{}, err
		}
		return r.ofToolType(cls, v)
	}
	iterArg := func(r *Runtime, v Value) (Value, error) {
		it, err := r.getIter(v)
		if err == nil {
			r.hold(it)
		}
		return it, err
	}

	ctor("batched", func(r *Runtime, cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
		a, err := (&clinicParser{"batched", 0, []string{"iterable", "n"}}).unpack(args, kwn, kwv, 2, 2)
		if err != nil {
			return Value{}, err
		}
		n, err := r.clinicSsize(a[1])
		if err != nil {
			return Value{}, err
		}
		if n < 1 {
			return Value{}, raise("ValueError", "n must be at least one")
		}
		it, err := iterArg(r, a[0])
		if err != nil {
			return Value{}, err
		}
		return tool(r, cls, toolBatched, int64(n), it)
	})
	ctor("pairwise", func(r *Runtime, cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
		if err := noKeywords("pairwise", kwn); err != nil {
			return Value{}, err
		}
		if len(args) != 1 {
			return Value{}, checkPositional("pairwise", len(args), 1, 1)
		}
		it, err := iterArg(r, args[0])
		if err != nil {
			return Value{}, err
		}
		return tool(r, cls, toolPairwise, 0, it, Value{})
	})
	ctor("groupby", func(r *Runtime, cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
		a, err := (&clinicParser{"groupby", 0, []string{"iterable", "key"}}).unpack(args, kwn, kwv, 1, 2)
		if err != nil {
			return Value{}, err
		}
		key := None
		if a[1].Kind != 0 {
			key = a[1]
		}
		it, err := iterArg(r, a[0])
		if err != nil {
			return Value{}, err
		}
		return tool(r, cls, toolGroupBy, 0, it, key, Value{}, Value{}, Value{}, None)
	})
	ctor("_grouper", func(r *Runtime, cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
		if err := noKeywords("_grouper", kwn); err != nil {
			return Value{}, err
		}
		if len(args) != 2 {
			return Value{}, checkPositional("_grouper", len(args), 2, 2)
		}
		if u := args[0]; u.Kind != model.KIter || r.variant(mem.Ref(u.Payload)) != model.RecTool || r.toolKind(mem.Ref(u.Payload)) != toolGroupBy {
			return Value{}, raise("TypeError", "_grouper() argument 1 must be itertools.groupby, not %s", r.typeName(args[0]))
		}
		return r.grouperCreate(args[0], args[1])
	})
	ctor("_tee_dataobject", func(r *Runtime, cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
		if err := noKeywords("teedataobject", kwn); err != nil {
			return Value{}, err
		}
		if len(args) != 3 {
			return Value{}, checkPositional("teedataobject", len(args), 3, 3)
		}
		if args[1].Kind != model.KList {
			return Value{}, raise("TypeError", "teedataobject() argument 2 must be list, not %s", r.typeName(args[1]))
		}
		invalid := raise("ValueError", "Invalid arguments")
		values := r.listVals(mem.Ref(args[1].Payload))
		if len(values) > teeLinkCells {
			return Value{}, invalid
		}
		next := args[2]
		if next.Kind != model.KNone && (len(values) != teeLinkCells || next.Kind != model.KIter ||
			r.variant(mem.Ref(next.Payload)) != model.RecTool || r.toolKind(mem.Ref(next.Payload)) != toolTeeData) {
			return Value{}, invalid
		}
		data, err := r.newTeeData(args[0])
		if err != nil {
			return Value{}, err
		}
		ref := mem.Ref(data.Payload)
		for i, v := range values {
			r.listSet(mem.Ref(r.ts(ref, 2).Payload), i, v)
		}
		r.setToolInt(ref, int64(len(values)))
		r.setTS(ref, 1, next)
		return data, nil
	})
	ctor("_tee", func(r *Runtime, cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
		if err := noKeywords("_tee", kwn); err != nil {
			return Value{}, err
		}
		if len(args) != 1 {
			return Value{}, checkPositional("_tee", len(args), 1, 1)
		}
		return r.teeFromIterable(args[0])
	})
	ctor("cycle", func(r *Runtime, cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
		if err := noKeywords("cycle", kwn); err != nil {
			return Value{}, err
		}
		if len(args) != 1 {
			return Value{}, checkPositional("cycle", len(args), 1, 1)
		}
		it, err := iterArg(r, args[0])
		if err != nil {
			return Value{}, err
		}
		saved, err := r.newList(nil)
		if err != nil {
			return Value{}, err
		}
		return tool(r, cls, toolCycle, 0, it, saved, Bool(false))
	})
	for _, c := range []struct {
		name string
		kind int
	}{{"dropwhile", toolDropWhile}, {"takewhile", toolTakeWhile}, {"starmap", toolStarMap}, {"filterfalse", toolFilterFalse}} {
		ctor(c.name, func(r *Runtime, cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
			if err := noKeywords(c.name, kwn); err != nil {
				return Value{}, err
			}
			if len(args) != 2 {
				return Value{}, checkPositional(c.name, len(args), 2, 2)
			}
			it, err := iterArg(r, args[1])
			if err != nil {
				return Value{}, err
			}
			return tool(r, cls, c.kind, 0, args[0], it)
		})
	}
	for _, c := range []struct {
		name string
		kind int
	}{{"combinations", toolCombinations}, {"combinations_with_replacement", toolCombinationsRepl}} {
		ctor(c.name, func(r *Runtime, cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
			a, err := (&clinicParser{c.name, 0, []string{"iterable", "r"}}).unpack(args, kwn, kwv, 2, 2)
			if err != nil {
				return Value{}, err
			}
			rr, err := r.clinicSsize(a[1])
			if err != nil {
				return Value{}, err
			}
			pool, err := r.toolTuple(a[0])
			if err != nil {
				return Value{}, err
			}
			r.hold(pool)
			if rr < 0 {
				return Value{}, raise("ValueError", "r must be non-negative")
			}
			n := r.tupleLen(mem.Ref(pool.Payload))
			repl := c.kind == toolCombinationsRepl
			idx, err := r.intsList(rr, func(i int) int {
				if repl {
					return 0
				}
				return i
			})
			if err != nil {
				return Value{}, err
			}
			stopped := rr > n
			if repl {
				stopped = n == 0 && rr > 0
			}
			return tool(r, cls, c.kind, int64(b2i(stopped)), pool, idx, None, Int(int64(rr)))
		})
	}
	ctor("permutations", func(r *Runtime, cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
		a, err := (&clinicParser{"permutations", 0, []string{"iterable", "r"}}).unpack(args, kwn, kwv, 1, 2)
		if err != nil {
			return Value{}, err
		}
		pool, err := r.toolTuple(a[0])
		if err != nil {
			return Value{}, err
		}
		r.hold(pool)
		n := r.tupleLen(mem.Ref(pool.Payload))
		rr := n
		if robj := a[1]; robj.Kind != 0 && robj.Kind != model.KNone {
			u := r.unwrap(robj)
			if !isIntLike(u) {
				return Value{}, raise("TypeError", "Expected int as r")
			}
			bi := r.bigOf(u)
			if !bi.IsInt64() {
				return Value{}, raise("OverflowError", "Python int too large to convert to C ssize_t")
			}
			rr = int(bi.Int64())
		}
		if rr < 0 {
			return Value{}, raise("ValueError", "r must be non-negative")
		}
		idx, err := r.intsList(n, func(i int) int { return i })
		if err != nil {
			return Value{}, err
		}
		r.hold(idx)
		cyc, err := r.intsList(rr, func(i int) int { return n - i })
		if err != nil {
			return Value{}, err
		}
		return tool(r, cls, toolPermutations, int64(b2i(rr > n)), pool, idx, cyc, None, Int(int64(rr)))
	})
	ctor("accumulate", func(r *Runtime, cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
		a, err := (&clinicParser{"accumulate", 0, []string{"iterable", "func", "initial"}}).unpack(args, kwn, kwv, 1, 2)
		if err != nil {
			return Value{}, err
		}
		it, err := iterArg(r, a[0])
		if err != nil {
			return Value{}, err
		}
		binop, initial := None, None
		if a[1].Kind != 0 {
			binop = a[1]
		}
		if a[2].Kind != 0 {
			initial = a[2]
		}
		return tool(r, cls, toolAccumulate, 0, it, binop, Value{}, initial)
	})
	ctor("compress", func(r *Runtime, cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
		a, err := (&clinicParser{"compress", 0, []string{"data", "selectors"}}).unpack(args, kwn, kwv, 2, 2)
		if err != nil {
			return Value{}, err
		}
		data, err := iterArg(r, a[0])
		if err != nil {
			return Value{}, err
		}
		sel, err := iterArg(r, a[1])
		if err != nil {
			return Value{}, err
		}
		return tool(r, cls, toolCompress, 0, data, sel)
	})
	ctor("count", func(r *Runtime, cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
		a, err := (&clinicParser{"count", 0, []string{"start", "step"}}).unpack(args, kwn, kwv, 0, 2)
		if err != nil {
			return Value{}, err
		}
		cntObj, stepObj := a[0], a[1]
		if cntObj.Kind != 0 && !r.numberCheck(cntObj) || stepObj.Kind != 0 && !r.numberCheck(stepObj) {
			return Value{}, raise("TypeError", "a number is required")
		}
		isLong := func(v Value) bool { return isIntLike(r.unwrap(v)) }
		fast := (cntObj.Kind == 0 || isLong(cntObj)) && (stepObj.Kind == 0 || isLong(stepObj))
		cnt := int64(0)
		if cntObj.Kind != 0 {
			if fast {
				if b := r.bigOf(r.unwrap(cntObj)); b.IsInt64() && b.Int64() != math.MaxInt64 {
					cnt = b.Int64()
				} else {
					fast = false
				}
			}
		} else {
			cntObj = Int(0)
		}
		if stepObj.Kind == 0 {
			stepObj = Int(1)
		}
		if fast {
			if b := r.bigOf(r.unwrap(stepObj)); !b.IsInt64() || b.Int64() != 1 {
				fast = false
			}
		}
		if fast {
			return tool(r, cls, toolCount, cnt, Value{}, stepObj)
		}
		return tool(r, cls, toolCount, math.MaxInt64, cntObj, stepObj)
	})
	ctor("islice", func(r *Runtime, cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
		if err := noKeywords("islice", kwn); err != nil {
			return Value{}, err
		}
		if len(args) < 2 || len(args) > 4 {
			return Value{}, checkPositional("islice", len(args), 2, 4)
		}
		// PyNumber_AsSsize_t(v, OverflowError), any failure as -1.
		ssize := func(v Value) int64 {
			if !r.indexable(v) {
				return -1
			}
			iv, err := r.toIndex(v)
			if err != nil {
				return -1
			}
			if b := r.bigOf(iv); b.IsInt64() {
				return b.Int64()
			}
			return -1
		}
		stopErr := raise("ValueError", "Stop argument for islice() must be None or an integer: 0 <= x <= sys.maxsize.")
		start, stop, step := int64(0), int64(-1), int64(1)
		if len(args) == 2 {
			if args[1].Kind != model.KNone {
				if stop = ssize(args[1]); stop == -1 {
					return Value{}, stopErr
				}
			}
		} else {
			if args[1].Kind != model.KNone {
				start = ssize(args[1])
			}
			if args[2].Kind != model.KNone {
				if stop = ssize(args[2]); stop == -1 {
					return Value{}, stopErr
				}
			}
		}
		if start < 0 || stop < -1 {
			return Value{}, raise("ValueError", "Indices for islice() must be None or an integer: 0 <= x <= sys.maxsize.")
		}
		if len(args) == 4 && args[3].Kind != model.KNone {
			step = ssize(args[3])
		}
		if step < 1 {
			return Value{}, raise("ValueError", "Step for islice() must be a positive integer or None.")
		}
		it, err := iterArg(r, args[0])
		if err != nil {
			return Value{}, err
		}
		return tool(r, cls, toolISlice, 0, it, Int(start), Int(stop), Int(step))
	})
	ctor("product", func(r *Runtime, cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
		repeat := 1
		if len(kwn) > 0 {
			a, err := (&clinicParser{"product", 0, []string{"repeat"}}).unpack(nil, kwn, kwv, 0, 1)
			if err != nil {
				return Value{}, err
			}
			if a[0].Kind != 0 {
				if repeat, err = r.clinicSsize(a[0]); err != nil {
					return Value{}, err
				}
			}
			if repeat < 0 {
				return Value{}, raise("ValueError", "repeat argument cannot be negative")
			}
		}
		nargs := len(args)
		if repeat == 0 {
			nargs = 0
		} else if nargs > 0 && nargs*repeat/repeat != nargs || nargs*repeat > r.opts.MemCap/8 {
			return Value{}, raise("OverflowError", "repeat argument too large")
		}
		pools := make([]Value, 0, nargs*repeat)
		for i := 0; i < nargs; i++ {
			p, err := r.toolTuple(args[i])
			if err != nil {
				return Value{}, err
			}
			r.hold(p)
			pools = append(pools, p)
		}
		for len(pools) < nargs*repeat {
			pools = append(pools, pools[len(pools)-nargs])
		}
		pt, err := r.newTuple(pools)
		if err != nil {
			return Value{}, err
		}
		idx, err := r.intsList(len(pools), func(int) int { return 0 })
		if err != nil {
			return Value{}, err
		}
		return tool(r, cls, toolProduct, 0, pt, idx, None)
	})
	ctor("repeat", func(r *Runtime, cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
		a, err := (&clinicParser{"repeat", 0, []string{"object", "times"}}).unpack(args, kwn, kwv, 1, 2)
		if err != nil {
			return Value{}, err
		}
		cnt := -1
		if a[1].Kind != 0 {
			if cnt, err = r.clinicSsize(a[1]); err != nil {
				return Value{}, err
			}
		}
		if len(args)+len(kwn) == 2 && cnt < 0 {
			cnt = 0
		}
		return tool(r, cls, toolRepeat, int64(cnt), a[0])
	})
	ctor("zip_longest", func(r *Runtime, cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
		fill := None
		if len(kwn) > 0 {
			if len(kwn) != 1 || kwn[0] != "fillvalue" {
				return Value{}, raise("TypeError", "zip_longest() got an unexpected keyword argument")
			}
			fill = kwv[0]
		}
		its := make([]Value, len(args))
		for i, a := range args {
			it, err := iterArg(r, a)
			if err != nil {
				return Value{}, err
			}
			its[i] = it
		}
		l, err := r.newList(its)
		if err != nil {
			return Value{}, err
		}
		return tool(r, cls, toolZipLongest, int64(len(its)), l, fill)
	})
	ctor("chain", func(r *Runtime, cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
		if err := noKeywords("chain", kwn); err != nil {
			return Value{}, err
		}
		t, err := r.newTuple(args)
		if err != nil {
			return Value{}, err
		}
		src, err := r.getIter(t)
		if err != nil {
			return Value{}, err
		}
		return tool(r, cls, toolChain, 0, src, None)
	})
	defType(typeIDs["chain"], "from_iterable", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 2 {
			return Value{}, raise("TypeError", "chain.from_iterable() takes exactly one argument (%d given)", max(len(args)-1, 0))
		}
		src, err := r.getIter(args[1])
		if err != nil {
			return Value{}, err
		}
		v, err := r.newTool(toolChain, 0, src, None)
		if err != nil {
			return Value{}, err
		}
		return r.ofToolType(args[0], v)
	})
	modFn("itertools", "tee", func(r *Runtime, args []Value) (Value, error) {
		if len(args) < 1 || len(args) > 2 {
			return Value{}, checkPositional("tee", len(args), 1, 2)
		}
		n := 2
		if len(args) == 2 {
			var err error
			if n, err = r.clinicSsize(args[1]); err != nil {
				return Value{}, err
			}
		}
		if n < 0 {
			return Value{}, raise("ValueError", "n must be >= 0")
		}
		if n == 0 {
			return r.newTuple(nil)
		}
		it, err := r.getIter(args[0])
		if err != nil {
			return Value{}, err
		}
		r.hold(it)
		// 3.12.3's tee: an iterator with __copy__ is copied as it is, any other through a _tee.
		first := it
		copyFn, err := r.getAttr(it, "__copy__")
		if err != nil {
			if !r.errIs(err, "AttributeError") {
				return Value{}, err
			}
			if first, err = r.teeFromIterable(it); err != nil {
				return Value{}, err
			}
			r.hold(first)
			if copyFn, err = r.getAttr(first, "__copy__"); err != nil {
				return Value{}, err
			}
		}
		r.hold(first, copyFn)
		out := []Value{first}
		for i := 1; i < n; i++ {
			c, err := r.call(copyFn, nil)
			if err != nil {
				return Value{}, err
			}
			r.hold(c)
			out = append(out, c)
		}
		r.hold(out...)
		return r.newTuple(out)
	})

	spec("itertools").consts = func(r *Runtime) ([]moduleConst, error) {
		out := make([]moduleConst, len(itertoolsTypeNames))
		for i, name := range itertoolsTypeNames {
			out[i] = moduleConst{name, typeValue(typeIDs[name])}
		}
		return out, nil
	}

	// Every itertools iterator is its own iterator: a subclass's instance, not its record.
	for _, name := range itertoolsTypeNames {
		if name == "_tee_dataobject" {
			continue
		}
		defType(typeIDs[name], "__iter__", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("__iter__", args, 1, 1); err != nil {
				return Value{}, err
			}
			return args[0], nil
		})
		defType(typeIDs[name], "__next__", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("__next__", args, 1, 1); err != nil {
				return Value{}, err
			}
			v, ok, err := r.next(r.unwrap(args[0]))
			if err == nil && !ok {
				err = raise("StopIteration", "")
			}
			return v, err
		})
	}
	method := func(name, meth string, kinds []int, pickle bool, fn func(r *Runtime, self Value, ref mem.Ref, args []Value) (Value, error)) {
		defType(typeIDs[name], meth, func(r *Runtime, args []Value) (Value, error) {
			if len(args) == 0 {
				return Value{}, raise("TypeError", "descriptor '%s' of 'itertools.%s' object needs an argument", meth, name)
			}
			ref, err := r.itool(args[0], meth, kinds...)
			if err != nil {
				return Value{}, err
			}
			if pickle {
				if err := r.itertoolsPickle(); err != nil {
					return Value{}, err
				}
			}
			return fn(r, args[0], ref, args[1:])
		})
	}
	noArgs := func(meth string, args []Value) error {
		if len(args) != 0 {
			return raise("TypeError", "%s() takes no arguments (%d given)", meth, len(args))
		}
		return nil
	}
	oneArg := func(meth string, args []Value) error {
		if len(args) != 1 {
			return raise("TypeError", "%s() takes exactly one argument (%d given)", meth, len(args))
		}
		return nil
	}
	reduce := func(name string, kinds []int, fn func(r *Runtime, self Value, ref mem.Ref) (Value, error)) {
		method(name, "__reduce__", kinds, true, func(r *Runtime, self Value, ref mem.Ref, args []Value) (Value, error) {
			if err := noArgs("__reduce__", args); err != nil {
				return Value{}, err
			}
			return fn(r, self, ref)
		})
	}
	setstate := func(name string, kinds []int, fn func(r *Runtime, ref mem.Ref, state Value) error) {
		method(name, "__setstate__", kinds, true, func(r *Runtime, self Value, ref mem.Ref, args []Value) (Value, error) {
			if err := oneArg("__setstate__", args); err != nil {
				return Value{}, err
			}
			return None, fn(r, ref, args[0])
		})
	}
	tuple := func(r *Runtime, xs ...Value) (Value, error) {
		r.hold(xs...)
		return r.newTuple(xs)
	}
	stateTuple := func(r *Runtime, state Value) (mem.Ref, error) {
		if r.unwrap(state).Kind != model.KTuple {
			return 0, raise("TypeError", "state is not a tuple")
		}
		return mem.Ref(r.unwrap(state).Payload), nil
	}
	// parseState is PyArg_ParseTuple's count check with no function name.
	parseState := func(r *Runtime, t mem.Ref, lo, hi int) error {
		n := r.tupleLen(t)
		switch {
		case n < lo && lo == hi, n > hi && lo == hi:
			return raise("TypeError", "function takes exactly %d argument%s (%d given)", lo, plural(lo), n)
		case n < lo:
			return raise("TypeError", "function takes at least %d argument%s (%d given)", lo, plural(lo), n)
		case n > hi:
			return raise("TypeError", "function takes at most %d argument%s (%d given)", hi, plural(hi), n)
		}
		return nil
	}
	ssizeState := func(r *Runtime, v Value) (int, error) {
		u := r.unwrap(v)
		if !isIntLike(u) {
			return 0, raise("TypeError", "an integer is required")
		}
		b := r.bigOf(u)
		if !b.IsInt64() {
			return 0, raise("OverflowError", "Python int too large to convert to C ssize_t")
		}
		return int(b.Int64()), nil
	}
	k := func(kinds ...int) []int { return kinds }

	reduce("accumulate", k(toolAccumulate), func(r *Runtime, self Value, ref mem.Ref) (Value, error) {
		cls := r.classOf(self)
		binop := r.ts(ref, 1)
		if init := r.ts(ref, 3); init.Kind != model.KNone {
			first, err := tuple(r, init)
			if err != nil {
				return Value{}, err
			}
			it, err := r.call(typeValue(typeIDs["chain"]), []Value{first, r.ts(ref, 0)})
			if err != nil {
				return Value{}, err
			}
			a, err := tuple(r, it, binop)
			if err != nil {
				return Value{}, err
			}
			return tuple(r, cls, a, None)
		}
		if total := r.ts(ref, 2); total.Kind == model.KNone {
			first, err := tuple(r, total)
			if err != nil {
				return Value{}, err
			}
			it, err := r.call(typeValue(typeIDs["chain"]), []Value{first, r.ts(ref, 0)})
			if err != nil {
				return Value{}, err
			}
			r.hold(it)
			if it, err = r.call(cls, []Value{it, binop}); err != nil {
				return Value{}, err
			}
			a, err := tuple(r, it, Int(1), None)
			if err != nil {
				return Value{}, err
			}
			return tuple(r, typeValue(typeIDs["islice"]), a)
		}
		total := r.ts(ref, 2)
		if r.toolNull(total) {
			total = None
		}
		a, err := tuple(r, r.ts(ref, 0), binop)
		if err != nil {
			return Value{}, err
		}
		return tuple(r, cls, a, total)
	})
	setstate("accumulate", k(toolAccumulate), func(r *Runtime, ref mem.Ref, state Value) error {
		r.setTS(ref, 2, state)
		return nil
	})
	reduce("chain", k(toolChain), func(r *Runtime, self Value, ref mem.Ref) (Value, error) {
		empty, err := r.newTuple(nil)
		if err != nil {
			return Value{}, err
		}
		cls := r.classOf(self)
		src, active := r.ts(ref, 0), r.ts(ref, 1)
		if src.Kind == model.KNone {
			return tuple(r, cls, empty)
		}
		var st Value
		if active.Kind != model.KNone {
			st, err = tuple(r, src, active)
		} else {
			st, err = tuple(r, src)
		}
		if err != nil {
			return Value{}, err
		}
		return tuple(r, cls, empty, st)
	})
	setstate("chain", k(toolChain), func(r *Runtime, ref mem.Ref, state Value) error {
		t, err := stateTuple(r, state)
		if err != nil {
			return err
		}
		if err := parseState(r, t, 1, 2); err != nil {
			return err
		}
		src, active := r.tupleAt(t, 0), None
		if r.tupleLen(t) == 2 {
			active = r.tupleAt(t, 1)
		}
		if !r.isIterator(src) || active.Kind != model.KNone && !r.isIterator(active) {
			return raise("TypeError", "Arguments must be iterators.")
		}
		r.setTS(ref, 0, src)
		r.setTS(ref, 1, active)
		return nil
	})
	for _, c := range []struct {
		name string
		kind int
	}{{"combinations", toolCombinations}, {"combinations_with_replacement", toolCombinationsRepl}} {
		reduce(c.name, k(c.kind), func(r *Runtime, self Value, ref mem.Ref) (Value, error) {
			cls, rr := r.classOf(self), r.ts(ref, 3)
			switch {
			case r.ts(ref, 2).Kind == model.KNone:
				a, err := tuple(r, r.ts(ref, 0), rr)
				if err != nil {
					return Value{}, err
				}
				return tuple(r, cls, a)
			case r.toolInt(ref) != 0:
				empty, err := r.newTuple(nil)
				if err != nil {
					return Value{}, err
				}
				a, err := tuple(r, empty, rr)
				if err != nil {
					return Value{}, err
				}
				return tuple(r, cls, a)
			}
			idx, err := r.intsTuple(r.ts(ref, 1))
			if err != nil {
				return Value{}, err
			}
			r.hold(idx)
			a, err := tuple(r, r.ts(ref, 0), rr)
			if err != nil {
				return Value{}, err
			}
			return tuple(r, cls, a, idx)
		})
		setstate(c.name, k(c.kind), func(r *Runtime, ref mem.Ref, state Value) error {
			rr := int(int64(r.ts(ref, 3).Payload))
			u := r.unwrap(state)
			if u.Kind != model.KTuple || r.tupleLen(mem.Ref(u.Payload)) != rr {
				return raise("ValueError", "invalid arguments")
			}
			pool := mem.Ref(r.ts(ref, 0).Payload)
			n := r.tupleLen(pool)
			idx := make([]int, rr)
			for i := range idx {
				x, err := ssizeState(r, r.tupleAt(mem.Ref(u.Payload), i))
				if err != nil {
					return err
				}
				hi := n - 1
				if c.kind == toolCombinations {
					hi = i + n - rr
				}
				idx[i] = max(min(x, hi), 0)
			}
			r.setListInts(r.ts(ref, 1), idx)
			res, err := r.pick(r.ts(ref, 0), idx)
			if err != nil {
				return err
			}
			r.setTS(ref, 2, res)
			return nil
		})
		method(c.name, "__sizeof__", k(c.kind), false, func(r *Runtime, self Value, ref mem.Ref, args []Value) (Value, error) {
			return Int(56 + 8*int64(r.ts(ref, 3).Payload)), noArgs("__sizeof__", args)
		})
	}
	reduce("compress", k(toolCompress), func(r *Runtime, self Value, ref mem.Ref) (Value, error) {
		a, err := tuple(r, r.ts(ref, 0), r.ts(ref, 1))
		if err != nil {
			return Value{}, err
		}
		return tuple(r, r.classOf(self), a)
	})
	reduce("count", k(toolCount), func(r *Runtime, self Value, ref mem.Ref) (Value, error) {
		var a Value
		var err error
		if r.toolInt(ref) == math.MaxInt64 {
			a, err = tuple(r, r.ts(ref, 0), r.ts(ref, 1))
		} else {
			a, err = tuple(r, Int(r.toolInt(ref)))
		}
		if err != nil {
			return Value{}, err
		}
		return tuple(r, r.classOf(self), a)
	})
	method("count", "__repr__", k(toolCount), false, func(r *Runtime, self Value, ref mem.Ref, args []Value) (Value, error) {
		name := r.className(r.classOf(self))
		if r.toolNull(r.ts(ref, 0)) {
			return r.newStr(name + "(" + strconv.FormatInt(r.toolInt(ref), 10) + ")")
		}
		cnt, err := r.toRepr(r.ts(ref, 0))
		if err != nil {
			return Value{}, err
		}
		step := r.ts(ref, 1)
		if u := r.unwrap(step); isIntLike(u) {
			if b := r.bigOf(u); b.IsInt64() && b.Int64() == 1 {
				return r.newStr(name + "(" + cnt + ")")
			}
		}
		s, err := r.toRepr(step)
		if err != nil {
			return Value{}, err
		}
		return r.newStr(name + "(" + cnt + ", " + s + ")")
	})
	reduce("cycle", k(toolCycle), func(r *Runtime, self Value, ref mem.Ref) (Value, error) {
		cls, saved := r.classOf(self), r.ts(ref, 1)
		if r.ts(ref, 0).Kind == model.KNone {
			it, err := r.getIter(saved)
			if err != nil {
				return Value{}, err
			}
			r.hold(it)
			if i := r.toolInt(ref); i != 0 {
				if _, err := r.callMethod(it, "__setstate__", Int(i)); err != nil {
					return Value{}, err
				}
			}
			a, err := tuple(r, it)
			if err != nil {
				return Value{}, err
			}
			st, err := tuple(r, saved, Bool(true))
			if err != nil {
				return Value{}, err
			}
			return tuple(r, cls, a, st)
		}
		a, err := tuple(r, r.ts(ref, 0))
		if err != nil {
			return Value{}, err
		}
		st, err := tuple(r, saved, r.ts(ref, 2))
		if err != nil {
			return Value{}, err
		}
		return tuple(r, cls, a, st)
	})
	setstate("cycle", k(toolCycle), func(r *Runtime, ref mem.Ref, state Value) error {
		t, err := stateTuple(r, state)
		if err != nil {
			return err
		}
		if err := parseState(r, t, 2, 2); err != nil {
			return err
		}
		saved := r.tupleAt(t, 0)
		if saved.Kind != model.KList {
			return raise("TypeError", "argument 1 must be list, not %s", r.typeName(saved))
		}
		first, err := r.cIntArg(r.tupleAt(t, 1))
		if err != nil {
			return err
		}
		r.setTS(ref, 1, saved)
		r.setTS(ref, 2, Bool(first != 0))
		r.setToolInt(ref, 0)
		return nil
	})
	for _, c := range []struct {
		name string
		kind int
	}{{"dropwhile", toolDropWhile}, {"takewhile", toolTakeWhile}} {
		reduce(c.name, k(c.kind), func(r *Runtime, self Value, ref mem.Ref) (Value, error) {
			a, err := tuple(r, r.ts(ref, 0), r.ts(ref, 1))
			if err != nil {
				return Value{}, err
			}
			return tuple(r, r.classOf(self), a, Int(r.toolInt(ref)))
		})
		setstate(c.name, k(c.kind), func(r *Runtime, ref mem.Ref, state Value) error {
			t, err := r.truth(state)
			if err != nil {
				return err
			}
			r.setToolInt(ref, int64(b2i(t)))
			return nil
		})
	}
	for _, c := range []struct {
		name string
		kind int
	}{{"filterfalse", toolFilterFalse}, {"starmap", toolStarMap}} {
		reduce(c.name, k(c.kind), func(r *Runtime, self Value, ref mem.Ref) (Value, error) {
			a, err := tuple(r, r.ts(ref, 0), r.ts(ref, 1))
			if err != nil {
				return Value{}, err
			}
			return tuple(r, r.classOf(self), a)
		})
	}
	reduce("groupby", k(toolGroupBy), func(r *Runtime, self Value, ref mem.Ref) (Value, error) {
		cls := r.classOf(self)
		a, err := tuple(r, r.ts(ref, 0), r.ts(ref, 1))
		if err != nil {
			return Value{}, err
		}
		tgt, cur, val := r.ts(ref, 2), r.ts(ref, 3), r.ts(ref, 4)
		if !r.toolNull(tgt) && !r.toolNull(cur) && !r.toolNull(val) {
			st, err := tuple(r, cur, val, tgt)
			if err != nil {
				return Value{}, err
			}
			return tuple(r, cls, a, st)
		}
		return tuple(r, cls, a)
	})
	setstate("groupby", k(toolGroupBy), func(r *Runtime, ref mem.Ref, state Value) error {
		t, err := stateTuple(r, state)
		if err != nil {
			return err
		}
		if err := parseState(r, t, 3, 3); err != nil {
			return err
		}
		r.setTS(ref, 3, r.tupleAt(t, 0))
		r.setTS(ref, 4, r.tupleAt(t, 1))
		r.setTS(ref, 2, r.tupleAt(t, 2))
		return nil
	})
	reduce("_grouper", k(toolGrouper), func(r *Runtime, self Value, ref mem.Ref) (Value, error) {
		parent := r.ts(ref, 0)
		if r.ts(mem.Ref(r.unwrap(parent).Payload), 5) != r.unwrap(self) {
			empty, err := r.newTuple(nil)
			if err != nil {
				return Value{}, err
			}
			a, err := tuple(r, empty)
			if err != nil {
				return Value{}, err
			}
			return tuple(r, Value{Kind: model.KBuiltin, Payload: uint64(globalBuiltins["iter"])}, a)
		}
		a, err := tuple(r, parent, r.ts(ref, 1))
		if err != nil {
			return Value{}, err
		}
		return tuple(r, r.classOf(self), a)
	})
	reduce("islice", k(toolISlice), func(r *Runtime, self Value, ref mem.Ref) (Value, error) {
		cls := r.classOf(self)
		if r.ts(ref, 0).Kind == model.KNone {
			l, err := r.newList(nil)
			if err != nil {
				return Value{}, err
			}
			it, err := r.getIter(l)
			if err != nil {
				return Value{}, err
			}
			a, err := tuple(r, it, Int(0))
			if err != nil {
				return Value{}, err
			}
			return tuple(r, cls, a, Int(0))
		}
		stop := r.ts(ref, 2)
		if int64(stop.Payload) == -1 {
			stop = None
		}
		a, err := tuple(r, r.ts(ref, 0), r.ts(ref, 1), stop, r.ts(ref, 3))
		if err != nil {
			return Value{}, err
		}
		return tuple(r, cls, a, Int(r.toolInt(ref)))
	})
	setstate("islice", k(toolISlice), func(r *Runtime, ref mem.Ref, state Value) error {
		n, err := ssizeState(r, state)
		if err != nil {
			return err
		}
		r.setToolInt(ref, int64(n))
		return nil
	})
	reduce("permutations", k(toolPermutations), func(r *Runtime, self Value, ref mem.Ref) (Value, error) {
		cls, rr := r.classOf(self), r.ts(ref, 4)
		switch {
		case r.ts(ref, 3).Kind == model.KNone:
			a, err := tuple(r, r.ts(ref, 0), rr)
			if err != nil {
				return Value{}, err
			}
			return tuple(r, cls, a)
		case r.toolInt(ref) != 0:
			empty, err := r.newTuple(nil)
			if err != nil {
				return Value{}, err
			}
			a, err := tuple(r, empty, rr)
			if err != nil {
				return Value{}, err
			}
			return tuple(r, cls, a)
		}
		idx, err := r.intsTuple(r.ts(ref, 1))
		if err != nil {
			return Value{}, err
		}
		r.hold(idx)
		cyc, err := r.intsTuple(r.ts(ref, 2))
		if err != nil {
			return Value{}, err
		}
		a, err := tuple(r, r.ts(ref, 0), rr)
		if err != nil {
			return Value{}, err
		}
		st, err := tuple(r, idx, cyc)
		if err != nil {
			return Value{}, err
		}
		return tuple(r, cls, a, st)
	})
	setstate("permutations", k(toolPermutations), func(r *Runtime, ref mem.Ref, state Value) error {
		t, err := stateTuple(r, state)
		if err != nil {
			return err
		}
		if err := parseState(r, t, 2, 2); err != nil {
			return err
		}
		ti, tc := r.tupleAt(t, 0), r.tupleAt(t, 1)
		for i, v := range []Value{ti, tc} {
			if v.Kind != model.KTuple {
				return raise("TypeError", "argument %d must be tuple, not %s", i+1, r.typeName(v))
			}
		}
		n, rr := r.tupleLen(mem.Ref(r.ts(ref, 0).Payload)), int(int64(r.ts(ref, 4).Payload))
		if r.tupleLen(mem.Ref(ti.Payload)) != n || r.tupleLen(mem.Ref(tc.Payload)) != rr {
			return raise("ValueError", "invalid arguments")
		}
		idx, cyc := make([]int, n), make([]int, rr)
		for i := range idx {
			x, err := ssizeState(r, r.tupleAt(mem.Ref(ti.Payload), i))
			if err != nil {
				return err
			}
			idx[i] = max(min(x, n-1), 0)
		}
		for i := range cyc {
			x, err := ssizeState(r, r.tupleAt(mem.Ref(tc.Payload), i))
			if err != nil {
				return err
			}
			cyc[i] = max(min(x, n-i), 1)
		}
		r.setListInts(r.ts(ref, 1), idx)
		r.setListInts(r.ts(ref, 2), cyc)
		res, err := r.pick(r.ts(ref, 0), idx[:rr])
		if err != nil {
			return err
		}
		r.setTS(ref, 3, res)
		return nil
	})
	method("permutations", "__sizeof__", k(toolPermutations), false, func(r *Runtime, self Value, ref mem.Ref, args []Value) (Value, error) {
		n := r.tupleLen(mem.Ref(r.ts(ref, 0).Payload))
		return Int(64 + 8*int64(n) + 8*int64(r.ts(ref, 4).Payload)), noArgs("__sizeof__", args)
	})
	reduce("product", k(toolProduct), func(r *Runtime, self Value, ref mem.Ref) (Value, error) {
		cls := r.classOf(self)
		switch {
		case r.toolInt(ref) != 0:
			empty, err := r.newTuple(nil)
			if err != nil {
				return Value{}, err
			}
			a, err := tuple(r, empty)
			if err != nil {
				return Value{}, err
			}
			return tuple(r, cls, a)
		case r.ts(ref, 2).Kind == model.KNone:
			return tuple(r, cls, r.ts(ref, 0))
		}
		idx, err := r.intsTuple(r.ts(ref, 1))
		if err != nil {
			return Value{}, err
		}
		return tuple(r, cls, r.ts(ref, 0), idx)
	})
	setstate("product", k(toolProduct), func(r *Runtime, ref mem.Ref, state Value) error {
		pools := mem.Ref(r.ts(ref, 0).Payload)
		n := r.tupleLen(pools)
		u := r.unwrap(state)
		if u.Kind != model.KTuple || r.tupleLen(mem.Ref(u.Payload)) != n {
			return raise("ValueError", "invalid arguments")
		}
		idx := make([]int, n)
		for i := range idx {
			x, err := ssizeState(r, r.tupleAt(mem.Ref(u.Payload), i))
			if err != nil {
				return err
			}
			size := r.tupleLen(mem.Ref(r.tupleAt(pools, i).Payload))
			if size == 0 {
				r.setToolInt(ref, 1)
				return nil
			}
			idx[i] = max(min(x, size-1), 0)
		}
		r.setListInts(r.ts(ref, 1), idx)
		vals := make([]Value, n)
		for i := range vals {
			vals[i] = r.tupleAt(mem.Ref(r.tupleAt(pools, i).Payload), idx[i])
		}
		res, err := r.newTuple(vals)
		if err != nil {
			return err
		}
		r.setTS(ref, 2, res)
		return nil
	})
	method("product", "__sizeof__", k(toolProduct), false, func(r *Runtime, self Value, ref mem.Ref, args []Value) (Value, error) {
		return Int(48 + 8*int64(r.tupleLen(mem.Ref(r.ts(ref, 0).Payload)))), noArgs("__sizeof__", args)
	})
	reduce("repeat", k(toolRepeat), func(r *Runtime, self Value, ref mem.Ref) (Value, error) {
		var a Value
		var err error
		if cnt := r.toolInt(ref); cnt >= 0 {
			a, err = tuple(r, r.ts(ref, 0), Int(cnt))
		} else {
			a, err = tuple(r, r.ts(ref, 0))
		}
		if err != nil {
			return Value{}, err
		}
		return tuple(r, r.classOf(self), a)
	})
	method("repeat", "__repr__", k(toolRepeat), false, func(r *Runtime, self Value, ref mem.Ref, args []Value) (Value, error) {
		el, err := r.toRepr(r.ts(ref, 0))
		if err != nil {
			return Value{}, err
		}
		name := r.className(r.classOf(self))
		if cnt := r.toolInt(ref); cnt != -1 {
			return r.newStr(name + "(" + el + ", " + strconv.FormatInt(cnt, 10) + ")")
		}
		return r.newStr(name + "(" + el + ")")
	})
	method("repeat", "__length_hint__", k(toolRepeat), false, func(r *Runtime, self Value, ref mem.Ref, args []Value) (Value, error) {
		if err := noArgs("__length_hint__", args); err != nil {
			return Value{}, err
		}
		if cnt := r.toolInt(ref); cnt != -1 {
			return Int(cnt), nil
		}
		return Value{}, raise("TypeError", "len() of unsized object")
	})
	reduce("zip_longest", k(toolZipLongest), func(r *Runtime, self Value, ref mem.Ref) (Value, error) {
		its := r.listVals(mem.Ref(r.ts(ref, 0).Payload))
		for i, it := range its {
			if it.Kind == model.KNone {
				empty, err := r.newTuple(nil)
				if err != nil {
					return Value{}, err
				}
				its[i] = empty
				r.hold(empty)
			}
		}
		a, err := tuple(r, its...)
		if err != nil {
			return Value{}, err
		}
		return tuple(r, r.classOf(self), a, r.ts(ref, 1))
	})
	setstate("zip_longest", k(toolZipLongest), func(r *Runtime, ref mem.Ref, state Value) error {
		r.setTS(ref, 1, state)
		return nil
	})
	reduce("_tee", k(toolTee), func(r *Runtime, self Value, ref mem.Ref) (Value, error) {
		empty, err := r.newTuple(nil)
		if err != nil {
			return Value{}, err
		}
		a, err := tuple(r, empty)
		if err != nil {
			return Value{}, err
		}
		st, err := tuple(r, r.ts(ref, 0), Int(r.toolInt(ref)))
		if err != nil {
			return Value{}, err
		}
		return tuple(r, r.classOf(self), a, st)
	})
	setstate("_tee", k(toolTee), func(r *Runtime, ref mem.Ref, state Value) error {
		t, err := stateTuple(r, state)
		if err != nil {
			return err
		}
		if err := parseState(r, t, 2, 2); err != nil {
			return err
		}
		data := r.tupleAt(t, 0)
		if data.Kind != model.KIter || r.variant(mem.Ref(data.Payload)) != model.RecTool || r.toolKind(mem.Ref(data.Payload)) != toolTeeData {
			return raise("TypeError", "argument 1 must be itertools._tee_dataobject, not %s", r.typeName(data))
		}
		index, err := r.cIntArg(r.tupleAt(t, 1))
		if err != nil {
			return err
		}
		if index < 0 || index > teeLinkCells {
			return raise("ValueError", "Index out of range")
		}
		r.setTS(ref, 0, data)
		r.setToolInt(ref, int64(index))
		return nil
	})
	method("_tee", "__copy__", k(toolTee), false, func(r *Runtime, self Value, ref mem.Ref, args []Value) (Value, error) {
		if err := noArgs("__copy__", args); err != nil {
			return Value{}, err
		}
		return r.teeCopy(self)
	})
	reduce("_tee_dataobject", k(toolTeeData), func(r *Runtime, self Value, ref mem.Ref) (Value, error) {
		vals := r.listVals(mem.Ref(r.ts(ref, 2).Payload))[:r.toolInt(ref)]
		l, err := r.newList(vals)
		if err != nil {
			return Value{}, err
		}
		a, err := tuple(r, r.ts(ref, 0), l, r.ts(ref, 1))
		if err != nil {
			return Value{}, err
		}
		return tuple(r, r.classOf(self), a)
	})
}

// grouperCreate is _grouper_create: the parent's current group.
func (r *Runtime) grouperCreate(parent, tgtkey Value) (Value, error) {
	g, err := r.newTool(toolGrouper, 0, parent, tgtkey)
	if err != nil {
		return Value{}, err
	}
	r.setTS(mem.Ref(r.unwrap(parent).Payload), 5, g)
	return g, nil
}

// groupbyStep is groupby_step.
func (r *Runtime) groupbyStep(ref mem.Ref) (bool, error) {
	v, ok, err := r.next(r.ts(ref, 0))
	if !ok || err != nil {
		return false, err
	}
	key := v
	if fn := r.ts(ref, 1); fn.Kind != model.KNone {
		r.hold(v)
		if key, err = r.call(fn, []Value{v}); err != nil {
			return false, err
		}
	}
	r.setTS(ref, 4, v)
	r.setTS(ref, 3, key)
	return true, nil
}

// nextItertool steps an itertools iterator: its next item, false once it is exhausted.
func (r *Runtime) nextItertool(ref mem.Ref) (Value, bool, error) {
	stop := func(err error) (Value, bool, error) { return Value{}, false, err }
	yield := func(v Value, err error) (Value, bool, error) { return v, err == nil, err }
	switch r.toolKind(ref) {
	case toolCount:
		if cnt := r.toolInt(ref); cnt != math.MaxInt64 {
			r.setToolInt(ref, cnt+1)
			return Int(cnt), true, nil
		}
		cur := r.ts(ref, 0)
		if r.toolNull(cur) {
			v, err := r.newBig(big.NewInt(math.MaxInt64))
			if err != nil {
				return stop(err)
			}
			cur = v
		}
		r.hold(cur)
		nxt, err := r.binary(bytecode.OpPyAdd, cur, r.ts(ref, 1))
		if err != nil {
			return stop(err)
		}
		r.setTS(ref, 0, nxt)
		return cur, true, nil
	case toolCycle:
		if it := r.ts(ref, 0); it.Kind != model.KNone {
			x, ok, err := r.next(it)
			if err != nil {
				return stop(err)
			}
			if ok {
				if truthyBool(r.ts(ref, 2)) {
					return x, true, nil
				}
				return yield(x, r.listAppend(mem.Ref(r.ts(ref, 1).Payload), x))
			}
			r.setTS(ref, 0, None)
		}
		saved := mem.Ref(r.ts(ref, 1).Payload)
		n := r.listLen(saved)
		if n == 0 {
			return stop(nil)
		}
		i := int(r.toolInt(ref))
		x := r.listAt(saved, i)
		if i+1 >= n {
			i = -1
		}
		r.setToolInt(ref, int64(i+1))
		return x, true, nil
	case toolRepeat:
		left := r.toolInt(ref)
		if left == 0 {
			return stop(nil)
		}
		if left > 0 {
			r.setToolInt(ref, left-1)
		}
		return r.ts(ref, 0), true, nil
	case toolAccumulate:
		if init := r.ts(ref, 3); init.Kind != model.KNone {
			r.setTS(ref, 2, init)
			r.setTS(ref, 3, None)
			return init, true, nil
		}
		x, ok, err := r.next(r.ts(ref, 0))
		if !ok || err != nil {
			return stop(err)
		}
		total := r.ts(ref, 2)
		if r.toolNull(total) {
			r.setTS(ref, 2, x)
			return x, true, nil
		}
		r.hold(x)
		var nt Value
		if fn := r.ts(ref, 1); fn.Kind == model.KNone {
			nt, err = r.binary(bytecode.OpPyAdd, total, x)
		} else {
			nt, err = r.call(fn, []Value{total, x})
		}
		if err != nil {
			return stop(err)
		}
		r.setTS(ref, 2, nt)
		return nt, true, nil
	case toolChain:
		mark := len(r.roots)
		for r.ts(ref, 0).Kind != model.KNone {
			r.loopPoint(mark)
			if r.ts(ref, 1).Kind == model.KNone {
				src, ok, err := r.next(r.ts(ref, 0))
				if !ok || err != nil {
					r.setTS(ref, 0, None)
					return stop(err)
				}
				r.hold(src)
				it, err := r.getIter(src)
				if err != nil {
					r.setTS(ref, 0, None)
					return stop(err)
				}
				r.setTS(ref, 1, it)
			}
			x, ok, err := r.next(r.ts(ref, 1))
			if ok || err != nil {
				return x, ok, err
			}
			r.setTS(ref, 1, None)
		}
		return stop(nil)
	case toolCompress:
		mark := len(r.roots)
		for {
			r.loopPoint(mark)
			d, ok, err := r.next(r.ts(ref, 0))
			if !ok || err != nil {
				return stop(err)
			}
			r.hold(d)
			s, ok, err := r.next(r.ts(ref, 1))
			if !ok || err != nil {
				return stop(err)
			}
			if t, err := r.truth(s); err != nil || t {
				return yield(d, err)
			}
		}
	case toolDropWhile:
		mark := len(r.roots)
		for {
			r.loopPoint(mark)
			x, ok, err := r.next(r.ts(ref, 1))
			if !ok || err != nil {
				return stop(err)
			}
			if r.toolInt(ref) == 1 {
				return x, true, nil
			}
			r.hold(x)
			good, err := r.call(r.ts(ref, 0), []Value{x})
			if err != nil {
				return stop(err)
			}
			t, err := r.truth(good)
			if err != nil {
				return stop(err)
			}
			if !t {
				r.setToolInt(ref, 1)
				return x, true, nil
			}
		}
	case toolTakeWhile:
		if r.toolInt(ref) == 1 {
			return stop(nil)
		}
		x, ok, err := r.next(r.ts(ref, 1))
		if !ok || err != nil {
			return stop(err)
		}
		r.hold(x)
		good, err := r.call(r.ts(ref, 0), []Value{x})
		if err != nil {
			return stop(err)
		}
		t, err := r.truth(good)
		if err != nil {
			return stop(err)
		}
		if t {
			return x, true, nil
		}
		r.setToolInt(ref, 1)
		return stop(nil)
	case toolFilterFalse:
		mark := len(r.roots)
		for {
			r.loopPoint(mark)
			x, ok, err := r.next(r.ts(ref, 1))
			if !ok || err != nil {
				return stop(err)
			}
			test := x
			if fn := r.ts(ref, 0); fn.Kind != model.KNone {
				r.hold(x)
				if test, err = r.call(fn, []Value{x}); err != nil {
					return stop(err)
				}
			}
			t, err := r.truth(test)
			if err != nil {
				return stop(err)
			}
			if !t {
				return x, true, nil
			}
		}
	case toolStarMap:
		x, ok, err := r.next(r.ts(ref, 1))
		if !ok || err != nil {
			return stop(err)
		}
		args, err := r.items(x)
		if err != nil {
			return stop(err)
		}
		return yield(r.call(r.ts(ref, 0), args))
	case toolISlice:
		it := r.ts(ref, 0)
		if it.Kind == model.KNone {
			return stop(nil)
		}
		empty := func(err error) (Value, bool, error) {
			r.setTS(ref, 0, None)
			return stop(err)
		}
		stopAt := int64(r.ts(ref, 2).Payload)
		for r.toolInt(ref) < int64(r.ts(ref, 1).Payload) {
			if _, ok, err := r.next(it); !ok || err != nil {
				return empty(err)
			}
			r.setToolInt(ref, r.toolInt(ref)+1)
		}
		if stopAt != -1 && r.toolInt(ref) >= stopAt {
			return empty(nil)
		}
		x, ok, err := r.next(it)
		if !ok || err != nil {
			return empty(err)
		}
		r.setToolInt(ref, r.toolInt(ref)+1)
		old := int64(r.ts(ref, 1).Payload)
		nxt := old + int64(r.ts(ref, 3).Payload)
		if nxt < old || stopAt != -1 && nxt > stopAt {
			nxt = stopAt
		}
		r.setTS(ref, 1, Int(nxt))
		return x, true, nil
	case toolZipLongest:
		its := mem.Ref(r.ts(ref, 0).Payload)
		size := r.listLen(its)
		if size == 0 || r.toolInt(ref) == 0 {
			return stop(nil)
		}
		vals := make([]Value, size)
		for i := range vals {
			it := r.listAt(its, i)
			if it.Kind == model.KNone {
				vals[i] = r.ts(ref, 1)
				continue
			}
			x, ok, err := r.next(it)
			if !ok {
				active := r.toolInt(ref) - 1
				r.setToolInt(ref, active)
				if active == 0 || err != nil {
					r.setToolInt(ref, 0)
					return stop(err)
				}
				x = r.ts(ref, 1)
				r.listSet(its, i, None)
			}
			r.hold(x)
			vals[i] = x
		}
		return yield(r.newTuple(vals))
	case toolProduct:
		if r.toolInt(ref) != 0 {
			return stop(nil)
		}
		pools := mem.Ref(r.ts(ref, 0).Payload)
		n := r.tupleLen(pools)
		idx := r.listInts(r.ts(ref, 1))
		if r.ts(ref, 2).Kind != model.KNone {
			i := n - 1
			for ; i >= 0; i-- {
				if idx[i]++; idx[i] < r.tupleLen(mem.Ref(r.tupleAt(pools, i).Payload)) {
					break
				}
				idx[i] = 0
			}
			if i < 0 {
				r.setToolInt(ref, 1)
				return stop(nil)
			}
			r.setListInts(r.ts(ref, 1), idx)
		} else {
			for i := 0; i < n; i++ {
				if r.tupleLen(mem.Ref(r.tupleAt(pools, i).Payload)) == 0 {
					r.setToolInt(ref, 1)
					return stop(nil)
				}
			}
		}
		vals := make([]Value, n)
		for i := range vals {
			vals[i] = r.tupleAt(mem.Ref(r.tupleAt(pools, i).Payload), idx[i])
		}
		res, err := r.newTuple(vals)
		if err != nil {
			return stop(err)
		}
		r.setTS(ref, 2, res)
		return res, true, nil
	case toolCombinations, toolCombinationsRepl:
		if r.toolInt(ref) != 0 {
			return stop(nil)
		}
		pool := r.ts(ref, 0)
		n := r.tupleLen(mem.Ref(pool.Payload))
		idx := r.listInts(r.ts(ref, 1))
		rr := len(idx)
		if r.ts(ref, 2).Kind != model.KNone {
			repl := r.toolKind(ref) == toolCombinationsRepl
			i := rr - 1
			for ; i >= 0; i-- {
				if repl && idx[i] != n-1 || !repl && idx[i] != i+n-rr {
					break
				}
			}
			if i < 0 {
				r.setToolInt(ref, 1)
				return stop(nil)
			}
			if repl {
				v := idx[i] + 1
				for j := i; j < rr; j++ {
					idx[j] = v
				}
			} else {
				idx[i]++
				for j := i + 1; j < rr; j++ {
					idx[j] = idx[j-1] + 1
				}
			}
			r.setListInts(r.ts(ref, 1), idx)
		}
		res, err := r.pick(pool, idx)
		if err != nil {
			return stop(err)
		}
		r.setTS(ref, 2, res)
		return res, true, nil
	case toolPermutations:
		if r.toolInt(ref) != 0 {
			return stop(nil)
		}
		pool := r.ts(ref, 0)
		n, rr := r.tupleLen(mem.Ref(pool.Payload)), int(int64(r.ts(ref, 4).Payload))
		idx, cyc := r.listInts(r.ts(ref, 1)), r.listInts(r.ts(ref, 2))
		if r.ts(ref, 3).Kind != model.KNone {
			if n == 0 {
				r.setToolInt(ref, 1)
				return stop(nil)
			}
			i := rr - 1
			for ; i >= 0; i-- {
				if cyc[i]--; cyc[i] == 0 {
					moved := idx[i]
					copy(idx[i:], idx[i+1:])
					idx[n-1] = moved
					cyc[i] = n - i
					continue
				}
				j := cyc[i]
				idx[i], idx[n-j] = idx[n-j], idx[i]
				break
			}
			r.setListInts(r.ts(ref, 1), idx)
			r.setListInts(r.ts(ref, 2), cyc)
			if i < 0 {
				r.setToolInt(ref, 1)
				return stop(nil)
			}
		}
		res, err := r.pick(pool, idx[:rr])
		if err != nil {
			return stop(err)
		}
		r.setTS(ref, 3, res)
		return res, true, nil
	case toolPairwise:
		it := r.ts(ref, 0)
		if it.Kind == model.KNone {
			return stop(nil)
		}
		old := r.ts(ref, 1)
		if r.toolNull(old) {
			x, ok, err := r.next(it)
			if !ok || err != nil {
				r.setTS(ref, 0, None)
				return stop(err)
			}
			old = x
			r.setTS(ref, 1, old)
		}
		r.hold(old)
		nw, ok, err := r.next(it)
		if !ok || err != nil {
			r.setTS(ref, 0, None)
			r.setTS(ref, 1, Value{})
			return stop(err)
		}
		r.hold(nw)
		res, err := r.newTuple([]Value{old, nw})
		if err != nil {
			return stop(err)
		}
		r.setTS(ref, 1, nw)
		return res, true, nil
	case toolBatched:
		it := r.ts(ref, 0)
		if it.Kind == model.KNone {
			return stop(nil)
		}
		var vals []Value
		for int64(len(vals)) < r.toolInt(ref) {
			x, ok, err := r.next(it)
			if err != nil {
				r.setTS(ref, 0, None)
				return stop(err)
			}
			if !ok {
				break
			}
			r.hold(x)
			vals = append(vals, x)
		}
		if len(vals) == 0 {
			r.setTS(ref, 0, None)
			return stop(nil)
		}
		return yield(r.newTuple(vals))
	case toolGroupBy:
		r.setTS(ref, 5, None)
		for {
			cur, tgt := r.ts(ref, 3), r.ts(ref, 2)
			if !r.toolNull(cur) {
				if r.toolNull(tgt) {
					break
				}
				eq, err := r.equal(tgt, cur)
				if err != nil {
					return stop(err)
				}
				if !eq {
					break
				}
			}
			if ok, err := r.groupbyStep(ref); !ok || err != nil {
				return stop(err)
			}
		}
		key := r.ts(ref, 3)
		r.setTS(ref, 2, key)
		self := Value{Kind: model.KIter, Payload: uint64(ref)}
		g, err := r.grouperCreate(self, key)
		if err != nil {
			return stop(err)
		}
		r.hold(g)
		return yield(r.newTuple([]Value{key, g}))
	case toolGrouper:
		parent := mem.Ref(r.unwrap(r.ts(ref, 0)).Payload)
		if r.ts(parent, 5) != (Value{Kind: model.KIter, Payload: uint64(ref)}) {
			return stop(nil)
		}
		if r.toolNull(r.ts(parent, 4)) {
			if ok, err := r.groupbyStep(parent); !ok || err != nil {
				return stop(err)
			}
		}
		eq, err := r.equal(r.ts(ref, 1), r.ts(parent, 3))
		if err != nil || !eq {
			return stop(err)
		}
		v := r.ts(parent, 4)
		r.setTS(parent, 4, Value{})
		r.setTS(parent, 3, Value{})
		return v, true, nil
	case toolTee:
		idx := r.toolInt(ref)
		data := r.ts(ref, 0)
		if idx >= teeLinkCells {
			dref := mem.Ref(data.Payload)
			next := r.ts(dref, 1)
			if next.Kind == model.KNone {
				var err error
				if next, err = r.newTeeData(r.ts(dref, 0)); err != nil {
					return stop(err)
				}
				r.setTS(dref, 1, next)
			}
			data, idx = next, 0
			r.setTS(ref, 0, data)
			r.setToolInt(ref, 0)
		}
		dref := mem.Ref(data.Payload)
		vals := mem.Ref(r.ts(dref, 2).Payload)
		if idx < r.toolInt(dref) {
			r.setToolInt(ref, idx+1)
			return r.listAt(vals, int(idx)), true, nil
		}
		if int64(r.ts(dref, 3).Payload) != 0 {
			return stop(raise("RuntimeError", "cannot re-enter the tee iterator"))
		}
		r.setTS(dref, 3, Int(1))
		x, ok, err := r.next(r.ts(dref, 0))
		r.setTS(dref, 3, Int(0))
		if !ok || err != nil {
			return stop(err)
		}
		r.listSet(vals, int(idx), x)
		r.setToolInt(dref, r.toolInt(dref)+1)
		r.setToolInt(ref, idx+1)
		return x, true, nil
	case toolTeeData:
		return stop(raise("TypeError", "'itertools._tee_dataobject' object is not an iterator"))
	}
	return stop(nil)
}
