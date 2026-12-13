//go:build unix

package net

import (
	"encoding/binary"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"golang.org/x/sys/unix"
)

const (
	afInet     = unix.AF_INET
	afInet6    = unix.AF_INET6
	afUnspec   = unix.AF_UNSPEC
	afUnix     = unix.AF_UNIX
	sockStream = unix.SOCK_STREAM
	sockDgram  = unix.SOCK_DGRAM
)

func setReuseAddr(n hostos.Net, fd int) error {
	return n.Setsockopt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, intOpt(1), 0)
}

func setReusePort(n hostos.Net, fd int) error {
	return n.Setsockopt(fd, unix.SOL_SOCKET, unix.SO_REUSEPORT, intOpt(1), 0)
}

func setV6Only(n hostos.Net, fd int, on bool) error {
	return n.Setsockopt(fd, unix.IPPROTO_IPV6, unix.IPV6_V6ONLY, boolOpt(on), 0)
}

func setNoDelay(n hostos.Net, fd int, on bool) error {
	return n.Setsockopt(fd, unix.IPPROTO_TCP, unix.TCP_NODELAY, boolOpt(on), 0)
}

// setKeepAlive is uv__tcp_keepalive: SO_KEEPALIVE, and when on, the idle time before the first
// probe (delay seconds), probes a second apart, ten of them.
func setKeepAlive(n hostos.Net, fd int, on bool, delay int) error {
	if err := n.Setsockopt(fd, unix.SOL_SOCKET, unix.SO_KEEPALIVE, boolOpt(on), 0); err != nil {
		return err
	}
	if !on {
		return nil
	}
	if delay < 1 {
		return syscall.EINVAL
	}
	if err := n.Setsockopt(fd, unix.IPPROTO_TCP, keepIdle, intOpt(delay), 0); err != nil {
		return err
	}
	if err := n.Setsockopt(fd, unix.IPPROTO_TCP, unix.TCP_KEEPINTVL, intOpt(1), 0); err != nil {
		return err
	}
	return n.Setsockopt(fd, unix.IPPROTO_TCP, unix.TCP_KEEPCNT, intOpt(10), 0)
}

// setLingerZero makes close reset the connection (uv_tcp_close_reset).
func setLingerZero(n hostos.Net, fd int) error {
	b := make([]byte, 8) // struct linger {int l_onoff; int l_linger;}
	binary.NativeEndian.PutUint32(b, 1)
	return n.Setsockopt(fd, unix.SOL_SOCKET, unix.SO_LINGER, b, 0)
}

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

func setNonblock(r *js.Runtime, fd int) error {
	p, ok := r.Host().Proc.(hostos.FileControl)
	if !ok {
		return syscall.ENOSYS
	}
	fl, err := p.Fcntl(fd, unix.F_GETFL, 0)
	if err != nil {
		return err
	}
	_, err = p.Fcntl(fd, unix.F_SETFL, fl|unix.O_NONBLOCK)
	return err
}

// unspecAddr is the address uv__udp_disconnect connects to: AF_UNSPEC.
func unspecAddr() hostos.Sockaddr { return &hostos.SockaddrRaw{Family: afUnspec} }

// fastLoopbackFail: a refused loopback connect fails at once here.
func fastLoopbackFail(hostos.Net, int, hostos.Sockaddr) {}
