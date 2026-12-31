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
	if r.faultErr != nil {
		return r.faultErr
	}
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
func (r *Runtime) CallbacksQueued(queue Value) bool {
	return r.faultErr == nil && r.vm.CallbacksQueued(r.own(queue))
}

// RunCallbacks makes the calls queue holds, in order, the ones they queue included, each under the
// continuation-preserved data it was queued under, and leaves queue empty. A call that throws leaves
// the calls after it queued, and its exception is the error.
func (r *Runtime) RunCallbacks(queue Value) error { return r.RunCallbacksAt(queue, nil) }

// RunCallbacksAt is RunCallbacks inside an InFrame frame that moves to sites[n] for each call with n
// arguments, the last site for any more: node's processTicksAndRejections calls a tick's callback
// from another line for each count of arguments up to four.
func (r *Runtime) RunCallbacksAt(queue Value, sites []FrameSite) error {
	return r.RunCallbacksObserved(queue, sites, nil, nil)
}

// RunCallbacksObserved is RunCallbacksAt with an observer of each call, as an embedder's task queue
// tells its own bookkeeping (node's processTicksAndRejections, the tick's async context around it):
// enter, when not nil, is called before the call is made, under the data it was queued under, and
// exit after it, failed when it threw, each with the call's index (CallbackAt). An error from enter
// leaves its call unmade and removed; one from exit is the error of a call that did not throw. Either
// ends the run with the calls after it left queued.
func (r *Runtime) RunCallbacksObserved(queue Value, sites []FrameSite, enter func(i int) error, exit func(i int, failed bool) error) error {
	q, err := r.raw(queue)
	if err != nil {
		return err
	}
	var site func(int) uint32
	if len(sites) > 0 {
		site = func(n int) uint32 { return sites[min(n, len(sites)-1)].id }
	}
	_, err = r.op(func() (value.Value, error) { return value.Undefined, r.vm.RunCallbacksObserved(q, site, enter, exit) })
	return err
}

// CallbackCount is the number of calls queue holds: the ones queued and not yet made, and during a
// run the ones it made and has not yet removed, which it removes when it ends.
func (r *Runtime) CallbackCount(queue Value) int {
	if r.faultErr != nil {
		return 0
	}
	return r.vm.CallbackCount(r.own(queue))
}

// CallbackAt is queue's call i, counted as CallbackCount counts: its callback, its arguments
// (undefined for none, else an array of them) and the continuation-preserved data it was queued
// under; undefined for all three past the last call.
func (r *Runtime) CallbackAt(queue Value, i int) (callback, args, data Value, err error) {
	if r.faultErr != nil {
		return Value{}, Value{}, Value{}, r.faultErr
	}
	q, err := r.raw(queue)
	if err != nil {
		return Value{}, Value{}, Value{}, err
	}
	fn, a, d := r.vm.CallbackAt(q, i)
	if callback, err = r.wrap(fn); err != nil {
		return Value{}, Value{}, Value{}, err
	}
	if args, err = r.wrap(a); err != nil {
		return Value{}, Value{}, Value{}, err
	}
	data, err = r.wrap(d)
	return callback, args, data, err
}

// QueueJob queues a callable job, V8's EnqueueMicrotask of a function: callback joins the promise
// job queue, to be called with no arguments and this undefined under the continuation-preserved
// data current now; its result goes nowhere, and what it throws goes to SetJobErrorHandler's
// handler.
func (r *Runtime) QueueJob(callback Value) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	f, err := r.raw(callback)
	if err != nil {
		return err
	}
	_, err = r.alloc(func() (Value, error) { return Value{}, r.convertErr(r.vm.QueueJob(f)) })
	return err
}

// QueueJobWith is QueueJob of a job that calls callback with arg, V8's EnqueueMicrotask of a callback
// with its data: one host function serves every job, each with its own data.
func (r *Runtime) QueueJobWith(callback, arg Value) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	f, err := r.raw(callback)
	if err != nil {
		return err
	}
	a, err := r.raw(arg)
	if err != nil {
		return err
	}
	_, err = r.alloc(func() (Value, error) { return Value{}, r.convertErr(r.vm.QueueJobWith(f, a)) })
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
