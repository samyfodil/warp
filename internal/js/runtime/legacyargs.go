package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A sloppy function's legacy arguments, as V8's Accessors::FunctionArgumentsGetter reads them: while
// the function runs, every read makes a fresh arguments object of its innermost activation, unmapped
// and with callee the function; null while it does not run. Its length is the count of arguments the
// call passed and each element the value passed, but for a formal parameter V8 keeps in the frame's
// own slot, whose current value it shows: one of a simple parameter list that no mapped arguments
// object, sloppy eval or closure keeps in a context.
//
// The values passed are where the call left them, read without running any code: a call from
// JavaScript left them in the caller's window, found from the call instruction the activation returns
// to, past the bound functions and the forwarding builtins machine code runs in place; a call from Go
// left an entry record (entryArgs); a call the compiler inlined keeps its call frame
// (bytecode.InlineRun.Framed).

// An entryArgs is the arguments a call from Go passed the sloppy function running in frame: args, or
// argc registers of the mem-stack frame argFrame from argBase when argFrame is not 0.
type entryArgs struct {
	frame    mem.Ref
	args     []value.Value
	argFrame mem.Ref
	argBase  uint16
	argc     int
}

// hasLegacyAccessors reports whether p's functions have their own legacy arguments and caller: a
// sloppy ordinary function's (newFunction).
func hasLegacyAccessors(p *bytecode.FuncProto) bool {
	return !p.Strict && !p.NoPrototype && !p.IsGenerator && !p.IsAsync && !p.IsClassCtor
}

// noteEntryArgs records the arguments a call from Go passes the sloppy function whose frame is f, and
// returns the mark to drop them to when f is popped.
func (vm *VM) noteEntryArgs(f mem.Ref, args []value.Value, argFrame mem.Ref, argBase uint16, argc int) int {
	n := len(vm.entryArgs)
	vm.entryArgs = append(vm.entryArgs, entryArgs{frame: f, args: args, argFrame: argFrame, argBase: argBase, argc: argc})
	return n
}

func (vm *VM) dropEntryArgs(mark int) { vm.entryArgs = vm.entryArgs[:mark] }

// legacyArguments is the legacy arguments object of sloppy function fn.
func (vm *VM) legacyArguments(fn value.Value) (value.Value, error) {
	var act traceFrame
	found := false
	vm.walkStack(func(f traceFrame) bool {
		if activationOf(f, fn) {
			act, found = f, true
		}
		return !found
	})
	if !found {
		return value.Null, nil
	}
	var vals []value.Value
	if r, ok := vm.inlinedRun(act); ok {
		vals = vm.windowSliceAt(act.frame, r.Base+2, int(r.Argc))
	} else {
		p := vm.protoRef(vm.readU32(vm.objInternal(fn.Ref()), value.FuncTargetOff))
		vals = vm.passedArguments(act, fn, p)
		if p.SimpleParams && !p.MappedArgs && p.EnvRole == bytecode.EnvNone {
			captured := p.CapturedParams()
			for i := range min(len(vals), int(p.NumParams)) {
				if v := vm.getReg(act.frame, uint16(i)); !v.IsBox() && !slices.Contains(captured, uint16(i)) {
					vals[i] = v
				}
			}
		}
	}
	return vm.buildArgsObject(vals, false, fn, nil)
}

// passedArguments is the arguments the call of activation act of function object fn passed. With no
// call found, it is the parameters.
func (vm *VM) passedArguments(act traceFrame, fn value.Value, p *bytecode.FuncProto) []value.Value {
	if caller, cfn, cip, _, ok := vm.frameCaller(act.frame, act.fn, act.native); ok {
		if vm.isKernelCont(cfn) {
			_, _, args := vm.kernelContParts(caller)
			return args
		}
		return vm.callSiteArguments(caller, cfn, cip, fn)
	}
	for i := len(vm.entryArgs) - 1; i >= 0; i-- {
		if e := &vm.entryArgs[i]; e.frame == act.frame {
			if e.argFrame != 0 {
				return vm.windowSliceAt(e.argFrame, e.argBase, e.argc)
			}
			return slices.Clone(e.args)
		}
	}
	vals := vm.windowSliceAt(act.frame, 0, int(p.NumParams))
	for i, v := range vals {
		if v.IsBox() {
			vals[i] = vm.readBox(v.Ref())
		}
	}
	return vals
}

// callSiteArguments is the arguments instruction ip of flat function fn, running in frame, passed
// function object callee: a call's window or a spread's array, through what forwardedArguments
// follows. Any other instruction is a property read calling a getter or an iteration step calling
// next, which pass none.
func (vm *VM) callSiteArguments(frame mem.Ref, fn uint32, ip int32, callee value.Value) []value.Value {
	p := vm.protoRef(fn)
	if ip < 0 || uint32(ip)*bytecode.InstrSize >= p.Length {
		return nil
	}
	op, a, b, c := bytecode.DecodeAt(vm.modules[vm.fnRefMid(fn)].art.Code, int(p.Entry)+int(ip)*bytecode.InstrSize)
	reg := func(r uint16) value.Value { return vm.getReg(frame, r) }
	spread := func(r uint16) []value.Value {
		vals, _ := vm.plainArrayValues(reg(r))
		return vals
	}
	switch op {
	case bytecode.OpCall, bytecode.OpConstruct:
		return vm.forwardedArguments(reg(b+1), reg(b), vm.windowSliceAt(frame, b+2, int(c)), callee)
	case bytecode.OpCallSpread, bytecode.OpConstructSpread:
		return vm.forwardedArguments(reg(b+1), reg(b), spread(b+2), callee)
	case bytecode.OpDirectEval:
		return vm.forwardedArguments(reg(a+1), reg(a), vm.windowSliceAt(frame, a+2, int(c)), callee)
	case bytecode.OpDirectEvalSpread:
		return vm.forwardedArguments(reg(a+1), reg(a), spread(a+2), callee)
	case bytecode.OpSuperCall:
		return vm.windowSliceAt(frame, b, int(c))
	case bytecode.OpSuperCallSpread:
		return spread(b)
	case bytecode.OpSuperCallT:
		return spread(b + 3)
	}
	return nil
}

// forwardedArguments is the arguments a call of target with this and args passes function object
// callee: through a bound function, its bound arguments first, and through the forwarding builtins
// machine code runs as a call of the function they call (handCallJS), what they pass it.
func (vm *VM) forwardedArguments(target, this value.Value, args []value.Value, callee value.Value) []value.Value {
	arg := func(i int) value.Value {
		if i < len(args) {
			return args[i]
		}
		return value.Undefined
	}
	for range stackWalkMax {
		if !target.IsFunction() || target.Ref() == callee.Ref() {
			return args
		}
		cell := vm.objInternal(target.Ref())
		if cell == 0 {
			return args
		}
		if vm.mem.Cell(mem.Ref(cell)).Tag == value.TagBound {
			args = append(vm.appendBoundArgs(nil, cell), args...)
			this = vm.readBox(vm.readU32(cell, value.BoundThisOff))
			target = value.NewFunction(vm.readU32(cell, value.BoundTargetOff))
			continue
		}
		k, ok := vm.hostKernel(cell)
		switch {
		case !ok:
			return args
		case k == jitcore.HandFuncCall:
			target, this = this, arg(0)
			if len(args) > 0 {
				args = args[1:]
			}
		case k == jitcore.HandFuncApply:
			target, this, args = this, arg(0), vm.applyList(arg(1))
		case k == jitcore.HandReflectApply:
			target, this, args = arg(0), arg(1), vm.applyList(arg(2))
		default:
			return args
		}
	}
	return args
}

// applyList is the arguments handApplyList makes of list: none for undefined or null, an array's
// elements, an arguments object's.
func (vm *VM) applyList(list value.Value) []value.Value {
	if list.IsObjectLike() && vm.isArgumentsObject(list.Ref()) {
		return vm.argumentsList(list.Ref())
	}
	vals, _ := vm.plainArrayValues(list)
	return vals
}

// argumentsList is the elements of arguments object ref as handApplyList reads them: its length's
// and each index's data values.
func (vm *VM) argumentsList(ref uint32) []value.Value {
	n, ok := vm.ownDataValue(ref, "length")
	if !ok || !n.IsNumber() || n.Number() < 0 || n.Number() > float64(vm.readU32(ref, value.ObjCountOff)) {
		return nil
	}
	vals := make([]value.Value, int(n.Number()))
	for i := range vals {
		k, err := vm.indexKey(uint32(i))
		if err != nil {
			return nil
		}
		cell, off, flags, found := vm.ownEntry(ref, k)
		if !found || flags&value.PropAccessor != 0 {
			return nil
		}
		vals[i] = vm.entryValue(cell, off)
	}
	return vals
}

// hostKernel is the native builtin of the host function whose cell is cell (setNativeKernel).
func (vm *VM) hostKernel(cell uint32) (jitcore.HandKernel, bool) {
	if vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindHost {
		return 0, false
	}
	k := vm.readU32(cell, value.FuncFlagsOff) >> value.FuncFlagNativeShift
	return jitcore.HandKernel(k - 1), k != 0
}
