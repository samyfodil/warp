package parser

import (
	"strings"
	"testing"
)

// TestStrictReservedWordAsReference pins 13.1.1's early error on a future-reserved word used as an
// IdentifierReference or a LabelIdentifier — not as a binding — inside strict mode code:
//
//	Identifier : IdentifierName but not ReservedWord
//	  It is a Syntax Error if this phrase is contained in strict mode code and the StringValue of
//	  IdentifierName is "implements", "interface", "let", "package", "private", "protected",
//	  "public", "static", or "yield".
//
// strictBadRef is deliberately not strictBadBinding: `eval` and `arguments` are forbidden only as
// bindings and assignment targets and must stay readable in strict code.
//
// The class rows dominate because of 11.2.2: "All parts of a ClassDeclaration or a ClassExpression
// are strict mode code." This is distinct from the [Yield]/[Await] reparameterization pinned by
// TestClassFieldInitializerDropsYieldAwait.
//
// Node accepts `class A { x = 010; }` and `class A { x = "\101"; }` while bun rejects them; warp
// rejects both (12.9.3.1 / 12.9.4.1), so they are absent from the table.
func TestStrictReservedWordAsReference(t *testing.T) {
	// want is a substring the SyntaxError must contain; "" means the source must parse.
	for _, tc := range []struct {
		name string
		src  string
		want string
	}{
		// ── the cluster: a class body is strict, so a reserved word READ in one is an early error ──
		{"field-init-yield", `class A { x = yield; }`, `"yield" cannot be used as an identifier`},
		{"field-init-yield-star", `function* g(){ class A { x = yield* [1]; } }`, `"yield" cannot be used as an identifier`},
		{"field-init-fn-yield", `function* g(){ class A { x = function(){ return yield; }; } }`, `"yield" cannot be used as an identifier`},
		{"field-init-static", `class A { x = static; }`, `"static" cannot be used as an identifier`},
		{"field-init-implements", `class A { x = implements; }`, `"implements" cannot be used as an identifier`},
		{"field-init-cond-yield", `class A { x = 1 ? yield : 2; }`, `"yield" cannot be used as an identifier`},
		{"field-init-optchain", `class A { x = ({})?.[static]; }`, `"static" cannot be used as an identifier`},
		{"field-init-tagged-template", "function t(){ return 1 }\nclass A { x = t`abc${static}`; }", `"static" cannot be used as an identifier`},
		{"method-body-static", `class A { m() { return static; } }`, `"static" cannot be used as an identifier`},
		{"ctor-body-private", `class A { constructor(){ this.q = private; } }`, `"private" cannot be used as an identifier`},
		{"static-block-interface", `class A { static { var y = interface; } }`, `"interface" cannot be used as an identifier`},
		{"static-block-yield", `class A { static { var z = yield; } }`, `"yield" cannot be used as an identifier`},
		{"nested-class-in-method", `class A { m(){ class B { y = yield; } return 1 } }`, `"yield" cannot be used as an identifier`},
		// Parts of a class that must be walked as strict.
		{"computed-element-name", `var static = "k"; class A { [static] = 1; }`, `"static" cannot be used as an identifier`},
		{"heritage", `var static = 1; class A extends static { }`, `"static" cannot be used as an identifier`},
		{"method-param-default", `class A { m(a = static){ return a } }`, `"static" cannot be used as an identifier`},
		// The class's own BindingIdentifier is part of the class, so it is strict even in sloppy code —
		// and unlike a REFERENCE this one does include eval/arguments (13.1.1's BindingIdentifier clause).
		{"class-decl-name-static", `class static { }`, `"static" cannot be used as a binding`},
		{"class-expr-name-static", `var C = class static { };`, `"static" cannot be used as a binding`},
		{"class-decl-name-eval", `class eval { }`, `"eval" cannot be used as a binding`},
		{"class-decl-name-arguments", `class arguments { }`, `"arguments" cannot be used as a binding`},

		// ── the same rule outside a class, wherever the scope is strict ──
		{"use-strict-fn-package", `"use strict";` + "\n" + `function f(){ return package; }`, `"package" cannot be used as an identifier`},
		{"use-strict-paren-let", `"use strict";` + "\n" + `(let);`, `"let" cannot be used as an identifier`},
		{"use-strict-typeof-yield", `"use strict";` + "\n" + `typeof yield;`, `"yield" cannot be used as an identifier`},

		// ── LabelIdentifier is an Identifier too ──
		{"label-in-method", `class A { m(){ static: { } return 1 } }`, `"static" cannot be used as a label`},
		{"break-label-in-method", `class A { m(){ yield: { break yield; } return 1 } }`, `"yield" cannot be used as a label`},
		{"use-strict-label", `"use strict";` + "\n" + `static: { }`, `"static" cannot be used as a label`},
		{"use-strict-break-label", `"use strict";` + "\n" + `yield: { break yield; }`, `"yield" cannot be used as a label`},

		// ── NEGATIVE ROWS ── the net is wide; these are where it must not reach. ─────────────────
		// Sloppy code: all nine names are ordinary identifiers there.
		{"neg-sloppy-static-ref", `var static = 1; static;`, ""},
		{"neg-sloppy-yield-ref", `var yield = 5; yield + 1;`, ""},
		{"neg-sloppy-let-ref", `var let = 4; let + 1;`, ""},
		{"neg-sloppy-all-nine", `var static = 1, implements = 2, interface = 3, package = 4;
var private = 5, protected = 6, public = 7;
static + implements + interface + package + private + protected + public;`, ""},
		{"neg-sloppy-label", `static: { }`, ""},
		{"neg-sloppy-fn-decl-name", `function static(){ return 8 }`, ""},
		{"neg-sloppy-fn-expr-name", `var f = function static(){ return 3 };`, ""},
		{"neg-sloppy-param-default", `var static = 2; function f(a = static){ return a }`, ""},
		{"neg-sloppy-shorthand", `var static = 3; var o = { static };`, ""},

		// A property/method/field NAME is an IdentifierName, never a reference.
		{"neg-static-modifier", `class A { static x = 1; }`, ""},
		{"neg-method-named-static", `class A { static(){ return 1 } }`, ""},
		{"neg-method-named-yield", `class A { yield(){ return 2 } }`, ""},
		{"neg-getter-named-static", `class A { get static(){ return 7 } }`, ""},
		{"neg-setter-named-yield", `class A { set yield(v){ this._v = v } }`, ""},
		{"neg-static-method-named-static", `class A { static static(){ return 4 } }`, ""},
		{"neg-fields-named-reserved", `class A { yield = 1; static = 2; let = 3; }`, ""},
		{"neg-field-named-static-bare", `class A { static; }`, ""},
		{"neg-static-field-named-static", `class A { static static; }`, ""},
		{"neg-private-named-static", `class A { #static = 3; m(){ return this.#static } }`, ""},
		{"neg-member-key", `class A { m(){ return this.static } }`, ""},
		{"neg-strict-object-keys", `"use strict";` + "\n" + `var o = {static: 1, yield: 2, let: 3}; o.static + o.yield + o.let;`, ""},
		{"neg-object-methods", `var o = { static(){ return 1 }, yield(){ return 2 } };`, ""},
		{"neg-object-literal-in-method", `class A { m(){ return { static: 1, yield: 2 }.static } }`, ""},

		// eval / arguments are forbidden as BINDINGS, not as references — strictBadRef must exclude them.
		{"neg-strict-eval-and-arguments-ref", `"use strict";` + "\n" + `function f(){ return eval("1+1") + arguments.length; }`, ""},
		{"neg-strict-arrow-default-eval", `"use strict";` + "\n" + `var f = (a = eval) => typeof a;`, ""},
		{"neg-class-method-arguments", `class A { m(){ return arguments.length } }`, ""},

		// `let` and `static` in their KEYWORD roles inside strict class code.
		{"neg-let-const-in-method", `class A { m(){ let x = 1; const y = 2; return x + y } }`, ""},
		{"neg-for-let-in-method", `class A { m(){ for (let i = 0; i < 3; i++); return 1 } }`, ""},
		{"neg-forof-const-in-method", `class A { m(){ for (const v of [1,2]); return 1 } }`, ""},
		{"neg-static-block", `class A { static v = 0; static { A.v = 11; } }`, ""},

		// `yield`/`await` in their OPERATOR roles, which the class body's strictness does not touch;
		// these overlap TestClassFieldInitializerDropsYieldAwait's negative rows on purpose.
		{"neg-computed-key-keeps-yield", `function* g(){ class A { [yield 1] = 5; } }`, ""},
		{"neg-heritage-keeps-yield", `function* g(){ class A extends (yield 1) { } }`, ""},
		{"neg-arrow-in-generator-sloppy", `function* g(){ return () => yield; }`, ""},
		{"neg-await-ident-in-script-field", `async function f(){ class A { x = await; } return A; }`, ""},
		{"neg-generator-method", `class A { *m(){ yield 1; yield 2 } }`, ""},
		{"neg-async-method", `class A { async m(){ return await 1 } }`, ""},

		// Ordinary labels, params and nested classes must survive the widened walk.
		{"neg-plain-label-in-method", `class A { m(){ q: { break q; } return 1 } }`, ""},
		{"neg-strict-plain-label", `"use strict";` + "\n" + `outer: for (var i = 0; i < 2; i++) { continue outer; }`, ""},
		{"neg-rest-param", `class A { m(...r){ return r.length } }`, ""},
		{"neg-param-defaults", `class A { m(a = 1, b = a + 1){ return a + b } }`, ""},
		{"neg-class-name-lookalikes", `class letx { } var C = class staticx { };`, ""},
		{"neg-class-in-field-init", `class A { x = class B { y = 1 }; }`, ""},
		{"neg-field-regexp", `class A { x = /ab/.source; }`, ""},
		{"neg-field-template", `var q = 3; class A { x = ` + "`v${q}`" + `; }`, ""},

		// A DecoratorList precedes `class` and is evaluated in the ENCLOSING scope, so it is NOT strict:
		// test262's decorator/syntax/valid/decorator-call-expr-identifier-reference-yield.js is exactly
		// this source with flags [noStrict].
		{"neg-decorator-yield-sloppy", `function decorator() { return () => {}; }
var yield = decorator;
@yield() class C {}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse("t.js", tc.src)
			switch {
			case tc.want == "" && err != nil:
				t.Fatalf("rejected valid source: %v", err)
			case tc.want != "" && err == nil:
				t.Fatalf("accepted source that must be a SyntaxError")
			case tc.want != "" && !strings.Contains(err.Error(), tc.want):
				t.Fatalf("wrong error: got %v, want it to contain %q", err, tc.want)
			}
		})
	}
}
