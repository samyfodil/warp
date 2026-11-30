package hostos

import (
	"unsafe"

	"golang.org/x/sys/unix"
)

var warpLibcFutimensAddr, warpLibcLchflagsAddr uintptr

//go:cgo_import_dynamic warp_libc_futimens futimens "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic warp_libc_lchflags lchflags "/usr/lib/libSystem.B.dylib"

// ChmodAt is fchmodat(2), which does not follow a last link when asked (lchmod).
func (realFs) ChmodAt(name string, mode uint32, follow bool) error {
	return unix.Fchmodat(unix.AT_FDCWD, name, mode, atFlag(follow, unix.AT_SYMLINK_NOFOLLOW))
}

// Futimens is libSystem's futimens(3).
func (realProc) Futimens(fd int, times *[2]Timespec) error {
	var p unsafe.Pointer
	if ts := unixTimes(times); ts != nil {
		p = unsafe.Pointer(&ts[0])
	}
	if r, e := libcCall(warpLibcFutimensAddr, uintptr(fd), uintptr(p), 0); int32(r) == -1 {
		return e
	}
	return nil
}

// Chflags is chflags(2), or libSystem's lchflags(3) for the link itself.
func (realFs) Chflags(name string, flags uint32, follow bool) error {
	if follow {
		return unix.Chflags(name, int(flags))
	}
	p, err := unix.BytePtrFromString(name)
	if err != nil {
		return err
	}
	if r, e := libcCall(warpLibcLchflagsAddr, uintptr(unsafe.Pointer(p)), uintptr(flags), 0); int32(r) == -1 {
		return e
	}
	return nil
}
