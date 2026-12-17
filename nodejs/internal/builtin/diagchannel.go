package builtin

import (
	"errors"
	"strconv"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/require"
)

// diagnostics_channel, node's lib/diagnostics_channel.js in Go. A channel is an object of the
// Channel class until something subscribes or binds a store, when it takes ActiveChannel's
// prototype (and its _subscribers and _stores fields), going back once both are empty. Channels
// are kept by name weakly, as node's WeakRefMap keeps them: a channel lives while referenced or
// while it has subscribers or stores.

var traceEvents = [...]string{"start", "end", "asyncStart", "asyncEnd", "error"}

// dcEntry is node's WeakReference: the channel held weakly, and strongly while refCount > 0.
type dcEntry struct {
	weak, strong js.Value
	refCount     int
}

type dcMod struct {
	r                         *js.Runtime
	channelCtor, channelProto js.Value
	activeProto               js.Value
	tracingCtor               js.Value
	// neverGetter is the inactive channel's hasSubscribers getter, which js.FastTraceSync compares with;
	// tracingGetter the tracing channel's.
	neverGetter, tracingGetter js.Value
	kHasSubscribers            js.PropKey
	kEvents                    [len(traceEvents)]js.PropKey
	// channels maps a name to its entry's id, a SafeMap as node's is, so names compare as node's do
	// (SameValueZero).
	channels   js.Value
	entries    map[float64]*dcEntry
	nextID     float64
	finalizers js.Value
	p          map[string]js.Value // the primordials used
	// fns are the shared host functions a call binds its state to (Runtime.Bind): one function per
	// kind for the runtime, where a function per call would grow the VM's host function table.
	fns    map[string]js.Value
	frames [numDcs]js.FrameSite
}

// share makes the scoped host function name, bound later to the state of each call.
func (m *dcMod) share(name string, f js.Func) error {
	v, err := m.r.NewScopedFunction(name, f)
	if err != nil {
		return err
	}
	m.fns[name] = v
	return nil
}

// bind is the shared function name with state ahead of the arguments it is called with.
func (m *dcMod) bind(name string, state ...js.Value) (js.Value, error) {
	return m.r.Bind(m.fns[name], 0, state...)
}

func (m *dcMod) val(x any) js.Value {
	v, err := m.r.ToValue(x)
	if err != nil {
		return js.Value{}
	}
	return v
}

// prim calls primordial name.
func (m *dcMod) prim(name string, args ...js.Value) (js.Value, error) {
	return m.p[name].Call(js.Value{}, args...)
}

// call calls the Safe* method name ("SafeMap.get") on this.
func (m *dcMod) call(name string, this js.Value, args ...js.Value) (js.Value, error) {
	return m.p[name].Call(this, args...)
}

func (m *dcMod) get(o js.Value, key string) (js.Value, error) {
	if o.IsNullish() {
		return js.Value{}, m.r.ThrowTypeError("Cannot read properties of %s (reading '%s')", o.String(), key)
	}
	return o.Get(key)
}

func (m *dcMod) set(o js.Value, key string, v js.Value) error {
	k, err := m.r.ToValue(key)
	if err != nil {
		return err
	}
	return o.SetKey(k, v)
}

// invoke is o[name](...args), text being how V8 prints the callee when it is no function.
func (m *dcMod) invoke(o js.Value, name, text string, args ...js.Value) (js.Value, error) {
	f, err := m.get(o, name)
	if err != nil {
		return js.Value{}, err
	}
	if !f.IsFunction() {
		return js.Value{}, m.r.ThrowTypeError("%s is not a function", text)
	}
	return f.Call(o, args...)
}

// thrown is the value err threw, ok false for an engine fault.
func thrown(err error) (js.Value, bool) {
	var ex *js.Exception
	if errors.As(err, &ex) {
		return ex.Value(), true
	}
	return js.Value{}, false
}

// uncaughtLater is process.nextTick(() => triggerUncaughtException(err, false)).
func (m *dcMod) uncaughtLater(err error) error {
	v, ok := thrown(err)
	if !ok {
		return err
	}
	process, perr := require.Require(m.r, "process")
	if perr != nil {
		return perr
	}
	tick, perr := m.bind("uncaughtTick", v)
	if perr != nil {
		return perr
	}
	_, perr = m.invoke(process, "nextTick", "process.nextTick", tick)
	return perr
}

func (m *dcMod) entry(name js.Value) (*dcEntry, error) {
	id, err := m.call("SafeMap.get", m.channels, name)
	if err != nil || id.IsUndefined() {
		return nil, err
	}
	n, err := id.ToNumber()
	if err != nil {
		return nil, err
	}
	return m.entries[n], nil
}

// lookup is channels.get(name): the channel, or undefined.
func (m *dcMod) lookup(name js.Value) (js.Value, error) {
	e, err := m.entry(name)
	if err != nil || e == nil {
		return js.Value{}, err
	}
	return m.call("SafeWeakRef.deref", e.weak)
}

func (m *dcMod) store(name, ch js.Value) error {
	if _, err := m.call("SafeFinalizationRegistry.register", m.finalizers, ch, name); err != nil {
		return err
	}
	weak, err := m.r.Construct(m.p["SafeWeakRef"], m.p["SafeWeakRef"], ch)
	if err != nil {
		return err
	}
	m.nextID++
	m.entries[m.nextID] = &dcEntry{weak: weak}
	_, err = m.call("SafeMap.set", m.channels, name, m.val(m.nextID))
	return err
}

func (m *dcMod) incRef(name js.Value) error {
	e, err := m.entry(name)
	if err != nil || e == nil {
		return err
	}
	e.refCount++
	if e.refCount == 1 {
		v, err := m.call("SafeWeakRef.deref", e.weak)
		if err != nil {
			return err
		}
		if !v.IsUndefined() {
			e.strong = v
		}
	}
	return nil
}

func (m *dcMod) decRef(name js.Value) error {
	e, err := m.entry(name)
	if err != nil || e == nil {
		return err
	}
	e.refCount--
	if e.refCount == 0 {
		e.strong = js.Value{}
	}
	return nil
}

func (m *dcMod) markActive(ch js.Value) error {
	if err := ch.SetPrototype(m.activeProto); err != nil {
		return err
	}
	subs, err := m.r.NewArray()
	if err != nil {
		return err
	}
	if err := m.set(ch, "_subscribers", subs); err != nil {
		return err
	}
	stores, err := m.r.Construct(m.p["SafeMap"], m.p["SafeMap"])
	if err != nil {
		return err
	}
	return m.set(ch, "_stores", stores)
}

func (m *dcMod) maybeMarkInactive(ch js.Value) error {
	subs, err := m.get(ch, "_subscribers")
	if err != nil {
		return err
	}
	n, err := m.get(subs, "length")
	if err != nil || n.ToBoolean() {
		return err
	}
	stores, err := m.get(ch, "_stores")
	if err != nil {
		return err
	}
	size, err := m.get(stores, "size")
	if err != nil || size.ToBoolean() {
		return err
	}
	if err := ch.SetPrototype(m.channelProto); err != nil {
		return err
	}
	if err := m.set(ch, "_subscribers", js.Value{}); err != nil {
		return err
	}
	return m.set(ch, "_stores", js.Value{})
}

func (m *dcMod) nameOf(ch js.Value) (js.Value, error) { return m.get(ch, "name") }

// apply is ReflectApply(fn, thisArg, args).
func (m *dcMod) apply(fn, this, args js.Value) (js.Value, error) {
	return m.prim("ReflectApply", fn, this, args)
}

func (m *dcMod) restArray(call js.FunctionCall, from int) (js.Value, error) {
	var rest []js.Value
	if len(call.Arguments) > from {
		rest = call.Arguments[from:]
	}
	return m.r.NewArray(rest...)
}

func (m *dcMod) publish(this, data js.Value) error {
	subs, err := m.get(this, "_subscribers")
	if err != nil {
		return err
	}
	for i := 0; ; i++ {
		limit := 0.0
		if !subs.IsNullish() {
			n, err := subs.Get("length")
			if err != nil {
				return err
			}
			if n.ToBoolean() {
				if limit, err = n.ToNumber(); err != nil {
					return err
				}
			}
		}
		if !(float64(i) < limit) {
			return nil
		}
		callErr := m.in(dcsPublishCall, this, func() error {
			onMessage, err := subs.Get(strconv.Itoa(i))
			if err != nil {
				return err
			}
			name, err := m.nameOf(this)
			if err != nil {
				return err
			}
			if !onMessage.IsFunction() {
				return m.r.ThrowTypeError("onMessage is not a function")
			}
			_, err = onMessage.Call(js.Value{}, data, name)
			return err
		})
		if callErr != nil {
			if err := m.uncaughtLater(callErr); err != nil {
				return err
			}
		}
	}
}

// wrapStoreRun is node's: a function running next inside store, with the context transform makes
// of data (data itself without a transform). A transform that throws leaves next to run outside
// the store, its error uncaught on the next tick.
func (m *dcMod) wrapStoreRun(store, data, next, transform js.Value) (js.Value, error) {
	return m.bind("storeRun", store, data, next, transform)
}

// storeRun is wrapStoreRun's function, with its state in the arguments.
func (m *dcMod) storeRun(call js.FunctionCall) (js.Value, error) {
	store, data, next, transform := call.Argument(0), call.Argument(1), call.Argument(2), call.Argument(3)
	return m.inV(dcsStoreTransform, js.Value{}, func() (js.Value, error) {
		context := data
		if !transform.IsUndefined() {
			var err error
			if transform.IsFunction() {
				context, err = transform.Call(js.Value{}, data)
			} else {
				err = m.r.ThrowTypeError("transform is not a function")
			}
			if err != nil {
				if err := m.uncaughtLater(err); err != nil {
					return js.Value{}, err
				}
				m.move(dcsStoreNext)
				return next.Call(js.Value{})
			}
		}
		m.move(dcsStoreRun)
		return m.invoke(store, "run", "store.run", context, next)
	})
}

// run is runStores' innermost function: publish data, then fn.apply(thisArg, args).
func (m *dcMod) run(call js.FunctionCall) (js.Value, error) {
	this, data, fn, thisArg, args := call.Argument(0), call.Argument(1), call.Argument(2), call.Argument(3), call.Argument(4)
	return m.inV(dcsRunPublish, js.Value{}, func() (js.Value, error) {
		if _, err := m.invoke(this, "publish", "this.publish", data); err != nil {
			return js.Value{}, err
		}
		m.move(dcsRunApply)
		return m.apply(fn, thisArg, args)
	})
}

func (m *dcMod) runStores(call js.FunctionCall) (js.Value, error) {
	this, data, fn, thisArg := call.This, call.Argument(0), call.Argument(1), call.Argument(2)
	args, err := m.restArray(call, 3)
	if err != nil {
		return js.Value{}, err
	}
	run, err := m.bind("run", this, data, fn, thisArg, args)
	if err != nil {
		return js.Value{}, err
	}
	stores, err := m.get(this, "_stores")
	if err != nil {
		return js.Value{}, err
	}
	entries, err := m.invoke(stores, "entries", "this._stores.entries")
	if err != nil {
		return js.Value{}, err
	}
	if err := m.r.ForOf(entries, func(entry js.Value) error {
		store, err := m.get(entry, "0")
		if err != nil {
			return err
		}
		transform, err := m.get(entry, "1")
		if err != nil {
			return err
		}
		run, err = m.wrapStoreRun(store, data, run, transform)
		return err
	}); err != nil {
		return js.Value{}, err
	}
	return m.inV(dcsRunStoresRun, this, func() (js.Value, error) { return run.Call(js.Value{}) })
}

// class makes a class constructor named name: `new` only, its prototype non-writable.
func (m *dcMod) class(name string, length int, construct js.Func) (js.Value, js.Value, error) {
	ctor, err := goutil.Class(m.r, name, length, m.r.NewFunction, construct)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	return ctor, proto, err
}

func (m *dcMod) method(o js.Value, name string, length int, fn js.Func) error {
	f, err := m.r.NewMethod(name, length, fn)
	if err != nil {
		return err
	}
	return o.DefineDataProperty(name, f, true, false, true)
}

// scopedMethod is method for one that keeps no Value past a call.
func (m *dcMod) scopedMethod(o js.Value, name string, length int, fn js.Func) error {
	f, err := m.r.NewScopedMethod(name, length, fn)
	if err != nil {
		return err
	}
	return o.DefineDataProperty(name, f, true, false, true)
}

func (m *dcMod) getter(o js.Value, name string, get js.Func) (js.Value, error) {
	g, err := m.r.NewScopedMethod("get "+name, 0, get)
	if err != nil {
		return js.Value{}, err
	}
	return g, o.DefineAccessorProperty(name, g, js.Value{}, false, true)
}

func (m *dcMod) installActive() error {
	r := m.r
	_, proto, err := m.class("ActiveChannel", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	if err != nil {
		return err
	}
	m.activeProto = proto
	methods := []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"subscribe", 1, func(call js.FunctionCall) (js.Value, error) {
			this, sub := call.This, call.Argument(0)
			if err := m.in(dcsSubscribeValidate, this, func() error { return nerrors.ValidateFunction(r, sub, "subscription") }); err != nil {
				return js.Value{}, err
			}
			subs, err := m.get(this, "_subscribers")
			if err != nil {
				return js.Value{}, err
			}
			copied, err := m.prim("ArrayPrototypeSlice", subs)
			if err != nil {
				return js.Value{}, err
			}
			if err := m.set(this, "_subscribers", copied); err != nil {
				return js.Value{}, err
			}
			if subs, err = m.get(this, "_subscribers"); err != nil {
				return js.Value{}, err
			}
			if _, err := m.prim("ArrayPrototypePush", subs, sub); err != nil {
				return js.Value{}, err
			}
			name, err := m.nameOf(this)
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.incRef(name)
		}},
		{"unsubscribe", 1, func(call js.FunctionCall) (js.Value, error) {
			this, sub := call.This, call.Argument(0)
			subs, err := m.get(this, "_subscribers")
			if err != nil {
				return js.Value{}, err
			}
			idx, err := m.prim("ArrayPrototypeIndexOf", subs, sub)
			if err != nil {
				return js.Value{}, err
			}
			i, err := idx.ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			if i == -1 {
				return m.val(false), nil
			}
			if subs, err = m.get(this, "_subscribers"); err != nil {
				return js.Value{}, err
			}
			before, err := m.prim("ArrayPrototypeSlice", subs, m.val(0), idx)
			if err != nil {
				return js.Value{}, err
			}
			if subs, err = m.get(this, "_subscribers"); err != nil {
				return js.Value{}, err
			}
			after, err := m.prim("ArrayPrototypeSlice", subs, m.val(i+1))
			if err != nil {
				return js.Value{}, err
			}
			if err := m.set(this, "_subscribers", before); err != nil {
				return js.Value{}, err
			}
			if subs, err = m.get(this, "_subscribers"); err != nil {
				return js.Value{}, err
			}
			if _, err := m.prim("ArrayPrototypePushApply", subs, after); err != nil {
				return js.Value{}, err
			}
			name, err := m.nameOf(this)
			if err != nil {
				return js.Value{}, err
			}
			if err := m.decRef(name); err != nil {
				return js.Value{}, err
			}
			return m.val(true), m.maybeMarkInactive(this)
		}},
		{"bindStore", 2, func(call js.FunctionCall) (js.Value, error) {
			this, store, transform := call.This, call.Argument(0), call.Argument(1)
			stores, err := m.get(this, "_stores")
			if err != nil {
				return js.Value{}, err
			}
			replacing, err := m.invoke(stores, "has", "this._stores.has", store)
			if err != nil {
				return js.Value{}, err
			}
			if !replacing.ToBoolean() {
				name, err := m.nameOf(this)
				if err != nil {
					return js.Value{}, err
				}
				if err := m.incRef(name); err != nil {
					return js.Value{}, err
				}
			}
			if stores, err = m.get(this, "_stores"); err != nil {
				return js.Value{}, err
			}
			_, err = m.invoke(stores, "set", "this._stores.set", store, transform)
			return js.Value{}, err
		}},
		{"unbindStore", 1, func(call js.FunctionCall) (js.Value, error) {
			this, store := call.This, call.Argument(0)
			stores, err := m.get(this, "_stores")
			if err != nil {
				return js.Value{}, err
			}
			has, err := m.invoke(stores, "has", "this._stores.has", store)
			if err != nil {
				return js.Value{}, err
			}
			if !has.ToBoolean() {
				return m.val(false), nil
			}
			if stores, err = m.get(this, "_stores"); err != nil {
				return js.Value{}, err
			}
			if _, err := m.invoke(stores, "delete", "this._stores.delete", store); err != nil {
				return js.Value{}, err
			}
			name, err := m.nameOf(this)
			if err != nil {
				return js.Value{}, err
			}
			if err := m.decRef(name); err != nil {
				return js.Value{}, err
			}
			return m.val(true), m.maybeMarkInactive(this)
		}},
	}
	for _, md := range methods {
		if err := m.method(proto, md.name, md.length, md.fn); err != nil {
			return err
		}
	}
	if _, err := m.getter(proto, "hasSubscribers", func(js.FunctionCall) (js.Value, error) { return m.val(true), nil }); err != nil {
		return err
	}
	if err := m.scopedMethod(proto, "publish", 1, func(call js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.publish(call.This, call.Argument(0))
	}); err != nil {
		return err
	}
	return m.scopedMethod(proto, "runStores", 3, m.runStores)
}

func (m *dcMod) installChannel() error {
	ctor, proto, err := m.class("Channel", 1, func(call js.FunctionCall) (js.Value, error) {
		this, name := call.This, call.Argument(0)
		for _, f := range []struct {
			k string
			v js.Value
		}{{"_subscribers", js.Value{}}, {"_stores", js.Value{}}, {"name", name}} {
			if err := m.set(this, f.k, f.v); err != nil {
				return js.Value{}, err
			}
		}
		return js.Value{}, m.store(name, this)
	})
	if err != nil {
		return err
	}
	m.channelCtor, m.channelProto = ctor, proto
	hasInstance, err := m.r.Symbol("hasInstance")
	if err != nil {
		return err
	}
	hi, err := m.r.NewMethod("[Symbol.hasInstance]", 1, func(call js.FunctionCall) (js.Value, error) {
		p, err := m.prim("ObjectGetPrototypeOf", call.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		return m.val(p.SameAs(m.channelProto) || p.SameAs(m.activeProto)), nil
	})
	if err != nil {
		return err
	}
	if err := ctor.DefineDataProperty(hasInstance, hi, true, false, true); err != nil {
		return err
	}
	activate := func(name string, args int, at dcs) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			if err := m.markActive(call.This); err != nil {
				return js.Value{}, err
			}
			return m.inV(at, call.This, func() (js.Value, error) {
				return m.invoke(call.This, name, "this."+name, call.Arguments[:min(args, len(call.Arguments))]...)
			})
		}
	}
	never := func(js.FunctionCall) (js.Value, error) { return m.val(false), nil }
	for _, md := range []struct {
		name   string
		length int
		fn     js.Func
	}{{"subscribe", 1, activate("subscribe", 1, dcsSubscribeActivate)}, {"unsubscribe", 0, never},
		{"bindStore", 2, activate("bindStore", 2, dcsBindStoreActivate)}, {"unbindStore", 0, never}} {
		if err := m.method(proto, md.name, md.length, md.fn); err != nil {
			return err
		}
	}
	if m.neverGetter, err = m.getter(proto, "hasSubscribers", never); err != nil {
		return err
	}
	m.neverGetter = m.neverGetter.Keep()
	if err := m.scopedMethod(proto, "publish", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil }); err != nil {
		return err
	}
	return m.scopedMethod(proto, "runStores", 3, func(call js.FunctionCall) (js.Value, error) {
		args, err := m.restArray(call, 3)
		if err != nil {
			return js.Value{}, err
		}
		return m.inV(dcsIdleRunStores, call.This, func() (js.Value, error) { return m.apply(call.Argument(1), call.Argument(2), args) })
	})
}

// channel is diagnostics_channel.channel(name), called with receiver this.
func (m *dcMod) channel(name, this js.Value) (js.Value, error) {
	ch, err := m.lookup(name)
	if err != nil || ch.ToBoolean() {
		return ch, err
	}
	if !name.IsString() && !name.IsSymbol() {
		return js.Value{}, m.in(dcsChannelThrow, this, func() error {
			return nerrors.ArgType(m.r, "channel", []string{"string", "symbol"}, name)
		})
	}
	return m.r.Construct(m.channelCtor, m.channelCtor, name)
}

func (m *dcMod) tracingChannelFrom(nameOrChannels js.Value, name string) (js.Value, error) {
	if nameOrChannels.IsString() {
		return m.inV(dcsFromChannel, js.Value{}, func() (js.Value, error) {
			return m.channel(m.val("tracing:"+nameOrChannels.String()+":"+name), js.Value{})
		})
	}
	if nameOrChannels.IsObject() && !nameOrChannels.IsFunction() {
		return m.inV(dcsFromGet, js.Value{}, func() (js.Value, error) {
			ch, err := nameOrChannels.Get(name)
			if err != nil {
				return js.Value{}, err
			}
			m.move(dcsFromAssert)
			ok, err := m.r.InstanceOf(ch, m.channelCtor)
			if err != nil {
				return js.Value{}, err
			}
			if !ok {
				return js.Value{}, m.in(dcsAssertThrow, js.Value{}, func() error {
					return nerrors.ArgType(m.r, "nameOrChannels."+name, []string{"Channel"}, ch)
				})
			}
			return ch, nil
		})
	}
	return js.Value{}, m.in(dcsFromThrow, js.Value{}, func() error {
		return nerrors.ArgType(m.r, "nameOrChannels", []string{"string", "object", "TracingChannel"}, nameOrChannels)
	})
}

// traced is a TracingChannel's channels, as `const { start, end, ... } = this` reads them.
type traced struct{ start, end, asyncStart, asyncEnd, error js.Value }

func (m *dcMod) channelsOf(this js.Value, names ...string) (traced, error) {
	var t traced
	for _, n := range names {
		v, err := m.get(this, n)
		if err != nil {
			return traced{}, err
		}
		switch n {
		case "start":
			t.start = v
		case "end":
			t.end = v
		case "asyncStart":
			t.asyncStart = v
		case "asyncEnd":
			t.asyncEnd = v
		case "error":
			t.error = v
		}
	}
	return t, nil
}

func (m *dcMod) publishTo(ch js.Value, name string, context js.Value) error {
	_, err := m.invoke(ch, "publish", name+".publish", context)
	return err
}

// guarded runs body as `try { body } catch (err) { context.error = err; error.publish(context);
// throw err } finally { end.publish(context) }` does, in the frame of the arrow node runs it in,
// body starting at the call at.apply.
func (m *dcMod) guarded(t traced, context js.Value, at guardSites, body func() (js.Value, error)) (js.Value, error) {
	return m.inV(at.apply, js.Value{}, func() (js.Value, error) {
		res, err := body()
		if err != nil {
			v, ok := thrown(err)
			if !ok {
				return js.Value{}, err
			}
			m.move(at.errorSet)
			if cerr := m.set(context, "error", v); cerr != nil {
				err = cerr
			} else {
				m.move(at.errorPublish)
				if cerr := m.publishTo(t.error, "error", context); cerr != nil {
					err = cerr
				}
			}
		}
		m.move(at.end)
		if ferr := m.publishTo(t.end, "end", context); ferr != nil {
			return js.Value{}, ferr
		}
		return res, err
	})
}

// traced is this.hasSubscribers for a tracing channel this, as a trace method reads it: what the
// getters answer, told without running them where they are the tracing and inactive channels' own
// (the check js.FastTraceSync makes), the channels data properties.
func (m *dcMod) traced(this js.Value) (bool, error) {
	r := m.r
	if g, ok := r.Getter(this.Raw(), m.kHasSubscribers); ok && g.SameObject(m.tracingGetter.Raw()) {
		inactive := true
		for _, k := range m.kEvents {
			ch, ok := r.DataProperty(this.Raw(), k)
			if !ok {
				inactive = false
				break
			}
			if ch.IsNullish() {
				continue
			}
			if g, ok := r.Getter(ch, m.kHasSubscribers); !ok || !g.SameObject(m.neverGetter.Raw()) {
				inactive = false
				break
			}
		}
		if inactive {
			return false, nil
		}
	}
	has, err := m.get(this, "hasSubscribers")
	return has.ToBoolean(), err
}

func (m *dcMod) hasSubscribers(this js.Value) (js.Value, error) {
	var v js.Value
	for _, n := range traceEvents {
		ch, err := m.get(this, n)
		if err != nil {
			return js.Value{}, err
		}
		v = js.Value{}
		if !ch.IsNullish() {
			if v, err = ch.Get("hasSubscribers"); err != nil {
				return js.Value{}, err
			}
		}
		if v.ToBoolean() {
			return v, nil
		}
	}
	return v, nil
}

// installShared makes the functions the tracing methods bind their state to.
func (m *dcMod) installShared() error {
	r := m.r
	for _, f := range []struct {
		name string
		fn   js.Func
	}{
		{"run", m.run},
		{"storeRun", m.storeRun},
		{"uncaughtTick", func(call js.FunctionCall) (js.Value, error) {
			if TriggerUncaught == nil {
				return js.Value{}, r.Throw(call.Argument(0))
			}
			return js.Value{}, TriggerUncaught(r, call.Argument(0), false)
		}},
		// traceSyncBody(end, error, context, fn, thisArg, args)
		{"traceSyncBody", func(call js.FunctionCall) (js.Value, error) {
			t := traced{end: call.Argument(0), error: call.Argument(1)}
			context, fn, thisArg, args := call.Argument(2), call.Argument(3), call.Argument(4), call.Argument(5)
			return m.guarded(t, context, traceSyncGuard, func() (js.Value, error) {
				res, err := m.apply(fn, thisArg, args)
				if err != nil {
					return js.Value{}, err
				}
				m.move(dcsTraceSyncResult)
				return res, m.set(context, "result", res)
			})
		}},
		// tracePromiseBody(end, error, context, fn, thisArg, args, resolve, reject)
		{"tracePromiseBody", func(call js.FunctionCall) (js.Value, error) {
			t := traced{end: call.Argument(0), error: call.Argument(1)}
			context, fn, thisArg, args := call.Argument(2), call.Argument(3), call.Argument(4), call.Argument(5)
			resolve, reject := call.Argument(6), call.Argument(7)
			return m.guarded(t, context, tracePromiseGuard, func() (js.Value, error) {
				promise, err := m.apply(fn, thisArg, args)
				if err != nil {
					return js.Value{}, err
				}
				m.move(dcsTracePromiseInstanceOf)
				isPromise, err := r.InstanceOf(promise, m.p["Promise"])
				if err != nil {
					return js.Value{}, err
				}
				if !isPromise {
					m.move(dcsTracePromiseResolve)
					if promise, err = m.prim("PromiseResolve", promise); err != nil {
						return js.Value{}, err
					}
				}
				m.move(dcsTracePromiseThen)
				return m.prim("PromisePrototypeThen", promise, resolve, reject)
			})
		}},
		// tracePromiseReject(context, error, asyncStart, asyncEnd)(e)
		{"tracePromiseReject", func(call js.FunctionCall) (js.Value, error) {
			context, errorCh, asyncStart, asyncEnd := call.Argument(0), call.Argument(1), call.Argument(2), call.Argument(3)
			e := call.Argument(4)
			return m.inV(dcsRejectErrorSet, js.Value{}, func() (js.Value, error) {
				if err := m.set(context, "error", e); err != nil {
					return js.Value{}, err
				}
				for _, p := range []struct {
					ch   js.Value
					name string
					at   dcs
				}{{errorCh, "error", dcsRejectErrorPublish}, {asyncStart, "asyncStart", dcsRejectAsyncStart}, {asyncEnd, "asyncEnd", dcsRejectAsyncEnd}} {
					m.move(p.at)
					if err := m.publishTo(p.ch, p.name, context); err != nil {
						return js.Value{}, err
					}
				}
				m.move(dcsRejectPromise)
				return m.prim("PromiseReject", e)
			})
		}},
		// tracePromiseResolve(context, asyncStart, asyncEnd)(result)
		{"tracePromiseResolve", func(call js.FunctionCall) (js.Value, error) {
			context, asyncStart, asyncEnd := call.Argument(0), call.Argument(1), call.Argument(2)
			res := call.Argument(3)
			return m.inV(dcsResolveResult, js.Value{}, func() (js.Value, error) {
				if err := m.set(context, "result", res); err != nil {
					return js.Value{}, err
				}
				m.move(dcsResolveAsyncStart)
				if err := m.publishTo(asyncStart, "asyncStart", context); err != nil {
					return js.Value{}, err
				}
				m.move(dcsResolveAsyncEnd)
				return res, m.publishTo(asyncEnd, "asyncEnd", context)
			})
		}},
	} {
		if err := m.share(f.name, f.fn); err != nil {
			return err
		}
	}
	return nil
}

func (m *dcMod) installTracing() error {
	r := m.r
	ctor, proto, err := m.class("TracingChannel", 1, func(call js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.in(dcsTracingFrom, call.This, func() error {
			for _, n := range traceEvents {
				ch, err := m.tracingChannelFrom(call.Argument(0), n)
				if err != nil {
					return err
				}
				if err := call.This.DefineDataProperty(n, ch, false, false, false); err != nil {
					return err
				}
			}
			return nil
		})
	})
	if err != nil {
		return err
	}
	m.tracingCtor = ctor
	tracingGetter, err := m.getter(proto, "hasSubscribers", func(call js.FunctionCall) (js.Value, error) {
		return m.hasSubscribers(call.This)
	})
	if err != nil {
		return err
	}
	m.tracingGetter = tracingGetter.Keep()
	// handlerLoop is subscribe's and unsubscribe's loop, `this[name]?.verb(handlers[name])` for each
	// handler set: whether every call answered true.
	handlerLoop := func(call js.FunctionCall, verb string, at handlerSites) (bool, error) {
		done := true
		err := m.in(at.handler, call.This, func() error {
			handlers := call.Argument(0)
			for _, n := range traceEvents {
				m.move(at.handler)
				h, err := m.get(handlers, n)
				if err != nil {
					return err
				}
				if !h.ToBoolean() {
					continue
				}
				m.move(at.this)
				ch, err := m.get(call.This, n)
				if err != nil {
					return err
				}
				ok := false
				if !ch.IsNullish() {
					m.move(at.call)
					f, err := m.get(ch, verb)
					if err != nil {
						return err
					}
					m.move(at.arg)
					if h, err = m.get(handlers, n); err != nil {
						return err
					}
					m.move(at.call)
					if !f.IsFunction() {
						return m.r.ThrowTypeError("this[name]?.%s is not a function", verb)
					}
					res, err := f.Call(ch, h)
					if err != nil {
						return err
					}
					ok = res.ToBoolean()
				}
				if !ok {
					done = false
				}
			}
			return nil
		})
		return done, err
	}
	if err := m.method(proto, "subscribe", 1, func(call js.FunctionCall) (js.Value, error) {
		_, err := handlerLoop(call, "subscribe", subscribeSites)
		return js.Value{}, err
	}); err != nil {
		return err
	}
	if err := m.method(proto, "unsubscribe", 1, func(call js.FunctionCall) (js.Value, error) {
		done, err := handlerLoop(call, "unsubscribe", unsubscribeSites)
		return m.val(done), err
	}); err != nil {
		return err
	}
	contextArg := func(v js.Value) (js.Value, error) {
		if v.IsUndefined() {
			return r.NewObject()
		}
		return v, nil
	}
	runStores := func(ch, context js.Value, body js.Func) (js.Value, error) {
		f, err := r.NewMethod("", 0, body)
		if err != nil {
			return js.Value{}, err
		}
		return m.invoke(ch, "runStores", "start.runStores", context, f)
	}
	// untraced is a trace method's call of fn when the channel has no subscribers, ReflectApply(fn,
	// thisArg, args) with args the arguments from from on: a direct call of a function, which makes
	// neither the context nor the arguments' array (nothing could see them).
	untraced := func(call js.FunctionCall, from int, fn, thisArg js.Value) (js.Value, error) {
		var rest []js.Value
		if len(call.Arguments) > from {
			rest = call.Arguments[from:]
		}
		if fn.IsFunction() {
			return fn.Call(thisArg, rest...)
		}
		args, err := m.r.NewArray(rest...)
		if err != nil {
			return js.Value{}, err
		}
		return m.apply(fn, thisArg, args)
	}
	if err := m.scopedMethod(proto, "traceSync", 1, func(call js.FunctionCall) (js.Value, error) {
		fn, thisArg := call.Argument(0), call.Argument(2)
		if has, err := m.traced(call.This); err != nil || !has {
			if err != nil {
				return js.Value{}, err
			}
			return m.inV(dcsTraceSyncApply, call.This, func() (js.Value, error) { return untraced(call, 3, fn, thisArg) })
		}
		context, err := contextArg(call.Argument(1))
		if err != nil {
			return js.Value{}, err
		}
		args, err := m.restArray(call, 3)
		if err != nil {
			return js.Value{}, err
		}
		t, err := m.channelsOf(call.This, "start", "end", "error")
		if err != nil {
			return js.Value{}, err
		}
		body, err := m.bind("traceSyncBody", t.end, t.error, context, fn, thisArg, args)
		if err != nil {
			return js.Value{}, err
		}
		return m.inV(dcsTraceSyncRunStores, call.This, func() (js.Value, error) {
			return m.invoke(t.start, "runStores", "start.runStores", context, body)
		})
	}); err != nil {
		return err
	}
	traceSync, err := proto.Get("traceSync")
	if err != nil {
		return err
	}
	keys := append(traceEvents[:], "hasSubscribers")
	if err := r.SetFastPath(traceSync, js.FastTraceSync, js.FastPathData{Keys: keys, Values: []js.Value{proto, tracingGetter, m.channelProto, m.neverGetter}}); err != nil {
		return err
	}
	if err := r.SetCallFrame(traceSync, m.site(dcsTraceSyncApply)); err != nil {
		return err
	}
	if err := m.scopedMethod(proto, "tracePromise", 1, func(call js.FunctionCall) (js.Value, error) {
		fn, thisArg := call.Argument(0), call.Argument(2)
		if has, err := m.traced(call.This); err != nil || !has {
			if err != nil {
				return js.Value{}, err
			}
			return m.inV(dcsTracePromiseApply, call.This, func() (js.Value, error) { return untraced(call, 3, fn, thisArg) })
		}
		context, err := contextArg(call.Argument(1))
		if err != nil {
			return js.Value{}, err
		}
		args, err := m.restArray(call, 3)
		if err != nil {
			return js.Value{}, err
		}
		t, err := m.channelsOf(call.This, "start", "end", "asyncStart", "asyncEnd", "error")
		if err != nil {
			return js.Value{}, err
		}
		reject, err := m.bind("tracePromiseReject", context, t.error, t.asyncStart, t.asyncEnd)
		if err != nil {
			return js.Value{}, err
		}
		resolve, err := m.bind("tracePromiseResolve", context, t.asyncStart, t.asyncEnd)
		if err != nil {
			return js.Value{}, err
		}
		body, err := m.bind("tracePromiseBody", t.end, t.error, context, fn, thisArg, args, resolve, reject)
		if err != nil {
			return js.Value{}, err
		}
		return m.inV(dcsTracePromiseRunStores, call.This, func() (js.Value, error) {
			return m.invoke(t.start, "runStores", "start.runStores", context, body)
		})
	}); err != nil {
		return err
	}
	return m.method(proto, "traceCallback", 1, func(call js.FunctionCall) (js.Value, error) {
		fn, thisArg := call.Argument(0), call.Argument(3)
		position := call.Argument(1)
		if position.IsUndefined() {
			position = m.val(-1)
		}
		if has, err := m.traced(call.This); err != nil || !has {
			if err != nil {
				return js.Value{}, err
			}
			return m.inV(dcsTraceCallbackApply, call.This, func() (js.Value, error) { return untraced(call, 4, fn, thisArg) })
		}
		context, err := contextArg(call.Argument(2))
		if err != nil {
			return js.Value{}, err
		}
		args, err := m.restArray(call, 4)
		if err != nil {
			return js.Value{}, err
		}
		t, err := m.channelsOf(call.This, "start", "end", "asyncStart", "asyncEnd", "error")
		if err != nil {
			return js.Value{}, err
		}
		callback, err := m.prim("ArrayPrototypeAt", args, position)
		if err != nil {
			return js.Value{}, err
		}
		if err := m.in(dcsTraceCallbackValidate, call.This, func() error { return nerrors.ValidateFunction(r, callback, "callback") }); err != nil {
			return js.Value{}, err
		}
		wrapped, err := r.NewFunction("wrappedCallback", func(c js.FunctionCall) (js.Value, error) {
			e, res := c.Argument(0), c.Argument(1)
			return js.Value{}, m.in(dcsWrappedErrorSet, c.This, func() error {
				if e.ToBoolean() {
					if err := m.set(context, "error", e); err != nil {
						return err
					}
					m.move(dcsWrappedErrorPublish)
					if err := m.publishTo(t.error, "error", context); err != nil {
						return err
					}
				} else {
					m.move(dcsWrappedResult)
					if err := m.set(context, "result", res); err != nil {
						return err
					}
				}
				cbArgs, err := r.NewArray(c.Arguments...)
				if err != nil {
					return err
				}
				body, err := r.NewMethod("", 0, func(js.FunctionCall) (js.Value, error) {
					return m.inV(dcsWrappedBodyApply, js.Value{}, func() (js.Value, error) {
						res, err := m.apply(callback, c.This, cbArgs)
						m.move(dcsWrappedBodyEnd)
						if ferr := m.publishTo(t.asyncEnd, "asyncEnd", context); ferr != nil {
							return js.Value{}, ferr
						}
						return res, err
					})
				})
				if err != nil {
					return err
				}
				m.move(dcsWrappedRunStores)
				_, err = m.invoke(t.asyncStart, "runStores", "asyncStart.runStores", context, body)
				return err
			})
		})
		if err != nil {
			return js.Value{}, err
		}
		if err := wrapped.DefineDataProperty("length", m.val(2), false, false, true); err != nil {
			return js.Value{}, err
		}
		if _, err := m.prim("ArrayPrototypeSplice", args, position, m.val(1), wrapped); err != nil {
			return js.Value{}, err
		}
		return m.inV(dcsTraceCallbackRunStores, call.This, func() (js.Value, error) {
			return runStores(t.start, context, func(js.FunctionCall) (js.Value, error) {
				return m.guarded(t, context, traceCallbackGuard, func() (js.Value, error) { return m.apply(fn, thisArg, args) })
			})
		})
	})
}

func requireDiagnosticsChannel(r *js.Runtime, module js.Value) error {
	prim, err := Primordials(r)
	if err != nil {
		return err
	}
	m := &dcMod{r: r, entries: map[float64]*dcEntry{}, p: map[string]js.Value{}, fns: map[string]js.Value{}}
	if m.kHasSubscribers, err = r.PropKey("hasSubscribers"); err != nil {
		return err
	}
	for i, n := range traceEvents {
		if m.kEvents[i], err = r.PropKey(n); err != nil {
			return err
		}
	}
	for _, name := range []string{"ArrayPrototypeAt", "ArrayPrototypeIndexOf", "ArrayPrototypePush", "ArrayPrototypePushApply",
		"ArrayPrototypeSlice", "ArrayPrototypeSplice", "ObjectGetPrototypeOf", "Promise", "PromisePrototypeThen", "PromiseReject",
		"PromiseResolve", "ReflectApply", "SafeFinalizationRegistry", "SafeMap", "SafeWeakRef"} {
		if m.p[name], err = prim.Get(name); err != nil {
			return err
		}
	}
	for _, sm := range []struct{ class, method string }{{"SafeMap", "get"}, {"SafeMap", "set"}, {"SafeMap", "delete"},
		{"SafeWeakRef", "deref"}, {"SafeFinalizationRegistry", "register"}} {
		proto, err := m.p[sm.class].Get("prototype")
		if err != nil {
			return err
		}
		f, err := proto.Get(sm.method)
		if err != nil {
			return err
		}
		m.p[sm.class+"."+sm.method] = f
	}
	if m.channels, err = r.Construct(m.p["SafeMap"], m.p["SafeMap"]); err != nil {
		return err
	}
	cleanup, err := r.NewMethod("", 1, func(call js.FunctionCall) (js.Value, error) {
		key := call.Argument(0)
		if e, err := m.entry(key); err != nil {
			return js.Value{}, err
		} else if e != nil {
			for id, x := range m.entries {
				if x == e {
					delete(m.entries, id)
				}
			}
		}
		_, err := m.call("SafeMap.delete", m.channels, key)
		return js.Value{}, err
	})
	if err != nil {
		return err
	}
	if m.finalizers, err = r.Construct(m.p["SafeFinalizationRegistry"], m.p["SafeFinalizationRegistry"], cleanup); err != nil {
		return err
	}
	if err := m.installShared(); err != nil {
		return err
	}
	if err := m.installActive(); err != nil {
		return err
	}
	if err := m.installChannel(); err != nil {
		return err
	}
	if err := m.installTracing(); err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	fns := []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"channel", 1, func(call js.FunctionCall) (js.Value, error) { return m.channel(call.Argument(0), call.This) }},
		{"hasSubscribers", 1, func(call js.FunctionCall) (js.Value, error) {
			ch, err := m.lookup(call.Argument(0))
			if err != nil || !ch.ToBoolean() {
				return m.val(false), err
			}
			return ch.Get("hasSubscribers")
		}},
		{"subscribe", 2, func(call js.FunctionCall) (js.Value, error) {
			return m.inV(dcsSubscribeChannel, call.This, func() (js.Value, error) {
				ch, err := m.channel(call.Argument(0), js.Value{})
				if err != nil {
					return js.Value{}, err
				}
				m.move(dcsSubscribeCall)
				return m.invoke(ch, "subscribe", "channel(...).subscribe", call.Argument(1))
			})
		}},
		{"tracingChannel", 1, func(call js.FunctionCall) (js.Value, error) {
			return m.inV(dcsTracingChannel, call.This, func() (js.Value, error) {
				return r.Construct(m.tracingCtor, m.tracingCtor, call.Argument(0))
			})
		}},
		{"unsubscribe", 2, func(call js.FunctionCall) (js.Value, error) {
			return m.inV(dcsUnsubscribeChannel, call.This, func() (js.Value, error) {
				ch, err := m.channel(call.Argument(0), js.Value{})
				if err != nil {
					return js.Value{}, err
				}
				m.move(dcsUnsubscribeCall)
				return m.invoke(ch, "unsubscribe", "channel(...).unsubscribe", call.Argument(1))
			})
		}},
	}
	for _, f := range fns {
		v, err := r.NewFunction(f.name, f.fn)
		if err != nil {
			return err
		}
		if err := v.DefineDataProperty("length", m.val(f.length), false, false, true); err != nil {
			return err
		}
		if err := exports.Set(f.name, v); err != nil {
			return err
		}
	}
	if err := exports.Set("Channel", m.channelCtor); err != nil {
		return err
	}
	return module.Set("exports", exports)
}
