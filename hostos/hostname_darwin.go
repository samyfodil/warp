package hostos

import (
	"unsafe"

	"golang.org/x/sys/unix"
)

// Sethostname is the C library's sethostname: the kern.hostname sysctl, written.
func (realNet) Sethostname(name []byte) error {
	mib := [2]int32{unix.CTL_KERN, unix.KERN_HOSTNAME}
	var p unsafe.Pointer
	if len(name) > 0 {
		p = unsafe.Pointer(&name[0])
	}
	_, _, e := unix.Syscall6(unix.SYS___SYSCTL, uintptr(unsafe.Pointer(&mib[0])), 2, 0, 0, uintptr(p), uintptr(len(name)))
	return errnoOf(e)
}
