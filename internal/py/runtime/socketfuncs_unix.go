//go:build linux || darwin

package runtime

import (
	"math"
	"net/netip"
	"strconv"
	"strings"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
	"golang.org/x/sys/unix"
)

// _socket's module functions, exceptions and constants (socketmodule.c).

// sockDefaultTimeout is the timeout new sockets get: -1 for none.
func (r *Runtime) sockDefaultTimeout() int64 {
	if !r.sockTimeoutSet {
		return -1
	}
	return r.sockTimeout
}

// socketClass is one of _socket's classes (socket, herror, gaierror), made when the module loads.
func (r *Runtime) socketClass(name string) (Value, error) {
	if c, ok := r.hostClasses["_socket."+name]; ok {
		return c, nil
	}
	if _, err := r.importModule("_socket"); err != nil {
		return Value{}, err
	}
	if c, ok := r.hostClasses["_socket."+name]; ok {
		return c, nil
	}
	return Value{}, raise("SystemError", "_socket.%s missing", name)
}

// newSocketObject is new_sockobject: a socket of cls over program descriptor fd.
func (r *Runtime) newSocketObject(fd, family, typ, proto int) (Value, error) {
	cls, err := r.socketClass("socket")
	if err != nil {
		return Value{}, err
	}
	s, err := r.ioNew(cls, ioSocket, rawInt(int64(fd)), rawInt(int64(family)), rawInt(int64(typ&^(sockNonblock|sockCloexec))),
		rawInt(int64(proto)), rawInt(-1))
	if err != nil {
		return Value{}, err
	}
	r.hold(s)
	st, _, _ := r.ioKind(s)
	return s, r.initSockTimeout(st, typ)
}

// herror raises socket.herror for an h_errno.
func (r *Runtime) herror(code int) error {
	cls, err := r.socketClass("herror")
	if err != nil {
		return err
	}
	msg, err := r.newStr(map[int]string{1: "Unknown host", 2: "Host name lookup failure", 3: "Unknown server error",
		4: "No address associated with name"}[code])
	if err != nil {
		return err
	}
	r.hold(msg)
	exc, err := r.call(cls, []Value{Int(int64(code)), msg})
	if err != nil {
		return err
	}
	return r.raiseValue(exc, None, false)
}

// gethostCommon is gethost_common: (name, aliases, addresses).
func (r *Runtime) gethostCommon(name string, addrs []hostos.Sockaddr) (Value, error) {
	n, err := r.newStr(name)
	if err != nil {
		return Value{}, err
	}
	r.hold(n)
	aliases, err := r.newList(nil)
	if err != nil {
		return Value{}, err
	}
	r.hold(aliases)
	var vals []Value
	for _, a := range addrs {
		var raw []byte
		switch x := a.(type) {
		case *hostos.SockaddrInet4:
			raw = x.Addr[:]
		case *hostos.SockaddrInet6:
			raw = x.Addr[:]
		}
		s, err := r.newStr(inetNtop(raw))
		if err != nil {
			return Value{}, err
		}
		r.hold(s)
		vals = append(vals, s)
	}
	l, err := r.newList(vals)
	if err != nil {
		return Value{}, err
	}
	r.hold(l)
	return r.newTuple([]Value{n, aliases, l})
}

// asSocketT is PyLong_AsSocket_t: a descriptor number as a C long.
func (r *Runtime) asSocketT(v Value) (int, error) {
	n, err := r.clinicLong(v)
	if err != nil {
		return 0, err
	}
	if n < math.MinInt32 || n > math.MaxInt32 {
		return -1, nil
	}
	return int(n), nil
}

// cmsgLimit is SOCKLEN_T_LIMIT.
const cmsgLimit = math.MaxInt32

func init() {
	sfn := func(name string, fn func(r *Runtime, args []Value) (Value, error)) { modFn("_socket", name, fn) }
	noArgs := func(name string, fn func(r *Runtime) (Value, error)) {
		sfn(name, func(r *Runtime, args []Value) (Value, error) {
			if len(args) != 0 {
				return Value{}, raise("TypeError", "%s() takes no arguments (%d given)", name, len(args))
			}
			return fn(r)
		})
	}
	oneArg := func(name string, fn func(r *Runtime, v Value) (Value, error)) {
		sfn(name, func(r *Runtime, args []Value) (Value, error) {
			if len(args) != 1 {
				return Value{}, raise("TypeError", "%s() takes exactly one argument (%d given)", name, len(args))
			}
			return fn(r, args[0])
		})
	}
	noArgs("gethostname", func(r *Runtime) (Value, error) {
		if err := r.audit("socket.gethostname", nil); err != nil {
			return Value{}, err
		}
		h, err := r.hostOS().Proc.Hostname()
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return r.newStr(r.fsDecode(h))
	})
	sfn("sethostname", func(r *Runtime, args []Value) (Value, error) {
		var hn Value
		var name string
		if err := r.parseTuple(args, "S:sethostname", &hn); err != nil {
			if err := r.parseTuple(args, "O&:sethostname", func(v Value) error {
				s, err := r.fsConverter(v)
				name = s
				return err
			}); err != nil {
				return Value{}, err
			}
		} else {
			name = r.bytesOf(r.unwrap(hn))
		}
		if err := r.audit("socket.sethostname", []Value{args[0]}); err != nil {
			return Value{}, err
		}
		n, err := r.netHost()
		if err != nil {
			return Value{}, err
		}
		if err := n.Sethostname([]byte(name)); err != nil {
			return Value{}, r.osErr(err)
		}
		return None, nil
	})
	hostByName := func(fn string, ex bool) {
		sfn(fn, func(r *Runtime, args []Value) (Value, error) {
			var name string
			if err := r.parseTuple(args, "et:"+fn, "idna", &name); err != nil {
				return Value{}, err
			}
			at, err := r.newTuple(args)
			if err != nil {
				return Value{}, err
			}
			r.hold(at)
			if err := r.audit("socket.gethostbyname", []Value{at}); err != nil {
				return Value{}, err
			}
			sa, err := r.setipaddr(name, unix.AF_INET)
			if err != nil {
				return Value{}, err
			}
			if !ex {
				return r.newStr(inetNtop(sa.(*hostos.SockaddrInet4).Addr[:]))
			}
			n, err := r.netHost()
			if err != nil {
				return Value{}, err
			}
			t := r.cur
			r.releaseGIL()
			res, gerr := n.GetAddrInfo(&name, nil, hostos.AddrInfo{Family: unix.AF_INET, Socktype: unix.SOCK_STREAM, Flags: int(socketConsts["AI_CANONNAME"])})
			if err := r.takeGIL(t); err != nil {
				return Value{}, err
			}
			if gerr != nil {
				return Value{}, r.herror(1)
			}
			var addrs []hostos.Sockaddr
			for _, ai := range res {
				addrs = append(addrs, ai.Addr)
			}
			return r.gethostCommon(res[0].Canonname, addrs)
		})
	}
	hostByName("gethostbyname", false)
	hostByName("gethostbyname_ex", true)
	sfn("gethostbyaddr", func(r *Runtime, args []Value) (Value, error) {
		var ip string
		if err := r.parseTuple(args, "et:gethostbyaddr", "idna", &ip); err != nil {
			return Value{}, err
		}
		at, err := r.newTuple(args)
		if err != nil {
			return Value{}, err
		}
		r.hold(at)
		if err := r.audit("socket.gethostbyaddr", []Value{at}); err != nil {
			return Value{}, err
		}
		sa, err := r.setipaddr(ip, unix.AF_UNSPEC)
		if err != nil {
			return Value{}, err
		}
		n, err := r.netHost()
		if err != nil {
			return Value{}, err
		}
		t := r.cur
		r.releaseGIL()
		host, _, gerr := n.GetNameInfo(sa, int(socketConsts["NI_NAMEREQD"]))
		if err := r.takeGIL(t); err != nil {
			return Value{}, err
		}
		if gerr != nil {
			return Value{}, r.herror(1)
		}
		return r.gethostCommon(host, []hostos.Sockaddr{sa})
	})
	gaiParser := &clinicParser{"getaddrinfo", 0, []string{"host", "port", "family", "type", "proto", "flags"}}
	gai := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		a, err := gaiParser.unpack(args, kwn, kwv, 2, 6)
		if err != nil {
			return Value{}, err
		}
		vals := [4]int{unix.AF_UNSPEC, 0, 0, 0}
		for i := range vals {
			if a[2+i][0] != 0 {
				if err := r.parseTuple(a[2+i:3+i], "i:getaddrinfo", &vals[i]); err != nil {
					return Value{}, err
				}
			}
		}
		var hptr, pptr *string
		hobj, pobj := a[0], a[1]
		cstr := func(s string) *string {
			s = strings.SplitN(s, "\x00", 2)[0]
			return &s
		}
		switch u := r.unwrap(hobj); {
		case hobj[0] == model.KNone:
		case u[0] == value.KindString:
			enc, err := r.encodeTo(r.m.ReadString(mem.Ref(u[1])), "idna", "strict")
			if err != nil {
				return Value{}, err
			}
			hptr = cstr(r.bytesOf(enc))
		case u[0] == model.KBytes:
			hptr = cstr(r.bytesOf(u))
		default:
			return Value{}, raise("TypeError", "getaddrinfo() argument 1 must be string or None")
		}
		switch u := r.unwrap(pobj); {
		case pobj[0] == model.KInt || pobj[0] == value.KindBigInt:
			s := r.bigOf(pobj).String()
			pptr = &s
		case u[0] == value.KindString:
			s, err := r.utf8Arg(u)
			if err != nil {
				return Value{}, err
			}
			pptr = cstr(s)
		case u[0] == model.KBytes:
			pptr = cstr(r.bytesOf(u))
		case pobj[0] == model.KNone:
		default:
			return Value{}, raise("OSError", "Int or String expected")
		}
		if gaiNumericServZero && vals[3]&int(socketConsts["AI_NUMERICSERV"]) != 0 && (pptr == nil || *pptr == "0") {
			zz := "00"
			pptr = &zz
		}
		if err := r.audit("socket.getaddrinfo", []Value{hobj, pobj, Int(int64(vals[0])), Int(int64(vals[1])), Int(int64(vals[2]))}); err != nil {
			return Value{}, err
		}
		n, err := r.netHost()
		if err != nil {
			return Value{}, err
		}
		t := r.cur
		r.releaseGIL()
		res, gerr := n.GetAddrInfo(hptr, pptr, hostos.AddrInfo{Family: vals[0], Socktype: vals[1], Protocol: vals[2], Flags: vals[3]})
		if err := r.takeGIL(t); err != nil {
			return Value{}, err
		}
		if gerr != nil {
			return Value{}, r.gaiErr(gerr)
		}
		out := make([]Value, 0, len(res))
		for _, ai := range res {
			addr, err := r.makeSockaddr(ai.Addr, ai.Protocol)
			if err != nil {
				return Value{}, err
			}
			r.hold(addr)
			cn, err := r.newStr(ai.Canonname)
			if err != nil {
				return Value{}, err
			}
			r.hold(cn)
			tup, err := r.newTuple([]Value{Int(int64(ai.Family)), Int(int64(ai.Socktype)), Int(int64(ai.Protocol)), cn, addr})
			if err != nil {
				return Value{}, err
			}
			r.hold(tup)
			out = append(out, tup)
		}
		return r.newList(out)
	}
	gaiID := modFn("_socket", "getaddrinfo", func(r *Runtime, args []Value) (Value, error) { return gai(r, args, nil, nil) })
	builtins[gaiID].kw = gai
	sfn("getnameinfo", func(r *Runtime, args []Value) (Value, error) {
		var sa Value
		var flags int
		if err := r.parseTuple(args, "Oi:getnameinfo", &sa, &flags); err != nil {
			return Value{}, err
		}
		if r.unwrap(sa)[0] != model.KTuple {
			return Value{}, raise("TypeError", "getnameinfo() argument 1 must be a tuple")
		}
		items := r.tupleItems(r.unwrap(sa))
		var host string
		var port int
		var flowinfo, scope uint64
		if err := r.parseTuple(items, "si|II;getnameinfo(): illegal sockaddr argument", &host, &port, &flowinfo, &scope); err != nil {
			return Value{}, err
		}
		if flowinfo > 0xfffff {
			return Value{}, raise("OverflowError", "getnameinfo(): flowinfo must be 0-1048575.")
		}
		at, err := r.newTuple([]Value{sa})
		if err != nil {
			return Value{}, err
		}
		r.hold(at)
		if err := r.audit("socket.getnameinfo", []Value{at}); err != nil {
			return Value{}, err
		}
		n, err := r.netHost()
		if err != nil {
			return Value{}, err
		}
		ps := strconv.Itoa(port)
		t := r.cur
		r.releaseGIL()
		res, gerr := n.GetAddrInfo(&host, &ps, hostos.AddrInfo{Socktype: unix.SOCK_DGRAM, Flags: int(socketConsts["AI_NUMERICHOST"])})
		if err := r.takeGIL(t); err != nil {
			return Value{}, err
		}
		if gerr != nil {
			return Value{}, r.gaiErr(gerr)
		}
		if len(res) != 1 {
			return Value{}, raise("OSError", "sockaddr resolved to multiple addresses")
		}
		addr := res[0].Addr
		switch a := addr.(type) {
		case *hostos.SockaddrInet4:
			if len(items) != 2 {
				return Value{}, raise("OSError", "IPv4 sockaddr must be 2 tuple")
			}
		case *hostos.SockaddrInet6:
			a.Flowinfo, a.ScopeID = uint32(flowinfo), uint32(scope)
		}
		r.releaseGIL()
		h, s, gerr := n.GetNameInfo(addr, flags)
		if err := r.takeGIL(t); err != nil {
			return Value{}, err
		}
		if gerr != nil {
			return Value{}, r.gaiErr(gerr)
		}
		hv, err := r.newStr(h)
		if err != nil {
			return Value{}, err
		}
		r.hold(hv)
		sv, err := r.newStr(s)
		if err != nil {
			return Value{}, err
		}
		r.hold(sv)
		return r.newTuple([]Value{hv, sv})
	})
	sfn("getservbyname", func(r *Runtime, args []Value) (Value, error) {
		var name, proto string
		if err := r.parseTuple(args, "s|s:getservbyname", &name, &proto); err != nil {
			return Value{}, err
		}
		pv := None
		if len(args) > 1 {
			pv = args[1]
		}
		if err := r.audit("socket.getservbyname", []Value{args[0], pv}); err != nil {
			return Value{}, err
		}
		n, err := r.netHost()
		if err != nil {
			return Value{}, err
		}
		port, err := n.GetServByName(name, proto)
		if err != nil {
			return Value{}, raise("OSError", "service/proto not found")
		}
		return Int(int64(port)), nil
	})
	sfn("getservbyport", func(r *Runtime, args []Value) (Value, error) {
		var port int
		var proto string
		if err := r.parseTuple(args, "i|s:getservbyport", &port, &proto); err != nil {
			return Value{}, err
		}
		if port < 0 || port > 0xffff {
			return Value{}, raise("OverflowError", "getservbyport: port must be 0-65535.")
		}
		pv := None
		if len(args) > 1 {
			pv = args[1]
		}
		if err := r.audit("socket.getservbyport", []Value{Int(int64(port)), pv}); err != nil {
			return Value{}, err
		}
		n, err := r.netHost()
		if err != nil {
			return Value{}, err
		}
		name, err := n.GetServByPort(port, proto)
		if err != nil {
			return Value{}, raise("OSError", "port/proto not found")
		}
		return r.newStr(name)
	})
	sfn("getprotobyname", func(r *Runtime, args []Value) (Value, error) {
		var name string
		if err := r.parseTuple(args, "s:getprotobyname", &name); err != nil {
			return Value{}, err
		}
		n, err := r.netHost()
		if err != nil {
			return Value{}, err
		}
		p, err := n.GetProtoByName(name)
		if err != nil {
			return Value{}, raise("OSError", "protocol not found")
		}
		return Int(int64(p)), nil
	})
	oneArg("close", func(r *Runtime, v Value) (Value, error) {
		fd, err := r.asSocketT(v)
		if err != nil {
			return Value{}, err
		}
		if err := r.closeFD(fd); err != nil && hostos.Errno(err) != syscall.ECONNRESET {
			return Value{}, r.osErr(err)
		}
		return None, nil
	})
	oneArg("dup", func(r *Runtime, v Value) (Value, error) {
		fd, err := r.asSocketT(v)
		if err != nil {
			return Value{}, err
		}
		d, ok := r.fdTable()[fd]
		h, hok := r.hostFdOf(fd)
		if !ok || !hok {
			return Value{}, r.osErr(syscall.EBADF)
		}
		nh, err := r.hostFcntl(h, unix.F_DUPFD_CLOEXEC, 0)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		one := 1
		return Int(int64(r.newFD(&pyFD{f: r.newRawFile(nh), std: -1, refs: &one, nonblock: d.nonblock}))), nil
	})
	sfn("socketpair", func(r *Runtime, args []Value) (Value, error) {
		family, typ, proto := unix.AF_UNIX, unix.SOCK_STREAM, 0
		if err := r.parseTuple(args, "|iii:socketpair", &family, &typ, &proto); err != nil {
			return Value{}, err
		}
		n, err := r.netHost()
		if err != nil {
			return Value{}, err
		}
		fds, err := n.Socketpair(family, typ&^(sockNonblock|sockCloexec), proto)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		blocking := typ&sockNonblock == 0
		s0, err := r.newSocketObject(r.newRawFD(fds[0], blocking), family, typ, proto)
		if err != nil {
			return Value{}, err
		}
		r.hold(s0)
		s1, err := r.newSocketObject(r.newRawFD(fds[1], blocking), family, typ, proto)
		if err != nil {
			return Value{}, err
		}
		r.hold(s1)
		return r.newTuple([]Value{s0, s1})
	})
	for _, name := range []string{"ntohs", "htons"} {
		sfn(name, func(r *Runtime, args []Value) (Value, error) {
			var x int
			if err := r.parseTuple(args, "i:"+name, &x); err != nil {
				return Value{}, err
			}
			if x < 0 {
				return Value{}, raise("OverflowError", "%s: can't convert negative Python int to C 16-bit unsigned integer", name)
			}
			if x > 0xffff {
				return Value{}, raise("OverflowError", "%s: Python int too large to convert to C 16-bit unsigned integer", name)
			}
			v := uint16(x)
			return Int(int64(v>>8 | v<<8)), nil
		})
	}
	for _, name := range []string{"ntohl", "htonl"} {
		oneArg(name, func(r *Runtime, v Value) (Value, error) {
			u := r.unwrap(v)
			if !isIntLike(u) {
				return Value{}, raise("TypeError", "expected int, %s found", r.typeName(v))
			}
			x := r.bigOf(u)
			if x.Sign() < 0 {
				return Value{}, raise("OverflowError", "can't convert negative value to unsigned int")
			}
			if !x.IsUint64() {
				return Value{}, raise("OverflowError", "Python int too large to convert to C unsigned long")
			}
			if x.Uint64() > math.MaxUint32 {
				return Value{}, raise("OverflowError", "int larger than 32 bits")
			}
			w := uint32(x.Uint64())
			return Int(int64(w>>24 | w>>8&0xff00 | w<<8&0xff0000 | w<<24&0xff000000)), nil
		})
	}
	sfn("inet_aton", func(r *Runtime, args []Value) (Value, error) {
		var s string
		if err := r.parseTuple(args, "s:inet_aton", &s); err != nil {
			return Value{}, err
		}
		a, ok := inetAton(s)
		if !ok {
			return Value{}, raise("OSError", "illegal IP address string passed to inet_aton")
		}
		return r.newBytes(string(a[:]))
	})
	sfn("inet_ntoa", func(r *Runtime, args []Value) (Value, error) {
		var b string
		if err := r.parseTuple(args, "y*:inet_ntoa", &b); err != nil {
			return Value{}, err
		}
		if len(b) != 4 {
			return Value{}, raise("OSError", "packed IP wrong length for inet_ntoa")
		}
		return r.newStr(inetNtop([]byte(b)))
	})
	sfn("inet_pton", func(r *Runtime, args []Value) (Value, error) {
		var af int
		var s string
		if err := r.parseTuple(args, "is:inet_pton", &af, &s); err != nil {
			return Value{}, err
		}
		switch af {
		case unix.AF_INET:
			if a, ok := inetPton4(s); ok {
				return r.newBytes(string(a[:]))
			}
		case unix.AF_INET6:
			if a, ok := inetPton6(s); ok {
				return r.newBytes(string(a[:]))
			}
		default:
			return Value{}, r.osErr(syscall.EAFNOSUPPORT)
		}
		return Value{}, raise("OSError", "illegal IP address string passed to inet_pton")
	})
	sfn("inet_ntop", func(r *Runtime, args []Value) (Value, error) {
		var af int
		var b string
		if err := r.parseTuple(args, "iy*:inet_ntop", &af, &b); err != nil {
			return Value{}, err
		}
		switch af {
		case unix.AF_INET:
			if len(b) != 4 {
				return Value{}, raise("ValueError", "invalid length of packed IP address string")
			}
		case unix.AF_INET6:
			if len(b) != 16 {
				return Value{}, raise("ValueError", "invalid length of packed IP address string")
			}
		default:
			return Value{}, raise("ValueError", "unknown address family %d", af)
		}
		return r.newStr(inetNtop([]byte(b)))
	})
	noArgs("getdefaulttimeout", func(r *Runtime) (Value, error) {
		if t := r.sockDefaultTimeout(); t >= 0 {
			return Float(float64(t) / 1e9), nil
		}
		return None, nil
	})
	oneArg("setdefaulttimeout", func(r *Runtime, v Value) (Value, error) {
		t, err := r.socketParseTimeout(v)
		if err != nil {
			return Value{}, err
		}
		r.sockTimeout, r.sockTimeoutSet = t, t >= 0
		return None, nil
	})
	interfaces := func(r *Runtime) ([]hostos.Interface, error) {
		n, err := r.netHost()
		if err != nil {
			return nil, err
		}
		ifs, err := n.Interfaces()
		if err != nil {
			return nil, r.osErr(err)
		}
		return ifs, nil
	}
	noArgs("if_nameindex", func(r *Runtime) (Value, error) {
		ifs, err := interfaces(r)
		if err != nil {
			return Value{}, err
		}
		var out []Value
		for _, f := range ifs {
			name, err := r.newStr(r.fsDecode(f.Name))
			if err != nil {
				return Value{}, err
			}
			r.hold(name)
			t, err := r.newTuple([]Value{Int(int64(f.Index)), name})
			if err != nil {
				return Value{}, err
			}
			r.hold(t)
			out = append(out, t)
		}
		return r.newList(out)
	})
	sfn("if_nametoindex", func(r *Runtime, args []Value) (Value, error) {
		var name string
		if err := r.parseTuple(args, "O&:if_nametoindex", func(v Value) error {
			s, err := r.fsConverter(v)
			name = s
			return err
		}); err != nil {
			return Value{}, err
		}
		ifs, err := interfaces(r)
		if err != nil {
			return Value{}, err
		}
		for _, f := range ifs {
			if f.Name == name {
				return Int(int64(f.Index)), nil
			}
		}
		return Value{}, raise("OSError", "no interface with this name")
	})
	oneArg("if_indextoname", func(r *Runtime, v Value) (Value, error) {
		u := r.unwrap(v)
		if !isIntLike(u) {
			return Value{}, raise("TypeError", "an integer is required")
		}
		x := r.bigOf(u)
		if x.Sign() < 0 {
			return Value{}, raise("OverflowError", "can't convert negative value to unsigned int")
		}
		if !x.IsUint64() {
			return Value{}, raise("OverflowError", "Python int too large to convert to C unsigned long")
		}
		if x.Uint64() > math.MaxUint32 {
			return Value{}, raise("OverflowError", "index is too large")
		}
		ifs, err := interfaces(r)
		if err != nil {
			return Value{}, err
		}
		for _, f := range ifs {
			if uint64(f.Index) == x.Uint64() {
				return r.newStr(r.fsDecode(f.Name))
			}
		}
		return Value{}, r.osErr(syscall.ENXIO)
	})
	for _, c := range []struct {
		name  string
		space bool
	}{{"CMSG_LEN", false}, {"CMSG_SPACE", true}} {
		sfn(c.name, func(r *Runtime, args []Value) (Value, error) {
			var n int
			if err := r.parseTuple(args, "n:"+c.name, &n); err != nil {
				return Value{}, err
			}
			res, ok := 0, n >= 0
			if c.space {
				ok = ok && n <= cmsgLimit-unix.CmsgSpace(1)
				if ok {
					res = unix.CmsgSpace(n)
				}
			} else {
				ok = ok && n <= cmsgLimit-unix.CmsgLen(0)
				if ok {
					res = unix.CmsgLen(n)
				}
			}
			if !ok || res > cmsgLimit || res < n {
				return Value{}, raise("OverflowError", "%s() argument out of range", c.name)
			}
			return Int(int64(res)), nil
		})
	}
	spec("_socket").consts = func(r *Runtime) ([]moduleConst, error) {
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		cls := "_socket.socket"
		sock, err := r.goClass("_socket", "socket", typeValue(tyObject), ioMembers[cls])
		if err != nil {
			return nil, err
		}
		r.hold(sock)
		if err := r.addNativeAttrs(sock, ioPropIDs[cls]); err != nil {
			return nil, err
		}
		r.forever(sock)
		r.hostClasses[cls] = sock
		if err := r.markNative(sock); err != nil {
			return nil, err
		}
		if err := r.markNoDict(sock); err != nil {
			return nil, err
		}
		out := []moduleConst{{"socket", sock}, {"SocketType", sock}, {"error", typeValue(typeIDs["OSError"])},
			{"timeout", typeValue(typeIDs["TimeoutError"])}, {"has_ipv6", Bool(true)}}
		bases, err := r.newTuple([]Value{typeValue(typeIDs["OSError"])})
		if err != nil {
			return nil, err
		}
		r.hold(bases)
		for _, name := range []string{"herror", "gaierror"} {
			c, err := r.goClassBases("socket", name, bases, nil)
			if err != nil {
				return nil, err
			}
			r.hold(c)
			r.forever(c)
			r.hostClasses["_socket."+name] = c
			out = append(out, moduleConst{name, c})
		}
		for k, v := range socketConsts {
			out = append(out, moduleConst{k, Int(v)})
		}
		for k, v := range socketStrConsts {
			s, err := r.newStr(v)
			if err != nil {
				return nil, err
			}
			r.hold(s)
			out = append(out, moduleConst{k, s})
		}
		return out, nil
	}
}

// inetPton4 is glibc's inet_pton4: four decimal octets, no leading zeros.
func inetPton4(s string) ([4]byte, bool) {
	var out [4]byte
	parts := strings.Split(s, ".")
	if len(parts) != 4 {
		return out, false
	}
	for i, p := range parts {
		if p == "" || len(p) > 3 || len(p) > 1 && p[0] == '0' {
			return out, false
		}
		n := 0
		for _, c := range []byte(p) {
			if c < '0' || c > '9' {
				return out, false
			}
			n = n*10 + int(c-'0')
		}
		if n > 255 {
			return out, false
		}
		out[i] = byte(n)
	}
	return out, true
}

// inetPton6 is inet_pton6: hex groups, one "::", an optional dotted IPv4 tail, no zone.
func inetPton6(s string) ([16]byte, bool) {
	if strings.Contains(s, "%") || !strings.Contains(s, ":") {
		return [16]byte{}, false
	}
	ip, err := netip.ParseAddr(s)
	if err != nil || !ip.Is6() {
		return [16]byte{}, false
	}
	return ip.As16(), true
}
