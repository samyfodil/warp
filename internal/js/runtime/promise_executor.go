package runtime

import (
	"errors"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// promiseCtorKernel gives the running realm's %Promise% its constructing kernel (HandPromiseCtor), once,
// on its first construct in Go (so a program that never makes a promise allocates nothing for it), and
// its resolve target the then handResolveFn queues adoptions with: the ctor's data are %Promise.prototype%, the realm's resolve and reject targets, a resolving function whose
// object every machine-code one copies, and the undefined this box they are bound to. A resolving
// function whose object holds anything but its three direct entries (an extension or hash cell a
// copy would share) leaves the kernel unarmed: every construct then hands off.
func (vm *VM) promiseCtorKernel() error {
	if vm.promiseCtorArmed {
		return nil
	}
	vm.promiseCtorArmed = true
	if !vm.promiseCtor.IsFunction() || vm.promiseProto == 0 || vm.undefThisBox == 0 || vm.notCtorKey == 0 {
		return nil
	}
	// The resolve target's data: the realm's then, with which a resolve function called with a plain
	// promise queues the PromiseResolveThenableJob in machine code (handResolveFn).
	then, ok, err := vm.ownHostFunc(vm.promiseProto, "then", hostPromiseThen)
	if err != nil {
		return err
	}
	if ok {
		data, err := vm.arrayFromValues([]value.Value{then})
		if err != nil {
			return err
		}
		vm.writeU32(vm.objInternal(vm.promiseResolveFn.Ref()), value.FuncFastDataOff, data.Ref())
	}
	pattern, err := vm.newAnonBoundFn(vm.promiseResolveFn, []value.Value{value.Undefined, value.Undefined})
	if err != nil {
		return err
	}
	if vm.readU32(pattern.Ref(), value.ObjNextOff) != 0 || vm.readU32(pattern.Ref(), value.ObjCountOff) != value.FuncDirectProps {
		return nil
	}
	return vm.SetHostKernel(vm.promiseCtor, jitcore.HandPromiseCtor, []value.Value{
		value.NewObject(vm.promiseProto), vm.promiseResolveFn, vm.promiseRejectFn, pattern, value.NewBox(vm.undefThisBox),
	})
}

// promiseFinallyKernel gives the running realm's Promise.prototype.finally its kernel
// (HandPromiseFinally), once, on its first call in Go: the data are %Promise.prototype%, %Promise%
// (the C its thunks keep), the realm's finally thunk target, a thunk whose object every machine-code
// one copies, and the undefined this box they are bound to. A finally replaced by then is left
// alone, and so is a thunk whose object holds anything but its three direct entries.
func (vm *VM) promiseFinallyKernel() error {
	if vm.promiseFinallyArmed {
		return nil
	}
	vm.promiseFinallyArmed = true
	if !vm.promiseCtor.IsFunction() || vm.promiseProto == 0 || vm.undefThisBox == 0 || vm.notCtorKey == 0 {
		return nil
	}
	fn, ok, err := vm.ownHostFunc(vm.promiseProto, "finally", hostPromiseFinally)
	if err != nil || !ok {
		return err
	}
	pattern, err := vm.newBoundHost(bhFinallyThunk, 1, value.Undefined, value.Undefined, value.False)
	if err != nil {
		return err
	}
	if vm.readU32(pattern.Ref(), value.ObjNextOff) != 0 || vm.readU32(pattern.Ref(), value.ObjCountOff) != value.FuncDirectProps {
		return nil
	}
	if err := vm.SetHostKernel(fn, jitcore.HandPromiseFinally, []value.Value{
		value.NewObject(vm.promiseProto), vm.promiseCtor, vm.boundHosts[bhFinallyThunk], pattern, value.NewBox(vm.undefThisBox),
	}); err != nil {
		return err
	}
	valuePattern, err := vm.newBoundHost(bhFinallyValue, 0, value.Undefined, value.False)
	if err != nil {
		return err
	}
	if vm.readU32(valuePattern.Ref(), value.ObjNextOff) != 0 || vm.readU32(valuePattern.Ref(), value.ObjCountOff) != value.FuncDirectProps {
		return nil
	}
	vm.finallyDrain, err = vm.arrayFromValues([]value.Value{
		valuePattern, vm.boundHosts[bhFinallyValue], value.NewBox(vm.undefThisBox), vm.promiseCtor, vm.boundHosts[bhFinallyThunk],
	})
	return err
}

// finallyDrainData is the running realm's jitcore.DrainState.FinData: its finally data's elements,
// 0 before finally's first call in Go.
func (vm *VM) finallyDrainData() uint64 {
	if !vm.finallyDrain.IsObjectLike() {
		return 0
	}
	return uint64(vm.objInternal(vm.finallyDrain.Ref()))
}

// finallyAfter is the rest of thenFinally / catchFinally (hostFinallyThunk) past the onFinally call
// machine code made for reaction react (jitcore.DrainState.Finally): res is what onFinally returned.
func (vm *VM) finallyAfter(react uint32, res value.Value) (value.Value, error) {
	src := vm.readU32(react, value.ReactSourceOff)
	h := vm.readCellValue(react, value.ReactFulfillOff)
	if vm.readU32(src, value.PromStateOff) == value.PromiseRejected {
		h = vm.readCellValue(react, value.ReactRejectOff)
	}
	args := vm.readU32(vm.objInternal(h.Ref()), value.BoundArgsOff)
	return vm.finallyChain(vm.elemAt(args, 1), vm.elemAt(args, 2), vm.readCellValue(src, value.PromResultOff), res)
}

// executorCatch is the catch around the executor HandPromiseCtor calls (V8's PromiseConstructor's
// try): a throw e out of the running activation (frame, fnIdx) that reaches an executor's frame (its
// call record's jitcore.ExecutorReturnBit) before a handler of this segment (above hbase) catches
// it pops the frames through the executor's, calls the reject function the call kernel left in the
// construct's slot b+1 with the thrown value, and resumes the construct's frame at its landing (the
// record's offset), which takes the promise from slot b. caught reports that it did; err is what
// the reject threw, thrown from the construct. topPC is the throwing instruction (closeNativeFastForOf).
func (vm *VM) executorCatch(e error, termFrame, frame mem.Ref, fnIdx int, hbase uint32, topPC int) (caller mem.Ref, callerFn, resume int, caught bool, err error) {
	var te *ThrownError
	if !errors.As(e, &te) {
		return 0, 0, 0, false, nil
	}
	hFrame := mem.Ref(0)
	if sp := vm.handlerSP(); sp > hbase {
		hFrame = mem.Ref(vm.handlerFrameAt(sp - 1))
	}
	recordOf := func(f mem.Ref, fi int) (mem.Ref, int, int) {
		c, cfi, off, _ := vm.readNativeCallRecord(f, vm.nat.Fns[fi].NumRegs)
		return c, cfi, off
	}
	f, fi := frame, fnIdx
	for f != hFrame && f != termFrame {
		c, cfi, off := recordOf(f, fi)
		if vm.nativeRecordWord1(f, fi)&jitcore.ExecutorReturnBit == 0 {
			f, fi = c, cfi
			continue
		}
		vm.closeNativeFastForOf(te.Value, termFrame, frame, fnIdx, topPC, f, -1, recordOf)
		for g, gi := frame, fnIdx; ; {
			gc, gci, _ := recordOf(g, gi)
			vm.mem.PopFrame(g)
			if g == f {
				break
			}
			g, gi = gc, gci
		}
		vm.retargetThrowingExit(frame, c, cfi, off)
		vm.useFnModule(cfi)
		fn := vm.protoRef(uint32(cfi))
		_, _, b, _ := bytecode.DecodeAt(vm.art.Code, int(fn.Entry)+vm.nativePCAt(cfi, off)*bytecode.InstrSize)
		_, err := vm.call1(vm.getReg(c, b+1), value.Undefined, te.Value)
		return c, cfi, off, true, err
	}
	return 0, 0, 0, false, nil
}

// nativeRecordWord1 is frame's call record's word1 (writeNativeCallRecord): the resume's offset, dst
// and the call kernel's bits.
func (vm *VM) nativeRecordWord1(frame mem.Ref, fnIdx int) uint64 {
	return vm.mem.ReadUint64(frame + regBase + mem.Ref(vm.nat.Fns[fnIdx].NumRegs)*mem.SlotSize + payloadOff)
}

// kernelExecutor reports whether native frame frame, of flat function fn, is a promise executor
// HandPromiseCtor entered: its caller stands at the new Promise, which shows as a builtin frame of
// its own between them, as V8 shows it, while the executor's call is no [[Construct]].
func (vm *VM) kernelExecutor(frame mem.Ref, fn uint32) bool {
	nf := vm.nativeFn(int(fn))
	if nf == nil || !vm.inStack(frame) || !vm.promiseCtor.IsFunction() {
		return false
	}
	if _, osr := vm.osrRecord(frame); osr {
		return false
	}
	return vm.mem.ReadUint64(frame+regBase+mem.Ref(nf.NumRegs)*mem.SlotSize+payloadOff)&jitcore.ExecutorReturnBit != 0
}
