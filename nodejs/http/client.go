package http

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/events"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// clientMod is node's "_http_client" (lib/_http_client.js, docs/85 step 4): ClientRequest and the
// listeners it puts on its socket and response, in Go. A request's state stays in its own
// properties, as node keeps it, on OutgoingMessage's fields.
type clientMod struct {
	r    *js.Runtime
	o    *outgoingMod
	c    *commonMod
	loop *eventloop.EventLoop
	dbg  *builtin.Debug
	ee   events.Emitter

	ctor, proto, agentMod, net, process, null, emptyObject, objectProto, errorCtor     js.Value
	urlCtor, urlToHTTPOptions, isURL, getTimerDuration, addAbortSignal, finished, once js.Value
	validateInteger, validateBoolean, objectAssign, defaultTriggerScope, bufferFrom    js.Value
	hasObserver, startPerf, stopPerf, isTraceEnabled, traceBegin, traceEnd, nextTrace  js.Value
	connReset, kClientStats, kError, kOutHeaders, kUniqueHeaders, kSocket              js.Value
	created, start, errCh, finish                                                      js.Value // diagnostics channels
	resourceCtor, resourceProto                                                        js.Value
	nop                                                                                js.Value

	socketCloseListener, socketErrorListener, socketOnEnd, socketOnData, ondrain, onIncoming js.Value
	responseOnEnd, responseOnTimeout, requestOnFinish, emitRequestTimeout, emitFreeNT        js.Value
	emitAbortNT, onSocketNT                                                                  js.Value

	getHeader goutil.HostFn
	str       clientStrings
	e         clientErrors
	k         clientKeys
	fr        [nCSites]js.FrameSite
	asr       js.FrameSite

	withTimeout, noTimeout              *js.ObjectTemplate // a request as the constructor leaves it
	resource                            *js.ObjectTemplate
	kLenientAll, kLenientNone, response js.Value
}

type clientStrings struct {
	timeout, socket, error, response, once, data, end, drain, close, free, connect, upgrade, agentRemove, base64 js.Value
	cont, information, finishEv, abort, setTimeout, setNoDelay, setKeepAlive, http, resourceType, render         js.Value
	host, hostHeader, authorization, expect, crlfHTTP, sp, colon, dflt, get, locahost, basic, aborted, hangup    js.Value
	connectM, hostLower, trace, slash, errorLower, setTimeoutName, http11, requestEv, lifecycle                  js.Value
}

type clientErrors struct {
	argType, invalidProtocol, unescaped, invalidToken, headersSent, assertion js.Value
}

type clientKeys struct {
	method, path, host, protocol, res, req, aborted, timeoutCb, upgradeOrConnect, parser, maxHeadersCount         js.PropKey
	reusedSocket, ended, socketPath, timeout, maxHeaderSize, insecureHTTPParser, joinDuplicate, hostname          js.PropKey
	port, defaultPort, setHost, setDefaultHeaders, signal, auth, headers, uniqueHeaders, createConnection         js.PropKey
	protocolOpt, defaultAgent, addRequest, keepAlive, maxSockets, options, constructor, globalAgent               js.PropKey
	removeListener, listenerCount, hasSubscribers, publish, getAsyncID, handle, destroySoon, end, connecting      js.PropKey
	setKeepAlive, setNoDelay, flush, dump, finish, execute, initialize, alloc, upgrade, complete, readable        js.PropKey
	statusCode, statusMessage, httpVersion, httpVersionMajor, httpVersionMinor, rawHeaders, traceEventID          js.PropKey
	storeHeader, onSocket, toString, from, hasObserver, code, message, length, parser2, readableFlowing           js.PropKey
	writableK, setTimeoutK, getHeadersK, emitK, resumeK, shouldKeepAliveK                                         js.PropKey
	pushK, destroyedK, errorKey, typeKey, requestKey, stack, slice, detail, response, urlK, nameK, deferToConnect js.PropKey
}

type clientKey struct{}

func init() {
	builtin.RegisterInternal("_http_client", loadClient)
}

func clientOf(r *js.Runtime) *clientMod {
	m, _ := r.Data(clientKey{}).(*clientMod)
	return m
}

func loadClient(r *js.Runtime, module js.Value) error {
	o, err := outgoingOf(r)
	if err != nil {
		return err
	}
	if _, err := builtin.Require(r, "_http_common"); err != nil {
		return err
	}
	c := &clientMod{r: r, o: o, c: commonOf(r), loop: eventloop.Get(r), dbg: builtin.Debuglog(r, "http"), ee: events.Of(r)}
	for i, s := range clientSites {
		c.fr[i] = r.FrameSite(s.name, "node:_http_client", s.line, s.column)
		if s.name == "parserOnIncomingClient" {
			c.fr[i] = r.MethodFrameSite(s.name, "onIncoming", "node:_http_client", s.line, s.column)
		}
	}
	c.asr = o.asr
	if err := c.lookups(); err != nil {
		return err
	}
	if err := c.functions(); err != nil {
		return err
	}
	if err := c.class(); err != nil {
		return err
	}
	if err := c.templates(); err != nil {
		return err
	}
	r.SetData(clientKey{}, c)
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := exports.Set("ClientRequest", c.ctor); err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// lookups finds what the module uses of node's other modules and makes its strings and keys.
func (c *clientMod) lookups() error {
	r := c.r
	var err error
	if c.process, err = goutil.Global(r, "process"); err != nil {
		return err
	}
	c.process = c.process.Keep()
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	errs, err := builtin.Require(r, "internal/errors")
	if err != nil {
		return err
	}
	codes, err := errs.Get("codes")
	if err != nil {
		return err
	}
	get := func(o js.Value, names ...string) (js.Value, error) {
		var err error
		for _, n := range names {
			if o, err = o.Get(n); err != nil {
				return js.Value{}, err
			}
		}
		return o.Keep(), nil
	}
	mod := func(name string) js.Value {
		if err != nil {
			return js.Value{}
		}
		var v js.Value
		v, err = builtin.Require(r, name)
		return v
	}
	url, util, timers, validators, perf, ihttp, hooks, strm, dc :=
		mod("internal/url"), mod("internal/util"), mod("internal/timers"), mod("internal/validators"),
		mod("internal/perf/observe"), mod("internal/http"), mod("internal/async_hooks"), mod("stream"),
		mod("diagnostics_channel")
	c.agentMod = mod("_http_agent")
	c.net = mod("net")
	if err != nil {
		return err
	}
	c.agentMod, c.net = c.agentMod.Keep(), c.net.Keep()
	for _, g := range []struct {
		dst  *js.Value
		o    js.Value
		path []string
	}{
		{&c.urlCtor, url, []string{"URL"}}, {&c.urlToHTTPOptions, url, []string{"urlToHttpOptions"}},
		{&c.isURL, url, []string{"isURL"}}, {&c.emptyObject, util, []string{"kEmptyObject"}},
		{&c.once, util, []string{"once"}}, {&c.getTimerDuration, timers, []string{"getTimerDuration"}},
		{&c.addAbortSignal, strm, []string{"addAbortSignal"}}, {&c.finished, strm, []string{"finished"}},
		{&c.validateInteger, validators, []string{"validateInteger"}},
		{&c.validateBoolean, validators, []string{"validateBoolean"}},
		{&c.hasObserver, perf, []string{"hasObserver"}}, {&c.startPerf, perf, []string{"startPerf"}},
		{&c.stopPerf, perf, []string{"stopPerf"}},
		{&c.isTraceEnabled, ihttp, []string{"isTraceHTTPEnabled"}}, {&c.traceBegin, ihttp, []string{"traceBegin"}},
		{&c.traceEnd, ihttp, []string{"traceEnd"}}, {&c.nextTrace, ihttp, []string{"getNextTraceEventId"}},
		{&c.kOutHeaders, ihttp, []string{"kOutHeaders"}},
		{&c.defaultTriggerScope, hooks, []string{"defaultTriggerAsyncIdScope"}},
		{&c.objectAssign, prim, []string{"ObjectAssign"}}, {&c.errorCtor, prim, []string{"Error"}},
		{&c.connReset, errs, []string{"ConnResetException"}},
		{&c.e.argType, codes, []string{"ERR_INVALID_ARG_TYPE"}},
		{&c.e.invalidProtocol, codes, []string{"ERR_INVALID_PROTOCOL"}},
		{&c.e.unescaped, codes, []string{"ERR_UNESCAPED_CHARACTERS"}},
		{&c.e.invalidToken, codes, []string{"ERR_INVALID_HTTP_TOKEN"}},
		{&c.e.headersSent, codes, []string{"ERR_HTTP_HEADERS_SENT"}},
	} {
		if *g.dst, err = get(g.o, g.path...); err != nil {
			return err
		}
	}
	channel, err := dc.Get("channel")
	if err != nil {
		return err
	}
	for _, ch := range []struct {
		dst  *js.Value
		name string
	}{
		{&c.created, "http.client.request.created"}, {&c.start, "http.client.request.start"},
		{&c.errCh, "http.client.request.error"}, {&c.finish, "http.client.response.finish"},
	} {
		v, err := channel.Call(dc, mustKey(r, ch.name))
		if err != nil {
			return err
		}
		*ch.dst = v.Keep()
	}
	c.null, c.nop = c.o.null, c.o.nop
	c.kSocket, c.kUniqueHeaders = c.o.kSocket, c.o.kUniqueHeaders
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{{&c.kClientStats, "ClientRequestStatistics"}, {&c.kError, "kError"}} {
		sym, err := r.NewSymbol(s.desc)
		if err != nil {
			return err
		}
		*s.dst = sym.Keep()
	}
	parser := c.c.parserCtor
	for _, l := range []struct {
		dst  *js.Value
		name string
	}{{&c.kLenientAll, "kLenientAll"}, {&c.kLenientNone, "kLenientNone"}, {&c.response, "RESPONSE"}} {
		v, err := parser.Get(l.name)
		if err != nil {
			return err
		}
		n, err := v.ToInt32()
		if err != nil {
			return err
		}
		*l.dst = r.Number(float64(n)).Keep()
	}
	o, err := r.NewObject()
	if err != nil {
		return err
	}
	if c.objectProto, err = o.Prototype(); err != nil {
		return err
	}
	c.objectProto = c.objectProto.Keep()
	st := &c.str
	for _, s := range []struct {
		dst *js.Value
		s   string
	}{
		{&st.timeout, "timeout"}, {&st.socket, "socket"}, {&st.error, "error"}, {&st.response, "response"},
		{&st.data, "data"}, {&st.end, "end"}, {&st.drain, "drain"}, {&st.close, "close"}, {&st.free, "free"},
		{&st.connect, "connect"}, {&st.upgrade, "upgrade"}, {&st.agentRemove, "agentRemove"},
		{&st.base64, "base64"}, {&st.cont, "continue"}, {&st.information, "information"},
		{&st.finishEv, "finish"}, {&st.abort, "abort"}, {&st.http, "http"},
		{&st.resourceType, "HTTPINCOMINGMESSAGE"}, {&st.render, "render"}, {&st.hostHeader, "Host"},
		{&st.host, "host"}, {&st.authorization, "Authorization"}, {&st.expect, "expect"},
		{&st.crlfHTTP, " HTTP/1.1\r\n"}, {&st.sp, " "}, {&st.colon, ":"}, {&st.dflt, "/"},
		{&st.get, "GET"}, {&st.locahost, "localhost"}, {&st.basic, "Basic "}, {&st.aborted, "aborted"},
		{&st.hangup, "socket hang up"}, {&st.connectM, "CONNECT"}, {&st.trace, "http.client.request"},
		{&st.errorLower, "error"}, {&st.http11, "HTTP/1.1"}, {&st.requestEv, "request"},
		{&st.setTimeout, "setTimeout"}, {&st.setNoDelay, "setNoDelay"}, {&st.setKeepAlive, "setKeepAlive"},
		{&st.lifecycle, "maxHeaderSize"}, {&st.once, "once"},
	} {
		v, err := r.Key(s.s)
		if err != nil {
			return err
		}
		*s.dst = v.Keep()
	}
	k := &c.k
	for _, p := range []struct {
		dst  *js.PropKey
		name string
	}{
		{&k.method, "method"}, {&k.path, "path"}, {&k.host, "host"}, {&k.protocol, "protocol"}, {&k.res, "res"},
		{&k.req, "req"}, {&k.aborted, "aborted"}, {&k.timeoutCb, "timeoutCb"},
		{&k.upgradeOrConnect, "upgradeOrConnect"}, {&k.parser, "parser"}, {&k.maxHeadersCount, "maxHeadersCount"},
		{&k.reusedSocket, "reusedSocket"}, {&k.ended, "_ended"}, {&k.socketPath, "socketPath"},
		{&k.timeout, "timeout"}, {&k.maxHeaderSize, "maxHeaderSize"}, {&k.insecureHTTPParser, "insecureHTTPParser"},
		{&k.joinDuplicate, "joinDuplicateHeaders"}, {&k.hostname, "hostname"}, {&k.port, "port"},
		{&k.defaultPort, "defaultPort"}, {&k.setHost, "setHost"}, {&k.setDefaultHeaders, "setDefaultHeaders"},
		{&k.signal, "signal"}, {&k.auth, "auth"}, {&k.headers, "headers"}, {&k.uniqueHeaders, "uniqueHeaders"},
		{&k.createConnection, "createConnection"}, {&k.defaultAgent, "_defaultAgent"},
		{&k.addRequest, "addRequest"}, {&k.keepAlive, "keepAlive"}, {&k.maxSockets, "maxSockets"},
		{&k.options, "options"}, {&k.constructor, "constructor"}, {&k.globalAgent, "globalAgent"},
		{&k.removeListener, "removeListener"}, {&k.listenerCount, "listenerCount"},
		{&k.hasSubscribers, "hasSubscribers"}, {&k.publish, "publish"}, {&k.getAsyncID, "getAsyncId"},
		{&k.handle, "_handle"}, {&k.destroySoon, "destroySoon"}, {&k.end, "end"}, {&k.connecting, "connecting"},
		{&k.setKeepAlive, "setKeepAlive"}, {&k.setNoDelay, "setNoDelay"}, {&k.flush, "_flush"},
		{&k.dump, "_dump"}, {&k.finish, "finish"}, {&k.execute, "execute"}, {&k.initialize, "initialize"},
		{&k.alloc, "alloc"}, {&k.upgrade, "upgrade"}, {&k.complete, "complete"}, {&k.readable, "readable"},
		{&k.statusCode, "statusCode"}, {&k.statusMessage, "statusMessage"}, {&k.httpVersion, "httpVersion"},
		{&k.httpVersionMajor, "httpVersionMajor"}, {&k.httpVersionMinor, "httpVersionMinor"},
		{&k.rawHeaders, "rawHeaders"}, {&k.traceEventID, "_traceEventId"}, {&k.storeHeader, "_storeHeader"},
		{&k.onSocket, "onSocket"}, {&k.toString, "toString"}, {&k.from, "from"}, {&k.hasObserver, "hasObserver"},
		{&k.code, "code"}, {&k.message, "message"}, {&k.length, "length"}, {&k.readableFlowing, "readableFlowing"},
		{&k.setTimeoutK, "setTimeout"}, {&k.getHeadersK, "getHeaders"}, {&k.emitK, "emit"},
		{&k.protocolOpt, "protocol"}, {&k.shouldKeepAliveK, "shouldKeepAlive"}, {&k.destroyedK, "destroyed"},
		{&k.writableK, "writable"}, {&k.pushK, "push"}, {&k.errorKey, "error"}, {&k.typeKey, "type"},
		{&k.requestKey, "request"}, {&k.stack, "stack"}, {&k.slice, "slice"}, {&k.detail, "detail"},
		{&k.response, "response"}, {&k.urlK, "url"}, {&k.nameK, "name"}, {&k.deferToConnect, "_deferToConnect"},
	} {
		var err error
		if *p.dst, err = r.PropKey(p.name); err != nil {
			return err
		}
	}
	return nil
}
