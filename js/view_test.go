package js

import "testing"

// TestView: Go and JS read and write the same elements through a View, across collections and on
// every tier; out of range reads are 0 and writes nothing; a view of an offset array sees its own
// part; shared, resizable and length-tracking arrays have none; a detached buffer's view has no bytes.
func TestView(t *testing.T) {
	for _, opts := range [][]Option{nil, {WithInterpreterOnly()}} {
		r := newRT(t, opts...)
		must(t)(r.RunString(`
			var u32 = new Uint32Array(4), f64 = new Float64Array(new ArrayBuffer(40), 8, 3);
			function bump(a, i) { a[i]++; return a[i]; }`))
		u32 := must(t)(r.Get("u32"))
		f64 := must(t)(r.Get("f64"))
		uv, ok := r.NewView(u32)
		if !ok {
			t.Fatalf("%v: no view of a Uint32Array", opts)
		}
		fv, ok := r.NewView(f64)
		if !ok {
			t.Fatalf("%v: no view of an offset Float64Array", opts)
		}
		if len(uv.Bytes()) != 16 || len(fv.Bytes()) != 24 || !uv.Array().SameAs(u32) {
			t.Fatalf("%v: view lengths %d and %d", opts, len(uv.Bytes()), len(fv.Bytes()))
		}
		for k := 0; k < 3; k++ {
			uv.SetUint32(2, uv.Uint32(2)+7)
			fv.SetFloat64(1, fv.Float64(1)+0.5)
			if _, err := r.RunString(`for (let i = 0; i < 20000; i++) bump(u32, 2); ({ a: [1, 2, 3] }).a.length`); err != nil {
				t.Fatal(err)
			}
			r.goGC()
			r.ReduceMemory()
		}
		got := must(t)(r.RunString(`[u32[2], f64[1], new Float64Array(f64.buffer)[2]].join()`)).String()
		if got != "60021,1.5,1.5" || uv.Uint32(2) != 60021 || fv.Float64(1) != 1.5 {
			t.Errorf("%v: got %s, Go %d %v", opts, got, uv.Uint32(2), fv.Float64(1))
		}
		uv.SetUint32(4, 9)
		fv.SetFloat64(-1, 9)
		if uv.Uint32(4) != 0 || fv.Float64(3) != 0 || must(t)(r.RunString(`u32.join()`)).String() != "0,0,60021,0" {
			t.Errorf("%v: out of range access reached the bytes", opts)
		}
		for _, src := range []string{
			`new Uint8Array(new SharedArrayBuffer(8))`,
			`new Uint8Array(new ArrayBuffer(8, { maxByteLength: 16 }))`,
			`new Uint8Array(new ArrayBuffer(8, { maxByteLength: 16 }), 0, 4)`,
			`new ArrayBuffer(8)`, `new DataView(new ArrayBuffer(8))`, `({})`, `8`,
		} {
			if _, ok := r.NewView(must(t)(r.RunString(src))); ok {
				t.Errorf("%v: a view of %s", opts, src)
			}
		}
		must(t)(r.RunString(`var buf = u32.buffer.transfer()`))
		if uv.Bytes() != nil || uv.Uint32(2) != 0 {
			t.Errorf("%v: a detached buffer's view has bytes", opts)
		}
		var zero View
		if zero.Bytes() != nil || zero.Float64(0) != 0 {
			t.Errorf("%v: the zero View has bytes", opts)
		}
	}
}
