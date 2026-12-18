package net

import (
	"errors"
	"net/netip"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
)

// internalBinding('udp_wrap'): UDPWrap (src/udp_wrap.cc) over libuv's uv_udp_t, on a datagram
// socket of the host's. The socket is made when the handle binds, or binds itself to the
// wildcard address on its first send or connect; a received datagram goes to onmessage with its
// sender, and a send is tried at once and queued for the poller when the socket is full.

// uv_udp_flags (uv.h).
const (
	udpIPv6Only  = 1
	udpReuseAddr = 4
	udpReusePort = 64
)

type udp struct {
	*streambase.Stream
	net       hostos.Net
	family    int
	receiving bool
	sends     []*udpSend
}

type udpSend struct {
	obj      js.Value
	wrap     *eventloop.AsyncWrap
	data     []byte
	to       hostos.Sockaddr
	size     int
	callback bool
}

func udpOf(r *js.Runtime, v js.Value) (*udp, error) {
	if st, ok := streambase.Of(r, v); ok {
		if u, ok := st.Ext.(*udp); ok {
			return u, nil
		}
	}
	return nil, nerrors.Throw(r.NewError("TypeError", "Illegal invocation"))
}

func udpBinding(r *js.Runtime) (js.Value, error) {
	host := r.Host()
	if host.Net == nil {
		return js.Value{}, nerrors.Throw(r.NewError("Error", "the host has no network"))
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	handleProto, err := streambase.HandlePrototype(r)
	if err != nil {
		return js.Value{}, err
	}
	asyncProto, err := streambase.AsyncWrapPrototype(r)
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := r.NewScopedConstructor("UDP", func(call js.FunctionCall) (js.Value, error) {
		st, err := streambase.New(r, call.This, eventloop.Provider("UDPWRAP"))
		if err != nil {
			return js.Value{}, err
		}
		u := &udp{Stream: st, net: host.Net}
		st.Ext = u
		st.Hooks = streambase.Hooks{
			WantRead:  func() bool { return u.receiving },
			Readable:  u.recv,
			WantWrite: func() bool { return len(u.sends) > 0 },
			Writable:  u.flush,
		}
		return js.Value{}, nil
	})
	if err != nil {
		return js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := goutil.DropConstructor(proto); err != nil {
		return js.Value{}, err
	}
	if err := proto.SetPrototype(handleProto); err != nil {
		return js.Value{}, err
	}
	method := func(f func(u *udp, call js.FunctionCall) (js.Value, error)) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			u, err := udpOf(r, call.This)
			if err != nil {
				return r.ToValue(streambase.UVErr("EBADF"))
			}
			return f(u, call)
		}
	}
	code := func(err error) (js.Value, error) { return r.ToValue(errCode(err)) }
	fns := map[string]js.Func{
		"open": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			fd, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			if err := u.openFd(r, int(fd)); err != nil {
				return code(err)
			}
			return r.ToValue(0)
		}),
		"bind":  method(func(u *udp, call js.FunctionCall) (js.Value, error) { return u.bind(r, call, afInet) }),
		"bind6": method(func(u *udp, call js.FunctionCall) (js.Value, error) { return u.bind(r, call, afInet6) }),
		"connect": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			return u.connect(r, call, afInet)
		}),
		"connect6": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			return u.connect(r, call, afInet6)
		}),
		"disconnect": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			if u.Fd() < 0 {
				return r.ToValue(streambase.UVErr("ENOTCONN"))
			}
			err := u.net.Connect(u.Fd(), unspecAddr())
			if err != nil && !errors.Is(err, syscall.EAFNOSUPPORT) {
				return code(err)
			}
			return r.ToValue(0)
		}),
		"send":  method(func(u *udp, call js.FunctionCall) (js.Value, error) { return u.send(r, call, afInet) }),
		"send6": method(func(u *udp, call js.FunctionCall) (js.Value, error) { return u.send(r, call, afInet6) }),
		"recvStart": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			if err := u.socket(afInet, true); err != nil {
				return code(err)
			}
			if u.receiving {
				return r.ToValue(streambase.UVErr("EALREADY"))
			}
			u.receiving = true
			u.Activate()
			return code(u.Arm())
		}),
		"recvStop": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			u.receiving = false
			return code(u.Arm())
		}),
		"getsockname": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			return u.sockName(r, call.Argument(0), u.net.Getsockname)
		}),
		"getpeername": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			return u.sockName(r, call.Argument(0), u.net.Getpeername)
		}),
		"addMembership": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			return code(u.membership(r, call.Argument(0), call.Argument(1), true))
		}),
		"dropMembership": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			return code(u.membership(r, call.Argument(0), call.Argument(1), false))
		}),
		"addSourceSpecificMembership": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			return code(u.sourceMembership(r, call.Argument(0), call.Argument(1), call.Argument(2), true))
		}),
		"dropSourceSpecificMembership": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			return code(u.sourceMembership(r, call.Argument(0), call.Argument(1), call.Argument(2), false))
		}),
		"setMulticastInterface": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			return code(u.multicastInterface(r, call.Argument(0).String()))
		}),
		"setMulticastTTL": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			n, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			if n < -1 || n > 255 {
				return r.ToValue(streambase.UVErr("EINVAL"))
			}
			return code(u.ipOpt(ipMulticastTTL, ipv6MulticastHops, int(n)))
		}),
		"setMulticastLoopback": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			n, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			return code(u.ipOpt(ipMulticastLoop, ipv6MulticastLoop, int(n)))
		}),
		"setBroadcast": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			n, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			if err := u.socket(afInet, true); err != nil {
				return code(err)
			}
			return code(setBroadcast(u.net, u.Fd(), n != 0))
		}),
		"setTTL": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			n, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			if n < 1 || n > 255 {
				return r.ToValue(streambase.UVErr("EINVAL"))
			}
			return code(u.ipOpt(ipTTL, ipv6UnicastHops, int(n)))
		}),
		"bufferSize": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			recv := call.Argument(1).ToBoolean()
			name := "uv_send_buffer_size"
			if recv {
				name = "uv_recv_buffer_size"
			}
			size, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			fail := func(code string) (js.Value, error) {
				ctx := call.Argument(2)
				_, errno, msg := builtin.UVError(uvError(code))
				for _, kv := range []struct {
					k string
					v any
				}{{"errno", errno}, {"code", code}, {"message", msg}, {"syscall", name}} {
					if err := ctx.Set(kv.k, kv.v); err != nil {
						return js.Value{}, err
					}
				}
				return js.Value{}, nil
			}
			if size < 0 || size > 1<<31-1 {
				return fail("EINVAL")
			}
			if u.Fd() < 0 {
				return fail("EBADF")
			}
			n, err := bufferSize(u.net, u.Fd(), recv, int(size))
			if err != nil {
				c, _, _ := builtin.UVError(err)
				return fail(c)
			}
			return r.ToValue(n)
		}),
		"getSendQueueSize": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			n := 0
			for _, s := range u.sends {
				n += len(s.data)
			}
			return r.ToValue(n)
		}),
		"getSendQueueCount": method(func(u *udp, call js.FunctionCall) (js.Value, error) {
			return r.ToValue(len(u.sends))
		}),
	}
	fdGetter, err := r.NewScopedFunction("get fd", func(call js.FunctionCall) (js.Value, error) {
		u, err := udpOf(r, call.This)
		if err != nil {
			return r.ToValue(-1)
		}
		return r.ToValue(u.Fd())
	})
	if err != nil {
		return js.Value{}, err
	}
	if err := proto.DefineAccessorProperty("fd", fdGetter, js.Value{}, false, true); err != nil {
		return js.Value{}, err
	}
	// udp_wrap.cc's order: the fd accessor, then these.
	for _, name := range []string{"recvStart", "recvStop", "open", "bind", "connect", "send", "bind6", "connect6",
		"send6", "disconnect", "getpeername", "getsockname", "addMembership", "dropMembership",
		"addSourceSpecificMembership", "dropSourceSpecificMembership", "setMulticastInterface", "setMulticastTTL",
		"setMulticastLoopback", "setBroadcast", "setTTL", "bufferSize", "getSendQueueSize", "getSendQueueCount"} {
		if err := goutil.SetScopedFunc(r, proto, name, fns[name]); err != nil {
			return js.Value{}, err
		}
	}
	if err := goutil.ConstructorLast(proto, ctor); err != nil {
		return js.Value{}, err
	}
	r.SetData(udpCtorKey{}, ctor)
	if err := o.Set("UDP", ctor); err != nil {
		return js.Value{}, err
	}
	sendCtor, err := r.NewScopedConstructor("SendWrap", func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	if err != nil {
		return js.Value{}, err
	}
	sp, err := sendCtor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := sp.SetPrototype(asyncProto); err != nil {
		return js.Value{}, err
	}
	if err := o.Set("SendWrap", sendCtor); err != nil {
		return js.Value{}, err
	}
	consts, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, c := range []struct {
		k string
		v int
	}{{"UV_UDP_IPV6ONLY", udpIPv6Only}, {"UV_UDP_REUSEADDR", udpReuseAddr}, {"UV_UDP_REUSEPORT", udpReusePort}} {
		if err := consts.Set(c.k, c.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, o.Set("constants", consts)
}

func uvError(code string) error {
	n, _ := builtin.UVErrno(code)
	return syscall.Errno(-n)
}

// socket makes the handle's socket of family when it has none; bindAny binds it to the wildcard
// address as libuv's uv__udp_maybe_deferred_bind does before a send, a connect or receiving.
func (u *udp) socket(family int, bindAny bool) error {
	if u.Fd() >= 0 {
		return nil
	}
	fd, err := u.net.Socket(family, sockDgram, 0)
	if err != nil {
		return err
	}
	u.Open(fd)
	u.family = family
	if !bindAny {
		return nil
	}
	var sa hostos.Sockaddr = &hostos.SockaddrInet4{}
	if family == afInet6 {
		sa = &hostos.SockaddrInet6{}
	}
	return u.net.Bind(fd, sa)
}

func (u *udp) bind(r *js.Runtime, call js.FunctionCall, family int) (js.Value, error) {
	port, err := call.Argument(1).ToInteger()
	if err != nil {
		return js.Value{}, err
	}
	flags, err := call.Argument(2).ToInteger()
	if err != nil {
		return js.Value{}, err
	}
	sa, perr := parseAddr(r, family, call.Argument(0).String(), int(port))
	if perr != nil {
		return r.ToValue(streambase.UVErr("EINVAL"))
	}
	if u.Fd() >= 0 && u.family != family {
		return r.ToValue(streambase.UVErr("EINVAL"))
	}
	if err := u.socket(family, false); err != nil {
		return r.ToValue(streambase.UVCode(err))
	}
	if flags&udpReuseAddr != 0 {
		if err := setUDPReuseAddr(u.net, u.Fd()); err != nil {
			return r.ToValue(streambase.UVCode(err))
		}
	}
	if flags&udpReusePort != 0 {
		if err := setReusePort(u.net, u.Fd()); err != nil {
			return r.ToValue(streambase.UVCode(err))
		}
	}
	if family == afInet6 {
		if err := setV6Only(u.net, u.Fd(), flags&udpIPv6Only != 0); err != nil {
			return r.ToValue(streambase.UVCode(err))
		}
	}
	if err := u.net.Bind(u.Fd(), sa); err != nil {
		return r.ToValue(streambase.UVCode(err))
	}
	return r.ToValue(0)
}

func (u *udp) connect(r *js.Runtime, call js.FunctionCall, family int) (js.Value, error) {
	port, err := call.Argument(1).ToInteger()
	if err != nil {
		return js.Value{}, err
	}
	sa, perr := parseAddr(r, family, call.Argument(0).String(), int(port))
	if perr != nil {
		return r.ToValue(streambase.UVErr("EINVAL"))
	}
	if err := u.socket(family, true); err != nil {
		return r.ToValue(streambase.UVCode(err))
	}
	return r.ToValue(errCode(u.net.Connect(u.Fd(), sa)))
}

// send is UDPWrap::DoSend: send(req, chunks, count[, port, address], hasCallback). A datagram the
// socket takes at once returns its size + 1; one it does not is queued and completes into
// req.oncomplete(status, size) when it asked for a callback.
func (u *udp) send(r *js.Runtime, call js.FunctionCall, family int) (js.Value, error) {
	req, chunks := call.Argument(0), call.Argument(1)
	count, err := call.Argument(2).ToInteger()
	if err != nil {
		return js.Value{}, err
	}
	sendto := len(call.Arguments) == 6
	var to hostos.Sockaddr
	hasCallback := call.Argument(3).ToBoolean()
	if sendto {
		port, err := call.Argument(3).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		if to, err = parseAddr(r, family, call.Argument(4).String(), int(port)); err != nil {
			return r.ToValue(streambase.UVErr("EINVAL"))
		}
		hasCallback = call.Argument(5).ToBoolean()
	}
	if u.Closing() {
		return r.ToValue(streambase.UVErr("EBADF"))
	}
	var data []byte
	for i := int64(0); i < count; i++ {
		c, err := chunks.Get(itoa(int(i)))
		if err != nil {
			return js.Value{}, err
		}
		data = append(data, buffer.Bytes(r, c)...)
	}
	if err := u.socket(family, true); err != nil {
		return r.ToValue(streambase.UVCode(err))
	}
	if len(u.sends) == 0 {
		_, err := u.net.Sendto(u.Fd(), data, 0, to)
		switch {
		case err == nil:
			return r.ToValue(len(data) + 1)
		case !hostos.WouldBlock(err):
			return r.ToValue(streambase.UVCode(err))
		}
	}
	var w *eventloop.AsyncWrap
	if err := u.Loop.WithDefaultTrigger(u.Wrap.ID, func() error {
		var err error
		w, err = u.Loop.NewAsyncWrap(req, eventloop.Provider("UDPSENDWRAP"))
		return err
	}); err != nil {
		return js.Value{}, err
	}
	u.sends = append(u.sends, &udpSend{obj: req.Keep(), wrap: w, data: data, to: to, size: len(data), callback: hasCallback})
	u.Activate()
	return r.ToValue(errCode(u.Arm()))
}

func (u *udp) flush() error {
	for len(u.sends) > 0 && !u.Closing() {
		s := u.sends[0]
		_, err := u.net.Sendto(u.Fd(), s.data, 0, s.to)
		if hostos.WouldBlock(err) {
			return nil
		}
		u.sends = u.sends[1:]
		if s.callback {
			cb, gerr := s.obj.Get("oncomplete")
			if gerr != nil {
				return gerr
			}
			if cb.IsFunction() {
				status, verr := u.R.ToValue(errCode(err))
				if verr != nil {
					return verr
				}
				size, verr := u.R.ToValue(s.size)
				if verr != nil {
					return verr
				}
				if _, err := u.Loop.MakeCallback(s.wrap, s.obj, cb, status, size); err != nil {
					return err
				}
			}
		}
		if err := u.Loop.EmitDestroy(s.wrap.ID); err != nil {
			return err
		}
	}
	return nil
}

// recv is uv__udp_recvmsg: up to 32 datagrams, each to onmessage(nread, handle, buffer, rinfo); an
// error to onmessage(error, handle).
func (u *udp) recv() error {
	r := u.R
	bp := streambase.ReadBuf()
	defer streambase.PutReadBuf(bp)
	for count := 0; count < 32 && u.receiving && !u.Closing(); count++ {
		n, from, err := u.net.Recvfrom(u.Fd(), bp[:], 0)
		if err != nil {
			if hostos.WouldBlock(err) || errors.Is(err, syscall.EINTR) {
				return nil
			}
			return u.onMessage(streambase.UVCode(err), js.Value{}, js.Value{})
		}
		b, err := buffer.New(r, bp[:n])
		if err != nil {
			return err
		}
		rinfo, err := r.NewObject()
		if err != nil {
			return err
		}
		if err := addressToJS(r, u.net, from, rinfo); err != nil {
			return err
		}
		if err := u.onMessage(n, b, rinfo); err != nil {
			return err
		}
	}
	return nil
}

func (u *udp) onMessage(nread int, buf, rinfo js.Value) error {
	cb, err := u.Object().Get("onmessage")
	if err != nil {
		return err
	}
	if !cb.IsFunction() {
		return nil
	}
	n, err := u.R.ToValue(nread)
	if err != nil {
		return err
	}
	_, err = u.Loop.MakeCallback(u.Wrap, u.Object(), cb, n, u.Object(), buf, rinfo)
	return err
}

func (u *udp) sockName(r *js.Runtime, out js.Value, get func(int) (hostos.Sockaddr, error)) (js.Value, error) {
	if u.Fd() < 0 {
		return r.ToValue(streambase.UVErr("EBADF"))
	}
	sa, err := get(u.Fd())
	if err != nil {
		return r.ToValue(streambase.UVCode(err))
	}
	if err := addressToJS(r, u.net, sa, out); err != nil {
		return js.Value{}, err
	}
	return r.ToValue(0)
}

// ipOpt is uv__setsockopt: opt4 at IPPROTO_IP on an IPv4 socket, opt6 at IPPROTO_IPV6 on an IPv6
// one, an int either way.
func (u *udp) ipOpt(opt4, opt6, v int) error {
	if err := u.socket(afInet, true); err != nil {
		return err
	}
	if u.family == afInet6 {
		return u.net.Setsockopt(u.Fd(), ipprotoIPv6, opt6, intOpt(v), 0)
	}
	return u.net.Setsockopt(u.Fd(), ipprotoIP, opt4, intOpt(v), 0)
}

func optString(v js.Value) (string, bool) {
	if v.IsNullish() {
		return "", false
	}
	return v.String(), true
}

// membership is uv_udp_set_membership: an IPv4 group joins through IP_ADD_MEMBERSHIP on the
// interface address given, an IPv6 one through IPV6_JOIN_GROUP on the interface its scope names.
func (u *udp) membership(r *js.Runtime, group, iface js.Value, join bool) error {
	g, err := netip.ParseAddr(group.String())
	if err != nil {
		return syscall.EINVAL
	}
	ifs, hasIface := optString(iface)
	if g.Is4() {
		if err := u.socket(afInet, true); err != nil {
			return err
		}
		var local [4]byte
		if hasIface {
			a, err := netip.ParseAddr(ifs)
			if err != nil || !a.Is4() {
				return syscall.EINVAL
			}
			local = a.As4()
		}
		return setMembership4(u.net, u.Fd(), g.As4(), local, join)
	}
	if err := u.socket(afInet6, true); err != nil {
		return err
	}
	index := 0
	if hasIface {
		sa, err := parseAddr(r, afInet6, ifs, 0)
		if err != nil {
			return syscall.EINVAL
		}
		index = int(sa.(*hostos.SockaddrInet6).ScopeID)
	}
	return setMembership6(u.net, u.Fd(), g.As16(), index, join)
}

func (u *udp) sourceMembership(r *js.Runtime, source, group, iface js.Value, join bool) error {
	src, err := netip.ParseAddr(source.String())
	if err != nil {
		return syscall.EINVAL
	}
	g, err := netip.ParseAddr(group.String())
	if err != nil || g.Is4() != src.Is4() {
		return syscall.EINVAL
	}
	ifs, hasIface := optString(iface)
	if g.Is4() {
		if err := u.socket(afInet, true); err != nil {
			return err
		}
		var local [4]byte
		if hasIface {
			a, err := netip.ParseAddr(ifs)
			if err != nil || !a.Is4() {
				return syscall.EINVAL
			}
			local = a.As4()
		}
		return setSourceMembership4(u.net, u.Fd(), g.As4(), local, src.As4(), join)
	}
	if err := u.socket(afInet6, true); err != nil {
		return err
	}
	index := 0
	if hasIface {
		sa, err := parseAddr(r, afInet6, ifs, 0)
		if err != nil {
			return syscall.EINVAL
		}
		index = int(sa.(*hostos.SockaddrInet6).ScopeID)
	}
	return setSourceMembership6(u.net, u.Fd(), g.As16(), src.As16(), index, join)
}

// multicastInterface is uv_udp_set_multicast_interface.
func (u *udp) multicastInterface(r *js.Runtime, iface string) error {
	if err := u.socket(afInet, true); err != nil {
		return err
	}
	if u.family == afInet6 {
		index := 0
		if iface != "" {
			sa, err := parseAddr(r, afInet6, iface, 0)
			if err != nil {
				return syscall.EINVAL
			}
			index = int(sa.(*hostos.SockaddrInet6).ScopeID)
		}
		return u.net.Setsockopt(u.Fd(), ipprotoIPv6, ipv6MulticastIf, intOpt(index), 0)
	}
	var a [4]byte
	if iface != "" {
		ip, err := netip.ParseAddr(iface)
		if err != nil || !ip.Is4() {
			return syscall.EINVAL
		}
		a = ip.As4()
	}
	return u.net.Setsockopt(u.Fd(), ipprotoIP, ipMulticastIf, a[:], 0)
}

// udpCtorKey keys a Runtime's UDP constructor, for the handles an IPC pipe receives.
type udpCtorKey struct{}

// openFd is uv_udp_open: the descriptor, made non-blocking, is the handle's own, of the family its
// address is.
func (u *udp) openFd(r *js.Runtime, fd int) error {
	if err := setNonblock(r, fd); err != nil {
		return err
	}
	u.Open(fd)
	if sa, err := u.net.Getsockname(fd); err == nil {
		if _, ok := sa.(*hostos.SockaddrInet6); ok {
			u.family = afInet6
		} else {
			u.family = afInet
		}
	}
	return nil
}
