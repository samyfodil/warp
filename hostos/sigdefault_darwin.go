package hostos

import (
	"syscall"
	"unsafe"
)

// setDefault sets sig's disposition to SIG_DFL with the sigaction system call, through libc's
// syscall(2): the kernel's struct __sigaction, whose trampoline SIG_DFL leaves unused.
func setDefault(sig int) {
	var act struct {
		handler, tramp uintptr
		mask           uint32
		flags          int32
	}
	syscall.Syscall(syscall.SYS_SIGACTION, uintptr(sig), uintptr(unsafe.Pointer(&act)), 0)
}
