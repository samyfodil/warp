package hostos

import (
	"errors"
	"fmt"
	"syscall"
)

// Net is a host that lets a program use sockets and resolve names (Python's _socket); without it
// those fail with ENOSYS. A socket is a host descriptor, non-blocking and closed on exec, that
// the program's descriptor table holds like a file; blocking is the caller's to emulate.
type Net interface {
	Socket(family, typ, proto int) (fd int, err error)
	Socketpair(family, typ, proto int) (fds [2]int, err error)
	Bind(fd int, sa Sockaddr) error
	Connect(fd int, sa Sockaddr) error
	Listen(fd, backlog int) error
	// Accept gives the new connection's descriptor, non-blocking and closed on exec, and its peer's
	// address when addr (a family whose accept takes no address buffer, Linux's AF_ALG, gives none).
	Accept(fd int, addr bool) (nfd int, sa Sockaddr, err error)
	Getsockname(fd int) (Sockaddr, error)
	Getpeername(fd int) (Sockaddr, error)
	// Getsockopt reads at most size bytes of an option; Setsockopt writes val, or a NULL value of
	// nullLen bytes when val is nil.
	Getsockopt(fd, level, opt, size int) ([]byte, error)
	Setsockopt(fd, level, opt int, val []byte, nullLen int) error
	Shutdown(fd, how int) error
	Recvfrom(fd int, p []byte, flags int) (n int, from Sockaddr, err error)
	// Sendto sends to to, or on the connection when to is nil.
	Sendto(fd int, p []byte, flags int, to Sockaddr) (int, error)
	Recvmsg(fd int, p, oob []byte, flags int) (n, oobn, recvflags int, from Sockaddr, err error)
	Sendmsg(fd int, p, oob []byte, to Sockaddr, flags int) (int, error)
	// GetAddrInfo is getaddrinfo(3); a nil host or service is NULL. Its errors are *GaiError.
	GetAddrInfo(host, service *string, hints AddrInfo) ([]AddrInfo, error)
	// GetNameInfo is getnameinfo(3).
	GetNameInfo(sa Sockaddr, flags int) (host, service string, err error)
	// GetServByName and GetServByPort read the services database; proto "" matches any.
	GetServByName(name, proto string) (port int, err error)
	GetServByPort(port int, proto string) (name string, err error)
	// GetProtoByName reads the protocols database.
	GetProtoByName(name string) (int, error)
	// Sethostname is sethostname(2); Interfaces lists the network interfaces by index and name.
	Sethostname(name []byte) error
	Interfaces() ([]Interface, error)
}

// Interface is a network interface.
type Interface struct {
	Index int
	Name  string
}

// Sockaddr is a socket address: *SockaddrInet4, *SockaddrInet6, *SockaddrUnix, or the raw bytes
// of another family's (*SockaddrRaw).
type Sockaddr interface{ sockaddr() }

// SockaddrInet4 is struct sockaddr_in.
type SockaddrInet4 struct {
	Port int
	Addr [4]byte
}

// SockaddrInet6 is struct sockaddr_in6.
type SockaddrInet6 struct {
	Port     int
	Flowinfo uint32
	Addr     [16]byte
	ScopeID  uint32
}

// SockaddrUnix is struct sockaddr_un: a path, a name in Linux's abstract namespace (a leading
// NUL), or "" for Linux's autobind.
type SockaddrUnix struct {
	Name string
}

// SockaddrRaw is the address of a family Sockaddr has no type for.
type SockaddrRaw struct {
	Family int
	Data   []byte
}

func (*SockaddrInet4) sockaddr() {}
func (*SockaddrInet6) sockaddr() {}
func (*SockaddrUnix) sockaddr()  {}
func (*SockaddrRaw) sockaddr()   {}

// AddrInfo is struct addrinfo; as a hint, Addr is nil and Flags the AI_* flags.
type AddrInfo struct {
	Flags, Family, Socktype, Protocol int
	Canonname                         string
	Addr                              Sockaddr
}

// GaiError is a getaddrinfo or getnameinfo failure: the host's EAI_* code and gai_strerror's text.
// Code EAI_SYSTEM carries the errno in Errno.
type GaiError struct {
	Code  int
	Msg   string
	Errno error
}

func (e *GaiError) Error() string { return fmt.Sprintf("[Errno %d] %s", e.Code, e.Msg) }

// WouldBlock is whether err is a non-blocking socket's refusal to wait: EAGAIN or EWOULDBLOCK, a
// Windows host's WSAEWOULDBLOCK.
func WouldBlock(err error) bool {
	if code, ok := WinError(err); ok {
		return code == wsaEWouldBlock
	}
	return errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EWOULDBLOCK)
}

// InProgress is whether err is a non-blocking connect's that goes on: EINPROGRESS, a Windows
// host's WSAEWOULDBLOCK.
func InProgress(err error) bool {
	if code, ok := WinError(err); ok {
		return code == wsaEWouldBlock
	}
	return errors.Is(err, syscall.EINPROGRESS)
}

// wsaEWouldBlock is WSAEWOULDBLOCK.
const wsaEWouldBlock = 10035
