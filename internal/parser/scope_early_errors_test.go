package parser

import "testing"

// Early errors that compare declarations across a SCOPE BOUNDARY the parser's per-scope walk cannot
// see from inside one statement list: a catch Block versus its CatchParameter, and a loop body versus
// its for head. Plus the "`let` may not be a lexically bound name" clause, which needs no scope at all.
//
// Rules covered: 14.15.1 (catch Block vs CatchParameter; B.3.4 drops the var clause only for a simple
// parameter), 14.7.4.1/14.7.5.1 (for-head lexical names vs body var names, including destructuring `var`
// heads and `with` bodies), and 14.3.1.1 (`let` may not be a lexically bound name).
func TestCatchAndForHeadEarlyErrors(t *testing.T) {
	bad := []struct{ name, src string }{
		// 14.15.1: a lexical declaration in the catch Block may not redeclare the CatchParameter.
		// Annex B B.3.4 removes only the VarDeclaredNames clause and explicitly retains this one, so
		// it fires in sloppy code.
		{"catch-let", `try { throw 1; } catch (e) { let e = 2; }`},
		{"catch-const", `try { throw 1; } catch (e) { const e = 2; }`},
		{"catch-class", `try { throw 1; } catch (e) { class e {} }`},
		{"catch-function", `try { throw 1; } catch (e) { function e(){} }`}, // lexical in a Block
		{"catch-let-pattern", `try { throw 1; } catch (e) { let [e] = [1]; }`},
		{"catch-pattern-let", `try { throw [1]; } catch ([e]) { let e = 2; }`},

		// B.3.4 lifts the VarDeclaredNames clause only for `CatchParameter : BindingIdentifier`, so a
		// destructuring parameter still collides with a `var` anywhere in the Block.
		{"catch-array-var", `try { throw [1]; } catch ([e]) { var e; }`},
		{"catch-object-var", `try { throw {e:1}; } catch ({e}) { var e; }`},
		{"catch-array-var-nested", `try { throw [1]; } catch ([e]) { { var e; } }`},
		{"catch-array-var-forof", `try { throw [1]; } catch ([e]) { for (var e of []) ; }`},
		{"catch-array-var-forof-pat", `try { throw [1]; } catch ([e]) { for (var [e] of [[1]]) ; }`},
		{"catch-array-second-name", `try { throw [1]; } catch ([e, f]) { var f; }`},

		// 14.7.4.1 / 14.7.5.1: the for head's lexical names may not be var-redeclared by the body.
		{"forof-var", `for (let x of []) { var x; }`},
		{"forin-var", `for (let x in {}) { var x; }`},
		{"for-var", `for (let x = 0; x < 1; x++) { var x; }`},
		{"forof-const-var", `for (const x of []) { var x; }`},
		{"forof-pattern-var", `for (let [x] of []) { var x; }`},
		{"forof-var-nested-block", `for (let x of []) { { var x; } }`},
		{"forof-var-bare-body", `for (let x of []) var x;`},
		{"forof-var-with", `for (let x of []) { with({}) { var x; } }`},
		{"forof-var-switch", `for (let x of []) { switch(1){ case 1: var x; } }`},
		{"forof-var-try", `for (let x of []) { try {} catch (q) { var x; } }`},
		{"forof-var-if", `for (let x of []) { if (false) var x; }`},
		{"forof-var-label", `for (let x of []) { lbl: var x; }`},
		{"forof-var-forof", `for (let x of []) { for (var x of []) ; }`},
		{"for-second-binding", `for (let x = 0, y = 0; x < 1; x++) { var y; }`},
		{"forof-in-function", `function f(){ for (let x of []) { var x; } }`},
		{"forin-in-method", `class C { m() { for (const x in {}) { var x; } } }`},
		{"for-head-dup", `for (let x, x;;) ;`}, // 14.3.1.1 duplicate BoundNames

		// The var-collection leaks the two rules above share, seen through the plain-block rule.
		{"block-with-var", `{ let x; with({}) { var x; } }`},
		{"block-forof-pattern-var", `{ let x; for (var [x] of [[1]]) ; }`},
		{"block-forin-pattern-var", `{ let x; for (var {x} in {}) ; }`},

		// 14.3.1.1: `let` may never be the bound name of a let/const declaration, in any mode.
		{"let-let", `let let = 1;`},
		{"const-let", `const let = 1;`},
		{"let-let-pattern", `let [let] = [];`},
		{"let-let-object-pattern", `let {let} = {let:1};`},
		{"let-let-second-binding", `let x, let;`},
		{"let-let-block", `{ let let = 1; }`},
		{"let-let-forof", `for (let let of []) ;`},
		{"let-let-forin", `for (const let in {}) ;`},
		{"let-let-for", `for (let let = 0;;) break;`},
		{"let-let-arrow", `var f = () => { let let = 1; };`}, // reached only via the strictCheck walk
		{"let-let-funclit", `var f = function(){ const let = 1; };`},
	}
	for _, c := range bad {
		if _, err := Parse("t.js", c.src); err == nil {
			t.Errorf("%s: accepted %q, want SyntaxError", c.name, c.src)
		}
	}

	// NEGATIVE rows: each is legal in node and bun, and each is one edit away from a `bad` row above.
	// They pin the boundaries of the new checks — a rule written one notch too wide breaks these.
	good := []struct{ name, src string }{
		{"catch-var-simple", `try { throw 1; } catch (e) { var e = 5; }`},        // B.3.4's whole point
		{"catch-var-simple-nested", `try { throw 1; } catch (e) { { var e; } }`}, // …at any depth
		{"catch-var-simple-forof", `try { throw 1; } catch (e) { for (var e of []) ; }`},
		{"catch-inner-block-let", `try { throw 1; } catch (e) { { let e = 2; } }`}, // a NESTED block is its own scope
		{"catch-other-let", `try { throw 1; } catch (e) { let f = 2; }`},
		{"catch-pattern-other-var", `try { throw [1]; } catch ([e]) { var f; }`},
		{"catch-annexb-if-function", `try { throw 1; } catch (e) { if (false) function e(){} }`}, // B.3.3, not a Block decl
		{"catch-nested-function-var", `try { throw 1; } catch (e) { function f(){ var e; } }`},   // function boundary
		{"catch-let-binding", `try { throw 1; } catch (let) {}`},                                 // CatchParameter is not lexical

		{"forof-body-let", `for (let x of []) { let x; }`}, // only VAR names collide
		{"forof-body-class", `for (let x of []) { class x {} }`},
		{"forof-body-function", `for (let x of []) { function x(){} }`}, // lexical in the Block, not var
		{"forof-var-head", `for (var x of []) { var x; }`},
		{"forof-other-var", `for (let x of []) { var y; }`},
		{"for-two-bindings", `for (let x = 0, y = 0;;) { break }`},
		{"forof-nested-function-var", `for (let x of []) { (function(){ var x; }); }`}, // function boundary
		{"forof-with-other-var", `for (let x of []) { with({}) { var y; } }`},
		{"block-with-other-var", `{ let x; with({}) { var y; } }`},

		{"var-let", `var let = 1;`},          // only LEXICAL declarations bar the name
		{"function-let", `function let(){}`}, // …
		{"let-ident", `let ident = 1;`},      // a name merely starting with "let"
		{"let-lets", `let lets = 1;`},
	}
	for _, c := range good {
		if _, err := Parse("t.js", c.src); err != nil {
			t.Errorf("%s: rejected valid %q: %v", c.name, c.src, err)
		}
	}
}

// The same rules must fire for eval'd source and for module source, which take their own paths into
// checkScope / strictCheck (ParseEval, ParseModule) rather than Parse's.
func TestCatchAndForHeadEarlyErrorsInEvalAndModule(t *testing.T) {
	srcs := []string{
		`try { throw 1 } catch (e) { let e; }`,
		`try { throw [1] } catch ([e]) { var e; }`,
		`for (let x of []) { var x; }`,
		`let let = 1;`,
	}
	for _, s := range srcs {
		if _, err := ParseEval("t.js", s, false); err == nil {
			t.Errorf("ParseEval accepted %q, want SyntaxError", s)
		}
		if _, err := ParseModule("t.js", s); err == nil {
			t.Errorf("ParseModule accepted %q, want SyntaxError", s)
		}
	}
	for _, s := range []string{`try { throw 1 } catch (e) { var e; }`, `for (let x of []) { let x; }`} {
		if _, err := ParseEval("t.js", s, false); err != nil {
			t.Errorf("ParseEval rejected valid %q: %v", s, err)
		}
	}
}
