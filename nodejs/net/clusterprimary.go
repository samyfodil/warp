package net

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/cluster/primary: cluster in the primary, which forks the workers and holds the handles
// their servers listen on.

const (
	schedNone = 1
	schedRR   = 2
)

// clusterPrimary is the primary's module state.
type clusterPrimary struct {
	cluster, intercom, handles                   js.Value
	ids                                          float64
	initialized                                  bool
	policy                                       js.Value // schedulingPolicy, the module's
	fork, path, isUsingInspector, getInspectPort js.Value
	setupPrimaryFn, forkFn, disconnectFn         js.Value
	setupSettingsNT, emitForkNT, onmessage       js.Value
	mapping                                      js.Value // methodMessageMapping

	someT, profT, logfileT, debugT, debugOnlineT *js.FunctionTemplate
	messageT, exitT, disconnectT, addT, emptyT   *js.FunctionTemplate
}

func loadClusterPrimary(r *js.Runtime, module js.Value) error {
	m, err := clusterOf(r)
	if err != nil {
		return err
	}
	p := &clusterPrimary{}
	m.p = p
	if err := builtin.Take(r, m.l, builtin.Imp("internal/errors", new(js.Value)), builtin.Imp("internal/assert", &m.assert),
		builtin.Imp("child_process", &p.fork, "fork"), builtin.Imp("path", &p.path), builtin.Imp("events", &m.eventEmitter)); err != nil {
		return err
	}
	for _, id := range []string{"internal/cluster/round_robin_handle", "internal/cluster/shared_handle", "internal/cluster/worker"} {
		if _, err := builtin.Require(r, id); err != nil {
			return err
		}
	}
	if err := builtin.Take(r, m.l, builtin.Imp("internal/util/inspector", &p.getInspectPort, "getInspectPort"),
		builtin.Imp("internal/util/inspector", &p.isUsingInspector, "isUsingInspector")); err != nil {
		return err
	}
	if _, err := builtin.Require(r, "internal/cluster/utils"); err != nil {
		return err
	}
	cluster, err := m.newSafe(m.eventEmitter)
	if err := keepValue(&p.cluster, cluster, err); err != nil {
		return err
	}
	intercom, err := m.newSafe(m.eventEmitter)
	if err := keepValue(&p.intercom, intercom, err); err != nil {
		return err
	}
	handles, err := m.newSafe(m.safeMap)
	if err := keepValue(&p.handles, handles, err); err != nil {
		return err
	}
	env, err := m.l.Get(m.process, "env")
	if err != nil {
		return err
	}
	policy, err := m.l.Get(env, "NODE_CLUSTER_SCHED_POLICY")
	if err != nil {
		return err
	}
	switch {
	case goutil.Is(policy, "rr"):
		p.policy = r.Number(schedRR)
	case goutil.Is(policy, "none"):
		p.policy = r.Number(schedNone)
	default:
		platform, err := m.l.Get(m.process, "platform")
		if err != nil {
			return err
		}
		p.policy = r.Number(schedRR)
		if goutil.Is(platform, "win32") {
			p.policy = r.Number(schedNone)
		}
	}
	workers, err := r.NewObject()
	if err != nil {
		return err
	}
	settings, err := r.NewObject()
	if err != nil {
		return err
	}
	if p.setupPrimaryFn, err = m.function("", 1, m.setupPrimaryJS); err != nil {
		return err
	}
	if p.forkFn, err = m.function("", 1, m.forkJS); err != nil {
		return err
	}
	if p.disconnectFn, err = m.function("", 1, m.clusterDisconnect); err != nil {
		return err
	}
	for _, kv := range []struct {
		key string
		v   js.Value
	}{
		{"isWorker", r.Bool(false)}, {"isMaster", r.Bool(true)}, {"isPrimary", r.Bool(true)}, {"Worker", m.worker},
		{"workers", workers}, {"settings", settings}, {"SCHED_NONE", r.Number(schedNone)}, {"SCHED_RR", r.Number(schedRR)},
		{"schedulingPolicy", p.policy}, {"setupPrimary", p.setupPrimaryFn}, {"setupMaster", p.setupPrimaryFn},
		{"fork", p.forkFn}, {"disconnect", p.disconnectFn},
	} {
		if err := m.l.Set(cluster, kv.key, kv.v); err != nil {
			return err
		}
	}
	p.policy = p.policy.Keep()
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		body   js.Func
	}{
		{&p.setupSettingsNT, "setupSettingsNT", 1, m.setupSettingsNT}, {&p.emitForkNT, "emitForkNT", 1, m.emitForkNT},
		{&p.onmessage, "onmessage", 2, m.primaryOnMessage},
	} {
		if *f.dst, err = m.function(f.name, f.length, f.body); err != nil {
			return err
		}
	}
	var mapping [5]js.Value
	for i, f := range []struct {
		name   string
		length int
		body   js.Func
	}{
		{"close", 2, m.primaryClose}, {"exitedAfterDisconnect", 2, m.primaryExitedAfterDisconnect},
		{"listening", 2, m.primaryListening}, {"online", 1, m.primaryOnline}, {"queryServer", 2, m.queryServer},
	} {
		if mapping[i], err = m.function(f.name, f.length, f.body); err != nil {
			return err
		}
	}
	scope, err := m.l.Scope("close", mapping[0], "exitedAfterDisconnect", mapping[1], "listening", mapping[2],
		"online", mapping[3], "queryServer", mapping[4])
	if err := keepValue(&p.mapping, scope, err); err != nil {
		return err
	}
	if err := m.methods(m.workerProto, m.workerMethods, []goutil.Method{
		goutil.NewMethod("disconnect", "", 0, m.primaryWorkerDisconnect), goutil.NewMethod("destroy", "", 1, m.primaryWorkerDestroy),
	}); err != nil {
		return err
	}
	return module.Set("exports", cluster)
}

func (m *clusterMod) setupPrimaryJS(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fp, "cluster.setupPrimary", 64, 39, c.This, m.p.setupPrimaryFn, func(x *goutil.Run) js.Value {
		return m.setupPrimary(x, c.Argument(0))
	})
}

// setupPrimary is cluster.setupPrimary(options): the settings, with options over those set before,
// and 'setup' with them next tick; the first call also freezes the scheduling policy.
func (m *clusterMod) setupPrimary(x *goutil.Run, options js.Value) js.Value {
	p := m.p
	args := x.Prim(64, 11, m.arraySlice, x.Get(64, 39, m.process, "argv"), x.Number(2))
	exec := x.GetK(65, 23, x.Get(65, 19, m.process, "argv"), x.Number(1))
	execArgv := x.Get(66, 23, m.process, "execArgv")
	settings := x.Object("args", args, "exec", exec, "execArgv", execArgv, "silent", x.Bool(false))
	copyInto(x, 68, 16, settings, x.Get(68, 16, p.cluster, "settings"))
	copyInto(x, 69, 8, settings, options)
	if x.Prim(76, 7, m.arraySome, x.Get(76, 35, settings, "execArgv"), x.Closure(&p.profT, "", 1, m.isProf, js.Value{}, false)).ToBoolean() &&
		!x.Prim(78, 8, m.arraySome, x.Get(78, 36, settings, "execArgv"), x.Closure(&p.logfileT, "", 1, m.isLogfile, js.Value{}, false)).ToBoolean() {
		list := spread(x, 80, 38, x.Get(80, 38, settings, "execArgv"), "settings.execArgv")
		x.Set(80, 23, settings, "execArgv", x.Array(append(list, x.Str("--logfile=v8-%p.log"))...))
	}
	x.Set(83, 20, p.cluster, "settings", settings)
	if x.Err != nil {
		return js.Value{}
	}
	if p.initialized {
		return x.Invoke(86, 20, m.process, "nextTick", "process.nextTick", p.setupSettingsNT, settings)
	}
	p.initialized = true
	p.policy = x.Get(89, 30, p.cluster, "schedulingPolicy").Keep()
	ok := goutil.IsNumber(p.policy, schedNone) || goutil.IsNumber(p.policy, schedRR)
	msg := x.Add(91, 42, x.Str("Bad cluster.schedulingPolicy: "), x.ToStr(91, 42, p.policy))
	x.Call(90, 3, m.assert, js.Value{}, "assert", x.Bool(ok), msg)
	x.Invoke(93, 11, m.process, "nextTick", "process.nextTick", p.setupSettingsNT, settings)
	x.Invoke(95, 11, m.process, "on", "process.on", x.Str("internalMessage"), x.Closure(&p.debugT, "", 1, m.onDebugEnabled, js.Value{}, false))
	return js.Value{}
}

// isProf and isLogfile are setupPrimary's tests of an execArgv element: (s) =>
// StringPrototypeStartsWith(s, '--prof') and '--logfile='.
func (m *clusterMod) isProf(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fp, "", 77, 33, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Prim(77, 33, m.startsWith, c.Argument(0), x.Str("--prof"))
	})
}

func (m *clusterMod) isLogfile(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fp, "", 79, 34, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Prim(79, 34, m.startsWith, c.Argument(0), x.Str("--logfile="))
	})
}

// onDebugEnabled is setupPrimary's internalMessage listener: NODE_DEBUG_ENABLED starts the debugger
// in each worker online, and in each other one once it is.
func (m *clusterMod) onDebugEnabled(c js.FunctionCall) (js.Value, error) {
	p := m.p
	return m.l.In(m.fp, "", 96, 17, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if !goutil.Is(x.Get(96, 17, c.Argument(0), "cmd"), "NODE_DEBUG_ENABLED") {
			return js.Value{}
		}
		workers := x.Prim(99, 26, m.objectValues, x.Get(99, 47, p.cluster, "workers"))
		list, err := elements(workers)
		x.Fail(err)
		x.Each(99, 26, list, func(worker js.Value) bool {
			state := x.Get(100, 18, worker, "state")
			if goutil.Is(state, "online") || goutil.Is(x.Get(100, 47, worker, "state"), "listening") {
				debug := x.Get(101, 17, m.process, "_debugProcess")
				pid := x.Get(101, 46, x.Get(101, 38, worker, "process"), "pid")
				x.CallFn(101, 17, debug, m.process, "process._debugProcess", pid)
			} else {
				x.Invoke(103, 16, worker, "once", "worker.once", x.Str("online"), x.Closure(&p.debugOnlineT, "", 0, m.debugOnline, js.Value{}, true))
			}
			return true
		})
		return js.Value{}
	})
}

func (m *clusterMod) debugOnline(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fp, "", 104, 19, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		debug := x.Get(104, 19, m.process, "_debugProcess")
		pid := x.Get(104, 46, x.Get(104, 38, c.This, "process"), "pid")
		return x.CallFn(104, 19, debug, m.process, "process._debugProcess", pid)
	})
}

func (m *clusterMod) setupSettingsNT(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fp, "setupSettingsNT", 115, 11, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Emit(115, 11, m.p.cluster, "cluster.emit", x.Str("setup"), c.Argument(0))
	})
}

// createWorkerProcess is createWorkerProcess(id, env): the worker's process, forked with the
// settings.
func (m *clusterMod) createWorkerProcess(id float64, env js.Value) (js.Value, error) {
	p := m.p
	return m.l.In(m.fp, "createWorkerProcess", 119, 34, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		workerEnv := x.Object()
		copyInto(x, 119, 34, workerEnv, x.Get(119, 34, m.process, "env"))
		copyInto(x, 119, 42, workerEnv, env)
		define(x, workerEnv, "NODE_UNIQUE_ID", x.ToStr(119, 63, x.Number(id)))
		settings := func(line, col int) js.Value { return x.Get(line, col, p.cluster, "settings") }
		execArgv := x.Array(spread(x, 120, 41, x.Get(120, 41, settings(120, 32), "execArgv"), "cluster.settings.execArgv")...)
		if x.Get(122, 24, settings(122, 15), "inspectPort").IsNull() {
			x.Do(123, 11, func() (js.Value, error) {
				return js.Value{}, nerrors.ThrowNew(m.r, "", "ERR_SOCKET_BAD_PORT", "Port", m.null(), true)
			})
			return js.Value{}
		}
		if x.Call(125, 7, p.isUsingInspector, js.Value{}, "isUsingInspector", x.Get(125, 41, settings(125, 32), "execArgv")).ToBoolean() {
			port := x.Call(126, 52, p.getInspectPort, js.Value{}, "getInspectPort", x.Get(126, 84, settings(126, 75), "inspectPort"))
			x.Prim(126, 5, m.arrayPush, execArgv, x.Add(126, 52, x.Str("--inspect-port="), x.ToStr(126, 52, port)))
		}
		exec := x.Get(129, 32, settings(129, 23), "exec")
		args := x.Get(129, 55, settings(129, 46), "args")
		opts := x.Object("cwd", x.Get(130, 27, settings(130, 18), "cwd"), "env", workerEnv,
			"serialization", x.Get(132, 37, settings(132, 28), "serialization"),
			"silent", x.Get(133, 30, settings(133, 21), "silent"),
			"windowsHide", x.Get(134, 35, settings(134, 26), "windowsHide"), "execArgv", execArgv,
			"stdio", x.Get(136, 29, settings(136, 20), "stdio"),
			"gid", x.Get(137, 27, settings(137, 18), "gid"), "uid", x.Get(138, 27, settings(138, 18), "uid"))
		return x.Call(129, 10, p.fork, js.Value{}, "fork", exec, args, opts)
	})
}

// removeWorker is removeWorker(worker): the worker leaves cluster.workers; the last one out
// disconnects the cluster.
func (m *clusterMod) removeWorker(worker js.Value) (js.Value, error) {
	p := m.p
	return m.l.In(m.fp, "removeWorker", 143, 3, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		x.Call(143, 3, m.assert, js.Value{}, "assert", worker)
		workers := x.Get(144, 18, p.cluster, "workers")
		del(x, 144, 33, workers, x.Get(144, 33, worker, "id"))
		keys := x.Prim(146, 7, m.objectKeys, x.Get(146, 26, p.cluster, "workers"))
		if goutil.IsNumber(x.Get(146, 35, keys, "length"), 0) {
			size, err := p.handles.Size()
			x.Fail(err)
			x.Call(147, 5, m.assert, js.Value{}, "assert", x.Bool(size == 0), x.Str("Resource leak detected."))
			x.Emit(148, 14, p.intercom, "intercom.emit", x.Str("disconnect"))
		}
		return js.Value{}
	})
}

// removeHandlesForWorker is removeHandlesForWorker(worker): the worker leaves each handle, and a
// handle it was the last of goes.
func (m *clusterMod) removeHandlesForWorker(worker js.Value) (js.Value, error) {
	p := m.p
	return m.l.In(m.fp, "removeHandlesForWorker", 153, 3, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		x.Call(153, 3, m.assert, js.Value{}, "assert", worker)
		x.Do(155, 39, func() (js.Value, error) {
			return js.Value{}, m.r.ForOf(p.handles, func(entry js.Value) error {
				key, err := entry.GetIndex(0)
				if err != nil {
					return err
				}
				handle, err := entry.GetIndex(1)
				if err != nil {
					return err
				}
				if x.Invoke(156, 16, handle, "remove", "handle.remove", worker).ToBoolean() {
					if _, err := p.handles.MapDelete(key); err != nil {
						return err
					}
				}
				return x.Err
			})
		})
		return js.Value{}
	})
}

func (m *clusterMod) forkJS(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fp, "cluster.fork", 162, 11, c.This, m.p.forkFn, func(x *goutil.Run) js.Value {
		return m.fork(x, c.Argument(0))
	})
}

var workerLit = goutil.NewLiteral("worker")

// fork is cluster.fork(env): a worker, its process forked, listened to and in cluster.workers.
func (m *clusterMod) fork(x *goutil.Run, env js.Value) js.Value {
	p := m.p
	x.Invoke(162, 11, p.cluster, "setupPrimary", "cluster.setupPrimary")
	if x.Err != nil {
		return js.Value{}
	}
	p.ids++
	id := p.ids
	proc := x.Do(164, 25, func() (js.Value, error) { return m.createWorkerProcess(id, env) })
	worker := x.Construct(165, 18, m.worker, x.Object("id", x.Number(id), "process", proc))
	x.Invoke(170, 10, worker, "on", "worker.on", x.Str("message"), x.Closure(&p.messageT, "", 2, m.forwardMessage, js.Value{}, true))
	scope := x.New(workerLit, worker)
	proc = x.Get(174, 10, worker, "process")
	x.Invoke(174, 18, proc, "once", "worker.process.once", x.Str("exit"), x.Closure(&p.exitT, "", 2, m.workerExited, scope, false))
	proc = x.Get(191, 10, worker, "process")
	x.Invoke(191, 18, proc, "once", "worker.process.once", x.Str("disconnect"), x.Closure(&p.disconnectT, "", 0, m.workerDisconnected, scope, false))
	proc = x.Get(213, 10, worker, "process")
	on := x.Get(213, 18, proc, "on")
	if x.Err != nil {
		return js.Value{}
	}
	listener, err := m.internal(worker, p.onmessage)
	x.Fail(err)
	x.CallFn(213, 18, on, proc, "worker.process.on", x.Str("internalMessage"), listener)
	x.Invoke(214, 11, m.process, "nextTick", "process.nextTick", p.emitForkNT, worker)
	workers := x.Get(215, 11, p.cluster, "workers")
	x.SetK(215, 30, workers, x.Get(215, 26, worker, "id"), worker)
	return worker
}

// forwardMessage is fork's listener of the worker's message, which cluster emits too.
func (m *clusterMod) forwardMessage(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fp, "", 171, 13, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Emit(171, 13, m.p.cluster, "cluster.emit", x.Str("message"), c.This, c.Argument(0), c.Argument(1))
	})
}

// workerExited is fork's listener of the process' exit: a disconnected worker leaves the cluster,
// and the worker and cluster emit exit.
func (m *clusterMod) workerExited(c js.FunctionCall) (js.Value, error) {
	p := m.p
	return m.l.In(m.fp, "", 180, 17, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		worker, exitCode, signalCode := m.l.Var(c.Data, "worker"), c.Argument(0), c.Argument(1)
		if !x.Invoke(180, 17, worker, "isConnected", "worker.isConnected").ToBoolean() {
			x.Do(181, 7, func() (js.Value, error) { return m.removeHandlesForWorker(worker) })
			x.Do(182, 7, func() (js.Value, error) { return m.removeWorker(worker) })
		}
		x.Set(185, 34, worker, "exitedAfterDisconnect", x.Bool(x.Get(185, 45, worker, "exitedAfterDisconnect").ToBoolean()))
		x.Set(186, 18, worker, "state", x.Str("dead"))
		x.Emit(187, 12, worker, "worker.emit", x.Str("exit"), exitCode, signalCode)
		x.Emit(188, 13, p.cluster, "cluster.emit", x.Str("exit"), worker, exitCode, signalCode)
		return js.Value{}
	})
}

// workerDisconnected is fork's listener of the process' disconnect: the worker's handles go, the
// worker leaves the cluster once its process is dead, and the worker and cluster emit disconnect.
func (m *clusterMod) workerDisconnected(c js.FunctionCall) (js.Value, error) {
	p := m.p
	return m.l.In(m.fp, "", 197, 5, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		worker := m.l.Var(c.Data, "worker")
		x.Do(197, 5, func() (js.Value, error) { return m.removeHandlesForWorker(worker) })
		if x.Invoke(204, 16, worker, "isDead", "worker.isDead").ToBoolean() {
			x.Do(205, 7, func() (js.Value, error) { return m.removeWorker(worker) })
		}
		x.Set(207, 34, worker, "exitedAfterDisconnect", x.Bool(x.Get(207, 45, worker, "exitedAfterDisconnect").ToBoolean()))
		x.Set(208, 18, worker, "state", x.Str("disconnected"))
		x.Emit(209, 12, worker, "worker.emit", x.Str("disconnect"))
		x.Emit(210, 13, p.cluster, "cluster.emit", x.Str("disconnect"), worker)
		return js.Value{}
	})
}

func (m *clusterMod) emitForkNT(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fp, "emitForkNT", 220, 11, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Emit(220, 11, m.p.cluster, "cluster.emit", x.Str("fork"), c.Argument(0))
	})
}

// clusterDisconnect is cluster.disconnect(cb): each connected worker disconnects; cb runs once the
// last is gone.
func (m *clusterMod) clusterDisconnect(c js.FunctionCall) (js.Value, error) {
	p := m.p
	return m.l.In(m.fp, "cluster.disconnect", 224, 19, c.This, p.disconnectFn, func(x *goutil.Run) js.Value {
		workers := x.Prim(224, 19, m.objectValues, x.Get(224, 40, p.cluster, "workers"))
		list, err := elements(workers)
		x.Fail(err)
		if x.Err != nil {
			return js.Value{}
		}
		if len(list) == 0 {
			x.Invoke(227, 13, m.process, "nextTick", "process.nextTick", x.Closure(&p.emptyT, "", 0, m.emitIntercomDisconnect, js.Value{}, false))
		} else {
			x.Each(229, 26, list, func(worker js.Value) bool {
				if x.Invoke(230, 18, worker, "isConnected", "worker.isConnected").ToBoolean() {
					x.Invoke(231, 16, worker, "disconnect", "worker.disconnect")
				}
				return true
			})
		}
		if cb := c.Argument(0); cb.IsFunction() {
			x.Invoke(237, 14, p.intercom, "once", "intercom.once", x.Str("disconnect"), cb)
		}
		return js.Value{}
	})
}

func (m *clusterMod) emitIntercomDisconnect(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fp, "", 227, 37, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Emit(227, 37, m.p.intercom, "intercom.emit", x.Str("disconnect"))
	})
}

// primaryOnMessage is onmessage(message, handle), with this the worker: message.act's function of
// methodMessageMapping runs.
func (m *clusterMod) primaryOnMessage(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fp, "onmessage", 251, 34, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		worker, message := c.This, c.Argument(0)
		fn := x.GetK(251, 34, m.p.mapping, x.Get(251, 43, message, "act"))
		if fn.IsFunction() {
			x.CallFn(254, 5, fn, js.Value{}, "fn", worker, message)
		}
		return js.Value{}
	})
}

func (m *clusterMod) primaryOnline(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fp, "online", 258, 16, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		worker := c.Argument(0)
		x.Set(258, 16, worker, "state", x.Str("online"))
		x.Emit(259, 10, worker, "worker.emit", x.Str("online"))
		x.Emit(260, 11, m.p.cluster, "cluster.emit", x.Str("online"), worker)
		return js.Value{}
	})
}

func (m *clusterMod) primaryExitedAfterDisconnect(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fp, "exitedAfterDisconnect", 264, 32, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		worker := c.Argument(0)
		x.Set(264, 32, worker, "exitedAfterDisconnect", x.Bool(true))
		ack := x.Object("ack", x.Get(265, 31, c.Argument(1), "seq"))
		x.Do(265, 3, func() (js.Value, error) { return m.primarySend(worker, ack, js.Value{}, js.Value{}) })
		return js.Value{}
	})
}

var queryServerLit = goutil.NewLiteral("worker", "message", "key")

// queryServer is queryServer(worker, message): the handle of the address the worker's server
// listens on, made by the first to ask, adds the worker, which hears back with it.
func (m *clusterMod) queryServer(c js.FunctionCall) (js.Value, error) {
	p := m.p
	return m.l.In(m.fp, "queryServer", 270, 14, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		worker, message := c.Argument(0), c.Argument(1)
		if x.Get(270, 14, worker, "exitedAfterDisconnect").ToBoolean() {
			return js.Value{}
		}
		part := func(line, col int, key string, sep bool) js.Value {
			s := x.ToStr(line, col, x.Get(line, col, message, key))
			if sep {
				s = x.Add(line, col, s, x.Str(":"))
			}
			return s
		}
		key := part(273, 26, "address", true)
		key = x.Add(273, 26, key, part(273, 45, "port", true))
		key = x.Add(273, 26, key, part(273, 61, "addressType", true))
		tail := part(274, 26, "fd", true)
		tail = x.Add(274, 26, tail, part(274, 40, "index", false))
		key = x.Add(274, 15, key, tail)
		if x.Err != nil {
			return js.Value{}
		}
		handle, err := p.handles.MapGet(key)
		if err != nil {
			x.Fail(err)
			return js.Value{}
		}
		if handle.IsUndefined() {
			address := x.Get(278, 27, message, "address")
			if x.Lt(281, 22, x.Get(281, 17, message, "port"), x.Number(0)) && address.IsString() &&
				!goutil.Is(x.Get(282, 17, m.process, "platform"), "win32") {
				relative := x.Get(284, 22, p.path, "relative")
				cwd := x.Invoke(284, 39, m.process, "cwd", "process.cwd")
				address = x.CallFn(284, 22, relative, p.path, "path.relative", cwd, address)
				own := x.Get(286, 27, x.Get(286, 19, message, "address"), "length")
				if x.Lt(286, 34, own, x.Get(286, 44, address, "length")) {
					address = x.Get(287, 27, message, "address")
				}
			}
			if !goutil.IsNumber(p.policy, schedRR) || goutil.Is(x.Get(294, 17, message, "addressType"), "udp4") ||
				goutil.Is(x.Get(295, 17, message, "addressType"), "udp6") {
				handle = x.Construct(296, 16, m.sharedHandle, key, address, message)
			} else {
				handle = x.Construct(298, 16, m.rrHandle, key, address, message)
			}
			if x.Err != nil {
				return js.Value{}
			}
			x.Fail(p.handles.MapSet(key, handle))
		}
		if !x.Get(304, 3, handle, "data").ToBoolean() {
			x.Set(304, 15, handle, "data", x.Get(304, 27, message, "data"))
		}
		add := x.Get(307, 10, handle, "add")
		x.CallFn(307, 10, add, handle, "handle.add", worker, x.Closure(&p.addT, "", 3, m.queryServerReply, x.New(queryServerLit, worker, message, key), false))
		return js.Value{}
	})
}

// queryServerReply is queryServer's callback of the handle's add: the worker hears back, with the
// handle's data and errno, which also drops the handle so another worker can retry.
func (m *clusterMod) queryServerReply(c js.FunctionCall) (js.Value, error) {
	p := m.p
	return m.l.In(m.fp, "", 308, 13, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		worker, message, key := m.l.Var(c.Data, "worker"), m.l.Var(c.Data, "message"), m.l.Var(c.Data, "key")
		errno, reply, handle := c.Argument(0), c.Argument(1), c.Argument(2)
		h, err := p.handles.MapGet(key)
		if err != nil {
			x.Fail(err)
			return js.Value{}
		}
		data := x.Do(308, 13, func() (js.Value, error) { return goutil.Destructure(m.r, h, "data", "handles.get(...)") })
		if x.Err != nil {
			return js.Value{}
		}
		if errno.ToBoolean() {
			_, err := p.handles.MapDelete(key)
			x.Fail(err)
		}
		msg := x.Object("errno", errno, "key", key, "ack", x.Get(316, 20, message, "seq"), "data", data)
		copyInto(x, 318, 10, msg, reply)
		x.Do(313, 5, func() (js.Value, error) { return m.primarySend(worker, msg, handle, js.Value{}) })
		return js.Value{}
	})
}

func (m *clusterMod) primaryListening(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fp, "listening", 325, 26, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		worker, message := c.Argument(0), c.Argument(1)
		info := x.Object("addressType", x.Get(325, 26, message, "addressType"), "address", x.Get(326, 22, message, "address"),
			"port", x.Get(327, 19, message, "port"), "fd", x.Get(328, 17, message, "fd"))
		x.Set(331, 16, worker, "state", x.Str("listening"))
		x.Emit(332, 10, worker, "worker.emit", x.Str("listening"), info)
		x.Emit(333, 11, m.p.cluster, "cluster.emit", x.Str("listening"), worker, info)
		return js.Value{}
	})
}

// primaryClose is close(worker, message): the worker's server closed, so it leaves the handle.
func (m *clusterMod) primaryClose(c js.FunctionCall) (js.Value, error) {
	p := m.p
	return m.l.In(m.fp, "close", 339, 23, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		worker := c.Argument(0)
		key := x.Get(339, 23, c.Argument(1), "key")
		if x.Err != nil {
			return js.Value{}
		}
		handle, err := p.handles.MapGet(key)
		x.Fail(err)
		if handle.ToBoolean() && x.Invoke(342, 24, handle, "remove", "handle.remove", worker).ToBoolean() {
			_, err := p.handles.MapDelete(key)
			x.Fail(err)
		}
		return js.Value{}
	})
}

// primarySend is send(worker, message, handle, cb), sendHelper to the worker's process.
func (m *clusterMod) primarySend(worker, message, handle, cb js.Value) (js.Value, error) {
	return m.l.In(m.fp, "send", 347, 28, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		proc := x.Get(347, 28, worker, "process")
		return x.Do(347, 10, func() (js.Value, error) { return m.sendHelper(proc, message, handle, cb) })
	})
}

func (m *clusterMod) primaryWorkerDisconnect(c js.FunctionCall) (js.Value, error) {
	return m.workerMethod(m.fp, "disconnect", 352, 30, c, m.workerMethods["disconnect"], func(x *goutil.Run) js.Value {
		this := c.This
		x.Set(352, 30, this, "exitedAfterDisconnect", x.Bool(true))
		act := x.Object("act", x.Str("disconnect"))
		x.Do(353, 3, func() (js.Value, error) { return m.primarySend(this, act, js.Value{}, js.Value{}) })
		x.Do(354, 3, func() (js.Value, error) { return m.removeHandlesForWorker(this) })
		x.Do(355, 3, func() (js.Value, error) { return m.removeWorker(this) })
		return this
	})
}

func (m *clusterMod) primaryWorkerDestroy(c js.FunctionCall) (js.Value, error) {
	return m.workerMethod(m.fp, "destroy", 361, 16, c, m.workerMethods["destroy"], func(x *goutil.Run) js.Value {
		signal := c.Argument(0)
		if !signal.ToBoolean() {
			signal = x.Str("SIGTERM")
		}
		x.Invoke(361, 16, x.Get(361, 8, c.This, "process"), "kill", "this.process.kill", signal)
		return js.Value{}
	})
}
