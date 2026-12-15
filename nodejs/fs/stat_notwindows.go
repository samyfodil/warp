//go:build !windows

package fs

import (
	iofs "io/fs"

	"github.com/samyfodil/warp/hostos"
)

// statFields is the 18-number layout Node's binding hands to its Stats constructor: dev, mode,
// nlink, uid, gid, rdev, blksize, ino, size, blocks, then atime, mtime, ctime, birthtime as
// (seconds, nanoseconds) pairs, from the system's stat the host's FileInfo carries. Where the system
// has no birth time it is the change time, as libuv's uv__to_stat reports it; a file the host
// emulates gets the generic fields.
func statFields(fi iofs.FileInfo) statVals {
	s, ok := hostos.StatOf(fi)
	if !ok {
		return genericStat(fi)
	}
	bt := s.Ctime
	if s.HasBirthtime {
		bt = s.Birthtime
	}
	mt := fi.ModTime()
	return statVals{
		int64(s.Dev), int64(s.Mode), int64(s.Nlink), int64(s.Uid), int64(s.Gid),
		int64(s.Rdev), s.Blksize, int64(s.Ino), fi.Size(), s.Blocks,
		s.Atime.Unix(), int64(s.Atime.Nanosecond()), mt.Unix(), int64(mt.Nanosecond()),
		s.Ctime.Unix(), int64(s.Ctime.Nanosecond()), bt.Unix(), int64(bt.Nanosecond()),
	}
}

// handleStatFields is statFields: only a Windows host makes a handle's stat its own way.
func handleStatFields(_ hostos.Process, fi iofs.FileInfo, _ int) statVals { return statFields(fi) }
