package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// _thread._local is Modules/_threadmodule.c's localobject: each thread sees its own attribute dict.
// The instance keeps the dicts by thread ident in a private dict, and every attribute access first
// points the instance's storage at the running thread's dict, so the generic lookup reads it. The
// dicts of a thread that ended are dropped; r.threadLocals holds a weak reference to every instance.

const (
	pkLocalDicts = "\x00PyLocalDicts"
	pkLocalInit  = "\x00PyLocalInit"
)

var localMembers []member

// localInitIsObject reports whether cls keeps object.__init__, whose instances take no arguments.
func (r *Runtime) localInitIsObject(cls Value) bool {
	fn, ok := r.lookup(cls, "__init__")
	return !ok || r.isTypeMethod(fn, tyObject, "__init__")
}

func (r *Runtime) localPrivate(self Value, name string) (Value, bool) {
	cell, off, ok := r.privateEntry(mem.Ref(self.Payload), name)
	if !ok {
		return Value{}, false
	}
	return r.heap.EntryRaw(cell, off), true
}

func (r *Runtime) setLocalPrivate(self Value, name string, v Value) error {
	k, err := r.internKey(name)
	if err != nil {
		return err
	}
	return r.heap.AppendProp(uint32(self.Payload), k, v, value.PropPrivate)
}

// localNew is local_new: the instance, its arguments kept for the __init__ each new thread runs,
// and the creating thread's dict, made without running __init__ (the class call runs it).
func (r *Runtime) localNew(args []Value, kwn []string, kwv []Value) (Value, error) {
	if len(args) == 0 || !isClass(args[0]) {
		return Value{}, raise("TypeError", "_thread._local.__new__(X): X is not a type object")
	}
	cls := args[0]
	if (len(args) > 1 || len(kwn) > 0) && r.localInitIsObject(cls) {
		return Value{}, raise("TypeError", "Initialization arguments are not supported")
	}
	self, err := r.newInstance(cls, None)
	if err != nil {
		return Value{}, err
	}
	pos, err := r.newTuple(args[1:])
	if err != nil {
		return Value{}, err
	}
	kw, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	for i, n := range kwn {
		if err := r.dictSetStr(mem.Ref(kw.Payload), n, kwv[i]); err != nil {
			return Value{}, err
		}
	}
	init, err := r.newTuple([]Value{pos, kw})
	if err != nil {
		return Value{}, err
	}
	dicts, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	if err := r.setLocalPrivate(self, pkLocalInit, init); err != nil {
		return Value{}, err
	}
	if err := r.setLocalPrivate(self, pkLocalDicts, dicts); err != nil {
		return Value{}, err
	}
	w, err := r.newWeakRef([]Value{self})
	if err != nil {
		return Value{}, err
	}
	r.own(w)
	r.threadLocals = append(r.threadLocals, w)
	if _, err := r.localNewDict(self, dicts); err != nil {
		return Value{}, err
	}
	return self, nil
}

// localNewDict makes the running thread's dict of self and points self's storage at it.
func (r *Runtime) localNewDict(self, dicts Value) (Value, error) {
	d, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	if err := r.dictSet(mem.Ref(dicts.Payload), Int(r.cur.ident), d); err != nil {
		return Value{}, err
	}
	r.heap.SetInternal(uint32(self.Payload), uint32(d.Payload))
	return d, nil
}

// localDict is _ldict: the running thread's dict of self, which self's storage now reads. A thread's
// first access makes it and runs the class's __init__ with the arguments the instance was made with;
// should that fail, the dict is dropped, so the next access makes it again.
func (r *Runtime) localDict(self Value) (Value, error) {
	if self.Kind != model.KObj {
		return Value{}, raise("TypeError", "descriptor requires a '_thread._local' object but received '%s'", r.typeName(self))
	}
	dicts, ok := r.localPrivate(self, pkLocalDicts)
	if !ok {
		return Value{}, raise("SystemError", "Couldn't get thread-state dictionary")
	}
	d, ok, err := r.dictGet(mem.Ref(dicts.Payload), Int(r.cur.ident))
	if err != nil {
		return Value{}, err
	}
	if ok {
		r.heap.SetInternal(uint32(self.Payload), uint32(d.Payload))
		return d, nil
	}
	if d, err = r.localNewDict(self, dicts); err != nil {
		return Value{}, err
	}
	cls := r.classOf(self)
	if r.localInitIsObject(cls) {
		return d, nil
	}
	init, _ := r.localPrivate(self, pkLocalInit)
	parts := r.tupleItems(init)
	fn, _ := r.lookup(cls, "__init__")
	pos, err := r.newTuple(append([]Value{self}, r.tupleItems(parts[0])...))
	if err != nil {
		return Value{}, err
	}
	if _, err := r.callEx(fn, pos, parts[1]); err != nil {
		if _, derr := r.dictDelete(mem.Ref(dicts.Payload), Int(r.cur.ident)); derr != nil {
			return Value{}, derr
		}
		return Value{}, err
	}
	// __init__ may have let another thread run, which pointed self at its own dict.
	r.heap.SetInternal(uint32(self.Payload), uint32(d.Payload))
	return d, nil
}

// dropLocals forgets the dicts thread ident made, once it ended, and the collected instances.
func (r *Runtime) dropLocals(ident int64) {
	kept := r.threadLocals[:0]
	for _, w := range r.threadLocals {
		self := r.weakTarget(w)
		if self.Kind == model.KNone {
			r.disown(w)
			continue
		}
		kept = append(kept, w)
		dicts, ok := r.localPrivate(self, pkLocalDicts)
		if !ok {
			continue
		}
		// The storage the thread pointed self at last must not keep its dict alive.
		if d, ok, _ := r.dictGet(mem.Ref(dicts.Payload), Int(ident)); ok && r.heap.ObjInternal(uint32(self.Payload)) == uint32(d.Payload) {
			r.heap.SetInternal(uint32(self.Payload), 0)
		}
		r.dictDelete(mem.Ref(dicts.Payload), Int(ident))
	}
	clear(r.threadLocals[len(kept):])
	r.threadLocals = kept
}

func lazyInit99() {
	readOnly := func(r *Runtime, self Value, name string) error {
		return raise("AttributeError", "'%s' object attribute '%s' is read-only", r.tpName(r.classOf(self)), name)
	}
	nameArg := func(r *Runtime, v Value) (string, error) {
		if s := r.unwrap(v); s.Kind == value.KindString {
			return r.m.ReadString(mem.Ref(s.Payload)), nil
		}
		return "", raise("TypeError", "attribute name must be string, not '%s'", r.typeName(v))
	}
	localMembers = []member{
		{"__new__", methodKw("__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			return r.localNew(args, kwn, kwv)
		})},
		{"__getattribute__", methodFn("__getattribute__", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("__getattribute__", args, 2, 2); err != nil {
				return Value{}, err
			}
			name, err := nameArg(r, args[1])
			if err != nil {
				return Value{}, err
			}
			d, err := r.localDict(args[0])
			if err != nil || name == "__dict__" {
				return d, err
			}
			// The type itself looks in the dict first; a subclass's data descriptors come first.
			if r.classOf(args[0]) == r.hostClasses["_thread._local"] {
				if v, ok := r.dictGetStr(mem.Ref(d.Payload), name); ok {
					return v, nil
				}
			}
			return r.getAttrPlain(args[0], name)
		})},
		{"__setattr__", methodFn("__setattr__", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("__setattr__", args, 3, 3); err != nil {
				return Value{}, err
			}
			name, err := nameArg(r, args[1])
			if err != nil {
				return Value{}, err
			}
			if _, err := r.localDict(args[0]); err != nil {
				return Value{}, err
			}
			if name == "__dict__" {
				return Value{}, readOnly(r, args[0], name)
			}
			return None, r.setAttrPlain(args[0], name, args[2])
		})},
		{"__delattr__", methodFn("__delattr__", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("__delattr__", args, 2, 2); err != nil {
				return Value{}, err
			}
			name, err := nameArg(r, args[1])
			if err != nil {
				return Value{}, err
			}
			if _, err := r.localDict(args[0]); err != nil {
				return Value{}, err
			}
			if name == "__dict__" {
				return Value{}, readOnly(r, args[0], name)
			}
			return None, r.delAttrPlain(args[0], name)
		})},
	}
}

func init() { lazyInits = append(lazyInits, lazyInit99) }
