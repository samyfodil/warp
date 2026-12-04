package stream

import (
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// opsMod is node's lib/internal/streams/operators.js. The stream operators map, filter, flatMap,
// drop and take are async generators, and every, forEach, reduce, toArray, some and find async
// functions, each a machine (agen.go) whose fields are the function's variables; map's pump, and
// filter's, forEach's and every's wrappers of fn, are async functions of their own.
type opsMod struct {
	r *js.Runtime
	a *asyncMachines
	u *utils

	abortError, abortController, abortSignal, missingArgs, reduceAware, invalidArgValue js.Value
	staticCompose, addAbortSignal, finished, number                                     js.Value
	kEmpty, kEof, kWeakHandler, kResistStopPropagation                                  js.Value

	// map's reactions to an item's promise, with the generator as their argument; reduce's no-op
	// error listener
	afterItem, onCatch, nop js.Value

	filterFn, forEachFn, everyFn, abortFn *js.FunctionTemplate

	kMap, kPump, kWrap, kFlat, kDrop, kTake, kSome, kEvery, kForEach, kReduce, kToArray int
}

// map's generator. A body phase is never 0: a generator at phase 0 has not started, and one whose
// phase is past it resumes at its only yield.
const (
	mgStream = mFields + iota
	mgFn
	mgOptions
	mgConcurrency
	mgHighWaterMark
	mgSignal
	mgSignalOpt
	mgQueue
	mgQueueHead
	mgNext   // the promise the generator waits on for the pump
	mgResume // the promise the pump waits on for the generator
	mgDone
	mgCount
	mgFieldsEnd
)

const (
	mpHead = 1 + iota // await queue[0]
	mpNext            // await the pump
)

// map's pump.
const (
	ppGen       = mFields
	ppIter      = ppGen + 1
	ppClosing   = ppIter + itFields
	ppFieldsEnd = ppClosing + 2
)

const (
	ppNext = 1 + iota
	ppResume
	ppClose
)

// filter's, forEach's and every's wrappers of fn.
const (
	wrKind = mFields + iota
	wrValue
	wrFieldsEnd
)

const (
	wrapFilter = iota
	wrapForEach
	wrapEvery
)

// flatMap's generator: the map it runs over and each value it delegates to.
const (
	fgValues    = mFields
	fgOuter     = fgValues + 1
	fgInner     = fgOuter + itFields
	fgClosing   = fgInner + itFields
	fgFieldsEnd = fgClosing + 2
)

const (
	fpOuterNext      = 1 + iota
	fpInner          // inner.next or inner.throw's result
	fpInnerReturn    // inner.return's result
	fpReturnValue    // the awaited value of a done inner.return
	fpReturnAwait    // the awaited value of a return request with no inner return
	fpInnerThrowless // inner closed as it has no throw
	fpOuterClose
)

// drop's and take's generator.
const (
	dgStream = mFields + iota
	dgOptions
	dgNumber
	dgIter
)

const (
	dgClosing   = dgIter + itFields
	dgFieldsEnd = dgClosing + 2
)

const (
	dpNext = 1 + iota
	dpClose
)

// some's, find's, forEach's and toArray's async functions: a for await and what it returns.
const (
	lpFind = mFields + iota
	lpOptions
	lpResult
	lpIter
)

const (
	lpClosing   = lpIter + itFields
	lpFieldsEnd = lpClosing + 2
)

const (
	lpNext = 1 + iota
	lpClose
)

// every's async function.
const (
	evAwait = 1
)

// reduce's async function.
const (
	rdStream = mFields + iota
	rdReducer
	rdValue
	rdOptions
	rdHasInitial
	rdGotAny
	rdAC
	rdSignal
	rdError
	rdIter
)

const (
	rdClosing   = rdIter + itFields
	rdFieldsEnd = rdClosing + 2
)

const (
	rpFinished = 1 + iota
	rpNext
	rpReducer
	rpClose
)

type opsKey struct{}

func opsOf(r *js.Runtime) (*opsMod, error) {
	if m, ok := r.Data(opsKey{}).(*opsMod); ok {
		return m, nil
	}
	var m *opsMod
	err := r.Unscoped(func() (err error) {
		m, err = newOps(r)
		return err
	})
	if err != nil {
		return nil, err
	}
	r.SetData(opsKey{}, m)
	return m, nil
}

func newOps(r *js.Runtime) (*opsMod, error) {
	a, err := machinesOf(r)
	if err != nil {
		return nil, err
	}
	u, err := utilsOf(r)
	if err != nil {
		return nil, err
	}
	m := &opsMod{r: r, a: a, u: u}
	ie, err := builtin.Require(r, "internal/errors")
	if err != nil {
		return nil, err
	}
	codes, err := ie.Get("codes")
	if err != nil {
		return nil, err
	}
	for _, v := range []struct {
		dst  *js.Value
		from js.Value
		name string
	}{
		{&m.abortError, ie, "AbortError"},
		{&m.missingArgs, codes, "ERR_MISSING_ARGS"},
		{&m.invalidArgValue, codes, "ERR_INVALID_ARG_VALUE"},
	} {
		x, err := v.from.Get(v.name)
		if err != nil {
			return nil, err
		}
		*v.dst = x.Keep()
	}
	for _, v := range []struct {
		dst      *js.Value
		id, name string
	}{
		{&m.abortController, "internal/abort_controller", "AbortController"},
		{&m.abortSignal, "internal/abort_controller", "AbortSignal"},
		{&m.staticCompose, "internal/streams/compose", ""},
		{&m.addAbortSignal, "internal/streams/add-abort-signal", "addAbortSignalNoValidate"},
		{&m.finished, "internal/streams/end-of-stream", "finished"},
		{&m.kWeakHandler, "internal/event_target", "kWeakHandler"},
		{&m.kResistStopPropagation, "internal/event_target", "kResistStopPropagation"},
	} {
		x, err := builtin.Require(r, v.id)
		if err != nil {
			return nil, err
		}
		if v.name != "" {
			if x, err = x.Get(v.name); err != nil {
				return nil, err
			}
		}
		*v.dst = x.Keep()
	}
	for _, s := range []struct {
		dst  *js.Value
		name string
	}{{&m.kEmpty, "kEmpty"}, {&m.kEof, "kEof"}} {
		sym, err := r.NewSymbol(s.name)
		if err != nil {
			return nil, err
		}
		*s.dst = sym.Keep()
	}
	if m.number, err = primordial(r, "Number"); err != nil {
		return nil, err
	}
	m.number = m.number.Keep()
	if err := m.reduceAwareClass(); err != nil {
		return nil, err
	}
	for _, f := range []struct {
		dst *js.Value
		fn  func(c js.FunctionCall) error
	}{
		{&m.afterItem, func(c js.FunctionCall) error { return m.afterItemProcessed(c.Argument(0)) }},
		{&m.onCatch, func(c js.FunctionCall) error {
			g := c.Argument(0)
			if err := g.SetInternalField(mgDone, r.Bool(true)); err != nil {
				return err
			}
			return m.afterItemProcessed(g)
		}},
		{&m.nop, func(js.FunctionCall) error { return nil }},
	} {
		fn := f.fn
		v, err := r.NewScopedMethod("", 0, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, fn(c)
		})
		if err != nil {
			return nil, err
		}
		*f.dst = v.Keep()
	}
	for _, t := range []struct {
		dst  **js.FunctionTemplate
		name string
		kind int
	}{
		{&m.filterFn, "filterFn", wrapFilter},
		{&m.forEachFn, "forEachFn", wrapForEach},
		{&m.everyFn, "", wrapEvery},
	} {
		kind := t.kind
		length := 2
		if kind == wrapEvery {
			length = 0
		}
		tmpl, err := r.NewFunctionTemplate(t.name, length, func(c js.FunctionCall) (js.Value, error) {
			return m.wrapCall(kind, c)
		})
		if err != nil {
			return nil, err
		}
		*t.dst = tmpl
	}
	if m.abortFn, err = r.NewFunctionTemplate("", 0, func(c js.FunctionCall) (js.Value, error) {
		return m.invoke(c.Data, "abort")
	}); err != nil {
		return nil, err
	}
	m.kMap = a.register(machineKind{step: m.mapStep, resume: m.mapResume})
	m.kPump = a.register(machineKind{step: m.pumpStep})
	m.kWrap = a.register(machineKind{step: m.wrapStep})
	m.kFlat = a.register(machineKind{step: m.flatStep, resume: m.flatResume})
	m.kDrop = a.register(machineKind{step: m.dropStep, resume: m.dropResume})
	m.kTake = a.register(machineKind{step: m.dropStep, resume: m.dropResume})
	m.kSome = a.register(machineKind{step: m.loopStep})
	m.kForEach = a.register(machineKind{step: m.loopStep})
	m.kToArray = a.register(machineKind{step: m.loopStep})
	m.kEvery = a.register(machineKind{step: m.everyStep})
	m.kReduce = a.register(machineKind{step: m.reduceStep})
	return m, nil
}

// reduceAwareClass is ReduceAwareErrMissingArgs, an ERR_MISSING_ARGS for reduce whose message says
// an empty stream needs an initial value.
func (m *opsMod) reduceAwareClass() error {
	r := m.r
	ctor, err := r.NewScopedConstructor("ReduceAwareErrMissingArgs", func(c js.FunctionCall) (js.Value, error) {
		return m.reduceAwareError(c.NewTarget)
	})
	if err != nil {
		return err
	}
	setProto, err := primordial(r, "ObjectSetPrototypeOf")
	if err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	parentProto, err := m.missingArgs.Get("prototype")
	if err != nil {
		return err
	}
	if _, err := setProto.Call(js.Value{}, proto, parentProto); err != nil {
		return err
	}
	if _, err := setProto.Call(js.Value{}, ctor, m.missingArgs); err != nil {
		return err
	}
	m.reduceAware = ctor.Keep()
	return nil
}

func (m *opsMod) reduceAwareError(newTarget js.Value) (js.Value, error) {
	if newTarget.IsUndefined() {
		newTarget = m.reduceAware
	}
	e, err := m.r.Construct(m.missingArgs, newTarget, m.u.name("reduce"))
	if err != nil {
		return js.Value{}, err
	}
	return e, e.Set("message", "Reduce of an empty stream requires an initial value")
}

func (m *opsMod) invoke(o js.Value, method string, args ...js.Value) (js.Value, error) {
	f, err := o.Get(method)
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(o, args...)
}

// newAbortError is new AbortError(), with { cause } when withCause.
func (m *opsMod) newAbortError(cause js.Value, withCause bool) (js.Value, error) {
	if !withCause {
		return m.r.New(m.abortError)
	}
	opts, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := opts.Set("cause", cause); err != nil {
		return js.Value{}, err
	}
	return m.r.New(m.abortError, js.Value{}, opts)
}

// abortErrorThrown is the throw completion of new AbortError().
func (m *opsMod) abortErrorThrown() (completion, error) {
	e, err := m.newAbortError(js.Value{}, false)
	if err != nil {
		return thrown(err)
	}
	return throwing(e), nil
}

// signalOf is options?.signal.
func signalOf(options js.Value) (js.Value, error) {
	if options.IsNullish() {
		return js.Value{}, nil
	}
	return options.Get("signal")
}

// aborted is options?.signal?.aborted, and the signal it read.
func aborted(options js.Value) (bool, js.Value, error) {
	s, err := signalOf(options)
	if err != nil || s.IsNullish() {
		return false, s, err
	}
	a, err := s.Get("aborted")
	return a.ToBoolean(), s, err
}

func (m *opsMod) validateFn(fn js.Value, name string) error {
	if !fn.IsFunction() {
		return errors.ArgType(m.r, name, []string{"Function", "AsyncFunction"}, fn)
	}
	return nil
}

// validateOptions is the operators' check of options and options.signal.
func (m *opsMod) validateOptions(options js.Value) error {
	if !options.IsNullish() {
		if err := errors.ValidateObject(m.r, options, "options", 0); err != nil {
			return err
		}
	}
	s, err := signalOf(options)
	if err != nil || s.IsNullish() {
		return err
	}
	s, err = options.Get("signal")
	if err != nil {
		return err
	}
	return errors.ValidateAbortSignal(m.r, s, "options.signal")
}

// floorOption is MathFloor(options.name) when options?.name != null, else def.
func floorOption(options js.Value, name string, def float64) (float64, error) {
	if options.IsNullish() {
		return def, nil
	}
	v, err := options.Get(name)
	if err != nil || v.IsNullish() {
		return def, err
	}
	if v, err = options.Get(name); err != nil {
		return 0, err
	}
	f, err := v.ToNumber()
	return math.Floor(f), err
}

// map

func (m *opsMod) mapOp(c js.FunctionCall) (js.Value, error) {
	return m.mapOf(c.This, c.Argument(0), c.Argument(1))
}

func (m *opsMod) mapOf(stream, fn, options js.Value) (js.Value, error) {
	r := m.r
	if err := m.validateFn(fn, "fn"); err != nil {
		return js.Value{}, err
	}
	if err := m.validateOptions(options); err != nil {
		return js.Value{}, err
	}
	concurrency, err := floorOption(options, "concurrency", 1)
	if err != nil {
		return js.Value{}, err
	}
	hwm, err := floorOption(options, "highWaterMark", concurrency-1)
	if err != nil {
		return js.Value{}, err
	}
	if err := errors.ValidateIntegerIn(r, r.Number(concurrency), "options.concurrency", 1, maxSafeInteger); err != nil {
		return js.Value{}, err
	}
	if err := errors.ValidateIntegerIn(r, r.Number(hwm), "options.highWaterMark", 0, maxSafeInteger); err != nil {
		return js.Value{}, err
	}
	g, err := m.a.generator(m.kMap, mgFieldsEnd-mFields)
	if err != nil {
		return js.Value{}, err
	}
	if err := setFields(g, field{mgStream, stream}, field{mgFn, fn}, field{mgOptions, options}); err != nil {
		return js.Value{}, err
	}
	g.SetInternalFieldNumber(mgConcurrency, concurrency)
	return g, g.SetInternalFieldNumber(mgHighWaterMark, hwm+concurrency)
}

const maxSafeInteger = 1<<53 - 1

func (m *opsMod) mapResume(g js.Value, c completion) error {
	if intField(g, mPhase) == 0 {
		return m.mapStart(g)
	}
	if c.kind != compNormal {
		return m.mapFinally(g, c)
	}
	m.shift(g)
	if err := m.maybeResume(g); err != nil {
		return err
	}
	return m.mapLoop(g)
}

// mapStart is the generator's prologue, then pump() and the loop.
func (m *opsMod) mapStart(g js.Value) error {
	r := m.r
	signal, err := m.anySignal(field0(g, mgOptions))
	if err != nil {
		return m.a.finishErr(g, err)
	}
	signalOpt, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := signalOpt.Set("signal", signal); err != nil {
		return err
	}
	queue, err := r.NewArray()
	if err != nil {
		return err
	}
	if err := setFields(g, field{mgSignal, signal}, field{mgSignalOpt, signalOpt}, field{mgQueue, queue},
		field{mgDone, r.Bool(false)}); err != nil {
		return err
	}
	g.SetInternalFieldNumber(mgQueueHead, 0)
	g.SetInternalFieldNumber(mgCount, 0)
	if err := m.pump(g); err != nil {
		return err
	}
	return m.mapLoop(g)
}

// anySignal is AbortSignal.any([options?.signal].filter(Boolean)).
func (m *opsMod) anySignal(options js.Value) (js.Value, error) {
	s, err := signalOf(options)
	if err != nil {
		return js.Value{}, err
	}
	var list js.Value
	if s.ToBoolean() {
		list, err = m.r.NewArray(s)
	} else {
		list, err = m.r.NewArray()
	}
	if err != nil {
		return js.Value{}, err
	}
	return m.invoke(m.abortSignal, "any", list)
}

func (m *opsMod) queueLen(g js.Value) int {
	n, _ := field0(g, mgQueue).Length()
	return int(n) - intField(g, mgQueueHead)
}

func (m *opsMod) push(g, v js.Value) error { return field0(g, mgQueue).Push(v) }

func (m *opsMod) shift(g js.Value) {
	q := field0(g, mgQueue)
	h := intField(g, mgQueueHead) + 1
	if n, _ := q.Length(); int64(h) >= n {
		q.Set("length", 0)
		h = 0
	} else {
		q.SetIndex(int64(h-1), js.Value{})
	}
	g.SetInternalFieldNumber(mgQueueHead, float64(h))
}

func (m *opsMod) mapLoop(g js.Value) error {
	if m.queueLen(g) > 0 {
		head, err := field0(g, mgQueue).GetIndex(int64(intField(g, mgQueueHead)))
		if err != nil {
			return err
		}
		return m.a.await(g, head, mpHead)
	}
	p, err := m.r.NewPendingPromise()
	if err != nil {
		return err
	}
	if err := g.SetInternalField(mgNext, p); err != nil {
		return err
	}
	return m.a.await(g, p, mpNext)
}

func (m *opsMod) mapStep(g js.Value, phase int, ok bool, v js.Value) error {
	if phase == mpNext {
		return m.mapLoop(g)
	}
	if !ok {
		return m.mapFinally(g, throwing(v))
	}
	if v.StrictEquals(m.kEof) {
		return m.mapFinally(g, completion{compReturn, js.Value{}})
	}
	ab, err := field0(g, mgSignal).Get("aborted")
	if err != nil {
		c, err := thrown(err)
		if err != nil {
			return err
		}
		return m.mapFinally(g, c)
	}
	if ab.ToBoolean() {
		c, err := m.abortErrorThrown()
		if err != nil {
			return err
		}
		return m.mapFinally(g, c)
	}
	if !v.StrictEquals(m.kEmpty) {
		return m.a.yield(g, v)
	}
	m.shift(g)
	if err := m.maybeResume(g); err != nil {
		return err
	}
	return m.mapLoop(g)
}

// mapFinally is the generator's finally: the pump stops, and the body ends with c.
func (m *opsMod) mapFinally(g js.Value, c completion) error {
	if err := g.SetInternalField(mgDone, m.r.Bool(true)); err != nil {
		return err
	}
	if err := m.wake(g, mgResume); err != nil {
		return err
	}
	return m.a.finish(g, c)
}

// wake is next() or resume(): the promise the other side waits on, if it waits, settles.
func (m *opsMod) wake(g js.Value, i int) error {
	p := field0(g, i)
	if p.IsUndefined() {
		return nil
	}
	if err := g.SetInternalField(i, js.Value{}); err != nil {
		return err
	}
	return m.r.ResolvePromise(p, js.Value{})
}

func (m *opsMod) maybeResume(g js.Value) error {
	if field0(g, mgResume).IsUndefined() || field0(g, mgDone).ToBoolean() ||
		intField(g, mgCount) >= intField(g, mgConcurrency) || m.queueLen(g) >= intField(g, mgHighWaterMark) {
		return nil
	}
	return m.wake(g, mgResume)
}

func (m *opsMod) afterItemProcessed(g js.Value) error {
	g.SetInternalFieldNumber(mgCount, float64(intField(g, mgCount)-1))
	return m.maybeResume(g)
}

// pump is map's pump(): a for await over the stream that calls fn on each value and queues its
// promise, waiting while the queue is full or fn runs concurrency times.
func (m *opsMod) pump(g js.Value) error {
	p, err := m.a.machine(m.kPump, ppFieldsEnd-mFields, js.Value{})
	if err != nil {
		return err
	}
	if err := p.SetInternalField(ppGen, g); err != nil {
		return err
	}
	if err := m.a.getAsyncIterator(p, ppIter, field0(g, mgStream), false); err != nil {
		return m.pumpCatchErr(p, err)
	}
	return m.pumpNext(p)
}

func (m *opsMod) pumpNext(p js.Value) error {
	if err := m.a.iterNext(p, ppIter, js.Value{}, false, ppNext); err != nil {
		return m.pumpCatchErr(p, err)
	}
	return nil
}

func (m *opsMod) pumpStep(p js.Value, phase int, ok bool, v js.Value) error {
	r := m.r
	g := field0(p, ppGen)
	switch phase {
	case ppResume:
		return m.pumpNext(p)
	case ppClose:
		c := m.a.closed(m.closing(p, ppClosing), ok, v)
		if c.kind == compThrow {
			return m.pumpCatch(p, c.v)
		}
		return m.pumpFinally(p)
	}
	if !ok {
		return m.pumpCatch(p, v)
	}
	done, val, err := m.a.iterResult(v, false)
	if err != nil {
		return m.pumpCatchErr(p, err)
	}
	if done {
		if err := m.push(g, m.kEof); err != nil {
			return err
		}
		return m.pumpFinally(p)
	}
	if field0(g, mgDone).ToBoolean() {
		return m.pumpClose(p, completion{compReturn, js.Value{}})
	}
	ab, err := field0(g, mgSignal).Get("aborted")
	if err != nil {
		c, err := thrown(err)
		if err != nil {
			return err
		}
		return m.pumpClose(p, c)
	}
	if ab.ToBoolean() {
		c, err := m.abortErrorThrown()
		if err != nil {
			return err
		}
		return m.pumpClose(p, c)
	}
	res, err := field0(g, mgFn).Call(js.Value{}, val, field0(g, mgSignalOpt))
	if err == nil && res.StrictEquals(m.kEmpty) {
		return m.pumpNext(p)
	}
	if err == nil {
		res, err = m.a.promiseResolve(res)
	}
	if err != nil {
		c, err := thrown(err)
		if err != nil {
			return err
		}
		if res, err = m.rejected(c.v); err != nil {
			return err
		}
	}
	g.SetInternalFieldNumber(mgCount, float64(intField(g, mgCount)+1))
	if err := r.React(res, m.afterItem, m.onCatch, g); err != nil {
		return err
	}
	if err := m.push(g, res); err != nil {
		return err
	}
	if err := m.wake(g, mgNext); err != nil {
		return err
	}
	if !field0(g, mgDone).ToBoolean() &&
		(m.queueLen(g) >= intField(g, mgHighWaterMark) || intField(g, mgCount) >= intField(g, mgConcurrency)) {
		w, err := r.NewPendingPromise()
		if err != nil {
			return err
		}
		if err := g.SetInternalField(mgResume, w); err != nil {
			return err
		}
		return m.a.await(p, w, ppResume)
	}
	return m.pumpNext(p)
}

// rejected is PromiseReject(e).
func (m *opsMod) rejected(e js.Value) (js.Value, error) {
	p, err := m.r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	return p, m.r.RejectPromise(p, e)
}

// closing is the completion an AsyncIteratorClose under way at fields i, i+1 closes for.
func (m *opsMod) closing(st js.Value, i int) completion {
	return completion{intField(st, i), field0(st, i+1)}
}

func setClosing(st js.Value, i int, c completion) error {
	if err := st.SetInternalFieldNumber(i, float64(c.kind)); err != nil {
		return err
	}
	return st.SetInternalField(i+1, c.v)
}

// pumpClose leaves the pump's loop with c.
func (m *opsMod) pumpClose(p js.Value, c completion) error {
	if err := setClosing(p, ppClosing, c); err != nil {
		return err
	}
	waits, err := m.a.asyncClose(p, ppIter, c, ppClose)
	if err != nil {
		return m.pumpCatchErr(p, err)
	}
	if waits {
		return nil
	}
	if c.kind == compThrow {
		return m.pumpCatch(p, c.v)
	}
	return m.pumpFinally(p)
}

func (m *opsMod) pumpCatchErr(p js.Value, err error) error {
	c, err := thrown(err)
	if err != nil {
		return err
	}
	return m.pumpCatch(p, c.v)
}

// pumpCatch is the pump's catch: the error is queued as a rejected item.
func (m *opsMod) pumpCatch(p, e js.Value) error {
	g := field0(p, ppGen)
	val, err := m.rejected(e)
	if err != nil {
		return err
	}
	if err := m.r.React(val, m.afterItem, m.onCatch, g); err != nil {
		return err
	}
	if err := m.push(g, val); err != nil {
		return err
	}
	return m.pumpFinally(p)
}

func (m *opsMod) pumpFinally(p js.Value) error {
	g := field0(p, ppGen)
	if err := g.SetInternalField(mgDone, m.r.Bool(true)); err != nil {
		return err
	}
	return m.wake(g, mgNext)
}

// filterFn, forEachFn and every's wrapper: async functions over fn, the template's data.

func (m *opsMod) wrapCall(kind int, c js.FunctionCall) (js.Value, error) {
	st, err := m.a.async(m.kWrap, wrFieldsEnd-mFields)
	if err != nil {
		return js.Value{}, err
	}
	p := field0(st, mPromise)
	st.SetInternalFieldNumber(wrKind, float64(kind))
	if err := st.SetInternalField(wrValue, c.Argument(0)); err != nil {
		return js.Value{}, err
	}
	args := c.Arguments
	if kind != wrapEvery {
		args = []js.Value{c.Argument(0), c.Argument(1)}
	}
	res, err := c.Data.Call(js.Value{}, args...)
	if err != nil {
		return p, m.a.endErr(st, err)
	}
	return p, m.a.await(st, res, 1)
}

func (m *opsMod) wrapStep(st js.Value, _ int, ok bool, v js.Value) error {
	if !ok {
		return m.a.end(st, throwing(v))
	}
	switch intField(st, wrKind) {
	case wrapFilter:
		if v.ToBoolean() {
			return m.a.end(st, normal(field0(st, wrValue)))
		}
	case wrapEvery:
		return m.a.end(st, normal(m.r.Bool(!v.ToBoolean())))
	}
	return m.a.end(st, normal(m.kEmpty))
}

// filter

func (m *opsMod) filterOp(c js.FunctionCall) (js.Value, error) {
	return m.filterOf(c.This, c.Argument(0), c.Argument(1))
}

func (m *opsMod) filterOf(stream, fn, options js.Value) (js.Value, error) {
	if err := m.validateFn(fn, "fn"); err != nil {
		return js.Value{}, err
	}
	wrapped, err := m.filterFn.New(fn)
	if err != nil {
		return js.Value{}, err
	}
	return m.mapOf(stream, wrapped, options)
}

// flatMap

func (m *opsMod) flatMapOp(c js.FunctionCall) (js.Value, error) {
	values, err := m.mapOf(c.This, c.Argument(0), c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	g, err := m.a.generator(m.kFlat, fgFieldsEnd-mFields)
	if err != nil {
		return js.Value{}, err
	}
	return g, g.SetInternalField(fgValues, values)
}

func (m *opsMod) flatResume(g js.Value, c completion) error {
	if intField(g, mPhase) == 0 {
		if err := m.a.getAsyncIterator(g, fgOuter, field0(g, fgValues), false); err != nil {
			return m.a.finishErr(g, err)
		}
		return m.flatOuterNext(g)
	}
	return m.flatDelegate(g, c)
}

func (m *opsMod) flatOuterNext(g js.Value) error {
	if err := m.a.iterNext(g, fgOuter, js.Value{}, false, fpOuterNext); err != nil {
		return m.a.finishErr(g, err)
	}
	return nil
}

// flatDelegate is one step of yield* with the completion the generator received.
func (m *opsMod) flatDelegate(g js.Value, c completion) error {
	a := m.a
	switch c.kind {
	case compNormal:
		if err := a.iterNext(g, fgInner, c.v, true, fpInner); err != nil {
			return m.flatCloseErr(g, err)
		}
		return nil
	case compThrow:
		th, ok, err := a.iterMethod(g, fgInner, "throw")
		if err != nil {
			return m.flatCloseErr(g, err)
		}
		if ok {
			if err := a.iterCall(g, fgInner, "throw", th, []js.Value{c.v}, fpInner); err != nil {
				return m.flatCloseErr(g, err)
			}
			return nil
		}
		waits, err := a.asyncClose(g, fgInner, normal(js.Value{}), fpInnerThrowless)
		if err != nil {
			return m.flatCloseErr(g, err)
		}
		if waits {
			return nil
		}
		return m.flatCloseErr(g, m.r.ThrowTypeError("The iterator does not provide a 'throw' method"))
	}
	ret, ok, err := a.iterMethod(g, fgInner, "return")
	if err != nil {
		return m.flatCloseErr(g, err)
	}
	if !ok {
		return a.await(g, c.v, fpReturnAwait)
	}
	if err := a.iterCall(g, fgInner, "return", ret, []js.Value{c.v}, fpInnerReturn); err != nil {
		return m.flatCloseErr(g, err)
	}
	return nil
}

func (m *opsMod) flatStep(g js.Value, phase int, ok bool, v js.Value) error {
	a := m.a
	switch phase {
	case fpOuterNext:
		if !ok {
			return a.finish(g, throwing(v))
		}
		done, val, err := a.iterResult(v, false)
		if err != nil {
			return a.finishErr(g, err)
		}
		if done {
			return a.finish(g, normal(js.Value{}))
		}
		if err := a.getAsyncIterator(g, fgInner, val, true); err != nil {
			return m.flatCloseErr(g, err)
		}
		return m.flatDelegate(g, normal(js.Value{}))
	case fpOuterClose:
		return a.finish(g, a.closed(m.closing(g, fgClosing), ok, v))
	case fpReturnAwait, fpReturnValue:
		if !ok {
			return m.flatClose(g, throwing(v))
		}
		return m.flatClose(g, completion{compReturn, v})
	case fpInnerThrowless:
		if c := a.closed(normal(js.Value{}), ok, v); c.kind == compThrow {
			return m.flatClose(g, c)
		}
		return m.flatCloseErr(g, m.r.ThrowTypeError("The iterator does not provide a 'throw' method"))
	}
	if !ok {
		return m.flatClose(g, throwing(v))
	}
	done, val, err := a.iterResult(v, true)
	if err != nil {
		return m.flatCloseErr(g, err)
	}
	switch {
	case done && phase == fpInnerReturn:
		return a.await(g, val, fpReturnValue)
	case done:
		return m.flatOuterNext(g)
	}
	return a.yieldAwaited(g, val)
}

func (m *opsMod) flatCloseErr(g js.Value, err error) error {
	c, err := thrown(err)
	if err != nil {
		return err
	}
	return m.flatClose(g, c)
}

// flatClose leaves the for await over values with c.
func (m *opsMod) flatClose(g js.Value, c completion) error {
	if err := setClosing(g, fgClosing, c); err != nil {
		return err
	}
	waits, err := m.a.asyncClose(g, fgOuter, c, fpOuterClose)
	if err != nil {
		return m.a.finishErr(g, err)
	}
	if waits {
		return nil
	}
	return m.a.finish(g, c)
}

// drop and take

func (m *opsMod) dropOp(c js.FunctionCall) (js.Value, error) { return m.dropTake(m.kDrop, c) }
func (m *opsMod) takeOp(c js.FunctionCall) (js.Value, error) { return m.dropTake(m.kTake, c) }

func (m *opsMod) dropTake(kind int, c js.FunctionCall) (js.Value, error) {
	options := c.Argument(1)
	if err := m.validateOptions(options); err != nil {
		return js.Value{}, err
	}
	number, err := m.toIntegerOrInfinity(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	g, err := m.a.generator(kind, dgFieldsEnd-mFields)
	if err != nil {
		return js.Value{}, err
	}
	if err := setFields(g, field{dgStream, c.This}, field{dgOptions, options}); err != nil {
		return js.Value{}, err
	}
	return g, g.SetInternalFieldNumber(dgNumber, number)
}

// toIntegerOrInfinity is the operators' coercion of drop's and take's count, Number(v): NaN is 0, a
// negative count out of range, and the rest as it is.
func (m *opsMod) toIntegerOrInfinity(v js.Value) (float64, error) {
	v, err := m.number.Call(js.Value{}, v)
	if err != nil {
		return 0, err
	}
	n, err := v.ToNumber()
	if err != nil {
		return 0, err
	}
	if math.IsNaN(n) {
		return 0, nil
	}
	if n < 0 {
		return 0, errors.OutOfRange(m.r, "number", ">= 0", m.r.Number(n), false)
	}
	return n, nil
}

func (m *opsMod) dropResume(g js.Value, c completion) error {
	if intField(g, mPhase) == 0 {
		ab, _, err := aborted(field0(g, dgOptions))
		if err != nil {
			return m.a.finishErr(g, err)
		}
		if ab {
			c, err := m.abortErrorThrown()
			if err != nil {
				return err
			}
			return m.a.finish(g, c)
		}
		if err := m.a.getAsyncIterator(g, dgIter, field0(g, dgStream), false); err != nil {
			return m.a.finishErr(g, err)
		}
		return m.dropNext(g)
	}
	if c.kind != compNormal {
		return m.dropClose(g, c)
	}
	if intField(g, mKind) == m.kTake {
		return m.takeAfter(g)
	}
	return m.dropNext(g)
}

// takeAfter is take's check once it yielded: at zero it returns.
func (m *opsMod) takeAfter(g js.Value) error {
	if n, _ := g.GetInternalFieldNumber(dgNumber); n <= 0 {
		return m.dropClose(g, completion{compReturn, js.Value{}})
	}
	return m.dropNext(g)
}

func (m *opsMod) dropNext(g js.Value) error {
	if err := m.a.iterNext(g, dgIter, js.Value{}, false, dpNext); err != nil {
		return m.a.finishErr(g, err)
	}
	return nil
}

func (m *opsMod) dropStep(g js.Value, phase int, ok bool, v js.Value) error {
	a := m.a
	if phase == dpClose {
		return a.finish(g, a.closed(m.closing(g, dgClosing), ok, v))
	}
	if !ok {
		return a.finish(g, throwing(v))
	}
	done, val, err := a.iterResult(v, false)
	if err != nil {
		return a.finishErr(g, err)
	}
	if done {
		return a.finish(g, normal(js.Value{}))
	}
	ab, _, err := aborted(field0(g, dgOptions))
	if err == nil && ab {
		var c completion
		if c, err = m.abortErrorThrown(); err != nil {
			return err
		}
		return m.dropClose(g, c)
	}
	if err != nil {
		c, err := thrown(err)
		if err != nil {
			return err
		}
		return m.dropClose(g, c)
	}
	n, _ := g.GetInternalFieldNumber(dgNumber)
	g.SetInternalFieldNumber(dgNumber, n-1)
	if intField(g, mKind) == m.kTake {
		if n > 0 {
			return a.yield(g, val)
		}
		return m.takeAfter(g)
	}
	if n <= 0 {
		return a.yield(g, val)
	}
	return m.dropNext(g)
}

// dropClose leaves the for await with c.
func (m *opsMod) dropClose(g js.Value, c completion) error {
	if err := setClosing(g, dgClosing, c); err != nil {
		return err
	}
	waits, err := m.a.asyncClose(g, dgIter, c, dpClose)
	if err != nil {
		return m.a.finishErr(g, err)
	}
	if waits {
		return nil
	}
	return m.a.finish(g, c)
}

// compose

func (m *opsMod) composeOp(c js.FunctionCall) (js.Value, error) {
	stream, options := c.Argument(0), c.Argument(1)
	if err := m.validateOptions(options); err != nil {
		return js.Value{}, err
	}
	u := m.u
	u.err = nil
	bad := u.isNode(stream) && !u.isWritable(stream).ToBoolean()
	err := u.err
	u.err = nil
	if err != nil {
		return js.Value{}, err
	}
	if bad {
		e, err := m.r.New(m.invalidArgValue, m.u.name("stream"), stream, m.u.name("must be writable"))
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.r.Throw(e)
	}
	composed, err := m.staticCompose.Call(js.Value{}, c.This, stream)
	if err != nil {
		return js.Value{}, err
	}
	s, err := signalOf(options)
	if err != nil || !s.ToBoolean() {
		return composed, err
	}
	if s, err = options.Get("signal"); err != nil {
		return js.Value{}, err
	}
	_, err = m.addAbortSignal.Call(js.Value{}, s, composed)
	return composed, err
}

// The promise operators: async functions over a for await.

// loop starts a for await of st over src, ending the function with what GetIterator throws.
func (m *opsMod) loop(st, src js.Value) (js.Value, error) {
	p := field0(st, mPromise)
	if err := m.a.getAsyncIterator(st, lpIter, src, false); err != nil {
		return p, m.a.endErr(st, err)
	}
	return p, m.loopNext(st)
}

func (m *opsMod) loopNext(st js.Value) error {
	if err := m.a.iterNext(st, lpIter, js.Value{}, false, lpNext); err != nil {
		return m.a.endErr(st, err)
	}
	return nil
}

// loopFn starts an async function of kind, ending it at once with err when its prologue threw.
func (m *opsMod) loopFn(kind int, find bool, options js.Value) (js.Value, error) {
	st, err := m.a.async(kind, lpFieldsEnd-mFields)
	if err != nil {
		return js.Value{}, err
	}
	if err := setFields(st, field{lpFind, m.r.Bool(find)}, field{lpOptions, options}); err != nil {
		return js.Value{}, err
	}
	return st, nil
}

func (m *opsMod) someOp(c js.FunctionCall) (js.Value, error) {
	return m.someOf(c.This, c.Argument(0), c.Argument(1), false)
}

func (m *opsMod) findOp(c js.FunctionCall) (js.Value, error) {
	return m.someOf(c.This, c.Argument(0), c.Argument(1), true)
}

// someOf is some, or find: the first value filter lets through.
func (m *opsMod) someOf(stream, fn, options js.Value, find bool) (js.Value, error) {
	st, err := m.loopFn(m.kSome, find, options)
	if err != nil {
		return js.Value{}, err
	}
	filtered, err := m.filterOf(stream, fn, options)
	if err != nil {
		return field0(st, mPromise), m.a.endErr(st, err)
	}
	return m.loop(st, filtered)
}

func (m *opsMod) forEachOp(c js.FunctionCall) (js.Value, error) {
	fn, options := c.Argument(0), c.Argument(1)
	st, err := m.loopFn(m.kForEach, false, options)
	if err != nil {
		return js.Value{}, err
	}
	p := field0(st, mPromise)
	if err := m.validateFn(fn, "fn"); err != nil {
		return p, m.a.endErr(st, err)
	}
	wrapped, err := m.forEachFn.New(fn)
	if err != nil {
		return js.Value{}, err
	}
	g, err := m.mapOf(c.This, wrapped, options)
	if err != nil {
		return p, m.a.endErr(st, err)
	}
	return m.loop(st, g)
}

func (m *opsMod) toArrayOp(c js.FunctionCall) (js.Value, error) {
	options := c.Argument(0)
	st, err := m.loopFn(m.kToArray, false, options)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.validateOptions(options); err != nil {
		return field0(st, mPromise), m.a.endErr(st, err)
	}
	result, err := m.r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	if err := st.SetInternalField(lpResult, result); err != nil {
		return js.Value{}, err
	}
	return m.loop(st, c.This)
}

func (m *opsMod) loopStep(st js.Value, phase int, ok bool, v js.Value) error {
	a := m.a
	if phase == lpClose {
		return a.end(st, a.closed(m.closing(st, lpClosing), ok, v))
	}
	if !ok {
		return a.end(st, throwing(v))
	}
	done, val, err := a.iterResult(v, false)
	if err != nil {
		return a.endErr(st, err)
	}
	kind := intField(st, mKind)
	find := field0(st, lpFind).ToBoolean()
	if done {
		switch {
		case kind == m.kToArray:
			return a.end(st, normal(field0(st, lpResult)))
		case kind == m.kSome && !find:
			return a.end(st, normal(m.r.Bool(false)))
		}
		return a.end(st, normal(js.Value{}))
	}
	switch kind {
	case m.kSome:
		if !find {
			val = m.r.Bool(true)
		}
		return m.loopClose(st, completion{compReturn, val})
	case m.kToArray:
		ab, s, err := aborted(field0(st, lpOptions))
		if err == nil && ab {
			var reason, e js.Value
			if s, err = field0(st, lpOptions).Get("signal"); err == nil {
				if reason, err = s.Get("reason"); err == nil {
					e, err = m.newAbortError(reason, true)
				}
			}
			if err == nil {
				return m.loopClose(st, throwing(e))
			}
		}
		if err != nil {
			c, err := thrown(err)
			if err != nil {
				return err
			}
			return m.loopClose(st, c)
		}
		if err := field0(st, lpResult).Push(val); err != nil {
			return err
		}
	}
	return m.loopNext(st)
}

// loopClose leaves the for await with c, which then ends the function.
func (m *opsMod) loopClose(st js.Value, c completion) error {
	if err := setClosing(st, lpClosing, c); err != nil {
		return err
	}
	waits, err := m.a.asyncClose(st, lpIter, c, lpClose)
	if err != nil {
		return m.a.endErr(st, err)
	}
	if waits {
		return nil
	}
	return m.a.end(st, c)
}

func (m *opsMod) everyOp(c js.FunctionCall) (js.Value, error) {
	fn := c.Argument(0)
	st, err := m.a.async(m.kEvery, 0)
	if err != nil {
		return js.Value{}, err
	}
	p := field0(st, mPromise)
	if err := m.validateFn(fn, "fn"); err != nil {
		return p, m.a.endErr(st, err)
	}
	wrapped, err := m.everyFn.New(fn)
	if err != nil {
		return js.Value{}, err
	}
	some, err := m.someOf(c.This, wrapped, c.Argument(1), false)
	if err != nil {
		return js.Value{}, err
	}
	return p, m.a.await(st, some, evAwait)
}

func (m *opsMod) everyStep(st js.Value, _ int, ok bool, v js.Value) error {
	if !ok {
		return m.a.end(st, throwing(v))
	}
	return m.a.end(st, normal(m.r.Bool(!v.ToBoolean())))
}

// reduce

func (m *opsMod) reduceOp(c js.FunctionCall) (js.Value, error) {
	r := m.r
	reducer, options := c.Argument(0), c.Argument(2)
	st, err := m.a.async(m.kReduce, rdFieldsEnd-mFields)
	if err != nil {
		return js.Value{}, err
	}
	p := field0(st, mPromise)
	if err := setFields(st, field{rdStream, c.This}, field{rdReducer, reducer}, field{rdValue, c.Argument(1)},
		field{rdOptions, options}, field{rdHasInitial, r.Bool(len(c.Arguments) > 1)}); err != nil {
		return js.Value{}, err
	}
	if err := m.validateFn(reducer, "reducer"); err != nil {
		return p, m.a.endErr(st, err)
	}
	if err := m.validateOptions(options); err != nil {
		return p, m.a.endErr(st, err)
	}
	return p, m.reduceStart(st)
}

func (m *opsMod) reduceStart(st js.Value) error {
	r := m.r
	stream, options := field0(st, rdStream), field0(st, rdOptions)
	ab, _, err := aborted(options)
	if err != nil {
		return m.a.endErr(st, err)
	}
	if ab {
		return m.reduceAborted(st)
	}
	ac, err := r.New(m.abortController)
	if err != nil {
		return m.a.endErr(st, err)
	}
	signal, err := ac.Get("signal")
	if err != nil {
		return m.a.endErr(st, err)
	}
	if err := setFields(st, field{rdAC, ac}, field{rdSignal, signal}); err != nil {
		return err
	}
	if s, err := signalOf(options); err != nil {
		return m.a.endErr(st, err)
	} else if s.ToBoolean() {
		if err := m.listenAbort(stream, options, ac); err != nil {
			return m.a.endErr(st, err)
		}
	}
	if err := m.a.getAsyncIterator(st, rdIter, stream, false); err != nil {
		return m.reduceFinallyErr(st, err)
	}
	return m.reduceNext(st)
}

// listenAbort is options.signal.addEventListener('abort', () => ac.abort(), opts).
func (m *opsMod) listenAbort(stream, options, ac js.Value) error {
	r := m.r
	opts, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := opts.Set("once", true); err != nil {
		return err
	}
	if err := opts.SetKey(m.kWeakHandler, stream); err != nil {
		return err
	}
	if err := opts.SetKey(m.kResistStopPropagation, true); err != nil {
		return err
	}
	fn, err := m.abortFn.New(ac)
	if err != nil {
		return err
	}
	s, err := options.Get("signal")
	if err != nil {
		return err
	}
	_, err = m.invoke(s, "addEventListener", m.u.name("abort"), fn, opts)
	return err
}

// reduceAborted is reduce with its signal aborted before it starts: the stream is destroyed with an
// AbortError, which reduce throws once the stream finished.
func (m *opsMod) reduceAborted(st js.Value) error {
	stream := field0(st, rdStream)
	s, err := field0(st, rdOptions).Get("signal")
	if err != nil {
		return m.a.endErr(st, err)
	}
	reason, err := s.Get("reason")
	if err != nil {
		return m.a.endErr(st, err)
	}
	e, err := m.newAbortError(reason, true)
	if err != nil {
		return m.a.endErr(st, err)
	}
	if err := st.SetInternalField(rdError, e); err != nil {
		return err
	}
	if _, err := m.invoke(stream, "once", m.u.name("error"), m.nop); err != nil {
		return m.a.endErr(st, err)
	}
	d, err := m.invoke(stream, "destroy", e)
	if err != nil {
		return m.a.endErr(st, err)
	}
	f, err := m.finished.Call(js.Value{}, d)
	if err != nil {
		return m.a.endErr(st, err)
	}
	return m.a.await(st, f, rpFinished)
}

func (m *opsMod) reduceNext(st js.Value) error {
	if err := m.a.iterNext(st, rdIter, js.Value{}, false, rpNext); err != nil {
		return m.reduceFinallyErr(st, err)
	}
	return nil
}

func (m *opsMod) reduceStep(st js.Value, phase int, ok bool, v js.Value) error {
	r, a := m.r, m.a
	switch phase {
	case rpFinished:
		if !ok {
			return a.end(st, throwing(v))
		}
		return a.end(st, throwing(field0(st, rdError)))
	case rpClose:
		return m.reduceFinally(st, a.closed(m.closing(st, rdClosing), ok, v))
	case rpReducer:
		if !ok {
			return m.reduceClose(st, throwing(v))
		}
		if err := st.SetInternalField(rdValue, v); err != nil {
			return err
		}
		return m.reduceNext(st)
	}
	if !ok {
		return m.reduceFinally(st, throwing(v))
	}
	done, val, err := a.iterResult(v, false)
	if err != nil {
		return m.reduceFinallyErr(st, err)
	}
	if done {
		if !field0(st, rdGotAny).ToBoolean() && !field0(st, rdHasInitial).ToBoolean() {
			e, err := m.reduceAwareError(js.Value{})
			if err != nil {
				return m.reduceFinallyErr(st, err)
			}
			return m.reduceFinally(st, throwing(e))
		}
		return m.reduceFinally(st, normal(js.Value{}))
	}
	if err := st.SetInternalField(rdGotAny, r.Bool(true)); err != nil {
		return err
	}
	ab, _, err := aborted(field0(st, rdOptions))
	if err == nil && ab {
		var c completion
		if c, err = m.abortErrorThrown(); err != nil {
			return err
		}
		return m.reduceClose(st, c)
	}
	if err != nil {
		c, err := thrown(err)
		if err != nil {
			return err
		}
		return m.reduceClose(st, c)
	}
	if !field0(st, rdHasInitial).ToBoolean() {
		if err := setFields(st, field{rdValue, val}, field{rdHasInitial, r.Bool(true)}); err != nil {
			return err
		}
		return m.reduceNext(st)
	}
	opts, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := opts.Set("signal", field0(st, rdSignal)); err != nil {
		return err
	}
	res, err := field0(st, rdReducer).Call(js.Value{}, field0(st, rdValue), val, opts)
	if err != nil {
		c, err := thrown(err)
		if err != nil {
			return err
		}
		return m.reduceClose(st, c)
	}
	return a.await(st, res, rpReducer)
}

// reduceClose leaves the for await with c.
func (m *opsMod) reduceClose(st js.Value, c completion) error {
	if err := setClosing(st, rdClosing, c); err != nil {
		return err
	}
	waits, err := m.a.asyncClose(st, rdIter, c, rpClose)
	if err != nil {
		return m.reduceFinallyErr(st, err)
	}
	if waits {
		return nil
	}
	return m.reduceFinally(st, c)
}

func (m *opsMod) reduceFinallyErr(st js.Value, err error) error {
	c, err := thrown(err)
	if err != nil {
		return err
	}
	return m.reduceFinally(st, c)
}

// reduceFinally is reduce's finally, ac.abort(); then it returns the value, or throws c.
func (m *opsMod) reduceFinally(st js.Value, c completion) error {
	if _, err := m.invoke(field0(st, rdAC), "abort"); err != nil {
		return m.a.endErr(st, err)
	}
	if c.kind == compThrow {
		return m.a.end(st, c)
	}
	return m.a.end(st, normal(field0(st, rdValue)))
}

func loadOperators(r *js.Runtime, module js.Value) error {
	m, err := opsOf(r)
	if err != nil {
		return err
	}
	exports, err := module.Get("exports")
	if err != nil {
		return err
	}
	for _, set := range []struct {
		name string
		ops  []struct {
			name   string
			length int
			fn     js.Func
		}
	}{
		{"streamReturningOperators", []struct {
			name   string
			length int
			fn     js.Func
		}{
			{"drop", 1, m.dropOp},
			{"filter", 2, m.filterOp},
			{"flatMap", 2, m.flatMapOp},
			{"map", 2, m.mapOp},
			{"take", 1, m.takeOp},
			{"compose", 2, m.composeOp},
		}},
		{"promiseReturningOperators", []struct {
			name   string
			length int
			fn     js.Func
		}{
			{"every", 1, m.everyOp},
			{"forEach", 2, m.forEachOp},
			{"reduce", 3, m.reduceOp},
			{"toArray", 1, m.toArrayOp},
			{"some", 1, m.someOp},
			{"find", 2, m.findOp},
		}},
	} {
		obj, err := r.NewObject()
		if err != nil {
			return err
		}
		for _, op := range set.ops {
			f, err := r.NewScopedMethod(op.name, op.length, op.fn)
			if err != nil {
				return err
			}
			if err := obj.Set(op.name, f); err != nil {
				return err
			}
		}
		if err := exports.Set(set.name, obj); err != nil {
			return err
		}
	}
	return nil
}

func init() { builtin.RegisterInternal("internal/streams/operators", loadOperators) }
