package parser

import (
	"errors"
	"testing"

	"github.com/samyfodil/warp/internal/ast"
)

func TestArrowTranslation(t *testing.T) {
	f, ok := parseOneExpr(t, "x => x + 1").(*ast.FuncLit)
	if !ok || !f.IsArrow || len(f.Params) != 1 || f.Params[0].Name != "x" {
		t.Fatalf("arrow wrong: %#v", parseOneExpr(t, "x => x + 1"))
	}
	// Concise body lowers to a single return statement.
	if len(f.Body) != 1 {
		t.Fatalf("concise body should be one stmt, got %d", len(f.Body))
	}
	if _, ok := f.Body[0].(*ast.ReturnStmt); !ok {
		t.Fatalf("concise body not a return: %T", f.Body[0])
	}
	// Block-body arrow.
	if f := parseOneExpr(t, "(a, b) => { return a; }").(*ast.FuncLit); len(f.Params) != 2 {
		t.Fatalf("block arrow params wrong: %#v", f.Params)
	}
}

func TestTemplateTranslation(t *testing.T) {
	// `a${x}b` -> UnaryExpr{TemplateConcatOp, X: ("a" + x) + "b"}: the fusion sentinel wraps the
	// desugared '+' chain (transparent to AST walkers; the compiler emits OpConcatTemplate from it).
	u, ok := parseOneExpr(t, "`a${x}b`").(*ast.UnaryExpr)
	if !ok || u.Op != ast.TemplateConcatOp {
		t.Fatalf("template not wrapped in the concat sentinel: %T", parseOneExpr(t, "`a${x}b`"))
	}
	if _, ok := u.X.(*ast.BinaryExpr); !ok {
		t.Fatalf("template sentinel does not wrap a '+' chain: %T", u.X)
	}
	// A template with no substitutions is just a string literal (no wrapper, nothing to fuse).
	if _, ok := parseOneExpr(t, "`hi`").(*ast.StringLit); !ok {
		t.Fatalf("plain template not a StringLit: %T", parseOneExpr(t, "`hi`"))
	}
}

func TestForOfInTranslation(t *testing.T) {
	cases := []struct {
		src, kind, name string
	}{
		{"for (var x of a) {}", "var", "x"},
		{"for (let y of a) {}", "let", "y"},
		{"for (const z of a) {}", "const", "z"},
		{"for (w of a) {}", "", "w"},
	}
	for _, c := range cases {
		prog, err := Parse("t.js", c.src)
		if err != nil {
			t.Fatalf("Parse(%q): %v", c.src, err)
		}
		f, ok := prog.Body[0].(*ast.ForOfStmt)
		if !ok || f.Kind != c.kind || f.Name != c.name {
			t.Fatalf("%q: got %#v", c.src, prog.Body[0])
		}
	}
	prog, _ := Parse("t.js", "for (var k in o) {}")
	if f, ok := prog.Body[0].(*ast.ForInStmt); !ok || f.Kind != "var" || f.Name != "k" {
		t.Fatalf("for-in wrong: %#v", prog.Body[0])
	}
}

func TestSpreadTranslation(t *testing.T) {
	arr := parseOneExpr(t, "[...a, b]").(*ast.ArrayLit)
	if _, ok := arr.Elems[0].(*ast.SpreadExpr); !ok {
		t.Fatalf("array spread not translated: %#v", arr.Elems[0])
	}
	call := parseOneExpr(t, "f(...a)").(*ast.CallExpr)
	if _, ok := call.Args[0].(*ast.SpreadExpr); !ok {
		t.Fatalf("call spread not translated: %#v", call.Args[0])
	}
}

func TestUnaryBitwiseNotTranslation(t *testing.T) {
	if u, ok := parseOneExpr(t, "~x").(*ast.UnaryExpr); !ok || u.Op != "~" {
		t.Fatalf("~ not translated: %#v", parseOneExpr(t, "~x"))
	}
}

func TestDoWhileAndSequenceTranslation(t *testing.T) {
	prog, _ := Parse("t.js", "do { x; } while (c);")
	if _, ok := prog.Body[0].(*ast.DoWhileStmt); !ok {
		t.Fatalf("do-while not translated: %T", prog.Body[0])
	}
	seq, ok := parseOneExpr(t, "(a, b, c)").(*ast.SeqExpr)
	if !ok || len(seq.Exprs) != 3 {
		t.Fatalf("sequence not translated: %#v", parseOneExpr(t, "(a, b, c)"))
	}
}

func TestArrayPatternTranslation(t *testing.T) {
	prog, err := Parse("t.js", "var [a, , b = 1, ...c] = x;")
	if err != nil {
		t.Fatal(err)
	}
	ap, ok := prog.Body[0].(*ast.VarDecl).Bindings[0].Target.(*ast.ArrayPat)
	if !ok {
		t.Fatalf("not an ArrayPat: %#v", prog.Body[0])
	}
	if len(ap.Elems) != 3 || ap.Rest != "c" {
		t.Fatalf("array pattern shape wrong: %#v", ap)
	}
	if ap.Elems[0].Pat == nil || ap.Elems[1].Pat != nil { // index 1 is an elision hole
		t.Fatalf("elision not at index 1: %#v", ap.Elems)
	}
	if ap.Elems[2].Default == nil { // b = 1
		t.Fatalf("default not captured: %#v", ap.Elems[2])
	}
}

func TestObjectPatternTranslation(t *testing.T) {
	prog, err := Parse("t.js", "var {a, b: c, d = 2, ...e} = x;")
	if err != nil {
		t.Fatal(err)
	}
	op, ok := prog.Body[0].(*ast.VarDecl).Bindings[0].Target.(*ast.ObjectPat)
	if !ok {
		t.Fatalf("not an ObjectPat: %#v", prog.Body[0])
	}
	if len(op.Props) != 3 || op.Rest != "e" {
		t.Fatalf("object pattern shape wrong: %#v", op)
	}
	if op.Props[0].Key != "a" || op.Props[1].Key != "b" {
		t.Fatalf("object pattern keys wrong: %#v", op.Props)
	}
	if v, ok := op.Props[1].Value.(*ast.IdentPat); !ok || v.Name != "c" { // b: c
		t.Fatalf("renamed target wrong: %#v", op.Props[1].Value)
	}
	if op.Props[2].Default == nil { // d = 2
		t.Fatalf("object default not captured")
	}
	// Computed pattern key.
	prog, _ = Parse("t.js", "var {[k]: v} = x;")
	op = prog.Body[0].(*ast.VarDecl).Bindings[0].Target.(*ast.ObjectPat)
	if !op.Props[0].Computed {
		t.Fatalf("computed pattern key not flagged: %#v", op.Props[0])
	}
}

func TestClassTranslation(t *testing.T) {
	prog, err := Parse("t.js", "class C { constructor(x) { this.x = x; } get() { return this.x; } static make() {} }")
	if err != nil {
		t.Fatal(err)
	}
	cd, ok := prog.Body[0].(*ast.ClassDecl)
	if !ok || cd.Name != "C" {
		t.Fatalf("not a ClassDecl named C: %#v", prog.Body[0])
	}
	ce := cd.Class
	if !ce.HasCtor || len(ce.CtorParams) != 1 || ce.CtorParams[0].Name != "x" {
		t.Fatalf("constructor not captured: %#v", ce)
	}
	if len(ce.Methods) != 2 {
		t.Fatalf("want 2 methods, got %d: %#v", len(ce.Methods), ce.Methods)
	}
	if ce.Methods[0].Name != "get" || ce.Methods[0].Static {
		t.Fatalf("proto method wrong: %#v", ce.Methods[0])
	}
	if ce.Methods[1].Name != "make" || !ce.Methods[1].Static {
		t.Fatalf("static method wrong: %#v", ce.Methods[1])
	}
	// Class expression.
	if _, ok := parseOneExpr(t, "(class { m() {} })").(*ast.ClassExpr); !ok {
		t.Fatalf("class expression not translated")
	}
}

func TestLabeledStatementTranslation(t *testing.T) {
	prog, err := Parse("t.js", "outer: for (;;) { break outer; }")
	if err != nil {
		t.Fatal(err)
	}
	ls, ok := prog.Body[0].(*ast.LabeledStmt)
	if !ok || ls.Label != "outer" {
		t.Fatalf("not a LabeledStmt 'outer': %#v", prog.Body[0])
	}
	if _, ok := ls.Body.(*ast.ForStmt); !ok {
		t.Fatalf("labeled body not a for: %T", ls.Body)
	}
	// Labeled break/continue carry their target label.
	prog, _ = Parse("t.js", "L: while (1) { continue L; }")
	body := prog.Body[0].(*ast.LabeledStmt).Body.(*ast.WhileStmt).Body.(*ast.BlockStmt)
	if c, ok := body.Body[0].(*ast.ContinueStmt); !ok || c.Label != "L" {
		t.Fatalf("labeled continue wrong: %#v", body.Body[0])
	}
}

func TestGeneratorTranslation(t *testing.T) {
	prog, err := Parse("t.js", "function* g() { var x = yield 1; yield* a; }")
	if err != nil {
		t.Fatal(err)
	}
	fd, ok := prog.Body[0].(*ast.FuncDecl)
	if !ok || !fd.IsGenerator {
		t.Fatalf("not a generator FuncDecl: %#v", prog.Body[0])
	}
	// `yield 1` is a YieldExpr (non-delegating); `yield* a` delegates.
	y := fd.Body[0].(*ast.VarDecl).Bindings[0].Init.(*ast.YieldExpr)
	if y.Delegate || y.Arg == nil {
		t.Fatalf("yield wrong: %#v", y)
	}
	yd := fd.Body[1].(*ast.ExprStmt).X.(*ast.YieldExpr)
	if !yd.Delegate {
		t.Fatalf("yield* not flagged as delegate: %#v", yd)
	}
	// Generator expression.
	if f, ok := parseOneExpr(t, "(function*() { yield 1; })").(*ast.FuncLit); !ok || !f.IsGenerator {
		t.Fatalf("generator expression not flagged")
	}
}

func TestAsyncTranslation(t *testing.T) {
	prog, err := Parse("t.js", "async function f() { return await x; }")
	if err != nil {
		t.Fatal(err)
	}
	fd, ok := prog.Body[0].(*ast.FuncDecl)
	if !ok || !fd.IsAsync {
		t.Fatalf("not an async FuncDecl: %#v", prog.Body[0])
	}
	ret := fd.Body[0].(*ast.ReturnStmt)
	if _, ok := ret.Value.(*ast.AwaitExpr); !ok {
		t.Fatalf("await not translated: %#v", ret.Value)
	}
	// Async expression and async arrow.
	if f, ok := parseOneExpr(t, "(async function() {})").(*ast.FuncLit); !ok || !f.IsAsync {
		t.Fatalf("async function expression not flagged")
	}
	if f, ok := parseOneExpr(t, "(async () => 1)").(*ast.FuncLit); !ok || !f.IsAsync || !f.IsArrow {
		t.Fatalf("async arrow not flagged")
	}
}

func TestForAwaitTranslation(t *testing.T) {
	prog, err := Parse("t.js", "async function f() { for await (const x of y) {} }")
	if err != nil {
		t.Fatal(err)
	}
	fd := prog.Body[0].(*ast.FuncDecl)
	fo, ok := fd.Body[0].(*ast.ForOfStmt)
	if !ok || !fo.Await || fo.Kind != "const" || fo.Name != "x" {
		t.Fatalf("for-await not translated: %#v", fd.Body[0])
	}
	// A plain for-of is not marked Await.
	prog, _ = Parse("t.js", "for (const x of y) {}")
	if prog.Body[0].(*ast.ForOfStmt).Await {
		t.Fatalf("plain for-of wrongly marked Await")
	}
}

func TestRegExpTranslation(t *testing.T) {
	r, ok := parseOneExpr(t, "/ab+c/gi").(*ast.RegExpLit)
	if !ok || r.Pattern != "ab+c" || r.Flags != "gi" {
		t.Fatalf("regexp literal not translated: %#v", parseOneExpr(t, "/ab+c/gi"))
	}
}

func TestEarlyErrorRedeclaration(t *testing.T) {
	// These must be rejected at parse time (not ErrUnsupported).
	bad := []string{
		"{ let f; let f; }",
		"{ let f; const f = 1; }",
		"{ let f; var f; }",
		"{ var f; let f; }",
		"{ let f; function f() {} }",
		"{ const f = 0; class f {} }",
		"let x; let x;",     // top-level duplicate lexical
		"let x; var x;",     // top-level lexical vs var
		"let x; { var x; }", // nested var hoists into the lexical scope
		"switch (0) { case 1: let f; default: let f; }",
		"const x;",        // const without initializer
		"const a = 1, b;", // one binding missing initializer
	}
	for _, src := range bad {
		_, err := Parse("t.js", src)
		if err == nil {
			t.Fatalf("%q: expected a SyntaxError, parsed cleanly", src)
		}
		if errors.Is(err, ErrUnsupported) {
			t.Fatalf("%q: got ErrUnsupported, want a syntax error", src)
		}
	}
}

func TestStrictModeEarlyErrors(t *testing.T) {
	// Must be rejected at parse time when strict.
	bad := []string{
		`"use strict"; var eval = 1;`,
		`"use strict"; var arguments = 1;`,
		`"use strict"; eval = 1;`,
		`"use strict"; arguments++;`,
		`"use strict"; var implements = 1;`,
		`"use strict"; let yield = 1;`,
		`"use strict"; function eval() {}`,
		`"use strict"; function f(eval) {}`,
		`"use strict"; function f(a, a) {}`,
		`"use strict"; var f = function(arguments) {};`,
		`"use strict"; try {} catch (eval) {}`,
		`"use strict"; var f = package => 1;`,          // reserved word as arrow param
		`"use strict"; class C { m(a, a) {} }`,         // dup param in a (strict) method
		`function f() { "use strict"; var eval = 1; }`, // function-level directive
		`var f = (a, a) => 1;`,                         // arrow dup param: always an error
		`class C { m(a, a) {} }`,                       // class body is always strict
	}
	for _, src := range bad {
		_, err := Parse("t.js", src)
		if err == nil {
			t.Fatalf("%q: expected a SyntaxError, parsed cleanly", src)
		}
		if errors.Is(err, ErrUnsupported) {
			t.Fatalf("%q: got ErrUnsupported, want a syntax error", src)
		}
	}
}

func TestUseStrictNonSimpleParams(t *testing.T) {
	// A "use strict" directive is illegal when the parameter list is non-simple.
	bad := []string{
		`function f(...args) { "use strict"; }`,
		`function f(a = 1) { "use strict"; }`,
		`function f([a]) { "use strict"; }`,
		`function f({a}) { "use strict"; }`,
		`var f = ([a]) => { "use strict"; };`,
		`class C { m([a]) { "use strict"; } }`,
		`({ m([a]) { "use strict"; } });`,
	}
	for _, src := range bad {
		_, err := Parse("t.js", src)
		if err == nil {
			t.Fatalf("%q: expected a SyntaxError, parsed cleanly", src)
		}
		if errors.Is(err, ErrUnsupported) {
			t.Fatalf("%q: got ErrUnsupported, want a syntax error", src)
		}
	}
	// Simple params with "use strict", or non-simple params WITHOUT the directive: both legal.
	good := []string{
		`function f(a, b) { "use strict"; return a; }`,
		`function f(...args) { return args.length; }`,
		`function f([a]) { return a; }`,
		`var f = (a = 1) => a;`,
	}
	for _, src := range good {
		if _, err := Parse("t.js", src); err != nil {
			t.Fatalf("%q: should parse, got %v", src, err)
		}
	}
}

func TestObjectMethodDuplicateParams(t *testing.T) {
	// Object-literal methods forbid duplicate parameters (even in sloppy mode).
	bad := []string{
		`({ m(a, a) {} });`,
		`({ foo(b, c, b) {} });`,
	}
	for _, src := range bad {
		if _, err := Parse("t.js", src); err == nil {
			t.Fatalf("%q: expected a SyntaxError, parsed cleanly", src)
		}
	}
	// A plain function with duplicate params is still legal in sloppy mode.
	if _, err := Parse("t.js", "function f(a, a) {}"); err != nil {
		t.Fatalf("sloppy function dup params should parse, got %v", err)
	}
}

func TestStrictModeSloppyAllowed(t *testing.T) {
	// The same constructs are legal in sloppy mode and must still parse.
	good := []string{
		"var eval = 1;",
		"var arguments = 1;",
		"eval = 1;",
		"var implements = 1;",
		"var letx = 1; var yield = 2;",
		"function eval() {}",
		"function f(eval) {}",
		"function f(a, a) {}", // sloppy duplicate params: allowed
		"try {} catch (eval) {}",
		"var f = function(arguments) {};",
		`"use strict"; var x = 1; var y = 2;`, // a real use-strict program with clean bindings
		`"use strict"; function f(a, b) { return a + b; }`,
	}
	for _, src := range good {
		if _, err := Parse("t.js", src); err != nil {
			t.Fatalf("%q: should parse, got %v", src, err)
		}
	}
}

func TestEarlyErrorValidPrograms(t *testing.T) {
	// These are legal and must still parse (guard against false positives).
	good := []string{
		"var f; var f;",                   // var redeclaration is allowed
		"function f() {} var f;",          // top-level function + var: both var-scoped
		"function f() {} function f() {}", // duplicate top-level function: allowed
		"let f; { let f; }",               // shadowing in a nested block
		"{ let f; } { let f; }",           // siblings
		"let f; function g() { var f; }",  // var inside a nested function: separate scope
		"let x = 1; const y = 2;",         // distinct names
		"for (let i = 0; i < 1; i++) { let i; }",
		"try { let e; } catch (e) {}", // catch param vs try-block let: separate scopes
		"if (1) { let f; } else { let f; }",
	}
	for _, src := range good {
		if _, err := Parse("t.js", src); err != nil {
			t.Fatalf("%q: should parse, got %v", src, err)
		}
	}
}

func TestUnsupportedModernSyntax(t *testing.T) {
	for _, src := range []string{
		"class C { m() { (class Z { accessor #x = 1 }); } }", // `++` on a private member is not translated
	} {
		if _, err := Parse("t.js", src); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("%q: want ErrUnsupported, got %v", src, err)
		}
	}
}
