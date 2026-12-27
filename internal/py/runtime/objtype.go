package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// object's and type's own methods as Objects/typeobject.c has them (docs/56 §7.60): the pickling
// protocol (__reduce_ex__, __reduce__, __getstate__), __sizeof__, __dir__, __subclasshook__, and
// type's mro, __subclasses__, __prepare__ and __dir__.

func lazyInit49() {
	defType(tyObject, "__reduce_ex__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__reduce_ex__", args, 2, 2); err != nil {
			return Value{}, err
		}
		proto, err := r.clinicInt(args[1])
		if err != nil {
			return Value{}, err
		}
		self := args[0]
		red, err := r.getAttr(r.classOf(self), "__reduce__")
		if err != nil {
			return Value{}, err
		}
		if !r.isTypeMethod(red, tyObject, "__reduce__") {
			m, err := r.getAttr(self, "__reduce__")
			if err != nil {
				return Value{}, err
			}
			return r.call(m, nil)
		}
		return r.commonReduce(self, int64(proto))
	})
	defType(tyObject, "__reduce__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__reduce__", args, 1, 1); err != nil {
			return Value{}, err
		}
		return r.commonReduce(args[0], 0)
	})
	defType(tyObject, "__getstate__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__getstate__", args, 1, 1); err != nil {
			return Value{}, err
		}
		return r.defaultState(args[0], false)
	})
	defType(tyObject, "__sizeof__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__sizeof__", args, 1, 1); err != nil {
			return Value{}, err
		}
		return Int(int64(r.sizeOf(args[0]))), nil
	})
	defType(tyObject, "__dir__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__dir__", args, 1, 1); err != nil {
			return Value{}, err
		}
		return r.objectDir(args[0])
	})
	defType(tyObject, "__subclasshook__", func(r *Runtime, args []Value) (Value, error) {
		return Value{Kind: model.KNotImplemented, Payload: 0}, nil
	})
	defType(tyType, "mro", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("mro", args, 1, 1); err != nil {
			return Value{}, err
		}
		return r.newList(r.linearization(args[0]))
	})
	defType(tyType, "__subclasses__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__subclasses__", args, 1, 1); err != nil {
			return Value{}, err
		}
		var out []Value
		for _, w := range r.subclasses[args[0]] {
			if c := r.weakTarget(w); c.Kind != model.KNone {
				out = append(out, c)
			}
		}
		return r.newList(out)
	})
	prepare := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) { return r.newDict() }
	defType(tyType, "__prepare__", func(r *Runtime, args []Value) (Value, error) { return prepare(r, args, nil, nil) })
	builtins[typeMethods[typeKey{tyType, "__prepare__"}]].kw = prepare
	defType(tyType, "__dir__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__dir__", args, 1, 1); err != nil {
			return Value{}, err
		}
		return r.classDirList(args[0])
	})
	defType(tyType, "__sizeof__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__sizeof__", args, 1, 1); err != nil {
			return Value{}, err
		}
		return Int(int64(r.sizeOf(args[0]))), nil
	})
	defType(tyModule, "__dir__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__dir__", args, 1, 1); err != nil {
			return Value{}, err
		}
		return r.moduleDir(args[0])
	})
}

// addSubclass records cls as a direct subclass of base, weakly, as type_ready_add_subclasses does.
// The entry is base's own, as CPython's tp_subclasses is: it does not hold base, and it goes when
// base dies (dropSubclasses).
func (r *Runtime) addSubclass(base, cls Value) error {
	w, err := r.newWeakRef([]Value{cls})
	if err != nil {
		return err
	}
	if r.subclasses == nil {
		r.subclasses = map[Value][]Value{}
	}
	old := r.subclasses[base]
	ws := old[:0]
	for _, x := range old {
		if r.weakTarget(x).Kind != model.KNone {
			ws = append(ws, x)
		} else {
			r.disown(x)
		}
	}
	r.own(w)
	r.subclasses[base] = append(ws, w)
	return nil
}

// dropSubclasses lets go of the subclass entry of base, which is dying.
func (r *Runtime) dropSubclasses(base Value) {
	r.dropPlans(mem.Ref(base.Payload))
	delete(r.ctors, mem.Ref(base.Payload))
	ws, ok := r.subclasses[base]
	if !ok {
		return
	}
	delete(r.subclasses, base)
	for _, w := range ws {
		r.disown(w)
	}
}

// commonReduce is _common_reduce: protocol 2 and up build the object through copyreg.__newobj__,
// lower ones through copyreg._reduce_ex.
func (r *Runtime) commonReduce(self Value, proto int64) (Value, error) {
	copyreg, err := r.importModule("copyreg")
	if err != nil {
		return Value{}, err
	}
	if proto < 2 {
		fn, err := r.getAttr(copyreg, "_reduce_ex")
		if err != nil {
			return Value{}, err
		}
		return r.call(fn, []Value{self, Int(proto)})
	}
	return r.reduceNewobj(copyreg, self)
}

// reduceNewobj is reduce_newobj.
func (r *Runtime) reduceNewobj(copyreg, obj Value) (Value, error) {
	cls := r.classOf(obj)
	if _, err := r.getAttr(cls, "__new__"); err != nil {
		return Value{}, raise("TypeError", "cannot pickle '%s' object", r.typeName(obj))
	}
	args, kwargs, err := r.newArgs(obj)
	if err != nil {
		return Value{}, err
	}
	hasArgs := args.Kind != model.KUnbound
	var newobj, newargs Value
	kwEmpty := true
	if kwargs.Kind == model.KDict {
		n, err := r.length(kwargs)
		if err != nil {
			return Value{}, err
		}
		kwEmpty = n == 0
	}
	if kwEmpty {
		if newobj, err = r.getAttr(copyreg, "__newobj__"); err != nil {
			return Value{}, err
		}
		items := []Value{cls}
		if hasArgs {
			rest, err := r.items(args)
			if err != nil {
				return Value{}, err
			}
			items = append(items, rest...)
		}
		newargs, err = r.newTuple(items)
	} else {
		if newobj, err = r.getAttr(copyreg, "__newobj_ex__"); err != nil {
			return Value{}, err
		}
		if !hasArgs {
			if args, err = r.newTuple(nil); err != nil {
				return Value{}, err
			}
		}
		newargs, err = r.newTuple([]Value{cls, args, kwargs})
	}
	if err != nil {
		return Value{}, err
	}
	r.hold(newobj, newargs)
	_, isList := r.instanceBase(obj, tyList)
	_, isDict := r.instanceBase(obj, tyDict)
	state, err := r.objectState(obj, !hasArgs && !isList && !isDict)
	if err != nil {
		return Value{}, err
	}
	r.hold(state)
	listItems, dictItems := None, None
	if isList {
		if listItems, err = r.getIter(obj); err != nil {
			return Value{}, err
		}
	}
	if isDict {
		items, err := r.callMethod(obj, "items")
		if err != nil {
			return Value{}, err
		}
		if dictItems, err = r.getIter(items); err != nil {
			return Value{}, err
		}
	}
	return r.newTuple([]Value{newobj, newargs, state, listItems, dictItems})
}

// instanceBase reports whether obj is an instance of the builtin type t.
func (r *Runtime) instanceBase(obj Value, t int) (Value, bool) {
	return r.unwrap(obj), r.instanceOfType(obj, t)
}

// newArgs is _PyObject_GetNewArguments: __getnewargs_ex__'s (args, kwargs), else __getnewargs__'s
// args; args unbound when the object has neither.
func (r *Runtime) newArgs(obj Value) (Value, Value, error) {
	if fn, err := r.getAttr(obj, "__getnewargs_ex__"); err == nil {
		res, err := r.call(fn, nil)
		if err != nil {
			return Value{}, Value{}, err
		}
		if res.Kind != model.KTuple {
			return Value{}, Value{}, raise("TypeError", "__getnewargs_ex__ should return a tuple, not '%s'", r.typeName(res))
		}
		if r.tupleLen(mem.Ref(res.Payload)) != 2 {
			return Value{}, Value{}, raise("ValueError", "__getnewargs_ex__ should return a tuple of length 2, not %d", r.tupleLen(mem.Ref(res.Payload)))
		}
		a, k := r.tupleAt(mem.Ref(res.Payload), 0), r.tupleAt(mem.Ref(res.Payload), 1)
		if a.Kind != model.KTuple {
			return Value{}, Value{}, raise("TypeError", "first item of the tuple returned by __getnewargs_ex__ must be a tuple, not '%s'", r.typeName(a))
		}
		if r.unwrap(k).Kind != model.KDict {
			return Value{}, Value{}, raise("TypeError", "second item of the tuple returned by __getnewargs_ex__ must be a dict, not '%s'", r.typeName(k))
		}
		return a, k, nil
	} else if !r.errIs(err, "AttributeError") {
		return Value{}, Value{}, err
	}
	if fn, err := r.getAttr(obj, "__getnewargs__"); err == nil {
		res, err := r.call(fn, nil)
		if err != nil {
			return Value{}, Value{}, err
		}
		if res.Kind != model.KTuple {
			return Value{}, Value{}, raise("TypeError", "__getnewargs__ should return a tuple, not '%s'", r.typeName(res))
		}
		return res, None, nil
	} else if !r.errIs(err, "AttributeError") {
		return Value{}, Value{}, err
	}
	return Value{}, None, nil
}

// objectState is _PyObject_GetState: the class's __getstate__ when it overrides object's, else the
// default state.
func (r *Runtime) objectState(obj Value, required bool) (Value, error) {
	gs, err := r.getAttr(obj, "__getstate__")
	if err != nil {
		return Value{}, err
	}
	if gs.Kind == model.KMeth && r.isTypeMethod(r.methFunc(gs), tyObject, "__getstate__") {
		return r.defaultState(obj, required)
	}
	return r.call(gs, nil)
}

// defaultState is object_getstate_default: the instance's __dict__ (None when empty) and, with
// __slots__, the slots that are set, as (dict, slots). required refuses an object whose builtin base
// keeps state the default cannot see.
func (r *Runtime) defaultState(obj Value, required bool) (Value, error) {
	if required {
		if b := r.builtinBase(r.classOf(obj)); b != tyObject {
			return Value{}, raise("TypeError", "cannot pickle '%s' object", r.typeName(obj))
		}
	}
	state := None
	if d, err := r.getAttrPlain(obj, "__dict__"); err == nil {
		n, err := r.length(d)
		if err != nil {
			return Value{}, err
		}
		if n > 0 {
			if state, err = r.callMethod(d, "copy"); err != nil {
				return Value{}, err
			}
		}
	} else if !r.errIs(err, "AttributeError") {
		return Value{}, err
	}
	r.hold(state)
	copyreg, err := r.importModule("copyreg")
	if err != nil {
		return Value{}, err
	}
	fn, err := r.getAttr(copyreg, "_slotnames")
	if err != nil {
		return Value{}, err
	}
	names, err := r.call(fn, []Value{r.classOf(obj)})
	if err != nil {
		return Value{}, err
	}
	ns, err := r.items(names)
	if err != nil {
		return Value{}, err
	}
	if len(ns) == 0 {
		return state, nil
	}
	slots, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	r.hold(slots)
	n := 0
	for _, name := range ns {
		nm, ok := r.strValue(name)
		if !ok {
			continue
		}
		v, err := r.getAttr(obj, nm)
		if err != nil {
			if r.errIs(err, "AttributeError") {
				continue
			}
			return Value{}, err
		}
		if err := r.setItem(slots, name, v); err != nil {
			return Value{}, err
		}
		n++
	}
	if n == 0 {
		return state, nil
	}
	return r.newTuple([]Value{state, slots})
}

// builtinBase is the builtin type whose values a class's instances carry: the first builtin type in
// its MRO other than object, else object.
func (r *Runtime) builtinBase(cls Value) int {
	for _, c := range r.linearization(cls) {
		if c.Kind == model.KType && c.Payload != tyObject {
			return int(c.Payload)
		}
	}
	return tyObject
}

// sizeOf is the bytes a value takes in the arena: its cells, not what they reach.
func (r *Runtime) sizeOf(v Value) int {
	switch v.Kind {
	case model.KNone, model.KBool, model.KInt, model.KFloat, model.KType, model.KBuiltin, model.KNotImplemented,
		model.KEllipsis, model.KUnbound:
		return 16
	}
	return 16 + int(r.m.Cell(mem.Ref(v.Payload)).Size)
}

// classNames adds the names a class's dict and its bases' dicts hold, as merge_class_dict does.
func (r *Runtime) classNames(cls Value, add func(string)) {
	for _, m := range r.linearization(cls) {
		if m.Kind == model.KClass {
			keys, _ := r.dictRecords(r.clsDict(mem.Ref(m.Payload)))
			for _, k := range keys {
				if k.Kind == value.KindString {
					add(r.m.ReadString(mem.Ref(k.Payload)))
				}
			}
			continue
		}
		t := int(m.Payload)
		if es, ok := typeEntries[t]; ok {
			for i := range es {
				if _, ok, _ := r.typeEntryRaw(t, &es[i]); ok {
					add(es[i].name)
				}
			}
			continue
		}
		if kind, ok := typeKinds[t]; ok {
			for key := range methods {
				if key.kind == kind {
					add(key.name)
				}
			}
		}
		for key := range typeMethods {
			if key.t == t {
				add(key.name)
			}
		}
	}
}

func (r *Runtime) strList(names []string) (Value, error) {
	vals := make([]Value, len(names))
	for i, n := range names {
		s, err := r.newStr(n)
		if err != nil {
			return Value{}, err
		}
		vals[i] = s
	}
	return r.newList(vals)
}

// nameSet collects names once each, in the order first added.
type nameSet struct {
	seen  map[string]bool
	order []string
}

func (s *nameSet) add(n string) {
	if s.seen == nil {
		s.seen = map[string]bool{}
	}
	if !s.seen[n] {
		s.seen[n] = true
		s.order = append(s.order, n)
	}
}

// objectDir is object.__dir__: the instance's __dict__ keys, then its class's names.
func (r *Runtime) objectDir(v Value) (Value, error) {
	var ns nameSet
	if d, err := r.getAttrPlain(v, "__dict__"); err == nil {
		if d = r.unwrap(d); d.Kind == model.KDict {
			keys, _ := r.dictRecords(mem.Ref(d.Payload))
			for _, k := range keys {
				if k.Kind == value.KindString {
					ns.add(r.m.ReadString(mem.Ref(k.Payload)))
				}
			}
		}
	} else if !r.errIs(err, "AttributeError") {
		return Value{}, err
	}
	cls, err := r.getAttr(v, "__class__")
	if err != nil {
		return Value{}, err
	}
	if isClass(cls) {
		r.classNames(cls, ns.add)
	}
	return r.strList(ns.order)
}

// classDirList is type.__dir__: the names of the class's dict and its bases'.
func (r *Runtime) classDirList(cls Value) (Value, error) {
	var ns nameSet
	r.classNames(cls, ns.add)
	return r.strList(ns.order)
}

// moduleDir is module.__dir__: its dict's __dir__ when it defines one, else its dict's keys.
func (r *Runtime) moduleDir(m Value) (Value, error) {
	if isMainModule(r, m) {
		keys, _, err := r.globalItems()
		if err != nil {
			return Value{}, err
		}
		return r.newList(keys)
	}
	d := r.moduleDict(m)
	if fn, ok := r.dictGetStr(d, "__dir__"); ok {
		return r.call(fn, nil)
	}
	keys, _ := r.dictRecords(d)
	return r.newList(keys)
}

func init() { lazyInits = append(lazyInits, lazyInit49) }
