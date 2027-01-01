package runtime

import (
	"errors"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	shared "github.com/samyfodil/warp/internal/vm"
)

// Native try/catch/finally: the driver-local catch. A throw that surfaces in a native segment's driver
// whose innermost handler belongs to a frame of the segment is caught there: the frames above the
// handler's are popped, the completion is bound in its frame, and its baseline code continues at the
// handler's instruction, since baseline code holds the bytecode tier's registers at every one (docs/67
// §6). An outer bytecode dispatch never adopts the segment's frames.

// dispatchLoweredContinuation runs the rest of frame's activation on the bytecode tier from pc. The
// handler floor fences the run to this frame's handlers (they sit on top of the handler stack): a throw
// past them propagates as an error to the driver's local catch.
func (vm *VM) dispatchLoweredContinuation(frame mem.Ref, fnRef uint32, pc int) (value.Value, error) {
	fence := vm.handlerSP()
	for fence > 0 && vm.handlerFrameAt(fence-1) == uint32(frame) {
		fence--
	}
	vm.loweredConts++
	vm.flushHost()
	vm.deoptFrames = append(vm.deoptFrames, deoptFrame{
		frame: frame,
		slots: frameSlots(vm.protoRef(fnRef)),
	})
	res, err := vm.dispatch(frame, int(fnRef), pc, fence)
	vm.deoptFrames = vm.deoptFrames[:len(vm.deoptFrames)-1]
	return res, err
}

// deoptFrame is a native frame running bytecode (a baseline handoff's step, or a continuation):
// slots is its bytecode window, which the collector walks uniformly, whatever the parked-exit registry
// says about the frame, and which keeps the call record (a native caller's) out of the walk.
type deoptFrame struct {
	frame mem.Ref
	slots uint32
}

// deoptSlots reports the bytecode window of a native frame running bytecode, if it is one. Linear
// over deoptFrames, a handful of entries deep at worst.
func (vm *VM) deoptSlots(frame mem.Ref) (uint32, bool) {
	vm.flushHost()
	for i := len(vm.deoptFrames) - 1; i >= 0; i-- {
		if vm.deoptFrames[i].frame == frame {
			return vm.deoptFrames[i].slots, true
		}
	}
	return 0, false
}

// retargetThrowingExit renames the parked-exit registry's top entry from dead, a frame the catch has
// just popped, to the handler's frame (frame, running function fnIdx, parked at the call whose resume
// offset is resumeOff: the popped callee's record). The driver pops the throwing exit's entry only
// after the catch, and a frame the continuation pushes at dead's address must not be walked as the
// parked one; the handler frame is also the only way the walk reaches the native frames below it, so
// the entry is renamed, not dropped.
func (vm *VM) retargetThrowingExit(dead, frame mem.Ref, fnIdx, resumeOff int) {
	// A consumer in a template of an inlined body is the callee's frame (walkCallRecord).
	fnIdx, resumeOff = vm.inlineRecord(fnIdx, resumeOff)
	es := vm.nat.ExitStack
	if es == 0 {
		return
	}
	top := vm.readU32(es, shared.ExitTopOff)
	if top == shared.PoisonTop || top < shared.ExitHdrSize+shared.ExitEntrySize {
		return
	}
	base := shared.ExitHdrSize // the top entry: entries carry values, so walk to it
	for next := base; next < int(top); {
		base = next
		next += shared.ExitEntrySize + 16*int(vm.mem.ReadU64(mem.Ref(es), next+8)>>32)
	}
	w0 := vm.mem.ReadU64(mem.Ref(es), base)
	if uint32(w0) != uint32(dead) {
		return
	}
	pc1 := uint64(0)
	if pc := vm.nativePCAt(fnIdx, resumeOff); pc >= 0 {
		pc1 = uint64(pc) + 1 // PushExit's encoding: 0 = unknown
	}
	vm.mem.WriteU64(mem.Ref(es), base, uint64(uint32(frame))|uint64(uint32(fnIdx))<<32)
	vm.mem.WriteU64(mem.Ref(es), base+8, uint64(0xFFFFFFFF))
	vm.mem.WriteU64(mem.Ref(es), base+16, pc1)
	vm.mem.WriteU32(mem.Ref(es), shared.ExitTopOff, uint32(base+shared.ExitEntrySize))
}

// loweredLocalCatch attempts the driver-local catch for a native segment whose handler floor is
// hbase; frame and fnIdx are the running activation. On success it returns the handler's frame, its
// function and the code offset of the handler, where the driver continues. handled=false propagates
// out (out is the error to propagate: the original, or a non-throw error).
//
// topPC is the instruction the throwing exit belongs to, for closing the for-of fast paths the throw
// leaves (closeNativeFastForOf); -1 when unknown.
func (vm *VM) loweredLocalCatch(err error, termFrame, frame mem.Ref, fnIdx int, hbase uint32, topPC int,
	callRecordOf func(mem.Ref, int) (mem.Ref, int, int)) (retFrame mem.Ref, retFn int, resume int, handled bool, out error) {
	var te *ThrownError
	if !errors.As(err, &te) {
		return 0, 0, -1, false, err // engine error (OOM etc.): not catchable
	}
	if vm.handlerSP() <= hbase {
		vm.closeNativeFastForOf(te.Value, termFrame, frame, fnIdx, topPC, 0, -1, callRecordOf)
		return 0, 0, -1, false, err // no handler in this segment
	}
	vm.setHandlerSP(vm.handlerSP() - 1)
	base := int(vm.handlerSP()) * handlerRecSize
	hFrame := vm.readU32(vm.handlerStack(), base+hdlrFrameOff)
	hFunc := vm.readU32(vm.handlerStack(), base+hdlrFuncOff)
	catchPC := vm.readU32(vm.handlerStack(), base+hdlrCatchPCOff)
	reg := vm.readU32(vm.handlerStack(), base+hdlrCatchRegOff)
	vm.closeNativeFastForOf(te.Value, termFrame, frame, fnIdx, topPC, mem.Ref(hFrame), int(catchPC)/bytecode.InstrSize, callRecordOf)
	popped, deadTop, resumeOff := false, frame, 0
	for frame != mem.Ref(hFrame) {
		if frame == termFrame {
			// Defensive: a handler above hbase always names a frame in this segment.
			return 0, 0, -1, false, err
		}
		caller, callerFn, callerOff := callRecordOf(frame, fnIdx)
		vm.mem.PopFrame(frame)
		frame, fnIdx, resumeOff, popped = caller, callerFn, callerOff, true
	}
	if popped {
		vm.retargetThrowingExit(deadTop, frame, fnIdx, resumeOff)
	}
	if reg&handlerFinallyBit != 0 {
		kindReg := uint16(reg &^ handlerFinallyBit)
		vm.setReg(frame, kindReg, value.Number(1))
		vm.setReg(frame, kindReg+1, te.Value)
	} else {
		vm.setReg(frame, uint16(reg), te.Value)
		vm.caughtThrow(te.Value)
	}
	return frame, int(hFunc), int(vm.nativeFn(int(hFunc)).Offsets[catchPC/bytecode.InstrSize]), true, nil
}
