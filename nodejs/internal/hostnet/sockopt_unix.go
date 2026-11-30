//go:build unix

package hostnet

import (
	"encoding/binary"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/unix"
)

const (
	afInet     = unix.AF_INET
	afInet6    = unix.AF_INET6
	afUnspec   = unix.AF_UNSPEC
	sockStream = unix.SOCK_STREAM
	shutWr     = unix.SHUT_WR
)

// socketError is SO_ERROR: nil for a connect that succeeded.
func socketError(n hostos.Net, fd int) error {
	b, err := n.Getsockopt(fd, unix.SOL_SOCKET, unix.SO_ERROR, 4)
	if err != nil {
		return err
	}
	if len(b) < 4 {
		return syscall.EINVAL
	}
	if e := syscall.Errno(binary.NativeEndian.Uint32(b)); e != 0 {
		return e
	}
	return nil
}

// setNoDelay turns off Nagle's algorithm, as undici's sockets have it off.
func setNoDelay(n hostos.Net, fd int) {
	b := make([]byte, 4)
	binary.NativeEndian.PutUint32(b, 1)
	n.Setsockopt(fd, unix.IPPROTO_TCP, unix.TCP_NODELAY, b, 0) // a latency setting: the connection works without it
}
