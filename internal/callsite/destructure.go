package callsite

import (
	"strings"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/parser"
)

// Destructuring is what V8 says about an object pattern whose source is null or undefined.
type Destructuring struct {
	// Found is false when V8 reports the failed read instead: "Cannot read properties of undefined
	// (reading 'a')".
	Found bool
	// Source names the value destructured; "" leaves it to the value's own default call site.
	Source string
	// Key is the property named, when HasKey.
	Key    string
	HasKey bool
}

// Destructure returns what V8 says about the object pattern at off, a byte offset into text (see
// Callee), destructuring null or undefined. ok is false when no pattern is found there.
func Destructure(text string, top, module bool, off int) (Destructuring, bool) {
	for _, w := range wrappers(top) {
		prog, err := parser.ParseSyntax("callsite", w.prefix+text+w.suffix, top && module)
		if err != nil {
			continue
		}
		pos := ast.Pos(off + len(w.prefix) + 1)
		var d Destructuring
		found := false
		walk(prog, func(n any, stack []any) bool {
			if p, ok := n.(*ast.ObjectPat); ok && p.Pos == pos {
				d, found = destructuring(p, stack), true
			}
			return found
		})
		if found {
			return d, true
		}
	}
	return Destructuring{}, false
}

// destructuring follows V8. An empty pattern, or one whose first key is computed, is checked as a
// whole; any other fails at reading its first property, whose key is then named. The message names
// the destructured value only when V8 finds the pattern as the target of an assignment it desugared
// (a declaration, an assignment, a parameter, a for-in/of declaration head, a catch parameter) and
// the failure at that target or at the target of its first property; a first property with a
// default fails as a plain read.
func destructuring(p *ast.ObjectPat, stack []any) Destructuring {
	whole := (len(p.Props) == 0 && p.Rest == "" && p.RestPat == nil) || (len(p.Props) > 0 && p.Props[0].Computed)
	var d Destructuring
	if len(p.Props) > 0 && !p.Props[0].Computed {
		d.Key, d.HasKey = p.Props[0].Key, true
		if p.Props[0].Default != nil {
			return d
		}
	}
	if src, ok := assignedTo(p, stack); ok {
		d.Found, d.Source = true, src
		return d
	}
	if whole && len(stack) > 0 {
		// The check of a nested pattern is found as the first property of its parent's target when
		// the parent is assigned to: V8 names the parent's key and source.
		if parent, ok := stack[len(stack)-1].(*ast.ObjectPat); ok {
			for _, prop := range parent.Props {
				if prop.Value != ast.Pat(p) {
					continue
				}
				if src, ok := assignedTo(parent, stack[:len(stack)-1]); ok {
					d = Destructuring{Found: true, Source: src}
					if !prop.Computed {
						d.Key, d.HasKey = prop.Key, true
					}
				}
				return d
			}
		}
	}
	return d
}

// assignedTo reports whether pattern p is the target of an assignment V8 desugars, and how V8 prints
// the value assigned: the initializer or right-hand side, nothing for a parameter (the value's
// default call site is used), its default for a defaulted one, ".for" in a for-in/of declaration
// head and ".catch" for a catch parameter.
func assignedTo(p ast.Pat, stack []any) (string, bool) {
	if len(stack) == 0 {
		return "", false
	}
	switch parent := stack[len(stack)-1].(type) {
	case *ast.VarDecl:
		return fromBindings(p, parent.Bindings)
	case *ast.UsingDecl:
		return fromBindings(p, parent.Bindings)
	case *ast.DestructureAssign:
		if parent.Target == p {
			return render(parent.Value), true
		}
	case *ast.FuncLit:
		return fromParams(p, parent.Params)
	case *ast.FuncDecl:
		return fromParams(p, parent.Params)
	case *ast.ClassExpr:
		if s, ok := fromParams(p, parent.CtorParams); ok {
			return s, true
		}
		for _, m := range parent.Methods {
			if s, ok := fromParams(p, m.Params); ok {
				return s, true
			}
		}
	case *ast.ForOfStmt:
		if parent.Pat == p && parent.Kind != "" {
			return ".for", true
		}
	case *ast.ForInStmt:
		if parent.Pat == p && parent.Kind != "" {
			return ".for", true
		}
	case *ast.TryStmt:
		if parent.CatchPat == p {
			return ".catch", true
		}
	}
	return "", false
}

func fromBindings(p ast.Pat, bindings []ast.Binding) (string, bool) {
	for _, b := range bindings {
		if b.Target == p && b.Init != nil {
			return render(b.Init), true
		}
	}
	return "", false
}

func fromParams(p ast.Pat, params []ast.Param) (string, bool) {
	for _, prm := range params {
		if prm.Pat != p {
			continue
		}
		if prm.Default != nil {
			// V8 assigns the parameter `%param === undefined ? default : %param`.
			return strings.Repeat(intermediate, 3), true
		}
		return "", true
	}
	return "", false
}
