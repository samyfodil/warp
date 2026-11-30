//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestStrictEqKernel: === and !== answer what the bytecode tier answers, and the kernel answers them
// itself: strings by content, BigInts by value. A rope is flattened once, on its first compare.
func TestStrictEqKernel(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"strings equal", `function f(a, b) { return a === b; } var r = 0; for (var i = 0; i < 50; i++) r += f("k" + i, "k" + i); r`, 0},
		{"strings same length", `function f(a, b) { return a === b; } var r = 0; for (var i = 0; i < 50; i++) r += f("ka" + (i % 10), "kb" + (i % 10)); r`, 0},
		{"strings other length", `function f(a, b) { return a !== b; } var r = 0; for (var i = 0; i < 50; i++) r += f("k" + i, "kk" + i); r`, 0},
		{"interned", `function f(a, b) { return a === b; } var o = {alpha: 1, beta: 2}, k = Object.keys(o), r = 0;
			for (var i = 0; i < 50; i++) r += f(k[i % 2], "alpha") * 2 + f(k[0], k[1]); r`, 0},
		{"long", `var s = "x".repeat(1000), u = "x".repeat(999) + "y"; function f(a, b) { return a === b; }
			var r = 0; for (var i = 0; i < 50; i++) r += f(s, s.slice(0)) + f(s, u) * 2; r`, 1},
		{"non-ascii", `function f(a, b) { return a === b; } var r = 0; for (var i = 0; i < 50; i++) r += f("é😀" + i, "é😀" + i) + f("é" + i, "e" + i); r`, 0},
		{"rope", `var a = "a".repeat(40), b = "b".repeat(40); var s = a + b, t = a + b; function f(x, y) { return x === y; }
			var r = 0; for (var i = 0; i < 50; i++) r += f(s, t); r`, 1},
		{"string vs other", `function f(a, b) { return a === b; } var r = 0; for (var i = 0; i < 50; i++) r += f("1", 1) + f(undefined, "") + f(null, "x"); r`, 0},
		{"bigint", `function f(a, b) { return a === b; } var r = 0; for (var i = 0; i < 50; i++) r += f(BigInt(i) * 3n, BigInt(i * 3)) + f(2n ** 70n, 2n ** 70n + 1n) * 2 + f(-5n, 5n) * 4 + f(0n, -0n) * 8; r`, 0},
		{"bigint vs number", `function f(a, b) { return a === b; } var r = 0; for (var i = 0; i < 50; i++) r += f(1n, 1) + f(0, 0n); r`, 0},
		{"numbers", `function f(a, b) { return a === b; } var r = 0; for (var i = 0; i < 50; i++) r += f(i, i) + f(NaN, NaN) * 2 + f(0, -0) * 4; r`, 0},
		{"objects", `function f(a, b) { return a === b; } var o = {}, r = 0; for (var i = 0; i < 50; i++) r += f(o, o) + f(o, {}) * 2 + f(Symbol.iterator, Symbol.iterator) * 4; r`, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpStrictEq || op == bytecode.OpStrictNeq {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d STRICTEQ handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
