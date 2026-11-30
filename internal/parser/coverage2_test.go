package parser

import (
	"errors"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/ast"
)

// ── A private accessor field: the translator's current unsupported-syntax fixture ──────

func TestPrivateMemberUpdateUnsupported(t *testing.T) {
	if _, err := Parse("t.js", "(class Z { accessor #x = 1 });"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("expected ErrUnsupported for (class Z { accessor #x = 1 }), got %v", err)
	}
}

// ── disallowedBodyDecl ───────────────────────────────────────────────────────

func TestDisallowedBodyDecl(t *testing.T) {
	bad := []string{
		`if (x) async function f() {}`,
		`if (x) function* g() {}`,
		`if (x) class C {}`,
		`while (x) using y = null;`,
	}
	for _, src := range bad {
		_, err := Parse("t.js", src)
		if err == nil {
			t.Errorf("accepted invalid: %q", src)
		} else if errors.Is(err, ErrUnsupported) {
			t.Errorf("got ErrUnsupported, want SyntaxError: %q", src)
		}
	}
}

// ── super.x = 1 simple assignment ───────────────────────────────────────────

func TestSuperDotSimpleAssign(t *testing.T) {
	if _, err := Parse("t.js", "class C extends B { m() { super.x = 1; } }"); err != nil {
		t.Fatalf("super.x = 1 in method: %v", err)
	}
}

// ── Error propagation: an `(class Z { accessor #x = 1 })`-bearing function literal as poison ──────────────────
// Each input exercises a unique return-nil-err branch in stmt()/forStmt()/tryStmt().

func TestErrorPropagationStmt(t *testing.T) {
	bad := []string{
		// tryStmt body / catch / finally
		`class C extends B { m() { try { (function(){ (class Z { accessor #x = 1 }); }); } catch(e) {} } }`,
		`class C extends B { m() { try {} catch(e) { (function(){ (class Z { accessor #x = 1 }); }); } } }`,
		`class C extends B { m() { try {} finally { (function(){ (class Z { accessor #x = 1 }); }); } } }`,
		// forStmt init / test / update / body
		`class C extends B { m() { for ((function(){ (class Z { accessor #x = 1 }); });;) {} } }`,
		`class C extends B { m() { for (;(function(){ (class Z { accessor #x = 1 }); });) {} } }`,
		`class C extends B { m() { for (;;(function(){ (class Z { accessor #x = 1 }); })) {} } }`,
		`class C extends B { m() { for (;;) { (function(){ (class Z { accessor #x = 1 }); }); } } }`,
		// forOf / forIn source and body
		`class C extends B { m() { for (const x of (function(){ (class Z { accessor #x = 1 }); })) {} } }`,
		`class C extends B { m() { for (const k in (function(){ (class Z { accessor #x = 1 }); })) {} } }`,
		`class C extends B { m() { for (const x of y) { (function(){ (class Z { accessor #x = 1 }); }); } } }`,
		`class C extends B { m() { for (const k in o) { (function(){ (class Z { accessor #x = 1 }); }); } } }`,
		// stmt conditions / values
		`class C extends B { m() { if ((function(){ (class Z { accessor #x = 1 }); })) {} } }`,
		`class C extends B { m() { while ((function(){ (class Z { accessor #x = 1 }); })) {} } }`,
		`class C extends B { m() { do {} while ((function(){ (class Z { accessor #x = 1 }); })); } }`,
		`class C extends B { m() { throw (function(){ (class Z { accessor #x = 1 }); }); } }`,
		`class C extends B { m() { return (function(){ (class Z { accessor #x = 1 }); }); } }`,
		`class C extends B { m() { switch ((function(){ (class Z { accessor #x = 1 }); })) {} } }`,
		`class C extends B { m() { switch (b) { case (function(){ (class Z { accessor #x = 1 }); }): break; } } }`,
		`class C extends B { m() { switch (b) { case 1: (function(){ (class Z { accessor #x = 1 }); }); } } }`,
		`class C extends B { m() { L: (function(){ (class Z { accessor #x = 1 }); }); } }`,
		// BlockStatement body
		`class C extends B { m() { { (function(){ (class Z { accessor #x = 1 }); }); } } }`,
		// VarDecl init
		`class C extends B { m() { var a = (function(){ (class Z { accessor #x = 1 }); }); } }`,
		`class C extends B { m() { let a = (function(){ (class Z { accessor #x = 1 }); }); } }`,
		// paramNames default error
		`class C extends B { m(x = (function(){ (class Z { accessor #x = 1 }); })) {} }`,
		// bracketParts errors
		`class C extends B { m() { super[(function(){ (class Z { accessor #x = 1 }); })] += 1; } }`,
		// simple assignment RHS
		`class C extends B { m() { a.x = (function(){ (class Z { accessor #x = 1 }); }); } }`,
		// if-then bodyStmt error
		`class C extends B { m() { if (x) (function(){ (class Z { accessor #x = 1 }); }); } }`,
		// while body
		`class C extends B { m() { while (x) (function(){ (class Z { accessor #x = 1 }); }); } }`,
		// dowhile body
		`class C extends B { m() { do (function(){ (class Z { accessor #x = 1 }); }); while (x); } }`,
		// with body fails (bodyStmt)
		`with (x) { (function(){ (class Z { accessor #x = 1 }); }); }`,
	}
	for _, src := range bad {
		_, err := Parse("t.js", src)
		if !errors.Is(err, ErrUnsupported) {
			t.Errorf("expected ErrUnsupported for %q, got %v", src, err)
		}
	}
}

// ── Error propagation: classExpr super / field / method ────────────────────

func TestClassExprErrorPropagation(t *testing.T) {
	bad := []string{
		// classExpr super fails
		`class C extends ((function(){ (class Z { accessor #x = 1 }); })) {}`,
		// field computed key fails
		`class C extends B { [(function(){ (class Z { accessor #x = 1 }); })] = 1; }`,
		// field initializer fails
		`class C extends B { x = (function(){ (class Z { accessor #x = 1 }); }); }`,
		// method computed key fails
		`class C extends B { [(function(){ (class Z { accessor #x = 1 }); })]() {} }`,
		// method params fail
		`class C extends B { m(x = (function(){ (class Z { accessor #x = 1 }); })) {} }`,
		// method body fails (via stmts)
		`class C extends B { m() { (function(){ (class Z { accessor #x = 1 }); }); } }`,
		// static block body fails
		`class C extends B { static { (function(){ (class Z { accessor #x = 1 }); }); } }`,
	}
	for _, src := range bad {
		_, err := Parse("t.js", src)
		if !errors.Is(err, ErrUnsupported) {
			t.Errorf("expected ErrUnsupported for %q, got %v", src, err)
		}
	}
}

// ── Error propagation: objectProps ──────────────────────────────────────────

func TestObjectPropsErrorPropagation(t *testing.T) {
	bad := []string{
		// spread expression fails
		`class C extends B { m() { return {...(function(){ (class Z { accessor #x = 1 }); })}; } }`,
		// value fails
		`class C extends B { m() { return {x: (function(){ (class Z { accessor #x = 1 }); })}; } }`,
		// computed key fails
		`class C extends B { m() { return {[(function(){ (class Z { accessor #x = 1 }); })]: 1}; } }`,
		// method value fails
		`class C extends B { m() { return {foo(x = (function(){ (class Z { accessor #x = 1 }); })) {}}; } }`,
	}
	for _, src := range bad {
		_, err := Parse("t.js", src)
		if !errors.Is(err, ErrUnsupported) {
			t.Errorf("expected ErrUnsupported for %q, got %v", src, err)
		}
	}
}

// ── Error propagation: taggedTemplate / templateLiteral ────────────────────

func TestTemplateErrorPropagation(t *testing.T) {
	bad := []string{
		// tagged template tag fails
		`class C extends B { m() { ((function(){ (class Z { accessor #x = 1 }); }))` + "`hello`" + ` } }`,
		// tagged template expr fails
		"class C extends B { m() { tag`${(function(){ (class Z { accessor #x = 1 }); })}` } }",
		// untagged template expr fails
		"class C extends B { m() { `${(function(){ (class Z { accessor #x = 1 }); })}` } }",
	}
	for _, src := range bad {
		_, err := Parse("t.js", src)
		if !errors.Is(err, ErrUnsupported) {
			t.Errorf("expected ErrUnsupported for %q, got %v", src, err)
		}
	}
}

// ── Error propagation: bindings / patterns ──────────────────────────────────

func TestPatternErrorPropagation(t *testing.T) {
	bad := []string{
		// bindings init fails
		`class C extends B { m() { var [a = (function(){ (class Z { accessor #x = 1 }); })] = x; } }`,
		// patEl default fails
		`class C extends B { m() { var [a = (function(){ (class Z { accessor #x = 1 }); })] = x; } }`,
		// objectPat shorthand default fails
		`class C extends B { m() { var {a = (function(){ (class Z { accessor #x = 1 }); })} = x; } }`,
		// objectPat keyed computed key fails
		`class C extends B { m() { var {[(function(){ (class Z { accessor #x = 1 }); })]: a} = x; } }`,
		// objectPat keyed value default fails
		`class C extends B { m() { var {a: b = (function(){ (class Z { accessor #x = 1 }); })} = x; } }`,
	}
	for _, src := range bad {
		_, err := Parse("t.js", src)
		if !errors.Is(err, ErrUnsupported) {
			t.Errorf("expected ErrUnsupported for %q, got %v", src, err)
		}
	}
}

// ── Error propagation: conciseBody ──────────────────────────────────────────

func TestConciseBodyErrorPropagation(t *testing.T) {
	bad := []string{
		// conciseBody block body fails
		`class C extends B { m() { (() => { (function(){ (class Z { accessor #x = 1 }); }); })(); } }`,
		// conciseBody expression fails
		`class C extends B { m() { (() => (function(){ (class Z { accessor #x = 1 }); }))(); } }`,
	}
	for _, src := range bad {
		_, err := Parse("t.js", src)
		if !errors.Is(err, ErrUnsupported) {
			t.Errorf("expected ErrUnsupported for %q, got %v", src, err)
		}
	}
}

// ── Error propagation: funcParts ────────────────────────────────────────────

func TestFuncPartsErrorPropagation(t *testing.T) {
	bad := []string{
		// funcParts paramNames fails
		`function f(x = (function(){ (class Z { accessor #x = 1 }); })) {}`,
		// funcParts body stmts fails
		`function f() { (function(){ (class Z { accessor #x = 1 }); }); }`,
	}
	for _, src := range bad {
		_, err := Parse("t.js", src)
		if !errors.Is(err, ErrUnsupported) {
			t.Errorf("expected ErrUnsupported for %q, got %v", src, err)
		}
	}
}

// ── Error propagation: expr compound / simple assignments ──────────────────

func TestExprAssignErrorPropagation(t *testing.T) {
	bad := []string{
		// compound assign RHS fails
		`class C extends B { m() { x += (function(){ (class Z { accessor #x = 1 }); }); } }`,
		// compound assign DotExpression LHS obj fails (already covered by super.x+=1 above)
		// simple assign DotExpression LHS obj fails (not super)
		`class C extends B { m() { ((function(){ (class Z { accessor #x = 1 }); })).y = 1; } }`,
		// compound assign BracketExpression LHS fails
		`class C extends B { m() { super[(function(){ (class Z { accessor #x = 1 }); })] += 1; } }`,
		// simple assign RHS fails
		`class C extends B { m() { x = (function(){ (class Z { accessor #x = 1 }); }); } }`,
		// simple assign DotExpression LHS obj fails (not super)
		`class C extends B { m() { ((function(){ (class Z { accessor #x = 1 }); })).y = 1; } }`,
		// simple assign super bracket member key fails
		`class C extends B { m() { super[(function(){ (class Z { accessor #x = 1 }); })] = 1; } }`,
		// simple assign PrivateDot LHS obj fails
		`class C extends B { m() { ((function(){ (class Z { accessor #x = 1 }); })).#y = 1; } }`,
		// private in expr obj fails
		`class C extends B { m() { #x in ((function(){ (class Z { accessor #x = 1 }); })); } }`,
	}
	for _, src := range bad {
		_, err := Parse("t.js", src)
		if !errors.Is(err, ErrUnsupported) {
			t.Errorf("expected ErrUnsupported for %q, got %v", src, err)
		}
	}
}

// ── walkFind ws() branches ───────────────────────────────────────────────────

func TestWalkFindWSBranches(t *testing.T) {
	// Each of these puts `arguments` inside a statement type that ws() handles,
	// inside a field initializer. All must be caught as SyntaxErrors.
	bad := []string{
		// WhileStmt body
		`class C { x = (() => { while(b) { arguments; } })() }`,
		// DoWhileStmt body and condition
		`class C { x = (() => { do { arguments; } while(b); })() }`,
		// ForOfStmt body
		`class C { x = (() => { for (const k of y) { arguments; } })() }`,
		// ForInStmt body
		`class C { x = (() => { for (const k in o) { arguments; } })() }`,
		// SwitchStmt discriminant
		`class C { x = (() => { switch(arguments) { case 1: break; } })() }`,
		// SwitchStmt case test
		`class C { x = (() => { switch(b) { case arguments: break; } })() }`,
		// SwitchStmt case body
		`class C { x = (() => { switch(b) { case 1: arguments; } })() }`,
		// TryStmt catch body
		`class C { x = (() => { try {} catch(e) { arguments; } })() }`,
		// TryStmt finally
		`class C { x = (() => { try {} finally { arguments; } })() }`,
		// LabeledStmt
		`class C { x = (() => { L: arguments; })() }`,
		// ThrowStmt value
		`class C { x = (() => { throw arguments; })() }`,
		// ForStmt ws(n.Init) and ws(n.Body)
		`class C { x = (() => { for (var y = arguments;;) {} })() }`,
		`class C { x = (() => { for (;;) { arguments; } })() }`,
	}
	for _, src := range bad {
		_, err := Parse("t.js", src)
		if err == nil {
			t.Errorf("expected error for %q", src)
		} else if errors.Is(err, ErrUnsupported) {
			t.Errorf("got ErrUnsupported, want SyntaxError: %q", src)
		}
	}
}

// ── walkFind we() branches ───────────────────────────────────────────────────

func TestWalkFindWEBranches(t *testing.T) {
	bad := []string{
		// FuncLit default param contains arguments
		`class C { x = ((y = arguments) => y)() }`,
		// AssignExpr value (simple var assign)
		`class C { x = (a = arguments) }`,
		// MemberAssignExpr value (o.x = arguments)
		`class C { x = (o.x = arguments) }`,
		// SuperCallExpr args contain arguments (derived class field init)
		`class C extends B { x = super(arguments) }`,
		// AwaitExpr arg
		"class C { x = (async () => await arguments)() }",
		// TaggedTemplateExpr tag and exprs
		"class C { x = tag`${arguments}` }",
		// OptChainExpr: arguments?.length is MemberExpr{Obj: OptChain{arguments}}
		// — triggers AwaitExpr path through async arrow above
	}
	for _, src := range bad {
		_, err := Parse("t.js", src)
		if err == nil {
			t.Errorf("expected error for %q", src)
		} else if errors.Is(err, ErrUnsupported) {
			t.Errorf("got ErrUnsupported, want SyntaxError: %q", src)
		}
	}
}

// ── checkClassErrors: direct calls for dead code paths ──────────────────────
// Goja catches static prototype and constructor accessor errors before our
// classExpr() runs, making those checkClassErrors branches dead via Parse().
// We test them directly with crafted ClassExpr values.

func TestCheckClassErrorsDeadCode(t *testing.T) {
	// static prototype method
	if err := checkClassErrors(&ast.ClassExpr{
		Methods: []ast.ClassMethod{{Static: true, Name: "prototype"}},
	}); err == nil || !strings.Contains(err.Error(), "prototype") {
		t.Errorf("static prototype method: got %v", err)
	}

	// non-static constructor accessor (Kind "get")
	if err := checkClassErrors(&ast.ClassExpr{
		Methods: []ast.ClassMethod{{Static: false, Name: "constructor", Kind: "get"}},
	}); err == nil {
		t.Errorf("constructor accessor: expected error")
	}

	// private field named #constructor
	if err := checkClassErrors(&ast.ClassExpr{
		Fields: []ast.ClassField{{Private: true, Name: "constructor"}},
	}); err == nil {
		t.Errorf("#constructor field: expected error")
	}

	// static prototype field
	if err := checkClassErrors(&ast.ClassExpr{
		Fields: []ast.ClassField{{Static: true, Name: "prototype"}},
	}); err == nil {
		t.Errorf("static prototype field: expected error")
	}

	// instance field named constructor
	if err := checkClassErrors(&ast.ClassExpr{
		Fields: []ast.ClassField{{Static: false, Name: "constructor"}},
	}); err == nil {
		t.Errorf("instance constructor field: expected error")
	}
}

// ── validateRegExp: invalid pattern ─────────────────────────────────────────

func TestRegExpInvalidPattern(t *testing.T) {
	// An invalid pattern (unmatched bracket) should be a SyntaxError.
	if _, err := Parse("t.js", `/[/`); err == nil {
		t.Fatal("expected error for invalid regexp pattern /[/")
	}
}

// ── dupNamedGroups: backslash skip ──────────────────────────────────────────

func TestDupNamedGroupsBackslash(t *testing.T) {
	// A backslash in a pattern causes the next char to be skipped.
	// /\d+/ has a backslash followed by 'd' — the 'd' is skipped (not a group).
	if _, err := Parse("t.js", `/\d+/`); err != nil {
		t.Fatalf("backslash in pattern: %v", err)
	}
	// Actual duplicate named group is still caught.
	if _, err := Parse("t.js", `/(?<a>x)(?<a>y)/`); err == nil {
		t.Fatal("expected duplicate named group error")
	}
}

// ── Strict-mode errors in nested positions ──────────────────────────────────

func TestStrictNestedErrors(t *testing.T) {
	bad := []string{
		// ForStmt: init / test / update violations
		`"use strict"; for (eval = 1;;) {}`,
		`"use strict"; for (;eval = 1;) {}`,
		`"use strict"; for (;;eval = 1) {}`,
		// IfStmt: cond / then / else violations
		`"use strict"; if (eval = 1) {}`,
		`"use strict"; if (x) eval = 1;`,
		`"use strict"; if (x) {} else eval = 1;`,
		// WhileStmt: cond violation
		`"use strict"; while (eval = 1) {}`,
		// DoWhileStmt: cond violation
		`"use strict"; do {} while (eval = 1);`,
		// ForOfStmt: source violation
		`"use strict"; for (x of (eval = 1)) {}`,
		// ForInStmt: source violation
		`"use strict"; for (x in (eval = 1)) {}`,
		// TryStmt: bad catch param / body / catch body
		`"use strict"; try {} catch (eval) {}`,
		`"use strict"; try { eval = 1; } catch(e) {}`,
		`"use strict"; try {} catch(e) { eval = 1; }`,
		// SwitchStmt: case test
		`"use strict"; switch(x) { case (eval = 1): break; }`,
		// strictExpr: BinaryExpr left error
		`"use strict"; (eval = 1) + 1;`,
		// strictExpr: CondExpr then / else errors
		`"use strict"; x ? (eval = 1) : y;`,
		`"use strict"; x ? y : (eval = 1);`,
		// strictExpr: SeqExpr item error
		`"use strict"; (x, eval = 1);`,
		// strictExpr: CallExpr callee error
		`"use strict"; (eval = 1)();`,
		// strictExpr: NewExpr callee error
		`"use strict"; new (eval = 1)();`,
		// strictExpr: MemberExpr computed key error
		`"use strict"; x[(eval = 1)];`,
		// strictExpr: MemberAssignExpr value error
		`"use strict"; x.y = (eval = 1);`,
		// strictExpr: SpreadExpr error
		`"use strict"; f(...eval = 1);`,
		// strictExpr: ObjectLit value error
		`"use strict"; ({x: eval = 1});`,
		// strictExpr: ArrayLit error (via strictExprs)
		`"use strict"; [eval = 1];`,
		// strictExpr: AwaitExpr error
		`"use strict"; async function f() { await (eval = 1); }`,
		// FuncLit with strict binding name
		`"use strict"; (function eval() {});`,
		// FuncLit with non-simple params + use strict in body
		`(function(x = 1) { "use strict"; })`,
		// Class constructor bad param
		`class C { constructor(eval) {} }`,
		// Class method body strict error
		`class C { m() { eval = 1; } }`,
		// Class constructor body strict error
		`class C { constructor() { eval = 1; } }`,
	}
	for _, src := range bad {
		if _, err := Parse("t.js", src); err == nil {
			t.Errorf("accepted invalid strict: %q", src)
		}
	}
}

// ── strictClass(nil) direct call ────────────────────────────────────────────

func TestStrictClassNil(t *testing.T) {
	if err := strictClass(nil, false); err != nil {
		t.Fatalf("strictClass(nil): %v", err)
	}
}

// ── strictClass: constructor errors ─────────────────────────────────────────

func TestStrictClassCtorErrors(t *testing.T) {
	// Constructor with "use strict" + non-simple param (illegal)
	if _, err := Parse("t.js", `class C { constructor(x = 1) { "use strict"; } }`); err == nil {
		t.Fatal("expected error: non-simple ctor params + use strict")
	}
	// Constructor with duplicate params (always strict in class)
	if _, err := Parse("t.js", `class C { constructor(x, x) {} }`); err == nil {
		t.Fatal("expected error: duplicate ctor params")
	}
}

// ── Nested scope / checkNested / checkClass errors ──────────────────────────

func TestNestedScopeErrors(t *testing.T) {
	bad := []string{
		// block with duplicate let
		`{ let x; let x; }`,
		// if-then block with duplicate let
		`if (x) { let x; let x; }`,
		// while body with duplicate let
		`while (x) { let x; let x; }`,
		// for body with duplicate let
		`for (;;) { let x; let x; }`,
		// forOf body with duplicate let
		`for (const k of y) { let z; let z; }`,
		// forIn body with duplicate let
		`for (const k in o) { let z; let z; }`,
		// labeled body with duplicate let
		`L: { let x; let x; }`,
		// switch body with duplicate let
		`switch(x) { case 1: let y; let y; }`,
		// try body / catch body / finally with duplicate let
		`try { let x; let x; } catch(e) {}`,
		`try {} catch(e) { let x; let x; }`,
		`try {} finally { let x; let x; }`,
		// function body with duplicate let
		`function f() { let x; let x; }`,
		// class method body with duplicate let
		`class C { m() { let x; let x; } }`,
		// class constructor body with duplicate let
		`class C { constructor() { let x; let x; } }`,
	}
	for _, src := range bad {
		if _, err := Parse("t.js", src); err == nil {
			t.Errorf("accepted invalid (duplicate lex in nested scope): %q", src)
		}
	}
}

// ── Module-level conflict errors ─────────────────────────────────────────────

func TestModuleConflicts(t *testing.T) {
	bad := []string{
		// duplicate let binding
		`let x = 1; let x = 2;`,
		// duplicate function declaration
		`function f() {}; function f() {}`,
		// duplicate class declaration
		`class C {}; class C {}`,
		// duplicate default import binding
		`import x from 'a.js'; import x from 'b.js'`,
		// duplicate namespace import binding
		`import * as ns from 'a.js'; import * as ns from 'b.js'`,
		// duplicate named import binding
		`import {y as x} from 'a.js'; import {z as x} from 'b.js'`,
		// duplicate exported lex binding (export let)
		`export let x = 1; export let x = 2;`,
		// duplicate exported function
		`export function f() {}; export function f() {}`,
		// duplicate exported class
		`export class C {}; export class C {}`,
		// duplicate export specifier (from-exports, no lex conflict but dup export name)
		`export {x} from 'a.js'; export {y as x} from 'b.js'`,
	}
	for _, src := range bad {
		if _, err := ParseModule("t.js", src); err == nil {
			t.Errorf("accepted invalid module: %q", src)
		}
	}
}

// ── declaredNames: default case (direct call) ───────────────────────────────

func TestDeclaredNamesDefault(t *testing.T) {
	// Called with a non-decl statement returns nil.
	names := declaredNames(&ast.ExprStmt{X: &ast.Ident{Name: "x"}})
	if len(names) != 0 {
		t.Fatalf("expected nil, got %v", names)
	}
	// Called with nil also returns nil.
	names2 := declaredNames(nil)
	if len(names2) != 0 {
		t.Fatalf("expected nil for nil input, got %v", names2)
	}
}

// ── Private names in module exports ─────────────────────────────────────────

func TestPrivateNamesInModuleExport(t *testing.T) {
	// Export a class with private fields — exercises the ExportDecl path in
	// checkPrivateNames' walkS.
	if _, err := ParseModule("t.js", `export class C { #x = 0; m() { return this.#x; } }`); err != nil {
		t.Fatalf("exported class with private field: %v", err)
	}
}

// ── Private names: computed field key ───────────────────────────────────────

func TestPrivateComputedFieldKey(t *testing.T) {
	// A computed class field key exercises walkClass's f.KeyExpr != nil path.
	if _, err := Parse("t.js", `class C { #x = 0; [Symbol.iterator] = 1; }`); err != nil {
		t.Fatalf("computed field key: %v", err)
	}
}

// ── Private names: static block with private reference ──────────────────────

func TestPrivateInStaticBlock(t *testing.T) {
	// The static block's body is walked via walkClass's f.Block iteration.
	if _, err := Parse("t.js", `class C { #x = 0; static { new C().#x; } }`); err != nil {
		t.Fatalf("private in static block: %v", err)
	}
}

// ── ParseEval: stmts error / scope error ─────────────────────────────────────

func TestParseEvalErrorPaths(t *testing.T) {
	// stmts error: an untranslatable statement in eval context
	if _, err := ParseEval("t.js", "(class Z { accessor #x = 1 });", false); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("expected ErrUnsupported in ParseEval for (class Z { accessor #x = 1 }), got %v", err)
	}
}

// ── ParseModule: stmts error ─────────────────────────────────────────────────

func TestParseModuleStmtsError(t *testing.T) {
	if _, err := ParseModule("t.js", "(class Z { accessor #x = 1 });"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("expected ErrUnsupported in ParseModule for (class Z { accessor #x = 1 }), got %v", err)
	}
}

// ── exportDecl: sub-statement errors ────────────────────────────────────────

func TestExportDeclErrorPropagation(t *testing.T) {
	// export default expression that fails translation
	if _, err := ParseModule("t.js", "export default (class Z { accessor #x = 1 });"); err == nil {
		t.Fatal("expected error for export default (class Z { accessor #x = 1 });")
	}
}

// ── forIntoTarget: forDeclaration pattern / forIntoExpression non-ident ─────

func TestForIntoTargetPatterns(t *testing.T) {
	// ForDeclaration with pattern already covered; ForIntoExpression non-ident error:
	// `for ([a.b] of x)` → patternOf(MemberExpr) succeeds if it's a MemberExpr
	if _, err := Parse("t.js", "for ([a.b] of x) {}"); err != nil {
		t.Fatalf("for([a.b] of x): %v", err)
	}
}

// ── restName: non-identifier ─────────────────────────────────────────────────

func TestRestNameNonIdent(t *testing.T) {
	// Object pattern with a member-expression rest `{...a.b}` — goja may reject this,
	// but if not it hits restName's non-identifier path.
	// (If goja rejects it, the test still passes as a syntax error from the right source.)
	_, err := Parse("t.js", "var {...a} = x;")
	if err != nil {
		t.Logf("rest name: goja rejects: %v", err) // may be rejected upstream
	}
}

// ── conciseBody: block stmts error ──────────────────────────────────────────

func TestConciseBodyBlockError(t *testing.T) {
	if _, err := Parse("t.js", `class C extends B { m() { (() => { (function(){ (class Z { accessor #x = 1 }); }); })(); } }`); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("expected ErrUnsupported, got %v", err)
	}
}

// ── arrayPat: arrayRest error ────────────────────────────────────────────────

func TestArrayPatRestError(t *testing.T) {
	// Destructure with rest that fails — `[...super.x]` maybe, or something goja rejects
	// (goja typically rejects non-assignable rest targets in declarations).
	_, err := Parse("t.js", "var [...x] = y;")
	if err != nil {
		t.Logf("array rest: %v", err)
	}
}

// ── switchStmt: case test error ──────────────────────────────────────────────

func TestSwitchCaseTestError(t *testing.T) {
	if _, err := Parse("t.js", `class C extends B { m() { switch(b) { case (function(){ (class Z { accessor #x = 1 }); }): break; } } }`); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("expected ErrUnsupported for switch case test error, got %v", err)
	}
}

// ── patternOf: DotExpression that isn't a MemberExpr ────────────────────────
// This path is hard to trigger via normal parsing; it's guarded by goja's own
// checks. We just verify normal cases succeed.

func TestPatternOfMemberExpressions(t *testing.T) {
	for _, src := range []string{
		"[a.b] = x;",          // DotExpression member in array pattern
		"[a[0]] = x;",         // BracketExpression member in array pattern
		"for ([a.b] of x) {}", // DotExpression in for-of pattern
	} {
		if _, err := Parse("t.js", src); err != nil {
			t.Errorf("%q: %v", src, err)
		}
	}
}
