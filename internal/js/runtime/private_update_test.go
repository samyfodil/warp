package runtime

import (
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"testing"
)

// evalStr drives parser → compiler → VM with builtins installed and returns the program's value as a
// string. InstallBuiltins is not optional: generators need Generator.prototype/.next, and without it
// every generator snippet throws in a way that reads exactly like a bug in whatever is under test.
//
// It honors testTierOpts (withenv_test.go), so ZZ_TIER=native / =emulator re-runs every evalStr-based
// test in this package on a lowered tier. A bytecode-only helper made every table in the package a
// one-tier claim, which is how a fix that only holds on one tier stays green.
func evalStr(t *testing.T, src string) string {
	t.Helper()
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	opts := testTierOpts()
	v := New(mem.New(1<<22, 1<<17), append([]Option{WithHost(testHost)}, opts...)...)
	// WithNative/WithEmulator only do anything when the program carries VISA — LoadByteCode attaches
	// none, so a tier option on top of it silently runs the bytecode dispatch and the "three tiers agree"
	// claim is vacuous. So the lowering pipeline runs exactly when a tier was asked for.
	if len(opts) == 0 {
		if err := v.LoadByteCode(art); err != nil {
			t.Fatalf("load: %v", err)
		}
	} else {
		if err := v.LoadProgram(art); err != nil {
			t.Fatalf("load: %v", err)
		}
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("builtins: %v", err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got.IsString() {
		return v.strContentBE(got.Ref())
	}
	return got.String()
}

// TestPrivateMemberUpdate covers `this.#y++` and friends.
func TestPrivateMemberUpdate(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// postfix yields the OLD value, prefix the new
		{"post_incr", `class C { #y = 1; f() { return this.#y++; } g() { return this.#y; } }
			var c = new C(); "" + c.f() + "," + c.g()`, "1,2"},
		{"pre_incr", `class C { #y = 1; f() { return ++this.#y; } g() { return this.#y; } }
			var c = new C(); "" + c.f() + "," + c.g()`, "2,2"},
		{"post_decr", `class C { #y = 3; f() { return this.#y--; } g() { return this.#y; } }
			var c = new C(); "" + c.f() + "," + c.g()`, "3,2"},
		{"pre_decr", `class C { #y = 3; f() { return --this.#y; } g() { return this.#y; } }
			var c = new C(); "" + c.f() + "," + c.g()`, "2,2"},
		// ++ is ToNumeric, NOT `+= 1`: a string-valued field increments numerically. This is exactly
		// why the fix could not be a desugaring to the (already working) compound-assignment path —
		// `this.#y += 1` on "5" yields "51".
		{"string_numeric", `class C { #y = "5"; f() { return this.#y++; } g() { return this.#y; } }
			var c = new C(); "" + c.f() + "," + c.g()`, "5,6"},
		// The postfix result must be the ToNumeric'd old value, so its TYPE is number even though the
		// field held a string. Asserting only the stringified value cannot see this — `"" + 5` and
		// `"" + "5"` are the same text — and an ablation of the OpToNumeric emit passed until this case
		// existed.
		{"string_numeric_type", `class C { #y = "5"; f() { return typeof (this.#y++); } }
			new C().f()`, "number"},
		{"string_numeric_type_prefix", `class C { #y = "5"; f() { return typeof (++this.#y); } }
			new C().f()`, "number"},
		{"string_compound_differs", `class C { #y = "5"; f() { this.#y += 1; return this.#y; } }
			"" + new C().f()`, "51"},
		// BigInt stays BigInt through ToNumeric + Inc
		{"bigint", `class C { #y = 5n; f() { return this.#y++; } g() { return this.#y; } }
			var c = new C(); "" + c.f() + "," + c.g()`, "5,6"},
		// the object expression is evaluated EXACTLY ONCE (a read-modify-write, one evaluation of Obj)
		{"obj_once", `var n = 0; function side(o) { n++; return o; }
			class C { #y = 1; static bump(o) { return side(o).#y++; } }
			var c = new C(); var r = C.bump(c); "" + r + "," + n`, "1,1"},
		// a private ACCESSOR pair routes through getter/setter
		{"accessor", `class C { #v = 10; get #y() { return this.#v; } set #y(x) { this.#v = x * 2; }
			f() { return this.#y++; } g() { return this.#v; } }
			var c = new C(); "" + c.f() + "," + c.g()`, "10,22"},
		// nested in an expression — compileExpr must leave exactly one slot (top == result+1)
		{"in_call", `class C { #y = 1; f() { return [this.#y++, this.#y].join("|"); } }
			"" + new C().f()`, "1|2"},
		{"in_binary", `class C { #y = 2; f() { return (this.#y++) * 10 + this.#y; } }
			"" + new C().f()`, "23"},
		// a brandless receiver is a TypeError, same as any private read
		{"brand_check", `class C { #y = 1; static bump(o) { return o.#y++; } }
			var r = "no"; try { C.bump({}); } catch (e) { r = e instanceof TypeError ? "TypeError" : "" + e; } r`, "TypeError"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := evalStr(t, c.src); got != c.want {
				t.Errorf("%s = %q, want %q", c.name, got, c.want)
			}
		})
	}
}

// TestPrivateUpdateUndeclaredIsEarlyError pins that an undeclared private name in an update expression
// is a SyntaxError at parse time, like every other private reference. privatecheck.go had no UpdateExpr
// case at all before a private target could appear in one.
func TestPrivateUpdateUndeclaredIsEarlyError(t *testing.T) {
	if _, err := parser.Parse("test.js", `class C { f() { return this.#nope++; } }`); err == nil {
		t.Fatal("expected a SyntaxError for an undeclared private name in `this.#nope++`")
	}
}
