package runtime

import "testing"

// TestAnnexBIfClauseFunction: a FunctionDeclaration in an if/else clause is treated as if inside a Block
// (B.3.4):
//
//	if (x) function f(){}   ⇒   if (x) { function f(){} }
//
// so `f` is block-scoped and the B.3.3 function-scope var holds undefined until the declaration is reached.
// The wrap is in the parser (annexBIfClause), so hoisting, collectDecls, planAnnexB and compileBlock need no
// if-clause special case.
func TestAnnexBIfClauseFunction(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"reached_not_entry",
			`function t() { if (false) function f(){}; return typeof f; } t();`, "undefined"},
		{"reached_not_entry_at_script_scope",
			`if (false) function gfx(){}; typeof gfx;`, "undefined"},
		// Both arms declare `f`; only the arm that runs may assign it.
		{"else_arm_does_not_win",
			`if (1) function f(){ return 1 } else function f(){ return 2 } String(f());`, "1"},
		{"else_arm_wins_when_taken",
			`if (0) function f2(){ return 1 } else function f2(){ return 2 } String(f2());`, "2"},
		{"overwrites_an_earlier_var",
			`function t() { var f = 3; if (1) function f(){ return 1 }; return typeof f; } t();`, "function"},

		{"block_fn_then_if_fn",
			`function t() { { function f(){ return "first" } } if (1) function f(){ return "second" }; return f(); } t();`,
			"second"},
		{"eval_block_fn_then_if_fn",
			`var updated; (function(){ eval('{ function f(){ return "first" } } if (true) function f(){ return "second" }` +
				` else function _f(){} updated = f;'); }()); [typeof updated, updated()].join("|");`,
			"function|second"},
		{"eval_block_fn_then_if_fn_no_else",
			`var updated; (function(){ eval('{ function f(){ return "first" } } if (true) function f(){ return "second" }` +
				` updated = f;'); }()); [typeof updated, updated()].join("|");`,
			"function|second"},
		{"eval_block_fn_then_else_fn",
			`var updated; (function(){ eval('{ function f(){ return "first" } } if (false) ; else function f(){ return "second" }` +
				` updated = f;'); }()); [typeof updated, updated()].join("|");`,
			"function|second"},
		{"eval_visible_to_the_caller",
			`var r; (function(){ eval('{ function f(){ return 1 } } if (true) function f(){ return 2 }'); r = f(); }()); String(r);`,
			"2"},
		{"eval_timeline",
			`var r; (function(){ eval("var probe = typeof f; { function f(){ return 1 } }` +
				` if (true) function f(){ return 2 } r = probe + '|' + typeof f + '|' + f();"); }()); r;`,
			"undefined|function|2"},
		// When the eval also var-declares the name, step 7.a skips the create but 7.b still copies; dropping the name silences the copy.
		{"eval_copy_runs_for_an_existing_var",
			`var after; (function(){ eval('if (true) function f(){ return "fd" } after = f; var f = 123;'); }());` +
				` typeof after + "|" + after();`,
			"function|fd"},

		{"body_let_shadows_it",
			`function t() { let f = 5; if (1) function f(){}; return typeof f; } t();`, "number"},

		// negative rows
		{"plain_block_unchanged",
			`function t() { if (1) { function f(){ return 7 } } return typeof f + "|" + f(); } t();`, "function|7"},
		{"expression_clause_unchanged",
			`var r = 0; if (1) r = 4; else r = 5; String(r);`, "4"},
		// A labelled function declaration is not an if clause: B.3.2 leaves it var-scoped and hoisted.
		{"labelled_function_still_hoisted",
			`lbl: function lf(){ return 1 }; typeof lf;`, "function"},
		{"generator_clause_still_rejected",
			`try { eval("if (1) function* g(){}"); "no-throw" } catch (e) { e.constructor.name }`, "SyntaxError"},
		{"async_clause_still_rejected",
			`try { eval("if (1) async function g(){}"); "no-throw" } catch (e) { e.constructor.name }`, "SyntaxError"},
		{"class_clause_still_rejected",
			`try { eval("if (1) class C {}"); "no-throw" } catch (e) { e.constructor.name }`, "SyntaxError"},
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
