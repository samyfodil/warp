//go:build unix

package eventloop

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/unix"
)

const cloexec = unix.O_CLOEXEC

// A Unix host's readiness queue is woken through the wake pipe.
func newWakingQueue(hostos.Process) wakingQueue { return nil }

func setNonblock(proc hostos.Process, fd int) error {
	p, ok := proc.(hostos.FileControl)
	if !ok {
		return syscall.ENOSYS
	}
	fl, err := p.Fcntl(fd, unix.F_GETFL, 0)
	if err != nil {
		return err
	}
	_, err = p.Fcntl(fd, unix.F_SETFL, fl|unix.O_NONBLOCK)
	return err
}
