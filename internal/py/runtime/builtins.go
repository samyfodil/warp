package runtime

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	goruntime "runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/unicodedb"
	"github.com/samyfodil/warp/internal/value"
)

// A builtin is a module-level function or a method of a builtin type; a method gets its receiver as
// args[0]. Its id is its index in builtins, the payload of a KBuiltin value.
type builtin struct {
	name  string
	owner uint64 // the receiver's kind for a method, 0 for a function
	fn    func(r *Runtime, args []Value) (Value, error)
	kw    func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) // nil: no keywords
	// instSelf keeps an instance of a builtin subclass as self (valueSelf leaves it): the method
	// returns that instance itself, as str.partition does when the separator is absent.
	instSelf bool
}

var builtins []builtin

// ownerType marks a method of a builtin type reached through a class's MRO (typeMethods).
const ownerType = 1

// globalBuiltins maps a module-level builtin's name to its id; methods maps "kind.name".
var (
	globalBuiltins = map[string]int{}
	methods        = map[methodKey]int{}
	typeMethods    = map[typeKey]int{}
	builtinAttrs   = map[builtinAttr]int{}
)

// methodKey names a method of a value kind; typeKey one of a builtin type id.
type methodKey struct {
	kind uint64
	name string
}

type typeKey struct {
	t    int
	name string
}

// builtinAttr names a function hanging off a builtin, as itertools.chain.from_iterable does.
type builtinAttr struct {
	id   int
	name string
}

// defType defines a method of a builtin type, which a class's instances inherit.
func defType(typeID int, name string, fn func(r *Runtime, args []Value) (Value, error)) {
	typeMethods[typeKey{typeID, name}] = len(builtins)
	builtins = append(builtins, builtin{name: name, owner: ownerType, fn: fn})
}

func def(name string, owner uint64, fn func(r *Runtime, args []Value) (Value, error)) {
	id := len(builtins)
	builtins = append(builtins, builtin{name: name, owner: owner, fn: fn})
	if owner == 0 {
		globalBuiltins[name] = id
	} else {
		methods[methodKey{owner, name}] = id
	}
}

// unpackTuple is PyArg_UnpackTuple(args, name, lo, hi)'s check of how many arguments there are.
func unpackTuple(name string, args []Value, lo, hi int) error {
	if len(args) < lo {
		return raise("TypeError", "%s expected at least %d argument%s, got %d", name, lo, plural(lo), len(args))
	}
	if len(args) > hi {
		return raise("TypeError", "%s expected at most %d argument%s, got %d", name, hi, plural(hi), len(args))
	}
	return nil
}

func arity(name string, args []Value, lo, hi int) error {
	if len(args) >= lo && len(args) <= hi {
		return nil
	}
	// PyArg_ParseTuple's message.
	how, n := "exactly", lo
	switch {
	case lo == hi:
	case len(args) < lo:
		how = "at least"
	default:
		how, n = "at most", hi
	}
	return raise("TypeError", "%s() takes %s %d argument%s (%d given)", name, how, n, plural(n), len(args))
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func lazyInit8() {
	// print writes through sys.stdout (io_open.go).
	def("print", 0, nil)
	def("len", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("len", args, 1, 1); err != nil {
			return Value{}, err
		}
		n, err := r.length(args[0])
		if err == nil && args[0].Kind == model.KObj && r.keepsStrLen(args[0]) {
			r.noteLenPlan(args[0])
		}
		return Int(int64(n)), err
	})
	def("range", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("range", args, 1, 3); err != nil {
			return Value{}, err
		}
		return r.makeRange(args)
	})
	def("list", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("list", args, 0, 1); err != nil {
			return Value{}, err
		}
		if len(args) == 0 {
			return r.newList(nil)
		}
		xs, err := r.items(args[0])
		if err != nil {
			return Value{}, err
		}
		return r.newList(xs)
	})
	def("tuple", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("tuple", args, 0, 1); err != nil {
			return Value{}, err
		}
		if len(args) == 0 {
			return r.newTuple(nil)
		}
		if args[0].Kind == model.KTuple {
			return args[0], nil
		}
		xs, err := r.items(args[0])
		if err != nil {
			return Value{}, err
		}
		return r.newTuple(xs)
	})
	def("dict", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("dict", args, 0, 1); err != nil {
			return Value{}, err
		}
		d, err := r.newDict()
		if err != nil || len(args) == 0 {
			return d, err
		}
		return d, r.update(mem.Ref(d.Payload), args[0])
	})
	def("hash", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("hash", args, 1, 1); err != nil {
			return Value{}, err
		}
		h, err := r.hash(args[0])
		if err != nil {
			return Value{}, err
		}
		return r.newBig(new(big.Int).SetInt64(int64(h)))
	})
	def("callable", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("callable", args, 1, 1); err != nil {
			return Value{}, err
		}
		return Bool(r.isCallable(args[0])), nil
	})
	def("isinstance", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("isinstance", args, 2, 2); err != nil {
			return Value{}, err
		}
		ok, err := r.isinstance(args[0], args[1])
		return Bool(ok), err
	})
	def("issubclass", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("issubclass", args, 2, 2); err != nil {
			return Value{}, err
		}
		ok, err := r.issubclass(args[0], args[1])
		return Bool(ok), err
	})
	def("frozenset", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("frozenset", args, 0, 1); err != nil {
			return Value{}, err
		}
		if len(args) == 1 && args[0].Kind == model.KFrozenSet {
			return args[0], nil
		}
		var s Value
		var err error
		if len(args) == 0 {
			s, err = r.newSet()
		} else {
			s, err = r.makeSet(args[0])
		}
		s.Kind = model.KFrozenSet
		return s, err
	})
	def("set", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("set", args, 0, 1); err != nil {
			return Value{}, err
		}
		if len(args) == 0 {
			return r.newSet()
		}
		return r.makeSet(args[0])
	})
	def("enumerate", 0, func(r *Runtime, args []Value) (Value, error) { return r.enumerateCall(args, nil, nil) })
	def("zip", 0, nil)
	setKw(globalBuiltins["zip"], "zip", []string{"strict"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		strict := false
		if v, ok := kw["strict"]; ok {
			t, err := r.truth(v)
			if err != nil {
				return Value{}, err
			}
			strict = t
		}
		return r.zip(args, strict)
	})
	def("reversed", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("reversed", args, 1, 1); err != nil {
			return Value{}, err
		}
		return r.reversed(args[0])
	})
	def("iter", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("iter", args, 1, 2); err != nil {
			return Value{}, err
		}
		if len(args) == 2 {
			if !r.isCallable(args[0]) {
				return Value{}, raise("TypeError", "iter(object, sentinel): object must be callable")
			}
			return r.newTool(toolCallIter, 0, args[0], args[1])
		}
		return r.getIter(args[0])
	})
	def("next", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("next", args, 1, 2); err != nil {
			return Value{}, err
		}
		if args[0].Kind == model.KGen {
			v, done, err := r.resume(args[0], None, nil)
			if done && err == nil && len(args) == 2 {
				return args[1], nil
			}
			return r.genFinish(v, done, err)
		}
		v, ok, err := r.next(args[0])
		switch {
		case err != nil:
			return Value{}, err
		case ok:
			return v, nil
		case len(args) == 2:
			return args[1], nil
		}
		return Value{}, raise("StopIteration", "")
	})
	for _, all := range []bool{false, true} {
		name := "any"
		if all {
			name = "all"
		}
		def(name, 0, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args, 1, 1); err != nil {
				return Value{}, err
			}
			it, err := r.getIter(args[0])
			if err != nil {
				return Value{}, err
			}
			for {
				x, ok, err := r.next(it)
				if err != nil || !ok {
					return Bool(all), err
				}
				t, err := r.truth(x)
				if err != nil {
					return Value{}, err
				}
				if t != all {
					return Bool(!all), nil
				}
			}
		})
	}
	def("str", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("str", args, 0, 1); err != nil {
			return Value{}, err
		}
		if len(args) == 0 {
			return r.newStr("")
		}
		if args[0].Kind == value.KindString {
			return args[0], nil
		}
		return r.textOf(args[0], "__str__", false)
	})
	def("repr", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("repr", args, 1, 1); err != nil {
			return Value{}, err
		}
		return r.textOf(args[0], "__repr__", false)
	})
	def("bool", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("bool", args, 0, 1); err != nil || len(args) == 0 {
			return Bool(false), err
		}
		t, err := r.truth(args[0])
		return Bool(t), err
	})
	def("int", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("int", args, 0, 1); err != nil || len(args) == 0 {
			return Int(0), err
		}
		return r.toInt(args[0])
	})
	def("float", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("float", args, 0, 1); err != nil || len(args) == 0 {
			return Float(0), err
		}
		return r.toFloatValue(args[0])
	})
	def("pow", 0, powFn)
	def("abs", 0, absFn)
	def("min", 0, minFn)
	def("max", 0, maxFn)
	def("sum", 0, sumFn)
	def("sorted", 0, sortedFn)

	def("append", model.KList, listAppendFn)
	def("extend", model.KList, listExtendFn)
	def("pop", model.KList, listPopFn)
	def("insert", model.KList, listInsertFn)
	def("index", model.KList, listIndexFn)
	def("index", model.KTuple, tupleIndexFn)
	def("count", model.KList, listCountFn)
	def("count", model.KTuple, tupleCountFn)
	def("reverse", model.KList, listReverseFn)
	def("sort", model.KList, listSortFn)
	def("copy", model.KList, listCopyFn)
	def("clear", model.KList, listClearFn)

	def("get", model.KDict, dictGetFn)
	def("setdefault", model.KDict, dictSetdefaultFn)
	def("update", model.KDict, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("update", args[1:], 0, 1); err != nil {
			return Value{}, err
		}
		if len(args) == 1 {
			return None, nil
		}
		return None, r.update(mem.Ref(args[0].Payload), args[1])
	})
	// update(other, **kw) adds the keywords after other, in the order given.
	updateID := methods[methodKey{model.KDict, "update"}]
	builtins[updateID].kw = func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if _, err := builtins[updateID].fn(r, args); err != nil {
			return Value{}, err
		}
		for i, k := range kwn {
			if err := r.dictSetStr(mem.Ref(args[0].Payload), k, kwv[i]); err != nil {
				return Value{}, err
			}
		}
		return None, nil
	}
	def("pop", model.KDict, dictPopFn)
	def("popitem", model.KDict, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("popitem", args[1:], 0, 0); err != nil {
			return Value{}, err
		}
		d := mem.Ref(args[0].Payload)
		st := r.dictEntries(d)
		for e := r.dictUsed(d) - 1; e >= 0; e-- {
			k := r.recKey(st, e)
			if k.Kind == 0 {
				continue
			}
			t, err := r.newTuple([]Value{k, r.recVal(st, e)})
			if err != nil {
				return Value{}, err
			}
			if r.isClassCell(d) {
				r.classChanged(d)
			}
			r.dictRemove(st, e)
			if r.isTable(st) {
				r.dictPopTail(st, e)
			}
			return t, nil
		}
		return Value{}, raise("KeyError", "popitem(): dictionary is empty")
	})
	def("copy", model.KDict, func(r *Runtime, args []Value) (Value, error) {
		return r.dictCopyOf(args[0])
	})

	setMethods()
	for kind, name := range []string{"staticmethod", "classmethod"} {
		def(name, 0, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args, 1, 1); err != nil {
				return Value{}, err
			}
			return r.newDesc(kind, args[0], None, None)
		})
	}
	def("property", 0, nil)
	def("format", value.KindString, nil)
	def("format", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("format", args, 1, 2); err != nil {
			return Value{}, err
		}
		spec := ""
		if len(args) == 2 {
			sp, ok := r.strValue(args[1])
			if !ok {
				return Value{}, raise("TypeError", "format() argument 2 must be str, not %s", r.typeName(args[1]))
			}
			spec = sp
		}
		s, err := r.format(args[0], spec)
		if err != nil {
			return Value{}, err
		}
		return r.newStr(s)
	})
	for i, name := range []string{"getter", "setter", "deleter"} {
		defType(tyProperty, name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args[1:], 1, 1); err != nil {
				return Value{}, err
			}
			p := r.unwrap(args[0])
			fs := [3]Value{r.descFn(p, 0), r.descFn(p, 1), r.descFn(p, 2)}
			fs[i] = args[1]
			doc := r.field(mem.Ref(p.Payload), descDocF)
			if int64(r.field(mem.Ref(p.Payload), descDocF+1).Payload) != 0 && fs[0].Kind != model.KNone {
				doc = None
			}
			if args[0].Kind == model.KDesc {
				return r.newProperty(fs[0], fs[1], fs[2], doc)
			}
			// property_copy: a subclass's copy is type(self)(fget, fset, fdel, doc).
			return r.call(r.classOf(args[0]), []Value{fs[0], fs[1], fs[2], doc})
		})
	}
	// dict.fromkeys(cls, iterable, value=None): cls() filled through its __setitem__, as
	// dict_fromkeys does for a class other than dict.
	defType(tyDict, "fromkeys", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("fromkeys", args, 2, 3); err != nil {
			return Value{}, err
		}
		v := None
		if len(args) == 3 {
			v = args[2]
		}
		if args[0] == typeValue(tyDict) {
			if d, ok, err := r.fromKeysPresized(args[1], v); ok || err != nil {
				return d, err
			}
		}
		keys, err := r.items(args[1])
		if err != nil {
			return Value{}, err
		}
		if args[0] == typeValue(tyDict) {
			d, err := r.newDict()
			if err != nil {
				return Value{}, err
			}
			for _, k := range keys {
				if err := r.dictSet(mem.Ref(d.Payload), k, v); err != nil {
					return Value{}, err
				}
			}
			return d, nil
		}
		d, err := r.call(args[0], nil)
		if err != nil {
			return Value{}, err
		}
		r.hold(d)
		for _, k := range keys {
			if err := r.setItem(d, k, v); err != nil {
				return Value{}, err
			}
		}
		return d, nil
	})
	defType(tyObject, "__format__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__format__", args, 2, 2); err != nil {
			return Value{}, err
		}
		spec, ok := r.strValue(args[1])
		if !ok {
			return Value{}, raise("TypeError", "__format__() argument must be str, not %s", r.typeName(args[1]))
		}
		if spec != "" {
			return Value{}, raise("TypeError", "unsupported format string passed to %s.__format__", r.typeName(args[0]))
		}
		s, err := r.toStr(args[0])
		if err != nil {
			return Value{}, err
		}
		return r.newStr(s)
	})
	defType(tyObject, "__init__", func(r *Runtime, args []Value) (Value, error) {
		if len(args) > 1 {
			return Value{}, raise("TypeError", "object.__init__() takes exactly one argument (the instance to initialize)")
		}
		return None, nil
	})
	defType(tyObject, "__repr__", func(r *Runtime, args []Value) (Value, error) {
		if isInstance(args[0]) && args[0].Kind == model.KExc {
			return r.newStr(r.excRepr(args[0]))
		}
		return r.newStr("<" + r.qualName(r.classOf(args[0])) + " object at " + idHex(args[0]) + ">")
	})
	// object.__str__ is what repr gives, a str subclass's instance kept.
	defType(tyObject, "__str__", func(r *Runtime, args []Value) (Value, error) {
		return r.textOf(args[0], "__repr__", false)
	})
	defType(tyBaseException, "__init__", func(r *Runtime, args []Value) (Value, error) {
		t, err := r.newTuple(args[1:])
		if err != nil {
			return Value{}, err
		}
		r.setExcField(mem.Ref(args[0].Payload), excArgsF, t)
		id := r.excType(mem.Ref(args[0].Payload))
		if uniKind(id) != "" {
			return None, r.uniInit(args[0], id, args[1:])
		}
		if isImportErrorType(id) {
			return None, r.impInit(args[0], id, args[1:], nil, nil)
		}
		if nameFieldsOK(id) {
			return None, r.nameInit(args[0], id, nil, nil)
		}
		return None, nil
	})
	// The keyword form takes the names in call order (impInit, nameInit), not as setTypeKw's map.
	builtins[typeMethods[typeKey{tyBaseException, "__init__"}]].kw = func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		t, err := r.newTuple(args[1:])
		if err != nil {
			return Value{}, err
		}
		r.setExcField(mem.Ref(args[0].Payload), excArgsF, t)
		id := r.excType(mem.Ref(args[0].Payload))
		switch {
		case isImportErrorType(id):
			return None, r.impInit(args[0], id, args[1:], kwn, kwv)
		case nameFieldsOK(id):
			return None, r.nameInit(args[0], id, kwn, kwv)
		case len(kwn) > 0:
			return Value{}, raise("TypeError", "%s() takes no keyword arguments", r.typeName(args[0]))
		case uniKind(id) != "":
			return None, r.uniInit(args[0], id, args[1:])
		}
		return None, nil
	}
	defType(tyBaseException, "__str__", func(r *Runtime, args []Value) (Value, error) {
		return r.newStr(r.excStr(args[0]))
	})
	defType(tyBaseException, "__repr__", func(r *Runtime, args []Value) (Value, error) {
		return r.newStr(r.excRepr(args[0]))
	})

	def("join", value.KindString, strJoinFn)
	def("split", value.KindString, strSplitFn)
	def("upper", value.KindString, strUpperFn)
	def("lower", value.KindString, strLowerFn)
	strMethods()
	bytesMethods()
	dictViewMethods()
	proxyMethods()
	moreBuiltins()
	genMethods()
	subclassMethods()
	metaclassMethods()
	coroMethods()
	introspectBuiltins()
	compileBuiltins()
	complexMethods()
	def("slice", 0, func(r *Runtime, args []Value) (Value, error) {
		switch len(args) {
		case 1:
			return r.newSlice(None, args[0], None)
		case 2:
			return r.newSlice(args[0], args[1], None)
		case 3:
			return r.newSlice(args[0], args[1], args[2])
		}
		return Value{}, raise("TypeError", "slice expected at least 1 argument, got %d", len(args))
	})
	def("indices", model.KSlice, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("indices", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		lo, hi, st := r.sliceParts(args[0])
		return r.sliceLongIndices(lo, hi, st, args[1])
	})
	keywordBuiltins()
	bytesKeywordMethods()
}

// sliceLongIndices is slice.indices(length), _PySlice_GetLongIndices: the bounds in Python ints, so
// any length works.
func (r *Runtime) sliceLongIndices(lo, hi, st, length Value) (Value, error) {
	lv, err := r.toIndex(length)
	if err != nil {
		return Value{}, err
	}
	n := r.bigOf(lv)
	if n.Sign() < 0 {
		return Value{}, raise("ValueError", "length should not be negative")
	}
	bound := func(v Value) (*big.Int, error) {
		iv, err := r.toIndex(v)
		if err != nil {
			return nil, raise("TypeError", "slice indices must be integers or None or have an __index__ method")
		}
		return new(big.Int).Set(r.bigOf(iv)), nil
	}
	step := big.NewInt(1)
	if st.Kind != model.KNone {
		if step, err = bound(st); err != nil {
			return Value{}, err
		}
		if step.Sign() == 0 {
			return Value{}, raise("ValueError", "slice step cannot be zero")
		}
	}
	lower, upper := big.NewInt(0), new(big.Int).Set(n)
	if step.Sign() < 0 {
		lower = big.NewInt(-1)
		upper.Add(n, lower)
	}
	clamp := func(v Value, dflt *big.Int) (*big.Int, error) {
		if v.Kind == model.KNone {
			return dflt, nil
		}
		x, err := bound(v)
		if err != nil {
			return nil, err
		}
		if x.Sign() < 0 {
			if x.Add(x, n); x.Cmp(lower) < 0 {
				x.Set(lower)
			}
		} else if x.Cmp(upper) > 0 {
			x.Set(upper)
		}
		return x, nil
	}
	start, stop := lower, upper
	if step.Sign() < 0 {
		start, stop = upper, lower
	}
	if start, err = clamp(lo, start); err != nil {
		return Value{}, err
	}
	if stop, err = clamp(hi, stop); err != nil {
		return Value{}, err
	}
	vals := make([]Value, 3)
	for i, b := range []*big.Int{start, stop, step} {
		if vals[i], err = r.newBig(b); err != nil {
			return Value{}, err
		}
		r.hold(vals[i])
	}
	return r.newTuple(vals)
}

// absOf is abs(v): a number's magnitude, a class's __abs__, or the magnitude of the number a numeric
// subclass's instance carries.
func (r *Runtime) absOf(v Value) (Value, error) {
	switch v.Kind {
	case model.KComplex:
		c := r.cplxOf(v)
		return Float(math.Hypot(c.re, c.im)), nil
	case model.KFloat:
		return Float(math.Abs(math.Float64frombits(v.Payload))), nil
	case model.KInt, model.KBool, value.KindBigInt:
		if lt, err := r.compare(bytecode.OpPyLt, v, Int(0)); err != nil || !lt {
			return r.toInt(v)
		}
		return r.neg(v)
	}
	if fn, ok := r.special(v, "__abs__"); ok {
		return r.callSpecial(fn, v)
	}
	if b, ok := r.baseOf(v); ok && (isIntLike(b) || b.Kind == model.KFloat || b.Kind == model.KComplex) {
		return r.absOf(b)
	}
	return Value{}, raise("TypeError", "bad operand type for abs(): '%s'", r.typeName(v))
}

// update adds a dict's records, or an iterable of key-value pairs, to d.
func (r *Runtime) update(d mem.Ref, src Value) error {
	if u := r.unwrap(src); u.Kind == model.KDict && r.dictIterPlain(src) {
		return r.dictUpdate(d, mem.Ref(u.Payload))
	}
	// A mapping goes through its keys(), as dict.update takes anything that has one.
	if _, err := r.getAttr(src, "keys"); err == nil {
		return r.mappingUpdate(d, src)
	} else if pe, ok := err.(*PyError); !ok || pe.Type != "AttributeError" {
		return err
	}
	pairs, err := r.items(src)
	if err != nil {
		return err
	}
	for i, p := range pairs {
		kv, err := r.items(p)
		if err != nil {
			return err
		}
		if len(kv) != 2 {
			return raise("ValueError", "dictionary update sequence element #%d has length %d; 2 is required", i, len(kv))
		}
		if err := r.dictSet(d, kv[0], kv[1]); err != nil {
			return err
		}
	}
	return nil
}

// dictUpdate is dict_merge of dict o into d: a clean table cloned into an empty table, else one
// resize up front when o's entries cannot fit, then o's entries in order, live, each stored under the
// hash its entry carries (no __hash__ call). o's dk_nentries changed while a key's __eq__ runs, or
// its entry storage replaced, is "dict mutated during update".
func (r *Runtime) dictUpdate(d, o mem.Ref) error {
	if r.dictEntries(d) == r.dictEntries(o) || r.dictLen(o) == 0 {
		return nil
	}
	st := r.dictEntries(o)
	if dt := r.dictEntries(d); r.isTable(dt) {
		if r.dictLen(d) == 0 && r.isTable(st) && r.dictCleanForMerge(st) {
			return r.dictClone(d, st)
		}
		// The empty keys are DK_SIZE 1, of no usable entries.
		room := 0
		if r.keysMeta(dt)&value.PyKeysEmpty == 0 {
			room = int(r.m.ReadU32(dt, value.HTDataCapOff))
		}
		if n := r.dictLen(o); room < n {
			if err := r.dictResize(d, estimateLog2(r.dictLen(d)+n), r.dictUnicode(st)); err != nil {
				return err
			}
		}
	}
	entries := !r.isTable(st)
	used := r.dictUsed(o)
	for e := 0; e < used; e++ {
		if !entries {
			st = r.dictEntries(o)
		}
		k := r.recKey(st, e)
		if k.Kind == 0 {
			continue
		}
		v := r.recVal(st, e)
		r.hold(k, v)
		h := r.recHash(st, e)
		if !r.isTable(st) && h == ^uint64(0) {
			h--
		}
		if err := r.dictSetHashed(d, k, v, h); err != nil {
			return err
		}
		if entries && r.dictEntries(o) != st || r.dictUsed(o) != used {
			return raise("RuntimeError", "dict mutated during update")
		}
	}
	return nil
}

// dictIterPlain is dict_merge's test that a dict iterates as a dict: an instance of a dict subclass
// with an __iter__ of its own is merged through its keys() instead.
func (r *Runtime) dictIterPlain(v Value) bool {
	if v.Kind != model.KObj {
		return true
	}
	fn, ok := r.special(v, "__iter__")
	return !ok || fn.Kind == model.KBuiltin
}

// mappingUpdate is a display's **src: a dict's items, or a mapping's through its keys().
func (r *Runtime) mappingUpdate(d mem.Ref, src Value) error {
	if r.unwrap(src).Kind == model.KDict && r.dictIterPlain(src) {
		return r.update(d, src)
	}
	keysFn, err := r.getAttr(src, "keys")
	if err != nil {
		return raise("TypeError", "'%s' object is not a mapping", r.typeName(src))
	}
	ks, err := r.call(keysFn, nil)
	if err != nil {
		return err
	}
	keys, err := r.keysList(src, ks)
	if err != nil {
		return err
	}
	mark := len(r.roots)
	for _, k := range keys {
		v, err := r.getItem(src, k)
		if err != nil {
			return err
		}
		r.hold(v) // across the key's __hash__ and __eq__
		err = r.dictSet(d, k, v)
		r.dropRoots(mark)
		if err != nil {
			return err
		}
	}
	return nil
}

// keysList is method_output_as_list of ks, what mapping m's keys() returned: the list itself, or
// what iterating it yields.
func (r *Runtime) keysList(m, ks Value) ([]Value, error) {
	r.hold(ks)
	if ks.Kind == model.KList {
		return r.items(ks)
	}
	it, err := r.getIter(ks)
	if err != nil {
		if r.errIs(err, "TypeError") {
			return nil, raise("TypeError", "%s.keys() returned a non-iterable (type %s)", r.typeName(m), r.typeName(ks))
		}
		return nil, err
	}
	return r.items(it)
}

// dictMergeNew is _PyDict_MergeEx(d, m, 2), a call's **m into its keywords d: a key d has already is
// KeyError(key). A plain dict's entries go in as dictUpdate stores them; any other mapping goes
// through the keys() it lists and its __getitem__, each key looked up in d first. A key and its
// value are held while d's lookup and store run Python (a key's __eq__ or __hash__).
func (r *Runtime) dictMergeNew(d mem.Ref, m Value) error {
	mark := len(r.roots)
	if u := r.unwrap(m); u.Kind == model.KDict && r.dictIterPlain(m) {
		o := mem.Ref(u.Payload)
		st := r.dictEntries(o)
		entries := !r.isTable(st)
		used := r.dictUsed(o)
		for e := 0; e < used; e++ {
			if !entries {
				st = r.dictEntries(o)
			}
			k := r.recKey(st, e)
			if k.Kind == 0 {
				continue
			}
			v := r.recVal(st, e)
			r.keepRoots(mark, k, v)
			h := r.recHash(st, e)
			if !r.isTable(st) && h == ^uint64(0) {
				h--
			}
			if _, i, err := r.dictLookupHashed(d, k, h); err != nil || i >= 0 {
				if err == nil {
					err = r.keyError(k)
				}
				return err
			}
			if err := r.dictSetHashed(d, k, v, h); err != nil {
				return err
			}
			if entries && r.dictEntries(o) != st || r.dictUsed(o) != used {
				return raise("RuntimeError", "dict mutated during update")
			}
		}
		return nil
	}
	ks, err := r.callMethod(m, "keys")
	if err != nil {
		return err
	}
	keys, err := r.keysList(m, ks)
	if err != nil {
		return err
	}
	mark = len(r.roots)
	for _, k := range keys {
		if _, i, _, err := r.dictLookup(d, k); err != nil || i >= 0 {
			if err == nil {
				err = r.keyError(k)
			}
			return err
		}
		v, err := r.getItem(m, k)
		if err != nil {
			return err
		}
		r.hold(v)
		err = r.dictSet(d, k, v)
		r.dropRoots(mark)
		if err != nil {
			return err
		}
	}
	return nil
}

// sortValues sorts by <, stably, as list.sort does; the first failed comparison is the error.
func (r *Runtime) sortValues(xs []Value) error {
	var cmpErr error
	sort.SliceStable(xs, func(i, j int) bool {
		if cmpErr != nil {
			return false
		}
		lt, err := r.compare(bytecode.OpPyLt, xs[i], xs[j])
		if err != nil {
			cmpErr = err
		}
		return lt
	})
	return cmpErr
}

func (r *Runtime) toInt(v Value) (Value, error) {
	if b, ok := r.baseOf(v); ok {
		v = b
	} else if isInstance(v) {
		for _, name := range []string{"__int__", "__index__"} {
			if fn, ok := r.special(v, name); ok {
				res, err := r.callSpecial(fn, v)
				if err != nil {
					return Value{}, err
				}
				return r.intResult(res, name)
			}
		}
	}
	switch v.Kind {
	case model.KInt, value.KindBigInt:
		return v, nil
	case model.KBool:
		return Int(int64(v.Payload)), nil
	case model.KFloat:
		f := math.Float64frombits(v.Payload)
		if math.IsNaN(f) {
			return Value{}, raise("ValueError", "cannot convert float NaN to integer")
		}
		if math.IsInf(f, 0) {
			return Value{}, raise("OverflowError", "cannot convert float infinity to integer")
		}
		b, _ := new(big.Float).SetFloat64(math.Trunc(f)).Int(nil)
		return r.newBig(b)
	case value.KindString:
		s := strings.TrimSpace(numericText(r.m.ReadString(mem.Ref(v.Payload))))
		body := s
		if strings.HasPrefix(body, "-") || strings.HasPrefix(body, "+") {
			body = body[1:]
		}
		n, ok := intDigits(body, 10)
		if !ok {
			return Value{}, raise("ValueError", "invalid literal for int() with base 10: %.200s", r.repr(v))
		}
		if err := r.checkStrDigits(n); err != nil {
			return Value{}, err
		}
		b, _ := new(big.Int).SetString(strings.ReplaceAll(body, "_", ""), 10)
		if s[0] == '-' {
			b.Neg(b)
		}
		return r.newBig(b)
	case model.KBytes, model.KByteArray, model.KMemView:
		return r.intFromBuffer(v)
	}
	if r.isBuffer(v) {
		return r.intFromBuffer(v)
	}
	return Value{}, raise("TypeError", "int() argument must be a string, a bytes-like object or a real number, not '%s'", r.typeName(v))
}

// intFromBuffer is int() of a buffer: its bytes parsed in base 10, as PyNumber_Long copies them.
func (r *Runtime) intFromBuffer(v Value) (Value, error) {
	s, err := r.bytesArg(v)
	if err != nil {
		return Value{}, err
	}
	b, err := r.newBytes(s)
	if err != nil {
		return Value{}, err
	}
	return r.intBase(b, Int(10))
}

func (r *Runtime) toFloatValue(v Value) (Value, error) {
	if b, ok := r.baseOf(v); ok {
		v = b
	} else if fn, ok := r.special(v, "__float__"); ok {
		return r.callSpecial(fn, v)
	}
	switch v.Kind {
	case model.KFloat:
		return v, nil
	case model.KInt, model.KBool, value.KindBigInt:
		f := r.toFloat(v)
		if math.IsInf(f, 0) {
			return Value{}, raise("OverflowError", "int too large to convert to float")
		}
		return Float(f), nil
	case value.KindString:
		return r.floatFromText(strings.TrimSpace(numericText(r.m.ReadString(mem.Ref(v.Payload)))), v)
	case model.KBytes, model.KByteArray, model.KMemView:
		s, err := r.bytesArg(v)
		if err != nil {
			return Value{}, err
		}
		return r.floatFromText(strings.Trim(s, " \t\n\r\v\f"), v)
	}
	if r.isBuffer(v) {
		s, err := r.bytesArg(v)
		if err != nil {
			return Value{}, err
		}
		return r.floatFromText(strings.Trim(s, " \t\n\r\v\f"), v)
	}
	return Value{}, raise("TypeError", "float() argument must be a string or a real number, not '%s'", r.typeName(v))
}

// floatFromText is PyFloat_FromString's parse of s, with obj naming the argument in its error: a
// decimal literal whose underscores each sit between two digits, or inf, infinity or nan.
func (r *Runtime) floatFromText(s string, obj Value) (Value, error) {
	bad := func() (Value, error) {
		return Value{}, raise("ValueError", "could not convert string to float: %s", r.repr(obj))
	}
	low := strings.ToLower(s)
	switch body := strings.TrimLeft(low, "+-"); {
	case body != "inf" && body != "infinity" && body != "nan":
	case len(low)-len(body) > 1:
		return bad()
	case body == "nan":
		return Float(math.NaN()), nil
	case low[0] == '-':
		return Float(math.Inf(-1)), nil
	default:
		return Float(math.Inf(1)), nil
	}
	digit := func(i int) bool { return i >= 0 && i < len(low) && low[i] >= '0' && low[i] <= '9' }
	for i := 0; i < len(low); i++ {
		c := low[i]
		if c == '_' && (!digit(i-1) || !digit(i+1)) || c != '_' && c != '.' && c != 'e' && c != '+' && c != '-' && !digit(i) {
			return bad()
		}
	}
	f, err := value.ParseFloat(strings.ReplaceAll(low, "_", ""))
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return bad()
	}
	return Float(f), nil
}

// toRepr is repr(v); str of a container shows its items this way.
func (r *Runtime) toRepr(v Value) (string, error) {
	var sb strings.Builder
	err := r.writeRepr(&sb, v, map[mem.Ref]bool{})
	return sb.String(), err
}

// repr is repr(v) for a message: a failing __repr__ gives a placeholder instead of an error.
func (r *Runtime) repr(v Value) string {
	s, err := r.toRepr(v)
	if err != nil {
		return "<" + r.typeName(v) + " object>"
	}
	return s
}

func (r *Runtime) writeRepr(sb *strings.Builder, v Value, open map[mem.Ref]bool) error {
	if err := r.enterC(" while getting the repr of an object"); err != nil {
		return err
	}
	defer r.leaveC()
	ref := mem.Ref(v.Payload)
	seq := func(lb, rb string, xs []Value, oneTuple bool) error {
		if open[ref] {
			sb.WriteString(lb + "..." + rb)
			return nil
		}
		open[ref] = true
		defer delete(open, ref)
		r.hold(xs...)
		sb.WriteString(lb)
		for i, x := range xs {
			if i > 0 {
				sb.WriteString(", ")
			}
			if err := r.writeRepr(sb, x, open); err != nil {
				return err
			}
		}
		if oneTuple && len(xs) == 1 {
			sb.WriteString(",")
		}
		sb.WriteString(rb)
		return nil
	}
	switch v.Kind {
	case value.KindString:
		sb.WriteString(strRepr(r.m.ReadString(ref)))
	case model.KList:
		xs, _ := r.items(v)
		return seq("[", "]", xs, false)
	case model.KTuple:
		xs, _ := r.items(v)
		return seq("(", ")", xs, true)
	case model.KDict:
		if open[ref] {
			sb.WriteString("{...}")
			return nil
		}
		open[ref] = true
		defer delete(open, ref)
		keys, vals := r.dictRecords(ref)
		sb.WriteString("{")
		for i := range keys {
			if i > 0 {
				sb.WriteString(", ")
			}
			if err := r.writeRepr(sb, keys[i], open); err != nil {
				return err
			}
			sb.WriteString(": ")
			if err := r.writeRepr(sb, vals[i], open); err != nil {
				return err
			}
		}
		sb.WriteString("}")
	case model.KBytes, model.KByteArray:
		sb.WriteString(r.bytesReprOf(v))
	case model.KComplex:
		sb.WriteString(complexRepr(r.cplxOf(v)))
	case model.KAlias, model.KUnion:
		sb.WriteString(r.aliasRepr(v))
	case model.KGlobals:
		// The view has no cell of its own: ref 0 stands for it.
		if open[0] {
			sb.WriteString("{...}")
			return nil
		}
		open[0] = true
		defer delete(open, 0)
		d, err := r.globalsDict()
		if err != nil {
			return err
		}
		return r.writeRepr(sb, d, open)
	case model.KSet, model.KFrozenSet:
		name := r.typeName(v)
		if r.setUsed(ref) == 0 {
			sb.WriteString(name + "()")
			return nil
		}
		var xs []Value
		for _, e := range r.setEntries(ref) {
			xs = append(xs, e.key)
		}
		if v.Kind == model.KSet {
			return seq("{", "}", xs, false)
		}
		return seq(name+"({", "})", xs, false)
	case model.KObj, model.KExc:
		s, ok, err := r.objText(v, "__repr__")
		switch {
		case ok:
			sb.WriteString(s)
			return err
		case v.Kind == model.KExc:
			sb.WriteString(r.excRepr(v))
		default:
			sb.WriteString("<" + r.qualName(r.classOf(v)) + " object at " + idHex(v) + ">")
		}
	case model.KRange:
		if r.isBigRange(v) {
			ref := mem.Ref(v.Payload)
			sb.WriteString("range(" + r.repr(r.field(ref, 0)) + ", " + r.repr(r.field(ref, 1)))
			if st := r.field(ref, 2); st != Int(1) {
				sb.WriteString(", " + r.repr(st))
			}
			sb.WriteString(")")
			break
		}
		start, stop, step, _ := r.rangeOf(v)
		if step == 1 {
			fmt.Fprintf(sb, "range(%d, %d)", start, stop)
		} else {
			fmt.Fprintf(sb, "range(%d, %d, %d)", start, stop, step)
		}
	case value.KindFunction:
		q := r.fn(r.funcIndex(v)).Name
		if qv, ok := r.fnProp(v, fnAttrProps["__qualname__"]); ok {
			q = r.m.ReadString(mem.Ref(qv.Payload))
		}
		sb.WriteString("<function " + q + " at " + idHex(v) + ">")
	case model.KBuiltin:
		sb.WriteString(builtinRepr(v))
	case value.KindBox:
		if c := r.boxGet(uint32(v.Payload)); c.Kind == model.KUnbound {
			sb.WriteString("<cell at " + idHex(v) + ": empty>")
		} else {
			sb.WriteString("<cell at " + idHex(v) + ": " + r.typeName(c) + " object at " + idHex(c) + ">")
		}
	case model.KIter:
		if r.variant(ref) == model.RecTool && (r.toolKind(ref) == toolCount || r.toolKind(ref) == toolRepeat) {
			s, err := r.call(Value{Kind: model.KBuiltin, Payload: uint64(typeMethods[typeKey{r.typeOf(v), "__repr__"}])}, []Value{v})
			if err != nil {
				return err
			}
			sb.WriteString(r.m.ReadString(mem.Ref(s.Payload)))
			return nil
		}
		sb.WriteString("<" + r.typeName(v) + " object at " + idHex(v) + ">")
	case model.KDictView:
		return r.writeViewRepr(sb, v, open)
	case model.KProxy:
		return r.writeProxyRepr(sb, v, open)
	case model.KWeakRef:
		sb.WriteString(r.weakRepr(v))
	case model.KLock, model.KRLock:
		sb.WriteString(r.lockRepr(v))
	case model.KPartial:
		s, err := r.partialRepr(v)
		if err != nil {
			return err
		}
		sb.WriteString(s)
	case model.KType, model.KClass:
		if fn, ok := r.metaSpecial(v, "__repr__"); ok && fn.Kind != model.KBuiltin {
			res, err := r.callSpecial(fn, v)
			if err != nil {
				return err
			}
			text, ok := r.strValue(res)
			if !ok {
				return raise("TypeError", "__repr__ returned non-string (type %s)", r.typeName(res))
			}
			sb.WriteString(text)
			return nil
		}
		sb.WriteString("<class '" + r.qualName(v) + "'>")
	case model.KMeth:
		f := r.methFunc(v)
		if name, _, ok := r.hostFuncOf(v); ok {
			sb.WriteString("<built-in function " + r.m.ReadString(mem.Ref(name.Payload)) + ">")
			break
		}
		if f.Kind == model.KBuiltin {
			self := r.methSelf(v)
			if k, ok := builtinEntryKind(f.Payload); ok && k == teWrapper {
				sb.WriteString("<method-wrapper '" + builtins[f.Payload].name + "' of " + r.typeName(self) + " object at " + idHex(self) + ">")
			} else {
				sb.WriteString("<built-in method " + builtins[f.Payload].name + " of " + r.typeName(self) + " object at " + idHex(self) + ">")
			}
			break
		}
		// method_repr: the function's __qualname__, else its __name__, else "?"; any of them may be
		// missing, since a method binds whatever callable, or not, it was given.
		name := "?"
		for _, a := range []string{"__qualname__", "__name__"} {
			q, err := r.getAttr(f, a)
			if err == nil {
				if q.Kind == value.KindString {
					name = r.m.ReadString(mem.Ref(q.Payload))
				}
				break
			}
			if !r.errIs(err, "AttributeError") {
				return err
			}
		}
		sb.WriteString("<bound method " + name + " of ")
		if err := r.writeRepr(sb, r.methSelf(v), open); err != nil {
			return err
		}
		sb.WriteString(">")
	case model.KSuper:
		if self := r.methSelf(v); self.Kind == model.KUnbound {
			sb.WriteString("<super: <class '" + r.className(r.methFunc(v)) + "'>, NULL>")
		} else {
			sb.WriteString("<super: <class '" + r.className(r.methFunc(v)) + "'>, <" + r.typeName(self) + " object>>")
		}
	case model.KNotImplemented:
		sb.WriteString("NotImplemented")
	case model.KEllipsis:
		sb.WriteString("Ellipsis")
	case model.KGen, model.KCoro, model.KAsyncGen:
		sb.WriteString("<" + r.typeName(v) + " object " + r.genQualname(v) + " at " + idHex(v) + ">")
	case model.KAGenAwait:
		sb.WriteString("<" + r.typeName(v) + " object at " + idHex(v) + ">")
	case model.KMemView:
		if r.intField(r.mvRef(v), mvReleased) != 0 {
			sb.WriteString("<released memory at " + idHex(v) + ">")
		} else {
			sb.WriteString("<memory at " + idHex(v) + ">")
		}
	case model.KModule:
		if fn, ok := r.moduleSpecial(v, "__repr__"); ok {
			s, err := r.callSpecial(fn, v)
			if err != nil {
				return err
			}
			text, ok := r.strValue(s)
			if !ok {
				return raise("TypeError", "__repr__ returned non-string (type %s)", r.typeName(s))
			}
			sb.WriteString(text)
			return nil
		}
		s, err := r.moduleRepr(v)
		if err != nil {
			return err
		}
		sb.WriteString(s)
	case model.KSlice:
		sb.WriteString("slice(")
		lo, hi, st := r.sliceParts(v)
		for i, x := range []Value{lo, hi, st} {
			if i > 0 {
				sb.WriteString(", ")
			}
			if err := r.writeRepr(sb, x, open); err != nil {
				return err
			}
		}
		sb.WriteString(")")
	case model.KDesc:
		if r.descKind(v) == descProperty {
			sb.WriteString("<property object>")
			break
		}
		if r.descKind(v) == descMember {
			sb.WriteString("<member '" + r.memberName(v) + "' of '" + r.className(r.descFn(v, 1)) + "' objects>")
			break
		}
		if k := r.descKind(v); k == descGetSet || k == descBuiltinMember || k == descNativeGetSet || k == descNativeMember {
			what := "attribute"
			if k == descBuiltinMember || k == descNativeMember {
				what = "member"
			}
			sb.WriteString("<" + what + " '" + r.m.ReadString(mem.Ref(r.descFn(v, 0).Payload)) + "' of '" + r.tpName(r.descFn(v, 1)) + "' objects>")
			break
		}
		sb.WriteString("<" + r.typeName(v) + "(")
		if err := r.writeRepr(sb, r.descFn(v, 0), open); err != nil {
			return err
		}
		sb.WriteString(")>")
	default:
		// The kinds whose repr is their str; any other reaching here is a corrupt value, which str()
		// would send back here forever.
		switch v.Kind {
		case model.KNone, model.KBool, model.KInt, value.KindBigInt, model.KFloat, value.KindString, model.KBytes,
			model.KByteArray, model.KComplex, model.KAlias, model.KUnion, model.KProxy, model.KObj, model.KExc:
		default:
			sb.WriteString("<invalid value of kind " + itoa(int(v.Kind)) + ">")
			return nil
		}
		s, err := r.toStr(v)
		sb.WriteString(s)
		return err
	}
	return nil
}

// qualName is a class's name as repr shows it: user classes live in __main__.
func (r *Runtime) qualName(c Value) string {
	if c.Kind == model.KClass {
		mod := "__main__"
		if m, ok := r.dictGetStr(r.clsDict(mem.Ref(c.Payload)), "__module__"); ok && m.Kind == value.KindString {
			mod = r.m.ReadString(mem.Ref(m.Payload))
		} else if nm, ok := r.nativeModules[c]; ok {
			mod = nm
		}
		qual := r.m.ReadString(mem.Ref(r.clsField(mem.Ref(c.Payload), clsQual).Payload))
		if mod == "builtins" {
			return qual
		}
		return mod + "." + qual
	}
	if mod := typeModules[types[c.Payload].name]; mod != "" {
		return mod + "." + types[c.Payload].name
	}
	return types[c.Payload].name
}

// typeModules names the module of the builtin types CPython defines outside builtins.
var typeModules = map[string]string{"GenericAlias": "types", "UnionType": "types", "partial": "functools"}

// strRepr quotes s as Python does: single quotes unless s holds one and no double quote.
func strRepr(s string) string {
	q := byte('\'')
	if strings.IndexByte(s, '\'') >= 0 && strings.IndexByte(s, '"') < 0 {
		q = '"'
	}
	var sb strings.Builder
	sb.WriteByte(q)
	for _, c := range runes(s) {
		switch {
		case c == rune(q) || c == '\\':
			sb.WriteByte('\\')
			writeRune(&sb, c)
		case c == '\n':
			sb.WriteString(`\n`)
		case c == '\r':
			sb.WriteString(`\r`)
		case c == '\t':
			sb.WriteString(`\t`)
		case c < 0x20 || c == 0x7f || (c >= 0x80 && c < 0xa0):
			fmt.Fprintf(&sb, `\x%02x`, c)
		case c >= 0xa0 && !unicodedb.IsPrintable(c):
			if c <= 0xff {
				fmt.Fprintf(&sb, `\x%02x`, c)
			} else if c <= 0xffff {
				fmt.Fprintf(&sb, `\u%04x`, c)
			} else {
				fmt.Fprintf(&sb, `\U%08x`, c)
			}
		default:
			writeRune(&sb, c)
		}
	}
	sb.WriteByte(q)
	return sb.String()
}

// setMethods defines the set methods; each multi-argument one applies CPython's algorithm per
// argument, as set_update, set_union and their kin do.
func setMethods() {
	self := func(args []Value) mem.Ref { return mem.Ref(args[0].Payload) }
	// both registers a method a frozenset has too; a set it returns takes the receiver's kind.
	both := func(name string, fn func(r *Runtime, args []Value) (Value, error)) {
		def(name, model.KSet, fn)
		def(name, model.KFrozenSet, func(r *Runtime, args []Value) (Value, error) {
			res, err := fn(r, args)
			if err != nil || res.Kind != model.KSet {
				return res, err
			}
			return like(args[0], res), nil
		})
	}
	one := func(name string, fn func(r *Runtime, s Value, x Value) (Value, error)) {
		def(name, model.KSet, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args[1:], 1, 1); err != nil {
				return Value{}, err
			}
			return fn(r, args[0], args[1])
		})
	}
	oneBoth := func(name string, fn func(r *Runtime, s Value, x Value) (Value, error)) {
		both(name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args[1:], 1, 1); err != nil {
				return Value{}, err
			}
			return fn(r, args[0], args[1])
		})
	}
	none := func(name string, fn func(r *Runtime, s Value) (Value, error)) {
		def(name, model.KSet, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args[1:], 0, 0); err != nil {
				return Value{}, err
			}
			return fn(r, args[0])
		})
	}
	def("add", model.KSet, setAddFn)
	def("discard", model.KSet, setDiscardFn)
	def("remove", model.KSet, setRemoveFn)
	none("pop", func(r *Runtime, s Value) (Value, error) { return r.setPop(mem.Ref(s.Payload)) })
	none("clear", func(r *Runtime, s Value) (Value, error) { return None, r.setClear(mem.Ref(s.Payload)) })
	none("copy", func(r *Runtime, s Value) (Value, error) { return r.makeSet(s) })
	def("copy", model.KFrozenSet, func(r *Runtime, args []Value) (Value, error) {
		return args[0], arity("copy", args[1:], 0, 0)
	})
	oneBoth("issubset", func(r *Runtime, s, x Value) (Value, error) {
		ok, err := r.setIsSubset(s, x)
		return Bool(ok), err
	})
	oneBoth("issuperset", func(r *Runtime, s, x Value) (Value, error) {
		ok, err := r.setIsSuperset(s, x)
		return Bool(ok), err
	})
	oneBoth("isdisjoint", func(r *Runtime, s, x Value) (Value, error) {
		ok, err := r.setIsDisjoint(s, x)
		return Bool(ok), err
	})
	oneBoth("symmetric_difference", func(r *Runtime, s, x Value) (Value, error) { return r.setSymmetric(s, x) })
	one("symmetric_difference_update", func(r *Runtime, s, x Value) (Value, error) {
		return None, r.setSymmetricUpdate(s, x)
	})
	def("update", model.KSet, func(r *Runtime, args []Value) (Value, error) {
		for _, x := range args[1:] {
			if err := r.setUpdate(self(args), x); err != nil {
				return Value{}, err
			}
		}
		return None, nil
	})
	both("union", func(r *Runtime, args []Value) (Value, error) {
		res, err := r.makeSet(args[0])
		for _, x := range args[1:] {
			if err != nil {
				break
			}
			if x != args[0] {
				err = r.setUpdate(mem.Ref(res.Payload), x)
			}
		}
		return res, err
	})
	intersection := func(r *Runtime, args []Value) (Value, error) {
		if len(args) == 1 {
			return r.makeSet(args[0])
		}
		res := args[0]
		for _, x := range args[1:] {
			var err error
			if res, err = r.setIntersection(res, x); err != nil {
				return Value{}, err
			}
		}
		return res, nil
	}
	both("intersection", intersection)
	def("intersection_update", model.KSet, func(r *Runtime, args []Value) (Value, error) {
		res, err := intersection(r, args)
		if err != nil {
			return Value{}, err
		}
		r.setSwap(self(args), mem.Ref(res.Payload))
		return None, nil
	})
	both("difference", func(r *Runtime, args []Value) (Value, error) {
		if len(args) == 1 {
			return r.makeSet(args[0])
		}
		res, err := r.setDifference(args[0], args[1])
		for _, x := range args[2:] {
			if err != nil {
				break
			}
			err = r.setDifferenceUpdate(res, x)
		}
		return res, err
	})
	def("difference_update", model.KSet, func(r *Runtime, args []Value) (Value, error) {
		for _, x := range args[1:] {
			if err := r.setDifferenceUpdate(args[0], x); err != nil {
				return Value{}, err
			}
		}
		return None, nil
	})
}

// seqAccess is a list's or tuple's length and element reader.
func (r *Runtime) seqAccess(v Value) (int, func(int) Value) {
	ref := mem.Ref(v.Payload)
	if v.Kind == model.KTuple {
		return r.tupleLen(ref), func(i int) Value { return r.tupleAt(ref, i) }
	}
	return r.listLen(ref), func(i int) Value { return r.listAt(ref, i) }
}

// sliceIndex clamps an index argument to [0, n] as a slice bound: negative counts from the end.
func (r *Runtime) sliceIndex(v Value, n int) (int, error) {
	if !r.indexable(v) {
		return 0, raise("TypeError", "slice indices must be integers or have an __index__ method")
	}
	v, err := r.toIndex(v)
	if err != nil {
		return 0, err
	}
	b := r.bigOf(v)
	if !b.IsInt64() {
		if b.Sign() < 0 {
			return 0, nil
		}
		return n, nil
	}
	i := b.Int64()
	if i < 0 {
		i += int64(n)
		if i < 0 {
			i = 0
		}
	}
	return int(min(i, int64(n))), nil
}

// idHex is the address CPython's default reprs print, id(v) as its %p writes it.
func idHex(v Value) string {
	if id, ok := smallID(v); ok {
		return pointerHex(uint64(id))
	}
	if goruntime.GOOS == "windows" {
		return "0x" + strings.ToUpper(bigID(v).Text(16))
	}
	return "0x" + bigID(v).Text(16)
}

// pointerHex is CPython's %p of p: 0x and lower-case digits, or on Windows, as the C runtime CPython
// builds with writes it, 16 upper-case digits.
func pointerHex(p uint64) string {
	if goruntime.GOOS == "windows" {
		return fmt.Sprintf("0x%016X", p)
	}
	return fmt.Sprintf("%#x", p)
}

// enumerateCall is enumerate_vectorcall's hand-written parser of enumerate(iterable, start=0).
func (r *Runtime) enumerateCall(args []Value, kwn []string, kwv []Value) (Value, error) {
	all := append(append([]Value{}, args...), kwv...)
	is := func(i int, name string) error {
		if kwn[i] != name {
			return raise("TypeError", "'%s' is an invalid keyword argument for enumerate()", kwn[i])
		}
		return nil
	}
	switch {
	case len(all) == 2:
		switch len(kwn) {
		case 1:
			if err := is(0, "start"); err != nil {
				return Value{}, err
			}
		case 2:
			if kwn[0] == "start" {
				if err := is(1, "iterable"); err != nil {
					return Value{}, err
				}
				return r.enumerate(all[1], all[0])
			}
			if err := is(0, "iterable"); err != nil {
				return Value{}, err
			}
			if err := is(1, "start"); err != nil {
				return Value{}, err
			}
		}
		return r.enumerate(all[0], all[1])
	case len(all) == 1:
		if len(kwn) == 1 {
			if err := is(0, "iterable"); err != nil {
				return Value{}, err
			}
		}
		return r.enumerate(all[0], Int(0))
	case len(args) == 0:
		return Value{}, raise("TypeError", "enumerate() missing required argument 'iterable'")
	}
	return Value{}, raise("TypeError", "enumerate() takes at most 2 arguments (%d given)", len(all))
}

// selfUnwrapped is a builtin of a builtin type's method that its subclasses inherit: it takes the
// receiver's base value, which is what the core builtins' machine code reads.
func selfUnwrapped(fn func(r *Runtime, args []Value) (Value, error)) func(r *Runtime, args []Value) (Value, error) {
	return func(r *Runtime, args []Value) (Value, error) {
		if len(args) > 0 {
			if u := r.unwrap(args[0]); u != args[0] {
				args = append([]Value{u}, args[1:]...)
			}
		}
		return fn(r, args)
	}
}

func init() { lazyInits = append(lazyInits, lazyInit8) }
