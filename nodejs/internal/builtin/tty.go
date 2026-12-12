package builtin

import (
	"io/fs"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

// The terminal and handle queries of program descriptors (docs/57): each descriptor's host file,
// and the host's own descriptor under it for the host's terminal control (hostos.TTY) and sockets.

// hostTTY is program descriptor fd's host descriptor and the host's terminal control; false when
// either is missing.
func hostTTY(r *js.Runtime, fd int) (hostos.TTY, int, bool) {
	st := nodehost.Of(r)
	d, err := st.Get(fd)
	if err != nil {
		return nil, 0, false
	}
	h, ok := d.HostFd()
	if !ok {
		return nil, 0, false
	}
	t, ok := st.Host.Proc.(hostos.TTY)
	return t, h, ok
}

// IsTerminal reports whether descriptor fd is a terminal (isatty).
func IsTerminal(r *js.Runtime, fd int) bool {
	t, h, ok := hostTTY(r, fd)
	return ok && t.IsTerminal(h)
}

// WindowSize is the terminal's [columns, rows] (uv_tty_get_winsize).
func WindowSize(r *js.Runtime, fd int) (int, int, error) {
	t, h, ok := hostTTY(r, fd)
	if !ok {
		return 0, 0, syscall.EBADF
	}
	return t.WindowSize(h)
}

// SetRawMode is uv_tty_set_mode: raw, or back to the mode the terminal had before.
func SetRawMode(r *js.Runtime, fd int, raw bool) error {
	t, h, ok := hostTTY(r, fd)
	if !ok {
		return syscall.EBADF
	}
	return t.SetRawMode(h, raw)
}

// HandleType is internal/util's guessHandleType(fd): "TCP", "TTY", "UDP", "FILE", "PIPE" or
// "UNKNOWN".
func HandleType(r *js.Runtime, fd int) string {
	return [...]string{"TCP", "TTY", "UDP", "FILE", "PIPE", "UNKNOWN"}[guessHandleType(r, fd)]
}

// guessHandleType is uv_guess_handle: what kind of handle descriptor fd is, from its host file's
// type; a socket's kind is its type and family, from the host's network.
func guessHandleType(r *js.Runtime, fd int) int {
	if fd < 0 {
		return handleUnknown
	}
	st := nodehost.Of(r)
	d, err := st.Get(fd)
	if err != nil {
		return handleUnknown
	}
	fi, err := d.File.Stat()
	if err != nil {
		return handleUnknown
	}
	m := fi.Mode()
	switch {
	case m.IsRegular():
		return handleFile
	case m&fs.ModeCharDevice != 0:
		if IsTerminal(r, fd) {
			return handleTTY
		}
		return handleFile // character devices like /dev/null
	case m&fs.ModeNamedPipe != 0:
		return handlePipe
	case m&fs.ModeSocket != 0:
		h, ok := d.HostFd()
		if !ok || st.Host.Net == nil {
			return handleUnknown
		}
		return socketHandleType(st.Host.Net, h)
	}
	return handleUnknown
}
