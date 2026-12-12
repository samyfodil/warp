package net

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// connectState is connect's part of the Socket (lib/net.js, docs/84 step 5): Socket.prototype.connect,
// the lookup, bind and connect under it, family autoselection over several addresses, afterConnect,
// and the autoselection defaults. normalizeArgs and checkBindError are here too, for connect and the
// Server's listen.
type connectState struct {
	normalizedArgs, isIP, kReinitializeHandle, kPerfCtx, assert, dns                       js.Value
	exceptionWithHostPort, aggregateError, errMissingArgs, errInvalidIP                    js.Value
	errInvalidFamily, errIPBlocked, errConnTimeout, validateString, validatePort           js.Value
	validateBoolean, validateFunction, tcpConnectWrap, pipeConnectWrap, setTimeout         js.Value
	hasObserver, startPerf, stopPerf                                                       js.Value
	normalizeArgs, checkBindError, internalConnect, internalConnectMultiple                js.Value
	multipleTimeout, connectErrorNT                                                        js.Value
	getDefaultFamily, setDefaultFamily, getDefaultAttemptTimeout, setDefaultAttemptTimeout js.Value
	afterConnect                                                                           goutil.HostFn

	ipConnect, lookupScope, emitLookup, multipleScope, multipleLookup, emitMultiple *js.FunctionTemplate
	afterConnectMultiple                                                            *js.FunctionTemplate

	isWindows, autoSelectFamily                                  bool
	autoSelectFamilyAttemptTimeout                               float64
	uvECANCELED, uvETIMEDOUT, uvEADDRINUSE, uvEINVAL, addrConfig float64
	k                                                            connectKeys
}

type connectKeys struct {
	path, hostOpt, lookup, family, hints, all, localAddress, localPort, autoSelectFamily js.PropKey
	attemptTimeout, attempted, addressType, bind, bind6, connect, connect6, check        js.PropKey
	socket, addresses, current, errors, timeout, flags, push, isPaused, ref, unref       js.PropKey
	typ, name, detail, addrConfig                                                        js.PropKey
}

func (m *socketMod) connectLookups() error {
	r, cn := m.r, &m.cn
	for _, x := range []struct {
		module, path string
		dst          *js.Value
	}{
		{"internal/net", "normalizedArgsSymbol", &cn.normalizedArgs},
		{"internal/net", "isIP", &cn.isIP},
		{"internal/net", "kReinitializeHandle", &cn.kReinitializeHandle},
		{"internal/assert", "", &cn.assert},
		{"internal/errors", "ExceptionWithHostPort", &cn.exceptionWithHostPort},
		{"internal/errors", "NodeAggregateError", &cn.aggregateError},
		{"internal/errors", "codes.ERR_MISSING_ARGS", &cn.errMissingArgs},
		{"internal/errors", "codes.ERR_INVALID_IP_ADDRESS", &cn.errInvalidIP},
		{"internal/errors", "codes.ERR_INVALID_ADDRESS_FAMILY", &cn.errInvalidFamily},
		{"internal/errors", "codes.ERR_IP_BLOCKED", &cn.errIPBlocked},
		{"internal/errors", "codes.ERR_SOCKET_CONNECTION_TIMEOUT", &cn.errConnTimeout},
		{"internal/validators", "validateString", &cn.validateString},
		{"internal/validators", "validatePort", &cn.validatePort},
		{"internal/validators", "validateBoolean", &cn.validateBoolean},
		{"internal/validators", "validateFunction", &cn.validateFunction},
		{"timers", "setTimeout", &cn.setTimeout},
		{"internal/perf/observe", "hasObserver", &cn.hasObserver},
		{"internal/perf/observe", "startPerf", &cn.startPerf},
		{"internal/perf/observe", "stopPerf", &cn.stopPerf},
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
	for _, b := range []struct {
		binding, name string
		dst           *js.Value
	}{
		{"tcp_wrap", "TCPConnectWrap", &cn.tcpConnectWrap},
		{"pipe_wrap", "PipeConnectWrap", &cn.pipeConnectWrap},
	} {
		v, err := builtin.Binding(r, b.binding)
		if err != nil {
			return err
		}
		if v, err = v.Get(b.name); err != nil {
			return err
		}
		*b.dst = v.Keep()
	}
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	win, err := util.Get("isWindows")
	if err != nil {
		return err
	}
	cn.isWindows = win.ToBoolean()
	options, err := builtin.Require(r, "internal/options")
	if err != nil {
		return err
	}
	v, err := invokeNamed(options, "getOptionValue", m.str("--network-family-autoselection"))
	if err != nil {
		return err
	}
	cn.autoSelectFamily = v.ToBoolean()
	if v, err = invokeNamed(options, "getOptionValue", m.str("--network-family-autoselection-attempt-timeout")); err != nil {
		return err
	}
	if cn.autoSelectFamilyAttemptTimeout, err = v.ToNumber(); err != nil {
		return err
	}
	sym, err := r.NewSymbol("kPerfHooksNetConnectContext")
	if err != nil {
		return err
	}
	cn.kPerfCtx = sym.Keep()
	for _, e := range []struct {
		name string
		dst  *float64
	}{{"ECANCELED", &cn.uvECANCELED}, {"ETIMEDOUT", &cn.uvETIMEDOUT}, {"EADDRINUSE", &cn.uvEADDRINUSE}, {"EINVAL", &cn.uvEINVAL}} {
		code, _ := builtin.UVErrno(e.name)
		*e.dst = float64(code)
	}
	for _, k := range []struct {
		dst  *js.PropKey
		name string
	}{
		{&cn.k.path, "path"}, {&cn.k.hostOpt, "host"}, {&cn.k.lookup, "lookup"}, {&cn.k.family, "family"},
		{&cn.k.hints, "hints"}, {&cn.k.all, "all"}, {&cn.k.localAddress, "localAddress"},
		{&cn.k.localPort, "localPort"}, {&cn.k.autoSelectFamily, "autoSelectFamily"},
		{&cn.k.attemptTimeout, "autoSelectFamilyAttemptTimeout"},
		{&cn.k.attempted, "autoSelectFamilyAttemptedAddresses"}, {&cn.k.addressType, "addressType"},
		{&cn.k.bind, "bind"}, {&cn.k.bind6, "bind6"}, {&cn.k.connect, "connect"}, {&cn.k.connect6, "connect6"},
		{&cn.k.check, "check"}, {&cn.k.socket, "socket"}, {&cn.k.addresses, "addresses"},
		{&cn.k.current, "current"}, {&cn.k.errors, "errors"}, {&cn.k.timeout, "timeout"},
		{&cn.k.flags, "flags"}, {&cn.k.push, "push"}, {&cn.k.isPaused, "isPaused"}, {&cn.k.ref, "ref"},
		{&cn.k.unref, "unref"}, {&cn.k.typ, "type"}, {&cn.k.name, "name"}, {&cn.k.detail, "detail"},
		{&cn.k.addrConfig, "ADDRCONFIG"},
	} {
		if *k.dst, err = r.PropKey(k.name); err != nil {
			return err
		}
	}
	return nil
}

func (m *socketMod) connectFunctions() error {
	r, cn := m.r, &m.cn
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&cn.normalizeArgs, "normalizeArgs", 1, m.normalizeArgsJS},
		{&cn.checkBindError, "checkBindError", 3, func(c js.FunctionCall) (js.Value, error) {
			return m.bindError(c.Argument(0), c.Argument(1), c.Argument(2))
		}},
		{&cn.internalConnect, "internalConnect", 7, func(c js.FunctionCall) (js.Value, error) {
			var a [7]js.Value
			copy(a[:], c.Arguments)
			return js.Value{}, m.internalConnectGo(a[0], a[1], a[2], a[3], a[4], a[5], a[6])
		}},
		{&cn.internalConnectMultiple, "internalConnectMultiple", 2, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.internalConnectMultipleGo(c.Argument(0), c.Argument(1).ToBoolean())
		}},
		{&cn.multipleTimeout, "internalConnectMultipleTimeout", 3, m.multipleTimeoutJS},
		{&cn.connectErrorNT, "connectErrorNT", 2, func(c js.FunctionCall) (js.Value, error) {
			_, err := invoke(c.Argument(0), m.k.destroy, c.Argument(1))
			return js.Value{}, err
		}},
		{&cn.getDefaultFamily, "getDefaultAutoSelectFamily", 0, func(js.FunctionCall) (js.Value, error) {
			return r.Bool(cn.autoSelectFamily), nil
		}},
		{&cn.setDefaultFamily, "setDefaultAutoSelectFamily", 1, func(c js.FunctionCall) (js.Value, error) {
			v := c.Argument(0)
			if _, err := cn.validateBoolean.Call(js.Value{}, v, m.str("value")); err != nil {
				return js.Value{}, err
			}
			cn.autoSelectFamily = v.ToBoolean()
			return js.Value{}, nil
		}},
		{&cn.getDefaultAttemptTimeout, "getDefaultAutoSelectFamilyAttemptTimeout", 0, func(js.FunctionCall) (js.Value, error) {
			return r.Number(cn.autoSelectFamilyAttemptTimeout), nil
		}},
		{&cn.setDefaultAttemptTimeout, "setDefaultAutoSelectFamilyAttemptTimeout", 1, func(c js.FunctionCall) (js.Value, error) {
			v := c.Argument(0)
			if _, err := m.validateInt32.Call(js.Value{}, v, m.str("value"), r.Number(1)); err != nil {
				return js.Value{}, err
			}
			f, err := v.ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			cn.autoSelectFamilyAttemptTimeout = max(f, 10)
			return js.Value{}, nil
		}},
	} {
		v, err := r.NewLentMethod(f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		*f.dst = v.Keep()
	}
	ac, err := r.NewLentMethod("afterConnect", 5, m.afterConnectJS)
	if err != nil {
		return err
	}
	cn.afterConnect = goutil.HostFn{V: ac.Keep(), Fn: m.afterConnectJS, K: m.k.oncomplete}
	for _, t := range []struct {
		dst    **js.FunctionTemplate
		name   string
		length int
		fn     js.Func
	}{
		{&cn.ipConnect, "", 0, m.ipConnectJS},
		{&cn.lookupScope, "", 0, m.lookupScopeJS},
		{&cn.emitLookup, "emitLookup", 3, m.emitLookupJS},
		{&cn.multipleScope, "", 0, m.multipleScopeJS},
		{&cn.multipleLookup, "emitLookup", 0, m.multipleLookupJS},
		{&cn.emitMultiple, "emitLookup", 2, m.emitMultipleJS},
		{&cn.afterConnectMultiple, "bound afterConnectMultiple", 5, m.afterConnectMultipleJS},
	} {
		tmpl, err := r.NewFunctionTemplate(t.name, t.length, t.fn)
		if err != nil {
			return err
		}
		*t.dst = tmpl
	}
	return nil
}

// toNumber is net.js's toNumber: Number(x) when >= 0, else false.
func (m *socketMod) toNumber(x js.Value) (js.Value, error) {
	f, err := x.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	if f >= 0 {
		return m.r.Number(f), nil
	}
	return m.fls, nil
}

// isPipeName is net.js's isPipeName: a string that is not a non-negative number.
func (m *socketMod) isPipeName(v js.Value) (bool, error) {
	if !v.IsString() {
		return false, nil
	}
	n, err := m.toNumber(v)
	return n.StrictEquals(m.fls), err
}

// normalize is node's normalizeArgs: [options, cb] (cb a function or null).
func (m *socketMod) normalize(args []js.Value) (options, cb js.Value, err error) {
	r := m.r
	if len(args) == 0 {
		options, err = r.NewObject()
		return options, m.null, err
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
			err = options.SetProp(m.cn.k.path, arg0)
		} else if err = options.SetProp(m.k.port, arg0); err == nil && len(args) > 1 && args[1].IsString() {
			err = options.SetProp(m.cn.k.hostOpt, args[1])
		}
		if err != nil {
			return
		}
	}
	cb = args[len(args)-1]
	if !cb.IsFunction() {
		cb = m.null
	}
	return options, cb, nil
}

func (m *socketMod) normalizeArgsJS(c js.FunctionCall) (js.Value, error) {
	a := c.Argument(0)
	n, err := a.Length()
	if err != nil {
		return js.Value{}, err
	}
	args, err := items(a, int(n))
	if err != nil {
		return js.Value{}, err
	}
	options, cb, err := m.normalize(args)
	if err != nil {
		return js.Value{}, err
	}
	arr, err := m.r.NewArray(options, cb)
	if err != nil {
		return js.Value{}, err
	}
	return arr, arr.SetKeyValue(m.cn.normalizedArgs, m.r.Bool(true))
}

// bindError is net.js's checkBindError: a bind that took another port than port is EADDRINUSE.
func (m *socketMod) bindError(errv, port, handle js.Value) (js.Value, error) {
	r := m.r
	if !isZero(errv) {
		return errv, nil
	}
	if p, err := port.ToNumber(); err != nil || !(p > 0) {
		return errv, err
	}
	gsn, err := handle.GetProp(m.k.getsockname)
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
	got, err := out.GetProp(m.k.port)
	if err != nil {
		return js.Value{}, err
	}
	if !port.StrictEquals(got) {
		if m.dbg.On() {
			gs, _ := got.ToString()
			ps, _ := port.ToString()
			if err := m.dbg.Log(m.str("checkBindError, bound to " + gs + " instead of " + ps)); err != nil {
				return js.Value{}, err
			}
		}
		return r.Number(m.cn.uvEADDRINUSE), nil
	}
	return errv, nil
}

func isZero(v js.Value) bool {
	f, err := v.ToNumber()
	return err == nil && v.IsNumber() && f == 0
}

// isNumber is v === n for a number n.
func isNumber(v js.Value, n float64) bool {
	f, err := v.ToNumber()
	return err == nil && v.IsNumber() && f == n
}

// scoped is defaultTriggerAsyncIdScope(self[async_id_symbol], fn, ...args).
func (m *socketMod) scoped(self, fn js.Value, args ...js.Value) error {
	id, err := self.GetKey(m.asyncID)
	if err != nil {
		return err
	}
	_, err = m.defaultTriggerAsyncIDScope.Call(js.Value{}, append([]js.Value{id, fn}, args...)...)
	return err
}

// tick is process.nextTick(fn, ...args).
func (m *socketMod) tick(fn js.Value, args ...js.Value) error {
	nt, err := m.process.GetProp(m.k.nextTick)
	if err != nil {
		return err
	}
	_, err = nt.Call(m.process, append([]js.Value{fn}, args...)...)
	return err
}

// scopedTick is defaultTriggerAsyncIdScope(self[async_id_symbol], process.nextTick, fn, ...args).
func (m *socketMod) scopedTick(self, fn js.Value, args ...js.Value) error {
	nt, err := m.process.GetProp(m.k.nextTick)
	if err != nil {
		return err
	}
	return m.scoped(self, nt, append([]js.Value{fn}, args...)...)
}

// connectJS is node's Socket.prototype.connect(...args).
func (m *socketMod) connectJS(c js.FunctionCall) (js.Value, error) {
	r, cn, this := m.r, &m.cn, c.This
	var options, cb js.Value
	normalized := false
	if a0 := c.Argument(0); a0.IsArray() {
		flag, err := a0.GetKey(cn.normalizedArgs)
		if err != nil {
			return js.Value{}, err
		}
		if flag.ToBoolean() {
			d, err := items(a0, 2)
			if err != nil {
				return js.Value{}, err
			}
			options, cb, normalized = d[0], d[1], true
		}
	}
	if !normalized {
		var err error
		if options, cb, err = m.normalize(c.Arguments); err != nil {
			return js.Value{}, err
		}
	}
	if !cb.IsNull() {
		if _, err := invoke(this, m.k.once, m.str("connect"), cb); err != nil {
			return js.Value{}, err
		}
	}
	parent, err := this.GetProp(m.k.parent)
	if err != nil {
		return js.Value{}, err
	}
	if pc, err := get(parent, m.k.connecting); err != nil {
		return js.Value{}, err
	} else if pc.ToBoolean() {
		return this, nil
	}
	port, err := options.GetProp(m.k.port)
	if err != nil {
		return js.Value{}, err
	}
	if port.IsUndefined() {
		path, err := options.GetProp(cn.k.path)
		if err != nil {
			return js.Value{}, err
		}
		if path.IsNullish() {
			names, err := r.NewArray(m.str("options"), m.str("port"), m.str("path"))
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.throw(cn.errMissingArgs, names)
		}
	}
	w, err := this.GetProp(m.k.write)
	if err != nil {
		return js.Value{}, err
	}
	pw, err := m.proto.GetProp(m.k.write)
	if err != nil {
		return js.Value{}, err
	}
	if !w.StrictEquals(pw) {
		if err := this.SetProp(m.k.write, pw); err != nil {
			return js.Value{}, err
		}
	}
	if d, err := this.GetProp(m.k.destroyed); err != nil {
		return js.Value{}, err
	} else if d.ToBoolean() {
		if err := m.setHandle(this, m.null); err != nil {
			return js.Value{}, err
		}
		for _, k := range []js.PropKey{m.k.peername, m.k.sockname} {
			if err := this.SetProp(k, m.null); err != nil {
				return js.Value{}, err
			}
		}
	}
	path, err := options.GetProp(cn.k.path)
	if err != nil {
		return js.Value{}, err
	}
	pipe := path.ToBoolean()
	if err := m.debug(m.str("pipe"), r.Bool(pipe), path); err != nil {
		return js.Value{}, err
	}
	if h, err := m.handle(this); err != nil {
		return js.Value{}, err
	} else if !h.ToBoolean() {
		if pipe {
			h, err = r.New(m.pipeCtor, m.pipeSocket)
		} else {
			h, err = r.New(m.tcpCtor, m.tcpSocket)
		}
		if err != nil {
			return js.Value{}, err
		}
		if err := m.setHandle(this, h); err != nil {
			return js.Value{}, err
		}
		if err := m.initHandle(this); err != nil {
			return js.Value{}, err
		}
	}
	if _, err := m.unrefTimer.Invoke(this); err != nil {
		return js.Value{}, err
	}
	if err := this.SetProp(m.k.connecting, r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	if pipe {
		if _, err := cn.validateString.Call(js.Value{}, path, m.str("options.path")); err != nil {
			return js.Value{}, err
		}
		return this, m.scoped(this, cn.internalConnect, this, path)
	}
	return this, m.lookupAndConnect(this, options)
}

// lookupAndConnect is node's lookupAndConnect: the checks of options, then an IP host's connect on
// the next tick, or a lookup of the host (all its addresses when autoselecting the family).
func (m *socketMod) lookupAndConnect(self, options js.Value) error {
	r, cn := m.r, &m.cn
	localAddress, err := options.GetProp(cn.k.localAddress)
	if err != nil {
		return err
	}
	localPort, err := options.GetProp(cn.k.localPort)
	if err != nil {
		return err
	}
	host, err := options.GetProp(cn.k.hostOpt)
	if err != nil {
		return err
	}
	if !host.ToBoolean() {
		host = m.str("localhost")
	}
	port, err := options.GetProp(m.k.port)
	if err != nil {
		return err
	}
	timeout, err := options.GetProp(cn.k.attemptTimeout)
	if err != nil {
		return err
	}
	autoSelect, err := options.GetProp(cn.k.autoSelectFamily)
	if err != nil {
		return err
	}
	if _, err := cn.validateString.Call(js.Value{}, host, m.str("options.host")); err != nil {
		return err
	}
	if localAddress.ToBoolean() {
		ip, err := cn.isIP.Call(js.Value{}, localAddress)
		if err != nil {
			return err
		}
		if !ip.ToBoolean() {
			return m.throw(cn.errInvalidIP, localAddress)
		}
	}
	if localPort.ToBoolean() {
		if _, err := m.validateNumber.Call(js.Value{}, localPort, m.str("options.localPort")); err != nil {
			return err
		}
	}
	if !port.IsUndefined() {
		if !port.IsNumber() && !port.IsString() {
			types, err := r.NewArray(m.str("number"), m.str("string"))
			if err != nil {
				return err
			}
			return m.throw(m.errInvalidArgType, m.str("options.port"), types, port)
		}
		if _, err := cn.validatePort.Call(js.Value{}, port); err != nil {
			return err
		}
	}
	p, err := port.ToNumber()
	if err != nil {
		return err
	}
	port = r.Number(float64(toInt32(p)))
	if !autoSelect.IsNullish() {
		if _, err := cn.validateBoolean.Call(js.Value{}, autoSelect, m.str("options.autoSelectFamily")); err != nil {
			return err
		}
	} else {
		autoSelect = r.Bool(cn.autoSelectFamily)
	}
	if !timeout.IsNullish() {
		if _, err := m.validateInt32.Call(js.Value{}, timeout, m.str("options.autoSelectFamilyAttemptTimeout"), r.Number(1)); err != nil {
			return err
		}
		if t, _ := timeout.ToNumber(); t < 10 {
			timeout = r.Number(10)
		}
	} else {
		timeout = r.Number(cn.autoSelectFamilyAttemptTimeout)
	}
	addressType, err := cn.isIP.Call(js.Value{}, host)
	if err != nil {
		return err
	}
	if addressType.ToBoolean() {
		data, err := r.NewArray(self, host, port, addressType, localAddress, localPort)
		if err != nil {
			return err
		}
		fn, err := cn.ipConnect.New(data)
		if err != nil {
			return err
		}
		return m.scopedTick(self, fn)
	}
	if lookup, err := options.GetProp(cn.k.lookup); err != nil {
		return err
	} else if !lookup.IsNullish() {
		if _, err := cn.validateFunction.Call(js.Value{}, lookup, m.str("options.lookup")); err != nil {
			return err
		}
	}
	if !cn.dns.IsObject() {
		dns, err := builtin.Require(r, "dns")
		if err != nil {
			return err
		}
		cn.dns = dns.Keep()
	}
	family, err := options.GetProp(cn.k.family)
	if err != nil {
		return err
	}
	switch {
	case family.StrictEquals(m.str("IPv4")):
		family = r.Number(4)
	case family.StrictEquals(m.str("IPv6")):
		family = r.Number(6)
	}
	hints, err := options.GetProp(cn.k.hints)
	if err != nil {
		return err
	}
	if !hints.ToBoolean() {
		hints = r.Number(0)
	}
	dnsopts, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := dnsopts.SetProp(cn.k.family, family); err != nil {
		return err
	}
	if err := dnsopts.SetProp(cn.k.hints, hints); err != nil {
		return err
	}
	v46 := isNumber(family, 4) || isNumber(family, 6)
	if !cn.isWindows && !v46 && isNumber(hints, 0) {
		ac, err := cn.dns.GetProp(cn.k.addrConfig)
		if err != nil {
			return err
		}
		if err := dnsopts.SetProp(cn.k.hints, ac); err != nil {
			return err
		}
	}
	if err := m.debug(m.str("connect: find host"), host); err != nil {
		return err
	}
	if err := m.debug(m.str("connect: dns options"), dnsopts); err != nil {
		return err
	}
	if err := self.SetProp(m.k.host, host); err != nil {
		return err
	}
	lookup, err := options.GetProp(cn.k.lookup)
	if err != nil {
		return err
	}
	if !lookup.ToBoolean() {
		if lookup, err = cn.dns.GetProp(cn.k.lookup); err != nil {
			return err
		}
	}
	if !v46 && !localAddress.ToBoolean() && autoSelect.ToBoolean() {
		if err := m.debug(m.str("connect: autodetecting")); err != nil {
			return err
		}
		if err := dnsopts.SetProp(cn.k.all, r.Bool(true)); err != nil {
			return err
		}
		data, err := r.NewArray(self, lookup, host, options, dnsopts, port, localAddress, localPort, timeout)
		if err != nil {
			return err
		}
		fn, err := cn.multipleScope.New(data)
		if err != nil {
			return err
		}
		return m.scoped(self, fn)
	}
	data, err := r.NewArray(self, lookup, host, options, dnsopts, port, localAddress, localPort)
	if err != nil {
		return err
	}
	fn, err := cn.lookupScope.New(data)
	if err != nil {
		return err
	}
	return m.scoped(self, fn)
}

// ipConnectJS is lookupAndConnect's next tick for an IP host: connect unless no longer connecting.
func (m *socketMod) ipConnectJS(c js.FunctionCall) (js.Value, error) {
	d, err := items(c.Data, 6)
	if err != nil {
		return js.Value{}, err
	}
	self := d[0]
	if on, err := self.GetProp(m.k.connecting); err != nil || !on.ToBoolean() {
		return js.Value{}, err
	}
	return js.Value{}, m.scoped(self, m.cn.internalConnect, d...)
}

// lookupScopeJS is lookupAndConnect's lookup(host, dnsopts, emitLookup), in the socket's trigger scope.
func (m *socketMod) lookupScopeJS(c js.FunctionCall) (js.Value, error) {
	d, err := items(c.Data, 5)
	if err != nil {
		return js.Value{}, err
	}
	emit, err := m.cn.emitLookup.New(c.Data)
	if err != nil {
		return js.Value{}, err
	}
	_, err = d[1].Call(js.Value{}, d[2], d[4], emit)
	return js.Value{}, err
}

// emitLookupJS is lookupAndConnect's lookup callback (err, ip, addressType): 'lookup', then the
// connect, or an error on the next tick when the lookup failed or gave no usable address.
func (m *socketMod) emitLookupJS(c js.FunctionCall) (js.Value, error) {
	r, cn := m.r, &m.cn
	d, err := items(c.Data, 8)
	if err != nil {
		return js.Value{}, err
	}
	self, host, options, port, localAddress, localPort := d[0], d[2], d[3], d[5], d[6], d[7]
	errv, ip, addressType := c.Argument(0), c.Argument(1), c.Argument(2)
	if _, err := invoke(self, m.k.emit, m.str("lookup"), errv, ip, addressType, host); err != nil {
		return js.Value{}, err
	}
	if on, err := self.GetProp(m.k.connecting); err != nil || !on.ToBoolean() {
		return js.Value{}, err
	}
	if errv.ToBoolean() {
		return js.Value{}, m.tick(cn.connectErrorNT, self, errv)
	}
	valid := ip.IsString()
	if valid {
		is, err := cn.isIP.Call(js.Value{}, ip)
		if err != nil {
			return js.Value{}, err
		}
		valid = is.ToBoolean()
	}
	if !valid {
		e, err := r.New(cn.errInvalidIP, ip)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.tick(cn.connectErrorNT, self, e)
	}
	if !isNumber(addressType, 4) && !isNumber(addressType, 6) {
		e, err := m.familyError(addressType, options)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.tick(cn.connectErrorNT, self, e)
	}
	if _, err := m.unrefTimer.Invoke(self); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.scoped(self, cn.internalConnect, self, ip, port, addressType, localAddress, localPort)
}

// familyError is new ERR_INVALID_ADDRESS_FAMILY(addressType, options.host, options.port).
func (m *socketMod) familyError(addressType, options js.Value) (js.Value, error) {
	host, err := options.GetProp(m.cn.k.hostOpt)
	if err != nil {
		return js.Value{}, err
	}
	port, err := options.GetProp(m.k.port)
	if err != nil {
		return js.Value{}, err
	}
	return m.r.New(m.cn.errInvalidFamily, addressType, host, port)
}

// multipleScopeJS is lookupAndConnect's call of lookupAndConnectMultiple, which looks the host up in
// the socket's trigger scope again.
func (m *socketMod) multipleScopeJS(c js.FunctionCall) (js.Value, error) {
	self, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	fn, err := m.cn.multipleLookup.New(c.Data)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.scoped(self, fn)
}

func (m *socketMod) multipleLookupJS(c js.FunctionCall) (js.Value, error) {
	d, err := items(c.Data, 5)
	if err != nil {
		return js.Value{}, err
	}
	emit, err := m.cn.emitMultiple.New(c.Data)
	if err != nil {
		return js.Value{}, err
	}
	_, err = d[1].Call(js.Value{}, d[2], d[4], emit)
	return js.Value{}, err
}

// emitMultipleJS is lookupAndConnectMultiple's lookup callback (err, addresses): a 'lookup' per
// address; the valid ones, each once, alternating families from the first's; one connects as a
// single address, more go to internalConnectMultiple.
func (m *socketMod) emitMultipleJS(c js.FunctionCall) (js.Value, error) {
	r, cn := m.r, &m.cn
	d, err := items(c.Data, 9)
	if err != nil {
		return js.Value{}, err
	}
	self, host, options, port, localAddress, localPort, timeout := d[0], d[2], d[3], d[5], d[6], d[7], d[8]
	errv, addresses := c.Argument(0), c.Argument(1)
	if on, err := self.GetProp(m.k.connecting); err != nil || !on.ToBoolean() {
		return js.Value{}, err
	}
	if errv.ToBoolean() {
		if _, err := invoke(self, m.k.emit, m.str("lookup"), errv, js.Value{}, js.Value{}, host); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.tick(cn.connectErrorNT, self, errv)
	}
	var valid, ips [2][]js.Value
	first6 := -1
	n, err := addresses.Length()
	if err != nil {
		return js.Value{}, err
	}
	for i := int64(0); i < n; i++ {
		address, err := addresses.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		ip, err := address.GetProp(m.k.address)
		if err != nil {
			return js.Value{}, err
		}
		addressType, err := address.GetProp(m.k.family)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := invoke(self, m.k.emit, m.str("lookup"), errv, ip, addressType, host); err != nil {
			return js.Value{}, err
		}
		if on, err := self.GetProp(m.k.connecting); err != nil || !on.ToBoolean() {
			return js.Value{}, err
		}
		is, err := cn.isIP.Call(js.Value{}, ip)
		if err != nil {
			return js.Value{}, err
		}
		six := isNumber(addressType, 6)
		if !is.ToBoolean() || !six && !isNumber(addressType, 4) {
			continue
		}
		if first6 < 0 {
			first6 = 0
			if six {
				first6 = 1
			}
		}
		dest := 0
		if six != (first6 == 1) {
			dest = 1
		}
		seen := false
		for _, x := range ips[dest] {
			if x.StrictEquals(ip) {
				seen = true
				break
			}
		}
		if !seen {
			valid[dest] = append(valid[dest], address)
			ips[dest] = append(ips[dest], ip)
		}
	}
	if len(valid[0]) == 0 && len(valid[1]) == 0 {
		first, err := addresses.GetIndex(0)
		if err != nil {
			return js.Value{}, err
		}
		ip, err := first.GetProp(m.k.address)
		if err != nil {
			return js.Value{}, err
		}
		addressType, err := first.GetProp(m.k.family)
		if err != nil {
			return js.Value{}, err
		}
		is, err := cn.isIP.Call(js.Value{}, ip)
		if err != nil {
			return js.Value{}, err
		}
		var e js.Value
		switch {
		case !is.ToBoolean():
			e, err = r.New(cn.errInvalidIP, ip)
		case !isNumber(addressType, 4) && !isNumber(addressType, 6):
			e, err = m.familyError(addressType, options)
		default:
			return js.Value{}, nil
		}
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.tick(cn.connectErrorNT, self, e)
	}
	var toAttempt []js.Value
	for i := 0; i < max(len(valid[0]), len(valid[1])); i++ {
		for _, v := range valid {
			if i < len(v) {
				toAttempt = append(toAttempt, v[i])
			}
		}
	}
	if len(toAttempt) == 1 {
		if err := m.debug(m.str("connect/multiple: only one address found, switching back to single connection")); err != nil {
			return js.Value{}, err
		}
		ip, err := toAttempt[0].GetProp(m.k.address)
		if err != nil {
			return js.Value{}, err
		}
		addressType, err := toAttempt[0].GetProp(m.k.family)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := m.unrefTimer.Invoke(self); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.scoped(self, cn.internalConnect, self, ip, port, addressType, localAddress, localPort)
	}
	attempted, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	if err := self.SetProp(cn.k.attempted, attempted); err != nil {
		return js.Value{}, err
	}
	list, err := r.NewArray(toAttempt...)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.debug(m.str("connect/multiple: will try the following addresses"), list); err != nil {
		return js.Value{}, err
	}
	errs, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	context, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, p := range []struct {
		k js.PropKey
		v js.Value
	}{
		{cn.k.socket, self}, {cn.k.addresses, list}, {cn.k.current, r.Number(0)}, {m.k.port, port},
		{cn.k.localPort, localPort}, {cn.k.timeout, timeout},
	} {
		if err := context.SetProp(p.k, p.v); err != nil {
			return js.Value{}, err
		}
	}
	if err := context.SetKeyValue(m.kTimeout, m.null); err != nil {
		return js.Value{}, err
	}
	if err := context.SetProp(cn.k.errors, errs); err != nil {
		return js.Value{}, err
	}
	if _, err := m.unrefTimer.Invoke(self); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.scoped(self, cn.internalConnectMultiple, context)
}

// blocked is self.blockList?.check(address, `ipv${addressType}`).
func (m *socketMod) blocked(self, address, addressType js.Value) (bool, error) {
	bl, err := self.GetProp(m.k.blockList)
	if err != nil || bl.IsNullish() {
		return false, err
	}
	family, err := goutil.Add(m.r, m.str("ipv"), addressType)
	if err != nil {
		return false, err
	}
	hit, err := invoke(bl, m.cn.k.check, address, family)
	return hit.ToBoolean(), err
}

// sockDetails is self._getsockname()'s "address:port", or undefined.
func (m *socketMod) sockDetails(self js.Value) (js.Value, error) {
	name, err := m.getsockname.Invoke(self)
	if err != nil || !name.ToBoolean() {
		return js.Value{}, err
	}
	address, err := name.GetProp(m.k.address)
	if err != nil {
		return js.Value{}, err
	}
	port, err := name.GetProp(m.k.port)
	if err != nil {
		return js.Value{}, err
	}
	s, err := goutil.Add(m.r, address, m.str(":"))
	if err != nil {
		return js.Value{}, err
	}
	return goutil.Add(m.r, s, port)
}

// connectReq is a TCPConnectWrap (address, port, localAddress, localPort, addressType) whose
// oncomplete is oncomplete.
func (m *socketMod) connectReq(oncomplete, address, port, localAddress, localPort, addressType js.Value) (js.Value, error) {
	cn := &m.cn
	req, err := m.r.New(cn.tcpConnectWrap)
	if err != nil {
		return js.Value{}, err
	}
	for _, p := range []struct {
		k js.PropKey
		v js.Value
	}{
		{m.k.oncomplete, oncomplete}, {m.k.address, address}, {m.k.port, port},
		{cn.k.localAddress, localAddress}, {cn.k.localPort, localPort}, {cn.k.addressType, addressType},
	} {
		if err := req.SetProp(p.k, p.v); err != nil {
			return js.Value{}, err
		}
	}
	return req, nil
}

// bindLocal is internalConnect's bind of the handle to localAddress (the family's any address when
// empty) and localPort; the error code, checkBindError's.
func (m *socketMod) bindLocal(self, localAddress, localPort, addressType, flags js.Value) (js.Value, js.Value, error) {
	cn := &m.cn
	h, err := m.handle(self)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	var code js.Value
	if isNumber(addressType, 4) {
		if !localAddress.ToBoolean() {
			localAddress = m.str("0.0.0.0")
		}
		code, err = invoke(h, cn.k.bind, localAddress, localPort)
	} else {
		if !localAddress.ToBoolean() {
			localAddress = m.str("::")
		}
		code, err = invoke(h, cn.k.bind6, localAddress, localPort, flags)
	}
	return localAddress, code, err
}

// internalConnectGo is node's internalConnect: bind when asked, then connect the handle to
// address:port (a TCP connect) or to the path address (a pipe).
func (m *socketMod) internalConnectGo(self, address, port, addressType, localAddress, localPort, flags js.Value) error {
	r, cn := m.r, &m.cn
	on, err := self.GetProp(m.k.connecting)
	if err != nil {
		return err
	}
	if _, err := cn.assert.Call(js.Value{}, on); err != nil {
		return err
	}
	if localAddress.ToBoolean() || localPort.ToBoolean() {
		var code js.Value
		if localAddress, code, err = m.bindLocal(self, localAddress, localPort, addressType, flags); err != nil {
			return err
		}
		if err := m.debug(m.str("connect: binding to localAddress: %s and localPort: %d (addressType: %d)"),
			localAddress, localPort, addressType); err != nil {
			return err
		}
		h, err := m.handle(self)
		if err != nil {
			return err
		}
		if code, err = m.bindError(code, localPort, h); err != nil {
			return err
		}
		if code.ToBoolean() {
			ex, err := r.New(cn.exceptionWithHostPort, code, m.str("bind"), localAddress, localPort)
			if err != nil {
				return err
			}
			_, err = invoke(self, m.k.destroy, ex)
			return err
		}
	}
	if err := m.debug(m.str("connect: attempting to connect to %s:%d (addressType: %d)"), address, port, addressType); err != nil {
		return err
	}
	if _, err := invoke(self, m.k.emit, m.str("connectionAttempt"), address, port, addressType); err != nil {
		return err
	}
	tcp := isNumber(addressType, 6) || isNumber(addressType, 4)
	var code js.Value
	if tcp {
		if hit, err := m.blocked(self, address, addressType); err != nil {
			return err
		} else if hit {
			e, err := r.New(cn.errIPBlocked, address)
			if err != nil {
				return err
			}
			_, err = invoke(self, m.k.destroy, e)
			return err
		}
		req, err := m.connectReq(cn.afterConnect.V, address, port, localAddress, localPort, addressType)
		if err != nil {
			return err
		}
		h, err := m.handle(self)
		if err != nil {
			return err
		}
		if isNumber(addressType, 4) {
			code, err = invoke(h, cn.k.connect, req, address, port)
		} else {
			code, err = invoke(h, cn.k.connect6, req, address, port)
		}
		if err != nil {
			return err
		}
	} else {
		req, err := r.New(cn.pipeConnectWrap)
		if err != nil {
			return err
		}
		if err := req.SetProp(m.k.address, address); err != nil {
			return err
		}
		if err := req.SetProp(m.k.oncomplete, cn.afterConnect.V); err != nil {
			return err
		}
		h, err := m.handle(self)
		if err != nil {
			return err
		}
		if code, err = invoke(h, cn.k.connect, req, address); err != nil {
			return err
		}
	}
	if code.ToBoolean() {
		details, err := m.sockDetails(self)
		if err != nil {
			return err
		}
		ex, err := r.New(cn.exceptionWithHostPort, code, m.str("connect"), address, port, details)
		if err != nil {
			return err
		}
		_, err = invoke(self, m.k.destroy, ex)
		return err
	}
	if !tcp {
		return nil
	}
	return m.startPerf(self, address, port)
}

// startPerf is startPerf(self, kPerfHooksNetConnectContext, { type: 'net', name: 'connect', detail:
// { host, port } }) when something observes 'net'.
func (m *socketMod) startPerf(self, host, port js.Value) error {
	r, cn := m.r, &m.cn
	if has, err := cn.hasObserver.Call(js.Value{}, m.str("net")); err != nil || !has.ToBoolean() {
		return err
	}
	detail, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := detail.SetProp(cn.k.hostOpt, host); err != nil {
		return err
	}
	if err := detail.SetProp(m.k.port, port); err != nil {
		return err
	}
	ctx, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, p := range []struct {
		k js.PropKey
		v js.Value
	}{{cn.k.typ, m.str("net")}, {cn.k.name, m.str("connect")}, {cn.k.detail, detail}} {
		if err := ctx.SetProp(p.k, p.v); err != nil {
			return err
		}
	}
	_, err = cn.startPerf.Call(js.Value{}, self, cn.kPerfCtx, ctx)
	return err
}

// pushError is context.errors.push(e).
func (m *socketMod) pushError(context, e js.Value) error {
	errs, err := context.GetProp(m.cn.k.errors)
	if err != nil {
		return err
	}
	_, err = invoke(errs, m.cn.k.push, e)
	return err
}

// internalConnectMultipleGo is node's internalConnectMultiple: the next address's connect, with a
// timer that moves on to the one after it; destroy with the errors when none is left.
func (m *socketMod) internalConnectMultipleGo(context js.Value, canceled bool) error {
	r, cn := m.r, &m.cn
	t, err := context.GetKey(m.kTimeout)
	if err != nil {
		return err
	}
	if _, err := m.clearTimeout.Call(js.Value{}, t); err != nil {
		return err
	}
	self, err := context.GetProp(cn.k.socket)
	if err != nil {
		return err
	}
	if aborted, err := self.GetProp(m.k.uAborted); err != nil || aborted.ToBoolean() {
		return err
	}
	addresses, err := context.GetProp(cn.k.addresses)
	if err != nil {
		return err
	}
	cur, err := context.GetProp(cn.k.current)
	if err != nil {
		return err
	}
	n, err := addresses.Length()
	if err != nil {
		return err
	}
	if canceled || isNumber(cur, float64(n)) {
		errs, err := context.GetProp(cn.k.errors)
		if err != nil {
			return err
		}
		count, err := errs.Length()
		if err != nil {
			return err
		}
		var e js.Value
		if count == 0 {
			e, err = r.New(cn.errConnTimeout)
		} else {
			e, err = r.New(cn.aggregateError, errs)
		}
		if err != nil {
			return err
		}
		_, err = invoke(self, m.k.destroy, e)
		return err
	}
	on, err := self.GetProp(m.k.connecting)
	if err != nil {
		return err
	}
	if _, err := cn.assert.Call(js.Value{}, on); err != nil {
		return err
	}
	current, err := cur.ToNumber()
	if err != nil {
		return err
	}
	if err := context.SetProp(cn.k.current, r.Number(current+1)); err != nil {
		return err
	}
	if current > 0 {
		h, err := r.New(m.tcpCtor, m.tcpSocket)
		if err != nil {
			return err
		}
		reinit, err := self.GetKey(cn.kReinitializeHandle)
		if err != nil {
			return err
		}
		if _, err := reinit.Call(self, h); err != nil {
			return err
		}
	}
	localPort, err := context.GetProp(cn.k.localPort)
	if err != nil {
		return err
	}
	port, err := context.GetProp(m.k.port)
	if err != nil {
		return err
	}
	flags, err := context.GetProp(cn.k.flags)
	if err != nil {
		return err
	}
	entry, err := addresses.GetIndex(int64(current))
	if err != nil {
		return err
	}
	address, err := entry.GetProp(m.k.address)
	if err != nil {
		return err
	}
	addressType, err := entry.GetProp(m.k.family)
	if err != nil {
		return err
	}
	var localAddress js.Value
	if localPort.ToBoolean() {
		var code js.Value
		if localAddress, code, err = m.bindLocal(self, js.Value{}, localPort, addressType, flags); err != nil {
			return err
		}
		if err := m.debug(m.str("connect/multiple: binding to localAddress: %s and localPort: %d (addressType: %d)"),
			localAddress, localPort, addressType); err != nil {
			return err
		}
		h, err := m.handle(self)
		if err != nil {
			return err
		}
		if code, err = m.bindError(code, localPort, h); err != nil {
			return err
		}
		if code.ToBoolean() {
			ex, err := r.New(cn.exceptionWithHostPort, code, m.str("bind"), localAddress, localPort)
			if err != nil {
				return err
			}
			if err := m.pushError(context, ex); err != nil {
				return err
			}
			return m.internalConnectMultipleGo(context, false)
		}
	}
	if hit, err := m.blocked(self, address, addressType); err != nil {
		return err
	} else if hit {
		ex, err := r.New(cn.errIPBlocked, address)
		if err != nil {
			return err
		}
		if err := m.pushError(context, ex); err != nil {
			return err
		}
		if _, err := invoke(self, m.k.emit, m.str("connectionAttemptFailed"), address, port, addressType, ex); err != nil {
			return err
		}
		return m.internalConnectMultipleGo(context, false)
	}
	if err := m.debug(m.str("connect/multiple: attempting to connect to %s:%d (addressType: %d)"), address, port, addressType); err != nil {
		return err
	}
	if _, err := invoke(self, m.k.emit, m.str("connectionAttempt"), address, port, addressType); err != nil {
		return err
	}
	data, err := r.NewArray(context, r.Number(current))
	if err != nil {
		return err
	}
	oncomplete, err := cn.afterConnectMultiple.New(data)
	if err != nil {
		return err
	}
	req, err := m.connectReq(oncomplete, address, port, localAddress, localPort, addressType)
	if err != nil {
		return err
	}
	attempted, err := self.GetProp(cn.k.attempted)
	if err != nil {
		return err
	}
	at, err := goutil.Add(r, address, m.str(":"))
	if err != nil {
		return err
	}
	if at, err = goutil.Add(r, at, port); err != nil {
		return err
	}
	if _, err := invoke(attempted, cn.k.push, at); err != nil {
		return err
	}
	h, err := m.handle(self)
	if err != nil {
		return err
	}
	var code js.Value
	if isNumber(addressType, 4) {
		code, err = invoke(h, cn.k.connect, req, address, port)
	} else {
		code, err = invoke(h, cn.k.connect6, req, address, port)
	}
	if err != nil {
		return err
	}
	if code.ToBoolean() {
		details, err := m.sockDetails(self)
		if err != nil {
			return err
		}
		ex, err := r.New(cn.exceptionWithHostPort, code, m.str("connect"), address, port, details)
		if err != nil {
			return err
		}
		if err := m.pushError(context, ex); err != nil {
			return err
		}
		if _, err := invoke(self, m.k.emit, m.str("connectionAttemptFailed"), address, port, addressType, ex); err != nil {
			return err
		}
		return m.internalConnectMultipleGo(context, false)
	}
	if current >= float64(n-1) {
		return nil
	}
	timeout, err := context.GetProp(cn.k.timeout)
	if err != nil {
		return err
	}
	if err := m.debug(m.str("connect/multiple: setting the attempt timeout to %d ms"), timeout); err != nil {
		return err
	}
	if h, err = m.handle(self); err != nil {
		return err
	}
	timer, err := cn.setTimeout.Call(js.Value{}, cn.multipleTimeout, timeout, context, req, h)
	if err != nil {
		return err
	}
	return context.SetKeyValue(m.kTimeout, timer)
}

// connectionError is node's createConnectionError(req, status).
func (m *socketMod) connectionError(req, status js.Value) (js.Value, error) {
	r, cn := m.r, &m.cn
	localAddress, err := req.GetProp(cn.k.localAddress)
	if err != nil {
		return js.Value{}, err
	}
	var details js.Value
	if localAddress.ToBoolean() {
		localPort, err := req.GetProp(cn.k.localPort)
		if err != nil {
			return js.Value{}, err
		}
		if localPort.ToBoolean() {
			if details, err = goutil.Add(r, localAddress, m.str(":")); err != nil {
				return js.Value{}, err
			}
			if details, err = goutil.Add(r, details, localPort); err != nil {
				return js.Value{}, err
			}
		}
	}
	address, err := req.GetProp(m.k.address)
	if err != nil {
		return js.Value{}, err
	}
	port, err := req.GetProp(m.k.port)
	if err != nil {
		return js.Value{}, err
	}
	ex, err := r.New(cn.exceptionWithHostPort, status, m.str("connect"), address, port, details)
	if err != nil || !details.ToBoolean() {
		return ex, err
	}
	for _, k := range []js.PropKey{cn.k.localAddress, cn.k.localPort} {
		v, err := req.GetProp(k)
		if err != nil {
			return js.Value{}, err
		}
		if err := ex.SetProp(k, v); err != nil {
			return js.Value{}, err
		}
	}
	return ex, nil
}

// attemptFailed is self.emit('connectionAttemptFailed', req.address, req.port, req.addressType, ex).
func (m *socketMod) attemptFailed(self, req, ex js.Value) error {
	args := []js.Value{m.str("connectionAttemptFailed")}
	for _, k := range []js.PropKey{m.k.address, m.k.port, m.cn.k.addressType} {
		v, err := req.GetProp(k)
		if err != nil {
			return err
		}
		args = append(args, v)
	}
	_, err := invoke(self, m.k.emit, append(args, ex)...)
	return err
}

// afterConnectMultipleJS is the bound afterConnectMultiple(context, current, status, handle, req,
// readable, writable): an attempt's completion.
func (m *socketMod) afterConnectMultipleJS(c js.FunctionCall) (js.Value, error) {
	cn := &m.cn
	d, err := items(c.Data, 2)
	if err != nil {
		return js.Value{}, err
	}
	context, current := d[0], d[1]
	status, handle, req, readable, writable := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4)
	address, err := req.GetProp(m.k.address)
	if err != nil {
		return js.Value{}, err
	}
	port, err := req.GetProp(m.k.port)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.debug(m.str("connect/multiple: connection attempt to %s:%s completed with status %s"), address, port, status); err != nil {
		return js.Value{}, err
	}
	t, err := context.GetKey(m.kTimeout)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.clearTimeout.Call(js.Value{}, t); err != nil {
		return js.Value{}, err
	}
	ok := isNumber(status, 0)
	if ok {
		now, err := context.GetProp(cn.k.current)
		if err != nil {
			return js.Value{}, err
		}
		cur, err := current.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		if n, err := now.ToNumber(); err != nil {
			return js.Value{}, err
		} else if cur != n-1 {
			if err := m.debug(m.str("connect/multiple: ignoring successful but timedout connection to %s:%s"),
				address, port); err != nil {
				return js.Value{}, err
			}
			_, err := invoke(handle, m.k.close)
			return js.Value{}, err
		}
	}
	self, err := context.GetProp(cn.k.socket)
	if err != nil {
		return js.Value{}, err
	}
	if !ok {
		ex, err := m.connectionError(req, status)
		if err != nil {
			return js.Value{}, err
		}
		if err := m.pushError(context, ex); err != nil {
			return js.Value{}, err
		}
		if err := m.attemptFailed(self, req, ex); err != nil {
			return js.Value{}, err
		}
		sock, err := context.GetProp(cn.k.socket)
		if err != nil {
			return js.Value{}, err
		}
		if on, err := sock.GetProp(m.k.connecting); err != nil || !on.ToBoolean() {
			return js.Value{}, err
		}
		return js.Value{}, m.internalConnectMultipleGo(context, isNumber(status, cn.uvECANCELED))
	}
	if err := m.startPerf(self, address, port); err != nil {
		return js.Value{}, err
	}
	h, err := m.handle(self)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.afterConnect(status, h, req, readable, writable)
}

// multipleTimeoutJS is node's internalConnectMultipleTimeout(context, req, handle): an attempt that
// took too long is abandoned for the next address.
func (m *socketMod) multipleTimeoutJS(c js.FunctionCall) (js.Value, error) {
	r, cn := m.r, &m.cn
	context, req, handle := c.Argument(0), c.Argument(1), c.Argument(2)
	address, err := req.GetProp(m.k.address)
	if err != nil {
		return js.Value{}, err
	}
	port, err := req.GetProp(m.k.port)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.debug(m.str("connect/multiple: connection to %s:%s timed out"), address, port); err != nil {
		return js.Value{}, err
	}
	self, err := context.GetProp(cn.k.socket)
	if err != nil {
		return js.Value{}, err
	}
	addressType, err := req.GetProp(cn.k.addressType)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := invoke(self, m.k.emit, m.str("connectionAttemptTimeout"), address, port, addressType); err != nil {
		return js.Value{}, err
	}
	if err := req.SetProp(m.k.oncomplete, js.Value{}); err != nil {
		return js.Value{}, err
	}
	ex, err := m.connectionError(req, r.Number(cn.uvETIMEDOUT))
	if err != nil {
		return js.Value{}, err
	}
	if err := m.pushError(context, ex); err != nil {
		return js.Value{}, err
	}
	if _, err := invoke(handle, m.k.close); err != nil {
		return js.Value{}, err
	}
	if self, err = context.GetProp(cn.k.socket); err != nil {
		return js.Value{}, err
	}
	if on, err := self.GetProp(m.k.connecting); err != nil || !on.ToBoolean() {
		return js.Value{}, err
	}
	return js.Value{}, m.internalConnectMultipleGo(context, false)
}

func (m *socketMod) afterConnectJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.afterConnect(c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4))
}

// afterConnect is node's afterConnect(status, handle, req, readable, writable): 'connect' and
// 'ready' and the first read, or the connect's error.
func (m *socketMod) afterConnect(status, handle, req, readable, writable js.Value) error {
	r, cn := m.r, &m.cn
	self, err := handle.GetKey(m.owner)
	if err != nil {
		return err
	}
	if d, err := self.GetProp(m.k.destroyed); err != nil || d.ToBoolean() {
		return err
	}
	if err := m.debug(m.str("afterConnect")); err != nil {
		return err
	}
	on, err := self.GetProp(m.k.connecting)
	if err != nil {
		return err
	}
	if _, err := cn.assert.Call(js.Value{}, on); err != nil {
		return err
	}
	if err := self.SetProp(m.k.connecting, m.fls); err != nil {
		return err
	}
	if err := self.SetProp(m.k.sockname, m.null); err != nil {
		return err
	}
	if !isNumber(status, 0) {
		ex, err := m.connectionError(req, status)
		if err != nil {
			return err
		}
		if err := m.attemptFailed(self, req, ex); err != nil {
			return err
		}
		_, err = invoke(self, m.k.destroy, ex)
		return err
	}
	if rd, err := self.GetProp(m.k.readable); err != nil {
		return err
	} else if rd.ToBoolean() && !readable.ToBoolean() {
		if _, err := invoke(self, cn.k.push, m.null); err != nil {
			return err
		}
		if _, err := m.read.Invoke(self); err != nil {
			return err
		}
	}
	if wr, err := self.GetProp(m.k.writable); err != nil {
		return err
	} else if wr.ToBoolean() && !writable.ToBoolean() {
		if _, err := invoke(self, m.k.end); err != nil {
			return err
		}
	}
	if _, err := m.unrefTimer.Invoke(self); err != nil {
		return err
	}
	for _, o := range []struct {
		flag js.Value
		k    js.PropKey
	}{{m.kSetNoDelay, m.k.setNoDelay}, {m.kSetKeepAlive, m.k.setKeepAlive}} {
		on, err := self.GetKey(o.flag)
		if err != nil {
			return err
		}
		if !on.ToBoolean() {
			continue
		}
		h, err := m.handle(self)
		if err != nil {
			return err
		}
		f, err := h.GetProp(o.k)
		if err != nil {
			return err
		}
		if !f.ToBoolean() {
			continue
		}
		if h, err = m.handle(self); err != nil {
			return err
		}
		args := []js.Value{r.Bool(true)}
		if o.k == m.k.setKeepAlive {
			delay, err := self.GetKey(m.kSetKeepAliveInitialDelay)
			if err != nil {
				return err
			}
			args = append(args, delay)
		}
		if _, err := invoke(h, o.k, args...); err != nil {
			return err
		}
	}
	for _, name := range []string{"connect", "ready"} {
		if _, err := invoke(self, m.k.emit, m.str(name)); err != nil {
			return err
		}
	}
	if readable.ToBoolean() {
		paused, err := invoke(self, cn.k.isPaused)
		if err != nil {
			return err
		}
		if !paused.ToBoolean() {
			if _, err := m.read.Invoke(self, r.Number(0)); err != nil {
				return err
			}
		}
	}
	ctx, err := self.GetKey(cn.kPerfCtx)
	if err != nil || !ctx.ToBoolean() {
		return err
	}
	if has, err := cn.hasObserver.Call(js.Value{}, m.str("net")); err != nil || !has.ToBoolean() {
		return err
	}
	_, err = cn.stopPerf.Call(js.Value{}, self, cn.kPerfCtx)
	return err
}

// refJS and unrefJS are Socket.prototype.ref and unref: the handle's, or once connected.
func (m *socketMod) refJS(c js.FunctionCall) (js.Value, error) { return m.setRef(c.This, m.cn.k.ref) }

func (m *socketMod) unrefJS(c js.FunctionCall) (js.Value, error) {
	return m.setRef(c.This, m.cn.k.unref)
}

func (m *socketMod) setRef(this js.Value, k js.PropKey) (js.Value, error) {
	h, err := m.handle(this)
	if err != nil {
		return js.Value{}, err
	}
	if !h.ToBoolean() {
		f, err := this.GetProp(k)
		if err != nil {
			return js.Value{}, err
		}
		_, err = invoke(this, m.k.once, m.str("connect"), f)
		return this, err
	}
	f, err := h.GetProp(k)
	if err != nil {
		return js.Value{}, err
	}
	if f.IsFunction() {
		if h, err = m.handle(this); err != nil {
			return js.Value{}, err
		}
		if _, err := invoke(h, k); err != nil {
			return js.Value{}, err
		}
	}
	return this, nil
}

// reinitializeHandleJS is Socket.prototype[kReinitializeHandle](handle): the socket takes handle in
// place of its own, closed.
func (m *socketMod) reinitializeHandleJS(c js.FunctionCall) (js.Value, error) {
	this, handle := c.This, c.Argument(0)
	old, err := m.handle(this)
	if err != nil {
		return js.Value{}, err
	}
	if !old.IsNullish() {
		if _, err := invoke(old, m.k.close); err != nil {
			return js.Value{}, err
		}
	}
	if err := m.setHandle(this, handle); err != nil {
		return js.Value{}, err
	}
	h, err := m.handle(this)
	if err != nil {
		return js.Value{}, err
	}
	if err := h.SetKeyValue(m.owner, this); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.initHandle(this)
}

// connectFn is the Socket's oncomplete for a connect when fn is it: afterConnect's Go body.
func connectFn(r *js.Runtime, fn js.Value) js.Func {
	m, _ := r.Data(socketKey{}).(*socketMod)
	if m == nil || m.cn.afterConnect.Fn == nil || !fn.StrictEquals(m.cn.afterConnect.V) {
		return nil
	}
	return m.cn.afterConnect.Fn
}
