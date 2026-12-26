package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// PyCapsule is the type of the C API objects modules export (unicodedata._ucnhash_CAPI,
// pyexpat.expat_CAPI). Their consumers here are Go code that calls the module directly, so a
// capsule carries only its name: field 0 of its record, None for NULL.

func lazyInit10() {
	ioDef("builtins.PyCapsule", "__repr__", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 1 {
			return Value{}, raise("TypeError", "expected 0 arguments, got %d", max(len(args)-1, 0))
		}
		st, k, ok := r.ioKind(args[0])
		if !ok || k != ioCapsule {
			return Value{}, raise("TypeError", "descriptor '__repr__' requires a 'PyCapsule' object but received a '%s'", r.typeName(args[0]))
		}
		name := "NULL"
		if n := r.ioField(st, 0); n.Kind != model.KNone {
			name = `"` + r.m.ReadString(mem.Ref(n.Payload)) + `"`
		}
		return r.newStr("<capsule object " + name + " at " + idHex(args[0]) + ">")
	})
}

// newCapsule is PyCapsule_New for a capsule called name.
func (r *Runtime) newCapsule(name string) (Value, error) {
	cls, ok := r.hostClasses["builtins.PyCapsule"]
	if !ok {
		var err error
		if cls, err = r.goClass("builtins", "PyCapsule", typeValue(tyObject), ioMembers["builtins.PyCapsule"]); err != nil {
			return Value{}, err
		}
		r.hold(cls)
		r.markFinal(cls, "PyCapsule")
		r.markNoNew(cls)
		if err := r.markNoDict(cls); err != nil {
			return Value{}, err
		}
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		r.forever(cls)
		r.hostClasses["builtins.PyCapsule"] = cls
	}
	n, err := r.newStr(name)
	if err != nil {
		return Value{}, err
	}
	return r.ioNew(cls, ioCapsule, n)
}

func init() { lazyInits = append(lazyInits, lazyInit10) }
