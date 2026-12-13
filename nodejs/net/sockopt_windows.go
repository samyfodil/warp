package net

import (
	"encoding/binary"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"golang.org/x/sys/windows"
)

// The socket options as libuv's Windows tcp.c and udp.c set them.
const (
	afInet     = windows.AF_INET
	afInet6    = windows.AF_INET6
	afUnspec   = windows.AF_UNSPEC
	afUnix     = windows.AF_UNIX
	sockStream = windows.SOCK_STREAM
	sockDgram  = windows.SOCK_DGRAM

	soError = 0x1007
)

// setReuseAddr: libuv's Windows bind sets no SO_REUSEADDR, which there lets another socket take a
// port in use.
func setReuseAddr(hostos.Net, int) error { return nil }

// setReusePort: Windows has no SO_REUSEPORT, and libuv refuses UV_TCP_REUSEPORT and
// UV_UDP_REUSEPORT.
func setReusePort(hostos.Net, int) error { return syscall.ENOTSUP }

func setV6Only(n hostos.Net, fd int, on bool) error {
	return n.Setsockopt(fd, windows.IPPROTO_IPV6, windows.IPV6_V6ONLY, boolOpt(on), 0)
}

func setNoDelay(n hostos.Net, fd int, on bool) error {
	return n.Setsockopt(fd, windows.IPPROTO_TCP, windows.TCP_NODELAY, boolOpt(on), 0)
}

// setKeepAlive is uv__tcp_keepalive: SO_KEEPALIVE, and when on, the idle time before the first
// probe (delay seconds).
func setKeepAlive(n hostos.Net, fd int, on bool, delay int) error {
	if err := n.Setsockopt(fd, windows.SOL_SOCKET, windows.SO_KEEPALIVE, boolOpt(on), 0); err != nil {
		return err
	}
	if !on {
		return nil
	}
	if delay < 1 {
		return syscall.EINVAL
	}
	return n.Setsockopt(fd, windows.IPPROTO_TCP, windows.TCP_KEEPALIVE, intOpt(delay), 0)
}

// setLingerZero makes close reset the connection (uv_tcp_close_reset): struct linger {u_short
// l_onoff; u_short l_linger;}.
func setLingerZero(n hostos.Net, fd int) error {
	b := make([]byte, 4)
	binary.NativeEndian.PutUint16(b, 1)
	return n.Setsockopt(fd, windows.SOL_SOCKET, windows.SO_LINGER, b, 0)
}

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

// unspecAddr is the address uv__udp_disconnect connects to on Windows: a zeroed sockaddr_storage,
// which Winsock takes as AF_UNSPEC (a shorter address fails WSAEFAULT).
func unspecAddr() hostos.Sockaddr {
	return &hostos.SockaddrRaw{Family: afUnspec, Data: make([]byte, 126)}
}

func setNonblock(r *js.Runtime, fd int) error {
	ws, ok := r.Host().Net.(hostos.WinSockets)
	if !ok {
		return syscall.ENOSYS
	}
	return ws.SetSocketNonblocking(fd)
}

const (
	ipprotoIP         = windows.IPPROTO_IP
	ipprotoIPv6       = windows.IPPROTO_IPV6
	ipTTL             = windows.IP_TTL
	ipMulticastTTL    = windows.IP_MULTICAST_TTL
	ipMulticastLoop   = windows.IP_MULTICAST_LOOP
	ipMulticastIf     = windows.IP_MULTICAST_IF
	ipv6UnicastHops   = windows.IPV6_UNICAST_HOPS
	ipv6MulticastHops = windows.IPV6_MULTICAST_HOPS
	ipv6MulticastLoop = windows.IPV6_MULTICAST_LOOP
	ipv6MulticastIf   = windows.IPV6_MULTICAST_IF

	ipAddSourceMembership  = 15
	ipDropSourceMembership = 16
	mcastJoinSourceGroup   = 45
	mcastLeaveSourceGroup  = 46
)

func setBroadcast(n hostos.Net, fd int, on bool) error {
	return n.Setsockopt(fd, windows.SOL_SOCKET, windows.SO_BROADCAST, boolOpt(on), 0)
}

// bufferSize is uv_recv_buffer_size / uv_send_buffer_size: the size when size is 0, else set.
func bufferSize(n hostos.Net, fd int, recv bool, size int) (int, error) {
	opt := windows.SO_SNDBUF
	if recv {
		opt = windows.SO_RCVBUF
	}
	if size != 0 {
		return 0, n.Setsockopt(fd, windows.SOL_SOCKET, opt, intOpt(size), 0)
	}
	b, err := n.Getsockopt(fd, windows.SOL_SOCKET, opt, 4)
	if err != nil {
		return 0, err
	}
	if len(b) < 4 {
		return 0, syscall.EINVAL
	}
	return int(int32(binary.NativeEndian.Uint32(b))), nil
}

// setUDPReuseAddr is UV_UDP_REUSEADDR, which on Windows is SO_REUSEADDR.
func setUDPReuseAddr(n hostos.Net, fd int) error {
	return n.Setsockopt(fd, windows.SOL_SOCKET, windows.SO_REUSEADDR, intOpt(1), 0)
}

// setMembership4 joins or leaves an IPv4 group: struct ip_mreq {group; interface}.
func setMembership4(n hostos.Net, fd int, group, iface [4]byte, join bool) error {
	b := append(group[:], iface[:]...)
	opt := windows.IP_DROP_MEMBERSHIP
	if join {
		opt = windows.IP_ADD_MEMBERSHIP
	}
	return n.Setsockopt(fd, windows.IPPROTO_IP, opt, b, 0)
}

// setMembership6 joins or leaves an IPv6 group: struct ipv6_mreq {group; interface index}.
func setMembership6(n hostos.Net, fd int, group [16]byte, index int, join bool) error {
	b := make([]byte, 20)
	copy(b, group[:])
	binary.NativeEndian.PutUint32(b[16:], uint32(index))
	opt := windows.IPV6_LEAVE_GROUP
	if join {
		opt = windows.IPV6_JOIN_GROUP
	}
	return n.Setsockopt(fd, windows.IPPROTO_IPV6, opt, b, 0)
}

// setSourceMembership4: struct ip_mreq_source {group; source; interface} on Windows.
func setSourceMembership4(n hostos.Net, fd int, group, iface, source [4]byte, join bool) error {
	b := append(append(group[:], source[:]...), iface[:]...)
	opt := ipDropSourceMembership
	if join {
		opt = ipAddSourceMembership
	}
	return n.Setsockopt(fd, windows.IPPROTO_IP, opt, b, 0)
}

// setSourceMembership6: struct group_source_req {ULONG interface; (pad); SOCKADDR_STORAGE group;
// SOCKADDR_STORAGE source}, the storage 8-byte aligned.
func setSourceMembership6(n hostos.Net, fd int, group, source [16]byte, index int, join bool) error {
	b := make([]byte, 8+128+128)
	binary.NativeEndian.PutUint32(b, uint32(index))
	put := func(off int, addr [16]byte) {
		binary.NativeEndian.PutUint16(b[off:], windows.AF_INET6)
		copy(b[off+8:], addr[:])
	}
	put(8, group)
	put(8+128, source)
	opt := mcastLeaveSourceGroup
	if join {
		opt = mcastJoinSourceGroup
	}
	return n.Setsockopt(fd, windows.IPPROTO_IPV6, opt, b, 0)
}

// sioTCPInitialRTO is SIO_TCP_INITIAL_RTO, _WSAIOW(IOC_VENDOR, 17).
const sioTCPInitialRTO = 0x98000011

// fastLoopbackFail is libuv's SIO_TCP_INITIAL_RTO on a TCP connect to a loopback address, as Go's
// dialer sets it too: no SYN retransmission, so a refused port fails at once, not after two
// seconds. Its TCP_INITIAL_RTO_PARAMETERS: the default round trip (0xffff), and
// TCP_INITIAL_RTO_NO_SYN_RETRANSMISSIONS (0xfe). A failure is ignored, as libuv ignores it.
func fastLoopbackFail(n hostos.Net, fd int, sa hostos.Sockaddr) {
	ws, ok := n.(hostos.WinSockets)
	if !ok {
		return
	}
	switch a := sa.(type) {
	case *hostos.SockaddrInet4:
		if a.Addr[0] != 127 {
			return
		}
	case *hostos.SockaddrInet6:
		if a.Addr != [16]byte{15: 1} {
			return
		}
	default:
		return
	}
	ws.SocketIoctl(fd, sioTCPInitialRTO, []byte{0xff, 0xff, 0xfe, 0})
}
