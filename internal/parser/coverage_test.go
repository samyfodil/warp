package parser

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/ast"
)

// ── ParseEval ────────────────────────────────────────────────────────────────

func TestParseEvalBasic(t *testing.T) {
	prog, err := ParseEval("t.js", "x + 1", false)
	if err != nil || len(prog.Body) != 1 {
		t.Fatalf("ParseEval: %v", err)
	}
}

func TestParseEvalSyntaxError(t *testing.T) {
	if _, err := ParseEval("t.js", "1 +", false); err == nil {
		t.Fatal("expected syntax error")
	}
}

func TestParseEvalScopeError(t *testing.T) {
	_, err := ParseEval("t.js", "let x; let x;", false)
	if err == nil || !strings.Contains(err.Error(), "has already been declared") {
		t.Fatalf("expected redeclaration error, got %v", err)
	}
}

func TestParseEvalStrictError(t *testing.T) {
	if _, err := ParseEval("t.js", `"use strict"; eval = 1;`, false); err == nil {
		t.Fatal("expected strict error")
	}
}

// ── Tagged templates ─────────────────────────────────────────────────────────

func TestTaggedTemplateLiteral(t *testing.T) {
	// tag`hello` — no interpolations
	e := parseOneExpr(t, "tag`hello`")
	tt, ok := e.(*ast.TaggedTemplateExpr)
	if !ok {
		t.Fatalf("not TaggedTemplateExpr: %T", e)
	}
	if len(tt.Cooked) != 1 || len(tt.Raw) != 1 || len(tt.Exprs) != 0 {
		t.Fatalf("parts wrong: cooked=%d raw=%d exprs=%d", len(tt.Cooked), len(tt.Raw), len(tt.Exprs))
	}
	// tag`a${x}b` — one interpolation
	e2 := parseOneExpr(t, "tag`a${x}b`")
	tt2, ok := e2.(*ast.TaggedTemplateExpr)
	if !ok || len(tt2.Cooked) != 2 || len(tt2.Exprs) != 1 {
		t.Fatalf("interpolated tagged template wrong: %#v", e2)
	}
}

// ── Object literal property forms ────────────────────────────────────────────

func TestObjectLiteralShorthand(t *testing.T) {
	e := parseOneExpr(t, "({a, b})")
	o, ok := e.(*ast.ObjectLit)
	if !ok || len(o.Props) != 2 || o.Props[0].Key != "a" || o.Props[1].Key != "b" {
		t.Fatalf("shorthand wrong: %#v", e)
	}
}

func TestObjectLiteralSpread(t *testing.T) {
	e := parseOneExpr(t, "({...obj})")
	o, ok := e.(*ast.ObjectLit)
	if !ok || len(o.Props) != 1 || !o.Props[0].Spread {
		t.Fatalf("spread wrong: %#v", e)
	}
}

func TestObjectLiteralAccessors(t *testing.T) {
	get := parseOneExpr(t, "({get x() { return 1; }})")
	og, ok := get.(*ast.ObjectLit)
	if !ok || og.Props[0].Kind != "get" {
		t.Fatalf("getter not translated: %#v", get)
	}
	set := parseOneExpr(t, "({set x(v) { this.v = v; }})")
	os, ok := set.(*ast.ObjectLit)
	if !ok || os.Props[0].Kind != "set" {
		t.Fatalf("setter not translated: %#v", set)
	}
}

func TestObjectLiteralComputedKey(t *testing.T) {
	e := parseOneExpr(t, "({[k]: v})")
	o, ok := e.(*ast.ObjectLit)
	if !ok || !o.Props[0].Computed {
		t.Fatalf("computed key not flagged: %#v", e)
	}
}

func TestObjectLiteralStringAndNumberKeys(t *testing.T) {
	for _, tc := range []struct{ src, key string }{
		{`({"hello": 1})`, "hello"},
		{`({42: 1})`, "42"},
		{`({1.5: 1})`, "1.5"},
	} {
		e := parseOneExpr(t, tc.src)
		o, ok := e.(*ast.ObjectLit)
		if !ok || o.Props[0].Key != tc.key {
			t.Fatalf("%s: key=%q want %q", tc.src, func() string {
				if ok {
					return o.Props[0].Key
				}
				return "?"
			}(), tc.key)
		}
	}
}

func TestObjectLiteralMethod(t *testing.T) {
	// method properties set IsMethod so dup-param checks fire
	if _, err := Parse("t.js", "({m(a) { return a; }})"); err != nil {
		t.Fatalf("object method: %v", err)
	}
}

// ── for-in/of with patterns ──────────────────────────────────────────────────

func TestForOfVarPattern(t *testing.T) {
	prog, err := Parse("t.js", "for (var [a, b] of x) {}")
	if err != nil {
		t.Fatal(err)
	}
	f, ok := prog.Body[0].(*ast.ForOfStmt)
	if !ok || f.Kind != "var" || f.Name != "" || f.Pat == nil {
		t.Fatalf("for-var-pattern wrong: %#v", prog.Body[0])
	}
	if _, ok := f.Pat.(*ast.ArrayPat); !ok {
		t.Fatalf("pat not ArrayPat: %T", f.Pat)
	}
}

func TestForOfConstPattern(t *testing.T) {
	prog, err := Parse("t.js", "for (const {a} of x) {}")
	if err != nil {
		t.Fatal(err)
	}
	f := prog.Body[0].(*ast.ForOfStmt)
	if f.Kind != "const" || f.Pat == nil {
		t.Fatalf("for-const-pattern wrong: %#v", f)
	}
	if _, ok := f.Pat.(*ast.ObjectPat); !ok {
		t.Fatalf("pat not ObjectPat: %T", f.Pat)
	}
}

func TestForOfExpressionPattern(t *testing.T) {
	// for ([a, b] of x) — no var/let/const, destructured lhs
	prog, err := Parse("t.js", "for ([a, b] of x) {}")
	if err != nil {
		t.Fatal(err)
	}
	f := prog.Body[0].(*ast.ForOfStmt)
	if f.Kind != "" || f.Pat == nil {
		t.Fatalf("for-expr-pattern wrong: %#v", f)
	}
}

func TestForInVarPattern(t *testing.T) {
	prog, err := Parse("t.js", "for (var [k] in o) {}")
	if err != nil {
		t.Fatal(err)
	}
	f := prog.Body[0].(*ast.ForInStmt)
	if f.Kind != "var" || f.Pat == nil {
		t.Fatalf("for-in-var-pattern wrong: %#v", f)
	}
}

// ── for-init forms ───────────────────────────────────────────────────────────

func TestForInitExpression(t *testing.T) {
	prog, err := Parse("t.js", "for (i = 0;;) {}")
	if err != nil {
		t.Fatal(err)
	}
	f := prog.Body[0].(*ast.ForStmt)
	if _, ok := f.Init.(*ast.ExprStmt); !ok {
		t.Fatalf("for-init not ExprStmt: %T", f.Init)
	}
}

func TestForInitLexicalDecl(t *testing.T) {
	for _, src := range []string{"for (let i = 0;;) {}", "for (const j = 1;;) {}"} {
		prog, err := Parse("t.js", src)
		if err != nil {
			t.Fatalf("Parse(%q): %v", src, err)
		}
		d, ok := prog.Body[0].(*ast.ForStmt).Init.(*ast.VarDecl)
		if !ok || (d.Kind != "let" && d.Kind != "const") {
			t.Fatalf("%q: wrong init: %#v", src, prog.Body[0].(*ast.ForStmt).Init)
		}
	}
}

// ── try/catch forms ──────────────────────────────────────────────────────────

func TestTryCatchArrayPattern(t *testing.T) {
	prog, err := Parse("t.js", "try {} catch ([a, b]) { a; }")
	if err != nil {
		t.Fatal(err)
	}
	tr := prog.Body[0].(*ast.TryStmt)
	if !tr.HasCatch || tr.CatchParam != "" || tr.CatchPat == nil {
		t.Fatalf("catch pattern not set: %#v", tr)
	}
	if _, ok := tr.CatchPat.(*ast.ArrayPat); !ok {
		t.Fatalf("catch pat not ArrayPat: %T", tr.CatchPat)
	}
}

func TestTryCatchObjectPattern(t *testing.T) {
	prog, err := Parse("t.js", "try {} catch ({message}) {}")
	if err != nil {
		t.Fatal(err)
	}
	tr := prog.Body[0].(*ast.TryStmt)
	if _, ok := tr.CatchPat.(*ast.ObjectPat); !ok {
		t.Fatalf("catch pat not ObjectPat: %T", tr.CatchPat)
	}
}

func TestTryWithoutCatch(t *testing.T) {
	prog, err := Parse("t.js", "try {} finally { x; }")
	if err != nil {
		t.Fatal(err)
	}
	tr := prog.Body[0].(*ast.TryStmt)
	if tr.HasCatch || tr.Finally == nil {
		t.Fatalf("try-finally wrong: %#v", tr)
	}
}

func TestTryCatchNoBoundParam(t *testing.T) {
	// catch with no parameter: `catch {}`
	if _, err := Parse("t.js", "try {} catch {}"); err != nil {
		t.Fatalf("optional catch binding: %v", err)
	}
}

// ── Class fields ─────────────────────────────────────────────────────────────

func TestClassFieldStringKey(t *testing.T) {
	if _, err := Parse("t.js", `class C { "hello" = 1; }`); err != nil {
		t.Fatalf("string-key field: %v", err)
	}
}

func TestClassFieldNumberKey(t *testing.T) {
	if _, err := Parse("t.js", `class C { 42 = 1; }`); err != nil {
		t.Fatalf("number-key field: %v", err)
	}
}

func TestClassStaticField(t *testing.T) {
	if _, err := Parse("t.js", `class C { static x = 1; }`); err != nil {
		t.Fatalf("static field: %v", err)
	}
}

func TestClassStaticBlock(t *testing.T) {
	if _, err := Parse("t.js", `class C { static { let x = 1; } }`); err != nil {
		t.Fatalf("static block: %v", err)
	}
}

func TestClassWithSuperClass(t *testing.T) {
	prog, err := Parse("t.js", `class Child extends Base { constructor() { super(); } }`)
	if err != nil {
		t.Fatal(err)
	}
	cd := prog.Body[0].(*ast.ClassDecl)
	if cd.Class.Super == nil {
		t.Fatal("super class not captured")
	}
}

func TestClassComputedMethod(t *testing.T) {
	if _, err := Parse("t.js", `class C { [Symbol.iterator]() {} }`); err != nil {
		t.Fatalf("computed method: %v", err)
	}
}

func TestClassPrivateAccessorPair(t *testing.T) {
	if _, err := Parse("t.js", `class C { get #x() {} set #x(v) {} }`); err != nil {
		t.Fatalf("private accessor pair: %v", err)
	}
}

func TestClassPrivateField(t *testing.T) {
	if _, err := Parse("t.js", `class C { #x = 0; get() { return this.#x; } }`); err != nil {
		t.Fatalf("private field: %v", err)
	}
}

// ── Destructuring patterns ───────────────────────────────────────────────────

func TestArrayRestNestedPattern(t *testing.T) {
	prog, err := Parse("t.js", "var [...[a, b]] = x;")
	if err != nil {
		t.Fatal(err)
	}
	ap := prog.Body[0].(*ast.VarDecl).Bindings[0].Target.(*ast.ArrayPat)
	if ap.RestPat == nil {
		t.Fatalf("nested rest pat not captured: %#v", ap)
	}
	if _, ok := ap.RestPat.(*ast.ArrayPat); !ok {
		t.Fatalf("RestPat not ArrayPat: %T", ap.RestPat)
	}
}

func TestMemberPatternInDestructuring(t *testing.T) {
	// [a.b] = x  and  [a[0]] = x
	for _, src := range []string{"[a.b] = x;", "[a[0]] = x;"} {
		if _, err := Parse("t.js", src); err != nil {
			t.Fatalf("%q: %v", src, err)
		}
	}
}

func TestDestructuredRestParam(t *testing.T) {
	prog, err := Parse("t.js", "function f(...[a, b]) {}")
	if err != nil {
		t.Fatal(err)
	}
	fd := prog.Body[0].(*ast.FuncDecl)
	var found bool
	for _, p := range fd.Params {
		if p.Rest && p.Pat != nil {
			found = true
		}
	}
	if !found {
		t.Fatalf("destructured rest param not found in %#v", fd.Params)
	}
}

func TestObjectPatternWithDefault(t *testing.T) {
	// {a: b = 1} — keyed prop with default on the value
	prog, err := Parse("t.js", "var {a: b = 1} = x;")
	if err != nil {
		t.Fatal(err)
	}
	op := prog.Body[0].(*ast.VarDecl).Bindings[0].Target.(*ast.ObjectPat)
	if op.Props[0].Default == nil {
		t.Fatalf("keyed prop default not captured: %#v", op.Props[0])
	}
}

// ── Strict mode — statement/expression forms not yet covered ─────────────────

func TestStrictModeMemberForms(t *testing.T) {
	// These are valid in strict mode but exercise the walker paths.
	valid := []string{
		`"use strict"; o.x = 1;`,                      // MemberAssignExpr
		`"use strict"; o[k] = 1;`,                     // computed MemberAssignExpr
		`"use strict"; o.x += 1;`,                     // CompoundMemberAssign
		`"use strict"; [1, , 3];`,                     // ArrayLit with elision (strictExprs nil-skip)
		`"use strict"; o[k] + 1;`,                     // computed MemberExpr
		`"use strict"; do { x; } while (c);`,          // DoWhileStmt
		`"use strict"; L: x;`,                         // LabeledStmt
		`"use strict"; switch (x) { case 1: break; }`, // SwitchStmt
		`"use strict"; function f() { return 1; }`,    // ReturnStmt
		`"use strict"; function f() { throw 1; }`,     // ThrowStmt
		`"use strict"; for (i = 0;;) {}`,              // ForStmt with ExprInit
		`"use strict"; for (x of []) {}`,              // ForOfStmt
		`"use strict"; for (x in {}) {}`,              // ForInStmt
	}
	for _, src := range valid {
		if _, err := Parse("t.js", src); err != nil {
			t.Errorf("rejected valid strict: %q -> %v", src, err)
		}
	}
}

func TestStrictModeForOfBindingViolation(t *testing.T) {
	if _, err := Parse("t.js", `"use strict"; for (var eval of []) {}`); err == nil {
		t.Fatal("expected strict error for for-of binding eval")
	}
}

func TestStrictModeForInBindingViolation(t *testing.T) {
	if _, err := Parse("t.js", `"use strict"; for (var arguments in {}) {}`); err == nil {
		t.Fatal("expected strict error for for-in binding arguments")
	}
}

func TestStrictModeNestedViolation(t *testing.T) {
	bad := []string{
		`"use strict"; for (;;) { eval = 1; }`,            // ForStmt body
		`"use strict"; do { eval = 1; } while(false);`,    // DoWhileStmt body
		`"use strict"; L: eval = 1;`,                      // LabeledStmt body
		`"use strict"; switch(x){ case 1: eval=1; }`,      // SwitchStmt
		`"use strict"; function f() { return eval = 1; }`, // ReturnStmt value
		`"use strict"; function f() { throw eval = 1; }`,  // ThrowStmt value
	}
	for _, src := range bad {
		if _, err := Parse("t.js", src); err == nil {
			t.Errorf("accepted invalid strict: %q", src)
		}
	}
}

func TestStrictClassConstructorEvalParam(t *testing.T) {
	// Class constructor with forbidden param name (class bodies are always strict)
	if _, err := Parse("t.js", "class C { constructor(eval) {} }"); err == nil {
		t.Fatal("class constructor with eval param should be a SyntaxError")
	}
}

// ── validateRegExp edge cases ─────────────────────────────────────────────────

func TestRegExpInvalidFlag(t *testing.T) {
	if _, err := Parse("t.js", "/x/z"); err == nil {
		t.Fatal("expected error for invalid flag z")
	}
}

func TestRegExpDuplicateFlag(t *testing.T) {
	if _, err := Parse("t.js", "/x/gg"); err == nil {
		t.Fatal("expected error for duplicate flag g")
	}
}

func TestRegExpValidFlags(t *testing.T) {
	for _, src := range []string{"/x/s", "/x/m", "/x/y", "/x/d"} {
		if _, err := Parse("t.js", src); err != nil {
			t.Errorf("rejected valid regex %q: %v", src, err)
		}
	}
}

// ── walkFind — enters non-arrow functions when checking super calls ────────────

func TestWalkFindEntersNonArrowFuncForSuper(t *testing.T) {
	// super() inside a regular function expression in a field initializer is a SyntaxError.
	_, err := Parse("t.js", "class C extends B { x = (function() { super(); })() }")
	if err == nil {
		t.Fatal("expected SyntaxError: super() in regular function in field init")
	}
}

// ── Private member assign in method body ─────────────────────────────────────

func TestPrivateMemberAssignInMethod(t *testing.T) {
	_, err := Parse("t.js", "class C { #x = 0; set(v) { this.#x = v; } }")
	if err != nil {
		t.Fatalf("private member assign in method: %v", err)
	}
}

func TestPrivateInExprAndCompound(t *testing.T) {
	// #field in obj (brand check)
	if _, err := Parse("t.js", "class C { #x; has(o) { return #x in o; } }"); err != nil {
		t.Fatalf("#field in obj: %v", err)
	}
	// compound assignment to private field
	if _, err := Parse("t.js", "class C { #x = 0; inc() { this.#x += 1; } }"); err != nil {
		t.Fatalf("private compound assign: %v", err)
	}
}

// ── Module early errors — additional paths ────────────────────────────────────

func TestModuleExportVar(t *testing.T) {
	// export var should add to varNames, not lexNames
	if _, err := ParseModule("t.js", "export var x = 1;"); err != nil {
		t.Fatalf("export var: %v", err)
	}
}

func TestModuleLexVarConflict(t *testing.T) {
	// var and let with same name at module level
	if _, err := ParseModule("t.js", "var x = 1; let x = 2;"); err == nil {
		t.Fatal("expected SyntaxError for var/let conflict at module level")
	}
}

func TestModuleNamespaceImportBindingEval(t *testing.T) {
	if _, err := ParseModule("t.js", `import * as eval from "m.js";`); err == nil {
		t.Fatal("expected SyntaxError: namespace import binding eval")
	}
}

func TestModuleDefaultImportBindingArguments(t *testing.T) {
	if _, err := ParseModule("t.js", `import arguments from "m.js";`); err == nil {
		t.Fatal("expected SyntaxError: default import binding arguments")
	}
}

func TestModuleDuplicateExportStar(t *testing.T) {
	// export * as X twice
	if _, err := ParseModule("t.js", `export * as ns from "a.js"; export * as ns from "b.js";`); err == nil {
		t.Fatal("expected SyntaxError: duplicate export * as ns")
	}
}

// ── BigInt literal ────────────────────────────────────────────────────────────

func TestBigIntLiteral(t *testing.T) {
	e := parseOneExpr(t, "42n")
	if _, ok := e.(*ast.BigIntLit); !ok {
		t.Fatalf("BigInt not translated: %T", e)
	}
}

// ── Miscellaneous uncovered expression paths ──────────────────────────────────

func TestNewTargetAndImportMeta(t *testing.T) {
	if _, err := Parse("t.js", "function f() { return new.target; }"); err != nil {
		t.Fatalf("new.target: %v", err)
	}
	if _, err := ParseModule("t.js", "let u = import.meta.url;"); err != nil {
		t.Fatalf("import.meta: %v", err)
	}
}

func TestSuperMemberAndSuperCall(t *testing.T) {
	if _, err := Parse("t.js", "class C extends B { m() { return super.x; } }"); err != nil {
		t.Fatalf("super.x: %v", err)
	}
	if _, err := Parse("t.js", "class C extends B { m() { return super[k]; } }"); err != nil {
		t.Fatalf("super[k]: %v", err)
	}
	if _, err := Parse("t.js", "class C extends B { constructor() { super(); } }"); err != nil {
		t.Fatalf("super(): %v", err)
	}
}

func TestWithStatement(t *testing.T) {
	if _, err := Parse("t.js", "with (obj) { x; }"); err != nil {
		t.Fatalf("with stmt: %v", err)
	}
}

func TestDeleteAndVoidExpressions(t *testing.T) {
	if _, err := Parse("t.js", "delete o.x;"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := Parse("t.js", "void 0;"); err != nil {
		t.Fatalf("void: %v", err)
	}
}

func TestPrivateDeleteError(t *testing.T) {
	if _, err := Parse("t.js", "class C { #x; m() { delete this.#x; } }"); err == nil {
		t.Fatal("expected SyntaxError: delete of private member")
	}
}

func TestOptionalChainCall(t *testing.T) {
	if _, err := Parse("t.js", "a?.()"); err != nil {
		t.Fatalf("optional call: %v", err)
	}
}

func TestCompoundBracketAssign(t *testing.T) {
	if _, err := Parse("t.js", "o[k] = 1;"); err != nil {
		t.Fatalf("bracket assign: %v", err)
	}
}

func TestSuperBracketAssign(t *testing.T) {
	if _, err := Parse("t.js", "class C extends B { m() { super[k] = 1; } }"); err != nil {
		t.Fatalf("super bracket assign: %v", err)
	}
}

func TestPrivateCompoundAssign(t *testing.T) {
	for _, src := range []string{
		"class C { #x=0; m() { this.#x ||= 1; } }",
		"class C { #x=0; m() { this.#x &&= 1; } }",
		"class C { #x=0; m() { this.#x ??= 1; } }",
	} {
		if _, err := Parse("t.js", src); err != nil {
			t.Errorf("%q: %v", src, err)
		}
	}
}

func TestDestructureAssignFromPattern(t *testing.T) {
	// Object destructuring assignment: ({x} = obj)
	if _, err := Parse("t.js", "({x} = obj);"); err != nil {
		t.Fatalf("object destructure assign: %v", err)
	}
}

func TestArrayLiteralElision(t *testing.T) {
	e := parseOneExpr(t, "[1, , 3]")
	al, ok := e.(*ast.ArrayLit)
	if !ok || al.Elems[1] != nil {
		t.Fatalf("elision not nil: %#v", al.Elems)
	}
}

func TestUsingDeclaration(t *testing.T) {
	if _, err := Parse("t.js", "function f() { using x = null; }"); err != nil {
		t.Fatalf("using decl: %v", err)
	}
}
