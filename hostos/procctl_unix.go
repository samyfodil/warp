//go:build linux || darwin

package hostos

import (
	"syscall"

	"golang.org/x/sys/unix"
)

func (realProc) Getpgid(pid int) (int, error)  { return unix.Getpgid(pid) }
func (realProc) Getpgrp() int                  { return unix.Getpgrp() }
func (realProc) Getsid(pid int) (int, error)   { return unix.Getsid(pid) }
func (realProc) Setsid() (int, error)          { return unix.Setsid() }
func (realProc) Setpgid(pid, pgid int) error   { return unix.Setpgid(pid, pgid) }
func (realProc) Getgroups() ([]int, error)     { return unix.Getgroups() }
func (realProc) Tcgetpgrp(fd int) (int, error) { return unix.IoctlGetInt(fd, unix.TIOCGPGRP) }

func (realProc) Tcsetpgrp(fd, pgid int) error {
	return unix.IoctlSetPointerInt(fd, unix.TIOCSPGRP, pgid)
}

func (realProc) Setpriority(which, who, prio int) error { return unix.Setpriority(which, who, prio) }

// Nice is the C library's: the priority raised by inc, an EACCES reported as EPERM, the new one.
func (p realProc) Nice(inc int) (int, error) {
	cur, err := p.Getpriority(unix.PRIO_PROCESS, 0)
	if err != nil {
		return -1, err
	}
	if err := unix.Setpriority(unix.PRIO_PROCESS, 0, cur+inc); err != nil {
		if err == syscall.EACCES {
			return -1, syscall.EPERM
		}
		return -1, err
	}
	return p.Getpriority(unix.PRIO_PROCESS, 0)
}
