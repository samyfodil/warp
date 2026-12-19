package net

import (
	"errors"
	"net/netip"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
	"golang.org/x/net/idna"
)

// internalBinding('cares_wrap') (src/cares_wrap.cc): getaddrinfo and getnameinfo on the host's
// resolver, run off the loop as libuv's thread pool runs them, and the address helpers.

// node's DNS_ORDER values.
const (
	dnsOrderVerbatim = iota
	dnsOrderIPv4First
	dnsOrderIPv6First
)

// caresBinding is the binding in cares_wrap.cc's order: the functions, the constants, the request
// classes, ChannelWrap.
func caresBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, f := range []namedFunc{
		{"getaddrinfo", func(call js.FunctionCall) (js.Value, error) { return getaddrinfo(r, call) }},
		{"getnameinfo", func(call js.FunctionCall) (js.Value, error) { return getnameinfo(r, call) }},
		{"canonicalizeIP", func(call js.FunctionCall) (js.Value, error) {
			a, err := netip.ParseAddr(call.Argument(0).String())
			if err != nil || a.Zone() != "" {
				return js.Value{}, nil
			}
			return r.ToValue(a.String())
		}},
		{"convertIpv6StringToBuffer", func(call js.FunctionCall) (js.Value, error) {
			a, err := netip.ParseAddr(call.Argument(0).String())
			if err != nil || !a.Is6() || a.Zone() != "" {
				return js.Value{}, nerrors.Throw(r.NewError("Error", "Invalid IPv6 address"))
			}
			b := a.As16()
			return buffer.WrapBytes(r, b[:])
		}},
		{"strerror", func(call js.FunctionCall) (js.Value, error) { return aresStrerrorJS(r, call) }},
	} {
		if err := goutil.SetFunc(r, o, f.name, f.fn); err != nil {
			return js.Value{}, err
		}
	}
	for _, c := range []struct {
		k string
		v int
	}{{"AF_INET", afInet}, {"AF_INET6", afInet6}, {"AF_UNSPEC", afUnspec},
		{"AI_ADDRCONFIG", hostos.AIAddrconfig}, {"AI_ALL", hostos.AIAll}, {"AI_V4MAPPED", hostos.AIV4mapped},
		{"DNS_ORDER_VERBATIM", dnsOrderVerbatim}, {"DNS_ORDER_IPV4_FIRST", dnsOrderIPv4First},
		{"DNS_ORDER_IPV6_FIRST", dnsOrderIPv6First}} {
		if err := o.Set(c.k, c.v); err != nil {
			return js.Value{}, err
		}
	}
	asyncProto, err := streambase.AsyncWrapPrototype(r)
	if err != nil {
		return js.Value{}, err
	}
	for _, name := range []string{"GetAddrInfoReqWrap", "GetNameInfoReqWrap", "QueryReqWrap"} {
		c, err := r.NewAPIConstructor(name, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
		if err != nil {
			return js.Value{}, err
		}
		p, err := c.Get("prototype")
		if err != nil {
			return js.Value{}, err
		}
		if err := p.SetPrototype(asyncProto); err != nil {
			return js.Value{}, err
		}
		if err := o.Set(name, c); err != nil {
			return js.Value{}, err
		}
	}
	return o, caresChannel(r, o)
}

// gaiCode is uv__getaddrinfo_translate_error: a GaiError as libuv's UV_EAI_* number.
func gaiCode(err error) int {
	var g *hostos.GaiError
	if errors.As(err, &g) {
		if name := hostos.GaiName(g.Code); name == "EAI_SYSTEM" && g.Errno != nil {
			return streambase.UVCode(g.Errno)
		} else if name != "" {
			if n, ok := builtin.UVErrno(name); ok {
				return n
			}
		}
	}
	return streambase.UVCode(err)
}

// getaddrinfo is GetAddrInfo: the host's getaddrinfo(3) for the hostname (IDNA ASCII) on a worker,
// and req.oncomplete(status, addresses) in the request's scope, the addresses in the order asked.
func getaddrinfo(r *js.Runtime, call js.FunctionCall) (js.Value, error) {
	loop := eventloop.Get(r)
	if loop == nil {
		return js.Value{}, nerrors.Throw(r.NewError("Error", "getaddrinfo needs an event loop"))
	}
	n := r.Host().Net
	if n == nil {
		return r.ToValue(streambase.UVErr("ENOSYS"))
	}
	req := call.Argument(0)
	host := call.Argument(1).String()
	if ascii, err := idna.Lookup.ToASCII(host); err == nil {
		host = ascii
	} else {
		host = ""
	}
	famArg, err := call.Argument(2).ToInteger()
	if err != nil {
		return js.Value{}, err
	}
	family := afUnspec
	switch famArg {
	case 4:
		family = afInet
	case 6:
		family = afInet6
	}
	flags := 0
	if call.Argument(3).IsNumber() {
		f, err := call.Argument(3).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		flags = int(f)
	}
	order, err := call.Argument(4).ToInteger()
	if err != nil {
		return js.Value{}, err
	}
	w, err := loop.NewAsyncWrap(req, eventloop.Provider("GETADDRINFOREQWRAP"))
	if err != nil {
		return js.Value{}, err
	}
	var res []hostos.AddrInfo
	var gerr error
	untrack := loop.TrackRequestWrap(w)
	loop.RunAsyncErr(func() {
		res, gerr = n.GetAddrInfo(&host, nil, hostos.AddrInfo{Family: family, Socktype: sockStream, Flags: flags})
	}, func(r *js.Runtime) error {
		defer untrack()
		status := 0
		var addrs js.Value
		if gerr != nil {
			status = gaiCode(gerr)
		} else {
			var list []any
			add := func(want4, want6 bool) {
				for _, ai := range res {
					switch a := ai.Addr.(type) {
					case *hostos.SockaddrInet4:
						if want4 {
							list = append(list, netip.AddrFrom4(a.Addr).String())
						}
					case *hostos.SockaddrInet6:
						if want6 {
							list = append(list, netip.AddrFrom16(a.Addr).String())
						}
					}
				}
			}
			switch order {
			case dnsOrderIPv4First:
				add(true, false)
				add(false, true)
			case dnsOrderIPv6First:
				add(false, true)
				add(true, false)
			default:
				add(true, true)
			}
			if len(list) == 0 {
				status, _ = builtin.UVErrno("EAI_NODATA")
			}
			var err error
			if addrs, err = r.ToValue(list); err != nil {
				return err
			}
		}
		cb, err := req.Get("oncomplete")
		if err != nil {
			return err
		}
		if cb.IsFunction() {
			sv, err := r.ToValue(status)
			if err != nil {
				return err
			}
			if status != 0 {
				addrs = js.Value{}
			}
			if _, err := loop.MakeCallback(w, req, cb, sv, addrs); err != nil {
				return err
			}
		}
		return loop.EmitDestroy(w.ID)
	})
	return r.ToValue(0)
}

// getnameinfo is GetNameInfo: the host's getnameinfo(3) for ip and port on a worker, and
// req.oncomplete(status, hostname, service).
func getnameinfo(r *js.Runtime, call js.FunctionCall) (js.Value, error) {
	loop := eventloop.Get(r)
	if loop == nil {
		return js.Value{}, nerrors.Throw(r.NewError("Error", "getnameinfo needs an event loop"))
	}
	n := r.Host().Net
	if n == nil {
		return r.ToValue(streambase.UVErr("ENOSYS"))
	}
	req := call.Argument(0)
	port, err := call.Argument(2).ToInteger()
	if err != nil {
		return js.Value{}, err
	}
	ip := call.Argument(1).String()
	sa, perr := parseAddr(r, afInet, ip, int(port))
	if perr != nil {
		if sa, perr = parseAddr(r, afInet6, ip, int(port)); perr != nil {
			return r.ToValue(streambase.UVErr("EINVAL"))
		}
	}
	w, err := loop.NewAsyncWrap(req, eventloop.Provider("GETNAMEINFOREQWRAP"))
	if err != nil {
		return js.Value{}, err
	}
	var hostname, service string
	var gerr error
	loop.RunAsyncErr(func() {
		hostname, service, gerr = n.GetNameInfo(sa, hostos.NINamereqd)
	}, func(r *js.Runtime) error {
		status := 0
		args := []js.Value{{}, {}}
		if gerr != nil {
			status = gaiCode(gerr)
		} else {
			h, err := r.ToValue(hostname)
			if err != nil {
				return err
			}
			s, err := r.ToValue(service)
			if err != nil {
				return err
			}
			args = []js.Value{h, s}
		}
		cb, err := req.Get("oncomplete")
		if err != nil {
			return err
		}
		if cb.IsFunction() {
			sv, err := r.ToValue(status)
			if err != nil {
				return err
			}
			if _, err := loop.MakeCallback(w, req, cb, append([]js.Value{sv}, args...)...); err != nil {
				return err
			}
		}
		return loop.EmitDestroy(w.ID)
	})
	return r.ToValue(0)
}
