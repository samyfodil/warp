package runtime

import (
	"fmt"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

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

// asyncCallOp is baselineOp for the handoff of instruction ip of frame whose call kernel called an async
// function and handed the call to Go (takeAsyncCall): a body that exited runs on in the driver from
// its exit, as finishDrainedAwait runs a resume's, with the handler stack, the exit's activation, mark
// and scratch words the kernel kept; a park or return machine code did not finish ends there too.
// The result promise is the instruction's result, as makeAsync's is callSuspendable's.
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
	var err error
	if cur := vm.mem.ReadUint64(acct + jitcore.AsyncCallCurrent); cur == 0 {
		vm.mem.PopFrame(acct)
		err = vm.finishDrainedAwait(react, &st, false)
	} else {
		// The handler stack the kernel parked in the generator runs again, the caller's saved.
		gen := vm.readU32(react, value.ReactGenOff)
		st.HStack, st.HSP = uint64(vm.handlerStack()), uint64(vm.handlerSP())|uint64(vm.handlerCap())<<32
		vm.setHandlerStack(vm.readU32(gen, value.GenHandlersOff))
		vm.setHandlerSP(vm.readU32(gen, value.GenHandlerSPOff))
		vm.setHandlerCap(vm.handlerCapOf(vm.handlerStack()))
		vm.writeU32(gen, value.GenHandlersOff, 0)
		vm.mem.WriteUint64(mem.HdrCurrent, cur)
		vm.mem.WriteUint8(mem.HdrHostCall, uint8(vm.mem.ReadUint64(acct+jitcore.AsyncCallHostCall)))
		vm.mem.WriteUint64(mem.HdrScratch0, vm.mem.ReadUint64(acct+jitcore.AsyncCallScratch0))
		vm.mem.WriteUint64(mem.HdrScratch1, vm.mem.ReadUint64(acct+jitcore.AsyncCallScratch1))
		err = vm.finishDrainedAwait(react, &st, true)
	}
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
