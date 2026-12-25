package streambase

import (
	"runtime"

	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/jsonw"
)

// A stream's libuv handle as a diagnostic report shows it (WalkHandle): its type, a TCP socket's,
// a pipe's, a terminal's or a UDP socket's, and that type's fields.

// UVClass is a stream class that writes its handle's report fields itself, everything after the
// handle's address; a stream of no such class is a terminal's.
type UVClass interface {
	UVReport(w *jsonw.Writer, excludeNetwork bool)
}

func (st *Stream) UVType() string {
	if p := st.Wrap.Provider; p >= 0 && p < len(eventloop.Providers) {
		switch eventloop.Providers[p] {
		case "TCPWRAP", "TCPSERVERWRAP":
			return "tcp"
		case "PIPEWRAP", "PIPESERVERWRAP":
			return "pipe"
		case "TTYWRAP":
			return "tty"
		case "UDPWRAP":
			return "udp"
		}
	}
	return "unknown"
}

// UVActive is uv_is_active: the handle has something to do, and is not closing.
func (st *Stream) UVActive() bool { return st.active && !st.closing }

func (st *Stream) UVReport(w *jsonw.Writer, excludeNetwork bool) {
	if c, ok := st.Ext.(UVClass); ok {
		c.UVReport(w, excludeNetwork)
		return
	}
	if cols, rows, err := builtin.WindowSize(st.R, st.FD()); err == nil {
		w.Int("width", int64(cols))
		w.Int("height", int64(rows))
	}
	st.ReportFd(w)
	st.ReportStream(w, st.file != nil && st.file.rd != nil, st.file != nil && st.file.wr != nil)
}

// ReportFd writes the handle's descriptor (uv_fileno, which fails once it closes), which a report
// leaves out on Windows.
func (st *Stream) ReportFd(w *jsonw.Writer) {
	if runtime.GOOS != "windows" && !st.closing {
		eventloop.ReportFd(w, st.FD())
	}
}

// ReportStream writes a stream handle's write queue in bytes and whether it reads and writes
// (uv_is_readable, uv_is_writable): readable and writable are the directions its class opened it
// for, which its end, a shutdown and closing take away.
func (st *Stream) ReportStream(w *jsonw.Writer, readable, writable bool) {
	w.Uint("writeQueueSize", uint64(st.queuedBytes()))
	w.Bool("readable", readable && !st.eof && !st.closing)
	w.Bool("writable", writable && !st.unwritable && !st.closing)
}

// IsFile reports that the stream's bytes are a host file's (OpenFile).
func (st *Stream) IsFile() bool { return st.file != nil }

// queuedBytes is libuv's write_queue_size: the bytes the queued writes have still to write.
func (st *Stream) queuedBytes() int {
	n := 0
	for _, w := range st.writes {
		n += len(w.data) + w.writing
	}
	return n
}
