package js

import (
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/value"
)

// A ValueAccessor is the accessor property NewValueAccessor makes the functions of.
type ValueAccessor struct {
	// GetName and SetName are the getter's and the setter's names.
	GetName, SetName string
	// Value is what the getter answers until the setter replaces it.
	Value Value
	// Load, when set, makes the value lazy: a read answers Load's result, kept unless it is undefined
	// or null, until the setter replaces it (node's defineReplaceableLazyAttribute). Value is unused.
	Load Func
	// Plain makes the getter and setter plain functions, as function declarations are: constructors
	// with a prototype object (node's defineReplaceableLazyAttribute). Otherwise they are methods `new`
	// refuses, as an object literal's get() and set(value) are (node's exposeGetterAndSetter).
	Plain bool
}

// NewValueAccessor makes the getter, of length 0, and the setter, of length 1, of an accessor property
// whose value lives in an arena slot both close over. Both are native builtins: a read of the
// property answers the slot's value in machine code with no call, as V8 inlines such a getter, and a
// call of the setter from compiled code replaces it there.
func (r *Runtime) NewValueAccessor(a ValueAccessor) (get, set Value, err error) {
	if r.faultErr != nil {
		return Value{}, Value{}, r.faultErr
	}
	var load Value
	if a.Load != nil {
		if load, err = r.NewScopedFunction("", a.Load); err != nil {
			return Value{}, Value{}, err
		}
	}
	v, err := r.raw(a.Value)
	if err != nil {
		return Value{}, Value{}, err
	}
	get, err = r.alloc(func() (Value, error) {
		mark := r.vm.HostFuncCount()
		g, s, err := r.vm.NewSlotAccessor(v, r.own(load))
		if err == nil {
			err = r.nameAccessor(g, a.GetName, 0, a.Plain)
		}
		if err == nil {
			err = r.nameAccessor(s, a.SetName, 1, a.Plain)
		}
		if err == nil {
			if set, err = r.wrap(s); err == nil {
				return r.wrap(g)
			}
		}
		r.vm.TruncateHostFuncs(mark)
		return Value{}, r.convertErr(err)
	})
	if err != nil {
		return Value{}, Value{}, err
	}
	return get, set, nil
}

// nameAccessor names NewValueAccessor's function f and gives it its length, a plain function's
// prototype or, a method, no [[Construct]].
func (r *Runtime) nameAccessor(f value.Value, name string, length int, plain bool) error {
	var err error
	if plain {
		err = r.makeConstructor(f, name, false)
	} else {
		err = r.nameFunction(f, name)
		r.vm.MarkNonConstructor(f)
	}
	if err != nil || length == 0 {
		return err
	}
	k, err := r.str("length")
	if err != nil {
		return err
	}
	return r.vm.DefineOwnProperty(f, k, jsruntime.PropertyDescriptor{Value: value.Number(float64(length)), Configurable: true,
		HasValue: true, HasConfigurable: true})
}
