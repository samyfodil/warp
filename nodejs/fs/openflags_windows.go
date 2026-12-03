package fs

import "os"

// The open flags node defines on Windows are the C runtime's (fcntl.h), and libuv's own.
const (
	crtOAppend   = 0x0008
	oCreat       = 0x0100
	crtOTrunc    = 0x0200
	oExcl        = 0x0400
	uvFSODsync   = 0x04000000
	uvFSOSync    = 0x08000000
	uvFSOFilemap = 0x20000000
)

// openFlags are the open flags node defines on Windows after O_CREAT, O_EXCL and UV_FS_O_FILEMAP.
var openFlags = []fsConstant{{"O_TRUNC", crtOTrunc}, {"O_APPEND", crtOAppend}}

// hostFlags is node's open flags as the os package's. The access mode agrees; libuv opens either
// sync flag with FILE_FLAG_WRITE_THROUGH, as Go's O_SYNC does.
func hostFlags(f int) int {
	h := f & (os.O_RDONLY | os.O_WRONLY | os.O_RDWR)
	for _, m := range [...]struct{ node, host int }{
		{crtOAppend, os.O_APPEND}, {oCreat, os.O_CREATE}, {crtOTrunc, os.O_TRUNC}, {oExcl, os.O_EXCL},
		{uvFSODsync, os.O_SYNC}, {uvFSOSync, os.O_SYNC},
	} {
		if f&m.node != 0 {
			h |= m.host
		}
	}
	return h
}
