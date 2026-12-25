package js

import (
	"runtime"

	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
)

// NewExternalArrayBuffer is an ArrayBuffer over data, bytes the embedder keeps outside the arena
// (V8's ArrayBuffer over an external BackingStore): JS reads and writes data itself. JS cannot
// detach it; the embedder must keep data valid until DetachExternalArrayBuffer.
func (r *Runtime) NewExternalArrayBuffer(data []byte) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) { return r.wrapErr(r.vm.NewExternalArrayBuffer(data)) })
}

// DetachExternalArrayBuffer detaches a buffer NewExternalArrayBuffer made (V8's
// ArrayBuffer::Detach): its views see no bytes from now on, and it no longer refers to its data.
func (r *Runtime) DetachExternalArrayBuffer(v Value) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	raw, err := r.raw(v)
	if err != nil {
		return err
	}
	return r.convertErr(r.vm.DetachExternalArrayBuffer(raw))
}

// NewExternalSharedArrayBuffer is a SharedArrayBuffer over data, bytes the embedder keeps outside the
// arena that never move and stay valid while any buffer over them lives (V8's SharedArrayBuffer over a
// shared BackingStore, as a shared WebAssembly memory's): JS and every agent it is shared with read
// and write data itself. data must be 8-aligned, for Atomics. length() is how many of its bytes are in
// use, the byteLength this buffer and each CloneSharedArrayBuffer makes over it keep; any agent's
// goroutine may call it.
func (r *Runtime) NewExternalSharedArrayBuffer(data []byte, length func() int) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	n := func() uint32 { return uint32(min(max(length(), 0), len(data))) }
	return r.alloc(func() (Value, error) { return r.wrapErr(r.vm.NewExternalSharedArrayBuffer(data, n)) })
}

// CloneSharedArrayBuffer is a new SharedArrayBuffer over the backing store of the SharedArrayBuffer v
// (V8's SharedArrayBuffer::New over v's GetBackingStore()), as a structured clone of v is: it shares
// v's bytes, and its byteLength is the store's now.
func (r *Runtime) CloneSharedArrayBuffer(v Value) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	raw, err := r.raw(v)
	if err != nil {
		return Value{}, err
	}
	return r.alloc(func() (Value, error) { return r.wrapErr(r.vm.CloneSharedArrayBuffer(raw)) })
}

// SharedStore names the backing store of a SharedArrayBuffer: two buffers share their bytes when
// their stores are equal.
type SharedStore struct{ h uint32 }

// SharedArrayBufferStore is the backing store of v, when v is a SharedArrayBuffer.
func (r *Runtime) SharedArrayBufferStore(v Value) (SharedStore, bool) {
	if r.faultErr != nil {
		return SharedStore{}, false
	}
	h, ok := r.vm.SharedArrayBufferHandle(r.own(v))
	return SharedStore{h}, ok
}

// SharedBackingStore holds the backing store of a SharedArrayBuffer (V8's shared_ptr<BackingStore>
// from GetBackingStore): its bytes stay alive while the holder is reachable, and any runtime, on any
// goroutine, makes a buffer over them with NewSharedArrayBufferFrom.
type SharedBackingStore struct{ h uint32 }

// SharedArrayBufferBackingStore holds the backing store of v, when v is a SharedArrayBuffer.
func (r *Runtime) SharedArrayBufferBackingStore(v Value) (*SharedBackingStore, bool) {
	if r.faultErr != nil {
		return nil, false
	}
	h, ok := r.vm.SharedArrayBufferHandle(r.own(v))
	if !ok || !jsruntime.HoldSharedStore(h) {
		return nil, false
	}
	s := &SharedBackingStore{h}
	runtime.AddCleanup(s, jsruntime.ReleaseSharedStore, h)
	return s, true
}

// NewSharedArrayBufferFrom is a SharedArrayBuffer over the store s holds (V8's
// SharedArrayBuffer::New over a backing store): it shares its bytes with every buffer over it, in
// any runtime.
func (r *Runtime) NewSharedArrayBufferFrom(s *SharedBackingStore) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	v, err := r.alloc(func() (Value, error) { return r.wrapErr(r.vm.NewSharedArrayBufferFromHandle(s.h)) })
	runtime.KeepAlive(s)
	return v, err
}
