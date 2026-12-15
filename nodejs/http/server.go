package http

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/events"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// serverMod is node's "_http_server" (lib/_http_server.js, docs/85 step 3): ServerResponse, Server
// and the connection's parser and socket callbacks, in Go. A response is born from a template of its
// fields, and a request's path from the parser's onIncoming to 'finish' is Go calling Go. A
// connection's state is an object whose internal fields hold what node's `state` object and the
// functions it binds to it do.
type serverMod struct {
	r   *js.Runtime
	dbg *builtin.Debug
	ee  events.Emitter
	om  *outgoingMod
	cm  *commonMod
	im  *incomingMod
	tm  *eventloop.Timers

	// What the module uses of node's other modules.
	netServer, netServerProto, netSocketProto, kEmptyObject, promisify, errorCtor                              js.Value
	connResetException, errSocketAssigned, errHeadersSent, errStatusCode, errRequestTimeout                    js.Value
	errSocketEncoding, errOutOfRange, connectionsList, parserRequest                                           js.Value
	validateInteger, validateBoolean, validateLinkHeaderValue, validateObject                                  js.Value
	traceBegin, traceEnd, nextTraceID                                                                          js.Value
	scopeID, getOrSetAsyncID, startPerf, stopPerf                                                              js.Value
	requestStart, responseCreated, responseFinish, kIncomingMessage, kUniqueHeaders, inactiveChannel, kCapture js.Value
	observerCounts                                                                                             js.Value
	httpEntry                                                                                                  int64
	values                                                                                                     [44]js.Value // the fields of a response being born

	// What the module makes: its symbols, its exports and functions.
	kServerResponse, kServerResponseStatistics, kConnections, kConnectionsCheckingInterval js.Value
	badRequest, requestTimeout, headerTooLarge, extensionsTooLarge                         js.Value // the canned responses
	statusCodes, ctor, proto, serverCtor, asyncProto                                       js.Value
	socketOnError, socketOnTimeout, onSocketResume, onSocketPause, onServerResponseClose   js.Value
	emitCloseNTFn, clearIncomingFn, connListener, connInternal                             js.Value
	fnData, fnEnd, fnClose, fnDrain, fnIncoming, fnExecute, fnParserTimeout                js.Value
	kState                                                                                 js.Private
	socketSetEncoding, setupTracking, storeOptionsFn, preCloseFn, noop                     js.Value
	listenerWrap                                                                           [3]js.Value // on, addListener, prependListener
	assign, detach, writeHeadH, eeOn, sockOn                                               goutil.HostFn

	// The functions bound to a connection or a response, as templates of functions with the state as
	// their data, and the templates of the objects node makes.
	onPending, onFinish, onCheck          *js.FunctionTemplate
	response, responseFast, asyncTemplate *js.ObjectTemplate
	fields, fastFields                    []messageField

	str serverStrings
	k   serverKeys
	fr  [nSSites]js.FrameSite
}

type serverStrings struct {
	aborted, ascii, checkContinue, checkExpectation, clientError, close, closeValue, connect             js.Value
	connection, connectionHeader, continueLine, data, drain, dropRequest, end, error, finish, headers    js.Value
	headersTimeoutName, hints, http, httpIncoming, httpRequest, insecureOpt, intervalName, joinOpt       js.Value
	keepAliveTimeoutName, leRequestTimeout, listening, maxHeaderSize, options, pause, processingLine     js.Value
	rejectOpt, request, requestTimeoutName, requireHostOpt, resume, serverRequest, socket, statusMessage js.Value
	timeout, unknown, upgrade, write                                                                     js.Value
}

type serverKeys struct {
	addListener, all, alloc, assignSocket, close, closeIdle, code, complete, connectionsCheckingInterval   js.PropKey
	consume, consumed, consuming, destroySoon, dump, end, execute, expect, expectContinue, expired         js.PropKey
	finish, getCurrentBuffer, getHeaderNames, handle, hasSubscribers, headers, headersSent, headersTimeout js.PropKey
	host, httpAllowHalfOpen, httpVersionMajor, httpVersionMinor, idle, initialize, insecureHTTPParser      js.PropKey
	isStreamBase, joinDuplicate, keepAliveTimeout, length, link, listenerCount, maxHeadersCount            js.PropKey
	maxHeaderSize, maxRequestsPerSocket, method, needDrain, pause, paused, prependListener, prototype      js.PropKey
	publish, readableEnded, readableFlowing, readableState, reading, readStart, readStop                   js.PropKey
	rejectNonStandard, removeHeader, removeListener, req, requestTimeout, requireHostHeader, resume        js.PropKey
	resumeScheduled, sent100, server, setEncoding, setTimeout, slice, socket, statusMessage, te            js.PropKey
	timeout, traceEventID, uniqueHeaders, unref, unrefTimer, upgrade, url, writableEnded                   js.PropKey
	writableHighWaterMark, writableState, writeContinue, writeHead, typ                                    js.PropKey
}

type serverKey struct{}

func init() {
	builtin.RegisterInternal("_http_server", loadServer)
}

// serverOf is the runtime's _http_server, loaded.
func serverOf(r *js.Runtime) (*serverMod, error) {
	if m, ok := r.Data(serverKey{}).(*serverMod); ok {
		return m, nil
	}
	if _, err := builtin.Require(r, "_http_server"); err != nil {
		return nil, err
	}
	m, _ := r.Data(serverKey{}).(*serverMod)
	return m, nil
}

func loadServer(r *js.Runtime, module js.Value) error {
	om, err := outgoingOf(r)
	if err != nil {
		return err
	}
	if _, err := builtin.Require(r, "_http_common"); err != nil {
		return err
	}
	im, err := incomingOf(r)
	if err != nil {
		return err
	}
	s := &serverMod{r: r, dbg: builtin.Debuglog(r, "http"), ee: events.Of(r), om: om, cm: commonOf(r), im: im}
	for i, d := range serverSites {
		if key, ok := methodSites[ssite(i)]; ok {
			s.fr[i] = r.MethodFrameSite(d.name, key, "node:_http_server", d.line, d.column)
		} else {
			s.fr[i] = r.FrameSite(d.name, "node:_http_server", d.line, d.column)
		}
	}
	if err := s.lookups(); err != nil {
		return err
	}
	if err := s.functions(); err != nil {
		return err
	}
	if err := s.statusTable(); err != nil {
		return err
	}
	if err := s.asyncResourceClass(); err != nil {
		return err
	}
	if err := s.responseClass(); err != nil {
		return err
	}
	if err := s.serverClass(); err != nil {
		return err
	}
	r.SetData(serverKey{}, s)
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, e := range []struct {
		name string
		v    js.Value
	}{
		{"STATUS_CODES", s.statusCodes}, {"Server", s.serverCtor}, {"ServerResponse", s.ctor},
		{"setupConnectionsTracking", s.setupTracking}, {"storeHTTPOptions", s.storeOptionsFn},
		{"_connectionListener", s.connListener}, {"kServerResponse", s.kServerResponse},
		{"httpServerPreClose", s.preCloseFn}, {"kConnectionsCheckingInterval", s.kConnectionsCheckingInterval},
	} {
		if err := exports.Set(e.name, e.v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

// statusTable makes STATUS_CODES.
func (s *serverMod) statusTable() error {
	o, err := s.r.NewObject()
	if err != nil {
		return err
	}
	for _, c := range statusCodes {
		text, err := s.r.Key(c.text)
		if err != nil {
			return err
		}
		if err := o.SetIndex(int64(c.code), text); err != nil {
			return err
		}
	}
	s.statusCodes = o.Keep()
	return nil
}

// asyncResourceClass makes HTTPServerAsyncResource, whose instances are what a connection's parser
// is initialized with, and the template of their fields.
func (s *serverMod) asyncResourceClass() error {
	r := s.r
	ctor, err := r.NewLentConstructor("HTTPServerAsyncResource", func(c js.FunctionCall) (js.Value, error) {
		if err := c.This.SetProp(s.k.typ, c.Argument(0)); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, c.This.SetProp(s.k.socket, c.Argument(1))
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
	s.asyncProto = proto.Keep()
	s.asyncTemplate = r.NewObjectTemplate()
	for _, k := range []js.PropKey{s.k.typ, s.k.socket} {
		if err := s.asyncTemplate.Set(k.Value(), js.Value{}); err != nil {
			return err
		}
	}
	return nil
}

// bufferFrom is Buffer.from(str, 'ascii').
func (s *serverMod) bufferFrom(str string) (js.Value, error) {
	return buffer.New(s.r, []byte(str))
}
