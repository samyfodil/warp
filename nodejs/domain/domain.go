// Package domain is node's lib/domain.js: a domain takes the errors of the callbacks, timers and
// emitters made while it is entered to its 'error' listeners, through an async hook and process's
// uncaught exception capture. Loading it replaces EventEmitter.init and EventEmitter.prototype.emit
// with its own, as node's does.
package domain

import (
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/events"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

func init() {
	builtin.RegisterInternal("domain", load)
	builtin.CoreModule("domain", "domain")
}

type mod struct {
	r                *js.Runtime
	l                *goutil.Lib
	f                *goutil.Frames
	process, exports js.Value
	// vars holds the variables of domain.js its code changes: _domain[0], what process.domain
	// answers, and stack, the domains entered, which emit replaces.
	vars js.Value

	every, indexOf, lastIndexOf, slice, splice, errorCtor, defineProperty, promise, reflectApply js.Value
	safeMap, safeWeakMap, eventEmitter, createHook, useTrampoline, weakReference                 js.Value

	kWeak, vmPromises, pairing, asyncHook, requireStack, setCapture, domainKey js.Value
	deprecationSent                                                            bool

	hooks                                                              [4]js.Value // init, before, after, destroy
	topLevel, update, noErrorListener, capture, clear, onNewListener   js.Value
	onRemoveListener, class, proto, createDomain, eventInit, eventEmit js.Value
	init, emit, setCaptureOverride, errorHandler, enter, exit, add     js.Value
	remove, run, intercept, bind                                       js.Value
	runInterceptedT, runBoundT                                         *js.FunctionTemplate
}

func load(r *js.Runtime, module js.Value) error {
	d := &mod{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:domain")}
	d.l.Body = func(fn js.Value) js.Func {
		body, _ := events.Method(r, fn)
		return body
	}
	err := builtin.Take(r, d.l,
		builtin.Prim(&d.every, "ArrayPrototypeEvery"), builtin.Prim(&d.indexOf, "ArrayPrototypeIndexOf"),
		builtin.Prim(&d.lastIndexOf, "ArrayPrototypeLastIndexOf"), builtin.Prim(&d.slice, "ArrayPrototypeSlice"),
		builtin.Prim(&d.splice, "ArrayPrototypeSplice"), builtin.Prim(&d.errorCtor, "Error"),
		builtin.Prim(&d.defineProperty, "ObjectDefineProperty"), builtin.Prim(&d.promise, "Promise"),
		builtin.Prim(&d.reflectApply, "ReflectApply"), builtin.Prim(&d.safeMap, "SafeMap"),
		builtin.Prim(&d.safeWeakMap, "SafeWeakMap"),
		builtin.Imp("events", &d.eventEmitter), builtin.Imp("internal/errors", nil),
		builtin.Imp("async_hooks", &d.createHook, "createHook"),
		builtin.Imp("internal/async_hooks", &d.useTrampoline, "useDomainTrampoline"),
		builtin.Imp("internal/util", &d.weakReference, "WeakReference"),
	)
	if err != nil {
		return err
	}
	kWeak, err := r.NewSymbol("kWeak")
	if err != nil {
		return err
	}
	d.kWeak = kWeak.Keep()
	process, err := require.Require(r, "process")
	if err != nil {
		return err
	}
	d.process = process.Keep()
	exports, err := module.Get("exports")
	if err != nil {
		return err
	}
	d.exports = exports.Keep()
	d.domainKey = d.l.Key("domain")
	if err := d.functions(); err != nil {
		return err
	}
	_, err = d.l.In(d.f, "", 62, 1, js.Value{}, js.Value{}, d.top)
	return err
}

// functions makes domain.js's function declarations, which exist before its first statement runs,
// and the functions its statements make that do not close over a call's variables.
func (d *mod) functions() error {
	l := d.l
	err := l.Functions(
		goutil.Declare(&d.topLevel, "topLevelDomainCallback", 1, d.topLevelCall),
		goutil.Declare(&d.update, "updateExceptionCapture", 0, d.updateCall),
		goutil.Declare(&d.clear, "domainUncaughtExceptionClear", 0, d.clearCall),
		goutil.Declare(&d.setCaptureOverride, "", 1, d.setCaptureCall),
		goutil.Declare(&d.createDomain, "createDomain", 0, d.createDomainCall),
		goutil.Declare(&d.errorHandler, "", 1, d.errorHandlerCall),
		goutil.Declare(&d.enter, "", 0, d.enterCall),
		goutil.Declare(&d.exit, "", 0, d.exitCall),
		goutil.Declare(&d.add, "", 1, d.addCall),
		goutil.Declare(&d.remove, "", 1, d.removeCall),
		goutil.Declare(&d.run, "", 1, d.runCall),
		goutil.Declare(&d.intercept, "", 1, d.interceptCall),
		goutil.Declare(&d.bind, "", 1, d.bindCall),
		goutil.Declare(&d.init, "", 1, d.initCall),
		goutil.Declare(&d.emit, "emit", 0, d.emitCall),
	)
	if err != nil {
		return err
	}
	for _, m := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&d.noErrorListener, "", 1, d.noErrorListenerCall}, {&d.capture, "", 1, d.captureCall},
		{&d.onNewListener, "", 2, d.onNewListenerCall}, {&d.onRemoveListener, "", 2, d.onRemoveListenerCall},
		{&d.hooks[0], "init", 4, d.hookInit}, {&d.hooks[1], "before", 1, d.hookBefore},
		{&d.hooks[2], "after", 1, d.hookAfter}, {&d.hooks[3], "destroy", 1, d.hookDestroy},
	} {
		f, err := d.r.NewScopedMethod(m.name, m.length, m.fn)
		if err != nil {
			return err
		}
		*m.dst = f.Keep()
	}
	return nil
}

// top is domain.js's statements, from the process.domain accessor on.
func (d *mod) top(x *goutil.Run) js.Value {
	r := d.r
	d.vars = keep(x.Object("domain", x.Null(), "stack", x.Array()))
	get := d.function(x, "get", 0, func(js.FunctionCall) (js.Value, error) { return d.l.Var(d.vars, "domain"), nil })
	set := d.function(x, "set", 1, func(c js.FunctionCall) (js.Value, error) {
		return c.Argument(0), d.l.Set(d.vars, "domain", c.Argument(0))
	})
	x.Prim(62, 1, d.defineProperty, d.process, d.domainKey,
		d.descriptor(x, []string{"enumerable", "get", "set"}, x.Bool(true), get, set))
	d.vmPromises = keep(x.Construct(73, 20, d.safeWeakMap))
	d.pairing = keep(x.Construct(74, 17, d.safeMap))
	hooks := x.Object("init", d.hooks[0], "before", d.hooks[1], "after", d.hooks[2], "destroy", d.hooks[3])
	d.asyncHook = keep(x.Call(75, 19, d.createHook, js.Value{}, "createHook", hooks))
	if x.Invoke(124, 13, d.process, "hasUncaughtExceptionCaptureCallback", "process.hasUncaughtExceptionCaptureCallback").ToBoolean() {
		x.Do(125, 9, func() (js.Value, error) {
			return js.Value{}, errors.ThrowNew(r, "", "ERR_DOMAIN_CALLBACK_NOT_AVAILABLE")
		})
		return js.Value{}
	}
	requireErr := x.Construct(130, 28, d.errorCtor, x.Str("require(`domain`) at this point"))
	d.requireStack = keep(x.Get(130, 73, requireErr, "stack"))
	d.setCapture = keep(x.Get(132, 9, d.process, "setUncaughtExceptionCaptureCallback"))
	x.Set(133, 45, d.process, "setUncaughtExceptionCaptureCallback", d.setCaptureOverride)
	x.Set(171, 16, d.exports, "_stack", d.l.Var(d.vars, "stack"))
	x.Call(172, 1, d.useTrampoline, js.Value{}, "useDomainTrampoline", d.topLevel)
	x.Invoke(187, 9, d.process, "on", "process.on", x.Str("newListener"), d.onNewListener)
	x.Invoke(197, 9, d.process, "on", "process.on", x.Str("removeListener"), d.onRemoveListener)
	if x.Err != nil {
		return js.Value{}
	}
	class, err := goutil.Subclass(r, "Domain", 0, d.eventEmitter, r.NewScopedFunction, d.construct)
	if x.Fail(err); x.Err != nil {
		return js.Value{}
	}
	d.class = class.Keep()
	d.proto = keep(x.Get(214, 1, class, "prototype"))
	x.Set(227, 16, d.exports, "Domain", d.class)
	x.Set(229, 39, d.exports, "createDomain", d.createDomain)
	x.Set(229, 16, d.exports, "create", d.createDomain)
	x.Set(234, 16, d.exports, "active", x.Null())
	x.Set(235, 26, d.proto, "members", js.Value{})
	x.Set(238, 32, d.proto, "_errorHandler", d.errorHandler)
	x.Set(320, 24, d.proto, "enter", d.enter)
	x.Set(329, 23, d.proto, "exit", d.exit)
	x.Set(344, 22, d.proto, "add", d.add)
	x.Set(379, 25, d.proto, "remove", d.remove)
	x.Set(387, 22, d.proto, "run", d.run)
	x.Set(420, 28, d.proto, "intercept", d.intercept)
	x.Set(440, 23, d.proto, "bind", d.bind)
	x.Set(459, 27, d.eventEmitter, "usingDomains", x.Bool(true))
	d.eventInit = keep(x.Get(461, 32, d.eventEmitter, "init"))
	x.Set(462, 19, d.eventEmitter, "init", d.init)
	d.eventEmit = keep(x.Get(477, 42, x.Get(477, 32, d.eventEmitter, "prototype"), "emit"))
	x.Set(478, 29, x.Get(478, 14, d.eventEmitter, "prototype"), "emit", d.emit)
	return js.Value{}
}

func keep(v js.Value) js.Value { return v.Keep() }

// function is a function expression of node's, made in the running function.
func (d *mod) function(x *goutil.Run, name string, length int, fn js.Func) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	v, err := d.l.Function(name, length, fn)
	x.Fail(err)
	return v
}

// descriptor is the literal { __proto__: null, keys: values }.
func (d *mod) descriptor(x *goutil.Run, keys []string, values ...js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	o, err := d.r.NewObjectWithPrototype(x.Null())
	if x.Fail(err); x.Err != nil {
		return js.Value{}
	}
	for i, k := range keys {
		if x.Fail(d.l.Define(o, k, values[i])); x.Err != nil {
			return js.Value{}
		}
	}
	return o
}

// defineDomain is ObjectDefineProperty(o, 'domain', { __proto__: null, configurable: true,
// enumerable: false, value: v, writable: true }) at line:col. An ordinary object defines it in place;
// anything else goes through Object.defineProperty for its errors and traps.
func (d *mod) defineDomain(x *goutil.Run, line, col int, o, v js.Value) {
	if x.Err != nil {
		return
	}
	if o.IsObject() && !d.r.IsProxy(o) {
		x.Do(line, col, func() (js.Value, error) { return js.Value{}, o.DefineDataProperty(d.domainKey, v, true, false, true) })
		return
	}
	desc := d.descriptor(x, []string{"configurable", "enumerable", "value", "writable"}, x.Bool(true), x.Bool(false), v,
		x.Bool(true))
	x.Prim(line, col, d.defineProperty, o, d.domainKey, desc)
}

// apply is ReflectApply(fn, this, args) at line:col.
func (d *mod) apply(x *goutil.Run, line, col int, fn, this js.Value, args []js.Value) js.Value {
	if fn.IsFunction() {
		return x.CallFn(line, col, fn, this, "ReflectApply", args...)
	}
	return x.Prim(line, col, d.reflectApply, fn, this, x.Array(args...))
}

// stack is the variable stack.
func (d *mod) stack() js.Value { return d.l.Var(d.vars, "stack") }

// setProcessDomain is `exports.active = process.domain = v` at line, its stores at the columns of
// their =.
func (d *mod) setProcessDomain(x *goutil.Run, line, outer, inner int, v js.Value) {
	x.Set(line, inner, d.process, "domain", v)
	x.Set(line, outer, d.exports, "active", v)
}

// updateAt is updateExceptionCapture() called at line:col.
func (d *mod) updateAt(x *goutil.Run, line, col int) {
	x.Do(line, col, func() (js.Value, error) { return d.updateCall(js.FunctionCall{}) })
}

// clearAt is domainUncaughtExceptionClear() called at line:col.
func (d *mod) clearAt(x *goutil.Run, line, col int) {
	x.Do(line, col, func() (js.Value, error) { return d.clearCall(js.FunctionCall{}) })
}

// hookInit is the async hook's init(asyncId, type, triggerAsyncId, resource): a resource made in a
// domain is paired with it, and has it as resource.domain, or in vmPromises for another context's
// promise.
func (d *mod) hookInit(c js.FunctionCall) (js.Value, error) {
	asyncID, typ, resource := c.Argument(0), c.Argument(1), c.Argument(3)
	return d.l.In(d.f, "init", 77, 17, c.This, d.hooks[0], func(x *goutil.Run) js.Value {
		if x.Get(77, 17, d.process, "domain").IsNull() || x.Get(77, 44, d.process, "domain").IsUndefined() {
			return js.Value{}
		}
		weak := x.GetK(79, 42, x.Get(79, 36, d.process, "domain"), d.kWeak)
		x.Invoke(79, 15, d.pairing, "set", "pairing.set", asyncID, weak)
		if !goutil.Is(typ, "PROMISE") || x.InstanceOf(82, 42, resource, d.promise) {
			d.defineDomain(x, 83, 9, resource, x.Get(87, 26, d.process, "domain"))
		} else {
			x.Invoke(94, 20, d.vmPromises, "set", "vmPromises.set", resource, x.Get(94, 42, d.process, "domain"))
		}
		return js.Value{}
	})
}

// hookBefore is before(asyncId): the callback of a resource made in a domain runs in it, the
// domain held strongly until after.
func (d *mod) hookBefore(c js.FunctionCall) (js.Value, error) {
	return d.l.In(d.f, "before", 99, 29, c.This, d.hooks[1], func(x *goutil.Run) js.Value {
		current := x.Invoke(99, 29, d.pairing, "get", "pairing.get", c.Argument(0))
		if x.Err == nil && !current.IsUndefined() {
			x.Invoke(105, 15, current, "incRef", "current.incRef")
			x.Invoke(106, 21, x.Invoke(106, 15, current, "get", "current.get"), "enter", "current.get(...).enter")
		}
		return js.Value{}
	})
}

// hookAfter is after(asyncId): the domain before entered is left.
func (d *mod) hookAfter(c js.FunctionCall) (js.Value, error) {
	return d.l.In(d.f, "after", 110, 29, c.This, d.hooks[2], func(x *goutil.Run) js.Value {
		current := x.Invoke(110, 29, d.pairing, "get", "pairing.get", c.Argument(0))
		if x.Err == nil && !current.IsUndefined() {
			domain := x.Invoke(112, 30, current, "get", "current.get")
			x.Invoke(113, 15, current, "decRef", "current.decRef")
			x.Invoke(114, 14, domain, "exit", "domain.exit")
		}
		return js.Value{}
	})
}

// hookDestroy is destroy(asyncId): the pairing goes.
func (d *mod) hookDestroy(c js.FunctionCall) (js.Value, error) {
	return d.l.In(d.f, "destroy", 118, 13, c.This, d.hooks[3], func(x *goutil.Run) js.Value {
		x.Invoke(118, 13, d.pairing, "delete", "pairing.delete", c.Argument(0))
		return js.Value{}
	})
}

// setCaptureCall is process.setUncaughtExceptionCaptureCallback once domain is loaded: it throws,
// the error's stack ending with where domain was required.
func (d *mod) setCaptureCall(c js.FunctionCall) (js.Value, error) {
	return d.l.In(d.f, "process.setUncaughtExceptionCaptureCallback", 134, 15, c.This, d.setCaptureOverride,
		func(x *goutil.Run) js.Value {
			err := x.Do(134, 15, func() (js.Value, error) {
				return errors.New(d.r, "", "ERR_DOMAIN_CANNOT_SET_UNCAUGHT_EXCEPTION_CAPTURE")
			})
			stack := x.Get(135, 7, err, "stack")
			tail := x.Add(135, 13, x.Str("\n"+strings.Repeat("-", 40)+"\n"), x.ToStr(135, 13, d.requireStack))
			x.Set(135, 13, err, "stack", x.Add(135, 13, stack, tail))
			if x.Err == nil {
				x.Fail(d.r.Throw(err))
			}
			return js.Value{}
		})
}

// makeCallbackDeprecation is emitMakeCallbackDeprecation({ target, method }): DEP0097, once.
func (d *mod) makeCallbackDeprecation(target, method js.Value) error {
	if d.deprecationSent {
		return nil
	}
	_, err := d.l.In(d.f, "emitMakeCallbackDeprecation", 143, 13, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		var name, ctorName js.Value
		if !method.IsNullish() {
			name = x.Get(147, 40, method, "name")
		}
		if !name.ToBoolean() {
			name = x.Str("<anonymous>")
		}
		if !target.IsNullish() {
			if ctor := x.Get(148, 21, target, "constructor"); !ctor.IsNullish() {
				ctorName = x.Get(148, 34, ctor, "name")
			}
		}
		msg := x.Add(147, 32, x.Str("Using a domain property in MakeCallback is deprecated. Use the async_context "+
			"variant of MakeCallback or the AsyncResource class instead. (Triggered by calling "), x.ToStr(147, 32, name))
		msg = x.Add(148, 13, x.Add(148, 13, msg, x.Str(" on ")), x.ToStr(148, 13, ctorName))
		msg = x.Add(148, 13, msg, x.Str(".)"))
		x.Invoke(143, 13, d.process, "emitWarning", "process.emitWarning", msg, x.Str("DeprecationWarning"), x.Str("DEP0097"))
		if x.Err == nil {
			d.deprecationSent = true
		}
		return js.Value{}
	})
	return err
}

// topLevelCall is topLevelDomainCallback(cb, ...args), the callback trampoline of a MakeCallback
// with no async context: the callback runs in this.domain.
func (d *mod) topLevelCall(c js.FunctionCall) (js.Value, error) {
	cb := c.Argument(0)
	var args []js.Value
	if len(c.Arguments) > 1 {
		args = c.Arguments[1:]
	}
	return d.l.In(d.f, "topLevelDomainCallback", 155, 23, c.This, d.topLevel, func(x *goutil.Run) js.Value {
		domain := x.Get(155, 23, c.This, "domain")
		if x.Get(156, 15, d.exports, "active").ToBoolean() && domain.ToBoolean() {
			x.Do(157, 5, func() (js.Value, error) { return js.Value{}, d.makeCallbackDeprecation(c.This, cb) })
		}
		if domain.ToBoolean() {
			x.Invoke(160, 12, domain, "enter", "domain.enter")
		}
		ret := d.apply(x, 161, 15, cb, c.This, args)
		if domain.ToBoolean() {
			x.Invoke(163, 12, domain, "exit", "domain.exit")
		}
		return ret
	})
}

// updateCall is updateExceptionCapture(): the uncaught exception capture is the active domain's
// error handler while a domain on the stack has an 'error' listener, else none.
func (d *mod) updateCall(c js.FunctionCall) (js.Value, error) {
	return d.l.In(d.f, "updateExceptionCapture", 175, 7, c.This, d.update, func(x *goutil.Run) js.Value {
		if x.Prim(175, 7, d.every, d.stack(), d.noErrorListener).ToBoolean() {
			x.Call(177, 5, d.setCapture, js.Value{}, "setUncaughtExceptionCaptureCallback", x.Null())
			return js.Value{}
		}
		x.Call(179, 5, d.setCapture, js.Value{}, "setUncaughtExceptionCaptureCallback", x.Null())
		x.Call(180, 5, d.setCapture, js.Value{}, "setUncaughtExceptionCaptureCallback", d.capture)
		return js.Value{}
	})
}

// noErrorListenerCall is (domain) => domain.listenerCount('error') === 0.
func (d *mod) noErrorListenerCall(c js.FunctionCall) (js.Value, error) {
	domain := c.Argument(0)
	return d.l.In(d.f, "", 176, 46, js.Value{}, d.noErrorListener, func(x *goutil.Run) js.Value {
		return x.Bool(goutil.IsNumber(x.Invoke(176, 46, domain, "listenerCount", "domain.listenerCount", x.Str("error")), 0))
	})
}

// captureCall is (er) => process.domain._errorHandler(er), the uncaught exception capture.
func (d *mod) captureCall(c js.FunctionCall) (js.Value, error) {
	return d.l.In(d.f, "", 181, 22, js.Value{}, d.capture, func(x *goutil.Run) js.Value {
		domain := x.Get(181, 22, d.process, "domain")
		return x.Invoke(181, 29, domain, "_errorHandler", "process.domain._errorHandler", c.Argument(0))
	})
}

// onNewListenerCall is process's 'newListener' listener: domainUncaughtExceptionClear stays the
// first 'uncaughtException' listener.
func (d *mod) onNewListenerCall(c js.FunctionCall) (js.Value, error) {
	name, listener := c.Argument(0), c.Argument(1)
	return d.l.In(d.f, "", 188, 9, js.Value{}, d.onNewListener, func(x *goutil.Run) js.Value {
		if goutil.Is(name, "uncaughtException") && !listener.StrictEquals(d.clear) {
			x.Invoke(192, 13, d.process, "removeListener", "process.removeListener", name, d.clear)
			x.Invoke(193, 13, d.process, "prependListener", "process.prependListener", name, d.clear)
		}
		return js.Value{}
	})
}

// onRemoveListenerCall is process's 'removeListener' listener: domainUncaughtExceptionClear goes
// when it would be the last 'uncaughtException' listener.
func (d *mod) onRemoveListenerCall(c js.FunctionCall) (js.Value, error) {
	name, listener := c.Argument(0), c.Argument(1)
	return d.l.In(d.f, "", 198, 9, js.Value{}, d.onRemoveListener, func(x *goutil.Run) js.Value {
		if !goutil.Is(name, "uncaughtException") || listener.StrictEquals(d.clear) {
			return js.Value{}
		}
		listeners := x.Invoke(201, 31, d.process, "listeners", "process.listeners", x.Str("uncaughtException"))
		if goutil.IsNumber(x.Get(202, 19, listeners, "length"), 1) && x.GetK(202, 44, listeners, x.Number(0)).StrictEquals(d.clear) {
			x.Invoke(203, 15, d.process, "removeListener", "process.removeListener", name, d.clear)
		}
		return js.Value{}
	})
}

// clearCall is domainUncaughtExceptionClear(): no domain is entered.
func (d *mod) clearCall(c js.FunctionCall) (js.Value, error) {
	return d.l.In(d.f, "domainUncaughtExceptionClear", 208, 16, c.This, d.clear, func(x *goutil.Run) js.Value {
		x.Set(208, 16, d.stack(), "length", x.Number(0))
		d.setProcessDomain(x, 209, 18, 35, x.Null())
		d.updateAt(x, 210, 3)
		return js.Value{}
	})
}

// construct is new Domain(): an EventEmitter with members, a weak reference to itself, and the
// async hook enabled.
func (d *mod) construct(c js.FunctionCall) (js.Value, error) {
	x := &goutil.Run{L: d.l, F: d.f, Name: "Domain", Ctor: true}
	var this js.Value
	err := d.f.Construct("Domain", 216, 5, js.Value{}, func() error {
		this = x.Do(216, 5, func() (js.Value, error) { return d.r.Construct(d.eventEmitter, c.NewTarget) })
		x.Set(218, 18, this, "members", x.Array())
		x.SetK(219, 17, this, d.kWeak, x.Construct(219, 19, d.weakReference, this))
		x.Invoke(220, 15, d.asyncHook, "enable", "asyncHook.enable")
		x.Invoke(222, 10, this, "on", "this.on", x.Str("removeListener"), d.update)
		x.Invoke(223, 10, this, "on", "this.on", x.Str("newListener"), d.update)
		return x.Err
	})
	return this, err
}

// createDomainCall is createDomain(): new Domain().
func (d *mod) createDomainCall(c js.FunctionCall) (js.Value, error) {
	return d.l.In(d.f, "createDomain", 230, 10, c.This, d.createDomain, func(x *goutil.Run) js.Value {
		return x.Construct(230, 10, d.class)
	})
}

// errorHandlerCall is Domain.prototype._errorHandler(er), process's uncaught exception capture
// while the domain is active: whether its 'error' listeners took er.
func (d *mod) errorHandlerCall(c js.FunctionCall) (js.Value, error) {
	this, er := c.This, c.Argument(0)
	return d.l.In(d.f, "Domain._errorHandler", 242, 5, this, d.errorHandler, func(x *goutil.Run) js.Value {
		caught := x.Bool(false)
		if er.IsObject() {
			d.defineDomain(x, 242, 5, er, this)
			x.Set(249, 21, er, "domainThrown", x.Bool(true))
		}
		for x.Err == nil && x.Get(255, 18, d.exports, "active").StrictEquals(this) {
			x.Invoke(256, 10, this, "exit", "this.exit")
		}
		if goutil.IsNumber(x.Get(268, 13, d.stack(), "length"), 0) {
			if x.Gt(273, 49, x.Invoke(273, 22, d.eventEmitter, "listenerCount", "EventEmitter.listenerCount", this,
				x.Str("error")), x.Number(0)) {
				x.Call(277, 7, d.setCapture, js.Value{}, "setUncaughtExceptionCaptureCallback", x.Null())
				caught = x.Invoke(279, 23, this, "emit", "this.emit", x.Str("error"), er)
				d.finally(x, func() { d.updateAt(x, 281, 9) })
			}
		} else if x.Err == nil {
			caught = x.Invoke(295, 21, this, "emit", "this.emit", x.Str("error"), er)
			if er2, ok := goutil.Thrown(x.Err); ok {
				x.Err = nil
				d.updateAt(x, 300, 7)
				stack := d.stack()
				if n := x.Get(301, 17, stack, "length"); x.Err == nil && n.ToBoolean() {
					top := x.GetK(302, 43, stack, x.Sub(302, 59, n, x.Number(1)))
					d.setProcessDomain(x, 302, 24, 41, top)
					caught = x.Invoke(303, 33, x.Get(303, 26, d.process, "domain"), "_errorHandler",
						"process.domain._errorHandler", er2)
				} else if x.Err == nil {
					x.Fail(d.r.Throw(er2))
				}
			}
		}
		d.clearAt(x, 314, 3)
		return caught
	})
}

// finally runs fn as a finally block after the operations before it: what they threw is thrown
// after it, unless it throws.
func (d *mod) finally(x *goutil.Run, fn func()) {
	err := x.Err
	x.Err = nil
	fn()
	if x.Err == nil {
		x.Err = err
	}
}

// enterCall is Domain.prototype.enter(): the domain is the active one, pushed on the stack.
func (d *mod) enterCall(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return d.l.In(d.f, "Domain.enter", 323, 35, this, d.enter, func(x *goutil.Run) js.Value {
		d.setProcessDomain(x, 323, 18, 35, this)
		x.Push(324, 3, d.stack(), this)
		d.updateAt(x, 325, 3)
		return js.Value{}
	})
}

// exitCall is Domain.prototype.exit(): the domain and those entered after it leave the stack.
func (d *mod) exitCall(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return d.l.In(d.f, "Domain.exit", 331, 17, this, d.exit, func(x *goutil.Run) js.Value {
		stack := d.stack()
		index := x.Prim(331, 17, d.lastIndexOf, stack, this)
		if x.Err != nil || goutil.IsNumber(index, -1) {
			return js.Value{}
		}
		x.Prim(335, 3, d.splice, stack, index)
		var active js.Value
		if n := x.Get(337, 26, stack, "length"); !goutil.IsNumber(n, 0) {
			active = x.GetK(337, 50, stack, x.Sub(337, 69, n, x.Number(1)))
		}
		x.Set(337, 18, d.exports, "active", active)
		x.Set(338, 18, d.process, "domain", x.Get(338, 28, d.exports, "active"))
		d.updateAt(x, 339, 3)
		return js.Value{}
	})
}

// addCall is Domain.prototype.add(ee): ee, an emitter or a timer, is the domain's.
func (d *mod) addCall(c js.FunctionCall) (js.Value, error) {
	this, ee := c.This, c.Argument(0)
	return d.l.In(d.f, "Domain.add", 346, 10, this, d.add, func(x *goutil.Run) js.Value {
		if x.Get(346, 10, ee, "domain").StrictEquals(this) || x.Err != nil {
			return js.Value{}
		}
		if x.Get(350, 10, ee, "domain").ToBoolean() {
			x.Invoke(351, 15, x.Get(351, 8, ee, "domain"), "remove", "ee.domain.remove", ee)
		}
		if x.Get(362, 12, this, "domain").ToBoolean() && x.InstanceOf(362, 26, ee, d.class) {
			for dom := x.Get(363, 23, this, "domain"); x.Err == nil && dom.ToBoolean(); dom = x.Get(363, 40, dom, "domain") {
				if ee.StrictEquals(dom) {
					return js.Value{}
				}
			}
		}
		d.defineDomain(x, 368, 3, ee, this)
		x.Push(375, 3, x.Get(375, 27, this, "members"), ee)
		return js.Value{}
	})
}

// removeCall is Domain.prototype.remove(ee): ee is no domain's.
func (d *mod) removeCall(c js.FunctionCall) (js.Value, error) {
	this, ee := c.This, c.Argument(0)
	return d.l.In(d.f, "Domain.remove", 380, 13, this, d.remove, func(x *goutil.Run) js.Value {
		x.Set(380, 13, ee, "domain", x.Null())
		index := x.Prim(381, 17, d.indexOf, x.Get(381, 44, this, "members"), ee)
		if x.Err == nil && !goutil.IsNumber(index, -1) {
			x.Prim(383, 5, d.splice, x.Get(383, 31, this, "members"), index, x.Number(1))
		}
		return js.Value{}
	})
}

// runCall is Domain.prototype.run(fn, ...args): fn called in the domain.
func (d *mod) runCall(c js.FunctionCall) (js.Value, error) {
	this, fn := c.This, c.Argument(0)
	var args []js.Value
	if len(c.Arguments) > 1 {
		args = c.Arguments[1:]
	}
	return d.l.In(d.f, "Domain.run", 388, 8, this, d.run, func(x *goutil.Run) js.Value {
		x.Invoke(388, 8, this, "enter", "this.enter")
		ret := d.apply(x, 389, 15, fn, this, args)
		x.Invoke(390, 8, this, "exit", "this.exit")
		return ret
	})
}

// interceptCall is Domain.prototype.intercept(cb): runIntercepted, which takes an Error first
// argument to the domain and calls cb with the others in it.
func (d *mod) interceptCall(c js.FunctionCall) (js.Value, error) {
	this, cb := c.This, c.Argument(0)
	return d.l.In(d.f, "Domain.intercept", 427, 10, this, d.intercept, func(x *goutil.Run) js.Value {
		return x.Closure(&d.runInterceptedT, "runIntercepted", 0, d.runInterceptedCall, x.Object("self", this, "cb", cb), true)
	})
}

// runInterceptedCall is runIntercepted(...): intercepted(this, self, cb, arguments).
func (d *mod) runInterceptedCall(c js.FunctionCall) (js.Value, error) {
	self, cb := d.l.Var(c.Data, "self"), d.l.Var(c.Data, "cb")
	return d.l.In(d.f, "runIntercepted", 424, 12, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Do(424, 12, func() (js.Value, error) { return d.intercepted(c.This, self, cb, c.Arguments) })
	})
}

// intercepted is intercepted(_this, self, cb, fnargs).
func (d *mod) intercepted(this, self, cb js.Value, fnargs []js.Value) (js.Value, error) {
	return d.l.In(d.f, "intercepted", 397, 30, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		if len(fnargs) > 0 && fnargs[0].ToBoolean() && x.InstanceOf(397, 30, fnargs[0], d.errorCtor) {
			er := fnargs[0]
			x.Set(399, 20, er, "domainBound", cb)
			x.Set(400, 21, er, "domainThrown", x.Bool(false))
			d.defineDomain(x, 401, 5, er, self)
			x.Invoke(408, 10, self, "emit", "self.emit", x.Str("error"), er)
			return js.Value{}
		}
		x.Invoke(412, 8, self, "enter", "self.enter")
		var rest []js.Value
		if len(fnargs) > 1 {
			rest = fnargs[1:]
		}
		ret := d.apply(x, 413, 15, cb, this, rest)
		x.Invoke(414, 8, self, "exit", "self.exit")
		return ret
	})
}

// bindCall is Domain.prototype.bind(cb): runBound, which calls cb in the domain, with the domain
// as its domain.
func (d *mod) bindCall(c js.FunctionCall) (js.Value, error) {
	this, cb := c.This, c.Argument(0)
	return d.l.In(d.f, "Domain.bind", 447, 3, this, d.bind, func(x *goutil.Run) js.Value {
		runBound := x.Closure(&d.runBoundT, "runBound", 0, d.runBoundCall, x.Object("self", this, "cb", cb), true)
		d.defineDomain(x, 447, 3, runBound, this)
		return runBound
	})
}

// runBoundCall is runBound(...): bound(this, self, cb, arguments).
func (d *mod) runBoundCall(c js.FunctionCall) (js.Value, error) {
	self, cb := d.l.Var(c.Data, "self"), d.l.Var(c.Data, "cb")
	return d.l.In(d.f, "runBound", 444, 12, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Do(444, 12, func() (js.Value, error) {
			return d.l.In(d.f, "bound", 432, 8, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
				x.Invoke(432, 8, self, "enter", "self.enter")
				ret := d.apply(x, 433, 15, cb, c.This, c.Arguments)
				x.Invoke(434, 8, self, "exit", "self.exit")
				return ret
			})
		})
	})
}

// initCall is EventEmitter.init(opts) once domain is loaded: the emitter has a domain property, the
// active domain when there is one, before EventEmitter's own fields.
func (d *mod) initCall(c js.FunctionCall) (js.Value, error) {
	this, opts := c.This, c.Argument(0)
	return d.l.In(d.f, "EventEmitter.init", 463, 3, this, d.init, func(x *goutil.Run) js.Value {
		d.defineDomain(x, 463, 3, this, x.Null())
		if x.Get(470, 15, d.exports, "active").ToBoolean() && !x.InstanceOf(470, 32, this, x.Get(470, 51, d.exports, "Domain")) {
			x.Set(471, 17, this, "domain", x.Get(471, 27, d.exports, "active"))
		}
		return x.CallFn(474, 10, d.eventInit, this, "FunctionPrototypeCall", opts)
	})
}

// emitCall is EventEmitter.prototype.emit(...args) once domain is loaded: an emitter's events run in
// its domain, and an 'error' it has no listener for goes to the domain's.
func (d *mod) emitCall(c js.FunctionCall) (js.Value, error) {
	this, args := c.This, c.Arguments
	return d.l.In(d.f, "emit", 479, 23, this, d.emit, func(x *goutil.Run) js.Value {
		domain := x.Get(479, 23, this, "domain")
		var typ js.Value
		if len(args) > 0 {
			typ = args[0]
		}
		shouldEmitError := goutil.Is(typ, "error") && x.Gt(483, 39, x.Invoke(483, 32, this, "listenerCount",
			"this.listenerCount", typ), x.Number(0))
		if x.Err != nil {
			return js.Value{}
		}
		if shouldEmitError || domain.IsNullish() || this.StrictEquals(d.process) {
			return d.apply(x, 489, 12, d.eventEmit, this, args)
		}
		if goutil.Is(typ, "error") {
			return d.emitError(x, this, domain, args)
		}
		x.Invoke(551, 10, domain, "enter", "domain.enter")
		ret := d.apply(x, 552, 15, d.eventEmit, this, args)
		x.Invoke(553, 10, domain, "exit", "domain.exit")
		return ret
	})
}

// emitError is emit's 'error' with no listener on an emitter with a domain: the domain emits it,
// with the domain and the domains entered after it left while it does.
func (d *mod) emitError(x *goutil.Run, this, domain js.Value, args []js.Value) js.Value {
	var er js.Value
	if len(args) > 1 && args[1].ToBoolean() {
		er = args[1]
	} else {
		er = x.Do(494, 17, func() (js.Value, error) { return errors.New(d.r, "", "ERR_UNHANDLED_ERROR") })
	}
	if er.TypeOf() == "object" {
		x.Set(497, 24, er, "domainEmitter", this)
		d.defineDomain(x, 498, 7, er, domain)
		x.Set(505, 23, er, "domainThrown", x.Bool(false))
	}
	stack := d.stack()
	origStack := x.Prim(513, 30, d.slice, stack)
	origActive := x.Get(514, 38, d.process, "domain")
	if x.Err != nil {
		return js.Value{}
	}
	idx := x.Sub(518, 28, x.Get(518, 21, stack, "length"), x.Number(1))
	for x.Err == nil && x.Gt(519, 14, idx, x.Number(-1)) &&
		x.Get(519, 32, d.process, "domain").StrictEquals(x.GetK(519, 47, stack, idx)) {
		idx = x.Dec(520, 7, idx)
	}
	if x.Lt(525, 13, idx, x.Number(0)) {
		x.Set(526, 20, stack, "length", x.Number(0))
	} else {
		x.Prim(528, 7, d.splice, stack, x.Add(528, 37, idx, x.Number(1)))
	}
	if n := x.Get(532, 15, stack, "length"); x.Gt(532, 22, n, x.Number(0)) {
		d.setProcessDomain(x, 533, 22, 39, x.GetK(533, 41, stack, x.Sub(533, 57, n, x.Number(1))))
	} else {
		d.setProcessDomain(x, 535, 22, 39, x.Null())
	}
	d.updateAt(x, 538, 5)
	x.Invoke(540, 12, domain, "emit", "domain.emit", x.Str("error"), er)
	if x.Err != nil {
		return js.Value{}
	}
	x.Fail(d.l.Set(d.vars, "stack", origStack))
	x.Set(544, 20, d.exports, "_stack", origStack)
	d.setProcessDomain(x, 545, 20, 37, origActive)
	d.updateAt(x, 546, 5)
	return x.Bool(false)
}
