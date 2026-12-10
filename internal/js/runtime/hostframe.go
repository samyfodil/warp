package runtime

import "github.com/samyfodil/warp/internal/bytecode"

// A host frame stands in a stack trace for host code that implements a JS function of the host's
// own (node's lib functions written in Go): a trace taken while it runs shows "at name (script)"
// where the host's JS would have had its frame. It sits above every JS frame running when it was
// pushed and below every JS frame entered after.

// hostFrameBit marks a traceFrame whose fn indexes vm.hostFrameMods rather than a flat function.
const hostFrameBit = 1 << 31

type hostFrame struct {
	fn    uint32 // hostFrameBit | its vm.hostFrameMods index
	level int    // len(vm.stackSegs) when it was pushed
}

// PushHostFrame pushes a host frame named name in script; PopHostFrame pops it.
func (vm *VM) PushHostFrame(name, script string) {
	vm.flushHost()
	vm.hostFrames = append(vm.hostFrames, hostFrame{fn: hostFrameBit | vm.hostFrameModule(name, script), level: len(vm.stackSegs)})
}

// hostFrameModule is the vm.hostFrameMods index of the unit whose function 1 is name in script.
func (vm *VM) hostFrameModule(name, script string) uint32 {
	key := script + "\x00" + name
	i, ok := vm.hostFrameIdx[key]
	if !ok {
		i = uint32(len(vm.hostFrameMods))
		vm.hostFrameMods = append(vm.hostFrameMods, &module{art: &bytecode.Artifact{SourceName: script,
			Funcs: []bytecode.FuncProto{{}, {Name: name}}}})
		if vm.hostFrameIdx == nil {
			vm.hostFrameIdx = map[string]uint32{}
		}
		vm.hostFrameIdx[key] = i
	}
	return i
}

// PopHostFrame pops the newest host frame.
func (vm *VM) PopHostFrame() { vm.hostFrames = vm.hostFrames[:len(vm.hostFrames)-1] }
