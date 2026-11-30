package hostos

import (
	"syscall"

	"golang.org/x/sys/unix"
)

func (realProc) Seteuid(uid int) error { return unix.Seteuid(uid) }
func (realProc) Setegid(gid int) error { return unix.Setegid(gid) }

// macOS has no getresuid or setresuid, and os has none there.

func (realProc) Getresuid() (int, int, int, error)    { return -1, -1, -1, syscall.ENOSYS }
func (realProc) Getresgid() (int, int, int, error)    { return -1, -1, -1, syscall.ENOSYS }
func (realProc) Setresuid(ruid, euid, suid int) error { return syscall.ENOSYS }
func (realProc) Setresgid(rgid, egid, sgid int) error { return syscall.ENOSYS }
