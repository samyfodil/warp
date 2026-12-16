package perf

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

const eluScript = "node:internal/perf/event_loop_utilization"

// eluMod is internal/perf/event_loop_utilization.
type eluMod struct {
	public, loopIdleTime, exports js.Value
	result                        literal // { idle, active, utilization }
	keys                          struct{ idle, active, hrtime js.Value }

	call, compare, diffIdle1, diffIdle2, diffIdle, diffActive1, diffActive2, diffActive  js.FrameSite
	diffSum, diffDiv, hrtime, sec, ms, ns, us, sum, minusStart, minusIdle, firstSum      js.FrameSite
	firstDiv, deltaIdleRead, deltaIdle, deltaActiveRead, deltaActive, deltaSum, deltaDiv js.FrameSite
}

func (m *mod) eluExports() (js.Value, error) {
	e, err := m.utilization()
	if err != nil {
		return js.Value{}, err
	}
	return e.exports, nil
}

func (m *mod) utilization() (*eluMod, error) {
	if m.elu != nil {
		return m.elu, nil
	}
	r := m.r
	at := func(line, column int) js.FrameSite {
		return r.FrameSite("internalEventLoopUtilization", eluScript, line, column)
	}
	e := &eluMod{
		call: r.FrameSite("eventLoopUtilization", eluScript, 14, 10), compare: at(23, 17),
		diffIdle1: at(28, 24), diffIdle2: at(28, 37), diffIdle: at(28, 29),
		diffActive1: at(29, 26), diffActive2: at(29, 41), diffActive: at(29, 33), diffSum: at(30, 56), diffDiv: at(30, 48),
		hrtime: at(36, 23), sec: at(37, 21), ms: at(37, 25), ns: at(37, 36), us: at(37, 40), sum: at(37, 31),
		minusStart: at(37, 46), minusIdle: at(37, 58), firstSum: at(43, 43), firstDiv: at(43, 27),
		deltaIdleRead: at(47, 42), deltaIdle: at(47, 34), deltaActiveRead: at(48, 38), deltaActive: at(48, 30),
		deltaSum: at(49, 48), deltaDiv: at(49, 35),
	}
	var err error
	if e.result, err = m.literal("idle", "active", "utilization"); err != nil {
		return nil, err
	}
	e.keys.idle, e.keys.active, e.keys.hrtime = e.result.keys[0], e.result.keys[1], m.key("hrtime")
	if e.loopIdleTime, err = m.binding.Get("loopIdleTime"); err != nil {
		return nil, err
	}
	e.loopIdleTime = e.loopIdleTime.Keep()
	m.elu = e
	internal, err := goutil.ScopedFunction(r, "internalEventLoopUtilization", 4, func(c js.FunctionCall) (js.Value, error) {
		return m.internalELU(c.This, c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3))
	})
	if err != nil {
		return nil, err
	}
	if e.public, err = goutil.ScopedFunction(r, "eventLoopUtilization", 2, func(c js.FunctionCall) (js.Value, error) {
		var out js.Value
		return out, r.InFrame(e.call, c.This, func() error {
			start, err := m.milestone(milestoneLoopStart)
			if err != nil {
				return err
			}
			idle, err := e.loopIdleTime.Call(js.Value{})
			if err != nil {
				return err
			}
			out, err = m.internalELU(js.Value{}, r.Number(start/1e6), idle, c.Argument(0), c.Argument(1))
			return err
		})
	}); err != nil {
		return nil, err
	}
	e.public = e.public.Keep()
	if e.exports, err = m.exportsOf([]string{"internalEventLoopUtilization", "eventLoopUtilization"}, internal, e.public); err != nil {
		return nil, err
	}
	return e, nil
}

// internalELU is internalEventLoopUtilization(loopStart, loopIdleTime, util1, util2): zeros before the
// loop started, util1 less util2 given both, else the time since the loop started less the idle time,
// less util1 given it.
func (m *mod) internalELU(this, loopStart, idle, util1, util2 js.Value) (js.Value, error) {
	r, e := m.r, m.elu
	var out js.Value
	// op is op(a, b) in the frame moved to site.
	op := func(site js.FrameSite, f func(*js.Runtime, js.Value, js.Value) (js.Value, error), a, b js.Value) (js.Value, error) {
		r.MoveFrame(site)
		return f(r, a, b)
	}
	// ratio is { idle, active, utilization: active / (idle + active) }.
	ratio := func(sum, div js.FrameSite, idle, active js.Value) error {
		total, err := op(sum, goutil.Add, idle, active)
		if err != nil {
			return err
		}
		u, err := op(div, goutil.Div, active, total)
		if err != nil {
			return err
		}
		out, err = m.object(e.result.t, idle, active, u)
		return err
	}
	// diff is a[key] - b[key].
	diff := func(readA, readB, minus js.FrameSite, a, b, key js.Value) (js.Value, error) {
		x, err := m.readAt(readA, a, key)
		if err != nil {
			return js.Value{}, err
		}
		y, err := m.readAt(readB, b, key)
		if err != nil {
			return js.Value{}, err
		}
		return op(minus, goutil.Sub, x, y)
	}
	return out, r.InFrame(e.compare, this, func() error {
		if none, err := atMostZero(r, loopStart); err != nil || none {
			if err != nil {
				return err
			}
			zero := r.Number(0)
			out, err = m.object(e.result.t, zero, zero, zero)
			return err
		}
		if util2.ToBoolean() {
			idle, err := diff(e.diffIdle1, e.diffIdle2, e.diffIdle, util1, util2, e.keys.idle)
			if err != nil {
				return err
			}
			active, err := diff(e.diffActive1, e.diffActive2, e.diffActive, util1, util2, e.keys.active)
			if err != nil {
				return err
			}
			return ratio(e.diffSum, e.diffDiv, idle, active)
		}
		r.MoveFrame(e.hrtime)
		hrtime, err := goutil.Get(r, m.process, e.keys.hrtime)
		if err != nil {
			return err
		}
		if !hrtime.IsFunction() {
			return r.ThrowTypeError("process.hrtime is not a function")
		}
		now, err := r.Call(hrtime, m.process)
		if err != nil {
			return err
		}
		sec, err := m.readAt(e.sec, now, r.Number(0))
		if err != nil {
			return err
		}
		ms, err := op(e.ms, goutil.Mul, sec, r.Number(1e3))
		if err != nil {
			return err
		}
		ns, err := m.readAt(e.ns, now, r.Number(1))
		if err != nil {
			return err
		}
		frac, err := op(e.us, goutil.Div, ns, r.Number(1e6))
		if err != nil {
			return err
		}
		active, err := op(e.sum, goutil.Add, ms, frac)
		if err != nil {
			return err
		}
		if active, err = op(e.minusStart, goutil.Sub, active, loopStart); err != nil {
			return err
		}
		if active, err = op(e.minusIdle, goutil.Sub, active, idle); err != nil {
			return err
		}
		if !util1.ToBoolean() {
			return ratio(e.firstSum, e.firstDiv, idle, active)
		}
		idleDelta, err := m.readAt(e.deltaIdleRead, util1, e.keys.idle)
		if err != nil {
			return err
		}
		if idleDelta, err = op(e.deltaIdle, goutil.Sub, idle, idleDelta); err != nil {
			return err
		}
		activeDelta, err := m.readAt(e.deltaActiveRead, util1, e.keys.active)
		if err != nil {
			return err
		}
		if activeDelta, err = op(e.deltaActive, goutil.Sub, active, activeDelta); err != nil {
			return err
		}
		return ratio(e.deltaSum, e.deltaDiv, idleDelta, activeDelta)
	})
}

// atMostZero is v <= 0.
func atMostZero(r *js.Runtime, v js.Value) (bool, error) {
	n, err := r.ToNumeric(v)
	if err != nil {
		return false, err
	}
	if n.IsBigInt() {
		return n.ToBigInt().Sign() <= 0, nil
	}
	f, err := n.ToNumber()
	return f <= 0, err
}
