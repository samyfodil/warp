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
