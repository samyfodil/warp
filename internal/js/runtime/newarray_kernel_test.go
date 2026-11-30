//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestNewArrayKernel: array literals born in machine code read, grow and change format as the bytecode
// tier's do.
func TestNewArrayKernel(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"empty", `function f() { return []; } var r = 0; for (var i = 0; i < 50; i++) { var a = f(); a.push(i); r += a.length + a[0]; } r`, 2},
		{"numbers", `function f(i) { return [i, i + 0.5, -0, 1e300]; } var r = 0; for (var i = 0; i < 50; i++) { var a = f(i); r += a[0] + a[1] + (Object.is(a[2], -0) ? 1 : 0) + a.length; } r`, 0},
		{"mixed", `function f(i) { return [i, "s" + i, null, {k: i}, undefined, true]; } var r = ""; for (var i = 0; i < 50; i++) { var a = f(i); r = a.map(String).join(); } r`, 2},
		{"holes", `function f(i) { return [i, , i + 1]; } var r = ""; for (var i = 0; i < 50; i++) { var a = f(i); r = (1 in a) + ":" + a.length + ":" + a[2]; } r`, 0},
		{"then mutate", `function f(i) { return [1, 2, 3]; } var r = ""; for (var i = 0; i < 50; i++) { var a = f(i); a[1] = "x"; a.push(i); r = a.join() + Array.isArray(a); } r`, 4},
		{"nested", `function f(i) { return [[i], [i, [i]]]; } var r = 0; for (var i = 0; i < 50; i++) { var a = f(i); r += a[1][1][0] + a[0].length; } r`, 0},
		{"many", `function f(i) { return [i, i, i, i]; } var all = []; for (var i = 0; i < 20000; i++) all.push(f(i)); all[19999][3] + all.length`, 600},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpNewArray {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d NEWARRAY handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
