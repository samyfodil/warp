package eventloop

import (
	"encoding/binary"
	"math"
	"slices"
	"time"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// The timers are node's own lib/timers.js and lib/internal/timers.js; what node's C++ does for them
// (src/timers.cc, and Environment's timer handle and immediate check and idle handles in
// src/env.cc) is here: internalBinding('timers'), the timers phase (RunTimers) and the check phase
// (CheckImmediate).

// Timer is a timeout set by SetTimeout: the loop's node Timeout, made on the loop.
type Timer struct{ v js.Value }

// Interval is an interval set by SetInterval.
type Interval struct{ v js.Value }

// Environment::ImmediateInfo's fields (src/env.h).
const (
	kCount = iota
	kRefCount
	kHasOutstanding
)

func init() {
	builtin.RegisterBinding("timers", timersBinding)
}

func timersBinding(r *js.Runtime) (js.Value, error) {
	loop := Get(r)
	if loop == nil {
		return js.Value{}, nerrors.Throw(r.NewError("Error", "internalBinding('timers') needs an event loop"))
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return js.Value{}, err
	}
	typed := func(name string, n int) (js.Value, error) {
		ctor, err := prim.Get(name)
		if err != nil {
			return js.Value{}, err
		}
		size, err := r.ToValue(n)
		if err != nil {
			return js.Value{}, err
		}
		return r.New(ctor, size)
	}
	if loop.immediateInfo, err = typed("Uint32Array", 3); err != nil {
		return js.Value{}, err
	}
	if loop.timeoutInfo, err = typed("Int32Array", 1); err != nil {
		return js.Value{}, err
	}
	if err := o.Set("immediateInfo", loop.immediateInfo); err != nil {
		return js.Value{}, err
	}
	if err := o.Set("timeoutInfo", loop.timeoutInfo); err != nil {
		return js.Value{}, err
	}
	fns := []struct {
		name string
		f    js.Func
		raw  js.RawFunc
	}{
		{name: "setupTimers", f: func(call js.FunctionCall) (js.Value, error) {
			loop.processImmediate, loop.processTimers = call.Argument(0).Keep(), call.Argument(1).Keep()
			return js.Value{}, nil
		}},
		{name: "getLibuvNow", raw: func(js.RawCall) (js.Raw, error) { return js.NumberRaw(loop.getNow()), nil }},
		{name: "scheduleTimer", raw: func(c js.RawCall) (js.Raw, error) {
			ms, err := c.ToNumber(c.Arg(0))
			if err != nil {
				return js.Raw{}, err
			}
			if math.IsNaN(ms) {
				ms = 0
			}
			loop.scheduleTimer(max(min(math.Trunc(ms), math.MaxInt64), math.MinInt64)) // IntegerValue
			return js.Raw{}, nil
		}},
		{name: "toggleTimerRef", raw: func(c js.RawCall) (js.Raw, error) {
			loop.timer.refed = c.ToBoolean(c.Arg(0))
			return js.Raw{}, nil
		}},
		{name: "toggleImmediateRef", raw: func(c js.RawCall) (js.Raw, error) {
			loop.immediateIdle = c.ToBoolean(c.Arg(0))
			return js.Raw{}, nil
		}},
	}
	for _, f := range fns {
		if f.raw == nil {
			if err := goutil.SetScopedFunc(r, o, f.name, f.f); err != nil {
				return js.Value{}, err
			}
			continue
		}
		if err := goutil.SetRawFunc(r, o, f.name, f.raw); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// installTimers is the timers part of node's bootstrap (lib/internal/bootstrap/node.js): the
// callbacks the loop calls (getTimerCallbacks, with the checkpoint as runNextTicks), and the timer
// globals.
func (loop *EventLoop) installTimers() error {
	vm := loop.vm
	internal, err := builtin.Require(vm, "internal/timers")
	if err != nil {
		return err
	}
	getCallbacks, err := internal.Get("getTimerCallbacks")
	if err != nil {
		return err
	}
	runNextTicks, err := vm.NewScopedFunction("runNextTicks", func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, loop.runNextTicks()
	})
	if err != nil {
		return err
	}
	cbs, err := getCallbacks.Call(js.Value{}, runNextTicks)
	if err != nil {
		return err
	}
	if loop.processImmediate, err = cbs.Get("processImmediate"); err != nil {
		return err
	}
	if loop.processTimers, err = cbs.Get("processTimers"); err != nil {
		return err
	}
	if loop.timers, err = builtin.Require(vm, "timers"); err != nil {
		return err
	}
	g, err := vm.GlobalObject()
	if err != nil {
		return err
	}
	// defineOperation: writable, enumerable and configurable.
	for _, name := range []string{"clearInterval", "clearTimeout", "setInterval", "setTimeout", "clearImmediate", "setImmediate"} {
		f, err := loop.timers.Get(name)
		if err != nil {
			return err
		}
		if err := g.DefineDataProperty(name, f, true, true, true); err != nil {
			return err
		}
	}
	return nil
}

// getNow is Environment::GetNow: the loop time, updated first.
func (loop *EventLoop) getNow() float64 {
	loop.updateTime()
	return loop.now
}

// scheduleTimer is uv_timer_start on the timer handle: it fires ms after the loop time.
func (loop *EventLoop) scheduleTimer(ms float64) { loop.startTimer(&loop.timer, ms, 0) }

// A uvTimer is a libuv timer: the timer handle, or one node's C++ starts (the event loop delay
// monitor's). Referenced, a started one keeps the loop alive.
type uvTimer struct {
	cb     func()
	expiry float64 // loop time it fires at
	repeat float64 // ms between firings, 0 for one
	seq    uint64  // start order
	active bool
	ready  bool // taken as due by the running timers phase, its callback not yet run
	refed  bool
}

// startTimer is uv_timer_start: t fires timeout ms past the loop time, then every repeat ms when
// repeat is not 0.
func (loop *EventLoop) startTimer(t *uvTimer, timeout, repeat float64) {
	loop.stopTimer(t)
	loop.timerSeq++
	t.expiry, t.repeat, t.seq, t.active = loop.now+timeout, repeat, loop.timerSeq, true
	loop.uvTimers = append(loop.uvTimers, t)
}

// stopTimer is uv_timer_stop, which also drops t from a running timers phase's due ones.
func (loop *EventLoop) stopTimer(t *uvTimer) {
	t.ready = false
	if !t.active {
		return
	}
	t.active = false
	if i := slices.Index(loop.uvTimers, t); i >= 0 {
		loop.uvTimers = slices.Delete(loop.uvTimers, i, i+1)
	}
}

// nextTimer is the started timer that fires first: the earliest expiry, of equal ones the first
// started.
func (loop *EventLoop) nextTimer() *uvTimer {
	var next *uvTimer
	for _, t := range loop.uvTimers {
		if next == nil || t.expiry < next.expiry || t.expiry == next.expiry && t.seq < next.seq {
			next = t
		}
	}
	return next
}

func (loop *EventLoop) info(arr js.Value, field int) uint32 {
	b, ok := loop.vm.Bytes(arr)
	if !ok || len(b) < 4*(field+1) {
		return 0
	}
	return binary.NativeEndian.Uint32(b[4*field:])
}

// runTimers is the timers phase, uv__run_timers: it takes the timers due, earliest first, stopping
// each; then each in turn, unless a callback before it stopped it, is restarted when it repeats and
// called.
func (loop *EventLoop) runTimers() {
	var buf [4]*uvTimer
	ready := buf[:0]
	for {
		t := loop.nextTimer()
		if t == nil || t.expiry > loop.now {
			break
		}
		loop.stopTimer(t)
		t.ready = true
		ready = append(ready, t)
	}
	for _, t := range ready {
		if !t.ready {
			continue
		}
		t.ready = false
		if loop.stopping() {
			continue
		}
		if t.repeat != 0 {
			loop.startTimer(t, t.repeat, t.repeat)
		}
		t.cb()
	}
}

// runTimerHandle is the timer handle's callback, Environment::RunTimers: it calls
// process.processTimers(now) (process the receiver, as node's C++ passes it, which a trace shows)
// until it returns without an exception, each one uncaught in its callback scope,
// and its result restarts the handle (the next expiry, which RunTimers takes as a whole number of
// milliseconds, negative when no timer left is refed) or leaves it stopped (0). The scope closes
// after that, and its close is a checkpoint.
//
// The handle fires only when it is due: otherwise there is no callback scope, so no checkpoint runs
// the ticks and promise jobs an uncaught exception left.
func (loop *EventLoop) runTimerHandle() {
	now, err := loop.vm.ToValue(loop.getNow())
	if err != nil {
		loop.HandleError(err)
		return
	}
	loop.HandleError(loop.CallbackScope(func() error {
		next, err := loop.processTimers.Call(loop.process, now)
		for err != nil {
			loop.uncaught(err) // TryCatchScope's verbose report, inside the scope
			if loop.stopping() {
				return nil
			}
			next, err = loop.processTimers.Call(loop.process, now)
		}
		expiry, err := next.ToNumber()
		if err != nil {
			return err
		}
		if expiry != 0 {
			loop.scheduleTimer(max(math.Trunc(math.Abs(expiry))-loop.now, 1))
			loop.timer.refed = expiry > 0
		} else {
			loop.timer.refed = false
		}
		return nil
	}))
}

// runCheck is the check phase, Environment::CheckImmediate: the native immediates first, in one
// callback scope, an exception uncaught in it before the rest run, as RunAndClearNativeImmediates
// drains them; then processImmediate, each call in its callback scope (MakeCallback's), whose close
// is a checkpoint unless it threw, while an exception leaves part of its batch outstanding. With no
// refed immediate left the idle handle stops.
func (loop *EventLoop) runCheck() {
	natives := loop.nativeImmediates
	loop.nativeImmediates = nil
	loop.HandleError(loop.CallbackScope(func() error {
		for _, f := range natives {
			if err := f(); err != nil {
				loop.uncaught(err)
				if loop.stopping() {
					return nil
				}
			}
		}
		return nil
	}))
	if loop.stopping() || loop.info(loop.immediateInfo, kCount) == 0 {
		return
	}
	for {
		loop.HandleError(loop.CallbackScope(func() error {
			_, err := loop.processImmediate.Call(loop.process)
			return err
		}))
		if loop.info(loop.immediateInfo, kHasOutstanding) == 0 || loop.stopping() {
			break
		}
	}
	if loop.info(loop.immediateInfo, kRefCount) == 0 {
		loop.immediateIdle = false
	}
}

// SetUnrefImmediate runs fn in the next check phase, before the JS immediates, without keeping the
// loop alive: node's env->SetImmediate with kUnrefed. It must be called on the loop.
func (loop *EventLoop) SetUnrefImmediate(fn js.Value) error {
	cb, err := loop.callback(fn, js.Value{}, nil)
	if err != nil {
		return err
	}
	loop.nativeImmediates = append(loop.nativeImmediates, cb)
	return nil
}

// clearTimers clears every timer and immediate, for Terminate: each timer list's timers through
// timers.clearTimeout, then the immediate queue's through timers.clearImmediate.
func (loop *EventLoop) clearTimers() error {
	internal, err := builtin.Require(loop.vm, "internal/timers")
	if err != nil {
		return err
	}
	clear := func(fn string, x js.Value) error {
		f, err := loop.timers.Get(fn)
		if err != nil {
			return err
		}
		_, err = loop.vm.Call(f, loop.timers, x)
		return err
	}
	lists, err := internal.Get("timerListMap")
	if err != nil {
		return err
	}
	keys, err := lists.Keys()
	if err != nil {
		return err
	}
	for _, k := range keys {
		list, err := lists.Get(k)
		if err != nil {
			return err
		}
		for list.IsObject() {
			next, err := list.Get("_idleNext")
			if err != nil {
				return err
			}
			if next.SameAs(list) {
				break
			}
			if err := clear("clearTimeout", next); err != nil {
				return err
			}
		}
	}
	queue, err := internal.Get("immediateQueue")
	if err != nil {
		return err
	}
	for {
		head, err := queue.Get("head")
		if err != nil {
			return err
		}
		if head.IsNull() {
			return nil
		}
		if err := clear("clearImmediate", head); err != nil {
			return err
		}
	}
}

// goTimer calls the timers module's setTimeout or setInterval with fn as the callback.
func (loop *EventLoop) goTimer(name string, fn func(*js.Runtime), d time.Duration) js.Value {
	set, err := loop.timers.Get(name)
	if err != nil {
		loop.HandleError(err)
		return js.Value{}
	}
	cb, err := loop.vm.NewFunction("", func(js.FunctionCall) (js.Value, error) {
		fn(loop.vm)
		return js.Value{}, nil
	})
	if err != nil {
		loop.HandleError(err)
		return js.Value{}
	}
	ms, err := loop.vm.ToValue(float64(d) / float64(time.Millisecond))
	if err != nil {
		loop.HandleError(err)
		return js.Value{}
	}
	v, err := set.Call(js.Value{}, cb, ms)
	if err != nil {
		loop.HandleError(err)
	}
	return v
}

func (loop *EventLoop) goClear(name string, v js.Value) {
	if v.IsUndefined() {
		return
	}
	clear, err := loop.timers.Get(name)
	if err == nil {
		_, err = clear.Call(js.Value{}, v)
	}
	if err != nil {
		loop.HandleError(err)
	}
}

// SetTimeout runs fn on the loop after the timeout and returns a Timer for ClearTimeout. The
// Runtime passed to fn and Values derived from it must not be used outside fn. Safe to call inside
// or outside the loop. Returns nil if the loop is terminated.
func (loop *EventLoop) SetTimeout(fn func(*js.Runtime), timeout time.Duration) *Timer {
	t := &Timer{}
	if loop.addAuxJob(func() { t.v = loop.goTimer("setTimeout", fn, timeout) }) {
		return t
	}
	return nil
}

// ClearTimeout cancels a Timer returned by SetTimeout if it has not run yet.
// ClearTimeout is safe to call inside or outside the loop.
func (loop *EventLoop) ClearTimeout(t *Timer) {
	loop.addJob(func() error { loop.goClear("clearTimeout", t.v); return nil }, true)
}

// SetInterval runs fn on the loop after every timeout period and returns an Interval for
// ClearInterval. The Runtime passed to fn and Values derived from it must not be used outside fn.
// Safe to call inside or outside the loop. Returns nil if the loop is terminated.
func (loop *EventLoop) SetInterval(fn func(*js.Runtime), timeout time.Duration) *Interval {
	i := &Interval{}
	if loop.addAuxJob(func() { i.v = loop.goTimer("setInterval", fn, timeout) }) {
		return i
	}
	return nil
}

// ClearInterval cancels an Interval returned by SetInterval.
// ClearInterval is safe to call inside or outside the loop.
func (loop *EventLoop) ClearInterval(i *Interval) {
	loop.addJob(func() error { loop.goClear("clearInterval", i.v); return nil }, true)
}
