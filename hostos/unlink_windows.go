package hostos

import (
	"io/fs"
	"os"
	"syscall"
)

// Unlink refuses a directory as libuv's fs__unlink does (ERROR_ACCESS_DENIED) where DeleteFile
// would, and Rmdir is RemoveDirectory.
func (realFs) Unlink(name string) error {
	if fi, err := os.Lstat(name); err == nil && fi.IsDir() && fi.Mode()&fs.ModeSymlink == 0 {
		return syscall.Errno(5) // ERROR_ACCESS_DENIED
	}
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	return syscall.DeleteFile(p)
}

func (realFs) Rmdir(name string) error {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	return syscall.RemoveDirectory(p)
}
