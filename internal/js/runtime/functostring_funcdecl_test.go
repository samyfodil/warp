package runtime

import "testing"

// TestFuncDeclSourceText: Function.prototype.toString (20.2.3.5) step 1 returns func.[[SourceText]],
// which every ECMAScript function has, a hoisted declaration included. compileHoistedFuncBody (script,
// function body, module) and emitBlockFuncs (block-lexical / Annex B B.3.2) both record it.
//
// Ablate: drop `c.nextSource = n.Source` from compileHoistedFuncBody.
func TestFuncDeclSourceText(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"plain", `function pf(a) { return a; } pf.toString()`, "function pf(a) { return a; }"},
		{"generator", `function* g(a) { yield a; } g.toString()`, "function* g(a) { yield a; }"},
		{"async", `async function af(a, b = 2) { return a + b; } af.toString()`,
			"async function af(a, b = 2) { return a + b; }"},
		{"async_generator", `async function* ag(x) { yield x; } ag.toString()`,
			"async function* ag(x) { yield x; }"},
		// [[SourceText]] is the SOURCE SLICE, so interior comments and irregular spacing survive
		// verbatim — a re-print from the AST would not reproduce this.
		{"comments_and_spacing_verbatim",
			`function  /*c*/ cf ( a , b )  { /* inner */ return a } cf.toString()`,
			"function  /*c*/ cf ( a , b )  { /* inner */ return a }"},
		{"nested_in_a_function",
			`function outer() { function inner(q) { return q * 2 } return inner.toString(); } outer()`,
			"function inner(q) { return q * 2 }"},
		// The emitBlockFuncs path: a sloppy Annex B B.3.2 declaration and a strict block-lexical one.
		{"sloppy_block", `var out; { function blk(z) { return z } out = blk.toString(); } out`,
			"function blk(z) { return z }"},
		{"strict_block",
			`"use strict"; var out; { function sblk(z) { return z } out = sblk.toString(); } out`,
			"function sblk(z) { return z }"},
		{"generator_in_block", `var out; { function* gb(z) { yield z } out = gb.toString(); } out`,
			"function* gb(z) { yield z }"},
		{"declared_by_eval", `eval("function ef(a){ return a }; ef.toString()")`,
			"function ef(a){ return a }"},
		{"round_trips_through_eval",
			`function add(a, b) { return a + b; }
			 var f2 = eval('(' + add.toString() + ')');
			 String(f2(2, 3)) + "|" + String(f2(2, 4))`, "5|6"},

		{"function_expression_unchanged", `var fe = function* (a) { yield a; }; String(fe)`,
			"function* (a) { yield a; }"},
		{"arrow_unchanged", `var ar = (x) => x + 1; String(ar)`, "(x) => x + 1"},
		{"object_method_unchanged", `var om = { *m(){} }; String(om.m)`, "*m(){}"},
		{"named_function_expression_unchanged", `var nfe = function named(a) { return a }; String(nfe)`,
			"function named(a) { return a }"},
		// The dynamic Function constructor builds its own spec-mandated source; it goes through the
		// function-EXPRESSION path and must keep the exact `anonymous` wrapper, newlines included.
		{"dynamic_function_unchanged",
			`var f = new Function("a", "b", "return a + b"); JSON.stringify(String(f)) + "|" + f(1, 2)`,
			"\"function anonymous(a,b\\n) {\\nreturn a + b\\n}\"|3"},
		// A source-LESS function still gets the NativeFunction fallback: a built-in and a bound
		// function have no [[SourceText]] at all. (The exact spelling is implementation-defined —
		// node and bun disagree on it — so only the `[native code]` marker is pinned.)
		{"builtin_and_bound_stay_native",
			`function pf(a) { return a; }
			 [String(Math.max), String(pf.bind(null))].map(function (s) { return s.indexOf("[native code]") >= 0 }).join("|")`,
			"true|true"},
		{"non_function_receiver_throws",
			`var out = []; try { Function.prototype.toString.call({}) } catch (e) { out.push(e.name) }
			 try { Function.prototype.toString.call(1) } catch (e) { out.push(e.name) } out.join("|")`,
			"TypeError|TypeError"},
		{"name_length_prototype_unchanged",
			`function pf(a, b) { return a } [pf.name, pf.length, typeof pf.prototype].join("|")`,
			"pf|2|object"},
	} {
		for _, tr := range []struct {
			name string
			opts []Option
		}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
			if got := evalStrTier(t, c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}
