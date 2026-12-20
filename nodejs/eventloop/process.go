package eventloop

import (
	"errors"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// The loop's side of the process object: the exit state behind process._exiting and
// process.exitCode, process.reallyExit, the tick queue's nextTick and runNextTicks
// (process._tickCallback), and node's global uncaught exception handler (process._fatalException,
// lib/internal/process/execution.js) with its capture callback. The process module puts them on
// process where node's bootstrap does.

// Exiting is process._exiting.
func (loop *EventLoop) Exiting() bool { return loop.exiting }

// SetExiting sets process._exiting. nextTick queues nothing while it is true, and its native builtin
// is off.
func (loop *EventLoop) SetExiting(b bool) error {
	if b == loop.exiting {
		return nil
	}
	loop.exiting = b
	return loop.updateTickFastPath()
}

// ExitingAccessor is process._exiting's getter and setter, node's get() and set(value) over the flag.
func (loop *EventLoop) ExitingAccessor() (get, set js.Value, err error) {
	vm := loop.vm
	if get, err = vm.NewMethod("get", 0, func(js.FunctionCall) (js.Value, error) {
		return vm.ToValue(loop.exiting)
	}); err != nil {
		return js.Value{}, js.Value{}, err
	}
	set, err = vm.NewMethod("set", 1, func(call js.FunctionCall) (js.Value, error) {
		return js.Value{}, loop.SetExiting(call.Argument(0).ToBoolean())
	})
	return get, set, err
}

// ProcessExitCode is process.exitCode, has false when it is undefined.
func (loop *EventLoop) ProcessExitCode() (code int, has bool) { return loop.exitCode, loop.hasExitCode }

// SetProcessExitCode sets process.exitCode, to undefined when has is false.
func (loop *EventLoop) SetProcessExitCode(code int, has bool) {
	loop.exitCode, loop.hasExitCode = code, has
}

// ReallyExit is process.reallyExit(code): the process ends, and nothing after it runs, not even a
// finally block. The returned error unwinds every JS frame.
func (loop *EventLoop) ReallyExit(code int) error {
	loop.fatal = &ExitError{Code: code}
	return &js.EngineError{Err: loop.fatal}
}

// NextTick is the tick queue's nextTick, process.nextTick.
func (loop *EventLoop) NextTick() (js.Value, error) { return loop.nextTick, nil }

// QueueTick is process.nextTick(cb, ...args) from Go, cb a function.
func (loop *EventLoop) QueueTick(cb js.Value, args ...js.Value) error {
	if loop.exiting && loop.process.IsObject() {
		return nil
	}
	if err := loop.vm.QueueCallback(loop.ticks, cb, args...); err != nil {
		return err
	}
	return loop.tickQueued(loop.process)
}

// installNextTick makes the nextTick queue and process.nextTick(callback, ...args) (node's
// lib/internal/process/task_queues.js): a call of callback with args queued under the current
// async context frame, run by the next checkpoint before the microtasks; nothing while the process
// is exiting. It is a plain function, as node's is; its native builtin queues a call with no
// arguments in machine code.
func (loop *EventLoop) installNextTick() error {
	vm := loop.vm
	ticks, err := vm.NewCallbackQueue()
	if err != nil {
		return err
	}
	loop.ticks = ticks.Keep()
	const taskQueues = "node:internal/process/task_queues"
	site := func(line, column int) js.FrameSite {
		return vm.FrameSite("processTicksAndRejections", taskQueues, line, column)
	}
	loop.tickSites = []js.FrameSite{site(85, 11), site(89, 21), site(90, 21), site(91, 21), site(92, 21), site(93, 22)}
	loop.microtaskSite, loop.rejectionSite = site(105, 5), site(106, 32)
	loop.nextTicksSites = [2]js.FrameSite{vm.FrameSite("runNextTicks", taskQueues, 65, 5), vm.FrameSite("runNextTicks", taskQueues, 69, 3)}
	nextTick, err := vm.NewLentConstructor("nextTick", func(call js.FunctionCall) (js.Value, error) {
		cb := call.Argument(0)
		if err := nerrors.ValidateFunction(vm, cb, "callback"); err != nil {
			return js.Value{}, err
		}
		if loop.exiting && loop.process.IsObject() {
			return js.Value{}, nil
		}
		var args []js.Value
		if len(call.Arguments) > 1 {
			args = call.Arguments[1:]
		}
		if err := vm.QueueCallback(loop.ticks, cb, args...); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, loop.tickQueued(call.This)
	})
	if err != nil {
		return err
	}
	one, err := vm.ToValue(1)
	if err != nil {
		return err
	}
	if err := nextTick.DefineDataProperty("length", one, false, false, true); err != nil {
		return err
	}
	loop.nextTick = nextTick.Keep()
	loop.installTicks()
	return loop.updateTickFastPath()
}

// installQueueMicrotask makes queueMicrotask (node's lib/internal/process/task_queues.js), a Go plain
// function: each callback gets an AsyncResource of type Microtask, destroyed by hand, and a callable
// job (V8's EnqueueMicrotask) runs it in the resource's scope (runMicrotask), its exception an
// uncaught exception.
func (loop *EventLoop) installQueueMicrotask() error {
	vm := loop.vm
	const taskQueues = "node:internal/process/task_queues"
	m := &loop.microtasks
	m.queue = vm.FrameSite("queueMicrotask", taskQueues, 163, 25)
	m.run = vm.FrameSite("runMicrotask", taskQueues, 148, 8)
	m.call = vm.FrameSite("", taskQueues, 151, 7)
	m.destroy = vm.FrameSite("", taskQueues, 153, 12)
	run, err := vm.NewRawMethod("runMicrotask", 0, loop.runMicrotask)
	if err != nil {
		return err
	}
	m.runFn = run.Keep()
	qm, err := vm.NewFastConstructor("queueMicrotask", loop.queueLeanMicrotask, func(c js.RawCall) (js.Raw, error) {
		cb := c.Lend(c.Arg(0))
		if err := nerrors.ValidateFunction(vm, cb, "callback"); err != nil {
			return js.Raw{}, err
		}
		h, err := loop.hooks()
		if err != nil {
			return js.Raw{}, err
		}
		if !h.has(kInit) {
			if err := loop.resourceClass(h); err != nil {
				return js.Raw{}, err
			}
			if err := vm.QueueJobWith(m.runFn, cb); err != nil {
				return js.Raw{}, err
			}
			id, trigger := h.newIDs()
			m.ids = append(m.ids, microtaskIDs{id, trigger})
			return js.Raw{}, nil
		}
		res, err := loop.microtaskResource(h, cb)
		if err != nil {
			return js.Raw{}, err
		}
		return js.Raw{}, vm.QueueJobWith(m.runFn, res)
	})
	if err != nil {
		return err
	}
	one, err := vm.ToValue(1)
	if err != nil {
		return err
	}
	if err := qm.DefineDataProperty("length", one, false, false, true); err != nil {
		return err
	}
	loop.queueMicrotask = qm.Keep()
	vm.SetJobErrorHandler(func(ex js.Value) error { return loop.TriggerUncaughtException(ex, false) })
	return nil
}

// queueLeanMicrotask is queueMicrotask's fast variant, for a callback whose AsyncResource no init
// hook sees: its job queued and its ids taken.
func (loop *EventLoop) queueLeanMicrotask(c js.FastCall) (js.Raw, bool) {
	h, m := loop.async, &loop.microtasks
	cb := c.Arg(0)
	if h == nil || h.resource == nil || !cb.IsFunction() || h.has(kInit) || !loop.vm.TryQueueJobWith(m.runFn, cb) {
		return js.Raw{}, false
	}
	id, trigger := h.newIDs()
	m.ids = append(m.ids, microtaskIDs{id, trigger})
	return js.Raw{}, true
}

// microtasks is queueMicrotask's state: the frames of the AsyncResource it makes and of
// runMicrotask's steps, the job's function, and the resource's options, made at its first call.
//
// With no init hook to see it, the AsyncResource is not made until something asks for it: the
// microtask's ids, taken when it is queued, wait in ids for its job, which runs in the order the jobs
// were queued, and its job's argument is its callback, not a resource. running are those running
// so.
type microtasks struct {
	queue, run, call, destroy js.FrameSite
	runFn, opts               js.Value
	ids                       []microtaskIDs
	head                      int
	running                   []runningMicrotask
}

type microtaskIDs struct{ id, trigger float64 }

// runningMicrotask is a microtask running with no AsyncResource made: its index on the async id
// stack, its ids, callback and context frame (when the resources carry one), and its resource once
// executionAsyncResource made it.
type runningMicrotask struct {
	index               int
	ids                 microtaskIDs
	cb, frame, resource js.Value
}

// resourceClass makes sure async_hooks' AsyncResource is there.
func (loop *EventLoop) resourceClass(h *asyncHooks) error {
	if h.resource != nil {
		return nil
	}
	_, err := builtin.Require(loop.vm, "async_hooks")
	return err
}

// microtaskResource is queueMicrotask's new AsyncResource('Microtask', { requireManualDestroy: true })
// with callback its callback.
func (loop *EventLoop) microtaskResource(h *asyncHooks, cb js.Value) (js.Value, error) {
	r, m := loop.vm, &loop.microtasks
	if err := loop.resourceClass(h); err != nil {
		return js.Value{}, err
	}
	if m.opts.IsUndefined() {
		opts, err := newObject(r, "requireManualDestroy", true)
		if err != nil {
			return js.Value{}, err
		}
		m.opts = opts.Keep()
	}
	typ, err := r.ToValue("Microtask")
	if err != nil {
		return js.Value{}, err
	}
	var res js.Value
	if err := r.InFrame(m.queue, js.Value{}, func() (err error) {
		res, err = r.New(h.resource.ctor, typ, m.opts)
		return err
	}); err != nil {
		return js.Value{}, err
	}
	return res, res.Set("callback", cb)
}

// runMicrotask is the job of a callback queueMicrotask queued, its argument the callback's resource,
// or the callback when the resource was not made: this.runInAsyncScope(() => { const callback =
// this.callback; try { callback(); } finally { this.emitDestroy(); } }), on the resource.
func (loop *EventLoop) runMicrotask(c js.RawCall) (js.Raw, error) {
	r, m, h := loop.vm, &loop.microtasks, loop.async
	arg := c.Arg(0)
	if !arg.IsFunction() {
		return js.Raw{}, loop.runResourceMicrotask(h, c.Lend(arg))
	}
	ids := m.ids[m.head]
	if m.head++; m.head == len(m.ids) {
		m.ids, m.head = m.ids[:0], 0
	}
	if f := h.fields.Uint32s(); len(f) > kAfter && f[kBefore] == 0 && f[kAfter] == 0 && h.resource.builtins(r) {
		return js.Raw{}, loop.runLeanMicrotask(c, h, ids, arg)
	}
	frame, err := r.ContinuationData()
	if err != nil {
		return js.Raw{}, err
	}
	res, err := loop.madeMicrotaskResource(h, ids, c.Lend(arg), frame)
	if err != nil {
		return js.Raw{}, err
	}
	return js.Raw{}, loop.runResourceMicrotask(h, res)
}

// runResourceMicrotask is runMicrotask on the callback's resource res.
func (loop *EventLoop) runResourceMicrotask(h *asyncHooks, res js.Value) error {
	r, m := loop.vm, &loop.microtasks
	return r.InFrame(m.run, res, func() error {
		runIn, err := getName(r, res, "runInAsyncScope")
		if err != nil {
			return err
		}
		if runIn.StrictEquals(h.resource.runIn) {
			_, err = loop.runInScope(h, res, func() (js.Value, error) { return js.Value{}, loop.microtaskBody(res) })
			return err
		}
		if !runIn.IsFunction() {
			return r.ThrowTypeError("this.runInAsyncScope is not a function")
		}
		kept := res.Keep() // the arrow may outlive this call
		arrow, err := r.NewLentMethod("", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, loop.microtaskBody(kept) })
		if err != nil {
			return err
		}
		_, err = runIn.Call(kept, arrow)
		return err
	})
}

// runLeanMicrotask is runMicrotask on a resource not made, with no before or after hook and
// AsyncResource's own runInAsyncScope and emitDestroy to run: their frames and async context around
// the callback, then the resource's emitDestroy if executionAsyncResource made it, else the
// builtin's work.
func (loop *EventLoop) runLeanMicrotask(c js.RawCall, h *asyncHooks, ids microtaskIDs, cb js.Raw) error {
	r, m, rc := loop.vm, &loop.microtasks, h.resource
	var frame js.Value
	if rc.frames {
		var err error
		if frame, err = r.ContinuationData(); err != nil {
			return err
		}
	}
	stand := rc.stand.Raw()
	c.EnterFrame(m.run, stand)
	c.EnterFrame(h.sites[ahsRunApply], stand)
	if err := h.push(r, ids.id, ids.trigger, js.Value{}); err != nil {
		return err
	}
	n := len(m.running)
	m.running = append(m.running, runningMicrotask{index: int(h.fields.Uint32(kStackLength)) - 1, ids: ids, cb: c.Lend(cb), frame: frame})
	c.EnterFrame(m.call, js.Raw{})
	_, err := c.Call(cb, js.Raw{})
	r.MoveFrame(m.destroy)
	if res := m.running[n].resource; res.IsObject() {
		if derr := loop.callEmitDestroy(res); derr != nil {
			err = derr
		}
	} else if h.has(kDestroy) {
		if derr := loop.EmitDestroy(ids.id); derr != nil {
			err = derr
		}
	}
	c.LeaveFrame()
	m.running = m.running[:n]
	if h.has(kStackLength) {
		if _, perr := loop.popAsyncContext(ids.id); perr != nil {
			return perr
		}
	}
	c.LeaveFrame()
	c.LeaveFrame()
	return err
}

// madeMicrotaskResource is the AsyncResource queueMicrotask would have made for callback cb with
// ids, in context frame frame, made now.
func (loop *EventLoop) madeMicrotaskResource(h *asyncHooks, ids microtaskIDs, cb, frame js.Value) (js.Value, error) {
	r, rc := loop.vm, h.resource
	res, err := r.NewObjectWithPrototype(rc.proto)
	if err != nil {
		return js.Value{}, err
	}
	if !rc.frames {
		frame = js.Value{}
	}
	if err := res.SetKeyValue(rc.contextFrame, frame); err != nil {
		return js.Value{}, err
	}
	if err := res.SetKeyValue(h.js.asyncID, r.Number(ids.id)); err != nil {
		return js.Value{}, err
	}
	if err := res.SetKeyValue(h.js.triggerID, r.Number(ids.trigger)); err != nil {
		return js.Value{}, err
	}
	return res, res.Set("callback", cb)
}

// microtaskResourceAt is the resource of the microtask running at index on the async id stack with
// none made, made now; ok is false when none runs there.
func (loop *EventLoop) microtaskResourceAt(h *asyncHooks, index int) (res js.Value, ok bool, err error) {
	m := &loop.microtasks
	for i := len(m.running) - 1; i >= 0; i-- {
		run := &m.running[i]
		if run.index != index {
			continue
		}
		if !run.resource.IsObject() {
			res, err := loop.madeMicrotaskResource(h, run.ids, run.cb, run.frame)
			if err != nil {
				return js.Value{}, true, err
			}
			m.running[i].resource = res.Keep()
		}
		return m.running[i].resource, true, nil
	}
	return js.Value{}, false, nil
}

// callEmitDestroy is res.emitDestroy().
func (loop *EventLoop) callEmitDestroy(res js.Value) error {
	destroy, err := res.Get("emitDestroy")
	if err != nil {
		return err
	}
	if !destroy.IsFunction() {
		return loop.vm.ThrowTypeError("this.emitDestroy is not a function")
	}
	_, err = destroy.Call(res)
	return err
}

// microtaskBody is runMicrotask's arrow on the resource res.
func (loop *EventLoop) microtaskBody(res js.Value) error {
	r, m := loop.vm, &loop.microtasks
	return r.InFrame(m.call, js.Value{}, func() error {
		cb, err := res.Get("callback")
		if err != nil {
			return err
		}
		if !cb.IsFunction() {
			err = r.ThrowTypeError("callback is not a function")
		} else {
			_, err = cb.Call(js.Value{})
		}
		r.MoveFrame(m.destroy)
		if derr := loop.callEmitDestroy(res); derr != nil {
			return derr
		}
		return err
	})
}

// RunNextTicks is node's runNextTicks (process._tickCallback): the microtasks when no tick is queued,
// then the ticks and the rejections to report.
func (loop *EventLoop) RunNextTicks() error { return loop.checkpoint() }

// SetUncaughtExceptionCaptureCallback is process.setUncaughtExceptionCaptureCallback(fn): fn, or null
// to clear it, takes every uncaught exception in place of 'uncaughtException'.
func (loop *EventLoop) SetUncaughtExceptionCaptureCallback(fn js.Value) error {
	vm := loop.vm
	if fn.IsNull() {
		loop.captureFn = js.Value{}
		return nil
	}
	if !fn.IsFunction() {
		return nerrors.ArgType(vm, "fn", []string{"Function", "null"}, fn)
	}
	if loop.captureFn.IsFunction() {
		return nerrors.Coded(vm, "Error", "ERR_UNCAUGHT_EXCEPTION_CAPTURE_ALREADY_SET",
			"`process.setupUncaughtExceptionCapture()` was called while a capture callback was already active")
	}
	loop.captureFn = fn
	return nil
}

// HasUncaughtExceptionCaptureCallback is process.hasUncaughtExceptionCaptureCallback().
func (loop *EventLoop) HasUncaughtExceptionCaptureCallback() bool { return loop.captureFn.IsFunction() }

// OnGlobalUncaughtException is node's global uncaught exception handler, process._fatalException:
// 'uncaughtExceptionMonitor', then the capture callback or 'uncaughtException'. Unhandled, it emits
// 'exit' with code 1 and reports false; handled, it keeps the next immediate cycle from being empty
// so the ticks left behind run. It runs in the frame of node's, process._fatalException.
func (loop *EventLoop) OnGlobalUncaughtException(er js.Value, fromPromise bool) (handled bool, err error) {
	err = loop.vm.InFrame(loop.executionSite(151, 13), loop.process, func() (err error) {
		handled, err = loop.onGlobalUncaughtException(er, fromPromise)
		return err
	})
	return handled, err
}

// executionSite is the site of a call process._fatalException makes at line:col.
func (loop *EventLoop) executionSite(line, col int) js.FrameSite {
	return loop.vm.FrameSite("_fatalException", "node:internal/process/execution", line, col)
}

func (loop *EventLoop) onGlobalUncaughtException(er js.Value, fromPromise bool) (bool, error) {
	vm := loop.vm
	process := loop.process
	h, err := loop.hooks()
	if err != nil {
		return false, err
	}
	// A constructor that threw may have left its default trigger id set.
	h.setDefaultTrigger(-1)
	kind := "uncaughtException"
	if fromPromise {
		kind = "unhandledRejection"
	}
	emit := func(event string, args ...js.Value) (bool, error) {
		f, err := process.Get("emit")
		if err != nil {
			return false, err
		}
		ev, err := vm.ToValue(event)
		if err != nil {
			return false, err
		}
		v, err := vm.Call(f, process, append([]js.Value{ev}, args...)...)
		return v.ToBoolean(), err
	}
	k, err := vm.ToValue(kind)
	if err != nil {
		return false, err
	}
	if _, err := emit("uncaughtExceptionMonitor", er, k); err != nil {
		return false, err
	}
	if loop.captureFn.IsFunction() {
		vm.MoveFrame(loop.executionSite(153, 29))
		if _, err := vm.Call(loop.captureFn, js.Value{}, er); err != nil {
			return false, err
		}
	} else {
		vm.MoveFrame(loop.executionSite(154, 25))
		handled, err := emit("uncaughtException", er, k)
		if err != nil {
			return false, err
		}
		if !handled {
			vm.MoveFrame(loop.executionSite(161, 19))
			if !loop.Exiting() {
				// Nothing to be done about an exception from these at this point.
				if err := loop.SetExiting(true); err != nil {
					return false, err
				}
				loop.exitCode, loop.hasExitCode = 1, true
				code, err := vm.ToValue(1)
				if err != nil {
					return false, err
				}
				if _, err := emit("exit", code); err != nil {
					var ex *js.Exception
					if !errors.As(err, &ex) { // process.exit() in a listener still ends the process
						return false, err
					}
				}
			}
			return false, nil
		}
	}
	noop, err := vm.NewFunction("noop", func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	if err != nil {
		return false, err
	}
	vm.MoveFrame(loop.executionSite(171, 23))
	if _, err = loop.tl.newImmediate(noop, js.Value{}, &loop.tl.sites.setImmediateNew); err != nil {
		return false, err
	}
	// The contexts the exception left are done: their after hooks run, and the stack empties.
	if h.has(kAfter) {
		vm.MoveFrame(loop.fatalAfterSite)
		if err := func() error {
			for {
				if id := h.executionID(); id == 0 {
					if _, err := loop.popAsyncContext(0); err != nil {
						return err
					}
				} else if err := loop.emitAfterScript(h, vm.Number(id)); err != nil {
					return err
				}
				if !h.has(kStackLength) {
					return nil
				}
			}
		}(); err != nil {
			return false, err
		}
	}
	return true, h.clearStack(vm)
}
