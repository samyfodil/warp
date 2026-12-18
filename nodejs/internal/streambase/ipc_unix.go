//go:build unix

package streambase

import (
	"errors"
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

// errBadSendHandle is a write's handle closed before its descriptor was sent (libuv's UV_EBADF).
var errBadSendHandle = syscall.EBADF

// recvIPC is an IPC pipe's read (uv__read): recvmsg, its descriptors queued close-on-exec.
func (st *Stream) recvIPC(buf []byte) (int, error) {
	n, oobn, _, _, err := st.ipc.net.Recvmsg(st.fd, buf, st.ipc.oob[:], hostos.MsgCmsgCloexec)
	if err != nil {
		return n, err
	}
	if oobn > 0 {
		st.ipc.fds = append(st.ipc.fds, hostos.ParseRights(st.ipc.oob[:oobn])...)
	}
	return n, nil
}

// sendIPC sends what the descriptor takes of data with fd (sendmsg with SCM_RIGHTS); 0 when it
// takes nothing yet.
func (st *Stream) sendIPC(data []byte, fd int) (int, error) {
	rights := hostos.UnixRights(fd)
	for {
		n, err := st.ipc.net.Sendmsg(st.fd, data, rights, nil, 0)
		switch {
		case errors.Is(err, syscall.EINTR):
			continue
		case hostos.WouldBlock(err):
			return 0, nil
		}
		return n, err
	}
}
