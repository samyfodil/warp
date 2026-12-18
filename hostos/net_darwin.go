package hostos

import (
	"encoding/binary"
	"syscall"

	"golang.org/x/sys/unix"
)

// On macOS the address-carrying calls go through golang.org/x/sys/unix, whose addresses carry no
// IPv6 flow label: a flowinfo given is not sent and one received reads 0.

func toUnix(sa Sockaddr) (unix.Sockaddr, error) {
	switch a := sa.(type) {
	case *SockaddrInet4:
		return &unix.SockaddrInet4{Port: a.Port, Addr: a.Addr}, nil
	case *SockaddrInet6:
		return &unix.SockaddrInet6{Port: a.Port, ZoneId: a.ScopeID, Addr: a.Addr}, nil
	case *SockaddrUnix:
		return &unix.SockaddrUnix{Name: a.Name}, nil
	case *SockaddrRaw:
		if a.Family == unix.AF_SYSTEM && len(a.Data) >= 10 {
			return &unix.SockaddrCtl{ID: binary.NativeEndian.Uint32(a.Data[2:]), Unit: binary.NativeEndian.Uint32(a.Data[6:])}, nil
		}
	}
	return nil, syscall.EAFNOSUPPORT
}

func fromUnix(sa unix.Sockaddr) Sockaddr {
	switch a := sa.(type) {
	case *unix.SockaddrInet4:
		return &SockaddrInet4{Port: a.Port, Addr: a.Addr}
	case *unix.SockaddrInet6:
		return &SockaddrInet6{Port: a.Port, ScopeID: a.ZoneId, Addr: a.Addr}
	case *unix.SockaddrUnix:
		return &SockaddrUnix{Name: a.Name}
	case *unix.SockaddrCtl:
		b := make([]byte, unix.SizeofSockaddrCtl-2)
		binary.NativeEndian.PutUint16(b, unix.AF_SYS_CONTROL)
		binary.NativeEndian.PutUint32(b[2:], a.ID)
		binary.NativeEndian.PutUint32(b[6:], a.Unit)
		return &SockaddrRaw{Family: unix.AF_SYSTEM, Data: b}
	}
	return nil
}

func (realNet) Socket(family, typ, proto int) (int, error) {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	fd, err := unix.Socket(family, typ, proto)
	if err != nil {
		return -1, err
	}
	if err := nonblockCloexec(fd); err != nil {
		unix.Close(fd)
		return -1, err
	}
	return fd, nil
}

func (realNet) Socketpair(family, typ, proto int) ([2]int, error) {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	fds, err := unix.Socketpair(family, typ, proto)
	if err != nil {
		return fds, err
	}
	for _, fd := range fds {
		if err := nonblockCloexec(fd); err != nil {
			unix.Close(fds[0])
			unix.Close(fds[1])
			return [2]int{-1, -1}, err
		}
	}
	return fds, nil
}

func (realNet) Bind(fd int, sa Sockaddr) error {
	u, err := toUnix(sa)
	if err != nil {
		return err
	}
	return unix.Bind(fd, u)
}

func (realNet) Connect(fd int, sa Sockaddr) error {
	u, err := toUnix(sa)
	if err != nil {
		return err
	}
	return unix.Connect(fd, u)
}

func (realNet) Accept(fd int, addr bool) (int, Sockaddr, error) {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	if !addr {
		r, _, e := unix.Syscall(unix.SYS_ACCEPT, uintptr(fd), 0, 0)
		if e != 0 {
			return -1, nil, e
		}
		if err := nonblockCloexec(int(r)); err != nil {
			unix.Close(int(r))
			return -1, nil, err
		}
		return int(r), nil, nil
	}
	nfd, sa, err := unix.Accept(fd)
	if err != nil {
		return -1, nil, err
	}
	if err := nonblockCloexec(nfd); err != nil {
		unix.Close(nfd)
		return -1, nil, err
	}
	return nfd, fromUnix(sa), nil
}

func (realNet) Getsockname(fd int) (Sockaddr, error) {
	sa, err := unix.Getsockname(fd)
	return fromUnix(sa), err
}

func (realNet) Getpeername(fd int) (Sockaddr, error) {
	sa, err := unix.Getpeername(fd)
	return fromUnix(sa), err
}

func (realNet) Recvfrom(fd int, p []byte, flags int) (int, Sockaddr, error) {
	n, sa, err := unix.Recvfrom(fd, p, flags)
	return n, fromUnix(sa), err
}

func (realNet) Sendto(fd int, p []byte, flags int, to Sockaddr) (int, error) {
	if to == nil {
		return unix.Write(fd, p)
	}
	u, err := toUnix(to)
	if err != nil {
		return -1, err
	}
	if err := unix.Sendto(fd, p, flags, u); err != nil {
		return -1, err
	}
	return len(p), nil
}

func (realNet) Recvmsg(fd int, p, oob []byte, flags int) (int, int, int, Sockaddr, error) {
	n, oobn, rflags, sa, err := unix.Recvmsg(fd, p, oob, flags&^MsgCmsgCloexec)
	if err == nil && flags&MsgCmsgCloexec != 0 {
		for _, r := range ParseRights(oob[:oobn]) {
			unix.CloseOnExec(r)
		}
	}
	return n, oobn, rflags, fromUnix(sa), err
}

func (realNet) Sendmsg(fd int, p, oob []byte, to Sockaddr, flags int) (int, error) {
	var u unix.Sockaddr
	if to != nil {
		var err error
		if u, err = toUnix(to); err != nil {
			return -1, err
		}
	}
	return unix.SendmsgN(fd, p, oob, u, flags)
}
