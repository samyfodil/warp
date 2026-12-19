package eventtarget

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// abortMod is internal/abort_controller's state for one runtime. A signal keeps its state where node
// keeps it, under the module's symbols; a controller keeps its #signal in an internal field.
type abortMod struct {
	m *mod

	kAborted, kReason, kCloneData, kTimeout, kMakeTransferable, kComposite    js.Value
	kSourceSignals, kDependantSignals, kTransfer, kTransferList, kDeserialize js.Value
	transferMode, converters                                                  js.Value

	signalCtor, signalProto, controllerCtor, controllerProto js.Value
	newListener, removeListener                              js.Value

	signalTemplate                         *js.ObjectTemplate
	timeoutFn, sendAbortFn, receiveAbortFn *js.FunctionTemplate

	setAdd, setDelete, setHas, setSize js.Value
	gcPersistentSignals                js.Value

	// Made on first need.
	domException, clearTimeoutRegistry, messageChannel js.Value
	dependantRegistry, sourceRegistry                  js.Value
	tm                                                 *eventloop.Timers

	exports js.Value
}

func loadAbortController(r *js.Runtime, module js.Value) error {
	m, err := modOf(r)
	if err != nil {
		return err
	}
	a, err := m.abortMod()
	if err != nil {
		return err
	}
	return module.Set("exports", a.exports)
}

func (a *abortMod) setup() error {
	m, r := a.m, a.m.r
	var err error
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{
		{&a.kAborted, "kAborted"}, {&a.kReason, "kReason"}, {&a.kCloneData, "kCloneData"}, {&a.kTimeout, "kTimeout"},
		{&a.kMakeTransferable, "kMakeTransferable"}, {&a.kComposite, "kComposite"}, {&a.kSourceSignals, "kSourceSignals"},
		{&a.kDependantSignals, "kDependantSignals"},
	} {
		if *s.dst, err = r.NewSymbol(s.desc); err != nil {
			return err
		}
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	for _, p := range []struct {
		dst  *js.Value
		name string
	}{{&a.setAdd, "SetPrototypeAdd"}, {&a.setDelete, "SetPrototypeDelete"}, {&a.setHas, "SetPrototypeHas"},
		{&a.setSize, "SetPrototypeGetSize"}} {
		if *p.dst, err = prim.Get(p.name); err != nil {
			return err
		}
	}
	if a.gcPersistentSignals, err = r.New(m.setCtor); err != nil {
		return err
	}
	transferable, err := builtin.Require(r, "internal/worker/js_transferable")
	if err != nil {
		return err
	}
	for _, s := range []struct {
		dst  *js.Value
		name string
	}{{&a.kTransfer, "kTransfer"}, {&a.kTransferList, "kTransferList"}, {&a.kDeserialize, "kDeserialize"}} {
		if *s.dst, err = transferable.Get(s.name); err != nil {
			return err
		}
	}
	if a.transferMode, err = builtin.PrivateSymbol(r, "transfer_mode_private_symbol"); err != nil {
		return err
	}
	if a.converters, err = m.webidl.Get("converters"); err != nil {
		return err
	}
	a.signalTemplate = r.NewObjectTemplate()
	for _, k := range []js.Value{m.kEvents, m.kMaxListeners, m.kMaxListenersWarned, m.kHandlers, a.kAborted, a.kReason, a.kComposite} {
		if err := a.signalTemplate.Set(k, m.null); err != nil {
			return err
		}
	}
	if a.timeoutFn, err = r.NewFunctionTemplate("", 0, a.timeoutFired); err != nil {
		return err
	}
	if a.sendAbortFn, err = r.NewFunctionTemplate("", 0, a.sendAbort); err != nil {
		return err
	}
	if a.receiveAbortFn, err = r.NewFunctionTemplate("", 1, a.receiveAbort); err != nil {
		return err
	}
	if err := a.installSignal(); err != nil {
		return err
	}
	if err := a.installController(); err != nil {
		return err
	}
	return a.makeExports()
}

// newSignal is new AbortSignal(kDontThrowSymbol, { aborted, reason, transferable, composite }).
func (a *abortMod) newSignal(aborted bool, reason js.Value, transferable, composite bool) (js.Value, error) {
	m, r := a.m, a.m.r
	events, err := m.newSafeMap()
	if err != nil {
		return js.Value{}, err
	}
	handlers, err := m.newSafeMap()
	if err != nil {
		return js.Value{}, err
	}
	s, err := a.signalTemplate.NewInstanceWith(a.signalProto, events, r.Number(0), r.Bool(false), handlers, r.Bool(aborted), reason, r.Bool(composite))
	if err != nil || !transferable {
		return s, err
	}
	return s, a.markTransferable(s)
}

// markTransferable is markTransferMode(obj, false, true).
func (a *abortMod) markTransferable(obj js.Value) error {
	if !obj.IsObject() {
		return nil
	}
	return obj.SetKeyValue(a.transferMode, a.m.r.Number(1))
}

// abortedOf is obj?.[kAborted], undefined for no signal.
func (a *abortMod) abortedOf(obj js.Value) (js.Value, error) {
	if obj.IsNullish() {
		return js.Value{}, nil
	}
	return obj.GetKey(a.kAborted)
}

// validateThis is node's validateThisAbortSignal(this) for a member whose frame is at.
func (a *abortMod) validateThis(this js.Value, at js.FrameSite) error {
	v, err := a.abortedOf(this)
	if err != nil || !v.IsUndefined() {
		return err
	}
	r := a.m.r
	return r.InFrame(at, this, func() error {
		return r.InFrame(a.m.sites.validateThis, js.Value{}, func() error { return errors.InvalidThis(r, "AbortSignal") })
	})
}

// newDOMException is new DOMException(message, name).
func (a *abortMod) newDOMException(message, name string) (js.Value, error) {
	m, r := a.m, a.m.r
	if !a.domException.IsObject() {
		var ctor js.Value
		err := r.Unscoped(func() error {
			messaging, err := builtin.Binding(r, "messaging")
			if err != nil {
				return err
			}
			ctor, err = messaging.Get("DOMException")
			return err
		})
		if err != nil {
			return js.Value{}, err
		}
		a.domException = ctor.Keep()
	}
	return r.New(a.domException, m.str(message), m.str(name))
}

// abortError is the default reason, new DOMException('This operation was aborted', 'AbortError'),
// made in the frame at.
func (a *abortMod) abortError(this js.Value, at js.FrameSite) (js.Value, error) {
	var reason js.Value
	return reason, a.m.r.InFrame(at, this, func() (err error) {
		reason, err = a.newDOMException("This operation was aborted", "AbortError")
		return err
	})
}

// minusOne is customInspect's `options.depth === null ? null : options.depth - 1`.
func (m *mod) minusOne(d js.Value) (js.Value, error) {
	if d.IsNull() {
		return d, nil
	}
	n, err := d.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	return m.r.Number(n - 1), nil
}

// customInspect is node's customInspect(self, obj, depth, options), called at site.
func (a *abortMod) customInspect(site js.FrameSite, self, obj, depth, options js.Value) (js.Value, error) {
	m, r := a.m, a.m.r
	if neg, err := lessThanZero(depth); err != nil || neg {
		return self, err
	}
	var out js.Value
	return out, r.InFrame(site, self, func() error {
		return r.InFrame(m.sites.customInspect, js.Value{}, func() error {
			opts, err := m.inspectOptions(options, m.minusOne)
			if err != nil {
				return err
			}
			name, err := m.constructorName(self)
			if err != nil {
				return err
			}
			s, err := m.inspect.Call(js.Value{}, obj, opts)
			if err != nil {
				return err
			}
			out = m.str(name + " " + s.String())
			return nil
		})
	})
}

func (a *abortMod) installSignal() error {
	m, r, s := a.m, a.m.r, &a.m.sites
	var err error
	if a.signalCtor, err = goutil.Class(r, "AbortSignal", 0, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.InFrame(s.newSignal, c.This, func() error {
			return errors.Coded(r, "TypeError", "ERR_ILLEGAL_CONSTRUCTOR", "Illegal constructor")
		})
	}); err != nil {
		return err
	}
	a.signalCtor = a.signalCtor.Keep()
	if err := goutil.Extends(a.signalCtor, m.targetCtor); err != nil {
		return err
	}
	if a.signalProto, err = a.signalCtor.Get("prototype"); err != nil {
		return err
	}
	a.signalProto = a.signalProto.Keep()
	p := a.signalProto
	if err := m.defineAccessor(p, "aborted", true, func(c js.FunctionCall) (js.Value, error) {
		if err := a.validateThis(c.This, s.aborted); err != nil {
			return js.Value{}, err
		}
		v, err := c.This.GetKey(a.kAborted)
		return r.Bool(v.ToBoolean()), err
	}, nil); err != nil {
		return err
	}
	if err := m.defineAccessor(p, "reason", false, func(c js.FunctionCall) (js.Value, error) {
		if err := a.validateThis(c.This, s.reason); err != nil {
			return js.Value{}, err
		}
		return c.This.GetKey(a.kReason)
	}, nil); err != nil {
		return err
	}
	if _, err := m.defineMethod(p, "throwIfAborted", "throwIfAborted", 0, false, func(c js.FunctionCall) (js.Value, error) {
		if err := a.validateThis(c.This, s.throwIfAborted); err != nil {
			return js.Value{}, err
		}
		v, err := c.This.GetKey(a.kAborted)
		if err != nil || !v.ToBoolean() {
			return js.Value{}, err
		}
		reason, err := c.This.GetKey(a.kReason)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, r.Throw(reason)
	}); err != nil {
		return err
	}
	if _, err := m.defineMethod(p, m.inspectCustom, symbolName(m.inspectCustom), 2, false, func(c js.FunctionCall) (js.Value, error) {
		var aborted js.Value
		err := r.InFrame(s.signalInspectRead, c.This, func() (err error) {
			aborted, err = goutil.Get(r, c.This, m.keys.aborted.Value())
			return err
		})
		if err != nil {
			return js.Value{}, err
		}
		obj, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := obj.Set("aborted", aborted); err != nil {
			return js.Value{}, err
		}
		return a.customInspect(s.signalInspect, c.This, obj, c.Argument(0), c.Argument(1))
	}); err != nil {
		return err
	}
	if a.newListener, err = m.defineMethod(p, m.kNewListener, symbolName(m.kNewListener), 7, false, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, a.signalNewListener(c.This, sizeArg(c.Argument(0)), c.Argument(1), c.Argument(6))
	}); err != nil {
		return err
	}
	a.newListener = a.newListener.Keep()
	if a.removeListener, err = m.defineMethod(p, m.kRemoveListener, symbolName(m.kRemoveListener), 4, false, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, a.signalRemoveListener(c.This, sizeArg(c.Argument(0)), c.Argument(1))
	}); err != nil {
		return err
	}
	a.removeListener = a.removeListener.Keep()
	for _, mt := range []struct {
		key    js.Value
		length int
		fn     js.Func
	}{{a.kTransfer, 0, a.transfer}, {a.kTransferList, 0, a.transferList}, {a.kDeserialize, 1, a.deserialize}} {
		if _, err := m.defineMethod(p, mt.key, symbolName(mt.key), mt.length, false, mt.fn); err != nil {
			return err
		}
	}
	if err := p.DefineDataProperty(m.toStringTag, m.str("AbortSignal"), false, false, true); err != nil {
		return err
	}
	if _, err := m.defineEventHandlerFn(js.FunctionCall{Arguments: []js.Value{p, m.abortStr}}); err != nil {
		return err
	}
	for _, st := range []struct {
		name   string
		length int
		fn     js.Func
	}{{"abort", 0, a.staticAbort}, {"timeout", 1, a.staticTimeout}, {"any", 1, a.staticAny}} {
		if _, err := m.defineMethod(a.signalCtor, st.name, st.name, st.length, false, st.fn); err != nil {
			return err
		}
	}
	webidlCreate := func(name string, args ...js.Value) (js.Value, error) {
		f, err := m.webidl.Get(name)
		if err != nil {
			return js.Value{}, err
		}
		return f.Call(js.Value{}, args...)
	}
	iface, err := webidlCreate("createInterfaceConverter", m.str("AbortSignal"), p)
	if err != nil {
		return err
	}
	if err := a.converters.Set("AbortSignal", iface); err != nil {
		return err
	}
	seq, err := webidlCreate("createSequenceConverter", iface)
	if err != nil {
		return err
	}
	return a.converters.Set("sequence<AbortSignal>", seq)
}

// sizeArg is a size argument of [kNewListener] or [kRemoveListener] called from JS: -1, which no
// size test passes, for one that is no number.
func sizeArg(v js.Value) int {
	if !v.IsNumber() {
		return -1
	}
	n, err := v.ToNumber()
	if err != nil || n != float64(int(n)) {
		return -1
	}
	return int(n)
}

// timeoutOrComposite is `this[kTimeout] || (this[kComposite] && this[kSourceSignals]?.size)`.
func (a *abortMod) timeoutOrComposite(this js.Value) (bool, error) {
	t, err := this.GetKey(a.kTimeout)
	if err != nil || t.ToBoolean() {
		return t.ToBoolean(), err
	}
	c, err := this.GetKey(a.kComposite)
	if err != nil || !c.ToBoolean() {
		return false, err
	}
	sources, err := this.GetKey(a.kSourceSignals)
	if err != nil || sources.IsNullish() {
		return false, err
	}
	n, err := a.setSize.Call(js.Value{}, sources)
	return n.ToBoolean(), err
}

// signalNewListener is AbortSignal.prototype[kNewListener]: a timeout or composite signal that gets
// its first abort listener, a strong one, stays alive while it may abort.
func (a *abortMod) signalNewListener(this js.Value, size int, typ, weak js.Value) error {
	m, r, s := a.m, a.m.r, &a.m.sites
	if err := r.InFrame(s.signalNewListener, this, func() error { return m.targetNewListener(this, size, typ) }); err != nil {
		return err
	}
	persist, err := a.timeoutOrComposite(this)
	if err != nil || !persist || !typ.StrictEquals(m.abortStr) {
		return err
	}
	var aborted js.Value
	if err := r.InFrame(s.signalNewAborted, this, func() (err error) {
		aborted, err = goutil.Get(r, this, m.keys.aborted.Value())
		return err
	}); err != nil || aborted.ToBoolean() || weak.ToBoolean() || size != 1 {
		return err
	}
	_, err = a.setAdd.Call(js.Value{}, a.gcPersistentSignals, this)
	return err
}

// signalRemoveListener is AbortSignal.prototype[kRemoveListener].
func (a *abortMod) signalRemoveListener(this js.Value, size int, typ js.Value) error {
	persist, err := a.timeoutOrComposite(this)
	if err != nil || !persist || !typ.StrictEquals(a.m.abortStr) || size != 0 {
		return err
	}
	_, err = a.setDelete.Call(js.Value{}, a.gcPersistentSignals, this)
	return err
}

// staticAbort is AbortSignal.abort(reason = new DOMException(...)).
func (a *abortMod) staticAbort(c js.FunctionCall) (js.Value, error) {
	reason := c.Argument(0)
	if reason.IsUndefined() {
		var err error
		if reason, err = a.abortError(c.This, a.m.sites.abortStaticReason); err != nil {
			return js.Value{}, err
		}
	}
	return a.newSignal(true, reason, false, false)
}

// staticTimeout is AbortSignal.timeout(delay): a signal a timer that keeps neither it nor the
// process alive aborts.
func (a *abortMod) staticTimeout(c js.FunctionCall) (js.Value, error) {
	m, r, s := a.m, a.m.r, &a.m.sites
	delay := c.Argument(0)
	if err := r.InFrame(s.timeout, c.This, func() error { return errors.ValidateUint32(r, delay, "delay", false) }); err != nil {
		return js.Value{}, err
	}
	signal, err := a.newSignal(false, js.Value{}, false, false)
	if err != nil {
		return js.Value{}, err
	}
	if err := signal.SetKeyValue(a.kTimeout, r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	if err := a.loadTimers(); err != nil {
		return js.Value{}, err
	}
	ref, err := r.New(m.weakRefCtor, signal)
	if err != nil {
		return js.Value{}, err
	}
	data, err := m.newData(ref)
	if err != nil {
		return js.Value{}, err
	}
	cb, err := a.timeoutFn.New(data)
	if err != nil {
		return js.Value{}, err
	}
	timeout, err := a.tm.SetTimeout(cb, delay)
	if err != nil {
		return js.Value{}, err
	}
	unref, err := timeout.Get("unref")
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.call(unref, timeout, "timeout.unref"); err != nil {
		return js.Value{}, err
	}
	if _, err := m.registryRegister.Call(js.Value{}, a.clearTimeoutRegistry, signal, timeout); err != nil {
		return js.Value{}, err
	}
	return signal, nil
}

// loadTimers gets the loop's timers and the registry that clears a timeout once its signal is gone.
func (a *abortMod) loadTimers() error {
	if a.tm != nil {
		return nil
	}
	m, r := a.m, a.m.r
	return r.Unscoped(func() error {
		tm, err := eventloop.TimersOf(r)
		if err != nil {
			return err
		}
		timers, err := builtin.Require(r, "timers")
		if err != nil {
			return err
		}
		clear, err := timers.Get("clearTimeout")
		if err != nil {
			return err
		}
		registry, err := r.New(m.registryCtor, clear)
		if err != nil {
			return err
		}
		a.tm, a.clearTimeoutRegistry = tm, registry.Keep()
		return nil
	})
}

// timeoutFired is a timeout signal's timer callback: the signal, if it is still alive, aborts with a
// TimeoutError.
func (a *abortMod) timeoutFired(c js.FunctionCall) (js.Value, error) {
	m, r, s := a.m, a.m.r, &a.m.sites
	signal, err := m.deref(c.Data.Fields().Get(1))
	if err != nil || signal.IsUndefined() {
		return js.Value{}, err
	}
	if _, err := a.setDelete.Call(js.Value{}, a.gcPersistentSignals, signal); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, r.InFrame(s.timeoutReason, c.This, func() error {
		reason, err := a.newDOMException("The operation was aborted due to timeout", "TimeoutError")
		if err != nil {
			return err
		}
		r.MoveFrame(s.timeoutFire)
		return a.abortSignal(signal, reason)
	})
}

// staticAny is AbortSignal.any(signals): a composite signal that aborts when any of them does.
func (a *abortMod) staticAny(c js.FunctionCall) (js.Value, error) {
	m, r, s := a.m, a.m.r, &a.m.sites
	var result js.Value
	return result, r.InFrame(s.any, c.This, func() error {
		convert, err := a.converters.Get("sequence<AbortSignal>")
		if err != nil {
			return err
		}
		opts, err := a.contextOptions("signals")
		if err != nil {
			return err
		}
		arr, err := m.call(convert, a.converters, "converters['sequence<AbortSignal>']", c.Argument(0), opts)
		if err != nil {
			return err
		}
		if result, err = a.newSignal(false, js.Value{}, false, true); err != nil {
			return err
		}
		n, err := arr.Length()
		if err != nil || n == 0 {
			return err
		}
		if err := a.loadRegistries(); err != nil {
			return err
		}
		resultRef, err := r.New(m.weakRefCtor, result)
		if err != nil {
			return err
		}
		sources, err := r.New(m.setCtor)
		if err != nil {
			return err
		}
		if err := result.SetKeyValue(a.kSourceSignals, sources); err != nil {
			return err
		}
		for i := int64(0); i < n; i++ {
			signal, err := arr.GetIndex(i)
			if err != nil {
				return err
			}
			r.MoveFrame(s.anyAborted)
			aborted, err := goutil.Get(r, signal, m.keys.aborted.Value())
			if err != nil {
				return err
			}
			if aborted.ToBoolean() {
				r.MoveFrame(s.anyAbort)
				reason, err := goutil.Get(r, signal, m.keys.reason.Value())
				if err != nil {
					return err
				}
				return a.abortSignal(result, reason)
			}
			r.MoveFrame(s.any)
			if err := a.link(signal, sources, resultRef, result); err != nil {
				return err
			}
		}
		return nil
	})
}

// link is the body of any's loop for a signal that has not aborted: the composite result, whose
// weak ref is resultRef and whose sources are sources, depends on it, or on its sources.
func (a *abortMod) link(signal, sources, resultRef, result js.Value) error {
	m, r := a.m, a.m.r
	dependants, err := goutil.Get(r, signal, a.kDependantSignals)
	if err != nil {
		return err
	}
	if dependants.IsNullish() {
		if dependants, err = r.New(m.setCtor); err != nil {
			return err
		}
		if err := goutil.Set(r, signal, a.kDependantSignals, dependants); err != nil {
			return err
		}
	}
	composite, err := goutil.Get(r, signal, a.kComposite)
	if err != nil {
		return err
	}
	if !composite.ToBoolean() {
		ref, err := r.New(m.weakRefCtor, signal)
		if err != nil {
			return err
		}
		return a.depend(signal, ref, dependants, sources, resultRef, result)
	}
	own, err := goutil.Get(r, signal, a.kSourceSignals)
	if err != nil || !own.ToBoolean() {
		return err
	}
	refs, err := r.Iterate(own)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		source, err := m.deref(ref)
		if err != nil {
			return err
		}
		if !source.ToBoolean() {
			continue
		}
		has, err := a.setHas.Call(js.Value{}, sources, ref)
		if err != nil {
			return err
		}
		if has.ToBoolean() {
			continue
		}
		deps, err := goutil.Get(r, source, a.kDependantSignals)
		if err != nil {
			return err
		}
		if err := a.depend(signal, ref, deps, sources, resultRef, result); err != nil {
			return err
		}
	}
	return nil
}

// depend makes the composite result depend on the source signal whose weak ref is ref and whose
// dependants are dependants; signal is the one any was given, whose collection drops ref.
func (a *abortMod) depend(signal, ref, dependants, sources, resultRef, result js.Value) error {
	m := a.m
	if _, err := a.setAdd.Call(js.Value{}, sources, ref); err != nil {
		return err
	}
	if _, err := a.setAdd.Call(js.Value{}, dependants, resultRef); err != nil {
		return err
	}
	if _, err := m.registryRegister.Call(js.Value{}, a.dependantRegistry, result, ref); err != nil {
		return err
	}
	held, err := m.newData(ref, resultRef)
	if err != nil {
		return err
	}
	_, err = m.registryRegister.Call(js.Value{}, a.sourceRegistry, signal, held)
	return err
}

// loadRegistries makes the registries that drop collected signals from the sets of those that
// depend on them and those they depend on.
func (a *abortMod) loadRegistries() error {
	if a.dependantRegistry.IsObject() {
		return nil
	}
	m, r := a.m, a.m.r
	return r.Unscoped(func() error {
		dependants, err := r.NewScopedMethod("", 1, a.cleanDependants)
		if err != nil {
			return err
		}
		sources, err := r.NewScopedMethod("", 1, a.cleanSources)
		if err != nil {
			return err
		}
		dr, err := r.New(m.registryCtor, dependants)
		if err != nil {
			return err
		}
		sr, err := r.New(m.registryCtor, sources)
		if err != nil {
			return err
		}
		a.dependantRegistry, a.sourceRegistry = dr.Keep(), sr.Keep()
		return nil
	})
}

// cleanDependants drops, from the dependants of the signal the weak ref it is given derefs to, the
// refs of the collected ones.
func (a *abortMod) cleanDependants(c js.FunctionCall) (js.Value, error) {
	m, r := a.m, a.m.r
	signal, err := m.deref(c.Argument(0))
	if err != nil || signal.IsUndefined() {
		return js.Value{}, err
	}
	deps, err := goutil.Get(r, signal, a.kDependantSignals)
	if err != nil {
		return js.Value{}, err
	}
	refs, err := r.Iterate(deps)
	if err != nil {
		return js.Value{}, err
	}
	for _, ref := range refs {
		d, err := m.deref(ref)
		if err != nil {
			return js.Value{}, err
		}
		if d.IsUndefined() {
			if _, err := a.setDelete.Call(js.Value{}, deps, ref); err != nil {
				return js.Value{}, err
			}
		}
	}
	return js.Value{}, nil
}

// cleanSources drops a collected source signal from its composite's sources; a composite with none
// left no longer needs keeping alive.
func (a *abortMod) cleanSources(c js.FunctionCall) (js.Value, error) {
	m, r := a.m, a.m.r
	held := c.Argument(0).Fields()
	composed, err := m.deref(held.Get(2))
	if err != nil || composed.IsUndefined() {
		return js.Value{}, err
	}
	sources, err := goutil.Get(r, composed, a.kSourceSignals)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := a.setDelete.Call(js.Value{}, sources, held.Get(1)); err != nil {
		return js.Value{}, err
	}
	n, err := a.setSize.Call(js.Value{}, sources)
	if err != nil || n.ToBoolean() {
		return js.Value{}, err
	}
	_, err = a.setDelete.Call(js.Value{}, a.gcPersistentSignals, composed)
	return js.Value{}, err
}

// contextOptions is { __proto__: null, context }.
func (a *abortMod) contextOptions(context string) (js.Value, error) {
	o, err := a.m.r.NewObjectWithPrototype(a.m.null)
	if err != nil {
		return js.Value{}, err
	}
	return o, o.Set("context", context)
}

// transfer is AbortSignal.prototype[kTransfer]().
func (a *abortMod) transfer(c js.FunctionCall) (js.Value, error) {
	m, r, s := a.m, a.m.r, &a.m.sites
	this := c.This
	var out js.Value
	return out, r.InFrame(s.transfer, this, func() error {
		v, err := a.abortedOf(this)
		if err != nil {
			return err
		}
		if v.IsUndefined() {
			return r.InFrame(s.validateThis, js.Value{}, func() error { return errors.InvalidThis(r, "AbortSignal") })
		}
		r.MoveFrame(s.transferAborted)
		aborted, err := goutil.Get(r, this, m.keys.aborted.Value())
		if err != nil {
			return err
		}
		data, err := r.NewObject()
		if err != nil {
			return err
		}
		if aborted.ToBoolean() {
			reason, err := goutil.Get(r, this, m.keys.reason.Value())
			if err != nil {
				return err
			}
			if err := data.Set("aborted", aborted); err != nil {
				return err
			}
			if err := data.Set("reason", reason); err != nil {
				return err
			}
			out, err = a.transferRecord(data)
			return err
		}
		clone, err := goutil.Get(r, this, a.kCloneData)
		if err != nil {
			return err
		}
		if clone.IsNullish() {
			return r.ThrowTypeError("Cannot destructure property 'port1' of 'this[kCloneData]' as it is %s.", clone.String())
		}
		port1, err := clone.Get("port1")
		if err != nil {
			return err
		}
		port2, err := clone.Get("port2")
		if err != nil {
			return err
		}
		if err := goutil.Set(r, this, a.kCloneData, js.Value{}); err != nil {
			return err
		}
		send, err := m.newData(this, port1)
		if err != nil {
			return err
		}
		listener, err := a.sendAbortFn.New(send)
		if err != nil {
			return err
		}
		if err := m.addOn(this, m.abortStr, listener, &listenerOptions{flags: flagOnce}, func() (js.Value, error) {
			o, err := r.NewObject()
			if err != nil {
				return js.Value{}, err
			}
			return o, o.Set("once", true)
		}); err != nil {
			return err
		}
		if err := data.Set("port", port2); err != nil {
			return err
		}
		out, err = a.transferRecord(data)
		return err
	})
}

// transferRecord is { data, deserializeInfo: 'internal/abort_controller:ClonedAbortSignal' }.
func (a *abortMod) transferRecord(data js.Value) (js.Value, error) {
	o, err := a.m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("data", data); err != nil {
		return js.Value{}, err
	}
	return o, o.Set("deserializeInfo", "internal/abort_controller:ClonedAbortSignal")
}

// sendAbort is a transferred signal's abort listener: port1.postMessage(this.reason); port1.close().
func (a *abortMod) sendAbort(c js.FunctionCall) (js.Value, error) {
	m, r := a.m, a.m.r
	d := c.Data.Fields()
	this, port := d.Get(1), d.Get(2)
	reason, err := goutil.Get(r, this, m.keys.reason.Value())
	if err != nil {
		return js.Value{}, err
	}
	post, err := port.Get("postMessage")
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.call(post, port, "port1.postMessage", reason); err != nil {
		return js.Value{}, err
	}
	closePort, err := port.Get("close")
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.call(closePort, port, "port1.close")
	return js.Value{}, err
}

// transferList is AbortSignal.prototype[kTransferList]().
func (a *abortMod) transferList(c js.FunctionCall) (js.Value, error) {
	m, r, s := a.m, a.m.r, &a.m.sites
	this := c.This
	var aborted js.Value
	if err := r.InFrame(s.transferList, this, func() (err error) {
		aborted, err = goutil.Get(r, this, m.keys.aborted.Value())
		return err
	}); err != nil {
		return js.Value{}, err
	}
	if aborted.ToBoolean() {
		return r.NewArray()
	}
	if !a.messageChannel.IsObject() {
		var ctor js.Value
		if err := r.Unscoped(func() error {
			io, err := builtin.Require(r, "internal/worker/io")
			if err != nil {
				return err
			}
			ctor, err = io.Get("MessageChannel")
			return err
		}); err != nil {
			return js.Value{}, err
		}
		a.messageChannel = ctor.Keep()
	}
	ch, err := r.New(a.messageChannel)
	if err != nil {
		return js.Value{}, err
	}
	clone, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	var port2 js.Value
	for _, name := range []string{"port1", "port2"} {
		port, err := ch.Get(name)
		if err != nil {
			return js.Value{}, err
		}
		unref, err := port.Get("unref")
		if err != nil {
			return js.Value{}, err
		}
		if _, err := m.call(unref, port, name+".unref"); err != nil {
			return js.Value{}, err
		}
		if err := clone.Set(name, port); err != nil {
			return js.Value{}, err
		}
		port2 = port
	}
	if err := goutil.Set(r, this, a.kCloneData, clone); err != nil {
		return js.Value{}, err
	}
	return r.NewArray(port2)
}

// deserialize is AbortSignal.prototype[kDeserialize]({ aborted, reason, port }).
func (a *abortMod) deserialize(c js.FunctionCall) (js.Value, error) {
	m, r, s := a.m, a.m.r, &a.m.sites
	this, data := c.This, c.Argument(0)
	if data.IsNullish() {
		return js.Value{}, r.ThrowTypeError("Cannot destructure property 'aborted' of '%s' as it is %s.", data.String(), data.String())
	}
	var vals [3]js.Value
	for i, k := range []string{"aborted", "reason", "port"} {
		v, err := data.Get(k)
		if err != nil {
			return js.Value{}, err
		}
		vals[i] = v
	}
	aborted, reason, port := vals[0], vals[1], vals[2]
	if aborted.ToBoolean() {
		if err := goutil.Set(r, this, a.kAborted, aborted); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, goutil.Set(r, this, a.kReason, reason)
	}
	d, err := m.newData(this, port)
	if err != nil {
		return js.Value{}, err
	}
	onmessage, err := a.receiveAbortFn.New(d)
	if err != nil {
		return js.Value{}, err
	}
	if err := r.InFrame(s.deserialize, this, func() error { return goutil.Set(r, port, m.str("onmessage"), onmessage) }); err != nil {
		return js.Value{}, err
	}
	unref, err := goutil.Get(r, port, m.str("unref"))
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.call(unref, port, "port.unref")
	return js.Value{}, err
}

// receiveAbort is a deserialized signal's port's onmessage: ({ data }) => { abortSignal(this, data);
// port.close(); port.onmessage = undefined; }.
func (a *abortMod) receiveAbort(c js.FunctionCall) (js.Value, error) {
	m, r := a.m, a.m.r
	d := c.Data.Fields()
	this, port := d.Get(1), d.Get(2)
	msg := c.Argument(0)
	if msg.IsNullish() {
		return js.Value{}, r.ThrowTypeError("Cannot destructure property 'data' of '%s' as it is %s.", msg.String(), msg.String())
	}
	data, err := msg.Get("data")
	if err != nil {
		return js.Value{}, err
	}
	if err := a.abortSignal(this, data); err != nil {
		return js.Value{}, err
	}
	closePort, err := goutil.Get(r, port, m.str("close"))
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.call(closePort, port, "port.close"); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, goutil.Set(r, port, m.str("onmessage"), js.Value{})
}

// abortSignal is node's abortSignal(signal, reason): the signal and the signals that depend on it
// abort, and then each runs its abort steps.
func (a *abortMod) abortSignal(signal, reason js.Value) error {
	m, r, s := a.m, a.m.r, &a.m.sites
	aborted, err := goutil.Get(r, signal, a.kAborted)
	if err != nil || aborted.ToBoolean() {
		return err
	}
	if err := goutil.Set(r, signal, a.kAborted, r.Bool(true)); err != nil {
		return err
	}
	if err := goutil.Set(r, signal, a.kReason, reason); err != nil {
		return err
	}
	var toAbort []js.Value
	deps, err := goutil.Get(r, signal, a.kDependantSignals)
	if err != nil {
		return err
	}
	if !deps.IsNullish() {
		refs, err := r.Iterate(deps)
		if err != nil {
			return err
		}
		for _, ref := range refs {
			d, err := m.deref(ref)
			if err != nil {
				return err
			}
			if !d.ToBoolean() {
				continue
			}
			ab, err := goutil.Get(r, d, a.kAborted)
			if err != nil {
				return err
			}
			if ab.ToBoolean() {
				continue
			}
			if err := goutil.Set(r, d, a.kReason, reason); err != nil {
				return err
			}
			if err := goutil.Set(r, d, a.kAborted, r.Bool(true)); err != nil {
				return err
			}
			toAbort = append(toAbort, d)
		}
	}
	return r.InFrame(s.abortSignal, js.Value{}, func() error {
		if err := a.runAbort(signal); err != nil {
			return err
		}
		r.MoveFrame(s.abortDependent)
		for _, d := range toAbort {
			if err := a.runAbort(d); err != nil {
				return err
			}
		}
		return nil
	})
}

// runAbort is node's runAbort(signal): signal.dispatchEvent(new Event('abort', { [kTrustEvent]: true })).
func (a *abortMod) runAbort(signal js.Value) error {
	m, r := a.m, a.m.r
	event, err := m.newEvent(m.abortStr, evTrusted, false, js.Value{})
	if err != nil {
		return err
	}
	return r.InFrame(m.sites.runAbort, js.Value{}, func() error {
		f, own, err := m.method(signal, m.keys.dispatchEvent.Value(), m.dispatchEvent)
		if err != nil {
			return err
		}
		if own {
			_, err = m.dispatchOn(signal, []js.Value{event})
		} else {
			_, err = m.call(f, signal, "signal.dispatchEvent", event)
		}
		return err
	})
}

func (a *abortMod) installController() error {
	m, r, s := a.m, a.m.r, &a.m.sites
	var err error
	if a.controllerCtor, err = goutil.Class(r, "AbortController", 0, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, a.initController(c.This)
	}); err != nil {
		return err
	}
	a.controllerCtor = a.controllerCtor.Keep()
	if a.controllerProto, err = a.controllerCtor.Get("prototype"); err != nil {
		return err
	}
	a.controllerProto = a.controllerProto.Keep()
	p := a.controllerProto
	if err := m.defineAccessor(p, "signal", true, func(c js.FunctionCall) (js.Value, error) {
		return a.signalOf(c.This, s.getSignal)
	}, nil); err != nil {
		return err
	}
	if _, err := m.defineMethod(p, "abort", "abort", 0, true, func(c js.FunctionCall) (js.Value, error) {
		reason := c.Argument(0)
		if reason.IsUndefined() {
			if reason, err = a.abortError(c.This, s.abortReason); err != nil {
				return js.Value{}, err
			}
		}
		signal, err := a.signalOf(c.This, s.abortMethod)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, r.InFrame(s.abortCall, c.This, func() error { return a.abortSignal(signal, reason) })
	}); err != nil {
		return err
	}
	if _, err := m.defineMethod(p, m.inspectCustom, symbolName(m.inspectCustom), 2, false, func(c js.FunctionCall) (js.Value, error) {
		var signal js.Value
		err := r.InFrame(s.controllerSignal, c.This, func() (err error) {
			signal, err = goutil.Get(r, c.This, m.keys.signal.Value())
			return err
		})
		if err != nil {
			return js.Value{}, err
		}
		obj, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := obj.Set("signal", signal); err != nil {
			return js.Value{}, err
		}
		return a.customInspect(s.controllerInspect, c.This, obj, c.Argument(0), c.Argument(1))
	}); err != nil {
		return err
	}
	if _, err := m.defineMethod(a.controllerCtor, a.kMakeTransferable, symbolName(a.kMakeTransferable), 0, false,
		func(js.FunctionCall) (js.Value, error) { return a.transferableController() }); err != nil {
		return err
	}
	return p.DefineDataProperty(m.toStringTag, m.str("AbortController"), false, false, true)
}

// initController gives this, a new AbortController, its #signal field.
func (a *abortMod) initController(this js.Value) error {
	if err := this.SetInternalFieldCount(acCount); err != nil {
		return err
	}
	this.Fields().SetNumber(acBrand, brandController)
	return nil
}

// signalOf is `this.#signal ??= new AbortSignal(kDontThrowSymbol)` read where at says.
func (a *abortMod) signalOf(this js.Value, at js.FrameSite) (js.Value, error) {
	f, ok := fieldsOf(this, acCount, brandController)
	if !ok {
		return js.Value{}, a.m.r.InFrame(at, this, func() error { return a.m.privateRead("#signal") })
	}
	if s := f.Get(acSignal); !s.IsNullish() {
		return s, nil
	}
	s, err := a.newSignal(false, js.Value{}, false, false)
	if err != nil {
		return js.Value{}, err
	}
	return s, f.Set(acSignal, s)
}

// transferableController is AbortController[kMakeTransferable](): a controller whose signal is
// transferable.
func (a *abortMod) transferableController() (js.Value, error) {
	c, err := a.m.r.NewObjectWithPrototype(a.controllerProto)
	if err != nil {
		return js.Value{}, err
	}
	if err := a.initController(c); err != nil {
		return js.Value{}, err
	}
	s, err := a.newSignal(false, js.Value{}, true, false)
	if err != nil {
		return js.Value{}, err
	}
	return c, c.Fields().Set(acSignal, s)
}

// NewAbortController is new AbortController(), for Go code that needs one.
func NewAbortController(r *js.Runtime) (js.Value, error) {
	m, err := modOf(r)
	if err != nil {
		return js.Value{}, err
	}
	a, err := m.abortMod()
	if err != nil {
		return js.Value{}, err
	}
	c, err := r.NewObjectWithPrototype(a.controllerProto)
	if err != nil {
		return js.Value{}, err
	}
	return c, a.initController(c)
}

// abortMod is the runtime's internal/abort_controller state, made on first need.
func (m *mod) abortMod() (*abortMod, error) {
	if m.abort != nil {
		return m.abort, nil
	}
	a := &abortMod{m: m}
	if err := m.r.Unscoped(a.setup); err != nil {
		return nil, err
	}
	m.abort = a
	return a, nil
}

func (a *abortMod) makeExports() error {
	m, r, s := a.m, a.m.r, &a.m.sites
	var err error
	if a.exports, err = r.NewObject(); err != nil {
		return err
	}
	cloned, err := goutil.ScopedFunction(r, "ClonedAbortSignal", 0, func(js.FunctionCall) (js.Value, error) {
		return a.newSignal(false, js.Value{}, true, false)
	})
	if err != nil {
		return err
	}
	clonedProto, err := cloned.Get("prototype")
	if err != nil {
		return err
	}
	noop, err := r.NewScopedMethod("", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	if err != nil {
		return err
	}
	if err := clonedProto.SetKeyValue(a.kDeserialize, noop); err != nil {
		return err
	}
	// node's is an async function: no constructor, no prototype.
	aborted, err := r.NewScopedMethod("aborted", 2, a.utilAborted)
	if err != nil {
		return err
	}
	transferableSignal, err := goutil.ScopedFunction(r, "transferableAbortSignal", 1, func(c js.FunctionCall) (js.Value, error) {
		signal := c.Argument(0)
		v, err := a.abortedOf(signal)
		if err != nil {
			return js.Value{}, err
		}
		if v.IsUndefined() {
			return js.Value{}, r.InFrame(s.transferable, js.Value{}, func() error {
				return errors.ArgType(r, "signal", []string{"AbortSignal"}, signal)
			})
		}
		return signal, a.markTransferable(signal)
	})
	if err != nil {
		return err
	}
	transferableController, err := goutil.ScopedFunction(r, "transferableAbortController", 0, func(js.FunctionCall) (js.Value, error) {
		f, err := goutil.Get(r, a.controllerCtor, a.kMakeTransferable)
		if err != nil {
			return js.Value{}, err
		}
		return m.call(f, a.controllerCtor, "AbortController[kMakeTransferable]")
	})
	if err != nil {
		return err
	}
	for _, e := range []struct {
		k string
		v js.Value
	}{{"AbortController", a.controllerCtor}, {"AbortSignal", a.signalCtor}, {"ClonedAbortSignal", cloned},
		{"aborted", aborted}, {"transferableAbortSignal", transferableSignal},
		{"transferableAbortController", transferableController}} {
		if err := a.exports.Set(e.k, e.v); err != nil {
			return err
		}
	}
	a.exports = a.exports.Keep()
	return nil
}

// utilAborted is node's async aborted(signal, resource): a promise that resolves once signal aborts,
// listened to only while resource lives.
func (a *abortMod) utilAborted(c js.FunctionCall) (js.Value, error) {
	m, r, s := a.m, a.m.r, &a.m.sites
	signal, resource := c.Argument(0), c.Argument(1)
	cap, err := m.withResolvers.Call(js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	var promise, resolve, reject js.Value
	for _, p := range [...]struct {
		dst *js.Value
		key string
	}{{&promise, "promise"}, {&resolve, "resolve"}, {&reject, "reject"}} {
		if *p.dst, err = cap.Get(p.key); err != nil {
			return js.Value{}, err
		}
	}
	err = r.InFrame(s.utilAborted, js.Value{}, func() error {
		convert, err := a.converters.Get("AbortSignal")
		if err != nil {
			return err
		}
		opts, err := a.contextOptions("signal")
		if err != nil {
			return err
		}
		if _, err := m.call(convert, a.converters, "converters.AbortSignal", signal, opts); err != nil {
			return err
		}
		r.MoveFrame(s.utilValidate)
		if err := errors.ValidateObject(r, resource, "resource", errors.AllowArray|errors.AllowFunction); err != nil {
			return err
		}
		r.MoveFrame(s.utilAbortedRead)
		aborted, err := goutil.Get(r, signal, m.keys.aborted.Value())
		if err != nil {
			return err
		}
		var result js.Value
		if aborted.ToBoolean() {
			if result, err = m.promiseResolve.Call(js.Value{}); err != nil {
				return err
			}
		} else {
			inner, err := m.withResolvers.Call(js.Value{})
			if err != nil {
				return err
			}
			innerResolve, err := inner.Get("resolve")
			if err != nil {
				return err
			}
			r.MoveFrame(s.utilAdd)
			o := listenerOptions{flags: flagOnce | flagResist, weak: resource}
			if err := m.addOn(signal, m.abortStr, innerResolve, &o, func() (js.Value, error) {
				obj, err := r.NewObjectWithPrototype(m.null)
				if err != nil {
					return js.Value{}, err
				}
				if err := obj.SetKeyValue(m.kWeakHandler, resource); err != nil {
					return js.Value{}, err
				}
				if err := obj.Set("once", true); err != nil {
					return js.Value{}, err
				}
				return obj, obj.SetKeyValue(m.kResistStopPropagation, r.Bool(true))
			}); err != nil {
				return err
			}
			if result, err = inner.Get("promise"); err != nil {
				return err
			}
		}
		_, err = resolve.Call(js.Value{}, result)
		return err
	})
	if ex, ok := thrown(err); ok {
		_, err = reject.Call(js.Value{}, ex)
	}
	return promise, err
}
