//go:build linux || darwin

package hostos

import (
	"os"

	"golang.org/x/sys/unix"
)

func (realFs) Chown(name string, uid, gid int) error  { return os.Chown(name, uid, gid) }
func (realFs) Lchown(name string, uid, gid int) error { return os.Lchown(name, uid, gid) }

func (realFs) Mkfifo(name string, mode uint32) error { return unix.Mkfifo(name, mode) }

func (realFs) Mknod(name string, mode uint32, dev uint64) error {
	return unix.Mknod(name, mode, int(dev))
}

func (realProc) Sync() { unix.Sync() }

func (realProc) Fchown(fd, uid, gid int) error    { return unix.Fchown(fd, uid, gid) }
func (realProc) Fchmod(fd int, mode uint32) error { return unix.Fchmod(fd, mode) }
