package hostnet

import (
	"encoding/binary"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/windows"
)

const (
	afInet     = windows.AF_INET
	afInet6    = windows.AF_INET6
	afUnspec   = windows.AF_UNSPEC
	sockStream = windows.SOCK_STREAM
	shutWr     = windows.SHUT_WR

	soError = 0x1007
)

// socketError is SO_ERROR: nil for a connect that succeeded.
func socketError(n hostos.Net, fd int) error {
	b, err := n.Getsockopt(fd, windows.SOL_SOCKET, soError, 4)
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
	n.Setsockopt(fd, windows.IPPROTO_TCP, windows.TCP_NODELAY, b, 0) // a latency setting: the connection works without it
}
