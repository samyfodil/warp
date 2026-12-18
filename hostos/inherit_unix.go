//go:build linux || darwin

package hostos

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"
)

// startFds is what the process had open beyond its standard streams when it started, without
// close-on-exec: what whoever started it passed on. Go opens all its own descriptors close-on-exec.
var startFds = func() []int {
	ents, err := os.ReadDir("/dev/fd")
	if err != nil {
		return nil
	}
	var fds []int
	for _, e := range ents {
		if fd, err := strconv.Atoi(e.Name()); err == nil && fd > 2 && passedOn(fd) {
			fds = append(fds, fd)
		}
	}
	return fds
}()

func passedOn(fd int) bool {
	flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0)
	return err == nil && flags&unix.FD_CLOEXEC == 0
}

// Inherited is each descriptor the process started with that it still has: one closed since, or
// whose number went to a descriptor of the process's own, is not.
func (realProc) Inherited() []InheritedFd {
	var out []InheritedFd
	for _, fd := range startFds {
		if !passedOn(fd) {
			continue
		}
		fl, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
		if err != nil {
			continue
		}
		out = append(out, InheritedFd{Fd: fd, File: &rawFile{fd: fd}, Append: fl&unix.O_APPEND != 0})
	}
	return out
}

// rawFile is an inherited descriptor as a File. It goes straight to the system: an os.File would put
// a non-blocking descriptor in Go's poller, and close it when collected, though the process owns it.
type rawFile struct {
	fd  int
	dir *os.File
}

func (f *rawFile) Fd() uintptr  { return uintptr(f.fd) }
func (f *rawFile) Name() string { return "/dev/fd/" + strconv.Itoa(f.fd) }

func (f *rawFile) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	n, err := retry(func() (int, error) { return unix.Read(f.fd, p) })
	if err == nil && n == 0 {
		return 0, io.EOF
	}
	return max(n, 0), err
}

func (f *rawFile) ReadAt(p []byte, off int64) (int, error) {
	n := 0
	for n < len(p) {
		m, err := retry(func() (int, error) { return unix.Pread(f.fd, p[n:], off+int64(n)) })
		if err != nil {
			return n, err
		}
		if m == 0 {
			return n, io.EOF
		}
		n += m
	}
	return n, nil
}

func (f *rawFile) Write(p []byte) (int, error) {
	n := 0
	for n < len(p) {
		m, err := retry(func() (int, error) { return unix.Write(f.fd, p[n:]) })
		if err != nil {
			return n, err
		}
		n += m
	}
	return n, nil
}

func (f *rawFile) WriteAt(p []byte, off int64) (int, error) {
	n := 0
	for n < len(p) {
		m, err := retry(func() (int, error) { return unix.Pwrite(f.fd, p[n:], off+int64(n)) })
		if err != nil {
			return n, err
		}
		n += m
	}
	return n, nil
}

func (f *rawFile) Seek(off int64, whence int) (int64, error) { return unix.Seek(f.fd, off, whence) }
func (f *rawFile) Stat() (fs.FileInfo, error)                { return realProc{}.Fstat(f.fd) }
func (f *rawFile) Sync() error                               { return unix.Fsync(f.fd) }
func (f *rawFile) Truncate(size int64) error                 { return unix.Ftruncate(f.fd, size) }

// ReadDir reads the directory through a duplicate, which shares the descriptor's position.
func (f *rawFile) ReadDir(n int) ([]fs.DirEntry, error) {
	if f.dir == nil {
		d, err := unix.Dup(f.fd)
		if err != nil {
			return nil, err
		}
		unix.CloseOnExec(d)
		f.dir = os.NewFile(uintptr(d), f.Name())
	}
	return f.dir.ReadDir(n)
}

func (f *rawFile) Close() error {
	if f.dir != nil {
		f.dir.Close()
	}
	return unix.Close(f.fd)
}

func retry(call func() (int, error)) (int, error) {
	for {
		n, err := call()
		if !errors.Is(err, syscall.EINTR) {
			return n, err
		}
	}
}
