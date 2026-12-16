package http

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	nutil "github.com/samyfodil/warp/nodejs/util"
)

// in runs fn in the frame of site, with this as the frame's receiver.
func (s *serverMod) in(site ssite, this js.Value, fn func() error) error {
	return s.r.InFrame(s.fr[site], this, fn)
}

// call is o[k](...args) at site.
func (s *serverMod) call(site ssite, this, o js.Value, k js.PropKey, args ...js.Value) (ret js.Value, err error) {
	err = s.in(site, this, func() (err error) {
		ret, err = invoke(s.r, o, k, args...)
		return err
	})
	return ret, err
}

// validateAt is internal/validators' v(...args) at site.
func (s *serverMod) validateAt(site ssite, this js.Value, v nutil.Validator, args ...js.Value) (ret js.Value, err error) {
	err = s.in(site, this, func() (err error) {
		ret, err = nutil.Validate(s.r, v, args...)
		return err
	})
	return ret, err
}

// callFn is fn(...args) at site, fn called with no receiver.
func (s *serverMod) callFn(site ssite, this, fn js.Value, args ...js.Value) (ret js.Value, err error) {
	err = s.in(site, this, func() (err error) {
		ret, err = fn.Call(js.Value{}, args...)
		return err
	})
	return ret, err
}

// emit is o.emit(...args) at site.
func (s *serverMod) emit(site ssite, this, o js.Value, args ...js.Value) (ret js.Value, err error) {
	err = s.in(site, this, func() (err error) {
		ret, err = s.ee.Emit(o, args...)
		return err
	})
	return ret, err
}

// newErr is `new ctor(...args)` at site.
func (s *serverMod) newErr(site ssite, this, ctor js.Value, args ...js.Value) (e js.Value, err error) {
	err = s.in(site, this, func() (err error) {
		e, err = s.r.New(ctor, args...)
		return err
	})
	return e, err
}

// throw is `throw new ctor(...args)` at site.
func (s *serverMod) throw(site ssite, this, ctor js.Value, args ...js.Value) error {
	e, err := s.newErr(site, this, ctor, args...)
	if err != nil {
		return err
	}
	return s.r.Throw(e)
}

// assert is internal/assert's assert(value) at site: ERR_INTERNAL_ASSERTION for a falsy value.
func (s *serverMod) assert(site ssite, this js.Value, ok bool) error {
	if ok {
		return nil
	}
	return s.in(site, this, func() error { return s.assertHere(false) })
}

// assertHere is assert(ok) in the frame the caller is in.
func (s *serverMod) assertHere(ok bool) error {
	if ok {
		return nil
	}
	var e js.Value
	err := s.r.InFrame(s.om.asr, js.Value{}, func() (err error) {
		e, err = s.r.New(s.om.e.assertion, js.Value{})
		return err
	})
	if err != nil {
		return err
	}
	return s.r.Throw(e)
}

// throwHere is `throw new ctor(...args)` in the frame the caller is in.
func (s *serverMod) throwHere(ctor js.Value, args ...js.Value) error {
	e, err := s.r.New(ctor, args...)
	if err != nil {
		return err
	}
	return s.r.Throw(e)
}

// debug is debug(format, ...args) of the 'http' section.
func (s *serverMod) debug(format string, args ...js.Value) error {
	if !s.dbg.On() {
		return nil
	}
	return s.dbg.Log(append([]js.Value{s.im.str(format)}, args...)...)
}

// subscribed is channel.hasSubscribers. A channel with no subscriber and no store has
// diagnostics_channel's Channel.prototype, whose getter answers false; for one the getter is not
// called, so a getter replaced on Channel.prototype is not consulted.
func (s *serverMod) subscribed(ch js.Value) (bool, error) {
	if p, err := ch.Prototype(); err != nil {
		return false, err
	} else if p.StrictEquals(s.inactiveChannel) {
		return false, nil
	}
	v, err := ch.GetProp(s.k.hasSubscribers)
	return v.ToBoolean(), err
}

// listened is emitter.listenerCount(event) > 0 at site.
func (s *serverMod) listened(site ssite, emitter, event js.Value) (bool, error) {
	s.r.MoveFrame(s.fr[site])
	n, err := invoke(s.r, emitter, s.k.listenerCount, event)
	if err != nil {
		return false, err
	}
	return lessThan(s.r, s.r.Number(0), n)
}

// object is { k0: v0, k1: v1, ... }, kv alternating a name and a value.
func (s *serverMod) object(kv ...any) (js.Value, error) {
	o, err := s.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for i := 0; i < len(kv); i += 2 {
		if err := o.Set(kv[i].(string), kv[i+1].(js.Value)); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// responseClass makes ServerResponse and its prototype, whose properties come in node's order.
func (s *serverMod) responseClass() error {
	r := s.r
	ctor, err := r.NewLentConstructor("ServerResponse", s.constructJS)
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
	s.ctor, s.proto = ctor.Keep(), proto.Keep()
	if err := proto.SetPrototype(s.om.proto); err != nil {
		return err
	}
	if err := ctor.SetPrototype(s.om.ctor); err != nil {
		return err
	}
	method := func(name string, length int, fn js.Func, host *goutil.HostFn) (js.Value, error) {
		f, err := r.NewLentMethod(name, length, fn)
		if err != nil {
			return js.Value{}, err
		}
		if host != nil {
			k, err := r.PropKey(name)
			if err != nil {
				return js.Value{}, err
			}
			*host = goutil.HostFn{V: f.Keep(), Fn: fn, K: k}
		}
		return f, proto.DefineDataProperty(name, f, true, true, true)
	}
	if _, err := method("_finish", 0, s.finishJS, nil); err != nil {
		return err
	}
	if err := proto.DefineDataProperty("statusCode", r.Number(200), true, true, true); err != nil {
		return err
	}
	if err := proto.DefineDataProperty("statusMessage", js.Value{}, true, true, true); err != nil {
		return err
	}
	for _, m := range []struct {
		name   string
		length int
		fn     js.Func
		host   *goutil.HostFn
	}{
		{"assignSocket", 1, s.assignSocketJS, &s.assign}, {"detachSocket", 1, s.detachSocketJS, &s.detach},
		{"writeContinue", 1, s.writeContinueJS, nil}, {"writeProcessing", 1, s.writeProcessingJS, nil},
		{"writeEarlyHints", 2, s.writeEarlyHintsJS, nil}, {"_implicitHeader", 0, s.implicitHeaderJS, nil},
		{"writeHead", 3, s.writeHeadJS, &s.writeHeadH},
	} {
		if _, err := method(m.name, m.length, m.fn, m.host); err != nil {
			return err
		}
	}
	if err := proto.DefineDataProperty("writeHeader", s.writeHeadH.V, true, true, true); err != nil {
		return err
	}
	return s.responseTemplates()
}

// responseTemplates makes the templates of a response's fields: the message's (messageFields), then
// ServerResponse's own (req, _sent100, _expect_continue), and for a response parserOnIncoming makes
// _maxRequestsPerSocket and the unique headers' symbol it sets next.
func (s *serverMod) responseTemplates() error {
	own := []messageField{{k: s.k.req}, {k: s.k.sent100}, {k: s.k.expectContinue}}
	s.fields = append(append([]messageField(nil), s.om.fields...), own...)
	var err error
	if s.response, err = s.om.newTemplate(s.fields); err != nil {
		return err
	}
	s.fastFields = append(append([]messageField(nil), s.fields...),
		messageField{k: s.om.k.maxRequestsPerSocket}, messageField{sym: s.kUniqueHeaders})
	s.responseFast, err = s.om.newTemplate(s.fastFields)
	return err
}

// constructJS is ServerResponse(req, options), as a constructor and as ServerResponse.call(this, ...).
func (s *serverMod) constructJS(c js.FunctionCall) (js.Value, error) {
	this, req, options := c.This, c.Argument(0), c.Argument(1)
	isNew := !c.NewTarget.IsUndefined()
	err := s.in(ctorSite(ssCtorOutgoing, isNew), this, func() error {
		var buf [nMessageFields + 3]js.Value
		values, err := s.om.fieldValues(buf[:0], options)
		if err != nil {
			return err
		}
		if err := s.emitterValues(values); err != nil {
			return err
		}
		f, t := s.r.Bool(false), s.r.Bool(true)
		values[fieldSendDate] = t
		values = append(values, req, f, f)
		return s.om.configure(this, s.response, s.fields, values, true)
	})
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, s.initResponse(this, req, isNew)
}

// initResponse is what ServerResponse(req, options) does to this once OutgoingMessage has: its own
// fields, and what the observers, tracing and the diagnostics channel make of a new response.
func (s *serverMod) initResponse(this, req js.Value, isNew bool) error {
	r, k := s.r, &s.om.k
	method, err := s.getAt(ctorSite(ssCtorMethod, isNew), this, req, s.k.method)
	if err != nil {
		return err
	}
	if isString(method, "HEAD") {
		if err := this.SetProp(k.hasBody, r.Bool(false)); err != nil {
			return err
		}
	}
	old, err := s.before11(req)
	if err != nil {
		return err
	}
	if old {
		chunked, err := s.chunkedTE(req)
		if err != nil {
			return err
		}
		if err := this.SetProp(s.om.k.useChunked, r.Bool(chunked)); err != nil {
			return err
		}
		if err := this.SetProp(s.om.k.shouldKeepAlive, r.Bool(false)); err != nil {
			return err
		}
	}
	return s.created(this, req, isNew)
}

// before11 is req.httpVersionMajor < 1 || req.httpVersionMinor < 1.
func (s *serverMod) before11(req js.Value) (bool, error) {
	one := s.r.Number(1)
	major, err := req.GetProp(s.k.httpVersionMajor)
	if err != nil {
		return false, err
	}
	old, err := lessThan(s.r, major, one)
	if err != nil || old {
		return old, err
	}
	minor, err := req.GetProp(s.k.httpVersionMinor)
	if err != nil {
		return false, err
	}
	return lessThan(s.r, minor, one)
}

// chunkedTE is chunkExpression.test(req.headers.te).
func (s *serverMod) chunkedTE(req js.Value) (bool, error) {
	headers, err := req.GetProp(s.k.headers)
	if err != nil {
		return false, err
	}
	te, err := getStrict(s.r, headers, s.k.te)
	if err != nil {
		return false, err
	}
	return hasWord(te, "chunked")
}

// created is the end of ServerResponse(req, options): the performance observer's start, the trace's
// beginning and the 'http.server.response.created' message, for a response that is made.
func (s *serverMod) created(this, req js.Value, isNew bool) error {
	site := func(base ssite) ssite { return ctorSite(base, isNew) }
	obs, err := s.observed()
	if err != nil {
		return err
	}
	if obs {
		method, err := req.GetProp(s.k.method)
		if err != nil {
			return err
		}
		url, err := req.GetProp(s.k.url)
		if err != nil {
			return err
		}
		headers, err := req.GetProp(s.k.headers)
		if err != nil {
			return err
		}
		rq, err := s.object("method", method, "url", url, "headers", headers)
		if err != nil {
			return err
		}
		detail, err := s.object("req", rq)
		if err != nil {
			return err
		}
		context, err := s.object("type", s.str.http, "name", s.str.httpRequest, "detail", detail)
		if err != nil {
			return err
		}
		if _, err := s.callFn(site(ssCtorObserve), this, s.startPerf, this, s.kServerResponseStatistics, context); err != nil {
			return err
		}
	}
	on, err := s.om.ih.traceEnabled()
	if err != nil {
		return err
	}
	if on {
		id, err := s.nextTraceID.Call(js.Value{})
		if err != nil {
			return err
		}
		if err := this.SetProp(s.k.traceEventID, id); err != nil {
			return err
		}
		if _, err := s.callFn(site(ssCtorTrace), this, s.traceBegin, s.str.serverRequest, id); err != nil {
			return err
		}
	}
	subs, err := s.subscribed(s.responseCreated)
	if err != nil || !subs {
		return err
	}
	msg, err := s.object("request", req, "response", this)
	if err != nil {
		return err
	}
	_, err = s.call(site(ssCtorPublish), this, s.responseCreated, s.k.publish, msg)
	return err
}

// ctorSite is the site of a call ServerResponse makes, in the frame of `new ServerResponse` for a
// receiver new made.
func ctorSite(site ssite, isNew bool) ssite {
	if isNew {
		return site + (ssNewObserve - ssCtorObserve)
	}
	return site
}

// getAt is o.k at site: the TypeError of a read of null or undefined is made in site's frame.
func (s *serverMod) getAt(site ssite, this, o js.Value, k js.PropKey) (v js.Value, err error) {
	if o.IsNullish() {
		err = s.in(site, this, func() error { return throwRead(s.r, o, k.Name()) })
		return v, err
	}
	return o.GetProp(k)
}

// observed is hasObserver('http'): the count of the performance observers of http entries, read where
// internal/perf/observe reads it.
func (s *serverMod) observed() (bool, error) {
	n, err := s.observerCounts.GetIndex(s.httpEntry)
	if err != nil {
		return false, err
	}
	f, err := n.ToNumber()
	return f > 0, err
}

// emitterValues sets values[:eeFields] to what EventEmitter.call(this) gives a response: a new
// _events, _eventsCount 0, the default of kCapture and no _maxListeners.
func (s *serverMod) emitterValues(values []js.Value) error {
	capture, err := s.proto.GetKey(s.kCapture)
	if err != nil {
		return err
	}
	events, err := s.r.NewObjectWithPrototype(s.om.null)
	if err != nil {
		return err
	}
	values[0], values[1], values[2], values[3], values[4] = events, s.r.Number(0), js.Value{}, s.r.Bool(false), capture
	return nil
}
