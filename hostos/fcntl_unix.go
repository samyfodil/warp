//go:build linux || darwin

package hostos

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"
)

func (realProc) Fcntl(fd, cmd, arg int) (int, error) { return unix.FcntlInt(uintptr(fd), cmd, arg) }

func (realProc) FcntlBuf(fd, cmd int, buf []byte) (int, error) {
	r, _, e := unix.Syscall(unix.SYS_FCNTL, uintptr(fd), uintptr(cmd), uintptr(bufPtr(buf)))
	runtime.KeepAlive(buf)
	return int(r), errnoOf(e)
}

func (realProc) Lock(fd, cmd int, lk *Flock) error {
	l := unix.Flock_t{Type: lk.Type, Whence: lk.Whence, Start: lk.Start, Len: lk.Len, Pid: lk.Pid}
	if err := unix.FcntlFlock(uintptr(fd), cmd, &l); err != nil {
		return err
	}
	*lk = Flock{Type: l.Type, Whence: l.Whence, Start: l.Start, Len: l.Len, Pid: l.Pid}
	return nil
}

func (realProc) Ioctl(fd int, req uint, arg int) (int, error) {
	r, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), uintptr(req), uintptr(arg))
	return int(r), errnoOf(e)
}

func (realProc) IoctlBuf(fd int, req uint, buf []byte) (int, error) {
	r, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), uintptr(req), uintptr(bufPtr(buf)))
	runtime.KeepAlive(buf)
	return int(r), errnoOf(e)
}

func (realProc) Flock(fd, how int) error { return unix.Flock(fd, how) }

func bufPtr(buf []byte) unsafe.Pointer {
	if len(buf) == 0 {
		return nil
	}
	return unsafe.Pointer(&buf[0])
}
