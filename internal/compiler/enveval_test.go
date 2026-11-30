package compiler

import (
	"testing"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/parser"
)

// computeEnvRoles assigns the two acceptance patterns the roles the design requires: the eval owner's
// subtree is EnvResolved, its ancestors EnvExpose, and a top-level (indirect) eval marks nothing.
func TestComputeEnvRoles(t *testing.T) {
	roleOf := func(t *testing.T, src string) map[string]uint8 {
		t.Helper()
		prog, err := parser.Parse("t.js", src)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		roles := computeEnvRoles(prog, false)
		// Re-key by function name so the assertions don't depend on node identity.
		byName := map[string]uint8{}
		var walk func([]ast.Stmt)
		walk = func(ss []ast.Stmt) {
			for _, ch := range immediateChildFuncs(ss, nil) {
				name := ""
				switch n := ch.node.(type) {
				case *ast.FuncDecl:
					name = n.Name
				case *ast.FuncLit:
					name = n.Name
				}
				if r, ok := roles[ch.node]; ok && name != "" {
					byName[name] = r
				}
				walk(ch.body)
			}
		}
		walk(prog.Body)
		return byName
	}

	// (1) ancestor: outer encloses inner (the eval owner) → outer EXPOSE, inner RESOLVED.
	r := roleOf(t, `function outer(v){ function inner(){ return eval("v"); } return inner; }`)
	if r["outer"] != bytecode.EnvExpose {
		t.Errorf("outer = %d, want EnvExpose", r["outer"])
	}
	if r["inner"] != bytecode.EnvResolved {
		t.Errorf("inner = %d, want EnvResolved", r["inner"])
	}

	// (2) sibling: eval is directly in ordinary function f, g is a sibling → f (owner) and its whole
	// subtree (g) are RESOLVED.
	r = roleOf(t, `function f(v){ eval("var x=v"); function g(){ return x; } return g; }`)
	for _, name := range []string{"f", "g"} {
		if r[name] != bytecode.EnvResolved {
			t.Errorf("%s = %d, want EnvResolved", name, r[name])
		}
	}

	// (2b) an arrow owns its OWN var environment: an eval in arrow e belongs to e (a `var` there hoists
	// into the arrow, not f), so e is RESOLVED and the enclosing f is only EXPOSE — and a sibling g that
	// reads x is NOT in e's subtree (x never escapes the arrow), so g stays EnvNone.
	r = roleOf(t, `function f(){ var e = ()=>eval("var x=1"); function g(){ return x; } e(); return g; }`)
	if r["f"] != bytecode.EnvExpose {
		t.Errorf("f = %d, want EnvExpose", r["f"])
	}
	if _, ok := r["g"]; ok {
		t.Errorf("g = %d, want EnvNone (absent)", r["g"])
	}

	// A bare function with no eval anywhere → no role (EnvNone, absent from the map).
	r = roleOf(t, `function h(){ return 1; } function k(){ return h(); }`)
	if len(r) != 0 {
		t.Errorf("no-eval program marked %v, want none", r)
	}

	// A top-level (script-scope) eval is indirect — its owner is the script, never env-mode. A nested
	// function not enclosing the eval stays EnvNone.
	r = roleOf(t, `eval("var z=1"); function m(){ return z; }`)
	if len(r) != 0 {
		t.Errorf("top-level eval marked %v, want none", r)
	}
}

// A direct eval inside a class member makes that member (field initializer / method) the eval owner.
// The role is keyed by classMemberKey, matching compileClass.
func TestComputeEnvRolesClass(t *testing.T) {
	classOf := func(src string) *ast.ClassExpr {
		prog, err := parser.Parse("t.js", src)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		// The class is the program's single declaration / expression statement.
		switch n := prog.Body[0].(type) {
		case *ast.ClassDecl:
			return n.Class
		case *ast.ExprStmt:
			return n.X.(*ast.ClassExpr)
		}
		t.Fatalf("no class in %q", src)
		return nil
	}

	// eval in an instance field initializer → the field-init scope (derived) / the constructor (base).
	ce := classOf(`class C extends A { x = eval("super.x"); }`)
	roles := computeEnvRoles(&ast.Program{Body: []ast.Stmt{&ast.ClassDecl{Class: ce}}}, false)
	if roles[classMemberKey{ce, memberFieldInit, 0}] != bytecode.EnvResolved {
		t.Errorf("derived field-init = %d, want EnvResolved", roles[classMemberKey{ce, memberFieldInit, 0}])
	}

	ce = classOf(`class C { x = eval("new.target"); }`)
	roles = computeEnvRoles(&ast.Program{Body: []ast.Stmt{&ast.ClassDecl{Class: ce}}}, false)
	if roles[classMemberKey{ce, memberFieldInit, 0}] != bytecode.EnvResolved { // base fields are their own scope too
		t.Errorf("base field-init = %d, want EnvResolved", roles[classMemberKey{ce, memberFieldInit, 0}])
	}
	if _, ok := roles[classMemberKey{ce, memberCtor, 0}]; ok { // the ctor itself has no eval
		t.Errorf("base ctor marked %d, want EnvNone (absent)", roles[classMemberKey{ce, memberCtor, 0}])
	}

	// eval in a method body → that method; a sibling method with no eval stays EnvNone.
	ce = classOf(`class C { m(){ eval("1"); } n(){ return 1; } }`)
	roles = computeEnvRoles(&ast.Program{Body: []ast.Stmt{&ast.ClassDecl{Class: ce}}}, false)
	if roles[classMemberKey{ce, memberMethod, 0}] != bytecode.EnvResolved {
		t.Errorf("method m = %d, want EnvResolved", roles[classMemberKey{ce, memberMethod, 0}])
	}
	if _, ok := roles[classMemberKey{ce, memberMethod, 1}]; ok {
		t.Errorf("method n marked %d, want EnvNone (absent)", roles[classMemberKey{ce, memberMethod, 1}])
	}
}
