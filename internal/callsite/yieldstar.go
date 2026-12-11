package callsite

import (
	"strings"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/wtf8"
)

// yieldStar is what V8's CallPrinter prints once it finds y, the yield* whose operand is where the
// failure is, under stack (outermost first): "yield* " and the operand as "(intermediate value)".
// That find is the one that does not end the printing, so V8 goes on to print what each node around
// y prints after the part holding it, up to the generator, and, in an async generator, the three
// statements its parser wraps the body in: the return after it, the catch block and the finally
// block. The source is then not iterable, or not async iterable in an async generator.
func yieldStar(y *ast.YieldExpr, stack []any) (string, Hint) {
	async := false
	for i := len(stack) - 1; i >= 0; i-- {
		if _, a, ok := generatorBody(stack[i], childAt(stack, i, y)); ok {
			async = a
			break
		}
	}
	var b strings.Builder
	b.WriteString("yield* " + intermediate)
	var child any = y
	for i := len(stack) - 1; i >= 0; i-- {
		parent := stack[i]
		if body, _, ok := generatorBody(parent, child); ok {
			b.WriteString(following(body, child))
			break
		}
		if u, ok := parent.(*ast.UnaryExpr); ok && u.Op == ast.TemplateToStringOp {
			// A template's substitution: V8 prints the ones after it, and nothing of the text.
			j, subs := templateOf(stack, i)
			if j >= 0 {
				seen := false
				for _, s := range subs {
					if seen {
						b.WriteString(render(s))
					}
					seen = seen || s == u.X
				}
				i, child = j, stack[j]
				continue
			}
		}
		b.WriteString(after(parent, child, stack[:i]))
		child = parent
	}
	if async {
		b.WriteString(strings.Repeat(intermediate, 3))
		return b.String(), NotAsync
	}
	return b.String(), NotIterable
}

// childAt is the node under stack[i] on the way down to y.
func childAt(stack []any, i int, y *ast.YieldExpr) any {
	if i+1 < len(stack) {
		return stack[i+1]
	}
	return y
}

// generatorBody is the body of n when n is the generator child is directly in, and whether it is an
// async generator.
func generatorBody(n, child any) ([]ast.Stmt, bool, bool) {
	switch n := n.(type) {
	case *ast.FuncLit:
		return n.Body, n.IsAsync, n.IsGenerator
	case *ast.FuncDecl:
		return n.Body, n.IsAsync, n.IsGenerator
	case *ast.ClassExpr:
		for i := range n.Methods {
			if m := &n.Methods[i]; m.IsGenerator && holds(m.Body, child) {
				return m.Body, m.IsAsync, true
			}
		}
	}
	return nil, false, false
}

// templateOf finds the template the substitution under stack[i] is part of: the index in stack of
// the node the parser made it into, and its substitutions in order.
func templateOf(stack []any, i int) (int, []ast.Expr) {
	for j := i - 1; j >= 0; j-- {
		switch n := stack[j].(type) {
		case *ast.BinaryExpr:
			continue
		case *ast.UnaryExpr:
			if n.Op == ast.TemplateConcatOp {
				return j, substitutionsOf(n.X, nil)
			}
		}
		break
	}
	return -1, nil
}

func substitutionsOf(e ast.Expr, subs []ast.Expr) []ast.Expr {
	switch n := e.(type) {
	case *ast.BinaryExpr:
		return substitutionsOf(n.Right, substitutionsOf(n.Left, subs))
	case *ast.UnaryExpr:
		if n.Op == ast.TemplateToStringOp {
			return append(subs, n.X)
		}
	}
	return subs
}

// after is what V8 prints of parent after child, the part of it it found the yield* in, as it visits
// the rest with the yield* found: a node it finds without printing is one "(intermediate value)", and
// one it finds to print prints itself. above is parent's ancestors.
func after(parent, child any, above []any) string {
	switch n := parent.(type) {
	case *ast.BlockStmt:
		return following(n.Body, child)
	case *ast.IfStmt:
		switch child {
		case any(n.Cond):
			return times(1 + present(n.Else))
		case any(n.Then):
			return times(present(n.Else))
		}
	case *ast.WhileStmt:
		if child == any(n.Cond) {
			return intermediate
		}
	case *ast.DoWhileStmt:
		if child == any(n.Body) {
			return intermediate
		}
	case *ast.ForStmt:
		if d, ok := n.Init.(*ast.VarDecl); ok && d.Kind != "var" && child == any(n.Init) {
			return intermediate // V8 makes a lexical loop a block of its declaration and the loop
		}
		parts := []any{n.Init, n.Test, n.Update, n.Body}
		for k, p := range parts {
			if p == child {
				rest := 0
				for _, q := range parts[k+1:] {
					rest += present(q)
				}
				return times(rest)
			}
		}
	case *ast.ForInStmt:
		switch child {
		case any(n.Source):
			return intermediate
		case any(n.Body):
			return ""
		}
		return intermediate + intermediate
	case *ast.ForOfStmt:
		switch child {
		case any(n.Source):
			return intermediate
		case any(n.Body):
			return ""
		}
		return render(n.Source) + intermediate
	case *ast.WithStmt:
		if child == any(n.Obj) {
			return intermediate
		}
	case *ast.TryStmt:
		catch, finally := times(boolInt(n.HasCatch)), times(boolInt(n.HasFinally))
		switch {
		case holds(n.Body, child):
			return following(n.Body, child) + catch + finally
		case holds(n.CatchBody, child):
			return following(n.CatchBody, child) + finally
		case holds(n.Finally, child):
			return following(n.Finally, child)
		}
	case *ast.SwitchStmt:
		var b strings.Builder
		in := child == any(n.Disc)
		for _, c := range n.Cases {
			if in {
				if c.Test != nil {
					b.WriteString(intermediate)
				}
				b.WriteString(times(count(c.Body)))
				continue
			}
			if child == any(c.Test) {
				b.WriteString(times(count(c.Body)))
				in = true
			} else if holds(c.Body, child) {
				b.WriteString(following(c.Body, child))
				in = true
			}
		}
		return b.String()
	case *ast.VarDecl:
		return declRest(n.Bindings, child, n.Kind == "var")
	case *ast.UsingDecl:
		return declRest(n.Bindings, child, false)
	case *ast.ClassExpr:
		if child == any(n.Super) {
			return times(len(n.Methods) + len(n.Fields))
		}
	case *ast.BinaryExpr:
		if len(above) > 0 {
			if a, ok := above[len(above)-1].(*ast.AssignExpr); ok && a.CompoundRead != nil && n.Left == a.CompoundRead {
				return "" // V8's compound assignment prints its value last
			}
		}
		if child == any(n.Left) {
			return " " + n.Op + " " + render(n.Right) + ")"
		}
		return ")"
	case *ast.UnaryExpr:
		return ")"
	case *ast.CondExpr:
		switch child {
		case any(n.Cond):
			return intermediate + intermediate
		case any(n.Then):
			return intermediate
		}
	case *ast.CallExpr:
		if child == any(n.Callee) {
			return ""
		}
		return times(argsAfter(n.Args, child))
	case *ast.NewExpr:
		return times(argsAfter(n.Args, child))
	case *ast.SuperCallExpr:
		return times(argsAfter(n.Args, child))
	case *ast.TaggedTemplateExpr:
		return times(argsAfter(n.Exprs, child))
	case *ast.MemberExpr:
		if child == any(n.Obj) {
			return memberRest(n.Key, n.KeyExpr, n.Computed, n.Optional)
		}
		return "]"
	case *ast.PrivateMemberExpr:
		if n.Optional {
			return "?.[#" + n.Name + "]"
		}
		return "[#" + n.Name + "]"
	case *ast.ArrayLit:
		var b strings.Builder
		seen := false
		for _, el := range n.Elems {
			if seen {
				b.WriteString(",")
				if el != nil {
					b.WriteString(render(el))
				} else {
					b.WriteString(intermediate) // a hole is V8's the-hole literal, which prints nothing
				}
			}
			seen = seen || (el != nil && el == child)
		}
		return b.String() + "]"
	case *ast.ObjectLit:
		rest, seen := 0, false
		for _, p := range n.Props {
			if seen {
				rest++
			}
			seen = seen || (p.Value != nil && p.Value == child) || (p.KeyExpr != nil && p.KeyExpr == child)
		}
		return times(rest) + "}"
	case *ast.SpreadExpr:
		return ")"
	case *ast.SeqExpr:
		var b strings.Builder
		seen := false
		for _, x := range n.Exprs {
			if seen {
				b.WriteString(" , " + render(x))
			}
			seen = seen || x == child
		}
		return b.String() + ")"
	case *ast.MemberAssignExpr:
		return storeRest(child, n.Obj, n.KeyExpr, n.Key, n.Computed)
	case *ast.CompoundMemberAssign:
		return storeRest(child, n.Obj, n.KeyExpr, n.Key, n.Computed)
	case *ast.PrivateMemberAssign:
		if child == any(n.Obj) {
			return "[#" + n.Name + "]" + intermediate
		}
	}
	return ""
}

// storeRest is what V8 prints of a store to a property after child: the rest of the property, and its
// value, found without printing.
func storeRest(child any, obj, keyExpr ast.Expr, key string, computed bool) string {
	switch child {
	case any(obj):
		return memberRest(key, keyExpr, computed, false) + intermediate
	case any(keyExpr):
		return "]" + intermediate
	}
	return ""
}

// memberRest is a property access as V8 prints it after its object.
func memberRest(key string, keyExpr ast.Expr, computed, optional bool) string {
	if !computed {
		return dot(optional) + key
	}
	if s, ok := keyExpr.(*ast.StringLit); ok {
		return dot(optional) + wtf8.Encode(s.Value)
	}
	if optional {
		return "?.[" + render(keyExpr) + "]"
	}
	return "[" + render(keyExpr) + "]"
}

// declRest is what V8 prints of a declaration after the binding holding child: an array pattern's
// value, which it finds to print, and a statement for each binding after it that initializes
// anything (a var with no initializer does not).
func declRest(bindings []ast.Binding, child any, isVar bool) string {
	var b strings.Builder
	seen := false
	for _, bd := range bindings {
		if seen {
			if !isVar || bd.Init != nil {
				b.WriteString(intermediate)
			}
			continue
		}
		switch {
		case bd.Init != nil && child == any(bd.Init):
			seen = true
		case bd.Target != nil && child == any(bd.Target):
			seen = true
			if _, ok := bd.Target.(*ast.ArrayPat); ok && bd.Init != nil {
				b.WriteString(render(bd.Init))
			} else if bd.Init != nil {
				b.WriteString(intermediate)
			}
		}
	}
	return b.String()
}

// following is what V8 prints of the statements after child in list: one find each.
func following(list []ast.Stmt, child any) string {
	for k, s := range list {
		if s == child {
			return times(count(list[k+1:]))
		}
	}
	return ""
}

// count is how many statements V8's statement list has for list: none for an empty statement or a
// function declaration, which its parser leaves out.
func count(list []ast.Stmt) int {
	n := 0
	for _, s := range list {
		switch s.(type) {
		case *ast.EmptyStmt, *ast.FuncDecl:
		default:
			n++
		}
	}
	return n
}

func holds(list []ast.Stmt, child any) bool {
	for _, s := range list {
		if s == child {
			return true
		}
	}
	return false
}

func argsAfter(args []ast.Expr, child any) int {
	for k, a := range args {
		if a == child {
			return len(args) - k - 1
		}
	}
	return 0
}

func present(x any) int {
	if x == nil {
		return 0
	}
	return 1
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func times(n int) string { return strings.Repeat(intermediate, n) }
