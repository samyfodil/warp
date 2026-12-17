package compiler

import (
	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
)

// enableMethodGuard gates the method-guard probe's compiler half: whether a fold site emits
// OpMethodGuard ahead of its method GET (internal/bytecode/methodguard.go is the registry,
// internal/js/runtime runs the bytecode arm, internal/compile emits the inline probe).
// Off is byte-identical to a tree without the feature: the knob gates emission, so no artifact
// contains the op and every fold site emits the plain `GETPROP fn,this,"m"`.
var enableMethodGuard = true

// SetMethodGuardForTest is the A/B knob for the whole registry (ZZ_KNOB=methodguard).
func SetMethodGuardForTest(v bool) (restore func()) {
	old := enableMethodGuard
	enableMethodGuard = v
	return func() { enableMethodGuard = old }
}

// MethodGuardEnabled reports the gate's state (for probes and tier tests).
func MethodGuardEnabled() bool { return enableMethodGuard }

// emitMethodResolve emits `fn = this.<key>` for a fold site, into the method-call frame the fold op
// then reads. Every fold family funnels through it.
//
// Without a registry row (or with the knob off) it emits the plain read:
//
//	GETPROP fn, this, "<key>"        ← a normal inline-IC read, proto ext-slot IC and all
//
// With one it emits the probe first and SKIPS that read when the probe proved the answer:
//
//	METHODGUARD      fn, this, <row>  ← fn = %Holder.key% if provable, else undefined
//	JUMPIFNOTNULLISH -> L, fn         ← provable: fn is already the method
//	GETPROP          fn, this, "<key>"  ← the real [[Get]]
//	L:
//
// Spec order is preserved: the probe stands in for the [[Get]], runs no user code, reads no accessor
// and cannot throw, and a probe that cannot prove the answer performs the real [[Get]] where it was.
// The fold op still ref-compares `fn` against its own registered intrinsic, so a monkeypatched method,
// a Proxy receiver, a subclass and a second realm behave as without the probe.
func (fc *funcCompiler) emitMethodResolve(fn, this uint16, m *ast.MemberExpr, row int, hasRow bool) {
	if !enableMethodGuard || !hasRow {
		fc.emitMethodGet(fn, this, m)
		return
	}
	fc.e.Emit(bytecode.OpMethodGuard, fn, this, uint16(row))
	jFast := fc.e.Emit(bytecode.OpJumpIfNotNullish, 0, fn, 0)
	fc.emitMethodGet(fn, this, m)
	fc.e.PatchTarget(jFast, fc.here())
}

// emitMethodGet is fn = this.<m.Key>, the method a call of m reads. The read is at m's property
// name, as V8's is: reading it from null or undefined, or a getter's frame, points there, not at
// whatever came before. The position stays for the arguments' code that has none of its own (an
// import()), as V8's table gives such code the last position before it.
func (fc *funcCompiler) emitMethodGet(fn, this uint16, m *ast.MemberExpr) {
	fc.markPos(fc.e.Len(), m.Pos)
	fc.e.Emit(bytecode.OpGetProp, fn, this, fc.c.propNameConst(m.Key))
}

// emitMethodIndex is emitMethodGet for a computed member, fn = this[R[key]].
func (fc *funcCompiler) emitMethodIndex(fn, this, key uint16, m *ast.MemberExpr) {
	fc.markPos(fc.e.Len(), m.Pos)
	fc.e.Emit(bytecode.OpGetIndex, fn, this, key)
}

// methodGuardRowForOp is the registry lookup for a fold OPCODE — see bytecode.MethodGuardForOp.
// Split out so a caller reads as one line.
func methodGuardRowForOp(op bytecode.Op) (int, bool) { return bytecode.MethodGuardForOp(op) }
