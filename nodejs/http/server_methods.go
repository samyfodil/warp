package http

import (
	"github.com/samyfodil/warp/js"
	nutil "github.com/samyfodil/warp/nodejs/util"
)

// finishJS is _finish(): the observer's end of the response, OutgoingMessage's _finish, and the
// trace's end.
func (s *serverMod) finishJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	stats, err := s.om.sym(this, s.kServerResponseStatistics)
	if err != nil {
		return js.Value{}, err
	}
	if stats.ToBoolean() {
		obs, err := s.observed()
		if err != nil {
			return js.Value{}, err
		}
		if obs {
			if err := s.stopObserver(this); err != nil {
				return js.Value{}, err
			}
		}
	}
	finish, err := s.om.proto.GetProp(s.om.finish.K)
	if err != nil {
		return js.Value{}, err
	}
	err = s.in(ssFinishCall, this, func() error {
		_, err := s.om.finish.Call(finish, this)
		return err
	})
	if err != nil {
		return js.Value{}, err
	}
	if on, err := s.om.ih.traceEnabled(); err != nil || !on {
		return js.Value{}, err
	}
	id, err := this.GetProp(s.k.traceEventID)
	if err != nil || !id.IsNumber() {
		return js.Value{}, err
	}
	var url js.Value
	if req, err := this.GetProp(s.k.req); err != nil {
		return js.Value{}, err
	} else if !req.IsNullish() {
		if url, err = req.GetProp(s.k.url); err != nil {
			return js.Value{}, err
		}
	}
	code, err := this.GetProp(s.om.k.statusCode)
	if err != nil {
		return js.Value{}, err
	}
	data, err := s.object("url", url, "statusCode", code)
	if err != nil {
		return js.Value{}, err
	}
	_, err = s.callFn(ssFinishTrace, this, s.traceEnd, s.str.serverRequest, id, data)
	return js.Value{}, err
}

// stopObserver is the stopPerf call of _finish, for a response the observer started.
func (s *serverMod) stopObserver(this js.Value) error {
	code, err := this.GetProp(s.om.k.statusCode)
	if err != nil {
		return err
	}
	message, err := this.GetProp(s.k.statusMessage)
	if err != nil {
		return err
	}
	headers, err := this.GetProp(s.om.k.getHeaders)
	if err != nil {
		return err
	}
	if headers.IsFunction() {
		err = s.in(ssFinishHeaders, this, func() (err error) {
			headers, err = headers.Call(this)
			return err
		})
		if err != nil {
			return err
		}
	} else if headers, err = s.r.NewObject(); err != nil {
		return err
	}
	res, err := s.object("statusCode", code, "statusMessage", message, "headers", headers)
	if err != nil {
		return err
	}
	detail, err := s.object("res", res)
	if err != nil {
		return err
	}
	context, err := s.object("detail", detail)
	if err != nil {
		return err
	}
	_, err = s.callFn(ssFinishStop, this, s.stopPerf, this, s.kServerResponseStatistics, context)
	return err
}

// emitCloseNTJS is emitCloseNT(self): 'close', once.
func (s *serverMod) emitCloseNTJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, s.emitClose(c.Argument(0))
}

func (s *serverMod) emitClose(self js.Value) error {
	r, k := s.r, &s.om.k
	closed, err := getStrict(r, self, k.closed)
	if err != nil || closed.ToBoolean() {
		return err
	}
	for _, p := range []struct {
		k js.PropKey
		v js.Value
	}{{k.destroyed, r.Bool(true)}, {k.closed, r.Bool(true)}} {
		if err := self.SetProp(p.k, p.v); err != nil {
			return err
		}
	}
	_, err = s.emit(ssCloseEmit, js.Value{}, self, s.str.close)
	return err
}

// onServerResponseCloseJS is onServerResponseClose, a 'close' listener of the socket: the close of
// the response it is assigned.
func (s *serverMod) onServerResponseCloseJS(c js.FunctionCall) (js.Value, error) {
	msg, err := getStrict(s.r, c.This, s.om.k.httpMessage)
	if err != nil || !msg.ToBoolean() {
		return js.Value{}, err
	}
	return js.Value{}, s.in(ssCloseNT, c.This, func() error { return s.emitClose(msg) })
}

// assignSocketJS is assignSocket(socket): the socket given the response, its flush.
func (s *serverMod) assignSocketJS(c js.FunctionCall) (js.Value, error) {
	this, socket := c.This, c.Argument(0)
	return js.Value{}, s.r.InFrame(s.fr[ssAssignRead], this, func() error { return s.assignSocket(this, socket) })
}

func (s *serverMod) assignSocket(this, socket js.Value) error {
	r, k := s.r, &s.om.k
	msg, err := getStrict(r, socket, k.httpMessage)
	if err != nil {
		return err
	}
	if msg.ToBoolean() {
		r.MoveFrame(s.fr[ssAssignNew])
		return s.throwHere(s.errSocketAssigned)
	}
	if err := socket.SetProp(k.httpMessage, this); err != nil {
		return err
	}
	r.MoveFrame(s.fr[ssAssignOn])
	if _, err := invoke(r, socket, k.on, s.str.close, s.onServerResponseClose); err != nil {
		return err
	}
	r.MoveFrame(s.fr[ssAssignSet])
	if err := this.SetProp(k.socket, socket); err != nil {
		return err
	}
	r.MoveFrame(s.fr[ssAssignEmit])
	if _, err := s.ee.Emit(this, s.str.socket, socket); err != nil {
		return err
	}
	r.MoveFrame(s.fr[ssAssignFlush])
	_, err = s.om.flush.Invoke(this)
	return err
}

// detachSocketJS is detachSocket(socket).
func (s *serverMod) detachSocketJS(c js.FunctionCall) (js.Value, error) {
	this, socket := c.This, c.Argument(0)
	return js.Value{}, s.r.InFrame(s.fr[ssDetachRead], this, func() error { return s.detachSocket(this, socket) })
}

func (s *serverMod) detachSocket(this, socket js.Value) error {
	r, k := s.r, &s.om.k
	msg, err := getStrict(r, socket, k.httpMessage)
	if err != nil {
		return err
	}
	r.MoveFrame(s.fr[ssDetachAssert])
	if err := s.assertHere(msg.StrictEquals(this)); err != nil {
		return err
	}
	r.MoveFrame(s.fr[ssDetachRemove])
	if _, err := invoke(r, socket, s.k.removeListener, s.str.close, s.onServerResponseClose); err != nil {
		return err
	}
	if err := socket.SetProp(k.httpMessage, s.om.null); err != nil {
		return err
	}
	r.MoveFrame(s.fr[ssDetachSet])
	return this.SetProp(k.socket, s.om.null)
}

// writeRaw is this._writeRaw(data, 'ascii', cb) at site.
func (s *serverMod) writeRaw(site ssite, this, data, cb js.Value) error {
	return s.in(site, this, func() error {
		_, err := s.om.writeRaw.Invoke(this, data, s.str.ascii, cb)
		return err
	})
}

func (s *serverMod) writeContinueJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	if err := s.writeRaw(ssContinueRaw, this, s.str.continueLine, c.Argument(0)); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, setProp(s.r, this, s.k.sent100, s.r.Bool(true))
}

func (s *serverMod) writeProcessingJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, s.writeRaw(ssProcessingRaw, c.This, s.str.processingLine, c.Argument(0))
}

// writeEarlyHintsJS is writeEarlyHints(hints, cb).
func (s *serverMod) writeEarlyHintsJS(c js.FunctionCall) (js.Value, error) {
	this, hints, cb := c.This, c.Argument(0), c.Argument(1)
	r := s.r
	if _, err := s.validateAt(ssHintsObject, this, nutil.ValidateObject, hints, s.str.hints); err != nil {
		return js.Value{}, err
	}
	link, err := hints.GetProp(s.k.link)
	if err != nil || link.IsNull() {
		return js.Value{}, err
	}
	if link, err = hints.GetProp(s.k.link); err != nil || link.IsUndefined() {
		return js.Value{}, err
	}
	if link, err = hints.GetProp(s.k.link); err != nil {
		return js.Value{}, err
	}
	link, err = s.validateAt(ssHintsLink, this, nutil.ValidateLinkHeaderValue, link)
	if err != nil {
		return js.Value{}, err
	}
	n, err := getStrict(r, link, s.k.length)
	if err != nil || isNumber(n, 0) {
		return js.Value{}, err
	}
	head := append([]byte("HTTP/1.1 103 Early Hints\r\nLink: "), link.String()...)
	head = append(head, "\r\n"...)
	keys, err := s.callFn(ssHintsKeys, this, s.om.objectKeys, hints)
	if err != nil {
		return js.Value{}, err
	}
	err = r.ForOf(keys, func(key js.Value) error {
		if isString(key, "link") {
			return nil
		}
		v, err := hints.GetKey(key)
		if err != nil {
			return err
		}
		head = append(head, key.String()...)
		head = append(head, ": "...)
		if head, err = s.om.appendPlus(head, v); err != nil {
			return err
		}
		head = append(head, "\r\n"...)
		return nil
	})
	if err != nil {
		return js.Value{}, err
	}
	data, err := r.ToValue(string(append(head, "\r\n"...)))
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, s.writeRaw(ssHintsRaw, this, data, cb)
}

// implicitHeaderJS is _implicitHeader(): this.writeHead(this.statusCode).
func (s *serverMod) implicitHeaderJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	code, err := getStrict(s.r, this, s.om.k.statusCode)
	if err != nil {
		return js.Value{}, err
	}
	err = s.in(ssImplicitHead, this, func() error {
		_, err := s.writeHeadH.Invoke(this, code)
		return err
	})
	return js.Value{}, err
}

// writeHeadJS is writeHead(statusCode, reason, obj): the response's status line and headers stored.
func (s *serverMod) writeHeadJS(c js.FunctionCall) (js.Value, error) {
	r, this, k := s.r, c.This, &s.om.k
	statusCode, reason, obj := c.Argument(0), c.Argument(1), c.Argument(2)
	header, err := s.getAt(ssHeadRead, this, this, k.header)
	if err != nil {
		return js.Value{}, err
	}
	if header.ToBoolean() {
		return js.Value{}, s.throw(ssHeadSent, this, s.errHeadersSent, s.str.write)
	}
	var code int32
	if statusCode.IsNumber() {
		code, err = statusCode.ToInt32()
	} else {
		err = s.in(ssHeadCodeInt, this, func() (err error) {
			code, err = statusCode.ToInt32()
			return err
		})
	}
	if err != nil {
		return js.Value{}, err
	}
	if code < 100 || code > 999 {
		return js.Value{}, s.throw(ssHeadCode, this, s.errStatusCode, statusCode)
	}
	var message js.Value
	if reason.IsString() {
		message = reason
		if err := this.SetProp(s.k.statusMessage, reason); err != nil {
			return js.Value{}, err
		}
	} else {
		if message, err = this.GetProp(s.k.statusMessage); err != nil {
			return js.Value{}, err
		}
		if !message.ToBoolean() {
			name, err := s.statusCodes.GetIndex(int64(code))
			if err != nil {
				return js.Value{}, err
			}
			if message = name; !message.ToBoolean() {
				message = s.str.unknown
			}
			if err := this.SetProp(s.k.statusMessage, message); err != nil {
				return js.Value{}, err
			}
		}
		if obj.IsNullish() {
			obj = reason
		}
	}
	if err := this.SetProp(k.statusCode, r.Number(float64(code))); err != nil {
		return js.Value{}, err
	}
	out, err := this.GetKey(s.om.kOutHeaders)
	if err != nil {
		return js.Value{}, err
	}
	headers := obj
	if out.ToBoolean() {
		if err := s.progressive(this, obj); err != nil {
			return js.Value{}, err
		}
		headers = out
	}
	if bad, err := invalidChar(message); err != nil {
		return js.Value{}, err
	} else if bad {
		return js.Value{}, s.throw(ssHeadChar, this, s.om.e.invalidChar, s.str.statusMessage)
	}
	line, err := s.statusLine(code, message)
	if err != nil {
		return js.Value{}, err
	}
	if code == 204 || code == 304 || (code >= 100 && code <= 199) {
		if err := this.SetProp(k.hasBody, r.Bool(false)); err != nil {
			return js.Value{}, err
		}
	}
	expect, err := this.GetProp(s.k.expectContinue)
	if err != nil {
		return js.Value{}, err
	}
	if expect.ToBoolean() {
		sent, err := this.GetProp(s.k.sent100)
		if err != nil {
			return js.Value{}, err
		}
		if !sent.ToBoolean() {
			if err := this.SetProp(k.shouldKeepAlive, r.Bool(false)); err != nil {
				return js.Value{}, err
			}
		}
	}
	err = s.in(ssHeadStore, this, func() error {
		_, err := s.om.storeFn.Invoke(this, line, headers)
		return err
	})
	return this, err
}

// statusLine is `HTTP/1.1 ${code} ${message}\r\n`: the message is made a string by ToString, as a
// template's substitution is.
func (s *serverMod) statusLine(code int32, message js.Value) (js.Value, error) {
	b := append(make([]byte, 0, 48), "HTTP/1.1 "...)
	b = s.om.appendNumber(b, float64(code))
	b = append(b, ' ')
	if message.IsString() {
		b = append(b, message.String()...)
	} else {
		text, err := message.ToString()
		if err != nil {
			return js.Value{}, err
		}
		b = append(b, text...)
	}
	return s.r.ToValue(string(append(b, "\r\n"...)))
}

// progressive is writeHead's slow case, headers already set through the progressive API: obj, an
// array of names and values or an object, overrides them.
func (s *serverMod) progressive(this, obj js.Value) error {
	r := s.r
	if obj.IsArray() {
		n, err := obj.Length()
		if err != nil {
			return err
		}
		if n%2 != 0 {
			return s.throw(ssHeadArgs, this, s.om.e.argValue, s.str.headers, obj)
		}
		// obj.length is read on each step, as a removeHeader or appendHeader of this may change obj.
		for i := int64(0); i < n; i += 2 {
			key, err := obj.GetIndex(i)
			if err != nil {
				return err
			}
			if err := s.in(ssHeadRemove, this, func() error {
				_, err := s.om.removeHeader.Invoke(this, key)
				return err
			}); err != nil {
				return err
			}
			if n, err = obj.Length(); err != nil {
				return err
			}
		}
		for i := int64(0); ; i += 2 {
			if n, err = obj.Length(); err != nil {
				return err
			} else if i >= n {
				return nil
			}
			key, err := obj.GetIndex(i)
			if err != nil {
				return err
			}
			if !key.ToBoolean() {
				continue
			}
			value, err := obj.GetIndex(i + 1)
			if err != nil {
				return err
			}
			if err := s.in(ssHeadAppend, this, func() error {
				_, err := s.om.appendHeader.Invoke(this, key, value)
				return err
			}); err != nil {
				return err
			}
		}
	}
	if !obj.ToBoolean() {
		return nil
	}
	keys, err := s.callFn(ssHeadKeys, this, s.om.objectKeys, obj)
	if err != nil {
		return err
	}
	return r.ForOf(keys, func(key js.Value) error {
		if !key.ToBoolean() {
			return nil
		}
		value, err := obj.GetKey(key)
		if err != nil {
			return err
		}
		return s.in(ssHeadSet, this, func() error {
			_, err := s.om.setHeader.Invoke(this, key, value)
			return err
		})
	})
}
