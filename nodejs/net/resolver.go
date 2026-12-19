package net

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math/rand/v2"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
	"golang.org/x/net/dns/dnsmessage"
)

// cares_wrap's ChannelWrap: a DNS resolver, as node's c-ares channel is one. The servers are the
// host's /etc/resolv.conf until setServers replaces them; a query goes to them in turn over UDP
// sockets of the host's (over TCP when the answer was truncated), each try waiting timeout ms, and
// its answer is shaped as node's c-ares parsers shape it. A query runs on a worker goroutine, as
// c-ares runs beside the loop, and completes into req.oncomplete in the request's scope.

// c-ares status codes (ares.h).
const (
	aresSuccess = iota
	aresENODATA
	aresEFORMERR
	aresESERVFAIL
	aresENOTFOUND
	aresENOTIMP
	aresEREFUSED
	aresEBADQUERY
	aresEBADNAME
	aresEBADFAMILY
	aresEBADRESP
	aresECONNREFUSED
	aresETIMEOUT
	aresEOF
	aresEFILE
	aresENOMEM
	aresEDESTRUCTION
	aresEBADSTR
	aresEBADFLAGS
	aresENONAME
	aresEBADHINTS
	aresENOTINITIALIZED
	aresELOADIPHLPAPI
	aresEADDRGETNETWORKPARAMS
	aresECANCELLED
	aresESERVICE
	aresENOSERVER
)

// dnsESetSrvPending is node's DNS_ESETSRVPENDING: setServers while queries are pending.
const dnsESetSrvPending = -1000

var aresNames = map[int]string{
	aresEADDRGETNETWORKPARAMS: "EADDRGETNETWORKPARAMS", aresEBADFAMILY: "EBADFAMILY", aresEBADFLAGS: "EBADFLAGS",
	aresEBADHINTS: "EBADHINTS", aresEBADNAME: "EBADNAME", aresEBADQUERY: "EBADQUERY", aresEBADRESP: "EBADRESP",
	aresEBADSTR: "EBADSTR", aresECANCELLED: "ECANCELLED", aresECONNREFUSED: "ECONNREFUSED",
	aresEDESTRUCTION: "EDESTRUCTION", aresEFILE: "EFILE", aresEFORMERR: "EFORMERR", aresELOADIPHLPAPI: "ELOADIPHLPAPI",
	aresENODATA: "ENODATA", aresENOMEM: "ENOMEM", aresENONAME: "ENONAME", aresENOTFOUND: "ENOTFOUND",
	aresENOTIMP: "ENOTIMP", aresENOTINITIALIZED: "ENOTINITIALIZED", aresEOF: "EOF", aresEREFUSED: "EREFUSED",
	aresESERVFAIL: "ESERVFAIL", aresETIMEOUT: "ETIMEOUT",
}

// aresStrerror is ares_strerror.
var aresStrerror = []string{
	"Successful completion", "DNS server returned answer with no data", "DNS server claims query was misformatted",
	"DNS server returned general failure", "Domain name not found", "DNS server does not implement requested operation",
	"DNS server refused query", "Misformatted DNS query", "Misformatted domain name", "Unsupported address family",
	"Misformatted DNS reply", "Could not contact DNS servers", "Timeout while contacting DNS servers", "End of file",
	"Error reading file", "Out of memory", "Channel is being destroyed", "Misformatted string", "Illegal flags specified",
	"Given hostname is not numeric", "Illegal hints flags specified", "c-ares library initialization not yet performed",
	"Error loading iphlpapi.dll", "Could not find GetNetworkParams function", "DNS query cancelled",
	"Invalid service name or number", "No DNS servers were configured",
}

func aresCode(status int) string {
	if n, ok := aresNames[status]; ok {
		return n
	}
	return "UNKNOWN_ARES_ERROR"
}

type dnsServer struct {
	addr netip.Addr
	port int
}

// channel is ChannelWrap.
type channel struct {
	loop    *eventloop.EventLoop
	host    *hostos.Host
	timeout time.Duration
	tries   int

	mu       sync.Mutex
	servers  []dnsServer
	defaults bool // the servers are resolv.conf's
	local4   netip.Addr
	local6   netip.Addr
	active   int
	epoch    int // bumped by cancel: a query of an older epoch completes ECANCELLED
}

func (c *channel) loadServers() {
	c.servers = nil
	c.defaults = true
	data, err := readHostFile(c.host, "/etc/resolv.conf")
	if err == nil {
		sc := bufio.NewScanner(bytes.NewReader(data))
		for sc.Scan() {
			f := strings.Fields(sc.Text())
			if len(f) >= 2 && f[0] == "nameserver" {
				if a, err := netip.ParseAddr(f[1]); err == nil {
					c.servers = append(c.servers, dnsServer{addr: a.WithZone(""), port: 53})
				}
			}
		}
	}
	if len(c.servers) == 0 {
		c.servers = []dnsServer{{addr: netip.MustParseAddr("127.0.0.1"), port: 53}}
	}
}

func readHostFile(h *hostos.Host, name string) ([]byte, error) {
	f, err := h.FS.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close() // read only
	return io.ReadAll(f)
}

// answer is what a query's response gives the parser.
type answer struct {
	msg    dnsmessage.Message
	status int
}

func (c *channel) query(name string, typ dnsmessage.Type, epoch func() bool) answer {
	qname, err := dnsmessage.NewName(fqdn(name))
	if err != nil {
		return answer{status: aresEBADNAME}
	}
	c.mu.Lock()
	servers := append([]dnsServer(nil), c.servers...)
	local4, local6 := c.local4, c.local6
	c.mu.Unlock()
	id := uint16(rand.Uint32())
	q := dnsmessage.Message{
		Header:    dnsmessage.Header{ID: id, RecursionDesired: true},
		Questions: []dnsmessage.Question{{Name: qname, Type: typ, Class: dnsmessage.ClassINET}},
	}
	pkt, err := q.Pack()
	if err != nil {
		return answer{status: aresEBADQUERY}
	}
	status := aresECONNREFUSED
	for try := 0; try < c.tries; try++ {
		for _, s := range servers {
			if !epoch() {
				return answer{status: aresECANCELLED}
			}
			local := local4
			if s.addr.Is6() {
				local = local6
			}
			resp, st := c.exchange(s, pkt, local, false)
			if st == aresSuccess {
				var m dnsmessage.Message
				if err := m.Unpack(resp); err != nil || m.ID != id {
					status = aresEBADRESP
					continue
				}
				if m.Truncated {
					if resp, st = c.exchange(s, pkt, local, true); st == aresSuccess {
						if err := m.Unpack(resp); err != nil {
							status = aresEBADRESP
							continue
						}
					}
				}
				switch m.RCode {
				case dnsmessage.RCodeSuccess:
					return answer{msg: m}
				case dnsmessage.RCodeNameError:
					return answer{msg: m, status: aresENOTFOUND}
				case dnsmessage.RCodeFormatError:
					status = aresEFORMERR
				case dnsmessage.RCodeServerFailure:
					status = aresESERVFAIL
				case dnsmessage.RCodeNotImplemented:
					status = aresENOTIMP
				case dnsmessage.RCodeRefused:
					status = aresEREFUSED
				default:
					status = aresEBADRESP
				}
				continue
			}
			status = st
		}
	}
	return answer{status: status}
}

func fqdn(name string) string {
	if strings.HasSuffix(name, ".") {
		return name
	}
	return name + "."
}

// exchange sends one query to s and waits for its answer, over the host's sockets.
func (c *channel) exchange(s dnsServer, pkt []byte, local netip.Addr, tcp bool) ([]byte, int) {
	n := c.host.Net
	fdio, ok := c.host.Proc.(hostos.StreamIO)
	poller, ok2 := c.host.Proc.(hostos.Poller)
	if n == nil || !ok || !ok2 {
		return nil, aresECONNREFUSED
	}
	family, typ := afInet, sockDgram
	if s.addr.Is6() {
		family = afInet6
	}
	if tcp {
		typ = sockStream
	}
	fd, err := n.Socket(family, typ, 0)
	if err != nil {
		return nil, aresECONNREFUSED
	}
	defer fdio.Close(fd) // a resolver socket: nothing to report a close error to
	if local.IsValid() && !local.IsUnspecified() {
		var la hostos.Sockaddr
		if local.Is4() {
			la = &hostos.SockaddrInet4{Addr: local.As4()}
		} else {
			la = &hostos.SockaddrInet6{Addr: local.As16()}
		}
		if err := n.Bind(fd, la); err != nil {
			return nil, aresECONNREFUSED
		}
	}
	var sa hostos.Sockaddr
	if s.addr.Is4() {
		sa = &hostos.SockaddrInet4{Port: s.port, Addr: s.addr.As4()}
	} else {
		sa = &hostos.SockaddrInet6{Port: s.port, Addr: s.addr.As16()}
	}
	deadline := time.Now().Add(c.timeout)
	wait := func(events int16) int {
		for {
			left := time.Until(deadline)
			if left <= 0 {
				return aresETIMEOUT
			}
			fds := []hostos.PollFd{{Fd: fd, Events: events}}
			k, err := poller.Poll(fds, int(left/time.Millisecond)+1)
			if err != nil && !errors.Is(err, syscall.EINTR) {
				return aresECONNREFUSED
			}
			if k > 0 {
				return aresSuccess
			}
		}
	}
	if err := n.Connect(fd, sa); err != nil && !hostos.InProgress(err) {
		return nil, aresECONNREFUSED
	}
	if tcp {
		if st := wait(eventloop.PollOut | eventloop.PollErr); st != aresSuccess {
			return nil, st
		}
		if err := socketError(n, fd); err != nil {
			return nil, aresECONNREFUSED
		}
		framed := binary.BigEndian.AppendUint16(nil, uint16(len(pkt)))
		framed = append(framed, pkt...)
		for len(framed) > 0 {
			k, err := fdio.Write(fd, framed)
			if err != nil {
				if hostos.WouldBlock(err) {
					if st := wait(eventloop.PollOut); st != aresSuccess {
						return nil, st
					}
					continue
				}
				return nil, aresECONNREFUSED
			}
			framed = framed[k:]
		}
		var buf []byte
		chunk := make([]byte, 4096)
		for {
			if len(buf) >= 2 && len(buf)-2 >= int(binary.BigEndian.Uint16(buf)) {
				return buf[2 : 2+int(binary.BigEndian.Uint16(buf))], aresSuccess
			}
			if st := wait(eventloop.PollIn); st != aresSuccess {
				return nil, st
			}
			k, err := fdio.Read(fd, chunk)
			if errors.Is(err, io.EOF) {
				return nil, aresEBADRESP
			}
			if err != nil && !hostos.WouldBlock(err) {
				return nil, aresECONNREFUSED
			}
			buf = append(buf, chunk[:k]...)
		}
	}
	if _, err := n.Sendto(fd, pkt, 0, nil); err != nil {
		return nil, aresECONNREFUSED
	}
	buf := make([]byte, 65536)
	for {
		if st := wait(eventloop.PollIn); st != aresSuccess {
			return nil, st
		}
		k, _, err := n.Recvfrom(fd, buf, 0)
		if err != nil {
			if hostos.WouldBlock(err) {
				continue
			}
			return nil, aresECONNREFUSED
		}
		return append([]byte(nil), buf[:k]...), aresSuccess
	}
}

// A queryType is one of ChannelWrap's query methods: the record type it asks for and how its
// answer becomes node's result.
type queryType struct {
	method string
	typ    dnsmessage.Type
	parse  func(r *js.Runtime, a answer, name string, ttl bool) (result js.Value, ttls js.Value, status int, err error)
}

func caresChannel(r *js.Runtime, o js.Value) error {
	asyncProto, err := streambase.AsyncWrapPrototype(r)
	if err != nil {
		return err
	}
	ctor, err := r.NewAPIConstructor("ChannelWrap", func(call js.FunctionCall) (js.Value, error) {
		loop := eventloop.Get(r)
		if loop == nil {
			return js.Value{}, nerrors.Throw(r.NewError("Error", "a DNS channel needs an event loop"))
		}
		timeout, err := call.Argument(0).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		tries, err := call.Argument(1).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		c := &channel{loop: loop, host: r.Host(), timeout: time.Duration(timeout) * time.Millisecond, tries: int(tries)}
		if timeout < 0 {
			c.timeout = 2 * time.Second // c-ares' default
		}
		if c.tries < 1 {
			c.tries = 3
		}
		c.loadServers()
		return js.Value{}, r.SetHostData(call.This, c)
	})
	if err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	if err := goutil.DropConstructor(proto); err != nil {
		return err
	}
	if err := proto.SetPrototype(asyncProto); err != nil {
		return err
	}
	chanOf := func(this js.Value) (*channel, error) {
		d, ok := r.HostData(this)
		if c, ok2 := d.(*channel); ok && ok2 {
			return c, nil
		}
		return nil, nerrors.Throw(r.NewError("TypeError", "Illegal invocation"))
	}
	for _, q := range queryTypes {
		q := q
		if err := goutil.SetFunc(r, proto, q.method, func(call js.FunctionCall) (js.Value, error) {
			c, err := chanOf(call.This)
			if err != nil {
				return js.Value{}, err
			}
			return c.start(r, call.Argument(0), call.Argument(1).String(), q)
		}); err != nil {
			return err
		}
	}
	fns := []namedFunc{
		{"getHostByAddr", func(call js.FunctionCall) (js.Value, error) {
			c, err := chanOf(call.This)
			if err != nil {
				return js.Value{}, err
			}
			a, perr := netip.ParseAddr(call.Argument(1).String())
			if perr != nil {
				return r.ToValue(streambase.UVErr("EINVAL"))
			}
			return c.start(r, call.Argument(0), reverseName(a), queryType{method: "getHostByAddr", typ: dnsmessage.TypePTR, parse: parseNames(dnsmessage.TypePTR)})
		}},
		{"getServers", func(call js.FunctionCall) (js.Value, error) {
			c, err := chanOf(call.This)
			if err != nil {
				return js.Value{}, err
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			out := make([]any, len(c.servers))
			for i, s := range c.servers {
				out[i] = []any{s.addr.String(), s.port}
			}
			return r.ToValue(out)
		}},
		{"setServers", func(call js.FunctionCall) (js.Value, error) {
			c, err := chanOf(call.This)
			if err != nil {
				return js.Value{}, err
			}
			return c.setServers(r, call.Argument(0))
		}},
		{"setLocalAddress", func(call js.FunctionCall) (js.Value, error) {
			c, err := chanOf(call.This)
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, c.setLocalAddress(r, call.Argument(0), call.Argument(1))
		}},
		{"cancel", func(call js.FunctionCall) (js.Value, error) {
			c, err := chanOf(call.This)
			if err != nil {
				return js.Value{}, err
			}
			c.mu.Lock()
			c.epoch++
			c.mu.Unlock()
			return js.Value{}, nil
		}},
	}
	for _, f := range fns {
		if err := goutil.SetFunc(r, proto, f.name, f.fn); err != nil {
			return err
		}
	}
	if err := goutil.ConstructorLast(proto, ctor); err != nil {
		return err
	}
	return o.Set("ChannelWrap", ctor)
}

// aresStrerrorJS is cares_wrap's strerror: c-ares's message for its error code.
func aresStrerrorJS(r *js.Runtime, call js.FunctionCall) (js.Value, error) {
	code, err := call.Argument(0).ToInteger()
	if err != nil {
		return js.Value{}, err
	}
	if code == dnsESetSrvPending {
		return r.ToValue("There are pending queries.")
	}
	if code >= 0 && int(code) < len(aresStrerror) {
		return r.ToValue(aresStrerror[code])
	}
	return r.ToValue("unknown")
}

func (c *channel) setServers(r *js.Runtime, arr js.Value) (js.Value, error) {
	c.mu.Lock()
	active := c.active
	c.mu.Unlock()
	if active > 0 {
		return r.ToValue(dnsESetSrvPending)
	}
	lv, err := arr.Get("length")
	if err != nil {
		return js.Value{}, err
	}
	l, err := lv.ToInteger()
	if err != nil {
		return js.Value{}, err
	}
	var servers []dnsServer
	for i := int64(0); i < l; i++ {
		e, err := arr.Get(strconv.FormatInt(i, 10))
		if err != nil {
			return js.Value{}, err
		}
		var parts [3]js.Value
		for k := range parts {
			if parts[k], err = e.Get(strconv.Itoa(k)); err != nil {
				return js.Value{}, err
			}
		}
		fam, err := parts[0].ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		port, err := parts[2].ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		a, perr := netip.ParseAddr(parts[1].String())
		if perr != nil || (fam == 4) != a.Is4() {
			return r.ToValue(aresEBADSTR)
		}
		servers = append(servers, dnsServer{addr: a, port: int(port)})
	}
	c.mu.Lock()
	c.servers, c.defaults = servers, false
	c.mu.Unlock()
	return r.ToValue(aresSuccess)
}

func (c *channel) setLocalAddress(r *js.Runtime, a0, a1 js.Value) error {
	ip0, err := netip.ParseAddr(a0.String())
	if err != nil {
		return nerrors.Throw(nerrors.NewNativeError(r, "TypeError", "ERR_INVALID_ARG_VALUE", "Invalid IP address."))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if ip0.Is4() {
		c.local4, c.local6 = ip0, netip.Addr{}
	} else {
		c.local6, c.local4 = ip0, netip.Addr{}
	}
	if a1.IsUndefined() {
		return nil
	}
	ip1, err := netip.ParseAddr(a1.String())
	if err != nil {
		return nerrors.Throw(nerrors.NewNativeError(r, "TypeError", "ERR_INVALID_ARG_VALUE", "Invalid IP address."))
	}
	switch {
	case ip1.Is4() && ip0.Is4():
		return nerrors.Throw(nerrors.NewNativeError(r, "TypeError", "ERR_INVALID_ARG_VALUE", "Cannot specify two IPv4 addresses."))
	case ip1.Is6() && ip0.Is6():
		return nerrors.Throw(nerrors.NewNativeError(r, "TypeError", "ERR_INVALID_ARG_VALUE", "Cannot specify two IPv6 addresses."))
	case ip1.Is4():
		c.local4 = ip1
	default:
		c.local6 = ip1
	}
	return nil
}

// start sends a query for name off the loop; req.oncomplete gets (code) on an error, or
// (0, result[, ttls]).
func (c *channel) start(r *js.Runtime, req js.Value, name string, q queryType) (js.Value, error) {
	w, err := c.loop.NewAsyncWrap(req, eventloop.Provider("QUERYWRAP"))
	if err != nil {
		return js.Value{}, err
	}
	ttlv, err := req.Get("ttl")
	if err != nil {
		return js.Value{}, err
	}
	wantTTL := ttlv.ToBoolean()
	c.mu.Lock()
	c.active++
	epoch := c.epoch
	c.mu.Unlock()
	current := func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.epoch == epoch
	}
	var a answer
	c.loop.RunAsyncErr(func() {
		a = c.query(name, q.typ, current)
	}, func(r *js.Runtime) error {
		c.mu.Lock()
		c.active--
		c.mu.Unlock()
		if !current() {
			a = answer{status: aresECANCELLED}
		}
		var args []js.Value
		status := a.status
		var result, ttls js.Value
		if status == aresSuccess {
			var err error
			if result, ttls, status, err = q.parse(r, a, name, wantTTL); err != nil {
				return err
			}
		}
		if status != aresSuccess {
			code, err := r.ToValue(aresCode(status))
			if err != nil {
				return err
			}
			args = []js.Value{code}
		} else {
			zero, err := r.ToValue(0)
			if err != nil {
				return err
			}
			args = []js.Value{zero, result}
			if !ttls.IsUndefined() {
				args = append(args, ttls)
			}
		}
		cb, err := req.Get("oncomplete")
		if err != nil {
			return err
		}
		if cb.IsFunction() {
			if _, err := c.loop.MakeCallback(w, req, cb, args...); err != nil {
				return err
			}
		}
		return c.loop.EmitDestroy(w.ID)
	})
	return r.ToValue(0)
}

func reverseName(a netip.Addr) string {
	if a.Is4() {
		b := a.As4()
		return strconv.Itoa(int(b[3])) + "." + strconv.Itoa(int(b[2])) + "." + strconv.Itoa(int(b[1])) + "." +
			strconv.Itoa(int(b[0])) + ".in-addr.arpa"
	}
	b := a.As16()
	var sb strings.Builder
	const hexd = "0123456789abcdef"
	for i := 15; i >= 0; i-- {
		sb.WriteByte(hexd[b[i]&0xf])
		sb.WriteByte('.')
		sb.WriteByte(hexd[b[i]>>4])
		sb.WriteByte('.')
	}
	sb.WriteString("ip6.arpa")
	return sb.String()
}
