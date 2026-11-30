//go:build unix

package net

import (
	"encoding/binary"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/unix"
)

const (
	ipprotoIP         = unix.IPPROTO_IP
	ipprotoIPv6       = unix.IPPROTO_IPV6
	ipTTL             = unix.IP_TTL
	ipMulticastTTL    = unix.IP_MULTICAST_TTL
	ipMulticastLoop   = unix.IP_MULTICAST_LOOP
	ipMulticastIf     = unix.IP_MULTICAST_IF
	ipv6UnicastHops   = unix.IPV6_UNICAST_HOPS
	ipv6MulticastHops = unix.IPV6_MULTICAST_HOPS
	ipv6MulticastLoop = unix.IPV6_MULTICAST_LOOP
	ipv6MulticastIf   = unix.IPV6_MULTICAST_IF
)

func setBroadcast(n hostos.Net, fd int, on bool) error {
	return n.Setsockopt(fd, unix.SOL_SOCKET, unix.SO_BROADCAST, boolOpt(on), 0)
}

// bufferSize is uv_recv_buffer_size / uv_send_buffer_size: the size when size is 0, else set.
func bufferSize(n hostos.Net, fd int, recv bool, size int) (int, error) {
	opt := unix.SO_SNDBUF
	if recv {
		opt = unix.SO_RCVBUF
	}
	if size != 0 {
		return 0, n.Setsockopt(fd, unix.SOL_SOCKET, opt, intOpt(size), 0)
	}
	b, err := n.Getsockopt(fd, unix.SOL_SOCKET, opt, 4)
	if err != nil {
		return 0, err
	}
	if len(b) < 4 {
		return 0, syscall.EINVAL
	}
	return int(int32(binary.NativeEndian.Uint32(b))), nil
}

// setMembership4 joins or leaves an IPv4 group: struct ip_mreq {group; interface}.
func setMembership4(n hostos.Net, fd int, group, iface [4]byte, join bool) error {
	b := append(group[:], iface[:]...)
	opt := unix.IP_DROP_MEMBERSHIP
	if join {
		opt = unix.IP_ADD_MEMBERSHIP
	}
	return n.Setsockopt(fd, unix.IPPROTO_IP, opt, b, 0)
}

// setMembership6 joins or leaves an IPv6 group: struct ipv6_mreq {group; interface index}.
func setMembership6(n hostos.Net, fd int, group [16]byte, index int, join bool) error {
	b := make([]byte, 20)
	copy(b, group[:])
	binary.NativeEndian.PutUint32(b[16:], uint32(index))
	opt := unix.IPV6_LEAVE_GROUP
	if join {
		opt = unix.IPV6_JOIN_GROUP
	}
	return n.Setsockopt(fd, unix.IPPROTO_IPV6, opt, b, 0)
}
