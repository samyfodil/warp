package fs

import (
	"errors"
	"io"
	iofs "io/fs"
	"os"
	"runtime"
	"slices"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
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
	return n, fdIOError(err)
}

// fdIOError is how libuv's fs__read and fs__write report a failed read or write on Windows: a
// descriptor opened without the access the I/O needs fails with ERROR_ACCESS_DENIED, which they
// report as ERROR_INVALID_FLAGS, EBADF, as unix's read(2) and write(2) do.
func fdIOError(err error) error {
	if isWindows && errors.Is(err, syscall.Errno(5)) {
		return syscall.Errno(1004)
	}
	return err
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
	var n int
	switch {
	case pos < 0:
		n, err = d.File.Write(p)
	case !d.Append:
		n, err = d.File.WriteAt(p, pos)
	default:
		n, err = b.pwriteAppend(d, p, pos)
	}
	return n, fdIOError(err)
}

func (b *binding) pwriteAppend(d *nodehost.FD, p []byte, pos int64) (int, error) {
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
	return fdIOError(err)
}

func (b *binding) readAllFD(fd int) ([]byte, error) {
	d, err := b.st.Get(fd)
	if err != nil {
		return nil, err
	}
	data, _, err := readAllFile(d.File, false, nil)
	return data, err
}

// readAllFile reads f to its end, in one read of its size when it is a regular file. With sized it
// reads as node's readFileSync in JS does: a regular file's size must be at most kIoMaxLength bytes
// (ERR_FS_FILE_TOO_LARGE) and is all it reads, any other file is read 8192 bytes at a time, each of
// those reads traced for call. inSize is whether a read that failed was one of the size's, node's
// first read loop. A failed read's error is libuv's (fdIOError).
func readAllFile(f hostos.File, sized bool, call *callArgs) (data []byte, inSize bool, err error) {
	var size int64
	if fi, err := f.Stat(); err == nil && fi.Mode().IsRegular() {
		size = fi.Size()
	}
	if !sized {
		data, err = readAll(f.Read, size)
		return data, false, fdIOError(err)
	}
	if size == 0 {
		for {
			data = slices.Grow(data, 8192)
			call.sys("read")
			n, err := f.Read(data[len(data) : len(data)+8192])
			data = data[:len(data)+n]
			if err == io.EOF || n == 0 && err == nil {
				return data, false, nil
			}
			if err != nil {
				return nil, false, fdIOError(err)
			}
		}
	}
	if size > kIoMaxLength {
		return nil, false, fileTooLarge(size)
	}
	buf := make([]byte, size)
	pos := 0
	for pos < len(buf) {
		if call.tracing() {
			call.trace(sizedReadError{syncCall("read")})
		}
		n, err := f.Read(buf[pos:])
		pos += n
		if err == io.EOF || n == 0 && err == nil {
			break
		}
		if err != nil {
			return nil, true, fdIOError(err)
		}
	}
	return buf[:pos], false, nil
}

// statPath is stat (lstat false) or lstat of path: the host's statx where it has one (libuv's stat
// on Linux), else its Stat or Lstat.
func (b *binding) statPath(path string, lstat bool) (statVals, error) {
	p, err := b.st.Abs(path)
	if err != nil {
		return statVals{}, err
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
		return statVals{}, err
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

func (b *binding) fstatFD(fd int) (statVals, error) {
	d, err := b.st.Get(fd)
	if err != nil {
		return statVals{}, err
	}
	if hfd, ok := d.HostFd(); ok {
		if fx, ok := b.st.Host.Proc.(hostos.FdStatxer); ok {
			fi, err := fx.Fstatx(hfd)
			if err != nil {
				return statVals{}, err
			}
			return statFields(fi), nil
		}
		if hs, ok := b.st.Host.Proc.(hostos.HandleStater); ok {
			fi, err := hs.StatHandle(uintptr(hfd))
			if err != nil {
				return statVals{}, err
			}
			return handleStatFields(b.st.Host.Proc, fi, hfd), nil
		}
	}
	fi, err := d.File.Stat()
	if err != nil {
		return statVals{}, err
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

// fchownFD is the host's fchown(2) of the descriptor; on Windows nothing, not even a check of fd,
// as libuv's fs__fchown.
func (b *binding) fchownFD(fd, uid, gid int) error {
	if isWindows {
		return nil
	}
	d, err := b.st.Get(fd)
	if err != nil {
		return err
	}
	if o, ok := b.st.Host.Proc.(hostos.FdOwner); ok {
		if hfd, ok := d.HostFd(); ok {
			return o.Fchown(hfd, uid, gid)
		}
	}
	if c, ok := d.File.(interface{ Chown(uid, gid int) error }); ok {
		return c.Chown(uid, gid)
	}
	return syscall.ENOSYS
}

// fdatasyncFD is the host's fdatasync(2), else the file's Sync, as libuv falls back to fsync where
// the system has no fdatasync (macOS's F_FULLFSYNC).
func (b *binding) fdatasyncFD(fd int) error {
	d, err := b.st.Get(fd)
	if err != nil {
		return err
	}
	if s, ok := b.st.Host.Proc.(hostos.DataSyncer); ok {
		if hfd, ok := d.HostFd(); ok {
			if err := s.Fdatasync(hfd); err != syscall.ENOSYS {
				return err
			}
		}
	}
	return d.File.Sync()
}

func (b *binding) lutimes(path string, atime, mtime time.Time) error {
	p, err := b.st.Abs(path)
	if err != nil {
		return err
	}
	l, ok := b.st.Host.FS.(hostos.Lutimeser)
	if !ok {
		return syscall.ENOSYS
	}
	return l.Lutimes(p, atime, mtime)
}

// statfs is libuv's uv_fs_statfs: f_type, f_bsize, f_blocks, f_bfree, f_bavail, f_files, f_ffree of
// statfs(2), whose f_bsize macOS's statvfs reports as its fragment size.
func (b *binding) statfs(path string) ([]float64, error) {
	p, err := b.st.Abs(path)
	if err != nil {
		return nil, err
	}
	s, ok := b.st.Host.FS.(hostos.StatFSer)
	if !ok {
		return nil, syscall.ENOSYS
	}
	st, err := s.StatFS(p)
	if err != nil {
		return nil, err
	}
	bsize := st.Bsize
	if runtime.GOOS == "darwin" {
		bsize = st.Frsize
	}
	return []float64{float64(st.Type), float64(bsize), float64(st.Blocks), float64(st.Bfree), float64(st.Bavail),
		float64(st.Files), float64(st.Ffree)}, nil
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
	if isWindows { // libuv's fs__chown and fs__lchown do nothing
		return nil
	}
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
