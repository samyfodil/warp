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
	run, err := vm.NewLentMethod("runMicrotask", 0, loop.runMicrotask)
	if err != nil {
		return err
	}
	m.runFn = run.Keep()
	qm, err := vm.NewLentConstructor("queueMicrotask", func(call js.FunctionCall) (js.Value, error) {
		cb := call.Argument(0)
		if err := nerrors.ValidateFunction(vm, cb, "callback"); err != nil {
			return js.Value{}, err
		}
		res, err := loop.microtaskResource(cb)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, vm.QueueJobWith(m.runFn, res)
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

// microtasks is queueMicrotask's state: the frames of the AsyncResource it makes and of
// runMicrotask's steps, the job's function, and the resource's options, made at its first call.
type microtasks struct {
	queue, run, call, destroy js.FrameSite
	runFn, opts               js.Value
}

// microtaskResource is queueMicrotask's new AsyncResource('Microtask', { requireManualDestroy: true })
// with callback its callback.
func (loop *EventLoop) microtaskResource(cb js.Value) (js.Value, error) {
	r, m := loop.vm, &loop.microtasks
	h, err := loop.hooks()
	if err != nil {
		return js.Value{}, err
	}
	if h.resource == nil {
		if _, err := builtin.Require(r, "async_hooks"); err != nil {
			return js.Value{}, err
		}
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

// runMicrotask is the job of a callback queueMicrotask queued, its resource the argument:
// this.runInAsyncScope(() => { const callback = this.callback; try { callback(); } finally {
// this.emitDestroy(); } }), on the resource.
func (loop *EventLoop) runMicrotask(call js.FunctionCall) (js.Value, error) {
	r, m, h := loop.vm, &loop.microtasks, loop.async
	res := call.Argument(0)
	return js.Value{}, r.InFrame(m.run, res, func() error {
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
		res = res.Keep() // the arrow may outlive this call
		arrow, err := r.NewLentMethod("", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, loop.microtaskBody(res) })
		if err != nil {
			return err
		}
		_, err = runIn.Call(res, arrow)
		return err
	})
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
		destroy, derr := res.Get("emitDestroy")
		if derr == nil {
			if !destroy.IsFunction() {
				derr = r.ThrowTypeError("this.emitDestroy is not a function")
			} else {
				_, derr = destroy.Call(res)
			}
		}
		if derr != nil {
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
// so the ticks left behind run.
func (loop *EventLoop) OnGlobalUncaughtException(er js.Value, fromPromise bool) (bool, error) {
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
		if _, err := vm.Call(loop.captureFn, js.Value{}, er); err != nil {
			return false, err
		}
	} else if handled, err := emit("uncaughtException", er, k); err != nil {
		return false, err
	} else if !handled {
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
	noop, err := vm.NewFunction("noop", func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	if err != nil {
		return false, err
	}
	if _, err = loop.tl.newImmediate(noop, js.Value{}, &loop.tl.sites.setImmediateNew); err != nil {
		return false, err
	}
	// The contexts the exception left are done: their after hooks run, and the stack empties.
	if h.has(kAfter) {
		if err := vm.InFrame(loop.fatalAfterSite, process, func() error {
			for {
				if id := h.idFields.Float64(kExecutionAsyncId); id == 0 {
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
		}); err != nil {
			return false, err
		}
	}
	return true, h.clearStack(vm)
}
