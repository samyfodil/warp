package hostos

import "golang.org/x/sys/unix"

func (realProc) Getxattr(t XattrTarget, name string, buf []byte) (int, error) {
	switch {
	case t.Fd >= 0:
		return unix.Fgetxattr(t.Fd, name, buf)
	case t.Follow:
		return unix.Getxattr(t.Path, name, buf)
	}
	return unix.Lgetxattr(t.Path, name, buf)
}

func (realProc) Setxattr(t XattrTarget, name string, value []byte, flags int) error {
	switch {
	case t.Fd >= 0:
		return unix.Fsetxattr(t.Fd, name, value, flags)
	case t.Follow:
		return unix.Setxattr(t.Path, name, value, flags)
	}
	return unix.Lsetxattr(t.Path, name, value, flags)
}

func (realProc) Listxattr(t XattrTarget, buf []byte) (int, error) {
	switch {
	case t.Fd >= 0:
		return unix.Flistxattr(t.Fd, buf)
	case t.Follow:
		return unix.Listxattr(t.Path, buf)
	}
	return unix.Llistxattr(t.Path, buf)
}

func (realProc) Removexattr(t XattrTarget, name string) error {
	switch {
	case t.Fd >= 0:
		return unix.Fremovexattr(t.Fd, name)
	case t.Follow:
		return unix.Removexattr(t.Path, name)
	}
	return unix.Lremovexattr(t.Path, name)
}
