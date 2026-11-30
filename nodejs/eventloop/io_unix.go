//go:build unix

package eventloop

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/unix"
)

const cloexec = unix.O_CLOEXEC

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
