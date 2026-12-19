package net

import (
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/messaging"
	"github.com/samyfodil/warp/nodejs/util"
)

// internal/socketaddress: SocketAddress, an IP address and port on a block_list SocketAddress
// handle, and InternalSocketAddress, which a clone's copy is made with.

const socketAddressScript = "node:internal/socketaddress"

func init() { builtin.RegisterInternal("internal/socketaddress", loadSocketAddress) }

// socketAddressModKey is the runtime data key of a Runtime's socketAddressMod, for internal/blocklist.
type socketAddressModKey struct{}

// socketAddressMod is internal/socketaddress in a Runtime.
type socketAddressMod struct {
	r *js.Runtime
	l *goutil.Lib
	f *goutil.Frames

	kHandle, kDetail                     js.Value
	afInet, afInet6                      js.Value // the binding's AF_INET and AF_INET6
	handleProto, bindingDetail           js.Value // the binding's SocketAddress.prototype and its detail
	stringProto, toLowerCase             js.Value // String.prototype and its toLowerCase, as primordials have them
	kEmptyObject, kInspect, inspect, url js.Value
	kClone, kDeserialize                 js.Value
	class                                js.Value

	detailKey, addressKey, portKey, familyKey, flowlabelKey, toLowerCaseKey js.PropKey
	marker                                                                  messaging.Marker
}

var (
	detailLit = goutil.NewLiteral("address", "port", "family", "flowlabel")
	v6Lit     = goutil.NewLiteral("address", "port", "family")
	v4Lit     = goutil.NewLiteral("address", "port")
	cloneLit  = goutil.NewLiteral("data", "deserializeInfo")
	handleLit = goutil.NewLiteral("handle")
)

func loadSocketAddress(r *js.Runtime, module js.Value) error {
	m := &socketAddressMod{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, socketAddressScript)}
	binding, err := builtin.Binding(r, "block_list")
	if err != nil {
		return err
	}
	for _, b := range []struct {
		dst *js.Value
		key string
	}{{&m.afInet, "AF_INET"}, {&m.afInet6, "AF_INET6"}} {
		v, err := m.l.Get(binding, b.key)
		if err := keepValue(b.dst, v, err); err != nil {
			return err
		}
	}
	hproto, err := handleProto(r, socketAddressKey{})
	if err := keepValue(&m.handleProto, hproto, err); err != nil {
		return err
	}
	detail, err := m.l.Get(hproto, "detail")
	if err := keepValue(&m.bindingDetail, detail, err); err != nil {
		return err
	}
	for _, k := range []struct {
		dst  *js.PropKey
		name string
	}{{&m.detailKey, "detail"}, {&m.addressKey, "address"}, {&m.portKey, "port"}, {&m.familyKey, "family"},
		{&m.flowlabelKey, "flowlabel"}, {&m.toLowerCaseKey, "toLowerCase"}} {
		if *k.dst, err = r.PropKey(k.name); err != nil {
			return err
		}
	}
	if err := builtin.Take(r, m.l, builtin.Imp("internal/util", &m.kInspect, "customInspectSymbol"),
		builtin.Imp("internal/util", &m.kEmptyObject, "kEmptyObject"), builtin.Imp("internal/util/inspect", &m.inspect, "inspect"),
		builtin.Imp("internal/worker/js_transferable", &m.kClone, "kClone"),
		builtin.Imp("internal/worker/js_transferable", &m.kDeserialize, "kDeserialize"), builtin.Imp("internal/url", &m.url, "URL")); err != nil {
		return err
	}
	if m.marker, err = messaging.MarkerOf(r); err != nil {
		return err
	}
	primordials, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	sp, err := primordials.Get("StringPrototype")
	if err := keepValue(&m.stringProto, sp, err); err != nil {
		return err
	}
	lower, err := m.l.Get(sp, "toLowerCase")
	if err := keepValue(&m.toLowerCase, lower, err); err != nil {
		return err
	}
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{{&m.kHandle, "kHandle"}, {&m.kDetail, "kDetail"}} {
		v, err := r.NewSymbol(s.desc)
		if err := keepValue(s.dst, v, err); err != nil {
			return err
		}
	}
	cls, err := goutil.Class(r, "SocketAddress", 0, r.NewScopedFunction, m.construct)
	if err := keepValue(&m.class, cls, err); err != nil {
		return err
	}
	method := goutil.NewMethod
	if err := goutil.DefineMethods(r, cls, method("isSocketAddress", "isSocketAddress", 1, m.isSocketAddress),
		method("parse", "parse", 1, m.parse)); err != nil {
		return err
	}
	proto, err := m.l.Get(cls, "prototype")
	if err != nil {
		return err
	}
	if err := goutil.DefineMethods(r, proto,
		method("address", "get address", 0, m.address), method("port", "get port", 0, m.port),
		method("family", "get family", 0, m.family), method("flowlabel", "get flowlabel", 0, m.flowlabel),
		method(m.kInspect, "[nodejs.util.inspect.custom]", 2, m.inspectFn),
		method(m.kClone, "[messaging_clone_symbol]", 0, m.clone),
		method(m.kDeserialize, "[messaging_deserialize_symbol]", 1, m.deserialize),
		method("toJSON", "toJSON", 0, m.toJSON)); err != nil {
		return err
	}
	internal, err := goutil.Class(r, "InternalSocketAddress", 1, r.NewScopedFunction, m.constructInternal)
	if err != nil {
		return err
	}
	iproto, err := m.l.Get(internal, "prototype")
	if err != nil {
		return err
	}
	ctor, err := m.l.Get(proto, "constructor")
	if err != nil {
		return err
	}
	if err := m.l.Set(iproto, "constructor", ctor); err != nil {
		return err
	}
	if err := iproto.SetPrototype(proto); err != nil {
		return err
	}
	exports, err := m.l.Scope("SocketAddress", cls, "InternalSocketAddress", internal, "kHandle", m.kHandle)
	if err != nil {
		return err
	}
	r.SetData(socketAddressModKey{}, m)
	return module.Set("exports", exports)
}

// construct is new SocketAddress(options): the handle of options' address, port, family and flow
// label, and its detail.
func (m *socketAddressMod) construct(c js.FunctionCall) (js.Value, error) {
	this, options := c.This, c.Argument(0)
	if options.IsUndefined() {
		options = m.kEmptyObject
	}
	x := &goutil.Run{L: m.l, F: m.f, Name: "SocketAddress", Ctor: true}
	return js.Value{}, m.f.Construct("SocketAddress", 51, 5, this, func() error {
		m.mark(x, 51, this)
		validateAt(m.r, x, 53, 5, util.ValidateObject, options, x.Str("options"))
		family := m.option(x, 54, 11, options, m.familyKey)
		if x.Err == nil && family.IsUndefined() {
			family = x.Str("ipv4")
		}
		address := m.option(x, 56, 7, options, m.addressKey)
		if x.Err == nil && address.IsUndefined() {
			address = x.Str("::")
			if goutil.Is(family, "ipv4") {
				address = x.Str("127.0.0.1")
			}
		}
		port := m.option(x, 57, 7, options, m.portKey)
		if x.Err == nil && port.IsUndefined() {
			port = x.Number(0)
		}
		flowlabel := m.option(x, 58, 7, options, m.flowlabelKey)
		if x.Err == nil && flowlabel.IsUndefined() {
			flowlabel = x.Number(0)
		}
		if x.Err != nil {
			return x.Err
		}
		lowered, quick := m.lower(family)
		if !quick && !family.IsNullish() && x.Get(62, 22, family, "toLowerCase").IsFunction() {
			family = x.Invoke(63, 23, family, "toLowerCase", "family.toLowerCase")
		}
		if x.Err != nil {
			return x.Err
		}
		var kind int
		switch {
		case quick && lowered == "ipv4", !quick && goutil.Is(family, "ipv4"):
			kind = afInet
		case quick && lowered == "ipv6", !quick && goutil.Is(family, "ipv6"):
			kind = afInet6
		default:
			got := x.Get(72, 67, options, "family")
			x.Do(72, 15, func() (js.Value, error) {
				return js.Value{}, nerrors.ThrowNew(m.r, "", "ERR_INVALID_ARG_VALUE", "options.family", got)
			})
			return x.Err
		}
		validateAt(m.r, x, 75, 5, util.ValidateString, address, x.Str("options.address"))
		validateAt(m.r, x, 76, 5, util.ValidatePort, port, x.Str("options.port"))
		validateAt(m.r, x, 77, 5, util.ValidateUint32, flowlabel, x.Str("options.flowlabel"), x.Bool(false))
		port = x.Do(79, 54, func() (js.Value, error) { return goutil.BitOr(m.r, port, m.r.Number(0)) })
		flowlabel = x.Do(79, 75, func() (js.Value, error) { return goutil.BitOr(m.r, flowlabel, m.r.Number(0)) })
		handle := x.Do(79, 21, func() (js.Value, error) { return m.newHandle(address, port, kind, flowlabel) })
		x.SetK(79, 19, this, m.kHandle, handle)
		m.setDetail(x, this, x.GetK(80, 25, this, m.kHandle), 80, 35, "this[kHandle].detail", false)
		return x.Err
	})
}

// setDetail is this[kDetail] = handle.detail({...}), the call at line:col and expr naming it, or
// handle?.detail({...}) when optional.
func (m *socketAddressMod) setDetail(x *goutil.Run, this, handle js.Value, line, col int, expr string, optional bool) {
	if x.Err != nil {
		return
	}
	var detail js.Value
	if !optional || !handle.IsNullish() {
		if a, ok := m.boundDetail(handle); ok {
			detail = x.New(detailLit, x.Text(ipString(a.ip())), x.Number(float64(a.port())), x.Number(float64(a.family())),
				x.Number(float64(a.flow)))
		} else {
			var u js.Value
			detail = x.Invoke(line, col, handle, "detail", expr, x.New(detailLit, u, u, u, u))
		}
	}
	x.SetK(line, 19, this, m.kDetail, detail)
}

// mark is a constructor's markTransferMode(this, true, false) on line.
func (m *socketAddressMod) mark(x *goutil.Run, line int, this js.Value) {
	x.Do(line, 5, func() (js.Value, error) { return js.Value{}, m.marker.Mark(this, true, false) })
}

// newHandle is new _SocketAddress(address, port, family, flowlabel), of the binding's class, which
// node takes at load: its constructor, run here.
func (m *socketAddressMod) newHandle(address, port js.Value, family int, flowlabel js.Value) (js.Value, error) {
	p, err := port.ToInt32()
	if err != nil {
		return js.Value{}, err
	}
	flow, err := flowlabel.ToInt32()
	if err != nil {
		return js.Value{}, err
	}
	a, err := newSocketAddress(m.r, address.String(), int(p), family, float64(uint32(flow)))
	if err != nil {
		return js.Value{}, err
	}
	return m.r.NewHostObject(m.handleProto, a)
}

// option is options[key] read at line:col, with no code run where it is an own data property.
func (m *socketAddressMod) option(x *goutil.Run, line, col int, options js.Value, key js.PropKey) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	if v, ok := m.r.OwnData(options.Raw(), key.Value().Raw()); ok {
		return v
	}
	return x.Get(line, col, options, key.Name())
}

// lower is family.toLowerCase() of a string while String.prototype has its own, answered here:
// ASCII lowered; other text lowers to neither 'ipv4' nor 'ipv6', so it answers "".
func (m *socketAddressMod) lower(family js.Value) (string, bool) {
	if !family.IsString() {
		return "", false
	}
	if f, ok := m.r.DataProperty(m.stringProto.Raw(), m.toLowerCaseKey); !ok || !f.SameObject(m.toLowerCase.Raw()) {
		return "", false
	}
	s := family.String()
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return "", true
		}
	}
	return strings.ToLower(s), true
}

// boundDetail is handle's address where handle.detail is the binding's, whose work is then done
// here: no code can run for it.
func (m *socketAddressMod) boundDetail(handle js.Value) (*socketAddress, bool) {
	if f, ok := m.r.DataProperty(handle.Raw(), m.detailKey); !ok || !f.SameObject(m.bindingDetail.Raw()) {
		return nil, false
	}
	d, _ := m.r.HostData(handle)
	a, ok := d.(*socketAddress)
	return a, ok
}

// constructInternal is new InternalSocketAddress(handle), the copy a clone of a SocketAddress is
// made with.
func (m *socketAddressMod) constructInternal(c js.FunctionCall) (js.Value, error) {
	this, handle := c.This, c.Argument(0)
	x := &goutil.Run{L: m.l, F: m.f, Name: "InternalSocketAddress", Ctor: true}
	return js.Value{}, m.f.Construct("InternalSocketAddress", 177, 5, this, func() error {
		m.mark(x, 177, this)
		x.SetK(179, 19, this, m.kHandle, handle)
		m.setDetail(x, this, x.GetK(180, 25, this, m.kHandle), 180, 36, "this[kHandle]?.detail", true)
		return x.Err
	})
}

func (m *socketAddressMod) isSocketAddress(c js.FunctionCall) (js.Value, error) {
	return m.isSocketAddressOf(c.This, c.Argument(0))
}

// isSocketAddressOf is SocketAddress.isSocketAddress(value) called on this.
func (m *socketAddressMod) isSocketAddressOf(this, value js.Value) (js.Value, error) {
	if h, ok := m.r.OwnData(value.Raw(), m.kHandle.Raw()); ok {
		return m.r.Bool(!h.IsUndefined()), nil
	}
	return m.l.In(m.f, "isSocketAddress", 47, 19, this, js.Value{}, func(x *goutil.Run) js.Value {
		if value.IsNullish() {
			return x.Bool(false)
		}
		return x.Bool(!x.GetK(47, 19, value, m.kHandle).IsUndefined())
	})
}

// parse is SocketAddress.parse(input): the SocketAddress of "ip:port", or undefined for anything
// that is not one.
func (m *socketAddressMod) parse(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "parse", 151, 5, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		input := c.Argument(0)
		validateAt(m.r, x, 151, 5, util.ValidateString, input, x.Str("input"))
		if x.Err != nil {
			return js.Value{}
		}
		out := m.parseInput(x, input)
		if _, ok := goutil.Thrown(x.Err); ok {
			x.Err = nil
			return js.Value{}
		}
		return out
	})
}

// parseInput is parse's try block.
func (m *socketAddressMod) parseInput(x *goutil.Run, input js.Value) js.Value {
	parse := x.Get(159, 15, m.url, "parse")
	url := x.CallFn(159, 15, parse, m.url, "URL.parse", x.Add(159, 21, x.Str("http://"), input))
	if x.Err != nil {
		return js.Value{}
	}
	address := x.Do(157, 9, func() (js.Value, error) { return goutil.Destructure(m.r, url, "hostname", "URL.parse(...)") })
	port := x.Get(158, 9, url, "port")
	// portInt is `port | 0` at line:col.
	portInt := func(line, col int) js.Value {
		return x.Do(line, col, func() (js.Value, error) { return goutil.BitOr(m.r, port, m.r.Number(0)) })
	}
	if x.Invoke(160, 19, address, "startsWith", "address.startsWith", x.Str("[")).ToBoolean() &&
		x.Invoke(160, 46, address, "endsWith", "address.endsWith", x.Str("]")).ToBoolean() {
		inner := x.Invoke(162, 28, address, "slice", "address.slice", x.Number(1), x.Number(-1))
		p := portInt(163, 22)
		return x.Construct(161, 16, m.class, x.New(v6Lit, inner, p, x.Str("ipv6")))
	}
	if x.Err != nil {
		return js.Value{}
	}
	p := portInt(167, 54)
	return x.Construct(167, 14, m.class, x.New(v4Lit, address, p))
}

func (m *socketAddressMod) address(c js.FunctionCall) (js.Value, error) {
	return m.detail(c, "get address", 89, m.addressKey)
}

func (m *socketAddressMod) port(c js.FunctionCall) (js.Value, error) {
	return m.detail(c, "get port", 93, m.portKey)
}

// detail is the getter name's `return this[kDetail].key;` on line.
func (m *socketAddressMod) detail(c js.FunctionCall, name string, line int, key js.PropKey) (js.Value, error) {
	if v, ok := m.quickDetail(c.This, key); ok {
		return v, nil
	}
	return m.l.In(m.f, name, line, 16, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Get(line, 26, x.GetK(line, 16, c.This, m.kDetail), key.Name())
	})
}

// quickDetail is this[kDetail].key where both are own data properties, read with no code run.
func (m *socketAddressMod) quickDetail(this js.Value, key js.PropKey) (js.Value, bool) {
	d, ok := m.r.OwnData(this.Raw(), m.kDetail.Raw())
	if !ok {
		return js.Value{}, false
	}
	return m.r.OwnData(d.Raw(), key.Value().Raw())
}

func (m *socketAddressMod) family(c js.FunctionCall) (js.Value, error) {
	if f, ok := m.quickDetail(c.This, m.familyKey); ok {
		if f.StrictEquals(m.afInet) {
			return m.r.ToValue("ipv4")
		}
		return m.r.ToValue("ipv6")
	}
	return m.l.In(m.f, "get family", 97, 16, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		family := x.Get(97, 26, x.GetK(97, 16, c.This, m.kDetail), "family")
		if x.Err != nil {
			return js.Value{}
		}
		if family.StrictEquals(m.afInet) {
			return x.Str("ipv4")
		}
		return x.Str("ipv6")
	})
}

func (m *socketAddressMod) flowlabel(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "get flowlabel", 102, 16, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Invoke(102, 26, x.GetK(102, 16, c.This, m.kHandle), "flowlabel", "this[kHandle].flowlabel")
	})
}

// inspectFn is [kInspect](depth, options): "SocketAddress " and toJSON() inspected a level down.
func (m *socketAddressMod) inspectFn(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "[nodejs.util.inspect.custom]", 106, 9, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		this, depth, options := c.This, c.Argument(0), c.Argument(1)
		if x.Lt(106, 15, depth, x.Number(0)) {
			return this
		}
		opts := inspectOptions(x, 110, options)
		json := x.Invoke(114, 42, this, "toJSON", "this.toJSON")
		s := x.Call(114, 29, m.inspect, js.Value{}, "inspect", json, opts)
		return x.Add(114, 12, x.Str("SocketAddress "), x.ToStr(114, 12, s))
	})
}

// inspectOptions is a custom inspect's { ...options, depth: options.depth == null ? null :
// options.depth - 1 } beginning on line.
func inspectOptions(x *goutil.Run, line int, options js.Value) js.Value {
	opts := x.Object()
	copyInto(x, line, 10, opts, options)
	depth := x.Get(line+1, 22, options, "depth")
	if x.Err != nil {
		return js.Value{}
	}
	if depth.IsNullish() {
		depth = x.Null()
	} else {
		d := x.Get(line+1, 53, options, "depth")
		depth = x.Do(line+1, 59, func() (js.Value, error) { return goutil.Sub(x.L.R, d, x.Number(1)) })
	}
	x.Fail(x.L.Define(opts, "depth", depth))
	return opts
}

func (m *socketAddressMod) clone(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "[messaging_clone_symbol]", 118, 24, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		handle := x.GetK(118, 24, c.This, m.kHandle)
		return x.New(cloneLit, x.New(handleLit, handle), x.Str("internal/socketaddress:InternalSocketAddress"))
	})
}

func (m *socketAddressMod) deserialize(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "[messaging_deserialize_symbol]", 125, 20, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		handle := x.Do(125, 20, func() (js.Value, error) { return goutil.Destructure(m.r, c.Argument(0), "handle", "") })
		x.SetK(126, 19, c.This, m.kHandle, handle)
		m.setDetail(x, c.This, handle, 127, 28, "handle.detail", false)
		return js.Value{}
	})
}

func (m *socketAddressMod) toJSON(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "toJSON", 137, 21, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		this := c.This
		return x.New(detailLit, x.Get(137, 21, this, "address"), x.Get(138, 18, this, "port"), x.Get(139, 20, this, "family"),
			x.Get(140, 23, this, "flowlabel"))
	})
}
