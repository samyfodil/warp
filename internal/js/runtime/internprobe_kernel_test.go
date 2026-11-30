//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestComputedNameRead: obj[s] for a string s built at run time reads through the name's interned
// cell, found in the intern table, or as no object's property when the table lacks it; a name that
// could be a canonical numeric string hands off.
func TestComputedNameRead(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"built names", `var o = {alpha: 1, beta: 2, gamma: 3}; var parts = ["al", "be", "gam"], tails = ["pha", "ta", "ma"]; function f(o, k) { return o[k]; }
			var r = 0; for (var i = 0; i < 50; i++) r += f(o, parts[i % 3].concat(tails[i % 3])); r`, 0},
		{"length and proto", `var a = [1, 2, 3]; function f(o, k) { return o[k]; } var r = ""; for (var i = 0; i < 50; i++) r = f(a, "len".concat("gth")) + typeof f(a, "pu".concat("sh")) + typeof f({}, "toStr".concat("ing")); r`, 0},
		{"absent", `function f(o, k) { return o[k]; } var r = 0; for (var i = 0; i < 50; i++) r += f({x: 1}, "zz".concat(String.fromCharCode(97 + i % 20), "q")) === undefined ? 1 : 0; r`, 0},
		{"numeric looking", `var a = [7, 8, 9]; function f(o, k) { return o[k]; } var r = 0; for (var i = 0; i < 50; i++) r += f(a, "1".concat("")) + (f(a, "-".concat("0")) === undefined ? 1 : 0); r`, 100},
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
