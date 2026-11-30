package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

func TestLiteralBranchSemantics(t *testing.T) {
	cases := []struct{ name, src string }{
		{"hoisted_var_in_dead_arm", `(function(){ if (0) { var a = 1; } return typeof a === "undefined" && a === undefined; })()`},
		{"hoisted_var_while", `(function(){ while (false) { var a = 1; } return a === undefined; })()`},
		{"hoisted_fn_after_return", `(function(){ return g() === 7; function g(){ return 7; } })()`},
		{"var_after_return", `(function(){ var r = (function(){ return a; var a = 5; })(); return r === undefined; })()`},
		{"let_after_return_block", `(function(){ { return 1; let q = 2; } })() === 1`},
		{"dead_break_still_loops", `(function(){ var n = 0; for (;;) { if (0) break; if (++n > 3) break; } return n === 4; })()`},
		{"if_true_value", `(function(){ var r; if (1 < 2) r = "a"; else r = "b"; return r === "a"; })()`},
		{"if_false_else", `(function(){ var r; if (2 < 1) r = "a"; else r = "b"; return r === "b"; })()`},
		{"nan_compare", `(function(){ var r = 0; if (0/0 < 1) r = 1; if (!(0/0 === 0/0)) r += 2; return r === 2; })()`},
		{"cond_arms", `(1 ? 2 : 3) === 2 && (0 ? 2 : 3) === 3 && (-0 ? 2 : 3) === 3`},
		{"dowhile_false_once", `(function(){ var n = 0; do { n++; } while (0); return n === 1; })()`},
		{"dowhile_true_continue", `(function(){ var n = 0; do { n++; if (n < 3) continue; break; } while (1); return n === 3; })()`},
		{"while_true_return", `(function(){ var n = 0; while (true) { if (++n == 5) return n === 5; } })()`},
		{"short_circuit_literal", `(function(){ var c = 0; function t(){ c++; return 1; } var a = (0 && t()) || 5; return c === 0 && a === 5; })()`},
		{"dead_fn_in_dead_arm", `(function(){ if (0) { function z(){ return 1; } } return typeof z === "undefined"; })()`},
		{"switch_after_return", `(function(x){ switch (x) { case 1: return "a"; case 2: return "b"; } return "c"; })(2) === "b"`},
		{"finally_after_return", `(function(){ var s = ""; try { return s; s += "x"; } finally { s += "f"; } })() === ""`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runSrc(t, tc.src); got != value.True {
				t.Fatalf("%s: got %v", tc.src, got)
			}
		})
	}
}

// TestLiteralBranchSemanticsRealm covers what compiling a decided branch or an unreachable statement
// must keep: TDZ, Annex B block functions, completion values, suspension points, early errors and
// derived-constructor checks. Every row was checked against node 23.
func TestLiteralBranchSemanticsRealm(t *testing.T) {
	cases := []struct{ name, src string }{
		{"tdz_closure_over_let_after_return", `(function(){ var g = (function(){ var h = () => x; return h; let x = 1; })(); try { g(); return false; } catch (e) { return e instanceof ReferenceError; } })()`},
		{"block_fn_after_return", `(function(){ { return f() === 1; function f(){ return 1; } } })()`},
		{"switch_fn_after_return", `(function(v){ switch (v) { case 1: return f() === 2; function f(){ return 2; } } })(1)`},
		{"switch_tdz_after_break", `(function(v){ try { switch (v) { case 0: break; let y = 1; case 1: y = 5; return false; } } catch (e) { return e instanceof ReferenceError; } })(1)`},
		{"annexb_fn_after_break", `(new Function("l: { break l; function f(){} } return typeof f === 'undefined';"))()`},
		{"annexb_fn_dead_else", `(new Function("if (0) {} else { function g(){} } return typeof g === 'function';"))()`},
		{"eval_completion_while_false", `eval("1; while (false) {}") === undefined && eval("1; while (0) 2;") === undefined`},
		{"eval_completion_dowhile_false", `eval("1; do {} while (false)") === undefined && eval("1; do { 3 } while (false)") === 3`},
		{"eval_completion_if_literal", `eval("1; if (false) 2;") === undefined && eval("1; if (true);") === undefined && eval("1; if (1) 5; else 6") === 5`},
		{"eval_completion_after_break", `eval("7; do { 8; break; 9 } while (1)") === 8 && eval("l: { 1; break l; 2 }") === 1`},
		{"gen_yield_in_dropped_and", `(function(){ function* g(){ if (0 && (yield 1)) {} if (1 || (yield 2)) { yield 3; } yield 4; } return [...g()].join() === "3,4"; })()`},
		{"gen_yield_in_dead_arm", `(function(){ function* g(){ var a = 0 ? yield 1 : 5; while (0) yield 6; yield a; return 7; yield 8; } return [...g()].join() === "5"; })()`},
		{"derived_ctor_dead_super", `(function(){ class A {} class B extends A { constructor(){ if (0) super(); } } try { new B(); return false; } catch (e) { return e instanceof ReferenceError; } })()`},
		{"derived_ctor_live_super", `(function(){ class A { constructor(){ this.v = 3; } } class B extends A { constructor(){ if (1) super(); } } return new B().v === 3; })()`},
		{"ternary_live_local", `(function(){ let x = 3, y = 4; let z = 1 ? x : y; x = 7; return z === 3 && (0 ? x : y) === 4; })()`},
		{"const_compare_tdz", `(function(){ try { (function(){ if (a < 9) return; const a = 5; })(); return false; } catch (e) { return e instanceof ReferenceError; } })()`},
		{"early_error_in_dead_arm", `(function(){ var n = 0; for (var src of ["if (false) { continue; }", "if (0) { let a; var a; }", "(function(){ return; /(?<a>x)(?<a>y)/; })", "a: { if (0) { a: ; } }", "0 ? super.x : 1"]) { try { (0, eval)(src); } catch (e) { if (e instanceof SyntaxError) n++; } } return n === 5; })()`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runBuiltinsStr(t, tc.src); got != "true" {
				t.Fatalf("%s: got %s", tc.src, got)
			}
		})
	}
}
