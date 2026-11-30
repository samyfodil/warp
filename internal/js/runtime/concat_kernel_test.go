//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestConcatKernel: string + string in machine code gives the bytecode tier's strings: small ASCII
// joins as flat copies, large ones as ropes, the rest (a non-ASCII seam) handed off.
func TestConcatKernel(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"small ascii", `var ks = []; for (var i = 0; i < 10; i++) ks.push(String(i)); function f(a, b) { return a + b; }
			var r = ""; for (var i = 0; i < 50; i++) { var s = f(ks[i % 10], "-v"); r = s + "|" + (s === ks[i % 10].concat("-v")); } r`, 50},
		{"empty sides", `function f(a, b) { return a + b; } var r = 0; for (var i = 0; i < 50; i++) r += f("", "ab").length + f("cd", "").length; r`, 0},
		{"ropes", `var ks = []; for (var i = 0; i < 10; i++) ks.push("chunk" + i + ";"); function f(a, b) { return a + b; }
			var s = ""; for (var i = 0; i < 200; i++) s = f(s, ks[i % 10]); s.length + ":" + s.slice(100, 140) + s.charCodeAt(5)`, 12}, // the keys' "chunk" + i
		{"builder then compare", `var ks = []; for (var i = 0; i < 10; i++) ks.push(String(i)); function f(a, b) { return a + b; }
			var r = 0; for (var i = 0; i < 50; i++) { var s = f(f("abcdefghijklmnop", "qrstuvwxyz012345"), ks[i % 10]); r += (s === "abcdefghijklmnopqrstuvwxyz012345".concat(ks[i % 10])) ? 1 : 0; } r`, 0},
		{"non-ascii", `function f(a, b) { return a + b; } var r = ""; for (var i = 0; i < 50; i++) r = f("é", "x") + f("\uD834", "\uDF06"); r + (f("\uD834", "\uDF06") === "\u{1D306}")`, 152}, // every join here has a non-ASCII side
		{"many", `var ks = []; for (var i = 0; i < 10; i++) ks.push(String(i)); function f(a, b) { return a + b; } var keep = []; for (var i = 0; i < 30000; i++) keep.push(f(ks[i % 10], "y")); keep.length + keep[29999]`, 400},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpAdd {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d ADD handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
