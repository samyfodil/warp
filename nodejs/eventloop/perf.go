package eventloop

import (
	"encoding/binary"
	"math"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

// internalBinding('performance') (src/node_perf.cc): the clock, the milestones, the observer
// counts, the loop's idle time and metrics, the entry callback, and the histograms (histogram.go),
// for node's own lib/internal/perf/*.js and lib/perf_hooks.js.

// node's PerformanceMilestone and PerformanceEntryType (src/node_perf_common.h).
const (
	milestoneTimeOriginTimestamp = iota
	milestoneTimeOrigin
	milestoneEnvironment
	milestoneNodeStart
	milestoneV8Start
	milestoneLoopStart
	milestoneLoopExit
	milestoneBootstrapComplete
	numMilestones
)

var milestoneNames = [numMilestones]string{"TIME_ORIGIN_TIMESTAMP", "TIME_ORIGIN", "ENVIRONMENT",
	"NODE_START", "V8_START", "LOOP_START", "LOOP_EXIT", "BOOTSTRAP_COMPLETE"}

var entryTypes = []string{"gc", "http", "http2", "net", "dns"}

// node's PerformanceGCKind and PerformanceGCFlags.
var gcConstants = []struct {
	name string
	v    int
}{
	{"NODE_PERFORMANCE_GC_MAJOR", 4}, {"NODE_PERFORMANCE_GC_MINOR", 1},
	{"NODE_PERFORMANCE_GC_INCREMENTAL", 8}, {"NODE_PERFORMANCE_GC_WEAKCB", 16},
	{"NODE_PERFORMANCE_GC_FLAGS_NO", 0}, {"NODE_PERFORMANCE_GC_FLAGS_CONSTRUCT_RETAINED", 2},
	{"NODE_PERFORMANCE_GC_FLAGS_FORCED", 4}, {"NODE_PERFORMANCE_GC_FLAGS_SYNCHRONOUS_PHANTOM_PROCESSING", 8},
	{"NODE_PERFORMANCE_GC_FLAGS_ALL_AVAILABLE_GARBAGE", 16}, {"NODE_PERFORMANCE_GC_FLAGS_ALL_EXTERNAL_MEMORY", 32},
	{"NODE_PERFORMANCE_GC_FLAGS_SCHEDULE_IDLE", 64},
}

func init() {
	builtin.RegisterBinding("performance", performanceBinding)
}

// mark sets a milestone to the clock's now, once the binding exists.
func (loop *EventLoop) mark(m int) {
	loop.marks[m] = float64(nodehost.Hrtime())
	loop.writeMilestones()
}

func (loop *EventLoop) writeMilestones() {
	b, ok := loop.vm.Bytes(loop.milestones)
	if !ok || len(b) < 8*numMilestones {
		return
	}
	for i, v := range loop.marks {
		binary.NativeEndian.PutUint64(b[8*i:], math.Float64bits(v))
	}
}

func performanceBinding(r *js.Runtime) (js.Value, error) {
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
	milestones, err := typed("Float64Array", numMilestones)
	if err != nil {
		return js.Value{}, err
	}
	observers, err := typed("Uint32Array", len(entryTypes))
	if err != nil {
		return js.Value{}, err
	}
	loop := Get(r)
	if loop != nil {
		loop.milestones, loop.observerCounts = milestones, observers
		loop.writeMilestones()
	}
	consts, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, c := range gcConstants {
		if err := consts.Set(c.name, c.v); err != nil {
			return js.Value{}, err
		}
	}
	hidden := func(name string, i int) error { // NODE_DEFINE_HIDDEN_CONSTANT: read-only, not enumerable
		v, err := r.ToValue(i)
		if err != nil {
			return err
		}
		return consts.DefineDataProperty(name, v, false, false, false)
	}
	for i, t := range entryTypes {
		if err := hidden("NODE_PERFORMANCE_ENTRY_TYPE_"+strings.ToUpper(t), i); err != nil {
			return js.Value{}, err
		}
	}
	for i, n := range milestoneNames {
		if err := hidden("NODE_PERFORMANCE_MILESTONE_"+n, i); err != nil {
			return js.Value{}, err
		}
	}
	hist, eld, err := histogramClasses(r)
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("Histogram", hist); err != nil {
		return js.Value{}, err
	}
	var entryCallback js.Value
	fns := []struct {
		name string
		f    js.Func
	}{
		{"setupObservers", func(call js.FunctionCall) (js.Value, error) {
			entryCallback = call.Argument(0)
			return js.Value{}, nil
		}},
		{"notify", func(call js.FunctionCall) (js.Value, error) {
			t := call.Argument(0).String()
			for i, name := range entryTypes {
				if name == t && loop != nil && loop.info(loop.observerCounts, i) != 0 && entryCallback.IsFunction() {
					return entryCallback.Call(js.Value{}, call.Argument(1))
				}
			}
			return js.Value{}, nil
		}},
		{"loopIdleTime", func(js.FunctionCall) (js.Value, error) {
			if loop == nil {
				return r.ToValue(0)
			}
			return r.ToValue(float64(loop.idleNs.Load()) / 1e6)
		}},
		{"markBootstrapComplete", func(js.FunctionCall) (js.Value, error) {
			if loop != nil {
				loop.mark(milestoneBootstrapComplete)
			}
			return js.Value{}, nil
		}},
		{"uvMetricsInfo", func(js.FunctionCall) (js.Value, error) {
			if loop == nil {
				return r.ToValue([]any{0, 0, 0})
			}
			return r.ToValue([]any{loop.loopCount, loop.events, loop.eventsWaiting})
		}},
	}
	// node_perf.cc's order: createELDHistogram comes after loopIdleTime.
	for i, f := range fns {
		if i == 3 {
			if err := o.Set("createELDHistogram", eld); err != nil {
				return js.Value{}, err
			}
		}
		if err := goutil.SetFunc(r, o, f.name, f.f); err != nil {
			return js.Value{}, err
		}
	}
	now, err := r.NewFastMethod("now", 0, func(js.FastCall) (js.Raw, bool) { return Now(), true },
		func(js.RawCall) (js.Raw, error) { return Now(), nil })
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		k string
		v js.Value
	}{{"now", now}, {"observerCounts", observers}, {"milestones", milestones}} {
		if err := o.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, o.DefineDataProperty("constants", consts, false, false, false)
}

// Now is the binding's now(): the milliseconds since the time origin.
func Now() js.Raw { return js.NumberRaw(float64(nodehost.Hrtime()) / 1e6) }
