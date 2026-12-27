//go:build linux || darwin || windows

package runtime

import (
	"encoding/binary"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// _socket is Modules/socketmodule.c at v3.12.3 over hostos.Net (docs/56 §7.85). A socket is one of
// the program's descriptors over a non-blocking host socket; on Windows it is the host's SOCKET
// handle itself, which a program sees as its fileno there. Blocking and timed operations wait for
// readiness with the host's poll with the GIL released, as sock_call_ex does for a socket with a
// timeout, and a blocking socket waits without a deadline.

// The fields of a socket's record.
const (
	skFd     = iota // the program's descriptor, -1 once closed
	skFamily        // family, type and protocol
	skType
	skProto
	skTimeout // nanoseconds; -1 for none (blocking), 0 for non-blocking
)

// recvBufs holds the buffers a receive reads into before it copies their bytes into the arena. A
// receive may wait with the GIL let go, so two threads may each hold one at once.
var recvBufs sync.Pool

// recvBufKeep is the largest buffer recvBufs keeps.
const recvBufKeep = 1 << 20

// recvBuf is a buffer of n bytes, which putRecvBuf gives back.
func recvBuf(n int) *[]byte {
	if p, ok := recvBufs.Get().(*[]byte); ok && cap(*p) >= n {
		*p = (*p)[:n]
		return p
	}
	b := make([]byte, n)
	return &b
}

func putRecvBuf(p *[]byte) {
	if cap(*p) <= recvBufKeep {
		recvBufs.Put(p)
	}
}

// viewString is b as a string without a copy, for a callee that copies it (newBytes).
func viewString(b []byte) string { return unsafe.String(unsafe.SliceData(b), len(b)) }

func (r *Runtime) sockSelf(v Value, name string) (mem.Ref, error) {
	if st, k, ok := r.ioKind(v); ok && k == ioSocket {
		return st, nil
	}
	return 0, raise("TypeError", "descriptor '%s' for '_socket.socket' objects doesn't apply to a '%s' object", name, r.typeName(v))
}

func (r *Runtime) netHost() (hostos.Net, error) {
	if n := r.hostOS().Net; n != nil {
		return n, nil
	}
	return nil, r.osErr(syscall.ENOSYS)
}

// sockConst is the platform's _socket constant name, 0 where it has none.
func (r *Runtime) sockConst(name string) int { return int(socketConstTables[r.platform()][name]) }

// sockTypeFlags are the SOCK_* flags a socket's type may carry (SOCK_NONBLOCK, SOCK_CLOEXEC: Linux
// has them).
func (r *Runtime) sockTypeFlags() int {
	return r.sockConst("SOCK_NONBLOCK") | r.sockConst("SOCK_CLOEXEC")
}

// handleSockets is whether the platform's sockets are the host's handles rather than the program's
// descriptors: on Windows a socket's fileno is its SOCKET.
func (r *Runtime) handleSockets() bool { return r.platform() == "windows" }

// wsaENotSock is WSAENOTSOCK, what a call on Windows' closed socket (INVALID_SOCKET) fails with.
const wsaENotSock = 10038

// sockHost is the host socket behind a socket: EBADF once it is closed, WSAENOTSOCK on Windows.
func (r *Runtime) sockHost(st mem.Ref) (int, error) {
	fd := r.ioInt(st, skFd)
	if r.handleSockets() {
		if fd == -1 {
			return -1, r.osErr(hostos.WindowsError(wsaENotSock))
		}
		return fd, nil
	}
	if fd < 0 {
		return -1, r.osErr(syscall.EBADF)
	}
	h, ok := r.hostFdOf(fd)
	if !ok {
		return -1, r.osErr(syscall.EBADF)
	}
	return h, nil
}

// newRawFD registers host descriptor h, a new open file description, as a program descriptor.
func (r *Runtime) newRawFD(h int, blocking bool) int {
	one := 1
	nonblock := !blocking
	return r.newFD(&pyFD{f: r.newRawFile(h), std: -1, refs: &one, nonblock: &nonblock})
}

// adoptSocket is host socket h as a socket's fileno: a new program descriptor, or on Windows the
// handle.
func (r *Runtime) adoptSocket(h int, blocking bool) int {
	if r.handleSockets() {
		return h
	}
	return r.newRawFD(h, blocking)
}

// closeSocket closes fileno fd: the program's descriptor, or on Windows the handle (closesocket).
func (r *Runtime) closeSocket(fd int) error {
	if !r.handleSockets() {
		return r.closeFD(fd)
	}
	ws, ok := r.hostOS().Net.(hostos.WinSockets)
	if !ok {
		return syscall.ENOSYS
	}
	return ws.CloseSocket(fd)
}

// hostSocketNonblocking makes host socket h non-blocking, as warp keeps every host socket.
func (r *Runtime) hostSocketNonblocking(h int) error {
	if !r.handleSockets() {
		return r.hostSetNonblock(h)
	}
	ws, ok := r.hostOS().Net.(hostos.WinSockets)
	if !ok {
		return syscall.ENOSYS
	}
	return ws.SetSocketNonblocking(h)
}

// socketMethodsOn are the socket methods only some platforms' CPython has.
var socketMethodsOn = map[string][]string{
	"recvmsg": {"linux", "darwin"}, "recvmsg_into": {"linux", "darwin"}, "sendmsg": {"linux", "darwin"},
	"sendmsg_afalg": {"linux"}, "ioctl": {"windows"}, "share": {"windows"},
}

// socketMembers are the socket class's methods on the platform.
func (r *Runtime) socketMembers(ms []member) []member {
	out := make([]member, 0, len(ms))
	for _, m := range ms {
		if on, ok := socketMethodsOn[m.name]; ok && !slices.Contains(on, r.platform()) {
			continue
		}
		out = append(out, m)
	}
	return out
}

// winSockets is the host's Windows socket calls, the OSError for ENOSYS where it has none.
func (r *Runtime) winSockets() (hostos.WinSockets, error) {
	if ws, ok := r.hostOS().Net.(hostos.WinSockets); ok {
		return ws, nil
	}
	return nil, r.osErr(syscall.ENOSYS)
}

// sockSetBlocking is internal_setblocking: the descriptor's flag, as os.get_blocking reports it.
// The host socket itself stays non-blocking; on Windows the timeout is the socket's only blocking
// state, and a closed socket fails as ioctlsocket would.
func (r *Runtime) sockSetBlocking(st mem.Ref, block bool) error {
	if r.handleSockets() {
		_, err := r.sockHost(st)
		return err
	}
	d, ok := r.fdTable()[r.ioInt(st, skFd)]
	if !ok {
		return r.osErr(syscall.EBADF)
	}
	*d.nonblock = !block
	return nil
}

// initSockTimeout is init_sockobject's timeout: 0 for SOCK_NONBLOCK, else the default, which when
// set makes the descriptor non-blocking.
func (r *Runtime) initSockTimeout(st mem.Ref, typ int) error {
	if typ&r.sockConst("SOCK_NONBLOCK") != 0 {
		r.ioSetInt(st, skTimeout, 0)
		return nil
	}
	timeout := r.sockDefaultTimeout()
	r.ioSetInt(st, skTimeout, int(timeout))
	if timeout >= 0 {
		return r.sockSetBlocking(st, false)
	}
	return nil
}

// sockTimeoutNow is the timeout an operation honours: none on a socket whose descriptor was made
// non-blocking behind its back (os.set_blocking), as the system call would then fail at once.
func (r *Runtime) sockTimeoutNow(st mem.Ref) int64 {
	t := int64(r.ioInt(st, skTimeout))
	if t < 0 && !r.handleSockets() {
		if d, ok := r.fdTable()[r.ioInt(st, skFd)]; ok && !d.blocking() {
			return 0
		}
	}
	return t
}

// dontWait is the timeout of an operation given flags: MSG_DONTWAIT makes a blocking socket's call
// fail at once, as the system call on a blocking descriptor would, and leaves a timeout as it is.
func (r *Runtime) dontWait(timeout int64, flags int) int64 {
	if timeout < 0 && flags&r.sockConst("MSG_DONTWAIT") != 0 {
		return 0
	}
	return timeout
}

// sockPoll waits for the host socket to be readable or writable (and, for a connect, failed: on
// Windows a failed connect shows only as an exceptional condition); false when ms ran out first.
func (r *Runtime) sockPoll(h int, writing, connect bool, ms int, deadline time.Time) (bool, error) {
	ev := int16(hostos.PollIn)
	if writing {
		ev = hostos.PollOut
	}
	if connect {
		ev |= hostos.PollErr
	}
	poller, err := r.poller()
	if err != nil {
		return false, r.osErr(err)
	}
	pfd := []hostos.PollFd{{Fd: h, Events: ev}}
	n, err := r.hostWaitSliced(ms, deadline, func(w int) (int, error) { return poller.Poll(pfd, w) })
	return n > 0, err
}

// sockCall is sock_call_ex: fn on the host socket, waiting for readiness first when the socket
// has a timeout (or for a connect), and again whenever fn would block on a socket that blocks.
func (r *Runtime) sockCall(st mem.Ref, writing, connect bool, timeout int64, fn func(h int) error) error {
	err := r.sockCallRaw(st, writing, connect, timeout, fn)
	if no, ok := err.(syscall.Errno); ok {
		return r.osErr(no)
	}
	return err
}

// sockCallRaw is sockCall leaving fn's errno unconverted, as sock_call_ex hands it to connect_ex.
func (r *Runtime) sockCallRaw(st mem.Ref, writing, connect bool, timeout int64, fn func(h int) error) error {
	h, err := r.sockHost(st)
	if err != nil {
		return err
	}
	var deadline time.Time
	if timeout > 0 {
		deadline = time.Now().Add(time.Duration(timeout))
	}
	wait := timeout > 0 || connect
	for {
		if wait {
			ms := -1
			if timeout > 0 {
				left := time.Until(deadline)
				if left < 0 {
					return raise("TimeoutError", "timed out")
				}
				ms = int(min(ceilDiv(int64(left), int64(time.Millisecond)), math.MaxInt32))
			}
			ready, err := r.sockPoll(h, writing, connect, ms, deadline)
			if err != nil {
				return err
			}
			if !ready {
				return raise("TimeoutError", "timed out")
			}
		}
		var err error
		for {
			if err = fn(h); err != syscall.EINTR {
				break
			}
			if serr := r.sigDispatch(); serr != nil {
				return serr
			}
		}
		if err == nil {
			return nil
		}
		if hostos.WouldBlock(err) && timeout != 0 {
			wait = true
			continue
		}
		return err
	}
}

// inetNtop is inet_ntop(3) as glibc formats it: RFC 5952, with the IPv4-compatible and
// IPv4-mapped forms written with a dotted tail.
func inetNtop(addr []byte) string {
	if len(addr) == 4 {
		return netip.AddrFrom4([4]byte(addr)).String()
	}
	var w [8]uint16
	for i := range w {
		w[i] = binary.BigEndian.Uint16(addr[2*i:])
	}
	best, bestLen, cur, curLen := -1, 0, -1, 0
	for i := 0; i < 8; i++ {
		if w[i] == 0 {
			if cur < 0 {
				cur, curLen = i, 1
			} else {
				curLen++
			}
			if curLen > bestLen {
				best, bestLen = cur, curLen
			}
		} else {
			cur = -1
		}
	}
	if bestLen < 2 {
		best = -1
	}
	var b strings.Builder
	for i := 0; i < 8; i++ {
		if best >= 0 && i >= best && i < best+bestLen {
			if i == best {
				b.WriteByte(':')
			}
			continue
		}
		if i != 0 {
			b.WriteByte(':')
		}
		if i == 6 && best == 0 && (bestLen == 6 || bestLen == 5 && w[5] == 0xffff) {
			fmt.Fprintf(&b, "%d.%d.%d.%d", addr[12], addr[13], addr[14], addr[15])
			break
		}
		fmt.Fprintf(&b, "%x", w[i])
	}
	if best >= 0 && best+bestLen == 8 {
		b.WriteByte(':')
	}
	return b.String()
}

// makeSockaddr is makesockaddr: an address as Python gives it back, for a socket of protocol proto.
func (r *Runtime) makeSockaddr(sa hostos.Sockaddr, proto int) (Value, error) {
	switch a := sa.(type) {
	case nil:
		return None, nil
	case *hostos.SockaddrInet4:
		s, err := r.newStr(inetNtop(a.Addr[:]))
		if err != nil {
			return Value{}, err
		}
		r.hold(s)
		return r.newTuple([]Value{s, Int(int64(a.Port))})
	case *hostos.SockaddrInet6:
		s, err := r.newStr(inetNtop(a.Addr[:]))
		if err != nil {
			return Value{}, err
		}
		r.hold(s)
		return r.newTuple([]Value{s, Int(int64(a.Port)), Int(int64(a.Flowinfo)), Int(int64(a.ScopeID))})
	case *hostos.SockaddrUnix:
		if a.Name != "" && a.Name[0] == 0 {
			return r.newBytes(a.Name)
		}
		return r.newStr(r.fsDecode(a.Name))
	case *hostos.SockaddrRaw:
		if v, ok, err := r.makeFamilySockaddr(a, proto); ok || err != nil {
			return v, err
		}
		data := make([]byte, 14)
		copy(data, a.Data)
		b, err := r.newBytes(string(data))
		if err != nil {
			return Value{}, err
		}
		r.hold(b)
		return r.newTuple([]Value{Int(int64(a.Family)), b})
	}
	return None, nil
}

// setbdaddr is setbdaddr: "XX:XX:XX:XX:XX:XX" into bdaddr_t, which holds it backwards (Windows'
// 64-bit one too, little-endian).
func setbdaddr(s string, b []byte) error {
	var o [6]uint
	var tail byte
	n, _ := fmt.Sscanf(s, "%X:%X:%X:%X:%X:%X%c", &o[5], &o[4], &o[3], &o[2], &o[1], &o[0], &tail)
	if n != 6 || (o[0]|o[1]|o[2]|o[3]|o[4]|o[5]) >= 256 {
		return raise("OSError", "bad bluetooth address")
	}
	for i := range o {
		b[i] = byte(o[i])
	}
	return nil
}

func makebdaddr(b []byte) string {
	return fmt.Sprintf("%02X:%02X:%02X:%02X:%02X:%02X", b[5], b[4], b[3], b[2], b[1], b[0])
}

// idnaHost is idna_converter: a host name as bytes, a non-ASCII str through the idna codec.
func (r *Runtime) idnaHost(v Value) (string, error) {
	u := r.unwrap(v)
	var s string
	switch {
	case u.Kind == model.KBytes || u.Kind == model.KByteArray:
		s = r.bytesOf(u)
	case u.Kind == value.KindString:
		s = r.m.ReadString(mem.Ref(u.Payload))
		if !isASCII(s) {
			enc, err := r.encodeTo(s, "idna", "strict")
			if err != nil {
				return "", raise("TypeError", "encoding of hostname failed")
			}
			s = r.bytesOf(enc)
		}
	default:
		return "", raise("TypeError", "str, bytes or bytearray expected, not %s", r.typeName(v))
	}
	if strings.IndexByte(s, 0) >= 0 {
		return "", raise("TypeError", "host name must not contain null character")
	}
	return s, nil
}

// gaiErr raises socket.gaierror (or the OSError EAI_SYSTEM carries) for a resolver failure.
func (r *Runtime) gaiErr(err error) error {
	ge, ok := err.(*hostos.GaiError)
	if !ok {
		return r.osErr(err)
	}
	if ge.Errno != nil {
		return r.osErr(ge.Errno)
	}
	cls, err := r.socketClass("gaierror")
	if err != nil {
		return err
	}
	msg, err := r.newStr(ge.Msg)
	if err != nil {
		return err
	}
	r.hold(msg)
	exc, err := r.call(cls, []Value{Int(int64(ge.Code)), msg})
	if err != nil {
		return err
	}
	return r.raiseValue(exc, None, false)
}

// setipaddr is setipaddr: a host as an address of family af (AF_UNSPEC for either).
func (r *Runtime) setipaddr(name string, af int) (hostos.Sockaddr, error) {
	n, err := r.netHost()
	if err != nil {
		return nil, err
	}
	afUnspec, afInet, afInet6 := r.sockConst("AF_UNSPEC"), r.sockConst("AF_INET"), r.sockConst("AF_INET6")
	if name == "" {
		zero := "0"
		res, err := n.GetAddrInfo(nil, &zero, hostos.AddrInfo{Family: af, Socktype: r.sockConst("SOCK_DGRAM"), Flags: r.sockConst("AI_PASSIVE")})
		if err != nil {
			return nil, r.gaiErr(err)
		}
		if len(res) > 1 {
			return nil, raise("OSError", "wildcard resolved to multiple address")
		}
		return res[0].Addr, nil
	}
	if name == "255.255.255.255" || name == "<broadcast>" {
		if af != afInet && af != afUnspec {
			return nil, raise("OSError", "address family mismatched")
		}
		return &hostos.SockaddrInet4{Addr: [4]byte{255, 255, 255, 255}}, nil
	}
	if af == afUnspec || af == afInet {
		if ip, err := netip.ParseAddr(name); err == nil && ip.Is4() {
			return &hostos.SockaddrInet4{Addr: ip.As4()}, nil
		}
	}
	if (af == afUnspec || af == afInet6) && !strings.Contains(name, "%") {
		if ip, err := netip.ParseAddr(name); err == nil && ip.Is6() {
			return &hostos.SockaddrInet6{Addr: ip.As16()}, nil
		}
	}
	if af == afInet || af == afUnspec {
		if a, ok := inetAton(name); ok {
			return &hostos.SockaddrInet4{Addr: a}, nil
		}
	}
	res, err := n.GetAddrInfo(&name, nil, hostos.AddrInfo{Family: af})
	if ge, ok := err.(*hostos.GaiError); ok && ge.Code == r.sockConst("EAI_NONAME") && af == afUnspec {
		res, err = n.GetAddrInfo(&name, nil, hostos.AddrInfo{Family: afInet})
	}
	if err != nil {
		return nil, r.gaiErr(err)
	}
	switch res[0].Addr.(type) {
	case *hostos.SockaddrInet4, *hostos.SockaddrInet6:
		return res[0].Addr, nil
	}
	return nil, raise("OSError", "unknown address family")
}

// inetAton is inet_aton(3) (and inet_addr's forms): one to four numbers, decimal, octal or hex.
func inetAton(s string) ([4]byte, bool) {
	var out [4]byte
	parts := strings.Split(s, ".")
	if len(parts) > 4 {
		return out, false
	}
	vals := make([]uint64, len(parts))
	for i, p := range parts {
		base := 10
		switch {
		case p == "":
			return out, false
		case len(p) > 1 && (p[:2] == "0x" || p[:2] == "0X"):
			base, p = 16, p[2:]
			if p == "" {
				p = "0"
			}
		case len(p) > 1 && p[0] == '0':
			base, p = 8, p[1:]
		}
		var v uint64
		for _, c := range p {
			d := uint64(36)
			switch {
			case c >= '0' && c <= '9':
				d = uint64(c - '0')
			case c >= 'a' && c <= 'f':
				d = uint64(c-'a') + 10
			case c >= 'A' && c <= 'F':
				d = uint64(c-'A') + 10
			}
			if d >= uint64(base) {
				return out, false
			}
			v = v*uint64(base) + d
			if v > math.MaxUint32 {
				return out, false
			}
		}
		vals[i] = v
	}
	last := vals[len(vals)-1]
	for i := 0; i < len(vals)-1; i++ {
		if vals[i] > 255 {
			return out, false
		}
		out[i] = byte(vals[i])
	}
	if rest := 4 - (len(vals) - 1); rest < 4 && last >= 1<<(8*uint(rest)) {
		return out, false
	}
	for i := 3; i >= len(vals)-1; i-- {
		out[i] = byte(last)
		last >>= 8
	}
	return out, true
}

// getsockaddrarg is getsockaddrarg: an address argument of the socket's family.
func (r *Runtime) getsockaddrarg(st mem.Ref, v Value, caller string) (hostos.Sockaddr, error) {
	family := r.ioInt(st, skFamily)
	afUnix, hasUnix := socketConstTables[r.platform()]["AF_UNIX"]
	switch {
	case hasUnix && family == int(afUnix):
		var path string
		u := r.unwrap(v)
		if u.Kind == value.KindString {
			p, err := r.fsEncode(r.m.ReadString(mem.Ref(u.Payload)))
			if err != nil {
				return nil, err
			}
			path = p
		} else {
			b, err := r.bytesArg(v)
			if err != nil {
				return nil, err
			}
			path = b
		}
		if sunAbstract && (path == "" || path[0] == 0) {
			if len(path) > sunPathLen {
				return nil, raise("OSError", "AF_UNIX path too long")
			}
		} else if len(path) >= sunPathLen {
			return nil, raise("OSError", "AF_UNIX path too long")
		}
		return &hostos.SockaddrUnix{Name: path}, nil
	case family == r.sockConst("AF_INET") || family == r.sockConst("AF_INET6"):
		return r.inetSockaddrArg(v, family, caller)
	}
	return r.familySockaddrArg(st, family, v, caller)
}

// inetSockaddrArg is getsockaddrarg for AF_INET and AF_INET6.
func (r *Runtime) inetSockaddrArg(v Value, family int, caller string) (hostos.Sockaddr, error) {
	inet4 := family == r.sockConst("AF_INET")
	name := "AF_INET6"
	if inet4 {
		name = "AF_INET"
	}
	if r.unwrap(v).Kind != model.KTuple {
		return nil, raise("TypeError", "%s(): %s address must be tuple, not %s", caller, name, r.typeName(v))
	}
	items := r.tupleItems(r.unwrap(v))
	if inet4 && len(items) != 2 {
		return nil, raise("TypeError", "AF_INET address must be a pair (host, port)")
	}
	if !inet4 && (len(items) < 2 || len(items) > 4) {
		return nil, raise("TypeError", "AF_INET6 address must be a tuple (host, port[, flowinfo[, scopeid]])")
	}
	host, err := r.idnaHost(items[0])
	if err != nil {
		return nil, err
	}
	port, err := r.clinicInt(items[1])
	if err != nil {
		if r.errIs(err, "OverflowError") {
			return nil, raise("OverflowError", "%s(): port must be 0-65535.", caller)
		}
		return nil, err
	}
	var flowinfo, scope uint64
	if len(items) > 2 {
		if flowinfo, err = r.longMask(items[2]); err != nil {
			return nil, err
		}
		flowinfo &= math.MaxUint32
	}
	if len(items) > 3 {
		if scope, err = r.longMask(items[3]); err != nil {
			return nil, err
		}
		scope &= math.MaxUint32
	}
	sa, err := r.setipaddr(host, family)
	if err != nil {
		return nil, err
	}
	if port < 0 || port > 0xffff {
		return nil, raise("OverflowError", "%s(): port must be 0-65535.", caller)
	}
	if inet4 {
		a := *sa.(*hostos.SockaddrInet4)
		a.Port = port
		return &a, nil
	}
	if flowinfo > 0xfffff {
		return nil, raise("OverflowError", "%s(): flowinfo must be 0-1048575.", caller)
	}
	a := *sa.(*hostos.SockaddrInet6)
	a.Port, a.Flowinfo, a.ScopeID = port, uint32(flowinfo), uint32(scope)
	return &a, nil
}

func lazyInit88() {
	cls := "_socket.socket"
	ioNewDef(cls, func(r *Runtime, args []Value) (Value, error) {
		return r.ioNew(args[0], ioSocket, rawInt(-1), rawInt(int64(r.sockConst("AF_INET"))), rawInt(int64(r.sockConst("SOCK_STREAM"))), rawInt(0), rawInt(-1))
	})
	initParser := &clinicParser{"socket", 0, []string{"family", "type", "proto", "fileno"}}
	ioKw(cls, "__init__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		st, err := r.sockSelf(args[0], "__init__")
		if err != nil {
			return Value{}, err
		}
		a, err := initParser.unpack(args[1:], kwn, kwv, 0, 4)
		if err != nil {
			return Value{}, err
		}
		family, typ, proto := -1, -1, -1
		for i, p := range []*int{&family, &typ, &proto} {
			if a[i].Kind != 0 {
				if *p, err = r.clinicInt(a[i]); err != nil {
					return Value{}, err
				}
			}
		}
		n, err := r.netHost()
		if err != nil {
			return Value{}, err
		}
		fileno := a[3]
		fd := -1
		switch {
		case fileno.Kind == 0 || fileno.Kind == model.KNone:
			if err := r.audit("socket.__new__", []Value{args[0], Int(int64(family)), Int(int64(typ)), Int(int64(proto))}); err != nil {
				return Value{}, err
			}
			if family == -1 {
				family = r.sockConst("AF_INET")
			}
			if typ == -1 {
				typ = r.sockConst("SOCK_STREAM")
			}
			if proto == -1 {
				proto = 0
			}
			h, err := n.Socket(family, typ&^r.sockTypeFlags(), proto)
			if err != nil {
				return Value{}, r.osErr(err)
			}
			fd = r.adoptSocket(h, typ&r.sockConst("SOCK_NONBLOCK") == 0)
		case r.handleSockets() && fileno.Kind == model.KBytes:
			// A socket another process shared (socket.share): its WSAPROTOCOL_INFOW.
			ws, err := r.winSockets()
			if err != nil {
				return Value{}, err
			}
			info := r.bytesOf(fileno)
			if len(info) != ws.ShareInfoSize() {
				return Value{}, raise("ValueError", "socket descriptor string has wrong size, should be %d bytes.", ws.ShareInfoSize())
			}
			family, typ, proto = ws.ShareInfoKind([]byte(info))
			if err := r.audit("socket.__new__", []Value{args[0], Int(int64(family)), Int(int64(typ)), Int(int64(proto))}); err != nil {
				return Value{}, err
			}
			if fd, err = ws.SocketFromShare([]byte(info)); err != nil {
				return Value{}, r.osErr(err)
			}
		default:
			// PyLong_AsSocket_t: PyLong_AsLong, __index__ taken.
			iv, err := r.toIndex(fileno)
			if err != nil {
				return Value{}, err
			}
			n64, ok := r.int64Of(iv)
			if !ok {
				return Value{}, raise("OverflowError", "Python int too large to convert to C long")
			}
			// Windows' SOCKET is unsigned: only INVALID_SOCKET (-1) is refused here.
			if n64 < 0 && (!r.handleSockets() || n64 == -1) {
				return Value{}, raise("ValueError", "negative file descriptor")
			}
			fd = int(n64)
			h := fd
			if !r.handleSockets() {
				if h, ok = r.hostFdOf(fd); !ok {
					return Value{}, r.osErr(syscall.EBADF)
				}
			}
			if sa, err := n.Getsockname(h); err == nil {
				if family == -1 {
					family = r.sockaddrFamily(sa)
				}
			} else if family == -1 || r.notSocket(err) {
				return Value{}, r.osErr(err)
			}
			if typ == -1 {
				b, err := n.Getsockopt(h, r.sockConst("SOL_SOCKET"), r.sockConst("SO_TYPE"), 4)
				if err != nil {
					return Value{}, r.osErr(err)
				}
				typ = int(int32(binary.NativeEndian.Uint32(pad4(b))))
			}
			if proto == -1 {
				proto = 0
				if so, ok := socketConstTables[r.platform()]["SO_PROTOCOL"]; ok {
					b, err := n.Getsockopt(h, r.sockConst("SOL_SOCKET"), int(so), 4)
					if err != nil {
						return Value{}, r.osErr(err)
					}
					proto = int(int32(binary.NativeEndian.Uint32(pad4(b))))
				}
			}
			// A socket that came from elsewhere (received, inherited) is made non-blocking on the host
			// like the sockets made here; its program-visible flag stays as it was.
			if err := r.hostSocketNonblocking(h); err != nil {
				return Value{}, r.osErr(err)
			}
		}
		r.ioSetInt(st, skFd, fd)
		r.ioSetInt(st, skFamily, family)
		r.ioSetInt(st, skType, typ&^r.sockTypeFlags())
		r.ioSetInt(st, skProto, proto)
		return None, r.initSockTimeout(st, typ)
	})
	meth := func(name string, fn func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error)) {
		ioDef(cls, name, func(r *Runtime, args []Value) (Value, error) {
			if len(args) == 0 {
				return Value{}, raise("TypeError", "unbound method socket.%s() needs an argument", name)
			}
			st, err := r.sockSelf(args[0], name)
			if err != nil {
				return Value{}, err
			}
			return fn(r, args[0], st, args[1:])
		})
	}
	noArgs := func(name string, fn func(r *Runtime, self Value, st mem.Ref) (Value, error)) {
		meth(name, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
			if len(args) != 0 {
				return Value{}, raise("TypeError", "socket.%s() takes no arguments (%d given)", name, len(args))
			}
			return fn(r, self, st)
		})
	}
	oneArg := func(name string, fn func(r *Runtime, self Value, st mem.Ref, v Value) (Value, error)) {
		meth(name, func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
			if len(args) != 1 {
				return Value{}, raise("TypeError", "socket.%s() takes exactly one argument (%d given)", name, len(args))
			}
			return fn(r, self, st, args[0])
		})
	}
	noArgs("_accept", func(r *Runtime, self Value, st mem.Ref) (Value, error) {
		n, err := r.netHost()
		if err != nil {
			return Value{}, err
		}
		var nfd int
		var sa hostos.Sockaddr
		if err := r.sockCall(st, false, false, r.sockTimeoutNow(st), func(h int) error {
			var err error
			nfd, sa, err = n.Accept(h, acceptsAddr(r.ioInt(st, skFamily)))
			return err
		}); err != nil {
			return Value{}, err
		}
		fd := r.adoptSocket(nfd, true)
		addr, err := r.makeSockaddr(sa, r.ioInt(st, skProto))
		if err != nil {
			return Value{}, err
		}
		r.hold(addr)
		return r.newTuple([]Value{Int(int64(fd)), addr})
	})
	oneArg("bind", func(r *Runtime, self Value, st mem.Ref, v Value) (Value, error) {
		sa, err := r.getsockaddrarg(st, v, "bind")
		if err != nil {
			return Value{}, err
		}
		if err := r.audit("socket.bind", []Value{self, v}); err != nil {
			return Value{}, err
		}
		h, err := r.sockHost(st)
		if err != nil {
			return Value{}, err
		}
		n, err := r.netHost()
		if err != nil {
			return Value{}, err
		}
		if err := n.Bind(h, sa); err != nil {
			return Value{}, r.osErr(err)
		}
		return None, nil
	})
	noArgs("close", func(r *Runtime, self Value, st mem.Ref) (Value, error) {
		if fd := r.ioInt(st, skFd); fd >= 0 {
			r.ioSetInt(st, skFd, -1)
			if err := r.closeSocket(fd); err != nil && !r.connReset(err) {
				return Value{}, r.osErr(err)
			}
		}
		return None, nil
	})
	noArgs("detach", func(r *Runtime, self Value, st mem.Ref) (Value, error) {
		fd := r.ioInt(st, skFd)
		r.ioSetInt(st, skFd, -1)
		return Int(int64(fd)), nil
	})
	connect := func(r *Runtime, self Value, st mem.Ref, v Value, caller string, raiseErr bool) (Value, error) {
		sa, err := r.getsockaddrarg(st, v, caller)
		if err != nil {
			return Value{}, err
		}
		if err := r.audit("socket.connect", []Value{self, v}); err != nil {
			return Value{}, err
		}
		h, err := r.sockHost(st)
		if err != nil {
			return Value{}, err
		}
		n, err := r.netHost()
		if err != nil {
			return Value{}, err
		}
		cerr := n.Connect(h, sa)
		for cerr == syscall.EINTR {
			if err := r.sigDispatch(); err != nil {
				return Value{}, err
			}
			cerr = syscall.EINPROGRESS
		}
		timeout := r.sockTimeoutNow(st)
		switch {
		case cerr == nil:
			return Int(0), nil
		case connectPending(cerr) && timeout != 0:
		case raiseErr:
			return Value{}, r.osErr(cerr)
		default:
			return Int(r.sockErrno(cerr)), nil
		}
		werr := r.sockCallRaw(st, true, true, timeout, func(h int) error {
			b, err := n.Getsockopt(h, r.sockConst("SOL_SOCKET"), r.sockConst("SO_ERROR"), 4)
			if err != nil {
				return err
			}
			if e := syscall.Errno(binary.NativeEndian.Uint32(pad4(b))); e != 0 && e != syscall.EISCONN {
				return e
			}
			return nil
		})
		no, isErrno := werr.(syscall.Errno)
		switch {
		case werr == nil:
			return Int(0), nil
		case isErrno && raiseErr:
			return Value{}, r.osErr(no)
		case isErrno:
			return Int(r.sockErrno(no)), nil
		case !raiseErr && r.errIs(werr, "TimeoutError"):
			if r.handleSockets() {
				return Int(wsaEWouldBlock), nil
			}
			return Int(int64(syscall.EWOULDBLOCK)), nil
		}
		return Value{}, werr
	}
	oneArg("connect", func(r *Runtime, self Value, st mem.Ref, v Value) (Value, error) {
		if _, err := connect(r, self, st, v, "connect", true); err != nil {
			return Value{}, err
		}
		return None, nil
	})
	oneArg("connect_ex", func(r *Runtime, self Value, st mem.Ref, v Value) (Value, error) {
		return connect(r, self, st, v, "connect_ex", false)
	})
	noArgs("fileno", func(r *Runtime, self Value, st mem.Ref) (Value, error) { return Int(int64(r.ioInt(st, skFd))), nil })
	name := func(peer bool) func(r *Runtime, self Value, st mem.Ref) (Value, error) {
		return func(r *Runtime, self Value, st mem.Ref) (Value, error) {
			h, err := r.sockHost(st)
			if err != nil {
				return Value{}, err
			}
			n, err := r.netHost()
			if err != nil {
				return Value{}, err
			}
			var sa hostos.Sockaddr
			if peer {
				sa, err = n.Getpeername(h)
			} else {
				sa, err = n.Getsockname(h)
			}
			if err != nil {
				return Value{}, r.osErr(err)
			}
			return r.makeSockaddr(sa, r.ioInt(st, skProto))
		}
	}
	noArgs("getsockname", name(false))
	noArgs("getpeername", name(true))
	meth("getsockopt", func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		if len(args) < 2 || len(args) > 3 {
			return Value{}, raise("TypeError", "getsockopt expected %s %d argument%s, got %d",
				map[bool]string{true: "at least", false: "at most"}[len(args) < 2], map[bool]int{true: 2, false: 3}[len(args) < 2],
				"s", len(args))
		}
		level, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		opt, err := r.clinicInt(args[1])
		if err != nil {
			return Value{}, err
		}
		buflen := 0
		if len(args) == 3 {
			if buflen, err = r.clinicInt(args[2]); err != nil {
				return Value{}, err
			}
		}
		h, err := r.sockHost(st)
		if err != nil {
			return Value{}, err
		}
		n, err := r.netHost()
		if err != nil {
			return Value{}, err
		}
		if buflen == 0 {
			b, err := n.Getsockopt(h, level, opt, 4)
			if err != nil {
				return Value{}, r.osErr(err)
			}
			return Int(int64(int32(binary.NativeEndian.Uint32(pad4(b))))), nil
		}
		if buflen < 0 || buflen > 1024 {
			return Value{}, raise("OSError", "getsockopt buflen out of range")
		}
		b, err := n.Getsockopt(h, level, opt, buflen)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return r.newBytes(string(b))
	})
	// ioctl is sock_ioctl: Windows' WSAIoctl of the commands socketmodule.c knows, with no output
	// buffer; the count of bytes it returned.
	meth("ioctl", func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		var cmd uint64
		var argO Value
		if err := r.parseTuple(args, "kO:ioctl", &cmd, &argO); err != nil {
			return Value{}, err
		}
		var in []byte
		switch int(cmd) {
		case r.sockConst("SIO_RCVALL"), r.sockConst("SIO_LOOPBACK_FAST_PATH"):
			option := uint64(1) // RCVALL_ON
			if err := r.parseTuple(args, "kI:ioctl", &cmd, &option); err != nil {
				return Value{}, err
			}
			in = binary.LittleEndian.AppendUint32(nil, uint32(option))
		case r.sockConst("SIO_KEEPALIVE_VALS"):
			// struct tcp_keepalive: onoff, keepalivetime, keepaliveinterval.
			var ka [3]uint64
			if err := r.parseTuple(args, "k(kkk):ioctl", &cmd, &ka[0], &ka[1], &ka[2]); err != nil {
				return Value{}, err
			}
			for _, x := range ka {
				in = binary.LittleEndian.AppendUint32(in, uint32(x))
			}
		default:
			return Value{}, raise("ValueError", "invalid ioctl command %d", cmd)
		}
		h, err := r.sockHost(st)
		if err != nil {
			return Value{}, err
		}
		ws, err := r.winSockets()
		if err != nil {
			return Value{}, err
		}
		got, err := ws.SocketIoctl(h, uint32(cmd), in)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return Int(int64(got)), nil
	})
	// share is sock_share: the socket's WSAPROTOCOL_INFOW for process pid, which socket(fileno=)
	// there makes a socket from.
	meth("share", func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		var pid uint64
		if err := r.parseTuple(args, "I", &pid); err != nil {
			return Value{}, err
		}
		h, err := r.sockHost(st)
		if err != nil {
			return Value{}, err
		}
		ws, err := r.winSockets()
		if err != nil {
			return Value{}, err
		}
		info, err := ws.ShareSocket(h, uint32(pid))
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return r.newBytes(string(info))
	})
	meth("setsockopt", func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		if len(args) < 3 || len(args) > 4 {
			return Value{}, raise("TypeError", "setsockopt expected %s %d argument%s, got %d",
				map[bool]string{true: "at least", false: "at most"}[len(args) < 3], map[bool]int{true: 3, false: 4}[len(args) < 3],
				"s", len(args))
		}
		level, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		opt, err := r.clinicInt(args[1])
		if err != nil {
			return Value{}, err
		}
		h, err := r.sockHost(st)
		if err != nil {
			return Value{}, err
		}
		n, err := r.netHost()
		if err != nil {
			return Value{}, err
		}
		var val []byte
		nullLen := 0
		switch {
		case len(args) == 3 && isIntLike(r.unwrap(args[2])):
			flag, err := r.clinicInt(args[2])
			if err != nil {
				return Value{}, err
			}
			val = binary.NativeEndian.AppendUint32(nil, uint32(int32(flag)))
		case len(args) == 4:
			if args[2].Kind != model.KNone {
				return Value{}, raise("TypeError", "setsockopt() argument 3 must be NoneType, not %s", r.typeName(args[2]))
			}
			m, err := r.longMask(args[3])
			if err != nil {
				return Value{}, err
			}
			nullLen = int(uint32(m))
		default:
			b, err := r.bytesArg(args[2])
			if err != nil {
				return Value{}, err
			}
			val = []byte(b)
			if val == nil {
				val = []byte{}
			}
		}
		if err := n.Setsockopt(h, level, opt, val, nullLen); err != nil {
			return Value{}, r.osErr(err)
		}
		return None, nil
	})
	meth("listen", func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		if len(args) > 1 {
			return Value{}, raise("TypeError", "listen expected at most 1 argument, got %d", len(args))
		}
		backlog := min(r.sockConst("SOMAXCONN"), 128)
		if len(args) == 1 {
			var err error
			if backlog, err = r.clinicInt(args[0]); err != nil {
				return Value{}, err
			}
		}
		backlog = max(backlog, 0)
		h, err := r.sockHost(st)
		if err != nil {
			return Value{}, err
		}
		n, err := r.netHost()
		if err != nil {
			return Value{}, err
		}
		if err := n.Listen(h, backlog); err != nil {
			return Value{}, r.osErr(err)
		}
		return None, nil
	})
	recvArgs := func(r *Runtime, name string, args []Value) (int, int, error) {
		if len(args) < 1 || len(args) > 2 {
			return 0, 0, checkPositional(name, len(args), 1, 2)
		}
		size, err := r.clinicSsize(args[0])
		if err != nil {
			return 0, 0, err
		}
		flags := 0
		if len(args) == 2 {
			if flags, err = r.clinicInt(args[1]); err != nil {
				return 0, 0, err
			}
		}
		if size < 0 {
			return 0, 0, raise("ValueError", "negative buffersize in %s", name)
		}
		if size > r.opts.MemCap {
			return 0, 0, raise("MemoryError", "")
		}
		return size, flags, nil
	}
	// recvfrom receives into p, with the sender's address where addr is set: recv(2) without one on
	// Windows, where recvfrom fails differently on a socket not connected.
	recvfrom := func(r *Runtime, st mem.Ref, p []byte, flags int, addr bool) (int, hostos.Sockaddr, error) {
		n, err := r.netHost()
		if err != nil {
			return 0, nil, err
		}
		ws, _ := n.(hostos.WinSockets)
		var got int
		var from hostos.Sockaddr
		err = r.sockCall(st, false, false, r.dontWait(r.sockTimeoutNow(st), flags), func(h int) error {
			var err error
			if !addr && r.handleSockets() && ws != nil {
				got, err = ws.Recv(h, p, flags)
				return err
			}
			got, from, err = n.Recvfrom(h, p, flags)
			return err
		})
		return got, from, err
	}
	meth("recv", func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		size, flags, err := recvArgs(r, "recv", args)
		if err != nil {
			return Value{}, err
		}
		buf := recvBuf(size)
		defer putRecvBuf(buf)
		got, _, err := recvfrom(r, st, *buf, flags, false)
		if err != nil {
			return Value{}, err
		}
		return r.newBytes(viewString((*buf)[:got]))
	})
	meth("recvfrom", func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		size, flags, err := recvArgs(r, "recvfrom", args)
		if err != nil {
			return Value{}, err
		}
		buf := recvBuf(size)
		defer putRecvBuf(buf)
		got, from, err := recvfrom(r, st, *buf, flags, true)
		if err != nil {
			return Value{}, err
		}
		b, err := r.newBytes(viewString((*buf)[:got]))
		if err != nil {
			return Value{}, err
		}
		r.hold(b)
		addr, err := r.makeSockaddr(from, r.ioInt(st, skProto))
		if err != nil {
			return Value{}, err
		}
		r.hold(addr)
		return r.newTuple([]Value{b, addr})
	})
	intoParser := map[string]*clinicParser{
		"recv_into":     {"recv_into", 0, []string{"buffer", "nbytes", "flags"}},
		"recvfrom_into": {"recvfrom_into", 0, []string{"buffer", "nbytes", "flags"}},
	}
	for _, nm := range []string{"recv_into", "recvfrom_into"} {
		ioKw(cls, nm, func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			if len(args) == 0 {
				return Value{}, raise("TypeError", "unbound method socket.%s() needs an argument", nm)
			}
			st, err := r.sockSelf(args[0], nm)
			if err != nil {
				return Value{}, err
			}
			a, err := intoParser[nm].unpack(args[1:], kwn, kwv, 1, 3)
			if err != nil {
				return Value{}, err
			}
			buflen, err := r.structWritable(a[0])
			if err != nil {
				return Value{}, raise("TypeError", "%s() argument 'buffer' must be read-write bytes-like object, not %s", nm, r.typeName(a[0]))
			}
			nbytes, flags := 0, 0
			if a[1].Kind != 0 {
				if nbytes, err = r.clinicSsize(a[1]); err != nil {
					return Value{}, err
				}
			}
			if a[2].Kind != 0 {
				if flags, err = r.clinicInt(a[2]); err != nil {
					return Value{}, err
				}
			}
			if nbytes < 0 {
				return Value{}, raise("ValueError", "negative buffersize in %s", nm)
			}
			if nbytes == 0 {
				nbytes = buflen
			} else if buflen < nbytes {
				if nm == "recv_into" {
					return Value{}, raise("ValueError", "buffer too small for requested bytes")
				}
				return Value{}, raise("ValueError", "nbytes is greater than the length of the buffer")
			}
			buf := recvBuf(nbytes)
			defer putRecvBuf(buf)
			got, from, err := recvfrom(r, st, *buf, flags, nm == "recvfrom_into")
			if err != nil {
				return Value{}, err
			}
			if got > 0 {
				if err := r.structWriteAt(a[0], 0, (*buf)[:got]); err != nil {
					return Value{}, err
				}
			}
			if nm == "recv_into" {
				return Int(int64(got)), nil
			}
			addr, err := r.makeSockaddr(from, r.ioInt(st, skProto))
			if err != nil {
				return Value{}, err
			}
			r.hold(addr)
			return r.newTuple([]Value{Int(int64(got)), addr})
		})
	}
	sendto := func(r *Runtime, st mem.Ref, p []byte, flags int, to hostos.Sockaddr, timeout int64) (int, error) {
		n, err := r.netHost()
		if err != nil {
			return 0, err
		}
		var sent int
		err = r.sockCall(st, true, false, r.dontWait(timeout, flags), func(h int) error {
			var err error
			sent, err = n.Sendto(h, p, flags, to)
			return err
		})
		return sent, err
	}
	sendArgs := func(r *Runtime, name string, args []Value) ([]byte, int, error) {
		if len(args) < 1 || len(args) > 2 {
			return nil, 0, checkPositional(name, len(args), 1, 2)
		}
		b, err := r.bytesArg(args[0])
		if err != nil {
			return nil, 0, err
		}
		flags := 0
		if len(args) == 2 {
			if flags, err = r.clinicInt(args[1]); err != nil {
				return nil, 0, err
			}
		}
		return []byte(b), flags, nil
	}
	meth("send", func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		p, flags, err := sendArgs(r, "send", args)
		if err != nil {
			return Value{}, err
		}
		n, err := sendto(r, st, p, flags, nil, r.sockTimeoutNow(st))
		return Int(int64(n)), err
	})
	meth("sendall", func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		p, flags, err := sendArgs(r, "sendall", args)
		if err != nil {
			return Value{}, err
		}
		timeout := r.sockTimeoutNow(st)
		var deadline time.Time
		if timeout > 0 {
			deadline = time.Now().Add(time.Duration(timeout))
		}
		for {
			t := timeout
			if timeout > 0 {
				if t = int64(time.Until(deadline)); t <= 0 {
					return Value{}, raise("TimeoutError", "timed out")
				}
			}
			n, err := sendto(r, st, p, flags, nil, t)
			if err != nil {
				return Value{}, err
			}
			p = p[n:]
			if err := r.sigDispatch(); err != nil {
				return Value{}, err
			}
			if len(p) == 0 {
				return None, nil
			}
		}
	})
	meth("sendto", func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		if len(args) != 2 && len(args) != 3 {
			return Value{}, raise("TypeError", "sendto() takes 2 or 3 arguments (%d given)", len(args))
		}
		b, err := r.bytesArg(args[0])
		if err != nil {
			return Value{}, err
		}
		flags, addro := 0, args[len(args)-1]
		if len(args) == 3 {
			if flags, err = r.clinicInt(args[1]); err != nil {
				return Value{}, err
			}
		}
		sa, err := r.getsockaddrarg(st, addro, "sendto")
		if err != nil {
			return Value{}, err
		}
		if err := r.audit("socket.sendto", []Value{self, addro}); err != nil {
			return Value{}, err
		}
		n, err := sendto(r, st, []byte(b), flags, sa, r.sockTimeoutNow(st))
		return Int(int64(n)), err
	})
	oneArg("setblocking", func(r *Runtime, self Value, st mem.Ref, v Value) (Value, error) {
		block, err := r.truth(v)
		if err != nil {
			return Value{}, err
		}
		if block {
			r.ioSetInt(st, skTimeout, -1)
		} else {
			r.ioSetInt(st, skTimeout, 0)
		}
		return None, r.sockSetBlocking(st, block)
	})
	noArgs("getblocking", func(r *Runtime, self Value, st mem.Ref) (Value, error) {
		return Bool(r.ioInt(st, skTimeout) != 0), nil
	})
	oneArg("settimeout", func(r *Runtime, self Value, st mem.Ref, v Value) (Value, error) {
		t, err := r.socketParseTimeout(v)
		if err != nil {
			return Value{}, err
		}
		r.ioSetInt(st, skTimeout, int(t))
		return None, r.sockSetBlocking(st, t < 0)
	})
	gettimeout := func(r *Runtime, st mem.Ref) Value {
		if t := r.ioInt(st, skTimeout); t >= 0 {
			return Float(float64(t) / 1e9)
		}
		return None
	}
	noArgs("gettimeout", func(r *Runtime, self Value, st mem.Ref) (Value, error) { return gettimeout(r, st), nil })
	oneArg("shutdown", func(r *Runtime, self Value, st mem.Ref, v Value) (Value, error) {
		how, err := r.clinicInt(v)
		if err != nil {
			return Value{}, err
		}
		h, err := r.sockHost(st)
		if err != nil {
			return Value{}, err
		}
		n, err := r.netHost()
		if err != nil {
			return Value{}, err
		}
		if err := n.Shutdown(h, how); err != nil {
			return Value{}, r.osErr(err)
		}
		return None, nil
	})
	meth("recvmsg", func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		if len(args) < 1 || len(args) > 3 {
			return Value{}, checkPositional("recvmsg", len(args), 1, 3)
		}
		size, err := r.clinicSsize(args[0])
		if err != nil {
			return Value{}, err
		}
		anc, flags := 0, 0
		if len(args) > 1 {
			if anc, err = r.clinicSsize(args[1]); err != nil {
				return Value{}, err
			}
		}
		if len(args) > 2 {
			if flags, err = r.clinicInt(args[2]); err != nil {
				return Value{}, err
			}
		}
		if size < 0 {
			return Value{}, raise("ValueError", "negative buffer size in recvmsg()")
		}
		if size > r.opts.MemCap {
			return Value{}, raise("MemoryError", "")
		}
		buf := make([]byte, size)
		got, rest, err := r.recvmsg(st, buf, anc, flags)
		if err != nil {
			return Value{}, err
		}
		b, err := r.newBytes(string(buf[:got]))
		if err != nil {
			return Value{}, err
		}
		r.hold(b)
		return r.newTuple(append([]Value{b}, rest...))
	})
	meth("recvmsg_into", func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		if len(args) < 1 || len(args) > 3 {
			return Value{}, checkPositional("recvmsg_into", len(args), 1, 3)
		}
		bufs, err := r.items(args[0])
		if err != nil {
			if r.errIs(err, "TypeError") {
				return Value{}, raise("TypeError", "recvmsg_into() argument 1 must be an iterable")
			}
			return Value{}, err
		}
		r.hold(bufs...)
		total := 0
		lens := make([]int, len(bufs))
		for i, b := range bufs {
			n, err := r.structWritable(b)
			if err != nil {
				return Value{}, raise("TypeError", "recvmsg_into() argument 1 must be an iterable of single-segment read-write buffers")
			}
			lens[i] = n
			total += n
		}
		anc, flags := 0, 0
		if len(args) > 1 {
			if anc, err = r.clinicSsize(args[1]); err != nil {
				return Value{}, err
			}
		}
		if len(args) > 2 {
			if flags, err = r.clinicInt(args[2]); err != nil {
				return Value{}, err
			}
		}
		buf := make([]byte, total)
		got, rest, err := r.recvmsg(st, buf, anc, flags)
		if err != nil {
			return Value{}, err
		}
		off := 0
		for i, b := range bufs {
			n := min(lens[i], got-off)
			if n <= 0 {
				break
			}
			if err := r.structWriteAt(b, 0, buf[off:off+n]); err != nil {
				return Value{}, err
			}
			off += n
		}
		return r.newTuple(append([]Value{Int(int64(got))}, rest...))
	})
	meth("sendmsg", func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		if len(args) < 1 || len(args) > 4 {
			return Value{}, checkPositional("sendmsg", len(args), 1, 4)
		}
		return r.sendmsg(self, st, args)
	})
	sendmsgAfalgDef(cls)
	meth("__repr__", func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		return r.newStr(fmt.Sprintf("<socket object, fd=%d, family=%d, type=%d, proto=%d>", r.ioInt(st, skFd),
			r.ioInt(st, skFamily), r.ioInt(st, skType), r.ioInt(st, skProto)))
	})
	meth("__del__", func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		fd := r.ioInt(st, skFd)
		if fd < 0 {
			return None, nil
		}
		s, err := r.toRepr(self)
		if err == nil {
			err = r.warnSource("ResourceWarning", "unclosed "+s, self)
		}
		if err != nil {
			r.unraisable(self, err)
		}
		r.ioSetInt(st, skFd, -1)
		r.closeSocket(fd)
		return None, nil
	})
	for i, f := range []string{"family", "type", "proto"} {
		ioMember(cls, f, func(r *Runtime, self Value) (Value, error) {
			st, err := r.sockSelf(self, f)
			if err != nil {
				return Value{}, err
			}
			return Int(int64(r.ioInt(st, skFamily+i))), nil
		})
	}
	ioProp(cls, "timeout", func(r *Runtime, self Value) (Value, error) {
		st, err := r.sockSelf(self, "timeout")
		if err != nil {
			return Value{}, err
		}
		return gettimeout(r, st), nil
	})
}

func pad4(b []byte) []byte {
	if len(b) >= 4 {
		return b
	}
	out := make([]byte, 4)
	copy(out, b)
	return out
}

func (r *Runtime) sockaddrFamily(sa hostos.Sockaddr) int {
	switch a := sa.(type) {
	case *hostos.SockaddrInet4:
		return r.sockConst("AF_INET")
	case *hostos.SockaddrInet6:
		return r.sockConst("AF_INET6")
	case *hostos.SockaddrUnix:
		return r.sockConst("AF_UNIX")
	case *hostos.SockaddrRaw:
		return a.Family
	}
	return r.sockConst("AF_UNSPEC")
}

// connectPending is whether a non-blocking connect is under way: EINPROGRESS, or on Windows
// WSAEWOULDBLOCK (socketmodule.c's SOCK_INPROGRESS_ERR there).
func connectPending(err error) bool {
	if code, ok := hostos.WinError(err); ok {
		return code == wsaEWouldBlock
	}
	return err == syscall.EINPROGRESS
}

// wsaEWouldBlock is WSAEWOULDBLOCK, Windows' SOCK_TIMEOUT_ERR.
const wsaEWouldBlock = 10035

// sockErrno is the number connect_ex gives for a failure: the errno, or on Windows the system's
// code (WSAGetLastError).
func (r *Runtime) sockErrno(err error) int64 {
	if code, ok := hostos.WinError(err); ok && r.platform() == "windows" {
		return int64(int32(code))
	}
	return int64(hostos.Errno(err))
}

// connReset is whether a close failed with ECONNRESET (WSAECONNRESET on Windows), which socket.close
// ignores.
func (r *Runtime) connReset(err error) bool {
	if code, ok := hostos.WinError(err); ok {
		return code == wsaEConnReset
	}
	return hostos.Errno(err) == syscall.ECONNRESET
}

// wsaEConnReset is WSAECONNRESET.
const wsaEConnReset = 10054

// notSocket is whether a host error says a descriptor is no socket: EBADF or ENOTSOCK, or on
// Windows WSAENOTSOCK, which is both there.
func (r *Runtime) notSocket(err error) bool {
	if r.handleSockets() {
		code, ok := hostos.WinError(err)
		return ok && code == wsaENotSock
	}
	no := hostos.Errno(err)
	return no == syscall.EBADF || no == syscall.ENOTSOCK
}

// socketParseTimeout is socket_parse_timeout: nanoseconds, -1 for None.
func (r *Runtime) socketParseTimeout(v Value) (int64, error) {
	if v.Kind == model.KNone {
		return -1, nil
	}
	ns, err := r.pyTimeFromObject(v, time.Second)
	if err != nil {
		return 0, err
	}
	if ns < 0 {
		return 0, raise("ValueError", "Timeout value out of range")
	}
	if ceilDiv(ns, int64(time.Millisecond)) > math.MaxInt32 {
		return 0, raise("OverflowError", "timeout doesn't fit into C timeval")
	}
	return ns, nil
}

// sendmsgIovec is sock_sendmsg_iovec: the data of an iterable of buffers, which one message carries.
func (r *Runtime) sendmsgIovec(v Value) ([]byte, error) {
	bufs, err := r.items(v)
	if err != nil {
		if r.errIs(err, "TypeError") {
			return nil, raise("TypeError", "sendmsg() argument 1 must be an iterable")
		}
		return nil, err
	}
	r.hold(bufs...)
	var data []byte
	for _, b := range bufs {
		s, err := r.bytesArg(b)
		if err != nil {
			return nil, err
		}
		data = append(data, s...)
	}
	return data, nil
}

// cmsgLayout is the platform's struct cmsghdr: the size of its cmsg_len (size_t on Linux, socklen_t
// on macOS), which cmsg_level and cmsg_type (ints) follow, and the alignment CMSG_ALIGN rounds to.
func (r *Runtime) cmsgLayout() (lenSize, align int) {
	if r.platform() == "darwin" {
		return 4, 4
	}
	return int(unsafe.Sizeof(uintptr(0))), int(unsafe.Sizeof(uintptr(0)))
}

func (r *Runtime) cmsgAlign(n int) int {
	_, a := r.cmsgLayout()
	return (n + a - 1) &^ (a - 1)
}

// cmsgLen is CMSG_LEN(n): the header, aligned, and n bytes of data; CMSG_DATA's offset is cmsgLen(0).
func (r *Runtime) cmsgLen(n int) int {
	l, _ := r.cmsgLayout()
	return r.cmsgAlign(l+8) + n
}

// cmsgSpace is CMSG_SPACE(n): cmsgLen(n) padded to the alignment.
func (r *Runtime) cmsgSpace(n int) int {
	l, _ := r.cmsgLayout()
	return r.cmsgAlign(l+8) + r.cmsgAlign(n)
}

// cmsgHeader is the control message header at the start of b: cmsg_len, cmsg_level, cmsg_type.
func (r *Runtime) cmsgHeader(b []byte) (clen, level, typ int) {
	l, _ := r.cmsgLayout()
	if l == 8 {
		clen = int(binary.NativeEndian.Uint64(b))
	} else {
		clen = int(binary.NativeEndian.Uint32(b))
	}
	return clen, int(int32(binary.NativeEndian.Uint32(b[l:]))), int(int32(binary.NativeEndian.Uint32(b[l+4:])))
}

func (r *Runtime) putCmsgHeader(b []byte, clen, level, typ int) {
	l, _ := r.cmsgLayout()
	if l == 8 {
		binary.NativeEndian.PutUint64(b, uint64(clen))
	} else {
		binary.NativeEndian.PutUint32(b, uint32(clen))
	}
	binary.NativeEndian.PutUint32(b[l:], uint32(int32(level)))
	binary.NativeEndian.PutUint32(b[l+4:], uint32(int32(typ)))
}

// recvmsg is sock_recvmsg_guts: the data into buf, then the ancillary data, the flags and the
// address. Descriptors received with SCM_RIGHTS become the program's.
func (r *Runtime) recvmsg(st mem.Ref, buf []byte, anc, flags int) (int, []Value, error) {
	if anc < 0 || anc > math.MaxInt32 {
		return 0, nil, raise("ValueError", "invalid ancillary data buffer length")
	}
	n, err := r.netHost()
	if err != nil {
		return 0, nil, err
	}
	oob := make([]byte, anc)
	var got, oobn, rflags int
	var from hostos.Sockaddr
	if err := r.sockCall(st, false, false, r.dontWait(r.sockTimeoutNow(st), flags), func(h int) error {
		var err error
		got, oobn, rflags, from, err = n.Recvmsg(h, buf, oob, flags)
		return err
	}); err != nil {
		return 0, nil, err
	}
	var anclist []Value
	dataOff := r.cmsgLen(0)
	for off := 0; off+dataOff <= oobn; {
		clen, level, typ := r.cmsgHeader(oob[off:])
		if clen < dataOff || off+clen > oobn {
			if err := r.warn("RuntimeWarning", "received malformed or improperly-truncated ancillary data"); err != nil {
				return 0, nil, err
			}
			if clen < dataOff {
				break
			}
			clen = oobn - off
		}
		data := append([]byte(nil), oob[off+dataOff:off+clen]...)
		if level == r.sockConst("SOL_SOCKET") && typ == r.sockConst("SCM_RIGHTS") {
			for i := 0; i+4 <= len(data); i += 4 {
				hfd := int(int32(binary.NativeEndian.Uint32(data[i:])))
				binary.NativeEndian.PutUint32(data[i:], uint32(r.newRawFD(hfd, r.hostBlocking(hfd))))
			}
		}
		b, err := r.newBytes(string(data))
		if err != nil {
			return 0, nil, err
		}
		r.hold(b)
		t, err := r.newTuple([]Value{Int(int64(level)), Int(int64(typ)), b})
		if err != nil {
			return 0, nil, err
		}
		r.hold(t)
		anclist = append(anclist, t)
		off += r.cmsgSpace(clen - dataOff)
	}
	l, err := r.newList(anclist)
	if err != nil {
		return 0, nil, err
	}
	r.hold(l)
	addr, err := r.makeSockaddr(from, r.ioInt(st, skProto))
	if err != nil {
		return 0, nil, err
	}
	r.hold(addr)
	return got, []Value{l, Int(int64(rflags)), addr}, nil
}

// sendmsg is sock_sendmsg: the buffers joined, the ancillary data as control messages (the
// program's descriptors in SCM_RIGHTS made the host's), to the address when one is given.
func (r *Runtime) sendmsg(self Value, st mem.Ref, args []Value) (Value, error) {
	data, err := r.sendmsgIovec(args[0])
	if err != nil {
		return Value{}, err
	}
	var oob []byte
	if len(args) > 1 {
		items, err := r.items(args[1])
		if err != nil {
			if r.errIs(err, "TypeError") {
				return Value{}, raise("TypeError", "sendmsg() argument 2 must be an iterable")
			}
			return Value{}, err
		}
		r.hold(items...)
		for _, it := range items {
			// "(iiy*)": any sequence of three but bytes.
			if !r.sequenceCheck(it) || r.unwrap(it).Kind == model.KBytes {
				return Value{}, raise("TypeError", "[sendmsg() ancillary data items]() argument must be 3-item sequence, not %s", r.typeName(it))
			}
			parts, err := r.items(it)
			if err != nil {
				return Value{}, err
			}
			if len(parts) != 3 {
				return Value{}, raise("TypeError", "[sendmsg() ancillary data items]() argument must be sequence of length 3, not %d", len(parts))
			}
			var level, typ int
			for i, p := range []*int{&level, &typ} {
				if _, err := r.convertSimple('i', "", parts[i], p); err != nil {
					return Value{}, err
				}
			}
			pu := r.unwrap(parts[2])
			if pu.Kind == value.KindString || !isBytesLike(pu) && pu.Kind != model.KMemView && !r.isBuffer(pu) {
				return Value{}, raise("TypeError", "a bytes-like object is required, not '%s'", r.typeName(parts[2]))
			}
			b, err := r.ioBuffer(parts[2], "")
			if err != nil {
				return Value{}, err
			}
			payload := append([]byte(nil), b...)
			if level == r.sockConst("SOL_SOCKET") && typ == r.sockConst("SCM_RIGHTS") {
				for i := 0; i+4 <= len(payload); i += 4 {
					fd := int(int32(binary.NativeEndian.Uint32(payload[i:])))
					h, ok := r.hostFdOf(fd)
					if !ok {
						return Value{}, r.osErr(syscall.EBADF)
					}
					binary.NativeEndian.PutUint32(payload[i:], uint32(h))
				}
			}
			off := len(oob)
			oob = append(oob, make([]byte, r.cmsgSpace(len(payload)))...)
			r.putCmsgHeader(oob[off:], r.cmsgLen(len(payload)), level, typ)
			copy(oob[off+r.cmsgLen(0):], payload)
		}
	}
	flags := 0
	if len(args) > 2 {
		if flags, err = r.clinicInt(args[2]); err != nil {
			return Value{}, err
		}
	}
	var to hostos.Sockaddr
	if len(args) > 3 && args[3].Kind != model.KNone {
		if to, err = r.getsockaddrarg(st, args[3], "sendmsg"); err != nil {
			return Value{}, err
		}
	}
	if err := r.audit("socket.sendmsg", []Value{self, func() Value {
		if len(args) > 3 {
			return args[3]
		}
		return None
	}()}); err != nil {
		return Value{}, err
	}
	n, err := r.netHost()
	if err != nil {
		return Value{}, err
	}
	var sent int
	if err := r.sockCall(st, true, false, r.dontWait(r.sockTimeoutNow(st), flags), func(h int) error {
		var err error
		sent, err = n.Sendmsg(h, data, oob, to, flags)
		return err
	}); err != nil {
		return Value{}, err
	}
	return Int(int64(sent)), nil
}

func init() { lazyInits = append(lazyInits, lazyInit88) }
