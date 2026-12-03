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
func statFields(fi iofs.FileInfo) []float64 {
	s, ok := hostos.StatOf(fi)
	if !ok {
		return genericStat(fi)
	}
	bt := s.Ctime
	if s.HasBirthtime {
		bt = s.Birthtime
	}
	mt := fi.ModTime()
	return []float64{
		float64(s.Dev), float64(s.Mode), float64(s.Nlink), float64(s.Uid), float64(s.Gid),
		float64(s.Rdev), float64(s.Blksize), float64(s.Ino), float64(fi.Size()), float64(s.Blocks),
		float64(s.Atime.Unix()), float64(s.Atime.Nanosecond()), float64(mt.Unix()), float64(mt.Nanosecond()),
		float64(s.Ctime.Unix()), float64(s.Ctime.Nanosecond()), float64(bt.Unix()), float64(bt.Nanosecond()),
	}
}

// handleStatFields is statFields: only a Windows host makes a handle's stat its own way.
func handleStatFields(_ hostos.Process, fi iofs.FileInfo, _ int) []float64 { return statFields(fi) }
