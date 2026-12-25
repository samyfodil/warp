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

// Delete is MSVC's __std_fs_remove: the name opened for deletion (and, where the caller may, to
// read and change its attributes), then marked with POSIX semantics, the read-only attribute
// ignored. Before Windows 10 1809, which has no such flag, the attribute is cleared for the mark
// and set again when the mark still fails.
func (realFs) Delete(name string) error {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	const share = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
	const flags = windows.FILE_FLAG_BACKUP_SEMANTICS | windows.FILE_FLAG_OPEN_REPARSE_POINT
	attrs := true
	h, err := windows.CreateFile(p, windows.DELETE|windows.FILE_READ_ATTRIBUTES|windows.FILE_WRITE_ATTRIBUTES, share, nil, windows.OPEN_EXISTING, flags, 0)
	if err == windows.ERROR_ACCESS_DENIED {
		attrs = false
		h, err = windows.CreateFile(p, windows.DELETE, share, nil, windows.OPEN_EXISTING, flags, 0)
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	switch err := setDisposition(h, windows.FILE_DISPOSITION_DELETE|windows.FILE_DISPOSITION_POSIX_SEMANTICS|windows.FILE_DISPOSITION_IGNORE_READONLY_ATTRIBUTE); err {
	case nil:
		return nil
	case windows.ERROR_INVALID_PARAMETER, windows.ERROR_INVALID_FUNCTION, windows.ERROR_NOT_SUPPORTED:
	default:
		return err
	}
	err = deleteFlag(h)
	if err != windows.ERROR_ACCESS_DENIED || !attrs {
		return err
	}
	var basic fileBasicInfo
	if err := windows.GetFileInformationByHandleEx(h, windows.FileBasicInfo, (*byte)(unsafe.Pointer(&basic)), uint32(unsafe.Sizeof(basic))); err != nil {
		return err
	}
	if basic.FileAttributes&windows.FILE_ATTRIBUTE_READONLY == 0 {
		return err
	}
	basic.FileAttributes &^= windows.FILE_ATTRIBUTE_READONLY
	if err := setBasic(h, &basic); err != nil {
		return err
	}
	if err = deleteFlag(h); err == windows.ERROR_ACCESS_DENIED {
		basic.FileAttributes |= windows.FILE_ATTRIBUTE_READONLY
		if err := setBasic(h, &basic); err != nil {
			return err
		}
	}
	return err
}

// deleteFlag is MSVC's _Set_delete_flag: a POSIX deletion, else (where the system or the file
// system has none) the classic one, the name going once its last handle closes.
func deleteFlag(h windows.Handle) error {
	switch err := setDisposition(h, windows.FILE_DISPOSITION_DELETE|windows.FILE_DISPOSITION_POSIX_SEMANTICS); err {
	case windows.ERROR_INVALID_PARAMETER, windows.ERROR_INVALID_FUNCTION, windows.ERROR_NOT_SUPPORTED:
	default:
		return err
	}
	del := byte(1) // FILE_DISPOSITION_INFO, a BOOLEAN
	return windows.SetFileInformationByHandle(h, windows.FileDispositionInfo, &del, 1)
}

func setDisposition(h windows.Handle, flags uint32) error {
	return windows.SetFileInformationByHandle(h, windows.FileDispositionInfoEx, (*byte)(unsafe.Pointer(&flags)), uint32(unsafe.Sizeof(flags)))
}

func setBasic(h windows.Handle, basic *fileBasicInfo) error {
	return windows.SetFileInformationByHandle(h, windows.FileBasicInfo, (*byte)(unsafe.Pointer(basic)), uint32(unsafe.Sizeof(*basic)))
}
