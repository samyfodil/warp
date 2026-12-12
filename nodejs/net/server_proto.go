package net

import (
	stderrors "errors"
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// listenJS is node's Server.prototype.listen(...args).
func (m *serverMod) listenJS(c js.FunctionCall) (js.Value, error) {
	r, s, this, args := m.r, m.s, c.This, c.Arguments
	options, cb, err := m.normalize(args)
	if err != nil {
		return js.Value{}, err
	}
	if h, err := this.GetProp(m.k.uHandle); err != nil {
		return js.Value{}, err
	} else if h.ToBoolean() {
		return js.Value{}, s.throw(m.errAlreadyListen)
	}
	if err := m.publishListen(m.k.asyncStart, m.k.server, this, m.k.options, options); err != nil {
		return js.Value{}, err
	}
	if !cb.IsNull() {
		if _, err := invoke(this, s.k.once, s.str("listening"), cb); err != nil {
			return js.Value{}, err
		}
	}
	a1, a2 := s.fls, s.fls
	if len(args) > 1 {
		a1 = args[1]
	}
	if len(args) > 2 {
		a2 = args[2]
	}
	backlogFromArgs, err := m.toNumber(a1)
	if err != nil {
		return js.Value{}, err
	}
	if !backlogFromArgs.ToBoolean() {
		if backlogFromArgs, err = m.toNumber(a2); err != nil {
			return js.Value{}, err
		}
	}
	for _, k := range []js.PropKey{m.k.uHandle, s.k.handle} {
		v, err := options.GetProp(k)
		if err != nil {
			return js.Value{}, err
		}
		if v.ToBoolean() {
			options = v
			break
		}
	}
	flags := 0.0
	for _, f := range []struct {
		k    js.PropKey
		flag float64
	}{{m.k.ipv6Only, m.tcpIPv6Only}, {m.k.reusePort, m.tcpReusePort}} {
		v, err := options.GetProp(f.k)
		if err != nil {
			return js.Value{}, err
		}
		if v.StrictEquals(r.Bool(true)) {
			flags = float64(int32(flags) | int32(f.flag))
		}
	}
	flagsV := r.Number(flags)
	id, err := this.GetProp(m.k.listeningID)
	if err != nil {
		return js.Value{}, err
	}
	n, err := id.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	if err := this.SetProp(m.k.listeningID, r.Number(n+1)); err != nil {
		return js.Value{}, err
	}
	if ok, err := instanceOf(options, s.tcpProto); err != nil {
		return js.Value{}, err
	} else if ok {
		if err := this.SetProp(m.k.uHandle, options); err != nil {
			return js.Value{}, err
		}
		aid, err := invoke(options, s.k.getAsyncID)
		if err != nil {
			return js.Value{}, err
		}
		if err := this.SetKeyValue(s.asyncID, aid); err != nil {
			return js.Value{}, err
		}
		return this, m.listenInCluster(this, s.null, r.Number(-1), r.Number(-1), backlogFromArgs, js.Value{}, r.Bool(true), js.Value{}, js.Value{})
	}
	if err := m.addAbortSignalOption(this, options); err != nil {
		return js.Value{}, err
	}
	fd, err := options.GetProp(s.k.fd)
	if err != nil {
		return js.Value{}, err
	}
	if f, _ := fd.ToNumber(); fd.IsNumber() && f >= 0 {
		return this, m.listenInCluster(this, s.null, s.null, s.null, backlogFromArgs, fd, js.Value{}, js.Value{}, js.Value{})
	}
	port, err := options.GetProp(s.k.port)
	if err != nil {
		return js.Value{}, err
	}
	zero := len(args) == 0 || args[0].IsFunction()
	if !zero && port.IsUndefined() {
		if zero, err = options.Has("port"); err != nil {
			return js.Value{}, err
		}
	}
	if !zero && port.IsNull() {
		zero = true
	}
	if zero {
		if err := options.SetProp(s.k.port, r.Number(0)); err != nil {
			return js.Value{}, err
		}
	}
	if port, err = options.GetProp(s.k.port); err != nil {
		return js.Value{}, err
	}
	if port.IsNumber() || port.IsString() {
		if _, err := m.validatePort.Call(js.Value{}, port, s.str("options.port")); err != nil {
			return js.Value{}, err
		}
		backlog, err := m.backlog(options, backlogFromArgs)
		if err != nil {
			return js.Value{}, err
		}
		if reuse, err := options.GetProp(m.k.reusePort); err != nil {
			return js.Value{}, err
		} else if reuse.StrictEquals(r.Bool(true)) {
			if err := options.SetProp(m.k.exclusive, r.Bool(true)); err != nil {
				return js.Value{}, err
			}
		}
		host, err := options.GetProp(m.k.host)
		if err != nil {
			return js.Value{}, err
		}
		portInt, err := m.int32Prop(options, s.k.port)
		if err != nil {
			return js.Value{}, err
		}
		exclusive, err := options.GetProp(m.k.exclusive)
		if err != nil {
			return js.Value{}, err
		}
		if host.ToBoolean() {
			if host, err = options.GetProp(m.k.host); err != nil {
				return js.Value{}, err
			}
			return this, m.lookupAndListen(this, portInt, host, backlog, exclusive, flagsV)
		}
		return this, m.listenInCluster(this, s.null, portInt, r.Number(4), backlog, js.Value{}, exclusive, flagsV, js.Value{})
	}
	path, err := options.GetProp(m.k.path)
	if err != nil {
		return js.Value{}, err
	}
	pipe := false
	if path.ToBoolean() {
		if pipe, err = m.isPipeName(path); err != nil {
			return js.Value{}, err
		}
	}
	if pipe {
		return this, m.listenPipe(this, options, path, backlogFromArgs)
	}
	hasPort, err := options.Has("port")
	if err != nil {
		return js.Value{}, err
	}
	hasPath, err := options.Has("path")
	if err != nil {
		return js.Value{}, err
	}
	if !hasPort && !hasPath {
		return js.Value{}, s.throw(s.errInvalidArgValue, s.str("options"), options,
			s.str(`must have the property "port" or "path"`))
	}
	return js.Value{}, s.throw(s.errInvalidArgValue, s.str("options"), options)
}

// backlog is options.backlog || backlogFromArgs.
func (m *serverMod) backlog(options, fromArgs js.Value) (js.Value, error) {
	b, err := options.GetProp(m.k.backlog)
	if err != nil || b.ToBoolean() {
		return b, err
	}
	return fromArgs, nil
}

// int32Prop is o[k] | 0.
func (m *serverMod) int32Prop(o js.Value, k js.PropKey) (js.Value, error) {
	v, err := o.GetProp(k)
	if err != nil {
		return js.Value{}, err
	}
	f, err := v.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	return m.r.Number(float64(toInt32(f))), nil
}

// listenPipe is listen's (path[, backlog][, cb]) and ({ path }[, cb]): a UNIX domain socket or a
// Windows pipe, readable and writable by all when asked.
func (m *serverMod) listenPipe(this, options, path, backlogFromArgs js.Value) error {
	r, s := m.r, m.s
	readableAll, err := options.GetProp(m.k.readableAll)
	if err != nil {
		return err
	}
	writableAll, err := options.GetProp(m.k.writableAll)
	if err != nil {
		return err
	}
	if p := path.String(); strings.HasPrefix(p, "\x00") && (readableAll.ToBoolean() || writableAll.ToBoolean()) {
		return s.throw(s.errInvalidArgValue, s.str("options"), options,
			s.str("can not set readableAll or writableAllt to true when path is abstract unix socket"))
	}
	pipeName, err := options.GetProp(m.k.path)
	if err != nil {
		return err
	}
	if err := this.SetProp(m.k.pipeName, pipeName); err != nil {
		return err
	}
	backlog, err := m.backlog(options, backlogFromArgs)
	if err != nil {
		return err
	}
	exclusive, err := options.GetProp(m.k.exclusive)
	if err != nil {
		return err
	}
	ext, err := r.NewObject()
	if err != nil {
		return err
	}
	if readableAll, err = options.GetProp(m.k.readableAll); err != nil {
		return err
	}
	if writableAll, err = options.GetProp(m.k.writableAll); err != nil {
		return err
	}
	if err := ext.SetProp(m.k.readableAll, readableAll); err != nil {
		return err
	}
	if err := ext.SetProp(m.k.writableAll, writableAll); err != nil {
		return err
	}
	if err := m.listenInCluster(this, pipeName, r.Number(-1), r.Number(-1), backlog, js.Value{}, exclusive, js.Value{}, ext); err != nil {
		return err
	}
	h, err := this.GetProp(m.k.uHandle)
	if err != nil || !h.ToBoolean() {
		return err
	}
	mode := int32(0)
	for _, f := range []struct {
		k    js.PropKey
		mode float64
	}{{m.k.readableAll, m.pipeReadable}, {m.k.writableAll, m.pipeWritable}} {
		v, err := options.GetProp(f.k)
		if err != nil {
			return err
		}
		if v.StrictEquals(r.Bool(true)) {
			mode |= int32(f.mode)
		}
	}
	if mode == 0 {
		return nil
	}
	code, err := invoke(h, m.k.fchmod, r.Number(float64(mode)))
	if err != nil || !code.ToBoolean() {
		return err
	}
	if h, err = this.GetProp(m.k.uHandle); err != nil {
		return err
	}
	if _, err := invoke(h, s.k.close); err != nil {
		return err
	}
	if err := this.SetProp(m.k.uHandle, s.null); err != nil {
		return err
	}
	e, err := r.New(s.errnoException, code, s.str("uv_pipe_chmod"))
	if err != nil {
		return err
	}
	return r.Throw(e)
}

// listenInCluster is node's listenInCluster: the primary (or an exclusive listen) makes the handle,
// a worker asks the primary for its.
func (m *serverMod) listenInCluster(server, address, port, addressType, backlog, fd, exclusive, flags, options js.Value) error {
	r, s := m.r, m.s
	if !m.cluster.IsObject() {
		cluster, err := builtin.Require(r, "cluster")
		if err != nil {
			return err
		}
		m.cluster = cluster.Keep()
	}
	primary, err := m.cluster.GetProp(m.k.isPrimary)
	if err != nil {
		return err
	}
	if primary.ToBoolean() || exclusive.ToBoolean() {
		_, err := invoke(server, m.k.listen2, address, port, addressType, backlog, fd, flags)
		return err
	}
	query, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, p := range []struct {
		k js.PropKey
		v js.Value
	}{
		{s.k.address, address}, {s.k.port, port}, {m.k.addressType, addressType}, {s.k.fd, fd},
		{m.k.flags, flags}, {m.k.backlog, backlog},
	} {
		if err := query.SetProp(p.k, p.v); err != nil {
			return err
		}
	}
	if options.IsObject() {
		if err := goutil.CopyDataProperties(query, options); err != nil {
			return err
		}
	}
	id, err := server.GetProp(m.k.listeningID)
	if err != nil {
		return err
	}
	data, err := r.NewArray(server, id, address, port, addressType, backlog, fd, flags)
	if err != nil {
		return err
	}
	cb, err := m.onPrimary.New(data)
	if err != nil {
		return err
	}
	_, err = invoke(m.cluster, m.k.getServer, server, query, cb)
	return err
}

// items is the first n elements of the array a.
func items(a js.Value, n int) ([]js.Value, error) {
	out := make([]js.Value, n)
	for i := range out {
		var err error
		if out[i], err = a.GetIndex(int64(i)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// onPrimaryJS is listenInCluster's listenOnPrimaryHandle(err, handle).
func (m *serverMod) onPrimaryJS(c js.FunctionCall) (js.Value, error) {
	s := m.s
	d, err := items(c.Data, 8)
	if err != nil {
		return js.Value{}, err
	}
	server, id, address, port, addressType, backlog, fd, flags := d[0], d[1], d[2], d[3], d[4], d[5], d[6], d[7]
	errv, handle := c.Argument(0), c.Argument(1)
	now, err := server.GetProp(m.k.listeningID)
	if err != nil {
		return js.Value{}, err
	}
	if !id.StrictEquals(now) {
		_, err := invoke(handle, s.k.close)
		return js.Value{}, err
	}
	if errv, err = m.bindError(errv, port, handle); err != nil {
		return js.Value{}, err
	}
	if errv.ToBoolean() {
		ex, err := m.r.New(m.exceptionWithHostPort, errv, s.str("bind"), address, port)
		if err != nil {
			return js.Value{}, err
		}
		return invoke(server, s.k.emit, s.str("error"), ex)
	}
	if h, err := server.GetProp(m.k.uHandle); err != nil {
		return js.Value{}, err
	} else if h.ToBoolean() {
		if _, err := invoke(h, s.k.close); err != nil {
			return js.Value{}, err
		}
	}
	if err := server.SetProp(m.k.uHandle, handle); err != nil {
		return js.Value{}, err
	}
	_, err = invoke(server, m.k.listen2, address, port, addressType, backlog, fd, flags)
	return js.Value{}, err
}

// lookupAndListen is node's lookupAndListen: listen on the first address of host that is not
// IPv6 link-local.
func (m *serverMod) lookupAndListen(self, port, address, backlog, exclusive, flags js.Value) error {
	r := m.r
	if !m.dns.IsObject() {
		dns, err := builtin.Require(r, "dns")
		if err != nil {
			return err
		}
		m.dns = dns.Keep()
	}
	id, err := self.GetProp(m.k.listeningID)
	if err != nil {
		return err
	}
	opts, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := opts.SetProp(m.k.all, r.Bool(true)); err != nil {
		return err
	}
	data, err := r.NewArray(self, id, port, backlog, exclusive, flags)
	if err != nil {
		return err
	}
	cb, err := m.lookupDone.New(data)
	if err != nil {
		return err
	}
	_, err = invoke(m.dns, m.k.lookup, address, opts, cb)
	return err
}

func (m *serverMod) lookupDoneJS(c js.FunctionCall) (js.Value, error) {
	s := m.s
	d, err := items(c.Data, 6)
	if err != nil {
		return js.Value{}, err
	}
	self, id, port, backlog, exclusive, flags := d[0], d[1], d[2], d[3], d[4], d[5]
	errv, addresses := c.Argument(0), c.Argument(1)
	now, err := self.GetProp(m.k.listeningID)
	if err != nil || !id.StrictEquals(now) {
		return js.Value{}, err
	}
	if errv.ToBoolean() {
		_, err := invoke(self, s.k.emit, s.str("error"), errv)
		return js.Value{}, err
	}
	valid, err := m.firstValidAddress(addresses)
	if err != nil {
		return js.Value{}, err
	}
	family, err := get(valid, s.k.family)
	if err != nil {
		return js.Value{}, err
	}
	if !family.ToBoolean() {
		family = m.r.Number(4)
	}
	if valid.IsNullish() {
		return js.Value{}, m.r.Throw(m.typeError("Cannot read properties of undefined (reading 'address')"))
	}
	address, err := valid.GetProp(s.k.address)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.listenInCluster(self, address, port, family, backlog, js.Value{}, exclusive, flags, js.Value{})
}

func (m *serverMod) typeError(msg string) js.Value {
	ctor, err := goutil.Global(m.r, "TypeError")
	if err != nil {
		return m.s.str(msg)
	}
	e, err := m.r.New(ctor, m.s.str(msg))
	if err != nil {
		return m.s.str(msg)
	}
	return e
}

// firstValidAddress is node's filterOnlyValidAddress: the first address that is not IPv6
// link-local, else the first.
func (m *serverMod) firstValidAddress(addresses js.Value) (js.Value, error) {
	n, err := addresses.Length()
	if err != nil {
		return js.Value{}, err
	}
	for i := int64(0); i < n; i++ {
		a, err := addresses.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		ip, err := get(a, m.s.k.address)
		if err != nil {
			return js.Value{}, err
		}
		ll, err := m.isIPv6LinkLocal(ip)
		if err != nil {
			return js.Value{}, err
		}
		if !ll {
			return a, nil
		}
	}
	return addresses.GetIndex(0)
}

// isIPv6LinkLocal is ip in fe80::/10.
func (m *serverMod) isIPv6LinkLocal(ip js.Value) (bool, error) {
	is, err := m.isIPv6.Call(js.Value{}, ip)
	if err != nil || !is.ToBoolean() {
		return false, err
	}
	buf, err := m.convertIpv6.Call(js.Value{}, ip)
	if err != nil {
		return false, err
	}
	b, ok := m.r.Bytes(buf)
	if !ok || len(b) < 2 {
		return false, nil
	}
	return b[0] == 0xfe && b[1]&0xc0 == 0x80, nil
}

// setupListenHandleJS is node's setupListenHandle (Server.prototype._listen2), this the server.
func (m *serverMod) setupListenHandleJS(c js.FunctionCall) (js.Value, error) {
	r, s, this := m.r, m.s, c.This
	address, port, addressType, backlog, fd, flags := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4), c.Argument(5)
	if err := s.debug(s.str("setupListenHandle"), address, port, addressType, backlog, fd); err != nil {
		return js.Value{}, err
	}
	h, err := this.GetProp(m.k.uHandle)
	if err != nil {
		return js.Value{}, err
	}
	if h.ToBoolean() {
		if err := s.debug(s.str("setupListenHandle: have a handle already")); err != nil {
			return js.Value{}, err
		}
	} else {
		if err := s.debug(s.str("setupListenHandle: create a handle")); err != nil {
			return js.Value{}, err
		}
		var rval js.Value
		if !address.ToBoolean() && !fd.IsNumber() {
			if rval, err = m.newServerHandle(s.str("::"), port, r.Number(6), fd, flags); err != nil {
				return js.Value{}, err
			}
			if rval.IsNumber() {
				rval = js.Value{}
				address, addressType = s.str("0.0.0.0"), r.Number(4)
			} else {
				address, addressType = s.str("::"), r.Number(6)
			}
		}
		if rval.IsUndefined() {
			if rval, err = m.newServerHandle(address, port, addressType, fd, flags); err != nil {
				return js.Value{}, err
			}
		}
		if rval.IsNumber() {
			e, err := r.New(m.uvExceptionHP, rval, s.str("listen"), address, port)
			if err != nil {
				return js.Value{}, err
			}
			if err := m.publishListen(m.k.error, m.k.server, this, m.k.error, e); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.nextTick(m.emitErrorNT, this, e)
		}
		if err := this.SetProp(m.k.uHandle, rval); err != nil {
			return js.Value{}, err
		}
		h = rval
	}
	aid, err := s.asyncIDOf(h)
	if err != nil {
		return js.Value{}, err
	}
	if err := this.SetKeyValue(s.asyncID, aid); err != nil {
		return js.Value{}, err
	}
	if h, err = this.GetProp(m.k.uHandle); err != nil {
		return js.Value{}, err
	}
	if err := h.SetProp(m.k.onconnection, m.onconnection.V); err != nil {
		return js.Value{}, err
	}
	if err := h.SetKeyValue(s.owner, this); err != nil {
		return js.Value{}, err
	}
	if !backlog.ToBoolean() {
		backlog = r.Number(511)
	}
	code, err := invoke(h, m.k.listen, backlog)
	if err != nil {
		return js.Value{}, err
	}
	if code.ToBoolean() {
		ex, err := r.New(m.uvExceptionHP, code, s.str("listen"), address, port)
		if err != nil {
			return js.Value{}, err
		}
		if h, err = this.GetProp(m.k.uHandle); err != nil {
			return js.Value{}, err
		}
		if _, err := invoke(h, s.k.close); err != nil {
			return js.Value{}, err
		}
		if err := this.SetProp(m.k.uHandle, s.null); err != nil {
			return js.Value{}, err
		}
		if err := m.publishListen(m.k.error, m.k.server, this, m.k.error, ex); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.scopedNextTick(this, m.emitErrorNT, this, ex)
	}
	if err := m.publishListen(m.k.asyncEnd, m.k.server, this); err != nil {
		return js.Value{}, err
	}
	key := addressType
	for _, part := range []js.Value{s.str(":"), address, s.str(":"), port} {
		if key, err = goutil.Add(r, key, part); err != nil {
			return js.Value{}, err
		}
	}
	if err := this.SetProp(m.k.connectionKey, key); err != nil {
		return js.Value{}, err
	}
	if unref, err := this.GetProp(m.k.unref); err != nil {
		return js.Value{}, err
	} else if unref.ToBoolean() {
		if _, err := invoke(this, m.k.unref); err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, m.scopedNextTick(this, m.emitListeningNT, this)
}

// publishListen is netServerListen[sub].publish({...}) when the tracing channel has subscribers.
func (m *serverMod) publishListen(sub js.PropKey, kv ...any) error {
	has, err := m.hasSubscribers(m.listenChannel)
	if err != nil || !has {
		return err
	}
	ch, err := m.listenChannel.GetProp(sub)
	if err != nil {
		return err
	}
	return m.publish(ch, kv...)
}

// newServerHandle is node's createServerHandle: a handle bound to address and port (or over fd),
// or the error code.
func (m *serverMod) newServerHandle(address, port, addressType, fd, flags js.Value) (js.Value, error) {
	r, s := m.r, m.s
	code := r.Number(0)
	var handle js.Value
	isTCP := false
	fdn, _ := fd.ToNumber()
	switch {
	case fd.IsNumber() && fdn >= 0:
		h, err := s.newHandle(fd, true)
		if err != nil {
			var ex *js.Exception
			if !stderrors.As(err, &ex) {
				return js.Value{}, err
			}
			msg, merr := get(ex.Value(), m.k.message)
			if merr != nil {
				return js.Value{}, merr
			}
			if err := s.debug(s.str("listen invalid fd=%d:"), fd, msg); err != nil {
				return js.Value{}, err
			}
			return r.Number(m.uvEINVAL), nil
		}
		handle = h
		if code, err = invoke(handle, s.k.open, fd); err != nil {
			return js.Value{}, err
		}
		if code.ToBoolean() {
			return code, nil
		}
		if _, err := m.assert.Call(js.Value{}, r.Bool(!address.ToBoolean() && !port.ToBoolean())); err != nil {
			return js.Value{}, err
		}
	case port.StrictEquals(r.Number(-1)) && addressType.StrictEquals(r.Number(-1)):
		h, err := r.New(s.pipeCtor, s.pipeServer)
		if err != nil {
			return js.Value{}, err
		}
		handle = h
		if m.isWindows {
			if err := m.pendingInstances(handle); err != nil {
				return js.Value{}, err
			}
		}
	default:
		h, err := r.New(s.tcpCtor, s.tcpServer)
		if err != nil {
			return js.Value{}, err
		}
		handle, isTCP = h, true
	}
	if address.ToBoolean() || port.ToBoolean() || isTCP {
		what := address
		if !what.ToBoolean() {
			what = s.str("any")
		}
		if err := s.debug(s.str("bind to"), what); err != nil {
			return js.Value{}, err
		}
		var err error
		switch {
		case !address.ToBoolean():
			if code, err = invoke(handle, m.k.bind6, s.str("::"), port, flags); err != nil {
				return js.Value{}, err
			}
			if code.ToBoolean() {
				if _, err := invoke(handle, s.k.close); err != nil {
					return js.Value{}, err
				}
				return m.newServerHandle(s.str("0.0.0.0"), port, js.Value{}, js.Value{}, flags)
			}
		case addressType.StrictEquals(r.Number(6)):
			code, err = invoke(handle, m.k.bind6, address, port, flags)
		default:
			code, err = invoke(handle, m.k.bind, address, port, flags)
		}
		if err != nil {
			return js.Value{}, err
		}
	}
	if code.ToBoolean() {
		if _, err := invoke(handle, s.k.close); err != nil {
			return js.Value{}, err
		}
		return code, nil
	}
	return handle, nil
}

// pendingInstances is createServerHandle's NODE_PENDING_PIPE_INSTANCES on Windows.
func (m *serverMod) pendingInstances(handle js.Value) error {
	env, err := m.s.process.GetProp(m.k.env)
	if err != nil {
		return err
	}
	v, err := env.Get("NODE_PENDING_PIPE_INSTANCES")
	if err != nil || !v.IsString() {
		return err
	}
	n, ok := parseIntPrefix(v.String())
	if !ok {
		return nil
	}
	_, err = invoke(handle, m.k.setPendingInstances, m.r.Number(n))
	return err
}

// parseIntPrefix is Number.parseInt(s) for base 10 on a non-NaN result.
func parseIntPrefix(s string) (float64, bool) {
	s = strings.TrimLeftFunc(s, isJSSpace)
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	j := i
	for j < len(s) && s[j] >= '0' && s[j] <= '9' {
		j++
	}
	if j == i {
		return math.NaN(), false
	}
	f, err := strconv.ParseFloat(s[:j], 64)
	return f, err == nil
}

// isJSSpace is ECMAScript's WhiteSpace or LineTerminator.
func isJSSpace(c rune) bool {
	return c == 0xFEFF || c != 0x85 && unicode.IsSpace(c)
}

func (m *serverMod) emitListeningNTJS(c js.FunctionCall) (js.Value, error) {
	self := c.Argument(0)
	h, err := self.GetProp(m.k.uHandle)
	if err != nil || !h.ToBoolean() {
		return js.Value{}, err
	}
	_, err = invoke(self, m.s.k.emit, m.s.str("listening"))
	return js.Value{}, err
}

// addAbortSignalOption is node's addServerAbortSignalOption: the signal's abort closes the server.
func (m *serverMod) addAbortSignalOption(self, options js.Value) error {
	s := m.s
	signal, err := get(options, s.k.signal)
	if err != nil || signal.IsUndefined() {
		return err
	}
	if signal, err = options.GetProp(s.k.signal); err != nil {
		return err
	}
	if _, err := s.validateAbortSignal.Call(js.Value{}, signal, s.str("options.signal")); err != nil {
		return err
	}
	if signal, err = options.GetProp(s.k.signal); err != nil {
		return err
	}
	onAborted, err := m.onAborted.New(self)
	if err != nil {
		return err
	}
	aborted, err := signal.GetProp(s.k.aborted)
	if err != nil {
		return err
	}
	if aborted.ToBoolean() {
		return m.nextTick(onAborted)
	}
	disposable, err := s.addAbortListener.Call(js.Value{}, signal, onAborted)
	if err != nil {
		return err
	}
	dispose, err := disposable.GetKey(s.symbolDispose)
	if err != nil {
		return err
	}
	_, err = invoke(self, s.k.once, s.str("close"), dispose)
	return err
}

func (m *serverMod) onAbortedJS(c js.FunctionCall) (js.Value, error) {
	_, err := invoke(c.Data, m.s.k.close)
	return js.Value{}, err
}

func (m *serverMod) listeningGet(c js.FunctionCall) (js.Value, error) {
	h, err := c.This.GetProp(m.k.uHandle)
	return m.r.Bool(h.ToBoolean()), err
}

func (m *serverMod) addressJS(c js.FunctionCall) (js.Value, error) {
	r, s, this := m.r, m.s, c.This
	h, err := this.GetProp(m.k.uHandle)
	if err != nil {
		return js.Value{}, err
	}
	gsn, err := get(h, s.k.getsockname)
	if err != nil {
		return js.Value{}, err
	}
	if gsn.ToBoolean() {
		out, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if h, err = this.GetProp(m.k.uHandle); err != nil {
			return js.Value{}, err
		}
		code, err := invoke(h, s.k.getsockname, out)
		if err != nil {
			return js.Value{}, err
		}
		if code.ToBoolean() {
			e, err := s.errno(code, "address")
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, r.Throw(e)
		}
		return out, nil
	}
	name, err := this.GetProp(m.k.pipeName)
	if err != nil || name.ToBoolean() {
		return name, err
	}
	return s.null, nil
}

// onconnectionJS is node's onconnection(err, clientHandle), this the server's handle: the new
// connection's Socket, unless maxConnections or the blockList drops it.
func (m *serverMod) onconnectionJS(c js.FunctionCall) (js.Value, error) {
	r, s := m.r, m.s
	self, err := c.This.GetKey(s.owner)
	if err != nil {
		return js.Value{}, err
	}
	if err := s.debug(s.str("onconnection")); err != nil {
		return js.Value{}, err
	}
	errv, client := c.Argument(0), c.Argument(1)
	if errv.ToBoolean() {
		e, err := s.errno(errv, "accept")
		if err != nil {
			return js.Value{}, err
		}
		_, err = invoke(self, s.k.emit, s.str("error"), e)
		return js.Value{}, err
	}
	if drop, err := m.overMax(self); err != nil {
		return js.Value{}, err
	} else if drop {
		return js.Value{}, m.drop(self, client)
	}
	if blocked, err := m.blocked(self, client); err != nil {
		return js.Value{}, err
	} else if blocked {
		_, err := invoke(client, s.k.close)
		return js.Value{}, err
	}
	opts, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	aho, err := self.GetProp(s.k.allowHalfOpen)
	if err != nil {
		return js.Value{}, err
	}
	poc, err := self.GetProp(m.k.pauseOnConnect)
	if err != nil {
		return js.Value{}, err
	}
	hwm, err := self.GetProp(m.k.highWaterMark)
	if err != nil {
		return js.Value{}, err
	}
	tru := r.Bool(true)
	for _, p := range []struct {
		k js.PropKey
		v js.Value
	}{
		{s.k.handle, client}, {s.k.allowHalfOpen, aho}, {s.k.pauseOnCreate, poc}, {s.k.readable, tru},
		{s.k.writable, tru}, {m.k.rHighWaterMark, hwm}, {m.k.wHighWaterMark, hwm},
	} {
		if err := opts.SetProp(p.k, p.v); err != nil {
			return js.Value{}, err
		}
	}
	socket, err := r.New(s.ctor, opts)
	if err != nil {
		return js.Value{}, err
	}
	if on, err := self.GetProp(s.k.noDelay); err != nil {
		return js.Value{}, err
	} else if on.ToBoolean() {
		if f, err := client.GetProp(s.k.setNoDelay); err != nil {
			return js.Value{}, err
		} else if f.ToBoolean() {
			if err := socket.SetKeyValue(s.kSetNoDelay, tru); err != nil {
				return js.Value{}, err
			}
			if _, err := invoke(client, s.k.setNoDelay, tru); err != nil {
				return js.Value{}, err
			}
		}
	}
	if on, err := self.GetProp(s.k.keepAlive); err != nil {
		return js.Value{}, err
	} else if on.ToBoolean() {
		if f, err := client.GetProp(s.k.setKeepAlive); err != nil {
			return js.Value{}, err
		} else if f.ToBoolean() {
			if err := socket.SetKeyValue(s.kSetKeepAlive, tru); err != nil {
				return js.Value{}, err
			}
			delay, err := self.GetProp(s.k.keepAliveInitialDelay)
			if err != nil {
				return js.Value{}, err
			}
			if err := socket.SetKeyValue(s.kSetKeepAliveInitialDelay, delay); err != nil {
				return js.Value{}, err
			}
			if delay, err = self.GetProp(s.k.keepAliveInitialDelay); err != nil {
				return js.Value{}, err
			}
			if _, err := invoke(client, s.k.setKeepAlive, tru, delay); err != nil {
				return js.Value{}, err
			}
		}
	}
	n, err := self.GetProp(m.k.uConnections)
	if err != nil {
		return js.Value{}, err
	}
	f, err := n.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	if err := self.SetProp(m.k.uConnections, r.Number(f+1)); err != nil {
		return js.Value{}, err
	}
	if err := socket.SetProp(s.k.server, self); err != nil {
		return js.Value{}, err
	}
	if err := socket.SetProp(s.k.uServer, self); err != nil {
		return js.Value{}, err
	}
	if _, err := invoke(self, s.k.emit, s.str("connection"), socket); err != nil {
		return js.Value{}, err
	}
	if has, err := m.hasSubscribers(m.socketChannel); err != nil || !has {
		return js.Value{}, err
	}
	return js.Value{}, m.publish(m.socketChannel, m.k.socket, socket)
}

// overMax is self.maxConnections != null && self._connections >= self.maxConnections.
func (m *serverMod) overMax(self js.Value) (bool, error) {
	limit, err := self.GetProp(m.k.maxConnections)
	if err != nil || limit.IsNullish() {
		return false, err
	}
	n, err := self.GetProp(m.k.uConnections)
	if err != nil {
		return false, err
	}
	if limit, err = self.GetProp(m.k.maxConnections); err != nil {
		return false, err
	}
	have, err := n.ToNumber()
	if err != nil {
		return false, err
	}
	most, err := limit.ToNumber()
	return have >= most, err
}

// drop is onconnection's maxConnections drop: 'drop' with the connection's addresses, and the
// handle closed.
func (m *serverMod) drop(self, client js.Value) error {
	s := m.s
	gsn, err := client.GetProp(s.k.getsockname)
	if err != nil {
		return err
	}
	gpn, err := client.GetProp(s.k.getpeername)
	if err != nil {
		return err
	}
	if !gsn.ToBoolean() && !gpn.ToBoolean() {
		if _, err := invoke(self, s.k.emit, s.str("drop")); err != nil {
			return err
		}
	} else {
		data, err := m.nullProto()
		if err != nil {
			return err
		}
		for _, side := range []struct {
			fn                js.Value
			call              js.PropKey
			address, port, fm js.PropKey
		}{
			{gsn, s.k.getsockname, m.k.localAddress, m.k.localPort, m.k.localFamily},
			{gpn, s.k.getpeername, m.k.remoteAddress, m.k.remotePort, m.k.remoteFamily},
		} {
			if !side.fn.ToBoolean() {
				continue
			}
			info, err := m.nullProto()
			if err != nil {
				return err
			}
			if _, err := invoke(client, side.call, info); err != nil {
				return err
			}
			for _, p := range [][2]js.PropKey{{side.address, s.k.address}, {side.port, s.k.port}, {side.fm, s.k.family}} {
				v, err := info.GetProp(p[1])
				if err != nil {
					return err
				}
				if err := data.SetProp(p[0], v); err != nil {
					return err
				}
			}
		}
		if _, err := invoke(self, s.k.emit, s.str("drop"), data); err != nil {
			return err
		}
	}
	_, err = invoke(client, s.k.close)
	return err
}

func (m *serverMod) nullProto() (js.Value, error) {
	o, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	return o, o.SetPrototype(m.s.null)
}

// blocked is onconnection's blockList check of the peer's address.
func (m *serverMod) blocked(self, client js.Value) (bool, error) {
	s := m.s
	bl, err := self.GetProp(s.k.blockList)
	if err != nil || !bl.ToBoolean() {
		return false, err
	}
	gpn, err := client.GetProp(s.k.getpeername)
	if err != nil || !gpn.IsFunction() {
		return false, err
	}
	info, err := m.nullProto()
	if err != nil {
		return false, err
	}
	if _, err := invoke(client, s.k.getpeername, info); err != nil {
		return false, err
	}
	address, err := info.GetProp(s.k.address)
	if err != nil {
		return false, err
	}
	at, err := m.isIP.Call(js.Value{}, address)
	if err != nil || !at.ToBoolean() {
		return false, err
	}
	if bl, err = self.GetProp(s.k.blockList); err != nil {
		return false, err
	}
	family, err := goutil.Add(m.r, s.str("ipv"), at)
	if err != nil {
		return false, err
	}
	hit, err := invoke(bl, m.k.check, address, family)
	return hit.ToBoolean(), err
}

// getConnectionsJS is node's Server.prototype.getConnections(cb): this process's count, plus the
// workers' when the cluster's round robin hands connections to them.
func (m *serverMod) getConnectionsJS(c js.FunctionCall) (js.Value, error) {
	r, this, cb := m.r, c.This, c.Argument(0)
	using, err := this.GetProp(m.k.usingWorkers)
	if err != nil {
		return js.Value{}, err
	}
	if !using.ToBoolean() {
		n, err := this.GetProp(m.k.uConnections)
		if err != nil {
			return js.Value{}, err
		}
		return this, m.scopedNextTick(this, cb, m.s.null, n)
	}
	workers, err := this.GetProp(m.k.workers)
	if err != nil {
		return js.Value{}, err
	}
	left, err := workers.Length()
	if err != nil {
		return js.Value{}, err
	}
	total, err := this.GetProp(m.k.uConnections)
	if err != nil {
		return js.Value{}, err
	}
	state, err := r.NewArray(this, cb, r.Number(float64(left)), total)
	if err != nil {
		return js.Value{}, err
	}
	oncount, err := m.oncount.New(state)
	if err != nil {
		return js.Value{}, err
	}
	for i := int64(0); ; i++ {
		if workers, err = this.GetProp(m.k.workers); err != nil {
			return js.Value{}, err
		}
		n, err := workers.Length()
		if err != nil {
			return js.Value{}, err
		}
		if i >= n {
			break
		}
		w, err := workers.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := invoke(w, m.k.getConnections, oncount); err != nil {
			return js.Value{}, err
		}
	}
	return this, nil
}

func (m *serverMod) oncountJS(c js.FunctionCall) (js.Value, error) {
	r, state := m.r, c.Data
	d, err := items(state, 4)
	if err != nil {
		return js.Value{}, err
	}
	self, cb, left, total := d[0], d[1], d[2], d[3]
	errv, count := c.Argument(0), c.Argument(1)
	if errv.ToBoolean() {
		if err := state.SetIndex(2, r.Number(-1)); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.scopedNextTick(self, cb, errv, js.Value{})
	}
	if total, err = goutil.Add(r, total, count); err != nil {
		return js.Value{}, err
	}
	if err := state.SetIndex(3, total); err != nil {
		return js.Value{}, err
	}
	n, err := left.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	n--
	if err := state.SetIndex(2, r.Number(n)); err != nil {
		return js.Value{}, err
	}
	if n == 0 {
		return js.Value{}, m.scopedNextTick(self, cb, m.s.null, total)
	}
	return js.Value{}, nil
}

// closeJS is node's Server.prototype.close(cb): stop listening; 'close' once the connections end.
func (m *serverMod) closeJS(c js.FunctionCall) (js.Value, error) {
	r, s, this, cb := m.r, m.s, c.This, c.Argument(0)
	id, err := this.GetProp(m.k.listeningID)
	if err != nil {
		return js.Value{}, err
	}
	n, err := id.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	if err := this.SetProp(m.k.listeningID, r.Number(n+1)); err != nil {
		return js.Value{}, err
	}
	if cb.IsFunction() {
		h, err := this.GetProp(m.k.uHandle)
		if err != nil {
			return js.Value{}, err
		}
		listener := cb
		if !h.ToBoolean() {
			if listener, err = m.closeNotRunning.New(cb); err != nil {
				return js.Value{}, err
			}
		}
		if _, err := invoke(this, s.k.once, s.str("close"), listener); err != nil {
			return js.Value{}, err
		}
	}
	h, err := this.GetProp(m.k.uHandle)
	if err != nil {
		return js.Value{}, err
	}
	if h.ToBoolean() {
		if _, err := invoke(h, s.k.close); err != nil {
			return js.Value{}, err
		}
		if err := this.SetProp(m.k.uHandle, s.null); err != nil {
			return js.Value{}, err
		}
	}
	using, err := this.GetProp(m.k.usingWorkers)
	if err != nil {
		return js.Value{}, err
	}
	if !using.ToBoolean() {
		_, err := invoke(this, s.k.emitCloseIfDrained)
		return this, err
	}
	workers, err := this.GetProp(m.k.workers)
	if err != nil {
		return js.Value{}, err
	}
	left, err := workers.Length()
	if err != nil {
		return js.Value{}, err
	}
	state, err := r.NewArray(this, r.Number(float64(left)))
	if err != nil {
		return js.Value{}, err
	}
	onWorkerClose, err := m.onWorkerClose.New(state)
	if err != nil {
		return js.Value{}, err
	}
	conns, err := this.GetProp(m.k.uConnections)
	if err != nil {
		return js.Value{}, err
	}
	cn, err := conns.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	if err := this.SetProp(m.k.uConnections, r.Number(cn+1)); err != nil {
		return js.Value{}, err
	}
	for i := int64(0); ; i++ {
		if workers, err = this.GetProp(m.k.workers); err != nil {
			return js.Value{}, err
		}
		n, err := workers.Length()
		if err != nil {
			return js.Value{}, err
		}
		if i >= n {
			break
		}
		w, err := workers.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := invoke(w, s.k.close, onWorkerClose); err != nil {
			return js.Value{}, err
		}
	}
	return this, nil
}

func (m *serverMod) onWorkerCloseJS(c js.FunctionCall) (js.Value, error) {
	r, state := m.r, c.Data
	d, err := items(state, 2)
	if err != nil {
		return js.Value{}, err
	}
	self, left := d[0], d[1]
	n, err := left.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	n--
	if err := state.SetIndex(1, r.Number(n)); err != nil {
		return js.Value{}, err
	}
	if n != 0 {
		return js.Value{}, nil
	}
	if err := self.SetProp(m.k.uConnections, r.Number(0)); err != nil {
		return js.Value{}, err
	}
	_, err = invoke(self, m.s.k.emitCloseIfDrained)
	return js.Value{}, err
}

func (m *serverMod) closeNotRunningJS(c js.FunctionCall) (js.Value, error) {
	e, err := m.r.New(m.errNotRunning)
	if err != nil {
		return js.Value{}, err
	}
	_, err = c.Data.Call(js.Value{}, e)
	return js.Value{}, err
}

// asyncDisposeJS is node's async Server.prototype[Symbol.asyncDispose]: close, as a promise.
func (m *serverMod) asyncDisposeJS(c js.FunctionCall) (js.Value, error) {
	r, this := m.r, c.This
	p, resolve, reject, err := r.NewPromise()
	if err != nil {
		return js.Value{}, err
	}
	settle := func(v js.Value, err error) (js.Value, error) {
		if err == nil {
			return p, resolve(v)
		}
		var ex *js.Exception
		if stderrors.As(err, &ex) {
			return p, reject(ex.Value())
		}
		return js.Value{}, err
	}
	h, err := this.GetProp(m.k.uHandle)
	if err != nil || !h.ToBoolean() {
		return settle(js.Value{}, err)
	}
	closeFn, err := this.GetProp(m.s.k.close)
	if err != nil {
		return settle(js.Value{}, err)
	}
	closer, err := m.promisify.Call(js.Value{}, closeFn)
	if err != nil {
		return settle(js.Value{}, err)
	}
	return settle(closer.Call(this))
}

func (m *serverMod) emitCloseIfDrainedJS(c js.FunctionCall) (js.Value, error) {
	s, this := m.s, c.This
	if err := s.debug(s.str("SERVER _emitCloseIfDrained")); err != nil {
		return js.Value{}, err
	}
	h, err := this.GetProp(m.k.uHandle)
	if err != nil {
		return js.Value{}, err
	}
	n, err := this.GetProp(m.k.uConnections)
	if err != nil {
		return js.Value{}, err
	}
	if h.ToBoolean() || n.ToBoolean() {
		return js.Value{}, s.debug(s.str("SERVER handle? %j   connections? %d"), m.r.Bool(h.ToBoolean()), n)
	}
	return js.Value{}, m.scopedNextTick(this, s.emitCloseNT, this)
}

func (m *serverMod) captureRejectionJS(c js.FunctionCall) (js.Value, error) {
	s := m.s
	errv, event, sock := c.Argument(0), c.Argument(1), c.Argument(2)
	if event.StrictEquals(s.str("connection")) {
		_, err := invoke(sock, s.k.destroy, errv)
		return js.Value{}, err
	}
	_, err := invoke(c.This, s.k.emit, s.str("error"), errv)
	return js.Value{}, err
}

func (m *serverMod) setupWorkerJS(c js.FunctionCall) (js.Value, error) {
	s, this, list := m.s, c.This, c.Argument(0)
	if err := this.SetProp(m.k.usingWorkers, m.r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	workers, err := this.GetProp(m.k.workers)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := invokeNamed(workers, "push", list); err != nil {
		return js.Value{}, err
	}
	exit, err := m.workerExit.New(this)
	if err != nil {
		return js.Value{}, err
	}
	_, err = invoke(list, s.k.once, s.str("exit"), exit)
	return js.Value{}, err
}

// workerExitJS is _setupWorker's 'exit' listener: the worker leaves server._workers.
func (m *serverMod) workerExitJS(c js.FunctionCall) (js.Value, error) {
	server, list := c.Data, c.Argument(0)
	workers, err := server.GetProp(m.k.workers)
	if err != nil {
		return js.Value{}, err
	}
	n, err := workers.Length()
	if err != nil {
		return js.Value{}, err
	}
	index := int64(-1)
	for i := int64(0); i < n; i++ {
		w, err := workers.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		if w.StrictEquals(list) {
			index = i
			break
		}
	}
	if workers, err = server.GetProp(m.k.workers); err != nil {
		return js.Value{}, err
	}
	_, err = invoke(workers, m.k.splice, m.r.Number(float64(index)), m.r.Number(1))
	return js.Value{}, err
}

func (m *serverMod) refJS(c js.FunctionCall) (js.Value, error) { return m.setRef(c.This, false) }

func (m *serverMod) unrefJS(c js.FunctionCall) (js.Value, error) { return m.setRef(c.This, true) }

func (m *serverMod) setRef(this js.Value, unref bool) (js.Value, error) {
	if err := this.SetProp(m.k.unref, m.r.Bool(unref)); err != nil {
		return js.Value{}, err
	}
	h, err := this.GetProp(m.k.uHandle)
	if err != nil || !h.ToBoolean() {
		return this, err
	}
	k := m.k.ref
	if unref {
		k = m.k.unref
	}
	_, err = invoke(h, k)
	return this, err
}
