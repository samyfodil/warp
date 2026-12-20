// Package events is Node.js's "events" core module: node's lib/events.js (v23.11.1) in Go.
// EventEmitter keeps its listeners where node's does (this._events, a null-prototype object of
// functions and arrays of them), since node's own code and programs reach into it.
package events

import (
	"strconv"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodeutil"
	"github.com/samyfodil/warp/nodejs/require"
)

const ModuleName = "events"

// mod is the module's state for one runtime: its symbols, functions and the default max listeners.
type protoMethod struct {
	v  js.Value
	fn js.Func
}

type mod struct {
	r *js.Runtime

	kCapture, kErrorMonitor, kShapeMode, kRejection, kWatermarkData js.Value
	kMaxEventTargetListeners, kMaxEventTargetListenersWarned        js.Value

	ctor, proto, emit, onceWrapper, enhanceStackTrace js.Value
	emitRejection, catchRejection, listenerCount      js.Value

	defaultMaxListeners       js.Value
	eventEmitterAsyncResource js.Value
	// closures are the shared host functions events.once and events.on bind per call.
	closures map[string]js.Value
	// methods are EventEmitter.prototype's host methods with their Go bodies (Method), byName them by
	// the names they are found under; ctorFn is EventEmitter's. on, prependListener and removeListener
	// are the ones once and onceWrapper call.
	methods                         []*protoMethod
	byName                          map[string]*protoMethod
	on, prependListener, removeList *protoMethod
	ctorFn                          js.Func
	emitKey                         js.PropKey
	// keys are the property keys get and set read and write, by name.
	keys map[string]js.PropKey
	// k are the keys of the hot paths, which read them with no lookup by name.
	k struct {
		events, eventsCount, listener, newListener, removeListener, error, init, call, prototype js.PropKey
		apply, bind, fired, target, typ, wrapFn, on, prependListener                             js.PropKey
	}
	// initFn is EventEmitter.init and fnCall and fnApply Function.prototype.call and apply, as the
	// module made and found them: the constructor runs init's Go body while EventEmitter.init.call is
	// still the two.
	initFn, fnCall, fnApply js.Value
	null                    js.Value
	sites                   eventSites
	// argumentsOf is a strict function returning its arguments object, made when onceWrapper first
	// passes its arguments to a listener's own apply.
	argumentsOf js.Value
}

// makeKeys makes m.k.
func (m *mod) makeKeys() error {
	for _, kn := range []struct {
		k    *js.PropKey
		name string
	}{{&m.k.events, "_events"}, {&m.k.eventsCount, "_eventsCount"}, {&m.k.listener, "listener"},
		{&m.k.newListener, "newListener"}, {&m.k.removeListener, "removeListener"}, {&m.k.error, "error"},
		{&m.k.init, "init"}, {&m.k.call, "call"}, {&m.k.prototype, "prototype"}, {&m.k.apply, "apply"},
		{&m.k.bind, "bind"}, {&m.k.fired, "fired"}, {&m.k.target, "target"}, {&m.k.typ, "type"},
		{&m.k.wrapFn, "wrapFn"}, {&m.k.on, "on"}, {&m.k.prependListener, "prependListener"}} {
		k, err := m.r.PropKey(kn.name)
		if err != nil {
			return err
		}
		*kn.k = k
	}
	return nil
}

// getk is get through a key of m.k.
func (m *mod) getk(o js.Value, k js.PropKey) (js.Value, error) {
	if o.IsNullish() {
		return js.Value{}, m.r.ThrowTypeError("Cannot read properties of %s (reading '%s')", o.String(), k.Name())
	}
	return o.GetProp(k)
}

// setk is set through a key of m.k.
func (m *mod) setk(o js.Value, k js.PropKey, v js.Value) error {
	if !o.IsObject() {
		return goutil.Set(m.r, o, k.Value(), v)
	}
	return o.SetProp(k, v)
}

func (m *mod) val(x any) js.Value {
	v, err := m.r.ToValue(x)
	if err != nil {
		return js.Value{}
	}
	return v
}

func (m *mod) get(o js.Value, key string) (js.Value, error) {
	if o.IsNullish() {
		return js.Value{}, m.r.ThrowTypeError("Cannot read properties of %s (reading '%s')", o.String(), key)
	}
	return o.GetProp(m.key(key))
}

func (m *mod) set(o js.Value, key string, v js.Value) error {
	if !o.IsObject() {
		return goutil.Set(m.r, o, m.key(key).Value(), v)
	}
	return o.SetProp(m.key(key), v)
}

// key is the property key s made once: the keys get and set are given are the module's own
// (_events, _eventsCount, the option names), read on every emit, and what is kept is kept.
func (m *mod) key(s string) js.PropKey {
	if k, ok := m.keys[s]; ok {
		return k
	}
	if m.keys == nil {
		m.keys = map[string]js.PropKey{}
	}
	k, err := m.r.PropKey(s)
	if err != nil {
		return js.PropKey{}
	}
	m.keys[s] = k
	return k
}

func (m *mod) newEvents() (js.Value, error) {
	return m.r.NewObjectWithPrototype(m.null)
}

// call calls o[name](args...), the method looked up on o as node's code does.
func (m *mod) call(o js.Value, name string, args ...js.Value) (js.Value, error) {
	f, err := m.get(o, name)
	if err != nil {
		return js.Value{}, err
	}
	return m.callFn(f, o, name, m.byName[name], args...)
}

// invoke is call through a key of m.k; name is the method's expression in node's code, as its
// TypeError names it, and want the method of EventEmitter.prototype it is when no one replaced it.
func (m *mod) invoke(o js.Value, k js.PropKey, name string, want *protoMethod, args ...js.Value) (js.Value, error) {
	f, err := m.getk(o, k)
	if err != nil {
		return js.Value{}, err
	}
	return m.callFn(f, o, name, want, args...)
}

// callFn is f.call(o, ...args) for the method f read from o as name. When f is want, a method of
// EventEmitter as the module made it, its Go body runs, and Function.prototype.call as the module
// found it calls o, with no JS call in between.
func (m *mod) callFn(f, o js.Value, name string, want *protoMethod, args ...js.Value) (js.Value, error) {
	if !f.IsFunction() {
		return js.Value{}, m.r.ThrowTypeError("%s is not a function", name)
	}
	if want != nil && f.StrictEquals(want.v) {
		return m.r.CallFunc(want.fn, o, args...)
	}
	if o.IsFunction() && f.StrictEquals(m.fnCall) {
		var this js.Value
		if len(args) > 0 {
			this, args = args[0], args[1:]
		}
		return o.Call(this, args...)
	}
	return f.Call(o, args...)
}

func isFunction(v js.Value) bool { return v.IsFunction() }

// internal is a module of node's lib the events code requires.
func (m *mod) internal(id, name string) (js.Value, error) {
	mod, err := builtin.Require(m.r, id)
	if err != nil {
		return js.Value{}, err
	}
	return mod.Get(name)
}

func (m *mod) codes(name string) (js.Value, error) {
	codes, err := m.internal("internal/errors", "codes")
	if err != nil {
		return js.Value{}, err
	}
	return codes.Get(name)
}

// init is EventEmitter.init.
func (m *mod) init(this, opts js.Value) error {
	r := m.r
	events, err := m.getk(this, m.k.events)
	if err != nil {
		return err
	}
	fresh := events.IsUndefined()
	if !fresh {
		proto, err := this.Prototype()
		if err != nil {
			return err
		}
		pe, err := m.getk(proto, m.k.events)
		if err != nil {
			return err
		}
		fresh = events.StrictEquals(pe)
	}
	if fresh {
		e, err := m.newEvents()
		if err != nil {
			return err
		}
		if err := m.setk(this, m.k.events, e); err != nil {
			return err
		}
		if err := m.setk(this, m.k.eventsCount, r.Number(0)); err != nil {
			return err
		}
		if err := goutil.Set(r, this, m.kShapeMode, r.Bool(false)); err != nil {
			return err
		}
	} else if err := goutil.Set(r, this, m.kShapeMode, r.Bool(true)); err != nil {
		return err
	}
	ml, err := m.get(this, "_maxListeners")
	if err != nil {
		return err
	}
	if !ml.ToBoolean() {
		if err := m.set(this, "_maxListeners", js.Value{}); err != nil {
			return err
		}
	}
	capture := js.Value{}
	if !opts.IsNullish() {
		if capture, err = m.get(opts, "captureRejections"); err != nil {
			return err
		}
	}
	if capture.ToBoolean() {
		again, err := m.get(opts, "captureRejections")
		if err != nil {
			return err
		}
		if err := errors.ValidateBoolean(r, again, "options.captureRejections"); err != nil {
			return err
		}
		third, err := m.get(opts, "captureRejections")
		if err != nil {
			return err
		}
		return goutil.Set(r, this, m.kCapture, r.Bool(third.ToBoolean()))
	}
	proto, err := m.ctor.GetProp(m.k.prototype)
	if err != nil {
		return err
	}
	def, err := goutil.Get(r, proto, m.kCapture)
	if err != nil {
		return err
	}
	return goutil.Set(r, this, m.kCapture, def)
}

// maxListeners is _getMaxListeners(that).
func (m *mod) maxListeners(that js.Value) (js.Value, error) {
	ml, err := m.get(that, "_maxListeners")
	if err != nil || !ml.IsUndefined() {
		return ml, err
	}
	return m.ctor.Get("defaultMaxListeners")
}

// eventSites are where node's emit, addCatch, addCatch's rejection handler,
// emitUnhandledRejectionOrErr and onceWrapper (lib/events.js) make the calls and property accesses
// warp's Go makes for them, which a trace taken there shows.
type eventSites struct {
	// onceWrapper: this.target.removeListener(...), this.listener.call(...) or .apply(...).
	onceRemove, onceCall, onceApply js.FrameSite
	// emit: calling its one listener, or each of an array of them, and handing addCatch what it
	// returned.
	emitOne, emitEach, catchOne, catchEach js.FrameSite
	// addCatch: that[kCapture], promise.then, then.call(...), that.emit('error', err).
	capture, then, thenCall, thenError js.FrameSite
	// The rejection handler: process.nextTick(...).
	rejected js.FrameSite
	// emitUnhandledRejectionOrErr: typeof ee[kRejection], then ee[kRejection](...) read and called;
	// or ee[kCapture] saved, set false, ee.emit('error', err), and ee[kCapture] restored.
	rejectionType, rejectionGet, rejectionCall, captureGet, captureOff, rejectionError, captureBack js.FrameSite
	// EventEmitter.setMaxListeners: the validation, a target's test, its two stores, its own
	// setMaxListeners read and called, and the type error.
	maxValidate, maxIsTarget, maxStore, maxStoreWarned, maxGetSet, maxCallSet, maxThrow js.FrameSite
	// checkListener's validation, and _addListener calling it.
	checkListener, addCheck js.FrameSite
	// removeListener's 'removeListener' events: for a lone listener, and for one of a list.
	removedOne, removedOfList js.FrameSite
	// The methods that call checkListener, by name: addListener and prependListener through
	// _addListener.
	checkCallers map[string]js.FrameSite
}

func newEventSites(r *js.Runtime) eventSites {
	site := func(fn string, line, column int) js.FrameSite { return r.FrameSite(fn, "node:events", line, column) }
	const eu = "emitUnhandledRejectionOrErr"
	return eventSites{
		emitOne: site("emit", 507, 28), emitEach: site("emit", 519, 35), catchOne: site("emit", 513, 7), catchEach: site("emit", 527, 9),
		capture: site("addCatch", 355, 12), then: site("addCatch", 362, 26), thenCall: site("addCatch", 365, 12), thenError: site("addCatch", 372, 10),
		rejected:      site("", 368, 17),
		rejectionType: site(eu, 377, 16), rejectionGet: site(eu, 378, 7), rejectionCall: site(eu, 378, 19),
		captureGet: site(eu, 382, 20), captureOff: site(eu, 389, 20), rejectionError: site(eu, 390, 10), captureBack: site(eu, 392, 20),
		onceRemove: site("onceWrapper", 618, 17), onceCall: site("onceWrapper", 621, 28), onceApply: site("onceWrapper", 622, 26),
		maxValidate: site("setMaxListeners", 304, 5), maxIsTarget: site("setMaxListeners", 313, 13),
		maxStore: site("setMaxListeners", 314, 44), maxStoreWarned: site("setMaxListeners", 315, 50),
		maxGetSet: site("setMaxListeners", 316, 34), maxCallSet: site("setMaxListeners", 317, 18),
		maxThrow:      site("setMaxListeners", 319, 17),
		checkListener: site("checkListener", 264, 3), addCheck: site("_addListener", 540, 3),
		removedOne: site("removeListener", 690, 18), removedOfList: site("removeListener", 715, 16),
		checkCallers: map[string]js.FrameSite{
			"addListener": site("addListener", 599, 10), "prependListener": site("prependListener", 613, 14),
			"once": site("once", 641, 3), "prependOnceListener": site("prependOnceListener", 656, 7),
			"removeListener": site("removeListener", 670, 7),
		},
	}
}

// addCatch is node's: a promise a listener returned, its rejection emitted, when captureRejections.
func (m *mod) addCatch(that, promise, typ js.Value, args js.Value) error {
	r, s := m.r, &m.sites
	return r.InFrame(s.capture, js.Value{}, func() error {
		capture, err := that.GetKey(m.kCapture)
		if err != nil {
			return err
		}
		if !capture.ToBoolean() {
			return nil
		}
		r.MoveFrame(s.then)
		then, err := goutil.Get(r, promise, m.val("then"))
		if err == nil && then.IsFunction() {
			handler, berr := r.Bind(m.catchRejection, 1, that, typ, args)
			if berr != nil {
				return berr
			}
			r.MoveFrame(s.thenCall)
			_, err = then.Call(promise, js.Value{}, handler)
		}
		if err != nil {
			ex, ok := err.(*js.Exception)
			if !ok {
				return err
			}
			r.MoveFrame(s.thenError)
			_, err = m.call(that, "emit", m.val("error"), ex.Value())
		}
		return err
	})
}

// rejected is the rejection handler addCatch hands then: process.nextTick(emitUnhandledRejectionOrErr,
// that, err, type, args), with (that, type, args) bound ahead of err.
func (m *mod) rejected(call js.FunctionCall) (js.Value, error) {
	that, typ, args, err := call.Argument(0), call.Argument(1), call.Argument(2), call.Argument(3)
	process, perr := require.Require(m.r, "process")
	if perr != nil {
		return js.Value{}, perr
	}
	return js.Value{}, m.r.InFrame(m.sites.rejected, js.Value{}, func() error {
		_, err := m.call(process, "nextTick", m.emitRejection, that, err, typ, args)
		return err
	})
}

// emitUnhandledRejectionOrErr is node's.
func (m *mod) emitUnhandledRejectionOrErr(call js.FunctionCall) (js.Value, error) {
	r, s := m.r, &m.sites
	ee, er, typ, args := call.Argument(0), call.Argument(1), call.Argument(2), call.Argument(3)
	return js.Value{}, r.InFrame(s.rejectionType, js.Value{}, func() error {
		handler, err := goutil.Get(r, ee, m.kRejection)
		if err != nil {
			return err
		}
		if handler.IsFunction() {
			r.MoveFrame(s.rejectionGet)
			if handler, err = goutil.Get(r, ee, m.kRejection); err != nil {
				return err
			}
			list, err := r.Iterate(args)
			if err != nil {
				return err
			}
			r.MoveFrame(s.rejectionCall)
			if !handler.IsFunction() {
				return r.ThrowTypeError("ee[kRejection] is not a function")
			}
			_, err = handler.Call(ee, append([]js.Value{er, typ}, list...)...)
			return err
		}
		r.MoveFrame(s.captureGet)
		prev, err := ee.GetKey(m.kCapture)
		if err != nil {
			return err
		}
		r.MoveFrame(s.captureOff)
		if err := goutil.Set(r, ee, m.kCapture, m.val(false)); err != nil {
			return err
		}
		r.MoveFrame(s.rejectionError)
		_, emitErr := m.call(ee, "emit", m.val("error"), er)
		r.MoveFrame(s.captureBack)
		if err := goutil.Set(r, ee, m.kCapture, prev); err != nil && emitErr == nil {
			emitErr = err
		}
		return emitErr
	})
}

func isErrorType(v js.Value) bool { return v.EqualsString("error") }

// isError is isErrorType through the interned "error".
func (m *mod) isError(v js.Value) bool { return v.IsString() && v.StrictEquals(m.k.error.Value()) }

// emitImpl is EventEmitter.prototype.emit.
func (m *mod) emitImpl(call js.FunctionCall) (js.Value, error) {
	r := m.r
	this, typ := call.This, call.Argument(0)
	var args []js.Value
	if len(call.Arguments) > 1 {
		args = call.Arguments[1:]
	}
	doError := m.isError(typ)
	events, err := m.getk(this, m.k.events)
	if err != nil {
		return js.Value{}, err
	}
	if !events.IsUndefined() {
		if doError {
			monitor, err := goutil.Get(r, events, m.kErrorMonitor)
			if err != nil {
				return js.Value{}, err
			}
			if !monitor.IsUndefined() {
				if _, err := m.call(this, "emit", append([]js.Value{m.kErrorMonitor}, args...)...); err != nil {
					return js.Value{}, err
				}
			}
			listener, err := m.getk(events, m.k.error)
			if err != nil {
				return js.Value{}, err
			}
			doError = listener.IsUndefined()
		}
	} else if !doError {
		return r.Bool(false), nil
	}
	if doError {
		return js.Value{}, m.unhandledError(this, args)
	}
	handler, err := goutil.Get(r, events, typ)
	if err != nil {
		return js.Value{}, err
	}
	if handler.IsUndefined() {
		return r.Bool(false), nil
	}
	// args is the rest array node's emit passes to every listener's apply and to addCatch.
	var argsArr js.Value
	array := func() (js.Value, error) {
		if argsArr.IsUndefined() {
			var err error
			if argsArr, err = r.NewArray(args...); err != nil {
				return js.Value{}, err
			}
		}
		return argsArr, nil
	}
	// apply is l.apply(this, args) at site, named name in its TypeError, and addCatch of what it
	// returns at catchSite: Function.prototype.apply as the module found it calls l with no array made.
	apply := func(l js.Value, name string, site, catchSite js.FrameSite) error {
		return r.InFrame(site, this, func() error {
			f, err := m.getk(l, m.k.apply)
			if err != nil {
				return err
			}
			var res js.Value
			switch {
			case !f.IsFunction():
				return r.ThrowTypeError("%s.apply is not a function", name)
			case l.IsFunction() && f.StrictEquals(m.fnApply):
				res, err = l.Call(this, args...)
			default:
				a, aerr := array()
				if aerr != nil {
					return aerr
				}
				res, err = f.Call(l, this, a)
			}
			if err != nil || res.IsNullish() {
				return err
			}
			a, err := array()
			if err != nil {
				return err
			}
			r.MoveFrame(catchSite)
			return m.addCatch(this, res, typ, a)
		})
	}
	if handler.IsFunction() {
		if err := apply(handler, "handler", m.sites.emitOne, m.sites.catchOne); err != nil {
			return js.Value{}, err
		}
		return r.Bool(true), nil
	}
	var buf [4]js.Value
	listeners, err := m.arrayClone(handler, buf[:0])
	if err != nil {
		return js.Value{}, err
	}
	for _, l := range listeners {
		if err := apply(l, "listeners[i]", m.sites.emitEach, m.sites.catchEach); err != nil {
			return js.Value{}, err
		}
	}
	return r.Bool(true), nil
}

// unhandledError throws an 'error' event no listener took: the Error itself (its stack enhanced for
// the uncaught-exception report, as node does), or ERR_UNHANDLED_ERROR for anything else.
func (m *mod) unhandledError(this js.Value, args []js.Value) error {
	r := m.r
	er := js.Value{}
	if len(args) > 0 {
		er = args[0]
	}
	errorCtor, err := nodeutil.Error(r)
	if err != nil {
		return err
	}
	if isErr, err := r.InstanceOf(er, errorCtor); err != nil {
		return err
	} else if isErr {
		m.enhanceStack(this, er)
		return r.Throw(er)
	}
	inspect, err := m.internal("internal/util/inspect", "inspect")
	if err != nil {
		return err
	}
	stringified, ierr := inspect.Call(js.Value{}, er)
	if ierr != nil {
		if _, ok := ierr.(*js.Exception); !ok {
			return ierr
		}
		stringified = er
	}
	ctor, err := m.codes("ERR_UNHANDLED_ERROR")
	if err != nil {
		return err
	}
	e, err := r.New(ctor, stringified)
	if err != nil {
		return err
	}
	if err := e.Set("context", er); err != nil {
		return err
	}
	return r.Throw(e)
}

// enhanceStack defines er[kEnhanceStackBeforeInspector] as node's emit does, failures ignored as
// node ignores them.
func (m *mod) enhanceStack(this, er js.Value) {
	r := m.r
	capture, err := r.NewObject()
	if err != nil {
		return
	}
	captureStack, err := goutil.Global(r, "Error", "captureStackTrace")
	if err != nil {
		return
	}
	if _, err := captureStack.Call(js.Value{}, capture); err != nil {
		return
	}
	key, err := m.internal("internal/errors", "kEnhanceStackBeforeInspector")
	if err != nil {
		return
	}
	bind, err := m.enhanceStackTrace.Get("bind")
	if err != nil {
		return
	}
	bound, err := bind.Call(m.enhanceStackTrace, this, er, capture)
	if err != nil {
		return
	}
	if err := er.DefineDataProperty(key, bound, false, false, true); err != nil {
		return
	}
}

// enhanceStackTraceImpl is node's enhanceStackTrace(err, own), bound to the emitter.
func (m *mod) enhanceStackTraceImpl(call js.FunctionCall) (js.Value, error) {
	r := m.r
	this, er, own := call.This, call.Argument(0), call.Argument(1)
	ctorInfo := ""
	if c, err := goutil.Get(r, this, m.val("constructor")); err == nil {
		if name, err := goutil.Get(r, c, m.val("name")); err == nil {
			if !(name.EqualsString("EventEmitter")) {
				if s, err := name.ToString(); err == nil {
					ctorInfo = " on " + s + " instance"
				}
			}
		}
	}
	sep := "\nEmitted 'error' event" + ctorInfo + " at:\n"
	lines := func(e js.Value) (js.Value, error) {
		stack, err := m.get(e, "stack")
		if err != nil {
			return js.Value{}, err
		}
		parts, err := m.call(stack, "split", m.val("\n"))
		if err != nil {
			return js.Value{}, err
		}
		return m.call(parts, "slice", m.val(1))
	}
	errStack, err := lines(er)
	if err != nil {
		return js.Value{}, err
	}
	ownStack, err := lines(own)
	if err != nil {
		return js.Value{}, err
	}
	identical, err := m.internal("internal/util/inspect", "identicalSequenceRange")
	if err != nil {
		return js.Value{}, err
	}
	rng, err := identical.Call(js.Value{}, ownStack, errStack)
	if err != nil {
		return js.Value{}, err
	}
	lenV, err := rng.Get("len")
	if err != nil {
		return js.Value{}, err
	}
	if n, _ := lenV.ToNumber(); n > 0 {
		offV, err := rng.Get("offset")
		if err != nil {
			return js.Value{}, err
		}
		off, _ := offV.ToNumber()
		if _, err := m.call(ownStack, "splice", m.val(off+1), m.val(n-2), m.val("    [... lines matching original stack trace ...]")); err != nil {
			return js.Value{}, err
		}
	}
	stack, err := m.get(er, "stack")
	if err != nil {
		return js.Value{}, err
	}
	joined, err := m.call(ownStack, "join", m.val("\n"))
	if err != nil {
		return js.Value{}, err
	}
	s, err := stack.ToString()
	if err != nil {
		return js.Value{}, err
	}
	return r.ToValue(s + sep + joined.String())
}

// arrayClone is node's: a copy of a listener array's elements, appended to out.
func (m *mod) arrayClone(arr js.Value, out []js.Value) ([]js.Value, error) {
	if arr.IsNullish() {
		return nil, m.r.ThrowTypeError("Cannot read properties of %s (reading 'length')", arr.String())
	}
	n, err := arr.Length()
	if err != nil {
		return nil, err
	}
	for i := int64(0); i < n; i++ {
		v, err := arr.GetIndex(i)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// checkListener is checkListener(listener) of the method name called on this: a listener that is no
// function throws there, in node's frames (checkListener's, _addListener's for addListener and
// prependListener, the method's). The frames are pushed only to throw.
func (m *mod) checkListener(this, listener js.Value, name string) error {
	if listener.IsFunction() {
		return nil
	}
	r, s := m.r, m.sites
	var callee js.Value
	if pm := m.byName[name]; pm != nil {
		callee = pm.v
	}
	check := func() error {
		return r.InFrame(s.checkListener, js.Value{}, func() error {
			return errors.ValidateFunction(r, listener, "listener")
		})
	}
	return r.InFrameOf(s.checkCallers[name], this, callee, func() error {
		if name == "addListener" || name == "prependListener" {
			return r.InFrame(s.addCheck, js.Value{}, check)
		}
		return check()
	})
}

// addListener is node's _addListener.
func (m *mod) addListener(target, typ, listener js.Value, prepend bool) (js.Value, error) {
	r := m.r
	caller := "addListener"
	if prepend {
		caller = "prependListener"
	}
	if err := m.checkListener(target, listener, caller); err != nil {
		return js.Value{}, err
	}
	events, err := m.getk(target, m.k.events)
	if err != nil {
		return js.Value{}, err
	}
	var existing js.Value
	if events.IsUndefined() {
		if events, err = m.newEvents(); err != nil {
			return js.Value{}, err
		}
		if err := m.setk(target, m.k.events, events); err != nil {
			return js.Value{}, err
		}
		if err := m.setk(target, m.k.eventsCount, r.Number(0)); err != nil {
			return js.Value{}, err
		}
	} else {
		nl, err := m.getk(events, m.k.newListener)
		if err != nil {
			return js.Value{}, err
		}
		if !nl.IsUndefined() {
			inner, err := m.getk(listener, m.k.listener)
			if err != nil {
				return js.Value{}, err
			}
			if inner.IsNullish() {
				inner = listener
			}
			if _, err := m.call(target, "emit", m.k.newListener.Value(), typ, inner); err != nil {
				return js.Value{}, err
			}
			if events, err = m.getk(target, m.k.events); err != nil {
				return js.Value{}, err
			}
		}
		if existing, err = goutil.Get(r, events, typ); err != nil {
			return js.Value{}, err
		}
	}
	if existing.IsUndefined() {
		if err := goutil.Set(r, events, typ, listener); err != nil {
			return js.Value{}, err
		}
		count, err := m.getk(target, m.k.eventsCount)
		if err != nil {
			return js.Value{}, err
		}
		n, err := count.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		return target, m.setk(target, m.k.eventsCount, r.Number(n+1))
	}
	if existing.IsFunction() {
		pair := []js.Value{existing, listener}
		if prepend {
			pair = []js.Value{listener, existing}
		}
		if existing, err = r.NewArray(pair...); err != nil {
			return js.Value{}, err
		}
		if err := goutil.Set(r, events, typ, existing); err != nil {
			return js.Value{}, err
		}
	} else if prepend {
		if _, err := m.call(existing, "unshift", listener); err != nil {
			return js.Value{}, err
		}
	} else if _, err := m.call(existing, "push", listener); err != nil {
		return js.Value{}, err
	}
	return target, m.checkLeak(target, typ, existing)
}

// checkLeak emits node's MaxListenersExceededWarning once per listener array past the limit.
func (m *mod) checkLeak(target, typ, existing js.Value) error {
	r := m.r
	mv, err := m.maxListeners(target)
	if err != nil {
		return err
	}
	max, _ := mv.ToNumber()
	lv, err := m.get(existing, "length")
	if err != nil {
		return err
	}
	n, _ := lv.ToNumber()
	if !(max > 0 && n > max) {
		return nil
	}
	warned, err := m.get(existing, "warned")
	if err != nil || warned.ToBoolean() {
		return err
	}
	if err := m.set(existing, "warned", m.val(true)); err != nil {
		return err
	}
	typeName := typ.String()
	opts, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := opts.Set("depth", -1); err != nil {
		return err
	}
	shown, err := errors.Inspect(r, target, opts)
	if err != nil {
		return err
	}
	msg := "Possible EventEmitter memory leak detected. " + lv.String() + " " + typeName + " listeners added to " + shown +
		". MaxListeners is " + mv.String() + ". Use emitter.setMaxListeners() to increase limit"
	genericNodeError, err := m.internal("internal/errors", "genericNodeError")
	if err != nil {
		return err
	}
	props, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, kv := range []struct {
		k string
		v js.Value
	}{{"name", m.val("MaxListenersExceededWarning")}, {"emitter", target}, {"type", typ}, {"count", lv}} {
		if err := props.Set(kv.k, kv.v); err != nil {
			return err
		}
	}
	w, err := genericNodeError.Call(js.Value{}, m.val(msg), props)
	if err != nil {
		return err
	}
	process, err := require.Require(r, "process")
	if err != nil {
		return err
	}
	_, err = m.call(process, "emitWarning", w)
	return err
}

// onceWrapperImpl is node's onceWrapper, bound to its state.
func (m *mod) onceWrapperImpl(call js.FunctionCall) (js.Value, error) {
	state := call.This
	fired, err := m.getk(state, m.k.fired)
	if err != nil || fired.ToBoolean() {
		return js.Value{}, err
	}
	var out js.Value
	err = m.r.InFrame(m.sites.onceRemove, state, func() (err error) {
		out, err = m.onceWrapperIn(call, state)
		return err
	})
	return out, err
}

func (m *mod) onceWrapperIn(call js.FunctionCall, state js.Value) (js.Value, error) {
	target, err := m.getk(state, m.k.target)
	if err != nil {
		return js.Value{}, err
	}
	remove, err := m.getk(target, m.k.removeListener)
	if err != nil {
		return js.Value{}, err
	}
	typ, err := m.getk(state, m.k.typ)
	if err != nil {
		return js.Value{}, err
	}
	wrapFn, err := m.getk(state, m.k.wrapFn)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.callFn(remove, target, "this.target.removeListener", m.removeList, typ, wrapFn); err != nil {
		return js.Value{}, err
	}
	if err := m.setk(state, m.k.fired, m.r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	listener, err := m.getk(state, m.k.listener)
	if err != nil {
		return js.Value{}, err
	}
	if len(call.Arguments) == 0 {
		m.r.MoveFrame(m.sites.onceCall)
		f, err := m.getk(listener, m.k.call)
		if err != nil {
			return js.Value{}, err
		}
		if target, err = m.getk(state, m.k.target); err != nil {
			return js.Value{}, err
		}
		return m.callFn(f, listener, "this.listener.call", nil, target)
	}
	m.r.MoveFrame(m.sites.onceApply)
	f, err := m.getk(listener, m.k.apply)
	if err != nil {
		return js.Value{}, err
	}
	if target, err = m.getk(state, m.k.target); err != nil {
		return js.Value{}, err
	}
	if listener.IsFunction() && f.IsFunction() && f.StrictEquals(m.fnApply) {
		return listener.Call(target, call.Arguments...)
	}
	if m.argumentsOf.IsUndefined() {
		if m.argumentsOf, err = m.r.CompileFunction(js.Value{}, "'use strict'; return arguments", js.ScriptOrigin{Name: "node:events"}, nil, nil); err != nil {
			return js.Value{}, err
		}
		m.argumentsOf = m.argumentsOf.Keep()
	}
	args, err := m.argumentsOf.Call(js.Value{}, call.Arguments...)
	if err != nil {
		return js.Value{}, err
	}
	return m.callFn(f, listener, "this.listener.apply", nil, target, args)
}

// onceWrap is node's _onceWrap: onceWrapper bound to its state, carrying the listener.
func (m *mod) onceWrap(target, typ, listener js.Value) (js.Value, error) {
	keys := [5]js.PropKey{m.k.fired, m.k.wrapFn, m.k.target, m.k.typ, m.k.listener}
	vals := [5]js.Value{m.r.Bool(false), {}, target, typ, listener}
	state, err := m.r.NewObjectWith(js.Value{}, keys[:], vals[:])
	if err != nil {
		return js.Value{}, err
	}
	wrapped, err := m.invoke(m.onceWrapper, m.k.bind, "onceWrapper.bind", nil, state)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.setk(wrapped, m.k.listener, listener); err != nil {
		return js.Value{}, err
	}
	return wrapped, m.setk(state, m.k.wrapFn, wrapped)
}

// removeListenerImpl is EventEmitter.prototype.removeListener.
func (m *mod) removeListenerImpl(call js.FunctionCall) (js.Value, error) {
	r := m.r
	this, typ, listener := call.This, call.Argument(0), call.Argument(1)
	if err := m.checkListener(this, listener, "removeListener"); err != nil {
		return js.Value{}, err
	}
	events, err := m.getk(this, m.k.events)
	if err != nil || events.IsUndefined() {
		return this, err
	}
	list, err := goutil.Get(r, events, typ)
	if err != nil || list.IsUndefined() {
		return this, err
	}
	inner, err := m.getk(list, m.k.listener)
	if err != nil {
		return js.Value{}, err
	}
	if list.StrictEquals(listener) || inner.StrictEquals(listener) {
		count, err := m.getk(this, m.k.eventsCount)
		if err != nil {
			return js.Value{}, err
		}
		n, err := count.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		if err := m.setk(this, m.k.eventsCount, r.Number(n-1)); err != nil {
			return js.Value{}, err
		}
		shape, err := this.GetKey(m.kShapeMode)
		if err != nil {
			return js.Value{}, err
		}
		if shape.ToBoolean() {
			return this, goutil.Set(r, events, typ, js.Value{})
		}
		after, err := m.getk(this, m.k.eventsCount)
		if err != nil {
			return js.Value{}, err
		}
		if a, _ := after.ToNumber(); after.IsNumber() && a == 0 {
			e, err := m.newEvents()
			if err != nil {
				return js.Value{}, err
			}
			return this, m.setk(this, m.k.events, e)
		}
		if err := m.deleteKey(events, typ); err != nil {
			return js.Value{}, err
		}
		rl, err := m.getk(events, m.k.removeListener)
		if err != nil {
			return js.Value{}, err
		}
		if rl.ToBoolean() {
			shown := inner
			if !shown.ToBoolean() {
				shown = listener
			}
			if err := m.emitRemoved(this, typ, shown, m.sites.removedOne); err != nil {
				return js.Value{}, err
			}
		}
		return this, nil
	}
	if list.IsFunction() {
		return this, nil
	}
	items, err := m.arrayClone(list, nil)
	if err != nil {
		return js.Value{}, err
	}
	position := -1
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].StrictEquals(listener) {
			position = i
			break
		}
		l, err := m.getk(items[i], m.k.listener)
		if err != nil {
			return js.Value{}, err
		}
		if l.StrictEquals(listener) {
			position = i
			break
		}
	}
	if position < 0 {
		return this, nil
	}
	if position == 0 {
		if _, err := m.call(list, "shift"); err != nil {
			return js.Value{}, err
		}
	} else if err := m.spliceOne(list, position); err != nil {
		return js.Value{}, err
	}
	n, err := list.Length()
	if err != nil {
		return js.Value{}, err
	}
	if n == 1 {
		first, err := list.GetIndex(0)
		if err != nil {
			return js.Value{}, err
		}
		if err := goutil.Set(r, events, typ, first); err != nil {
			return js.Value{}, err
		}
	}
	rl, err := m.getk(events, m.k.removeListener)
	if err != nil {
		return js.Value{}, err
	}
	if !rl.IsUndefined() {
		if err := m.emitRemoved(this, typ, listener, m.sites.removedOfList); err != nil {
			return js.Value{}, err
		}
	}
	return this, nil
}

// emitRemoved is removeListener's this.emit('removeListener', type, listener) at site, in its
// frame.
func (m *mod) emitRemoved(this, typ, listener js.Value, site js.FrameSite) error {
	var callee js.Value
	if pm := m.byName["removeListener"]; pm != nil {
		callee = pm.v
	}
	return m.r.InFrameOf(site, this, callee, func() error {
		_, err := m.call(this, "emit", m.k.removeListener.Value(), typ, listener)
		return err
	})
}

// spliceOne is internal/util's: list[index] removed, the rest moved down, the length one less.
func (m *mod) spliceOne(list js.Value, index int) error {
	n, err := list.Length()
	if err != nil {
		return err
	}
	for i := int64(index); i+1 < n; i++ {
		next, err := list.GetIndex(i + 1)
		if err != nil {
			return err
		}
		if err := list.SetIndex(i, next); err != nil {
			return err
		}
	}
	_, err = m.call(list, "pop")
	return err
}

// deleteKey is node's delete o[key], in its strict mode.
func (m *mod) deleteKey(o, key js.Value) error {
	return o.DeleteKey(key)
}

// removeAllListenersImpl is EventEmitter.prototype.removeAllListeners.
func (m *mod) removeAllListenersImpl(call js.FunctionCall) (js.Value, error) {
	r := m.r
	this, typ := call.This, call.Argument(0)
	events, err := m.get(this, "_events")
	if err != nil || events.IsUndefined() {
		return this, err
	}
	rl, err := m.get(events, "removeListener")
	if err != nil {
		return js.Value{}, err
	}
	reset := func() error {
		e, err := m.newEvents()
		if err != nil {
			return err
		}
		return m.set(this, "_events", e)
	}
	if rl.IsUndefined() {
		if len(call.Arguments) == 0 {
			if err := reset(); err != nil {
				return js.Value{}, err
			}
			if err := m.set(this, "_eventsCount", m.val(0)); err != nil {
				return js.Value{}, err
			}
		} else if cur, err := goutil.Get(r, events, typ); err != nil {
			return js.Value{}, err
		} else if !cur.IsUndefined() {
			count, err := m.get(this, "_eventsCount")
			if err != nil {
				return js.Value{}, err
			}
			n, err := count.ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			if err := m.set(this, "_eventsCount", m.val(n-1)); err != nil {
				return js.Value{}, err
			}
			if n-1 == 0 {
				if err := reset(); err != nil {
					return js.Value{}, err
				}
			} else if err := m.deleteKey(events, typ); err != nil {
				return js.Value{}, err
			}
		}
		return this, goutil.Set(r, this, m.kShapeMode, m.val(false))
	}
	if len(call.Arguments) == 0 {
		reflect, err := r.Get("Reflect")
		if err != nil {
			return js.Value{}, err
		}
		keysV, err := m.call(reflect, "ownKeys", events)
		if err != nil {
			return js.Value{}, err
		}
		keys, err := m.arrayClone(keysV, nil)
		if err != nil {
			return js.Value{}, err
		}
		for _, key := range keys {
			if key.EqualsString("removeListener") {
				continue
			}
			if _, err := m.call(this, "removeAllListeners", key); err != nil {
				return js.Value{}, err
			}
		}
		if _, err := m.call(this, "removeAllListeners", m.val("removeListener")); err != nil {
			return js.Value{}, err
		}
		if err := reset(); err != nil {
			return js.Value{}, err
		}
		if err := m.set(this, "_eventsCount", m.val(0)); err != nil {
			return js.Value{}, err
		}
		return this, goutil.Set(r, this, m.kShapeMode, m.val(false))
	}
	listeners, err := goutil.Get(r, events, typ)
	if err != nil {
		return js.Value{}, err
	}
	if listeners.IsFunction() {
		_, err := m.call(this, "removeListener", typ, listeners)
		return this, err
	}
	if !listeners.IsUndefined() {
		lv, err := m.get(listeners, "length")
		if err != nil {
			return js.Value{}, err
		}
		n, _ := lv.ToNumber()
		for i := int(n) - 1; i >= 0; i-- {
			l, err := listeners.Get(strconv.Itoa(i))
			if err != nil {
				return js.Value{}, err
			}
			if _, err := m.call(this, "removeListener", typ, l); err != nil {
				return js.Value{}, err
			}
		}
	}
	return this, nil
}

// listeners is node's _listeners(target, type, unwrap).
func (m *mod) listeners(target, typ js.Value, unwrap bool) (js.Value, error) {
	r := m.r
	events, err := m.get(target, "_events")
	if err != nil {
		return js.Value{}, err
	}
	if events.IsUndefined() {
		return r.NewArray()
	}
	ev, err := goutil.Get(r, events, typ)
	if err != nil {
		return js.Value{}, err
	}
	if ev.IsUndefined() {
		return r.NewArray()
	}
	inner := func(l js.Value, mustBeFunction bool) (js.Value, error) {
		orig, err := goutil.Get(r, l, m.val("listener"))
		if err != nil {
			return js.Value{}, err
		}
		if mustBeFunction && orig.IsFunction() || !mustBeFunction && orig.ToBoolean() {
			return orig, nil
		}
		return l, nil
	}
	if ev.IsFunction() {
		if !unwrap {
			return r.NewArray(ev)
		}
		l, err := inner(ev, false)
		if err != nil {
			return js.Value{}, err
		}
		return r.NewArray(l)
	}
	items, err := m.arrayClone(ev, nil)
	if err != nil {
		return js.Value{}, err
	}
	if unwrap {
		for i, l := range items {
			if items[i], err = inner(l, true); err != nil {
				return js.Value{}, err
			}
		}
	}
	return r.NewArray(items...)
}

// listenerCountImpl is node's listenerCount(type, listener), EventEmitter.prototype.listenerCount.
func (m *mod) listenerCountImpl(call js.FunctionCall) (js.Value, error) {
	r := m.r
	this, typ, listener := call.This, call.Argument(0), call.Argument(1)
	events, err := m.get(this, "_events")
	if err != nil {
		return js.Value{}, err
	}
	if events.IsUndefined() {
		return m.val(0), nil
	}
	ev, err := goutil.Get(r, events, typ)
	if err != nil {
		return js.Value{}, err
	}
	matches := func(l js.Value) (bool, error) {
		if l.StrictEquals(listener) {
			return true, nil
		}
		inner, err := goutil.Get(r, l, m.val("listener"))
		return err == nil && inner.StrictEquals(listener), err
	}
	if ev.IsFunction() {
		if listener.IsNullish() {
			return m.val(1), nil
		}
		ok, err := matches(ev)
		if err != nil {
			return js.Value{}, err
		}
		if ok {
			return m.val(1), nil
		}
		return m.val(0), nil
	}
	if ev.IsUndefined() {
		return m.val(0), nil
	}
	lv, err := m.get(ev, "length")
	if err != nil {
		return js.Value{}, err
	}
	if listener.IsNullish() {
		return lv, nil
	}
	n, _ := lv.ToNumber()
	matching := 0
	for i := 0; i < int(n); i++ {
		l, err := ev.Get(strconv.Itoa(i))
		if err != nil {
			return js.Value{}, err
		}
		ok, err := matches(l)
		if err != nil {
			return js.Value{}, err
		}
		if ok {
			matching++
		}
	}
	return m.val(matching), nil
}
