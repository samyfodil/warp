package parser

import "testing"

// A member expression is not a legal BINDING target anywhere the grammar reaches
// parsePattern(bindingPattern); rejection must come from the statement grammar.
func TestZZBindingMemberRejectedEndToEnd(t *testing.T) {
	mustFail := []string{
		`var a.b = 1;`,
		`let a.b = 1;`,
		`const a.b = 1;`,
		`var a.b;`,
		`var [a.b] = x;`,
		`var {p: a.b} = x;`,
		`var {a.b} = x;`,
		`var [...a.b] = x;`,
		`var {...a.b} = x;`,
		`function f(a.b) {}`,
		`function f([a.b]) {}`,
		`function f({p: a.b}) {}`,
		`try {} catch (a.b) {}`,
		`try {} catch ([a.b]) {}`,
		`for (var a.b of x) {}`,
		`for (var a.b in x) {}`,
		`for (let a.b of x) {}`,
		`for (const a.b of x) {}`,
		`(a.b) => 1;`,
		`class C { m(a.b) {} }`,
		`var a[0] = 1;`,
		`let [a[0]] = x;`,
		`function* g(a.b) {}`,
		`async function h(a.b) {}`,
		`var a.b = 1, c = 2;`,
		`var c = 2, a.b = 1;`,
	}
	for _, src := range mustFail {
		if _, err := Parse("probe.js", src); err == nil {
			t.Errorf("expected SyntaxError, got none for: %s", src)
		}
	}

	// Controls: the same member shapes ARE legal as ASSIGNMENT targets, and plain bindings parse.
	mustPass := []string{
		`var a = 1;`,
		`a.b = 1;`,
		`a[0] = 1;`,
		`[a.b] = x;`,
		`[a.b, c] = x;`,
		`({p: a.b} = x);`,
		`({...a.b} = x);`,
		`[...a.b] = x;`,
		`for (a.b of x) {}`,
		`for (a.b in x) {}`,
		`for ([a.b] of x) {}`,
		`for ({p: a.b} of x) {}`,
		`var [a, b] = x;`,
		`var {p: q} = x;`,
		`function f(a, [b], {c}) {}`,
		`try {} catch ({a}) {}`,
	}
	for _, src := range mustPass {
		if _, err := Parse("probe.js", src); err != nil {
			t.Errorf("expected clean parse, got %v for: %s", err, src)
		}
	}
}
