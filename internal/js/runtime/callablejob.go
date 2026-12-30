package runtime

import "github.com/samyfodil/warp/internal/value"

// QueueJob queues a callable job, V8's EnqueueMicrotask of a function: fn joins the promise job
// queue, to be called with no arguments and this undefined under the continuation-preserved data
// current now. Its result goes nowhere; what it throws goes to the job error handler.
// HandQueueJob, its native enqueue, does the same in machine code.
func (vm *VM) QueueJob(fn value.Value) error {
	if !fn.IsFunction() {
		return vm.throwType("QueueJob: not a function")
	}
	react, err := vm.newReaction(value.ReactCallback, 0, 0, 0, fn, value.Undefined)
	if err != nil {
		return err
	}
	vm.enqueueJob(react)
	return nil
}

// QueueJobWith queues a callable job that calls fn with arg (V8's EnqueueMicrotask of a callback
// with its data), as QueueJob's calls fn with none.
func (vm *VM) QueueJobWith(fn, arg value.Value) error {
	if !fn.IsFunction() {
		return vm.throwType("QueueJobWith: not a function")
	}
	react, err := vm.newReaction(value.ReactCallbackArg, 0, 0, 0, fn, arg)
	if err != nil {
		return err
	}
	vm.enqueueJob(react)
	return nil
}

// SetJobErrorHandler makes handler the receiver of what a callable job throws (V8's message
// listener; node reports it as an uncaught exception): the job run goes on unless handler returns
// an error. With no handler, the exception ends the job run as a promise hook's does not.
func (vm *VM) SetJobErrorHandler(handler func(value.Value) error) { vm.jobErrorHandler = handler }

// jobError is the outcome of a callable job that ended with err.
func (vm *VM) jobError(err error) error {
	te, ok := err.(*ThrownError)
	if !ok || vm.jobErrorHandler == nil {
		return err
	}
	e := vm.enterGoCallback()
	err = vm.jobErrorHandler(te.Value)
	vm.leaveGoCallback(&e)
	return err
}
