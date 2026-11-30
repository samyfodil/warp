package runtime

import (
	"errors"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	shared "github.com/samyfodil/warp/internal/vm"
)

// ZZBaselineStepHook, when non-nil, sees the op of every instruction baseline code hands to the
// bytecode tier. Measurement only: nil in production.
var ZZBaselineStepHook func(op bytecode.Op)

// stepReturned is baselineOp's answer for a return that ended the activation with its value.
const stepReturned = ^uint32(0)

// baselineOp runs instruction ip of flat function idx on the bytecode tier, in the function's
// frame, and returns the instruction the function continues at: a baseline function's handoff
// (visa.SvcBaselineOp). The frame is a bytecode frame between instructions, so the interpreter's
// step of one instruction reads and writes it as its own; the births of closures and functions and
// templates skip the loop. A step that parks a generator or async function (vm.suspendKind set)
// returns the parked value; a return answers stepReturned and the activation's value.
func (vm *VM) baselineOp(frame mem.Ref, idx int, ip uint32) (uint32, value.Value, error) {
	fn := vm.protoRef(uint32(idx))
	op, a, b, c := bytecode.DecodeAt(vm.art.Code, int(fn.Entry)+int(ip)*bytecode.InstrSize)
	if ZZBaselineStepHook != nil {
		ZZBaselineStepHook(op)
	}
	if op == bytecode.OpCall {
		// The commonest handoff, a host callee's above all, ahead of the switch's search.
		fnVal := vm.getReg(frame, b+1)
		var err error
		switch kind, cell := vm.directCallee(fnVal); kind {
		case calleeOther:
			return vm.baselineStep(frame, idx, int(fn.Entry)+int(ip)*bytecode.InstrSize)
		case calleeHost:
			err = vm.stepHostCall(frame, idx, a, b, c, ip, fnVal, cell)
		default:
			err = vm.stepDirect(frame, idx, fn, op, a, b, c, ip)
		}
		if err != nil {
			return 0, value.Undefined, err
		}
		return ip + 1, value.Undefined, nil
	}
	var v value.Value
	var err error
	switch op {
	case bytecode.OpYield, bytecode.OpGenStart:
		// The heap frame parks: the bytecode tier's arm, which records where the resume continues (and
		// for a yield or an await the register the resume value lands in) on the generator.
		if vm.curGen == 0 {
			return vm.baselineStep(frame, idx, int(fn.Entry)+int(ip)*bytecode.InstrSize)
		}
		if op == bytecode.OpGenStart && vm.readU32(vm.curGen, value.GenStateOff) == value.GenRunning {
			return ip + 1, value.Undefined, nil // an async function's start runs on into its body
		}
		vm.writeU32(vm.curGen, value.GenPcOff, uint32(int(fn.Entry)+int(ip+1)*bytecode.InstrSize))
		if op == bytecode.OpGenStart {
			vm.suspendKind = suspendInitial
			return 0, value.Undefined, nil
		}
		vm.writeU32(vm.curGen, value.GenYieldOff, uint32(a))
		vm.suspendKind = suspendYield
		if c == 1 {
			vm.suspendKind = suspendAwait
		}
		return 0, vm.getReg(frame, b), nil
	case bytecode.OpGetProp, bytecode.OpSetProp, bytecode.OpGetIndex, bytecode.OpSetIndex, bytecode.OpStrictEq,
		bytecode.OpStrictNeq, bytecode.OpMethodGuard, bytecode.OpStrCharCodeAt, bytecode.OpBuiltinFold,
		bytecode.OpInstanceof, bytecode.OpIn, bytecode.OpLoadConst, bytecode.OpAdd, bytecode.OpForOfFastGuard,
		bytecode.OpArrayPush, bytecode.OpIsArray, bytecode.OpIsInteger, bytecode.OpIsFinite, bytecode.OpIsNaN,
		bytecode.OpArrayMethodGuard, bytecode.OpIntrinsicIs, bytecode.OpFuncIs, bytecode.OpToPropertyKey,
		bytecode.OpIterNext, bytecode.OpIterStep, bytecode.OpGetIterator, bytecode.OpIterClose, bytecode.OpForOfFastClose,
		bytecode.OpSpread, bytecode.OpAppendSpread, bytecode.OpAppendElem, bytecode.OpEnumKeys, bytecode.OpForInAlive,
		bytecode.OpNewArrayRes, bytecode.OpDefineIndex, bytecode.OpArrayCreate, bytecode.OpSetHome, bytecode.OpConstruct:
		if err := vm.stepDirect(frame, idx, fn, op, a, b, c, ip); err != nil {
			return 0, value.Undefined, err
		}
		return ip + 1, value.Undefined, nil
	case bytecode.OpReturn:
		// Under a handler, or in a generator or async function: a finally that covers the return runs
		// first, in this frame, and its end completes the return.
		ret := vm.getReg(frame, a)
		hFunc, npc, ok := vm.returnThroughFinally(frame, ret)
		if !ok {
			if fn.DerivedCtor && !ret.IsObjectLike() {
				if ret, err = vm.derivedReturn(frame, fn, ret); err != nil {
					return 0, value.Undefined, err
				}
			}
			return stepReturned, ret, nil
		}
		if hFunc == idx {
			return uint32(npc-int(fn.Entry)) / bytecode.InstrSize, value.Undefined, nil
		}
		v, err = vm.dispatchLoweredContinuation(frame, uint32(hFunc), npc)
		return stepReturned, v, err
	case bytecode.OpMakeFunc:
		v, err = vm.newFunction(value.FuncKindJS, vm.fnRef(vm.curMid, uint32(b)))
	case bytecode.OpMakeClosure:
		v, err = vm.makeClosure(vm.fnRef(vm.curMid, uint32(b)), frame, fn, c)
	case bytecode.OpConcatTemplate:
		v, err = vm.concatTemplate(frame, b, c)
	case bytecode.OpGetGlobal, bytecode.OpGetGlobalLex:
		// The read the kernel's cache probe missed, after the recache SvcResolveGlobal makes, so that
		// an accessor's getter reading its own name again (a recursion) already hits.
		if keyRef, ok := vm.propKeyRef(b); ok {
			if op == bytecode.OpGetGlobal {
				vm.maybeCacheGlobal(keyRef, uint32(b))
			} else {
				vm.maybeCacheGlobalLex(keyRef, uint32(b))
			}
		}
		if err := vm.stepDirect(frame, idx, fn, op, a, b, c, ip); err != nil {
			return 0, value.Undefined, err
		}
		return ip + 1, value.Undefined, nil
	case bytecode.OpStrCall:
		// String(x) the kernel did not answer, and the recache of the String binding after it.
		if err := vm.stepDirect(frame, idx, fn, op, a, b, c, ip); err != nil {
			return 0, value.Undefined, err
		}
		if keyRef, ok := vm.propKeyRef(c); ok {
			vm.maybeCacheGlobal(keyRef, uint32(c))
		}
		return ip + 1, value.Undefined, nil
	default:
		return vm.baselineStep(frame, idx, int(fn.Entry)+int(ip)*bytecode.InstrSize)
	}
	if err != nil {
		return 0, value.Undefined, err
	}
	vm.setReg(frame, a, v)
	return ip + 1, value.Undefined, nil
}

// derivedReturn is the return of ret from derived constructor fn's activation frame: when a
// machine-code construct entered it (handConstruct, a caller's record, not Go's sentinel or a move
// onto baseline code), the [[Construct]] result, as derivedResult makes it, and its errors, which
// the frame has no handler to catch (markDerivedEnter); ret itself otherwise, whose construct in Go
// applies derivedResult.
func (vm *VM) derivedReturn(frame mem.Ref, fn *bytecode.FuncProto, ret value.Value) (value.Value, error) {
	fnObj := vm.readFuncObj(frame, fn.NumRegs)
	if !fnObj.IsFunction() {
		return ret, nil
	}
	cell := vm.objInternal(fnObj.Ref())
	if cell == 0 || vm.readU32(cell, value.FuncFlagsOff)&value.FuncFlagDerivedEnter == 0 {
		return ret, nil
	}
	if _, callerFunc, _, _ := vm.readNativeCallRecord(frame, fn.NumRegs); callerFunc == shared.SentinelFunc {
		return ret, nil
	}
	if _, osr := vm.osrRecord(frame); osr {
		return ret, nil
	}
	return vm.derivedResult(ret, vm.readThis(frame, fn.NumRegs))
}

// hostCallOp is baselineOp for a call instruction's handoff whose callee the call kernel found a host
// function it does not finish (hostCallMark): the kernel left the function cell and the operands, so
// the call needs neither the instruction's decode nor the callee's classification.
func (vm *VM) hostCallOp(frame mem.Ref, idx int, ip uint32) (uint32, error) {
	cell, ops := vm.mem.ReadUint32(mem.HdrScratch0), vm.mem.ReadUint64(mem.HdrScratch1)
	a, b, c := uint16(ops), uint16(ops>>16), uint16(ops>>32)
	if ZZBaselineStepHook != nil {
		ZZBaselineStepHook(bytecode.OpCall)
	}
	if err := vm.stepHostCall(frame, idx, a, b, c, ip, vm.getReg(frame, b+1), cell); err != nil {
		return 0, err
	}
	return ip + 1, nil
}

// stepDirect is baselineStep for an instruction whose step is one call of a helper that writes its
// register or throws: the helper runs with what the step sets up around it (the frame active and
// walked as a bytecode frame, the stack top restored past the calls a throw leaves), without a
// dispatch.
func (vm *VM) stepDirect(frame mem.Ref, idx int, fn *bytecode.FuncProto, op bytecode.Op, a, b, c uint16, ip uint32) error {
	defer vm.endStep(vm.beginStep(frame, idx, ip))
	return vm.directOp(frame, idx, fn, op, a, b, c, ip)
}

// directOp is the helper call of stepDirect's instruction, apart so that stepDirect's defer is
// open-coded.
func (vm *VM) directOp(frame mem.Ref, idx int, fn *bytecode.FuncProto, op bytecode.Op, a, b, c uint16, ip uint32) error {
	switch op {
	case bytecode.OpCall:
		fnVal := vm.getReg(frame, b+1)
		if kind, cell := vm.directCallee(fnVal); kind == calleeHost {
			return vm.callHost(frame, a, b, c, cell, fnVal)
		}
		return vm.callSuspendable(frame, a, b, c, fnVal)
	case bytecode.OpConstruct:
		ctor := vm.getReg(frame, b+1)
		if !vm.isConstructor(ctor) {
			return vm.notConstructorError(ctor, vm.siteOf(idx, ip))
		}
		args, top := vm.regArgs(frame, b+2, int(c))
		res, err := vm.construct(ctor, args, ctor)
		vm.boundArgs = vm.boundArgs[:top]
		vm.callIPFrame = 0
		if err != nil {
			return err
		}
		vm.setReg(frame, a, res)
	case bytecode.OpForOfFastGuard:
		vm.setReg(frame, a, value.Bool(vm.forOfArrayFastEligible(vm.getReg(frame, b))))
	case bytecode.OpGetGlobal, bytecode.OpGetGlobalLex:
		keyRef, ok := vm.propKeyRef(b)
		if !ok {
			return badNameIndex(b)
		}
		var v value.Value
		var err error
		switch {
		case op == bytecode.OpGetGlobalLex:
			v, err = vm.readGlobalFromRef(vm.globalLexicalObj, keyRef)
		case c == 1: // typeof-mode read: an unresolvable name is undefined, not a ReferenceError
			v, err = vm.readGlobalForTypeofRef(keyRef)
		default:
			v, err = vm.readGlobalResolvedRef(keyRef)
		}
		if err != nil {
			return err
		}
		vm.setReg(frame, a, v)
	case bytecode.OpStrCall:
		v, err := vm.strCall(vm.getReg(frame, b), c)
		if err != nil {
			return err
		}
		vm.setReg(frame, a, v)
	case bytecode.OpIterNext:
		// c is the cached [[NextMethod]] register (the for-of path caches it at GetIterator). A sync
		// for-of tests the result and reads done and value off it right away (the ITERRESULTCHECK and
		// GETPROP after it) and drops it, so a built-in iterator's step lends it the VM's reused result.
		if nop, _, _, _ := bytecode.DecodeAt(vm.art.Code, int(fn.Entry)+int(ip+1)*bytecode.InstrSize); nop == bytecode.OpIterResultCheck {
			if res, ok := vm.builtinIterNextScratch(vm.getReg(frame, b), vm.getReg(frame, c)); ok {
				vm.setReg(frame, a, res)
				return nil
			}
		}
		res, err := vm.iterNextCached(vm.getReg(frame, b), vm.getReg(frame, c))
		if err != nil {
			return err
		}
		vm.setReg(frame, a, res)
	case bytecode.OpIterStep:
		val, done, err := vm.iterBindStep(vm.getReg(frame, b), vm.getReg(frame, b+1), vm.toBoolean(vm.getReg(frame, c)))
		if err != nil {
			vm.setReg(frame, c, value.Bool(true)) // [[Done]] = true on a step throw, so a wrapping IteratorClose skips the dead iterator
			return err
		}
		vm.setReg(frame, a, val)
		vm.setReg(frame, c, value.Bool(done))
	case bytecode.OpGetIterator:
		get := vm.getIteratorAt
		if c&1 != 0 { // for-await-of: prefer @@asyncIterator, else the sync iterator
			get = vm.getAsyncIteratorAt
		}
		it, err := get(vm.getReg(frame, b), vm.siteOf(idx, ip))
		if err != nil {
			return err
		}
		vm.setReg(frame, a, it)
		if c&2 != 0 { // cache the [[NextMethod]] into a+1
			next, err := vm.iterNextMethod(it)
			if err != nil {
				return err
			}
			vm.setReg(frame, a+1, next)
		}
	case bytecode.OpIterClose:
		// C: bit0 force, bit1 swallow a JS throw from return() (see the bytecode tier's arm).
		if c&1 != 0 || !vm.toBoolean(vm.getReg(frame, b)) {
			if err := vm.iterClose(vm.getReg(frame, a)); err != nil {
				var te *ThrownError
				if c&2 == 0 || !errors.As(err, &te) {
					return err
				}
			}
		}
	case bytecode.OpForOfFastClose:
		return vm.closeElidedForOfIterator(vm.getReg(frame, a), vm.getReg(frame, b).Number(), false)
	case bytecode.OpSpread:
		var excluded []value.Value
		if c != 0 { // R[C-1] is an array of keys to exclude (object rest's excludedNames)
			excluded = vm.arrayToValues(vm.getReg(frame, c-1))
		}
		return vm.opSpread(vm.getReg(frame, a), vm.getReg(frame, b), excluded)
	case bytecode.OpAppendSpread:
		s := vm.siteOf(idx, ip)
		s.spread = true
		return vm.opAppendSpread(vm.getReg(frame, a), vm.getReg(frame, b), s)
	case bytecode.OpAppendElem:
		return vm.opAppendElem(vm.getReg(frame, a), vm.getReg(frame, b))
	case bytecode.OpEnumKeys:
		keys, err := vm.enumKeys(vm.getReg(frame, b))
		if err != nil {
			return err
		}
		vm.setReg(frame, a, keys)
	case bytecode.OpForInAlive:
		alive, err := vm.forInAlive(vm.getReg(frame, b), vm.getReg(frame, c))
		if err != nil {
			return err
		}
		vm.setReg(frame, a, alive)
	case bytecode.OpNewArrayRes:
		arr, err := vm.newArrayReserve(uint32(b))
		if err != nil {
			return err
		}
		vm.setReg(frame, a, arr)
	case bytecode.OpDefineIndex:
		return vm.opDefineIndex(frame, a, b, c)
	case bytecode.OpArrayCreate:
		arr, err := vm.arrayCreate(vm.getReg(frame, b))
		if err != nil {
			return err
		}
		vm.setReg(frame, a, arr)
	case bytecode.OpSetHome:
		// Stamp R[A]'s [[HomeObject]] = R[B] so super.x resolves from R[B].[[Prototype]].
		vm.setHome(vm.getReg(frame, a), vm.getReg(frame, b))
	case bytecode.OpArrayPush:
		v, err := vm.arrayPushFold(vm.getReg(frame, b), vm.getReg(frame, b+1), vm.getReg(frame, b+2))
		if err != nil {
			return err
		}
		vm.setReg(frame, a, v)
	case bytecode.OpIsArray, bytecode.OpIsInteger, bytecode.OpIsFinite, bytecode.OpIsNaN:
		predID := value.PredIsArrayID
		switch op {
		case bytecode.OpIsInteger:
			predID = value.PredIsIntegerID
		case bytecode.OpIsFinite:
			predID = value.PredIsFiniteID
		case bytecode.OpIsNaN:
			predID = value.PredIsNaNID
		}
		v, err := vm.predUnary(vm.getReg(frame, b), vm.getReg(frame, b+1), vm.getReg(frame, b+2), predID)
		if err != nil {
			return err
		}
		vm.setReg(frame, a, v)
	case bytecode.OpArrayMethodGuard:
		vm.setReg(frame, a, value.Bool(vm.arrayMethodPristine(vm.getReg(frame, b), c)))
	case bytecode.OpIntrinsicIs:
		v, ref := vm.getReg(frame, b), vm.pushMethodRefs[c]
		vm.setReg(frame, a, value.Bool(ref != 0 && v.IsFunction() && v.Ref() == ref))
	case bytecode.OpFuncIs:
		vm.setReg(frame, a, value.Bool(vm.funcRuns(vm.getReg(frame, b), vm.fnRef(vm.curMid, uint32(c)))))
	case bytecode.OpToPropertyKey:
		k := vm.getReg(frame, b)
		if k.IsObjectLike() {
			p, err := vm.toPrimitiveErr(k, hintString)
			if err != nil {
				return err
			}
			k = p
		}
		vm.setReg(frame, a, k)
	case bytecode.OpGetProp:
		return vm.opGetProp(frame, a, b, c)
	case bytecode.OpSetProp:
		return vm.opSetProp(frame, a, b, c, fn.Strict)
	case bytecode.OpGetIndex:
		return vm.opGetIndex(frame, a, b, c)
	case bytecode.OpSetIndex:
		return vm.opSetIndex(frame, a, b, c, fn.Strict)
	case bytecode.OpStrictEq:
		vm.setReg(frame, a, value.Bool(vm.strictEquals(vm.getReg(frame, b), vm.getReg(frame, c))))
	case bytecode.OpStrictNeq:
		vm.setReg(frame, a, value.Bool(!vm.strictEquals(vm.getReg(frame, b), vm.getReg(frame, c))))
	case bytecode.OpMethodGuard:
		vm.setReg(frame, a, vm.methodGuardResolve(vm.getReg(frame, b), int(c)))
	case bytecode.OpStrCharCodeAt:
		v, err := vm.strCharCodeAtFold(vm.getReg(frame, b), vm.getReg(frame, b+1), vm.getReg(frame, b+2))
		if err != nil {
			return err
		}
		vm.setReg(frame, a, v)
	case bytecode.OpBuiltinFold:
		args, top := vm.regArgs(frame, b+2, bytecode.BuiltinFoldRowOf(int(c)).Argc)
		v, err := vm.builtinFold(vm.getReg(frame, b), vm.getReg(frame, b+1), args, int(c))
		vm.boundArgs = vm.boundArgs[:top]
		if err != nil {
			return err
		}
		vm.setReg(frame, a, v)
	case bytecode.OpInstanceof:
		res, err := vm.instanceOf(vm.getReg(frame, b), vm.getReg(frame, c))
		if err != nil {
			return err
		}
		vm.setReg(frame, a, value.Bool(res))
	case bytecode.OpIn:
		has, err := vm.inValue(vm.getReg(frame, b), vm.getReg(frame, c))
		if err != nil {
			return err
		}
		vm.setReg(frame, a, value.Bool(has))
	case bytecode.OpLoadConst:
		vm.setReg(frame, a, vm.readConst(b))
	case bytecode.OpAdd:
		bv, cv := vm.getReg(frame, b), vm.getReg(frame, c)
		if bv.IsNumber() && cv.IsNumber() {
			vm.setReg(frame, a, value.Number(bv.Number()+cv.Number()))
			break
		}
		res, err := vm.jsAdd(bv, cv)
		if err != nil {
			return err
		}
		vm.setReg(frame, a, res)
	}
	return nil
}

// baselineStep runs the instruction at code offset at of flat function idx with the interpreter's
// step, in the function's frame, and returns the instruction it continues at, or the parked value
// when the instruction parks the function (yield, await, the entry's park). A throw leaves the step
// for the driver, which delivers it to the frame's handlers as from any exit: the step catches none
// below its own calls.
func (vm *VM) baselineStep(frame mem.Ref, idx int, at int) (uint32, value.Value, error) {
	// The calls a throw leaves are reclaimed with a mark pushed above the frame.
	mark, err := vm.pushFrame(0)
	if err != nil {
		return 0, value.Undefined, err
	}
	defer vm.mem.PopFrame(mark)
	// For the step the frame is a native frame running bytecode, as a deoptimized one is: its call
	// record is a native caller's, and the collector walks its bytecode window.
	vm.flushHost()
	vm.deoptFrames = append(vm.deoptFrames, deoptFrame{frame: frame, slots: vm.nat.Fns[idx].Slots})
	defer func() { vm.deoptFrames = vm.deoptFrames[:len(vm.deoptFrames)-1] }()
	var next int
	parked, err := vm.dispatchSteps(frame, idx, at, vm.handlerSP(), &next)
	if err != nil {
		return 0, value.Undefined, err
	}
	return uint32(next / bytecode.InstrSize), parked, nil
}

// stepState is what beginStep changed and endStep restores.
type stepState struct {
	frame              mem.Ref
	fn                 uint32
	sp                 uint64
	lowered, realmMark int
}

// beginStep sets up a direct step of instruction ip of flat function idx in frame: the frame active
// and walked as a bytecode frame.
func (vm *VM) beginStep(frame mem.Ref, idx int, ip uint32) stepState {
	s := stepState{frame: vm.activeFrame, sp: vm.mem.ReadUint64(mem.HdrStackSP), fn: vm.activeFunc,
		lowered: vm.activeLowered, realmMark: len(vm.realmSaves)}
	vm.flushHost()
	vm.deoptFrames = append(vm.deoptFrames, deoptFrame{frame: frame, slots: vm.nat.Fns[idx].Slots})
	vm.pushStackSeg(vm.activeFrame, vm.activeFunc)
	vm.activeFrame, vm.activeFunc, vm.activeLowered = frame, uint32(idx), vm.loweredDepth
	vm.callIPFrame, vm.callIP = frame, int32(ip)
	return s
}

// endStep ends a direct step, the stack top restored past the calls a throw leaves.
func (vm *VM) endStep(s stepState) {
	vm.activeFrame, vm.activeFunc, vm.activeLowered = s.frame, s.fn, s.lowered
	vm.popStackSeg()
	vm.realmSaveRelease(s.realmMark)
	vm.deoptFrames = vm.deoptFrames[:len(vm.deoptFrames)-1]
	vm.mem.WriteUint64(mem.HdrStackSP, s.sp)
}

// stepHostCall is stepDirect for a call of the host function fnVal, whose function cell is cell:
// beginStep and endStep in line, with no defer, since a panic out of a host function does not come
// back to this VM (the embedding's fault handler marks it dead).
func (vm *VM) stepHostCall(frame mem.Ref, idx int, a, b, c uint16, ip uint32, fnVal value.Value, cell uint32) error {
	prevFrame, prevFn, prevLowered := vm.activeFrame, vm.activeFunc, vm.activeLowered
	sp, realmMark := vm.mem.ReadUint64(mem.HdrStackSP), len(vm.realmSaves)
	vm.flushHost()
	deopts, segs := len(vm.deoptFrames), len(vm.stackSegs)
	// The segment and deopt frame an eager push would have made wait in pendHost (pendingHost).
	vm.pendHost = pendingHost{set: true, deopt: deoptFrame{frame: frame, slots: vm.nat.Fns[idx].Slots},
		seg: stackSeg{frame: prevFrame, fn: prevFn, ipFrame: vm.callIPFrame, ip: vm.callIP, exitTop: vm.exitDepth(),
			dispFrame: vm.dispFrame, dispPC: vm.dispPC}}
	vm.dispFrame = 0
	vm.activeFrame, vm.activeFunc, vm.activeLowered = frame, uint32(idx), vm.loweredDepth
	vm.callIPFrame, vm.callIP = frame, int32(ip)
	err := vm.callHost(frame, a, b, c, cell, fnVal)
	vm.activeFrame, vm.activeFunc, vm.activeLowered = prevFrame, prevFn, prevLowered
	// Anything pushed above segs pushed this call's segment first (flushHost); a nested host call that
	// panicked can leave its own pending entry behind, which popStackSegTo drops.
	if len(vm.stackSegs) > segs {
		vm.popStackSegTo(segs)
	} else {
		s := &vm.pendHost.seg
		vm.pendHost.set = false
		vm.callIPFrame, vm.callIP, vm.dispFrame, vm.dispPC = s.ipFrame, s.ip, s.dispFrame, s.dispPC
	}
	vm.deoptFrames = vm.deoptFrames[:deopts]
	vm.realmSaveRelease(realmMark)
	vm.mem.WriteUint64(mem.HdrStackSP, sp)
	return err
}

// siteOf is the error site of instruction ip of flat function idx (the bytecode tier's siteAt).
func (vm *VM) siteOf(idx int, ip uint32) errSite {
	return errSite{art: vm.art, idx: int(vm.fnRefIdx(uint32(idx))), ip: int(ip)}
}

// The callees a call's direct step makes: a host function, whose call the bytecode tier's arm makes
// with no frame of its own (callHost); a generator or async function, whose call builds its object
// or result promise (callSuspendable); anything else, which the bytecode tier's step calls.
const (
	calleeOther = iota
	calleeHost
	calleeSuspendable
)

// directCallee classifies the callee v, with its function cell for a host one.
func (vm *VM) directCallee(v value.Value) (int, uint32) {
	if !v.IsFunction() {
		return calleeOther, 0
	}
	cell := vm.objInternal(v.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell {
		return calleeOther, 0
	}
	switch vm.readU32(cell, value.FuncKindOff) {
	case value.FuncKindHost:
		return calleeHost, cell
	case value.FuncKindJS:
		if p := vm.protoRef(vm.readU32(cell, value.FuncTargetOff)); (p.IsAsync || p.IsGenerator) && !p.IsClassCtor {
			return calleeSuspendable, 0
		}
	}
	return calleeOther, 0
}

// callSuspendable is the bytecode tier's call of a generator, async generator or async function
// from a frame's registers: the generator object or result promise it makes goes to R[a]. The
// arguments are the operand region in place, as callHost's; the call copies them into its frame
// before any of its code runs.
func (vm *VM) callSuspendable(frame mem.Ref, a, b, c uint16, fnVal value.Value) error {
	args, this := vm.regWindow(frame, b+2, c), vm.getReg(frame, b)
	p := vm.protoRef(vm.readU32(vm.objInternal(fnVal.Ref()), value.FuncTargetOff))
	var res value.Value
	var err error
	switch {
	case p.IsAsync && p.IsGenerator:
		res, err = vm.makeAsyncGen(fnVal, args, this)
	case p.IsAsync:
		res, err = vm.makeAsync(fnVal, args, this)
	default:
		res, err = vm.makeGenerator(fnVal, args, this)
	}
	if err != nil {
		return err
	}
	vm.setReg(frame, a, res)
	return nil
}
