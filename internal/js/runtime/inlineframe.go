package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// Inlined frames. The compiler runs some calls in place (an Array.prototype method's loop, a spliced
// function's body) and keeps where in FuncProto.Inlines. A frame at an instruction of such a run stands
// for the frames the call would have pushed, as V8's inlined frames do: a trace shows, innermost first,
// the spliced callee's frame ("at cb (file:1:20)") or the builtin's ("at Array.map (<anonymous>)") for
// each run holding the instruction, then the function's own frame at the position of its call.

const (
	// frameInlined marks the frame of a spliced callee: its fn and ip are the frame's that runs the
	// body, and the run is that function's Inlines()[flags>>inlineRunShift].
	frameInlined uint32 = 1 << 3
	// frameInlineCall marks a frame at an instruction of an inlined run: it reports the position of the
	// outermost run's call.
	frameInlineCall uint32 = 1 << 4
	// frameArrayRecv marks an inlined Array method's frame, whose receiver a trace does not keep: an
	// Array whose prototype is Array.prototype, as the method's guard proved.
	frameArrayRecv uint32 = 1 << 5
	// frameArrayIterRecv marks the frame of an elided ArrayIterator's next: its receiver was never made.
	frameArrayIterRecv uint32 = 1 << 6
	inlineRunShift            = 10 // above frameEvalResolve
)

// inlineRecvName is the type name of the receiver an inlined builtin frame keeps none of.
func inlineRecvName(flags uint32) string {
	switch {
	case flags&frameArrayRecv != 0:
		return "Array"
	case flags&frameArrayIterRecv != 0:
		return "Array Iterator"
	}
	return ""
}

// inlineRunsAt is the indexes of p's inlined runs holding instruction ip, innermost first.
func inlineRunsAt(p *bytecode.FuncProto, ip int32) []int {
	runs := p.Inlines()
	if len(runs) == 0 || ip < 0 {
		return nil
	}
	var at []int
	for i, r := range runs {
		if uint32(ip) >= r.Start && uint32(ip) < r.End {
			at = append(at, i)
		}
	}
	slices.SortFunc(at, func(a, b int) int {
		if runs[a].Start != runs[b].Start {
			return int(runs[b].Start) - int(runs[a].Start)
		}
		return int(runs[a].End) - int(runs[b].End)
	})
	return at
}

// emitInlined emits frame f, a frame of flat function f.fn at f.ip, with the frames of the inlined
// calls running there above it, and reports whether emit wants more.
func (vm *VM) emitInlined(f traceFrame, emit func(traceFrame) bool) bool {
	if f.ip < 0 || f.fn&hostFrameBit != 0 {
		return emit(f)
	}
	at := inlineRunsAt(vm.protoRef(f.fn), f.ip)
	if len(at) == 0 {
		return emit(f)
	}
	runs := vm.protoRef(f.fn).Inlines()
	for _, i := range at {
		r := &runs[i]
		var v traceFrame
		switch {
		case r.Spliced:
			v = traceFrame{fn: f.fn, ip: f.ip, recv: value.Undefined, fnObj: value.Undefined, flags: frameInlined | uint32(i)<<inlineRunShift, frame: f.frame}
			if r.Framed {
				v.recv = vm.getReg(f.frame, r.Base)
				if fo := vm.getReg(f.frame, r.Base+1); fo.IsFunction() {
					v.fnObj = fo
				}
			}
			if !vm.frameFnStrict(v) && (v.recv == value.Undefined || v.recv == value.Null) {
				v.recv = value.NewObject(vm.globalObj) // a sloppy callee's undefined receiver
			}
		case r.Method < bytecode.NumArrayMethods:
			v = vm.inlinedBuiltinFrame(vm.arrayMethodFns[r.Method])
			v.flags |= frameArrayRecv
		case r.Callee == bytecode.InlineString && vm.globalIs("String", vm.stringCtorRef):
			v = vm.inlinedBuiltinFrame(vm.stringCtorRef)
		case r.Callee == bytecode.InlineNumber && vm.globalIs("Number", vm.numberCtorRef):
			v = vm.inlinedBuiltinFrame(vm.numberCtorRef)
		case r.Callee == bytecode.InlineArrayIterNext:
			v = vm.inlinedBuiltinFrame(vm.arrayIterNextFn)
			v.flags |= frameArrayIterRecv
		default:
			continue
		}
		if !emit(v) {
			return false
		}
	}
	f.flags |= frameInlineCall
	return emit(f)
}

// frameFnStrict reports whether the function of frame f is strict: a host frame's library code is,
// and an inlined call's is its callee's, not that of the function it runs in.
func (vm *VM) frameFnStrict(f traceFrame) bool {
	switch {
	case f.fn&hostFrameBit != 0:
		return true
	case f.flags&frameInlined != 0 && f.fnObj.IsFunction():
		return vm.funcStrict(f.fnObj)
	}
	return vm.protoRef(f.fn).Strict
}

// funcStrict reports whether plain function fn's code is strict.
func (vm *VM) funcStrict(fn value.Value) bool {
	return vm.protoRef(vm.readU32(vm.objInternal(fn.Ref()), value.FuncTargetOff)).Strict
}

// globalIs reports whether global name holds function ref, as a fold of a call to it found it when it
// skipped the call: one that found another function called that one, whose frame is its own.
func (vm *VM) globalIs(name string, ref uint32) bool {
	v, ok := vm.ownDataValue(vm.globalObj, name)
	return ok && ref != 0 && v.IsFunction() && v.Ref() == ref
}

// inlinedBuiltinFrame is the frame of builtin function ref that an inlined run stands for.
func (vm *VM) inlinedBuiltinFrame(ref uint32) traceFrame {
	v := traceFrame{fn: hostFrameBit | vm.hostFrameModule("", ""), ip: -1, recv: value.Undefined, fnObj: value.Undefined, flags: frameBuiltin}
	if ref != 0 {
		v.fnObj = value.NewFunction(ref)
	}
	return v
}

// inlinedRun is the run whose callee frame f is (frameInlined).
func (vm *VM) inlinedRun(f traceFrame) (*bytecode.InlineRun, bool) {
	if f.flags&frameInlined == 0 || f.fn&hostFrameBit != 0 {
		return nil, false
	}
	runs := vm.protoRef(f.fn).Inlines()
	if i := int(f.flags >> inlineRunShift); i < len(runs) {
		return &runs[i], true
	}
	return nil, false
}

// frameSourcePos is the source position (a PosEntry.Pos) frame f reports: an inlined frame's, the
// position of the call the next run in makes, or its instruction's own when it is innermost.
func (vm *VM) frameSourcePos(f traceFrame) (uint32, bool) {
	m, idx := vm.frameProto(f)
	p := &m.art.Funcs[idx]
	if f.flags&frameEvalResolve != 0 {
		if pos, ok := p.EvalPos(int(f.ip)); ok {
			return pos, true
		}
	}
	if f.flags&(frameInlined|frameInlineCall) != 0 {
		at := inlineRunsAt(p, f.ip)
		runs := p.Inlines()
		var inner int
		switch {
		case f.flags&frameInlined != 0:
			inner = slices.Index(at, int(f.flags>>inlineRunShift)) - 1
		default:
			inner = len(at) - 1
		}
		if inner >= 0 && inner < len(at) && runs[at[inner]].Pos != 0 {
			return runs[at[inner]].Pos, true
		}
	}
	return p.PosAt(int(f.ip))
}
