package compiler

import (
	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
)

// FACTORY SCALAR REPLACEMENT: `var o = mk(a, b)` where mk is a spliced local (splicelocal.go) whose
// body ends in its only `return <clean literal>` is scalar-replaced exactly like `var o = {...}`.
//
//	function mk(a, b){ return {x: a, y: b}; }
//	for (...) { var o = mk(i, i + 1); keep = o; s = s + o.x + o.y; }
//
// The splice already inlines mk's body at the call, so the call compiles to: the arguments into
// fresh temps, mk's statements with its parameters bound to them, and the literal's birth into the
// result slot, which the declaration then stores into o. Here the declaration hands the splice o's
// field slots instead, and the redirected `return` (compileStmt's ReturnStmt arm) writes each
// property value into its slot where the literal would have been built. No object exists.
//
// SOUNDNESS is markSRALocals' argument with the literal one call away:
//
//   - The object is fresh and the return value is its only reference: the literal is the operand of
//     the body's one return, so nothing in the body can hold it (the property values are evaluated
//     before the object exists), and the value goes nowhere but the declaration.
//   - Every reference to o is checked by the unchanged counting invariant, dominance, capture and
//     layout gates; the layout's key set is the returned literal's.
//   - Evaluation order is the splice's: arguments left to right, the body's statements, then the
//     literal's property values in source order (compileSRAFields, the same code the literal
//     declaration runs). Only the object birth is gone.
//   - The callee must be spliced at this call: fc.spliceLocals names it, so every call of it is
//     inlined (a marked FuncLit has no closure to call). Nested splices and IIFEs are refused (their
//     own returns would sit inside the body), so the redirected return is the body's last statement
//     and reaching it means falling off the end: no jump is emitted for it.
var enableFactorySRA = true

// SetFactorySRAForTest is the ablation knob for factory scalar replacement.
func SetFactorySRAForTest(v bool) (restore func()) {
	old := enableFactorySRA
	enableFactorySRA = v
	return func() { enableFactorySRA = old }
}

// spliceSRA is the target of a factory splice's redirected return: the returned literal (matched by
// pointer) and the declaration's field slots.
type spliceSRA struct {
	lit ast.Expr
	sr  *sraObject
}

// sraFactoryLit returns the literal si's body returns when si is a factory: no nested splice or
// IIFE, the last statement `return <clean object/array literal>`, and no other return anywhere in
// the body.
func sraFactoryLit(si *spliceInfo) (ast.Expr, bool) {
	if !enableFactorySRA || si == nil || len(si.nested) > 0 || len(si.iifes) > 0 || len(si.fn.Body) == 0 {
		return nil, false
	}
	ret, ok := si.fn.Body[len(si.fn.Body)-1].(*ast.ReturnStmt)
	if !ok || ret.Value == nil {
		return nil, false
	}
	lit, ok := cleanSRALiteral(ret.Value)
	if !ok {
		return nil, false
	}
	rc := &returnCounter{}
	for _, s := range si.fn.Body {
		rc.VisitNode(s)
	}
	if rc.n != 1 {
		return nil, false
	}
	return lit, true
}

// returnCounter counts ReturnStmt nodes in a subtree. A spliceable factory body holds no nested
// function (sraFactoryLit refuses nested splices and IIFEs, and spliceableFuncLit any other), so
// every return it finds is the body's own.
type returnCounter struct{ n int }

func (c *returnCounter) VisitString(string) {}
func (c *returnCounter) VisitNode(n any) {
	if n == nil {
		return
	}
	if _, ok := n.(*ast.ReturnStmt); ok {
		c.n++
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(c)
	}
}

// sraFactories maps each spliced local of this function that is a factory to its returned literal.
func (fc *funcCompiler) sraFactories() map[string]ast.Expr {
	var out map[string]ast.Expr
	for name, si := range fc.spliceLocals {
		if lit, ok := sraFactoryLit(si); ok {
			if out == nil {
				out = map[string]ast.Expr{}
			}
			out[name] = lit
		}
	}
	return out
}

// syntacticFactories is sraFactories for a body that is not this function's own code yet (sraWouldFold
// predicting a splice's SRA loss): each top-level `var/let/const c = <FuncLit>` whose function is
// factory-shaped. It does not know which of them the splice will mark, which only makes the
// prediction decline more splices.
func syntacticFactories(body []ast.Stmt) map[string]ast.Expr {
	if !enableFactorySRA {
		return nil
	}
	var out map[string]ast.Expr
	for _, st := range body {
		vd, ok := st.(*ast.VarDecl)
		if !ok {
			continue
		}
		for i := range vd.Bindings {
			ip, ok := vd.Bindings[i].Target.(*ast.IdentPat)
			fn, isFn := vd.Bindings[i].Init.(*ast.FuncLit)
			if !ok || !isFn {
				continue
			}
			if lit, ok := sraFactoryLit(&spliceInfo{fn: fn}); ok {
				if out == nil {
					out = map[string]ast.Expr{}
				}
				out[ip.Name] = lit
			}
		}
	}
	return out
}

// factoryInit reports whether init is a plain call of a factory (non-optional, no spread) and
// returns it with the factory's literal.
func (sc *sraScanner) factoryInit(init ast.Expr) (*ast.CallExpr, ast.Expr, bool) {
	call, ok := init.(*ast.CallExpr)
	if !ok || len(sc.factories) == 0 || call.Optional || hasSpreadArg(call.Args) {
		return nil, nil, false
	}
	id, ok := call.Callee.(*ast.Ident)
	if !ok {
		return nil, nil, false
	}
	lit, ok := sc.factories[id.Name]
	return call, lit, ok
}

// compileSRAFactoryDecl compiles `o = mk(args)` for a scalar-replaced o: compileSplicedCall with the
// result slot replaced by o's field slots.
func (fc *funcCompiler) compileSRAFactoryDecl(sr *sraObject, call *ast.CallExpr) {
	id := call.Callee.(*ast.Ident)
	si := fc.spliceLocals[id.Name]
	lit, ok := sraFactoryLit(si)
	if !ok || !spliceArityOK(si.fn, si.params, len(call.Args)) {
		panic("compiler: a factory-replaced declaration lost its factory")
	}
	mark := fc.top
	// The result slot is never written (the one return writes the field slots), so it reserves
	// nothing: the arguments start at the current top.
	resultSlot := fc.top
	argBase := fc.top
	for _, arg := range call.Args {
		fc.compileExpr(arg)
	}
	fc.spliceSRANext = &spliceSRA{lit: lit, sr: sr}
	fc.spliceBody(si, resultSlot, argBase, len(call.Args))
	fc.popTo(mark)
}

// compileSRAFields evaluates a clean literal's values, in source order, into a scalar-replaced
// object's field slots. Duplicate object keys share a slot (last write wins, all values run).
func (fc *funcCompiler) compileSRAFields(sr *sraObject, init ast.Expr) {
	switch lit := init.(type) {
	case *ast.ObjectLit:
		for _, p := range lit.Props {
			mark := fc.top
			rv := fc.compileNamedExpr(p.Value, p.Key) // { k: function(){} } → k.name === "k"
			fc.e.Emit(bytecode.OpMov, sr.fieldSlot[p.Key], rv, 0)
			fc.popTo(mark)
		}
	case *ast.ArrayLit:
		for i, el := range lit.Elems {
			mark := fc.top
			rv := fc.compileExpr(el)
			fc.e.Emit(bytecode.OpMov, sr.idxSlot[i], rv, 0)
			fc.popTo(mark)
		}
		if sr.hasLen {
			fc.emitLoadNumber(sr.lenSlot, float64(len(lit.Elems)))
		}
	}
}
