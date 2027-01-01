package runtime

import (
	"fmt"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A generator resumed by machine code (jitcore's handGenResume, docs/89) runs its heap frame as a
// direct callee of the consumer: the record a sentinel naming its generator whose word1 is the frame
// that charges the resume (jitcore.AsyncCall* with jitcore.GenCallFlag), its exits the consumer's
// driver's. Its yields and its return end the resume in machine code (handGenEnd), or hand the end to
// Go at the consumer's instruction (genCallOp). A park or a return Go steps in the body ends it in Go
// (genCallEnd), a throw the body does not catch completes the generator and goes on in the consumer
// (genCatch), and an engine error leaves it (abandonAsync).

// genCall reports whether the async boundary charged by acct is a generator's resume.
func (vm *VM) genCall(acct mem.Ref) bool {
	return vm.mem.ReadUint64(acct+jitcore.AsyncCallSite)&jitcore.GenCallFlag != 0
}

// genCallGen is the generator object of the resume charged by acct, and its state cell.
func (vm *VM) genCallGen(acct mem.Ref) (value.Value, uint32) {
	obj := uint32(vm.mem.ReadUint64(acct + jitcore.AsyncCallReact))
	return value.NewObject(obj), vm.objInternal(obj)
}

// takeGenCall takes the end of a generator's resume that machine code handed to Go through the
// handoff the driver is answering (mem.HostCallGen): it clears the mark and returns the frame that
// charges the resume, or 0 when the handoff carries none.
func (vm *VM) takeGenCall() mem.Ref {
	if vm.mem.ReadUint8(mem.HdrHostCall) != mem.HostCallGen {
		return 0
	}
	vm.mem.WriteUint8(mem.HdrHostCall, 0)
	return mem.Ref(vm.mem.ReadUint32(mem.HdrScratch0))
}

// leaveGenCall ends in Go the resume charged by acct with its generator in state: the body's handler
// stack back in the generator and the consumer's restored, unless handGenEnd did it, the generator
// remembered as popGenRoot remembers it, the body's record a plain sentinel's. The charge frame stays.
func (vm *VM) leaveGenCall(acct mem.Ref, state uint32) uint32 {
	_, gen := vm.genCallGen(acct)
	if vm.readU32(gen, value.GenStateOff) == value.GenRunning {
		vm.leaveGenHandlers(gen, vm.asyncCallerHandlers(acct))
	}
	vm.writeU32(gen, value.GenStateOff, state)
	vm.mem.Barrier(mem.Ref(gen))
	entry := vm.mem.ReadUint64(acct + jitcore.AsyncCallEntry)
	if f := vm.nativeFn(int(entry >> 32)); f != nil {
		vm.mem.WriteUint64(mem.Ref(uint32(entry))+regBase+mem.Ref(f.NumRegs)*mem.SlotSize+payloadOff, 0)
	}
	return gen
}

// genCallEnd ends in Go the resume charged by acct whose body parked at a yield with v, or returned v
// (done): the generator suspended or completed, the frames through the charge frame popped, the step's
// iterator result in the consumer's out slot. It returns where the consumer resumes, as nativeReturn
// does. dead is the frame of the exit Go stepped, whose registry entry is the consumer's from here.
func (vm *VM) genCallEnd(dead, acct mem.Ref, v value.Value, done bool) (mem.Ref, int, int, error) {
	caller := vm.mem.ReadUint64(acct + jitcore.AsyncCallCaller)
	off := int(uint32(vm.mem.ReadUint64(acct + jitcore.AsyncCallSite)))
	cf, cfi := mem.Ref(uint32(caller)), int(uint32(caller>>32))
	state := value.GenSuspended
	if done {
		state = value.GenCompleted
	}
	vm.genCallGoEnds++
	gen := vm.leaveGenCall(acct, state)
	vm.mem.PopFrame(acct)
	vm.retargetThrowingExit(dead, cf, cfi, off)
	vm.adoptFnRealm(cfi)
	res, err := vm.genResultObject(gen, v, done)
	if err != nil {
		cfi, _ = vm.inlineRecord(cfi, off)
		return cf, cfi, 0, err
	}
	vm.mem.WriteSlot(vm.mem.OutSlot(0), res.Pair())
	return cf, cfi, off, nil
}

// genCallOp is baselineOp for the handoff of instruction ip of frame whose generator resume's end
// machine code did not finish (takeGenCall): the end's code and value in the charge frame, a park's
// (suspended) or a return's (completed), give the step's iterator result as the instruction's.
func (vm *VM) genCallOp(frame mem.Ref, idx int, ip uint32, acct mem.Ref) (uint32, error) {
	op, a, _, _ := bytecode.DecodeAt(vm.art.Code, int(vm.protoRef(uint32(idx)).Entry)+int(ip)*bytecode.InstrSize)
	if op != bytecode.OpIterNext && op != bytecode.OpYieldStarResume && !callResultOp(op) {
		return 0, fmt.Errorf("%w: a generator resume handed off by %v", ErrUnknownOpcode, op)
	}
	done := vm.mem.ReadUint64(acct+jitcore.AsyncCallCode) == 0
	v := value.FromPair(vm.mem.ReadSlot(acct + jitcore.AsyncCallResult))
	state := value.GenSuspended
	if done {
		state = value.GenCompleted
	}
	vm.genCallGoEnds++
	gen := vm.leaveGenCall(acct, state)
	vm.mem.PopFrame(acct)
	vm.adoptFnRealm(idx)
	res, err := vm.genResultObject(gen, v, done)
	if err != nil {
		return 0, err
	}
	vm.setReg(frame, a, res)
	if op == bytecode.OpYieldStarResume {
		vm.setReg(frame, a+1, value.Number(0))
	}
	return ip + 1, nil
}

// genCatch is nativeCatch's end of a throw e out of a generator's body resumed by machine code
// (charged by acct, its frame h) that no handler of the body caught: the generator completes, and the
// throw goes on from the consumer's instruction, as a throw out of next() does.
func (vm *VM) genCatch(e error, termFrame, frame mem.Ref, hbase uint32, acct mem.Ref) (mem.Ref, int, int, error) {
	caller := vm.mem.ReadUint64(acct + jitcore.AsyncCallCaller)
	off := int(uint32(vm.mem.ReadUint64(acct + jitcore.AsyncCallSite)))
	cf, cfi := mem.Ref(uint32(caller)), int(uint32(caller>>32))
	vm.leaveGenCall(acct, value.GenCompleted)
	vm.mem.PopFrame(acct)
	vm.retargetThrowingExit(frame, cf, cfi, off)
	vm.adoptFnRealm(cfi)
	cfi, off = vm.inlineRecord(cfi, off)
	return vm.nativeCatch(e, termFrame, cf, cfi, hbase, vm.nativePCAt(cfi, off))
}

// genBodyOp is baselineOp for a handoff of frame, which steps a park or a return of a generator's
// body machine code resumed in Go: the bytecode tier's step parks the frame's own generator, and a
// park answers stepParked.
func (vm *VM) genBodyOp(frame mem.Ref, idx int, ip uint32) (uint32, value.Value, error) {
	acct := vm.asyncCharge(frame, idx)
	if acct == 0 || !vm.genCall(acct) {
		return vm.baselineOp(frame, idx, ip)
	}
	_, gen := vm.genCallGen(acct)
	savedGen, savedKind := vm.curGen, vm.suspendKind
	vm.curGen, vm.suspendKind = gen, suspendNone
	next, v, err := vm.baselineOp(frame, idx, ip)
	kind := vm.suspendKind
	vm.curGen, vm.suspendKind = savedGen, savedKind
	if err == nil && kind != suspendNone {
		next = stepParked
	}
	return next, v, err
}

// endGenCalls completes every generator whose resume machine code made above stack depth sp, which a
// panic unwound, as unwindDrives does a step from Go: left running, an incremental mark's steps would
// skip its frame and no end would remember it.
func (vm *VM) endGenCalls(sp uint64) {
	vm.mem.WalkFrames(func(acct mem.Ref, slots uint32) {
		if uint64(acct) < sp || slots != jitcore.GenCallSlots || !vm.genCall(acct) {
			return
		}
		// A charge frame is the one its body frame's record names.
		entry := vm.mem.ReadUint64(acct + jitcore.AsyncCallEntry)
		f := vm.nativeFn(int(entry >> 32))
		if f == nil {
			return
		}
		record := uint64(uint32(entry)) + uint64(regBase+mem.Ref(f.NumRegs)*mem.SlotSize+payloadOff)
		if record+8 > uint64(len(vm.mem.Bytes())) || vm.mem.ReadUint64(mem.Ref(record)) != uint64(acct) {
			return
		}
		_, gen := vm.genCallGen(acct)
		vm.writeU32(gen, value.GenStateOff, value.GenCompleted)
		vm.writeU32(gen, value.GenHandlersOff, 0)
		vm.mem.Barrier(mem.Ref(gen))
	})
}

// markGenCharge marks what the resume charged by acct holds while its body runs: the generator, its
// frame walked as a driven one is (genRoots), and the consumer's handler stack.
func (vm *VM) markGenCharge(acct mem.Ref) {
	obj, gen := vm.genCallGen(acct)
	vm.markObjRef(obj.Ref())
	vm.tracer.Mark(mem.Ref(gen))
	vm.markGeneratorFrame(gen)
	vm.tracer.Mark(mem.Ref(uint32(vm.mem.ReadUint64(acct + jitcore.AsyncCallHStack))))
	vm.tracer.Mark(mem.Ref(uint32(vm.mem.ReadUint64(acct + jitcore.GenCallOut))))
}

// noteGenStartNative records on genCell, a generator parked at its start, the code offset its first
// resume enters its function's machine code at, as a yield's template records its park's, so that
// machine code resumes it (handGenResume) from the first step.
func (vm *VM) noteGenStartNative(genCell uint32) {
	if vm.readU32(genCell, value.GenStateOff) != value.GenStart {
		return
	}
	target := vm.readU32(genCell, value.GenFuncOff)
	f := vm.nativeFn(int(target))
	if f == nil {
		return
	}
	at := (vm.readU32(genCell, value.GenPcOff) - vm.protoRef(target).Entry) / bytecode.InstrSize
	if int(at) < len(f.Offsets) {
		vm.writeU32(genCell, value.GenNativeOff, uint32(f.Offsets[at]))
	}
}

// armGenNext gives the realm's %GeneratorPrototype%.next its builtin kernel (jitcore.HandGenNext),
// which resumes the generator in machine code.
func (vm *VM) armGenNext() {
	if g := vm.generatorMethods[resumeNext]; g != 0 {
		vm.setNativeKernel(value.NewFunction(g), jitcore.HandGenNext)
	}
}

// lendIterScratch readies the VM's scratch iterator result for the step of a generator ITERNEXT's
// kernel resumes in machine code (handGenResume), which writes the step's value into it: made, and
// remembered when old.
func (vm *VM) lendIterScratch() {
	if vm.iterScratch == 0 {
		if _, err := vm.scratchIterResult(value.Undefined); err != nil {
			return
		}
	}
	vm.mem.Barrier(mem.Ref(vm.iterScratch))
}

// genCallDriven reports whether genCell is a sync generator running with no Go driving it (genRoots):
// a resume machine code made.
func (vm *VM) genCallDriven(genCell uint32) bool {
	if vm.readU32(genCell, value.GenStateOff) != value.GenRunning {
		return false
	}
	fn := vm.protoRef(vm.readU32(genCell, value.GenFuncOff))
	return fn.IsGenerator && !fn.IsAsync
}
