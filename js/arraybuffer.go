package js

import (
	"bytes"

	"github.com/samyfodil/warp/internal/value"
)

// IsDetachable is V8's ArrayBuffer::IsDetachable: v is an ArrayBuffer the engine may detach.
func (r *Runtime) IsDetachable(v Value) bool {
	if r.faultErr != nil {
		return false
	}
	return r.vm.ArrayBufferDetachable(r.own(v))
}

// WasDetached is V8's ArrayBuffer::WasDetached.
func (r *Runtime) WasDetached(v Value) bool {
	if r.faultErr != nil {
		return false
	}
	_, _, _, detached, _ := r.vm.ArrayBufferInfo(r.own(v))
	return detached
}

// ViewInfo is V8's ArrayBufferView::Buffer, ByteOffset and ByteLength of a TypedArray or DataView
// v, read from its internal slots (no getter runs). ok is false for any other value, and for a view
// whose length tracks a resizable buffer's or that is out of bounds, whose getters compute or throw.
func (r *Runtime) ViewInfo(v Value) (buffer Value, byteOffset, byteLength int, ok bool) {
	if r.faultErr != nil {
		return Value{}, 0, 0, false
	}
	buf, off, n, tracking, _, oob, ok := r.vm.ViewInfo(r.own(v))
	if !ok || tracking || oob {
		return Value{}, 0, 0, false
	}
	b, err := r.wrap(buf)
	if err != nil {
		return Value{}, 0, 0, false
	}
	return b, int(off), int(n), true
}

// ViewBuffer is V8's ArrayBufferView::Buffer of a TypedArray or DataView v, read from its internal
// slot whatever its length or bounds, a detached buffer too. ok is false for any other value.
func (r *Runtime) ViewBuffer(v Value) (Value, bool) {
	if r.faultErr != nil {
		return Value{}, false
	}
	buf, _, _, _, _, _, ok := r.vm.ViewInfo(r.own(v))
	if !ok {
		return Value{}, false
	}
	b, err := r.wrap(buf)
	return b, err == nil
}

// TransferArrayBuffer detaches the ArrayBuffer ab and returns a fresh one holding its bytes, as V8's
// ArrayBuffer::Detach hands its backing store on.
func (r *Runtime) TransferArrayBuffer(ab Value) (Value, error) {
	raw, err := r.raw(ab)
	if err != nil {
		return Value{}, err
	}
	return r.op(func() (value.Value, error) { return r.vm.TransferArrayBuffer(raw) })
}

// ArrayBufferContents is the backing store an ArrayBuffer hands on as it is detached (V8's
// GetBackingStore, then Detach): bytes no runtime holds, which any runtime, on any goroutine, makes
// a buffer of with NewArrayBufferFrom.
type ArrayBufferContents struct {
	data          []byte
	maxByteLength uint32
	resizable     bool
}

// DetachArrayBufferContents detaches the ArrayBuffer ab and returns its contents: its bytes, and its
// maximum length when it is resizable. An ArrayBuffer the engine may not detach (IsDetachable), or
// any other value, is a TypeError.
func (r *Runtime) DetachArrayBufferContents(ab Value) (*ArrayBufferContents, error) {
	if r.faultErr != nil {
		return nil, r.faultErr
	}
	raw, err := r.raw(ab)
	if err != nil {
		return nil, err
	}
	if !r.vm.ArrayBufferDetachable(raw) {
		return nil, r.ThrowTypeError("ArrayBuffer is not detachable")
	}
	n, maxLen, resizable, _, _ := r.vm.ArrayBufferInfo(raw)
	c := &ArrayBufferContents{maxByteLength: maxLen, resizable: resizable}
	if b, ok := r.vm.BufferBytes(raw); ok {
		c.data = bytes.Clone(b[:n])
	}
	if _, err := r.vm.DetachArrayBuffer(raw); err != nil {
		return nil, r.convertErr(err)
	}
	return c, nil
}

// NewArrayBufferFrom is an ArrayBuffer of the contents c (V8's ArrayBuffer::New over a backing
// store): resizable to c's maximum length when the buffer they came from was.
func (r *Runtime) NewArrayBufferFrom(c *ArrayBufferContents) (Value, error) {
	if !c.resizable {
		return r.NewArrayBuffer(c.data)
	}
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	ab, err := r.alloc(func() (Value, error) {
		return r.wrapErr(r.vm.NewResizableArrayBuffer(uint32(len(c.data)), c.maxByteLength))
	})
	if err != nil {
		return Value{}, err
	}
	if b, ok := r.vm.BufferBytes(ab.val()); ok {
		copy(b, c.data)
	}
	return ab, nil
}
