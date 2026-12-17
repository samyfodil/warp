package perf

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// node's milestones (src/node_perf_common.h) that the node timing entry reads.
const (
	milestoneEnvironment       = 2
	milestoneNodeStart         = 3
	milestoneV8Start           = 4
	milestoneLoopStart         = 5
	milestoneLoopExit          = 6
	milestoneBootstrapComplete = 7
)

// nodeTimingEntry is internal/perf/nodetiming's export: the PerformanceNodeTiming node makes once.
func (m *mod) nodeTimingEntry() (js.Value, error) {
	if m.nodeTiming.IsObject() {
		return m.nodeTiming, nil
	}
	e, err := m.entries()
	if err != nil {
		return js.Value{}, err
	}
	r, s := m.r, &m.sites
	var loopIdleTime, uvMetricsInfo js.Value
	for _, b := range []struct {
		dst  *js.Value
		name string
	}{{&loopIdleTime, "loopIdleTime"}, {&uvMetricsInfo, "uvMetricsInfo"}} {
		if *b.dst, err = m.binding.Get(b.name); err != nil {
			return js.Value{}, err
		}
	}
	metrics := r.NewObjectTemplate()
	for _, k := range []string{"loopCount", "events", "eventsWaiting"} {
		if err := metrics.Set(m.str(k), js.Value{}); err != nil {
			return js.Value{}, err
		}
	}
	jsonTemplate := r.NewObjectTemplate()
	for _, k := range []string{"name", "entryType", "startTime", "duration", "nodeStart", "v8Start", "bootstrapComplete",
		"environment", "loopStart", "loopExit", "idleTime"} {
		if err := jsonTemplate.Set(m.str(k), js.Value{}); err != nil {
			return js.Value{}, err
		}
	}
	milestones := []struct {
		name string
		i    int64
	}{
		{"nodeStart", milestoneNodeStart}, {"v8Start", milestoneV8Start}, {"environment", milestoneEnvironment},
		{"loopStart", milestoneLoopStart}, {"loopExit", milestoneLoopExit}, {"bootstrapComplete", milestoneBootstrapComplete},
	}
	ctor, err := goutil.Class(r, "PerformanceNodeTiming", 0, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		this, node := c.This, m.str("node")
		for _, d := range []struct {
			key string
			v   js.Value
		}{{"name", node}, {"entryType", node}, {"startTime", r.Number(0)}} {
			if err := this.DefineDataProperty(d.key, d.v, false, true, true); err != nil {
				return js.Value{}, err
			}
		}
		if err := this.DefineAccessorProperty("duration", m.now, js.Value{}, true, true); err != nil {
			return js.Value{}, err
		}
		for _, ms := range milestones {
			i := ms.i
			get, err := r.NewScopedMethod("get", 0, func(js.FunctionCall) (js.Value, error) { return m.milestoneTimestamp(i) })
			if err != nil {
				return js.Value{}, err
			}
			if err := this.DefineAccessorProperty(ms.name, get, js.Value{}, true, true); err != nil {
				return js.Value{}, err
			}
		}
		if err := this.DefineAccessorProperty("idleTime", loopIdleTime, js.Value{}, true, true); err != nil {
			return js.Value{}, err
		}
		get, err := r.NewScopedMethod("get", 0, func(js.FunctionCall) (js.Value, error) {
			info, err := r.Call(uvMetricsInfo, js.Value{})
			if err != nil {
				return js.Value{}, err
			}
			vals := make([]js.Value, 3)
			for i := range vals {
				if vals[i], err = info.GetIndex(int64(i)); err != nil {
					return js.Value{}, err
				}
			}
			return metrics.NewInstanceWith(m.objectProto, vals...)
		})
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, this.DefineAccessorProperty("uvMetricsInfo", get, js.Value{}, true, true)
	})
	if err != nil {
		return js.Value{}, err
	}
	proto, err := prototypeOf(ctor)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.method(proto, m.inspectCustom, "[nodejs.util.inspect.custom]", 2, false, func(c js.FunctionCall) (js.Value, error) {
		this := c.This
		return m.customInspect(s.nodeTimingInspect, this, c.Argument(0), c.Argument(1), func() (string, error) {
			return "PerformanceNodeTiming", nil
		}, func() (js.Value, error) {
			r.MoveFrame(s.nodeTimingInspectJSON)
			return m.callMethod(this, "toJSON")
		})
	}); err != nil {
		return js.Value{}, err
	}
	if _, err := m.method(proto, "toJSON", "toJSON", 0, false, func(c js.FunctionCall) (js.Value, error) {
		this, node := c.This, m.str("node")
		vals := []js.Value{node, node}
		if err := r.InFrame(s.nodeTimingJSON[0], this, func() error {
			for i, k := range []string{"startTime", "duration", "nodeStart", "v8Start", "bootstrapComplete", "environment",
				"loopStart", "loopExit", "idleTime"} {
				r.MoveFrame(s.nodeTimingJSON[i])
				v, err := goutil.Get(r, this, m.str(k))
				if err != nil {
					return err
				}
				vals = append(vals, v)
			}
			return nil
		}); err != nil {
			return js.Value{}, err
		}
		return m.object(jsonTemplate, vals...)
	}); err != nil {
		return js.Value{}, err
	}
	if err := proto.SetPrototype(e.proto); err != nil {
		return js.Value{}, err
	}
	nt, err := r.New(ctor)
	if err != nil {
		return js.Value{}, err
	}
	m.nodeTiming = nt.Keep()
	return m.nodeTiming, nil
}

// milestoneTimestamp is getMilestoneTimestamp(i): the milestone's time since the time origin, in
// milliseconds, or -1 for one not reached.
func (m *mod) milestoneTimestamp(i int64) (js.Value, error) {
	ns, err := m.milestones.GetIndex(i)
	if err != nil {
		return js.Value{}, err
	}
	n, err := ns.ToNumber()
	if err != nil || n == -1 {
		return ns, err
	}
	origin, err := m.milestone(milestoneTimeOrigin)
	return m.r.Number(n/1e6 - origin/1e6), err
}
