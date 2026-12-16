package eventloop

import (
	"errors"
	"slices"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/promise_hooks (lib/internal/promise_hooks.js) in Go: the promise hooks v8.promiseHooks
// and async_hooks add, the engine's own set to them (setPromiseHooks): the one hook of a kind itself,
// several through a function that runs each.

func init() {
	builtin.RegisterInternal("internal/promise_hooks", loadPromiseHooks)
}

// The kinds of promise hooks, in setPromiseHooks' order.
const (
	phInit = iota
	phBefore
	phAfter
	phSettled
	numPromiseHooks
)

var promiseHookNames = [numPromiseHooks]string{"init", "before", "after", "settled"}

// promiseHooks is internal/promise_hooks' state.
type promiseHooks struct {
	loop   *EventLoop
	h      *asyncHooks
	lists  [numPromiseHooks][]js.Value
	runAll [numPromiseHooks]js.Value // initAll, beforeAll, afterAll and settledAll
}

// promiseHooksOf is the loop's internal/promise_hooks state, made with the module.
func (loop *EventLoop) promiseHooksOf() (*promiseHooks, error) {
	h, err := loop.hooks()
	if err != nil || h.promise != nil {
		return h.promise, err
	}
	if _, err := builtin.Require(loop.vm, "internal/promise_hooks"); err != nil {
		return nil, err
	}
	return h.promise, nil
}

// update is update(): the engine's hooks set to the ones of each kind.
func (p *promiseHooks) update() error {
	var set [numPromiseHooks]js.Value
	for k, list := range p.lists {
		switch {
		case len(list) > 1:
			set[k] = p.runAll[k]
		case len(list) == 1:
			set[k] = list[0]
		}
	}
	return p.h.setPromiseHooks(p.loop.vm, set)
}

// use is onInit(hook) and its kin: hook added to the hooks of kind, and the function that stops it.
func (p *promiseHooks) use(kind int, hook js.Value) (func() error, error) {
	r := p.loop.vm
	if !hook.IsFunction() {
		return nil, nerrors.ArgType(r, promiseHookNames[kind]+"Hook", []string{"function"}, hook)
	}
	if _, async := r.FunctionKind(hook); async {
		return nil, nerrors.ArgType(r, promiseHookNames[kind]+"Hook", []string{"function"}, hook)
	}
	hook = hook.Keep()
	p.lists[kind] = append(p.lists[kind], hook)
	if err := p.update(); err != nil {
		return nil, err
	}
	return func() error {
		i := slices.IndexFunc(p.lists[kind], hook.StrictEquals)
		if i < 0 {
			return nil
		}
		p.lists[kind] = slices.Delete(p.lists[kind], i, i+1)
		return p.update()
	}, nil
}

// create is createHook(hooks): each truthy one added, and the function that stops them all.
func (p *promiseHooks) create(hooks [numPromiseHooks]js.Value) (func() error, error) {
	var stops []func() error
	for k, hook := range hooks {
		if !hook.ToBoolean() {
			continue
		}
		stop, err := p.use(k, hook)
		if err != nil {
			return nil, err
		}
		stops = append(stops, stop)
	}
	return func() error {
		for _, stop := range stops {
			if err := stop(); err != nil {
				return err
			}
		}
		return nil
	}, nil
}

// runHooks is initAll(promise, parent) and the function makeRunHook makes for the other kinds: each
// hook of kind called, then what any threw given to triggerUncaughtException.
func (p *promiseHooks) runHooks(kind int, args []js.Value) error {
	loop, h := p.loop, p.h
	call, throw := ahsRunHook, ahsRunHookThrow
	if kind == phInit {
		call, throw = ahsInitAll, ahsInitAllThrow
	}
	return loop.in(h, call, js.Value{}, func() error {
		var thrown []js.Value
		for _, hook := range slices.Clone(p.lists[kind]) {
			_, err := hook.Call(js.Value{}, args...)
			var ex *js.Exception
			if errors.As(err, &ex) {
				thrown = append(thrown, ex.Value())
			} else if err != nil {
				return err
			}
		}
		if len(thrown) == 0 {
			return nil
		}
		loop.vm.MoveFrame(h.sites[throw])
		for _, e := range thrown {
			if err := loop.TriggerUncaughtException(e, false); err != nil {
				return err
			}
		}
		return nil
	})
}

func loadPromiseHooks(r *js.Runtime, module js.Value) error {
	loop := Get(r)
	if loop == nil {
		return nerrors.Throw(r.NewError("Error", "internal/promise_hooks needs an event loop"))
	}
	h, err := loop.hooks()
	if err != nil {
		return err
	}
	h.makeSites(r)
	p := &promiseHooks{loop: loop, h: h}
	for k := range p.runAll {
		name, length := "", 1
		if k == phInit {
			name, length = "initAll", 2
		}
		f, err := goutil.LentFunction(r, name, length, func(call js.FunctionCall) (js.Value, error) {
			args := call.Arguments
			if len(args) > length {
				args = args[:length]
			}
			return js.Value{}, p.runHooks(k, args)
		})
		if err != nil {
			return err
		}
		p.runAll[k] = f.Keep()
	}
	h.promise = p

	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	// onInit and its kin are arrows makeUseHook makes, and so have no name.
	uses := make([]js.Value, numPromiseHooks)
	for k := range uses {
		f, err := r.NewLentFunction("", func(call js.FunctionCall) (js.Value, error) {
			var stop func() error
			err := loop.in(h, ahsUseHook, js.Value{}, func() (err error) {
				stop, err = p.use(k, call.Argument(0))
				return err
			})
			if err != nil {
				return js.Value{}, err
			}
			return r.NewLentFunction("bound stop", func(js.FunctionCall) (js.Value, error) { return js.Value{}, stop() })
		})
		if err != nil {
			return err
		}
		if err := f.DefineDataProperty("length", r.Number(1), false, false, true); err != nil {
			return err
		}
		uses[k] = f.Keep()
	}
	createHook, err := goutil.LentFunction(r, "createHook", 0, func(call js.FunctionCall) (js.Value, error) {
		hooks := call.Argument(0)
		if hooks.IsNull() {
			return js.Value{}, r.ThrowTypeError("Cannot destructure property 'init' of 'object null' as it is null.")
		}
		var stops []js.Value
		for k, name := range promiseHookNames {
			if hooks.IsUndefined() {
				break
			}
			fn, err := hooks.Get(name)
			if err != nil {
				return js.Value{}, err
			}
			if !fn.ToBoolean() {
				continue
			}
			stop, err := uses[k].Call(js.Value{}, fn)
			if err != nil {
				return js.Value{}, err
			}
			stops = append(stops, stop.Keep())
		}
		return r.NewLentFunction("", func(js.FunctionCall) (js.Value, error) {
			return js.Value{}, loop.in(h, ahsStopHooks, js.Value{}, func() error {
				for _, stop := range stops {
					if _, err := stop.Call(js.Value{}); err != nil {
						return err
					}
				}
				return nil
			})
		})
	})
	if err != nil {
		return err
	}
	if err := exports.Set("createHook", createHook); err != nil {
		return err
	}
	for k, name := range []string{"onInit", "onBefore", "onAfter", "onSettled"} {
		if err := exports.Set(name, uses[k]); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}
