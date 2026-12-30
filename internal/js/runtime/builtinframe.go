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
// receiver, whether it is a [[Construct]], the entry into JS it runs in (vm.jsEntry), and the host
// frames older than it (len(vm.hostFrames) when it began): a trace shows it under those its callbacks
// pushed and over the one of its caller, as V8 shows `new Promise` between an executor's frame and
// the frame of the function that made the promise.
type hostAct struct {
	cell  uint32
	this  value.Value
	entry uint64
	ctor  bool
	hf    int
	depth int // hostCallDepth during the call (unwindHost)
	// fn is the function the frame shows when it is not the builtin itself: a promise resolving
	// function bound over it (boundCall).
	fn value.Value
}

// boundCall is a call of the bound function fn on this whose target is the builtin of function cell
// cell.
type boundCall struct {
	cell     uint32
	fn, this value.Value
}

// pushHostAct notes a host call of cell with receiver this in vm.hostActs when cell is a builtin with
// a frame; a builtin V8 shows no frame for runs in its caller's place (Array.from's step of a
// generator through next shows Array.from under the generator's step), nor a call of no function (a
// proxy's [[Get]] made in place, goProxyGet). It returns the length the call's return truncates
// vm.hostActs to.
func (vm *VM) pushHostAct(cell uint32, this value.Value, ctor bool) int {
	n := len(vm.hostActs)
	if cell != 0 && vm.readU32(cell, value.FuncFlagsOff)&value.FuncFlagBuiltinFrame != 0 {
		act := hostAct{cell: cell, this: this, entry: vm.jsEntry, ctor: ctor, hf: len(vm.hostFrames), depth: vm.hostCallDepth}
		if b := vm.boundResolving; b.cell == cell {
			act.this, act.fn = b.this, b.fn
			vm.boundResolving = boundCall{}
		}
		vm.hostActs = append(vm.hostActs, act)
	}
	return n
}

// builtinEntry is a builtin's own entry into JS: the frame it entered, and its call, hostActs[at].
type builtinEntry struct {
	frame mem.Ref
	act   hostAct
	at    int
	depth int // hostCallDepth at the entry (unwindHost)
}

// enterJS notes an entry from Go into JS that runs frame, the pending host call flushed: one the
// innermost builtin makes itself shows that builtin's frame under frame. It returns what leaveJS puts
// back.
func (vm *VM) enterJS(frame mem.Ref) (entry uint64, n int) {
	vm.flushHost()
	entry, n = vm.jsEntry, len(vm.builtinEntries)
	if vm.directBuiltin() {
		at := len(vm.hostActs) - 1
		vm.builtinEntries = append(vm.builtinEntries, builtinEntry{frame: frame, act: vm.hostActs[at], at: at, depth: vm.hostCallDepth})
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

// builtinRun is the run of builtin calls ending at hostActs[at]: hostActs[lo..at], each of the others
// having called the one above it with no JS between, as V8 shows a builtin calling a builtin.
func (vm *VM) builtinRun(at int) (lo int) {
	entry := vm.hostActs[at].entry
	for lo = at; lo > 0 && vm.hostActs[lo-1].entry == entry; lo-- {
	}
	return lo
}

// emitBuiltin emits the frame of builtin call act, unless its function has no name and V8 shows no
// frame for it (anonFrameBuiltin).
func (vm *VM) emitBuiltin(act hostAct, emit func(traceFrame) bool) bool {
	f := vm.builtinTraceFrame(act)
	if !f.fnObj.IsFunction() || vm.functionName(f.fnObj.Ref()) == "" && !vm.anonFrameBuiltin(act.cell) {
		return true
	}
	return emit(f)
}

// anonFrameBuiltin reports whether the builtin of function cell cell, which has no name, has a frame:
// a promise's resolve and reject functions and Promise.prototype.finally's thenFinally and
// catchFinally are builtins of V8's own, shown nameless ("at <anonymous>", or "at Object.res
// (<anonymous>)" called as a method). Other internal closures (Intl's bound compare and format
// functions) V8 makes without the native flag a builtin frame needs.
func (vm *VM) anonFrameBuiltin(cell uint32) bool {
	id := vm.readU32(cell, value.FuncTargetOff)
	if id >= uint32(len(vm.hostTraits)) {
		return false
	}
	switch vm.hostTraits[id] {
	case hostTraitResolveCapability, hostTraitRejectCapability, hostTraitFinallyThunk:
		return true
	}
	return false
}

// drainedFinally reports whether fn is the onFinally a native drain entered for a thenFinally or
// catchFinally (jitcore.DrainState.Finally): the root frame of a run of JS frames whose function it is
// shows that thunk's frame under it.
func (vm *VM) drainedFinally(fn value.Value) bool {
	if !fn.IsFunction() {
		return false
	}
	for _, st := range vm.drainStates[:vm.drainDepth] {
		if st.Finally == 0 {
			continue
		}
		if on := vm.elemAt(uint32(st.Finally), 0); on.IsFunction() && on.Ref() == fn.Ref() {
			return true
		}
	}
	return false
}

// enteringBuiltin reports the builtin call whose entry into JS ran root frame, if one did: at is its
// index in hostActs while it runs, -1 once it has returned (a trace taken in a job it queued).
func (vm *VM) enteringBuiltin(frame mem.Ref) (act hostAct, at int, found bool) {
	for i := len(vm.builtinEntries) - 1; i >= 0; i-- {
		e := &vm.builtinEntries[i]
		if e.frame != frame {
			continue
		}
		if e.at < len(vm.hostActs) && vm.hostActs[e.at] == e.act {
			return e.act, e.at, true
		}
		return e.act, -1, true
	}
	return hostAct{}, -1, false
}

// builtinFrameCell reports whether cell is the function cell of a builtin a trace shows.
func (vm *VM) builtinFrameCell(cell uint32) bool {
	return cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagFuncCell &&
		vm.readU32(cell, value.FuncKindOff) == value.FuncKindHost && vm.readU32(cell, value.FuncFlagsOff)&value.FuncFlagBuiltinFrame != 0
}

// builtinTraceFrame is the frame of the builtin call act.
func (vm *VM) builtinTraceFrame(act hostAct) traceFrame {
	f := traceFrame{fn: hostFrameBit | vm.hostFrameModule("", ""), ip: -1, recv: act.this, fnObj: value.Undefined, flags: frameBuiltin}
	if act.fn.IsFunction() {
		f.fnObj = act.fn
	} else if id := vm.readU32(act.cell, value.FuncTargetOff); id < uint32(len(vm.hostFnObj)) && vm.hostFnObj[id] != 0 {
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
		if f.flags&frameBuiltin != 0 || f.fn&hostFrameBit == 0 && !vm.frameVisible(f.fn, f.ip) {
			return true
		}
		top, found = f, true
		return false
	})
	return top, found
}

// hideBuiltinFrames takes the frame away from the builtins V8 runs with none of their own: those that
// call their target in their own place (Function.prototype.call and apply, Reflect.apply and
// construct, eval), and the Array and Proxy constructors. The Error constructors and
// Error.captureStackTrace keep theirs, which their own traces skip (skipThrough).
func (vm *VM) hideBuiltinFrames() error {
	paths := [][]string{{"Function", "prototype", "call"}, {"Function", "prototype", "apply"}, {"Reflect", "apply"},
		{"Reflect", "construct"}, {"eval"}, {"Array"}, {"Proxy"}}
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
	depth int // hostCallDepth at the step (unwindHost)
}

// genStepFrame is the frame of the builtin that runs frame when it is a generator's, stepped: V8
// shows "at g.next (<anonymous>)" under a generator's frame whether a for-of, a spread or a call of
// next resumed it.
func (vm *VM) genStepFrame(frame mem.Ref, fn uint32, native bool) (traceFrame, bool) {
	for i := len(vm.genSteps) - 1; i >= 0; i-- {
		if s := vm.genSteps[i]; s.frame == frame {
			f := vm.inlinedBuiltinFrame(vm.generatorMethods[s.mode])
			f.recv = s.gen
			return f, true
		}
	}
	if native && !vm.inStack(frame) {
		// A resume machine code made (gencall.go) is next's.
		if acct := vm.asyncCharge(frame, int(fn)); acct != 0 && vm.genCall(acct) {
			f := vm.inlinedBuiltinFrame(vm.generatorMethods[resumeNext])
			f.recv, _ = vm.genCallGen(acct)
			return f, true
		}
	}
	return traceFrame{}, false
}
