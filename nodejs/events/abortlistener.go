package events

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// node's lib/internal/events/abort_listener.js: addAbortListener, one function per runtime, which
// events exports and node's lib requires as internal/events/abort_listener. It runs in node's
// frames, so what it throws shows node's stack.

const abortScript = "node:internal/events/abort_listener"

type abortListenerKey struct{}

type abortListener struct {
	r                *js.Runtime
	f                *goutil.Frames
	fn, dispose, run js.Value
}

func abortListenerOf(r *js.Runtime) (*abortListener, error) {
	if a, ok := r.Data(abortListenerKey{}).(*abortListener); ok {
		return a, nil
	}
	a := &abortListener{r: r, f: goutil.NewFrames(r, abortScript)}
	if err := r.Unscoped(a.init); err != nil {
		return nil, err
	}
	r.SetData(abortListenerKey{}, a)
	return a, nil
}

// init makes the listener's functions.
func (a *abortListener) init() error {
	r := a.r
	var err error
	if a.fn, err = goutil.Function(r, "addAbortListener", 2, a.add); err != nil {
		return err
	}
	// [Symbol.dispose] calls removeEventListener when there is one: (signal, listener) are bound
	// ahead, undefined when the signal was already aborted.
	if a.dispose, err = r.NewMethod("", 0, func(call js.FunctionCall) (js.Value, error) {
		signal := call.Argument(0)
		return js.Value{}, a.f.Method("[Symbol.dispose]", 46, 7, call.This, js.Value{}, func() error {
			if signal.IsUndefined() {
				return nil
			}
			return a.f.In("removeEventListener", 40, 14, func() error {
				remove, err := goutil.Get(r, signal, a.val("removeEventListener"))
				if err != nil {
					return err
				}
				if !remove.IsFunction() {
					return r.ThrowTypeError("signal.removeEventListener is not a function")
				}
				_, err = remove.Call(signal, a.val("abort"), call.Argument(1))
				return err
			})
		})
	}); err != nil {
		return err
	}
	// run is () => listener(), with listener bound ahead.
	if a.run, err = r.NewMethod("", 0, func(call js.FunctionCall) (js.Value, error) {
		listener := call.Argument(0)
		return js.Value{}, a.f.In("", 34, 26, func() error {
			if !listener.IsFunction() {
				return r.ThrowTypeError("listener is not a function")
			}
			_, err := listener.Call(js.Value{})
			return err
		})
	}); err != nil {
		return err
	}
	return nil
}

func (a *abortListener) val(x any) js.Value {
	v, err := a.r.ToValue(x)
	if err != nil {
		return js.Value{}
	}
	return v
}

func (a *abortListener) internal(id, name string) (js.Value, error) {
	mod, err := builtin.Require(a.r, id)
	if err != nil {
		return js.Value{}, err
	}
	return mod.Get(name)
}

// add is addAbortListener(signal, listener).
func (a *abortListener) add(call js.FunctionCall) (out js.Value, err error) {
	return out, a.f.Method("addAbortListener", 25, 14, call.This, a.fn, func() error {
		out, err = a.addBody(call.Argument(0), call.Argument(1))
		return err
	})
}

func (a *abortListener) at(line, col int) { a.f.At("addAbortListener", line, col) }

func (a *abortListener) addBody(signal, listener js.Value) (js.Value, error) {
	r := a.r
	if signal.IsUndefined() {
		a.at(26, 11)
		return js.Value{}, errors.ArgType(r, "signal", []string{"AbortSignal"}, signal)
	}
	a.at(28, 3)
	if err := errors.ValidateAbortSignal(r, signal, "signal"); err != nil {
		return js.Value{}, err
	}
	a.at(29, 3)
	if err := errors.ValidateFunction(r, listener, "listener"); err != nil {
		return js.Value{}, err
	}
	a.at(32, 14)
	aborted, err := goutil.Get(r, signal, a.val("aborted"))
	if err != nil {
		return js.Value{}, err
	}
	removeSignal, removeListener := js.Value{}, js.Value{}
	if aborted.ToBoolean() {
		a.at(33, 24)
		queueMicrotask, err := a.internal("internal/process/task_queues", "queueMicrotask")
		if err != nil {
			return js.Value{}, err
		}
		run, err := r.Bind(a.run, 0, listener)
		if err != nil {
			return js.Value{}, err
		}
		a.at(34, 5)
		if _, err := queueMicrotask.Call(js.Value{}, run); err != nil {
			return js.Value{}, err
		}
	} else {
		a.at(36, 32)
		resist, err := a.internal("internal/event_target", "kResistStopPropagation")
		if err != nil {
			return js.Value{}, err
		}
		opts, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := opts.SetPrototype(a.val(nil)); err != nil {
			return js.Value{}, err
		}
		if err := opts.Set("once", true); err != nil {
			return js.Value{}, err
		}
		if err := opts.SetKey(resist, a.val(true)); err != nil {
			return js.Value{}, err
		}
		a.at(38, 12)
		add, err := goutil.Get(r, signal, a.val("addEventListener"))
		if err != nil {
			return js.Value{}, err
		}
		if !add.IsFunction() {
			return js.Value{}, r.ThrowTypeError("signal.addEventListener is not a function")
		}
		if _, err := add.Call(signal, a.val("abort"), listener, opts); err != nil {
			return js.Value{}, err
		}
		removeSignal, removeListener = signal, listener
	}
	disposable, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := disposable.SetPrototype(a.val(nil)); err != nil {
		return js.Value{}, err
	}
	dispose, err := r.Bind(a.dispose, 0, removeSignal, removeListener)
	if err != nil {
		return js.Value{}, err
	}
	if err := dispose.DefineDataProperty("name", a.val("[Symbol.dispose]"), false, false, true); err != nil {
		return js.Value{}, err
	}
	sym, err := r.Symbol("dispose")
	if err != nil {
		return js.Value{}, err
	}
	return disposable, disposable.SetKey(sym, dispose)
}

func loadAbortListener(r *js.Runtime, module js.Value) error {
	a, err := abortListenerOf(r)
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := exports.SetPrototype(a.val(nil)); err != nil {
		return err
	}
	if err := exports.Set("addAbortListener", a.fn); err != nil {
		return err
	}
	return module.Set("exports", exports)
}

func init() {
	builtin.RegisterInternal("internal/events/abort_listener", loadAbortListener)
}
