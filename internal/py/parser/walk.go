package parser

// Inspect visits n and the statements, expressions and patterns under it in source order, calling
// fn before each one's children; fn returning false skips them.
func Inspect(n any, fn func(any) bool) {
	if n == nil || !fn(n) {
		return
	}
	exprs := func(es []Expr) {
		for _, e := range es {
			if e != nil {
				Inspect(e, fn)
			}
		}
	}
	stmts := func(ss []Stmt) {
		for _, s := range ss {
			Inspect(s, fn)
		}
	}
	opt := func(e Expr) {
		if e != nil {
			Inspect(e, fn)
		}
	}
	args := func(a *Arguments) {
		if a == nil {
			return
		}
		exprs(a.Defaults)
		exprs(a.KwDefaults)
		for _, an := range a.Annotations {
			opt(an.Ann)
		}
	}
	keywords := func(ks []*Keyword) {
		for _, k := range ks {
			opt(k.Value)
		}
	}
	comps := func(gs []*Comprehension) {
		for _, g := range gs {
			opt(g.Iter)
			opt(g.Target)
			exprs(g.Ifs)
		}
	}
	switch n := n.(type) {
	case *Module:
		stmts(n.Body)
	case *ExprStmt:
		opt(n.Value)
	case *Assign:
		opt(n.Value)
		exprs(n.Targets)
	case *AnnAssign:
		opt(n.Target)
		opt(n.Annotation)
		opt(n.Value)
	case *AugAssign:
		opt(n.Target)
		opt(n.Value)
	case *Return:
		opt(n.Value)
	case *If:
		opt(n.Test)
		stmts(n.Body)
		stmts(n.Else)
	case *While:
		opt(n.Test)
		stmts(n.Body)
		stmts(n.Else)
	case *For:
		opt(n.Iter)
		opt(n.Target)
		stmts(n.Body)
		stmts(n.Else)
	case *FunctionDef:
		exprs(n.Decorators)
		args(n.Args)
		opt(n.Returns)
		stmts(n.Body)
	case *TypeAlias:
		opt(n.Value)
	case *ClassDef:
		exprs(n.Decorators)
		exprs(n.Bases)
		keywords(n.Keywords)
		stmts(n.Body)
	case *With:
		for _, it := range n.Items {
			opt(it.Context)
			opt(it.Vars)
		}
		stmts(n.Body)
	case *Delete:
		exprs(n.Targets)
	case *Match:
		opt(n.Subject)
		for _, c := range n.Cases {
			Inspect(c.Pattern, fn)
			opt(c.Guard)
			stmts(c.Body)
		}
	case *Try:
		stmts(n.Body)
		for _, h := range n.Handlers {
			opt(h.Type)
			stmts(h.Body)
		}
		stmts(n.Else)
		stmts(n.Finally)
	case *Raise:
		opt(n.Exc)
		opt(n.Cause)
	case *Assert:
		opt(n.Test)
		opt(n.Msg)
	case *BinOp:
		opt(n.Left)
		opt(n.Right)
	case *UnaryOp:
		opt(n.Operand)
	case *BoolOp:
		exprs(n.Values)
	case *Compare:
		opt(n.Left)
		exprs(n.Comparators)
	case *IfExp:
		opt(n.Test)
		opt(n.Body)
		opt(n.Else)
	case *Call:
		opt(n.Func)
		exprs(n.Args)
		keywords(n.Keywords)
	case *Lambda:
		args(n.Args)
		opt(n.Body)
	case *Intrinsic:
		exprs(n.Args)
	case *Await:
		opt(n.Value)
	case *Yield:
		opt(n.Value)
	case *YieldFrom:
		opt(n.Value)
	case *NamedExpr:
		opt(n.Value)
	case *JoinedStr:
		exprs(n.Values)
	case *FormattedValue:
		opt(n.Value)
		if n.Spec != nil {
			Inspect(n.Spec, fn)
		}
	case *Starred:
		opt(n.Value)
	case *Attribute:
		opt(n.Value)
	case *Subscript:
		opt(n.Value)
		opt(n.Index)
	case *Slice:
		opt(n.Lower)
		opt(n.Upper)
		opt(n.Step)
	case *List:
		exprs(n.Elts)
	case *Tuple:
		exprs(n.Elts)
	case *Set:
		exprs(n.Elts)
	case *Dict:
		for i := range n.Values {
			opt(n.Keys[i])
			opt(n.Values[i])
		}
	case *ListComp:
		comps(n.Generators)
		opt(n.Elt)
	case *SetComp:
		comps(n.Generators)
		opt(n.Elt)
	case *DictComp:
		comps(n.Generators)
		opt(n.Key)
		opt(n.Value)
	case *GeneratorExp:
		comps(n.Generators)
		opt(n.Elt)
	case *MatchValue:
		opt(n.Value)
	case *MatchSequence:
		for _, p := range n.Patterns {
			Inspect(p, fn)
		}
	case *MatchMapping:
		exprs(n.Keys)
		for _, p := range n.Patterns {
			Inspect(p, fn)
		}
	case *MatchClass:
		opt(n.Cls)
		for _, p := range append(append([]Pattern(nil), n.Patterns...), n.KwdPatterns...) {
			Inspect(p, fn)
		}
	case *MatchAs:
		if n.Pattern != nil {
			Inspect(n.Pattern, fn)
		}
	case *MatchOr:
		for _, p := range n.Patterns {
			Inspect(p, fn)
		}
	}
}
