package parser

import (
	"github.com/samyfodil/warp/internal/ast"
)

// checkSuperContext enforces the SuperProperty early error: `super.x` / `super[e]` — in any position,
// including as a destructuring TARGET (`[super.p] = v`) — is a Syntax Error unless it sits in a
// context that has a [[HomeObject]].
//
// 15.2.1 / 15.3.1 spell it as "It is a Syntax Error if FormalParameters/FunctionBody Contains
// SuperProperty" for a FunctionDeclaration / FunctionExpression / arrow-at-top-level, and Contains
// (14.x) is what decides which nested text counts:
//
//   - a MethodDefinition (class or object literal, incl. get/set, generator and async) contributes
//     only its COMPUTED KEY to the enclosing text — its parameters and body are their own super
//     context (they have a [[HomeObject]]);
//   - likewise a class field's computed key belongs to the enclosing text while its initializer, and a
//     `static {}` block, are super contexts of their own;
//   - a ClassTail contributes its heritage and its members' computed keys, nothing else;
//   - an ArrowFunction contributes `super` through to its enclosing function — super is lexical, so an
//     arrow inherits whatever context surrounds it and never establishes one.
//
// So the walk carries a superCtx whose home is reset to false at every NON-arrow function boundary and
// set to true at every method / constructor / field-initializer / static-block boundary. Its call is
// SuperCall's early error: `super(...)` only in a derived class's constructor (its parameters and
// body, and arrows within them), false at every other function boundary.
//
// The compiler's superPropOK only gates a direct eval, never a function's own source, so the
// program must be rejected up front.
//
// homeOK is the caller's context at the top of body: false for a Script or a Module (16.1.1 /
// 16.2.1.1 make a top-level SuperProperty a Syntax Error), true for direct-eval code, whose real
// context is the CALLING function's and is decided by the compiler (evalLexicalUse) — passing true
// there keeps this walk from double-judging the eval's top level while still catching the nested
// non-arrow functions inside it, where super is illegal no matter who called eval.
//
// sawSuper is the parser's own record of whether scan() ever produced a token.SUPER while lexing
// this source: every error this check can ever report requires a Super*Expr/Pat AST node, and the
// parser only ever constructs one of those when it has scanned the literal `super` keyword — so
// sawSuper==false makes this whole walk a guaranteed no-op.
func checkSuperContext(body []ast.Stmt, homeOK bool, sawSuper bool) error {
	if !sawSuper {
		return nil
	}
	c := superCtxCheck{}
	c.stmts(body, superCtx{home: homeOK, call: homeOK})
	return c.err
}

// superCtx is what `super` may do where the walk is: reach a home object (a method's, a field
// initializer's, a static block's) and, in a derived class's constructor, call the parent's.
type superCtx struct{ home, call bool }

type superCtxCheck struct{ err error }

func (c *superCtxCheck) bad(super ast.Pos) {
	if c.err == nil {
		c.err = earlyAt(super, "'super' keyword unexpected here")
	}
}

func (c *superCtxCheck) stmts(list []ast.Stmt, ctx superCtx) {
	for _, s := range list {
		c.stmt(s, ctx)
	}
}

// fn walks a non-arrow function's parameters and body: its own super context, never the caller's.
func (c *superCtxCheck) fn(params []ast.Param, body []ast.Stmt, ctx superCtx) {
	c.params(params, ctx)
	c.stmts(body, ctx)
}

func (c *superCtxCheck) params(ps []ast.Param, ctx superCtx) {
	for _, p := range ps {
		c.pat(p.Pat, ctx)
		c.expr(p.Default, ctx)
	}
}

func (c *superCtxCheck) class(n *ast.ClassExpr, ctx superCtx) {
	if n == nil {
		return
	}
	c.expr(n.Super, ctx) // heritage is enclosing-context text (ClassTail Contains)
	c.fn(n.CtorParams, n.CtorBody, superCtx{home: true, call: n.Super != nil})
	for i := range n.Methods {
		m := &n.Methods[i]
		if m.Computed {
			c.expr(m.KeyExpr, ctx) // a computed member key belongs to the ENCLOSING context
		}
		c.exprs(m.Decorators, ctx)
		c.fn(m.Params, m.Body, superCtx{home: true})
	}
	for i := range n.Fields {
		f := &n.Fields[i]
		if f.Computed {
			c.expr(f.KeyExpr, ctx)
		}
		c.exprs(f.Decorators, ctx)
		c.expr(f.Init, superCtx{home: true})   // a field initializer has the prototype / the class as its [[HomeObject]]
		c.stmts(f.Block, superCtx{home: true}) // `static { … }` likewise
	}
	c.exprs(n.Decorators, ctx)
}

func (c *superCtxCheck) stmt(s ast.Stmt, ctx superCtx) {
	switch n := s.(type) {
	case nil:
	case *ast.ExprStmt:
		c.expr(n.X, ctx)
	case *ast.VarDecl:
		for _, b := range n.Bindings {
			c.pat(b.Target, ctx)
			c.expr(b.Init, ctx)
		}
	case *ast.UsingDecl:
		for _, b := range n.Bindings {
			c.pat(b.Target, ctx)
			c.expr(b.Init, ctx)
		}
	case *ast.FuncDecl:
		c.fn(n.Params, n.Body, superCtx{}) // a plain function declaration is never a super context
	case *ast.ClassDecl:
		c.class(n.Class, ctx)
	case *ast.BlockStmt:
		c.stmts(n.Body, ctx)
	case *ast.IfStmt:
		c.expr(n.Cond, ctx)
		c.stmt(n.Then, ctx)
		c.stmt(n.Else, ctx)
	case *ast.WhileStmt:
		c.expr(n.Cond, ctx)
		c.stmt(n.Body, ctx)
	case *ast.DoWhileStmt:
		c.stmt(n.Body, ctx)
		c.expr(n.Cond, ctx)
	case *ast.ForStmt:
		c.stmt(n.Init, ctx)
		c.expr(n.Test, ctx)
		c.expr(n.Update, ctx)
		c.stmt(n.Body, ctx)
	case *ast.ForOfStmt:
		c.pat(n.Pat, ctx)
		c.expr(n.Source, ctx)
		c.stmt(n.Body, ctx)
	case *ast.ForInStmt:
		c.pat(n.Pat, ctx)
		c.expr(n.Source, ctx)
		c.stmt(n.Body, ctx)
	case *ast.ReturnStmt:
		c.expr(n.Value, ctx)
	case *ast.ThrowStmt:
		c.expr(n.Value, ctx)
	case *ast.LabeledStmt:
		c.stmt(n.Body, ctx)
	case *ast.WithStmt:
		c.expr(n.Obj, ctx)
		c.stmt(n.Body, ctx)
	case *ast.SwitchStmt:
		c.expr(n.Disc, ctx)
		for _, cs := range n.Cases {
			c.expr(cs.Test, ctx)
			c.stmts(cs.Body, ctx)
		}
	case *ast.TryStmt:
		c.stmts(n.Body, ctx)
		c.pat(n.CatchPat, ctx)
		c.stmts(n.CatchBody, ctx)
		c.stmts(n.Finally, ctx)
	case *ast.ExportDecl:
		c.stmt(n.Decl, ctx)
		c.expr(n.Default, ctx)
	}
}

func (c *superCtxCheck) exprs(es []ast.Expr, ctx superCtx) {
	for _, e := range es {
		c.expr(e, ctx)
	}
}

func (c *superCtxCheck) expr(e ast.Expr, ctx superCtx) {
	switch n := e.(type) {
	case nil:
	case *ast.SuperMemberExpr:
		if !ctx.home {
			c.bad(n.SuperPos)
		}
		c.expr(n.KeyExpr, ctx)
	case *ast.SuperMemberAssign:
		if !ctx.home {
			c.bad(n.SuperPos)
		}
		c.expr(n.KeyExpr, ctx)
		c.expr(n.Value, ctx)
	case *ast.SuperMemberCompound:
		if !ctx.home {
			c.bad(n.SuperPos)
		}
		c.expr(n.KeyExpr, ctx)
		c.expr(n.Value, ctx)
	case *ast.SuperMemberUpdate:
		if !ctx.home {
			c.bad(n.SuperPos)
		}
		c.expr(n.KeyExpr, ctx)
	case *ast.SuperCallExpr:
		if !ctx.call {
			c.bad(n.Pos)
		}
		c.exprs(n.Args, ctx)
	case *ast.FuncLit:
		if n.IsArrow { // an arrow is transparent to super — it inherits the surrounding context
			c.fn(n.Params, n.Body, ctx)
			return
		}
		// A concise object-literal method (`{ m(){} }`) and an accessor half are handled by the
		// ObjectLit case, which walks them with ctx=true. Anything else reaching here is a plain
		// function expression, which establishes a NON-super context.
		c.fn(n.Params, n.Body, superCtx{home: n.IsMethod})
	case *ast.ClassExpr:
		c.class(n, ctx)
	case *ast.ObjectLit:
		for i := range n.Props {
			p := &n.Props[i]
			if p.Computed {
				c.expr(p.KeyExpr, ctx) // a computed key is enclosing-context text
			}
			// A method or accessor half has a [[HomeObject]] (the literal) — its body is a super context.
			// Everything else (`{k: function(){}}`, `{k: v}`, `{...v}`) is ordinary enclosing-context code.
			if fl, ok := p.Value.(*ast.FuncLit); ok && !fl.IsArrow && (fl.IsMethod || p.Kind == "get" || p.Kind == "set") {
				c.fn(fl.Params, fl.Body, superCtx{home: true})
				continue
			}
			c.expr(p.Value, ctx)
		}
	case *ast.ArrayLit:
		c.exprs(n.Elems, ctx)
	case *ast.AssignExpr:
		c.expr(n.Value, ctx)
	case *ast.DestructureAssign:
		c.pat(n.Target, ctx)
		c.expr(n.Value, ctx)
	case *ast.MemberExpr:
		c.expr(n.Obj, ctx)
		c.expr(n.KeyExpr, ctx)
	case *ast.MemberAssignExpr:
		c.expr(n.Obj, ctx)
		c.expr(n.KeyExpr, ctx)
		c.expr(n.Value, ctx)
	case *ast.CompoundMemberAssign:
		c.expr(n.Obj, ctx)
		c.expr(n.KeyExpr, ctx)
		c.expr(n.Value, ctx)
	case *ast.PrivateMemberExpr:
		c.expr(n.Obj, ctx)
	case *ast.PrivateInExpr:
		c.expr(n.Obj, ctx)
	case *ast.PrivateMemberAssign:
		c.expr(n.Obj, ctx)
		c.expr(n.Value, ctx)
	case *ast.UpdateExpr:
		// Target/PrivTarget are CONCRETE pointers, nil for the `i++` identifier form — handing a typed
		// nil to expr() would match its *ast.MemberExpr case and dereference it.
		if n.Target != nil {
			c.expr(n.Target, ctx)
		}
		if n.PrivTarget != nil {
			c.expr(n.PrivTarget, ctx)
		}
	case *ast.CallExpr:
		c.expr(n.Callee, ctx)
		c.exprs(n.Args, ctx)
	case *ast.NewExpr:
		c.expr(n.Callee, ctx)
		c.exprs(n.Args, ctx)
	case *ast.OptChainExpr:
		c.expr(n.Expr, ctx)
	case *ast.SeqExpr:
		c.exprs(n.Exprs, ctx)
	case *ast.SpreadExpr:
		c.expr(n.X, ctx)
	case *ast.UnaryExpr:
		c.expr(n.X, ctx)
	case *ast.BinaryExpr:
		c.expr(n.Left, ctx)
		c.expr(n.Right, ctx)
	case *ast.CondExpr:
		c.expr(n.Cond, ctx)
		c.expr(n.Then, ctx)
		c.expr(n.Else, ctx)
	case *ast.YieldExpr:
		c.expr(n.Arg, ctx)
	case *ast.AwaitExpr:
		c.expr(n.Arg, ctx)
	case *ast.TaggedTemplateExpr:
		c.expr(n.Tag, ctx)
		c.exprs(n.Exprs, ctx)
	case *ast.ImportCall:
		c.expr(n.Arg, ctx)
		c.expr(n.Options, ctx)
	}
}

// pat walks a destructuring pattern: a SuperMemberPat leaf IS a super property reference
// (`[super.p] = v` does a [[Set]] through the home object), and an ordinary member leaf or a default
// can hide one in its sub-expressions.
func (c *superCtxCheck) pat(p ast.Pat, ctx superCtx) {
	switch n := p.(type) {
	case nil:
	case *ast.SuperMemberPat:
		if !ctx.home {
			c.bad(n.SuperPos)
		}
		c.expr(n.KeyExpr, ctx)
	case *ast.MemberPat:
		if n.Member != nil {
			c.expr(n.Member.Obj, ctx)
			c.expr(n.Member.KeyExpr, ctx)
		}
	case *ast.PrivateMemberPat:
		c.expr(n.Obj, ctx)
	case *ast.ArrayPat:
		for _, el := range n.Elems {
			c.pat(el.Pat, ctx)
			c.expr(el.Default, ctx)
		}
		c.pat(n.RestPat, ctx)
	case *ast.ObjectPat:
		for _, pr := range n.Props {
			if pr.Computed {
				c.expr(pr.KeyExpr, ctx)
			}
			c.pat(pr.Value, ctx)
			c.expr(pr.Default, ctx)
		}
		c.pat(n.RestPat, ctx)
	}
}
