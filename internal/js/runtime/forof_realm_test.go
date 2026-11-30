package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
)

// TestForOfArrayOfAnotherRealm: an array made in another realm takes the for-of and array-pattern fast
// paths while that realm's protocol is pristine, and the protocol once that realm patches it: its
// @@iterator replaced, or a `return` on its %ArrayIteratorPrototype%, which the break and the
// unexhausted pattern must call. On both tiers; native code over the pristine array steps no iterator
// and answers the entry guards itself.
func TestForOfArrayOfAnotherRealm(t *testing.T) {
	for _, opts := range [][]Option{nil, {WithNative()}} {
		run := func(patch, want, closed string) {
			t.Helper()
			v := New(mem.New(8<<20, 1<<17), opts...)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			other, err := v.CreateRealm()
			if err != nil {
				t.Fatal(err)
			}
			arr := evalThere(t, v, other.Ref(), "[1, 2, 3]")
			if err := v.DefineGlobal("A", arr); err != nil {
				t.Fatal(err)
			}
			if !v.forOfArrayFastEligible(arr) {
				t.Fatal("the other realm's pristine array is not fast-path eligible")
			}
			if patch != "" {
				evalThere(t, v, other.Ref(), patch)
				if v.forOfArrayFastEligible(arr) {
					t.Fatalf("still eligible after %q", patch)
				}
			}
			protocol, guards := 0, 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpGetIterator || op == bytecode.OpIterNext || op == bytecode.OpIterStep {
					protocol++
				}
				if op == bytecode.OpForOfFastGuard {
					guards++
				}
			}
			defer func() { ZZBaselineStepHook = nil }()
			got := evalHere(t, v, `function f() { var s = ""; for (const x of A) { s += x; if (x === 2) break; } const [p, q] = A; return s + "|" + p + q; }
				for (var i = 0; i < 30; i++) f(); f()`)
			if g := v.toString(got); g != want {
				t.Fatalf("native %v patch %q: got %q, want %q", opts != nil, patch, g, want)
			}
			if patch == "" && opts != nil && protocol != 0 {
				t.Fatalf("native code stepped the iterator protocol %d times over a pristine array", protocol)
			}
			if patch == "" && opts != nil && guards != 0 {
				t.Fatalf("native code handed %d entry guards over a pristine array off", guards)
			}
			if c := v.toString(evalThere(t, v, other.Ref(), "String(globalThis.closed)")); c != closed {
				t.Fatalf("native %v patch %q: return called %s times, want %s", opts != nil, patch, c, closed)
			}
		}
		run("", "12|12", "undefined")
		run("Array.prototype[Symbol.iterator] = function* () { yield 7; yield 2; }", "72|72", "undefined")
		run("Object.getPrototypeOf([][Symbol.iterator]()).return = function () { globalThis.closed = (globalThis.closed || 0) + 1; return {}; }; 0", "12|12", "62")
	}
}
