package hostos

import "syscall"

// Prlimit is Linux's: macOS has no prlimit(2).
func (realProc) Prlimit(pid, resource int, set bool, cur, max uint64) (uint64, uint64, error) {
	return 0, 0, syscall.ENOSYS
}
