package compiler

// The Map for-of fast path's compile-time half: which fast path a for-of gets. compiler.go's
// fastEligible desugar emits one guarded fast loop in front of the protocol desugar -- the array one
// (OpForOfFastGuard) or, for a source predicted to be a Map, the Map one (OpForOfMapGuard, then the
// table loop over OpMapIterNext / OpMapEntryKV; internal/js/runtime/forof_map.go carries the semantics).
//
// The prediction is not the proof. forOfSourceIsMapHint only picks which of two sound fast paths is
// emitted; the runtime guard licenses it, and a miss runs the unchanged protocol desugar, so a wrong
// prediction costs speed only. Emitting both for every for-of would put a third body copy and the Map
// guard chain on the array guard's miss edge, so only a source that is visibly a Map changes.
//
// The hint: the source is `new Map(...)` itself, or an identifier whose most recent write compiled so
// far in this function was `name = new Map(...)` (a var/let/const initializer or a plain assignment).
// Any other write to the name compiled after it clears the hint.

import "github.com/samyfodil/warp/internal/ast"

// enableMapForOf gates the Map fast path: off, every for-of gets the array one.
var enableMapForOf = true

// SetMapForOfForTest is the ablation knob for the Map for-of fast path (ZZ_KNOB=mapforof).
func SetMapForOfForTest(v bool) (restore func()) {
	old := enableMapForOf
	enableMapForOf = v
	return func() { enableMapForOf = old }
}

// isNewMapExpr reports whether e is syntactically `new Map(...)`.
func isNewMapExpr(e ast.Expr) bool {
	n, ok := e.(*ast.NewExpr)
	if !ok {
		return false
	}
	id, ok := n.Callee.(*ast.Ident)
	return ok && id.Name == "Map"
}

// noteMapWrite records a compiled write of init to name for forOfSourceIsMapHint.
func (fc *funcCompiler) noteMapWrite(name string, init ast.Expr) {
	if isNewMapExpr(init) {
		if fc.mapHint == nil {
			fc.mapHint = map[string]bool{}
		}
		fc.mapHint[name] = true
		return
	}
	if fc.mapHint != nil {
		delete(fc.mapHint, name)
	}
}

// forOfSourceIsMapHint reports whether a for-of over src should get the Map fast path; see the file
// comment for why this is a prediction and not a proof.
func (fc *funcCompiler) forOfSourceIsMapHint(src ast.Expr) bool {
	if !enableMapForOf {
		return false
	}
	if isNewMapExpr(src) {
		return true
	}
	id, ok := src.(*ast.Ident)
	return ok && fc.mapHint[id.Name]
}
