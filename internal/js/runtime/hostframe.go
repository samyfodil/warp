package runtime

import (
	"strconv"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// A host frame stands in a stack trace for host code that implements a JS function of the host's
// own (node's lib functions written in Go), as V8 shows the frame of a function of an embedder's
// script: a trace taken while it runs shows "at Type.name (script:line:column)" where the host's JS
// would have had its frame, at the call the function makes there (its site) and with the type of its
// receiver. It sits above every JS frame running when it was pushed and below every JS frame entered
// after.

// hostFrameBit marks a traceFrame whose fn indexes vm.hostFrameMods rather than a flat function.
const hostFrameBit = 1 << 31

// frameHostCall marks a pushed host frame: a call of the host's function, a method call when its
// receiver is not top-level.
const frameHostCall uint32 = 1 << 8

type hostFrame struct {
	fn    uint32      // hostFrameBit | its site's vm.hostFrameMods index
	level int         // len(vm.stackSegs) when it was pushed, with the pending host call's made
	this  value.Value // the function's receiver, Undefined for none; a GC root
	fnObj value.Value // the function object, Undefined when not known; a GC root
}

// HostSite is the site of a call function name of script makes at line and column (1-based; 0 for a
// frame that shows no position), for PushHostFrame.
func (vm *VM) HostSite(name, script string, line, column int) uint32 {
	return hostFrameBit | vm.hostFrameUnit(name, "", script, line, column, false)
}

// HostMethodSite is HostSite for a function installed as method: its method calls show as
// "Type.name [as method]".
func (vm *VM) HostMethodSite(name, method, script string, line, column int) uint32 {
	return hostFrameBit | vm.hostFrameUnit(name, method, script, line, column, false)
}

// HostConstructSite is HostSite for a constructor new called: its frames show as "new name", as V8
// shows a construct frame (CallSiteInfo::IsConstructor).
func (vm *VM) HostConstructSite(name, script string, line, column int) uint32 {
	return hostFrameBit | vm.hostFrameUnit(name, "", script, line, column, true)
}

// PushHostFrame pushes a frame of the host function at site (HostSite) with receiver this, its
// function object being fnObj (Undefined when not known); PopHostFrame pops it. A pending host call
// is left pending: the frame's level counts the segment making it adds (makeHost), which a trace and
// every call into JS make first, so a host function whose frame only ever calls Go costs no
// activation.
func (vm *VM) PushHostFrame(site uint32, this, fnObj value.Value) {
	level := len(vm.stackSegs)
	if vm.pendHost.set {
		level++
	}
	vm.hostFrames = append(vm.hostFrames, hostFrame{fn: site, level: level, this: this, fnObj: fnObj})
}

// MoveHostFrame moves the newest host frame to site, another call its function makes.
func (vm *VM) MoveHostFrame(site uint32) { vm.hostFrames[len(vm.hostFrames)-1].fn = site }

// PopHostFrame pops the newest host frame.
func (vm *VM) PopHostFrame() { vm.hostFrames = vm.hostFrames[:len(vm.hostFrames)-1] }

// hostFrameModule is the vm.hostFrameMods index of the unit whose function 1 is name in script.
func (vm *VM) hostFrameModule(name, script string) uint32 {
	return vm.hostFrameUnit(name, "", script, 0, 0, false)
}

// hostFrameUnit is the vm.hostFrameMods index of the unit whose function 1 is name in script,
// installed as method ("" for its name), its frames at line and column, constructs when construct.
func (vm *VM) hostFrameUnit(name, method, script string, line, column int, construct bool) uint32 {
	key := script + "\x00" + name
	if method != "" {
		key += "\x00as " + method
	}
	if construct {
		key += "\x00new"
	}
	if line != 0 {
		key += "\x00" + strconv.Itoa(line) + ":" + strconv.Itoa(column)
	}
	i, ok := vm.hostFrameIdx[key]
	if !ok {
		i = uint32(len(vm.hostFrameMods))
		vm.hostFrameMods = append(vm.hostFrameMods, &module{art: &bytecode.Artifact{SourceName: script,
			Funcs: []bytecode.FuncProto{{}, {Name: name}}}, hostLine: line, hostColumn: column, hostMethod: method,
			hostConstruct: construct})
		if vm.hostFrameIdx == nil {
			vm.hostFrameIdx = map[string]uint32{}
		}
		vm.hostFrameIdx[key] = i
	}
	return i
}
