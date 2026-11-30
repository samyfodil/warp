package js

import (
	"testing"
)

// TestExternalArrayBuffer: JS reads and writes the embedder's bytes through any view, on every tier;
// JS cannot transfer or detach the buffer; the embedder's detach empties every view; a collected
// buffer drops its bytes.
func TestExternalArrayBuffer(t *testing.T) {
	for _, opts := range [][]Option{nil, {WithInterpreterOnly()}} {
		r := newRT(t, opts...)
		data := []byte{1, 2, 3, 4, 5, 6, 7, 8}
		ab, err := r.NewExternalArrayBuffer(data)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Set("ab", ab); err != nil {
			t.Fatal(err)
		}
		got := must(t)(r.RunString(`
			const u = new Uint8Array(ab);
			function fill(a, n) { for (let i = 0; i < n; i++) a[i % a.length] = (a[i % a.length] + 1) & 255; }
			for (let k = 0; k < 2000; k++) fill(u, 8);
			let sum = 0;
			function read(a) { let s = 0; for (let i = 0; i < a.length; i++) s += a[i]; return s; }
			for (let k = 0; k < 200000; k++) sum = read(u);
			const dv = new DataView(ab);
			[ab.byteLength, ab.resizable, ab.maxByteLength, dv.getUint32(0, true), sum, ab.slice(2, 4).byteLength,
			 (() => { try { ab.transfer(); return 'transferred' } catch (e) { return e.message } })(),
			 Object.prototype.toString.call(ab)].join()`)).String()
		want := "8,false,8,3570651857,1700,2,ArrayBuffer is not detachable and could not be cloned.,[object ArrayBuffer]"
		if got != want {
			t.Errorf("%v: got %s\nwant %s", opts, got, want)
		}
		if data[0] != 209 {
			t.Errorf("%v: the embedder's bytes did not see JS's writes: %v", opts, data)
		}
		if err := r.DetachExternalArrayBuffer(ab); err != nil {
			t.Fatal(err)
		}
		if got := must(t)(r.RunString(`[ab.byteLength, ab.detached, u.length, u[0], read(u)].join()`)).String(); got != "0,true,0,,0" {
			t.Errorf("%v: after detach: %s", opts, got)
		}
		big := make([]byte, 1<<20)
		if _, err := r.NewExternalArrayBuffer(big); err != nil {
			t.Fatal(err)
		}
		if n := r.HeapStatistics().ExternalMemory; n < 1<<20 {
			t.Errorf("%v: external memory %d, want the live store counted", opts, n)
		}
		if err := r.Set("ab", nil); err != nil {
			t.Fatal(err)
		}
		// The Value Go got for big pins it until Go's collector releases the pin.
		for i := 0; i < 20 && r.HeapStatistics().ExternalMemory != 0; i++ {
			r.goGC()
			if _, err := r.RunString(`{ let s = 0; for (let i = 0; i < 200000; i++) s += ({ a: "x" + i }).a.length }`); err != nil {
				t.Fatal(err)
			}
		}
		if n := r.HeapStatistics().ExternalMemory; n != 0 {
			t.Errorf("%v: external memory %d after the buffers died", opts, n)
		}
	}
}
