//go:build linux || darwin

package hostos

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// getaddrinfo(3) and getnameinfo(3) over Go's resolver, which reads /etc/hosts and
// /etc/resolv.conf as the C library does, shaped as glibc shapes the answer: one entry per socket
// type an address serves, a named service only for the types the services database lists it for,
// the wildcard or loopback addresses for a NULL host.

const (
	aiPassive     = 0x1
	aiCanonname   = 0x2
	aiNumerichost = 0x4
	niDgram       = 0x10
)

func gai(code int) *GaiError { return &GaiError{Code: code, Msg: gaiStrerror[code]} }

// parseInetAton is inet_aton(3): one to four numbers, each decimal, octal (0) or hex (0x), the last
// filling the remaining bytes.
func parseInetAton(s string) ([4]byte, bool) {
	var out [4]byte
	parts := strings.Split(s, ".")
	if len(parts) == 0 || len(parts) > 4 {
		return out, false
	}
	vals := make([]uint64, len(parts))
	for i, p := range parts {
		if p == "" {
			return out, false
		}
		v, err := strconv.ParseUint(p, 0, 32)
		if err != nil || len(p) > 1 && p[0] == '0' && p[1] != 'x' && p[1] != 'X' && strings.ContainsAny(p, "89") {
			return out, false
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
	if rest := 4 - (len(vals) - 1); last >= 1<<(8*uint(rest)) {
		return out, false
	}
	for i := 3; i >= len(vals)-1; i-- {
		out[i] = byte(last)
		last >>= 8
	}
	return out, true
}

// numericHost is a host that names an address itself: an IPv4 address in inet_aton's forms, or an
// IPv6 one with an optional %scope.
func numericHost(host string) (Sockaddr, bool) {
	if a, ok := parseInetAton(host); ok {
		return &SockaddrInet4{Addr: a}, true
	}
	zone := ""
	if i := strings.IndexByte(host, '%'); i >= 0 {
		host, zone = host[:i], host[i+1:]
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.Is6() {
		return nil, false
	}
	a := &SockaddrInet6{Addr: ip.As16()}
	if zone != "" {
		if n, err := strconv.ParseUint(zone, 10, 32); err == nil {
			a.ScopeID = uint32(n)
		} else if ifi, err := net.InterfaceByName(zone); err == nil {
			a.ScopeID = uint32(ifi.Index)
		} else {
			return nil, false
		}
	}
	return a, true
}

func withPort(sa Sockaddr, port int) Sockaddr {
	switch a := sa.(type) {
	case *SockaddrInet4:
		c := *a
		c.Port = port
		return &c
	case *SockaddrInet6:
		c := *a
		c.Port = port
		return &c
	}
	return sa
}

func familyOf(sa Sockaddr) int {
	if _, ok := sa.(*SockaddrInet6); ok {
		return unix.AF_INET6
	}
	return unix.AF_INET
}

func dnsError(err error) *GaiError {
	var de *net.DNSError
	if errors.As(err, &de) {
		switch {
		case de.IsNotFound:
			return gai(eaiNoname)
		case de.IsTemporary || de.IsTimeout:
			return gai(eaiAgain)
		}
	}
	return gai(eaiFail)
}

func (realNet) GetAddrInfo(host, service *string, hints AddrInfo) ([]AddrInfo, error) {
	if host == nil && service == nil {
		return nil, gai(eaiNoname)
	}
	if hints.Flags&^(aiPassive|aiCanonname|aiNumerichost|aiNumericserv|aiAddrconfig|aiV4mapped|aiAll) != 0 {
		return nil, gai(eaiBadflags)
	}
	fam := hints.Family
	if fam != unix.AF_UNSPEC && fam != unix.AF_INET && fam != unix.AF_INET6 {
		return nil, gai(eaiFamily)
	}
	// The socket types an address serves, with their protocols, as glibc lists them.
	type kind struct{ typ, proto int }
	kinds := []kind{{unix.SOCK_STREAM, unix.IPPROTO_TCP}, {unix.SOCK_DGRAM, unix.IPPROTO_UDP}, {unix.SOCK_RAW, 0}}
	switch hints.Socktype {
	case 0:
		if hints.Protocol != 0 {
			var keep []kind
			for _, k := range kinds {
				if k.proto == hints.Protocol || k.typ == unix.SOCK_RAW {
					keep = append(keep, kind{k.typ, hints.Protocol})
				}
			}
			kinds = keep[:1]
		}
	case unix.SOCK_STREAM, unix.SOCK_DGRAM, unix.SOCK_RAW:
		proto := hints.Protocol
		if proto == 0 {
			proto = map[int]int{unix.SOCK_STREAM: unix.IPPROTO_TCP, unix.SOCK_DGRAM: unix.IPPROTO_UDP}[hints.Socktype]
		}
		kinds = []kind{{hints.Socktype, proto}}
	default:
		return nil, gai(eaiSocktype)
	}
	ports := map[int]int{}
	if service != nil {
		if p, err := strconv.ParseUint(*service, 10, 16); err == nil {
			for _, k := range kinds {
				ports[k.typ] = int(p)
			}
		} else if _, err := strconv.Atoi(*service); err == nil {
			return nil, gai(eaiService)
		} else if hints.Flags&aiNumericserv != 0 {
			return nil, gai(eaiNoname)
		} else {
			var keep []kind
			for _, k := range kinds {
				network := map[int]string{unix.SOCK_STREAM: "tcp", unix.SOCK_DGRAM: "udp"}[k.typ]
				if network == "" {
					continue
				}
				if p, err := lookupService(*service, network); err == nil {
					ports[k.typ] = p
					keep = append(keep, k)
				}
			}
			if len(keep) == 0 {
				return nil, gai(eaiService)
			}
			kinds = keep
		}
	}
	var addrs []Sockaddr
	canon := ""
	switch {
	case host == nil:
		v4, v6 := &SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}, &SockaddrInet6{Addr: [16]byte{15: 1}}
		if hints.Flags&aiPassive != 0 {
			addrs = []Sockaddr{&SockaddrInet4{}, &SockaddrInet6{}}
		} else {
			addrs = []Sockaddr{v6, v4}
		}
	default:
		if sa, ok := numericHost(*host); ok {
			addrs = []Sockaddr{sa}
			canon = *host
			break
		}
		if hints.Flags&aiNumerichost != 0 {
			return nil, gai(eaiNoname)
		}
		ips, err := net.DefaultResolver.LookupIPAddr(context.Background(), *host)
		if err != nil {
			return nil, dnsError(err)
		}
		for _, ip := range ips {
			if v4 := ip.IP.To4(); v4 != nil {
				addrs = append(addrs, &SockaddrInet4{Addr: [4]byte(v4)})
			} else if v6 := ip.IP.To16(); v6 != nil {
				a := &SockaddrInet6{Addr: [16]byte(v6)}
				if ip.Zone != "" {
					if ifi, err := net.InterfaceByName(ip.Zone); err == nil {
						a.ScopeID = uint32(ifi.Index)
					}
				}
				addrs = append(addrs, a)
			}
		}
		canon = *host
		if hints.Flags&aiCanonname != 0 {
			if c, err := net.DefaultResolver.LookupCNAME(context.Background(), *host); err == nil {
				canon = strings.TrimSuffix(c, ".")
			}
		}
	}
	var out []AddrInfo
	for _, sa := range addrs {
		f := familyOf(sa)
		if fam != unix.AF_UNSPEC && fam != f {
			continue
		}
		for _, k := range kinds {
			ai := AddrInfo{Family: f, Socktype: k.typ, Protocol: k.proto, Addr: withPort(sa, ports[k.typ])}
			if hints.Flags&aiCanonname != 0 && len(out) == 0 {
				ai.Canonname = canon
			}
			out = append(out, ai)
		}
	}
	if len(out) == 0 {
		if host != nil {
			return nil, gai(eaiAddrfamily)
		}
		return nil, gai(eaiFamily)
	}
	return out, nil
}

func (realNet) GetNameInfo(sa Sockaddr, flags int) (string, string, error) {
	var ip netip.Addr
	var port int
	var scope uint32
	switch a := sa.(type) {
	case *SockaddrInet4:
		ip, port = netip.AddrFrom4(a.Addr), a.Port
	case *SockaddrInet6:
		ip, port, scope = netip.AddrFrom16(a.Addr), a.Port, a.ScopeID
	default:
		return "", "", gai(eaiFamily)
	}
	host := ip.String()
	if flags&niNumerichost == 0 {
		if names, err := net.DefaultResolver.LookupAddr(context.Background(), host); err == nil && len(names) > 0 {
			host = strings.TrimSuffix(names[0], ".")
			if flags&niNofqdn != 0 {
				if i := strings.IndexByte(host, '.'); i > 0 {
					host = host[:i]
				}
			}
		} else if flags&niNamereqd != 0 {
			return "", "", gai(eaiNoname)
		}
	}
	if scope != 0 && host == ip.String() {
		if ifi, err := net.InterfaceByIndex(int(scope)); err == nil && (ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()) {
			host += "%" + ifi.Name
		} else {
			host += "%" + strconv.Itoa(int(scope))
		}
	}
	serv := strconv.Itoa(port)
	if flags&niNumericserv == 0 {
		proto := "tcp"
		if flags&niDgram != 0 {
			proto = "udp"
		}
		if name, err := servByPort(port, proto); err == nil {
			serv = name
		}
	}
	return host, serv, nil
}

// servEntry is a line of the services database.
type servEntry struct {
	name, proto string
	port        int
	aliases     []string
}

func readServices() []servEntry {
	f, err := os.Open("/etc/services")
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []servEntry
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		port, proto, ok := strings.Cut(fields[1], "/")
		n, err := strconv.Atoi(port)
		if !ok || err != nil {
			continue
		}
		out = append(out, servEntry{fields[0], proto, n, fields[2:]})
	}
	return out
}

func lookupService(name, proto string) (int, error) {
	for _, e := range readServices() {
		if proto != "" && e.proto != proto {
			continue
		}
		if e.name == name {
			return e.port, nil
		}
		for _, a := range e.aliases {
			if a == name {
				return e.port, nil
			}
		}
	}
	return 0, errors.New("service not found")
}

func servByPort(port int, proto string) (string, error) {
	for _, e := range readServices() {
		if e.port == port && (proto == "" || e.proto == proto) {
			return e.name, nil
		}
	}
	return "", errors.New("port not found")
}

func (realNet) GetServByName(name, proto string) (int, error) { return lookupService(name, proto) }
func (realNet) GetServByPort(port int, proto string) (string, error) {
	return servByPort(port, proto)
}

func (realNet) GetProtoByName(name string) (int, error) {
	f, err := os.Open("/etc/protocols")
	if err != nil {
		return 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		match := fields[0] == name
		for _, a := range fields[2:] {
			match = match || a == name
		}
		if match {
			return strconv.Atoi(fields[1])
		}
	}
	return 0, errors.New("protocol not found")
}

func (realNet) Interfaces() ([]Interface, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := make([]Interface, len(ifs))
	for i, f := range ifs {
		out[i] = Interface{f.Index, f.Name}
	}
	return out, nil
}
