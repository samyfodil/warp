package http

import (
	"errors"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/events"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/stream"
)

// outgoingMod is node's "_http_outgoing" (lib/_http_outgoing.js, docs/85 step 2): OutgoingMessage,
// validateHeaderName, validateHeaderValue and parseUniqueHeadersOption, in Go. A message's state
// stays in its own properties, as node keeps it, and the header block is built in Go.
type outgoingMod struct {
	r    *js.Runtime
	loop *eventloop.EventLoop
	ih   *ihttpMod
	dbg  *builtin.Debug
	ee   events.Emitter

	ctor, proto, stream, process, nop, crlf, null, empty, latin1, objectProto       js.Value
	kCorked, kSocket, kChunkedBuffer, kChunkedLength, kUniqueHeaders, kBytesWritten js.Value
	kErrored, kHighWaterMark, kReject, kOutHeaders, kNeedDrain, asyncID, rejection  js.Value
	captureStackTrace, objectKeys, objectValues, safeSet, bufferFrom                js.Value
	validateName, validateValue, parseUnique                                        js.Value
	emitErrorNT, onFinish, runCallbacks, corkNT, timeoutOnConnect, destroyOnConnect js.Value
	str                                                                             outgoingStrings

	send, writeRaw, flushOutput, setHeader, uncork, hasHeader, finish goutil.HostFn
	appendHeader, removeHeader, storeFn, flush                        goutil.HostFn
	message                                                           *js.ObjectTemplate // a message as the constructor leaves it
	fields                                                            []messageField     // message's keys (messageFields)

	e       outgoingErrors
	k       outgoingKeys
	fr      [nOSites]js.FrameSite
	asr     js.FrameSite        // internal/assert's throw
	buf     []byte              // the header block being built
	lowered map[string]js.Value // header names with an upper-case letter, to their lower case (lower)
}

type outgoingErrors struct {
	bodyNotAllowed, lengthMismatch, headersSent, trailerInvalid, argType, argValue  js.Value
	invalidChar, notImplemented, alreadyFinished, cannotPipe, destroyed, nullValues js.Value
	writeAfterEnd, assertion                                                        js.Value
	hiddenToken, hiddenValue, hiddenChar, hiddenArgType                             js.Value // the HideStackFramesError classes
}

type outgoingStrings struct {
	timeout, socket, finish, prefinish, drain, error, write, setCookie, transferEncoding, sep js.Value
	render, set, append, remove, implicit, name, headerName, trailerName, headerContent       js.Value
	trailerContent, chunk, headers, end, zeroChunk, chunkTypes, headerTypes, string, crlf     js.Value
}

type outgoingKeys struct {
	outputData, outputSize, writable, destroyed, last, chunkedEncoding, shouldKeepAlive     js.PropKey
	maxReached, defaultKeepAlive, useChunked, sendDate, removedConnection, removedContLen   js.PropKey
	removedTE, strictContentLength, contentLength, hasBody, trailer, finished, headerSent   js.PropKey
	closed, header, keepAliveTimeout, onPendingData, highWaterMark, rejectNonStandard       js.PropKey
	statusCode, agent, maxRequestsPerSocket, cork, uncork, setTimeout, destroy, on, once    js.PropKey
	write, implicitHeader, socket, writableLength, writableHighWaterMark, writableCorked    js.PropKey
	httpMessage, hadError, writableState, corked, data, encoding, callback, length, keys    js.PropKey
	get, getHeaders, nextTick, has, add, join, toLowerCase, emit, unshift, byteLength, name js.PropKey
	withoutStackTrace, toString, push, writableFinished, events, eventsCount, maxListeners  js.PropKey
}

type outgoingKey struct{}

func init() {
	builtin.RegisterInternal("_http_outgoing", loadOutgoing)
}

// osite is a call of _http_outgoing that may run JavaScript or makes an error, at node's position:
// Go runs it in the frame node's function has there.
type osite uint8

const (
	oSetCork osite = iota
	oSetUncork
	oRenderSent
	oCork
	oUncork
	oUncorkAssert
	oUncorkLen
	oUncorkCRLF
	oUncorkChunk
	oUncorkLength
	oUncorkEnd
	oCallbacks
	oTimeoutOn
	oTimeoutOnce
	oTimeoutLater
	oTimeoutSocket
	oDestroySocket
	oDestroyOnce
	oDestroyLater
	oSendPending
	oSendRaw
	oRawFlush
	oRawWrite
	oRawPending
	oStoreOwn
	oStoreEntries
	oStoreArgValue
	oStorePairs
	oStoreObject
	oStoreDate
	oStoreTrailer
	oStoreExpect
	oProcessName
	oProcessFromEach
	oProcessFrom
	oProcessUnique
	oProcessEach
	oProcessJoin
	oProcessStore
	oStoreValue
	oParseUnique
	oParseUniqueLower
	oSetSent
	oSetName
	oSetValue
	oSetsSent
	oSetsType
	oSetsIter
	oSetsNext
	oSetsClose
	oSetsEntry
	oSetsHeader
	oSetsCookies
	oAppendSent
	oAppendName
	oAppendValue
	oAppendSet
	oGetName
	oHasName
	oRemoveName
	oRemoveSent
	oImplicit
	oWrite
	oErrorNTCallback
	oErrorNTEmit
	oStrictHas
	oWNull
	oWType
	oWAfterEnd
	oWDestroyed
	oWStrict
	oWMismatch
	oWImplicit
	oWNotAllowed
	oWCork
	oWLen
	oWCRLF
	oWChunk
	oWEnd
	oWSend
	oCorkNT
	oTrailersKeys
	oTrailersName
	oTrailersUnique
	oTrailersCharEach
	oTrailersJoin
	oTrailersChar
	oOnFinish
	oEndAfterEnd
	oEndCork
	oEndWrite
	oEndOn
	oEndFinishedNew
	oEndFinishedCb
	oEndCorkHeader
	oEndImplicit
	oEndOnce
	oEndStrict
	oEndMismatch
	oEndChunked
	oEndSend
	oEndUncorkSocket
	oEndUncork
	oEndFinish
	oFinishAssert
	oFinishEmit
	oFlushOutput
	oFlushFinish
	oFlushDrain
	oOutCork
	oOutWrite
	oOutUncork
	oOutPending
	oFlushHeadersImplicit
	oFlushHeadersSend
	oPipeNew
	oPipeEmit
	oRejection
	oHeadersGet
	nOSites
)

// outgoingSites are the sites' functions and positions in node v23.11.1's lib/_http_outgoing.js. A
// name with a dot is V8's inferred name of a function assigned to a prototype, shown as it is.
var outgoingSites = [nOSites]struct {
	name         string
	line, column int
}{
	oSetCork: {"set", 252, 12}, oSetUncork: {"set", 253, 22},
	oRenderSent: {"_renderHeaders", 297, 11},
	oCork:       {"OutgoingMessage.cork", 318, 19},
	oUncork:     {"OutgoingMessage.uncork", 325, 19}, oUncorkAssert: {"OutgoingMessage.uncork", 335, 3},
	oUncorkLen: {"OutgoingMessage.uncork", 338, 8}, oUncorkCRLF: {"OutgoingMessage.uncork", 339, 8},
	oUncorkChunk: {"OutgoingMessage.uncork", 341, 10}, oUncorkLength: {"OutgoingMessage.uncork", 347, 40},
	oUncorkEnd: {"OutgoingMessage.uncork", 347, 8}, oCallbacks: {"", 349, 7},
	oTimeoutOn: {"setTimeout", 360, 10}, oTimeoutOnce: {"setTimeout", 364, 10},
	oTimeoutLater: {"socketSetTimeoutOnConnect", 365, 14}, oTimeoutSocket: {"setTimeout", 368, 19},
	oDestroySocket: {"destroy", 386, 19}, oDestroyOnce: {"destroy", 388, 10},
	oDestroyLater: {"socketDestroyOnConnect", 389, 14},
	oSendPending:  {"_send", 416, 12}, oSendRaw: {"_send", 420, 15},
	oRawFlush: {"_writeRaw", 440, 12}, oRawWrite: {"_writeRaw", 443, 17}, oRawPending: {"_writeRaw", 448, 8},
	oStoreOwn: {"_storeHeader", 471, 9}, oStoreEntries: {"_storeHeader", 477, 11},
	oStoreArgValue: {"_storeHeader", 481, 17}, oStorePairs: {"_storeHeader", 485, 11},
	oStoreObject: {"_storeHeader", 491, 11}, oStoreDate: {"_storeHeader", 501, 26},
	oStoreTrailer: {"_storeHeader", 579, 11},
	oStoreExpect:  {"_storeHeader", 587, 26},
	oProcessName:  {"processHeader", 592, 5}, oProcessFromEach: {"processHeader", 602, 27},
	oProcessFrom: {"processHeader", 605, 22}, oProcessUnique: {"processHeader", 612, 55},
	oProcessEach: {"processHeader", 617, 9}, oProcessJoin: {"processHeader", 620, 19},
	oProcessStore: {"processHeader", 622, 3},
	oStoreValue:   {"storeHeader", 627, 5},
	oParseUnique:  {"parseUniqueHeadersOption", 691, 12}, oParseUniqueLower: {"parseUniqueHeadersOption", 691, 27},
	oSetSent: {"setHeader", 699, 11}, oSetName: {"setHeader", 701, 3}, oSetValue: {"setHeader", 702, 3},
	oSetsSent: {"setHeaders", 714, 11}, oSetsType: {"setHeaders", 724, 11}, oSetsIter: {"setHeaders", 735, 38},
	oSetsNext: {"setHeaders", 735, 33}, oSetsClose: {"setHeaders", 735, 3}, oSetsEntry: {"setHeaders", 735, 19},
	oSetsHeader: {"setHeaders", 744, 10}, oSetsCookies: {"setHeaders", 747, 10},
	oAppendSent: {"appendHeader", 755, 11}, oAppendName: {"appendHeader", 757, 3},
	oAppendValue: {"appendHeader", 758, 3}, oAppendSet: {"appendHeader", 763, 17},
	oGetName: {"getHeader", 785, 3}, oHasName: {"hasHeader", 838, 3},
	oRemoveName: {"removeHeader", 845, 3}, oRemoveSent: {"removeHeader", 848, 11},
	oImplicit:        {"_implicitHeader", 875, 9},
	oWrite:           {"write", 904, 15},
	oErrorNTCallback: {"emitErrorNt", 925, 3}, oErrorNTEmit: {"emitErrorNt", 927, 9},
	oStrictHas: {"strictContentLength", 938, 10},
	oWNull:     {"write_", 947, 11}, oWType: {"write_", 949, 11}, oWAfterEnd: {"write_", 955, 11},
	oWDestroyed: {"write_", 957, 11}, oWStrict: {"write_", 975, 7}, oWMismatch: {"write_", 978, 13},
	oWImplicit: {"write_", 989, 9}, oWNotAllowed: {"write_", 994, 13}, oWCork: {"write_", 1004, 16},
	oWLen: {"write_", 1016, 11}, oWCRLF: {"write_", 1017, 11}, oWChunk: {"write_", 1018, 11},
	oWEnd: {"write_", 1019, 17}, oWSend: {"write_", 1022, 15},
	oCorkNT:       {"connectionCorkNT", 1031, 8},
	oTrailersKeys: {"addTrailers", 1036, 16}, oTrailersName: {"addTrailers", 1050, 5},
	oTrailersUnique: {"addTrailers", 1056, 55}, oTrailersCharEach: {"addTrailers", 1061, 17},
	oTrailersJoin: {"addTrailers", 1067, 23}, oTrailersChar: {"addTrailers", 1072, 15},
	oOnFinish:    {"onFinish", 1081, 10},
	oEndAfterEnd: {"end", 1097, 15}, oEndCork: {"end", 1103, 21}, oEndWrite: {"end", 1106, 5},
	oEndOn: {"end", 1110, 14}, oEndFinishedNew: {"end", 1112, 18}, oEndFinishedCb: {"end", 1112, 9},
	oEndCorkHeader: {"end", 1118, 21}, oEndImplicit: {"end", 1122, 10}, oEndOnce: {"end", 1126, 10},
	oEndStrict: {"end", 1128, 7}, oEndMismatch: {"end", 1129, 11}, oEndChunked: {"end", 1135, 10},
	oEndSend: {"end", 1137, 10}, oEndUncorkSocket: {"end", 1145, 19}, oEndUncork: {"end", 1148, 8},
	oEndFinish:    {"end", 1158, 10},
	oFinishAssert: {"_finish", 1168, 3}, oFinishEmit: {"_finish", 1169, 8},
	oFlushOutput: {"_flush", 1197, 22}, oFlushFinish: {"_flush", 1201, 12}, oFlushDrain: {"_flush", 1204, 12},
	oOutCork: {"_flushOutput", 1215, 10}, oOutWrite: {"_flushOutput", 1223, 18},
	oOutUncork: {"_flushOutput", 1225, 10}, oOutPending: {"_flushOutput", 1228, 8},
	oFlushHeadersImplicit: {"flushHeaders", 1237, 10}, oFlushHeadersSend: {"flushHeaders", 1241, 8},
	oPipeNew: {"pipe", 1246, 22}, oPipeEmit: {"pipe", 1246, 8},
	oRejection:  {"OutgoingMessage.<computed>", 1251, 8},
	oHeadersGet: {"", 217, 17},
}

// outgoingOf is the runtime's _http_outgoing, loaded.
func outgoingOf(r *js.Runtime) (*outgoingMod, error) {
	if m, ok := r.Data(outgoingKey{}).(*outgoingMod); ok {
		return m, nil
	}
	if _, err := builtin.Require(r, "_http_outgoing"); err != nil {
		return nil, err
	}
	m, _ := r.Data(outgoingKey{}).(*outgoingMod)
	return m, nil
}

func loadOutgoing(r *js.Runtime, module js.Value) error {
	m := &outgoingMod{r: r, loop: eventloop.Get(r), dbg: builtin.Debuglog(r, "http"), ee: events.Of(r)}
	for i, s := range outgoingSites {
		m.fr[i] = r.FrameSite(s.name, "node:_http_outgoing", s.line, s.column)
	}
	m.asr = r.FrameSite("assert", "node:internal/assert", 11, 11)
	if err := m.lookups(); err != nil {
		return err
	}
	if err := m.functions(); err != nil {
		return err
	}
	if err := m.class(); err != nil {
		return err
	}
	if err := m.messageTemplate(); err != nil {
		return err
	}
	r.SetData(outgoingKey{}, m)
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, e := range []struct {
		name string
		v    js.Value
	}{
		{"kHighWaterMark", m.kHighWaterMark}, {"kUniqueHeaders", m.kUniqueHeaders},
		{"parseUniqueHeadersOption", m.parseUnique}, {"validateHeaderName", m.validateName},
		{"validateHeaderValue", m.validateValue}, {"OutgoingMessage", m.ctor},
	} {
		if err := exports.Set(e.name, e.v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

// lookups finds what the module uses of node's other modules, and makes its symbols, strings and
// property keys.
func (m *outgoingMod) lookups() error {
	r := m.r
	var err error
	if m.stream, err = builtin.Require(r, "stream"); err != nil {
		return err
	}
	m.stream = m.stream.Keep()
	if m.process, err = goutil.Global(r, "process"); err != nil {
		return err
	}
	m.process = m.process.Keep()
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
	ev, err := builtin.Require(r, "events")
	if err != nil {
		return err
	}
	ihttp, err := builtin.Require(r, "internal/http")
	if err != nil {
		return err
	}
	if m.ih, err = ihttpOf(r); err != nil {
		return err
	}
	hooks, err := builtin.Require(r, "internal/async_hooks")
	if err != nil {
		return err
	}
	symbols, err := hooks.Get("symbols")
	if err != nil {
		return err
	}
	buf, err := buffer.Constructor(r)
	if err != nil {
		return err
	}
	for _, g := range []struct {
		dst  *js.Value
		o    js.Value
		path []string
	}{
		{&m.kOutHeaders, ihttp, []string{"kOutHeaders"}},
		{&m.kNeedDrain, ihttp, []string{"kNeedDrain"}}, {&m.asyncID, symbols, []string{"async_id_symbol"}},
		{&m.rejection, ev, []string{"captureRejectionSymbol"}},
		{&m.captureStackTrace, prim, []string{"ErrorCaptureStackTrace"}},
		{&m.objectKeys, prim, []string{"ObjectKeys"}}, {&m.objectValues, prim, []string{"ObjectValues"}},
		{&m.safeSet, prim, []string{"SafeSet"}}, {&m.bufferFrom, buf, []string{"from"}},
		{&m.e.bodyNotAllowed, codes, []string{"ERR_HTTP_BODY_NOT_ALLOWED"}},
		{&m.e.lengthMismatch, codes, []string{"ERR_HTTP_CONTENT_LENGTH_MISMATCH"}},
		{&m.e.headersSent, codes, []string{"ERR_HTTP_HEADERS_SENT"}},
		{&m.e.trailerInvalid, codes, []string{"ERR_HTTP_TRAILER_INVALID"}},
		{&m.e.argType, codes, []string{"ERR_INVALID_ARG_TYPE"}},
		{&m.e.argValue, codes, []string{"ERR_INVALID_ARG_VALUE"}},
		{&m.e.invalidChar, codes, []string{"ERR_INVALID_CHAR"}},
		{&m.e.notImplemented, codes, []string{"ERR_METHOD_NOT_IMPLEMENTED"}},
		{&m.e.alreadyFinished, codes, []string{"ERR_STREAM_ALREADY_FINISHED"}},
		{&m.e.cannotPipe, codes, []string{"ERR_STREAM_CANNOT_PIPE"}},
		{&m.e.destroyed, codes, []string{"ERR_STREAM_DESTROYED"}},
		{&m.e.nullValues, codes, []string{"ERR_STREAM_NULL_VALUES"}},
		{&m.e.writeAfterEnd, codes, []string{"ERR_STREAM_WRITE_AFTER_END"}},
		{&m.e.assertion, codes, []string{"ERR_INTERNAL_ASSERTION"}},
		{&m.e.hiddenToken, codes, []string{"ERR_INVALID_HTTP_TOKEN", "HideStackFramesError"}},
		{&m.e.hiddenValue, codes, []string{"ERR_HTTP_INVALID_HEADER_VALUE", "HideStackFramesError"}},
		{&m.e.hiddenChar, codes, []string{"ERR_INVALID_CHAR", "HideStackFramesError"}},
		{&m.e.hiddenArgType, codes, []string{"ERR_INVALID_ARG_TYPE", "HideStackFramesError"}},
	} {
		v := g.o
		for _, p := range g.path {
			if v, err = v.Get(p); err != nil {
				return err
			}
		}
		*g.dst = v.Keep()
	}
	if m.crlf, err = buffer.New(r, []byte("\r\n")); err != nil {
		return err
	}
	m.crlf = m.crlf.Keep()
	if m.null, err = r.ToValue(nil); err != nil {
		return err
	}
	o, err := r.NewObject()
	if err != nil {
		return err
	}
	if m.objectProto, err = o.Prototype(); err != nil {
		return err
	}
	m.objectProto = m.objectProto.Keep()
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{
		{&m.kCorked, "corked"}, {&m.kSocket, "kSocket"}, {&m.kChunkedBuffer, "kChunkedBuffer"},
		{&m.kChunkedLength, "kChunkedLength"}, {&m.kUniqueHeaders, "kUniqueHeaders"},
		{&m.kBytesWritten, "kBytesWritten"}, {&m.kErrored, "errored"}, {&m.kHighWaterMark, "kHighWaterMark"},
		{&m.kReject, "kRejectNonStandardBodyWrites"},
	} {
		sym, err := r.NewSymbol(s.desc)
		if err != nil {
			return err
		}
		*s.dst = sym.Keep()
	}
	st := &m.str
	for _, s := range []struct {
		dst *js.Value
		s   string
	}{
		{&m.empty, ""}, {&m.latin1, "latin1"}, {&st.timeout, "timeout"}, {&st.socket, "socket"},
		{&st.finish, "finish"}, {&st.prefinish, "prefinish"}, {&st.drain, "drain"}, {&st.error, "error"},
		{&st.write, "write"}, {&st.setCookie, "set-cookie"}, {&st.transferEncoding, "transfer-encoding"},
		{&st.sep, "; "}, {&st.render, "render"}, {&st.set, "set"}, {&st.append, "append"},
		{&st.remove, "remove"}, {&st.implicit, "_implicitHeader()"}, {&st.name, "name"},
		{&st.headerName, "Header name"}, {&st.trailerName, "Trailer name"},
		{&st.headerContent, "header content"}, {&st.trailerContent, "trailer content"},
		{&st.chunk, "chunk"}, {&st.headers, "headers"}, {&st.end, "end"}, {&st.zeroChunk, "0\r\n"},
		{&st.string, "string"}, {&st.crlf, "\r\n"},
	} {
		v, err := r.Key(s.s)
		if err != nil {
			return err
		}
		*s.dst = v.Keep()
	}
	for _, a := range []struct {
		dst   *js.Value
		items []string
	}{{&st.chunkTypes, []string{"string", "Buffer", "Uint8Array"}}, {&st.headerTypes, []string{"Headers", "Map"}}} {
		v, err := r.ToValue(a.items)
		if err != nil {
			return err
		}
		*a.dst = v.Keep()
	}
	return m.keys()
}

func (m *outgoingMod) keys() error {
	k := &m.k
	for _, p := range []struct {
		dst  *js.PropKey
		name string
	}{
		{&k.outputData, "outputData"}, {&k.outputSize, "outputSize"}, {&k.writable, "writable"},
		{&k.destroyed, "destroyed"}, {&k.last, "_last"}, {&k.chunkedEncoding, "chunkedEncoding"},
		{&k.shouldKeepAlive, "shouldKeepAlive"}, {&k.maxReached, "maxRequestsOnConnectionReached"},
		{&k.defaultKeepAlive, "_defaultKeepAlive"}, {&k.useChunked, "useChunkedEncodingByDefault"},
		{&k.sendDate, "sendDate"}, {&k.removedConnection, "_removedConnection"},
		{&k.removedContLen, "_removedContLen"}, {&k.removedTE, "_removedTE"},
		{&k.strictContentLength, "strictContentLength"}, {&k.contentLength, "_contentLength"},
		{&k.hasBody, "_hasBody"}, {&k.trailer, "_trailer"}, {&k.finished, "finished"},
		{&k.headerSent, "_headerSent"}, {&k.closed, "_closed"}, {&k.header, "_header"},
		{&k.keepAliveTimeout, "_keepAliveTimeout"}, {&k.onPendingData, "_onPendingData"},
		{&k.highWaterMark, "highWaterMark"}, {&k.rejectNonStandard, "rejectNonStandardBodyWrites"},
		{&k.statusCode, "statusCode"}, {&k.agent, "agent"}, {&k.maxRequestsPerSocket, "_maxRequestsPerSocket"},
		{&k.cork, "cork"}, {&k.uncork, "uncork"}, {&k.setTimeout, "setTimeout"}, {&k.destroy, "destroy"},
		{&k.on, "on"}, {&k.once, "once"}, {&k.write, "write"}, {&k.implicitHeader, "_implicitHeader"},
		{&k.socket, "socket"}, {&k.writableLength, "writableLength"},
		{&k.writableHighWaterMark, "writableHighWaterMark"}, {&k.writableCorked, "writableCorked"},
		{&k.httpMessage, "_httpMessage"}, {&k.hadError, "_hadError"}, {&k.writableState, "_writableState"},
		{&k.corked, "corked"}, {&k.data, "data"}, {&k.encoding, "encoding"}, {&k.callback, "callback"},
		{&k.length, "length"}, {&k.keys, "keys"}, {&k.get, "get"}, {&k.getHeaders, "getHeaders"},
		{&k.nextTick, "nextTick"}, {&k.has, "has"}, {&k.add, "add"}, {&k.join, "join"},
		{&k.toLowerCase, "toLowerCase"}, {&k.emit, "emit"}, {&k.unshift, "unshift"},
		{&k.byteLength, "byteLength"}, {&k.name, "name"}, {&k.withoutStackTrace, "withoutStackTrace"},
		{&k.toString, "toString"}, {&k.push, "push"}, {&k.writableFinished, "writableFinished"},
		{&k.events, "_events"}, {&k.eventsCount, "_eventsCount"}, {&k.maxListeners, "_maxListeners"},
	} {
		var err error
		if *p.dst, err = m.r.PropKey(p.name); err != nil {
			return err
		}
	}
	return nil
}

// functions makes the module's functions that are no method: the exported validators and
// parseUniqueHeadersOption, nop, and the functions node makes for a call (a bound onFinish, a
// 'socket' listener, ...), made here once and bound to each call's state.
func (m *outgoingMod) functions() error {
	r := m.r
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&m.nop, "nop", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil }},
		{&m.emitErrorNT, "emitErrorNt", 3, m.emitErrorNTJS},
		{&m.onFinish, "onFinish", 1, m.onFinishJS},
		{&m.runCallbacks, "", 2, m.runCallbacksJS},
		{&m.corkNT, "connectionCorkNT", 1, m.corkNTJS},
		{&m.timeoutOnConnect, "socketSetTimeoutOnConnect", 3, m.timeoutOnConnectJS},
		{&m.destroyOnConnect, "socketDestroyOnConnect", 3, m.destroyOnConnectJS},
	} {
		v, err := r.NewLentMethod(f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		*f.dst = v.Keep()
	}
	for _, v := range []struct {
		dst   *js.Value
		check func(c js.FunctionCall, hide bool) (js.Value, error)
	}{
		{&m.validateName, func(c js.FunctionCall, hide bool) (js.Value, error) {
			return js.Value{}, m.checkName(c.Argument(0), c.Argument(1), hide)
		}},
		{&m.validateValue, func(c js.FunctionCall, hide bool) (js.Value, error) {
			return js.Value{}, m.checkValue(c.Argument(0), c.Argument(1), hide)
		}},
	} {
		check := v.check
		inner, err := r.NewLentMethod("", 2, func(c js.FunctionCall) (js.Value, error) { return check(c, false) })
		if err != nil {
			return err
		}
		wrapped, err := m.plainFunction("wrappedFn", 0, func(c js.FunctionCall) (js.Value, error) { return check(c, true) })
		if err != nil {
			return err
		}
		if err := wrapped.SetProp(m.k.withoutStackTrace, inner); err != nil {
			return err
		}
		*v.dst = wrapped.Keep()
	}
	parse, err := m.plainFunction("parseUniqueHeadersOption", 1, m.parseUniqueJS)
	if err != nil {
		return err
	}
	m.parseUnique = parse.Keep()
	return nil
}

// plainFunction is `function name(...)` of length length: a function with a prototype, that `new`
// calls too.
func (m *outgoingMod) plainFunction(name string, length int, fn js.Func) (js.Value, error) {
	f, err := m.r.NewLentConstructor(name, fn)
	if err != nil {
		return js.Value{}, err
	}
	return f, f.DefineDataProperty("length", m.r.Number(float64(length)), false, false, true)
}

// class makes OutgoingMessage and its prototype, whose properties come in node's order.
func (m *outgoingMod) class() error {
	r := m.r
	ctor, err := r.NewLentConstructor("OutgoingMessage", m.construct)
	if err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("length", r.Number(1), false, false, true); err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	m.ctor, m.proto = ctor.Keep(), proto.Keep()
	streamProto, err := m.stream.Get("prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(streamProto); err != nil {
		return err
	}
	if err := ctor.SetPrototype(m.stream); err != nil {
		return err
	}
	type accessor struct {
		name               string
		get, set           js.Func
		getName, setName   string
		enumerable, deprec bool
	}
	accessors := func(as ...accessor) error {
		for _, a := range as {
			g, err := r.NewLentMethod(a.getName, 0, a.get)
			if err != nil {
				return err
			}
			var s js.Value
			if a.set != nil {
				if s, err = r.NewLentMethod(a.setName, 1, a.set); err != nil {
					return err
				}
			}
			if a.deprec {
				msg := "OutgoingMessage.prototype." + a.name + " is deprecated"
				if g, err = m.deprecate(g, msg); err != nil {
					return err
				}
				if s, err = m.deprecate(s, msg); err != nil {
					return err
				}
			}
			if err := proto.DefineAccessorProperty(a.name, g, s, a.enumerable, a.enumerable); err != nil {
				return err
			}
		}
		return nil
	}
	methods := func(ms ...struct {
		name   string
		length int
		fn     js.Func
		host   *goutil.HostFn
	}) error {
		for _, mt := range ms {
			name := mt.name
			if name == "cork" || name == "uncork" {
				name = ""
			}
			f, err := r.NewLentMethod(name, mt.length, mt.fn)
			if err != nil {
				return err
			}
			if mt.host != nil {
				*mt.host = goutil.HostFn{V: f.Keep(), Fn: mt.fn}
				if mt.host.K, err = r.PropKey(mt.name); err != nil {
					return err
				}
			}
			if err := proto.DefineDataProperty(mt.name, f, true, true, true); err != nil {
				return err
			}
		}
		return nil
	}
	type method = struct {
		name   string
		length int
		fn     js.Func
		host   *goutil.HostFn
	}
	if err := accessors(
		accessor{name: "errored", getName: "get", get: m.erroredJS},
		accessor{name: "closed", getName: "get", get: m.closedJS},
		accessor{name: "writableFinished", getName: "get", get: m.writableFinishedJS},
		accessor{name: "writableObjectMode", getName: "get", get: func(js.FunctionCall) (js.Value, error) {
			return r.Bool(false), nil
		}},
		accessor{name: "writableLength", getName: "get", get: m.writableLengthJS},
		accessor{name: "writableHighWaterMark", getName: "get", get: m.writableHighWaterMarkJS},
		accessor{name: "writableCorked", getName: "get", get: m.writableCorkedJS},
		accessor{name: "_headers", get: m.headersGetJS, set: m.headersSetJS, deprec: true},
		accessor{name: "connection", getName: "get", get: m.socketGetJS, setName: "set", set: m.connectionSetJS},
		accessor{name: "socket", getName: "get", get: m.socketGetJS, setName: "set", set: m.socketSetJS},
		accessor{name: "_headerNames", get: m.headerNamesGetJS, set: m.headerNamesSetJS, deprec: true},
	); err != nil {
		return err
	}
	if err := methods(
		method{"_renderHeaders", 0, m.renderHeadersJS, nil}, method{"cork", 0, m.corkJS, nil},
		method{"uncork", 0, m.uncorkJS, &m.uncork}, method{"setTimeout", 2, m.setTimeoutJS, nil},
		method{"destroy", 1, m.destroyJS, nil}, method{"_send", 4, m.sendJS, &m.send},
		method{"_writeRaw", 4, m.writeRawJS, &m.writeRaw}, method{"_storeHeader", 2, m.storeHeaderJS, &m.storeFn},
		method{"setHeader", 2, m.setHeaderJS, &m.setHeader}, method{"setHeaders", 1, m.setHeadersJS, nil},
		method{"appendHeader", 2, m.appendHeaderJS, &m.appendHeader}, method{"getHeader", 1, m.getHeaderJS, nil},
		method{"getHeaderNames", 0, m.getHeaderNamesJS, nil},
		method{"getRawHeaderNames", 0, m.getRawHeaderNamesJS, nil},
		method{"getHeaders", 0, m.getHeadersJS, nil}, method{"hasHeader", 1, m.hasHeaderJS, &m.hasHeader},
		method{"removeHeader", 1, m.removeHeaderJS, &m.removeHeader}, method{"_implicitHeader", 0, m.implicitHeaderJS, nil},
	); err != nil {
		return err
	}
	if err := accessors(
		accessor{name: "headersSent", getName: "get", get: m.headersSentJS, enumerable: true},
		accessor{name: "writableEnded", getName: "get", get: m.writableEndedJS},
		accessor{name: "writableNeedDrain", getName: "get", get: m.writableNeedDrainJS},
	); err != nil {
		return err
	}
	if err := methods(
		method{"write", 3, m.writeJS, nil}, method{"addTrailers", 1, m.addTrailersJS, nil},
		method{"end", 3, m.endJS, nil}, method{"_finish", 0, m.finishJS, &m.finish},
		method{"_flush", 0, m.flushJS, &m.flush}, method{"_flushOutput", 1, m.flushOutputJS, &m.flushOutput},
		method{"flushHeaders", 0, m.flushHeadersJS, nil}, method{"pipe", 0, m.pipeJS, nil},
	); err != nil {
		return err
	}
	rejection, err := r.NewLentMethod("", 2, m.rejectionJS)
	if err != nil {
		return err
	}
	return proto.DefineDataProperty(m.rejection, rejection, true, true, true)
}

// deprecate is internalUtil.deprecate(fn, msg, 'DEP0066'); undefined for an undefined fn.
func (m *outgoingMod) deprecate(fn js.Value, msg string) (js.Value, error) {
	if fn.IsUndefined() {
		return fn, nil
	}
	util, err := builtin.Require(m.r, "internal/util")
	if err != nil {
		return js.Value{}, err
	}
	deprecate, err := util.Get("deprecate")
	if err != nil {
		return js.Value{}, err
	}
	msgv, err := m.r.ToValue(msg)
	if err != nil {
		return js.Value{}, err
	}
	code, err := m.r.ToValue("DEP0066")
	if err != nil {
		return js.Value{}, err
	}
	return deprecate.Call(js.Value{}, fn, msgv, code)
}

// construct is OutgoingMessage(options), as a constructor and as OutgoingMessage.call(this, options).
func (m *outgoingMod) construct(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.init(c.This, c.Argument(0))
}

// eeFields is how many of messageFields EventEmitter's constructor sets.
const eeFields = 5

// messageField is a key of a message: a name, or a symbol when sym is set.
type messageField struct {
	k   js.PropKey
	sym js.Value
}

// value is the key as a name or symbol value.
func (f messageField) value() js.Value {
	if f.sym.Runtime() != nil {
		return f.sym
	}
	return f.k.Value()
}

// messageFields are a message's own keys in the order node's constructor leaves them: EventEmitter's
// (_events, _eventsCount, _maxListeners, kShapeMode, kCapture), which Stream.call(this) sets, then
// OutgoingMessage's own; a key is a name or, sym set, a symbol.
func (m *outgoingMod) messageFields() []messageField {
	shapeMode, capture, _ := events.InstanceSymbols(m.r)
	k := &m.k
	return []messageField{
		{k: k.events}, {k: k.eventsCount}, {k: k.maxListeners}, {sym: shapeMode}, {sym: capture},
		{k: k.outputData}, {k: k.outputSize}, {k: k.writable}, {k: k.destroyed}, {k: k.last},
		{k: k.chunkedEncoding}, {k: k.shouldKeepAlive}, {k: k.maxReached}, {k: k.defaultKeepAlive},
		{k: k.useChunked}, {k: k.sendDate}, {k: k.removedConnection}, {k: k.removedContLen},
		{k: k.removedTE}, {k: k.strictContentLength}, {sym: m.kBytesWritten}, {k: k.contentLength},
		{k: k.hasBody}, {k: k.trailer}, {sym: m.kNeedDrain}, {k: k.finished}, {k: k.headerSent},
		{sym: m.kCorked}, {sym: m.kChunkedBuffer}, {sym: m.kChunkedLength}, {k: k.closed},
		{sym: m.kSocket}, {k: k.header}, {sym: m.kOutHeaders}, {k: k.keepAliveTimeout},
		{k: k.onPendingData}, {sym: m.kErrored}, {sym: m.kHighWaterMark}, {sym: m.kReject},
	}
}

// Indexes in messageFields of the keys a ServerResponse changes.
const (
	fieldShouldKeepAlive = 11
	fieldUseChunked      = 14
	fieldSendDate        = 15
	fieldHasBody         = 22
	fieldKeepAliveTO     = 34
	fieldOnPendingData   = 35
)

// newTemplate makes a template of fields, every value undefined, the keys of the objects a
// constructor gives its receiver.
func (m *outgoingMod) newTemplate(fields []messageField) (*js.ObjectTemplate, error) {
	t := m.r.NewObjectTemplate()
	for _, f := range fields {
		if err := t.Set(f.value(), js.Value{}); err != nil {
			return nil, err
		}
	}
	return t, nil
}

// messageTemplate makes the template of a message's fields (messageFields): init gives each message
// its own values.
func (m *outgoingMod) messageTemplate() error {
	if _, _, ok := events.InstanceSymbols(m.r); !ok {
		return errors.New("http: _http_outgoing loaded before events")
	}
	m.fields = m.messageFields()
	var err error
	m.message, err = m.newTemplate(m.fields)
	return err
}

// init is the body of OutgoingMessage(options) on this: Stream.call(this), then node's fields in its
// order. A receiver new made (new ServerResponse's) is given them all at once from the template,
// EventEmitter's in their places before Stream.call(this) sets them.
func (m *outgoingMod) init(this, options js.Value) error {
	var buf [nMessageFields]js.Value
	values, err := m.fieldValues(buf[:0], options)
	if err != nil {
		return err
	}
	return m.configure(this, m.message, m.fields, values, false)
}

// nMessageFields is len(messageFields()).
const nMessageFields = 39

// fieldValues appends to dst the values of messageFields OutgoingMessage(options) gives.
func (m *outgoingMod) fieldValues(dst []js.Value, options js.Value) ([]js.Value, error) {
	r := m.r
	outputData, err := r.NewArray()
	if err != nil {
		return nil, err
	}
	chunked, err := r.NewArray()
	if err != nil {
		return nil, err
	}
	var hwm, reject js.Value
	if !options.IsNullish() {
		if hwm, err = options.GetProp(m.k.highWaterMark); err != nil {
			return nil, err
		}
		if reject, err = options.GetProp(m.k.rejectNonStandard); err != nil {
			return nil, err
		}
	}
	if hwm.IsNullish() {
		hwm = r.Number(stream.DefaultHighWaterMark(r, false))
	}
	if reject.IsNullish() {
		reject = r.Bool(false)
	}
	return m.values(dst, outputData, chunked, hwm, reject), nil
}

// values appends to dst messageFields' values for a message made with the given arrays and options.
func (m *outgoingMod) values(dst []js.Value, outputData, chunked, hwm, reject js.Value) []js.Value {
	r := m.r
	var u js.Value
	t, f, zero := r.Bool(true), r.Bool(false), r.Number(0)
	return append(dst, u, u, u, u, u,
		outputData, zero, t, f, f, f, t, f, t, t, f, f, f, f, f, zero, m.null, t, m.empty, f, f, f, zero,
		chunked, zero, f, m.null, m.null, m.null, zero, m.nop, m.null, hwm, reject)
}

// configure gives this the fields of tmpl at once, EventEmitter's in their places before
// Stream.call(this) sets them, or, when ee, holding what it sets (the receiver is new made and no
// Stream.call(this) is needed once they are given); a receiver the template cannot configure, or one
// whose EventEmitter.init is not events' own, gets Stream.call(this) and then each in turn.
func (m *outgoingMod) configure(this js.Value, tmpl *js.ObjectTemplate, fields []messageField, values []js.Value, ee bool) error {
	var ok bool
	var err error
	if events.OwnInit(m.r) {
		if ok, err = tmpl.Configure(this, values...); err != nil || (ok && ee) {
			return err
		}
	}
	if _, err := m.stream.Call(this); err != nil || ok {
		return err
	}
	for i, p := range fields[eeFields:] {
		v := values[eeFields+i]
		if p.sym.Runtime() != nil {
			err = setKey(m.r, this, p.sym, v)
		} else {
			err = setProp(m.r, this, p.k, v)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (m *outgoingMod) erroredJS(c js.FunctionCall) (js.Value, error) {
	return m.sym(c.This, m.kErrored)
}

func (m *outgoingMod) closedJS(c js.FunctionCall) (js.Value, error) {
	return getStrict(m.r, c.This, m.k.closed)
}

// writableFinishedJS is writableFinished: this.finished && this.outputSize === 0 && (!this[kSocket]
// || this[kSocket].writableLength === 0).
func (m *outgoingMod) writableFinishedJS(c js.FunctionCall) (js.Value, error) {
	b, err := m.writableFinished(c.This)
	return m.r.Bool(b), err
}

func (m *outgoingMod) writableFinished(this js.Value) (bool, error) {
	finished, err := getStrict(m.r, this, m.k.finished)
	if err != nil || !finished.ToBoolean() {
		return false, err
	}
	size, err := this.GetProp(m.k.outputSize)
	if err != nil || !isNumber(size, 0) {
		return false, err
	}
	sock, err := this.GetKey(m.kSocket)
	if err != nil || !sock.ToBoolean() {
		return true, err
	}
	n, err := getStrict(m.r, sock, m.k.writableLength)
	return isNumber(n, 0), err
}

// writableLengthJS is writableLength: this.outputSize + this[kChunkedLength] + (this[kSocket] ?
// this[kSocket].writableLength : 0).
func (m *outgoingMod) writableLengthJS(c js.FunctionCall) (js.Value, error) {
	return m.writableLength(c.This)
}

func (m *outgoingMod) writableLength(this js.Value) (js.Value, error) {
	size, err := getStrict(m.r, this, m.k.outputSize)
	if err != nil {
		return js.Value{}, err
	}
	chunked, err := this.GetKey(m.kChunkedLength)
	if err != nil {
		return js.Value{}, err
	}
	n, err := m.add(size, chunked)
	if err != nil {
		return js.Value{}, err
	}
	sock, err := this.GetKey(m.kSocket)
	if err != nil {
		return js.Value{}, err
	}
	sl := m.r.Number(0)
	if sock.ToBoolean() {
		if sl, err = getStrict(m.r, sock, m.k.writableLength); err != nil {
			return js.Value{}, err
		}
	}
	return m.add(n, sl)
}

func (m *outgoingMod) writableHighWaterMarkJS(c js.FunctionCall) (js.Value, error) {
	sock, err := m.sym(c.This, m.kSocket)
	if err != nil {
		return js.Value{}, err
	}
	if sock.ToBoolean() {
		return getStrict(m.r, sock, m.k.writableHighWaterMark)
	}
	return c.This.GetKey(m.kHighWaterMark)
}

func (m *outgoingMod) writableCorkedJS(c js.FunctionCall) (js.Value, error) {
	return m.sym(c.This, m.kCorked)
}

func (m *outgoingMod) socketGetJS(c js.FunctionCall) (js.Value, error) {
	return m.sym(c.This, m.kSocket)
}

// connectionSetJS is connection's setter: this.socket = val.
func (m *outgoingMod) connectionSetJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, setProp(m.r, c.This, m.k.socket, c.Argument(0))
}

// socketSetJS is socket's setter: the new socket corked as many times as the message is, the old one
// uncorked as many, then this[kSocket] = val.
func (m *outgoingMod) socketSetJS(c js.FunctionCall) (js.Value, error) {
	this, val := c.This, c.Argument(0)
	for n := 0; ; n++ {
		corked, err := m.sym(this, m.kCorked)
		if err != nil {
			return js.Value{}, err
		}
		if less, err := lessThan(m.r, m.r.Number(float64(n)), corked); err != nil || !less {
			if err != nil {
				return js.Value{}, err
			}
			break
		}
		if !val.IsNullish() {
			if _, err := m.call(oSetCork, this, val, m.k.cork); err != nil {
				return js.Value{}, err
			}
		}
		old, err := this.GetKey(m.kSocket)
		if err != nil {
			return js.Value{}, err
		}
		if !old.IsNullish() {
			if _, err := m.call(oSetUncork, this, old, m.k.uncork); err != nil {
				return js.Value{}, err
			}
		}
	}
	return js.Value{}, setKey(m.r, this, m.kSocket, val)
}

func (m *outgoingMod) headersSentJS(c js.FunctionCall) (js.Value, error) {
	h, err := getStrict(m.r, c.This, m.k.header)
	return m.r.Bool(h.ToBoolean()), err
}

func (m *outgoingMod) writableEndedJS(c js.FunctionCall) (js.Value, error) {
	return getStrict(m.r, c.This, m.k.finished)
}

// writableNeedDrainJS is writableNeedDrain: !this.destroyed && !this.finished && this[kNeedDrain].
func (m *outgoingMod) writableNeedDrainJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	d, err := getStrict(m.r, this, m.k.destroyed)
	if err != nil || d.ToBoolean() {
		return m.r.Bool(false), err
	}
	f, err := this.GetProp(m.k.finished)
	if err != nil || f.ToBoolean() {
		return m.r.Bool(false), err
	}
	return this.GetKey(m.kNeedDrain)
}

// sym is o[s], throwing as JavaScript does for an o that is null or undefined.
func (m *outgoingMod) sym(o, s js.Value) (js.Value, error) {
	if o.IsNullish() {
		return js.Value{}, throwRead(m.r, o, s.String())
	}
	return o.GetKey(s)
}
