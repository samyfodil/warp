package hostos

import "golang.org/x/sys/unix"

func (realProc) Getresuid() (int, int, int, error) {
	r, e, s := unix.Getresuid()
	return r, e, s, nil
}

func (realProc) Getresgid() (int, int, int, error) {
	r, e, s := unix.Getresgid()
	return r, e, s, nil
}

// Seteuid and Setegid are glibc's: setresuid(-1, uid, -1), -1 itself being EINVAL.
func (realProc) Seteuid(uid int) error {
	if uid == -1 {
		return unix.EINVAL
	}
	return unix.Setresuid(-1, uid, -1)
}

func (realProc) Setegid(gid int) error {
	if gid == -1 {
		return unix.EINVAL
	}
	return unix.Setresgid(-1, gid, -1)
}

func (realProc) Setresuid(ruid, euid, suid int) error { return unix.Setresuid(ruid, euid, suid) }
func (realProc) Setresgid(rgid, egid, sgid int) error { return unix.Setresgid(rgid, egid, sgid) }
