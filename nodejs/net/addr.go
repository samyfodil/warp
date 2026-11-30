package net

import (
	"errors"
	"net/netip"
	"strconv"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
)

var errBadAddr = errors.New("invalid address")

// parseAddr is uv_ip4_addr / uv_ip6_addr: ip (an IPv6 one may name its zone, "fe80::1%eth0", by
// interface name or index) and port as the socket address of family.
func parseAddr(r *js.Runtime, family int, ip string, port int) (hostos.Sockaddr, error) {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return nil, errBadAddr
	}
	switch family {
	case afInet:
		if !a.Is4() {
			return nil, errBadAddr
		}
		return &hostos.SockaddrInet4{Port: port, Addr: a.As4()}, nil
	case afInet6:
		if !a.Is6() {
			return nil, errBadAddr
		}
		sa := &hostos.SockaddrInet6{Port: port, Addr: a.As16()}
		if z := a.Zone(); z != "" {
			if n, err := strconv.Atoi(z); err == nil {
				sa.ScopeID = uint32(n)
			} else if net := r.Host().Net; net != nil {
				ifs, err := net.Interfaces()
				if err == nil {
					for _, i := range ifs {
						if i.Name == z {
							sa.ScopeID = uint32(i.Index)
						}
					}
				}
			}
		}
		return sa, nil
	}
	return nil, errBadAddr
}

// addressToJS is AddressToJS (src/tcp_wrap.cc): address, family ("IPv4", "IPv6") and port on info;
// a link-local IPv6 address names its interface.
func addressToJS(r *js.Runtime, net hostos.Net, sa hostos.Sockaddr, info js.Value) error {
	var address, family string
	var port int
	switch a := sa.(type) {
	case *hostos.SockaddrInet4:
		address, family, port = netip.AddrFrom4(a.Addr).String(), "IPv4", a.Port
	case *hostos.SockaddrInet6:
		ip := netip.AddrFrom16(a.Addr)
		address, family, port = ip.String(), "IPv6", a.Port
		if ip.IsLinkLocalUnicast() && a.ScopeID > 0 {
			name := strconv.Itoa(int(a.ScopeID))
			if ifs, err := net.Interfaces(); err == nil {
				for _, i := range ifs {
					if i.Index == int(a.ScopeID) {
						name = i.Name
					}
				}
			}
			address += "%" + name
		}
	default:
		return nil
	}
	if err := info.Set("address", address); err != nil {
		return err
	}
	if err := info.Set("family", family); err != nil {
		return err
	}
	return info.Set("port", port)
}
