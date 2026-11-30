package runtime

import "testing"

// A call written as an assignment's, an update's or a for-in/of head's target (Annex B, as V8 runs
// it, strict code too): the call runs, then V8's ReferenceError, before any value is computed; a
// logical assignment or a destructuring target is still a SyntaxError. Each row is node 23.11's.
func TestCallAsTarget(t *testing.T) {
	const pre = `var log = []; function f() { log.push("f"); return {}; } function v() { log.push("v"); return 1; }
		function run(s) { log = []; try { (0, eval)(s); return "ok " + log; } catch (e) { return e.constructor.name + ": " + e.message + " " + log; } } `
	cases := []struct{ src, want string }{
		{`run("f() = v()")`, "ReferenceError: Invalid left-hand side in assignment f"},
		{`run("f() += v()")`, "ReferenceError: Invalid left-hand side in assignment f"},
		{`run("f()++")`, "ReferenceError: Invalid left-hand side expression in postfix operation f"},
		{`run("--f()")`, "ReferenceError: Invalid left-hand side expression in prefix operation f"},
		{`run("for (f() in {a: 1}) v();")`, "ReferenceError: Invalid left-hand side in for-loop f"},
		{`run("for (f() of [1]) v();")`, "ReferenceError: Invalid left-hand side in for-loop f"},
		{`run("for (f() in {}) ;")`, "ok "},
		{`run("'use strict'; f() = 1")`, "ReferenceError: Invalid left-hand side in assignment f"},
		{`run("if (0) f() = 1; 2")`, "ok "},
		{`run("function* g() { try { yield 1; } finally { log.push('closed'); } } for (f() of g()) ;")`, "ReferenceError: Invalid left-hand side in for-loop f,closed"},
		{`run("f() &&= 1").split(":")[0]`, "SyntaxError"},
		{`run("[f()] = [1]").split(":")[0]`, "SyntaxError"},
		{`run("f() = (() => { let a; let a; })").split(":")[0]`, "SyntaxError"},
		{`run("f?.() = 1").split(":")[0]`, "SyntaxError"},
	}
	for _, c := range cases {
		for _, tr := range stackTiers {
			got, _ := runStackProg(t, pre+c.src, tr.opts...)
			if got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.src, tr.name, got, c.want)
			}
		}
	}
}
