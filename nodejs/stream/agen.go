package stream

import (
	"github.com/samyfodil/warp/js"
)

// asyncMachines runs async functions and async generators written in Go. A machine is a state
// object whose internal fields hold its variables: its kind says which Go code steps it, its phase
// where its pending await goes on. Every await is a reaction to a promise and every generator
// request queues as an async generator's does, so a machine takes the ticks of the function it
// stands for.
type asyncMachines struct {
	r                 *js.Runtime
	promise           js.Value // %Promise%
	symAsync, symSync js.Value
	genProto          js.Value
	stepOK, stepErr   js.Value
	afsOK, afsErr     js.Value // an async-from-sync iterator's value reactions
	kinds             []machineKind
}

// machineKind is the Go code of one kind of machine: step goes on after an await settles, resume
// runs a generator from its start or from a yield.
type machineKind struct {
	step   func(st js.Value, phase int, ok bool, v js.Value) error
	resume func(st js.Value, c completion) error
}

// A machine's fields; its own come after mFields.
const (
	mKind    = iota
	mPhase   // where the pending await goes on
	mPromise // an async function's promise; a generator's requests, kind, value, promise
	mHead    // the oldest request's index in mPromise
	mGen     // a generator's state
	mFields
)

// A generator's state.
const (
	genStart = iota
	genYield
	genRunning
	genAwaitReturn
	genDone
)

// A completion: how a request resumes a generator, or how a body ends.
const (
	compNormal = iota
	compThrow
	compReturn
)

type completion struct {
	kind int
	v    js.Value
}

func normal(v js.Value) completion   { return completion{compNormal, v} }
func throwing(v js.Value) completion { return completion{compThrow, v} }

// thrown is the completion of err: its exception as a throw, or a Go error that is not one.
func thrown(err error) (completion, error) {
	if ex, ok := err.(*js.Exception); ok {
		return throwing(ex.Value()), nil
	}
	return completion{}, err
}

// Phases below zero are the generator's own awaits.
const (
	phYield       = -1 - iota // yield's await of its operand
	phUnwrap                  // a return request's await of its value at a yield
	phAwaitReturn             // a return request's await of its value while the body is not running
)

type asyncMachinesKey struct{}

func machinesOf(r *js.Runtime) (*asyncMachines, error) {
	if a, ok := r.Data(asyncMachinesKey{}).(*asyncMachines); ok {
		return a, nil
	}
	var a *asyncMachines
	err := r.Unscoped(func() (err error) {
		a, err = newAsyncMachines(r)
		return err
	})
	if err != nil {
		return nil, err
	}
	r.SetData(asyncMachinesKey{}, a)
	return a, nil
}

func newAsyncMachines(r *js.Runtime) (*asyncMachines, error) {
	a := &asyncMachines{r: r}
	var err error
	if a.promise, err = primordial(r, "Promise"); err != nil {
		return nil, err
	}
	for _, s := range []struct {
		dst  *js.Value
		name string
	}{{&a.symAsync, "asyncIterator"}, {&a.symSync, "iterator"}} {
		sym, err := r.Symbol(s.name)
		if err != nil {
			return nil, err
		}
		*s.dst = sym.Keep()
	}
	for _, f := range []struct {
		dst *js.Value
		fn  func(c js.FunctionCall) error
	}{
		{&a.stepOK, func(c js.FunctionCall) error { return a.step(c.Argument(0), true, c.Argument(1)) }},
		{&a.stepErr, func(c js.FunctionCall) error { return a.step(c.Argument(0), false, c.Argument(1)) }},
		{&a.afsOK, a.afsFulfilled},
		{&a.afsErr, a.afsRejected},
	} {
		fn := f.fn
		v, err := r.NewScopedMethod("", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, fn(c)
		})
		if err != nil {
			return nil, err
		}
		*f.dst = v.Keep()
	}
	base, err := r.Intrinsic("AsyncIteratorPrototype")
	if err != nil {
		return nil, err
	}
	proto, err := r.NewObjectWithPrototype(base)
	if err != nil {
		return nil, err
	}
	for i, name := range []string{"next", "throw", "return"} {
		kind := i
		f, err := r.NewLentMethod(name, 1, func(c js.FunctionCall) (js.Value, error) {
			return a.request(c.This, completion{kind, c.Argument(0)})
		})
		if err != nil {
			return nil, err
		}
		if err := proto.DefineDataProperty(name, f, true, false, true); err != nil {
			return nil, err
		}
	}
	tag, err := r.Symbol("toStringTag")
	if err != nil {
		return nil, err
	}
	tagName, err := r.ToValue("AsyncGenerator")
	if err != nil {
		return nil, err
	}
	if err := proto.DefineDataProperty(tag, tagName, false, false, true); err != nil {
		return nil, err
	}
	a.genProto = proto.Keep()
	return a, nil
}

// register adds a kind of machine, returning its number.
func (a *asyncMachines) register(k machineKind) int {
	a.kinds = append(a.kinds, k)
	return len(a.kinds) - 1
}

func field0(st js.Value, i int) js.Value {
	x, _ := st.GetInternalField(i)
	return x
}

func intField(st js.Value, i int) int {
	f, _ := st.GetInternalFieldNumber(i)
	return int(f)
}

func (a *asyncMachines) machine(kind, fields int, proto js.Value) (js.Value, error) {
	var st js.Value
	var err error
	if proto.IsUndefined() {
		st, err = a.r.NewObject()
	} else {
		st, err = a.r.NewObjectWithPrototype(proto)
	}
	if err != nil {
		return js.Value{}, err
	}
	if err := st.SetInternalFieldCount(mFields + fields); err != nil {
		return js.Value{}, err
	}
	return st, st.SetInternalFieldNumber(mKind, float64(kind))
}

// async makes an async function's state, with the promise it returns.
func (a *asyncMachines) async(kind, fields int) (js.Value, error) {
	st, err := a.machine(kind, fields, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	p, err := a.r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	return st, st.SetInternalField(mPromise, p)
}

// end settles an async function's promise with its completion: a return value is resolved with,
// as return does, so a thenable is adopted.
func (a *asyncMachines) end(st js.Value, c completion) error {
	p := field0(st, mPromise)
	if c.kind == compThrow {
		return a.r.RejectPromise(p, c.v)
	}
	return a.r.ResolvePromise(p, c.v)
}

// endErr is end with what err threw.
func (a *asyncMachines) endErr(st js.Value, err error) error {
	c, err := thrown(err)
	if err != nil {
		return err
	}
	return a.end(st, c)
}

// generator makes an async generator object, suspended at its start.
func (a *asyncMachines) generator(kind, fields int) (js.Value, error) {
	g, err := a.machine(kind, fields, a.genProto)
	if err != nil {
		return js.Value{}, err
	}
	q, err := a.r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	if err := g.SetInternalField(mPromise, q); err != nil {
		return js.Value{}, err
	}
	g.SetInternalFieldNumber(mHead, 0)
	return g, g.SetInternalFieldNumber(mGen, genStart)
}

// promiseResolve is PromiseResolve(%Promise%, v).
func (a *asyncMachines) promiseResolve(v js.Value) (js.Value, error) {
	if _, _, ok, err := a.r.PromiseState(v); err != nil {
		return js.Value{}, err
	} else if ok {
		ctor, err := v.Get("constructor")
		if err != nil {
			return js.Value{}, err
		}
		if ctor.StrictEquals(a.promise) {
			return v, nil
		}
	}
	p, err := a.r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	return p, a.r.ResolvePromise(p, v)
}

// await suspends st on v, going on at phase when it settles. An await whose PromiseResolve throws
// throws where it is.
func (a *asyncMachines) await(st, v js.Value, phase int) error {
	if err := st.SetInternalFieldNumber(mPhase, float64(phase)); err != nil {
		return err
	}
	p, err := a.promiseResolve(v)
	if err != nil {
		c, err := thrown(err)
		if err != nil {
			return err
		}
		return a.step(st, false, c.v)
	}
	return a.r.React(p, a.stepOK, a.stepErr, st)
}

func (a *asyncMachines) step(st js.Value, ok bool, v js.Value) error {
	phase := intField(st, mPhase)
	switch phase {
	case phYield:
		if !ok {
			return a.resume(st, throwing(v))
		}
		return a.yieldAwaited(st, v)
	case phUnwrap:
		if !ok {
			return a.resume(st, throwing(v))
		}
		return a.resume(st, completion{compReturn, v})
	case phAwaitReturn:
		st.SetInternalFieldNumber(mGen, genDone)
		c := completion{compReturn, v}
		if !ok {
			c = throwing(v)
		}
		if err := a.completeStep(st, c, true); err != nil {
			return err
		}
		return a.drain(st)
	}
	return a.kinds[intField(st, mKind)].step(st, phase, ok, v)
}

func (a *asyncMachines) resume(g js.Value, c completion) error {
	g.SetInternalFieldNumber(mGen, genRunning)
	return a.kinds[intField(g, mKind)].resume(g, c)
}

// request is %AsyncGeneratorPrototype%'s next, throw and return.
func (a *asyncMachines) request(g js.Value, c completion) (js.Value, error) {
	r := a.r
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	if g.InternalFieldCount() < mFields || !field0(g, mPromise).IsArray() {
		return p, a.rejectWith(p, r.ThrowTypeError("next method called on incompatible receiver"))
	}
	state := intField(g, mGen)
	if c.kind == compThrow && state == genStart {
		g.SetInternalFieldNumber(mGen, genDone)
		state = genDone
	}
	if state == genDone && c.kind != compReturn {
		if c.kind == compThrow {
			return p, r.RejectPromise(p, c.v)
		}
		res, err := r.NewIterResult(js.Value{}, true)
		if err != nil {
			return js.Value{}, err
		}
		return p, r.ResolvePromise(p, res)
	}
	if err := field0(g, mPromise).Push(r.Number(float64(c.kind)), c.v, p); err != nil {
		return js.Value{}, err
	}
	switch {
	case c.kind == compReturn && (state == genStart || state == genDone):
		g.SetInternalFieldNumber(mGen, genAwaitReturn)
		err = a.awaitReturn(g)
	case state == genStart || state == genYield:
		err = a.resumeWith(g, c)
	}
	return p, err
}

// head is the oldest request.
func (a *asyncMachines) head(g js.Value) (completion, js.Value, bool) {
	q := field0(g, mPromise)
	h := intField(g, mHead)
	if n, _ := q.Length(); int64(h) >= n {
		return completion{}, js.Value{}, false
	}
	k, _ := q.GetIndex(int64(h))
	kind, _ := k.ToNumber()
	v, _ := q.GetIndex(int64(h + 1))
	p, _ := q.GetIndex(int64(h + 2))
	return completion{int(kind), v}, p, true
}

// completeStep is AsyncGeneratorCompleteStep: the oldest request settles with c.
func (a *asyncMachines) completeStep(g js.Value, c completion, done bool) error {
	r := a.r
	_, p, ok := a.head(g)
	if !ok {
		return nil
	}
	q := field0(g, mPromise)
	h := intField(g, mHead) + 3
	if n, _ := q.Length(); int64(h) >= n {
		if err := q.Set("length", r.Number(0)); err != nil {
			return err
		}
		h = 0
	}
	g.SetInternalFieldNumber(mHead, float64(h))
	if c.kind == compThrow {
		return r.RejectPromise(p, c.v)
	}
	res, err := r.NewIterResult(c.v, done)
	if err != nil {
		return err
	}
	return r.ResolvePromise(p, res)
}

// drain is AsyncGeneratorDrainQueue.
func (a *asyncMachines) drain(g js.Value) error {
	for {
		c, _, ok := a.head(g)
		if !ok {
			return nil
		}
		if c.kind == compReturn {
			g.SetInternalFieldNumber(mGen, genAwaitReturn)
			return a.awaitReturn(g)
		}
		if c.kind == compNormal {
			c.v = js.Value{}
		}
		if err := a.completeStep(g, c, true); err != nil {
			return err
		}
	}
}

// awaitReturn is AsyncGeneratorAwaitReturn.
func (a *asyncMachines) awaitReturn(g js.Value) error {
	c, _, _ := a.head(g)
	g.SetInternalFieldNumber(mPhase, phAwaitReturn)
	p, err := a.promiseResolve(c.v)
	if err != nil {
		c, err := thrown(err)
		if err != nil {
			return err
		}
		g.SetInternalFieldNumber(mGen, genDone)
		if err := a.completeStep(g, c, true); err != nil {
			return err
		}
		return a.drain(g)
	}
	return a.r.React(p, a.stepOK, a.stepErr, g)
}

// yield is `yield v`: v is awaited, then yielded.
func (a *asyncMachines) yield(g, v js.Value) error { return a.await(g, v, phYield) }

// yieldAwaited is AsyncGeneratorYield: the oldest request gets v, and a waiting request resumes the
// body at once.
func (a *asyncMachines) yieldAwaited(g, v js.Value) error {
	if err := a.completeStep(g, normal(v), false); err != nil {
		return err
	}
	c, _, ok := a.head(g)
	if !ok {
		return g.SetInternalFieldNumber(mGen, genYield)
	}
	return a.resumeWith(g, c)
}

// resumeWith resumes a suspended generator with a request: a return's value is awaited first, as
// AsyncGeneratorUnwrapYieldResumption does, the generator running meanwhile.
func (a *asyncMachines) resumeWith(g js.Value, c completion) error {
	if c.kind == compReturn {
		g.SetInternalFieldNumber(mGen, genRunning)
		return a.await(g, c.v, phUnwrap)
	}
	return a.resume(g, c)
}

// finish ends a generator's body with c: a return's value or a throw settles the oldest request,
// and the rest drain.
func (a *asyncMachines) finish(g js.Value, c completion) error {
	g.SetInternalFieldNumber(mGen, genDone)
	if c.kind == compNormal {
		c.v = js.Value{}
	}
	if err := a.completeStep(g, c, true); err != nil {
		return err
	}
	return a.drain(g)
}

// finishErr is finish with what err threw.
func (a *asyncMachines) finishErr(g js.Value, err error) error {
	c, err := thrown(err)
	if err != nil {
		return err
	}
	return a.finish(g, c)
}

// An iterator a machine steps, as an Iterator Record in three of its fields from base: the
// iterator, its next method, and whether it is a sync iterator stepped through an
// async-from-sync iterator.
const (
	itIter = iota
	itNext
	itSync
	itFields
)

// getAsyncIterator is GetIterator(src, async) into st's iterator at base. A failure is thrown as an
// async generator's yield* throws it when delegate, as a for await does otherwise.
func (a *asyncMachines) getAsyncIterator(st js.Value, base int, src js.Value, delegate bool) error {
	r := a.r
	if src.IsNullish() {
		return r.ThrowTypeError("Cannot read properties of %s (reading 'Symbol(Symbol.asyncIterator)')", src.String())
	}
	notIterable := func(m js.Value) error {
		if delegate {
			return r.ThrowTypeError("%s is not a function", callSiteName(m))
		}
		return r.ThrowTypeError("%s is not async iterable", src.TypeOf())
	}
	method, err := src.GetKey(a.symAsync)
	if err != nil {
		return err
	}
	sync := method.IsNullish()
	if sync {
		if method, err = src.GetKey(a.symSync); err != nil {
			return err
		}
	}
	if !method.IsFunction() {
		return notIterable(method)
	}
	it, err := method.Call(src)
	if err != nil {
		return err
	}
	if !it.IsObject() {
		if sync {
			return r.ThrowTypeError("Result of the Symbol.iterator method is not an object")
		}
		return r.ThrowTypeError("Result of the Symbol.asyncIterator method is not an object")
	}
	next, err := it.Get("next")
	if err != nil {
		return err
	}
	if err := st.SetInternalField(base+itIter, it); err != nil {
		return err
	}
	if err := st.SetInternalField(base+itNext, next); err != nil {
		return err
	}
	return st.SetInternalField(base+itSync, r.Bool(sync))
}

// callSiteName is how V8 names a value it cannot call when it has no source text for it.
func callSiteName(v js.Value) string {
	switch {
	case v.IsUndefined():
		return "undefined"
	case v.IsNull():
		return "object null"
	case v.IsBool():
		if v.ToBoolean() {
			return "boolean true"
		}
		return "boolean false"
	case v.IsNumber():
		return "number " + v.String()
	case v.IsString():
		return `string "` + v.String() + `"`
	case v.IsSymbol():
		return "symbol"
	case v.IsBigInt():
		return "bigint"
	case v.IsFunction():
		return "function"
	}
	return "object"
}

func isSync(st js.Value, base int) bool { return field0(st, base+itSync).ToBoolean() }

// iterNext calls the iterator's next, with arg when withArg (yield* passes its received value, for
// await nothing), and awaits the result at phase. The call's exception is thrown where it is.
func (a *asyncMachines) iterNext(st js.Value, base int, arg js.Value, withArg bool, phase int) error {
	it, next := field0(st, base+itIter), field0(st, base+itNext)
	var args []js.Value
	if withArg {
		args = []js.Value{arg}
	}
	if isSync(st, base) {
		p, err := a.afsStep(it, next, args, true)
		if err != nil {
			return err
		}
		return a.await(st, p, phase)
	}
	res, err := next.Call(it, args...)
	if err != nil {
		return err
	}
	return a.await(st, res, phase)
}

// iterMethod is GetMethod(iterator, name) on st's iterator, ok when there is one: a sync iterator's
// async-from-sync iterator has its return and throw always.
func (a *asyncMachines) iterMethod(st js.Value, base int, name string) (m js.Value, ok bool, err error) {
	if isSync(st, base) {
		return js.Value{}, true, nil
	}
	if m, err = field0(st, base+itIter).Get(name); err != nil || m.IsNullish() {
		return js.Value{}, false, err
	}
	if !m.IsFunction() {
		return js.Value{}, false, a.r.ThrowTypeError("%s is not a function", callSiteName(m))
	}
	return m, true, nil
}

// iterCall calls method on st's iterator, as iterMethod found it, and awaits the result at phase:
// an async-from-sync iterator's return or throw for a sync one.
func (a *asyncMachines) iterCall(st js.Value, base int, name string, method js.Value, args []js.Value, phase int) error {
	it := field0(st, base+itIter)
	if !isSync(st, base) {
		res, err := method.Call(it, args...)
		if err != nil {
			return err
		}
		return a.await(st, res, phase)
	}
	var p js.Value
	var err error
	switch name {
	case "return":
		p, err = a.afsReturn(it, args)
	default:
		p, err = a.afsThrow(it, args)
	}
	if err != nil {
		return err
	}
	return a.await(st, p, phase)
}

// iterResult reads an awaited step result: whether it is done, and its value, read only when not
// done unless always.
func (a *asyncMachines) iterResult(res js.Value, always bool) (done bool, value js.Value, err error) {
	if !res.IsObject() {
		return false, js.Value{}, a.r.ThrowTypeError("Iterator result %s is not an object", res.String())
	}
	d, err := res.Get("done")
	if err != nil {
		return false, js.Value{}, err
	}
	if done = d.ToBoolean(); done && !always {
		return true, js.Value{}, nil
	}
	value, err = res.Get("value")
	return done, value, err
}

// asyncClose is AsyncIteratorClose(st's iterator, c) up to its await: thrown the return method's
// exception, or not awaiting when there is no return method. It returns whether it awaits at phase.
// A throw completion keeps its own exception over what return does.
func (a *asyncMachines) asyncClose(st js.Value, base int, c completion, phase int) (bool, error) {
	ret, ok, err := a.iterMethod(st, base, "return")
	if err != nil {
		if c.kind == compThrow {
			return false, nil
		}
		return false, err
	}
	if !ok {
		return false, nil
	}
	if err := a.iterCall(st, base, "return", ret, nil, phase); err != nil {
		if c.kind == compThrow {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// closed is what an AsyncIteratorClose whose await settled (ok, v) completes with, given the
// completion c it closed for.
func (a *asyncMachines) closed(c completion, ok bool, v js.Value) completion {
	switch {
	case c.kind == compThrow:
		return c
	case !ok:
		return throwing(v)
	case !v.IsObject():
		if c, err := thrown(a.r.ThrowTypeError("Iterator result %s is not an object", v.String())); err == nil {
			return c
		}
	}
	return c
}

// The async-from-sync iterator: a sync iterator's step result, with its value awaited, settles a
// promise; a rejected value closes the sync iterator for next and throw.

func (a *asyncMachines) afsStep(it, method js.Value, args []js.Value, closeOnRejection bool) (js.Value, error) {
	r := a.r
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	res, err := method.Call(it, args...)
	if err != nil {
		return p, a.rejectWith(p, err)
	}
	if !res.IsObject() {
		return p, a.rejectWith(p, r.ThrowTypeError("Iterator result %s is not an object", res.String()))
	}
	return p, a.afsContinue(p, it, res, closeOnRejection)
}

func (a *asyncMachines) rejectWith(p js.Value, err error) error {
	c, err := thrown(err)
	if err != nil {
		return err
	}
	return a.r.RejectPromise(p, c.v)
}

// afsContinue is AsyncFromSyncIteratorContinuation.
func (a *asyncMachines) afsContinue(p, it, res js.Value, closeOnRejection bool) error {
	r := a.r
	d, err := res.Get("done")
	if err != nil {
		return a.rejectWith(p, err)
	}
	done := d.ToBoolean()
	value, err := res.Get("value")
	if err != nil {
		return a.rejectWith(p, err)
	}
	wrapper, err := a.promiseResolve(value)
	if err != nil {
		if !done && closeOnRejection {
			a.syncClose(it)
		}
		return a.rejectWith(p, err)
	}
	closing := !done && closeOnRejection
	return r.React(wrapper, a.afsOK, a.afsErr, p, r.Bool(done), r.Bool(closing), it)
}

func (a *asyncMachines) afsFulfilled(c js.FunctionCall) error {
	res, err := a.r.NewIterResult(c.Argument(4), c.Argument(1).ToBoolean())
	if err != nil {
		return err
	}
	return a.r.ResolvePromise(c.Argument(0), res)
}

func (a *asyncMachines) afsRejected(c js.FunctionCall) error {
	p, e := c.Argument(0), c.Argument(4)
	if c.Argument(2).ToBoolean() {
		a.syncClose(c.Argument(3))
	}
	return a.r.RejectPromise(p, e)
}

// syncClose is IteratorClose(it, a throw completion): return is called, and what it does is
// dropped for the throw.
func (a *asyncMachines) syncClose(it js.Value) {
	ret, err := it.Get("return")
	if err != nil || ret.IsNullish() {
		return
	}
	ret.Call(it)
}

func (a *asyncMachines) afsReturn(it js.Value, args []js.Value) (js.Value, error) {
	r := a.r
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	ret, err := it.Get("return")
	if err != nil {
		return p, a.rejectWith(p, err)
	}
	if ret.IsNullish() {
		var v js.Value
		if len(args) > 0 {
			v = args[0]
		}
		res, err := r.NewIterResult(v, true)
		if err != nil {
			return js.Value{}, err
		}
		return p, r.ResolvePromise(p, res)
	}
	if !ret.IsFunction() {
		return p, a.rejectWith(p, r.ThrowTypeError("%s is not a function", callSiteName(ret)))
	}
	res, err := ret.Call(it, args...)
	if err != nil {
		return p, a.rejectWith(p, err)
	}
	if !res.IsObject() {
		return p, a.rejectWith(p, r.ThrowTypeError("Iterator result %s is not an object", res.String()))
	}
	return p, a.afsContinue(p, it, res, false)
}

func (a *asyncMachines) afsThrow(it js.Value, args []js.Value) (js.Value, error) {
	r := a.r
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	th, err := it.Get("throw")
	if err != nil {
		return p, a.rejectWith(p, err)
	}
	if th.IsNullish() {
		ret, err := it.Get("return")
		if err != nil {
			return p, a.rejectWith(p, err)
		}
		if !ret.IsNullish() {
			if !ret.IsFunction() {
				return p, a.rejectWith(p, r.ThrowTypeError("%s is not a function", callSiteName(ret)))
			}
			res, err := ret.Call(it)
			if err != nil {
				return p, a.rejectWith(p, err)
			}
			if !res.IsObject() {
				return p, a.rejectWith(p, r.ThrowTypeError("Iterator result %s is not an object", res.String()))
			}
		}
		return p, a.rejectWith(p, r.ThrowTypeError("The iterator does not provide a 'throw' method."))
	}
	if !th.IsFunction() {
		return p, a.rejectWith(p, r.ThrowTypeError("%s is not a function", callSiteName(th)))
	}
	res, err := th.Call(it, args...)
	if err != nil {
		return p, a.rejectWith(p, err)
	}
	if !res.IsObject() {
		return p, a.rejectWith(p, r.ThrowTypeError("Iterator result %s is not an object", res.String()))
	}
	return p, a.afsContinue(p, it, res, true)
}
