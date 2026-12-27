package runtime

import (
	"sort"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Subclasses of builtin types are docs/56 §7.13: an instance carries its builtin value in the
// object's base slot, and the builtin type's dunders, found on the MRO, apply the operation to it.

// valueBases are the builtin types a class may derive from besides object and the exceptions.
var valueBases = map[int]bool{tyList: true, tyDict: true, tySet: true, tyTuple: true, tyStr: true, tyInt: true, tyFloat: true,
	tyComplex: true, tyFrozenset: true, tySuper: true, tyEnumerate: true, tyZip: true, tyMap: true, tyFilter: true, tyReversed: true,
	tyBytes: true, tyBytearray: true, tyStaticmethod: true, tyClassmethod: true, tyProperty: true}

func mutableBase(id int) bool { return id == tyList || id == tyDict || id == tySet }

// iterBase is a builtin iterator type a class may derive from: its instance carries the iterator, is
// its own iterator, and steps it.
func iterBase(id int) bool {
	return id == tyEnumerate || id == tyZip || id == tyMap || id == tyFilter || id == tyReversed
}

// initBase is a builtin whose instance starts empty and is filled by __init__ (its tp_new is
// PyType_GenericNew), so a subclass's own __init__ may take any arguments.
func initBase(id int) bool {
	return mutableBase(id) || id == tyBytearray || id == tyStaticmethod || id == tyClassmethod || id == tyProperty || id == tySuper
}

// baseOf is the builtin value an instance of a builtin subclass carries.
func (r *Runtime) baseOf(v Value) (Value, bool) {
	if v.Kind != model.KObj {
		return Value{}, false
	}
	b := r.instBase(mem.Ref(v.Payload))
	return b, b.Kind != model.KNone && b.Kind != model.KUnbound
}

// unwrap is v's builtin value when it is an instance of a builtin subclass, else v.
func (r *Runtime) unwrap(v Value) Value {
	if b, ok := r.baseOf(v); ok {
		return b
	}
	return v
}

// emptyBase is the value a fresh instance of a class over builtin type id starts with.
func (r *Runtime) emptyBase(id int) (Value, error) {
	switch id {
	case tyList:
		return r.newList(nil)
	case tyDict:
		return r.newDict()
	case tySet:
		return r.newSet()
	case tyTuple:
		return r.newTuple(nil)
	case tyStr:
		return r.newStr("")
	case tyBytes:
		return r.newBytes("")
	case tyBytearray:
		return r.newByteArray("")
	case tyInt:
		return Int(0), nil
	case tyFloat:
		return Float(0), nil
	case tyStaticmethod:
		return r.newDesc(descStatic, None, None, None)
	case tyClassmethod:
		return r.newDesc(descClass, None, None, None)
	case tyProperty:
		return r.newProperty(None, None, None, None)
	case tySuper:
		// Unbound until super.__init__ binds it.
		return r.newMethod(model.KSuper, None, Value{})
	}
	return None, nil
}

func (r *Runtime) isTypeMethod(v Value, typ int, name string) bool {
	id, ok := typeMethods[typeKey{typ, name}]
	return ok && v == Value{Kind: model.KBuiltin, Payload: uint64(id)}
}

// construct runs a class call: __new__ (a user's, or the builtin default for the class's base),
// then __init__ when __new__ gave an instance of the class.
func (r *Runtime) constructInstance(cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
	ci, ok := r.ctorOf(cls)
	if ok && ci.plain {
		return r.constructPlain(cls, ci, args, kwn, kwv)
	}
	base := r.clsBase(mem.Ref(cls.Payload))
	name := r.clsName(mem.Ref(cls.Payload))
	newFn, _ := r.lookup(cls, "__new__")
	if ok && ci.noNew || !ok && r.noNew(cls) {
		return Value{}, raise("TypeError", "cannot create '%s' instances", r.tpName(cls))
	}
	init, _ := r.lookup(cls, "__init__")
	userNew := true
	for _, t := range []int{tyObject, tyTuple, tyStr, tyInt, tyFloat, tyComplex, tyFrozenset, tyEnumerate, tyZip, tyMap, tyFilter, tyReversed} {
		userNew = userNew && !r.isTypeMethod(newFn, t, "__new__")
	}
	var inst Value
	var err error
	based := false
	switch {
	case userNew:
		if inst, err = r.callKw(newFn, append([]Value{cls}, args...), kwn, kwv); err != nil {
			return Value{}, err
		}
		// type_call's PyObject_TypeCheck: the real type, never a metaclass's __instancecheck__.
		if !r.isSubclass(r.classOf(inst), cls) {
			return inst, nil
		}
	case isExcType(base):
		if len(kwn) > 0 && r.isTypeMethod(init, tyBaseException, "__init__") && !isImportErrorType(base) && !nameFieldsOK(base) {
			return Value{}, raise("TypeError", "%s() takes no keyword arguments", name)
		}
		ownInit := r.isTypeMethod(init, tyBaseException, "__init__")
		if isGroupType(base) {
			if inst, err = r.newGroupExc(cls, args); err != nil {
				return Value{}, err
			}
		} else {
			if inst, err = r.newExcArgs(base, args, ownInit); err != nil {
				return Value{}, err
			}
			if err := r.setClassOf(inst, cls); err != nil {
				return Value{}, err
			}
		}
	case base == tyModule:
		// ModuleType.__new__ makes an empty module; __init__ names it.
		n, err := r.newStr("")
		if err != nil {
			return Value{}, err
		}
		d, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		if inst, err = r.newModuleObj(n, d); err != nil {
			return Value{}, err
		}
		if err := r.setModuleClass(inst, cls); err != nil {
			return Value{}, err
		}
	case valueBases[base]:
		// The builtin's own constructor makes the value unless a user __init__ will fill a mutable one.
		var v Value
		switch {
		case initBase(base) && !r.isTypeMethod(init, base, "__init__"):
			v, err = r.emptyBase(base)
		case (base == tyTuple || base == tyFrozenset || base == tyFloat) && !r.isTypeMethod(init, base, "__init__") &&
			!r.isTypeMethod(init, tyObject, "__init__"):
			// tuple_new and its kin leave the keywords to a class's own __init__.
			v, err = r.call(typeValue(base), args)
		default:
			v, err = r.callKw(typeValue(base), args, kwn, kwv)
		}
		if err != nil {
			return Value{}, err
		}
		if base == tyReversed && r.typeOf(v) != tyReversed {
			// reversed_new hands back what the sequence's own __reversed__ gives.
			return v, nil
		}
		r.hold(v)
		if inst, err = r.newInstance(cls, v); err != nil {
			return Value{}, err
		}
		if base == tyStr && v.Kind == value.KindString && len(args) == 1 && (args[0].Kind == value.KindString || args[0].Kind == model.KInt) && len(kwn) == 0 &&
			r.isTypeMethod(newFn, tyStr, "__new__") {
			r.noteStrPlan(cls, inst)
		}
		based = true
	default:
		if err := r.abstractCheck(cls); err != nil {
			return Value{}, err
		}
		if inst, err = r.newInstance(cls, None); err != nil {
			return Value{}, err
		}
	}
	// type_call reads tp_init once tp_new has returned, on the instance's type: __new__ or the base's
	// constructor may have run Python that replaced __init__ and let go of the one read above.
	of := cls
	if userNew {
		of = r.classOf(inst)
	}
	init, _ = r.lookup(of, "__init__")
	if based && (r.isTypeMethod(init, base, "__init__") || r.isTypeMethod(init, tyObject, "__init__")) {
		return inst, nil
	}
	if r.isTypeMethod(init, tyObject, "__init__") {
		if !userNew && (len(args) > 0 || len(kwn) > 0) {
			return Value{}, raise("TypeError", "%s() takes no arguments", name)
		}
		return inst, nil
	}
	r.hold(inst)
	res, err := r.callSpecialKw(init, inst, args, kwn, kwv)
	if err != nil {
		return Value{}, err
	}
	if res.Kind != model.KNone {
		return Value{}, raise("TypeError", "__init__() should return None, not '%s'", r.typeName(res))
	}
	return inst, nil
}

// pkAbstract is a class's Py_TPFLAGS_IS_ABSTRACT, which assigning __abstractmethods__ a true value
// sets (type_set_abstractmethods) and object.__new__ refuses.
const pkAbstract = "\x00PyAbstract"

func (r *Runtime) setAbstract(cls Value, flag bool) error {
	r.classChanged(mem.Ref(cls.Payload))
	return r.setFnProp(cls, pkAbstract, Bool(flag))
}

func (r *Runtime) abstractCheck(cls Value) error {
	if cls.Kind != model.KClass {
		return nil
	}
	ref := mem.Ref(cls.Payload)
	cell, off, ok := r.privateEntry(ref, pkAbstract)
	if !ok || r.heap.EntryRaw(cell, off) != Bool(true) {
		return nil
	}
	var names []string
	if ms, ok := r.dictGetStr(r.clsDict(ref), "__abstractmethods__"); ok {
		items, err := r.items(ms)
		if err != nil {
			return err
		}
		for _, it := range items {
			s, err := r.toStr(it)
			if err != nil {
				return err
			}
			names = append(names, s)
		}
	}
	sort.Strings(names)
	s := ""
	if len(names) > 1 {
		s = "s"
	}
	return raise("TypeError", "Can't instantiate abstract class %s without an implementation for abstract method%s '%s'", r.className(cls), s, strings.Join(names, "', '"))
}

// notImpl turns an unsupported-operand TypeError into NotImplemented, so the other operand's
// reflected method gets its turn.
func notImpl(v Value, err error) (Value, error) {
	if pe, ok := err.(*PyError); ok && pe.Type == "TypeError" {
		return Value{Kind: model.KNotImplemented, Payload: 0}, nil
	}
	return v, err
}

// wrapperArgs is a slot wrapper's argument count check (args holds self).
func wrapperArgs(args []Value, n int) error {
	if len(args)-1 != n {
		return raise("TypeError", "expected %d argument%s, got %d", n, plural(n), max(len(args)-1, 0))
	}
	return nil
}

// oneArg checks the one argument of builtin type t's method name, worded as CPython words it for
// a method (METH_O) or a slot wrapper, as t's dict has it.
func oneArg(t int, name string, args []Value) error {
	if len(args) == 2 {
		return nil
	}
	for _, e := range cpythonTypeDicts[types[t].name] {
		if e.name == name && e.kind == teMethod {
			return raise("TypeError", "%s.%s() takes exactly one argument (%d given)", types[t].name, name, max(len(args)-1, 0))
		}
	}
	return wrapperArgs(args, 1)
}

func subclassMethods() {
	defType(tyObject, "__setattr__", func(r *Runtime, args []Value) (Value, error) {
		// wrap_setattr unpacks with PyArg_UnpackTuple and an empty name, hence the leading space.
		if len(args) != 3 {
			return Value{}, raise("TypeError", " expected 2 arguments, got %d", max(len(args)-1, 0))
		}
		name, err := r.attrName(args[1], "__setattr__")
		if err != nil {
			return Value{}, err
		}
		return None, r.setAttrPlain(args[0], name, args[2])
	})
	defType(tyObject, "__delattr__", func(r *Runtime, args []Value) (Value, error) {
		if err := wrapperArgs(args, 1); err != nil {
			return Value{}, err
		}
		name, err := r.attrName(args[1], "__delattr__")
		if err != nil {
			return Value{}, err
		}
		return None, r.delAttrPlain(args[0], name)
	})
	defType(tyObject, "__getattribute__", func(r *Runtime, args []Value) (Value, error) {
		if err := wrapperArgs(args, 1); err != nil {
			return Value{}, err
		}
		name, err := r.attrName(args[1], "__getattribute__")
		if err != nil {
			return Value{}, err
		}
		v, err := r.getAttrPlain(args[0], name)
		if err != nil {
			// _PyObject_GenericGetAttrWithDict's set_attribute_error_context.
			r.attrErrorContext(err, args[0], name)
			return v, err
		}
		r.notePlan(args[0], args[1], name, true, true)
		return v, nil
	})
	defType(tyObject, "__new__", func(r *Runtime, args []Value) (Value, error) {
		if len(args) == 0 || !isClass(args[0]) {
			return Value{}, raise("TypeError", "object.__new__(X): X is not a type object")
		}
		cls := args[0]
		if cls.Kind == model.KType {
			return r.construct(int(cls.Payload), nil)
		}
		base := r.clsBase(mem.Ref(cls.Payload))
		if isGroupType(base) {
			return r.newGroupExc(cls, args[1:])
		}
		if isExcType(base) {
			e, err := r.newExc(base, args[1:])
			if err != nil {
				return Value{}, err
			}
			return e, r.setClassOf(e, cls)
		}
		if base == tyObject {
			if err := r.abstractCheck(cls); err != nil {
				return Value{}, err
			}
		}
		v, err := r.emptyBase(base)
		if err != nil {
			return Value{}, err
		}
		return r.newInstance(cls, v)
	})
	for _, t := range []int{tyTuple, tyStr, tyInt, tyFloat, tyComplex, tyFrozenset, tyEnumerate, tyZip, tyMap, tyFilter, tyReversed} {
		newKw := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			if len(args) == 0 || !isClass(args[0]) {
				return Value{}, raise("TypeError", "%s.__new__(X): X is not a type object", types[t].name)
			}
			v, err := r.callKw(typeValue(t), args[1:], kwn, kwv)
			if err != nil || args[0].Kind == model.KType || t == tyReversed && r.typeOf(v) != tyReversed {
				return v, err
			}
			return r.newInstance(args[0], v)
		}
		defType(t, "__new__", func(r *Runtime, args []Value) (Value, error) { return newKw(r, args, nil, nil) })
		builtins[typeMethods[typeKey{t, "__new__"}]].kw = newKw
	}
	for _, t := range []int{tyList, tyDict, tySet} {
		// list.__init__(self, ...) and set's refill the value, a list or set itself or an instance's,
		// from the constructor's; dict's merges into it. list's ignores keywords where the instance's
		// class has a __new__ of its own (list___init__).
		init := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			self, ok := r.baseOf(args[0])
			if !ok {
				if r.typeOf(args[0]) != t {
					return None, nil
				}
				self = args[0]
			}
			if t == tyList && len(kwn) > 0 && args[0].Kind == model.KObj {
				if newFn, _ := r.lookup(r.classOf(args[0]), "__new__"); !r.isTypeMethod(newFn, tyObject, "__new__") {
					kwn, kwv = nil, nil
				}
			}
			fresh, err := r.callKw(typeValue(t), args[1:], kwn, kwv)
			if err != nil {
				return Value{}, err
			}
			if t == tyDict {
				return None, r.update(mem.Ref(self.Payload), fresh)
			}
			r.adopt(self, fresh)
			return None, nil
		}
		defType(t, "__init__", func(r *Runtime, args []Value) (Value, error) { return init(r, args, nil, nil) })
		builtins[typeMethods[typeKey{t, "__init__"}]].kw = init
	}
	for t := range valueBases {
		if t == tySuper {
			defType(t, "__repr__", func(r *Runtime, args []Value) (Value, error) {
				s, err := r.toRepr(r.unwrap(args[0]))
				if err != nil {
					return Value{}, err
				}
				return r.newStr(s)
			})
			continue
		}
		if iterBase(t) {
			// PyObject_SelfIter, and the step of the iterator the instance carries.
			defType(t, "__iter__", func(r *Runtime, args []Value) (Value, error) { return args[0], nil })
			defType(t, "__next__", func(r *Runtime, args []Value) (Value, error) { return r.slotCall(t, "__next__", args) })
			continue
		}
		r1 := func(name string, fn func(r *Runtime, self Value, args []Value) (Value, error)) {
			defType(t, name, func(r *Runtime, args []Value) (Value, error) {
				return fn(r, r.unwrap(args[0]), args[1:])
			})
		}
		defType(t, "__repr__", func(r *Runtime, args []Value) (Value, error) {
			self := r.unwrap(args[0])
			if self.Kind == model.KByteArray {
				// bytearray_repr names the instance's type.
				return r.newStr(r.typeName(args[0]) + "(" + bytesRepr(r.bytesOf(self)) + ")")
			}
			s, err := r.toRepr(self)
			if err != nil {
				return Value{}, err
			}
			if self.Kind == model.KSet || self.Kind == model.KFrozenSet {
				// set_repr names a subclass's type: Name({...}), or Name() when empty.
				name := r.typeName(args[0])
				if r.setUsed(mem.Ref(self.Payload)) == 0 {
					return r.newStr(name + "()")
				}
				if self.Kind == model.KFrozenSet {
					s = s[len("frozenset(") : len(s)-1]
				}
				return r.newStr(name + "(" + s + ")")
			}
			return r.newStr(s)
		})
		// Of these only str has a __str__ of its own; the others print through object.__str__, which is
		// the class's __repr__.
		if t == tyStr {
			r1("__str__", func(r *Runtime, self Value, args []Value) (Value, error) { return self, nil })
		}
		// An empty spec formats as str(instance), its own __str__ included (format_obj).
		defType(t, "__format__", func(r *Runtime, args []Value) (Value, error) {
			spec := ""
			if len(args) > 1 && args[1].Kind == value.KindString {
				spec = r.m.ReadString(mem.Ref(args[1].Payload))
			}
			if spec == "" {
				return r.call(typeValue(tyStr), args[:1])
			}
			s, err := r.format(r.unwrap(args[0]), spec)
			if err != nil {
				return Value{}, err
			}
			return r.newStr(s)
		})
		slot := func(name string) {
			defType(t, name, func(r *Runtime, args []Value) (Value, error) { return r.slotCall(t, name, args) })
		}
		for _, name := range []string{"__eq__", "__ne__"} {
			slot(name)
		}
		for op, names := range cmpDunders {
			if op != bytecode.OpPyEq && op != bytecode.OpPyNe {
				slot(names[0])
			}
		}
		for _, names := range binDunders {
			slot(names[0])
			slot(names[1])
		}
		switch t {
		case tyInt, tyFloat:
			for _, name := range []string{"__neg__", "__int__", "__float__", "__hash__"} {
				slot(name)
			}
			continue
		case tyComplex:
			for _, name := range []string{"__neg__", "__pos__", "__abs__", "__bool__", "__hash__"} {
				slot(name)
			}
			continue
		}
		for _, name := range []string{"__len__", "__iter__", "__contains__"} {
			slot(name)
		}
		defType(t, "__getitem__", func(r *Runtime, args []Value) (Value, error) {
			if err := oneArg(t, "__getitem__", args); err != nil {
				return Value{}, err
			}
			self := r.unwrap(args[0])
			v, err := r.getItem(self, args[1])
			if pe, ok := err.(*PyError); ok && pe.Type == "KeyError" && self.Kind == model.KDict {
				if fn, ok := r.special(args[0], "__missing__"); ok {
					return r.callSpecial(fn, args[0], args[1])
				}
			}
			return v, err
		})
		if t == tyTuple || t == tyStr || t == tyFrozenset {
			slot("__hash__")
			continue
		}
		slot("__setitem__")
		slot("__delitem__")
		for _, name := range inPlaceDunders {
			slot(name)
		}
	}
}
