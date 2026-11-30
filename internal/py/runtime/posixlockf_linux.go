package runtime

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// glibc's lockf tests with a read lock and reports a holder as EACCES.
const (
	lockfTestType = unix.F_RDLCK
	lockfTestErr  = syscall.EACCES
)
