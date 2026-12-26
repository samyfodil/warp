package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Module subclasses (docs/56 §7.55): a module whose class is a subclass of types.ModuleType, made
// by calling the subclass or by assigning a module's __class__, keeps that class in a private entry.
// Attribute lookup then follows CPython's generic order (the class's data descriptors, the module's
// dict, the class's other attributes, module and class __getattr__), and the class's own special
// methods apply; the ones it inherits from ModuleType and object are the module's.

const pkModClass = "\x00PyModClass"

// moduleClass is a module's class when it is a subclass, else the zero Value.
func (r *Runtime) moduleClass(m Value) Value {
	if m.Kind != model.KModule {
		return Value{}
	}
	if cell, off, ok := r.privateEntry(mem.Ref(m.Payload), pkModClass); ok {
		return r.heap.EntryRaw(cell, off)
	}
	return Value{}
}

func (r *Runtime) setModuleClass(m, cls Value) error {
	if cell, off, ok := r.privateEntry(mem.Ref(m.Payload), pkModClass); ok {
		r.heap.WriteCellValue(cell, off+value.PropValueOff, cls)
		return nil
	}
	k, err := r.internKey(pkModClass)
	if err != nil {
		return err
	}
	return r.heap.AppendProp(uint32(m.Payload), k, cls, value.PropPrivate|value.PropWritable)
}

// isModuleClass reports a class whose instances are modules.
func (r *Runtime) isModuleClass(c Value) bool {
	return c.Kind == model.KClass && r.clsBase(mem.Ref(c.Payload)) == tyModule
}

// moduleSpecial is a special method a module's subclass defines itself (or inherits from a class),
// never one of ModuleType's or object's.
func (r *Runtime) moduleSpecial(m Value, name string) (Value, bool) {
	c := r.moduleClass(m)
	if c.Kind != model.KClass {
		return Value{}, false
	}
	for _, x := range r.linearization(c) {
		if x.Kind != model.KClass {
			continue
		}
		if v, ok := r.dictGetStr(r.clsDict(mem.Ref(x.Payload)), name); ok {
			return v, true
		}
	}
	return Value{}, false
}

// moduleGetAttr is attribute lookup on a module, by CPython's module_getattro.
func (r *Runtime) moduleGetAttr(obj Value, name string, quiet bool) (Value, error) {
	c := r.moduleClass(obj)
	var cv Value
	inClass, desc, data := false, false, false
	var get Value
	if c.Kind == model.KClass {
		cv, inClass = r.lookup(c, name)
		if inClass && r.isDataDesc(cv) {
			return r.dataDescGet(cv, obj, name)
		}
		get, data, desc = r.userDescriptor(cv)
		if desc && data {
			return r.call(get, []Value{cv, obj, c})
		}
	}
	if isMainModule(r, obj) {
		if v, err := r.globalGet(name); err != nil || v.Kind != 0 {
			return v, err
		}
	} else if v, ok := r.dictGetStr(r.moduleDict(obj), name); ok {
		return v, nil
	}
	if desc {
		return r.call(get, []Value{cv, obj, c})
	}
	if inClass && cv.Kind == model.KBuiltin && builtins[cv.Payload].owner == 0 {
		inClass = false
	}
	if inClass && !(cv.Kind == model.KBuiltin && (r.isTypeMethod(cv, tyObject, name) || r.isTypeMethod(cv, tyModule, name))) {
		return r.bindAttr(cv, obj, c)
	}
	// PEP 562: a module's own __getattr__.
	if !isMainModule(r, obj) {
		if fn, ok := r.dictGetStr(r.moduleDict(obj), "__getattr__"); ok {
			s, err := r.attrNameStr(name)
			if err != nil {
				return Value{}, err
			}
			return r.call(fn, []Value{s})
		}
	}
	// The module's name is its dict's __name__, when that is a str; its spec says whether it is still
	// being imported.
	var mn, spec Value
	if isMainModule(r, obj) {
		mn, _ = r.globalGet("__name__")
		spec, _ = r.globalGet("__spec__")
	} else {
		mn, _ = r.dictGetStr(r.moduleDict(obj), "__name__")
		spec, _ = r.dictGetStr(r.moduleDict(obj), "__spec__")
	}
	if quiet {
		return Value{}, errMissing
	}
	s, ok := r.strValue(mn)
	switch {
	case !ok:
		return Value{}, raise("AttributeError", "module has no attribute '%s'", name)
	case r.specInitializing(spec):
		return Value{}, raise("AttributeError", "partially initialized module '%s' has no attribute '%s' (most likely due to a circular import)", s, name)
	case r.uninitializedSubmodule(spec, name):
		return Value{}, raise("AttributeError", "cannot access submodule '%s' of module '%s' (most likely due to a circular import)", name, s)
	}
	return Value{}, raise("AttributeError", "module '%s' has no attribute '%s'", s, name)
}

// uninitializedSubmodule is _PyModuleSpec_IsUninitializedSubmodule: name is in the spec's
// _uninitialized_submodules, an error counting as false.
func (r *Runtime) uninitializedSubmodule(spec Value, name string) bool {
	if spec.Kind == 0 || spec.Kind == model.KNone {
		return false
	}
	subs, err := r.getAttr(spec, "_uninitialized_submodules")
	if err != nil {
		return false
	}
	n, err := r.newStr(name)
	if err != nil {
		return false
	}
	in, err := r.contains(n, subs)
	return err == nil && in
}

// moduleSetAttr sets a module attribute: through the subclass's data descriptor, the class itself
// for __class__, else in the module's dict.
func (r *Runtime) moduleSetAttr(obj Value, name string, v Value) (bool, error) {
	if name == "__class__" {
		switch {
		case v == typeValue(tyModule):
			if r.moduleClass(obj).Kind != 0 {
				return true, r.setModuleClass(obj, value.Hole)
			}
			return true, nil
		case r.isModuleClass(v):
			return true, r.setModuleClass(obj, v)
		}
		return true, raise("TypeError", "__class__ assignment only supported for mutable types or ModuleType subclasses")
	}
	c := r.moduleClass(obj)
	if c.Kind != model.KClass {
		return false, nil
	}
	p, ok := r.lookup(c, name)
	switch {
	case !ok:
	case r.isProperty(p):
		fset := r.descFn(p, 1)
		if fset.Kind == model.KNone {
			return true, r.propMissing(p, obj, "setter")
		}
		_, err := r.call(fset, []Value{obj, v})
		return true, err
	case isInstance(p):
		if set, ok := r.special(p, "__set__"); ok {
			_, err := r.call(set, []Value{p, obj, v})
			return true, err
		}
	}
	return false, nil
}

func lazyInit41() {
	defType(tyModule, "__init__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__init__", args[1:], 1, 2); err != nil {
			return Value{}, err
		}
		m := args[0]
		if m.Kind != model.KModule {
			return Value{}, raise("TypeError", "descriptor '__init__' requires a 'module' object but received a '%s'", r.typeName(m))
		}
		if r.unwrap(args[1]).Kind != value.KindString {
			return Value{}, raise("TypeError", "module.__init__() argument 'name' must be str, not %s", r.typeName(args[1]))
		}
		doc := None
		if len(args) > 2 {
			doc = args[2]
		}
		r.heap.WriteCellValue(uint32(m.Payload), leadOff(0), r.unwrap(args[1]))
		for _, kv := range []moduleConst{{"__name__", args[1]}, {"__doc__", doc}, {"__package__", None}, {"__loader__", None}, {"__spec__", None}} {
			if err := r.dictSetStr(r.moduleDict(m), kv.name, kv.v); err != nil {
				return Value{}, err
			}
		}
		return None, nil
	})
}

// moduleRepr is importlib's _module_repr: from the module's spec, else its file or loader. A module
// imported before importlib, which has no spec yet, shows what its spec will say: a Go module is
// built-in, a compiled-in or embedded one frozen.
func (r *Runtime) moduleRepr(m Value) (string, error) {
	attr := func(o Value, n string) Value {
		v, err := r.getAttr(o, n)
		if err != nil {
			return None
		}
		return v
	}
	quote := func(v Value) (string, error) { return r.toRepr(v) }
	if spec := attr(m, "__spec__"); spec.Kind != model.KNone {
		name := attr(spec, "name")
		ns := "'?'"
		if name.Kind != model.KNone {
			var err error
			if ns, err = quote(name); err != nil {
				return "", err
			}
		}
		origin := attr(spec, "origin")
		if origin.Kind == model.KNone {
			loader := attr(spec, "loader")
			if loader.Kind == model.KNone {
				return "<module " + ns + ">", nil
			}
			if p := attr(loader, "_path"); p.Kind != model.KNone && r.className(r.classOf(loader)) == "NamespaceLoader" {
				l, err := r.call(typeValue(tyList), []Value{p})
				if err != nil {
					return "", err
				}
				ps, err := quote(l)
				if err != nil {
					return "", err
				}
				return "<module " + ns + " (namespace) from " + ps + ">", nil
			}
			ls, err := quote(loader)
			if err != nil {
				return "", err
			}
			return "<module " + ns + " (" + ls + ")>", nil
		}
		if t, _ := r.truth(attr(spec, "has_location")); t {
			os, err := quote(origin)
			if err != nil {
				return "", err
			}
			return "<module " + ns + " from " + os + ">", nil
		}
		return "<module " + ns + " (" + r.str(origin) + ")>", nil
	}
	nameV := attr(m, "__name__")
	ns := "'?'"
	if nameV.Kind != model.KNone {
		var err error
		if ns, err = quote(nameV); err != nil {
			return "", err
		}
	}
	if f, err := r.getAttr(m, "__file__"); err == nil {
		fs, err := quote(f)
		if err != nil {
			return "", err
		}
		return "<module " + ns + " from " + fs + ">", nil
	}
	if loader := attr(m, "__loader__"); loader.Kind != model.KNone {
		ls, err := quote(loader)
		if err != nil {
			return "", err
		}
		return "<module " + ns + " (" + ls + ")>", nil
	}
	name := r.moduleName(m)
	if r.modules[name] == m {
		if _, goModule := r.goModule(name); goModule || name == "builtins" {
			return "<module " + ns + " (built-in)>", nil
		}
		if _, frozen := r.frozenModule(name); frozen {
			return "<module " + ns + " (frozen)>", nil
		}
	}
	return "<module " + ns + ">", nil
}

func init() { lazyInits = append(lazyInits, lazyInit41) }
