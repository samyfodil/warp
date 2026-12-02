package hostos

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Unlink is CPython's Py_DeleteFileW: a directory that is a symbolic link or a junction goes to
// RemoveDirectory, anything else to DeleteFile, which refuses a directory with
// ERROR_ACCESS_DENIED (as libuv's fs__unlink does). Rmdir is RemoveDirectory.
func (realFs) Unlink(name string) error {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	var info syscall.Win32FileAttributeData
	if syscall.GetFileAttributesEx(p, syscall.GetFileExInfoStandard, (*byte)(unsafe.Pointer(&info))) == nil &&
		info.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY != 0 && info.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		var fd syscall.Win32finddata
		if h, err := syscall.FindFirstFile(p, &fd); err == nil {
			syscall.FindClose(h)
			if fd.Reserved0 == windows.IO_REPARSE_TAG_SYMLINK || fd.Reserved0 == windows.IO_REPARSE_TAG_MOUNT_POINT {
				return syscall.RemoveDirectory(p)
			}
		}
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
