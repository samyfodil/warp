package child_process

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
	"github.com/samyfodil/warp/nodejs/util"
)

// lib/internal/child_process.js's IPC channel: Control, setupChannel with the closures it puts on
// the target (send, _send, disconnect, _disconnect) and the channel (onread), and handleConversion,
// which turns the handles send passes into what the other end makes of them.

const channelDeprecationMsg = "_channel is deprecated. Use ChildProcess.channel instead."

// The private fields of Control.
var (
	pChannel = js.NewPrivate("#channel")
	pRefs    = js.NewPrivate("#refs")
	pRefSet  = js.NewPrivate("#refExplicitlySet")
)

var (
	// setupChannel's closures' scope: its arguments and variables.
	chScopeLit    = goutil.NewLiteral("target", "channel", "control", "pendingHandle", "parseChannelMessages", "writeChannelMessage", "emit")
	emptyLit      = goutil.NewLiteral()
	socketsLit    = goutil.NewLiteral("got", "send")
	cmdLit        = goutil.NewLiteral("cmd")
	swallowLit    = goutil.NewLiteral("swallowErrors")
	handleMsgLit  = goutil.NewLiteral("cmd", "type", "msg")
	queueLit      = goutil.NewLiteral("callback", "handle", "options", "message")
	pendingLit    = goutil.NewLiteral("callback", "message", "handle", "options", "retransmissions")
	completeLit   = goutil.NewLiteral("control", "callback")
	emitErrLit    = goutil.NewLiteral("self", "ex")
	finishLit     = goutil.NewLiteral("fired", "channel", "target")
	gotEmitLit    = goutil.NewLiteral("scope", "message")
	netSocketLit  = goutil.NewLiteral("handle", "readable", "writable")
	socketItemLit = goutil.NewLiteral("socket")
	emitScopeLit  = goutil.NewLiteral("emit", "server")
)

func (m *cpMod) makeControl() error {
	m.ctlMethods = map[string]js.Value{}
	ctl, err := m.class("Control", 1, m.controlCtor, m.ctlMethods, []classMethod{
		{"refCounted", 0, m.ctlRefCounted}, {"unrefCounted", 0, m.ctlUnrefCounted},
		{"ref", 0, m.ctlRef}, {"unref", 0, m.ctlUnref},
	})
	if err != nil {
		return err
	}
	m.control = ctl
	proto, err := ctl.Get("prototype")
	if err != nil {
		return err
	}
	fd, err := m.r.NewScopedMethod("get fd", 0, m.ctlFd)
	if err != nil {
		return err
	}
	if err := proto.DefineAccessorProperty("fd", fd, js.Value{}, false, true); err != nil {
		return err
	}
	return m.makeHandleConversion()
}

// controlCtor is Control's constructor(channel).
func (m *cpMod) controlCtor(c js.FunctionCall) (js.Value, error) {
	channel := c.Argument(0)
	return m.construct(m.fi, "Control", 542, 5, func(x *goutil.Run) js.Value {
		this := x.Do(542, 5, func() (js.Value, error) { return m.r.Construct(m.eventEmitter, c.NewTarget) })
		if x.Err != nil {
			return js.Value{}
		}
		x.Fail(this.SetPrivate(pChannel, x.Null()))
		x.Fail(this.SetPrivate(pRefs, x.Number(0)))
		x.Fail(this.SetPrivate(pRefSet, x.Bool(false)))
		m.setPrivate(x, 543, 10, this, pChannel, "#channel", channel)
		x.SetK(544, 28, this, m.kPendingMessages, x.Array())
		return this
	})
}

// private is o.#name, read at line:col.
func (m *cpMod) private(x *goutil.Run, line, col int, o js.Value, p js.Private, name string) js.Value {
	return x.Do(line, col, func() (js.Value, error) {
		if !o.IsObject() || !o.HasPrivate(p) {
			return js.Value{}, m.r.ThrowTypeError("Cannot read private member %s from an object whose class did not declare it", name)
		}
		return o.GetPrivate(p)
	})
}

// setPrivate is o.#name = v at line:col.
func (m *cpMod) setPrivate(x *goutil.Run, line, col int, o js.Value, p js.Private, name string, v js.Value) {
	x.Do(line, col, func() (js.Value, error) {
		if !o.IsObject() || !o.HasPrivate(p) {
			return js.Value{}, m.r.ThrowTypeError("Cannot write private member %s to an object whose class did not declare it", name)
		}
		return js.Value{}, o.SetPrivate(p, v)
	})
}

// ctlCount is ++this.#refs (by 1) or --this.#refs (by -1) at line:col, and the channel's ref or
// unref, called at callCol of the next line, when the count reaches to and no state was asked for.
func (m *cpMod) ctlCount(this js.Value, name string, line, by, to int, method string) (js.Value, error) {
	return m.run(m.fi, name, line, 9, this, m.ctlMethods[name], func(x *goutil.Run) js.Value {
		n := x.Num(line, 9, m.private(x, line, 16, this, pRefs, "#refs")) + float64(by)
		m.setPrivate(x, line, 9, this, pRefs, "#refs", x.Number(n))
		if x.Err == nil && n == float64(to) && !m.private(x, line, 37, this, pRefSet, "#refExplicitlySet").ToBoolean() {
			x.Invoke(line+1, 21, m.private(x, line+1, 12, this, pChannel, "#channel"), method, "this.#channel."+method)
		}
		return js.Value{}
	})
}

func (m *cpMod) ctlRefCounted(c js.FunctionCall) (js.Value, error) {
	return m.ctlCount(c.This, "refCounted", 552, 1, 1, "ref")
}

func (m *cpMod) ctlUnrefCounted(c js.FunctionCall) (js.Value, error) {
	return m.ctlCount(c.This, "unrefCounted", 558, -1, 0, "unref")
}

// ctlExplicit is ref() or unref(): this.#refExplicitlySet = true and the channel's method, on line.
func (m *cpMod) ctlExplicit(this js.Value, method string, line int) (js.Value, error) {
	return m.run(m.fi, method, line, 28, this, m.ctlMethods[method], func(x *goutil.Run) js.Value {
		m.setPrivate(x, line, 10, this, pRefSet, "#refExplicitlySet", x.Bool(true))
		x.Invoke(line+1, 19, m.private(x, line+1, 10, this, pChannel, "#channel"), method, "this.#channel."+method)
		return js.Value{}
	})
}

func (m *cpMod) ctlRef(c js.FunctionCall) (js.Value, error) { return m.ctlExplicit(c.This, "ref", 564) }
func (m *cpMod) ctlUnref(c js.FunctionCall) (js.Value, error) {
	return m.ctlExplicit(c.This, "unref", 569)
}

// ctlFd is Control's get fd().
func (m *cpMod) ctlFd(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.run(m.fi, "get fd", 574, 17, this, js.Value{}, func(x *goutil.Run) js.Value {
		if !m.private(x, 574, 17, this, pChannel, "#channel").ToBoolean() {
			return js.Value{}
		}
		return x.Get(574, 42, m.private(x, 574, 33, this, pChannel, "#channel"), "fd")
	})
}

// setupChannelFn is setupChannel(target, channel, serializationMode).
func (m *cpMod) setupChannelFn(c js.FunctionCall) (js.Value, error) {
	target, channel, mode := c.Argument(0), c.Argument(1), c.Argument(2)
	return m.run(m.fi, "setupChannel", 583, 19, c.This, m.fn["setupChannel"], func(x *goutil.Run) js.Value {
		return m.setupChannelBody(x, target, channel, mode)
	})
}

// setupChannel is setupChannel(target, channel, serializationMode) called from Go.
func (m *cpMod) setupChannel(target, channel, mode js.Value) (js.Value, error) {
	return m.run(m.fi, "setupChannel", 583, 19, js.Value{}, m.fn["setupChannel"], func(x *goutil.Run) js.Value {
		return m.setupChannelBody(x, target, channel, mode)
	})
}

func (m *cpMod) setupChannelBody(x *goutil.Run, target, channel, mode js.Value) js.Value {
	control := x.Construct(583, 19, m.control, channel)
	x.Set(584, 18, target, "channel", control)
	x.SetK(585, 26, target, m.kChannelHandle, channel)
	if x.Err != nil {
		return js.Value{}
	}
	scope := x.New(chScopeLit, target, channel, control, x.Null(), js.Value{}, js.Value{}, js.Value{})
	x.Fail(m.l.Set(scope, "emit", x.Closure(&m.emitT, "emit", 3, m.chEmitFn, scope, true)))
	msg, code := m.l.Key(channelDeprecationMsg), m.l.Key("DEP0129")
	get := x.Closure(&m.chGetT, "", 0, m.chGetFn, scope, false)
	getter := x.Do(589, 10, func() (js.Value, error) { return util.Deprecate(m.r, get, msg, code) })
	set := x.Closure(&m.chSetT, "", 1, m.chSetFn, scope, false)
	setter := x.Do(592, 10, func() (js.Value, error) { return util.Deprecate(m.r, set, msg, code) })
	x.Do(587, 3, func() (js.Value, error) {
		return js.Value{}, target.DefineAccessorProperty("_channel", getter, setter, false, true)
	})
	x.Set(599, 23, target, "_handleQueue", x.Null())
	x.Set(600, 26, target, "_pendingMessage", x.Null())
	if x.Err != nil {
		return js.Value{}
	}
	ser := m.serialization
	if ser.IsUndefined() {
		ser = x.Do(603, 21, func() (js.Value, error) { return builtin.Require(m.r, "internal/child_process/serialization") })
		if x.Err != nil {
			return js.Value{}
		}
		m.serialization = ser.Keep()
	}
	modeObj := x.GetK(608, 20, ser, mode)
	if x.Err == nil && modeObj.IsNullish() {
		x.Do(605, 5, func() (js.Value, error) {
			return js.Value{}, m.r.ThrowTypeError("Cannot destructure property 'initMessageChannel' of 'serialization[serializationMode]' as it is %s.", modeObj.String())
		})
	}
	init := x.Get(605, 5, modeObj, "initMessageChannel")
	x.Fail(m.l.Set(scope, "parseChannelMessages", x.Get(606, 5, modeObj, "parseChannelMessages")))
	x.Fail(m.l.Set(scope, "writeChannelMessage", x.Get(607, 5, modeObj, "writeChannelMessage")))
	x.Call(611, 3, init, js.Value{}, "initMessageChannel", channel)
	x.Set(612, 25, channel, "pendingHandle", x.Null())
	x.Set(613, 18, channel, "onread", x.Closure(&m.onreadT, "", 1, m.onreadFn, scope, true))
	x.Set(649, 19, channel, "sockets", x.New(socketsLit, x.New(emptyLit), x.New(emptyLit)))
	x.Invoke(652, 10, target, "on", "target.on", x.Str("internalMessage"), x.Closure(&m.internalMsgT, "", 2, m.internalMessageFn, scope, true))
	x.Invoke(718, 10, target, "on", "target.on", x.Str("newListener"), x.Closure(&m.newListenerT, "", 0, m.newListenerFn, scope, true))
	x.Set(736, 15, target, "send", x.Closure(&m.sendT, "", 4, m.sendFn, scope, true))
	x.Set(762, 16, target, "_send", x.Closure(&m.sendInnerT, "", 4, m.sendInnerFn, scope, true))
	x.Set(899, 20, target, "connected", x.Bool(true))
	x.Set(901, 21, target, "disconnect", x.Closure(&m.disconnectT, "", 0, m.disconnectFn, scope, true))
	x.Set(917, 22, target, "_disconnect", x.Closure(&m.disconnectInnerT, "", 0, m.disconnectInnerFn, scope, true))
	x.Invoke(968, 11, channel, "readStart", "channel.readStart")
	return control
}

// chGetFn is the _channel getter's () => { return target.channel; }.
func (m *cpMod) chGetFn(c js.FunctionCall) (js.Value, error) {
	scope := c.Data
	return m.run(m.fi, "", 590, 21, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Get(590, 21, m.l.Var(scope, "target"), "channel")
	})
}

// chSetFn is the _channel setter's (val) => { target.channel = val; }.
func (m *cpMod) chSetFn(c js.FunctionCall) (js.Value, error) {
	scope, val := c.Data, c.Argument(0)
	return m.run(m.fi, "", 593, 22, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		x.Set(593, 22, m.l.Var(scope, "target"), "channel", val)
		return js.Value{}
	})
}

// onreadFn is channel.onread = function(arrayBuffer).
func (m *cpMod) onreadFn(c js.FunctionCall) (js.Value, error) {
	scope, this, arrayBuffer := c.Data, c.This, c.Argument(0)
	return m.run(m.fi, "channel.onread", 614, 32, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		channel, target := m.l.Var(scope, "channel"), m.l.Var(scope, "target")
		recvHandle := x.Get(614, 32, channel, "pendingHandle")
		x.Set(615, 27, channel, "pendingHandle", x.Null())
		if x.Err != nil {
			return js.Value{}
		}
		if !arrayBuffer.ToBoolean() {
			x.Set(639, 22, this, "buffering", x.Bool(false))
			x.Invoke(640, 14, target, "disconnect", "target.disconnect")
			x.Set(641, 22, channel, "onread", m.nop)
			x.Invoke(642, 15, channel, "close", "channel.close")
			x.Set(643, 22, target, "channel", x.Null())
			m.maybeClose(x, 644, 7, target)
			return js.Value{}
		}
		nread, offset, err := streambase.ReadState(m.r)
		if err != nil {
			x.Fail(err)
			return js.Value{}
		}
		pool := x.Construct(619, 20, m.uint8Array, arrayBuffer, x.Number(float64(offset)), x.Number(float64(nread)))
		if recvHandle.ToBoolean() {
			x.Fail(m.l.Set(scope, "pendingHandle", recvHandle))
		}
		messages := x.Call(623, 29, m.l.Var(scope, "parseChannelMessages"), js.Value{}, "parseChannelMessages", channel, pool)
		if x.Err != nil {
			return js.Value{}
		}
		site := m.fi.Site("channel.onread", 623, 18)
		x.Fail(m.r.ForOfAt(messages, js.ForOfSites{Iterator: site, Next: site, Close: site}, func(message js.Value) error {
			if m.isInternal(x, 627, 13, message) {
				if goutil.Is(x.Get(628, 23, message, "cmd"), "NODE_HANDLE") {
					m.handleMessage(x, 629, 13, scope, message, m.l.Var(scope, "pendingHandle"), true)
					x.Fail(m.l.Set(scope, "pendingHandle", x.Null()))
				} else {
					m.handleMessage(x, 632, 13, scope, message, js.Value{}, true)
				}
			} else {
				m.handleMessage(x, 635, 11, scope, message, js.Value{}, false)
			}
			err := x.Err
			x.Err = nil
			return err
		}))
		return js.Value{}
	})
}

// isInternal is isInternal(message), called at line:col: a message of node's own (a NODE_ cmd).
func (m *cpMod) isInternal(x *goutil.Run, line, col int, message js.Value) bool {
	if x.Err != nil || message.IsNull() || !message.IsObject() || message.IsFunction() {
		return false
	}
	return x.Do(line, col, func() (js.Value, error) {
		return m.run(m.fi, "isInternal", 976, 26, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
			if !x.Get(976, 26, message, "cmd").IsString() {
				return x.Bool(false)
			}
			if !x.Gt(977, 30, x.Get(977, 23, x.Get(977, 19, message, "cmd"), "length"), x.Number(5)) {
				return x.Bool(false)
			}
			s := x.ToStr(978, 11, x.Get(978, 40, message, "cmd"))
			return x.Bool(x.Err == nil && len(s.String()) >= 5 && s.String()[:5] == "NODE_")
		})
	}).ToBoolean()
}

// handleMessage is handleMessage(message, handle, internal), called at line:col.
func (m *cpMod) handleMessage(x *goutil.Run, line, col int, scope, message, handle js.Value, internal bool) {
	x.Do(line, col, func() (js.Value, error) {
		return m.run(m.fi, "handleMessage", 960, 17, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
			if !x.Get(960, 17, m.l.Var(scope, "target"), "channel").ToBoolean() {
				return js.Value{}
			}
			name := "message"
			if internal {
				name = "internalMessage"
			}
			return x.Invoke(965, 13, m.process(), "nextTick", "process.nextTick", m.l.Var(scope, "emit"), x.Str(name), message, handle)
		})
	})
}

// chEmitFn is setupChannel's function emit(event, message, handle).
func (m *cpMod) chEmitFn(c js.FunctionCall) (js.Value, error) {
	scope, event, message, handle := c.Data, c.Argument(0), c.Argument(1), c.Argument(2)
	return m.run(m.fi, "emit", 948, 47, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		target := m.l.Var(scope, "target")
		if goutil.Is(event, "internalMessage") || x.Invoke(948, 47, target, "listenerCount", "target.listenerCount", x.Str("message")).ToBoolean() {
			x.Emit(949, 14, target, "target.emit", event, message, handle)
			return js.Value{}
		}
		pending := x.GetK(954, 21, x.Get(954, 14, target, "channel"), m.kPendingMessages)
		x.Prim(953, 5, m.push, pending, x.Array(event, message, handle))
		return js.Value{}
	})
}

// internalMessageFn is setupChannel's target.on('internalMessage', function(message, handle)).
func (m *cpMod) internalMessageFn(c js.FunctionCall) (js.Value, error) {
	scope, this, message, handle := c.Data, c.This, c.Argument(0), c.Argument(1)
	return m.run(m.fi, "", 654, 17, this, js.Value{}, func(x *goutil.Run) js.Value {
		target := m.l.Var(scope, "target")
		if goutil.Is(x.Get(654, 17, message, "cmd"), "NODE_HANDLE_ACK") || goutil.Is(x.Get(655, 17, message, "cmd"), "NODE_HANDLE_NACK") {
			m.handleAck(x, target, message)
			return js.Value{}
		}
		if x.Err != nil || !goutil.Is(x.Get(691, 17, message, "cmd"), "NODE_HANDLE") {
			return js.Value{}
		}
		if !handle.ToBoolean() {
			return x.Invoke(697, 21, target, "_send", "target._send", x.New(cmdLit, x.Str("NODE_HANDLE_NACK")), x.Null(), x.Bool(true))
		}
		x.Invoke(703, 12, target, "_send", "target._send", x.New(cmdLit, x.Str("NODE_HANDLE_ACK")), x.Null(), x.Bool(true))
		obj := x.GetK(705, 33, m.handleConversion, x.Get(705, 42, message, "type"))
		if goutil.Is(x.Get(708, 17, m.process(), "platform"), "win32") {
			x.Invoke(709, 14, handle, "setSimultaneousAccepts", "handle.setSimultaneousAccepts", x.Bool(false))
		}
		got := x.Get(713, 9, obj, "got")
		emit := x.Closure(&m.gotEmitT, "", 1, m.gotEmitFn, x.New(gotEmitLit, scope, message), false)
		x.Invoke(713, 13, got, "call", "obj.got.call", this, message, handle, emit)
		return js.Value{}
	})
}

// handleAck is the internalMessage listener on a NODE_HANDLE_ACK or NODE_HANDLE_NACK: the next
// handle may go.
func (m *cpMod) handleAck(x *goutil.Run, target, message js.Value) {
	if x.Get(657, 18, target, "_pendingMessage").ToBoolean() {
		if goutil.Is(x.Get(658, 21, message, "cmd"), "NODE_HANDLE_ACK") {
			m.closePendingHandle(x, 659, 11, target)
		} else {
			pm := x.Get(660, 27, target, "_pendingMessage")
			n := x.Num(660, 58, x.Get(660, 43, pm, "retransmissions"))
			x.Set(660, 58, pm, "retransmissions", x.Number(n+1))
			if x.Err == nil && n == 3 {
				m.closePendingHandle(x, 662, 11, target)
				x.Invoke(663, 19, m.process(), "emitWarning", "process.emitWarning",
					x.Str("Handle did not reach the receiving process correctly"), x.Str("SentHandleNotReceivedWarning"))
			}
		}
	}
	m.assert(x, 668, 7, m.isArrayAt(x, 668, 14, x.Get(668, 34, target, "_handleQueue")))
	queue := x.Get(669, 28, target, "_handleQueue")
	x.Set(670, 27, target, "_handleQueue", x.Null())
	if x.Get(672, 18, target, "_pendingMessage").ToBoolean() {
		send := x.Get(673, 16, target, "_send")
		msg := x.Get(673, 45, x.Get(673, 29, target, "_pendingMessage"), "message")
		h := x.Get(674, 45, x.Get(674, 29, target, "_pendingMessage"), "handle")
		o := x.Get(675, 45, x.Get(675, 29, target, "_pendingMessage"), "options")
		cb := x.Get(676, 45, x.Get(676, 29, target, "_pendingMessage"), "callback")
		x.CallFn(673, 16, send, target, "target._send", msg, h, o, cb)
	}
	for i := 0; below(x, 679, 25, 33, i, queue); i++ {
		args := x.GetK(680, 27, queue, index(x, i))
		send := x.Get(681, 16, target, "_send")
		msg, h := x.Get(681, 27, args, "message"), x.Get(681, 41, args, "handle")
		o, cb := x.Get(681, 54, args, "options"), x.Get(681, 68, args, "callback")
		x.CallFn(681, 16, send, target, "target._send", msg, h, o, cb)
	}
	if !x.Get(685, 19, target, "connected").ToBoolean() && x.Get(685, 39, target, "channel").ToBoolean() &&
		!x.Get(685, 58, target, "_handleQueue").ToBoolean() {
		x.Invoke(686, 16, target, "_disconnect", "target._disconnect")
	}
}

// gotEmitFn is the internalMessage listener's (handle) => { handleMessage(message.msg, handle,
// isInternal(message.msg)); }.
func (m *cpMod) gotEmitFn(c js.FunctionCall) (js.Value, error) {
	data, handle := c.Data, c.Argument(0)
	return m.run(m.fi, "", 714, 29, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		scope, message := m.l.Var(data, "scope"), m.l.Var(data, "message")
		msg := x.Get(714, 29, message, "msg")
		internal := m.isInternal(x, 714, 42, x.Get(714, 61, message, "msg"))
		m.handleMessage(x, 714, 7, scope, msg, handle, internal)
		return js.Value{}
	})
}

// newListenerFn is setupChannel's target.on('newListener', function()).
func (m *cpMod) newListenerFn(c js.FunctionCall) (js.Value, error) {
	scope := c.Data
	return m.run(m.fi, "", 720, 13, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		flush := x.Closure(&m.flushPendingT, "", 0, m.flushPendingFn, scope, false)
		return x.Invoke(720, 13, m.process(), "nextTick", "process.nextTick", flush)
	})
}

// flushPendingFn is the newListener listener's process.nextTick(() => {...}): the messages that
// came while 'message' had no listener.
func (m *cpMod) flushPendingFn(c js.FunctionCall) (js.Value, error) {
	scope := c.Data
	return m.run(m.fi, "", 721, 19, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		target := m.l.Var(scope, "target")
		if !x.Get(721, 19, target, "channel").ToBoolean() ||
			!x.Invoke(721, 38, target, "listenerCount", "target.listenerCount", x.Str("message")).ToBoolean() {
			return js.Value{}
		}
		messages := x.GetK(724, 38, x.Get(724, 31, target, "channel"), m.kPendingMessages)
		length := x.Get(725, 15, messages, "length")
		if x.Err != nil || !length.ToBoolean() {
			return js.Value{}
		}
		for i := 0; x.Err == nil && x.Lt(728, 25, index(x, i), length); i++ {
			emit := x.Get(729, 29, target, "emit")
			x.Prim(729, 9, m.reflectApply, emit, target, x.GetK(729, 51, messages, index(x, i)))
		}
		x.SetK(732, 40, x.Get(732, 14, target, "channel"), m.kPendingMessages, x.Array())
		return js.Value{}
	})
}

// sendFn is setupChannel's target.send = function(message, handle, options, callback).
func (m *cpMod) sendFn(c js.FunctionCall) (js.Value, error) {
	this := c.This
	message, handle, options, callback := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
	return m.run(m.fi, "target.send", 745, 7, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		switch {
		case handle.IsFunction():
			callback, handle, options = handle, js.Value{}, js.Value{}
		case options.IsFunction():
			callback, options = options, js.Value{}
		case !options.IsUndefined():
			m.validate(x, 745, 7, util.ValidateObject, options, x.Str("options"))
		}
		opts := x.New(swallowLit, x.Bool(false))
		x.Do(748, 39, func() (js.Value, error) { return js.Value{}, opts.CopyDataProperties(options) })
		if x.Get(750, 14, this, "connected").ToBoolean() {
			return x.Invoke(751, 19, this, "_send", "this._send", message, handle, opts, callback)
		}
		if x.Err != nil {
			return js.Value{}
		}
		ex := m.newCode(x, 753, 16, "ERR_IPC_CHANNEL_CLOSED")
		if callback.IsFunction() {
			x.Invoke(755, 15, m.process(), "nextTick", "process.nextTick", callback, ex)
		} else {
			emit := x.Closure(&m.sendErrorT, "", 0, m.sendErrorFn, x.New(emitErrLit, this, ex), false)
			x.Invoke(757, 15, m.process(), "nextTick", "process.nextTick", emit)
		}
		return x.Bool(false)
	})
}

// sendErrorFn is send's process.nextTick(() => this.emit('error', ex)).
func (m *cpMod) sendErrorFn(c js.FunctionCall) (js.Value, error) {
	return m.emitError(c, 757, 35)
}

// writeErrorFn is _send's process.nextTick(() => this.emit('error', ex)).
func (m *cpMod) writeErrorFn(c js.FunctionCall) (js.Value, error) {
	return m.emitError(c, 881, 39)
}

func (m *cpMod) emitError(c js.FunctionCall, line, col int) (js.Value, error) {
	scope := c.Data
	return m.run(m.fi, "", line, col, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Emit(line, col, m.l.Var(scope, "self"), "this.emit", x.Str("error"), m.l.Var(scope, "ex"))
	})
}

// sendInnerFn is setupChannel's target._send = function(message, handle, options, callback).
func (m *cpMod) sendInnerFn(c js.FunctionCall) (js.Value, error) {
	scope, this := c.Data, c.This
	message, handle, options, callback := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
	return m.run(m.fi, "target._send", 763, 5, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		target, channel, control := m.l.Var(scope, "target"), m.l.Var(scope, "channel"), m.l.Var(scope, "control")
		m.assert(x, 763, 5, x.Get(763, 17, this, "connected").ToBoolean() || x.Get(763, 35, this, "channel").ToBoolean())
		throw := func(e js.Value) js.Value {
			if x.Err == nil {
				x.Fail(m.r.Throw(e))
			}
			return js.Value{}
		}
		if x.Err != nil {
			return js.Value{}
		}
		if message.IsUndefined() {
			return throw(m.newCode(x, 766, 13, "ERR_MISSING_ARGS", x.Str("message")))
		}
		if !message.IsString() && !message.IsNumber() && !message.IsBool() && (!message.IsObject() || message.IsFunction()) && !message.IsNull() {
			types := x.Array(x.Str("string"), x.Str("object"), x.Str("number"), x.Str("boolean"))
			return throw(m.newCode(x, 776, 13, "ERR_INVALID_ARG_TYPE", x.Str("message"), types, message))
		}
		if options.IsBool() {
			options = x.New(swallowLit, options)
		}
		var obj js.Value
		if handle.ToBoolean() {
			message = x.New(handleMsgLit, x.Str("NODE_HANDLE"), x.Null(), message)
			var typ string
			switch {
			case x.InstanceOf(796, 18, handle, x.Get(796, 33, m.net, "Socket")):
				typ = "net.Socket"
			case x.InstanceOf(798, 25, handle, x.Get(798, 40, m.net, "Server")):
				typ = "net.Server"
			case x.InstanceOf(800, 25, handle, m.tcp) || x.InstanceOf(800, 50, handle, m.pipe):
				typ = "net.Native"
			case x.InstanceOf(802, 25, handle, x.Get(802, 42, m.dgram, "Socket")):
				typ = "dgram.Socket"
			case x.InstanceOf(804, 25, handle, m.udp):
				typ = "dgram.Native"
			default:
				return throw(m.newCode(x, 807, 15, "ERR_INVALID_HANDLE_TYPE"))
			}
			x.Set(797+2*indexOf(typ), 22, message, "type", x.Str(typ))
			if q := x.Get(811, 16, this, "_handleQueue"); x.Err == nil && q.ToBoolean() {
				queue := x.Get(812, 33, this, "_handleQueue")
				x.Prim(812, 9, m.push, queue, x.New(queueLit, callback, handle, options, x.Get(816, 28, message, "msg")))
				return x.Bool(goutil.IsNumber(x.Get(818, 34, x.Get(818, 21, this, "_handleQueue"), "length"), 1))
			}
			obj = x.GetK(821, 29, m.handleConversion, x.Get(821, 38, message, "type"))
			send := x.Get(824, 60, x.GetK(824, 45, m.handleConversion, x.Get(824, 54, message, "type")), "send")
			handle = x.Prim(824, 16, m.reflectApply, send, target, x.Array(message, handle, options))
			if x.Err == nil && !handle.ToBoolean() {
				message = x.Get(830, 27, message, "msg")
			}
			if x.Get(833, 15, obj, "simultaneousAccepts").ToBoolean() && goutil.Is(x.Get(833, 46, m.process(), "platform"), "win32") {
				x.Invoke(834, 16, handle, "setSimultaneousAccepts", "handle.setSimultaneousAccepts", x.Bool(true))
			}
		} else if q := x.Get(836, 21, this, "_handleQueue"); x.Err == nil && q.ToBoolean() &&
			!(message.ToBoolean() && (goutil.Is(x.Get(837, 38, message, "cmd"), "NODE_HANDLE_ACK") ||
				goutil.Is(x.Get(838, 38, message, "cmd"), "NODE_HANDLE_NACK"))) {
			queue := x.Get(840, 31, this, "_handleQueue")
			x.Prim(840, 7, m.push, queue, x.New(queueLit, callback, x.Null(), options, message))
			return x.Bool(goutil.IsNumber(x.Get(846, 32, x.Get(846, 19, this, "_handleQueue"), "length"), 1))
		}
		req := x.Construct(849, 17, m.writeWrap)
		err := x.Call(851, 17, m.l.Var(scope, "writeChannelMessage"), js.Value{}, "writeChannelMessage", channel, req, message, handle)
		if x.Err != nil {
			return js.Value{}
		}
		wasAsyncWrite, e := streambase.LastWriteWasAsync(m.r)
		x.Fail(e)
		if goutil.IsNumber(err, 0) {
			if handle.ToBoolean() {
				if !x.Get(856, 14, this, "_handleQueue").ToBoolean() {
					x.Set(856, 27, this, "_handleQueue", x.Array())
				}
				if !obj.IsNullish() && x.Get(857, 18, obj, "postSend").ToBoolean() {
					x.Invoke(858, 15, obj, "postSend", "obj.postSend", message, handle, options, callback, target)
				}
			}
			if wasAsyncWrite {
				done := x.Closure(&m.writeDoneT, "", 0, m.writeDoneFn, x.New(completeLit, control, callback), false)
				x.Set(862, 24, req, "oncomplete", done)
				x.Invoke(867, 17, control, "refCounted", "control.refCounted")
			} else if callback.IsFunction() {
				x.Invoke(869, 17, m.process(), "nextTick", "process.nextTick", callback, x.Null())
			}
		} else {
			if !obj.IsNullish() && x.Get(873, 16, obj, "postSend").ToBoolean() {
				x.Invoke(874, 13, obj, "postSend", "obj.postSend", message, handle, options, callback)
			}
			if !x.Get(876, 20, options, "swallowErrors").ToBoolean() && x.Err == nil {
				ex := x.Construct(877, 20, m.errnoException, err, x.Str("write"))
				if callback.IsFunction() {
					x.Invoke(879, 19, m.process(), "nextTick", "process.nextTick", callback, ex)
				} else {
					emit := x.Closure(&m.writeErrorT, "", 0, m.writeErrorFn, x.New(emitErrLit, this, ex), false)
					x.Invoke(881, 19, m.process(), "nextTick", "process.nextTick", emit)
				}
			}
		}
		return x.Bool(x.Lt(887, 35, x.Get(887, 20, channel, "writeQueueSize"), x.Number(65536*2)))
	})
}

// indexOf is the place of typ in _send's if chain over the handle's kind.
func indexOf(typ string) int {
	for i, t := range []string{"net.Socket", "net.Server", "net.Native", "dgram.Socket", "dgram.Native"} {
		if t == typ {
			return i
		}
	}
	return 0
}

// writeDoneFn is _send's req.oncomplete = () => {...}: an asynchronous write is done.
func (m *cpMod) writeDoneFn(c js.FunctionCall) (js.Value, error) {
	scope := c.Data
	return m.run(m.fi, "", 863, 19, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		x.Invoke(863, 19, m.l.Var(scope, "control"), "unrefCounted", "control.unrefCounted")
		if callback := m.l.Var(scope, "callback"); callback.IsFunction() {
			x.Call(865, 13, callback, js.Value{}, "callback", x.Null())
		}
		return js.Value{}
	})
}

// disconnectFn is setupChannel's target.disconnect = function().
func (m *cpMod) disconnectFn(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.run(m.fi, "target.disconnect", 902, 15, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		if !x.Get(902, 15, this, "connected").ToBoolean() {
			if x.Err != nil {
				return js.Value{}
			}
			emit := x.Get(903, 12, this, "emit")
			e := m.newCode(x, 903, 26, "ERR_IPC_DISCONNECTED")
			x.CallFn(903, 12, emit, this, "this.emit", x.Str("error"), e)
			return js.Value{}
		}
		x.Set(908, 20, this, "connected", x.Bool(false))
		if x.Err == nil && !x.Get(913, 15, this, "_handleQueue").ToBoolean() {
			x.Invoke(914, 12, this, "_disconnect", "this._disconnect")
		}
		return js.Value{}
	})
}

// disconnectInnerFn is setupChannel's target._disconnect = function().
func (m *cpMod) disconnectInnerFn(c js.FunctionCall) (js.Value, error) {
	scope, this := c.Data, c.This
	return m.run(m.fi, "target._disconnect", 918, 5, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		channel, target := m.l.Var(scope, "channel"), m.l.Var(scope, "target")
		m.assert(x, 918, 5, x.Get(918, 17, this, "channel").ToBoolean())
		x.Set(921, 18, this, "channel", x.Null())
		x.SetK(922, 26, this, m.kChannelHandle, x.Null())
		if x.Get(924, 14, this, "_pendingMessage").ToBoolean() {
			m.closePendingHandle(x, 925, 7, this)
		}
		if x.Err != nil {
			return js.Value{}
		}
		finish := x.Closure(&m.finishT, "finish", 0, m.finishFn, x.New(finishLit, x.Bool(false), channel, target), true)
		if x.Get(937, 17, channel, "buffering").ToBoolean() {
			x.Invoke(938, 12, this, "once", "this.once", x.Str("message"), finish)
			x.Invoke(939, 12, this, "once", "this.once", x.Str("internalMessage"), finish)
			return js.Value{}
		}
		x.Invoke(944, 13, m.process(), "nextTick", "process.nextTick", finish)
		return js.Value{}
	})
}

// finishFn is _disconnect's function finish(): close the channel and say so, once.
func (m *cpMod) finishFn(c js.FunctionCall) (js.Value, error) {
	scope := c.Data
	return m.run(m.fi, "finish", 932, 15, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if m.l.Var(scope, "fired").ToBoolean() {
			return js.Value{}
		}
		x.Fail(m.l.Set(scope, "fired", x.Bool(true)))
		x.Invoke(932, 15, m.l.Var(scope, "channel"), "close", "channel.close")
		x.Emit(933, 14, m.l.Var(scope, "target"), "target.emit", x.Str("disconnect"))
		return js.Value{}
	})
}

// makeHandleConversion makes handleConversion, an object of an object per kind of handle send
// passes, with its send, got and postSend.
func (m *cpMod) makeHandleConversion() error {
	r := m.r
	hc, err := r.NewObject()
	if err != nil {
		return err
	}
	type method struct {
		name   string
		length int
		body   js.Func
	}
	for _, k := range []struct {
		kind    string
		accepts int // simultaneousAccepts: 1 true, 0 false, -1 none
		methods []method
	}{
		{"net.Native", 1, []method{{"send", 3, m.hcSendHandle}, {"got", 3, m.hcGotHandle(100)}}},
		{"net.Server", 1, []method{{"send", 3, m.hcSendServer}, {"got", 3, m.hcGotServer}}},
		{"net.Socket", -1, []method{{"send", 3, m.hcSendSocket}, {"postSend", 5, m.hcPostSend}, {"got", 3, m.hcGotSocket}}},
		{"dgram.Native", 0, []method{{"send", 3, m.hcSendHandle}, {"got", 3, m.hcGotHandle(215)}}},
		{"dgram.Socket", 0, []method{{"send", 3, m.hcSendDgram}, {"got", 3, m.hcGotDgram}}},
	} {
		o, err := r.NewObject()
		if err != nil {
			return err
		}
		if k.accepts >= 0 {
			if err := m.l.Define(o, "simultaneousAccepts", r.Bool(k.accepts == 1)); err != nil {
				return err
			}
		}
		for _, f := range k.methods {
			fn, err := r.NewScopedMethod(f.name, f.length, f.body)
			if err != nil {
				return err
			}
			if err := goutil.AddBody(r, fn, f.body); err != nil {
				return err
			}
			if err := m.l.Define(o, f.name, fn); err != nil {
				return err
			}
		}
		if err := m.l.Define(hc, k.kind, o); err != nil {
			return err
		}
	}
	m.handleConversion = hc.Keep()
	return nil
}

// hcSendHandle is net.Native's and dgram.Native's send(message, handle, options): the handle.
func (m *cpMod) hcSendHandle(c js.FunctionCall) (js.Value, error) { return c.Argument(1), nil }

// hcGotHandle is net.Native's and dgram.Native's got(message, handle, emit) on line: emit(handle).
func (m *cpMod) hcGotHandle(line int) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		handle, emit := c.Argument(1), c.Argument(2)
		return m.run(m.fi, "got", line, 7, c.This, js.Value{}, func(x *goutil.Run) js.Value {
			x.Call(line, 7, emit, js.Value{}, "emit", handle)
			return js.Value{}
		})
	}
}

// hcSendServer is net.Server's send(message, server, options): its handle.
func (m *cpMod) hcSendServer(c js.FunctionCall) (js.Value, error) {
	server := c.Argument(1)
	return m.run(m.fi, "send", 108, 21, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Get(108, 21, server, "_handle")
	})
}

// hcGotServer is net.Server's got(message, handle, emit): a server listening on the handle.
func (m *cpMod) hcGotServer(c js.FunctionCall) (js.Value, error) {
	handle, emit := c.Argument(1), c.Argument(2)
	return m.run(m.fi, "got", 112, 22, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		server := x.Construct(112, 22, x.Get(112, 30, m.net, "Server"))
		if x.Err != nil {
			return js.Value{}
		}
		listening := x.Closure(&m.gotListenT, "", 0, m.gotEmitServerFn(114, 9), x.New(emitScopeLit, emit, server), false)
		x.Invoke(113, 14, server, "listen", "server.listen", handle, listening)
		return js.Value{}
	})
}

// gotEmitServerFn is got's () => { emit(server); } on line:col.
func (m *cpMod) gotEmitServerFn(line, col int) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		scope := c.Data
		return m.run(m.fi, "", line, col, c.This, js.Value{}, func(x *goutil.Run) js.Value {
			return x.Call(line, col, m.l.Var(scope, "emit"), js.Value{}, "emit", m.l.Var(scope, "server"))
		})
	}
}

// hcSendSocket is net.Socket's send(message, socket, options): the socket's handle, which leaves
// it unless options.keepOpen.
func (m *cpMod) hcSendSocket(c js.FunctionCall) (js.Value, error) {
	this, message, socket, options := c.This, c.Argument(0), c.Argument(1), c.Argument(2)
	return m.run(m.fi, "send", 121, 19, this, js.Value{}, func(x *goutil.Run) js.Value {
		if !x.Get(121, 19, socket, "_handle").ToBoolean() {
			return js.Value{}
		}
		if x.Get(125, 18, socket, "server").ToBoolean() {
			x.Set(127, 21, message, "key", x.Get(127, 37, x.Get(127, 30, socket, "server"), "_connectionKey"))
			send := x.Get(129, 57, x.Get(129, 49, x.GetK(129, 32, this, m.kChannelHandle), "sockets"), "send")
			firstTime := !x.GetK(129, 61, send, x.Get(129, 70, message, "key")).ToBoolean()
			socketList := m.getSocketList(x, 130, 28, "send", this, x.Get(130, 64, message, "key"))
			if x.Err == nil && firstTime {
				x.Invoke(135, 38, x.Get(135, 31, socket, "server"), "_setupWorker", "socket.server._setupWorker", socketList)
			}
			if !x.Get(138, 22, options, "keepOpen").ToBoolean() && x.Err == nil {
				server := x.Get(139, 18, socket, "server")
				n := x.Num(139, 37, x.Get(139, 25, server, "_connections"))
				x.Set(139, 37, server, "_connections", x.Number(n-1))
			}
		}
		handle := x.Get(142, 29, socket, "_handle")
		if !x.Get(146, 20, options, "keepOpen").ToBoolean() && x.Err == nil {
			x.Set(147, 23, handle, "onread", m.nop)
			x.Set(148, 24, socket, "_handle", x.Null())
			x.Invoke(149, 16, socket, "setTimeout", "socket.setTimeout", x.Number(0))
			if m.freeParser.IsUndefined() && x.Err == nil {
				v := x.Get(152, 48, x.Do(152, 24, func() (js.Value, error) { return builtin.Require(m.r, "_http_common") }), "freeParser")
				if x.Err == nil {
					m.freeParser = v.Keep()
				}
			}
			if m.httpParser.IsUndefined() && x.Err == nil {
				v := x.Get(154, 48, x.Do(154, 24, func() (js.Value, error) { return builtin.Require(m.r, "_http_common") }), "HTTPParser")
				if x.Err == nil {
					m.httpParser = v.Keep()
				}
			}
			if x.Get(158, 20, socket, "parser").ToBoolean() && x.InstanceOf(158, 44, x.Get(158, 37, socket, "parser"), m.httpParser) {
				x.Call(159, 11, m.freeParser, js.Value{}, "freeParser", x.Get(159, 29, socket, "parser"), x.Null(), socket)
				if x.Get(160, 22, socket, "_httpMessage").ToBoolean() {
					x.Invoke(161, 33, x.Get(161, 20, socket, "_httpMessage"), "detachSocket", "socket._httpMessage.detachSocket", socket)
				}
			}
		}
		return handle
	})
}

// hcPostSend is net.Socket's postSend(message, handle, options, callback, target): the sent handle
// waits for its NODE_HANDLE_ACK in target._pendingMessage; one that could not go is closed.
func (m *cpMod) hcPostSend(c js.FunctionCall) (js.Value, error) {
	message, handle, options, callback, target := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4)
	return m.run(m.fi, "postSend", 172, 30, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if !handle.ToBoolean() || x.Get(172, 30, options, "keepOpen").ToBoolean() {
			return js.Value{}
		}
		if target.ToBoolean() {
			m.assert(x, 177, 11, !x.Get(177, 26, target, "_pendingMessage").ToBoolean())
			x.Set(178, 34, target, "_pendingMessage", x.New(pendingLit, callback, message, handle, options, x.Number(0)))
			return js.Value{}
		}
		return x.Invoke(181, 18, handle, "close", "handle.close")
	})
}

// hcGotSocket is net.Socket's got(message, handle, emit): a socket on the handle, kept in the
// server's list when it came from one.
func (m *cpMod) hcGotSocket(c js.FunctionCall) (js.Value, error) {
	this, message, handle, emit := c.This, c.Argument(0), c.Argument(1), c.Argument(2)
	return m.run(m.fi, "got", 187, 22, this, js.Value{}, func(x *goutil.Run) js.Value {
		ctor := x.Get(187, 30, m.net, "Socket")
		socket := x.Construct(187, 22, ctor, x.New(netSocketLit, handle, x.Bool(true), x.Bool(true)))
		if x.Get(194, 19, message, "key").ToBoolean() {
			list := m.getSocketList(x, 197, 28, "got", this, x.Get(197, 63, message, "key"))
			x.Invoke(198, 20, list, "add", "socketList.add", x.New(socketItemLit, socket))
		}
		x.Call(203, 7, emit, js.Value{}, "emit", socket)
		return js.Value{}
	})
}

// hcSendDgram is dgram.Socket's send(message, socket, options): its handle.
func (m *cpMod) hcSendDgram(c js.FunctionCall) (js.Value, error) {
	message, socket := c.Argument(0), c.Argument(1)
	return m.run(m.fi, "send", 223, 34, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		x.Set(223, 25, message, "dgramType", x.Get(223, 34, socket, "type"))
		return x.Get(225, 35, x.GetK(225, 21, socket, m.kStateSymbol), "handle")
	})
}

// hcGotDgram is dgram.Socket's got(message, handle, emit): a socket bound to the handle.
func (m *cpMod) hcGotDgram(c js.FunctionCall) (js.Value, error) {
	message, handle, emit := c.Argument(0), c.Argument(1), c.Argument(2)
	return m.run(m.fi, "got", 229, 22, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		ctor := x.Get(229, 32, m.dgram, "Socket")
		socket := x.Construct(229, 22, ctor, x.Get(229, 47, message, "dgramType"))
		if x.Err != nil {
			return js.Value{}
		}
		bound := x.Closure(&m.gotBindT, "", 0, m.gotEmitServerFn(232, 9), x.New(emitScopeLit, emit, socket), false)
		x.Invoke(231, 14, socket, "bind", "socket.bind", handle, bound)
		return js.Value{}
	})
}
