package runtime

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A kernel's continuation frame (docs/94) is where machine code keeps a builtin call whose kernel
// asked for a JavaScript call (coreout.OutCallJS) while the callee runs: a frame of the function
// installKernelCont makes, whose code is jitcore's, not its own. Its window is the call's layout
// (coreout.CallJS*): slot 0 holds the builtin's function cell, the pending run's word above it
// (mem.HdrCorePending) and the arguments' count from bit 48, slot CallJSOps the builtin call's
// operands. Its record names the builtin's caller and the call site's resume, and its this and
// function slots are the builtin call's. A trace shows the frame as the builtin's.

// isKernelCont reports whether flat function fn is the one a kernel's continuation frame is a frame
// of.
func (vm *VM) isKernelCont(fn uint32) bool { return vm.kernelCont != 0 && fn+1 == vm.kernelCont }

// kernelContParts is continuation frame frame's builtin call: its function and this, and the
// arguments of the JavaScript call the frame waits on.
func (vm *VM) kernelContParts(frame mem.Ref) (fn, this value.Value, args []value.Value) {
	f := vm.nativeFn(int(vm.kernelCont - 1))
	slot := func(i int) value.Value {
		return value.FromPair(vm.mem.ReadSlot(frame + mem.FrameHeaderSize + mem.Ref(i)*mem.SlotSize))
	}
	n := int(slot(0).Payload >> 48)
	return slot(int(f.NumRegs) + 2), slot(int(f.NumRegs) + 1), vm.windowSliceAt(frame, coreout.CallJSArgs, n)
}

// kernelContTrace is the trace frame of continuation frame frame: the builtin's.
func (vm *VM) kernelContTrace(frame mem.Ref) traceFrame {
	fn, this, _ := vm.kernelContParts(frame)
	return vm.builtinTraceFrame(hostAct{cell: vm.objInternal(fn.Ref()), this: this, fn: fn})
}
