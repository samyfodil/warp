package js

import "github.com/samyfodil/warp/internal/value"

// NewCallbackQueue makes an empty callback queue, an embedder's queue of calls (V8's MicrotaskQueue of
// callback tasks; node's nextTick queue) that QueueCallback and a function with the FastQueueCallback
// fast path append to and RunCallbacks runs. Its Value is opaque.
func (r *Runtime) NewCallbackQueue() (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) {
		q, err := r.vm.NewCallbackQueue()
		if err != nil {
			return Value{}, r.convertErr(err)
		}
		return r.wrap(q)
	})
}

// QueueCallback queues on queue a call of callback with this undefined and args, to be made under
// the continuation-preserved data current now (ContinuationData).
func (r *Runtime) QueueCallback(queue, callback Value, args ...Value) error {
	q, err := r.raw(queue)
	if err != nil {
		return err
	}
	f, err := r.raw(callback)
	if err != nil {
		return err
	}
	a := value.Undefined
	if len(args) > 0 {
		arr, err := r.NewArray(args...)
		if err != nil {
			return err
		}
		a = r.own(arr)
	}
	_, err = r.alloc(func() (Value, error) { return Value{}, r.convertErr(r.vm.QueueCallback(q, f, a)) })
	return err
}

// CallbacksQueued reports whether queue holds a call.
func (r *Runtime) CallbacksQueued(queue Value) bool { return r.vm.CallbacksQueued(r.own(queue)) }

// RunCallbacks makes the calls queue holds, in order, the ones they queue included, each under the
// continuation-preserved data it was queued under, and leaves queue empty. A call that throws leaves
// the calls after it queued, and its exception is the error.
func (r *Runtime) RunCallbacks(queue Value) error { return r.RunCallbacksAt(queue, nil) }

// RunCallbacksAt is RunCallbacks inside an InFrame frame that moves to sites[n] for each call with n
// arguments, the last site for any more: node's processTicksAndRejections calls a tick's callback
// from another line for each count of arguments up to four.
func (r *Runtime) RunCallbacksAt(queue Value, sites []FrameSite) error {
	q, err := r.raw(queue)
	if err != nil {
		return err
	}
	var site func(int) uint32
	if len(sites) > 0 {
		site = func(n int) uint32 { return sites[min(n, len(sites)-1)].id }
	}
	_, err = r.op(func() (value.Value, error) { return value.Undefined, r.vm.RunCallbacks(q, site) })
	return err
}

// QueueJob queues a callable job, V8's EnqueueMicrotask of a function: callback joins the promise
// job queue, to be called with no arguments and this undefined under the continuation-preserved
// data current now; its result goes nowhere, and what it throws goes to SetJobErrorHandler's
// handler.
func (r *Runtime) QueueJob(callback Value) error {
	f, err := r.raw(callback)
	if err != nil {
		return err
	}
	_, err = r.alloc(func() (Value, error) { return Value{}, r.convertErr(r.vm.QueueJob(f)) })
	return err
}

// SetJobErrorHandler makes handler the receiver of what a callable job (QueueJob) throws, as V8's
// message listener is (node reports it as an uncaught exception), and the job queue runs on unless
// handler returns an error. With none, the exception is the error of the run that ran the job.
func (r *Runtime) SetJobErrorHandler(handler func(exception Value) error) {
	if handler == nil {
		r.vm.SetJobErrorHandler(nil)
		return
	}
	r.vm.SetJobErrorHandler(func(v value.Value) error {
		ex, err := r.wrap(v)
		if err != nil {
			return err
		}
		return handler(ex)
	})
}
