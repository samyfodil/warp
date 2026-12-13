package http

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// class makes ClientRequest and its prototype, whose properties come in node's order.
func (c *clientMod) class() error {
	r := c.r
	ctor, err := r.NewLentConstructor("ClientRequest", c.construct)
	if err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("length", r.Number(3), false, false, true); err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	c.ctor, c.proto = ctor.Keep(), proto.Keep()
	if err := proto.SetPrototype(c.o.proto); err != nil {
		return err
	}
	if err := ctor.SetPrototype(c.o.ctor); err != nil {
		return err
	}
	for _, m := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"_finish", 0, c.finishJS}, {"_implicitHeader", 0, c.implicitHeaderJS}, {"abort", 0, c.abortJS},
		{"destroy", 1, c.destroyJS}, {"onSocket", 2, c.onSocketJS}, {"_deferToConnect", 2, c.deferToConnectJS},
		{"setTimeout", 2, c.setTimeoutJS}, {"setNoDelay", 1, c.setNoDelayJS},
		{"setSocketKeepAlive", 2, c.setSocketKeepAliveJS}, {"clearTimeout", 1, c.clearTimeoutJS},
	} {
		f, err := r.NewLentMethod(m.name, m.length, m.fn)
		if err != nil {
			return err
		}
		if err := proto.DefineDataProperty(m.name, f, true, true, true); err != nil {
			return err
		}
	}
	proto2, err := c.o.proto.Get("getHeader")
	if err != nil {
		return err
	}
	getKey, err := r.PropKey("getHeader")
	if err != nil {
		return err
	}
	c.getHeader = goutil.HostFn{V: proto2.Keep(), Fn: c.o.getHeaderJS, K: getKey}
	return nil
}

// finishJS is _finish(): OutgoingMessage's, then the request announced to observers, the
// diagnostics channel and tracing.
func (c *clientMod) finishJS(call js.FunctionCall) (js.Value, error) {
	r, k := c.r, &c.k
	this := call.This
	if err := r.InFrame(c.fr[cFinishBase], this, func() error {
		_, err := c.o.finishJS(js.FunctionCall{This: this})
		return err
	}); err != nil {
		return js.Value{}, err
	}
	var observed js.Value
	if err := r.InFrame(c.fr[cFinishObserver], this, func() (err error) {
		observed, err = c.hasObserver.Call(js.Value{}, c.str.http)
		return err
	}); err != nil {
		return js.Value{}, err
	}
	if observed.ToBoolean() {
		if err := c.startObserving(this); err != nil {
			return js.Value{}, err
		}
	}
	has, err := c.hasSubscribers(c.start)
	if err != nil {
		return js.Value{}, err
	}
	if has {
		if err := c.publish(cFinishStart, this, c.start, []js.PropKey{k.requestKey}, this); err != nil {
			return js.Value{}, err
		}
	}
	var on js.Value
	if err := r.InFrame(c.fr[cFinishTrace], this, func() (err error) {
		on, err = c.isTraceEnabled.Call(js.Value{})
		return err
	}); err != nil || !on.ToBoolean() {
		return js.Value{}, err
	}
	var id js.Value
	if err := r.InFrame(c.fr[cFinishTraceID], this, func() (err error) {
		id, err = c.nextTrace.Call(js.Value{})
		return err
	}); err != nil {
		return js.Value{}, err
	}
	if err := this.SetProp(k.traceEventID, id); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, r.InFrame(c.fr[cFinishTraceBegin], this, func() error {
		_, err := c.traceBegin.Call(js.Value{}, c.str.trace, id)
		return err
	})
}

// startObserving is startPerf(this, kClientRequestStatistics, { type, name, detail: { req } }).
func (c *clientMod) startObserving(this js.Value) error {
	r, k := c.r, &c.k
	method, err := this.GetProp(k.method)
	if err != nil {
		return err
	}
	protocol, err := this.GetProp(k.protocol)
	if err != nil {
		return err
	}
	host, err := this.GetProp(k.host)
	if err != nil {
		return err
	}
	path, err := this.GetProp(k.path)
	if err != nil {
		return err
	}
	var headers js.Value
	get, err := this.GetProp(k.getHeadersK)
	if err != nil {
		return err
	}
	if get.IsFunction() {
		if headers, err = invoke(r, this, k.getHeadersK); err != nil {
			return err
		}
	} else if headers, err = r.NewObject(); err != nil {
		return err
	}
	url, err := c.o.toStr(protocol)
	if err != nil {
		return err
	}
	for _, p := range []js.Value{mustKey(r, "//"), host, path} {
		s, err := c.o.toStr(p)
		if err != nil {
			return err
		}
		if url, err = r.Concat(url, s); err != nil {
			return err
		}
	}
	req, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, p := range []struct {
		k js.PropKey
		v js.Value
	}{{k.method, method}, {k.urlK, url}, {k.headers, headers}} {
		if err := req.SetProp(p.k, p.v); err != nil {
			return err
		}
	}
	detail, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := detail.SetProp(k.req, req); err != nil {
		return err
	}
	opts, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, p := range []struct {
		k js.PropKey
		v js.Value
	}{{k.typeKey, c.str.http}, {k.nameK, mustKey(r, "HttpClient")}, {k.detail, detail}} {
		if err := opts.SetProp(p.k, p.v); err != nil {
			return err
		}
	}
	_, err = c.callIn(cFinishPerf, this, c.startPerf, this, c.kClientStats, opts)
	return err
}

// implicitHeaderJS is _implicitHeader(): the header block, from the request line.
func (c *clientMod) implicitHeaderJS(call js.FunctionCall) (js.Value, error) {
	r, k := c.r, &c.k
	this := call.This
	header, err := this.GetProp(c.o.k.header)
	if err != nil {
		return js.Value{}, err
	}
	if header.ToBoolean() {
		return js.Value{}, c.throw(cImplicitSent, this, c.e.headersSent, c.str.render)
	}
	method, err := this.GetProp(k.method)
	if err != nil {
		return js.Value{}, err
	}
	path, err := this.GetProp(k.path)
	if err != nil {
		return js.Value{}, err
	}
	first, err := c.firstLine(method, path)
	if err != nil {
		return js.Value{}, err
	}
	out, err := this.GetKey(c.kOutHeaders)
	if err != nil {
		return js.Value{}, err
	}
	err = r.InFrame(c.fr[cImplicitStore], this, func() error { return c.o.storeHeader(this, first, out) })
	return js.Value{}, err
}

// abortJS is abort(): 'abort' on the next tick, and the request destroyed.
func (c *clientMod) abortJS(call js.FunctionCall) (js.Value, error) {
	r, k := c.r, &c.k
	this := call.This
	aborted, err := this.GetProp(k.aborted)
	if err != nil || aborted.ToBoolean() {
		return js.Value{}, err
	}
	if err := this.SetProp(k.aborted, r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	if err := c.r.InFrame(c.fr[cAbortTick], this, func() error { return c.o.nextTick(c.emitAbortNT, this) }); err != nil {
		return js.Value{}, err
	}
	_, err = c.call(cAbortDestroy, this, this, c.o.k.destroy)
	return js.Value{}, err
}

// destroyJS is destroy(err): the response dumped and the socket destroyed.
func (c *clientMod) destroyJS(call js.FunctionCall) (js.Value, error) {
	r, k := c.r, &c.k
	this, e := call.This, call.Argument(0)
	destroyed, err := this.GetProp(c.o.k.destroyed)
	if err != nil || destroyed.ToBoolean() {
		return this, err
	}
	if err := this.SetProp(c.o.k.destroyed, r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	res, err := this.GetProp(k.res)
	if err != nil {
		return js.Value{}, err
	}
	if res.ToBoolean() {
		if _, err := c.call(cDestroyDump, this, res, k.dump); err != nil {
			return js.Value{}, err
		}
	}
	if err := setKey(r, this, c.kError, e); err != nil {
		return js.Value{}, err
	}
	socket, err := c.socketOf(this)
	if err != nil {
		return js.Value{}, err
	}
	if !socket.IsNullish() {
		if _, err := c.call(cDestroySocket, this, socket, c.o.k.destroy, e); err != nil {
			return js.Value{}, err
		}
	}
	return this, nil
}

// onSocketJS is onSocket(socket, err): the socket tied to the request on the next tick.
func (c *clientMod) onSocketJS(call js.FunctionCall) (js.Value, error) {
	return js.Value{}, c.r.InFrame(c.fr[cOnSocketTick], call.This, func() error {
		return c.o.nextTick(c.onSocketNT, call.This, call.Argument(0), call.Argument(1))
	})
}

// deferToConnectJS is _deferToConnect(method, arguments_): socket's method called once the socket
// is assigned to this request and writable.
func (c *clientMod) deferToConnectJS(call js.FunctionCall) (js.Value, error) {
	r := c.r
	this, method, args := call.This, call.Argument(0), call.Argument(1)
	this, method, args = this.Keep(), method.Keep(), args.Keep()
	callSocketMethod, err := r.NewLentMethod("callSocketMethod", 0, func(call js.FunctionCall) (js.Value, error) {
		if !method.ToBoolean() {
			return js.Value{}, nil
		}
		socket, err := c.socketOf(this)
		if err != nil {
			return js.Value{}, err
		}
		f, err := socket.GetKey(method)
		if err != nil {
			return js.Value{}, err
		}
		_, err = c.callIn(cDeferApply, call.This, c.reflectApply, f, socket, args)
		return js.Value{}, err
	})
	if err != nil {
		return js.Value{}, err
	}
	callSocketMethod = callSocketMethod.Keep()
	onSocket, err := r.NewLentMethod("onSocket", 0, func(call js.FunctionCall) (js.Value, error) {
		socket, err := c.socketOf(this)
		if err != nil {
			return js.Value{}, err
		}
		w, err := getStrict(r, socket, c.k.writableK)
		if err != nil {
			return js.Value{}, err
		}
		if w.ToBoolean() {
			_, err = c.callIn(cDeferCall, call.This, callSocketMethod)
		} else {
			_, err = c.call(cDeferCallLater, call.This, socket, c.o.k.once, c.str.connect, callSocketMethod)
		}
		return js.Value{}, err
	})
	if err != nil {
		return js.Value{}, err
	}
	socket, err := c.socketOf(this)
	if err != nil {
		return js.Value{}, err
	}
	if !socket.ToBoolean() {
		_, err = c.call(cDeferOnce, this, this, c.o.k.once, c.str.socket, onSocket)
	} else {
		_, err = c.callIn(cDeferNow, this, onSocket)
	}
	return js.Value{}, err
}

// setTimeoutJS is setTimeout(msecs, callback): the request's and its socket's timeout.
func (c *clientMod) setTimeoutJS(call js.FunctionCall) (js.Value, error) {
	r, k := c.r, &c.k
	this, msecs, callback := call.This, call.Argument(0), call.Argument(1)
	ended, err := this.GetProp(k.ended)
	if err != nil || ended.ToBoolean() {
		return this, err
	}
	if err := r.InFrame(c.fr[cSetTimeoutListen], this, func() error { return c.listenSocketTimeout(this) }); err != nil {
		return js.Value{}, err
	}
	if err := r.InFrame(c.fr[cSetTimeoutDuration], this, func() (err error) {
		msecs, err = c.getTimerDuration.Call(js.Value{}, msecs, mustKey(r, "msecs"))
		return err
	}); err != nil {
		return js.Value{}, err
	}
	if callback.ToBoolean() {
		if _, err := c.call(cSetTimeoutOnce, this, this, c.o.k.once, c.str.timeout, callback); err != nil {
			return js.Value{}, err
		}
	}
	socket, err := c.socketOf(this)
	if err != nil {
		return js.Value{}, err
	}
	if socket.ToBoolean() {
		return this, c.r.InFrame(c.fr[cSetTimeoutSocket], this, func() error { return c.setSocketTimeout(socket, msecs) })
	}
	msecs = msecs.Keep()
	later, err := r.NewLentMethod("", 1, func(call js.FunctionCall) (js.Value, error) {
		return js.Value{}, c.r.InFrame(c.fr[cSetSocketOnce], call.This, func() error {
			return c.setSocketTimeout(call.Argument(0), msecs)
		})
	})
	if err != nil {
		return js.Value{}, err
	}
	_, err = c.call(cSetTimeoutSocketOnce, this, this, c.o.k.once, c.str.socket, later)
	return this, err
}

// setSocketTimeout is setSocketTimeout(sock, msecs): the timeout set once the socket connected.
func (c *clientMod) setSocketTimeout(sock, msecs js.Value) error {
	sock, msecs = sock.Keep(), msecs.Keep()
	connecting, err := getStrict(c.r, sock, c.k.connecting)
	if err != nil {
		return err
	}
	if !connecting.ToBoolean() {
		_, err := c.call(cSetSocketNow, js.Value{}, sock, c.o.k.setTimeout, msecs)
		return err
	}
	f, err := c.r.NewLentConstructor("", func(call js.FunctionCall) (js.Value, error) {
		_, err := c.call(cSetSocketTimeout2, call.This, sock, c.o.k.setTimeout, msecs)
		return js.Value{}, err
	})
	if err != nil {
		return err
	}
	_, err = c.call(cSetSocketTimeout, js.Value{}, sock, c.o.k.once, c.str.connect, f)
	return err
}

func (c *clientMod) deferred(s csite, this js.Value, method js.Value, args ...js.Value) (js.Value, error) {
	list, err := c.r.NewArray(args...)
	if err != nil {
		return js.Value{}, err
	}
	return c.call(s, this, this, c.k.deferToConnect, method, list)
}

// setNoDelayJS is setNoDelay(noDelay).
func (c *clientMod) setNoDelayJS(call js.FunctionCall) (js.Value, error) {
	_, err := c.deferred(cSetNoDelay, call.This, c.str.setNoDelay, call.Argument(0))
	return js.Value{}, err
}

// setSocketKeepAliveJS is setSocketKeepAlive(enable, initialDelay).
func (c *clientMod) setSocketKeepAliveJS(call js.FunctionCall) (js.Value, error) {
	_, err := c.deferred(cSetKeepAlive, call.This, c.str.setKeepAlive, call.Argument(0), call.Argument(1))
	return js.Value{}, err
}

// clearTimeoutJS is clearTimeout(cb): setTimeout(0, cb).
func (c *clientMod) clearTimeoutJS(call js.FunctionCall) (js.Value, error) {
	_, err := c.call(cClearTimeout, call.This, call.This, c.k.setTimeoutK, c.r.Number(0), call.Argument(0))
	return js.Value{}, err
}
