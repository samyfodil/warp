//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestTypedArrayStores: ta[i] = n converts as the bytecode tier converts, for every kind the kernel
// takes; an index past the length and a detached buffer write nothing.
func TestTypedArrayStores(t *testing.T) {
	vals := `[0, 1, -1, 1.5, 2.5, -2.5, 255.5, 256, -129, 65535.9, 1e10, -1e10, 4294967297, NaN, Infinity, -0, 0.49999999999999994, 3.4e39]`
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"every kind", `var vs = ` + vals + `; var ks = [Int8Array, Uint8Array, Uint8ClampedArray, Int16Array, Uint16Array, Int32Array, Uint32Array, Float32Array, Float64Array];
			function f(t, i, v) { t[i] = v; } var out = [];
			for (var k = 0; k < ks.length; k++) { var t = new ks[k](vs.length); for (var i = 0; i < vs.length; i++) f(t, i, vs[i]); out.push(Array.from(t).join()); } out.join("|")`, 18},
		{"past the end", `function f(t, i, v) { t[i] = v; } var t = new Uint8Array(4); for (var i = 0; i < 50; i++) f(t, i % 8, i); Array.from(t).join() + t.length`, 0},
		{"detached", `function f(t, i, v) { t[i] = v; } var b = new ArrayBuffer(8), t = new Uint8Array(b); b.transfer(); for (var i = 0; i < 50; i++) f(t, 1, i); t.length + ":" + t[1]`, 0},
		{"subarray offset", `function f(t, i, v) { t[i] = v; } var base = new Uint16Array(10), t = base.subarray(3, 7); for (var i = 0; i < 50; i++) f(t, i % 4, i * 1000); Array.from(base).join()`, 0},
		{"bigint handoff", `function f(t, i, v) { t[i] = v; } var t = new BigInt64Array(2); for (var i = 0; i < 10; i++) f(t, 0, BigInt(i)); String(t[0])`, 10},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpSetIndex {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d SETINDEX handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
