package compiler

import "github.com/samyfodil/warp/internal/bytecode"

// Call-site splices for the two call forms the direct-call splice (splicelocal.go) cannot see:
// `g.apply(t, arr)` and `g(a0, …, ...arr)`, where g is a function DECLARED at this function's top level.
//
// Both forms already have a fast arm that turns the call into an ordinary fixed-arity OpCall of g once
// the argument array has passed the for-of entry guard and OpArrayPlainLen (compileApplyCall,
// compileTrailingSpreadCall). On the native tier that is still a real native-to-native call.
//
// So in the arm whose argument count equals g's parameter count, OpFuncIs asks whether the callee value
// runs g's declaration, and if it does the body is spliced in place of the call; if not, the arm's own
// call runs, unchanged. Soundness is namedSpliceable's argument, the one compileArrayMethodNamedSplice
// already relies on: g's body is spliceable (no this / arguments / new.target / super, no nested function
// that could capture a parameter) and every free name in it resolves to a GLOBAL, so every closure of
// that FuncProto behaves exactly like the spliced body, whichever activation made it. The arm has
// already established that the argument list IS the registers it binds, and the receiver (apply's
// thisArg, the spread call's undefined) is unobservable in a body that cannot read `this`.
//
// Only the exact-arity arm splices, so a site costs at most one copy of the body.
var enableCallSplice = true

// SetCallSpliceForTest is the ablation knob (ZZ_KNOB=callsplice).
func SetCallSpliceForTest(v bool) (restore func()) {
	old := enableCallSplice
	enableCallSplice = v
	return func() { enableCallSplice = old }
}

// emitSpliceArgs splices si's body with the result in res: parameter i takes load(i, dst) for i < navail,
// undefined past that; a rest parameter takes the loaded values past the named ones. The caller releases
// the temps.
func (fc *funcCompiler) emitSpliceArgs(si *spliceInfo, res uint16, navail int, load func(i int, dst uint16)) {
	fc.e.Emit(bytecode.OpLoadUndef, res, 0, 0)
	nargs := len(si.params)
	if si.fn.Rest != "" && navail > nargs {
		nargs = navail
	}
	argBase := fc.top
	for i := 0; i < nargs; i++ {
		dst := fc.pushTemp()
		if i < navail {
			load(i, dst)
		} else {
			fc.e.Emit(bytecode.OpLoadUndef, dst, 0, 0)
		}
	}
	fc.spliceBody(si, res, argBase, nargs)
}

// emitCallSplicePreArm emits, ahead of a fast path's length dispatch, the splice of g for the one length
// that fills its parameters exactly:
//
//	t = len - need ; if t goto miss      <- len is OpArrayPlainLen's answer (-1 when not plain)
//	t = FuncIs(fn, fnIdx) ; if !t goto miss
//	res = <si's body, parameter i = load(i)> ; goto end
//	miss:                                <- the dispatch, untouched: an arm's ordinary call
//
// and returns the end jump, or -1 when nothing is emitted (knob off, no plan, a need below zero). A
// subtraction and a truthiness test instead of the dispatch's per-arm equality compares: this is the
// arm the loop takes every iteration, and it is ONE compare-branch.
func (fc *funcCompiler) emitCallSplicePreArm(si *spliceInfo, fnIdx, fn, lenReg, res uint16, need int, load func(i int, dst uint16)) int {
	if !enableCallSplice || si == nil || need < 0 || need > maxOperand {
		return -1
	}
	mark := fc.top
	t := fc.pushTemp()
	fc.e.Emit(bytecode.OpLoadSmallInt, t, uint16(need), 0)
	fc.e.Emit(bytecode.OpSub, t, lenReg, t)
	jLen := fc.e.Emit(bytecode.OpJumpIfTrue, 0, t, 0)
	fc.e.Emit(bytecode.OpFuncIs, t, fn, fnIdx)
	jFn := fc.e.Emit(bytecode.OpJumpIfFalse, 0, t, 0)
	fc.popTo(mark)
	fc.emitSpliceArgs(si, res, len(si.params), load)
	fc.popTo(mark)
	jEnd := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
	fc.e.PatchTarget(jLen, fc.here())
	fc.e.PatchTarget(jFn, fc.here())
	return jEnd
}
