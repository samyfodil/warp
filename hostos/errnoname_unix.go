//go:build unix

package hostos

import "golang.org/x/sys/unix"

// ErrnoName is the name of err's errno, as Errno reads it.
func ErrnoName(err error) string { return unix.ErrnoName(Errno(err)) }
