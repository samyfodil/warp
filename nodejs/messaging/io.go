package messaging

import (
	"math"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// node 23.11.1's lib/internal/worker/io.js in Go: the binding's MessagePort made a NodeEventTarget
// (its events, references, close and inspection), setupPortReferencing, a worker's stdio streams,
// receiveMessageOnPort, BroadcastChannel and markAsUncloneable. Its functions run in node's frames.

func init() { builtin.RegisterInternal("internal/worker/io", loadIO) }

// ioMod is internal/worker/io in a Runtime.
type ioMod struct {
	r *js.Runtime
	b *state
	l *goutil.Lib
	f *goutil.Frames

	kHandle, kIncrementsPortRef, kName, kOnMessage, kOnMessageError js.Value
	kPort, kWaitingStreams, kWritableCallback, kStartedReading      js.Value
	kStdioWantsMoreData, kCurrentlyReceivingPorts, kType            js.Value
	kNewListener, kRemoveListener, transferMode                     js.Value
	kCloneable                                                      int32

	// MessagePortPrototype's: the binding's methods, before MessagePort's prototype is replaced.
	portHasRef, portClose, portStart js.Value

	messageTypes, portProto, eventTarget, closeEvent, inspect, originalCreateEvent js.Value
	receive, stopPort, broadcastChannel, getEnvMessagePort, domException           js.Value
	setOwnProperty, initNodeEventTarget, objectAssign, bind, array                 js.Value
	readable, writable, readableStdio, writableStdio, onMessageEvent               js.Value
	fastCreate, proc                                                               js.Value

	onNewT, onRemoveT, kNewT, kRemoveT, endT *js.FunctionTemplate
}

// ioMethod is a method of a class of io's: its key, a string or a symbol, and its function.
type ioMethod struct {
	key    any
	name   string
	length int
	fn     js.Func
}

func loadIO(r *js.Runtime, module js.Value) error {
	m := &ioMod{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/worker/io")}
	var err error
	get := func(dst *js.Value, o js.Value, name string) {
		if err == nil {
			var v js.Value
			if v, err = m.l.Get(o, name); err == nil {
				*dst = v.Keep()
			}
		}
	}
	need := func(id string, binding bool) js.Value {
		if err != nil {
			return js.Value{}
		}
		var v js.Value
		if binding {
			v, err = builtin.Binding(r, id)
		} else {
			v, err = builtin.Require(r, id)
		}
		return v
	}
	prims, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	var symbolFor, defineProperties, kEnumerableProperty, kCloneable js.Value
	get(&symbolFor, prims, "SymbolFor")
	get(&defineProperties, prims, "ObjectDefineProperties")
	get(&m.objectAssign, prims, "ObjectAssign")
	get(&m.bind, prims, "FunctionPrototypeBind")
	get(&m.array, prims, "Array")
	util := need("internal/util", false)
	get(&kEnumerableProperty, util, "kEnumerableProperty")
	get(&m.setOwnProperty, util, "setOwnProperty")
	symbols := need("symbols", true)
	var onCloseSymbol, onInitSymbol js.Value
	get(&onCloseSymbol, symbols, "handle_onclose")
	get(&onInitSymbol, symbols, "oninit")
	utilBinding := need("util", true)
	var constants js.Value
	get(&constants, utilBinding, "constants")
	get(&kCloneable, constants, "kCloneable")
	if err != nil {
		return err
	}
	if m.transferMode, err = builtin.PrivateSymbol(r, "transfer_mode_private_symbol"); err != nil {
		return err
	}
	m.transferMode = m.transferMode.Keep()
	n, _ := kCloneable.ToNumber()
	m.kCloneable = int32(n)
	if m.b, err = stateOf(r); err != nil {
		return err
	}
	messaging := need("messaging", true)
	var portCtor, channel, drain, move js.Value
	get(&portCtor, messaging, "MessagePort")
	get(&channel, messaging, "MessageChannel")
	get(&m.broadcastChannel, messaging, "broadcastChannel")
	get(&drain, messaging, "drainMessagePort")
	get(&move, messaging, "moveMessagePortToContext")
	get(&m.receive, messaging, "receiveMessageOnPort")
	get(&m.stopPort, messaging, "stopMessagePort")
	get(&m.domException, messaging, "DOMException")
	worker := need("worker", true)
	get(&m.getEnvMessagePort, worker, "getEnvMessagePort")
	stream := need("stream", false)
	get(&m.readable, stream, "Readable")
	get(&m.writable, stream, "Writable")
	et := need("internal/event_target", false)
	var event, nodeEventTarget, defineEventHandler js.Value
	get(&event, et, "Event")
	get(&m.eventTarget, et, "EventTarget")
	get(&nodeEventTarget, et, "NodeEventTarget")
	get(&defineEventHandler, et, "defineEventHandler")
	get(&m.initNodeEventTarget, et, "initNodeEventTarget")
	var kCreateEvent js.Value
	get(&kCreateEvent, et, "kCreateEvent")
	get(&m.kNewListener, et, "kNewListener")
	get(&m.kRemoveListener, et, "kRemoveListener")
	get(&m.inspect, need("internal/util/inspect", false), "inspect")
	need("internal/errors", false)
	if err != nil {
		return err
	}
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{
		{&m.kHandle, "kHandle"}, {&m.kIncrementsPortRef, "kIncrementsPortRef"}, {&m.kName, "kName"},
		{&m.kOnMessage, "kOnMessage"}, {&m.kOnMessageError, "kOnMessageError"}, {&m.kPort, "kPort"},
		{&m.kWaitingStreams, "kWaitingStreams"}, {&m.kWritableCallback, "kWritableCallback"},
		{&m.kStartedReading, "kStartedReading"}, {&m.kStdioWantsMoreData, "kStdioWantsMoreDataCallback"},
	} {
		v, err := r.NewSymbol(s.desc)
		if err != nil {
			return err
		}
		*s.dst = v.Keep()
	}
	k, err := r.Call(symbolFor, js.Value{}, m.l.Key("nodejs.internal.kCurrentlyReceivingPorts"))
	if err != nil {
		return err
	}
	m.kCurrentlyReceivingPorts = k.Keep()
	if m.kType, err = r.NewSymbol("kType"); err != nil {
		return err
	}
	m.kType = m.kType.Keep()
	types, err := m.l.Scope("UP_AND_RUNNING", m.l.Key("upAndRunning"), "COULD_NOT_SERIALIZE_ERROR", m.l.Key("couldNotSerializeError"),
		"ERROR_MESSAGE", m.l.Key("errorMessage"), "STDIO_PAYLOAD", m.l.Key("stdioPayload"),
		"STDIO_WANTS_MORE_DATA", m.l.Key("stdioWantsMoreData"), "LOAD_SCRIPT", m.l.Key("loadScript"))
	if err != nil {
		return err
	}
	m.messageTypes = types.Keep()

	// MessagePort's prototype inherits NodeEventTarget's, keeping the binding's ref and unref; its
	// own hasRef, start and close call the binding's.
	get(&m.portProto, portCtor, "prototype")
	if err != nil {
		return err
	}
	handleProto, err := m.portProto.Prototype()
	if err != nil {
		return err
	}
	var ref, unref, netProto js.Value
	get(&m.portHasRef, handleProto, "hasRef")
	get(&m.portClose, handleProto, "close")
	get(&ref, handleProto, "ref")
	get(&unref, handleProto, "unref")
	get(&m.portStart, m.portProto, "start")
	get(&netProto, nodeEventTarget, "prototype")
	if err != nil {
		return err
	}
	if err := portCtor.SetPrototype(nodeEventTarget); err != nil {
		return err
	}
	if err := m.portProto.SetPrototype(netProto); err != nil {
		return err
	}
	if err := m.l.Set(m.portProto, "ref", ref); err != nil {
		return err
	}
	if err := m.l.Set(m.portProto, "unref", unref); err != nil {
		return err
	}
	if err := m.setFunction(m.portProto, "hasRef", "", 0, m.hasRef); err != nil {
		return err
	}
	etProto, err := m.l.Get(m.eventTarget, "prototype")
	if err != nil {
		return err
	}
	createEvent, err := goutil.Get(r, etProto, kCreateEvent)
	if err != nil {
		return err
	}
	m.originalCreateEvent = createEvent.Keep()
	value, err := m.l.Function("value", 2, m.createEvent)
	if err != nil {
		return err
	}
	if err := m.portProto.DefineDataProperty(kCreateEvent, value, false, false, false); err != nil {
		return err
	}
	for _, t := range []string{"message", "messageerror"} {
		if _, err := r.Call(defineEventHandler, js.Value{}, m.portProto, m.l.Key(t)); err != nil {
			return err
		}
	}
	oninit, err := m.l.Function("oninit", 0, m.oninit)
	if err != nil {
		return err
	}
	if err := m.portProto.DefineDataProperty(onInitSymbol, oninit, false, true, false); err != nil {
		return err
	}
	closeEvent, err := goutil.Subclass(r, "MessagePortCloseEvent", 0, event, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		return m.construct("MessagePortCloseEvent", 166, 5, func(x *goutil.Run) js.Value {
			return x.Do(166, 5, func() (js.Value, error) { return r.Construct(event, c.NewTarget, m.l.Key("close")) })
		})
	})
	if err != nil {
		return err
	}
	m.closeEvent = closeEvent.Keep()
	onclose, err := m.l.Function("onclose", 0, m.onclose)
	if err != nil {
		return err
	}
	if err := m.portProto.DefineDataProperty(onCloseSymbol, onclose, false, false, false); err != nil {
		return err
	}
	if err := m.setFunction(m.portProto, "close", "", 1, m.close); err != nil {
		return err
	}
	custom, err := m.l.Get(m.inspect, "custom")
	if err != nil {
		return err
	}
	inspectPort, err := m.l.Function("inspect", 0, m.inspectPort)
	if err != nil {
		return err
	}
	if err := m.portProto.DefineDataProperty(custom, inspectPort, false, false, false); err != nil {
		return err
	}

	if m.readableStdio, err = m.class("ReadableWorkerStdio", 2, m.readable, m.newReadableStdio,
		ioMethod{"_read", "_read", 0, m.read}); err != nil {
		return err
	}
	if m.writableStdio, err = m.class("WritableWorkerStdio", 2, m.writable, m.newWritableStdio,
		ioMethod{"_writev", "_writev", 2, m.writev}, ioMethod{"_final", "_final", 1, m.final},
		ioMethod{m.kStdioWantsMoreData, "[kStdioWantsMoreDataCallback]", 0, m.wantsMoreData}); err != nil {
		return err
	}
	onMessageEvent, err := m.l.Function("onMessageEvent", 2, m.onMessageEventFn)
	if err != nil {
		return err
	}
	m.onMessageEvent = onMessageEvent.Keep()
	bc, err := m.class("BroadcastChannel", 1, m.eventTarget, m.newBroadcastChannel,
		ioMethod{custom, "[nodejs.util.inspect.custom]", 2, m.inspectChannel},
		ioMethod{"name", "get name", 0, m.channelName},
		ioMethod{"close", "close", 0, m.closeChannel}, ioMethod{"postMessage", "postMessage", 1, m.postChannel},
		ioMethod{"ref", "ref", 0, m.refChannel}, ioMethod{"unref", "unref", 0, m.unrefChannel})
	if err != nil {
		return err
	}
	bcProto, err := m.l.Get(bc, "prototype")
	if err != nil {
		return err
	}
	enumerable, err := m.l.Scope("name", kEnumerableProperty, "close", kEnumerableProperty, "postMessage", kEnumerableProperty)
	if err != nil {
		return err
	}
	if _, err := r.Call(defineProperties, js.Value{}, bcProto, enumerable); err != nil {
		return err
	}
	for _, t := range []string{"message", "messageerror"} {
		if _, err := r.Call(defineEventHandler, js.Value{}, bcProto, m.l.Key(t)); err != nil {
			return err
		}
	}

	fns := make([]js.Value, 4)
	for i, f := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"markAsUncloneable", 1, m.markAsUncloneable}, {"receiveMessageOnPort", 1, m.receiveMessageOnPort},
		{"setupPortReferencing", 3, m.setupPortReferencingFn}, {"createWorkerStdio", 0, m.createWorkerStdio},
	} {
		if fns[i], err = m.l.Function(f.name, f.length, f.fn); err != nil {
			return err
		}
	}
	exports, err := m.l.Scope("drainMessagePort", drain, "messageTypes", m.messageTypes, "kPort", m.kPort,
		"kIncrementsPortRef", m.kIncrementsPortRef, "kWaitingStreams", m.kWaitingStreams,
		"kStdioWantsMoreDataCallback", m.kStdioWantsMoreData, "markAsUncloneable", fns[0],
		"moveMessagePortToContext", move, "MessagePort", portCtor, "MessageChannel", channel,
		"receiveMessageOnPort", fns[1], "setupPortReferencing", fns[2], "ReadableWorkerStdio", m.readableStdio,
		"WritableWorkerStdio", m.writableStdio, "createWorkerStdio", fns[3], "BroadcastChannel", bc)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// setFunction is o.key = function (...) {...}: a function expression, its name name.
func (m *ioMod) setFunction(o js.Value, key, name string, length int, fn js.Func) error {
	f, err := m.l.Function(name, length, fn)
	if err != nil {
		return err
	}
	return m.l.Set(o, key, f)
}

// class makes name, a class extending base whose constructor is init, with methods: a method
// whose name starts with "get " is its key's getter.
func (m *ioMod) class(name string, length int, base js.Value, init js.Func, methods ...ioMethod) (js.Value, error) {
	c, err := goutil.Subclass(m.r, name, length, base, m.r.NewScopedFunction, init)
	if err != nil {
		return js.Value{}, err
	}
	c = c.Keep()
	proto, err := m.l.Get(c, "prototype")
	if err != nil {
		return js.Value{}, err
	}
	for _, cm := range methods {
		fn, err := m.r.NewScopedMethod(cm.name, cm.length, cm.fn)
		if err != nil {
			return js.Value{}, err
		}
		if len(cm.name) > 4 && cm.name[:4] == "get " {
			err = proto.DefineAccessorProperty(cm.key, fn, js.Value{}, false, true)
		} else {
			err = proto.DefineDataProperty(cm.key, fn, true, false, true)
		}
		if err != nil {
			return js.Value{}, err
		}
	}
	return c, nil
}

// run runs body as the function name, called on this, at line:col.
func (m *ioMod) run(name string, line, col int, this js.Value, body func(x *goutil.Run) js.Value) (js.Value, error) {
	return m.l.In(m.f, name, line, col, this, js.Value{}, body)
}

// sub is a call at line:col of io's function name, which runs body in its frame from atLine:atCol.
func (m *ioMod) sub(x *goutil.Run, line, col int, name string, atLine, atCol int, body func(y *goutil.Run) js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return m.run(name, atLine, atCol, js.Value{}, body) })
}

// construct runs body as the constructor of the class name, at line:col.
func (m *ioMod) construct(name string, line, col int, body func(x *goutil.Run) js.Value) (out js.Value, err error) {
	x := &goutil.Run{L: m.l, F: m.f, Name: name, Ctor: true}
	err = m.f.Construct(name, line, col, js.Value{}, func() error {
		out = body(x)
		return x.Err
	})
	return out, err
}

// throwCode is `throw new codes[code](...args)` at line:col.
func (m *ioMod) throwCode(x *goutil.Run, line, col int, code string, args ...js.Value) {
	e := x.Do(line, col, func() (js.Value, error) { return nerrors.New(m.r, "", code, args...) })
	if x.Err == nil {
		x.Fail(m.r.Throw(e))
	}
}

// throwValue is `throw e`.
func (m *ioMod) throwValue(x *goutil.Run, e js.Value) {
	if x.Err == nil {
		x.Fail(m.r.Throw(e))
	}
}

func (m *ioMod) process() js.Value {
	if m.proc.IsUndefined() {
		if p, err := builtin.Require(m.r, "process"); err == nil {
			m.proc = p.Keep()
		}
	}
	return m.proc
}

// lazyMessageEvent(type, init) at line:col: undici's createFastMessageEvent, required at the first.
func (m *ioMod) lazyMessageEvent(x *goutil.Run, line, col int, typ, init js.Value) js.Value {
	return m.sub(x, line, col, "lazyMessageEvent", 99, 10, func(y *goutil.Run) js.Value {
		if m.fastCreate.IsNullish() {
			fetch := y.Do(98, 30, func() (js.Value, error) { return builtin.Require(m.r, "internal/fetch") })
			if fc := y.Get(98, 56, fetch, "createFastMessageEvent"); y.Err == nil {
				m.fastCreate = fc.Keep()
			}
		}
		return y.Call(99, 10, m.fastCreate, js.Value{}, "fastCreateMessageEvent", typ, init)
	})
}

// hasRef is MessagePort.prototype.hasRef = function(): the binding's, a boolean.
func (m *ioMod) hasRef(c js.FunctionCall) (js.Value, error) {
	return m.run("MessagePort.hasRef", 125, 12, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Bool(x.Call(125, 12, m.portHasRef, c.This, "FunctionPrototypeCall").ToBoolean())
	})
}

// createEvent is MessagePort.prototype[kCreateEvent](data, type): a message event is undici's
// MessageEvent of the ports the message carried, any other EventTarget's.
func (m *ioMod) createEvent(c js.FunctionCall) (js.Value, error) {
	data, typ := c.Argument(0), c.Argument(1)
	return m.run("value", 135, 11, c.This, func(x *goutil.Run) js.Value {
		if !goutil.Is(typ, "message") && !goutil.Is(typ, "messageerror") {
			return x.Call(136, 16, m.originalCreateEvent, c.This, "ReflectApply", c.Arguments...)
		}
		ports := x.GetK(138, 25, c.This, m.kCurrentlyReceivingPorts)
		x.SetK(139, 38, c.This, m.kCurrentlyReceivingPorts, js.Value{})
		return m.lazyMessageEvent(x, 140, 14, typ, x.Object("data", data, "ports", ports))
	})
}

// oninit is what the binding runs on each MessagePort it makes: a NodeEventTarget whose 'message'
// listeners ref it.
func (m *ioMod) oninit(c js.FunctionCall) (js.Value, error) {
	return m.run("oninit", 149, 3, c.This, func(x *goutil.Run) js.Value {
		x.Call(149, 3, m.initNodeEventTarget, js.Value{}, "initNodeEventTarget", c.This)
		x.Do(150, 3, func() (js.Value, error) { return m.setupPortReferencing(c.This, c.This, x.Str("message")) })
		x.SetK(151, 34, c.This, m.kCurrentlyReceivingPorts, js.Value{})
		return js.Value{}
	})
}

// onclose is what the binding runs once a port's handle has closed: its 'close' event.
func (m *ioMod) onclose(c js.FunctionCall) (js.Value, error) {
	return m.run("onclose", 172, 8, c.This, func(x *goutil.Run) js.Value {
		fn := x.Get(172, 8, c.This, "dispatchEvent")
		ev := x.Construct(172, 22, m.closeEvent)
		x.CallFn(172, 8, fn, c.This, "this.dispatchEvent", ev)
		return js.Value{}
	})
}

// close is MessagePort.prototype.close = function(cb): cb a 'close' listener, then the binding's.
func (m *ioMod) close(c js.FunctionCall) (js.Value, error) {
	cb := c.Argument(0)
	return m.run("MessagePort.close", 185, 3, js.Value{}, func(x *goutil.Run) js.Value {
		if cb.IsFunction() {
			x.Invoke(184, 10, c.This, "once", "this.once", x.Str("close"), cb)
		}
		x.Call(185, 3, m.portClose, c.This, "FunctionPrototypeCall")
		return js.Value{}
	})
}

// inspectPort is MessagePort.prototype[inspect.custom]: the port's own properties after whether it
// is active and refed; what is no port inspects as itself.
func (m *ioMod) inspectPort(c js.FunctionCall) (js.Value, error) {
	return m.run("inspect", 197, 13, c.This, func(x *goutil.Run) js.Value {
		ref, err := m.r.Call(m.portHasRef, c.This)
		if err != nil {
			if _, ok := goutil.Thrown(err); ok {
				return c.This
			}
			x.Fail(err)
			return js.Value{}
		}
		target, err := m.r.NewObjectWithPrototype(m.portProto)
		if err != nil {
			x.Fail(err)
			return js.Value{}
		}
		var state js.Value
		if ref.IsUndefined() {
			state = x.Object("active", x.Bool(false))
		} else {
			state = x.Object("active", x.Bool(true), "refed", ref)
		}
		return x.Prim(199, 12, m.objectAssign, target, state, c.This)
	})
}

// setupPortReferencingFn is setupPortReferencing(port, eventEmitter, eventName).
func (m *ioMod) setupPortReferencingFn(c js.FunctionCall) (js.Value, error) {
	return m.setupPortReferencing(c.Argument(0), c.Argument(1), c.Argument(2))
}

// setupPortReferencing refs port while eventEmitter has eventName listeners, and starts it when
// the first comes: eventEmitter's newListener and removeListener events count an EventEmitter's,
// its kNewListener and kRemoveListener hooks a NodeEventTarget's.
func (m *ioMod) setupPortReferencing(port, ee, name js.Value) (js.Value, error) {
	return m.run("setupPortReferencing", 215, 8, js.Value{}, func(x *goutil.Run) js.Value {
		x.Invoke(215, 8, port, "unref", "port.unref")
		scope := x.Object("port", port, "eventEmitter", ee, "eventName", name, "origNewListener", js.Value{},
			"origRemoveListener", js.Value{})
		x.Invoke(216, 16, ee, "on", "eventEmitter.on", x.Str("newListener"),
			x.Closure(&m.onNewT, "", 1, m.onNewListener, scope, true))
		x.Invoke(219, 16, ee, "on", "eventEmitter.on", x.Str("removeListener"),
			x.Closure(&m.onRemoveT, "", 1, m.onRemoveListener, scope, true))
		m.hook(x, 222, 39, 223, scope, ee, m.kNewListener, "origNewListener", &m.kNewT, m.newListenerHook)
		m.hook(x, 227, 42, 228, scope, ee, m.kRemoveListener, "origRemoveListener", &m.kRemoveT, m.removeListenerHook)
		return js.Value{}
	})
}

// hook is `const orig = ee[key]; setOwnProperty(ee, key, function(size, type, ...args) {...})`, orig
// read at line:col and set at setLine.
func (m *ioMod) hook(x *goutil.Run, line, col, setLine int, scope, ee, key js.Value, orig string, t **js.FunctionTemplate, fn js.Func) {
	o := x.GetK(line, col, ee, key)
	x.Do(line, col, func() (js.Value, error) { return js.Value{}, m.l.Set(scope, orig, o) })
	x.Call(setLine, 3, m.setOwnProperty, js.Value{}, "setOwnProperty", ee, key, x.Closure(t, "", 2, fn, scope, true))
}

// onNewListener is eventEmitter's newListener listener: newListener(eventEmitter.listenerCount(name))
// for an eventName listener.
func (m *ioMod) onNewListener(c js.FunctionCall) (js.Value, error) {
	return m.onListener(c, 217, 29, 54, m.newListener)
}

func (m *ioMod) onRemoveListener(c js.FunctionCall) (js.Value, error) {
	return m.onListener(c, 220, 29, 57, m.removeListener)
}

func (m *ioMod) onListener(c js.FunctionCall, line, col, countCol int, then func(x *goutil.Run, line, col int, scope, size js.Value)) (js.Value, error) {
	scope, name := c.Data, c.Argument(0)
	return m.run("", line, col, c.This, func(x *goutil.Run) js.Value {
		if name.StrictEquals(m.l.Var(scope, "eventName")) {
			n := x.Invoke(line, countCol, m.l.Var(scope, "eventEmitter"), "listenerCount", "eventEmitter.listenerCount", name)
			then(x, line, col, scope, n)
		}
		return js.Value{}
	})
}

// newListenerHook is the kNewListener hook: newListener(size - 1) for an eventName listener, then
// the hook it replaced.
func (m *ioMod) newListenerHook(c js.FunctionCall) (js.Value, error) {
	scope, size, typ := c.Data, c.Argument(0), c.Argument(1)
	return m.run("", 224, 29, c.This, func(x *goutil.Run) js.Value {
		if typ.StrictEquals(m.l.Var(scope, "eventName")) {
			m.newListener(x, 224, 29, scope, x.Sub(224, 46, size, x.Number(1)))
		}
		return x.Call(225, 12, m.l.Var(scope, "origNewListener"), c.This, "ReflectApply", c.Arguments...)
	})
}

func (m *ioMod) removeListenerHook(c js.FunctionCall) (js.Value, error) {
	scope, size, typ := c.Data, c.Argument(0), c.Argument(1)
	return m.run("", 229, 29, c.This, func(x *goutil.Run) js.Value {
		if typ.StrictEquals(m.l.Var(scope, "eventName")) {
			m.removeListener(x, 229, 29, scope, size)
		}
		return x.Call(230, 12, m.l.Var(scope, "origRemoveListener"), c.This, "ReflectApply", c.Arguments...)
	})
}

// newListener(size), called at line:col: the first listener refs and starts the port.
func (m *ioMod) newListener(x *goutil.Run, line, col int, scope, size js.Value) {
	m.sub(x, line, col, "newListener", 235, 12, func(y *goutil.Run) js.Value {
		if goutil.IsNumber(size, 0) {
			port := m.l.Var(scope, "port")
			y.Invoke(235, 12, port, "ref", "port.ref")
			y.Call(236, 7, m.portStart, port, "FunctionPrototypeCall")
		}
		return js.Value{}
	})
}

// removeListener(size), called at line:col: the last listener gone stops and unrefs the port.
func (m *ioMod) removeListener(x *goutil.Run, line, col int, scope, size js.Value) {
	m.sub(x, line, col, "removeListener", 242, 7, func(y *goutil.Run) js.Value {
		if goutil.IsNumber(size, 0) {
			port := m.l.Var(scope, "port")
			y.Call(242, 7, m.stopPort, js.Value{}, "stopMessagePort", port)
			y.Invoke(243, 12, port, "unref", "port.unref")
		}
		return js.Value{}
	})
}

// postIncrement is `this[kPort][kWaitingStreams]++ === 0`, the expression at col of line, the
// port read at portCol and the count at keyCol.
func (m *ioMod) postIncrement(x *goutil.Run, line, col, portCol, keyCol int, this js.Value) bool {
	port := x.GetK(line, portCol, this, m.kPort)
	old := x.Num(line, col, x.GetK(line, keyCol, port, m.kWaitingStreams))
	x.SetK(line, col, port, m.kWaitingStreams, x.Number(old+1))
	return x.Err == nil && old == 0
}

// preDecrement is `--this[kPort][kWaitingStreams] === 0`, the operator at col of line.
func (m *ioMod) preDecrement(x *goutil.Run, line, col, portCol, keyCol int, this js.Value) bool {
	port := x.GetK(line, portCol, this, m.kPort)
	n := x.Num(line, col, x.GetK(line, keyCol, port, m.kWaitingStreams)) - 1
	x.SetK(line, col, port, m.kWaitingStreams, x.Number(n))
	return x.Err == nil && n == 0
}

// newReadableStdio is ReadableWorkerStdio's constructor(port, name): a Readable that asks the port
// for more data when read, the port refed while it reads.
func (m *ioMod) newReadableStdio(c js.FunctionCall) (js.Value, error) {
	port, name := c.Argument(0), c.Argument(1)
	return m.construct("ReadableWorkerStdio", 251, 5, func(x *goutil.Run) js.Value {
		this := x.Do(251, 5, func() (js.Value, error) { return m.r.Construct(m.readable, c.NewTarget) })
		x.SetK(252, 17, this, m.kPort, port)
		x.SetK(253, 17, this, m.kName, name)
		x.SetK(254, 30, this, m.kIncrementsPortRef, x.Bool(true))
		x.SetK(255, 27, this, m.kStartedReading, x.Bool(false))
		x.Invoke(256, 10, this, "on", "this.on", x.Str("end"), x.Closure(&m.endT, "", 0, m.onEnd, this, false))
		return this
	})
}

// onEnd is the stream's 'end' listener: it unrefs the port when it was the last stream waiting.
func (m *ioMod) onEnd(c js.FunctionCall) (js.Value, error) {
	this := c.Data
	return m.run("", 257, 15, c.This, func(x *goutil.Run) js.Value {
		if x.GetK(257, 15, this, m.kStartedReading).ToBoolean() && x.GetK(257, 40, this, m.kIncrementsPortRef).ToBoolean() {
			if m.preDecrement(x, 258, 13, 19, 26, this) {
				x.Invoke(259, 23, x.GetK(259, 15, this, m.kPort), "unref", "this[kPort].unref")
			}
		}
		return js.Value{}
	})
}

// read is ReadableWorkerStdio's _read(): the port refed at the first, and a request for more data.
func (m *ioMod) read(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.run("_read", 265, 14, this, func(x *goutil.Run) js.Value {
		if !x.GetK(265, 14, this, m.kStartedReading).ToBoolean() && x.GetK(265, 39, this, m.kIncrementsPortRef).ToBoolean() {
			x.SetK(266, 29, this, m.kStartedReading, x.Bool(true))
			if m.postIncrement(x, 267, 9, 15, 22, this) {
				x.Invoke(268, 21, x.GetK(268, 13, this, m.kPort), "ref", "this[kPort].ref")
			}
		}
		port := x.GetK(271, 9, this, m.kPort)
		fn := x.Get(271, 17, port, "postMessage")
		msg := x.Object("type", x.Get(272, 26, m.messageTypes, "STDIO_WANTS_MORE_DATA"), "stream", x.GetK(273, 19, this, m.kName))
		x.CallFn(271, 17, fn, port, "this[kPort].postMessage", msg)
		return js.Value{}
	})
}

// newWritableStdio is WritableWorkerStdio's constructor(port, name): a Writable whose writes the
// port carries, each completing when the other side asks for more.
func (m *ioMod) newWritableStdio(c js.FunctionCall) (js.Value, error) {
	port, name := c.Argument(0), c.Argument(1)
	return m.construct("WritableWorkerStdio", 280, 5, func(x *goutil.Run) js.Value {
		opts := x.Object("decodeStrings", x.Bool(false))
		this := x.Do(280, 5, func() (js.Value, error) { return m.r.Construct(m.writable, c.NewTarget, opts) })
		x.SetK(281, 17, this, m.kPort, port)
		x.SetK(282, 17, this, m.kName, name)
		x.SetK(283, 29, this, m.kWritableCallback, x.Null())
		return this
	})
}

// writev is WritableWorkerStdio's _writev(chunks, cb): the chunks posted as one payload; cb waits
// for the other side, unless the process is exiting.
func (m *ioMod) writev(c js.FunctionCall) (js.Value, error) {
	this, chunks, cb := c.This, c.Argument(0), c.Argument(1)
	return m.run("_writev", 287, 20, this, func(x *goutil.Run) js.Value {
		toSend := x.Construct(287, 20, m.array, x.Get(287, 37, chunks, "length"))
		for i := 0; x.Err == nil && x.Lt(290, 23, x.Number(float64(i)), x.Get(290, 32, chunks, "length")); i++ {
			idx := x.Number(float64(i))
			item := x.GetK(291, 41, chunks, idx)
			o := x.Object("chunk", x.Get(291, 15, item, "chunk"), "encoding", x.Get(291, 22, item, "encoding"))
			x.SetK(292, 17, toSend, idx, o)
		}
		m.postPayload(x, 295, this, toSend)
		if x.Get(300, 17, m.process(), "_exiting").ToBoolean() {
			x.Call(301, 7, cb, js.Value{}, "cb")
			return js.Value{}
		}
		x.SetK(305, 31, this, m.kWritableCallback, cb)
		if m.postIncrement(x, 306, 11, 15, 22, this) {
			x.Invoke(307, 21, x.GetK(307, 13, this, m.kPort), "ref", "this[kPort].ref")
		}
		return js.Value{}
	})
}

// postPayload is this[kPort].postMessage({ type: messageTypes.STDIO_PAYLOAD, stream: this[kName],
// chunks }) at line.
func (m *ioMod) postPayload(x *goutil.Run, line int, this, chunks js.Value) {
	port := x.GetK(line, 9, this, m.kPort)
	fn := x.Get(line, 17, port, "postMessage")
	msg := x.Object("type", x.Get(line+1, 26, m.messageTypes, "STDIO_PAYLOAD"), "stream", x.GetK(line+2, 19, this, m.kName), "chunks", chunks)
	x.CallFn(line, 17, fn, port, "this[kPort].postMessage", msg)
}

// final is WritableWorkerStdio's _final(cb): the end, a null chunk, posted.
func (m *ioMod) final(c js.FunctionCall) (js.Value, error) {
	this, cb := c.This, c.Argument(0)
	return m.run("_final", 312, 17, this, func(x *goutil.Run) js.Value {
		m.postPayload(x, 312, this, x.Array(x.Object("chunk", x.Null(), "encoding", x.Str(""))))
		x.Call(317, 5, cb, js.Value{}, "cb")
		return js.Value{}
	})
}

// wantsMoreData is WritableWorkerStdio's [kStdioWantsMoreDataCallback](): the waiting write done.
func (m *ioMod) wantsMoreData(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.run("[kStdioWantsMoreDataCallback]", 321, 20, this, func(x *goutil.Run) js.Value {
		cb := x.GetK(321, 20, this, m.kWritableCallback)
		if !cb.ToBoolean() {
			return js.Value{}
		}
		x.SetK(323, 31, this, m.kWritableCallback, x.Null())
		x.Call(324, 7, cb, js.Value{}, "cb")
		if m.preDecrement(x, 325, 11, 17, 24, this) {
			x.Invoke(326, 21, x.GetK(326, 13, this, m.kPort), "unref", "this[kPort].unref")
		}
		return js.Value{}
	})
}

// createWorkerStdio is a worker's stdin, stdout and stderr over its environment's port.
func (m *ioMod) createWorkerStdio(js.FunctionCall) (js.Value, error) {
	return m.run("createWorkerStdio", 332, 16, js.Value{}, func(x *goutil.Run) js.Value {
		port := x.Call(332, 16, m.getEnvMessagePort, js.Value{}, "getEnvMessagePort")
		x.SetK(333, 25, port, m.kWaitingStreams, x.Number(0))
		stdin := x.Construct(335, 12, m.readableStdio, port, x.Str("stdin"))
		stdout := x.Construct(336, 13, m.writableStdio, port, x.Str("stdout"))
		stderr := x.Construct(337, 13, m.writableStdio, port, x.Str("stderr"))
		return x.Object("stdin", stdin, "stdout", stdout, "stderr", stderr)
	})
}

// receiveMessageOnPort(port) is { message } of the message port holds first, or undefined; a
// BroadcastChannel's is its handle's.
func (m *ioMod) receiveMessageOnPort(c js.FunctionCall) (js.Value, error) {
	port := c.Argument(0)
	return m.run("receiveMessageOnPort", 342, 19, js.Value{}, func(x *goutil.Run) js.Value {
		arg := port
		if !port.IsNullish() {
			if h := x.GetK(342, 47, port, m.kHandle); !h.IsNullish() {
				arg = h
			}
		}
		msg := x.Call(342, 19, m.receive, js.Value{}, "receiveMessageOnPort_", arg)
		if x.Err != nil || msg.StrictEquals(m.b.noMessage) {
			return js.Value{}
		}
		return x.Object("message", msg)
	})
}

// onMessageEventFn is onMessageEvent(type, data), bound to a BroadcastChannel: the event of a
// message its handle got.
func (m *ioMod) onMessageEventFn(c js.FunctionCall) (js.Value, error) {
	typ, data := c.Argument(0), c.Argument(1)
	return m.run("onMessageEvent", 348, 8, c.This, func(x *goutil.Run) js.Value {
		fn := x.Get(348, 8, c.This, "dispatchEvent")
		ev := m.lazyMessageEvent(x, 348, 22, typ, x.Object("data", data))
		x.CallFn(348, 8, fn, c.This, "this.dispatchEvent", ev)
		return js.Value{}
	})
}

// isBroadcastChannel(v), called at line:col.
func (m *ioMod) isBroadcastChannel(x *goutil.Run, line, col int, v js.Value) bool {
	if x.Err != nil || v.IsNullish() {
		return false
	}
	t := m.sub(x, line, col, "isBroadcastChannel", 352, 17, func(y *goutil.Run) js.Value {
		return y.GetK(352, 17, v, m.kType)
	})
	return goutil.Is(t, "BroadcastChannel")
}

// channel is a BroadcastChannel method's check of this, at its lines: ERR_INVALID_THIS when this
// is none.
func (m *ioMod) channel(x *goutil.Run, line int, this js.Value) bool {
	if m.isBroadcastChannel(x, line, 10, this) {
		return true
	}
	if x.Err == nil {
		m.throwCode(x, line+1, 13, "ERR_INVALID_THIS", x.Str("BroadcastChannel"))
	}
	return false
}

// newBroadcastChannel is BroadcastChannel's constructor(name): a port of the channel name, whose
// messages it dispatches.
func (m *ioMod) newBroadcastChannel(c js.FunctionCall) (js.Value, error) {
	return m.construct("BroadcastChannel", 360, 9, func(x *goutil.Run) js.Value {
		if len(c.Arguments) == 0 {
			m.throwCode(x, 361, 13, "ERR_MISSING_ARGS", x.Str("name"))
			return js.Value{}
		}
		this := x.Do(362, 5, func() (js.Value, error) { return m.r.Construct(m.eventTarget, c.NewTarget) })
		x.SetK(363, 17, this, m.kType, x.Str("BroadcastChannel"))
		x.SetK(364, 17, this, m.kName, x.ToStr(364, 22, c.Argument(0)))
		handle := x.Call(365, 21, m.broadcastChannel, js.Value{}, "broadcastChannel", x.GetK(365, 42, this, m.kName))
		x.SetK(365, 19, this, m.kHandle, handle)
		x.SetK(366, 22, this, m.kOnMessage, x.Prim(366, 24, m.bind, m.onMessageEvent, this, x.Str("message")))
		x.SetK(367, 27, this, m.kOnMessageError, x.Prim(368, 7, m.bind, m.onMessageEvent, this, x.Str("messageerror")))
		m.handleListener(x, 369, 37, this, "on", "message", m.kOnMessage)
		m.handleListener(x, 370, 42, this, "on", "messageerror", m.kOnMessageError)
		return this
	})
}

// handleListener is this[kHandle][method](type, this[key]) at line, this[key] read at keyCol.
func (m *ioMod) handleListener(x *goutil.Run, line, keyCol int, this js.Value, method, typ string, key js.Value) {
	h := x.GetK(line, 9, this, m.kHandle)
	fn := x.Get(line, 19, h, method)
	x.CallFn(line, 19, fn, h, "this[kHandle]."+method, x.Str(typ), x.GetK(line, keyCol, this, key))
}

// inspectChannel is BroadcastChannel's [inspect.custom](depth, options): its name and whether it
// is open.
func (m *ioMod) inspectChannel(c js.FunctionCall) (js.Value, error) {
	this, depth, options := c.This, c.Argument(0), c.Argument(1)
	return m.run("[nodejs.util.inspect.custom]", 375, 13, js.Value{}, func(x *goutil.Run) js.Value {
		if !m.channel(x, 374, this) {
			return js.Value{}
		}
		if x.Lt(376, 15, depth, x.Number(0)) {
			return x.Str("BroadcastChannel")
		}
		opts := x.Object()
		x.Do(380, 7, func() (js.Value, error) { return js.Value{}, opts.CopyDataProperties(options) })
		d := x.Get(381, 22, options, "depth")
		if x.Err != nil {
			return js.Value{}
		}
		if d.IsNullish() {
			d = x.Null()
		} else {
			d = x.Sub(381, 59, x.Get(381, 53, options, "depth"), x.Number(1))
		}
		x.Do(381, 7, func() (js.Value, error) { return js.Value{}, m.l.Define(opts, "depth", d) })
		state := x.Object("name", x.GetK(385, 17, this, m.kName), "active", x.Bool(!x.GetK(386, 19, this, m.kHandle).IsUndefined()))
		s := x.Call(384, 32, m.inspect, js.Value{}, "inspect", state, opts)
		return x.Add(384, 32, x.Str("BroadcastChannel "), x.ToStr(384, 32, s))
	})
}

// channelName is BroadcastChannel's name getter.
func (m *ioMod) channelName(c js.FunctionCall) (js.Value, error) {
	return m.run("get name", 395, 13, js.Value{}, func(x *goutil.Run) js.Value {
		if !m.channel(x, 394, c.This) {
			return js.Value{}
		}
		return x.GetK(396, 16, c.This, m.kName)
	})
}

// closeChannel is BroadcastChannel's close(): its handle's listeners off and the handle closed.
func (m *ioMod) closeChannel(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.run("close", 404, 13, this, func(x *goutil.Run) js.Value {
		if !m.channel(x, 403, this) {
			return js.Value{}
		}
		if h := x.GetK(405, 13, this, m.kHandle); x.Err != nil || h.IsUndefined() {
			return js.Value{}
		}
		m.handleListener(x, 407, 38, this, "off", "message", m.kOnMessage)
		m.handleListener(x, 408, 43, this, "off", "messageerror", m.kOnMessageError)
		x.SetK(409, 22, this, m.kOnMessage, js.Value{})
		x.SetK(410, 27, this, m.kOnMessageError, js.Value{})
		x.Invoke(411, 19, x.GetK(411, 9, this, m.kHandle), "close", "this[kHandle].close")
		x.SetK(412, 19, this, m.kHandle, js.Value{})
		return js.Value{}
	})
}

// postChannel is BroadcastChannel's postMessage(message): message to the channel's other ports.
func (m *ioMod) postChannel(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.run("postMessage", 422, 13, this, func(x *goutil.Run) js.Value {
		if !m.channel(x, 421, this) {
			return js.Value{}
		}
		if len(c.Arguments) == 0 {
			m.throwCode(x, 424, 13, "ERR_MISSING_ARGS", x.Str("message"))
			return js.Value{}
		}
		if h := x.GetK(425, 13, this, m.kHandle); x.Err == nil && h.IsUndefined() {
			m.throwValue(x, x.Construct(426, 13, m.domException, x.Str("BroadcastChannel is closed."), x.Str("InvalidStateError")))
			return js.Value{}
		}
		h := x.GetK(427, 13, this, m.kHandle)
		fn := x.Get(427, 23, h, "postMessage")
		if res := x.CallFn(427, 23, fn, h, "this[kHandle].postMessage", c.Argument(0)); x.Err == nil && res.IsUndefined() {
			m.throwValue(x, x.Construct(428, 13, m.domException, x.Str("Message could not be posted.")))
		}
		return js.Value{}
	})
}

// refChannel is BroadcastChannel's ref(): its handle refed.
func (m *ioMod) refChannel(c js.FunctionCall) (js.Value, error) {
	return m.refOrUnref(c, "ref", 439)
}

func (m *ioMod) unrefChannel(c js.FunctionCall) (js.Value, error) {
	return m.refOrUnref(c, "unref", 454)
}

func (m *ioMod) refOrUnref(c js.FunctionCall, method string, line int) (js.Value, error) {
	this := c.This
	return m.run(method, line+1, 13, this, func(x *goutil.Run) js.Value {
		if !m.channel(x, line, this) {
			return js.Value{}
		}
		if x.GetK(line+2, 13, this, m.kHandle).ToBoolean() {
			x.Invoke(line+3, 21, x.GetK(line+3, 11, this, m.kHandle), method, "this[kHandle]."+method)
		}
		return this
	})
}

// markAsUncloneable(obj) takes cloneable out of obj's transfer mode: postMessage and
// structuredClone then refuse it.
func (m *ioMod) markAsUncloneable(c js.FunctionCall) (js.Value, error) {
	obj := c.Argument(0)
	if !obj.IsObject() {
		return js.Value{}, nil
	}
	return m.run("markAsUncloneable", 475, 6, js.Value{}, func(x *goutil.Run) js.Value {
		old := x.Do(475, 6, func() (js.Value, error) { return obj.GetKey(m.transferMode) })
		mode := toInt32(x.Num(475, 37, old)) &^ m.kCloneable
		x.Do(475, 37, func() (js.Value, error) { return js.Value{}, obj.SetKey(m.transferMode, mode) })
		return js.Value{}
	})
}

// toInt32 is ECMAScript's ToInt32 of a number.
func toInt32(f float64) int32 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return int32(uint32(int64(math.Mod(math.Trunc(f), 1<<32))))
}
