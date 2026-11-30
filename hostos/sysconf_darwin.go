package hostos

import (
	"runtime"
	"syscall"
	"unsafe"
)

// sysconf(3), confstr(3), pathconf(2) and fpathconf(2) on macOS are the C library's own, called
// through libSystem as golang.org/x/sys calls it (a trampoline per function, the runtime's
// syscall), with errno cleared before and read after on the same thread.

//go:linkname syscall_syscall syscall.syscall
func syscall_syscall(fn, a1, a2, a3 uintptr) (r1, r2 uintptr, err syscall.Errno)

//go:linkname syscall_rawSyscall syscall.rawSyscall
func syscall_rawSyscall(fn, a1, a2, a3 uintptr) (r1, r2 uintptr, err syscall.Errno)

var (
	warpLibcSysconfAddr   uintptr
	warpLibcConfstrAddr   uintptr
	warpLibcPathconfAddr  uintptr
	warpLibcFpathconfAddr uintptr
	warpLibcErrorAddr     uintptr
)

//go:cgo_import_dynamic warp_libc_sysconf sysconf "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic warp_libc_confstr confstr "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic warp_libc_pathconf pathconf "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic warp_libc_fpathconf fpathconf "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic warp_libc_error __error "/usr/lib/libSystem.B.dylib"

// libcCall calls the C function at fn with errno cleared, and gives its result and errno.
func libcCall(fn, a1, a2, a3 uintptr) (uintptr, syscall.Errno) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p, _, _ := syscall_rawSyscall(warpLibcErrorAddr, 0, 0, 0)
	errno := (*int32)(unsafe.Add(unsafe.Pointer(nil), p))
	*errno = 0
	r, _, _ := syscall_syscall(fn, a1, a2, a3)
	return r, syscall.Errno(*errno)
}

// longResult is a C function's long result: an error when it is -1 with errno set.
func longResult(r uintptr, e syscall.Errno) (int64, error) {
	v := int64(r)
	if v == -1 && e != 0 {
		return -1, e
	}
	return v, nil
}

func (realProc) Sysconf(name int) (int64, error) {
	return longResult(libcCall(warpLibcSysconfAddr, uintptr(name), 0, 0))
}

func (realProc) Confstr(name int) (string, bool, error) {
	buf := make([]byte, 255)
	for {
		n, e := libcCall(warpLibcConfstrAddr, uintptr(name), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		runtime.KeepAlive(buf)
		switch {
		case n == 0 && e != 0:
			return "", false, e
		case n == 0:
			return "", false, nil
		case int(n) > len(buf):
			buf = make([]byte, n)
			continue
		}
		return string(buf[:n-1]), true, nil
	}
}

func (realProc) Pathconf(path string, name int) (int64, error) {
	p, err := syscall.BytePtrFromString(path)
	if err != nil {
		return -1, err
	}
	r, e := libcCall(warpLibcPathconfAddr, uintptr(unsafe.Pointer(p)), uintptr(name), 0)
	runtime.KeepAlive(p)
	return longResult(r, e)
}

func (realProc) Fpathconf(fd, name int) (int64, error) {
	return longResult(libcCall(warpLibcFpathconfAddr, uintptr(fd), uintptr(name), 0))
}
