package net

import (
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/util"
)

// dgram's Socket: the constructor, Socket.prototype's methods and the functions they use, in node's
// order (lib/dgram.js).

// The object literals of node's code, and the scopes of its closures as objects of their variables.
var (
	stateLit = goutil.NewLiteral("handle", "receiving", "bindState", "connectState", "queue", "reuseAddr",
		"reusePort", "ipv6Only", "recvBufferSize", "sendBufferSize", "receiveBlockList", "sendBlockList")
	socketLit     = goutil.NewLiteral("socket")
	bindPortLit   = goutil.NewLiteral("port", "exclusive")
	serverOptsLit = goutil.NewLiteral("address", "port", "addressType", "fd", "flags")

	selfLit        = goutil.NewLiteral("self")
	selfStateLit   = goutil.NewLiteral("self", "state")
	selfExLit      = goutil.NewLiteral("self", "ex")
	serverCbLit    = goutil.NewLiteral("self", "state", "errCb")
	bindCbLit      = goutil.NewLiteral("cb", "removeListeners", "onListening")
	bindLit        = goutil.NewLiteral("self", "state", "port", "exclusive")
	bindErrLit     = goutil.NewLiteral("self", "state", "ip", "port")
	connectLit     = goutil.NewLiteral("self", "address", "port", "callback")
	connectFailLit = goutil.NewLiteral("self", "callback", "ex")
	sendLit        = goutil.NewLiteral("self", "list", "address", "port", "callback")
)

// inTrigger is defaultTriggerAsyncIdScope(trigger, block, ...args) at line:col, body block's Go body
// (nil for a block with none).
func (d *dgramMod) inTrigger(x *goutil.Run, line, col int, trigger, block js.Value, body js.Func, args ...js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return d.loop.DefaultTriggerScope(trigger, block, body, args...) })
}

// makeSocket makes Socket, its prototype's methods and accessors, UDP.prototype.owner, and the
// module's functions a script can see.
func (d *dgramMod) makeSocket() error {
	r := d.r
	t, err := r.NewConstructorTemplate("Socket", 2, d.socketFn)
	if err != nil {
		return err
	}
	data, err := r.NewObject()
	if err != nil {
		return err
	}
	socket, err := t.New(data)
	if err := keepValue(&d.socket, socket, err); err != nil {
		return err
	}
	proto, err := d.socket.Get("prototype")
	if err := keepValue(&d.proto, proto, err); err != nil {
		return err
	}
	eeProto, err := d.eventEmitter.Get("prototype")
	if err != nil {
		return err
	}
	if err := d.proto.SetPrototype(eeProto); err != nil {
		return err
	}
	if err := d.socket.SetPrototype(d.eventEmitter); err != nil {
		return err
	}
	createSocket, err := d.l.Function("createSocket", 2, d.createSocketFn)
	if err := keepValue(&d.createSocket, createSocket, err); err != nil {
		return err
	}
	for _, fn := range []struct {
		dst    *js.Value
		name   string
		length int
		body   js.Func
	}{
		{&d.onMessage, "onMessage", 4, d.onMessageFn}, {&d.onError, "onError", 3, d.onErrorFn},
		{&d.afterSend, "afterSend", 2, d.afterSendFn}, {&d.socketCloseNT, "socketCloseNT", 1, d.socketCloseNTFn},
		{&d.onListenSuccess, "onListenSuccess", 0, d.onListenSuccessFn}, {&d.onListenError, "onListenError", 1, d.onListenErrorFn},
		{&d.clearQueue, "clearQueue", 0, d.clearQueueFn}, {&d.connectFn, "_connect", 3, d.connectInner},
		{&d.doConnect, "doConnect", 6, d.doConnectFn}, {&d.doSend, "doSend", 7, d.doSendFn},
	} {
		v, err := d.l.Function(fn.name, fn.length, fn.body)
		if err := keepValue(fn.dst, v, err); err != nil {
			return err
		}
		if err := goutil.AddBody(r, *fn.dst, fn.body); err != nil {
			return err
		}
	}
	d.methods = map[string]js.Value{}
	for _, m := range []struct {
		name   string
		length int
		body   js.Func
	}{
		{"bind", 2, d.bindFn}, {"connect", 3, d.connectMethod}, {"disconnect", 0, d.disconnectFn},
		{"sendto", 6, d.sendtoFn}, {"send", 6, d.sendFn}, {"close", 1, d.closeFn},
		{"address", 0, d.addressFn}, {"remoteAddress", 0, d.remoteAddressFn},
		{"setBroadcast", 1, d.setBroadcastFn}, {"setTTL", 1, d.setTTLFn},
		{"setMulticastTTL", 1, d.setMulticastTTLFn}, {"setMulticastLoopback", 1, d.setMulticastLoopbackFn},
		{"setMulticastInterface", 1, d.setMulticastInterfaceFn},
		{"addMembership", 2, d.addMembershipFn}, {"dropMembership", 2, d.dropMembershipFn},
		{"addSourceSpecificMembership", 3, d.addSourceSpecificMembershipFn},
		{"dropSourceSpecificMembership", 3, d.dropSourceSpecificMembershipFn},
		{"ref", 0, d.refFn}, {"unref", 0, d.unrefFn},
		{"setRecvBufferSize", 1, d.setRecvBufferSizeFn}, {"setSendBufferSize", 1, d.setSendBufferSizeFn},
		{"getRecvBufferSize", 0, d.getRecvBufferSizeFn}, {"getSendBufferSize", 0, d.getSendBufferSizeFn},
		{"getSendQueueSize", 0, d.getSendQueueSizeFn}, {"getSendQueueCount", 0, d.getSendQueueCountFn},
	} {
		fn, err := d.l.Function("", m.length, m.body)
		if err != nil {
			return err
		}
		fn = fn.Keep()
		d.methods[m.name] = fn
		if err := goutil.AddBody(r, fn, m.body); err != nil {
			return err
		}
		if err := d.l.Define(d.proto, m.name, fn); err != nil {
			return err
		}
	}
	asyncDispose, err := goutil.AsyncFunction(r, "", 0, d.asyncDisposeFn)
	if err != nil {
		return err
	}
	symAsyncDispose, err := r.Symbol("asyncDispose")
	if err != nil {
		return err
	}
	if err := d.proto.DefineDataProperty(symAsyncDispose, asyncDispose, true, true, true); err != nil {
		return err
	}
	if err := d.makeLegacy(); err != nil {
		return err
	}
	return d.makeOwner()
}

// legacyState are the state's fields Socket.prototype's deprecated accessors redirect to, and their
// getters' and setters' lines and their setters' columns of =.
var legacyState = []struct {
	name, key            string
	getLine, setLine, eq int
}{
	{"_handle", "handle", 1051, 1054, 31},
	{"_receiving", "receiving", 1062, 1065, 34},
	{"_bindState", "bindState", 1073, 1076, 34},
	{"_queue", "queue", 1084, 1087, 30},
	{"_reuseAddr", "reuseAddr", 1095, 1098, 34},
}

// makeLegacy defines Socket.prototype's deprecated accessors and methods.
func (d *dgramMod) makeLegacy() error {
	r := d.r
	deprecate := func(fn js.Value, msg string) (js.Value, error) {
		return util.Deprecate(r, fn, d.l.Text(msg), d.l.Key("DEP0112"))
	}
	for _, a := range legacyState {
		get, err := d.l.Function("", 0, func(c js.FunctionCall) (js.Value, error) {
			return d.run(d.f, "", a.getLine, 16, c.This, js.Value{}, func(x *goutil.Run) js.Value {
				return x.Get(a.getLine, 31, x.GetK(a.getLine, 16, c.This, d.kState), a.key)
			})
		})
		if err != nil {
			return err
		}
		set, err := d.l.Function("", 1, func(c js.FunctionCall) (js.Value, error) {
			return d.run(d.f, "", a.setLine, 9, c.This, js.Value{}, func(x *goutil.Run) js.Value {
				x.Set(a.setLine, a.eq, x.GetK(a.setLine, 9, c.This, d.kState), a.key, c.Argument(0))
				return js.Value{}
			})
		})
		if err != nil {
			return err
		}
		msg := "Socket.prototype." + a.name + " is deprecated"
		if get, err = deprecate(get, msg); err != nil {
			return err
		}
		if set, err = deprecate(set, msg); err != nil {
			return err
		}
		if err := d.proto.DefineAccessorProperty(a.name, get, set, false, false); err != nil {
			return err
		}
	}
	for _, m := range []struct {
		name, msg string
		line      int
		body      func(this js.Value) error
	}{
		{"_healthCheck", "Socket.prototype._healthCheck() is deprecated", 1104, d.healthCheck},
		{"_stopReceiving", "Socket.prototype._stopReceiving() is deprecated", 1109, d.stopReceiving},
	} {
		fn, err := d.l.Function("", 0, func(c js.FunctionCall) (js.Value, error) {
			return d.run(d.f, "", m.line, 3, c.This, js.Value{}, func(x *goutil.Run) js.Value {
				x.Do(m.line, 3, func() (js.Value, error) { return js.Value{}, m.body(c.This) })
				return js.Value{}
			})
		})
		if err != nil {
			return err
		}
		if fn, err = deprecate(fn, m.msg); err != nil {
			return err
		}
		if err := d.l.Define(d.proto, m.name, fn); err != nil {
			return err
		}
	}
	return nil
}

// makeOwner defines UDP.prototype.owner, the owner_symbol of the handle.
func (d *dgramMod) makeOwner() error {
	r := d.r
	var get, set js.Value
	get, err := r.NewScopedMethod("get", 0, func(c js.FunctionCall) (js.Value, error) {
		return d.run(d.f, "get", 1117, 22, c.This, get, func(x *goutil.Run) js.Value {
			return x.GetK(1117, 22, c.This, d.owner)
		})
	})
	if err != nil {
		return err
	}
	set, err = r.NewScopedMethod("set", 1, func(c js.FunctionCall) (js.Value, error) {
		return d.run(d.f, "set", 1118, 23, c.This, set, func(x *goutil.Run) js.Value {
			x.SetK(1118, 38, c.This, d.owner, c.Argument(0))
			return c.Argument(0)
		})
	})
	if err != nil {
		return err
	}
	proto, err := d.udp.Get("prototype")
	if err != nil {
		return err
	}
	return proto.DefineAccessorProperty("owner", get.Keep(), set.Keep(), false, false)
}

// method runs body as Socket.prototype's method name called on c.This, at line:col.
func (d *dgramMod) method(name string, line, col int, c js.FunctionCall, body func(x *goutil.Run) js.Value) (js.Value, error) {
	return d.run(d.f, name, line, col, c.This, d.methods[name], body)
}

// state is this[kStateSymbol].
func (d *dgramMod) state(x *goutil.Run, line, col int, this js.Value) js.Value {
	return x.GetK(line, col, this, d.kState)
}

// handleOf is this[kStateSymbol].handle, the [ at line:col and handle at line:hcol.
func (d *dgramMod) handleOf(x *goutil.Run, line, col, hcol int, this js.Value) js.Value {
	return x.Get(line, hcol, d.state(x, line, col, this), "handle")
}

// socketFn is function Socket(type, listener), which new or a plain call runs.
func (d *dgramMod) socketFn(c js.FunctionCall) (js.Value, error) {
	ctor := !c.NewTarget.IsUndefined()
	x := &goutil.Run{L: d.l, F: d.f, Name: "Socket", Ctor: ctor}
	body := func() error {
		d.socketBody(x, c.This, c.Argument(0), c.Argument(1))
		return x.Err
	}
	if ctor {
		return js.Value{}, d.f.Construct("Socket", 110, 3, c.This, body)
	}
	return js.Value{}, d.f.Method("Socket", 110, 3, c.This, d.socket, body)
}

func (d *dgramMod) socketBody(x *goutil.Run, this, typ, listener js.Value) {
	x.Call(110, 3, d.eventEmitter, this, "EventEmitter")
	var lookup, recvBufferSize, sendBufferSize, receiveBlockList, sendBlockList, options js.Value
	if !typ.IsNull() && typ.TypeOf() == "object" {
		options = typ
		typ = x.Get(120, 20, options, "type")
		lookup = x.Get(121, 22, options, "lookup")
		if x.Get(122, 17, options, "recvBufferSize").ToBoolean() {
			d.validate(x, 123, 7, util.ValidateUint32, x.Get(123, 30, options, "recvBufferSize"), x.Str("options.recvBufferSize"))
		}
		if x.Get(125, 17, options, "sendBufferSize").ToBoolean() {
			d.validate(x, 126, 7, util.ValidateUint32, x.Get(126, 30, options, "sendBufferSize"), x.Str("options.sendBufferSize"))
		}
		recvBufferSize = x.Get(128, 30, options, "recvBufferSize")
		sendBufferSize = x.Get(129, 30, options, "sendBufferSize")
		receiveBlockList = d.blockListOption(x, options, "receiveBlockList", 130, 132, 93, 134)
		sendBlockList = d.blockListOption(x, options, "sendBlockList", 136, 138, 90, 140)
	}
	handle := x.Do(144, 18, func() (js.Value, error) {
		return d.newHandleFn(js.FunctionCall{Arguments: []js.Value{typ, lookup}})
	})
	x.SetK(145, 24, handle, d.owner, this)
	x.SetK(147, 25, this, d.asyncID, x.Invoke(147, 34, handle, "getAsyncId", "handle.getAsyncId"))
	x.Set(148, 13, this, "type", typ)
	if listener.IsFunction() {
		x.Invoke(151, 10, this, "on", "this.on", x.Str("message"), listener)
	}
	optional := func(line, col int, key string) js.Value {
		if options.IsNullish() {
			return js.Value{}
		}
		return x.Get(line, col, options, key)
	}
	state := x.New(stateLit, handle, x.Bool(false), x.Number(bindUnbound), x.Number(connectDisconnected), js.Value{},
		optional(159, 25, "reuseAddr"), optional(160, 25, "reusePort"), optional(161, 24, "ipv6Only"),
		recvBufferSize, sendBufferSize, receiveBlockList, sendBlockList)
	x.SetK(153, 22, this, d.kState, state)
	if !optional(168, 16, "signal").IsUndefined() {
		signal := x.Get(169, 13, options, "signal")
		d.validate(x, 170, 5, util.ValidateAbortSignal, signal, x.Str("options.signal"))
		onAborted := x.Closure(&d.onAbortedT, "onAborted", 0, d.onAborted, x.New(selfLit, this), false)
		if x.Get(174, 16, signal, "aborted").ToBoolean() {
			x.Call(175, 7, onAborted, js.Value{}, "onAborted")
		} else {
			disposable := x.Call(177, 26, d.addAbortListener, js.Value{}, "addAbortListener", signal, onAborted)
			once := x.Get(178, 12, this, "once")
			x.CallFn(178, 12, once, this, "this.once", x.Str("close"), x.GetK(178, 36, disposable, d.dispose))
		}
	}
	if x.Get(181, 24, d.udpChannel, "hasSubscribers").ToBoolean() {
		publish := x.Get(182, 22, d.udpChannel, "publish")
		x.CallFn(182, 22, publish, d.udpChannel, "udpSocketChannel.publish", x.New(socketLit, this))
	}
}

// blockListOption is Socket's options[key], a net.BlockList, read at line on, thrown at throwLine
// (the value read at col), kept at keepLine.
func (d *dgramMod) blockListOption(x *goutil.Run, options js.Value, key string, line, throwLine, col, keepLine int) js.Value {
	if !x.Get(line, 17, options, key).ToBoolean() {
		return js.Value{}
	}
	bl := d.lazyBlockList(x, line+1, 12)
	isBlockList := x.Get(line+1, 32, bl, "isBlockList")
	if !x.CallFn(line+1, 32, isBlockList, bl, "lazyLoadBlockList(...).isBlockList", x.Get(line+1, 52, options, key)).ToBoolean() {
		d.throw(x, throwLine, 15, "ERR_INVALID_ARG_TYPE", "options."+key, "net.BlockList", x.Get(throwLine, col, options, key))
		return js.Value{}
	}
	return x.Get(keepLine, len(key)+10, options, key)
}

// onAborted is Socket's onAborted: it closes the socket while it has a handle.
func (d *dgramMod) onAborted(c js.FunctionCall) (js.Value, error) {
	return d.run(d.f, "onAborted", 172, 15, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		self := d.l.Var(c.Data, "self")
		if d.handleOf(x, 172, 15, 30, self).ToBoolean() {
			x.Invoke(172, 43, self, "close", "this.close")
		}
		return js.Value{}
	})
}

// createSocketFn is createSocket(type, listener).
func (d *dgramMod) createSocketFn(c js.FunctionCall) (js.Value, error) {
	return d.run(d.f, "createSocket", 192, 10, c.This, d.createSocket, func(x *goutil.Run) js.Value {
		return x.Construct(192, 10, d.socket, c.Argument(0), c.Argument(1))
	})
}

// startListening is startListening(socket): the handle receives and the socket emits 'listening'.
func (d *dgramMod) startListening(socket js.Value) error {
	_, err := d.fn("startListening", 197, 23, func(x *goutil.Run) js.Value {
		state := d.state(x, 197, 23, socket)
		x.Set(199, 26, x.Get(199, 9, state, "handle"), "onmessage", d.onMessage)
		x.Set(200, 24, x.Get(200, 9, state, "handle"), "onerror", d.onError)
		x.Invoke(201, 16, x.Get(201, 9, state, "handle"), "recvStart", "state.handle.recvStart")
		x.Set(202, 19, state, "receiving", x.Bool(true))
		x.Set(203, 19, state, "bindState", x.Number(bindBound))
		if x.Get(205, 13, state, "recvBufferSize").ToBoolean() {
			x.Do(206, 5, func() (js.Value, error) { return d.bufferSize(socket, x.Get(206, 30, state, "recvBufferSize"), true) })
		}
		if x.Get(208, 13, state, "sendBufferSize").ToBoolean() {
			x.Do(209, 5, func() (js.Value, error) { return d.bufferSize(socket, x.Get(209, 30, state, "sendBufferSize"), false) })
		}
		x.Invoke(211, 10, socket, "emit", "socket.emit", x.Str("listening"))
		return js.Value{}
	})
	return err
}

// replaceHandle is replaceHandle(self, newHandle): the socket's handle swapped for newHandle.
func (d *dgramMod) replaceHandle(self, newHandle js.Value) error {
	_, err := d.fn("replaceHandle", 215, 21, func(x *goutil.Run) js.Value {
		state := d.state(x, 215, 21, self)
		oldHandle := x.Get(216, 27, state, "handle")
		if !x.Invoke(218, 18, oldHandle, "hasRef", "oldHandle.hasRef").ToBoolean() && x.Get(218, 47, newHandle, "unref").IsFunction() {
			x.Invoke(219, 15, newHandle, "unref", "newHandle.unref")
		}
		x.Set(222, 20, newHandle, "lookup", x.Get(222, 32, oldHandle, "lookup"))
		x.Set(223, 18, newHandle, "bind", x.Get(223, 30, oldHandle, "bind"))
		x.Set(224, 18, newHandle, "send", x.Get(224, 30, oldHandle, "send"))
		x.SetK(225, 27, newHandle, d.owner, self)
		x.Invoke(228, 13, oldHandle, "close", "oldHandle.close")
		x.Set(229, 16, state, "handle", newHandle)
		return js.Value{}
	})
	return err
}

// bufferSize is bufferSize(self, size, buffer): the receive buffer's size (or the send buffer's),
// set to size unless it is 0.
func (d *dgramMod) bufferSize(self, size js.Value, recv bool) (js.Value, error) {
	return d.fn("bufferSize", 233, 12, func(x *goutil.Run) js.Value {
		n := x.Num(233, 12, size)
		if x.Err != nil {
			return js.Value{}
		}
		if !size.IsNumber() || float64(toUint32(n)) != n {
			d.throw(x, 234, 11, "ERR_SOCKET_BAD_BUFFER_SIZE")
			return js.Value{}
		}
		ctx := x.Object()
		ret := x.Invoke(237, 41, d.handleOf(x, 237, 19, 34, self), "bufferSize", "self[kStateSymbol].handle.bufferSize", size, x.Bool(recv), ctx)
		if x.Err == nil && ret.IsUndefined() {
			d.throw(x, 239, 11, "ERR_SOCKET_BUFFER_SIZE", ctx)
		}
		return ret
	})
}

// toUint32 is ToUint32 of the number f.
func toUint32(f float64) uint32 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return uint32(int64(math.Mod(math.Trunc(f), 1<<32)))
}

// bindServerHandle is bindServerHandle(self, options, errCb): the cluster primary's handle for
// the socket.
func (d *dgramMod) bindServerHandle(self, options, errCb js.Value) error {
	_, err := d.fn("bindServerHandle", 246, 19, func(x *goutil.Run) js.Value {
		cluster := d.lazyCluster(x, 246, 19)
		state := d.state(x, 248, 21, self)
		cb := x.Closure(&d.getServerT, "", 2, d.gotServer, x.New(serverCbLit, self, state, errCb), false)
		x.Invoke(249, 11, cluster, "_getServer", "cluster._getServer", self, options, cb)
		return js.Value{}
	})
	return err
}

// gotServer is bindServerHandle's callback of cluster._getServer.
func (d *dgramMod) gotServer(c js.FunctionCall) (js.Value, error) {
	err, handle := c.Argument(0), c.Argument(1)
	return d.run(d.f, "", 250, 9, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		self, state := d.l.Var(c.Data, "self"), d.l.Var(c.Data, "state")
		if err.ToBoolean() {
			if x.Get(252, 17, state, "handle").ToBoolean() {
				x.Call(253, 9, d.l.Var(c.Data, "errCb"), js.Value{}, "errCb", err)
			}
			return js.Value{}
		}
		if !x.Get(258, 16, state, "handle").ToBoolean() {
			return x.Invoke(260, 21, handle, "close", "handle.close")
		}
		x.Do(263, 5, func() (js.Value, error) { return js.Value{}, d.replaceHandle(self, handle) })
		x.Do(264, 5, func() (js.Value, error) { return js.Value{}, d.startListening(self) })
		return js.Value{}
	})
}

// bindFn is Socket.prototype.bind(port_, address_ /* , callback */).
func (d *dgramMod) bindFn(c js.FunctionCall) (js.Value, error) {
	this, port, address_ := c.This, c.Argument(0), c.Argument(1)
	return d.method("bind", 271, 3, c, func(x *goutil.Run) js.Value {
		x.Do(271, 3, func() (js.Value, error) { return js.Value{}, d.healthCheck(this) })
		state := d.state(x, 272, 21, this)
		if !goutil.IsNumber(x.Get(274, 13, state, "bindState"), bindUnbound) {
			d.throw(x, 275, 11, "ERR_SOCKET_ALREADY_BOUND")
			return js.Value{}
		}
		x.Set(277, 19, state, "bindState", x.Number(bindBinding))
		cb := x.Number(0)
		if n := len(c.Arguments); n > 0 {
			cb = c.Arguments[n-1]
		}
		if cb.IsFunction() {
			scope := x.New(bindCbLit, cb, js.Value{}, js.Value{})
			removeListeners := x.Closure(&d.removeListenersT, "removeListeners", 0, d.removeListeners, scope, true)
			onListening := x.Closure(&d.onListeningT, "onListening", 0, d.onListening, scope, true)
			if x.Err != nil {
				return js.Value{}
			}
			if err := d.l.Define(scope, "removeListeners", removeListeners); err != nil {
				x.Fail(err)
			}
			if err := d.l.Define(scope, "onListening", onListening); err != nil {
				x.Fail(err)
			}
			x.Invoke(291, 10, this, "on", "this.on", x.Str("error"), removeListeners)
			x.Invoke(292, 10, this, "on", "this.on", x.Str("listening"), onListening)
		}
		object := !port.IsNull() && port.TypeOf() == "object"
		if object && x.Get(297, 19, port, "recvStart").IsFunction() {
			x.Do(298, 5, func() (js.Value, error) { return js.Value{}, d.replaceHandle(this, port) })
			x.Do(299, 5, func() (js.Value, error) { return js.Value{}, d.startListening(this) })
			return this
		}
		if object && d.validate(x, 305, 7, util.IsInt32, x.Get(305, 20, port, "fd")).ToBoolean() && x.Gt(305, 35, x.Get(305, 32, port, "fd"), x.Number(0)) {
			return d.bindFd(x, this, port)
		}
		var address js.Value
		exclusive := false
		if object {
			if address = x.Get(344, 20, port, "address"); !address.ToBoolean() {
				address = x.Str("")
			}
			exclusive = x.Get(345, 24, port, "exclusive").ToBoolean()
			port = x.Get(346, 17, port, "port")
		} else if address = address_; address_.IsFunction() {
			address = x.Str("")
		}
		if !address.ToBoolean() {
			if goutil.Is(x.Get(354, 14, this, "type"), "udp4") {
				address = x.Str("0.0.0.0")
			} else {
				address = x.Str("::")
			}
		}
		scope := x.New(bindLit, this, state, port, x.Bool(exclusive))
		lookup := x.Closure(&d.bindLookupT, "", 2, d.bindLookup, scope, false)
		handle := x.Get(361, 9, state, "handle")
		fn := x.Get(361, 16, handle, "lookup")
		x.CallFn(361, 16, fn, handle, "state.handle.lookup", address, lookup)
		return this
	})
}

// bindFd is bind's binding to port.fd, an open UDP socket's descriptor.
func (d *dgramMod) bindFd(x *goutil.Run, this, port js.Value) js.Value {
	fd := x.Get(306, 21, port, "fd")
	exclusive := x.Get(307, 30, port, "exclusive").ToBoolean()
	state := d.state(x, 308, 23, this)
	cluster := d.lazyCluster(x, 310, 21)
	if x.Get(312, 17, cluster, "isWorker").ToBoolean() && !exclusive {
		options := x.New(serverOptsLit, x.Null(), x.Null(), x.Get(316, 27, this, "type"), fd, x.Null())
		errCb := x.Closure(&d.fdErrT, "", 1, d.fdErr, x.New(selfStateLit, this, state), false)
		x.Do(313, 7, func() (js.Value, error) { return js.Value{}, d.bindServerHandle(this, options, errCb) })
		return this
	}
	typ := x.Prim(328, 18, d.guessHandleType, fd)
	if x.Err == nil && !goutil.Is(typ, "UDP") {
		d.throw(x, 330, 13, "ERR_INVALID_FD_TYPE", typ)
		return js.Value{}
	}
	err := x.Invoke(331, 30, x.Get(331, 23, state, "handle"), "open", "state.handle.open", fd)
	if err.ToBoolean() {
		d.throwNew(x, 334, 13, d.errnoException, err, x.Str("open"))
		return js.Value{}
	}
	x.Do(336, 5, func() (js.Value, error) { return js.Value{}, d.startListening(this) })
	return this
}

// fdErr is bind's errCb for a cluster worker's descriptor.
func (d *dgramMod) fdErr(c js.FunctionCall) (js.Value, error) {
	return d.run(d.f, "", 321, 20, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		self, state := d.l.Var(c.Data, "self"), d.l.Var(c.Data, "state")
		ex := x.Construct(321, 20, d.errnoException, c.Argument(0), x.Str("open"))
		x.Set(322, 25, state, "bindState", x.Number(bindUnbound))
		x.Invoke(323, 14, self, "emit", "this.emit", x.Str("error"), ex)
		return js.Value{}
	})
}

// removeListeners is bind's removeListeners, its callback's 'error' and 'listening' listeners
// removed.
func (d *dgramMod) removeListeners(c js.FunctionCall) (js.Value, error) {
	return d.run(d.f, "removeListeners", 282, 12, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		x.Invoke(282, 12, c.This, "removeListener", "this.removeListener", x.Str("error"), d.l.Var(c.Data, "removeListeners"))
		x.Invoke(283, 12, c.This, "removeListener", "this.removeListener", x.Str("listening"), d.l.Var(c.Data, "onListening"))
		return js.Value{}
	})
}

// onListening is bind's onListening: the listeners removed and the callback called.
func (d *dgramMod) onListening(c js.FunctionCall) (js.Value, error) {
	return d.run(d.f, "onListening", 287, 7, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		x.CallFn(287, 7, d.l.Var(c.Data, "removeListeners"), c.This, "removeListeners")
		x.Call(288, 7, d.l.Var(c.Data, "cb"), c.This, "cb")
		return js.Value{}
	})
}

// bindLookup is bind's callback of the handle's lookup: (err, ip).
func (d *dgramMod) bindLookup(c js.FunctionCall) (js.Value, error) {
	err, ip := c.Argument(0), c.Argument(1)
	return d.run(d.f, "", 362, 16, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		self, state, port := d.l.Var(c.Data, "self"), d.l.Var(c.Data, "state"), d.l.Var(c.Data, "port")
		exclusive := d.l.Var(c.Data, "exclusive").ToBoolean()
		if !x.Get(362, 16, state, "handle").ToBoolean() {
			return js.Value{}
		}
		if err.ToBoolean() {
			x.Set(366, 23, state, "bindState", x.Number(bindUnbound))
			x.Invoke(367, 12, self, "emit", "this.emit", x.Str("error"), err)
			return js.Value{}
		}
		cluster := d.lazyCluster(x, 371, 21)
		flags := 0.0
		if x.Get(374, 15, state, "reuseAddr").ToBoolean() {
			flags = float64(int32(flags) | int32(d.reuseAddr))
		}
		if x.Get(376, 15, state, "ipv6Only").ToBoolean() {
			flags = float64(int32(flags) | int32(d.ipv6Only))
		}
		if x.Get(378, 15, state, "reusePort").ToBoolean() {
			exclusive = true
			flags = float64(int32(flags) | int32(d.reusePort))
		}
		if x.Get(383, 17, cluster, "isWorker").ToBoolean() && !exclusive {
			options := x.New(serverOptsLit, ip, port, x.Get(387, 27, self, "type"), x.Number(-1), x.Number(flags))
			errCb := x.Closure(&d.bindErrT, "", 1, d.bindErr, x.New(bindErrLit, self, state, ip, port), false)
			x.Do(384, 7, func() (js.Value, error) { return js.Value{}, d.bindServerHandle(self, options, errCb) })
			return js.Value{}
		}
		p := port
		if !p.ToBoolean() {
			p = x.Number(0)
		}
		bindErr := x.Invoke(397, 32, x.Get(397, 25, state, "handle"), "bind", "state.handle.bind", ip, p, x.Number(flags))
		if bindErr.ToBoolean() {
			ex := x.Construct(399, 20, d.exceptionWithHostPort, bindErr, x.Str("bind"), ip, port)
			x.Set(400, 25, state, "bindState", x.Number(bindUnbound))
			x.Invoke(401, 14, self, "emit", "this.emit", x.Str("error"), ex)
			return js.Value{}
		}
		x.Do(406, 7, func() (js.Value, error) { return js.Value{}, d.startListening(self) })
		return js.Value{}
	})
}

// bindErr is bind's errCb for a cluster worker's bind.
func (d *dgramMod) bindErr(c js.FunctionCall) (js.Value, error) {
	return d.run(d.f, "", 392, 20, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		self, state := d.l.Var(c.Data, "self"), d.l.Var(c.Data, "state")
		ex := x.Construct(392, 20, d.exceptionWithHostPort, c.Argument(0), x.Str("bind"), d.l.Var(c.Data, "ip"), d.l.Var(c.Data, "port"))
		x.Set(393, 25, state, "bindState", x.Number(bindUnbound))
		x.Invoke(394, 14, self, "emit", "this.emit", x.Str("error"), ex)
		return js.Value{}
	})
}

// connectMethod is Socket.prototype.connect(port, address, callback).
func (d *dgramMod) connectMethod(c js.FunctionCall) (js.Value, error) {
	this, port, address, callback := c.This, c.Argument(0), c.Argument(1), c.Argument(2)
	return d.method("connect", 414, 10, c, func(x *goutil.Run) js.Value {
		port = d.validate(x, 414, 10, util.ValidatePort, port, x.Str("Port"), x.Bool(false))
		if address.IsFunction() {
			callback = address
			address = x.Str("")
		} else if address.IsUndefined() {
			address = x.Str("")
		}
		d.validate(x, 422, 3, util.ValidateString, address, x.Str("address"))
		state := d.state(x, 424, 21, this)
		if x.Err == nil && !goutil.IsNumber(x.Get(426, 13, state, "connectState"), connectDisconnected) {
			d.throw(x, 427, 11, "ERR_SOCKET_DGRAM_IS_CONNECTED")
			return js.Value{}
		}
		x.Set(429, 22, state, "connectState", x.Number(connectConnecting))
		if goutil.IsNumber(x.Get(430, 13, state, "bindState"), bindUnbound) {
			x.Invoke(431, 10, this, "bind", "this.bind", x.New(bindPortLit, x.Number(0), x.Bool(true)), x.Null())
		}
		if x.Err == nil && !goutil.IsNumber(x.Get(433, 13, state, "bindState"), bindBound) {
			bound := x.Prim(434, 19, d.bind, d.connectFn, this, port, address, callback)
			x.Do(434, 5, func() (js.Value, error) { return js.Value{}, d.enqueue(this, bound) })
			return js.Value{}
		}
		x.CallFn(439, 3, d.connectFn, this, "_connect", port, address, callback)
		return js.Value{}
	})
}

// connectInner is _connect(port, address, callback): the address looked up and connected to.
func (d *dgramMod) connectInner(c js.FunctionCall) (js.Value, error) {
	this, port, address, callback := c.This, c.Argument(0), c.Argument(1), c.Argument(2)
	return d.run(d.f, "_connect", 444, 21, this, d.connectFn, func(x *goutil.Run) js.Value {
		state := d.state(x, 444, 21, this)
		if callback.ToBoolean() {
			x.Invoke(446, 10, this, "once", "this.once", x.Str("connect"), callback)
		}
		afterDns := x.Closure(&d.connectDNST, "afterDns", 2, d.connectAfterDNS,
			x.New(connectLit, this, address, port, callback), false)
		handle := x.Get(456, 9, state, "handle")
		fn := x.Get(456, 16, handle, "lookup")
		x.CallFn(456, 16, fn, handle, "state.handle.lookup", address, afterDns)
		return js.Value{}
	})
}

// connectAfterDNS is _connect's afterDns(ex, ip).
func (d *dgramMod) connectAfterDNS(c js.FunctionCall) (js.Value, error) {
	return d.run(d.f, "afterDns", 449, 5, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		s := c.Data
		self := d.l.Var(s, "self")
		return d.inTrigger(x, 449, 5, x.GetK(450, 11, self, d.asyncID), d.doConnect, d.doConnectFn,
			c.Argument(0), self, c.Argument(1), d.l.Var(s, "address"), d.l.Var(s, "port"), d.l.Var(s, "callback"))
	})
}

// blocked is state.sendBlockList?.check(ip, `ipv${isIP(ip)}`), read at line:col (check at ccol, isIP
// at icol).
func (d *dgramMod) blocked(x *goutil.Run, line, col, ccol, icol int, state, ip js.Value) bool {
	bl := x.Get(line, col, state, "sendBlockList")
	if x.Err != nil || bl.IsNullish() {
		return false
	}
	check := x.Get(line, ccol, bl, "check")
	family := x.ToStr(line, icol, x.Prim(line, icol, d.isIP, ip))
	family = x.Add(line, icol, x.Str("ipv"), family)
	return x.CallFn(line, ccol, check, bl, "state.sendBlockList?.check", ip, family).ToBoolean()
}

// doConnectFn is doConnect(ex, self, ip, address, port, callback).
func (d *dgramMod) doConnectFn(c js.FunctionCall) (js.Value, error) {
	ex, self, ip, address, port, callback := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4), c.Argument(5)
	return d.run(d.f, "doConnect", 461, 21, c.This, d.doConnect, func(x *goutil.Run) js.Value {
		state := d.state(x, 461, 21, self)
		if !x.Get(462, 14, state, "handle").ToBoolean() {
			return js.Value{}
		}
		if !ex.ToBoolean() && d.blocked(x, 464, 20, 35, 51, state, ip) {
			ex = d.newCode(x, 465, 10, "ERR_IP_BLOCKED", ip)
		}
		if x.Err == nil && !ex.ToBoolean() {
			err := x.Invoke(468, 30, x.Get(468, 23, state, "handle"), "connect", "state.handle.connect", ip, port)
			if err.ToBoolean() {
				ex = x.Construct(470, 12, d.exceptionWithHostPort, err, x.Str("connect"), address, port)
			}
		}
		if x.Err != nil {
			return js.Value{}
		}
		if ex.ToBoolean() {
			x.Set(475, 24, state, "connectState", x.Number(connectDisconnected))
			fail := x.Closure(&d.connectFailT, "", 0, d.connectFail, x.New(connectFailLit, self, callback, ex), false)
			return x.Invoke(476, 20, d.process, "nextTick", "process.nextTick", fail)
		}
		x.Set(486, 22, state, "connectState", x.Number(connectConnected))
		x.Invoke(487, 11, d.process, "nextTick", "process.nextTick", x.Closure(&d.connectedT, "", 0, d.connected, x.New(selfLit, self), false))
		return js.Value{}
	})
}

// connectFail is doConnect's tick for a failed connect: the callback, or 'error'.
func (d *dgramMod) connectFail(c js.FunctionCall) (js.Value, error) {
	return d.run(d.f, "", 477, 11, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		self, callback, ex := d.l.Var(c.Data, "self"), d.l.Var(c.Data, "callback"), d.l.Var(c.Data, "ex")
		if callback.ToBoolean() {
			x.Invoke(478, 14, self, "removeListener", "self.removeListener", x.Str("connect"), callback)
			x.Call(479, 9, callback, js.Value{}, "callback", ex)
		} else {
			x.Invoke(481, 14, self, "emit", "self.emit", x.Str("error"), ex)
		}
		return js.Value{}
	})
}

// connected is doConnect's tick for a connect: 'connect'.
func (d *dgramMod) connected(c js.FunctionCall) (js.Value, error) {
	return d.run(d.f, "", 487, 31, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Invoke(487, 31, d.l.Var(c.Data, "self"), "emit", "self.emit", x.Str("connect"))
	})
}

// disconnectFn is Socket.prototype.disconnect().
func (d *dgramMod) disconnectFn(c js.FunctionCall) (js.Value, error) {
	return d.method("disconnect", 492, 21, c, func(x *goutil.Run) js.Value {
		state := d.state(x, 492, 21, c.This)
		if x.Err == nil && !goutil.IsNumber(x.Get(493, 13, state, "connectState"), connectConnected) {
			d.throw(x, 494, 11, "ERR_SOCKET_DGRAM_NOT_CONNECTED")
			return js.Value{}
		}
		err := x.Invoke(496, 28, x.Get(496, 21, state, "handle"), "disconnect", "state.handle.disconnect")
		if err.ToBoolean() {
			d.throwNew(x, 498, 11, d.errnoException, err, x.Str("connect"))
		} else {
			x.Set(500, 24, state, "connectState", x.Number(connectDisconnected))
		}
		return js.Value{}
	})
}

// sendtoFn is Socket.prototype.sendto(buffer, offset, length, port, address, callback).
func (d *dgramMod) sendtoFn(c js.FunctionCall) (js.Value, error) {
	return d.method("sendto", 511, 3, c, func(x *goutil.Run) js.Value {
		a := c.Arguments
		args := make([]js.Value, 6)
		copy(args, a)
		d.validate(x, 511, 3, util.ValidateNumber, args[1], x.Str("offset"))
		d.validate(x, 512, 3, util.ValidateNumber, args[2], x.Str("length"))
		d.validate(x, 513, 3, util.ValidateNumber, args[3], x.Str("port"))
		d.validate(x, 514, 3, util.ValidateString, args[4], x.Str("address"))
		x.Invoke(516, 8, c.This, "send", "this.send", args...)
		return js.Value{}
	})
}

var bufferTypes = []string{"Buffer", "TypedArray", "DataView", "string"}

// typesArray is ['Buffer', 'TypedArray', 'DataView', 'string'].
func (d *dgramMod) typesArray(x *goutil.Run) js.Value {
	items := make([]js.Value, len(bufferTypes))
	for i, s := range bufferTypes {
		items[i] = x.Str(s)
	}
	return x.Array(items...)
}

// sliceBuffer is sliceBuffer(buffer, offset, length): a Buffer over the bytes of buffer.
func (d *dgramMod) sliceBuffer(buffer, offset, length js.Value) (js.Value, error) {
	return d.fn("sliceBuffer", 521, 7, func(x *goutil.Run) js.Value {
		if buffer.IsString() {
			buffer = x.Invoke(522, 21, d.buffer, "from", "Buffer.from", buffer)
		} else if !buffer.IsArrayBufferView() {
			d.throw(x, 524, 11, "ERR_INVALID_ARG_TYPE", "buffer", d.typesArray(x), buffer)
			return js.Value{}
		}
		off := float64(toUint32(x.Num(532, 19, offset)))
		n := float64(toUint32(x.Num(533, 19, length)))
		if x.Gt(534, 14, x.Number(off), x.Get(534, 23, buffer, "byteLength")) {
			d.throw(x, 535, 11, "ERR_BUFFER_OUT_OF_BOUNDS", "offset")
			return js.Value{}
		}
		if x.Gt(538, 23, x.Number(off+n), x.Get(538, 32, buffer, "byteLength")) {
			d.throw(x, 539, 11, "ERR_BUFFER_OUT_OF_BOUNDS", "length")
			return js.Value{}
		}
		from := x.Get(542, 17, d.buffer, "from")
		ab := x.Get(542, 29, buffer, "buffer")
		start := x.Add(542, 55, x.Get(542, 44, buffer, "byteOffset"), x.Number(off))
		return x.CallFn(542, 17, from, d.buffer, "Buffer.from", ab, start, x.Number(n))
	})
}

// fixBufferList is fixBufferList(list): list's strings and views as Buffers, or null for an item
// that is neither.
func (d *dgramMod) fixBufferList(list js.Value) (js.Value, error) {
	return d.fn("fixBufferList", 547, 19, func(x *goutil.Run) js.Value {
		newlist := x.Construct(547, 19, d.arrayCtor, x.Get(547, 34, list, "length"))
		l := x.Get(549, 28, list, "length")
		for i := 0.0; x.Err == nil && x.Lt(549, 38, x.Number(i), l); i++ {
			buf := x.GetK(550, 21, list, x.Number(i))
			switch {
			case buf.IsString():
				x.SetK(552, 18, newlist, x.Number(i), x.Invoke(552, 27, d.buffer, "from", "Buffer.from", buf))
			case !buf.IsArrayBufferView():
				return x.Null()
			default:
				from := x.Get(556, 27, d.buffer, "from")
				v := x.CallFn(556, 27, from, d.buffer, "Buffer.from", x.Get(556, 36, buf, "buffer"), x.Get(556, 48, buf, "byteOffset"), x.Get(556, 64, buf, "byteLength"))
				x.SetK(556, 18, newlist, x.Number(i), v)
			}
		}
		return newlist
	})
}

// enqueue is enqueue(self, toEnqueue): toEnqueue run once the socket is listening.
func (d *dgramMod) enqueue(self, toEnqueue js.Value) error {
	_, err := d.fn("enqueue", 564, 21, func(x *goutil.Run) js.Value {
		state := d.state(x, 564, 21, self)
		if x.Get(568, 13, state, "queue").IsUndefined() && x.Err == nil {
			x.Set(569, 17, state, "queue", x.Array())
			once := x.Get(570, 10, self, "once")
			x.CallFn(570, 10, once, self, "self.once", x.Get(570, 28, d.eventEmitter, "errorMonitor"), d.onListenError)
			x.Invoke(571, 10, self, "once", "self.once", x.Str("listening"), d.onListenSuccess)
		}
		x.Prim(573, 3, d.push, x.Get(573, 28, state, "queue"), toEnqueue)
		return js.Value{}
	})
	return err
}

// onListenSuccessFn is onListenSuccess(): the queue run.
func (d *dgramMod) onListenSuccessFn(c js.FunctionCall) (js.Value, error) {
	return d.run(d.f, "onListenSuccess", 578, 8, c.This, d.onListenSuccess, func(x *goutil.Run) js.Value {
		removeListener := x.Get(578, 8, c.This, "removeListener")
		x.CallFn(578, 8, removeListener, c.This, "this.removeListener", x.Get(578, 36, d.eventEmitter, "errorMonitor"), d.onListenError)
		x.CallFn(579, 3, d.clearQueue, c.This, "clearQueue")
		return js.Value{}
	})
}

// onListenErrorFn is onListenError(err): the queue dropped.
func (d *dgramMod) onListenErrorFn(c js.FunctionCall) (js.Value, error) {
	return d.run(d.f, "onListenError", 584, 8, c.This, d.onListenError, func(x *goutil.Run) js.Value {
		x.Invoke(584, 8, c.This, "removeListener", "this.removeListener", x.Str("listening"), d.onListenSuccess)
		x.Set(585, 28, d.state(x, 585, 7, c.This), "queue", js.Value{})
		return js.Value{}
	})
}

// clearQueueFn is clearQueue(): each queued function called.
func (d *dgramMod) clearQueueFn(c js.FunctionCall) (js.Value, error) {
	return d.run(d.f, "clearQueue", 590, 21, c.This, d.clearQueue, func(x *goutil.Run) js.Value {
		state := d.state(x, 590, 21, c.This)
		queue := x.Get(591, 23, state, "queue")
		x.Set(592, 15, state, "queue", js.Value{})
		if x.Err != nil {
			return js.Value{}
		}
		site := d.f.Site("clearQueue", 595, 28)
		x.Fail(d.r.ForOfAt(queue, js.ForOfSites{Iterator: site, Next: site, Close: site}, func(entry js.Value) error {
			x.Call(596, 5, entry, js.Value{}, "queueEntry")
			return x.Err
		}))
		return js.Value{}
	})
}

// sendFn is Socket.prototype.send(buffer, offset, length, port, address, callback).
func (d *dgramMod) sendFn(c js.FunctionCall) (js.Value, error) {
	this := c.This
	buffer, offset, length, port, address, callback := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4), c.Argument(5)
	return d.method("send", 622, 21, c, func(x *goutil.Run) js.Value {
		state := d.state(x, 622, 21, this)
		connected := goutil.IsNumber(x.Get(623, 27, state, "connectState"), connectConnected)
		slice := func(line int) {
			buffer = x.Do(line, 16, func() (js.Value, error) { return d.sliceBuffer(buffer, offset, length) })
		}
		if !connected {
			if address.ToBoolean() || (port.ToBoolean() && !port.IsFunction()) {
				slice(626)
			} else {
				callback, port, address = port, offset, length
			}
		} else {
			if length.IsNumber() {
				slice(634)
				if port.IsFunction() {
					callback = port
					port = x.Null()
				}
			} else {
				callback = offset
			}
			if x.Err == nil && (port.ToBoolean() || address.ToBoolean()) {
				d.throw(x, 644, 13, "ERR_SOCKET_DGRAM_IS_CONNECTED")
			}
		}
		var list js.Value
		if !d.isArrayAt(x, 647, 8, buffer) {
			switch {
			case buffer.IsString():
				list = x.Array(x.Invoke(649, 23, d.buffer, "from", "Buffer.from", buffer))
			case !buffer.IsArrayBufferView():
				d.throw(x, 651, 13, "ERR_INVALID_ARG_TYPE", "buffer", d.typesArray(x), buffer)
			default:
				list = x.Array(buffer)
			}
		} else if list = x.Do(660, 23, func() (js.Value, error) { return d.fixBufferList(buffer) }); x.Err == nil && !list.ToBoolean() {
			d.throw(x, 661, 11, "ERR_INVALID_ARG_TYPE", "buffer list arguments", d.typesArray(x), buffer)
		}
		if !connected {
			port = d.validate(x, 670, 12, util.ValidatePort, port, x.Str("Port"), x.Bool(false))
		}
		if !callback.IsFunction() {
			callback = js.Value{}
		}
		if address.IsFunction() {
			callback = address
			address = js.Value{}
		} else if !address.IsNullish() {
			d.validate(x, 681, 5, util.ValidateString, address, x.Str("address"))
		}
		x.Do(684, 3, func() (js.Value, error) { return js.Value{}, d.healthCheck(this) })
		if goutil.IsNumber(x.Get(686, 13, state, "bindState"), bindUnbound) {
			x.Invoke(687, 10, this, "bind", "this.bind", x.New(bindPortLit, x.Number(0), x.Bool(true)), x.Null())
		}
		if goutil.IsNumber(x.Get(689, 12, list, "length"), 0) {
			x.Prim(690, 5, d.push, list, x.Invoke(690, 37, d.buffer, "alloc", "Buffer.alloc", x.Number(0)))
		}
		if x.Err != nil {
			return js.Value{}
		}
		if !goutil.IsNumber(x.Get(694, 13, state, "bindState"), bindBound) {
			send := x.Get(695, 46, this, "send")
			bound := x.Prim(695, 19, d.bind, send, this, list, port, address, callback)
			x.Do(695, 5, func() (js.Value, error) { return js.Value{}, d.enqueue(this, bound) })
			return js.Value{}
		}
		scope := x.New(sendLit, this, list, address, port, callback)
		if !connected {
			afterDns := x.Closure(&d.sendDNST, "afterDns", 2, d.sendAfterDNS, scope, false)
			handle := x.Get(709, 11, state, "handle")
			fn := x.Get(709, 18, handle, "lookup")
			x.CallFn(709, 18, fn, handle, "state.handle.lookup", address, afterDns)
		} else {
			x.Do(711, 5, func() (js.Value, error) {
				return d.sendAfterDNS(js.FunctionCall{Arguments: []js.Value{x.Null(), x.Null()}, Data: scope})
			})
		}
		return js.Value{}
	})
}

// sendAfterDNS is send's afterDns(ex, ip).
func (d *dgramMod) sendAfterDNS(c js.FunctionCall) (js.Value, error) {
	return d.run(d.f, "afterDns", 701, 5, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		s := c.Data
		self := d.l.Var(s, "self")
		return d.inTrigger(x, 701, 5, x.GetK(702, 11, self, d.asyncID), d.doSend, d.doSendFn,
			c.Argument(0), self, c.Argument(1), d.l.Var(s, "list"), d.l.Var(s, "address"), d.l.Var(s, "port"), d.l.Var(s, "callback"))
	})
}

// doSendFn is doSend(ex, self, ip, list, address, port, callback).
func (d *dgramMod) doSendFn(c js.FunctionCall) (js.Value, error) {
	ex, self, ip, list, address, port, callback := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4), c.Argument(5), c.Argument(6)
	return d.run(d.f, "doSend", 716, 21, c.This, d.doSend, func(x *goutil.Run) js.Value {
		state := d.state(x, 716, 21, self)
		if ex.ToBoolean() {
			if callback.IsFunction() {
				x.Invoke(720, 15, d.process, "nextTick", "process.nextTick", callback, ex)
				return js.Value{}
			}
			fail := x.Closure(&d.sendFailT, "", 0, d.sendFail, x.New(selfExLit, self, ex), false)
			x.Invoke(724, 13, d.process, "nextTick", "process.nextTick", fail)
			return js.Value{}
		} else if !x.Get(726, 21, state, "handle").ToBoolean() {
			return js.Value{}
		}
		if ip.ToBoolean() && d.blocked(x, 730, 19, 34, 50, state, ip) {
			if callback.ToBoolean() {
				nextTick := x.Get(732, 15, d.process, "nextTick")
				x.CallFn(732, 15, nextTick, d.process, "process.nextTick", callback, d.newCode(x, 732, 34, "ERR_IP_BLOCKED", ip))
			}
			return js.Value{}
		}
		req := x.Construct(737, 15, d.sendWrap)
		x.Set(738, 12, req, "list", list)
		x.Set(739, 15, req, "address", address)
		x.Set(740, 12, req, "port", port)
		if callback.ToBoolean() {
			x.Set(742, 18, req, "callback", callback)
			x.Set(743, 20, req, "oncomplete", d.afterSend)
		}
		var err js.Value
		if port.ToBoolean() {
			handle := x.Get(748, 17, state, "handle")
			send := x.Get(748, 24, handle, "send")
			err = x.CallFn(748, 24, send, handle, "state.handle.send", req, list, x.Get(748, 45, list, "length"), port, ip, x.Bool(callback.ToBoolean()))
		} else {
			handle := x.Get(750, 17, state, "handle")
			send := x.Get(750, 24, handle, "send")
			err = x.CallFn(750, 24, send, handle, "state.handle.send", req, list, x.Get(750, 45, list, "length"), x.Bool(callback.ToBoolean()))
		}
		if x.Ge(752, 11, err, x.Number(1)) {
			if callback.ToBoolean() {
				x.Invoke(756, 15, d.process, "nextTick", "process.nextTick", callback, x.Null(), x.Sub(756, 44, err, x.Number(1)))
			}
			return js.Value{}
		}
		if err.ToBoolean() && callback.ToBoolean() {
			ex := x.Construct(762, 16, d.exceptionWithHostPort, err, x.Str("send"), address, port)
			x.Invoke(763, 13, d.process, "nextTick", "process.nextTick", callback, ex)
		}
		return js.Value{}
	})
}

// sendFail is doSend's tick for a failed lookup with no callback: 'error'.
func (d *dgramMod) sendFail(c js.FunctionCall) (js.Value, error) {
	return d.run(d.f, "", 724, 33, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Invoke(724, 33, d.l.Var(c.Data, "self"), "emit", "self.emit", x.Str("error"), d.l.Var(c.Data, "ex"))
	})
}

// afterSendFn is afterSend(err, sent), a send request's oncomplete.
func (d *dgramMod) afterSendFn(c js.FunctionCall) (js.Value, error) {
	err, sent := c.Argument(0), c.Argument(1)
	return d.run(d.f, "afterSend", 769, 11, c.This, d.afterSend, func(x *goutil.Run) js.Value {
		if err.ToBoolean() {
			err = x.Construct(769, 11, d.exceptionWithHostPort, err, x.Str("send"), x.Get(769, 55, c.This, "address"), x.Get(769, 69, c.This, "port"))
		} else {
			err = x.Null()
		}
		x.Invoke(774, 8, c.This, "callback", "this.callback", err, sent)
		return js.Value{}
	})
}

// closeFn is Socket.prototype.close(callback).
func (d *dgramMod) closeFn(c js.FunctionCall) (js.Value, error) {
	this, callback := c.This, c.Argument(0)
	return d.method("close", 778, 21, c, func(x *goutil.Run) js.Value {
		state := d.state(x, 778, 21, this)
		queue := x.Get(779, 23, state, "queue")
		if callback.IsFunction() {
			x.Invoke(782, 10, this, "on", "this.on", x.Str("close"), callback)
		}
		if x.Err != nil {
			return js.Value{}
		}
		if !queue.IsUndefined() {
			x.Prim(785, 5, d.push, queue, x.Prim(785, 31, d.bind, x.Get(785, 58, this, "close"), this))
			return this
		}
		x.Do(789, 3, func() (js.Value, error) { return js.Value{}, d.healthCheck(this) })
		x.Do(790, 3, func() (js.Value, error) { return js.Value{}, d.stopReceiving(this) })
		x.Invoke(791, 16, x.Get(791, 9, state, "handle"), "close", "state.handle.close")
		x.Set(792, 16, state, "handle", x.Null())
		d.inTrigger(x, 793, 3, x.GetK(793, 34, this, d.asyncID), x.Get(794, 38, d.process, "nextTick"), nil, d.socketCloseNT, this)
		return this
	})
}

// asyncDisposeFn is Socket.prototype[SymbolAsyncDispose](), an async function.
func (d *dgramMod) asyncDisposeFn(c js.FunctionCall) (js.Value, error) {
	v, err := d.run(d.f, "", 802, 12, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if !d.handleOf(x, 802, 12, 27, c.This).ToBoolean() {
			return js.Value{}
		}
		promisified := x.Prim(805, 32, d.promisify, x.Get(805, 47, c.This, "close"))
		return x.Do(805, 10, func() (js.Value, error) { return d.r.Call(promisified, c.This) })
	})
	return goutil.Settle(d.r, v, err)
}

// socketCloseNTFn is socketCloseNT(self): 'close'.
func (d *dgramMod) socketCloseNTFn(c js.FunctionCall) (js.Value, error) {
	return d.run(d.f, "socketCloseNT", 810, 8, c.This, d.socketCloseNT, func(x *goutil.Run) js.Value {
		x.Invoke(810, 8, c.Argument(0), "emit", "self.emit", x.Str("close"))
		return js.Value{}
	})
}

// addressFn is Socket.prototype.address().
func (d *dgramMod) addressFn(c js.FunctionCall) (js.Value, error) {
	return d.method("address", 815, 3, c, func(x *goutil.Run) js.Value {
		x.Do(815, 3, func() (js.Value, error) { return js.Value{}, d.healthCheck(c.This) })
		out := x.Object()
		err := x.Invoke(818, 41, d.handleOf(x, 818, 19, 34, c.This), "getsockname", "this[kStateSymbol].handle.getsockname", out)
		if err.ToBoolean() {
			d.throwNew(x, 820, 11, d.errnoException, err, x.Str("getsockname"))
		}
		return out
	})
}

// remoteAddressFn is Socket.prototype.remoteAddress().
func (d *dgramMod) remoteAddressFn(c js.FunctionCall) (js.Value, error) {
	return d.method("remoteAddress", 827, 3, c, func(x *goutil.Run) js.Value {
		x.Do(827, 3, func() (js.Value, error) { return js.Value{}, d.healthCheck(c.This) })
		state := d.state(x, 829, 21, c.This)
		if x.Err == nil && !goutil.IsNumber(x.Get(830, 13, state, "connectState"), connectConnected) {
			d.throw(x, 831, 11, "ERR_SOCKET_DGRAM_NOT_CONNECTED")
			return js.Value{}
		}
		out := x.Object()
		err := x.Invoke(834, 28, x.Get(834, 21, state, "handle"), "getpeername", "state.handle.getpeername", out)
		if err.ToBoolean() {
			d.throwNew(x, 836, 11, d.errnoException, err, x.Str("getpeername"))
		}
		return out
	})
}

// handleCall is this[kStateSymbol].handle.name(...args) at line (the [ at 19, handle at 34, the
// method at 41), an error number thrown as an ErrnoException of syscall name at line+2.
func (d *dgramMod) handleCall(x *goutil.Run, line int, this js.Value, name string, args ...js.Value) {
	err := x.Invoke(line, 41, d.handleOf(x, line, 19, 34, this), name, "this[kStateSymbol].handle."+name, args...)
	if err.ToBoolean() {
		d.throwNew(x, line+2, 11, d.errnoException, err, x.Str(name))
	}
}

// flag is arg ? 1 : 0.
func (d *dgramMod) flag(arg js.Value) js.Value {
	if arg.ToBoolean() {
		return d.r.Number(1)
	}
	return d.r.Number(0)
}

func (d *dgramMod) setBroadcastFn(c js.FunctionCall) (js.Value, error) {
	return d.method("setBroadcast", 843, 19, c, func(x *goutil.Run) js.Value {
		d.handleCall(x, 843, c.This, "setBroadcast", d.flag(c.Argument(0)))
		return js.Value{}
	})
}

func (d *dgramMod) setTTLFn(c js.FunctionCall) (js.Value, error) {
	return d.method("setTTL", 851, 3, c, func(x *goutil.Run) js.Value {
		ttl := c.Argument(0)
		d.validate(x, 851, 3, util.ValidateNumber, ttl, x.Str("ttl"))
		d.handleCall(x, 853, c.This, "setTTL", ttl)
		return ttl
	})
}

func (d *dgramMod) setMulticastTTLFn(c js.FunctionCall) (js.Value, error) {
	return d.method("setMulticastTTL", 863, 3, c, func(x *goutil.Run) js.Value {
		ttl := c.Argument(0)
		d.validate(x, 863, 3, util.ValidateNumber, ttl, x.Str("ttl"))
		d.handleCall(x, 865, c.This, "setMulticastTTL", ttl)
		return ttl
	})
}

func (d *dgramMod) setMulticastLoopbackFn(c js.FunctionCall) (js.Value, error) {
	return d.method("setMulticastLoopback", 875, 19, c, func(x *goutil.Run) js.Value {
		d.handleCall(x, 875, c.This, "setMulticastLoopback", d.flag(c.Argument(0)))
		return c.Argument(0)
	})
}

func (d *dgramMod) setMulticastInterfaceFn(c js.FunctionCall) (js.Value, error) {
	return d.method("setMulticastInterface", 885, 3, c, func(x *goutil.Run) js.Value {
		x.Do(885, 3, func() (js.Value, error) { return js.Value{}, d.healthCheck(c.This) })
		d.validate(x, 886, 3, util.ValidateString, c.Argument(0), x.Str("interfaceAddress"))
		d.handleCall(x, 888, c.This, "setMulticastInterface", c.Argument(0))
		return js.Value{}
	})
}

// membership is addMembership or dropMembership (name) of line.
func (d *dgramMod) membership(c js.FunctionCall, name string, line int) (js.Value, error) {
	return d.method(name, line, 3, c, func(x *goutil.Run) js.Value {
		x.Do(line, 3, func() (js.Value, error) { return js.Value{}, d.healthCheck(c.This) })
		if x.Err == nil && !c.Argument(0).ToBoolean() {
			d.throw(x, line+3, 11, "ERR_MISSING_ARGS", "multicastAddress")
			return js.Value{}
		}
		handle := x.Get(line+6, 11, d.state(x, line+6, 26, c.This), "handle")
		err := x.Invoke(line+7, 22, handle, name, "handle."+name, c.Argument(0), c.Argument(1))
		if err.ToBoolean() {
			d.throwNew(x, line+9, 11, d.errnoException, err, x.Str(name))
		}
		return js.Value{}
	})
}

func (d *dgramMod) addMembershipFn(c js.FunctionCall) (js.Value, error) {
	return d.membership(c, "addMembership", 896)
}

func (d *dgramMod) dropMembershipFn(c js.FunctionCall) (js.Value, error) {
	return d.membership(c, "dropMembership", 912)
}

// sourceMembership is addSourceSpecificMembership or dropSourceSpecificMembership (name) of line.
func (d *dgramMod) sourceMembership(c js.FunctionCall, name string, line int) (js.Value, error) {
	return d.method(name, line, 3, c, func(x *goutil.Run) js.Value {
		x.Do(line, 3, func() (js.Value, error) { return js.Value{}, d.healthCheck(c.This) })
		d.validate(x, line+2, 3, util.ValidateString, c.Argument(0), x.Str("sourceAddress"))
		d.validate(x, line+3, 3, util.ValidateString, c.Argument(1), x.Str("groupAddress"))
		handle := x.Get(line+6, 24, d.state(x, line+6, 9, c.This), "handle")
		err := x.Invoke(line+6, 31, handle, name, "this[kStateSymbol].handle."+name, c.Argument(0), c.Argument(1), c.Argument(2))
		if err.ToBoolean() {
			d.throwNew(x, line+10, 11, d.errnoException, err, x.Str(name))
		}
		return js.Value{}
	})
}

func (d *dgramMod) addSourceSpecificMembershipFn(c js.FunctionCall) (js.Value, error) {
	return d.sourceMembership(c, "addSourceSpecificMembership", 928)
}

func (d *dgramMod) dropSourceSpecificMembershipFn(c js.FunctionCall) (js.Value, error) {
	return d.sourceMembership(c, "dropSourceSpecificMembership", 946)
}

// healthCheck is healthCheck(socket): ERR_SOCKET_DGRAM_NOT_RUNNING once the socket has no handle.
func (d *dgramMod) healthCheck(socket js.Value) error {
	_, err := d.fn("healthCheck", 962, 14, func(x *goutil.Run) js.Value {
		if x.Err == nil && !d.handleOf(x, 962, 14, 29, socket).ToBoolean() {
			d.throw(x, 964, 11, "ERR_SOCKET_DGRAM_NOT_RUNNING")
		}
		return js.Value{}
	})
	return err
}

// stopReceiving is stopReceiving(socket).
func (d *dgramMod) stopReceiving(socket js.Value) error {
	_, err := d.fn("stopReceiving", 970, 23, func(x *goutil.Run) js.Value {
		state := d.state(x, 970, 23, socket)
		if !x.Get(972, 14, state, "receiving").ToBoolean() {
			return js.Value{}
		}
		x.Invoke(975, 16, x.Get(975, 9, state, "handle"), "recvStop", "state.handle.recvStop")
		x.Set(976, 19, state, "receiving", x.Bool(false))
		return js.Value{}
	})
	return err
}

// onMessageFn is onMessage(nread, handle, buf, rinfo), the handle's onmessage.
func (d *dgramMod) onMessageFn(c js.FunctionCall) (js.Value, error) {
	nread, handle, buf, rinfo := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
	return d.run(d.f, "onMessage", 981, 22, c.This, d.onMessage, func(x *goutil.Run) js.Value {
		self := x.GetK(981, 22, handle, d.owner)
		if x.Lt(982, 13, nread, x.Number(0)) {
			emit := x.Get(983, 17, self, "emit")
			return x.CallFn(983, 17, emit, self, "self.emit", x.Str("error"), x.Construct(983, 31, d.errnoException, nread, x.Str("recvmsg")))
		}
		if state := d.state(x, 985, 11, self); !state.IsNullish() {
			if bl := x.Get(985, 27, state, "receiveBlockList"); !bl.IsNullish() {
				check := x.Get(985, 45, bl, "check")
				address := x.Get(985, 57, rinfo, "address")
				var family js.Value
				if f := x.Get(986, 57, rinfo, "family"); !f.IsNullish() {
					family = x.Invoke(986, 65, f, "toLocaleLowerCase", "rinfo.family?.toLocaleLowerCase")
				}
				if x.CallFn(985, 45, check, bl, "self[kStateSymbol]?.receiveBlockList?.check", address, family).ToBoolean() {
					return js.Value{}
				}
			}
		}
		x.Set(989, 14, rinfo, "size", x.Get(989, 20, buf, "length"))
		x.Invoke(990, 8, self, "emit", "self.emit", x.Str("message"), buf, rinfo)
		return js.Value{}
	})
}

// onErrorFn is onError(nread, handle, error), the handle's onerror.
func (d *dgramMod) onErrorFn(c js.FunctionCall) (js.Value, error) {
	return d.run(d.f, "onError", 995, 22, c.This, d.onError, func(x *goutil.Run) js.Value {
		self := x.GetK(995, 22, c.Argument(1), d.owner)
		return x.Invoke(996, 15, self, "emit", "self.emit", x.Str("error"), c.Argument(2))
	})
}

// refOrUnref is Socket.prototype.ref or unref (name) of line.
func (d *dgramMod) refOrUnref(c js.FunctionCall, name string, line int) (js.Value, error) {
	return d.method(name, line, 22, c, func(x *goutil.Run) js.Value {
		if handle := d.handleOf(x, line, 22, 37, c.This); handle.ToBoolean() {
			x.Invoke(line+3, 12, handle, name, "handle."+name)
		}
		return c.This
	})
}

func (d *dgramMod) refFn(c js.FunctionCall) (js.Value, error) { return d.refOrUnref(c, "ref", 1001) }

func (d *dgramMod) unrefFn(c js.FunctionCall) (js.Value, error) {
	return d.refOrUnref(c, "unref", 1011)
}

// sizeMethod is one of the buffer size methods (name) of line: bufferSize(this, size, recv) at col.
func (d *dgramMod) sizeMethod(c js.FunctionCall, name string, line, col int, size js.Value, recv, ret bool) (js.Value, error) {
	return d.method(name, line, col, c, func(x *goutil.Run) js.Value {
		v := x.Do(line, col, func() (js.Value, error) { return d.bufferSize(c.This, size, recv) })
		if ret {
			return v
		}
		return js.Value{}
	})
}

func (d *dgramMod) setRecvBufferSizeFn(c js.FunctionCall) (js.Value, error) {
	return d.sizeMethod(c, "setRecvBufferSize", 1021, 3, c.Argument(0), true, false)
}

func (d *dgramMod) setSendBufferSizeFn(c js.FunctionCall) (js.Value, error) {
	return d.sizeMethod(c, "setSendBufferSize", 1026, 3, c.Argument(0), false, false)
}

func (d *dgramMod) getRecvBufferSizeFn(c js.FunctionCall) (js.Value, error) {
	return d.sizeMethod(c, "getRecvBufferSize", 1031, 10, d.r.Number(0), true, true)
}

func (d *dgramMod) getSendBufferSizeFn(c js.FunctionCall) (js.Value, error) {
	return d.sizeMethod(c, "getSendBufferSize", 1036, 10, d.r.Number(0), false, true)
}

// queueMethod is getSendQueueSize or getSendQueueCount (name) of line.
func (d *dgramMod) queueMethod(c js.FunctionCall, name string, line int) (js.Value, error) {
	return d.method(name, line, 14, c, func(x *goutil.Run) js.Value {
		return x.Invoke(line, 36, d.handleOf(x, line, 14, 29, c.This), name, "this[kStateSymbol].handle."+name)
	})
}

func (d *dgramMod) getSendQueueSizeFn(c js.FunctionCall) (js.Value, error) {
	return d.queueMethod(c, "getSendQueueSize", 1040)
}

func (d *dgramMod) getSendQueueCountFn(c js.FunctionCall) (js.Value, error) {
	return d.queueMethod(c, "getSendQueueCount", 1044)
}
