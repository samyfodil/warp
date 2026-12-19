package http

import (
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// A connection's state is an object whose internal fields hold what node's `state` object and the
// functions it binds to it do: the server, the socket and the parser, the requests and responses in
// flight, and the counters.
const (
	stServer = iota
	stSocket
	stParser
	stIncoming
	stOutgoing
	stOutgoingData
	stRequests
	stKeepAliveSet
	stOnPending
	nState
)

// field is internal field i of state.
func field(state js.Value, i int) js.Value {
	v, _ := state.GetInternalField(i)
	return v
}

// counter is internal field i of state, a number.
func counter(state js.Value, i int) float64 {
	n, _ := state.GetInternalFieldNumber(i)
	return n
}

// functions makes the functions the module binds to a connection or a response, as templates, and
// the ones that are no method of anything.
func (s *serverMod) functions() error {
	r := s.r
	for _, t := range []struct {
		dst    **js.FunctionTemplate
		name   string
		length int
		fn     js.Func
	}{
		{&s.onPending, "bound updateOutgoingData", 1, s.updateOutgoingDataJS},
		{&s.onFinish, "bound resOnFinish", 0, s.resOnFinishJS},
		{&s.onCheck, "bound checkConnections", 0, s.checkConnectionsJS},
	} {
		tmpl, err := r.NewFunctionTemplate(t.name, t.length, t.fn)
		if err != nil {
			return err
		}
		*t.dst = tmpl
	}
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&s.fnData, "bound socketOnData", 1, s.socketOnDataJS},
		{&s.fnEnd, "bound socketOnEnd", 0, s.socketOnEndJS},
		{&s.fnClose, "bound socketOnClose", 0, s.socketOnCloseJS},
		{&s.fnDrain, "bound socketOnDrain", 0, s.socketOnDrainJS},
		{&s.fnIncoming, "bound parserOnIncoming", 2, s.parserOnIncomingJS},
		{&s.fnExecute, "bound onParserExecute", 1, s.onParserExecuteJS},
		{&s.fnParserTimeout, "bound onParserTimeout", 0, s.onParserTimeoutJS},
		{&s.socketOnError, "socketOnError", 1, s.socketOnErrorJS},
		{&s.socketOnTimeout, "socketOnTimeout", 0, s.socketOnTimeoutJS},
		{&s.onSocketResume, "onSocketResume", 0, s.onSocketResumeJS},
		{&s.onSocketPause, "onSocketPause", 0, s.onSocketPauseJS},
		{&s.onServerResponseClose, "onServerResponseClose", 0, s.onServerResponseCloseJS},
		{&s.emitCloseNTFn, "emitCloseNT", 1, s.emitCloseNTJS}, {&s.clearIncomingFn, "clearIncoming", 1, s.clearIncomingJS},
		{&s.connListener, "connectionListener", 1, s.connectionListenerJS},
		{&s.connInternal, "connectionListenerInternal", 2, s.connectionListenerInternalJS},
		{&s.socketSetEncoding, "socketSetEncoding", 0, s.socketSetEncodingJS},
		{&s.setupTracking, "setupConnectionsTracking", 0, s.setupTrackingJS},
		{&s.storeOptionsFn, "storeHTTPOptions", 1, s.storeOptionsJS},
		{&s.preCloseFn, "httpServerPreClose", 1, s.preCloseJS},
		{&s.noop, "noop", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil }},
	} {
		// node's bound functions and its arrow noop own no prototype; its function declarations do.
		var v js.Value
		var err error
		if strings.HasPrefix(f.name, "bound ") || f.name == "noop" {
			v, err = r.NewLentMethod(f.name, f.length, f.fn)
		} else {
			v, err = goutil.LentFunction(r, f.name, f.length, f.fn)
		}
		if err != nil {
			return err
		}
		*f.dst = v.Keep()
	}
	for i, w := range []struct {
		key             js.PropKey
		call, unconsume ssite
	}{
		{s.om.k.on, ssWrapOn, ssWrapOnUnconsume},
		{s.k.addListener, ssWrapAdd, ssWrapAddUnconsume},
		{s.k.prependListener, ssWrapPrepend, ssWrapPrependUnconsume},
	} {
		v, err := r.NewLentMethod("socketListenerWrap", 2, s.listenerWrapper(w.key, w.call, w.unconsume))
		if err != nil {
			return err
		}
		s.listenerWrap[i] = v.Keep()
	}
	return s.buffers()
}

// buffers makes the canned error responses.
func (s *serverMod) buffers() error {
	for _, b := range []struct {
		dst  *js.Value
		code string
	}{
		{&s.badRequest, "400 Bad Request"}, {&s.requestTimeout, "408 Request Timeout"},
		{&s.headerTooLarge, "431 Request Header Fields Too Large"},
		{&s.extensionsTooLarge, "413 Payload Too Large"},
	} {
		v, err := s.bufferFrom("HTTP/1.1 " + b.code + "\r\nConnection: close\r\n\r\n")
		if err != nil {
			return err
		}
		*b.dst = v.Keep()
	}
	return nil
}

// newState makes the state of a connection.
func (s *serverMod) newState(server, socket, parser js.Value) (js.Value, error) {
	r := s.r
	state, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := state.SetInternalFieldCount(nState); err != nil {
		return js.Value{}, err
	}
	incoming, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	outgoing, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	for i, v := range []js.Value{server, socket, parser, incoming, outgoing, r.Number(0), r.Number(0), r.Number(0)} {
		if err := state.SetInternalField(i, v); err != nil {
			return js.Value{}, err
		}
	}
	return state, nil
}

// bound is a function of t bound to state.
func (s *serverMod) bound(t *js.FunctionTemplate, state js.Value) (js.Value, error) {
	return t.New(state)
}

// connectionListenerJS is connectionListener(socket), the server's 'connection' listener: the
// connection set up in an async scope of the socket.
func (s *serverMod) connectionListenerJS(c js.FunctionCall) (js.Value, error) {
	this, socket := c.This, c.Argument(0)
	id, err := s.callFn(ssConnID, this, s.getOrSetAsyncID, socket)
	if err != nil {
		return js.Value{}, err
	}
	return s.callFn(ssConnScope, this, s.scopeID, id, s.connInternal, this, socket)
}

// connectionListenerInternalJS is connectionListenerInternal(server, socket): the socket and a
// parser from the pool set up to serve requests.
func (s *serverMod) connectionListenerInternalJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, s.r.InFrame(s.fr[ssConnDebug], js.Value{}, func() error {
		return s.setupConnection(c.Argument(0), c.Argument(1))
	})
}

func (s *serverMod) setupConnection(server, socket js.Value) error {
	r, cm := s.r, s.cm
	if err := s.debug("SERVER new http connection"); err != nil {
		return err
	}
	if err := setProp(r, socket, s.k.server, server); err != nil {
		return err
	}
	timeout, err := getStrict(r, server, s.k.timeout)
	if err != nil {
		return err
	}
	if timeout.ToBoolean() {
		set, err := socket.GetProp(s.k.setTimeout)
		if err != nil {
			return err
		}
		if set.IsFunction() {
			r.MoveFrame(s.fr[ssConnTimeout])
			if _, err := set.Call(socket, timeout); err != nil {
				return err
			}
		}
	}
	r.MoveFrame(s.fr[ssConnOnTimeout])
	if _, err := s.om.callOwnHere(s.sockOn, socket, s.str.timeout, s.socketOnTimeout); err != nil {
		return err
	}
	r.MoveFrame(s.fr[ssConnAlloc])
	parser, err := cm.fl.alloc.Invoke(cm.parsers)
	if err != nil {
		return err
	}
	insecure, err := server.GetProp(s.k.insecureHTTPParser)
	if err != nil {
		return err
	}
	if insecure.IsUndefined() {
		r.MoveFrame(s.fr[ssConnLenient])
		if insecure, err = cm.isLenientJS(js.FunctionCall{}); err != nil {
			return err
		}
	}
	resource, err := s.asyncResourceOf(socket)
	if err != nil {
		return err
	}
	maxHeaderSize, err := server.GetProp(s.k.maxHeaderSize)
	if err != nil {
		return err
	}
	if !maxHeaderSize.ToBoolean() {
		maxHeaderSize = r.Number(0)
	}
	lenient := r.Number(0)
	if insecure.ToBoolean() {
		lenient = r.Number(lenientAll)
	}
	conns, err := server.GetKey(s.kConnections)
	if err != nil {
		return err
	}
	r.MoveFrame(s.fr[ssConnInit])
	if _, err := invoke(r, parser, s.k.initialize, s.parserRequest, resource, maxHeaderSize, lenient, conns); err != nil {
		return err
	}
	if err := setProp(r, parser, cm.k.socket, socket); err != nil {
		return err
	}
	if err := socket.SetProp(cm.k.parser, parser); err != nil {
		return err
	}
	count, err := server.GetProp(s.k.maxHeadersCount)
	if err != nil {
		return err
	}
	if count.IsNumber() {
		n, err := count.ToInt32()
		if err != nil {
			return err
		}
		if err := parser.SetProp(cm.k.maxHeaderPairs, r.Number(float64(n<<1))); err != nil {
			return err
		}
	}
	state, err := s.newState(server, socket, parser)
	if err != nil {
		return err
	}
	if err := socket.SetPrivate(s.kState, state); err != nil {
		return err
	}
	if pending, err := s.bound(s.onPending, state); err != nil {
		return err
	} else if err := state.SetInternalField(stOnPending, pending); err != nil {
		return err
	}
	for _, l := range []struct {
		event js.Value
		fn    js.Value
		site  ssite
	}{
		{s.str.data, s.fnData, ssConnOnData}, {s.str.error, s.socketOnError, ssConnOnError},
		{s.str.end, s.fnEnd, ssConnOnEnd}, {s.str.close, s.fnClose, ssConnOnClose},
		{s.str.drain, s.fnDrain, ssConnOnDrain},
	} {
		r.MoveFrame(s.fr[l.site])
		if _, err := s.om.callOwnHere(s.sockOn, socket, l.event, l.fn); err != nil {
			return err
		}
	}
	if err := parser.SetProp(cm.k.onIncoming, s.fnIncoming); err != nil {
		return err
	}
	for _, l := range []struct {
		event js.Value
		fn    js.Value
		site  ssite
	}{{s.str.resume, s.onSocketResume, ssConnOnResume}, {s.str.pause, s.onSocketPause, ssConnOnPause}} {
		r.MoveFrame(s.fr[l.site])
		if _, err := s.om.callOwnHere(s.sockOn, socket, l.event, l.fn); err != nil {
			return err
		}
	}
	for i, k := range []js.PropKey{s.om.k.on, s.k.addListener, s.k.prependListener} {
		if err := socket.SetProp(k, s.listenerWrap[i]); err != nil {
			return err
		}
	}
	if err := socket.SetProp(s.k.setEncoding, s.socketSetEncoding); err != nil {
		return err
	}
	handle, err := socket.GetProp(s.k.handle)
	if err != nil {
		return err
	}
	if !handle.IsNullish() {
		stream, err := handle.GetProp(s.k.isStreamBase)
		if err != nil {
			return err
		}
		consumed, err := handle.GetProp(s.k.consumed)
		if err != nil {
			return err
		}
		if stream.ToBoolean() && !consumed.ToBoolean() {
			if err := parser.SetProp(cm.k.consumed, r.Bool(true)); err != nil {
				return err
			}
			if err := handle.SetProp(s.k.consumed, r.Bool(true)); err != nil {
				return err
			}
			r.MoveFrame(s.fr[ssConnConsume])
			if _, err := invoke(r, parser, s.k.consume, handle); err != nil {
				return err
			}
		}
	}
	if err := parser.SetIndex(kOnExecute, s.fnExecute); err != nil {
		return err
	}
	if err := parser.SetIndex(kOnTimeout, s.fnParserTimeout); err != nil {
		return err
	}
	return socket.SetProp(s.k.paused, r.Bool(false))
}

// asyncResource is new HTTPServerAsyncResource('HTTPINCOMINGMESSAGE', socket).
func (s *serverMod) asyncResourceOf(socket js.Value) (js.Value, error) {
	return s.asyncTemplate.NewInstanceWith(s.asyncProto, s.str.httpIncoming, socket)
}

// socketSetEncodingJS is socketSetEncoding(): a server's socket is not to be given an encoding.
func (s *serverMod) socketSetEncodingJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, s.throw(ssSetEncoding, c.This, s.errSocketEncoding)
}

// listenerWrapper is generateSocketListenerWrapper(name): the on, addListener or prependListener a
// consumed socket has, which hands the socket's data back to the stream once it has a listener for it.
// callSite and unconsumeSite are its calls, in the frame of the socket's method key.
func (s *serverMod) listenerWrapper(key js.PropKey, callSite, unconsumeSite ssite) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		r, this, ev := s.r, c.This, c.Argument(0)
		f, err := s.netSocketProto.GetProp(key)
		if err != nil {
			return js.Value{}, err
		}
		var res js.Value
		err = s.in(callSite, this, func() (err error) {
			res, err = callMethod(r, f, this, "call", ev, c.Argument(1))
			return err
		})
		if err != nil {
			return js.Value{}, err
		}
		parser, err := getStrict(r, this, s.cm.k.parser)
		if err != nil {
			return js.Value{}, err
		}
		if !parser.ToBoolean() {
			for _, k := range []js.PropKey{s.om.k.on, s.k.addListener, s.k.prependListener} {
				orig, err := s.netSocketProto.GetProp(k)
				if err != nil {
					return js.Value{}, err
				}
				if err := this.SetProp(k, orig); err != nil {
					return js.Value{}, err
				}
			}
			return res, nil
		}
		if isString(ev, "data") || isString(ev, "readable") {
			if err := s.in(unconsumeSite, this, func() error { return s.unconsume(parser, this) }); err != nil {
				return js.Value{}, err
			}
		}
		return res, nil
	}
}

// unconsume is unconsume(parser, socket): the parser no longer reads the socket's handle.
func (s *serverMod) unconsume(parser, socket js.Value) error {
	r := s.r
	handle, err := getStrict(r, socket, s.k.handle)
	if err != nil || !handle.ToBoolean() {
		return err
	}
	consumed, err := parser.GetProp(s.cm.k.consumed)
	if err != nil {
		return err
	}
	if consumed.ToBoolean() {
		if _, err := s.call(ssUnconsume, js.Value{}, parser, s.cm.k.unconsume); err != nil {
			return err
		}
	}
	if err := parser.SetProp(s.cm.k.consumed, r.Bool(false)); err != nil {
		return err
	}
	if _, err := s.call(ssUnconsumePause, js.Value{}, socket, s.k.removeListener, s.str.pause, s.onSocketPause); err != nil {
		return err
	}
	_, err = s.call(ssUnconsumeResume, js.Value{}, socket, s.k.removeListener, s.str.resume, s.onSocketResume)
	return err
}

// onSocketResumeJS is onSocketResume(): the socket's handle reading again, unless it is paused.
func (s *serverMod) onSocketResumeJS(c js.FunctionCall) (js.Value, error) {
	r, this := s.r, c.This
	paused, err := getStrict(r, this, s.k.paused)
	if err != nil {
		return js.Value{}, err
	}
	if paused.ToBoolean() {
		_, err := s.call(ssResumePause, this, this, s.k.pause)
		return js.Value{}, err
	}
	handle, err := this.GetProp(s.k.handle)
	if err != nil || !handle.ToBoolean() {
		return js.Value{}, err
	}
	reading, err := handle.GetProp(s.k.reading)
	if err != nil || reading.ToBoolean() {
		return js.Value{}, err
	}
	if err := handle.SetProp(s.k.reading, r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	_, err = s.call(ssResumeStart, this, handle, s.k.readStart)
	return js.Value{}, err
}

// onSocketPauseJS is onSocketPause(): the socket's handle no longer reading.
func (s *serverMod) onSocketPauseJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	handle, err := getStrict(s.r, this, s.k.handle)
	if err != nil || handle.IsNullish() {
		return js.Value{}, err
	}
	reading, err := handle.GetProp(s.k.reading)
	if err != nil || !reading.ToBoolean() {
		return js.Value{}, err
	}
	if err := handle.SetProp(s.k.reading, s.r.Bool(false)); err != nil {
		return js.Value{}, err
	}
	_, err = s.call(ssPauseStop, this, handle, s.k.readStop)
	return js.Value{}, err
}

// checkConnectionsJS is checkConnections(), bound to the server: the connections past their headers'
// or request's timeout answered with a 408.
func (s *serverMod) checkConnectionsJS(c js.FunctionCall) (js.Value, error) {
	this := c.Data
	return js.Value{}, s.in(ssCheckExpired, this, func() error { return s.checkConnections(this) })
}

func (s *serverMod) checkConnections(this js.Value) error {
	r := s.r
	ht, err := getStrict(r, this, s.k.headersTimeout)
	if err != nil {
		return err
	}
	if isNumber(ht, 0) {
		rt, err := this.GetProp(s.k.requestTimeout)
		if err != nil || isNumber(rt, 0) {
			return err
		}
	}
	conns, err := this.GetKey(s.kConnections)
	if err != nil {
		return err
	}
	rt, err := this.GetProp(s.k.requestTimeout)
	if err != nil {
		return err
	}
	expired, err := invoke(r, conns, s.k.expired, ht, rt)
	if err != nil {
		return err
	}
	n, err := getStrict(r, expired, s.k.length)
	if err != nil {
		return err
	}
	count, err := number(n)
	if err != nil {
		return err
	}
	for i := int64(0); i < int64(count); i++ {
		conn, err := expired.GetIndex(i)
		if err != nil {
			return err
		}
		socket, err := getStrict(r, conn, s.k.socket)
		if err != nil {
			return err
		}
		if socket.ToBoolean() {
			r.MoveFrame(s.fr[ssCheckTimeout])
			if err := s.onRequestTimeout(this, socket); err != nil {
				return err
			}
		}
	}
	return nil
}

// onRequestTimeout is onRequestTimeout(socket): the socket's error, ERR_HTTP_REQUEST_TIMEOUT.
func (s *serverMod) onRequestTimeout(this, socket js.Value) error {
	return s.r.InFrame(s.fr[ssTimeoutNew], js.Value{}, func() error {
		e, err := s.r.New(s.errRequestTimeout)
		if err != nil {
			return err
		}
		s.r.MoveFrame(s.fr[ssTimeoutError])
		_, err = s.socketOnErrorWith(socket, e)
		return err
	})
}

// socketState is the state of the connection of socket, its private value.
func (s *serverMod) socketState(socket js.Value) js.Value {
	state, _ := socket.GetPrivate(s.kState)
	return state
}

// parserState is the state of the connection parser serves, through its socket.
func (s *serverMod) parserState(parser js.Value) js.Value {
	socket, _ := parser.GetProp(s.cm.k.socket)
	if !socket.IsObject() {
		return js.Value{}
	}
	return s.socketState(socket)
}
