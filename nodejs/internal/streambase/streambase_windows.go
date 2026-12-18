package streambase

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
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
