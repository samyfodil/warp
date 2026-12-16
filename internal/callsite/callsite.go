// Package callsite renders the call site a TypeError about a call names, as V8's CallPrinter does:
// "o.f is not a function", "(intermediate value).m is not a function". It re-parses the code of the
// function the error was thrown in, finds the call at the error's position, and prints its callee
// the way V8 prints it, which is neither the source text nor a full unparse.
package callsite

import (
	"slices"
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
	Next                  // the next method of an iterator a spread, for-of, destructuring or yield* steps
)

const intermediate = "(intermediate value)"

// printer is V8's CallPrinter over the code of one function, strict when that code is strict mode
// code.
type printer struct{ strict bool }

// Callee returns what V8's CallPrinter prints for a failure of kind at off, a byte offset into text
// (the source of one function, or of a unit's top-level code when top is set, parsed as a module when
// module is; strict when it is strict mode code), and which message it gets. V8 looks for every kind
// of site at once, in the order it visits the tree: the yield* whose operand is at off, the spread,
// for-of or array destructuring whose iterated value is, and the call (or new) that is. NotFound when
// there is none.
func Callee(text string, top, module, strict bool, off int, kind Kind) (string, Hint) {
	p := printer{strict: strict}
	for _, w := range wrappers(top) {
		prog, err := parser.ParseSyntax("callsite", w.prefix+text+w.suffix, top && module)
		if err != nil {
			continue
		}
		pos := ast.Pos(off + len(w.prefix) + 1)
		name, hint := "", NotFound
		walk(prog, func(n any, stack []any) bool {
			name, hint = p.siteAt(n, stack, pos, kind)
			return hint != NotFound
		})
		if hint != NotFound {
			return name, hint
		}
	}
	return "", NotFound
}

// siteAt is what V8 prints when it visits n, under stack, for a failure of kind at pos.
func (p printer) siteAt(n any, stack []any, pos ast.Pos, kind Kind) (string, Hint) {
	switch n := n.(type) {
	case *ast.YieldExpr:
		if n.Delegate && n.ArgPos == pos {
			return p.yieldStar(n, stack)
		}
	case *ast.ArrayLit:
		for _, el := range n.Elems {
			if sp, ok := el.(*ast.SpreadExpr); ok && sp.Pos == pos {
				return p.iterated(sp.X, false)
			}
		}
	case *ast.ForOfStmt:
		if n.SourcePos == pos {
			return p.iterated(n.Source, n.Await)
		}
	case *ast.VarDecl:
		for _, b := range n.Bindings {
			if destructured(b.Target, b.Init, pos) {
				return p.iterated(b.Init, false)
			}
		}
	case *ast.DestructureAssign:
		if destructured(n.Target, n.Value, pos) {
			return p.iterated(n.Value, false)
		}
	case *ast.CallExpr:
		if kind != Construct && n.Pos == pos {
			return p.render(n.Callee), Plain
		}
	case *ast.TaggedTemplateExpr:
		if kind != Construct && n.Pos == pos {
			return p.render(n.Tag), Plain
		}
	case *ast.NewExpr:
		if kind != Call && n.Pos == pos {
			return p.render(n.Callee), Plain
		}
	case *ast.SuperCallExpr:
		if kind == Next && n.Pos == pos {
			return "super", Plain
		}
	}
	return "", NotFound
}

// destructured reports whether an array pattern takes v, a call at pos, apart, the one way a failure
// at a call's position finds the destructuring: V8 checks the value's position, which no other value
// a call can fail in shares.
func destructured(target ast.Pat, v ast.Expr, pos ast.Pos) bool {
	if _, ok := target.(*ast.ArrayPat); !ok {
		return false
	}
	at, ok := callPos(v)
	return ok && at == pos
}

func callPos(e ast.Expr) (ast.Pos, bool) {
	switch n := e.(type) {
	case *ast.CallExpr:
		return n.Pos, true
	case *ast.NewExpr:
		return n.Pos, true
	case *ast.TaggedTemplateExpr:
		return n.Pos, true
	case *ast.OptChainExpr:
		return callPos(n.Expr)
	}
	return 0, false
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

// render is V8's Find(node, print=true) once the call is found: the node as it prints, or
// "(intermediate value)" for one that prints nothing.
func (p printer) render(e ast.Expr) string {
	if s := p.visit(e); s != "" {
		return s
	}
	return intermediate
}

// visit is what V8's CallPrinter prints for e: a name, a member chain, an operator with its operands,
// and nothing for most other expressions. Where V8 visits children without printing them (a
// function's body statements, an object literal's values, a conditional's parts) each prints
// "(intermediate value)".
func (p printer) visit(e ast.Expr) string {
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
				parts[i] = p.render(el)
			}
		}
		return "[" + strings.Join(parts, ",") + "]"
	case *ast.ObjectLit:
		return "{" + strings.Repeat(intermediate, len(n.Props)) + "}"
	case *ast.SpreadExpr:
		return "(..." + p.render(n.X) + ")"
	case *ast.FuncLit:
		return strings.Repeat(intermediate, p.bodyLen(n))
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
		// A chain in parentheses: V8 visits it without printing (VisitOptionalChain's Find).
		return intermediate
	case *ast.MemberExpr:
		return p.member(n.Obj, n.Key, n.KeyExpr, n.Computed, n.Optional)
	case *ast.SuperMemberExpr:
		return p.member(nil, n.Key, n.KeyExpr, n.Computed, false)
	case *ast.PrivateMemberExpr:
		dot := "["
		if n.Optional {
			dot = "?.["
		}
		return p.render(n.Obj) + dot + "#" + n.Name + "]"
	case *ast.CallExpr:
		return p.render(n.Callee) + "(...)"
	case *ast.TaggedTemplateExpr:
		return p.render(n.Tag) + "(...)"
	case *ast.NewExpr:
		return intermediate
	case *ast.SeqExpr:
		parts := make([]string, len(n.Exprs))
		for i, x := range n.Exprs {
			parts[i] = p.render(x)
		}
		return "(" + strings.Join(parts, " , ") + ")"
	case *ast.BinaryExpr:
		return "(" + p.render(n.Left) + " " + n.Op + " " + p.render(n.Right) + ")"
	case *ast.UnaryExpr:
		switch n.Op {
		case ast.TemplateConcatOp:
			return p.substitutions(n.X)
		case "typeof", "void", "delete":
			return "(" + n.Op + " " + p.render(n.X) + ")"
		}
		return "(" + n.Op + p.render(n.X) + ")"
	case *ast.UpdateExpr:
		var target string
		switch {
		case n.Target != nil:
			target = p.render(n.Target)
		case n.PrivTarget != nil:
			target = p.render(n.PrivTarget)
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
		return p.member(n.Obj, n.Key, n.KeyExpr, n.Computed, false)
	case *ast.CompoundMemberAssign:
		return p.member(n.Obj, n.Key, n.KeyExpr, n.Computed, false)
	case *ast.PrivateMemberAssign:
		return p.render(n.Obj) + "[#" + n.Name + "]"
	case *ast.SuperMemberAssign:
		return p.member(nil, n.Key, n.KeyExpr, n.Computed, false)
	case *ast.SuperMemberCompound:
		return p.member(nil, n.Key, n.KeyExpr, n.Computed, false)
	}
	return ""
}

// substitutions prints a template literal as V8 does: its substitutions, one after another, and none
// of its literal text. e is the `+` chain the parser desugars the template into.
func (p printer) substitutions(e ast.Expr) string {
	switch n := e.(type) {
	case *ast.BinaryExpr:
		return p.substitutions(n.Left) + p.substitutions(n.Right)
	case *ast.UnaryExpr:
		if n.Op == ast.TemplateToStringOp {
			return p.render(n.X)
		}
	}
	return ""
}

// member prints a property access: a string key after a dot, anything else in brackets. A nil obj is
// super, which prints nothing of its own.
func (p printer) member(obj ast.Expr, key string, keyExpr ast.Expr, computed, optional bool) string {
	base := intermediate
	if obj != nil {
		base = p.render(obj)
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
	return base + open + p.render(keyExpr) + "]"
}

func dot(optional bool) string {
	if optional {
		return "?."
	}
	return "."
}

// bodyLen is the number of statements V8's parser makes of a function's body: its own, but for empty
// statements and function declarations, after a generator's initial yield (a concise arrow body is one
// return statement). Parameters that are not simple put their initialization block first, and then the
// rest is one block when the body's var scope declares anything (V8's Scope::FinalizeBlockScope keeps
// that scope).
func (p printer) bodyLen(f *ast.FuncLit) int {
	n := count(f.Body)
	if f.IsGenerator {
		n++
	}
	if simpleParams(f.Params, f.Rest) {
		return n
	}
	if p.declaresVars(f) {
		return 2
	}
	return 1 + n
}

func simpleParams(params []ast.Param, rest string) bool {
	if rest != "" {
		return false
	}
	for _, prm := range params {
		if prm.Pat != nil || prm.Default != nil || prm.Rest {
			return false
		}
	}
	return true
}

// declaresVars reports whether the var scope of f's body, with parameters that are not simple,
// declares a name: a declaration of its own, a var anywhere in it but nested functions, and in sloppy
// code a function in a nested block that Annex B hoists or a direct eval, which may declare any.
func (p printer) declaresVars(f *ast.FuncLit) bool {
	for _, s := range f.Body {
		switch s.(type) {
		case *ast.VarDecl, *ast.UsingDecl, *ast.FuncDecl, *ast.ClassDecl:
			return true
		}
	}
	v := &varScan{sloppy: !p.strict, params: map[string]bool{}}
	for _, prm := range f.Params {
		v.params[prm.Name] = true
	}
	for _, s := range f.Body {
		v.VisitNode(s)
	}
	return v.found
}

// varScan looks through a function's body for what declares a name in its var scope.
type varScan struct {
	sloppy bool
	params map[string]bool
	// lexical holds the names the blocks around the node being visited declare lexically, which a
	// function declaration in a block nested deeper may not be hoisted over.
	lexical []string
	found   bool
}

func (v *varScan) VisitNode(child any) {
	if v.found {
		return
	}
	switch n := child.(type) {
	case *ast.VarDecl:
		if n.Kind == "var" {
			v.found = true
			return
		}
	case *ast.ForInStmt:
		if n.Kind == "var" {
			v.found = true
			return
		}
	case *ast.ForOfStmt:
		if n.Kind == "var" {
			v.found = true
			return
		}
	case *ast.FuncDecl:
		v.found = v.sloppy && !v.params[n.Name] && !slices.Contains(v.lexical, n.Name)
		return
	case *ast.FuncLit, *ast.ClassExpr: // a class's own scope takes an eval in its heritage or keys
		return
	case *ast.CallExpr:
		if id, ok := n.Callee.(*ast.Ident); ok && id.Name == "eval" && v.sloppy {
			v.found = true
			return
		}
	case *ast.BlockStmt:
		outer := len(v.lexical)
		v.lexical = append(v.lexical, lexicalNames(n.Body)...)
		for _, s := range n.Body {
			v.VisitNode(s)
		}
		v.lexical = v.lexical[:outer]
		return
	}
	if n, ok := child.(interface{ WalkChildren(ast.Visitor) }); ok {
		n.WalkChildren(v)
	}
}

func (v *varScan) VisitString(string) {}

// lexicalNames are the names a block's own let, const and class declarations bind.
func lexicalNames(list []ast.Stmt) []string {
	var names []string
	for _, s := range list {
		switch n := s.(type) {
		case *ast.VarDecl:
			if n.Kind != "var" {
				for _, b := range n.Bindings {
					names = append(names, parser.PatternNames(b.Target)...)
				}
			}
		case *ast.ClassDecl:
			names = append(names, n.Name)
		}
	}
	return names
}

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
