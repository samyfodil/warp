// Package callsite renders the call site a TypeError about a call names, as V8's CallPrinter does:
// "o.f is not a function", "(intermediate value).m is not a function". It re-parses the code of the
// function the error was thrown in, finds the call at the error's position, and prints its callee
// the way V8 prints it, which is neither the source text nor a full unparse.
package callsite

import (
	"strings"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// Kind is what failed at the site.
type Kind uint8

const (
	Call      Kind = iota // the callee of a call (or tagged template) is not callable
	Construct             // the callee of a new is not a constructor
)

const intermediate = "(intermediate value)"

// Callee returns what V8 prints for the callee of the call (or new) at off, a byte offset into
// text: the source of one function, or of a unit's top-level code when top is set (parsed as a
// module when module is). ok is false when no such call is found there.
func Callee(text string, top, module bool, off int, kind Kind) (string, bool) {
	for _, w := range wrappers(top) {
		prog, err := parser.ParseSyntax("callsite", w.prefix+text+w.suffix, top && module)
		if err != nil {
			continue
		}
		f := finder{pos: ast.Pos(off + len(w.prefix) + 1), kind: kind}
		f.VisitNode(prog)
		if f.found != nil {
			return render(f.found), true
		}
	}
	return "", false
}

type wrapper struct{ prefix, suffix string }

// wrappers are the ways a function's own source text parses: as an expression (a function, an arrow,
// a class whose constructor it is), as an object-literal method, or as a class member.
func wrappers(top bool) []wrapper {
	if top {
		return []wrapper{{}}
	}
	return []wrapper{{"(", ")"}, {"({", "})"}, {"(class {", "})"}}
}

// finder walks the tree for the call or new at pos and keeps its callee.
type finder struct {
	pos   ast.Pos
	kind  Kind
	found ast.Expr
}

func (f *finder) VisitNode(child any) {
	if f.found != nil {
		return
	}
	switch n := child.(type) {
	case *ast.CallExpr:
		if f.kind == Call && n.Pos == f.pos {
			f.found = n.Callee
			return
		}
	case *ast.TaggedTemplateExpr:
		if f.kind == Call && n.Pos == f.pos {
			f.found = n.Tag
			return
		}
	case *ast.NewExpr:
		if f.kind == Construct && n.Pos == f.pos {
			f.found = n.Callee
			return
		}
	}
	if n, ok := child.(interface{ WalkChildren(ast.Visitor) }); ok {
		n.WalkChildren(f)
	}
}

func (f *finder) VisitString(string) {}

// render is V8's Find(node, print=true) once the call is found: the node as it prints, or
// "(intermediate value)" for one that prints nothing.
func render(e ast.Expr) string {
	if s := visit(e); s != "" {
		return s
	}
	return intermediate
}

// visit is what V8's CallPrinter prints for e: a name, a member chain, an operator with its operands,
// and nothing for most other expressions. Where V8 visits children without printing them (a
// function's body statements, an object literal's values, a conditional's parts) each prints
// "(intermediate value)".
func visit(e ast.Expr) string {
	switch n := e.(type) {
	case *ast.Ident:
		return n.Name
	case *ast.ThisExpr:
		return "this"
	case *ast.NullLit:
		return "null"
	case *ast.BoolLit:
		if n.Value {
			return "true"
		}
		return "false"
	case *ast.NumberLit:
		return value.NumberToString(n.Value)
	case *ast.StringLit:
		return `"` + wtf8.Encode(n.Value) + `"`
	case *ast.RegExpLit:
		return "/" + n.Pattern + "/" + n.Flags
	case *ast.ArrayLit:
		parts := make([]string, len(n.Elems))
		for i, el := range n.Elems {
			if el != nil {
				parts[i] = render(el)
			}
		}
		return "[" + strings.Join(parts, ",") + "]"
	case *ast.ObjectLit:
		return "{" + strings.Repeat(intermediate, len(n.Props)) + "}"
	case *ast.SpreadExpr:
		return "(..." + render(n.X) + ")"
	case *ast.FuncLit:
		return strings.Repeat(intermediate, bodyLen(n))
	case *ast.ClassExpr:
		count := len(n.Methods) + len(n.Fields)
		if n.Super != nil {
			count++
		}
		if n.HasCtor {
			count++
		}
		return strings.Repeat(intermediate, count)
	case *ast.CondExpr, *ast.AwaitExpr, *ast.YieldExpr:
		return strings.Repeat(intermediate, partsOf(n))
	case *ast.OptChainExpr:
		return visit(n.Expr)
	case *ast.MemberExpr:
		return member(n.Obj, n.Key, n.KeyExpr, n.Computed, n.Optional)
	case *ast.SuperMemberExpr:
		return member(nil, n.Key, n.KeyExpr, n.Computed, false)
	case *ast.PrivateMemberExpr:
		dot := "["
		if n.Optional {
			dot = "?.["
		}
		return render(n.Obj) + dot + "#" + n.Name + "]"
	case *ast.CallExpr:
		return render(n.Callee) + "(...)"
	case *ast.TaggedTemplateExpr:
		return render(n.Tag) + "(...)"
	case *ast.NewExpr:
		return intermediate
	case *ast.SeqExpr:
		parts := make([]string, len(n.Exprs))
		for i, x := range n.Exprs {
			parts[i] = render(x)
		}
		return "(" + strings.Join(parts, " , ") + ")"
	case *ast.BinaryExpr:
		return "(" + render(n.Left) + " " + n.Op + " " + render(n.Right) + ")"
	case *ast.UnaryExpr:
		switch n.Op {
		case ast.TemplateConcatOp:
			return substitutions(n.X)
		case "typeof", "void", "delete":
			return "(" + n.Op + " " + render(n.X) + ")"
		}
		return "(" + n.Op + render(n.X) + ")"
	case *ast.UpdateExpr:
		var target string
		switch {
		case n.Target != nil:
			target = render(n.Target)
		case n.PrivTarget != nil:
			target = render(n.PrivTarget)
		default:
			target = n.Name
		}
		if n.Prefix {
			return "(" + n.Op + target + ")"
		}
		return "(" + target + n.Op + ")"
	case *ast.AssignExpr:
		return n.Name
	case *ast.MemberAssignExpr:
		return member(n.Obj, n.Key, n.KeyExpr, n.Computed, false)
	case *ast.CompoundMemberAssign:
		return member(n.Obj, n.Key, n.KeyExpr, n.Computed, false)
	case *ast.PrivateMemberAssign:
		return render(n.Obj) + "[#" + n.Name + "]"
	case *ast.SuperMemberAssign:
		return member(nil, n.Key, n.KeyExpr, n.Computed, false)
	case *ast.SuperMemberCompound:
		return member(nil, n.Key, n.KeyExpr, n.Computed, false)
	}
	return ""
}

// substitutions prints a template literal as V8 does: its substitutions, one after another, and none
// of its literal text. e is the `+` chain the parser desugars the template into.
func substitutions(e ast.Expr) string {
	switch n := e.(type) {
	case *ast.BinaryExpr:
		return substitutions(n.Left) + substitutions(n.Right)
	case *ast.UnaryExpr:
		if n.Op == ast.TemplateToStringOp {
			return render(n.X)
		}
	}
	return ""
}

// member prints a property access: a string key after a dot, anything else in brackets. A nil obj is
// super, which prints nothing of its own.
func member(obj ast.Expr, key string, keyExpr ast.Expr, computed, optional bool) string {
	base := intermediate
	if obj != nil {
		base = render(obj)
	}
	if !computed {
		return base + dot(optional) + key
	}
	if s, ok := keyExpr.(*ast.StringLit); ok {
		return base + dot(optional) + wtf8.Encode(s.Value)
	}
	open := "["
	if optional {
		open = "?.["
	}
	return base + open + render(keyExpr) + "]"
}

func dot(optional bool) string {
	if optional {
		return "?."
	}
	return "."
}

// bodyLen is the number of statements V8 visits in a function's body: a concise arrow body is one
// return statement.
func bodyLen(f *ast.FuncLit) int { return len(f.Body) }

// partsOf is how many child expressions V8 visits without printing them.
func partsOf(e ast.Expr) int {
	switch n := e.(type) {
	case *ast.CondExpr:
		return 3
	case *ast.AwaitExpr:
		return 1
	case *ast.YieldExpr:
		if n.Arg == nil {
			return 0
		}
		return 1
	}
	return 0
}
