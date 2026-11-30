package parser

import (
	"errors"
	"testing"
	"unicode/utf16"

	"github.com/samyfodil/warp/internal/ast"
)

func parseOneExpr(t *testing.T, src string) ast.Expr {
	t.Helper()
	prog, err := Parse("test.js", src)
	if err != nil {
		t.Fatalf("Parse(%q): %v", src, err)
	}
	if len(prog.Body) != 1 {
		t.Fatalf("Parse(%q): %d statements, want 1", src, len(prog.Body))
	}
	es, ok := prog.Body[0].(*ast.ExprStmt)
	if !ok {
		t.Fatalf("Parse(%q): stmt %T, want *ast.ExprStmt", src, prog.Body[0])
	}
	return es.X
}

func TestNumberLiterals(t *testing.T) {
	cases := map[string]float64{
		"0":     0,
		"42":    42, // int64 path
		"1.5":   1.5,
		"1e3":   1000,
		"0xff":  255,
		"3.125": 3.125,
	}
	for src, want := range cases {
		n, ok := parseOneExpr(t, src).(*ast.NumberLit)
		if !ok {
			t.Fatalf("%q: not a NumberLit", src)
		}
		if n.Value != want {
			t.Fatalf("%q: value %v, want %v", src, n.Value, want)
		}
	}
}

func TestStringLiteralUTF16(t *testing.T) {
	e := parseOneExpr(t, `"a𝄞b"`) // contains a non-BMP code point (surrogate pair)
	s, ok := e.(*ast.StringLit)
	if !ok {
		t.Fatalf("not a StringLit: %T", e)
	}
	want := utf16.Encode([]rune("a𝄞b"))
	if len(s.Value) != len(want) || len(s.Value) != 4 {
		t.Fatalf("units=%v want %v", s.Value, want)
	}
	for i := range want {
		if s.Value[i] != want[i] {
			t.Fatalf("unit %d = %#x want %#x", i, s.Value[i], want[i])
		}
	}
}

func TestStringLiteralASCII(t *testing.T) {
	cases := map[string][]uint16{
		`""`:      {},
		`"hi"`:    {'h', 'i'},
		`"warp1"`: {'w', 'a', 'r', 'p', '1'},
	}
	for src, want := range cases {
		s, ok := parseOneExpr(t, src).(*ast.StringLit)
		if !ok {
			t.Fatalf("%s: not a StringLit", src)
		}
		if len(s.Value) != len(want) {
			t.Fatalf("%s: len %d want %d", src, len(s.Value), len(want))
		}
		for i := range want {
			if s.Value[i] != want[i] {
				t.Fatalf("%s: unit %d = %d want %d", src, i, s.Value[i], want[i])
			}
		}
	}
}

func TestBooleanAndNull(t *testing.T) {
	if b, ok := parseOneExpr(t, "true").(*ast.BoolLit); !ok || !b.Value {
		t.Fatal("true did not translate to BoolLit{true}")
	}
	if b, ok := parseOneExpr(t, "false").(*ast.BoolLit); !ok || b.Value {
		t.Fatal("false did not translate to BoolLit{false}")
	}
	if _, ok := parseOneExpr(t, "null").(*ast.NullLit); !ok {
		t.Fatal("null did not translate to NullLit")
	}
}

func TestIdentifier(t *testing.T) {
	id, ok := parseOneExpr(t, "foo").(*ast.Ident)
	if !ok || id.Name != "foo" {
		t.Fatalf("identifier translation wrong: %#v", parseOneExpr(t, "foo"))
	}
}

func TestBinaryExprAndPrecedence(t *testing.T) {
	// 1 + 2 * 3  ->  (+ 1 (* 2 3))
	e := parseOneExpr(t, "1 + 2 * 3")
	add, ok := e.(*ast.BinaryExpr)
	if !ok || add.Op != "+" {
		t.Fatalf("top expr not '+': %#v", e)
	}
	if l, ok := add.Left.(*ast.NumberLit); !ok || l.Value != 1 {
		t.Fatalf("left not 1: %#v", add.Left)
	}
	mul, ok := add.Right.(*ast.BinaryExpr)
	if !ok || mul.Op != "*" {
		t.Fatalf("right not '*': %#v", add.Right)
	}
	if r, ok := mul.Left.(*ast.NumberLit); !ok || r.Value != 2 {
		t.Fatalf("mul.left not 2: %#v", mul.Left)
	}
}

func TestVarDecl(t *testing.T) {
	cases := []struct {
		src, kind, name string
	}{
		{"var x = 1;", "var", "x"},
		{"let y = 2;", "let", "y"},
		{"const z = 3;", "const", "z"},
	}
	for _, c := range cases {
		prog, err := Parse("test.js", c.src)
		if err != nil {
			t.Fatalf("Parse(%q): %v", c.src, err)
		}
		d, ok := prog.Body[0].(*ast.VarDecl)
		if !ok {
			t.Fatalf("%q: stmt %T, want *ast.VarDecl", c.src, prog.Body[0])
		}
		if d.Kind != c.kind {
			t.Fatalf("%q: kind %q, want %q", c.src, d.Kind, c.kind)
		}
		if len(d.Bindings) != 1 || d.Bindings[0].Target.(*ast.IdentPat).Name != c.name {
			t.Fatalf("%q: bindings %#v", c.src, d.Bindings)
		}
		if _, ok := d.Bindings[0].Init.(*ast.NumberLit); !ok {
			t.Fatalf("%q: init %T, want *ast.NumberLit", c.src, d.Bindings[0].Init)
		}
	}
}

func TestVarDeclMultipleAndNoInit(t *testing.T) {
	prog, err := Parse("test.js", "var a = 1, b;")
	if err != nil {
		t.Fatal(err)
	}
	d := prog.Body[0].(*ast.VarDecl)
	if len(d.Bindings) != 2 {
		t.Fatalf("bindings=%d want 2", len(d.Bindings))
	}
	if d.Bindings[0].Init == nil || d.Bindings[1].Init != nil {
		t.Fatalf("expected first init set, second nil: %#v", d.Bindings)
	}
}

func TestAssignExpr(t *testing.T) {
	a, ok := parseOneExpr(t, "x = 5").(*ast.AssignExpr)
	if !ok {
		t.Fatalf("not an AssignExpr")
	}
	if a.Name != "x" {
		t.Fatalf("name=%q want x", a.Name)
	}
	if n, ok := a.Value.(*ast.NumberLit); !ok || n.Value != 5 {
		t.Fatalf("value=%#v want NumberLit 5", a.Value)
	}
}

func TestLogicalAndMemberCompoundAssignTranslate(t *testing.T) {
	// Logical assignment and compound/logical assignment to members.
	for _, src := range []string{"x &&= 1;", "x ||= 1;", "x ??= 1;", "o.x += 1;", "o[k] *= 2;", "o.x ||= 1;"} {
		if _, err := Parse("test.js", src); err != nil {
			t.Fatalf("%q: unexpected error %v", src, err)
		}
	}
}

func TestDestructuringAssignTranslation(t *testing.T) {
	// `[a, b] = c` and `({x} = c)` lower to DestructureAssign.
	if _, ok := parseOneExpr(t, "[a, b] = c").(*ast.DestructureAssign); !ok {
		t.Fatalf("array destructuring-assign not translated: %#v", parseOneExpr(t, "[a, b] = c"))
	}
	da, ok := parseOneExpr(t, "({x, y} = c)").(*ast.DestructureAssign)
	if !ok {
		t.Fatalf("object destructuring-assign not translated")
	}
	if _, ok := da.Target.(*ast.ObjectPat); !ok {
		t.Fatalf("target not an ObjectPat: %#v", da.Target)
	}
}

func TestOptionalChainNowParses(t *testing.T) {
	// Optional chaining (OptChainExpr + Optional flags).
	for _, src := range []string{"a?.b;", "a?.[x];", "a?.();", "a?.b.c?.d;"} {
		if _, err := Parse("test.js", src); err != nil {
			t.Fatalf("Parse(%q): %v", src, err)
		}
	}
}

func TestBlockStatement(t *testing.T) {
	prog, err := Parse("test.js", "{ 1; 2; }")
	if err != nil {
		t.Fatal(err)
	}
	blk, ok := prog.Body[0].(*ast.BlockStmt)
	if !ok {
		t.Fatalf("stmt %T, want *ast.BlockStmt", prog.Body[0])
	}
	if len(blk.Body) != 2 {
		t.Fatalf("block has %d stmts, want 2", len(blk.Body))
	}
}

func TestIfStatement(t *testing.T) {
	prog, _ := Parse("test.js", "if (1) 2; else 3;")
	ifs, ok := prog.Body[0].(*ast.IfStmt)
	if !ok {
		t.Fatalf("stmt %T, want *ast.IfStmt", prog.Body[0])
	}
	if ifs.Cond == nil || ifs.Then == nil || ifs.Else == nil {
		t.Fatalf("if parts incomplete: %#v", ifs)
	}

	prog, _ = Parse("test.js", "if (1) 2;")
	if ifs := prog.Body[0].(*ast.IfStmt); ifs.Else != nil {
		t.Fatal("if without else should have nil Else")
	}
}

func TestWhileStatement(t *testing.T) {
	prog, _ := Parse("test.js", "while (1) 2;")
	if _, ok := prog.Body[0].(*ast.WhileStmt); !ok {
		t.Fatalf("stmt %T, want *ast.WhileStmt", prog.Body[0])
	}
}

func TestEmptyStatement(t *testing.T) {
	prog, _ := Parse("test.js", ";")
	if _, ok := prog.Body[0].(*ast.EmptyStmt); !ok {
		t.Fatalf("stmt %T, want *ast.EmptyStmt", prog.Body[0])
	}
}

// untranslatable is a construct the grammar accepts but this package refuses (a private accessor field),
// so error-propagation tests get the error from this package.
const untranslatable = "(class C { accessor #x = 1 })"

func TestUnsupportedPropagatesThroughControlFlow(t *testing.T) {
	// An unsupported node inside a block / if / while body must propagate rather than be swallowed.
	for _, src := range []string{"{ " + untranslatable + "; }", "if (1) " + untranslatable + ";", "while (1) " + untranslatable + ";"} {
		if _, err := Parse("test.js", src); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("%q: want ErrUnsupported, got %v", src, err)
		}
	}
}

// TestUnsupportedPropagatesFromOperandAndStatement checks an unsupported node propagates out of a
// statement, a binary operand and a function body.
func TestUnsupportedPropagatesFromOperandAndStatement(t *testing.T) {
	for _, src := range []string{
		untranslatable + ";",                              // statement position
		"1 + " + untranslatable + ";",                     // binary operand
		"(function(){ return " + untranslatable + "; });", // function body
	} {
		if _, err := Parse("test.js", src); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("%q: want ErrUnsupported, got %v", src, err)
		}
	}
}

func TestFuncDecl(t *testing.T) {
	prog, err := Parse("test.js", "function f(a, b) { return a; }")
	if err != nil {
		t.Fatal(err)
	}
	fd, ok := prog.Body[0].(*ast.FuncDecl)
	if !ok {
		t.Fatalf("stmt %T, want *ast.FuncDecl", prog.Body[0])
	}
	if fd.Name != "f" || len(fd.Params) != 2 || fd.Params[0].Name != "a" || fd.Params[1].Name != "b" {
		t.Fatalf("func header wrong: %#v", fd)
	}
	if len(fd.Body) != 1 {
		t.Fatalf("body has %d stmts, want 1", len(fd.Body))
	}
	if _, ok := fd.Body[0].(*ast.ReturnStmt); !ok {
		t.Fatalf("body[0] %T, want *ast.ReturnStmt", fd.Body[0])
	}
}

func TestFuncExprAndCall(t *testing.T) {
	prog, _ := Parse("test.js", "var g = function(x) { return x; };")
	d := prog.Body[0].(*ast.VarDecl)
	fl, ok := d.Bindings[0].Init.(*ast.FuncLit)
	if !ok || len(fl.Params) != 1 || fl.Params[0].Name != "x" {
		t.Fatalf("function expression wrong: %#v", d.Bindings[0].Init)
	}

	call, ok := parseOneExpr(t, "f(1, 2)").(*ast.CallExpr)
	if !ok {
		t.Fatalf("not a CallExpr")
	}
	if id, ok := call.Callee.(*ast.Ident); !ok || id.Name != "f" {
		t.Fatalf("callee wrong: %#v", call.Callee)
	}
	if len(call.Args) != 2 {
		t.Fatalf("args=%d want 2", len(call.Args))
	}
}

func TestObjectAndMemberTranslation(t *testing.T) {
	if o, ok := parseOneExpr(t, "({a: 1, b: 2})").(*ast.ObjectLit); !ok || len(o.Props) != 2 {
		t.Fatalf("object literal wrong: %#v", parseOneExpr(t, "({a: 1, b: 2})"))
	}
	if m, ok := parseOneExpr(t, "o.x").(*ast.MemberExpr); !ok || m.Computed || m.Key != "x" {
		t.Fatalf("dot member wrong")
	}
	if m, ok := parseOneExpr(t, "o[k]").(*ast.MemberExpr); !ok || !m.Computed {
		t.Fatalf("computed member wrong")
	}
	if ma, ok := parseOneExpr(t, "o.x = 1").(*ast.MemberAssignExpr); !ok || ma.Key != "x" {
		t.Fatalf("member assign wrong")
	}
	if _, ok := parseOneExpr(t, "this").(*ast.ThisExpr); !ok {
		t.Fatal("this not translated")
	}
}

func TestNewThrowTrySwitchTernary(t *testing.T) {
	if _, ok := parseOneExpr(t, "new F(1)").(*ast.NewExpr); !ok {
		t.Fatal("new not translated")
	}
	if _, ok := parseOneExpr(t, "a ? b : c").(*ast.CondExpr); !ok {
		t.Fatal("ternary not translated")
	}
	prog, _ := Parse("test.js", "throw 1;")
	if _, ok := prog.Body[0].(*ast.ThrowStmt); !ok {
		t.Fatalf("throw not translated: %T", prog.Body[0])
	}
	prog, _ = Parse("test.js", "try { a(); } catch (e) { b(); } finally { c(); }")
	tr, ok := prog.Body[0].(*ast.TryStmt)
	if !ok || !tr.HasCatch || tr.CatchParam != "e" || tr.Finally == nil {
		t.Fatalf("try not translated: %#v", prog.Body[0])
	}
	prog, _ = Parse("test.js", "switch (x) { case 1: break; default: ; }")
	sw, ok := prog.Body[0].(*ast.SwitchStmt)
	if !ok || len(sw.Cases) != 2 {
		t.Fatalf("switch not translated: %#v", prog.Body[0])
	}
}

func TestCompoundAssignDesugars(t *testing.T) {
	// x += 1  ->  x = x + 1
	a, ok := parseOneExpr(t, "x += 1").(*ast.AssignExpr)
	if !ok || a.Name != "x" {
		t.Fatalf("compound assign not an AssignExpr: %#v", parseOneExpr(t, "x += 1"))
	}
	b, ok := a.Value.(*ast.BinaryExpr)
	if !ok || b.Op != "+" {
		t.Fatalf("compound rhs not a '+' BinaryExpr: %#v", a.Value)
	}
	if id, ok := b.Left.(*ast.Ident); !ok || id.Name != "x" {
		t.Fatalf("compound lhs not the target ident: %#v", b.Left)
	}
}

func TestSyntaxError(t *testing.T) {
	if _, err := Parse("test.js", "1 +"); err == nil {
		t.Fatal("expected a syntax error")
	}
}

func TestUnaryAndUpdateExpr(t *testing.T) {
	for _, c := range []struct {
		src, op string
	}{{"-x", "-"}, {"+x", "+"}, {"!x", "!"}, {"typeof x", "typeof"}, {"void x", "void"}} {
		u, ok := parseOneExpr(t, c.src).(*ast.UnaryExpr)
		if !ok || u.Op != c.op {
			t.Fatalf("%q: got %#v", c.src, parseOneExpr(t, c.src))
		}
	}
	pre := parseOneExpr(t, "++x").(*ast.UpdateExpr)
	if pre.Op != "++" || !pre.Prefix || pre.Name != "x" {
		t.Fatalf("++x wrong: %#v", pre)
	}
	post := parseOneExpr(t, "x--").(*ast.UpdateExpr)
	if post.Op != "--" || post.Prefix || post.Name != "x" {
		t.Fatalf("x-- wrong: %#v", post)
	}
}

func TestForStatement(t *testing.T) {
	prog, err := Parse("test.js", "for (var i = 0; i < 3; i++) {}")
	if err != nil {
		t.Fatal(err)
	}
	f, ok := prog.Body[0].(*ast.ForStmt)
	if !ok {
		t.Fatalf("stmt %T, want *ast.ForStmt", prog.Body[0])
	}
	if f.Init == nil || f.Test == nil || f.Update == nil || f.Body == nil {
		t.Fatalf("for parts incomplete: %#v", f)
	}

	// Empty for-header: all three clauses nil.
	prog, _ = Parse("test.js", "for (;;) {}")
	f = prog.Body[0].(*ast.ForStmt)
	if f.Init != nil || f.Test != nil || f.Update != nil {
		t.Fatalf("for(;;) should have nil clauses: %#v", f)
	}
}

func TestMemberUpdateNowParses(t *testing.T) {
	// `++`/`--` on a member target, standalone and nested, including a PRIVATE member (UpdateExpr.PrivTarget).
	for _, src := range []string{"a.b++;", "1 + a.b++;", "--a[i];", "a.b.c++;",
		"class C { #x = 0; f() { return this.#x++; } }",
		"class C { #x = 0; f() { return 1 + --this.#x; } }",
		"class C { #x = 0; static f(o) { return o.#x++; } }"} {
		if _, err := Parse("test.js", src); err != nil {
			t.Fatalf("Parse(%q): %v", src, err)
		}
	}
}

// TestPrivateUpdateUndeclaredIsSyntaxError: a private update names a private element, so an undeclared
// one is the same early SyntaxError as any other private reference, not ErrUnsupported.
func TestPrivateUpdateUndeclaredIsSyntaxError(t *testing.T) {
	for _, src := range []string{"(function(){ o.#x++; });", "class C { f() { return this.#nope--; } }"} {
		_, err := Parse("test.js", src)
		if err == nil || errors.Is(err, ErrUnsupported) {
			t.Fatalf("Parse(%q): want a SyntaxError for the undeclared private name, got %v", src, err)
		}
	}
}
