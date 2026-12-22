package net

import (
	"runtime"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/internal/jsonw"
)

// A socket's libuv handle as a diagnostic report shows it (WalkHandle): a TCP or UDP socket's
// endpoints, a pipe's paths, the socket's buffer sizes, its descriptor, and its queued writes.

func (t *conn) UVReport(w *jsonw.Writer, excludeNetwork bool) {
	fd := t.FD()
	if t.delayed != nil {
		fd = -1 // the names report a bind's delayed error
	}
	if t.kind == kindTCP {
		eventloop.ReportEndpoints(w, t.net, fd, excludeNetwork)
	} else {
		pipeEndpoint(w, "localEndpoint", fd, t.net.Getsockname)
		pipeEndpoint(w, "remoteEndpoint", fd, t.net.Getpeername)
	}
	if t.kind == kindTCP || runtime.GOOS != "windows" {
		reportBufferSizes(w, t.net, t.FD())
	}
	t.ReportFd(w)
	// libuv opens a socket to read and write as it connects, accepts or opens it, and a child's
	// pipe; a server's for neither.
	ends := t.IsFile() || !t.listening && t.FD() >= 0 && (t.connection || t.connecting != nil)
	t.ReportStream(w, ends, ends)
}

func (u *udp) UVReport(w *jsonw.Writer, excludeNetwork bool) {
	eventloop.ReportEndpoints(w, u.net, u.Fd(), excludeNetwork)
	reportBufferSizes(w, u.net, u.Fd())
	u.ReportFd(w)
	size := 0
	for _, s := range u.sends {
		size += s.size
	}
	w.Uint("writeQueueSize", uint64(size))
	w.Uint("writeQueueCount", uint64(len(u.sends)))
}

// pipeEndpoint writes a pipe's name of one end (uv_pipe_getsockname, uv_pipe_getpeername): its path,
// or null for an end with none, as an unnamed socket's.
func pipeEndpoint(w *jsonw.Writer, key string, fd int, get func(int) (hostos.Sockaddr, error)) {
	if fd >= 0 {
		if sa, err := get(fd); err == nil {
			if un, ok := sa.(*hostos.SockaddrUnix); ok && un.Name != "" {
				w.Str(key, un.Name)
				return
			}
		}
	}
	w.Null(key)
}

// reportBufferSizes writes the socket's send and receive buffer sizes (uv_send_buffer_size and
// uv_recv_buffer_size with 0, which read them), 0 where they cannot be read.
func reportBufferSizes(w *jsonw.Writer, n hostos.Net, fd int) {
	send, recv := 0, 0
	if fd >= 0 {
		send, _ = bufferSize(n, fd, false, 0)
		recv, _ = bufferSize(n, fd, true, 0)
	}
	w.Int("sendBufferSize", int64(send))
	w.Int("recvBufferSize", int64(recv))
}
