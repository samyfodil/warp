package runtime

import (
	"encoding/binary"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/unix"
)

// glibc 2.39's termios on Linux. Its struct termios has 32 control characters, of which the kernel's
// (TCGETS) holds the first 19; tcgetattr fills the rest with _POSIX_VDISABLE, 0. The speeds are
// c_cflag's CBAUD|CBAUDEX bits, and cfsetispeed(0) marks c_iflag with glibc's IBAUD0, which
// tcsetattr clears before the kernel sees it.
const (
	termiosNCCS      = 32
	kernelNCCS       = 19
	kernelTermiosLen = 16 + 1 + kernelNCCS // four u32 flags, c_line, c_cc
	ibaud0           = 0o20000000000
	cbaudMask        = unix.CBAUD | unix.CBAUDEX
)

// termiosWord is a tcflag_t or speed_t, an unsigned int, from the C long Python gave.
func termiosWord(n int64) uint64 { return uint64(uint32(n)) }

func tcGetattr(fc hostos.FileControl, h int) (termiosAttr, error) {
	var a termiosAttr
	k := make([]byte, kernelTermiosLen)
	if _, err := fc.IoctlBuf(h, uint(unix.TCGETS), k); err != nil {
		return a, err
	}
	a.iflag = uint64(binary.NativeEndian.Uint32(k[0:]))
	a.oflag = uint64(binary.NativeEndian.Uint32(k[4:]))
	a.cflag = uint64(binary.NativeEndian.Uint32(k[8:]))
	a.lflag = uint64(binary.NativeEndian.Uint32(k[12:]))
	a.line = k[16]
	copy(a.cc[:], k[17:])
	a.ispeed = a.cflag & cbaudMask
	a.ospeed = a.ispeed
	return a, nil
}

func tcSetattr(fc hostos.FileControl, h, when int, a *termiosAttr) error {
	var cmd int
	switch when {
	case tcsaNow:
		cmd = unix.TCSETS
	case tcsaDrain:
		cmd = unix.TCSETSW
	case tcsaFlush:
		cmd = unix.TCSETSF
	default:
		return syscall.EINVAL
	}
	k := make([]byte, kernelTermiosLen)
	binary.NativeEndian.PutUint32(k[0:], uint32(a.iflag&^ibaud0))
	binary.NativeEndian.PutUint32(k[4:], uint32(a.oflag))
	binary.NativeEndian.PutUint32(k[8:], uint32(a.cflag))
	binary.NativeEndian.PutUint32(k[12:], uint32(a.lflag))
	k[16] = a.line
	copy(k[17:], a.cc[:kernelNCCS])
	_, err := fc.IoctlBuf(h, uint(cmd), k)
	return err
}

func cfGetospeed(a *termiosAttr) uint64 { return a.cflag & cbaudMask }

func cfGetispeed(a *termiosAttr) uint64 {
	if a.iflag&ibaud0 != 0 {
		return 0
	}
	return cfGetospeed(a)
}

func validSpeed(speed uint64) bool {
	return speed&^unix.CBAUD == 0 || speed >= unix.B57600 && speed <= unix.B4000000
}

func cfSetospeed(a *termiosAttr, speed uint64) error {
	if !validSpeed(speed) {
		return syscall.EINVAL
	}
	a.ospeed = speed
	a.cflag = a.cflag&^cbaudMask | speed
	return nil
}

func cfSetispeed(a *termiosAttr, speed uint64) error {
	if !validSpeed(speed) {
		return syscall.EINVAL
	}
	a.ispeed = speed
	if speed == 0 {
		a.iflag |= ibaud0
		return nil
	}
	a.iflag &^= ibaud0
	a.cflag = a.cflag&^cbaudMask | speed
	return nil
}

// tcSendbreak sends a break of about duration milliseconds, 0.25 to 0.5 s when it is not positive:
// TCSBRKP counts 100 ms units.
func tcSendbreak(fc hostos.FileControl, h, duration int) error {
	if duration <= 0 {
		_, err := fc.Ioctl(h, uint(unix.TCSBRK), 0)
		return err
	}
	_, err := fc.Ioctl(h, uint(unix.TCSBRKP), (duration+99)/100)
	return err
}

func tcDrain(fc hostos.FileControl, h int) error {
	_, err := fc.Ioctl(h, uint(unix.TCSBRK), 1)
	return err
}

func tcFlush(fc hostos.FileControl, h, queue int) error {
	_, err := fc.Ioctl(h, uint(unix.TCFLSH), queue)
	return err
}

func (r *Runtime) tcFlow(fd, h int, fc hostos.FileControl, action int) error {
	return r.termiosCall(func() error {
		_, err := fc.Ioctl(h, uint(unix.TCXONC), action)
		return err
	})
}
