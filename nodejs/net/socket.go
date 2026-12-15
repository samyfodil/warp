package net

import (
	"math"
	"runtime"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
)

// socketMod is node's net.Socket (lib/net.js, docs/84): the class and what it does with its handle,
// in Go. Its state stays where node keeps it, in the socket's own properties, reached by PropKeys;
// its writes and reads are Go calls into internal/stream_base_commons and the handle. Its connect is
// connect.go; the "net" module (netmod.go) takes it from internal/net/socket.
type socketMod struct {
	r    *js.Runtime
	loop *eventloop.EventLoop
	tm   *eventloop.Timers
	dbg  *builtin.Debug
	sbc  *streambase.Commons

	ctor, proto, duplexCtor, duplexProto, tcpCtor, tcpProto, pipeCtor, pipeProto js.Value
	shutdownWrap, bufferProto, process                                           js.Value
	tcpServer, tcpSocket, pipeServer, pipeSocket                                 js.Value

	asyncID, owner, kTimeout, kLastWriteQueueSize, kSetNoDelay, kSetKeepAlive js.Value
	kSetKeepAliveInitialDelay, kBytesRead, kBytesWritten, symbolDispose       js.Value

	errnoException, genericNodeError, errInvalidArgValue, errInvalidArgType      js.Value
	errInvalidFdType, errInvalidHandleType, errSocketClosed, errClosedBeforeConn js.Value
	validateNumber, validateInt32, validateAbortSignal, isUint8Array             js.Value
	guessHandleType, newAsyncID, defaultTriggerAsyncIDScope                      js.Value
	queueMicrotask, makeSyncWrite, addAbortListener, isBlockList, byteLength     js.Value

	noop, onReadableStreamEnd, writeAfterFIN, afterShutdown, emitCloseNT js.Value
	initSocketHandle, createHandle, getNewAsyncID                        js.Value

	unrefTimer, final, read, reset, getpeername, getsockname, writeGeneric goutil.HostFn

	finalOnConnect, closed, readOnConnect, resetOnConnect, resetClosed *js.FunctionTemplate
	closeLater, writeOnConnect, writeOnClose, onAbort, listenAbort     *js.FunctionTemplate

	uvENOTCONN float64
	k          socketKeys
	cn         connectState
	null, fls  js.Value
}

type socketKeys struct {
	connecting, hadError, parent, host, closeAfterHandlingError, allowHalfOpen        js.PropKey
	emitClose, autoDestroy, decodeStrings, handle, fd, onread, buffer, callback       js.PropKey
	noDelay, keepAlive, keepAliveInitialDelay, readable, pauseOnCreate, manualStart   js.PropKey
	reading, readStop, readStart, readableFlowing, signal, server, uServer, blockList js.PropKey
	objectMode, readableObjectMode, writableObjectMode, pendingData, pendingEncoding  js.PropKey
	sockname, peername, undestroy, on, once, off, emit, destroy, destroyed, writable  js.PropKey
	writableEnded, writableFinished, writableLength, writableBuffer, refresh          js.PropKey
	writeQueueSize, setNoDelay, setKeepAlive, getpeername, getsockname, bytesRead     js.PropKey
	bytesWritten, close, reset, resetAndClosing, connections, emitCloseIfDrained      js.PropKey
	oncomplete, shutdown, useUserBuffer, open, getAsyncID, setBlocking, write         js.PropKey
	writev, uWrite, chunk, encoding, allBuffers, aborted, uAborted, length, end       js.PropKey
	pause, resume, read, bytesDispatched, address, family, port, code, stderr         js.PropKey
	nextTick, uRead                                                                   js.PropKey
}

type socketKey struct{}

func init() {
	builtin.RegisterInternal("internal/net/socket", loadSocket)
}

func loadSocket(r *js.Runtime, module js.Value) error {
	m := &socketMod{r: r, loop: eventloop.Get(r), dbg: builtin.Debuglog(r, "net")}
	if err := m.lookups(); err != nil {
		return err
	}
	if err := m.connectLookups(); err != nil {
		return err
	}
	if err := m.functions(); err != nil {
		return err
	}
	if err := m.connectFunctions(); err != nil {
		return err
	}
	if err := m.class(); err != nil {
		return err
	}
	r.SetData(socketKey{}, m)
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, e := range []struct {
		name string
		v    js.Value
	}{
		{"Socket", m.ctor}, {"initSocketHandle", m.initSocketHandle}, {"createHandle", m.createHandle},
		{"getNewAsyncId", m.getNewAsyncID}, {"emitCloseNT", m.emitCloseNT},
		{"kSetNoDelay", m.kSetNoDelay}, {"kSetKeepAlive", m.kSetKeepAlive},
		{"kSetKeepAliveInitialDelay", m.kSetKeepAliveInitialDelay},
		{"normalizeArgs", m.cn.normalizeArgs}, {"checkBindError", m.cn.checkBindError},
		{"getDefaultAutoSelectFamily", m.cn.getDefaultFamily},
		{"setDefaultAutoSelectFamily", m.cn.setDefaultFamily},
		{"getDefaultAutoSelectFamilyAttemptTimeout", m.cn.getDefaultAttemptTimeout},
		{"setDefaultAutoSelectFamilyAttemptTimeout", m.cn.setDefaultAttemptTimeout},
	} {
		if err := exports.Set(e.name, e.v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

func (m *socketMod) lookups() error {
	r := m.r
	var err error
	if m.sbc, err = streambase.CommonsOf(r); err != nil {
		return err
	}
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{
		{&m.kLastWriteQueueSize, "lastWriteQueueSize"}, {&m.kSetNoDelay, "kSetNoDelay"},
		{&m.kSetKeepAlive, "kSetKeepAlive"}, {&m.kSetKeepAliveInitialDelay, "kSetKeepAliveInitialDelay"},
		{&m.kBytesRead, "kBytesRead"}, {&m.kBytesWritten, "kBytesWritten"},
	} {
		sym, err := r.NewSymbol(s.desc)
		if err != nil {
			return err
		}
		*s.dst = sym.Keep()
	}
	if m.symbolDispose, err = r.Symbol("dispose"); err != nil {
		return err
	}
	m.symbolDispose = m.symbolDispose.Keep()
	for _, x := range []struct {
		module, path string
		dst          *js.Value
	}{
		{"stream", "Duplex", &m.duplexCtor},
		{"internal/errors", "ErrnoException", &m.errnoException},
		{"internal/errors", "genericNodeError", &m.genericNodeError},
		{"internal/errors", "codes.ERR_INVALID_ARG_VALUE", &m.errInvalidArgValue},
		{"internal/errors", "codes.ERR_INVALID_ARG_TYPE", &m.errInvalidArgType},
		{"internal/errors", "codes.ERR_INVALID_FD_TYPE", &m.errInvalidFdType},
		{"internal/errors", "codes.ERR_INVALID_HANDLE_TYPE", &m.errInvalidHandleType},
		{"internal/errors", "codes.ERR_SOCKET_CLOSED", &m.errSocketClosed},
		{"internal/errors", "codes.ERR_SOCKET_CLOSED_BEFORE_CONNECTION", &m.errClosedBeforeConn},
		{"internal/validators", "validateNumber", &m.validateNumber},
		{"internal/validators", "validateInt32", &m.validateInt32},
		{"internal/validators", "validateAbortSignal", &m.validateAbortSignal},
		{"internal/util/types", "isUint8Array", &m.isUint8Array},
		{"internal/util", "guessHandleType", &m.guessHandleType},
		{"internal/async_hooks", "newAsyncId", &m.newAsyncID},
		{"internal/async_hooks", "defaultTriggerAsyncIdScope", &m.defaultTriggerAsyncIDScope},
		{"internal/async_hooks", "symbols.async_id_symbol", &m.asyncID},
		{"internal/async_hooks", "symbols.owner_symbol", &m.owner},
		{"internal/process/task_queues", "queueMicrotask", &m.queueMicrotask},
		{"internal/net", "makeSyncWrite", &m.makeSyncWrite},
		{"internal/events/abort_listener", "addAbortListener", &m.addAbortListener},
		{"buffer", "Buffer.prototype", &m.bufferProto},
		{"buffer", "Buffer.byteLength", &m.byteLength},
	} {
		v, err := builtin.Require(r, x.module)
		if err != nil {
			return err
		}
		for _, name := range splitPath(x.path) {
			if v, err = v.Get(name); err != nil {
				return err
			}
		}
		*x.dst = v.Keep()
	}
	if m.tm, err = eventloop.TimersOf(r); err != nil {
		return err
	}
	m.kTimeout = m.tm.KTimeout()
	if m.duplexProto, err = m.duplexCtor.Get("prototype"); err != nil {
		return err
	}
	m.duplexProto = m.duplexProto.Keep()
	for _, b := range []struct {
		binding, path string
		dst           *js.Value
	}{
		{"stream_wrap", "ShutdownWrap", &m.shutdownWrap},
		{"tcp_wrap", "TCP", &m.tcpCtor}, {"tcp_wrap", "TCP.prototype", &m.tcpProto},
		{"tcp_wrap", "constants.SERVER", &m.tcpServer}, {"tcp_wrap", "constants.SOCKET", &m.tcpSocket},
		{"pipe_wrap", "Pipe", &m.pipeCtor}, {"pipe_wrap", "Pipe.prototype", &m.pipeProto},
		{"pipe_wrap", "constants.SERVER", &m.pipeServer}, {"pipe_wrap", "constants.SOCKET", &m.pipeSocket},
	} {
		v, err := builtin.Binding(r, b.binding)
		if err != nil {
			return err
		}
		for _, name := range splitPath(b.path) {
			if v, err = v.Get(name); err != nil {
				return err
			}
		}
		*b.dst = v.Keep()
	}
	if m.process, err = goutil.Global(r, "process"); err != nil {
		return err
	}
	m.process = m.process.Keep()
	enotconn, _ := builtin.UVErrno("ENOTCONN")
	m.uvENOTCONN = float64(enotconn)
	if m.null, err = r.ToValue(nil); err != nil {
		return err
	}
	m.fls = r.Bool(false)
	return m.keys()
}

func (m *socketMod) keys() error {
	for _, k := range []struct {
		dst  *js.PropKey
		name string
	}{
		{&m.k.connecting, "connecting"}, {&m.k.hadError, "_hadError"}, {&m.k.parent, "_parent"},
		{&m.k.host, "_host"}, {&m.k.closeAfterHandlingError, "_closeAfterHandlingError"},
		{&m.k.allowHalfOpen, "allowHalfOpen"}, {&m.k.emitClose, "emitClose"},
		{&m.k.autoDestroy, "autoDestroy"}, {&m.k.decodeStrings, "decodeStrings"},
		{&m.k.handle, "handle"}, {&m.k.fd, "fd"}, {&m.k.onread, "onread"}, {&m.k.buffer, "buffer"},
		{&m.k.callback, "callback"}, {&m.k.noDelay, "noDelay"}, {&m.k.keepAlive, "keepAlive"},
		{&m.k.keepAliveInitialDelay, "keepAliveInitialDelay"}, {&m.k.readable, "readable"},
		{&m.k.pauseOnCreate, "pauseOnCreate"}, {&m.k.manualStart, "manualStart"},
		{&m.k.reading, "reading"}, {&m.k.readStop, "readStop"}, {&m.k.readStart, "readStart"},
		{&m.k.readableFlowing, "readableFlowing"}, {&m.k.signal, "signal"}, {&m.k.server, "server"},
		{&m.k.uServer, "_server"}, {&m.k.blockList, "blockList"}, {&m.k.objectMode, "objectMode"},
		{&m.k.readableObjectMode, "readableObjectMode"}, {&m.k.writableObjectMode, "writableObjectMode"},
		{&m.k.pendingData, "_pendingData"}, {&m.k.pendingEncoding, "_pendingEncoding"},
		{&m.k.sockname, "_sockname"}, {&m.k.peername, "_peername"}, {&m.k.undestroy, "_undestroy"},
		{&m.k.on, "on"}, {&m.k.once, "once"}, {&m.k.off, "off"}, {&m.k.emit, "emit"},
		{&m.k.destroy, "destroy"}, {&m.k.destroyed, "destroyed"}, {&m.k.writable, "writable"},
		{&m.k.writableEnded, "writableEnded"}, {&m.k.writableFinished, "writableFinished"},
		{&m.k.writableLength, "writableLength"}, {&m.k.writableBuffer, "writableBuffer"},
		{&m.k.refresh, "refresh"}, {&m.k.writeQueueSize, "writeQueueSize"},
		{&m.k.setNoDelay, "setNoDelay"}, {&m.k.setKeepAlive, "setKeepAlive"},
		{&m.k.getpeername, "getpeername"}, {&m.k.getsockname, "getsockname"},
		{&m.k.bytesRead, "bytesRead"}, {&m.k.bytesWritten, "bytesWritten"}, {&m.k.close, "close"},
		{&m.k.reset, "reset"}, {&m.k.resetAndClosing, "resetAndClosing"},
		{&m.k.connections, "_connections"}, {&m.k.emitCloseIfDrained, "_emitCloseIfDrained"},
		{&m.k.oncomplete, "oncomplete"}, {&m.k.shutdown, "shutdown"},
		{&m.k.useUserBuffer, "useUserBuffer"}, {&m.k.open, "open"}, {&m.k.getAsyncID, "getAsyncId"},
		{&m.k.setBlocking, "setBlocking"}, {&m.k.write, "write"}, {&m.k.writev, "_writev"},
		{&m.k.uWrite, "_write"}, {&m.k.chunk, "chunk"}, {&m.k.encoding, "encoding"},
		{&m.k.allBuffers, "allBuffers"}, {&m.k.aborted, "aborted"}, {&m.k.uAborted, "_aborted"},
		{&m.k.length, "length"}, {&m.k.end, "end"}, {&m.k.pause, "pause"}, {&m.k.resume, "resume"},
		{&m.k.read, "read"}, {&m.k.bytesDispatched, "_bytesDispatched"}, {&m.k.address, "address"},
		{&m.k.family, "family"}, {&m.k.port, "port"}, {&m.k.code, "code"}, {&m.k.stderr, "stderr"},
		{&m.k.nextTick, "nextTick"}, {&m.k.uRead, "_read"},
	} {
		var err error
		if *k.dst, err = m.r.PropKey(k.name); err != nil {
			return err
		}
	}
	return nil
}

// functions makes the module's own functions and the templates of the functions a call makes.
func (m *socketMod) functions() error {
	r := m.r
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&m.noop, "noop", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil }},
		{&m.onReadableStreamEnd, "onReadableStreamEnd", 0, m.onReadableStreamEndJS},
		{&m.writeAfterFIN, "writeAfterFIN", 3, m.writeAfterFINJS},
		{&m.afterShutdown, "afterShutdown", 0, m.afterShutdownJS},
		{&m.emitCloseNT, "emitCloseNT", 1, m.emitCloseNTJS},
		{&m.initSocketHandle, "initSocketHandle", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.initHandle(c.Argument(0))
		}},
		{&m.createHandle, "createHandle", 2, func(c js.FunctionCall) (js.Value, error) {
			return m.newHandle(c.Argument(0), c.Argument(1).ToBoolean())
		}},
		{&m.getNewAsyncID, "getNewAsyncId", 1, func(c js.FunctionCall) (js.Value, error) {
			return m.asyncIDOf(c.Argument(0))
		}},
	} {
		v, err := r.NewLentMethod(f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		*f.dst = v.Keep()
	}
	if err := streambase.DirectOncomplete(r, goutil.HostFn{V: m.afterShutdown, Fn: m.afterShutdownJS}); err != nil {
		return err
	}
	for _, t := range []struct {
		dst    **js.FunctionTemplate
		name   string
		length int
		fn     js.Func
	}{
		{&m.finalOnConnect, "", 0, m.finalOnConnectJS},
		{&m.closed, "", 0, m.closedJS},
		{&m.readOnConnect, "", 0, m.readOnConnectJS},
		{&m.resetOnConnect, "", 0, m.resetOnConnectJS},
		{&m.resetClosed, "", 0, m.resetClosedJS},
		{&m.closeLater, "", 0, m.closeLaterJS},
		{&m.writeOnConnect, "connect", 0, m.writeOnConnectJS},
		{&m.writeOnClose, "onClose", 0, m.writeOnCloseJS},
		{&m.onAbort, "onAbort", 0, m.onAbortJS},
		{&m.listenAbort, "", 0, m.listenAbortJS},
	} {
		tmpl, err := r.NewFunctionTemplate(t.name, t.length, t.fn)
		if err != nil {
			return err
		}
		*t.dst = tmpl
	}
	return nil
}

// class makes Socket and its prototype, whose properties come in node's order.
func (m *socketMod) class() error {
	r := m.r
	ctor, err := r.NewLentConstructor("Socket", m.construct)
	if err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("length", r.Number(1), false, false, true); err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	m.ctor, m.proto = ctor.Keep(), proto.Keep()
	if err := proto.SetPrototype(m.duplexProto); err != nil {
		return err
	}
	if err := ctor.SetPrototype(m.duplexCtor); err != nil {
		return err
	}
	type method struct {
		key    any
		name   string
		length int
		fn     js.Func
		dst    *goutil.HostFn
	}
	type getter struct {
		key          any
		name         string
		fn           js.Func
		enumerable   bool
		configurable bool
	}
	method0 := func(mt method) error {
		f, err := r.NewLentMethod(mt.name, mt.length, mt.fn)
		if err != nil {
			return err
		}
		if mt.dst != nil {
			*mt.dst = goutil.HostFn{V: f.Keep(), Fn: mt.fn}
			if s, ok := mt.key.(string); ok {
				if mt.dst.K, err = r.PropKey(s); err != nil {
					return err
				}
			}
		}
		return proto.DefineDataProperty(mt.key, f, true, true, true)
	}
	getter0 := func(g getter) error {
		f, err := r.NewLentMethod(g.name, 0, g.fn)
		if err != nil {
			return err
		}
		return proto.DefineAccessorProperty(g.key, f, js.Value{}, g.enumerable, g.configurable)
	}
	for _, p := range []any{
		method{"_unrefTimer", "_unrefTimer", 0, m.unrefTimerJS, &m.unrefTimer},
		method{"_final", "", 1, m.finalJS, &m.final},
		"setTimeout",
		method{"_onTimeout", "", 0, m.onTimeoutJS, nil},
		method{"setNoDelay", "", 1, m.setNoDelayJS, nil},
		method{"setKeepAlive", "", 2, m.setKeepAliveJS, nil},
		method{"address", "", 0, m.addressJS, nil},
		getter{"_connecting", "get", m.connectingGet, false, false},
		getter{"pending", "get", m.pendingGet, false, true},
		getter{"readyState", "get", m.readyStateGet, false, false},
		getter{"bufferSize", "get", m.bufferSizeGet, false, false},
		getter{m.sbc.KUpdateTimer, "get", m.updateTimerGet, false, false},
		method{"_read", "", 1, m.readUnderJS, nil},
		method{"end", "", 3, m.endJS, nil},
		method{"resetAndDestroy", "", 0, m.resetAndDestroyJS, nil},
		method{"pause", "", 0, m.pauseJS, nil},
		method{"resume", "", 0, m.resumeJS, nil},
		method{"read", "", 1, m.readJS, &m.read},
		method{"destroySoon", "", 0, m.destroySoonJS, nil},
		method{"_destroy", "", 2, m.destroyJS, nil},
		method{"_reset", "", 0, m.resetJS, &m.reset},
		method{"_getpeername", "", 0, m.getpeernameJS, &m.getpeername},
		getter{"bytesRead", "bytesRead", m.bytesReadGet, true, false},
		getter{"remoteAddress", "remoteAddress", m.peerGet(m.k.address), true, false},
		getter{"remoteFamily", "remoteFamily", m.peerGet(m.k.family), true, false},
		getter{"remotePort", "remotePort", m.peerGet(m.k.port), true, false},
		method{"_getsockname", "", 0, m.getsocknameJS, &m.getsockname},
		getter{"localAddress", "localAddress", m.sockGet(m.k.address), true, false},
		getter{"localPort", "localPort", m.sockGet(m.k.port), true, false},
		getter{"localFamily", "localFamily", m.sockGet(m.k.family), true, false},
		method{m.sbc.KAfterAsyncWrite, "", 0, m.afterAsyncWriteJS, nil},
		method{"_writeGeneric", "", 4, m.writeGenericJS, &m.writeGeneric},
		method{"_writev", "", 2, m.writevJS, nil},
		method{"_write", "", 3, m.writeJS, nil},
		getter{"_bytesDispatched", "_bytesDispatched", m.bytesDispatchedGet, true, false},
		getter{"bytesWritten", "bytesWritten", m.bytesWrittenGet, true, false},
		method{"connect", "", 0, m.connectJS, nil},
		method{m.cn.kReinitializeHandle, "reinitializeHandle", 1, m.reinitializeHandleJS, nil},
		method{"ref", "", 0, m.refJS, nil},
		method{"unref", "", 0, m.unrefJS, nil},
	} {
		switch p := p.(type) {
		case method:
			err = method0(p)
		case getter:
			err = getter0(p)
		case string:
			err = proto.DefineDataProperty(p, m.sbc.SetStreamTimeout, true, true, true)
		}
		if err != nil {
			return err
		}
	}
	get, err := r.NewLentMethod("get", 0, func(c js.FunctionCall) (js.Value, error) { return m.handle(c.This) })
	if err != nil {
		return err
	}
	set, err := r.NewLentMethod("set", 1, func(c js.FunctionCall) (js.Value, error) {
		v := c.Argument(0)
		return v, m.setHandle(c.This, v)
	})
	if err != nil {
		return err
	}
	return proto.DefineAccessorProperty("_handle", get, set, false, false)
}

// splitPath is "a.b" as its names.
func splitPath(p string) []string {
	var out []string
	for i := 0; ; {
		j := i
		for j < len(p) && p[j] != '.' {
			j++
		}
		out = append(out, p[i:j])
		if j == len(p) {
			return out
		}
		i = j + 1
	}
}

func (m *socketMod) str(s string) js.Value {
	v, err := m.r.Key(s)
	if err != nil {
		v, _ = m.r.ToValue(s)
	}
	return v
}

// get is o?.[k]: undefined for a nullish o.
func get(o js.Value, k js.PropKey) (js.Value, error) {
	if o.IsNullish() {
		return js.Value{}, nil
	}
	return o.GetProp(k)
}

// invoke is o[k](...args).
func invoke(o js.Value, k js.PropKey, args ...js.Value) (js.Value, error) {
	f, err := o.GetProp(k)
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(o, args...)
}

// throw is throw new ctor(...args).
func (m *socketMod) throw(ctor js.Value, args ...js.Value) error {
	e, err := m.r.New(ctor, args...)
	if err != nil {
		return err
	}
	return m.r.Throw(e)
}

// debug is net.js's debug(msg, ...args), a line on NODE_DEBUG=net; a section that is off costs a
// test.
func (m *socketMod) debug(msg string, args ...js.Value) error {
	if !m.dbg.On() {
		return nil
	}
	return m.dbg.Log(append([]js.Value{m.str(msg)}, args...)...)
}

// instanceOf is OrdinaryHasInstance for the constructor whose prototype is proto.
func instanceOf(o, proto js.Value) (bool, error) {
	if !o.IsObject() {
		return false, nil
	}
	for p, err := o.Prototype(); ; p, err = p.Prototype() {
		if err != nil || !p.IsObject() {
			return false, err
		}
		if p.StrictEquals(proto) {
			return true, nil
		}
	}
}

// toInt32 is ECMAScript's ToInt32 of a number.
func toInt32(f float64) int32 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return int32(uint32(int64(math.Mod(math.Trunc(f), 1<<32))))
}

// handle is socket._handle (Socket.prototype's accessor over socket[kHandle]).
func (m *socketMod) handle(socket js.Value) (js.Value, error) {
	return socket.GetKey(m.sbc.KHandle)
}

func (m *socketMod) setHandle(socket, h js.Value) error {
	return socket.SetKeyValue(m.sbc.KHandle, h)
}

func (m *socketMod) truthy(o js.Value, k js.PropKey) (bool, error) {
	v, err := o.GetProp(k)
	return v.ToBoolean(), err
}

func (m *socketMod) truthyKey(o, k js.Value) (bool, error) {
	v, err := o.GetKey(k)
	return v.ToBoolean(), err
}

// errno is new ErrnoException(code, syscall).
func (m *socketMod) errno(code js.Value, syscall string) (js.Value, error) {
	return m.r.New(m.errnoException, code, m.str(syscall))
}

// construct is node's Socket(options).
func (m *socketMod) construct(c js.FunctionCall) (js.Value, error) {
	this, options := c.This, c.Argument(0)
	if ok, err := instanceOf(this, m.proto); err != nil {
		return js.Value{}, err
	} else if !ok {
		return m.r.New(m.ctor, options)
	}
	return js.Value{}, m.init(this, options)
}

func (m *socketMod) init(this, options js.Value) error {
	r := m.r
	if err := m.checkOptions(options); err != nil {
		return err
	}
	if err := this.SetProp(m.k.connecting, m.fls); err != nil {
		return err
	}
	if err := this.SetKeyValue(m.asyncID, r.Number(-1)); err != nil {
		return err
	}
	if err := this.SetProp(m.k.hadError, m.fls); err != nil {
		return err
	}
	if err := m.setHandle(this, m.null); err != nil {
		return err
	}
	if err := this.SetProp(m.k.parent, m.null); err != nil {
		return err
	}
	if err := this.SetProp(m.k.host, m.null); err != nil {
		return err
	}
	if err := this.SetKeyValue(m.kLastWriteQueueSize, r.Number(0)); err != nil {
		return err
	}
	for _, k := range []js.Value{m.kTimeout, m.sbc.KBuffer, m.sbc.KBufferCb, m.sbc.KBufferGen} {
		if err := this.SetKeyValue(k, m.null); err != nil {
			return err
		}
	}
	if err := this.SetProp(m.k.closeAfterHandlingError, m.fls); err != nil {
		return err
	}

	opts, err := r.NewObject()
	if err != nil {
		return err
	}
	if options.IsNumber() {
		if err := opts.SetProp(m.k.fd, options); err != nil {
			return err
		}
	} else if err := opts.CopyDataProperties(options); err != nil {
		return err
	}
	options = opts
	allowHalfOpen, err := options.GetProp(m.k.allowHalfOpen)
	if err != nil {
		return err
	}
	for _, p := range []struct {
		k js.PropKey
		v js.Value
	}{
		{m.k.allowHalfOpen, r.Bool(allowHalfOpen.ToBoolean())}, {m.k.emitClose, m.fls},
		{m.k.autoDestroy, r.Bool(true)}, {m.k.decodeStrings, m.fls},
	} {
		if err := options.SetProp(p.k, p.v); err != nil {
			return err
		}
	}
	if _, err := m.duplexCtor.Call(this, options); err != nil {
		return err
	}

	h, err := options.GetProp(m.k.handle)
	if err != nil {
		return err
	}
	if h.ToBoolean() {
		if err := m.setHandle(this, h); err != nil {
			return err
		}
		id, err := m.asyncIDOf(h)
		if err != nil {
			return err
		}
		if err := this.SetKeyValue(m.asyncID, id); err != nil {
			return err
		}
	} else if fdv, err := options.GetProp(m.k.fd); err != nil {
		return err
	} else if !fdv.IsUndefined() {
		if err := m.openFd(this, options); err != nil {
			return err
		}
	}

	if err := m.setOnread(this, options); err != nil {
		return err
	}
	noDelay, err := options.GetProp(m.k.noDelay)
	if err != nil {
		return err
	}
	if err := this.SetKeyValue(m.kSetNoDelay, r.Bool(noDelay.ToBoolean())); err != nil {
		return err
	}
	keepAlive, err := options.GetProp(m.k.keepAlive)
	if err != nil {
		return err
	}
	if err := this.SetKeyValue(m.kSetKeepAlive, r.Bool(keepAlive.ToBoolean())); err != nil {
		return err
	}
	delay, err := options.GetProp(m.k.keepAliveInitialDelay)
	if err != nil {
		return err
	}
	d, err := delay.ToNumber()
	if err != nil {
		return err
	}
	if err := this.SetKeyValue(m.kSetKeepAliveInitialDelay, r.Number(float64(toInt32(d/1000)))); err != nil {
		return err
	}

	if _, err := invoke(this, m.k.on, m.str("end"), m.onReadableStreamEnd); err != nil {
		return err
	}
	if err := m.initHandle(this); err != nil {
		return err
	}
	if err := this.SetProp(m.k.pendingData, m.null); err != nil {
		return err
	}
	if err := this.SetProp(m.k.pendingEncoding, m.str("")); err != nil {
		return err
	}

	if h, err = m.handle(this); err != nil {
		return err
	}
	if h.ToBoolean() {
		readable, err := options.GetProp(m.k.readable)
		if err != nil {
			return err
		}
		if !(readable.IsBool() && !readable.ToBoolean()) {
			if err := m.startOrPause(this, options); err != nil {
				return err
			}
		}
	}
	if signal, err := options.GetProp(m.k.signal); err != nil {
		return err
	} else if signal.ToBoolean() {
		if err := m.addClientAbortSignalOption(this, options); err != nil {
			return err
		}
	}
	for _, k := range []js.PropKey{m.k.server, m.k.uServer} {
		if err := this.SetProp(k, m.null); err != nil {
			return err
		}
	}
	for _, k := range []js.Value{m.kBytesRead, m.kBytesWritten} {
		if err := this.SetKeyValue(k, r.Number(0)); err != nil {
			return err
		}
	}
	bl, err := options.GetProp(m.k.blockList)
	if err != nil || !bl.ToBoolean() {
		return err
	}
	if err := m.checkBlockList(bl); err != nil {
		return err
	}
	return this.SetProp(m.k.blockList, bl)
}

// checkBlockList throws unless bl is a net.BlockList (options.blockList).
func (m *socketMod) checkBlockList(bl js.Value) error {
	if !m.isBlockList.IsFunction() {
		// node's net loads BlockList when it is first wanted.
		blocklist, err := builtin.Require(m.r, "internal/blocklist")
		if err != nil {
			return err
		}
		ctor, err := blocklist.Get("BlockList")
		if err != nil {
			return err
		}
		if m.isBlockList, err = ctor.Get("isBlockList"); err != nil {
			return err
		}
		m.isBlockList = m.isBlockList.Keep()
	}
	if is, err := m.isBlockList.Call(js.Value{}, bl); err != nil {
		return err
	} else if !is.ToBoolean() {
		return m.throw(m.errInvalidArgType, m.str("options.blockList"), m.str("net.BlockList"), bl)
	}
	return nil
}

// checkOptions is the constructor's checks of options: object modes refused, keepAliveInitialDelay
// a number, at least 0.
func (m *socketMod) checkOptions(options js.Value) error {
	om, err := get(options, m.k.objectMode)
	if err != nil {
		return err
	}
	if om.ToBoolean() {
		return m.throw(m.errInvalidArgValue, m.str("options.objectMode"), om, m.str("is not supported"))
	}
	either := func() (js.Value, error) {
		v, err := get(options, m.k.readableObjectMode)
		if err != nil || v.ToBoolean() {
			return v, err
		}
		return get(options, m.k.writableObjectMode)
	}
	if v, err := either(); err != nil {
		return err
	} else if v.ToBoolean() {
		name := "options.writableObjectMode"
		if rom, err := options.GetProp(m.k.readableObjectMode); err != nil {
			return err
		} else if rom.ToBoolean() {
			name = "options.readableObjectMode"
		}
		value, err := either()
		if err != nil {
			return err
		}
		return m.throw(m.errInvalidArgValue, m.str(name), value, m.str("is not supported"))
	}
	delay, err := get(options, m.k.keepAliveInitialDelay)
	if err != nil || delay.IsUndefined() {
		return err
	}
	if delay, err = get(options, m.k.keepAliveInitialDelay); err != nil {
		return err
	}
	if _, err := m.validateNumber.Call(js.Value{}, delay, m.str("options.keepAliveInitialDelay")); err != nil {
		return err
	}
	if delay, err = options.GetProp(m.k.keepAliveInitialDelay); err != nil {
		return err
	}
	if d, err := delay.ToNumber(); err != nil {
		return err
	} else if d < 0 {
		return options.SetProp(m.k.keepAliveInitialDelay, m.r.Number(0))
	}
	return nil
}

// openFd is the constructor's handle for options.fd.
func (m *socketMod) openFd(this, options js.Value) error {
	r := m.r
	fd, err := options.GetProp(m.k.fd)
	if err != nil {
		return err
	}
	h, err := m.newHandle(fd, false)
	if err != nil {
		return err
	}
	if err := m.setHandle(this, h); err != nil {
		return err
	}
	if h, err = m.handle(this); err != nil {
		return err
	}
	code, err := invoke(h, m.k.open, fd)
	if err != nil {
		return err
	}
	if code.ToBoolean() {
		e, err := m.errno(code, "open")
		if err != nil {
			return err
		}
		return r.Throw(e)
	}
	if h, err = m.handle(this); err != nil {
		return err
	}
	id, err := invoke(h, m.k.getAsyncID)
	if err != nil {
		return err
	}
	if err := this.SetKeyValue(m.asyncID, id); err != nil {
		return err
	}
	n, _ := fd.ToNumber()
	if !fd.IsNumber() || (n != 1 && n != 2) || runtime.GOOS != "windows" {
		return nil
	}
	if h, err = m.handle(this); err != nil {
		return err
	}
	if ok, err := instanceOf(h, m.pipeProto); err != nil || !ok {
		return err
	}
	code, err = invoke(h, m.k.setBlocking, r.Bool(true))
	if err != nil {
		return err
	}
	if code.ToBoolean() {
		e, err := m.errno(code, "setBlocking")
		if err != nil {
			return err
		}
		return r.Throw(e)
	}
	if err := this.SetProp(m.k.writev, m.null); err != nil {
		return err
	}
	w, err := m.makeSyncWrite.Call(js.Value{}, fd)
	if err != nil {
		return err
	}
	if err := this.SetProp(m.k.uWrite, w); err != nil {
		return err
	}
	if h, err = m.handle(this); err != nil {
		return err
	}
	return h.DefineDataProperty("bytesWritten", r.Number(0), true, false, false)
}

// setOnread is the constructor's options.onread: reads into a buffer of the caller's.
func (m *socketMod) setOnread(this, options js.Value) error {
	onread, err := options.GetProp(m.k.onread)
	if err != nil {
		return err
	}
	if onread.IsNull() || onread.TypeOf() != "object" {
		return nil
	}
	buffer, err := onread.GetProp(m.k.buffer)
	if err != nil {
		return err
	}
	is, err := m.isUint8Array.Call(js.Value{}, buffer)
	if err != nil {
		return err
	}
	if !is.ToBoolean() {
		if buffer, err = onread.GetProp(m.k.buffer); err != nil {
			return err
		}
		if !buffer.IsFunction() {
			return nil
		}
	}
	cb, err := onread.GetProp(m.k.callback)
	if err != nil || !cb.IsFunction() {
		return err
	}
	if buffer, err = onread.GetProp(m.k.buffer); err != nil {
		return err
	}
	if buffer.IsFunction() {
		if err := this.SetKeyValue(m.sbc.KBuffer, m.r.Bool(true)); err != nil {
			return err
		}
		if buffer, err = onread.GetProp(m.k.buffer); err != nil {
			return err
		}
		if err := this.SetKeyValue(m.sbc.KBufferGen, buffer); err != nil {
			return err
		}
	} else {
		if buffer, err = onread.GetProp(m.k.buffer); err != nil {
			return err
		}
		if err := this.SetKeyValue(m.sbc.KBuffer, buffer); err != nil {
			return err
		}
	}
	if cb, err = onread.GetProp(m.k.callback); err != nil {
		return err
	}
	return this.SetKeyValue(m.sbc.KBufferCb, cb)
}

// startOrPause starts a handed handle reading, or with pauseOnCreate stops it and pauses the socket.
func (m *socketMod) startOrPause(this, options js.Value) error {
	pause, err := options.GetProp(m.k.pauseOnCreate)
	if err != nil {
		return err
	}
	if pause.ToBoolean() {
		h, err := m.handle(this)
		if err != nil {
			return err
		}
		if err := h.SetProp(m.k.reading, m.fls); err != nil {
			return err
		}
		if h, err = m.handle(this); err != nil {
			return err
		}
		if _, err := invoke(h, m.k.readStop); err != nil {
			return err
		}
		return this.SetProp(m.k.readableFlowing, m.fls)
	}
	manual, err := options.GetProp(m.k.manualStart)
	if err != nil || manual.ToBoolean() {
		return err
	}
	_, err = m.read.Invoke(this, m.r.Number(0))
	return err
}

// asyncIDOf is node's getNewAsyncId(handle).
func (m *socketMod) asyncIDOf(h js.Value) (js.Value, error) {
	if h.ToBoolean() {
		f, err := h.GetProp(m.k.getAsyncID)
		if err != nil {
			return js.Value{}, err
		}
		if f.IsFunction() {
			return invoke(h, m.k.getAsyncID)
		}
	}
	return m.newAsyncID.Call(js.Value{})
}

// newHandle is node's createHandle(fd, isServer).
func (m *socketMod) newHandle(fd js.Value, isServer bool) (js.Value, error) {
	if _, err := m.validateInt32.Call(js.Value{}, fd, m.str("fd"), m.r.Number(0)); err != nil {
		return js.Value{}, err
	}
	typ, err := m.guessHandleType.Call(js.Value{}, fd)
	if err != nil {
		return js.Value{}, err
	}
	switch {
	case typ.IsString() && typ.String() == "PIPE":
		kind := m.pipeSocket
		if isServer {
			kind = m.pipeServer
		}
		return m.r.New(m.pipeCtor, kind)
	case typ.IsString() && typ.String() == "TCP":
		kind := m.tcpSocket
		if isServer {
			kind = m.tcpServer
		}
		return m.r.New(m.tcpCtor, kind)
	}
	return js.Value{}, m.throw(m.errInvalidFdType, typ)
}

// initHandle is node's initSocketHandle(self).
func (m *socketMod) initHandle(self js.Value) error {
	if _, err := invoke(self, m.k.undestroy); err != nil {
		return err
	}
	if err := self.SetProp(m.k.sockname, m.null); err != nil {
		return err
	}
	h, err := m.handle(self)
	if err != nil || !h.ToBoolean() {
		return err
	}
	if err := h.SetKeyValue(m.owner, self); err != nil {
		return err
	}
	if h, err = m.handle(self); err != nil {
		return err
	}
	if err := h.SetProp(m.k.onread, m.sbc.OnStreamRead); err != nil {
		return err
	}
	if h, err = m.handle(self); err != nil {
		return err
	}
	id, err := m.asyncIDOf(h)
	if err != nil {
		return err
	}
	if err := self.SetKeyValue(m.asyncID, id); err != nil {
		return err
	}
	userBuf, err := self.GetKey(m.sbc.KBuffer)
	if err != nil || !userBuf.ToBoolean() {
		return err
	}
	bufGen, err := self.GetKey(m.sbc.KBufferGen)
	if err != nil {
		return err
	}
	if !bufGen.IsNull() {
		if userBuf, err = bufGen.Call(js.Value{}); err != nil {
			return err
		}
		is, err := m.isUint8Array.Call(js.Value{}, userBuf)
		if err != nil || !is.ToBoolean() {
			return err
		}
		if err := self.SetKeyValue(m.sbc.KBuffer, userBuf); err != nil {
			return err
		}
	}
	if h, err = m.handle(self); err != nil {
		return err
	}
	_, err = invoke(h, m.k.useUserBuffer, userBuf)
	return err
}

// addClientAbortSignalOption is node's: an aborted signal marks the socket _aborted on the next
// tick; a live one gets a listener that will.
func (m *socketMod) addClientAbortSignalOption(self, options js.Value) error {
	signal, err := options.GetProp(m.k.signal)
	if err != nil {
		return err
	}
	if _, err := m.validateAbortSignal.Call(js.Value{}, signal, m.str("options.signal")); err != nil {
		return err
	}
	if signal, err = options.GetProp(m.k.signal); err != nil {
		return err
	}
	// The closure's variables, shared by onAbort and the listener: self, signal, disposable, onAbort.
	vars, err := m.r.NewArray(self, signal, js.Value{}, js.Value{})
	if err != nil {
		return err
	}
	onAbort, err := m.onAbort.New(vars)
	if err != nil {
		return err
	}
	if err := vars.SetIndex(3, onAbort); err != nil {
		return err
	}
	aborted, err := signal.GetProp(m.k.aborted)
	if err != nil {
		return err
	}
	if aborted.ToBoolean() {
		return m.loop.QueueTick(onAbort)
	}
	listen, err := m.listenAbort.New(vars)
	if err != nil {
		return err
	}
	return m.loop.QueueTick(listen)
}

func (m *socketMod) onAbortJS(c js.FunctionCall) (js.Value, error) {
	vars := c.Data
	disposable, err := vars.GetIndex(2)
	if err != nil {
		return js.Value{}, err
	}
	if !disposable.IsNullish() {
		dispose, err := disposable.GetKey(m.symbolDispose)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := dispose.Call(disposable); err != nil {
			return js.Value{}, err
		}
	}
	self, err := vars.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, self.SetProp(m.k.uAborted, m.r.Bool(true))
}

func (m *socketMod) listenAbortJS(c js.FunctionCall) (js.Value, error) {
	vars := c.Data
	signal, err := vars.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	onAbort, err := vars.GetIndex(3)
	if err != nil {
		return js.Value{}, err
	}
	disposable, err := m.addAbortListener.Call(js.Value{}, signal, onAbort)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, vars.SetIndex(2, disposable)
}

// closeHandle is node's closeSocketHandle(self, isException, isCleanupPending).
func (m *socketMod) closeHandle(self js.Value, isException, isCleanupPending bool) error {
	h, err := m.handle(self)
	if err != nil || !h.ToBoolean() {
		return err
	}
	vars, err := m.r.NewArray(self, m.r.Bool(isException), m.r.Bool(isCleanupPending))
	if err != nil {
		return err
	}
	done, err := m.closed.New(vars)
	if err != nil {
		return err
	}
	_, err = invoke(h, m.k.close, done)
	return err
}

func (m *socketMod) closedJS(c js.FunctionCall) (js.Value, error) {
	vars := c.Data
	if err := m.debug("emit close"); err != nil {
		return js.Value{}, err
	}
	self, err := vars.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	isException, err := vars.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := invoke(self, m.k.emit, m.str("close"), isException); err != nil {
		return js.Value{}, err
	}
	pending, err := vars.GetIndex(2)
	if err != nil || !pending.ToBoolean() {
		return js.Value{}, err
	}
	return js.Value{}, m.dropHandle(self)
}

// dropHandle is self._handle.onread = noop; self._handle = null; self._sockname = null.
func (m *socketMod) dropHandle(self js.Value) error {
	h, err := m.handle(self)
	if err != nil {
		return err
	}
	if err := h.SetProp(m.k.onread, m.noop); err != nil {
		return err
	}
	if err := m.setHandle(self, m.null); err != nil {
		return err
	}
	return self.SetProp(m.k.sockname, m.null)
}

func (m *socketMod) emitCloseNTJS(c js.FunctionCall) (js.Value, error) {
	if err := m.debug("SERVER: emit close"); err != nil {
		return js.Value{}, err
	}
	_, err := invoke(c.Argument(0), m.k.emit, m.str("close"))
	return js.Value{}, err
}

// onReadableStreamEndJS is node's onReadableStreamEnd, the socket's 'end' listener: without
// half-open, writes after the end fail as writeAfterFIN says.
func (m *socketMod) onReadableStreamEndJS(c js.FunctionCall) (js.Value, error) {
	aho, err := m.truthy(c.This, m.k.allowHalfOpen)
	if err != nil || aho {
		return js.Value{}, err
	}
	return js.Value{}, c.This.SetProp(m.k.write, m.writeAfterFIN)
}

func (m *socketMod) writeAfterFINJS(c js.FunctionCall) (js.Value, error) {
	r, this := m.r, c.This
	chunk, encoding, cb := c.Argument(0), c.Argument(1), c.Argument(2)
	ended, err := m.truthy(this, m.k.writableEnded)
	if err != nil {
		return js.Value{}, err
	}
	if !ended {
		write, err := m.duplexProto.GetProp(m.k.write)
		if err != nil {
			return js.Value{}, err
		}
		return write.Call(this, chunk, encoding, cb)
	}
	if encoding.IsFunction() {
		cb = encoding
	}
	opts, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := opts.SetProp(m.k.code, m.str("EPIPE")); err != nil {
		return js.Value{}, err
	}
	er, err := m.genericNodeError.Call(js.Value{}, m.str("This socket has been ended by the other party"), opts)
	if err != nil {
		return js.Value{}, err
	}
	if cb.IsFunction() {
		id, err := this.GetKey(m.asyncID)
		if err != nil {
			return js.Value{}, err
		}
		nextTick, err := m.process.GetProp(m.k.nextTick)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := m.defaultTriggerAsyncIDScope.Call(js.Value{}, id, nextTick, cb, er); err != nil {
			return js.Value{}, err
		}
	}
	if _, err := invoke(this, m.k.destroy, er); err != nil {
		return js.Value{}, err
	}
	return m.fls, nil
}

// afterShutdownJS is node's afterShutdown, this the shutdown request.
func (m *socketMod) afterShutdownJS(c js.FunctionCall) (js.Value, error) {
	req := c.This
	if m.dbg.On() {
		h, err := req.GetProp(m.k.handle)
		if err != nil {
			return js.Value{}, err
		}
		self, err := h.GetKey(m.owner)
		if err != nil {
			return js.Value{}, err
		}
		destroyed, err := self.GetProp(m.k.destroyed)
		if err != nil {
			return js.Value{}, err
		}
		if err := m.dbg.Log(m.str("afterShutdown destroyed=%j"), destroyed); err != nil {
			return js.Value{}, err
		}
	}
	_, err := invoke(req, m.k.callback)
	return js.Value{}, err
}
