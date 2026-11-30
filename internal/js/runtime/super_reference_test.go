package runtime

// A `super.x` / `super[e]` REFERENCE, and the two spec orderings that only a reference (not a pair of
// independent accesses) can honour:
//
//   - GetSuperBase runs BEFORE ToPropertyKey. SuperProperty evaluation does GetThisBinding, then the
//     key Expression, then MakeSuperPropertyReference — whose step 3 is GetSuperBase. The key's
//     ToPropertyKey belongs to GetValue/PutValue step 3.c, i.e. AFTER. So a key whose toString
//     re-points the home object's prototype must not change the base the read/write uses.
//   - a compound assignment / update evaluates its LeftHandSideExpression ONCE and then runs GetValue
//     and PutValue against that one Reference Record: one captured base, one ToPropertyKey.
//
// Both are observable only through a user toString/prototype swap, which is what every case below builds.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// runSuperRef runs src on all three tiers with the builtins installed and returns the agreed numeric
// result. A function carrying the super-reference opcodes does not lower, so only the bytecode
// semantics are under test, which is where these orderings live.
func runSuperRef(t *testing.T, src string) float64 {
	t.Helper()
	p := compileProgram(t, src)
	run := func(tier string, opts ...Option) float64 {
		t.Helper()
		v := New(mem.New(1<<24, 1<<18), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram (%s): %v", tier, err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins (%s): %v", tier, err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatalf("run (%s) %q: %v", tier, src, err)
		}
		if !got.IsNumber() {
			t.Fatalf("run (%s) %q: got %v, want a number", tier, src, got)
		}
		return got.Number()
	}
	bc := run("bytecode")
	if nat := run("native", WithNative()); nat != bc {
		t.Fatalf("tier divergence: bytecode %v, native %v", bc, nat)
	}
	return bc
}

func TestSuperReferenceOrdering(t *testing.T) {
	cases := []struct {
		name, src string
		want      float64
	}{
		// GetValue: the base is captured before key.toString() swaps the prototype, so the read sees
		// proto's 1 and not proto2's -1.
		{"getvalue-base-before-topropertykey", `(function(){
			var proto = {p: 1}, proto2 = {p: -1};
			var obj = {__proto__: proto, m(){ return super[key] }};
			var key = {toString(){ Object.setPrototypeOf(obj, proto2); return "p" }};
			return obj.m()
		})()`, 1},
		// PutValue: same, for the [[Set]] — the setter that fires belongs to the ORIGINAL prototype.
		{"putvalue-base-before-topropertykey", `(function(){
			var hit = 0;
			var proto = {set p(v){ hit = 1 }}, proto2 = {set p(v){ hit = -1 }};
			var obj = {__proto__: proto, m(){ super[key] = 9 }};
			var key = {toString(){ Object.setPrototypeOf(obj, proto2); return "p" }};
			obj.m();
			return hit
		})()`, 1},
		// One Reference: `super[key] += 1` coerces the key ONCE (so the swap happens once) and both
		// halves use the captured base — read 1 from proto, store 2 through proto onto `this`.
		{"compound-one-reference", `(function(){
			var proto = {p: 1}, proto2 = {p: -1};
			var obj = {__proto__: proto, m(){ return super[key] += 1 }};
			var key = {toString(){ Object.setPrototypeOf(obj, proto2); return "p" }};
			return obj.m()
		})()`, 2},
		// The key's toString must run exactly once across the get+set pair.
		{"compound-key-coerced-once", `(function(){
			var n = 0;
			var proto = {p: 10};
			var obj = {__proto__: proto, m(){ super[key] += 1; return n }};
			var key = {toString(){ n = n + 1; return "p" }};
			return obj.m()
		})()`, 1},
		{"update-one-reference", `(function(){
			var proto = {p: 5}, proto2 = {p: -5};
			var obj = {__proto__: proto, m(){ return super[key]++ }};
			var key = {toString(){ Object.setPrototypeOf(obj, proto2); return "p" }};
			var old = obj.m();
			return old * 100 + obj.p
		})()`, 506}, // postfix yields 5; the write landed on `this` as 6
		// The write half of a compound assignment goes through the base's [[Set]] with `this` as the
		// receiver, so an inherited SETTER fires (rather than a plain own-property store).
		{"compound-invokes-inherited-setter", `(function(){
			var seen = 0;
			var proto = {get p(){ return 7 }, set p(v){ seen = v }};
			var obj = {__proto__: proto, m(){ super.p += 1 }};
			obj.m();
			return seen
		})()`, 8},
		// Static-key forms compile through the same reference path.
		{"static-compound", `(function(){
			var proto = {p: 40};
			var obj = {__proto__: proto, m(){ return super.p += 2 }};
			return obj.m()
		})()`, 42},
		{"static-prefix-update", `(function(){
			var proto = {p: 41};
			var obj = {__proto__: proto, m(){ return ++super.p }};
			return obj.m()
		})()`, 42},
		{"static-postfix-update", `(function(){
			var proto = {p: 41};
			var obj = {__proto__: proto, m(){ return super.p++ }};
			return obj.m()
		})()`, 41},
		{"static-decrement", `(function(){
			var proto = {p: 43};
			var obj = {__proto__: proto, m(){ return --super.p }};
			return obj.m()
		})()`, 42},
		// Logical compound: `??=` short-circuits on a non-nullish current value and performs NO [[Set]].
		{"logical-short-circuits-without-set", `(function(){
			var writes = 0;
			var proto = {get p(){ return 3 }, set p(v){ writes = writes + 1 }};
			var obj = {__proto__: proto, m(){ return super.p ??= 99 }};
			var v = obj.m();
			return v * 10 + writes
		})()`, 30},
		{"logical-stores-when-nullish", `(function(){
			var proto = {p: undefined};
			var obj = {__proto__: proto, m(){ return super.p ??= 4 }};
			return obj.m() * 10 + (obj.p === 4 ? 1 : 0)
		})()`, 41},
		// A class method: the home object is the prototype, so super.x resolves on the superclass.
		{"class-method-compound", `(function(){
			class A { constructor(){ this.n = 0 } }
			A.prototype.p = 20;
			class B extends A { m(){ return super.p += 1 } }
			return new B().m()
		})()`, 21},
		// The update's old value is ToNumeric'd: a numeric STRING increments arithmetically.
		{"update-tonumeric", `(function(){
			var proto = {p: "41"};
			var obj = {__proto__: proto, m(){ return super.p++ }};
			var old = obj.m();
			return (typeof old === "number" ? 100 : 0) + old
		})()`, 141},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runSuperRef(t, tc.src); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// A null super base is ToObject'd (GetValue step 3.a / PutValue step 3.a) BEFORE the key coercion, so
// the TypeError fires without the key's toString ever running.
func TestSuperReferenceNullBaseBeforeKey(t *testing.T) {
	cases := []struct {
		name, src string
		want      float64
	}{
		{"read", `(function(){
			var ran = 0;
			var obj = {m(){ return super[key] }};
			Object.setPrototypeOf(obj, null);
			var key = {toString(){ ran = 1; return "p" }};
			var caught = 0;
			try { obj.m() } catch (e) { caught = e instanceof TypeError ? 1 : 2 }
			return caught * 10 + ran
		})()`, 10},
		{"write", `(function(){
			var ran = 0;
			var obj = {m(){ super[key] = 1 }};
			Object.setPrototypeOf(obj, null);
			var key = {toString(){ ran = 1; return "p" }};
			var caught = 0;
			try { obj.m() } catch (e) { caught = e instanceof TypeError ? 1 : 2 }
			return caught * 10 + ran
		})()`, 10},
		{"compound", `(function(){
			var ran = 0;
			var obj = {m(){ super[key] += 1 }};
			Object.setPrototypeOf(obj, null);
			var key = {toString(){ ran = 1; return "p" }};
			var caught = 0;
			try { obj.m() } catch (e) { caught = e instanceof TypeError ? 1 : 2 }
			return caught * 10 + ran
		})()`, 10},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runSuperRef(t, tc.src); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// GetThisBinding is step 2 of the SuperProperty evaluation — BEFORE the key Expression. In a derived
// constructor whose `this` is still in its TDZ, `super[super()]++` must therefore throw a
// ReferenceError with the inner super() never evaluated (the base constructor would have thrown its
// own error had it run).
func TestSuperReferenceThisTDZBeforeKey(t *testing.T) {
	cases := []struct {
		name, src string
	}{
		{"update", `super[super()]++`},
		{"compound", `super[super()] += 1`},
		{"read", `super[super()]`},
		{"assign", `super[super()] = 1`},
		// `delete super[e]` still EVALUATES the SuperProperty (only the delete itself is the
		// ReferenceError), so its GetThisBinding runs before the key too.
		{"delete", `delete super[(super(), 0)]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := `(function(){
				var tag = 0;
				class Base { constructor(){ tag = 1; throw new TypeError("base ran") } }
				class Derived extends Base { constructor(){ ` + tc.src + ` } }
				var kind = 0;
				try { new Derived() } catch (e) { kind = e instanceof ReferenceError ? 1 : 2 }
				return kind * 10 + tag
			})()`
			if got := runSuperRef(t, src); got != 10 {
				t.Fatalf("got %v, want 10 (ReferenceError, base ctor never ran)", got)
			}
		})
	}
}
