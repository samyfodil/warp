package parser

// ECMA-262 13.1.1 Identifiers, Static Semantics: Early Errors —
//
//	Identifier : IdentifierName but not ReservedWord
//	  It is a Syntax Error if the goal symbol of the syntactic grammar is Module and the StringValue
//	  of IdentifierName is "await".
//
// The reservation is on the goal, not the [Await] parameter, so in module code `await` is reserved
// everywhere, including inside a nested non-async function. _parser.isBindingId's AWAIT arm asks
// awaitIsIdentifier() (`!scope.allowAwait && !isModule`). Property keys, private names and
// ModuleExportNames are IdentifierName, so `{await: 1}`, `o.await`, `class C { #await }` and
// `export {v as await}` stay legal; the negative rows pin each.

import (
	"strings"
	"testing"
)

func TestModuleGoalReservesAwait(t *testing.T) {
	cases := []struct {
		name    string
		src     string
		wantErr bool // true = 13.1.1 makes this a SyntaxError under the Module goal
	}{
		// ── `await` one function deep, where [~Await] would re-admit it ──
		{"nested-var", `function f() { function g() { var await = 3; return await; } return g(); }`, true},
		{"param", `function f(await) { return await; }`, true},
		{"object-method-param", `const o = { m(await) { return await; } };`, true},
		{"class-method-param", `class C { m(await) { return await; } }`, true},
		{"catch-param", `function f() { try { throw 1; } catch (await) { return await; } }`, true},
		{"arrow-param", `function g() { const h = (await) => await; return h(2); }`, true},
		{"for-of-binding", `function f() { for (var await of [1,2]) {} }`, true},
		{"for-in-binding", `function f() { for (var await in {a:1}) {} }`, true},
		{"array-pattern", `function f() { let [await] = [1]; return await; }`, true},
		{"object-pattern", `function f() { const { await } = { await: 1 }; return await; }`, true},
		{"label", `function f() { await: for(;;) break await; }`, true},
		{"let", `function f() { let await = 1; }`, true},
		{"const", `function f() { const await = 1; }`, true},
		{"class-name", `function f() { class await {} }`, true},
		{"function-expr-name", `function f() { const g = function await(){}; }`, true},
		{"rest-param", `function f(...await) {}`, true},
		{"identifier-reference", `function f() { return await; }`, true},
		{"assignment-target", `function f() { await = 1; }`, true},
		{"generator-body", `function* g() { var await = 1; return await; }`, true},
		{"param-default", `function f(await = 1){}`, true},
		{"nested-function-decl", `function f(){ function await(){} }`, true},
		{"nested-class-expr-name", `function f(){ const c = class await {}; }`, true},
		{"static-block-var", `class C { static { var await = 1; } }`, true},
		{"getter-body", `function f(){ const o = { get x(){ const await = 1; return await; } }; }`, true},
		// A destructuring ASSIGNMENT target is not a BindingIdentifier, so it reaches the reservation by a
		// different route — the expression parser refuses to build the Identifier in the first place.
		{"assign-pattern-array", `function f(){ [await] = [1]; }`, true},
		{"assign-pattern-shorthand", `function f(){ ({ await } = {}); }`, true},
		{"assign-pattern-prop", `function f(){ let x; ({a: await} = {a:1}); }`, true},
		{"for-of-assign-target", `function f(){ for (await of [1]) {} }`, true},
		// ── module top level and static blocks (allowAwait is already true) ──
		{"top-level-var", `var await = 1;`, true},
		{"top-level-function-name", `function await(){}`, true},
		{"import-binding", `import { a as await } from "m.js";`, true},

		// ── NEGATIVE rows: `await` in an IdentifierName position stays legal in module code ──
		{"property-key", `const o = { await: 1 }; o.await;`, false},
		{"member-access", `const o = {}; o.await = 2;`, false},
		{"class-method-name", `class C { await() { return 3; } }`, false},
		{"class-getter-name", `class C { get await() { return 4; } }`, false},
		{"export-name", `let v = 5; export { v as await };`, false},
		{"import-export-name", `import { await as w } from "m.js";`, false},
		{"export-star-as", `export * as await from "m.js";`, false},
		{"class-setter-name", `class C { get await(){ return 1; } set await(v){} }`, false},
		{"class-static-method-name", `class C { static await(){} }`, false},
		{"class-field-name", `class C { await = 1; }`, false},
		{"async-method-name", `const o = { async await(){} };`, false},
		{"private-name", `class C { #await = 1; m(){ return this.#await; } }`, false},
		{"optional-member", `const o = {}; o?.await;`, false},
		{"computed-key-string", `const o = { ["await"]: 1 };`, false},
		{"key-in-assign-pattern", `let x; ({ await: x } = { await: 1 });`, false},
		// ── NEGATIVE rows: the async surface `await` is actually for ──
		{"top-level-await", `const v = await Promise.resolve(7);`, false},
		{"async-function", `async function f(){ return await Promise.resolve(8); }`, false},
		{"for-await", `async function f(){ for await (const x of [1]) {} }`, false},
		{"async-arrow", `const f = async () => await Promise.resolve(9);`, false},
		{"nested-async-expr", `function g(){ return (async function(){ return await 1; }); }`, false},
	}
	for _, c := range cases {
		_, err := ParseModule("m.js", c.src)
		switch {
		case c.wantErr && err == nil:
			t.Errorf("%s: ParseModule(%q): want SyntaxError, parsed clean", c.name, c.src)
		case !c.wantErr && err != nil:
			t.Errorf("%s: ParseModule(%q): want clean parse, got %v", c.name, c.src, err)
		}
	}
}

func TestScriptGoalStillAdmitsAwaitAsIdentifier(t *testing.T) {
	// The counterpart: under the SCRIPT goal `await` is an ordinary identifier wherever no async context is
	// open, and eval code parses as a Script (19.2.1.1 step 6) even when a module called it.
	scripts := []struct{ name, src string }{
		{"var", `var await = 3; await;`},
		{"param", `function f(await) { return await; }`},
		{"catch-param", `try { throw 1 } catch (await) { await }`},
		{"arrow-param", `((await) => await)(2);`},
		{"label", `await: for (;;) { break await; }`},
		{"for-of-binding", `for (var await of [1]) {}`},
		{"function-name", `function await(){}`},
		{"still-async-inside", `async function f(){ return await 1; }`},
	}
	for _, c := range scripts {
		if _, err := Parse("s.js", c.src); err != nil {
			t.Errorf("script %s: Parse(%q): %v", c.name, c.src, err)
		}
		if _, err := ParseEval("<eval>", c.src, false); err != nil {
			t.Errorf("sloppy eval %s: ParseEval(%q): %v", c.name, c.src, err)
		}
	}
	// A STRICT eval reserves `yield` but not `await`, which separates strict from the module goal.
	if _, err := ParseEval("<eval>", `var await = 1;`, true); err != nil {
		t.Errorf("strict eval: `var await = 1` must parse: %v", err)
	}
	if _, err := ParseEval("<eval>", `var yield = 1;`, true); err == nil || !strings.Contains(err.Error(), "Unexpected strict mode reserved word") {
		t.Errorf("strict eval: `var yield = 1` must be a SyntaxError, got %v", err)
	}
}
