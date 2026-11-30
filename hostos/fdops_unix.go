//go:build linux || darwin

package hostos

import (
	"io"
	"io/fs"
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func (realProc) CPUTime() (time.Duration, time.Duration, error) {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0, 0, err
	}
	return time.Duration(ru.Utime.Nano()), time.Duration(ru.Stime.Nano()), nil
}

func (realProc) Poll(fds []PollFd, timeout int) (int, error) {
	p := make([]unix.PollFd, len(fds))
	for i, f := range fds {
		p[i] = unix.PollFd{Fd: int32(f.Fd), Events: f.Events}
	}
	n, err := unix.Poll(p, timeout)
	for i := range fds {
		fds[i].Revents = p[i].Revents
	}
	return n, err
}

func (realProc) Read(fd int, p []byte) (int, error) {
	n, err := unix.Read(fd, p)
	switch {
	case err != nil:
		return 0, err
	case n == 0 && len(p) > 0:
		return 0, io.EOF
	}
	return n, nil
}

func (realProc) Write(fd int, p []byte) (int, error) {
	n, err := unix.Write(fd, p)
	if err != nil {
		return 0, err
	}
	return n, nil
}

func (realProc) Readv(fd int, bufs [][]byte) (int, error)        { return unix.Readv(fd, bufs) }
func (realProc) Writev(fd int, bufs [][]byte) (int, error)       { return unix.Writev(fd, bufs) }
func (realProc) Pread(fd int, p []byte, off int64) (int, error)  { return unix.Pread(fd, p, off) }
func (realProc) Pwrite(fd int, p []byte, off int64) (int, error) { return unix.Pwrite(fd, p, off) }
func (realProc) Seek(fd int, off int64, whence int) (int64, error) {
	return unix.Seek(fd, off, whence)
}
func (realProc) Fsync(fd int) error                 { return unix.Fsync(fd) }
func (realProc) Ftruncate(fd int, size int64) error { return unix.Ftruncate(fd, size) }
func (realProc) Close(fd int) error                 { return unix.Close(fd) }

func (realProc) Fstat(fd int) (fs.FileInfo, error) {
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return nil, err
	}
	return &statInfo{st: st}, nil
}

// statInfo is a descriptor's fstat; Sys gives the stat itself.
type statInfo struct{ st syscall.Stat_t }

func (i *statInfo) Name() string      { return "fd" }
func (i *statInfo) Size() int64       { return i.st.Size }
func (i *statInfo) Mode() fs.FileMode { return modeOf(uint32(i.st.Mode)) }

// modeOf is a FileMode of the system's st_mode.
func modeOf(st uint32) fs.FileMode {
	m := fs.FileMode(st & 0o777)
	switch st & syscall.S_IFMT {
	case syscall.S_IFSOCK:
		m |= fs.ModeSocket
	case syscall.S_IFIFO:
		m |= fs.ModeNamedPipe
	case syscall.S_IFDIR:
		m |= fs.ModeDir
	case syscall.S_IFCHR:
		m |= fs.ModeDevice | fs.ModeCharDevice
	case syscall.S_IFBLK:
		m |= fs.ModeDevice
	case syscall.S_IFLNK:
		m |= fs.ModeSymlink
	}
	return m
}
func (i *statInfo) ModTime() time.Time { return statMtime(&i.st) }
func (i *statInfo) IsDir() bool        { return i.st.Mode&syscall.S_IFMT == syscall.S_IFDIR }
func (i *statInfo) Sys() any           { return &i.st }

// fdFile is a descriptor made here (a pipe, an eventfd) as a File, blocking as made: Go's poller
// takes no blocking descriptor.
func fdFile(fd int, name string) File { return os.NewFile(uintptr(fd), name) }
