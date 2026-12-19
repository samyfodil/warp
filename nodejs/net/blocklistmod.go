package net

import (
	"fmt"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/messaging"
	"github.com/samyfodil/warp/nodejs/util"
)

// internal/blocklist: BlockList, the rules of a block_list BlockList handle, which takes addresses
// as strings or SocketAddresses, and InternalBlockList, which a clone's copy is made with.

const blockListScript = "node:internal/blocklist"

func init() { builtin.RegisterInternal("internal/blocklist", loadBlockList) }

// blockListMod is internal/blocklist in a Runtime.
type blockListMod struct {
	r *js.Runtime
	l *goutil.Lib
	f *goutil.Frames

	kHandle, owner                      js.Value
	socketAddress, kSocketAddressHandle js.Value
	isSocketAddress                     js.Value // SocketAddress.isSocketAddress as the class has it
	handleProto, bindingCheck           js.Value // the binding's BlockList.prototype and its check
	kInspect, inspect                   js.Value
	kClone, kDeserialize                js.Value

	isSocketAddressKey, checkKey js.PropKey
	marker                       messaging.Marker
	sa                           *socketAddressMod
}

var (
	addressLit = goutil.NewLiteral("address", "family")
	rulesLit   = goutil.NewLiteral("rules")
)

func loadBlockList(r *js.Runtime, module js.Value) error {
	m := &blockListMod{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, blockListScript)}
	hproto, err := handleProto(r, blockListKey{})
	if err := keepValue(&m.handleProto, hproto, err); err != nil {
		return err
	}
	check, err := m.l.Get(hproto, "check")
	if err := keepValue(&m.bindingCheck, check, err); err != nil {
		return err
	}
	if err := builtin.Take(r, m.l, builtin.Imp("internal/util", &m.kInspect, "customInspectSymbol"),
		builtin.Imp("internal/socketaddress", &m.socketAddress, "SocketAddress"),
		builtin.Imp("internal/socketaddress", &m.kSocketAddressHandle, "kHandle"),
		builtin.Imp("internal/worker/js_transferable", &m.kClone, "kClone"),
		builtin.Imp("internal/worker/js_transferable", &m.kDeserialize, "kDeserialize"),
		builtin.Imp("internal/util/inspect", &m.inspect, "inspect")); err != nil {
		return err
	}
	sa, ok := r.Data(socketAddressModKey{}).(*socketAddressMod)
	if !ok {
		return fmt.Errorf("internal/blocklist: internal/socketaddress is not loaded")
	}
	m.sa = sa
	isSA, err := m.l.Get(m.socketAddress, "isSocketAddress")
	if err := keepValue(&m.isSocketAddress, isSA, err); err != nil {
		return err
	}
	if m.isSocketAddressKey, err = r.PropKey("isSocketAddress"); err != nil {
		return err
	}
	if m.checkKey, err = r.PropKey("check"); err != nil {
		return err
	}
	if m.marker, err = messaging.MarkerOf(r); err != nil {
		return err
	}
	kHandle, err := r.NewSymbol("kHandle")
	if err := keepValue(&m.kHandle, kHandle, err); err != nil {
		return err
	}
	symbols, err := builtin.Binding(r, "symbols")
	if err != nil {
		return err
	}
	owner, err := m.l.Get(symbols, "owner_symbol")
	if err := keepValue(&m.owner, owner, err); err != nil {
		return err
	}
	cls, err := goutil.Class(r, "BlockList", 0, r.NewScopedFunction, m.construct)
	if err != nil {
		return err
	}
	method := goutil.NewMethod
	if err := goutil.DefineMethods(r, cls, method("isBlockList", "isBlockList", 1, m.isBlockList)); err != nil {
		return err
	}
	proto, err := m.l.Get(cls, "prototype")
	if err != nil {
		return err
	}
	if err := goutil.DefineMethods(r, proto,
		method(m.kInspect, "[nodejs.util.inspect.custom]", 2, m.inspectFn),
		method("addAddress", "addAddress", 1, m.addAddress), method("addRange", "addRange", 2, m.addRange),
		method("addSubnet", "addSubnet", 2, m.addSubnet), method("check", "check", 1, m.check),
		method("rules", "get rules", 0, m.rules), method(m.kClone, "[messaging_clone_symbol]", 0, m.clone),
		method(m.kDeserialize, "[messaging_deserialize_symbol]", 1, m.deserialize)); err != nil {
		return err
	}
	internal, err := goutil.Class(r, "InternalBlockList", 1, r.NewScopedFunction, m.constructInternal)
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
	exports, err := m.l.Scope("BlockList", cls, "InternalBlockList", internal)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// construct is new BlockList(): a handle of no rules, owned by the list.
func (m *blockListMod) construct(c js.FunctionCall) (js.Value, error) {
	this := c.This
	x := &goutil.Run{L: m.l, F: m.f, Name: "BlockList", Ctor: true}
	return js.Value{}, m.f.Construct("BlockList", 41, 5, this, func() error {
		m.mark(x, 41, this)
		handle := x.Do(42, 21, func() (js.Value, error) { return m.r.NewHostObject(m.handleProto, &blockList{}) })
		x.SetK(42, 19, this, m.kHandle, handle)
		x.SetK(43, 33, x.GetK(43, 9, this, m.kHandle), m.owner, this)
		return x.Err
	})
}

// constructInternal is new InternalBlockList(handle), the copy a clone of a BlockList is made with.
func (m *blockListMod) constructInternal(c js.FunctionCall) (js.Value, error) {
	this, handle := c.This, c.Argument(0)
	x := &goutil.Run{L: m.l, F: m.f, Name: "InternalBlockList", Ctor: true}
	return js.Value{}, m.f.Construct("InternalBlockList", 162, 5, this, func() error {
		m.mark(x, 162, this)
		x.SetK(163, 19, this, m.kHandle, handle)
		if !handle.IsUndefined() {
			x.SetK(165, 28, handle, m.owner, this)
		}
		return x.Err
	})
}

// mark is a constructor's markTransferMode(this, true, false) on line.
func (m *blockListMod) mark(x *goutil.Run, line int, this js.Value) {
	x.Do(line, 5, func() (js.Value, error) { return js.Value{}, m.marker.Mark(this, true, false) })
}

func (m *blockListMod) isBlockList(c js.FunctionCall) (js.Value, error) {
	if h, ok := m.r.OwnData(c.Argument(0).Raw(), m.kHandle.Raw()); ok {
		return m.r.Bool(!h.IsUndefined()), nil
	}
	return m.l.In(m.f, "isBlockList", 52, 19, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		value := c.Argument(0)
		if value.IsNullish() {
			return x.Bool(false)
		}
		return x.Bool(!x.GetK(52, 19, value, m.kHandle).IsUndefined())
	})
}

func (m *blockListMod) inspectFn(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "[nodejs.util.inspect.custom]", 56, 9, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		this, depth, options := c.This, c.Argument(0), c.Argument(1)
		if x.Lt(56, 15, depth, x.Number(0)) {
			return this
		}
		opts := inspectOptions(x, 60, options)
		list := x.New(rulesLit, x.Get(65, 19, this, "rules"))
		s := x.Call(64, 25, m.inspect, js.Value{}, "inspect", list, opts)
		return x.Add(64, 12, x.Str("BlockList "), x.ToStr(64, 12, s))
	})
}

// address is a method's `if (!SocketAddress.isSocketAddress(v)) { validateString(v, name);
// validateString(family, 'family'); v = new SocketAddress({ address: v, family }); }`: the test on
// line check-1, the validations on lines check and check+1, the construct at line:col.
func (m *blockListMod) address(x *goutil.Run, check, line, col int, v, family js.Value, name string) js.Value {
	if m.isSocketAddressAt(x, check-1, v) || x.Err != nil {
		return v
	}
	validateAt(m.r, x, check, 7, util.ValidateString, v, x.Str(name))
	validateAt(m.r, x, check+1, 7, util.ValidateString, family, x.Str("family"))
	return x.Construct(line, col, m.socketAddress, x.New(addressLit, v, family))
}

// isSocketAddressAt is SocketAddress.isSocketAddress(v) on line. While the class has its own function,
// that function's Go runs here, with no call made for it.
func (m *blockListMod) isSocketAddressAt(x *goutil.Run, line int, v js.Value) bool {
	if !m.intact() {
		return x.Invoke(line, 24, m.socketAddress, "isSocketAddress", "SocketAddress.isSocketAddress", v).ToBoolean()
	}
	return x.Do(line, 24, func() (js.Value, error) { return m.sa.isSocketAddressOf(m.socketAddress, v) }).ToBoolean()
}

// intact is whether SocketAddress.isSocketAddress is the class's own function, read with no code run.
func (m *blockListMod) intact() bool {
	f, ok := m.r.DataProperty(m.socketAddress.Raw(), m.isSocketAddressKey)
	return ok && f.SameObject(m.isSocketAddress.Raw())
}

// quickIsSocketAddress is v[kHandle] of internal/socketaddress where isSocketAddress would read it
// with no code run.
func (m *blockListMod) quickIsSocketAddress(v js.Value) (js.Value, bool) {
	if !m.intact() {
		return js.Value{}, false
	}
	return m.r.OwnData(v.Raw(), m.kSocketAddressHandle.Raw())
}

// familyArg is a method's `family = 'ipv4'`.
func familyArg(x *goutil.Run, c js.FunctionCall, i int) js.Value {
	if f := c.Argument(i); !f.IsUndefined() {
		return f
	}
	return x.Str("ipv4")
}

// handleCall is this[kHandle].method(...args) at line, the handle read at col and the method at mcol;
// args reads its arguments after the method.
func (m *blockListMod) handleCall(x *goutil.Run, this js.Value, line, col, mcol int, method string, args func() []js.Value) js.Value {
	h := x.GetK(line, col, this, m.kHandle)
	fn := x.Get(line, mcol, h, method)
	list := args()
	return x.CallFn(line, mcol, fn, h, "this[kHandle]."+method, list...)
}

func (m *blockListMod) addAddress(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "addAddress", 70, 24, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		address := m.address(x, 71, 73, 17, c.Argument(0), familyArg(x, c, 1), "address")
		m.handleCall(x, c.This, 78, 9, 19, "addAddress", func() []js.Value {
			return []js.Value{x.GetK(78, 37, address, m.kSocketAddressHandle)}
		})
		return js.Value{}
	})
}

func (m *blockListMod) addRange(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "addRange", 82, 24, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		family := familyArg(x, c, 2)
		start := m.address(x, 83, 85, 15, c.Argument(0), family, "start")
		end := m.address(x, 91, 93, 13, c.Argument(1), family, "end")
		ret := m.handleCall(x, c.This, 98, 21, 31, "addRange", func() []js.Value {
			return []js.Value{x.GetK(99, 12, start, m.kSocketAddressHandle), x.GetK(100, 10, end, m.kSocketAddressHandle)}
		})
		if x.Err == nil && ret.IsBool() && !ret.ToBoolean() {
			x.Do(102, 13, func() (js.Value, error) {
				return js.Value{}, nerrors.ThrowNew(m.r, "", "ERR_INVALID_ARG_VALUE", "start", start, "must come before end")
			})
		}
		return js.Value{}
	})
}

func (m *blockListMod) addSubnet(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "addSubnet", 106, 24, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		network := m.address(x, 107, 109, 17, c.Argument(0), familyArg(x, c, 2), "network")
		prefix := c.Argument(1)
		switch family := x.Get(114, 21, network, "family"); {
		case goutil.Is(family, "ipv4"):
			validateAt(m.r, x, 116, 9, util.ValidateInt32, prefix, x.Str("prefix"), x.Number(0), x.Number(32))
		case goutil.Is(family, "ipv6"):
			validateAt(m.r, x, 119, 9, util.ValidateInt32, prefix, x.Str("prefix"), x.Number(0), x.Number(128))
		}
		m.handleCall(x, c.This, 122, 9, 19, "addSubnet", func() []js.Value {
			return []js.Value{x.GetK(122, 36, network, m.kSocketAddressHandle), prefix}
		})
		return js.Value{}
	})
}

// check is check(address, family = 'ipv4'): whether a rule blocks the address; false for a string
// that is no address.
func (m *blockListMod) check(c js.FunctionCall) (js.Value, error) {
	if blocked, ok := m.quickCheck(c.This, c.Argument(0)); ok {
		return m.r.Bool(blocked), nil
	}
	return m.l.In(m.f, "check", 126, 24, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		address, family := c.Argument(0), familyArg(x, c, 1)
		if !m.isSocketAddressAt(x, 126, address) && x.Err == nil {
			validateAt(m.r, x, 127, 7, util.ValidateString, address, x.Str("address"))
			validateAt(m.r, x, 128, 7, util.ValidateString, family, x.Str("family"))
			if x.Err != nil {
				return js.Value{}
			}
			address = x.Construct(130, 19, m.socketAddress, x.New(addressLit, address, family))
			if _, ok := goutil.Thrown(x.Err); ok {
				x.Err = nil
				return x.Bool(false)
			}
		}
		blocked := m.handleCall(x, c.This, 139, 24, 34, "check", func() []js.Value {
			return []js.Value{x.GetK(139, 47, address, m.kSocketAddressHandle)}
		})
		return x.Bool(blocked.ToBoolean())
	})
}

// quickCheck is check(address) of a SocketAddress, answered here where no code can run for it: the
// two handles own data properties, isSocketAddress and the list handle's check as they were.
func (m *blockListMod) quickCheck(this, address js.Value) (blocked, ok bool) {
	h, ok := m.quickIsSocketAddress(address)
	if !ok {
		return false, false
	}
	d, _ := m.r.HostData(h)
	a, ok := d.(*socketAddress)
	if !ok {
		return false, false
	}
	lh, ok := m.r.OwnData(this.Raw(), m.kHandle.Raw())
	if !ok {
		return false, false
	}
	if f, ok := m.r.DataProperty(lh.Raw(), m.checkKey); !ok || !f.SameObject(m.bindingCheck.Raw()) {
		return false, false
	}
	d, _ = m.r.HostData(lh)
	l, ok := d.(*blockList)
	if !ok {
		return false, false
	}
	return l.check(a), true
}

func (m *blockListMod) rules(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "get rules", 143, 16, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Invoke(143, 26, x.GetK(143, 16, c.This, m.kHandle), "getRules", "this[kHandle].getRules")
	})
}

func (m *blockListMod) clone(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "[messaging_clone_symbol]", 147, 24, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		handle := x.GetK(147, 24, c.This, m.kHandle)
		return x.New(cloneLit, x.New(handleLit, handle), x.Str("internal/blocklist:InternalBlockList"))
	})
}

func (m *blockListMod) deserialize(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "[messaging_deserialize_symbol]", 154, 20, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		this := c.This
		handle := x.Do(154, 20, func() (js.Value, error) { return goutil.Destructure(m.r, c.Argument(0), "handle", "") })
		x.SetK(155, 19, this, m.kHandle, handle)
		x.SetK(156, 33, x.GetK(156, 9, this, m.kHandle), m.owner, this)
		return js.Value{}
	})
}
