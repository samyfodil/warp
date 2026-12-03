package hostos

import (
	"encoding/binary"
	"runtime"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The host's Winsock sockets. A socket is its SOCKET handle, which a program sees as its fileno:
// overlapped (WSA_FLAG_OVERLAPPED), not inherited, and non-blocking (FIONBIO), so a call that
// would wait fails with WSAEWOULDBLOCK and the caller waits for readiness itself. A call's error
// is the Winsock error code as a syscall.Errno.

var (
	ws2                             = windows.NewLazySystemDLL("ws2_32.dll")
	procAccept                      = ws2.NewProc("accept")
	procBind                        = ws2.NewProc("bind")
	procConnect                     = ws2.NewProc("connect")
	procClosesocket                 = ws2.NewProc("closesocket")
	procGetpeername                 = ws2.NewProc("getpeername")
	procGetsockname                 = ws2.NewProc("getsockname")
	procGetsockopt                  = ws2.NewProc("getsockopt")
	procSetsockopt                  = ws2.NewProc("setsockopt")
	procIoctlsocket                 = ws2.NewProc("ioctlsocket")
	procListen                      = ws2.NewProc("listen")
	procRecv                        = ws2.NewProc("recv")
	procRecvfrom                    = ws2.NewProc("recvfrom")
	procSendto                      = ws2.NewProc("sendto")
	procShutdown                    = ws2.NewProc("shutdown")
	procSelect                      = ws2.NewProc("select")
	procGetservbyname               = ws2.NewProc("getservbyname")
	procGetservbyport               = ws2.NewProc("getservbyport")
	procGetprotobyname              = ws2.NewProc("getprotobyname")
	procGethostbyname               = ws2.NewProc("gethostbyname")
	procGethostbyaddr               = ws2.NewProc("gethostbyaddr")
	procGetNameInfoW                = ws2.NewProc("GetNameInfoW")
	procWSADuplicateSocketW         = ws2.NewProc("WSADuplicateSocketW")
	procWSASocketW                  = ws2.NewProc("WSASocketW")
	procWSAIoctl                    = ws2.NewProc("WSAIoctl")
	iphlpapi                        = windows.NewLazySystemDLL("iphlpapi.dll")
	procGetIfTable2Ex               = iphlpapi.NewProc("GetIfTable2Ex")
	procFreeMibTable                = iphlpapi.NewProc("FreeMibTable")
	procConvertInterfaceLuidToNameW = iphlpapi.NewProc("ConvertInterfaceLuidToNameW")
)

const (
	winAFInet              = 2
	winAFInet6             = 23
	winFIONBIO             = 0x8004667e
	winFlagOverlapped      = 0x01
	winFlagNoHandleInherit = 0x80
	winFromProtocolInfo    = ^uintptr(0) // FROM_PROTOCOL_INFO, -1
	winInvalidSocket       = ^uintptr(0)
	winNIMaxHost           = 1025
	winNIMaxServ           = 32
)

// winNet is the host's own Winsock.
type winNet struct{}

func realNetOrNil() Net { return winNet{} }

var wsa struct {
	once sync.Once
	err  error
}

// wsaStart is WSAStartup, once, of Winsock 1.1 as socketmodule.c asks: a 1.1 caller's connect
// reports a connect already under way as WSAEINVAL, not WSAEALREADY.
func wsaStart() error {
	wsa.once.Do(func() {
		var d windows.WSAData
		wsa.err = windows.WSAStartup(0x0101, &d)
	})
	return wsa.err
}

// sockFail is a Winsock call's error where it returned SOCKET_ERROR (a C int -1), given what
// LazyProc.Call returns.
func sockFail(r1, _ uintptr, err error) error {
	if int32(r1) == -1 {
		return err
	}
	return nil
}

func encodeSockaddr(sa Sockaddr) ([]byte, error) {
	b := make([]byte, 128)
	switch a := sa.(type) {
	case *SockaddrInet4:
		binary.LittleEndian.PutUint16(b, winAFInet)
		binary.BigEndian.PutUint16(b[2:], uint16(a.Port))
		copy(b[4:], a.Addr[:])
		return b[:16], nil
	case *SockaddrInet6:
		binary.LittleEndian.PutUint16(b, winAFInet6)
		binary.BigEndian.PutUint16(b[2:], uint16(a.Port))
		binary.BigEndian.PutUint32(b[4:], a.Flowinfo)
		copy(b[8:], a.Addr[:])
		binary.LittleEndian.PutUint32(b[24:], a.ScopeID)
		return b[:28], nil
	case *SockaddrRaw:
		if len(a.Data) > 126 {
			return nil, syscall.Errno(windows.WSAEFAULT)
		}
		binary.LittleEndian.PutUint16(b, uint16(a.Family))
		copy(b[2:], a.Data)
		return b[:2+len(a.Data)], nil
	}
	return nil, syscall.Errno(windows.WSAEAFNOSUPPORT)
}

func decodeSockaddr(b []byte) Sockaddr {
	if len(b) < 2 {
		return nil
	}
	switch binary.LittleEndian.Uint16(b) {
	case winAFInet:
		if len(b) >= 8 {
			a := &SockaddrInet4{Port: int(binary.BigEndian.Uint16(b[2:]))}
			copy(a.Addr[:], b[4:8])
			return a
		}
	case winAFInet6:
		if len(b) >= 24 {
			a := &SockaddrInet6{Port: int(binary.BigEndian.Uint16(b[2:])), Flowinfo: binary.BigEndian.Uint32(b[4:])}
			copy(a.Addr[:], b[8:24])
			if len(b) >= 28 {
				a.ScopeID = binary.LittleEndian.Uint32(b[24:])
			}
			return a
		}
	}
	return &SockaddrRaw{Family: int(binary.LittleEndian.Uint16(b)), Data: append([]byte(nil), b[2:]...)}
}

// setSocketMode makes socket h non-blocking and not inherited.
func setSocketMode(h uintptr) error {
	arg := uint32(1)
	if err := sockFail(procIoctlsocket.Call(h, winFIONBIO, uintptr(unsafe.Pointer(&arg)))); err != nil {
		return err
	}
	return windows.SetHandleInformation(windows.Handle(h), windows.HANDLE_FLAG_INHERIT, 0)
}

func (winNet) Socket(family, typ, proto int) (int, error) {
	if err := wsaStart(); err != nil {
		return -1, err
	}
	h, _, err := procWSASocketW.Call(uintptr(family), uintptr(typ), uintptr(proto), 0, 0, winFlagOverlapped|winFlagNoHandleInherit)
	if h == winInvalidSocket {
		return -1, err
	}
	if err := setSocketMode(h); err != nil {
		procClosesocket.Call(h)
		return -1, err
	}
	return int(h), nil
}

// Socketpair: Winsock has none (socket.socketpair is Python's own there).
func (winNet) Socketpair(family, typ, proto int) ([2]int, error) {
	return [2]int{-1, -1}, syscall.Errno(windows.WSAEOPNOTSUPP)
}

func sockaddrCall(p *windows.LazyProc, fd int, sa Sockaddr) error {
	b, err := encodeSockaddr(sa)
	if err != nil {
		return err
	}
	return sockFail(p.Call(uintptr(fd), uintptr(unsafe.Pointer(&b[0])), uintptr(len(b))))
}

func (winNet) Bind(fd int, sa Sockaddr) error    { return sockaddrCall(procBind, fd, sa) }
func (winNet) Connect(fd int, sa Sockaddr) error { return sockaddrCall(procConnect, fd, sa) }
func (winNet) Listen(fd, backlog int) error {
	return sockFail(procListen.Call(uintptr(fd), uintptr(int32(backlog))))
}
func (winNet) Shutdown(fd, how int) error {
	if p := lookupPipe(fd); p != nil {
		return p.shutdown()
	}
	return sockFail(procShutdown.Call(uintptr(fd), uintptr(how)))
}

func nameCall(p *windows.LazyProc, fd int) (Sockaddr, error) {
	b := make([]byte, 128)
	n := int32(len(b))
	if err := sockFail(p.Call(uintptr(fd), uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n)))); err != nil {
		return nil, err
	}
	return decodeSockaddr(b[:n]), nil
}

func (winNet) Getsockname(fd int) (Sockaddr, error) { return nameCall(procGetsockname, fd) }
func (winNet) Getpeername(fd int) (Sockaddr, error) { return nameCall(procGetpeername, fd) }

func (winNet) Accept(fd int, addr bool) (int, Sockaddr, error) {
	b := make([]byte, 128)
	n := int32(len(b))
	h, _, err := procAccept.Call(uintptr(fd), uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n)))
	if h == winInvalidSocket {
		return -1, nil, err
	}
	if err := setSocketMode(h); err != nil {
		procClosesocket.Call(h)
		return -1, nil, err
	}
	return int(h), decodeSockaddr(b[:n]), nil
}

func (winNet) Getsockopt(fd, level, opt, size int) ([]byte, error) {
	buf := make([]byte, max(size, 1))
	n := int32(size)
	if err := sockFail(procGetsockopt.Call(uintptr(fd), uintptr(level), uintptr(opt), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))); err != nil {
		return nil, err
	}
	return buf[:min(int(n), size)], nil
}

func (winNet) Setsockopt(fd, level, opt int, val []byte, nullLen int) error {
	var p unsafe.Pointer
	n := len(val)
	if val == nil {
		n = nullLen
	} else if len(val) > 0 {
		p = unsafe.Pointer(&val[0])
	}
	return sockFail(procSetsockopt.Call(uintptr(fd), uintptr(level), uintptr(opt), uintptr(p), uintptr(n)))
}

// sysPtr is address p, which the system gave (memory of its own, never Go's), as a *T.
func sysPtr[T any](p uintptr) *T { return *(**T)(unsafe.Pointer(&p)) }

func bufPtr(p []byte) uintptr {
	if len(p) == 0 {
		return 0
	}
	return uintptr(unsafe.Pointer(&p[0]))
}

// Recvfrom gives the address buffer as the system left it: a connection-oriented socket's is the
// zeroed buffer, of family 0.
func (winNet) Recvfrom(fd int, p []byte, flags int) (int, Sockaddr, error) {
	b := make([]byte, 128)
	n := int32(len(b))
	got, _, err := procRecvfrom.Call(uintptr(fd), bufPtr(p), uintptr(len(p)), uintptr(flags), uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n)))
	if int32(got) == -1 {
		return 0, nil, err
	}
	var from Sockaddr
	if n > 0 {
		from = decodeSockaddr(b[:n])
	}
	return int(int32(got)), from, nil
}

func (winNet) Sendto(fd int, p []byte, flags int, to Sockaddr) (int, error) {
	var b []byte
	if to != nil {
		var err error
		if b, err = encodeSockaddr(to); err != nil {
			return 0, err
		}
	}
	n, _, err := procSendto.Call(uintptr(fd), bufPtr(p), uintptr(len(p)), uintptr(flags), bufPtr(b), uintptr(len(b)))
	runtime.KeepAlive(b)
	if int32(n) == -1 {
		return 0, err
	}
	return int(int32(n)), nil
}

// Recvmsg and Sendmsg: Python's socket has neither on Windows.
func (winNet) Recvmsg(fd int, p, oob []byte, flags int) (int, int, int, Sockaddr, error) {
	return 0, 0, 0, nil, syscall.Errno(windows.WSAEOPNOTSUPP)
}
func (winNet) Sendmsg(fd int, p, oob []byte, to Sockaddr, flags int) (int, error) {
	return 0, syscall.Errno(windows.WSAEOPNOTSUPP)
}

// GetAddrInfo is GetAddrInfoW. Its failures are the Winsock code, with the text socketmodule.c gives
// where it has no gai_strerror; Windows has no EAI_SYSTEM.
func (winNet) GetAddrInfo(host, service *string, hints AddrInfo) ([]AddrInfo, error) {
	if err := wsaStart(); err != nil {
		return nil, err
	}
	var hp, sp *uint16
	var err error
	if host != nil {
		if hp, err = windows.UTF16PtrFromString(*host); err != nil {
			return nil, gaiWin(windows.WSAHOST_NOT_FOUND)
		}
	}
	if service != nil {
		if sp, err = windows.UTF16PtrFromString(*service); err != nil {
			return nil, gaiWin(windows.WSATYPE_NOT_FOUND)
		}
	}
	h := windows.AddrinfoW{Flags: int32(hints.Flags), Family: int32(hints.Family), Socktype: int32(hints.Socktype), Protocol: int32(hints.Protocol)}
	var res *windows.AddrinfoW
	if err := windows.GetAddrInfoW(hp, sp, &h, &res); err != nil {
		if no, ok := err.(syscall.Errno); ok {
			return nil, gaiWin(no)
		}
		return nil, err
	}
	defer windows.FreeAddrInfoW(res)
	var out []AddrInfo
	for ai := res; ai != nil; ai = ai.Next {
		e := AddrInfo{Flags: int(ai.Flags), Family: int(ai.Family), Socktype: int(ai.Socktype), Protocol: int(ai.Protocol)}
		if ai.Canonname != nil {
			e.Canonname = windows.UTF16PtrToString(ai.Canonname)
		}
		if ai.Addr != 0 && ai.Addrlen > 0 {
			e.Addr = decodeSockaddr(unsafe.Slice(sysPtr[byte](ai.Addr), ai.Addrlen))
		}
		out = append(out, e)
	}
	return out, nil
}

func gaiWin(code syscall.Errno) *GaiError {
	return &GaiError{Code: int(code), Msg: "getaddrinfo failed"}
}

func (winNet) GetNameInfo(sa Sockaddr, flags int) (string, string, error) {
	if err := wsaStart(); err != nil {
		return "", "", err
	}
	b, err := encodeSockaddr(sa)
	if err != nil {
		return "", "", err
	}
	host := make([]uint16, winNIMaxHost)
	serv := make([]uint16, winNIMaxServ)
	r1, _, _ := procGetNameInfoW.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), uintptr(unsafe.Pointer(&host[0])), uintptr(len(host)),
		uintptr(unsafe.Pointer(&serv[0])), uintptr(len(serv)), uintptr(flags))
	if r1 != 0 {
		return "", "", gaiWin(syscall.Errno(r1))
	}
	return windows.UTF16ToString(host), windows.UTF16ToString(serv), nil
}

// servent is struct servent on 64-bit Windows, whose s_proto comes before s_port.
type servent struct {
	name    *byte
	aliases **byte
	proto   *byte
	port    uint16
}

// protoent is struct protoent.
type protoent struct {
	name    *byte
	aliases **byte
	proto   int16
}

func cstr(s string) (*byte, error) {
	if s == "" {
		return nil, nil
	}
	return windows.BytePtrFromString(s)
}

func (winNet) GetServByName(name, proto string) (int, error) {
	if err := wsaStart(); err != nil {
		return 0, err
	}
	n, err := windows.BytePtrFromString(name)
	if err != nil {
		return 0, err
	}
	p, err := cstr(proto)
	if err != nil {
		return 0, err
	}
	r1, _, err := procGetservbyname.Call(uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(p)))
	if r1 == 0 {
		return 0, err
	}
	se := sysPtr[servent](r1)
	return int(se.port>>8 | se.port<<8), nil
}

func (winNet) GetServByPort(port int, proto string) (string, error) {
	if err := wsaStart(); err != nil {
		return "", err
	}
	p, err := cstr(proto)
	if err != nil {
		return "", err
	}
	nport := uint16(port)>>8 | uint16(port)<<8
	r1, _, err := procGetservbyport.Call(uintptr(int32(nport)), uintptr(unsafe.Pointer(p)))
	if r1 == 0 {
		return "", err
	}
	return windows.BytePtrToString(sysPtr[servent](r1).name), nil
}

func (winNet) GetProtoByName(name string) (int, error) {
	if err := wsaStart(); err != nil {
		return 0, err
	}
	n, err := windows.BytePtrFromString(name)
	if err != nil {
		return 0, err
	}
	r1, _, err := procGetprotobyname.Call(uintptr(unsafe.Pointer(n)))
	if r1 == 0 {
		return 0, err
	}
	return int(sysPtr[protoent](r1).proto), nil
}

// Sethostname: Windows' socket module has no sethostname.
func (winNet) Sethostname(name []byte) error { return syscall.Errno(windows.WSAEOPNOTSUPP) }

// mibIfRow2Size is sizeof(MIB_IF_ROW2): InterfaceLuid at 0, InterfaceIndex at 8.
const mibIfRow2Size = 1352

// Interfaces is if_nameindex as CPython makes it on Windows: GetIfTable2Ex(MibIfTableRaw), each row's
// index and the name ConvertInterfaceLuidToNameW gives its LUID.
func (winNet) Interfaces() ([]Interface, error) {
	var tbl uintptr
	if r1, _, _ := procGetIfTable2Ex.Call(0, uintptr(unsafe.Pointer(&tbl))); r1 != 0 {
		return nil, WindowsError(uint32(r1))
	}
	defer procFreeMibTable.Call(tbl)
	n := *sysPtr[uint32](tbl)
	var out []Interface
	for i := uintptr(0); i < uintptr(n); i++ {
		row := tbl + 8 + i*mibIfRow2Size
		var buf [257]uint16
		if r1, _, _ := procConvertInterfaceLuidToNameW.Call(row, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))); r1 != 0 {
			return nil, WindowsError(uint32(r1))
		}
		out = append(out, Interface{Index: int(*sysPtr[uint32](row + 8)), Name: string(utf16.Decode(buf[:clen(buf[:])]))})
	}
	return out, nil
}

func clen(b []uint16) int {
	for i, c := range b {
		if c == 0 {
			return i
		}
	}
	return len(b)
}

// WinSockets.

func (winNet) CloseSocket(h int) error { return sockFail(procClosesocket.Call(uintptr(h))) }

func (winNet) Recv(h int, p []byte, flags int) (int, error) {
	n, _, err := procRecv.Call(uintptr(h), bufPtr(p), uintptr(len(p)), uintptr(flags))
	if int32(n) == -1 {
		return 0, err
	}
	return int(int32(n)), nil
}

func (winNet) SetSocketNonblocking(h int) error {
	arg := uint32(1)
	return sockFail(procIoctlsocket.Call(uintptr(h), winFIONBIO, uintptr(unsafe.Pointer(&arg))))
}

// hostent is struct hostent.
type hostent struct {
	name     *byte
	aliases  **byte
	addrtype int16
	length   int16
	addrList **byte
}

func readHostent(p uintptr) Hostent {
	h := sysPtr[hostent](p)
	e := Hostent{Name: windows.BytePtrToString(h.name), Family: int(h.addrtype)}
	for _, a := range nulTerminated(h.aliases) {
		e.Aliases = append(e.Aliases, windows.BytePtrToString(a))
	}
	for _, a := range nulTerminated(h.addrList) {
		e.Addrs = append(e.Addrs, append([]byte(nil), unsafe.Slice(a, int(h.length))...))
	}
	return e
}

// nulTerminated is a NULL-terminated array of pointers the system gave.
func nulTerminated(p **byte) []*byte {
	var out []*byte
	for i := uintptr(0); p != nil; i++ {
		e := *sysPtr[*byte](uintptr(unsafe.Pointer(p)) + i*unsafe.Sizeof(p))
		if e == nil {
			break
		}
		out = append(out, e)
	}
	return out
}

func (winNet) GetHostByName(name string) (Hostent, error) {
	if err := wsaStart(); err != nil {
		return Hostent{}, err
	}
	n, err := windows.BytePtrFromString(name)
	if err != nil {
		return Hostent{}, err
	}
	r1, _, err := procGethostbyname.Call(uintptr(unsafe.Pointer(n)))
	if r1 == 0 {
		return Hostent{}, err
	}
	return readHostent(r1), nil
}

func (winNet) GetHostByAddr(addr []byte, family int) (Hostent, error) {
	if err := wsaStart(); err != nil {
		return Hostent{}, err
	}
	r1, _, err := procGethostbyaddr.Call(bufPtr(addr), uintptr(len(addr)), uintptr(family))
	runtime.KeepAlive(addr)
	if r1 == 0 {
		return Hostent{}, err
	}
	return readHostent(r1), nil
}

// ShareSocket is WSADuplicateSocketW: the WSAPROTOCOL_INFOW process pid makes the socket from.
func (winNet) ShareSocket(h int, pid uint32) ([]byte, error) {
	var info windows.WSAProtocolInfo
	if err := sockFail(procWSADuplicateSocketW.Call(uintptr(h), uintptr(pid), uintptr(unsafe.Pointer(&info)))); err != nil {
		return nil, err
	}
	return append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(&info)), unsafe.Sizeof(info))...), nil
}

// SocketFromShare is WSASocketW(FROM_PROTOCOL_INFO, ...) of a ShareSocket description.
func (winNet) SocketFromShare(info []byte) (int, error) {
	if err := wsaStart(); err != nil {
		return -1, err
	}
	var pi windows.WSAProtocolInfo
	if len(info) != int(unsafe.Sizeof(pi)) {
		return -1, syscall.Errno(windows.WSAEINVAL)
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(&pi)), unsafe.Sizeof(pi)), info)
	h, _, err := procWSASocketW.Call(winFromProtocolInfo, winFromProtocolInfo, winFromProtocolInfo, uintptr(unsafe.Pointer(&pi)), 0, winFlagOverlapped)
	if h == winInvalidSocket {
		return -1, err
	}
	if err := setSocketMode(h); err != nil {
		procClosesocket.Call(h)
		return -1, err
	}
	return int(h), nil
}

func (winNet) ShareInfoSize() int { return int(unsafe.Sizeof(windows.WSAProtocolInfo{})) }

func (winNet) ShareInfoKind(info []byte) (family, typ, proto int) {
	var pi windows.WSAProtocolInfo
	copy(unsafe.Slice((*byte)(unsafe.Pointer(&pi)), unsafe.Sizeof(pi)), info)
	return int(pi.AddressFamily), int(pi.SocketType), int(pi.Protocol)
}

func (winNet) SocketIoctl(h int, code uint32, in []byte) (uint32, error) {
	var n uint32
	err := sockFail(procWSAIoctl.Call(uintptr(h), uintptr(code), bufPtr(in), uintptr(len(in)), 0, 0, uintptr(unsafe.Pointer(&n)), 0, 0))
	runtime.KeepAlive(in)
	return n, err
}

// fdSet is Winsock's fd_set: a count and that many sockets.
type fdSet struct {
	n  uint32
	fd []uintptr
}

func (s *fdSet) bytes() []uintptr {
	b := make([]uintptr, 1+len(s.fd))
	b[0] = uintptr(s.n)
	copy(b[1:], s.fd)
	return b
}

// Poll is poll(2) over Winsock's select: the descriptors are sockets. POLLIN asks for readfds,
// POLLOUT for writefds, POLLPRI and POLLERR for exceptfds (out-of-band data, a failed connect),
// which comes back as whichever of the two was asked for. With no socket select fails, WSAEINVAL;
// one that is no socket fails it with WSAENOTSOCK.
func (realProc) Poll(fds []PollFd, timeout int) (int, error) {
	if err := wsaStart(); err != nil {
		return 0, err
	}
	var rs, ws, xs fdSet
	for _, f := range fds {
		if f.Events&PollIn != 0 {
			rs.fd = append(rs.fd, uintptr(f.Fd))
		}
		if f.Events&PollOut != 0 {
			ws.fd = append(ws.fd, uintptr(f.Fd))
		}
		if f.Events&(PollPri|PollErr) != 0 {
			xs.fd = append(xs.fd, uintptr(f.Fd))
		}
	}
	set := func(s *fdSet) (uintptr, []uintptr) {
		if len(s.fd) == 0 {
			return 0, nil
		}
		s.n = uint32(len(s.fd))
		b := s.bytes()
		return uintptr(unsafe.Pointer(&b[0])), b
	}
	rp, rb := set(&rs)
	wp, wb := set(&ws)
	xp, xb := set(&xs)
	var tvp uintptr
	tv := windows.Timeval{}
	if timeout >= 0 {
		tv.Sec, tv.Usec = int32(timeout/1000), int32(timeout%1000*1000)
		tvp = uintptr(unsafe.Pointer(&tv))
	}
	r1, _, err := procSelect.Call(0, rp, wp, xp, tvp)
	if int32(r1) == -1 {
		return 0, err
	}
	in := func(b []uintptr, fd int) bool {
		if b == nil {
			return false
		}
		for _, h := range b[1 : 1+b[0]] {
			if h == uintptr(fd) {
				return true
			}
		}
		return false
	}
	ready := 0
	for i := range fds {
		f := &fds[i]
		f.Revents = 0
		if f.Events&PollIn != 0 && in(rb, f.Fd) {
			f.Revents |= PollIn
		}
		if f.Events&PollOut != 0 && in(wb, f.Fd) {
			f.Revents |= PollOut
		}
		if f.Events&(PollPri|PollErr) != 0 && in(xb, f.Fd) {
			f.Revents |= f.Events & (PollPri | PollErr)
		}
		if f.Revents != 0 {
			ready++
		}
	}
	return ready, nil
}
