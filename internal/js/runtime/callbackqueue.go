package runtime

import "github.com/samyfodil/warp/internal/value"

// A callback queue is an embedder's queue of calls (V8's MicrotaskQueue of callback tasks; node's
// nextTick queue): an array of (callback, arguments, data) triples, each a call of callback with this
// undefined and its arguments (undefined for none, else an array of them) under data, the
// continuation-preserved data current when it was queued. QueueCallback and HandQueueCallback, its
// native enqueue, append to it; RunCallbacks runs it.

// NewCallbackQueue makes an empty callback queue.
func (vm *VM) NewCallbackQueue() (value.Value, error) { return vm.arrayFromValues(nil) }

// QueueCallback queues on queue a call of callback with args, undefined for none.
func (vm *VM) QueueCallback(queue, callback, args value.Value) error {
	for _, v := range [3]value.Value{callback, args, vm.ContinuationData()} {
		if err := vm.listAppendFast(queue, v); err != nil {
			return err
		}
	}
	return nil
}

// CallbacksQueued reports whether queue holds a call.
func (vm *VM) CallbacksQueued(queue value.Value) bool {
	elems := vm.arrayElements(queue.Ref())
	return elems != 0 && vm.readU32(elems, value.ElemLengthOff) != 0
}

// CallbackCount is the number of calls queue holds: the ones queued and not yet made, and during a
// run the ones it made and has not yet removed.
func (vm *VM) CallbackCount(queue value.Value) int {
	elems := vm.arrayElements(queue.Ref())
	if elems == 0 {
		return 0
	}
	return int(vm.readU32(elems, value.ElemLengthOff) / 3)
}

// CallbackAt is queue's call i, counted as CallbackCount counts: its callback, its arguments
// (undefined for none, else an array of them) and the continuation-preserved data it was queued
// under; undefined for all three past the last call.
func (vm *VM) CallbackAt(queue value.Value, i int) (callback, args, data value.Value) {
	elems := vm.arrayElements(queue.Ref())
	if elems == 0 || i < 0 || uint32(3*i+3) > vm.readU32(elems, value.ElemLengthOff) {
		return value.Undefined, value.Undefined, value.Undefined
	}
	return vm.elemAt(elems, uint32(3*i)), vm.elemAt(elems, uint32(3*i+1)), vm.elemAt(elems, uint32(3*i+2))
}

// RunCallbacks makes the calls queue holds, in order, the ones they queue included, each under its
// data with the continuation-preserved data current before restored after it, and leaves queue
// empty. A call that throws leaves the calls after it queued and returns the error. When site is not
// nil, the newest host frame moves to site(n) for a call with n arguments (MoveHostFrame).
func (vm *VM) RunCallbacks(queue value.Value, site func(argc int) uint32) error {
	return vm.RunCallbacksObserved(queue, site, nil, nil)
}

// RunCallbacksObserved is RunCallbacks with enter, when not nil, called before each call is made,
// under its data, and exit after it, failed when it threw, before the data current before comes
// back; each with the call's index as CallbackCount counts it. An error from enter leaves its call
// unmade and removed, and one from exit is the error of a call that did not throw: either ends the
// run, the calls after it left queued.
func (vm *VM) RunCallbacksObserved(queue value.Value, site func(argc int) uint32, enter func(i int) error, exit func(i int, failed bool) error) error {
	prior := vm.ContinuationData()
	argv := vm.callbackArgs[:0]
	vm.callbackArgs = nil // a nested RunCallbacks starts its own
	for i := uint32(0); ; i += 3 {
		elems := vm.arrayElements(queue.Ref())
		n := uint32(0)
		if elems != 0 {
			n = vm.readU32(elems, value.ElemLengthOff)
		}
		if i+3 > n {
			if elems != 0 {
				vm.truncateDense(elems, n, 0)
			}
			vm.callbackArgs = argv
			return nil
		}
		fn, args := vm.elemAt(elems, i), vm.elemAt(elems, i+1)
		argv = argv[:0]
		if args.IsObject() {
			if a := vm.arrayElements(args.Ref()); a != 0 {
				for j, m := uint32(0), vm.readU32(a, value.ElemLengthOff); j < m; j++ {
					argv = append(argv, vm.elemAt(a, j))
				}
			}
		}
		vm.SetContinuationData(vm.elemAt(elems, i+2))
		if enter != nil {
			e := vm.enterGoCallback()
			err := enter(int(i / 3))
			vm.leaveGoCallback(&e)
			if err != nil {
				vm.SetContinuationData(prior)
				vm.dropCallbacks(queue, i+3)
				vm.callbackArgs = argv
				return err
			}
		}
		if site != nil && len(vm.hostFrames) > 0 {
			vm.MoveHostFrame(site(len(argv)))
		}
		_, err := vm.Call(fn, value.Undefined, argv)
		if exit != nil {
			e := vm.enterGoCallback()
			xerr := exit(int(i/3), err != nil)
			vm.leaveGoCallback(&e)
			if err == nil {
				err = xerr
			}
		}
		vm.SetContinuationData(prior)
		if err != nil {
			vm.dropCallbacks(queue, i+3)
			vm.callbackArgs = argv
			return err
		}
	}
}

// dropCallbacks removes queue's first n entries, the calls made, moving the rest to its front.
func (vm *VM) dropCallbacks(queue value.Value, n uint32) {
	elems := vm.arrayElements(queue.Ref())
	if elems == 0 {
		return
	}
	length := vm.readU32(elems, value.ElemLengthOff)
	for i := n; i < length; i++ {
		vm.setElemAt(elems, i-n, vm.elemAt(elems, i))
	}
	vm.truncateDense(elems, length, length-n)
}
