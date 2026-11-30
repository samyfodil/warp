package js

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
