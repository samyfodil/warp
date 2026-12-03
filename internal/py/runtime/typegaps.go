package runtime

import (
	"math"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The rest of CPython's builtin types' dict entries (docs/56 §7.60): the number methods, the
// exceptions' and containers' pickling, the descriptor types' __get__ and __init__, __class_getitem__
// and __sizeof__.

func typeGapMethods() {
	// __class_getitem__ of every builtin type whose dict has it: a GenericAlias of the class.
	for id, t := range types {
		for _, e := range cpythonTypeDicts[t.name] {
			if e.name != "__class_getitem__" {
				continue
			}
			if _, ok := typeMethods[typeKey{id, e.name}]; ok {
				break
			}
			defType(id, "__class_getitem__", func(r *Runtime, args []Value) (Value, error) {
				if err := arity("__class_getitem__", args, 2, 2); err != nil {
					return Value{}, err
				}
				return r.call(typeValue(tyGenericAlias), args)
			})
		}
	}
	one := func(t int, name string, fn func(r *Runtime, self Value) (Value, error)) {
		defType(t, name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args, 1, 1); err != nil {
				return Value{}, err
			}
			return fn(r, r.unwrap(args[0]))
		})
	}
	tuple1 := func(r *Runtime, v Value, err error) (Value, error) {
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{v})
	}

	// int
	asInt := func(r *Runtime, self Value) (Value, error) {
		if self.Kind == model.KBool {
			return Int(int64(self.Payload)), nil
		}
		return self, nil
	}
	for _, k := range []uint64{model.KInt, value.KindBigInt, model.KBool} {
		def("__ceil__", k, selfUnwrapped(intCeilFn))
		def("__floor__", k, selfUnwrapped(intFloorFn))
		def("__trunc__", k, selfUnwrapped(intTruncFn))
		def("conjugate", k, selfUnwrapped(intConjugateFn))
		def("bit_count", k, selfUnwrapped(intBitCountFn))
		def("is_integer", k, selfUnwrapped(intIsIntegerFn))
	}
	one(tyInt, "__getnewargs__", func(r *Runtime, self Value) (Value, error) {
		v, err := asInt(r, self)
		return tuple1(r, v, err)
	})
	defType(tyInt, "__round__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__round__", args, 1, 2); err != nil {
			return Value{}, err
		}
		nd := None
		if len(args) == 2 {
			var err error
			if nd, err = r.indexValue(args[1]); err != nil {
				return Value{}, err
			}
		}
		return r.roundInt(r.unwrap(args[0]), nd)
	})

	// float
	def("__ceil__", model.KFloat, selfUnwrapped(floatCeilFn))
	def("__floor__", model.KFloat, selfUnwrapped(floatFloorFn))
	def("__trunc__", model.KFloat, selfUnwrapped(floatTruncFn))
	def("conjugate", model.KFloat, selfUnwrapped(floatConjugateFn))
	one(tyFloat, "__getnewargs__", func(r *Runtime, self Value) (Value, error) { return tuple1(r, self, nil) })
	defType(tyFloat, "__round__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__round__", args, 1, 2); err != nil {
			return Value{}, err
		}
		nd := None
		if len(args) == 2 && args[1].Kind != model.KNone {
			var err error
			if nd, err = r.indexValue(args[1]); err != nil {
				return Value{}, err
			}
		}
		return r.roundFloat(math.Float64frombits(r.unwrap(args[0]).Payload), nd)
	})

	// complex
	one(tyComplex, "__complex__", func(r *Runtime, self Value) (Value, error) { return self, nil })
	one(tyComplex, "__getnewargs__", func(r *Runtime, self Value) (Value, error) {
		c := r.cplxOf(self)
		return r.newTuple([]Value{Float(c.re), Float(c.im)})
	})
	defType(tyComplex, "__format__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__format__", args, 2, 2); err != nil {
			return Value{}, err
		}
		spec, err := r.strArg(args[1], "__format__")
		if err != nil {
			return Value{}, err
		}
		s, err := r.format(r.unwrap(args[0]), spec)
		if err != nil {
			return Value{}, err
		}
		return r.newStr(s)
	})

	// str, tuple
	// A copy, as _PyUnicode_Copy makes.
	one(tyStr, "__getnewargs__", func(r *Runtime, self Value) (Value, error) {
		c, err := r.newStr(r.m.ReadString(mem.Ref(self.Payload)))
		return tuple1(r, c, err)
	})
	one(tyTuple, "__getnewargs__", func(r *Runtime, self Value) (Value, error) { return tuple1(r, self, nil) })
	defType(tyStr, "format_map", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("format_map", args, 2, 2); err != nil {
			return Value{}, err
		}
		return r.strFormat(r.m.ReadString(mem.Ref(r.unwrap(args[0]).Payload)), nil, nil, args[1])
	})

	// __sizeof__
	for _, t := range []int{tyInt, tyStr, tyList, tySet, tyFrozenset, tyBytearray, tyGenerator, tyCoroutine, tyAsyncGen} {
		one(t, "__sizeof__", func(r *Runtime, self Value) (Value, error) { return Int(int64(r.sizeOf(self))), nil })
	}
	one(tyDict, "__sizeof__", func(r *Runtime, self Value) (Value, error) {
		if self.Kind == model.KDict {
			if n, ok := r.dictSizeof(mem.Ref(self.Payload)); ok {
				return Int(int64(n)), nil
			}
		}
		return Int(int64(r.sizeOf(self))), nil
	})

	// dict views
	for _, n := range viewNames {
		one(typeIDs[n], "__reversed__", func(r *Runtime, self Value) (Value, error) { return r.reversed(self) })
	}

	// Pickling
	reduceStr := func(t int, s string) {
		one(t, "__reduce__", func(r *Runtime, self Value) (Value, error) { return r.newStr(s) })
	}
	reduceStr(tyNotImplemented, "NotImplemented")
	reduceStr(tyEllipsis, "Ellipsis")
	// range_reduce is METH_VARARGS and ignores its arguments.
	defType(tyRange, "__reduce__", func(r *Runtime, args []Value) (Value, error) {
		ref := mem.Ref(r.unwrap(args[0]).Payload)
		return r.reduceTuple(typeValue(tyRange), []Value{r.field(ref, 0), r.field(ref, 1), r.field(ref, 2)})
	})
	one(tySlice, "__reduce__", func(r *Runtime, self Value) (Value, error) {
		var parts []Value
		for _, n := range []string{"start", "stop", "step"} {
			v, err := r.getAttrPlain(self, n)
			if err != nil {
				return Value{}, err
			}
			parts = append(parts, v)
		}
		return r.reduceTuple(typeValue(tySlice), parts)
	})
	for _, t := range []int{tySet, tyFrozenset} {
		defType(t, "__reduce__", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("__reduce__", args, 1, 1); err != nil {
				return Value{}, err
			}
			items, err := r.items(r.unwrap(args[0]))
			if err != nil {
				return Value{}, err
			}
			l, err := r.newList(items)
			if err != nil {
				return Value{}, err
			}
			state, err := r.instanceStateDict(args[0])
			if err != nil {
				return Value{}, err
			}
			return r.reduceTupleState(r.classOf(args[0]), []Value{l}, state)
		})
	}
	defType(tyBaseException, "__reduce__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__reduce__", args, 1, 1); err != nil {
			return Value{}, err
		}
		e := args[0]
		state, err := r.instanceStateDict(e)
		if err != nil {
			return Value{}, err
		}
		ea, err := r.getAttrPlain(e, "args")
		if err != nil {
			return Value{}, err
		}
		if state.Kind == model.KNone {
			return r.newTuple([]Value{r.classOf(e), ea})
		}
		return r.newTuple([]Value{r.classOf(e), ea, state})
	})
	defType(tyBaseException, "__setstate__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__setstate__", args, 2, 2); err != nil {
			return Value{}, err
		}
		state := args[1]
		if state.Kind == model.KNone {
			return None, nil
		}
		if r.unwrap(state).Kind != model.KDict {
			return Value{}, raise("TypeError", "state is not a dictionary")
		}
		keys, vals := r.dictRecords(mem.Ref(r.unwrap(state).Payload))
		for i, k := range keys {
			name, err := r.attrName(k, "__setstate__")
			if err != nil {
				return Value{}, err
			}
			if err := r.setAttr(args[0], name, vals[i]); err != nil {
				return Value{}, err
			}
		}
		return None, nil
	})
	attrState := func(r *Runtime, e Value) (Value, error) {
		state, err := r.instanceStateDict(e)
		if err != nil {
			return Value{}, err
		}
		name, err := r.getAttrPlain(e, "name")
		if err != nil {
			return Value{}, err
		}
		ea, err := r.getAttrPlain(e, "args")
		if err != nil {
			return Value{}, err
		}
		if state.Kind == model.KNone {
			if state, err = r.newDict(); err != nil {
				return Value{}, err
			}
		} else if state, err = r.callMethod(state, "copy"); err != nil {
			return Value{}, err
		}
		r.hold(state)
		if name.Kind != model.KNone {
			if err := r.dictSetStr(mem.Ref(state.Payload), "name", name); err != nil {
				return Value{}, err
			}
		}
		return state, r.dictSetStr(mem.Ref(state.Payload), "args", ea)
	}
	attrErr := typeIDs["AttributeError"]
	defType(attrErr, "__getstate__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__getstate__", args, 1, 1); err != nil {
			return Value{}, err
		}
		return attrState(r, args[0])
	})
	defType(attrErr, "__reduce__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__reduce__", args, 1, 1); err != nil {
			return Value{}, err
		}
		state, err := attrState(r, args[0])
		if err != nil {
			return Value{}, err
		}
		ea, err := r.getAttrPlain(args[0], "args")
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{r.classOf(args[0]), ea, state})
	})
	defType(typeIDs["ImportError"], "__reduce__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__reduce__", args, 1, 1); err != nil {
			return Value{}, err
		}
		e := args[0]
		state, err := r.instanceStateDict(e)
		if err != nil {
			return Value{}, err
		}
		if state.Kind != model.KNone {
			if state, err = r.callMethod(state, "copy"); err != nil {
				return Value{}, err
			}
			r.hold(state)
		}
		for _, n := range []string{"name", "path", "name_from"} {
			v, err := r.getAttrPlain(e, n)
			if err != nil {
				return Value{}, err
			}
			if v.Kind == model.KNone {
				continue
			}
			if state.Kind == model.KNone {
				if state, err = r.newDict(); err != nil {
					return Value{}, err
				}
				r.hold(state)
			}
			if err := r.dictSetStr(mem.Ref(state.Payload), n, v); err != nil {
				return Value{}, err
			}
		}
		ea, err := r.getAttrPlain(e, "args")
		if err != nil {
			return Value{}, err
		}
		if state.Kind == model.KNone {
			return r.newTuple([]Value{r.classOf(e), ea})
		}
		return r.newTuple([]Value{r.classOf(e), ea, state})
	})
	defType(typeIDs["OSError"], "__reduce__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__reduce__", args, 1, 1); err != nil {
			return Value{}, err
		}
		e := args[0]
		ea, err := r.getAttrPlain(e, "args")
		if err != nil {
			return Value{}, err
		}
		if r.tupleLen(mem.Ref(ea.Payload)) == 2 {
			f1, err := r.getAttrPlain(e, "filename")
			if err != nil {
				return Value{}, err
			}
			if f1.Kind != model.KNone {
				f2, err := r.getAttrPlain(e, "filename2")
				if err != nil {
					return Value{}, err
				}
				parts := []Value{r.tupleAt(mem.Ref(ea.Payload), 0), r.tupleAt(mem.Ref(ea.Payload), 1), f1}
				if f2.Kind != model.KNone {
					parts = append(parts, None, f2)
				}
				if ea, err = r.newTuple(parts); err != nil {
					return Value{}, err
				}
			}
		}
		state, err := r.instanceStateDict(e)
		if err != nil {
			return Value{}, err
		}
		if state.Kind == model.KNone {
			return r.newTuple([]Value{r.classOf(e), ea})
		}
		return r.newTuple([]Value{r.classOf(e), ea, state})
	})

	// Descriptors
	defType(tyFunction, "__get__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__get__", args, 2, 3); err != nil {
			return Value{}, err
		}
		if args[1].Kind == model.KNone {
			return args[0], nil
		}
		return r.newMethod(model.KMeth, args[0], args[1])
	})
	defType(tyClassmethod, "__get__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__get__", args, 2, 3); err != nil {
			return Value{}, err
		}
		cls := r.classOf(args[1])
		if len(args) == 3 && args[2].Kind != model.KNone {
			cls = args[2]
		}
		f := r.descFn(r.unwrap(args[0]), 0)
		if f.Kind != model.KBuiltin && f.Kind != model.KFunc {
			if get, err := r.getAttr(r.classOf(f), "__get__"); err == nil {
				return r.call(get, []Value{f, cls, cls})
			}
		}
		return r.newMethod(model.KMeth, f, cls)
	})
	defType(tyStaticmethod, "__get__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__get__", args, 2, 3); err != nil {
			return Value{}, err
		}
		return r.descFn(r.unwrap(args[0]), 0), nil
	})
	for _, t := range []int{tyClassmethod, tyStaticmethod} {
		defType(t, "__init__", func(r *Runtime, args []Value) (Value, error) {
			if err := arity(types[t].name, args[1:], 1, 1); err != nil {
				return Value{}, err
			}
			r.setField(mem.Ref(r.unwrap(args[0]).Payload), 1, args[1])
			return None, nil
		})
	}
	propInit := func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("property", args[1:], 0, 4); err != nil {
			return Value{}, err
		}
		fs := [3]Value{None, None, None}
		for i, n := range []string{"fget", "fset", "fdel"} {
			fs[i] = kwOr(kw, args, 1+i, n, None)
		}
		doc := kwOr(kw, args, 4, "doc", None)
		p, err := r.newProperty(fs[0], fs[1], fs[2], doc)
		if err != nil {
			return Value{}, err
		}
		self := mem.Ref(r.unwrap(args[0]).Payload)
		for i := 1; i <= descDocF+1; i++ {
			r.setField(self, i, r.field(mem.Ref(p.Payload), i))
		}
		return None, nil
	}
	defType(tyProperty, "__init__", nil)
	setTypeKw(tyProperty, "__init__", []string{"fget", "fset", "fdel", "doc"}, propInit)
	defType(tyProperty, "__set_name__", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 3 {
			return Value{}, raise("TypeError", "__set_name__() takes 2 positional arguments but %d were given", len(args)-1)
		}
		r.setField(mem.Ref(r.unwrap(args[0]).Payload), descNameF, args[2])
		return None, nil
	})
	defType(tySuper, "__get__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__get__", args, 2, 3); err != nil {
			return Value{}, err
		}
		s, obj := r.unwrap(args[0]), args[1]
		if obj.Kind == model.KNone || r.methSelf(s).Kind != model.KUnbound {
			return args[0], nil
		}
		if args[0] != s {
			// super_descr_get: a subclass's instance is remade by its own type.
			return r.call(r.classOf(args[0]), []Value{r.methFunc(s), obj})
		}
		return r.construct(tySuper, []Value{r.methFunc(s), obj})
	})
	defType(tySuper, "__init__", func(r *Runtime, args []Value) (Value, error) {
		if len(args) > 3 {
			return Value{}, checkPositional("super()", len(args)-1, 0, 2)
		}
		fresh, err := r.construct(tySuper, args[1:])
		if err != nil {
			return Value{}, err
		}
		ref, f := mem.Ref(r.unwrap(args[0]).Payload), mem.Ref(fresh.Payload)
		r.setField(ref, 0, r.field(f, 0))
		r.setField(ref, 1, r.field(f, 1))
		return None, nil
	})

	for _, t := range []int{tyGenerator, tyCoroutine, tyAsyncGen} {
		defType(t, "__del__", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("__del__", args, 1, 1); err != nil {
				return Value{}, err
			}
			r.genFinalize(args[0])
			return None, nil
		})
	}

	defType(tyMemoryview, "_from_flags", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_from_flags", args, 3, 3); err != nil {
			return Value{}, err
		}
		flags, err := r.clinicInt(args[2])
		if err != nil {
			return Value{}, err
		}
		mv, err := r.call(typeValue(tyMemoryview), args[1:2])
		if err != nil {
			return Value{}, err
		}
		if flags&1 != 0 {
			ro, err := r.getAttrPlain(mv, "readonly")
			if err != nil {
				return Value{}, err
			}
			if ro == Bool(true) {
				return Value{}, raise("BufferError", "Object is not writable.")
			}
		}
		return mv, nil
	})
}

// instanceStateDict is an instance's __dict__ when it holds anything, else None.
func (r *Runtime) instanceStateDict(v Value) (Value, error) {
	d, err := r.getAttrPlain(v, "__dict__")
	if err != nil {
		if r.errIs(err, "AttributeError") {
			return None, nil
		}
		return Value{}, err
	}
	n, err := r.length(d)
	if err != nil || n == 0 {
		return None, err
	}
	return d, nil
}

// indexValue is PyNumber_Index: an int as it is, the int an int subclass's instance carries, else
// what its type's __index__ returns, which must be an int.
func (r *Runtime) indexValue(v Value) (Value, error) {
	if isIntLike(v) {
		return v, nil
	}
	if b, ok := r.baseOf(v); ok && isIntLike(b) {
		return b, nil
	}
	fn, err := r.getAttr(r.classOf(v), "__index__")
	if err != nil {
		return Value{}, raise("TypeError", "'%s' object cannot be interpreted as an integer", r.typeName(v))
	}
	i, err := r.call(fn, []Value{v})
	if err != nil {
		return Value{}, err
	}
	if !isIntLike(i) {
		if b, ok := r.baseOf(i); ok && isIntLike(b) {
			return b, nil
		}
		return Value{}, raise("TypeError", "__index__ returned non-int (type %s)", r.typeName(i))
	}
	return i, nil
}

// cellCompare is cell_richcompare: the contents compared, an empty cell ordered before a full one.
func (r *Runtime) cellCompare(op bytecode.Op, a, b Value) (bool, error) {
	x, y := r.boxGet(uint32(a.Payload)), r.boxGet(uint32(b.Payload))
	if x.Kind != model.KUnbound && y.Kind != model.KUnbound {
		return r.compare(op, x, y)
	}
	l, rr := b2i(y.Kind == model.KUnbound), b2i(x.Kind == model.KUnbound)
	switch op {
	case bytecode.OpPyEq:
		return l == rr, nil
	case bytecode.OpPyNe:
		return l != rr, nil
	case bytecode.OpPyLt:
		return l < rr, nil
	case bytecode.OpPyLe:
		return l <= rr, nil
	case bytecode.OpPyGt:
		return l > rr, nil
	}
	return l >= rr, nil
}
