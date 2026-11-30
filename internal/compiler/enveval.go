package compiler

import (
	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
)

// Direct-eval detection.
//
// A bare `eval(...)` call whose nearest enclosing ordinary function is its var-env owner forces that
// owner's whole lexical subtree into ENV mode (so an env-resolved descendant / the eval can resolve
// names through Environment Records), and the owner's lexical ancestors into EXPOSE mode (they publish
// their bindings so descendants resolve up through them). computeEnvRoles walks the program once and
// returns the per-function role; the per-function compiler consults it. A top-level (script-scope) eval
// stays indirect — globals are already name-addressable — so the program root is never env-mode.
//
// Under-detection is sound: a function left on the fast path just won't see eval-introduced names, it
// can't compute a wrong result for the supported cases. So the walks cover the common node set and
// safely skip the rest. An arrow is its own var-env owner: a `var` in an arrow body (or in an eval there)
// goes to the arrow's variable environment, not the enclosing function's, so an arrow that directly
// contains a direct eval is an EnvResolved owner like an ordinary function. Arrows only inherit
// this/super/arguments/new.target lexically, which the env chain resolves through the parent links.

// childFn is a function node nested directly in a scope (reachable without crossing a function boundary).
type childFn struct {
	node    any // *ast.FuncLit / *ast.FuncDecl / classMemberKey — the env-role map key
	body    []ast.Stmt
	isArrow bool
	inWith  bool // lexically inside a `with` body in this scope → must resolve free names through its env record
}

// Class members aren't *ast.FuncLit/*ast.FuncDecl nodes, so the env-role map (keyed by the function
// node) needs a synthetic key per class-member function. compileClass looks up the same key when it
// sets nextEnvRole before compiling each member, so detection and codegen agree on which member owns
// an eval. The member kinds mirror compileClass's partition: a base class folds instance-field inits
// into the constructor, a derived class compiles them as a separate field-init function; static
// fields/blocks run in a static-init function; each method is its own function.
type classMemberKey struct {
	ce   *ast.ClassExpr
	kind uint8
	idx  int // method index for memberMethod; 0 otherwise
}

const (
	memberCtor uint8 = iota
	memberFieldInit
	memberStaticInit
	memberMethod
)

// classMemberScopes returns the per-member function scopes of a class, mirroring compileClass's
// partition exactly so the env-role of each member is keyed and looked up consistently. Instance
// fields are their own field-init function (base AND derived — so new.target is undefined and
// arguments is its own context, not the constructor's); static fields/blocks run in a static-init
// function; each method is its own function. The heritage expression and a method's computed key are
// NOT here — they evaluate in the enclosing scope and are walked there.
func classMemberScopes(ce *ast.ClassExpr) []childFn {
	var instanceInits, staticInits []ast.Stmt
	for i, f := range ce.Fields {
		switch {
		case !f.Static:
			instanceInits = append(instanceInits, classFieldInit(f, i, "")...)
		case f.Block != nil:
			staticInits = append(staticInits, f.Block...)
		default:
			staticInits = append(staticInits, classFieldInit(f, i, "")...)
		}
	}
	out := []childFn{{node: classMemberKey{ce, memberCtor, 0}, body: ce.CtorBody}}
	if len(instanceInits) > 0 {
		out = append(out, childFn{node: classMemberKey{ce, memberFieldInit, 0}, body: instanceInits})
	}
	if len(staticInits) > 0 {
		out = append(out, childFn{node: classMemberKey{ce, memberStaticInit, 0}, body: staticInits})
	}
	for i, m := range ce.Methods {
		out = append(out, childFn{node: classMemberKey{ce, memberMethod, i}, body: m.Body})
	}
	return out
}

// computeEnvRoles assigns each function node its EnvRole. A function is EnvResolved if it or a lexical
// ancestor directly owns an eval; else EnvExpose if a strict descendant does; else absent (EnvNone).
// evalRoot is set when compiling a direct-eval unit (CompileEvalEnv): the ENTIRE eval subtree runs in the
// caller's environment, so every nested function is EnvResolved too — a closure in the eval resolves the
// caller's bindings (and the eval's own lexicals) through the env chain, not as a flat upvalue / global.
func computeEnvRoles(p *ast.Program, evalRoot bool) map[any]uint8 {
	roles := map[any]uint8{}
	// visit returns whether node's subtree (self + descendants) contains an eval-owner.
	var visit func(body []ast.Stmt, node any, isArrow, inResolved bool) bool
	visit = func(body []ast.Stmt, node any, isArrow, inResolved bool) bool {
		// A function's parameter defaults are part of its scope: a direct eval there is owned by this
		// function (its var-env owner), and a nested function there is a child. Scan them with the body.
		paramExprs := funcParamExprs(node)
		owner := node != nil && scopeHasDirectEval(body, paramExprs) // the program (node==nil) is never an owner; arrows ARE owners
		resolved := inResolved || owner
		descHasOwner := false
		hostsWith := false     // a child function lexically inside a `with` body in this scope
		hostsClassEnv := false // a NAMED class evaluated in this scope whose body owns an eval (below)
		for _, ch := range immediateChildFuncs(body, paramExprs) {
			// A function created inside a `with` body must resolve its free names through the with's
			// object Environment Record (on its closure chain), so its whole subtree is EnvResolved —
			// like an eval owner's subtree. The hosting scope then needs a lexEnv to push the record onto.
			if ch.inWith {
				hostsWith = true
			}
			if visit(ch.body, ch.node, ch.isArrow, resolved || ch.inWith) {
				descHasOwner = true
				// ClassDefinitionEvaluation gives a NAMED class its own classEnv holding the inner name
				// binding, initialized to the constructor before any static element runs. A member that owns
				// an eval resolves that name through the runtime chain, so compileClass has to publish the
				// binding as a Declarative Environment Record, and it can only push one onto a lexEnv this,
				// the class-DEFINING scope, owns. A function scope already gets one from descHasOwner; the
				// PROGRAM scope needs it too (`class A { static v = eval("typeof A") }` at top level).
				if k, ok := ch.node.(classMemberKey); ok && k.ce.Name != "" {
					hostsClassEnv = true
				}
			}
		}
		if node != nil {
			switch {
			case resolved:
				roles[node] = bytecode.EnvResolved
			case descHasOwner || hostsWith:
				roles[node] = bytecode.EnvExpose // needs a lexEnv (expose bindings / hold the with record)
			}
		} else if hostsWith || hostsClassEnv {
			roles[nil] = bytecode.EnvExpose // signal: the PROGRAM needs a top-level lexEnv (with record / classEnv)
		}
		return owner || descHasOwner
	}
	visit(p.Body, nil, false, evalRoot)
	return roles
}

// scopeHasDirectEval reports whether body (or the given parameter-default exprs) contains a bare
// `eval(...)` call reachable without entering a nested function — blocks are transparent, but a nested
// function (ordinary OR arrow) is a boundary: the eval's var-env owner is the innermost function scope.
func scopeHasDirectEval(body []ast.Stmt, exprs []ast.Expr) bool {
	found := false
	w := &evalWalker{onEval: func() { found = true }}
	w.stmts(body)
	w.exprs(exprs)
	return found
}

// immediateChildFuncs returns the function nodes nested directly in body / the param-default exprs (no
// function boundary crossed).
func immediateChildFuncs(body []ast.Stmt, exprs []ast.Expr) []childFn {
	var out []childFn
	w := &evalWalker{onFunc: func(c childFn) { out = append(out, c) }}
	w.stmts(body)
	w.exprs(exprs)
	return out
}

// funcParamExprs returns a function node's parameter default expressions (where a direct eval is owned
// by the function). Nested-pattern defaults are deferred.
func funcParamExprs(node any) []ast.Expr {
	var params []ast.Param
	switch n := node.(type) {
	case *ast.FuncDecl:
		params = n.Params
	case *ast.FuncLit:
		params = n.Params
	default:
		return nil
	}
	var out []ast.Expr
	for _, p := range params {
		if p.Default != nil {
			out = append(out, p.Default)
		}
	}
	return out
}

// evalWalker traverses one function scope's statements/expressions without entering nested functions,
// reporting each nested function (onFunc) and each direct `eval(...)` call (onEval). A nested function
// (ordinary or arrow) is a scope boundary — the walk reports it via onFunc but does not descend.
type evalWalker struct {
	onFunc    func(childFn)
	onEval    func()
	withDepth int // >0 while walking inside a `with` body in this scope
}

func (w *evalWalker) fn(c childFn) {
	if w.onFunc != nil {
		c.inWith = w.withDepth > 0
		w.onFunc(c)
	}
}

func (w *evalWalker) stmts(ss []ast.Stmt) {
	for _, s := range ss {
		w.stmt(s)
	}
}

func (w *evalWalker) stmt(s ast.Stmt) {
	switch n := s.(type) {
	case *ast.ExprStmt:
		w.expr(n.X)
	case *ast.VarDecl:
		for _, b := range n.Bindings {
			w.pat(b.Target)
			w.expr(b.Init)
		}
	case *ast.UsingDecl:
		for _, b := range n.Bindings {
			w.pat(b.Target)
			w.expr(b.Init)
		}
	case *ast.ExportDecl:
		// `export <decl>` compiles n.Decl as an ordinary declaration in THIS scope (compileStmt's
		// ExportDecl case), and `export default <expr>` evaluates the expression here, so the wrapper must be
		// walked or every eval and nested function behind an `export` keyword is hidden. An ImportDecl holds only
		// strings, so it needs no case.
		w.stmt(n.Decl)
		w.expr(n.Default)
	case *ast.FuncDecl:
		w.fn(childFn{node: n, body: n.Body, isArrow: false})
	case *ast.ClassDecl:
		w.classBody(n.Class)
	case *ast.BlockStmt:
		w.stmts(n.Body)
	case *ast.IfStmt:
		w.expr(n.Cond)
		w.stmt(n.Then)
		w.stmt(n.Else)
	case *ast.ReturnStmt:
		w.expr(n.Value)
	case *ast.ThrowStmt:
		w.expr(n.Value)
	case *ast.ForStmt:
		w.stmt(n.Init)
		w.expr(n.Test)
		w.expr(n.Update)
		w.stmt(n.Body)
	case *ast.ForInStmt:
		w.pat(n.Pat)
		w.expr(n.Source)
		w.stmt(n.Body)
	case *ast.ForOfStmt:
		w.pat(n.Pat)
		w.expr(n.Source)
		w.stmt(n.Body)
	case *ast.WhileStmt:
		w.expr(n.Cond)
		w.stmt(n.Body)
	case *ast.DoWhileStmt:
		w.expr(n.Cond)
		w.stmt(n.Body)
	case *ast.LabeledStmt:
		w.stmt(n.Body)
	case *ast.WithStmt:
		w.expr(n.Obj)
		w.withDepth++ // a function created inside the with body must resolve free names through its env record
		w.stmt(n.Body)
		w.withDepth--
	case *ast.SwitchStmt:
		w.expr(n.Disc)
		for _, cs := range n.Cases {
			w.expr(cs.Test)
			w.stmts(cs.Body)
		}
	case *ast.TryStmt:
		w.stmts(n.Body)
		w.pat(n.CatchPat)
		w.stmts(n.CatchBody)
		w.stmts(n.Finally)
	}
}

// pat walks a binding/assignment pattern's EXPRESSION positions: each element/property default, each
// computed source key, and the member/private/super leaves an assignment pattern can carry. Those are
// ordinary code in the scope that owns the pattern — `[q = eval("b")] = []` evaluates its default right
// where it is written — so an eval there is owned by that scope and a function literal there is that
// scope's child, exactly as if the same expression stood in a statement.
//
// A missed pattern default would downgrade two gates that share this walker (lexEnvShape publishing the
// block's let/const to the runtime chain, and compileProgram boxing a module <main>'s top-level locals),
// so a module-goal direct eval in a pattern default could resolve an outer or IMPORTED binding.
// A nested pattern recurses; an elision hole (nil Pat) and a plain IdentPat have nothing to walk.
func (w *evalWalker) pat(p ast.Pat) {
	switch n := p.(type) {
	case *ast.ArrayPat:
		for _, el := range n.Elems {
			w.pat(el.Pat)
			w.expr(el.Default)
		}
		w.pat(n.RestPat)
	case *ast.ObjectPat:
		for _, pr := range n.Props {
			if pr.Computed {
				w.expr(pr.KeyExpr) // a computed source key evaluates in the enclosing scope
			}
			w.pat(pr.Value)
			w.expr(pr.Default)
		}
		w.pat(n.RestPat)
	case *ast.MemberPat:
		w.expr(n.Member) // `[o[eval("k")]] = …` — the target's object and key are enclosing-scope code
	case *ast.PrivateMemberPat:
		w.expr(n.Obj)
	case *ast.SuperMemberPat:
		if n.Computed {
			w.expr(n.KeyExpr)
		}
	}
}

func (w *evalWalker) expr(e ast.Expr) {
	switch n := e.(type) {
	case nil:
		return
	case *ast.FuncLit:
		w.fn(childFn{node: n, body: n.Body, isArrow: n.IsArrow})
	case *ast.CallExpr:
		if id, ok := n.Callee.(*ast.Ident); ok && id.Name == "eval" && w.onEval != nil {
			w.onEval()
		}
		w.expr(n.Callee)
		w.exprs(n.Args)
	case *ast.NewExpr:
		w.expr(n.Callee)
		w.exprs(n.Args)
	case *ast.BinaryExpr:
		w.expr(n.Left)
		w.expr(n.Right)
	case *ast.AssignExpr:
		w.expr(n.Value)
	case *ast.DestructureAssign:
		w.pat(n.Target) // `({p: q = eval("b")} = {})` — the target's defaults are evaluated here
		w.expr(n.Value)
	case *ast.MemberAssignExpr:
		w.expr(n.Obj)
		if n.Computed {
			w.expr(n.KeyExpr)
		}
		w.expr(n.Value)
	case *ast.CompoundMemberAssign:
		w.expr(n.Obj)
		if n.Computed {
			w.expr(n.KeyExpr)
		}
		w.expr(n.Value)
	case *ast.SeqExpr:
		w.exprs(n.Exprs)
	case *ast.SpreadExpr:
		w.expr(n.X)
	case *ast.UnaryExpr:
		w.expr(n.X)
	case *ast.UpdateExpr:
		if n.Target != nil { // nil for an identifier target (x++); a typed-nil would slip past `case nil`
			w.expr(n.Target)
		}
		if n.PrivTarget != nil {
			w.expr(n.PrivTarget)
		}
	case *ast.MemberExpr:
		w.expr(n.Obj)
		if n.Computed {
			w.expr(n.KeyExpr)
		}
	case *ast.OptChainExpr:
		w.expr(n.Expr)
	case *ast.CondExpr:
		w.expr(n.Cond)
		w.expr(n.Then)
		w.expr(n.Else)
	case *ast.AwaitExpr:
		w.expr(n.Arg)
	case *ast.YieldExpr:
		w.expr(n.Arg)
	case *ast.TaggedTemplateExpr:
		w.expr(n.Tag)
		w.exprs(n.Exprs)
	case *ast.ObjectLit:
		for _, p := range n.Props {
			w.expr(p.KeyExpr)
			w.expr(p.Value)
		}
	case *ast.ArrayLit:
		w.exprs(n.Elems)
	case *ast.ImportCall:
		w.expr(n.Arg)
		if n.Options != nil {
			w.expr(n.Options)
		}
	case *ast.ClassExpr:
		w.classBody(n)
	case *ast.PrivateFieldInit:
		w.expr(n.Value) // a synthesized `this.#x = <init>` — the init may own an eval
		// Other leaf nodes (Ident, literals, this, super) have nothing to traverse.
	}
}

// classBody walks a class's enclosing-scope expressions (the heritage and computed member keys, where
// an eval is owned by the surrounding function) and reports each member function scope (ctor /
// field-init / static-init / methods) as a child function — a boundary the walk does not descend into,
// just like a nested function. So an eval directly in a method body / field initializer makes that
// member the eval-owner (EnvResolved), not the surrounding scope.
func (w *evalWalker) classBody(ce *ast.ClassExpr) {
	w.expr(ce.Super)
	for _, m := range ce.Methods {
		if m.Computed {
			w.expr(m.KeyExpr) // a computed key evaluates in the enclosing scope (compiled there)
		}
	}
	for _, f := range ce.Fields {
		if f.Computed {
			w.expr(f.KeyExpr) // a field's computed key also evaluates in the enclosing scope
		}
	}
	for _, c := range classMemberScopes(ce) {
		w.fn(c)
	}
}

func (w *evalWalker) exprs(es []ast.Expr) {
	for _, e := range es {
		w.expr(e)
	}
}
