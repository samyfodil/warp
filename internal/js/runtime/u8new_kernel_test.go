//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
)

// TestUint8ArrayNewKernel: new Uint8Array(buffer[, byteOffset[, length]]) born in machine code
// (handU8New), and new Uint8Array(n) over a new zeroed ArrayBuffer, give what the bytecode tier
// gives, and node: the view's length, offset, byte length,
// buffer and prototype, writes aliased through views of one buffer, an offset at the end, the
// RangeErrors of an offset or a length past the end and of a negative one, offsets and lengths that
// are not plain indexes, a detached, a resizable and a shared buffer, a subclass, and views that
// outlive their loop through collections. The `want` is what node v26.0.0 prints; constructs bounds
// the constructs a case hands off (views': its ArrayBuffers; -1: it constructs what the kernel does
// not throughout). Each collection adds up to three: the one that finds it due, and before it the one
// at the end of a swept block and the one just short of the trigger.
func TestUint8ArrayNewKernel(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		constructs      int
	}{
		{"views", `var out = ""; function f() { const b = new ArrayBuffer(8); const vs = [new Uint8Array(b), new Uint8Array(b, 2), new Uint8Array(b, 2, 3), new Uint8Array(b, undefined, 4), new Uint8Array(b, 8), new Uint8Array(b, 0, undefined)];
				vs[2][0] = 7; vs[0][7] = 9; return vs.map(v => [v.length, v.byteOffset, v.byteLength, v.buffer === b, Object.getPrototypeOf(v) === Uint8Array.prototype, v instanceof Uint8Array, v[0], v[v.length - 1]].join()).join(";"); }
			for (var i = 0; i < 3; i++) out = f();`,
			"8,0,8,true,true,true,0,9;6,2,6,true,true,true,7,9;3,2,3,true,true,true,7,0;4,0,4,true,true,true,0,0;0,8,0,true,true,true,,;8,0,8,true,true,true,0,9", 3},
		{"handed off", `var out = ""; class B extends Uint8Array {} function f() { const b = new ArrayBuffer(8); const r = [];
				for (const a of [[9], [2, 7], [-1], [1.5], ["2"], [2, "3"], [2, -1]]) { try { const v = new Uint8Array(b, ...a); r.push(v.byteOffset + ":" + v.length); } catch (e) { r.push(e.constructor.name); } }
				const d = new ArrayBuffer(4); d.transfer(); try { new Uint8Array(d); } catch (e) { r.push(e.constructor.name); }
				const rz = new ArrayBuffer(4, {maxByteLength: 8}); const t = new Uint8Array(rz); rz.resize(6); r.push(t.length);
				const s = new Uint8Array(new SharedArrayBuffer(4), 1); r.push(s.length); const sub = new B(b, 1, 2); r.push(sub.length, sub instanceof B);
				r.push(new Uint8Array(3).length, new Uint8Array([1, 2]).length); return r.join(); } for (var i = 0; i < 3; i++) out = f();`,
			"RangeError,RangeError,RangeError,1:7,2:6,2:3,RangeError,TypeError,6,3,2,true,3,2", -1},
		{"outlive", `var out = 0; function f() { const b = new ArrayBuffer(64); const vs = []; for (let i = 0; i < 2000; i++) { const v = new Uint8Array(b, i % 60, 4); v[0] = i & 255; vs.push(v); }
				let s = 0; for (const v of vs) s += v[0] + v.byteOffset + v.length; return s; } for (var i = 0; i < 10; i++) out += f();`,
			"4220000", 40},
		{"length", `var out = ""; function f(n) { let z = 0; for (let i = 0; i < 20000; i++) { const v = new Uint8Array(i % 70); for (let j = 0; j < v.length; j++) z += v[j]; v.fill(255); }
				const a = new Uint8Array(5), b = new Uint8Array(n), c = new Uint8Array(-0), d = new Uint8Array(65536); a[4] = 300;
				return [z, a.length, a.byteLength, a.byteOffset, a[4], a.buffer.byteLength, a.buffer instanceof ArrayBuffer, Object.getPrototypeOf(a.buffer) === ArrayBuffer.prototype,
					Object.getPrototypeOf(a) === Uint8Array.prototype, b.length, c.length, d.length, d[65535], a.buffer.resizable, a.buffer.maxByteLength, a.buffer !== b.buffer].join(); }
			for (var i = 0; i < 3; i++) out = f(7);`,
			"0,5,5,0,44,5,true,true,true,7,0,65536,0,false,5,true", 30},
		{"length handed off", `var out = ""; class B extends Uint8Array {} function f() { const r = [];
				for (const n of [65537, -1, 1.5, "3", NaN, 2 ** 53]) { try { r.push(new Uint8Array(n).length); } catch (e) { r.push(e.constructor.name); } }
				const s = new B(4); r.push(s.length, s instanceof B, Object.getPrototypeOf(s.buffer) === ArrayBuffer.prototype); return r.join(); } for (var i = 0; i < 3; i++) out = f();`,
			"65537,RangeError,1,3,0,RangeError,4,true,true", -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := runToOut(t, c.src, false); got != c.want {
				t.Fatalf("bytecode %q\nnode %q", got, c.want)
			}
			got, n, gcs := runCounted(t, c.src, bytecode.OpConstruct)
			if got != c.want {
				t.Fatalf("native %q\nnode %q", got, c.want)
			}
			if c.constructs >= 0 && n > c.constructs+3*gcs && boundsHold() {
				t.Fatalf("%d constructs handed off in %d collections, want at most %d", n, gcs, c.constructs+3*gcs)
			}
		})
	}
}

// runCounted is runToOut on machine code, with the instructions of op handed to Go and the collections.
func runCounted(t *testing.T, src string, op bytecode.Op) (out string, handoffs, collections int) {
	t.Helper()
	v := New(mem.New(1<<24, 1<<18), boolOpt(true)...)
	v.SetGCObserver(func(start bool, _ GCType) {
		if start {
			collections++
		}
	})
	ZZBaselineStepHook = func(o bytecode.Op) {
		if o == op {
			handoffs++
		}
	}
	defer func() { ZZBaselineStepHook = nil }()
	out = runOutOn(t, v, src)
	return out, handoffs, collections
}
