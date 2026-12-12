package net

import (
	stderrors "errors"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// serverMod is node's net.Server (lib/net.js, docs/84 step 4) in Go: the class, listen and its
// handle, and onconnection, which a server handle's accept calls directly (conn.go). Like the
// Socket, its state stays in the server's own properties. net.js keeps createServer and connect,
// and takes Server, normalizeArgs and checkBindError from internal/net/server.
type serverMod struct {
	s *socketMod
	r *js.Runtime

	ctor, proto, eeCtor, eeProto, captureRejection, asyncDispose            js.Value
	errAlreadyListen, errNotRunning, exceptionWithHostPort, uvExceptionHP   js.Value
	validatePort, getDefaultHighWaterMark, promisify, kEmptyObject, assert  js.Value
	normalizedArgs, isIP, isIPv6, convertIpv6, socketChannel, listenChannel js.Value
	cluster, dns                                                            js.Value
	isWindows                                                               bool

	setupListenHandle, createServerHandle, normalizeArgs, checkBindError js.Value
	emitErrorNT, emitListeningNT                                         js.Value
	onconnection                                                         goutil.HostFn

	closeNotRunning, onAborted, workerExit, oncount, onWorkerClose, lookupDone *js.FunctionTemplate
	onPrimary                                                                  *js.FunctionTemplate

	uvEINVAL, uvEADDRINUSE, tcpIPv6Only, tcpReusePort, pipeReadable, pipeWritable float64
	k                                                                             serverKeys
}

type serverKeys struct {
	uHandle, usingWorkers, workers, unref, listeningID, pauseOnConnect, highWaterMark    js.PropKey
	maxConnections, pipeName, connectionKey, host, path, backlog, exclusive, reusePort   js.PropKey
	ipv6Only, readableAll, writableAll, isPrimary, getServer, ref, listen, bind, bind6   js.PropKey
	onconnection, check, hasSubscribers, publish, error, asyncStart, asyncEnd, listen2   js.PropKey
	setPendingInstances, fchmod, lookup, all, socket, options, server, rHighWaterMark    js.PropKey
	wHighWaterMark, localAddress, localPort, localFamily, remoteAddress, remotePort      js.PropKey
	remoteFamily, splice, getConnections, env, message, flags, addressType, uConnections js.PropKey
}

type serverKey struct{}

func init() {
	builtin.RegisterInternal("internal/net/server", loadServer)
}

func loadServer(r *js.Runtime, module js.Value) error {
	if _, err := builtin.Require(r, "internal/net/socket"); err != nil {
		return err
	}
	s, _ := r.Data(socketKey{}).(*socketMod)
	if s == nil {
		return stderrors.New("net: internal/net/socket did not load")
	}
	m := &serverMod{s: s, r: r}
	if err := m.lookups(); err != nil {
		return err
	}
	if err := m.functions(); err != nil {
		return err
	}
	if err := m.class(); err != nil {
		return err
	}
	r.SetData(serverKey{}, m)
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, e := range []struct {
		name string
		v    js.Value
	}{
		{"Server", m.ctor}, {"createServerHandle", m.createServerHandle},
		{"normalizeArgs", m.normalizeArgs}, {"checkBindError", m.checkBindError},
	} {
		if err := exports.Set(e.name, e.v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

func (m *serverMod) lookups() error {
	r := m.r
	for _, x := range []struct {
		module, path string
		dst          *js.Value
	}{
		{"events", "", &m.eeCtor},
		{"events", "captureRejectionSymbol", &m.captureRejection},
		{"internal/errors", "codes.ERR_SERVER_ALREADY_LISTEN", &m.errAlreadyListen},
		{"internal/errors", "codes.ERR_SERVER_NOT_RUNNING", &m.errNotRunning},
		{"internal/errors", "ExceptionWithHostPort", &m.exceptionWithHostPort},
		{"internal/errors", "UVExceptionWithHostPort", &m.uvExceptionHP},
		{"internal/validators", "validatePort", &m.validatePort},
		{"internal/streams/state", "getDefaultHighWaterMark", &m.getDefaultHighWaterMark},
		{"internal/util", "promisify", &m.promisify},
		{"internal/util", "kEmptyObject", &m.kEmptyObject},
		{"internal/assert", "", &m.assert},
		{"internal/net", "normalizedArgsSymbol", &m.normalizedArgs},
		{"internal/net", "isIP", &m.isIP},
		{"internal/net", "isIPv6", &m.isIPv6},
	} {
		v, err := builtin.Require(r, x.module)
		if err != nil {
			return err
		}
		if x.path != "" {
			for _, name := range splitPath(x.path) {
				if v, err = v.Get(name); err != nil {
					return err
				}
			}
		}
		*x.dst = v.Keep()
	}
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	win, err := util.Get("isWindows")
	if err != nil {
		return err
	}
	m.isWindows = win.ToBoolean()
	if m.eeProto, err = m.eeCtor.Get("prototype"); err != nil {
		return err
	}
	m.eeProto = m.eeProto.Keep()
	if m.asyncDispose, err = r.Symbol("asyncDispose"); err != nil {
		return err
	}
	m.asyncDispose = m.asyncDispose.Keep()
	cares, err := builtin.Binding(r, "cares_wrap")
	if err != nil {
		return err
	}
	if m.convertIpv6, err = cares.Get("convertIpv6StringToBuffer"); err != nil {
		return err
	}
	m.convertIpv6 = m.convertIpv6.Keep()
	dc, err := builtin.Require(r, "diagnostics_channel")
	if err != nil {
		return err
	}
	if m.socketChannel, err = invokeNamed(dc, "channel", m.s.str("net.server.socket")); err != nil {
		return err
	}
	m.socketChannel = m.socketChannel.Keep()
	if m.listenChannel, err = invokeNamed(dc, "tracingChannel", m.s.str("net.server.listen")); err != nil {
		return err
	}
	m.listenChannel = m.listenChannel.Keep()
	for _, c := range []struct {
		binding, path string
		dst           *float64
	}{
		{"tcp_wrap", "constants.UV_TCP_IPV6ONLY", &m.tcpIPv6Only},
		{"tcp_wrap", "constants.UV_TCP_REUSEPORT", &m.tcpReusePort},
		{"pipe_wrap", "constants.UV_READABLE", &m.pipeReadable},
		{"pipe_wrap", "constants.UV_WRITABLE", &m.pipeWritable},
	} {
		v, err := builtin.Binding(r, c.binding)
		if err != nil {
			return err
		}
		for _, name := range splitPath(c.path) {
			if v, err = v.Get(name); err != nil {
				return err
			}
		}
		if *c.dst, err = v.ToNumber(); err != nil {
			return err
		}
	}
	einval, _ := builtin.UVErrno("EINVAL")
	eaddrinuse, _ := builtin.UVErrno("EADDRINUSE")
	m.uvEINVAL, m.uvEADDRINUSE = float64(einval), float64(eaddrinuse)
	return m.keys()
}

func (m *serverMod) keys() error {
	for _, k := range []struct {
		dst  *js.PropKey
		name string
	}{
		{&m.k.uHandle, "_handle"}, {&m.k.usingWorkers, "_usingWorkers"}, {&m.k.workers, "_workers"},
		{&m.k.unref, "_unref"}, {&m.k.listeningID, "_listeningId"},
		{&m.k.pauseOnConnect, "pauseOnConnect"}, {&m.k.highWaterMark, "highWaterMark"},
		{&m.k.maxConnections, "maxConnections"}, {&m.k.pipeName, "_pipeName"},
		{&m.k.connectionKey, "_connectionKey"}, {&m.k.host, "host"}, {&m.k.path, "path"},
		{&m.k.backlog, "backlog"}, {&m.k.exclusive, "exclusive"}, {&m.k.reusePort, "reusePort"},
		{&m.k.ipv6Only, "ipv6Only"}, {&m.k.readableAll, "readableAll"},
		{&m.k.writableAll, "writableAll"}, {&m.k.isPrimary, "isPrimary"},
		{&m.k.getServer, "_getServer"}, {&m.k.ref, "ref"}, {&m.k.listen, "listen"},
		{&m.k.bind, "bind"}, {&m.k.bind6, "bind6"}, {&m.k.onconnection, "onconnection"},
		{&m.k.check, "check"}, {&m.k.hasSubscribers, "hasSubscribers"}, {&m.k.publish, "publish"},
		{&m.k.error, "error"}, {&m.k.asyncStart, "asyncStart"}, {&m.k.asyncEnd, "asyncEnd"},
		{&m.k.listen2, "_listen2"}, {&m.k.setPendingInstances, "setPendingInstances"},
		{&m.k.fchmod, "fchmod"}, {&m.k.lookup, "lookup"}, {&m.k.all, "all"},
		{&m.k.socket, "socket"}, {&m.k.options, "options"}, {&m.k.server, "server"},
		{&m.k.rHighWaterMark, "readableHighWaterMark"}, {&m.k.wHighWaterMark, "writableHighWaterMark"},
		{&m.k.localAddress, "localAddress"}, {&m.k.localPort, "localPort"},
		{&m.k.localFamily, "localFamily"}, {&m.k.remoteAddress, "remoteAddress"},
		{&m.k.remotePort, "remotePort"}, {&m.k.remoteFamily, "remoteFamily"},
		{&m.k.splice, "splice"}, {&m.k.getConnections, "getConnections"}, {&m.k.env, "env"},
		{&m.k.message, "message"}, {&m.k.flags, "flags"}, {&m.k.addressType, "addressType"},
		{&m.k.uConnections, "_connections"},
	} {
		var err error
		if *k.dst, err = m.r.PropKey(k.name); err != nil {
			return err
		}
	}
	return nil
}

func (m *serverMod) functions() error {
	r := m.r
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&m.setupListenHandle, "setupListenHandle", 6, m.setupListenHandleJS},
		{&m.createServerHandle, "createServerHandle", 5, func(c js.FunctionCall) (js.Value, error) {
			return m.newServerHandle(c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4))
		}},
		{&m.normalizeArgs, "normalizeArgs", 1, m.normalizeArgsJS},
		{&m.checkBindError, "checkBindError", 3, func(c js.FunctionCall) (js.Value, error) {
			return m.bindError(c.Argument(0), c.Argument(1), c.Argument(2))
		}},
		{&m.emitErrorNT, "emitErrorNT", 2, func(c js.FunctionCall) (js.Value, error) {
			_, err := invoke(c.Argument(0), m.s.k.emit, m.s.str("error"), c.Argument(1))
			return js.Value{}, err
		}},
		{&m.emitListeningNT, "emitListeningNT", 1, m.emitListeningNTJS},
	} {
		v, err := r.NewLentMethod(f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		*f.dst = v.Keep()
	}
	f, err := r.NewLentMethod("onconnection", 2, m.onconnectionJS)
	if err != nil {
		return err
	}
	m.onconnection = goutil.HostFn{V: f.Keep(), Fn: m.onconnectionJS, K: m.k.onconnection}
	for _, t := range []struct {
		dst    **js.FunctionTemplate
		name   string
		length int
		fn     js.Func
	}{
		{&m.closeNotRunning, "close", 0, m.closeNotRunningJS},
		{&m.onAborted, "onAborted", 0, m.onAbortedJS},
		{&m.workerExit, "", 1, m.workerExitJS},
		{&m.oncount, "oncount", 2, m.oncountJS},
		{&m.onWorkerClose, "onWorkerClose", 0, m.onWorkerCloseJS},
		{&m.lookupDone, "", 2, m.lookupDoneJS},
		{&m.onPrimary, "listenOnPrimaryHandle", 2, m.onPrimaryJS},
	} {
		tmpl, err := r.NewFunctionTemplate(t.name, t.length, t.fn)
		if err != nil {
			return err
		}
		*t.dst = tmpl
	}
	return nil
}

// class makes Server and its prototype in node's order, and TCP.prototype's legacy owner.
func (m *serverMod) class() error {
	r := m.r
	ctor, err := r.NewLentConstructor("Server", m.construct)
	if err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("length", r.Number(2), false, false, true); err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	m.ctor, m.proto = ctor.Keep(), proto.Keep()
	if err := proto.SetPrototype(m.eeProto); err != nil {
		return err
	}
	if err := ctor.SetPrototype(m.eeCtor); err != nil {
		return err
	}
	type method struct {
		key    any
		name   string
		length int
		fn     js.Func
	}
	for _, p := range []any{
		"_listen2",
		method{"listen", "", 0, m.listenJS},
		method{"listening", "get", 0, m.listeningGet},
		method{"address", "", 0, m.addressJS},
		method{"getConnections", "", 1, m.getConnectionsJS},
		method{"close", "", 1, m.closeJS},
		method{m.asyncDispose, "", 0, m.asyncDisposeJS},
		method{"_emitCloseIfDrained", "", 0, m.emitCloseIfDrainedJS},
		method{m.captureRejection, "", 3, m.captureRejectionJS},
		method{"_setupWorker", "", 1, m.setupWorkerJS},
		method{"ref", "", 0, m.refJS},
		method{"unref", "", 0, m.unrefJS},
	} {
		switch p := p.(type) {
		case string:
			err = proto.DefineDataProperty(p, m.setupListenHandle, true, true, true)
		case method:
			var f js.Value
			if f, err = r.NewLentMethod(p.name, p.length, p.fn); err != nil {
				return err
			}
			if p.name == "get" {
				err = proto.DefineAccessorProperty(p.key, f, js.Value{}, true, true)
			} else {
				err = proto.DefineDataProperty(p.key, f, true, true, true)
			}
		}
		if err != nil {
			return err
		}
	}
	get, err := r.NewLentMethod("get", 0, func(c js.FunctionCall) (js.Value, error) {
		return c.This.GetKey(m.s.owner)
	})
	if err != nil {
		return err
	}
	set, err := r.NewLentMethod("set", 1, func(c js.FunctionCall) (js.Value, error) {
		v := c.Argument(0)
		return v, c.This.SetKeyValue(m.s.owner, v)
	})
	if err != nil {
		return err
	}
	return m.s.tcpProto.DefineAccessorProperty("owner", get, set, false, false)
}

func invokeNamed(o js.Value, name string, args ...js.Value) (js.Value, error) {
	f, err := o.Get(name)
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(o, args...)
}

// nextTick is process.nextTick(fn, ...args), the function read when called, as node's code does.
func (m *serverMod) nextTick(fn js.Value, args ...js.Value) error {
	tick, err := m.s.process.GetProp(m.s.k.nextTick)
	if err != nil {
		return err
	}
	_, err = tick.Call(m.s.process, append([]js.Value{fn}, args...)...)
	return err
}

// scopedNextTick is defaultTriggerAsyncIdScope(self[async_id_symbol], process.nextTick, fn, ...args).
func (m *serverMod) scopedNextTick(self, fn js.Value, args ...js.Value) error {
	id, err := self.GetKey(m.s.asyncID)
	if err != nil {
		return err
	}
	tick, err := m.s.process.GetProp(m.s.k.nextTick)
	if err != nil {
		return err
	}
	_, err = m.s.defaultTriggerAsyncIDScope.Call(js.Value{}, append([]js.Value{id, tick, fn}, args...)...)
	return err
}

// hasSubscribers is channel.hasSubscribers.
func (m *serverMod) hasSubscribers(ch js.Value) (bool, error) {
	v, err := ch.GetProp(m.k.hasSubscribers)
	return v.ToBoolean(), err
}

// publish is ch.publish({ k0: v0, k1: v1, ... }), kv alternating js.PropKey and js.Value.
func (m *serverMod) publish(ch js.Value, kv ...any) error {
	msg, err := m.r.NewObject()
	if err != nil {
		return err
	}
	for i := 0; i < len(kv); i += 2 {
		if err := msg.SetProp(kv[i].(js.PropKey), kv[i+1].(js.Value)); err != nil {
			return err
		}
	}
	_, err = invoke(ch, m.k.publish, msg)
	return err
}

// construct is node's Server(options, connectionListener).
func (m *serverMod) construct(c js.FunctionCall) (js.Value, error) {
	r, s, this := m.r, m.s, c.This
	options, listener := c.Argument(0), c.Argument(1)
	if ok, err := instanceOf(this, m.proto); err != nil {
		return js.Value{}, err
	} else if !ok {
		return r.New(m.ctor, options, listener)
	}
	if _, err := m.eeCtor.Call(this); err != nil {
		return js.Value{}, err
	}
	switch {
	case options.IsFunction():
		listener, options = options, m.kEmptyObject
		if _, err := invoke(this, s.k.on, s.str("connection"), listener); err != nil {
			return js.Value{}, err
		}
	case options.IsNullish() || options.IsObject():
		copied, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := goutil.CopyDataProperties(copied, options); err != nil {
			return js.Value{}, err
		}
		options = copied
		if listener.IsFunction() {
			if _, err := invoke(this, s.k.on, s.str("connection"), listener); err != nil {
				return js.Value{}, err
			}
		}
	default:
		return js.Value{}, s.throw(s.errInvalidArgType, s.str("options"), s.str("Object"), options)
	}
	delay, err := options.GetProp(s.k.keepAliveInitialDelay)
	if err != nil {
		return js.Value{}, err
	}
	if !delay.IsUndefined() {
		if _, err := s.validateNumber.Call(js.Value{}, delay, s.str("options.keepAliveInitialDelay")); err != nil {
			return js.Value{}, err
		}
		if f, _ := delay.ToNumber(); f < 0 {
			if err := options.SetProp(s.k.keepAliveInitialDelay, r.Number(0)); err != nil {
				return js.Value{}, err
			}
		}
	}
	hwm, err := options.GetProp(m.k.highWaterMark)
	if err != nil {
		return js.Value{}, err
	}
	if !hwm.IsUndefined() {
		if _, err := s.validateNumber.Call(js.Value{}, hwm, s.str("options.highWaterMark")); err != nil {
			return js.Value{}, err
		}
		if f, _ := hwm.ToNumber(); f < 0 {
			def, err := m.getDefaultHighWaterMark.Call(js.Value{})
			if err != nil {
				return js.Value{}, err
			}
			if err := options.SetProp(m.k.highWaterMark, def); err != nil {
				return js.Value{}, err
			}
		}
	}
	workers, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	if err := this.SetProp(m.k.uConnections, r.Number(0)); err != nil {
		return js.Value{}, err
	}
	if err := this.SetKeyValue(s.asyncID, r.Number(-1)); err != nil {
		return js.Value{}, err
	}
	for _, p := range []struct {
		k js.PropKey
		v js.Value
	}{
		{m.k.uHandle, s.null}, {m.k.usingWorkers, s.fls}, {m.k.workers, workers}, {m.k.unref, s.fls},
		{m.k.listeningID, r.Number(1)},
	} {
		if err := this.SetProp(p.k, p.v); err != nil {
			return js.Value{}, err
		}
	}
	aho, err := options.GetProp(s.k.allowHalfOpen)
	if err != nil {
		return js.Value{}, err
	}
	if !aho.ToBoolean() {
		aho = s.fls
	}
	bools := make([]js.Value, 3)
	for i, k := range []js.PropKey{m.k.pauseOnConnect, s.k.noDelay, s.k.keepAlive} {
		v, err := options.GetProp(k)
		if err != nil {
			return js.Value{}, err
		}
		bools[i] = r.Bool(v.ToBoolean())
	}
	if delay, err = options.GetProp(s.k.keepAliveInitialDelay); err != nil {
		return js.Value{}, err
	}
	ms, err := delay.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	if hwm, err = options.GetProp(m.k.highWaterMark); err != nil {
		return js.Value{}, err
	}
	if hwm.IsNullish() {
		if hwm, err = m.getDefaultHighWaterMark.Call(js.Value{}); err != nil {
			return js.Value{}, err
		}
	}
	for _, p := range []struct {
		k js.PropKey
		v js.Value
	}{
		{s.k.allowHalfOpen, aho}, {m.k.pauseOnConnect, bools[0]}, {s.k.noDelay, bools[1]},
		{s.k.keepAlive, bools[2]}, {s.k.keepAliveInitialDelay, r.Number(float64(toInt32(ms / 1000)))},
		{m.k.highWaterMark, hwm},
	} {
		if err := this.SetProp(p.k, p.v); err != nil {
			return js.Value{}, err
		}
	}
	bl, err := options.GetProp(s.k.blockList)
	if err != nil || !bl.ToBoolean() {
		return js.Value{}, err
	}
	if err := s.checkBlockList(bl); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, this.SetProp(s.k.blockList, bl)
}

// toNumber is net.js's toNumber: Number(x) when >= 0, else false.
func (m *serverMod) toNumber(x js.Value) (js.Value, error) {
	f, err := x.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	if f >= 0 {
		return m.r.Number(f), nil
	}
	return m.s.fls, nil
}

// isPipeName is net.js's isPipeName: a string that is not a non-negative number.
func (m *serverMod) isPipeName(v js.Value) (bool, error) {
	if !v.IsString() {
		return false, nil
	}
	n, err := m.toNumber(v)
	return n.StrictEquals(m.s.fls), err
}

// normalize is node's normalizeArgs: [options, cb] (cb a function or null).
func (m *serverMod) normalize(args []js.Value) (options, cb js.Value, err error) {
	r := m.r
	if len(args) == 0 {
		options, err = r.NewObject()
		return options, m.s.null, err
	}
	arg0 := args[0]
	if arg0.IsObject() && !arg0.IsFunction() {
		options = arg0
	} else {
		if options, err = r.NewObject(); err != nil {
			return
		}
		var pipe bool
		if pipe, err = m.isPipeName(arg0); err != nil {
			return
		}
		if pipe {
			err = options.SetProp(m.k.path, arg0)
		} else if err = options.SetProp(m.s.k.port, arg0); err == nil && len(args) > 1 && args[1].IsString() {
			err = options.SetProp(m.k.host, args[1])
		}
		if err != nil {
			return
		}
	}
	cb = args[len(args)-1]
	if !cb.IsFunction() {
		cb = m.s.null
	}
	return options, cb, nil
}

func (m *serverMod) normalizeArgsJS(c js.FunctionCall) (js.Value, error) {
	a := c.Argument(0)
	n, err := a.Length()
	if err != nil {
		return js.Value{}, err
	}
	args := make([]js.Value, n)
	for i := range args {
		if args[i], err = a.GetIndex(int64(i)); err != nil {
			return js.Value{}, err
		}
	}
	options, cb, err := m.normalize(args)
	if err != nil {
		return js.Value{}, err
	}
	arr, err := m.r.NewArray(options, cb)
	if err != nil {
		return js.Value{}, err
	}
	return arr, arr.SetKeyValue(m.normalizedArgs, m.r.Bool(true))
}

// bindError is net.js's checkBindError: a bind that took another port than port is EADDRINUSE.
func (m *serverMod) bindError(errv, port, handle js.Value) (js.Value, error) {
	r, s := m.r, m.s
	if !isZero(errv) {
		return errv, nil
	}
	if p, err := port.ToNumber(); err != nil || !(p > 0) {
		return errv, err
	}
	gsn, err := handle.GetProp(s.k.getsockname)
	if err != nil || !gsn.ToBoolean() {
		return errv, err
	}
	out, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if errv, err = gsn.Call(handle, out); err != nil {
		return js.Value{}, err
	}
	if !isZero(errv) {
		return errv, nil
	}
	got, err := out.GetProp(s.k.port)
	if err != nil {
		return js.Value{}, err
	}
	if !port.StrictEquals(got) {
		if s.dbg.On() {
			gs, _ := got.ToString()
			ps, _ := port.ToString()
			if err := s.dbg.Log(s.str("checkBindError, bound to " + gs + " instead of " + ps)); err != nil {
				return js.Value{}, err
			}
		}
		return r.Number(m.uvEADDRINUSE), nil
	}
	return errv, nil
}

func isZero(v js.Value) bool {
	f, err := v.ToNumber()
	return err == nil && v.IsNumber() && f == 0
}
