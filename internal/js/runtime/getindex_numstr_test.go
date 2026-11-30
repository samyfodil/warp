//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestGetIndexCanonicalNumeric: an index read of an interned canonical numeric string walks as a
// property read of a plain object (its entry named by the string) in machine code, and reads what node
// reads off arrays, typed arrays, string objects, arguments, functions, getters and prototypes that
// gain the index.
func TestGetIndexCanonicalNumeric(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		handoffs        int
	}{
		{"plain object", `function f(o, k) { return o[k]; } var o = {}; o["5"] = 1; o["-0"] = 2; o["1.5"] = 3; o["Infinity"] = 4; o["NaN"] = 5; var r = 0; for (var i = 0; i < 60; i++) r += f(o, "5") + f(o, "-0") + f(o, "1.5") + f(o, "Infinity") + f(o, "NaN") + (f(o, "9") === undefined ? 100 : 0); r`, `6900`, 0},
		{"array prototype", `function f(o, k) { return o[k]; } var o = Object.create([0, 1, 2, 3, 4, 5, 6]), r = 0; for (var i = 0; i < 60; i++) r += f(o, "5") + (f(o, "9") === undefined ? 100 : 0); r`, `6300`, -1},
		{"array receiver", `function f(o, k) { return o[k]; } var a = [7, 8, 9], r = 0; for (var i = 0; i < 60; i++) r += f(a, "1") + (f(a, "5") === undefined ? 100 : 0); r`, `6480`, -1},
		{"typed array prototype", `function f(o, k) { return o[k]; } var o = Object.create(new Uint8Array([3, 4, 5, 6])), r = 0; for (var i = 0; i < 60; i++) r += f(o, "3"); r`, `360`, -1},
		{"string object", `function f(o, k) { return o[k]; } var s = new String("abc"), r = ""; for (var i = 0; i < 60; i++) r = f(s, "1") + f(s, "2"); r`, `bc`, -1},
		{"arguments", `function f(o, k) { return o[k]; } function g() { return arguments; } var a = g(4, 5, 6), r = 0; for (var i = 0; i < 60; i++) r += f(a, "2"); r`, `360`, -1},
		{"function", `function f(o, k) { return o[k]; } function g() {} g["7"] = 3; var r = 0; for (var i = 0; i < 60; i++) r += f(g, "7"); r`, `180`, -1},
		{"getter at an index", `function f(o, k) { return o[k]; } var o = {get 3() { return 9; }}, r = 0; for (var i = 0; i < 60; i++) r += f(o, "3"); r`, `540`, -1},
		{"prototype gains an element", `function f(o, k) { return o[k]; } var p = {}, o = Object.create(p), r = 0; for (var i = 0; i < 60; i++) { if (i == 30) p["2"] = 50; var x = f(o, "2"); r += x === undefined ? 1 : x; } r`, `1530`, -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			if got := runGetPropProgram(t, p, false); got != c.want {
				t.Fatalf("bytecode %q, want %q", got, c.want)
			}
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpGetIndex {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != c.want {
				t.Fatalf("native %q, want %q", got, c.want)
			}
			if c.handoffs >= 0 && n > c.handoffs {
				t.Fatalf("%d GETINDEX handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
