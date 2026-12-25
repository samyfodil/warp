package js

import "testing"

// An ArrayBuffer's contents, detached in one runtime, make a buffer of the same bytes and kind in
// another; a buffer the engine may not detach is a TypeError.
func TestArrayBufferContents(t *testing.T) {
	from, to := newRT(t), newRT(t)
	for _, c := range []struct{ src, want string }{
		{`(() => { const ab = new ArrayBuffer(4); new Uint8Array(ab).set([1, 2, 3, 4]); return ab })()`, "4,false,4,1-2-3-4"},
		{`(() => { const ab = new ArrayBuffer(3, {maxByteLength: 16}); new Uint8Array(ab).set([5, 6, 7]); return ab })()`, "3,true,16,5-6-7"},
		{`new ArrayBuffer(0)`, "0,false,0,"},
	} {
		ab := must(t)(from.RunString(c.src))
		contents, err := from.DetachArrayBufferContents(ab)
		if err != nil {
			t.Fatal(err)
		}
		if !from.WasDetached(ab) {
			t.Errorf("%s: the source buffer is not detached", c.src)
		}
		got, err := to.NewArrayBufferFrom(contents)
		if err != nil {
			t.Fatal(err)
		}
		if err := to.Set("got", got); err != nil {
			t.Fatal(err)
		}
		s := must(t)(to.RunString(`[got.byteLength, got.resizable, got.maxByteLength, new Uint8Array(got).join("-")].join()`)).String()
		if s != c.want {
			t.Errorf("%s: got %s, want %s", c.src, s, c.want)
		}
	}
	for _, src := range []string{`new SharedArrayBuffer(4)`, `({})`, `new ArrayBuffer(4).transferToImmutable()`} {
		if _, err := from.DetachArrayBufferContents(must(t)(from.RunString(src))); err == nil {
			t.Errorf("%s: detached", src)
		}
	}
}

// A held SharedArrayBuffer store outlives every buffer of the runtime that made it, and buffers made
// over it in two runtimes share its bytes.
//
// Ablate: have SharedArrayBufferBackingStore skip HoldSharedStore; the closed runtime's store is gone.
func TestSharedBackingStore(t *testing.T) {
	maker, a, b := newRT(t), newRT(t), newRT(t)
	sab := must(t)(maker.RunString(`const sab = new SharedArrayBuffer(8, {maxByteLength: 16}); new Uint8Array(sab)[0] = 42; sab`))
	s, ok := maker.SharedArrayBufferBackingStore(sab)
	if !ok {
		t.Fatal("no store")
	}
	if _, ok := maker.SharedArrayBufferBackingStore(must(t)(maker.RunString(`new ArrayBuffer(8)`))); ok {
		t.Error("an ArrayBuffer has a shared store")
	}
	maker.Close()
	for _, r := range []*Runtime{a, b} {
		v, err := r.NewSharedArrayBufferFrom(s)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Set("sab", v); err != nil {
			t.Fatal(err)
		}
	}
	if got := must(t)(a.RunString(`const u = new Uint8Array(sab); u[1] = 7; sab.grow(12); [u[0], sab.byteLength, sab.growable].join()`)).String(); got != "42,12,true" {
		t.Errorf("a: got %s", got)
	}
	if got := must(t)(b.RunString(`[new Uint8Array(sab)[1], sab.byteLength, sab.maxByteLength].join()`)).String(); got != "7,12,16" {
		t.Errorf("b: got %s, want the bytes and length a gave the store", got)
	}
}
