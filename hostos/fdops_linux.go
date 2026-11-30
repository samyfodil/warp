package hostos

import (
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func statMtime(st *syscall.Stat_t) time.Time {
	return time.Unix(int64(st.Mtim.Sec), int64(st.Mtim.Nsec))
}

func (realProc) Pipe(flags int) (File, File, error) {
	var p [2]int
	if err := unix.Pipe2(p[:], flags); err != nil {
		return nil, nil, err
	}
	return fdFile(p[0], "|0"), fdFile(p[1], "|1"), nil
}

func (realProc) Eventfd(initval uint, flags int) (File, error) {
	fd, err := unix.Eventfd(initval, flags)
	if err != nil {
		return nil, err
	}
	return fdFile(fd, "eventfd"), nil
}

func (realProc) MemfdCreate(name string, flags int) (File, error) {
	fd, err := unix.MemfdCreate(name, flags)
	if err != nil {
		return nil, err
	}
	return fdFile(fd, "memfd:"+name), nil
}

func (realProc) PidfdOpen(pid, flags int) (File, error) {
	fd, err := unix.PidfdOpen(pid, flags)
	if err != nil {
		return nil, err
	}
	return fdFile(fd, "pidfd"), nil
}

func (realProc) EpollCreate(flags int) (File, error) {
	fd, err := unix.EpollCreate1(flags)
	if err != nil {
		return nil, err
	}
	return fdFile(fd, "epoll"), nil
}

func (realProc) EpollCtl(epfd, op, fd int, ev *EpollEvent) error {
	var e *unix.EpollEvent
	if ev != nil {
		e = &unix.EpollEvent{Events: ev.Events, Fd: ev.Fd}
	}
	return unix.EpollCtl(epfd, op, fd, e)
}

func (realProc) EpollWait(epfd int, events []EpollEvent, timeout int) (int, error) {
	// An event loop waits with each turn: the kernel's events go through a stack array, not a new
	// slice each time, up to its size.
	var buf [128]unix.EpollEvent
	evs := buf[:min(len(events), len(buf))]
	if len(events) > len(buf) {
		evs = make([]unix.EpollEvent, len(events))
	}
	n, err := unix.EpollWait(epfd, evs, timeout)
	for i := 0; i < n; i++ {
		events[i] = EpollEvent{Events: evs[i].Events, Fd: evs[i].Fd}
	}
	return n, err
}

// Preadv and Pwritev are preadv2(2) and pwritev2(2).
func (realProc) Preadv(fd int, bufs [][]byte, off int64, flags int) (int, error) {
	return unix.Preadv2(fd, bufs, off, flags)
}

func (realProc) Pwritev(fd int, bufs [][]byte, off int64, flags int) (int, error) {
	return unix.Pwritev2(fd, bufs, off, flags)
}

func (realProc) Sendfile(out, in int, off *int64, count int) (int, error) {
	return unix.Sendfile(out, in, off, count)
}

func (realProc) Splice(in int, inOff *int64, out int, outOff *int64, n, flags int) (int, error) {
	k, err := unix.Splice(in, inOff, out, outOff, n, flags)
	return int(k), err
}

func (realProc) CopyFileRange(in int, inOff *int64, out int, outOff *int64, n, flags int) (int, error) {
	return unix.CopyFileRange(in, inOff, out, outOff, n, flags)
}

func (realProc) PosixFadvise(fd int, off, n int64, advice int) error {
	return unix.Fadvise(fd, off, n, advice)
}

// PosixFallocate is glibc's posix_fallocate: fallocate(2), and where the file system has none, a
// byte written in each block of the range that does not hold data yet.
func (realProc) PosixFallocate(fd int, off, n int64) error {
	if off < 0 || n < 0 {
		return syscall.EINVAL
	}
	err := unix.Fallocate(fd, 0, off, n)
	if err != unix.EOPNOTSUPP {
		return err
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	if st.Mode&unix.S_IFMT == unix.S_IFIFO {
		return syscall.ESPIPE
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		return syscall.ENODEV
	}
	if fl, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0); err == nil && fl&unix.O_APPEND != 0 {
		return syscall.EBADF
	}
	inc := int64(st.Blksize)
	if inc <= 0 || inc&(inc-1) != 0 {
		inc = 4096
	}
	for off += (n - 1) % inc; n > 0; off += inc {
		n -= inc
		if off < st.Size {
			var c [1]byte
			k, err := unix.Pread(fd, c[:], off)
			if err != nil {
				return err
			}
			if k == 1 && c[0] != 0 {
				continue
			}
		}
		if k, err := unix.Pwrite(fd, []byte{0}, off); err != nil {
			return err
		} else if k != 1 {
			return syscall.EIO
		}
	}
	return nil
}

func (realProc) ClockGettime(id int) (Timespec, error) {
	var ts unix.Timespec
	if err := unix.ClockGettime(int32(id), &ts); err != nil {
		return Timespec{}, err
	}
	return Timespec{Sec: int64(ts.Sec), Nsec: int64(ts.Nsec)}, nil
}
