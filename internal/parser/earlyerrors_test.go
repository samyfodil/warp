package parser

import (
	"errors"
	"testing"
)

func TestUsingAndDynamicImportEarlyErrors(t *testing.T) {
	bad := []string{
		`async function f(){ await using x = null, [] = null; }`, // destructuring using binding
		`async function f(){ await using x = null, {} = null; }`,
		`async function f(){ await using x = null, y; }`, // using binding without initializer
		`function f(){ using x = null, y; }`,
		`using [] = null;`,
		`let f = () => import('./x', {}, '');`, // dynamic import with > 2 arguments
		`import('a', 'b', 'c');`,
		`new import('');`, // `new import(...)` is not a valid new-expression
		`let g = () => new import('');`,
	}
	for _, s := range bad {
		_, err := Parse("t.js", s)
		if err == nil {
			t.Errorf("accepted invalid: %q", s)
		} else if errors.Is(err, ErrUnsupported) {
			t.Errorf("got ErrUnsupported, want SyntaxError: %q", s)
		}
	}
	// A declaration may not occupy a single-statement body position.
	badBody := []string{
		`if (true) async function f() {}`,
		`if (true) function* g() {}`,
		`if (x) a; else async function f(){}`,
		`while (0) class C {}`,
		`with ({}) async function f() {}`,
		`for (;;) let x = 1;`,
		`for (x of y) const z = 1;`,
		`lbl: class C {}`,
		`lbl: async function f(){}`,
		`do let x=1; while(0)`,
	}
	for _, s := range badBody {
		if _, err := Parse("t.js", s); err == nil {
			t.Errorf("accepted declaration as body: %q", s)
		}
	}
	for _, s := range []string{`if (true) function f() {}`, `lbl: function f(){}`, `while (0) { let x = 1; }`, `for (;;) var v;`} {
		if _, err := Parse("t.js", s); err != nil {
			t.Errorf("rejected valid body: %q -> %v", s, err)
		}
	}

	// `using`/`await using` may not be a single-statement body either.
	for _, s := range []string{
		`async function f(){ if (true) await using x = null; }`,
		`async function f(){ do await using x = 1; while (false) }`,
		`function f(){ for (;false;) using x = null; }`,
	} {
		if _, err := Parse("t.js", s); err == nil {
			t.Errorf("accepted using as body: %q", s)
		}
	}

	// Duplicate named capture groups in a regular expression are a SyntaxError.
	for _, s := range []string{`/(?<a>a)(?<a>a)/`, `/(?<a>a)(?<b>b)(?<a>a)/u`} {
		if _, err := Parse("t.js", s); err == nil {
			t.Errorf("accepted duplicate named group: %q", s)
		}
	}
	for _, s := range []string{`/(?<a>a)(?<b>b)/`, `/(?<=ab)c/`, `/[(?<a>]/`} {
		if _, err := Parse("t.js", s); err != nil {
			t.Errorf("rejected valid regexp: %q -> %v", s, err)
		}
	}

	good := []string{
		`function f(){ using x = null, y = null; }`,
		`var p = import('a');`,
		`var p = import('a', {});`,  // specifier + options
		`var p = import('a',);`,     // trailing comma
		`var p = import('a', {},);`, // options + trailing comma
	}
	for _, s := range good {
		if _, err := Parse("t.js", s); err != nil {
			t.Errorf("rejected valid: %q -> %v", s, err)
		}
	}
}

// Strict-mode `with`/`delete` restrictions and parameter/body lexical conflicts (any mode).
func TestStrictWithDeleteAndParamBody(t *testing.T) {
	bad := []string{
		`"use strict"; with({}){}`,      // with in strict
		`"use strict"; var x; delete x`, // delete of an unqualified identifier in strict
		`function f(a){ let a; }`,       // parameter also let in body
		`async function f(bar){ const bar=1; }`,
		`(bar)=>{ let bar; }`,           // arrow
		`var o={ m(x){ let x; } }`,      // object method
		`class C{ m(p){ const p=1; } }`, // class method
		`class C{ constructor(p){ let p; } }`,
	}
	good := []string{
		`with({}){}`,                            // with is fine in sloppy mode
		`var x; delete x`,                       // delete unqualified is fine in sloppy mode
		`"use strict"; var o={x:1}; delete o.x`, // delete of a member is always fine
		`function f(a){ var a; }`,               // var shadowing a param is fine
		`function f(a){ { let a; } }`,           // a nested-block let is a different scope
	}
	for _, s := range bad {
		if _, err := Parse("t.js", s); err == nil {
			t.Errorf("accepted invalid: %q", s)
		}
	}
	for _, s := range good {
		if _, err := Parse("t.js", s); err != nil {
			t.Errorf("rejected valid: %q -> %v", s, err)
		}
	}
}

// A second `__proto__: value` in an object literal is an early error (B.3.1); a method, a shorthand
// or a computed key named __proto__ does not count, and a literal reinterpreted as an assignment
// pattern may repeat it.
func TestDuplicateProtoEarlyError(t *testing.T) {
	for _, s := range []string{
		`({ __proto__: null, __proto__: 1 });`,
		`({ __proto__: null, other: 1, '__proto__': 1 });`,
		`({ "__proto__": null, '__proto__': 1 });`,
		`[{ __proto__: 1, __proto__: 2 }.x] = [1];`,
	} {
		if _, err := Parse("t.js", s); err == nil {
			t.Errorf("accepted duplicate __proto__: %q", s)
		}
	}
	for _, s := range []string{
		`({ __proto__: null, ['__proto__']: 1 });`,
		`({ __proto__: null, __proto__() {} });`,
		`({ __proto__: null, get __proto__() {} });`,
		`var __proto__; ({ __proto__: null, __proto__ });`,
		`var a, b; ({ __proto__: a, __proto__: b } = {});`,
		`var a, b; [{ __proto__: a, __proto__: b }] = [{}];`,
		`for ({ __proto__: a, __proto__: b } of [{}]);`,
	} {
		if _, err := Parse("t.js", s); err != nil {
			t.Errorf("rejected %q: %v", s, err)
		}
	}
}
