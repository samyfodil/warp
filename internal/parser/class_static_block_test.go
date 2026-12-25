package parser

import (
	"strings"
	"testing"
)

// TestClassStaticBlockEarlyErrors pins the two ClassStaticBlockBody early errors:
//
//   - "It is a Syntax Error if ContainsArguments of ClassStaticBlockStatementList is true." A static
//     block compiles to its own function that binds no `arguments`, so without the check the name
//     would resolve to the ENCLOSING function's arguments object.
//   - The body is `ClassStaticBlockStatementList : StatementList[~Yield, +Await, ~Return]opt`; a
//     ReturnStatement needs [+Return], so `return` is a Syntax Error.
//
// The checks ride the walkFind core, parameterised by which nested function boundaries are
// transparent (fnDescent): arrows only for `arguments`, none for `return`.
//
// ABLATION: drop the two `if stmtsContain…` guards from the `f.Block != nil` arm of checkClassErrors
// and every `wantErr` row below fails with "accepted, want SyntaxError".
//
// One row (`arguments` through an ARROW inside a static block) differs between node and bun:
// ContainsArguments descends into an ArrowFunction, so node's SyntaxError is the spec answer.
func TestClassStaticBlockEarlyErrors(t *testing.T) {
	for _, c := range []struct{ name, src, wantErr string }{
		// ── ContainsArguments ───────────────────────────────────────────────────────────────────
		{"arguments bare", `class A { static { arguments } }`, "'arguments'"},
		{"arguments in enclosing fn", `function f(){ class A { static { f = typeof arguments } } }`, "'arguments'"},
		{"arguments read prop", `class A { static { arguments.length } }`, "'arguments'"},
		{"arguments in call arg", `class A { static { g(arguments) } }`, "'arguments'"},
		{"arguments in nested block", `class A { static { { arguments } } }`, "'arguments'"},
		{"arguments in if", `class A { static { if (b) arguments; } }`, "'arguments'"},
		{"arguments in try", `class A { static { try { arguments } catch (e) {} } }`, "'arguments'"},
		{"arguments in var init", `class A { static { var v = arguments; } }`, "'arguments'"},
		{"arguments in using init", `class A { static { using v = arguments; } }`, "'arguments'"},
		// node + spec say SyntaxError here; bun 1.3.13 accepts it. Arrows are transparent to
		// ContainsArguments, so warp follows node.
		{"arguments via arrow", `class A { static { (() => arguments)() } }`, "'arguments'"},
		{"arguments via arrow param default", `class A { static { ((v = arguments) => v)() } }`, "'arguments'"},

		// ── [~Return] ───────────────────────────────────────────────────────────────────────────
		{"bare return", `class A { static { return; } }`, "Illegal return statement"},
		{"return with value", `class A { static { return 1; } }`, "Illegal return statement"},
		{"return in nested block", `class A { static { if (b) { return 1; } } }`, "Illegal return statement"},
		{"return in loop", `class A { static { for (;;) { return; } } }`, "Illegal return statement"},
		{"return in try", `class A { static { try { return } finally {} } }`, "Illegal return statement"},
		{"return in switch", `class A { static { switch (b) { case 1: return; } } }`, "Illegal return statement"},
		{"return in labelled block", `class A { static { L: { return; } } }`, "Illegal return statement"},
		{"return in nested class block", `class A { static { class B { static { return; } } } }`, "Illegal return statement"},

		// ── NEGATIVE rows: what must NOT change ─────────────────────────────────────────────────
		// `arguments` inside a nested ORDINARY function is that function's own binding.
		{"ok arguments in fn decl", `class A { static { function g(){ return arguments } g(1) } }`, ""},
		{"ok arguments in fn expr", `class A { static { (function(){ return arguments.length })(1) } }`, ""},
		{"ok arguments in method", `class A { static { ({ m(){ return arguments } }).m() } }`, ""},
		{"ok arguments in nested class field", `class A { static { class B { x = function(){ return arguments } } } }`, ""},
		// `return` binds to the nearest function of ANY kind — an arrow included.
		{"ok return in arrow", `class A { static { (() => { return 1 })() } }`, ""},
		{"ok return in fn decl", `class A { static { function g(){ return 1 } g() } }`, ""},
		{"ok return in fn expr", `class A { static { (function(){ return 1 })() } }`, ""},
		{"ok return in async arrow", `class A { static { (async () => { return 1 })() } }`, ""},
		{"ok return in generator", `class A { static { (function*(){ return 1 })() } }`, ""},
		{"ok return in nested class method", `class A { static { class B { m(){ return 1 } } } }`, ""},
		// A method/field/constructor `return` is untouched; so is an ordinary static block.
		{"ok plain static block", `class A { static { A.tag = 1; } }`, ""},
		{"ok return in method", `class A { m(){ return 1 } static s(){ return 2 } }`, ""},
		{"ok await in static block", `class A { static { } }`, ""},
		// The neighbouring static-block restrictions still fire (they share the same arm).
		{"still rejects super call", `class A extends B { static { super() } }`, "'super'"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := Parse("t.js", c.src)
			switch {
			case c.wantErr == "" && err != nil:
				t.Fatalf("rejected, want accepted: %q -> %v", c.src, err)
			case c.wantErr != "" && err == nil:
				t.Fatalf("accepted, want SyntaxError: %q", c.src)
			case c.wantErr != "":
				if !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("wrong error for %q: got %v, want one mentioning %s", c.src, err, c.wantErr)
				}
			}
		})
	}
}
