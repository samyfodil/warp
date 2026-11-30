package hostos

import (
	"strconv"
	"unsafe"

	"golang.org/x/sys/unix"
)

// ChmodAt is glibc's fchmodat: fchmodat2(2) for AT_SYMLINK_NOFOLLOW, and where the kernel lacks it
// the file opened O_PATH without following, refused as a link (EOPNOTSUPP), changed through
// /proc/self/fd.
func (realFs) ChmodAt(name string, mode uint32, follow bool) error {
	if follow {
		return unix.Chmod(name, mode)
	}
	err := unix.Fchmodat(unix.AT_FDCWD, name, mode, unix.AT_SYMLINK_NOFOLLOW)
	if err != unix.EOPNOTSUPP {
		return err
	}
	fd, err := unix.Open(name, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	if st.Mode&unix.S_IFMT == unix.S_IFLNK {
		return unix.EOPNOTSUPP
	}
	return unix.Chmod("/proc/self/fd/"+strconv.Itoa(fd), mode)
}

// Futimens is futimens(3), utimensat(2) of the descriptor with no path.
func (realProc) Futimens(fd int, times *[2]Timespec) error {
	var p unsafe.Pointer
	if ts := unixTimes(times); ts != nil {
		p = unsafe.Pointer(&ts[0])
	}
	if _, _, e := unix.Syscall6(unix.SYS_UTIMENSAT, uintptr(fd), 0, uintptr(p), 0, 0, 0); e != 0 {
		return e
	}
	return nil
}
