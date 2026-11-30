package net

import (
	"encoding/binary"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/unix"
)

func setUDPReuseAddr(n hostos.Net, fd int) error {
	return n.Setsockopt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, intOpt(1), 0)
}

// setSourceMembership4: struct ip_mreq_source {group; interface; source} on Linux.
func setSourceMembership4(n hostos.Net, fd int, group, iface, source [4]byte, join bool) error {
	b := append(append(group[:], iface[:]...), source[:]...)
	opt := unix.IP_DROP_SOURCE_MEMBERSHIP
	if join {
		opt = unix.IP_ADD_SOURCE_MEMBERSHIP
	}
	return n.Setsockopt(fd, unix.IPPROTO_IP, opt, b, 0)
}

// setSourceMembership6: struct group_source_req {uint32 interface; (pad); sockaddr_storage group;
// sockaddr_storage source}, the storage 8-byte aligned.
func setSourceMembership6(n hostos.Net, fd int, group, source [16]byte, index int, join bool) error {
	b := make([]byte, 8+128+128)
	binary.NativeEndian.PutUint32(b, uint32(index))
	put := func(off int, addr [16]byte) {
		binary.NativeEndian.PutUint16(b[off:], unix.AF_INET6)
		copy(b[off+8:], addr[:])
	}
	put(8, group)
	put(8+128, source)
	opt := unix.MCAST_LEAVE_SOURCE_GROUP
	if join {
		opt = unix.MCAST_JOIN_SOURCE_GROUP
	}
	return n.Setsockopt(fd, unix.IPPROTO_IPV6, opt, b, 0)
}
