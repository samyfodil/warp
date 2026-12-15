package eventloop

import (
	"math"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// The modules internal/timers and timers in Go, over timerlists.go: Timeout, Immediate and
// TimersList as node's classes make them, setTimeout and the rest of timers' exports, and the
// exports of internal/timers node's other modules read.

func init() {
	builtin.RegisterInternal("internal/timers", func(r *js.Runtime, module js.Value) error {
		t, err := TimersOf(r)
		if err != nil {
			return err
		}
		return module.Set("exports", t.internal)
	})
	builtin.RegisterInternal("timers", func(r *js.Runtime, module js.Value) error {
		t, err := TimersOf(r)
		if err != nil {
			return err
		}
		return module.Set("exports", t.timers)
	})
	builtin.RegisterInternal("internal/linkedlist", loadLinkedList)
}

// loadLinkedList is node's internal/linkedlist, the lists the timers keep (and cluster's round robin
// handles): init, peek, remove, append and isEmpty.
func loadLinkedList(r *js.Runtime, module js.Value) error {
	t, err := TimersOf(r)
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	// strict is the TypeError of reading o._idleNext, o._idlePrev or writing them, o undefined or null.
	strict := func(o js.Value) error {
		if o.IsNullish() {
			_, err := goutil.Get(r, o, t.k.idleNext.Value())
			return err
		}
		return nil
	}
	for _, f := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"init", 1, func(c js.FunctionCall) (js.Value, error) {
			list := c.Argument(0)
			if err := t.set(list, t.k.idleNext, list); err != nil {
				return js.Value{}, err
			}
			return list, t.set(list, t.k.idlePrev, list)
		}},
		{"peek", 1, func(c js.FunctionCall) (js.Value, error) {
			if err := strict(c.Argument(0)); err != nil {
				return js.Value{}, err
			}
			return t.peek(c.Argument(0))
		}},
		{"remove", 1, func(c js.FunctionCall) (js.Value, error) {
			if err := strict(c.Argument(0)); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, t.remove(c.Argument(0))
		}},
		{"append", 2, func(c js.FunctionCall) (js.Value, error) {
			if err := strict(c.Argument(1)); err != nil {
				return js.Value{}, err
			}
			if err := strict(c.Argument(0)); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, t.append(c.Argument(0), c.Argument(1))
		}},
		{"isEmpty", 1, func(c js.FunctionCall) (js.Value, error) {
			if err := strict(c.Argument(0)); err != nil {
				return js.Value{}, err
			}
			empty, err := t.isEmpty(c.Argument(0))
			return r.Bool(empty), err
		}},
	} {
		fn, err := goutil.ScopedFunction(r, f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		if err := exports.Set(f.name, fn); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

const (
	internalTimers = "node:internal/timers"
	publicTimers   = "node:timers"
)

type timerKeys struct {
	idleTimeout, idlePrev, idleNext, idleStart, onTimeout, timerArgs, repeat, destroyed js.PropKey
	onImmediate, argv, expiry, id, msecs, position                                      js.PropKey
}

type timerSites struct {
	processTimers, timersTicks                               js.FrameSite // process.processTimers
	listCall, listCallArgs, listTicks, listBefore, listAfter js.FrameSite // listOnTimeout
	immCall, immCallArgs, immTicks, immBefore, immAfter      js.FrameSite // process.processImmediate
	warnOverflow, warnNegative, warnNaN, timeoutMul          js.FrameSite // new Timeout
	timeoutInit, immediateInit, initEmit                     js.FrameSite
	setTimeoutCheck, setTimeoutNew                           js.FrameSite
	setIntervalCheck, setIntervalNew                         js.FrameSite
	setImmediateCheck, setImmediateNew                       js.FrameSite
	unrefCheck, unrefNew                                     js.FrameSite // setUnrefTimeout
	durationType, durationRange, durationWarn                js.FrameSite // getTimerDuration
	enroll, refreshActive, refreshUnref                      js.FrameSite
	active, unrefActive, insertGuarded                       js.FrameSite
}

// Timers is the timers' state for one loop.
type Timers struct {
	loop *EventLoop
	r    *js.Runtime
	h    *asyncHooks
	k    timerKeys
	null js.Value

	kRefed, kHasPrimitive, asyncIDKey, triggerIDKey, frameKey, kTimeout js.Value
	inspectCustom, promisifyCustom                                      js.Value

	timeoutProto, immediateProto, listProto js.Value
	timeoutTmpl, immediateTmpl, listTmpl    *js.ObjectTemplate

	lists      map[float64]*timerList // timerListMap
	queue      []*timerList           // timerListQueue, a binary heap from index 1
	nextExpiry float64
	listID     float64

	known  js.Value // knownTimersById
	queues js.Value // the immediate queues' ends, in its qCount fields

	frames                    bool // AsyncContextFrame is on
	warnedNegative, warnedNaN bool

	internal, timers      js.Value // the modules' exports
	promises              js.Value // timers/promises', once required
	reflectApply, inspect js.Value
	asyncHooksMod         js.Value
	debugFn               js.Value
	debugOn               int8 // 0 not known yet, 1 off, 2 on

	sites timerSites
	tp    *timerPromises // timers/promises' state, once required
}

type timersKey struct{}

// TimersOf is the timers of r's loop, made on first use.
func TimersOf(r *js.Runtime) (*Timers, error) {
	if t, ok := r.Data(timersKey{}).(*Timers); ok {
		return t, nil
	}
	loop := Get(r)
	if loop == nil {
		return nil, nerrors.Throw(r.NewError("Error", "the timers need an event loop"))
	}
	if _, err := builtin.Binding(r, "timers"); err != nil {
		return nil, err
	}
	h, err := loop.hooks()
	if err != nil {
		return nil, err
	}
	t := &Timers{loop: loop, r: r, h: h, lists: map[float64]*timerList{}, queue: []*timerList{nil},
		nextExpiry: math.Inf(1), listID: -(1<<53 - 1)}
	if err := r.Unscoped(t.setup); err != nil {
		return nil, err
	}
	r.SetData(timersKey{}, t)
	loop.tl = t
	return t, nil
}

func (t *Timers) setup() error {
	r := t.r
	var err error
	if t.null, err = r.ToValue(nil); err != nil {
		return err
	}
	for _, k := range []struct {
		dst  *js.PropKey
		name string
	}{
		{&t.k.idleTimeout, "_idleTimeout"}, {&t.k.idlePrev, "_idlePrev"}, {&t.k.idleNext, "_idleNext"},
		{&t.k.idleStart, "_idleStart"}, {&t.k.onTimeout, "_onTimeout"}, {&t.k.timerArgs, "_timerArgs"},
		{&t.k.repeat, "_repeat"}, {&t.k.destroyed, "_destroyed"}, {&t.k.onImmediate, "_onImmediate"},
		{&t.k.argv, "_argv"}, {&t.k.expiry, "expiry"}, {&t.k.id, "id"}, {&t.k.msecs, "msecs"},
		{&t.k.position, "priorityQueuePosition"},
	} {
		if *k.dst, err = r.PropKey(k.name); err != nil {
			return err
		}
	}
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{
		{&t.kRefed, "refed"}, {&t.kHasPrimitive, "kHasPrimitive"}, {&t.asyncIDKey, "asyncId"},
		{&t.triggerIDKey, "triggerId"}, {&t.frameKey, "kAsyncContextFrame"}, {&t.kTimeout, "timeout"},
	} {
		if *s.dst, err = r.NewSymbol(s.desc); err != nil {
			return err
		}
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	symbolFor, err := prim.Get("SymbolFor")
	if err != nil {
		return err
	}
	for _, s := range []struct {
		dst *js.Value
		key string
	}{{&t.inspectCustom, "nodejs.util.inspect.custom"}, {&t.promisifyCustom, "nodejs.util.promisify.custom"}} {
		if *s.dst, err = symbolFor.Call(js.Value{}, t.str(s.key)); err != nil {
			return err
		}
	}
	if t.reflectApply, err = prim.Get("ReflectApply"); err != nil {
		return err
	}
	t.frames = builtin.OptionValue("--experimental-async-context-frame") == true
	t.setupSites()
	if t.known, err = r.NewObjectWithPrototype(t.null); err != nil {
		return err
	}
	if t.queues, err = r.NewObject(); err != nil {
		return err
	}
	if err := t.queues.SetInternalFieldCount(qCount); err != nil {
		return err
	}
	q := t.queues.Fields()
	for i := range qCount {
		if err := q.Set(i, t.null); err != nil {
			return err
		}
	}
	if err := t.setupClasses(prim); err != nil {
		return err
	}
	if err := t.setupInternal(); err != nil {
		return err
	}
	return t.setupTimers()
}

func (t *Timers) setupSites() {
	r, s := t.r, &t.sites
	site := func(name, script string, line, col int) js.FrameSite { return r.FrameSite(name, script, line, col) }
	s.processTimers, s.timersTicks = site("processTimers", internalTimers, 543, 7), site("processTimers", internalTimers, 540, 9)
	s.listCall, s.listCallArgs = site("listOnTimeout", internalTimers, 608, 17), site("listOnTimeout", internalTimers, 610, 9)
	s.listTicks, s.listBefore = site("listOnTimeout", internalTimers, 569, 9), site("listOnTimeout", internalTimers, 597, 7)
	s.listAfter = site("listOnTimeout", internalTimers, 629, 7)
	s.immCall, s.immCallArgs = site("processImmediate", internalTimers, 505, 21), site("processImmediate", internalTimers, 507, 21)
	s.immTicks, s.immBefore = site("processImmediate", internalTimers, 473, 9), site("processImmediate", internalTimers, 500, 7)
	s.immAfter = site("processImmediate", internalTimers, 517, 7)
	newTimeout := func(line, col int) js.FrameSite { return r.ConstructFrameSite("Timeout", internalTimers, line, col) }
	s.warnOverflow, s.warnNegative, s.warnNaN = newTimeout(189, 17), newTimeout(195, 17), newTimeout(200, 17)
	s.timeoutMul, s.timeoutInit = newTimeout(184, 13), newTimeout(221, 5)
	s.immediateInit = r.ConstructFrameSite("Immediate", internalTimers, 664, 5)
	s.initEmit = site("initAsyncResource", internalTimers, 171, 5)
	s.setTimeoutCheck, s.setTimeoutNew = site("setTimeout", publicTimers, 137, 3), site("setTimeout", publicTimers, 138, 19)
	s.setIntervalCheck, s.setIntervalNew = site("setInterval", publicTimers, 181, 3), site("setInterval", publicTimers, 182, 19)
	s.setImmediateCheck, s.setImmediateNew = site("setImmediate", publicTimers, 229, 3), site("setImmediate", publicTimers, 230, 10)
	s.unrefCheck, s.unrefNew = site("setUnrefTimeout", internalTimers, 413, 3), site("setUnrefTimeout", internalTimers, 415, 17)
	s.durationType, s.durationRange = site("getTimerDuration", internalTimers, 423, 3), site("getTimerDuration", internalTimers, 425, 11)
	s.durationWarn = site("getTimerDuration", internalTimers, 430, 13)
	s.enroll = site("enroll", publicTimers, 117, 11)
	s.refreshActive, s.refreshUnref = site("refresh", internalTimers, 237, 7), site("refresh", internalTimers, 239, 7)
	s.active, s.unrefActive = site("active", internalTimers, 349, 3), site("unrefActive", internalTimers, 355, 3)
	s.insertGuarded = site("insertGuarded", internalTimers, 372, 5)
}

func (t *Timers) str(s string) js.Value {
	v, _ := t.r.ToValue(s)
	return v
}

// class makes a class name whose constructor runs init, with its prototype.
func (t *Timers) class(name string, length int, init js.Func) (ctor, proto js.Value, err error) {
	if ctor, err = goutil.Class(t.r, name, length, t.r.NewScopedFunction, init); err != nil {
		return
	}
	proto, err = ctor.Get("prototype")
	return
}

// method puts the class method key on proto, not enumerable, as a class body defines one.
func (t *Timers) method(proto js.Value, key any, name string, length int, f js.Func) error {
	fn, err := t.r.NewScopedMethod(name, length, f)
	if err != nil {
		return err
	}
	return proto.DefineDataProperty(key, fn, true, false, true)
}

// assigned puts the function key on proto as `proto[key] = function() {...}` does: enumerable,
// constructible, with no name.
func (t *Timers) assigned(proto, key js.Value, f js.Func) error {
	fn, err := goutil.ScopedFunction(t.r, "", 0, f)
	if err != nil {
		return err
	}
	return proto.DefineDataProperty(key, fn, true, true, true)
}

func (t *Timers) setupClasses(prim js.Value) error {
	r := t.r
	timeoutCtor, timeoutProto, err := t.class("Timeout", 5, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, t.constructTimeout(c.This, c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3).ToBoolean(), c.Argument(4))
	})
	if err != nil {
		return err
	}
	t.timeoutProto = timeoutProto
	for _, m := range []struct {
		name string
		f    js.Func
	}{{"refresh", t.refresh}, {"unref", t.timeoutUnref}, {"ref", t.timeoutRef}, {"hasRef", t.timeoutHasRef}} {
		if err := t.method(timeoutProto, m.name, m.name, 0, m.f); err != nil {
			return err
		}
	}
	close, err := goutil.ScopedFunction(r, "", 0, func(c js.FunctionCall) (js.Value, error) {
		return c.This, t.ClearTimeout(c.This)
	})
	if err != nil {
		return err
	}
	if err := timeoutProto.DefineDataProperty("close", close, true, true, true); err != nil {
		return err
	}
	if err := t.method(timeoutProto, t.inspectCustom, "[nodejs.util.inspect.custom]", 2, t.inspectShallow); err != nil {
		return err
	}
	dispose, err := prim.Get("SymbolDispose")
	if err != nil {
		return err
	}
	if err := t.assigned(timeoutProto, dispose, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, t.ClearTimeout(c.This)
	}); err != nil {
		return err
	}
	toPrimitive, err := r.Symbol("toPrimitive")
	if err != nil {
		return err
	}
	if err := t.assigned(timeoutProto, toPrimitive, t.timeoutPrimitive); err != nil {
		return err
	}

	immediateCtor, immediateProto, err := t.class("Immediate", 2, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, t.constructImmediate(c.This, c.Argument(0), c.Argument(1))
	})
	if err != nil {
		return err
	}
	t.immediateProto = immediateProto
	for _, m := range []struct {
		name string
		f    js.Func
	}{{"ref", t.immediateRef}, {"unref", t.immediateUnref}, {"hasRef", t.immediateHasRef}} {
		if err := t.method(immediateProto, m.name, m.name, 0, m.f); err != nil {
			return err
		}
	}
	if err := t.assigned(immediateProto, dispose, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, t.clearImmediate(c.This)
	}); err != nil {
		return err
	}

	_, listProto, err := t.class("TimersList", 2, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, t.constructList(c.This, c.Argument(0), c.Argument(1))
	})
	if err != nil {
		return err
	}
	t.listProto = listProto
	if err := t.method(listProto, t.inspectCustom, "[nodejs.util.inspect.custom]", 2, t.inspectShallow); err != nil {
		return err
	}

	// Each class's instances, born with node's own properties in the order its constructor
	// assigns them.
	tmpl := func(keys ...any) (*js.ObjectTemplate, error) {
		ot := r.NewObjectTemplate()
		for _, k := range keys {
			key, ok := k.(js.Value)
			if !ok {
				key = t.str(k.(string))
			}
			if err := ot.Set(key, t.null); err != nil {
				return nil, err
			}
		}
		return ot, nil
	}
	if t.timeoutTmpl, err = tmpl("_idleTimeout", "_idlePrev", "_idleNext", "_idleStart", "_onTimeout", "_timerArgs",
		"_repeat", "_destroyed", t.kRefed, t.kHasPrimitive, t.asyncIDKey, t.triggerIDKey, t.frameKey); err != nil {
		return err
	}
	if t.immediateTmpl, err = tmpl("_idleNext", "_idlePrev", "_onImmediate", "_argv", "_destroyed", t.kRefed,
		t.asyncIDKey, t.triggerIDKey, t.frameKey); err != nil {
		return err
	}
	if t.listTmpl, err = tmpl("_idleNext", "_idlePrev", "expiry", "id", "msecs", "priorityQueuePosition"); err != nil {
		return err
	}
	return t.exportClasses(timeoutCtor, immediateCtor)
}

// exportClasses starts internal/timers' exports, in node's order.
func (t *Timers) exportClasses(timeoutCtor, immediateCtor js.Value) error {
	r := t.r
	var err error
	if t.internal, err = r.NewObject(); err != nil {
		return err
	}
	for _, kv := range []struct {
		k string
		v js.Value
	}{
		{"TIMEOUT_MAX", r.Number(timeoutMax)}, {"kTimeout", t.kTimeout}, {"async_id_symbol", t.asyncIDKey},
		{"trigger_async_id_symbol", t.triggerIDKey}, {"Timeout", timeoutCtor}, {"Immediate", immediateCtor},
		{"kRefed", t.kRefed}, {"kHasPrimitive", t.kHasPrimitive},
	} {
		if err := t.internal.Set(kv.k, kv.v); err != nil {
			return err
		}
	}
	return nil
}

// setupInternal adds internal/timers' functions and the rest of its exports.
func (t *Timers) setupInternal() error {
	r := t.r
	for _, f := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"initAsyncResource", 2, func(c js.FunctionCall) (js.Value, error) {
			typ, err := c.Argument(1).ToString()
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, t.initAsyncResource(c.Argument(0), typ, nil, nil)
		}},
		{"setUnrefTimeout", 2, func(c js.FunctionCall) (js.Value, error) {
			return t.SetUnrefTimeout(c.Argument(0), c.Argument(1))
		}},
		{"getTimerDuration", 2, func(c js.FunctionCall) (js.Value, error) {
			name, err := c.Argument(1).ToString()
			if err != nil {
				return js.Value{}, err
			}
			return t.TimerDuration(c.Argument(0), name)
		}},
	} {
		fn, err := goutil.ScopedFunction(r, f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		if err := t.internal.Set(f.name, fn); err != nil {
			return err
		}
	}
	fields, err := r.NewObject()
	if err != nil {
		return err
	}
	for i, name := range []string{"kCount", "kRefCount", "kHasOutstanding"} {
		if err := fields.Set(name, i); err != nil {
			return err
		}
	}
	if err := t.internal.Set("immediateInfoFields", fields); err != nil {
		return err
	}
	for _, f := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"active", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, t.insertGuarded(c.Argument(0), true, nil)
		}},
		{"unrefActive", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, t.insertGuarded(c.Argument(0), false, nil)
		}},
		{"insert", 2, func(c js.FunctionCall) (js.Value, error) {
			ms, err := c.Argument(1).ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			start := t.loop.getNow()
			if s := c.Argument(2); !s.IsUndefined() {
				if start, err = s.ToNumber(); err != nil {
					return js.Value{}, err
				}
			}
			return js.Value{}, t.insert(c.Argument(0), ms, start)
		}},
		{"decRefCount", 0, func(js.FunctionCall) (js.Value, error) { t.decRefCount(); return js.Value{}, nil }},
		{"incRefCount", 0, func(js.FunctionCall) (js.Value, error) { t.incRefCount(); return js.Value{}, nil }},
	} {
		fn, err := goutil.ScopedFunction(r, f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		if err := t.internal.Set(f.name, fn); err != nil {
			return err
		}
	}
	return t.internal.Set("knownTimersById", t.known)
}

// setupTimers makes the timers module's exports.
func (t *Timers) setupTimers() error {
	r := t.r
	var err error
	if t.timers, err = r.NewObject(); err != nil {
		return err
	}
	promisified := func(name string) (js.Value, error) {
		return r.NewScopedMethod("get", 0, func(js.FunctionCall) (js.Value, error) {
			p, err := t.promisesModule()
			if err != nil {
				return js.Value{}, err
			}
			return p.Get(name)
		})
	}
	for _, f := range []struct {
		name      string
		length    int
		fn        js.Func
		promisify bool
	}{
		{"setTimeout", 2, func(c js.FunctionCall) (js.Value, error) {
			return t.SetTimeout(c.Argument(0), c.Argument(1), argsFrom(c, 2)...)
		}, true},
		{"clearTimeout", 1, func(c js.FunctionCall) (js.Value, error) { return js.Value{}, t.ClearTimeout(c.Argument(0)) }, false},
		{"setImmediate", 1, func(c js.FunctionCall) (js.Value, error) {
			return t.SetImmediate(c.Argument(0), argsFrom(c, 1)...)
		}, true},
		{"clearImmediate", 1, func(c js.FunctionCall) (js.Value, error) { return js.Value{}, t.clearImmediate(c.Argument(0)) }, false},
		{"setInterval", 2, func(c js.FunctionCall) (js.Value, error) {
			return t.SetInterval(c.Argument(0), c.Argument(1), argsFrom(c, 2)...)
		}, false},
		{"clearInterval", 1, func(c js.FunctionCall) (js.Value, error) { return js.Value{}, t.ClearTimeout(c.Argument(0)) }, false},
	} {
		fn, err := goutil.ScopedFunction(r, f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		if f.promisify {
			get, err := promisified(f.name)
			if err != nil {
				return err
			}
			if err := fn.DefineAccessorProperty(t.promisifyCustom, get, js.Value{}, true, false); err != nil {
				return err
			}
		}
		if err := t.timers.Set(f.name, fn); err != nil {
			return err
		}
	}
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	deprecate, err := util.Get("deprecate")
	if err != nil {
		return err
	}
	for _, d := range []struct {
		export, name, msg, code string
		fn                      js.Func
	}{
		{"_unrefActive", "unrefActive", "timers._unrefActive() is deprecated. Please use timeout.refresh() instead.", "DEP0127",
			func(c js.FunctionCall) (js.Value, error) {
				return js.Value{}, t.insertGuarded(c.Argument(0), false, nil)
			}},
		{"active", "active", "timers.active() is deprecated. Please use timeout.refresh() instead.", "DEP0126",
			func(c js.FunctionCall) (js.Value, error) {
				return js.Value{}, t.insertGuarded(c.Argument(0), true, nil)
			}},
		{"unenroll", "unenroll", "timers.unenroll() is deprecated. Please use clearTimeout instead.", "DEP0096",
			func(c js.FunctionCall) (js.Value, error) { return js.Value{}, t.unenroll(c.Argument(0)) }},
		{"enroll", "enroll", "timers.enroll() is deprecated. Please use setTimeout instead.", "DEP0095", t.enroll},
	} {
		fn, err := goutil.ScopedFunction(r, d.name, 2, d.fn)
		if err != nil {
			return err
		}
		wrapped, err := deprecate.Call(js.Value{}, fn, t.str(d.msg), t.str(d.code))
		if err != nil {
			return err
		}
		if err := t.timers.Set(d.export, wrapped); err != nil {
			return err
		}
	}
	get, err := r.NewScopedMethod("get", 0, func(js.FunctionCall) (js.Value, error) { return t.promisesModule() })
	if err != nil {
		return err
	}
	return t.timers.DefineAccessorProperty("promises", get, js.Value{}, true, true)
}

func (t *Timers) promisesModule() (js.Value, error) {
	if t.promises.IsObject() {
		return t.promises, nil
	}
	p, err := builtin.Require(t.r, "timers/promises")
	if err != nil {
		return js.Value{}, err
	}
	t.promises = p.Keep()
	return t.promises, nil
}

// argsFrom is a call's arguments from i on.
func argsFrom(c js.FunctionCall, i int) []js.Value {
	if len(c.Arguments) <= i {
		return nil
	}
	return c.Arguments[i:]
}

// rest is args as an array, undefined when there are none (args.length ? args : undefined).
func (t *Timers) rest(args []js.Value) (js.Value, error) {
	if len(args) == 0 {
		return js.Value{}, nil
	}
	return t.r.NewArray(args...)
}

// SetTimeout is timers.setTimeout(callback, after, ...args).
func (t *Timers) SetTimeout(cb, after js.Value, args ...js.Value) (js.Value, error) {
	return t.setTimer(cb, after, args, false, &t.sites.setTimeoutCheck, &t.sites.setTimeoutNew)
}

// SetInterval is timers.setInterval(callback, repeat, ...args).
func (t *Timers) SetInterval(cb, after js.Value, args ...js.Value) (js.Value, error) {
	return t.setTimer(cb, after, args, true, &t.sites.setIntervalCheck, &t.sites.setIntervalNew)
}

func (t *Timers) setTimer(cb, after js.Value, args []js.Value, repeat bool, check, site *js.FrameSite) (js.Value, error) {
	r := t.r
	if !cb.IsFunction() {
		return js.Value{}, r.InFrame(*check, js.Value{}, func() error { return nerrors.ValidateFunction(r, cb, "callback") })
	}
	argv, err := t.rest(args)
	if err != nil {
		return js.Value{}, err
	}
	return t.newTimeout(cb, after, argv, repeat, true, site)
}

// SetImmediate is timers.setImmediate(callback, ...args).
func (t *Timers) SetImmediate(cb js.Value, args ...js.Value) (js.Value, error) {
	r, s := t.r, &t.sites
	if !cb.IsFunction() {
		return js.Value{}, r.InFrame(s.setImmediateCheck, js.Value{}, func() error {
			return nerrors.ValidateFunction(r, cb, "callback")
		})
	}
	argv, err := t.rest(args)
	if err != nil {
		return js.Value{}, err
	}
	return t.newImmediate(cb, argv, &s.setImmediateNew)
}

// KTimeout is internal/timers' kTimeout, the symbol a socket keeps its idle Timeout under.
func (t *Timers) KTimeout() js.Value { return t.kTimeout }

// SetUnrefTimeout is internal/timers' setUnrefTimeout(callback, after): a timer that does not keep
// the loop alive.
func (t *Timers) SetUnrefTimeout(cb, after js.Value) (js.Value, error) {
	r, s := t.r, &t.sites
	if !cb.IsFunction() {
		return js.Value{}, r.InFrame(s.unrefCheck, js.Value{}, func() error { return nerrors.ValidateFunction(r, cb, "callback") })
	}
	return t.newTimeout(cb, after, js.Value{}, false, false, &s.unrefNew)
}

// TimerDuration is getTimerDuration(msecs, name), the type checks of timers.enroll and
// Socket#setTimeout: msecs, at most TIMEOUT_MAX.
func (t *Timers) TimerDuration(msecs js.Value, name string) (js.Value, error) {
	r, s := t.r, &t.sites
	if !msecs.IsNumber() {
		return js.Value{}, r.InFrame(s.durationType, js.Value{}, func() error { return nerrors.ValidateNumber(r, msecs, name, nil, nil) })
	}
	n, _ := msecs.ToNumber()
	if n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
		return js.Value{}, r.InFrame(s.durationRange, js.Value{}, func() error {
			return nerrors.OutOfRange(r, name, "a non-negative finite number", msecs, false)
		})
	}
	if n > timeoutMax {
		err := r.InFrame(s.durationWarn, js.Value{}, func() error {
			return t.emitWarning(numStr(r, n)+" does not fit into a 32-bit signed integer.\nTimer duration was truncated to 2147483647.",
				"TimeoutOverflowWarning")
		})
		return r.Number(timeoutMax), err
	}
	return msecs, nil
}

func numStr(r *js.Runtime, n float64) string {
	s, _ := r.Number(n).ToString()
	return s
}

func (t *Timers) emitWarning(msg, typ string) error {
	emit, err := t.loop.process.Get("emitWarning")
	if err != nil {
		return err
	}
	_, err = emit.Call(t.loop.process, t.str(msg), t.str(typ))
	return err
}

// duration is the Timeout constructor's after: 1 when undefined or out of range (with node's
// warning, the constructor called at caller), else ToNumber's.
func (t *Timers) duration(after js.Value, caller *js.FrameSite) (float64, error) {
	r, s := t.r, &t.sites
	ms := 1.0
	if !after.IsUndefined() {
		if after.IsBigInt() {
			return 0, t.inCaller(caller, func() error {
				return r.InFrame(s.timeoutMul, js.Value{}, func() error {
					return r.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
				})
			})
		}
		n, err := after.ToNumber()
		if err != nil {
			return 0, err
		}
		ms = n
	}
	if ms >= 1 && ms <= timeoutMax {
		return ms, nil
	}
	var site js.FrameSite
	var msg, typ string
	switch {
	case ms > timeoutMax:
		site, msg, typ = s.warnOverflow, " does not fit into a 32-bit signed integer.\nTimeout duration was set to 1.", "TimeoutOverflowWarning"
	case ms < 0 && !t.warnedNegative:
		t.warnedNegative = true
		site, msg, typ = s.warnNegative, " is a negative number.\nTimeout duration was set to 1.", "TimeoutNegativeWarning"
	case math.IsNaN(ms) && !t.warnedNaN:
		t.warnedNaN = true
		site, msg, typ = s.warnNaN, " is not a number.\nTimeout duration was set to 1.", "TimeoutNaNWarning"
	default:
		return 1, nil
	}
	return 1, t.inCaller(caller, func() error {
		return r.InFrame(site, js.Value{}, func() error { return t.emitWarning(numStr(r, ms)+msg, typ) })
	})
}

// inCaller runs fn in the frame of the timers function at caller, if any.
func (t *Timers) inCaller(caller *js.FrameSite, fn func() error) error {
	if caller == nil {
		return fn()
	}
	return t.r.InFrame(*caller, js.Value{}, fn)
}

// newTimeout is new Timeout(callback, after, args, isRepeat, isRefed) and then insert(timeout,
// timeout._idleTimeout), node's function at caller making it: setTimeout's, setInterval's,
// setUnrefTimeout's, timers/promises'. With no init hook to see the timer before it is in its list,
// it is born there.
func (t *Timers) newTimeout(cb, after, args js.Value, repeat, refed bool, caller *js.FrameSite) (js.Value, error) {
	r, k := t.r, &t.k
	ms, err := t.duration(after, caller)
	if err != nil {
		return js.Value{}, err
	}
	if t.initHooks() {
		obj, err := t.timeoutTmpl.NewInstance(t.timeoutProto)
		if err != nil {
			return js.Value{}, err
		}
		if err := t.initTimeout(obj, cb, ms, args, repeat, r.Bool(refed), caller); err != nil {
			return js.Value{}, err
		}
		return obj, t.insert(obj, ms, t.loop.getNow())
	}
	if refed {
		t.incRefCount()
	}
	start := t.loop.getNow()
	l, err := t.listFor(math.Trunc(ms), start)
	if err != nil {
		return js.Value{}, err
	}
	list := l.obj()
	newest, err := list.GetProp(k.idleNext)
	if err != nil {
		return js.Value{}, err
	}
	id, trigger := t.newIDs()
	frame, err := t.currentFrame()
	if err != nil {
		return js.Value{}, err
	}
	repeatV := t.null
	if repeat {
		repeatV = r.Number(ms)
	}
	f := r.Bool(false)
	obj, err := t.timeoutTmpl.NewInstanceWith(t.timeoutProto, r.Number(ms), list, newest, r.Number(start), cb, args,
		repeatV, f, r.Bool(refed), f, r.Number(id), r.Number(trigger), frame)
	if err != nil {
		return js.Value{}, err
	}
	if err := t.set(newest, k.idlePrev, obj); err != nil {
		return js.Value{}, err
	}
	return obj, list.SetProp(k.idleNext, obj)
}

// constructTimeout is `new Timeout(callback, after, args, isRepeat, isRefed)`.
func (t *Timers) constructTimeout(this, cb, after, args js.Value, repeat bool, refed js.Value) error {
	ms, err := t.duration(after, nil)
	if err != nil {
		return err
	}
	return t.initTimeout(this, cb, ms, args, repeat, refed, nil)
}

// initTimeout gives this, a new object, a Timeout's properties, as the constructor assigns them.
func (t *Timers) initTimeout(this, cb js.Value, ms float64, args js.Value, repeat bool, refed js.Value, caller *js.FrameSite) error {
	r := t.r
	repeatV := t.null
	if repeat {
		repeatV = r.Number(ms)
	}
	f := r.Bool(false)
	vals := [...]js.Value{r.Number(ms), this, this, t.null, cb, args, repeatV, f, refed, f, {}, {}, {}}
	if ok, err := t.timeoutTmpl.Configure(this, vals[:]...); err != nil || !ok {
		if err != nil {
			return err
		}
		keys := [...]js.Value{t.k.idleTimeout.Value(), t.k.idlePrev.Value(), t.k.idleNext.Value(), t.k.idleStart.Value(),
			t.k.onTimeout.Value(), t.k.timerArgs.Value(), t.k.repeat.Value(), t.k.destroyed.Value(), t.kRefed, t.kHasPrimitive}
		for i, key := range keys {
			if err := this.SetKeyValue(key, vals[i]); err != nil {
				return err
			}
		}
	}
	if refed.ToBoolean() {
		t.incRefCount()
	}
	return t.initAsyncResource(this, "Timeout", []frameAt{{t.sites.timeoutInit, this}}, caller)
}

// A frameAt is a frame of node's code to run in: its site and receiver.
type frameAt struct {
	site js.FrameSite
	this js.Value
}

// inFrames runs fn in frames, the outermost first.
func (t *Timers) inFrames(frames []frameAt, fn func() error) error {
	if len(frames) == 0 {
		return fn()
	}
	return t.r.InFrame(frames[0].site, frames[0].this, func() error { return t.inFrames(frames[1:], fn) })
}

// newIDs is a new async id and the default trigger id.
func (t *Timers) newIDs() (id, trigger float64) {
	h := t.h
	id = h.idFields.Float64(kAsyncIdCounter) + 1
	h.idFields.SetFloat64(kAsyncIdCounter, id)
	return id, t.loop.defaultTriggerID(h)
}

func (t *Timers) currentFrame() (js.Value, error) {
	if !t.frames {
		return js.Value{}, nil
	}
	return t.r.ContinuationData()
}

// initAsyncResource is node's: the resource's async id, trigger id and frame, and the init hooks
// told, in frames (the outermost after caller's).
func (t *Timers) initAsyncResource(resource js.Value, typ string, frames []frameAt, caller *js.FrameSite) error {
	r := t.r
	id, trigger := t.newIDs()
	idV, triggerV := r.Number(id), r.Number(trigger)
	if err := goutil.Set(r, resource, t.asyncIDKey, idV); err != nil {
		return err
	}
	if err := goutil.Set(r, resource, t.triggerIDKey, triggerV); err != nil {
		return err
	}
	frame, err := t.currentFrame()
	if err != nil {
		return err
	}
	if err := goutil.Set(r, resource, t.frameKey, frame); err != nil {
		return err
	}
	if !t.initHooks() {
		return nil
	}
	emit, err := t.asyncHooks("emitInit")
	if err != nil {
		return err
	}
	return t.inCaller(caller, func() error {
		return t.inFrames(append(frames, frameAt{t.sites.initEmit, js.Value{}}), func() error {
			_, err := r.Call(emit, js.Value{}, idV, t.str(typ), triggerV, resource)
			return err
		})
	})
}

// newImmediate is new Immediate(callback, args), node's function at caller making it.
func (t *Timers) newImmediate(cb, args js.Value, caller *js.FrameSite) (js.Value, error) {
	r := t.r
	f := r.Bool(false)
	if t.initHooks() {
		obj, err := t.immediateTmpl.NewInstanceWith(t.immediateProto, t.null, t.null, cb, args, f, f, js.Value{}, js.Value{}, js.Value{})
		if err != nil {
			return js.Value{}, err
		}
		return obj, t.initImmediate(obj, caller)
	}
	id, trigger := t.newIDs()
	frame, err := t.currentFrame()
	if err != nil {
		return js.Value{}, err
	}
	q := t.queues.Fields()
	tail := q.Get(qTail)
	obj, err := t.immediateTmpl.NewInstanceWith(t.immediateProto, t.null, tail, cb, args, f, r.Bool(true),
		r.Number(id), r.Number(trigger), frame)
	if err != nil {
		return js.Value{}, err
	}
	if old, _ := t.infoAdd(&t.loop.immediateInfo, kRefCount, 1); old == 0 {
		t.loop.immediateIdle = true
	}
	t.infoAdd(&t.loop.immediateInfo, kCount, 1)
	if !tail.IsNull() {
		if err := tail.SetProp(t.k.idleNext, obj); err != nil {
			return js.Value{}, err
		}
	} else if err := q.Set(qHead, obj); err != nil {
		return js.Value{}, err
	}
	return obj, q.Set(qTail, obj)
}

// constructImmediate is `new Immediate(callback, args)`.
func (t *Timers) constructImmediate(this, cb, args js.Value) error {
	r := t.r
	f := r.Bool(false)
	vals := [...]js.Value{t.null, t.null, cb, args, f, f, {}, {}, {}}
	if ok, err := t.immediateTmpl.Configure(this, vals[:]...); err != nil || !ok {
		if err != nil {
			return err
		}
		keys := [...]js.Value{t.k.idleNext.Value(), t.k.idlePrev.Value(), t.k.onImmediate.Value(), t.k.argv.Value(),
			t.k.destroyed.Value(), t.kRefed}
		for i, key := range keys {
			if err := this.SetKeyValue(key, vals[i]); err != nil {
				return err
			}
		}
	}
	return t.initImmediate(this, nil)
}

// initImmediate is the rest of the Immediate constructor: the async resource, ref() and the queue.
func (t *Timers) initImmediate(this js.Value, caller *js.FrameSite) error {
	if err := t.initAsyncResource(this, "Immediate", []frameAt{{t.sites.immediateInit, this}}, caller); err != nil {
		return err
	}
	if _, err := t.immediateRef(js.FunctionCall{This: this}); err != nil {
		return err
	}
	t.infoAdd(&t.loop.immediateInfo, kCount, 1)
	return t.appendImmediate(this)
}

// constructList is `new TimersList(expiry, msecs)`.
func (t *Timers) constructList(this, expiry, msecs js.Value) error {
	id := t.listID
	t.listID++
	vals := [...]js.Value{this, this, expiry, t.r.Number(id), msecs, t.null}
	ok, err := t.listTmpl.Configure(this, vals[:]...)
	if err != nil || ok {
		return err
	}
	for i, k := range []js.PropKey{t.k.idleNext, t.k.idlePrev, t.k.expiry, t.k.id, t.k.msecs, t.k.position} {
		if err := this.SetProp(k, vals[i]); err != nil {
			return err
		}
	}
	return nil
}

// get is strict-mode this[key] for a method's receiver: off undefined or null it throws.
func (t *Timers) get(this, key js.Value) (js.Value, error) {
	return goutil.Get(t.r, this, key)
}

func (t *Timers) refresh(c js.FunctionCall) (js.Value, error) {
	refed, err := t.get(c.This, t.kRefed)
	if err != nil {
		return js.Value{}, err
	}
	site := t.sites.refreshUnref
	if refed.ToBoolean() {
		site = t.sites.refreshActive
	}
	return c.This, t.insertGuarded(c.This, refed.ToBoolean(), []frameAt{{site, c.This}})
}

func (t *Timers) timeoutUnref(c js.FunctionCall) (js.Value, error) {
	this := c.This
	refed, err := t.get(this, t.kRefed)
	if err != nil || !refed.ToBoolean() {
		return this, err
	}
	if err := goutil.Set(t.r, this, t.kRefed, t.r.Bool(false)); err != nil {
		return js.Value{}, err
	}
	destroyed, err := this.GetProp(t.k.destroyed)
	if err != nil {
		return js.Value{}, err
	}
	if !destroyed.ToBoolean() {
		t.decRefCount()
	}
	return this, nil
}

func (t *Timers) timeoutRef(c js.FunctionCall) (js.Value, error) {
	this := c.This
	refed, err := t.get(this, t.kRefed)
	if err != nil || refed.ToBoolean() {
		return this, err
	}
	if err := goutil.Set(t.r, this, t.kRefed, t.r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	destroyed, err := this.GetProp(t.k.destroyed)
	if err != nil {
		return js.Value{}, err
	}
	if !destroyed.ToBoolean() {
		t.incRefCount()
	}
	return this, nil
}

func (t *Timers) timeoutHasRef(c js.FunctionCall) (js.Value, error) {
	return t.get(c.This, t.kRefed)
}

// timeoutPrimitive is Timeout.prototype[Symbol.toPrimitive]: the timer's async id, which
// clearTimeout then takes for it.
func (t *Timers) timeoutPrimitive(c js.FunctionCall) (js.Value, error) {
	this := c.This
	id, err := t.get(this, t.asyncIDKey)
	if err != nil {
		return js.Value{}, err
	}
	has, err := this.GetKey(t.kHasPrimitive)
	if err != nil || has.ToBoolean() {
		return id, err
	}
	if err := goutil.Set(t.r, this, t.kHasPrimitive, t.r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	return id, t.known.SetKeyValue(id, this)
}

// inspectShallow is a Timeout's and a TimersList's [util.inspect.custom]: inspected one level deep,
// with no custom inspection.
func (t *Timers) inspectShallow(c js.FunctionCall) (js.Value, error) {
	r := t.r
	if !t.inspect.IsFunction() {
		m, err := builtin.Require(r, "internal/util/inspect")
		if err != nil {
			return js.Value{}, err
		}
		f, err := m.Get("inspect")
		if err != nil {
			return js.Value{}, err
		}
		t.inspect = f.Keep()
	}
	opts, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := opts.CopyDataProperties(c.Argument(1)); err != nil {
		return js.Value{}, err
	}
	if err := opts.Set("depth", 0); err != nil {
		return js.Value{}, err
	}
	if err := opts.Set("customInspect", false); err != nil {
		return js.Value{}, err
	}
	return r.Call(t.inspect, js.Value{}, c.This, opts)
}

func (t *Timers) immediateRef(c js.FunctionCall) (js.Value, error) {
	this := c.This
	refed, err := t.get(this, t.kRefed)
	if err != nil {
		return js.Value{}, err
	}
	if refed.StrictEquals(t.r.Bool(false)) {
		if err := goutil.Set(t.r, this, t.kRefed, t.r.Bool(true)); err != nil {
			return js.Value{}, err
		}
		if old, _ := t.infoAdd(&t.loop.immediateInfo, kRefCount, 1); old == 0 {
			t.loop.immediateIdle = true
		}
	}
	return this, nil
}

func (t *Timers) immediateUnref(c js.FunctionCall) (js.Value, error) {
	this := c.This
	refed, err := t.get(this, t.kRefed)
	if err != nil {
		return js.Value{}, err
	}
	if refed.StrictEquals(t.r.Bool(true)) {
		if err := goutil.Set(t.r, this, t.kRefed, t.r.Bool(false)); err != nil {
			return js.Value{}, err
		}
		if _, now := t.infoAdd(&t.loop.immediateInfo, kRefCount, ^uint32(0)); now == 0 {
			t.loop.immediateIdle = false
		}
	}
	return this, nil
}

func (t *Timers) immediateHasRef(c js.FunctionCall) (js.Value, error) {
	refed, err := t.get(c.This, t.kRefed)
	return t.r.Bool(refed.ToBoolean()), err
}

// ClearTimeout is timers.clearTimeout(timer) and clearInterval: a Timeout, or the id a Timeout
// coerced to.
func (t *Timers) ClearTimeout(timer js.Value) error {
	k := &t.k
	if !timer.IsNullish() {
		cb, err := timer.GetProp(k.onTimeout)
		if err != nil {
			return err
		}
		if cb.ToBoolean() {
			if err := t.set(timer, k.onTimeout, t.null); err != nil {
				return err
			}
			return t.unenroll(timer)
		}
	}
	if !timer.IsNumber() && !timer.IsString() {
		return nil
	}
	inst, err := t.known.GetKey(timer)
	if err != nil || inst.IsUndefined() {
		return err
	}
	if err := t.set(inst, k.onTimeout, t.null); err != nil {
		return err
	}
	return t.unenroll(inst)
}

// clearImmediate is timers.clearImmediate(immediate).
func (t *Timers) clearImmediate(immediate js.Value) error {
	r, k := t.r, &t.k
	if !immediate.ToBoolean() {
		return nil
	}
	destroyed, err := immediate.GetProp(k.destroyed)
	if err != nil || destroyed.ToBoolean() {
		return err
	}
	t.infoAdd(&t.loop.immediateInfo, kCount, ^uint32(0))
	if err := t.set(immediate, k.destroyed, r.Bool(true)); err != nil {
		return err
	}
	refed, err := immediate.GetKey(t.kRefed)
	if err != nil {
		return err
	}
	if refed.ToBoolean() {
		if _, now := t.infoAdd(&t.loop.immediateInfo, kRefCount, ^uint32(0)); now == 0 {
			t.loop.immediateIdle = false
		}
	}
	if err := t.setKey(immediate, t.kRefed, t.null); err != nil {
		return err
	}
	if t.destroyHooks() {
		id, err := immediate.GetKey(t.asyncIDKey)
		if err != nil {
			return err
		}
		if !id.IsUndefined() {
			if err := t.emitDestroy(id); err != nil {
				return err
			}
		}
	}
	if err := t.set(immediate, k.onImmediate, t.null); err != nil {
		return err
	}
	return t.removeImmediate(immediate)
}

// enroll is timers.enroll(item, msecs).
func (t *Timers) enroll(c js.FunctionCall) (js.Value, error) {
	r, k := t.r, &t.k
	item := c.Argument(0)
	var msecs js.Value
	err := r.InFrame(t.sites.enroll, c.This, func() (err error) {
		msecs, err = t.TimerDuration(c.Argument(1), "msecs")
		return err
	})
	if err != nil {
		return js.Value{}, err
	}
	next, err := goutil.Get(r, item, k.idleNext.Value())
	if err != nil {
		return js.Value{}, err
	}
	if next.ToBoolean() {
		if err := t.unenroll(item); err != nil {
			return js.Value{}, err
		}
	}
	if err := t.set(item, k.idleNext, item); err != nil {
		return js.Value{}, err
	}
	if err := t.set(item, k.idlePrev, item); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, t.set(item, k.idleTimeout, msecs)
}

// insertGuarded schedules or reschedules item, refed or not, as active and unrefActive do: in frames
// when a method of the timer's called them.
func (t *Timers) insertGuarded(item js.Value, refed bool, frames []frameAt) error {
	r, k, s := t.r, &t.k, &t.sites
	msecsV, err := goutil.Get(r, item, k.idleTimeout.Value())
	if err != nil {
		return err
	}
	if msecsV.IsUndefined() {
		return nil
	}
	msecs, err := msecsV.ToNumber()
	if err != nil || msecs < 0 {
		return err
	}
	if err := t.insert(item, msecs, t.loop.getNow()); err != nil {
		return err
	}
	destroyed, err := item.GetProp(k.destroyed)
	if err != nil {
		return err
	}
	isDestroyed := destroyed.ToBoolean()
	id, err := item.GetKey(t.asyncIDKey)
	if err != nil {
		return err
	}
	if isDestroyed || !id.ToBoolean() {
		if err := item.SetProp(k.destroyed, r.Bool(false)); err != nil {
			return err
		}
		site := s.unrefActive
		if refed {
			site = s.active
		}
		if err := t.initAsyncResource(item, "Timeout", append(frames, frameAt{site, js.Value{}}, frameAt{s.insertGuarded, js.Value{}}), nil); err != nil {
			return err
		}
	}
	if isDestroyed {
		if refed {
			t.incRefCount()
		}
	} else {
		was, err := item.GetKey(t.kRefed)
		if err != nil {
			return err
		}
		if refed == !was.ToBoolean() {
			if refed {
				t.incRefCount()
			} else {
				t.decRefCount()
			}
		}
	}
	return item.SetKeyValue(t.kRefed, r.Bool(refed))
}

// The async hooks: node's internal/async_hooks runs the JS hooks; with none, Go keeps the ids.

func (t *Timers) initHooks() bool    { return t.h.fields.Uint32(kInit) > 0 }
func (t *Timers) destroyHooks() bool { return t.h.fields.Uint32(kDestroy) > 0 }

// asyncHooks is internal/async_hooks' export name.
func (t *Timers) asyncHooks(name string) (js.Value, error) {
	if !t.asyncHooksMod.IsObject() {
		m, err := builtin.Require(t.r, "internal/async_hooks")
		if err != nil {
			return js.Value{}, err
		}
		t.asyncHooksMod = m.Keep()
	}
	return t.asyncHooksMod.Get(name)
}

// emitDestroy is emitDestroy(asyncId): queued for the destroy hooks.
func (t *Timers) emitDestroy(id js.Value) error {
	n, err := id.ToNumber()
	if err != nil || !(n > 0) || !t.destroyHooks() {
		return err
	}
	return t.loop.EmitDestroy(n)
}

// emitBefore is emitBefore(asyncId, resource[trigger_async_id_symbol], resource): the resource's
// context pushed and the before hooks run. With before hooks, node's JS does it (jsHooks), and
// emitAfter must be given that.
func (t *Timers) emitBefore(resource, asyncID js.Value) (jsHooks bool, err error) {
	trigger, err := resource.GetKey(t.triggerIDKey)
	if err != nil {
		return false, err
	}
	if t.h.fields.Uint32(kBefore) > 0 {
		emit, err := t.asyncHooks("emitBefore")
		if err != nil {
			return false, err
		}
		_, err = t.r.Call(emit, js.Value{}, asyncID, trigger, resource)
		return true, err
	}
	id, err := asyncID.ToNumber()
	if err != nil {
		return false, err
	}
	tr, err := trigger.ToNumber()
	if err != nil {
		return false, err
	}
	return false, t.loop.pushAsyncContext(id, tr, resource)
}

// emitAfter is emitAfter(asyncId): the after hooks, and the context emitBefore pushed popped.
func (t *Timers) emitAfter(asyncID js.Value, jsHooks bool) error {
	if jsHooks {
		emit, err := t.asyncHooks("emitAfter")
		if err != nil {
			return err
		}
		_, err = t.r.Call(emit, js.Value{}, asyncID)
		return err
	}
	id, err := asyncID.ToNumber()
	if err != nil {
		return err
	}
	if err := t.loop.emit(t.h, kAfter, t.h.after, id); err != nil {
		return err
	}
	_, err = t.loop.popAsyncContext(id)
	return err
}

// exchangeFrame makes the resource's async context frame current, returning the one it replaced.
func (t *Timers) exchangeFrame(resource js.Value) (js.Value, error) {
	if !t.frames {
		return js.Value{}, nil
	}
	r := t.r
	prior, err := r.ContinuationData()
	if err != nil {
		return js.Value{}, err
	}
	frame, err := resource.GetKey(t.frameKey)
	if err != nil {
		return js.Value{}, err
	}
	r.SetContinuationData(frame)
	return prior, nil
}

func (t *Timers) setFrame(frame js.Value) {
	if t.frames {
		t.r.SetContinuationData(frame)
	}
}

// debug is node's debuglog('timer'), on when NODE_DEBUG names it.
func (t *Timers) debug(format string, args ...float64) error {
	if t.debugOn == 1 {
		return nil
	}
	r := t.r
	if t.debugOn == 0 {
		m, err := builtin.Require(r, "internal/util/debuglog")
		if err != nil {
			return err
		}
		debuglog, err := m.Get("debuglog")
		if err != nil {
			return err
		}
		fn, err := debuglog.Call(js.Value{}, t.str("timer"))
		if err != nil {
			return err
		}
		on, err := fn.Get("enabled")
		if err != nil {
			return err
		}
		t.debugOn = 1
		if on.ToBoolean() {
			t.debugOn, t.debugFn = 2, fn.Keep()
		}
		if t.debugOn == 1 {
			return nil
		}
	}
	vals := []js.Value{t.str(format)}
	for _, a := range args {
		vals = append(vals, r.Number(a))
	}
	_, err := r.Call(t.debugFn, js.Value{}, vals...)
	return err
}
