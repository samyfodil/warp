//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestInKeyed: `key in obj` answers from the keyed inline cache's own index when the receiver holds the
// key there, and answers what node answers for a deleted key, an accessor (whose getter it never
// calls), another receiver, for-in's liveness check, a null prototype and arrays.
func TestInKeyed(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		handoffs        int
	}{
		{"own after a read", `function g(o, k) { return o[k]; } function f(o, k) { return k in o; } var o = {a: 1, b: 2, c: 3}, r = 0; for (var i = 0; i < 60; i++) { r += g(o, "c"); if (f(o, "c")) r += 10; } r`, `780`, 0},
		{"deleted", `function g(o, k) { return o[k]; } function f(o, k) { return k in o; } var o = {a: 1, b: 2, c: 3}, r = 0; for (var i = 0; i < 60; i++) { if (i == 30) delete o.c; g(o, "c"); if (f(o, "c")) r++; } r`, `30`, 0},
		{"accessor", `var calls = 0; function g(o, k) { return o[k]; } function f(o, k) { return k in o; } var o = {a: 1, c: 3}, r = 0; for (var i = 0; i < 60; i++) { if (i == 30) Object.defineProperty(o, "c", {get() { calls++; return 1; }}); if (i < 30) g(o, "c"); if (f(o, "c")) r++; } r * 100 + calls`, `6000`, -1},
		{"another receiver", `function g(o, k) { return o[k]; } function f(o, k) { return k in o; } var p = {c: 1}, q = {x: 1}, s = Object.create({c: 5}), r = 0; s.y = 1; for (var i = 0; i < 60; i++) { g(p, "c"); r += (f(p, "c") ? 1 : 0) + (f(q, "c") ? 10 : 0) + (f(s, "c") ? 100 : 0); } r`, `6060`, 0},
		{"for-in alive", `function run() { var o = {a: 1, b: 2, c: 3, d: 4}, r = ""; for (var k in o) { if (k === "a") delete o.c; r += k + o[k]; } return r; } var r = ""; for (var i = 0; i < 60; i++) r = run(); r`, `a1b2d4`, -1},
		{"null prototype", `function g(o, k) { return o[k]; } function f(o, k) { return k in o; } var o = Object.create(null), r = 0; o.a = 1; for (var i = 0; i < 60; i++) { g(o, "a"); r += (f(o, "a") ? 1 : 0) + (f(o, "toString") ? 10 : 0); } r`, `60`, 0},
		{"array", `function f(o, k) { return k in o; } var a = [1, 2], r = 0; a.foo = 1; for (var i = 0; i < 60; i++) r += (f(a, "length") ? 1 : 0) + (f(a, "foo") ? 10 : 0) + (f(a, "push") ? 100 : 0); r`, `6660`, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			if got := runGetPropProgram(t, p, false); got != c.want {
				t.Fatalf("bytecode %q, want %q", got, c.want)
			}
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpIn {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != c.want {
				t.Fatalf("native %q, want %q", got, c.want)
			}
			if c.handoffs >= 0 && n > c.handoffs {
				t.Fatalf("%d IN handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
