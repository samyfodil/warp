package hostos

import "syscall"

// Fdatasync: macOS has no fdatasync, and os has none there.
func (realProc) Fdatasync(fd int) error { return syscall.ENOSYS }
