package eventloop

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

func init() { builtin.RegisterInternal("internal/process/task_queues", loadTaskQueues) }

// loadTaskQueues is node's internal/process/task_queues: queueMicrotask, and setupTaskQueue, which
// hands back nextTick (process.nextTick) and runNextTicks. The loop listens for rejections and runs
// its ticks from the start, so a setup has nothing more to set.
func loadTaskQueues(r *js.Runtime, module js.Value) error {
	loop := Get(r)
	if loop == nil {
		return nerrors.Throw(r.NewError("Error", "the task queues need an event loop"))
	}
	l := goutil.NewLib(r)
	runNextTicks, err := l.Function("runNextTicks", 0, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, loop.runNextTicks(c.This)
	})
	if err != nil {
		return err
	}
	runNextTicks = runNextTicks.Keep()
	setup, err := r.NewMethod("setupTaskQueue", 0, func(js.FunctionCall) (js.Value, error) {
		return l.Scope("nextTick", loop.nextTick, "runNextTicks", runNextTicks)
	})
	if err != nil {
		return err
	}
	exports, err := l.Scope("setupTaskQueue", setup, "queueMicrotask", loop.queueMicrotask)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}
