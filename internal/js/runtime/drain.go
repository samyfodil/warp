package runtime

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// drainsNative reports whether the job at the head of the queue, react, may run in machine code
// (jitcore.DrainJobs) while nothing Go watches per job is on: a .then reaction, an await's resume, a
// PromiseResolveThenableJob, a react to with no handler for the outcome.
func (vm *VM) drainsNative(react uint32) bool {
	if !vm.useNative || !vm.drainUnwatched() {
		return false
	}
	switch vm.readU32(react, value.ReactKindOff) {
	case value.ReactNormal, value.ReactAsync, value.ReactResolveThenable, value.ReactCallback:
		return true
	case value.ReactBound, value.ReactBoundOne:
		return vm.boundIdle(react) || vm.boundStep(react)
	}
	return false
}

// boundStep reports whether react to reaction react is one machine code runs by its handler's native
// kernel (jitcore.RunsAsStep): one bound object, no derived promise, a settled source whose outcome's
// handler is a host function with such a kernel.
func (vm *VM) boundStep(react uint32) bool {
	if vm.readU32(react, value.ReactKindOff) != value.ReactBoundOne || vm.readU32(react, value.ReactDerivedOff) != 0 {
		return false
	}
	var h value.Value
	switch vm.readU32(vm.readU32(react, value.ReactSourceOff), value.PromStateOff) {
	case value.PromiseFulfilled:
		h = vm.readCellValue(react, value.ReactFulfillOff)
	case value.PromiseRejected:
		h = vm.readCellValue(react, value.ReactRejectOff)
	default:
		return false
	}
	if !h.IsFunction() {
		return false
	}
	cell := vm.objInternal(h.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindHost {
		return false
	}
	k := vm.readU32(cell, value.FuncFlagsOff) >> value.FuncFlagNativeShift
	return k != 0 && jitcore.RunsAsStep(jitcore.HandKernel(k-1))
}

// boundIdle reports whether react to reaction react has no handler for its source's outcome: running
// it does nothing but pass a fulfillment to the derived promise promise hooks made, if any.
func (vm *VM) boundIdle(react uint32) bool {
	if vm.readU32(vm.readU32(react, value.ReactSourceOff), value.PromStateOff) == value.PromiseRejected {
		return !vm.readCellValue(react, value.ReactRejectOff).IsFunction() && vm.readU32(react, value.ReactDerivedOff) == 0
	}
	return !vm.readCellValue(react, value.ReactFulfillOff).IsFunction()
}

// drainUnwatched reports whether nothing Go watches per job is on: promise hooks, outstanding
// Atomics.waitAsync records, the function-entry hook. A job Go finishes can turn them on.
func (vm *VM) drainUnwatched() bool {
	return !vm.promiseHooksOn && len(vm.asyncWaits) == 0 && FuncEntryHook == nil
}

// drainJobs is jitcore.DrainJobs, an entry that catches no panic out of a fast variant's call its
// code makes (enterCaught): each call catches its own. While it runs, the record it took off the
// queue is a root (vm.drains); the one a previous call left is not, since a collection since may have
// freed it, and neither is the handler stack a previous call's resume set aside (DrainState.HStack).
// Its frames are native frames on the stack, as the driver's: a collection a host call made in place
// starts meanwhile walks them through the exit stack, and the async calls they made through their
// charges, or waits.
func (vm *VM) drainJobs(arena []byte, st *jitcore.DrainState) uint64 {
	at, entryFn := vm.fastCatchAt, vm.fastEntryFn
	vm.fastCatchAt, vm.fastEntryFn = 0, 0
	nested := vm.fastNest()
	st.React, st.HStack = 0, 0
	vm.drains = append(vm.drains, st)
	vm.loweredDepth++
	r := jitcore.DrainJobs(arena, st)
	vm.loweredDepth--
	vm.drains = vm.drains[:len(vm.drains)-1]
	if nested {
		vm.fastUnnest()
	}
	vm.fastCatchAt, vm.fastEntryFn = at, entryFn
	return r
}

// drainNative runs the job queue in machine code until it is empty, which it reports, or until the
// job at its head is one machine code does not run. A job machine code hands back part-done is
// finished here, as runReaction would finish it.
func (vm *VM) drainNative() (bool, error) {
	prevCtx, prevJob := vm.ContinuationData(), vm.curJob
	defer vm.leaveDrain(prevCtx, prevJob)
	if s := vm.handlerStack(); vm.holdHandlers() {
		defer vm.mem.Unpin(mem.Ref(s))
	}
	// Arbitrary JS runs from here, as at Call: a host call made in place that drains the queue makes
	// its bookkeeping first, so its return puts back the activation the jobs' frames replace.
	vm.flushHost()
	vm.dropIdxMemo()
	vm.deoptCallerFrame, vm.deoptCallerFunc = 0, 0
	st := vm.drainState()
	defer vm.putDrainState()
	for {
		vm.curJob = jobInNative
		arena := vm.mem.Bytes()
		load.NoteGoroutine(arena)
		st.Then, st.ThenKey = vm.protectedThen(), uint64(vm.thenKey)
		st.FinData = vm.finallyDrainData()
		st.Rejects = 0
		if !vm.iterReturnDefined {
			st.Rejects = 1
		}
		r := vm.drainJobs(arena, st)
		switch r >> 32 {
		case jitcore.DrainEmpty:
			return true, nil
		case jitcore.DrainSkipped:
			return false, nil
		}
		vm.curJob = uint32(r)
		err := vm.finishDrained(uint32(r), st, r>>32 == jitcore.DrainExited)
		vm.clearKeptObjects()
		if err != nil || !vm.drainUnwatched() {
			return vm.jobHead() == 0, err
		}
	}
}

// leaveDrain is drainNative's exit: the continuation data and the running job are the caller's again.
func (vm *VM) leaveDrain(prevCtx value.Value, prevJob uint32) {
	vm.SetContinuationData(prevCtx)
	vm.curJob = prevJob
}

// finishDrained finishes the job react that DrainJobs took off the queue and handed back: an exited
// handler runs to its return in the driver, as enterNative runs it, then the derived promise is
// resolved with its result or rejected with what it threw.
func (vm *VM) finishDrained(react uint32, st *jitcore.DrainState, exited bool) error {
	vm.liveReacts = append(vm.liveReacts, react)
	defer func() { vm.liveReacts = vm.liveReacts[:len(vm.liveReacts)-1] }()
	if vm.readU32(react, value.ReactKindOff) == value.ReactAsync {
		return vm.finishDrainedAwait(react, st, exited)
	}
	derived := vm.readU32(react, value.ReactDerivedOff)
	callable := vm.readU32(react, value.ReactKindOff) == value.ReactCallback
	res := value.FromPair(st.Result)
	rid := vm.realmID
	// The job's handler is a finally thunk whose onFinally machine code entered: res is onFinally's.
	// A stack trace finds it (drainedFinally) until onFinally has returned.
	finally := st.Finally != 0
	if exited {
		f := mem.Ref(uint32(st.Entry))
		target := int(st.Entry >> 32)
		hbase := uint32(st.HSP)
		savedMid := vm.curMid
		vm.useFnModule(target)
		if vm.mem.ReadUint8(mem.HdrRealmID) != rid {
			vm.adoptKernelRealm()
		}
		var err error
		res, err = vm.driveNativeResume(f, target, hbase, st.Code)
		st.Finally = 0
		vm.mem.PopFrame(f)
		vm.setHandlerSP(hbase)
		if vm.curMid != savedMid {
			vm.useModule(savedMid)
		}
		if vm.realmID != rid {
			vm.adoptRealmAt(rid)
		}
		if callable {
			return vm.jobError(err)
		}
		if err != nil {
			if te, ok := err.(*ThrownError); ok {
				vm.rejectPromise(derived, te.Value)
				return nil
			}
			return err
		}
	} else {
		st.Finally = 0
		if vm.mem.ReadUint8(mem.HdrRealmID) != rid {
			vm.adoptKernelRealm()
			vm.adoptRealmAt(rid)
		}
	}
	if callable {
		return nil
	}
	if finally {
		var err error
		if res, err = vm.finallyAfter(react, res); err != nil {
			if te, ok := err.(*ThrownError); ok {
				vm.rejectPromise(derived, te.Value)
				return nil
			}
			return err
		}
	}
	return vm.resolvePromise(derived, res)
}

// finishDrainedAwait finishes the await's resume react that DrainJobs handed back. A body that exited
// runs on in the driver to its next park, return or throw, as stepFrame runs it, with the state
// stepFrame keeps in Go, which the resume in machine code did not make: the handler stack it swapped
// in pinned, the one it set aside held, the generator current and rooted. A body parked at an await whose operand machine code
// does not take (DrainState.Result) awaits it here; a result it does not settle resolves the result
// promise here.
func (vm *VM) finishDrainedAwait(react uint32, st *jitcore.DrainState, exited bool) error {
	gen := vm.readU32(react, value.ReactGenOff)
	// Machine code ran the body's heap frame as a stack frame, without the barrier, and a collection
	// while it ran may have made the generator old.
	vm.mem.Barrier(mem.Ref(gen))
	resultProm := vm.readU32(react, value.ReactDerivedOff)
	if !exited {
		if st.Code == 0 {
			return vm.resolvePromise(resultProm, value.FromPair(st.Result))
		}
		return vm.awaitOperand(gen, resultProm, value.FromPair(st.Result), react)
	}
	frame := mem.Ref(uint32(st.Entry))
	target := int(st.Entry >> 32)
	rid := vm.realmID
	savedMid := vm.curMid
	vm.useFnModule(target)
	if vm.mem.ReadUint8(mem.HdrRealmID) != rid {
		vm.adoptKernelRealm()
	}
	saved := handlerState{stack: uint32(st.HStack), sp: uint32(st.HSP), cap: uint32(st.HSP >> 32)}
	saved.held = vm.holdStack(saved.stack)
	vm.mem.Pin(mem.Ref(vm.handlerStack()))
	savedGen, savedKind := vm.curGen, vm.suspendKind
	vm.curGen, vm.suspendKind = gen, suspendNone
	vm.genRoots = append(vm.genRoots, gen)
	v, err := vm.driveNativeResume(frame, target, 0, st.Code)
	kind := vm.suspendKind
	vm.popGenRoot(gen)
	vm.curGen, vm.suspendKind = savedGen, savedKind
	vm.leaveGenHandlers(gen, saved)
	vm.mem.PopFrame(mem.Ref(st.Acct))
	if vm.curMid != savedMid {
		vm.useModule(savedMid)
	}
	if vm.realmID != rid {
		vm.adoptRealmAt(rid)
	}
	v, kind, err = vm.genStepped(gen, v, kind, err, false)
	return vm.asyncStepped(gen, resultProm, v, kind, err, react)
}

// startAsyncNative runs the first step of async frame genCell, whose result promise is promCell, in
// machine code (jitcore.DrainJobs with DrainState.Start): from the body's start to its first await,
// which parks through a reaction made for it as an await's resume parks, or to its return. It reports
// false, having run nothing, when machine code does not enter the frame's code there.
func (vm *VM) startAsyncNative(genCell, promCell uint32) (bool, error) {
	if !vm.useNative || !vm.drainUnwatched() {
		return false, nil
	}
	target := vm.readU32(genCell, value.GenFuncOff)
	f := vm.nativeFn(int(target))
	if f == nil {
		return false, nil
	}
	react, err := vm.newReaction(value.ReactAsync, 0, promCell, genCell, value.Undefined, value.Undefined)
	if err != nil {
		return false, err
	}
	if vm.fnHasTry(target) {
		// The handler stack its first try pushes on, made ahead as enterGenHandlers makes it.
		hs, err := vm.mem.Alloc(value.TagHandlers, 8*handlerRecSize)
		if err != nil {
			return false, err
		}
		vm.writeU32(genCell, value.GenHandlersOff, uint32(hs))
	}
	at := (vm.readU32(genCell, value.GenPcOff) - vm.protoRef(target).Entry) / bytecode.InstrSize
	vm.writeU32(genCell, value.GenNativeOff, uint32(f.Offsets[at]))
	vm.flushHost()
	savedCurrent := vm.mem.ReadUint64(mem.HdrCurrent)
	defer vm.mem.WriteUint64(mem.HdrCurrent, savedCurrent)
	st := vm.drainState()
	defer vm.putDrainState()
	st.Start = uint64(react)
	arena := vm.mem.Bytes()
	load.NoteGoroutine(arena)
	switch r := vm.drainJobs(arena, st); r >> 32 {
	case jitcore.DrainEmpty:
		return true, nil
	case jitcore.DrainSkipped:
		vm.writeU32(genCell, value.GenNativeOff, 0)
		return false, nil
	default:
		return true, vm.finishDrained(react, st, r>>32 == jitcore.DrainExited)
	}
}

// drainState is a cleared DrainState for a native drain at the next depth, which putDrainState gives
// back: each depth keeps one, as a drain's handlers may drain again under it.
func (vm *VM) drainState() *jitcore.DrainState {
	if vm.drainDepth == len(vm.drainStates) {
		vm.drainStates = append(vm.drainStates, new(jitcore.DrainState))
	}
	st := vm.drainStates[vm.drainDepth]
	vm.drainDepth++
	*st = jitcore.DrainState{}
	return st
}

func (vm *VM) putDrainState() { vm.drainDepth-- }

// protectedThen is DrainState.Then: the running realm's %Promise.prototype.then% while its promise
// protector holds, else zero.
func (vm *VM) protectedThen() [2]uint64 {
	if p := vm.mem.ReadUint32(mem.HdrPromiseProto); p != 0 {
		for _, w := range vm.promiseWatches {
			if w.proto == p && !w.tripped {
				return [2]uint64{w.thenFn.Kind, w.thenFn.Payload}
			}
		}
	}
	return [2]uint64{}
}
