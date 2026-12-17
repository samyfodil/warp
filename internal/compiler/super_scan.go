package compiler

import "github.com/samyfodil/warp/internal/ast"

// bodyUsesSuper reports whether a function body references `super` — a SuperCallExpr (`super(...)`),
// SuperMemberExpr (`super.x`), or SuperMemberAssign (`super.x = v`). Like bodyUsesArguments it does
// NOT descend into nested function/arrow bodies (an arrow capturing the enclosing super is a closure
// refinement) and need only be accurate for the supported node set (anything else bails at compile).
// A UsesSuper function gets the extra call-frame metadata slots (running function value + new.target)
// the super opcodes read; a false positive only reserves unused slots.
func bodyUsesSuper(body []ast.Stmt) bool {
	for _, s := range body {
		if stmtUsesSuper(s) {
			return true
		}
	}
	return false
}

// usesSuperLexical reports whether a body references super (super.x / super[e] / super()) either
// directly or inside a nested ARROW (which inherits the surrounding super binding — super is lexical).
// Unlike bodyUsesSuper it descends into arrows, so a method whose only super use is in an arrow still
// gets a [[HomeObject]] (OpSetHome) and its funcObj slot (the arrow copies the home via OpInheritHome).
func usesSuperLexical(body []ast.Stmt) bool {
	prop, call, _, _ := evalLexicalUse(body)
	return prop || call
}

func stmtUsesSuper(s ast.Stmt) bool {
	switch n := s.(type) {
	case *ast.ExprStmt:
		return exprUsesSuper(n.X)
	case *ast.VarDecl:
		for _, b := range n.Bindings {
			if patUsesSuper(b.Target) || (b.Init != nil && exprUsesSuper(b.Init)) {
				return true
			}
		}
	case *ast.BlockStmt:
		return bodyUsesSuper(n.Body)
	case *ast.IfStmt:
		return exprUsesSuper(n.Cond) || stmtUsesSuper(n.Then) || (n.Else != nil && stmtUsesSuper(n.Else))
	case *ast.ReturnStmt:
		return n.Value != nil && exprUsesSuper(n.Value)
	case *ast.ThrowStmt:
		return exprUsesSuper(n.Value)
	case *ast.ForStmt:
		return (n.Init != nil && stmtUsesSuper(n.Init)) ||
			(n.Test != nil && exprUsesSuper(n.Test)) ||
			(n.Update != nil && exprUsesSuper(n.Update)) ||
			stmtUsesSuper(n.Body)
	case *ast.ForInStmt:
		return patUsesSuper(n.Pat) || exprUsesSuper(n.Source) || stmtUsesSuper(n.Body)
	case *ast.ForOfStmt:
		return patUsesSuper(n.Pat) || exprUsesSuper(n.Source) || stmtUsesSuper(n.Body)
	case *ast.WhileStmt:
		return exprUsesSuper(n.Cond) || stmtUsesSuper(n.Body)
	case *ast.DoWhileStmt:
		return exprUsesSuper(n.Cond) || stmtUsesSuper(n.Body)
	case *ast.LabeledStmt:
		return stmtUsesSuper(n.Body)
	case *ast.WithStmt:
		return exprUsesSuper(n.Obj) || stmtUsesSuper(n.Body)
	case *ast.SwitchStmt:
		if exprUsesSuper(n.Disc) {
			return true
		}
		for _, cs := range n.Cases {
			if cs.Test != nil && exprUsesSuper(cs.Test) {
				return true
			}
			if bodyUsesSuper(cs.Body) {
				return true
			}
		}
		return false
	case *ast.TryStmt:
		return bodyUsesSuper(n.Body) || bodyUsesSuper(n.CatchBody) || bodyUsesSuper(n.Finally)
	}
	return false
}

func exprUsesSuper(e ast.Expr) bool {
	switch n := e.(type) {
	case *ast.SuperCallExpr, *ast.SuperMemberExpr, *ast.SuperMemberAssign,
		*ast.SuperMemberCompound, *ast.SuperMemberUpdate:
		return true
	case *ast.BinaryExpr:
		return exprUsesSuper(n.Left) || exprUsesSuper(n.Right)
	case *ast.AssignExpr:
		return exprUsesSuper(n.Value)
	case *ast.DestructureAssign:
		return patUsesSuper(n.Target) || exprUsesSuper(n.Value)
	case *ast.CallExpr:
		return exprUsesSuper(n.Callee) || anyExprUsesSuper(n.Args)
	case *ast.NewExpr:
		return exprUsesSuper(n.Callee) || anyExprUsesSuper(n.Args)
	case *ast.SeqExpr:
		return anyExprUsesSuper(n.Exprs)
	case *ast.SpreadExpr:
		return exprUsesSuper(n.X)
	case *ast.UnaryExpr:
		return exprUsesSuper(n.X)
	case *ast.UpdateExpr:
		return (n.Target != nil && exprUsesSuper(n.Target)) || (n.PrivTarget != nil && exprUsesSuper(n.PrivTarget))
	case *ast.MemberExpr:
		return exprUsesSuper(n.Obj) || (n.Computed && exprUsesSuper(n.KeyExpr))
	case *ast.MemberAssignExpr:
		return exprUsesSuper(n.Obj) || (n.Computed && exprUsesSuper(n.KeyExpr)) || exprUsesSuper(n.Value)
	case *ast.CompoundMemberAssign:
		return exprUsesSuper(n.Obj) || (n.Computed && exprUsesSuper(n.KeyExpr)) || exprUsesSuper(n.Value)
	case *ast.PrivateMemberExpr:
		return exprUsesSuper(n.Obj)
	case *ast.PrivateInExpr:
		return exprUsesSuper(n.Obj)
	case *ast.PrivateMemberAssign:
		return exprUsesSuper(n.Obj) || exprUsesSuper(n.Value)
	case *ast.OptChainExpr:
		return exprUsesSuper(n.Expr)
	case *ast.ImportCall:
		return exprUsesSuper(n.Arg) || (n.Options != nil && exprUsesSuper(n.Options))
	case *ast.YieldExpr:
		return n.Arg != nil && exprUsesSuper(n.Arg)
	case *ast.AwaitExpr:
		return exprUsesSuper(n.Arg)
	case *ast.TaggedTemplateExpr:
		return exprUsesSuper(n.Tag) || anyExprUsesSuper(n.Exprs)
	case *ast.CondExpr:
		return exprUsesSuper(n.Cond) || exprUsesSuper(n.Then) || exprUsesSuper(n.Else)
	case *ast.ObjectLit:
		for _, p := range n.Props {
			if (p.Computed && exprUsesSuper(p.KeyExpr)) || (p.Value != nil && exprUsesSuper(p.Value)) {
				return true
			}
		}
	case *ast.ArrayLit:
		for _, el := range n.Elems {
			if el != nil && exprUsesSuper(el) {
				return true
			}
		}
	}
	return false
}

func anyExprUsesSuper(es []ast.Expr) bool {
	for _, e := range es {
		if exprUsesSuper(e) {
			return true
		}
	}
	return false
}

// patUsesSuper reports whether a destructuring PATTERN references super. An assignment pattern is not
// made only of names: a SuperMemberPat leaf (`[super.p] = v`) IS a super reference, and an ordinary
// member leaf or a default can hide one in its sub-expressions (`[o[super.k]] = v`, `[a = super.d] = v`).
// Missing these leaves the enclosing method without a [[HomeObject]], so the super opcodes read garbage.
func patUsesSuper(p ast.Pat) bool {
	switch n := p.(type) {
	case *ast.SuperMemberPat:
		return true
	case *ast.MemberPat:
		return n.Member != nil && (exprUsesSuper(n.Member.Obj) || (n.Member.Computed && exprUsesSuper(n.Member.KeyExpr)))
	case *ast.PrivateMemberPat:
		return exprUsesSuper(n.Obj)
	case *ast.ArrayPat:
		for _, el := range n.Elems {
			if patUsesSuper(el.Pat) || exprUsesSuper(el.Default) {
				return true
			}
		}
		return patUsesSuper(n.RestPat)
	case *ast.ObjectPat:
		for _, pr := range n.Props {
			if (pr.Computed && exprUsesSuper(pr.KeyExpr)) || patUsesSuper(pr.Value) || exprUsesSuper(pr.Default) {
				return true
			}
		}
		return patUsesSuper(n.RestPat)
	}
	return false
}

// evalLexicalUse scans a direct-eval program for `super` / `new.target` usage governed by the CALLER's
// context: a reference at the eval's top level — or inside a nested ARROW (which inherits the surrounding
// super / new.target binding) — is legal only when the calling function allows it. A nested non-arrow
// function/method or class establishes its own context, so the scan does not descend into one. Returns
// whether a super PROPERTY (super.x / super[e] / super.x = v), a super CALL (super(...)), and/or
// new.target, and/or an `arguments` reference appears in the governed region; the eval compiler turns a
// disallowed use into an early SyntaxError. Under-detection is sound (it only omits an error, never
// invents one), so the scan covers the common node set. `arguments` is governed the same way (lexical:
// an arrow inherits the binding, a non-arrow function establishes its own) — relevant inside a class
// field initializer eval, where there is no `arguments` binding.
func evalLexicalUse(body []ast.Stmt) (prop, call, newTarget, args bool) {
	s := lexicalUse(body)
	return s.prop, s.call, s.newTarget, s.args
}

// lexicalUse is evalLexicalUse with where each use is.
func lexicalUse(body []ast.Stmt) *superScan {
	s := &superScan{}
	s.stmts(body)
	return s
}

// evalLexicalUseParams is evalLexicalUse over a function's PARAMETER initializers instead of its body.
// A parameter default is part of the function's own lexical context — an arrow built there inherits its
// `this`, new.target and `arguments` — so a compileFunc decision that reserves a synthetic binding for a
// body arrow has to consider the parameter list on exactly the same terms.
func evalLexicalUseParams(params []ast.Param, restPat ast.Pat) (prop, call, newTarget, args bool) {
	s := &superScan{}
	for _, p := range params {
		s.expr(p.Default)
		s.pat(p.Pat)
	}
	s.pat(restPat)
	return s.prop, s.call, s.newTarget, s.args
}

// superScan is what a body uses of its function's lexical context, and where each is first used.
type superScan struct {
	prop, call, newTarget, args         bool
	propAt, callAt, newTargetAt, argsAt ast.Pos
}

func firstAt(at, pos ast.Pos) ast.Pos {
	if at == 0 {
		return pos
	}
	return at
}

func (s *superScan) stmts(ss []ast.Stmt) {
	for _, st := range ss {
		s.stmt(st)
	}
}

func (s *superScan) stmt(st ast.Stmt) {
	switch n := st.(type) {
	case *ast.ExprStmt:
		s.expr(n.X)
	case *ast.VarDecl:
		for _, b := range n.Bindings {
			s.pat(b.Target)
			s.expr(b.Init)
		}
	case *ast.UsingDecl:
		for _, b := range n.Bindings {
			s.expr(b.Init)
		}
	case *ast.BlockStmt:
		s.stmts(n.Body)
	case *ast.IfStmt:
		s.expr(n.Cond)
		s.stmt(n.Then)
		s.stmt(n.Else)
	case *ast.ReturnStmt:
		s.expr(n.Value)
	case *ast.ThrowStmt:
		s.expr(n.Value)
	case *ast.ForStmt:
		s.stmt(n.Init)
		s.expr(n.Test)
		s.expr(n.Update)
		s.stmt(n.Body)
	case *ast.ForInStmt:
		s.pat(n.Pat)
		s.expr(n.Source)
		s.stmt(n.Body)
	case *ast.ForOfStmt:
		s.pat(n.Pat)
		s.expr(n.Source)
		s.stmt(n.Body)
	case *ast.WhileStmt:
		s.expr(n.Cond)
		s.stmt(n.Body)
	case *ast.DoWhileStmt:
		s.expr(n.Cond)
		s.stmt(n.Body)
	case *ast.LabeledStmt:
		s.stmt(n.Body)
	case *ast.WithStmt:
		s.expr(n.Obj)
		s.stmt(n.Body)
	case *ast.SwitchStmt:
		s.expr(n.Disc)
		for _, cs := range n.Cases {
			s.expr(cs.Test)
			s.stmts(cs.Body)
		}
	case *ast.TryStmt:
		s.stmts(n.Body)
		s.stmts(n.CatchBody)
		s.stmts(n.Finally)
	}
}

func (s *superScan) expr(e ast.Expr) {
	switch n := e.(type) {
	case nil:
		return
	case *ast.Ident:
		if n.Name == "arguments" { // an `arguments` IdentifierReference (ContainsArguments inside an initializer)
			s.args, s.argsAt = true, firstAt(s.argsAt, n.Pos)
		}
	case *ast.SuperMemberExpr:
		s.prop, s.propAt = true, firstAt(s.propAt, n.SuperPos)
		if n.Computed {
			s.expr(n.KeyExpr)
		}
	case *ast.SuperMemberAssign:
		s.prop, s.propAt = true, firstAt(s.propAt, n.SuperPos)
		if n.Computed {
			s.expr(n.KeyExpr)
		}
		s.expr(n.Value)
	case *ast.SuperMemberCompound:
		s.prop, s.propAt = true, firstAt(s.propAt, n.SuperPos)
		if n.Computed {
			s.expr(n.KeyExpr)
		}
		s.expr(n.Value)
	case *ast.SuperMemberUpdate:
		s.prop, s.propAt = true, firstAt(s.propAt, n.SuperPos)
		if n.Computed {
			s.expr(n.KeyExpr)
		}
	case *ast.SuperCallExpr:
		s.call, s.callAt = true, firstAt(s.callAt, n.Pos)
		s.exprs(n.Args)
	case *ast.NewTargetExpr:
		s.newTarget, s.newTargetAt = true, firstAt(s.newTargetAt, n.Pos)
	case *ast.FuncLit:
		if n.IsArrow { // an arrow inherits the surrounding super context — descend; a non-arrow does not
			for _, p := range n.Params {
				s.expr(p.Default)
			}
			s.stmts(n.Body)
		}
	case *ast.CallExpr:
		s.expr(n.Callee)
		s.exprs(n.Args)
	case *ast.NewExpr:
		s.expr(n.Callee)
		s.exprs(n.Args)
	case *ast.BinaryExpr:
		s.expr(n.Left)
		s.expr(n.Right)
	case *ast.AssignExpr:
		s.expr(n.Value)
	case *ast.DestructureAssign:
		s.pat(n.Target)
		s.expr(n.Value)
	case *ast.MemberAssignExpr:
		s.expr(n.Obj)
		if n.Computed {
			s.expr(n.KeyExpr)
		}
		s.expr(n.Value)
	case *ast.CompoundMemberAssign:
		s.expr(n.Obj)
		if n.Computed {
			s.expr(n.KeyExpr)
		}
		s.expr(n.Value)
	case *ast.SeqExpr:
		s.exprs(n.Exprs)
	case *ast.SpreadExpr:
		s.expr(n.X)
	case *ast.UnaryExpr:
		s.expr(n.X)
	case *ast.UpdateExpr:
		if n.Target != nil {
			s.expr(n.Target)
		}
		if n.PrivTarget != nil {
			s.expr(n.PrivTarget)
		}
	case *ast.MemberExpr:
		s.expr(n.Obj)
		if n.Computed {
			s.expr(n.KeyExpr)
		}
	case *ast.PrivateMemberExpr:
		s.expr(n.Obj)
	case *ast.PrivateInExpr:
		s.expr(n.Obj)
	case *ast.PrivateMemberAssign:
		s.expr(n.Obj)
		s.expr(n.Value)
	case *ast.OptChainExpr:
		s.expr(n.Expr)
	case *ast.CondExpr:
		s.expr(n.Cond)
		s.expr(n.Then)
		s.expr(n.Else)
	case *ast.AwaitExpr:
		s.expr(n.Arg)
	case *ast.YieldExpr:
		s.expr(n.Arg)
	case *ast.TaggedTemplateExpr:
		s.expr(n.Tag)
		s.exprs(n.Exprs)
	case *ast.ObjectLit:
		for _, p := range n.Props {
			s.expr(p.KeyExpr)
			s.expr(p.Value) // a method value is a non-arrow FuncLit → expr() does not descend into it
		}
	case *ast.ArrayLit:
		s.exprs(n.Elems)
	case *ast.ImportCall:
		s.expr(n.Arg)
		if n.Options != nil {
			s.expr(n.Options)
		}
	}
}

func (s *superScan) exprs(es []ast.Expr) {
	for _, e := range es {
		s.expr(e)
	}
}

// pat walks a destructuring pattern for the same reason patUsesSuper does: a super reference can sit
// in a target leaf (`[super.p] = v`), in a member leaf's sub-expressions, or in a default.
func (s *superScan) pat(p ast.Pat) {
	switch n := p.(type) {
	case *ast.SuperMemberPat:
		s.prop, s.propAt = true, firstAt(s.propAt, n.SuperPos)
		if n.Computed {
			s.expr(n.KeyExpr)
		}
	case *ast.MemberPat:
		if n.Member != nil {
			s.expr(n.Member.Obj)
			if n.Member.Computed {
				s.expr(n.Member.KeyExpr)
			}
		}
	case *ast.PrivateMemberPat:
		s.expr(n.Obj)
	case *ast.ArrayPat:
		for _, el := range n.Elems {
			s.pat(el.Pat)
			s.expr(el.Default)
		}
		s.pat(n.RestPat)
	case *ast.ObjectPat:
		for _, pr := range n.Props {
			if pr.Computed {
				s.expr(pr.KeyExpr)
			}
			s.pat(pr.Value)
			s.expr(pr.Default)
		}
		s.pat(n.RestPat)
	}
}
