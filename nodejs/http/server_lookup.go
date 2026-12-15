package http

import (
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/events"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/stream"
)

// lookups finds what the module uses of node's other modules, and makes its symbols, strings and
// property keys.
func (s *serverMod) lookups() error {
	r := s.r
	for _, x := range []struct {
		module, path string
		dst          *js.Value
	}{
		{"net", "Server", &s.netServer},
		{"net", "Server.prototype", &s.netServerProto},
		{"net", "Socket.prototype", &s.netSocketProto},
		{"internal/util", "kEmptyObject", &s.kEmptyObject},
		{"internal/util", "promisify", &s.promisify},
		{"internal/errors", "ConnResetException", &s.connResetException},
		{"internal/errors", "codes.ERR_HTTP_SOCKET_ASSIGNED", &s.errSocketAssigned},
		{"internal/errors", "codes.ERR_HTTP_HEADERS_SENT", &s.errHeadersSent},
		{"internal/errors", "codes.ERR_HTTP_INVALID_STATUS_CODE", &s.errStatusCode},
		{"internal/errors", "codes.ERR_HTTP_REQUEST_TIMEOUT", &s.errRequestTimeout},
		{"internal/errors", "codes.ERR_HTTP_SOCKET_ENCODING", &s.errSocketEncoding},
		{"internal/errors", "codes.ERR_OUT_OF_RANGE", &s.errOutOfRange},
		{"internal/validators", "validateInteger", &s.validateInteger},
		{"internal/validators", "validateBoolean", &s.validateBoolean},
		{"internal/validators", "validateLinkHeaderValue", &s.validateLinkHeaderValue},
		{"internal/validators", "validateObject", &s.validateObject},
		{"internal/http", "traceBegin", &s.traceBegin},
		{"internal/http", "traceEnd", &s.traceEnd},
		{"internal/http", "getNextTraceEventId", &s.nextTraceID},
		{"internal/async_hooks", "defaultTriggerAsyncIdScope", &s.scopeID},
		{"internal/async_hooks", "getOrSetAsyncId", &s.getOrSetAsyncID},
		{"internal/perf/observe", "startPerf", &s.startPerf},
		{"internal/perf/observe", "stopPerf", &s.stopPerf},
		{"_http_common", "HTTPParser.REQUEST", &s.parserRequest},
		{"_http_common", "kIncomingMessage", &s.kIncomingMessage},
	} {
		v, err := builtin.Require(r, x.module)
		if err != nil {
			return err
		}
		for _, name := range strings.Split(x.path, ".") {
			if v, err = v.Get(name); err != nil {
				return err
			}
		}
		*x.dst = v.Keep()
	}
	tm, err := eventloop.TimersOf(r)
	if err != nil {
		return err
	}
	s.tm = tm
	perf, err := builtin.Binding(r, "performance")
	if err != nil {
		return err
	}
	if s.observerCounts, err = perf.Get("observerCounts"); err != nil {
		return err
	}
	s.observerCounts = s.observerCounts.Keep()
	constants, err := perf.Get("constants")
	if err != nil {
		return err
	}
	entry, err := constants.Get("NODE_PERFORMANCE_ENTRY_TYPE_HTTP")
	if err != nil {
		return err
	}
	if s.httpEntry, err = entry.ToInteger(); err != nil {
		return err
	}
	binding, err := builtin.Binding(r, "http_parser")
	if err != nil {
		return err
	}
	if s.connectionsList, err = binding.Get("ConnectionsList"); err != nil {
		return err
	}
	s.connectionsList = s.connectionsList.Keep()
	dc, err := builtin.Require(r, "diagnostics_channel")
	if err != nil {
		return err
	}
	channel, err := dc.Get("Channel")
	if err != nil {
		return err
	}
	if s.inactiveChannel, err = channel.Get("prototype"); err != nil {
		return err
	}
	s.inactiveChannel = s.inactiveChannel.Keep()
	for _, c := range []struct {
		dst  *js.Value
		name string
	}{
		{&s.requestStart, "http.server.request.start"}, {&s.responseCreated, "http.server.response.created"},
		{&s.responseFinish, "http.server.response.finish"},
	} {
		ch, err := invokeNamed(dc, "channel", s.im.str(c.name))
		if err != nil {
			return err
		}
		*c.dst = ch.Keep()
	}
	errorCtor, err := goutil.Global(r, "Error")
	if err != nil {
		return err
	}
	s.errorCtor = errorCtor.Keep()
	s.kUniqueHeaders = s.om.kUniqueHeaders
	s.kState = js.NewPrivate("http.server.state")
	_, s.kCapture, _ = events.InstanceSymbols(r)
	ee, err := builtin.Require(r, "events")
	if err != nil {
		return err
	}
	eeProto, err := ee.Get("prototype")
	if err != nil {
		return err
	}
	on, err := eeProto.GetProp(s.om.k.on)
	if err != nil {
		return err
	}
	body, _ := events.Method(r, on)
	s.eeOn = goutil.HostFn{V: on.Keep(), Fn: body, K: s.om.k.on}
	readable, err := s.im.readable.Get("prototype")
	if err != nil {
		return err
	}
	if on, err = readable.GetProp(s.om.k.on); err != nil {
		return err
	}
	if body, ok := stream.Method(r, on); ok {
		s.sockOn = goutil.HostFn{V: on.Keep(), Fn: body, K: s.om.k.on}
	}
	for _, sym := range []struct {
		dst  *js.Value
		desc string
	}{
		{&s.kServerResponse, "ServerResponse"}, {&s.kServerResponseStatistics, "ServerResponseStatistics"},
		{&s.kConnections, "http.server.connections"},
		{&s.kConnectionsCheckingInterval, "http.server.connectionsCheckingInterval"},
	} {
		v, err := r.NewSymbol(sym.desc)
		if err != nil {
			return err
		}
		*sym.dst = v.Keep()
	}
	if err := s.keys(); err != nil {
		return err
	}
	return s.strings()
}

// strings makes the strings the module passes to JavaScript.
func (s *serverMod) strings() error {
	st := &s.str
	for _, x := range []struct {
		dst *js.Value
		s   string
	}{
		{&st.aborted, "aborted"}, {&st.ascii, "ascii"},
		{&st.checkContinue, "checkContinue"}, {&st.checkExpectation, "checkExpectation"},
		{&st.clientError, "clientError"}, {&st.close, "close"}, {&st.closeValue, "close"},
		{&st.connect, "connect"}, {&st.connection, "connection"}, {&st.connectionHeader, "Connection"},
		{&st.continueLine, "HTTP/1.1 100 Continue\r\n\r\n"}, {&st.data, "data"}, {&st.drain, "drain"},
		{&st.dropRequest, "dropRequest"}, {&st.end, "end"}, {&st.error, "error"}, {&st.finish, "finish"},
		{&st.headers, "headers"}, {&st.headersTimeoutName, "headersTimeout"}, {&st.hints, "hints"},
		{&st.http, "http"}, {&st.httpIncoming, "HTTPINCOMINGMESSAGE"}, {&st.httpRequest, "HttpRequest"},
		{&st.insecureOpt, "options.insecureHTTPParser"}, {&st.intervalName, "connectionsCheckingInterval"},
		{&st.joinOpt, "options.joinDuplicateHeaders"}, {&st.keepAliveTimeoutName, "keepAliveTimeout"},
		{&st.leRequestTimeout, "<= requestTimeout"}, {&st.listening, "listening"},
		{&st.maxHeaderSize, "maxHeaderSize"}, {&st.options, "options"}, {&st.pause, "pause"},
		{&st.processingLine, "HTTP/1.1 102 Processing\r\n\r\n"},
		{&st.rejectOpt, "options.rejectNonStandardBodyWrites"}, {&st.request, "request"},
		{&st.requestTimeoutName, "requestTimeout"}, {&st.requireHostOpt, "options.requireHostHeader"},
		{&st.resume, "resume"}, {&st.serverRequest, "http.server.request"}, {&st.socket, "socket"},
		{&st.statusMessage, "statusMessage"}, {&st.timeout, "timeout"}, {&st.unknown, "unknown"},
		{&st.upgrade, "upgrade"}, {&st.write, "write"},
	} {
		v, err := s.r.Key(x.s)
		if err != nil {
			return err
		}
		*x.dst = v.Keep()
	}
	return nil
}

// keys makes the property keys of the module.
func (s *serverMod) keys() error {
	k := &s.k
	for _, p := range []struct {
		dst  *js.PropKey
		name string
	}{
		{&k.addListener, "addListener"}, {&k.all, "all"}, {&k.alloc, "alloc"}, {&k.assignSocket, "assignSocket"},
		{&k.close, "close"}, {&k.closeIdle, "closeIdleConnections"}, {&k.code, "code"}, {&k.complete, "complete"},
		{&k.connectionsCheckingInterval, "connectionsCheckingInterval"}, {&k.consume, "consume"},
		{&k.consumed, "_consumed"}, {&k.consuming, "_consuming"}, {&k.destroySoon, "destroySoon"},
		{&k.dump, "_dump"}, {&k.end, "end"}, {&k.execute, "execute"}, {&k.expect, "expect"},
		{&k.expectContinue, "_expect_continue"}, {&k.expired, "expired"}, {&k.finish, "finish"},
		{&k.getCurrentBuffer, "getCurrentBuffer"}, {&k.getHeaderNames, "getHeaderNames"}, {&k.handle, "_handle"},
		{&k.hasSubscribers, "hasSubscribers"}, {&k.headers, "headers"}, {&k.headersSent, "headersSent"},
		{&k.headersTimeout, "headersTimeout"}, {&k.host, "host"}, {&k.httpAllowHalfOpen, "httpAllowHalfOpen"},
		{&k.httpVersionMajor, "httpVersionMajor"}, {&k.httpVersionMinor, "httpVersionMinor"}, {&k.idle, "idle"},
		{&k.initialize, "initialize"}, {&k.insecureHTTPParser, "insecureHTTPParser"},
		{&k.isStreamBase, "isStreamBase"}, {&k.joinDuplicate, "joinDuplicateHeaders"},
		{&k.keepAliveTimeout, "keepAliveTimeout"}, {&k.length, "length"}, {&k.link, "link"},
		{&k.listenerCount, "listenerCount"}, {&k.maxHeadersCount, "maxHeadersCount"},
		{&k.maxHeaderSize, "maxHeaderSize"}, {&k.maxRequestsPerSocket, "maxRequestsPerSocket"},
		{&k.method, "method"}, {&k.needDrain, "needDrain"}, {&k.pause, "pause"}, {&k.paused, "_paused"},
		{&k.prependListener, "prependListener"}, {&k.prototype, "prototype"}, {&k.publish, "publish"},
		{&k.readableEnded, "readableEnded"}, {&k.readableFlowing, "readableFlowing"},
		{&k.readableState, "_readableState"}, {&k.reading, "reading"}, {&k.readStart, "readStart"},
		{&k.readStop, "readStop"}, {&k.rejectNonStandard, "rejectNonStandardBodyWrites"},
		{&k.removeHeader, "removeHeader"}, {&k.removeListener, "removeListener"}, {&k.req, "req"},
		{&k.requestTimeout, "requestTimeout"}, {&k.requireHostHeader, "requireHostHeader"},
		{&k.resume, "resume"}, {&k.resumeScheduled, "resumeScheduled"}, {&k.sent100, "_sent100"},
		{&k.server, "server"}, {&k.setEncoding, "setEncoding"}, {&k.setTimeout, "setTimeout"},
		{&k.slice, "slice"}, {&k.socket, "socket"}, {&k.statusMessage, "statusMessage"}, {&k.te, "te"},
		{&k.timeout, "timeout"}, {&k.traceEventID, "_traceEventId"}, {&k.typ, "type"},
		{&k.uniqueHeaders, "uniqueHeaders"}, {&k.unref, "unref"}, {&k.unrefTimer, "_unrefTimer"},
		{&k.upgrade, "upgrade"}, {&k.url, "url"}, {&k.writableEnded, "writableEnded"},
		{&k.writableHighWaterMark, "writableHighWaterMark"}, {&k.writableState, "_writableState"},
		{&k.writeContinue, "writeContinue"}, {&k.writeHead, "writeHead"},
	} {
		var err error
		if *p.dst, err = s.r.PropKey(p.name); err != nil {
			return err
		}
	}
	return nil
}
