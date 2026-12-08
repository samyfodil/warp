package runtime

// Async generators (`async function*`) reuse the generator frame (suspendFrame -> TagGenerator) and the promise microtask queue, plus a per-generator FIFO of pending requests kept in PropPrivate slots.
// The body parks at `yield` (OpYield C=0), `await` (C=1) and `yield*` (OpYieldStar); stepFrame reports which.
// Stage-1 bails on a `try` in the body; `yield e` does not implicitly await e (documented divergence).

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Async-generator object private slots: the request FIFO (head/tail of a linked list of request objects).
const (
	agQHeadKey = "\x00AsyncGen.qhead"
	agQTailKey = "\x00AsyncGen.qtail"
	// agYieldReturnKey marks that the outstanding await is AsyncGeneratorUnwrapYieldResumption's, so
	// its fulfilment resumes the body with a RETURN completion instead of the usual `next`.
	agYieldReturnKey = "\x00AsyncGen.yieldreturn"
)

// Request object private slots + kinds (a queued .next/.return/.throw).
const (
	agReqKindKey = "\x00AsyncGenReq.kind"
	agReqValKey  = "\x00AsyncGenReq.value"
	agReqPromKey = "\x00AsyncGenReq.promise"
	agReqNextKey = "\x00AsyncGenReq.next"
	// agReqAwaitedKey marks a return request whose value AsyncGeneratorUnwrapYieldResumption has
	// already awaited, so the body's completion is not awaited a second time.
	agReqAwaitedKey = "\x00AsyncGenReq.awaited"

	reqNext   = 0
	reqReturn = 1
	reqThrow  = 2
)

// slotGet/slotSet access an internal PropPrivate slot, invisible to JS; slotSet creates it on first write.
func (vm *VM) slotGet(obj value.Value, key string) value.Value {
	k, err := vm.internPropKey(key)
	if err != nil {
		return value.Undefined
	}
	if box, ok := vm.privateEntry(obj.Ref(), k); ok {
		return vm.readBox(box)
	}
	return value.Undefined
}

func (vm *VM) slotSet(obj value.Value, key string, v value.Value) error {
	k, err := vm.internPropKey(key)
	if err != nil {
		return err
	}
	if box, ok := vm.privateEntry(obj.Ref(), k); ok {
		vm.writeBox(box, v)
		return nil
	}
	return vm.addPrivate(obj.Ref(), k, v)
}

// makeAsyncGen builds the object for an `async function*` call, parking the body in a heap frame; it runs on the first .next().
func (vm *VM) makeAsyncGen(fnVal value.Value, args []value.Value, this value.Value) (value.Value, error) {
	genCell, err := vm.suspendFrame(fnVal, args, this)
	if err != nil {
		return value.Undefined, err
	}
	// Eager parameter instantiation: a parameter error throws synchronously at the call.
	if eerr := vm.runEntry(genCell); eerr != nil {
		return value.Undefined, eerr
	}
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	// [[Prototype]] = OrdinaryCreateFromConstructor(fn, %AsyncGeneratorPrototype%): fn.prototype when an object, else the intrinsic.
	proto := vm.asyncGenProto
	if p, perr := vm.GetProperty(fnVal, "prototype"); perr == nil && p.IsObjectLike() {
		proto = p.Ref()
	} else {
		// GetPrototypeFromConstructor step 3.a: the named intrinsic is resolved in GetFunctionRealm(fn)'s
		// realm, not the running one (language/expressions/async-generator/eval-body-proto-realm.js).
		rp, rerr := vm.realmIntrinsicProto(fnVal, func(rf realmFields) uint32 { return rf.asyncGenProto })
		if rerr != nil {
			return value.Undefined, rerr
		}
		if rp != 0 {
			proto = rp
		}
	}
	if proto != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, proto)
	}
	vm.setObjInternal(obj.Ref(), genCell)
	if err := vm.slotSet(obj, agQHeadKey, value.Undefined); err != nil {
		return value.Undefined, err
	}
	if err := vm.slotSet(obj, agQTailKey, value.Undefined); err != nil {
		return value.Undefined, err
	}
	return obj, nil
}

// enqueueRequest appends a request and returns its result promise and whether the queue was idle.
func (vm *VM) enqueueRequest(agObj value.Value, kind int, v value.Value) (value.Value, bool, error) {
	prom, _, err := vm.newPromise()
	if err != nil {
		return value.Undefined, false, err
	}
	req, err := vm.newObject()
	if err != nil {
		return value.Undefined, false, err
	}
	for k, val := range map[string]value.Value{
		agReqKindKey: value.Number(float64(kind)),
		agReqValKey:  v,
		agReqPromKey: prom,
		agReqNextKey: value.Undefined,
	} {
		if err := vm.slotSet(req, k, val); err != nil {
			return value.Undefined, false, err
		}
	}
	tail := vm.slotGet(agObj, agQTailKey)
	wasEmpty := !tail.IsObjectLike()
	if wasEmpty {
		if err := vm.slotSet(agObj, agQHeadKey, req); err != nil {
			return value.Undefined, false, err
		}
	} else if err := vm.slotSet(tail, agReqNextKey, req); err != nil {
		return value.Undefined, false, err
	}
	if err := vm.slotSet(agObj, agQTailKey, req); err != nil {
		return value.Undefined, false, err
	}
	return prom, wasEmpty, nil
}

func (vm *VM) dequeueRequest(agObj value.Value) {
	head := vm.slotGet(agObj, agQHeadKey)
	if !head.IsObjectLike() {
		return
	}
	next := vm.slotGet(head, agReqNextKey)
	vm.slotSet(agObj, agQHeadKey, next)
	if !next.IsObjectLike() {
		vm.slotSet(agObj, agQTailKey, value.Undefined)
	}
}

// settleRequest resolves/rejects a request's result promise with an iterator result (or a rejection).
func (vm *VM) settleRequest(req, v value.Value, done, reject bool) error {
	prom := vm.slotGet(req, agReqPromKey)
	cell := vm.promiseCellOf(prom)
	if cell == 0 {
		return nil
	}
	if reject {
		vm.rejectPromise(cell, v)
		return nil
	}
	res, err := vm.iterResult(v, done)
	if err != nil {
		return err
	}
	return vm.resolvePromise(cell, res)
}

// settleReturnAwait implements AsyncGeneratorAwaitReturn: PromiseResolve is observable (a throw rejects the request), then the front request settles {unwrapped, done:true}.
// Yield values are not awaited (documented divergence).
func (vm *VM) settleReturnAwait(agObj, front, v value.Value) error {
	awaited, aerr := vm.promiseResolveValue(v)
	if aerr != nil {
		if te, ok := aerr.(*ThrownError); ok { // PromiseResolve threw → reject the request, then drain
			if serr := vm.settleRequest(front, te.Value, false, true); serr != nil {
				return serr
			}
			vm.dequeueRequest(agObj)
			return vm.driveAsyncGen(agObj)
		}
		return aerr
	}
	react, rerr := vm.newReaction(value.ReactAsyncGenReturn, awaited, agObj.Ref(), 0, value.Undefined, value.Undefined)
	if rerr != nil {
		return rerr
	}
	vm.addReaction(awaited, react)
	return nil
}

// driveAsyncGen processes queued requests until one awaits or the queue empties; once the generator completes, remaining requests drain as done/throw.
func (vm *VM) driveAsyncGen(agObj value.Value) error {
	genCell := vm.objInternal(agObj.Ref())
	for {
		front := vm.slotGet(agObj, agQHeadKey)
		if !front.IsObjectLike() {
			return nil
		}
		kind := int(vm.slotGet(front, agReqKindKey).Number())
		if vm.readU32(genCell, value.GenStateOff) == value.GenCompleted {
			// Drain against a finished generator: .return(v)→await/unwrap v then {v,done}, .next()→{undefined,done}, .throw(e)→reject(e).
			if kind == reqReturn {
				return vm.settleReturnAwait(agObj, front, vm.slotGet(front, agReqValKey))
			}
			var serr error
			switch kind {
			case reqThrow:
				serr = vm.settleRequest(front, vm.slotGet(front, agReqValKey), false, true)
			default:
				serr = vm.settleRequest(front, value.Undefined, true, false)
			}
			if serr != nil {
				return serr
			}
			vm.dequeueRequest(agObj)
			continue
		}
		// A .return(v) at a yield is AsyncGeneratorResume step 9 -> AsyncGeneratorUnwrapYieldResumption (13.c.i): v is awaited inside the generator first, then the body gets a return completion.
		// (suspended-start/completed take settleReturnAwait.)
		if kind == reqReturn && vm.readU32(genCell, value.GenStateOff) == value.GenSuspended {
			return vm.awaitYieldResumption(agObj, front, vm.slotGet(front, agReqValKey))
		}
		// Resume with the request's value: .next delivers it, .return injects a return completion, .throw a throw. stepFrame completes a not-in-try .return/.throw without running.
		mode := resumeNext
		switch kind {
		case reqReturn:
			mode = resumeReturn
		case reqThrow:
			mode = resumeThrow
		}
		return vm.stepActive(agObj, vm.slotGet(front, agReqValKey), mode)
	}
}

// stepActive resumes the front request's frame with resumeVal in the given mode and dispatches the outcome: yield/return settle and dequeue the front request; an await parks until its promise settles.
func (vm *VM) stepActive(agObj value.Value, resumeVal value.Value, mode uint8) error {
	genCell := vm.objInternal(agObj.Ref())
	front := vm.slotGet(agObj, agQHeadKey)
	v, kind, err := vm.stepFrame(genCell, resumeVal, mode)
	if err != nil {
		if te, ok := err.(*ThrownError); ok { // the body threw — reject the active request
			if serr := vm.settleRequest(front, te.Value, false, true); serr != nil {
				return serr
			}
			vm.dequeueRequest(agObj)
			return vm.driveAsyncGen(agObj)
		}
		return err // engine fault
	}
	switch kind {
	case suspendYield:
		// Async yield* yields the VALUE (the compiler already extracted it), unlike sync yield*, which yields the inner result object (genResultObject).
		if err := vm.settleRequest(front, v, false, false); err != nil {
			return err
		}
		vm.dequeueRequest(agObj)
		return vm.driveAsyncGen(agObj)
	case suspendAwait:
		awaited, aerr := vm.promiseResolveValue(v)
		if aerr != nil {
			return aerr
		}
		react, rerr := vm.newReaction(value.ReactAsyncGen, awaited, agObj.Ref(), 0, value.Undefined, value.Undefined)
		if rerr != nil {
			return rerr
		}
		vm.addReaction(awaited, react)
		return nil
	default: // suspendNone — the body returned
		// A .return(value) completion was already awaited by UnwrapYieldResumption, so it settles directly; a normal return is not awaited either. The mark rides the REQUEST, not the step: the body may await again (yield*) before completing.
		if int(vm.slotGet(front, agReqKindKey).Number()) == reqReturn && vm.slotGet(front, agReqAwaitedKey) != value.True {
			return vm.settleReturnAwait(agObj, front, v)
		}
		if err := vm.settleRequest(front, v, true, false); err != nil {
			return err
		}
		vm.dequeueRequest(agObj)
		return vm.driveAsyncGen(agObj)
	}
}

// awaitYieldResumption is AsyncGeneratorUnwrapYieldResumption steps 2-5 for .return(v) at a yield: Await(v), then resume the body with a return completion.
// A throwing Await is thrown into the body at the yield (step 3). Only one await is ever outstanding, so one slot records the pending resumption.
func (vm *VM) awaitYieldResumption(agObj, front, v value.Value) error {
	if err := vm.slotSet(front, agReqAwaitedKey, value.True); err != nil {
		return err
	}
	awaited, aerr := vm.promiseResolveValue(v)
	if aerr != nil {
		if te, ok := aerr.(*ThrownError); ok {
			return vm.stepActive(agObj, te.Value, resumeThrow) // step 3
		}
		return aerr
	}
	if err := vm.slotSet(agObj, agYieldReturnKey, value.True); err != nil {
		return err
	}
	react, rerr := vm.newReaction(value.ReactAsyncGen, awaited, agObj.Ref(), 0, value.Undefined, value.Undefined)
	if rerr != nil {
		return rerr
	}
	vm.addReaction(awaited, react)
	return nil
}

// takeYieldReturn consumes the mark set by awaitYieldResumption.
func (vm *VM) takeYieldReturn(agObj value.Value) bool {
	if vm.slotGet(agObj, agYieldReturnKey) != value.True {
		return false
	}
	vm.slotSet(agObj, agYieldReturnKey, value.False)
	return true
}

// resumeAsyncGen continues an async generator whose `await` just fulfilled (the ReactAsyncGen reaction).
func (vm *VM) resumeAsyncGen(agObj value.Value, fulfilled value.Value) error {
	if vm.takeYieldReturn(agObj) {
		return vm.stepActive(agObj, fulfilled, resumeReturn) // UnwrapYieldResumption step 5
	}
	return vm.stepActive(agObj, fulfilled, resumeNext)
}

// asyncGenAwaitRejected injects the rejection at the await point: a try/catch in the body may handle it, else the generator completes and the active request rejects.
// A rejected yield-resumption Await is the same injection, so the mark is just cleared.
func (vm *VM) asyncGenAwaitRejected(agObj value.Value, reason value.Value) error {
	vm.takeYieldReturn(agObj)
	return vm.stepActive(agObj, reason, resumeThrow)
}

// asyncGenCellOf resolves the async generator's frame cell, or a TypeError if `this` is not one.
func (vm *VM) asyncGenCellOf(this value.Value) (uint32, error) {
	if this.IsObjectLike() {
		if c := vm.objInternal(this.Ref()); c != 0 && vm.mem.Cell(mem.Ref(c)).Tag == value.TagGenerator {
			// Require the [[AsyncGeneratorState]] slot: sync and async generators both wrap TagGenerator, and the async methods must reject a sync one.
			fn := vm.protoRef(vm.readU32(c, value.GenFuncOff))
			if fn.IsGenerator && fn.IsAsync {
				return c, nil
			}
		}
	}
	return 0, vm.throwType("AsyncGenerator.prototype method called on a non-async-generator")
}

// hostAsyncGenNext/Return/Throw are %AsyncGeneratorPrototype%.{next,return,throw}: each enqueues a
// request, kicks the driver if the generator was idle, and returns the request's result promise.
func hostAsyncGenNext(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.asyncGenRequest(this, reqNext, arg(args, 0))
}

func hostAsyncGenReturn(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.asyncGenRequest(this, reqReturn, arg(args, 0))
}

func hostAsyncGenThrow(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.asyncGenRequest(this, reqThrow, arg(args, 0))
}

func (vm *VM) asyncGenRequest(this value.Value, kind int, v value.Value) (value.Value, error) {
	if _, err := vm.asyncGenCellOf(this); err != nil {
		// AsyncGeneratorEnqueue: a bad receiver REJECTS the returned promise, it does not throw.
		if te, ok := err.(*ThrownError); ok {
			return vm.newRejectedPromise(te.Value)
		}
		return value.Undefined, err
	}
	prom, wasEmpty, err := vm.enqueueRequest(this, kind, v)
	if err != nil {
		return value.Undefined, err
	}
	if wasEmpty {
		// The body runs as JS called from JS does, with the generator and the promise rooted (the queue
		// holds the request): the builtin's hold on collection is lifted for it, as stepSync's is.
		mark := vm.holdRoots(this, prom)
		vm.hostLifted++
		derr := vm.driveAsyncGen(this)
		vm.hostLifted--
		vm.releaseRoots(mark)
		if derr != nil {
			return value.Undefined, derr
		}
	}
	return prom, nil
}
