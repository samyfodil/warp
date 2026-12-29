// Package streambase is node's stream handles over a descriptor of the host's: HandleWrap,
// StreamBase and LibuvStreamWrap (src/handle_wrap.cc, src/stream_base.cc, src/stream_wrap.cc) as
// libuv's uv_stream_t drives them, and internalBinding('stream_wrap'). A handle reads while JS wants
// data, into onread through the shared streamBaseState; a write is tried at once and what the
// descriptor does not take is queued and finished when the poller says it is writable; shutdown
// waits for the queue; close runs its callback in the loop's closing phase. The descriptor is
// non-blocking and every operation on it goes through the host (hostos.StreamIO).
//
// A handle's class (TCP, Pipe) builds on Stream: it supplies the descriptor and the events beyond
// reading and writing (accepting, connecting) through Hooks.
package streambase

import (
	"encoding/binary"
	"errors"
	"io"
	"sync"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// StreamBase's state fields (src/stream_base.h).
const (
	kReadBytesOrError = iota
	kArrayBufferOffset
	kBytesWritten
	kLastWriteWasAsync
	kNumStreamBaseStateFields
)

// readSize is libuv's read buffer, node's suggested allocation.
const readSize = 64 * 1024

// writevKeep is the largest buffer writev keeps for the next one.
const writevKeep = 1 << 20

// readBufs are read's buffers: every listener copies what it keeps of a read before returning.
var readBufs = sync.Pool{New: func() any { return new([readSize]byte) }}

// ReadBuf is a read buffer of libuv's size, from the pool reads share; PutReadBuf gives it back once
// what was read into it has been copied.
func ReadBuf() *[readSize]byte { return readBufs.Get().(*[readSize]byte) }

// PutReadBuf gives back a buffer ReadBuf returned.
func PutReadBuf(b *[readSize]byte) { readBufs.Put(b) }

// Hooks are what a handle's class does on its descriptor's events beyond reading and writing.
type Hooks struct {
	// Readable runs instead of reading when the class waits for its own readiness (a listening
	// socket's connections).
	Readable func() error
	// Writable runs instead of writing when the class waits for its own (a connect finishing).
	Writable func() error
	// WantRead and WantWrite are the class's own interest, beside the stream's.
	WantRead, WantWrite func() bool
	// Closed runs when the handle closes, before its descriptor is closed.
	Closed func()
}

// Base is StreamBase: a stream as its handle object's JS methods see it, whatever carries its bytes
// (a descriptor's Stream, a TLS session over another stream, JS callbacks). Write's data may view a
// buffer's memory and is good for the call only: what an implementation keeps past it, it copies.
type Base interface {
	ReadStart() int
	ReadStop() int
	Write(req js.Value, data []byte) (int, error)
	Shutdown(req js.Value) (int, error)
	Core() *Common
	FD() int
}

// A SyncReader is a Base whose ReadStart emits its reads before it returns, as HeapSnapshotStream
// serializes the whole snapshot: what onread throws reaches readStart's caller.
type SyncReader interface {
	ReadStartSync() (int, error)
}

// Listener is a StreamListener pushed on a stream (an HTTP parser consuming its socket, a TLS
// session over it): it gets every read, nread > 0 with the bytes, or a negative libuv code for the
// end or an error.
type Listener func(nread int, data []byte) error

// Common is what every Base keeps: its async identity (which holds its object), its read listener,
// the user's read buffer, and its byte counts.
type Common struct {
	Loop *eventloop.EventLoop
	R    *js.Runtime
	Wrap *eventloop.AsyncWrap
	// Listener, when set, takes the reads instead of onread.
	Listener Listener

	userBuf                 js.Value
	BytesRead, BytesWritten int64

	// onread is the handle's onread, the function its reads go to; onStream marks it as
	// stream_base_commons' onStreamRead, which the commons keep.
	onread   js.Value
	onStream bool
}

// onreadFn is the handle's onread.
func (c *Common) onreadFn() js.Value {
	if c.onStream {
		if cm := commonsOf(c.R); cm != nil {
			return cm.onStreamRead
		}
	}
	return c.onread
}

// Core is c itself, for a Base that embeds it.
func (c *Common) Core() *Common { return c }

// Object is the stream's handle object.
func (c *Common) Object() js.Value { return c.Wrap.Object() }

// EmitRead hands a read to the listener, or to JS's onread.
func (c *Common) EmitRead(nread int, data []byte) error {
	if c.Listener != nil {
		return c.Listener(nread, data)
	}
	return c.EmitToJS(nread, data)
}

// Stream is a handle over a descriptor: HandleWrap and LibuvStreamWrap's state.
type Stream struct {
	Common
	Hooks  Hooks
	Handle *eventloop.Handle
	Ext    any // the handle class's own state

	fd      int
	fdio    hostos.StreamIO
	watcher *eventloop.IOWatcher
	file    *fileIO // the host file a file stream reads and writes (OpenFile), nil for a descriptor's
	fileFd  int

	reading    bool
	eof        bool
	active     bool // libuv's active handle: it has had something to do
	refWanted  bool // not unref'd by JS
	writes     []*write
	shutdown   *request
	unwritable bool // uv_shutdown cleared the handle's writable flag: later writes are UV_EPIPE
	closing    bool
	untrack    func() // out of the loop's handle wraps
	ipc        *ipc   // an IPC pipe's (SetIPC), nil for any other stream
}

// request is a write or shutdown: a JS request object (its oncomplete), or Go's done.
type request struct {
	obj     js.Value
	wrap    *eventloop.AsyncWrap
	done    func(status int) error
	untrack func() // out of the loop's pending requests
}

type write struct {
	request
	data    []byte
	writing int     // bytes the descriptor took and still writes (a Windows pipe's), which the request waits for
	send    *Stream // the handle that goes with the first bytes (WriteHandle), nil for none
	xfer    *ipcXfer
}

// object is the request's JS object: its own, or its wrap's for a request that keeps none.
func (req *request) object() js.Value {
	if req.obj.IsObject() || req.wrap == nil {
		return req.obj
	}
	return req.wrap.Object()
}

// state is the binding's per-Runtime state: streamBaseState and the prototypes.
type state struct {
	streamBaseState js.Value
	streamProto     js.Value // LibuvStreamWrap.prototype
	asyncProto      js.Value // AsyncWrap.prototype
	handleProto     js.Value // HandleWrap.prototype
	binding         js.Value
	// directs are the request oncomplete functions whose Go bodies a completion calls directly.
	directs []goutil.HostFn
}

// DirectOncomplete has a request's completion call h's Go body directly when the request's
// oncomplete is still h.V (stream_base_commons' onWriteComplete, net's afterShutdown).
func DirectOncomplete(r *js.Runtime, h goutil.HostFn) error {
	s, err := getState(r)
	if err != nil {
		return err
	}
	s.directs = append(s.directs, h)
	return nil
}

type stateKey struct{}

func init() {
	builtin.RegisterBinding("stream_wrap", streamWrapBinding)
}

func getState(r *js.Runtime) (*state, error) {
	if s, ok := r.Data(stateKey{}).(*state); ok {
		return s, nil
	}
	if _, err := builtin.Binding(r, "stream_wrap"); err != nil {
		return nil, err
	}
	return r.Data(stateKey{}).(*state), nil
}

// StreamPrototype is LibuvStreamWrap.prototype, for a handle class to inherit.
func StreamPrototype(r *js.Runtime) (js.Value, error) {
	s, err := getState(r)
	if err != nil {
		return js.Value{}, err
	}
	return s.streamProto, nil
}

// HandlePrototype is HandleWrap.prototype (close, ref, unref, hasRef), for a handle class that is
// not a stream (a UDP socket) to inherit.
func HandlePrototype(r *js.Runtime) (js.Value, error) {
	s, err := getState(r)
	if err != nil {
		return js.Value{}, err
	}
	return s.handleProto, nil
}

// Wrapped is the host data of an object on AsyncWrapPrototype that is not a stream: what holds its
// AsyncWrap (fs's FileHandle).
type Wrapped interface{ AsyncWrap() *eventloop.AsyncWrap }

// HandleWrapped is the host data of an object on HandlePrototype that is not a stream (fs's
// StatWatcher): what HandleWrap.prototype's close, ref, unref and hasRef act on.
type HandleWrapped interface {
	Wrapped
	CloseHandle(cb js.Value) error // HandleWrap::Close: cb, when a function, from the closing phase
	SetRef(ref bool)
	HasRef() bool
}

// CloseWrapped is the rest of HandleWrap::Close for a HandleWrapped whose handle stopped: cb, when
// a function, kept on w's object under handle_onclose; then OnClose from the closing phase, in a
// scope of its own: closed (the handle's own end), the callback, w made weak and its destroy
// emitted.
func CloseWrapped(r *js.Runtime, loop *eventloop.EventLoop, w *eventloop.AsyncWrap, cb js.Value, closed func()) error {
	if cb.IsFunction() {
		key, err := oncloseSymbol(r)
		if err != nil {
			return err
		}
		if err := w.Object().SetKey(key, cb); err != nil {
			return err
		}
	}
	loop.Closing(func() error {
		return r.HandleScope(func() error {
			if closed != nil {
				closed()
			}
			key, err := oncloseSymbol(r)
			if err != nil {
				return err
			}
			obj := w.Object()
			fn, err := obj.GetKey(key)
			if err != nil {
				return err
			}
			if fn.IsFunction() {
				if _, err := loop.MakeCallback(w, obj, fn); err != nil {
					return err
				}
			}
			w.MakeWeak()
			return loop.EmitDestroy(w.ID)
		})
	})
	return nil
}

func oncloseSymbol(r *js.Runtime) (js.Value, error) {
	sym, err := builtin.Binding(r, "symbols")
	if err != nil {
		return js.Value{}, err
	}
	return sym.Get("handle_onclose")
}

func handleWrappedOf(r *js.Runtime, v js.Value) (HandleWrapped, bool) {
	d, ok := r.HostData(v)
	if !ok {
		return nil, false
	}
	h, ok := d.(HandleWrapped)
	return h, ok
}

// AsyncWrapPrototype is AsyncWrap.prototype, for a request class (a connect request) to inherit.
func AsyncWrapPrototype(r *js.Runtime) (js.Value, error) {
	s, err := getState(r)
	if err != nil {
		return js.Value{}, err
	}
	return s.asyncProto, nil
}

func (s *state) setState(r *js.Runtime, field int, v int32) {
	if b, ok := r.Bytes(s.streamBaseState); ok && len(b) >= 4*(field+1) {
		binary.NativeEndian.PutUint32(b[4*field:], uint32(v))
	}
}

// ReadState is streamBaseState's kReadBytesOrError and kArrayBufferOffset: the read an onread is
// called for.
func ReadState(r *js.Runtime) (nread, offset int32, err error) {
	s, err := getState(r)
	if err != nil {
		return 0, 0, err
	}
	return s.getState(r, kReadBytesOrError), s.getState(r, kArrayBufferOffset), nil
}

// LastWriteWasAsync is streamBaseState[kLastWriteWasAsync]: the last write did not finish at once.
func LastWriteWasAsync(r *js.Runtime) (bool, error) {
	s, err := getState(r)
	if err != nil {
		return false, err
	}
	return s.getState(r, kLastWriteWasAsync) != 0, nil
}

// New makes the stream of a handle object obj, of provider provider, with no descriptor yet. The
// handle keeps the loop alive until it closes or JS unrefs it, as a libuv handle does once active;
// a handle that does nothing yet is not active, so New leaves it unreferenced until Activate.
func New(r *js.Runtime, obj js.Value, provider int) (*Stream, error) {
	fdio, ok := r.Host().Proc.(hostos.StreamIO)
	if !ok {
		return nil, nerrors.Throw(r.NewError("Error", "the host has no descriptor I/O"))
	}
	return newStream(r, obj, provider, fdio)
}

// NewFile is New for a stream whose bytes are a file of the host's (OpenFile), on a host with or
// without descriptor I/O.
func NewFile(r *js.Runtime, obj js.Value, provider int) (*Stream, error) {
	fdio, _ := r.Host().Proc.(hostos.StreamIO)
	return newStream(r, obj, provider, fdio)
}

func newStream(r *js.Runtime, obj js.Value, provider int, fdio hostos.StreamIO) (*Stream, error) {
	loop := eventloop.Get(r)
	if loop == nil {
		return nil, nerrors.Throw(r.NewError("Error", "a stream handle needs an event loop"))
	}
	st := &Stream{Common: Common{Loop: loop, R: r}, fd: -1, fdio: fdio, fileFd: -1}
	st.Handle = loop.NewHandle()
	st.Handle.Unref()
	st.refWanted = true
	w, err := loop.NewAsyncWrap(obj, provider)
	if err != nil {
		return nil, err
	}
	st.Wrap = w
	st.untrack = loop.TrackHandleWrap(w, st, func() bool { return st.refWanted })
	if err := r.SetHostData(obj, st); err != nil {
		return nil, err
	}
	return st, nil
}

// Of is the Stream behind a handle object.
func Of(r *js.Runtime, v js.Value) (*Stream, bool) {
	d, ok := r.HostData(v)
	if !ok {
		return nil, false
	}
	st, ok := d.(*Stream)
	return st, ok
}

// BaseOf is the Base behind a stream handle object.
func BaseOf(r *js.Runtime, v js.Value) (Base, bool) {
	d, ok := r.HostData(v)
	if !ok {
		return nil, false
	}
	b, ok := d.(Base)
	return b, ok
}

// Fd is the descriptor, -1 before Open.
func (st *Stream) Fd() int { return st.fd }

// FD is StreamBase's fd: the descriptor, or a file stream's fd (OpenFile).
func (st *Stream) FD() int {
	if st.file != nil {
		return st.fileFd
	}
	return st.fd
}

// open reports that the stream has its descriptor or its file.
func (st *Stream) open() bool { return st.fd >= 0 || st.file != nil }

// Open gives the stream its descriptor, which must be non-blocking.
func (st *Stream) Open(fd int) {
	st.fd = fd
	st.watcher = st.Loop.NewIOWatcher(fd, st.onEvents)
}

// Closing reports that close was called.
func (st *Stream) Closing() bool { return st.closing }

// Activate references the loop for the stream (an active libuv handle), unless JS unref'd it.
func (st *Stream) Activate() {
	st.active = true
	st.syncRef()
}

// Settle is settle, for a class whose own wait (a connect) ended.
func (st *Stream) Settle() { st.settle() }

// settle makes the stream inactive once nothing keeps it so: not reading, nothing queued, and nothing
// its class waits for (a listening server, a connect), as libuv's uv_read_stop stops a handle whose
// pending requests keep the loop alive by themselves.
func (st *Stream) settle() {
	if st.reading || len(st.writes) > 0 || st.shutdown != nil ||
		st.Hooks.WantRead != nil && st.Hooks.WantRead() || st.Hooks.WantWrite != nil && st.Hooks.WantWrite() {
		return
	}
	st.active = false
	st.syncRef()
}

func (st *Stream) syncRef() {
	if st.active && st.refWanted && !st.closing {
		st.Handle.Ref()
	} else {
		st.Handle.Unref()
	}
}

// Arm re-arms the watcher for what the stream and its class wait for.
func (st *Stream) Arm() error {
	if st.watcher == nil && st.file == nil || st.closing {
		return nil
	}
	var ev int16
	if st.reading || (st.Hooks.WantRead != nil && st.Hooks.WantRead()) {
		ev |= eventloop.PollIn
	}
	if len(st.writes) > 0 || (st.Hooks.WantWrite != nil && st.Hooks.WantWrite()) {
		ev |= eventloop.PollOut
	}
	if st.file != nil {
		st.file.watch(ev)
		return nil
	}
	if ev == 0 {
		st.watcher.Stop()
		return nil
	}
	return st.watcher.Start(ev)
}

// onEvents runs the descriptor's events in a handle scope: the buffers, handles and addresses it hands
// JS die with it.
func (st *Stream) onEvents(revents int16) error {
	return st.R.HandleScope(func() error { return st.events(revents) })
}

// events runs the descriptor's events, then re-arms its watcher whatever they did: a JS callback that
// threw has its exception go to the loop (uncaughtException) as libuv's callers do, and the stream
// keeps watching its descriptor, as libuv's does.
func (st *Stream) events(revents int16) error {
	if st.closing {
		return nil
	}
	err := st.run(revents)
	if aerr := st.Arm(); err == nil {
		err = aerr
	}
	return err
}

// run handles revents: the writes it lets go out, then the reads.
func (st *Stream) run(revents int16) error {
	in := revents&(eventloop.PollIn|eventloop.PollHup|eventloop.PollErr) != 0
	out := revents&(eventloop.PollOut|eventloop.PollHup|eventloop.PollErr) != 0
	if out {
		if st.Hooks.WantWrite != nil && st.Hooks.WantWrite() {
			if err := st.Hooks.Writable(); err != nil {
				return err
			}
		} else if len(st.writes) > 0 {
			if err := st.flush(); err != nil {
				return err
			}
		}
	}
	if in && !st.closing {
		if st.Hooks.WantRead != nil && st.Hooks.WantRead() {
			if err := st.Hooks.Readable(); err != nil {
				return err
			}
		} else if st.reading {
			return st.read()
		}
	}
	return nil
}

// read is uv__read: up to 32 reads while the buffer fills and JS keeps reading, each delivered to
// onread; the end and errors stop reading. With the user's buffer (useUserBuffer) a read takes no
// more than it holds, as libuv's alloc callback gives the read that buffer.
func (st *Stream) read() error {
	bp := readBufs.Get().(*[readSize]byte)
	defer readBufs.Put(bp)
	for count := 0; count < 32 && st.reading && !st.closing; count++ {
		buf := bp[:]
		if user, ok := st.userBufLen(); ok {
			if user == 0 {
				code, _ := builtin.UVErrno("ENOBUFS")
				return st.EmitRead(code, nil)
			}
			buf = buf[:min(user, len(buf))]
		}
		var n int
		var err error
		if st.ipc != nil {
			n, err = st.recvIPC(buf)
		} else if st.file != nil {
			n, err = st.file.read(buf)
		} else {
			n, err = st.fdio.Read(st.fd, buf)
			err = readErr(err)
		}
		switch {
		case n > 0:
			st.BytesRead += int64(n)
			if st.ipc != nil && len(st.ipc.got) > 0 {
				if err := st.pendingHandle(); err != nil {
					return err
				}
			}
			if err := st.EmitRead(n, buf[:n]); err != nil {
				return err
			}
			if n < len(buf) {
				return nil
			}
		case hostos.WouldBlock(err) || errors.Is(err, syscall.EINTR):
			return nil
		case err == nil || errors.Is(err, io.EOF):
			st.eof = true
			st.reading = false
			st.settle() // uv__stream_eof stops the handle before read_cb
			code, _ := builtin.UVErrno("EOF")
			return st.EmitRead(code, nil)
		default:
			st.reading = false
			st.settle()
			_, code, _ := builtin.UVError(err)
			return st.EmitRead(code, nil)
		}
	}
	return nil
}

// EmitToJS is CallJSOnreadMethod: streamBaseState gets nread (and the offset), and onread gets the
// ArrayBuffer of the bytes read, or undefined at the end or an error.
func (st *Common) EmitToJS(nread int, data []byte) error {
	s, err := getState(st.R)
	if err != nil {
		return err
	}
	onread := st.onreadFn()
	if !onread.IsFunction() {
		return nil
	}
	if c := commonsOf(st.R); c != nil && onread.StrictEquals(c.onStreamRead) && !st.userBuf.IsObject() {
		s.setState(st.R, kReadBytesOrError, int32(nread))
		s.setState(st.R, kArrayBufferOffset, 0)
		prev := c.pending
		c.pending = pendingRead{set: true, nread: nread, data: data}
		_, err = st.Loop.MakeCallbackDirect(st.Wrap, st.Object(), onread, c.onStreamReadJS)
		c.pending = prev
		return err
	}
	var ab js.Value
	if data != nil {
		if st.userBuf.IsObject() {
			if b, ok := st.R.Bytes(st.userBuf); ok {
				copy(b, data)
			}
		} else if ab, err = st.R.NewArrayBuffer(data); err != nil {
			return err
		}
	}
	s.setState(st.R, kReadBytesOrError, int32(nread))
	s.setState(st.R, kArrayBufferOffset, 0)
	ret, err := st.Loop.MakeCallback(st.Wrap, st.Object(), onread, ab)
	if err != nil {
		return err
	}
	// CustomBufferJSListener: what onread returns is the buffer the next read goes into.
	if st.userBuf.IsObject() && !ret.IsUndefined() {
		if _, ok := st.R.Bytes(ret); ok {
			st.userBuf = ret.Keep()
		}
	}
	return nil
}

// userBufLen is the length of the user's read buffer, when reads go into one.
func (st *Common) userBufLen() (int, bool) {
	if st.Listener != nil || !st.userBuf.IsObject() {
		return 0, false
	}
	b, ok := st.R.Bytes(st.userBuf)
	return len(b), ok
}

// ReadStart starts reading (uv_read_start).
func (st *Stream) ReadStart() int {
	if !st.open() {
		return uvErr("EBADF")
	}
	if st.file != nil && st.file.rd == nil {
		return uvErr("ENOTCONN") // a handle libuv did not find readable
	}
	st.reading = true
	st.Activate()
	if err := st.Arm(); err != nil {
		return uvCode(err)
	}
	return 0
}

// ReadStop stops reading (uv_read_stop).
func (st *Stream) ReadStop() int {
	st.reading = false
	st.settle()
	if err := st.Arm(); err != nil {
		return uvCode(err)
	}
	return 0
}

// Write is StreamBase::Write: try the bytes at once; what the descriptor does not take is queued
// on a write request made for req (its oncomplete runs when it is done). It returns the error code,
// and sets kBytesWritten and kLastWriteWasAsync.
func (st *Stream) Write(req js.Value, data []byte) (int, error) {
	s, err := getState(st.R)
	if err != nil {
		return 0, err
	}
	s.setState(st.R, kBytesWritten, int32(len(data)))
	if !st.open() {
		return uvErr("EBADF"), nil
	}
	if st.unwritable || st.file != nil && st.file.wr == nil {
		return uvErr("EPIPE"), nil
	}
	n, writing := 0, 0
	if len(st.writes) == 0 {
		var werr error
		n, werr = st.tryWrite(data)
		if werr != nil {
			return uvCode(werr), nil
		}
		st.BytesWritten += int64(n)
		if n == len(data) {
			if writing, werr = st.writing(); werr != nil {
				return uvCode(werr), nil
			}
			if writing == 0 {
				s.setState(st.R, kLastWriteWasAsync, 0)
				return 0, nil
			}
		}
	}
	rest := append([]byte(nil), data[n:]...) // before the wrap's init hooks run JS
	w, err := st.Loop.NewAsyncWrap(req, eventloop.Provider("WRITEWRAP"))
	if err != nil {
		return 0, err
	}
	st.writes = append(st.writes, &write{request: request{obj: req.Keep(), wrap: w, untrack: st.Loop.TrackRequestWrap(w)}, data: rest, writing: writing})
	s.setState(st.R, kLastWriteWasAsync, 1)
	return st.queued()
}

// WriteGo writes data for Go (a stream layered on this one): done gets the status once the
// descriptor took it all, later, from the loop.
func (st *Stream) WriteGo(data []byte, done func(status int) error) error {
	if !st.open() || st.closing || st.unwritable {
		code := uvErr("EBADF")
		if st.unwritable && st.open() && !st.closing {
			code = uvErr("EPIPE")
		}
		st.Handle.Post(func(*js.Runtime) error { return done(code) })
		return nil
	}
	n, writing := 0, 0
	if len(st.writes) == 0 {
		var werr error
		if n, werr = st.tryWrite(data); werr == nil && n == len(data) {
			writing, werr = st.writing()
		}
		if werr != nil {
			code := uvCode(werr)
			st.Handle.Post(func(*js.Runtime) error { return done(code) })
			return nil
		}
		st.BytesWritten += int64(n)
		if n == len(data) && writing == 0 {
			st.Handle.Post(func(*js.Runtime) error { return done(0) })
			return nil
		}
	}
	st.writes = append(st.writes, &write{request: request{done: done}, data: append([]byte(nil), data[n:]...), writing: writing})
	if _, err := st.queued(); err != nil {
		return err
	}
	return nil
}

// queued is a write queued: the queue size published, the handle active and watching for room.
func (st *Stream) queued() (int, error) {
	if err := st.updateWriteQueueSize(); err != nil {
		return 0, err
	}
	st.Activate()
	if err := st.Arm(); err != nil {
		return uvCode(err), nil
	}
	return 0, nil
}

func (st *Stream) tryWrite(data []byte) (int, error) {
	if st.file != nil {
		n, err := st.file.write(data)
		if hostos.WouldBlock(err) {
			err = nil
		}
		return n, err
	}
	if st.ipc != nil {
		return st.writeIPC(data)
	}
	return st.writeFd(data)
}

// writeFd writes what the descriptor takes of data.
func (st *Stream) writeFd(data []byte) (int, error) {
	total := 0
	for total < len(data) {
		n, err := st.fdio.Write(st.fd, data[total:])
		if n > 0 {
			total += n
		}
		if err != nil {
			if hostos.WouldBlock(err) {
				return total, nil
			}
			if errors.Is(err, syscall.EINTR) {
				continue
			}
			return total, err
		}
		if n == 0 {
			break
		}
	}
	return total, nil
}

// flush writes the queue while the descriptor takes it, completing each write request done.
func (st *Stream) flush() error {
	for len(st.writes) > 0 && !st.closing {
		w := st.writes[0]
		var err error
		if w.writing == 0 {
			var n int
			n, err = st.writeOut(w)
			st.BytesWritten += int64(n)
			w.data = w.data[n:]
		}
		if err == nil && len(w.data) == 0 {
			w.writing, err = st.writing()
		}
		if err == nil && (len(w.data) > 0 || w.writing > 0) {
			return st.updateWriteQueueSize()
		}
		st.writes = st.writes[1:]
		if err := st.updateWriteQueueSize(); err != nil {
			return err
		}
		status := 0
		if err != nil {
			status = uvCode(err)
		}
		if err := st.complete(&w.request, status); err != nil {
			return err
		}
	}
	if len(st.writes) == 0 && st.shutdown != nil {
		return st.doShutdown()
	}
	if len(st.writes) == 0 {
		st.settle()
	}
	return nil
}

// complete calls req.oncomplete(status, handle, error) in the request's callback scope, or Go's
// done.
func (st *Common) complete(req *request, status int) error {
	if req.untrack != nil {
		defer req.untrack()
	}
	if req.done != nil {
		return req.done(status)
	}
	obj := req.object()
	oncomplete, err := obj.Get("oncomplete")
	if err != nil {
		return err
	}
	if !oncomplete.IsFunction() {
		return nil
	}
	sv, err := st.R.ToValue(status)
	if err != nil {
		return err
	}
	var body js.Func
	if s, _ := getState(st.R); s != nil {
		for _, h := range s.directs {
			if oncomplete.StrictEquals(h.V) {
				body = h.Fn
				break
			}
		}
	}
	_, err = st.Loop.MakeCallbackDirect(req.wrap, obj, oncomplete, body, sv, st.Object(), js.Value{})
	if err := st.Loop.EmitDestroy(req.wrap.ID); err != nil {
		return err
	}
	return err
}

func (st *Stream) updateWriteQueueSize() error {
	return st.Object().Set("writeQueueSize", st.queuedBytes())
}

// Shutdown is uv_shutdown: once the queued writes are done, the write side shuts, and
// req.oncomplete(status) runs.
func (st *Stream) Shutdown(req js.Value) (int, error) {
	if !st.open() || st.unwritable {
		return uvErr("ENOTCONN"), nil
	}
	st.unwritable = true
	w, err := st.Loop.NewAsyncWrap(req, eventloop.Provider("SHUTDOWNWRAP"))
	if err != nil {
		return 0, err
	}
	// The wrap's object is req (a strong Global until the request is done): the request keeps no Value.
	st.shutdown = &request{wrap: w, untrack: st.Loop.TrackRequestWrap(w)}
	st.Activate()
	if len(st.writes) == 0 {
		// uv_shutdown feeds the watcher: the shutdown is the pending phase's, never inside the call.
		st.Handle.Feed(func(*js.Runtime) error {
			if st.shutdown == nil || len(st.writes) > 0 {
				return nil
			}
			return st.R.HandleScope(st.doShutdown)
		})
	}
	return 0, nil
}

// ShutdownGo is Shutdown for Go (a stream layered on this one): done gets the status.
func (st *Stream) ShutdownGo(done func(status int) error) {
	if !st.open() || st.unwritable {
		code := uvErr("ENOTCONN")
		st.Handle.Post(func(*js.Runtime) error { return done(code) })
		return
	}
	st.unwritable = true
	st.shutdown = &request{done: done}
	st.Activate()
	if len(st.writes) == 0 {
		st.Handle.Feed(func(*js.Runtime) error {
			if st.shutdown == nil || len(st.writes) > 0 {
				return nil
			}
			return st.doShutdown()
		})
	}
}

func (st *Stream) doShutdown() error {
	req := st.shutdown
	st.shutdown = nil
	status := 0
	if st.file != nil {
		if err := st.file.shutdown(); err != nil {
			status = uvCode(err)
		}
	} else if net := st.R.Host().Net; net == nil {
		status = uvErr("ENOSYS")
	} else if err := net.Shutdown(st.fd, shutWR); err != nil {
		status = uvCode(err)
	}
	st.settle()
	return st.complete(req, status)
}

// Close is HandleWrap::Close: the descriptor stops being watched and is closed now, the handle
// stops keeping the loop alive, and cb (when a function) runs in the loop's closing phase.
func (st *Stream) Close(cb js.Value) error {
	if st.closing {
		return nil
	}
	if err := st.release(0); err != nil {
		return err
	}
	// Writes still queued are cancelled (uv__stream_destroy reports UV_ECANCELED).
	pending := st.writes
	st.writes = nil
	shutdown := st.shutdown
	st.shutdown = nil
	if cb.IsFunction() {
		onclose, err := st.oncloseKey()
		if err != nil {
			return err
		}
		if err := st.Object().SetKey(onclose, cb); err != nil {
			return err
		}
	}
	// The closing callback runs in a scope of its own: the Values it makes die with it.
	st.Loop.Closing(func() error { return st.R.HandleScope(func() error { return st.closed(pending, shutdown) }) })
	st.syncRef()
	return nil
}

// release is Close's descriptor half; a descriptor below lowest is left open.
func (st *Stream) release(lowest int) error {
	st.closing = true
	st.reading = false
	if st.watcher != nil {
		st.watcher.Stop()
	}
	if st.Hooks.Closed != nil {
		st.Hooks.Closed()
	}
	if st.file != nil {
		if err := st.file.close(); err != nil {
			return err
		}
	}
	st.closeQueued()
	if st.fd >= lowest {
		if err := st.fdio.Close(st.fd); err != nil {
			return err
		}
	}
	st.fd = -1
	return nil
}

// Release closes a handle still open when its environment is freed, running no JS: what is queued
// on it is dropped. The standard streams' descriptors stay open, as uv_close leaves them.
func (st *Stream) Release() {
	if !st.closing {
		st.release(3) // the environment is gone: nothing to report a failure to
	}
}

// oncloseKey is the handle_onclose symbol, the key Close keeps the close callback under.
func (st *Stream) oncloseKey() (js.Value, error) { return oncloseSymbol(st.R) }

// closed is Close's closing-phase half: the cancelled requests complete, the handle closes, and the
// close callback runs.
func (st *Stream) closed(pending []*write, shutdown *request) error {
	canceled := uvErr("ECANCELED")
	for _, w := range pending {
		if err := st.complete(&w.request, canceled); err != nil {
			return err
		}
	}
	if shutdown != nil {
		if err := st.complete(shutdown, canceled); err != nil {
			return err
		}
	}
	st.Handle.Close()
	st.untrack()
	onclose, err := st.oncloseKey()
	if err != nil {
		return err
	}
	fn, err := st.Object().GetKey(onclose)
	if err != nil {
		return err
	}
	if fn.IsFunction() {
		if _, err := st.Loop.MakeCallback(st.Wrap, st.Object(), fn); err != nil {
			return err
		}
	}
	st.Wrap.MakeWeak()
	return st.Loop.EmitDestroy(st.Wrap.ID)
}

func uvErr(code string) int {
	n, _ := builtin.UVErrno(code)
	return n
}

func uvCode(err error) int {
	_, n, _ := builtin.UVError(err)
	return n
}

// UVCode is err's (negative) libuv error number.
func UVCode(err error) int { return uvCode(err) }

// UVErr is the (negative) libuv number of the code ("EINVAL").
func UVErr(code string) int { return uvErr(code) }

// writeData is the bytes a write call gives: a buffer's, viewed (good for the call only, as Base's
// Write takes them), or a string's in an encoding.
func writeData(r *js.Runtime, v js.Value, enc string) []byte {
	if b, ok := r.Bytes(v); ok {
		return b
	}
	codec := buffer.StringCodecByName(enc)
	if codec == nil {
		codec = buffer.StringCodecByName("utf8")
	}
	return codec.Decode(v.String())
}

func streamWrapBinding(r *js.Runtime) (js.Value, error) {
	s := &state{}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	s.binding = o
	prim, err := builtin.Primordials(r)
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := prim.Get("Int32Array")
	if err != nil {
		return js.Value{}, err
	}
	size, err := r.ToValue(kNumStreamBaseStateFields)
	if err != nil {
		return js.Value{}, err
	}
	if s.streamBaseState, err = r.New(ctor, size); err != nil {
		return js.Value{}, err
	}
	// AsyncWrap.prototype: a resource's ids.
	asyncCtor, err := r.NewAPIConstructor("AsyncWrap", func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, nerrors.Throw(r.NewError("TypeError", "Illegal constructor"))
	})
	if err != nil {
		return js.Value{}, err
	}
	if s.asyncProto, err = asyncCtor.Get("prototype"); err != nil {
		return js.Value{}, err
	}
	wrapOf := func(this js.Value) *eventloop.AsyncWrap {
		if st, ok := Of(r, this); ok {
			return st.Wrap
		}
		if d, ok := r.HostData(this); ok {
			switch w := d.(type) {
			case *eventloop.AsyncWrap:
				return w
			case Wrapped:
				return w.AsyncWrap()
			}
		}
		return nil
	}
	if err := methods(r, s.asyncProto, []method{
		{"getAsyncId", func(call js.FunctionCall) (js.Value, error) {
			if w := wrapOf(call.This); w != nil {
				return r.ToValue(w.ID)
			}
			return r.ToValue(-1)
		}},
		{"asyncReset", func(call js.FunctionCall) (js.Value, error) {
			w := wrapOf(call.This)
			if w == nil {
				return js.Value{}, nil
			}
			id := -1.0
			if v := call.Argument(1); v.IsNumber() {
				f, err := v.ToNumber()
				if err != nil {
					return js.Value{}, err
				}
				id = f
			}
			return js.Value{}, w.Reset(call.Argument(0), id)
		}},
		{"getProviderType", func(call js.FunctionCall) (js.Value, error) {
			if w := wrapOf(call.This); w != nil {
				return r.ToValue(w.Provider)
			}
			return r.ToValue(0)
		}},
	}); err != nil {
		return js.Value{}, err
	}
	// HandleWrap.prototype: close, ref, unref, hasRef.
	handleCtor, err := r.NewAPIConstructor("HandleWrap", func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, nerrors.Throw(r.NewError("TypeError", "Illegal constructor"))
	})
	if err != nil {
		return js.Value{}, err
	}
	if s.handleProto, err = handleCtor.Get("prototype"); err != nil {
		return js.Value{}, err
	}
	if err := s.handleProto.SetPrototype(s.asyncProto); err != nil {
		return js.Value{}, err
	}
	if err := methods(r, s.handleProto, []method{
		{"close", func(call js.FunctionCall) (js.Value, error) {
			if st, ok := Of(r, call.This); ok {
				return js.Value{}, st.Close(call.Argument(0))
			}
			if h, ok := handleWrappedOf(r, call.This); ok {
				return js.Value{}, h.CloseHandle(call.Argument(0))
			}
			return js.Value{}, nil
		}},
		{"hasRef", func(call js.FunctionCall) (js.Value, error) {
			if st, ok := Of(r, call.This); ok {
				return r.ToValue(st.refWanted && !st.closing)
			}
			if h, ok := handleWrappedOf(r, call.This); ok {
				return r.ToValue(h.HasRef())
			}
			return r.ToValue(false)
		}},
		{"ref", func(call js.FunctionCall) (js.Value, error) {
			if st, ok := Of(r, call.This); ok {
				st.refWanted = true
				st.syncRef()
			} else if h, ok := handleWrappedOf(r, call.This); ok {
				h.SetRef(true)
			}
			return js.Value{}, nil
		}},
		{"unref", func(call js.FunctionCall) (js.Value, error) {
			if st, ok := Of(r, call.This); ok {
				st.refWanted = false
				st.syncRef()
			} else if h, ok := handleWrappedOf(r, call.This); ok {
				h.SetRef(false)
			}
			return js.Value{}, nil
		}},
	}); err != nil {
		return js.Value{}, err
	}
	// LibuvStreamWrap.prototype: StreamBase's methods and accessors.
	streamCtor, err := r.NewAPIConstructor("LibuvStreamWrap", func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, nerrors.Throw(r.NewError("TypeError", "Illegal constructor"))
	})
	if err != nil {
		return js.Value{}, err
	}
	if s.streamProto, err = streamCtor.Get("prototype"); err != nil {
		return js.Value{}, err
	}
	if err := s.streamProto.SetPrototype(s.handleProto); err != nil {
		return js.Value{}, err
	}
	if err := methods(r, s.streamProto, []method{{"setBlocking", setBlockingMethod(r)}}); err != nil {
		return js.Value{}, err
	}
	if err := AddStreamBaseMethods(r, s.streamProto); err != nil {
		return js.Value{}, err
	}
	// ShutdownWrap and WriteWrap are plain request objects JS makes; a write or shutdown that
	// waits gives one its async identity.
	for _, name := range []string{"ShutdownWrap", "WriteWrap"} {
		c, err := r.NewScopedAPIConstructor(name, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
		if err != nil {
			return js.Value{}, err
		}
		p, err := c.Get("prototype")
		if err != nil {
			return js.Value{}, err
		}
		if err := p.SetPrototype(s.asyncProto); err != nil {
			return js.Value{}, err
		}
		if err := o.Set(name, c); err != nil {
			return js.Value{}, err
		}
	}
	for _, c := range []struct {
		k string
		v any
	}{{"kReadBytesOrError", kReadBytesOrError}, {"kArrayBufferOffset", kArrayBufferOffset},
		{"kBytesWritten", kBytesWritten}, {"kLastWriteWasAsync", kLastWriteWasAsync},
		{"streamBaseState", s.streamBaseState}} {
		if err := o.Set(c.k, c.v); err != nil {
			return js.Value{}, err
		}
	}
	r.SetData(stateKey{}, s)
	return o, nil
}

// baseOf is this's Base, or the TypeError of a method called on something else.
func baseOf(r *js.Runtime, this js.Value) (Base, error) {
	st, ok := BaseOf(r, this)
	if !ok {
		return nil, nerrors.Throw(r.NewError("TypeError", "Illegal invocation"))
	}
	return st, nil
}

// setBlockingMethod is LibuvStreamWrap.prototype.setBlocking.
func setBlockingMethod(r *js.Runtime) js.Func {
	return func(call js.FunctionCall) (js.Value, error) {
		st, err := baseOf(r, call.This)
		if err != nil {
			return js.Value{}, err
		}
		if s, ok := st.(*Stream); ok && s.file != nil {
			s.file.mu.Lock()
			s.file.blocking = call.Argument(0).ToBoolean()
			s.file.mu.Unlock()
			return r.ToValue(0)
		}
		if err := setBlocking(r, st.FD(), call.Argument(0).ToBoolean()); err != nil {
			return r.ToValue(uvCode(err))
		}
		return r.ToValue(0)
	}
}

// AddStreamBaseMethods puts StreamBase's accessors and methods (StreamBase::AddMethods) on proto,
// in node's order, for a stream class whose objects' host data is a Base. They are scoped: a Base
// keeps the request objects it is handed with Keep.
func AddStreamBaseMethods(r *js.Runtime, proto js.Value) error {
	stream := func(this js.Value) (Base, error) { return baseOf(r, this) }
	var writevBuf []byte
	writeString := func(enc string) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			st, err := stream(call.This)
			if err != nil {
				return js.Value{}, err
			}
			n, err := writeReq(st, call.Argument(0), writeData(r, call.Argument(1), enc), call.Argument(2))
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(n)
		}
	}
	for _, a := range []struct {
		name string
		get  func(Base) any
	}{
		{"fd", func(st Base) any { return st.FD() }},
		{"bytesRead", func(st Base) any { return st.Core().BytesRead }},
		{"bytesWritten", func(st Base) any { return st.Core().BytesWritten }},
	} {
		getter, err := r.NewScopedFunction("get "+a.name, func(call js.FunctionCall) (js.Value, error) {
			st, ok := BaseOf(r, call.This)
			if !ok {
				return js.Value{}, nil
			}
			return r.ToValue(a.get(st))
		})
		if err != nil {
			return err
		}
		if err := proto.DefineAccessorProperty(a.name, getter, js.Value{}, false, true); err != nil {
			return err
		}
	}
	if err := methods(r, proto, []method{
		{"readStart", func(call js.FunctionCall) (js.Value, error) {
			st, err := stream(call.This)
			if err != nil {
				return js.Value{}, err
			}
			if s, ok := st.(SyncReader); ok {
				n, err := s.ReadStartSync()
				if err != nil {
					return js.Value{}, err
				}
				return r.ToValue(n)
			}
			return r.ToValue(st.ReadStart())
		}},
		{"readStop", func(call js.FunctionCall) (js.Value, error) {
			st, err := stream(call.This)
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(st.ReadStop())
		}},
		{"shutdown", func(call js.FunctionCall) (js.Value, error) {
			st, err := stream(call.This)
			if err != nil {
				return js.Value{}, err
			}
			n, err := st.Shutdown(call.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(n)
		}},
		{"useUserBuffer", func(call js.FunctionCall) (js.Value, error) {
			st, err := stream(call.This)
			if err != nil {
				return js.Value{}, err
			}
			st.Core().userBuf = call.Argument(0).Keep()
			return js.Value{}, nil
		}},
		{"writev", func(call js.FunctionCall) (js.Value, error) {
			st, err := stream(call.This)
			if err != nil {
				return js.Value{}, err
			}
			chunks := call.Argument(1)
			allBuffers := call.Argument(2).ToBoolean()
			lv, err := chunks.Get("length")
			if err != nil {
				return js.Value{}, err
			}
			l, err := lv.ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			// The chunks' bytes in one buffer, kept for the next writev (Write keeps none of it); a
			// writev the chunks' getters make meanwhile takes a buffer of its own.
			data := writevBuf[:0]
			writevBuf = nil
			step := int64(2)
			if allBuffers {
				step = 1
			}
			for i := int64(0); i < l; i += step {
				c, err := chunks.Get(itoa(i))
				if err != nil {
					return js.Value{}, err
				}
				enc := "buffer"
				if !allBuffers {
					e, err := chunks.Get(itoa(i + 1))
					if err != nil {
						return js.Value{}, err
					}
					enc = e.String()
				}
				data = append(data, writeData(r, c, enc)...)
			}
			n, err := st.Write(call.Argument(0), data)
			if cap(data) <= writevKeep {
				writevBuf = data[:0]
			}
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(n)
		}},
		{"writeBuffer", func(call js.FunctionCall) (js.Value, error) {
			st, err := stream(call.This)
			if err != nil {
				return js.Value{}, err
			}
			n, err := writeReq(st, call.Argument(0), writeData(r, call.Argument(1), "buffer"), call.Argument(2))
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(n)
		}},
		{"writeAsciiString", writeString("latin1")},
		{"writeUtf8String", writeString("utf8")},
		{"writeUcs2String", writeString("utf16le")},
		{"writeLatin1String", writeString("latin1")},
	}); err != nil {
		return err
	}
	if err := proto.Set("isStreamBase", true); err != nil {
		return err
	}
	return addOnread(r, proto)
}

// addOnread puts the onread accessor on proto: the function the stream's reads go to, kept in Go
// as node keeps it in the handle's internal field.
func addOnread(r *js.Runtime, proto js.Value) error {
	getter, err := r.NewScopedFunction("get onread", func(call js.FunctionCall) (js.Value, error) {
		st, ok := BaseOf(r, call.This)
		if !ok {
			return js.Value{}, nil
		}
		return st.Core().onreadFn(), nil
	})
	if err != nil {
		return err
	}
	setter, err := r.NewScopedFunction("set onread", func(call js.FunctionCall) (js.Value, error) {
		st, ok := BaseOf(r, call.This)
		if !ok {
			return js.Value{}, nil
		}
		c, v := st.Core(), call.Argument(0)
		if cm := commonsOf(r); cm != nil && v.StrictEquals(cm.onStreamRead) {
			c.onread, c.onStream = js.Value{}, true
			return js.Value{}, nil
		}
		c.onread, c.onStream = v.Keep(), false
		return js.Value{}, nil
	})
	if err != nil {
		return err
	}
	return proto.DefineAccessorProperty("onread", getter, setter, false, false)
}

type method struct {
	name string
	fn   js.Func
}

// methods puts fns on proto in their order as node's SetProtoMethod does: enumerable, of length 0,
// and refusing `new`.
func methods(r *js.Runtime, proto js.Value, fns []method) error {
	for _, m := range fns {
		f, err := r.NewScopedMethod(m.name, 0, m.fn)
		if err != nil {
			return err
		}
		if err := proto.Set(m.name, f); err != nil {
			return err
		}
	}
	return nil
}

func itoa(i int64) string {
	if i == 0 {
		return "0"
	}
	var b [20]byte
	n := len(b)
	for i > 0 {
		n--
		b[n] = byte('0' + i%10)
		i /= 10
	}
	return string(b[n:])
}
