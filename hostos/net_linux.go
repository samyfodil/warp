package hostos

import (
	"encoding/binary"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// On Linux the address-carrying calls take and give struct sockaddr bytes themselves, so an
// address round-trips exactly: IPv6 flow labels, abstract AF_UNIX names, paths that begin with '@'.

const sunPathOff = 2 // offsetof(struct sockaddr_un, sun_path)

func encodeSockaddr(sa Sockaddr) ([]byte, error) {
	b := make([]byte, 128)
	switch a := sa.(type) {
	case *SockaddrInet4:
		binary.NativeEndian.PutUint16(b, unix.AF_INET)
		binary.BigEndian.PutUint16(b[2:], uint16(a.Port))
		copy(b[4:], a.Addr[:])
		return b[:16], nil
	case *SockaddrInet6:
		binary.NativeEndian.PutUint16(b, unix.AF_INET6)
		binary.BigEndian.PutUint16(b[2:], uint16(a.Port))
		binary.BigEndian.PutUint32(b[4:], a.Flowinfo)
		copy(b[8:], a.Addr[:])
		binary.NativeEndian.PutUint32(b[24:], a.ScopeID)
		return b[:28], nil
	case *SockaddrUnix:
		if len(a.Name) > 108 {
			return nil, syscall.EINVAL
		}
		binary.NativeEndian.PutUint16(b, unix.AF_UNIX)
		copy(b[sunPathOff:], a.Name)
		n := sunPathOff + len(a.Name)
		if a.Name != "" && a.Name[0] != 0 {
			if len(a.Name) >= 108 {
				return nil, syscall.EINVAL
			}
			n++
		}
		return b[:n], nil
	case *SockaddrRaw:
		if len(a.Data) > 126 {
			return nil, syscall.EINVAL
		}
		binary.NativeEndian.PutUint16(b, uint16(a.Family))
		copy(b[2:], a.Data)
		return b[:2+len(a.Data)], nil
	}
	return nil, syscall.EAFNOSUPPORT
}

func decodeSockaddr(b []byte) Sockaddr {
	if len(b) < 2 {
		return nil
	}
	switch int(binary.NativeEndian.Uint16(b)) {
	case unix.AF_INET:
		if len(b) >= 8 {
			a := &SockaddrInet4{Port: int(binary.BigEndian.Uint16(b[2:]))}
			copy(a.Addr[:], b[4:8])
			return a
		}
	case unix.AF_INET6:
		if len(b) >= 24 {
			a := &SockaddrInet6{Port: int(binary.BigEndian.Uint16(b[2:])), Flowinfo: binary.BigEndian.Uint32(b[4:])}
			copy(a.Addr[:], b[8:24])
			if len(b) >= 28 {
				a.ScopeID = binary.NativeEndian.Uint32(b[24:])
			}
			return a
		}
	case unix.AF_UNIX:
		path := b[sunPathOff:]
		if len(path) > 0 && path[0] == 0 {
			return &SockaddrUnix{Name: string(path)}
		}
		for i, c := range path {
			if c == 0 {
				path = path[:i]
				break
			}
		}
		return &SockaddrUnix{Name: string(path)}
	}
	return &SockaddrRaw{Family: int(binary.NativeEndian.Uint16(b)), Data: append([]byte(nil), b[2:]...)}
}

func (realNet) Socket(family, typ, proto int) (int, error) {
	return unix.Socket(family, typ|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, proto)
}

func (realNet) Socketpair(family, typ, proto int) ([2]int, error) {
	return unix.Socketpair(family, typ|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, proto)
}

func sockaddrCall(trap uintptr, fd int, sa Sockaddr) error {
	b, err := encodeSockaddr(sa)
	if err != nil {
		return err
	}
	_, _, e := unix.Syscall(trap, uintptr(fd), uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return errnoOf(e)
}

func (realNet) Bind(fd int, sa Sockaddr) error    { return sockaddrCall(unix.SYS_BIND, fd, sa) }
func (realNet) Connect(fd int, sa Sockaddr) error { return sockaddrCall(unix.SYS_CONNECT, fd, sa) }

func nameCall(trap uintptr, fd int) (Sockaddr, error) {
	var b [128]byte
	n := uint32(len(b))
	_, _, e := unix.Syscall(trap, uintptr(fd), uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n)))
	if e != 0 {
		return nil, e
	}
	return decodeSockaddr(b[:min(int(n), len(b))]), nil
}

func (realNet) Getsockname(fd int) (Sockaddr, error) { return nameCall(unix.SYS_GETSOCKNAME, fd) }
func (realNet) Getpeername(fd int) (Sockaddr, error) { return nameCall(unix.SYS_GETPEERNAME, fd) }

func (realNet) Accept(fd int, addr bool) (int, Sockaddr, error) {
	if !addr {
		nfd, _, e := unix.Syscall6(unix.SYS_ACCEPT4, uintptr(fd), 0, 0, unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, 0, 0)
		if e != 0 {
			return -1, nil, e
		}
		return int(nfd), nil, nil
	}
	var b [128]byte
	n := uint32(len(b))
	nfd, _, e := unix.Syscall6(unix.SYS_ACCEPT4, uintptr(fd), uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n)),
		unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, 0, 0)
	if e != 0 {
		return -1, nil, e
	}
	return int(nfd), decodeSockaddr(b[:min(int(n), len(b))]), nil
}

func (realNet) Recvfrom(fd int, p []byte, flags int) (int, Sockaddr, error) {
	var b [128]byte
	n := uint32(len(b))
	r, _, e := unix.Syscall6(unix.SYS_RECVFROM, uintptr(fd), uintptr(bufPtr(p)), uintptr(len(p)), uintptr(flags),
		uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n)))
	if e != 0 {
		return -1, nil, e
	}
	var from Sockaddr
	if n > 0 {
		from = decodeSockaddr(b[:min(int(n), len(b))])
	}
	return int(r), from, nil
}

func (realNet) Sendto(fd int, p []byte, flags int, to Sockaddr) (int, error) {
	var sa []byte
	if to != nil {
		var err error
		if sa, err = encodeSockaddr(to); err != nil {
			return -1, err
		}
	}
	r, _, e := unix.Syscall6(unix.SYS_SENDTO, uintptr(fd), uintptr(bufPtr(p)), uintptr(len(p)), uintptr(flags), uintptr(bufPtr(sa)), uintptr(len(sa)))
	if e != 0 {
		return -1, e
	}
	return int(r), nil
}

func (realNet) Recvmsg(fd int, p, oob []byte, flags int) (int, int, int, Sockaddr, error) {
	var b [128]byte
	var iov unix.Iovec
	if len(p) > 0 {
		iov.Base = &p[0]
		iov.SetLen(len(p))
	}
	msg := unix.Msghdr{Name: &b[0], Namelen: uint32(len(b)), Iov: &iov, Iovlen: 1}
	if len(oob) > 0 {
		msg.Control = &oob[0]
		msg.SetControllen(len(oob))
	}
	r, _, e := unix.Syscall(unix.SYS_RECVMSG, uintptr(fd), uintptr(unsafe.Pointer(&msg)), uintptr(flags))
	if e != 0 {
		return -1, 0, 0, nil, e
	}
	var from Sockaddr
	if msg.Namelen > 0 {
		from = decodeSockaddr(b[:min(int(msg.Namelen), len(b))])
	}
	return int(r), int(msg.Controllen), int(msg.Flags), from, nil
}

func (realNet) Sendmsg(fd int, p, oob []byte, to Sockaddr, flags int) (int, error) {
	var iov unix.Iovec
	if len(p) > 0 {
		iov.Base = &p[0]
		iov.SetLen(len(p))
	}
	msg := unix.Msghdr{Iov: &iov, Iovlen: 1}
	if to != nil {
		sa, err := encodeSockaddr(to)
		if err != nil {
			return -1, err
		}
		msg.Name = &sa[0]
		msg.Namelen = uint32(len(sa))
	}
	if len(oob) > 0 {
		msg.Control = &oob[0]
		msg.SetControllen(len(oob))
	}
	r, _, e := unix.Syscall(unix.SYS_SENDMSG, uintptr(fd), uintptr(unsafe.Pointer(&msg)), uintptr(flags))
	if e != 0 {
		return -1, e
	}
	return int(r), nil
}

// MsgCmsgCloexec is the Recvmsg flag that makes the descriptors it receives close-on-exec.
const MsgCmsgCloexec = unix.MSG_CMSG_CLOEXEC
