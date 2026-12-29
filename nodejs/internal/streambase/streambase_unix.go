//go:build unix

package streambase

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"golang.org/x/sys/unix"
)

const shutWR = unix.SHUT_WR

// setBlocking is uv_stream_set_blocking: O_NONBLOCK cleared or set.
func setBlocking(r *js.Runtime, fd int, blocking bool) error {
	p, ok := r.Host().Proc.(hostos.FileControl)
	if !ok {
		return syscall.ENOSYS
	}
	fl, err := p.Fcntl(fd, unix.F_GETFL, 0)
	if err != nil {
		return err
	}
	if blocking {
		fl &^= unix.O_NONBLOCK
	} else {
		fl |= unix.O_NONBLOCK
	}
	_, err = p.Fcntl(fd, unix.F_SETFL, fl)
	return err
}

// writing is the bytes of the stream's last write that the descriptor still writes: none, as a
// write it took here is written.
func (st *Stream) writing() (int, error) { return 0, nil }

// readErr is a read's error as libuv reports it, the system's own on Unix.
func readErr(err error) error { return err }
