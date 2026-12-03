package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// superMethod is OpPySuperMethod: super().name for a method call, from super (R[B], the builtin super
// unless the name is rebound), the running code's first argument and its __class__ cell, as OpPySuper
// and then OpPyLoadMethod do. Entry e answers an instance's plain function with no super object made,
// as CPython's LOAD_SUPER_ATTR_METHOD does.
func (r *Runtime) superMethod(s *icSites, e int, super, self, cls Value, name string) (Value, Value, error) {
	builtin := super == typeValue(tySuper)
	s, e = r.megaRoute(s, e, self)
	if builtin && e >= 0 && r.superHit(s, e, self, cls) {
		return r.icValue(s, e), self, nil
	}
	var sup Value
	var err error
	if builtin {
		switch {
		case cls == None:
			return Value{}, Value{}, raise("RuntimeError", "super(): __class__ cell not found")
		case !isClass(cls):
			return Value{}, Value{}, raise("RuntimeError", "super(): __class__ is not a type (%s)", r.typeName(cls))
		case !r.isSubclass(r.classOf(self), cls) && !(isClass(self) && r.isSubclass(self, cls)):
			return Value{}, Value{}, raise("TypeError", "super(type, obj): obj must be an instance or subtype of type")
		}
		sup, err = r.newMethod(model.KSuper, cls, self)
	} else {
		sup, err = r.call(super, nil)
	}
	if err != nil {
		return Value{}, Value{}, err
	}
	fn, me, err := r.loadMethod(sup, name)
	if err == nil && builtin && e >= 0 {
		r.fillSuper(s, e, self, cls, name, fn, me)
	}
	return fn, me, err
}

// superHit reports whether entry e is a PyICSuperMethod for self's class at its version and cls.
func (r *Runtime) superHit(s *icSites, e int, self, cls Value) bool {
	if r.icWord(s, e, value.PyICKindOff)&value.PyICKindMask != value.PyICSuperMethod || self.Kind != model.KObj ||
		cls.Kind != model.KClass || uint32(cls.Payload) != r.icWord(s, e, value.PyICAuxOff) {
		return false
	}
	c := r.instClass(mem.Ref(self.Payload))
	return c.Kind == model.KClass && uint32(c.Payload) == r.icWord(s, e, value.PyICOwnerOff) &&
		r.typeVersion(mem.Ref(c.Payload)) == r.icWord(s, e, value.PyICVersionOff)
}

// fillSuper records super().name's plain function or builtin method fn, bound to self, for an
// instance self, whose class's version tag covers the dicts of its MRO that the lookup read.
func (r *Runtime) fillSuper(s *icSites, e int, self, cls Value, name string, fn, me Value) {
	method := fn.Kind == value.KindFunction || fn.Kind == model.KBuiltin && isMethod(fn)
	if self.Kind != model.KObj || cls.Kind != model.KClass || !method || me != self ||
		name == "__new__" || name == "__class__" || !r.icTakesFills(s, e) {
		return
	}
	owner := r.instClass(mem.Ref(self.Payload))
	if owner.Kind != model.KClass {
		return
	}
	if v := r.assignVersion(owner); v != 0 {
		r.icSet(s, e, value.PyICSuperMethod, v, uint32(owner.Payload), tySuper, 0, uint32(cls.Payload), fn)
	}
}
