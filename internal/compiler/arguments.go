package compiler

import "github.com/samyfodil/warp/internal/ast"

// bodyUsesArguments reports whether a function body references `arguments`, stopping at a nested
// ordinary function (it binds its own) but not at an arrow (it resolves the name lexically). With
// skipLen, a plain read of `arguments.length` does not count (see argumentsLengthOnly). A false
// positive only reserves a slot or builds an object nobody reads.
func bodyUsesArguments(body []ast.Stmt, skipLen bool) bool {
	f := &argsRefFinder{skipLen: skipLen}
	for _, s := range body {
		f.VisitNode(s)
	}
	return f.found
}

// paramsUseArguments reports whether any parameter -- a default, or a destructuring pattern's own
// default or computed key -- references `arguments`. The arguments object is materialized before
// parameter initialization (FunctionDeclarationInstantiation), so `f(a = arguments)` needs it even when
// the body never mentions `arguments`.
func paramsUseArguments(params []ast.Param, skipLen bool) bool {
	f := &argsRefFinder{skipLen: skipLen}
	for i := range params {
		f.VisitNode(&params[i])
	}
	return f.found
}

type argsRefFinder struct {
	skipLen bool
	found   bool
}

func (f *argsRefFinder) VisitString(string) {}

func (f *argsRefFinder) VisitNode(n any) {
	if n == nil || f.found {
		return
	}
	switch t := n.(type) {
	case *ast.Ident:
		f.found = t.Name == "arguments"
		return
	case *ast.IdentPat:
		f.found = t.Name == "arguments" // assigning the binding itself: `[arguments] = x`
		return
	case *ast.AssignExpr:
		if t.Name == "arguments" { // `arguments = v`: the target is a bare name, not an Ident node
			f.found = true
			return
		}
	case *ast.FuncDecl:
		return
	case *ast.FuncLit:
		if !t.IsArrow {
			return
		}
	case *ast.MemberExpr:
		// `arguments.length` observes only the ARGUMENT COUNT -- the same for a mapped and an unmapped
		// object -- so under skipLen a read of it is not a use.
		if f.skipLen && !t.Computed && t.Key == "length" {
			if id, ok := t.Obj.(*ast.Ident); ok && id.Name == "arguments" {
				return
			}
		}
	case *ast.UpdateExpr:
		if t.Name == "arguments" { // `arguments++`
			f.found = true
			return
		}
		f.walkWrite(n) // `arguments.length++`
		return
	case *ast.MemberPat:
		f.walkWrite(n) // `[arguments.length] = x`, `for (arguments.length in o)`
		return
	case *ast.UnaryExpr:
		if t.Op == "delete" {
			f.walkWrite(n) // `delete arguments.length` changes what a later read sees
			return
		}
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(f)
	}
}

// walkWrite walks n with the length exemption off: there, `arguments.length` is written, not read.
func (f *argsRefFinder) walkWrite(n any) {
	saved := f.skipLen
	f.skipLen = false
	if w, ok := n.(walkable); ok {
		w.WalkChildren(f)
	}
	f.skipLen = saved
}

// argumentsReachableFromEval reports whether a direct `eval(...)` can run somewhere `arguments` denotes
// THIS function's arguments object: its own body and parameter defaults, plus every nested arrow, which
// has no `arguments` of its own. It covers the references that live in an eval's source text, which
// bodyUsesArguments/paramsUseArguments cannot see.
//
// A nested ordinary function (or class member) binds its own `arguments`, so the walk reports it and does
// not descend. fc.envMode() is too broad here: it gives a role to every descendant and ancestor of an
// eval owner, so a hot function under a dead eval would allocate an unobservable arguments object.
func argumentsReachableFromEval(body []ast.Stmt, params []ast.Param) bool {
	var defaults []ast.Expr
	for _, p := range params {
		if p.Default != nil {
			defaults = append(defaults, p.Default)
		}
	}
	found := false
	var scan func(body []ast.Stmt, exprs []ast.Expr)
	scan = func(body []ast.Stmt, exprs []ast.Expr) {
		w := &evalWalker{
			onEval: func() { found = true },
			onFunc: func(c childFn) {
				if c.isArrow && !found {
					scan(c.body, funcParamExprs(c.node))
				}
			},
		}
		w.stmts(body)
		w.exprs(exprs)
	}
	scan(body, defaults)
	return found
}

// argumentsLengthOnly reports whether EVERY reference to `arguments` in this function is
// `arguments.length`. Such a function observes only the count, so the ArgumentsReg slot carries the
// COUNT as a Number and `arguments.length` compiles to a plain register read (as lenlocal.go does for
// a length-only string local) instead of building the object on every call.
//
// Conservative: ANY other reference (element access, an escaping bare `arguments`, a computed key,
// `.callee`, a nested arrow capturing it) makes this false.
func argumentsLengthOnly(body []ast.Stmt, params []ast.Param) bool {
	if !bodyUsesArguments(body, false) && !paramsUseArguments(params, false) {
		return false // does not use `arguments` at all
	}
	if bodyUsesArguments(body, true) || paramsUseArguments(params, true) {
		return false
	}
	// A nested arrow compiles with its OWN funcCompiler, which emits an ordinary `.length` member access
	// and would read undefined from a Number slot. The slot is shared with every nested subtree that
	// resolves `arguments` here, so bail when any nested function, arrow or class mentions the name.
	return !nestedMentionsArguments(body)
}

// nestedMentionsArguments reports whether any nested function/arrow/class subtree mentions
// `arguments`. Over-approximate (it matches the bare string anywhere inside, including a property
// name or an unrelated local), which only makes argumentsLengthOnly refuse more often.
func nestedMentionsArguments(body []ast.Stmt) bool {
	v := &nestedArgsFinder{}
	for _, s := range body {
		v.VisitNode(s)
		if v.found {
			return true
		}
	}
	return v.found
}

type nestedArgsFinder struct {
	found  bool
	inside bool // already within a nested subtree: every string is then a candidate
}

func (f *nestedArgsFinder) VisitString(s string) {
	if f.inside && s == "arguments" {
		f.found = true
	}
}

func (f *nestedArgsFinder) VisitNode(n any) {
	if n == nil || f.found {
		return
	}
	saved := f.inside
	switch n.(type) {
	case *ast.FuncLit, *ast.FuncDecl, *ast.ClassDecl, *ast.ClassExpr:
		f.inside = true
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(f)
	}
	f.inside = saved
}
