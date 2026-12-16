package eventloop

import (
	"math"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// async_hooks (lib/async_hooks.js) in Go: AsyncHook and createHook over internal/async_hooks, and
// AsyncResource, whose scope a callback runs in with the resource's async ids and context frame.

func init() {
	builtin.RegisterInternal("async_hooks", loadAsyncHooks)
}

// apply is ReflectApply(fn, this, args), its TypeError for an fn that is not callable the engine's.
func apply(r *js.Runtime, fn, this js.Value, args []js.Value) (js.Value, error) {
	if fn.IsFunction() {
		return fn.Call(this, args...)
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return js.Value{}, err
	}
	reflectApply, err := prim.Get("ReflectApply")
	if err != nil {
		return js.Value{}, err
	}
	list, err := r.NewArray(args...)
	if err != nil {
		return js.Value{}, err
	}
	return reflectApply.Call(js.Value{}, fn, this, list)
}

// applyRest is apply of fn on the raw call c's arguments from the i-th on.
func applyRest(r *js.Runtime, c js.RawCall, fn js.Raw, this js.Value, i int) (js.Raw, error) {
	if !fn.IsFunction() {
		var args []js.Value
		for ; i < c.Len(); i++ {
			args = append(args, c.Lend(c.Arg(i)))
		}
		v, err := apply(r, c.Lend(fn), this, args)
		return v.Raw(), err
	}
	var buf [6]js.Raw
	args := buf[:0]
	for ; i < c.Len(); i++ {
		args = append(args, c.Arg(i))
	}
	return c.Call(fn, this.Raw(), args...)
}

// getName is strict-mode o[name]: reading off undefined or null throws V8's TypeError.
func getName(r *js.Runtime, o js.Value, name string) (js.Value, error) {
	if o.IsNullish() {
		return js.Value{}, r.ThrowTypeError("Cannot read properties of %s (reading '%s')", o.String(), name)
	}
	return o.Get(name)
}

// getProp is getName for key.
func getProp(r *js.Runtime, o js.Value, key js.PropKey) (js.Value, error) {
	if o.IsNullish() {
		return js.Value{}, r.ThrowTypeError("Cannot read properties of %s (reading '%s')", o.String(), key.Name())
	}
	return o.GetProp(key)
}

// resourceClass is async_hooks' AsyncResource for the Go code that makes and runs one
// (queueMicrotask's): the class, its prototype and the methods it has there, their keys, its context
// frame symbol, whether async context frames are on, and an instance that names the frames of one
// not made yet.
type resourceClass struct {
	ctor, proto, runIn, emitDestroy js.Value
	runInKey, emitDestroyKey        js.PropKey
	contextFrame, stand             js.Value
	frames                          bool
}

// builtins reports whether the prototype's runInAsyncScope and emitDestroy are still its own, read
// where reading them runs no code (false where it would): then an instance whose own properties are
// the constructor's runs them.
func (rc *resourceClass) builtins(r *js.Runtime) bool {
	proto := rc.proto.Raw()
	runIn, ok := r.DataProperty(proto, rc.runInKey)
	if !ok || !runIn.SameObject(rc.runIn.Raw()) {
		return false
	}
	destroy, ok := r.DataProperty(proto, rc.emitDestroyKey)
	return ok && destroy.SameObject(rc.emitDestroy.Raw())
}

// runInScope is AsyncResource's runInAsyncScope on this with body for its ReflectApply: this's
// context pushed and the before hooks, its context frame current, body, then the after hooks and the
// context popped whatever body did.
func (loop *EventLoop) runInScope(h *asyncHooks, this js.Value, body func() (js.Value, error)) (js.Value, error) {
	r, j, rc := loop.vm, h.js, h.resource
	id, err := goutil.Get(r, this, j.asyncID)
	if err != nil {
		return js.Value{}, err
	}
	trigger, err := this.GetKey(j.triggerID)
	if err != nil {
		return js.Value{}, err
	}
	if err := loop.in(h, ahsRunBefore, this, func() error { return loop.emitBeforeScript(h, id, trigger, this) }); err != nil {
		return js.Value{}, err
	}
	frame, err := this.GetKey(rc.contextFrame)
	if err != nil {
		return js.Value{}, err
	}
	var prior js.Value
	if rc.frames {
		if prior, err = r.ContinuationData(); err != nil {
			return js.Value{}, err
		}
		r.SetContinuationData(frame)
	}
	res, err := loop.inV(h, ahsRunApply, this, body)
	if rc.frames {
		r.SetContinuationData(prior)
	}
	if h.has(kStackLength) {
		if aerr := loop.in(h, ahsRunAfter, this, func() error { return loop.emitAfterScript(h, id) }); aerr != nil {
			return js.Value{}, aerr
		}
	}
	return res, err
}

// rest is the arguments from i on.
func rest(call js.FunctionCall, i int) []js.Value {
	if len(call.Arguments) > i {
		return call.Arguments[i:]
	}
	return nil
}

func loadAsyncHooks(r *js.Runtime, module js.Value) error {
	loop := Get(r)
	if loop == nil {
		return nerrors.Throw(r.NewError("Error", "async_hooks needs an event loop"))
	}
	h, err := loop.jsHooksOf()
	if err != nil {
		return err
	}
	j := h.js
	frames := builtin.OptionValue("--experimental-async-context-frame") == true
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	functionBind, err := prim.Get("FunctionPrototypeBind")
	if err != nil {
		return err
	}
	functionBind = functionBind.Keep()
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	deprecate, err := util.Get("deprecate")
	if err != nil {
		return err
	}
	dep := &boundDeprecation{fn: deprecate.Keep()}
	if dep.msg, err = r.ToValue("The asyncResource property on bound functions is deprecated"); err != nil {
		return err
	}
	if dep.code, err = r.ToValue("DEP0172"); err != nil {
		return err
	}
	dep.msg, dep.code = dep.msg.Keep(), dep.code.Keep()
	contextFrame, err := r.NewSymbol("context_frame")
	if err != nil {
		return err
	}
	contextFrame = contextFrame.Keep()
	destroyedSym, err := r.NewSymbol("destroyed")
	if err != nil {
		return err
	}
	destroyedSym = destroyedSym.Keep()
	var undefined js.Value

	// AsyncHook({ init, before, after, destroy, promiseResolve }).
	asyncHook, err := goutil.Class(r, "AsyncHook", 1, r.NewLentFunction, func(call js.FunctionCall) (js.Value, error) {
		this, fns := call.This, call.Argument(0)
		var cbs [kTotals]js.Value
		if err := loop.in(h, ahsHookCtor, this, func() error {
			switch {
			case fns.IsUndefined():
				return r.ThrowTypeError("Cannot destructure property 'init' of 'undefined' as it is undefined.")
			case fns.IsNull():
				return r.ThrowTypeError("Cannot destructure property 'init' of 'object null' as it is null.")
			}
			for k, name := range hookNames {
				v, err := fns.Get(name)
				if err != nil {
					return err
				}
				cbs[k] = v
			}
			return nil
		}); err != nil {
			return undefined, err
		}
		for k, cb := range cbs {
			if !cb.IsUndefined() && !cb.IsFunction() {
				return undefined, loop.in(h, ahsHookThrowInit+ahs(k), this, func() error {
					return nerrors.Coded(r, "TypeError", "ERR_ASYNC_CALLBACK", "hook."+hookNames[k]+" must be a function")
				})
			}
		}
		for k, cb := range cbs {
			if err := this.SetKeyValue(j.syms[k], cb); err != nil {
				return undefined, err
			}
		}
		return undefined, this.SetKeyValue(j.noPromiseHook, r.Bool(false))
	})
	if err != nil {
		return err
	}
	asyncHook = asyncHook.Keep()
	hookProto, err := asyncHook.Get("prototype")
	if err != nil {
		return err
	}
	if err := method(r, hookProto, "enable", 0, func(call js.FunctionCall) (js.Value, error) {
		this := call.This
		changed, prev, total, ok, err := loop.countHook(h, this, 1)
		if err != nil || !changed {
			return this, err
		}
		if ok && prev == 0 && total > 0 {
			h.enableHooks()
		}
		noPromiseHook, err := this.GetKey(j.noPromiseHook)
		if err != nil {
			return undefined, err
		}
		if !noPromiseHook.ToBoolean() {
			if err := loop.updatePromiseHookMode(h); err != nil {
				return undefined, err
			}
		}
		return this, nil
	}); err != nil {
		return err
	}
	if err := method(r, hookProto, "disable", 0, func(call js.FunctionCall) (js.Value, error) {
		this := call.This
		changed, prev, total, ok, err := loop.countHook(h, this, -1)
		if err != nil || !changed {
			return this, err
		}
		if ok && prev > 0 && total == 0 {
			if err := loop.disableHooks(h); err != nil {
				return undefined, err
			}
		}
		return this, nil
	}); err != nil {
		return err
	}
	createHook, err := goutil.LentFunction(r, "createHook", 1, func(call js.FunctionCall) (js.Value, error) {
		return loop.inV(h, ahsCreateHook, call.This, func() (js.Value, error) { return r.New(asyncHook, call.Argument(0)) })
	})
	if err != nil {
		return err
	}

	// AsyncResource(type, opts).
	var asyncResource js.Value
	asyncResource, err = goutil.Class(r, "AsyncResource", 1, r.NewLentFunction, func(call js.FunctionCall) (js.Value, error) {
		this, typ, opts := call.This, call.Argument(0), call.Argument(1)
		if err := loop.in(h, ahsResourceValidate, this, func() error { return nerrors.ValidateString(r, typ, "type") }); err != nil {
			return undefined, err
		}
		trigger := opts
		manual := false
		if !opts.IsNumber() {
			trigger = undefined
			if !opts.IsUndefined() {
				t, err := loop.inV(h, ahsResourceTrigger, this, func() (js.Value, error) { return getName(r, opts, "triggerAsyncId") })
				if err != nil {
					return undefined, err
				}
				trigger = t
				m, err := loop.inV(h, ahsResourceManual, this, func() (js.Value, error) { return opts.Get("requireManualDestroy") })
				if err != nil {
					return undefined, err
				}
				manual = m.ToBoolean()
			}
			if trigger.IsUndefined() {
				trigger = r.Number(loop.defaultTriggerID(h))
			}
		}
		if n, ok := number(trigger); !ok || n != math.Trunc(n) || math.Abs(n) > 1<<53-1 || n < -1 {
			return undefined, loop.in(h, ahsResourceBadID, this, func() error {
				s, err := nerrors.FormatS(r, trigger)
				if err != nil {
					return err
				}
				return nerrors.Coded(r, "RangeError", "ERR_INVALID_ASYNC_ID", "Invalid triggerAsyncId value: "+s)
			})
		}
		var frame js.Value
		if frames {
			var err error
			if frame, err = r.ContinuationData(); err != nil {
				return undefined, err
			}
		}
		if err := this.SetKeyValue(contextFrame, frame); err != nil {
			return undefined, err
		}
		id := r.Number(h.newAsyncID())
		if err := this.SetKeyValue(j.asyncID, id); err != nil {
			return undefined, err
		}
		if err := this.SetKeyValue(j.triggerID, trigger); err != nil {
			return undefined, err
		}
		if h.has(kInit) {
			if h.has(kCheck) && typ.String() == "" {
				return undefined, loop.in(h, ahsResourceType, this, func() error {
					return nerrors.Coded(r, "TypeError", "ERR_ASYNC_TYPE", `Invalid name for async "type": `)
				})
			}
			if err := loop.in(h, ahsResourceInit, this, func() error { return loop.emitInitScript(h, id, typ, trigger, this) }); err != nil {
				return undefined, err
			}
		}
		if !manual && h.has(kDestroy) {
			destroyed, err := newObject(r, "destroyed", false)
			if err != nil {
				return undefined, err
			}
			if err := this.SetKeyValue(destroyedSym, destroyed); err != nil {
				return undefined, err
			}
			return undefined, loop.registerDestroyHook(h, this, id, destroyed, true)
		}
		return undefined, nil
	})
	if err != nil {
		return err
	}
	asyncResource = asyncResource.Keep()
	resourceProto, err := asyncResource.Get("prototype")
	if err != nil {
		return err
	}
	methods := []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"runInAsyncScope", 2, func(call js.FunctionCall) (js.Value, error) {
			return loop.runInScope(h, call.This, func() (js.Value, error) {
				return apply(r, call.Argument(0), call.Argument(1), rest(call, 2))
			})
		}},
		{"emitDestroy", 0, func(call js.FunctionCall) (js.Value, error) {
			this := call.This
			destroyed, err := goutil.Get(r, this, destroyedSym)
			if err != nil {
				return undefined, err
			}
			if !destroyed.IsUndefined() {
				if err := setName(r, destroyed, "destroyed", true); err != nil {
					return undefined, err
				}
			}
			id, err := this.GetKey(j.asyncID)
			if err != nil {
				return undefined, err
			}
			return this, loop.emitDestroyScript(h, id)
		}},
		{"asyncId", 0, func(call js.FunctionCall) (js.Value, error) {
			return goutil.Get(r, call.This, j.asyncID)
		}},
		{"triggerAsyncId", 0, func(call js.FunctionCall) (js.Value, error) {
			return goutil.Get(r, call.This, j.triggerID)
		}},
		{"bind", 2, func(call js.FunctionCall) (js.Value, error) {
			return loop.bindResource(h, call.This, call.Argument(0), call.Argument(1), functionBind, dep)
		}},
	}
	for _, m := range methods {
		if err := method(r, resourceProto, m.name, m.length, m.fn); err != nil {
			return err
		}
	}
	rc := &resourceClass{ctor: asyncResource, proto: resourceProto.Keep(), contextFrame: contextFrame, frames: frames}
	for _, k := range []struct {
		name string
		key  *js.PropKey
		val  *js.Value
	}{{"runInAsyncScope", &rc.runInKey, &rc.runIn}, {"emitDestroy", &rc.emitDestroyKey, &rc.emitDestroy}} {
		key, err := r.PropKey(k.name)
		if err != nil {
			return err
		}
		v, err := resourceProto.GetProp(key)
		if err != nil {
			return err
		}
		*k.key, *k.val = key, v.Keep()
	}
	stand, err := r.NewObjectWithPrototype(resourceProto)
	if err != nil {
		return err
	}
	rc.stand = stand.Keep()
	h.resource = rc
	if err := method(r, asyncResource, "bind", 3, func(call js.FunctionCall) (js.Value, error) {
		this, fn, typ := call.This, call.Argument(0), call.Argument(1)
		if !typ.ToBoolean() {
			name, err := loop.inV(h, ahsStaticBindName, this, func() (js.Value, error) { return getName(r, fn, "name") })
			if err != nil {
				return undefined, err
			}
			typ = name
		}
		if !typ.ToBoolean() {
			var err error
			if typ, err = r.ToValue("bound-anonymous-fn"); err != nil {
				return undefined, err
			}
		}
		res, err := loop.inV(h, ahsStaticBindNew, this, func() (js.Value, error) { return r.New(asyncResource, typ) })
		if err != nil {
			return undefined, err
		}
		return loop.inV(h, ahsStaticBindCall, this, func() (js.Value, error) {
			bind, err := res.Get("bind")
			if err != nil {
				return undefined, err
			}
			return apply(r, bind, res, []js.Value{fn, call.Argument(2)})
		})
	}); err != nil {
		return err
	}

	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	als, err := r.NewLentMethod("get AsyncLocalStorage", 0, func(js.FunctionCall) (js.Value, error) {
		if frames {
			return builtin.Require(r, "internal/async_local_storage/async_context_frame")
		}
		return builtin.Require(r, "internal/async_local_storage/async_hooks")
	})
	if err != nil {
		return err
	}
	if err := exports.DefineAccessorProperty("AsyncLocalStorage", als, undefined, true, true); err != nil {
		return err
	}
	if err := exports.Set("createHook", createHook); err != nil {
		return err
	}
	for _, name := range []string{"executionAsyncId", "triggerAsyncId", "executionAsyncResource"} {
		f, err := j.exports.Get(name)
		if err != nil {
			return err
		}
		if err := exports.Set(name, f); err != nil {
			return err
		}
	}
	null, err := r.ToValue(nil)
	if err != nil {
		return err
	}
	providers, err := r.NewObjectWithPrototype(null)
	if err != nil {
		return err
	}
	for i, p := range Providers {
		if err := providers.Set(p, i); err != nil {
			return err
		}
	}
	freeze, err := prim.Get("ObjectFreeze")
	if err != nil {
		return err
	}
	if _, err := freeze.Call(undefined, providers); err != nil {
		return err
	}
	if err := exports.Set("asyncWrapProviders", providers); err != nil {
		return err
	}
	if err := exports.Set("AsyncResource", asyncResource); err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// boundDeprecation is util.deprecate and the message and code it wraps a bound function's
// asyncResource accessor with.
type boundDeprecation struct{ fn, msg, code js.Value }

// bindResource is AsyncResource.prototype.bind(fn, thisArg) on resource: a function calling fn in
// resource's scope, with this its own (thisArg undefined) or thisArg, fn's length, and the deprecated
// asyncResource accessor.
func (loop *EventLoop) bindResource(h *asyncHooks, resource, fn, thisArg, functionBind js.Value, dep *boundDeprecation) (js.Value, error) {
	r := loop.vm
	var undefined js.Value
	if err := loop.in(h, ahsBindValidate, resource, func() error { return nerrors.ValidateFunction(r, fn, "fn") }); err != nil {
		return undefined, err
	}
	var bound js.Value
	if thisArg.IsUndefined() {
		self, target := resource.Keep(), fn.Keep()
		f, err := goutil.LentFunction(r, "bound", 0, func(call js.FunctionCall) (js.Value, error) {
			return loop.inV(h, ahsBoundRead, call.This, func() (js.Value, error) {
				run, err := self.Get("runInAsyncScope")
				if err != nil {
					return undefined, err
				}
				r.MoveFrame(h.sites[ahsBound])
				return apply(r, run, self, append([]js.Value{target, call.This}, call.Arguments...))
			})
		})
		if err != nil {
			return undefined, err
		}
		bound = f
	} else {
		f, err := loop.inV(h, ahsBindMethod, resource, func() (js.Value, error) {
			run, err := getName(r, resource, "runInAsyncScope")
			if err != nil {
				return undefined, err
			}
			return functionBind.Call(undefined, run, resource, fn, thisArg)
		})
		if err != nil {
			return undefined, err
		}
		bound = f
	}
	length, err := loop.inV(h, ahsBindLength, resource, func() (js.Value, error) { return fn.Get("length") })
	if err != nil {
		return undefined, err
	}
	if err := bound.DefineDataProperty("length", length, false, false, true); err != nil {
		return undefined, err
	}
	self := resource.Keep()
	get, err := goutil.LentFunction(r, "", 0, func(js.FunctionCall) (js.Value, error) { return self, nil })
	if err != nil {
		return undefined, err
	}
	set, err := goutil.LentFunction(r, "", 1, func(call js.FunctionCall) (js.Value, error) {
		self = call.Argument(0).Keep()
		return undefined, nil
	})
	if err != nil {
		return undefined, err
	}
	if get, err = dep.fn.Call(undefined, get, dep.msg, dep.code); err != nil {
		return undefined, err
	}
	if set, err = dep.fn.Call(undefined, set, dep.msg, dep.code); err != nil {
		return undefined, err
	}
	if err := bound.DefineAccessorProperty("asyncResource", get, set, true, true); err != nil {
		return undefined, err
	}
	return bound, nil
}
