package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestDataViewGettersAndF16round: DataView's buffer, byteLength and byteOffset, and Math.f16round,
// warmed so machine code calls their kernels: fixed and length-tracking views over a buffer resized
// under them, views past the end, detached buffers (also under views at offset 0 that a zero length
// would not show), a shared one (whose length is Go's), a foreign receiver, and float16 rounding at
// the overflow, subnormal and tie edges. The want is what node v26.0.0 prints.
func TestDataViewGettersAndF16round(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"dataview getters and f16round", `(function(){
var out = [];
function err(f) { try { return f(); } catch (e) { return e.constructor.name + ": " + e.message; } }
var d = new DataView(new ArrayBuffer(16), 4, 6), s = 0;
for (var i = 0; i < 300; i++) s += d.byteLength + d.byteOffset + d.buffer.byteLength;
out.push(s);
var rab = new ArrayBuffer(8, {maxByteLength: 16}), t = new DataView(rab, 2), f = new DataView(rab, 2, 4);
for (var i = 0; i < 300; i++) { rab.resize(4 + (i % 9)); s += t.byteLength + t.byteOffset; }
out.push(s, t.byteLength);
rab.resize(5); out.push(err(function () { return f.byteLength; }), err(function () { return f.byteOffset; }), t.byteLength);
rab.resize(1); out.push(err(function () { return t.byteLength; }), err(function () { return t.byteOffset; }));
var b = new ArrayBuffer(8), g = new DataView(b, 1); b.transfer();
out.push(err(function () { return g.byteLength; }), err(function () { return g.byteOffset; }), g.buffer === b);
var rb = new ArrayBuffer(8, {maxByteLength: 16}), td = new DataView(rb), zb = new ArrayBuffer(8), zd = new DataView(zb, 0, 0); rb.transfer(); zb.transfer();
for (var i = 0; i < 300; i++) { s += err(function () { return td.byteLength; }).length + err(function () { return zd.byteOffset; }).length; }
out.push(s, err(function () { return td.byteLength; }), err(function () { return zd.byteLength; }));
var sab = new DataView(new SharedArrayBuffer(8, {maxByteLength: 16}), 3); out.push(sab.byteLength, sab.byteOffset);
var get = Object.getOwnPropertyDescriptor(DataView.prototype, "byteLength").get;
out.push(err(function () { return get.call(new Uint8Array(2)); }).split(":")[0]);
var h = 0; for (var i = 0; i < 300; i++) h += Math.f16round(i * 200.37) + Math.f16round(i * 1e-7);
out.push(h, Math.f16round(65520), Math.f16round(65519.99), Math.f16round(2.9802322387695313e-8), Math.f16round(1.00048828125), Object.is(Math.f16round(-1e-9), -0), Math.f16round(NaN), Math.f16round({valueOf: function () { return 0.1; }}));
return out.join("|");
})()`,
		`7800|10191|4|TypeError: Cannot perform get DataView.prototype.byteLength on a detached or out-of-bounds ArrayBuffer|TypeError: Cannot perform get DataView.prototype.byteOffset on a detached or out-of-bounds ArrayBuffer|3|TypeError: Cannot perform get DataView.prototype.byteLength on a detached or out-of-bounds ArrayBuffer|TypeError: Cannot perform get DataView.prototype.byteOffset on a detached or out-of-bounds ArrayBuffer|TypeError: Cannot perform get DataView.prototype.byteLength on a detached or out-of-bounds ArrayBuffer|TypeError: Cannot perform get DataView.prototype.byteOffset on a detached or out-of-bounds ArrayBuffer|true|71391|TypeError: Cannot perform get DataView.prototype.byteLength on a detached or out-of-bounds ArrayBuffer|TypeError: Cannot perform get DataView.prototype.byteLength on a detached or out-of-bounds ArrayBuffer|5|3|TypeError|8986558.629485011|Infinity|65504|0|1|true|NaN|0.0999755859375`}})
}

// A DataView getter read in machine code runs the getter's kernel and hands nothing to the bytecode
// tier.
func TestDataViewGetterReadsStayNative(t *testing.T) {
	src := `var out = ""; function f(d, e) { var n = 0; for (var i = 0; i < 50; i++) n += d.byteLength + d.byteOffset + e.byteLength + (d.buffer === e.buffer ? 1 : 0); return n; }
		var ab = new ArrayBuffer(16, { maxByteLength: 32 });
		for (let i = 0; i < 3; i++) out = String(f(new DataView(ab, 4, 8), new DataView(ab, 2)));`
	if got := runToOut(t, src, false); got != "1350" {
		t.Fatalf("bytecode %q", got)
	}
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpGetProp {
			n++
		}
	}
	got := runToOut(t, src, true)
	ZZBaselineStepHook = nil
	if got != "1350" {
		t.Fatalf("native %q", got)
	}
	if n != 0 {
		t.Fatalf("%d property reads handed off", n)
	}
}
