//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestGetIndexWalk: the index reads the kernel answers read what the bytecode tier reads, and never
// hand the read to it; the reads it does not answer still read the same.
func TestGetIndexWalk(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int // GETINDEX handoffs allowed over the run (an absent element's first, which learns the chain)
	}{
		{"array element", `function f(a, i) { return a[i]; } var a = [1, "x", {}, 4.5], r = ""; for (var i = 0; i < 40; i++) r += typeof f(a, i % 4); r`, 0},
		{"array out of bounds", `function f(a, i) { return a[i]; } var r = 0; for (var i = 0; i < 40; i++) r += f([1, 2], 5) === undefined ? 1 : 0; r`, 1},
		{"array hole", `function f(a, i) { return a[i]; } var a = [1, , 3], r = 0; for (var i = 0; i < 40; i++) r += f(a, 1) === undefined ? 1 : 0; r`, 1},
		{"inherited index", `Array.prototype[7] = "p"; function f(a, i) { return a[i]; } var r = ""; for (var i = 0; i < 40; i++) r = f([1], 7); r`, 40},
		{"double array", `function f(a, i) { return a[i]; } var a = [1.5, 2.5, 3.5], r = 0; for (var i = 0; i < 40; i++) r += f(a, i % 3); r`, 0},
		{"uint8 view", `function f(t, i) { return t[i]; } var t = new Uint8Array([1, 200, 3]), r = 0; for (var i = 0; i < 40; i++) r += f(t, i % 3); r`, 0},
		{"int16 view", `function f(t, i) { return t[i]; } var t = new Int16Array([-5, 300]), r = 0; for (var i = 0; i < 40; i++) r += f(t, i % 2); r`, 0},
		{"uint32 view", `function f(t, i) { return t[i]; } var t = new Uint32Array([4000000000, 1]), r = 0; for (var i = 0; i < 40; i++) r += f(t, i % 2); r`, 0},
		{"float32 view", `function f(t, i) { return t[i]; } var t = new Float32Array([1.25, -2.5]), r = 0; for (var i = 0; i < 40; i++) r += f(t, i % 2); r`, 0},
		{"float64 view", `function f(t, i) { return t[i]; } var t = new Float64Array([0.1, 0.2]), r = 0; for (var i = 0; i < 40; i++) r += f(t, i % 2); r`, 0},
		{"view out of bounds", `function f(t, i) { return t[i]; } var t = new Uint8Array(2), r = 0; for (var i = 0; i < 40; i++) r += f(t, 9) === undefined ? 1 : 0; r`, 0},
		{"view of an offset", `function f(t, i) { return t[i]; } var b = new Uint8Array([9, 8, 7, 6]).buffer, t = new Uint8Array(b, 2), r = 0; for (var i = 0; i < 40; i++) r += f(t, i % 2); r`, 0},
		{"detached view", `function f(t, i) { return t[i]; } var t = new Uint8Array(4); structuredClone(t.buffer, {transfer: [t.buffer]}); var r = 0; for (var i = 0; i < 40; i++) r += f(t, 1) === undefined ? 1 : 0; r`, 0},
		{"string char", `function f(s, i) { return s[i]; } var r = ""; for (var i = 0; i < 40; i++) r += f("abc" + i, 1); r`, 0},
		{"string past its length", `function f(s, i) { return s[i]; } var r = 0; for (var i = 0; i < 40; i++) r += (f("abc", i) === undefined) + (f("", i) === undefined); r`, 0},
		{"non-ASCII string past its length", `function f(s, i) { return s[i]; } var r = ""; for (var i = 0; i < 40; i++) r += f("é€" + i, i % 8); r`, 40},
		{"index on String.prototype", `String.prototype[5] = "p"; function f(s, i) { return s[i]; } var r = ""; for (var i = 0; i < 40; i++) r += f("abc", i % 8); r`, 40},
		{"index on Object.prototype later", `function f(s, i) { return s[i]; } var r = "";
			for (var i = 0; i < 40; i++) { if (i == 20) Object.prototype[6] = "q"; r += f("abc", i % 8); } r`, 20},
		{"symbol key", `var k = Symbol("k"); function f(o, k) { return o[k]; } var o = {[k]: 3}, r = 0; for (var i = 0; i < 40; i++) r += f(o, k); r`, 0},
		{"string key", `function f(o, k) { return o[k]; } var o = {alpha: 1, beta: 2}, ks = Object.keys(o), r = 0; for (var i = 0; i < 40; i++) r += f(o, ks[i % 2]); r`, 0},
		{"string key length", `function f(o, k) { return o[k]; } var ks = Object.keys({length: 0}), r = 0; for (var i = 0; i < 40; i++) r += f([1, 2, 3], ks[0]); r`, 0},
		{"inherited string key", `function f(o, k) { return o[k]; } var ks = Object.keys({push: 0}), r = 0; for (var i = 0; i < 40; i++) r += f([], ks[0]) === Array.prototype.push ? 1 : 0; r`, 0},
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
