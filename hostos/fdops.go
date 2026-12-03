package hostos

import (
	"io/fs"
	"time"
)

// The capabilities below are found on Host.Proc (docs/57). A host without one refuses what it
// covers with ENOSYS.

// Piper is a host that makes pipes (pipe2(2)), the read end first. Flags are pipe2's: O_CLOEXEC and
// O_NONBLOCK, and O_DIRECT where the system has it; a system without pipe2 takes O_CLOEXEC only.
type Piper interface {
	Pipe(flags int) (r, w File, err error)
}

// KernelObjects is a Linux host's anonymous kernel objects, each a descriptor: eventfd(2),
// memfd_create(2) and pidfd_open(2).
type KernelObjects interface {
	Eventfd(initval uint, flags int) (File, error)
	MemfdCreate(name string, flags int) (File, error)
	PidfdOpen(pid, flags int) (File, error)
}

// PollFd is one descriptor of a Poll: the events asked for and those that happened, as poll(2)'s
// POLLIN, POLLOUT and the rest.
type PollFd struct {
	Fd              int
	Events, Revents int16
}

// The events of a PollFd, with the values Linux and macOS give poll(2)'s.
const (
	PollIn   = 0x1
	PollPri  = 0x2
	PollOut  = 0x4
	PollErr  = 0x8
	PollHup  = 0x10
	PollNval = 0x20
)

// Poller is a host that waits for its descriptors to be ready (poll(2)): select, poll and the waits
// of blocking I/O. Timeout is in milliseconds, -1 for none.
type Poller interface {
	Poll(fds []PollFd, timeout int) (int, error)
}

// EpollEvent is an epoll_event whose data is a descriptor number.
type EpollEvent struct {
	Events uint32
	Fd     int32
}

// Epoller is a Linux host's epoll(7).
type Epoller interface {
	EpollCreate(flags int) (File, error)
	EpollCtl(epfd, op, fd int, ev *EpollEvent) error
	EpollWait(epfd int, events []EpollEvent, timeout int) (int, error)
}

// Kevent is a struct kevent, its user data a number.
type Kevent struct {
	Ident  uint64
	Filter int16
	Flags  uint16
	Fflags uint32
	Data   int64
	Udata  uint64
}

// Kqueuer is a BSD host's kqueue(2) and kevent(2); timeout nil waits without end.
type Kqueuer interface {
	Kqueue() (File, error)
	Kevent(kq int, changes, events []Kevent, timeout *Timespec) (int, error)
}

// StreamIO is a host's reads and writes of a descriptor it gave out as a number (a socket, one
// received over a socket), and its close. Read gives io.EOF at the end. A Windows host's sockets
// have these, though it has no FdIO.
type StreamIO interface {
	Read(fd int, p []byte) (int, error)
	Write(fd int, p []byte) (int, error)
	Close(fd int) error
}

// FdIO is a host's I/O on descriptors it gave out as numbers, and the positional and vectored calls
// a File lacks. Preadv and Pwritev take preadv2's flags where the system has them, and offset -1
// for the descriptor's position there.
type FdIO interface {
	StreamIO
	Readv(fd int, bufs [][]byte) (int, error)
	Writev(fd int, bufs [][]byte) (int, error)
	Pread(fd int, p []byte, off int64) (int, error)
	Pwrite(fd int, p []byte, off int64) (int, error)
	Preadv(fd int, bufs [][]byte, off int64, flags int) (int, error)
	Pwritev(fd int, bufs [][]byte, off int64, flags int) (int, error)
	Seek(fd int, off int64, whence int) (int64, error)
	Fsync(fd int) error
	Ftruncate(fd int, size int64) error
	// Fstat is fstat(2); the FileInfo's Sys is the system's stat structure.
	Fstat(fd int) (fs.FileInfo, error)
}

// FdTransfer is a host that moves data between descriptors in the kernel and manages a file's
// space: sendfile(2), splice(2), copy_file_range(2), posix_fallocate(3) and posix_fadvise(2) (the
// Linux calls). A nil offset is the descriptor's position.
type FdTransfer interface {
	Sendfile(out, in int, off *int64, count int) (int, error)
	Splice(in int, inOff *int64, out int, outOff *int64, n, flags int) (int, error)
	CopyFileRange(in int, inOff *int64, out int, outOff *int64, n, flags int) (int, error)
	PosixFallocate(fd int, off, n int64) error
	PosixFadvise(fd int, off, n int64, advice int) error
}

// HeaderSendfiler is macOS's sendfile(2): headers and trailers around count bytes of in from off,
// count 0 for all of it. It gives the bytes sent, which an error may follow.
type HeaderSendfiler interface {
	SendfileHeaders(in, out int, off int64, count int64, headers, trailers [][]byte, flags int) (int64, error)
}

// Clocks is a host's clocks besides the engine's own wall and monotonic time: clock_gettime(2), and
// the process's CPU time (getrusage(2)'s, GetProcessTimes on Windows).
type Clocks interface {
	ClockGettime(id int) (Timespec, error)
	CPUTime() (user, sys time.Duration, err error)
}
