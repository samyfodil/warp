package goutil

import "github.com/samyfodil/warp/js"

// asyncBrand marks a host function that stands in for one of node's async functions.
var asyncBrand = js.NewPrivate("AsyncFunction")

// AsyncFunction makes a host function shaped as a JS `async function name(...)`: not constructible,
// of prototype %AsyncFunction.prototype%, and an async function to IsAsyncFunction. fn returns the
// function's promise (Settle makes it).
func AsyncFunction(r *js.Runtime, name string, length int, fn js.Func) (js.Value, error) {
	f, err := r.NewMethod(name, length, fn)
	if err != nil {
		return js.Value{}, err
	}
	proto, err := r.Intrinsic("AsyncFunctionPrototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := f.SetPrototype(proto); err != nil {
		return js.Value{}, err
	}
	return f, f.SetPrivate(asyncBrand, r.Bool(true))
}

// IsAsyncFunction is V8's Value::IsAsyncFunction for node's layer: an async JS function, or a host
// function AsyncFunction made.
func IsAsyncFunction(r *js.Runtime, v js.Value) bool {
	if _, async := r.FunctionKind(v); async {
		return true
	}
	return v.IsFunction() && v.HasPrivate(asyncBrand)
}

// Thrown is the value err throws: an *js.Exception's.
func Thrown(err error) (js.Value, bool) {
	ex, ok := err.(*js.Exception)
	if !ok {
		return js.Value{}, false
	}
	return ex.Value(), true
}

// Settle is an async function's completion: its promise, resolved with v, or rejected with what err
// throws. An err that throws nothing (the runtime's own failure) is returned.
func Settle(r *js.Runtime, v js.Value, err error) (js.Value, error) {
	p, perr := r.NewPendingPromise()
	if perr != nil {
		return js.Value{}, perr
	}
	if err != nil {
		x, ok := Thrown(err)
		if !ok {
			return js.Value{}, err
		}
		return p, r.RejectPromise(p, x)
	}
	return p, r.ResolvePromise(p, v)
}

// Await is `await v` in an async function of host code: onFulfilled or onRejected, the function's
// continuation, runs in the job that settles v, a promise, or a promise of any other v. (A promise
// is awaited as it is; await would read its constructor first.)
func Await(r *js.Runtime, v js.Value, onFulfilled, onRejected func(js.Value) error) error {
	p := v
	if !v.IsPromise() {
		var err error
		if p, err = r.NewPendingPromise(); err != nil {
			return err
		}
		if err := r.ResolvePromise(p, v); err != nil {
			return err
		}
	}
	f, err := r.NewMethod("", 1, func(c js.FunctionCall) (js.Value, error) { return js.Value{}, onFulfilled(c.Argument(0)) })
	if err != nil {
		return err
	}
	rj, err := r.NewMethod("", 1, func(c js.FunctionCall) (js.Value, error) { return js.Value{}, onRejected(c.Argument(0)) })
	if err != nil {
		return err
	}
	_, err = r.PromiseThen(p, f, rj)
	return err
}
