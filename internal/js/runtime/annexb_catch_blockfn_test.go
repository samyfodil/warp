package runtime

import "testing"

// TestAnnexBCatchParamBlockFunction: a simple `catch (e)` parameter must not suppress the Annex B B.3.2
// function-scope var for a block-level function of the same name nested in the catch Block:
//
//	try { throw 1; } catch (e) { { function e() {} } }
//	typeof e            // "function"
//
// B.3.2.1/B.3.2.2 create the var only if replacing the declaration with `var e` would produce no Early Error;
// B.3.4 exempts a simple BindingIdentifier catch parameter from 14.15.1's VarDeclaredNames rule, so the hoist
// must happen. A destructuring parameter is outside the exemption (still an Early Error, no hoist), as are the
// formal-parameter rule, an enclosing `let` and strict mode; those are the negative rows.
func TestAnnexBCatchParamBlockFunction(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"script_scope", `try { throw 1; } catch (e) { { function e() {} } } typeof e;`, "function"},
		{"function_scope",
			`function t() { try { throw 1; } catch (e) { { function e() { return 3; } } } return typeof e + "|" + e(); } t();`,
			"function|3"},
		// The catch param is unchanged inside the clause; the function-scope var holds the closure after.
		{"ordering",
			`var r = ""; try { throw 7; } catch (e) { r += e; { function e() { return 5; } r += "|" + typeof e; } r += "|" + e; }` +
				` r += "|" + typeof e + "|" + (typeof e === "function" ? e() : "-"); r;`,
			"7|function|7|function|5"},
		{"nested_in_if",
			`var r = ""; try { throw 1; } catch (e) { if (true) { { function e() { return 4; } } } } r += typeof e; r;`,
			"function"},
		{"survives_later_catch",
			`var r = ""; try { throw 1; } catch (e) { { function e() { return 1; } } } r += typeof e;` +
				` try { throw 2; } catch (e) { r += "|" + e; } r;`,
			"function|2"},

		// negative rows
		// A destructuring catch parameter is outside B.3.4's exemption: Early Error, no var. Both rows must throw so the clause is actually entered.
		{"destructured_object",
			`var r = ""; try { throw {e: 1}; } catch ({e}) { { function e() {} } } r += typeof e; r;`,
			"undefined"},
		{"destructured_array",
			`var r = ""; try { throw [1]; } catch ([e]) { { function e() {} } } r += "|" + typeof e; r;`,
			"|undefined"},
		{"enclosing_let",
			`var r = ""; try { throw 1; } catch (e) { let f = 1; { function f() {} } r += "" + f; } r += "|" + typeof f; r;`,
			"1|undefined"},
		{"formal_parameter",
			`function t(e) { try { throw 1; } catch (e) { { function e() { return 3; } } } return typeof e; } t(9);`,
			"number"},
		{"strict_mode",
			`"use strict"; var r = ""; try { throw 1; } catch (e) { { function e() {} } } r += typeof e; r;`,
			"undefined"},
		{"unrelated_name", `try { throw 1; } catch (q) { { function e() {} } } typeof e;`, "function"},
		{"in_finally",
			`var r = ""; try { throw 1; } catch (e) { } finally { { function e() {} } } r += typeof e; r;`,
			"function"},
		// `var e` in the clause writes the parameter (same binding) and the function-scope var stays undefined.
		{"var_in_catch",
			`var r = ""; try { throw 1; } catch (e) { var e = 2; r += e; } r += "|" + typeof e; r;`,
			"2|undefined"},
		// catch_direct_decl: 14.15.1's LexicallyDeclaredNames rule, which B.3.4 does not relax, makes a function declared directly
		// in the catch Block under the parameter's name an Early Error. Wrapped in eval so the rejection is observable as a thrown value.
		{"catch_direct_decl",
			`var r = ""; try { eval("try { throw 1 } catch (e) { function e() {} }"); r = "no-throw" } ` +
				`catch (x) { r = x.constructor.name } r;`,
			"SyntaxError"},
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
