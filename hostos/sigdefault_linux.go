package hostos

import (
	"syscall"
	"unsafe"
)

// setDefault sets sig's disposition to SIG_DFL with rt_sigaction(2).
func setDefault(sig int) {
	var act struct {
		handler, flags, restorer uintptr
		mask                     uint64
	}
	syscall.RawSyscall6(syscall.SYS_RT_SIGACTION, uintptr(sig), uintptr(unsafe.Pointer(&act)), 0, 8, 0, 0)
}
