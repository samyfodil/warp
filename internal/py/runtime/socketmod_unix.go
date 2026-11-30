//go:build linux || darwin

package runtime

import (
	"encoding/binary"
	"fmt"
	"math"
	"net/netip"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
	"golang.org/x/sys/unix"
)

// _socket is Modules/socketmodule.c at v3.12.3 over hostos.Net (docs/56 §7.85). A socket is one of
// the program's descriptors over a non-blocking host socket; blocking and timed operations wait
// for readiness with poll(2) with the GIL released, as sock_call_ex does for a socket with a
// timeout, and a blocking socket waits without a deadline.

// The fields of a socket's record.
const (
	skFd     = iota // the program's descriptor, -1 once closed
	skFamily        // family, type and protocol
	skType
	skProto
	skTimeout // nanoseconds; -1 for none (blocking), 0 for non-blocking
)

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

// sockHost is the host socket behind a socket, EBADF once it is closed.
func (r *Runtime) sockHost(st mem.Ref) (int, error) {
	fd := r.ioInt(st, skFd)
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

// sockSetBlocking is internal_setblocking: the descriptor's flag, as os.get_blocking reports it.
// The host socket itself stays non-blocking.
func (r *Runtime) sockSetBlocking(st mem.Ref, block bool) error {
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
	if typ&sockNonblock != 0 {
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
	if t < 0 {
		if d, ok := r.fdTable()[r.ioInt(st, skFd)]; ok && !d.blocking() {
			return 0
		}
	}
	return t
}

// dontWait is the timeout of an operation given flags: MSG_DONTWAIT makes a blocking socket's call
// fail at once, as the system call on a blocking descriptor would, and leaves a timeout as it is.
func dontWait(timeout int64, flags int) int64 {
	if timeout < 0 && flags&unix.MSG_DONTWAIT != 0 {
		return 0
	}
	return timeout
}

// sockPoll waits for the host socket to be readable or writable (and, for a connect, failed);
// false when ms ran out first.
func (r *Runtime) sockPoll(h int, writing, connect bool, ms int, deadline time.Time) (bool, error) {
	ev := int16(unix.POLLIN)
	if writing {
		ev = unix.POLLOUT
	}
	if connect {
		ev |= unix.POLLERR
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
		if (err == syscall.EAGAIN || err == syscall.EWOULDBLOCK) && timeout != 0 {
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

// idnaHost is idna_converter: a host name as bytes, a non-ASCII str through the idna codec.
func (r *Runtime) idnaHost(v Value) (string, error) {
	u := r.unwrap(v)
	var s string
	switch {
	case u[0] == model.KBytes || u[0] == model.KByteArray:
		s = r.bytesOf(u)
	case u[0] == value.KindString:
		s = r.m.ReadString(mem.Ref(u[1]))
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
	if name == "" {
		zero := "0"
		res, err := n.GetAddrInfo(nil, &zero, hostos.AddrInfo{Family: af, Socktype: unix.SOCK_DGRAM, Flags: int(socketConsts["AI_PASSIVE"])})
		if err != nil {
			return nil, r.gaiErr(err)
		}
		if len(res) > 1 {
			return nil, raise("OSError", "wildcard resolved to multiple address")
		}
		return res[0].Addr, nil
	}
	if name == "255.255.255.255" || name == "<broadcast>" {
		if af != unix.AF_INET && af != unix.AF_UNSPEC {
			return nil, raise("OSError", "address family mismatched")
		}
		return &hostos.SockaddrInet4{Addr: [4]byte{255, 255, 255, 255}}, nil
	}
	if af == unix.AF_UNSPEC || af == unix.AF_INET {
		if ip, err := netip.ParseAddr(name); err == nil && ip.Is4() {
			return &hostos.SockaddrInet4{Addr: ip.As4()}, nil
		}
	}
	if (af == unix.AF_UNSPEC || af == unix.AF_INET6) && !strings.Contains(name, "%") {
		if ip, err := netip.ParseAddr(name); err == nil && ip.Is6() {
			return &hostos.SockaddrInet6{Addr: ip.As16()}, nil
		}
	}
	if af == unix.AF_INET || af == unix.AF_UNSPEC {
		if a, ok := inetAton(name); ok {
			return &hostos.SockaddrInet4{Addr: a}, nil
		}
	}
	res, err := n.GetAddrInfo(&name, nil, hostos.AddrInfo{Family: af})
	if ge, ok := err.(*hostos.GaiError); ok && int64(ge.Code) == socketConsts["EAI_NONAME"] && af == unix.AF_UNSPEC {
		res, err = n.GetAddrInfo(&name, nil, hostos.AddrInfo{Family: unix.AF_INET})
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
	switch family {
	case unix.AF_UNIX:
		var path string
		u := r.unwrap(v)
		if u[0] == value.KindString {
			p, err := r.fsEncode(r.m.ReadString(mem.Ref(u[1])))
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
	case unix.AF_INET, unix.AF_INET6:
		return r.inetSockaddrArg(v, family, caller)
	}
	return r.familySockaddrArg(st, family, v, caller)
}

// inetSockaddrArg is getsockaddrarg for AF_INET and AF_INET6.
func (r *Runtime) inetSockaddrArg(v Value, family int, caller string) (hostos.Sockaddr, error) {
	name := map[int]string{unix.AF_INET: "AF_INET", unix.AF_INET6: "AF_INET6"}[family]
	if r.unwrap(v)[0] != model.KTuple {
		return nil, raise("TypeError", "%s(): %s address must be tuple, not %s", caller, name, r.typeName(v))
	}
	items := r.tupleItems(r.unwrap(v))
	if family == unix.AF_INET && len(items) != 2 {
		return nil, raise("TypeError", "AF_INET address must be a pair (host, port)")
	}
	if family == unix.AF_INET6 && (len(items) < 2 || len(items) > 4) {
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
	if family == unix.AF_INET {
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

func init() {
	cls := "_socket.socket"
	ioNewDef(cls, func(r *Runtime, args []Value) (Value, error) {
		return r.ioNew(args[0], ioSocket, rawInt(-1), rawInt(unix.AF_INET), rawInt(unix.SOCK_STREAM), rawInt(0), rawInt(-1))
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
			if a[i][0] != 0 {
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
		if fileno[0] == 0 || fileno[0] == model.KNone {
			if err := r.audit("socket.__new__", []Value{args[0], Int(int64(family)), Int(int64(typ)), Int(int64(proto))}); err != nil {
				return Value{}, err
			}
			if family == -1 {
				family = unix.AF_INET
			}
			if typ == -1 {
				typ = unix.SOCK_STREAM
			}
			if proto == -1 {
				proto = 0
			}
			h, err := n.Socket(family, typ&^(sockNonblock|sockCloexec), proto)
			if err != nil {
				return Value{}, r.osErr(err)
			}
			fd = r.newRawFD(h, typ&sockNonblock == 0)
		} else {
			// PyLong_AsSocket_t: PyLong_AsLong, __index__ taken.
			iv, err := r.toIndex(fileno)
			if err != nil {
				return Value{}, err
			}
			n64, ok := r.int64Of(iv)
			if !ok {
				return Value{}, raise("OverflowError", "Python int too large to convert to C long")
			}
			if n64 < 0 {
				return Value{}, raise("ValueError", "negative file descriptor")
			}
			fd = int(n64)
			h, ok := r.hostFdOf(fd)
			if !ok {
				return Value{}, r.osErr(syscall.EBADF)
			}
			if sa, err := n.Getsockname(h); err == nil {
				if family == -1 {
					family = sockaddrFamily(sa)
				}
			} else if family == -1 || hostos.Errno(err) == syscall.EBADF || hostos.Errno(err) == syscall.ENOTSOCK {
				return Value{}, r.osErr(err)
			}
			if typ == -1 {
				b, err := n.Getsockopt(h, unix.SOL_SOCKET, unix.SO_TYPE, 4)
				if err != nil {
					return Value{}, r.osErr(err)
				}
				typ = int(int32(binary.NativeEndian.Uint32(pad4(b))))
			}
			if proto == -1 {
				proto = 0
				if so, ok := socketConsts["SO_PROTOCOL"]; ok {
					b, err := n.Getsockopt(h, unix.SOL_SOCKET, int(so), 4)
					if err != nil {
						return Value{}, r.osErr(err)
					}
					proto = int(int32(binary.NativeEndian.Uint32(pad4(b))))
				}
			}
		}
		if h, ok := r.hostFdOf(fd); ok {
			// A descriptor that came from elsewhere (received, inherited) is made non-blocking on the
			// host like the sockets made here; its program-visible flag stays as it was.
			fl, err := r.hostFcntl(h, unix.F_GETFL, 0)
			if err == nil {
				_, err = r.hostFcntl(h, unix.F_SETFL, fl|unix.O_NONBLOCK)
			}
			if err != nil {
				return Value{}, r.osErr(err)
			}
		}
		r.ioSetInt(st, skFd, fd)
		r.ioSetInt(st, skFamily, family)
		r.ioSetInt(st, skType, typ&^(sockNonblock|sockCloexec))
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
		fd := r.newRawFD(nfd, true)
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
			if err := r.closeFD(fd); err != nil && err != syscall.ECONNRESET {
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
		case cerr == syscall.EINPROGRESS && timeout != 0:
		case raiseErr:
			return Value{}, r.osErr(cerr)
		default:
			return Int(int64(hostos.Errno(cerr))), nil
		}
		werr := r.sockCallRaw(st, true, true, timeout, func(h int) error {
			b, err := n.Getsockopt(h, unix.SOL_SOCKET, unix.SO_ERROR, 4)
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
			return Int(int64(hostos.Errno(no))), nil
		case !raiseErr && r.errIs(werr, "TimeoutError"):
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
			if args[2][0] != model.KNone {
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
		backlog := min(int(socketConsts["SOMAXCONN"]), 128)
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
	recvfrom := func(r *Runtime, st mem.Ref, p []byte, flags int) (int, hostos.Sockaddr, error) {
		n, err := r.netHost()
		if err != nil {
			return 0, nil, err
		}
		var got int
		var from hostos.Sockaddr
		err = r.sockCall(st, false, false, dontWait(r.sockTimeoutNow(st), flags), func(h int) error {
			var err error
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
		buf := make([]byte, size)
		got, _, err := recvfrom(r, st, buf, flags)
		if err != nil {
			return Value{}, err
		}
		return r.newBytes(string(buf[:got]))
	})
	meth("recvfrom", func(r *Runtime, self Value, st mem.Ref, args []Value) (Value, error) {
		size, flags, err := recvArgs(r, "recvfrom", args)
		if err != nil {
			return Value{}, err
		}
		buf := make([]byte, size)
		got, from, err := recvfrom(r, st, buf, flags)
		if err != nil {
			return Value{}, err
		}
		b, err := r.newBytes(string(buf[:got]))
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
			if a[1][0] != 0 {
				if nbytes, err = r.clinicSsize(a[1]); err != nil {
					return Value{}, err
				}
			}
			if a[2][0] != 0 {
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
			buf := make([]byte, nbytes)
			got, from, err := recvfrom(r, st, buf, flags)
			if err != nil {
				return Value{}, err
			}
			if got > 0 {
				if err := r.structWriteAt(a[0], 0, buf[:got]); err != nil {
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
		err = r.sockCall(st, true, false, dontWait(timeout, flags), func(h int) error {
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
		r.closeFD(fd)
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

// sockNonblock and sockCloexec are the SOCK_* flags type may carry (Linux; none on macOS).
var sockNonblock, sockCloexec = int(socketConsts["SOCK_NONBLOCK"]), int(socketConsts["SOCK_CLOEXEC"])

func pad4(b []byte) []byte {
	if len(b) >= 4 {
		return b
	}
	out := make([]byte, 4)
	copy(out, b)
	return out
}

func sockaddrFamily(sa hostos.Sockaddr) int {
	switch a := sa.(type) {
	case *hostos.SockaddrInet4:
		return unix.AF_INET
	case *hostos.SockaddrInet6:
		return unix.AF_INET6
	case *hostos.SockaddrUnix:
		return unix.AF_UNIX
	case *hostos.SockaddrRaw:
		return a.Family
	}
	return unix.AF_UNSPEC
}

// socketParseTimeout is socket_parse_timeout: nanoseconds, -1 for None.
func (r *Runtime) socketParseTimeout(v Value) (int64, error) {
	if v[0] == model.KNone {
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

// cmsgDataOff is CMSG_DATA's offset in a control message.
var cmsgDataOff = unix.CmsgLen(0)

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
	if err := r.sockCall(st, false, false, dontWait(r.sockTimeoutNow(st), flags), func(h int) error {
		var err error
		got, oobn, rflags, from, err = n.Recvmsg(h, buf, oob, flags)
		return err
	}); err != nil {
		return 0, nil, err
	}
	var anclist []Value
	for off := 0; off+cmsgDataOff <= oobn; {
		h := (*unix.Cmsghdr)(unsafe.Pointer(&oob[off]))
		clen := int(h.Len)
		if clen < cmsgDataOff || off+clen > oobn {
			if err := r.warn("RuntimeWarning", "received malformed or improperly-truncated ancillary data"); err != nil {
				return 0, nil, err
			}
			if clen < cmsgDataOff {
				break
			}
			clen = oobn - off
		}
		data := append([]byte(nil), oob[off+cmsgDataOff:off+clen]...)
		if h.Level == unix.SOL_SOCKET && h.Type == unix.SCM_RIGHTS {
			for i := 0; i+4 <= len(data); i += 4 {
				hfd := int(int32(binary.NativeEndian.Uint32(data[i:])))
				fl, err := r.hostFcntl(hfd, unix.F_GETFL, 0)
				binary.NativeEndian.PutUint32(data[i:], uint32(r.newRawFD(hfd, err != nil || fl&unix.O_NONBLOCK == 0)))
			}
		}
		b, err := r.newBytes(string(data))
		if err != nil {
			return 0, nil, err
		}
		r.hold(b)
		t, err := r.newTuple([]Value{Int(int64(h.Level)), Int(int64(h.Type)), b})
		if err != nil {
			return 0, nil, err
		}
		r.hold(t)
		anclist = append(anclist, t)
		off += unix.CmsgSpace(clen - cmsgDataOff)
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
			if !r.sequenceCheck(it) || r.unwrap(it)[0] == model.KBytes {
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
			if pu[0] == value.KindString || !isBytesLike(pu) && pu[0] != model.KMemView && !r.isBuffer(pu) {
				return Value{}, raise("TypeError", "a bytes-like object is required, not '%s'", r.typeName(parts[2]))
			}
			b, err := r.ioBuffer(parts[2], "")
			if err != nil {
				return Value{}, err
			}
			payload := append([]byte(nil), b...)
			if level == unix.SOL_SOCKET && typ == unix.SCM_RIGHTS {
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
			oob = append(oob, make([]byte, unix.CmsgSpace(len(payload)))...)
			h := (*unix.Cmsghdr)(unsafe.Pointer(&oob[off]))
			h.Level, h.Type = int32(level), int32(typ)
			h.SetLen(unix.CmsgLen(len(payload)))
			copy(oob[off+cmsgDataOff:], payload)
		}
	}
	flags := 0
	if len(args) > 2 {
		if flags, err = r.clinicInt(args[2]); err != nil {
			return Value{}, err
		}
	}
	var to hostos.Sockaddr
	if len(args) > 3 && args[3][0] != model.KNone {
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
	if err := r.sockCall(st, true, false, dontWait(r.sockTimeoutNow(st), flags), func(h int) error {
		var err error
		sent, err = n.Sendmsg(h, data, oob, to, flags)
		return err
	}); err != nil {
		return Value{}, err
	}
	return Int(int64(sent)), nil
}
