package hostos

import (
	"bytes"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"
)

// ResidentMemory is libuv's: /proc/self/stat's rss (its 24th field) in pages.
func (realProc) ResidentMemory() (uint64, error) {
	fd, err := unix.Open("/proc/self/stat", unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return 0, err
	}
	defer unix.Close(fd)
	buf := make([]byte, 1024)
	n, err := unix.Read(fd, buf)
	if err != nil {
		return 0, err
	}
	b := buf[:n]
	i := bytes.LastIndexByte(b, ')')
	if i < 0 {
		return 0, syscall.EINVAL
	}
	f := bytes.Fields(b[i+1:]) // from the 3rd field, the state
	if len(f) < 22 {
		return 0, syscall.EINVAL
	}
	pages, err := strconv.ParseUint(string(f[21]), 10, 64)
	if err != nil {
		return 0, syscall.EINVAL
	}
	return pages * uint64(unix.Getpagesize()), nil
}
