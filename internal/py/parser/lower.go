package parser

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"strconv"
	"strings"
)

// Lowering (docs/56 §7.93) makes the tree the source spells into what the compiler takes: names
// mangled inside class bodies, annotated assignments turned into assignments and __annotations__
// stores (annotations kept as strings under `from __future__ import annotations`), a module's or
// class body's docstring into its __doc__ assignment, and try/except* desugared. A tree from source
// and one compile() is given lower alike.

// LowerMode is what a module was compiled as.
type LowerMode int

const (
	LowerExec        LowerMode = iota // a module: docstring and annotations set up
	LowerSingle                       // compile()'s 'single': no docstring, annotations set up
	LowerInteractive                  // a REPL entry: neither
)

type lowerer struct {
	classes []string // the enclosing class bodies' names, innermost last
	funcs   []bool   // per enclosing function or lambda (true) or class body (false)
	ann     []bool   // per module or class body: whether it stores an annotation
	future  bool     // `from __future__ import annotations` seen
	hidden  int      // numbers the names an except* desugaring introduces
	leading map[*ImportFrom]bool
}

// Lower lowers mod in place and returns it.
func Lower(mod *Module, mode LowerMode) (out *Module, err error) {
	defer func() {
		if r := recover(); r != nil {
			se, ok := r.(*SyntaxError)
			if !ok {
				panic(r)
			}
			out, err = nil, se
		}
	}()
	l := &lowerer{ann: []bool{false}}
	l.futures(mod.Body)
	mod.Body = l.stmts(mod.Body)
	switch mode {
	case LowerExec:
		mod.Body = withAnnotations(docAssign(mod.Body), l.ann[0])
	case LowerSingle:
		mod.Body = withAnnotations(mod.Body, l.ann[0])
	}
	return mod, nil
}

// futures is future_parse (Python/future.c): the `from __future__` statements that lead the module
// after its docstring, whose features it checks. Only these may appear.
func (l *lowerer) futures(body []Stmt) {
	l.leading = map[*ImportFrom]bool{}
	i := 0
	if len(body) > 0 {
		if e, ok := body[0].(*ExprStmt); ok {
			if _, ok := e.Value.(*Str); ok {
				i = 1
			}
		}
	}
	for ; i < len(body); i++ {
		s, ok := body[i].(*ImportFrom)
		if !ok || s.Module != "__future__" {
			return
		}
		for k := range s.Names {
			switch a := s.Names[k]; a.Name {
			case "nested_scopes", "generators", "division", "absolute_import", "with_statement", "print_function",
				"unicode_literals", "barry_as_FLUFL", "generator_stop":
			case "annotations":
				l.future = true
			case "braces":
				panic(&SyntaxError{Line: s.At, Msg: "not a chance", Where: &s.Span, Compile: true})
			default:
				name := a.Name
				if len(name) > 100 {
					name = name[:100]
				}
				panic(&SyntaxError{Line: s.At, Msg: "future feature " + name + " is not defined", Where: &s.Span, Compile: true})
			}
		}
		l.leading[s] = true
	}
}

// mangle is id as CPython's compiler spells it inside the innermost enclosing class: __x becomes
// _Cls__x (the class name without its leading underscores) unless it ends in __ or has a dot.
func (l *lowerer) mangle(id string) string {
	if len(l.classes) == 0 || !strings.HasPrefix(id, "__") || strings.HasSuffix(id, "__") || strings.Contains(id, ".") {
		return id
	}
	cls := strings.TrimLeft(l.classes[len(l.classes)-1], "_")
	if cls == "" {
		return id
	}
	return "_" + cls + id
}

func (l *lowerer) inFunc() bool { return len(l.funcs) > 0 && l.funcs[len(l.funcs)-1] }

func (l *lowerer) fail(at Pos, msg string) { panic(&SyntaxError{Line: at, Msg: msg}) }

func (l *lowerer) stmts(body []Stmt) []Stmt {
	var out []Stmt
	for _, s := range body {
		out = append(out, l.stmt(s)...)
	}
	return out
}

func (l *lowerer) stmt(s Stmt) []Stmt {
	switch s := s.(type) {
	case *ExprStmt:
		s.Value = l.expr(s.Value)
	case *Assign:
		for i := range s.Targets {
			s.Targets[i] = l.expr(s.Targets[i])
		}
		s.Value = l.expr(s.Value)
	case *AugAssign:
		s.Target, s.Value = l.expr(s.Target), l.expr(s.Value)
	case *AnnAssign:
		return l.annAssign(s)
	case *Return:
		s.Value = l.expr(s.Value)
	case *If:
		s.Test = l.expr(s.Test)
		s.Body, s.Else = l.stmts(s.Body), l.stmts(s.Else)
	case *While:
		s.Test = l.expr(s.Test)
		s.Body, s.Else = l.stmts(s.Body), l.stmts(s.Else)
	case *For:
		s.Target, s.Iter = l.expr(s.Target), l.expr(s.Iter)
		s.Body, s.Else = l.stmts(s.Body), l.stmts(s.Else)
	case *FunctionDef:
		l.exprs(s.Decorators)
		if b := l.mangle(s.Name); b != s.Name {
			s.Bind = b
		}
		l.typeParams(s.TypeParams)
		l.arguments(s.Args)
		if s.Returns != nil {
			s.Returns = l.keptAnnotation(l.expr(s.Returns))
		}
		l.funcs = append(l.funcs, true)
		s.Body = l.stmts(s.Body)
		l.funcs = l.funcs[:len(l.funcs)-1]
	case *ClassDef:
		l.exprs(s.Decorators)
		if b := l.mangle(s.Name); b != s.Name {
			s.Bind = b
		}
		l.typeParams(s.TypeParams)
		l.exprs(s.Bases)
		l.keywords(s.Keywords)
		l.classes = append(l.classes, s.Name)
		l.funcs, l.ann = append(l.funcs, false), append(l.ann, false)
		s.Body = withAnnotations(docAssign(l.stmts(s.Body)), l.ann[len(l.ann)-1])
		l.funcs, l.ann = l.funcs[:len(l.funcs)-1], l.ann[:len(l.ann)-1]
		l.classes = l.classes[:len(l.classes)-1]
	case *TypeAlias:
		s.Name = l.expr(s.Name).(*Name)
		l.typeParams(s.TypeParams)
		s.Value = l.expr(s.Value)
	case *Global:
		for i, n := range s.Names {
			s.Names[i] = l.mangle(n)
		}
	case *Nonlocal:
		for i, n := range s.Names {
			s.Names[i] = l.mangle(n)
		}
	case *With:
		for i := range s.Items {
			s.Items[i].Context = l.expr(s.Items[i].Context)
			s.Items[i].Vars = l.expr(s.Items[i].Vars)
		}
		s.Body = l.stmts(s.Body)
	case *Delete:
		l.exprs(s.Targets)
	case *Import:
		for i := range s.Names {
			l.alias(&s.Names[i])
		}
	case *ImportFrom:
		if s.Module == "__future__" && s.Level == 0 && !l.leading[s] {
			panic(&SyntaxError{Line: s.At, Msg: "from __future__ imports must occur at the beginning of the file", Where: &s.Span, Compile: true})
		}
		for i := range s.Names {
			l.alias(&s.Names[i])
		}
	case *Match:
		s.Subject = l.expr(s.Subject)
		for _, c := range s.Cases {
			c.Pattern = l.pattern(c.Pattern)
			c.Guard = l.expr(c.Guard)
			c.Body = l.stmts(c.Body)
		}
	case *Try:
		s.Body = l.stmts(s.Body)
		for _, h := range s.Handlers {
			h.Type = l.expr(h.Type)
			h.Name = l.mangle(h.Name)
			h.Body = l.stmts(h.Body)
		}
		s.Else, s.Finally = l.stmts(s.Else), l.stmts(s.Finally)
		if s.Star {
			return []Stmt{l.exceptStar(s)}
		}
	case *Raise:
		s.Exc, s.Cause = l.expr(s.Exc), l.expr(s.Cause)
	case *Assert:
		s.Test, s.Msg = l.expr(s.Test), l.expr(s.Msg)
	}
	return []Stmt{s}
}

// alias binds the name an import binds: its `as` name, else a mangled plain name.
func (l *lowerer) alias(a *Alias) {
	if a.AsName != "" {
		a.AsName = l.mangle(a.AsName)
	} else if a.Name != "*" {
		if m := l.mangle(a.Name); m != a.Name {
			a.AsName = m
		}
	}
}

func (l *lowerer) exprs(es []Expr) {
	for i := range es {
		es[i] = l.expr(es[i])
	}
}

func (l *lowerer) keywords(ks []*Keyword) {
	for _, k := range ks {
		k.Value = l.expr(k.Value)
	}
}

func (l *lowerer) typeParams(tps []*TypeParam) {
	for _, tp := range tps {
		tp.Name = l.mangle(tp.Src)
		tp.Bound = l.expr(tp.Bound)
	}
}

// arguments mangles a parameter list's names and lowers its defaults and annotations.
func (l *lowerer) arguments(a *Arguments) {
	if a == nil {
		return
	}
	for _, names := range [][]string{a.PosOnly, a.Args, a.KwOnly} {
		for i, n := range names {
			names[i] = l.mangle(n)
		}
	}
	src := a.VarArg
	a.VarArg, a.KwArg = l.mangle(a.VarArg), l.mangle(a.KwArg)
	l.exprs(a.Defaults)
	l.exprs(a.KwDefaults)
	for i := range a.Annotations {
		an := &a.Annotations[i]
		star := src != "" && an.Name == src
		an.Name = l.mangle(an.Name)
		if st, ok := an.Ann.(*Starred); ok && star {
			an.Ann = l.starAnnotation(st)
			continue
		}
		an.Ann = l.keptAnnotation(l.expr(an.Ann))
	}
}

// keptAnnotation is an annotation as a function keeps it: the expression, or under
// `from __future__ import annotations` its source text.
func (l *lowerer) keptAnnotation(e Expr) Expr {
	if !l.future {
		return e
	}
	s, ok := Unparse(e)
	if !ok {
		l.fail(e.Line(), "annotation is too complex to keep as a string")
	}
	return &Str{At: e.Line(), S: s}
}

// starAnnotation is *args's starred annotation (PEP 646): *Ts evaluates as (*Ts,)[0], an unpacked
// Ts, as CPython compiles it.
func (l *lowerer) starAnnotation(st *Starred) Expr {
	at := st.At
	e := l.expr(st.Value)
	if l.future {
		s, ok := Unparse(e)
		if !ok {
			l.fail(at, "annotation is too complex to keep as a string")
		}
		return &Str{At: at, S: "*" + s}
	}
	return &Subscript{At: at, Value: &Tuple{At: at, Elts: []Expr{&Starred{At: at, Value: e}}}, Index: &Int{At: at}}
}

// annAssign is compiler_annassign: the value assigned first; a simple name declared, and in a module
// or class body its annotation stored in __annotations__ (a string under the annotations future);
// an attribute or subscript target with no value evaluated for its object (and subscript); and a
// target that is not a simple name evaluated for its annotation in a module or class body.
func (l *lowerer) annAssign(s *AnnAssign) []Stmt {
	target := l.expr(s.Target)
	ann := l.expr(s.Annotation)
	at := target.Line()
	var out []Stmt
	eval := func(e Expr) { out = append(out, &ExprStmt{At: at, Value: e, Discard: true}) }
	name, isName := target.(*Name)
	if isName && s.Simple {
		out = append(out, &AnnDecl{At: at, Span: s.Span, Id: name.Id})
	}
	if s.Value != nil {
		out = append(out, &Assign{At: at, Targets: []Expr{target}, Value: l.expr(s.Value)})
	}
	switch t := target.(type) {
	case *Name:
		if s.Simple && !l.inFunc() {
			if l.future {
				str, ok := Unparse(ann)
				if !ok {
					l.fail(at, "annotation is too complex to keep as a string")
				}
				ann = &Str{At: at, S: str}
			}
			l.ann[len(l.ann)-1] = true
			key := &Subscript{At: at, Value: &Name{At: at, Id: "__annotations__"}, Index: &Str{At: at, S: t.Id}}
			out = append(out, &Assign{At: at, Targets: []Expr{key}, Value: ann})
		}
	case *Attribute:
		if s.Value == nil {
			if t.Attr == "__debug__" {
				// compiler_annassign's forbidden_name, at the statement.
				panic(&SyntaxError{Line: at, Msg: "cannot assign to __debug__", Where: &s.Span, Compile: true})
			}
			eval(t.Value)
		}
	case *Subscript:
		if s.Value == nil {
			eval(t.Value)
			var subscr func(e Expr)
			subscr = func(e Expr) {
				switch e := e.(type) {
				case *Slice:
					for _, x := range []Expr{e.Lower, e.Upper, e.Step} {
						if x != nil {
							eval(x)
						}
					}
				case *Tuple:
					for _, x := range e.Elts {
						subscr(x)
					}
				default:
					eval(e)
				}
			}
			subscr(t.Index)
		}
	}
	if !(isName && s.Simple) && !l.future && !l.inFunc() {
		eval(ann)
	}
	if len(out) == 0 {
		out = append(out, &Pass{At: at})
	}
	return out
}

func (l *lowerer) expr(e Expr) Expr {
	switch e := e.(type) {
	case nil:
		return nil
	case *Name:
		if m := l.mangle(e.Id); m != e.Id {
			e.Src, e.Id = e.Id, m
		}
	case *Attribute:
		e.Value = l.expr(e.Value)
		if m := l.mangle(e.Attr); m != e.Attr {
			e.Src, e.Attr = e.Attr, m
		}
	case *BinOp:
		e.Left, e.Right = l.expr(e.Left), l.expr(e.Right)
	case *UnaryOp:
		e.Operand = l.expr(e.Operand)
	case *BoolOp:
		l.exprs(e.Values)
	case *Compare:
		e.Left = l.expr(e.Left)
		l.exprs(e.Comparators)
	case *IfExp:
		e.Test, e.Body, e.Else = l.expr(e.Test), l.expr(e.Body), l.expr(e.Else)
	case *Call:
		e.Func = l.expr(e.Func)
		l.exprs(e.Args)
		l.keywords(e.Keywords)
	case *Lambda:
		l.arguments(e.Args)
		l.funcs = append(l.funcs, true)
		e.Body = l.expr(e.Body)
		l.funcs = l.funcs[:len(l.funcs)-1]
	case *Await:
		e.Value = l.expr(e.Value)
	case *Yield:
		e.Value = l.expr(e.Value)
	case *YieldFrom:
		e.Value = l.expr(e.Value)
	case *NamedExpr:
		e.Target = l.expr(e.Target).(*Name)
		e.Value = l.expr(e.Value)
	case *JoinedStr:
		l.exprs(e.Values)
	case *FormattedValue:
		e.Value = l.expr(e.Value)
		if e.Spec != nil {
			e.Spec = l.expr(e.Spec).(*JoinedStr)
		}
	case *Starred:
		e.Value = l.expr(e.Value)
	case *Subscript:
		e.Value, e.Index = l.expr(e.Value), l.expr(e.Index)
	case *List:
		l.exprs(e.Elts)
	case *Tuple:
		l.exprs(e.Elts)
	case *Set:
		l.exprs(e.Elts)
	case *Dict:
		l.exprs(e.Keys)
		l.exprs(e.Values)
	case *ListComp:
		e.Elt = l.expr(e.Elt)
		l.comprehensions(e.Generators)
	case *SetComp:
		e.Elt = l.expr(e.Elt)
		l.comprehensions(e.Generators)
	case *GeneratorExp:
		e.Elt = l.expr(e.Elt)
		l.comprehensions(e.Generators)
	case *DictComp:
		e.Key, e.Value = l.expr(e.Key), l.expr(e.Value)
		l.comprehensions(e.Generators)
	case *Slice:
		e.Lower, e.Upper, e.Step = l.expr(e.Lower), l.expr(e.Upper), l.expr(e.Step)
	}
	return e
}

func (l *lowerer) comprehensions(gens []*Comprehension) {
	for _, c := range gens {
		c.Target, c.Iter = l.expr(c.Target), l.expr(c.Iter)
		l.exprs(c.Ifs)
	}
}

func (l *lowerer) pattern(pt Pattern) Pattern {
	switch pt := pt.(type) {
	case *MatchValue:
		pt.Value = l.expr(pt.Value)
	case *MatchSequence:
		l.patterns(pt.Patterns)
	case *MatchMapping:
		l.exprs(pt.Keys)
		l.patterns(pt.Patterns)
		pt.Rest = l.mangle(pt.Rest)
	case *MatchClass:
		pt.Cls = l.expr(pt.Cls)
		l.patterns(pt.Patterns)
		l.patterns(pt.KwdPatterns)
	case *MatchStar:
		pt.Name = l.mangle(pt.Name)
	case *MatchAs:
		if pt.Pattern != nil {
			pt.Pattern = l.pattern(pt.Pattern)
		}
		pt.Name = l.mangle(pt.Name)
	case *MatchOr:
		l.patterns(pt.Patterns)
	}
	return pt
}

func (l *lowerer) patterns(pts []Pattern) {
	for i := range pts {
		pts[i] = l.pattern(pts[i])
	}
}

// withAnnotations starts a body that holds annotations with `__annotations__ = {}`, before its
// docstring's assignment, as CPython's SETUP_ANNOTATIONS does.
func withAnnotations(body []Stmt, has bool) []Stmt {
	if !has {
		return body
	}
	at := Pos(0)
	if len(body) > 0 {
		at = body[0].Line()
	}
	return append([]Stmt{&SetupAnnotations{At: at}}, body...)
}

// docAssign turns a module's or class body's leading string literal, its docstring, into an
// assignment of __doc__.
func docAssign(body []Stmt) []Stmt {
	if len(body) > 0 {
		if e, ok := body[0].(*ExprStmt); ok {
			if s, ok := e.Value.(*Str); ok {
				out := append([]Stmt{&Assign{At: e.At, Targets: []Expr{&Name{At: e.At, Id: "__doc__"}}, Value: s, Docstring: true}}, body[1:]...)
				return out
			}
		}
	}
	return body
}

// reraiseMatched makes a clause's own bare raise statements raise the group the clause matched, as
// a bare raise in an except* clause does; one inside a nested handler, function or class is that
// construct's own.
// exceptStar desugars try/except* (docs/56 §7.33) into a plain try whose one handler runs the
// clauses through the runtime's except* protocol: each clause gets the part of what is left that
// its types match and runs handling it, exceptions its body raises are collected, and the end
// re-raises what remains (CPython's compiler_try_star_except). The protocol starts at the first
// clause's line, and its bookkeeping after a clause's body has no line (Pos 0), as CPython's.
func (l *lowerer) exceptStar(s *Try) Stmt {
	l.hidden++
	at := s.Handlers[0].At
	n := strconv.Itoa(l.hidden)
	eg, st, x := ".eg"+n, ".st"+n, ".x"+n
	name := func(id string) *Name { return &Name{Id: id} }
	call := func(fn uint16, args ...Expr) Expr { return &Intrinsic{Which: fn, Args: args} }
	body := []Stmt{&Assign{At: at, Targets: []Expr{name(st)}, Value: call(bytecode.PyIntrExceptStarBegin, name(eg))}}
	matched := ".m" + n
	for _, h := range s.Handlers {
		inner := []Stmt{&Assign{At: h.At, Targets: []Expr{name(matched)}, Value: call(bytecode.PyIntrExceptStarMatched, name(st))}}
		if h.Name != "" {
			inner = append(inner, &Assign{At: h.At, Targets: []Expr{name(h.Name)}, Value: name(matched)})
		}
		catch := &ExceptHandler{Type: call(bytecode.PyIntrBaseException), Name: x,
			Body: []Stmt{&ExprStmt{Value: call(bytecode.PyIntrExceptStarRaised, name(st), name(x))}}}
		handling := &Try{At: h.At, Body: h.Body, Handles: name(matched)}
		inner = append(inner, &Try{At: h.At, Body: []Stmt{handling}, Handlers: []*ExceptHandler{catch}})
		if h.Name != "" {
			inner = append(inner, &Assign{Targets: []Expr{name(h.Name)}, Value: &Const{V: "None"}},
				&Delete{Targets: []Expr{name(h.Name)}})
		}
		body = append(body, &If{At: h.At, Test: call(bytecode.PyIntrExceptStarMatch, name(st), h.Type), Body: inner})
	}
	body = append(body, &ExprStmt{At: NoLocation, Value: call(bytecode.PyIntrExceptStarEnd, name(st))})
	handler := &ExceptHandler{At: at, Type: call(bytecode.PyIntrBaseException), Name: eg, Body: body}
	return &Try{At: s.At, Body: s.Body, Handlers: []*ExceptHandler{handler}, Else: s.Else, Finally: s.Finally}
}
