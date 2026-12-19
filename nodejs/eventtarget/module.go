// Package eventtarget is node's lib/internal/event_target.js and lib/internal/abort_controller.js
// (v23.11.1) in Go: Event, CustomEvent, EventTarget, NodeEventTarget and defineEventHandler;
// AbortSignal, AbortController and their functions.
//
// What node keeps in #private fields is internal fields of the instances (an Event's flags and time,
// an AbortController's signal). A target's listeners are where node keeps them, under its kEvents
// key, as objects with internal fields that link as node's do: kEvents (and kHandlers) hold the
// target's state, which heads the type records in the order node's Map holds them; a type record
// heads the doubly linked list of its listener records, and dispatch walks that list with the rules
// of node's.
package eventtarget

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

func init() {
	builtin.RegisterInternal("internal/event_target", loadEventTarget)
	builtin.RegisterInternal("internal/abort_controller", loadAbortController)
}

// The internal fields of the objects the module makes. Field 0 of a type, listener, Event and
// AbortController record holds its kind, which with the count tells it from any other object.
const (
	// A type record, node's `{ size, next, resistStopPropagation }` (the value of its type in the
	// target's kEvents Map), its next at a listener's index: node links a list's first listener from
	// the record, as from a listener.
	tyBrand = iota
	tyNext
	tySize
	tyResist
	tyCount
)

const (
	// A listener record, node's Listener.
	liBrand = iota
	liNext
	liPrevious
	liListener
	liCallback
	liFlags
	liCount
)

const (
	// The data of an event handler's wrapper function, node's eventHandler (the value of its event in
	// the target's kHandlers Map), whose own handler property holds the handler: the wrapper itself.
	ehBrand = iota
	ehWrapper
	ehCount
)

const (
	// An Event's #private fields: its flags and #timestamp.
	evBrand = iota
	evFlags
	evTime
	evCount
)

const (
	// An AbortController's #signal.
	acBrand = iota
	acSignal
	acCount
)

const (
	brandType       = 87.2
	brandListener   = 87.3
	brandEvent      = 87.4
	brandController = 87.5
	brandHandler    = 87.6
	brandData       = 87.7
)

// node's Listener flags.
const (
	flagOnce = 1 << iota
	flagCapture
	flagPassive
	flagNodeStyle
	flagWeak
	flagRemoved
	flagResist
)

// An Event's flags.
const (
	evBubbles = 1 << iota
	evCancelable
	evComposed
	evDefaultPrevented
	evPropagationStopped
	evTrusted
)

type modKey struct{}

type propKeys struct {
	size, next, constructor, typ, defaultPrevented, once, capture, passive, signal, handleEvent     js.PropKey
	aborted, reason, handler, addEventListener, removeEventListener, dispatchEvent, stopPropagation js.PropKey
	previous, listener, flags, callback                                                             js.PropKey
}

// mod is the module's state for one runtime.
type mod struct {
	r     *js.Runtime
	sites sites

	kEvents, kIsBeingDispatched, kStop, kTarget, kHandlers, kWeakHandler, kResistStopPropagation js.Value
	kHybridDispatch, kRemoveWeakListenerHelper, kCreateEvent, kNewListener, kRemoveListener      js.Value
	kIsNodeStyleListener, kTrustEvent, kType, kDetail, kIsEventTarget, kIsNodeEventTarget        js.Value
	kMaxListeners, kMaxListenersWarned, inspectCustom, toStringTag                               js.Value
	null, emptyObject, abortStr                                                                  js.Value

	eventCtor, eventProto, customCtor, customProto           js.Value
	targetCtor, targetProto, nodeTargetCtor, nodeTargetProto js.Value

	// The module's own functions, which a lookup that finds one of them runs as Go directly.
	addEventListener, removeEventListener, dispatchEvent, hybridDispatch, newListener js.Value
	removeListener, removeWeakHelper, createEvent, stopPropagation, listenerCount     js.Value

	process, emitter, inspect, objectAssign, reflectApply, hasOwn, webidl    js.Value
	withResolvers, weakRefCtor, weakRefDeref, registryCtor, registryRegister js.Value
	registryUnregister, weakMapCtor, weakMapSet, setCtor, promiseResolve     js.Value
	promiseThen, safeMapProto, objectProto                                   js.Value

	// A type record's own keys, which node's root object has: its size and next mirror its fields.
	rootTemplate *js.ObjectTemplate
	// A listener record's own keys and prototype, node's Listener's (listener.go), and the callback
	// node makes for a listener object.
	listenerTemplate    *js.ObjectTemplate
	listenerProto       js.Value
	handleEventCallback js.Value
	// The names the module reads and writes on its hot paths, interned once.
	keys propKeys

	eventTemplate, customTemplate, targetTemplate               *js.ObjectTemplate
	signalRemover, eventHandlerTemplate                         *js.FunctionTemplate
	rejected, thrower, weakCleanup, weakRegistry, weakRetainers js.Value
	exports                                                     js.Value
	abort                                                       *abortMod
}

func modOf(r *js.Runtime) (*mod, error) {
	if m, ok := r.Data(modKey{}).(*mod); ok {
		return m, nil
	}
	m := &mod{r: r}
	if err := r.Unscoped(m.setup); err != nil {
		return nil, err
	}
	r.SetData(modKey{}, m)
	return m, nil
}

func loadEventTarget(r *js.Runtime, module js.Value) error {
	m, err := modOf(r)
	if err != nil {
		return err
	}
	return module.Set("exports", m.exports)
}

func (m *mod) setup() error {
	r := m.r
	var err error
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{
		{&m.kEvents, "kEvents"}, {&m.kIsBeingDispatched, "kIsBeingDispatched"}, {&m.kStop, "kStop"},
		{&m.kTarget, "kTarget"}, {&m.kHandlers, "kHandlers"}, {&m.kWeakHandler, "kWeak"},
		{&m.kResistStopPropagation, "kResistStopPropagation"}, {&m.kRemoveWeakListenerHelper, "kRemoveWeakListenerHelper"},
		{&m.kCreateEvent, "kCreateEvent"}, {&m.kNewListener, "kNewListener"}, {&m.kRemoveListener, "kRemoveListener"},
		{&m.kIsNodeStyleListener, "kIsNodeStyleListener"}, {&m.kTrustEvent, "kTrustEvent"}, {&m.kType, "type"},
		{&m.kDetail, "detail"}, {&m.kIsNodeEventTarget, "kIsNodeEventTarget"},
	} {
		if *s.dst, err = r.NewSymbol(s.desc); err != nil {
			return err
		}
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	for _, p := range []struct {
		dst  *js.Value
		name string
	}{
		{&m.objectAssign, "ObjectAssign"}, {&m.reflectApply, "ReflectApply"}, {&m.hasOwn, "ObjectPrototypeHasOwnProperty"},
		{&m.withResolvers, "PromiseWithResolvers"}, {&m.weakRefCtor, "SafeWeakRef"}, {&m.weakRefDeref, "WeakRefPrototypeDeref"},
		{&m.registryCtor, "SafeFinalizationRegistry"}, {&m.registryRegister, "FinalizationRegistryPrototypeRegister"},
		{&m.registryUnregister, "FinalizationRegistryPrototypeUnregister"}, {&m.weakMapCtor, "SafeWeakMap"},
		{&m.weakMapSet, "WeakMapPrototypeSet"}, {&m.setCtor, "SafeSet"}, {&m.promiseResolve, "PromiseResolve"},
		{&m.promiseThen, "PromisePrototypeThen"}, {&m.safeMapProto, "SafeMap"}, {&m.objectProto, "Object"},
	} {
		if *p.dst, err = prim.Get(p.name); err != nil {
			return err
		}
	}
	for _, p := range []*js.Value{&m.safeMapProto, &m.objectProto} {
		if *p, err = p.Get("prototype"); err != nil {
			return err
		}
	}
	symbolFor, err := prim.Get("SymbolFor")
	if err != nil {
		return err
	}
	for _, s := range []struct {
		dst *js.Value
		key string
	}{{&m.kIsEventTarget, "nodejs.event_target"}, {&m.kHybridDispatch, "nodejs.internal.kHybridDispatch"},
		{&m.inspectCustom, "nodejs.util.inspect.custom"}} {
		if *s.dst, err = symbolFor.Call(js.Value{}, m.str(s.key)); err != nil {
			return err
		}
	}
	if m.toStringTag, err = r.Symbol("toStringTag"); err != nil {
		return err
	}
	if m.null, err = r.ToValue(nil); err != nil {
		return err
	}
	m.abortStr = m.str("abort")
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	if m.emptyObject, err = util.Get("kEmptyObject"); err != nil {
		return err
	}
	if m.emitter, err = builtin.Require(r, "events"); err != nil {
		return err
	}
	if m.kMaxListeners, err = m.emitter.Get("kMaxEventTargetListeners"); err != nil {
		return err
	}
	if m.kMaxListenersWarned, err = m.emitter.Get("kMaxEventTargetListenersWarned"); err != nil {
		return err
	}
	if m.process, err = require.Require(r, "process"); err != nil {
		return err
	}
	inspect, err := builtin.Require(r, "internal/util/inspect")
	if err != nil {
		return err
	}
	if m.inspect, err = inspect.Get("inspect"); err != nil {
		return err
	}
	if m.webidl, err = builtin.Require(r, "internal/webidl"); err != nil {
		return err
	}
	m.sites = newSites(r)
	if err := m.templates(); err != nil {
		return err
	}
	if err := m.installEvent(); err != nil {
		return err
	}
	if err := m.installTarget(); err != nil {
		return err
	}
	if err := m.installNodeTarget(); err != nil {
		return err
	}
	return m.makeExports()
}

// templates makes the templates of the instances' own keys, in node's order, and of the functions
// the module makes per listener and handler.
func (m *mod) templates() error {
	r := m.r
	m.eventTemplate = r.NewObjectTemplate()
	m.customTemplate = r.NewObjectTemplate()
	for _, t := range []*js.ObjectTemplate{m.eventTemplate, m.customTemplate} {
		for _, k := range []js.Value{m.kType, m.kTarget, m.kIsBeingDispatched} {
			if err := t.Set(k, m.null); err != nil {
				return err
			}
		}
	}
	if err := m.customTemplate.Set(m.kDetail, m.null); err != nil {
		return err
	}
	m.targetTemplate = r.NewObjectTemplate()
	for _, k := range []js.Value{m.kEvents, m.kMaxListeners, m.kMaxListenersWarned, m.kHandlers} {
		if err := m.targetTemplate.Set(k, m.null); err != nil {
			return err
		}
	}
	m.rootTemplate = r.NewObjectTemplate()
	for _, k := range []string{"size", "next", "resistStopPropagation"} {
		if err := m.rootTemplate.Set(m.str(k), m.null); err != nil {
			return err
		}
	}
	var err error
	for _, k := range []struct {
		dst  *js.PropKey
		name string
	}{
		{&m.keys.size, "size"}, {&m.keys.next, "next"}, {&m.keys.constructor, "constructor"}, {&m.keys.typ, "type"},
		{&m.keys.defaultPrevented, "defaultPrevented"}, {&m.keys.once, "once"}, {&m.keys.capture, "capture"},
		{&m.keys.passive, "passive"}, {&m.keys.signal, "signal"}, {&m.keys.handleEvent, "handleEvent"},
		{&m.keys.aborted, "aborted"}, {&m.keys.reason, "reason"}, {&m.keys.handler, "handler"},
		{&m.keys.addEventListener, "addEventListener"}, {&m.keys.removeEventListener, "removeEventListener"},
		{&m.keys.dispatchEvent, "dispatchEvent"}, {&m.keys.stopPropagation, "stopPropagation"},
		{&m.keys.previous, "previous"}, {&m.keys.listener, "listener"}, {&m.keys.flags, "flags"}, {&m.keys.callback, "callback"},
	} {
		if *k.dst, err = r.PropKey(k.name); err != nil {
			return err
		}
	}
	if err := m.setupListener(); err != nil {
		return err
	}
	if m.signalRemover, err = r.NewFunctionTemplate("", 0, m.removeOnAbort); err != nil {
		return err
	}
	if m.eventHandlerTemplate, err = r.NewFunctionTemplate("eventHandler", 0, m.runEventHandler); err != nil {
		return err
	}
	for _, f := range []struct {
		dst *js.Value
		fn  js.Func
	}{
		{&m.rejected, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.emitUncaughtException(c.Argument(0))
		}},
		{&m.thrower, func(c js.FunctionCall) (js.Value, error) { return js.Value{}, m.r.Throw(c.Argument(0)) }},
		{&m.weakCleanup, m.cleanupWeakListener},
	} {
		if *f.dst, err = r.NewScopedMethod("", 1, f.fn); err != nil {
			return err
		}
		*f.dst = f.dst.Keep()
	}
	return nil
}

func (m *mod) makeExports() error {
	r := m.r
	var err error
	if m.exports, err = r.NewObject(); err != nil {
		return err
	}
	fn := func(name string, length int, f js.Func) js.Value {
		v, ferr := goutil.ScopedFunction(r, name, length, f)
		if ferr != nil && err == nil {
			err = ferr
		}
		return v
	}
	initTarget := func(c js.FunctionCall) (js.Value, error) { return js.Value{}, m.initTarget(c.Argument(0)) }
	exports := []struct {
		k string
		v js.Value
	}{
		{"Event", m.eventCtor}, {"CustomEvent", m.customCtor}, {"EventTarget", m.targetCtor},
		{"NodeEventTarget", m.nodeTargetCtor},
		{"defineEventHandler", fn("defineEventHandler", 2, m.defineEventHandlerFn)},
		{"initEventTarget", fn("initEventTarget", 1, initTarget)},
		{"initNodeEventTarget", fn("initNodeEventTarget", 1, initTarget)},
		{"kCreateEvent", m.kCreateEvent}, {"kNewListener", m.kNewListener}, {"kTrustEvent", m.kTrustEvent},
		{"kRemoveListener", m.kRemoveListener}, {"kEvents", m.kEvents}, {"kWeakHandler", m.kWeakHandler},
		{"kResistStopPropagation", m.kResistStopPropagation},
		{"isEventTarget", fn("isEventTarget", 1, func(c js.FunctionCall) (js.Value, error) {
			return m.isEventTargetValue(c.Argument(0))
		})},
	}
	for _, e := range exports {
		if err != nil {
			return err
		}
		if err := m.exports.Set(e.k, e.v); err != nil {
			return err
		}
	}
	if err != nil {
		return err
	}
	m.exports = m.exports.Keep()
	return nil
}

func (m *mod) str(s string) js.Value {
	v, err := m.r.ToValue(s)
	if err != nil {
		return js.Value{}
	}
	return v
}

// record makes an object with n internal fields, the first brand, and no prototype.
func (m *mod) record(n int, brand float64) (js.Value, js.Fields, error) {
	o, err := m.r.NewObjectWithPrototype(m.null)
	if err != nil {
		return js.Value{}, js.Fields{}, err
	}
	if err := o.SetInternalFieldCount(n); err != nil {
		return js.Value{}, js.Fields{}, err
	}
	f := o.Fields()
	f.SetNumber(0, brand)
	return o, f, nil
}

// fieldsOf is v's fields when v is a record of n fields of kind brand.
func fieldsOf(v js.Value, n int, brand float64) (js.Fields, bool) {
	if !v.IsObject() {
		return js.Fields{}, false
	}
	f := v.Fields()
	if f.Len() != n {
		return js.Fields{}, false
	}
	if b, ok := f.Number(0); !ok || b != brand {
		return js.Fields{}, false
	}
	return f, true
}

// flagsOf is the number in field i of f, as bits.
func flagsOf(f js.Fields, i int) int {
	n, _ := f.Number(i)
	return int(n)
}

// method is o[key] and whether it is own, the module's function, which the caller then runs as Go.
func (m *mod) method(o, key, own js.Value) (js.Value, bool, error) {
	f, err := goutil.Get(m.r, o, key)
	if err != nil {
		return js.Value{}, false, err
	}
	return f, f.StrictEquals(own), nil
}

// call is f.call(this, args...), with V8's TypeError naming expr for an f that is no function.
func (m *mod) call(f, this js.Value, expr string, args ...js.Value) (js.Value, error) {
	if !f.IsFunction() {
		return js.Value{}, m.r.ThrowTypeError("%s is not a function", expr)
	}
	return f.Call(this, args...)
}

// emitWarning is process.emitWarning(w).
func (m *mod) emitWarning(w js.Value) error {
	emit, err := m.process.Get("emitWarning")
	if err != nil {
		return err
	}
	_, err = emit.Call(m.process, w)
	return err
}

// emitUncaughtException is node's: process.nextTick(() => { throw err; }).
func (m *mod) emitUncaughtException(err js.Value) error {
	tick, gerr := m.process.Get("nextTick")
	if gerr != nil {
		return gerr
	}
	_, cerr := tick.Call(m.process, m.thrower, err)
	return cerr
}

// toStr is String(v): a symbol's descriptive string, any other value's ToString.
func toStr(v js.Value) (string, error) {
	if v.IsSymbol() {
		return v.String(), nil
	}
	return v.ToString()
}

// inspectAs is `${name} ${inspect(obj, opts)}`, opts a copy of options with the depth depthOf makes
// of options.depth.
func (m *mod) inspectAs(name string, obj, options js.Value, depthOf func(js.Value) (js.Value, error)) (js.Value, error) {
	opts, err := m.inspectOptions(options, depthOf)
	if err != nil {
		return js.Value{}, err
	}
	s, err := m.inspect.Call(js.Value{}, obj, opts)
	if err != nil {
		return js.Value{}, err
	}
	return m.str(name + " " + s.String()), nil
}

// inspectOptions is ObjectAssign({}, options, { depth: depthOf(options.depth) }).
func (m *mod) inspectOptions(options js.Value, depthOf func(js.Value) (js.Value, error)) (js.Value, error) {
	r := m.r
	depth, err := goutil.Get(r, options, m.str("depth"))
	if err != nil {
		return js.Value{}, err
	}
	d, err := depthOf(depth)
	if err != nil {
		return js.Value{}, err
	}
	over, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := over.Set("depth", d); err != nil {
		return js.Value{}, err
	}
	target, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	return m.objectAssign.Call(js.Value{}, target, options, over)
}

// integerDepth is node's `NumberIsInteger(d) ? d - 1 : d`.
func (m *mod) integerDepth(d js.Value) (js.Value, error) {
	if !d.IsNumber() {
		return d, nil
	}
	n, err := d.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	if n != float64(int64(n)) {
		return d, nil
	}
	return m.r.Number(n - 1), nil
}

// constructorName is `${this.constructor.name}`.
func (m *mod) constructorName(this js.Value) (string, error) {
	r := m.r
	c, err := goutil.Get(r, this, m.str("constructor"))
	if err != nil {
		return "", err
	}
	n, err := goutil.Get(r, c, m.str("name"))
	if err != nil {
		return "", err
	}
	return n.ToString()
}

// lessThanZero is `depth < 0`.
func lessThanZero(depth js.Value) (bool, error) {
	if depth.IsUndefined() {
		return false, nil
	}
	n, err := depth.ToNumber()
	return err == nil && n < 0, err
}

// newData makes the data object of a template's function, holding vals from field 1 on.
func (m *mod) newData(vals ...js.Value) (js.Value, error) {
	o, f, err := m.record(1+len(vals), brandData)
	if err != nil {
		return js.Value{}, err
	}
	for i, v := range vals {
		if err := f.Set(1+i, v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// defineMethod puts the method f at proto[key] as a class does (writable, configurable), enumerable
// when node's lib makes it so.
func (m *mod) defineMethod(proto js.Value, key any, name string, length int, enumerable bool, f js.Func) (js.Value, error) {
	fn, err := m.r.NewScopedMethod(name, length, f)
	if err != nil {
		return js.Value{}, err
	}
	return fn, proto.DefineDataProperty(key, fn, true, enumerable, true)
}

// defineGetter puts the getter (and setter, if any) at proto[key] as a class does, enumerable when
// node's lib makes it so.
func (m *mod) defineAccessor(proto js.Value, key string, enumerable bool, get, set js.Func) error {
	g, err := m.r.NewScopedMethod("get "+key, 0, get)
	if err != nil {
		return err
	}
	var s js.Value
	if set != nil {
		if s, err = m.r.NewScopedMethod("set "+key, 1, set); err != nil {
			return err
		}
	}
	return proto.DefineAccessorProperty(key, g, s, enumerable, true)
}

// symbolName is how V8 names a method keyed by symbol s: "[description]".
func symbolName(s js.Value) string {
	d := s.String()
	if len(d) > 8 && d[:7] == "Symbol(" {
		d = d[7 : len(d)-1]
	}
	return "[" + d + "]"
}
