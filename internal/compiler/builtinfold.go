package compiler

import (
	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
)

// enableBuiltinFold gates the BUILTIN FOLD TABLE's compiler half: whether a matching member call
// emits OpBuiltinFold at all (internal/bytecode/builtinfold.go is the table; internal/js/runtime runs the
// bytecode arm; internal/compile emits the inline arm).
//
// OFF IS BYTE-IDENTICAL TO A TREE WITHOUT THE FEATURE: the knob gates EMISSION, so with it off no
// artifact contains the op and every shape's emitted code is unchanged (which makes ZZ_CODEFP and
// `ZZ_KNOB=builtinfold TestZZKnobDiff` real screens).
var enableBuiltinFold = true

// SetBuiltinFoldForTest is the A/B knob for the whole fold table (ZZ_KNOB=builtinfold).
func SetBuiltinFoldForTest(v bool) (restore func()) {
	old := enableBuiltinFold
	enableBuiltinFold = v
	return func() { enableBuiltinFold = old }
}

// BuiltinFoldEnabled reports the gate's state (for probes and tier tests).
func BuiltinFoldEnabled() bool { return enableBuiltinFold }

// builtinFoldSite reports the fold row a call expression matches, or false. It is the ONE static
// shape test for the whole table, and it is exactly the shape compileNsMethod1 already serves for
// push/charCodeAt: a NON-OPTIONAL call whose callee is a NON-COMPUTED, NON-OPTIONAL member whose
// key and argument count match a row, with no spread argument.
//
// There is deliberately NO static check on the receiver — it is an arbitrary expression, and ALL
// soundness lives in the op's run-time guard chain (the intrinsic identity of the RESOLVED method
// first), which defers to the real call on any miss. A computed (`o[k]()`), optional (`o?.m()`),
// spread (`o.m(...a)`) or wrong-arity call simply compiles as an ordinary call, as does a
// `super.m()` (a SuperMemberExpr, never an ast.MemberExpr).
func builtinFoldSite(n *ast.CallExpr) (m *ast.MemberExpr, id int, ok bool) {
	if !enableBuiltinFold || n.Optional {
		return nil, 0, false
	}
	m, isMember := n.Callee.(*ast.MemberExpr)
	if !isMember || m.Computed || m.Optional {
		return nil, 0, false
	}
	id, ok = bytecode.BuiltinFoldFor(m.Key, len(n.Args))
	if !ok {
		return nil, 0, false
	}
	for _, a := range n.Args {
		if _, spread := a.(*ast.SpreadExpr); spread {
			return nil, 0, false
		}
	}
	return m, id, true
}

// compileBuiltinFold emits a fold-table row's call as OpBuiltinFold(dst=base, base, id) over the
// ordinary method-call FRAME [this=R[base], fn=R[base+1], args…=R[base+2…]] — the N-argument
// generalization of compileNsMethod1, and the ONE emit path the whole table shares.
//
// The receiver, the method GET (a normal inline-IC OpGetProp, so it benefits from the proto ext-slot
// IC like any other inherited read) and every argument evaluate in SOURCE ORDER, exactly as an
// ordinary member call would. The op reads base..base+1+argc before writing base; the result folds
// onto base and top == base+1.
func (fc *funcCompiler) compileBuiltinFold(m *ast.MemberExpr, args []ast.Expr, id int) uint16 {
	base := fc.top
	this := fc.compileExpr(m.Obj) // receiver → base (this)
	if this != base {
		fc.c.bail("%s fold: receiver register mismatch", m.Key)
	}
	fn := fc.pushTemp() // base+1
	// fn = recv.<method>: the METHOD-GUARD PROBE when the registry has a row for this fold's
	// (holder, method) pair, the ordinary inline-IC GET otherwise. Either way `fn` holds the
	// resolved method and the op's guard 0 re-checks its identity.
	mgRow, hasMG := bytecode.MethodGuardForFold(id)
	fc.emitMethodResolve(fn, this, m.Key, mgRow, hasMG)
	for i, a := range args {
		if r := fc.compileExpr(a); r != base+2+uint16(i) {
			fc.c.bail("%s fold: argument %d register mismatch", m.Key, i)
		}
	}
	fc.e.Emit(bytecode.OpBuiltinFold, base, base, uint16(id))
	fc.popTo(base + 1)
	return base
}
