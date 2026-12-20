package modules

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

const esmWorkerScript = "node:internal/modules/esm/worker"

func init() { register("internal/modules/esm/worker", (*mod).esmWorkerExports) }

// esmWorker is node's internal/modules/esm/worker: setupModuleWorker, run by the hooks thread
// module.register starts. The thread answers the main thread's requests to its hooks on ports, and
// wakes the main thread with a notification on the lock they share.
type esmWorker struct {
	m *mod
	f *frames

	setupFn, process, errorsBinding, notification                                  js.Value
	assert, setImmediate, clearImmediate, hasCaptureCallback, receiveMessageOnPort js.Value
	initializeHooks, isMarkedAsUntransferable                                      js.Value
	atomicsAdd, atomicsNotify, int32Array, promiseThen, reflectApply               js.Value
}

// hooksThread is a run of setupModuleWorker: what its functions close over.
type hooksThread struct {
	w                                                          *esmWorker
	lock, syncCommPort, exit                                   js.Value
	errorHandler, exitFn, beforeExitFn, checkFn, handleMessage js.Value
	hooks, immediate                                           js.Value
	// unsettled is unsettledResponsePorts, the ports of the requests whose hook has not settled: a
	// Map of each port to itself.
	unsettled js.Value
}

func (m *mod) esmWorkerExports() (js.Value, error) {
	r := m.r
	w := &esmWorker{m: m, f: newFrames(r, esmWorkerScript)}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return js.Value{}, err
	}
	mods := map[string]js.Value{}
	for _, id := range []string{"internal/assert", "timers", "internal/process/execution", "util/types",
		"internal/worker/io", "internal/modules/esm/shared_constants", "internal/modules/esm/utils", "internal/buffer"} {
		if mods[id], err = builtin.Require(r, id); err != nil {
			return js.Value{}, err
		}
	}
	w.assert = mods["internal/assert"]
	if w.process, err = require.Require(r, "process"); err != nil {
		return js.Value{}, err
	}
	if w.errorsBinding, err = builtin.Binding(r, "errors"); err != nil {
		return js.Value{}, err
	}
	for _, p := range []struct {
		dst  *js.Value
		from js.Value
		name string
	}{
		{&w.atomicsAdd, prim, "AtomicsAdd"},
		{&w.atomicsNotify, prim, "AtomicsNotify"},
		{&w.int32Array, prim, "Int32Array"},
		{&w.promiseThen, prim, "PromisePrototypeThen"},
		{&w.reflectApply, prim, "ReflectApply"},
		{&w.setImmediate, mods["timers"], "setImmediate"},
		{&w.clearImmediate, mods["timers"], "clearImmediate"},
		{&w.hasCaptureCallback, mods["internal/process/execution"], "hasUncaughtExceptionCaptureCallback"},
		{&w.receiveMessageOnPort, mods["internal/worker/io"], "receiveMessageOnPort"},
		{&w.notification, mods["internal/modules/esm/shared_constants"], "WORKER_TO_MAIN_THREAD_NOTIFICATION"},
		{&w.initializeHooks, mods["internal/modules/esm/utils"], "initializeHooks"},
		{&w.isMarkedAsUntransferable, mods["internal/buffer"], "isMarkedAsUntransferable"},
	} {
		if *p.dst, err = p.from.Get(p.name); err != nil {
			return js.Value{}, err
		}
	}
	if w.setupFn, err = goutil.Function(r, "setupModuleWorker", 2, w.setupModuleWorker); err != nil {
		return js.Value{}, err
	}
	return w.setupFn, nil
}

// setupModuleWorker is setupModuleWorker(workerData, syncCommPort): the hooks thread run over the
// lock workerData holds and the port the main thread's synchronous requests come on.
func (w *esmWorker) setupModuleWorker(c js.FunctionCall) (out js.Value, err error) {
	const fn = "setupModuleWorker"
	r := w.m.r
	workerData, port := c.Argument(0), c.Argument(1)
	err = w.f.Method(fn, 240, 42, c.This, w.setupFn, func() error {
		buf, err := goutil.Get(r, workerData, w.m.str("lock"))
		if err != nil {
			return err
		}
		w.f.At(fn, 240, 16)
		lock, err := r.New(w.int32Array, buf)
		if err != nil {
			return err
		}
		unsettled, err := r.NewMap()
		if err != nil {
			return err
		}
		t := &hooksThread{w: w, lock: lock.Keep(), syncCommPort: port.Keep(), unsettled: unsettled.Keep(),
			hooks: w.m.undefined, immediate: w.m.undefined}
		if t.errorHandler, err = goutil.Function(r, "errorHandler", 1, t.onError); err != nil {
			return err
		}
		t.errorHandler = t.errorHandler.Keep()
		w.f.At(fn, 262, 5)
		p, err := t.customizedModuleWorker()
		if err != nil {
			return err
		}
		w.f.At(fn, 261, 10)
		out, err = r.Call(w.promiseThen, js.Value{}, p, w.m.undefined, t.errorHandler)
		return err
	})
	return out, err
}

// customizedModuleWorker is the async customizedModuleWorker(lock, syncCommPort, errorHandler): the
// thread's hooks initialized, the main thread told how that went, and the thread made to answer.
func (t *hooksThread) customizedModuleWorker() (js.Value, error) {
	const fn = "customizedModuleWorker"
	w, r := t.w, t.w.m.r
	return w.m.callAsync(w.f.Site(fn, 98, 13), js.Value{}, js.Value{}, func(a asyncCall) error {
		var err error
		if t.checkFn, err = goutil.Function(r, "checkForMessages", 0, t.checkForMessages); err != nil {
			return err
		}
		if t.handleMessage, err = goutil.AsyncFunction(r, "handleMessage", 1, t.handleMessageJS); err != nil {
			return err
		}
		t.checkFn, t.handleMessage = t.checkFn.Keep(), t.handleMessage.Keep()
		exit, err := goutil.Destructure(r, w.process, "exit", "process")
		if err != nil {
			return err
		}
		t.exit = exit.Keep()
		if t.exitFn, err = goutil.Function(r, "", 1, t.exitJS); err != nil {
			return err
		}
		t.exitFn = t.exitFn.Keep()
		w.f.At(fn, 99, 13)
		if err := goutil.Set(r, w.process, w.m.str("exit"), t.exitFn); err != nil {
			return err
		}
		initialized := func(ok bool, v js.Value) error {
			var initErr js.Value
			if ok {
				t.hooks = v.Keep()
			} else {
				initErr = v
			}
			w.f.At(fn, 118, 16)
			if _, err := w.m.invoke(t.syncCommPort, "on", "syncCommPort.on", w.m.str("message"), t.handleMessage); err != nil {
				return err
			}
			line, status := 123, "success"
			if !ok {
				line, status = 121, "error"
			}
			w.f.At(fn, line, 30)
			msg, err := w.wrapMessage(status, initErr)
			if err != nil {
				return err
			}
			w.f.At(fn, line, 18)
			if _, err := w.m.invoke(t.syncCommPort, "postMessage", "syncCommPort.postMessage", msg); err != nil {
				return err
			}
			if err := t.notify(fn, 127, 3); err != nil {
				return err
			}
			w.f.At(fn, 147, 11)
			if t.beforeExitFn, err = r.NewMethod("", 0, t.beforeExit); err != nil {
				return err
			}
			t.beforeExitFn = t.beforeExitFn.Keep()
			if _, err := w.m.invoke(w.process, "on", "process.on", w.m.str("beforeExit"), t.beforeExitFn); err != nil {
				return err
			}
			return a.ret(w.m.undefined)
		}
		w.f.At(fn, 109, 19)
		hooks, err := r.Call(w.initializeHooks, js.Value{})
		if err != nil {
			thrown, ok := goutil.Thrown(err)
			if !ok {
				return err
			}
			return initialized(false, thrown)
		}
		return a.await(hooks, w.f.Site(fn, 109, 13), js.Value{}, initialized)
	})
}

// wrapMessage is wrapMessage(status, body): the answer posted to the main thread, a body that is an
// object, function or symbol serialized (error_serdes) unless the status is success.
func (w *esmWorker) wrapMessage(status string, body js.Value) (js.Value, error) {
	const fn = "wrapMessage"
	r := w.m.r
	if body == (js.Value{}) {
		body = w.m.undefined
	}
	if status == "success" || body.IsNull() || !(body.IsObject() || body.IsFunction() || body.IsSymbol()) {
		return w.m.object(js.Value{}, "status", status, "body", body)
	}
	serialized, failed := w.m.undefined, w.m.undefined
	err := w.f.In(fn, 67, 32, func() error {
		err := func() error {
			serdes, err := builtin.Require(r, "internal/error_serdes")
			if err != nil {
				return err
			}
			w.f.At(fn, 67, 13)
			serialize, err := goutil.Destructure(r, serdes, "serializeError", "require(...)")
			if err != nil {
				return err
			}
			w.f.At(fn, 68, 18)
			serialized, err = r.Call(serialize, js.Value{}, body)
			return err
		}()
		if _, ok := goutil.Thrown(err); ok {
			serialized, failed = w.m.undefined, r.Bool(true)
			return nil
		}
		return err
	})
	if err != nil {
		return js.Value{}, err
	}
	inner, err := w.m.object(js.Value{}, "serialized", serialized, "serializationFailed", failed)
	if err != nil {
		return js.Value{}, err
	}
	return w.m.object(js.Value{}, "status", status, "body", inner)
}

// notify is AtomicsAdd(lock, WORKER_TO_MAIN_THREAD_NOTIFICATION, 1) at line:col and
// AtomicsNotify(lock, WORKER_TO_MAIN_THREAD_NOTIFICATION) on the next line: the main thread woken.
func (t *hooksThread) notify(fn string, line, col int) error {
	w, r := t.w, t.w.m.r
	w.f.At(fn, line, col)
	if _, err := r.Call(w.atomicsAdd, js.Value{}, t.lock, w.notification, r.Number(1)); err != nil {
		return err
	}
	w.f.At(fn, line+1, col)
	_, err := r.Call(w.atomicsNotify, js.Value{}, t.lock, w.notification)
	return err
}

// poll is `immediate = setImmediate(checkForMessages).unref()` on line.
func (t *hooksThread) poll(fn string, line int) error {
	w := t.w
	w.f.At(fn, line, 17)
	imm, err := w.m.r.Call(w.setImmediate, js.Value{}, t.checkFn)
	if err != nil {
		return err
	}
	w.f.At(fn, line, 48)
	if imm, err = w.m.invoke(imm, "unref", "setImmediate(...).unref"); err != nil {
		return err
	}
	t.immediate = imm.Keep()
	return nil
}

// clear is clearImmediate(immediate) at line:5.
func (t *hooksThread) clear(fn string, line int) error {
	w := t.w
	w.f.At(fn, line, 5)
	_, err := w.m.r.Call(w.clearImmediate, js.Value{}, t.immediate)
	return err
}

// listen is syncCommPort.on (or .off, off) of handleMessage for 'message' at line:col.
func (t *hooksThread) listen(fn string, line, col int, off bool) error {
	key, src := "on", "syncCommPort.on"
	if off {
		key, src = "off", "syncCommPort.off"
	}
	t.w.f.At(fn, line, col)
	_, err := t.w.m.invoke(t.syncCommPort, key, src, t.w.m.str("message"), t.handleMessage)
	return err
}

// uncaught is process.on (or .off, off) of errorHandler for 'uncaughtException' at line:col.
func (t *hooksThread) uncaught(fn string, line, col int, off bool) error {
	key, src := "on", "process.on"
	if off {
		key, src = "off", "process.off"
	}
	t.w.f.At(fn, line, col)
	_, err := t.w.m.invoke(t.w.process, key, src, t.w.m.str("uncaughtException"), t.errorHandler)
	return err
}

// exitJS is the process.exit the thread puts in place, function(code): the main thread told the
// thread exits, then node's own exit.
func (t *hooksThread) exitJS(c js.FunctionCall) (out js.Value, err error) {
	const fn = "process.exit"
	w, r := t.w, t.w.m.r
	err = w.f.In(fn, 100, 32, func() error {
		code := c.Argument(0)
		if code.IsNullish() {
			w.f.At(fn, 100, 68)
			var err error
			if code, err = goutil.Get(r, w.process, w.m.str("exitCode")); err != nil {
				return err
			}
		}
		w.f.At(fn, 100, 32)
		msg, err := w.wrapMessage("exit", code)
		if err != nil {
			return err
		}
		w.f.At(fn, 100, 20)
		if _, err := w.m.invoke(t.syncCommPort, "postMessage", "syncCommPort.postMessage", msg); err != nil {
			return err
		}
		if err := t.notify(fn, 101, 7); err != nil {
			return err
		}
		w.f.At(fn, 103, 14)
		out, err = r.Call(t.exit, c.This, c.Arguments...)
		return err
	})
	return out, err
}

// checkForMessages is checkForMessages(): itself polled again, and a request waiting on the port
// handled, its rejection the thread's error.
func (t *hooksThread) checkForMessages(c js.FunctionCall) (js.Value, error) {
	const fn = "checkForMessages"
	w, r := t.w, t.w.m.r
	return js.Value{}, w.f.Method(fn, 135, 17, c.This, t.checkFn, func() error {
		if err := t.poll(fn, 135); err != nil {
			return err
		}
		w.f.At(fn, 138, 22)
		response, err := r.Call(w.receiveMessageOnPort, js.Value{}, t.syncCommPort)
		if err != nil || response.IsUndefined() {
			return err
		}
		w.f.At(fn, 141, 51)
		msg, err := goutil.Get(r, response, w.m.str("message"))
		if err != nil {
			return err
		}
		w.f.At(fn, 141, 28)
		p, err := r.Call(t.handleMessage, js.Value{}, msg)
		if err != nil {
			return err
		}
		w.f.At(fn, 141, 7)
		_, err = r.Call(w.promiseThen, js.Value{}, p, w.m.undefined, t.errorHandler)
		return err
	})
}

// beforeExit is the thread's beforeExit listener: each request whose hook never settled answered
// so, the main thread woken, and the thread kept alive to take what comes next.
func (t *hooksThread) beforeExit(c js.FunctionCall) (js.Value, error) {
	const fn = ""
	w, r := t.w, t.w.m.r
	return js.Value{}, w.f.Method(fn, 148, 21, c.This, t.beforeExitFn, func() error {
		var ports []js.Value
		for i := 0; ; {
			port, _, next, ok, err := t.unsettled.MapEntryAt(i)
			if err != nil {
				return err
			}
			if !ok {
				break
			}
			ports, i = append(ports, port), next
		}
		for _, port := range ports {
			w.f.At(fn, 149, 24)
			msg, err := w.wrapMessage("never-settle", js.Value{})
			if err != nil {
				return err
			}
			w.f.At(fn, 149, 12)
			if _, err := w.m.invoke(port, "postMessage", "port.postMessage", msg); err != nil {
				return err
			}
		}
		w.f.At(fn, 151, 28)
		if err := t.unsettled.MapClear(); err != nil {
			return err
		}
		if err := t.notify(fn, 153, 5); err != nil {
			return err
		}
		if err := t.listen(fn, 157, 18, false); err != nil {
			return err
		}
		if err := t.clear(fn, 159); err != nil {
			return err
		}
		w.f.At(fn, 160, 5)
		if _, err := r.Call(t.checkFn, js.Value{}); err != nil {
			return err
		}
		if err := t.clear(fn, 162); err != nil {
			return err
		}
		w.f.At(fn, 164, 5)
		noop, err := r.NewMethod("", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
		if err != nil {
			return err
		}
		_, err = r.Call(w.setImmediate, js.Value{}, noop)
		return err
	})
}

// handleMessageJS is the async handleMessage({ method, args, port }): the hook method called with
// args, and what it settles with posted on port, or on syncCommPort for a synchronous request, whose
// uncaught exceptions meanwhile are the thread's error.
func (t *hooksThread) handleMessageJS(c js.FunctionCall) (js.Value, error) {
	const fn = "handleMessage"
	w, r := t.w, t.w.m.r
	this, message := c.This.Keep(), c.Argument(0).Keep()
	return w.m.callAsync(w.f.Site(fn, 174, 32), this, t.handleMessage, func(a asyncCall) error {
		var parts [3]js.Value
		for i, key := range [...]string{"method", "args", "port"} {
			v, err := goutil.Destructure(r, message, key, "")
			if err != nil {
				return err
			}
			parts[i] = v.Keep()
		}
		method, args, port := parts[0], parts[1], parts[2]
		w.f.At(fn, 179, 24)
		hook, err := goutil.Get(r, t.hooks, method)
		if err != nil {
			return err
		}
		if !hook.IsFunction() {
			w.f.At(fn, 179, 5)
			if _, err := r.Call(w.assert, js.Value{}, r.Bool(false)); err != nil {
				return err
			}
		}
		removeHandler := false
		if port.IsNullish() {
			w.f.At(fn, 180, 26)
			has, err := r.Call(w.hasCaptureCallback, js.Value{})
			if err != nil {
				return err
			}
			if !has.ToBoolean() {
				if err := t.uncaught(fn, 182, 15, false); err != nil {
					return err
				}
				removeHandler = true
			}
		}
		if err := t.listen(fn, 189, 18, true); err != nil {
			return err
		}
		if err := t.clear(fn, 192); err != nil {
			return err
		}
		if err := t.poll(fn, 193); err != nil {
			return err
		}
		reply := port
		if reply.IsNullish() {
			reply = t.syncCommPort
		}
		w.f.At(fn, 195, 28)
		if err := t.unsettled.MapSet(reply, reply); err != nil {
			return err
		}
		settled := func(ok bool, response js.Value) error {
			w.f.At(fn, 205, 28)
			if _, err := t.unsettled.MapDelete(reply); err != nil {
				return err
			}
			if err := t.respond(fn, reply, !ok, response); err != nil {
				thrown, ok := goutil.Thrown(err)
				if !ok {
					return err
				}
				w.f.At(fn, 215, 42)
				msg, err := w.wrapMessage("error", thrown)
				if err != nil {
					return err
				}
				w.f.At(fn, 215, 30)
				if _, err := w.m.invoke(reply, "postMessage", "(port ?? syncCommPort).postMessage", msg); err != nil {
					return err
				}
			}
			if removeHandler {
				if err := t.uncaught(fn, 219, 15, true); err != nil {
					return err
				}
			}
			if err := t.listen(fn, 222, 18, true); err != nil {
				return err
			}
			if err := t.clear(fn, 224); err != nil {
				return err
			}
			if err := t.poll(fn, 225); err != nil {
				return err
			}
			if err := t.notify(fn, 228, 5); err != nil {
				return err
			}
			return a.ret(w.m.undefined)
		}
		w.f.At(fn, 199, 42)
		if hook, err = goutil.Get(r, t.hooks, method); err != nil {
			return err
		}
		w.f.At(fn, 199, 24)
		res, err := r.Call(w.reflectApply, js.Value{}, hook, t.hooks, args)
		if err != nil {
			thrown, ok := goutil.Thrown(err)
			if !ok {
				return err
			}
			return settled(false, thrown)
		}
		return a.await(res, w.f.Site(fn, 199, 18), this, settled)
	})
}

// respond is the try of handleMessage's answer: (port ?? syncCommPort).postMessage of what the hook
// settled with, and the ArrayBuffer of its source transferred.
func (t *hooksThread) respond(fn string, reply js.Value, hasError bool, response js.Value) error {
	w, r := t.w, t.w.m.r
	w.f.At(fn, 209, 30)
	post, err := goutil.Get(r, reply, w.m.str("postMessage"))
	if err != nil {
		return err
	}
	status := "success"
	if hasError {
		status = "error"
	}
	w.f.At(fn, 210, 9)
	msg, err := w.wrapMessage(status, response)
	if err != nil {
		return err
	}
	source := w.m.undefined
	if !response.IsNullish() {
		w.f.At(fn, 211, 49)
		if source, err = goutil.Get(r, response, w.m.str("source")); err != nil {
			return err
		}
	}
	w.f.At(fn, 211, 9)
	transfer, err := t.transferArrayBuffer(hasError, source)
	if err != nil {
		return err
	}
	w.f.At(fn, 209, 30)
	if !post.IsFunction() {
		return r.ThrowTypeError("(port ?? syncCommPort).postMessage is not a function")
	}
	_, err = r.Call(post, reply, msg, transfer)
	return err
}

// transferArrayBuffer is transferArrayBuffer(hasError, source): the transfer list of the
// ArrayBuffer under source, an ArrayBuffer or a view, unless it is marked untransferable.
func (t *hooksThread) transferArrayBuffer(hasError bool, source js.Value) (js.Value, error) {
	w, r := t.w, t.w.m.r
	if hasError || source.IsNullish() {
		return w.m.undefined, nil
	}
	var buf js.Value
	switch class := r.InternalClass(source); {
	case class == "ArrayBuffer" && !r.IsSharedArrayBuffer(source):
		buf = source
	case source.IsArrayBufferView():
		buf, _ = r.ViewBuffer(source)
	}
	if buf == (js.Value{}) {
		return w.m.undefined, nil
	}
	marked, err := r.Call(w.isMarkedAsUntransferable, js.Value{}, buf)
	if err != nil || marked.ToBoolean() {
		return w.m.undefined, err
	}
	return r.NewArray(buf)
}

// onError is errorHandler(err, origin = 'unhandledRejection'): the main thread woken, and err the
// thread's uncaught exception, or what its capture callback takes.
func (t *hooksThread) onError(c js.FunctionCall) (js.Value, error) {
	const fn = "errorHandler"
	w, r := t.w, t.w.m.r
	exception, origin := c.Argument(0), c.Argument(1)
	fromPromise := origin.IsUndefined() || origin.EqualsString("unhandledRejection")
	return js.Value{}, w.f.Method(fn, 248, 5, c.This, t.errorHandler, func() error {
		if err := t.notify(fn, 248, 5); err != nil {
			return err
		}
		if err := t.uncaught(fn, 250, 13, true); err != nil {
			return err
		}
		w.f.At(fn, 251, 9)
		has, err := r.Call(w.hasCaptureCallback, js.Value{})
		if err != nil {
			return err
		}
		if has.ToBoolean() {
			w.f.At(fn, 252, 15)
			_, err := w.m.invoke(w.process, "_fatalException", "process._fatalException", exception)
			return err
		}
		w.f.At(fn, 255, 31)
		_, err = w.m.invoke(w.errorsBinding, "triggerUncaughtException", "internalBinding(...).triggerUncaughtException",
			exception, r.Bool(fromPromise))
		return err
	})
}
