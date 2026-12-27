package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// _abc is Modules/_abc.c, the ABCMeta machinery abc.py builds on: each ABC's _abc_impl holds its
// registry, cache and negative cache, sets of weak references that drop out as their classes go,
// and the negative cache's version against the interpreter's invalidation counter (abcInvalidation).
// __abc_tpflags__ and register() set a class's Py_TPFLAGS_SEQUENCE or Py_TPFLAGS_MAPPING, which
// match statements read (pkCollection).

// The _abc_data fields, private entries of the instance.
const (
	pkAbcRegistry   = "\x00PyAbcRegistry"
	pkAbcCache      = "\x00PyAbcCache"
	pkAbcNegCache   = "\x00PyAbcNegCache"
	pkAbcNegVersion = "\x00PyAbcNegVersion"
)

// pkCollection is a class's Py_TPFLAGS_SEQUENCE or Py_TPFLAGS_MAPPING set by _abc, which typeFlags
// takes over what the class inherits.
const pkCollection = "\x00PyCollection"

const collectionFlags = tpSequence | tpMapping

var abcDestroy int

// abcDataClass is _abc._abc_data, made at first use.
func (r *Runtime) abcDataClass() (Value, error) {
	if r.abcData.Kind == 0 {
		doc, err := r.newStr("Internal state held by ABC machinery.")
		if err != nil {
			return Value{}, err
		}
		c, err := r.goClass("_abc", "_abc_data", typeValue(tyObject), nil, moduleConst{"__doc__", doc})
		if err != nil {
			return Value{}, err
		}
		r.forever(c)
		r.abcData = c
	}
	return r.abcData, nil
}

// abcImpl is _get_impl: self's _abc_impl, which must be an _abc_data.
func (r *Runtime) abcImpl(self Value) (Value, error) {
	impl, err := r.getAttr(self, "_abc_impl")
	if err != nil {
		return Value{}, err
	}
	c, err := r.abcDataClass()
	if err != nil {
		return Value{}, err
	}
	if r.classOf(impl) != c {
		return Value{}, raise("TypeError", "_abc_impl is set to a wrong type")
	}
	return impl, nil
}

func (r *Runtime) abcField(impl Value, key string) Value {
	if cell, off, ok := r.privateEntry(mem.Ref(impl.Payload), key); ok {
		return r.heap.EntryRaw(cell, off)
	}
	return None
}

// abcInWeakSet is _in_weak_set: whether the set under key holds a weak reference to obj; an object
// that takes none is in no set.
func (r *Runtime) abcInWeakSet(impl Value, key string, obj Value) (bool, error) {
	set := r.abcField(impl, key)
	if set.Kind != model.KSet || r.setUsed(mem.Ref(set.Payload)) == 0 {
		return false, nil
	}
	if !r.weakable(obj) {
		return false, nil
	}
	ref, err := r.newWeakRef([]Value{obj})
	if err != nil {
		return false, err
	}
	r.hold(ref)
	return r.contains(ref, set)
}

// abcAddToWeakSet is _add_to_weak_set: a weak reference to obj in the set under key, made at first
// use, whose callback takes it out of the set (through a weak reference to the set) when obj goes.
func (r *Runtime) abcAddToWeakSet(impl Value, key string, obj Value) error {
	set := r.abcField(impl, key)
	if set.Kind != model.KSet {
		var err error
		if set, err = r.newSet(); err != nil {
			return err
		}
		r.hold(set)
		if err := r.privateSet(impl, key, set); err != nil {
			return err
		}
	}
	wr, err := r.newWeakRef([]Value{set})
	if err != nil {
		return err
	}
	r.hold(wr)
	cb, err := r.newMethod(model.KMeth, Value{Kind: model.KBuiltin, Payload: uint64(abcDestroy)}, wr)
	if err != nil {
		return err
	}
	r.hold(cb)
	ref, err := r.newWeakRef([]Value{obj, cb})
	if err != nil {
		return err
	}
	r.hold(ref)
	return r.setAdd(mem.Ref(set.Payload), ref)
}

// abcClear empties the set under key, if there is one.
func (r *Runtime) abcClear(impl Value, key string) error {
	if set := r.abcField(impl, key); set.Kind == model.KSet {
		return r.setClear(mem.Ref(set.Payload))
	}
	return nil
}

// isAbstract is _PyObject_IsAbstract: a true __isabstractmethod__.
func (r *Runtime) isAbstract(v Value) (bool, error) {
	a, err := r.getAttr(v, "__isabstractmethod__")
	if err != nil {
		if r.errIs(err, "AttributeError") {
			return false, nil
		}
		return false, err
	}
	return r.truth(a)
}

// abcComputeAbstracts is compute_abstract_methods: self.__abstractmethods__, the names abstract in
// its namespace and those its bases list that stay abstract in it.
func (r *Runtime) abcComputeAbstracts(self Value) error {
	abstracts, err := r.newSet()
	if err != nil {
		return err
	}
	r.hold(abstracts)
	ns, err := r.getAttr(self, "__dict__")
	if err != nil {
		return err
	}
	keys, err := r.callMethod(ns, "keys")
	if err != nil {
		return err
	}
	ks, err := r.items(keys)
	if err != nil {
		return err
	}
	for _, k := range ks {
		v, err := r.getItem(ns, k)
		if err != nil {
			return err
		}
		if ok, err := r.isAbstract(v); err != nil {
			return err
		} else if ok {
			if err := r.setAdd(mem.Ref(abstracts.Payload), k); err != nil {
				return err
			}
		}
	}
	bases, err := r.getAttr(self, "__bases__")
	if err != nil {
		return err
	}
	if bases.Kind != model.KTuple {
		return raise("TypeError", "__bases__ is not tuple")
	}
	// A base's __abstractmethods__ can run Python that gives self other bases and collects these.
	r.hold(bases)
	for _, b := range r.tupleItems(bases) {
		inherited, err := r.getAttr(b, "__abstractmethods__")
		if err != nil {
			if r.errIs(err, "AttributeError") {
				continue
			}
			return err
		}
		names, err := r.items(inherited)
		if err != nil {
			return err
		}
		for _, k := range names {
			name, ok := r.strValue(k)
			if !ok {
				return raise("TypeError", "attribute name must be string, not '%s'", r.typeName(k))
			}
			v, err := r.getAttr(self, name)
			if err != nil {
				if r.errIs(err, "AttributeError") {
					continue
				}
				return err
			}
			if ok, err := r.isAbstract(v); err != nil {
				return err
			} else if ok {
				if err := r.setAdd(mem.Ref(abstracts.Payload), k); err != nil {
					return err
				}
			}
		}
	}
	frozen, err := r.call(typeValue(tyFrozenset), []Value{abstracts})
	if err != nil {
		return err
	}
	return r.setAttr(self, "__abstractmethods__", frozen)
}

// setCollectionFlag is set_collection_flag_recursive: child and its subclasses take flag, but an
// immutable type and those that have it already.
func (r *Runtime) setCollectionFlag(child Value, flag uint64) error {
	if child.Kind != model.KClass || r.typeFlags(child)&tpImmutable != 0 || r.typeFlags(child)&collectionFlags == flag {
		return nil
	}
	if err := r.setFnProp(child, pkCollection, rawInt(int64(flag))); err != nil {
		return err
	}
	for _, w := range r.subclasses[child] {
		if c := r.weakTarget(w); c.Kind != model.KNone {
			if err := r.setCollectionFlag(c, flag); err != nil {
				return err
			}
		}
	}
	return nil
}

func lazyInit1() {
	abcDestroy = methodFn("_destroy", func(r *Runtime, args []Value) (Value, error) {
		// The weak reference to the set, then the dead weak reference to take out of it.
		if set := r.weakTarget(args[0]); set.Kind == model.KSet {
			if _, err := r.setDiscard(mem.Ref(set.Payload), args[1]); err != nil {
				return Value{}, err
			}
		}
		return None, nil
	})
	modFn("_abc", "get_cache_token", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("get_cache_token", args, 0, 0); err != nil {
			return Value{}, err
		}
		return Int(r.abcInvalidation), nil
	})
	modFn("_abc", "_abc_init", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_abc_init", args, 1, 1); err != nil {
			return Value{}, err
		}
		self := args[0]
		if err := r.abcComputeAbstracts(self); err != nil {
			return Value{}, err
		}
		c, err := r.abcDataClass()
		if err != nil {
			return Value{}, err
		}
		data, err := r.call(c, nil)
		if err != nil {
			return Value{}, err
		}
		r.hold(data)
		if err := r.privateSet(data, pkAbcNegVersion, Int(r.abcInvalidation)); err != nil {
			return Value{}, err
		}
		if err := r.setAttr(self, "_abc_impl", data); err != nil {
			return Value{}, err
		}
		if self.Kind != model.KClass {
			return None, nil
		}
		d := r.clsDict(mem.Ref(self.Payload))
		flags, ok := r.dictGetStr(d, "__abc_tpflags__")
		if !ok {
			return None, nil
		}
		if flags.Kind == model.KInt {
			v := uint64(int64(flags.Payload))
			if v&collectionFlags == collectionFlags {
				return Value{}, raise("TypeError", "__abc_tpflags__ cannot be both Py_TPFLAGS_SEQUENCE and Py_TPFLAGS_MAPPING")
			}
			if v&collectionFlags != 0 {
				if err := r.setFnProp(self, pkCollection, rawInt(int64(r.typeFlags(self)&collectionFlags|v&collectionFlags))); err != nil {
					return Value{}, err
				}
			}
		}
		key, err := r.newStr("__abc_tpflags__")
		if err != nil {
			return Value{}, err
		}
		if _, err := r.dictDelete(d, key); err != nil {
			return Value{}, err
		}
		return None, nil
	})
	modFn("_abc", "_abc_register", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_abc_register", args, 2, 2); err != nil {
			return Value{}, err
		}
		self, sub := args[0], args[1]
		if !isClass(sub) {
			return Value{}, raise("TypeError", "Can only register classes")
		}
		if ok, err := r.issubclass(sub, self); err != nil {
			return Value{}, err
		} else if ok {
			// Already a subclass.
			return sub, nil
		}
		// After "already a subclass", so X.register(X) is allowed, and a no-op.
		if ok, err := r.issubclass(self, sub); err != nil {
			return Value{}, err
		} else if ok {
			return Value{}, raise("RuntimeError", "Refusing to create an inheritance cycle")
		}
		impl, err := r.abcImpl(self)
		if err != nil {
			return Value{}, err
		}
		if err := r.abcAddToWeakSet(impl, pkAbcRegistry, sub); err != nil {
			return Value{}, err
		}
		r.abcInvalidation++
		if isClass(self) {
			if flag := r.typeFlags(self) & collectionFlags; flag != 0 {
				if err := r.setCollectionFlag(sub, flag); err != nil {
					return Value{}, err
				}
			}
		}
		return sub, nil
	})
	modFn("_abc", "_abc_instancecheck", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_abc_instancecheck", args, 2, 2); err != nil {
			return Value{}, err
		}
		self, inst := args[0], args[1]
		impl, err := r.abcImpl(self)
		if err != nil {
			return Value{}, err
		}
		sub, err := r.getAttr(inst, "__class__")
		if err != nil {
			return Value{}, err
		}
		r.hold(sub)
		if ok, err := r.abcInWeakSet(impl, pkAbcCache, sub); err != nil || ok {
			return Bool(ok), err
		}
		subtype := r.classOf(inst)
		if subtype == sub {
			if int64(r.abcField(impl, pkAbcNegVersion).Payload) == r.abcInvalidation {
				if ok, err := r.abcInWeakSet(impl, pkAbcNegCache, sub); err != nil || ok {
					return Bool(false), err
				}
			}
			return r.callMethod(self, "__subclasscheck__", sub)
		}
		res, err := r.callMethod(self, "__subclasscheck__", sub)
		if err != nil {
			return Value{}, err
		}
		if t, err := r.truth(res); err != nil || t {
			return res, err
		}
		return r.callMethod(self, "__subclasscheck__", subtype)
	})
	modFn("_abc", "_abc_subclasscheck", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_abc_subclasscheck", args, 2, 2); err != nil {
			return Value{}, err
		}
		self, sub := args[0], args[1]
		if !isClass(sub) {
			return Value{}, raise("TypeError", "issubclass() arg 1 must be a class")
		}
		impl, err := r.abcImpl(self)
		if err != nil {
			return Value{}, err
		}
		yes := func() (Value, error) { return Bool(true), r.abcAddToWeakSet(impl, pkAbcCache, sub) }
		// 1. The cache; 2. the negative cache, which a registration since invalidates.
		if ok, err := r.abcInWeakSet(impl, pkAbcCache, sub); err != nil || ok {
			return Bool(ok), err
		}
		if int64(r.abcField(impl, pkAbcNegVersion).Payload) < r.abcInvalidation {
			if err := r.abcClear(impl, pkAbcNegCache); err != nil {
				return Value{}, err
			}
			if err := r.privateSet(impl, pkAbcNegVersion, Int(r.abcInvalidation)); err != nil {
				return Value{}, err
			}
		} else if ok, err := r.abcInWeakSet(impl, pkAbcNegCache, sub); err != nil || ok {
			return Bool(false), err
		}
		// 3. The subclass hook.
		ok, err := r.callMethod(self, "__subclasshook__", sub)
		if err != nil {
			return Value{}, err
		}
		switch ok {
		case Bool(true):
			return yes()
		case Bool(false):
			return Bool(false), r.abcAddToWeakSet(impl, pkAbcNegCache, sub)
		}
		if ok.Kind != model.KNotImplemented {
			return Value{}, raise("AssertionError", "__subclasshook__ must return either False, True, or NotImplemented")
		}
		// 4. A direct subclass.
		for _, c := range r.linearization(sub) {
			if c == self {
				return yes()
			}
		}
		// 5. A subclass of a registered class.
		if reg := r.abcField(impl, pkAbcRegistry); reg.Kind == model.KSet {
			for _, w := range r.setEntries(mem.Ref(reg.Payload)) {
				rc := r.weakTarget(w.key)
				if rc.Kind == model.KNone {
					continue
				}
				if ok, err := r.issubclass(sub, rc); err != nil {
					return Value{}, err
				} else if ok {
					return yes()
				}
			}
		}
		// 6. A subclass of a subclass.
		subs, err := r.callMethod(self, "__subclasses__")
		if err != nil {
			return Value{}, err
		}
		scs, err := r.items(subs)
		if err != nil {
			return Value{}, err
		}
		for _, sc := range scs {
			if ok, err := r.issubclass(sub, sc); err != nil {
				return Value{}, err
			} else if ok {
				return yes()
			}
		}
		return Bool(false), r.abcAddToWeakSet(impl, pkAbcNegCache, sub)
	})
	modFn("_abc", "_get_dump", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_get_dump", args, 1, 1); err != nil {
			return Value{}, err
		}
		impl, err := r.abcImpl(args[0])
		if err != nil {
			return Value{}, err
		}
		out := make([]Value, 0, 4)
		for _, k := range []string{pkAbcRegistry, pkAbcCache, pkAbcNegCache} {
			s, err := r.newSet()
			if err != nil {
				return Value{}, err
			}
			r.hold(s)
			if src := r.abcField(impl, k); src.Kind == model.KSet {
				for _, e := range r.setEntries(mem.Ref(src.Payload)) {
					if err := r.setAdd(mem.Ref(s.Payload), e.key); err != nil {
						return Value{}, err
					}
				}
			}
			out = append(out, s)
		}
		out = append(out, r.abcField(impl, pkAbcNegVersion))
		return r.newTuple(out)
	})
	modFn("_abc", "_reset_registry", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_reset_registry", args, 1, 1); err != nil {
			return Value{}, err
		}
		impl, err := r.abcImpl(args[0])
		if err != nil {
			return Value{}, err
		}
		return None, r.abcClear(impl, pkAbcRegistry)
	})
	modFn("_abc", "_reset_caches", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_reset_caches", args, 1, 1); err != nil {
			return Value{}, err
		}
		impl, err := r.abcImpl(args[0])
		if err != nil {
			return Value{}, err
		}
		if err := r.abcClear(impl, pkAbcCache); err != nil {
			return Value{}, err
		}
		return None, r.abcClear(impl, pkAbcNegCache)
	})
	spec("_abc").consts = func(r *Runtime) ([]moduleConst, error) {
		doc, err := r.newStr("Module contains faster C implementation of abc.ABCMeta")
		if err != nil {
			return nil, err
		}
		return []moduleConst{{"__doc__", doc}}, nil
	}
}

func init() { lazyInits = append(lazyInits, lazyInit1) }
