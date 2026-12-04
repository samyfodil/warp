package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// functools.partial is Modules/_functoolsmodule.c's partial type (v3.12.3): a callable record whose
// slots are the function, the positional arguments (a tuple) and the keywords (a dict), and a fourth
// for the instance __dict__, None until one is made. A class may derive from it, its instances
// carrying the partial in their base slot.

var tyPartial int

const partialDictSlot = 3

func partialType() {
	tyPartial = typeIDs["partial"]
	valueBases[tyPartial] = true
	typeKinds[tyPartial] = model.KPartial
	self := func(r *Runtime, args []Value, name string) (Value, error) {
		if len(args) == 0 || r.unwrap(args[0]).Kind != model.KPartial {
			return Value{}, raise("TypeError", "descriptor '%s' of 'functools.partial' object needs an argument", name)
		}
		return args[0], nil
	}
	call := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		s, err := self(r, args, "__call__")
		if err != nil {
			return Value{}, err
		}
		return r.partialCall(r.unwrap(s), args[1:], kwn, kwv)
	}
	defType(tyPartial, "__call__", func(r *Runtime, args []Value) (Value, error) { return call(r, args, nil, nil) })
	builtins[typeMethods[typeKey{tyPartial, "__call__"}]].kw = call
	defType(tyPartial, "__repr__", func(r *Runtime, args []Value) (Value, error) {
		s, err := self(r, args, "__repr__")
		if err != nil {
			return Value{}, err
		}
		text, err := r.partialRepr(s)
		if err != nil {
			return Value{}, err
		}
		return r.newStr(text)
	})
	defType(tyPartial, "__reduce__", func(r *Runtime, args []Value) (Value, error) {
		s, err := self(r, args, "__reduce__")
		if err != nil {
			return Value{}, err
		}
		if err := arity("__reduce__", args[1:], 0, 0); err != nil {
			return Value{}, err
		}
		return r.partialReduce(s)
	})
	defType(tyPartial, "__setstate__", func(r *Runtime, args []Value) (Value, error) {
		s, err := self(r, args, "__setstate__")
		if err != nil {
			return Value{}, err
		}
		if err := arity("__setstate__", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		return None, r.partialSetState(s, args[1])
	})
}

func (r *Runtime) newPartial(fn, args, kw Value) (Value, error) {
	ref, err := r.newRecord(model.RecCallable, rawInt(0), rawInt(0), rawInt(0), fn, args, kw, None)
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: model.KPartial, Payload: uint64(ref)}), nil
}

// partialNew is partial_new: func's own arguments come first when it is a partial with no instance
// dict, whose call is partial's.
func (r *Runtime) partialNew(args []Value, kwn []string, kwv []Value) (Value, error) {
	if len(args) < 1 {
		return Value{}, raise("TypeError", "type 'partial' takes at least one argument")
	}
	fn := args[0]
	var pargs, pkw Value
	if part, ok := r.partialCallsAsPartial(fn); ok && r.partialDictOf(fn).Kind == model.KNone {
		pargs, pkw, fn = r.cs(part, 1), r.cs(part, 2), r.cs(part, 0)
	}
	if !r.isCallable(fn) {
		return Value{}, raise("TypeError", "the first argument must be callable")
	}
	r.hold(fn)
	nargs, err := r.newTuple(args[1:])
	if err != nil {
		return Value{}, err
	}
	if pargs.Kind != 0 {
		if nargs, err = r.binary(binarySlots["add"], pargs, nargs); err != nil {
			return Value{}, err
		}
	}
	r.hold(nargs)
	var kw Value
	if pkw.Kind == 0 || r.dictLen(mem.Ref(pkw.Payload)) == 0 {
		if kw, err = r.newDict(); err != nil {
			return Value{}, err
		}
	} else if kw, err = r.dictCopy(pkw); err != nil {
		return Value{}, err
	}
	r.hold(kw)
	for i, k := range kwn {
		if err := r.dictSetStr(mem.Ref(kw.Payload), k, kwv[i]); err != nil {
			return Value{}, err
		}
	}
	return r.newPartial(fn, nargs, kw)
}

// partialCallsAsPartial is whether v's type calls through partial_call: a partial, or an instance of
// a class over partial that does not define its own __call__. It returns the partial record.
func (r *Runtime) partialCallsAsPartial(v Value) (Value, bool) {
	p := r.unwrap(v)
	if p.Kind != model.KPartial {
		return Value{}, false
	}
	if v.Kind == model.KPartial {
		return p, true
	}
	fn, ok := r.special(v, "__call__")
	return p, ok && r.isTypeMethod(fn, tyPartial, "__call__")
}

// partialDictOf is the partial's instance __dict__: the record's for a partial, the instance's own for
// an instance of a class over partial; None when it has none.
func (r *Runtime) partialDictOf(v Value) Value {
	if v.Kind == model.KPartial {
		return r.cs(v, partialDictSlot)
	}
	if v.Kind == model.KObj && r.instHasDict(mem.Ref(v.Payload)) {
		if d, err := r.instDictValue(v); err == nil {
			return d
		}
	}
	return None
}

// instHasDict is whether an instance's __dict__ exists in CPython's sense: it has an attribute of its
// own, or its __dict__ has been materialized.
func (r *Runtime) instHasDict(ref mem.Ref) bool {
	has := false
	r.heap.ForEachEntry(uint32(ref), func(c uint32, o int, _ uint32) bool {
		if r.m.ReadU32(mem.Ref(c), o+value.PropFlagsOff)&value.PropPrivate == 0 {
			has = true
			return false
		}
		return true
	})
	if has {
		return true
	}
	_, _, ok := r.privateEntry(ref, pkDictObj)
	return ok
}

// dictCopy is PyDict_Copy.
func (r *Runtime) dictCopy(d Value) (Value, error) {
	c, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	r.hold(c)
	return c, r.update(mem.Ref(c.Payload), d)
}

// partialCall is partial_call: the stored keywords, then the call's over them, after the stored
// arguments.
func (r *Runtime) partialCall(p Value, pos []Value, kwn []string, kwv []Value) (Value, error) {
	stored, err := r.items(r.cs(p, 1))
	if err != nil {
		return Value{}, err
	}
	args := append(append([]Value(nil), stored...), pos...)
	kw := r.cs(p, 2)
	if kw.Kind != model.KDict || r.dictLen(mem.Ref(kw.Payload)) == 0 {
		return r.callKw(r.cs(p, 0), args, kwn, kwv)
	}
	// The stored keywords in their order, each replaced where the call names it, then the call's new
	// ones: PyDict_Copy and PyDict_Merge with override.
	keys, vals := r.dictRecords(mem.Ref(kw.Payload))
	names := make([]string, 0, len(keys)+len(kwn))
	values := make([]Value, 0, len(keys)+len(kwn))
	for i, k := range keys {
		s, ok := r.strValue(k)
		if !ok {
			return Value{}, raise("TypeError", "keywords must be strings")
		}
		v := vals[i]
		if j := indexOf(kwn, s); j >= 0 {
			v = kwv[j]
		}
		names, values = append(names, s), append(values, v)
	}
	for i, k := range kwn {
		if indexOf(names, k) < 0 {
			names, values = append(names, k), append(values, kwv[i])
		}
	}
	return r.callKw(r.cs(p, 0), args, names, values)
}

// partialRepr is partial_repr: the type's tp_name (functools.partial, or a derived class's name),
// the function, the arguments and the keywords as key=repr(value); "..." for a repr already in
// progress.
func (r *Runtime) partialRepr(self Value) (string, error) {
	p := r.unwrap(self)
	if r.reprActive[self] {
		return "...", nil
	}
	if r.reprActive == nil {
		r.reprActive = map[Value]bool{}
	}
	r.reprActive[self] = true
	defer delete(r.reprActive, self)
	name := "functools.partial"
	if self.Kind == model.KObj {
		name = r.className(r.classOf(self))
	}
	var sb strings.Builder
	args, err := r.items(r.cs(p, 1))
	if err != nil {
		return "", err
	}
	for _, a := range args {
		s, err := r.toRepr(a)
		if err != nil {
			return "", err
		}
		sb.WriteString(", ")
		sb.WriteString(s)
	}
	if kw := r.cs(p, 2); kw.Kind == model.KDict {
		keys, vals := r.dictRecords(mem.Ref(kw.Payload))
		for i, k := range keys {
			ks, err := r.toStr(k)
			if err != nil {
				return "", err
			}
			vs, err := r.toRepr(vals[i])
			if err != nil {
				return "", err
			}
			sb.WriteString(", " + ks + "=" + vs)
		}
	}
	fs, err := r.toRepr(r.cs(p, 0))
	if err != nil {
		return "", err
	}
	return name + "(" + fs + sb.String() + ")", nil
}

// partialReduce is partial_reduce: (type(self), (func,), (func, args, keywords, __dict__ or None)).
func (r *Runtime) partialReduce(self Value) (Value, error) {
	p := r.unwrap(self)
	fn := r.cs(p, 0)
	ctor, err := r.newTuple([]Value{fn})
	if err != nil {
		return Value{}, err
	}
	r.hold(ctor)
	state, err := r.newTuple([]Value{fn, r.cs(p, 1), r.cs(p, 2), r.partialDictOf(self)})
	if err != nil {
		return Value{}, err
	}
	r.hold(state)
	return r.newTuple([]Value{r.classOf(self), ctor, state})
}

// partialSetState is partial_setstate: state replaces everything about the partial.
func (r *Runtime) partialSetState(self, state Value) error {
	invalid := raise("TypeError", "invalid partial state")
	st := r.unwrap(state)
	if st.Kind != model.KTuple {
		return invalid
	}
	if r.tupleLen(mem.Ref(st.Payload)) != 4 {
		return invalid
	}
	fn, fnargs, kw, dict := r.tupleAt(mem.Ref(st.Payload), 0), r.tupleAt(mem.Ref(st.Payload), 1), r.tupleAt(mem.Ref(st.Payload), 2), r.tupleAt(mem.Ref(st.Payload), 3)
	if !r.isCallable(fn) || r.unwrap(fnargs).Kind != model.KTuple || kw.Kind != model.KNone && r.unwrap(kw).Kind != model.KDict {
		return invalid
	}
	var err error
	if fnargs.Kind != model.KTuple {
		xs, err := r.items(r.unwrap(fnargs))
		if err != nil {
			return err
		}
		if fnargs, err = r.newTuple(append([]Value(nil), xs...)); err != nil {
			return err
		}
	}
	r.hold(fnargs)
	switch {
	case kw.Kind == model.KNone:
		if kw, err = r.newDict(); err != nil {
			return err
		}
	case kw.Kind != model.KDict:
		if kw, err = r.dictCopy(r.unwrap(kw)); err != nil {
			return err
		}
	}
	p := mem.Ref(r.unwrap(self).Payload)
	r.setField(p, callSlotF, fn)
	r.setField(p, callSlotF+1, fnargs)
	r.setField(p, callSlotF+2, kw)
	if self.Kind == model.KPartial {
		if dict.Kind == model.KNone {
			r.setField(p, callSlotF+partialDictSlot, None)
		} else {
			r.setField(p, callSlotF+partialDictSlot, dict)
		}
		return nil
	}
	if dict.Kind != model.KNone {
		return r.setAttrPlain(self, "__dict__", dict)
	}
	return nil
}

// partialAttr is a partial's own attribute: a member, its __dict__, or an entry of that dict.
func (r *Runtime) partialAttr(p Value, name string) (Value, bool, error) {
	if i := indexOf([]string{"func", "args", "keywords"}, name); i >= 0 {
		return r.cs(p, i), true, nil
	}
	if name == "__dict__" {
		d, err := r.partialDict(p)
		return d, err == nil, err
	}
	if d := r.cs(p, partialDictSlot); d.Kind == model.KDict {
		if v, ok := r.dictGetStr(mem.Ref(d.Payload), name); ok {
			return v, true, nil
		}
	}
	return Value{}, false, nil
}

// partialDict is the partial's __dict__, made empty on first use (PyObject_GenericGetDict).
func (r *Runtime) partialDict(p Value) (Value, error) {
	if d := r.cs(p, partialDictSlot); d.Kind == model.KDict {
		return d, nil
	}
	d, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	r.setField(mem.Ref(p.Payload), callSlotF+partialDictSlot, d)
	return d, nil
}

// partialSetAttr is PyObject_GenericSetAttr on a partial: the members are read-only, __dict__ takes a
// dict, anything else goes into the dict. A nil v deletes.
func (r *Runtime) partialSetAttr(p Value, name string, v *Value) error {
	switch name {
	case "func", "args", "keywords":
		return raise("AttributeError", "readonly attribute")
	case "__dict__":
		if v == nil {
			return raise("TypeError", "cannot delete __dict__")
		}
		if r.unwrap(*v).Kind != model.KDict {
			return raise("TypeError", "__dict__ must be set to a dictionary, not a '%s'", r.typeName(*v))
		}
		r.setField(mem.Ref(p.Payload), callSlotF+partialDictSlot, *v)
		return nil
	}
	d, err := r.partialDict(p)
	if err != nil {
		return err
	}
	if v == nil {
		if _, ok := r.dictGetStr(mem.Ref(d.Payload), name); !ok {
			return raise("AttributeError", "'functools.partial' object has no attribute '%s'", name)
		}
		k, err := r.newStr(name)
		if err != nil {
			return err
		}
		_, err = r.dictDelete(mem.Ref(d.Payload), k)
		return err
	}
	return r.dictSetStr(mem.Ref(d.Payload), name, *v)
}

// partialInstWrite is setattr or delattr (del) on an instance of a class over partial for the members
// partial's own type dict holds as data descriptors, when no class before partial on the MRO
// redefines the name: the members are read-only and __dict__ cannot be deleted.
func (r *Runtime) partialInstWrite(obj Value, name string, del bool) (bool, error) {
	if b, ok := r.baseOf(obj); !ok || b.Kind != model.KPartial {
		return false, nil
	}
	switch name {
	case "func", "args", "keywords":
	case "__dict__":
		if !del {
			return false, nil
		}
	default:
		return false, nil
	}
	for _, c := range r.linearization(r.classOf(obj)) {
		if c.Kind != model.KClass {
			break
		}
		if _, ok := r.dictGetStr(r.clsDict(mem.Ref(c.Payload)), name); ok {
			return false, nil
		}
	}
	if name == "__dict__" {
		return true, raise("TypeError", "cannot delete __dict__")
	}
	return true, raise("AttributeError", "readonly attribute")
}
