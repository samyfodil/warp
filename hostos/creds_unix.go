//go:build linux || darwin

package hostos

import "golang.org/x/sys/unix"

func (realProc) Setuid(uid int) error          { return unix.Setuid(uid) }
func (realProc) Setgid(gid int) error          { return unix.Setgid(gid) }
func (realProc) Setreuid(ruid, euid int) error { return unix.Setreuid(ruid, euid) }
func (realProc) Setregid(rgid, egid int) error { return unix.Setregid(rgid, egid) }
func (realProc) Setgroups(gids []int) error    { return unix.Setgroups(gids) }
