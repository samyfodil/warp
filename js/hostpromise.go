package js

// Bind returns a fresh anonymous function of the given length that calls fn with state ahead of its
// own arguments (ECMAScript's BoundFunctionCreate; V8's Function::New with data). It is how a host
// function keeps per-call JS state: fn is made once (NewFunction never frees what it registers, and a
// Go closure's captured Values are roots), and each use binds the state, which lives with the bound
// function and is collected with it.
func (r *Runtime) Bind(fn Value, length int, state ...Value) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	f, err := r.raw(fn)
	if err != nil {
		return Value{}, err
	}
	if !f.IsFunction() {
		return Value{}, r.ThrowTypeError("Bind: %s is not a function", r.vm.ToString(f))
	}
	s, top, err := r.rawArgs(state)
	if err != nil {
		return Value{}, err
	}
	defer r.popRaw(top)
	return r.alloc(func() (Value, error) { return r.wrapErr(r.vm.BindHost(f, length, s)) })
}

// NewPendingPromise returns a pending promise, settled with ResolvePromise or RejectPromise (V8's
// Promise::Resolver). Unlike NewPromise it needs no resolving functions, so Go can keep the promise
// itself where it keeps JS state (an object's private value).
func (r *Runtime) NewPendingPromise() (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) { return r.wrapErr(r.vm.NewPendingPromise()) })
}

// ResolvePromise resolves p with v as p's resolve function would (a thenable v is adopted); it does
// nothing to a settled p. Reactions run at the next job drain: when the outermost Go→JS call returns,
// or here when there is none.
func (r *Runtime) ResolvePromise(p, v Value) error { return r.settle(p, v, false) }

// RejectPromise rejects p with reason, unless p is already settled.
func (r *Runtime) RejectPromise(p, reason Value) error { return r.settle(p, reason, true) }

func (r *Runtime) settle(p, v Value, reject bool) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	pv, err := r.raw(p)
	if err != nil {
		return err
	}
	x, err := r.raw(v)
	if err != nil {
		return err
	}
	r.enter()
	lifted := r.enterJS()
	ok, err := r.vm.SettlePromise(pv, x, reject)
	r.leaveJS(lifted)
	p.keepAlive()
	v.keepAlive()
	if err = r.leave(err); err != nil {
		return err
	}
	if !ok {
		return r.ThrowTypeError("not a promise")
	}
	return nil
}

// PromiseThen is %Promise.prototype.then% on p (V8's Promise::Then), unaffected by a script that
// replaced Promise.prototype.then: the derived promise. onFulfilled and onRejected are functions or
// undefined.
func (r *Runtime) PromiseThen(p, onFulfilled, onRejected Value) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	pv, err := r.raw(p)
	if err != nil {
		return Value{}, err
	}
	f, err := r.raw(onFulfilled)
	if err != nil {
		return Value{}, err
	}
	rj, err := r.raw(onRejected)
	if err != nil {
		return Value{}, err
	}
	r.enter()
	lifted := r.enterJS()
	res, err := r.vm.PromiseThen(pv, f, rj)
	r.leaveJS(lifted)
	p.keepAlive()
	onFulfilled.keepAlive()
	onRejected.keepAlive()
	var out Value
	if err == nil {
		out, err = r.wrap(res)
	}
	if err = r.leave(err); err != nil {
		return Value{}, err
	}
	return out, nil
}

// React is WebIDL's "react to" p for a caller that discards the result: when p settles, onFulfilled
// or onRejected is called with args and then the settled value, and what it returns or throws goes
// nowhere. No function is made for the handlers' arguments and no promise for the result. p must be a
// promise; onFulfilled and onRejected are functions or undefined.
func (r *Runtime) React(p, onFulfilled, onRejected Value, args ...Value) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	pv, err := r.raw(p)
	if err != nil {
		return err
	}
	f, err := r.raw(onFulfilled)
	if err != nil {
		return err
	}
	rj, err := r.raw(onRejected)
	if err != nil {
		return err
	}
	s, top, err := r.rawArgs(args)
	if err != nil {
		return err
	}
	defer r.popRaw(top)
	r.maybeCollect()
	r.enter()
	lifted := r.enterJS()
	ok, err := r.vm.PromiseReact(pv, f, rj, s)
	r.leaveJS(lifted)
	p.keepAlive()
	onFulfilled.keepAlive()
	onRejected.keepAlive()
	if err = r.leave(err); err != nil {
		return err
	}
	if !ok {
		return r.ThrowTypeError("React: not a promise")
	}
	return nil
}

// ThenBound is React with a result (V8's Promise::Then with handlers made by Function::New with
// data): the promise the reaction settles with what onFulfilled or onRejected returns or throws, or
// as p settled when the handler for its outcome is undefined, which takes no call at all.
func (r *Runtime) ThenBound(p, onFulfilled, onRejected Value, args ...Value) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	pv, err := r.raw(p)
	if err != nil {
		return Value{}, err
	}
	f, err := r.raw(onFulfilled)
	if err != nil {
		return Value{}, err
	}
	rj, err := r.raw(onRejected)
	if err != nil {
		return Value{}, err
	}
	s, top, err := r.rawArgs(args)
	if err != nil {
		return Value{}, err
	}
	defer r.popRaw(top)
	r.maybeCollect()
	r.enter()
	lifted := r.enterJS()
	d, ok, err := r.vm.PromiseThenBound(pv, f, rj, s)
	r.leaveJS(lifted)
	p.keepAlive()
	onFulfilled.keepAlive()
	onRejected.keepAlive()
	var out Value
	if err == nil && ok {
		out, err = r.wrap(d)
	}
	if err = r.leave(err); err != nil {
		return Value{}, err
	}
	if !ok {
		return Value{}, r.ThrowTypeError("ThenBound: not a promise")
	}
	return out, nil
}

// MarkPromiseHandled sets p's [[PromiseIsHandled]]: its rejection is never reported as unhandled.
func (r *Runtime) MarkPromiseHandled(p Value) {
	if r.faultErr != nil {
		return
	}
	if pv, err := r.raw(p); err == nil {
		r.vm.MarkPromiseHandled(pv)
	}
}
