package perf_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// internals hands the fixture the modules node's --expose-internals gives it.
func internals(name string, ids ...string) func(*js.Runtime) error {
	return func(vm *js.Runtime) error {
		o, err := vm.NewObject()
		if err != nil {
			return err
		}
		for i := 0; i+1 < len(ids); i += 2 {
			m, err := builtin.Require(vm, ids[i+1])
			if err != nil {
				return err
			}
			if err := o.Set(ids[i], m); err != nil {
				return err
			}
		}
		return vm.Set(name, o)
	}
}

// internal/perf/utils, performance_entry and observe: the exports, the entry classes, the observers
// and their entry lists, the timeline buffers and observer counts, and the frames of their throws.
func TestObserve(t *testing.T) {
	nodetest.Check(t, "testdata/perf_observe.js", internals("perfInternals",
		"utils", "internal/perf/utils", "entries", "internal/perf/performance_entry", "observe", "internal/perf/observe"))
}

// perf_hooks, internal/perf/performance, usertiming and nodetiming: the exports, the Performance
// object, marks and measures, the node timing entry and the buffer-full event, and the frames of their
// throws.
func TestTiming(t *testing.T) {
	nodetest.Check(t, "testdata/perf_timing.js", internals("perfInternals",
		"usertiming", "internal/perf/usertiming", "entries", "internal/perf/performance_entry", "observe", "internal/perf/observe"))
}
