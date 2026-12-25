package runtime

// Class/`using` scoping and private-element rules, each observable only through a shape whose
// bindings, or extensibility, change under the operation.

import "testing"

// A `using` ForDeclaration is a lexicalBinding like `let`: ForIn/OfHeadEvaluation puts its BoundNames
// in a fresh declarative environment, uninitialized, BEFORE the iterable expression evaluates, and
// ForIn/OfBodyEvaluation gives each iteration its own environment. Ablation: put "using" back in the
// var/bare arm of forInOfHeadLexDecls (TDZ case) or loopVarPerIterSlots (fresh-binding case).
func TestUsingForOfIsALexicalDeclaration(t *testing.T) {
	cases := []struct {
		name, src string
		want      float64
	}{
		// A closure made in each iteration keeps THAT iteration's binding, not the last one.
		{"fresh-binding-per-iteration", `(function(){
			var d = function(){ return {[Symbol.dispose](){}} };
			var a = d(), b = d(), c = d();
			var f = [];
			for (using x of [a, b, c]) { f.push(function(){ return x }) }
			return (f[0]() === a ? 1 : 0) + (f[1]() === b ? 2 : 0) + (f[2]() === c ? 4 : 0)
		})()`, 7},
		// The head's bound name is in its dead zone while the iterable expression runs, so the `x` in
		// `[x]` resolves to the head binding, not the outer one.
		{"bound-name-in-tdz-during-head", `(function(){
			let x = {[Symbol.dispose](){}};
			let kind = 0;
			try { for (using x of [x]) {} } catch (e) { kind = e instanceof ReferenceError ? 1 : 2 }
			return kind
		})()`, 1},
		// Loop-scoped: the binding does not leak past the loop.
		{"does-not-leak", `(function(){
			var x = 5;
			for (using x of [{[Symbol.dispose](){}}]) {}
			return x
		})()`, 5},
		// Still disposes each iteration's resource, in reverse-of-acquisition order per iteration.
		{"disposes-each-iteration", `(function(){
			var log = 0;
			var mk = function(n){ return {[Symbol.dispose](){ log = log * 10 + n }} };
			for (using r of [mk(1), mk(2), mk(3)]) {}
			return log
		})()`, 123},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runSuperRef(t, tc.src); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// Each `static { … }` block is its own function (ClassStaticBlockDefinitionEvaluation builds its body
// with OrdinaryFunctionCreate), so a `var` it declares is scoped to that block alone. Ablation:
// concatenate the static units back into one static initializer function.
func TestClassStaticBlockIsItsOwnVarScope(t *testing.T) {
	cases := []struct {
		name, src string
		want      float64
	}{
		// A sibling block does not see the first block's var — it sees the outer binding.
		{"var-does-not-reach-sibling-block", `(function(){
			var v = 1;
			var probe;
			class C {
				static { var v = 2 }
				static { probe = v }
			}
			return probe * 10 + v
		})()`, 11},
		// Nor does it overwrite the enclosing var.
		{"var-does-not-escape", `(function(){
			var v = 1;
			class C { static { var v = 2 } }
			return v
		})()`, 1},
		// Source order across fields and blocks is preserved, and `this` is the class in both.
		{"order-and-this", `(function(){
			var log = 0;
			class C {
				static a = (log = log * 10 + 1, 7);
				static { log = log * 10 + 2; this.b = this.a + 1 }
				static c = (log = log * 10 + 3, this.b + 1);
			}
			return log * 1000 + C.a * 100 + C.b * 10 + C.c - 0
		})()`, 123*1000 + 7*100 + 8*10 + 9},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runSuperRef(t, tc.src); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// PrivateFieldAdd (7.3.28) / PrivateMethodOrAccessorAdd (7.3.29) have no [[Extensible]] step: a
// private element is not a property, so preventExtensions/seal/freeze cannot block one. (The TC39
// "Non-extensible Applies to Private" proposal is not in ECMA-262; node and bun run every row below
// with no throw. See privateAddGuard in private.go.) The shapes reach the guard from unusual
// directions; TestPrivateElementOnNonExtensible (private_nonextensible_test.go) covers the rest.
func TestPrivateAddOnNonExtensibleObject(t *testing.T) {
	cases := []struct {
		name, src string
		want      float64
	}{
		{"instance-field", `(function(){
			class B { constructor(seal){ if (seal) Object.preventExtensions(this) } }
			class D extends B { #v; constructor(s){ super(s); this.#v = 42 } val(){ return this.#v } }
			var okOpen = new D(false).val();
			var kind = 0;
			try { new D(true) } catch (e) { kind = e instanceof TypeError ? 1 : 2 }
			return okOpen * 10 + kind
		})()`, 420},
		{"instance-method", `(function(){
			class B { constructor(seal){ if (seal) Object.preventExtensions(this) } }
			class D extends B { constructor(s){ super(s) } #m(){ return 4 } pub(){ return this.#m() } }
			var okOpen = new D(false).pub();
			var kind = 0;
			try { new D(true) } catch (e) { kind = e instanceof TypeError ? 1 : 2 }
			return okOpen * 10 + kind
		})()`, 40},
		{"instance-accessor", `(function(){
			class B { constructor(seal){ if (seal) Object.preventExtensions(this) } }
			class D extends B { constructor(s){ super(s) } get #a(){ return 4 } pub(){ return this.#a } }
			var okOpen = new D(false).pub();
			var kind = 0;
			try { new D(true) } catch (e) { kind = e instanceof TypeError ? 1 : 2 }
			return okOpen * 10 + kind
		})()`, 40},
		// A base class that seals itself inside its own field initializer, mid-way through the field
		// list: #h still lands on the now-non-extensible instance.
		{"base-field-initializer-seals-this", `(function(){
			class C { #g = (Object.preventExtensions(this), 1); #h = 2 }
			var kind = 0;
			try { new C() } catch (e) { kind = e instanceof TypeError ? 1 : 2 }
			return kind
		})()`, 0},
		// Same, on the CONSTRUCTOR object: a static private field added after C itself was sealed.
		{"static-field-on-sealed-constructor", `(function(){
			var kind = 0;
			try {
				class C { static #g = (Object.preventExtensions(C), 1); static #h = 2 }
			} catch (e) { kind = e instanceof TypeError ? 1 : 2 }
			return kind
		})()`, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runSuperRef(t, tc.src); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// SuperCall steps 8 and 10: BindThisValue completes BEFORE InitializeInstanceElements. When the
// constructor exposes `this` to arrows the box is the canonical binding, so a field initializer (or an
// arrow it calls) must already see it bound. Ablation: drop the box write from superCall and let the
// OpSuperCall's trailing refresh be the only one.
func TestDerivedThisBoundBeforeFieldInitializers(t *testing.T) {
	const src = `(function(){
		var probe;
		var seen;
		class Base {}
		var C = class extends Base {
			field = (seen = probe(), 1);
			constructor(){ probe = () => this; super() }
		};
		var inst = new C();
		return seen === inst ? 1 : 0
	})()`
	if got := runSuperRef(t, src); got != 1 {
		t.Fatalf("got %v, want 1 (the field initializer's arrow saw the bound `this`)", got)
	}
}
