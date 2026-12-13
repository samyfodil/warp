package http

import (
	"github.com/samyfodil/warp/js"
)

// functions makes the module's functions that are no method: the listeners it puts on sockets and
// responses, and what it queues for the next tick.
func (c *clientMod) functions() error {
	r := c.r
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&c.emitAbortNT, "emitAbortNT", 1, c.emitAbortNTJS},
		{&c.ondrain, "ondrain", 0, c.ondrainJS},
		{&c.socketCloseListener, "socketCloseListener", 0, c.socketCloseListenerJS},
		{&c.socketErrorListener, "socketErrorListener", 1, c.socketErrorListenerJS},
		{&c.socketOnEnd, "socketOnEnd", 0, c.socketOnEndJS},
		{&c.socketOnData, "socketOnData", 1, c.socketOnDataJS},
		{&c.onIncoming, "parserOnIncomingClient", 2, c.parserOnIncomingClientJS},
		{&c.responseOnEnd, "responseOnEnd", 0, c.responseOnEndJS},
		{&c.responseOnTimeout, "responseOnTimeout", 0, c.responseOnTimeoutJS},
		{&c.requestOnFinish, "requestOnFinish", 0, c.requestOnFinishJS},
		{&c.emitFreeNT, "emitFreeNT", 1, c.emitFreeNTJS},
		{&c.emitRequestTimeout, "emitRequestTimeout", 0, c.emitRequestTimeoutJS},
		{&c.onSocketNT, "onSocketNT", 3, c.onSocketNTJS},
	} {
		v, err := r.NewLentConstructor(f.name, f.fn)
		if err != nil {
			return err
		}
		if err := v.DefineDataProperty("length", r.Number(float64(f.length)), false, false, true); err != nil {
			return err
		}
		*f.dst = v.Keep()
	}
	ctor, err := r.NewLentConstructor("HTTPClientAsyncResource", func(call js.FunctionCall) (js.Value, error) {
		this := call.This
		if err := this.SetProp(c.k.typeKey, call.Argument(0)); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, this.SetProp(c.k.req, call.Argument(1))
	})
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
	c.resourceProto = proto.Keep()
	return nil
}

// statusIsInformational is statusIsInformational(status): 100 and 102 to 199.
func statusIsInformational(status js.Value) bool {
	if !status.IsNumber() {
		f, err := status.ToNumber()
		return err == nil && f < 200 && f >= 100 && f != 101
	}
	f, _ := status.ToNumber()
	return f < 200 && f >= 100 && f != 101
}

func (c *clientMod) emitAbortNTJS(call js.FunctionCall) (js.Value, error) {
	return c.emit(cAbortNT, js.Value{}, call.Argument(0), c.str.abort)
}

// ondrainJS is ondrain, a socket's 'drain' listener: the request's 'drain', once its socket is.
func (c *clientMod) ondrainJS(call js.FunctionCall) (js.Value, error) {
	msg, err := call.This.GetProp(c.o.k.httpMessage)
	if err != nil || !msg.ToBoolean() {
		return js.Value{}, err
	}
	finished, err := msg.GetProp(c.o.k.finished)
	if err != nil || finished.ToBoolean() {
		return js.Value{}, err
	}
	need, err := msg.GetKey(c.o.kNeedDrain)
	if err != nil || !need.ToBoolean() {
		return js.Value{}, err
	}
	if err := setKey(c.r, msg, c.o.kNeedDrain, c.r.Bool(false)); err != nil {
		return js.Value{}, err
	}
	return c.emit(cDrainEmit, call.This, msg, c.str.drain)
}

// hadError is req.socket._hadError.
func (c *clientMod) hadError(req js.Value) (bool, error) {
	sock, err := c.socketOf(req)
	if err != nil {
		return false, err
	}
	had, err := c.get(sock, c.o.k.hadError)
	return had.ToBoolean(), err
}

func (c *clientMod) setHadError(req js.Value) error {
	sock, err := c.socketOf(req)
	if err != nil {
		return err
	}
	return setProp(c.r, sock, c.o.k.hadError, c.r.Bool(true))
}

// freeParser is freeParser(parser, req, socket), called at site by a listener of socket.
func (c *clientMod) freeParser(site csite, parser, req, socket js.Value) error {
	return c.r.InFrame(c.fr[site], socket, func() error {
		_, err := c.c.freeParserJS(js.FunctionCall{Arguments: []js.Value{parser, req, socket}})
		return err
	})
}

// parserFinish is parser.finish().
func (c *clientMod) parserFinish(parser js.Value) error {
	_, err := invoke(c.r, parser, c.k.finish)
	return err
}

// removeListener is o.removeListener(event, fn) at site s.
func (c *clientMod) removeListener(s csite, this, o, event, fn js.Value) error {
	_, err := c.call(s, this, o, c.k.removeListener, event, fn)
	return err
}

// socketCloseListenerJS is socketCloseListener, a socket's 'close' listener.
func (c *clientMod) socketCloseListenerJS(call js.FunctionCall) (js.Value, error) {
	r, k := c.r, &c.k
	socket := call.This
	req, err := c.get(socket, c.o.k.httpMessage)
	if err != nil {
		return js.Value{}, err
	}
	if err := c.debugf("HTTP socket close"); err != nil {
		return js.Value{}, err
	}
	parser, err := socket.GetProp(k.parser)
	if err != nil {
		return js.Value{}, err
	}
	res, err := c.get(req, k.res)
	if err != nil {
		return js.Value{}, err
	}
	if err := setProp(r, req, c.o.k.destroyed, r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	if res.ToBoolean() {
		complete, err := res.GetProp(k.complete)
		if err != nil {
			return js.Value{}, err
		}
		if !complete.ToBoolean() {
			e, err := c.newErr(cCloseNew, socket, c.connReset, c.str.aborted)
			if err != nil {
				return js.Value{}, err
			}
			if _, err := c.call(cCloseDestroy, socket, res, c.o.k.destroy, e); err != nil {
				return js.Value{}, err
			}
		}
		if err := setProp(r, req, c.o.k.closed, r.Bool(true)); err != nil {
			return js.Value{}, err
		}
		if _, err := c.emit(cCloseEmitRes, socket, req, c.str.close); err != nil {
			return js.Value{}, err
		}
		aborted, err := res.GetProp(k.aborted)
		if err != nil {
			return js.Value{}, err
		}
		if !aborted.ToBoolean() {
			readable, err := res.GetProp(k.readable)
			if err != nil {
				return js.Value{}, err
			}
			if readable.ToBoolean() {
				if _, err := c.call(cClosePush, socket, res, k.pushK, c.null); err != nil {
					return js.Value{}, err
				}
			}
		}
	} else {
		had, err := c.hadError(req)
		if err != nil {
			return js.Value{}, err
		}
		if !had {
			if err := c.setHadError(req); err != nil {
				return js.Value{}, err
			}
			e, err := c.newErr(cCloseHadError, socket, c.connReset, c.str.hangup)
			if err != nil {
				return js.Value{}, err
			}
			if err := c.r.InFrame(c.fr[cCloseEmitErr], socket, func() error { return c.emitErrorEvent(req, e) }); err != nil {
				return js.Value{}, err
			}
		}
		if err := setProp(r, req, c.o.k.closed, r.Bool(true)); err != nil {
			return js.Value{}, err
		}
		if _, err := c.emit(cCloseEmit, socket, req, c.str.close); err != nil {
			return js.Value{}, err
		}
	}
	out, err := req.GetProp(c.o.k.outputData)
	if err != nil {
		return js.Value{}, err
	}
	if out.ToBoolean() {
		if err := setProp(r, out, k.length, r.Number(0)); err != nil {
			return js.Value{}, err
		}
	}
	if parser.ToBoolean() {
		if err := c.parserFinish(parser); err != nil {
			return js.Value{}, err
		}
		err = c.freeParser(cCloseFree, parser, req, socket)
	}
	return js.Value{}, err
}

// socketErrorListenerJS is socketErrorListener, a socket's 'error' listener.
func (c *clientMod) socketErrorListenerJS(call js.FunctionCall) (js.Value, error) {
	socket, e := call.This, call.Argument(0)
	req, err := c.get(socket, c.o.k.httpMessage)
	if err != nil {
		return js.Value{}, err
	}
	msg, err := c.get(e, c.k.message)
	if err != nil {
		return js.Value{}, err
	}
	stack, err := c.get(e, c.k.stack)
	if err != nil {
		return js.Value{}, err
	}
	if c.dbg.On() {
		if err := c.dbg.Log(mustKey(c.r, "SOCKET ERROR:"), msg, stack); err != nil {
			return js.Value{}, err
		}
	}
	if req.ToBoolean() {
		if err := c.setHadError(req); err != nil {
			return js.Value{}, err
		}
		if err := c.r.InFrame(c.fr[cErrorEmit], socket, func() error { return c.emitErrorEvent(req, e) }); err != nil {
			return js.Value{}, err
		}
	}
	parser, err := socket.GetProp(c.k.parser)
	if err != nil {
		return js.Value{}, err
	}
	if parser.ToBoolean() {
		if err := c.parserFinish(parser); err != nil {
			return js.Value{}, err
		}
		if err := c.freeParser(cErrorFree, parser, req, socket); err != nil {
			return js.Value{}, err
		}
	}
	if err := c.removeListener(cErrorRemoveData, socket, socket, c.str.data, c.socketOnData); err != nil {
		return js.Value{}, err
	}
	if err := c.removeListener(cErrorRemoveEnd, socket, socket, c.str.end, c.socketOnEnd); err != nil {
		return js.Value{}, err
	}
	_, err = c.call(cErrorDestroy, socket, socket, c.o.k.destroy)
	return js.Value{}, err
}

// socketOnEndJS is socketOnEnd, a socket's 'end' listener.
func (c *clientMod) socketOnEndJS(call js.FunctionCall) (js.Value, error) {
	socket := call.This
	req, err := c.get(socket, c.o.k.httpMessage)
	if err != nil {
		return js.Value{}, err
	}
	parser, err := socket.GetProp(c.k.parser)
	if err != nil {
		return js.Value{}, err
	}
	res, err := c.get(req, c.k.res)
	if err != nil {
		return js.Value{}, err
	}
	if !res.ToBoolean() {
		had, err := c.hadError(req)
		if err != nil {
			return js.Value{}, err
		}
		if !had {
			if err := c.setHadError(req); err != nil {
				return js.Value{}, err
			}
			e, err := c.newErr(cEndEmit, socket, c.connReset, c.str.hangup)
			if err != nil {
				return js.Value{}, err
			}
			if err := c.r.InFrame(c.fr[cEndFinish], socket, func() error { return c.emitErrorEvent(req, e) }); err != nil {
				return js.Value{}, err
			}
		}
	}
	if parser.ToBoolean() {
		if err := c.parserFinish(parser); err != nil {
			return js.Value{}, err
		}
		if err := c.freeParser(cEndFree, parser, req, socket); err != nil {
			return js.Value{}, err
		}
	}
	_, err = c.call(cEndDestroy, socket, socket, c.o.k.destroy)
	return js.Value{}, err
}

// socketOnDataJS is socketOnData(d), a socket's 'data' listener: the response parsed, and an
// error, an upgrade or a finished response seen to.
func (c *clientMod) socketOnDataJS(call js.FunctionCall) (js.Value, error) {
	r, k := c.r, &c.k
	socket, d := call.This, call.Argument(0)
	req, err := c.get(socket, c.o.k.httpMessage)
	if err != nil {
		return js.Value{}, err
	}
	parser, err := socket.GetProp(k.parser)
	if err != nil {
		return js.Value{}, err
	}
	ok := parser.ToBoolean()
	if ok {
		ps, err := parser.GetProp(c.c.k.socket)
		if err != nil {
			return js.Value{}, err
		}
		ok = ps.StrictEquals(socket)
	}
	if err := c.assert(cDataAssert, socket, ok); err != nil {
		return js.Value{}, err
	}
	var ret js.Value
	if err := r.InFrame(c.fr[cDataExecute], socket, func() (err error) {
		ret, err = invoke(r, parser, k.execute, d)
		return err
	}); err != nil {
		return js.Value{}, err
	}
	isErr, err := r.InstanceOf(ret, c.errorCtor)
	if err != nil {
		return js.Value{}, err
	}
	if isErr {
		if _, err := c.c.prepareErrorJS(js.FunctionCall{Arguments: []js.Value{ret, parser, d}}); err != nil {
			return js.Value{}, err
		}
		if err := c.debug(func() ([]js.Value, error) { return []js.Value{mustKey(r, "parse error"), ret}, nil }); err != nil {
			return js.Value{}, err
		}
		if err := c.freeParser(cDataFree, parser, req, socket); err != nil {
			return js.Value{}, err
		}
		if err := c.removeListener(cDataRemoveData, socket, socket, c.str.data, c.socketOnData); err != nil {
			return js.Value{}, err
		}
		if err := c.removeListener(cDataRemoveEnd, socket, socket, c.str.end, c.socketOnEnd); err != nil {
			return js.Value{}, err
		}
		if _, err := c.call(cDataDestroy, socket, socket, c.o.k.destroy); err != nil {
			return js.Value{}, err
		}
		if err := c.setHadError(req); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, r.InFrame(c.fr[cDataEmit], socket, func() error { return c.emitErrorEvent(req, ret) })
	}
	incoming, err := parser.GetProp(c.c.k.incoming)
	if err != nil {
		return js.Value{}, err
	}
	var upgrade js.Value
	if !incoming.IsNullish() {
		if upgrade, err = incoming.GetProp(k.upgrade); err != nil {
			return js.Value{}, err
		}
	}
	if upgrade.ToBoolean() {
		return js.Value{}, c.upgraded(socket, req, parser, d, ret)
	}
	if incoming.IsNullish() {
		return js.Value{}, nil
	}
	complete, err := incoming.GetProp(k.complete)
	if err != nil || !complete.ToBoolean() {
		return js.Value{}, err
	}
	status, err := c.get(parser, c.c.k.incoming)
	if err != nil {
		return js.Value{}, err
	}
	code, err := status.GetProp(k.statusCode)
	if err != nil || statusIsInformational(code) {
		return js.Value{}, err
	}
	if err := c.removeListener(cDoneRemoveData, socket, socket, c.str.data, c.socketOnData); err != nil {
		return js.Value{}, err
	}
	if err := c.removeListener(cDoneRemoveEnd, socket, socket, c.str.end, c.socketOnEnd); err != nil {
		return js.Value{}, err
	}
	if err := c.removeListener(cDoneRemoveDrain, socket, socket, c.str.drain, c.ondrain); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, c.freeParser(cDoneFree, parser, req, socket)
}

// upgraded is socketOnData's branch for an upgrade (status 101) or a CONNECT: the socket handed to
// the request's 'upgrade' or 'connect' listener, or destroyed with none.
func (c *clientMod) upgraded(socket, req, parser, d, bytesParsed js.Value) error {
	r, k := c.r, &c.k
	res, err := parser.GetProp(c.c.k.incoming)
	if err != nil {
		return err
	}
	if err := setProp(r, req, k.res, res); err != nil {
		return err
	}
	for _, s := range []struct {
		site  csite
		event js.Value
		fn    js.Value
	}{
		{cUpRemoveData, c.str.data, c.socketOnData}, {cUpRemoveEnd, c.str.end, c.socketOnEnd},
		{cUpRemoveDrain, c.str.drain, c.ondrain},
	} {
		if err := c.removeListener(s.site, socket, socket, s.event, s.fn); err != nil {
			return err
		}
	}
	cb, err := req.GetProp(k.timeoutCb)
	if err != nil {
		return err
	}
	if cb.ToBoolean() {
		if err := c.removeListener(cUpRemoveCb, socket, socket, c.str.timeout, cb); err != nil {
			return err
		}
	}
	if err := c.removeListener(cUpRemoveTimeout, socket, socket, c.str.timeout, c.responseOnTimeout); err != nil {
		return err
	}
	if err := c.parserFinish(parser); err != nil {
		return err
	}
	if err := c.freeParser(cUpFree, parser, req, socket); err != nil {
		return err
	}
	length, err := d.GetProp(c.k.length)
	if err != nil {
		return err
	}
	bodyHead, err := c.call(cUpSlice, socket, d, c.k.slice, bytesParsed, length)
	if err != nil {
		return err
	}
	method, err := req.GetProp(k.method)
	if err != nil {
		return err
	}
	event := c.str.upgrade
	if method.IsString() && method.String() == "CONNECT" {
		event = c.str.connect
	}
	n, err := c.call(cUpCount, socket, req, k.listenerCount, event)
	if err != nil {
		return err
	}
	if f, _ := n.ToNumber(); !(f > 0) {
		_, err = c.call(cUpDestroy, socket, socket, c.o.k.destroy)
		return err
	}
	if err := setProp(r, req, k.upgradeOrConnect, r.Bool(true)); err != nil {
		return err
	}
	if _, err := c.emit(cUpAgentRemove, socket, socket, c.str.agentRemove); err != nil {
		return err
	}
	if err := c.removeListener(cUpRemoveClose, socket, socket, c.str.close, c.socketCloseListener); err != nil {
		return err
	}
	if err := c.removeListener(cUpRemoveError, socket, socket, c.str.error, c.socketErrorListener); err != nil {
		return err
	}
	if err := setProp(r, socket, c.o.k.httpMessage, c.null); err != nil {
		return err
	}
	if err := setProp(r, socket, k.readableFlowing, c.null); err != nil {
		return err
	}
	if _, err := c.emit(cUpEmit, socket, req, event, res, socket, bodyHead); err != nil {
		return err
	}
	if err := setProp(r, req, c.o.k.destroyed, r.Bool(true)); err != nil {
		return err
	}
	if err := setProp(r, req, c.o.k.closed, r.Bool(true)); err != nil {
		return err
	}
	_, err = c.emit(cUpClose, socket, req, c.str.close)
	return err
}

// parserOnIncomingClientJS is parserOnIncomingClient(res, shouldKeepAlive), the parser's onIncoming:
// 0 for a response whose body follows, 1 to skip it, 2 to treat the message as an upgrade.
func (c *clientMod) parserOnIncomingClientJS(call js.FunctionCall) (js.Value, error) {
	r, k := c.r, &c.k
	parser, res, shouldKeepAlive := call.This, call.Argument(0), call.Argument(1)
	socket, err := c.get(parser, c.c.k.socket)
	if err != nil {
		return js.Value{}, err
	}
	req, err := c.get(socket, c.o.k.httpMessage)
	if err != nil {
		return js.Value{}, err
	}
	if err := c.debugf("AGENT incoming response!"); err != nil {
		return js.Value{}, err
	}
	have, err := c.get(req, k.res)
	if err != nil {
		return js.Value{}, err
	}
	if have.ToBoolean() {
		_, err := c.call(cIncDestroy, parser, socket, c.o.k.destroy)
		return r.Number(0), err
	}
	if err := req.SetProp(k.res, res); err != nil {
		return js.Value{}, err
	}
	upgrade, err := res.GetProp(k.upgrade)
	if err != nil {
		return js.Value{}, err
	}
	if upgrade.ToBoolean() {
		return r.Number(2), nil
	}
	method, err := req.GetProp(k.method)
	if err != nil {
		return js.Value{}, err
	}
	if method.IsString() && method.String() == "CONNECT" {
		if err := res.SetProp(k.upgrade, r.Bool(true)); err != nil {
			return js.Value{}, err
		}
		return r.Number(2), nil
	}
	status, err := res.GetProp(k.statusCode)
	if err != nil {
		return js.Value{}, err
	}
	if statusIsInformational(status) {
		return c.informational(parser, req, res, status)
	}
	ska, err := req.GetProp(k.shouldKeepAliveK)
	if err != nil {
		return js.Value{}, err
	}
	if ska.ToBoolean() && !shouldKeepAlive.ToBoolean() {
		uc, err := req.GetProp(k.upgradeOrConnect)
		if err != nil {
			return js.Value{}, err
		}
		if !uc.ToBoolean() {
			if err := req.SetProp(k.shouldKeepAliveK, r.Bool(false)); err != nil {
				return js.Value{}, err
			}
		}
	}
	if err := c.responseStats(parser, req, res); err != nil {
		return js.Value{}, err
	}
	if err := req.SetProp(k.res, res); err != nil {
		return js.Value{}, err
	}
	if err := res.SetProp(k.req, req); err != nil {
		return js.Value{}, err
	}
	if _, err := c.call(cIncOnEnd, parser, res, c.o.k.on, c.str.end, c.responseOnEnd); err != nil {
		return js.Value{}, err
	}
	if _, err := c.call(cIncOnFinish, parser, req, c.o.k.on, c.str.finishEv, c.requestOnFinish); err != nil {
		return js.Value{}, err
	}
	if _, err := c.call(cIncOnTimeout, parser, socket, c.o.k.on, c.str.timeout, c.responseOnTimeout); err != nil {
		return js.Value{}, err
	}
	dump := true
	aborted, err := req.GetProp(k.aborted)
	if err != nil {
		return js.Value{}, err
	}
	if !aborted.ToBoolean() {
		got, err := c.emit(cIncResponse, parser, req, c.str.response, res)
		if err != nil {
			return js.Value{}, err
		}
		dump = !got.ToBoolean()
	}
	if dump {
		if _, err := c.call(cIncDump, parser, res, k.dump); err != nil {
			return js.Value{}, err
		}
	}
	if method.IsString() && method.String() == "HEAD" {
		return r.Number(1), nil
	}
	status, err = res.GetProp(k.statusCode)
	if err != nil {
		return js.Value{}, err
	}
	if isNumber(status, 304) {
		if err := res.SetProp(k.complete, r.Bool(true)); err != nil {
			return js.Value{}, err
		}
		return r.Number(1), nil
	}
	return r.Number(0), nil
}

// informational is parserOnIncomingClient's branch for a 1xx response other than 101: 'continue' for
// a 100, 'information' for all, and the parser restarted.
func (c *clientMod) informational(parser, req, res, status js.Value) (js.Value, error) {
	r, k := c.r, &c.k
	if err := req.SetProp(k.res, c.null); err != nil {
		return js.Value{}, err
	}
	if isNumber(status, 100) {
		if _, err := c.emit(cIncContinue, parser, req, c.str.cont); err != nil {
			return js.Value{}, err
		}
	}
	info, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, p := range []js.PropKey{k.statusCode, k.statusMessage, k.httpVersion, k.httpVersionMajor,
		k.httpVersionMinor, k.headers, k.rawHeaders} {
		v, err := res.GetProp(p)
		if err != nil {
			return js.Value{}, err
		}
		if err := info.SetProp(p, v); err != nil {
			return js.Value{}, err
		}
	}
	if _, err := c.emit(cIncInformation, parser, req, c.str.information, info); err != nil {
		return js.Value{}, err
	}
	return r.Number(1), nil
}

// responseStats is the part of parserOnIncomingClient that tells observers and tracing the response
// came: performance entries, the diagnostics channel and the trace event.
func (c *clientMod) responseStats(parser, req, res js.Value) error {
	r, k := c.r, &c.k
	stats, err := req.GetKey(c.kClientStats)
	if err != nil {
		return err
	}
	if stats.ToBoolean() {
		var observed js.Value
		if err := r.InFrame(c.fr[cIncObserver], parser, func() (err error) {
			observed, err = c.hasObserver.Call(js.Value{}, c.str.http)
			return err
		}); err != nil {
			return err
		}
		if observed.ToBoolean() {
			detail, err := r.NewObject()
			if err != nil {
				return err
			}
			resp, err := r.NewObject()
			if err != nil {
				return err
			}
			for _, p := range []js.PropKey{k.statusCode, k.statusMessage, k.headers} {
				v, err := res.GetProp(p)
				if err != nil {
					return err
				}
				if err := resp.SetProp(p, v); err != nil {
					return err
				}
			}
			if err := detail.SetProp(k.res, resp); err != nil {
				return err
			}
			opts, err := r.NewObject()
			if err != nil {
				return err
			}
			if err := opts.SetProp(k.detail, detail); err != nil {
				return err
			}
			if _, err := c.callIn(cIncStopPerf, parser, c.stopPerf, req, c.kClientStats, opts); err != nil {
				return err
			}
		}
	}
	has, err := c.hasSubscribers(c.finish)
	if err != nil {
		return err
	}
	if has {
		if err := c.publish(cIncFinish, parser, c.finish, []js.PropKey{k.requestKey, k.response}, req, res); err != nil {
			return err
		}
	}
	id, err := req.GetProp(k.traceEventID)
	if err != nil || !id.IsNumber() {
		return err
	}
	if on, err := c.o.ih.traceEnabled(); err != nil || !on {
		return err
	}
	path, err := req.GetProp(k.path)
	if err != nil {
		return err
	}
	status, err := res.GetProp(k.statusCode)
	if err != nil {
		return err
	}
	opts, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := opts.SetProp(k.path, path); err != nil {
		return err
	}
	if err := opts.SetProp(k.statusCode, status); err != nil {
		return err
	}
	_, err = c.callIn(cIncTraceEnd, parser, c.traceEnd, c.str.trace, id, opts)
	return err
}

// responseKeepAlive is responseKeepAlive(req): the socket of a finished exchange made available
// to the agent once the 'end' listeners have run.
func (c *clientMod) responseKeepAlive(req js.Value) error {
	r, k := c.r, &c.k
	socket, err := c.socketOf(req)
	if err != nil {
		return err
	}
	if err := c.debugf("AGENT socket keep-alive"); err != nil {
		return err
	}
	cb, err := req.GetProp(k.timeoutCb)
	if err != nil {
		return err
	}
	if cb.ToBoolean() {
		if _, err := c.call(cKeepSetTimeout, js.Value{}, socket, c.o.k.setTimeout, r.Number(0), cb); err != nil {
			return err
		}
		if err := req.SetProp(k.timeoutCb, c.null); err != nil {
			return err
		}
	}
	rm, err := getStrict(r, socket, k.removeListener)
	if err != nil {
		return err
	}
	for _, s := range []struct {
		site  csite
		event js.Value
		fn    js.Value
	}{
		{cKeepRemoveClose, c.str.close, c.socketCloseListener}, {cKeepRemoveError, c.str.error, c.socketErrorListener},
		{cKeepRemoveData, c.str.data, c.socketOnData}, {cKeepRemoveEnd, c.str.end, c.socketOnEnd},
	} {
		if _, err := c.callFn(s.site, js.Value{}, socket, rm, k.removeListener, s.event, s.fn); err != nil {
			return err
		}
	}
	var asyncID js.Value
	handle, err := c.get(socket, k.handle)
	if err != nil {
		return err
	}
	if handle.ToBoolean() {
		if err := r.InFrame(c.fr[cKeepAsync], js.Value{}, func() (err error) {
			asyncID, err = invoke(r, handle, k.getAsyncID)
			return err
		}); err != nil {
			return err
		}
	}
	nt, err := c.process.GetProp(c.o.k.nextTick)
	if err != nil {
		return err
	}
	if _, err := c.callIn(cKeepScope, js.Value{}, c.defaultTriggerScope, asyncID, nt, c.emitFreeNT, req); err != nil {
		return err
	}
	if err := setProp(r, req, c.o.k.destroyed, r.Bool(true)); err != nil {
		return err
	}
	res, err := req.GetProp(k.res)
	if err != nil || !res.ToBoolean() {
		return err
	}
	return res.SetProp(c.o.k.socket, c.null)
}

// responseOnEndJS is responseOnEnd, the response's 'end' listener: the socket closed, or given back
// to the agent for another request.
func (c *clientMod) responseOnEndJS(call js.FunctionCall) (js.Value, error) {
	r, k := c.r, &c.k
	this := call.This
	req, err := c.get(this, k.req)
	if err != nil {
		return js.Value{}, err
	}
	socket, err := c.socketOf(req)
	if err != nil {
		return js.Value{}, err
	}
	if socket.ToBoolean() {
		cb, err := req.GetProp(k.timeoutCb)
		if err != nil {
			return js.Value{}, err
		}
		if cb.ToBoolean() {
			if err := c.removeListener(cOnEndRemoveCb, this, socket, c.str.timeout, c.emitRequestTimeout); err != nil {
				return js.Value{}, err
			}
		}
		if err := c.removeListener(cOnEndRemove, this, socket, c.str.timeout, c.responseOnTimeout); err != nil {
			return js.Value{}, err
		}
	}
	if err := setProp(r, req, k.ended, r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	ska, err := req.GetProp(k.shouldKeepAliveK)
	if err != nil {
		return js.Value{}, err
	}
	if !ska.ToBoolean() {
		w, err := c.get(socket, k.writableK)
		if err != nil {
			return js.Value{}, err
		}
		if w.ToBoolean() {
			if err := c.debugf("AGENT socket.destroySoon()"); err != nil {
				return js.Value{}, err
			}
			soon, err := socket.GetProp(k.destroySoon)
			if err != nil {
				return js.Value{}, err
			}
			if soon.IsFunction() {
				_, err = c.call(cOnEndDestroySoon, this, socket, k.destroySoon)
			} else {
				_, err = c.call(cOnEndEnd, this, socket, k.end)
			}
			if err != nil {
				return js.Value{}, err
			}
		}
		w, err = c.get(socket, k.writableK)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, c.assert(cOnEndAssert, this, !w.ToBoolean())
	}
	wf, err := c.o.writableFinished(req)
	if err != nil {
		return js.Value{}, err
	}
	if !wf {
		return js.Value{}, nil
	}
	aborted, err := this.GetProp(k.aborted)
	if err != nil || aborted.ToBoolean() {
		return js.Value{}, err
	}
	fin, err := req.GetProp(c.o.k.finished)
	if err != nil {
		return js.Value{}, err
	}
	if err := c.assert(cOnEndAssert2, this, fin.ToBoolean()); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, c.r.InFrame(c.fr[cOnEndKeepAlive], this, func() error { return c.responseKeepAlive(req) })
}

// responseOnTimeoutJS is responseOnTimeout, a socket's 'timeout' listener: the response's 'timeout'.
func (c *clientMod) responseOnTimeoutJS(call js.FunctionCall) (js.Value, error) {
	req, err := call.This.GetProp(c.o.k.httpMessage)
	if err != nil || !req.ToBoolean() {
		return js.Value{}, err
	}
	res, err := req.GetProp(c.k.res)
	if err != nil || !res.ToBoolean() {
		return js.Value{}, err
	}
	return c.emit(cTimeoutEmit, call.This, res, c.str.timeout)
}

// requestOnFinishJS is requestOnFinish, the request's 'finish' listener: a response that came
// before the request was all sent lets the socket go now.
func (c *clientMod) requestOnFinishJS(call js.FunctionCall) (js.Value, error) {
	req := call.This
	ska, err := req.GetProp(c.k.shouldKeepAliveK)
	if err != nil || !ska.ToBoolean() {
		return js.Value{}, err
	}
	ended, err := req.GetProp(c.k.ended)
	if err != nil || !ended.ToBoolean() {
		return js.Value{}, err
	}
	return js.Value{}, c.r.InFrame(c.fr[cFinishedKeep], req, func() error { return c.responseKeepAlive(req) })
}

// emitFreeNTJS is emitFreeNT(req): the request closed, its socket free.
func (c *clientMod) emitFreeNTJS(call js.FunctionCall) (js.Value, error) {
	req := call.Argument(0)
	if err := setProp(c.r, req, c.o.k.closed, c.r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	if _, err := c.emit(cFreeClose, js.Value{}, req, c.str.close); err != nil {
		return js.Value{}, err
	}
	socket, err := c.socketOf(req)
	if err != nil || !socket.ToBoolean() {
		return js.Value{}, err
	}
	return c.emit(cFreeEmit, js.Value{}, socket, c.str.free)
}

// emitRequestTimeoutJS is emitRequestTimeout, a socket's 'timeout' listener: the request's 'timeout'.
func (c *clientMod) emitRequestTimeoutJS(call js.FunctionCall) (js.Value, error) {
	req, err := call.This.GetProp(c.o.k.httpMessage)
	if err != nil || !req.ToBoolean() {
		return js.Value{}, err
	}
	return c.emit(cReqTimeoutEmit, call.This, req, c.str.timeout)
}

// tickOnSocket is tickOnSocket(req, socket): a parser for the response, and the listeners that read
// it from the socket.
func (c *clientMod) tickOnSocket(req, socket js.Value) error {
	r, k := c.r, &c.k
	var parser js.Value
	err := c.r.InFrame(c.fr[cTickAlloc], js.Value{}, func() (err error) {
		parser, err = c.c.fl.alloc.Invoke(c.c.parsers)
		return err
	})
	if err != nil {
		return err
	}
	if _, err := c.o.socketSetJS(js.FunctionCall{This: req, Arguments: []js.Value{socket}}); err != nil {
		return err
	}
	insecure, err := req.GetProp(k.insecureHTTPParser)
	if err != nil {
		return err
	}
	lenient := insecure
	if insecure.IsUndefined() {
		if lenient, err = c.c.isLenientJS(js.FunctionCall{}); err != nil {
			return err
		}
	}
	resource, err := c.resource.NewInstanceWith(c.resourceProto, c.str.resourceType, req)
	if err != nil {
		return err
	}
	maxHeaderSize, err := req.GetProp(k.maxHeaderSize)
	if err != nil {
		return err
	}
	if !maxHeaderSize.ToBoolean() {
		maxHeaderSize = r.Number(0)
	}
	level := c.kLenientNone
	if lenient.ToBoolean() {
		level = c.kLenientAll
	}
	if err := r.InFrame(c.fr[cTickInit], js.Value{}, func() error {
		_, err := invoke(r, parser, k.initialize, c.response, resource, maxHeaderSize, level)
		return err
	}); err != nil {
		return err
	}
	for _, p := range []struct {
		o js.Value
		k js.PropKey
		v js.Value
	}{
		{parser, c.c.k.socket, socket}, {parser, c.c.k.outgoing, req}, {req, k.parser, parser},
		{socket, k.parser, parser}, {socket, c.o.k.httpMessage, req},
	} {
		if err := p.o.SetProp(p.k, p.v); err != nil {
			return err
		}
	}
	count, err := req.GetProp(k.maxHeadersCount)
	if err != nil {
		return err
	}
	if count.IsNumber() {
		n, err := count.ToInt32()
		if err != nil {
			return err
		}
		if err := parser.SetProp(c.c.k.maxHeaderPairs, r.Number(float64(n<<1))); err != nil {
			return err
		}
	}
	join, err := req.GetProp(k.joinDuplicate)
	if err != nil {
		return err
	}
	if err := parser.SetProp(c.c.k.joinDuplicate, join); err != nil {
		return err
	}
	if err := parser.SetProp(c.c.k.onIncoming, c.onIncoming); err != nil {
		return err
	}
	on, err := getStrict(r, socket, c.o.k.on)
	if err != nil {
		return err
	}
	for _, l := range []struct {
		site  csite
		event js.Value
		fn    js.Value
	}{
		{cTickOnError, c.str.error, c.socketErrorListener}, {cTickOnData, c.str.data, c.socketOnData},
		{cTickOnEnd, c.str.end, c.socketOnEnd}, {cTickOnClose, c.str.close, c.socketCloseListener},
		{cTickOnDrain, c.str.drain, c.ondrain},
	} {
		if _, err := c.callFn(l.site, js.Value{}, socket, on, c.o.k.on, l.event, l.fn); err != nil {
			return err
		}
	}
	timeout, err := req.GetProp(k.timeout)
	if err != nil {
		return err
	}
	listen := !timeout.IsUndefined()
	if !listen {
		agent, err := req.GetProp(c.o.k.agent)
		if err != nil {
			return err
		}
		if !agent.IsNullish() {
			opts, err := agent.GetProp(k.options)
			if err != nil {
				return err
			}
			if !opts.IsNullish() {
				t, err := opts.GetProp(k.timeout)
				if err != nil {
					return err
				}
				listen = t.ToBoolean()
			}
		}
	}
	if listen {
		if err := c.r.InFrame(c.fr[cTickListen], js.Value{}, func() error { return c.listenSocketTimeout(req) }); err != nil {
			return err
		}
	}
	_, err = c.emit(cTickEmit, js.Value{}, req, c.str.socket, socket)
	return err
}

// listenSocketTimeout is listenSocketTimeout(req): the request told of its socket's timeouts.
func (c *clientMod) listenSocketTimeout(req js.Value) error {
	cb, err := req.GetProp(c.k.timeoutCb)
	if err != nil || cb.ToBoolean() {
		return err
	}
	if err := req.SetProp(c.k.timeoutCb, c.emitRequestTimeout); err != nil {
		return err
	}
	socket, err := c.socketOf(req)
	if err != nil {
		return err
	}
	if socket.ToBoolean() {
		_, err = c.call(cListenOnce, js.Value{}, socket, c.o.k.once, c.str.timeout, c.emitRequestTimeout)
		return err
	}
	on, err := c.r.NewLentMethod("", 1, func(call js.FunctionCall) (js.Value, error) {
		_, err := c.call(cListenOnce2, call.This, call.Argument(0), c.o.k.once, c.str.timeout, c.emitRequestTimeout)
		return js.Value{}, err
	})
	if err != nil {
		return err
	}
	_, err = c.call(cListenOn, js.Value{}, req, c.o.k.on, c.str.socket, on)
	return err
}

// onSocketNTJS is onSocketNT(req, socket, err): the socket tied to its request, or the request
// closed when it was destroyed or got an error first.
func (c *clientMod) onSocketNTJS(call js.FunctionCall) (js.Value, error) {
	r, k := c.r, &c.k
	req, socket, e := call.Argument(0), call.Argument(1), call.Argument(2)
	destroyed, err := c.get(req, c.o.k.destroyed)
	if err != nil {
		return js.Value{}, err
	}
	if !destroyed.ToBoolean() && !e.ToBoolean() {
		if err := r.InFrame(c.fr[cNTTick], js.Value{}, func() error { return c.tickOnSocket(req, socket) }); err != nil {
			return js.Value{}, err
		}
		_, err := c.call(cNTFlush, js.Value{}, req, k.flush)
		return js.Value{}, err
	}
	if err := setProp(r, req, c.o.k.destroyed, r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	req, e = req.Keep(), e.Keep()
	closeReq := func(e js.Value) error {
		aborted, err := req.GetProp(k.aborted)
		if err != nil {
			return err
		}
		if !aborted.ToBoolean() && !e.ToBoolean() {
			if e, err = c.newErr(cNTNew, js.Value{}, c.connReset, c.str.hangup); err != nil {
				return err
			}
		}
		if e.ToBoolean() {
			if err := c.r.InFrame(c.fr[cNTEmitError], js.Value{}, func() error { return c.emitErrorEvent(req, e) }); err != nil {
				return err
			}
		}
		if err := setProp(r, req, c.o.k.closed, r.Bool(true)); err != nil {
			return err
		}
		_, err = c.emit(cNTClose, js.Value{}, req, c.str.close)
		return err
	}
	storedErr := func() (js.Value, error) {
		if e.ToBoolean() {
			return e, nil
		}
		return req.GetKey(c.kError)
	}
	if socket.ToBoolean() {
		free, err := c.freeOnDestroy(req, socket, e)
		if err != nil {
			return js.Value{}, err
		}
		if free {
			if _, err := c.emit(cNTFree, js.Value{}, socket, c.str.free); err != nil {
				return js.Value{}, err
			}
		} else {
			de, err := storedErr()
			if err != nil {
				return js.Value{}, err
			}
			stream, err := c.call(cNTDestroy, js.Value{}, socket, c.o.k.destroy, de)
			if err != nil {
				return js.Value{}, err
			}
			cb, err := r.NewLentMethod("", 1, func(call js.FunctionCall) (js.Value, error) {
				er := call.Argument(0)
				if !er.IsNullish() {
					code, err := er.GetProp(k.code)
					if err != nil {
						return js.Value{}, err
					}
					if code.IsString() && code.String() == "ERR_STREAM_PREMATURE_CLOSE" {
						er = c.null
					}
				}
				if !er.ToBoolean() {
					er = e
				}
				return js.Value{}, c.r.InFrame(c.fr[cNTFinishedCb], call.This, func() error { return closeReq(er) })
			})
			if err != nil {
				return js.Value{}, err
			}
			_, err = c.callIn(cNTFinished, js.Value{}, c.finished, stream, cb)
			return js.Value{}, err
		}
	}
	de, err := storedErr()
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, c.r.InFrame(c.fr[cNTDestroyNow], js.Value{}, func() error { return closeReq(de) })
}

// freeOnDestroy is onSocketNT's `!err && req.agent && !socket.destroyed`: a destroyed request's socket
// that goes back to its agent unharmed.
func (c *clientMod) freeOnDestroy(req, socket, e js.Value) (bool, error) {
	if e.ToBoolean() {
		return false, nil
	}
	agent, err := req.GetProp(c.o.k.agent)
	if err != nil || !agent.ToBoolean() {
		return false, err
	}
	d, err := socket.GetProp(c.o.k.destroyed)
	return !d.ToBoolean(), err
}
