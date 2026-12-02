package hostos

import (
	"io/fs"
	"os"
)

// The open flags of a Windows C runtime (the UCRT's fcntl.h), which a Windows program's os.open
// takes.
const (
	CRTWronly     = 0x1
	CRTRdwr       = 0x2
	CRTAppend     = 0x8
	CRTRandom     = 0x10
	CRTSequential = 0x20
	CRTTemporary  = 0x40
	CRTNoinherit  = 0x80
	CRTCreat      = 0x100
	CRTTrunc      = 0x200
	CRTExcl       = 0x400
	CRTShortLived = 0x1000
	CRTObtainDir  = 0x2000
)

// CRTOpener is a file system that opens a file as a Windows C runtime's _wsopen with _SH_DENYNO
// does: oflag's C runtime flags give the handle's access, sharing, disposition, attributes and
// inheritance; pmode without _S_IWRITE, after the C runtime's umask, makes a new file read-only.
// The descriptor's own state is the caller's: its text mode, and _O_APPEND's seek to the end
// before each write.
type CRTOpener interface {
	OpenCRT(name string, oflag, pmode int) (File, error)
}

// OpenCRT opens name on fsys as a Windows C runtime does: by fsys's CRTOpener, else by OpenFile
// with Go's flags for oflag's, refusing the flags Go has none for (_O_TEMPORARY, _O_SHORT_LIVED,
// _O_SEQUENTIAL, _O_RANDOM, _O_OBTAIN_DIR) with ENOSYS.
func OpenCRT(fsys Fs, name string, oflag, pmode int) (File, error) {
	if o, ok := fsys.(CRTOpener); ok {
		return o.OpenCRT(name, oflag, pmode)
	}
	if oflag&(CRTTemporary|CRTShortLived|CRTSequential|CRTRandom|CRTObtainDir) != 0 {
		return nil, noSys("open", name)
	}
	flag, ok := crtGoFlags(oflag)
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: name, Err: WindowsError(87)}
	}
	perm := fs.FileMode(0o666)
	if pmode&0o200 == 0 {
		perm = 0o444
	}
	return fsys.OpenFile(name, flag, perm)
}

// crtGoFlags is Go's open flags for a C runtime's; false for an access mode it does not have.
func crtGoFlags(oflag int) (int, bool) {
	var flag int
	switch oflag & 3 {
	case 0:
		flag = os.O_RDONLY
	case CRTWronly:
		flag = os.O_WRONLY
	case CRTRdwr:
		flag = os.O_RDWR
	default:
		return 0, false
	}
	for _, f := range [...]struct{ crt, goFlag int }{
		{CRTAppend, os.O_APPEND}, {CRTCreat, os.O_CREATE}, {CRTTrunc, os.O_TRUNC}, {CRTExcl, os.O_EXCL},
	} {
		if oflag&f.crt != 0 {
			flag |= f.goFlag
		}
	}
	return flag, true
}
