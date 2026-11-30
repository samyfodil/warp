package compiler

import "github.com/samyfodil/warp/internal/ast"

// deadArmFinder looks for what compiling a statement or expression would do beyond emitting code that
// never runs: raise an early error (an unmatched break or continue, a duplicate lexical name in a loop
// head), or register a nested function, class, suspension point or disposal scope. A tree without any
// of them can be left out of a function whose branch is decided at compile time.
type deadArmFinder struct{ found bool }

func (f *deadArmFinder) VisitString(string) {}

func (f *deadArmFinder) VisitNode(n any) {
	if n == nil || f.found {
		return
	}
	switch n.(type) {
	case *ast.BreakStmt, *ast.ContinueStmt, *ast.LabeledStmt,
		*ast.ForStmt, *ast.ForInStmt, *ast.ForOfStmt, *ast.UsingDecl,
		*ast.FuncDecl, *ast.FuncLit, *ast.ClassDecl, *ast.ClassExpr,
		*ast.YieldExpr, *ast.AwaitExpr:
		f.found = true
		return
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(f)
	}
}

// skippable reports whether n, which no execution reaches, may be left uncompiled.
func skippable(n any) bool {
	if n == nil {
		return true
	}
	f := &deadArmFinder{}
	f.VisitNode(n)
	return !f.found
}

// skippableStmt is skippable for a statement in a list: a function declaration emits nothing where it
// stands (it was created at the entry of its scope), so it never keeps unreachable code alive.
func skippableStmt(st ast.Stmt) bool {
	if _, ok := st.(*ast.FuncDecl); ok {
		return true
	}
	return skippable(st)
}

// endsBlock reports whether st always transfers control away, so nothing after it in its list runs.
func endsBlock(st ast.Stmt) bool {
	switch st.(type) {
	case *ast.ReturnStmt, *ast.ThrowStmt, *ast.BreakStmt, *ast.ContinueStmt:
		return true
	}
	return false
}
