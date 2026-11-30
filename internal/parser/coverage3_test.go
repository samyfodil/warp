package parser

// Targeted coverage tests; they run inside the package to call unexported helpers directly.

import (
	"errors"
	"testing"

	"github.com/samyfodil/warp/internal/ast"
)

// ── helpers ──────────────────────────────────────────────────────────────────

func wantErr3(t *testing.T, name string, err error) {
	t.Helper()
	if err == nil {
		t.Errorf("%s: expected error, got nil", name)
	}
}

func wantErrUnsup3(t *testing.T, name string, err error) {
	t.Helper()
	if err == nil {
		t.Errorf("%s: expected error, got nil", name)
	}
	if !errors.Is(err, ErrUnsupported) {
		t.Errorf("%s: expected ErrUnsupported, got %v", name, err)
	}
}

func wantOK3(t *testing.T, name string, err error) {
	t.Helper()
	if err != nil {
		t.Errorf("%s: unexpected error: %v", name, err)
	}
}

// ── ParseModule extra early-error paths ───────────────────────────────────

func TestParseModuleExtraPaths(t *testing.T) {
	// Undeclared private name in a module — caught by checkPrivateNames.
	_, err := ParseModule("t.js", "class C { m() { return this.#x; } }")
	wantErr3(t, "module undecl-priv", err)

	// `eval = 1` in module is always-strict — caught by strictCheck.
	_, err = ParseModule("t.js", "eval = 1;")
	wantErr3(t, "module eval-assign", err)
}

// ── disallowedBodyDecl dead-code paths ──────────────────────────────────────

// These are not reachable via Parse() because an earlier check rejects them first, so we
// call disallowedBodyDecl directly.
func TestDisallowedBodyDeclDirect(t *testing.T) {
	if err := disallowedBodyDecl(&ast.ClassDecl{Name: "C"}); err == nil {
		t.Error("expected error for ClassDecl single-statement body")
	}
	if err := disallowedBodyDecl(&ast.VarDecl{Kind: "let"}); err == nil {
		t.Error("expected error for let VarDecl single-statement body")
	}
	if err := disallowedBodyDecl(&ast.VarDecl{Kind: "const"}); err == nil {
		t.Error("expected error for const VarDecl single-statement body")
	}
}

// ── UsingDeclaration bindings error ─────────────────────────────────────────

// The initialiser is a FunctionLiteral whose body holds an untranslatable class,
// which fails translation → bindings() propagates the error.
func TestUsingDeclBindingsFail(t *testing.T) {
	_, err := Parse("t.js", "{ using x = function() { (class Z { accessor #x = 1 }); }; }") // in a block (top-level using is an early error)
	wantErrUnsup3(t, "using-bind-fail", err)
}

// ── ForOf / ForIn forIntoTarget errors ───────────────────────────────────────

func TestForOfInForIntoTargetFail(t *testing.T) {
	// A member leaf whose computed KEY does not translate: patternOf(ArrayPattern) → patEl →
	// patternOf(BracketExpr) → expr() error.
	_, err := Parse("t.js", `for ([a[(class Z { accessor #x = 1 })]] of []) {}`)
	wantErrUnsup3(t, "forof-member-key-pat", err)

	_, err = Parse("t.js", `for ([a[(class Z { accessor #x = 1 })]] in {}) {}`)
	wantErrUnsup3(t, "forin-member-key-pat", err)

	// For more complex target: BracketExpression whose left fails expr() entirely.
	_, err = Parse("t.js", `class C extends B { m() { for ([(function(){ (class Z { accessor #x = 1 }); })[0]] of []) {} } }`)
	wantErrUnsup3(t, "forof-complex", err)
}

// ── WithStatement object error ───────────────────────────────────────────────

// The object is a class expression whose method body holds an untranslatable class,
// so expr() on the `with` object fails.
func TestWithObjFail(t *testing.T) {
	_, err := Parse("t.js",
		`with (class C extends B { m() { (class Z { accessor #x = 1 }); } }) {}`)
	wantErrUnsup3(t, "with-obj-fail", err)
}

// ── exportDecl error paths ────────────────────────────────────────────────────

func TestExportDeclErrors(t *testing.T) {
	// Parenthesised class expression → stored as AssignExpression in goja's
	// ExportDeclaration.AssignExpression field.
	_, err := ParseModule("t.js",
		`export default (class C extends B { m() { (class Z { accessor #x = 1 }); } });`)
	wantErrUnsup3(t, "export-default-expr-fail", err)

	// export function with a (class Z { accessor #x = 1 }); in the body → stmt() returns ErrUnsupported.
	_, err = ParseModule("t.js", `export function f() { (class Z { accessor #x = 1 }); }`)
	wantErrUnsup3(t, "export-func-untranslatable", err)
}

// ── tryStmt catch pattern error ──────────────────────────────────────────────

// catch([a = <untranslatable>]) → ArrayPattern → patEl → the element's Default fails expr().
func TestTryCatchPatternFail(t *testing.T) {
	_, err := Parse("t.js",
		`try {} catch ([a = (class Z { accessor #x = 1 })]) {}`)
	wantErrUnsup3(t, "try-catch-pat", err)
}

// ── forInit bindings errors ──────────────────────────────────────────────────

func TestForInitBindingsFail(t *testing.T) {
	_, err := Parse("t.js", `for (var x = function() { (class Z { accessor #x = 1 }); };;) {}`)
	wantErrUnsup3(t, "for-var-bind-fail", err)

	_, err = Parse("t.js", `for (let x = function() { (class Z { accessor #x = 1 }); };;) {}`)
	wantErrUnsup3(t, "for-let-bind-fail", err)
}

// ── bracketParts / compound-assign bracket errors ────────────────────────────

func TestBracketPartsErrors(t *testing.T) {
	// Simple assignment: obj[super.x+=1] = val → bracketParts key error.
	_, err := Parse("t.js",
		`class C extends B { m() { obj[function(){ (class Z { accessor #x = 1 }); }] = val; } }`)
	wantErrUnsup3(t, "bracket-simple-assign-key-fail", err)

	// Compound assignment: obj[super.x+=1] += 1 → bracketParts key error.
	_, err = Parse("t.js",
		`class C extends B { m() { obj[function(){ (class Z { accessor #x = 1 }); }] += 1; } }`)
	wantErrUnsup3(t, "bracket-compound-assign-key-fail", err)

	// super[failing_key]: key expr fails.
	_, err = Parse("t.js",
		`class C extends B { m() { super[function(){ (class Z { accessor #x = 1 }); }]; } }`)
	wantErrUnsup3(t, "super-bracket-key-fail", err)
}

// ── checkModuleEarlyErrors dead-code paths (direct calls) ────────────────────

func TestModuleEarlyErrorsDirect(t *testing.T) {
	// duplicate let declaration seen by checkModuleEarlyErrors directly.
	err := checkModuleEarlyErrors([]ast.Stmt{
		&ast.VarDecl{Kind: "let", Bindings: []ast.Binding{{Target: &ast.IdentPat{Name: "x"}}}},
		&ast.VarDecl{Kind: "let", Bindings: []ast.Binding{{Target: &ast.IdentPat{Name: "x"}}}},
	})
	wantErr3(t, "module-dup-let", err)

	// ClassDecl at module top level (success path covers the case entry).
	_, err = ParseModule("t.js", "class C {}")
	wantOK3(t, "module-class-ok", err)

	// duplicate ClassDecl seen by checkModuleEarlyErrors directly (checkScope
	//   would catch it first in ParseModule, so call the function directly).
	err = checkModuleEarlyErrors([]ast.Stmt{
		&ast.ClassDecl{Name: "C"},
		&ast.ClassDecl{Name: "C"},
	})
	wantErr3(t, "module-dup-class", err)

	// import binding conflicts with a var declaration.
	// checkScope does not track import locals, so this slip through to
	// checkModuleEarlyErrors which catches it.
	_, err = ParseModule("t.js", "import { x } from 'a.js'; var x;")
	wantErr3(t, "module-import-var-conflict", err)

	// duplicate export name from declarations.
	// Two `export var x` statements → addExport("x") called twice.
	_, err = ParseModule("t.js", "export var x = 1; export var x = 2;")
	wantErr3(t, "module-dup-export-var", err)
}

// ── classerrors.go walkFind ───────────────────────────────────────────────────

// walkFind is invoked by checkClassErrors for field initialisers.
func TestClassFieldCompoundMemberAssign(t *testing.T) {
	// obj.y += arguments in a field init → CompoundMemberAssign reaches walkFind we().
	_, err := Parse("t.js", `class C { x = (obj.y += arguments) }`)
	wantErr3(t, "field-compound-member-arguments", err)
}

// Not reachable through normal parsing (yield cannot appear directly in a class
// field initialiser), so we call walkFind directly.
func TestWalkFindYieldExprDirect(t *testing.T) {
	found := walkFind(
		&ast.YieldExpr{Arg: &ast.Ident{Name: "x"}},
		nil,
		isArgumentsRef,
		nil,
		enterArrows,
	)
	if found {
		// Should not find arguments inside a YieldExpr whose arg is just "x".
		t.Error("walkFind should not report found for YieldExpr{x}")
	}
}

// ── privatecheck.go ───────────────────────────────────────────────────────────

func TestPrivateCheckSuperCallArgs(t *testing.T) {
	// super(this.#y) in derived constructor: walkE(SuperCallExpr) iterates args.
	// The private name #y IS declared, so no error — we just need the walk to happen.
	_, err := Parse("t.js",
		`class C extends B { #y; constructor() { super(this.#y); } }`)
	wantOK3(t, "super-call-priv-arg", err)
}

func TestPrivateCheckUndeclared(t *testing.T) {
	// this.#x is referenced but #x is never declared → SyntaxError.
	_, err := Parse("t.js", `class C { m() { return this.#x; } }`)
	wantErr3(t, "undecl-priv", err)
	if errors.Is(err, ErrUnsupported) {
		t.Errorf("undecl-priv: expected SyntaxError, not ErrUnsupported")
	}
}

// ── paramNames error propagation ─────────────────────────────────────────────

func TestParamNamesPatternErrors(t *testing.T) {
	// A rest pattern whose element default does not translate.
	_, err := Parse("t.js", `class C { m(...[a = (class Z { accessor #x = 1 })]) {} }`)
	wantErrUnsup3(t, "rest-pat-default", err)

	// The same in a plain parameter pattern.
	_, err = Parse("t.js", `class C { m([a = (class Z { accessor #x = 1 })]) {} }`)
	wantErrUnsup3(t, "param-pat-default", err)
}

// ── checkParams pattern name error ───────────────────────

func TestCheckParamsPatternNameDup(t *testing.T) {
	// x appears as a simple param AND inside a destructured param → duplicate.
	_, err := Parse("t.js", `function f(x, [x]) {}`)
	wantErr3(t, "param-dup-pat-simple", err)

	// Duplicate inside the pattern itself.
	_, err = Parse("t.js", `function f([x, x]) {}`)
	wantErr3(t, "param-dup-inside-pat", err)
}

// ── validate.go strict checks ────────────────────────────────────────────────

func TestStrictClassDeclBadName(t *testing.T) {
	_, err := Parse("t.js", `"use strict"; class eval {}`)
	wantErr3(t, "strict-class-eval", err)

	// Also works in module (always strict):
	_, err = ParseModule("t.js", "class eval {}")
	wantErr3(t, "module-class-eval", err)
}

func TestStrictErrors(t *testing.T) {
	// A class expression with duplicate constructor parameters is used as the
	// scrutinised value. strictExpr(ClassExpr) → strictClass → checkParams dup →
	// error propagates to the SwitchStmt discriminant path.
	_, err := Parse("t.js",
		`"use strict"; switch (class C { constructor(x, x) {} }) { default: break; }`)
	wantErr3(t, "strict-switch-disc", err)

	// Same class expression as a ternary condition.
	_, err = Parse("t.js",
		`"use strict"; (class C { constructor(x, x) {} }) ? y : z`)
	wantErr3(t, "strict-cond-cond", err)

	// Same class expression as the object of a member access.
	_, err = Parse("t.js",
		`"use strict"; (class C { constructor(x, x) {} }).method`)
	wantErr3(t, "strict-member-obj", err)

	// Same class expression as the object of a member assignment.
	_, err = Parse("t.js",
		`"use strict"; (class C { constructor(x, x) {} }).x = 1`)
	wantErr3(t, "strict-memassign-obj", err)

	// Rest parameter named eval in a module (always strict).
	_, err = ParseModule("t.js", "function f(...eval) {}")
	wantErr3(t, "strict-rest-eval", err)
}

// ── Pattern error propagation ─────────────────────────────────────────────────

func TestPatternErrors(t *testing.T) {
	// Every probe here uses a member leaf whose computed KEY does not translate, so patternOf's
	// Dot/Bracket case fails inside expr().
	const badKey = `a[(class Z { accessor #x = 1 })]`

	// [...<bad>] = arr → arrayRest → patternOf → error.
	_, err := Parse("t.js", `[...`+badKey+`] = arr;`)
	wantErrUnsup3(t, "arr-rest-member-key", err)

	// [<bad> = 5] = arr → patEl(AssignExpr) → patternOf(ae.Left) fails.
	_, err = Parse("t.js", `[`+badKey+` = 5] = arr;`)
	wantErrUnsup3(t, "patel-assign-left-fail", err)

	// ({a: <bad> = 1} = obj) → objectPat value is AssignExpr, ae.Left fails.
	_, err = Parse("t.js", `({a: `+badKey+` = 1} = obj);`)
	wantErrUnsup3(t, "objpat-assign-val-fail", err)

	// ({a: <bad>} = obj) → value is a BracketExpr, patternOf fails.
	_, err = Parse("t.js", `({a: `+badKey+`} = obj);`)
	wantErrUnsup3(t, "objpat-noassign-val-fail", err)

	// ({...a.b} = obj) → a member rest target becomes an ObjectPat.RestPat (parses now).
	if _, err = Parse("t.js", `({...a.b} = obj);`); err != nil {
		t.Errorf("objpat-rest-member: unexpected error: %v", err)
	}
	// ({...<bad>} = obj) → the rest target's own key fails to translate.
	_, err = Parse("t.js", `({...`+badKey+`} = obj);`)
	wantErrUnsup3(t, "objpat-rest-member-key", err)

	// [<bad>] = [1] → simple-assign ArrayPattern → patternOf fails.
	_, err = Parse("t.js", `[`+badKey+`] = [1];`)
	wantErrUnsup3(t, "arr-assign-member-key", err)
}

// ── expr() error propagation ───────────────────────────────
//
// "function(){ (class Z { accessor #x = 1 }); }" is a reliable failing sub-expression: goja accepts it
// syntactically but classDecl rejects a PRIVATE accessor field with ErrUnsupported, and funcParts
// propagates that out of the enclosing FunctionLiteral's expr().

func TestExprErrorPropagation(t *testing.T) {
	type tc struct{ name, src string }
	cases := []tc{
		// BinaryExpr Left fails
		{"bin-left", `class C extends B { m() { (function(){ (class Z { accessor #x = 1 }); }) + 1; } }`},
		// AwaitExpr arg fails
		{"await-arg", `class C extends B { async m() { await (function(){ (class Z { accessor #x = 1 }); }); } }`},
		// YieldExpr arg fails
		{"yield-arg", `class C extends B { *m() { yield (function(){ (class Z { accessor #x = 1 }); }); } }`},
		// CallExpr arg fails
		{"call-arg", `class C extends B { m() { f(function(){ (class Z { accessor #x = 1 }); }); } }`},
		// PrivateDotExpression in compound-assign, Left fails
		{"priv-dot-compound-assign-left", `class C extends B { #y; m() { (function(){ (class Z { accessor #x = 1 }); }).#y += 1; } }`},
		// PrivateDotExpression Left fails (read context)
		{"priv-dot-left", `class C extends B { #y; m() { (function(){ (class Z { accessor #x = 1 }); }).#y; } }`},
		// OptionalChain inner expr fails
		//   (super.x+=1)?.foo → OptionalChain{DotExpr{Optional{AssignExpr{...}},foo}}
		{"opt-chain", `class C extends B { m() { (function(){ (class Z { accessor #x = 1 }); })?.foo; } }`},
		// DotExpression Left (non-super) fails
		{"dot-left", `class C extends B { m() { (function(){ (class Z { accessor #x = 1 }); }).y; } }`},
		// BracketExpression Left (read) fails
		{"bracket-left-read", `class C extends B { m() { (function(){ (class Z { accessor #x = 1 }); })[0]; } }`},
		// BracketExpression Member (read) fails
		{"bracket-mem-read", `class C extends B { m() { obj[function(){ (class Z { accessor #x = 1 }); }]; } }`},
		// NewExpression callee fails
		{"new-callee", `class C extends B { m() { new (function(){ (class Z { accessor #x = 1 }); })(); } }`},
		// NewExpression arg fails
		{"new-arg", `class C extends B { m() { new F(function(){ (class Z { accessor #x = 1 }); }); } }`},
		// ArrayLiteral element fails
		{"arr-elem", `class C extends B { m() { [function(){ (class Z { accessor #x = 1 }); }]; } }`},
		// ArrowFunctionLiteral paramNames fails
		{"arrow-params", `class C extends B { m() { ((x = function(){ (class Z { accessor #x = 1 }); }) => x)(); } }`},
		// SpreadElement expr fails
		{"spread", `class C extends B { m() { [...(function(){ (class Z { accessor #x = 1 }); })]; } }`},
		// SequenceExpression element fails
		{"seq", `class C extends B { m() { (1, function(){ (class Z { accessor #x = 1 }); }); } }`},
		// ConditionalExpression condition fails
		{"cond-cond", `class C extends B { m() { (function(){ (class Z { accessor #x = 1 }); }) ? y : z; } }`},
		// ConditionalExpression consequent fails
		{"cond-then", `class C extends B { m() { x ? (function(){ (class Z { accessor #x = 1 }); }) : z; } }`},
		// ConditionalExpression alternate fails
		{"cond-else", `class C extends B { m() { x ? z : (function(){ (class Z { accessor #x = 1 }); }); } }`},
		// UnaryExpression (++/--) operand expr fails
		//   (super.x+=1).y++ → DotExpr Left fails inside expr → propagates here
		{"unary-pp-operand", `class C extends B { m() { (function(){ (class Z { accessor #x = 1 }); }).y++; } }`},
		// The "neither a MemberExpr nor a PrivateMemberExpr" return of the ++/-- arm is unreachable: the
		// arm accepts every shape with a reference to update, and the rest is an early error.
		// UnaryExpression (void/!/etc.) operand fails
		{"void-fail", `class C extends B { m() { void (function(){ (class Z { accessor #x = 1 }); }); } }`},
		// ImportCall arg fails
		{"import-arg", `class C extends B { m() { import(function(){ (class Z { accessor #x = 1 }); }); } }`},
	}
	for _, c := range cases {
		_, err := Parse("t.js", c.src)
		wantErrUnsup3(t, c.name, err)
	}
}
