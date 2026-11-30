package compiler

import (
	"sort"
	"strings"

	"github.com/samyfodil/warp/internal/py/parser"
)

// Scopes are resolved before any code is emitted, as CPython's symtable does (docs/56 §7.6): each
// function's locals, the names it declares global or nonlocal, its free variables (locals of an
// enclosing function; a class body never encloses), and its cells (its own locals a nested function
// uses).

type scope struct {
	class     bool
	generator bool
	async     bool
	// comp marks a generator expression's or comprehension's own function, async when it awaits
	// (awaited, set by an await or an async for clause in it).
	comp    bool
	awaited bool
	// ann marks a PEP 695 annotation scope; annClass one in a class body, whose names are read
	// from the class namespace snapshot first (generics.go).
	ann       bool
	annClass  bool
	parent    *scope
	bound     map[string]bool // names the scope binds
	used      map[string]bool // names the scope reads or writes
	globals   map[string]bool
	nonlocals map[string]parser.Node // the nonlocal statement declaring each
	cells     map[string]bool
	flags     map[string]uint8 // symFlags, as the walk reaches each statement
	frees     []string
	children  []*scope
	at        parser.Node
	// compUses are the names a class body's inlined comprehensions read, which skip the class: a
	// function's around it, else globals.
	compUses map[string]bool
}

func newScope(parent *scope, at parser.Node, class bool) *scope {
	s := &scope{class: class, parent: parent, at: at, bound: map[string]bool{}, used: map[string]bool{},
		globals: map[string]bool{}, nonlocals: map[string]parser.Node{}, cells: map[string]bool{}, flags: map[string]uint8{}}
	if parent != nil {
		parent.children = append(parent.children, s)
	}
	return s
}

// Symbol flags, as CPython's symtable sets them while it walks a scope: a global or nonlocal
// statement checks the name's so far.
const (
	defParam uint8 = 1 << iota
	defLocal
	defUse
	defAnnot
)

func (s *scope) local(n string) bool { return s.bound[n] && !s.globals[n] && s.nonlocals[n] == nil }

func (s *scope) isFree(n string) bool {
	for _, f := range s.frees {
		if f == n {
			return true
		}
	}
	return false
}

// symtable walks a module and returns the scope of every function, lambda and class body.
func symtable(m *parser.Module) map[parser.Node]*scope {
	out := map[parser.Node]*scope{}
	w := &walker{out: out}
	w.stmts(m.Body)
	for _, s := range w.top {
		resolve(s)
	}
	return out
}

type walker struct {
	out  map[parser.Node]*scope
	cur  *scope // nil at module level
	comp []map[string]bool
	top  []*scope // scopes whose parent is the module
	// bodies are the comprehensions whose body is being walked, innermost last, back to the
	// enclosing def, lambda or class: where CPython's compiler allows an await.
	bodies []*compBody
	// modFlags are the module's symbol flags.
	modFlags map[string]uint8
	// comps are the comprehensions being walked, inlined or of their own function, innermost last;
	// iterExpr counts the comprehension iterables being walked, around the current scope too.
	comps    []*compFrame
	iterExpr int
}

// compFrame is a comprehension's iteration variables and the assignment expression targets its
// body names (CPython's DEF_COMP_ITER and DEF_NONLOCAL marks in the comprehension's symtable).
type compFrame struct {
	iters, walrus map[string]bool
}

// namedTarget is symtable_handle_namedexpr's target: bound in the nearest scope that is not a
// comprehension, nonlocal (global at module level) in the comprehensions between, with the
// conflicts CPython refuses.
func (w *walker) namedTarget(n *parser.Name) {
	if len(w.comps) == 0 {
		w.bind(n.Id)
		return
	}
	shown := n.Id
	if n.Src != "" {
		shown = n.Src
	}
	for i := len(w.comps) - 1; i >= 0; i-- {
		if w.comps[i].iters[n.Id] {
			syntaxErr("assignment expression cannot rebind comprehension iteration variable '"+shown+"'", n)
		}
	}
	w.comps[len(w.comps)-1].walrus[n.Id] = true
	s := w.cur
	var through []*scope
	for s != nil && s.comp {
		through = append(through, s)
		s = s.parent
	}
	if s != nil && s.class {
		syntaxErr("assignment expression within a comprehension cannot be used in a class body", n)
	}
	for _, c := range through {
		if s == nil {
			c.globals[n.Id] = true
		} else {
			c.nonlocals[n.Id] = n
		}
		c.used[n.Id] = true
	}
	if s == nil {
		if w.modFlags == nil {
			w.modFlags = map[string]uint8{}
		}
		w.modFlags[n.Id] |= defLocal
		return
	}
	s.bound[n.Id], s.used[n.Id] = true, true
	s.flags[n.Id] |= defLocal
}

// compIter marks a comprehension's iteration target names, refusing one an assignment expression
// in the same comprehension has named (NAMED_EXPR_COMP_INNER_LOOP_CONFLICT).
func (w *walker) compIter(e parser.Expr) {
	f := w.comps[len(w.comps)-1]
	switch e := e.(type) {
	case *parser.Name:
		if f.walrus[e.Id] {
			shown := e.Id
			if e.Src != "" {
				shown = e.Src
			}
			syntaxErr("comprehension inner loop cannot rebind assignment expression target '"+shown+"'", e)
		}
		f.iters[e.Id] = true
	case *parser.Tuple:
		for _, x := range e.Elts {
			w.compIter(x)
		}
	case *parser.List:
		for _, x := range e.Elts {
			w.compIter(x)
		}
	case *parser.Starred:
		w.compIter(e.Value)
	}
}

// pushComp enters a comprehension's frame; the function it returns leaves it.
func (w *walker) pushComp() func() {
	w.comps = append(w.comps, &compFrame{iters: map[string]bool{}, walrus: map[string]bool{}})
	return func() { w.comps = w.comps[:len(w.comps)-1] }
}

// iterable walks a comprehension's iterable, where no assignment expression may stand, even in a
// scope nested in it (symtable_enter_block passes ste_comp_iter_expr down).
func (w *walker) iterable(e parser.Expr) {
	w.iterExpr++
	w.expr(e)
	w.iterExpr--
}

// flags is the symbol flags of the scope being walked.
func (w *walker) flags() map[string]uint8 {
	if w.cur != nil {
		return w.cur.flags
	}
	if w.modFlags == nil {
		w.modFlags = map[string]uint8{}
	}
	return w.modFlags
}

// declare is symtable_visit_stmt's check of a global or nonlocal statement (kind) naming n: the
// scope must not have the name as a parameter, or used, annotated or assigned it before.
func (w *walker) declare(s parser.Stmt, n, kind string) {
	f := w.flags()[n]
	switch {
	case f&defParam != 0:
		syntaxErr("name '"+n+"' is parameter and "+kind, s)
	case f&defUse != 0:
		syntaxErr("name '"+n+"' is used prior to "+kind+" declaration", s)
	case f&defAnnot != 0:
		syntaxErr("annotated name '"+n+"' can't be "+kind, s)
	case f&defLocal != 0:
		syntaxErr("name '"+n+"' is assigned to before "+kind+" declaration", s)
	}
}

// compBody is a comprehension being walked, kind naming it as CPython's errors do; async once an
// await, an async for clause or an async comprehension in it makes it one.
type compBody struct {
	kind  string
	async bool
}

func (w *walker) open(at parser.Node, class bool) *scope {
	s := newScope(w.cur, at, class)
	if w.cur == nil {
		w.top = append(w.top, s)
	}
	w.out[at] = s
	return s
}

func (w *walker) bind(n string) {
	w.flags()[n] |= defLocal
	w.bindImport(n)
}

// bindImport binds n as an import does: DEF_IMPORT, which a global statement does not check.
func (w *walker) bindImport(n string) {
	if w.cur != nil {
		w.cur.bound[n] = true
		w.cur.used[n] = true
	}
}

func (w *walker) use(n string) {
	for _, c := range w.comp {
		if c[n] {
			return
		}
	}
	if len(w.comp) == 0 {
		w.flags()[n] |= defUse
	}
	if w.cur != nil {
		w.cur.used[n] = true
		if w.cur.class && len(w.comp) > 0 {
			if w.cur.compUses == nil {
				w.cur.compUses = map[string]bool{}
			}
			w.cur.compUses[n] = true
		}
	}
}

func (w *walker) target(e parser.Expr) {
	switch e := e.(type) {
	case *parser.Name:
		if len(w.comp) > 0 && w.comp[len(w.comp)-1][e.Id] {
			return
		}
		w.bind(e.Id)
	case *parser.Tuple:
		for _, x := range e.Elts {
			w.target(x)
		}
	case *parser.List:
		for _, x := range e.Elts {
			w.target(x)
		}
	case *parser.Starred:
		w.target(e.Value)
	default:
		w.expr(e)
	}
}

func (w *walker) function(at parser.Node, args *parser.Arguments, body func()) {
	w.enter(at, args, false, body)
}

// enter walks a function scope's body; a comprehension's own function (comp) keeps the
// comprehensions around it in view, as an assignment expression in it looks past them.
func (w *walker) enter(at parser.Node, args *parser.Arguments, comp bool, body func()) {
	saved, savedComp, savedBodies, savedComps := w.cur, w.comp, w.bodies, w.comps
	s := w.open(at, false)
	w.cur, w.comp, w.bodies = s, nil, nil
	if !comp {
		w.comps = nil
	}
	defer func() { w.comps = savedComps }()
	if args != nil {
		for _, list := range [][]string{args.PosOnly, args.Args, args.KwOnly, {args.VarArg}, {args.KwArg}} {
			for _, p := range list {
				if p != "" {
					s.bound[p] = true
					s.flags[p] |= defParam
				}
			}
		}
	}
	body()
	w.cur, w.comp, w.bodies = saved, savedComp, savedBodies
}

func (w *walker) arguments(a *parser.Arguments) {
	for _, d := range a.Defaults {
		w.expr(d)
	}
	for _, an := range a.Annotations {
		w.expr(an.Ann)
	}
	for _, d := range a.KwDefaults {
		if d != nil {
			w.expr(d)
		}
	}
}

func (w *walker) stmts(ss []parser.Stmt) {
	for _, s := range ss {
		w.stmt(s)
	}
}

func (w *walker) stmt(s parser.Stmt) {
	switch s := s.(type) {
	case *parser.ExprStmt:
		w.expr(s.Value)
	case *parser.Assign:
		w.expr(s.Value)
		for _, t := range s.Targets {
			w.target(t)
		}
	case *parser.AugAssign:
		w.expr(s.Value)
		if n, ok := s.Target.(*parser.Name); ok && w.cur != nil {
			w.cur.used[n.Id] = true
		}
		w.target(s.Target)
	case *parser.Return:
		if s.Value != nil {
			w.expr(s.Value)
		}
	case *parser.If:
		w.expr(s.Test)
		w.stmts(s.Body)
		w.stmts(s.Else)
	case *parser.While:
		w.expr(s.Test)
		w.stmts(s.Body)
		w.stmts(s.Else)
	case *parser.For:
		w.expr(s.Iter)
		w.target(s.Target)
		w.stmts(s.Body)
		w.stmts(s.Else)
	case *parser.Try:
		w.stmts(s.Body)
		for _, h := range s.Handlers {
			if h.Type != nil {
				w.expr(h.Type)
			}
			if h.Name != "" {
				w.bind(h.Name)
			}
			w.stmts(h.Body)
		}
		w.stmts(s.Else)
		w.stmts(s.Finally)
	case *parser.With:
		for _, it := range s.Items {
			w.expr(it.Context)
			if it.Vars != nil {
				w.target(it.Vars)
			}
		}
		w.stmts(s.Body)
	case *parser.Delete:
		for _, t := range s.Targets {
			w.target(t)
		}
	case *parser.Import:
		for _, a := range s.Names {
			w.bindImport(importBinding(a))
		}
	case *parser.ImportFrom:
		for _, a := range s.Names {
			if a.Name == "*" {
				if w.cur != nil {
					syntaxErrAt("import * only allowed at module level", s.At, a.Span)
				}
				continue
			}
			w.bindImport(importBinding(a))
		}
	case *parser.Match:
		w.expr(s.Subject)
		for _, c := range s.Cases {
			w.patternNames(c.Pattern)
			if c.Guard != nil {
				w.expr(c.Guard)
			}
			w.stmts(c.Body)
		}
	case *parser.Raise:
		if s.Exc != nil {
			w.expr(s.Exc)
		}
		if s.Cause != nil {
			w.expr(s.Cause)
		}
	case *parser.Assert:
		w.expr(s.Test)
		if s.Msg != nil {
			w.expr(s.Msg)
		}
	case *parser.Global:
		for _, n := range s.Names {
			w.declare(s, n, "global")
			if w.cur != nil {
				w.cur.globals[n] = true
			}
		}
	case *parser.Nonlocal:
		for _, n := range s.Names {
			w.declare(s, n, "nonlocal")
		}
		if w.cur == nil {
			syntaxErr("nonlocal declaration not allowed at module level", s)
		}
		for _, n := range s.Names {
			w.cur.nonlocals[n] = s
			w.cur.used[n] = true
		}
	case *parser.AnnDecl:
		if w.cur != nil && (w.cur.globals[s.Id] || w.cur.nonlocals[s.Id] != nil) {
			kind := "nonlocal"
			if w.cur.globals[s.Id] {
				kind = "global"
			}
			syntaxErr("annotated name '"+s.Id+"' can't be "+kind, s)
		}
		w.bind(s.Id)
		w.flags()[s.Id] |= defAnnot
	case *parser.FunctionDef:
		for _, d := range s.Decorators {
			w.expr(d)
		}
		if len(s.TypeParams) > 0 {
			w.bind(s.BindName())
			w.expr(lowerDef(s, w.inClass()))
			return
		}
		w.arguments(s.Args)
		if s.Returns != nil {
			w.expr(s.Returns)
		}
		w.bind(s.BindName())
		w.function(s, s.Args, func() {
			w.cur.async = s.Async
			w.stmts(s.Body)
		})
	case *parser.TypeAlias:
		w.bind(s.Name.Id)
		w.expr(lowerAlias(s, w.inClass()))
	case *parser.ClassDef:
		for _, d := range s.Decorators {
			w.expr(d)
		}
		if len(s.TypeParams) > 0 {
			w.bind(s.BindName())
			w.expr(lowerClass(s, w.inClass()))
			return
		}
		for _, b := range s.Bases {
			w.expr(b)
		}
		for _, k := range s.Keywords {
			w.expr(k.Value)
		}
		w.bind(s.BindName())
		saved, savedComp, savedBodies := w.cur, w.comp, w.bodies
		c := w.open(s, true)
		w.cur, w.comp, w.bodies = c, nil, nil
		w.stmts(s.Body)
		w.cur, w.comp, w.bodies = saved, savedComp, savedBodies
	}
}

// inClass reports a class body being walked: where an annotation scope reads the class namespace.
func (w *walker) inClass() bool { return w.cur != nil && w.cur.class }

func (w *walker) expr(e parser.Expr) {
	switch e := e.(type) {
	case *parser.AnnScope:
		for _, a := range e.Args {
			w.expr(a)
		}
		// One not called (a lazy bound or alias value) reads the snapshot of the scope around it.
		nested := e.InClass && !e.Called
		w.function(e, &parser.Arguments{Args: e.Params}, func() {
			w.cur.ann, w.cur.annClass = true, e.InClass
			if nested {
				w.use(classDictName)
			}
			w.stmts(e.Body)
		})
	case *parser.Intrinsic:
		for _, a := range e.Args {
			w.expr(a)
		}
	case *parser.Name:
		w.use(e.Id)
		if e.Id == "super" && w.cur != nil && !w.cur.class && !w.cur.ann {
			// A function naming super uses __class__, which a zero-argument super() reads.
			w.cur.used["__class__"] = true
		}
	case *parser.BinOp:
		w.expr(e.Left)
		w.expr(e.Right)
	case *parser.UnaryOp:
		w.expr(e.Operand)
	case *parser.BoolOp:
		for _, v := range e.Values {
			w.expr(v)
		}
	case *parser.Compare:
		w.expr(e.Left)
		for _, c := range e.Comparators {
			w.expr(c)
		}
	case *parser.IfExp:
		w.expr(e.Test)
		w.expr(e.Body)
		w.expr(e.Else)
	case *parser.Call:
		w.expr(e.Func)
		for _, a := range e.Args {
			w.expr(a)
		}
		for _, k := range e.Keywords {
			w.expr(k.Value)
		}
	case *parser.Starred:
		w.expr(e.Value)
	case *parser.NamedExpr:
		if w.iterExpr > 0 {
			syntaxErr("assignment expression cannot be used in a comprehension iterable expression", e)
		}
		w.expr(e.Value)
		w.namedTarget(e.Target)
	case *parser.JoinedStr:
		for _, v := range e.Values {
			w.expr(v)
		}
	case *parser.FormattedValue:
		w.expr(e.Value)
		if e.Spec != nil {
			w.expr(e.Spec)
		}
	case *parser.Attribute:
		w.expr(e.Value)
	case *parser.Subscript:
		w.expr(e.Value)
		w.expr(e.Index)
	case *parser.Slice:
		for _, x := range []parser.Expr{e.Lower, e.Upper, e.Step} {
			if x != nil {
				w.expr(x)
			}
		}
	case *parser.List:
		for _, x := range e.Elts {
			w.expr(x)
		}
	case *parser.Tuple:
		for _, x := range e.Elts {
			w.expr(x)
		}
	case *parser.Set:
		for _, x := range e.Elts {
			w.expr(x)
		}
	case *parser.Dict:
		for i := range e.Keys {
			w.expr(e.Keys[i])
			w.expr(e.Values[i])
		}
	case *parser.ListComp:
		w.comprehension(e, e.Generators, e.Elt)
	case *parser.SetComp:
		w.comprehension(e, e.Generators, e.Elt)
	case *parser.DictComp:
		w.comprehension(e, e.Generators, e.Key, e.Value)
	case *parser.GeneratorExp:
		// A scope of its own: the first iterable is evaluated outside, the rest inside, its targets
		// shadowing as in an inlined comprehension.
		w.iterable(e.Generators[0].Iter)
		// Its targets are locals of its own function, so a closure inside it can capture them.
		w.enter(e, &parser.Arguments{Args: []string{".0"}}, true, func() {
			w.cur.generator, w.cur.comp = true, true
			// Its body allows an await, which makes it an async generator expression, legal
			// anywhere; it does not make an enclosing comprehension async.
			w.bodies = append(w.bodies, &compBody{kind: "generator expression"})
			pop := w.pushComp()
			for i, g := range e.Generators {
				w.cur.awaited = w.cur.awaited || g.Async
				w.target(g.Target)
				w.compIter(g.Target)
				if i > 0 {
					w.iterable(g.Iter)
				}
				for _, c := range g.Ifs {
					w.expr(c)
				}
			}
			w.expr(e.Elt)
			pop()
			// An await or an async for makes it an async generator expression.
			w.cur.async = w.cur.awaited
		})
	case *parser.Yield:
		w.yield(e)
		if e.Value != nil {
			w.expr(e.Value)
		}
	case *parser.YieldFrom:
		if w.cur != nil && w.cur.async {
			syntaxErr("'yield from' inside async function", e)
		}
		w.yield(e)
		w.expr(e.Value)
	case *parser.Await:
		// compiler_visit_expr1's rule: a comprehension's body, or an async function.
		switch n := len(w.bodies); {
		case n > 0:
			w.bodies[n-1].async = true
		case w.cur == nil || w.cur.class:
			syntaxErr("'await' outside function", e)
		case !w.cur.async:
			syntaxErr("'await' outside async function", e)
		}
		if w.cur != nil {
			w.cur.awaited = true
		}
		w.expr(e.Value)
	case *parser.Lambda:
		w.arguments(e.Args)
		if len(w.comp) > 0 {
			w.lambdaInComp(e)
		}
		w.function(e, e.Args, func() { w.expr(e.Body) })
	}
}

func (w *walker) yield(at parser.Node) {
	if n := len(w.bodies); n > 0 {
		syntaxErr("'yield' inside "+w.bodies[n-1].kind, at)
	}
	if w.cur == nil || w.cur.class {
		syntaxErr("'yield' outside function", at)
	}
	w.cur.generator = true
}

// comprehension walks a comprehension: inlined, its targets shadowing outer names inside it, unless
// a function nested in it captures a target, when it gets a function scope of its own (as a
// generator expression has) and compiles as a function, so the target can be a cell.
func (w *walker) comprehension(node parser.Node, gens []*parser.Comprehension, elts ...parser.Expr) {
	c := &compBody{kind: "list comprehension"}
	switch node.(type) {
	case *parser.SetComp:
		c.kind = "set comprehension"
	case *parser.DictComp:
		c.kind = "dict comprehension"
	}
	// symtable_visit_comprehension's order: each target, then an inner iterable, then the ifs.
	body := func(w *walker) func() {
		return func() {
			w.bodies = append(w.bodies, c)
			defer func() { w.bodies = w.bodies[:len(w.bodies)-1] }()
			defer w.pushComp()()
			for i, g := range gens {
				c.async = c.async || g.Async
				w.target(g.Target)
				w.compIter(g.Target)
				if i > 0 {
					w.iterable(g.Iter)
				}
				for _, c := range g.Ifs {
					w.expr(c)
				}
			}
			for _, e := range elts {
				w.expr(e)
			}
		}
	}
	async := w.cur != nil && w.cur.async
	probe := &walker{out: map[parser.Node]*scope{}, iterExpr: w.iterExpr, comps: append([]*compFrame(nil), w.comps...)}
	probe.enter(node, &parser.Arguments{Args: []string{".0"}}, true, func() {
		probe.cur.comp = true
		probe.cur.async = async
		body(probe)()
	})
	if capturesLocal(probe.out[node]) {
		// A function of its own, a coroutine the enclosing function awaits when it awaits.
		w.iterable(gens[0].Iter)
		saved := w.comp
		w.comp = nil
		w.enter(node, &parser.Arguments{Args: []string{".0"}}, true, func() {
			w.cur.comp = true
			for _, g := range gens {
				w.cur.awaited = w.cur.awaited || g.Async
			}
			body(w)()
			w.cur.async = w.cur.awaited
		})
		w.comp = saved
		w.asyncComp(c, node)
		return
	}
	for _, g := range gens {
		if g.Async && w.cur != nil {
			w.cur.awaited = true
		}
	}
	w.iterable(gens[0].Iter)
	w.comp = append(w.comp, map[string]bool{})
	w.bodies = append(w.bodies, c)
	pop := w.pushComp()
	for i, g := range gens {
		c.async = c.async || g.Async
		w.compTargets(g.Target)
		w.compIter(g.Target)
		if i > 0 {
			w.iterable(g.Iter)
		}
		for _, x := range g.Ifs {
			w.expr(x)
		}
	}
	for _, e := range elts {
		w.expr(e)
	}
	pop()
	w.bodies = w.bodies[:len(w.bodies)-1]
	w.comp = w.comp[:len(w.comp)-1]
	w.asyncComp(c, node)
}

// asyncComp is compiler_comprehension's rule for an async list, set or dict comprehension: it
// makes the comprehension it is in async, else it needs an async function around it.
func (w *walker) asyncComp(c *compBody, at parser.Node) {
	if !c.async {
		return
	}
	if n := len(w.bodies); n > 0 {
		w.bodies[n-1].async = true
		return
	}
	if w.cur == nil || w.cur.class || !w.cur.async {
		syntaxErr("asynchronous comprehension outside of an asynchronous function", at)
	}
}

// capturesLocal reports whether a function nested in s, at any depth, uses a name s binds.
func capturesLocal(s *scope) bool {
	var uses func(c *scope) bool
	uses = func(c *scope) bool {
		for n := range c.used {
			if !c.bound[n] && s.bound[n] {
				return true
			}
		}
		for _, g := range c.children {
			if uses(g) {
				return true
			}
		}
		return false
	}
	for _, c := range s.children {
		if uses(c) {
			return true
		}
	}
	return false
}

func (w *walker) compTargets(e parser.Expr) {
	top := w.comp[len(w.comp)-1]
	switch e := e.(type) {
	case *parser.Name:
		top[e.Id] = true
	case *parser.Tuple:
		for _, x := range e.Elts {
			w.compTargets(x)
		}
	case *parser.List:
		for _, x := range e.Elts {
			w.compTargets(x)
		}
	}
}

// lambdaInComp refuses a lambda that captures a comprehension target, which would need the target
// to be a cell.
func (w *walker) lambdaInComp(l *parser.Lambda) {
	inner := &walker{out: map[parser.Node]*scope{}}
	inner.function(l, l.Args, func() { inner.expr(l.Body) })
	s := inner.out[l]
	for n := range s.used {
		if s.bound[n] {
			continue
		}
		for _, c := range w.comp {
			if c[n] {
				fail("a lambda capturing a comprehension variable", l)
			}
		}
	}
}

// resolve settles free variables top down: a name a function uses and does not bind is free when an
// enclosing function binds it, which makes it a cell there and passes it through every function in
// between.
func resolve(s *scope) {
	{
		names := make([]string, 0, len(s.used))
		for n := range s.used {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			if s.local(n) || s.globals[n] {
				continue
			}
			owner := enclosingOwner(s, n)
			if owner == nil {
				if at := s.nonlocals[n]; at != nil {
					syntaxErr("no binding for nonlocal '"+n+"' found", at)
				}
				continue
			}
			s.passCell(owner, n)
		}
		// A class body's comprehension reads a function's name around the class even where the
		// class binds the name or declares it global.
		names = names[:0]
		for n := range s.compUses {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			if owner := enclosingOwner(s, n); owner != nil && !s.isFree(n) {
				s.passCell(owner, n)
			}
		}
	}
	for _, c := range s.children {
		resolve(c)
	}
}

// passCell makes n a cell of owner and a free name of the scopes from s up to it. A class body in
// between passes the cell through to the methods it defines, and reads it itself when it does not
// assign the name.
func (s *scope) passCell(owner *scope, n string) {
	owner.cells[n] = true
	for p := s; p != owner; p = p.parent {
		if !p.isFree(n) {
			p.frees = append(p.frees, n)
		}
	}
}

// enclosingOwner is the nearest enclosing function that binds n, skipping class bodies; for
// __class__ the nearest class body, whose implicit __class__ cell class creation fills with the new
// class (CPython's __classcell__).
func enclosingOwner(s *scope, n string) *scope {
	for p := s.parent; p != nil; p = p.parent {
		if p.class {
			if n == "__class__" {
				return p
			}
			continue
		}
		if p.local(n) {
			return p
		}
		if p.globals[n] {
			return nil
		}
	}
	return nil
}

// patternNames walks a match pattern: its captures bind, its values are uses.
func (w *walker) patternNames(p parser.Pattern) {
	switch p := p.(type) {
	case *parser.MatchValue:
		w.expr(p.Value)
	case *parser.MatchSequence:
		for _, x := range p.Patterns {
			w.patternNames(x)
		}
	case *parser.MatchMapping:
		for i := range p.Keys {
			w.expr(p.Keys[i])
			w.patternNames(p.Patterns[i])
		}
		if p.Rest != "" {
			w.bind(p.Rest)
		}
	case *parser.MatchClass:
		w.expr(p.Cls)
		for _, x := range append(append([]parser.Pattern(nil), p.Patterns...), p.KwdPatterns...) {
			w.patternNames(x)
		}
	case *parser.MatchStar:
		if p.Name != "" {
			w.bind(p.Name)
		}
	case *parser.MatchAs:
		if p.Pattern != nil {
			w.patternNames(p.Pattern)
		}
		if p.Name != "" {
			w.bind(p.Name)
		}
	case *parser.MatchOr:
		for _, x := range p.Patterns {
			w.patternNames(x)
		}
	}
}

// importBinding is the name an import binds: its alias, or the module (for import, the first
// component of a dotted name).
func importBinding(a parser.Alias) string {
	if a.AsName != "" {
		return a.AsName
	}
	n, _, _ := strings.Cut(a.Name, ".")
	return n
}
