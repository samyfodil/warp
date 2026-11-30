package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// %TypedArray%.prototype.set from a typed array of the same element type copies the bytes as they
// are: into an offset, across an overlap in one buffer in both directions, between views at byte
// offsets, for floats with NaN payloads and for BigInt elements. A source of another element type
// still converts each element, and a source that does not fit throws. slice copies the same way, and
// indexOf over bytes finds a value from its start, never a fraction, an out-of-range number, NaN or a
// string.
func TestTypedArraySetSameType(t *testing.T) {
	const src = `
const out = [];
const a = new Uint8Array([1, 2, 3, 4, 5, 6, 7, 8]);
a.set(new Uint8Array([9, 10]), 3); out.push(a.join());
const b = new Uint8Array([1, 2, 3, 4, 5, 6, 7, 8]);
b.set(b.subarray(0, 5), 2); out.push(b.join());
const c = new Uint8Array([1, 2, 3, 4, 5, 6, 7, 8]);
c.set(c.subarray(3, 8), 0); out.push(c.join());
const buf = new ArrayBuffer(16), u16 = new Uint16Array(buf, 2, 4), s16 = new Uint16Array([0xffff, 1, 0x8000]);
u16.set(s16, 1); out.push(Array.from(new Uint8Array(buf)).join());
const f = new Float64Array(2), nan = new Float64Array([NaN, -0]);
f.set(nan); out.push(Object.is(f[1], -0), Number.isNaN(f[0]));
const big = new BigInt64Array(2); big.set(new BigInt64Array([-5n, 7n])); out.push(big.join());
const conv = new Uint8Array(3); conv.set(new Float32Array([1.7, -1, 300])); out.push(conv.join());
const clamp = new Uint8ClampedArray(2); clamp.set(new Int16Array([-4, 400])); out.push(clamp.join());
try { new Uint8Array(2).set(new Uint8Array(3)); out.push("no"); } catch (e) { out.push(e.constructor.name); }
const sl = new Uint16Array([1, 2, 300, 4]); out.push(sl.slice(1, 3).join(), new Float32Array([1.5, 2.5]).slice(-1).join());
const bytes = new Uint8Array([5, 0, 7, 255, 7]), i8 = new Int8Array([3, -1, -128]);
out.push(bytes.indexOf(7), bytes.indexOf(7, 3), bytes.indexOf(7, -1), bytes.indexOf(255), bytes.indexOf(256), bytes.indexOf(7.5),
  bytes.indexOf(NaN), bytes.indexOf("7"), bytes.indexOf(-0), i8.indexOf(-1), i8.indexOf(255), i8.indexOf(-128));
out.join("|")`
	p := compileProgram(t, src)
	v := New(mem.New(1<<24, 1<<18))
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	r, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	want := "1,2,3,9,10,6,7,8|1,2,1,2,3,4,5,8|4,5,6,7,8,6,7,8|0,0,0,0,255,255,1,0,0,128,0,0,0,0,0,0|true|true|-5,7|1,255,44|0,255|RangeError" +
		"|2,300|2.5|2|4|4|3|-1|-1|-1|-1|1|1|-1|2"
	if got := v.ToString(r); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
