package runtime

import (
	"math"
	"strconv"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestExternalArrayBufferLowered: a lowered loop reading and writing a typed array over an external
// buffer reads and writes the embedder's bytes on every tier — the inline arms, which address bytes
// in the arena cell, must leave such a buffer to the service.
func TestExternalArrayBufferLowered(t *testing.T) {
	const src = `
		const u = new Uint8Array(ab);
		let sum = 0;
		for (let k = 0; k < 300; k++) {
			for (let i = 0; i < u.length; i++) { u[i] = (u[i] + 1) & 255; sum += u[i]; }
		}
		sum`
	p := compileProgram(t, src)
	run := func(opts ...Option) (float64, []byte, bool) {
		data := []byte{1, 2, 3, 4, 5, 6, 7, 8}
		v := New(mem.New(1<<24, 1<<18), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		ab, err := v.NewExternalArrayBuffer(data)
		if err != nil {
			t.Fatal(err)
		}
		if err := v.DefineGlobal("ab", ab); err != nil {
			t.Fatal(err)
		}
		r, err := v.Run()
		if err != nil {
			t.Fatalf("run (%v): %v", opts, err)
		}
		return math.Float64frombits(r.Payload), data, v.lastRanNative
	}
	bc, bcData, _ := run()
	nat, natData, ranNative := run(WithNative())
	if !ranNative {
		t.Fatal("the loop did not run native")
	}
	if bc != nat || string(bcData) != string(natData) {
		t.Fatalf("bytecode sum %v bytes %v, native sum %v bytes %v", bc, bcData, nat, natData)
	}
	if natData[0] != byte((1+300)%256) {
		t.Fatalf("the embedder's bytes are %v", natData)
	}
}

// TestTypedArrayKernelsExternal: every typed array method that reads or writes elements answers the
// same over an external buffer as over one in the arena, and writes the host's bytes: the
// kernels address elements in the arena cell, so they must leave a view of such a buffer to Go.
func TestTypedArrayKernelsExternal(t *testing.T) {
	const src = `
var ops = [
  function (b) { return new Uint8Array(b).copyWithin(3, 10, 40).length; },
  function (b) { return new Uint8Array(b, 8).copyWithin(0, 1).length; },
  function (b) { return new Uint8Array(b).copyWithin(10, 0, 30).length; },
  function (b) { return new Uint16Array(b).fill(0xabcd, 2, 9).length; },
  function (b) { return new Uint8Array(b).reverse()[0]; },
  function (b) { new Uint8Array(b).set([9, 8, 7], 5); },
  function (b) { new Uint8Array(b).set(new Uint8Array(b, 0, 16), 20); },
  function (b) { new Uint8Array(b).set(new Uint8Array([1, 2, 3]), 30); },
  function (b) { var d = new Uint8Array(16); d.set(new Uint8Array(b, 4, 16)); return d.join(); },
  function (b) { return new Uint8Array(b).sort()[0]; },
  function (b) { return new Int8Array(b).toSorted().join(); },
  function (b) { return new Float64Array(b).sort().length; },
  function (b) { return new Uint8Array(b).toReversed().join(); },
  function (b) { return new Uint8Array(b).with(3, 99).join(); },
  function (b) { return new Uint8Array(b).slice(5, 20).join(); },
  function (b) { var u = new Uint8Array(b); return [u.at(-3), u.at(2)].join(); },
  function (b) { var u = new Uint8Array(b), x = u[10]; return [u.includes(x), u.indexOf(x), u.lastIndexOf(x), u.includes(256), u.indexOf(x, 11)].join(); },
  function (b) { return new Uint8Array(b).join('-'); },
  function (b) { return new Uint8Array(b).map(function (x) { return x + 1; }).join(); },
  function (b) { return new Uint8Array(b).filter(function (x) { return x & 1; }).join(); },
  function (b) { var s = 0; new Uint8Array(b).forEach(function (x, i) { s += x * i; }); return s; },
  function (b) { return new Uint8Array(b).reduce(function (a, x) { return a + x; }, 0); },
  function (b) { var u = new Uint8Array(b); return [u.find(function (x) { return x > 200; }), u.findLastIndex(function (x) { return x < 9; }), u.some(function (x) { return x === 0; }), u.every(function (x) { return x < 256; })].join(); },
  function (b) { var i = new Int32Array(b); return [Atomics.add(i, 2, 5), Atomics.load(i, 2), Atomics.store(i, 3, 7), Atomics.exchange(i, 4, 1), Atomics.compareExchange(i, 5, 0, 3)].join(); },
  function (b) { var u = new Uint8Array(b); return u.toHex() + ' ' + u.toBase64(); },
  function (b) { var u = new Uint8Array(b); return JSON.stringify(u.setFromHex('deadbeef')) + JSON.stringify(u.subarray(8).setFromBase64('AQID')); },
  function (b) { return new Uint8Array(new Uint8Array(b, 2, 10)).join() + ' ' + new Float32Array(new Uint8Array(b, 0, 8)).join(); },
  function (b) { var s = new Uint8Array(b).subarray(2, 9); return [s.join(), s.length, s.byteOffset, s.byteLength].join(); },
  function (b) { var u = new Uint8Array(b, 0, 8); return [...u].join() + ' ' + [...u.entries()].join(';'); },
  function (b) { return new BigInt64Array(b).fill(5n, 1, 3).length; },
  function (b) { var d = new DataView(b); d.setUint32(4, 0xdeadbeef); return d.getFloat64(8); },
];
function fresh(b) { var u = new Uint8Array(b); for (var i = 0; i < u.length; i++) u[i] = (i * 37 + 11) & 255; }
function bytes(b) { return Array.prototype.join.call(new Uint8Array(b), ','); }
function runAll(b) {
  var r = [];
  for (var rep = 0; rep < 3; rep++) for (var k = 0; k < ops.length; k++) {
    fresh(b);
    var x;
    try { x = ops[k](b); } catch (e) { x = e.constructor.name + ': ' + e.message; }
    r.push(k + ' = ' + String(x) + ' / ' + bytes(b));
  }
  return r;
}
var ext = runAll(ab), own = runAll(new ArrayBuffer(ab.byteLength)), bad = [];
for (var i = 0; i < own.length; i++) if (ext[i] !== own[i]) bad.push('external ' + ext[i] + '\n   arena ' + own[i]);
bad.length ? bad.slice(0, 4).join('\n') : 'same ' + own.length + ' ' + bytes(ab);`
	p := compileProgram(t, src)
	for _, opts := range [][]Option{nil, {WithNative()}} {
		data := make([]byte, 64)
		v := New(mem.New(1<<24, 1<<18), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		ab, err := v.NewExternalArrayBuffer(data)
		if err != nil {
			t.Fatal(err)
		}
		if err := v.DefineGlobal("ab", ab); err != nil {
			t.Fatal(err)
		}
		r, err := v.Run()
		if err != nil {
			t.Fatalf("run (%v): %v", opts, err)
		}
		want := "same 93 "
		for i, c := range data {
			if i > 0 {
				want += ","
			}
			want += strconv.Itoa(int(c))
		}
		if got := v.ToString(r); got != want {
			t.Fatalf("run (%v): got %s\nwant %s", opts, got, want)
		}
		v.collect()
	}
}
