package runtime

import (
	"encoding/binary"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/unix"
)

// Apple's libc termios. Its struct termios is the kernel's (TIOCGETA): four unsigned long flags, 20
// control characters, then c_ispeed and c_ospeed, which cfgetispeed and cfsetispeed read and write
// as they are. tcsetattr's TCSASOFT keeps the hardware settings (CIGNORE).
const (
	termiosNCCS = 20
	termiosLen  = 72 // 4*8 flags, c_cc[20], padding to 56, two speeds
	termiosSoft = 0x10
	cignore     = 0x1
	vdisable    = 0xff // _POSIX_VDISABLE
	fread       = 0x1  // <sys/fcntl.h>, TIOCFLUSH's queues
	fwrite      = 0x2
)

// termiosWord is a tcflag_t or speed_t, an unsigned long, from the C long Python gave.
func termiosWord(n int64) uint64 { return uint64(n) }

func tcGetattr(fc hostos.FileControl, h int) (termiosAttr, error) {
	var a termiosAttr
	k := make([]byte, termiosLen)
	if _, err := fc.IoctlBuf(h, uint(unix.TIOCGETA), k); err != nil {
		return a, err
	}
	a.iflag = binary.NativeEndian.Uint64(k[0:])
	a.oflag = binary.NativeEndian.Uint64(k[8:])
	a.cflag = binary.NativeEndian.Uint64(k[16:])
	a.lflag = binary.NativeEndian.Uint64(k[24:])
	copy(a.cc[:], k[32:])
	a.ispeed = binary.NativeEndian.Uint64(k[56:])
	a.ospeed = binary.NativeEndian.Uint64(k[64:])
	return a, nil
}

func tcSetattr(fc hostos.FileControl, h, when int, a *termiosAttr) error {
	cflag := a.cflag
	if when&termiosSoft != 0 {
		cflag |= cignore
	}
	var cmd uint
	switch when &^ termiosSoft {
	case tcsaNow:
		cmd = unix.TIOCSETA
	case tcsaDrain:
		cmd = unix.TIOCSETAW
	case tcsaFlush:
		cmd = unix.TIOCSETAF
	default:
		return syscall.EINVAL
	}
	k := make([]byte, termiosLen)
	binary.NativeEndian.PutUint64(k[0:], a.iflag)
	binary.NativeEndian.PutUint64(k[8:], a.oflag)
	binary.NativeEndian.PutUint64(k[16:], cflag)
	binary.NativeEndian.PutUint64(k[24:], a.lflag)
	copy(k[32:], a.cc[:])
	binary.NativeEndian.PutUint64(k[56:], a.ispeed)
	binary.NativeEndian.PutUint64(k[64:], a.ospeed)
	_, err := fc.IoctlBuf(h, cmd, k)
	return err
}

func cfGetispeed(a *termiosAttr) uint64 { return a.ispeed }
func cfGetospeed(a *termiosAttr) uint64 { return a.ospeed }

func cfSetispeed(a *termiosAttr, speed uint64) error {
	a.ispeed = speed
	return nil
}

func cfSetospeed(a *termiosAttr, speed uint64) error {
	a.ospeed = speed
	return nil
}

// tcSendbreak holds a break for 0.4 s whatever the duration, as Apple's libc does.
func tcSendbreak(fc hostos.FileControl, h, duration int) error {
	if _, err := fc.Ioctl(h, uint(unix.TIOCSBRK), 0); err != nil {
		return err
	}
	time.Sleep(400 * time.Millisecond)
	_, err := fc.Ioctl(h, uint(unix.TIOCCBRK), 0)
	return err
}

func tcDrain(fc hostos.FileControl, h int) error {
	_, err := fc.Ioctl(h, uint(unix.TIOCDRAIN), 0)
	return err
}

func tcFlush(fc hostos.FileControl, h, queue int) error {
	var com int32
	switch queue {
	case unix.TCIFLUSH:
		com = fread
	case unix.TCOFLUSH:
		com = fwrite
	case unix.TCIOFLUSH:
		com = fread | fwrite
	default:
		return syscall.EINVAL
	}
	b := make([]byte, 4)
	binary.NativeEndian.PutUint32(b, uint32(com))
	_, err := fc.IoctlBuf(h, uint(unix.TIOCFLUSH), b)
	return err
}

// tcFlow suspends or restarts output by ioctl, and input by writing the STOP or START character.
func (r *Runtime) tcFlow(fd, h int, fc hostos.FileControl, action int) error {
	switch action {
	case unix.TCOOFF:
		return r.termiosCall(func() error { _, err := fc.Ioctl(h, uint(unix.TIOCSTOP), 0); return err })
	case unix.TCOON:
		return r.termiosCall(func() error { _, err := fc.Ioctl(h, uint(unix.TIOCSTART), 0); return err })
	case unix.TCIOFF, unix.TCION:
		var a termiosAttr
		if err := r.termiosCall(func() (err error) { a, err = tcGetattr(fc, h); return }); err != nil {
			return err
		}
		c := a.cc[unix.VSTART]
		if action == unix.TCIOFF {
			c = a.cc[unix.VSTOP]
		}
		if c == vdisable {
			return nil
		}
		d, _, err := r.fdOf(Int(int64(fd)))
		if err != nil {
			return err
		}
		if _, err := r.fdWrite(d, []byte{c}); err != nil {
			return r.termiosErr(err)
		}
		return nil
	}
	return r.termiosErr(syscall.EINVAL)
}
