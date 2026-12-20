package http

import (
	"errors"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/events"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodeutil"
)

// incomingMod is node's "_http_incoming" (lib/_http_incoming.js, docs/85 step 1): IncomingMessage,
// readStart and readStop, in Go. A message's state stays in its own properties, as node keeps it.
type incomingMod struct {
	r *js.Runtime

	ctor, proto, readable, finished, process, null, fls, empty js.Value
	readStart, readStop, onError                               js.Value
	kHeaders, kHeadersDistinct, kHeadersCount                  js.Value
	kTrailers, kTrailersDistinct, kTrailersCount               js.Value
	addHeaderLines, addHeaderLine, addHeaderLineDistinct       goutil.HostFn
	known, cased                                               [knownFields]js.Value
	knownIdx                                                   map[js.Raw]int // known and cased by identity
	comma, semi                                                js.Value
	abortSite, destroySite                                     js.FrameSite       // _destroy's emit('aborted') and socket.destroy(err)
	message, options                                           *js.ObjectTemplate // a message as node's constructor leaves it; its stream options
	objectProto                                                js.Value
	k                                                          incomingKeys
}

type incomingKeys struct {
	readableHighWaterMark, highWaterMark, readableState, readingMore, socket, httpVersionMajor js.PropKey
	httpVersionMinor, httpVersion, complete, rawHeaders, rawTrailers, joinDuplicateHeaders     js.PropKey
	aborted, upgrade, url, method, statusCode, statusMessage, client, consuming, dumped        js.PropKey
	length, push, on, setTimeout, readable, resume, paused, pause, readableEnded, destroyed    js.PropKey
	destroy, emit, code, nextTick, listenerCount, removeAllListeners, toLowerCase              js.PropKey
	events, maxListeners, data, error, timeout                                                 js.PropKey
}

type incomingKey struct{}

func init() {
	builtin.RegisterInternal("_http_incoming", loadIncoming)
}

// incomingOf is the runtime's _http_incoming, loaded.
func incomingOf(r *js.Runtime) (*incomingMod, error) {
	if m, ok := r.Data(incomingKey{}).(*incomingMod); ok {
		return m, nil
	}
	if _, err := builtin.Require(r, "_http_incoming"); err != nil {
		return nil, err
	}
	m, _ := r.Data(incomingKey{}).(*incomingMod)
	return m, nil
}

func loadIncoming(r *js.Runtime, module js.Value) error {
	m := &incomingMod{r: r}
	if err := m.lookups(); err != nil {
		return err
	}
	if err := m.class(); err != nil {
		return err
	}
	r.SetData(incomingKey{}, m)
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, e := range []struct {
		name string
		v    js.Value
	}{{"IncomingMessage", m.ctor}, {"readStart", m.readStart}, {"readStop", m.readStop}} {
		if err := exports.Set(e.name, e.v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

func (m *incomingMod) lookups() error {
	r := m.r
	stream, err := builtin.Require(r, "stream")
	if err != nil {
		return err
	}
	if m.readable, err = stream.Get("Readable"); err != nil {
		return err
	}
	if m.finished, err = stream.Get("finished"); err != nil {
		return err
	}
	m.readable, m.finished = m.readable.Keep(), m.finished.Keep()
	if m.process, err = goutil.Global(r, "process"); err != nil {
		return err
	}
	m.process = m.process.Keep()
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{
		{&m.kHeaders, "kHeaders"}, {&m.kHeadersDistinct, "kHeadersDistinct"}, {&m.kHeadersCount, "kHeadersCount"},
		{&m.kTrailers, "kTrailers"}, {&m.kTrailersDistinct, "kTrailersDistinct"}, {&m.kTrailersCount, "kTrailersCount"},
	} {
		sym, err := r.NewSymbol(s.desc)
		if err != nil {
			return err
		}
		*s.dst = sym.Keep()
	}
	m.knownIdx = make(map[js.Raw]int, 2*knownFields)
	for i := range knownNames {
		v, err := r.Key(knownNames[i])
		if err != nil {
			return err
		}
		m.known[i] = v.Keep()
		if v, err = r.Key(knownCasing[i]); err != nil {
			return err
		}
		m.cased[i] = v.Keep()
		m.knownIdx[m.known[i].Raw()], m.knownIdx[m.cased[i].Raw()] = i, i
	}
	if m.null, err = r.ToValue(nil); err != nil {
		return err
	}
	for _, s := range []struct {
		dst *js.Value
		s   string
	}{{&m.empty, ""}, {&m.comma, ", "}, {&m.semi, "; "}} {
		v, err := r.Key(s.s)
		if err != nil {
			return err
		}
		*s.dst = v.Keep()
	}
	m.fls = r.Bool(false)
	m.abortSite = r.FrameSite("_destroy", "node:_http_incoming", 221, 10)
	m.destroySite = r.FrameSite("_destroy", "node:_http_incoming", 230, 17)
	for _, k := range []struct {
		dst  *js.PropKey
		name string
	}{
		{&m.k.readableHighWaterMark, "readableHighWaterMark"}, {&m.k.highWaterMark, "highWaterMark"},
		{&m.k.readableState, "_readableState"}, {&m.k.readingMore, "readingMore"}, {&m.k.socket, "socket"},
		{&m.k.httpVersionMajor, "httpVersionMajor"}, {&m.k.httpVersionMinor, "httpVersionMinor"},
		{&m.k.httpVersion, "httpVersion"}, {&m.k.complete, "complete"}, {&m.k.rawHeaders, "rawHeaders"},
		{&m.k.rawTrailers, "rawTrailers"}, {&m.k.joinDuplicateHeaders, "joinDuplicateHeaders"},
		{&m.k.aborted, "aborted"}, {&m.k.upgrade, "upgrade"}, {&m.k.url, "url"}, {&m.k.method, "method"},
		{&m.k.statusCode, "statusCode"}, {&m.k.statusMessage, "statusMessage"}, {&m.k.client, "client"},
		{&m.k.consuming, "_consuming"}, {&m.k.dumped, "_dumped"}, {&m.k.length, "length"}, {&m.k.push, "push"},
		{&m.k.on, "on"}, {&m.k.setTimeout, "setTimeout"}, {&m.k.readable, "readable"}, {&m.k.resume, "resume"},
		{&m.k.paused, "_paused"}, {&m.k.pause, "pause"}, {&m.k.readableEnded, "readableEnded"},
		{&m.k.destroyed, "destroyed"}, {&m.k.destroy, "destroy"}, {&m.k.emit, "emit"}, {&m.k.code, "code"},
		{&m.k.nextTick, "nextTick"}, {&m.k.listenerCount, "listenerCount"},
		{&m.k.removeAllListeners, "removeAllListeners"}, {&m.k.toLowerCase, "toLowerCase"},
		{&m.k.events, "_events"}, {&m.k.maxListeners, "_maxListeners"}, {&m.k.data, "data"},
		{&m.k.error, "error"}, {&m.k.timeout, "timeout"},
	} {
		if *k.dst, err = r.PropKey(k.name); err != nil {
			return err
		}
	}
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&m.readStart, "readStart", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.startReading(c.Argument(0))
		}},
		{&m.readStop, "readStop", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.stopReading(c.Argument(0))
		}},
		{&m.onError, "onError", 3, m.onErrorJS},
	} {
		v, err := r.NewLentMethod(f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		*f.dst = v.Keep()
	}
	return nil
}

// class makes IncomingMessage and its prototype, whose properties come in node's order.
func (m *incomingMod) class() error {
	r := m.r
	ctor, err := r.NewLentConstructor("IncomingMessage", m.construct)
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
	readableProto, err := m.readable.Get("prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(readableProto); err != nil {
		return err
	}
	if err := ctor.SetPrototype(m.readable); err != nil {
		return err
	}
	if err := m.messageTemplate(); err != nil {
		return err
	}
	type view struct {
		sym, count js.Value
		raw        js.PropKey
		distinct   bool
	}
	for _, a := range []struct {
		name string
		v    *view
	}{
		{"connection", nil},
		{"headers", &view{m.kHeaders, m.kHeadersCount, m.k.rawHeaders, false}},
		{"headersDistinct", &view{m.kHeadersDistinct, m.kHeadersCount, m.k.rawHeaders, true}},
		{"trailers", &view{m.kTrailers, m.kTrailersCount, m.k.rawTrailers, false}},
		{"trailersDistinct", &view{m.kTrailersDistinct, m.kTrailersCount, m.k.rawTrailers, true}},
	} {
		var get, set js.Func
		if v := a.v; v == nil {
			get = func(c js.FunctionCall) (js.Value, error) { return getStrict(r, c.This, m.k.socket) }
			set = func(c js.FunctionCall) (js.Value, error) {
				return js.Value{}, setProp(r, c.This, m.k.socket, c.Argument(0))
			}
		} else {
			get = func(c js.FunctionCall) (js.Value, error) { return m.view(c.This, v.sym, v.count, v.raw, v.distinct) }
			set = func(c js.FunctionCall) (js.Value, error) {
				return js.Value{}, setKey(r, c.This, v.sym, c.Argument(0))
			}
		}
		g, err := r.NewLentMethod("get", 0, get)
		if err != nil {
			return err
		}
		s, err := r.NewLentMethod("set", 1, set)
		if err != nil {
			return err
		}
		if err := proto.DefineAccessorProperty(a.name, g, s, false, false); err != nil {
			return err
		}
	}
	for _, mt := range []struct {
		name   string
		length int
		fn     js.Func
		dst    *goutil.HostFn
	}{
		{"setTimeout", 2, m.setTimeoutJS, nil},
		{"_read", 1, m.readJS, nil},
		{"_destroy", 2, m.destroyJS, nil},
		{"_addHeaderLines", 2, m.addHeaderLinesJS, &m.addHeaderLines},
		{"_addHeaderLine", 3, m.addHeaderLineJS, &m.addHeaderLine},
		{"_addHeaderLineDistinct", 3, m.addHeaderLineDistinctJS, &m.addHeaderLineDistinct},
		{"_dump", 0, m.dumpJS, nil},
	} {
		f, err := r.NewLentMethod(mt.name, mt.length, mt.fn)
		if err != nil {
			return err
		}
		if mt.dst != nil {
			*mt.dst = goutil.HostFn{V: f.Keep(), Fn: mt.fn}
			if mt.dst.K, err = r.PropKey(mt.name); err != nil {
				return err
			}
		}
		if err := proto.DefineDataProperty(mt.name, f, true, true, true); err != nil {
			return err
		}
	}
	return nil
}

// construct is IncomingMessage(socket).
func (m *incomingMod) construct(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.init(c.This, c.Argument(0))
}

// newMessage is new ctor(socket), made here when ctor is IncomingMessage as it was made and
// EventEmitter.init is events' own.
func (m *incomingMod) newMessage(ctor, socket js.Value) (js.Value, error) {
	if ctor.StrictEquals(m.ctor) && events.OwnInit(m.r) {
		p, err := ctor.Get("prototype")
		if err != nil {
			return js.Value{}, err
		}
		if p.StrictEquals(m.proto) {
			return m.build(socket)
		}
	}
	return m.r.New(ctor, socket)
}

// messageTemplate makes the templates of a message and of its stream options. A message's own keys
// come in the order node's constructor and the Readable and EventEmitter constructors it calls add
// them, Readable's and EventEmitter's own (_events, _readableState, _maxListeners, kShapeMode,
// kCapture) placed before they set them.
func (m *incomingMod) messageTemplate() error {
	r := m.r
	shapeMode, capture, ok := events.InstanceSymbols(r)
	if !ok {
		return errors.New("http: _http_incoming loaded before events")
	}
	k := &m.k
	var u js.Value
	zero := r.Number(0)
	m.message = r.NewObjectTemplate()
	for _, p := range []struct{ name, v js.Value }{
		{k.events.Value(), u}, {k.readableState.Value(), u}, {k.maxListeners.Value(), u},
		{k.socket.Value(), m.null}, {k.httpVersionMajor.Value(), m.null}, {k.httpVersionMinor.Value(), m.null},
		{k.httpVersion.Value(), m.null}, {k.complete.Value(), m.fls}, {k.rawHeaders.Value(), m.null},
		{k.rawTrailers.Value(), m.null}, {k.joinDuplicateHeaders.Value(), m.fls}, {k.aborted.Value(), m.fls},
		{k.upgrade.Value(), m.null}, {k.url.Value(), m.empty}, {k.method.Value(), m.null},
		{k.statusCode.Value(), m.null}, {k.statusMessage.Value(), m.null}, {k.client.Value(), m.null},
		{k.consuming.Value(), m.fls}, {k.dumped.Value(), m.fls}, {shapeMode, u}, {capture, u},
		{m.kHeaders, m.null}, {m.kHeadersCount, zero}, {m.kTrailers, m.null}, {m.kTrailersCount, zero},
	} {
		if err := m.message.Set(p.name, p.v); err != nil {
			return err
		}
	}
	m.options = r.NewObjectTemplate()
	if err := m.options.Set(k.highWaterMark.Value(), u); err != nil {
		return err
	}
	o, err := r.NewObject()
	if err != nil {
		return err
	}
	objectProto, err := o.Prototype()
	if err != nil {
		return err
	}
	m.objectProto = objectProto.Keep()
	return nil
}

// build is new IncomingMessage(socket) born from the message's template, every key in place from
// the start in node's order, so that Readable's and the constructor's own writes find them: the
// object node makes, with no property added one at a time.
func (m *incomingMod) build(socket js.Value) (js.Value, error) {
	r := m.r
	options, err := m.streamOptions(socket)
	if err != nil {
		return js.Value{}, err
	}
	rawHeaders, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	rawTrailers, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	var u js.Value
	zero := r.Number(0)
	this, err := m.message.NewInstanceWith(m.proto, u, u, u, socket, m.null, m.null, m.null, m.fls, rawHeaders,
		rawTrailers, m.fls, m.fls, m.null, m.empty, m.null, m.null, m.null, socket, m.fls, m.fls, u, u, m.null, zero,
		m.null, zero)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.readable.Call(this, options); err != nil {
		return js.Value{}, err
	}
	state, err := getStrict(r, this, m.k.readableState)
	if err != nil {
		return js.Value{}, err
	}
	return this, setProp(r, state, m.k.readingMore, r.Bool(true))
}

// streamOptions is { highWaterMark: socket.readableHighWaterMark } for a socket, undefined for none.
func (m *incomingMod) streamOptions(socket js.Value) (js.Value, error) {
	if !socket.ToBoolean() {
		return js.Value{}, nil
	}
	hwm, err := socket.GetProp(m.k.readableHighWaterMark)
	if err != nil {
		return js.Value{}, err
	}
	return m.options.NewInstanceWith(m.objectProto, hwm)
}

func (m *incomingMod) init(this, socket js.Value) error {
	r := m.r
	streamOptions, err := m.streamOptions(socket)
	if err != nil {
		return err
	}
	if _, err := m.readable.Call(this, streamOptions); err != nil {
		return err
	}
	state, err := getStrict(r, this, m.k.readableState)
	if err != nil {
		return err
	}
	if err := setProp(r, state, m.k.readingMore, r.Bool(true)); err != nil {
		return err
	}
	rawHeaders, err := r.NewArray()
	if err != nil {
		return err
	}
	rawTrailers, err := r.NewArray()
	if err != nil {
		return err
	}
	zero := r.Number(0)
	for _, p := range []struct {
		k   js.PropKey
		sym js.Value
		v   js.Value
	}{
		{k: m.k.socket, v: socket},
		{k: m.k.httpVersionMajor, v: m.null}, {k: m.k.httpVersionMinor, v: m.null}, {k: m.k.httpVersion, v: m.null},
		{k: m.k.complete, v: m.fls},
		{sym: m.kHeaders, v: m.null}, {sym: m.kHeadersCount, v: zero}, {k: m.k.rawHeaders, v: rawHeaders},
		{sym: m.kTrailers, v: m.null}, {sym: m.kTrailersCount, v: zero}, {k: m.k.rawTrailers, v: rawTrailers},
		{k: m.k.joinDuplicateHeaders, v: m.fls}, {k: m.k.aborted, v: m.fls},
		{k: m.k.upgrade, v: m.null},
		{k: m.k.url, v: m.empty}, {k: m.k.method, v: m.null},
		{k: m.k.statusCode, v: m.null}, {k: m.k.statusMessage, v: m.null}, {k: m.k.client, v: socket},
		{k: m.k.consuming, v: m.fls}, {k: m.k.dumped, v: m.fls},
	} {
		var err error
		if p.sym.Runtime() != nil {
			err = this.SetKeyValue(p.sym, p.v)
		} else {
			err = this.SetProp(p.k, p.v)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// view is the getter of headers, headersDistinct, trailers or trailersDistinct: the object at sym,
// made from the raw list's first count entries the first time it is read.
func (m *incomingMod) view(this, sym, count js.Value, raw js.PropKey, distinct bool) (js.Value, error) {
	if this.IsNullish() {
		return js.Value{}, throwRead(m.r, this, sym.String())
	}
	v, err := this.GetKey(sym)
	if err != nil || v.ToBoolean() {
		return v, err
	}
	dst, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := this.SetKeyValue(sym, dst); err != nil {
		return js.Value{}, err
	}
	src, err := this.GetProp(raw)
	if err != nil {
		return js.Value{}, err
	}
	if dst, err = this.GetKey(sym); err != nil {
		return js.Value{}, err
	}
	for n := int64(0); ; n += 2 {
		cv, err := this.GetKey(count)
		if err != nil {
			return js.Value{}, err
		}
		if end, err := cv.ToNumber(); err != nil {
			return js.Value{}, err
		} else if !(float64(n) < end) {
			break
		}
		field, value, err := m.pair(src, n)
		if err != nil {
			return js.Value{}, err
		}
		if distinct {
			err = m.callAddHeaderLineDistinct(this, field, value, dst)
		} else {
			err = m.callAddHeaderLine(this, field, value, dst)
		}
		if err != nil {
			return js.Value{}, err
		}
	}
	return this.GetKey(sym)
}

// pair is src[n], src[n + 1].
func (m *incomingMod) pair(src js.Value, n int64) (js.Value, js.Value, error) {
	if src.IsNullish() {
		return js.Value{}, js.Value{}, throwRead(m.r, src, itoa(int(n)))
	}
	f, err := src.GetIndex(n)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	v, err := src.GetIndex(n + 1)
	return f, v, err
}

// callAddHeaderLines is this._addHeaderLines(headers, n), run here when it is the prototype's.
func (m *incomingMod) callAddHeaderLines(this, headers, n js.Value) error {
	f, err := getStrict(m.r, this, m.addHeaderLines.K)
	if err != nil {
		return err
	}
	if f.StrictEquals(m.addHeaderLines.V) {
		return m.addHeaderLinesGo(this, headers, n)
	}
	_, err = callMethod(m.r, f, this, "_addHeaderLines", headers, n)
	return err
}

// callAddHeaderLine is this._addHeaderLine(field, value, dst), as callAddHeaderLines.
func (m *incomingMod) callAddHeaderLine(this, field, value, dst js.Value) error {
	f, err := this.GetProp(m.addHeaderLine.K)
	if err != nil {
		return err
	}
	if f.StrictEquals(m.addHeaderLine.V) {
		return m.addHeaderLineGo(this, field, value, dst)
	}
	_, err = callMethod(m.r, f, this, "_addHeaderLine", field, value, dst)
	return err
}

// callAddHeaderLineDistinct is this._addHeaderLineDistinct(field, value, dst), as callAddHeaderLines.
func (m *incomingMod) callAddHeaderLineDistinct(this, field, value, dst js.Value) error {
	f, err := this.GetProp(m.addHeaderLineDistinct.K)
	if err != nil {
		return err
	}
	if f.StrictEquals(m.addHeaderLineDistinct.V) {
		return m.addHeaderLineDistinctGo(field, value, dst)
	}
	_, err = callMethod(m.r, f, this, "_addHeaderLineDistinct", field, value, dst)
	return err
}

// startReading is readStart(socket).
func (m *incomingMod) startReading(socket js.Value) error {
	if !socket.ToBoolean() {
		return nil
	}
	paused, err := socket.GetProp(m.k.paused)
	if err != nil || paused.ToBoolean() {
		return err
	}
	readable, err := socket.GetProp(m.k.readable)
	if err != nil || !readable.ToBoolean() {
		return err
	}
	_, err = invoke(m.r, socket, m.k.resume)
	return err
}

// stopReading is readStop(socket).
func (m *incomingMod) stopReading(socket js.Value) error {
	if !socket.ToBoolean() {
		return nil
	}
	_, err := invoke(m.r, socket, m.k.pause)
	return err
}

// setTimeoutJS is IncomingMessage.prototype.setTimeout(msecs, callback).
func (m *incomingMod) setTimeoutJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	if cb := c.Argument(1); cb.ToBoolean() {
		if _, err := invoke(m.r, this, m.k.on, m.k.timeout.Value(), cb); err != nil {
			return js.Value{}, err
		}
	}
	socket, err := getStrict(m.r, this, m.k.socket)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := invoke(m.r, socket, m.k.setTimeout, c.Argument(0)); err != nil {
		return js.Value{}, err
	}
	return this, nil
}

func (m *incomingMod) str(s string) js.Value {
	v, err := m.r.Key(s)
	if err != nil {
		v, _ = m.r.ToValue(s)
	}
	return v
}

// readJS is IncomingMessage.prototype._read(n): the parser fills the buffer itself; reading only
// lets the socket flow.
func (m *incomingMod) readJS(c js.FunctionCall) (js.Value, error) {
	r, this := m.r, c.This
	consuming, err := getStrict(r, this, m.k.consuming)
	if err != nil {
		return js.Value{}, err
	}
	if !consuming.ToBoolean() {
		state, err := this.GetProp(m.k.readableState)
		if err != nil {
			return js.Value{}, err
		}
		if err := setProp(r, state, m.k.readingMore, m.fls); err != nil {
			return js.Value{}, err
		}
		if err := this.SetProp(m.k.consuming, r.Bool(true)); err != nil {
			return js.Value{}, err
		}
	}
	socket, err := this.GetProp(m.k.socket)
	if err != nil {
		return js.Value{}, err
	}
	readable, err := getStrict(r, socket, m.k.readable)
	if err != nil || !readable.ToBoolean() {
		return js.Value{}, err
	}
	return js.Value{}, m.startReading(socket)
}

// destroyJS is IncomingMessage.prototype._destroy(err, cb): a message ended before it was all read
// is aborted, and its socket destroyed with it.
func (m *incomingMod) destroyJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.r.InFrame(m.abortSite, c.This, func() error {
		return m.destroy(c.This, c.Argument(0), c.Argument(1))
	})
}

func (m *incomingMod) destroy(this, ferr, cb js.Value) error {
	r := m.r
	ended, err := getStrict(r, this, m.k.readableEnded)
	if err != nil {
		return err
	}
	complete := ended
	if ended.ToBoolean() {
		if complete, err = this.GetProp(m.k.complete); err != nil {
			return err
		}
	}
	if !ended.ToBoolean() || !complete.ToBoolean() {
		if err := this.SetProp(m.k.aborted, r.Bool(true)); err != nil {
			return err
		}
		if _, err := invoke(r, this, m.k.emit, m.k.aborted.Value()); err != nil {
			return err
		}
	}
	socket, err := this.GetProp(m.k.socket)
	if err != nil {
		return err
	}
	live := false
	if socket.ToBoolean() {
		destroyed, err := socket.GetProp(m.k.destroyed)
		if err != nil {
			return err
		}
		if !destroyed.ToBoolean() {
			aborted, err := this.GetProp(m.k.aborted)
			if err != nil {
				return err
			}
			live = aborted.ToBoolean()
		}
	}
	if !live {
		return m.nextTick(m.onError, this, ferr, cb)
	}
	r.MoveFrame(m.destroySite)
	if _, err := invoke(r, socket, m.k.destroy, ferr); err != nil {
		return err
	}
	self, ferr, cb := this.Keep(), ferr.Keep(), cb.Keep()
	var cleanup js.Value
	done, err := r.NewMethod("", 1, func(c js.FunctionCall) (js.Value, error) {
		e := c.Argument(0)
		if !e.IsNullish() {
			code, err := e.GetProp(m.k.code)
			if err != nil {
				return js.Value{}, err
			}
			if code.EqualsString("ERR_STREAM_PREMATURE_CLOSE") {
				e = m.null
			}
		}
		if cleanup.Runtime() == nil {
			re, err := r.NewError("ReferenceError", "Cannot access 'cleanup' before initialization")
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, r.Throw(re)
		}
		if _, err := callMethod(r, cleanup, js.Value{}, "cleanup"); err != nil {
			return js.Value{}, err
		}
		if !e.ToBoolean() {
			e = ferr
		}
		return js.Value{}, m.nextTick(m.onError, self, e, cb)
	})
	if err != nil {
		return err
	}
	cl, err := m.finished.Call(js.Value{}, socket, done)
	if err != nil {
		return err
	}
	cleanup = cl.Keep()
	return nil
}

// nextTick is process.nextTick(fn, ...args).
func (m *incomingMod) nextTick(fn js.Value, args ...js.Value) error {
	_, err := invoke(m.r, m.process, m.k.nextTick, append([]js.Value{fn}, args...)...)
	return err
}

// onErrorJS is onError(self, error, cb): the error goes to cb only when self has error listeners.
func (m *incomingMod) onErrorJS(c js.FunctionCall) (js.Value, error) {
	self, e, cb := c.Argument(0), c.Argument(1), c.Argument(2)
	n, err := invoke(m.r, self, m.k.listenerCount, m.k.error.Value())
	if err != nil {
		return js.Value{}, err
	}
	if x, err := n.ToNumber(); n.IsNumber() && err == nil && x == 0 {
		_, err = callMethod(m.r, cb, js.Value{}, "cb")
		return js.Value{}, err
	}
	_, err = callMethod(m.r, cb, js.Value{}, "cb", e)
	return js.Value{}, err
}

// addHeaderLinesJS is IncomingMessage.prototype._addHeaderLines(headers, n).
func (m *incomingMod) addHeaderLinesJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.addHeaderLinesGo(c.This, c.Argument(0), c.Argument(1))
}

// addHeaderLinesGo takes the raw headers, or the trailers once the message is complete, and adds
// them to their view when one was made.
func (m *incomingMod) addHeaderLinesGo(this, headers, n js.Value) error {
	r := m.r
	if headers.IsNullish() {
		return nil
	}
	length, err := headers.GetProp(m.k.length)
	if err != nil || !length.ToBoolean() {
		return err
	}
	complete, err := getStrict(r, this, m.k.complete)
	if err != nil {
		return err
	}
	raw, count, view := m.k.rawHeaders, m.kHeadersCount, m.kHeaders
	if complete.ToBoolean() {
		raw, count, view = m.k.rawTrailers, m.kTrailersCount, m.kTrailers
	}
	if err := this.SetProp(raw, headers); err != nil {
		return err
	}
	if err := this.SetKeyValue(count, n); err != nil {
		return err
	}
	dest, err := this.GetKey(view)
	if err != nil || !dest.ToBoolean() {
		return err
	}
	end, err := n.ToNumber()
	if err != nil {
		return err
	}
	for i := int64(0); float64(i) < end; i += 2 {
		field, value, err := m.pair(headers, i)
		if err != nil {
			return err
		}
		if err := m.callAddHeaderLine(this, field, value, dest); err != nil {
			return err
		}
	}
	return nil
}

// How a header's duplicates join (matchKnownFields' flags).
const (
	headerDrop   = iota // the first wins, unless joinDuplicateHeaders
	headerComma         // joined with ", "
	headerArray         // Set-Cookie: a list
	headerCookie        // joined with "; "
)

// addHeaderLineJS is IncomingMessage.prototype._addHeaderLine(field, value, dest).
func (m *incomingMod) addHeaderLineJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.addHeaderLineGo(c.This, c.Argument(0), c.Argument(1), c.Argument(2))
}

// addHeaderLineGo adds field: value to dest by the rules for field's name: the first value kept, a
// list joined with ", " (or "; " for Cookie), or Set-Cookie's array.
func (m *incomingMod) addHeaderLineGo(this, field, value, dest js.Value) error {
	r := m.r
	name, how, err := m.matchKnownFields(field)
	if err != nil {
		return err
	}
	if dest.IsNullish() {
		return throwRead(r, dest, name.String())
	}
	switch how {
	case headerComma, headerCookie:
		cur, err := dest.GetKey(name)
		if err != nil {
			return err
		}
		if !cur.IsString() {
			return dest.SetKeyValue(name, value)
		}
		sep := m.comma
		if how == headerCookie {
			sep = m.semi
		}
		return m.join(dest, name, cur, sep, value)
	case headerArray:
		cur, err := dest.GetKey(name)
		if err != nil {
			return err
		}
		if !cur.IsUndefined() {
			push, err := getStrict(r, cur, m.k.push)
			if err != nil {
				return err
			}
			_, err = callMethod(r, push, cur, "dest.set-cookie.push", value)
			return err
		}
		list, err := r.NewArray(value)
		if err != nil {
			return err
		}
		return dest.SetKeyValue(name, list)
	}
	join, err := getStrict(r, this, m.k.joinDuplicateHeaders)
	if err != nil {
		return err
	}
	cur, err := dest.GetKey(name)
	if err != nil {
		return err
	}
	if cur.IsUndefined() {
		return dest.SetKeyValue(name, value)
	}
	if !join.ToBoolean() {
		return nil
	}
	return m.join(dest, name, cur, m.comma, value)
}

// join is dest[name] = cur + (sep + value).
func (m *incomingMod) join(dest, name, cur, sep, value js.Value) error {
	tail, err := goutil.Add(m.r, sep, value)
	if err != nil {
		return err
	}
	joined, err := goutil.Add(m.r, cur, tail)
	if err != nil {
		return err
	}
	return dest.SetKeyValue(name, joined)
}

// addHeaderLineDistinctJS is IncomingMessage.prototype._addHeaderLineDistinct(field, value, dest).
func (m *incomingMod) addHeaderLineDistinctJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.addHeaderLineDistinctGo(c.Argument(0), c.Argument(1), c.Argument(2))
}

func (m *incomingMod) addHeaderLineDistinctGo(field, value, dest js.Value) error {
	r := m.r
	var name js.Value
	var err error
	if field.IsString() {
		name, err = m.lower(field)
	} else {
		name, err = m.toLowerCase(field)
	}
	if err != nil {
		return err
	}
	if dest.IsNullish() {
		return throwRead(r, dest, name.String())
	}
	cur, err := dest.GetKey(name)
	if err != nil {
		return err
	}
	if cur.ToBoolean() {
		push, err := cur.GetProp(m.k.push)
		if err != nil {
			return err
		}
		_, err = callMethod(r, push, cur, "dest[field].push", value)
		return err
	}
	list, err := r.NewArray(value)
	if err != nil {
		return err
	}
	return dest.SetKeyValue(name, list)
}

// lower is the string field lowercased: a known name's own value, or field itself when it has no
// capitals.
func (m *incomingMod) lower(field js.Value) (js.Value, error) {
	s := field.String()
	if i, ok := knownLower(s); ok {
		return m.known[i], nil
	}
	if l, ok := asciiLower(s); ok {
		if l == s {
			return field, nil
		}
		return m.r.ToValue(l)
	}
	l, err := nodeutil.ToLowerCase(m.r, field)
	if err != nil {
		return js.Value{}, err
	}
	return m.r.ToValue(l)
}

// toLowerCase is field.toLowerCase() for a field that is not a string.
func (m *incomingMod) toLowerCase(field js.Value) (js.Value, error) {
	r := m.r
	if field.IsNullish() {
		return js.Value{}, throwRead(r, field, "toLowerCase")
	}
	var f js.Value
	if field.IsObject() {
		var err error
		if f, err = field.GetProp(m.k.toLowerCase); err != nil {
			return js.Value{}, err
		}
	}
	if !f.IsFunction() {
		return js.Value{}, r.ThrowTypeError("field.toLowerCase is not a function")
	}
	return f.Call(field)
}

// matchKnownFields is node's matchKnownFields(field): field's name lowercased and how its duplicates
// join, a known name matched in its usual casings before anything is lowercased.
func (m *incomingMod) matchKnownFields(field js.Value) (js.Value, int, error) {
	if i, ok := m.knownIdx[field.Raw()]; ok {
		return m.known[i], knownHow[i], nil
	}
	if field.IsString() {
		if i, ok := knownCased(field.String()); ok {
			return m.known[i], knownHow[i], nil
		}
		lowered, err := m.lower(field)
		if err != nil {
			return js.Value{}, 0, err
		}
		if i, ok := knownLower(lowered.String()); ok {
			return m.known[i], knownHow[i], nil
		}
		return lowered, headerComma, nil
	}
	if field.IsNullish() {
		return js.Value{}, 0, throwRead(m.r, field, "length")
	}
	lowered, err := m.toLowerCase(field)
	if err != nil {
		return js.Value{}, 0, err
	}
	if lowered.IsString() {
		if i, ok := knownCased(lowered.String()); ok {
			return m.known[i], knownHow[i], nil
		}
		return lowered, headerComma, nil
	}
	if lowered.IsNullish() {
		return js.Value{}, 0, throwRead(m.r, lowered, "length")
	}
	s, err := goutil.Add(m.r, m.empty, lowered)
	if err != nil {
		return js.Value{}, 0, err
	}
	return s, headerComma, nil
}

// asciiLower is s lowercased, ok false when s is not all ASCII.
func asciiLower(s string) (string, bool) {
	upper := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x80 {
			return "", false
		}
		if 'A' <= c && c <= 'Z' {
			upper = true
		}
	}
	if !upper {
		return s, true
	}
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b), true
}

// knownNames are the header names matchKnownFields knows, lowercased; knownCasing as it matches
// them before lowercasing; knownHow how each one's duplicates join.
var knownNames = [...]string{
	"age", "host", "from", "etag", "date", "vary", "server", "cookie", "origin", "expect", "accept",
	"referer", "expires", "upgrade", "location", "if-match", "user-agent", "set-cookie", "connection",
	"retry-after", "content-type", "max-forwards", "authorization", "last-modified", "cache-control",
	"if-none-match", "content-length", "accept-encoding", "accept-language", "x-forwarded-for",
	"content-encoding", "x-forwarded-host", "if-modified-since", "transfer-encoding",
	"x-forwarded-proto", "proxy-authorization", "if-unmodified-since",
}

const knownFields = len(knownNames)

var knownCasing = [knownFields]string{
	"Age", "Host", "From", "ETag", "Date", "Vary", "Server", "Cookie", "Origin", "Expect", "Accept",
	"Referer", "Expires", "Upgrade", "Location", "If-Match", "User-Agent", "Set-Cookie", "Connection",
	"Retry-After", "Content-Type", "Max-Forwards", "Authorization", "Last-Modified", "Cache-Control",
	"If-None-Match", "Content-Length", "Accept-Encoding", "Accept-Language", "X-Forwarded-For",
	"Content-Encoding", "X-Forwarded-Host", "If-Modified-Since", "Transfer-Encoding",
	"X-Forwarded-Proto", "Proxy-Authorization", "If-Unmodified-Since",
}

var knownHow = [knownFields]int{
	headerDrop, headerDrop, headerDrop, headerDrop, headerComma, headerComma, headerDrop, headerCookie,
	headerComma, headerComma, headerComma, headerDrop, headerDrop, headerComma, headerDrop, headerComma,
	headerDrop, headerArray, headerComma, headerDrop, headerDrop, headerDrop, headerDrop, headerDrop,
	headerComma, headerComma, headerDrop, headerComma, headerComma, headerComma, headerComma,
	headerComma, headerDrop, headerComma, headerComma, headerDrop, headerDrop,
}

// knownCased is the index of s among the known names spelled as node's switch matches them: in
// Title-Case or in lowercase.
func knownCased(s string) (int, bool) {
	for i := range knownNames {
		if len(knownNames[i]) == len(s) && (s == knownCasing[i] || s == knownNames[i]) {
			return i, true
		}
	}
	return 0, false
}

// knownLower is the index of s among the known names in lowercase.
func knownLower(s string) (int, bool) {
	for i := range knownNames {
		if s == knownNames[i] {
			return i, true
		}
	}
	return 0, false
}

// knownField is the known name's value spelled exactly as b, for a parser's header field.
func (m *incomingMod) knownField(b []byte) (js.Value, bool) {
	for i := range knownNames {
		if len(knownNames[i]) != len(b) {
			continue
		}
		if string(b) == knownCasing[i] {
			return m.cased[i], true
		}
		if string(b) == knownNames[i] {
			return m.known[i], true
		}
	}
	return js.Value{}, false
}

// dumpJS is IncomingMessage.prototype._dump(): a body no one will read flows away.
func (m *incomingMod) dumpJS(c js.FunctionCall) (js.Value, error) {
	r, this := m.r, c.This
	dumped, err := getStrict(r, this, m.k.dumped)
	if err != nil || dumped.ToBoolean() {
		return js.Value{}, err
	}
	if err := this.SetProp(m.k.dumped, r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	if _, err := invoke(r, this, m.k.removeAllListeners, m.k.data.Value()); err != nil {
		return js.Value{}, err
	}
	_, err = invoke(r, this, m.k.resume)
	return js.Value{}, err
}

// throwRead throws the TypeError JavaScript throws reading name from o, null or undefined.
func throwRead(r *js.Runtime, o js.Value, name string) error {
	return r.ThrowTypeError("Cannot read properties of %s (reading '%s')", nullishName(o), name)
}

// nullishName is "null" or "undefined".
func nullishName(o js.Value) string {
	if o.IsNull() {
		return "null"
	}
	return "undefined"
}

// getStrict is o.k, throwing as JavaScript does for an o that is null or undefined.
func getStrict(r *js.Runtime, o js.Value, k js.PropKey) (js.Value, error) {
	if o.IsNullish() {
		return js.Value{}, throwRead(r, o, k.Name())
	}
	return o.GetProp(k)
}

// setProp is o.k = v, throwing as JavaScript does for an o that is null or undefined.
func setProp(r *js.Runtime, o js.Value, k js.PropKey, v js.Value) error {
	if o.IsNullish() {
		return r.ThrowTypeError("Cannot set properties of %s (setting '%s')", nullishName(o), k.Name())
	}
	return o.SetProp(k, v)
}

// setKey is o[key] = v, as setProp.
func setKey(r *js.Runtime, o, key, v js.Value) error {
	if o.IsNullish() {
		return r.ThrowTypeError("Cannot set properties of %s (setting '%s')", nullishName(o), key.String())
	}
	return o.SetKeyValue(key, v)
}

// invoke is o.k(...args).
func invoke(r *js.Runtime, o js.Value, k js.PropKey, args ...js.Value) (js.Value, error) {
	f, err := getStrict(r, o, k)
	if err != nil {
		return js.Value{}, err
	}
	return callMethod(r, f, o, k.Name(), args...)
}

// callMethod is f.call(this, ...args), the TypeError for an f that is not a function naming it.
func callMethod(r *js.Runtime, f, this js.Value, name string, args ...js.Value) (js.Value, error) {
	if !f.IsFunction() {
		return js.Value{}, r.ThrowTypeError("%s is not a function", name)
	}
	return f.Call(this, args...)
}
