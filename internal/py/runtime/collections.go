package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Native classes (docs/56 §7.13): classes a Go module builds at import, over dict, tuple or object,
// whose methods are builtins that bind like functions.

// methodFn registers a builtin that binds as a method when a class holds it.
func methodFn(name string, fn func(r *Runtime, args []Value) (Value, error)) int {
	builtins = append(builtins, builtin{name: name, owner: ownerType, fn: fn})
	return len(builtins) - 1
}

func methodKw(name string, fn func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error)) int {
	id := methodFn(name, func(r *Runtime, args []Value) (Value, error) { return fn(r, args, nil, nil) })
	builtins[id].kw = fn
	return id
}

type member struct {
	name string
	id   int
}

// goClass builds a class over base whose namespace holds the given builtin methods.
func (r *Runtime) goClass(module, name string, base Value, members []member, extra ...moduleConst) (Value, error) {
	bases, err := r.newTuple([]Value{base})
	if err != nil {
		return Value{}, err
	}
	return r.goClassBases(module, name, bases, members, extra...)
}

// goClassBases is goClass over a tuple of bases.
func (r *Runtime) goClassBases(module, name string, bases Value, members []member, extra ...moduleConst) (Value, error) {
	ns, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	// A static type named without a dot has no __module__ in its dict; type.__module__ answers
	// builtins for it (nativeModules).
	if module != "builtins" {
		mod, err := r.newStr(module)
		if err != nil {
			return Value{}, err
		}
		if err := r.dictSetStr(mem.Ref(ns.Payload), "__module__", mod); err != nil {
			return Value{}, err
		}
	}
	for _, m := range members {
		if err := r.dictSetStr(mem.Ref(ns.Payload), m.name, Value{Kind: model.KBuiltin, Payload: uint64(m.id)}); err != nil {
			return Value{}, err
		}
	}
	for _, c := range extra {
		if err := r.dictSetStr(mem.Ref(ns.Payload), c.name, c.v); err != nil {
			return Value{}, err
		}
	}
	r.hold(bases)
	n, err := r.newStr(name)
	if err != nil {
		return Value{}, err
	}
	r.makingNative = true
	cls, err := r.makeClass(n, bases, ns)
	r.makingNative = false
	if err != nil {
		return Value{}, err
	}
	if err := r.markNative(cls); err != nil {
		return Value{}, err
	}
	if r.nativeModules == nil {
		r.nativeModules = map[Value]string{}
	}
	r.nativeModules[cls] = module
	for _, m := range members {
		if m.name == "__new__" {
			if r.newOwners == nil {
				r.newOwners = map[uint64]Value{}
			}
			r.forever(cls)
			r.newOwners[uint64(m.id)] = cls
		}
	}
	if mutableNatives[module+"."+name] || module == "ast" || r.isSubclass(cls, typeValue(typeIDs["BaseException"])) {
		return cls, nil
	}
	return cls, r.markImmutable(cls)
}

// mutableNatives are the native classes CPython makes without Py_TPFLAGS_IMMUTABLETYPE; its
// exception classes, struct sequences and _ast node classes are mutable too.
var mutableNatives = map[string]bool{
	"_abc._abc_data": true, "_json.Encoder": true, "_json.Scanner": true, "_lsprof.profiler_entry": true,
	"_lsprof.profiler_subentry": true, "_random.Random": true, "posix.DirEntry": true, "posix.ScandirIterator": true,
	"select.epoll": true, "select.poll": true, "select.kqueue": true, "select.kevent": true, "zlib.Compress": true,
	"zlib.Decompress": true,
}

// pkImmutable marks a native class whose attributes cannot be set (Py_TPFLAGS_IMMUTABLETYPE).
const pkImmutable = "\x00PyImmutable"

func (r *Runtime) markImmutable(cls Value) error {
	k, err := r.internKey(pkImmutable)
	if err != nil {
		return err
	}
	return r.heap.AppendProp(uint32(cls.Payload), k, Bool(true), value.PropPrivate)
}

// immutableClass is the error setting or deleting an attribute of an immutable native class gives.
func (r *Runtime) immutableClass(cls Value, name string) error {
	if _, _, ok := r.privateEntry(mem.Ref(cls.Payload), pkImmutable); !ok {
		return nil
	}
	return raise("TypeError", "cannot set '%s' attribute of immutable type '%s'", name, r.tpName(cls))
}

// pkNative marks a native class (goClass's, a struct sequence): a type CPython defines in C,
// whose tp_name carries its module.
const pkNative = "\x00PyNative"

func (r *Runtime) markNative(cls Value) error {
	k, err := r.internKey(pkNative)
	if err != nil {
		return err
	}
	return r.heap.AppendProp(uint32(cls.Payload), k, Bool(true), value.PropPrivate)
}

// tpName is the name CPython's messages give an instance's type: module.name for a native class
// outside builtins, else the class's name.
func (r *Runtime) tpName(c Value) string {
	name := r.className(c)
	if c.Kind != model.KClass {
		return name
	}
	if _, _, ok := r.privateEntry(mem.Ref(c.Payload), pkNative); !ok {
		return name
	}
	if m, ok := r.dictGetStr(r.clsDict(mem.Ref(c.Payload)), "__module__"); ok && m.Kind == value.KindString {
		if mod := r.m.ReadString(mem.Ref(m.Payload)); mod != "builtins" {
			return mod + "." + name
		}
	}
	return name
}

// adopt makes the container dst hold what src of the same kind holds, taking src's storage, which
// src, a temporary, gives up; what dst held is let go.
func (r *Runtime) adopt(dst, src Value) {
	switch dst.Kind {
	case model.KList, model.KDict, model.KSet, model.KFrozenSet:
		old := r.heap.ObjInternal(uint32(dst.Payload))
		r.heap.SetInternal(uint32(dst.Payload), r.heap.ObjInternal(uint32(src.Payload)))
		r.heap.SetInternal(uint32(src.Payload), 0)
		if old != 0 {
			r.releaseCell(mem.Ref(old))
			r.leftBehind(mem.Ref(old))
		}
	default:
		copy(r.m.Body(mem.Ref(dst.Payload))[:16], r.m.Body(mem.Ref(src.Payload))[:16])
	}
}

func (r *Runtime) attr(obj Value, name string) Value {
	v, err := r.getAttr(obj, name)
	if err != nil {
		return None
	}
	return v
}
