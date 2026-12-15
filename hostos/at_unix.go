//go:build linux || darwin

package hostos

import (
	"time"

	"golang.org/x/sys/unix"
)

func atFlag(follow bool, flag int) int {
	if follow {
		return 0
	}
	return flag
}

func (realFs) AccessAt(name string, mode uint32, effective, follow bool) error {
	flags := atFlag(follow, unix.AT_SYMLINK_NOFOLLOW)
	if effective {
		flags |= unix.AT_EACCESS
	}
	return unix.Faccessat(unix.AT_FDCWD, name, mode, flags)
}

// LinkAt is linkat(2), which follows a last link in oldname only when asked.
func (realFs) LinkAt(oldname, newname string, follow bool) error {
	flags := 0
	if follow {
		flags = unix.AT_SYMLINK_FOLLOW
	}
	return unix.Linkat(unix.AT_FDCWD, oldname, unix.AT_FDCWD, newname, flags)
}

func (realFs) UtimesAt(name string, times *[2]Timespec, follow bool) error {
	return unix.UtimesNanoAt(unix.AT_FDCWD, name, unixTimes(times), atFlag(follow, unix.AT_SYMLINK_NOFOLLOW))
}

func (realFs) Lutimes(name string, atime, mtime time.Time) error {
	ts := []unix.Timespec{unix.NsecToTimespec(atime.UnixNano()), unix.NsecToTimespec(mtime.UnixNano())}
	return unix.UtimesNanoAt(unix.AT_FDCWD, name, ts, unix.AT_SYMLINK_NOFOLLOW)
}

// unixTimes is times as utimensat(2) takes them: nil for now.
func unixTimes(times *[2]Timespec) []unix.Timespec {
	if times == nil {
		return nil
	}
	return []unix.Timespec{unix.NsecToTimespec(times[0].Sec*1e9 + times[0].Nsec), unix.NsecToTimespec(times[1].Sec*1e9 + times[1].Nsec)}
}
