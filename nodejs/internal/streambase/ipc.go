package streambase

import (
	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
)

// ipcOOBSize is the room a read keeps for the descriptors sent with it: CMSG_SPACE of libuv's 64
// (UV__CMSG_FD_COUNT), with room to spare.
const ipcOOBSize = 512

// ipc is an IPC pipe's state (a uv_pipe_t made with ipc set): the descriptors its reads received
// that no handle took yet (libuv's accepted_fd and queued_fds), and how a handle takes one.
type ipc struct {
	net    hostos.Net
	accept func(fd int) (js.Value, error)
	fds    []int
	oob    [ipcOOBSize]byte
}

// SetIPC makes st an IPC pipe's stream, as uv_pipe_init with ipc does. A read receives the
// descriptors sent with its bytes; before onread gets the bytes, accept makes the first one waiting
// a handle object, which the stream object's pendingHandle then holds (LibuvStreamWrap::OnUvRead).
// accept returns the zero Value for a descriptor no handle class takes, having closed it. A write can
// send a handle's descriptor with its bytes (WriteHandle).
func (st *Stream) SetIPC(n hostos.Net, accept func(fd int) (js.Value, error)) {
	st.ipc = &ipc{net: n, accept: accept}
}

// IsIPC reports whether st is an IPC pipe's stream (SetIPC).
func (st *Stream) IsIPC() bool { return st.ipc != nil }

// pendingHandle sets the stream object's pendingHandle to a handle of the first descriptor waiting,
// before a read with bytes goes to onread.
func (st *Stream) pendingHandle() error {
	fd := st.ipc.fds[0]
	st.ipc.fds = st.ipc.fds[1:]
	h, err := st.ipc.accept(fd)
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
	for _, fd := range st.ipc.fds {
		st.fdio.Close(fd)
	}
	st.ipc.fds = nil
}

// WriteHandle is Write for an IPC pipe's write that sends the descriptor of handle (a TCP, Pipe or
// UDP handle object) with data, as uv_write2 does. StreamBase tries no write that sends a handle, so
// the write is always async: req.handle holds the handle until it is done. As uv_write2 does, an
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
	rest := append([]byte(nil), data...)
	w, err := st.Loop.NewAsyncWrap(req, eventloop.Provider("WRITEWRAP"))
	if err != nil {
		return 0, err
	}
	wr := &write{request: request{obj: req.Keep(), wrap: w, untrack: st.Loop.TrackRequestWrap(w)}, data: rest, send: send}
	s.setState(st.R, kLastWriteWasAsync, 1)
	if len(st.writes) == 0 {
		n, err := st.writeOut(wr)
		st.BytesWritten += int64(n)
		wr.data = wr.data[n:]
		if err != nil || len(wr.data) == 0 {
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
// handle's descriptor goes with (sendmsg), then the rest as any write's.
func (st *Stream) writeOut(w *write) (int, error) {
	if w.send == nil {
		return st.tryWrite(w.data)
	}
	if w.send.fd < 0 {
		return 0, errBadSendHandle
	}
	n, err := st.sendIPC(w.data, w.send.fd)
	if n <= 0 || err != nil {
		return 0, err
	}
	w.send = nil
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
