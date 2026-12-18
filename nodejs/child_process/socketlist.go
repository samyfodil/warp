package child_process

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// lib/internal/socket_list.js: SocketListSend and SocketListReceive, which keep track of the sockets
// of a net.Server that were sent over an IPC channel, and of those received.

var (
	slReqLit     = goutil.NewLiteral("cmd", "key")
	slCountLit   = goutil.NewLiteral("cmd", "key", "count")
	slRequestLit = goutil.NewLiteral("self", "cmd", "callback", "onclose", "onreply")
	slRecvLit    = goutil.NewLiteral("this", "onempty")
)

func loadSocketList(r *js.Runtime, module js.Value) error {
	m, err := cpOf(r)
	if err != nil {
		return err
	}
	if err := m.makeSocketLists(); err != nil {
		return err
	}
	return m.exports(module, "SocketListSend", m.socketListSend, "SocketListReceive", m.socketListReceive)
}

func (m *cpMod) makeSocketLists() error {
	if !m.socketListSend.IsUndefined() {
		return nil
	}
	m.slMethods = map[string]js.Value{}
	send, err := m.class("SocketListSend", 2, m.slSendCtor, m.slMethods, []classMethod{
		{"_request", 4, m.slRequest}, {"close", 1, m.slClose}, {"getConnections", 1, m.slGetConnections},
	})
	if err != nil {
		return err
	}
	recv, err := m.class("SocketListReceive", 2, m.slRecvCtor, m.slMethods, []classMethod{{"add", 1, m.slAdd}})
	if err != nil {
		return err
	}
	m.socketListSend, m.socketListReceive = send, recv
	return nil
}

// slSendCtor is SocketListSend's constructor(child, key).
func (m *cpMod) slSendCtor(c js.FunctionCall) (js.Value, error) {
	child, key := c.Argument(0), c.Argument(1)
	return m.construct(m.fl, "SocketListSend", 10, 5, func(x *goutil.Run) js.Value {
		this := x.Do(10, 5, func() (js.Value, error) { return m.r.Construct(m.eventEmitter, c.NewTarget) })
		x.Set(11, 14, this, "key", key)
		x.Set(12, 16, this, "child", child)
		exit := x.Closure(&m.slExitT, "", 0, m.slExit, this, false)
		x.Invoke(13, 11, child, "once", "child.once", x.Str("exit"), exit)
		return this
	})
}

// slExit is the constructor's () => this.emit('exit', this).
func (m *cpMod) slExit(c js.FunctionCall) (js.Value, error) {
	this := c.Data
	return m.run(m.fl, "", 13, 35, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Emit(13, 35, this, "this.emit", x.Str("exit"), this)
	})
}

// slRequest is SocketListSend.prototype._request(msg, cmd, swallowErrors, callback).
func (m *cpMod) slRequest(c js.FunctionCall) (js.Value, error) {
	this := c.This
	msg, cmd, swallowErrors, callback := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
	return m.run(m.fl, "_request", 19, 15, this, m.slMethods["_request"], func(x *goutil.Run) js.Value {
		scope := x.New(slRequestLit, this, cmd, callback, js.Value{}, js.Value{})
		onclose := x.Closure(&m.slOnCloseT, "onclose", 0, m.slOnClose, scope, true)
		onreply := x.Closure(&m.slOnReplyT, "onreply", 1, m.slOnReply, scope, true)
		if x.Err != nil {
			return js.Value{}
		}
		x.Fail(m.l.Set(scope, "onclose", onclose))
		x.Fail(m.l.Set(scope, "onreply", onreply))
		child := x.Get(19, 15, this, "child")
		if connected := x.Get(19, 21, child, "connected"); x.Err == nil && !connected.ToBoolean() {
			return x.Call(19, 39, onclose, js.Value{}, "onclose")
		}
		x.Invoke(20, 16, x.Get(20, 10, this, "child"), "_send", "this.child._send", msg, js.Value{}, swallowErrors)
		x.Invoke(35, 16, x.Get(35, 10, this, "child"), "once", "this.child.once", x.Str("disconnect"), onclose)
		x.Invoke(36, 16, x.Get(36, 10, this, "child"), "on", "this.child.on", x.Str("internalMessage"), onreply)
		return js.Value{}
	})
}

// slOnClose is _request's onclose(): the child disconnected before it replied.
func (m *cpMod) slOnClose(c js.FunctionCall) (js.Value, error) {
	scope := c.Data
	return m.run(m.fl, "onclose", 23, 12, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		child := x.Get(23, 12, m.l.Var(scope, "self"), "child")
		x.Invoke(23, 18, child, "removeListener", "self.child.removeListener", x.Str("internalMessage"), m.l.Var(scope, "onreply"))
		e := m.newCode(x, 24, 16, "ERR_CHILD_CLOSED_BEFORE_REPLY")
		x.Call(24, 7, m.l.Var(scope, "callback"), js.Value{}, "callback", e)
		return js.Value{}
	})
}

// slOnReply is _request's onreply(msg): the child's reply, when msg is it.
func (m *cpMod) slOnReply(c js.FunctionCall) (js.Value, error) {
	scope, msg := c.Data, c.Argument(0)
	return m.run(m.fl, "onreply", 28, 17, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		self := m.l.Var(scope, "self")
		if !x.Get(28, 17, msg, "cmd").StrictEquals(m.l.Var(scope, "cmd")) ||
			!x.Get(28, 36, msg, "key").StrictEquals(x.Get(28, 49, self, "key")) {
			return js.Value{}
		}
		x.Invoke(29, 18, x.Get(29, 12, self, "child"), "removeListener", "self.child.removeListener", x.Str("disconnect"), m.l.Var(scope, "onclose"))
		x.Invoke(30, 18, x.Get(30, 12, self, "child"), "removeListener", "self.child.removeListener", x.Str("internalMessage"), m.l.Var(scope, "onreply"))
		x.Call(32, 7, m.l.Var(scope, "callback"), js.Value{}, "callback", x.Null(), msg)
		return js.Value{}
	})
}

// slClose is SocketListSend.prototype.close(callback).
func (m *cpMod) slClose(c js.FunctionCall) (js.Value, error) {
	this, callback := c.This, c.Argument(0)
	return m.run(m.fl, "close", 40, 10, this, m.slMethods["close"], func(x *goutil.Run) js.Value {
		request := x.Get(40, 10, this, "_request")
		msg := x.New(slReqLit, x.Str("NODE_SOCKET_NOTIFY_CLOSE"), x.Get(42, 17, this, "key"))
		x.CallFn(40, 10, request, this, "this._request", msg, x.Str("NODE_SOCKET_ALL_CLOSED"), x.Bool(true), callback)
		return js.Value{}
	})
}

// slGetConnections is SocketListSend.prototype.getConnections(callback).
func (m *cpMod) slGetConnections(c js.FunctionCall) (js.Value, error) {
	this, callback := c.This, c.Argument(0)
	return m.run(m.fl, "getConnections", 47, 10, this, m.slMethods["getConnections"], func(x *goutil.Run) js.Value {
		request := x.Get(47, 10, this, "_request")
		msg := x.New(slReqLit, x.Str("NODE_SOCKET_GET_COUNT"), x.Get(49, 17, this, "key"))
		cb := x.Closure(&m.slCountT, "", 2, m.slCount, callback, false)
		x.CallFn(47, 10, request, this, "this._request", msg, x.Str("NODE_SOCKET_COUNT"), x.Bool(false), cb)
		return js.Value{}
	})
}

// slCount is getConnections' (err, msg) => callback(null, msg.count).
func (m *cpMod) slCount(c js.FunctionCall) (js.Value, error) {
	callback, err, msg := c.Data, c.Argument(0), c.Argument(1)
	return m.run(m.fl, "", 51, 23, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if err.ToBoolean() {
			return x.Call(51, 23, callback, js.Value{}, "callback", err)
		}
		x.Call(52, 7, callback, js.Value{}, "callback", x.Null(), x.Get(52, 26, msg, "count"))
		return js.Value{}
	})
}

// slRecvCtor is SocketListReceive's constructor(child, key).
func (m *cpMod) slRecvCtor(c js.FunctionCall) (js.Value, error) {
	child, key := c.Argument(0), c.Argument(1)
	return m.construct(m.fl, "SocketListReceive", 61, 5, func(x *goutil.Run) js.Value {
		this := x.Do(61, 5, func() (js.Value, error) { return m.r.Construct(m.eventEmitter, c.NewTarget) })
		onempty := x.Closure(&m.slOnEmptyT, "onempty", 1, m.slOnEmpty, this, true)
		x.Set(63, 22, this, "connections", x.Number(0))
		x.Set(64, 14, this, "key", key)
		x.Set(65, 16, this, "child", child)
		listener := x.Closure(&m.slMsgT, "", 1, m.slMsg, x.New(slRecvLit, this, onempty), false)
		x.Invoke(76, 16, x.Get(76, 10, this, "child"), "on", "this.child.on", x.Str("internalMessage"), listener)
		return this
	})
}

// slOnEmpty is the constructor's onempty(self): the sockets were all closed.
func (m *cpMod) slOnEmpty(c js.FunctionCall) (js.Value, error) {
	self := c.Argument(0)
	return m.run(m.fl, "onempty", 68, 17, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if connected := x.Get(68, 23, x.Get(68, 17, self, "child"), "connected"); x.Err != nil || !connected.ToBoolean() {
			return js.Value{}
		}
		child := x.Get(70, 12, self, "child")
		send := x.Get(70, 18, child, "_send")
		msg := x.New(slReqLit, x.Str("NODE_SOCKET_ALL_CLOSED"), x.Get(72, 19, self, "key"))
		x.CallFn(70, 18, send, child, "self.child._send", msg, js.Value{}, x.Bool(true))
		return js.Value{}
	})
}

// slMsg is the constructor's 'internalMessage' listener (msg) => ...: the sender asks to be told
// when the sockets are all closed, or how many there are.
func (m *cpMod) slMsg(c js.FunctionCall) (js.Value, error) {
	scope, msg := c.Data, c.Argument(0)
	return m.run(m.fl, "", 77, 15, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		this, onempty := m.l.Var(scope, "this"), m.l.Var(scope, "onempty")
		if !x.Get(77, 15, msg, "key").StrictEquals(x.Get(77, 28, this, "key")) || x.Err != nil {
			return js.Value{}
		}
		if goutil.Is(x.Get(79, 15, msg, "cmd"), "NODE_SOCKET_NOTIFY_CLOSE") {
			if goutil.IsNumber(x.Get(81, 18, this, "connections"), 0) {
				return x.Call(81, 44, onempty, js.Value{}, "onempty", this)
			}
			x.Invoke(84, 14, this, "once", "this.once", x.Str("empty"), onempty)
		} else if goutil.Is(x.Get(85, 22, msg, "cmd"), "NODE_SOCKET_GET_COUNT") {
			if connected := x.Get(86, 25, x.Get(86, 19, this, "child"), "connected"); x.Err != nil || !connected.ToBoolean() {
				return js.Value{}
			}
			child := x.Get(87, 14, this, "child")
			send := x.Get(87, 20, child, "_send")
			reply := x.New(slCountLit, x.Str("NODE_SOCKET_COUNT"), x.Get(89, 19, this, "key"), x.Get(90, 23, this, "connections"))
			x.CallFn(87, 20, send, child, "this.child._send", reply)
		}
		return js.Value{}
	})
}

// slAdd is SocketListReceive.prototype.add(obj): obj.socket is one more connection, until it closes.
func (m *cpMod) slAdd(c js.FunctionCall) (js.Value, error) {
	this, obj := c.This, c.Argument(0)
	return m.run(m.fl, "add", 97, 10, this, m.slMethods["add"], func(x *goutil.Run) js.Value {
		n := x.Get(97, 10, this, "connections")
		x.Set(97, 21, this, "connections", x.Number(x.Num(97, 21, n)+1))
		socket := x.Get(100, 9, obj, "socket")
		closed := x.Closure(&m.slAddCloseT, "", 0, m.slAddClose, this, false)
		x.Invoke(100, 16, socket, "once", "obj.socket.once", x.Str("close"), closed)
		return js.Value{}
	})
}

// slAddClose is add's 'close' listener: one connection fewer, and 'empty' at none.
func (m *cpMod) slAddClose(c js.FunctionCall) (js.Value, error) {
	this := c.Data
	return m.run(m.fl, "", 101, 12, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		n := x.Get(101, 12, this, "connections")
		x.Set(101, 23, this, "connections", x.Number(x.Num(101, 23, n)-1))
		if goutil.IsNumber(x.Get(103, 16, this, "connections"), 0) {
			x.Emit(103, 40, this, "this.emit", x.Str("empty"), this)
		}
		return js.Value{}
	})
}
