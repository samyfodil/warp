package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Weak proxies are docs/56 §7.65: weakref.ProxyType and CallableProxyType
// (Objects/weakrefobject.c) are final classes whose instance holds a reference (§7.45) in its
// native record and is that reference's owner, so a callback and getweakrefs see the proxy. Each
// operation applies to the referent with the proxies among its operands unwrapped; a dead referent
// raises ReferenceError.

var proxyMembers []member
var proxyCallMember member

func (r *Runtime) proxyClass(callable bool) (Value, error) {
	name := "ProxyType"
	members := proxyMembers
	if callable {
		name = "CallableProxyType"
		members = append(slices.Clip(proxyMembers), proxyCallMember)
	}
	if c, ok := r.hostClasses["weakref."+name]; ok {
		return c, nil
	}
	slots, err := r.newTuple(nil)
	if err != nil {
		return Value{}, err
	}
	r.hold(slots)
	c, err := r.goClass("weakref", name, typeValue(tyObject), members,
		moduleConst{"__slots__", slots}, moduleConst{"__hash__", None}, moduleConst{"__doc__", None})
	if err != nil {
		return Value{}, err
	}
	if r.hostClasses == nil {
		r.hostClasses = map[string]Value{}
	}
	r.forever(c)
	r.hostClasses["weakref."+name] = c
	r.markFinal(c, "weakref."+name)
	r.markNoNew(c)
	return c, nil
}

// proxyRef is a proxy's reference, false for anything else.
func (r *Runtime) proxyRef(v Value) (Value, bool) {
	if st, k, ok := r.ioKind(v); ok && k == ioWeakProxy {
		return r.ioField(st, 0), true
	}
	return Value{}, false
}

// weakReferent is v's referent when v is a proxy, else v.
func (r *Runtime) weakReferent(v Value) (Value, error) {
	w, ok := r.proxyRef(v)
	if !ok {
		return v, nil
	}
	t := r.weakTarget(w)
	if t == None {
		return Value{}, raise("ReferenceError", "weakly-referenced object no longer exists")
	}
	return r.held(t), nil
}

// newWeakProxy is proxy(obj, callback=None). Without a callback it is obj's one basic proxy.
func (r *Runtime) newWeakProxy(args []Value) (Value, error) {
	if err := arity("proxy", args, 1, 2); err != nil {
		return Value{}, err
	}
	obj, cb := args[0], None
	if len(args) == 2 {
		cb = args[1]
	}
	if !r.weakable(obj) {
		return Value{}, raise("TypeError", "cannot create weak reference to '%s' object", r.typeName(obj))
	}
	cls, err := r.proxyClass(r.isCallable(obj))
	if err != nil {
		return Value{}, err
	}
	if cb.Kind == model.KNone {
		if w, ok := r.basicWeak(obj, true); ok {
			return r.weakOwner(w), nil
		}
	}
	w, err := r.newWeakRef([]Value{obj, cb})
	if err != nil {
		return Value{}, err
	}
	p, err := r.ioNew(cls, ioWeakProxy, w)
	if err != nil {
		return Value{}, err
	}
	r.setWeakOwner(w, p)
	if cb.Kind == model.KNone {
		r.setBasicWeak(obj, true, w)
	}
	return p, nil
}

// newBasicRef is ReferenceType(obj, callback=None) for the type itself: without a callback it is
// obj's one basic reference, as get_basic_refs finds it.
func (r *Runtime) newBasicRef(args []Value) (Value, error) {
	if len(args) == 1 || len(args) == 2 && args[1].Kind == model.KNone {
		if w, ok := r.basicWeak(args[0], false); ok {
			return w, nil
		}
		w, err := r.newWeakRef(args)
		if err == nil {
			r.setBasicWeak(args[0], false, w)
		}
		return w, err
	}
	return r.newWeakRef(args)
}

// weakKey names obj's basic reference or basic proxy in Runtime.weakBasic.
type weakKey struct {
	target uint32
	proxy  bool
}

func (r *Runtime) basicWeak(obj Value, proxy bool) (Value, bool) {
	ref, ok := weakRefOf(obj)
	if !ok {
		return Value{}, false
	}
	c, ok := r.weakBasic[weakKey{ref, proxy}]
	if !ok {
		return Value{}, false
	}
	w := Value{Kind: model.KWeakRef, Payload: uint64(c)}
	if r.weakTarget(w) != obj {
		return Value{}, false
	}
	return r.held(w), true
}

func (r *Runtime) setBasicWeak(obj Value, proxy bool, w Value) {
	ref, ok := weakRefOf(obj)
	if !ok {
		return
	}
	if r.weakBasic == nil {
		r.weakBasic = map[weakKey]uint32{}
	}
	r.weakBasic[weakKey{ref, proxy}] = uint32(w.Payload)
}

// weakDied drops w, a reference dying by count, from Runtime.weakBasic, as weakref_dealloc unlinks
// it: its referent's next basic reference or proxy is a new one, and nothing finds the dead one,
// whose owner may be freed already.
func (r *Runtime) weakDied(w Value) {
	ref, ok := weakRefOf(r.weakTarget(w))
	if !ok {
		return
	}
	for _, k := range [2]weakKey{{ref, false}, {ref, true}} {
		if r.weakBasic[k] == uint32(w.Payload) {
			delete(r.weakBasic, k)
		}
	}
}

// weakOwnerDied clears w, the reference a dying weakref subclass instance carries, as
// weakref_dealloc clears it: its referent lists it no more and its callback never runs. The
// instance's cell may be freed before w itself dies, so nothing may ask w's owner afterwards.
func (r *Runtime) weakOwnerDied(w Value) {
	r.weakDied(w)
	r.heap.WriteWeakValue(uint32(w.Payload), heap.FinRegRec(0)+value.FRTargetOff, value.Undefined)
}

// pruneBasicWeak drops the basic references the collection cleared or freed.
func (r *Runtime) pruneBasicWeak(live func(uint32) bool) {
	for k, c := range r.weakBasic {
		if !live(c) || r.weakTarget(Value{Kind: model.KWeakRef, Payload: uint64(c)}) == None {
			delete(r.weakBasic, k)
		}
	}
}

func (r *Runtime) weakProxyRepr(p Value) string {
	w, _ := r.proxyRef(p)
	t := r.weakTarget(w)
	return "<weakproxy at " + idHex(p) + " to " + r.typeName(t) + " at " + idHex(t) + ">"
}

func lazyInit114() {
	add := func(name string, fn func(r *Runtime, args []Value) (Value, error)) {
		proxyMembers = append(proxyMembers, member{name, methodFn(name, fn)})
	}
	// unary is a method of the referent alone.
	unary := func(name string, fn func(r *Runtime, t Value) (Value, error)) {
		add(name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args[1:], 0, 0); err != nil {
				return Value{}, err
			}
			t, err := r.weakReferent(args[0])
			if err != nil {
				return Value{}, err
			}
			return fn(r, t)
		})
	}
	// binary is a method of the referent and one operand, both unwrapped.
	binary := func(name string, fn func(r *Runtime, t, o Value) (Value, error)) {
		add(name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args[1:], 1, 1); err != nil {
				return Value{}, err
			}
			t, err := r.weakReferent(args[0])
			if err != nil {
				return Value{}, err
			}
			o, err := r.weakReferent(args[1])
			if err != nil {
				return Value{}, err
			}
			return fn(r, t, o)
		})
	}
	builtin := func(name string) Value { return Value{Kind: model.KBuiltin, Payload: uint64(globalBuiltins[name])} }

	add("__repr__", func(r *Runtime, args []Value) (Value, error) {
		return r.newStr(r.weakProxyRepr(args[0]))
	})
	unary("__str__", func(r *Runtime, t Value) (Value, error) {
		s, err := r.toStr(t)
		if err != nil {
			return Value{}, err
		}
		return r.newStr(s)
	})
	add("__getattribute__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__getattribute__", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		t, err := r.weakReferent(args[0])
		if err != nil {
			return Value{}, err
		}
		name, err := r.attrName(args[1], "getattr")
		if err != nil {
			return Value{}, err
		}
		return r.getAttr(t, name)
	})
	add("__setattr__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__setattr__", args[1:], 2, 2); err != nil {
			return Value{}, err
		}
		t, err := r.weakReferent(args[0])
		if err != nil {
			return Value{}, err
		}
		name, err := r.attrName(args[1], "setattr")
		if err != nil {
			return Value{}, err
		}
		return None, r.setAttr(t, name, args[2])
	})
	add("__delattr__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__delattr__", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		t, err := r.weakReferent(args[0])
		if err != nil {
			return Value{}, err
		}
		name, err := r.attrName(args[1], "delattr")
		if err != nil {
			return Value{}, err
		}
		return None, r.delAttr(t, name)
	})
	for op, names := range cmpDunders {
		binary(names[0], func(r *Runtime, t, o Value) (Value, error) { return r.cmpValue(op, t, o) })
	}
	for op, names := range binDunders {
		if op == bytecode.OpPyPow {
			continue
		}
		binary(names[0], func(r *Runtime, t, o Value) (Value, error) { return r.binary(op, t, o) })
		binary(names[1], func(r *Runtime, t, o Value) (Value, error) { return r.binary(op, o, t) })
	}
	for op, name := range inPlaceDunders {
		binary(name, func(r *Runtime, t, o Value) (Value, error) { return r.inPlace(op, t, o) })
	}
	binary("__divmod__", func(r *Runtime, t, o Value) (Value, error) { return r.call(builtin("divmod"), []Value{t, o}) })
	binary("__rdivmod__", func(r *Runtime, t, o Value) (Value, error) { return r.call(builtin("divmod"), []Value{o, t}) })
	// pow's third operand is unwrapped too, as proxy_pow does.
	for i, name := range []string{"__pow__", "__rpow__"} {
		add(name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args[1:], 1, 2); err != nil {
				return Value{}, err
			}
			ops := make([]Value, len(args))
			for j, a := range args {
				var err error
				if ops[j], err = r.weakReferent(a); err != nil {
					return Value{}, err
				}
			}
			if i == 1 {
				ops[0], ops[1] = ops[1], ops[0]
			}
			if len(ops) == 2 {
				return r.binary(bytecode.OpPyPow, ops[0], ops[1])
			}
			return r.call(builtin("pow"), ops)
		})
	}
	unary("__neg__", (*Runtime).neg)
	unary("__pos__", (*Runtime).unaryPos)
	unary("__invert__", (*Runtime).invert)
	unary("__abs__", func(r *Runtime, t Value) (Value, error) { return r.call(builtin("abs"), []Value{t}) })
	unary("__int__", func(r *Runtime, t Value) (Value, error) { return r.call(typeValue(tyInt), []Value{t}) })
	unary("__float__", func(r *Runtime, t Value) (Value, error) { return r.call(typeValue(tyFloat), []Value{t}) })
	unary("__index__", (*Runtime).toIndex)
	unary("__bool__", func(r *Runtime, t Value) (Value, error) {
		b, err := r.truth(t)
		return Bool(b), err
	})
	unary("__len__", func(r *Runtime, t Value) (Value, error) {
		n, err := r.length(t)
		return Int(int64(n)), err
	})
	binary("__getitem__", (*Runtime).getItem)
	add("__setitem__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__setitem__", args[1:], 2, 2); err != nil {
			return Value{}, err
		}
		t, err := r.weakReferent(args[0])
		if err != nil {
			return Value{}, err
		}
		k, err := r.weakReferent(args[1])
		if err != nil {
			return Value{}, err
		}
		return None, r.setItem(t, k, args[2])
	})
	binary("__delitem__", func(r *Runtime, t, k Value) (Value, error) { return None, r.delItem(t, k) })
	binary("__contains__", func(r *Runtime, t, v Value) (Value, error) {
		ok, err := r.contains(v, t)
		return Bool(ok), err
	})
	unary("__iter__", (*Runtime).getIter)
	unary("__next__", func(r *Runtime, t Value) (Value, error) {
		if !r.isIterator(t) {
			return Value{}, raise("TypeError", "Weakref proxy referenced a non-iterator '%s' object", r.typeName(t))
		}
		v, more, err := r.next(t)
		if err != nil {
			return Value{}, err
		}
		if !more {
			return Value{}, raise("StopIteration", "")
		}
		return v, nil
	})
	unary("__bytes__", func(r *Runtime, t Value) (Value, error) { return r.callMethod(t, "__bytes__") })
	unary("__reversed__", func(r *Runtime, t Value) (Value, error) { return r.callMethod(t, "__reversed__") })
	proxyCallMember = member{"__call__", methodKw("__call__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		t, err := r.weakReferent(args[0])
		if err != nil {
			return Value{}, err
		}
		return r.callKw(t, args[1:], kwn, kwv)
	})}

	modFn("_weakref", "proxy", func(r *Runtime, args []Value) (Value, error) { return r.newWeakProxy(args) })
}

func init() { lazyInits = append(lazyInits, lazyInit114) }
