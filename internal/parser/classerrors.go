package parser

import (
	"fmt"

	"github.com/samyfodil/warp/internal/ast"
)

// checkClassErrors enforces class-body static (early) semantics over a translated ClassExpr:
//
//   - the constructor must be a plain method (a get/set/generator/async method named
//     "constructor" is illegal; a plain one is already collapsed into HasCtor by the bridge);
//   - no static class element may be named "prototype";
//   - no class element may have the private name "#constructor", and an instance field may not
//     be named "constructor";
//   - private names must be unique (a get/set accessor pair sharing a name is allowed);
//   - a field initializer may not contain `arguments` or a `super(...)` call;
//   - a static block may not contain `arguments` (ContainsArguments) or a `return` (its body is
//     parsed [~Return]).
//
// These are all SyntaxErrors the lenient parser otherwise accepts.
func checkClassErrors(ce *ast.ClassExpr) error {
	// Private-name kinds seen so far, to detect duplicates. Bits: 1 = field/method, 2 = get, 4 = set,
	// 8 = static (a get/set pair must agree on it).
	// Pre-sized from an exact count: a class body can have thousands of private members.
	privCount := 0
	for i := range ce.Methods {
		if ce.Methods[i].Private {
			privCount++
		}
	}
	for i := range ce.Fields {
		if ce.Fields[i].Private {
			privCount++
		}
	}
	priv := make(map[string]int, privCount)
	addPriv := func(name string, bit int, static bool) error {
		cur := priv[name]
		// A duplicate is: any plain field/method clashing with anything, the same accessor half
		// twice, or the halves of a pair differing in staticness. get+set (2|4) is the only legal pair.
		if cur&1 != 0 || bit == 1 && cur != 0 || cur&bit != 0 || cur != 0 && (cur&8 != 0) != static {
			return fmt.Errorf("SyntaxError: duplicate private name #%s in class", name)
		}
		if static {
			bit |= 8
		}
		priv[name] = cur | bit
		return nil
	}

	for i := range ce.Methods {
		m := &ce.Methods[i]
		if m.Private {
			if m.Name == "constructor" {
				return fmt.Errorf("SyntaxError: classes may not declare a private member named '#constructor'")
			}
			bit := 1
			if m.Kind == "get" {
				bit = 2
			} else if m.Kind == "set" {
				bit = 4
			}
			if err := addPriv(m.Name, bit, m.Static); err != nil {
				return err
			}
			continue
		}
		if m.Computed {
			continue
		}
		if m.Static && m.Name == "prototype" {
			return fmt.Errorf("SyntaxError: a class may not have a static method or accessor named 'prototype'")
		}
		// A non-static method named "constructor" reaching here is an accessor/generator/async
		// (a plain one was collapsed into the real constructor).
		if !m.Static && m.Name == "constructor" {
			return fmt.Errorf("SyntaxError: class constructor may not be an accessor, generator, or async method")
		}
	}

	for i := range ce.Fields {
		f := &ce.Fields[i]
		if f.Block != nil { // static block
			// ClassStaticBlockBody early errors: "It is a Syntax Error if ContainsArguments of
			// ClassStaticBlockStatementList is true."
			if stmtsContainArguments(f.Block) {
				return fmt.Errorf("SyntaxError: a class static block may not contain 'arguments'")
			}
			// The body is ClassStaticBlockStatementList : StatementList[~Yield, +Await, ~Return]opt —
			// a ReturnStatement needs [+Return], so `return` is a Syntax Error.
			if stmtsContainReturn(f.Block) {
				return fmt.Errorf("SyntaxError: 'return' is not allowed in a class static block")
			}
			continue
		}
		if f.Private {
			if f.Name == "constructor" {
				return fmt.Errorf("SyntaxError: classes may not declare a private field named '#constructor'")
			}
			if err := addPriv(f.Name, 1, f.Static); err != nil {
				return err
			}
		} else if !f.Computed {
			if f.Static && f.Name == "prototype" {
				return fmt.Errorf("SyntaxError: a class may not have a static field named 'prototype'")
			}
			if !f.Static && f.Name == "constructor" {
				return fmt.Errorf("SyntaxError: classes may not have a field named 'constructor'")
			}
		}
		// A field initializer is not a function scope: it may not reference `arguments`. (A
		// `super(...)` there is checkSuperContext's.)
		if f.Init != nil && exprContainsArguments(f.Init) {
			return fmt.Errorf("SyntaxError: a class field initializer may not contain 'arguments'")
		}
	}
	return nil
}

// isArgumentsRef matches a reference to the identifier `arguments`.
func isArgumentsRef(n ast.Expr) bool { id, ok := n.(*ast.Ident); return ok && id.Name == "arguments" }

// isReturnStmt matches a `return` statement (with or without a value).
func isReturnStmt(s ast.Stmt) bool { _, ok := s.(*ast.ReturnStmt); return ok }

// exprContainsArguments reports whether e references `arguments` outside any nested non-arrow
// function or class (which establish their own `arguments`). Arrows are transparent to it.
func exprContainsArguments(e ast.Expr) bool {
	return walkFind(e, nil, isArgumentsRef, nil, enterArrows)
}

// stmtsContainArguments is exprContainsArguments over a statement list — ContainsArguments of a
// class static block's ClassStaticBlockStatementList.
func stmtsContainArguments(body []ast.Stmt) bool {
	return walkFind(nil, body, isArgumentsRef, nil, enterArrows)
}

// stmtsContainReturn reports whether a statement list contains a `return` that BINDS to it — i.e.
// one not enclosed in a nested function. Unlike the search above, an arrow is opaque here:
// `return` binds to the nearest function of any kind, so `static { (() => { return 1 })() }` is
// perfectly legal and only a `return` in the block's own statements is the early error.
func stmtsContainReturn(body []ast.Stmt) bool {
	return walkFind(nil, body, nil, isReturnStmt, enterNoFns)
}

// fnDescent says which nested FUNCTION boundaries an early-error walk treats as transparent. A
// nested class is opaque under both: it establishes its own super/arguments/return context.
type fnDescent int

const (
	// enterNoFns enters no function body at all — the boundary a `return` binds to.
	enterNoFns fnDescent = iota
	// enterArrows enters arrows only — the boundary `arguments` resolves through (an arrow inherits
	// it from the enclosing scope; an ordinary function binds its own).
	enterArrows
)

// walkFind walks seedExpr (or seedStmts) looking for a node matching epred (an expression) or spred
// (a statement); either may be nil. descend selects which nested function bodies are walked.
func walkFind(seedExpr ast.Expr, seedStmts []ast.Stmt, epred func(ast.Expr) bool, spred func(ast.Stmt) bool, descend fnDescent) bool {
	found := false
	var we func(ast.Expr)
	var ws func(ast.Stmt)
	we = func(x ast.Expr) {
		if x == nil || found {
			return
		}
		if epred != nil && epred(x) {
			found = true
			return
		}
		switch n := x.(type) {
		case *ast.FuncLit:
			if n.IsArrow && descend == enterArrows {
				for _, p := range n.Params {
					we(p.Default)
				}
				for _, s := range n.Body {
					ws(s)
				}
			}
		case *ast.ClassExpr:
			// A nested class has its own constructor/super context; only its heritage and computed
			// keys are the enclosing text.
			we(n.Super)
			for i := range n.Methods {
				we(n.Methods[i].KeyExpr)
			}
			for i := range n.Fields {
				we(n.Fields[i].KeyExpr)
			}
		case *ast.BinaryExpr:
			we(n.Left)
			we(n.Right)
		case *ast.UnaryExpr:
			we(n.X)
		case *ast.CondExpr:
			we(n.Cond)
			we(n.Then)
			we(n.Else)
		case *ast.CallExpr:
			we(n.Callee)
			for _, a := range n.Args {
				we(a)
			}
		case *ast.NewExpr:
			we(n.Callee)
			for _, a := range n.Args {
				we(a)
			}
		case *ast.SuperCallExpr:
			for _, a := range n.Args {
				we(a)
			}
		case *ast.MemberExpr:
			we(n.Obj)
			we(n.KeyExpr)
		case *ast.MemberAssignExpr:
			we(n.Obj)
			we(n.KeyExpr)
			we(n.Value)
		case *ast.AssignExpr:
			we(n.Value)
		case *ast.CompoundMemberAssign:
			we(n.Obj)
			we(n.KeyExpr)
			we(n.Value)
		case *ast.SeqExpr:
			for _, x := range n.Exprs {
				we(x)
			}
		case *ast.SpreadExpr:
			we(n.X)
		case *ast.ObjectLit:
			for _, p := range n.Props {
				we(p.KeyExpr)
				we(p.Value)
			}
		case *ast.ArrayLit:
			for _, el := range n.Elems {
				we(el)
			}
		case *ast.OptChainExpr:
			we(n.Expr)
		case *ast.AwaitExpr:
			we(n.Arg)
		case *ast.YieldExpr:
			we(n.Arg)
		case *ast.TaggedTemplateExpr:
			we(n.Tag)
			for _, x := range n.Exprs {
				we(x)
			}
		case *ast.SuperMemberExpr:
			we(n.KeyExpr)
		case *ast.SuperMemberCompound:
			we(n.KeyExpr)
			we(n.Value)
		case *ast.SuperMemberUpdate:
			we(n.KeyExpr)
		}
	}
	ws = func(s ast.Stmt) {
		if s == nil || found {
			return
		}
		if spred != nil && spred(s) {
			found = true
			return
		}
		switch n := s.(type) {
		case *ast.ExprStmt:
			we(n.X)
		case *ast.ReturnStmt:
			we(n.Value)
		case *ast.ThrowStmt:
			we(n.Value)
		case *ast.VarDecl:
			for _, b := range n.Bindings {
				we(b.Init)
			}
		case *ast.UsingDecl:
			for _, b := range n.Bindings {
				we(b.Init)
			}
		case *ast.BlockStmt:
			for _, x := range n.Body {
				ws(x)
			}
		case *ast.IfStmt:
			we(n.Cond)
			ws(n.Then)
			ws(n.Else)
		case *ast.WhileStmt:
			we(n.Cond)
			ws(n.Body)
		case *ast.DoWhileStmt:
			ws(n.Body)
			we(n.Cond)
		case *ast.ForStmt:
			ws(n.Init)
			we(n.Test)
			we(n.Update)
			ws(n.Body)
		case *ast.ForOfStmt:
			we(n.Source)
			ws(n.Body)
		case *ast.ForInStmt:
			we(n.Source)
			ws(n.Body)
		case *ast.SwitchStmt:
			we(n.Disc)
			for _, c := range n.Cases {
				we(c.Test)
				for _, x := range c.Body {
					ws(x)
				}
			}
		case *ast.TryStmt:
			for _, x := range n.Body {
				ws(x)
			}
			for _, x := range n.CatchBody {
				ws(x)
			}
			for _, x := range n.Finally {
				ws(x)
			}
		case *ast.LabeledStmt:
			ws(n.Body)
		case *ast.WithStmt:
			we(n.Obj)
			ws(n.Body)
		case *ast.ClassDecl:
			we(n.Class)
		}
	}
	if seedExpr != nil {
		we(seedExpr)
	}
	for _, s := range seedStmts {
		ws(s)
	}
	return found
}
