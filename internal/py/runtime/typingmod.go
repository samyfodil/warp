package runtime

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// _typing is CPython 3.12's Objects/typevarobject.c and Modules/_typingmodule.c (docs/56 §7.48):
// TypeVar, ParamSpec with its args and kwargs, TypeVarTuple and TypeAliasType are native records
// (kinds ioTypeVar ... ioTypeAlias), final classes as CPython's are; Generic is the base class
// whose __class_getitem__ and __init_subclass__ go to typing.py. typing.py does the substitution,
// type checks and unions these types hand it, as typevarobject.c calls into it. The interpreter's
// intrinsics make the type parameters, generic bases and aliases of PEP 695 code (typingIntrinsic).

// Record fields after the kind. A field holds the zero Value for C's NULL.
const (
	tvName = iota
	tvBound
	tvEvalBound
	tvConstraints
	tvEvalConstraints
	tvCovariant
	tvContravariant
	tvInferVariance
)

const (
	psName = iota
	psBound
	psCovariant
	psContravariant
	psInferVariance
)

const psaOrigin = 0

const tvtName = 0

const (
	taName = iota
	taTypeParams
	taComputeValue
	taValue
	taModule
)

func (r *Runtime) typingClass(name string) (Value, error) {
	if c, ok := r.hostClasses["_typing."+name]; ok {
		return c, nil
	}
	if _, err := r.importModule("_typing"); err != nil {
		return Value{}, err
	}
	return r.hostClasses["_typing."+name], nil
}

// typingCall is call_typing_func_object: typing.py's name called with args.
func (r *Runtime) typingCall(name string, args ...Value) (Value, error) {
	t, err := r.importModule("typing")
	if err != nil {
		return Value{}, err
	}
	fn, err := r.getAttr(t, name)
	if err != nil {
		return Value{}, err
	}
	return r.call(fn, args)
}

// typingTypeCheck is type_check: None as its type, else typing._type_check(arg, msg).
func (r *Runtime) typingTypeCheck(arg Value, msg string) (Value, error) {
	if arg.Kind == model.KNone {
		return typeValue(tyNone), nil
	}
	m, err := r.newStr(msg)
	if err != nil {
		return Value{}, err
	}
	return r.typingCall("_type_check", arg, m)
}

// typingCaller is caller(): the module of the Python function running, None for none.
func (r *Runtime) typingCaller() Value {
	if len(r.frames) == 0 {
		return None
	}
	f := r.frames[len(r.frames)-1]
	if f.globals == 0 {
		// The program's globals, the view.
		if v, err := r.globalGet("__name__"); err == nil && v.Kind != 0 {
			return v
		}
		return None
	}
	if v, ok := r.dictGetStr(f.globals, "__name__"); ok {
		return v
	}
	return None
}

func (r *Runtime) typingKind(v Value) (mem.Ref, int, bool) {
	st, k, ok := r.ioKind(v)
	if !ok || k < ioTypeVar || k > ioTypeAlias {
		return 0, 0, false
	}
	return st, k, true
}

// isTypeVarTuple is Py_IS_TYPE(param, typevartuple_type).
func (r *Runtime) isTypeVarTuple(v Value) bool {
	_, k, ok := r.typingKind(v)
	return ok && k == ioTypeVarTuple
}

func (r *Runtime) isTypeAliasType(v Value) bool {
	_, k, ok := r.typingKind(v)
	return ok && k == ioTypeAlias
}

// unpackTypeVarTuples is unpack_typevartuples: params with each TypeVarTuple as typing.Unpack[it].
func (r *Runtime) unpackTypeVarTuples(params Value) (Value, error) {
	items := r.tupleItems(params)
	found := false
	for _, p := range items {
		found = found || r.isTypeVarTuple(p)
	}
	if !found {
		return params, nil
	}
	out := make([]Value, len(items))
	for i, p := range items {
		out[i] = p
		if r.isTypeVarTuple(p) {
			u, err := r.typeVarTupleUnpack(p)
			if err != nil {
				return Value{}, err
			}
			r.hold(u)
			out[i] = u
		}
	}
	return r.newTuple(out)
}

// typeVarTupleUnpack is typevartuple_unpack: typing.Unpack[tvt].
func (r *Runtime) typeVarTupleUnpack(tvt Value) (Value, error) {
	t, err := r.importModule("typing")
	if err != nil {
		return Value{}, err
	}
	unpack, err := r.getAttr(t, "Unpack")
	if err != nil {
		return Value{}, err
	}
	return r.getItem(unpack, tvt)
}

// newTypeVar is typevar_alloc; module, when given, is its __module__.
func (r *Runtime) newTypeVar(name, bound, evalBound, constraints, evalConstraints Value, covariant, contravariant, infer bool, module Value) (Value, error) {
	cls, err := r.typingClass("TypeVar")
	if err != nil {
		return Value{}, err
	}
	tv, err := r.ioNew(cls, ioTypeVar, name, bound, evalBound, constraints, evalConstraints,
		rawInt(int64(b2i(covariant))), rawInt(int64(b2i(contravariant))), rawInt(int64(b2i(infer))))
	if err != nil {
		return Value{}, err
	}
	if module.Kind != 0 {
		if err := r.setAttr(tv, "__module__", module); err != nil {
			return Value{}, err
		}
	}
	return tv, nil
}

// newParamSpec is paramspec_alloc.
func (r *Runtime) newParamSpec(name, bound Value, covariant, contravariant, infer bool, module Value) (Value, error) {
	cls, err := r.typingClass("ParamSpec")
	if err != nil {
		return Value{}, err
	}
	ps, err := r.ioNew(cls, ioParamSpec, name, bound, rawInt(int64(b2i(covariant))), rawInt(int64(b2i(contravariant))), rawInt(int64(b2i(infer))))
	if err != nil {
		return Value{}, err
	}
	if module.Kind != 0 {
		if err := r.setAttr(ps, "__module__", module); err != nil {
			return Value{}, err
		}
	}
	return ps, nil
}

// newTypeVarTuple is typevartuple_alloc.
func (r *Runtime) newTypeVarTuple(name, module Value) (Value, error) {
	cls, err := r.typingClass("TypeVarTuple")
	if err != nil {
		return Value{}, err
	}
	tvt, err := r.ioNew(cls, ioTypeVarTuple, name)
	if err != nil {
		return Value{}, err
	}
	if module.Kind != 0 {
		if err := r.setAttr(tvt, "__module__", module); err != nil {
			return Value{}, err
		}
	}
	return tvt, nil
}

// newTypeAlias is typealias_alloc: type_params None is none.
func (r *Runtime) newTypeAlias(name, typeParams, computeValue, val, module Value) (Value, error) {
	cls, err := r.typingClass("TypeAliasType")
	if err != nil {
		return Value{}, err
	}
	if typeParams.Kind == model.KNone {
		typeParams = Value{}
	}
	return r.ioNew(cls, ioTypeAlias, name, typeParams, computeValue, val, module)
}

// typingIntrinsic is what the interpreter's PEP 695 intrinsics make (_Py_make_typevar,
// _Py_make_paramspec, _Py_make_typevartuple, _Py_subscript_generic, _Py_make_typealias).
func (r *Runtime) typingIntrinsic(which uint16, args []Value) (Value, error) {
	null := func(v Value) Value {
		if v.Kind == model.KNone {
			return Value{}
		}
		return v
	}
	switch which {
	case bytecode.PyIntrTypeVar:
		return r.newTypeVar(args[0], Value{}, null(args[1]), Value{}, null(args[2]), false, false, true, Value{})
	case bytecode.PyIntrParamSpec:
		return r.newParamSpec(args[0], Value{}, false, false, true, Value{})
	case bytecode.PyIntrTypeVarTuple:
		return r.newTypeVarTuple(args[0], Value{})
	case bytecode.PyIntrSubscriptGeneric:
		params, err := r.unpackTypeVarTuples(args[0])
		if err != nil {
			return Value{}, err
		}
		r.hold(params)
		g, err := r.typingClass("Generic")
		if err != nil {
			return Value{}, err
		}
		return r.typingCall("_GenericAlias", g, params)
	case bytecode.PyIntrTypeAlias:
		return r.newTypeAlias(args[0], args[1], args[2], Value{}, Value{})
	}
	return Value{}, raise("SystemError", "unknown typing intrinsic %d", which)
}

// typeVarState is self's TypeVar record, or the TypeError a method of it raises for another self.
func (r *Runtime) typingState(self Value, kind int, method string) (mem.Ref, error) {
	return r.ioState(self, kind, method)
}

// variance is the repr of a type variable: its name, +, - or ~ first unless its variance is
// inferred.
func (r *Runtime) varianceRepr(name Value, covariant, contravariant, infer bool) (Value, error) {
	if infer {
		return name, nil
	}
	n, _ := r.strValue(name)
	c := "~"
	switch {
	case covariant:
		c = "+"
	case contravariant:
		c = "-"
	}
	return r.newStr(c + n)
}

// typingNewArgs parses a TypeVar or ParamSpec constructor's arguments as its clinic parser does:
// name positional or by keyword, varargs into rest when varargs, the keyword-only rest by name.
func (r *Runtime) typingNewArgs(fname string, args []Value, kwn []string, kwv []Value, varargs bool, kwonly []string) (name Value, rest []Value, kw map[string]Value, err error) {
	kw = map[string]Value{}
	if len(args) > 0 {
		name = args[0]
		rest = args[1:]
	}
	if !varargs && len(rest) > 0 {
		return Value{}, nil, nil, raise("TypeError", "%s() takes at most 1 positional argument (%d given)", fname, len(args))
	}
	for i, k := range kwn {
		switch {
		case k == "name":
			if name.Kind != 0 {
				return Value{}, nil, nil, raise("TypeError", "argument for %s() given by name ('name') and position (1)", fname)
			}
			name = kwv[i]
		case indexOf(kwonly, k) >= 0:
			kw[k] = kwv[i]
		default:
			return Value{}, nil, nil, raise("TypeError", "%s() got an unexpected keyword argument '%s'", fname, k)
		}
	}
	if name.Kind == 0 {
		return Value{}, nil, nil, raise("TypeError", "%s() missing required argument 'name' (pos 1)", fname)
	}
	if r.unwrap(name).Kind != value.KindString {
		return Value{}, nil, nil, raise("TypeError", "%s() argument 'name' must be str, not %s", fname, r.typeName(name))
	}
	return name, rest, kw, nil
}

// typingFlag is a clinic bool converter: an argument not given is false.
func (r *Runtime) typingFlag(kw map[string]Value, k string) (bool, error) {
	v, ok := kw[k]
	if !ok {
		return false, nil
	}
	return r.truth(v)
}

// typingSubstArg parses a __typing_subst__ or __typing_prepare_subst__ call: self, then the named
// parameters, positionally or by keyword.
func (r *Runtime) typingSubstArgs(fname string, args []Value, kwn []string, kwv []Value, names ...string) ([]Value, error) {
	p := clinicParser{fname, 0, names}
	return p.unpack(args[1:], kwn, kwv, len(names), len(names))
}

var typingMembers = map[string][]member{}
var typingAttrs = map[string][]nativeAttr{}

func lazyInit111() {
	method := func(kind int, name string, lo, hi int, fn func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error)) member {
		return member{name, methodFn(name, func(r *Runtime, args []Value) (Value, error) {
			if len(args) == 0 {
				return Value{}, raise("TypeError", "descriptor '%s' needs an argument", name)
			}
			st, err := r.typingState(args[0], kind, name)
			if err != nil {
				return Value{}, err
			}
			if err := arity(name, args[1:], lo, hi); err != nil {
				return Value{}, err
			}
			return fn(r, st, args[0], args[1:])
		})}
	}
	field := func(kind int, name string, i int, isBool bool) nativeAttr {
		return nativeAttr{name, true, methodFn(name, func(r *Runtime, args []Value) (Value, error) {
			st, err := r.typingState(args[0], kind, name)
			if err != nil {
				return Value{}, err
			}
			if isBool {
				return Bool(r.ioInt(st, i) != 0), nil
			}
			v := r.ioField(st, i)
			if v.Kind == 0 {
				return None, nil
			}
			return v, nil
		}), -1}
	}
	getset := func(kind int, name string, fn func(r *Runtime, st mem.Ref, self Value) (Value, error)) nativeAttr {
		return nativeAttr{name, false, methodFn(name, func(r *Runtime, args []Value) (Value, error) {
			st, err := r.typingState(args[0], kind, name)
			if err != nil {
				return Value{}, err
			}
			return fn(r, st, args[0])
		}), -1}
	}
	mroEntries := func(kind int, tname string) member {
		return method(kind, "__mro_entries__", 1, 1, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
			return Value{}, raise("TypeError", "Cannot subclass an instance of %s", tname)
		})
	}
	reduce := func(kind, nameField int) member {
		return method(kind, "__reduce__", 0, 0, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
			return r.ioField(st, nameField), nil
		})
	}
	makeUnion := func(kind int) []member {
		return []member{
			method(kind, "__or__", 1, 1, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
				return r.typingCall("_make_union", self, args[0])
			}),
			{"__ror__", methodFn("__ror__", func(r *Runtime, args []Value) (Value, error) {
				if err := arity("__ror__", args, 2, 2); err != nil {
					return Value{}, err
				}
				return r.typingCall("_make_union", args[1], args[0])
			})},
		}
	}

	// TypeVar.
	typingMembers["TypeVar"] = append([]member{
		{"__new__", methodKw("__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			name, constraints, kw, err := r.typingNewArgs("typevar", args[1:], kwn, kwv, true, []string{"bound", "covariant", "contravariant", "infer_variance"})
			if err != nil {
				return Value{}, err
			}
			bound := None
			if b, ok := kw["bound"]; ok {
				bound = b
			}
			cov, err := r.typingFlag(kw, "covariant")
			if err != nil {
				return Value{}, err
			}
			contra, err := r.typingFlag(kw, "contravariant")
			if err != nil {
				return Value{}, err
			}
			infer, err := r.typingFlag(kw, "infer_variance")
			if err != nil {
				return Value{}, err
			}
			if cov && contra {
				return Value{}, raise("ValueError", "Bivariant types are not supported.")
			}
			if infer && (cov || contra) {
				return Value{}, raise("ValueError", "Variance cannot be specified with infer_variance.")
			}
			b := Value{}
			if bound.Kind != model.KNone {
				if b, err = r.typingTypeCheck(bound, "Bound must be a type."); err != nil {
					return Value{}, err
				}
				r.hold(b)
			}
			cs := Value{}
			switch {
			case len(constraints) == 1:
				return Value{}, raise("TypeError", "A single constraint is not allowed")
			case len(constraints) > 1 && b.Kind != 0:
				return Value{}, raise("TypeError", "Constraints cannot be combined with bound=...")
			case len(constraints) > 1:
				if cs, err = r.newTuple(constraints); err != nil {
					return Value{}, err
				}
				r.hold(cs)
			}
			return r.newTypeVar(name, b, Value{}, cs, Value{}, cov, contra, infer, r.typingCaller())
		})},
		method(ioTypeVar, "__repr__", 0, 0, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
			return r.varianceRepr(r.ioField(st, tvName), r.ioInt(st, tvCovariant) != 0, r.ioInt(st, tvContravariant) != 0, r.ioInt(st, tvInferVariance) != 0)
		}),
		{"__typing_subst__", methodKw("__typing_subst__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			if _, err := r.typingState(args[0], ioTypeVar, "__typing_subst__"); err != nil {
				return Value{}, err
			}
			a, err := r.typingSubstArgs("__typing_subst__", args, kwn, kwv, "arg")
			if err != nil {
				return Value{}, err
			}
			return r.typingCall("_typevar_subst", args[0], a[0])
		})},
		reduce(ioTypeVar, tvName),
		mroEntries(ioTypeVar, "TypeVar"),
	}, makeUnion(ioTypeVar)...)
	typingAttrs["TypeVar"] = []nativeAttr{
		field(ioTypeVar, "__name__", tvName, false),
		field(ioTypeVar, "__covariant__", tvCovariant, true),
		field(ioTypeVar, "__contravariant__", tvContravariant, true),
		field(ioTypeVar, "__infer_variance__", tvInferVariance, true),
		getset(ioTypeVar, "__bound__", func(r *Runtime, st mem.Ref, self Value) (Value, error) {
			if b := r.ioField(st, tvBound); b.Kind != 0 {
				return b, nil
			}
			eb := r.ioField(st, tvEvalBound)
			if eb.Kind == 0 {
				return None, nil
			}
			b, err := r.call(eb, nil)
			if err != nil {
				return Value{}, err
			}
			r.ioSetField(st, tvBound, b)
			return b, nil
		}),
		getset(ioTypeVar, "__constraints__", func(r *Runtime, st mem.Ref, self Value) (Value, error) {
			if c := r.ioField(st, tvConstraints); c.Kind != 0 {
				return c, nil
			}
			ec := r.ioField(st, tvEvalConstraints)
			if ec.Kind == 0 {
				return r.newTuple(nil)
			}
			c, err := r.call(ec, nil)
			if err != nil {
				return Value{}, err
			}
			r.ioSetField(st, tvConstraints, c)
			return c, nil
		}),
	}

	// ParamSpecArgs and ParamSpecKwargs.
	for _, k := range []struct {
		name, suffix string
		kind         int
	}{{"ParamSpecArgs", "args", ioParamSpecArgs}, {"ParamSpecKwargs", "kwargs", ioParamSpecKwargs}} {
		k := k
		typingMembers[k.name] = []member{
			{"__new__", methodKw("__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
				fname := map[string]string{"ParamSpecArgs": "paramspecargs", "ParamSpecKwargs": "paramspeckwargs"}[k.name]
				p := clinicParser{fname, 0, []string{"origin"}}
				a, err := p.unpack(args[1:], kwn, kwv, 1, 1)
				if err != nil {
					return Value{}, err
				}
				return r.ioNew(args[0], k.kind, a[0])
			})},
			method(k.kind, "__repr__", 0, 0, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
				origin := r.ioField(st, psaOrigin)
				if ost, ok, _ := r.typingKindOf(origin, ioParamSpec); ok {
					n, _ := r.strValue(r.ioField(ost, psName))
					return r.newStr(n + "." + k.suffix)
				}
				return r.newStr(r.repr(origin) + "." + k.suffix)
			}),
			{"__eq__", methodFn("__eq__", func(r *Runtime, args []Value) (Value, error) {
				return r.paramSpecAttrCompare(k.kind, args, true)
			})},
			{"__ne__", methodFn("__ne__", func(r *Runtime, args []Value) (Value, error) {
				return r.paramSpecAttrCompare(k.kind, args, false)
			})},
			{"__hash__", -1},
			mroEntries(k.kind, k.name),
		}
		typingAttrs[k.name] = []nativeAttr{field(k.kind, "__origin__", psaOrigin, false)}
	}

	// ParamSpec.
	typingMembers["ParamSpec"] = append([]member{
		{"__new__", methodKw("__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			name, _, kw, err := r.typingNewArgs("paramspec", args[1:], kwn, kwv, false, []string{"bound", "covariant", "contravariant", "infer_variance"})
			if err != nil {
				return Value{}, err
			}
			cov, err := r.typingFlag(kw, "covariant")
			if err != nil {
				return Value{}, err
			}
			contra, err := r.typingFlag(kw, "contravariant")
			if err != nil {
				return Value{}, err
			}
			infer, err := r.typingFlag(kw, "infer_variance")
			if err != nil {
				return Value{}, err
			}
			if cov && contra {
				return Value{}, raise("ValueError", "Bivariant types are not supported.")
			}
			if infer && (cov || contra) {
				return Value{}, raise("ValueError", "Variance cannot be specified with infer_variance.")
			}
			// bound=None is passed on to the type check, which makes it NoneType.
			b := None
			if v, ok := kw["bound"]; ok {
				b = v
			}
			if b, err = r.typingTypeCheck(b, "Bound must be a type."); err != nil {
				return Value{}, err
			}
			r.hold(b)
			return r.newParamSpec(name, b, cov, contra, infer, r.typingCaller())
		})},
		method(ioParamSpec, "__repr__", 0, 0, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
			return r.varianceRepr(r.ioField(st, psName), r.ioInt(st, psCovariant) != 0, r.ioInt(st, psContravariant) != 0, r.ioInt(st, psInferVariance) != 0)
		}),
		{"__typing_subst__", methodKw("__typing_subst__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			if _, err := r.typingState(args[0], ioParamSpec, "__typing_subst__"); err != nil {
				return Value{}, err
			}
			a, err := r.typingSubstArgs("__typing_subst__", args, kwn, kwv, "arg")
			if err != nil {
				return Value{}, err
			}
			return r.typingCall("_paramspec_subst", args[0], a[0])
		})},
		{"__typing_prepare_subst__", methodKw("__typing_prepare_subst__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			if _, err := r.typingState(args[0], ioParamSpec, "__typing_prepare_subst__"); err != nil {
				return Value{}, err
			}
			a, err := r.typingSubstArgs("__typing_prepare_subst__", args, kwn, kwv, "alias", "args")
			if err != nil {
				return Value{}, err
			}
			return r.typingCall("_paramspec_prepare_subst", args[0], a[0], a[1])
		})},
		reduce(ioParamSpec, psName),
		mroEntries(ioParamSpec, "ParamSpec"),
	}, makeUnion(ioParamSpec)...)
	typingAttrs["ParamSpec"] = []nativeAttr{
		field(ioParamSpec, "__name__", psName, false),
		field(ioParamSpec, "__bound__", psBound, false),
		field(ioParamSpec, "__covariant__", psCovariant, true),
		field(ioParamSpec, "__contravariant__", psContravariant, true),
		field(ioParamSpec, "__infer_variance__", psInferVariance, true),
		getset(ioParamSpec, "args", func(r *Runtime, st mem.Ref, self Value) (Value, error) {
			c, err := r.typingClass("ParamSpecArgs")
			if err != nil {
				return Value{}, err
			}
			return r.ioNew(c, ioParamSpecArgs, self)
		}),
		getset(ioParamSpec, "kwargs", func(r *Runtime, st mem.Ref, self Value) (Value, error) {
			c, err := r.typingClass("ParamSpecKwargs")
			if err != nil {
				return Value{}, err
			}
			return r.ioNew(c, ioParamSpecKwargs, self)
		}),
	}

	// TypeVarTuple.
	typingMembers["TypeVarTuple"] = []member{
		{"__new__", methodKw("__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			name, _, _, err := r.typingNewArgs("typevartuple", args[1:], kwn, kwv, false, nil)
			if err != nil {
				return Value{}, err
			}
			return r.newTypeVarTuple(name, r.typingCaller())
		})},
		method(ioTypeVarTuple, "__repr__", 0, 0, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
			return r.ioField(st, tvtName), nil
		}),
		method(ioTypeVarTuple, "__iter__", 0, 0, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
			u, err := r.typeVarTupleUnpack(self)
			if err != nil {
				return Value{}, err
			}
			r.hold(u)
			t, err := r.newTuple([]Value{u})
			if err != nil {
				return Value{}, err
			}
			r.hold(t)
			return r.getIter(t)
		}),
		{"__typing_subst__", methodKw("__typing_subst__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			if _, err := r.typingState(args[0], ioTypeVarTuple, "__typing_subst__"); err != nil {
				return Value{}, err
			}
			if _, err := r.typingSubstArgs("__typing_subst__", args, kwn, kwv, "arg"); err != nil {
				return Value{}, err
			}
			return Value{}, raise("TypeError", "Substitution of bare TypeVarTuple is not supported")
		})},
		{"__typing_prepare_subst__", methodKw("__typing_prepare_subst__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			if _, err := r.typingState(args[0], ioTypeVarTuple, "__typing_prepare_subst__"); err != nil {
				return Value{}, err
			}
			a, err := r.typingSubstArgs("__typing_prepare_subst__", args, kwn, kwv, "alias", "args")
			if err != nil {
				return Value{}, err
			}
			return r.typingCall("_typevartuple_prepare_subst", args[0], a[0], a[1])
		})},
		reduce(ioTypeVarTuple, tvtName),
		mroEntries(ioTypeVarTuple, "TypeVarTuple"),
	}
	typingAttrs["TypeVarTuple"] = []nativeAttr{field(ioTypeVarTuple, "__name__", tvtName, false)}

	// TypeAliasType.
	typingMembers["TypeAliasType"] = []member{
		{"__new__", methodKw("__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			p := clinicParser{"typealias", 0, []string{"name", "value", "type_params"}}
			a, err := p.unpackKw(args[1:], kwn, kwv, 2, 2, 0)
			if err != nil {
				return Value{}, err
			}
			if r.unwrap(a[0]).Kind != value.KindString {
				return Value{}, raise("TypeError", "typealias() argument 'name' must be str, not %s", r.typeName(a[0]))
			}
			tp := a[2]
			if tp.Kind != 0 && r.unwrap(tp).Kind != model.KTuple {
				return Value{}, raise("TypeError", "type_params must be a tuple")
			}
			return r.newTypeAlias(a[0], tp, Value{}, a[1], r.typingCaller())
		})},
		method(ioTypeAlias, "__repr__", 0, 0, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
			return r.ioField(st, taName), nil
		}),
		method(ioTypeAlias, "__getitem__", 1, 1, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
			if r.ioField(st, taTypeParams).Kind == 0 {
				return Value{}, raise("TypeError", "Only generic type aliases are subscriptable")
			}
			return r.subscriptAlias(self, args[0])
		}),
		method(ioTypeAlias, "__or__", 1, 1, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
			if v, ok, err := r.union(self, args[0]); ok || err != nil {
				return v, err
			}
			return Value{Kind: model.KNotImplemented, Payload: 0}, nil
		}),
		{"__ror__", methodFn("__ror__", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("__ror__", args, 2, 2); err != nil {
				return Value{}, err
			}
			if v, ok, err := r.union(args[1], args[0]); ok || err != nil {
				return v, err
			}
			return Value{Kind: model.KNotImplemented, Payload: 0}, nil
		})},
		reduce(ioTypeAlias, taName),
	}
	typingAttrs["TypeAliasType"] = []nativeAttr{
		field(ioTypeAlias, "__name__", taName, false),
		getset(ioTypeAlias, "__parameters__", func(r *Runtime, st mem.Ref, self Value) (Value, error) {
			tp := r.ioField(st, taTypeParams)
			if tp.Kind == 0 {
				return r.newTuple(nil)
			}
			return r.unpackTypeVarTuples(tp)
		}),
		getset(ioTypeAlias, "__type_params__", func(r *Runtime, st mem.Ref, self Value) (Value, error) {
			tp := r.ioField(st, taTypeParams)
			if tp.Kind == 0 {
				return r.newTuple(nil)
			}
			return tp, nil
		}),
		getset(ioTypeAlias, "__value__", func(r *Runtime, st mem.Ref, self Value) (Value, error) {
			if v := r.ioField(st, taValue); v.Kind != 0 {
				return v, nil
			}
			v, err := r.call(r.ioField(st, taComputeValue), nil)
			if err != nil {
				return Value{}, err
			}
			r.ioSetField(st, taValue, v)
			return v, nil
		}),
		getset(ioTypeAlias, "__module__", func(r *Runtime, st mem.Ref, self Value) (Value, error) {
			if m := r.ioField(st, taModule); m.Kind != 0 {
				return m, nil
			}
			if cv := r.ioField(st, taComputeValue); cv.Kind == value.KindFunction {
				return r.getAttr(cv, "__module__")
			}
			return None, nil
		}),
	}

	// Generic: what it does is typing.py's.
	genericCall := func(name string) func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		return func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			t, err := r.importModule("typing")
			if err != nil {
				return Value{}, err
			}
			fn, err := r.getAttr(t, name)
			if err != nil {
				return Value{}, err
			}
			return r.callKw(fn, args, kwn, kwv)
		}
	}
	typingMembers["Generic"] = []member{
		{"__class_getitem__", methodKw("__class_getitem__", genericCall("_generic_class_getitem"))},
		{"__init_subclass__", methodKw("__init_subclass__", genericCall("_generic_init_subclass"))},
	}

	modFn("_typing", "_idfunc", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_idfunc", args, 1, 1); err != nil {
			return Value{}, err
		}
		return args[0], nil
	})
	spec("_typing").consts = func(r *Runtime) ([]moduleConst, error) {
		doc, err := r.newStr("Accelerators for the typing module.\n")
		if err != nil {
			return nil, err
		}
		consts := []moduleConst{{"__doc__", doc}}
		for _, name := range []string{"TypeVar", "ParamSpec", "ParamSpecArgs", "ParamSpecKwargs", "TypeVarTuple", "TypeAliasType", "Generic"} {
			cls, err := r.typingMakeClass(name)
			if err != nil {
				return nil, err
			}
			consts = append(consts, moduleConst{name, cls})
		}
		return consts, nil
	}
}

// typingMakeClass makes the native class name: its methods, members and getsets, its doc, and,
// but for Generic, CPython's refusal of subclasses.
func (r *Runtime) typingMakeClass(name string) (Value, error) {
	var ms []member
	var extra []moduleConst
	for _, m := range typingMembers[name] {
		switch {
		case m.id < 0:
			extra = append(extra, moduleConst{m.name, None})
		case m.name == "__class_getitem__" || m.name == "__init_subclass__":
			cm, err := r.newDesc(descClass, Value{Kind: model.KBuiltin, Payload: uint64(m.id)}, None, None)
			if err != nil {
				return Value{}, err
			}
			extra = append(extra, moduleConst{m.name, cm})
		default:
			ms = append(ms, m)
		}
	}
	doc, err := r.newStr(typingDocs[name])
	if err != nil {
		return Value{}, err
	}
	extra = append(extra, moduleConst{"__doc__", doc})
	cls, err := r.goClass("typing", name, typeValue(tyObject), ms, extra...)
	if err != nil {
		return Value{}, err
	}
	r.hold(cls)
	if err := r.addNativeAttrs(cls, typingAttrs[name]); err != nil {
		return Value{}, err
	}
	// What CPython's flags say of its instances' __dict__ and weak references.
	if f, ok := r.cTypeFlags(cls); ok && f&tpManagedDict == 0 {
		if err := r.markNoDict(cls); err != nil {
			return Value{}, err
		}
		if f&tpManagedWeakref != 0 {
			if err := r.markWeakList(cls); err != nil {
				return Value{}, err
			}
		}
	}
	if r.hostClasses == nil {
		r.hostClasses = map[string]Value{}
	}
	r.forever(cls)
	r.hostClasses["_typing."+name] = cls
	if name != "Generic" {
		r.markFinal(cls, "typing."+name)
	}
	return cls, nil
}

// typingKindOf is v's record when v is of kind.
func (r *Runtime) typingKindOf(v Value, kind int) (mem.Ref, bool, error) {
	st, k, ok := r.typingKind(v)
	return st, ok && k == kind, nil
}

// paramSpecAttrCompare is paramspecattr_richcompare: two of one type compare their origins.
func (r *Runtime) paramSpecAttrCompare(kind int, args []Value, eq bool) (Value, error) {
	if err := arity("__eq__", args, 2, 2); err != nil {
		return Value{}, err
	}
	a, b := args[0], args[1]
	sa, oka, _ := r.typingKindOf(a, kind)
	sb, okb, _ := r.typingKindOf(b, kind)
	if !oka || !okb || r.classOf(a) != r.classOf(b) {
		return Value{Kind: model.KNotImplemented, Payload: 0}, nil
	}
	op := bytecode.OpPyEq
	if !eq {
		op = bytecode.OpPyNe
	}
	return r.cmpValue(op, r.ioField(sa, psaOrigin), r.ioField(sb, psaOrigin))
}

// typingDocs are the types' docs, typevarobject.c's.
var typingDocs = map[string]string{
	"TypeVar":         "Type variable.\n\nThe preferred way to construct a type variable is via the dedicated\nsyntax for generic functions, classes, and type aliases::\n\n    class Sequence[T]:  # T is a TypeVar\n        ...\n\nThis syntax can also be used to create bound and constrained type\nvariables::\n\n    # S is a TypeVar bound to str\n    class StrSequence[S: str]:\n        ...\n\n    # A is a TypeVar constrained to str or bytes\n    class StrOrBytesSequence[A: (str, bytes)]:\n        ...\n\nHowever, if desired, reusable type variables can also be constructed\nmanually, like so::\n\n   T = TypeVar('T')  # Can be anything\n   S = TypeVar('S', bound=str)  # Can be any subtype of str\n   A = TypeVar('A', str, bytes)  # Must be exactly str or bytes\n\nType variables exist primarily for the benefit of static type\ncheckers.  They serve as the parameters for generic types as well\nas for generic function and type alias definitions.\n\nThe variance of type variables is inferred by type checkers when they\nare created through the type parameter syntax and when\n``infer_variance=True`` is passed. Manually created type variables may\nbe explicitly marked covariant or contravariant by passing\n``covariant=True`` or ``contravariant=True``. By default, manually\ncreated type variables are invariant. See PEP 484 and PEP 695 for more\ndetails.\n",
	"ParamSpec":       "Parameter specification variable.\n\nThe preferred way to construct a parameter specification is via the\ndedicated syntax for generic functions, classes, and type aliases,\nwhere the use of '**' creates a parameter specification::\n\n    type IntFunc[**P] = Callable[P, int]\n\nFor compatibility with Python 3.11 and earlier, ParamSpec objects\ncan also be created as follows::\n\n    P = ParamSpec('P')\n\nParameter specification variables exist primarily for the benefit of\nstatic type checkers.  They are used to forward the parameter types of\none callable to another callable, a pattern commonly found in\nhigher-order functions and decorators.  They are only valid when used\nin ``Concatenate``, or as the first argument to ``Callable``, or as\nparameters for user-defined Generics. See class Generic for more\ninformation on generic types.\n\nAn example for annotating a decorator::\n\n    def add_logging[**P, T](f: Callable[P, T]) -> Callable[P, T]:\n        '''A type-safe decorator to add logging to a function.'''\n        def inner(*args: P.args, **kwargs: P.kwargs) -> T:\n            logging.info(f'{f.__name__} was called')\n            return f(*args, **kwargs)\n        return inner\n\n    @add_logging\n    def add_two(x: float, y: float) -> float:\n        '''Add two numbers together.'''\n        return x + y\n\nParameter specification variables can be introspected. e.g.::\n\n    >>> P = ParamSpec(\"P\")\n    >>> P.__name__\n    'P'\n\nNote that only parameter specification variables defined in the global\nscope can be pickled.\n",
	"ParamSpecArgs":   "The args for a ParamSpec object.\n\nGiven a ParamSpec object P, P.args is an instance of ParamSpecArgs.\n\nParamSpecArgs objects have a reference back to their ParamSpec::\n\n    >>> P = ParamSpec(\"P\")\n    >>> P.args.__origin__ is P\n    True\n\nThis type is meant for runtime introspection and has no special meaning\nto static type checkers.\n",
	"ParamSpecKwargs": "The kwargs for a ParamSpec object.\n\nGiven a ParamSpec object P, P.kwargs is an instance of ParamSpecKwargs.\n\nParamSpecKwargs objects have a reference back to their ParamSpec::\n\n    >>> P = ParamSpec(\"P\")\n    >>> P.kwargs.__origin__ is P\n    True\n\nThis type is meant for runtime introspection and has no special meaning\nto static type checkers.\n",
	"TypeVarTuple":    "Type variable tuple. A specialized form of type variable that enables\nvariadic generics.\n\nThe preferred way to construct a type variable tuple is via the\ndedicated syntax for generic functions, classes, and type aliases,\nwhere a single '*' indicates a type variable tuple::\n\n    def move_first_element_to_last[T, *Ts](tup: tuple[T, *Ts]) -> tuple[*Ts, T]:\n        return (*tup[1:], tup[0])\n\nFor compatibility with Python 3.11 and earlier, TypeVarTuple objects\ncan also be created as follows::\n\n    Ts = TypeVarTuple('Ts')  # Can be given any name\n\nJust as a TypeVar (type variable) is a placeholder for a single type,\na TypeVarTuple is a placeholder for an *arbitrary* number of types. For\nexample, if we define a generic class using a TypeVarTuple::\n\n    class C[*Ts]: ...\n\nThen we can parameterize that class with an arbitrary number of type\narguments::\n\n    C[int]       # Fine\n    C[int, str]  # Also fine\n    C[()]        # Even this is fine\n\nFor more details, see PEP 646.\n\nNote that only TypeVarTuples defined in the global scope can be\npickled.\n",
	"TypeAliasType":   "Type alias.\n\nType aliases are created through the type statement::\n\n    type Alias = int\n\nIn this example, Alias and int will be treated equivalently by static\ntype checkers.\n\nAt runtime, Alias is an instance of TypeAliasType. The __name__\nattribute holds the name of the type alias. The value of the type alias\nis stored in the __value__ attribute. It is evaluated lazily, so the\nvalue is computed only if the attribute is accessed.\n\nType aliases can also be generic::\n\n    type ListOrSet[T] = list[T] | set[T]\n\nIn this case, the type parameters of the alias are stored in the\n__type_params__ attribute.\n\nSee PEP 695 for more information.\n",
	"Generic":         "Abstract base class for generic types.\n\nOn Python 3.12 and newer, generic classes implicitly inherit from\nGeneric when they declare a parameter list after the class's name::\n\n    class Mapping[KT, VT]:\n        def __getitem__(self, key: KT) -> VT:\n            ...\n        # Etc.\n\nOn older versions of Python, however, generic classes have to\nexplicitly inherit from Generic.\n\nAfter a class has been declared to be generic, it can then be used as\nfollows::\n\n    def lookup_name[KT, VT](mapping: Mapping[KT, VT], key: KT, default: VT) -> VT:\n        try:\n            return mapping[key]\n        except KeyError:\n            return default\n",
}

func init() { lazyInits = append(lazyInits, lazyInit111) }
