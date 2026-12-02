package hostos

import (
	"io/fs"
	"os"
	"runtime"
	"syscall"
)

// access checks existence and, for W_OK, the read-only attribute: Windows has no access(2).
func access(name string, mode uint32) error {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	attr, err := syscall.GetFileAttributes(p)
	if err != nil {
		return err
	}
	// W_OK fails on a read-only file that is not a directory, as libuv's fs__access and CPython's
	// os.access test it; R_OK and X_OK always pass.
	if mode&2 != 0 && attr&syscall.FILE_ATTRIBUTE_READONLY != 0 && attr&syscall.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return syscall.Errno(5) // ERROR_ACCESS_DENIED
	}
	return nil
}

func getwd() (string, error) { return os.Getwd() }

func umask(mask int) int { return crtUmask(mask) }

func terminal(fd uintptr) (bool, int, int) { return false, 0, 0 }

func sysOf(fi fs.FileInfo) (StatSys, bool) { return StatSys{}, false }

func uname() [5]string {
	h, _ := os.Hostname()
	return [5]string{"Windows", h, "", "", runtime.GOARCH}
}
