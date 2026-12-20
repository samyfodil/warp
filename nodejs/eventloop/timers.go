package eventloop

import (
	"encoding/binary"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// What node's C++ does for the timers (src/timers.cc, and Environment's timer handle and immediate
// check and idle handles in src/env.cc) is here: internalBinding('timers'), the timers phase
// (RunTimers) and the check phase (CheckImmediate). Node's lib/timers.js and
// lib/internal/timers.js are timerlib.go and timerlists.go.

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
	if loop.immediateInfo, err = newView(r, "Uint32Array", 3); err != nil {
		return js.Value{}, err
	}
	if loop.timeoutInfo, err = newView(r, "Int32Array", 1); err != nil {
		return js.Value{}, err
	}
	fns := []struct {
		name string
		raw  js.RawFunc
	}{
		{"getLibuvNow", func(js.RawCall) (js.Raw, error) { return js.NumberRaw(loop.getNow()), nil }},
		{"scheduleTimer", func(c js.RawCall) (js.Raw, error) {
			ms, err := c.ToNumber(c.Arg(0))
			if err != nil {
				return js.Raw{}, err
			}
			loop.scheduleTimer(scheduleMs(ms))
			return js.Raw{}, nil
		}},
		{"toggleTimerRef", func(c js.RawCall) (js.Raw, error) {
			loop.timer.refed = c.ToBoolean(c.Arg(0))
			return js.Raw{}, nil
		}},
		{"toggleImmediateRef", func(c js.RawCall) (js.Raw, error) {
			loop.immediateIdle = c.ToBoolean(c.Arg(0))
			return js.Raw{}, nil
		}},
	}
	for _, f := range fns {
		if err := goutil.SetRawFunc(r, o, f.name, f.raw); err != nil {
			return js.Value{}, err
		}
	}
	if err := o.Set("immediateInfo", loop.immediateInfo.Array()); err != nil {
		return js.Value{}, err
	}
	return o, o.Set("timeoutInfo", loop.timeoutInfo.Array())
}

// installTimers is the timers part of node's bootstrap (lib/internal/bootstrap/node.js): the timers
// the loop's phases call. Their globals are DefineGlobals'.
func (loop *EventLoop) installTimers() error {
	_, err := TimersOf(loop.vm)
	return err
}

// DefineGlobals defines the globals named that are functions of r's loop, in their order, as node's
// bootstrap defines each (defineOperation: writable, enumerable and configurable): queueMicrotask,
// and the timers' setTimeout, clearTimeout, setInterval, clearInterval, setImmediate and
// clearImmediate. node's bootstrap/node.js defines the immediate ones after global, and its
// web/exposed-window-or-worker.js the others.
func DefineGlobals(r *js.Runtime, names ...string) error {
	loop := Get(r)
	if loop == nil {
		return errors.New("eventloop: the runtime has no event loop")
	}
	t, err := TimersOf(r)
	if err != nil {
		return err
	}
	g, err := r.GlobalObject()
	if err != nil {
		return err
	}
	for _, name := range names {
		f := loop.queueMicrotask
		if name != "queueMicrotask" {
			if f, err = t.timers.Get(name); err != nil {
				return err
			}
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
	now := loop.getNow()
	loop.HandleError(loop.CallbackScope(func() error {
		expiry, err := loop.tl.processTimers(now)
		for err != nil {
			loop.uncaught(err) // TryCatchScope's verbose report, inside the scope
			if loop.stopping() {
				return nil
			}
			expiry, err = loop.tl.processTimers(now)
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

// immediateCallback is processImmediate as CheckImmediate's MakeCallback calls it on process: through
// the callback trampoline while it is set and before or after hooks, or executionAsyncResource, are
// in use.
func (loop *EventLoop) immediateCallback() error {
	h, err := loop.hooks()
	if err != nil {
		return err
	}
	if h.trampoline && h.fields.Uint32(kBefore)+h.fields.Uint32(kAfter)+h.fields.Uint32(kUsesExecutionAsyncResource) > 0 {
		return loop.in(h, ahsTrampolineCall, loop.process, loop.tl.processImmediate)
	}
	return loop.tl.processImmediate()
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
	if loop.stopping() || loop.immediateInfo.Uint32(kCount) == 0 {
		return
	}
	for {
		loop.HandleError(loop.CallbackScope(loop.immediateCallback))
		if loop.immediateInfo.Uint32(kHasOutstanding) == 0 || loop.stopping() {
			break
		}
	}
	if loop.immediateInfo.Uint32(kRefCount) == 0 {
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

// SetImmediate is SetUnrefImmediate keeping the loop alive, and polling without blocking, until fn
// has run: node's env->SetImmediate with kRefed.
func (loop *EventLoop) SetImmediate(fn js.Value) error {
	cb, err := loop.callback(fn, js.Value{}, nil)
	if err != nil {
		return err
	}
	loop.refedNatives++
	loop.nativeImmediates = append(loop.nativeImmediates, func() error {
		loop.refedNatives--
		return cb()
	})
	return nil
}

// clearTimers clears every timer and immediate, for Terminate: each timer list's timers as
// clearTimeout clears them, then the immediate queue's as clearImmediate does.
func (loop *EventLoop) clearTimers() error {
	t := loop.tl
	if t == nil {
		return nil
	}
	for len(t.queue) > 1 {
		l := t.queue[len(t.queue)-1]
		list := l.obj()
		for {
			next, err := list.GetProp(t.k.idleNext)
			if err != nil {
				return err
			}
			if next.SameAs(list) || !next.IsObject() {
				break
			}
			// clearTimeout's work, and the timer unlinked even where clearTimeout would leave it
			// (no _onTimeout, or _destroyed set by a script).
			if err := next.SetProp(t.k.onTimeout, t.null); err != nil {
				return err
			}
			if err := t.unenroll(next); err != nil {
				return err
			}
			if err := t.remove(next); err != nil {
				return err
			}
		}
		if t.queue[len(t.queue)-1] == l {
			if err := t.removeAt(l.pos); err != nil {
				return err
			}
			t.dropList(l)
		}
	}
	q := t.queues.Fields()
	for {
		head := q.Get(qHead)
		if !head.IsObject() {
			return nil
		}
		if err := t.clearImmediate(head); err != nil {
			return err
		}
		if err := t.removeImmediate(head); err != nil {
			return err
		}
	}
}

// goTimer sets a timeout, or an interval, whose callback runs fn.
func (loop *EventLoop) goTimer(fn func(*js.Runtime), d time.Duration, repeat bool) js.Value {
	cb, err := loop.vm.NewFunction("", func(js.FunctionCall) (js.Value, error) {
		fn(loop.vm)
		return js.Value{}, nil
	})
	if err != nil {
		loop.HandleError(err)
		return js.Value{}
	}
	v, err := loop.tl.newTimeout(cb, loop.vm.Number(float64(d)/float64(time.Millisecond)), js.Value{}, repeat, true, nil)
	if err != nil {
		loop.HandleError(err)
	}
	return v
}

func (loop *EventLoop) goClear(v js.Value) {
	if v.IsUndefined() {
		return
	}
	if err := loop.tl.ClearTimeout(v); err != nil {
		loop.HandleError(err)
	}
}

// SetTimeout runs fn on the loop after the timeout and returns a Timer for ClearTimeout. The
// Runtime passed to fn and Values derived from it must not be used outside fn. Safe to call inside
// or outside the loop. Returns nil if the loop is terminated.
func (loop *EventLoop) SetTimeout(fn func(*js.Runtime), timeout time.Duration) *Timer {
	t := &Timer{}
	if loop.addAuxJob(func() { t.v = loop.goTimer(fn, timeout, false) }) {
		return t
	}
	return nil
}

// ClearTimeout cancels a Timer returned by SetTimeout if it has not run yet.
// ClearTimeout is safe to call inside or outside the loop.
func (loop *EventLoop) ClearTimeout(t *Timer) {
	loop.addJob(func() error { loop.goClear(t.v); return nil }, true)
}

// SetInterval runs fn on the loop after every timeout period and returns an Interval for
// ClearInterval. The Runtime passed to fn and Values derived from it must not be used outside fn.
// Safe to call inside or outside the loop. Returns nil if the loop is terminated.
func (loop *EventLoop) SetInterval(fn func(*js.Runtime), timeout time.Duration) *Interval {
	i := &Interval{}
	if loop.addAuxJob(func() { i.v = loop.goTimer(fn, timeout, true) }) {
		return i
	}
	return nil
}

// ClearInterval cancels an Interval returned by SetInterval.
// ClearInterval is safe to call inside or outside the loop.
func (loop *EventLoop) ClearInterval(i *Interval) {
	loop.addJob(func() error { loop.goClear(i.v); return nil }, true)
}
