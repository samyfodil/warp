//go:build unix

package fs

import "syscall"

const (
	oCreat = syscall.O_CREAT
	oExcl  = syscall.O_EXCL
)

// hostFlags is node's open flags as the os package's, which on Unix are the C library's too.
func hostFlags(f int) int { return f }
