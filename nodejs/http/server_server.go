package http

import (
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	nutil "github.com/samyfodil/warp/nodejs/util"
)

// serverClass makes Server and its prototype, whose properties come in node's order.
func (s *serverMod) serverClass() error {
	r := s.r
	ctor, err := r.NewLentConstructor("Server", s.serverJS)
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
	s.serverCtor = ctor.Keep()
	if err := proto.SetPrototype(s.netServerProto); err != nil {
		return err
	}
	if err := ctor.SetPrototype(s.netServer); err != nil {
		return err
	}
	method := func(key any, name string, length int, fn js.Func) error {
		f, err := r.NewLentMethod(name, length, fn)
		if err != nil {
			return err
		}
		return proto.DefineDataProperty(key, f, true, true, true)
	}
	if err := method("close", "", 0, s.closeJS); err != nil {
		return err
	}
	dispose, err := goutil.Global(r, "Symbol", "asyncDispose")
	if err != nil {
		return err
	}
	if err := method(dispose, "", 0, s.asyncDisposeJS); err != nil {
		return err
	}
	for _, m := range []struct {
		key, name string
		length    int
		fn        js.Func
	}{
		{"closeAllConnections", "", 0, s.closeAllJS}, {"closeIdleConnections", "", 0, s.closeIdleJS},
		{"setTimeout", "setTimeout", 2, s.setTimeoutJS},
	} {
		if err := method(m.key, m.name, m.length, m.fn); err != nil {
			return err
		}
	}
	return method(s.om.rejection, "", 2, s.rejectionJS)
}

// serverJS is Server(options, requestListener).
func (s *serverMod) serverJS(c js.FunctionCall) (js.Value, error) {
	r, this, options, listener := s.r, c.This, c.Argument(0), c.Argument(1)
	if is, err := r.InstanceOf(this, s.serverCtor); err != nil {
		return js.Value{}, err
	} else if !is {
		var server js.Value
		err := s.in(ssServerCall, this, func() (err error) {
			server, err = r.New(s.serverCtor, options, listener)
			return err
		})
		return server, err
	}
	// The frame is `new Server` for a construct, and Server for Server.call(this) on a server.
	site := func(construct ssite) ssite {
		if c.NewTarget.IsUndefined() {
			return construct + (ssCallOptions - ssServerOptions)
		}
		return construct
	}
	switch {
	case options.IsFunction():
		listener, options = options, s.kEmptyObject
	case options.IsNullish():
		options = s.kEmptyObject
	default:
		if _, err := s.validateAt(site(ssServerOptions), this, nutil.ValidateObject, options, s.str.options); err != nil {
			return js.Value{}, err
		}
	}
	if err := s.in(site(ssServerStore), this, func() error { return s.storeOptions(this, options) }); err != nil {
		return js.Value{}, err
	}
	noDelay, err := options.Get("noDelay")
	if err != nil {
		return js.Value{}, err
	}
	if noDelay.IsNullish() {
		noDelay = r.Bool(true)
	}
	args := make([]js.Value, 0, 5)
	for _, name := range []string{"keepAlive", "keepAliveInitialDelay", "highWaterMark"} {
		v, err := options.Get(name)
		if err != nil {
			return js.Value{}, err
		}
		args = append(args, v)
	}
	netOptions, err := s.object("allowHalfOpen", r.Bool(true), "noDelay", noDelay,
		"keepAlive", args[0], "keepAliveInitialDelay", args[1], "highWaterMark", args[2])
	if err != nil {
		return js.Value{}, err
	}
	err = s.in(site(ssServerNet), this, func() error {
		_, err := s.netServer.Call(this, netOptions)
		return err
	})
	if err != nil {
		return js.Value{}, err
	}
	if listener.ToBoolean() {
		if _, err := s.call(site(ssServerRequest), this, this, s.om.k.on, s.str.request, listener); err != nil {
			return js.Value{}, err
		}
	}
	if err := this.SetProp(s.k.httpAllowHalfOpen, r.Bool(false)); err != nil {
		return js.Value{}, err
	}
	if _, err := s.call(site(ssServerConnection), this, this, s.om.k.on, s.str.connection, s.connListener); err != nil {
		return js.Value{}, err
	}
	if _, err := s.call(site(ssServerListening), this, this, s.om.k.on, s.str.listening, s.setupTracking); err != nil {
		return js.Value{}, err
	}
	for _, p := range []struct {
		k js.PropKey
		v js.Value
	}{{s.k.timeout, r.Number(0)}, {s.k.maxHeadersCount, s.om.null}, {s.k.maxRequestsPerSocket, r.Number(0)}} {
		if err := this.SetProp(p.k, p.v); err != nil {
			return js.Value{}, err
		}
	}
	unique, err := options.GetProp(s.k.uniqueHeaders)
	if err != nil {
		return js.Value{}, err
	}
	parsed, err := s.callFn(site(ssServerUnique), this, s.om.parseUnique, unique)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, this.SetKeyValue(s.kUniqueHeaders, parsed)
}

// storeOptions is storeHTTPOptions.call(this, options): the options' checked values on the server.
func (s *serverMod) storeOptions(this, options js.Value) error {
	r := s.r
	opt := func(name string) (js.Value, error) { return options.Get(name) }
	incoming, err := opt("IncomingMessage")
	if err != nil {
		return err
	}
	if !incoming.ToBoolean() {
		incoming = s.im.ctor
	}
	if err := this.SetKeyValue(s.kIncomingMessage, incoming); err != nil {
		return err
	}
	response, err := opt("ServerResponse")
	if err != nil {
		return err
	}
	if !response.ToBoolean() {
		response = s.ctor
	}
	if err := this.SetKeyValue(s.kServerResponse, response); err != nil {
		return err
	}
	validate := func(site ssite, f nutil.Validator, v js.Value, name js.Value, min ...int) error {
		args := []js.Value{v, name}
		for _, m := range min {
			args = append(args, r.Number(float64(m)))
		}
		_, err := s.validateAt(site, this, f, args...)
		return err
	}
	number := func(k js.PropKey) (float64, error) {
		v, err := this.GetProp(k)
		if err != nil {
			return 0, err
		}
		return v.ToNumber()
	}
	maxHeaderSize, err := opt("maxHeaderSize")
	if err != nil {
		return err
	}
	if !maxHeaderSize.IsUndefined() {
		if err := validate(ssStoreMaxHeader, nutil.ValidateInteger, maxHeaderSize, s.str.maxHeaderSize, 0); err != nil {
			return err
		}
	}
	if err := this.SetProp(s.k.maxHeaderSize, maxHeaderSize); err != nil {
		return err
	}
	insecure, err := opt("insecureHTTPParser")
	if err != nil {
		return err
	}
	if !insecure.IsUndefined() {
		if err := validate(ssStoreInsecure, nutil.ValidateBoolean, insecure, s.str.insecureOpt); err != nil {
			return err
		}
	}
	if err := this.SetProp(s.k.insecureHTTPParser, insecure); err != nil {
		return err
	}
	requestTimeout, err := opt("requestTimeout")
	if err != nil {
		return err
	}
	if !requestTimeout.IsUndefined() {
		if err := validate(ssStoreRequest, nutil.ValidateInteger, requestTimeout, s.str.requestTimeoutName, 0); err != nil {
			return err
		}
		err = this.SetProp(s.k.requestTimeout, requestTimeout)
	} else {
		err = this.SetProp(s.k.requestTimeout, r.Number(300000))
	}
	if err != nil {
		return err
	}
	headersTimeout, err := opt("headersTimeout")
	if err != nil {
		return err
	}
	if !headersTimeout.IsUndefined() {
		if err := validate(ssStoreHeaders, nutil.ValidateInteger, headersTimeout, s.str.headersTimeoutName, 0); err != nil {
			return err
		}
		err = this.SetProp(s.k.headersTimeout, headersTimeout)
	} else {
		var rt float64
		if rt, err = number(s.k.requestTimeout); err == nil {
			err = this.SetProp(s.k.headersTimeout, r.Number(math.Min(60000, rt)))
		}
	}
	if err != nil {
		return err
	}
	rt, err := number(s.k.requestTimeout)
	if err != nil {
		return err
	}
	ht, err := number(s.k.headersTimeout)
	if err != nil {
		return err
	}
	if rt > 0 && ht > 0 && ht > rt {
		return s.throw(ssStoreRange, this, s.errOutOfRange, s.str.headersTimeoutName, s.str.leRequestTimeout, headersTimeout)
	}
	for _, o := range []struct {
		name         string
		site         ssite
		label        js.Value
		k            js.PropKey
		def          js.Value
		validateFunc nutil.Validator
		min          bool
	}{
		{"keepAliveTimeout", ssStoreKeepAlive, s.str.keepAliveTimeoutName, s.k.keepAliveTimeout, r.Number(5000), nutil.ValidateInteger, true},
		{"connectionsCheckingInterval", ssStoreInterval, s.str.intervalName, s.k.connectionsCheckingInterval, r.Number(30000), nutil.ValidateInteger, true},
		{"requireHostHeader", ssStoreHost, s.str.requireHostOpt, s.k.requireHostHeader, r.Bool(true), nutil.ValidateBoolean, false},
	} {
		v, err := opt(o.name)
		if err != nil {
			return err
		}
		if v.IsUndefined() {
			v = o.def
		} else if o.min {
			err = validate(o.site, o.validateFunc, v, o.label, 0)
		} else {
			err = validate(o.site, o.validateFunc, v, o.label)
		}
		if err != nil {
			return err
		}
		if err := this.SetProp(o.k, v); err != nil {
			return err
		}
	}
	join, err := opt("joinDuplicateHeaders")
	if err != nil {
		return err
	}
	if !join.IsUndefined() {
		if err := validate(ssStoreJoin, nutil.ValidateBoolean, join, s.str.joinOpt); err != nil {
			return err
		}
	}
	if err := this.SetProp(s.k.joinDuplicate, join); err != nil {
		return err
	}
	reject, err := opt("rejectNonStandardBodyWrites")
	if err != nil {
		return err
	}
	if reject.IsUndefined() {
		reject = r.Bool(false)
	} else if err := validate(ssStoreReject, nutil.ValidateBoolean, reject, s.str.rejectOpt); err != nil {
		return err
	}
	return this.SetProp(s.k.rejectNonStandard, reject)
}

// storeOptionsJS is storeHTTPOptions, called as storeHTTPOptions.call(this, options).
func (s *serverMod) storeOptionsJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, s.storeOptions(c.This, c.Argument(0))
}

// setupTrackingJS is setupConnectionsTracking(), the server's 'listening' listener: the list of its
// connections, and the interval that checks it for expired ones.
func (s *serverMod) setupTrackingJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	conns, err := this.GetKey(s.kConnections)
	if err != nil {
		return js.Value{}, err
	}
	if !conns.ToBoolean() {
		err = s.in(ssTrackNew, this, func() (err error) {
			conns, err = s.r.New(s.connectionsList)
			return err
		})
		if err != nil {
			return js.Value{}, err
		}
		if err := this.SetKeyValue(s.kConnections, conns); err != nil {
			return js.Value{}, err
		}
	}
	old, err := this.GetKey(s.kConnectionsCheckingInterval)
	if err != nil {
		return js.Value{}, err
	}
	if old.ToBoolean() {
		if err := s.in(ssTrackClear, this, func() error { return s.tm.ClearTimeout(old) }); err != nil {
			return js.Value{}, err
		}
	}
	interval, err := this.GetProp(s.k.connectionsCheckingInterval)
	if err != nil {
		return js.Value{}, err
	}
	check, err := s.onCheck.New(this)
	if err != nil {
		return js.Value{}, err
	}
	var timer js.Value
	if err := s.in(ssTrackSet, this, func() (err error) {
		timer, err = s.tm.SetInterval(check, interval)
		return err
	}); err != nil {
		return js.Value{}, err
	}
	timer, err = s.call(ssTrackUnref, this, timer, s.k.unref)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, this.SetKeyValue(s.kConnectionsCheckingInterval, timer)
}

// preClose is httpServerPreClose(server): its idle connections closed and its checking stopped.
func (s *serverMod) preClose(server js.Value) error {
	if _, err := s.call(ssPreCloseIdle, js.Value{}, server, s.k.closeIdle); err != nil {
		return err
	}
	timer, err := s.om.sym(server, s.kConnectionsCheckingInterval)
	if err != nil {
		return err
	}
	return s.in(ssPreClear, js.Value{}, func() error { return s.tm.ClearTimeout(timer) })
}

func (s *serverMod) preCloseJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, s.preClose(c.Argument(0))
}

// closeJS is close(): the idle connections closed, then net.Server's close.
func (s *serverMod) closeJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	err := s.in(ssCloseServer, this, func() error {
		if err := s.preClose(this); err != nil {
			return err
		}
		s.r.MoveFrame(s.fr[ssCloseApply])
		f, err := s.netServerProto.GetProp(s.k.close)
		if err != nil {
			return err
		}
		_, err = callMethod(s.r, f, this, "close", c.Arguments...)
		return err
	})
	return this, err
}

// asyncDisposeJS is [Symbol.asyncDispose](), an async function: promisify(this.close).call(this).
func (s *serverMod) asyncDisposeJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	promise, resolve, reject, err := s.r.NewPromise()
	if err != nil {
		return js.Value{}, err
	}
	res, err := func() (js.Value, error) {
		closer, err := getStrict(s.r, this, s.k.close)
		if err != nil {
			return js.Value{}, err
		}
		fn, err := s.callFn(ssDisposePromisify, this, s.promisify, closer)
		if err != nil {
			return js.Value{}, err
		}
		var out js.Value
		err = s.in(ssDisposeCall, this, func() (err error) {
			out, err = callMethod(s.r, fn, this, "call")
			return err
		})
		return out, err
	}()
	if err != nil {
		if ex, ok := err.(*js.Exception); ok {
			return promise, reject(ex.Value())
		}
		return js.Value{}, err
	}
	return promise, resolve(res)
}

// closeAllJS is closeAllConnections().
func (s *serverMod) closeAllJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, s.closeConnections(c.This, s.k.all, false)
}

// closeIdleJS is closeIdleConnections().
func (s *serverMod) closeIdleJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, s.closeConnections(c.This, s.k.idle, true)
}

// closeConnections destroys the sockets of this[kConnections].list(), the idle ones' unless their
// response is still unfinished.
func (s *serverMod) closeConnections(this js.Value, list js.PropKey, idle bool) error {
	r := s.r
	conns, err := this.GetKey(s.kConnections)
	if err != nil || !conns.ToBoolean() {
		return err
	}
	site, destroySite := ssCloseAll, ssCloseAllDestroy
	if idle {
		site, destroySite = ssCloseIdle, ssCloseIdleDestroy
	}
	all, err := s.call(site, this, conns, list)
	if err != nil {
		return err
	}
	n, err := all.Length()
	if err != nil {
		return err
	}
	for i := int64(0); i < n; i++ {
		conn, err := all.GetIndex(i)
		if err != nil {
			return err
		}
		socket, err := getStrict(r, conn, s.k.socket)
		if err != nil {
			return err
		}
		if idle {
			msg, err := getStrict(r, socket, s.om.k.httpMessage)
			if err != nil {
				return err
			}
			if msg.ToBoolean() {
				finished, err := msg.GetProp(s.om.k.finished)
				if err != nil {
					return err
				}
				if !finished.ToBoolean() {
					continue
				}
			}
		}
		if _, err := s.call(destroySite, this, socket, s.om.k.destroy); err != nil {
			return err
		}
	}
	return nil
}

// setTimeoutJS is setTimeout(msecs, callback).
func (s *serverMod) setTimeoutJS(c js.FunctionCall) (js.Value, error) {
	this, callback := c.This, c.Argument(1)
	if err := setProp(s.r, this, s.k.timeout, c.Argument(0)); err != nil {
		return js.Value{}, err
	}
	if callback.ToBoolean() {
		if _, err := s.call(ssSetTimeoutOn, this, this, s.om.k.on, s.str.timeout, callback); err != nil {
			return js.Value{}, err
		}
	}
	return this, nil
}

// rejectionJS is the server's [EventEmitter.captureRejectionSymbol](err, event, ...args): a request
// whose handler rejected answered 500, any other event as net.Server does.
func (s *serverMod) rejectionJS(c js.FunctionCall) (js.Value, error) {
	r, this := s.r, c.This
	if !isString(c.Argument(1), "request") {
		f, err := s.netServerProto.GetKey(s.om.rejection)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, s.in(ssRejectDefault, this, func() error {
			_, err := callMethod(r, f, this, "apply", c.Arguments...)
			return err
		})
	}
	var res js.Value
	if len(c.Arguments) > 3 {
		res = c.Arguments[3]
	}
	sent, err := s.getAt(ssRejectSent, this, res, s.k.headersSent)
	if err != nil {
		return js.Value{}, err
	}
	ended := false
	if !sent.ToBoolean() {
		e, err := res.GetProp(s.k.writableEnded)
		if err != nil {
			return js.Value{}, err
		}
		ended = e.ToBoolean()
	}
	if sent.ToBoolean() || ended {
		_, err := s.call(ssRejectDestroy, this, res, s.om.k.destroy)
		return js.Value{}, err
	}
	names, err := s.call(ssRejectNames, this, res, s.k.getHeaderNames)
	if err != nil {
		return js.Value{}, err
	}
	for i := int64(0); ; i++ {
		n, err := getStrict(r, names, s.k.length)
		if err != nil {
			return js.Value{}, err
		}
		if more, err := lessThan(s.r, r.Number(float64(i)), n); err != nil {
			return js.Value{}, err
		} else if !more {
			break
		}
		name, err := names.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := s.call(ssRejectRemove, this, res, s.k.removeHeader, name); err != nil {
			return js.Value{}, err
		}
	}
	if err := res.SetProp(s.om.k.statusCode, r.Number(500)); err != nil {
		return js.Value{}, err
	}
	msg, err := s.statusCodes.GetIndex(500)
	if err != nil {
		return js.Value{}, err
	}
	_, err = s.call(ssRejectEnd, this, res, s.k.end, msg)
	return js.Value{}, err
}
