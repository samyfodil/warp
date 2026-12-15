package hostos

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

func (realFs) OpenUV(name string, flag int, perm fs.FileMode) (File, error) {
	fail := func(err error) (File, error) { return nil, &fs.PathError{Op: "open", Path: name, Err: err} }
	var access uint32
	switch flag & (os.O_RDONLY | os.O_WRONLY | os.O_RDWR) {
	case os.O_RDONLY:
		access = windows.FILE_GENERIC_READ
	case os.O_WRONLY:
		access = windows.FILE_GENERIC_WRITE
	case os.O_RDWR:
		access = windows.FILE_GENERIC_READ | windows.FILE_GENERIC_WRITE
	default:
		return fail(windows.ERROR_INVALID_PARAMETER)
	}
	if flag&os.O_APPEND != 0 {
		access = access&^windows.FILE_WRITE_DATA | windows.FILE_APPEND_DATA
	}
	var disp uint32
	switch flag & (os.O_CREATE | os.O_EXCL | os.O_TRUNC) {
	case 0, os.O_EXCL:
		disp = windows.OPEN_EXISTING
	case os.O_CREATE:
		disp = windows.OPEN_ALWAYS
	case os.O_CREATE | os.O_EXCL, os.O_CREATE | os.O_TRUNC | os.O_EXCL:
		disp = windows.CREATE_NEW
	case os.O_TRUNC, os.O_TRUNC | os.O_EXCL:
		disp = windows.TRUNCATE_EXISTING
	case os.O_CREATE | os.O_TRUNC:
		disp = windows.CREATE_ALWAYS
	}
	attrs := uint32(windows.FILE_ATTRIBUTE_NORMAL | windows.FILE_FLAG_BACKUP_SEMANTICS)
	if flag&os.O_CREATE != 0 {
		mask := crtUmask(0)
		crtUmask(mask)
		if int(perm)&^mask&0o200 == 0 {
			attrs |= windows.FILE_ATTRIBUTE_READONLY
		}
	}
	if flag&os.O_SYNC != 0 {
		attrs |= windows.FILE_FLAG_WRITE_THROUGH
	}
	p, err := windows.UTF16PtrFromString(uvPath(name))
	if err != nil {
		return fail(err)
	}
	share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE)
	h, err := windows.CreateFile(p, access, share, nil, disp, attrs, 0)
	if err != nil {
		if err == windows.ERROR_FILE_EXISTS && flag&(os.O_CREATE|os.O_EXCL) == os.O_CREATE {
			err = syscall.EISDIR
		}
		return fail(err)
	}
	return os.NewFile(uintptr(h), name), nil
}

// uvPath is an absolute path as libuv gets it from node, namespaced (\\?\C:\..., \\?\UNC\...),
// which lifts MAX_PATH.
func uvPath(name string) string {
	if !filepath.IsAbs(name) {
		return name
	}
	name = filepath.Clean(name)
	if len(name) > 2 && name[0] == '\\' && name[1] == '\\' {
		if name[2] == '?' || name[2] == '.' {
			return name
		}
		return `\\?\UNC\` + name[2:]
	}
	return `\\?\` + name
}
