package net

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/cluster/child: cluster in a worker, whose servers listen on the primary's handles.

// clusterChild is a worker's module state.
type clusterChild struct {
	cluster, handles, indexes                  js.Value
	path, owner, noop, setInterval, clearInter js.Value
	kNoFailure, timeoutMax                     js.Value
	setupWorkerFn, getServerFn, disconnectFn   js.Value

	discT, onmessageT, replyT, listeningT, closeT            *js.FunctionTemplate
	refT, unrefT, listenT, rrCloseT, sockT, checkT, exitAckT *js.FunctionTemplate
	destroyAckT, destroyExitT                                *js.FunctionTemplate
}

func loadClusterChild(r *js.Runtime, module js.Value) error {
	m, err := clusterOf(r)
	if err != nil {
		return err
	}
	c := &clusterChild{}
	m.c = c
	if err := builtin.Take(r, m.l, builtin.Imp("internal/assert", &m.assert), builtin.Imp("path", &c.path), builtin.Imp("events", &m.eventEmitter),
		builtin.Imp("internal/async_hooks", &c.owner, "symbols", "owner_symbol")); err != nil {
		return err
	}
	for _, id := range []string{"internal/cluster/worker", "internal/cluster/utils"} {
		if _, err := builtin.Require(r, id); err != nil {
			return err
		}
	}
	errs, err := builtin.Binding(r, "errors")
	if err != nil {
		return err
	}
	codes, err := m.l.Get(errs, "exitCodes")
	if err != nil {
		return err
	}
	noFailure, err := m.l.Get(codes, "kNoFailure")
	if err := keepValue(&c.kNoFailure, noFailure, err); err != nil {
		return err
	}
	if err := builtin.Take(r, m.l, builtin.Imp("internal/timers", &c.timeoutMax, "TIMEOUT_MAX"), builtin.Imp("timers", &c.setInterval, "setInterval"),
		builtin.Imp("timers", &c.clearInter, "clearInterval")); err != nil {
		return err
	}
	cluster, err := m.newSafe(m.eventEmitter)
	if err := keepValue(&c.cluster, cluster, err); err != nil {
		return err
	}
	handles, err := m.newSafe(m.safeMap)
	if err := keepValue(&c.handles, handles, err); err != nil {
		return err
	}
	indexes, err := m.newSafe(m.safeMap)
	if err := keepValue(&c.indexes, indexes, err); err != nil {
		return err
	}
	p, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	noop, err := p.Get("FunctionPrototype")
	if err := keepValue(&c.noop, noop, err); err != nil {
		return err
	}
	if c.setupWorkerFn, err = m.function("", 0, m.setupWorker); err != nil {
		return err
	}
	if c.getServerFn, err = m.function("", 3, m.getServer); err != nil {
		return err
	}
	if c.disconnectFn, err = m.function("_disconnect", 1, m.childDisconnect); err != nil {
		return err
	}
	for _, kv := range []struct {
		key string
		v   js.Value
	}{
		{"isWorker", r.Bool(true)}, {"isMaster", r.Bool(false)}, {"isPrimary", r.Bool(false)}, {"worker", m.null()},
		{"Worker", m.worker}, {"_setupWorker", c.setupWorkerFn}, {"_getServer", c.getServerFn},
	} {
		if err := m.l.Set(cluster, kv.key, kv.v); err != nil {
			return err
		}
	}
	if err := m.methods(m.workerProto, m.workerMethods, []goutil.Method{
		goutil.NewMethod("disconnect", "", 0, m.childWorkerDisconnect), goutil.NewMethod("destroy", "", 0, m.childWorkerDestroy),
	}); err != nil {
		return err
	}
	return module.Set("exports", cluster)
}

// setupWorker is cluster._setupWorker(): the worker, which tells the primary it is online and
// hears it.
func (m *clusterMod) setupWorker(c js.FunctionCall) (js.Value, error) {
	ch := m.c
	return m.l.In(m.fc, "cluster._setupWorker", 37, 18, c.This, ch.setupWorkerFn, func(x *goutil.Run) js.Value {
		uid := x.Get(37, 22, x.Get(37, 18, m.process, "env"), "NODE_UNIQUE_ID")
		id := x.Do(37, 9, func() (js.Value, error) {
			n, err := uid.ToNumber()
			return x.Number(n), err
		})
		opts := x.Object("id", int32Of(x, 37, 37, id), "process", m.process, "state", x.Str("online"))
		worker := x.Construct(36, 18, m.worker, opts)
		x.Set(42, 18, ch.cluster, "worker", worker)
		scope := x.New(workerLit, worker)
		x.Invoke(44, 11, m.process, "once", "process.once", x.Str("disconnect"), x.Closure(&ch.discT, "", 0, m.childProcessDisconnected, scope, false))
		on := x.Get(54, 11, m.process, "on")
		onmessage := x.Closure(&ch.onmessageT, "onmessage", 2, m.childOnMessage, scope, true)
		if x.Err != nil {
			return js.Value{}
		}
		listener, err := m.internal(worker, onmessage)
		x.Fail(err)
		x.CallFn(54, 11, on, m.process, "process.on", x.Str("internalMessage"), listener)
		online := x.Object("act", x.Str("online"))
		x.Do(55, 3, func() (js.Value, error) { return m.childSend(online, js.Value{}) })
		return js.Value{}
	})
}

// childProcessDisconnected is _setupWorker's listener of the process' disconnect: a disconnect the
// worker did not ask for ends the process.
func (m *clusterMod) childProcessDisconnected(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fc, "", 45, 12, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		worker := m.l.Var(c.Data, "worker")
		x.Emit(45, 12, worker, "worker.emit", x.Str("disconnect"))
		if !x.Get(47, 17, worker, "exitedAfterDisconnect").ToBoolean() {
			x.Invoke(50, 15, m.process, "exit", "process.exit", m.c.kNoFailure)
		}
		return js.Value{}
	})
}

// childOnMessage is _setupWorker's onmessage(message, handle): a connection, or the primary's
// disconnect.
func (m *clusterMod) childOnMessage(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fc, "onmessage", 58, 17, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		message, handle := c.Argument(0), c.Argument(1)
		if goutil.Is(x.Get(58, 17, message, "act"), "newconn") {
			x.Do(59, 7, func() (js.Value, error) { return m.onconnection(message, handle) })
		} else if goutil.Is(x.Get(60, 22, message, "act"), "disconnect") {
			x.Prim(61, 7, m.reflectApply, m.c.disconnectFn, m.l.Var(c.Data, "worker"), x.Array(x.Bool(true)))
		}
		return js.Value{}
	})
}

var getServerReplyLit = goutil.NewLiteral("obj", "cb", "indexesKey", "index")
var getServerListenLit = goutil.NewLiteral("obj", "options", "message", "indexesKey")

// getServer is cluster._getServer(obj, options, cb), obj a net.Server or dgram.Socket: the primary
// gives the handle its options' address listens on, the shared one or a round-robin one.
func (m *clusterMod) getServer(c js.FunctionCall) (js.Value, error) {
	ch := m.c
	return m.l.In(m.fc, "cluster._getServer", 67, 25, c.This, ch.getServerFn, func(x *goutil.Run) js.Value {
		obj, options, cb := c.Argument(0), c.Argument(1), c.Argument(2)
		address := x.Get(67, 25, options, "address")
		if x.Lt(70, 20, x.Get(70, 15, options, "port"), x.Number(0)) && address.IsString() &&
			!goutil.Is(x.Get(71, 15, m.process, "platform"), "win32") {
			address = x.Invoke(72, 20, ch.path, "resolve", "path.resolve", address)
		}
		parts := x.Array(address, x.Get(77, 15, options, "port"), x.Get(78, 15, options, "addressType"), x.Get(79, 15, options, "fd"))
		indexesKey := x.Prim(74, 22, m.arrayJoin, parts, x.Str(":"))
		if x.Err != nil {
			return js.Value{}
		}
		indexSet, err := ch.indexes.MapGet(indexesKey)
		if err != nil {
			x.Fail(err)
			return js.Value{}
		}
		if indexSet.IsUndefined() {
			indexSet = x.Object("nextIndex", x.Number(0), "set", x.Construct(85, 37, m.safeSet))
			x.Fail(ch.indexes.MapSet(indexesKey, indexSet))
		}
		next := m.l.Var(indexSet, "nextIndex")
		index := x.Number(numberOf(next) + 1)
		index, next = next, index
		x.Fail(m.l.Set(indexSet, "nextIndex", next))
		x.Fail(m.l.Var(indexSet, "set").SetAdd(index))
		message := x.Object("act", x.Str("queryServer"), "index", index, "data", x.Null())
		copyInto(x, 95, 8, message, options)
		x.Set(98, 19, message, "address", address)
		if x.Get(101, 11, obj, "_getServerData").ToBoolean() {
			x.Set(102, 18, message, "data", x.Invoke(102, 24, obj, "_getServerData", "obj._getServerData"))
		}
		reply := x.Closure(&ch.replyT, "", 2, m.getServerReply, x.New(getServerReplyLit, obj, cb, indexesKey, index), false)
		x.Do(104, 3, func() (js.Value, error) { return m.childSend(message, reply) })
		listening := x.Closure(&ch.listeningT, "", 0, m.getServerListening, x.New(getServerListenLit, obj, options, message, indexesKey), false)
		x.Invoke(117, 7, obj, "once", "obj.once", x.Str("listening"), listening)
		return js.Value{}
	})
}

// getServerReply is _getServer's callback of the primary's reply: a shared handle, or a round-robin
// one when none came.
func (m *clusterMod) getServerReply(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fc, "", 105, 20, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		obj, cb := m.l.Var(c.Data, "obj"), m.l.Var(c.Data, "cb")
		indexesKey, index := m.l.Var(c.Data, "indexesKey"), m.l.Var(c.Data, "index")
		reply, handle := c.Argument(0), c.Argument(1)
		if x.Get(105, 20, obj, "_setServerData").IsFunction() {
			set := x.Get(106, 11, obj, "_setServerData")
			x.CallFn(106, 11, set, obj, "obj._setServerData", x.Get(106, 32, reply, "data"))
		}
		if handle.ToBoolean() {
			x.Do(110, 7, func() (js.Value, error) { return m.shared(reply, handle, indexesKey, index, cb) })
		} else {
			x.Do(113, 7, func() (js.Value, error) { return m.rr(reply, indexesKey, index, cb) })
		}
		return js.Value{}
	})
}

// getServerListening is _getServer's listener of obj's listening: the primary hears the address.
func (m *clusterMod) getServerListening(c js.FunctionCall) (js.Value, error) {
	ch := m.c
	return m.l.In(m.fc, "", 119, 18, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		obj, options, message := m.l.Var(c.Data, "obj"), m.l.Var(c.Data, "options"), m.l.Var(c.Data, "message")
		has, err := ch.indexes.MapHas(m.l.Var(c.Data, "indexesKey"))
		if err != nil || !has {
			x.Fail(err)
			return js.Value{}
		}
		x.Set(122, 26, x.Get(122, 13, ch.cluster, "worker"), "state", x.Str("listening"))
		address := x.Invoke(123, 25, obj, "address", "obj.address")
		x.Set(124, 17, message, "act", x.Str("listening"))
		var port js.Value
		if !address.IsNullish() {
			port = x.Get(125, 28, address, "port")
		}
		if !port.ToBoolean() {
			port = x.Get(125, 47, options, "port")
		}
		x.Set(125, 18, message, "port", port)
		x.Do(126, 5, func() (js.Value, error) { return m.childSend(message, js.Value{}) })
		return js.Value{}
	})
}

// removeIndexesKey is removeIndexesKey(indexesKey, index): the index goes, and the key with its
// last one.
func (m *clusterMod) removeIndexesKey(indexesKey, index js.Value) error {
	ch := m.c
	indexSet, err := ch.indexes.MapGet(indexesKey)
	if err != nil || !indexSet.ToBoolean() {
		return err
	}
	set := m.l.Var(indexSet, "set")
	if _, err := set.SetDelete(index); err != nil {
		return err
	}
	if n, err := set.Size(); err != nil || n != 0 {
		return err
	}
	_, err = ch.indexes.MapDelete(indexesKey)
	return err
}

var sharedCloseLit = goutil.NewLiteral("key", "indexesKey", "index", "close", "handle", "callee")

// shared is shared(message, { handle, indexesKey, index }, cb): the server listens on the handle the
// workers share, whose close the primary hears of.
func (m *clusterMod) shared(message, handle, indexesKey, index, cb js.Value) (js.Value, error) {
	ch := m.c
	return m.l.In(m.fc, "shared", 144, 23, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		key := x.Get(144, 23, message, "key")
		closeFn := x.Get(147, 24, handle, "close")
		scope := x.New(sharedCloseLit, key, indexesKey, index, closeFn, handle, js.Value{})
		patched := x.Closure(&ch.closeT, "", 0, m.sharedClose, scope, true)
		if x.Err != nil {
			return js.Value{}
		}
		x.Fail(m.l.Set(scope, "callee", patched))
		x.Set(149, 16, handle, "close", patched)
		m.assertFreshKey(x, 155, key)
		x.Fail(ch.handles.MapSet(key, handle))
		x.Call(157, 3, cb, js.Value{}, "cb", x.Get(157, 14, message, "errno"), handle)
		return js.Value{}
	})
}

// assertFreshKey is assert(handles.has(key) === false) at line.
func (m *clusterMod) assertFreshKey(x *goutil.Run, line int, key js.Value) {
	if x.Err != nil {
		return
	}
	has, err := m.c.handles.MapHas(key)
	x.Fail(err)
	x.Call(line, 3, m.assert, js.Value{}, "assert", x.Bool(!has))
}

// sharedClose is the shared handle's close: the primary hears of it before the handle's own close.
func (m *clusterMod) sharedClose(c js.FunctionCall) (js.Value, error) {
	ch := m.c
	return m.l.In(m.fc, "handle.close", 150, 5, c.This, m.l.Var(c.Data, "callee"), func(x *goutil.Run) js.Value {
		key := m.l.Var(c.Data, "key")
		msg := x.Object("act", x.Str("close"), "key", key)
		x.Do(150, 5, func() (js.Value, error) { return m.childSend(msg, js.Value{}) })
		if x.Err != nil {
			return js.Value{}
		}
		_, err := ch.handles.MapDelete(key)
		x.Fail(err)
		x.Fail(m.removeIndexesKey(m.l.Var(c.Data, "indexesKey"), m.l.Var(c.Data, "index")))
		return x.Prim(153, 12, m.reflectApply, m.l.Var(c.Data, "close"), m.l.Var(c.Data, "handle"), x.Array(c.Arguments...))
	})
}

var rrScopeLit = goutil.NewLiteral("message", "indexesKey", "index", "key", "fakeHandle")

// rr is rr(message, { indexesKey, index }, cb): the server gets a faux handle, the primary handing
// it the connections; an interval keeps the process alive while the handle is ref'd.
func (m *clusterMod) rr(message, indexesKey, index, cb js.Value) (js.Value, error) {
	ch := m.c
	return m.l.In(m.fc, "rr", 162, 15, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		if x.Get(162, 15, message, "errno").ToBoolean() {
			return x.Call(163, 12, cb, js.Value{}, "cb", x.Get(163, 23, message, "errno"), x.Null())
		}
		key := x.Get(165, 21, message, "key")
		scope := x.New(rrScopeLit, message, indexesKey, index, key, x.Null())
		closeFn := x.Closure(&ch.rrCloseT, "close", 0, m.rrClose, scope, true)
		listen := x.Closure(&ch.listenT, "listen", 1, m.rrListen, scope, true)
		ref := x.Closure(&ch.refT, "ref", 0, m.rrRef, scope, true)
		unref := x.Closure(&ch.unrefT, "unref", 0, m.rrUnref, scope, true)
		getsockname := x.Closure(&ch.sockT, "getsockname", 1, m.rrGetsockname, scope, true)
		handle := x.Object("close", closeFn, "listen", listen, "ref", ref, "unref", unref)
		x.Invoke(216, 10, handle, "ref", "handle.ref")
		if x.Get(217, 15, message, "sockname").ToBoolean() {
			x.Set(218, 24, handle, "getsockname", getsockname)
		}
		m.assertFreshKey(x, 221, key)
		if x.Err != nil {
			return js.Value{}
		}
		x.Fail(ch.handles.MapSet(key, handle))
		x.Call(223, 3, cb, js.Value{}, "cb", x.Number(0), handle)
		return js.Value{}
	})
}

func (m *clusterMod) rrRef(c js.FunctionCall) (js.Value, error) {
	ch := m.c
	return m.l.In(m.fc, "ref", 170, 20, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if !m.l.Var(c.Data, "fakeHandle").ToBoolean() {
			timer := x.Call(170, 20, ch.setInterval, js.Value{}, "setInterval", ch.noop, ch.timeoutMax)
			if x.Err == nil {
				x.Fail(m.l.Set(c.Data, "fakeHandle", timer))
			}
		}
		return js.Value{}
	})
}

func (m *clusterMod) rrUnref(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fc, "unref", 175, 7, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		m.unrefFake(x, c.Data)
		return js.Value{}
	})
}

// unrefFake is unref()'s body, of the faux handle whose scope is scope.
func (m *clusterMod) unrefFake(x *goutil.Run, scope js.Value) {
	if fake := m.l.Var(scope, "fakeHandle"); fake.ToBoolean() {
		x.Call(175, 7, m.c.clearInter, js.Value{}, "clearInterval", fake)
		if x.Err == nil {
			x.Fail(m.l.Set(scope, "fakeHandle", x.Null()))
		}
	}
}

func (m *clusterMod) rrListen(c js.FunctionCall) (js.Value, error) { return m.r.Number(0), nil }

// rrClose is the faux handle's close: the primary hears of it, once.
func (m *clusterMod) rrClose(c js.FunctionCall) (js.Value, error) {
	ch := m.c
	return m.l.In(m.fc, "close", 195, 5, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		key := m.l.Var(c.Data, "key")
		if key.IsUndefined() {
			return js.Value{}
		}
		x.Do(195, 5, func() (js.Value, error) {
			return m.l.In(m.fc, "unref", 175, 7, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
				m.unrefFake(y, c.Data)
				return js.Value{}
			})
		})
		msg := x.Object("act", x.Str("close"), "key", key)
		x.Do(200, 5, func() (js.Value, error) { return m.childSend(msg, js.Value{}) })
		if x.Err != nil {
			return js.Value{}
		}
		_, err := ch.handles.MapDelete(key)
		x.Fail(err)
		x.Fail(m.removeIndexesKey(m.l.Var(c.Data, "indexesKey"), m.l.Var(c.Data, "index")))
		x.Fail(m.l.Set(c.Data, "key", js.Value{}))
		return js.Value{}
	})
}

func (m *clusterMod) rrGetsockname(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fc, "getsockname", 208, 7, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if m.l.Var(c.Data, "key").ToBoolean() {
			x.Prim(208, 7, m.objectAssign, c.Argument(0), x.Get(208, 33, m.l.Var(c.Data, "message"), "sockname"))
		}
		return x.Number(0)
	})
}

// onconnection is onconnection(message, handle): the server takes the connection the primary handed
// over unless it is closed or full, and the primary hears which.
func (m *clusterMod) onconnection(message, handle js.Value) (js.Value, error) {
	ch := m.c
	return m.l.In(m.fc, "onconnection", 228, 23, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		key := x.Get(228, 23, message, "key")
		if x.Err != nil {
			return js.Value{}
		}
		server, err := ch.handles.MapGet(key)
		if err != nil {
			x.Fail(err)
			return js.Value{}
		}
		accepted := !server.IsUndefined()
		if accepted && x.GetK(232, 25, server, ch.owner).ToBoolean() {
			self := x.GetK(233, 24, server, ch.owner)
			if !x.Get(234, 14, self, "maxConnections").IsNullish() &&
				x.Ge(235, 27, x.Get(235, 14, self, "_connections"), x.Get(235, 35, self, "maxConnections")) &&
				!x.Get(236, 15, self, "dropMaxConnection").ToBoolean() {
				accepted = false
			}
		}
		ack := x.Object("ack", x.Get(241, 23, message, "seq"), "accepted", x.Bool(accepted))
		x.Do(241, 3, func() (js.Value, error) { return m.childSend(ack, js.Value{}) })
		if accepted {
			x.Invoke(244, 12, server, "onconnection", "server.onconnection", x.Number(0), handle)
		} else {
			x.Invoke(246, 12, handle, "close", "handle.close")
		}
		return js.Value{}
	})
}

// childSend is send(message, cb), sendHelper to the primary.
func (m *clusterMod) childSend(message, cb js.Value) (js.Value, error) {
	return m.l.In(m.fc, "send", 250, 10, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Do(250, 10, func() (js.Value, error) { return m.sendHelper(m.process, message, m.null(), cb) })
	})
}

var disconnectLit = goutil.NewLiteral("waitingCount", "primaryInitiated")

// childDisconnect is _disconnect(primaryInitiated), with this the worker: the servers close, then
// the worker disconnects, telling the primary first when it chose to.
func (m *clusterMod) childDisconnect(c js.FunctionCall) (js.Value, error) {
	ch := m.c
	return m.l.In(m.fc, "_disconnect", 254, 30, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		x.Set(254, 30, c.This, "exitedAfterDisconnect", x.Bool(true))
		scope := x.New(disconnectLit, x.Number(1), c.Argument(0))
		check := x.Closure(&ch.checkT, "checkWaitingCount", 0, m.checkWaitingCount, scope, true)
		values := x.Invoke(273, 32, ch.handles, "values", "handles.values")
		x.Do(273, 32, func() (js.Value, error) {
			return js.Value{}, m.r.ForOf(values, func(handle js.Value) error {
				n := numberOf(m.l.Var(scope, "waitingCount"))
				if err := m.l.Set(scope, "waitingCount", x.Number(n+1)); err != nil {
					return err
				}
				if x.GetK(276, 15, handle, ch.owner).ToBoolean() {
					owner := x.GetK(277, 13, handle, ch.owner)
					closeFn := x.Get(277, 28, owner, "close")
					x.CallFn(277, 28, closeFn, owner, "handle[owner_symbol].close", check)
				} else {
					x.Invoke(279, 14, handle, "close", "handle.close", check)
				}
				return x.Err
			})
		})
		if x.Err != nil {
			return js.Value{}
		}
		x.Fail(ch.handles.MapClear())
		x.Do(283, 3, func() (js.Value, error) { return m.checkWaitingCountIn(scope) })
		return js.Value{}
	})
}

func (m *clusterMod) checkWaitingCount(c js.FunctionCall) (js.Value, error) {
	return m.checkWaitingCountAs(c.This, c.Data)
}

func (m *clusterMod) checkWaitingCountIn(scope js.Value) (js.Value, error) {
	return m.checkWaitingCountAs(js.Value{}, scope)
}

// checkWaitingCountAs is checkWaitingCount(), called on this: the last server closed disconnects.
func (m *clusterMod) checkWaitingCountAs(this, scope js.Value) (js.Value, error) {
	ch := m.c
	return m.l.In(m.fc, "checkWaitingCount", 258, 5, this, js.Value{}, func(x *goutil.Run) js.Value {
		n := numberOf(m.l.Var(scope, "waitingCount")) - 1
		x.Fail(m.l.Set(scope, "waitingCount", x.Number(n)))
		if n != 0 || x.Err != nil {
			return js.Value{}
		}
		if m.l.Var(scope, "primaryInitiated").ToBoolean() {
			x.Invoke(266, 17, m.process, "disconnect", "process.disconnect")
			return js.Value{}
		}
		msg := x.Object("act", x.Str("exitedAfterDisconnect"))
		ack := x.Closure(&ch.exitAckT, "", 0, m.ackDisconnect, js.Value{}, false)
		x.Do(268, 9, func() (js.Value, error) { return m.childSend(msg, ack) })
		return js.Value{}
	})
}

// ackDisconnect and destroyAckDisconnect are the arrows () => process.disconnect() of
// checkWaitingCount and destroy.
func (m *clusterMod) ackDisconnect(c js.FunctionCall) (js.Value, error) {
	return m.processDisconnect(c, 268, 62)
}

func (m *clusterMod) destroyAckDisconnect(c js.FunctionCall) (js.Value, error) {
	return m.processDisconnect(c, 305, 58)
}

func (m *clusterMod) processDisconnect(c js.FunctionCall, line, col int) (js.Value, error) {
	return m.l.In(m.fc, "", line, col, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Invoke(line, col, m.process, "disconnect", "process.disconnect")
	})
}

func (m *clusterMod) childWorkerDisconnect(c js.FunctionCall) (js.Value, error) {
	ch := m.c
	return m.workerMethod(m.fc, "disconnect", 288, 12, c, m.workerMethods["disconnect"], func(x *goutil.Run) js.Value {
		this := c.This
		if !goutil.Is(x.Get(288, 12, this, "state"), "disconnecting") && !goutil.Is(x.Get(288, 46, this, "state"), "destroying") {
			x.Set(289, 16, this, "state", x.Str("disconnecting"))
			x.Prim(290, 5, m.reflectApply, ch.disconnectFn, this, x.Array())
		}
		return this
	})
}

func (m *clusterMod) childWorkerDestroy(c js.FunctionCall) (js.Value, error) {
	ch := m.c
	return m.workerMethod(m.fc, "destroy", 297, 12, c, m.workerMethods["destroy"], func(x *goutil.Run) js.Value {
		this := c.This
		if goutil.Is(x.Get(297, 12, this, "state"), "destroying") {
			return js.Value{}
		}
		x.Set(300, 30, this, "exitedAfterDisconnect", x.Bool(true))
		if !x.Invoke(301, 13, this, "isConnected", "this.isConnected").ToBoolean() {
			if x.Err == nil {
				x.Invoke(302, 13, m.process, "exit", "process.exit", ch.kNoFailure)
			}
			return js.Value{}
		}
		x.Set(304, 16, this, "state", x.Str("destroying"))
		msg := x.Object("act", x.Str("exitedAfterDisconnect"))
		ack := x.Closure(&ch.destroyAckT, "", 0, m.destroyAckDisconnect, js.Value{}, false)
		x.Do(305, 5, func() (js.Value, error) { return m.childSend(msg, ack) })
		x.Invoke(306, 13, m.process, "once", "process.once", x.Str("disconnect"), x.Closure(&ch.destroyExitT, "", 0, m.exitOnDisconnect, js.Value{}, false))
		return js.Value{}
	})
}

func (m *clusterMod) exitOnDisconnect(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fc, "", 306, 46, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Invoke(306, 46, m.process, "exit", "process.exit", m.c.kNoFailure)
	})
}
