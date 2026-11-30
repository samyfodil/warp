package hostos

import (
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

func statMtime(st *syscall.Stat_t) time.Time {
	return time.Unix(int64(st.Mtimespec.Sec), int64(st.Mtimespec.Nsec))
}

// ClockGettime has no clock on macOS beyond those the engine reads itself: x/sys calls no
// clock_gettime there.
func (realProc) ClockGettime(int) (Timespec, error) { return Timespec{}, syscall.ENOSYS }

// Pipe is pipe(2), close-on-exec for O_CLOEXEC: macOS has no pipe2.
func (realProc) Pipe(flags int) (File, File, error) {
	if flags&^unix.O_CLOEXEC != 0 {
		return nil, nil, syscall.EINVAL
	}
	var p [2]int
	if err := unix.Pipe(p[:]); err != nil {
		return nil, nil, err
	}
	if flags&unix.O_CLOEXEC != 0 {
		unix.CloseOnExec(p[0])
		unix.CloseOnExec(p[1])
	}
	return fdFile(p[0], "|0"), fdFile(p[1], "|1"), nil
}

// Preadv and Pwritev take no flags: macOS has no preadv2.
func (realProc) Preadv(fd int, bufs [][]byte, off int64, flags int) (int, error) {
	if flags != 0 {
		return 0, syscall.EINVAL
	}
	return unix.Preadv(fd, bufs, off)
}

func (realProc) Pwritev(fd int, bufs [][]byte, off int64, flags int) (int, error) {
	if flags != 0 {
		return 0, syscall.EINVAL
	}
	return unix.Pwritev(fd, bufs, off)
}

// Kqueue is close-on-exec.
func (realProc) Kqueue() (File, error) {
	kq, err := unix.Kqueue()
	if err != nil {
		return nil, err
	}
	unix.CloseOnExec(kq)
	return fdFile(kq, "kqueue"), nil
}

// keventBufs are mapped kevent arrays Kevent has finished with, for the next call: an event loop
// arms and waits with a Kevent each time, and a map and an unmap around every one tripled its
// system calls. At most maxKeventBufs wait; more in flight at once are unmapped after.
var keventBufs struct {
	sync.Mutex
	free [][]byte
}

const maxKeventBufs = 8

func (realProc) Kevent(kq int, changes, events []Kevent, timeout *Timespec) (int, error) {
	// struct kevent's udata is a pointer in x/sys; a number in it must not be in Go's memory, where
	// the collector would read it as one.
	buf, err := takeKeventBuf((len(changes) + len(events)) * int(unsafe.Sizeof(unix.Kevent_t{})))
	if err != nil {
		return 0, err
	}
	defer putKeventBuf(buf)
	all := unsafe.Slice((*unix.Kevent_t)(unsafe.Pointer(&buf[0])), len(changes)+len(events))
	chl, evl := all[:len(changes)], all[len(changes):]
	for i, c := range changes {
		chl[i].Ident, chl[i].Filter, chl[i].Flags, chl[i].Fflags, chl[i].Data = c.Ident, c.Filter, c.Flags, c.Fflags, c.Data
		*(*uint64)(unsafe.Pointer(&chl[i].Udata)) = c.Udata
	}
	var ts *unix.Timespec
	if timeout != nil {
		ts = &unix.Timespec{Sec: timeout.Sec, Nsec: timeout.Nsec}
	}
	n, err := unix.Kevent(kq, chl, evl, ts)
	for i := 0; i < n; i++ {
		e := &evl[i]
		events[i] = Kevent{Ident: e.Ident, Filter: e.Filter, Flags: e.Flags, Fflags: e.Fflags, Data: e.Data,
			Udata: *(*uint64)(unsafe.Pointer(&e.Udata))}
	}
	return n, err
}

// takeKeventBuf is a mapped buffer of at least size bytes, a free one when one is big enough.
func takeKeventBuf(size int) ([]byte, error) {
	size = max(size, 4096)
	keventBufs.Lock()
	for i, b := range keventBufs.free {
		if len(b) >= size {
			last := len(keventBufs.free) - 1
			keventBufs.free[i] = keventBufs.free[last]
			keventBufs.free[last] = nil
			keventBufs.free = keventBufs.free[:last]
			keventBufs.Unlock()
			return b, nil
		}
	}
	keventBufs.Unlock()
	return unix.Mmap(-1, 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_ANON|unix.MAP_PRIVATE)
}

func putKeventBuf(b []byte) {
	keventBufs.Lock()
	if len(keventBufs.free) < maxKeventBufs {
		keventBufs.free = append(keventBufs.free, b)
		b = nil
	}
	keventBufs.Unlock()
	if b != nil {
		unix.Munmap(b)
	}
}

func (realProc) SendfileHeaders(in, out int, off int64, count int64, headers, trailers [][]byte, flags int) (int64, error) {
	iovs := func(bufs [][]byte) []unix.Iovec {
		vec := make([]unix.Iovec, len(bufs))
		for i, b := range bufs {
			if len(b) > 0 {
				vec[i].Base = &b[0]
			}
			vec[i].SetLen(len(b))
		}
		return vec
	}
	hdrs, trls := iovs(headers), iovs(trailers)
	var hdtr struct {
		headers  *unix.Iovec
		hdrCnt   int32
		trailers *unix.Iovec
		trlCnt   int32
	}
	if len(hdrs) > 0 {
		hdtr.headers, hdtr.hdrCnt = &hdrs[0], int32(len(hdrs))
	}
	if len(trls) > 0 {
		hdtr.trailers, hdtr.trlCnt = &trls[0], int32(len(trls))
	}
	length := count
	_, _, e := unix.Syscall6(unix.SYS_SENDFILE, uintptr(in), uintptr(out), uintptr(off),
		uintptr(unsafe.Pointer(&length)), uintptr(unsafe.Pointer(&hdtr)), uintptr(flags))
	runtime.KeepAlive(headers)
	runtime.KeepAlive(trailers)
	runtime.KeepAlive(hdrs)
	runtime.KeepAlive(trls)
	if e != 0 {
		return length, e
	}
	return length, nil
}
