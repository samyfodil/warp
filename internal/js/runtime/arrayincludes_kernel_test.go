//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestArrayIncludesKernel: Array.prototype.includes in machine code (handArrayIncludes) gives what the
// bytecode tier gives, and node: Numbers by SameValueZero (NaN, -0 and +0) in packed and double cells,
// strings by content (interned, built and long ones), identity kinds, an absent argument, mixed kinds,
// the uncurried call node's primordials make; holes, a fromIndex, a BigInt and an array-like hand off.
// The `want` is what node v26.0.0 prints; calls bounds the calls a case hands off (values': its
// Symbol, repeat and join calls; -1: it calls what the kernel does not).
func TestArrayIncludesKernel(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		calls           int
	}{
		{"values", `var out = ""; function f(i) { const o = {}, s = Symbol("s"), d = [1.5, 2.5, NaN], st = ["a", "b" + i, "c"]; const big = "abcdefghijklmnopqrstuvwxyz".repeat(2) + i;
				const r = [[1, 2, 3].includes(2), [1, 2, 3].includes(4), [NaN].includes(NaN), [0].includes(-0), [-0].includes(0), d.includes(2.5), d.includes(NaN), d.includes("1.5"),
					st.includes("b" + i), st.includes("b"), st.includes("c"), [o].includes(o), [o].includes({}), [true].includes(true), [null].includes(undefined), [undefined].includes(),
					[].includes(), [s].includes(s), [1, "1", true].includes("1"), [big].includes("abcdefghijklmnopqrstuvwxyz".repeat(2) + i), [big + "x"].includes(big)];
				return r.join(); } for (var i = 0; i < 4; i++) out += f(i) + ";";`,
			"true,false,true,true,true,true,true,false,true,false,true,true,false,true,false,true,false,true,true,true,false;true,false,true,true,true,true,true,false,true,false,true,true,false,true,false,true,false,true,true,true,false;true,false,true,true,true,true,true,false,true,false,true,true,false,true,false,true,false,true,true,true,false;true,false,true,true,true,true,true,false,true,false,true,true,false,true,false,true,false,true,true,true,false;", 24},
		{"handed off", `var out = ""; const ArrayPrototypeIncludes = Function.prototype.call.bind(Array.prototype.includes); function f() {
				const r = [[1, , 3].includes(undefined), Array(3).includes(undefined), [1, 2, 3].includes(1, 1), [1n].includes(1n), Array.prototype.includes.call({length: 2, 0: "a", 1: "b"}, "b"),
					ArrayPrototypeIncludes([1, 2], 2), ArrayPrototypeIncludes(["x"], "y"), new Uint8Array([3]).includes(3)];
				return r.join(); } for (var i = 0; i < 3; i++) out = f();`,
			"true,true,false,true,true,true,false,true", -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := runToOut(t, c.src, false); got != c.want {
				t.Fatalf("bytecode %q\nnode %q", got, c.want)
			}
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpCall {
					n++
				}
			}
			got := runToOut(t, c.src, true)
			ZZBaselineStepHook = nil
			if got != c.want {
				t.Fatalf("native %q\nnode %q", got, c.want)
			}
			if c.calls >= 0 && n > c.calls {
				t.Fatalf("%d calls handed off, want at most %d", n, c.calls)
			}
		})
	}
}
