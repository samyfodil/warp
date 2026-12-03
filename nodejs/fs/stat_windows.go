package fs

import (
	iofs "io/fs"

	"github.com/samyfodil/warp/hostos"
)

const (
	fileAttributeReadonly     = 0x1
	fileAttributeDirectory    = 0x10
	fileAttributeReparsePoint = 0x400

	fileDeviceNamedPipe = 0x11
	fileDeviceNull      = 0x15
	fileDeviceConsole   = 0x50
)

// statFields: see stat_notwindows.go for the layout, as libuv's fs__stat_assign_statbuf fills it
// from what the host's stat carries: the type from the attributes (a reparse point only lstat
// reports is a link), rw for everyone unless the file is read-only, ctime the change time and
// birthtime the creation time. The host's stat has no allocation size: blocks count the size.
func statFields(fi iofs.FileInfo) []float64 {
	s, ok := hostos.StatOf(fi)
	if !ok {
		return genericStat(fi)
	}
	var mode uint32
	size := fi.Size()
	switch {
	case s.FileAttributes&fileAttributeReparsePoint != 0:
		mode = sIFLNK
	case s.FileAttributes&fileAttributeDirectory != 0:
		mode, size = sIFDIR, 0
	default:
		mode = sIFREG
	}
	if s.FileAttributes&fileAttributeReadonly != 0 {
		mode |= 0o444
	} else {
		mode |= 0o666
	}
	mt := fi.ModTime()
	return []float64{
		float64(s.Dev), float64(mode), float64(s.Nlink), 0, 0, 0, 4096, float64(s.Ino), float64(size),
		float64((size + 511) / 512),
		float64(s.Atime.Unix()), float64(s.Atime.Nanosecond()), float64(mt.Unix()), float64(mt.Nanosecond()),
		float64(s.Ctime.Unix()), float64(s.Ctime.Nanosecond()), float64(s.Birthtime.Unix()), float64(s.Birthtime.Nanosecond()),
	}
}

// handleStatFields is fs__fstat_handle's: a console or a pipe has its type, one link, its device
// type as rdev and its handle as ino; the NUL device is fs__stat_assign_statbuf_null's; a disk
// file is statFields'.
func handleStatFields(proc hostos.Process, fi iofs.FileInfo, h int) []float64 {
	s, _ := hostos.StatOf(fi)
	f := make([]float64, 18)
	switch s.Mode & sIFMT {
	case sIFIFO:
		f[1], f[2], f[5], f[7] = sIFIFO, 1, fileDeviceNamedPipe<<16, float64(h)
	case sIFCHR:
		if t, ok := proc.(hostos.TTY); ok && t.IsTerminal(h) {
			f[1], f[2], f[5], f[7] = sIFCHR, 1, fileDeviceConsole<<16, float64(h)
		} else {
			f[1], f[2], f[5], f[6] = sIFCHR|0o666, 1, fileDeviceNull<<16, 4096
		}
	default:
		return statFields(fi)
	}
	return f
}
