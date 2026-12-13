package http

import (
	"github.com/samyfodil/warp/js"
)

// keepAliveTimeoutBuffer is HTTP_SERVER_KEEP_ALIVE_TIMEOUT_BUFFER.
const keepAliveTimeoutBuffer = 1000

// socketOnTimeoutJS is socketOnTimeout(), the socket's 'timeout' listener: the request, the response
// and the server told, the socket destroyed when none of them handles it.
func (s *serverMod) socketOnTimeoutJS(c js.FunctionCall) (js.Value, error) {
	r, this := s.r, c.This
	parser, err := getStrict(r, this, s.cm.k.parser)
	if err != nil {
		return js.Value{}, err
	}
	var req js.Value
	if !parser.IsNullish() {
		if req, err = parser.GetProp(s.cm.k.incoming); err != nil {
			return js.Value{}, err
		}
	}
	reqTimeout := false
	if req.ToBoolean() {
		complete, err := req.GetProp(s.k.complete)
		if err != nil {
			return js.Value{}, err
		}
		if !complete.ToBoolean() {
			v, err := s.emit(ssTimeoutReq, this, req, s.str.timeout, this)
			if err != nil {
				return js.Value{}, err
			}
			reqTimeout = v.ToBoolean()
		}
	}
	res, err := this.GetProp(s.om.k.httpMessage)
	if err != nil {
		return js.Value{}, err
	}
	resTimeout := false
	if res.ToBoolean() {
		v, err := s.emit(ssTimeoutRes, this, res, s.str.timeout, this)
		if err != nil {
			return js.Value{}, err
		}
		resTimeout = v.ToBoolean()
	}
	server, err := this.GetProp(s.k.server)
	if err != nil {
		return js.Value{}, err
	}
	var v js.Value
	err = s.in(ssTimeoutServer, this, func() (err error) {
		if server.IsNullish() {
			return throwRead(r, server, "emit")
		}
		v, err = s.ee.Emit(server, s.str.timeout, this)
		return err
	})
	if err != nil {
		return js.Value{}, err
	}
	if !reqTimeout && !resTimeout && !v.ToBoolean() {
		_, err = s.call(ssTimeoutDestroy, this, this, s.om.k.destroy)
	}
	return js.Value{}, err
}

// socketOnCloseJS is socketOnClose(), bound to the connection: the parser freed, the requests
// in flight aborted.
func (s *serverMod) socketOnCloseJS(c js.FunctionCall) (js.Value, error) {
	state := s.socketState(c.This)
	if !state.IsObject() {
		return js.Value{}, nil
	}
	socket := field(state, stSocket)
	return js.Value{}, s.r.InFrame(s.fr[ssCloseDebug], js.Value{}, func() error {
		if err := s.debug("server socket close"); err != nil {
			return err
		}
		parser, err := getStrict(s.r, socket, s.cm.k.parser)
		if err != nil {
			return err
		}
		s.r.MoveFrame(s.fr[ssCloseFree])
		if _, err := s.cm.freeParserJS(js.FunctionCall{Arguments: []js.Value{parser, s.om.null, socket}}); err != nil {
			return err
		}
		s.r.MoveFrame(s.fr[ssCloseAbort])
		return s.abortIncoming(field(state, stIncoming))
	})
}

// abortIncoming is abortIncoming(incoming): every request in the list destroyed with an 'aborted'
// reset.
func (s *serverMod) abortIncoming(incoming js.Value) error {
	return s.r.InFrame(s.fr[ssAbortNew], js.Value{}, func() error {
		for {
			n, err := getStrict(s.r, incoming, s.k.length)
			if err != nil || isNumber(n, 0) {
				return err
			}
			s.r.MoveFrame(s.fr[ssAbortNew])
			req, err := incoming.Shift()
			if err != nil {
				return err
			}
			e, err := s.r.New(s.connResetException, s.str.aborted)
			if err != nil {
				return err
			}
			s.r.MoveFrame(s.fr[ssAbortDestroy])
			if _, err := invoke(s.r, req, s.om.k.destroy, e); err != nil {
				return err
			}
		}
	})
}

// socketOnEndJS is socketOnEnd(), bound to the connection: the parser finished, the socket ended
// unless a response is still to be written.
func (s *serverMod) socketOnEndJS(c js.FunctionCall) (js.Value, error) {
	state := s.socketState(c.This)
	if !state.IsObject() {
		return js.Value{}, nil
	}
	server, socket, parser := field(state, stServer), field(state, stSocket), field(state, stParser)
	return js.Value{}, s.r.InFrame(s.fr[ssEndFinish], js.Value{}, func() error {
		r := s.r
		ret, err := invoke(r, parser, s.k.finish)
		if err != nil {
			return err
		}
		if isErr, err := s.isError(ret); err != nil {
			return err
		} else if isErr {
			if err := s.debug("parse error"); err != nil {
				return err
			}
			r.MoveFrame(s.fr[ssEndError])
			_, err := s.socketOnErrorWith(socket, ret)
			return err
		}
		half, err := getStrict(r, server, s.k.httpAllowHalfOpen)
		if err != nil {
			return err
		}
		if !half.ToBoolean() {
			r.MoveFrame(s.fr[ssEndEnd])
			_, err := invoke(r, socket, s.k.end)
			return err
		}
		outgoing := field(state, stOutgoing)
		n, err := getStrict(r, outgoing, s.k.length)
		if err != nil {
			return err
		}
		if !isNumber(n, 0) {
			count, err := number(n)
			if err != nil {
				return err
			}
			last, err := outgoing.GetIndex(int64(count) - 1)
			if err != nil {
				return err
			}
			return setProp(r, last, s.om.k.last, r.Bool(true))
		}
		msg, err := getStrict(r, socket, s.om.k.httpMessage)
		if err != nil {
			return err
		}
		if msg.ToBoolean() {
			return msg.SetProp(s.om.k.last, r.Bool(true))
		}
		r.MoveFrame(s.fr[ssEndEnd2])
		_, err = invoke(r, socket, s.k.end)
		return err
	})
}

// isError is v instanceof Error.
func (s *serverMod) isError(v js.Value) (bool, error) {
	if !v.IsObject() {
		return false, nil
	}
	return s.r.InstanceOf(v, s.errorCtor)
}

// socketOnDataJS is socketOnData(d), bound to the connection: the data parsed.
func (s *serverMod) socketOnDataJS(c js.FunctionCall) (js.Value, error) {
	state, d := s.socketState(c.This), c.Argument(0)
	if !state.IsObject() {
		return js.Value{}, nil
	}
	server, socket, parser := field(state, stServer), field(state, stSocket), field(state, stParser)
	return js.Value{}, s.r.InFrame(s.fr[ssDataAssert], js.Value{}, func() error {
		r := s.r
		paused, err := getStrict(r, socket, s.k.paused)
		if err != nil {
			return err
		}
		if err := s.assertHere(!paused.ToBoolean()); err != nil {
			return err
		}
		if s.dbg.On() {
			n, err := getStrict(r, d, s.k.length)
			if err != nil {
				return err
			}
			if err := s.debug("SERVER socketOnData %d", n); err != nil {
				return err
			}
		}
		r.MoveFrame(s.fr[ssDataExecute])
		ret, err := invoke(r, parser, s.k.execute, d)
		if err != nil {
			return err
		}
		r.MoveFrame(s.fr[ssDataCommon])
		return s.parserExecuted(server, socket, parser, state, ret, d)
	})
}

// onParserExecuteJS is onParserExecute(ret), bound to the connection, called with the result of the
// parser's execute on the data it consumed from the socket.
func (s *serverMod) onParserExecuteJS(c js.FunctionCall) (js.Value, error) {
	state, ret := s.parserState(c.This), c.Argument(0)
	if !state.IsObject() {
		return js.Value{}, nil
	}
	server, socket, parser := field(state, stServer), field(state, stSocket), field(state, stParser)
	return js.Value{}, s.r.InFrame(s.fr[ssExecUnref], js.Value{}, func() error {
		r := s.r
		if _, err := invoke(r, socket, s.k.unrefTimer); err != nil {
			return err
		}
		if s.dbg.On() {
			if err := s.debug("SERVER socketOnParserExecute %d", ret); err != nil {
				return err
			}
		}
		r.MoveFrame(s.fr[ssExecCommon])
		return s.parserExecuted(server, socket, parser, state, ret, js.Value{})
	})
}

// onParserTimeoutJS is onParserTimeout(), bound to the connection: the server's 'timeout', the socket
// destroyed unless it is handled.
func (s *serverMod) onParserTimeoutJS(c js.FunctionCall) (js.Value, error) {
	state := s.parserState(c.This)
	if !state.IsObject() {
		return js.Value{}, nil
	}
	server, socket := field(state, stServer), field(state, stSocket)
	return js.Value{}, s.r.InFrame(s.fr[ssParserTimeoutEmit], js.Value{}, func() error {
		handled, err := s.ee.Emit(server, s.str.timeout, socket)
		if err != nil || handled.ToBoolean() {
			return err
		}
		s.r.MoveFrame(s.fr[ssParserTimeoutDestroy])
		_, err = invoke(s.r, socket, s.om.k.destroy)
		return err
	})
}

// socketOnErrorJS is socketOnError(e), the socket's 'error' listener.
func (s *serverMod) socketOnErrorJS(c js.FunctionCall) (js.Value, error) {
	return s.socketOnErrorWith(c.This, c.Argument(0))
}

// socketOnErrorWith is socketOnError.call(socket, e).
func (s *serverMod) socketOnErrorWith(socket, e js.Value) (js.Value, error) {
	return js.Value{}, s.r.InFrame(s.fr[ssErrRemove], socket, func() error {
		r := s.r
		if _, err := invoke(r, socket, s.k.removeListener, s.str.error, s.socketOnError); err != nil {
			return err
		}
		s.r.MoveFrame(s.fr[ssErrCount])
		n, err := invoke(r, socket, s.k.listenerCount, s.str.error, s.noop)
		if err != nil {
			return err
		}
		if isNumber(n, 0) {
			s.r.MoveFrame(s.fr[ssErrNoop])
			if _, err := invoke(r, socket, s.om.k.on, s.str.error, s.noop); err != nil {
				return err
			}
		}
		server, err := getStrict(r, socket, s.k.server)
		if err != nil {
			return err
		}
		s.r.MoveFrame(s.fr[ssErrClient])
		handled, err := invoke(r, server, s.om.k.emit, s.str.clientError, e, socket)
		if err != nil || handled.ToBoolean() {
			return err
		}
		writable, err := socket.GetProp(s.om.k.writable)
		if err != nil {
			return err
		}
		if writable.ToBoolean() {
			msg, err := socket.GetProp(s.om.k.httpMessage)
			if err != nil {
				return err
			}
			sent := false
			if msg.ToBoolean() {
				h, err := msg.GetProp(s.om.k.headerSent)
				if err != nil {
					return err
				}
				sent = h.ToBoolean()
			}
			if !sent {
				code, err := getStrict(r, e, s.k.code)
				if err != nil {
					return err
				}
				response := s.badRequest
				switch {
				case isString(code, "HPE_HEADER_OVERFLOW"):
					response = s.headerTooLarge
				case isString(code, "HPE_CHUNK_EXTENSIONS_OVERFLOW"):
					response = s.extensionsTooLarge
				case isString(code, "ERR_HTTP_REQUEST_TIMEOUT"):
					response = s.requestTimeout
				}
				s.r.MoveFrame(s.fr[ssErrWrite])
				if _, err := invoke(r, socket, s.om.k.write, response); err != nil {
					return err
				}
			}
		}
		s.r.MoveFrame(s.fr[ssErrDestroy])
		_, err = invoke(r, socket, s.om.k.destroy, e)
		return err
	})
}

// parserExecuted is onParserExecuteCommon(server, socket, parser, state, ret, d): what the parser's
// result calls for: a parse error, an upgrade or a CONNECT, a PRI request.
func (s *serverMod) parserExecuted(server, socket, parser, state, ret, d js.Value) error {
	return s.r.InFrame(s.fr[ssCommonReset], js.Value{}, func() error {
		return s.executed(server, socket, parser, state, ret, d)
	})
}

func (s *serverMod) executed(server, socket, parser, state, ret, d js.Value) error {
	r, cm := s.r, s.cm
	if err := s.resetSocketTimeout(server, socket, state); err != nil {
		return err
	}
	isErr, err := s.isError(ret)
	if err != nil {
		return err
	}
	var req js.Value
	if !isErr {
		if req, err = parser.GetProp(cm.k.incoming); err != nil {
			return err
		}
	}
	upgrade := false
	if req.ToBoolean() {
		u, err := req.GetProp(s.k.upgrade)
		if err != nil {
			return err
		}
		upgrade = u.ToBoolean()
	}
	switch {
	case isErr:
		if _, err := cm.prepareErrorJS(js.FunctionCall{Arguments: []js.Value{ret, parser, d}}); err != nil {
			return err
		}
		if err := s.debug("parse error", ret); err != nil {
			return err
		}
		r.MoveFrame(s.fr[ssCommonError])
		if _, err := s.socketOnErrorWith(socket, ret); err != nil {
			return err
		}
	case upgrade:
		if err := s.upgrade(server, socket, parser, state, req, ret, d); err != nil {
			return err
		}
	case req.ToBoolean():
		method, err := req.GetProp(s.k.method)
		if err != nil {
			return err
		}
		if isString(method, "PRI") {
			if err := s.debug("SERVER got PRI request"); err != nil {
				return err
			}
			r.MoveFrame(s.fr[ssCommonPRI])
			if _, err := invoke(r, socket, s.om.k.destroy); err != nil {
				return err
			}
		}
	}
	paused, err := getStrict(r, socket, s.k.paused)
	if err != nil || !paused.ToBoolean() {
		return err
	}
	p, err := socket.GetProp(s.cm.k.parser)
	if err != nil || !p.ToBoolean() {
		return err
	}
	if err := s.debug("pause parser"); err != nil {
		return err
	}
	r.MoveFrame(s.fr[ssCommonPause])
	_, err = invoke(r, p, s.k.pause)
	return err
}

// upgrade is the branch of onParserExecuteCommon for an upgrade or a CONNECT request: the socket
// taken off the server's connection handling and handed to the 'upgrade' or 'connect' listeners.
func (s *serverMod) upgrade(server, socket, parser, state, req, ret, d js.Value) error {
	r, cm := s.r, s.cm
	method, err := req.GetProp(s.k.method)
	if err != nil {
		return err
	}
	if err := s.debug("SERVER upgrade or connect", method); err != nil {
		return err
	}
	if !d.ToBoolean() {
		r.MoveFrame(s.fr[ssUpgradeBuffer])
		if d, err = invoke(r, parser, s.k.getCurrentBuffer); err != nil {
			return err
		}
	}
	for _, l := range []struct {
		event js.Value
		fn    js.Value
		site  ssite
	}{
		{s.str.data, s.fnData, ssUpgradeData}, {s.str.end, s.fnEnd, ssUpgradeEnd},
		{s.str.close, s.fnClose, ssUpgradeClose}, {s.str.drain, s.fnDrain, ssUpgradeDrain},
		{s.str.error, s.socketOnError, ssUpgradeError}, {s.str.timeout, s.socketOnTimeout, ssUpgradeTimeout},
	} {
		r.MoveFrame(s.fr[l.site])
		if _, err := invoke(r, socket, s.k.removeListener, l.event, l.fn); err != nil {
			return err
		}
	}
	r.MoveFrame(s.fr[ssUpgradeUnconsume])
	if err := s.unconsume(parser, socket); err != nil {
		return err
	}
	r.MoveFrame(s.fr[ssUpgradeFinish])
	if _, err := invoke(r, parser, s.k.finish); err != nil {
		return err
	}
	r.MoveFrame(s.fr[ssUpgradeFree])
	if _, err := cm.freeParserJS(js.FunctionCall{Arguments: []js.Value{parser, req, socket}}); err != nil {
		return err
	}
	event := s.str.upgrade
	if isString(method, "CONNECT") {
		event = s.str.connect
	}
	if !isString(event, "upgrade") {
		listened, err := s.listened(ssUpgradeCount, server, event)
		if err != nil {
			return err
		}
		if !listened {
			r.MoveFrame(s.fr[ssUpgradeDestroy])
			_, err := invoke(r, socket, s.om.k.destroy)
			return err
		}
	}
	if err := s.debug("SERVER have listener for %s", event); err != nil {
		return err
	}
	length, err := getStrict(r, d, s.k.length)
	if err != nil {
		return err
	}
	r.MoveFrame(s.fr[ssUpgradeSlice])
	head, err := invoke(r, d, s.k.slice, ret, length)
	if err != nil {
		return err
	}
	if err := socket.SetProp(s.k.readableFlowing, s.om.null); err != nil {
		return err
	}
	r.MoveFrame(s.fr[ssUpgradeEmit])
	_, err = s.ee.Emit(server, event, req, socket, head)
	return err
}

// resetSocketTimeout is resetSocketTimeout(server, socket, state): the socket's timeout back to the
// server's, once the keep-alive timeout is over.
func (s *serverMod) resetSocketTimeout(server, socket, state js.Value) error {
	if counter(state, stKeepAliveSet) == 0 {
		return nil
	}
	return s.r.InFrame(s.fr[ssResetTimeout], js.Value{}, func() error {
		timeout, err := getStrict(s.r, server, s.k.timeout)
		if err != nil {
			return err
		}
		if !timeout.ToBoolean() {
			timeout = s.r.Number(0)
		}
		if _, err := invoke(s.r, socket, s.k.setTimeout, timeout); err != nil {
			return err
		}
		return state.SetInternalFieldNumber(stKeepAliveSet, 0)
	})
}

// socketOnDrainJS is socketOnDrain(), bound to the connection.
func (s *serverMod) socketOnDrainJS(c js.FunctionCall) (js.Value, error) {
	state := s.socketState(c.This)
	if !state.IsObject() {
		return js.Value{}, nil
	}
	return js.Value{}, s.socketOnDrain(state)
}

// socketOnDrain is socketOnDrain(socket, state): reading resumed once what is queued is within the
// socket's high-water mark, the response told to 'drain'.
func (s *serverMod) socketOnDrain(state js.Value) error {
	r := s.r
	socket := field(state, stSocket)
	return r.InFrame(s.fr[ssDrainMark], js.Value{}, func() error {
		mark, err := getStrict(r, socket, s.k.writableHighWaterMark)
		if err != nil {
			return err
		}
		queued := counter(state, stOutgoingData)
		m, err := mark.ToNumber()
		if err != nil {
			return err
		}
		paused, err := socket.GetProp(s.k.paused)
		if err != nil {
			return err
		}
		if paused.ToBoolean() && !(queued > m) {
			if err := socket.SetProp(s.k.paused, r.Bool(false)); err != nil {
				return err
			}
			parser, err := socket.GetProp(s.cm.k.parser)
			if err != nil {
				return err
			}
			if parser.ToBoolean() {
				r.MoveFrame(s.fr[ssDrainParserResume])
				if _, err := invoke(r, parser, s.k.resume); err != nil {
					return err
				}
			}
			r.MoveFrame(s.fr[ssDrainResume])
			if _, err := invoke(r, socket, s.k.resume); err != nil {
				return err
			}
		}
		msg, err := socket.GetProp(s.om.k.httpMessage)
		if err != nil || !msg.ToBoolean() {
			return err
		}
		finished, err := msg.GetProp(s.om.k.finished)
		if err != nil || finished.ToBoolean() {
			return err
		}
		need, err := msg.GetKey(s.om.kNeedDrain)
		if err != nil || !need.ToBoolean() {
			return err
		}
		if err := msg.SetKeyValue(s.om.kNeedDrain, r.Bool(false)); err != nil {
			return err
		}
		r.MoveFrame(s.fr[ssDrainEmit])
		_, err = s.ee.Emit(msg, s.str.drain)
		return err
	})
}

// updateOutgoingDataJS is updateOutgoingData(delta), bound to the connection: the bytes queued
// through the responses not yet active.
func (s *serverMod) updateOutgoingDataJS(c js.FunctionCall) (js.Value, error) {
	state := c.Data
	delta, err := c.Argument(0).ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	if err := state.SetInternalFieldNumber(stOutgoingData, counter(state, stOutgoingData)+delta); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, s.r.InFrame(s.fr[ssUpdateDrain], js.Value{}, func() error { return s.socketOnDrain(state) })
}
