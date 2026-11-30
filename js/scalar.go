package js

import "github.com/samyfodil/warp/internal/value"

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
