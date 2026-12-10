package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Builtin frames. V8 shows a native builtin on the stack as a frame of its own: "at Array.map
// (<anonymous>)" between a callback and the code that called map, "at JSON.parse (<anonymous>)" on top
// of an error the builtin throws. A builtin runs as Go here, so a trace finds it in the host-call
// bookkeeping: the innermost call of a builtin with a frame (hostActs) when the trace is taken, and the
// activation that entered JS for the root frame of a run of JS frames (builtinEntries). Either counts
// only when the builtin made that entry or that error itself, with no entry into JS since it began
// (jsEntry). The builtins are the host functions installBuiltins makes, less those V8 shows no frame
// for (hideBuiltinFrames).

// frameBuiltin marks a builtin's traceFrame: a host frame (hostFrameBit) of the "<anonymous>" script
// whose function and receiver are the builtin's.
const frameBuiltin uint32 = 1 << 2

// hostAct is what a stack trace shows of a running call of a builtin with a frame: its function cell,
// receiver, whether it is a [[Construct]], and the entry into JS it runs in (vm.jsEntry).
type hostAct struct {
	cell  uint32
	this  value.Value
	entry uint64
	ctor  bool
}

// pushHostAct notes a host call of cell with receiver this in vm.hostActs when cell is a builtin with
// a frame; a builtin V8 shows no frame for runs in its caller's place (Array.from's step of a
// generator through next shows Array.from under the generator's step). It returns the length the
// call's return truncates vm.hostActs to.
func (vm *VM) pushHostAct(cell uint32, this value.Value, ctor bool) int {
	n := len(vm.hostActs)
	if vm.readU32(cell, value.FuncFlagsOff)&value.FuncFlagBuiltinFrame != 0 {
		vm.hostActs = append(vm.hostActs, hostAct{cell: cell, this: this, entry: vm.jsEntry, ctor: ctor})
	}
	return n
}

// builtinEntry is a builtin's own entry into JS: the frame it entered, and its call.
type builtinEntry struct {
	frame mem.Ref
	act   hostAct
}

// enterJS notes an entry from Go into JS that runs frame, the pending host call flushed: one the
// innermost builtin makes itself shows that builtin's frame under frame. It returns what leaveJS puts
// back.
func (vm *VM) enterJS(frame mem.Ref) (entry uint64, n int) {
	entry, n = vm.jsEntry, len(vm.builtinEntries)
	if vm.directBuiltin() {
		vm.builtinEntries = append(vm.builtinEntries, builtinEntry{frame: frame, act: vm.hostActs[len(vm.hostActs)-1]})
	}
	vm.jsEntries++
	vm.jsEntry = vm.jsEntries
	return entry, n
}

// leaveJS ends the entry enterJS returned entry and n for, and every one a throw left above it.
func (vm *VM) leaveJS(entry uint64, n int) {
	vm.jsEntry = entry
	vm.builtinEntries = vm.builtinEntries[:min(n, len(vm.builtinEntries))]
}

// directBuiltin reports whether the innermost builtin with a frame of its own runs with no JS entered
// since it began.
func (vm *VM) directBuiltin() bool {
	n := len(vm.hostActs)
	return vm.hostCallDepth > 0 && n > 0 && vm.hostActs[n-1].entry == vm.jsEntry
}

// directBuiltinFrame is the frame of the innermost builtin when directBuiltin.
func (vm *VM) directBuiltinFrame() traceFrame {
	return vm.builtinTraceFrame(vm.hostActs[len(vm.hostActs)-1])
}

// enteringBuiltin is the frame of the builtin whose entry into JS ran root frame, if one did.
func (vm *VM) enteringBuiltin(frame mem.Ref) (traceFrame, bool) {
	for i := len(vm.builtinEntries) - 1; i >= 0; i-- {
		if e := &vm.builtinEntries[i]; e.frame == frame {
			return vm.builtinTraceFrame(e.act), true
		}
	}
	return traceFrame{}, false
}

// builtinFrameCell reports whether cell is the function cell of a builtin a trace shows.
func (vm *VM) builtinFrameCell(cell uint32) bool {
	return cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagFuncCell &&
		vm.readU32(cell, value.FuncKindOff) == value.FuncKindHost && vm.readU32(cell, value.FuncFlagsOff)&value.FuncFlagBuiltinFrame != 0
}

// builtinTraceFrame is the frame of the builtin call act.
func (vm *VM) builtinTraceFrame(act hostAct) traceFrame {
	f := traceFrame{fn: hostFrameBit | vm.hostFrameModule("", ""), ip: -1, recv: act.this, fnObj: value.Undefined, flags: frameBuiltin}
	if id := vm.readU32(act.cell, value.FuncTargetOff); id < uint32(len(vm.hostFnObj)) && vm.hostFnObj[id] != 0 {
		f.fnObj = value.NewFunction(vm.hostFnObj[id])
	}
	if act.ctor {
		f.flags |= frameConstruct
	}
	return f
}

// topScriptFrame is the innermost frame a trace shows, past a builtin's.
func (vm *VM) topScriptFrame() (top traceFrame, found bool) {
	vm.walkStack(func(f traceFrame) bool {
		if f.flags&frameBuiltin != 0 || f.fn&hostFrameBit == 0 && !vm.frameVisible(f.fn) {
			return true
		}
		top, found = f, true
		return false
	})
	return top, found
}

// hideBuiltinFrames takes the frame away from the builtins V8 runs with none of their own: those that
// call their target in their own place (Function.prototype.call and apply, Reflect.apply and
// construct, eval), the Array constructor, and the Error constructors and Error.captureStackTrace,
// whose traces start below them.
func (vm *VM) hideBuiltinFrames() error {
	paths := [][]string{{"Function", "prototype", "call"}, {"Function", "prototype", "apply"}, {"Reflect", "apply"},
		{"Reflect", "construct"}, {"eval"}, {"Array"}, {"Error", "captureStackTrace"}}
	for _, name := range []string{"Error", "EvalError", "RangeError", "ReferenceError", "SyntaxError", "TypeError", "URIError",
		"AggregateError", "SuppressedError"} {
		paths = append(paths, []string{name})
	}
	for _, path := range paths {
		v := value.NewObject(vm.globalObj)
		for _, key := range path {
			if !v.IsObjectLike() {
				break
			}
			var err error
			if v, err = vm.getMember(v.Ref(), key); err != nil {
				return err
			}
		}
		if v.IsFunction() {
			vm.hideBuiltinFrame(v.Ref())
		}
	}
	for _, ref := range vm.generatorMethods {
		vm.hideBuiltinFrame(ref) // the generator's own step shows it (genStepFrame), however it was resumed
	}
	return nil
}

func (vm *VM) hideBuiltinFrame(fn uint32) {
	if cell := vm.objInternal(fn); fn != 0 && vm.builtinFrameCell(cell) {
		vm.writeU32(cell, value.FuncFlagsOff, vm.readU32(cell, value.FuncFlagsOff)&^value.FuncFlagBuiltinFrame)
	}
}

// genStep is a step of a sync generator: the generator gen, whose frame runs from the builtin of
// mode (resumeNext, resumeThrow, resumeReturn).
type genStep struct {
	frame mem.Ref
	gen   value.Value
	mode  uint8
}

// genStepFrame is the frame of the builtin that runs frame when it is a generator's, stepped: V8
// shows "at g.next (<anonymous>)" under a generator's frame whether a for-of, a spread or a call of
// next resumed it.
func (vm *VM) genStepFrame(frame mem.Ref) (traceFrame, bool) {
	for i := len(vm.genSteps) - 1; i >= 0; i-- {
		if s := vm.genSteps[i]; s.frame == frame {
			f := vm.inlinedBuiltinFrame(vm.generatorMethods[s.mode])
			f.recv = s.gen
			return f, true
		}
	}
	return traceFrame{}, false
}
