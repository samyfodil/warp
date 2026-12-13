package http

import (
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// commonMod is node's "_http_common" (lib/_http_common.js, docs/85 step 1): the parser's callbacks,
// the parser pool, freeParser and the header checks, in Go. A parser holding the callbacks set here
// has them called directly by binding.go, with no JavaScript call in between.
type commonMod struct {
	r  *js.Runtime
	in *incomingMod

	parserCtor, methods, allMethods, parsers, kIncomingMessage, setImmediate, process js.Value
	fl                                                                                *freeListMod
	closeParserInstance, insecure, null, fls, empty, v10, v11, crlf                   js.Value
	onHeaders, onHeadersComplete, onBody, onMessageComplete                           goutil.HostFn
	methodNames                                                                       []js.Value
	tru, fal                                                                          js.Raw
	units                                                                             []uint16
	warnedLenient                                                                     bool
	k                                                                                 commonKeys
	sites                                                                             commonSites
}

// commonSites are the calls of _http_common's functions that may run JavaScript, at node's
// positions, so that stack traces under them show node's frames.
type commonSites struct {
	newMessage, addLines, onIncoming, push, trailers, end, readStart, free js.FrameSite
}

type commonKeys struct {
	headers, url, socket, incoming, outgoing, maxHeaderPairs, consumed, onIncoming, joinDuplicate js.PropKey
	server, length, push, unconsume, remove, free, close, rawPacket, getCurrentBuffer, reason     js.PropKey
	message, parser, emitWarning                                                                  js.PropKey
}

type commonKey struct{}

// maxHeaderPairs is MAX_HEADER_PAIRS, a parser's default limit.
const maxHeaderPairs = 2000

func init() {
	builtin.RegisterInternal("_http_common", loadCommon)
}

// commonOf is the runtime's _http_common when it is loaded, nil before.
func commonOf(r *js.Runtime) *commonMod {
	m, _ := r.Data(commonKey{}).(*commonMod)
	return m
}

func loadCommon(r *js.Runtime, module js.Value) error {
	in, err := incomingOf(r)
	if err != nil {
		return err
	}
	c := &commonMod{r: r, in: in}
	if err := c.lookups(); err != nil {
		return err
	}
	exports, err := c.exports()
	if err != nil {
		return err
	}
	r.SetData(commonKey{}, c)
	return module.Set("exports", exports)
}

func (c *commonMod) lookups() error {
	r := c.r
	for _, k := range []struct {
		dst  *js.PropKey
		name string
	}{
		{&c.k.headers, "_headers"}, {&c.k.url, "_url"}, {&c.k.socket, "socket"}, {&c.k.incoming, "incoming"},
		{&c.k.outgoing, "outgoing"}, {&c.k.maxHeaderPairs, "maxHeaderPairs"}, {&c.k.consumed, "_consumed"},
		{&c.k.onIncoming, "onIncoming"}, {&c.k.joinDuplicate, "joinDuplicateHeaders"}, {&c.k.server, "server"},
		{&c.k.length, "length"}, {&c.k.push, "push"}, {&c.k.unconsume, "unconsume"}, {&c.k.remove, "remove"},
		{&c.k.free, "free"}, {&c.k.close, "close"}, {&c.k.rawPacket, "rawPacket"},
		{&c.k.getCurrentBuffer, "getCurrentBuffer"}, {&c.k.reason, "reason"}, {&c.k.message, "message"},
		{&c.k.parser, "parser"}, {&c.k.emitWarning, "emitWarning"},
	} {
		var err error
		if *k.dst, err = r.PropKey(k.name); err != nil {
			return err
		}
	}
	binding, err := builtin.Binding(r, "http_parser")
	if err != nil {
		return err
	}
	for _, x := range []struct {
		dst  *js.Value
		name string
	}{{&c.methods, "methods"}, {&c.allMethods, "allMethods"}, {&c.parserCtor, "HTTPParser"}} {
		v, err := binding.Get(x.name)
		if err != nil {
			return err
		}
		*x.dst = v.Keep()
	}
	c.methodNames = make([]js.Value, len(allMethods))
	for i, n := range allMethods {
		v, err := r.Key(methodNames[n])
		if err != nil {
			return err
		}
		c.methodNames[i] = v.Keep()
	}
	timers, err := builtin.Require(r, "timers")
	if err != nil {
		return err
	}
	if c.setImmediate, err = timers.Get("setImmediate"); err != nil {
		return err
	}
	c.setImmediate = c.setImmediate.Keep()
	options, err := builtin.Require(r, "internal/options")
	if err != nil {
		return err
	}
	if c.insecure, err = invokeNamed(options, "getOptionValue", c.in.str("--insecure-http-parser")); err != nil {
		return err
	}
	c.insecure = c.insecure.Keep()
	if c.process, err = goutil.Global(r, "process"); err != nil {
		return err
	}
	c.process = c.process.Keep()
	if c.kIncomingMessage, err = r.NewSymbol("IncomingMessage"); err != nil {
		return err
	}
	c.kIncomingMessage = c.kIncomingMessage.Keep()
	for _, s := range []struct {
		dst *js.Value
		s   string
	}{{&c.v10, "1.0"}, {&c.v11, "1.1"}, {&c.crlf, "\r\n"}} {
		v, err := r.Key(s.s)
		if err != nil {
			return err
		}
		*s.dst = v.Keep()
	}
	c.null, c.fls, c.empty = c.in.null, c.in.fls, c.in.empty
	c.tru, c.fal = r.Bool(true).Raw(), r.Bool(false).Raw()
	site := func(fn string, line, column int) js.FrameSite {
		return r.FrameSite(fn, "node:_http_common", line, column)
	}
	c.sites = commonSites{
		newMessage: site("parserOnHeadersComplete", 91, 38), addLines: site("parserOnHeadersComplete", 106, 12),
		onIncoming: site("parserOnHeadersComplete", 117, 17), push: site("parserOnBody", 129, 24),
		trailers: site("parserOnMessageComplete", 144, 14), end: site("parserOnMessageComplete", 150, 12),
		readStart: site("parserOnMessageComplete", 154, 3), free: site("freeParser", 186, 17),
	}
	return c.functions()
}

// functions makes the parser's callbacks and the module's own functions.
func (c *commonMod) functions() error {
	r := c.r
	for _, f := range []struct {
		dst    *goutil.HostFn
		name   string
		length int
		fn     js.Func
	}{
		{&c.onHeaders, "parserOnHeaders", 2, c.onHeadersJS},
		{&c.onHeadersComplete, "parserOnHeadersComplete", 9, c.onHeadersCompleteJS},
		{&c.onBody, "parserOnBody", 1, c.onBodyJS},
		{&c.onMessageComplete, "parserOnMessageComplete", 0, c.onMessageCompleteJS},
	} {
		v, err := r.NewLentMethod(f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		*f.dst = goutil.HostFn{V: v.Keep(), Fn: f.fn}
	}
	v, err := r.NewLentMethod("closeParserInstance", 1, func(call js.FunctionCall) (js.Value, error) {
		return invoke(c.r, call.Argument(0), c.k.close)
	})
	if err != nil {
		return err
	}
	c.closeParserInstance = v.Keep()
	freeList, err := builtin.Require(r, "internal/freelist")
	if err == nil {
		c.fl, err = freeListOf(r)
	}
	if err != nil {
		return err
	}
	cb, err := r.NewLentMethod("parsersCb", 0, c.parsersCbJS)
	if err != nil {
		return err
	}
	name, err := r.Key("parsers")
	if err != nil {
		return err
	}
	if c.parsers, err = r.New(freeList, name, r.Number(1000), cb); err != nil {
		return err
	}
	c.parsers = c.parsers.Keep()
	return nil
}

// exports is module.exports, in node's order.
func (c *commonMod) exports() (js.Value, error) {
	r := c.r
	exports, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return js.Value{}, err
	}
	regexp, err := prim.Get("RegExp")
	if err != nil {
		return js.Value{}, err
	}
	re := func(src string) (js.Value, error) { return r.New(regexp, c.in.str(src), c.in.str("i")) }
	fn := func(name string, length int, f js.Func) (js.Value, error) { return r.NewLentMethod(name, length, f) }
	raw := func(name string, length int, f js.RawFunc) (js.Value, error) { return r.NewRawMethod(name, length, f) }
	for _, e := range []struct {
		name string
		make func() (js.Value, error)
	}{
		{"_checkInvalidHeaderChar", func() (js.Value, error) { return raw("checkInvalidHeaderChar", 1, c.invalidHeaderCharJS) }},
		{"_checkIsHttpToken", func() (js.Value, error) { return raw("checkIsHttpToken", 1, c.isHTTPTokenJS) }},
		{"chunkExpression", func() (js.Value, error) { return re(`(?:^|\W)chunked(?:$|\W)`) }},
		{"continueExpression", func() (js.Value, error) { return re(`(?:^|\W)100-continue(?:$|\W)`) }},
		{"CRLF", func() (js.Value, error) { return c.crlf, nil }},
		{"freeParser", func() (js.Value, error) { return fn("freeParser", 3, c.freeParserJS) }},
		{"methods", func() (js.Value, error) { return c.methods, nil }},
		{"parsers", func() (js.Value, error) { return c.parsers, nil }},
		{"kIncomingMessage", func() (js.Value, error) { return c.kIncomingMessage, nil }},
		{"HTTPParser", func() (js.Value, error) { return c.parserCtor, nil }},
		{"isLenient", func() (js.Value, error) { return fn("isLenient", 0, c.isLenientJS) }},
		{"prepareError", func() (js.Value, error) { return fn("prepareError", 3, c.prepareErrorJS) }},
	} {
		v, err := e.make()
		if err != nil {
			return js.Value{}, err
		}
		if err := exports.Set(e.name, v); err != nil {
			return js.Value{}, err
		}
	}
	return exports, nil
}

// invokeNamed is o[name](...args).
func invokeNamed(o js.Value, name string, args ...js.Value) (js.Value, error) {
	f, err := o.Get(name)
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(o, args...)
}

// parsersCbJS is parsersCb, the pool's constructor: a new parser, clean, with the callbacks set.
func (c *commonMod) parsersCbJS(js.FunctionCall) (js.Value, error) {
	parser, err := c.r.New(c.parserCtor)
	if err != nil {
		return js.Value{}, err
	}
	if err := c.clean(parser); err != nil {
		return js.Value{}, err
	}
	for _, f := range []struct {
		i  int64
		fn js.Value
	}{
		{kOnHeaders, c.onHeaders.V}, {kOnHeadersComplete, c.onHeadersComplete.V},
		{kOnBody, c.onBody.V}, {kOnMessageComplete, c.onMessageComplete.V},
	} {
		if err := parser.SetIndex(f.i, f.fn); err != nil {
			return js.Value{}, err
		}
	}
	return parser, nil
}

// clean is cleanParser(parser).
func (c *commonMod) clean(parser js.Value) error {
	headers, err := c.r.NewArray()
	if err != nil {
		return err
	}
	for _, p := range []struct {
		k js.PropKey
		v js.Value
	}{
		{c.k.headers, headers}, {c.k.url, c.empty}, {c.k.socket, c.null}, {c.k.incoming, c.null},
		{c.k.outgoing, c.null}, {c.k.maxHeaderPairs, c.r.Number(maxHeaderPairs)},
	} {
		if err := setProp(c.r, parser, p.k, p.v); err != nil {
			return err
		}
	}
	for _, i := range []int64{kOnMessageBegin, kOnExecute, kOnTimeout} {
		if err := parser.SetIndex(i, c.null); err != nil {
			return err
		}
	}
	for _, p := range []struct {
		k js.PropKey
		v js.Value
	}{{c.k.consumed, c.fls}, {c.k.onIncoming, c.null}, {c.k.joinDuplicate, c.null}} {
		if err := parser.SetProp(p.k, p.v); err != nil {
			return err
		}
	}
	return nil
}

// freeParserJS is freeParser(parser, req, socket): the parser cleaned and back in the pool, or
// closed once the stack has unwound when the pool is full; req's and socket's links to it cut.
func (c *commonMod) freeParserJS(call js.FunctionCall) (js.Value, error) {
	parser, req, socket := call.Argument(0), call.Argument(1), call.Argument(2)
	if parser.ToBoolean() {
		consumed, err := parser.GetProp(c.k.consumed)
		if err != nil {
			return js.Value{}, err
		}
		if consumed.ToBoolean() {
			if _, err := invoke(c.r, parser, c.k.unconsume); err != nil {
				return js.Value{}, err
			}
		}
		if err := c.clean(parser); err != nil {
			return js.Value{}, err
		}
		if _, err := invoke(c.r, parser, c.k.remove); err != nil {
			return js.Value{}, err
		}
		var freed js.Value
		err = c.r.InFrame(c.sites.free, js.Value{}, func() (err error) {
			freed, err = c.fl.free.Invoke(c.parsers, parser)
			return err
		})
		if err != nil {
			return js.Value{}, err
		}
		if freed.IsBool() && !freed.ToBoolean() {
			_, err = c.setImmediate.Call(js.Value{}, c.closeParserInstance, parser)
		} else {
			_, err = invoke(c.r, parser, c.k.free)
		}
		if err != nil {
			return js.Value{}, err
		}
	}
	if req.ToBoolean() {
		if err := req.SetProp(c.k.parser, c.null); err != nil {
			return js.Value{}, err
		}
	}
	if socket.ToBoolean() {
		if err := socket.SetProp(c.k.parser, c.null); err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, nil
}

// onHeadersJS is parserOnHeaders(headers, url): headers that came before the end of the block, or
// trailers, kept on the parser until the message has them; past maxHeaderPairs they are dropped.
func (c *commonMod) onHeadersJS(call js.FunctionCall) (js.Value, error) {
	this, headers, url := call.This, call.Argument(0), call.Argument(1)
	keep := true
	limit, err := getStrict(c.r, this, c.k.maxHeaderPairs)
	if err != nil {
		return js.Value{}, err
	}
	lim, err := limit.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	if !(lim <= 0) {
		list, err := this.GetProp(c.k.headers)
		if err != nil {
			return js.Value{}, err
		}
		n, err := getStrict(c.r, list, c.k.length)
		if err != nil {
			return js.Value{}, err
		}
		have, err := n.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		keep = have < lim
	}
	if keep {
		list, err := this.GetProp(c.k.headers)
		if err != nil {
			return js.Value{}, err
		}
		items, err := c.r.Iterate(headers)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := invoke(c.r, list, c.k.push, items...); err != nil {
			return js.Value{}, err
		}
	}
	cur, err := this.GetProp(c.k.url)
	if err != nil {
		return js.Value{}, err
	}
	joined, err := goutil.Add(c.r, cur, url)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, this.SetProp(c.k.url, joined)
}

// onHeadersCompleteJS is parserOnHeadersComplete(versionMajor, versionMinor, headers, method, url,
// statusCode, statusMessage, upgrade, shouldKeepAlive): the message made and handed to the parser's
// onIncoming, whose answer tells the parser whether to skip the body.
func (c *commonMod) onHeadersCompleteJS(call js.FunctionCall) (ret js.Value, err error) {
	err = c.r.InFrame(c.sites.newMessage, call.This, func() error {
		ret, err = c.headersComplete(call)
		return err
	})
	return ret, err
}

func (c *commonMod) headersComplete(call js.FunctionCall) (js.Value, error) {
	r := c.r
	parser := call.This
	headers, method, url := call.Argument(2), call.Argument(3), call.Argument(4)
	socket, err := getStrict(c.r, parser, c.k.socket)
	if err != nil {
		return js.Value{}, err
	}
	if headers.IsUndefined() {
		if headers, err = parser.GetProp(c.k.headers); err != nil {
			return js.Value{}, err
		}
		list, err := r.NewArray()
		if err != nil {
			return js.Value{}, err
		}
		if err := parser.SetProp(c.k.headers, list); err != nil {
			return js.Value{}, err
		}
	}
	if url.IsUndefined() {
		if url, err = parser.GetProp(c.k.url); err != nil {
			return js.Value{}, err
		}
		if err := parser.SetProp(c.k.url, c.empty); err != nil {
			return js.Value{}, err
		}
	}
	var server js.Value
	if !socket.IsNullish() {
		if server, err = socket.GetProp(c.k.server); err != nil {
			return js.Value{}, err
		}
	}
	ctor := c.in.ctor
	if !server.IsNullish() {
		v, err := server.GetKey(c.kIncomingMessage)
		if err != nil {
			return js.Value{}, err
		}
		if v.ToBoolean() {
			ctor = v
		}
	}
	incoming, err := c.in.newMessage(ctor, socket)
	if err != nil {
		return js.Value{}, err
	}
	if err := setProp(c.r, parser, c.k.incoming, incoming); err != nil {
		return js.Value{}, err
	}
	major, minor := call.Argument(0), call.Argument(1)
	version, err := c.version(major, minor)
	if err != nil {
		return js.Value{}, err
	}
	var join js.Value
	if !server.IsNullish() {
		if join, err = server.GetProp(c.k.joinDuplicate); err != nil {
			return js.Value{}, err
		}
	}
	if !join.ToBoolean() {
		if join, err = parser.GetProp(c.k.joinDuplicate); err != nil {
			return js.Value{}, err
		}
	}
	in := &c.in.k
	for _, p := range []struct {
		k js.PropKey
		v js.Value
	}{
		{in.httpVersionMajor, major}, {in.httpVersionMinor, minor}, {in.httpVersion, version},
		{in.joinDuplicateHeaders, join}, {in.url, url}, {in.upgrade, call.Argument(7)},
	} {
		if err := setProp(c.r, incoming, p.k, p.v); err != nil {
			return js.Value{}, err
		}
	}
	n, err := getStrict(c.r, headers, c.k.length)
	if err != nil {
		return js.Value{}, err
	}
	limit, err := parser.GetProp(c.k.maxHeaderPairs)
	if err != nil {
		return js.Value{}, err
	}
	if lim, err := limit.ToNumber(); err != nil {
		return js.Value{}, err
	} else if lim > 0 {
		have, err := n.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		n = r.Number(math.Min(have, lim))
	}
	r.MoveFrame(c.sites.addLines)
	if err := c.in.callAddHeaderLines(incoming, headers, n); err != nil {
		return js.Value{}, err
	}
	if method.IsNumber() {
		name, err := c.method(method)
		if err != nil {
			return js.Value{}, err
		}
		if err := incoming.SetProp(in.method, name); err != nil {
			return js.Value{}, err
		}
	} else {
		if err := incoming.SetProp(in.statusCode, call.Argument(5)); err != nil {
			return js.Value{}, err
		}
		if err := incoming.SetProp(in.statusMessage, call.Argument(6)); err != nil {
			return js.Value{}, err
		}
	}
	r.MoveFrame(c.sites.onIncoming)
	return invoke(c.r, parser, c.k.onIncoming, incoming, call.Argument(8))
}

// version is `${major}.${minor}`.
func (c *commonMod) version(major, minor js.Value) (js.Value, error) {
	if major.IsNumber() && minor.IsNumber() {
		a, _ := major.ToNumber()
		b, _ := minor.ToNumber()
		if a == 1 && b == 1 {
			return c.v11, nil
		}
		if a == 1 && b == 0 && !math.Signbit(b) {
			return c.v10, nil
		}
	}
	a, err := major.ToString()
	if err != nil {
		return js.Value{}, err
	}
	b, err := minor.ToString()
	if err != nil {
		return js.Value{}, err
	}
	return c.r.ToValue(a + "." + b)
}

// method is allMethods[method].
func (c *commonMod) method(method js.Value) (js.Value, error) {
	f, _ := method.ToNumber()
	if i := int(f); float64(i) == f && i >= 0 && i < len(c.methodNames) {
		return c.methodNames[i], nil
	}
	return c.allMethods.GetKey(method)
}

// onBodyJS is parserOnBody(b): the chunk pushed to the message as a _read would, and the socket
// paused when the message's buffer is full.
func (c *commonMod) onBodyJS(call js.FunctionCall) (js.Value, error) {
	this := call.This
	stream, err := getStrict(c.r, this, c.k.incoming)
	if err != nil || stream.IsNull() {
		return js.Value{}, err
	}
	dumped, err := getStrict(c.r, stream, c.in.k.dumped)
	if err != nil || dumped.ToBoolean() {
		return js.Value{}, err
	}
	var ret js.Value
	err = c.r.InFrame(c.sites.push, this, func() error {
		ret, err = invoke(c.r, stream, c.k.push, call.Argument(0))
		return err
	})
	if err != nil || ret.ToBoolean() {
		return js.Value{}, err
	}
	socket, err := this.GetProp(c.k.socket)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, c.in.stopReading(socket)
}

// onMessageCompleteJS is parserOnMessageComplete(): the message complete, with its trailers, and
// ended; the socket read for the next one.
func (c *commonMod) onMessageCompleteJS(call js.FunctionCall) (js.Value, error) {
	return js.Value{}, c.r.InFrame(c.sites.trailers, call.This, func() error { return c.messageComplete(call.This) })
}

func (c *commonMod) messageComplete(parser js.Value) error {
	r := c.r
	stream, err := getStrict(r, parser, c.k.incoming)
	if err != nil {
		return err
	}
	if !stream.IsNull() {
		if err := setProp(r, stream, c.in.k.complete, r.Bool(true)); err != nil {
			return err
		}
		headers, err := parser.GetProp(c.k.headers)
		if err != nil {
			return err
		}
		n, err := getStrict(r, headers, c.k.length)
		if err != nil {
			return err
		}
		if n.ToBoolean() {
			if err := c.in.callAddHeaderLines(stream, headers, n); err != nil {
				return err
			}
			list, err := r.NewArray()
			if err != nil {
				return err
			}
			if err := parser.SetProp(c.k.headers, list); err != nil {
				return err
			}
			if err := parser.SetProp(c.k.url, c.empty); err != nil {
				return err
			}
		}
		r.MoveFrame(c.sites.end)
		if _, err := invoke(r, stream, c.k.push, c.null); err != nil {
			return err
		}
	}
	socket, err := parser.GetProp(c.k.socket)
	if err != nil {
		return err
	}
	r.MoveFrame(c.sites.readStart)
	return c.in.startReading(socket)
}

// prepareErrorJS is prepareError(err, parser, rawPacket): the packet that failed to parse, and the
// message with llhttp's reason.
func (c *commonMod) prepareErrorJS(call js.FunctionCall) (js.Value, error) {
	e, parser, packet := call.Argument(0), call.Argument(1), call.Argument(2)
	if !packet.ToBoolean() {
		var err error
		if packet, err = invoke(c.r, parser, c.k.getCurrentBuffer); err != nil {
			return js.Value{}, err
		}
	}
	if err := setProp(c.r, e, c.k.rawPacket, packet); err != nil {
		return js.Value{}, err
	}
	reason, err := e.GetProp(c.k.reason)
	if err != nil || !reason.IsString() {
		return js.Value{}, err
	}
	msg, err := c.r.ToValue("Parse Error: " + reason.String())
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, e.SetProp(c.k.message, msg)
}

// isLenientJS is isLenient(): --insecure-http-parser, with its warning the first time it is set.
func (c *commonMod) isLenientJS(js.FunctionCall) (js.Value, error) {
	if c.insecure.ToBoolean() && !c.warnedLenient {
		c.warnedLenient = true
		if _, err := invoke(c.r, c.process, c.k.emitWarning, c.in.str("Using insecure HTTP parsing")); err != nil {
			return js.Value{}, err
		}
	}
	return c.insecure, nil
}

// isHTTPTokenJS is checkIsHttpToken(val): val, made a string, is an RFC 7230 token
// (/^[\^_`a-zA-Z\-0-9!#$%&'*+.|~]+$/).
func (c *commonMod) isHTTPTokenJS(call js.RawCall) (js.Raw, error) {
	x := call.Arg(0)
	if x.IsString() {
		var err error
		if c.units, err = call.AppendUnits(c.units[:0], x); err != nil {
			return js.Raw{}, err
		}
		ok := len(c.units) > 0
		for _, u := range c.units {
			if u >= 0x80 || !isToken[u] {
				ok = false
				break
			}
		}
		return c.bool(ok), nil
	}
	s, err := call.ToString(x)
	if err != nil {
		return js.Raw{}, err
	}
	ok := len(s) > 0
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 || !isToken[s[i]] {
			ok = false
			break
		}
	}
	return c.bool(ok), nil
}

// invalidHeaderCharJS is checkInvalidHeaderChar(val): val, made a string, has a code unit no field
// value may hold (/[^\t\x20-\x7e\x80-\xff]/).
func (c *commonMod) invalidHeaderCharJS(call js.RawCall) (js.Raw, error) {
	x := call.Arg(0)
	if x.IsString() {
		var err error
		if c.units, err = call.AppendUnits(c.units[:0], x); err != nil {
			return js.Raw{}, err
		}
		for _, u := range c.units {
			if !fieldUnit(rune(u)) {
				return c.tru, nil
			}
		}
		return c.fal, nil
	}
	s, err := call.ToString(x)
	if err != nil {
		return js.Raw{}, err
	}
	for _, u := range s {
		if !fieldUnit(u) {
			return c.tru, nil
		}
	}
	return c.fal, nil
}

func (c *commonMod) bool(b bool) js.Raw {
	if b {
		return c.tru
	}
	return c.fal
}

// fieldUnit is whether a field value may hold u: a tab, visible ASCII or a Latin-1 byte.
func fieldUnit(u rune) bool {
	return u == '\t' || (u >= 0x20 && u <= 0x7e) || (u >= 0x80 && u <= 0xff)
}

// isToken is the tchar set of RFC 7230.
var isToken = func() (t [0x80]bool) {
	for _, c := range "!#$%&'*+-.^_`|~" {
		t[c] = true
	}
	for c := '0'; c <= '9'; c++ {
		t[c] = true
	}
	for c := 'a'; c <= 'z'; c++ {
		t[c] = true
		t[c-'a'+'A'] = true
	}
	return t
}()
