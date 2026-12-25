// Package agen runs async functions and async generators written in Go, for node's modules whose
// lib defines them (stream's operators and adapters, timers/promises' setInterval).
package agen

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// Machines runs async functions and async generators written in Go. A machine is a state
// object whose internal fields hold its variables: its kind says which Go code steps it, its phase
// where its pending await goes on. Every await is a reaction to a promise and every generator
// request queues as an async generator's does, so a machine takes the ticks of the function it
// stands for.
type Machines struct {
	r                 *js.Runtime
	promise           js.Value // %Promise%
	symAsync, symSync js.Value
	genProto          js.Value
	protos            map[string]js.Value // the prototypes of Generator's named functions
	stepOK, stepErr   js.Value
	afsOK, afsErr     js.Value // an async-from-sync iterator's value reactions
	kinds             []Kind
}

// Kind is the Go code of one kind of machine: Step goes on after an await settles, Resume
// runs a generator from its start or from a yield.
type Kind struct {
	Step   func(st js.Value, phase int, ok bool, v js.Value) error
	Resume func(st js.Value, c Completion) error
}

// A machine's fields; its own come after MFields.
const (
	MKind    = iota
	MPhase   // where the pending await goes on
	MPromise // an async function's promise; a generator's requests, kind, value, promise
	MHead    // the oldest request's index in MPromise
	MGen     // a generator's state
	MFields
)

// A generator's state.
const (
	genStart = iota
	genYield
	genRunning
	genAwaitReturn
	genDone
)

// A Completion's Type.
const (
	CompNormal = iota
	CompThrow
	CompReturn
)

// A Completion is how a request resumes a generator, or how a body ends.
type Completion struct {
	Type  int
	Value js.Value
}

func Normal(v js.Value) Completion   { return Completion{CompNormal, v} }
func Throwing(v js.Value) Completion { return Completion{CompThrow, v} }

// Thrown is the Completion of err: its exception as a throw, or a Go error that is not one.
func Thrown(err error) (Completion, error) {
	if ex, ok := err.(*js.Exception); ok {
		return Throwing(ex.Value()), nil
	}
	return Completion{}, err
}

// Phases below zero are the generator's own awaits.
const (
	phYield       = -1 - iota // yield's await of its operand
	phUnwrap                  // a return request's await of its value at a yield
	phAwaitReturn             // a return request's await of its value while the body is not running
)

type machinesKey struct{}

// Of is r's Machines, made on first use.
func Of(r *js.Runtime) (*Machines, error) {
	if a, ok := r.Data(machinesKey{}).(*Machines); ok {
		return a, nil
	}
	var a *Machines
	err := r.Unscoped(func() (err error) {
		a, err = newMachines(r)
		return err
	})
	if err != nil {
		return nil, err
	}
	r.SetData(machinesKey{}, a)
	return a, nil
}

func newMachines(r *js.Runtime) (*Machines, error) {
	a := &Machines{r: r}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return nil, err
	}
	if a.promise, err = prim.Get("Promise"); err != nil {
		return nil, err
	}
	a.promise = a.promise.Keep()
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
		kind, site := i, r.FrameSite(name, "", 0, 0)
		f, err := r.NewLentMethod(name, 1, func(c js.FunctionCall) (js.Value, error) {
			var p js.Value
			err := r.InFrame(site, c.This, func() (err error) {
				p, err = a.request(c.This, Completion{kind, c.Argument(0)})
				return err
			})
			return p, err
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

// Register adds a kind of machine, returning its number.
func (a *Machines) Register(k Kind) int {
	a.kinds = append(a.kinds, k)
	return len(a.kinds) - 1
}

// Field and IntField read a machine's field i.
func Field(st js.Value, i int) js.Value {
	x, _ := st.GetInternalField(i)
	return x
}

func IntField(st js.Value, i int) int {
	f, _ := st.GetInternalFieldNumber(i)
	return int(f)
}

// Machine makes a machine of kind with fields of its own, of prototype proto (an ordinary object's
// when undefined).
func (a *Machines) Machine(kind, fields int, proto js.Value) (js.Value, error) {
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
	if err := st.SetInternalFieldCount(MFields + fields); err != nil {
		return js.Value{}, err
	}
	return st, st.SetInternalFieldNumber(MKind, float64(kind))
}

// Async makes an async function's state, with the promise it returns.
func (a *Machines) Async(kind, fields int) (js.Value, error) {
	st, err := a.Machine(kind, fields, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	p, err := a.r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	return st, st.SetInternalField(MPromise, p)
}

// End settles an async function's promise with its Completion: a return value is resolved with,
// as return does, so a thenable is adopted.
func (a *Machines) End(st js.Value, c Completion) error {
	p := Field(st, MPromise)
	if c.Type == CompThrow {
		return a.r.RejectPromise(p, c.Value)
	}
	return a.r.ResolvePromise(p, c.Value)
}

// EndErr is End with what err threw.
func (a *Machines) EndErr(st js.Value, err error) error {
	c, err := Thrown(err)
	if err != nil {
		return err
	}
	return a.End(st, c)
}

// Generator makes an async generator object of the async generator function name ("" for an
// anonymous one) of node's lib that no script sees, suspended at its start.
func (a *Machines) Generator(kind, fields int, name string) (js.Value, error) {
	proto := a.genProto
	if name != "" {
		if proto = a.protos[name]; proto.IsUndefined() {
			p, err := a.FunctionPrototype(name)
			if err != nil {
				return js.Value{}, err
			}
			if a.protos == nil {
				a.protos = map[string]js.Value{}
			}
			proto = p.Keep()
			a.protos[name] = proto
		}
	}
	return a.GeneratorOf(kind, fields, proto)
}

// FunctionPrototype makes the prototype object of the async generator function name, its instances'
// prototype: one inheriting the generators' %AsyncGeneratorPrototype%, whose objects are named name
// as V8 names a generator object by its function ("name.next (<anonymous>)" in a trace).
func (a *Machines) FunctionPrototype(name string) (js.Value, error) {
	p, err := a.r.NewObjectWithPrototype(a.genProto)
	if err != nil {
		return js.Value{}, err
	}
	return p, a.r.SetClassName(p, name)
}

// GeneratorOf is Generator for an async generator function whose prototype is proto (made by
// FunctionPrototype).
func (a *Machines) GeneratorOf(kind, fields int, proto js.Value) (js.Value, error) {
	g, err := a.Machine(kind, fields, proto)
	if err != nil {
		return js.Value{}, err
	}
	q, err := a.r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	if err := g.SetInternalField(MPromise, q); err != nil {
		return js.Value{}, err
	}
	g.SetInternalFieldNumber(MHead, 0)
	return g, g.SetInternalFieldNumber(MGen, genStart)
}

// PromiseResolve is PromiseResolve(%Promise%, v).
func (a *Machines) PromiseResolve(v js.Value) (js.Value, error) {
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

// Await suspends st on v, going on at phase when it settles. An await whose PromiseResolve throws
// throws where it is.
func (a *Machines) Await(st, v js.Value, phase int) error {
	if err := st.SetInternalFieldNumber(MPhase, float64(phase)); err != nil {
		return err
	}
	p, err := a.PromiseResolve(v)
	if err != nil {
		c, err := Thrown(err)
		if err != nil {
			return err
		}
		return a.step(st, false, c.Value)
	}
	return a.r.React(p, a.stepOK, a.stepErr, st)
}

// AwaitAt is Await at the await at site of the async function st stands for, called with this: an
// async trace through the await shows the function there (js.Runtime.AsyncFrame). The zero site is
// a wait no async trace goes through, as a promise's then.
func (a *Machines) AwaitAt(st, v js.Value, phase int, site js.FrameSite, this js.Value) error {
	if err := a.r.AsyncFrame(st, site, this, Field(st, MPromise)); err != nil {
		return err
	}
	return a.Await(st, v, phase)
}

// MarkAt marks the async generator g as parked at the await or yield* at site of its body, called
// with this: an async trace through its wait shows it there and goes on along the promise of its
// oldest request, as V8's goes on from an async generator's (js.Runtime.AsyncFrame). A wait serving
// another request needs marking again.
func (a *Machines) MarkAt(g js.Value, site js.FrameSite, this js.Value) error {
	_, p, _ := a.head(g)
	return a.r.AsyncFrame(g, site, this, p)
}

func (a *Machines) step(st js.Value, ok bool, v js.Value) error {
	phase := IntField(st, MPhase)
	switch phase {
	case phYield:
		if !ok {
			return a.resume(st, Throwing(v))
		}
		return a.YieldAwaited(st, v)
	case phUnwrap:
		if !ok {
			return a.resume(st, Throwing(v))
		}
		return a.resume(st, Completion{CompReturn, v})
	case phAwaitReturn:
		st.SetInternalFieldNumber(MGen, genDone)
		c := Completion{CompReturn, v}
		if !ok {
			c = Throwing(v)
		}
		if err := a.completeStep(st, c, true); err != nil {
			return err
		}
		return a.drain(st)
	}
	return a.kinds[IntField(st, MKind)].Step(st, phase, ok, v)
}

func (a *Machines) resume(g js.Value, c Completion) error {
	g.SetInternalFieldNumber(MGen, genRunning)
	return a.kinds[IntField(g, MKind)].Resume(g, c)
}

// request is %AsyncGeneratorPrototype%'s next, throw and return.
func (a *Machines) request(g js.Value, c Completion) (js.Value, error) {
	r := a.r
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	if g.InternalFieldCount() < MFields || !Field(g, MPromise).IsArray() {
		return p, a.rejectWith(p, r.ThrowTypeError("next method called on incompatible receiver"))
	}
	state := IntField(g, MGen)
	if c.Type == CompThrow && state == genStart {
		g.SetInternalFieldNumber(MGen, genDone)
		state = genDone
	}
	if state == genDone && c.Type != CompReturn {
		if c.Type == CompThrow {
			return p, r.RejectPromise(p, c.Value)
		}
		res, err := r.NewIterResult(js.Value{}, true)
		if err != nil {
			return js.Value{}, err
		}
		return p, r.ResolvePromise(p, res)
	}
	if err := Field(g, MPromise).Push(r.Number(float64(c.Type)), c.Value, p); err != nil {
		return js.Value{}, err
	}
	switch {
	case c.Type == CompReturn && (state == genStart || state == genDone):
		g.SetInternalFieldNumber(MGen, genAwaitReturn)
		err = a.awaitReturn(g)
	case state == genStart || state == genYield:
		err = a.resumeWith(g, c)
	}
	return p, err
}

// head is the oldest request.
func (a *Machines) head(g js.Value) (Completion, js.Value, bool) {
	q := Field(g, MPromise)
	h := IntField(g, MHead)
	if n, _ := q.Length(); int64(h) >= n {
		return Completion{}, js.Value{}, false
	}
	k, _ := q.GetIndex(int64(h))
	kind, _ := k.ToNumber()
	v, _ := q.GetIndex(int64(h + 1))
	p, _ := q.GetIndex(int64(h + 2))
	return Completion{int(kind), v}, p, true
}

// completeStep is AsyncGeneratorCompleteStep: the oldest request settles with c.
func (a *Machines) completeStep(g js.Value, c Completion, done bool) error {
	r := a.r
	_, p, ok := a.head(g)
	if !ok {
		return nil
	}
	q := Field(g, MPromise)
	h := IntField(g, MHead) + 3
	if n, _ := q.Length(); int64(h) >= n {
		if err := q.Set("length", r.Number(0)); err != nil {
			return err
		}
		h = 0
	}
	g.SetInternalFieldNumber(MHead, float64(h))
	if c.Type == CompThrow {
		return r.RejectPromise(p, c.Value)
	}
	res, err := r.NewIterResult(c.Value, done)
	if err != nil {
		return err
	}
	return r.ResolvePromise(p, res)
}

// drain is AsyncGeneratorDrainQueue.
func (a *Machines) drain(g js.Value) error {
	for {
		c, _, ok := a.head(g)
		if !ok {
			return nil
		}
		if c.Type == CompReturn {
			g.SetInternalFieldNumber(MGen, genAwaitReturn)
			return a.awaitReturn(g)
		}
		if c.Type == CompNormal {
			c.Value = js.Value{}
		}
		if err := a.completeStep(g, c, true); err != nil {
			return err
		}
	}
}

// awaitReturn is AsyncGeneratorAwaitReturn.
func (a *Machines) awaitReturn(g js.Value) error {
	c, _, _ := a.head(g)
	g.SetInternalFieldNumber(MPhase, phAwaitReturn)
	p, err := a.PromiseResolve(c.Value)
	if err != nil {
		c, err := Thrown(err)
		if err != nil {
			return err
		}
		g.SetInternalFieldNumber(MGen, genDone)
		if err := a.completeStep(g, c, true); err != nil {
			return err
		}
		return a.drain(g)
	}
	return a.r.React(p, a.stepOK, a.stepErr, g)
}

// Yield is `yield v`: v is awaited, then yielded.
func (a *Machines) Yield(g, v js.Value) error { return a.Await(g, v, phYield) }

// YieldAwaited is AsyncGeneratorYield: the oldest request gets v, and a waiting request resumes the
// body at once.
func (a *Machines) YieldAwaited(g, v js.Value) error {
	if err := a.completeStep(g, Normal(v), false); err != nil {
		return err
	}
	c, _, ok := a.head(g)
	if !ok {
		return g.SetInternalFieldNumber(MGen, genYield)
	}
	return a.resumeWith(g, c)
}

// resumeWith resumes a suspended generator with a request: a return's value is awaited first, as
// AsyncGeneratorUnwrapYieldResumption does, the generator running meanwhile.
func (a *Machines) resumeWith(g js.Value, c Completion) error {
	if c.Type == CompReturn {
		g.SetInternalFieldNumber(MGen, genRunning)
		return a.Await(g, c.Value, phUnwrap)
	}
	return a.resume(g, c)
}

// Finish ends a generator's body with c: a return's value or a throw settles the oldest request,
// and the rest drain.
func (a *Machines) Finish(g js.Value, c Completion) error {
	g.SetInternalFieldNumber(MGen, genDone)
	if c.Type == CompNormal {
		c.Value = js.Value{}
	}
	if err := a.completeStep(g, c, true); err != nil {
		return err
	}
	return a.drain(g)
}

// FinishErr is Finish with what err threw.
func (a *Machines) FinishErr(g js.Value, err error) error {
	c, err := Thrown(err)
	if err != nil {
		return err
	}
	return a.Finish(g, c)
}

// An iterator a machine steps, as an Iterator Record in three of its fields from base: the
// iterator, its next method, and whether it is a sync iterator stepped through an
// async-from-sync iterator.
const (
	ItIter = iota
	ItNext
	ItSync
	ItFields
)

// GetAsyncIterator is GetIterator(src, async) into st's iterator at base. A failure is thrown as an
// async generator's yield* throws it when delegate, as a for await does otherwise.
func (a *Machines) GetAsyncIterator(st js.Value, base int, src js.Value, delegate bool) error {
	return a.getAsyncIterator(st, base, src, delegate, src.TypeOf())
}

// ForAwait is GetAsyncIterator for a for await over the expression expr, the source text V8 names
// when src is not async iterable.
func (a *Machines) ForAwait(st js.Value, base int, src js.Value, expr string) error {
	return a.getAsyncIterator(st, base, src, false, expr)
}

func (a *Machines) getAsyncIterator(st js.Value, base int, src js.Value, delegate bool, expr string) error {
	r := a.r
	if src.IsNullish() {
		return r.ThrowTypeError("Cannot read properties of %s (reading 'Symbol(Symbol.asyncIterator)')", src.String())
	}
	notIterable := func(m js.Value) error {
		if delegate {
			return r.ThrowTypeError("%s is not a function", callSiteName(m))
		}
		return r.ThrowTypeError("%s is not async iterable", expr)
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
	if err := st.SetInternalField(base+ItIter, it); err != nil {
		return err
	}
	if err := st.SetInternalField(base+ItNext, next); err != nil {
		return err
	}
	return st.SetInternalField(base+ItSync, r.Bool(sync))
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

func isSync(st js.Value, base int) bool { return Field(st, base+ItSync).ToBoolean() }

// IterNext calls the iterator's next, with arg when withArg (yield* passes its received value, for
// await nothing), and awaits the result at phase. The call's exception is thrown where it is.
func (a *Machines) IterNext(st js.Value, base int, arg js.Value, withArg bool, phase int) error {
	it, next := Field(st, base+ItIter), Field(st, base+ItNext)
	var args []js.Value
	if withArg {
		args = []js.Value{arg}
	}
	if isSync(st, base) {
		p, err := a.afsStep(it, next, args, true)
		if err != nil {
			return err
		}
		return a.Await(st, p, phase)
	}
	res, err := next.Call(it, args...)
	if err != nil {
		return err
	}
	return a.Await(st, res, phase)
}

// IterMethod is GetMethod(iterator, name) on st's iterator, ok when there is one: a sync iterator's
// async-from-sync iterator has its return and throw always.
func (a *Machines) IterMethod(st js.Value, base int, name string) (m js.Value, ok bool, err error) {
	if isSync(st, base) {
		return js.Value{}, true, nil
	}
	if m, err = Field(st, base+ItIter).Get(name); err != nil || m.IsNullish() {
		return js.Value{}, false, err
	}
	if !m.IsFunction() {
		return js.Value{}, false, a.r.ThrowTypeError("%s is not a function", callSiteName(m))
	}
	return m, true, nil
}

// IterCall calls method on st's iterator, as IterMethod found it, and awaits the result at phase:
// an async-from-sync iterator's return or throw for a sync one.
func (a *Machines) IterCall(st js.Value, base int, name string, method js.Value, args []js.Value, phase int) error {
	it := Field(st, base+ItIter)
	if !isSync(st, base) {
		res, err := method.Call(it, args...)
		if err != nil {
			return err
		}
		return a.Await(st, res, phase)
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
	return a.Await(st, p, phase)
}

// IterResult reads an awaited step result: whether it is done, and its value, read only when not
// done unless always.
func (a *Machines) IterResult(res js.Value, always bool) (done bool, value js.Value, err error) {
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

// AsyncClose is AsyncIteratorClose(st's iterator, c) up to its await: thrown the return method's
// exception, or not awaiting when there is no return method. It returns whether it awaits at phase.
// A throw Completion keeps its own exception over what return does.
func (a *Machines) AsyncClose(st js.Value, base int, c Completion, phase int) (bool, error) {
	ret, ok, err := a.IterMethod(st, base, "return")
	if err != nil {
		if c.Type == CompThrow {
			return false, nil
		}
		return false, err
	}
	if !ok {
		return false, nil
	}
	if err := a.IterCall(st, base, "return", ret, nil, phase); err != nil {
		if c.Type == CompThrow {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// A delegation's phases, from the first its generator gives it.
const (
	dpStep        = iota // the delegate's next or throw result
	dpReturn             // its return result
	dpReturnAwait        // the value a return ends the delegation with
	dpThrowless          // its close, as it has no throw
	DelegatePhases
)

// Delegate is one step of yield* over g's iterator at base (GetAsyncIterator with delegate true),
// with the Completion c the generator received: normal undefined to begin. It awaits at phases
// first to first+DelegatePhases-1, which the Kind's Step hands to DelegateStep. The yield* ends with
// end: normal with the expression's value, a return the generator makes, or a throw at the yield*.
func (a *Machines) Delegate(g js.Value, base, first int, c Completion, end func(Completion) error) error {
	thrown := func(err error) error {
		c, err := Thrown(err)
		if err != nil {
			return err
		}
		return end(c)
	}
	switch c.Type {
	case CompNormal:
		if err := a.IterNext(g, base, c.Value, true, first+dpStep); err != nil {
			return thrown(err)
		}
		return nil
	case CompThrow:
		th, ok, err := a.IterMethod(g, base, "throw")
		if err != nil {
			return thrown(err)
		}
		if ok {
			if err := a.IterCall(g, base, "throw", th, []js.Value{c.Value}, first+dpStep); err != nil {
				return thrown(err)
			}
			return nil
		}
		waits, err := a.AsyncClose(g, base, Normal(js.Value{}), first+dpThrowless)
		if err != nil {
			return thrown(err)
		}
		if waits {
			return nil
		}
		return thrown(a.r.ThrowTypeError("The iterator does not provide a 'throw' method."))
	}
	ret, ok, err := a.IterMethod(g, base, "return")
	if err != nil {
		return thrown(err)
	}
	if !ok {
		return a.Await(g, c.Value, first+dpReturnAwait)
	}
	if err := a.IterCall(g, base, "return", ret, []js.Value{c.Value}, first+dpReturn); err != nil {
		return thrown(err)
	}
	return nil
}

// DelegateStep goes on with a delegation after its await at phase settled (ok, v).
func (a *Machines) DelegateStep(g js.Value, first, phase int, ok bool, v js.Value, end func(Completion) error) error {
	switch phase - first {
	case dpReturnAwait:
		if !ok {
			return end(Throwing(v))
		}
		return end(Completion{CompReturn, v})
	case dpThrowless:
		if c := a.Closed(Normal(js.Value{}), ok, v); c.Type == CompThrow {
			return end(c)
		}
		c, err := Thrown(a.r.ThrowTypeError("The iterator does not provide a 'throw' method."))
		if err != nil {
			return err
		}
		return end(c)
	}
	if !ok {
		return end(Throwing(v))
	}
	done, val, err := a.IterResult(v, true)
	if err != nil {
		c, err := Thrown(err)
		if err != nil {
			return err
		}
		return end(c)
	}
	switch {
	case done && phase-first == dpReturn:
		return a.Await(g, val, first+dpReturnAwait)
	case done:
		return end(Normal(val))
	}
	return a.YieldAwaited(g, val)
}

// Closed is what an AsyncIteratorClose whose await settled (ok, v) completes with, given the
// Completion c it closed for.
func (a *Machines) Closed(c Completion, ok bool, v js.Value) Completion {
	switch {
	case c.Type == CompThrow:
		return c
	case !ok:
		return Throwing(v)
	case !v.IsObject():
		if c, err := Thrown(a.r.ThrowTypeError("Iterator result %s is not an object", v.String())); err == nil {
			return c
		}
	}
	return c
}

// The async-from-sync iterator: a sync iterator's step result, with its value awaited, settles a
// promise; a rejected value closes the sync iterator for next and throw.

func (a *Machines) afsStep(it, method js.Value, args []js.Value, closeOnRejection bool) (js.Value, error) {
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

func (a *Machines) rejectWith(p js.Value, err error) error {
	c, err := Thrown(err)
	if err != nil {
		return err
	}
	return a.r.RejectPromise(p, c.Value)
}

// afsContinue is AsyncFromSyncIteratorContinuation.
func (a *Machines) afsContinue(p, it, res js.Value, closeOnRejection bool) error {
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
	wrapper, err := a.PromiseResolve(value)
	if err != nil {
		if !done && closeOnRejection {
			a.syncClose(it)
		}
		return a.rejectWith(p, err)
	}
	closing := !done && closeOnRejection
	return r.React(wrapper, a.afsOK, a.afsErr, p, r.Bool(done), r.Bool(closing), it)
}

func (a *Machines) afsFulfilled(c js.FunctionCall) error {
	res, err := a.r.NewIterResult(c.Argument(4), c.Argument(1).ToBoolean())
	if err != nil {
		return err
	}
	return a.r.ResolvePromise(c.Argument(0), res)
}

func (a *Machines) afsRejected(c js.FunctionCall) error {
	p, e := c.Argument(0), c.Argument(4)
	if c.Argument(2).ToBoolean() {
		a.syncClose(c.Argument(3))
	}
	return a.r.RejectPromise(p, e)
}

// syncClose is IteratorClose(it, a throw Completion): return is called, and what it does is
// dropped for the throw.
func (a *Machines) syncClose(it js.Value) {
	ret, err := it.Get("return")
	if err != nil || ret.IsNullish() {
		return
	}
	ret.Call(it)
}

func (a *Machines) afsReturn(it js.Value, args []js.Value) (js.Value, error) {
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

func (a *Machines) afsThrow(it js.Value, args []js.Value) (js.Value, error) {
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
