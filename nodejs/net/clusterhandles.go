package net

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// The primary's handles of internal/cluster/shared_handle and round_robin_handle: a SharedHandle's
// listening handle goes to each worker, a RoundRobinHandle's server takes the connections and hands
// them to its workers in turn.

// handleCtor runs body as the constructor name's, which new or a plain call ran, at line:col.
func (m *clusterMod) handleCtor(f *goutil.Frames, name string, line, col int, c js.FunctionCall, callee js.Value, body func(x *goutil.Run)) error {
	ctor := !c.NewTarget.IsUndefined()
	x := &goutil.Run{L: m.l, F: f, Name: name, Ctor: ctor}
	run := func() error {
		body(x)
		return x.Err
	}
	if ctor {
		return f.Construct(name, line, col, c.This, run)
	}
	return f.Method(name, line, col, c.This, callee, run)
}

// handleModules requires what the handles use: assert, net and internal/dgram.
func (m *clusterMod) handleModules(r *js.Runtime) error {
	if !m.netModule.IsUndefined() {
		return nil
	}
	return builtin.Take(r, m.l, builtin.Imp("internal/assert", &m.assert), builtin.Imp("internal/dgram", &m.internalDgram), builtin.Imp("net", &m.netModule))
}

func loadSharedHandle(r *js.Runtime, module js.Value) error {
	m, err := clusterOf(r)
	if err != nil {
		return err
	}
	if err := m.handleModules(r); err != nil {
		return err
	}
	if m.sharedHandle, err = declare(r, "SharedHandle", 3, m.sharedHandleFn); err != nil {
		return err
	}
	proto, err := m.sharedHandle.Get("prototype")
	if err != nil {
		return err
	}
	m.shMethods = map[string]js.Value{}
	if err := m.methods(proto, m.shMethods, []goutil.Method{
		goutil.NewMethod("add", "", 2, m.sharedAdd), goutil.NewMethod("remove", "", 1, m.sharedRemove),
	}); err != nil {
		return err
	}
	return module.Set("exports", m.sharedHandle)
}

// sharedHandleFn is SharedHandle(key, address, { port, addressType, fd, flags }): the handle the
// workers share, made now; a number for one that failed.
func (m *clusterMod) sharedHandleFn(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.handleCtor(m.fsh, "SharedHandle", 13, 39, c, m.sharedHandle, func(x *goutil.Run) {
		this, key, address, opts := c.This, c.Argument(0), c.Argument(1), c.Argument(2)
		port := x.Do(13, 39, func() (js.Value, error) { return goutil.Destructure(m.r, opts, "port", "") })
		addressType := x.Get(13, 45, opts, "addressType")
		fd := x.Get(13, 58, opts, "fd")
		flags := x.Get(13, 62, opts, "flags")
		x.Set(14, 12, this, "key", key)
		x.Set(15, 16, this, "workers", x.Construct(15, 18, m.safeMap))
		x.Set(16, 15, this, "handle", x.Null())
		x.Set(17, 14, this, "errno", x.Number(0))
		var rval js.Value
		if goutil.Is(addressType, "udp4") || goutil.Is(addressType, "udp6") {
			rval = x.Invoke(21, 18, m.internalDgram, "_createSocketHandle", "dgram._createSocketHandle", address, port, addressType, fd, flags)
		} else {
			rval = x.Invoke(23, 16, m.netModule, "_createServerHandle", "net._createServerHandle", address, port, addressType, fd, flags)
		}
		if rval.IsNumber() {
			x.Set(26, 16, this, "errno", rval)
		} else {
			x.Set(28, 17, this, "handle", rval)
		}
	})
}

func (m *clusterMod) sharedAdd(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fsh, "SharedHandle.add", 32, 3, c.This, m.shMethods["add"], func(x *goutil.Run) js.Value {
		this, worker, send := c.This, c.Argument(0), c.Argument(1)
		workers := x.Get(32, 16, this, "workers")
		has := x.Get(32, 24, workers, "has")
		had := x.CallFn(32, 24, has, workers, "this.workers.has", x.Get(32, 35, worker, "id"))
		x.Call(32, 3, m.assert, js.Value{}, "assert", x.Bool(!had.ToBoolean()))
		workers = x.Get(33, 8, this, "workers")
		set := x.Get(33, 16, workers, "set")
		x.CallFn(33, 16, set, workers, "this.workers.set", x.Get(33, 27, worker, "id"), worker)
		errno := x.Get(34, 13, this, "errno")
		x.Call(34, 3, send, js.Value{}, "send", errno, x.Null(), x.Get(34, 31, this, "handle"))
		return js.Value{}
	})
}

func (m *clusterMod) sharedRemove(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fsh, "SharedHandle.remove", 38, 13, c.This, m.shMethods["remove"], func(x *goutil.Run) js.Value {
		this, worker := c.This, c.Argument(0)
		workers := x.Get(38, 13, this, "workers")
		has := x.Get(38, 21, workers, "has")
		if !x.CallFn(38, 21, has, workers, "this.workers.has", x.Get(38, 32, worker, "id")).ToBoolean() {
			return x.Bool(false)
		}
		workers = x.Get(41, 8, this, "workers")
		remove := x.Get(41, 16, workers, "delete")
		x.CallFn(41, 16, remove, workers, "this.workers.delete", x.Get(41, 30, worker, "id"))
		if !goutil.IsNumber(x.Get(43, 20, x.Get(43, 12, this, "workers"), "size"), 0) {
			return x.Bool(false)
		}
		x.Invoke(46, 15, x.Get(46, 8, this, "handle"), "close", "this.handle.close")
		x.Set(47, 15, this, "handle", x.Null())
		return x.Bool(x.Err == nil)
	})
}

func loadRRHandle(r *js.Runtime, module js.Value) error {
	m, err := clusterOf(r)
	if err != nil {
		return err
	}
	if err := m.handleModules(r); err != nil {
		return err
	}
	if _, err := builtin.Require(r, "internal/cluster/utils"); err != nil {
		return err
	}
	if err := builtin.Take(r, m.l, builtin.Imp("internal/linkedlist", &m.llAppend, "append"), builtin.Imp("internal/linkedlist", &m.llInit, "init"),
		builtin.Imp("internal/linkedlist", &m.llIsEmpty, "isEmpty"), builtin.Imp("internal/linkedlist", &m.llPeek, "peek"),
		builtin.Imp("internal/linkedlist", &m.llRemove, "remove")); err != nil {
		return err
	}
	tcp, err := builtin.Binding(r, "tcp_wrap")
	if err != nil {
		return err
	}
	constants, err := m.l.Get(tcp, "constants")
	if err := keepValue(&m.tcpConstants, constants, err); err != nil {
		return err
	}
	p, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	boolean, err := p.Get("Boolean")
	if err := keepValue(&m.boolean, boolean, err); err != nil {
		return err
	}
	if m.rrHandle, err = declare(r, "RoundRobinHandle", 3, m.rrHandleFn); err != nil {
		return err
	}
	proto, err := m.rrHandle.Get("prototype")
	if err != nil {
		return err
	}
	m.rrMethods = map[string]js.Value{}
	if err := m.methods(proto, m.rrMethods, []goutil.Method{
		goutil.NewMethod("add", "", 2, m.rrAdd), goutil.NewMethod("remove", "", 1, m.rrRemove),
		goutil.NewMethod("distribute", "", 2, m.rrDistribute), goutil.NewMethod("handoff", "", 1, m.rrHandoff),
	}); err != nil {
		return err
	}
	return module.Set("exports", m.rrHandle)
}

// rrHandleFn is RoundRobinHandle(key, address, { port, fd, flags, backlog, readableAll,
// writableAll }): a server listening for the workers, whose handle the handle takes once it
// listens.
func (m *clusterMod) rrHandleFn(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.handleCtor(m.frr, "RoundRobinHandle", 17, 43, c, m.rrHandle, func(x *goutil.Run) {
		this, key, address, opts := c.This, c.Argument(0), c.Argument(1), c.Argument(2)
		port := x.Do(17, 43, func() (js.Value, error) { return goutil.Destructure(m.r, opts, "port", "") })
		fd := x.Get(17, 49, opts, "fd")
		flags := x.Get(17, 53, opts, "flags")
		backlog := x.Get(17, 60, opts, "backlog")
		readableAll := x.Get(17, 69, opts, "readableAll")
		writableAll := x.Get(17, 82, opts, "writableAll")
		x.Set(18, 12, this, "key", key)
		x.Set(19, 12, this, "all", x.Construct(19, 14, m.safeMap))
		x.Set(20, 13, this, "free", x.Construct(20, 15, m.safeMap))
		list := x.Do(21, 23, func() (js.Value, error) { return m.r.NewObjectWithPrototype(m.null()) })
		x.Set(21, 16, this, "handles", x.Call(21, 18, m.llInit, js.Value{}, "init", list))
		x.Set(22, 15, this, "handle", x.Null())
		createServer := x.Get(23, 21, m.netModule, "createServer")
		fail := x.Get(23, 41, m.assert, "fail")
		x.Set(23, 15, this, "server", x.CallFn(23, 21, createServer, m.netModule, "net.createServer", fail))
		var opt js.Value
		switch {
		case x.Ge(25, 10, fd, x.Number(0)):
			server := x.Get(26, 10, this, "server")
			listen := x.Get(26, 17, server, "listen")
			x.CallFn(26, 17, listen, server, "this.server.listen", x.Object("fd", fd, "backlog", backlog))
		case x.Ge(27, 17, port, x.Number(0)):
			server := x.Get(28, 10, this, "server")
			listen := x.Get(28, 17, server, "listen")
			only := x.Get(32, 43, m.tcpConstants, "UV_TCP_IPV6ONLY")
			only = x.Do(32, 31, func() (js.Value, error) { return goutil.BitAnd(m.r, flags, only) })
			opt = x.Object("port", port, "host", address, "ipv6Only", x.Prim(32, 17, m.boolean, only), "backlog", backlog)
			x.CallFn(28, 17, listen, server, "this.server.listen", opt)
		default:
			server := x.Get(36, 10, this, "server")
			listen := x.Get(36, 17, server, "listen")
			opt = x.Object("path", address, "backlog", backlog, "readableAll", readableAll, "writableAll", writableAll)
			x.CallFn(36, 17, listen, server, "this.server.listen", opt)
		}
		if x.Err != nil {
			return
		}
		server := x.Get(42, 8, this, "server")
		x.Invoke(42, 15, server, "once", "this.server.once", x.Str("listening"), x.Closure(&m.rrListeningT, "", 0, m.rrListening, x.Object("self", this), false))
	})
}

// rrListening is the listener of the server's listening: the handle takes the server's handle and
// its connections.
func (m *clusterMod) rrListening(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.frr, "", 43, 17, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		self := m.l.Var(c.Data, "self")
		x.Set(43, 17, self, "handle", x.Get(43, 31, x.Get(43, 24, self, "server"), "_handle"))
		handle := x.Get(44, 10, self, "handle")
		x.Set(44, 30, handle, "onconnection", x.Closure(&m.rrConnT, "", 2, m.rrConnection, c.Data, false))
		x.Set(45, 25, x.Get(45, 10, self, "server"), "_handle", x.Null())
		x.Set(46, 17, self, "server", x.Null())
		return js.Value{}
	})
}

func (m *clusterMod) rrConnection(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.frr, "handle.onconnection", 44, 54, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Invoke(44, 54, m.l.Var(c.Data, "self"), "distribute", "this.distribute", c.Argument(0), c.Argument(1))
	})
}

var rrAddLit = goutil.NewLiteral("self", "worker", "send")

func (m *clusterMod) rrAdd(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.frr, "RoundRobinHandle.add", 51, 3, c.This, m.rrMethods["add"], func(x *goutil.Run) js.Value {
		this, worker, send := c.This, c.Argument(0), c.Argument(1)
		all := x.Get(51, 15, this, "all")
		has := x.Get(51, 19, all, "has")
		had := x.CallFn(51, 19, has, all, "this.all.has", x.Get(51, 30, worker, "id"))
		x.Call(51, 3, m.assert, js.Value{}, "assert", x.Bool(had.IsBool() && !had.ToBoolean()))
		all = x.Get(52, 8, this, "all")
		set := x.Get(52, 12, all, "set")
		x.CallFn(52, 12, set, all, "this.all.set", x.Get(52, 23, worker, "id"), worker)
		scope := x.New(rrAddLit, this, worker, send)
		done := x.Closure(&m.rrDoneT, "done", 0, m.rrDone, scope, false)
		if x.Get(67, 12, this, "server").IsNull() {
			return x.Call(68, 12, done, js.Value{}, "done")
		}
		x.Invoke(71, 15, x.Get(71, 8, this, "server"), "once", "this.server.once", x.Str("listening"), done)
		server := x.Get(72, 8, this, "server")
		x.Invoke(72, 15, server, "once", "this.server.once", x.Str("error"), x.Closure(&m.rrErrorT, "", 1, m.rrError, scope, false))
		return js.Value{}
	})
}

// rrDone is add's done: the worker gets the server's address, then whatever connection waits.
func (m *clusterMod) rrDone(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.frr, "done", 55, 14, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		self, send := m.l.Var(c.Data, "self"), m.l.Var(c.Data, "send")
		if x.Get(55, 21, x.Get(55, 14, self, "handle"), "getsockname").ToBoolean() {
			out := x.Object()
			x.Invoke(57, 19, x.Get(57, 12, self, "handle"), "getsockname", "this.handle.getsockname", out)
			x.Call(59, 7, send, js.Value{}, "send", x.Null(), x.Object("sockname", out), x.Null())
		} else {
			x.Call(61, 7, send, js.Value{}, "send", x.Null(), x.Null(), x.Null())
		}
		x.Invoke(64, 10, self, "handoff", "this.handoff", m.l.Var(c.Data, "worker"))
		return js.Value{}
	})
}

func (m *clusterMod) rrError(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.frr, "", 73, 5, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		send := m.l.Var(c.Data, "send")
		x.Call(73, 5, send, js.Value{}, "send", x.Get(73, 14, c.Argument(0), "errno"), x.Null())
		return js.Value{}
	})
}

func (m *clusterMod) rrRemove(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.frr, "RoundRobinHandle.remove", 78, 24, c.This, m.rrMethods["remove"], func(x *goutil.Run) js.Value {
		this, worker := c.This, c.Argument(0)
		all := x.Get(78, 24, this, "all")
		remove := x.Get(78, 28, all, "delete")
		if !x.CallFn(78, 28, remove, all, "this.all.delete", x.Get(78, 42, worker, "id")).ToBoolean() {
			return x.Bool(false)
		}
		free := x.Get(83, 8, this, "free")
		remove = x.Get(83, 13, free, "delete")
		x.CallFn(83, 13, remove, free, "this.free.delete", x.Get(83, 27, worker, "id"))
		if !goutil.IsNumber(x.Get(85, 16, x.Get(85, 12, this, "all"), "size"), 0) {
			return x.Bool(false)
		}
		for x.Err == nil && !x.Call(88, 11, m.llIsEmpty, js.Value{}, "isEmpty", x.Get(88, 24, this, "handles")).ToBoolean() {
			handle := x.Call(89, 20, m.llPeek, js.Value{}, "peek", x.Get(89, 30, this, "handles"))
			x.Invoke(90, 12, handle, "close", "handle.close")
			x.Call(91, 5, m.llRemove, js.Value{}, "remove", handle)
		}
		x.Invoke(94, 15, x.Get(94, 8, this, "handle"), "close", "this.handle.close")
		x.Set(95, 15, this, "handle", x.Null())
		return x.Bool(x.Err == nil)
	})
}

func (m *clusterMod) rrDistribute(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.frr, "RoundRobinHandle.distribute", 104, 3, c.This, m.rrMethods["distribute"], func(x *goutil.Run) js.Value {
		this, handle := c.This, c.Argument(1)
		if c.Argument(0).ToBoolean() {
			return js.Value{}
		}
		x.Call(104, 3, m.llAppend, js.Value{}, "append", x.Get(104, 15, this, "handles"), handle)
		free := x.Get(106, 32, this, "free")
		var entry js.Value
		x.Do(106, 32, func() (js.Value, error) {
			return js.Value{}, m.r.ForOfNamed(free, "this.free", func(v js.Value) error {
				entry = v
				return js.BreakLoop
			})
		})
		if !x.Prim(108, 7, m.arrayIsArray, entry).ToBoolean() {
			return js.Value{}
		}
		id := x.GetK(109, 13, entry, x.Number(0))
		worker := x.GetK(109, 26, entry, x.Number(1))
		free = x.Get(110, 10, this, "free")
		remove := x.Get(110, 15, free, "delete")
		x.CallFn(110, 15, remove, free, "this.free.delete", id)
		x.Invoke(111, 10, this, "handoff", "this.handoff", worker)
		return js.Value{}
	})
}

var rrReplyLit = goutil.NewLiteral("self", "handle", "worker")

func (m *clusterMod) rrHandoff(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.frr, "RoundRobinHandle.handoff", 116, 13, c.This, m.rrMethods["handoff"], func(x *goutil.Run) js.Value {
		this, worker := c.This, c.Argument(0)
		all := x.Get(116, 13, this, "all")
		has := x.Get(116, 17, all, "has")
		if !x.CallFn(116, 17, has, all, "this.all.has", x.Get(116, 28, worker, "id")).ToBoolean() {
			return js.Value{}
		}
		handle := x.Call(120, 18, m.llPeek, js.Value{}, "peek", x.Get(120, 28, this, "handles"))
		if x.Err != nil {
			return js.Value{}
		}
		if handle.IsNull() {
			free := x.Get(123, 10, this, "free")
			set := x.Get(123, 15, free, "set")
			x.CallFn(123, 15, set, free, "this.free.set", x.Get(123, 26, worker, "id"), worker)
			return js.Value{}
		}
		x.Call(127, 3, m.llRemove, js.Value{}, "remove", handle)
		message := x.Object("act", x.Str("newconn"), "key", x.Get(129, 47, this, "key"))
		proc := x.Get(131, 21, worker, "process")
		reply := x.Closure(&m.rrReplyT, "", 1, m.rrReply, x.New(rrReplyLit, this, handle, worker), false)
		x.Do(131, 3, func() (js.Value, error) { return m.sendHelper(proc, message, handle, reply) })
		return js.Value{}
	})
}

// rrReply is handoff's callback of the worker's reply: a connection it did not take goes to another.
func (m *clusterMod) rrReply(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.frr, "", 132, 15, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		self, handle := m.l.Var(c.Data, "self"), m.l.Var(c.Data, "handle")
		if x.Get(132, 15, c.Argument(0), "accepted").ToBoolean() {
			x.Invoke(133, 14, handle, "close", "handle.close")
		} else {
			x.Invoke(135, 12, self, "distribute", "this.distribute", x.Number(0), handle)
		}
		x.Invoke(137, 10, self, "handoff", "this.handoff", m.l.Var(c.Data, "worker"))
		return js.Value{}
	})
}
