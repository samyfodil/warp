package fs

import (
	"os"
	"syscall"
)

// statFields: see stat_linux.go for the layout. Windows has no mode bits; libuv synthesizes them
// from the attributes (fs__stat_handle): the file type, and rw for everyone unless the file is
// read-only. uid, gid, dev and ino are 0 here (libuv reads the volume serial and file index, which
// the standard library's attribute data does not carry). birthtime is CreationTime, as libuv's
// fs__stat_handle reports it; libuv's ctime is FILE_BASIC_INFORMATION's ChangeTime, which the
// attribute data lacks too, so ctime is the last write time here.
func statFields(fi os.FileInfo) []float64 {
	d, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	if !ok {
		return genericStat(fi)
	}
	var mode uint32
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		mode = sIFLNK
	case d.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY != 0:
		mode = sIFDIR
	default:
		mode = sIFREG
	}
	if d.FileAttributes&syscall.FILE_ATTRIBUTE_READONLY != 0 {
		mode |= 0o444
	} else {
		mode |= 0o666
	}
	ts := func(ft syscall.Filetime) (float64, float64) {
		ns := ft.Nanoseconds()
		return float64(ns / 1e9), float64(ns % 1e9)
	}
	as, an := ts(d.LastAccessTime)
	ms, mn := ts(d.LastWriteTime)
	bs, bn := ts(d.CreationTime)
	size := float64(fi.Size())
	return []float64{
		0, float64(mode), 1, 0, 0, 0, 4096, 0, size, float64((fi.Size() + 511) / 512),
		as, an, ms, mn, ms, mn, bs, bn,
	}
}
