package net

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/events"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

// node 23.11.1's lib/cluster.js and lib/internal/cluster/*.js in Go: utils' messages to and from the
// other side (here), the Worker both sides share (here), the primary's handles
// (clusterhandles.go), the primary (clusterprimary.go) and a worker's side (clusterchild.go). Each
// function runs in node's frame (goutil.Run), moved to each operation that can throw or run
// JavaScript, and reads, calls and stores what node's code does, in its order. The maps node keeps
// in SafeMaps are SafeMaps here too, private ones read with the Map operations, which run no JS.

const (
	clusterScript        = "node:cluster"
	clusterUtilsScript   = "node:internal/cluster/utils"
	clusterWorkerScript  = "node:internal/cluster/worker"
	clusterPrimaryScript = "node:internal/cluster/primary"
	clusterChildScript   = "node:internal/cluster/child"
	sharedHandleScript   = "node:internal/cluster/shared_handle"
	rrHandleScript       = "node:internal/cluster/round_robin_handle"
)

func init() {
	builtin.RegisterInternal("internal/cluster/utils", loadClusterUtils)
	builtin.RegisterInternal("internal/cluster/worker", loadClusterWorker)
	builtin.RegisterInternal("internal/cluster/shared_handle", loadSharedHandle)
	builtin.RegisterInternal("internal/cluster/round_robin_handle", loadRRHandle)
	builtin.RegisterInternal("internal/cluster/primary", loadClusterPrimary)
	builtin.RegisterInternal("internal/cluster/child", loadClusterChild)
	builtin.RegisterInternal("cluster", loadCluster)
}

type clusterKey struct{}

// clusterMod is what the cluster modules share in a Runtime; each module's loader fills its part.
type clusterMod struct {
	r                            *js.Runtime
	l                            *goutil.Lib
	fu, fw, fp, fc, fsh, frr, fm *goutil.Frames

	process, reflectApply, safeMap, safeSet, objectValues, objectKeys, objectAssign js.Value
	arraySlice, arraySome, arrayPush, arrayJoin, arrayIsArray, startsWith, hasOwn   js.Value
	eventEmitter, kEmptyObject, assert                                              js.Value

	// utils'
	callbacks           js.Value // seq to the callback of the message sent with it
	seq                 float64
	sendHelperFn, intFn js.Value
	onInternalT         *js.FunctionTemplate

	// worker's
	worker, workerProto      js.Value
	workerMethods            map[string]js.Value
	emitErrorT, emitMessageT *js.FunctionTemplate

	// shared_handle's and round_robin_handle's
	sharedHandle, rrHandle                   js.Value
	shMethods, rrMethods                     map[string]js.Value
	netModule, internalDgram, tcpConstants   js.Value
	boolean, llInit, llPeek, llRemove        js.Value
	llAppend, llIsEmpty                      js.Value
	rrListeningT, rrConnT, rrDoneT, rrErrorT *js.FunctionTemplate
	rrReplyT                                 *js.FunctionTemplate

	p *clusterPrimary
	c *clusterChild
}

func clusterOf(r *js.Runtime) (*clusterMod, error) {
	if m, ok := r.Data(clusterKey{}).(*clusterMod); ok {
		return m, nil
	}
	m := &clusterMod{r: r, l: goutil.NewLib(r), fu: goutil.NewFrames(r, clusterUtilsScript),
		fw: goutil.NewFrames(r, clusterWorkerScript), fp: goutil.NewFrames(r, clusterPrimaryScript),
		fc: goutil.NewFrames(r, clusterChildScript), fsh: goutil.NewFrames(r, sharedHandleScript),
		frr: goutil.NewFrames(r, rrHandleScript), fm: goutil.NewFrames(r, clusterScript)}
	m.l.Body = func(fn js.Value) js.Func {
		if b, ok := events.Method(r, fn); ok {
			return b
		}
		return nil
	}
	p, err := builtin.Primordials(r)
	if err != nil {
		return nil, err
	}
	for _, e := range []struct {
		dst  *js.Value
		name string
	}{
		{&m.reflectApply, "ReflectApply"}, {&m.safeMap, "SafeMap"}, {&m.safeSet, "SafeSet"},
		{&m.objectValues, "ObjectValues"}, {&m.objectKeys, "ObjectKeys"}, {&m.objectAssign, "ObjectAssign"},
		{&m.arraySlice, "ArrayPrototypeSlice"}, {&m.arraySome, "ArrayPrototypeSome"},
		{&m.arrayPush, "ArrayPrototypePush"}, {&m.arrayJoin, "ArrayPrototypeJoin"},
		{&m.arrayIsArray, "ArrayIsArray"}, {&m.startsWith, "StringPrototypeStartsWith"},
		{&m.hasOwn, "ObjectPrototypeHasOwnProperty"},
	} {
		v, err := p.Get(e.name)
		if err := keepValue(e.dst, v, err); err != nil {
			return nil, err
		}
	}
	process, err := require.Require(r, "process")
	if err := keepValue(&m.process, process, err); err != nil {
		return nil, err
	}
	r.SetData(clusterKey{}, m)
	return m, nil
}

// newSafe is `new SafeMap()` or `new SafeSet()`.
func (m *clusterMod) newSafe(ctor js.Value) (js.Value, error) { return m.r.Construct(ctor, ctor) }

// function makes the function expression or declaration name (an assignment's is ""), of length
// length, running body, which a Go call of it runs with no call.
func (m *clusterMod) function(name string, length int, body js.Func) (js.Value, error) {
	fn, err := m.l.Function(name, length, body)
	if err != nil {
		return js.Value{}, err
	}
	fn = fn.Keep()
	return fn, goutil.AddBody(m.r, fn, body)
}

// methods defines the methods node assigns to proto, as `proto.name = function() {...}`, in their
// order, and adds them to into.
func (m *clusterMod) methods(proto js.Value, into map[string]js.Value, ms []goutil.Method) error {
	for _, d := range ms {
		fn, err := m.function("", d.Length, d.Fn)
		if err != nil {
			return err
		}
		into[d.Key.(string)] = fn
		if err := m.l.Define(proto, d.Key.(string), fn); err != nil {
			return err
		}
	}
	return nil
}

// elements are the elements of arr, an array node's code made.
func elements(arr js.Value) ([]js.Value, error) {
	n, err := arr.Length()
	if err != nil {
		return nil, err
	}
	return items(arr, int(n))
}

// spread is [...v] at line:col, v the expression name: what v's iterator yields.
func spread(x *goutil.Run, line, col int, v js.Value, name string) []js.Value {
	var out []js.Value
	x.Do(line, col, func() (js.Value, error) {
		return js.Value{}, x.L.R.ForOfNamed(v, name, func(e js.Value) error {
			out = append(out, e)
			return nil
		})
	})
	return out
}

// copyInto is `...src` in the object literal o, at line:col (src's).
func copyInto(x *goutil.Run, line, col int, o, src js.Value) {
	x.Do(line, col, func() (js.Value, error) { return js.Value{}, o.CopyDataProperties(src) })
}

// define is the property key: v of the object literal o.
func define(x *goutil.Run, o js.Value, key string, v js.Value) {
	if x.Err == nil {
		x.Fail(x.L.Define(o, key, v))
	}
}

// del is the strict delete o[key] at line:col.
func del(x *goutil.Run, line, col int, o, key js.Value) {
	x.Do(line, col, func() (js.Value, error) {
		if o.IsNullish() {
			return js.Value{}, x.L.R.ThrowTypeError("Cannot convert undefined or null to object")
		}
		return js.Value{}, o.DeleteKey(key)
	})
}

// int32Of is v | 0 at line:col.
func int32Of(x *goutil.Run, line, col int, v js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return goutil.BitOr(x.L.R, v, x.Number(0)) })
}

// loadCluster is lib/cluster.js: a worker's module when NODE_UNIQUE_ID is in the environment, else
// the primary's.
func loadCluster(r *js.Runtime, module js.Value) error {
	m, err := clusterOf(r)
	if err != nil {
		return err
	}
	exports, err := m.l.In(m.fm, "", 28, 24, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		env := x.Get(28, 45, m.process, "env")
		id := "internal/cluster/primary"
		if x.Prim(28, 24, m.hasOwn, env, x.Str("NODE_UNIQUE_ID")).ToBoolean() {
			id = "internal/cluster/child"
		}
		return x.Do(29, 18, func() (js.Value, error) { return builtin.Require(r, id) })
	})
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// loadClusterUtils is internal/cluster/utils: sendHelper and internal.
func loadClusterUtils(r *js.Runtime, module js.Value) error {
	m, err := clusterOf(r)
	if err != nil {
		return err
	}
	callbacks, err := m.newSafe(m.safeMap)
	if err := keepValue(&m.callbacks, callbacks, err); err != nil {
		return err
	}
	if m.sendHelperFn, err = declare(r, "sendHelper", 4, func(c js.FunctionCall) (js.Value, error) {
		return m.sendHelper(c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3))
	}); err != nil {
		return err
	}
	if m.intFn, err = declare(r, "internal", 2, func(c js.FunctionCall) (js.Value, error) {
		return m.internal(c.Argument(0), c.Argument(1))
	}); err != nil {
		return err
	}
	exports, err := m.l.Scope("sendHelper", m.sendHelperFn, "internal", m.intFn)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// sendHelper is sendHelper(proc, message, handle, cb): message, marked internal and numbered, sent
// to proc's other side; cb runs on the reply that acknowledges it.
func (m *clusterMod) sendHelper(proc, message, handle, cb js.Value) (js.Value, error) {
	return m.l.In(m.fu, "sendHelper", 17, 13, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		if !x.Get(17, 13, proc, "connected").ToBoolean() {
			return x.Bool(false)
		}
		msg := x.Object("cmd", x.Str("NODE_CLUSTER"))
		copyInto(x, 22, 39, msg, message)
		seq := x.Number(m.seq)
		define(x, msg, "seq", seq)
		if x.Err != nil {
			return js.Value{}
		}
		if cb.IsFunction() {
			x.Fail(m.callbacks.MapSet(seq, cb))
		}
		m.seq++
		return x.Invoke(28, 15, proc, "send", "proc.send", msg, handle)
	})
}

var onInternalLit = goutil.NewLiteral("worker", "cb")

// internal is internal(worker, cb): the internalMessage listener that hands cb a cluster message,
// or an acknowledgement to the callback of the message it acknowledges, with this worker.
func (m *clusterMod) internal(worker, cb js.Value) (js.Value, error) {
	scope, err := m.l.New(onInternalLit, worker, cb)
	if err != nil {
		return js.Value{}, err
	}
	return m.l.Closure(&m.onInternalT, "onInternalMessage", 2, m.onInternalMessage, scope, true)
}

func (m *clusterMod) onInternalMessage(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fu, "onInternalMessage", 35, 17, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		message := c.Argument(0)
		if !goutil.Is(x.Get(35, 17, message, "cmd"), "NODE_CLUSTER") {
			return js.Value{}
		}
		fn := m.l.Var(c.Data, "cb")
		if !x.Get(40, 17, message, "ack").IsUndefined() {
			ack := x.Get(41, 46, message, "ack")
			if x.Err != nil {
				return js.Value{}
			}
			callback, err := m.callbacks.MapGet(ack)
			if err != nil {
				x.Fail(err)
				return js.Value{}
			}
			if !callback.IsUndefined() {
				fn = callback
				ack = x.Get(45, 34, message, "ack")
				if x.Err == nil {
					_, err := m.callbacks.MapDelete(ack)
					x.Fail(err)
				}
			}
		}
		x.Prim(49, 5, m.reflectApply, fn, m.l.Var(c.Data, "worker"), x.Array(c.Arguments...))
		return js.Value{}
	})
}

// loadClusterWorker is internal/cluster/worker: Worker, an EventEmitter, and the methods both sides
// give it.
func loadClusterWorker(r *js.Runtime, module js.Value) error {
	m, err := clusterOf(r)
	if err != nil {
		return err
	}
	if err := builtin.Take(r, m.l, builtin.Imp("events", &m.eventEmitter), builtin.Imp("internal/util", &m.kEmptyObject, "kEmptyObject")); err != nil {
		return err
	}
	worker, err := declare(r, "Worker", 1, m.workerFn)
	if err != nil {
		return err
	}
	m.worker = worker
	proto, err := worker.Get("prototype")
	if err := keepValue(&m.workerProto, proto, err); err != nil {
		return err
	}
	eeProto, err := m.eventEmitter.Get("prototype")
	if err != nil {
		return err
	}
	if err := m.workerProto.SetPrototype(eeProto); err != nil {
		return err
	}
	if err := worker.SetPrototype(m.eventEmitter); err != nil {
		return err
	}
	m.workerMethods = map[string]js.Value{}
	if err := m.methods(m.workerProto, m.workerMethods, []goutil.Method{
		goutil.NewMethod("kill", "", 0, m.workerKill), goutil.NewMethod("send", "", 0, m.workerSend),
		goutil.NewMethod("isDead", "", 0, m.workerIsDead), goutil.NewMethod("isConnected", "", 0, m.workerIsConnected),
	}); err != nil {
		return err
	}
	return module.Set("exports", worker)
}

// workerFn is function Worker(options), which new or a plain call runs.
func (m *clusterMod) workerFn(c js.FunctionCall) (js.Value, error) {
	ctor := !c.NewTarget.IsUndefined()
	x := &goutil.Run{L: m.l, F: m.fw, Name: "Worker", Ctor: ctor}
	var out js.Value
	body := func() error {
		out = m.workerBody(x, c.This, c.Argument(0))
		return x.Err
	}
	if ctor {
		err := m.fw.Construct("Worker", 16, 14, c.This, body)
		return out, err
	}
	return out, m.fw.Method("Worker", 16, 14, c.This, m.worker, body)
}

func (m *clusterMod) workerBody(x *goutil.Run, this, options js.Value) js.Value {
	if !x.InstanceOf(16, 14, this, m.worker) {
		return x.Construct(17, 12, m.worker, options)
	}
	x.Prim(19, 3, m.reflectApply, m.eventEmitter, this, x.Array())
	if options.IsNull() || options.TypeOf() != "object" {
		options = m.kEmptyObject
	}
	x.Set(24, 30, this, "exitedAfterDisconnect", js.Value{})
	state := x.Get(26, 24, options, "state")
	if !state.ToBoolean() {
		state = x.Str("none")
	}
	x.Set(26, 14, this, "state", state)
	x.Set(27, 11, this, "id", int32Of(x, 27, 24, x.Get(27, 21, options, "id")))
	if x.Get(29, 15, options, "process").ToBoolean() {
		x.Set(30, 18, this, "process", x.Get(30, 28, options, "process"))
		scope := x.Object("self", this)
		proc := x.Get(31, 10, this, "process")
		x.Invoke(31, 18, proc, "on", "this.process.on", x.Str("error"), x.Closure(&m.emitErrorT, "", 2, m.workerEmitError, scope, false))
		proc = x.Get(34, 10, this, "process")
		x.Invoke(34, 18, proc, "on", "this.process.on", x.Str("message"), x.Closure(&m.emitMessageT, "", 2, m.workerEmitMessage, scope, false))
	}
	return js.Value{}
}

// workerEmitError and workerEmitMessage are Worker's listeners of its process' error and message,
// which emit them on the worker.
func (m *clusterMod) workerEmitError(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fw, "", 32, 12, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Emit(32, 12, m.l.Var(c.Data, "self"), "this.emit", x.Str("error"), c.Argument(0), c.Argument(1))
	})
}

func (m *clusterMod) workerEmitMessage(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.fw, "", 35, 12, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Emit(35, 12, m.l.Var(c.Data, "self"), "this.emit", x.Str("message"), c.Argument(0), c.Argument(1))
	})
}

// workerMethod runs body as Worker.prototype's method name called on c.This, at line:col.
func (m *clusterMod) workerMethod(f *goutil.Frames, name string, line, col int, c js.FunctionCall, fn js.Value, body func(x *goutil.Run) js.Value) (js.Value, error) {
	return m.l.In(f, "Worker."+name, line, col, c.This, fn, body)
}

func (m *clusterMod) workerKill(c js.FunctionCall) (js.Value, error) {
	return m.workerMethod(m.fw, "kill", 44, 3, c, m.workerMethods["kill"], func(x *goutil.Run) js.Value {
		destroy := x.Get(44, 21, c.This, "destroy")
		x.Prim(44, 3, m.reflectApply, destroy, c.This, x.Array(c.Arguments...))
		return js.Value{}
	})
}

func (m *clusterMod) workerSend(c js.FunctionCall) (js.Value, error) {
	return m.workerMethod(m.fw, "send", 48, 10, c, m.workerMethods["send"], func(x *goutil.Run) js.Value {
		send := x.Get(48, 36, x.Get(48, 28, c.This, "process"), "send")
		proc := x.Get(48, 47, c.This, "process")
		return x.Prim(48, 10, m.reflectApply, send, proc, x.Array(c.Arguments...))
	})
}

func (m *clusterMod) workerIsDead(c js.FunctionCall) (js.Value, error) {
	return m.workerMethod(m.fw, "isDead", 52, 23, c, m.workerMethods["isDead"], func(x *goutil.Run) js.Value {
		if !x.Get(52, 23, x.Get(52, 15, c.This, "process"), "exitCode").IsNullish() {
			return x.Bool(true)
		}
		return x.Bool(!x.Get(52, 56, x.Get(52, 48, c.This, "process"), "signalCode").IsNullish())
	})
}

func (m *clusterMod) workerIsConnected(c js.FunctionCall) (js.Value, error) {
	return m.workerMethod(m.fw, "isConnected", 56, 23, c, m.workerMethods["isConnected"], func(x *goutil.Run) js.Value {
		return x.Get(56, 23, x.Get(56, 15, c.This, "process"), "connected")
	})
}

// numberOf is v, a Number node's code keeps in a variable.
func numberOf(v js.Value) float64 {
	f, _ := v.ToNumber()
	return f
}

// null is null.
func (m *clusterMod) null() js.Value {
	v, _ := m.r.ToValue(nil)
	return v
}
