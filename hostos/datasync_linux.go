package hostos

import "golang.org/x/sys/unix"

func (realProc) Fdatasync(fd int) error { return unix.Fdatasync(fd) }
