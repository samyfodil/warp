package eventloop

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// The bindings of node's async_hooks that are the event loop's state: async_wrap (asyncwrap.go),
// async_context_frame (the engine's continuation-preserved data, which every promise reaction
// captures and the loop's callbacks restore) and task_queue's enqueueMicrotask. The JS is node's
// own (internal/builtin's lib).

func init() {
	builtin.RegisterBinding("async_context_frame", func(r *js.Runtime) (js.Value, error) {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err = goutil.SetContinuationFunc(r, o, "getContinuationPreservedEmbedderData", false); err != nil {
			return js.Value{}, err
		}
		err = goutil.SetContinuationFunc(r, o, "setContinuationPreservedEmbedderData", true)
		return o, err
	})
	builtin.RegisterBinding("async_wrap", asyncWrapBinding)
	builtin.RegisterBinding("task_queue", taskQueue)
}

// taskQueue is the part of internalBinding('task_queue') the ported modules use: enqueueMicrotask,
// V8's EnqueueMicrotask, whose callback's exception is an uncaught exception.
func taskQueue(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	loop := Get(r)
	if loop == nil {
		return js.Value{}, nerrors.Throw(r.NewError("Error", "task_queue: no event loop"))
	}
	qm, err := loop.QueueMicrotask()
	if err != nil {
		return js.Value{}, err
	}
	return o, o.Set("enqueueMicrotask", qm)
}
