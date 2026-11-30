//go:build amd64

package runtime

import "testing"

// A top-level `function f(){...}` is rewritten into `var f = <FuncLit>` so the direct-call closure
// splice can consider it (internal/compiler/funcdecl_splice.go), and restored when the splice
// declines. The rows pin every way the two forms differ (hoisting, name, duplicates); the rows the
// rewrite must REFUSE are load-bearing, since the corpus compares tiers and this pass feeds all of them.
func TestFuncDeclSpliceTierAgreement(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      float64
	}{
		// --- the splice SHOULD fire: declaration, then calls ---------------------------------
		{"decl then calls", `(function(){ function add(a,b){return a+b;} var s=0; for(var i=0;i<100;i=i+1){ s=s+add(i,1); } return s; })()`, 5050},
		{"two params, one call", `(function(){ function mul(a,b){return a*b;} return mul(6,7); })()`, 42},
		{"nested calls", `(function(){ function inc(x){return x+1;} return inc(inc(inc(0))); })()`, 3},
		{"decl after other stmts", `(function(){ var s=1; var t=2; function add(a,b){return a+b;} return add(s,t); })()`, 3},

		// --- HOISTING: a call BEFORE the declaration must still work -------------------------
		{"call before decl", `(function(){ var r = f(2); function f(x){ return x*10; } return r; })()`, 20},
		{"typeof before decl", `(function(){ var t = (typeof f) === "function" ? 1 : 0; function f(){} return t; })()`, 1},
		{"call through earlier closure", `(function(){ var run = function(){ return f(); }; var r = run(); function f(){ return 7; } return r; })()`, 7},

		// --- DUPLICATE declarations: the last wins from scope entry ---------------------------
		{"two decls, last wins", `(function(){ var r = f(); function f(){ return 1; } function f(){ return 2; } return r; })()`, 2},
		{"two decls, call after", `(function(){ function f(){ return 1; } function f(){ return 2; } return f(); })()`, 2},

		// --- the name is observable ------------------------------------------------------------
		{"f.name", `(function(){ function g(){} return g.name === "g" ? 1 : 0; })()`, 1},
		{"f.length", `(function(){ function g(a,b,c){} return g.length; })()`, 3},
		{"escapes as a value", `(function(){ function g(x){return x+1;} var h = g; return h(41); })()`, 42},
		{"passed as argument", `(function(){ function g(x){return x+1;} function ap(fn,v){return fn(v);} return ap(g,41); })()`, 42},

		// --- reassignment ----------------------------------------------------------------------
		{"reassigned after calls", `(function(){ function f(){return 1;} var a=f(); f = function(){return 2;}; return a*10+f(); })()`, 12},

		// --- recursion (self-reference keeps it captured) --------------------------------------
		{"recursion", `(function(){ function fib(n){ if(n<2) return n; return fib(n-1)+fib(n-2); } return fib(15); })()`, 610},

		// --- block-level declarations are Annex-B, NOT top level -------------------------------
		{"block-level decl", `(function(){ var r=0; { function b(){ return 5; } r = b(); } return r; })()`, 5},
		{"block decl then outer call", `(function(){ { function b(){ return 5; } } return b(); })()`, 5},

		// --- closures over enclosing locals -----------------------------------------------------
		{"captures enclosing local", `(function(){ var n=10; function add(a){return a+n;} var s=0; for(var i=0;i<5;i=i+1){ s=s+add(i); } return s; })()`, 60},
		{"returns a closure", `(function(){ function mk(a){ return function(b){ return a+b; }; } return mk(1)(2); })()`, 3},

		// --- arity mismatches (the splice requires exact arity) ---------------------------------
		{"called with too few", `(function(){ function f(a,b){ return b === undefined ? 1 : 0; } return f(1); })()`, 1},
		{"called with too many", `(function(){ function f(a){ return a; } return f(5,6); })()`, 5},

		// --- arguments / this inside a declaration ----------------------------------------------
		{"arguments inside", `(function(){ function f(a){ return arguments.length; } return f(1,2,3); })()`, 3},
		{"strict mode body", `(function(){ "use strict"; function f(a,b){return a+b;} var s=0; for(var i=0;i<100;i=i+1){ s=s+f(i,1); } return s; })()`, 5050},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runBothTiers(t, tc.src)
			if got[0] != got[1] {
				t.Fatalf("TIER DIVERGENCE bytecode=%v native=%v", got[0], got[1])
			}
			if !got[1].IsNumber() || got[1].Number() != tc.want {
				t.Fatalf("got %v, want %v (both tiers agreed, so BOTH are wrong)", got[1], tc.want)
			}
		})
	}
}
