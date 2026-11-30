//go:build linux || darwin

package hostos

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// realNet is the host's own sockets.
type realNet struct{}

// nonblockCloexec makes a new descriptor non-blocking and closed on exec, where the system call
// could not do it at once.
func nonblockCloexec(fd int) error {
	unix.CloseOnExec(fd)
	return unix.SetNonblock(fd, true)
}

func (realNet) Listen(fd, backlog int) error { return unix.Listen(fd, backlog) }
func (realNet) Shutdown(fd, how int) error   { return unix.Shutdown(fd, how) }

func (realNet) Getsockopt(fd, level, opt, size int) ([]byte, error) {
	buf := make([]byte, max(size, 1))
	n := uint32(size)
	_, _, e := unix.Syscall6(unix.SYS_GETSOCKOPT, uintptr(fd), uintptr(level), uintptr(opt),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)), 0)
	if e != 0 {
		return nil, e
	}
	return buf[:min(int(n), size)], nil
}

func (realNet) Setsockopt(fd, level, opt int, val []byte, nullLen int) error {
	var p unsafe.Pointer
	n := len(val)
	if val == nil {
		n = nullLen
	} else if len(val) > 0 {
		p = unsafe.Pointer(&val[0])
	}
	_, _, e := unix.Syscall6(unix.SYS_SETSOCKOPT, uintptr(fd), uintptr(level), uintptr(opt), uintptr(p), uintptr(n), 0)
	if e != 0 {
		return e
	}
	return nil
}

// errnoOf is a system call's error as an Errno, nil for none.
func errnoOf(e syscall.Errno) error {
	if e != 0 {
		return e
	}
	return nil
}

func realNetOrNil() Net { return realNet{} }
