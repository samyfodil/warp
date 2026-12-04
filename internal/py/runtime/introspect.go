package runtime

import (
	"slices"
	"sort"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// globals(), locals(), vars() and dir(): docs/56 §7.23. globals() is a live view of the module's
// global slots (kind KGlobals), with a dict for names the code never mentions; locals() is a
// snapshot of the calling frame through PyFunc.Locals.

func (r *Runtime) nameIndex(name string) (int, bool) {
	if r.strIndex == nil {
		r.strIndex = map[string]int{}
		for i, s := range r.art.Strings {
			r.strIndex[s] = i
		}
	}
	i, ok := r.strIndex[name]
	return i, ok
}

// globalsExtra is the dict of globals the code never names, made at first use.
func (r *Runtime) globalsExtra() (mem.Ref, error) {
	if r.extraGlobals == 0 {
		d, err := r.newDict()
		if err != nil {
			return 0, err
		}
		r.m.Pin(mem.Ref(d.Payload))
		r.forever(d)
		r.extraGlobals = mem.Ref(d.Payload)
	}
	return r.extraGlobals, nil
}

// globalItems lists the module's bound globals: __name__ and __doc__ first, as a module's dict
// starts, then the named globals in the order the code first names them, then the extras.
func (r *Runtime) globalItems() ([]Value, []Value, error) {
	var keys, vals []Value
	add := func(name string, v Value) error {
		k, err := r.newStr(name)
		if err != nil {
			return err
		}
		keys, vals = append(keys, k), append(vals, v)
		return nil
	}
	seen := map[string]bool{}
	for _, name := range mainDunders {
		v, err := r.globalGet(name)
		if err != nil {
			return nil, nil, err
		}
		if v.Kind == 0 {
			continue
		}
		if err := add(name, v); err != nil {
			return nil, nil, err
		}
		seen[name] = true
	}
	for i, name := range r.art.Strings {
		if seen[name] {
			continue
		}
		if v := r.globalAt(i); v.Kind != model.KUnbound {
			seen[name] = true
			if err := add(name, v); err != nil {
				return nil, nil, err
			}
		}
	}
	if r.extraGlobals != 0 {
		ek, ev := r.dictRecords(r.extraGlobals)
		for i, k := range ek {
			if k.Kind == value.KindString && seen[r.m.ReadString(mem.Ref(k.Payload))] {
				continue
			}
			keys, vals = append(keys, k), append(vals, ev[i])
		}
	}
	return keys, vals, nil
}

// globalGet reads a global by name for the view: KeyError semantics are the caller's.
func (r *Runtime) globalGet(name string) (Value, error) {
	if i, ok := r.nameIndex(name); ok {
		if v := r.globalAt(i); v.Kind != model.KUnbound {
			return v, nil
		}
	}
	if r.extraGlobals != 0 {
		if v, ok := r.dictGetStr(r.extraGlobals, name); ok {
			return v, nil
		}
	}
	v, _, err := r.mainDefault(name)
	return v, err
}

// mainDunders are the names __main__'s dict starts with, in CPython's order.
var mainDunders = []string{"__name__", "__doc__", "__package__", "__loader__", "__spec__", "__annotations__", "__builtins__", "__file__", "__cached__"}

// mainDefault is what the program's global name reads before the program binds it: the attributes
// CPython's __main__ starts with (its loader made at first use); ok false for any other name.
func (r *Runtime) mainDefault(name string) (Value, bool, error) {
	if r.mainGone[name] {
		return Value{}, false, nil
	}
	switch name {
	case "__name__":
		v, err := r.newStr("__main__")
		return v, true, err
	case "__doc__", "__package__", "__spec__", "__cached__":
		return None, true, nil
	case "__file__":
		v, err := r.newStr(r.mainFile())
		return v, true, err
	case "__builtins__":
		v, err := r.importModule("builtins")
		return v, true, err
	case "__annotations__", "__loader__":
		// One object, kept as the global once made.
		var v Value
		var err error
		if name == "__annotations__" {
			v, err = r.newDict()
		} else {
			v, err = r.mainLoader()
		}
		if err != nil {
			return Value{}, true, err
		}
		k, err := r.newStr(name)
		if err != nil {
			return Value{}, true, err
		}
		return v, true, r.globalsSetItem(k, v)
	}
	return Value{}, false, nil
}

// mainLoader is __main__'s __loader__: importlib's SourceFileLoader for the program's file.
func (r *Runtime) mainLoader() (Value, error) {
	ext, err := r.importModule("_frozen_importlib_external")
	if err != nil {
		return Value{}, err
	}
	cls, ok := r.dictGetStr(r.moduleDict(ext), "SourceFileLoader")
	if !ok {
		return None, nil
	}
	n, err := r.newStr("__main__")
	if err != nil {
		return Value{}, err
	}
	f, err := r.newStr(r.mainFile())
	if err != nil {
		return Value{}, err
	}
	return r.call(cls, []Value{n, f})
}

func (r *Runtime) globalsKey(k Value) (string, error) {
	s, ok := r.strValue(k)
	if !ok {
		return "", raise("TypeError", "globals() keys must be str here, not %s", r.typeName(k))
	}
	return s, nil
}

func (r *Runtime) globalsGetItem(k Value) (Value, error) {
	name, err := r.globalsKey(k)
	if err != nil {
		return Value{}, err
	}
	v, err := r.globalGet(name)
	if err == nil && v.Kind == 0 {
		return Value{}, r.keyError(k)
	}
	return v, err
}

func (r *Runtime) globalsSetItem(k, v Value) error {
	name, err := r.globalsKey(k)
	if err != nil {
		return err
	}
	if i, ok := r.nameIndex(name); ok {
		r.setGlobalAt(i, v)
		return nil
	}
	d, err := r.globalsExtra()
	if err != nil {
		return err
	}
	return r.dictSet(d, k, v)
}

func (r *Runtime) globalsDelItem(k Value) error {
	name, err := r.globalsKey(k)
	if err != nil {
		return err
	}
	// A __main__ attribute deleted stays deleted, rather than read its default again.
	gone := func() {
		if r.mainGone == nil {
			r.mainGone = map[string]bool{}
		}
		r.mainGone[name] = true
	}
	if i, ok := r.nameIndex(name); ok {
		if r.globalAt(i).Kind != model.KUnbound {
			r.setGlobalAt(i, Value{})
			gone()
			return nil
		}
	}
	if r.extraGlobals != 0 {
		if ok, err := r.dictDelete(r.extraGlobals, k); err != nil || ok {
			gone()
			return err
		}
	}
	if v, ok, err := r.mainDefault(name); err != nil || ok && v.Kind != 0 {
		if err != nil {
			return err
		}
		gone()
		return nil
	}
	return r.keyError(k)
}

// globalsDict is a dict copy of the view, which the dict operations it lacks go through.
func (r *Runtime) globalsDict() (Value, error) {
	keys, vals, err := r.globalItems()
	if err != nil {
		return Value{}, err
	}
	d, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	for i, k := range keys {
		if err := r.dictSet(mem.Ref(d.Payload), k, vals[i]); err != nil {
			return Value{}, err
		}
	}
	return d, nil
}

// locals is the calling frame's bound locals, its cells' and closure's values included; at module
// level it is globals().
func (r *Runtime) locals() (Value, error) {
	if len(r.frames) == 0 {
		return Value{Kind: model.KGlobals, Payload: 0}, nil
	}
	return r.localsOf(len(r.frames) - 1)
}

// localsOf is locals() for stack entry i.
func (r *Runtime) localsOf(i int) (Value, error) {
	top := r.frames[i]
	pf := r.pyFunc(top.fi)
	if top.locals.Kind != 0 {
		return r.withCompLocals(top.locals, top.fi, top.frame, top.pc)
	}
	if top.fi == 0 || pf.Module != "" || r.isUnitBody(top.fi) {
		return r.withCompLocals(globalsValue(top.globals), top.fi, top.frame, top.pc)
	}
	// A frame's locals() is one dict, refreshed from its variables each time, as CPython's f_locals:
	// what exec bound there stays, an unbound variable's name goes.
	d := Value{Kind: model.KDict, Payload: uint64(top.flocals)}
	if top.flocals == 0 {
		var err error
		if d, err = r.newDict(); err != nil {
			return Value{}, err
		}
		r.incRef(d)
		r.frames[i].flocals = mem.Ref(d.Payload)
	}
	if err := r.localsInto(d, top.fi, top.frame, top.pc); err != nil {
		return Value{}, err
	}
	return d, nil
}

// compLocals is the bound targets of the inlined comprehensions function fi runs at pc in register
// window frame, by name, the innermost comprehension's where names repeat.
func (r *Runtime) compLocals(fi int, frame mem.Ref, pc int) map[string]Value {
	return r.compLocalsFrom(fi, func(reg int) Value { return r.get(frame, reg) }, pc)
}

func (r *Runtime) compLocalsFrom(fi int, get func(int) Value, pc int) map[string]Value {
	var out map[string]Value
	lo := map[string]uint32{}
	for _, c := range r.pyFunc(fi).CompLocals {
		if pc < int(c.Lo) || pc >= int(c.Hi) {
			continue
		}
		if l, ok := lo[c.Name]; ok && l > c.Lo {
			continue
		}
		lo[c.Name] = c.Lo
		if out == nil {
			out = map[string]Value{}
		}
		out[c.Name] = get(int(c.Reg))
	}
	return out
}

// withCompLocals is a module or class body's locals() at pc: its namespace, or inside an inlined
// comprehension a copy of it with the comprehension's bound targets, as _PyFrame_GetLocals adds the
// hidden locals.
func (r *Runtime) withCompLocals(ns Value, fi int, frame mem.Ref, pc int) (Value, error) {
	var names []string
	vals := r.compLocals(fi, frame, pc)
	for n, v := range vals {
		if v.Kind != model.KUnbound {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return ns, nil
	}
	sort.Strings(names)
	d, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	r.hold(d)
	if _, err := r.callMethod(d, "update", ns); err != nil {
		return Value{}, err
	}
	for _, n := range names {
		if err := r.dictSetStr(mem.Ref(d.Payload), n, vals[n]); err != nil {
			return Value{}, err
		}
	}
	return d, nil
}

// objectDunders are the attributes every object has, which dir() lists as CPython's does.
var objectDunders = []string{"__class__", "__delattr__", "__dir__", "__doc__", "__eq__", "__format__", "__ge__",
	"__getattribute__", "__getstate__", "__gt__", "__hash__", "__init__", "__init_subclass__", "__le__", "__lt__",
	"__ne__", "__new__", "__reduce__", "__reduce_ex__", "__repr__", "__setattr__", "__sizeof__", "__str__",
	"__subclasshook__"}

// dirOf is dir(v): type(v).__dir__(v), sorted.
func (r *Runtime) dirOf(v Value) (Value, error) {
	if v.Kind == model.KGlobals {
		keys, _, err := r.globalItems()
		if err != nil {
			return Value{}, err
		}
		l, err := r.newList(keys)
		if err != nil {
			return Value{}, err
		}
		return r.callKw(Value{Kind: model.KBuiltin, Payload: uint64(globalBuiltins["sorted"])}, []Value{l}, nil, nil)
	}
	fn, err := r.getAttr(r.classOf(v), "__dir__")
	if err != nil {
		return Value{}, err
	}
	res, err := r.call(fn, []Value{v})
	if err != nil {
		return Value{}, err
	}
	return r.callKw(Value{Kind: model.KBuiltin, Payload: uint64(globalBuiltins["sorted"])}, []Value{res}, nil, nil)
}

func introspectBuiltins() {
	def("globals", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("globals", args, 0, 0); err != nil {
			return Value{}, err
		}
		return globalsValue(r.curGlobals()), nil
	})
	def("locals", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("locals", args, 0, 0); err != nil {
			return Value{}, err
		}
		return r.locals()
	})
	def("dir", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("dir", args, 0, 1); err != nil {
			return Value{}, err
		}
		if len(args) == 1 {
			return r.dirOf(args[0])
		}
		l, err := r.locals()
		if err != nil {
			return Value{}, err
		}
		if l.Kind == model.KGlobals {
			return r.dirOf(l)
		}
		return r.callKw(Value{Kind: model.KBuiltin, Payload: uint64(globalBuiltins["sorted"])}, []Value{l}, nil, nil)
	})
	view := func(name string, lo, hi int, fn func(r *Runtime, args []Value) (Value, error)) {
		def(name, model.KGlobals, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args[1:], lo, hi); err != nil {
				return Value{}, err
			}
			return fn(r, args[1:])
		})
	}
	// The reading methods answer from a dict copy; the writing ones go through the view.
	for _, name := range []string{"keys", "values", "items", "copy"} {
		view(name, 0, 0, func(r *Runtime, args []Value) (Value, error) {
			d, err := r.globalsDict()
			if err != nil || name == "copy" {
				return d, err
			}
			fn, self, err := r.loadMethod(d, name)
			if err != nil {
				return Value{}, err
			}
			return r.call(fn, []Value{self})
		})
	}
	view("get", 1, 2, func(r *Runtime, args []Value) (Value, error) {
		name, err := r.globalsKey(args[0])
		if err != nil {
			return Value{}, err
		}
		v, err := r.globalGet(name)
		if err == nil && v.Kind == 0 {
			v = None
			if len(args) == 2 {
				v = args[1]
			}
		}
		return v, err
	})
	view("setdefault", 1, 2, func(r *Runtime, args []Value) (Value, error) {
		name, err := r.globalsKey(args[0])
		if err != nil {
			return Value{}, err
		}
		v, err := r.globalGet(name)
		if err != nil || v.Kind != 0 {
			return v, err
		}
		v = None
		if len(args) == 2 {
			v = args[1]
		}
		return v, r.globalsSetItem(args[0], v)
	})
	view("clear", 0, 0, func(r *Runtime, args []Value) (Value, error) {
		d, err := r.globalsDict()
		if err != nil {
			return Value{}, err
		}
		keys, _ := r.dictRecords(mem.Ref(d.Payload))
		for _, k := range keys {
			if err := r.globalsDelItem(k); err != nil {
				return Value{}, err
			}
		}
		return None, nil
	})
	view("popitem", 0, 0, func(r *Runtime, args []Value) (Value, error) {
		d, err := r.globalsDict()
		if err != nil {
			return Value{}, err
		}
		keys, vals := r.dictRecords(mem.Ref(d.Payload))
		if len(keys) == 0 {
			return Value{}, raise("KeyError", "popitem(): dictionary is empty")
		}
		k, v := keys[len(keys)-1], vals[len(keys)-1]
		item, err := r.newTuple([]Value{k, v})
		if err != nil {
			return Value{}, err
		}
		r.hold(item)
		return item, r.globalsDelItem(k)
	})
	view("pop", 1, 2, func(r *Runtime, args []Value) (Value, error) {
		v, err := r.globalsGetItem(args[0])
		if err != nil {
			if len(args) == 2 {
				return args[1], nil
			}
			return Value{}, err
		}
		return v, r.globalsDelItem(args[0])
	})
	// update(other=(), /, **kw), as dict.update: other's items, then the keywords.
	globalsUpdate := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if err := arity("update", args[1:], 0, 1); err != nil {
			return Value{}, err
		}
		d, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		r.hold(d)
		if len(args) == 2 {
			if err := r.update(mem.Ref(d.Payload), args[1]); err != nil {
				return Value{}, err
			}
		}
		for i, k := range kwn {
			if err := r.dictSetStr(mem.Ref(d.Payload), k, kwv[i]); err != nil {
				return Value{}, err
			}
		}
		keys, vals := r.dictRecords(mem.Ref(d.Payload))
		for i, k := range keys {
			if err := r.globalsSetItem(k, vals[i]); err != nil {
				return Value{}, err
			}
		}
		return None, nil
	}
	def("update", model.KGlobals, func(r *Runtime, args []Value) (Value, error) { return globalsUpdate(r, args, nil, nil) })
	builtins[methods[methodKey{model.KGlobals, "update"}]].kw = globalsUpdate
}

// localsInto refreshes d, a frame's f_locals, from function fi's variables in the register window
// frame: a bound variable's value, an unbound one's name removed, then the free variables, then the
// targets of the inlined comprehensions running at pc (-1 for none).
func (r *Runtime) localsInto(d Value, fi int, frame mem.Ref, pc int) error {
	return r.localsFrom(d, fi, func(reg int) Value { return r.get(frame, reg) }, pc)
}

// localsFrom is localsInto over the registers get reads.
func (r *Runtime) localsFrom(d Value, fi int, get func(int) Value, pc int) error {
	pf := r.pyFunc(fi)
	set := func(name string, v Value) error {
		if strings.HasPrefix(name, ".") {
			return nil
		}
		if v.Kind == model.KUnbound {
			k, err := r.newStr(name)
			if err != nil {
				return err
			}
			_, err = r.dictDelete(mem.Ref(d.Payload), k)
			return err
		}
		return r.dictSetStr(mem.Ref(d.Payload), name, v)
	}
	for reg, name := range pf.Locals {
		if name == "" {
			continue
		}
		v := get(reg)
		if v.Kind == value.KindBox {
			v = r.boxGet(uint32(v.Payload))
		}
		if err := set(name, v); err != nil {
			return err
		}
	}
	if len(pf.FreeNames) > 0 {
		if fn := get(int(pf.ClosureReg)); isFunction(fn) {
			for i, name := range pf.FreeNames {
				if err := set(name, r.boxGet(r.upvalBox(fn, i))); err != nil {
					return err
				}
			}
		}
	}
	if len(pf.CompLocals) == 0 {
		return nil
	}
	vals := r.compLocalsFrom(fi, get, pc)
	for _, c := range pf.CompLocals {
		if v, ok := vals[c.Name]; ok {
			if err := set(c.Name, v); err != nil {
				return err
			}
		} else if !slices.Contains(pf.Locals, c.Name) && !slices.Contains(pf.FreeNames, c.Name) {
			// A finished comprehension's target goes, as its saved outer value comes back.
			if err := set(c.Name, Value{}); err != nil {
				return err
			}
		}
	}
	return nil
}
