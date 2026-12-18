//go:build unix

package streambase

import (
	"errors"
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

// ipcOOBSize is the room a read keeps for the descriptors sent with it: CMSG_SPACE of libuv's 64
// (UV__CMSG_FD_COUNT), with room to spare.
const ipcOOBSize = 512

type ipcOS struct {
	oob [ipcOOBSize]byte
}

// ipcXfer: a Unix pipe sends a handle's descriptor itself, when the write goes out.
type ipcXfer struct{}

// errBadSendHandle is a write's handle closed before its descriptor was sent (libuv's UV_EBADF).
var errBadSendHandle = syscall.EBADF

// recvIPC is an IPC pipe's read (uv__read): recvmsg, its descriptors queued close-on-exec.
func (st *Stream) recvIPC(buf []byte) (int, error) {
	n, oobn, _, _, err := st.ipc.net.Recvmsg(st.fd, buf, st.ipc.oob[:], hostos.MsgCmsgCloexec)
	if err != nil {
		return n, err
	}
	if oobn > 0 {
		for _, fd := range hostos.ParseRights(st.ipc.oob[:oobn]) {
			st.ipc.got = append(st.ipc.got, Received{Fd: fd})
		}
	}
	return n, nil
}

// exportHandle is uv_write2's check of the handle a write sends: it must have a descriptor.
func (st *Stream) exportHandle(send *Stream) (*ipcXfer, error) {
	if send.fd < 0 {
		return nil, syscall.EBADF
	}
	return nil, nil
}

// sendIPC sends what the descriptor takes of w's data with its handle's descriptor (sendmsg with
// SCM_RIGHTS); sent is false while it takes nothing.
func (st *Stream) sendIPC(w *write) (n int, sent bool, err error) {
	if w.send.fd < 0 {
		return 0, false, errBadSendHandle
	}
	rights := hostos.UnixRights(w.send.fd)
	for {
		n, err := st.ipc.net.Sendmsg(st.fd, w.data, rights, nil, 0)
		switch {
		case errors.Is(err, syscall.EINTR):
			continue
		case hostos.WouldBlock(err):
			return 0, false, nil
		}
		return n, err == nil, err
	}
}

// writeIPC is a write on an IPC pipe that sends no handle: the bytes as any stream's.
func (st *Stream) writeIPC(data []byte) (int, error) { return st.writeFd(data) }
