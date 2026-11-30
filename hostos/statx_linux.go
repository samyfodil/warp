package hostos

import (
	"io/fs"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Statx and Fstatx are statx(2) as libuv's uv__fs_statx asks it (STATX_BASIC_STATS | STATX_BTIME,
// AT_EMPTY_PATH for a descriptor, AT_SYMLINK_NOFOLLOW for lstat). Where statx is unavailable
// (ENOSYS, or EINVAL / EPERM / EOPNOTSUPP from an old kernel, a seccomp filter or a DVS mount)
// libuv falls back to stat(2) for good and reports the change time as the birth time; so do these.
var noStatx atomic.Bool

const statxMask = 0xfff

func (realFs) Statx(name string, follow bool) (fs.FileInfo, error) {
	flags := 0
	if !follow {
		flags = unix.AT_SYMLINK_NOFOLLOW
	}
	return statx(unix.AT_FDCWD, name, flags, func(st *syscall.Stat_t) error {
		if follow {
			return syscall.Stat(name, st)
		}
		return syscall.Lstat(name, st)
	})
}

func (realProc) Fstatx(fd int) (fs.FileInfo, error) {
	return statx(fd, "", unix.AT_EMPTY_PATH, func(st *syscall.Stat_t) error { return syscall.Fstat(fd, st) })
}

func statx(dirfd int, name string, flags int, stat func(*syscall.Stat_t) error) (fs.FileInfo, error) {
	if !noStatx.Load() {
		var sx unix.Statx_t
		switch err := unix.Statx(dirfd, name, flags, statxMask, &sx); err {
		case nil:
			btime := sx.Btime
			if sx.Mask&unix.STATX_BTIME == 0 {
				btime = unix.StatxTimestamp{}
			}
			ts := func(t unix.StatxTimestamp) time.Time { return time.Unix(t.Sec, int64(t.Nsec)) }
			return &sysInfo{name: filepath.Base(name), size: int64(sx.Size), mtime: ts(sx.Mtime), sys: StatSys{
				Mode: uint32(sx.Mode), Dev: unix.Mkdev(sx.Dev_major, sx.Dev_minor), Ino: sx.Ino, Nlink: uint64(sx.Nlink),
				Uid: uint64(sx.Uid), Gid: uint64(sx.Gid), Rdev: unix.Mkdev(sx.Rdev_major, sx.Rdev_minor),
				Blksize: int64(sx.Blksize), Blocks: int64(sx.Blocks), Atime: ts(sx.Atime), Ctime: ts(sx.Ctime),
				Birthtime: ts(btime), HasBirthtime: true}}, nil
		case unix.EINVAL, unix.EPERM, unix.ENOSYS, unix.EOPNOTSUPP:
			noStatx.Store(true)
		default:
			return nil, err
		}
	}
	var st syscall.Stat_t
	if err := stat(&st); err != nil {
		return nil, err
	}
	s := fromStat(&st)
	s.Birthtime, s.HasBirthtime = s.Ctime, true
	return &sysInfo{name: filepath.Base(name), size: st.Size, mtime: time.Unix(st.Mtim.Sec, st.Mtim.Nsec), sys: s}, nil
}

// sysInfo is a FileInfo whose Sys is its StatSys.
type sysInfo struct {
	name  string
	size  int64
	mtime time.Time
	sys   StatSys
}

func (i *sysInfo) Name() string       { return i.name }
func (i *sysInfo) Size() int64        { return i.size }
func (i *sysInfo) Mode() fs.FileMode  { return modeOf(i.sys.Mode) }
func (i *sysInfo) ModTime() time.Time { return i.mtime }
func (i *sysInfo) IsDir() bool        { return i.sys.Mode&syscall.S_IFMT == syscall.S_IFDIR }
func (i *sysInfo) Sys() any           { return &i.sys }
