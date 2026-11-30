package js

// A FunctionTemplate makes functions that share one Go function and each carry their own data, as
// V8's Function::New(context, callback, data) makes them: every call gets its function's data as
// FunctionCall.Data. A function costs an object, not a host-table entry or a Go closure, and its
// data lives on it in the arena, so functions Go makes per call (listeners, callbacks) pin nothing
// and the cycles they close (an emitter, its listener and the emitter in the listener's data) are
// the collector's to break. fn keeps per-function state in the data, never in Go.
type FunctionTemplate struct {
	r     *Runtime
	proto Value
}

// NewFunctionTemplate makes the template for functions named name, of length length, that `new`
// refuses, calling fn as scoped host functions (NewScopedFunction).
func (r *Runtime) NewFunctionTemplate(name string, length int, fn Func) (*FunctionTemplate, error) {
	proto, err := r.NewScopedMethod(name, length, func(c FunctionCall) (Value, error) {
		c.Data = r.scoped(r.vm.HostData())
		return fn(c)
	})
	if err != nil {
		return nil, err
	}
	return &FunctionTemplate{r: r, proto: proto.Keep()}, nil
}

// New makes a function of t carrying data, an object.
func (t *FunctionTemplate) New(data Value) (Value, error) {
	r := t.r
	d, err := r.raw(data)
	if err != nil {
		return Value{}, err
	}
	p, err := r.raw(t.proto)
	if err != nil {
		return Value{}, err
	}
	return r.alloc(func() (Value, error) { return r.wrapErr(r.vm.NewHostInstance(p, d)) })
}
