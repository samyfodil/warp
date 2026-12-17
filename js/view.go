package js

import "unsafe"

// A View is the bytes of a typed array, found once, that Go reads and writes in place: what node's
// AliasedBuffer keeps over V8's BackingStore::Data(). Where Bytes looks the array and its buffer up
// on every call, a View's access checks only that the buffer is not detached, so it suits the fields
// an embedder and its JavaScript share and the embedder touches on every callback. A View keeps its
// array alive. The zero View has no bytes.
type View struct {
	r                *Runtime
	arr              Value
	flagsAt, base, n uint32
}

// NewView is v's View. ok is false unless v is a typed array over a fixed-length ArrayBuffer of the
// arena's own (not shared, external or resizable) that does not track its buffer's length.
func (r *Runtime) NewView(v Value) (View, bool) {
	if r.faultErr != nil {
		return View{}, false
	}
	flagsAt, base, n, ok := r.vm.FixedView(r.own(v))
	if !ok {
		return View{}, false
	}
	return View{r: r, arr: v.Keep(), flagsAt: flagsAt, base: base, n: n}, true
}

// Array is the typed array the view is of.
func (w *View) Array() Value { return w.arr }

// Bytes is the view's bytes, nil once its buffer is detached. As with Runtime.Bytes, the slice is
// valid until the next allocation or JavaScript call.
func (w *View) Bytes() []byte {
	if w.r == nil || w.r.faultErr != nil {
		return nil
	}
	return w.r.vm.ViewBytes(w.flagsAt, w.base, w.n)
}

// Uint32s is the view's bytes as uint32s, as a Uint32Array's elements are, for a run of reads and
// writes that would find the bytes again at each element; nil once its buffer is detached. As with
// Bytes, the slice is valid until the next allocation or JavaScript call.
func (w *View) Uint32s() []uint32 {
	b := w.Bytes()
	if len(b) < 4 {
		return nil
	}
	return unsafe.Slice((*uint32)(unsafe.Pointer(&b[0])), len(b)/4)
}

// Float64s is Uint32s for float64s, as a Float64Array's elements are.
func (w *View) Float64s() []float64 {
	b := w.Bytes()
	if len(b) < 8 {
		return nil
	}
	return unsafe.Slice((*float64)(unsafe.Pointer(&b[0])), len(b)/8)
}

// The accessors load and store the element in place, in the platform's byte order as the typed
// array's elements are: binary.NativeEndian's work, cheap enough for the accessors to inline.

// Uint32 is the i-th uint32 of the view's bytes, as a Uint32Array's elements are; 0 out of range.
func (w *View) Uint32(i int) uint32 {
	if b := w.Bytes(); uint(i) < uint(len(b)/4) {
		return *(*uint32)(unsafe.Pointer(&b[4*i]))
	}
	return 0
}

// SetUint32 writes the i-th uint32 of the view's bytes; nothing out of range.
func (w *View) SetUint32(i int, x uint32) {
	if b := w.Bytes(); uint(i) < uint(len(b)/4) {
		*(*uint32)(unsafe.Pointer(&b[4*i])) = x
	}
}

// Float64 is the i-th float64 of the view's bytes, as a Float64Array's elements are; 0 out of range.
func (w *View) Float64(i int) float64 {
	if b := w.Bytes(); uint(i) < uint(len(b)/8) {
		return *(*float64)(unsafe.Pointer(&b[8*i]))
	}
	return 0
}

// SetFloat64 writes the i-th float64 of the view's bytes; nothing out of range.
func (w *View) SetFloat64(i int, x float64) {
	if b := w.Bytes(); uint(i) < uint(len(b)/8) {
		*(*float64)(unsafe.Pointer(&b[8*i])) = x
	}
}
