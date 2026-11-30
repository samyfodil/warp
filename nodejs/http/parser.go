package http

import "slices"

// The parser's flags (llhttp.h's llhttp_flags) and lenient flags.
const (
	fConnectionKeepAlive = 0x1
	fConnectionClose     = 0x2
	fConnectionUpgrade   = 0x4
	fChunked             = 0x8
	fUpgrade             = 0x10
	fContentLength       = 0x20
	fSkipBody            = 0x40
	fTrailing            = 0x80
	fTransferEncoding    = 0x200

	lenientHeaders                = 0x1
	lenientChunkedLength          = 0x2
	lenientKeepAlive              = 0x4
	lenientTransferEncoding       = 0x8
	lenientVersion                = 0x10
	lenientDataAfterClose         = 0x20
	lenientOptionalLFAfterCR      = 0x40
	lenientOptionalCRLFAfterChunk = 0x80
	lenientOptionalCRBeforeLF     = 0x100
	lenientSpacesAfterChunkSize   = 0x200
)

// llhttp_type, llhttp_finish and the errors the API returns itself.
const (
	typeBoth     = 0
	typeRequest  = 1
	typeResponse = 2

	finishSafe       = 0
	finishSafeWithCB = 1
	finishUnsafe     = 2

	hpeOK              = 0
	hpeInvalidEOFState = 14
	hpePaused          = 21
	hpePausedUpgrade   = 22
	hpeUser            = 24
)

// The methods, by number (HTTP_ALL_METHOD_MAP); methods are HTTP_METHOD_MAP's.
var methodNames = map[int]string{
	0: "DELETE", 1: "GET", 2: "HEAD", 3: "POST", 4: "PUT", 5: "CONNECT", 6: "OPTIONS", 7: "TRACE", 8: "COPY",
	9: "LOCK", 10: "MKCOL", 11: "MOVE", 12: "PROPFIND", 13: "PROPPATCH", 14: "SEARCH", 15: "UNLOCK", 16: "BIND",
	17: "REBIND", 18: "UNBIND", 19: "ACL", 20: "REPORT", 21: "MKACTIVITY", 22: "CHECKOUT", 23: "MERGE",
	24: "M-SEARCH", 25: "NOTIFY", 26: "SUBSCRIBE", 27: "UNSUBSCRIBE", 28: "PATCH", 29: "PURGE",
	30: "MKCALENDAR", 31: "LINK", 32: "UNLINK", 33: "SOURCE", 34: "PRI", 35: "DESCRIBE", 36: "ANNOUNCE",
	37: "SETUP", 38: "PLAY", 39: "PAUSE", 40: "TEARDOWN", 41: "GET_PARAMETER", 42: "SET_PARAMETER",
	43: "REDIRECT", 44: "RECORD", 45: "FLUSH", 46: "QUERY",
}

var httpMethods = []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25,
	26, 27, 28, 29, 30, 31, 32, 33, 46}

var allMethods = []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25,
	26, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 40, 41, 42, 43, 44, 45, 46}

// errnoNames is llhttp_errno_name.
var errnoNames = map[int32]string{
	0: "HPE_OK", 1: "HPE_INTERNAL", 2: "HPE_STRICT", 25: "HPE_CR_EXPECTED", 3: "HPE_LF_EXPECTED",
	4: "HPE_UNEXPECTED_CONTENT_LENGTH", 30: "HPE_UNEXPECTED_SPACE", 5: "HPE_CLOSED_CONNECTION",
	6: "HPE_INVALID_METHOD", 7: "HPE_INVALID_URL", 8: "HPE_INVALID_CONSTANT", 9: "HPE_INVALID_VERSION",
	10: "HPE_INVALID_HEADER_TOKEN", 11: "HPE_INVALID_CONTENT_LENGTH", 12: "HPE_INVALID_CHUNK_SIZE",
	13: "HPE_INVALID_STATUS", 14: "HPE_INVALID_EOF_STATE", 15: "HPE_INVALID_TRANSFER_ENCODING",
	16: "HPE_CB_MESSAGE_BEGIN", 17: "HPE_CB_HEADERS_COMPLETE", 18: "HPE_CB_MESSAGE_COMPLETE",
	19: "HPE_CB_CHUNK_HEADER", 20: "HPE_CB_CHUNK_COMPLETE", 21: "HPE_PAUSED", 22: "HPE_PAUSED_UPGRADE",
	23: "HPE_PAUSED_H2_UPGRADE", 24: "HPE_USER", 26: "HPE_CB_URL_COMPLETE", 27: "HPE_CB_STATUS_COMPLETE",
	32: "HPE_CB_METHOD_COMPLETE", 33: "HPE_CB_VERSION_COMPLETE", 28: "HPE_CB_HEADER_FIELD_COMPLETE",
	29: "HPE_CB_HEADER_VALUE_COMPLETE", 34: "HPE_CB_CHUNK_EXTENSION_NAME_COMPLETE",
	35: "HPE_CB_CHUNK_EXTENSION_VALUE_COMPLETE", 31: "HPE_CB_RESET",
}

// settings are llhttp_settings_t: what the parser calls back. A nil one is not called. A data
// callback gets the bytes of its span; -1 from it is HPE_USER.
type settings struct {
	onMessageBegin       func() int
	onURL                func([]byte) int
	onStatus             func([]byte) int
	onHeaderField        func([]byte) int
	onHeaderValue        func([]byte) int
	onChunkExtensionName func([]byte) int
	onChunkExtValue      func([]byte) int
	onHeadersComplete    func() int
	onBody               func([]byte) int
	onMessageComplete    func() int
	onChunkHeader        func() int
	onChunkComplete      func() int
}

// parser is an HTTP/1.x message parser with the behavior of node's llhttp 9.2.1 (its
// src/llhttp/http.ts and url.ts): the same callbacks at the same points, the same error codes,
// reasons and offsets, the same lenient flags, and the same places it stops when input runs out,
// so a message split anywhere parses as it does in node.
//
// The states are llhttp's, named after its nodes. A state that reads input returns when the input
// runs out; the steps between such states (callbacks, flag updates) run straight through, and a
// callback that pauses leaves the parser at the state after it.
type parser struct {
	settings *settings

	typ           uint8
	method        uint8
	httpMajor     uint8
	httpMinor     uint8
	statusCode    uint16
	contentLength uint64
	flags         uint16
	lenientFlags  uint16
	upgrade       uint8
	finish        uint8
	headerState   uint8
	initialDone   bool

	state pstate
	lit   litPos // progress through a literal in a matching state

	span      spanKind
	spanStart int

	err      int32
	reason   string
	errorPos int

	// The failure that follows a span which paused: resuming fails with it.
	pendCode   int32
	pendReason string
}

type pstate uint8

const (
	psStart pstate = iota
	psSwitchType
	psStartReqOrRes
	psReqOrResMethod
	psStartReq
	psReqFirstSpaceBeforeURL
	psReqSpacesBeforeURL
	psURLEntryNormal
	psURLEntryConnect
	psURLStart
	psURLSchema
	psURLSchemaDelim
	psURLServer
	psURLServerWithAt
	psURLPathStart
	psURLPath
	psURLQueryOrFragment
	psURLQuery
	psURLFragment
	psURLSkipToHTTP
	psURLSkipToHTTP09
	psURLSkipCRLF
	psURLToHTTP
	psURLToHTTP09
	psReqHTTPStart
	psReqHTTPMajor
	psReqHTTPDot
	psReqHTTPMinor
	psReqHTTPComplete
	psReqHTTPCompleteCRLF
	psReqPriUpgrade
	psStartRes
	psResHTTPMajor
	psResHTTPDot
	psResHTTPMinor
	psResAfterVersion
	psResStatusCode1
	psResStatusCode2
	psResStatusCode3
	psResStatusCodeOtherwise
	psResStatusStart
	psResStatus
	psResStatusLF
	psResLineAlmostDone
	psHeadersStart
	psHeaderFieldStart
	psHeaderField
	psHeaderFieldColon
	psHeaderFieldColonDiscardWS
	psHeaderFieldGeneral
	psHeaderFieldComplete
	psHeaderValueDiscardWS
	psHeaderValueDiscardWSAlmostDone
	psHeaderValueDiscardLWS
	psHeaderValueEmpty
	psHeaderValueStartSpan
	psHeaderValueTEChunked
	psHeaderValueTEChunkedLast
	psHeaderValueTEToken
	psHeaderValueTETokenOWS
	psHeaderValueContentLength
	psHeaderValueContentLengthWS
	psHeaderValueConnection
	psHeaderValueConnectionWS
	psHeaderValueConnectionToken
	psHeaderValue
	psHeaderValueOtherwise
	psHeaderValueLF
	psHeaderValueLenient
	psHeaderValueAlmostDone
	psHeaderValueLWS
	psHeaderValueLWSSpan
	psHeadersAlmostDone
	psCheckTrailing
	psHeadersDone
	psBodyIdentity
	psBodyIdentityConsume
	psBodyIdentityEOF
	psEOF
	psChunkSizeStart
	psChunkSizeDigit
	psChunkSize
	psChunkSizeOtherwise
	psChunkExtensions
	psChunkExtensionName
	psChunkExtensionNameLF
	psChunkExtensionValueStart
	psChunkExtensionValue
	psChunkExtensionValueLF
	psChunkExtensionQuotedValue
	psChunkExtensionQuotedPair
	psChunkExtensionQuotedValueDone
	psChunkSizeAlmostDone
	psChunkHeader
	psChunkHeaderDone
	psChunkData
	psChunkDataConsume
	psChunkDataAlmostDone
	psChunkComplete
	psMessageDone
	psUpgradeAfterDone
	psCleanup
	psUpgradePause
	psClosed
	psFail
	psDead
)

type spanKind uint8

const (
	spanNone spanKind = iota
	spanURL
	spanStatus
	spanHeaderField
	spanHeaderValue
	spanChunkExtName
	spanChunkExtValue
	spanBody
)

const (
	hsGeneral = iota
	hsConnection
	hsContentLength
	hsTransferEncoding
	hsUpgrade
	hsConnectionKeepAlive
	hsConnectionClose
	hsConnectionUpgrade
	hsTransferEncodingChunked
)

// The rest of llhttp's error codes (llhttp_errno).
const (
	hpeStrict                  = 2
	hpeLFExpected              = 3
	hpeUnexpectedContentLength = 4
	hpeClosedConnection        = 5
	hpeInvalidMethod           = 6
	hpeInvalidURL              = 7
	hpeInvalidConstant         = 8
	hpeInvalidVersion          = 9
	hpeInvalidHeaderToken      = 10
	hpeInvalidContentLength    = 11
	hpeInvalidChunkSize        = 12
	hpeInvalidStatus           = 13
	hpeInvalidTransferEncoding = 15
	hpeCBMessageBegin          = 16
	hpeCBHeadersComplete       = 17
	hpeCBMessageComplete       = 18
	hpeCBChunkHeader           = 19
	hpeCBChunkComplete         = 20
	hpePausedH2Upgrade         = 23
	hpeCRExpected              = 25
	hpeUnexpectedSpace         = 30
)

const (
	methodConnect = 5
	methodPRI     = 34
)

func (p *parser) init(typ uint8, st *settings) {
	*p = parser{typ: typ, settings: st}
}

func (p *parser) lenient(flag uint16) bool { return p.lenientFlags&flag != 0 }

// execute parses data, the next bytes of the stream: the error, with errorPos its index in data.
func (p *parser) execute(data []byte) int32 {
	if p.err != 0 {
		return p.err
	}
	if p.span != spanNone {
		p.spanStart = 0
	}
	if !p.run(data) {
		return p.err
	}
	if p.span != spanNone {
		if err := p.emit(data, len(data)); err != 0 {
			p.err = int32(err)
			p.errorPos = len(data)
			return p.err
		}
	}
	return 0
}

// fail stops the parser for good with an error at offset at.
func (p *parser) fail(code int32, reason string, at int) bool {
	p.err, p.reason, p.errorPos = code, reason, at
	p.state = psDead
	return false
}

// pauseAt stops the parser with HPE_PAUSED-like code at offset at; resuming continues at next.
func (p *parser) pauseAt(code int32, reason string, at int, next pstate) bool {
	p.err, p.reason, p.errorPos = code, reason, at
	p.state = next
	return false
}

// notify runs one of the message callbacks llhttp lets pause: 0 goes on to next, HPE_PAUSED
// pauses before next, anything else fails with code.
func (p *parser) notify(cb func() int, name string, code int32, at int, next pstate) bool {
	ret := 0
	if cb != nil {
		ret = cb()
	}
	switch ret {
	case 0:
		p.state = next
		return true
	case hpePaused:
		return p.pauseAt(hpePaused, name+" pause", at, next)
	}
	return p.fail(code, "`"+name+"` callback error", at)
}

// begin starts matching l in state next.
func (p *parser) begin(l *literals, next pstate) {
	p.lit = litPos{hi: len(l.keys)}
	p.state = next
}

// failAfterSpan reports the open span up to end, then fails at at. When the span's callback
// pauses instead, resuming fails.
func (p *parser) failAfterSpan(data []byte, end, at int, code int32, reason string) bool {
	p.pendCode, p.pendReason = code, reason
	if !p.endSpan(data, end, at, psFail) {
		return false
	}
	return p.fail(code, reason, at)
}

func (p *parser) startSpan(k spanKind, at int) {
	p.span, p.spanStart = k, at
}

// endSpan reports the open span up to end; an error from its callback stops the parser at
// errorPos with next to resume at.
func (p *parser) endSpan(data []byte, end, errorPos int, next pstate) bool {
	err := p.emit(data, end)
	p.span = spanNone
	if err != 0 {
		p.err, p.errorPos, p.state = int32(err), errorPos, next
		return false
	}
	p.state = next
	return true
}

func (p *parser) emit(data []byte, end int) int {
	st := p.settings
	var cb func([]byte) int
	var name string
	switch p.span {
	case spanURL:
		cb, name = st.onURL, "on_url"
	case spanStatus:
		cb, name = st.onStatus, "on_status"
	case spanHeaderField:
		cb, name = st.onHeaderField, "on_header_field"
	case spanHeaderValue:
		cb, name = st.onHeaderValue, "on_header_value"
	case spanChunkExtName:
		cb, name = st.onChunkExtensionName, "on_chunk_extension_name"
	case spanChunkExtValue:
		cb, name = st.onChunkExtValue, "on_chunk_extension_value"
	case spanBody:
		cb, name = st.onBody, "on_body"
	}
	if cb == nil {
		return 0
	}
	err := cb(data[p.spanStart:end])
	if err == -1 {
		p.reason = "Span callback error in " + name
		return hpeUser
	}
	return err
}

// run parses data from the saved state; false when it stopped on an error or a pause.
func (p *parser) run(data []byte) bool {
	n := len(data)
	i := 0
	for {
		switch p.state {
		case psStart:
			if i == n {
				return true
			}
			if c := data[i]; c == '\r' || c == '\n' {
				i++
				continue
			}
			p.finish = finishUnsafe
			if !p.notify(p.settings.onMessageBegin, "on_message_begin", hpeCBMessageBegin, i, psSwitchType) {
				return false
			}

		case psSwitchType:
			switch p.typ {
			case typeRequest:
				p.begin(methodLits, psStartReq)
			case typeResponse:
				p.lit = litPos{}
				p.state = psStartRes
			default:
				p.state = psStartReqOrRes
			}

		case psStartReqOrRes:
			if i == n {
				return true
			}
			if data[i] == 'H' {
				p.begin(hMethods, psReqOrResMethod)
			} else {
				p.typ = typeRequest
				p.begin(methodLits, psStartReq)
			}

		case psReqOrResMethod:
			v, st := hMethods.match(data, &i, &p.lit, nil)
			switch st {
			case litMore:
				return true
			case litMismatch:
				return p.fail(hpeInvalidConstant, "Invalid word encountered", i)
			}
			if v == hMethodsHTTP {
				p.typ = typeResponse
				p.state = psResHTTPMajor
			} else {
				p.method = uint8(v)
				p.typ = typeRequest
				p.state = psReqFirstSpaceBeforeURL
			}

		case psStartReq:
			v, st := methodLits.match(data, &i, &p.lit, nil)
			switch st {
			case litMore:
				return true
			case litMismatch:
				return p.fail(hpeInvalidMethod, "Invalid method encountered", i)
			}
			p.method = uint8(v)
			p.state = psReqFirstSpaceBeforeURL

		case psReqFirstSpaceBeforeURL:
			if i == n {
				return true
			}
			if data[i] != ' ' {
				return p.fail(hpeInvalidMethod, "Expected space after method", i)
			}
			i++
			p.state = psReqSpacesBeforeURL

		case psReqSpacesBeforeURL:
			if i == n {
				return true
			}
			if data[i] == ' ' {
				i++
				continue
			}
			if p.method == methodConnect {
				p.state = psURLEntryConnect
			} else {
				p.state = psURLEntryNormal
			}

		case psURLEntryNormal, psURLEntryConnect:
			if i == n {
				return true
			}
			if isTabFF(data[i]) {
				return p.failURL(i + 1)
			}
			p.startSpan(spanURL, i)
			if p.state == psURLEntryConnect {
				p.state = psURLServer
			} else {
				p.state = psURLStart
			}

		case psURLStart:
			if i == n {
				return true
			}
			switch c := data[i]; {
			case c == '/' || c == '*':
				i++
				p.state = psURLPath
			case isAlpha(c):
				p.state = psURLSchema
			case c == ' ' || c == '\r' || c == '\n' || isTabFF(c):
				return p.failURL(i + 1)
			default:
				return p.fail(hpeInvalidURL, "Unexpected start char in url", i)
			}

		case psURLSchema:
			if i == n {
				return true
			}
			switch c := data[i]; {
			case isAlpha(c):
				i++
			case c == ':':
				i++
				p.lit = litPos{}
				p.state = psURLSchemaDelim
			case c == ' ' || c == '\r' || c == '\n' || isTabFF(c):
				return p.failURL(i + 1)
			default:
				return p.fail(hpeInvalidURL, "Unexpected char in url schema", i)
			}

		case psURLSchemaDelim:
			if i == n {
				return true
			}
			if p.lit.depth == 0 {
				if c := data[i]; c == ' ' || c == '\r' || c == '\n' || isTabFF(c) {
					return p.failURL(i + 1)
				}
			}
			if data[i] != '/' {
				return p.fail(hpeInvalidURL, "Unexpected char in url schema", i)
			}
			i++
			if p.lit.depth == 0 {
				p.lit.depth = 1
				continue
			}
			p.state = psURLServer

		case psURLServer, psURLServerWithAt:
			if i == n {
				return true
			}
			switch c := data[i]; {
			case c == '/':
				i++
				p.state = psURLPath
			case c == '?':
				i++
				p.state = psURLQuery
			case userinfoChars[c] || c == '[' || c == ']':
				i++
				p.state = psURLServer
			case c == '@':
				i++
				if p.state == psURLServerWithAt {
					return p.fail(hpeInvalidURL, "Double @ in url", i)
				}
				p.state = psURLServerWithAt
			default:
				if !p.endURL(data, i, "Unexpected char in url server") {
					return false
				}
			}

		case psURLPath:
			for i < n && urlChars[data[i]] {
				i++
			}
			if i == n {
				return true
			}
			p.state = psURLQueryOrFragment

		case psURLQueryOrFragment:
			if i == n {
				return true
			}
			switch data[i] {
			case '?':
				i++
				p.state = psURLQuery
			case '#':
				i++
				p.state = psURLFragment
			default:
				if !p.endURL(data, i, "Invalid char in url path") {
					return false
				}
			}

		case psURLQuery:
			for i < n && (urlChars[data[i]] || data[i] == '?') {
				i++
			}
			if i == n {
				return true
			}
			if data[i] == '#' {
				i++
				p.state = psURLFragment
				continue
			}
			if !p.endURL(data, i, "Invalid char in url query") {
				return false
			}

		case psURLFragment:
			for i < n && (urlChars[data[i]] || data[i] == '?' || data[i] == '#') {
				i++
			}
			if i == n {
				return true
			}
			if !p.endURL(data, i, "Invalid char in url fragment start") {
				return false
			}

		case psURLSkipToHTTP, psURLSkipToHTTP09:
			if i == n {
				return true
			}
			i++
			if isTabFF(data[i-1]) {
				return p.failURL(i)
			}
			if p.state == psURLSkipToHTTP {
				p.state = psURLToHTTP
			} else {
				p.state = psURLToHTTP09
			}

		case psURLSkipCRLF:
			if i == n {
				return true
			}
			c := data[i]
			if p.lit.depth == 0 {
				if isTabFF(c) {
					return p.failURL(i + 1)
				}
				if c == '\r' {
					i++
					p.lit.depth = 1
					continue
				}
			} else if c == '\n' {
				i++
				p.state = psURLToHTTP09
				continue
			}
			return p.fail(hpeInvalidURL, "Expected CRLF", i)

		case psURLToHTTP, psURLToHTTP09:
			if i == n {
				return true
			}
			if isTabFF(data[i]) {
				return p.failURL(i + 1)
			}
			if p.state == psURLToHTTP {
				p.begin(protocols, psReqHTTPStart)
			} else {
				p.httpMajor, p.httpMinor = 0, 9
				p.state = psHeadersStart
			}

		case psReqHTTPStart:
			v, st := protocols.match(data, &i, &p.lit, nil)
			switch st {
			case litMore:
				return true
			case litMismatch:
				return p.fail(hpeInvalidConstant, "Expected HTTP/", i)
			}
			if v == protoSpace {
				p.begin(protocols, psReqHTTPStart)
				continue
			}
			if !protoMethods[v][p.method] {
				return p.fail(hpeInvalidConstant, protoMethodErrors[v], i)
			}
			p.state = psReqHTTPMajor

		case psReqHTTPMajor, psResHTTPMajor:
			if i == n {
				return true
			}
			if !isDigit(data[i]) {
				return p.fail(hpeInvalidVersion, "Invalid major version", i)
			}
			p.httpMajor = data[i] - '0'
			i++
			if p.state == psReqHTTPMajor {
				p.state = psReqHTTPDot
			} else {
				p.state = psResHTTPDot
			}

		case psReqHTTPDot, psResHTTPDot:
			if i == n {
				return true
			}
			if data[i] != '.' {
				return p.fail(hpeInvalidVersion, "Expected dot", i)
			}
			i++
			if p.state == psReqHTTPDot {
				p.state = psReqHTTPMinor
			} else {
				p.state = psResHTTPMinor
			}

		case psReqHTTPMinor, psResHTTPMinor:
			if i == n {
				return true
			}
			if !isDigit(data[i]) {
				return p.fail(hpeInvalidVersion, "Invalid minor version", i)
			}
			p.httpMinor = data[i] - '0'
			i++
			if !p.lenient(lenientVersion) && !knownVersion(p.httpMajor, p.httpMinor) {
				return p.fail(hpeInvalidVersion, "Invalid HTTP version", i)
			}
			switch {
			case p.state == psResHTTPMinor:
				p.state = psResAfterVersion
			case p.method == methodPRI:
				p.lit = litPos{}
				p.state = psReqPriUpgrade
			default:
				p.state = psReqHTTPComplete
			}

		case psReqHTTPComplete:
			if i == n {
				return true
			}
			switch data[i] {
			case '\r':
				i++
				p.state = psReqHTTPCompleteCRLF
			case '\n':
				i++
				if !p.lenient(lenientOptionalCRBeforeLF) {
					return p.fail(hpeInvalidVersion, "Expected CRLF after version", i)
				}
				p.state = psReqHTTPCompleteCRLF
			default:
				return p.fail(hpeInvalidVersion, "Expected CRLF after version", i)
			}

		case psReqHTTPCompleteCRLF:
			if i == n {
				return true
			}
			if data[i] == '\n' {
				i++
			} else if !p.lenient(lenientOptionalLFAfterCR) {
				return p.fail(hpeStrict, "Expected CRLF after version", i)
			}
			p.state = psHeadersStart

		case psReqPriUpgrade:
			const preface = "\r\n\r\nSM\r\n\r\n"
			for i < n && p.lit.depth < len(preface) {
				if data[i] != preface[p.lit.depth] {
					return p.fail(hpeInvalidVersion, "Expected HTTP/2 Connection Preface", i)
				}
				i++
				p.lit.depth++
			}
			if p.lit.depth < len(preface) {
				return true
			}
			return p.fail(hpePausedH2Upgrade, "Pause on PRI/Upgrade", i)

		case psStartRes:
			const prefix = "HTTP/"
			for i < n && p.lit.depth < len(prefix) {
				if data[i] != prefix[p.lit.depth] {
					return p.fail(hpeInvalidConstant, "Expected HTTP/", i)
				}
				i++
				p.lit.depth++
			}
			if p.lit.depth < len(prefix) {
				return true
			}
			p.state = psResHTTPMajor

		case psResAfterVersion:
			if i == n {
				return true
			}
			if data[i] != ' ' {
				return p.fail(hpeInvalidVersion, "Expected space after version", i)
			}
			i++
			p.statusCode = 0
			p.state = psResStatusCode1

		case psResStatusCode1, psResStatusCode2, psResStatusCode3:
			if i == n {
				return true
			}
			if !isDigit(data[i]) {
				return p.fail(hpeInvalidStatus, "Invalid status code", i)
			}
			p.statusCode = p.statusCode*10 + uint16(data[i]-'0')
			i++
			switch p.state {
			case psResStatusCode1:
				p.state = psResStatusCode2
			case psResStatusCode2:
				p.state = psResStatusCode3
			default:
				p.state = psResStatusCodeOtherwise
			}

		case psResStatusCodeOtherwise:
			if i == n {
				return true
			}
			switch data[i] {
			case ' ':
				i++
				p.state = psResStatusStart
			case '\r':
				i++
				p.state = psResLineAlmostDone
			case '\n':
				i++
				if !p.lenient(lenientOptionalCRBeforeLF) {
					return p.fail(hpeInvalidStatus, "Invalid response status", i)
				}
				p.state = psHeadersStart
			default:
				return p.fail(hpeInvalidStatus, "Invalid response status", i)
			}

		case psResStatusStart:
			if i == n {
				return true
			}
			p.startSpan(spanStatus, i)
			p.state = psResStatus

		case psResStatus:
			for i < n && data[i] != '\r' && data[i] != '\n' {
				i++
			}
			if i == n {
				return true
			}
			next := psResLineAlmostDone
			if data[i] == '\n' {
				next = psResStatusLF
			}
			i++
			if !p.endSpan(data, i-1, i, next) {
				return false
			}

		case psResStatusLF:
			if !p.lenient(lenientOptionalCRBeforeLF) {
				return p.fail(hpeCRExpected, "Missing expected CR after response line", i)
			}
			p.state = psHeadersStart

		case psResLineAlmostDone:
			if i == n {
				return true
			}
			if c := data[i]; c == '\r' || c == '\n' {
				i++
			} else if !p.lenient(lenientOptionalLFAfterCR) {
				return p.fail(hpeStrict, "Expected LF after CR", i)
			}
			p.state = psHeadersStart

		case psHeadersStart:
			if i == n {
				return true
			}
			if data[i] == ' ' {
				i++
				if !p.lenient(lenientHeaders) {
					return p.fail(hpeUnexpectedSpace, "Unexpected space after start line", i)
				}
			}
			p.state = psHeaderFieldStart

		case psHeaderFieldStart:
			if i == n {
				return true
			}
			switch data[i] {
			case '\r':
				i++
				p.state = psHeadersAlmostDone
			case '\n':
				i++
				if !p.lenient(lenientOptionalCRBeforeLF) {
					return p.fail(hpeInvalidHeaderToken, "Invalid header field char", i)
				}
				p.state = psCheckTrailing
			case ':':
				return p.fail(hpeInvalidHeaderToken, "Invalid header token", i)
			default:
				p.startSpan(spanHeaderField, i)
				p.begin(specialHeaders, psHeaderField)
			}

		case psHeaderField:
			v, st := specialHeaders.match(data, &i, &p.lit, toLower)
			switch st {
			case litMore:
				return true
			case litMismatch:
				p.headerState = hsGeneral
				p.state = psHeaderFieldGeneral
				continue
			}
			p.headerState = uint8(v)
			p.state = psHeaderFieldColon

		case psHeaderFieldColon:
			if i == n {
				return true
			}
			switch data[i] {
			case ' ':
				if p.lenient(lenientHeaders) {
					p.state = psHeaderFieldColonDiscardWS
					continue
				}
				return p.failAfterSpan(data, i, i+1, hpeInvalidHeaderToken, "Invalid header field char")
			case ':':
				i++
				if !p.endSpan(data, i-1, i, psHeaderFieldComplete) {
					return false
				}
			default:
				p.headerState = hsGeneral
				p.state = psHeaderFieldGeneral
			}

		case psHeaderFieldColonDiscardWS:
			if i == n {
				return true
			}
			if data[i] == ' ' {
				i++
				continue
			}
			p.state = psHeaderFieldColon

		case psHeaderFieldGeneral:
			for i < n && tokenChars[data[i]] {
				i++
			}
			if i == n {
				return true
			}
			if data[i] != ':' {
				return p.fail(hpeInvalidHeaderToken, "Invalid header token", i)
			}
			i++
			if !p.endSpan(data, i-1, i, psHeaderFieldComplete) {
				return false
			}

		case psHeaderFieldComplete:
			switch p.headerState {
			case hsTransferEncoding:
				if p.flags&fContentLength != 0 && !p.lenient(lenientChunkedLength) {
					return p.fail(hpeInvalidTransferEncoding, "Transfer-Encoding can't be present with Content-Length", i)
				}
			case hsContentLength:
				if p.flags&fTransferEncoding != 0 && !p.lenient(lenientChunkedLength) {
					return p.fail(hpeInvalidContentLength, "Content-Length can't be present with Transfer-Encoding", i)
				}
			}
			p.state = psHeaderValueDiscardWS

		case psHeaderValueDiscardWS:
			if i == n {
				return true
			}
			switch data[i] {
			case ' ', '\t':
				i++
			case '\r':
				i++
				p.state = psHeaderValueDiscardWSAlmostDone
			case '\n':
				i++
				if !p.lenient(lenientOptionalCRBeforeLF) {
					return p.fail(hpeInvalidHeaderToken, "Invalid header value char", i)
				}
				p.state = psHeaderValueDiscardLWS
			default:
				p.startSpan(spanHeaderValue, i)
				if !p.headerValueStart(data, i) {
					return false
				}
			}

		case psHeaderValueDiscardWSAlmostDone:
			if i == n {
				return true
			}
			if data[i] == '\n' {
				i++
			} else if !p.lenient(lenientHeaders) {
				return p.fail(hpeStrict, "Expected LF after CR", i)
			}
			p.state = psHeaderValueDiscardLWS

		case psHeaderValueDiscardLWS:
			if i == n {
				return true
			}
			if c := data[i]; c == ' ' || c == '\t' {
				i++
				if !p.lenient(lenientHeaders) {
					return p.fail(hpeInvalidHeaderToken, "Invalid header value char", i)
				}
				p.state = psHeaderValueDiscardWS
				continue
			}
			if p.headerState == hsContentLength {
				return p.fail(hpeInvalidContentLength, "Empty Content-Length", i)
			}
			p.setHeaderFlags()
			p.state = psHeaderValueEmpty

		case psHeaderValueEmpty:
			// An empty value: its span opens and closes on the next byte.
			if i == n {
				return true
			}
			p.startSpan(spanHeaderValue, i)
			if !p.endSpan(data, i, i, psHeaderFieldStart) {
				return false
			}

		case psHeaderValueStartSpan:
			if i == n {
				return true
			}
			p.startSpan(spanHeaderValue, i)
			if !p.headerValueStart(data, i) {
				return false
			}

		case psHeaderValueTEChunked:
			_, st := teChunked.match(data, &i, &p.lit, toLowerUnsafe)
			switch st {
			case litMore:
				return true
			case litMismatch:
				p.state = psHeaderValueTEToken
				continue
			}
			p.state = psHeaderValueTEChunkedLast

		case psHeaderValueTEChunkedLast:
			if i == n {
				return true
			}
			switch data[i] {
			case ' ':
				i++
			case '\r', '\n':
				p.headerState = hsTransferEncodingChunked
				p.state = psHeaderValueOtherwise
			case ',':
				if p.forbidAfterChunked() {
					return p.failAfterSpan(data, i, i+1, hpeInvalidTransferEncoding, "Invalid `Transfer-Encoding` header value")
				}
				p.begin(teChunked, psHeaderValueTEChunked)
			default:
				p.state = psHeaderValueTEToken
			}

		case psHeaderValueTEToken:
			if i == n {
				return true
			}
			switch c := data[i]; {
			case c == ',':
				i++
				p.state = psHeaderValueTETokenOWS
			case connTokenChars[c]:
				i++
			default:
				p.headerState = hsGeneral
				p.state = psHeaderValue
			}

		case psHeaderValueTETokenOWS:
			if i == n {
				return true
			}
			if c := data[i]; c == ' ' || c == '\t' {
				i++
				continue
			}
			p.begin(teChunked, psHeaderValueTEChunked)

		case psHeaderValueContentLength:
			if i == n {
				return true
			}
			c := data[i]
			if !isDigit(c) {
				p.state = psHeaderValueContentLengthWS
				continue
			}
			i++
			d := uint64(c - '0')
			if p.contentLength > (maxContentLength-d)/10 {
				return p.failAfterSpan(data, i, i, hpeInvalidContentLength, "Content-Length overflow")
			}
			p.contentLength = p.contentLength*10 + d

		case psHeaderValueContentLengthWS:
			if i == n {
				return true
			}
			switch data[i] {
			case ' ':
				i++
			case '\r', '\n':
				p.flags |= fContentLength
				p.state = psHeaderValueOtherwise
			default:
				return p.failAfterSpan(data, i, i, hpeInvalidContentLength, "Invalid character in Content-Length")
			}

		case psHeaderValueConnection:
			v, st := connectionTokens.match(data, &i, &p.lit, toLower)
			switch st {
			case litMore:
				return true
			case litMismatch:
				p.state = psHeaderValueConnectionToken
				continue
			}
			if v == hsGeneral { // a space or tab
				p.begin(connectionTokens, psHeaderValueConnection)
				continue
			}
			p.headerState = uint8(v)
			p.state = psHeaderValueConnectionWS

		case psHeaderValueConnectionWS:
			if i == n {
				return true
			}
			switch data[i] {
			case ',':
				i++
				p.setHeaderFlags()
				p.begin(connectionTokens, psHeaderValueConnection)
			case ' ':
				i++
			case '\r', '\n':
				p.state = psHeaderValueOtherwise
			default:
				p.headerState = hsGeneral
				p.state = psHeaderValueConnectionToken
			}

		case psHeaderValueConnectionToken:
			if i == n {
				return true
			}
			switch c := data[i]; {
			case c == ',':
				i++
				p.begin(connectionTokens, psHeaderValueConnection)
			case connTokenChars[c]:
				i++
			default:
				p.state = psHeaderValueOtherwise
			}

		case psHeaderValue:
			for i < n && headerChars[data[i]] {
				i++
			}
			if i == n {
				return true
			}
			p.state = psHeaderValueOtherwise

		case psHeaderValueOtherwise:
			if i == n {
				return true
			}
			switch data[i] {
			case '\r':
				i++
				if !p.endSpan(data, i-1, i, psHeaderValueAlmostDone) {
					return false
				}
			case '\n':
				if !p.endSpan(data, i, i, psHeaderValueLF) {
					return false
				}
			default:
				if p.lenient(lenientHeaders) {
					p.state = psHeaderValueLenient
					continue
				}
				return p.failAfterSpan(data, i, i, hpeInvalidHeaderToken, "Invalid header value char")
			}

		case psHeaderValueLF:
			if !p.lenient(lenientOptionalCRBeforeLF) {
				return p.fail(hpeCRExpected, "Missing expected CR after header value", i)
			}
			p.state = psHeaderValueAlmostDone

		case psHeaderValueLenient:
			for i < n && data[i] != '\r' && data[i] != '\n' {
				i++
			}
			if i == n {
				return true
			}
			if data[i] == '\r' {
				i++
				if !p.endSpan(data, i-1, i, psHeaderValueAlmostDone) {
					return false
				}
			} else if !p.endSpan(data, i, i, psHeaderValueAlmostDone) {
				return false
			}

		case psHeaderValueAlmostDone:
			if i == n {
				return true
			}
			if data[i] != '\n' {
				return p.fail(hpeLFExpected, "Missing expected LF after header value", i)
			}
			i++
			p.state = psHeaderValueLWS

		case psHeaderValueLWS:
			if i == n {
				return true
			}
			if c := data[i]; c == ' ' || c == '\t' {
				if !p.lenient(lenientHeaders) {
					return p.fail(hpeInvalidHeaderToken, "Unexpected whitespace after header value", i)
				}
				if p.headerState == hsTransferEncodingChunked {
					p.headerState = hsGeneral
				}
				p.state = psHeaderValueStartSpan
				continue
			}
			p.setHeaderFlags()
			p.state = psHeaderFieldStart

		case psHeadersAlmostDone:
			if i == n {
				return true
			}
			if data[i] == '\n' {
				i++
			} else if !p.lenient(lenientOptionalLFAfterCR) {
				return p.fail(hpeStrict, "Expected LF after headers", i)
			}
			p.state = psCheckTrailing

		case psCheckTrailing:
			if p.flags&fTrailing != 0 {
				if !p.notify(p.settings.onChunkComplete, "on_chunk_complete", hpeCBChunkComplete, i, psMessageDone) {
					return false
				}
				continue
			}
			p.beforeHeadersComplete()
			ret := 0
			if cb := p.settings.onHeadersComplete; cb != nil {
				ret = cb()
			}
			switch ret {
			case 0:
			case 1:
				p.flags |= fSkipBody
			case 2:
				p.upgrade = 1
				p.flags |= fSkipBody
			case hpePaused:
				return p.pauseAt(hpePaused, "Paused by on_headers_complete", i, psHeadersDone)
			default:
				return p.fail(hpeCBHeadersComplete, "User callback error", i)
			}
			p.state = psHeadersDone

		case psHeadersDone:
			switch p.afterHeadersComplete() {
			case bodyNone:
				if !p.notify(p.settings.onMessageComplete, "on_message_complete", hpeCBMessageComplete, i, psCleanup) {
					return false
				}
			case bodyUpgrade:
				if !p.notify(p.settings.onMessageComplete, "on_message_complete", hpeCBMessageComplete, i, psUpgradePause) {
					return false
				}
			case bodyChunked:
				p.state = psChunkSizeStart
			case bodyLength:
				p.state = psBodyIdentity
			case bodyEOF:
				p.finish = finishSafeWithCB
				p.state = psBodyIdentityEOF
			case bodyBadTransferEncoding:
				return p.fail(hpeInvalidTransferEncoding, "Request has invalid `Transfer-Encoding`", i)
			}

		case psBodyIdentity, psChunkData:
			if i == n {
				return true
			}
			p.startSpan(spanBody, i)
			if p.state == psBodyIdentity {
				p.state = psBodyIdentityConsume
			} else {
				p.state = psChunkDataConsume
			}

		case psBodyIdentityConsume, psChunkDataConsume:
			if uint64(n-i) < p.contentLength {
				p.contentLength -= uint64(n - i)
				return true
			}
			i += int(p.contentLength)
			p.contentLength = 0
			next := psMessageDone
			if p.state == psChunkDataConsume {
				p.lit = litPos{}
				next = psChunkDataAlmostDone
			}
			if !p.endSpan(data, i, i, next) {
				return false
			}

		case psBodyIdentityEOF:
			if i == n {
				return true
			}
			p.startSpan(spanBody, i)
			p.state = psEOF

		case psEOF:
			return true

		case psChunkSizeStart:
			p.contentLength = 0
			p.state = psChunkSizeDigit

		case psChunkSizeDigit, psChunkSize:
			if i == n {
				return true
			}
			d, ok := hexValue(data[i])
			if !ok {
				if p.state == psChunkSizeDigit {
					return p.fail(hpeInvalidChunkSize, "Invalid character in chunk size", i)
				}
				p.state = psChunkSizeOtherwise
				continue
			}
			i++
			if p.contentLength > (maxContentLength-d)/16 {
				return p.fail(hpeInvalidChunkSize, "Chunk size overflow", i)
			}
			p.contentLength = p.contentLength*16 + d
			p.state = psChunkSize

		case psChunkSizeOtherwise:
			if i == n {
				return true
			}
			switch data[i] {
			case ' ', '\t':
				i++
				if !p.lenient(lenientSpacesAfterChunkSize) {
					return p.fail(hpeInvalidChunkSize, "Invalid character in chunk size", i)
				}
			case '\r':
				i++
				p.state = psChunkSizeAlmostDone
			case '\n':
				i++
				if !p.lenient(lenientOptionalCRBeforeLF) {
					return p.fail(hpeCRExpected, "Missing expected CR after chunk size", i)
				}
				p.state = psChunkSizeAlmostDone
			case ';':
				i++
				p.state = psChunkExtensions
			default:
				return p.fail(hpeInvalidChunkSize, "Invalid character in chunk size", i)
			}

		case psChunkExtensions:
			if i == n {
				return true
			}
			if c := data[i]; c == ' ' || c == '\r' {
				return p.fail(hpeStrict, "Invalid character in chunk extensions", i+1)
			}
			p.startSpan(spanChunkExtName, i)
			p.state = psChunkExtensionName

		case psChunkExtensionName:
			for i < n && tokenChars[data[i]] {
				i++
			}
			if i == n {
				return true
			}
			switch data[i] {
			case '=':
				i++
				if !p.endSpan(data, i-1, i, psChunkExtensionValueStart) {
					return false
				}
			case ';':
				i++
				if !p.endSpan(data, i-1, i, psChunkExtensions) {
					return false
				}
			case '\r':
				i++
				if !p.endSpan(data, i-1, i, psChunkSizeAlmostDone) {
					return false
				}
			case '\n':
				if !p.endSpan(data, i, i, psChunkExtensionNameLF) {
					return false
				}
			default:
				return p.failAfterSpan(data, i, i+1, hpeStrict, "Invalid character in chunk extensions name")
			}

		case psChunkExtensionNameLF, psChunkExtensionValueLF:
			if !p.lenient(lenientOptionalCRBeforeLF) {
				what := "name"
				if p.state == psChunkExtensionValueLF {
					what = "value"
				}
				return p.fail(hpeCRExpected, "Missing expected CR after chunk extension "+what, i)
			}
			p.state = psChunkSizeAlmostDone

		case psChunkExtensionValueStart:
			if i == n {
				return true
			}
			p.startSpan(spanChunkExtValue, i)
			p.state = psChunkExtensionValue

		case psChunkExtensionValue:
			for i < n && tokenChars[data[i]] {
				i++
			}
			if i == n {
				return true
			}
			switch data[i] {
			case '"':
				i++
				p.state = psChunkExtensionQuotedValue
			case ';':
				i++
				if !p.endSpan(data, i-1, i, psChunkExtensions) {
					return false
				}
			case '\r':
				i++
				if !p.endSpan(data, i-1, i, psChunkSizeAlmostDone) {
					return false
				}
			case '\n':
				if !p.endSpan(data, i, i, psChunkExtensionValueLF) {
					return false
				}
			default:
				return p.failAfterSpan(data, i, i+1, hpeStrict, "Invalid character in chunk extensions value")
			}

		case psChunkExtensionQuotedValue:
			for i < n && quotedStringChars[data[i]] {
				i++
			}
			if i == n {
				return true
			}
			switch data[i] {
			case '"':
				i++
				if !p.endSpan(data, i, i, psChunkExtensionQuotedValueDone) {
					return false
				}
			case '\\':
				i++
				p.state = psChunkExtensionQuotedPair
			default:
				return p.failAfterSpan(data, i, i+1, hpeStrict, "Invalid character in chunk extensions quoted value")
			}

		case psChunkExtensionQuotedPair:
			if i == n {
				return true
			}
			if !quotedPairChars[data[i]] {
				return p.failAfterSpan(data, i, i+1, hpeStrict, "Invalid quoted-pair in chunk extensions quoted value")
			}
			i++
			p.state = psChunkExtensionQuotedValue

		case psChunkExtensionQuotedValueDone:
			if i == n {
				return true
			}
			switch data[i] {
			case ';':
				i++
				p.state = psChunkExtensions
			case '\r':
				i++
				p.state = psChunkSizeAlmostDone
			case '\n':
				p.state = psChunkExtensionValueLF
			default:
				return p.fail(hpeStrict, "Invalid character in chunk extensions quote value", i)
			}

		case psChunkSizeAlmostDone:
			if i == n {
				return true
			}
			if data[i] == '\n' {
				i++
			} else if !p.lenient(lenientOptionalLFAfterCR) {
				return p.fail(hpeStrict, "Expected LF after chunk size", i)
			}
			p.state = psChunkHeader

		case psChunkHeader:
			if !p.notify(p.settings.onChunkHeader, "on_chunk_header", hpeCBChunkHeader, i, psChunkHeaderDone) {
				return false
			}

		case psChunkHeaderDone:
			if p.contentLength == 0 {
				p.flags |= fTrailing
				p.state = psHeaderFieldStart
			} else {
				p.state = psChunkData
			}

		case psChunkDataAlmostDone:
			if i == n {
				return true
			}
			c := data[i]
			switch {
			case p.lit.depth == 0 && c == '\r':
				i++
				p.lit.depth = 1
				continue
			case c == '\n':
				i++
				if p.lit.depth == 0 && !p.lenient(lenientOptionalCRBeforeLF) {
					return p.fail(hpeCRExpected, "Missing expected CR after chunk data", i)
				}
			case !p.lenient(lenientOptionalCRLFAfterChunk):
				return p.fail(hpeStrict, "Expected LF after chunk data", i)
			}
			p.state = psChunkComplete

		case psChunkComplete:
			if !p.notify(p.settings.onChunkComplete, "on_chunk_complete", hpeCBChunkComplete, i, psChunkSizeStart) {
				return false
			}

		case psMessageDone:
			if !p.notify(p.settings.onMessageComplete, "on_message_complete", hpeCBMessageComplete, i, psUpgradeAfterDone) {
				return false
			}

		case psUpgradeAfterDone:
			if p.upgrade == 1 {
				p.state = psUpgradePause
			} else {
				p.state = psCleanup
			}

		case psUpgradePause:
			return p.pauseAt(hpePausedUpgrade, "Pause on CONNECT/Upgrade", i, psCleanup)

		case psCleanup:
			if p.afterMessageComplete() {
				p.contentLength = 0
			} else {
				p.finish = finishSafe
				if !p.lenient(lenientKeepAlive) {
					p.state = psClosed
					continue
				}
			}
			p.initialDone = true
			p.finish = finishSafe
			p.state = psStart

		case psClosed:
			for i < n && (data[i] == '\r' || data[i] == '\n') {
				i++
			}
			if i == n {
				return true
			}
			i++
			if !p.lenient(lenientDataAfterClose) {
				return p.fail(hpeClosedConnection, "Data after `Connection: close`", i)
			}

		case psFail:
			return p.fail(p.pendCode, p.pendReason, i)

		case psDead:
			return false
		}
	}
}

func (p *parser) failURL(at int) bool {
	return p.fail(hpeInvalidURL, "Invalid characters in url", at)
}

// endURL handles a byte the URL states don't take: a space before the version or a CR or LF
// ending an HTTP/0.9 request line end the URL; anything else fails with invalid.
func (p *parser) endURL(data []byte, i int, invalid string) bool {
	var next pstate
	switch c := data[i]; {
	case c == ' ':
		next = psURLSkipToHTTP
	case c == '\r':
		p.lit = litPos{}
		next = psURLSkipCRLF
	case c == '\n':
		next = psURLSkipToHTTP09
	case isTabFF(c):
		return p.failURL(i + 1)
	default:
		return p.fail(hpeInvalidURL, invalid, i)
	}
	return p.endSpan(data, i, i, next)
}

// headerValueStart dispatches a value's first byte by the header it belongs to.
func (p *parser) headerValueStart(data []byte, i int) bool {
	switch p.headerState {
	case hsUpgrade:
		p.flags |= fUpgrade
		p.headerState = hsGeneral
		p.state = psHeaderValue
	case hsTransferEncoding:
		if p.flags&fChunked != 0 && p.forbidAfterChunked() {
			return p.failAfterSpan(data, i, i+1, hpeInvalidTransferEncoding, "Invalid `Transfer-Encoding` header value")
		}
		p.flags |= fTransferEncoding
		p.flags &^= fChunked
		p.begin(teChunked, psHeaderValueTEChunked)
	case hsContentLength:
		if p.flags&fContentLength != 0 {
			return p.fail(hpeUnexpectedContentLength, "Duplicate Content-Length", i)
		}
		p.state = psHeaderValueContentLength
	case hsConnection:
		p.begin(connectionTokens, psHeaderValueConnection)
	default:
		p.state = psHeaderValue
	}
	return true
}

// forbidAfterChunked: in a request, no encoding may follow chunked.
func (p *parser) forbidAfterChunked() bool {
	return p.typ == typeRequest && !p.lenient(lenientTransferEncoding)
}

// setHeaderFlags records what a finished Connection or Transfer-Encoding value said.
func (p *parser) setHeaderFlags() {
	switch p.headerState {
	case hsConnectionKeepAlive:
		p.flags |= fConnectionKeepAlive
		p.headerState = hsConnection
	case hsConnectionClose:
		p.flags |= fConnectionClose
		p.headerState = hsConnection
	case hsConnectionUpgrade:
		p.flags |= fConnectionUpgrade
		p.headerState = hsConnection
	case hsTransferEncodingChunked:
		p.flags |= fChunked
	}
}

func (p *parser) beforeHeadersComplete() {
	if p.flags&fUpgrade != 0 && p.flags&fConnectionUpgrade != 0 {
		// For responses, "Upgrade: foo" and "Connection: upgrade" are mandatory only on a 101.
		p.upgrade = b2u8(p.typ == typeRequest || p.statusCode == 101)
	} else {
		p.upgrade = b2u8(p.method == methodConnect)
	}
}

type bodyKind int

const (
	bodyNone bodyKind = iota
	bodyUpgrade
	bodyChunked
	bodyLength
	bodyEOF
	bodyBadTransferEncoding
)

// afterHeadersComplete decides how the message's body is framed.
func (p *parser) afterHeadersComplete() bodyKind {
	hasBody := p.flags&fChunked != 0 || p.contentLength > 0
	if (p.upgrade != 0 && (p.method == methodConnect || p.flags&fSkipBody != 0 || !hasBody)) ||
		(p.typ == typeResponse && p.statusCode == 101) {
		return bodyUpgrade
	}
	if p.typ == typeResponse && p.statusCode == 100 {
		return bodyNone
	}
	switch {
	case p.flags&fSkipBody != 0 || (p.typ == typeResponse &&
		(p.statusCode == 102 || p.statusCode == 103 || p.statusCode == 204 || p.statusCode == 304)):
		return bodyNone
	case p.flags&fChunked != 0:
		return bodyChunked
	case p.flags&fTransferEncoding != 0:
		if p.typ == typeRequest && !p.lenient(lenientChunkedLength) && !p.lenient(lenientTransferEncoding) {
			return bodyBadTransferEncoding
		}
		return bodyEOF
	case p.flags&fContentLength == 0:
		if p.messageNeedsEOF() {
			return bodyEOF
		}
		return bodyNone
	case p.contentLength == 0:
		return bodyNone
	}
	return bodyLength
}

// afterMessageComplete resets the message flags; it says whether the connection stays open.
func (p *parser) afterMessageComplete() bool {
	keep := p.shouldKeepAlive()
	p.finish = finishSafe
	p.flags = 0
	return keep
}

func (p *parser) messageNeedsEOF() bool {
	if p.typ == typeRequest {
		return false
	}
	if p.statusCode/100 == 1 || p.statusCode == 204 || p.statusCode == 304 || p.flags&fSkipBody != 0 {
		return false
	}
	if p.flags&fTransferEncoding != 0 && p.flags&fChunked == 0 {
		return true
	}
	return p.flags&(fChunked|fContentLength) == 0
}

func (p *parser) shouldKeepAlive() bool {
	if p.httpMajor > 0 && p.httpMinor > 0 {
		if p.flags&fConnectionClose != 0 {
			return false
		}
	} else if p.flags&fConnectionKeepAlive == 0 {
		return false
	}
	return !p.messageNeedsEOF()
}

// finishParse is the end of the stream: an error when a message was cut short.
func (p *parser) finishParse() int32 {
	if p.err != 0 {
		return 0
	}
	switch p.finish {
	case finishSafeWithCB:
		if cb := p.settings.onMessageComplete; cb != nil {
			if err := cb(); err != hpeOK {
				return int32(err)
			}
		}
		return hpeOK
	case finishSafe:
		return hpeOK
	}
	p.reason = "Invalid EOF state"
	return hpeInvalidEOFState
}

func (p *parser) pause() {
	if p.err == hpeOK {
		p.err, p.reason = hpePaused, "Paused"
	}
}

func (p *parser) resume() {
	if p.err == hpePaused {
		p.err = 0
	}
}

func (p *parser) resumeAfterUpgrade() {
	if p.err == hpePausedUpgrade {
		p.err = 0
	}
}

const maxContentLength = 1<<64 - 1

func knownVersion(major, minor uint8) bool {
	switch major {
	case 0:
		return minor == 9
	case 1:
		return minor <= 1
	case 2:
		return minor == 0
	}
	return false
}

// literals is a set of byte strings matched one byte at a time, as llhttp matches methods and
// header names: a byte that continues no key ends the match, unconsumed, with the key matched so
// far if it is one.
type literals struct {
	keys []string
	vals []int
}

// litPos is progress through a literals: the keys in [lo, hi) share the depth bytes read so far.
type litPos struct {
	lo, hi, depth int
}

type litStatus int

const (
	litDone litStatus = iota
	litMore
	litMismatch
)

func newLiterals(m map[string]int) *literals {
	l := &literals{}
	for k := range m {
		l.keys = append(l.keys, k)
	}
	slices.Sort(l.keys)
	for _, k := range l.keys {
		l.vals = append(l.vals, m[k])
	}
	return l
}

// match reads data from *i on; litMore means it needs more input, with pos saved.
func (l *literals) match(data []byte, i *int, pos *litPos, conv func(byte) byte) (int, litStatus) {
	for {
		exact := len(l.keys[pos.lo]) == pos.depth
		longer := pos.lo+b2i(exact) < pos.hi
		if exact && !longer {
			return l.vals[pos.lo], litDone
		}
		if *i == len(data) {
			return 0, litMore
		}
		c := data[*i]
		if conv != nil {
			c = conv(c)
		}
		lo, hi := pos.lo+b2i(exact), pos.hi
		for lo < hi && l.keys[lo][pos.depth] != c {
			lo++
		}
		for hi > lo && l.keys[hi-1][pos.depth] != c {
			hi--
		}
		if lo == hi {
			if exact {
				return l.vals[pos.lo], litDone
			}
			return 0, litMismatch
		}
		*i++
		pos.lo, pos.hi, pos.depth = lo, hi, pos.depth+1
	}
}

const (
	protoSpace   = 3
	hMethodsHTTP = -1 // "HTTP/": a response after all
)

var (
	methodLits = newLiterals(func() map[string]int {
		m := map[string]int{}
		for v, name := range methodNames {
			m[name] = v
		}
		return m
	}())
	hMethods         = newLiterals(map[string]int{"HEAD": 2, "HTTP/": hMethodsHTTP})
	protocols        = newLiterals(map[string]int{"HTTP/": 0, "RTSP/": 1, "ICE/": 2, " ": protoSpace})
	specialHeaders   = newLiterals(map[string]int{"connection": hsConnection, "content-length": hsContentLength, "proxy-connection": hsConnection, "transfer-encoding": hsTransferEncoding, "upgrade": hsUpgrade})
	connectionTokens = newLiterals(map[string]int{" ": hsGeneral, "\t": hsGeneral, "close": hsConnectionClose, "upgrade": hsConnectionUpgrade, "keep-alive": hsConnectionKeepAlive})
	teChunked        = newLiterals(map[string]int{"chunked": 1})

	// protoMethods are the methods each protocol of the request line allows.
	protoMethods = [3][256]bool{
		methodSet(0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 34, 33, 46),
		methodSet(6, 35, 36, 37, 38, 39, 40, 41, 42, 43, 44, 45, 1, 3),
		methodSet(33),
	}
	protoMethodErrors = [3]string{
		"Invalid method for HTTP/x.x request",
		"Invalid method for RTSP/x.x request",
		"Expected SOURCE method for ICE/x.x request",
	}
)

func methodSet(ms ...int) (s [256]bool) {
	for _, m := range ms {
		s[m] = true
	}
	return s
}

// The byte classes of llhttp's constants.ts.
var (
	tokenChars        = charClass("!#$%&'*+-.^_`|~", true)
	urlChars          = charClass("!\"$%&'()*+,-./:;<=>@[\\]^_`{|}~", true)
	userinfoChars     = charClass("-_.!~*'()%;:&=+$,", true)
	headerChars       = byteRange('\t', 32, 255, 127)
	connTokenChars    = byteRange('\t', 32, 255, 127, ',')
	quotedStringChars = byteRange('\t', 0x20, 0xff, '"', '\\')
	quotedPairChars   = byteRange('\t', 0x20, 0xff, 0x7f)
)

func charClass(extra string, alnum bool) (t [256]bool) {
	for i := 0; i < len(extra); i++ {
		t[extra[i]] = true
	}
	if alnum {
		for c := 0; c < 256; c++ {
			if isAlpha(byte(c)) || isDigit(byte(c)) {
				t[c] = true
			}
		}
	}
	return t
}

// byteRange is single, then lo to hi, without the excluded bytes.
func byteRange(single byte, lo, hi int, excluded ...byte) (t [256]bool) {
	t[single] = true
	for c := lo; c <= hi; c++ {
		t[c] = true
	}
	for _, c := range excluded {
		t[c] = false
	}
	return t
}

func isAlpha(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }
func isDigit(c byte) bool { return c >= '0' && c <= '9' }
func isTabFF(c byte) bool { return c == '\t' || c == '\f' }

func toLowerUnsafe(c byte) byte { return c | 0x20 }

func hexValue(c byte) (uint64, bool) {
	switch {
	case isDigit(c):
		return uint64(c - '0'), true
	case c|0x20 >= 'a' && c|0x20 <= 'f':
		return uint64(c|0x20-'a') + 10, true
	}
	return 0, false
}

func toLower(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c | 0x20
	}
	return c
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func b2u8(b bool) uint8 {
	if b {
		return 1
	}
	return 0
}
