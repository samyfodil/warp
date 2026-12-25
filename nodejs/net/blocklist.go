package net

import (
	"bytes"
	"encoding/binary"
	"strconv"
	"sync"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internalBinding('block_list') (src/node_sockaddr.cc): SocketAddress, an IP address with its port
// (an IPv6 one with its scope and flow label too), and BlockList, the address, range and subnet
// rules an address is checked against. postMessage and structuredClone clone both handles; a
// BlockList's copy shares its rules, as node's copies share one SocketAddressBlockList.

// socketAddress is a SocketAddress handle's address, which never changes.
type socketAddress struct {
	sa   hostos.Sockaddr // *hostos.SockaddrInet4 or *hostos.SockaddrInet6
	flow uint32
}

// ip is a's address: 4 bytes for IPv4, 16 for IPv6.
func (a *socketAddress) ip() []byte {
	if sa, ok := a.sa.(*hostos.SockaddrInet4); ok {
		return sa.Addr[:]
	}
	return a.sa.(*hostos.SockaddrInet6).Addr[:]
}

func (a *socketAddress) port() int {
	if sa, ok := a.sa.(*hostos.SockaddrInet4); ok {
		return sa.Port
	}
	return a.sa.(*hostos.SockaddrInet6).Port
}

func (a *socketAddress) family() int {
	if _, ok := a.sa.(*hostos.SockaddrInet4); ok {
		return afInet
	}
	return afInet6
}

// familyName is the family as a rule's description names it.
func (a *socketAddress) familyName() string {
	if a.family() == afInet {
		return "IPv4"
	}
	return "IPv6"
}

// Clone is SocketAddressBase's TransferData: the copy holds the same address.
func (a *socketAddress) Clone(r *js.Runtime) (js.Value, error) {
	return newHandle(r, socketAddressKey{}, a)
}

// v4Mapped is the first 12 bytes of an IPv4-mapped IPv6 address.
var v4Mapped = []byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff}

// unmap is the IPv4 address the IPv6 address ip maps, if it maps one.
func unmap(ip []byte) ([]byte, bool) {
	if !bytes.Equal(ip[:12], v4Mapped) {
		return nil, false
	}
	return ip[12:], true
}

// mapTo6 is the IPv4 address ip as an IPv4-mapped IPv6 one.
func mapTo6(ip []byte) []byte { return append(append(make([]byte, 0, 16), v4Mapped...), ip...) }

// isMatch is SocketAddress::is_match: the same address, an IPv4 one matching its mapped IPv6 form.
func isMatch(a, b []byte) bool {
	if len(a) == len(b) {
		return bytes.Equal(a, b)
	}
	if len(a) == 4 {
		a, b = b, a
	}
	v4, ok := unmap(a)
	return ok && bytes.Equal(v4, b)
}

// compare is SocketAddress::compare: -1, 0 or 1, and false for an IPv4 address and an IPv6 one
// that maps no IPv4 address, which are unordered.
func compare(a, b []byte) (int, bool) {
	switch {
	case len(a) == len(b):
		return bytes.Compare(a, b), true
	case len(a) == 4:
		v4, ok := unmap(b)
		if !ok {
			return 0, false
		}
		return bytes.Compare(a, v4), true
	}
	v4, ok := unmap(a)
	if !ok {
		return 0, false
	}
	return bytes.Compare(v4, b), true
}

// inNetwork is SocketAddress::is_in_network: ip in the network net/prefix. An IPv4 address is in an
// IPv6 network by its mapped form, an IPv6 address in an IPv4 network by the IPv4 address it maps.
func inNetwork(ip, net []byte, prefix int) bool {
	switch {
	case len(net) == 4:
		if len(ip) == 16 {
			v4, ok := unmap(ip)
			if !ok {
				return false
			}
			ip = v4
		}
		mask := uint32((uint64(1)<<prefix - 1) << (32 - prefix))
		return binary.BigEndian.Uint32(ip)&mask == binary.BigEndian.Uint32(net)&mask
	case len(ip) == 4:
		ip = mapTo6(ip)
	}
	if prefix == 128 {
		return bytes.Equal(ip, net)
	}
	n, rest := prefix/8, prefix%8
	mask := byte((1<<rest - 1) << (8 - rest))
	return bytes.Equal(ip[:n], net[:n]) && ip[n]&mask == net[n]&mask
}

type ruleKind int

const (
	addressRule ruleKind = iota
	rangeRule
	subnetRule
)

// blockRule is one of a BlockList's rules: an address (a), a range (a to b) or a subnet (a/prefix).
type blockRule struct {
	kind   ruleKind
	a, b   *socketAddress
	prefix int
}

func (r *blockRule) apply(x *socketAddress) bool {
	ip := x.ip()
	switch r.kind {
	case addressRule:
		return isMatch(r.a.ip(), ip)
	case rangeRule:
		lo, ok := compare(ip, r.a.ip())
		if !ok || lo < 0 {
			return false
		}
		hi, ok := compare(ip, r.b.ip())
		return ok && hi <= 0
	}
	return inNetwork(ip, r.a.ip(), r.prefix)
}

func (r *blockRule) String() string {
	switch r.kind {
	case addressRule:
		return "Address: " + r.a.familyName() + " " + ipString(r.a.ip())
	case rangeRule:
		return "Range: " + r.a.familyName() + " " + ipString(r.a.ip()) + "-" + ipString(r.b.ip())
	}
	return "Subnet: " + r.a.familyName() + " " + ipString(r.a.ip()) + "/" + strconv.Itoa(r.prefix)
}

// blockList is SocketAddressBlockList. The clones of its handle in other workers share it.
type blockList struct {
	mu    sync.Mutex
	rules []blockRule // oldest first
}

func (l *blockList) add(r blockRule) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.rules = append(l.rules, r)
}

func (l *blockList) check(x *socketAddress) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := range l.rules {
		if l.rules[i].apply(x) {
			return true
		}
	}
	return false
}

// list is the rules' descriptions, newest first.
func (l *blockList) list() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, 0, len(l.rules))
	for i := len(l.rules) - 1; i >= 0; i-- {
		out = append(out, l.rules[i].String())
	}
	return out
}

// Clone is SocketAddressBlockListWrap's TransferData: the copy shares the rules.
func (l *blockList) Clone(r *js.Runtime) (js.Value, error) { return newHandle(r, blockListKey{}, l) }

// The runtime data keys of the two classes' prototypes.
type (
	socketAddressKey struct{}
	blockListKey     struct{}
)

// newSocketAddress is new SocketAddress(address, port, family, flowlabel)'s address, family AF_INET
// or AF_INET6; the flow label is IPv6's only.
func newSocketAddress(r *js.Runtime, address string, port, family int, flow float64) (*socketAddress, error) {
	sa, err := parseAddr(r, family, address, port)
	if err != nil {
		return nil, nerrors.Throw(nerrors.NewNativeError(r, "Error", "ERR_INVALID_ADDRESS", "Invalid socket address"))
	}
	a := &socketAddress{sa: sa}
	if family == afInet6 {
		a.flow = uint32(flow)
	}
	return a, nil
}

// handleProto is the prototype of the binding's class key in r.
func handleProto(r *js.Runtime, key any) (js.Value, error) {
	if r.Data(key) == nil {
		if _, err := builtin.Binding(r, "block_list"); err != nil {
			return js.Value{}, err
		}
	}
	return r.Data(key).(js.Value), nil
}

// newHandle is an object of the binding's class key holding data, in r.
func newHandle(r *js.Runtime, key any, data any) (js.Value, error) {
	proto, err := handleProto(r, key)
	if err != nil {
		return js.Value{}, err
	}
	return r.NewHostObject(proto, data)
}

func blockListBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	addrArg := func(call js.FunctionCall, i int) (*socketAddress, error) {
		d, _ := r.HostData(call.Argument(i))
		a, ok := d.(*socketAddress)
		if !ok {
			return nil, nerrors.Throw(r.NewError("TypeError", "argument "+strconv.Itoa(i)+" is not a SocketAddress handle"))
		}
		return a, nil
	}
	listMethod := func(f func(l *blockList, call js.FunctionCall) (js.Value, error)) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			d, _ := r.HostData(call.This)
			l, ok := d.(*blockList)
			if !ok {
				return js.Value{}, nil
			}
			return f(l, call)
		}
	}
	addrMethod := func(f func(a *socketAddress, call js.FunctionCall) (js.Value, error)) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			d, _ := r.HostData(call.This)
			a, ok := d.(*socketAddress)
			if !ok {
				return js.Value{}, nil
			}
			return f(a, call)
		}
	}
	err = handleClass(r, o, "BlockList", blockListKey{}, func(call js.FunctionCall) (any, error) {
		return &blockList{}, nil
	}, []namedFunc{
		{"addAddress", listMethod(func(l *blockList, call js.FunctionCall) (js.Value, error) {
			a, err := addrArg(call, 0)
			if err != nil {
				return js.Value{}, err
			}
			l.add(blockRule{kind: addressRule, a: a})
			return r.ToValue(true)
		})},
		{"addRange", listMethod(func(l *blockList, call js.FunctionCall) (js.Value, error) {
			start, err := addrArg(call, 0)
			if err != nil {
				return js.Value{}, err
			}
			end, err := addrArg(call, 1)
			if err != nil {
				return js.Value{}, err
			}
			if c, ok := compare(start.ip(), end.ip()); ok && c > 0 {
				return r.ToValue(false)
			}
			l.add(blockRule{kind: rangeRule, a: start, b: end})
			return r.ToValue(true)
		})},
		{"addSubnet", listMethod(func(l *blockList, call js.FunctionCall) (js.Value, error) {
			network, err := addrArg(call, 0)
			if err != nil {
				return js.Value{}, err
			}
			p := call.Argument(1)
			f, _ := p.ToNumber()
			bits := len(network.ip()) * 8
			if !p.IsNumber() || f != float64(int(f)) || f < 0 || int(f) > bits {
				return js.Value{}, nerrors.Throw(r.NewError("RangeError", "prefix must be an integer from 0 to "+strconv.Itoa(bits)))
			}
			l.add(blockRule{kind: subnetRule, a: network, prefix: int(f)})
			return r.ToValue(true)
		})},
		{"check", listMethod(func(l *blockList, call js.FunctionCall) (js.Value, error) {
			a, err := addrArg(call, 0)
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(l.check(a))
		})},
		{"getRules", listMethod(func(l *blockList, call js.FunctionCall) (js.Value, error) {
			rules := l.list()
			items := make([]js.Value, len(rules))
			for i, s := range rules {
				v, err := r.ToValue(s)
				if err != nil {
					return js.Value{}, err
				}
				items[i] = v
			}
			return r.NewArray(items...)
		})},
	})
	if err != nil {
		return js.Value{}, err
	}
	err = handleClass(r, o, "SocketAddress", socketAddressKey{}, func(call js.FunctionCall) (any, error) {
		port, err := call.Argument(1).ToInt32()
		if err != nil {
			return nil, err
		}
		family, err := call.Argument(2).ToInt32()
		if err != nil {
			return nil, err
		}
		flow, err := call.Argument(3).ToNumber()
		if err != nil {
			return nil, err
		}
		return newSocketAddress(r, call.Argument(0).String(), int(port), int(family), flow)
	}, []namedFunc{
		{"detail", addrMethod(func(a *socketAddress, call js.FunctionCall) (js.Value, error) {
			d := call.Argument(0)
			for _, kv := range []struct {
				k string
				v any
			}{{"address", ipString(a.ip())}, {"port", a.port()}, {"family", a.family()}, {"flowlabel", a.flow}} {
				if err := d.Set(kv.k, kv.v); err != nil {
					return js.Value{}, err
				}
			}
			return d, nil
		})},
		{"legacyDetail", addrMethod(func(a *socketAddress, call js.FunctionCall) (js.Value, error) {
			info, err := r.NewObject()
			if err != nil {
				return js.Value{}, err
			}
			return info, addressToJS(r, r.Host().Net, a.sa, info)
		})},
		{"flowlabel", addrMethod(func(a *socketAddress, call js.FunctionCall) (js.Value, error) {
			return r.ToValue(a.flow)
		})},
	})
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("AF_INET", afInet); err != nil {
		return js.Value{}, err
	}
	return o, o.Set("AF_INET6", afInet6)
}

type namedFunc struct {
	name string
	fn   js.Func
}

// handleClass puts on o, at name, a binding class as a FunctionTemplate makes it: its constructor
// holds what newData gives on the object it makes, and its prototype has methods, then constructor.
// The prototype is r's data at key, for the clones made in r.
func handleClass(r *js.Runtime, o js.Value, name string, key any, newData func(js.FunctionCall) (any, error), methods []namedFunc) error {
	ctor, err := r.NewScopedAPIConstructor(name, func(call js.FunctionCall) (js.Value, error) {
		d, err := newData(call)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, r.SetHostData(call.This, d)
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
	for _, m := range methods {
		if err := goutil.SetScopedFunc(r, proto, m.name, m.fn); err != nil {
			return err
		}
	}
	if err := goutil.ConstructorLast(proto, ctor); err != nil {
		return err
	}
	r.SetData(key, proto)
	return o.Set(name, ctor)
}
