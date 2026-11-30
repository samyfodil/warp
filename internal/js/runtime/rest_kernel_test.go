//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestRestCall: a call of a function with a rest parameter enters its machine code directly, the
// call kernel building the rest array as the bytecode tier does.
func TestRestCall(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"tail", `function g(a, ...rest) { return a + ":" + rest.length + ":" + rest.join("/") + Array.isArray(rest); } function f(i) { return g(i, i + 1, "x", null); }
			var r = ""; for (var i = 0; i < 50; i++) r = f(i); r`, 50}, // join
		{"none past", `function g(a, b, ...rest) { return rest.length; } var r = 0; for (var i = 0; i < 50; i++) r += g(i) + g(i, 1) + g(i, 1, 2); r`, 0},
		{"only rest", `function wrapped(...args) { return args.reduce((s, v) => s + v, 0); } var r = 0; for (var i = 0; i < 50; i++) r += wrapped(i, 1, 2, 3); r`, 0},
		{"mutate", `function g(...r) { r.push(r.length); r[0] = "z"; return r; } var o = ""; for (var i = 0; i < 50; i++) o = g(i, i).join(); o`, 50}, // join
		{"with arguments", `function g(...r) { return arguments.length + r.length; } var o = 0; for (var i = 0; i < 20; i++) o += g(1, 2); o`, 20},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpCall {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d CALL handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
