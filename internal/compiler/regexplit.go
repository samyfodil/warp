package compiler

import (
	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// enableRegExpLitCall gates the regexp-literal call fusion's compiler half: whether `/re/.test(s)`
// and `/re/.exec(s)` compile to the guarded form below at all. Off is byte-identical to a tree
// without the feature (the ordinary NEWREGEXP + GETPROP + CALL), which is what makes
// `ZZ_KNOB=regexplit TestZZKnobDiff` a real screen.
var enableRegExpLitCall = true

// SetRegExpLitCallForTest is the A/B knob for the fusion.
func SetRegExpLitCallForTest(v bool) (restore func()) {
	old := enableRegExpLitCall
	enableRegExpLitCall = v
	return func() { enableRegExpLitCall = old }
}

// regExpResultKeys are a match result's own named properties, in definition order.
var regExpResultKeys = [3]string{"index", "input", "groups"}

// regExpLitCall reports whether n is `/re/.test(x)` or `/re/.exec(x)`: a non-optional call whose
// callee is a non-computed, non-optional member of a regexp LITERAL, with exactly one non-spread
// argument. exec tells which method.
func regExpLitCall(n *ast.CallExpr) (lit *ast.RegExpLit, m *ast.MemberExpr, exec, ok bool) {
	if !enableRegExpLitCall || !enableMethodGuard || n.Optional || len(n.Args) != 1 {
		return nil, nil, false, false
	}
	m, isMember := n.Callee.(*ast.MemberExpr)
	if !isMember || m.Computed || m.Optional {
		return nil, nil, false, false
	}
	lit, isLit := m.Obj.(*ast.RegExpLit)
	if !isLit {
		return nil, nil, false, false
	}
	if _, spread := n.Args[0].(*ast.SpreadExpr); spread {
		return nil, nil, false, false
	}
	switch m.Key {
	case "test":
		return lit, m, false, true
	case "exec":
		return lit, m, true, true
	}
	return nil, nil, false, false
}

// regExpLitSplit reports whether n is `x.split(/re/)`: a non-optional call of a non-computed,
// non-optional `split` member with exactly one argument, a regexp LITERAL.
func regExpLitSplit(n *ast.CallExpr) (lit *ast.RegExpLit, m *ast.MemberExpr, ok bool) {
	if !enableRegExpLitCall || !enableMethodGuard || n.Optional || len(n.Args) != 1 {
		return nil, nil, false
	}
	m, isMember := n.Callee.(*ast.MemberExpr)
	if !isMember || m.Computed || m.Optional || m.Key != "split" {
		return nil, nil, false
	}
	lit, isLit := n.Args[0].(*ast.RegExpLit)
	if !isLit {
		return nil, nil, false
	}
	return lit, m, true
}

// compileRegExpLitSplit emits `x.split(/re/)` so that, while x is a String whose `split` is the
// intrinsic, the literal is never materialized and the call never leaves for a generic host call:
//
//	<x>              this
//	METHODGUARD      fn, this, MGStringSplit   ← fn = %String.prototype.split% if x's GET would yield it
//	JUMPIFNOTNULLISH -> fused, fn
//	GETPROP          fn, this, "split"         ← the ordinary call
//	NEWREGEXP        arg, pat, flags
//	CALL             base, base, 1
//	JUMP             -> end
//	fused: REGEXPLITSPLIT base, pat, flags     ← split's steps from the separator on (vm.regExpLitSplit)
//	end:
//
// SPEC ORDER. The receiver is evaluated, then the method GET, then the argument -- the literal, which
// runs no user code and cannot be observed until something reads it -- then the call. The probe stands
// in for the GET (it reads no accessor, runs nothing and cannot throw), so on the fused arm nothing
// observable happens between the GET's position and the call, and everything split reads after that
// (the separator's @@split, the RegExp.prototype methods and getters its @@split reads) is re-proved
// by vm.regExpLitSplit at that point, which builds the literal's object then if it is needed.
func (fc *funcCompiler) compileRegExpLitSplit(n *ast.CallExpr, lit *ast.RegExpLit, m *ast.MemberExpr) uint16 {
	base := fc.top
	this := fc.compileExpr(m.Obj) // receiver → base
	if this != base {
		fc.c.bail("split on a regexp literal: receiver register mismatch")
	}
	fn := fc.pushTemp() // base+1
	pat := fc.c.constIndex(value.StringConst(uint32(fc.c.stringIndex(lit.Pattern))))
	flags := fc.c.constIndex(value.StringConst(uint32(fc.c.stringIndex(lit.Flags))))
	fc.e.Emit(bytecode.OpMethodGuard, fn, this, uint16(bytecode.MGStringSplit))
	jFused := fc.e.Emit(bytecode.OpJumpIfNotNullish, 0, fn, 0)
	fc.e.Emit(bytecode.OpGetProp, fn, this, fc.c.propNameConst(m.Key))
	arg := fc.pushTemp() // base+2
	fc.e.Emit(bytecode.OpNewRegExp, arg, pat, flags)
	fc.markPos(fc.e.Len(), n.Pos)
	fc.e.Emit(bytecode.OpCall, base, base, 1)
	jEnd := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
	fc.e.PatchTarget(jFused, fc.here())
	// The call's position goes on REGEXPLITSPLIT too: a frame throwing inside it reports the call.
	fc.markPos(fc.e.Len(), n.Pos)
	fc.e.Emit(bytecode.OpRegExpLitSplit, base, pat, flags)
	fc.e.PatchTarget(jEnd, fc.here())
	fc.popTo(base + 1)
	return base
}

// compileRegExpLitCall emits `/re/.test(x)` / `/re/.exec(x)` so that, while RegExp.prototype's
// method is the intrinsic, the literal is never materialized and the call never leaves for a
// generic host call:
//
//	LOADUNDEF        this                 ← the "not materialized" marker
//	METHODGUARD      fn, this, <row>      ← fn = %RegExp.prototype.test% if the fresh literal's GET would yield it
//	JUMPIFNOTNULLISH -> args, fn
//	NEWREGEXP        this, pat, flags     ← the ordinary evaluation, byte for byte
//	GETPROP          fn, this, "test"
//	args: <x>        → base+2
//	JUMPIFNOTNULLISH -> call, this        ← materialized: the ordinary call
//	REGEXPLITTEST    base, pat, flags     ← the method's steps from ToString(x) on (vm.regExpLitCall)
//	JUMP             -> end
//	call: CALL       base, base, 1
//	end:
//
// SPEC ORDER. The receiver (the literal) is evaluated, then the method GET, then the argument,
// then the call. Building a fresh RegExp from a literal runs no user code and cannot be observed
// until something reads it, and the probe stands in for the GET exactly as emitMethodResolve's does:
// it reads no accessor, runs nothing and cannot throw. So skipping both is unobservable, and the
// argument still evaluates after the GET's position. What the GET decided is fixed BEFORE the
// argument runs -- an argument that patches RegExp.prototype.test still sees the intrinsic called, as
// the spec requires, because fn was resolved first. Anything the method reads AFTER ToString (its
// Get(R, "exec")) is re-proved by vm.regExpLitCall at that point, which builds the object then if
// it is needed.
//
// One divergence is left, and it is outside the spec: a pattern the parser accepts but the engine's
// matcher compiler rejects raises its SyntaxError from the literal's evaluation on the ordinary path
// and from REGEXPLIT* here, i.e. after the argument has been evaluated. The parser validates every
// literal (an early error), so this is reachable only through an engine bug in the matcher compiler.
func (fc *funcCompiler) compileRegExpLitCall(n *ast.CallExpr, lit *ast.RegExpLit, m *ast.MemberExpr, exec bool) uint16 {
	base := fc.top
	this := fc.pushTemp() // base
	fn := fc.pushTemp()   // base+1
	row, op := bytecode.MGRegExpLitTest, bytecode.OpRegExpLitTest
	if exec {
		row, op = bytecode.MGRegExpLitExec, bytecode.OpRegExpLitExec
		// The match result's property names, in the constant pool so the lowering's inline exec
		// (internal/compile/lower_regexpexec.go) can name them: a pooled property name is the
		// interned key itself.
		for _, k := range regExpResultKeys {
			fc.c.propNameConst(k)
		}
	}
	pat := fc.c.constIndex(value.StringConst(uint32(fc.c.stringIndex(lit.Pattern))))
	flags := fc.c.constIndex(value.StringConst(uint32(fc.c.stringIndex(lit.Flags))))
	fc.e.Emit(bytecode.OpLoadUndef, this, 0, 0)
	fc.e.Emit(bytecode.OpMethodGuard, fn, this, uint16(row))
	jArgs := fc.e.Emit(bytecode.OpJumpIfNotNullish, 0, fn, 0)
	fc.e.Emit(bytecode.OpNewRegExp, this, pat, flags)
	fc.e.Emit(bytecode.OpGetProp, fn, this, fc.c.propNameConst(m.Key))
	fc.e.PatchTarget(jArgs, fc.here())
	if r := fc.compileExpr(n.Args[0]); r != base+2 {
		fc.c.bail("%s on a regexp literal: argument register mismatch", m.Key)
	}
	jCall := fc.e.Emit(bytecode.OpJumpIfNotNullish, 0, this, 0)
	// The call's position goes on REGEXPLIT* too (compileExprAt marks only the LAST call-shaped
	// instruction, the CALL below): a frame suspended or throwing inside it reports the call.
	fc.markPos(fc.e.Len(), n.Pos)
	fc.e.Emit(op, base, pat, flags)
	jEnd := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
	fc.e.PatchTarget(jCall, fc.here())
	fc.e.Emit(bytecode.OpCall, base, base, 1)
	fc.e.PatchTarget(jEnd, fc.here())
	fc.popTo(base + 1)
	return base
}
