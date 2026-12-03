//go:build !windows

package hostos

import "syscall"

// winError: only a Windows system's calls fail with its codes.
func winError(error) (uint32, bool) { return 0, false }

// ErrNotDir is the error of a call that needs a directory and was given a file.
const ErrNotDir = syscall.ENOTDIR
