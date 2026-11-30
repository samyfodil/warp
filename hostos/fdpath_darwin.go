package hostos

import (
	"unsafe"

	"golang.org/x/sys/unix"
)

// FdPath is fcntl(F_GETPATH), which fills a MAXPATHLEN buffer.
func (realProc) FdPath(fd int) (string, error) {
	var buf [unix.PathMax]byte
	if _, _, e := unix.Syscall(unix.SYS_FCNTL, uintptr(fd), unix.F_GETPATH, uintptr(unsafe.Pointer(&buf[0]))); e != 0 {
		return "", e
	}
	return unix.ByteSliceToString(buf[:]), nil
}
