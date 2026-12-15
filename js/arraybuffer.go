package js

import "github.com/samyfodil/warp/internal/value"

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
