//go:build unix

package hostos

import "syscall"

func (realFs) Unlink(name string) error { return syscall.Unlink(name) }
func (realFs) Rmdir(name string) error  { return syscall.Rmdir(name) }
