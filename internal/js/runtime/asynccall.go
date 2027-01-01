package runtime

import (
	"errors"
	"fmt"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	shared "github.com/samyfodil/warp/internal/vm"
)

// An async function's call machine code made (jitcore's handAsyncCall) runs its body's first segment
// as a direct callee: the body's heap frame's record is a sentinel naming its generator whose word1
// is the charge frame (jitcore.AsyncCall*), and the body's exits are the caller's driver's to serve.
// Its return and its awaits end the call in machine code (handAsyncEnd), or hand the end to Go
// (asyncCallOp). A throw the body's segment does not catch ends it in Go (asyncEnd), and an engine
// error leaves it (abandonAsync).

// takeAsyncCall takes the call of an async function that machine code began and handed to Go through
// the handoff the driver is answering (mem.HostCallAsync): it clears the mark, roots the call's
// reaction, which names its generator and result promise, and returns the frame that charges the call
// (jitcore.AsyncCall*), or 0 when the handoff carries no such call.
func (vm *VM) takeAsyncCall() mem.Ref {
	if vm.mem.ReadUint8(mem.HdrHostCall) != mem.HostCallAsync {
		return 0
	}
	vm.mem.WriteUint8(mem.HdrHostCall, 0)
	acct := mem.Ref(vm.mem.ReadUint32(mem.HdrScratch0))
	vm.liveReacts = append(vm.liveReacts, uint32(vm.mem.ReadUint64(acct+jitcore.AsyncCallReact)))
	return acct
}

// asyncCallOp is baselineOp for the handoff of instruction ip of frame whose async callee's end machine
// code did not finish (takeAsyncCall): the end's value, a return's or an await's operand, settles or
// parks the call in Go, and the result promise is the instruction's result, as makeAsync's is
// callSuspendable's. A body that ran on a stack Go made is parked here, which the end kernel leaves to
// Go.
func (vm *VM) asyncCallOp(frame mem.Ref, idx int, ip uint32, acct mem.Ref) (uint32, error) {
	react := vm.liveReacts[len(vm.liveReacts)-1]
	defer func() { vm.liveReacts = vm.liveReacts[:len(vm.liveReacts)-1] }()
	op, a, _, _ := bytecode.DecodeAt(vm.art.Code, int(vm.protoRef(uint32(idx)).Entry)+int(ip)*bytecode.InstrSize)
	if !callResultOp(op) {
		return 0, fmt.Errorf("%w: an async call handed off by %v", ErrUnknownOpcode, op)
	}
	st := jitcore.DrainState{
		React:  uint64(react),
		Entry:  vm.mem.ReadUint64(acct + jitcore.AsyncCallEntry),
		Code:   vm.mem.ReadUint64(acct + jitcore.AsyncCallCode),
		Acct:   uint64(acct),
		Result: vm.mem.ReadSlot(acct + jitcore.AsyncCallResult),
	}
	if gen := vm.readU32(react, value.ReactGenOff); vm.readU32(gen, value.GenStateOff) == value.GenRunning {
		vm.leaveGenHandlers(gen, vm.asyncCallerHandlers(acct))
		state := uint32(value.GenSuspended)
		if st.Code == 0 {
			state = value.GenCompleted
		}
		vm.writeU32(gen, value.GenStateOff, state)
	}
	vm.mem.PopFrame(acct)
	err := vm.finishDrainedAwait(react, &st, false)
	vm.adoptFnRealm(idx)
	if err != nil {
		return 0, err
	}
	vm.setReg(frame, a, value.NewObject(vm.readU32(vm.readU32(react, value.ReactDerivedOff), value.PromObjOff)))
	return ip + 1, nil
}

// callResultOp reports whether op is an instruction whose template calls its function through the call
// kernel with the call's result as its own (codegen's callFn).
func callResultOp(op bytecode.Op) bool {
	switch op {
	case bytecode.OpCall, bytecode.OpStrCharCodeAt, bytecode.OpArrayPush, bytecode.OpIsArray, bytecode.OpIsInteger, bytecode.OpBuiltinFold:
		return true
	}
	return false
}

// asyncCharge is the charge frame of the async call whose body runs in frame (flat function fnIdx),
// when machine code made the call and its first segment runs; 0 for any other activation.
func (vm *VM) asyncCharge(frame mem.Ref, fnIdx int) mem.Ref {
	f := vm.nativeFn(fnIdx)
	if f == nil {
		return 0
	}
	base := frame + regBase + mem.Ref(f.NumRegs)*mem.SlotSize
	c, _ := shared.AsyncBoundary(vm.mem.ReadUint64(base), vm.mem.ReadUint64(base+payloadOff))
	return mem.Ref(c)
}

// asyncBoundaryOf is the innermost async call machine code made between the running activation (frame,
// flat function fnIdx) and termFrame: its body's frame, function and charge frame, or a zero charge
// frame for none.
func (vm *VM) asyncBoundaryOf(termFrame, frame mem.Ref, fnIdx int) (mem.Ref, int, mem.Ref) {
	for frame != termFrame {
		f := vm.nativeFn(fnIdx)
		if f == nil {
			break
		}
		base := frame + regBase + mem.Ref(f.NumRegs)*mem.SlotSize
		w0 := vm.mem.ReadUint64(base)
		if c, ok := shared.AsyncBoundary(w0, vm.mem.ReadUint64(base+payloadOff)); ok {
			return frame, fnIdx, mem.Ref(c)
		}
		if w0 == 0 || uint32(w0>>32) == shared.SentinelFunc {
			break
		}
		frame, fnIdx, _ = vm.walkCallRecord(frame, f.NumRegs)
	}
	return 0, 0, 0
}

// asyncCallerHandlers is the caller's handler stack the async call charged by acct kept.
func (vm *VM) asyncCallerHandlers(acct mem.Ref) handlerState {
	hsp := vm.mem.ReadUint64(acct + jitcore.AsyncCallHSP)
	return handlerState{stack: uint32(vm.mem.ReadUint64(acct + jitcore.AsyncCallHStack)), sp: uint32(hsp), cap: uint32(hsp >> 32)}
}

// asyncFloor is the handler stack's depth below which the async body charged by acct's segment
// catches nothing: none of the stack of its own, or the caller's depth on the caller's.
func (vm *VM) asyncFloor(acct mem.Ref) uint32 {
	if vm.mem.ReadUint64(acct+jitcore.AsyncCallHStack)&jitcore.AsyncCallSwapped != 0 {
		return 0
	}
	return uint32(vm.mem.ReadUint64(acct + jitcore.AsyncCallHSP))
}

// leaveAsyncCall ends the first segment of the async body in frame h (flat function hi), charged by
// acct, in Go: its generator completed, the caller's handler stack back, its record a plain
// sentinel's. The charge frame stays.
func (vm *VM) leaveAsyncCall(h mem.Ref, hi int, acct mem.Ref) {
	gen := vm.readU32(uint32(vm.mem.ReadUint64(acct+jitcore.AsyncCallReact)), value.ReactGenOff)
	vm.writeU32(gen, value.GenStateOff, value.GenCompleted)
	vm.writeU32(gen, value.GenHandlersOff, 0)
	vm.writeU32(gen, value.GenHandlerSPOff, 0)
	if saved := vm.asyncCallerHandlers(acct); vm.mem.ReadUint64(acct+jitcore.AsyncCallHStack)&jitcore.AsyncCallSwapped != 0 {
		vm.mem.Unpin(mem.Ref(vm.handlerStack()))
		vm.setHandlerStack(saved.stack)
		vm.setHandlerSP(saved.sp)
		vm.setHandlerCap(saved.cap)
	} else {
		vm.setHandlerSP(saved.sp)
	}
	vm.mem.WriteUint64(h+regBase+mem.Ref(vm.nat.Fns[hi].NumRegs)*mem.SlotSize+payloadOff, 0)
}

// asyncEnd ends in Go the async call machine code made whose body (frame h, flat function hi, charged
// by acct) threw v past every handler of its segment (thrown), or returned v: the call's promise
// rejected or resolved, the frames through the charge frame popped, the promise in the caller's out
// slot. It returns where the caller resumes, as nativeReturn does. dead is the frame of the throwing
// exit, whose registry entry is the caller's from here (retargetThrowingExit).
func (vm *VM) asyncEnd(dead, h mem.Ref, hi int, acct mem.Ref, v value.Value, thrown bool) (mem.Ref, int, int, error) {
	if vm.genCall(acct) {
		return vm.genCallEnd(dead, acct, v, true)
	}
	react := uint32(vm.mem.ReadUint64(acct + jitcore.AsyncCallReact))
	caller := vm.mem.ReadUint64(acct + jitcore.AsyncCallCaller)
	off := int(uint32(vm.mem.ReadUint64(acct + jitcore.AsyncCallSite)))
	cf, cfi := mem.Ref(uint32(caller)), int(uint32(caller>>32))
	vm.leaveAsyncCall(h, hi, acct)
	vm.mem.PopFrame(acct)
	vm.retargetThrowingExit(dead, cf, cfi, off)
	vm.adoptFnRealm(cfi)
	prom := vm.readU32(react, value.ReactDerivedOff)
	if err := vm.settleLive(react, prom, v, thrown); err != nil {
		cfi, _ = vm.inlineRecord(cfi, off)
		return cf, cfi, 0, err
	}
	vm.mem.WriteSlot(vm.mem.OutSlot(0), vm.promiseObj(prom).Pair())
	return cf, cfi, off, nil
}

// asyncCatch is nativeCatch's end of a throw e out of the running activation (frame, flat function
// fnIdx) that no handler of its segment caught, when an async call machine code made lies between it
// and termFrame (h, hi and acct, asyncBoundaryOf): the call's promise is rejected and its caller
// resumes. Any other error leaves every such call to termFrame (abandonAsync).
func (vm *VM) asyncCatch(e error, termFrame, frame mem.Ref, fnIdx int, h mem.Ref, hi int, acct mem.Ref) (mem.Ref, int, int, error) {
	var te *ThrownError
	if acct == 0 || !errors.As(e, &te) {
		vm.abandonAsync(termFrame, frame, fnIdx)
		return frame, fnIdx, 0, e
	}
	cf, cfi, off, err := vm.asyncEnd(frame, h, hi, acct, te.Value, true)
	if err != nil {
		vm.abandonAsync(termFrame, cf, cfi)
	}
	return cf, cfi, off, err
}

// abandonAsync leaves every async call machine code made between the running activation (frame, flat
// function fnIdx) and termFrame, as an engine error unwinds past them: each generator completed, each
// caller's handler stack back. Nothing is settled, and the frames are the unwinding's to pop.
func (vm *VM) abandonAsync(termFrame, frame mem.Ref, fnIdx int) {
	for {
		h, hi, acct := vm.asyncBoundaryOf(termFrame, frame, fnIdx)
		if acct == 0 {
			return
		}
		caller := vm.mem.ReadUint64(acct + jitcore.AsyncCallCaller)
		site := int(uint32(vm.mem.ReadUint64(acct + jitcore.AsyncCallSite)))
		if vm.genCall(acct) {
			vm.leaveGenCall(acct, value.GenCompleted)
		} else {
			vm.leaveAsyncCall(h, hi, acct)
		}
		frame = mem.Ref(uint32(caller))
		fnIdx, _ = vm.inlineRecord(int(uint32(caller>>32)), site)
	}
}

// markAsyncCharge marks what the async call charged by acct holds while its body's first segment
// runs: its reaction (the generator, whose frame the parked walk maps, and the result promise) and,
// for a body on a stack of its own, the caller's handler stack.
func (vm *VM) markAsyncCharge(acct mem.Ref) {
	if vm.genCall(acct) {
		vm.markGenCharge(acct)
		return
	}
	vm.markReaction(uint32(vm.mem.ReadUint64(acct + jitcore.AsyncCallReact)))
	if hs := vm.mem.ReadUint64(acct + jitcore.AsyncCallHStack); hs&jitcore.AsyncCallSwapped != 0 {
		vm.tracer.Mark(mem.Ref(uint32(hs)))
	}
}

// settleLive settles prom, the promise of the await react resumed, with react rooted meanwhile. The
// root is popped deferred: a promise hook that panics may be recovered further up.
func (vm *VM) settleLive(react, prom uint32, v value.Value, thrown bool) error {
	vm.liveReacts = append(vm.liveReacts, react)
	defer func() { vm.liveReacts = vm.liveReacts[:len(vm.liveReacts)-1] }()
	if thrown {
		vm.rejectPromise(prom, v)
		return nil
	}
	return vm.resolvePromise(prom, v)
}
