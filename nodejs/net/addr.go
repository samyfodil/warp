package net

import (
	"errors"
	"net/netip"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
)

var errBadAddr = errors.New("invalid address")

// parseAddr is uv_ip4_addr / uv_ip6_addr: ip, read up to a NUL as C reads it, and port as the socket
// address of family. An IPv6 address may name its zone after a '%' ("fe80::1%eth0"), by interface
// name or index; a zone no interface has is scope 0.
func parseAddr(r *js.Runtime, family int, ip string, port int) (hostos.Sockaddr, error) {
	if i := strings.IndexByte(ip, 0); i >= 0 {
		ip = ip[:i]
	}
	switch family {
	case afInet:
		a, err := netip.ParseAddr(ip)
		if err != nil || !a.Is4() {
			return nil, errBadAddr
		}
		return &hostos.SockaddrInet4{Port: port, Addr: a.As4()}, nil
	case afInet6:
		ip, zone, zoned := strings.Cut(ip, "%")
		if zoned && len(ip) > 39 {
			ip = ip[:39]
		}
		a, err := netip.ParseAddr(ip)
		if err != nil || !a.Is6() {
			return nil, errBadAddr
		}
		sa := &hostos.SockaddrInet6{Port: port, Addr: a.As16()}
		if zone != "" {
			if n, err := strconv.Atoi(zone); err == nil {
				sa.ScopeID = uint32(n)
			} else if net := r.Host().Net; net != nil {
				ifs, err := net.Interfaces()
				if err == nil {
					for _, i := range ifs {
						if i.Name == zone {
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

// ipString is uv_inet_ntop: an IPv4 address (4 bytes) dotted; an IPv6 one in hex words, its first
// longest run of two or more zero words as "::", and its last 32 bits dotted after 96 zero bits or
// the IPv4-mapped prefix.
func ipString(ip []byte) string {
	if len(ip) == 4 {
		return netip.AddrFrom4([4]byte(ip)).String()
	}
	var words [8]int
	for i := range words {
		words[i] = int(ip[2*i])<<8 | int(ip[2*i+1])
	}
	base, n := -1, 0
	for i := 0; i < len(words); {
		j := i
		for j < len(words) && words[j] == 0 {
			j++
		}
		if j-i > n {
			base, n = i, j-i
		}
		i = j + 1
	}
	if n < 2 {
		base = -1
	}
	var b strings.Builder
	for i := 0; i < len(words); i++ {
		if base >= 0 && i >= base && i < base+n {
			if i == base {
				b.WriteByte(':')
			}
			continue
		}
		if i != 0 {
			b.WriteByte(':')
		}
		if i == 6 && base == 0 && (n == 6 || n == 5 && words[5] == 0xffff) {
			b.WriteString(netip.AddrFrom4([4]byte(ip[12:])).String())
			return b.String()
		}
		b.WriteString(strconv.FormatInt(int64(words[i]), 16))
	}
	if base >= 0 && base+n == len(words) {
		b.WriteByte(':')
	}
	return b.String()
}

// addressToJS is AddressToJS (src/tcp_wrap.cc): address, family ("IPv4", "IPv6") and port on info;
// a link-local IPv6 address names its interface.
func addressToJS(r *js.Runtime, net hostos.Net, sa hostos.Sockaddr, info js.Value) error {
	var address, family string
	var port int
	switch a := sa.(type) {
	case *hostos.SockaddrInet4:
		address, family, port = ipString(a.Addr[:]), "IPv4", a.Port
	case *hostos.SockaddrInet6:
		address, family, port = ipString(a.Addr[:]), "IPv6", a.Port
		if netip.AddrFrom16(a.Addr).IsLinkLocalUnicast() && a.ScopeID > 0 {
			name := strconv.Itoa(int(a.ScopeID))
			if net != nil {
				if ifs, err := net.Interfaces(); err == nil {
					for _, i := range ifs {
						if i.Index == int(a.ScopeID) {
							name = i.Name
						}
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
