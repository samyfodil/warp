package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// Block lexical scoping: shadowing, sibling reuse, TDZ, const, and per-iteration capture of a loop-body `let`.
func TestBlockScope(t *testing.T) {
	num := []struct {
		src  string
		want float64
	}{
		{`let x = 1; { let x = 2; } x`, 1},
		{`let s = 0; { let x = 10; s += x; } { let x = 20; s += x; } s`, 30},
		{`let a = 5; { let b = a + 1; a = b; } a`, 6},
		{`let r = 0; { let x = 1; { let x = 2; { let x = 3; r = x; } r += x; } r += x; } r`, 6},
		// per-iteration capture: each loop-body `let j` is a fresh binding the closure keeps
		{`var fns = []; for (var i = 0; i < 3; i++) { let j = i; fns[i] = function(){ return j; }; }
		  fns[0]() + fns[1]() * 10 + fns[2]() * 100`, 210},
		// for-head `let`: a fresh per-iteration binding (the classic closure-in-loop), at script scope
		{`var f = []; for (let i = 0; i < 3; i++) { f[i] = function(){ return i; }; }
		  f[0]() + f[1]() * 10 + f[2]() * 100`, 210},
		// closure in the for condition captures that iteration's binding (0+1+2+3+4)
		{`var a = []; for (let i = 0; a[i] = function(){ return i; }, i < 5; ++i) {}
		  a[0]() + a[1]() + a[2]() + a[3]() + a[4]()`, 10},
		// closure in the for next-expression sees the post-increment value (1+2+3+4+5)
		{`var a = []; for (let i = 0; i < 5; a[i] = function(){ return i; }, ++i) {}
		  a[0]() + a[1]() + a[2]() + a[3]() + a[4]()`, 15},
	}
	for _, c := range num {
		wantNumber(t, c.src, runSrc(t, c.src), c.want)
	}

	boolc := []struct {
		src  string
		want bool
	}{
		{`let r = "live"; { try { y; } catch (e) { r = "threw"; } let y = 1; } r === "threw"`, true},
		{`let r = "live"; { const c = 1; try { c = 2; } catch (e) { r = "threw"; } } r === "threw"`, true},
	}
	for _, c := range boolc {
		if got := runSrc(t, c.src); got != value.Bool(c.want) {
			t.Errorf("run(%q) = %v, want %v", c.src, got, c.want)
		}
	}
}

// TestLoopHeadBindingsVisibleToDirectEval: a loop HEAD's `let`/`const` must be published to a direct eval in the body, per iteration (ForBodyEvaluation's per-iteration environment), in for-let, for-of and for-in. A miss shows as:
//
//	for (let a of [1]) eval("a")                 -> ReferenceError: a is not defined
//	var a = "OUTER"; for (let a of ["INNER"]) …  -> silently "OUTER", the SHADOWED binding
//
// The second is the dangerous one: no error, just the wrong variable. Every case was diffed against Node 23.
//
// The 30,000-iteration `continue` cases are not padding: the env is pushed per iteration, so a `continue` that jumped to the header without popping would grow the lexEnv chain one env per iteration and exhaust the arena.
//
// Ablate: drop the `envIdx` push/pop from the ForInStmt or ForOfStmt case in compiler.go.
func TestLoopHeadBindingsVisibleToDirectEval(t *testing.T) {
	for _, c := range []struct{ name, expr, want string }{
		{"for_of_let", `(function(){ for (let a of [1]) { return eval("a"); } })() + ""`, "1"},
		{"for_in_let", `(function(){ for (let k in {z:1}) { return eval("k"); } })()`, "z"},
		{"for_of_const", `(function(){ for (const a of [2]) { return eval("a"); } })() + ""`, "2"},
		{"for_of_destructured", `(function(){ for (let {p} of [{p:9}]) { return eval("p"); } })() + ""`, "9"},
		{"c_style_let", `(function(){ for (let a = 3; a < 4; a++) { return eval("a"); } })() + ""`, "3"},
		// It SHADOWS an outer binding of the same name — the silent-wrong-answer case.
		{"for_of_shadows_var", `(function(){ var a = "OUTER"; for (let a of ["INNER"]) { return eval("a"); } })()`, "INNER"},
		{"for_in_shadows_var", `(function(){ var k = "OUTER"; for (let k in {INNER:1}) { return eval("k"); } })()`, "INNER"},
		{"nested_shadow", `(function(){ var a="OUT"; for (let a of ["MID"]) { for (let a of ["IN"]) { return eval("a"); } } })()`, "IN"},
		{"nested_distinct", `(function(){ for (let a of [1]) { for (let b of [2]) { return eval("a") + "," + eval("b"); } } })()`, "1,2"},
		// Per-iteration env balance: 30k iterations through `continue` must not grow the lexEnv chain.
		{"for_of_continue_30k", `(function(){ var s=0; for (let a of new Array(30000).fill(1)) { s += eval("a"); continue; } return s; })() + ""`, "30000"},
		{"for_in_continue", `(function(){ var o={},n=0; for (var i=0;i<3000;i++) o["k"+i]=1; for (let k in o) { if (eval("k").length) n++; continue; } return n; })() + ""`, "3000"},
		// Leaving mid-iteration must restore the chain: the eval AFTER the loop still resolves outward.
		{"for_of_break_then_eval", `(function(){ var z="Z"; for (let a of [1,2,3]) { eval("a"); break; } return eval("z"); })()`, "Z"},
		{"for_in_break_then_eval", `(function(){ var z="Z"; for (let k in {a:1,b:2}) { eval("k"); break; } return eval("z"); })()`, "Z"},
		{"labeled_break_then_eval", `(function(){ var z="Z"; L: for (let a of [1,2]) { for (let b of [3,4]) { eval("a"); break L; } } return eval("z"); })()`, "Z"},
		// for-in's deleted-key jump leaves from BEFORE the push, so it must skip the pop.
		{"for_in_deleted_key", `(function(){ var o={a:1,b:2,c:3}, seen=[]; for (let k in o) { seen.push(eval("k")); delete o.b; } return seen.join(","); })()`, "a,c"},
		{"const_assign_throws", `(function(){ for (const a of [1]) { try { eval("a = 2"); return "no-throw"; } catch(e){ return e.name; } } })()`, "TypeError"},
		{"eval_declares_var", `(function(){ for (let a of [7]) { eval("var vv = a + 1"); return vv; } })() + ""`, "8"},
	} {
		if got := evalStr(t, c.expr); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestCatchParamVisibleToDirectEval: a `catch (e)` parameter lives in the CLAUSE scope, not in the catch body's block, so the body's openBlockEnv does not publish it to a direct eval. Same two faces as TestLoopHeadBindingsVisibleToDirectEval:
//
//	try { throw 8 } catch (e) { eval("e") }                 -> ReferenceError: e is not defined
//	var e = "OUTER"; try { throw 8 } catch (e) { eval("e") } -> silently "OUTER", the SHADOWED binding
//
// Every case was diffed against Node 23 and agrees exactly.
//
// Ablate: drop the openBlockEnv wrapper around fc.compileBlock(n.CatchBody) at either catch site in
// compiler.go — there are two, one in compileTryFinally and one in the plain try/catch path.
func TestCatchParamVisibleToDirectEval(t *testing.T) {
	for _, c := range []struct{ name, expr, want string }{
		{"basic", `(function(){ try { throw 8 } catch (e) { return eval("e"); } })() + ""`, "8"},
		{"destructured", `(function(){ try { throw {k:9} } catch ({k}) { return eval("k"); } })() + ""`, "9"},
		{"destructured_deep", `(function(){ try { throw {a:{b:3}} } catch ({a:{b}}) { return eval("b"); } })() + ""`, "3"},
		// The silent-wrong-answer cases: an outer binding of the same name must NOT win.
		{"shadows_var", `(function(){ var e = "OUTER"; try { throw 8 } catch (e) { return eval("e"); } })() + ""`, "8"},
		{"shadows_param", `(function(e){ try { throw 8 } catch (e) { return eval("e"); } })("P") + ""`, "8"},
		{"nested_catches", `(function(){ try { throw 1 } catch (a) { try { throw 2 } catch (b) { return eval("a") + "," + eval("b"); } } })()`, "1,2"},
		// A `with` outside the catch must not shadow the catch param.
		{"with_catch", `(function(){ with ({e:1}) { try { throw 8 } catch (e) { return eval("e"); } } })() + ""`, "8"},
		// The body's own block lexicals still work alongside the param.
		{"block_in_catch", `(function(){ try { throw 8 } catch (e) { { let z = 5; return eval("e") + "," + eval("z"); } } })()`, "8,5"},
		// The eval writes through to the real binding.
		{"eval_writes", `(function(){ try { throw 8 } catch (e) { eval("e = 99"); return e; } })() + ""`, "99"},
		// A binding-less `catch {}` publishes nothing and must not disturb the outer scope.
		{"catch_no_param", `(function(){ var q = 4; try { throw 1 } catch { return eval("q"); } })() + ""`, "4"},
		// Leaving the clause mid-way must restore the chain for a later eval.
		{"break_out_then_eval", `(function(){ var z="Z"; for (var i=0;i<2;i++){ try { throw 8 } catch (e) { eval("e"); break; } } return eval("z"); })()`, "Z"},
		// The other catch site: a try/catch that also has a finally.
		{"with_finally", `(function(){ try { throw 8 } catch (e) { return eval("e"); } finally { } })() + ""`, "8"},
	} {
		if got := evalStr(t, c.expr); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
