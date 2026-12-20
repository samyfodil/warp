package http

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/events"
	"github.com/samyfodil/warp/nodejs/stream"
)

// parserOnIncomingJS is parserOnIncoming(req, keepAlive), bound to the connection: called when the
// headers of a message have been read, it makes the response, hands both to the server and answers
// the parser: 0 to read the body, 2 to leave it.
func (s *serverMod) parserOnIncomingJS(c js.FunctionCall) (ret js.Value, err error) {
	state, req, keepAlive := s.parserState(c.This), c.Argument(0), c.Argument(1)
	if !state.IsObject() {
		return js.Value{}, nil
	}
	err = s.r.InFrame(s.fr[ssIncReset], js.Value{}, func() (err error) {
		ret, err = s.parserOnIncoming(state, req, keepAlive)
		return err
	})
	return ret, err
}

func (s *serverMod) parserOnIncoming(state, req, keepAlive js.Value) (js.Value, error) {
	r := s.r
	server, socket := field(state, stServer), field(state, stSocket)
	if err := s.resetSocketTimeout(server, socket, state); err != nil {
		return js.Value{}, err
	}
	upgrade, err := getStrict(r, req, s.k.upgrade)
	if err != nil {
		return js.Value{}, err
	}
	if upgrade.ToBoolean() {
		method, err := req.GetProp(s.k.method)
		if err != nil {
			return js.Value{}, err
		}
		up := isString(method, "CONNECT")
		if !up {
			if up, err = s.listened(ssIncUpgradeCount, server, s.str.upgrade); err != nil {
				return js.Value{}, err
			}
		}
		if err := req.SetProp(s.k.upgrade, r.Bool(up)); err != nil {
			return js.Value{}, err
		}
		if up {
			return r.Number(2), nil
		}
	}
	if err := field(state, stIncoming).Push(req); err != nil {
		return js.Value{}, err
	}
	paused, err := getStrict(r, socket, s.k.paused)
	if err != nil {
		return js.Value{}, err
	}
	var hwm js.Value
	read := false
	if !paused.ToBoolean() {
		ws, err := socket.GetProp(s.k.writableState)
		if err != nil {
			return js.Value{}, err
		}
		need, err := getStrict(r, ws, s.k.needDrain)
		if err != nil {
			return js.Value{}, err
		}
		pause := need.ToBoolean()
		if !pause {
			mark, err := socket.GetProp(s.k.writableHighWaterMark)
			if err != nil {
				return js.Value{}, err
			}
			hwm, read = mark, true
			m, err := mark.ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			pause = counter(state, stOutgoingData) >= m
		}
		if pause {
			if err := socket.SetProp(s.k.paused, r.Bool(true)); err != nil {
				return js.Value{}, err
			}
			r.MoveFrame(s.fr[ssIncPause])
			if _, err := invoke(r, socket, s.k.pause); err != nil {
				return js.Value{}, err
			}
		}
	}
	if !read {
		if hwm, err = getStrict(r, socket, s.k.writableHighWaterMark); err != nil {
			return js.Value{}, err
		}
	}
	res, err := s.newResponse(server, state, req, keepAlive, hwm)
	if err != nil {
		return js.Value{}, err
	}
	subs, err := s.subscribed(s.requestStart)
	if err != nil {
		return js.Value{}, err
	}
	if subs {
		msg, err := s.object("request", req, "response", res, "socket", socket, "server", server)
		if err != nil {
			return js.Value{}, err
		}
		r.MoveFrame(s.fr[ssIncPublish])
		if _, err := invoke(r, s.requestStart, s.k.publish, msg); err != nil {
			return js.Value{}, err
		}
	}
	pending, err := socket.GetProp(s.om.k.httpMessage)
	if err != nil {
		return js.Value{}, err
	}
	if pending.ToBoolean() {
		if err := field(state, stOutgoing).Push(res); err != nil {
			return js.Value{}, err
		}
	} else {
		r.MoveFrame(s.fr[ssIncAssign])
		if _, err := s.assign.Invoke(res, socket); err != nil {
			return js.Value{}, err
		}
	}
	data, err := r.NewArray(req, res, socket, state, server)
	if err != nil {
		return js.Value{}, err
	}
	onFinish, err := s.onFinish.New(data)
	if err != nil {
		return js.Value{}, err
	}
	r.MoveFrame(s.fr[ssIncFinish])
	if _, err := s.addListener(res, s.str.finish, onFinish); err != nil {
		return js.Value{}, err
	}
	major, err := req.GetProp(s.k.httpVersionMajor)
	if err != nil {
		return js.Value{}, err
	}
	handled := false
	if isNumber(major, 1) {
		minor, err := req.GetProp(s.k.httpVersionMinor)
		if err != nil {
			return js.Value{}, err
		}
		if isNumber(minor, 1) {
			if handled, err = s.http11(server, socket, state, req, res); err != nil {
				return js.Value{}, err
			}
		}
	}
	if !handled {
		r.MoveFrame(s.fr[ssIncRequest])
		if _, err := s.ee.Emit(server, s.str.request, req, res); err != nil {
			return js.Value{}, err
		}
	}
	return r.Number(0), nil
}

// addListener is emitter.on(event, fn), with the Go body of EventEmitter's when that is the method.
func (s *serverMod) addListener(emitter, event, fn js.Value) (js.Value, error) {
	if emitter.IsNullish() {
		return js.Value{}, throwRead(s.r, emitter, "on")
	}
	return s.eeOn.Invoke(emitter, event, fn)
}

// http11 is the part of parserOnIncoming for an HTTP/1.1 request: the Host header required, the
// limit of requests per socket and Expect handled. It reports whether it handled the request, a
// missing Host answered with 400 included (the response then is null here).
func (s *serverMod) http11(server, socket, state, req, res js.Value) (bool, error) {
	r := s.r
	require, err := server.GetProp(s.k.requireHostHeader)
	if err != nil {
		return false, err
	}
	headers, err := getStrict(r, req, s.k.headers)
	if err != nil {
		return false, err
	}
	if require.ToBoolean() {
		host, err := getStrict(r, headers, s.k.host)
		if err != nil {
			return false, err
		}
		if host.IsUndefined() {
			conn, err := r.NewArray(s.str.connectionHeader, s.str.closeValue)
			if err != nil {
				return false, err
			}
			r.MoveFrame(s.fr[ssIncHost400])
			if _, err := invoke(r, res, s.k.writeHead, r.Number(400), conn); err != nil {
				return false, err
			}
			r.MoveFrame(s.fr[ssIncHostEnd])
			if _, err := invoke(r, res, s.k.end); err != nil {
				return false, err
			}
			return true, nil
		}
	}
	limit, err := server.GetProp(s.k.maxRequestsPerSocket)
	if err != nil {
		return false, err
	}
	limited := false
	if limit.IsNumber() {
		f, err := limit.ToNumber()
		if err != nil {
			return false, err
		}
		limited = f > 0
	}
	if limited {
		count := counter(state, stRequests) + 1
		if err := state.SetInternalFieldNumber(stRequests, count); err != nil {
			return false, err
		}
		max, err := limit.ToNumber()
		if err != nil {
			return false, err
		}
		if err := res.SetProp(s.om.k.maxReached, r.Bool(max <= count)); err != nil {
			return false, err
		}
		if max < count {
			r.MoveFrame(s.fr[ssIncDrop])
			if _, err := s.ee.Emit(server, s.str.dropRequest, req, socket); err != nil {
				return false, err
			}
			r.MoveFrame(s.fr[ssIncDrop503])
			if _, err := invoke(r, res, s.k.writeHead, r.Number(503)); err != nil {
				return false, err
			}
			r.MoveFrame(s.fr[ssIncDropEnd])
			_, err := invoke(r, res, s.k.end)
			return true, err
		}
	}
	expect, err := getStrict(r, headers, s.k.expect)
	if err != nil || expect.IsUndefined() {
		return false, err
	}
	cont, err := hasWord(expect, "100-continue")
	if err != nil {
		return false, err
	}
	if cont {
		if err := res.SetProp(s.k.expectContinue, r.Bool(true)); err != nil {
			return false, err
		}
		listened, err := s.listened(ssIncCount, server, s.str.checkContinue)
		if err != nil {
			return false, err
		}
		if listened {
			r.MoveFrame(s.fr[ssIncCheckContinue])
			_, err := s.ee.Emit(server, s.str.checkContinue, req, res)
			return true, err
		}
		r.MoveFrame(s.fr[ssIncContinue])
		if _, err := invoke(r, res, s.k.writeContinue); err != nil {
			return false, err
		}
		r.MoveFrame(s.fr[ssIncRequestContinue])
		_, err = s.ee.Emit(server, s.str.request, req, res)
		return true, err
	}
	listened, err := s.listened(ssIncCountExp, server, s.str.checkExpectation)
	if err != nil {
		return false, err
	}
	if listened {
		r.MoveFrame(s.fr[ssIncCheckExpectation])
		_, err := s.ee.Emit(server, s.str.checkExpectation, req, res)
		return true, err
	}
	r.MoveFrame(s.fr[ssIncExpect417])
	if _, err := invoke(r, res, s.k.writeHead, r.Number(417)); err != nil {
		return false, err
	}
	r.MoveFrame(s.fr[ssIncExpectEnd])
	_, err = invoke(r, res, s.k.end)
	return true, err
}

// newResponse is `new server[kServerResponse](req, { highWaterMark: socket.writableHighWaterMark,
// rejectNonStandardBodyWrites: server.rejectNonStandardBodyWrites })` and the fields parserOnIncoming
// gives the response. A ServerResponse that is the module's own is born from the template with every
// field in place.
func (s *serverMod) newResponse(server, state, req, keepAlive, hwm js.Value) (js.Value, error) {
	r := s.r
	ctor, err := server.GetKey(s.kServerResponse)
	if err != nil {
		return js.Value{}, err
	}
	reject, err := server.GetProp(s.k.rejectNonStandard)
	if err != nil {
		return js.Value{}, err
	}
	pending := field(state, stOnPending)
	own := ctor.StrictEquals(s.ctor)
	if own {
		proto, err := ctor.GetProp(s.k.prototype)
		if err != nil {
			return js.Value{}, err
		}
		own = proto.StrictEquals(s.proto)
	}
	if own {
		if res, ok, err := s.born(server, req, hwm, reject, keepAlive, pending); ok || err != nil {
			return res, err
		}
	}
	options, err := s.object("highWaterMark", hwm, "rejectNonStandardBodyWrites", reject)
	if err != nil {
		return js.Value{}, err
	}
	var res js.Value
	r.MoveFrame(s.fr[ssIncNew])
	if res, err = r.New(ctor, req, options); err != nil {
		return js.Value{}, err
	}
	serverProp := func(k, from js.PropKey) error {
		v, err := server.GetProp(from)
		if err != nil {
			return err
		}
		return setProp(r, res, k, v)
	}
	if err := serverProp(s.om.k.keepAliveTimeout, s.k.keepAliveTimeout); err != nil {
		return js.Value{}, err
	}
	if err := serverProp(s.om.k.maxRequestsPerSocket, s.k.maxRequestsPerSocket); err != nil {
		return js.Value{}, err
	}
	if err := setProp(r, res, s.om.k.onPendingData, pending); err != nil {
		return js.Value{}, err
	}
	if err := setProp(r, res, s.om.k.shouldKeepAlive, keepAlive); err != nil {
		return js.Value{}, err
	}
	unique, err := server.GetKey(s.kUniqueHeaders)
	if err != nil {
		return js.Value{}, err
	}
	return res, setKey(r, res, s.kUniqueHeaders, unique)
}

// born makes the response of ServerResponse(req, options) from the template, its fields, the ones
// parserOnIncoming sets after it included, in their places. It is not for a response something is
// to observe: an observer of the 'http' performance entries, the trace, a subscriber to
// 'http.server.response.created' see the fields node adds after the constructor added later, and
// get ok false, as does a response whose EventEmitter.init is not events' own (domain's).
func (s *serverMod) born(server, req, hwm, reject, keepAlive, pending js.Value) (js.Value, bool, error) {
	r := s.r
	if !events.OwnInit(r) {
		return js.Value{}, false, nil
	}
	subs, err := s.subscribed(s.responseCreated)
	if err != nil || subs {
		return js.Value{}, false, err
	}
	obs, err := s.observed()
	if err != nil || obs {
		return js.Value{}, false, err
	}
	if on, err := s.om.ih.traceEnabled(); err != nil || on {
		return js.Value{}, false, err
	}
	timeout, err := server.GetProp(s.k.keepAliveTimeout)
	if err != nil {
		return js.Value{}, false, err
	}
	maxRequests, err := server.GetProp(s.k.maxRequestsPerSocket)
	if err != nil {
		return js.Value{}, false, err
	}
	unique, err := server.GetKey(s.kUniqueHeaders)
	if err != nil {
		return js.Value{}, false, err
	}
	method, err := getStrict(r, req, s.k.method)
	if err != nil {
		return js.Value{}, false, err
	}
	if hwm.IsNullish() {
		hwm = r.Number(stream.DefaultHighWaterMark(r, false))
	}
	if reject.IsNullish() {
		reject = r.Bool(false)
	}
	outputData, err := r.NewArray()
	if err != nil {
		return js.Value{}, false, err
	}
	chunked, err := r.NewArray()
	if err != nil {
		return js.Value{}, false, err
	}
	values := s.om.values(s.values[:0], outputData, chunked, hwm, reject)
	if err := s.emitterValues(values); err != nil {
		return js.Value{}, false, err
	}
	values = append(values, req, r.Bool(false), r.Bool(false), maxRequests, unique)
	values[fieldSendDate] = r.Bool(true)
	values[fieldShouldKeepAlive] = keepAlive
	values[fieldKeepAliveTO] = timeout
	values[fieldOnPendingData] = pending
	if isString(method, "HEAD") {
		values[fieldHasBody] = r.Bool(false)
	}
	old, err := s.before11(req)
	if err != nil {
		return js.Value{}, false, err
	}
	if old {
		has, err := s.chunkedTE(req)
		if err != nil {
			return js.Value{}, false, err
		}
		values[fieldUseChunked] = r.Bool(has)
	}
	this, err := r.NewObjectWithPrototype(s.proto)
	if err != nil {
		return js.Value{}, false, err
	}
	return this, true, s.om.configure(this, s.responseFast, s.fastFields, values, true)
}

// clearIncomingJS is clearIncoming(req), also the 'end' listener of a request still being read:
// the parser's hold on the request dropped once it has ended.
func (s *serverMod) clearIncomingJS(c js.FunctionCall) (js.Value, error) {
	req := c.Argument(0)
	if !req.ToBoolean() {
		req = c.This
	}
	return js.Value{}, s.clearIncoming(c.This, req)
}

// clearIncoming is clearIncoming(req) called with this as its receiver.
func (s *serverMod) clearIncoming(this, req js.Value) error {
	r := s.r
	socket, err := getStrict(r, req, s.cm.k.socket)
	if err != nil || socket.IsNullish() {
		return err
	}
	parser, err := socket.GetProp(s.cm.k.parser)
	if err != nil || !parser.ToBoolean() {
		return err
	}
	incoming, err := parser.GetProp(s.cm.k.incoming)
	if err != nil || !incoming.StrictEquals(req) {
		return err
	}
	ended, err := req.GetProp(s.k.readableEnded)
	if err != nil {
		return err
	}
	if ended.ToBoolean() {
		return parser.SetProp(s.cm.k.incoming, s.om.null)
	}
	_, err = s.call(ssClearEnd, this, req, s.om.k.on, s.str.end, s.clearIncomingFn)
	return err
}

// resOnFinishJS is resOnFinish(), bound to a request, its response, the socket, the connection's state
// and the server: the 'finish' listener of the response.
func (s *serverMod) resOnFinishJS(c js.FunctionCall) (js.Value, error) {
	var a [5]js.Value
	for i := range a {
		v, err := c.Data.GetIndex(int64(i))
		if err != nil {
			return js.Value{}, err
		}
		a[i] = v
	}
	return js.Value{}, s.r.InFrame(s.fr[ssFinishPublish], js.Value{}, func() error {
		return s.resOnFinish(a[0], a[1], a[2], a[3], a[4])
	})
}

func (s *serverMod) resOnFinish(req, res, socket, state, server js.Value) error {
	r, k := s.r, &s.om.k
	subs, err := s.subscribed(s.responseFinish)
	if err != nil {
		return err
	}
	if subs {
		msg, err := s.object("request", req, "response", res, "socket", socket, "server", server)
		if err != nil {
			return err
		}
		if _, err := invoke(r, s.responseFinish, s.k.publish, msg); err != nil {
			return err
		}
	}
	incoming := field(state, stIncoming)
	n, err := getStrict(r, incoming, s.k.length)
	if err != nil {
		return err
	}
	ok := isNumber(n, 0)
	if !ok {
		first, err := incoming.GetIndex(0)
		if err != nil {
			return err
		}
		ok = first.StrictEquals(req)
	}
	r.MoveFrame(s.fr[ssFinishAssert])
	if err := s.assertHere(ok); err != nil {
		return err
	}
	r.MoveFrame(s.fr[ssFinishShift])
	if _, err := incoming.Shift(); err != nil {
		return err
	}
	consuming, err := getStrict(r, req, s.k.consuming)
	if err != nil {
		return err
	}
	if !consuming.ToBoolean() {
		rs, err := getStrict(r, req, s.k.readableState)
		if err != nil {
			return err
		}
		resume, err := getStrict(r, rs, s.k.resumeScheduled)
		if err != nil {
			return err
		}
		if !resume.ToBoolean() {
			r.MoveFrame(s.fr[ssFinishDump])
			if _, err := invoke(r, req, s.k.dump); err != nil {
				return err
			}
		}
	}
	r.MoveFrame(s.fr[ssFinishDetach])
	if _, err := s.detach.Invoke(res, socket); err != nil {
		return err
	}
	r.MoveFrame(s.fr[ssFinishClear])
	if err := s.clearIncoming(js.Value{}, req); err != nil {
		return err
	}
	r.MoveFrame(s.fr[ssFinishTick])
	if err := s.om.nextTick(s.emitCloseNTFn, res); err != nil {
		return err
	}
	last, err := getStrict(r, res, k.last)
	if err != nil {
		return err
	}
	if last.ToBoolean() {
		destroySoon, err := getStrict(r, socket, s.k.destroySoon)
		if err != nil {
			return err
		}
		if destroySoon.IsFunction() {
			r.MoveFrame(s.fr[ssFinishDestroySoon])
			_, err = destroySoon.Call(socket)
			return err
		}
		r.MoveFrame(s.fr[ssFinishSocketEnd])
		_, err = invoke(r, socket, s.k.end)
		return err
	}
	outgoing := field(state, stOutgoing)
	n, err = getStrict(r, outgoing, s.k.length)
	if err != nil {
		return err
	}
	if isNumber(n, 0) {
		timeout, err := getStrict(r, server, s.k.keepAliveTimeout)
		if err != nil || !timeout.ToBoolean() {
			return err
		}
		set, err := getStrict(r, socket, s.k.setTimeout)
		if err != nil || !set.IsFunction() {
			return err
		}
		t, err := s.om.add(timeout, r.Number(keepAliveTimeoutBuffer))
		if err != nil {
			return err
		}
		r.MoveFrame(s.fr[ssFinishSetTimeout])
		if _, err := set.Call(socket, t); err != nil {
			return err
		}
		return state.SetInternalFieldNumber(stKeepAliveSet, 1)
	}
	r.MoveFrame(s.fr[ssFinishNext])
	m, err := outgoing.Shift()
	if err != nil || !m.ToBoolean() {
		return err
	}
	r.MoveFrame(s.fr[ssFinishAssign])
	_, err = invoke(r, m, s.k.assignSocket, socket)
	return err
}
