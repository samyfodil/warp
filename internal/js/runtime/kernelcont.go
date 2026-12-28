//go:build amd64 || arm64

package runtime

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// installKernelCont makes the function a kernel's continuation frame is a frame of, once, in the
// main realm and where functions run baseline code: an empty function of as many parameters as the
// frame's window has slots, its code jitcore's continuation (newKernelContFn), named in the header
// (mem.HdrKernelCont). Until it is, machine code leaves a kernel's call to Go.
func (vm *VM) installKernelCont() {
	if vm.kernelContTried || vm.realmID != 0 || !baselineOn || !vm.useNative {
		return
	}
	vm.kernelContTried = true
	params := make([]string, coreout.CallJSSlots)
	for i := range params {
		params[i] = string(rune('a' + i))
	}
	fn, ok, err := vm.CompileFunction(0, "", ScriptOrigin{}, params, nil)
	if err != nil || !ok || !fn.IsFunction() {
		return
	}
	id := vm.readU32(fn.Ref(), value.ObjFlagsOff) >> value.ObjFuncIDShift
	if id == 0 {
		return
	}
	idx := int(id - 1)
	f := vm.nativeFn(idx)
	if f == nil {
		f = vm.baselineLink(idx)
	}
	if f == nil || int(f.NumRegs) < coreout.CallJSSlots || f.Metas < 3 {
		return
	}
	code, err := newKernelContFn(uint32(f.NumRegs) + uint32(f.Metas))
	if err != nil {
		return
	}
	vm.mem.Pin(mem.Ref(fn.Ref()))
	f.Code, f.Offsets, f.ColdOffs, f.ColdPCs, f.Tier2 = code, []int32{0}, nil, nil, nil
	f.Plain = false
	vm.fillNativeTabEntry(idx)
	vm.kernelCont = id
	vm.mem.WriteUint32(mem.HdrKernelCont, id)
}
