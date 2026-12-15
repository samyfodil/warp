package hostos

import (
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// Lutimes is libuv's fs__lutime: SetFileTime on the reparse point itself, opened for its
// attributes only.
func (realFs) Lutimes(name string, atime, mtime time.Time) error {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(p, windows.FILE_WRITE_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	a, m := syscall.NsecToFiletime(atime.UnixNano()), syscall.NsecToFiletime(mtime.UnixNano())
	return syscall.SetFileTime(syscall.Handle(h), nil, &a, &m)
}
