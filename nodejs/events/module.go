package events

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

type method struct {
	name   string
	length int
	fn     js.Func
}

// fn is one of node's function expressions or declarations: constructible, with a prototype. It is
// scoped: the emitter's state is in its JS objects, and what the module keeps in Go it keeps.
func (m *mod) fn(name string, length int, f js.Func) (js.Value, error) {
	return goutil.LentFunction(m.r, name, length, f)
}

type modKey struct{}

// Emit is emitter.emit(args...). When emitter's emit is EventEmitter.prototype.emit it runs with no
// JS call in between; any other emit is called as a function.
func Emit(r *js.Runtime, emitter js.Value, args ...js.Value) (js.Value, error) {
	e := Of(r)
	return e.Emit(emitter, args...)
}

// An Emitter is the events module of one runtime, found once by a Go caller that emits often.
type Emitter struct {
	r *js.Runtime
	m *mod
}

// Of is r's events module; one found before the module loads finds it on its first Emit.
func Of(r *js.Runtime) Emitter {
	m, _ := r.Data(modKey{}).(*mod)
	return Emitter{r, m}
}

// Emit is emitter.emit(args...), as the package's Emit.
func (e *Emitter) Emit(emitter js.Value, args ...js.Value) (js.Value, error) {
	if e.m == nil {
		if e.m, _ = e.r.Data(modKey{}).(*mod); e.m == nil {
			f, err := emitter.Get("emit")
			if err != nil {
				return js.Value{}, err
			}
			return f.Call(emitter, args...)
		}
	}
	f, err := emitter.GetProp(e.m.emitKey)
	if err != nil {
		return js.Value{}, err
	}
	if f.StrictEquals(e.m.emit) {
		return e.m.emitImpl(js.FunctionCall{This: emitter, Arguments: args})
	}
	return f.Call(emitter, args...)
}

// InstanceSymbols are the symbol keys of the own properties EventEmitter.call(this) gives an emitter,
// in the order it adds them: kShapeMode, then kCapture. ok is false before the module loads.
func InstanceSymbols(r *js.Runtime) (shapeMode, capture js.Value, ok bool) {
	m, ok := r.Data(modKey{}).(*mod)
	if !ok {
		return js.Value{}, js.Value{}, false
	}
	return m.kShapeMode, m.kCapture, true
}

// Method is the Go body of f when f is EventEmitter or one of EventEmitter.prototype's methods, for
// a Go caller that holds f and calls it with no JS call in between (EventEmitter's body is
// EventEmitter.call(this, opts), not new EventEmitter).
func Method(r *js.Runtime, f js.Value) (js.Func, bool) {
	if m, ok := r.Data(modKey{}).(*mod); ok {
		if f.StrictEquals(m.ctor) {
			return m.ctorFn, true
		}
		for _, pm := range m.methods {
			if f.StrictEquals(pm.v) {
				return pm.fn, true
			}
		}
	}
	return nil, false
}

// addMethod records f, the method of EventEmitter.prototype named name, with its Go body fn.
func (m *mod) addMethod(name string, f js.Value, fn js.Func) {
	pm := &protoMethod{f.Keep(), fn}
	m.methods = append(m.methods, pm)
	m.byName[name] = pm
}

func Require(r *js.Runtime, module js.Value) error {
	m := &mod{r: r, defaultMaxListeners: js.Value{}, byName: map[string]*protoMethod{}}
	var err error
	if m.emitKey, err = r.PropKey("emit"); err != nil {
		return err
	}
	if err := m.makeKeys(); err != nil {
		return err
	}
	if m.null, err = r.ToValue(nil); err != nil {
		return err
	}
	r.SetData(modKey{}, m)
	m.defaultMaxListeners, err = r.ToValue(10)
	if err != nil {
		return err
	}
	for _, s := range []struct {
		dst  *js.Value
		desc string
		reg  bool
	}{
		{&m.kRejection, "nodejs.rejection", true}, {&m.kWatermarkData, "nodejs.watermarkData", true},
		{&m.kCapture, "kCapture", false}, {&m.kErrorMonitor, "events.errorMonitor", false},
		{&m.kShapeMode, "shapeMode", false}, {&m.kMaxEventTargetListeners, "events.maxEventTargetListeners", false},
		{&m.kMaxEventTargetListenersWarned, "events.maxEventTargetListenersWarned", false},
	} {
		if s.reg {
			symbolFor, err := goutil.Global(r, "Symbol", "for")
			if err != nil {
				return err
			}
			if *s.dst, err = symbolFor.Call(js.Value{}, m.val(s.desc)); err != nil {
				return err
			}
			continue
		}
		if *s.dst, err = r.NewSymbol(s.desc); err != nil {
			return err
		}
	}

	m.ctorFn = func(call js.FunctionCall) (js.Value, error) {
		init, err := m.ctor.GetProp(m.k.init)
		if err != nil {
			return js.Value{}, err
		}
		f, err := m.getk(init, m.k.call)
		if err != nil {
			return js.Value{}, err
		}
		if !f.IsFunction() {
			return js.Value{}, m.r.ThrowTypeError("call is not a function")
		}
		if init.StrictEquals(m.initFn) && f.StrictEquals(m.fnCall) {
			return js.Value{}, m.init(call.This, call.Argument(0))
		}
		_, err = f.Call(init, call.This, call.Argument(0))
		return js.Value{}, err
	}
	if m.ctor, err = r.NewScopedConstructor("EventEmitter", m.ctorFn); err != nil {
		return err
	}
	if err := m.ctor.DefineDataProperty("length", m.val(1), false, false, true); err != nil {
		return err
	}
	if m.proto, err = m.ctor.Get("prototype"); err != nil {
		return err
	}
	if m.onceWrapper, err = m.fn("onceWrapper", 0, m.onceWrapperImpl); err != nil {
		return err
	}
	if m.enhanceStackTrace, err = m.fn("enhanceStackTrace", 2, m.enhanceStackTraceImpl); err != nil {
		return err
	}
	if m.emitRejection, err = m.fn("emitUnhandledRejectionOrErr", 4, m.emitUnhandledRejectionOrErr); err != nil {
		return err
	}
	if m.catchRejection, err = r.NewFunction("", m.rejected); err != nil {
		return err
	}
	if m.listenerCount, err = m.fn("listenerCount", 2, m.listenerCountImpl); err != nil {
		return err
	}

	al, err := abortListenerOf(r)
	if err != nil {
		return err
	}
	abortListener := al.fn
	once, err := r.NewMethod("once", 2, m.onceStatic)
	if err != nil {
		return err
	}
	// node's once is an async function: it inherits from AsyncFunction.prototype.
	asyncFunctionProto, err := r.Intrinsic("AsyncFunctionPrototype")
	if err != nil {
		return err
	}
	if err := once.SetPrototype(asyncFunctionProto); err != nil {
		return err
	}
	on, err := m.fn("on", 2, m.onStatic)
	if err != nil {
		return err
	}
	getEventListeners, err := m.fn("getEventListeners", 2, m.getEventListeners)
	if err != nil {
		return err
	}
	getMaxListeners, err := m.fn("getMaxListeners", 1, m.getMaxListeners)
	if err != nil {
		return err
	}
	ctor := m.ctor
	for _, kv := range []struct {
		k string
		v js.Value
	}{{"addAbortListener", abortListener}, {"once", once}, {"on", on}, {"getEventListeners", getEventListeners},
		{"getMaxListeners", getMaxListeners}, {"EventEmitter", ctor}, {"usingDomains", m.val(false)},
		{"captureRejectionSymbol", m.kRejection}} {
		if err := ctor.Set(kv.k, kv.v); err != nil {
			return err
		}
	}

	captureGet, err := r.NewMethod("get", 0, func(js.FunctionCall) (js.Value, error) {
		proto, err := ctor.Get("prototype")
		if err != nil {
			return js.Value{}, err
		}
		return goutil.Get(r, proto, m.kCapture)
	})
	if err != nil {
		return err
	}
	captureSet, err := r.NewMethod("set", 1, func(call js.FunctionCall) (js.Value, error) {
		if err := errors.ValidateBoolean(r, call.Argument(0), "EventEmitter.captureRejections"); err != nil {
			return js.Value{}, err
		}
		proto, err := ctor.Get("prototype")
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, goutil.Set(r, proto, m.kCapture, call.Argument(0))
	})
	if err != nil {
		return err
	}
	if err := ctor.DefineAccessorProperty("captureRejections", captureGet, captureSet, true, false); err != nil {
		return err
	}
	lazy, err := m.fn("lazyEventEmitterAsyncResource", 0, func(js.FunctionCall) (js.Value, error) { return m.asyncResourceClass() })
	if err != nil {
		return err
	}
	if err := ctor.DefineAccessorProperty("EventEmitterAsyncResource", lazy, js.Value{}, true, true); err != nil {
		return err
	}
	if err := ctor.Set("errorMonitor", m.kErrorMonitor); err != nil {
		return err
	}

	if err := m.proto.DefineDataProperty(m.kCapture, m.val(false), true, false, false); err != nil {
		return err
	}
	for _, k := range []string{"_events", "_eventsCount", "_maxListeners"} {
		v := js.Value{}
		if k == "_eventsCount" {
			v = m.val(0)
		}
		if err := m.proto.Set(k, v); err != nil {
			return err
		}
	}

	dmlGet, err := m.fn("get", 0, func(js.FunctionCall) (js.Value, error) { return m.defaultMaxListeners, nil })
	if err != nil {
		return err
	}
	dmlSet, err := m.fn("set", 1, func(call js.FunctionCall) (js.Value, error) {
		zero := 0.0
		if err := errors.ValidateNumber(r, call.Argument(0), "defaultMaxListeners", &zero, nil); err != nil {
			return js.Value{}, err
		}
		m.defaultMaxListeners = call.Argument(0).Keep()
		return js.Value{}, nil
	})
	if err != nil {
		return err
	}
	if err := ctor.DefineAccessorProperty("defaultMaxListeners", dmlGet, dmlSet, true, false); err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("kMaxEventTargetListeners", m.kMaxEventTargetListeners, false, false, false); err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("kMaxEventTargetListenersWarned", m.kMaxEventTargetListenersWarned, false, false, false); err != nil {
		return err
	}

	statics := []method{
		{"setMaxListeners", 0, m.setMaxListenersStatic},
		{"init", 1, func(call js.FunctionCall) (js.Value, error) { return js.Value{}, m.init(call.This, call.Argument(0)) }},
	}
	for _, s := range statics {
		f, err := m.fn("", s.length, s.fn)
		if err != nil {
			return err
		}
		if err := ctor.Set(s.name, f); err != nil {
			return err
		}
		if s.name == "init" {
			m.initFn = f.Keep()
			call, err := f.GetProp(m.k.call)
			if err != nil {
				return err
			}
			m.fnCall = call.Keep()
			apply, err := f.GetProp(m.k.apply)
			if err != nil {
				return err
			}
			m.fnApply = apply.Keep()
		}
	}
	m.sites = newEventSites(r)

	protoMethods := []method{
		{"setMaxListeners", 1, func(call js.FunctionCall) (js.Value, error) {
			zero := 0.0
			if err := errors.ValidateNumber(r, call.Argument(0), "setMaxListeners", &zero, nil); err != nil {
				return js.Value{}, err
			}
			return call.This, m.set(call.This, "_maxListeners", call.Argument(0))
		}},
		{"getMaxListeners", 0, func(call js.FunctionCall) (js.Value, error) { return m.maxListeners(call.This) }},
		{"emit", 1, m.emitImpl},
		{"addListener", 2, func(call js.FunctionCall) (js.Value, error) {
			return m.addListener(call.This, call.Argument(0), call.Argument(1), false)
		}},
	}
	for _, pm := range protoMethods {
		f, err := m.fn(pm.name, pm.length, pm.fn)
		if err != nil {
			return err
		}
		if pm.name == "emit" {
			m.emit = f
		}
		m.addMethod(pm.name, f, pm.fn)
		if err := m.proto.Set(pm.name, f); err != nil {
			return err
		}
	}
	addListener, err := m.proto.Get("addListener")
	if err != nil {
		return err
	}
	if err := m.proto.Set("on", addListener); err != nil {
		return err
	}
	m.on = m.byName["addListener"]
	m.byName["on"] = m.on
	for _, pm := range []method{
		{"prependListener", 2, func(call js.FunctionCall) (js.Value, error) {
			return m.addListener(call.This, call.Argument(0), call.Argument(1), true)
		}},
		{"once", 2, func(call js.FunctionCall) (js.Value, error) {
			listener := call.Argument(1)
			if err := errors.ValidateFunction(r, listener, "listener"); err != nil {
				return js.Value{}, err
			}
			wrapped, err := m.onceWrap(call.This, call.Argument(0), listener)
			if err != nil {
				return js.Value{}, err
			}
			if _, err := m.invoke(call.This, m.k.on, "this.on", m.on, call.Argument(0), wrapped); err != nil {
				return js.Value{}, err
			}
			return call.This, nil
		}},
		{"prependOnceListener", 2, func(call js.FunctionCall) (js.Value, error) {
			listener := call.Argument(1)
			if err := errors.ValidateFunction(r, listener, "listener"); err != nil {
				return js.Value{}, err
			}
			wrapped, err := m.onceWrap(call.This, call.Argument(0), listener)
			if err != nil {
				return js.Value{}, err
			}
			if _, err := m.invoke(call.This, m.k.prependListener, "this.prependListener", m.prependListener, call.Argument(0), wrapped); err != nil {
				return js.Value{}, err
			}
			return call.This, nil
		}},
		{"removeListener", 2, m.removeListenerImpl},
	} {
		f, err := m.fn(pm.name, pm.length, pm.fn)
		if err != nil {
			return err
		}
		m.addMethod(pm.name, f, pm.fn)
		if err := m.proto.Set(pm.name, f); err != nil {
			return err
		}
	}
	removeListener, err := m.proto.Get("removeListener")
	if err != nil {
		return err
	}
	if err := m.proto.Set("off", removeListener); err != nil {
		return err
	}
	m.prependListener, m.removeList = m.byName["prependListener"], m.byName["removeListener"]
	m.byName["off"] = m.removeList
	for _, pm := range []method{
		{"removeAllListeners", 1, m.removeAllListenersImpl},
		{"listeners", 1, func(call js.FunctionCall) (js.Value, error) { return m.listeners(call.This, call.Argument(0), true) }},
		{"rawListeners", 1, func(call js.FunctionCall) (js.Value, error) {
			return m.listeners(call.This, call.Argument(0), false)
		}},
	} {
		f, err := m.fn(pm.name, pm.length, pm.fn)
		if err != nil {
			return err
		}
		if err := m.proto.Set(pm.name, f); err != nil {
			return err
		}
	}
	countStatic, err := m.fn("", 2, func(call js.FunctionCall) (js.Value, error) {
		emitter, typ := call.Argument(0), call.Argument(1)
		own, err := goutil.Get(r, emitter, m.val("listenerCount"))
		if err != nil {
			return js.Value{}, err
		}
		if own.IsFunction() {
			return own.Call(emitter, typ)
		}
		return m.listenerCount.Call(emitter, typ)
	})
	if err != nil {
		return err
	}
	if err := ctor.Set("listenerCount", countStatic); err != nil {
		return err
	}
	if err := m.proto.Set("listenerCount", m.listenerCount); err != nil {
		return err
	}
	eventNames, err := m.fn("eventNames", 0, func(call js.FunctionCall) (js.Value, error) {
		count, err := m.get(call.This, "_eventsCount")
		if err != nil {
			return js.Value{}, err
		}
		if n, _ := count.ToNumber(); !(n > 0) {
			return r.NewArray()
		}
		events, err := m.get(call.This, "_events")
		if err != nil {
			return js.Value{}, err
		}
		reflect, err := r.Get("Reflect")
		if err != nil {
			return js.Value{}, err
		}
		return m.call(reflect, "ownKeys", events)
	})
	if err != nil {
		return err
	}
	if err := m.proto.Set("eventNames", eventNames); err != nil {
		return err
	}
	return module.Set("exports", ctor)
}

// setMaxListenersStatic is EventEmitter.setMaxListeners(n = defaultMaxListeners, ...eventTargets).
func (m *mod) setMaxListenersStatic(call js.FunctionCall) (js.Value, error) {
	r := m.r
	n := call.Argument(0)
	if n.IsUndefined() {
		n = m.defaultMaxListeners
	}
	zero := 0.0
	if err := errors.ValidateNumber(r, n, "setMaxListeners", &zero, nil); err != nil {
		return js.Value{}, err
	}
	if len(call.Arguments) <= 1 {
		m.defaultMaxListeners = n.Keep()
		return js.Value{}, nil
	}
	isEventTarget, err := m.internal("internal/event_target", "isEventTarget")
	if err != nil {
		return js.Value{}, err
	}
	for _, target := range call.Arguments[1:] {
		is, err := isEventTarget.Call(js.Value{}, target)
		if err != nil {
			return js.Value{}, err
		}
		if is.ToBoolean() {
			if err := goutil.Set(r, target, m.kMaxEventTargetListeners, n); err != nil {
				return js.Value{}, err
			}
			if err := goutil.Set(r, target, m.kMaxEventTargetListenersWarned, m.val(false)); err != nil {
				return js.Value{}, err
			}
			continue
		}
		set, err := goutil.Get(r, target, m.val("setMaxListeners"))
		if err != nil {
			return js.Value{}, err
		}
		if !set.IsFunction() {
			return js.Value{}, errors.ArgType(r, "eventTargets", []string{"EventEmitter", "EventTarget"}, target)
		}
		if _, err := set.Call(target, n); err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, nil
}

// getEventListeners is events.getEventListeners(emitterOrTarget, type).
func (m *mod) getEventListeners(call js.FunctionCall) (js.Value, error) {
	r := m.r
	target, typ := call.Argument(0), call.Argument(1)
	listeners, err := goutil.Get(r, target, m.val("listeners"))
	if err != nil {
		return js.Value{}, err
	}
	if listeners.IsFunction() {
		return listeners.Call(target, typ)
	}
	et, err := builtin.Require(r, "internal/event_target")
	if err != nil {
		return js.Value{}, err
	}
	isEventTarget, err := et.Get("isEventTarget")
	if err != nil {
		return js.Value{}, err
	}
	is, err := isEventTarget.Call(js.Value{}, target)
	if err != nil {
		return js.Value{}, err
	}
	if !is.ToBoolean() {
		return js.Value{}, errors.ArgType(r, "emitter", []string{"EventEmitter", "EventTarget"}, target)
	}
	kEvents, err := et.Get("kEvents")
	if err != nil {
		return js.Value{}, err
	}
	events, err := target.GetKey(kEvents)
	if err != nil {
		return js.Value{}, err
	}
	root, err := m.call(events, "get", typ)
	if err != nil {
		return js.Value{}, err
	}
	var out []js.Value
	handler := js.Value{}
	if !root.IsNullish() {
		if handler, err = m.get(root, "next"); err != nil {
			return js.Value{}, err
		}
	}
	for !handler.IsNullish() {
		listener, err := m.get(handler, "listener")
		if err != nil {
			return js.Value{}, err
		}
		if listener.IsUndefined() {
			break
		}
		if !listener.IsNullish() {
			deref, err := goutil.Get(r, listener, m.val("deref"))
			if err != nil {
				return js.Value{}, err
			}
			if deref.ToBoolean() {
				if listener, err = m.call(listener, "deref"); err != nil {
					return js.Value{}, err
				}
			}
		}
		out = append(out, listener)
		if handler, err = m.get(handler, "next"); err != nil {
			return js.Value{}, err
		}
	}
	return r.NewArray(out...)
}

// getMaxListeners is events.getMaxListeners(emitterOrTarget).
func (m *mod) getMaxListeners(call js.FunctionCall) (js.Value, error) {
	r := m.r
	target := call.Argument(0)
	if !target.IsNullish() {
		get, err := goutil.Get(r, target, m.val("getMaxListeners"))
		if err != nil {
			return js.Value{}, err
		}
		if get.IsFunction() {
			return m.maxListeners(target)
		}
		v, err := goutil.Get(r, target, m.kMaxEventTargetListeners)
		if err != nil {
			return js.Value{}, err
		}
		if v.IsNumber() {
			return goutil.Get(r, target, m.kMaxEventTargetListeners)
		}
	}
	return js.Value{}, errors.ArgType(r, "emitter", []string{"EventEmitter", "EventTarget"}, target)
}

func init() {
	require.RegisterCoreModule(ModuleName, Require)
}
