package callsite

import (
	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/parser"
)

// Hint is which of V8's messages the site gets.
type Hint uint8

const (
	NotFound        Hint = iota // V8 names the value by type: "object is not iterable (cannot read property Symbol(Symbol.iterator))"
	Plain                       // the failure's own message: "o.f is not a function"
	NotIterable                 // "x is not iterable"
	CallNotIterable             // "f is not a function or its return value is not iterable"
	NotAsync                    // "x is not async iterable"
	CallNotAsync                // "f is not a function or its return value is not async iterable"
	SpreadCall                  // "Spread syntax requires ...iterable[Symbol.iterator] to be a function"
)

// Site is which instruction failed on a non-iterable source.
type Site uint8

const (
	GetIterator Site = iota // a for-of, an array pattern or a yield*
	Spread                  // a spread element of an array literal or of a call's arguments
)

// Iterable returns how V8 names the non-iterable source of the iteration site at off, a byte offset
// into text (see Callee), and which message it gets.
func Iterable(text string, top, module, strict bool, off int, site Site) (string, Hint) {
	p := printer{strict: strict}
	for _, w := range wrappers(top) {
		src := w.prefix + text + w.suffix
		prog, err := parser.ParseSyntax("callsite", src, top && module)
		if err != nil {
			continue
		}
		pos := ast.Pos(off + len(w.prefix) + 1)
		var name string
		hint := NotFound
		found := false
		walk(prog, func(n any, stack []any) bool {
			switch n := n.(type) {
			case *ast.ForOfStmt:
				if site == GetIterator && n.SourcePos == pos {
					name, hint = p.iterated(n.Source, n.Await)
					found = true
				}
			case *ast.ArrayLit:
				for _, el := range n.Elems {
					if sp, ok := el.(*ast.SpreadExpr); ok && site == Spread && sp.Pos == pos {
						name, hint = p.iterated(sp.X, false)
						found = true
					}
				}
			case *ast.CallExpr:
				if site == Spread && n.Pos == pos && hasSpread(n.Args) {
					hint, found = SpreadCall, true
				}
			case *ast.NewExpr:
				if site == Spread && n.Pos == pos && hasSpread(n.Args) {
					hint, found = SpreadCall, true
				}
			case *ast.YieldExpr:
				if site == GetIterator && n.Delegate && n.ArgPos == pos {
					name, hint = p.yieldStar(n, stack)
					found = true
				}
			case *ast.ArrayPat:
				at := n.Site
				if at == 0 {
					at = n.Pos
				}
				if site == GetIterator && at == pos {
					name, hint = p.arrayPatSource(n, stack, src)
					found = true
				}
			}
			return found
		})
		if found {
			return name, hint
		}
	}
	return "", NotFound
}

// iterated is how V8 names an iterated expression: a call by its callee, with the message saying the
// call may have returned the non-iterable.
func (p printer) iterated(e ast.Expr, async bool) (string, Hint) {
	switch n := e.(type) {
	case *ast.CallExpr:
		return p.render(n.Callee), pick(async, CallNotAsync, CallNotIterable)
	case *ast.NewExpr:
		return p.render(n.Callee), pick(async, CallNotAsync, CallNotIterable)
	case *ast.OptChainExpr:
		return p.iterated(n.Expr, async)
	}
	return p.render(e), pick(async, NotAsync, NotIterable)
}

func pick(async bool, a, s Hint) Hint {
	if async {
		return a
	}
	return s
}

// arrayPatSource is what V8 says about an array pattern's non-iterable source. It names the
// initializer of a declaration when the initializer's own position is where it begins (not inside
// parentheses or after its object), and the internal for-of value of a declaration head; every
// other pattern gets the message without a name.
func (p printer) arrayPatSource(pat *ast.ArrayPat, stack []any, src string) (string, Hint) {
	if len(stack) == 0 {
		return "", NotFound
	}
	switch parent := stack[len(stack)-1].(type) {
	case *ast.VarDecl:
		for _, b := range parent.Bindings {
			if b.Target == ast.Pat(pat) && b.Init != nil && startsAt(b.Init, b.InitPos, src) {
				return p.iterated(b.Init, false)
			}
		}
	case *ast.UsingDecl:
		for _, b := range parent.Bindings {
			if b.Target == ast.Pat(pat) && b.Init != nil && startsAt(b.Init, b.InitPos, src) {
				return p.iterated(b.Init, false)
			}
		}
	case *ast.ForOfStmt:
		if parent.Pat == ast.Pat(pat) && parent.Kind != "" {
			return ".for", NotIterable
		}
	}
	return "", NotFound
}

// startsAt reports whether V8 positions e, which begins at pos in src, at pos itself: an identifier,
// a literal, a prefix operation or a call of a name does; a member access, a binary operation or
// anything in parentheses does not.
func startsAt(e ast.Expr, pos ast.Pos, src string) bool {
	if i := int(pos) - 1; i >= 0 && i < len(src) && src[i] == '(' {
		return false
	}
	switch n := e.(type) {
	case *ast.Ident, *ast.NumberLit, *ast.StringLit, *ast.BoolLit, *ast.NullLit, *ast.BigIntLit,
		*ast.RegExpLit, *ast.ArrayLit, *ast.ObjectLit, *ast.FuncLit, *ast.ClassExpr, *ast.ThisExpr,
		*ast.UnaryExpr, *ast.AwaitExpr, *ast.YieldExpr, *ast.NewExpr:
		return true
	case *ast.UpdateExpr:
		return n.Prefix
	case *ast.CallExpr:
		return n.Pos == pos
	case *ast.TaggedTemplateExpr:
		return n.Pos == pos
	}
	return false
}

func hasSpread(args []ast.Expr) bool {
	for _, a := range args {
		if _, ok := a.(*ast.SpreadExpr); ok {
			return true
		}
	}
	return false
}

// walker visits every node under a root with the chain of nodes above it. The structs a parent walks
// in place (a Binding, a Param, a pattern property) are not nodes, so a pattern's parent is the node
// holding them.
type walker struct {
	stack []any
	visit func(n any, stack []any) bool
	done  bool
}

func walk(root any, visit func(n any, stack []any) bool) {
	w := &walker{visit: visit}
	w.VisitNode(root)
}

func (w *walker) VisitNode(child any) {
	if w.done {
		return
	}
	if w.visit(child, w.stack) {
		w.done = true
		return
	}
	if n, ok := child.(interface{ WalkChildren(ast.Visitor) }); ok {
		w.stack = append(w.stack, child)
		n.WalkChildren(w)
		w.stack = w.stack[:len(w.stack)-1]
	}
}

func (w *walker) VisitString(string) {}
