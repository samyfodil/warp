package parser

import "testing"

// TestClassFieldInitializerDropsYieldAwait pins 15.7's
//
//	FieldDefinition[Yield, Await] : ClassElementName[?Yield, ?Await] Initializer[+In, ~Yield, ~Await]
//
// A field initializer is its own function boundary (the body of a synthetic non-async, non-generator
// method), so [Yield] and [Await] are dropped unconditionally and `await`/`yield` inside it can never
// be the operator form. Parsing `await 1` there would compile a suspend point into a frame with no
// resume path. The initializer is an AssignmentExpression (a comma does not continue it), and an
// expression-bodied arrow's [Yield] reset is unconditional.
//
// Ablate: restore `initializer = self.parseExpression()` in statement.go's parseClass, or re-guard
// parseArrowFunctionBody's reset — the matching rows below fail.
func TestClassFieldInitializerDropsYieldAwait(t *testing.T) {
	// Rejected: an operator form that only the enclosing context could have licensed.
	for _, src := range []string{
		`async function f(){ class A { x = await 1; } return A; }`,
		`async function f(){ class A { static x = await 1; } return A; }`,
		`async function f(){ class A { #x = await 1; } return A; }`,
		`async function f(){ class A { x = (await 1) + 2; } return A; }`,
		`async function* f(){ class A { x = await 1; } return A; }`,
		`function* g(){ class A { x = yield 1; } return A; }`,
		`async function* g(){ class A { x = yield 1; } return A; }`,
		// The reset reaches through an arrow nested in the initializer: an arrow is transparent to
		// [Yield]/[Await], so it sees the initializer's ~Yield/~Await, not the generator's.
		`function* g(){ class A { x = () => yield 1; } return A; }`,
		`async function f(){ class A { x = () => await 1; } return A; }`,
		// A class expression, not just a declaration.
		`async function f(){ return class { x = await 1; }; }`,
		// An expression-bodied arrow inside a generator drops [Yield] on its own.
		`function* g(){ var h = () => yield 1; return h; }`,
		// Initializer is an AssignmentExpression: the comma does not continue it, so `y = 2` is a
		// second class element on the same line with no separator.
		`class A { x = 1, y = 2; }`,
		`class A { x = 0, }`,
	} {
		if _, err := Parse("t.js", src); err == nil {
			t.Errorf("accepted: %q", src)
		}
	}

	// NEGATIVE rows — each of these must keep parsing. They are the ways the reset could overreach.
	for _, src := range []string{
		// ClassElementName keeps [?Yield, ?Await]: only the Initializer is reparameterized.
		`async function f(){ class A { [await 1] = 2; } return A; }`,
		`function* g(){ class A { [yield 1] = 2; } return A; }`,
		// The heritage is a LeftHandSideExpression[?Yield, ?Await], outside the initializer entirely.
		`async function f(){ class A extends (await 1) {} return A; }`,
		// A nested async function / async arrow re-enables [Await] inside the initializer.
		`async function f(){ class A { x = async () => await 1; } return A; }`,
		`class A { x = async () => await 1; }`,
		`class A { x = async function(){ return await 1; }; }`,
		// A nested generator re-enables [Yield].
		`function* g(){ class A { x = function*(){ yield 1; }; } return A; }`,
		`class A { x = function*(){ yield 1; }; }`,
		// ~Await makes `await` an ordinary IdentifierReference in script code — node and bun both
		// accept this (the reference is only evaluated when A is constructed).
		`async function f(){ class A { x = await; } return A; }`,
		// Ordinary initializers, and a parenthesized sequence (which is an AssignmentExpression).
		`class A { x = 1; y = 2; }`,
		`class A { x = (1, 2); }`,
		`class A { x = 1 }`,
		// A brace-bodied arrow in a generator already reset [Yield]; keep it working.
		`function* g(){ var h = () => { return 1; }; return h; }`,
		// An async arrow inside a generator still gets [Await].
		`function* g(){ var h = async () => await 1; return h; }`,
		// A static block is its own [~Yield, ~Await] boundary and was already correct.
		`class A { static { var x = 1; } }`,
		// ~Yield turns a bare `yield` into an IdentifierReference, which SLOPPY code allows — node and
		// bun both accept this one. (Inside a class body, which is strict code, the same reference is a
		// SyntaxError; warp does not yet reject strict-mode reserved-word REFERENCES, a separate gap
		// from this parameterization, so `class A { x = yield; }` is still accepted here.)
		`function* g(){ return () => yield; }`,
	} {
		if _, err := Parse("t.js", src); err != nil {
			t.Errorf("rejected valid: %q -> %v", src, err)
		}
	}
}
