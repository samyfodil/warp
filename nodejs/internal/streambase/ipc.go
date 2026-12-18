package streambase

import (
	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
)

// ipc is an IPC pipe's state (a uv_pipe_t made with ipc set): the handles its reads received that
// no handle object took yet (libuv's accepted_fd and queued_fds, or pending_ipc_info on Windows),
// how a handle object takes one, and the process at the other end where the spawn that made the
// pipe knows it (libuv's ipc_remote_pid; Windows sends a socket for that process).
type ipc struct {
	ipcOS
	net    hostos.Net
	accept func(Received) (js.Value, error)
	got    []Received
	peer   uint32
}

// Received is a handle an IPC pipe's read took: its descriptor, and what a Windows frame tells of
// its socket: whether it was sent as a connection, and the error the sender's socket kept for its
// next call (libuv's delayed_error).
type Received struct {
	Fd         int
	Connection bool
	Delayed    error
}

// SetIPC makes st an IPC pipe's stream, as uv_pipe_init with ipc does. A read receives the handles
// sent with its bytes; before onread gets the bytes, accept makes the first one waiting a handle
// object, which the stream object's pendingHandle then holds (LibuvStreamWrap::OnUvRead). accept
// returns the zero Value for a descriptor no handle class takes, having closed it. A write can send a
// handle with its bytes (WriteHandle).
func (st *Stream) SetIPC(n hostos.Net, accept func(Received) (js.Value, error)) {
	st.ipc = &ipc{net: n, accept: accept}
}

// SetIPCPeer names the process at the other end of an IPC pipe, as uv_spawn does for the parent's
// end of a child's.
func (st *Stream) SetIPCPeer(pid int) {
	if st.ipc != nil {
		st.ipc.peer = uint32(pid)
	}
}

// IsIPC reports whether st is an IPC pipe's stream (SetIPC).
func (st *Stream) IsIPC() bool { return st.ipc != nil }

// pendingHandle sets the stream object's pendingHandle to a handle of the first descriptor waiting,
// before a read with bytes goes to onread.
func (st *Stream) pendingHandle() error {
	got := st.ipc.got[0]
	st.ipc.got = st.ipc.got[1:]
	h, err := st.ipc.accept(got)
	if err != nil || !h.IsObject() {
		return err
	}
	return st.Object().Set("pendingHandle", h)
}

// closeQueued closes the descriptors no handle took, as uv_close does an IPC pipe's queued ones.
func (st *Stream) closeQueued() {
	if st.ipc == nil {
		return
	}
	for _, got := range st.ipc.got {
		st.fdio.Close(got.Fd)
	}
	st.ipc.got = nil
}

// WriteHandle is Write for an IPC pipe's write that sends handle (a TCP, Pipe or UDP handle object;
// a TCP one's socket on Windows) with data, as uv_write2 does: a handle that cannot go fails the
// call. StreamBase tries no write that sends a handle, so the write is always async: req.handle
// holds the handle until it is done. As uv_write2 does, an
// empty queue's write goes out at once, so the descriptor leaves before the loop can read what
// arrives on it; the request completes from the loop.
func (st *Stream) WriteHandle(req js.Value, data []byte, handle js.Value) (int, error) {
	s, err := getState(st.R)
	if err != nil {
		return 0, err
	}
	s.setState(st.R, kBytesWritten, int32(len(data)))
	send, ok := Of(st.R, handle)
	if !ok {
		return uvErr("EINVAL"), nil
	}
	if err := req.Set("handle", handle); err != nil {
		return 0, err
	}
	if !st.open() {
		return uvErr("EBADF"), nil
	}
	if st.unwritable {
		return uvErr("EPIPE"), nil
	}
	xfer, err := st.exportHandle(send)
	if err != nil {
		return uvCode(err), nil
	}
	rest := append([]byte(nil), data...)
	w, err := st.Loop.NewAsyncWrap(req, eventloop.Provider("WRITEWRAP"))
	if err != nil {
		return 0, err
	}
	wr := &write{request: request{obj: req.Keep(), wrap: w, untrack: st.Loop.TrackRequestWrap(w)}, data: rest, send: send, xfer: xfer}
	s.setState(st.R, kLastWriteWasAsync, 1)
	if len(st.writes) == 0 {
		n, err := st.writeOut(wr)
		st.BytesWritten += int64(n)
		wr.data = wr.data[n:]
		if err == nil && len(wr.data) == 0 {
			wr.writing, err = st.writing()
		}
		if err != nil || len(wr.data) == 0 && wr.writing == 0 {
			status := 0
			if err != nil {
				status = uvCode(err)
			}
			st.Handle.Post(func(*js.Runtime) error { return st.complete(&wr.request, status) })
			return 0, nil
		}
	}
	st.writes = append(st.writes, wr)
	return st.queued()
}

// writeOut writes what the descriptor takes of w: first, when w sends a handle, the bytes the
// handle goes with, then the rest as any write's.
func (st *Stream) writeOut(w *write) (int, error) {
	if w.send == nil {
		return st.tryWrite(w.data)
	}
	n, sent, err := st.sendIPC(w)
	if !sent || err != nil {
		return 0, err
	}
	w.send, w.xfer = nil, nil
	if n == len(w.data) {
		return n, nil
	}
	m, err := st.tryWrite(w.data[n:])
	return n + m, err
}

// writeReq is StreamBase's write of data for req, sending handle's descriptor with it when the
// stream is an IPC pipe's and handle an object (writeBuffer's and the string writes' third argument).
func writeReq(st Base, req js.Value, data []byte, handle js.Value) (int, error) {
	if s, ok := st.(*Stream); ok && s.ipc != nil && handle.IsObject() {
		return s.WriteHandle(req, data, handle)
	}
	return st.Write(req, data)
}
