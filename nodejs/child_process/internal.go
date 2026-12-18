package child_process

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

// lib/internal/child_process.js: ChildProcess over process_wrap's Process, with its stdio sockets,
// getValidStdio, getSocketList and spawnSync; the IPC channel is channel.go's.

var (
	cpPublishLit  = goutil.NewLiteral("process")
	socketOptsLit = goutil.NewLiteral("handle", "readable")
	validStdioLit = goutil.NewLiteral("stdio", "ipc", "ipcFd")
	ignoreLit     = goutil.NewLiteral("type")
	pipeLit       = goutil.NewLiteral("type", "readable", "writable")
	ipcLit        = goutil.NewLiteral("type", "handle", "ipc")
	fdLit         = goutil.NewLiteral("type", "fd")
	wrapLit       = goutil.NewLiteral("type", "wrapType", "handle", "_stdio")
)

func loadInternalChildProcess(r *js.Runtime, module js.Value) error {
	m, err := cpOf(r)
	if err != nil {
		return err
	}
	if err := m.makeInternal(); err != nil {
		return err
	}
	return m.exports(module, "ChildProcess", m.childProcess, "kChannelHandle", m.kChannelHandle,
		"setupChannel", m.fn["setupChannel"], "getValidStdio", m.fn["getValidStdio"],
		"stdioStringToArray", m.fn["stdioStringToArray"], "spawnSync", m.fn["spawnSync"])
}

// An import is what a module of node's requires: the export at path of module mod, or of the
// binding mod.
type import_ struct {
	mod     string
	binding bool
	path    []string
	dst     *js.Value
}

func imp(mod string, dst *js.Value, path ...string) import_ {
	return import_{mod: mod, path: path, dst: dst}
}

func bind(mod string, dst *js.Value, path ...string) import_ {
	return import_{mod: mod, binding: true, path: path, dst: dst}
}

// take sets each import's dst, requiring them in order.
func (m *cpMod) take(imports ...import_) error {
	for _, q := range imports {
		req := builtin.Require
		if q.binding {
			req = builtin.Binding
		}
		v, err := req(m.r, q.mod)
		if err != nil {
			return err
		}
		for _, k := range q.path {
			if v, err = m.l.Get(v, k); err != nil {
				return err
			}
		}
		if q.dst != nil {
			*q.dst = v.Keep()
		}
	}
	return nil
}

func (m *cpMod) makeInternal() error {
	if !m.childProcess.IsUndefined() {
		return nil
	}
	r := m.r
	m.fi = goutil.NewFrames(r, internalScript)
	m.asr = r.FrameSite("assert", "node:internal/assert", 11, 11)
	var uv [8]js.Value
	if err := m.take(
		imp("internal/errors", &m.errnoException, "ErrnoException"),
		imp("internal/validators", nil),
		imp("net", &m.net), imp("dgram", &m.dgram),
		imp("internal/util/inspect", &m.inspect, "inspect"),
		imp("internal/assert", nil),
		bind("process_wrap", &m.processCtor, "Process"),
		bind("stream_wrap", &m.writeWrap, "WriteWrap"),
		bind("pipe_wrap", &m.pipe, "Pipe"),
		bind("pipe_wrap", &m.pipeSocket, "constants", "SOCKET"),
		bind("pipe_wrap", &m.pipeIPC, "constants", "IPC"),
		bind("tcp_wrap", &m.tcp, "TCP"), bind("tty_wrap", &m.tty, "TTY"), bind("udp_wrap", &m.udp, "UDP"),
		imp("internal/socket_list", nil),
		imp("internal/async_hooks", &m.ownerSymbol, "symbols", "owner_symbol"),
		imp("internal/util", &m.convertToValidSignal, "convertToValidSignal"),
		imp("internal/util/types", nil),
		bind("spawn_sync", &m.spawnSyncBinding),
		imp("internal/dgram", &m.kStateSymbol, "kStateSymbol"),
		imp("diagnostics_channel", &m.dc),
		bind("uv", &uv[0], "UV_EACCES"), bind("uv", &uv[1], "UV_EAGAIN"), bind("uv", &uv[2], "UV_EINVAL"),
		bind("uv", &uv[3], "UV_EMFILE"), bind("uv", &uv[4], "UV_ENFILE"), bind("uv", &uv[5], "UV_ENOENT"),
		bind("uv", &uv[6], "UV_ENOSYS"), bind("uv", &uv[7], "UV_ESRCH"),
	); err != nil {
		return err
	}
	for i, dst := range []*float64{&m.uv.eacces, &m.uv.eagain, &m.uv.einval, &m.uv.emfile, &m.uv.enfile, &m.uv.enoent, &m.uv.enosys, &m.uv.esrch} {
		*dst = num(uv[i])
	}
	channel, err := m.l.Invoke(m.dc, "channel", "dc.channel", m.l.Key("child_process"))
	if err := keepValue(&m.cpChannel, channel, err); err != nil {
		return err
	}
	p, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	for _, e := range []struct {
		dst  *js.Value
		name string
	}{
		{&m.isArray, "ArrayIsArray"}, {&m.push, "ArrayPrototypePush"}, {&m.reduce, "ArrayPrototypeReduce"},
		{&m.slice, "ArrayPrototypeSlice"}, {&m.nop, "FunctionPrototype"},
		{&m.reflectApply, "ReflectApply"}, {&m.uint8Array, "Uint8Array"}, {&m.symbolDispose, "SymbolDispose"},
	} {
		v, err := p.Get(e.name)
		if err := keepValue(e.dst, v, err); err != nil {
			return err
		}
	}
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{{&m.kChannelHandle, "kChannelHandle"}, {&m.kIsUsedAsStdio, "kIsUsedAsStdio"}, {&m.kPendingMessages, "kPendingMessages"}} {
		v, err := r.NewSymbol(s.desc)
		if err := keepValue(s.dst, v, err); err != nil {
			return err
		}
	}
	m.fn = map[string]js.Value{}
	for _, f := range []struct {
		name   string
		length int
		body   js.Func
	}{
		{"flushStdio", 1, m.flushStdioFn}, {"onErrorNT", 2, m.onErrorNTFn}, {"onSpawnNT", 1, m.onSpawnNTFn},
		{"setupChannel", 3, m.setupChannelFn}, {"getValidStdio", 2, m.getValidStdioFn},
		{"stdioStringToArray", 2, m.stdioStringToArrayFn}, {"spawnSync", 1, m.spawnSyncFn},
	} {
		v, err := m.l.Function(f.name, f.length, f.body)
		if err != nil {
			return err
		}
		v = v.Keep()
		m.fn[f.name] = v
		if err := goutil.AddBody(r, v, f.body); err != nil {
			return err
		}
	}
	if err := m.makeChildProcess(); err != nil {
		return err
	}
	return m.makeControl()
}

func (m *cpMod) makeChildProcess() error {
	r := m.r
	t, err := r.NewConstructorTemplate("ChildProcess", 0, m.childProcessFn)
	if err != nil {
		return err
	}
	data, err := r.NewObject()
	if err != nil {
		return err
	}
	cp, err := t.New(data)
	if err := keepValue(&m.childProcess, cp, err); err != nil {
		return err
	}
	proto, err := cp.Get("prototype")
	if err := keepValue(&m.cpProto, proto, err); err != nil {
		return err
	}
	eeProto, err := m.eventEmitter.Get("prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(eeProto); err != nil {
		return err
	}
	if err := cp.SetPrototype(m.eventEmitter); err != nil {
		return err
	}
	m.cpMethods = map[string]js.Value{}
	for _, f := range []struct {
		name   string
		length int
		body   js.Func
	}{
		{"spawn", 1, m.spawnFn}, {"kill", 1, m.killFn}, {"dispose", 0, m.disposeFn}, {"ref", 0, m.refFn}, {"unref", 0, m.unrefFn},
	} {
		fn, err := m.l.Function("", f.length, f.body)
		if err != nil {
			return err
		}
		fn = fn.Keep()
		m.cpMethods[f.name] = fn
		if err := goutil.AddBody(r, fn, f.body); err != nil {
			return err
		}
		if f.name == "dispose" {
			if err := proto.DefineDataProperty(m.symbolDispose, fn, true, true, true); err != nil {
				return err
			}
			continue
		}
		if err := m.l.Define(proto, f.name, fn); err != nil {
			return err
		}
	}
	return nil
}

// validate is the validator v called with args at line:col.
func (m *cpMod) validate(x *goutil.Run, line, col int, v util.Validator, args ...js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return util.Validate(m.r, v, args...) })
}

// assert is internal/assert's assert(ok) called at line:col: ERR_INTERNAL_ASSERTION when not ok.
func (m *cpMod) assert(x *goutil.Run, line, col int, ok bool) {
	if ok || x.Err != nil {
		return
	}
	x.Do(line, col, func() (js.Value, error) {
		return js.Value{}, m.r.InFrame(m.asr, js.Value{}, func() error {
			return nerrors.ThrowNew(m.r, "", "ERR_INTERNAL_ASSERTION")
		})
	})
}

// below is i < o.length, the length read at line:lenCol and compared at line:ltCol.
func below(x *goutil.Run, line, ltCol, lenCol, i int, o js.Value) bool {
	n := x.Get(line, lenCol, o, "length")
	return x.Err == nil && x.Lt(line, ltCol, x.Number(float64(i)), n)
}

// index is the number i.
func index(x *goutil.Run, i int) js.Value { return x.Number(float64(i)) }

// isAny is v === one of ns.
func isAny(v js.Value, ns ...float64) bool {
	for _, n := range ns {
		if goutil.IsNumber(v, n) {
			return true
		}
	}
	return false
}

// childProcessFn is function ChildProcess().
func (m *cpMod) childProcessFn(c js.FunctionCall) (js.Value, error) {
	this := c.This
	if c.NewTarget.IsUndefined() {
		return m.run(m.fi, "ChildProcess", 256, 3, this, m.childProcess, func(x *goutil.Run) js.Value {
			m.childProcessBody(x, this)
			return js.Value{}
		})
	}
	x := &goutil.Run{L: m.l, F: m.fi, Name: "ChildProcess", Ctor: true}
	return js.Value{}, m.fi.Construct("ChildProcess", 256, 3, this, func() error {
		m.childProcessBody(x, this)
		return x.Err
	})
}

func (m *cpMod) childProcessBody(x *goutil.Run, this js.Value) {
	x.Call(256, 3, m.eventEmitter, this, "EventEmitter")
	x.Set(258, 22, this, "_closesNeeded", x.Number(1))
	x.Set(259, 19, this, "_closesGot", x.Number(0))
	x.Set(260, 18, this, "connected", x.Bool(false))
	x.Set(262, 19, this, "signalCode", x.Null())
	x.Set(263, 17, this, "exitCode", x.Null())
	x.Set(264, 15, this, "killed", x.Bool(false))
	x.Set(265, 18, this, "spawnfile", x.Null())
	x.Set(267, 16, this, "_handle", x.Construct(267, 18, m.processCtor))
	x.SetK(268, 30, x.Get(268, 8, this, "_handle"), m.ownerSymbol, this)
	handle := x.Get(270, 8, this, "_handle")
	x.Set(270, 23, handle, "onexit", x.Closure(&m.onexitT, "", 2, m.onexitFn, this, false))
	if x.Get(307, 27, m.cpChannel, "hasSubscribers").ToBoolean() {
		x.Invoke(308, 25, m.cpChannel, "publish", "childProcessChannel.publish", x.New(cpPublishLit, this))
	}
}

// onexitFn is the constructor's this._handle.onexit = (exitCode, signalCode) => {...}.
func (m *cpMod) onexitFn(c js.FunctionCall) (js.Value, error) {
	this, exitCode, signalCode := c.Data, c.Argument(0), c.Argument(1)
	return m.run(m.fi, "ChildProcess._handle.onexit", 271, 9, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		if signalCode.ToBoolean() {
			x.Set(272, 23, this, "signalCode", signalCode)
		} else {
			x.Set(274, 21, this, "exitCode", exitCode)
		}
		if x.Get(277, 14, this, "stdin").ToBoolean() {
			x.Invoke(278, 18, x.Get(278, 12, this, "stdin"), "destroy", "this.stdin.destroy")
		}
		x.Invoke(281, 18, x.Get(281, 10, this, "_handle"), "close", "this._handle.close")
		x.Set(282, 18, this, "_handle", x.Null())
		if x.Err != nil {
			return js.Value{}
		}
		if x.Lt(284, 18, exitCode, x.Number(0)) {
			syscall := x.Str("spawn")
			if x.Get(285, 28, this, "spawnfile").ToBoolean() {
				syscall = x.Add(285, 49, x.Str("spawn "), x.Get(285, 56, this, "spawnfile"))
			}
			err := x.Construct(286, 19, m.errnoException, exitCode, syscall)
			if x.Get(288, 16, this, "spawnfile").ToBoolean() {
				x.Set(289, 18, err, "path", x.Get(289, 25, this, "spawnfile"))
			}
			x.Set(291, 21, err, "spawnargs", x.Prim(291, 23, m.slice, x.Get(291, 48, this, "spawnargs"), x.Number(1)))
			x.Emit(292, 12, this, "this.emit", x.Str("error"), err)
		} else {
			emit := x.Get(294, 12, this, "emit")
			code, sig := x.Get(294, 30, this, "exitCode"), x.Get(294, 45, this, "signalCode")
			x.CallFn(294, 12, emit, this, "this.emit", x.Str("exit"), code, sig)
		}
		x.Invoke(303, 13, m.process(), "nextTick", "process.nextTick", m.fn["flushStdio"], this)
		m.maybeClose(x, 305, 5, this)
		return js.Value{}
	})
}

// process is the process object.
func (m *cpMod) process() js.Value {
	if m.proc.IsUndefined() {
		if p, err := builtin.Require(m.r, "process"); err == nil {
			m.proc = p.Keep()
		}
	}
	return m.proc
}

// flushStdioFn is flushStdio(subprocess).
func (m *cpMod) flushStdioFn(c js.FunctionCall) (js.Value, error) {
	subprocess := c.Argument(0)
	return m.run(m.fi, "flushStdio", 318, 28, c.This, m.fn["flushStdio"], func(x *goutil.Run) js.Value {
		stdio := x.Get(318, 28, subprocess, "stdio")
		if x.Err != nil || stdio.IsNullish() {
			return js.Value{}
		}
		for i := 0; below(x, 322, 21, 29, i, stdio); i++ {
			stream := x.GetK(323, 25, stdio, index(x, i))
			if !stream.ToBoolean() || !x.Get(327, 28, stream, "readable").ToBoolean() ||
				x.GetK(327, 46, stream, m.kIsUsedAsStdio).ToBoolean() {
				continue
			}
			x.Invoke(330, 12, stream, "resume", "stream.resume")
		}
		return js.Value{}
	})
}

// createSocket is createSocket(pipe, readable), called at line:col.
func (m *cpMod) createSocket(x *goutil.Run, line, col int, pipe, readable js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) {
		return m.run(m.fi, "createSocket", 336, 14, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
			return x.Invoke(336, 14, m.net, "Socket", "net.Socket", x.New(socketOptsLit, pipe, readable))
		})
	})
}

// handleWrapType is getHandleWrapType(stream), called at line:col: "pipe", "tty", "tcp", "udp" or
// false.
func (m *cpMod) handleWrapType(x *goutil.Run, line, col int, stream js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) {
		return m.run(m.fi, "getHandleWrapType", 341, 14, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
			for i, t := range []struct {
				ctor js.Value
				name string
			}{{m.pipe, "pipe"}, {m.tty, "tty"}, {m.tcp, "tcp"}, {m.udp, "udp"}} {
				if x.InstanceOf(341+i, 14, stream, t.ctor) {
					return x.Str(t.name)
				}
			}
			return x.Bool(false)
		})
	})
}

// closePendingHandle is closePendingHandle(target), called at line:col.
func (m *cpMod) closePendingHandle(x *goutil.Run, line, col int, target js.Value) {
	x.Do(line, col, func() (js.Value, error) {
		return m.run(m.fi, "closePendingHandle", 350, 10, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
			handle := x.Get(350, 26, x.Get(350, 10, target, "_pendingMessage"), "handle")
			x.Invoke(350, 33, handle, "close", "target._pendingMessage.handle.close")
			x.Set(351, 26, target, "_pendingMessage", x.Null())
			return js.Value{}
		})
	})
}

// spawnFn is ChildProcess.prototype.spawn = function(options).
func (m *cpMod) spawnFn(c js.FunctionCall) (js.Value, error) {
	this, options := c.This, c.Argument(0)
	return m.run(m.fi, "ChildProcess.spawn", 358, 3, js.Value{}, m.cpMethods["spawn"], func(x *goutil.Run) js.Value {
		m.validate(x, 358, 3, util.ValidateObject, options, x.Str("options"))
		stdio := x.Get(361, 23, options, "stdio")
		if x.Err == nil && !stdio.ToBoolean() {
			stdio = x.Str("pipe")
		}
		valid := x.Do(363, 11, func() (js.Value, error) { return m.getValidStdio(stdio, false) })
		ipc := x.Get(365, 21, valid, "ipc")
		ipcFd := x.Get(366, 23, valid, "ipcFd")
		stdio = x.Get(367, 33, valid, "stdio")
		x.Set(367, 25, options, "stdio", stdio)
		modes := x.Array(js.Value{}, x.Str("json"), x.Str("advanced"))
		m.validate(x, 370, 3, util.ValidateOneOf, x.Get(370, 25, options, "serialization"), x.Str("options.serialization"), modes)
		serialization := x.Get(372, 33, options, "serialization")
		if x.Err == nil && !serialization.ToBoolean() {
			serialization = x.Str("json")
		}
		if x.Err != nil {
			return js.Value{}
		}
		if !ipc.IsUndefined() {
			if x.Get(376, 17, options, "envPairs").IsUndefined() {
				x.Set(377, 24, options, "envPairs", x.Array())
			} else {
				m.validate(x, 379, 7, util.ValidateArray, x.Get(379, 29, options, "envPairs"), x.Str("options.envPairs"))
			}
			pairs := x.Get(381, 32, options, "envPairs")
			x.Prim(381, 5, m.push, pairs, x.Text("NODE_CHANNEL_FD="+x.ToStr(381, 42, ipcFd).String()))
			pairs = x.Get(382, 32, options, "envPairs")
			mode := x.ToStr(383, 24, serialization)
			if x.Err == nil {
				x.Prim(382, 5, m.push, pairs, x.Text("NODE_CHANNEL_SERIALIZATION_MODE="+mode.String()))
			}
		}
		m.validate(x, 386, 3, util.ValidateString, x.Get(386, 26, options, "file"), x.Str("options.file"))
		x.Set(387, 18, this, "spawnfile", x.Get(387, 28, options, "file"))
		if x.Get(389, 15, options, "args").IsUndefined() {
			x.Set(390, 20, this, "spawnargs", x.Array())
		} else {
			m.validate(x, 392, 5, util.ValidateArray, x.Get(392, 27, options, "args"), x.Str("options.args"))
			x.Set(393, 20, this, "spawnargs", x.Get(393, 30, options, "args"))
		}
		err := x.Invoke(396, 28, x.Get(396, 20, this, "_handle"), "spawn", "this._handle.spawn", options)
		if x.Err != nil {
			return js.Value{}
		}
		u := &m.uv
		switch {
		case isAny(err, u.eacces, u.eagain, u.emfile, u.enfile, u.enoent):
			x.Invoke(404, 13, m.process(), "nextTick", "process.nextTick", m.fn["onErrorNT"], this, err)
			if isAny(err, u.emfile, u.enfile) {
				return err
			}
		case err.ToBoolean():
			for i := 0; below(x, 412, 19, 27, i, stdio); i++ {
				stream := x.GetK(413, 27, stdio, index(x, i))
				if goutil.Is(x.Get(414, 18, stream, "type"), "pipe") {
					x.Invoke(415, 23, x.Get(415, 16, stream, "handle"), "close", "stream.handle.close")
				}
			}
			x.Invoke(419, 18, x.Get(419, 10, this, "_handle"), "close", "this._handle.close")
			x.Set(420, 18, this, "_handle", x.Null())
			e := x.Construct(421, 11, m.errnoException, err, x.Str("spawn"))
			if x.Err == nil {
				x.Fail(m.r.Throw(e))
			}
			return js.Value{}
		default:
			x.Invoke(423, 13, m.process(), "nextTick", "process.nextTick", m.fn["onSpawnNT"], this)
		}
		x.Set(426, 12, this, "pid", x.Get(426, 27, x.Get(426, 19, this, "_handle"), "pid"))
		for i := 0; below(x, 428, 17, 25, i, stdio); i++ {
			stream := x.GetK(429, 25, stdio, index(x, i))
			if goutil.Is(x.Get(430, 16, stream, "type"), "ignore") {
				continue
			}
			if x.Get(432, 16, stream, "ipc").ToBoolean() {
				m.increment(x, 433, 12, 433, 25, this, "_closesNeeded")
				continue
			}
			if goutil.Is(x.Get(440, 16, stream, "type"), "wrap") {
				x.Set(441, 29, x.Get(441, 14, stream, "handle"), "reading", x.Bool(false))
				x.Invoke(442, 21, x.Get(442, 14, stream, "handle"), "readStop", "stream.handle.readStop")
				x.Invoke(443, 21, x.Get(443, 14, stream, "_stdio"), "pause", "stream._stdio.pause")
				x.Set(444, 37, x.Get(444, 14, stream, "_stdio"), "readableFlowing", x.Bool(false))
				x.Set(445, 44, x.Get(445, 21, x.Get(445, 14, stream, "_stdio"), "_readableState"), "reading", x.Bool(false))
				x.SetK(446, 37, x.Get(446, 14, stream, "_stdio"), m.kIsUsedAsStdio, x.Bool(true))
				continue
			}
			if x.Get(450, 16, stream, "handle").ToBoolean() {
				pipe := x.Null()
				if !goutil.IsNumber(x.Get(451, 41, this, "pid"), 0) {
					pipe = x.Get(452, 16, stream, "handle")
				}
				x.Set(451, 21, stream, "socket", m.createSocket(x, 451, 23, pipe, x.Bool(i > 0)))
				if i > 0 && !goutil.IsNumber(x.Get(454, 25, this, "pid"), 0) {
					m.increment(x, 455, 14, 455, 27, this, "_closesNeeded")
					onclose := x.Closure(&m.stdioCloseT, "", 0, m.stdioCloseFn, this, false)
					x.Invoke(456, 23, x.Get(456, 16, stream, "socket"), "on", "stream.socket.on", x.Str("close"), onclose)
				}
			}
		}
		for _, s := range []struct {
			name                            string
			n, line, set, length, get, sock int
		}{{"stdin", 1, 463, 14, 22, 42, 46}, {"stdout", 2, 465, 15, 23, 43, 47}, {"stderr", 3, 467, 15, 23, 43, 47}} {
			n := s.n
			v := x.Null()
			if x.Ge(s.line, s.length+7, x.Get(s.line, s.length, stdio, "length"), x.Number(float64(n))) &&
				!x.Get(s.line, s.sock, x.GetK(s.line, s.get, stdio, index(x, n-1)), "socket").IsUndefined() {
				v = x.Get(s.line+1, 14, x.GetK(s.line+1, 10, stdio, index(x, n-1)), "socket")
			}
			x.Set(s.line, s.set, this, s.name, v)
		}
		x.Set(470, 14, this, "stdio", x.Array())
		for i := 0; below(x, 472, 17, 25, i, stdio); i++ {
			list := x.Get(473, 28, this, "stdio")
			sock := x.Null()
			if !x.Get(474, 33, x.GetK(474, 29, stdio, index(x, i)), "socket").IsUndefined() {
				sock = x.Get(474, 72, x.GetK(474, 68, stdio, index(x, i)), "socket")
			}
			x.Prim(473, 5, m.push, list, sock)
		}
		if x.Err == nil && !ipc.IsUndefined() {
			x.Do(477, 26, func() (js.Value, error) { return m.setupChannel(this, ipc, serialization) })
		}
		return err
	})
}

// increment is o[key]++, read at line:col and written at setLine:setCol.
func (m *cpMod) increment(x *goutil.Run, line, col, setLine, setCol int, o js.Value, key string) {
	v := x.Get(line, col, o, key)
	n := x.Num(setLine, setCol, v)
	if x.Err == nil {
		x.Set(setLine, setCol, o, key, x.Number(n+1))
	}
}

// stdioCloseFn is spawn's stream.socket.on('close', () => { maybeClose(this); }).
func (m *cpMod) stdioCloseFn(c js.FunctionCall) (js.Value, error) {
	this := c.Data
	return m.run(m.fi, "", 457, 11, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		m.maybeClose(x, 457, 11, this)
		return js.Value{}
	})
}

// onErrorNTFn is onErrorNT(self, err).
func (m *cpMod) onErrorNTFn(c js.FunctionCall) (js.Value, error) {
	self, err := c.Argument(0), c.Argument(1)
	return m.run(m.fi, "onErrorNT", 484, 8, c.This, m.fn["onErrorNT"], func(x *goutil.Run) js.Value {
		return x.Invoke(484, 16, x.Get(484, 8, self, "_handle"), "onexit", "self._handle.onexit", err)
	})
}

// onSpawnNTFn is onSpawnNT(self).
func (m *cpMod) onSpawnNTFn(c js.FunctionCall) (js.Value, error) {
	self := c.Argument(0)
	return m.run(m.fi, "onSpawnNT", 489, 8, c.This, m.fn["onSpawnNT"], func(x *goutil.Run) js.Value {
		return x.Emit(489, 8, self, "self.emit", x.Str("spawn"))
	})
}

// killFn is ChildProcess.prototype.kill = function(sig).
func (m *cpMod) killFn(c js.FunctionCall) (js.Value, error) {
	this, sig := c.This, c.Argument(0)
	return m.run(m.fi, "ChildProcess.kill", 496, 5, js.Value{}, m.cpMethods["kill"], func(x *goutil.Run) js.Value {
		signal := sig
		if !goutil.IsNumber(sig, 0) {
			if sig.IsUndefined() {
				sig = x.Str("SIGTERM")
			}
			signal = x.Call(496, 5, m.convertToValidSignal, js.Value{}, "convertToValidSignal", sig)
		}
		if !x.Get(498, 12, this, "_handle").ToBoolean() {
			return x.Bool(false)
		}
		err := x.Invoke(499, 30, x.Get(499, 22, this, "_handle"), "kill", "this._handle.kill", signal)
		if x.Err != nil {
			return js.Value{}
		}
		switch {
		case goutil.IsNumber(err, 0):
			x.Set(502, 19, this, "killed", x.Bool(true))
			return x.Bool(true)
		case goutil.IsNumber(err, m.uv.esrch):
		case isAny(err, m.uv.einval, m.uv.enosys):
			e := x.Construct(509, 13, m.errnoException, err, x.Str("kill"))
			if x.Err == nil {
				x.Fail(m.r.Throw(e))
			}
			return js.Value{}
		default:
			emit := x.Get(512, 12, this, "emit")
			e := x.Construct(512, 26, m.errnoException, err, x.Str("kill"))
			x.CallFn(512, 12, emit, this, "this.emit", x.Str("error"), e)
		}
		return x.Bool(false)
	})
}

// disposeFn is ChildProcess.prototype[SymbolDispose] = function().
func (m *cpMod) disposeFn(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.run(m.fi, "ChildProcess.<computed>", 521, 13, js.Value{}, m.cpMethods["dispose"], func(x *goutil.Run) js.Value {
		if !x.Get(521, 13, this, "killed").ToBoolean() {
			x.Invoke(522, 10, this, "kill", "this.kill")
		}
		return js.Value{}
	})
}

// refFn is ChildProcess.prototype.ref = function().
func (m *cpMod) refFn(c js.FunctionCall) (js.Value, error) {
	return m.handleRef(c.This, "ChildProcess.ref", "ref", 528)
}

// unrefFn is ChildProcess.prototype.unref = function().
func (m *cpMod) unrefFn(c js.FunctionCall) (js.Value, error) {
	return m.handleRef(c.This, "ChildProcess.unref", "unref", 533)
}

// handleRef is `if (this._handle) this._handle.<method>();` on line.
func (m *cpMod) handleRef(this js.Value, name, method string, line int) (js.Value, error) {
	return m.run(m.fi, name, line, 12, js.Value{}, m.cpMethods[method], func(x *goutil.Run) js.Value {
		if x.Get(line, 12, this, "_handle").ToBoolean() {
			x.Invoke(line, 34, x.Get(line, 26, this, "_handle"), method, "this._handle."+method)
		}
		return js.Value{}
	})
}

// stdioStringToArrayFn is stdioStringToArray(stdio, channel).
func (m *cpMod) stdioStringToArrayFn(c js.FunctionCall) (js.Value, error) {
	return m.run(m.fi, "stdioStringToArray", 247, 13, c.This, m.fn["stdioStringToArray"], func(x *goutil.Run) js.Value {
		return m.stdioStringToArray(x, c.Argument(0), c.Argument(1))
	})
}

func (m *cpMod) stdioStringToArray(x *goutil.Run, stdio, channel js.Value) js.Value {
	options := x.Array()
	switch {
	case goutil.Is(stdio, "ignore"), goutil.Is(stdio, "overlapped"), goutil.Is(stdio, "pipe"):
		x.Prim(244, 18, m.push, options, stdio, stdio, stdio)
	case goutil.Is(stdio, "inherit"):
		x.Prim(245, 21, m.push, options, x.Number(0), x.Number(1), x.Number(2))
	default:
		e := m.newCode(x, 247, 13, "ERR_INVALID_ARG_VALUE", x.Str("stdio"), stdio)
		if x.Err == nil {
			x.Fail(m.r.Throw(e))
		}
		return js.Value{}
	}
	if channel.ToBoolean() {
		x.Prim(250, 17, m.push, options, channel)
	}
	return options
}

// getValidStdioFn is getValidStdio(stdio, sync).
func (m *cpMod) getValidStdioFn(c js.FunctionCall) (js.Value, error) {
	stdio, sync := c.Argument(0), c.Argument(1)
	return m.run(m.fi, "getValidStdio", 989, 7, c.This, m.fn["getValidStdio"], func(x *goutil.Run) js.Value {
		return m.getValidStdioBody(x, stdio, sync)
	})
}

// getValidStdio is getValidStdio(stdio, sync) called from Go.
func (m *cpMod) getValidStdio(stdio js.Value, sync bool) (js.Value, error) {
	return m.run(m.fi, "getValidStdio", 989, 7, js.Value{}, m.fn["getValidStdio"], func(x *goutil.Run) js.Value {
		return m.getValidStdioBody(x, stdio, x.Bool(sync))
	})
}

// A validStdio is getValidStdio's sync for its reducer, whose scope has its ipc and ipcFd.
type validStdio struct{ sync bool }

func (m *cpMod) getValidStdioBody(x *goutil.Run, stdio, sync js.Value) js.Value {
	if stdio.IsString() {
		stdio = x.Do(990, 13, func() (js.Value, error) {
			return m.run(m.fi, "stdioStringToArray", 247, 13, js.Value{}, m.fn["stdioStringToArray"], func(y *goutil.Run) js.Value {
				return m.stdioStringToArray(y, stdio, js.Value{})
			})
		})
	} else if !m.isArrayAt(x, 991, 15, stdio) {
		e := m.newCode(x, 992, 11, "ERR_INVALID_ARG_VALUE", x.Str("stdio"), stdio)
		if x.Err == nil {
			x.Fail(m.r.Throw(e))
		}
		return js.Value{}
	}
	for x.Err == nil && x.Lt(999, 23, x.Get(999, 16, stdio, "length"), x.Number(3)) {
		x.Prim(999, 28, m.push, stdio, js.Value{})
	}
	if x.Err != nil {
		return js.Value{}
	}
	vs := &validStdio{sync: sync.ToBoolean()}
	host, err := m.r.NewHostObject(x.Null(), vs)
	if err != nil {
		x.Fail(err)
		return js.Value{}
	}
	reducer := x.Closure(&m.reducerT, "", 3, m.stdioReducerFn, host, false)
	out := x.Prim(1003, 11, m.reduce, stdio, reducer, x.Array())
	if x.Err != nil {
		return js.Value{}
	}
	return x.New(validStdioLit, out, m.l.Var(host, "ipc"), m.l.Var(host, "ipcFd"))
}

// isArrayAt is ArrayIsArray(v) at line:col.
func (m *cpMod) isArrayAt(x *goutil.Run, line, col int, v js.Value) bool {
	if x.Err != nil {
		return false
	}
	if is, ok := m.r.IsArray(v.Raw()); ok {
		return is
	}
	return x.Prim(line, col, m.isArray, v).ToBoolean()
}

// stdioReducerFn is getValidStdio's (acc, stdio, i) => {...}, its ipc and ipcFd the host data's.
func (m *cpMod) stdioReducerFn(c js.FunctionCall) (js.Value, error) {
	d, _ := m.r.HostData(c.Data)
	vs := d.(*validStdio)
	acc, stdio, iv := c.Argument(0), c.Argument(1), c.Argument(2)
	return m.run(m.fi, "", 1012, 5, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		cleanup := func(line, col int) {
			x.Do(line, col, func() (js.Value, error) {
				return m.run(m.fi, "cleanup", 1005, 31, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
					for i := 0; below(x, 1005, 25, 31, i, acc); i++ {
						item := x.GetK(1006, 17, acc, index(x, i))
						typ := x.Get(1006, 21, item, "type")
						if goutil.Is(typ, "pipe") || goutil.Is(x.Get(1006, 47, x.GetK(1006, 43, acc, index(x, i)), "type"), "ipc") {
							if x.Get(1006, 73, x.GetK(1006, 69, acc, index(x, i)), "handle").ToBoolean() {
								x.Invoke(1007, 25, x.Get(1007, 18, x.GetK(1007, 14, acc, index(x, i)), "handle"), "close", "acc[i].handle.close")
							}
						}
					}
					return js.Value{}
				})
			})
		}
		throw := func(e js.Value) js.Value {
			if x.Err == nil {
				x.Fail(m.r.Throw(e))
			}
			return js.Value{}
		}
		i := num(iv)
		if stdio.IsNullish() {
			if i < 3 {
				stdio = x.Str("pipe")
			} else {
				stdio = x.Str("ignore")
			}
		}
		switch {
		case goutil.Is(stdio, "ignore"):
			x.Prim(1015, 7, m.push, acc, x.New(ignoreLit, x.Str("ignore")))
		case goutil.Is(stdio, "pipe"), goutil.Is(stdio, "overlapped"), stdio.IsNumber() && num(stdio) < 0:
			typ := x.Str("pipe")
			if goutil.Is(stdio, "overlapped") {
				typ = x.Str("overlapped")
			}
			a := x.New(pipeLit, typ, x.Bool(i == 0), x.Bool(i != 0))
			if !vs.sync {
				x.Set(1025, 18, a, "handle", x.Construct(1025, 20, m.pipe, m.pipeSocket))
			}
			x.Prim(1027, 7, m.push, acc, a)
		case goutil.Is(stdio, "ipc"):
			if vs.sync || !m.l.Var(c.Data, "ipc").IsUndefined() {
				cleanup(1031, 9)
				if !vs.sync {
					return throw(m.newCode(x, 1033, 17, "ERR_IPC_ONE_PIPE"))
				}
				return throw(m.newCode(x, 1035, 17, "ERR_IPC_SYNC_FORK"))
			}
			ipc := x.Construct(1038, 13, m.pipe, m.pipeIPC)
			if x.Err != nil {
				return js.Value{}
			}
			x.Fail(m.l.Set(c.Data, "ipc", ipc))
			x.Fail(m.l.Set(c.Data, "ipcFd", iv))
			x.Prim(1041, 7, m.push, acc, x.New(ipcLit, x.Str("pipe"), ipc, x.Bool(true)))
		case goutil.Is(stdio, "inherit"):
			x.Prim(1047, 7, m.push, acc, x.New(fdLit, x.Str("inherit"), iv))
		case stdio.IsNumber() || x.Get(1051, 58, stdio, "fd").IsNumber():
			fd := stdio
			if !stdio.IsNumber() {
				fd = x.Get(1054, 55, stdio, "fd")
			}
			x.Prim(1052, 7, m.push, acc, x.New(fdLit, x.Str("fd"), fd))
		case x.Err == nil && (m.handleWrapType(x, 1056, 16, stdio).ToBoolean() ||
			m.handleWrapType(x, 1056, 44, x.Get(1056, 68, stdio, "handle")).ToBoolean() ||
			m.handleWrapType(x, 1057, 16, x.Get(1057, 40, stdio, "_handle")).ToBoolean()):
			var handle js.Value
			if m.handleWrapType(x, 1058, 22, stdio).ToBoolean() {
				handle = stdio
			} else if m.handleWrapType(x, 1060, 9, x.Get(1060, 33, stdio, "handle")).ToBoolean() {
				handle = x.Get(1060, 49, stdio, "handle")
			} else {
				handle = x.Get(1060, 64, stdio, "_handle")
			}
			wrapType := m.handleWrapType(x, 1064, 19, handle)
			x.Prim(1062, 7, m.push, acc, x.New(wrapLit, x.Str("wrap"), wrapType, handle, stdio))
		case x.Err == nil && (stdio.IsArrayBufferView() || stdio.IsString()):
			if !vs.sync {
				cleanup(1070, 9)
				msg := x.Call(1071, 47, m.inspect, js.Value{}, "inspect", stdio)
				return throw(m.newCode(x, 1071, 15, "ERR_INVALID_SYNC_FORK_INPUT", msg))
			}
		default:
			if x.Err != nil {
				return js.Value{}
			}
			cleanup(1075, 7)
			return throw(m.newCode(x, 1076, 13, "ERR_INVALID_ARG_VALUE", x.Str("stdio"), stdio))
		}
		return acc
	})
}

// getSocketList is getSocketList(type, worker, key), called at line:col.
func (m *cpMod) getSocketList(x *goutil.Run, line, col int, typ string, worker, key js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) {
		return m.run(m.fi, "getSocketList", 1087, 42, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
			sockets := x.Get(1087, 49, x.Get(1087, 42, x.GetK(1087, 25, worker, m.kChannelHandle), "sockets"), typ)
			list := x.GetK(1088, 27, sockets, key)
			if x.Err != nil || list.ToBoolean() {
				return list
			}
			ctor := m.socketListReceive
			if typ == "send" {
				ctor = m.socketListSend
			}
			list = x.Construct(1091, 33, ctor, worker, key)
			x.SetK(1091, 25, sockets, key, list)
			return list
		})
	})
}

// maybeClose is maybeClose(subprocess), called at line:col.
func (m *cpMod) maybeClose(x *goutil.Run, line, col int, subprocess js.Value) {
	x.Do(line, col, func() (js.Value, error) {
		return m.run(m.fi, "maybeClose", 1098, 14, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
			m.increment(x, 1098, 14, 1098, 24, subprocess, "_closesGot")
			got, needed := x.Get(1100, 18, subprocess, "_closesGot"), x.Get(1100, 44, subprocess, "_closesNeeded")
			if x.Err == nil && got.StrictEquals(needed) {
				emit := x.Get(1101, 16, subprocess, "emit")
				code, sig := x.Get(1101, 41, subprocess, "exitCode"), x.Get(1101, 62, subprocess, "signalCode")
				x.CallFn(1101, 16, emit, subprocess, "subprocess.emit", x.Str("close"), code, sig)
			}
			return js.Value{}
		})
	})
}

// spawnSyncFn is spawnSync(options).
func (m *cpMod) spawnSyncFn(c js.FunctionCall) (js.Value, error) {
	options := c.Argument(0)
	return m.run(m.fi, "spawnSync", 1106, 18, c.This, m.fn["spawnSync"], func(x *goutil.Run) js.Value {
		result := x.Invoke(1106, 18, m.spawnSyncBinding, "spawn", "spawn_sync.spawn", options)
		if x.Get(1108, 14, result, "output").ToBoolean() && x.Get(1108, 32, options, "encoding").ToBoolean() &&
			!goutil.Is(x.Get(1108, 52, options, "encoding"), "buffer") {
			for i := 0; below(x, 1109, 23, 39, i, x.Get(1109, 32, result, "output")); i++ {
				if !x.GetK(1110, 25, x.Get(1110, 19, result, "output"), index(x, i)).ToBoolean() {
					continue
				}
				output := x.Get(1112, 14, result, "output")
				item := x.GetK(1112, 39, x.Get(1112, 33, result, "output"), index(x, i))
				toString := x.Get(1112, 43, item, "toString")
				s := x.CallFn(1112, 43, toString, item, "result.output[i].toString", x.Get(1112, 60, options, "encoding"))
				x.SetK(1112, 24, output, index(x, i), s)
			}
		}
		for _, s := range []struct {
			name string
			line int
			i    int
		}{{"stdout", 1116, 1}, {"stderr", 1117, 2}} {
			v := js.Value{}
			if output := x.Get(s.line, 26, result, "output"); x.Err == nil && !output.IsNullish() {
				v = x.GetK(s.line, 34, output, index(x, s.i))
			}
			x.Set(s.line, 17, result, s.name, v)
		}
		if x.Get(1119, 14, result, "error").ToBoolean() {
			code := x.Get(1120, 46, result, "error")
			syscall := x.Add(1120, 66, x.Str("spawnSync "), x.Get(1120, 76, options, "file"))
			x.Set(1120, 18, result, "error", x.Construct(1120, 20, m.errnoException, code, syscall))
			e := x.Get(1121, 12, result, "error")
			x.Set(1121, 23, e, "path", x.Get(1121, 33, options, "file"))
			e = x.Get(1122, 12, result, "error")
			x.Set(1122, 28, e, "spawnargs", x.Prim(1122, 30, m.slice, x.Get(1122, 57, options, "args"), x.Number(1)))
		}
		return result
	})
}

// num is the number v.
func num(v js.Value) float64 {
	f, _ := v.ToNumber()
	return f
}
