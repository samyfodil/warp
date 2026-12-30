package runtime

// Promises and async/await, with one VM loop and no goroutine. A Promise is an exotic object whose
// ObjInternalOff points to a TagPromise cell (state + result + a pending-reaction list). `.then`
// registers a TagReaction on a promise; settling a promise splices its reaction list onto the VM's
// microtask job queue (jobHead/jobTail, in the arena header). vm.Run drains that queue to empty after the main frame.
//
// An async function reuses the generator machinery: its body is a parked heap frame (suspendFrame),
// `await` is OpYield, and makeAsync drives it. Each `await e` suspends; the driver wraps e in a
// promise and attaches a ReactAsync reaction that resumes the frame.

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// readCellValue / writeCellValue read and write a tagged Value at a byte offset within a cell body.
func (vm *VM) readCellValue(cellRef uint32, off int) value.Value {
	return vm.heap.ReadCellValue(cellRef, off)
}

func (vm *VM) writeCellValue(cellRef uint32, off int, v value.Value) {
	vm.heap.WriteCellValue(cellRef, off, v)
}

// Promise hook kinds, the index of each in promiseHooks.
const (
	promiseHookInit = iota
	promiseHookBefore
	promiseHookAfter
	promiseHookResolve
)

// promiseHookTypes are the PromiseHookType of each kind.
var promiseHookTypes = [4]PromiseHookType{PromiseHookInit, PromiseHookBefore, PromiseHookAfter, PromiseHookResolve}

// runPromiseHook calls the embedder's hook of kind with args, keeping what it throws, then the
// isolate's hook (V8's RunAllPromiseHooks).
func (vm *VM) runPromiseHook(kind int, args ...value.Value) {
	vm.contextPromiseHook(kind, args)
	if vm.promiseHook != nil {
		parent := value.Undefined
		if len(args) > 1 {
			parent = args[1]
		}
		e := vm.enterGoCallback()
		vm.promiseHook(promiseHookTypes[kind], args[0], parent)
		vm.leaveGoCallback(&e)
	}
}

// contextPromiseHook calls the embedder's hook of kind with args, keeping what it throws.
func (vm *VM) contextPromiseHook(kind int, args []value.Value) {
	if fn := vm.promiseHooks[kind]; fn.IsFunction() && !vm.inPromiseHook {
		vm.inPromiseHook = true
		defer func() { vm.inPromiseHook = false }()
		_, err := vm.Call(fn, value.Undefined, args)
		if err != nil {
			vm.promiseHookErr = append(vm.promiseHookErr, err)
		}
	}
}

// resolvedHook runs the isolate's resolve hook for promCell as it is resolved, as V8's
// JSPromise::Resolve runs it: with a thenable too, and again when the thenable settles it.
func (vm *VM) resolvedHook(promCell uint32) {
	if vm.promiseHook != nil {
		e := vm.enterGoCallback()
		vm.promiseHook(PromiseHookResolve, vm.promiseObj(promCell), value.Undefined)
		vm.leaveGoCallback(&e)
	}
}

// settledHooks runs the resolve hooks for promCell, settled now in state. The context's runs as a
// promise settles; for a fulfillment the isolate's has run before it, as the promise was resolved,
// and a rejection runs both (V8's JSPromise::Fulfill and Reject).
func (vm *VM) settledHooks(promCell, state uint32) {
	args := []value.Value{vm.promiseObj(promCell)}
	if state == value.PromiseFulfilled {
		vm.resolvedHook(promCell)
		vm.contextPromiseHook(promiseHookResolve, args)
		return
	}
	vm.runPromiseHook(promiseHookResolve, args...)
}

// newPromise allocates a pending Promise object (proto = %Promise.prototype%) and returns its value
// together with its TagPromise internal cell ref.
func (vm *VM) newPromise() (value.Value, uint32, error) {
	return vm.newPromiseFrom(value.Undefined)
}

// newPromiseFrom is newPromise for a promise derived from parent (a then's), which the init hook
// is told of.
func (vm *VM) newPromiseFrom(parent value.Value) (value.Value, uint32, error) {
	obj, cell, err := vm.allocPromise()
	if err == nil && vm.promiseHooksOn {
		vm.runPromiseHook(promiseHookInit, obj, parent)
	}
	return obj, cell, err
}

// allocPromise births a pending promise's object and its TagPromise cell in one allocation, the
// object unshaped and linked to the cell.
func (vm *VM) allocPromise() (value.Value, uint32, error) {
	tags := [2]uint8{value.TagObject, value.TagPromise}
	totals := [2]uint32{mem.CellTotal(value.ExoObjBodySize), mem.CellTotal(value.PromBodySize)}
	base, err := vm.mem.AllocCells(tags[:], totals[:])
	if err != nil {
		return value.Undefined, 0, err
	}
	obj, cell := uint32(base), uint32(base)+totals[0]+uint32(vm.mem.CellPrefix())
	clear(vm.mem.Body(mem.Ref(obj)))
	clear(vm.mem.Body(mem.Ref(cell)))
	proto := vm.promiseProto
	if proto == 0 {
		proto = vm.objectProto
	}
	vm.writeU32(obj, value.ObjProtoOff, proto)
	vm.writeU32(obj, value.ObjInternalOff, cell)
	vm.writeU32(cell, value.PromObjOff, obj)
	return value.NewObject(obj), cell, nil
}

// promiseCellOf resolves the TagPromise internal cell of a promise object, or 0 if v is not a promise.
func (vm *VM) promiseCellOf(v value.Value) uint32 {
	if v.IsObjectLike() {
		if c := vm.objInternal(v.Ref()); c != 0 && vm.mem.Cell(mem.Ref(c)).Tag == value.TagPromise {
			return c
		}
	}
	return 0
}

// newReaction allocates a reaction/job node. For ReactNormal, onFulfill/onReject are the .then
// handlers and derived is the promise to settle; for ReactAsync, gen is the suspended frame,
// derived is the async result promise and onFulfill the await's throwaway promise (parkAwait).
func (vm *VM) newReaction(kind, source, derived, gen uint32, onFulfill, onReject value.Value) (uint32, error) {
	cell, err := vm.mem.Alloc(value.TagReaction, value.ReactBodySize)
	if err != nil {
		return 0, err
	}
	r := uint32(cell)
	vm.writeU32(r, value.ReactKindOff, kind)
	vm.writeU32(r, value.ReactSourceOff, source)
	vm.writeU32(r, value.ReactDerivedOff, derived)
	vm.writeU32(r, value.ReactGenOff, gen)
	vm.writeCellValue(r, value.ReactFulfillOff, onFulfill)
	vm.writeCellValue(r, value.ReactRejectOff, onReject)
	vm.writeCellValue(r, value.ReactCtxOff, vm.ContinuationData())
	return r, nil
}

// setReactionCapability attaches a result [[Capability]] to a ReactNormal reaction: a holder object
// carrying the capability's promise and resolve/reject functions, stored by ref in ReactCapOff.
// runReaction then completes via cap.resolve/cap.reject instead of settling ReactDerived — the spec's
// PerformPromiseThen with a result capability, used when then's SpeciesConstructor is not %Promise%
// (the result is an instance of C, not a native cell) — and runs the promise hooks for cap.promise.
func (vm *VM) setReactionCapability(react uint32, c *promiseCapability) error {
	holder, err := vm.newObject()
	if err != nil {
		return err
	}
	for _, m := range [...]struct {
		name string
		v    value.Value
	}{{"promise", c.promise}, {"resolve", c.resolve}, {"reject", c.reject}} {
		if err := vm.setMember(holder.Ref(), m.name, m.v); err != nil {
			return err
		}
	}
	vm.writeU32(react, value.ReactCapOff, holder.Ref())
	return nil
}

// hookedPromise is the promise the hooks are told the reaction react runs for, V8's
// promiseOrCapability: its derived promise, or its capability's promise, Undefined for none.
func (vm *VM) hookedPromise(react uint32) value.Value {
	if d := vm.readU32(react, value.ReactDerivedOff); d != 0 {
		return vm.promiseObj(d)
	}
	if c := vm.readU32(react, value.ReactCapOff); c != 0 {
		if p, err := vm.getMember(c, "promise"); err == nil && vm.promiseCellOf(p) != 0 {
			return p
		}
	}
	return value.Undefined
}

// The microtask job queue: a FIFO of TagReaction nodes (promise reactions and async-frame
// resumptions) linked by ReactNextOff, its ends in the arena header (mem.HdrJobHead, HdrJobTail) where
// native code enqueues too. Run drains it after the main frame.
func (vm *VM) jobHead() uint32     { return vm.mem.ReadUint32(mem.HdrJobHead) }
func (vm *VM) jobTail() uint32     { return vm.mem.ReadUint32(mem.HdrJobTail) }
func (vm *VM) setJobHead(r uint32) { vm.mem.WriteUint32(mem.HdrJobHead, r) }
func (vm *VM) setJobTail(r uint32) { vm.mem.WriteUint32(mem.HdrJobTail, r) }

// enqueueJob appends a reaction node to the tail of the microtask job queue (FIFO).
func (vm *VM) enqueueJob(react uint32) {
	vm.writeU32(react, value.ReactNextOff, 0)
	if tail := vm.jobTail(); tail == 0 {
		vm.setJobHead(react)
	} else {
		vm.writeU32(tail, value.ReactNextOff, react)
	}
	vm.setJobTail(react)
}

// addReaction registers react on promise promCell: while the promise is pending it joins the
// promise's FIFO reaction list (run when it settles); once settled it is enqueued immediately.
func (vm *VM) addReaction(promCell, react uint32) {
	vm.markHandled(promCell)
	if vm.readU32(promCell, value.PromStateOff) != value.PromisePending {
		vm.enqueueJob(react)
		return
	}
	vm.writeU32(react, value.ReactNextOff, 0)
	if tail := vm.readU32(promCell, value.PromReactTailOff); tail == 0 {
		vm.writeU32(promCell, value.PromReactHeadOff, react)
	} else {
		vm.writeU32(tail, value.ReactNextOff, react)
	}
	vm.writeU32(promCell, value.PromReactTailOff, react)
}

// settle moves promCell into a final state with the given result, then splices its whole pending-
// reaction list onto the microtask job queue (preserving FIFO). A no-op if already settled.
func (vm *VM) settle(promCell, state uint32, result value.Value) {
	if vm.readU32(promCell, value.PromStateOff) != value.PromisePending {
		return
	}
	vm.writeU32(promCell, value.PromStateOff, state)
	vm.writeCellValue(promCell, value.PromResultOff, result)
	if vm.promiseHooksOn {
		vm.settledHooks(promCell, state)
	}
	// RejectPromise step 7: a rejection with no handler is reported to the host (spec 27.2.1.7).
	if state == value.PromiseRejected && vm.rejectCallback.IsFunction() && vm.mem.Cell(mem.Ref(promCell)).Aux&value.PromHandledAux == 0 {
		vm.reportReject(PromiseRejectWithNoHandler, vm.promiseObj(promCell), result)
	}
	head := vm.readU32(promCell, value.PromReactHeadOff)
	tail := vm.readU32(promCell, value.PromReactTailOff)
	vm.writeU32(promCell, value.PromReactHeadOff, 0)
	vm.writeU32(promCell, value.PromReactTailOff, 0)
	if head == 0 {
		return
	}
	if jt := vm.jobTail(); jt == 0 {
		vm.setJobHead(head)
	} else {
		vm.writeU32(jt, value.ReactNextOff, head)
	}
	vm.setJobTail(tail)
}

// markHandled sets promCell's [[PromiseIsHandled]] (PerformPromiseThen step 12), first reporting
// "handle" to the host when the promise is already rejected with no handler (step 11.b). The flag
// lives in the cell header's Aux bits, which no other reader of a TagPromise cell uses.
func (vm *VM) markHandled(promCell uint32) {
	h := vm.mem.Cell(mem.Ref(promCell))
	if h.Aux&value.PromHandledAux != 0 {
		return
	}
	h.Aux |= value.PromHandledAux
	if vm.rejectCallback.IsFunction() && vm.readU32(promCell, value.PromStateOff) == value.PromiseRejected {
		vm.reportReject(PromiseHandlerAddedAfterReject, vm.promiseObj(promCell), value.Undefined)
	}
}

func (vm *VM) fulfillPromise(promCell uint32, v value.Value) {
	vm.settle(promCell, value.PromiseFulfilled, v)
}

func (vm *VM) rejectPromise(promCell uint32, reason value.Value) {
	vm.settle(promCell, value.PromiseRejected, reason)
}

// getThen is Get(o, "then") of the object o.
func (vm *VM) getThen(o value.Value) (value.Value, error) {
	if vm.thenKey == 0 {
		return vm.getMember(o.Ref(), "then")
	}
	return vm.readMember(o, o.Ref(), vm.thenKey)
}

// resolvePromise is the Promise [[Resolve]] operation: if v is itself a promise, promCell adopts its
// eventual state (a passthrough reaction chains them); otherwise promCell fulfills with v. Generic
// (non-Promise) thenable adoption goes through a deferred job. A no-op if promCell already settled.
func (vm *VM) resolvePromise(promCell uint32, v value.Value) error {
	if vm.readU32(promCell, value.PromStateOff) != value.PromisePending {
		return nil
	}
	// SameValue(resolution, promise): resolving a promise with itself is a TypeError (self-resolution).
	if v.IsObjectLike() && v.Ref() == vm.readU32(promCell, value.PromObjOff) {
		selfErr, err := vm.typeError("Chaining cycle detected for promise " + vm.NoSideEffectsToString(v))
		if err != nil {
			return err
		}
		vm.resolvedHook(promCell)
		vm.rejectPromise(promCell, selfErr)
		return nil
	}
	// An object resolution always reads `.then` (spec step 8) — even a native promise, whose `.then`
	// may be overridden. A throwing getter rejects; a non-callable then fulfils with the object.
	if v.IsObjectLike() {
		if vm.mem.Cell(mem.Ref(promCell)).Aux&value.PromPlainAux != 0 {
			vm.fulfillPromise(promCell, v)
			return nil
		}
		// v can be Go's alone (what a job's handler answered), and the lookup can run script.
		mark := vm.holdRoots(v)
		then, terr := vm.getThen(v)
		vm.releaseRoots(mark)
		if terr != nil {
			if te, ok := terr.(*ThrownError); ok { // a throwing `then` getter rejects the promise
				vm.resolvedHook(promCell)
				vm.rejectPromise(promCell, te.Value)
				return nil
			}
			return terr
		}
		if !then.IsFunction() {
			vm.fulfillPromise(promCell, v)
			return nil
		}
		// Any object with a callable then (a generic thenable or a promise) adopts via a deferred
		// PromiseResolveThenableJob that calls then(resolve, reject), per the Promise Resolve
		// Functions (steps 8-12).
		react, err := vm.newReaction(value.ReactResolveThenable, 0, promCell, 0, then, v)
		if err != nil {
			return err
		}
		vm.resolvedHook(promCell)
		vm.enqueueJob(react)
		return nil
	}
	vm.fulfillPromise(promCell, v)
	return nil
}

// runResolveThenable runs a PromiseResolveThenableJob (ReactResolveThenable): then(thenable, resolve,
// reject) with the resolving functions of the promise being resolved, made now as the job's step 1
// makes them, a throw of then rejecting it. When then is %Promise.prototype.then% and the thenable a
// plain promise of the running realm (plainPromise), that call's only effects are the reaction it
// registers on the thenable and the derived promise it makes, which nothing can reach; so, as V8
// does, the job registers a reaction that passes the thenable's outcome straight to the promise.
// Promise hooks see that derived promise, so with them on the job makes the call, as V8's does.
func (vm *VM) runResolveThenable(react uint32) error {
	promCell := vm.readU32(react, value.ReactDerivedOff)
	then, thenable := vm.readCellValue(react, value.ReactFulfillOff), vm.readCellValue(react, value.ReactRejectOff)
	if tc := vm.promiseCellOf(thenable); tc != 0 && !vm.promiseHooksOn && vm.hostTrait(then) == hostTraitPromiseThen && vm.plainPromise(thenable.Ref()) {
		pass, err := vm.newReaction(value.ReactNormal, tc, promCell, 0, value.Undefined, value.Undefined)
		if err != nil {
			return err
		}
		vm.addReaction(tc, pass)
		return nil
	}
	resolve, reject, err := vm.capabilityFns(vm.promiseObj(promCell))
	if err != nil {
		return err
	}
	// The resolving functions are Go's alone until then's frame takes them, and a then that is a
	// proxy runs script first.
	defer vm.releaseRoots(vm.holdRoots(resolve, reject))
	if _, err := vm.call2(then, thenable, resolve, reject); err != nil {
		if te, ok := err.(*ThrownError); ok {
			_, e := vm.call1(reject, value.Undefined, te.Value)
			return e
		}
		return err
	}
	return nil
}

// promiseCtorByData reports whether promise obj's constructor is the running realm's %Promise% with
// no code to run for the Get: obj has no own property and the prototype that realm's promise protector
// watches, whose constructor is then that data property.
func (vm *VM) promiseCtorByData(obj uint32) bool {
	p := vm.mem.ReadUint32(mem.HdrPromiseProto)
	return p != 0 && vm.readU32(obj, value.ObjProtoOff) == p && vm.readU32(obj, value.ObjCountOff) == 0
}

// plainPromise reports whether SpeciesConstructor(obj, %Promise%), as then runs it, answers
// %Promise% by reading data only: obj has no own property and %Promise.prototype% as its prototype,
// whose constructor is the data property %Promise%, whose @@species getter answers its receiver.
func (vm *VM) plainPromise(obj uint32) bool {
	if vm.readU32(obj, value.ObjCountOff) != 0 || vm.readU32(obj, value.ObjProtoOff) != vm.promiseProto || !vm.promiseCtor.IsFunction() {
		return false
	}
	cell, off, flags, found := vm.ownEntry(vm.promiseProto, vm.ctorKeyRef())
	if !found || flags&value.PropAccessor != 0 || vm.entryValue(cell, off) != vm.promiseCtor {
		return false
	}
	cell, off, flags, found = vm.ownEntry(vm.promiseCtor.Ref(), vm.symSpecies)
	if !found || flags&value.PropAccessor == 0 {
		return false
	}
	return vm.hostTrait(vm.accessorGetter(uint32(vm.entryPayload(cell, off)))) == hostTraitReturnThis
}

// promiseResolveValue is PromiseResolve(%Promise%, v): v unchanged if it is already a promise, else a
// new promise fulfilled with v. Returns the promise's TagPromise cell.
func (vm *VM) promiseResolveValue(v value.Value) (uint32, error) {
	return vm.promiseResolveFrom(v, value.Undefined)
}

// promiseResolveFrom is promiseResolveValue whose wrapping promise derives from parent, which the
// init hook is told of, as V8's Await makes it.
func (vm *VM) promiseResolveFrom(v, parent value.Value) (uint32, error) {
	if c := vm.promiseCellOf(v); c != 0 {
		// PromiseResolve: IsPromise(v) — return v unchanged only if v.constructor is %Promise% (the
		// @@species identity guard). The Get(v,"constructor") is observable (a constructor getter runs).
		if vm.promiseCtorByData(v.Ref()) {
			return c, nil
		}
		if vm.promiseCtor != value.Undefined {
			ctor, err := vm.getMember(v.Ref(), "constructor")
			if err != nil {
				return 0, err
			}
			if ctor == vm.promiseCtor {
				return c, nil
			}
			// constructor differs → fall through and wrap v in a fresh %Promise%.
		} else {
			return c, nil
		}
	}
	_, cell, err := vm.newPromiseFrom(parent)
	if err != nil {
		return 0, err
	}
	// resolve (not fulfill) so a generic thenable operand of `await` is adopted, per PromiseResolve.
	// Reading its then runs JS, which may collect, and only this call holds the promise.
	vm.livePromCells = append(vm.livePromCells, cell)
	err = vm.resolvePromise(cell, v)
	vm.livePromCells = vm.livePromCells[:len(vm.livePromCells)-1]
	if err != nil {
		return 0, err
	}
	return cell, nil
}

// drainMicrotasks runs queued reactions until the queue is empty (jobs may enqueue more). A returned
// error is an engine fault; JS throws inside a reaction are caught in runReaction and become rejections.
// asyncWaitSettlePeriod is how many microtasks drainMicrotasks runs between checks for a ready
// Atomics.waitAsync. Any value works: it trades starvation latency behind a self-re-enqueueing chain
// against one len() check per job. See the call site for why the check has to exist at all.
const asyncWaitSettlePeriod = 64

func (vm *VM) drainMicrotasks() error {
	vm.runningJobs++
	defer func() { vm.runningJobs-- }()
	n := 0
	for vm.jobHead() != 0 {
		react := vm.jobHead()
		if vm.drainsNative(react) {
			empty, err := vm.drainNative()
			if err != nil {
				return err
			}
			if empty {
				break
			}
			react = vm.jobHead()
		}
		next := vm.readU32(react, value.ReactNextOff)
		vm.setJobHead(next)
		if next == 0 {
			vm.setJobTail(0)
		}
		err := vm.runReaction(react)
		vm.clearKeptObjects()
		if err != nil {
			return err
		}
		// A chain that re-enqueues itself never lets the queue empty, and the atomicsHelper.js
		// setTimeout polyfill (installed whenever the host has no real timer) is exactly that chain.
		// drainAfterMain's settle pass runs only on an empty queue, so an outstanding
		// Atomics.waitAsync whose timeout expired would starve behind it; settling every Nth job is
		// gated on one existing, so other programs pay one len==0 check per job.
		//
		// The period is arbitrary and this is a deliberate semantic liberty: the spec drains
		// microtasks before any host task. It is unobservable because it fires only in an unbounded
		// self-re-enqueueing spin. The principled fix is a real macrotask/timer queue, which makes
		// this branch dead.
		if n++; n%asyncWaitSettlePeriod == 0 && len(vm.asyncWaits) > 0 {
			if _, err := vm.settleReadyWaits(); err != nil {
				return err
			}
		}
	}
	return nil
}

// runReaction executes one microtask: it reads its source promise's settled state and result, then
// either resumes an awaiting async frame (ReactAsync) or runs a .then handler and settles the derived
// promise (ReactNormal). A handler that throws rejects the derived promise.
func (vm *VM) runReaction(react uint32) error {
	// The record was popped off the queue before this call, so the queue root no longer covers it —
	// and the JS below collects at safe points. Root it (and through markReaction its source, its
	// derived/result promise, its async frame) for the duration; see the liveReacts field comment for
	// the failure this prevents.
	vm.liveReacts = append(vm.liveReacts, react)
	prevCtx, prevJob := vm.ContinuationData(), vm.curJob
	vm.SetContinuationData(vm.readCellValue(react, value.ReactCtxOff))
	vm.curJob = react
	defer vm.leaveReaction(prevCtx, prevJob)
	if vm.promiseHooksOn {
		var hooked value.Value
		switch vm.readU32(react, value.ReactKindOff) {
		case value.ReactNormal, value.ReactBound, value.ReactBoundOne, value.ReactResolveThenable:
			hooked = vm.hookedPromise(react)
		case value.ReactAsync:
			if t := vm.awaitThrowaway(react); t != 0 {
				hooked = vm.promiseObj(t)
			}
		}
		if hooked.IsObjectLike() {
			vm.runPromiseHook(promiseHookBefore, hooked)
			defer vm.runPromiseHook(promiseHookAfter, hooked)
		}
	}
	return vm.reactionJob(react)
}

// leaveReaction is runReaction's exit: the record is no longer rooted, and the continuation data and
// the running job are the caller's again.
func (vm *VM) leaveReaction(prevCtx value.Value, prevJob uint32) {
	vm.liveReacts = vm.liveReacts[:len(vm.liveReacts)-1]
	vm.SetContinuationData(prevCtx)
	vm.curJob = prevJob
}

// reactionJob is runReaction's job proper. It holds the job's many returns and runReaction the
// defers, so that the defers stay open-coded: past 15 defers times returns, Go runs a function's
// defers through deferprocStack and deferreturn on every call.
func (vm *VM) reactionJob(react uint32) error {
	switch vm.readU32(react, value.ReactKindOff) {
	case value.ReactResolveThenable:
		return vm.runResolveThenable(react)
	case value.ReactCallback:
		_, err := vm.Call(vm.readCellValue(react, value.ReactFulfillOff), value.Undefined, nil)
		return vm.jobError(err)
	case value.ReactCallbackArg:
		_, err := vm.call1(vm.readCellValue(react, value.ReactFulfillOff), value.Undefined, vm.readCellValue(react, value.ReactRejectOff))
		return vm.jobError(err)
	}
	source := vm.readU32(react, value.ReactSourceOff)
	state := vm.readU32(source, value.PromStateOff)
	result := vm.readCellValue(source, value.PromResultOff)
	fulfilled := state == value.PromiseFulfilled

	switch vm.readU32(react, value.ReactKindOff) {
	case value.ReactAsync:
		gen := vm.readU32(react, value.ReactGenOff)
		resultProm := vm.readU32(react, value.ReactDerivedOff)
		// On fulfillment resume normally; on rejection inject a throw at the await.
		if throwaway := vm.awaitThrowaway(react); throwaway != 0 {
			return vm.advanceThrowaway(gen, resultProm, result, !fulfilled, react, throwaway)
		}
		return vm.advanceAsync(gen, resultProm, result, !fulfilled, react)
	case value.ReactAsyncGen:
		// An async generator awaiting: resume its current request on fulfillment; on rejection the
		// await throws out of the body, rejecting the active request.
		agObj := value.NewObject(vm.readU32(react, value.ReactDerivedOff))
		if fulfilled {
			return vm.resumeAsyncGen(agObj, result)
		}
		return vm.asyncGenAwaitRejected(agObj, result)
	case value.ReactAsyncGenReturn:
		// `.return(value)` finished awaiting value: settle the front request {unwrapped, done:true}
		// on fulfillment, or reject it; then drain the queue against the now-completed generator.
		agObj := value.NewObject(vm.readU32(react, value.ReactDerivedOff))
		front := vm.slotGet(agObj, agQHeadKey)
		if err := vm.settleRequest(front, result, true, !fulfilled); err != nil {
			return err
		}
		vm.dequeueRequest(agObj)
		return vm.driveAsyncGen(agObj)
	case value.ReactBound, value.ReactBoundOne:
		return vm.runBoundReaction(react, result, fulfilled)
	case value.ReactAggElement:
		return vm.runAggElement(react, result, fulfilled)
	}

	derived := vm.readU32(react, value.ReactDerivedOff)
	cap := vm.readU32(react, value.ReactCapOff)
	// completeFulfill/completeReject finish the reaction: through the result [[Capability]]'s
	// resolve/reject when one is attached (a non-%Promise% species then), else by settling the
	// native derived promise directly (the %Promise% fast path). What the handler answered or threw
	// lives in Go alone until the callee's frame takes it, and a resolve or reject that is a proxy
	// runs script first (its trap lookup), so it is held for the call.
	completeFulfill := func(v value.Value) error {
		if cap != 0 {
			resolve, err := vm.getMember(cap, "resolve")
			if err != nil {
				return err
			}
			mark := vm.holdRoots(v)
			_, err = vm.call1(resolve, value.Undefined, v)
			vm.releaseRoots(mark)
			return err
		}
		return vm.resolvePromise(derived, v)
	}
	completeReject := func(v value.Value) error {
		if cap != 0 {
			reject, err := vm.getMember(cap, "reject")
			if err != nil {
				return err
			}
			mark := vm.holdRoots(v)
			_, err = vm.call1(reject, value.Undefined, v)
			vm.releaseRoots(mark)
			return err
		}
		vm.rejectPromise(derived, v)
		return nil
	}

	handler := vm.readCellValue(react, value.ReactFulfillOff)
	if !fulfilled {
		handler = vm.readCellValue(react, value.ReactRejectOff)
	}
	if !handler.IsFunction() {
		// No handler for this outcome: pass the settled value straight through to the result.
		if fulfilled {
			return completeFulfill(result)
		}
		return completeReject(result)
	}
	ret, err := vm.call1(handler, value.Undefined, result)
	if err != nil {
		if te, ok := err.(*ThrownError); ok {
			return completeReject(te.Value)
		}
		return err // engine fault
	}
	return completeFulfill(ret)
}

// runBoundReaction runs a ReactBound or ReactBoundOne reaction to its source settling with result.
func (vm *VM) runBoundReaction(react uint32, result value.Value, fulfilled bool) error {
	handler := vm.readCellValue(react, value.ReactFulfillOff)
	if !fulfilled {
		handler = vm.readCellValue(react, value.ReactRejectOff)
	}
	derived := vm.readU32(react, value.ReactDerivedOff)
	if !handler.IsFunction() {
		if derived != 0 {
			if fulfilled {
				return vm.resolvePromise(derived, result)
			}
			vm.rejectPromise(derived, result)
		}
		return nil
	}
	var ret value.Value
	var err error
	if bound := vm.readU32(react, value.ReactGenOff); bound != 0 {
		base := len(vm.reactArgs)
		if vm.readU32(react, value.ReactKindOff) == value.ReactBoundOne {
			vm.reactArgs = append(vm.reactArgs, value.NewObject(bound))
		} else if elems := vm.arrayElements(bound); elems != 0 {
			for i := range vm.readU32(elems, value.ElemLengthOff) {
				vm.reactArgs = append(vm.reactArgs, vm.elemAt(elems, i))
			}
		}
		vm.reactArgs = append(vm.reactArgs, result)
		top := len(vm.reactArgs)
		ret, err = vm.Call(handler, value.Undefined, vm.reactArgs[base:top:top])
		vm.reactArgs = vm.reactArgs[:base]
	} else {
		ret, err = vm.call1(handler, value.Undefined, result)
	}
	if err != nil {
		te, ok := err.(*ThrownError)
		if !ok {
			return err
		}
		if derived != 0 {
			vm.rejectPromise(derived, te.Value)
		}
		return nil
	}
	if derived != 0 {
		return vm.resolvePromise(derived, ret)
	}
	return nil
}

// makeAsync invokes an async function: it parks the body in a heap frame (suspendFrame), creates the
// result Promise, and drives the frame synchronously to its first await (or to completion). It
// returns the result Promise. Subsequent awaits resume via the microtask queue (advanceAsync).
func (vm *VM) makeAsync(fnVal value.Value, args []value.Value, this value.Value) (value.Value, error) {
	genCell, err := vm.suspendFrame(fnVal, args, this)
	if err != nil {
		return value.Undefined, err
	}
	prom, promCell, err := vm.newAsyncPromise(genCell)
	if err != nil {
		return value.Undefined, err
	}
	// Until the first await's reaction names it (advanceAsync), this promise lives ONLY in these Go
	// locals — and the body's synchronous first segment runs full JS below. Root it across that
	// window; see the livePromCells field comment.
	vm.livePromCells = append(vm.livePromCells, promCell)
	defer func() { vm.livePromCells = vm.livePromCells[:len(vm.livePromCells)-1] }()
	// Eager parameter instantiation. Unlike a generator, an async function's FunctionDeclarationInstantiation
	// error does NOT throw synchronously — it REJECTS the result promise (spec: EvaluateAsyncFunctionBody
	// creates the promise capability first, then runs instantiation, rejecting on an abrupt completion).
	// A throw in the body's first segment rejects it the same way, so the entry segment and that segment
	// run as one step: OpGenStart runs on in a frame stepFrame runs.
	vm.skipEmptyEntry(genCell)
	started, err := vm.startAsyncNative(genCell, promCell)
	if err != nil {
		return value.Undefined, err
	}
	if !started {
		if err := vm.advanceAsync(genCell, promCell, value.Undefined, false, 0); err != nil {
			return value.Undefined, err
		}
	}
	return prom, nil
}

// noteGenExit records on the running generator, if frame is its frame, that its body leaves at the
// code offset before after (a return, or a throw it does not catch), as a park records its resume
// point: asyncFrame then shows the frame there, as V8 shows an async function's frame as its
// promise is resolved or rejected from inside it (AsyncFunctionResolve, AsyncFunctionReject).
func (vm *VM) noteGenExit(frame mem.Ref, after uint32) {
	if g := vm.curGen; g != 0 && mem.Ref(vm.readU32(g, value.GenFrameOff)) == frame {
		vm.writeU32(g, value.GenPcOff, after)
	}
}

// noteGenThrow is noteGenExit for a throw at instruction ip of flat function fn in frame that no
// handler catches down to root, the frame of the run, which leaves root where it is: at the throw,
// or at its call that the throw came out of. caller is a frame's caller, its function and the
// instruction it is at.
func (vm *VM) noteGenThrow(root, frame mem.Ref, fn uint32, ip int32, caller func(mem.Ref, uint32) (mem.Ref, uint32, int32)) {
	if mem.Ref(vm.readU32(vm.curGen, value.GenFrameOff)) != root {
		return
	}
	for frame != root {
		if frame, fn, ip = caller(frame, fn); frame == 0 {
			return
		}
	}
	vm.writeU32(vm.curGen, value.GenPcOff, vm.protoRef(fn).Entry+uint32(ip+1)*bytecode.InstrSize)
}

// settleInFrame is asyncStepped's settling, with promise hooks on, of the promise of async frame
// genCell, which ran to v or threw v: in the frame, where its body left it.
func (vm *VM) settleInFrame(genCell, resultProm uint32, v value.Value, threw bool) error {
	vm.pushAsyncFrame(genCell)
	defer vm.PopHostFrame()
	if threw {
		vm.rejectPromise(resultProm, v)
		return nil
	}
	return vm.resolvePromise(resultProm, v)
}

// newAsyncPromise is the result promise of the async frame genCell, made as V8's
// AsyncFunctionEnter makes it, in the frame: the init hook sees the frame at its entry.
func (vm *VM) newAsyncPromise(genCell uint32) (value.Value, uint32, error) {
	if !vm.promiseHooksOn {
		return vm.newPromise()
	}
	vm.genRoots = append(vm.genRoots, genCell)
	vm.pushAsyncFrame(genCell)
	// Deferred: a promise hook that panics may be recovered further up.
	defer func() {
		vm.PopHostFrame()
		vm.genRoots = vm.genRoots[:len(vm.genRoots)-1]
	}()
	return vm.newPromise()
}

// advanceAsync resumes the async frame genCell with resumeVal (resumeThrow injects it as a thrown
// exception at the await point — an await rejection, which a surrounding try/catch may handle). If
// the body returns, it resolves the result promise; if it throws uncaught, it rejects it; if it
// awaits, it wraps the operand in a promise and attaches a ReactAsync reaction that resumes later:
// react, the reaction whose job resumed the frame (no queue or promise holds it any more), or a new
// one when react is 0.
func (vm *VM) advanceAsync(genCell, resultProm uint32, resumeVal value.Value, asThrow bool, react uint32) error {
	mode := resumeNext
	if asThrow {
		mode = resumeThrow
	}
	v, kind, err := vm.stepFrame(genCell, resumeVal, mode)
	return vm.asyncStepped(genCell, resultProm, v, kind, err, react)
}

// asyncStepped is advanceAsync's end, after the step of the async frame genCell that ran to v, parked
// as kind, or failed with err.
func (vm *VM) asyncStepped(genCell, resultProm uint32, v value.Value, kind uint8, err error, react uint32) error {
	if err != nil {
		if te, ok := err.(*ThrownError); ok {
			if vm.promiseHooksOn {
				return vm.settleInFrame(genCell, resultProm, te.Value, true)
			}
			vm.rejectPromise(resultProm, te.Value)
			return nil
		}
		return err // engine fault
	}
	if kind != suspendAwait { // ran to completion (a plain async function never yields)
		if vm.promiseHooksOn {
			return vm.settleInFrame(genCell, resultProm, v, false)
		}
		return vm.resolvePromise(resultProm, v)
	}
	return vm.awaitOperand(genCell, resultProm, v, react)
}

// awaitOperand is the park of the async frame genCell at `await v`: it resumes, through react or a
// new reaction, when PromiseResolve(v) settles.
func (vm *VM) awaitOperand(genCell, resultProm uint32, v value.Value, react uint32) error {
	// PromiseResolve can run JS (a constructor or then getter) and newReaction allocates; either may
	// collect, and until the reaction hangs on the awaited promise only this call may hold the frame
	// (the first await's, makeAsync's) and the promise PromiseResolve made.
	vm.genRoots = append(vm.genRoots, genCell)
	defer func() { vm.genRoots = vm.genRoots[:len(vm.genRoots)-1] }()
	return vm.parkAwait(genCell, resultProm, v, react)
}

// With promise hooks on it is V8's Await as the hooks see it: in the async function's frame, the
// promise wrapping a value that is no promise derives from the async function's, and a throwaway
// promise deriving from the awaited one is the reaction's, which its job's before and after hooks
// are told of and which it resolves (awaitThrowaway).
func (vm *VM) parkAwait(genCell, resultProm uint32, v value.Value, react uint32) error {
	parent, throwaway := value.Undefined, value.Undefined
	if vm.promiseHooksOn {
		vm.pushAsyncFrame(genCell)
		defer vm.PopHostFrame()
		parent = vm.promiseObj(resultProm)
	}
	awaited, err := vm.promiseResolveFrom(v, parent)
	if err != nil {
		return err
	}
	vm.livePromCells = append(vm.livePromCells, awaited)
	defer func() { vm.livePromCells = vm.livePromCells[:len(vm.livePromCells)-1] }()
	if vm.promiseHooksOn {
		if throwaway, _, err = vm.newPromiseFrom(vm.promiseObj(awaited)); err != nil {
			return err
		}
	}
	if react == 0 {
		if react, err = vm.newReaction(value.ReactAsync, awaited, resultProm, genCell, throwaway, value.Undefined); err != nil {
			return err
		}
	} else {
		vm.writeU32(react, value.ReactSourceOff, awaited)
		vm.writeCellValue(react, value.ReactFulfillOff, throwaway)
		vm.writeCellValue(react, value.ReactCtxOff, vm.ContinuationData())
	}
	vm.addReaction(awaited, react)
	return nil
}

// advanceThrowaway is advanceAsync for the job of an await with a throwaway promise, which the job
// resolves once the step has run, as V8's await reaction resolves its promise. The step's next await
// reuses react, so only this call holds the throwaway meanwhile.
func (vm *VM) advanceThrowaway(genCell, resultProm uint32, resumeVal value.Value, asThrow bool, react, throwaway uint32) error {
	vm.livePromCells = append(vm.livePromCells, throwaway)
	defer func() { vm.livePromCells = vm.livePromCells[:len(vm.livePromCells)-1] }()
	if err := vm.advanceAsync(genCell, resultProm, resumeVal, asThrow, react); err != nil {
		return err
	}
	return vm.resolvePromise(throwaway, value.Undefined)
}

// awaitThrowaway is the throwaway promise of the ReactAsync reaction react (parkAwait), 0 for none.
func (vm *VM) awaitThrowaway(react uint32) uint32 {
	return vm.promiseCellOf(vm.readCellValue(react, value.ReactFulfillOff))
}

// ── Promise built-in (constructor + prototype + statics) ────────────────────────

// installPromise sets up Promise: the executor constructor, Promise.prototype.then/catch/finally,
// the resolve/reject capability host functions, and the Promise statics.
func (vm *VM) installPromise() error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.promiseProto = proto.Ref()
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"then":    hostPromiseThen,
		"catch":   hostPromiseCatch,
		"finally": hostPromiseFinally,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(proto.Ref(), map[string]int{"then": 2, "catch": 1, "finally": 1}); err != nil {
		return err
	}
	if err := vm.setToStringTag(proto.Ref(), "Promise"); err != nil {
		return err
	}
	// The resolve/reject capabilities: a host function bound (Function.prototype.bind) over a promise
	// object forms a one-argument resolver — exactly the (resolve, reject) functions an executor gets.
	vm.promiseResolveFn, err = vm.DefineHostFunc(hostResolveCapability)
	if err != nil {
		return err
	}
	vm.promiseRejectFn, err = vm.DefineHostFunc(hostRejectCapability)
	if err != nil {
		return err
	}
	vm.setHostFlag(vm.promiseResolveFn, value.FuncFlagPromiseResolve)
	vm.setHostFlag(vm.promiseRejectFn, value.FuncFlagPromiseReject)
	vm.promiseAggFn, err = vm.DefineHostFunc(hostAggElement)
	if err != nil {
		return err
	}
	vm.promiseAnyFn, err = vm.DefineHostFunc(hostAnyElement)
	if err != nil {
		return err
	}
	vm.capabilityExecutorFn, err = vm.DefineHostFunc(hostCapabilityExecutor)
	if err != nil {
		return err
	}
	vm.notCtorKey, err = vm.internPropKey(notConstructorKey)
	if err != nil {
		return err
	}
	if vm.notCtorBox == 0 {
		if vm.notCtorBox, err = vm.allocBox(value.True); err != nil {
			return err
		}
		vm.mem.Pin(mem.Ref(vm.notCtorBox))
	}
	if vm.undefThisBox == 0 {
		if vm.undefThisBox, err = vm.allocBox(value.Undefined); err != nil {
			return err
		}
		vm.mem.Pin(mem.Ref(vm.undefThisBox))
	}
	if vm.anonName, err = vm.internPropKey(""); err != nil {
		return err
	}
	// %AsyncFromSyncIteratorPrototype%: the adapter `for await (x of syncIterable)` uses to wrap each
	// sync result in a promise (PromiseResolve(value).then → {value, done}).
	afsProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.asyncFromSyncProto = afsProto.Ref()
	if vm.asyncIteratorProto != 0 { // %AsyncFromSyncIteratorPrototype% inherits @@asyncIterator from %AsyncIteratorPrototype%
		vm.writeU32(vm.asyncFromSyncProto, value.ObjProtoOff, vm.asyncIteratorProto)
		vm.shapeDemote(vm.asyncFromSyncProto)
	}
	if err := vm.defineMethods(afsProto, map[string]HostFunc{
		"next":   hostAsyncFromSyncNext,
		"return": hostAsyncFromSyncReturn,
		"throw":  hostAsyncFromSyncThrow,
	}); err != nil {
		return err
	}
	vm.asyncFromSyncUnwrapFn, err = vm.DefineHostFunc(hostAsyncFromSyncUnwrap)
	if err != nil {
		return err
	}
	vm.asyncFromSyncCloseRejectFn, err = vm.DefineHostFunc(hostAsyncFromSyncCloseReject)
	if err != nil {
		return err
	}
	ctor, err := vm.installCtor("Promise", proto, hostPromiseCtor, map[string]HostFunc{
		"resolve":         hostPromiseResolveStatic,
		"reject":          hostPromiseRejectStatic,
		"all":             hostPromiseAll,
		"race":            hostPromiseRace,
		"allSettled":      hostPromiseAllSettled,
		"any":             hostPromiseAny,
		"allKeyed":        hostPromiseAllKeyed,
		"allSettledKeyed": hostPromiseAllSettledKeyed,
		"try":             hostPromiseTry,
		"withResolvers":   hostPromiseWithResolvers,
	})
	if err != nil {
		return err
	}
	if err := vm.setMethodLengths(ctor.Ref(), map[string]int{
		"resolve": 1, "reject": 1, "all": 1, "race": 1, "allSettled": 1, "any": 1, "allKeyed": 1,
		"allSettledKeyed": 1, "try": 1, "withResolvers": 0,
	}); err != nil {
		return err
	}
	if err := vm.installSpecies(ctor, promiseGetSpeciesFn); err != nil { // Promise[@@species] returns the receiver
		return err
	}
	vm.markSelfCreatesThis(ctor) // the executor check precedes OrdinaryCreateFromConstructor (self-this)
	vm.promiseCtor = ctor        // %Promise% — the PromiseResolve constructor-identity guard
	return nil
}

// The promise protector (V8's promise then and species protectors). While a realm's
// %Promise.prototype%.constructor is the data property %Promise%, %Promise%[@@species] its
// intrinsic getter and %Promise.prototype%.then its intrinsic then, then's SpeciesConstructor of a
// plain promise of that realm runs no code and Get(promise, "then") answers then; with no promise
// hook installed either, native code may do then and catch (jitcore.HandPromiseThen,
// HandPromiseCatch), which mem.HdrPromiseProto allows for the running realm. Both objects are
// watched (value.ObjWatched), so every change to them reaches Go, and any write of that constructor
// or then entry (their addresses, probe and thenProbe), any define on either object and any delete
// from one trips the realm's protector for good.
type promiseWatch struct {
	proto, ctor, probe, thenProbe uint32
	thenFn                        value.Value
	tripped                       bool
}

// watchPromise arms the protector of the realm whose Promise installPromise made, once
// removeDisabledFeatures has left %Promise% as the realm keeps it.
func (vm *VM) watchPromise() {
	proto, ctor := vm.promiseProto, vm.promiseCtor.Ref()
	vm.setObjFlag(proto, value.ObjWatched)
	vm.setObjFlag(ctor, value.ObjWatched)
	w := promiseWatch{proto: proto, ctor: ctor}
	if cell, off, _, found := vm.ownEntry(proto, vm.ctorKeyRef()); found {
		w.probe = cell + uint32(off)
	} else {
		w.tripped = true
	}
	if key, err := vm.internPropKey("then"); err != nil {
		w.tripped = true
	} else {
		vm.thenKey = key
		if cell, off, flags, found := vm.ownEntry(proto, key); found && flags&value.PropAccessor == 0 && vm.hostTrait(vm.entryValue(cell, off)) == hostTraitPromiseThen {
			w.thenProbe, w.thenFn = cell+uint32(off), vm.entryValue(cell, off)
		} else {
			w.tripped = true
		}
	}
	vm.watchEntry(w.probe)
	vm.watchEntry(w.thenProbe)
	vm.promiseWatches = append(vm.promiseWatches, w)
	vm.publishPromiseProto()
}

// publishPromiseProto writes mem.HdrPromiseProto for the running realm.
func (vm *VM) publishPromiseProto() {
	p := uint32(0)
	for _, w := range vm.promiseWatches {
		if w.proto == vm.promiseProto && !w.tripped && !vm.promiseHooksOn {
			p = w.proto
		}
	}
	vm.mem.WriteUint32(mem.HdrPromiseProto, p)
}

// notePromiseEntry trips the protector whose constructor entry is at address a (setEntryValue's test),
// the promise one or a species one.
func (vm *VM) notePromiseEntry(a uint32) {
	vm.noteSpeciesEntry(a)
	vm.noteRegExpEntry(a)
	for i := range vm.promiseWatches {
		if w := &vm.promiseWatches[i]; (a == w.probe || a == w.thenProbe) && !w.tripped {
			w.tripped = true
			vm.publishPromiseProto()
			vm.dropRealmPromiseProtos()
		}
	}
}

// notePromiseObject trips the protector watching objRef (a define on it or a delete from it).
func (vm *VM) notePromiseObject(objRef uint32) {
	if vm.readU32(objRef, value.ObjFlagsOff)&value.ObjWatched == 0 {
		return
	}
	vm.noteSpeciesObject(objRef)
	vm.noteRegExpObject(objRef)
	for i := range vm.promiseWatches {
		if w := &vm.promiseWatches[i]; (objRef == w.proto || objRef == w.ctor) && !w.tripped {
			w.tripped = true
			vm.publishPromiseProto()
			vm.dropRealmPromiseProtos()
		}
	}
}

// capabilityFns builds the (resolve, reject) pair for a promise object: each is the shared capability
// host function bound over the promise, so calling resolve(v)/reject(r) settles that promise. They are
// anonymous length-1 non-constructors (the spec's Promise resolve/reject functions).
func (vm *VM) capabilityFns(prom value.Value) (resolve, reject value.Value, err error) {
	// CreateResolvingFunctions: resolve and reject share one [[AlreadyResolved]] record, so the FIRST of
	// them to be called wins and every later call (of either) is a no-op — even while the promise is
	// still pending mid-thenable-adoption (state alone can't capture that).
	alreadyResolved, err := vm.newAlreadyCalled()
	if err != nil {
		return value.Undefined, value.Undefined, err
	}
	resolve, err = vm.newAnonBoundFn(vm.promiseResolveFn, []value.Value{prom, alreadyResolved})
	if err != nil {
		return value.Undefined, value.Undefined, err
	}
	reject, err = vm.newAnonBoundFn(vm.promiseRejectFn, []value.Value{prom, alreadyResolved})
	return resolve, reject, err
}

// promiseCapability is a NewPromiseCapability record: a promise plus its resolve/reject functions.
type promiseCapability struct {
	promise, resolve, reject value.Value
}

// newRejectedPromise returns a fresh promise already rejected with reason — for the spec spots that
// reject the returned promise rather than throwing (e.g. AsyncGeneratorEnqueue on a bad receiver).
func (vm *VM) newRejectedPromise(reason value.Value) (value.Value, error) {
	prom, cell, err := vm.newPromise()
	if err != nil {
		return value.Undefined, err
	}
	vm.rejectPromise(cell, reason)
	return prom, nil
}

// newPromiseCapability implements NewPromiseCapability(C): for the native %Promise% it takes the fast
// path (a fresh promise + bound capability functions); for any other constructor it `new C(executor)`s
// with an executor that captures the resolve/reject pair, then validates both are callable. A
// non-constructor C, or a C that never hands back callable functions, is a TypeError.
func (vm *VM) newPromiseCapability(C value.Value) (*promiseCapability, error) {
	if !vm.isConstructor(C) {
		return nil, vm.notConstructor(C)
	}
	if vm.promiseCtor.IsFunction() && C.Ref() == vm.promiseCtor.Ref() {
		prom, _, err := vm.newPromise()
		if err != nil {
			return nil, err
		}
		resolve, reject, err := vm.capabilityFns(prom)
		if err != nil {
			return nil, err
		}
		return &promiseCapability{prom, resolve, reject}, nil
	}
	state, err := vm.newObject()
	if err != nil {
		return nil, err
	}
	// GetCapabilitiesExecutor: an anonymous length-2 non-constructor (no own `prototype`).
	executor, err := vm.newAnonBoundFnLen(vm.capabilityExecutorFn, []value.Value{state}, 2)
	if err != nil {
		return nil, err
	}
	prom, err := vm.construct(C, []value.Value{executor}, C)
	if err != nil {
		return nil, err
	}
	resolve, _ := vm.getMember(state.Ref(), "resolve")
	reject, _ := vm.getMember(state.Ref(), "reject")
	if !resolve.IsFunction() || !reject.IsFunction() {
		return nil, vm.throwType("Promise resolve or reject function is not callable")
	}
	return &promiseCapability{prom, resolve, reject}, nil
}

// hostCapabilityExecutor is the GetCapabilitiesExecutor closure: bound arg is a state object, the call
// args are (resolve, reject). It stores them on the state, throwing if EITHER slot is already a
// non-undefined value — the spec's guard (steps 4-5: a previous call that set resolve OR reject to a
// function makes a subsequent call throw; calls passing undefined leave the slots undefined and may
// repeat).
func hostCapabilityExecutor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	state := arg(args, 0)
	r, _ := vm.getMember(state.Ref(), "resolve")
	j, _ := vm.getMember(state.Ref(), "reject")
	if r != value.Undefined || j != value.Undefined {
		return value.Undefined, vm.throwType("Promise executor has already been invoked with non-undefined arguments")
	}
	if err := vm.setMember(state.Ref(), "resolve", arg(args, 1)); err != nil {
		return value.Undefined, err
	}
	return value.Undefined, vm.setMember(state.Ref(), "reject", arg(args, 2))
}

// getPromiseResolve implements GetPromiseResolve(C): C.resolve, which must be callable.
func (vm *VM) getPromiseResolve(C value.Value) (value.Value, error) {
	r, err := vm.getMember(C.Ref(), "resolve")
	if err != nil {
		return value.Undefined, err
	}
	if !r.IsFunction() {
		return value.Undefined, vm.throwType("resolve is not a function")
	}
	return r, nil
}

// resolveAndThenVia is the per-element wiring under a constructor C: nextPromise =
// Call(promiseResolve, C, «v»); Invoke(nextPromise, "then", «onF, onR»). Used by every combinator so a
// subclass's own resolve/then participate.
func (vm *VM) resolveAndThenVia(C, promiseResolve, v, onF, onR value.Value) error {
	p, err := vm.call1(promiseResolve, C, v)
	if err != nil {
		return err
	}
	thenKey, err := vm.internPropKey("then")
	if err != nil {
		return err
	}
	then, err := vm.getMemberValue(p, thenKey) // GetV: a primitive's then is its wrapper's
	if err != nil {
		return err
	}
	if !then.IsFunction() {
		return vm.notCallableError(then, errSite{})
	}
	_, err = vm.call2(then, p, onF, onR)
	return err
}

// performCombinator is the shared driver for Promise.all/allSettled/race/any: build the capability over
// C (= this), GetPromiseResolve(C), GetIterator(iterable), run the element loop, and — on any abrupt
// completion after the iterator opens — IteratorClose it; an abrupt is then routed to the capability's
// reject (IfAbruptRejectPromise). NewPromiseCapability / GetPromiseResolve / GetIterator errors before
// the loop reject the capability too, except a non-constructor C, which throws synchronously.
func (vm *VM) performCombinator(method string, C, iterable value.Value, loop func(cap *promiseCapability, promiseResolve, iter, next value.Value) error) (value.Value, error) {
	if !C.IsObjectLike() {
		return value.Undefined, vm.throwType(method + " called on non-object")
	}
	cap, err := vm.newPromiseCapability(C)
	if err != nil {
		return value.Undefined, err // NewPromiseCapability is a `?` — it throws, there is no promise to reject
	}
	abrupt := func() error {
		promiseResolve, e := vm.getPromiseResolve(C)
		if e != nil {
			return e
		}
		iter, next, e := vm.getIteratorRecord(iterable)
		if e != nil {
			return e
		}
		// The loop owns IteratorClose: a resolve/then abrupt closes the (still-open) iterator, while a
		// step abrupt leaves it already done — so close is not driven here.
		return loop(cap, promiseResolve, iter, next)
	}()
	if abrupt != nil {
		if te, ok := abrupt.(*ThrownError); ok {
			vm.call1(cap.reject, value.Undefined, te.Value)
			return cap.promise, nil
		}
		return value.Undefined, abrupt
	}
	return cap.promise, nil
}

// hostPromiseWithResolvers is Promise.withResolvers(): returns { promise, resolve, reject } for a
// fresh capability of the `this` constructor.
func hostPromiseWithResolvers(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.throwType("Promise.withResolvers called on non-object")
	}
	cap, err := vm.newPromiseCapability(this)
	if err != nil {
		return value.Undefined, err
	}
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	for _, kv := range []struct {
		k string
		v value.Value
	}{{"promise", cap.promise}, {"resolve", cap.resolve}, {"reject", cap.reject}} {
		if err := vm.setMember(obj.Ref(), kv.k, kv.v); err != nil {
			return value.Undefined, err
		}
	}
	return obj, nil
}

// hostPromiseTry is Promise.try(callbackfn, ...args): calls callbackfn synchronously; its normal
// return resolves, a thrown value rejects, the new capability's promise.
func hostPromiseTry(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.throwType("Promise.try called on non-object")
	}
	cap, err := vm.newPromiseCapability(this)
	if err != nil {
		return value.Undefined, err
	}
	var callArgs []value.Value
	if len(args) > 1 {
		callArgs = args[1:]
	}
	res, callErr := vm.Call(arg(args, 0), value.Undefined, callArgs)
	if callErr != nil {
		te, ok := callErr.(*ThrownError)
		if !ok {
			return value.Undefined, callErr // a non-JS engine error (OOM/deadline) propagates
		}
		vm.call1(cap.reject, value.Undefined, te.Value)
		return cap.promise, nil
	}
	if _, e := vm.call1(cap.resolve, value.Undefined, res); e != nil {
		return value.Undefined, e
	}
	return cap.promise, nil
}

// hostPromiseCtor is `new Promise(executor)`: it makes `this` a promise, builds its resolve/reject
// capabilities, and runs the executor synchronously with them. An executor that throws rejects the
// promise.
func hostPromiseCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if !vm.hostNewTarget.IsFunction() { // called as a plain function (NewTarget undefined), incl. Promise.call(obj,…)
		return value.Undefined, vm.throwType("Promise constructor cannot be invoked without 'new'")
	}
	executor := arg(args, 0)
	if !executor.IsFunction() {
		// IfAbruptRejectPromise order: the executor callability check (step 2) precedes
		// OrdinaryCreateFromConstructor (step 3), so a throwing newTarget.prototype getter is NOT
		// observed when the executor is not callable — hence this ctor self-creates `this` (below).
		return value.Undefined, vm.throwType("Promise resolver " + vm.NoSideEffectsToString(executor) + " is not a function")
	}
	if err := vm.promiseCtorKernel(); err != nil {
		return value.Undefined, err
	}
	// OrdinaryCreateFromConstructor AFTER the executor check (this ctor is markSelfCreatesThis).
	this, err := vm.ordinaryCreateSized(vm.hostNewTarget, vm.promiseCtor, value.ExoObjBodySize)
	if err != nil {
		return value.Undefined, err
	}
	cell, err := vm.mem.Alloc(value.TagPromise, value.PromBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(uint32(cell), value.PromObjOff, this.Ref())
	vm.setObjInternal(this.Ref(), uint32(cell))
	if vm.promiseHooksOn {
		vm.runPromiseHook(promiseHookInit, this, value.Undefined)
	}
	resolve, reject, err := vm.capabilityFns(this)
	if err != nil {
		return value.Undefined, err
	}
	if _, cerr := vm.call2(executor, value.Undefined, resolve, reject); cerr != nil {
		if te, ok := cerr.(*ThrownError); ok {
			// Spec: a throwing executor calls reject(error) — which the [[AlreadyResolved]] guard
			// makes a no-op if the executor had already resolved/rejected before throwing.
			if _, rerr := vm.call1(reject, value.Undefined, te.Value); rerr != nil {
				return value.Undefined, rerr
			}
			return this, nil
		}
		return value.Undefined, cerr
	}
	return this, nil
}

// hostResolveCapability / hostRejectCapability are the bound capability functions: bound args are
// (promise, alreadyResolved) and the call arg (args[2]) is the value/reason. The shared
// alreadyResolved guard makes the first call of either win; a later one is only reported.
func hostResolveCapability(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	if vm.markCalled(arg(args, 1)) {
		vm.reportAfterResolved(PromiseResolveAfterResolved, arg(args, 0), arg(args, 2))
		return value.Undefined, nil
	}
	if c := vm.promiseCellOf(arg(args, 0)); c != 0 {
		return value.Undefined, vm.resolvePromise(c, arg(args, 2))
	}
	return value.Undefined, nil
}

func hostRejectCapability(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	if vm.markCalled(arg(args, 1)) {
		vm.reportAfterResolved(PromiseRejectAfterResolved, arg(args, 0), arg(args, 2))
		return value.Undefined, nil
	}
	if c := vm.promiseCellOf(arg(args, 0)); c != 0 {
		vm.rejectPromise(c, arg(args, 2))
	}
	return value.Undefined, nil
}

// reportAfterResolved reports a resolving function of promise called after it was resolved.
func (vm *VM) reportAfterResolved(event int, promise, v value.Value) {
	if vm.rejectCallback.IsFunction() && vm.promiseCellOf(promise) != 0 {
		vm.reportReject(event, promise, v)
	}
}

// hostPromiseThen is Promise.prototype.then(onFulfilled, onRejected): it takes C =
// SpeciesConstructor(this, %Promise%), builds a result capability over C, and registers a reaction on
// the receiver that settles it from the handler's result.
func hostPromiseThen(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	promCell := vm.promiseCellOf(this)
	if promCell == 0 {
		return value.Undefined, vm.incompatibleReceiver("Promise.prototype.then", this)
	}
	C, err := vm.speciesConstructor(this, vm.promiseCtor)
	if err != nil {
		return value.Undefined, err
	}
	onF, onR := arg(args, 0), arg(args, 1)
	// Fast path: the result constructor is %Promise%, so the derived promise is a native cell the
	// reaction settles directly (the only path `await` and the combinators hit).
	if vm.promiseCtor.IsFunction() && C.Ref() == vm.promiseCtor.Ref() {
		derived, derivedCell, err := vm.newPromiseFrom(this)
		if err != nil {
			return value.Undefined, err
		}
		react, err := vm.newReaction(value.ReactNormal, promCell, derivedCell, 0, onF, onR)
		if err != nil {
			return value.Undefined, err
		}
		vm.addReaction(promCell, react)
		return derived, nil
	}
	// Species path: NewPromiseCapability(C) gives the result promise (an instance of C). PerformPromiseThen
	// registers ONE reaction on the receiver that carries that capability and settles it (via
	// cap.resolve/cap.reject in runReaction) directly from the handler's result — one microtask tick,
	// exactly the spec, no intermediate promises.
	cap, err := vm.newPromiseCapability(C)
	if err != nil {
		return value.Undefined, err
	}
	react, err := vm.newReaction(value.ReactNormal, promCell, 0, 0, onF, onR)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.setReactionCapability(react, cap); err != nil {
		return value.Undefined, err
	}
	vm.addReaction(promCell, react)
	return cap.promise, nil
}

// hostPromiseCatch is Promise.prototype.catch(onRejected) = Invoke(this, "then", «undefined,
// onRejected»): a generic method dispatch (GetV reads `then` through the receiver's wrapper for a
// primitive `this`, and a nullish `this` is a TypeError), not a direct call into the native then.
func hostPromiseCatch(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	thenRef, err := vm.internPropKey("then")
	if err != nil {
		return value.Undefined, err
	}
	then, err := vm.getMemberValue(this, thenRef)
	if err != nil {
		return value.Undefined, err
	}
	return vm.call2(then, this, value.Undefined, arg(args, 0))
}

// hostPromiseFinally implements Promise.prototype.finally(onFinally): this.then(thenFinally,
// catchFinally) where each wrapper runs onFinally, adopts its result via PromiseResolve(C, …), and
// only then propagates the original value/reason. A non-callable onFinally is passed straight through.
func hostPromiseFinally(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.throwType("Promise.prototype.finally called on non-object")
	}
	if err := vm.promiseFinallyKernel(); err != nil {
		return value.Undefined, err
	}
	C, err := vm.speciesConstructor(this, vm.promiseCtor)
	if err != nil {
		return value.Undefined, err
	}
	onFinally := arg(args, 0)
	thenFn, catchFn := onFinally, onFinally
	if onFinally.IsFunction() {
		if thenFn, err = vm.makeFinallyThunk(onFinally, C, false); err != nil {
			return value.Undefined, err
		}
		if catchFn, err = vm.makeFinallyThunk(onFinally, C, true); err != nil {
			return value.Undefined, err
		}
	}
	then, err := vm.getThen(this)
	if err != nil {
		return value.Undefined, err
	}
	return vm.call2(then, this, thenFn, catchFn)
}

// makeFinallyThunk builds thenFinally/catchFinally (27.2.5.3 steps 6.a / 6.c): an anonymous length-1
// built-in bound over the realm's shared hostFinallyThunk, carrying onFinally, C and isCatch as its
// bound arguments — the reaction waiting on a pending promise is often the only thing that reaches
// onFinally and C, so they must live where the collector can see them (boundhost.go).
func (vm *VM) makeFinallyThunk(onFinally, C value.Value, isCatch bool) (value.Value, error) {
	return vm.newBoundHost(bhFinallyThunk, 1, onFinally, C, value.Bool(isCatch))
}

// hostFinallyThunk is the body of thenFinally / catchFinally: call onFinally, PromiseResolve(C,
// result) (the abstract operation: no resolve property is read), then chain a thunk that re-emits the
// settled value (or re-throws the reason when isCatch). Bound arguments: (onFinally, C, isCatch); the
// reaction's argument follows them.
func hostFinallyThunk(vm *VM, _ value.Value, a []value.Value) (value.Value, error) {
	result, err := vm.Call(arg(a, 0), value.Undefined, nil)
	if err != nil {
		return value.Undefined, err
	}
	return vm.finallyChain(arg(a, 1), arg(a, 2), arg(a, 3), result)
}

// finallyChain is thenFinally / catchFinally past onFinally, which returned result: C and isCatch
// are its bound arguments, captured the settled value.
func (vm *VM) finallyChain(C, isCatch, captured, result value.Value) (value.Value, error) {
	p, err := vm.promiseResolve(C, result)
	if err != nil {
		return value.Undefined, err
	}
	// valueThunk / thrower (steps 6.a.v / 6.c.v): length 0, holding the settled value across the
	// PromiseResolve tick — again the only thing that may reach it.
	inner, err := vm.newBoundHost(bhFinallyValue, 0, captured, isCatch)
	if err != nil {
		return value.Undefined, err
	}
	pthen, err := vm.getThen(p)
	if err != nil {
		return value.Undefined, err
	}
	return vm.call1(pthen, p, inner)
}

// hostFinallyValue is valueThunk (returns the value) / thrower (throws the reason). Bound arguments:
// (value, isCatch).
func hostFinallyValue(vm *VM, _ value.Value, a []value.Value) (value.Value, error) {
	if arg(a, 1) == value.True {
		return value.Undefined, &ThrownError{Value: arg(a, 0)}
	}
	return arg(a, 0), nil
}

// hostPromiseResolveStatic is Promise.resolve(v): C is the `this` constructor (a non-object throws);
// returns ? PromiseResolve(C, v).
func hostPromiseResolveStatic(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.throwType("PromiseResolve called on non-object")
	}
	if err := vm.promiseResolveKernel(); err != nil {
		return value.Undefined, err
	}
	return vm.promiseResolve(this, arg(args, 0))
}

// promiseResolve is PromiseResolve(C, x): return x unchanged when it is already a promise whose own
// .constructor is C; otherwise build a capability over C, resolve it with x, and return its promise.
func (vm *VM) promiseResolve(C, x value.Value) (value.Value, error) {
	if vm.promiseCellOf(x) != 0 {
		if C == vm.promiseCtor && vm.promiseCtorByData(x.Ref()) {
			return x, nil
		}
		ctor, err := vm.getMember(x.Ref(), "constructor") // observable Get
		if err != nil {
			return value.Undefined, err
		}
		if ctor == C {
			return x, nil
		}
	}
	if vm.isPromiseCtor(C) {
		// %Promise%'s capability functions would never be seen: its promise is resolved directly.
		prom, cell, err := vm.newPromise()
		if err != nil {
			return value.Undefined, err
		}
		return prom, vm.resolvePromise(cell, x)
	}
	cap, err := vm.newPromiseCapability(C)
	if err != nil {
		return value.Undefined, err
	}
	if _, err := vm.call1(cap.resolve, value.Undefined, x); err != nil {
		return value.Undefined, err
	}
	return cap.promise, nil
}

// isPromiseCtor reports whether C is the realm's %Promise%.
func (vm *VM) isPromiseCtor(C value.Value) bool {
	return vm.promiseCtor.IsFunction() && C.IsObjectLike() && C.Ref() == vm.promiseCtor.Ref()
}

// hostPromiseRejectStatic is Promise.reject(r): build a capability over the `this` constructor (a
// non-constructor throws), reject it with r, and return its promise.
func hostPromiseRejectStatic(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.throwType("PromiseReject called on non-object")
	}
	if vm.isPromiseCtor(this) {
		prom, cell, err := vm.newPromise()
		if err != nil {
			return value.Undefined, err
		}
		vm.rejectPromise(cell, arg(args, 0))
		return prom, nil
	}
	cap, err := vm.newPromiseCapability(this)
	if err != nil {
		return value.Undefined, err
	}
	if _, err := vm.call1(cap.reject, value.Undefined, arg(args, 0)); err != nil {
		return value.Undefined, err
	}
	return cap.promise, nil
}

// ── Promise combinators ───────────────────────────────────────────────────────────
//
// Each builds a result promise, then wires every element through PromiseResolve(v).then(...). The
// per-element handlers (and their shared counter) live entirely in mem: a state object holds the
// values array, the remaining count, and the result's resolve fn; each handler is a bound function
// carrying (state, index, kind) as bound args. No reaction fires during the synchronous iteration
// (addReaction queues a microtask), so the remaining count is set after the loop. A GetIterator /
// iteration throw rejects the result promise: a combinator never throws synchronously.

// aggregation kinds for the shared element handler.
const (
	aggValue     = 0 // Promise.all: store the fulfilled value directly
	aggFulfilled = 1 // Promise.allSettled fulfill: store {status:"fulfilled", value}
	aggRejected  = 2 // Promise.allSettled reject:  store {status:"rejected", reason}
)

func hostPromiseAll(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.runCombinator(this, arg(args, 0), false)
}

func hostPromiseAllSettled(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.runCombinator(this, arg(args, 0), true)
}

// runCombinator drives Promise.all (settled=false) / Promise.allSettled (settled=true) over the
// constructor C (= this), via NewPromiseCapability(C) and its resolve.
func (vm *VM) runCombinator(C, iterable value.Value, settled bool) (value.Value, error) {
	method := "Promise.all"
	if settled {
		method = "Promise.allSettled"
	}
	return vm.performCombinator(method, C, iterable, func(cap *promiseCapability, promiseResolve, iter, next value.Value) error {
		return vm.aggregateElements(cap, C, promiseResolve, iter, next, settled)
	})
}

// The combinator "remaining elements count" (PerformPromiseAll &c) starts at 1, is bumped per element
// before its `then`, and decremented once the loop exits — so an input that settles synchronously
// mid-loop (a custom thenable calling its handler immediately) finds remaining ≥ 1 and the final
// resolve happens exactly once, after the loop, not mid-iteration.
func (vm *VM) incRemaining(state value.Value) error {
	rem, err := vm.getMember(state.Ref(), "remaining")
	if err != nil {
		return err
	}
	return vm.setMember(state.Ref(), "remaining", value.Number(vm.toNumber(rem)+1))
}

func (vm *VM) decRemaining(state value.Value) (float64, error) {
	rem, err := vm.getMember(state.Ref(), "remaining")
	if err != nil {
		return 0, err
	}
	n := vm.toNumber(rem) - 1
	return n, vm.setMember(state.Ref(), "remaining", value.Number(n))
}

// finishAggResolve resolves an all/allSettled/keyed combinator with its collected values (a keyed
// result object when the state carries recorded keys, else the plain values array).
func (vm *VM) finishAggResolve(state value.Value) error {
	values, err := vm.getMember(state.Ref(), "values")
	if err != nil {
		return err
	}
	result := values
	if keys, kerr := vm.getMember(state.Ref(), "keys"); kerr == nil && keys != value.Undefined {
		if result, err = vm.buildKeyedResult(keys, values); err != nil {
			return err
		}
	}
	resolve, err := vm.getMember(state.Ref(), "resolve")
	if err != nil {
		return err
	}
	_, err = vm.call1(resolve, value.Undefined, result)
	return err
}

func (vm *VM) aggregateElements(cap *promiseCapability, C, promiseResolve, iter, next value.Value, settled bool) error {
	values, err := vm.newArray(0)
	if err != nil {
		return err
	}
	state, err := vm.newObject()
	if err != nil {
		return err
	}
	if err := vm.setMember(state.Ref(), "values", values); err != nil {
		return err
	}
	if err := vm.setMember(state.Ref(), "resolve", cap.resolve); err != nil {
		return err
	}
	if err := vm.setMember(state.Ref(), "remaining", value.Number(1)); err != nil {
		return err
	}
	native := !settled && vm.isPromiseCtor(C) && vm.hostTrait(promiseResolve) == hostTraitPromiseResolve
	idx := 0
	for {
		if err := vm.poll(); err != nil {
			return err
		}
		v, done, serr := vm.iterBindStep(iter, next, false)
		if serr != nil {
			return serr // a step abrupt leaves the iterator done — no IteratorClose
		}
		if done {
			break
		}
		if aerr := vm.listAppend(values, value.Undefined); aerr != nil {
			return aerr
		}
		if native && vm.mem.ReadUint32(mem.HdrPromiseProto) != 0 {
			ok, nerr := vm.aggThenNative(state, idx, v, cap.reject)
			if nerr != nil {
				return nerr
			}
			if ok {
				idx++
				continue
			}
		}
		idxV := value.Number(float64(idx))
		ac, acerr := vm.newAlreadyCalled() // resolve+reject elements of this index share one guard
		if acerr != nil {
			return acerr
		}
		var onF, onR value.Value
		if settled {
			if onF, err = vm.aggHandler(state, idxV, aggFulfilled, ac); err != nil {
				return err
			}
			if onR, err = vm.aggHandler(state, idxV, aggRejected, ac); err != nil {
				return err
			}
		} else {
			if onF, err = vm.aggHandler(state, idxV, aggValue, ac); err != nil {
				return err
			}
			onR = cap.reject
		}
		if err = vm.incRemaining(state); err != nil {
			return err
		}
		if terr := vm.resolveAndThenVia(C, promiseResolve, v, onF, onR); terr != nil {
			vm.iterClose(iter) // resolve/then abrupt: close the still-open iterator (original error wins)
			return terr
		}
		idx++
	}
	n, err := vm.decRemaining(state)
	if err != nil {
		return err
	}
	if n == 0 {
		return vm.finishAggResolve(state)
	}
	return nil
}

// hostPromiseAllKeyed is Promise.allKeyed(promises) (await-dictionary proposal): resolves the enumerable
// own values of the promises OBJECT (string + symbol keys) and fulfils with a null-prototype object that
// maps each key to its resolved value, in own-property-key order. Mirrors Promise.all's machinery
// (NewPromiseCapability / GetPromiseResolve / per-element resolve handlers sharing a remaining count) but
// iterates [[OwnPropertyKeys]] instead of an iterator and builds a keyed object instead of an array.
func hostPromiseAllKeyed(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.throwType("Promise.allKeyed called on non-object")
	}
	return vm.runKeyedCombinator(this, arg(args, 0), false)
}

// hostPromiseAllSettledKeyed is Promise.allSettledKeyed(promises): like allKeyed, but each key maps to a
// settled record {status, value|reason} (so a rejected input never rejects the result).
func hostPromiseAllSettledKeyed(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.throwType("Promise.allSettledKeyed called on non-object")
	}
	return vm.runKeyedCombinator(this, arg(args, 0), true)
}

func (vm *VM) runKeyedCombinator(this, promises value.Value, settled bool) (value.Value, error) {
	cap, err := vm.newPromiseCapability(this)
	if err != nil {
		return value.Undefined, err // NewPromiseCapability throws — no promise to reject
	}
	abrupt := func() error {
		promiseResolve, e := vm.getPromiseResolve(this)
		if e != nil {
			return e
		}
		return vm.aggregateKeyedElements(cap, this, promiseResolve, promises, settled)
	}()
	if abrupt != nil {
		if te, ok := abrupt.(*ThrownError); ok {
			vm.call1(cap.reject, value.Undefined, te.Value)
			return cap.promise, nil
		}
		return value.Undefined, abrupt
	}
	return cap.promise, nil
}

// aggregateKeyedElements is PerformPromiseAllKeyed: walk the input object's own enumerable keys (a fresh
// [[GetOwnProperty]] per key so mid-iteration enumerability changes are observed), resolve each value
// under C, and record (key, value) pairs. The shared remaining count + the keyed result object are built
// by hostAggElement when the last element settles (keys slot present ⇒ keyed completion).
func (vm *VM) aggregateKeyedElements(cap *promiseCapability, C, promiseResolve, promises value.Value, settled bool) error {
	if !promises.IsObjectLike() {
		return vm.throwType("Promise keyed combinator argument is not an object")
	}
	allKeys, err := vm.allOwnKeys(promises.Ref())
	if err != nil {
		return err
	}
	keysArr, err := vm.newArray(0) // recorded keys, parallel to values
	if err != nil {
		return err
	}
	values, err := vm.newArray(0)
	if err != nil {
		return err
	}
	state, err := vm.newObject()
	if err != nil {
		return err
	}
	for k, v := range map[string]value.Value{"values": values, "keys": keysArr, "resolve": cap.resolve} {
		if err := vm.setMember(state.Ref(), k, v); err != nil {
			return err
		}
	}
	if err := vm.setMember(state.Ref(), "remaining", value.Number(1)); err != nil {
		return err
	}
	idx := 0
	for _, key := range allKeys {
		enumerable, exists, derr := vm.keyEnumerable(promises, key)
		if derr != nil {
			return derr
		}
		if !exists || !enumerable {
			continue
		}
		keyRef, kerr := vm.propKeyOf(key)
		if kerr != nil {
			return kerr
		}
		v, gerr := vm.getMemberValue(promises, keyRef)
		if gerr != nil {
			return gerr
		}
		if aerr := vm.listAppend(values, value.Undefined); aerr != nil {
			return aerr
		}
		if aerr := vm.listAppend(keysArr, key); aerr != nil {
			return aerr
		}
		ac, acerr := vm.newAlreadyCalled()
		if acerr != nil {
			return acerr
		}
		idxV := value.Number(float64(idx))
		var onF, onR value.Value
		if settled {
			if onF, err = vm.aggHandler(state, idxV, aggFulfilled, ac); err != nil {
				return err
			}
			if onR, err = vm.aggHandler(state, idxV, aggRejected, ac); err != nil {
				return err
			}
		} else {
			if onF, err = vm.aggHandler(state, idxV, aggValue, ac); err != nil {
				return err
			}
			onR = cap.reject
		}
		if err = vm.incRemaining(state); err != nil {
			return err
		}
		if terr := vm.resolveAndThenVia(C, promiseResolve, v, onF, onR); terr != nil {
			return terr
		}
		idx++
	}
	n, err := vm.decRemaining(state)
	if err != nil {
		return err
	}
	if n == 0 {
		return vm.finishAggResolve(state)
	}
	return nil
}

// buildKeyedResult is CreateKeyedPromiseCombinatorResultObject: a null-prototype object with one own data
// property per recorded (key[i] → value[i]) pair, in recorded order.
func (vm *VM) buildKeyedResult(keys, values value.Value) (value.Value, error) {
	result, err := vm.nullProtoObject()
	if err != nil {
		return value.Undefined, err
	}
	kelems, velems := vm.arrayElements(keys.Ref()), vm.arrayElements(values.Ref())
	n := vm.readU32(kelems, value.ElemLengthOff)
	for i := uint32(0); i < n; i++ {
		keyRef, kerr := vm.propKeyOf(vm.elemAt(kelems, i))
		if kerr != nil {
			return value.Undefined, kerr
		}
		if err := vm.defineOwnProp(result.Ref(), keyRef, vm.elemAt(velems, i),
			value.PropWritable|value.PropEnumerable|value.PropConfigurable); err != nil {
			return value.Undefined, err
		}
	}
	return result, nil
}

// notConstructorKey marks a combinator element function (a bound function) as non-constructable.
const notConstructorKey = "\x00NotConstructor"

// aggHandler builds an all/allSettled resolve/reject element function carrying (state, index, kind,
// alreadyCalled). alreadyCalled is the shared guard box (a resolve and reject element of the same
// index share it, so the pair settles at most once).
func (vm *VM) aggHandler(state, idx value.Value, kind int, alreadyCalled value.Value) (value.Value, error) {
	return vm.newAnonBoundFn(vm.promiseAggFn, []value.Value{state, idx, value.Number(float64(kind)), alreadyCalled})
}

// newAnonBoundFn builds an anonymous, length-1, non-constructor bound function: a bound function (so
// its captured state is GC-traced) with the spec-mandated own length=1 / name="" data properties
// (writable:false, enumerable:false, configurable:true, in that order) and the non-constructor marker.
// Used for the Promise resolve/reject capability functions and the combinator resolve/reject element
// functions, all of which are anonymous length-1 non-constructors.
func (vm *VM) newAnonBoundFn(target value.Value, boundArgs []value.Value) (value.Value, error) {
	return vm.newAnonBoundFnLen(target, boundArgs, 1)
}

// newAnonBoundFnLen is newAnonBoundFn with an explicit length (e.g. 2 for the GetCapabilitiesExecutor).
// The function is new, so its three entries (length, name and the marker, a private entry: its
// internal cell is a 24-byte TagBound, whose FuncFlagsOff would be the next cell's header word) are
// appended in one pass, as the bind kernel writes its two: no cache can hold the function yet, so none
// is told of them.
func (vm *VM) newAnonBoundFnLen(target value.Value, boundArgs []value.Value, length int) (value.Value, error) {
	fn, err := vm.newBoundFunction(target, value.Undefined, boundArgs)
	if err != nil {
		return value.Undefined, err
	}
	empty := value.NewString(vm.anonName)
	if vm.anonName == 0 { // builtins not installed (bare VM)
		if empty, err = vm.AllocString(""); err != nil {
			return value.Undefined, err
		}
	}
	if vm.notCtorKey == 0 { // builtins not installed (bare VM): no non-constructor marker
		if err := vm.setFuncLength(fn.Ref(), float64(length)); err != nil {
			return value.Undefined, err
		}
		return fn, vm.defineOwnProp(fn.Ref(), vm.nameKeyRef(), empty, value.PropConfigurable)
	}
	keys := [...]uint32{vm.lengthKeyRef(), vm.nameKeyRef(), vm.notCtorKey}
	vals := [...]value.Value{value.Number(float64(length)), empty, value.NewBox(vm.notCtorBox)}
	flags := [...]uint32{value.PropConfigurable, value.PropConfigurable, value.PropPrivate | value.PropWritable}
	return fn, vm.appendAll(fn.Ref(), keys[:], vals[:], flags[:])
}

// newAlreadyCalled builds the shared guard record an element function flips on first call: a value
// box holding false, which only the bound functions that share it ever see.
func (vm *VM) newAlreadyCalled() (value.Value, error) {
	box, err := vm.allocBox(value.False)
	if err != nil {
		return value.Undefined, err
	}
	return value.NewBox(box), nil
}

// markCalled reports whether the alreadyCalled guard was already set, flipping it to true. A true
// return means the element function must no-op (it has already settled its slot).
func (vm *VM) markCalled(alreadyCalled value.Value) bool {
	if vm.readBox(alreadyCalled.Ref()) == value.True {
		return true
	}
	vm.writeBox(alreadyCalled.Ref(), value.True)
	return false
}

// hostAggElement is the shared all/allSettled element handler: bound args are (state, index, kind,
// alreadyCalled), the call arg is the settled value. A second call for the same index (the shared
// guard already set) is a no-op; otherwise it records the value, decrements the remaining count, and
// resolves the result promise once every element has settled.
func hostAggElement(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	state := arg(args, 0)
	idx := uint32(vm.toNumber(arg(args, 1)))
	kind := int(vm.toNumber(arg(args, 2)))
	if vm.markCalled(arg(args, 3)) {
		return value.Undefined, nil
	}
	x := arg(args, 4)

	stored := x
	switch kind {
	case aggFulfilled:
		o, err := vm.settledRecord("fulfilled", "value", x)
		if err != nil {
			return value.Undefined, err
		}
		stored = o
	case aggRejected:
		o, err := vm.settledRecord("rejected", "reason", x)
		if err != nil {
			return value.Undefined, err
		}
		stored = o
	}
	return value.Undefined, vm.aggStore(state, idx, stored)
}

// aggStore records v as element idx of the combinator state's values and resolves the result once
// every element has one.
func (vm *VM) aggStore(state value.Value, idx uint32, v value.Value) error {
	values, err := vm.getMember(state.Ref(), "values")
	if err != nil {
		return err
	}
	vm.setElemAt(vm.arrayElements(values.Ref()), idx, v)
	n, err := vm.decRemaining(state)
	if err != nil {
		return err
	}
	if n == 0 {
		return vm.finishAggResolve(state)
	}
	return nil
}

// aggThenNative is a Promise.all element's Invoke(Call(promiseResolve, C, «v»), "then", «resolveElement,
// reject») when none of it runs code and nothing sees the element function or then's derived promise
// (V8 makes neither either): C is %Promise%, promiseResolve its intrinsic resolve and the promise
// protector holds, and v is a plain promise of the running realm whose then is the intrinsic one, or a
// primitive, which Promise.resolve fulfills a new promise with. It reports false, doing nothing, for
// any other v.
func (vm *VM) aggThenNative(state value.Value, idx int, v, reject value.Value) (bool, error) {
	src := vm.promiseCellOf(v)
	switch {
	case src != 0:
		if !vm.promiseCtorByData(v.Ref()) {
			return false, nil
		}
		then, err := vm.getThen(v)
		if err != nil || vm.hostTrait(then) != hostTraitPromiseThen {
			return false, err
		}
	case v.IsObjectLike():
		return false, nil
	}
	if err := vm.incRemaining(state); err != nil {
		return false, err
	}
	if src == 0 {
		_, cell, err := vm.newPromise()
		if err != nil {
			return false, err
		}
		if err := vm.resolvePromise(cell, v); err != nil {
			return false, err
		}
		src = cell
	}
	react, err := vm.newReaction(value.ReactAggElement, src, 0, state.Ref(), value.Number(float64(idx)), reject)
	if err != nil {
		return false, err
	}
	vm.addReaction(src, react)
	return true, nil
}

// runAggElement runs a ReactAggElement reaction to its element settling with result.
func (vm *VM) runAggElement(react uint32, result value.Value, fulfilled bool) error {
	var err error
	if fulfilled {
		idx := uint32(vm.toNumber(vm.readCellValue(react, value.ReactFulfillOff)))
		err = vm.aggStore(value.NewObject(vm.readU32(react, value.ReactGenOff)), idx, result)
	} else {
		_, err = vm.call1(vm.readCellValue(react, value.ReactRejectOff), value.Undefined, result)
	}
	if _, ok := err.(*ThrownError); ok {
		return nil // what then's derived promise would have rejected with, which nothing sees
	}
	return err
}

// settledRecord builds an allSettled element record { status, <key>: v }.
func (vm *VM) settledRecord(status, key string, v value.Value) (value.Value, error) {
	o, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	s, err := vm.AllocString(status)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.setMember(o.Ref(), "status", s); err != nil {
		return value.Undefined, err
	}
	return o, vm.setMember(o.Ref(), key, v)
}

func hostPromiseRace(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.performCombinator("Promise.race", this, arg(args, 0), func(cap *promiseCapability, promiseResolve, iter, next value.Value) error {
		for {
			if err := vm.poll(); err != nil {
				return err
			}
			v, done, serr := vm.iterBindStep(iter, next, false)
			if serr != nil {
				return serr
			}
			if done {
				return nil
			}
			if terr := vm.resolveAndThenVia(this, promiseResolve, v, cap.resolve, cap.reject); terr != nil {
				vm.iterClose(iter)
				return terr
			}
		}
	})
}

// hostPromiseAny is Promise.any: the result fulfils with the first input to fulfil, and rejects with
// an AggregateError of every rejection reason only once ALL inputs have rejected.
func hostPromiseAny(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.performCombinator("Promise.any", this, arg(args, 0), func(cap *promiseCapability, promiseResolve, iter, next value.Value) error {
		return vm.aggregateAny(cap, this, promiseResolve, iter, next)
	})
}

// aggregateAny wires each element of the iterable: a fulfilment resolves the result directly; a
// rejection routes through a per-element handler that records the reason and, once every element has
// rejected, rejects the result with an AggregateError. An empty iterable rejects immediately.
func (vm *VM) aggregateAny(cap *promiseCapability, C, promiseResolve, iter, next value.Value) error {
	errors, err := vm.newArray(0)
	if err != nil {
		return err
	}
	state, err := vm.newObject()
	if err != nil {
		return err
	}
	if err := vm.setMember(state.Ref(), "errors", errors); err != nil {
		return err
	}
	if err := vm.setMember(state.Ref(), "reject", cap.reject); err != nil {
		return err
	}
	if err := vm.setMember(state.Ref(), "remaining", value.Number(1)); err != nil {
		return err
	}
	idx := 0
	for {
		if err := vm.poll(); err != nil {
			return err
		}
		v, done, serr := vm.iterBindStep(iter, next, false)
		if serr != nil {
			return serr
		}
		if done {
			break
		}
		if aerr := vm.listAppend(errors, value.Undefined); aerr != nil {
			return aerr
		}
		ac, acerr := vm.newAlreadyCalled()
		if acerr != nil {
			return acerr
		}
		onR, herr := vm.newAnonBoundFn(vm.promiseAnyFn, []value.Value{state, value.Number(float64(idx)), ac})
		if herr != nil {
			return herr
		}
		if err = vm.incRemaining(state); err != nil {
			return err
		}
		if terr := vm.resolveAndThenVia(C, promiseResolve, v, cap.resolve, onR); terr != nil {
			vm.iterClose(iter)
			return terr
		}
		idx++
	}
	n, err := vm.decRemaining(state)
	if err != nil {
		return err
	}
	if n == 0 { // every input rejected (or empty input): reject with an AggregateError
		return vm.finishAnyReject(state)
	}
	return nil
}

// finishAnyReject rejects a Promise.any combinator with an AggregateError of the collected reasons.
func (vm *VM) finishAnyReject(state value.Value) error {
	errors, err := vm.getMember(state.Ref(), "errors")
	if err != nil {
		return err
	}
	aggErr, aerr := vm.newAggregateError(errors)
	if aerr != nil {
		return aerr
	}
	reject, gerr := vm.getMember(state.Ref(), "reject")
	if gerr != nil {
		return gerr
	}
	_, e := vm.call1(reject, value.Undefined, aggErr)
	return e
}

// hostAnyElement is the Promise.any per-element rejection handler: bound args are (state, index,
// alreadyCalled), the call arg is the rejection reason. A second call for the same index is a no-op;
// otherwise it records the reason and rejects the result with an AggregateError once every input has
// rejected.
func hostAnyElement(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	state := arg(args, 0)
	idx := uint32(vm.toNumber(arg(args, 1)))
	if vm.markCalled(arg(args, 2)) {
		return value.Undefined, nil
	}
	reason := arg(args, 3)
	errors, err := vm.getMember(state.Ref(), "errors")
	if err != nil {
		return value.Undefined, err
	}
	vm.setElemAt(vm.arrayElements(errors.Ref()), idx, reason)
	n, err := vm.decRemaining(state)
	if err != nil {
		return value.Undefined, err
	}
	if n == 0 {
		return value.Undefined, vm.finishAnyReject(state)
	}
	return value.Undefined, nil
}

// performPromiseThen is the internal PerformPromiseThen with a discarded result: register a then
// reaction on promCell over a throwaway native derived promise. Unlike Promise.prototype.then it does
// NOT do SpeciesConstructor — for engine-internal wiring (combinators, async-from-sync unwrap) where
// the result promise is unobservable, so an extra `constructor` lookup would be a spec divergence.
func (vm *VM) performPromiseThen(promCell uint32, onF, onR value.Value) error {
	_, derivedCell, err := vm.newPromiseFrom(vm.promiseObj(promCell))
	if err != nil {
		return err
	}
	// The spec has no derived promise here (resultCapability undefined), so its rejection is no
	// rejection the host may hear of: born handled.
	vm.mem.Cell(mem.Ref(derivedCell)).Aux |= value.PromHandledAux
	react, err := vm.newReaction(value.ReactNormal, promCell, derivedCell, 0, onF, onR)
	if err != nil {
		return err
	}
	vm.addReaction(promCell, react)
	return nil
}

// resolveAndThen does PromiseResolve(%Promise%, v) then PerformPromiseThen(onF, onR) — the per-element
// wiring shared by the combinators and the async-from-sync continuation.
func (vm *VM) resolveAndThen(v, onF, onR value.Value) error {
	p, err := vm.promiseResolve(vm.promiseCtor, v)
	if err != nil {
		return err
	}
	promCell := vm.promiseCellOf(p)
	if promCell == 0 {
		return vm.throwType("PromiseResolve did not return a promise")
	}
	return vm.performPromiseThen(promCell, onF, onR)
}
