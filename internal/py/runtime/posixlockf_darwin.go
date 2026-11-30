package runtime

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// The BSD libc's lockf tests with a write lock and reports a holder as EAGAIN.
const (
	lockfTestType = unix.F_WRLCK
	lockfTestErr  = syscall.EAGAIN
)
