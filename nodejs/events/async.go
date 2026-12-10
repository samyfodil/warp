package events

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/nodeutil"
)

// events.once and events.on. Their closures are node's per call; here each is one host function
// bound over a per-call state object (which holds every JS value), renamed as node's are.

// named binds fn over state and gives the result node's name for the closure it stands for.
func (m *mod) named(fn js.Value, name string, length int, state ...js.Value) (js.Value, error) {
	b, err := m.r.Bind(fn, length, state...)
	if err != nil {
		return js.Value{}, err
	}
	return b, b.DefineDataProperty("name", m.val(name), false, false, true)
}

// shared is a host function made once per runtime for one closure role.
func (m *mod) shared(key string, f js.Func) (js.Value, error) {
	if m.closures == nil {
		m.closures = map[string]js.Value{}
	}
	if v, ok := m.closures[key]; ok {
		return v, nil
	}
	v, err := m.r.NewMethod("", 0, f)
	if err != nil {
		return js.Value{}, err
	}
	m.closures[key] = v.Keep()
	return v, nil
}

func (m *mod) abortError(signal js.Value) (js.Value, error) {
	r := m.r
	ctor, err := m.internal("internal/errors", "AbortError")
	if err != nil {
		return js.Value{}, err
	}
	opts, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	cause := js.Value{}
	if !signal.IsNullish() {
		if cause, err = m.get(signal, "reason"); err != nil {
			return js.Value{}, err
		}
	}
	if err := opts.Set("cause", cause); err != nil {
		return js.Value{}, err
	}
	return r.New(ctor, js.Value{}, opts)
}

func (m *mod) removeAgnostic(emitter, name, listener, flags js.Value) error {
	r := m.r
	rl, err := goutil.Get(r, emitter, m.val("removeListener"))
	if err != nil {
		return err
	}
	if rl.IsFunction() {
		_, err := rl.Call(emitter, name, listener)
		return err
	}
	rel, err := goutil.Get(r, emitter, m.val("removeEventListener"))
	if err != nil {
		return err
	}
	if rel.IsFunction() {
		_, err := rel.Call(emitter, name, listener, flags)
		return err
	}
	return errors.ArgType(r, "emitter", []string{"EventEmitter"}, emitter)
}

func (m *mod) addAgnostic(emitter, name, listener, flags js.Value) error {
	r := m.r
	on, err := goutil.Get(r, emitter, m.val("on"))
	if err != nil {
		return err
	}
	if on.IsFunction() {
		once := false
		if !flags.IsNullish() {
			v, err := m.get(flags, "once")
			if err != nil {
				return err
			}
			once = v.ToBoolean()
		}
		if once {
			_, err := m.call(emitter, "once", name, listener)
			return err
		}
		_, err := m.call(emitter, "on", name, listener)
		return err
	}
	ael, err := goutil.Get(r, emitter, m.val("addEventListener"))
	if err != nil {
		return err
	}
	if ael.IsFunction() {
		_, err := ael.Call(emitter, name, listener, flags)
		return err
	}
	return errors.ArgType(r, "emitter", []string{"EventEmitter"}, emitter)
}

// onceOpts is { __proto__: null, once: true, [kResistStopPropagation]: true }.
func (m *mod) onceOpts() (js.Value, error) {
	o, err := m.newEvents()
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("once", true); err != nil {
		return js.Value{}, err
	}
	resist, err := m.internal("internal/event_target", "kResistStopPropagation")
	if err != nil {
		return js.Value{}, err
	}
	return o, o.SetKey(resist, m.val(true))
}

// settle runs body as the async function it stands for: its throw rejects the returned promise.
func (m *mod) settle(body func() (js.Value, error)) (js.Value, error) {
	r := m.r
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	v, err := body()
	if err != nil {
		ex, ok := err.(*js.Exception)
		if !ok {
			return js.Value{}, err
		}
		return p, r.RejectPromise(p, ex.Value())
	}
	return p, r.ResolvePromise(p, v)
}

// onceStatic is events.once(emitter, name, options).
func (m *mod) onceStatic(call js.FunctionCall) (js.Value, error) {
	r := m.r
	emitter, name, options := call.Argument(0), call.Argument(1), call.Argument(2)
	return m.settle(func() (js.Value, error) {
		if options.IsUndefined() {
			var err error
			if options, err = m.emptyObject(); err != nil {
				return js.Value{}, err
			}
		}
		if err := errors.ValidateObject(r, options, "options", 0); err != nil {
			return js.Value{}, err
		}
		signal, err := m.get(options, "signal")
		if err != nil {
			return js.Value{}, err
		}
		if err := errors.ValidateAbortSignal(r, signal, "options.signal"); err != nil {
			return js.Value{}, err
		}
		if !signal.IsNullish() {
			aborted, err := m.get(signal, "aborted")
			if err != nil {
				return js.Value{}, err
			}
			if aborted.ToBoolean() {
				e, err := m.abortError(signal)
				if err != nil {
					return js.Value{}, err
				}
				return js.Value{}, r.Throw(e)
			}
		}
		promise, err := r.NewPendingPromise()
		if err != nil {
			return js.Value{}, err
		}
		state, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		for _, kv := range []struct {
			k string
			v js.Value
		}{{"emitter", emitter}, {"name", name}, {"signal", signal}, {"promise", promise}} {
			if err := state.Set(kv.k, kv.v); err != nil {
				return js.Value{}, err
			}
		}
		errorFn, err := m.shared("once.errorListener", m.onceErrorListener)
		if err != nil {
			return js.Value{}, err
		}
		resolveFn, err := m.shared("once.resolver", m.onceResolver)
		if err != nil {
			return js.Value{}, err
		}
		abortFn, err := m.shared("once.abortListener", m.onceAbortListener)
		if err != nil {
			return js.Value{}, err
		}
		errorListener, err := m.named(errorFn, "errorListener", 1, state)
		if err != nil {
			return js.Value{}, err
		}
		resolver, err := m.named(resolveFn, "resolver", 0, state)
		if err != nil {
			return js.Value{}, err
		}
		abortListener, err := m.named(abortFn, "abortListener", 0, state)
		if err != nil {
			return js.Value{}, err
		}
		for _, kv := range []struct {
			k string
			v js.Value
		}{{"errorListener", errorListener}, {"resolver", resolver}, {"abortListener", abortListener}} {
			if err := state.Set(kv.k, kv.v); err != nil {
				return js.Value{}, err
			}
		}
		opts, err := m.onceOpts()
		if err != nil {
			return js.Value{}, err
		}
		if err := m.addAgnostic(emitter, name, resolver, opts); err != nil {
			return js.Value{}, err
		}
		if !isErrorType(name) {
			once, err := goutil.Get(r, emitter, m.val("once"))
			if err != nil {
				return js.Value{}, err
			}
			if once.IsFunction() {
				if _, err := once.Call(emitter, m.val("error"), errorListener); err != nil {
					return js.Value{}, err
				}
			}
		}
		if !signal.IsNullish() {
			opts, err := m.onceOpts()
			if err != nil {
				return js.Value{}, err
			}
			if err := m.addAgnostic(signal, m.val("abort"), abortListener, opts); err != nil {
				return js.Value{}, err
			}
		}
		return promise, nil
	})
}

func (m *mod) stateField(state js.Value, names ...string) ([]js.Value, error) {
	out := make([]js.Value, len(names))
	for i, n := range names {
		v, err := state.Get(n)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func (m *mod) onceErrorListener(call js.FunctionCall) (js.Value, error) {
	state, er := call.Argument(0), call.Argument(1)
	f, err := m.stateField(state, "emitter", "name", "resolver", "signal", "abortListener", "promise")
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.call(f[0], "removeListener", f[1], f[2]); err != nil {
		return js.Value{}, err
	}
	if !f[3].IsNullish() {
		if err := m.removeAgnostic(f[3], m.val("abort"), f[4], js.Value{}); err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, m.r.RejectPromise(f[5], er)
}

func (m *mod) onceResolver(call js.FunctionCall) (js.Value, error) {
	r := m.r
	state := call.Argument(0)
	f, err := m.stateField(state, "emitter", "errorListener", "signal", "abortListener", "promise")
	if err != nil {
		return js.Value{}, err
	}
	rl, err := goutil.Get(r, f[0], m.val("removeListener"))
	if err != nil {
		return js.Value{}, err
	}
	if rl.IsFunction() {
		if _, err := m.call(f[0], "removeListener", m.val("error"), f[1]); err != nil {
			return js.Value{}, err
		}
	}
	if !f[2].IsNullish() {
		if err := m.removeAgnostic(f[2], m.val("abort"), f[3], js.Value{}); err != nil {
			return js.Value{}, err
		}
	}
	args, err := r.NewArray(call.Arguments[1:]...)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, r.ResolvePromise(f[4], args)
}

func (m *mod) onceAbortListener(call js.FunctionCall) (js.Value, error) {
	state := call.Argument(0)
	f, err := m.stateField(state, "emitter", "name", "resolver", "errorListener", "signal", "promise")
	if err != nil {
		return js.Value{}, err
	}
	if err := m.removeAgnostic(f[0], f[1], f[2], js.Value{}); err != nil {
		return js.Value{}, err
	}
	if err := m.removeAgnostic(f[0], m.val("error"), f[3], js.Value{}); err != nil {
		return js.Value{}, err
	}
	e, err := m.abortError(f[4])
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.r.RejectPromise(f[5], e)
}

func (m *mod) emptyObject() (js.Value, error) { return m.internal("internal/util", "kEmptyObject") }

// onState is an events.on iterator's scalar state; its JS values are on its state object.
type onState struct {
	size, low, high  float64
	paused, finished bool
	hasError         bool
}

func (m *mod) onStateOf(state js.Value) *onState {
	d, _ := m.r.HostData(state)
	s, _ := d.(*onState)
	return s
}

func (m *mod) iterResult(value js.Value, done bool) (js.Value, error) {
	o, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("value", value); err != nil {
		return js.Value{}, err
	}
	return o, o.Set("done", done)
}

func (m *mod) resolved(v js.Value) (js.Value, error) {
	p, err := m.r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	return p, m.r.ResolvePromise(p, v)
}

// watermark reads options[a] ?? options[b] ?? def.
func (m *mod) watermark(options js.Value, a, b string, def float64) (js.Value, error) {
	v, err := m.get(options, a)
	if err != nil || !v.IsNullish() {
		return v, err
	}
	if v, err = m.get(options, b); err != nil || !v.IsNullish() {
		return v, err
	}
	return m.val(def), nil
}

// onStatic is events.on(emitter, event, options).
func (m *mod) onStatic(call js.FunctionCall) (js.Value, error) {
	r := m.r
	emitter, event, options := call.Argument(0), call.Argument(1), call.Argument(2)
	if options.IsUndefined() {
		var err error
		if options, err = m.emptyObject(); err != nil {
			return js.Value{}, err
		}
	}
	if err := errors.ValidateObject(r, options, "options", 0); err != nil {
		return js.Value{}, err
	}
	signal, err := m.get(options, "signal")
	if err != nil {
		return js.Value{}, err
	}
	if err := errors.ValidateAbortSignal(r, signal, "options.signal"); err != nil {
		return js.Value{}, err
	}
	if !signal.IsNullish() {
		aborted, err := m.get(signal, "aborted")
		if err != nil {
			return js.Value{}, err
		}
		if aborted.ToBoolean() {
			e, err := m.abortError(signal)
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, r.Throw(e)
		}
	}
	high, err := m.watermark(options, "highWaterMark", "highWatermark", maxSafeInteger)
	if err != nil {
		return js.Value{}, err
	}
	if err := errors.ValidateIntegerIn(r, high, "options.highWaterMark", 1, maxSafeInteger); err != nil {
		return js.Value{}, err
	}
	low, err := m.watermark(options, "lowWaterMark", "lowWatermark", 1)
	if err != nil {
		return js.Value{}, err
	}
	if err := errors.ValidateIntegerIn(r, low, "options.lowWaterMark", 1, maxSafeInteger); err != nil {
		return js.Value{}, err
	}
	st := &onState{}
	st.high, _ = high.ToNumber()
	st.low, _ = low.ToNumber()
	state, err := r.NewHostObject(m.val(nil), st)
	if err != nil {
		return js.Value{}, err
	}
	events, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	promises, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	listeners, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		k string
		v js.Value
	}{{"emitter", emitter}, {"events", events}, {"promises", promises}, {"listeners", listeners}, {"signal", signal}} {
		if err := state.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}

	iterProto, err := r.Intrinsic("AsyncIteratorPrototype")
	if err != nil {
		return js.Value{}, err
	}
	iterator, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, mth := range []struct {
		key, name string
		length    int
		fn        js.Func
	}{
		{"next", "next", 0, m.onNext}, {"return", "return", 0, m.onReturn}, {"throw", "throw", 1, m.onThrow},
	} {
		fn, err := m.shared("on."+mth.key, mth.fn)
		if err != nil {
			return js.Value{}, err
		}
		b, err := m.named(fn, mth.name, mth.length, state)
		if err != nil {
			return js.Value{}, err
		}
		if err := iterator.Set(mth.key, b); err != nil {
			return js.Value{}, err
		}
	}
	asyncIterSym, err := r.Symbol("asyncIterator")
	if err != nil {
		return js.Value{}, err
	}
	self, err := r.NewMethod("[Symbol.asyncIterator]", 0, func(call js.FunctionCall) (js.Value, error) { return call.This, nil })
	if err != nil {
		return js.Value{}, err
	}
	if err := iterator.SetKey(asyncIterSym, self); err != nil {
		return js.Value{}, err
	}
	wm, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, g := range []struct {
		key string
		fn  js.Func
	}{
		{"size", func(c js.FunctionCall) (js.Value, error) { return m.val(m.onStateOf(c.Argument(0)).size), nil }},
		{"low", func(c js.FunctionCall) (js.Value, error) { return m.val(m.onStateOf(c.Argument(0)).low), nil }},
		{"high", func(c js.FunctionCall) (js.Value, error) { return m.val(m.onStateOf(c.Argument(0)).high), nil }},
		{"isPaused", func(c js.FunctionCall) (js.Value, error) { return m.val(m.onStateOf(c.Argument(0)).paused), nil }},
	} {
		fn, err := m.shared("on.watermark."+g.key, g.fn)
		if err != nil {
			return js.Value{}, err
		}
		getter, err := m.named(fn, "get "+g.key, 0, state)
		if err != nil {
			return js.Value{}, err
		}
		if err := wm.DefineAccessorProperty(g.key, getter, js.Value{}, true, true); err != nil {
			return js.Value{}, err
		}
	}
	if err := iterator.SetKey(m.kWatermarkData, wm); err != nil {
		return js.Value{}, err
	}
	if err := iterator.SetPrototype(iterProto); err != nil {
		return js.Value{}, err
	}

	firstParam, err := m.internal("internal/events/symbols", "kFirstEventParam")
	if err != nil {
		return js.Value{}, err
	}
	useFirst, err := options.GetKey(firstParam)
	if err != nil {
		return js.Value{}, err
	}
	handlerFn, err := m.shared("on.eventHandler", m.onEventHandler)
	if err != nil {
		return js.Value{}, err
	}
	var handler js.Value
	if useFirst.ToBoolean() {
		handler, err = m.named(handlerFn, "eventHandler", 1, state)
	} else {
		spreadFn, ferr := m.shared("on.eventHandlerArgs", m.onEventHandlerArgs)
		if ferr != nil {
			return js.Value{}, ferr
		}
		handler, err = m.named(spreadFn, "", 0, state)
	}
	if err != nil {
		return js.Value{}, err
	}
	if err := m.onAddListener(state, emitter, event, handler); err != nil {
		return js.Value{}, err
	}
	errFn, err := m.shared("on.errorHandler", m.onErrorHandler)
	if err != nil {
		return js.Value{}, err
	}
	errorHandler, err := m.named(errFn, "errorHandler", 1, state)
	if err != nil {
		return js.Value{}, err
	}
	if err := state.Set("errorHandler", errorHandler); err != nil {
		return js.Value{}, err
	}
	if !isErrorType(event) {
		on, err := goutil.Get(r, emitter, m.val("on"))
		if err != nil {
			return js.Value{}, err
		}
		if on.IsFunction() {
			if err := m.onAddListener(state, emitter, m.val("error"), errorHandler); err != nil {
				return js.Value{}, err
			}
		}
	}
	closeFn, err := m.shared("on.closeHandler", m.onCloseHandler)
	if err != nil {
		return js.Value{}, err
	}
	closeHandler, err := m.named(closeFn, "closeHandler", 0, state)
	if err != nil {
		return js.Value{}, err
	}
	closeEvents, err := m.get(options, "close")
	if err != nil {
		return js.Value{}, err
	}
	if !closeEvents.IsNullish() {
		lv, err := m.get(closeEvents, "length")
		if err != nil {
			return js.Value{}, err
		}
		if lv.ToBoolean() {
			n, _ := lv.ToNumber()
			for i := 0; i < int(n); i++ {
				ev, err := goutil.Get(r, closeEvents, m.val(i))
				if err != nil {
					return js.Value{}, err
				}
				if err := m.onAddListener(state, emitter, ev, closeHandler); err != nil {
					return js.Value{}, err
				}
			}
		}
	}
	if signal.ToBoolean() {
		abortFn, err := m.shared("on.abortListener", m.onAbortListener)
		if err != nil {
			return js.Value{}, err
		}
		abortListener, err := m.named(abortFn, "abortListener", 0, state)
		if err != nil {
			return js.Value{}, err
		}
		al, err := abortListenerOf(r)
		if err != nil {
			return js.Value{}, err
		}
		add := al.fn
		disposable, err := add.Call(js.Value{}, signal, abortListener)
		if err != nil {
			return js.Value{}, err
		}
		if err := state.Set("disposable", disposable); err != nil {
			return js.Value{}, err
		}
	}
	return iterator, nil
}

const maxSafeInteger = 1<<53 - 1

func (m *mod) onAddListener(state, emitter, event, handler js.Value) error {
	if err := m.addAgnostic(emitter, event, handler, js.Value{}); err != nil {
		return err
	}
	listeners, err := state.Get("listeners")
	if err != nil {
		return err
	}
	entry, err := m.r.NewArray(emitter, event, handler, js.Value{})
	if err != nil {
		return err
	}
	_, err = m.call(listeners, "push", entry)
	return err
}

func (m *mod) onNext(call js.FunctionCall) (js.Value, error) {
	r := m.r
	state := call.Argument(0)
	st := m.onStateOf(state)
	if st.size > 0 {
		events, err := state.Get("events")
		if err != nil {
			return js.Value{}, err
		}
		value, err := m.call(events, "shift")
		if err != nil {
			return js.Value{}, err
		}
		st.size--
		if st.paused && st.size < st.low {
			emitter, err := state.Get("emitter")
			if err != nil {
				return js.Value{}, err
			}
			if _, err := m.call(emitter, "resume"); err != nil {
				return js.Value{}, err
			}
			st.paused = false
		}
		res, err := m.iterResult(value, false)
		if err != nil {
			return js.Value{}, err
		}
		return m.resolved(res)
	}
	if st.hasError {
		er, err := state.Get("error")
		if err != nil {
			return js.Value{}, err
		}
		p, err := r.NewPendingPromise()
		if err != nil {
			return js.Value{}, err
		}
		if err := r.RejectPromise(p, er); err != nil {
			return js.Value{}, err
		}
		st.hasError = false
		return p, state.Set("error", nil)
	}
	if st.finished {
		return m.closeHandler(state)
	}
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	promises, err := state.Get("promises")
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.call(promises, "push", p)
	return p, err
}

func (m *mod) onReturn(call js.FunctionCall) (js.Value, error) {
	return m.closeHandler(call.Argument(0))
}

func (m *mod) onThrow(call js.FunctionCall) (js.Value, error) {
	r := m.r
	state, er := call.Argument(0), call.Argument(1)
	errorCtor, err := nodeutil.Error(r)
	if err != nil {
		return js.Value{}, err
	}
	isErr := false
	if er.ToBoolean() {
		if isErr, err = r.InstanceOf(er, errorCtor); err != nil {
			return js.Value{}, err
		}
	}
	if !isErr {
		return js.Value{}, errors.ArgType(r, "EventEmitter.AsyncIterator", []string{"Error"}, er)
	}
	return js.Value{}, m.errorHandler(state, er)
}

func (m *mod) shiftPromise(state js.Value) (js.Value, bool, error) {
	promises, err := state.Get("promises")
	if err != nil {
		return js.Value{}, false, err
	}
	lv, err := promises.Get("length")
	if err != nil {
		return js.Value{}, false, err
	}
	if n, _ := lv.ToNumber(); n == 0 {
		return js.Value{}, false, nil
	}
	p, err := m.call(promises, "shift")
	return p, true, err
}

func (m *mod) eventHandler(state, value js.Value) error {
	st := m.onStateOf(state)
	p, ok, err := m.shiftPromise(state)
	if err != nil {
		return err
	}
	if ok {
		res, err := m.iterResult(value, false)
		if err != nil {
			return err
		}
		return m.r.ResolvePromise(p, res)
	}
	st.size++
	if !st.paused && st.size > st.high {
		st.paused = true
		emitter, err := state.Get("emitter")
		if err != nil {
			return err
		}
		if _, err := m.call(emitter, "pause"); err != nil {
			return err
		}
	}
	events, err := state.Get("events")
	if err != nil {
		return err
	}
	_, err = m.call(events, "push", value)
	return err
}

func (m *mod) onEventHandler(call js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.eventHandler(call.Argument(0), call.Argument(1))
}

func (m *mod) onEventHandlerArgs(call js.FunctionCall) (js.Value, error) {
	args, err := m.r.NewArray(call.Arguments[1:]...)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.eventHandler(call.Argument(0), args)
}

func (m *mod) errorHandler(state, er js.Value) error {
	st := m.onStateOf(state)
	p, ok, err := m.shiftPromise(state)
	if err != nil {
		return err
	}
	if ok {
		if err := m.r.RejectPromise(p, er); err != nil {
			return err
		}
	} else {
		st.hasError = true
		if err := state.Set("error", er); err != nil {
			return err
		}
	}
	_, err = m.closeHandler(state)
	return err
}

func (m *mod) onErrorHandler(call js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.errorHandler(call.Argument(0), call.Argument(1))
}

func (m *mod) onAbortListener(call js.FunctionCall) (js.Value, error) {
	state := call.Argument(0)
	signal, err := state.Get("signal")
	if err != nil {
		return js.Value{}, err
	}
	e, err := m.abortError(signal)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.errorHandler(state, e)
}

func (m *mod) onCloseHandler(call js.FunctionCall) (js.Value, error) {
	return m.closeHandler(call.Argument(0))
}

// closeHandler is on()'s: stop listening, and settle every waiting next() as done.
func (m *mod) closeHandler(state js.Value) (js.Value, error) {
	r := m.r
	st := m.onStateOf(state)
	disposable, err := state.Get("disposable")
	if err != nil {
		return js.Value{}, err
	}
	if !disposable.IsNullish() {
		dispose, err := r.Symbol("dispose")
		if err != nil {
			return js.Value{}, err
		}
		f, err := disposable.GetKey(dispose)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := f.Call(disposable); err != nil {
			return js.Value{}, err
		}
	}
	listeners, err := state.Get("listeners")
	if err != nil {
		return js.Value{}, err
	}
	for {
		lv, err := listeners.Get("length")
		if err != nil {
			return js.Value{}, err
		}
		if n, _ := lv.ToNumber(); n == 0 {
			break
		}
		entry, err := m.call(listeners, "pop")
		if err != nil {
			return js.Value{}, err
		}
		f, err := m.arrayClone(entry, nil)
		if err != nil {
			return js.Value{}, err
		}
		for len(f) < 4 {
			f = append(f, js.Value{})
		}
		if err := m.removeAgnostic(f[0], f[1], f[2], f[3]); err != nil {
			return js.Value{}, err
		}
	}
	st.finished = true
	done, err := m.iterResult(js.Value{}, true)
	if err != nil {
		return js.Value{}, err
	}
	for {
		p, ok, err := m.shiftPromise(state)
		if err != nil {
			return js.Value{}, err
		}
		if !ok {
			break
		}
		if err := r.ResolvePromise(p, done); err != nil {
			return js.Value{}, err
		}
	}
	return m.resolved(done)
}
