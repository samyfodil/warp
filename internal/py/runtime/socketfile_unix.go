//go:build linux || darwin

package runtime

import (
	"io/fs"
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

// rawFile is a host descriptor in the program's descriptor table that warp did not open itself as
// a file: a socket, or one received over a socket (SCM_RIGHTS). It is read and written through the
// host's FdIO, never through Go's network poller (which would block a read in Go with the GIL
// held); without FdIO every call fails with ENOSYS.
type rawFile struct {
	fd int
	io hostos.FdIO
}

// newRawFile is host descriptor h as a program file.
func (r *Runtime) newRawFile(h int) *rawFile {
	f := &rawFile{fd: h}
	f.io, _ = hostCap[hostos.FdIO](r)
	return f
}

func (s *rawFile) Fd() uintptr { return uintptr(s.fd) }
func (s *rawFile) Read(p []byte) (int, error) {
	if s.io == nil {
		return 0, syscall.ENOSYS
	}
	return s.io.Read(s.fd, p)
}
func (s *rawFile) Write(p []byte) (int, error) {
	if s.io == nil {
		return 0, syscall.ENOSYS
	}
	return s.io.Write(s.fd, p)
}
func (s *rawFile) Close() error {
	if s.io == nil {
		return syscall.ENOSYS
	}
	return s.io.Close(s.fd)
}
func (s *rawFile) ReadAt(p []byte, off int64) (int, error) {
	if s.io == nil {
		return 0, syscall.ENOSYS
	}
	return s.io.Pread(s.fd, p, off)
}
func (s *rawFile) WriteAt(p []byte, off int64) (int, error) {
	if s.io == nil {
		return 0, syscall.ENOSYS
	}
	return s.io.Pwrite(s.fd, p, off)
}
func (s *rawFile) Seek(off int64, whence int) (int64, error) {
	if s.io == nil {
		return 0, syscall.ENOSYS
	}
	return s.io.Seek(s.fd, off, whence)
}
func (s *rawFile) Name() string                         { return "fd" }
func (s *rawFile) ReadDir(n int) ([]fs.DirEntry, error) { return nil, syscall.ENOTDIR }
func (s *rawFile) Sync() error {
	if s.io == nil {
		return syscall.ENOSYS
	}
	return s.io.Fsync(s.fd)
}
func (s *rawFile) Truncate(size int64) error {
	if s.io == nil {
		return syscall.ENOSYS
	}
	return s.io.Ftruncate(s.fd, size)
}
func (s *rawFile) Stat() (fs.FileInfo, error) {
	if s.io == nil {
		return nil, syscall.ENOSYS
	}
	return s.io.Fstat(s.fd)
}
