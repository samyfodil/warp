package hostos

import (
	"bytes"

	"golang.org/x/sys/unix"
)

// OpenPty is Apple's openpty: posix_openpt, grantpt, unlockpt and the terminal end by ptsname, both
// then close-on-exec as os.openpty makes them.
func (realProc) OpenPty() (int, int, error) {
	m, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, -1, err
	}
	fail := func(err error) (int, int, error) {
		unix.Close(m)
		return -1, -1, err
	}
	if err := unix.IoctlSetInt(m, unix.TIOCPTYGRANT, 0); err != nil {
		return fail(err)
	}
	if err := unix.IoctlSetInt(m, unix.TIOCPTYUNLK, 0); err != nil {
		return fail(err)
	}
	name := make([]byte, 128)
	if _, err := (realProc{}).IoctlBuf(m, uint(unix.TIOCPTYGNAME), name); err != nil {
		return fail(err)
	}
	if i := bytes.IndexByte(name, 0); i >= 0 {
		name = name[:i]
	}
	s, err := unix.Open(string(name), unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return fail(err)
	}
	return m, s, nil
}

// Ttyname is a terminal's device path, which F_GETPATH gives for it.
func (realProc) Ttyname(fd int) (string, error) {
	if _, err := unix.IoctlGetTermios(fd, unix.TIOCGETA); err != nil {
		return "", err
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return "", err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFCHR {
		return "", unix.ENOTTY
	}
	buf := make([]byte, unix.PathMax)
	if _, err := (realProc{}).FcntlBuf(fd, unix.F_GETPATH, buf); err != nil {
		return "", err
	}
	if i := bytes.IndexByte(buf, 0); i >= 0 {
		buf = buf[:i]
	}
	return string(buf), nil
}
