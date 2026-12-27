package runtime

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Weak references are docs/56 §7.45: a reference is a one-record TagFinRegistry cell (the JS
// FinalizationRegistry's layout) on the runtime's weak list. Its callback is the registry callback,
// its referent the record's weak target, its cached hash the record's held value, and the instance
// of a ReferenceType subclass that carries it (if any) the record's weak token.

var tyWeakRef int

func lazyInit115() {
	tyWeakRef = typeIDs["ReferenceType"]
	typeModules["ReferenceType"] = "weakref"
	valueBases[tyWeakRef] = true
	defType(tyWeakRef, "__new__", func(r *Runtime, args []Value) (Value, error) {
		if len(args) == 0 || !isClass(args[0]) {
			return Value{}, raise("TypeError", "ReferenceType.__new__(X): X is not a type object")
		}
		if args[0].Kind == model.KType {
			return r.newBasicRef(args[1:])
		}
		v, err := r.newWeakRef(args[1:])
		if err != nil {
			return v, err
		}
		return r.newInstance(args[0], v)
	})
	// weakref___init__ checks what __new__ took: one or two arguments, no keywords; __new__ takes
	// keywords and leaves them to a subclass's own __init__.
	defType(tyWeakRef, "__init__", func(r *Runtime, args []Value) (Value, error) {
		return None, unpackTuple("__init__", args[min(len(args), 1):], 1, 2)
	})
	initID, newID := typeMethods[typeKey{tyWeakRef, "__init__"}], typeMethods[typeKey{tyWeakRef, "__new__"}]
	builtins[initID].kw = func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(kwn) > 0 {
			return Value{}, raise("TypeError", "ref() takes no keyword arguments")
		}
		return builtins[initID].fn(r, args)
	}
	builtins[newID].kw = func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		return builtins[newID].fn(r, args)
	}
	defType(tyWeakRef, "__call__", func(r *Runtime, args []Value) (Value, error) {
		return r.weakTarget(r.unwrap(args[0])), nil
	})
	defType(tyWeakRef, "__hash__", func(r *Runtime, args []Value) (Value, error) {
		h, err := r.weakHash(r.unwrap(args[0]))
		return Int(int64(h)), err
	})
	defType(tyWeakRef, "__eq__", func(r *Runtime, args []Value) (Value, error) {
		return r.weakCompare(args[0], args[1], true)
	})
	defType(tyWeakRef, "__ne__", func(r *Runtime, args []Value) (Value, error) {
		return r.weakCompare(args[0], args[1], false)
	})
	defType(tyWeakRef, "__repr__", func(r *Runtime, args []Value) (Value, error) {
		return r.newStr(r.weakRepr(args[0]))
	})
	spec("_weakref").consts = func(r *Runtime) ([]moduleConst, error) {
		t := typeValue(tyWeakRef)
		p, err := r.proxyClass(false)
		if err != nil {
			return nil, err
		}
		cp, err := r.proxyClass(true)
		if err != nil {
			return nil, err
		}
		return []moduleConst{{"ref", t}, {"ReferenceType", t}, {"ProxyType", p}, {"CallableProxyType", cp}}, nil
	}
	modFn("_weakref", "getweakrefcount", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("getweakrefcount", args, 1, 1); err != nil {
			return Value{}, err
		}
		return Int(int64(len(r.weakRefsTo(args[0])))), nil
	})
	modFn("_weakref", "getweakrefs", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("getweakrefs", args, 1, 1); err != nil {
			return Value{}, err
		}
		return r.newList(r.weakRefsTo(args[0]))
	})
	modFn("_weakref", "_remove_dead_weakref", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_remove_dead_weakref", args, 2, 2); err != nil {
			return Value{}, err
		}
		d := r.unwrap(args[0])
		if d.Kind != model.KDict {
			return Value{}, raise("TypeError", "_remove_dead_weakref() argument 1 must be dict, not %s", r.typeName(args[0]))
		}
		v, ok, err := r.dictGet(mem.Ref(d.Payload), args[1])
		if err != nil || !ok {
			return None, err
		}
		if w := r.unwrap(v); w.Kind == model.KWeakRef && r.weakTarget(w) == None {
			_, err = r.dictDelete(mem.Ref(d.Payload), args[1])
		}
		return None, err
	})
}

// weakable reports whether CPython lets v be weakly referenced.
func (r *Runtime) weakable(v Value) bool {
	switch v.Kind {
	case model.KObj, model.KExc:
		return r.layoutOf(r.classOf(v)).weak
	case model.KClass, model.KType, value.KindFunction, model.KBuiltin, model.KMeth, model.KSet, model.KFrozenSet,
		model.KGen, model.KCoro, model.KAsyncGen, model.KModule, model.KPartial, model.KWeakRef, model.KLock, model.KRLock:
		return true
	case model.KIter:
		// Of the native iterators only itertools' tee objects keep a weak-reference list.
		return r.variant(mem.Ref(v.Payload)) == model.RecTool && r.toolKind(mem.Ref(v.Payload)) == toolTee
	}
	return false
}

// weakRefOf is the cell a Python value that the weak pass may clear refers to; scalars and the
// builtin ids are never collected.
func weakRefOf(v value.Value) (uint32, bool) {
	switch v.Kind {
	case model.KObj, model.KExc, model.KClass, value.KindFunction, model.KMeth, model.KSet, model.KFrozenSet,
		model.KGen, model.KCoro, model.KAsyncGen, model.KModule, model.KPartial, model.KWeakRef, model.KIter,
		model.KLock, model.KRLock:
		return uint32(v.Payload), true
	}
	return 0, false
}

// newWeakRef is ReferenceType(obj, callback=None).
func (r *Runtime) newWeakRef(args []Value) (Value, error) {
	if err := arity("ReferenceType", args, 1, 2); err != nil {
		return Value{}, err
	}
	obj, cb := args[0], None
	if len(args) == 2 {
		cb = args[1]
	}
	if !r.weakable(obj) {
		return Value{}, raise("TypeError", "cannot create weak reference to '%s' object", r.typeName(obj))
	}
	cell, err := r.m.Alloc(value.TagFinRegistry, uint32(heap.FinRegRec(1)))
	if err != nil {
		return Value{}, err
	}
	c := uint32(cell)
	r.heap.WriteCellValue(c, value.FRCallbackOff, cb)
	r.m.WriteU32(cell, value.FRCountOff, 1)
	r.m.WriteU32(cell, value.FRCapOff, 1)
	r.heap.WriteWeakValue(c, heap.FinRegRec(0)+value.FRTargetOff, obj)
	r.setRCFlag(obj, rcWeak)
	r.heap.WriteCellValue(c, heap.FinRegRec(0)+value.FRTokenOff, value.Undefined)
	r.m.WriteU32(cell, value.FRNextOff, r.weakHead)
	r.weakHead = c
	if t, ok := counted(obj); ok {
		if r.weakOf == nil {
			r.weakOf = map[mem.Ref][]uint32{}
		}
		r.weakOf[t] = append(r.weakOf[t], c)
	}
	return r.held(Value{Kind: model.KWeakRef, Payload: uint64(c)}), nil
}

// weakTarget is a reference's referent, None once it is collected.
func (r *Runtime) weakTarget(w Value) Value {
	v := r.heap.ReadCellValue(uint32(w.Payload), heap.FinRegRec(0)+value.FRTargetOff)
	if v == value.Undefined {
		return None
	}
	return v
}

func (r *Runtime) weakCallback(w Value) Value {
	return r.heap.ReadCellValue(uint32(w.Payload), value.FRCallbackOff)
}

// weakOwner is what a reference is to its program: the subclass instance carrying it, or itself.
func (r *Runtime) weakOwner(w Value) Value {
	if o := r.heap.ReadCellValue(uint32(w.Payload), heap.FinRegRec(0)+value.FRTokenOff); o != value.Undefined {
		return o
	}
	return w
}

func (r *Runtime) setWeakOwner(w, inst Value) {
	r.heap.WriteWeakValue(uint32(w.Payload), heap.FinRegRec(0)+value.FRTokenOff, inst)
}

// weakHash is hash(ref): the referent's, computed once and kept, so a reference hashed while its
// referent lived keeps its hash.
func (r *Runtime) weakHash(w Value) (uint64, error) {
	at := heap.FinRegRec(0) + value.FRHeldOff
	if h := r.heap.ReadCellValue(uint32(w.Payload), at); h.Kind == model.KInt {
		return h.Payload, nil
	}
	t := r.weakTarget(w)
	if t == None {
		return 0, raise("TypeError", "weak object has gone away")
	}
	// The reference does not count the referent, whose last holder another thread may let go of
	// while the call lets it run.
	h, err := r.hash(r.held(t))
	if err != nil {
		return 0, err
	}
	r.heap.WriteCellValue(uint32(w.Payload), at, rawInt(int64(h)))
	return h, nil
}

// weakCompare is == (eq) or != between references: by referent while both are alive, else by
// identity.
func (r *Runtime) weakCompare(a, b Value, eq bool) (Value, error) {
	wa, wb := r.unwrap(a), r.unwrap(b)
	if wa.Kind != model.KWeakRef || wb.Kind != model.KWeakRef {
		return Value{Kind: model.KNotImplemented, Payload: 0}, nil
	}
	ta, tb := r.weakTarget(wa), r.weakTarget(wb)
	if ta == None || tb == None {
		return Bool((a == b) == eq), nil // a dead reference is equal only to itself
	}
	// Neither reference counts its referent, whose last holder another thread may let go of while a
	// call lets it run.
	r.hold(ta, tb)
	// weakref_richcompare: the referents' own comparison, its result as it is, no identity shortcut.
	op := bytecode.OpPyEq
	if !eq {
		op = bytecode.OpPyNe
	}
	if isInstance(ta) || isInstance(tb) {
		return r.richCompare(op, ta, tb)
	}
	v, err := r.compare(op, ta, tb)
	return Bool(v), err
}

func (r *Runtime) weakRepr(w Value) string {
	self, t := idHex(w), r.weakTarget(r.unwrap(w))
	if t == None {
		return "<weakref at " + self + "; dead>"
	}
	return "<weakref at " + self + "; to '" + r.typeName(t) + "' at " + idHex(t) + ">"
}

// weakRefsTo lists the live references to obj.
// They come in CPython's order: the basic reference, the basic proxy, then the others, the newest
// first, as each is put right after those two.
func (r *Runtime) weakRefsTo(obj Value) []Value {
	var basic, proxy uint32
	if ref, ok := weakRefOf(obj); ok {
		basic, proxy = r.weakBasic[weakKey{ref, false}], r.weakBasic[weakKey{ref, true}]
	}
	var first, second Value
	var out []Value
	for c := r.weakHead; c != 0; c = r.m.ReadU32(mem.Ref(c), value.FRNextOff) {
		w := Value{Kind: model.KWeakRef, Payload: uint64(c)}
		o := r.weakOwner(w)
		if r.isDead(w) || r.isDead(o) || r.weakTarget(w) != obj {
			continue
		}
		switch c {
		case basic:
			first = o
		case proxy:
			second = o
		default:
			out = append(out, o)
		}
	}
	for _, v := range []Value{second, first} {
		if v.Kind != 0 {
			out = append([]Value{v}, out...)
		}
	}
	r.hold(out...)
	return out
}

// weakPass is the collection's weak step: references whose referent went unmarked are cleared.
func (r *Runtime) weakPass() {
	live := func(ref uint32) bool { return r.marked(mem.Ref(ref)) }
	if r.heap.FinRegWeakPass(&r.weakHead, live, weakRefOf) {
		r.weakDue = true
	}
	// The references the collection kept, by referent: dead cells are gone from the list now.
	clear(r.weakOf)
	for c := r.weakHead; c != 0; c = r.m.ReadU32(mem.Ref(c), value.FRNextOff) {
		if t, ok := counted(r.heap.ReadCellValue(c, heap.FinRegRec(0)+value.FRTargetOff)); ok {
			r.weakOf[t] = append(r.weakOf[t], c)
		}
	}
	r.pruneBasicWeak(live)
}

// gc collects, then calls the callbacks of the references it cleared, at the safe point that ran it.
// A callback's exception is reported as unraisable, as CPython does.
// loopPoint is a safe point between the iterations of a builtin's loop that can run for as long as
// its input does (chain over empty iterables): it lets go of what the last iteration held, kept
// elsewhere if still needed, and collects when the heap asks, as the interpreter does between
// instructions.
func (r *Runtime) loopPoint(mark int) {
	r.dropRoots(mark)
	if r.gcDue() {
		r.autoGC()
	}
}

func (r *Runtime) gc() {
	if r.collecting {
		return
	}
	r.collect(true)
	defer r.runAgFinalizers()
	r.weakCallbacks()
}

// weakCallbacks calls the callbacks of the references a collection or a death cleared.
func (r *Runtime) weakCallbacks() {
	if !r.weakDue && len(r.weakPending) == 0 {
		return
	}
	var due []Value
	take := func(c uint32) {
		if r.m.ReadU32(mem.Ref(c), value.FRPendingOff) == 0 {
			return
		}
		r.m.WriteU32(mem.Ref(c), value.FRPendingOff, 0)
		w := Value{Kind: model.KWeakRef, Payload: uint64(c)}
		if cb := r.weakCallback(w); cb.Kind != model.KNone {
			r.heap.WriteCellValue(c, value.FRCallbackOff, None)
			due = append(due, cb, r.weakOwner(w))
		}
	}
	if r.weakDue {
		r.weakDue = false
		for c := r.weakHead; c != 0; c = r.m.ReadU32(mem.Ref(c), value.FRNextOff) {
			take(c)
		}
	}
	pending := r.weakPending
	r.weakPending = nil
	for _, c := range pending {
		take(c)
	}
	r.hold(due...)
	for i := 0; i < len(due); i += 2 {
		if _, err := r.call(due[i], []Value{due[i+1]}); err != nil {
			r.unraisable(due[i], err)
		}
	}
}

// unraisable reports an exception nothing can catch through sys.unraisablehook, as
// PyErr_WriteUnraisable does; a failing hook is reported by the default one.
func (r *Runtime) unraisable(obj Value, err error) { r.unraisableMsg(obj, err, "") }

// unraisableMsg is unraisable with the report's message (_PyErr_WriteUnraisableMsg); "" is the
// default "Exception ignored in".
func (r *Runtime) unraisableMsg(obj Value, err error, msg string) {
	args, aerr := r.unraisableArgs(obj, err, msg)
	if aerr != nil {
		return
	}
	r.hold(args)
	hook, herr := r.sysStream("unraisablehook")
	if herr == nil && hook.Kind != model.KNone && hook != (Value{Kind: model.KBuiltin, Payload: uint64(sysHookIDs["__unraisablehook__"])}) {
		if _, cerr := r.call(hook, []Value{args}); cerr == nil {
			return
		} else if hargs, aerr := r.unraisableArgs(hook, cerr, "Exception ignored in sys.unraisablehook"); aerr == nil {
			r.defaultUnraisable(hargs)
		}
	}
	r.defaultUnraisable(args)
}

func init() { lazyInits = append(lazyInits, lazyInit115) }
