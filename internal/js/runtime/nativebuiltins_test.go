//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestNativeCharCodeAt: s.charCodeAt(i) from machine code answers what the bytecode tier answers, and
// String.prototype.charCodeAt's kernel answers it without handing the call off, except for what the
// kernel leaves to the Go builtin (a non-ASCII string, a position to coerce, a boxed string).
func TestNativeCharCodeAt(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"ascii", `function f(s, i) { return s.charCodeAt(i); } var r = 0; for (var i = 0; i < 50; i++) r += f("hello world" + i, i % 12); r`, 0},
		{"out of range", `function f(s, i) { return s.charCodeAt(i); } var r = ""; for (var i = 0; i < 50; i++) r += f("abc", i - 2) + ","; r`, 0},
		{"fraction nan none", `function f(s, i) { return s.charCodeAt(i); } function g(s) { return s.charCodeAt(); }
			var r = ""; for (var i = 0; i < 50; i++) r += f("xyz", 1.7) + f("xyz", -0.5) + f("xyz", NaN) + f("xyz", Infinity) + g("q" + i) + ","; r`, 0},
		{"undefined position", `function f(s) { return s.charCodeAt(undefined); } var r = 0; for (var i = 0; i < 50; i++) r += f("m" + i); r`, 0},
		{"flattened rope", `var a = "a".repeat(30), b = "b".repeat(30), s = a + b; function f(s, i) { return s.charCodeAt(i); }
			var r = 0; for (var i = 0; i < 50; i++) r += f(s, i); r`, 3}, // two repeat calls, the flatten
		{"non-ascii", `function f(s, i) { return s.charCodeAt(i); } var r = 0; for (var i = 0; i < 50; i++) r += f("hé😀" + i, i % 4); r`, 50},
		{"string position", `function f(s, i) { return s.charCodeAt(i); } var r = 0; for (var i = 0; i < 50; i++) r += f("hello", "1"); r`, 50},
		{"boxed", `function f(s, i) { return s.charCodeAt(i); } var r = 0; var o = new String("abc"); for (var i = 0; i < 50; i++) r += f(o, 1); r`, 50},
		{"patched", `String.prototype.charCodeAt = function (i) { "use strict"; return this.length + i; }; function f(s, i) { return s.charCodeAt(i); }
			var r = 0; for (var i = 0; i < 50; i++) r += f("abc", 1); r`, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpStrCharCodeAt || op == bytecode.OpCall || op == bytecode.OpMethodGuard || op == bytecode.OpGetProp {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
