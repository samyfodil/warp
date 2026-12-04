package webstreams

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
)

// The Go side of the streams, for the interfaces built on them (Blob, Request, Response, ...).
// Algorithms are functions: pull is called with the controller and returns a promise or a value,
// cancel with the reason. Make them with Runtime.Bind over a function made once, so their state is
// collected with the stream.

// NewStream makes a ReadableStream over pull and cancel with a default controller: highWaterMark
// hwm, every chunk of size 1.
func NewStream(r *js.Runtime, pull, cancel js.Value, hwm float64) (js.Value, error) {
	m, err := get(r)
	if err != nil {
		return js.Value{}, err
	}
	return m.createReadable(pull, cancel, hwm, js.Value{})
}

// NewByteStream makes a ReadableStream of type "bytes" over pull and cancel, highWaterMark 0.
func NewByteStream(r *js.Runtime, pull, cancel js.Value) (js.Value, error) {
	m, err := get(r)
	if err != nil {
		return js.Value{}, err
	}
	return m.createByteReadable(pull, cancel)
}

// Enqueue enqueues chunk on a controller of either kind (a byte stream's chunk is a view).
func Enqueue(r *js.Runtime, controller, chunk js.Value) error {
	m, err := get(r)
	if err != nil {
		return err
	}
	if controller.HasPrivate(sBCFlags) {
		return m.byteEnqueue(controller, chunk)
	}
	return m.defaultEnqueue(controller, chunk)
}

// Close closes the stream a controller of either kind controls.
func Close(r *js.Runtime, controller js.Value) error {
	m, err := get(r)
	if err != nil {
		return err
	}
	if controller.HasPrivate(sBCFlags) {
		return m.byteClose(controller)
	}
	return m.defaultClose(controller)
}

// Error errors the stream a controller of either kind controls.
func Error(r *js.Runtime, controller, e js.Value) error {
	m, err := get(r)
	if err != nil {
		return err
	}
	if controller.HasPrivate(sBCFlags) {
		return m.byteError(controller, e)
	}
	return m.defaultError(controller, e)
}

// IsReadableStream reports whether v is a ReadableStream.
func IsReadableStream(r *js.Runtime, v js.Value) bool {
	m, err := get(r)
	return err == nil && m.isReadableStream(v)
}

// IsWritableStream reports whether v is a WritableStream.
func IsWritableStream(r *js.Runtime, v js.Value) bool {
	m, err := get(r)
	return err == nil && m.isWritableStream(v)
}

// IsLocked reports whether a ReadableStream has a reader.
func IsLocked(r *js.Runtime, stream js.Value) bool { return !field(stream, fReader).IsUndefined() }

// IsDisturbed reports whether a ReadableStream was ever read or canceled.
func IsDisturbed(r *js.Runtime, stream js.Value) bool {
	m, err := get(r)
	return err == nil && m.isReadableStream(stream) && m.rs(stream).disturbed()
}

// IsErrored reports whether a ReadableStream errored.
func IsErrored(r *js.Runtime, stream js.Value) bool {
	m, err := get(r)
	return err == nil && m.isReadableStream(stream) && m.rs(stream).state() == stateErrored
}

// ClosedPromise is a ReadableStream's or a WritableStream's closed promise, node's
// stream[kIsClosedPromise].promise, which end-of-stream waits on: fulfilled as the stream closes,
// rejected (handled) with the error it errors with. It is made the first time it is asked for, and
// settled then if the stream is past that point. ok is false for an object that is neither stream.
func ClosedPromise(r *js.Runtime, stream js.Value) (p js.Value, ok bool, err error) {
	m, err := get(r)
	if err != nil {
		return js.Value{}, false, err
	}
	readable := m.isReadableStream(stream)
	if !readable && !m.isWritableStream(stream) {
		return js.Value{}, false, nil
	}
	if p := slot(stream, sIsClosed); !p.IsUndefined() {
		return p, true, nil
	}
	if p, err = m.newPromise(); err != nil {
		return js.Value{}, false, err
	}
	if err := setSlot(stream, sIsClosed, p); err != nil {
		return js.Value{}, false, err
	}
	var closed, errored bool
	if readable {
		s := m.rs(stream).state()
		closed, errored = s == stateClosed, s == stateErrored
	} else {
		w := m.ws(stream)
		w.setBit(wsClosedAsked, true)
		closed, errored = w.state() == wsClosed, w.closedRejected()
	}
	switch {
	case closed:
		err = m.resolve(p, js.Value{})
	case errored:
		err = m.rejectHandled(p, slot(stream, sStoredError))
	}
	return p, true, err
}

// Cancel is ReadableStreamCancel: a promise.
func Cancel(r *js.Runtime, stream, reason js.Value) (js.Value, error) {
	m, err := get(r)
	if err != nil {
		return js.Value{}, err
	}
	return m.cancelStream(stream, reason)
}

// Tee is ReadableStreamTee: the two branches.
func Tee(r *js.Runtime, stream js.Value) (js.Value, js.Value, error) {
	m, err := get(r)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	pair, err := m.tee(stream)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	return m.index(pair, 0), m.index(pair, 1), nil
}

// readAll is the state of a ReadAll: the bytes read so far.
type readAll struct {
	data []byte
}

// ReadAll reads stream to its end ("fully read"): a promise for a Uint8Array of every chunk, each of
// which must be a Uint8Array (anything else rejects with a TypeError and cancels the stream). The
// stream must not be locked.
func ReadAll(r *js.Runtime, stream js.Value) (js.Value, error) {
	m, err := get(r)
	if err != nil {
		return js.Value{}, err
	}
	reader, err := m.acquireDefaultReader(stream)
	if err != nil {
		return js.Value{}, err
	}
	p, err := m.newPromise()
	if err != nil {
		return js.Value{}, err
	}
	null, err := r.ToValue(nil)
	if err != nil {
		return js.Value{}, err
	}
	state, err := r.NewHostObject(null, &readAll{})
	if err != nil {
		return js.Value{}, err
	}
	if err := setSlots(state, slotVal{sReader, reader}, slotVal{sPromise, p}); err != nil {
		return js.Value{}, err
	}
	return p, m.readAllNext(state)
}

func (m *realm) readAllNext(state js.Value) error {
	req, err := m.bind(fnReadAllRead, 2, state)
	if err != nil {
		return err
	}
	return m.readerRead(field(state, fReader), req)
}

func (m *realm) apiFns() map[string]js.Func {
	return map[string]js.Func{
		// readAllRead(state, kind, value) is ReadAll's read request.
		"readAllRead": func(call js.FunctionCall) (js.Value, error) {
			state := call.Argument(0)
			p := slot(state, sPromise)
			k, _ := call.Argument(1).ToInteger()
			switch k {
			case reqChunk:
				chunk := call.Argument(2)
				t, _, ok := m.typedArrayKind(chunk)
				if !ok || !t.SameAs(m.uint8Array) {
					e, err := m.r.NewTypeError("Received non-Uint8Array chunk")
					if err != nil {
						return js.Value{}, err
					}
					reader := field(state, fReader)
					if stream := field(reader, fStream); !stream.IsUndefined() {
						res, err := m.cancelStream(stream, e)
						if err != nil {
							return js.Value{}, err
						}
						m.r.MarkPromiseHandled(res)
					}
					return js.Value{}, m.reject(p, e)
				}
				st, _ := webidl.Data[*readAll](m.r, state)
				if b, ok := m.r.Bytes(chunk); ok {
					st.data = append(st.data, b...)
				}
				return js.Value{}, m.microtask(fnReadAllNext, state)
			case reqClose:
				st, _ := webidl.Data[*readAll](m.r, state)
				ab, err := m.r.NewArrayBuffer(st.data)
				if err != nil {
					return js.Value{}, err
				}
				st.data = nil
				u8, err := m.newView(m.uint8Array, ab, 0, m.byteLength(ab))
				if err != nil {
					return js.Value{}, err
				}
				return js.Value{}, m.resolve(p, u8)
			}
			return js.Value{}, m.reject(p, call.Argument(2))
		},
		"readAllNext": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.readAllNext(call.Argument(0))
		},
	}
}

// NewTransform makes a TransformStream over Go algorithms: transform is called with a chunk and the
// controller, flush (undefined for none) with the controller; each returns a promise or a value.
func NewTransform(r *js.Runtime, transform, flush js.Value) (js.Value, error) {
	m, err := get(r)
	if err != nil {
		return js.Value{}, err
	}
	stream, err := m.transformStream.NewInstance()
	if err != nil {
		return js.Value{}, err
	}
	start, err := m.resolved(js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	if err := m.initTransform(stream, start, 1, js.Value{}, 0, js.Value{}); err != nil {
		return js.Value{}, err
	}
	controller, err := m.transformController.NewInstance()
	if err != nil {
		return js.Value{}, err
	}
	return stream, m.setupTransformController(stream, controller, transform, flush, js.Value{}, js.Value{})
}

// TransformEnqueue is TransformStreamDefaultControllerEnqueue.
func TransformEnqueue(r *js.Runtime, controller, chunk js.Value) error {
	m, err := get(r)
	if err != nil {
		return err
	}
	return m.tsEnqueue(controller, chunk)
}

// TransformError is TransformStreamDefaultControllerError.
func TransformError(r *js.Runtime, controller, e js.Value) error {
	m, err := get(r)
	if err != nil {
		return err
	}
	return m.tsError(field(controller, fStream), e)
}

// TransformSides is a TransformStream's readable and writable sides.
func TransformSides(r *js.Runtime, ts js.Value) (readable, writable js.Value) {
	return field(ts, fReadable), slot(ts, sWritable)
}
