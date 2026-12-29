package streambase

import (
	"errors"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"golang.org/x/sys/windows"
)

// SD_SEND.
const shutWR = 1

// setBlocking is uv_stream_set_blocking, which Windows has for pipes only.
func setBlocking(r *js.Runtime, fd int, blocking bool) error {
	ps, ok := r.Host().Net.(hostos.PipeStreams)
	if !ok {
		return syscall.EINVAL
	}
	return ps.PipeSetBlocking(fd, blocking)
}

// writing is the bytes of the stream's last write that its pipe still writes, and once it is
// written, the error it met (hostos.PipeStreams.PipeWriting).
func (st *Stream) writing() (int, error) {
	if ps, ok := st.R.Host().Net.(hostos.PipeStreams); ok && st.file == nil {
		return ps.PipeWriting(st.fd)
	}
	return 0, nil
}

// readErr is a read's error as libuv's TCP stream reports it: WSAECONNABORTED, which Windows gives
// a read once its connection was reset, is ECONNRESET there (src/win/tcp.c), as Unix reports it.
func readErr(err error) error {
	if errors.Is(err, windows.WSAECONNABORTED) {
		return syscall.Errno(windows.WSAECONNRESET)
	}
	return err
}
