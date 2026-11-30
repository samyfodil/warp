package hostos

import (
	"os"
	"path/filepath"
	"strconv"

	"golang.org/x/sys/unix"
)

// OpenPty is glibc's openpty: /dev/ptmx unlocked, and the terminal end from TIOCGPTPEER, else by its
// /dev/pts name.
func (realProc) OpenPty() (int, int, error) {
	m, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, -1, err
	}
	if err := unix.IoctlSetPointerInt(m, unix.TIOCSPTLCK, 0); err != nil {
		unix.Close(m)
		return -1, -1, err
	}
	flags := unix.O_RDWR | unix.O_NOCTTY | unix.O_CLOEXEC
	if s, err := (realProc{}).Ioctl(m, unix.TIOCGPTPEER, flags); err == nil {
		return m, s, nil
	}
	n, err := unix.IoctlGetInt(m, unix.TIOCGPTN)
	if err != nil {
		unix.Close(m)
		return -1, -1, err
	}
	s, err := unix.Open("/dev/pts/"+strconv.Itoa(n), flags, 0)
	if err != nil {
		unix.Close(m)
		return -1, -1, err
	}
	return m, s, nil
}

// Ttyname is glibc's ttyname_r: a terminal's /proc/self/fd link when it names the same device, else
// the device found under /dev/pts or /dev.
func (realProc) Ttyname(fd int) (string, error) {
	if _, err := unix.IoctlGetTermios(fd, unix.TCGETS); err != nil {
		return "", err
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return "", err
	}
	same := func(p string) bool {
		var s unix.Stat_t
		return unix.Stat(p, &s) == nil && s.Mode&unix.S_IFMT == unix.S_IFCHR && s.Rdev == st.Rdev && s.Ino == st.Ino
	}
	if p, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(fd)); err == nil && same(p) {
		return p, nil
	}
	for _, dir := range []string{"/dev/pts", "/dev"} {
		ents, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if p := filepath.Join(dir, e.Name()); same(p) {
				return p, nil
			}
		}
	}
	return "", unix.ENODEV
}
