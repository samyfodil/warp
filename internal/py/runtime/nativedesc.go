package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// A native class's getset and member descriptors are docs/56 §7.67: CPython's getset_descriptor and
// member_descriptor of a type a C module defines (_io's closed, _csv.Dialect's delimiter). Both are
// data descriptors whose getter is a builtin taking the instance. Assigning a getset without a
// setter fails as "attribute 'x' of 'T' objects is not writable", a read-only member as "readonly
// attribute". The record holds the name, the owner class and the getter; descSetF the setter.

// descSetF is the field of a native getset's or member's record holding its setter (None for none).
const descSetF = descNameF

// nativeAttr describes one: a member_descriptor (a C struct field) or a getset, with builtin getter
// and setter ids (set -1 for read-only).
type nativeAttr struct {
	name     string
	member   bool
	get, set int
}

// addNativeAttrs puts cls's native descriptors in its dict: the members, then the getsets, each in
// the order given, as type_ready adds tp_members and tp_getset.
func (r *Runtime) addNativeAttrs(cls Value, attrs []nativeAttr) error {
	ordered := make([]nativeAttr, 0, len(attrs))
	for _, member := range []bool{true, false} {
		for _, a := range attrs {
			if a.member == member {
				ordered = append(ordered, a)
			}
		}
	}
	for _, a := range ordered {
		name, err := r.newStr(a.name)
		if err != nil {
			return err
		}
		r.hold(name)
		kind := descNativeGetSet
		if a.member {
			kind = descNativeMember
		}
		d, err := r.newDesc(kind, name, cls, Value{Kind: model.KBuiltin, Payload: uint64(a.get)})
		if err != nil {
			return err
		}
		if a.set >= 0 {
			r.setField(mem.Ref(d.Payload), descSetF, Value{Kind: model.KBuiltin, Payload: uint64(a.set)})
		}
		if err := r.dictSetStr(r.clsDict(mem.Ref(cls.Payload)), a.name, d); err != nil {
			return err
		}
	}
	return nil
}

func (r *Runtime) isNativeAttr(v Value) bool {
	if v.Kind != model.KDesc {
		return false
	}
	k := r.descKind(v)
	return k == descNativeGetSet || k == descNativeMember
}

func (r *Runtime) nativeAttrName(d Value) string {
	return r.m.ReadString(mem.Ref(r.descFn(d, 0).Payload))
}

// nativeAttrCheck is the descriptor's check that obj is an instance of its class.
func (r *Runtime) nativeAttrCheck(d, obj Value) error {
	owner := r.descFn(d, 1)
	if ok, err := r.isinstance(obj, owner); err != nil || ok {
		return err
	}
	return raise("TypeError", "descriptor '%s' for '%s' objects doesn't apply to a '%s' object", r.nativeAttrName(d), r.tpName(owner), r.typeName(obj))
}

func (r *Runtime) nativeAttrGet(d, obj Value) (Value, error) {
	if err := r.nativeAttrCheck(d, obj); err != nil {
		return Value{}, err
	}
	return r.call(r.descFn(d, 2), []Value{obj})
}

// nativeAttrSet assigns (or, del true, deletes) the attribute.
func (r *Runtime) nativeAttrSet(d, obj, v Value, del bool) error {
	if err := r.nativeAttrCheck(d, obj); err != nil {
		return err
	}
	set := r.field(mem.Ref(d.Payload), descSetF)
	if set.Kind == model.KNone {
		if r.descKind(d) == descNativeMember {
			return raise("AttributeError", "readonly attribute")
		}
		return raise("AttributeError", "attribute '%s' of '%s' objects is not writable", r.nativeAttrName(d), r.tpName(r.descFn(d, 1)))
	}
	if del {
		if r.descKind(d) == descNativeMember && !nullableSetters[int(set.Payload)] {
			return raise("TypeError", "can't delete numeric/char attribute")
		}
		if !nullableSetters[int(set.Payload)] {
			return raise("AttributeError", "cannot delete attribute")
		}
		_, err := r.call(set, []Value{obj, {}})
		return err
	}
	_, err := r.call(set, []Value{obj, v})
	return err
}

// nativeAttrAttr answers the descriptor's own attributes.
func (r *Runtime) nativeAttrAttr(d Value, name string) (Value, bool, error) {
	switch name {
	case "__name__":
		return r.descFn(d, 0), true, nil
	case "__qualname__":
		v, err := r.newStr(r.className(r.descFn(d, 1)) + "." + r.nativeAttrName(d))
		return v, true, err
	case "__objclass__":
		return r.descFn(d, 1), true, nil
	case "__doc__":
		return r.field(mem.Ref(d.Payload), descDocF), true, nil
	}
	return Value{}, false, nil
}

// markFinal makes a native class one CPython does not let a class derive from (no
// Py_TPFLAGS_BASETYPE); tpName is the name its error gives.
func (r *Runtime) markFinal(cls Value, tpName string) {
	if r.finalClasses == nil {
		r.finalClasses = map[Value]string{}
	}
	r.finalClasses[cls] = tpName
}

// markNoNew makes a native class one without a tp_new: calling it raises "cannot create".
func (r *Runtime) markNoNew(cls Value) {
	if r.noNewClasses == nil {
		r.noNewClasses = map[Value]bool{}
	}
	r.noNewClasses[cls] = true
	r.forgetCtors()
}

// noNew reports whether class cls cannot be made: the first class of its MRO that defines __new__
// or is one without a tp_new decides, and a builtin type has a tp_new.
func (r *Runtime) noNew(cls Value) bool {
	if len(r.noNewClasses) == 0 {
		return false
	}
	var buf [8]Value
	for _, c := range r.linearizationBuf(buf[:], cls) {
		if c.Kind != model.KClass {
			return false
		}
		if _, ok := r.dictGetStr(r.clsDict(mem.Ref(c.Payload)), "__new__"); ok {
			return false
		}
		if r.noNewClasses[c] {
			return true
		}
	}
	return false
}

// nullableSetters are the setters of T_OBJECT members (and of getsets that take a deletion): del
// passes them the zero Value, C's NULL.
var nullableSetters = map[int]bool{}
