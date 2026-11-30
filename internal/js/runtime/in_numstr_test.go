//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestInCanonicalNumeric: `key in obj` of an interned canonical numeric string walks a plain object in
// machine code, and answers what node answers for arrays, typed arrays, string objects, arguments and
// for-in over index keys.
func TestInCanonicalNumeric(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		handoffs        int
	}{
		{"plain object", `function f(o, k) { return k in o; } var o = {}; o["5"] = 1; o["-0"] = 2; o["1.5"] = 3; var r = 0; for (var i = 0; i < 60; i++) r += (f(o, "5") ? 1 : 0) + (f(o, "-0") ? 10 : 0) + (f(o, "1.5") ? 100 : 0) + (f(o, "9") ? 1000 : 0); r`, `6660`, 0},
		{"array", `function f(o, k) { return k in o; } var a = [1, , 3], r = 0; for (var i = 0; i < 60; i++) r += (f(a, "0") ? 1 : 0) + (f(a, "1") ? 10 : 0) + (f(a, "5") ? 100 : 0); r`, `60`, -1},
		{"array prototype", `function f(o, k) { return k in o; } var o = Object.create([1, 2]), r = 0; for (var i = 0; i < 60; i++) r += (f(o, "1") ? 1 : 0) + (f(o, "2") ? 10 : 0); r`, `60`, -1},
		{"typed array prototype", `function f(o, k) { return k in o; } var o = Object.create(new Uint8Array(4)), r = 0; for (var i = 0; i < 60; i++) r += (f(o, "3") ? 1 : 0) + (f(o, "4") ? 10 : 0) + (f(o, "-0") ? 100 : 0); r`, `60`, -1},
		{"string object", `function f(o, k) { return k in o; } var s = new String("ab"), r = 0; for (var i = 0; i < 60; i++) r += (f(s, "1") ? 1 : 0) + (f(s, "2") ? 10 : 0); r`, `60`, -1},
		{"arguments", `function f(o, k) { return k in o; } function g() { return arguments; } var a = g(4, 5), r = 0; for (var i = 0; i < 60; i++) r += (f(a, "1") ? 1 : 0) + (f(a, "2") ? 10 : 0); r`, `60`, -1},
		{"for-in over index keys", `function run() { var o = {2: "b", 1: "a", x: "c"}, r = ""; for (var k in o) { if (k === "1") delete o["2"]; r += k + o[k]; } return r; } var r = ""; for (var i = 0; i < 60; i++) r = run(); r`, `1axc`, -1},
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
