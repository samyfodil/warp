//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestTypedArrayGetters: byteLength, byteOffset and buffer read as the bytecode tier reads them, from
// the view's slots under the getter protector; a shadowed getter, a detached buffer's view (0) and a
// resizable buffer's view (handed off) give the bytecode tier's answers.
func TestTypedArrayGetters(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"every kind", `var ks = [Int8Array, Uint8Array, Uint8ClampedArray, Int16Array, Uint16Array, Int32Array, Uint32Array, Float32Array, Float64Array, BigInt64Array, BigUint64Array];
			var bs = ks.map(() => new ArrayBuffer(64)), vs = ks.map((K, j) => new K(bs[j], 8, 3));
			function f(v, b) { return v.byteLength * 100 + v.byteOffset + (v.buffer === b ? 0.5 : 0); }
			var r = 0; for (var i = 0; i < 50; i++) r += f(vs[i % vs.length], bs[i % vs.length]); r`, 0},
		{"subarray", `var u = new Uint16Array(32).subarray(4, 9); function f(v) { return [v.byteLength, v.byteOffset, v.length].join(); } var r = ""; for (var i = 0; i < 50; i++) r = f(u); r`, 0},
		{"detached", `var b = new ArrayBuffer(16), u = new Uint32Array(b, 4, 2); b.transfer(); function f(v) { return v.byteLength + v.byteOffset + v.length; } var r = 0; for (var i = 0; i < 50; i++) r += f(u); r`, 0},
		{"resizable", `var b = new ArrayBuffer(16, {maxByteLength: 64}), u = new Uint8Array(b, 2, 4); function f(v) { return v.byteLength + v.byteOffset; } var r = 0; for (var i = 0; i < 50; i++) r += f(u); r`, 100},
		{"own shadow", `var u = new Uint8Array(8); Object.defineProperty(u, "byteLength", {value: 99}); function f(v) { return v.byteLength; } var r = 0; for (var i = 0; i < 50; i++) r += f(u); r`, 0},
		{"kind prototype shadow", `Object.defineProperty(Float32Array.prototype, "byteOffset", {get() { return 7; }}); var u = new Float32Array(4); function f(v) { return v.byteOffset; } var r = 0; for (var i = 0; i < 50; i++) r += f(u); r`, 50},
		{"getter redefined", `var TA = Object.getPrototypeOf(Int8Array.prototype); Object.defineProperty(TA, "buffer", {get() { return 5; }}); var u = new Int8Array(4); function f(v) { return v.buffer; } var r = 0; for (var i = 0; i < 50; i++) r += f(u); r`, 50},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpGetProp {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d GETPROP handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
