//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestArgumentsIndexKernel: arguments[i] of a mapped and an unmapped arguments object reads its entry
// in machine code, a mapped one through the box it shares with its parameter; an index past the
// arguments, a deleted, redefined or accessor index and one past the direct block give what the
// bytecode tier gives.
func TestArgumentsIndexKernel(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"reads", `function f(a, b) { a = a + 1; return arguments[0] + arguments[1] + arguments.length; }
			function g(a, b) { "use strict"; a = a + 1; return arguments[0] + arguments[1]; }
			function h() { var s = 0; for (var i = 0; i < arguments.length; i++) s += arguments[i]; return s; }
			var r = 0; for (var i = 0; i < 50; i++) r += f(i, 2) + g(i, 3) + h(1, 2, 3, 4, 5, 6, 7); r`, 0},
		{"handoffs", `function f(i) { return arguments[i]; } function d() { delete arguments[0]; return arguments[0]; }
			function x() { Object.defineProperty(arguments, "0", {get() { return 9; }}); return arguments[0]; }
			function far() { return arguments[8]; }
			var r = []; for (var i = 0; i < 10; i++) r.push(f(3), d(1), x(1), far(0, 1, 2, 3, 4, 5, 6, 7, 8), f(-1), f(1.5)); r.join()`, 60},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpGetIndex {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d GETINDEX handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
