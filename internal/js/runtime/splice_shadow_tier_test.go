package runtime

// A spliced body's bindings shadow the enclosing scope's same-named bindings, and every name-keyed fact
// the compiler holds about the enclosing one (the const flag included) must be shielded for the length of
// the body, not just its slot. Every splice route is covered (var-bound literal, declared function, IIFE,
// array-method callback, apply/spread), plus a parameter re-declared by a `var` in the body, the const
// staying a const after the splice, and a let in its dead zone. Every `want` is node v23.11.1's answer.

import "testing"

func spliceShadowRows() []tierStringCase {
	return []tierStringCase{
		{"sh_const_param_literal", `(function(){ const a = 1; var g = function(a){ a = a + 1; return a; }; return g(5) + a; })()`, "7"},
		{"sh_const_param_decl", `(function(){ const a = 1; function g(a){ a = a + 1; return a; } return g(5) + a; })()`, "7"},
		{"sh_const_var_in_body", `(function(){ const b = 1; var g = function(a){ var b = a; b = b * 2; return b; }; return g(5) + b; })()`, "11"},
		{"sh_const_param_loop", `(function(){ const x = 2; var s = 0; for (var i = 0; i < 600; i++) { s = s + (function(x){ x = x + 1; return x; })(i); } return s + x; })()`, "180302"},
		{"sh_const_param_callback", `(function(){ const v = 100; return [1,2,3].map(function(v){ v = v * 10; return v; }).reduce(function(p,q){ return p+q; }, 0) + v; })()`, "160"},
		{"sh_const_param_apply", `(function(){ const a = 1; function g(a,b){ a = a + b; return a; } var ar=[2,3]; var s=0; for (var i=0;i<600;i++){ s = s + g.apply(null, ar); } return s + a; })()`, "3001"},
		{"sh_const_param_spread", `(function(){ const a = 1; function g(a,b){ a = a + b; return a; } var ar=[2,3]; var s=0; for (var i=0;i<600;i++){ s = s + g(...ar); } return s + a; })()`, "3001"},
		{"sh_dup_param_var", `(function(){ var a = 10; var g = function(a){ var a; a = a + 1; return a; }; return g(5) + a; })()`, "16"},
		{"sh_const_after_splice", `(function(){ const a = 1; var g = function(a){ a = 2; return a; }; var r = g(0); try { a = 5; } catch (e) { return r + ":" + e.constructor.name; } return "no throw"; })()`, "2:TypeError"},
		{"sh_let_tdz_param", `(function(){ var g = function(z){ z = z + 1; return z; }; var r = g(1); let z = 7; return r + z; })()`, "9"},
	}
}

func TestSpliceShadowTiers(t *testing.T) { runTierStringCases(t, spliceShadowRows()) }
