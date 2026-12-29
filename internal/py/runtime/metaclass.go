package runtime

import (
	"fmt"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Class keywords and metaclasses are docs/56 §7.17.

// metaOf is a class's metaclass when it is a user class, else the zero Value (type).
func (r *Runtime) metaOf(cls Value) Value {
	if cls.Kind != model.KClass {
		return Value{}
	}
	return r.clsField(mem.Ref(cls.Payload), clsMeta)
}

// metaShadows reports whether class cls's metaclass, or a class it derives from ahead of type,
// defines name, one of type's getsets and members a class answers from its own fields: what the
// metaclass defines comes first (type_getattro). __module__ is not one: the class's dict holds its
// own, which only a data descriptor of the metaclass's comes before.
func (r *Runtime) metaShadows(cls Value, name string) bool {
	switch name {
	case "__name__", "__qualname__", "__bases__", "__abstractmethods__", "__base__", "__mro__", "__flags__", "__dict__", "__type_params__":
	default:
		return false
	}
	meta := r.metaOf(cls)
	if meta.Kind != model.KClass {
		return false
	}
	var buf [8]Value
	for _, c := range r.linearizationBuf(buf[:], meta) {
		if c.Kind != model.KClass {
			return false
		}
		if _, ok := r.dictGetStr(r.clsDict(mem.Ref(c.Payload)), name); ok {
			return true
		}
	}
	return false
}

// classGetSet is type's getset or member name read from class cls, from the class's own fields: what
// type's getset_descriptor answers whatever the class's metaclass defines.
func (r *Runtime) classGetSet(cls Value, name string) (Value, bool, error) {
	ref := mem.Ref(cls.Payload)
	switch name {
	case "__name__":
		return r.clsField(ref, clsNameF), true, nil
	case "__qualname__":
		return r.clsField(ref, clsQual), true, nil
	case "__bases__":
		return r.clsField(ref, clsBases), true, nil
	case "__module__":
		if v, ok := r.dictGetStr(r.clsDict(ref), name); !ok || r.isNativeAttr(v) {
			if m, ok := r.nativeModules[cls]; ok {
				v, err := r.newStr(m)
				return v, true, err
			}
		}
	case "__abstractmethods__":
		// type_abstractmethods: the class's own, never one it inherits.
		if v, ok := r.dictGetStr(r.clsDict(ref), name); ok {
			return v, true, nil
		}
		return Value{}, true, raise("AttributeError", "__abstractmethods__")
	case "__base__":
		b, err := r.bestBase(r.tupleItems(r.clsField(ref, clsBases)))
		if err == nil && b.Kind == 0 {
			b = typeValue(tyObject)
		}
		return b, true, err
	case "__mro__":
		return r.clsField(ref, clsMROF), true, nil
	case "__flags__":
		return Int(int64(r.typeFlags(cls))), true, nil
	case "__dict__":
		v, err := r.newProxy(Value{Kind: model.KDict, Payload: uint64(ref)})
		return v, true, err
	case "__type_params__":
		// The class's own, as type's getset reads it: a subclass does not inherit them.
		if v, ok := r.dictGetStr(r.clsDict(ref), name); ok {
			return v, true, nil
		}
		v, err := r.newTuple(nil)
		return v, true, err
	}
	return Value{}, false, nil
}

// metaSpecial finds a dunder on a class's metaclass, which serves the class as a class's serve its
// instances.
func (r *Runtime) metaSpecial(cls Value, name string) (Value, bool) {
	if m := r.metaOf(cls); m.Kind == model.KClass {
		return r.lookup(m, name)
	}
	return Value{}, false
}

// derivedMeta is the metaclass a class statement uses: the most derived of explicit (type when
// unset) and its bases' metaclasses.
func (r *Runtime) derivedMeta(explicit, bases Value) (Value, error) {
	winner := explicit
	if winner.Kind == 0 {
		winner = typeValue(tyType)
	}
	for i := 0; i < r.tupleLen(mem.Ref(bases.Payload)); i++ {
		m := r.classOf(r.tupleAt(mem.Ref(bases.Payload), i))
		switch {
		case r.isSubclass(winner, m):
		case r.isSubclass(m, winner):
			winner = m
		default:
			return Value{}, raise("TypeError", "metaclass conflict: the metaclass of a derived class must be a (non-strict) subclass of the metaclasses of all its bases")
		}
	}
	return winner, nil
}

// classStatement runs a class statement: the metaclass the keywords name or the bases imply, called
// with the name, the bases, the namespace the body builds and the other keywords.
func (r *Runtime) classStatement(name, bases, body, kw Value) (Value, error) {
	orig := bases
	resolved, err := r.mroEntries(bases)
	if err != nil {
		return Value{}, err
	}
	bases = resolved
	var meta Value
	var kwn []string
	var kwv []Value
	if kw.Kind == model.KDict {
		keys, vals := r.dictRecords(mem.Ref(kw.Payload))
		for i, k := range keys {
			n, ok := r.strValue(k)
			if !ok {
				return Value{}, raise("TypeError", "keywords must be strings")
			}
			if n == "metaclass" {
				meta = vals[i]
			} else {
				kwn, kwv = append(kwn, n), append(kwv, vals[i])
			}
		}
	}
	if meta.Kind == 0 || isClass(meta) {
		var err error
		if meta, err = r.derivedMeta(meta, bases); err != nil {
			return Value{}, err
		}
	}
	// The namespace __prepare__ makes, which the body then runs in (__build_class__'s order).
	var ns Value
	if prep, ok := r.metaPrepare(meta); ok {
		var err error
		if ns, err = r.callKw(prep, []Value{name, bases}, kwn, kwv); err != nil {
			return Value{}, err
		}
		if !r.isMappingValue(ns) {
			mn := "<metaclass>"
			if isClass(meta) {
				mn = r.className(meta)
			}
			return Value{}, raise("TypeError", "%s.__prepare__() must return a mapping, not %s", mn, r.typeName(ns))
		}
	} else {
		var err error
		if ns, err = r.newDict(); err != nil {
			return Value{}, err
		}
	}
	r.hold(ns)
	cell, err := r.runClassBody(body, ns)
	if err != nil {
		return Value{}, err
	}
	r.hold(cell)
	if orig != bases {
		k, err := r.newStr("__orig_bases__")
		if err != nil {
			return Value{}, err
		}
		if err := r.setItem(ns, k, orig); err != nil {
			return Value{}, err
		}
	}
	var cls Value
	if meta == typeValue(tyType) {
		cls, err = r.typeNew(meta, name, bases, ns, kwn, kwv)
	} else {
		cls, err = r.callKw(meta, []Value{name, bases, ns}, kwn, kwv)
	}
	if err != nil {
		return Value{}, err
	}
	if cell.Kind == value.KindBox && isClass(cls) {
		if got := r.boxGet(uint32(cell.Payload)); got != cls {
			if got.Kind == model.KUnbound || got.Kind == 0 {
				return Value{}, raise("RuntimeError", "__class__ not set defining %s as %s. Was __classcell__ propagated to type.__new__?", r.repr(name), r.repr(cls))
			}
			return Value{}, raise("TypeError", "__class__ set to %s defining %s as %s", r.repr(got), r.repr(name), r.repr(cls))
		}
	}
	return cls, nil
}

// runClassBody runs a class body function with ns as its frame's namespace, returning what the body
// returns: its __class__ cell, or None.
func (r *Runtime) runClassBody(body, ns Value) (Value, error) {
	fi := r.funcIndex(body)
	frame, err := r.pushFrame(fi, r.fnGlobals(body), r.fnBuiltins(body))
	if err != nil {
		return Value{}, err
	}
	r.setRecordValue(&r.frames[len(r.frames)-1].locals, ns)
	if pf := r.pyFunc(fi); pf.Frees > 0 {
		r.set(frame, int(pf.ClosureReg), body)
	}
	v, err := r.invoke(fi, frame)
	// Not deferred: a panic's unwinding leaves the frames above this one for the host call's end.
	r.popFrame(frame)
	return v, err
}

// mroEntries is PEP 560's resolution of a class statement's bases: a base that is not a class
// and defines __mro_entries__ is replaced by the tuple it returns. It is bases itself when no base
// changed.
func (r *Runtime) mroEntries(bases Value) (Value, error) {
	xs, err := r.items(bases)
	if err != nil {
		return Value{}, err
	}
	var out []Value
	changed := false
	for _, b := range xs {
		if !isClass(b) {
			if fn, err := r.getAttr(b, "__mro_entries__"); err == nil {
				res, err := r.call(fn, []Value{bases})
				if err != nil {
					return Value{}, err
				}
				more, err := r.items(res)
				if err != nil {
					return Value{}, err
				}
				out, changed = append(out, more...), true
				continue
			}
		}
		out = append(out, b)
	}
	if !changed {
		return bases, nil
	}
	return r.newTuple(out)
}

// metaPrepare is a metaclass's own __prepare__, as it reads through the metaclass.
func (r *Runtime) metaPrepare(meta Value) (Value, bool) {
	if meta.Kind != model.KClass {
		return Value{}, false
	}
	if _, ok := r.lookup(meta, "__prepare__"); !ok {
		return Value{}, false
	}
	fn, err := r.getAttr(meta, "__prepare__")
	return fn, err == nil
}

// typeNew is type.__new__: the class, its metaclass recorded, then each namespace value's
// __set_name__ and the parent's __init_subclass__.
func (r *Runtime) typeNew(meta, name, bases, ns Value, kwn []string, kwv []Value) (Value, error) {
	cls, err := r.makeClass(r.unwrap(name), bases, ns)
	if err != nil {
		return Value{}, err
	}
	if meta.Kind == model.KClass {
		r.setClsField(mem.Ref(cls.Payload), clsMeta, meta)
	}
	// __module__ from the calling frame's globals when the namespace has none, as type_new does.
	if _, ok := r.dictGetStr(r.clsDict(mem.Ref(cls.Payload)), "__module__"); !ok {
		k, err := r.newStr("__name__")
		if err != nil {
			return Value{}, err
		}
		if mod, err := r.getItem(globalsValue(r.curGlobals()), k); err == nil {
			if err := r.dictSetStr(r.clsDict(mem.Ref(cls.Payload)), "__module__", mod); err != nil {
				return Value{}, err
			}
		} else if !r.errIs(err, "KeyError") {
			return Value{}, err
		}
	}
	if _, ok := r.dictGetStr(r.clsDict(mem.Ref(cls.Payload)), "__doc__"); !ok {
		if err := r.dictSetStr(r.clsDict(mem.Ref(cls.Payload)), "__doc__", None); err != nil {
			return Value{}, err
		}
	}
	keys, vals := r.dictRecords(r.clsDict(mem.Ref(cls.Payload)))
	for i, v := range vals {
		// _PyObject_LookupSpecial: a builtin value's type answers too (property's __set_name__).
		fn, ok := r.special(v, "__set_name__")
		if !ok && !isInstance(v) {
			fn, ok = r.lookup(r.classOf(v), "__set_name__")
		}
		if ok {
			if _, err := r.callSpecial(fn, v, cls, keys[i]); err != nil {
				return Value{}, r.formatNote(err, func() (string, error) {
					k, err := r.toRepr(keys[i])
					return fmt.Sprintf("Error calling __set_name__ on '%s' instance %s in '%s'", r.typeName(v), k, r.className(cls)), err
				})
			}
		}
	}
	fn, _ := r.lookupFrom(r.linearization(cls)[1:], "__init_subclass__")
	if fn.Kind == model.KDesc && r.descKind(fn) == descClass {
		fn = r.descFn(fn, 0)
	}
	if _, err := r.callKw(fn, []Value{cls}, kwn, kwv); err != nil {
		return Value{}, err
	}
	return cls, nil
}

// metaclassMethods defines type.__new__, __init__ and __call__, which a metaclass reaches through
// super(), and object.__init_subclass__.
func metaclassMethods() {
	kwOf := func(typ int, name string, fn func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error)) {
		defType(typ, name, func(r *Runtime, args []Value) (Value, error) { return fn(r, args, nil, nil) })
		builtins[typeMethods[typeKey{typ, name}]].kw = func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			return fn(r, args, kwn, kwv)
		}
	}
	kwType := func(name string, fn func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error)) {
		kwOf(tyType, name, fn)
	}
	kwOf(tyObject, "__init_subclass__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(kwn) > 0 && len(args) > 0 && isClass(args[0]) {
			return Value{}, raise("TypeError", "%s.__init_subclass__() takes no keyword arguments", r.className(args[0]))
		}
		return None, nil
	})
	kwType("__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) != 4 {
			return Value{}, raise("TypeError", "type.__new__() takes exactly 3 arguments (%d given)", max(len(args)-1, 0))
		}
		if !isClass(args[0]) || !r.isSubclass(args[0], typeValue(tyType)) {
			return Value{}, raise("TypeError", "type.__new__(X): X is not a type object (%s)", r.typeName(args[0]))
		}
		switch {
		case r.unwrap(args[1]).Kind != value.KindString:
			return Value{}, raise("TypeError", "type.__new__() argument 1 must be str, not %s", r.typeName(args[1]))
		case args[2].Kind != model.KTuple:
			return Value{}, raise("TypeError", "type.__new__() argument 2 must be tuple, not %s", r.typeName(args[2]))
		case r.unwrap(args[3]).Kind != model.KDict:
			return Value{}, raise("TypeError", "type.__new__() argument 3 must be dict, not %s", r.typeName(args[3]))
		}
		ns, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		if err := r.update(mem.Ref(ns.Payload), args[3]); err != nil {
			return Value{}, err
		}
		return r.typeNew(args[0], args[1], args[2], ns, kwn, kwv)
	})
	// type's own attribute assignment and deletion on a class, which a metaclass overriding them
	// reaches through super().
	kwType("__setattr__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		var name Value
		if len(args) == 3 {
			name = args[1]
		}
		s, ok := r.strValue(name)
		if !ok {
			return Value{}, raise("TypeError", "expected 2 arguments, a str and a value")
		}
		return None, r.setAttrPlain(args[0], s, args[2])
	})
	kwType("__delattr__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		var name Value
		if len(args) == 2 {
			name = args[1]
		}
		s, ok := r.strValue(name)
		if !ok {
			return Value{}, raise("TypeError", "expected 1 argument, a str")
		}
		return None, r.delAttrPlain(args[0], s)
	})
	// type's own checks, which a metaclass overriding them reaches through super().
	kwType("__instancecheck__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) != 2 {
			return Value{}, raise("TypeError", "__instancecheck__() takes exactly one argument (%d given)", max(len(args)-1, 0))
		}
		ok, err := r.realIsInstance(args[1], args[0])
		return Bool(ok), err
	})
	kwType("__subclasscheck__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) != 2 {
			return Value{}, raise("TypeError", "__subclasscheck__() takes exactly one argument (%d given)", max(len(args)-1, 0))
		}
		if !isClass(args[1]) {
			return Value{}, raise("TypeError", "issubclass() arg 1 must be a class")
		}
		return Bool(r.isSubclass(args[1], args[0])), nil
	})
	kwType("__init__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if n := len(args) - 1; n != 1 && n != 3 {
			return Value{}, raise("TypeError", "type.__init__() takes 1 or 3 arguments")
		}
		return None, nil
	})
	kwType("__call__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) == 0 || args[0].Kind != model.KClass {
			return Value{}, raise("TypeError", "descriptor '__call__' of 'type' object needs an argument")
		}
		return r.constructInstance(args[0], args[1:], kwn, kwv)
	})
}

func lazyInit40() {
	// __build_class__(func, name, /, *bases, metaclass=None, **kwds) is the class statement as a call,
	// its keywords in the order given.
	build := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) < 2 {
			return Value{}, raise("TypeError", "__build_class__: not enough arguments")
		}
		if !isFunction(args[0]) {
			return Value{}, raise("TypeError", "__build_class__: func must be a function")
		}
		if r.unwrap(args[1]).Kind != value.KindString {
			return Value{}, raise("TypeError", "__build_class__: name is not a string")
		}
		bases, err := r.newTuple(args[2:])
		if err != nil {
			return Value{}, err
		}
		kwd := None
		if len(kwn) > 0 {
			d, err := r.newDict()
			if err != nil {
				return Value{}, err
			}
			for i, k := range kwn {
				if err := r.dictSetStr(mem.Ref(d.Payload), k, kwv[i]); err != nil {
					return Value{}, err
				}
			}
			kwd = d
		}
		return r.classStatement(args[1], bases, args[0], kwd)
	}
	def("__build_class__", 0, func(r *Runtime, args []Value) (Value, error) { return build(r, args, nil, nil) })
	builtins[globalBuiltins["__build_class__"]].kw = build
}

// typeCall is type(name, bases, ns, **kw), as type_call and type_new run it: the bases' most derived
// metaclass makes the class when it has a __new__ of its own, and the class's metaclass's __init__
// then runs on it.
func (r *Runtime) typeCall(args []Value, kwn []string, kwv []Value) (Value, error) {
	switch {
	case r.unwrap(args[0]).Kind != value.KindString:
		return Value{}, raise("TypeError", "type.__new__() argument 1 must be str, not %s", r.typeName(args[0]))
	case args[1].Kind != model.KTuple:
		return Value{}, raise("TypeError", "type.__new__() argument 2 must be tuple, not %s", r.typeName(args[1]))
	case r.unwrap(args[2]).Kind != model.KDict:
		return Value{}, raise("TypeError", "type.__new__() argument 3 must be dict, not %s", r.typeName(args[2]))
	}
	winner, err := r.derivedMeta(typeValue(tyType), args[1])
	if err != nil {
		return Value{}, err
	}
	var cls Value
	if newFn, err := r.getAttr(winner, "__new__"); err == nil && winner != typeValue(tyType) && !r.isTypeMethod(newFn, tyType, "__new__") {
		if cls, err = r.callKw(newFn, append([]Value{winner}, args...), kwn, kwv); err != nil {
			return Value{}, err
		}
		if !isClass(cls) {
			return cls, nil
		}
	} else {
		ns, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		if err := r.update(mem.Ref(ns.Payload), args[2]); err != nil {
			return Value{}, err
		}
		if cls, err = r.typeNew(winner, args[0], args[1], ns, kwn, kwv); err != nil {
			return Value{}, err
		}
	}
	r.hold(cls)
	init, err := r.getAttr(r.classOf(cls), "__init__")
	if err != nil {
		return Value{}, err
	}
	if _, err := r.callKw(init, append([]Value{cls}, args...), kwn, kwv); err != nil {
		return Value{}, err
	}
	return cls, nil
}

func init() { lazyInits = append(lazyInits, lazyInit40) }
