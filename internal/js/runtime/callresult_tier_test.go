package runtime

// Tier battery for a call that writes its result straight into the local a declaration or an
// assignment statement stores it to (retargetLast on OpCall).

import "testing"

func TestCallResultTiers(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"decl", `(function(){ function g(v){ return v * 2 } function f(n){ var x = g(n); let y = g(x); const z = g(y); return x+':'+y+':'+z } return f(1)+','+f(3) })()`, "2:4:8,6:12:24"},
		{"self_arg", `(function(){ function g(v){ return v + 1 } function f(){ var x = 0; for (var i = 0; i < 5; i++) { x = g(x) } return x } return f() })()`, "5"},
		{"throw_keeps", `(function(){ function g(v){ if (v > 1) throw v; return v } function f(){ var x = 1; try { x = g(2) } catch (e) {} return x } return f() })()`, "1"},
		{"loop_let", `(function(){ function g(v){ return 'k' + v } function f(){ var r = ''; for (var i = 0; i < 3; i++) { let s = g(i); r += s } return r } return f() })()`, "k0k1k2"},
		{"method", `(function(){ var o = { v: 4, m(a){ return this.v + a } }; function f(){ var x = o.m(1); x = o.m(x); return x } return f() })()`, "9"},
		{"host", `(function(){ function f(a, b){ var m = Math.max(a, b); m = String(m); return typeof m + m } return f(3, 7) })()`, "string7"},
		{"recursive", `(function(){ function fib(n){ var a; if (n < 2) return n; a = fib(n - 1); var b = fib(n - 2); return a + b } return fib(15) })()`, "610"},
		{"closure_sees_box", `(function(){ function f(){ var x = 1; var get = function(){ return x }; function g(){ return get() + 10 } x = g(); return x + ':' + get() } return f() })()`, "11:11"},
		{"generator_caller", `(function(){ function g(v){ return v * 3 } function* gen(){ var x = g(1); yield x; x = g(x); yield x } return [...gen()].join() })()`, "3,9"},
		{"async_result", `(function(){ async function a(){ return 1 } function f(){ var p = a(); return p instanceof Promise } return f() })()`, "true"},
		{"cond_join", `(function(){ function g(v){ return v } function f(c){ var x = c ? g('a') : g('b'); return x } return f(1)+f(0) })()`, "ab"},
		{"seq", `(function(){ function g(v){ return v + 1 } function f(){ var x, y; x = g(1), y = g(x); return x + y } return f() })()`, "5"},
	})
}
