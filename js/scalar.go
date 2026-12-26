package js

import (
	"fmt"

	"github.com/samyfodil/warp/internal/value"
)

// Number is the Value of f. A number references no heap cell, so it is no pin and no local, and
// making one allocates nothing (ToValue boxes its argument in an interface).
func (r *Runtime) Number(f float64) Value {
	v, _ := r.wrap(value.Number(f))
	return v
}

// Bool is the Value of b, made as Number is.
func (r *Runtime) Bool(b bool) Value {
	v, _ := r.wrap(value.Bool(b))
	return v
}

// String is the Value of s, its bytes copied into the arena once and nothing allocated on the Go
// heap (ToValue boxes its argument in an interface). It returns ErrOutOfMemory on a full arena.
func (r *Runtime) String(s string) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	r.maybeCollect()
	return r.wrapErr(r.vm.AllocString(s))
}

// NewObjectWithPrototype returns a new plain object whose prototype is proto, without the host data
// NewHostObject gives it: Object.create(proto).
func (r *Runtime) NewObjectWithPrototype(proto Value) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	p, err := r.raw(proto)
	if err != nil {
		return Value{}, err
	}
	return r.alloc(func() (Value, error) { return r.op(func() (value.Value, error) { return r.vm.ObjectCreate(p) }) })
}

// NewObjectWith is V8's Object::New(isolate, prototype_or_null, names, values, length): an object
// of proto (an object or null; undefined, the zero Value, for %Object.prototype%) whose own
// properties are keys[i] = values[i], enumerable, configurable and writable, born with room for them
// all, as an object literal is; a key given twice holds its last value. keys and values are as long.
func (r *Runtime) NewObjectWith(proto Value, keys []PropKey, values []Value) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	if len(keys) != len(values) {
		return Value{}, &EngineError{fmt.Errorf("NewObjectWith: %d keys, %d values", len(keys), len(values))}
	}
	return r.alloc(func() (Value, error) {
		p, err := r.raw(proto)
		if err != nil {
			return Value{}, err
		}
		var kb, vb [8]value.Value
		ks, vs := kb[:0], vb[:0]
		for i, k := range keys {
			kr, err := r.raw(k.Value())
			if err != nil {
				return Value{}, err
			}
			vr, err := r.raw(values[i])
			if err != nil {
				return Value{}, err
			}
			ks, vs = append(ks, kr), append(vs, vr)
		}
		return r.op(func() (value.Value, error) { return r.vm.ObjectNewWith(p, ks, vs) })
	})
}
