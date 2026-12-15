package eventloop

import (
	"errors"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/agen"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// node's lib/timers/promises.js in Go: setTimeout and setImmediate as promises, setInterval as an
// async generator (an agen machine), and the scheduler.

func init() {
	builtin.RegisterInternal("timers/promises", func(r *js.Runtime, module js.Value) error {
		t, err := TimersOf(r)
		if err != nil {
			return err
		}
		p, err := t.promisesState()
		if err != nil {
			return err
		}
		return module.Set("exports", p.exports)
	})
}

const promisesScript = "node:timers/promises"

type promisesSites struct {
	toDelay, toOptions, toSignal, toRef, toAborted, toNew                       js.FrameSite // setTimeout
	imOptions, imSignal, imRef, imAborted, imNew                                js.FrameSite // setImmediate
	ivDelay, ivOptions, ivSignal, ivRef, ivAborted, ivNew, ivCancel, ivAborted2 js.FrameSite // setInterval
	cancel, illegal, yieldThis, waitThis                                        js.FrameSite
}

// The fields of a setInterval generator.
const (
	ivAfter = agen.MFields + iota
	ivValue
	ivOptions
	ivSignal
	ivInterval
	ivOnCancel
	ivCallback   // the promise the generator awaits a tick on, while it waits
	ivNotYielded // the ticks not yielded yet
	ivFieldsEnd
)

const ivWait = 1 // the generator's await of a tick

// The fields of a promise's cancel listener: the timer or immediate, the promise, the signal and the
// listener.
const (
	pcTimer = iota
	pcPromise
	pcSignal
	pcListener
	pcFields
)

type timerPromises struct {
	t                                         *Timers
	a                                         *agen.Machines
	kInterval                                 int
	resolve, reject                           *js.FunctionTemplate // a promise's resolving functions
	cancelTimeout, cancelImmediate, unlisten  *js.FunctionTemplate // the abort listener, its removal
	tick, onCancel                            *js.FunctionTemplate // setInterval's
	emptyObject, abortError, finally, kResist js.Value
	intervalProto, schedulerProto, kScheduler js.Value
	exports                                   js.Value
	sites                                     promisesSites
}

// promisesState is the module's state, made on first use.
func (t *Timers) promisesState() (*timerPromises, error) {
	if t.tp != nil {
		return t.tp, nil
	}
	p := &timerPromises{t: t}
	if err := t.r.Unscoped(p.setup); err != nil {
		return nil, err
	}
	t.tp = p
	return p, nil
}

func (p *timerPromises) setup() error {
	r, t := p.t.r, p.t
	var err error
	if p.a, err = agen.Of(r); err != nil {
		return err
	}
	p.kInterval = p.a.Register(agen.Kind{Step: p.intervalStep, Resume: p.intervalResume})
	for _, f := range []struct {
		dst    **js.FunctionTemplate
		name   string
		length int
		fn     js.Func
	}{
		{&p.resolve, "", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, r.ResolvePromise(c.Data, c.Argument(0))
		}},
		{&p.reject, "", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, r.RejectPromise(c.Data, c.Argument(0))
		}},
		{&p.cancelTimeout, "bound cancelListenerHandler", 0, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, p.cancel(c.Data, t.ClearTimeout)
		}},
		{&p.cancelImmediate, "bound cancelListenerHandler", 0, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, p.cancel(c.Data, t.clearImmediate)
		}},
		{&p.unlisten, "", 0, func(c js.FunctionCall) (js.Value, error) {
			f := c.Data.Fields()
			return js.Value{}, p.removeListener(f.Get(pcSignal), f.Get(pcListener))
		}},
		{&p.tick, "", 0, func(c js.FunctionCall) (js.Value, error) { return js.Value{}, p.intervalTick(c.Data) }},
		{&p.onCancel, "onCancel", 0, func(c js.FunctionCall) (js.Value, error) { return js.Value{}, p.intervalCancel(c.Data) }},
	} {
		if *f.dst, err = r.NewFunctionTemplate(f.name, f.length, f.fn); err != nil {
			return err
		}
	}
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	if p.emptyObject, err = util.Get("kEmptyObject"); err != nil {
		return err
	}
	errs, err := builtin.Require(r, "internal/errors")
	if err != nil {
		return err
	}
	if p.abortError, err = errs.Get("AbortError"); err != nil {
		return err
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	if p.finally, err = prim.Get("SafePromisePrototypeFinally"); err != nil {
		return err
	}
	if p.kScheduler, err = r.NewSymbol("kScheduler"); err != nil {
		return err
	}
	p.setupSites()
	return p.setupExports()
}

func (p *timerPromises) setupSites() {
	r, s := p.t.r, &p.sites
	at := func(name string, line, col int) js.FrameSite { return r.FrameSite(name, promisesScript, line, col) }
	s.toDelay, s.toOptions, s.toSignal, s.toRef = at("setTimeout", 56, 7), at("setTimeout", 59, 5), at("setTimeout", 62, 7), at("setTimeout", 66, 7)
	s.toAborted, s.toNew = at("setTimeout", 75, 26), at("setTimeout", 80, 19)
	s.imOptions, s.imSignal, s.imRef = at("setImmediate", 96, 5), at("setImmediate", 99, 7), at("setImmediate", 103, 7)
	s.imAborted, s.imNew = at("setImmediate", 112, 26), at("setImmediate", 117, 21)
	s.ivDelay, s.ivOptions, s.ivSignal, s.ivRef = at("setInterval", 134, 5), at("setInterval", 137, 3), at("setInterval", 140, 5), at("setInterval", 144, 5)
	s.ivAborted, s.ivNew, s.ivAborted2 = at("setInterval", 150, 11), at("setInterval", 158, 16), at("setInterval", 188, 11)
	s.ivCancel = at("onCancel", 172, 15)
	s.cancel = at("cancelListenerHandler", 49, 12)
	s.illegal = r.ConstructFrameSite("Scheduler", promisesScript, 204, 11)
	s.yieldThis, s.waitThis = at("yield", 212, 13), at("wait", 224, 13)
}

func (p *timerPromises) setupExports() error {
	r, t := p.t.r, p.t
	var err error
	if p.exports, err = r.NewObject(); err != nil {
		return err
	}
	for _, f := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"setTimeout", 2, func(c js.FunctionCall) (js.Value, error) {
			return p.setTimeout(c.Argument(0), c.Argument(1), c.Argument(2))
		}},
		{"setImmediate", 1, func(c js.FunctionCall) (js.Value, error) { return p.setImmediate(c.Argument(0), c.Argument(1)) }},
	} {
		fn, err := goutil.ScopedFunction(r, f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		if err := p.exports.Set(f.name, fn); err != nil {
			return err
		}
	}
	// setInterval is an async generator function: no constructor, its instances' prototype its own.
	interval, err := r.NewScopedMethod("setInterval", 2, p.setInterval)
	if err != nil {
		return err
	}
	if p.intervalProto, err = p.a.FunctionPrototype("setInterval"); err != nil {
		return err
	}
	if err := interval.DefineDataProperty("prototype", p.intervalProto, true, false, false); err != nil {
		return err
	}
	if err := p.exports.Set("setInterval", interval); err != nil {
		return err
	}

	scheduler, err := goutil.Class(r, "Scheduler", 0, r.NewScopedFunction, func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.InFrame(p.sites.illegal, js.Value{}, func() error {
			return nerrors.Coded(r, "TypeError", "ERR_ILLEGAL_CONSTRUCTOR", "Illegal constructor")
		})
	})
	if err != nil {
		return err
	}
	if p.schedulerProto, err = scheduler.Get("prototype"); err != nil {
		return err
	}
	for _, m := range []struct {
		name   string
		length int
		site   js.FrameSite
		fn     func(c js.FunctionCall) (js.Value, error)
	}{
		{"yield", 0, p.sites.yieldThis, func(js.FunctionCall) (js.Value, error) { return p.setImmediate(js.Value{}, js.Value{}) }},
		{"wait", 2, p.sites.waitThis, func(c js.FunctionCall) (js.Value, error) {
			return p.setTimeout(c.Argument(0), js.Value{}, c.Argument(1))
		}},
	} {
		if err := t.method(p.schedulerProto, m.name, m.name, m.length, func(c js.FunctionCall) (js.Value, error) {
			is, err := goutil.Get(r, c.This, p.kScheduler)
			if err != nil {
				return js.Value{}, err
			}
			if !is.ToBoolean() {
				return js.Value{}, r.InFrame(m.site, c.This, func() error { return nerrors.InvalidThis(r, "Scheduler") })
			}
			return m.fn(c)
		}); err != nil {
			return err
		}
	}
	instance, err := r.NewObjectWithPrototype(p.schedulerProto)
	if err != nil {
		return err
	}
	if err := instance.SetKeyValue(p.kScheduler, r.Bool(true)); err != nil {
		return err
	}
	return p.exports.Set("scheduler", instance)
}

// options are a function's options and what it read of them, as node validates them in a try and
// then destructures them.
type promiseOptions struct {
	signal js.Value
	ref    bool
}

// validate is the checks of after (unless nil) and options, at sites: a check's exception returned
// as thrown, any other error as err.
func (p *timerPromises) validate(after *js.Value, options js.Value, delay, opts, sig, ref js.FrameSite) (thrown *js.Exception, err error) {
	r := p.t.r
	err = func() error {
		if after != nil && !after.IsUndefined() {
			if err := r.InFrame(delay, js.Value{}, func() error { return nerrors.ValidateNumber(r, *after, "delay", nil, nil) }); err != nil {
				return err
			}
		}
		if err := r.InFrame(opts, js.Value{}, func() error { return nerrors.ValidateObject(r, options, "options", 0) }); err != nil {
			return err
		}
		for _, o := range []struct {
			key, name string
			site      js.FrameSite
			check     func(*js.Runtime, js.Value, string) error
		}{{"signal", "options.signal", sig, nerrors.ValidateAbortSignal}, {"ref", "options.ref", ref, nerrors.ValidateBoolean}} {
			v, err := options.Get(o.key)
			if err != nil {
				return err
			}
			if v.IsUndefined() {
				continue
			}
			if v, err = options.Get(o.key); err != nil {
				return err
			}
			if err := r.InFrame(o.site, js.Value{}, func() error { return o.check(r, v, o.name) }); err != nil {
				return err
			}
		}
		return nil
	}()
	if errors.As(err, &thrown) {
		return thrown, nil
	}
	return nil, err
}

// destructure is `const { signal, ref = true } = options`.
func (p *timerPromises) destructure(options js.Value) (o promiseOptions, err error) {
	if o.signal, err = options.Get("signal"); err != nil {
		return o, err
	}
	ref, err := options.Get("ref")
	o.ref = ref.IsUndefined() || ref.ToBoolean()
	return o, err
}

// aborted is signal?.aborted.
func aborted(signal js.Value) (bool, error) {
	if signal.IsNullish() {
		return false, nil
	}
	v, err := signal.Get("aborted")
	return v.ToBoolean(), err
}

// newAbortError is `new AbortError(undefined, { cause: signal.reason })`, at site, its receiver this
// when given; signal?.reason when optional.
func (p *timerPromises) newAbortError(signal js.Value, optional bool, site js.FrameSite, this js.Value) (js.Value, error) {
	r := p.t.r
	var e js.Value
	err := r.InFrame(site, this, func() error {
		var reason js.Value
		if !optional || !signal.IsNullish() {
			var err error
			if reason, err = goutil.Get(r, signal, p.t.str("reason")); err != nil {
				return err
			}
		}
		opts, err := r.NewObject()
		if err != nil {
			return err
		}
		if err := opts.Set("cause", reason); err != nil {
			return err
		}
		e, err = r.New(p.abortError, js.Value{}, opts)
		return err
	})
	return e, err
}

// rejected is PromiseReject(v).
func (p *timerPromises) rejected(v js.Value) (js.Value, error) {
	r := p.t.r
	pr, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	return pr, r.RejectPromise(pr, v)
}

// listenerOptions is `{ __proto__: null, [kResistStopPropagation]: true }`, with once: true first
// when once.
func (p *timerPromises) listenerOptions(once bool) (js.Value, error) {
	r, t := p.t.r, p.t
	if !p.kResist.IsSymbol() {
		et, err := builtin.Require(r, "internal/event_target")
		if err != nil {
			return js.Value{}, err
		}
		k, err := et.Get("kResistStopPropagation")
		if err != nil {
			return js.Value{}, err
		}
		p.kResist = k.Keep()
	}
	o, err := r.NewObjectWithPrototype(t.null)
	if err != nil {
		return js.Value{}, err
	}
	if once {
		if err := o.Set("once", true); err != nil {
			return js.Value{}, err
		}
	}
	return o, o.SetKeyValue(p.kResist, r.Bool(true))
}

// addListener is signal.addEventListener('abort', listener, options).
func (p *timerPromises) addListener(signal, listener js.Value, once bool) error {
	r := p.t.r
	opts, err := p.listenerOptions(once)
	if err != nil {
		return err
	}
	add, err := signal.Get("addEventListener")
	if err != nil {
		return err
	}
	_, err = r.Call(add, signal, p.t.str("abort"), listener, opts)
	return err
}

// removeListener is signal.removeEventListener('abort', listener).
func (p *timerPromises) removeListener(signal, listener js.Value) error {
	rm, err := signal.Get("removeEventListener")
	if err != nil {
		return err
	}
	_, err = p.t.r.Call(rm, signal, p.t.str("abort"), listener)
	return err
}

// setTimeout is timers/promises' setTimeout(after, value, options).
func (p *timerPromises) setTimeout(after, value, options js.Value) (js.Value, error) {
	s := &p.sites
	if options.IsUndefined() {
		options = p.emptyObject
	}
	if thrown, err := p.validate(&after, options, s.toDelay, s.toOptions, s.toSignal, s.toRef); err != nil || thrown != nil {
		if err != nil {
			return js.Value{}, err
		}
		return p.rejected(thrown.Value())
	}
	o, err := p.destructure(options)
	if err != nil {
		return js.Value{}, err
	}
	if ab, err := aborted(o.signal); err != nil || ab {
		if err != nil {
			return js.Value{}, err
		}
		e, err := p.newAbortError(o.signal, false, s.toAborted, js.Value{})
		if err != nil {
			return js.Value{}, err
		}
		return p.rejected(e)
	}
	promise, resolve, err := p.pending()
	if err != nil {
		return js.Value{}, err
	}
	args, err := p.t.r.NewArray(value)
	if err != nil {
		return js.Value{}, err
	}
	timeout, err := p.t.newTimeout(resolve, after, args, false, o.ref, &s.toNew)
	if err != nil {
		return js.Value{}, err
	}
	return p.cancellable(promise, timeout, o.signal, p.cancelTimeout)
}

// setImmediate is timers/promises' setImmediate(value, options).
func (p *timerPromises) setImmediate(value, options js.Value) (js.Value, error) {
	r, s := p.t.r, &p.sites
	if options.IsUndefined() {
		options = p.emptyObject
	}
	if thrown, err := p.validate(nil, options, js.FrameSite{}, s.imOptions, s.imSignal, s.imRef); err != nil || thrown != nil {
		if err != nil {
			return js.Value{}, err
		}
		return p.rejected(thrown.Value())
	}
	o, err := p.destructure(options)
	if err != nil {
		return js.Value{}, err
	}
	if ab, err := aborted(o.signal); err != nil || ab {
		if err != nil {
			return js.Value{}, err
		}
		e, err := p.newAbortError(o.signal, false, s.imAborted, js.Value{})
		if err != nil {
			return js.Value{}, err
		}
		return p.rejected(e)
	}
	promise, resolve, err := p.pending()
	if err != nil {
		return js.Value{}, err
	}
	args, err := r.NewArray(value)
	if err != nil {
		return js.Value{}, err
	}
	immediate, err := p.t.newImmediate(resolve, args, &s.imNew)
	if err != nil {
		return js.Value{}, err
	}
	if !o.ref {
		unref, err := immediate.Get("unref")
		if err != nil {
			return js.Value{}, err
		}
		if _, err := r.Call(unref, immediate); err != nil {
			return js.Value{}, err
		}
	}
	return p.cancellable(promise, immediate, o.signal, p.cancelImmediate)
}

// pending is PromiseWithResolvers' promise and resolve.
func (p *timerPromises) pending() (promise, resolve js.Value, err error) {
	if promise, err = p.t.r.NewPendingPromise(); err != nil {
		return
	}
	resolve, err = p.resolve.New(promise)
	return
}

// cancellable is the promise, or with a signal the promise that settles as it does once the abort
// listener that rejects it is removed.
func (p *timerPromises) cancellable(promise, timer, signal js.Value, cancel *js.FunctionTemplate) (js.Value, error) {
	r := p.t.r
	if !signal.ToBoolean() {
		return promise, nil
	}
	data, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := data.SetInternalFieldCount(pcFields); err != nil {
		return js.Value{}, err
	}
	f := data.Fields()
	for i, v := range []js.Value{timer, promise, signal} {
		if err := f.Set(i, v); err != nil {
			return js.Value{}, err
		}
	}
	listener, err := cancel.New(data)
	if err != nil {
		return js.Value{}, err
	}
	if err := f.Set(pcListener, listener); err != nil {
		return js.Value{}, err
	}
	if err := p.addListener(signal, listener, false); err != nil {
		return js.Value{}, err
	}
	unlisten, err := p.unlisten.New(data)
	if err != nil {
		return js.Value{}, err
	}
	return r.Call(p.finally, js.Value{}, promise, unlisten)
}

// cancel is cancelListenerHandler: a timer not run yet cleared, and its promise rejected.
func (p *timerPromises) cancel(data js.Value, clear func(js.Value) error) error {
	f := data.Fields()
	timer := f.Get(pcTimer)
	destroyed, err := timer.GetProp(p.t.k.destroyed)
	if err != nil || destroyed.ToBoolean() {
		return err
	}
	if err := clear(timer); err != nil {
		return err
	}
	e, err := p.newAbortError(f.Get(pcSignal), true, p.sites.cancel, timer)
	if err != nil {
		return err
	}
	return p.t.r.RejectPromise(f.Get(pcPromise), e)
}

// setInterval is timers/promises' setInterval(after, value, options): its generator, which runs at
// the first request.
func (p *timerPromises) setInterval(c js.FunctionCall) (js.Value, error) {
	g, err := p.a.GeneratorOf(p.kInterval, ivFieldsEnd-agen.MFields, p.intervalProto)
	if err != nil {
		return js.Value{}, err
	}
	options := c.Argument(2)
	if options.IsUndefined() {
		options = p.emptyObject
	}
	f := g.Fields()
	for i, v := range []js.Value{c.Argument(0), c.Argument(1), options} {
		if err := f.Set(ivAfter+i, v); err != nil {
			return js.Value{}, err
		}
	}
	f.SetNumber(ivNotYielded, 0)
	return g, nil
}

func (p *timerPromises) intervalResume(g js.Value, c agen.Completion) error {
	if agen.IntField(g, agen.MPhase) == 0 {
		return p.intervalStart(g)
	}
	if c.Type != agen.CompNormal {
		return p.intervalFinally(g, c)
	}
	f := g.Fields()
	n, _ := f.Number(ivNotYielded)
	f.SetNumber(ivNotYielded, n-1)
	return p.intervalFor(g)
}

func (p *timerPromises) intervalStep(g js.Value, phase int, ok bool, v js.Value) error {
	if !ok {
		return p.intervalFinally(g, agen.Throwing(v))
	}
	return p.intervalFor(g)
}

// intervalStart runs the generator's body up to its first await or yield.
func (p *timerPromises) intervalStart(g js.Value) error {
	a, s := p.a, &p.sites
	f := g.Fields()
	after, options := f.Get(ivAfter), f.Get(ivOptions)
	thrown, err := p.validate(&after, options, s.ivDelay, s.ivOptions, s.ivSignal, s.ivRef)
	if err != nil {
		return err
	}
	if thrown != nil {
		return a.Finish(g, agen.Throwing(thrown.Value()))
	}
	o, err := p.destructure(options)
	if err != nil {
		return a.FinishErr(g, err)
	}
	if err := f.Set(ivSignal, o.signal); err != nil {
		return err
	}
	if ab, err := aborted(o.signal); err != nil || ab {
		if err != nil {
			return a.FinishErr(g, err)
		}
		e, err := p.newAbortError(o.signal, false, s.ivAborted, js.Value{})
		if err != nil {
			return a.FinishErr(g, err)
		}
		return a.Finish(g, agen.Throwing(e))
	}
	if err := p.intervalSet(g, o); err != nil {
		c, err := agen.Thrown(err)
		if err != nil {
			return err
		}
		return p.intervalFinally(g, c)
	}
	return p.intervalWhile(g)
}

// intervalSet is the start of the body's try: the interval, and the abort listener.
func (p *timerPromises) intervalSet(g js.Value, o promiseOptions) error {
	f := g.Fields()
	tick, err := p.tick.New(g)
	if err != nil {
		return err
	}
	interval, err := p.t.newTimeout(tick, f.Get(ivAfter), js.Value{}, true, o.ref, &p.sites.ivNew)
	if err != nil {
		return err
	}
	if err := f.Set(ivInterval, interval); err != nil {
		return err
	}
	if !o.signal.ToBoolean() {
		return nil
	}
	cancel, err := p.onCancel.New(g)
	if err != nil {
		return err
	}
	if err := f.Set(ivOnCancel, cancel); err != nil {
		return err
	}
	return p.addListener(o.signal, cancel, true)
}

// intervalWhile is `while (!signal?.aborted)`: a tick awaited when none is left to yield.
func (p *timerPromises) intervalWhile(g js.Value) error {
	f := g.Fields()
	signal := f.Get(ivSignal)
	ab, err := aborted(signal)
	if err != nil {
		return p.intervalThrown(g, err)
	}
	if ab {
		e, err := p.newAbortError(signal, true, p.sites.ivAborted2, js.Value{})
		if err != nil {
			return p.intervalThrown(g, err)
		}
		return p.intervalFinally(g, agen.Throwing(e))
	}
	if n, _ := f.Number(ivNotYielded); n != 0 {
		return p.intervalFor(g)
	}
	wait, err := p.t.r.NewPendingPromise()
	if err != nil {
		return err
	}
	if err := f.Set(ivCallback, wait); err != nil {
		return err
	}
	return p.a.Await(g, wait, ivWait)
}

// intervalFor is `for (; notYielded > 0; notYielded--) yield value`.
func (p *timerPromises) intervalFor(g js.Value) error {
	f := g.Fields()
	if n, _ := f.Number(ivNotYielded); n > 0 {
		return p.a.Yield(g, f.Get(ivValue))
	}
	return p.intervalWhile(g)
}

func (p *timerPromises) intervalThrown(g js.Value, err error) error {
	c, err := agen.Thrown(err)
	if err != nil {
		return err
	}
	return p.intervalFinally(g, c)
}

// intervalFinally is the body's finally, then its completion c.
func (p *timerPromises) intervalFinally(g js.Value, c agen.Completion) error {
	f := g.Fields()
	if err := p.t.ClearTimeout(f.Get(ivInterval)); err != nil {
		return p.a.FinishErr(g, err)
	}
	if signal := f.Get(ivSignal); !signal.IsNullish() {
		if err := p.removeListener(signal, f.Get(ivOnCancel)); err != nil {
			return p.a.FinishErr(g, err)
		}
	}
	return p.a.Finish(g, c)
}

// intervalTick is the interval's callback: a tick to yield, and the generator's await of one
// resolved.
func (p *timerPromises) intervalTick(g js.Value) error {
	f := g.Fields()
	n, _ := f.Number(ivNotYielded)
	f.SetNumber(ivNotYielded, n+1)
	wait := f.Get(ivCallback)
	if !wait.ToBoolean() {
		return nil
	}
	if err := p.t.r.ResolvePromise(wait, js.Value{}); err != nil {
		return err
	}
	return f.Set(ivCallback, js.Value{})
}

// intervalCancel is onCancel: the interval cleared, and the generator's await of a tick rejected.
func (p *timerPromises) intervalCancel(g js.Value) error {
	r := p.t.r
	f := g.Fields()
	if err := p.t.ClearTimeout(f.Get(ivInterval)); err != nil {
		return err
	}
	wait := f.Get(ivCallback)
	if !wait.ToBoolean() {
		return nil
	}
	e, err := p.newAbortError(f.Get(ivSignal), false, p.sites.ivCancel, js.Value{})
	if err != nil {
		return err
	}
	rej, err := p.rejected(e)
	if err != nil {
		return err
	}
	if err := r.ResolvePromise(wait, rej); err != nil {
		return err
	}
	return f.Set(ivCallback, js.Value{})
}
