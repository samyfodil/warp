package worker

import (
	"math"
	"strconv"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// node 23.11.1's lib/internal/worker.js and lib/worker_threads.js in Go: the Worker class over the
// binding's Worker (its options, its ports, its stdio, the events its thread's messages raise, its
// exit), InternalWorker, the environment data, process.chdir's counter of the working directory's
// changes, and worker_threads' exports. Its functions run in node's frames.

func init() {
	builtin.RegisterInternal("internal/worker", loadLib)
	builtin.RegisterInternal("worker_threads", loadThreads)
	builtin.CoreModule("worker_threads", "worker_threads")
	builtin.ThreadID = func(r *js.Runtime) uint64 {
		if t, ok := r.Data(infoKey{}).(*thread); ok {
			return uint64(t.id)
		}
		return 0
	}
}

// lib is internal/worker in a Runtime.
type lib struct {
	r     *js.Runtime
	l     *goutil.Lib
	f     *goutil.Frames
	debug *builtin.Debug
	tid   string // the thread's id, as debug's messages begin

	kHandle, kPublicPort, kDispose, kOnExit, kOnMessage, kOnCouldNotSerializeErr        js.Value
	kOnErrorMessage, kParentSideStdio, kLoopStartTime, kIsInternal, kIsOnline, shareEnv js.Value

	// internal/worker/io's
	io, drainPort, receiveOnPort, channelCtor, kPort, kIncrementsPortRef, kWaitingStreams js.Value
	kStdioWantsMoreData, setupPortReferencing, readableStdio, writableStdio               js.Value

	eventEmitter, assert, path, internalELU, codes, createMainThreadPort, destroyMainThreadPort js.Value
	deserializeError, fileURLToPath, isURL, pathToFileURL, kEmptyObject, validateArray          js.Value
	validateString, throwIfBuildingSnapshot, workerImpl, process, channel, cwdCounter           js.Value
	environmentData, limitsArray, elu, originalChdir, worker                                    js.Value

	arrayMap, arrayForEach, objectEntries, stringTrim, jsonStringify, typedArrayFill, stringCtor js.Value
	bind, safeArrayIterator, promiseCtor, promiseResolve, atomicsAdd                             js.Value

	envT, onexitT, dataT, eventT, emitT, tickT, cbT, resolveT, snapT, doneT, assignT *js.FunctionTemplate
}

// The binding's message types (internal/worker/io's messageTypes).
const (
	upAndRunning           = "upAndRunning"
	couldNotSerializeError = "couldNotSerializeError"
	errorMessage           = "errorMessage"
	stdioPayload           = "stdioPayload"
	stdioWantsMoreData     = "stdioWantsMoreData"
	loadScriptType         = "loadScript"
)

func loadLib(r *js.Runtime, module js.Value) error {
	m := &lib{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/worker"), debug: builtin.Debuglog(r, "worker")}
	var err error
	get := func(dst *js.Value, o js.Value, name string) {
		if err == nil {
			var v js.Value
			if v, err = m.l.Get(o, name); err == nil {
				*dst = v.Keep()
			}
		}
	}
	need := func(id string) js.Value {
		if err != nil {
			return js.Value{}
		}
		var v js.Value
		v, err = builtin.Require(r, id)
		return v
	}
	prims, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	var safeMap, float64Array, uint32Array, global, sab, symbolFor js.Value
	for _, p := range []struct {
		dst  *js.Value
		name string
	}{
		{&safeMap, "SafeMap"}, {&float64Array, "Float64Array"}, {&uint32Array, "Uint32Array"}, {&global, "globalThis"},
		{&m.atomicsAdd, "AtomicsAdd"}, {&m.arrayMap, "ArrayPrototypeMap"}, {&m.arrayForEach, "ArrayPrototypeForEach"},
		{&m.objectEntries, "ObjectEntries"}, {&m.stringTrim, "StringPrototypeTrim"}, {&m.jsonStringify, "JSONStringify"},
		{&m.typedArrayFill, "TypedArrayPrototypeFill"}, {&m.stringCtor, "String"}, {&m.bind, "FunctionPrototypeBind"},
		{&m.safeArrayIterator, "SafeArrayIterator"}, {&m.promiseCtor, "Promise"}, {&m.promiseResolve, "PromiseResolve"},
		{&symbolFor, "SymbolFor"},
	} {
		get(p.dst, prims, p.name)
	}
	get(&sab, global, "SharedArrayBuffer")
	m.eventEmitter = need("events").Keep()
	m.assert = need("internal/assert").Keep()
	m.path = need("path").Keep()
	get(&m.internalELU, need("internal/perf/event_loop_utilization"), "internalEventLoopUtilization")
	get(&m.codes, need("internal/errors"), "codes")
	m.io = need("internal/worker/io").Keep()
	for _, p := range []struct {
		dst  *js.Value
		name string
	}{
		{&m.drainPort, "drainMessagePort"}, {&m.receiveOnPort, "receiveMessageOnPort"}, {&m.channelCtor, "MessageChannel"},
		{&m.kPort, "kPort"}, {&m.kIncrementsPortRef, "kIncrementsPortRef"}, {&m.kWaitingStreams, "kWaitingStreams"},
		{&m.kStdioWantsMoreData, "kStdioWantsMoreDataCallback"}, {&m.setupPortReferencing, "setupPortReferencing"},
		{&m.readableStdio, "ReadableWorkerStdio"}, {&m.writableStdio, "WritableWorkerStdio"},
	} {
		get(p.dst, m.io, p.name)
	}
	messaging := need("internal/worker/messaging")
	get(&m.createMainThreadPort, messaging, "createMainThreadPort")
	get(&m.destroyMainThreadPort, messaging, "destroyMainThreadPort")
	get(&m.deserializeError, need("internal/error_serdes"), "deserializeError")
	url := need("internal/url")
	get(&m.fileURLToPath, url, "fileURLToPath")
	get(&m.isURL, url, "isURL")
	get(&m.pathToFileURL, url, "pathToFileURL")
	get(&m.kEmptyObject, need("internal/util"), "kEmptyObject")
	validators := need("internal/validators")
	get(&m.validateArray, validators, "validateArray")
	get(&m.validateString, validators, "validateString")
	get(&m.throwIfBuildingSnapshot, need("internal/v8/startup_snapshot"), "throwIfBuildingSnapshot")
	if err != nil {
		return err
	}
	binding, err := builtin.Binding(r, "worker")
	if err != nil {
		return err
	}
	var ownsProcessState, isMainThread, isInternalThread, limitsRaw, threadID js.Value
	get(&ownsProcessState, binding, "ownsProcessState")
	get(&isMainThread, binding, "isMainThread")
	get(&isInternalThread, binding, "isInternalThread")
	get(&limitsRaw, binding, "resourceLimits")
	get(&threadID, binding, "threadId")
	get(&m.workerImpl, binding, "Worker")
	m.process = need("process").Keep()
	if err != nil {
		return err
	}
	n, _ := threadID.ToNumber()
	m.tid = strconv.FormatFloat(n, 'f', -1, 64)
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{
		{&m.kHandle, "kHandle"}, {&m.kPublicPort, "kPublicPort"}, {&m.kDispose, "kDispose"}, {&m.kOnExit, "kOnExit"},
		{&m.kOnMessage, "kOnMessage"}, {&m.kOnCouldNotSerializeErr, "kOnCouldNotSerializeErr"},
		{&m.kOnErrorMessage, "kOnErrorMessage"}, {&m.kParentSideStdio, "kParentSideStdio"},
		{&m.kLoopStartTime, "kLoopStartTime"}, {&m.kIsInternal, "kIsInternal"}, {&m.kIsOnline, "kIsOnline"},
	} {
		v, err := r.NewSymbol(s.desc)
		if err != nil {
			return err
		}
		*s.dst = v.Keep()
	}
	shareEnv, err := r.Call(symbolFor, js.Value{}, m.l.Key("nodejs.worker_threads.SHARE_ENV"))
	if err != nil {
		return err
	}
	m.shareEnv = shareEnv.Keep()
	dc, err := builtin.Require(r, "diagnostics_channel")
	if err != nil {
		return err
	}
	channel, err := m.l.Get(dc, "channel")
	if err != nil {
		return err
	}
	if m.channel, err = r.Call(channel, dc, m.l.Key("worker_threads")); err != nil {
		return err
	}
	m.channel = m.channel.Keep()
	if m.environmentData, err = r.Construct(safeMap, safeMap); err != nil {
		return err
	}
	m.environmentData = m.environmentData.Keep()

	// The main thread counts its working directory's changes in shared memory, where its workers
	// see when the directory they cached went stale.
	if isMainThread.ToBoolean() && !sab.IsUndefined() {
		buf, err := r.Construct(sab, sab, r.Number(4))
		if err != nil {
			return err
		}
		if m.cwdCounter, err = r.Construct(uint32Array, uint32Array, buf); err != nil {
			return err
		}
		m.cwdCounter = m.cwdCounter.Keep()
		if m.originalChdir, err = m.l.Get(m.process, "chdir"); err != nil {
			return err
		}
		m.originalChdir = m.originalChdir.Keep()
		chdir, err := m.l.Function("", 1, m.chdir)
		if err != nil {
			return err
		}
		if err := m.l.Set(m.process, "chdir", chdir); err != nil {
			return err
		}
	}

	method := goutil.NewMethod
	if m.worker, err = m.class("Worker", 1, m.eventEmitter, m.newWorker,
		method(m.kOnExit, "[kOnExit]", 3, m.onExit),
		method(m.kOnCouldNotSerializeErr, "[kOnCouldNotSerializeErr]", 0, m.onCouldNotSerializeErr),
		method(m.kOnErrorMessage, "[kOnErrorMessage]", 1, m.onErrorMessage),
		method(m.kOnMessage, "[kOnMessage]", 1, m.onMessage),
		method(m.kDispose, "[kDispose]", 0, m.dispose),
		method("postMessage", "postMessage", 0, m.postMessage),
		method("terminate", "terminate", 1, m.terminate),
		method("ref", "ref", 0, m.ref), method("unref", "unref", 0, m.unref),
		method("threadId", "get threadId", 0, m.threadID),
		method("stdin", "get stdin", 0, m.stdio("stdin", 431)),
		method("stdout", "get stdout", 0, m.stdio("stdout", 435)),
		method("stderr", "get stderr", 0, m.stdio("stderr", 439)),
		method("resourceLimits", "get resourceLimits", 0, m.resourceLimits),
		method("getHeapSnapshot", "getHeapSnapshot", 1, m.getHeapSnapshot)); err != nil {
		return err
	}
	internalWorker, err := m.class("InternalWorker", 2, m.worker, m.newInternalWorker,
		method("receiveMessageSync", "receiveMessageSync", 0, m.receiveMessageSync))
	if err != nil {
		return err
	}
	if m.limitsArray, err = r.Construct(float64Array, float64Array, r.Number(kTotalResourceLimitCount)); err != nil {
		return err
	}
	m.limitsArray = m.limitsArray.Keep()
	elu, err := m.l.Function("eventLoopUtilization", 2, m.eventLoopUtilization)
	if err != nil {
		return err
	}
	m.elu = elu.Keep()

	var limits js.Value
	if isMainThread.ToBoolean() {
		limits, err = r.NewObject()
	} else {
		limits, err = m.makeLimits(limitsRaw)
	}
	if err != nil {
		return err
	}
	fns := make([]js.Value, 3)
	for i, f := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"setEnvironmentData", 2, m.setEnvironmentData}, {"getEnvironmentData", 1, m.getEnvironmentData},
		{"assignEnvironmentData", 1, m.assignEnvironmentData},
	} {
		if fns[i], err = m.l.Function(f.name, f.length, f.fn); err != nil {
			return err
		}
	}
	exports, err := m.l.Scope("ownsProcessState", ownsProcessState, "kIsOnline", m.kIsOnline, "isMainThread", isMainThread,
		"isInternalThread", isInternalThread, "SHARE_ENV", m.shareEnv, "resourceLimits", limits,
		"setEnvironmentData", fns[0], "getEnvironmentData", fns[1], "assignEnvironmentData", fns[2],
		"threadId", threadID, "InternalWorker", internalWorker, "Worker", m.worker)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// loadThreads is worker_threads: internal/worker's, internal/worker/io's, internal/worker/messaging's
// and internal/buffer's exports a program sees.
func loadThreads(r *js.Runtime, module js.Value) error {
	l := goutil.NewLib(r)
	mods := map[string]js.Value{}
	for _, id := range []string{"internal/worker", "internal/worker/io", "internal/worker/messaging", "internal/buffer"} {
		v, err := builtin.Require(r, id)
		if err != nil {
			return err
		}
		mods[id] = v
	}
	var kv []any
	for _, e := range []struct{ key, from string }{
		{"isInternalThread", "internal/worker"}, {"isMainThread", "internal/worker"},
		{"MessagePort", "internal/worker/io"}, {"MessageChannel", "internal/worker/io"},
		{"markAsUncloneable", "internal/worker/io"}, {"markAsUntransferable", "internal/buffer"},
		{"isMarkedAsUntransferable", "internal/buffer"}, {"moveMessagePortToContext", "internal/worker/io"},
		{"receiveMessageOnPort", "internal/worker/io"}, {"resourceLimits", "internal/worker"},
		{"postMessageToThread", "internal/worker/messaging"}, {"threadId", "internal/worker"},
		{"SHARE_ENV", "internal/worker"}, {"Worker", "internal/worker"}, {"parentPort", ""}, {"workerData", ""},
		{"BroadcastChannel", "internal/worker/io"}, {"setEnvironmentData", "internal/worker"},
		{"getEnvironmentData", "internal/worker"},
	} {
		v, err := r.ToValue(nil)
		if e.from != "" {
			v, err = l.Get(mods[e.from], e.key)
		}
		if err != nil {
			return err
		}
		kv = append(kv, e.key, v)
	}
	exports, err := l.Scope(kv...)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// class makes name, a class extending base whose constructor is init, with methods.
func (m *lib) class(name string, length int, base js.Value, init js.Func, methods ...goutil.Method) (js.Value, error) {
	c, err := goutil.Subclass(m.r, name, length, base, m.r.NewScopedFunction, init)
	if err != nil {
		return js.Value{}, err
	}
	c = c.Keep()
	proto, err := m.l.Get(c, "prototype")
	if err != nil {
		return js.Value{}, err
	}
	return c, goutil.DefineMethods(m.r, proto, methods...)
}

// run runs body as the function name, called on this, at line:col.
func (m *lib) run(name string, line, col int, this js.Value, body func(x *goutil.Run) js.Value) (js.Value, error) {
	return m.l.In(m.f, name, line, col, this, js.Value{}, body)
}

// sub is a call at line:col of the function name, which runs body in its frame from atLine:atCol.
func (m *lib) sub(x *goutil.Run, line, col int, name string, atLine, atCol int, body func(y *goutil.Run) js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return m.run(name, atLine, atCol, js.Value{}, body) })
}

// construct runs body as the constructor of the class name, at line:col.
func (m *lib) construct(name string, line, col int, body func(x *goutil.Run) js.Value) (out js.Value, err error) {
	x := &goutil.Run{L: m.l, F: m.f, Name: name, Ctor: true}
	err = m.f.Construct(name, line, col, js.Value{}, func() error {
		out = body(x)
		return x.Err
	})
	return out, err
}

// throwCode is `throw new codes[code](...args)` at line:col.
func (m *lib) throwCode(x *goutil.Run, line, col int, code string, args ...js.Value) {
	e := x.Do(line, col, func() (js.Value, error) { return nerrors.New(m.r, "", code, args...) })
	if x.Err == nil {
		x.Fail(m.r.Throw(e))
	}
}

// log is debug(...args) at line:col, when NODE_DEBUG names worker.
func (m *lib) log(x *goutil.Run, line, col int, args ...js.Value) {
	x.Do(line, col, func() (js.Value, error) { return js.Value{}, m.debug.Log(args...) })
}

// tagged is the template `[${threadId}] ${s}`.
func (m *lib) tagged(x *goutil.Run, s string) js.Value { return x.Text("[" + m.tid + "] " + s) }

// withID is the template `[${threadId}] ${s}${this.threadId}`, the worker's id read at line:col.
func (m *lib) withID(x *goutil.Run, line, col int, this js.Value, s string) js.Value {
	id := x.ToStr(line, col, x.Get(line, col, this, "threadId"))
	if x.Err != nil {
		return js.Value{}
	}
	return x.Text("[" + m.tid + "] " + s + id.String())
}

// chdir is process.chdir = function(path): the change counted, then the original's.
func (m *lib) chdir(c js.FunctionCall) (js.Value, error) {
	return m.run("process.chdir", 110, 5, js.Value{}, func(x *goutil.Run) js.Value {
		x.Prim(110, 5, m.atomicsAdd, m.cwdCounter, x.Number(0), x.Number(1))
		x.Call(111, 5, m.originalChdir, js.Value{}, "originalChdir", c.Argument(0))
		return js.Value{}
	})
}

func (m *lib) setEnvironmentData(c js.FunctionCall) (js.Value, error) {
	key, value := c.Argument(0), c.Argument(1)
	return m.run("setEnvironmentData", 116, 7, js.Value{}, func(x *goutil.Run) js.Value {
		if value.IsUndefined() {
			x.Invoke(117, 21, m.environmentData, "delete", "environmentData.delete", key)
		} else {
			x.Invoke(119, 21, m.environmentData, "set", "environmentData.set", key, value)
		}
		return js.Value{}
	})
}

func (m *lib) getEnvironmentData(c js.FunctionCall) (js.Value, error) {
	return m.run("getEnvironmentData", 123, 26, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Invoke(123, 26, m.environmentData, "get", "environmentData.get", c.Argument(0))
	})
}

// assignEnvironmentData(data) sets each of data's entries in the environment data: a worker's
// copy of its parent's.
func (m *lib) assignEnvironmentData(c js.FunctionCall) (js.Value, error) {
	data := c.Argument(0)
	if data.IsUndefined() {
		return js.Value{}, nil
	}
	return m.run("assignEnvironmentData", 128, 8, js.Value{}, func(x *goutil.Run) js.Value {
		x.Invoke(128, 8, data, "forEach", "data.forEach", x.Closure(&m.assignT, "", 2, m.assignOne, m.environmentData, false))
		return js.Value{}
	})
}

func (m *lib) assignOne(c js.FunctionCall) (js.Value, error) {
	value, key := c.Argument(0), c.Argument(1)
	return m.run("", 129, 21, c.This, func(x *goutil.Run) js.Value {
		x.Invoke(129, 21, m.environmentData, "set", "environmentData.set", key, value)
		return js.Value{}
	})
}

// newWorker is Worker's constructor(filename, options): the thread's script (a file, a URL, code
// to eval, or an internal module's), its environment, argv, execArgv, name, resource limits and
// stdio, its ports to its parent, and the thread started.
func (m *lib) newWorker(c js.FunctionCall) (js.Value, error) {
	filename, options := c.Argument(0), c.Argument(1)
	isInternal := len(c.Arguments) > 2 && c.Arguments[2].StrictEquals(m.kIsInternal)
	return m.construct("Worker", 135, 5, func(x *goutil.Run) js.Value {
		if options.IsUndefined() {
			options = m.kEmptyObject
		}
		x.Call(135, 5, m.throwIfBuildingSnapshot, js.Value{}, "throwIfBuildingSnapshot", x.Str("Creating workers"))
		this := x.Do(136, 5, func() (js.Value, error) { return m.r.Construct(m.eventEmitter, c.NewTarget) })
		if x.Err != nil {
			return js.Value{}
		}
		if m.debug.On() {
			m.log(x, 138, 5, m.tagged(x, "create new worker"), filename, options, x.Text("isInternal: "+strconv.FormatBool(isInternal)))
		}
		if x.Get(144, 17, options, "execArgv").ToBoolean() {
			x.Call(145, 7, m.validateArray, js.Value{}, "validateArray", x.Get(145, 29, options, "execArgv"), x.Str("options.execArgv"))
		}
		var argv js.Value
		if x.Get(148, 17, options, "argv").ToBoolean() {
			x.Call(149, 7, m.validateArray, js.Value{}, "validateArray", x.Get(149, 29, options, "argv"), x.Str("options.argv"))
			argv = x.Prim(150, 14, m.arrayMap, x.Get(150, 40, options, "argv"), m.stringCtor)
		}
		filename, url, doEval := m.script(x, filename, options, isInternal)
		env := m.env(x, options)
		name := x.Str("WorkerThread")
		if x.Get(208, 17, options, "name").ToBoolean() {
			x.Call(209, 7, m.validateString, js.Value{}, "validateString", x.Get(209, 30, options, "name"), x.Str("options.name"))
			name = x.Prim(210, 14, m.stringTrim, x.Get(210, 42, options, "name"))
		}
		if x.Err != nil {
			return js.Value{}
		}
		if m.debug.On() {
			m.log(x, 213, 5, x.Str("instantiating Worker."), x.Add(213, 37, x.Str("url: "), x.ToStr(213, 45, url)),
				x.Add(213, 52, x.Str("doEval: "), x.ToStr(213, 63, doEval)))
		}
		handle := m.newHandle(x, url, env, options, isInternal, name)
		x.SetK(215, 19, this, m.kHandle, handle)
		if v := x.Get(222, 23, handle, "invalidExecArgv"); v.ToBoolean() {
			m.throwCode(x, 223, 13, "ERR_WORKER_INVALID_EXEC_ARGV", x.Get(223, 60, handle, "invalidExecArgv"))
			return js.Value{}
		}
		if v := x.Get(225, 23, handle, "invalidNodeOptions"); v.ToBoolean() {
			m.throwCode(x, 226, 13, "ERR_WORKER_INVALID_EXEC_ARGV", x.Get(227, 23, handle, "invalidNodeOptions"),
				x.Str("invalid NODE_OPTIONS env variable"))
			return js.Value{}
		}
		x.Set(229, 26, handle, "onexit", x.Closure(&m.onexitT, "", 3, m.onexit, this, false))
		port := x.Get(232, 33, handle, "messagePort")
		x.SetK(232, 17, this, m.kPort, port)
		x.Invoke(233, 17, port, "on", "this[kPort].on", x.Str("message"), x.Closure(&m.dataT, "", 1, m.onPortMessage, this, false))
		x.Invoke(234, 17, port, "start", "this[kPort].start")
		x.Invoke(235, 17, port, "unref", "this[kPort].unref")
		x.SetK(236, 34, port, m.kWaitingStreams, x.Number(0))
		if x.Err == nil && m.debug.On() {
			m.log(x, 237, 5, m.withID(x, 237, 56, this, "created Worker with ID "))
		}
		stdin := x.Null()
		if x.Get(240, 17, options, "stdin").ToBoolean() {
			stdin = x.Construct(241, 15, m.writableStdio, port, x.Str("stdin"))
		}
		stdout := m.readable(x, 242, options, port, "stdout")
		stderr := m.readable(x, 247, options, port, "stderr")
		x.SetK(253, 28, this, m.kParentSideStdio, x.Object("stdin", stdin, "stdout", stdout, "stderr", stderr))
		mainThreadPort := x.Call(255, 36, m.createMainThreadPort, js.Value{}, "createMainThreadPort", x.Get(255, 62, this, "threadId"))
		ch := x.Construct(259, 9, m.channelCtor)
		toParent, toWorker := x.Get(257, 7, ch, "port1"), x.Get(258, 7, ch, "port2")
		transferList := x.Array(mainThreadPort, toWorker)
		if x.Get(262, 17, options, "transferList").ToBoolean() {
			it := x.Construct(264, 29, m.safeArrayIterator, x.Get(264, 59, options, "transferList"))
			var items []js.Value
			x.Do(263, 7, func() (js.Value, error) {
				return js.Value{}, m.r.ForOf(it, func(v js.Value) error {
					items = append(items, v)
					return nil
				})
			})
			x.Push(263, 7, transferList, items...)
		}
		x.SetK(266, 23, this, m.kPublicPort, toParent)
		x.Prim(267, 5, m.arrayForEach, x.Array(x.Str("message"), x.Str("messageerror")),
			x.Closure(&m.eventT, "", 1, m.forwardEvent, this, false))
		x.Call(270, 5, m.setupPortReferencing, js.Value{}, "setupPortReferencing", toParent, this, x.Str("message"))
		post := x.Get(271, 17, port, "postMessage")
		counter := m.cwdCounter
		if counter.IsUndefined() {
			counter = x.Get(277, 42, m.io, "sharedCwdCounter")
		}
		workerData := x.Get(278, 27, options, "workerData")
		hasStdin := x.Bool(x.Get(280, 27, options, "stdin").ToBoolean())
		msg := x.Object("argv", argv, "type", x.Str(loadScriptType), "filename", filename, "doEval", doEval,
			"isInternal", x.Bool(isInternal), "cwdCounter", counter, "workerData", workerData,
			"environmentData", m.environmentData, "hasStdin", hasStdin, "publicPort", toWorker,
			"mainThreadPort", mainThreadPort)
		x.CallFn(271, 17, post, port, "this[kPort].postMessage", msg, transferList)
		x.SetK(285, 26, this, m.kLoopStartTime, x.Number(-1))
		x.SetK(286, 21, this, m.kIsOnline, x.Bool(false))
		perf := x.Object("eventLoopUtilization", x.Prim(288, 29, m.bind, m.elu, this))
		x.Set(287, 22, this, "performance", perf)
		x.Invoke(291, 19, handle, "startThread", "this[kHandle].startThread")
		x.Invoke(293, 13, m.process, "nextTick", "process.nextTick", x.Closure(&m.tickT, "", 0, m.emitWorker, this, false))
		if x.Get(294, 30, m.channel, "hasSubscribers").ToBoolean() {
			x.Invoke(295, 28, m.channel, "publish", "workerThreadsChannel.publish", x.Object("worker", this))
		}
		return this
	})
}

// script is the constructor's filename, url and doEval: an internal module's, code to eval, a
// data: URL's import, or a file's, absolute or relative to the working directory.
func (m *lib) script(x *goutil.Run, filename, options js.Value, isInternal bool) (js.Value, js.Value, js.Value) {
	switch {
	case isInternal:
		return filename, x.Add(156, 21, x.Str("node:"), x.ToStr(156, 21, filename)), x.Str("internal")
	case x.Get(157, 24, options, "eval").ToBoolean():
		if !filename.IsString() {
			m.throwCode(x, 159, 15, "ERR_INVALID_ARG_VALUE", x.Str("options.eval"), x.Get(161, 19, options, "eval"),
				x.Str("must be false when 'filename' is not a string"))
		}
		return filename, x.Null(), x.Str("classic")
	case x.Err != nil:
		return js.Value{}, js.Value{}, js.Value{}
	}
	if x.Call(167, 16, m.isURL, js.Value{}, "isURL", filename).ToBoolean() && goutil.Is(x.Get(167, 44, filename, "protocol"), "data:") {
		s := x.Prim(170, 28, m.jsonStringify, x.ToStr(170, 45, filename))
		return x.Add(170, 18, x.Str("import "), s), x.Null(), x.Str("module")
	}
	if x.Err != nil {
		return js.Value{}, js.Value{}, js.Value{}
	}
	doEval := x.Bool(false)
	if x.Call(173, 11, m.isURL, js.Value{}, "isURL", filename).ToBoolean() {
		return x.Call(175, 20, m.fileURLToPath, js.Value{}, "fileURLToPath", filename), filename, doEval
	}
	if x.Err != nil {
		return js.Value{}, js.Value{}, js.Value{}
	}
	if !filename.IsString() {
		m.throwCode(x, 177, 15, "ERR_INVALID_ARG_TYPE", x.Str("filename"), x.Array(x.Str("string"), x.Str("URL")), filename)
		return js.Value{}, js.Value{}, js.Value{}
	}
	if x.Invoke(182, 23, m.path, "isAbsolute", "path.isAbsolute", filename).ToBoolean() || relative(filename.String()) {
		filename = x.Invoke(184, 25, m.path, "resolve", "path.resolve", filename)
		return filename, x.Call(185, 15, m.pathToFileURL, js.Value{}, "pathToFileURL", filename), doEval
	}
	if x.Err == nil {
		m.throwCode(x, 187, 15, "ERR_WORKER_PATH", filename)
	}
	return js.Value{}, js.Value{}, js.Value{}
}

// relative reports whether s starts ./ or ../ (or with backslashes): /^\.\.?[\\/]/.
func relative(s string) bool {
	if len(s) > 1 && s[0] == '.' && s[1] == '.' {
		s = s[1:]
	}
	return len(s) > 1 && s[0] == '.' && (s[1] == '/' || s[1] == '\\')
}

// env is the constructor's env: a copy of options.env's entries as strings, process.env, or
// undefined for SHARE_ENV.
func (m *lib) env(x *goutil.Run, options js.Value) js.Value {
	if v := x.Get(192, 24, options, "env"); v.TypeOf() == "object" && !x.Get(192, 52, options, "env").IsNull() {
		env := x.Do(193, 13, func() (js.Value, error) { return m.r.NewObjectWithPrototype(x.Null()) })
		entries := x.Prim(195, 9, m.objectEntries, x.Get(195, 31, options, "env"))
		x.Prim(194, 7, m.arrayForEach, entries, x.Closure(&m.envT, "", 1, m.copyEnv, env, false))
		return env
	}
	if x.Err != nil {
		return js.Value{}
	}
	if x.Get(198, 24, options, "env").IsNullish() {
		return x.Get(199, 21, m.process, "env")
	}
	if v := x.Get(200, 24, options, "env"); x.Err == nil && !v.StrictEquals(m.shareEnv) {
		m.throwCode(x, 201, 13, "ERR_INVALID_ARG_TYPE", x.Str("options.env"),
			x.Array(x.Str("object"), x.Str("undefined"), x.Str("null"), x.Str("worker_threads.SHARE_ENV")), x.Get(204, 17, options, "env"))
	}
	return js.Value{}
}

// copyEnv is ({ 0: key, 1: value }) => { env[key] = `${value}`; }.
func (m *lib) copyEnv(c js.FunctionCall) (js.Value, error) {
	env, entry := c.Data, c.Argument(0)
	return m.run("", 196, 51, c.This, func(x *goutil.Run) js.Value {
		key, value := x.GetK(196, 9, entry, x.Number(0)), x.GetK(196, 15, entry, x.Number(1))
		x.SetK(196, 46, env, key, x.ToStr(196, 51, value))
		return js.Value{}
	})
}

// newHandle is new WorkerImpl(url, env, execArgv, resource limits, trackUnmanagedFds, isInternal,
// name), the binding's Worker.
func (m *lib) newHandle(x *goutil.Run, url, env, options js.Value, isInternal bool, name js.Value) js.Value {
	if env.StrictEquals(x.Get(216, 52, m.process, "env")) {
		env = x.Null()
	}
	execArgv := x.Get(217, 44, options, "execArgv")
	limits := m.parseLimits(x, x.Get(218, 64, options, "resourceLimits"))
	track := x.Get(219, 47, options, "trackUnmanagedFds")
	if track.IsNullish() {
		track = x.Bool(true)
	}
	return x.Construct(215, 21, m.workerImpl, url, env, execArgv, limits, x.Bool(track.ToBoolean()), x.Bool(isInternal), name)
}

// parseLimits is parseResourceLimits(obj), called at 218:36: obj's limits in the binding's
// Float64Array, -1 for those it lacks.
func (m *lib) parseLimits(x *goutil.Run, obj js.Value) js.Value {
	return m.sub(x, 218, 36, "parseResourceLimits", 493, 3, func(y *goutil.Run) js.Value {
		ret := m.limitsArray
		y.Prim(493, 3, m.typedArrayFill, ret, y.Number(-1))
		if obj.TypeOf() != "object" || obj.IsNull() {
			return ret
		}
		for _, l := range []struct {
			key           string
			idx, line     int
			col, storeCol int
			valCol        int
		}{
			{"maxOldGenerationSizeMb", kMaxOldGenerationSizeMb, 496, 18, 34, 48},
			{"maxYoungGenerationSizeMb", kMaxYoungGenerationSizeMb, 498, 18, 36, 42},
			{"codeRangeSizeMb", kCodeRangeSizeMb, 500, 18, 27, 33},
			{"stackSizeMb", kStackSizeMb, 502, 18, 23, 29},
		} {
			if y.Get(l.line, l.col, obj, l.key).TypeOf() != "number" {
				continue
			}
			v := y.Get(l.line+1, l.valCol, obj, l.key)
			if l.idx == kMaxOldGenerationSizeMb && y.Err == nil {
				f, _ := v.ToNumber()
				if !(f > 2) && f == f {
					f = 2
				}
				v = y.Number(f)
			}
			y.SetK(l.line+1, l.storeCol, ret, y.Number(float64(l.idx)), v)
		}
		return ret
	})
}

// makeLimits is makeResourceLimits(arr): the binding's limits as an object.
func (m *lib) makeLimits(arr js.Value) (js.Value, error) {
	var vals [kTotalResourceLimitCount]js.Value
	for i := range vals {
		v, err := arr.GetKey(m.r.Number(float64(i)))
		if err != nil {
			return js.Value{}, err
		}
		vals[i] = v
	}
	return m.l.Scope("maxYoungGenerationSizeMb", vals[kMaxYoungGenerationSizeMb],
		"maxOldGenerationSizeMb", vals[kMaxOldGenerationSizeMb], "codeRangeSizeMb", vals[kCodeRangeSizeMb],
		"stackSizeMb", vals[kStackSizeMb])
}

// readable is the parent's side of the worker's stdout or stderr, made at line: piped to the
// process's own unless options asks for the stream.
func (m *lib) readable(x *goutil.Run, line int, options, port js.Value, name string) js.Value {
	s := x.Construct(line, 20, m.readableStdio, port, x.Str(name))
	if !x.Get(line+1, 18, options, name).ToBoolean() {
		x.SetK(line+2, 34, s, m.kIncrementsPortRef, x.Bool(false))
		dest := x.Get(line+3, 26, m.process, name)
		m.sub(x, line+3, 7, "pipeWithoutWarning", 479, 37, func(y *goutil.Run) js.Value {
			srcMax, destMax := y.Get(479, 37, s, "_maxListeners"), y.Get(480, 33, dest, "_maxListeners")
			y.Invoke(481, 10, s, "setMaxListeners", "source.setMaxListeners", y.Number(math.Inf(1)))
			y.Invoke(482, 8, dest, "setMaxListeners", "dest.setMaxListeners", y.Number(math.Inf(1)))
			y.Invoke(484, 10, s, "pipe", "source.pipe", dest)
			y.Set(486, 24, s, "_maxListeners", srcMax)
			y.Set(487, 22, dest, "_maxListeners", destMax)
			return js.Value{}
		})
	}
	return s
}

// onexit is the handle's onexit: the worker's [kOnExit].
func (m *lib) onexit(c js.FunctionCall) (js.Value, error) {
	this := c.Data
	return m.run("Worker.<computed>.onexit", 230, 20, js.Value{}, func(x *goutil.Run) js.Value {
		x.CallK(230, 11, 20, this, m.kOnExit, "this[kOnExit]", c.Argument(0), c.Argument(1), c.Argument(2))
		return js.Value{}
	})
}

// onPortMessage is the internal port's 'message' listener: the worker's [kOnMessage].
func (m *lib) onPortMessage(c js.FunctionCall) (js.Value, error) {
	this := c.Data
	return m.run("", 233, 57, c.This, func(x *goutil.Run) js.Value {
		return x.CallK(233, 45, 57, this, m.kOnMessage, "this[kOnMessage]", c.Argument(0))
	})
}

// forwardEvent is (event) => this[kPublicPort].on(event, ...): the public port's events the
// worker's.
func (m *lib) forwardEvent(c js.FunctionCall) (js.Value, error) {
	this, event := c.Data, c.Argument(0)
	return m.run("", 268, 25, c.This, func(x *goutil.Run) js.Value {
		pub := x.GetK(268, 11, this, m.kPublicPort)
		scope := x.Object("this", this, "event", event)
		x.Invoke(268, 25, pub, "on", "this[kPublicPort].on", event, x.Closure(&m.emitT, "", 1, m.emitEvent, scope, false))
		return js.Value{}
	})
}

func (m *lib) emitEvent(c js.FunctionCall) (js.Value, error) {
	scope := c.Data
	return m.run("", 268, 53, c.This, func(x *goutil.Run) js.Value {
		return x.Emit(268, 53, m.l.Var(scope, "this"), "this.emit", m.l.Var(scope, "event"), c.Argument(0))
	})
}

// emitWorker is the tick that emits process's 'worker' event.
func (m *lib) emitWorker(c js.FunctionCall) (js.Value, error) {
	this := c.Data
	return m.run("", 293, 36, c.This, func(x *goutil.Run) js.Value {
		return x.Invoke(293, 36, m.process, "emit", "process.emit", x.Str("worker"), this)
	})
}

// onExit is Worker's [kOnExit](code, customErr, customErrReason): the ports drained and let go,
// the worker disposed of, its 'error' for a custom error and its 'exit'.
func (m *lib) onExit(c js.FunctionCall) (js.Value, error) {
	this := c.This
	code, customErr, reason := c.Argument(0), c.Argument(1), c.Argument(2)
	return m.run("[kOnExit]", 302, 5, js.Value{}, func(x *goutil.Run) js.Value {
		if m.debug.On() {
			m.log(x, 302, 5, m.withID(x, 302, 60, this, "hears end event for Worker "))
		}
		x.Call(303, 5, m.drainPort, js.Value{}, "drainMessagePort", x.GetK(303, 26, this, m.kPublicPort))
		x.Call(304, 5, m.drainPort, js.Value{}, "drainMessagePort", x.GetK(304, 26, this, m.kPort))
		x.Call(305, 5, m.destroyMainThreadPort, js.Value{}, "destroyMainThreadPort", x.Get(305, 32, this, "threadId"))
		x.Invoke(306, 10, this, "removeAllListeners", "this.removeAllListeners", x.Str("message"))
		x.Invoke(307, 10, this, "removeAllListeners", "this.removeAllListeners", x.Str("messageerrors"))
		x.Invoke(308, 23, x.GetK(308, 9, this, m.kPublicPort), "unref", "this[kPublicPort].unref")
		x.Invoke(309, 17, x.GetK(309, 9, this, m.kPort), "unref", "this[kPort].unref")
		x.CallK(310, 9, 19, this, m.kDispose, "this[kDispose]")
		if x.Err == nil && customErr.ToBoolean() {
			if m.debug.On() {
				msg := x.Add(312, 7, x.Add(312, 7, x.Text("["+m.tid+"] failing with custom error "), x.ToStr(312, 52, customErr)),
					x.Add(312, 7, x.Str(" and with reason "), x.ToStr(313, 28, reason)))
				m.log(x, 312, 7, msg)
			}
			emit := x.Get(314, 12, this, "emit")
			e := x.Construct(314, 26, x.GetK(314, 40, m.codes, customErr), reason)
			x.CallFn(314, 12, emit, this, "this.emit", x.Str("error"), e)
		}
		x.Emit(316, 10, this, "this.emit", x.Str("exit"), code)
		x.Invoke(317, 10, this, "removeAllListeners", "this.removeAllListeners")
		return js.Value{}
	})
}

func (m *lib) onCouldNotSerializeErr(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.run("[kOnCouldNotSerializeErr]", 321, 10, js.Value{}, func(x *goutil.Run) js.Value {
		emit := x.Get(321, 10, this, "emit")
		e := x.Do(321, 24, func() (js.Value, error) { return nerrors.New(m.r, "", "ERR_WORKER_UNSERIALIZABLE_ERROR") })
		x.CallFn(321, 10, emit, this, "this.emit", x.Str("error"), e)
		return js.Value{}
	})
}

// onErrorMessage is [kOnErrorMessage](serialized): the worker's uncaught exception, its 'error'.
func (m *lib) onErrorMessage(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.run("[kOnErrorMessage]", 326, 19, js.Value{}, func(x *goutil.Run) js.Value {
		e := x.Call(326, 19, m.deserializeError, js.Value{}, "deserializeError", c.Argument(0))
		x.Emit(327, 10, this, "this.emit", x.Str("error"), e)
		return js.Value{}
	})
}

// onMessage is [kOnMessage](message): a message of the thread's on the internal port, that it is
// up, an error of its, or its stdio.
func (m *lib) onMessage(c js.FunctionCall) (js.Value, error) {
	this, message := c.This, c.Argument(0)
	return m.run("[kOnMessage]", 331, 21, js.Value{}, func(x *goutil.Run) js.Value {
		typ := x.Get(331, 21, message, "type")
		if x.Err != nil {
			return js.Value{}
		}
		switch {
		case goutil.Is(typ, upAndRunning):
			x.SetK(333, 25, this, m.kIsOnline, x.Bool(true))
			return x.Emit(334, 21, this, "this.emit", x.Str("online"))
		case goutil.Is(typ, couldNotSerializeError):
			return x.CallK(336, 20, 45, this, m.kOnCouldNotSerializeErr, "this[kOnCouldNotSerializeErr]")
		case goutil.Is(typ, errorMessage):
			fn := x.GetK(338, 20, this, m.kOnErrorMessage)
			return x.CallFn(338, 37, fn, this, "this[kOnErrorMessage]", x.Get(338, 46, message, "error"))
		case goutil.Is(typ, stdioPayload):
			stream, chunks := x.Get(341, 17, message, "stream"), x.Get(341, 25, message, "chunks")
			readable := x.GetK(342, 48, x.GetK(342, 30, this, m.kParentSideStdio), stream)
			for i := 0; x.Err == nil && float64(i) < x.Num(344, 36, x.Get(344, 36, chunks, "length")); i++ {
				item := x.GetK(345, 45, chunks, x.Number(float64(i)))
				x.Invoke(346, 20, readable, "push", "readable.push", x.Get(345, 19, item, "chunk"), x.Get(345, 26, item, "encoding"))
			}
			return js.Value{}
		case goutil.Is(typ, stdioWantsMoreData):
			stream := x.Get(352, 17, message, "stream")
			s := x.GetK(353, 38, x.GetK(353, 20, this, m.kParentSideStdio), stream)
			return x.CallK(353, 46, 75, s, m.kStdioWantsMoreData, "this[kParentSideStdio][stream][kStdioWantsMoreDataCallback]")
		}
		t := x.ToStr(357, 48, x.Get(357, 56, message, "type"))
		if x.Err != nil {
			return js.Value{}
		}
		x.Invoke(357, 12, m.assert, "fail", "assert.fail", x.Text("Unknown worker message type "+t.String()))
		return js.Value{}
	})
}

// dispose is [kDispose](): the handle and ports let go, the stdio streams ended.
func (m *lib) dispose(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.run("[kDispose]", 361, 26, js.Value{}, func(x *goutil.Run) js.Value {
		x.Set(361, 26, x.GetK(361, 9, this, m.kHandle), "onexit", x.Null())
		x.SetK(362, 19, this, m.kHandle, x.Null())
		x.SetK(363, 17, this, m.kPort, x.Null())
		x.SetK(364, 23, this, m.kPublicPort, x.Null())
		stdio := x.GetK(366, 36, this, m.kParentSideStdio)
		stdout, stderr := x.Get(366, 13, stdio, "stdout"), x.Get(366, 21, stdio, "stderr")
		for _, s := range []struct {
			v    js.Value
			name string
			line int
		}{{stdout, "stdout", 368}, {stderr, "stderr", 372}} {
			if x.Get(s.line, 17, s.v, "readableEnded").ToBoolean() || x.Err != nil {
				continue
			}
			if m.debug.On() {
				m.log(x, s.line+1, 7, m.withID(x, s.line+1, 67, this, "explicitly closes "+s.name+" for "))
			}
			x.Invoke(s.line+2, 14, s.v, "push", s.name+".push", x.Null())
		}
		return js.Value{}
	})
}

// postMessage is Worker's postMessage(...args): the public port's, once the worker has not exited.
func (m *lib) postMessage(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.run("postMessage", 379, 13, this, func(x *goutil.Run) js.Value {
		if x.GetK(379, 13, this, m.kPublicPort).IsNull() {
			return js.Value{}
		}
		fn := x.Get(381, 36, x.GetK(381, 22, this, m.kPublicPort), "postMessage")
		x.CallFn(381, 5, fn, x.GetK(381, 53, this, m.kPublicPort), "ReflectApply", c.Arguments...)
		return js.Value{}
	})
}

// terminate is Worker's terminate(callback): the thread stopped, a promise of its exit code;
// callback (DEP0132) gets it too.
func (m *lib) terminate(c js.FunctionCall) (js.Value, error) {
	this, callback := c.This, c.Argument(0)
	return m.run("terminate", 387, 10, this, func(x *goutil.Run) js.Value {
		if m.debug.On() {
			m.log(x, 385, 5, m.withID(x, 385, 56, this, "terminates Worker with ID "))
		}
		x.Invoke(387, 10, this, "ref", "this.ref")
		if x.Err == nil && callback.IsFunction() {
			x.Invoke(390, 15, m.process, "emitWarning", "process.emitWarning",
				x.Str("Passing a callback to worker.terminate() is deprecated. It returns a Promise instead."),
				x.Str("DeprecationWarning"), x.Str("DEP0132"))
			if x.GetK(394, 15, this, m.kHandle).IsNull() {
				return x.Prim(394, 42, m.promiseResolve)
			}
			x.Invoke(395, 12, this, "once", "this.once", x.Str("exit"), x.Closure(&m.cbT, "", 1, m.terminateCallback, callback, false))
		}
		if x.GetK(398, 13, this, m.kHandle).IsNull() {
			return x.Prim(398, 40, m.promiseResolve)
		}
		x.Invoke(400, 19, x.GetK(400, 9, this, m.kHandle), "stopThread", "this[kHandle].stopThread")
		return x.Construct(405, 12, m.promiseCtor, x.Closure(&m.resolveT, "", 1, m.terminateExecutor, this, false))
	})
}

func (m *lib) terminateCallback(c js.FunctionCall) (js.Value, error) {
	callback := c.Data
	return m.run("", 395, 39, c.This, func(x *goutil.Run) js.Value {
		return x.Call(395, 39, callback, js.Value{}, "callback", x.Null(), c.Argument(0))
	})
}

func (m *lib) terminateExecutor(c js.FunctionCall) (js.Value, error) {
	this := c.Data
	return m.run("", 406, 12, c.This, func(x *goutil.Run) js.Value {
		x.Invoke(406, 12, this, "once", "this.once", x.Str("exit"), c.Argument(0))
		return js.Value{}
	})
}

func (m *lib) ref(c js.FunctionCall) (js.Value, error) { return m.refOrUnref(c, "ref", 411) }

func (m *lib) unref(c js.FunctionCall) (js.Value, error) { return m.refOrUnref(c, "unref", 418) }

// refOrUnref is ref() or unref(): the handle's and the public port's, the line its check is on.
func (m *lib) refOrUnref(c js.FunctionCall, method string, line int) (js.Value, error) {
	this := c.This
	return m.run(method, line, 13, this, func(x *goutil.Run) js.Value {
		if x.GetK(line, 13, this, m.kHandle).IsNull() {
			return js.Value{}
		}
		x.Invoke(line+2, 19, x.GetK(line+2, 9, this, m.kHandle), method, "this[kHandle]."+method)
		x.Invoke(line+3, 23, x.GetK(line+3, 9, this, m.kPublicPort), method, "this[kPublicPort]."+method)
		return js.Value{}
	})
}

// threadID is Worker's threadId getter: the thread's id, -1 once it exited.
func (m *lib) threadID(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.run("get threadId", 425, 13, js.Value{}, func(x *goutil.Run) js.Value {
		h := x.GetK(425, 13, this, m.kHandle)
		if x.Err == nil && h.IsNull() {
			return x.Number(-1)
		}
		return x.Get(427, 26, x.GetK(427, 16, this, m.kHandle), "threadId")
	})
}

// stdio is the getter of the parent's side of the worker's stdio stream name, read on line.
func (m *lib) stdio(name string, line int) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		return m.run("get "+name, line, 16, js.Value{}, func(x *goutil.Run) js.Value {
			return x.Get(line, 35, x.GetK(line, 16, c.This, m.kParentSideStdio), name)
		})
	}
}

// resourceLimits is Worker's resourceLimits getter: the running thread's limits, {} once it exited.
func (m *lib) resourceLimits(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.run("get resourceLimits", 443, 13, js.Value{}, func(x *goutil.Run) js.Value {
		if x.GetK(443, 13, this, m.kHandle).IsNull() {
			return x.Object()
		}
		arr := x.Invoke(445, 45, x.GetK(445, 35, this, m.kHandle), "getResourceLimits", "this[kHandle].getResourceLimits")
		return x.Do(445, 12, func() (js.Value, error) { return m.makeLimits(arr) })
	})
}

// getHeapSnapshot is Worker's getHeapSnapshot(options): a promise of the thread's heap snapshot
// as a stream, rejected when the thread is not running.
func (m *lib) getHeapSnapshot(c js.FunctionCall) (js.Value, error) {
	this, options := c.This, c.Argument(0)
	return m.run("getHeapSnapshot", 452, 9, this, func(x *goutil.Run) js.Value {
		utils := x.Do(452, 9, func() (js.Value, error) { return builtin.Require(m.r, "internal/heap_utils") })
		stream, opts := x.Get(450, 7, utils, "HeapSnapshotStream"), x.Get(451, 7, utils, "getHeapSnapshotOptions")
		optionsArray := x.Call(453, 26, opts, js.Value{}, "getHeapSnapshotOptions", options)
		var taker js.Value
		if h := x.GetK(454, 35, this, m.kHandle); !h.IsNullish() {
			taker = x.Invoke(454, 46, h, "takeHeapSnapshot", "this[kHandle]?.takeHeapSnapshot", optionsArray)
		}
		scope := x.Object("heapSnapshotTaker", taker, "HeapSnapshotStream", stream)
		return x.Construct(455, 12, m.promiseCtor, x.Closure(&m.snapT, "", 2, m.snapshotExecutor, scope, false))
	})
}

func (m *lib) snapshotExecutor(c js.FunctionCall) (js.Value, error) {
	scope, resolve, reject := c.Data, c.Argument(0), c.Argument(1)
	return m.run("", 456, 12, c.This, func(x *goutil.Run) js.Value {
		taker := m.l.Var(scope, "heapSnapshotTaker")
		if !taker.ToBoolean() {
			e := x.Do(456, 45, func() (js.Value, error) { return nerrors.New(m.r, "", "ERR_WORKER_NOT_RUNNING") })
			return x.Call(456, 38, reject, js.Value{}, "reject", e)
		}
		done := x.Object("resolve", resolve, "HeapSnapshotStream", m.l.Var(scope, "HeapSnapshotStream"))
		x.Set(457, 32, taker, "ondone", x.Closure(&m.doneT, "", 1, m.snapshotDone, done, false))
		return js.Value{}
	})
}

func (m *lib) snapshotDone(c js.FunctionCall) (js.Value, error) {
	scope := c.Data
	return m.run("WorkerHeapSnapshotTaker.heapSnapshotTaker.ondone", 458, 17, js.Value{}, func(x *goutil.Run) js.Value {
		s := x.Construct(458, 17, m.l.Var(scope, "HeapSnapshotStream"), c.Argument(0))
		return x.Call(458, 9, m.l.Var(scope, "resolve"), js.Value{}, "resolve", s)
	})
}

// newInternalWorker is InternalWorker's constructor(filename, options): a Worker of an internal
// module.
func (m *lib) newInternalWorker(c js.FunctionCall) (js.Value, error) {
	return m.construct("InternalWorker", 470, 5, func(x *goutil.Run) js.Value {
		return x.Do(470, 5, func() (js.Value, error) {
			return m.r.Construct(m.worker, c.NewTarget, c.Argument(0), c.Argument(1), m.kIsInternal)
		})
	})
}

// receiveMessageSync is InternalWorker's receiveMessageSync(): receiveMessageOnPort of its public port.
func (m *lib) receiveMessageSync(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.run("receiveMessageSync", 474, 12, this, func(x *goutil.Run) js.Value {
		return x.Call(474, 12, m.receiveOnPort, js.Value{}, "receiveMessageOnPort", x.GetK(474, 37, this, m.kPublicPort))
	})
}

// eventLoopUtilization is a worker's performance.eventLoopUtilization(util1, util2), bound to it:
// its thread's loop's, zero until it is up.
func (m *lib) eventLoopUtilization(c js.FunctionCall) (js.Value, error) {
	this, util1, util2 := c.This, c.Argument(0), c.Argument(1)
	return m.run("eventLoopUtilization", 521, 12, this, func(x *goutil.Run) js.Value {
		zero := func() js.Value {
			return x.Object("idle", x.Number(0), "active", x.Number(0), "utilization", x.Number(0))
		}
		if !x.GetK(521, 12, this, m.kIsOnline).ToBoolean() || !x.GetK(521, 32, this, m.kHandle).ToBoolean() {
			if x.Err != nil {
				return js.Value{}
			}
			return zero()
		}
		if goutil.IsNumber(x.GetK(526, 11, this, m.kLoopStartTime), -1) {
			start := x.Invoke(527, 42, x.GetK(527, 32, this, m.kHandle), "loopStartTime", "this[kHandle].loopStartTime")
			x.SetK(527, 26, this, m.kLoopStartTime, start)
			if goutil.IsNumber(x.GetK(528, 13, this, m.kLoopStartTime), -1) {
				return zero()
			}
		}
		start := x.GetK(533, 9, this, m.kLoopStartTime)
		idle := x.Invoke(534, 19, x.GetK(534, 9, this, m.kHandle), "loopIdleTime", "this[kHandle].loopIdleTime")
		return x.Call(532, 10, m.internalELU, js.Value{}, "internalEventLoopUtilization", start, idle, util1, util2)
	})
}
