package http

import (
	"errors"
	"sort"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
)

// internalBinding('http_parser') (src/node_http_parser.cc): Parser, llhttp under node's callbacks,
// and ConnectionsList, the server's record of its connections for the header and request timeouts.

// The parser's callbacks, by index on the parser object, and its limits.
const (
	kOnMessageBegin    = 0
	kOnHeaders         = 1
	kOnHeadersComplete = 2
	kOnBody            = 3
	kOnMessageComplete = 4
	kOnExecute         = 5
	kOnTimeout         = 6

	maxHeaderFieldsCount    = 32
	maxChunkExtensionsSize  = 16384
	defaultMaxHeaderSize    = 16 * 1024
	lenientAll              = 0x3ff
	providerIncomingMessage = "HTTPINCOMINGMESSAGE"
	providerClientRequest   = "HTTPCLIENTREQUEST"
)

// stringPtr accumulates a span the parser delivers in pieces (node's StringPtr).
type stringPtr struct{ b []byte }

func (s *stringPtr) reset()          { s.b = s.b[:0] }
func (s *stringPtr) update(p []byte) { s.b = append(s.b, p...) }
func (s *stringPtr) str() string     { return latin1(s.b) }
func (s *stringPtr) trimmed() string {
	b := s.b
	for len(b) > 0 && (b[len(b)-1] == ' ' || b[len(b)-1] == '\t') {
		b = b[:len(b)-1]
	}
	return latin1(b)
}

// latin1 is OneByteString: each byte a code unit.
func latin1(b []byte) string {
	ascii := true
	for _, c := range b {
		if c >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return string(b)
	}
	var sb strings.Builder
	for _, c := range b {
		sb.WriteRune(rune(c))
	}
	return sb.String()
}

// httpParser is node's Parser.
type httpParser struct {
	r      *js.Runtime
	loop   *eventloop.EventLoop
	wrap   *eventloop.AsyncWrap // its object, strong until close as node's Parser keeps it
	p      parser
	fields [maxHeaderFieldsCount]stringPtr
	values [maxHeaderFieldsCount]stringPtr
	url    stringPtr
	status stringPtr

	numFields, numValues int
	haveFlushed          bool
	gotException         bool
	jsErr                error // what the JS callback threw
	headersCompleted     bool
	headerNread          uint64
	chunkExtNread        uint64
	maxHeaderSize        uint64
	lastMessageStart     int64
	conns                *connectionsList
	current              []byte
	stream               streambase.Base
	common               *commonMod // _http_common, once loaded
	list                 []js.Value // headers' scratch
}

type connectionsList struct {
	all    map[*httpParser]bool
	active map[*httpParser]bool
}

func (c *connectionsList) sorted(set map[*httpParser]bool) []*httpParser {
	out := make([]*httpParser, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	// ParserComparator: idle parsers (no message started) first, then by start time.
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].lastMessageStart, out[j].lastMessageStart
		switch {
		case a == 0 && b == 0:
			return false
		case a == 0:
			return true
		case b == 0:
			return false
		}
		return a < b
	})
	return out
}

func (h *httpParser) cb(index int) (js.Value, error) {
	return h.wrap.Object().GetIndex(int64(index))
}

// body is cb's Go body when cb is the callback _http_common set at index, nil otherwise: the call
// then runs it with no JavaScript call in between.
func (h *httpParser) body(index int, cb js.Value) js.Func {
	if h.common == nil {
		if h.common = commonOf(h.r); h.common == nil {
			return nil
		}
	}
	var f goutil.HostFn
	switch index {
	case kOnHeaders:
		f = h.common.onHeaders
	case kOnHeadersComplete:
		f = h.common.onHeadersComplete
	case kOnBody:
		f = h.common.onBody
	case kOnMessageComplete:
		f = h.common.onMessageComplete
	}
	if f.Fn != nil && cb.StrictEquals(f.V) {
		return f.Fn
	}
	return nil
}

func (h *httpParser) trackHeader(n int) int {
	h.headerNread += uint64(n)
	if h.headerNread >= h.maxHeaderSize {
		h.p.reason = "HPE_HEADER_OVERFLOW:Header overflow"
		return hpeUser
	}
	return 0
}

func (h *httpParser) onMessageBegin() int {
	if h.conns != nil {
		delete(h.conns.all, h)
		delete(h.conns.active, h)
	}
	h.numFields, h.numValues = 0, 0
	h.headersCompleted = false
	h.chunkExtNread = 0
	h.lastMessageStart = nodehost.Hrtime()
	h.url.reset()
	h.status.reset()
	if h.conns != nil {
		h.conns.all[h] = true
		h.conns.active[h] = true
	}
	cb, err := h.cb(kOnMessageBegin)
	if err != nil {
		return h.fail(err)
	}
	if cb.IsFunction() {
		if _, err := h.loop.CallInScope(h.wrap, h.wrap.Object(), cb); err != nil {
			h.jsErr = err
		}
	}
	return 0
}

func (h *httpParser) fail(err error) int {
	h.jsErr = err
	h.gotException = true
	return -1
}

func (h *httpParser) onURL(b []byte) int {
	if rv := h.trackHeader(len(b)); rv != 0 {
		return rv
	}
	h.url.update(b)
	return 0
}

func (h *httpParser) onStatus(b []byte) int {
	if rv := h.trackHeader(len(b)); rv != 0 {
		return rv
	}
	h.status.update(b)
	return 0
}

func (h *httpParser) onHeaderField(b []byte) int {
	if rv := h.trackHeader(len(b)); rv != 0 {
		return rv
	}
	if h.numFields == h.numValues {
		h.numFields++
		if h.numFields == maxHeaderFieldsCount {
			h.flush()
			h.numFields = 1
			h.numValues = 0
		}
		h.fields[h.numFields-1].reset()
	}
	h.fields[h.numFields-1].update(b)
	return 0
}

func (h *httpParser) onHeaderValue(b []byte) int {
	if rv := h.trackHeader(len(b)); rv != 0 {
		return rv
	}
	if h.numValues != h.numFields {
		h.numValues++
		h.values[h.numValues-1].reset()
	}
	h.values[h.numValues-1].update(b)
	return 0
}

// headers is the array [field, value, ...] of the headers so far (CreateHeaders), a known field
// name spelled as usual taken from _http_incoming's own strings.
func (h *httpParser) headers() (js.Value, error) {
	r := h.r
	if h.common == nil {
		h.common = commonOf(r)
	}
	list := h.list[:0]
	for i := 0; i < h.numValues; i++ {
		var f js.Value
		known := false
		if h.common != nil {
			f, known = h.common.in.knownField(h.fields[i].b)
		}
		var err error
		if !known {
			if f, err = r.ToValue(h.fields[i].str()); err != nil {
				return js.Value{}, err
			}
		}
		v, err := r.ToValue(h.values[i].trimmed())
		if err != nil {
			return js.Value{}, err
		}
		list = append(list, f, v)
	}
	arr, err := r.NewArray(list...)
	clear(list)
	h.list = list[:0]
	return arr, err
}

// flush hands the headers so far to kOnHeaders(headers, url): more than 32, or trailers.
func (h *httpParser) flush() {
	cb, err := h.cb(kOnHeaders)
	if err != nil || !cb.IsFunction() {
		return
	}
	hv, err := h.headers()
	if err != nil {
		h.gotException, h.jsErr = true, err
		return
	}
	uv, err := h.r.ToValue(h.url.str())
	if err != nil {
		h.gotException, h.jsErr = true, err
		return
	}
	if _, err := h.loop.MakeCallbackDirect(h.wrap, h.wrap.Object(), cb, h.body(kOnHeaders, cb), hv, uv); err != nil {
		h.gotException, h.jsErr = true, err
	}
	h.url.reset()
	h.haveFlushed = true
}

// onHeadersComplete calls kOnHeadersComplete(versionMajor, versionMinor, headers, method, url,
// statusCode, statusMessage, upgrade, shouldKeepAlive); its result tells llhttp to skip the body.
func (h *httpParser) onHeadersComplete() int {
	h.headersCompleted = true
	h.headerNread = 0
	cb, err := h.cb(kOnHeadersComplete)
	if err != nil {
		return h.fail(err)
	}
	if !cb.IsFunction() {
		return 0
	}
	r := h.r
	args := make([]js.Value, 9)
	if h.haveFlushed {
		h.flush()
	} else {
		if args[2], err = h.headers(); err != nil {
			return h.fail(err)
		}
		if h.p.typ == typeRequest {
			if args[4], err = r.ToValue(h.url.str()); err != nil {
				return h.fail(err)
			}
		}
	}
	h.numFields, h.numValues = 0, 0
	if h.p.typ == typeRequest {
		args[3] = r.Number(float64(h.p.method))
	}
	if h.p.typ == typeResponse {
		args[5] = r.Number(float64(h.p.statusCode))
		if args[6], err = r.ToValue(h.status.str()); err != nil {
			return h.fail(err)
		}
	}
	args[0] = r.Number(float64(h.p.httpMajor))
	args[1] = r.Number(float64(h.p.httpMinor))
	args[8] = r.Bool(h.p.shouldKeepAlive())
	args[7] = r.Bool(h.p.upgrade != 0)
	ret, err := h.loop.CallInScopeDirect(h.wrap, h.wrap.Object(), cb, h.body(kOnHeadersComplete, cb), args...)
	if err != nil {
		return h.fail(err)
	}
	n, err := ret.ToInteger()
	if err != nil {
		return h.fail(err)
	}
	return int(n)
}

func (h *httpParser) onBody(b []byte) int {
	if len(b) == 0 {
		return 0
	}
	cb, err := h.cb(kOnBody)
	if err != nil {
		return h.fail(err)
	}
	if !cb.IsFunction() {
		return 0
	}
	buf, err := buffer.WrapBytes(h.r, append([]byte(nil), b...))
	if err != nil {
		return h.fail(err)
	}
	if _, err := h.loop.MakeCallbackDirect(h.wrap, h.wrap.Object(), cb, h.body(kOnBody, cb), buf); err != nil {
		h.gotException, h.jsErr = true, err
		h.p.reason = "HPE_JS_EXCEPTION:JS Exception"
		return hpeUser
	}
	return 0
}

func (h *httpParser) onMessageComplete() int {
	if h.conns != nil {
		delete(h.conns.all, h)
		delete(h.conns.active, h)
	}
	h.lastMessageStart = 0
	if h.conns != nil {
		h.conns.all[h] = true
	}
	if h.numFields > 0 {
		h.flush() // the trailers
	}
	cb, err := h.cb(kOnMessageComplete)
	if err != nil {
		return h.fail(err)
	}
	if !cb.IsFunction() {
		return 0
	}
	if _, err := h.loop.CallInScopeDirect(h.wrap, h.wrap.Object(), cb, h.body(kOnMessageComplete, cb)); err != nil {
		return h.fail(err)
	}
	return 0
}

func (h *httpParser) onChunkExtension(b []byte) int {
	h.chunkExtNread += uint64(len(b))
	if h.chunkExtNread > maxChunkExtensionsSize {
		h.p.reason = "HPE_CHUNK_EXTENSIONS_OVERFLOW:Chunk extensions overflow"
		return hpeUser
	}
	return 0
}

// init is Parser::Init.
func (h *httpParser) init(typ uint8, maxHeaderSize uint64, lenient int64) {
	st := &settings{
		onMessageBegin:       h.onMessageBegin,
		onURL:                h.onURL,
		onStatus:             h.onStatus,
		onHeaderField:        h.onHeaderField,
		onHeaderValue:        h.onHeaderValue,
		onChunkExtensionName: h.onChunkExtension,
		onChunkExtValue:      h.onChunkExtension,
		onHeadersComplete:    h.onHeadersComplete,
		onBody:               h.onBody,
		onMessageComplete:    h.onMessageComplete,
		onChunkHeader:        func() int { h.headerNread, h.chunkExtNread = 0, 0; return 0 },
		onChunkComplete:      func() int { h.headerNread = 0; return 0 },
	}
	h.p.init(typ, st)
	h.p.lenientFlags = uint16(lenient & lenientAll)
	h.headerNread = 0
	h.url.reset()
	h.status.reset()
	h.numFields, h.numValues = 0, 0
	h.haveFlushed, h.gotException, h.headersCompleted = false, false, false
	h.maxHeaderSize = maxHeaderSize
}

// execute is Parser::Execute: the bytes parsed, a parse error (an Error with bytesParsed, code and
// reason), or, after an exception in a callback, that exception. data nil is finish.
func (h *httpParser) execute(data []byte) (js.Value, error) {
	r := h.r
	h.current = data
	h.gotException = false
	h.jsErr = nil
	var errno int32
	if data == nil {
		errno = h.p.finishParse()
	} else {
		errno = h.p.execute(data)
	}
	nread := len(data)
	if errno != hpeOK {
		nread = h.p.errorPos
		if errno == hpePausedUpgrade {
			errno = hpeOK
			h.p.resumeAfterUpgrade()
		}
	}
	h.current = nil
	if h.gotException || h.jsErr != nil {
		if h.jsErr != nil {
			return js.Value{}, h.jsErr
		}
		return js.Value{}, errors.New("http_parser: callback failed")
	}
	if h.p.upgrade == 0 && errno != hpeOK {
		e, err := r.NewError("Error", "Parse Error")
		if err != nil {
			return js.Value{}, err
		}
		code, reason := errnoNames[errno], h.p.reason
		if errno == hpeUser {
			if i := strings.IndexByte(reason, ':'); i >= 0 {
				code, reason = reason[:i], reason[i+1:]
			}
		}
		for _, kv := range []struct {
			k string
			v any
		}{{"bytesParsed", nread}, {"code", code}, {"reason", reason}} {
			if err := e.Set(kv.k, kv.v); err != nil {
				return js.Value{}, err
			}
		}
		return e, nil
	}
	if data == nil {
		return js.Value{}, nil
	}
	return r.ToValue(nread)
}

// onStreamRead is Parser::OnStreamRead, the parser consuming its socket: the bytes executed, and
// kOnExecute(result) with them as the current buffer; the end and errors go on to onread.
func (h *httpParser) onStreamRead(nread int, data []byte) error {
	if nread < 0 {
		return h.stream.Core().EmitToJS(nread, nil)
	}
	ret, err := h.execute(data)
	if err != nil {
		return err
	}
	cb, err := h.cb(kOnExecute)
	if err != nil || !cb.IsFunction() {
		return err
	}
	h.current = data
	_, err = h.loop.MakeCallback(h.wrap, h.wrap.Object(), cb, ret)
	h.current = nil
	return err
}

func itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return itoa(i/10) + string(rune('0'+i%10))
}

func parserBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	asyncProto, err := streambase.AsyncWrapPrototype(r)
	if err != nil {
		return js.Value{}, err
	}
	parserOf := func(this js.Value) (*httpParser, error) {
		if d, ok := r.HostData(this); ok {
			if h, ok := d.(*httpParser); ok {
				return h, nil
			}
		}
		return nil, nerrors.Throw(r.NewError("TypeError", "Illegal invocation"))
	}
	ctor, err := r.NewScopedAPIConstructor("HTTPParser", func(call js.FunctionCall) (js.Value, error) {
		loop := eventloop.Get(r)
		if loop == nil {
			return js.Value{}, nerrors.Throw(r.NewError("Error", "HTTPParser needs an event loop"))
		}
		h := &httpParser{r: r, loop: loop, maxHeaderSize: defaultMaxHeaderSize}
		w, err := loop.NewAsyncWrap(call.This, eventloop.Provider(providerIncomingMessage))
		if err != nil {
			return js.Value{}, err
		}
		h.wrap = w
		return js.Value{}, r.SetHostData(call.This, h)
	})
	if err != nil {
		return js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := goutil.DropConstructor(proto); err != nil {
		return js.Value{}, err
	}
	if err := proto.SetPrototype(asyncProto); err != nil {
		return js.Value{}, err
	}
	for _, c := range []struct {
		k string
		v int
	}{{"REQUEST", typeRequest}, {"RESPONSE", typeResponse}, {"kOnMessageBegin", kOnMessageBegin},
		{"kOnHeaders", kOnHeaders}, {"kOnHeadersComplete", kOnHeadersComplete}, {"kOnBody", kOnBody},
		{"kOnMessageComplete", kOnMessageComplete}, {"kOnExecute", kOnExecute}, {"kOnTimeout", kOnTimeout},
		{"kLenientNone", 0}, {"kLenientHeaders", lenientHeaders}, {"kLenientChunkedLength", lenientChunkedLength},
		{"kLenientKeepAlive", lenientKeepAlive}, {"kLenientTransferEncoding", lenientTransferEncoding},
		{"kLenientVersion", lenientVersion}, {"kLenientDataAfterClose", lenientDataAfterClose},
		{"kLenientOptionalLFAfterCR", lenientOptionalLFAfterCR},
		{"kLenientOptionalCRLFAfterChunk", lenientOptionalCRLFAfterChunk},
		{"kLenientOptionalCRBeforeLF", lenientOptionalCRBeforeLF},
		{"kLenientSpacesAfterChunkSize", lenientSpacesAfterChunkSize}, {"kLenientAll", lenientAll}} {
		if err := ctor.Set(c.k, c.v); err != nil {
			return js.Value{}, err
		}
	}
	method := func(f func(h *httpParser, call js.FunctionCall) (js.Value, error)) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			h, err := parserOf(call.This)
			if err != nil {
				return js.Value{}, err
			}
			return f(h, call)
		}
	}
	listOf := func(v js.Value) *connectionsList {
		if d, ok := r.HostData(v); ok {
			if c, ok := d.(*connectionsList); ok {
				return c
			}
		}
		return nil
	}
	fns := []struct {
		name string
		fn   js.Func
	}{
		{"close", method(func(h *httpParser, call js.FunctionCall) (js.Value, error) {
			if h.conns != nil {
				delete(h.conns.all, h)
				delete(h.conns.active, h)
			}
			h.wrap.MakeWeak()
			return js.Value{}, nil
		})},
		{"free", method(func(h *httpParser, call js.FunctionCall) (js.Value, error) {
			return js.Value{}, h.loop.EmitDestroy(h.wrap.ID)
		})},
		{"remove", method(func(h *httpParser, call js.FunctionCall) (js.Value, error) {
			if h.conns != nil {
				delete(h.conns.all, h)
				delete(h.conns.active, h)
			}
			return js.Value{}, nil
		})},
		{"execute", method(func(h *httpParser, call js.FunctionCall) (js.Value, error) {
			data, ok := r.Bytes(call.Argument(0))
			if !ok {
				return js.Value{}, nerrors.Throw(r.NewError("TypeError", "execute: not a buffer"))
			}
			return h.execute(append([]byte(nil), data...))
		})},
		{"finish", method(func(h *httpParser, call js.FunctionCall) (js.Value, error) {
			return h.execute(nil)
		})},
		{"initialize", method(func(h *httpParser, call js.FunctionCall) (js.Value, error) {
			typ, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			maxSize := uint64(0)
			if len(call.Arguments) > 2 {
				n, err := call.Argument(2).ToNumber()
				if err != nil {
					return js.Value{}, err
				}
				maxSize = uint64(n)
			}
			if maxSize == 0 {
				maxSize = defaultMaxHeaderSize
			}
			var lenient int64
			if len(call.Arguments) > 3 {
				if lenient, err = call.Argument(3).ToInteger(); err != nil {
					return js.Value{}, err
				}
			}
			var conns *connectionsList
			if len(call.Arguments) > 4 && !call.Argument(4).IsNullish() {
				conns = listOf(call.Argument(4))
			}
			provider := providerIncomingMessage
			if typ == typeResponse {
				provider = providerClientRequest
			}
			h.wrap.Provider = eventloop.Provider(provider)
			if err := h.wrap.Reset(call.Argument(1), -1); err != nil {
				return js.Value{}, err
			}
			h.init(uint8(typ), maxSize, lenient)
			h.conns = conns
			if conns != nil {
				h.lastMessageStart = nodehost.Hrtime()
				conns.all[h] = true
				conns.active[h] = true
			}
			return js.Value{}, nil
		})},
		{"pause", method(func(h *httpParser, call js.FunctionCall) (js.Value, error) {
			h.p.pause()
			return js.Value{}, nil
		})},
		{"resume", method(func(h *httpParser, call js.FunctionCall) (js.Value, error) {
			h.p.resume()
			return js.Value{}, nil
		})},
		{"consume", method(func(h *httpParser, call js.FunctionCall) (js.Value, error) {
			st, ok := streambase.BaseOf(r, call.Argument(0))
			if !ok {
				return js.Value{}, nerrors.Throw(r.NewError("TypeError", "consume: not a stream"))
			}
			h.stream = st
			st.Core().Listener = h.onStreamRead
			return js.Value{}, nil
		})},
		{"unconsume", method(func(h *httpParser, call js.FunctionCall) (js.Value, error) {
			if h.stream != nil {
				h.stream.Core().Listener = nil
				h.stream = nil
			}
			return js.Value{}, nil
		})},
		{"getCurrentBuffer", method(func(h *httpParser, call js.FunctionCall) (js.Value, error) {
			return buffer.WrapBytes(r, append([]byte(nil), h.current...))
		})},
		{"duration", method(func(h *httpParser, call js.FunctionCall) (js.Value, error) {
			if h.lastMessageStart == 0 {
				return r.ToValue(0)
			}
			return r.ToValue(float64(nodehost.Hrtime()-h.lastMessageStart) / 1e6)
		})},
		{"headersCompleted", method(func(h *httpParser, call js.FunctionCall) (js.Value, error) {
			return r.ToValue(h.headersCompleted)
		})},
	}
	for _, f := range fns {
		if err := goutil.SetScopedFunc(r, proto, f.name, f.fn); err != nil {
			return js.Value{}, err
		}
	}
	if err := goutil.ConstructorLast(proto, ctor); err != nil {
		return js.Value{}, err
	}
	if err := o.Set("HTTPParser", ctor); err != nil {
		return js.Value{}, err
	}
	connCtor, err := r.NewScopedAPIConstructor("ConnectionsList", func(call js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.SetHostData(call.This, &connectionsList{all: map[*httpParser]bool{}, active: map[*httpParser]bool{}})
	})
	if err != nil {
		return js.Value{}, err
	}
	cproto, err := connCtor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := goutil.DropConstructor(cproto); err != nil {
		return js.Value{}, err
	}
	objects := func(list []*httpParser) (js.Value, error) {
		out := make([]any, len(list))
		for i, p := range list {
			out[i] = p.wrap.Object()
		}
		return r.ToValue(out)
	}
	cfns := []struct {
		name string
		fn   js.Func
	}{
		{"all", func(call js.FunctionCall) (js.Value, error) {
			c := listOf(call.This)
			if c == nil {
				return r.ToValue([]any{})
			}
			return objects(c.sorted(c.all))
		}},
		{"idle", func(call js.FunctionCall) (js.Value, error) {
			c := listOf(call.This)
			if c == nil {
				return r.ToValue([]any{})
			}
			var idle []*httpParser
			for _, p := range c.sorted(c.all) {
				if p.lastMessageStart == 0 {
					idle = append(idle, p)
				}
			}
			return objects(idle)
		}},
		{"active", func(call js.FunctionCall) (js.Value, error) {
			c := listOf(call.This)
			if c == nil {
				return r.ToValue([]any{})
			}
			return objects(c.sorted(c.active))
		}},
		// expired is ConnectionsList::Expired: the active connections past the headers timeout
		// (headers not complete) or the request timeout, removed from the active set.
		{"expired", func(call js.FunctionCall) (js.Value, error) {
			c := listOf(call.This)
			if c == nil {
				return r.ToValue([]any{})
			}
			ht, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			rt, err := call.Argument(1).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			headersTimeout, requestTimeout := uint64(uint32(ht))*1e6, uint64(uint32(rt))*1e6
			if headersTimeout == 0 && requestTimeout == 0 {
				return r.ToValue([]any{})
			}
			if requestTimeout > 0 && headersTimeout > requestTimeout {
				headersTimeout, requestTimeout = requestTimeout, headersTimeout
			}
			now := uint64(nodehost.Hrtime())
			var headersDeadline, requestDeadline uint64
			if headersTimeout > 0 && now > headersTimeout {
				headersDeadline = now - headersTimeout
			}
			if requestTimeout > 0 && now > requestTimeout {
				requestDeadline = now - requestTimeout
			}
			if headersDeadline == 0 && requestDeadline == 0 {
				return r.ToValue([]any{})
			}
			var out []*httpParser
			for _, p := range c.sorted(c.active) {
				start := uint64(p.lastMessageStart)
				if (!p.headersCompleted && headersDeadline > 0 && start < headersDeadline) ||
					(requestDeadline > 0 && start < requestDeadline) {
					out = append(out, p)
					delete(c.active, p)
				}
			}
			return objects(out)
		}},
	}
	for _, f := range cfns {
		if err := goutil.SetScopedFunc(r, cproto, f.name, f.fn); err != nil {
			return js.Value{}, err
		}
	}
	if err := goutil.ConstructorLast(cproto, connCtor); err != nil {
		return js.Value{}, err
	}
	if err := o.Set("ConnectionsList", connCtor); err != nil {
		return js.Value{}, err
	}
	names := func(nums []int) []any {
		out := make([]any, len(nums))
		for i, n := range nums {
			out[i] = methodNames[n]
		}
		return out
	}
	if err := o.Set("methods", names(httpMethods)); err != nil {
		return js.Value{}, err
	}
	return o, o.Set("allMethods", names(allMethods))
}
