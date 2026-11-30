package compiler

import "github.com/samyfodil/warp/internal/ast"

// hasTopLevelAwait reports whether a module body contains a top-level `await` — an `await` expression,
// a `for await (… of …)` loop, or an `await using` declaration — that is NOT inside a nested function
// or class (those have their own async context). When true, the module's <main> is compiled as an async
// function (top-level await): its body can suspend, and module evaluation returns a promise. Like
// bodyUsesSuper it does not descend into nested function/arrow/class bodies, which is exactly right here
// — a top-level await is by definition not within one. A missed exotic position degrades to a clean
// runtime error (OpYield in a non-async frame), never a crash.
func hasTopLevelAwait(body []ast.Stmt) bool {
	for _, s := range body {
		if stmtHasAwait(s) {
			return true
		}
	}
	return false
}

func stmtHasAwait(s ast.Stmt) bool {
	switch n := s.(type) {
	case *ast.ExprStmt:
		return exprHasAwait(n.X)
	case *ast.VarDecl:
		for _, b := range n.Bindings {
			if b.Init != nil && exprHasAwait(b.Init) {
				return true
			}
		}
	case *ast.UsingDecl:
		if n.Await {
			return true // `await using`
		}
		for _, b := range n.Bindings {
			if b.Init != nil && exprHasAwait(b.Init) {
				return true
			}
		}
	case *ast.BlockStmt:
		return hasTopLevelAwait(n.Body)
	case *ast.ClassDecl:
		return classOuterHasAwait(n.Class)
	case *ast.ExportDecl:
		// `export <decl>` / `export default <expr>` — the wrapped declaration / default expression is
		// evaluated at module top level, so a top-level await inside it counts (e.g. `export default
		// await x`, `export class C extends (await B) {}`, `export var x = await y`).
		if n.Decl != nil && stmtHasAwait(n.Decl) {
			return true
		}
		return n.Default != nil && exprHasAwait(n.Default)
	case *ast.IfStmt:
		return exprHasAwait(n.Cond) || stmtHasAwait(n.Then) || (n.Else != nil && stmtHasAwait(n.Else))
	case *ast.ReturnStmt:
		return n.Value != nil && exprHasAwait(n.Value)
	case *ast.ThrowStmt:
		return exprHasAwait(n.Value)
	case *ast.ForStmt:
		return (n.Init != nil && stmtHasAwait(n.Init)) ||
			(n.Test != nil && exprHasAwait(n.Test)) ||
			(n.Update != nil && exprHasAwait(n.Update)) ||
			stmtHasAwait(n.Body)
	case *ast.ForInStmt:
		return exprHasAwait(n.Source) || stmtHasAwait(n.Body)
	case *ast.ForOfStmt:
		// `for await (… of …)` awaits every step; `for (await using x of …)` awaits each iteration's
		// AsyncDispose even though no `await` expression appears in the head. Both make the module
		// body suspendable — miss the second and the disposal's OpYield is emitted into a <main>
		// that was never marked as one ("yield outside a generator").
		return n.Await || n.Kind == "await using" || exprHasAwait(n.Source) || stmtHasAwait(n.Body)
	case *ast.WhileStmt:
		return exprHasAwait(n.Cond) || stmtHasAwait(n.Body)
	case *ast.DoWhileStmt:
		return exprHasAwait(n.Cond) || stmtHasAwait(n.Body)
	case *ast.LabeledStmt:
		return stmtHasAwait(n.Body)
	case *ast.WithStmt:
		return exprHasAwait(n.Obj) || stmtHasAwait(n.Body)
	case *ast.SwitchStmt:
		if exprHasAwait(n.Disc) {
			return true
		}
		for _, cs := range n.Cases {
			if cs.Test != nil && exprHasAwait(cs.Test) {
				return true
			}
			if hasTopLevelAwait(cs.Body) {
				return true
			}
		}
		return false
	case *ast.TryStmt:
		return hasTopLevelAwait(n.Body) || hasTopLevelAwait(n.CatchBody) || hasTopLevelAwait(n.Finally)
	}
	return false
}

func exprHasAwait(e ast.Expr) bool {
	switch n := e.(type) {
	case *ast.AwaitExpr:
		return true
	case *ast.ClassExpr:
		return classOuterHasAwait(n)
	case *ast.BinaryExpr:
		return exprHasAwait(n.Left) || exprHasAwait(n.Right)
	case *ast.AssignExpr:
		return exprHasAwait(n.Value)
	case *ast.DestructureAssign:
		return exprHasAwait(n.Value)
	case *ast.CallExpr:
		return exprHasAwait(n.Callee) || anyExprHasAwait(n.Args)
	case *ast.NewExpr:
		return exprHasAwait(n.Callee) || anyExprHasAwait(n.Args)
	case *ast.SeqExpr:
		return anyExprHasAwait(n.Exprs)
	case *ast.SpreadExpr:
		return exprHasAwait(n.X)
	case *ast.ImportCall:
		return exprHasAwait(n.Arg) || (n.Options != nil && exprHasAwait(n.Options))
	case *ast.UnaryExpr:
		return exprHasAwait(n.X)
	case *ast.UpdateExpr:
		return (n.Target != nil && exprHasAwait(n.Target)) || (n.PrivTarget != nil && exprHasAwait(n.PrivTarget))
	case *ast.MemberExpr:
		return exprHasAwait(n.Obj) || (n.Computed && exprHasAwait(n.KeyExpr))
	case *ast.MemberAssignExpr:
		return exprHasAwait(n.Obj) || (n.Computed && exprHasAwait(n.KeyExpr)) || exprHasAwait(n.Value)
	case *ast.CompoundMemberAssign:
		return exprHasAwait(n.Obj) || (n.Computed && exprHasAwait(n.KeyExpr)) || exprHasAwait(n.Value)
	case *ast.CondExpr:
		return exprHasAwait(n.Cond) || exprHasAwait(n.Then) || exprHasAwait(n.Else)
	case *ast.OptChainExpr:
		return exprHasAwait(n.Expr)
	case *ast.TaggedTemplateExpr:
		return exprHasAwait(n.Tag) || anyExprHasAwait(n.Exprs)
	case *ast.ObjectLit:
		for _, p := range n.Props {
			if (p.Computed && exprHasAwait(p.KeyExpr)) || (p.Value != nil && exprHasAwait(p.Value)) {
				return true
			}
		}
	case *ast.ArrayLit:
		for _, el := range n.Elems {
			if el != nil && exprHasAwait(el) {
				return true
			}
		}
	}
	return false
}

func anyExprHasAwait(es []ast.Expr) bool {
	for _, e := range es {
		if exprHasAwait(e) {
			return true
		}
	}
	return false
}

// classOuterHasAwait reports whether a class's ENCLOSING-scope-evaluated parts contain a top-level
// await: the heritage (`extends`) expression and any computed member keys (both evaluated where the
// class appears). Method / constructor / field-initializer / static-block bodies are nested async
// boundaries with their own context, so they are NOT scanned.
func classOuterHasAwait(ce *ast.ClassExpr) bool {
	if ce.Super != nil && exprHasAwait(ce.Super) {
		return true
	}
	for _, m := range ce.Methods {
		if m.Computed && m.KeyExpr != nil && exprHasAwait(m.KeyExpr) {
			return true
		}
	}
	for _, f := range ce.Fields {
		if f.Computed && f.KeyExpr != nil && exprHasAwait(f.KeyExpr) {
			return true
		}
	}
	return false
}
