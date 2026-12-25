package parser

import (
	"github.com/samyfodil/warp/internal/ast"
)

// checkPrivateNames enforces AllPrivateNamesValid: a `#x` reference must resolve to a private name
// declared in a lexically enclosing class. Scoping is a stack of enclosing-class name sets; a superclass is
// not an enclosing scope. The heritage expression is evaluated in the OUTER scope, so it is walked before
// the class's own names are pushed. (Direct-eval code, which inherits the caller's private scope, is
// checked elsewhere.)
//
// sawPrivate records whether the lexer ever scanned a PRIVATE_IDENTIFIER; if not, no private-name node
// can exist and the whole walk is a no-op.
func checkPrivateNames(body []ast.Stmt, sawPrivate bool) error {
	if !sawPrivate {
		return nil
	}
	// Stack of enclosing classes. scopeNames[i] is built lazily, the first time checkRef searches frame i, so
	// a class that only declares private names never builds a map.
	var scopeClasses []*ast.ClassExpr
	var scopeNames []map[string]bool
	var firstErr error
	var walkE func(ast.Expr)
	var walkS func(ast.Stmt)
	var walkPat func(ast.Pat)
	var classNames func(*ast.ClassExpr) map[string]bool

	// checkRef checks a reference to #name, which V8 reports at the one column at pos.
	checkRef := func(name string, pos ast.Pos) {
		if firstErr != nil {
			return
		}
		for i := len(scopeClasses) - 1; i >= 0; i-- {
			if scopeNames[i] == nil {
				scopeNames[i] = classNames(scopeClasses[i])
			}
			if scopeNames[i][name] {
				return
			}
		}
		firstErr = earlySpan(pos, pos+1, "Private field '#%s' must be declared in an enclosing class", name)
	}
	classNames = func(c *ast.ClassExpr) map[string]bool {
		n := 0
		for _, f := range c.Fields {
			if f.Private {
				n++
			}
		}
		for _, m := range c.Methods {
			if m.Private {
				n++
			}
		}
		names := make(map[string]bool, n)
		for _, f := range c.Fields {
			if f.Private {
				names[f.Name] = true
			}
		}
		for _, m := range c.Methods {
			if m.Private {
				names[m.Name] = true
			}
		}
		return names
	}

	walkPat = func(p ast.Pat) {
		switch n := p.(type) {
		case *ast.MemberPat:
			if n.Member != nil {
				walkE(n.Member.Obj)
				walkE(n.Member.KeyExpr)
			}
		case *ast.SuperMemberPat:
			walkE(n.KeyExpr) // `[super[#x in o ? 'a' : 'b']] = v`: the computed key is ordinary code
		case *ast.PrivateMemberPat:
			checkRef(n.Name, n.DotPos)
			walkE(n.Obj)
		case *ast.ArrayPat:
			for _, el := range n.Elems {
				if el.Pat != nil {
					walkPat(el.Pat)
				}
				if el.Default != nil {
					walkE(el.Default)
				}
			}
			if n.RestPat != nil {
				walkPat(n.RestPat)
			}
		case *ast.ObjectPat:
			for _, pr := range n.Props {
				if pr.KeyExpr != nil {
					walkE(pr.KeyExpr)
				}
				if pr.Value != nil {
					walkPat(pr.Value)
				}
				if pr.Default != nil {
					walkE(pr.Default)
				}
			}
			if n.RestPat != nil {
				walkPat(n.RestPat)
			}
		}
	}

	walkParams := func(ps []ast.Param) {
		for _, p := range ps {
			if p.Pat != nil {
				walkPat(p.Pat)
			}
			if p.Default != nil {
				walkE(p.Default)
			}
		}
	}

	walkClass := func(c *ast.ClassExpr) {
		if c.Super != nil {
			walkE(c.Super) // heritage is evaluated in the OUTER scope (before this class's names are visible)
		}
		scopeClasses = append(scopeClasses, c)
		scopeNames = append(scopeNames, nil) // built lazily by checkRef, see its own comment
		defer func() {
			scopeClasses = scopeClasses[:len(scopeClasses)-1]
			scopeNames = scopeNames[:len(scopeNames)-1]
		}()
		walkParams(c.CtorParams)
		for _, s := range c.CtorBody {
			walkS(s)
		}
		for i := range c.Methods {
			m := &c.Methods[i]
			if m.KeyExpr != nil {
				walkE(m.KeyExpr)
			}
			walkParams(m.Params)
			for _, s := range m.Body {
				walkS(s)
			}
		}
		for i := range c.Fields {
			f := &c.Fields[i]
			if f.KeyExpr != nil {
				walkE(f.KeyExpr)
			}
			if f.Init != nil {
				walkE(f.Init)
			}
			for _, s := range f.Block { // `static { ... }`
				walkS(s)
			}
		}
	}

	walkE = func(e ast.Expr) {
		switch n := e.(type) {
		case nil:
		case *ast.PrivateMemberExpr:
			checkRef(n.Name, n.DotPos)
			walkE(n.Obj)
		case *ast.PrivateInExpr:
			checkRef(n.Name, n.Pos)
			walkE(n.Obj)
		case *ast.PrivateMemberAssign:
			checkRef(n.Name, n.DotPos)
			walkE(n.Obj)
			walkE(n.Value)
		case *ast.UpdateExpr:
			// `this.#y++` names a private element, so an undeclared one is an early SyntaxError like any other
			// reference.
			if n.PrivTarget != nil {
				walkE(n.PrivTarget)
			}
			if n.Target != nil {
				walkE(n.Target)
			}
		case *ast.ClassExpr:
			walkClass(n)
		case *ast.BinaryExpr:
			walkE(n.Left)
			walkE(n.Right)
		case *ast.AssignExpr:
			walkE(n.Value)
		case *ast.CompoundMemberAssign:
			walkE(n.Obj)
			walkE(n.KeyExpr)
			walkE(n.Value)
		case *ast.DestructureAssign:
			walkPat(n.Target)
			walkE(n.Value)
		case *ast.FuncLit:
			walkParams(n.Params)
			for _, s := range n.Body {
				walkS(s)
			}
		case *ast.CallExpr:
			walkE(n.Callee)
			for _, a := range n.Args {
				walkE(a)
			}
		case *ast.NewExpr:
			walkE(n.Callee)
			for _, a := range n.Args {
				walkE(a)
			}
		case *ast.SuperCallExpr:
			for _, a := range n.Args {
				walkE(a)
			}
		case *ast.SuperMemberExpr:
			walkE(n.KeyExpr)
		case *ast.SuperMemberCompound:
			walkE(n.KeyExpr)
			walkE(n.Value)
		case *ast.SuperMemberUpdate:
			walkE(n.KeyExpr)
		case *ast.OptChainExpr:
			walkE(n.Expr)
		case *ast.MemberExpr:
			walkE(n.Obj)
			walkE(n.KeyExpr)
		case *ast.MemberAssignExpr:
			walkE(n.Obj)
			walkE(n.KeyExpr)
			walkE(n.Value)
		case *ast.SeqExpr:
			for _, x := range n.Exprs {
				walkE(x)
			}
		case *ast.SpreadExpr:
			walkE(n.X)
		case *ast.UnaryExpr:
			walkE(n.X)
		case *ast.ObjectLit:
			for _, p := range n.Props {
				walkE(p.KeyExpr)
				walkE(p.Value)
			}
		case *ast.ArrayLit:
			for _, el := range n.Elems {
				walkE(el)
			}
		case *ast.CondExpr:
			walkE(n.Cond)
			walkE(n.Then)
			walkE(n.Else)
		case *ast.YieldExpr:
			walkE(n.Arg)
		case *ast.AwaitExpr:
			walkE(n.Arg)
		case *ast.TaggedTemplateExpr:
			walkE(n.Tag)
			for _, x := range n.Exprs {
				walkE(x)
			}
		}
	}

	walkS = func(s ast.Stmt) {
		switch n := s.(type) {
		case nil:
		case *ast.ExprStmt:
			walkE(n.X)
		case *ast.VarDecl:
			for _, b := range n.Bindings {
				walkPat(b.Target)
				walkE(b.Init)
			}
		case *ast.BlockStmt:
			for _, x := range n.Body {
				walkS(x)
			}
		case *ast.IfStmt:
			walkE(n.Cond)
			walkS(n.Then)
			walkS(n.Else)
		case *ast.WhileStmt:
			walkE(n.Cond)
			walkS(n.Body)
		case *ast.DoWhileStmt:
			walkS(n.Body)
			walkE(n.Cond)
		case *ast.FuncDecl:
			walkParams(n.Params)
			for _, x := range n.Body {
				walkS(x)
			}
		case *ast.ReturnStmt:
			walkE(n.Value)
		case *ast.ThrowStmt:
			walkE(n.Value)
		case *ast.ForStmt:
			walkS(n.Init)
			walkE(n.Test)
			walkE(n.Update)
			walkS(n.Body)
		case *ast.ForOfStmt:
			walkPat(n.Pat)
			walkE(n.Source)
			walkS(n.Body)
		case *ast.ForInStmt:
			walkPat(n.Pat)
			walkE(n.Source)
			walkS(n.Body)
		case *ast.TryStmt:
			for _, x := range n.Body {
				walkS(x)
			}
			if n.CatchPat != nil {
				walkPat(n.CatchPat)
			}
			for _, x := range n.CatchBody {
				walkS(x)
			}
			for _, x := range n.Finally {
				walkS(x)
			}
		case *ast.SwitchStmt:
			walkE(n.Disc)
			for _, c := range n.Cases {
				walkE(c.Test)
				for _, x := range c.Body {
					walkS(x)
				}
			}
		case *ast.LabeledStmt:
			walkS(n.Body)
		case *ast.WithStmt:
			walkE(n.Obj)
			walkS(n.Body)
		case *ast.ClassDecl:
			if n.Class != nil {
				walkClass(n.Class)
			}
		case *ast.ExportDecl:
			walkS(n.Decl)    // export <decl> — recurse into the wrapped declaration
			walkE(n.Default) // export default <expr>
		}
	}

	for _, s := range body {
		walkS(s)
	}
	return firstErr
}
