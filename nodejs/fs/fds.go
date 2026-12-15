package fs

import (
	"io"
	iofs "io/fs"
	"os"
	"runtime"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
)

// The descriptor and path operations, over the runtime's host (nodejs/internal/host, docs/57): the
// program's descriptors index the host's files, and every path resolves against the program's
// working directory before the host's file system sees it.

func (b *binding) openFD(path string, flags int, mode int64) (int, error) {
	return b.st.Open(path, flags, fileMode(mode))
}

// closeFD is uv_fs_close, which on Windows leaves descriptors 0 to 2 open and succeeds.
func (b *binding) closeFD(fd int) error {
	if isWindows && fd >= 0 && fd <= 2 {
		return nil
	}
	return b.st.Close(fd)
}

// readFD reads at pos, or at the descriptor's position for pos < 0; end of file is 0 bytes.
func (b *binding) readFD(fd int, p []byte, pos int64) (int, error) {
	d, err := b.st.Get(fd)
	if err != nil {
		return 0, err
	}
	var n int
	if pos >= 0 {
		n, err = d.File.ReadAt(p, pos)
	} else {
		n, err = d.File.Read(p)
	}
	if err == io.EOF {
		err = nil
	}
	return n, err
}

// writeFD writes at pos, or at the descriptor's position for pos < 0. A positioned write to an
// O_APPEND descriptor is the OS's pwrite(2), which appends on Linux and writes at pos on macOS; a
// host file without a descriptor appends.
func (b *binding) writeFD(fd int, p []byte, pos int64) (int, error) {
	if w := b.redirected(fd); w != nil {
		return w.Write(p)
	}
	d, err := b.st.Get(fd)
	if err != nil {
		return 0, err
	}
	switch {
	case pos < 0:
		return d.File.Write(p)
	case !d.Append:
		return d.File.WriteAt(p, pos)
	}
	if hfd, ok := d.HostFd(); ok {
		if fio, ok := b.st.Host.Proc.(hostos.FdIO); ok {
			return fio.Pwrite(hfd, p, pos)
		}
	}
	return d.File.Write(p)
}

// redirected is where the embedder took fd 1 or 2, nil otherwise: a write to it goes there.
func (b *binding) redirected(fd int) io.Writer {
	if fd == 1 || fd == 2 {
		return b.redirect[fd]
	}
	return nil
}

func (b *binding) writeAllFD(fd int, p []byte) error {
	if w := b.redirected(fd); w != nil {
		_, err := w.Write(p)
		return err
	}
	d, err := b.st.Get(fd)
	if err != nil {
		return err
	}
	_, err = d.File.Write(p)
	return err
}

func (b *binding) readAllFD(fd int) ([]byte, error) {
	d, err := b.st.Get(fd)
	if err != nil {
		return nil, err
	}
	return readAllFile(d.File)
}

// readAllFile reads f to its end: in one read of its size when it is a regular file.
func readAllFile(f hostos.File) ([]byte, error) {
	var size int64
	if fi, err := f.Stat(); err == nil && fi.Mode().IsRegular() {
		size = fi.Size()
	}
	return readAll(f.Read, size)
}

// statPath is stat (lstat false) or lstat of path: the host's statx where it has one (libuv's stat
// on Linux), else its Stat or Lstat.
func (b *binding) statPath(path string, lstat bool) ([]float64, error) {
	p, err := b.st.Abs(path)
	if err != nil {
		return nil, err
	}
	h := b.st.Host
	var fi iofs.FileInfo
	switch sx, ok := h.FS.(hostos.Statxer); {
	case ok:
		fi, err = sx.Statx(p, !lstat)
	case lstat:
		fi, err = b.lstat(p)
	default:
		fi, err = h.FS.Stat(p)
	}
	if err != nil {
		return nil, err
	}
	return statFields(fi), nil
}

// lstat is the host's Lstat of absolute path p; a file system without links answers Stat.
func (b *binding) lstat(p string) (iofs.FileInfo, error) {
	if l, ok := b.st.Host.FS.(hostos.Lstater); ok {
		return l.Lstat(p)
	}
	return b.st.Host.FS.Stat(p)
}

func (b *binding) fstatFD(fd int) ([]float64, error) {
	d, err := b.st.Get(fd)
	if err != nil {
		return nil, err
	}
	if hfd, ok := d.HostFd(); ok {
		if fx, ok := b.st.Host.Proc.(hostos.FdStatxer); ok {
			fi, err := fx.Fstatx(hfd)
			if err != nil {
				return nil, err
			}
			return statFields(fi), nil
		}
		if hs, ok := b.st.Host.Proc.(hostos.HandleStater); ok {
			fi, err := hs.StatHandle(uintptr(hfd))
			if err != nil {
				return nil, err
			}
			return handleStatFields(b.st.Host.Proc, fi, hfd), nil
		}
	}
	fi, err := d.File.Stat()
	if err != nil {
		return nil, err
	}
	return statFields(fi), nil
}

// fchmodFD is the host file's own Chmod, else the host's fchmod(2) of its descriptor.
func (b *binding) fchmodFD(fd int, mode int64) error {
	d, err := b.st.Get(fd)
	if err != nil {
		return err
	}
	if c, ok := d.File.(interface{ Chmod(os.FileMode) error }); ok {
		return c.Chmod(fileMode(mode))
	}
	if o, ok := b.st.Host.Proc.(hostos.FdOwner); ok {
		if hfd, ok := d.HostFd(); ok {
			return o.Fchmod(hfd, uint32(mode&0o7777))
		}
	}
	return syscall.ENOSYS
}

func (b *binding) ftruncateFD(fd int, size int64) error {
	d, err := b.st.Get(fd)
	if err != nil {
		return err
	}
	return d.File.Truncate(size)
}

func (b *binding) fsyncFD(fd int) error {
	d, err := b.st.Get(fd)
	if err != nil {
		return err
	}
	return d.File.Sync()
}

// futimesFD sets a descriptor's times through the host's futimens; on macOS in microseconds, as
// libuv calls futimes(2) there.
func (b *binding) futimesFD(fd int, atime, mtime time.Time) error {
	d, err := b.st.Get(fd)
	if err != nil {
		return err
	}
	t, ok := b.st.Host.Proc.(hostos.FdTimer)
	hfd, hok := d.HostFd()
	if !ok || !hok {
		return syscall.ENOSYS
	}
	if runtime.GOOS == "darwin" {
		atime, mtime = atime.Truncate(time.Microsecond), mtime.Truncate(time.Microsecond)
	}
	return t.Futimens(hfd, &[2]hostos.Timespec{{Sec: atime.Unix(), Nsec: int64(atime.Nanosecond())},
		{Sec: mtime.Unix(), Nsec: int64(mtime.Nanosecond())}})
}

// unlink and rmdir are the host's calls that tell a file from a directory (hostos.Unlinker), else
// its Remove.
func (b *binding) unlink(path string) error {
	p, err := b.st.Abs(path)
	if err != nil {
		return err
	}
	if u, ok := b.st.Host.FS.(hostos.Unlinker); ok {
		return u.Unlink(p)
	}
	return b.st.Host.FS.Remove(p)
}

func (b *binding) rmdir(path string) error {
	p, err := b.st.Abs(path)
	if err != nil {
		return err
	}
	if u, ok := b.st.Host.FS.(hostos.Unlinker); ok {
		return u.Rmdir(p)
	}
	return b.st.Host.FS.Remove(p)
}

// access is the host's access(2); ENOSYS without one.
func (b *binding) access(path string, mode int) error {
	p, err := b.st.Abs(path)
	if err != nil {
		return err
	}
	a, ok := b.st.Host.FS.(hostos.Accesser)
	if !ok {
		return syscall.ENOSYS
	}
	return a.Access(p, uint32(mode))
}

func (b *binding) chown(path string, uid, gid int, follow bool) error {
	p, err := b.st.Abs(path)
	if err != nil {
		return err
	}
	c, ok := b.st.Host.FS.(hostos.Chowner)
	if !ok {
		return syscall.ENOSYS
	}
	if follow {
		return c.Chown(p, uid, gid)
	}
	return c.Lchown(p, uid, gid)
}
