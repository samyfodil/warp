package stream

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/events"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// utils is node's lib/internal/streams/utils.js: what a stream-like object is and which state it
// is in, read from its properties. A property read that throws is the function's exception.
type utils struct {
	r                                                                *js.Runtime
	err                                                              error
	kIsDestroyed, kIsErrored, kIsReadable, kIsWritable, kIsDisturbed js.Value
	kControllerErrorFunction                                         js.Value
	symbols                                                          []namedSymbol
	names                                                            map[string]js.Value
	k                                                                streamKeys
	ee                                                               events.Emitter
	loop                                                             *eventloop.EventLoop
	// stream is legacy.js's Stream and its Go body, which the stream constructors call as
	// Stream.call(this, options).
	stream hostFn
}

// nextTick is process.nextTick(fn, ...args).
func (u *utils) nextTick(fn js.Value, args ...js.Value) error {
	if u.loop == nil {
		u.loop = eventloop.Get(u.r)
	}
	return u.loop.QueueTick(fn, args...)
}

// streamKeys are the property names Go reads on every stream operation, interned once.
type streamKeys struct {
	readableState, writableState, read, push, uRead, uWrite, uTransform js.PropKey
	chunk, encoding, callback                                           js.PropKey
	buffer, utf8, events, on                                            js.PropKey
	// readableEvents, writableEvents and duplexEvents are the events a Readable's, a Writable's and a
	// Duplex's _events literal names (presetEvents).
	readableEvents, writableEvents, duplexEvents []js.PropKey
}

// presetEvents is a stream constructor's this._events ??= { name: undefined, ... } for the events
// keys names, the literal made at once.
func (u *utils) presetEvents(this js.Value, keys []js.PropKey) error {
	events, err := this.GetProp(u.k.events)
	if err != nil || !events.IsNullish() {
		return err
	}
	var undefs [8]js.Value
	o, err := u.r.NewObjectWith(js.Value{}, keys, undefs[:len(keys)])
	if err != nil {
		return err
	}
	return this.SetProp(u.k.events, o)
}

// hostFn is a host function and its Go body. A Go caller holding a function that is still h calls
// the body directly, with no JS call in between.
type hostFn struct {
	v  js.Value
	fn js.Func
	k  js.PropKey
}

func (h hostFn) call(f, this js.Value, args ...js.Value) (js.Value, error) {
	if h.fn != nil && f.StrictEquals(h.v) {
		return h.fn(js.FunctionCall{This: this, Arguments: args})
	}
	return f.Call(this, args...)
}

// invoke is o[k](...args), k the name h is read under.
func (h hostFn) invoke(o js.Value, args ...js.Value) (js.Value, error) {
	f, err := o.GetProp(h.k)
	if err != nil {
		return js.Value{}, err
	}
	return h.call(f, o, args...)
}

// name is the interned string s, made once per runtime: event names and the like.
func (u *utils) name(s string) js.Value {
	if v, ok := u.names[s]; ok {
		return v
	}
	v, err := u.r.Key(s)
	if err != nil {
		v, _ = u.r.ToValue(s)
		return v
	}
	v = v.Keep()
	if u.names == nil {
		u.names = map[string]js.Value{}
	}
	u.names[s] = v
	return v
}

type namedSymbol struct {
	name string
	sym  js.Value
}

type utilsKey struct{}

// utilsOf is r's utils, made with its symbols on first use.
func utilsOf(r *js.Runtime) (*utils, error) {
	if u, ok := r.Data(utilsKey{}).(*utils); ok {
		return u, nil
	}
	u := &utils{r: r, ee: events.Of(r)}
	err := r.Unscoped(func() error {
		for _, k := range []struct {
			dst  *js.PropKey
			name string
		}{
			{&u.k.readableState, "_readableState"}, {&u.k.writableState, "_writableState"}, {&u.k.read, "read"},
			{&u.k.push, "push"}, {&u.k.uRead, "_read"}, {&u.k.uWrite, "_write"}, {&u.k.uTransform, "_transform"},
			{&u.k.chunk, "chunk"}, {&u.k.encoding, "encoding"}, {&u.k.callback, "callback"},
			{&u.k.buffer, "buffer"}, {&u.k.utf8, "utf8"}, {&u.k.events, "_events"}, {&u.k.on, "on"},
		} {
			var err error
			if *k.dst, err = r.PropKey(k.name); err != nil {
				return err
			}
		}
		for _, p := range []struct {
			dst   *[]js.PropKey
			names []string
		}{
			{&u.k.readableEvents, []string{"close", "error", "data", "end", "readable"}},
			{&u.k.writableEvents, []string{"close", "error", "prefinish", "finish", "drain"}},
			{&u.k.duplexEvents, []string{"close", "error", "prefinish", "finish", "drain", "data", "end", "readable"}},
		} {
			for _, n := range p.names {
				k, err := r.PropKey(n)
				if err != nil {
					return err
				}
				*p.dst = append(*p.dst, k)
			}
		}
		symbolFor, err := goutil.Global(r, "Symbol", "for")
		if err != nil {
			return err
		}
		symbol, err := goutil.Global(r, "Symbol")
		if err != nil {
			return err
		}
		for _, s := range []struct {
			dst  *js.Value
			name string
			desc string
			reg  bool
		}{
			{nil, "kOnConstructed", "kOnConstructed", false},
			{&u.kIsDestroyed, "kIsDestroyed", "nodejs.stream.destroyed", true},
			{&u.kIsDisturbed, "kIsDisturbed", "nodejs.stream.disturbed", true},
			{&u.kIsErrored, "kIsErrored", "nodejs.stream.errored", true},
			{&u.kIsReadable, "kIsReadable", "nodejs.stream.readable", true},
			{nil, "kIsClosedPromise", "nodejs.webstream.isClosedPromise", true},
			{&u.kControllerErrorFunction, "kControllerErrorFunction", "nodejs.webstream.controllerErrorFunction", true},
			{&u.kIsWritable, "kIsWritable", "nodejs.stream.writable", true},
			{nil, "kState", "kState", false},
		} {
			desc, err := r.ToValue(s.desc)
			if err != nil {
				return err
			}
			f := symbol
			if s.reg {
				f = symbolFor
			}
			sym, err := f.Call(js.Value{}, desc)
			if err != nil {
				return err
			}
			if s.dst != nil {
				*s.dst = sym
			}
			u.symbols = append(u.symbols, namedSymbol{s.name, sym})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	r.SetData(utilsKey{}, u)
	return u, nil
}

// get is o?.[name]; after a failed read every get is undefined and u.err holds the exception.
func (u *utils) get(o js.Value, name string) js.Value {
	if u.err != nil {
		return js.Value{}
	}
	v, err := o.Get(name)
	if err != nil {
		u.err = err
	}
	return v
}

// sget is u.get on a stream state: a ReadableState made here is read from its fields.
func (u *utils) sget(st js.Value, name string) js.Value {
	if u.err != nil {
		return js.Value{}
	}
	if v, ok := u.stateField(st, name); ok {
		return v
	}
	return u.get(st, name)
}

func (u *utils) getKey(o, key js.Value) js.Value {
	if u.err != nil {
		return js.Value{}
	}
	v, err := o.GetKey(key)
	if err != nil {
		u.err = err
	}
	return v
}

func (u *utils) isFn(o js.Value, name string) bool { return u.get(o, name).IsFunction() }

func (u *utils) boolTyped(v js.Value) bool { return v.IsBool() }

func (u *utils) isReadableNodeStream(obj js.Value, strict bool) bool {
	if !obj.ToBoolean() || !u.isFn(obj, "pipe") || !u.isFn(obj, "on") {
		return false
	}
	if strict && (!u.isFn(obj, "pause") || !u.isFn(obj, "resume")) {
		return false
	}
	if ws := u.get(obj, "_writableState"); ws.ToBoolean() {
		rs := u.get(obj, "_readableState")
		if r := u.sget(rs, "readable"); r.IsBool() && !r.ToBoolean() {
			return false
		}
		return rs.ToBoolean()
	}
	return true
}

func (u *utils) isWritableNodeStream(obj js.Value) bool {
	if !obj.ToBoolean() || !u.isFn(obj, "write") || !u.isFn(obj, "on") {
		return false
	}
	if u.get(obj, "_readableState").ToBoolean() {
		w := u.get(u.get(obj, "_writableState"), "writable")
		return !(w.IsBool() && !w.ToBoolean())
	}
	return true
}

func (u *utils) isDuplexNodeStream(obj js.Value) bool {
	return obj.ToBoolean() && u.isFn(obj, "pipe") && u.get(obj, "_readableState").ToBoolean() &&
		u.isFn(obj, "on") && u.isFn(obj, "write")
}

// isNodeStream is node's: the truthy value its || chain stops at, or a falsy one.
func (u *utils) isNodeStream(obj js.Value) js.Value {
	if !obj.ToBoolean() {
		return obj
	}
	if rs := u.get(obj, "_readableState"); rs.ToBoolean() {
		return rs
	}
	if ws := u.get(obj, "_writableState"); ws.ToBoolean() {
		return ws
	}
	on := u.isFn(obj, "on")
	return u.bool((u.isFn(obj, "write") && on) || (u.isFn(obj, "pipe") && on))
}

func (u *utils) isNode(obj js.Value) bool { return u.isNodeStream(obj).ToBoolean() }

func (u *utils) isReadableStream(obj js.Value) bool {
	return obj.ToBoolean() && !u.isNode(obj) && u.isFn(obj, "pipeThrough") && u.isFn(obj, "getReader") && u.isFn(obj, "cancel")
}

func (u *utils) isWritableStream(obj js.Value) bool {
	return obj.ToBoolean() && !u.isNode(obj) && u.isFn(obj, "getWriter") && u.isFn(obj, "abort")
}

func isObjectType(v js.Value) bool { return v.IsNull() || v.IsObject() && !v.IsFunction() }

func (u *utils) isTransformStream(obj js.Value) bool {
	return obj.ToBoolean() && !u.isNode(obj) && isObjectType(u.get(obj, "readable")) && isObjectType(u.get(obj, "writable"))
}

func (u *utils) isWebStream(obj js.Value) bool {
	return u.isReadableStream(obj) || u.isWritableStream(obj) || u.isTransformStream(obj)
}

func (u *utils) isIterable(obj, isAsync js.Value) (bool, error) {
	if obj.IsNullish() {
		return false, nil
	}
	asyncIt, err := u.r.Symbol("asyncIterator")
	if err != nil {
		return false, err
	}
	it, err := u.r.Symbol("iterator")
	if err != nil {
		return false, err
	}
	if isAsync.IsBool() {
		if isAsync.ToBoolean() {
			return u.getKey(obj, asyncIt).IsFunction(), u.err
		}
		return u.getKey(obj, it).IsFunction(), u.err
	}
	return u.getKey(obj, asyncIt).IsFunction() || u.getKey(obj, it).IsFunction(), u.err
}

func (u *utils) state(stream js.Value) js.Value {
	if ws := u.get(stream, "_writableState"); ws.ToBoolean() {
		return ws
	}
	return u.get(stream, "_readableState")
}

// isDestroyed is node's: null for what is no node stream.
func (u *utils) isDestroyed(stream js.Value) (bool, bool) {
	if !u.isNode(stream) {
		return false, false
	}
	return u.get(stream, "destroyed").ToBoolean() || u.getKey(stream, u.kIsDestroyed).ToBoolean() ||
		u.sget(u.state(stream), "destroyed").ToBoolean(), true
}

// tri is a JS true / false / null result: ok false is null.
type tri struct{ v, ok bool }

func (u *utils) isWritableEnded(stream js.Value) tri {
	if !u.isWritableNodeStream(stream) {
		return tri{}
	}
	if e := u.get(stream, "writableEnded"); e.IsBool() && e.ToBoolean() {
		return tri{true, true}
	}
	ws := u.get(stream, "_writableState")
	if u.sget(ws, "errored").ToBoolean() {
		return tri{false, true}
	}
	ended := u.sget(ws, "ended")
	if !ended.IsBool() {
		return tri{}
	}
	return tri{ended.ToBoolean(), true}
}

func (u *utils) isWritableFinished(stream, strict js.Value) tri {
	if !u.isWritableNodeStream(stream) {
		return tri{}
	}
	if f := u.get(stream, "writableFinished"); f.IsBool() && f.ToBoolean() {
		return tri{true, true}
	}
	ws := u.get(stream, "_writableState")
	if u.sget(ws, "errored").ToBoolean() {
		return tri{false, true}
	}
	finished := u.sget(ws, "finished")
	if !finished.IsBool() {
		return tri{}
	}
	return tri{finished.ToBoolean() || u.endedEmpty(strict, ws), true}
}

// endedEmpty is strict === false && state.ended === true && state.length === 0.
func (u *utils) endedEmpty(strict, state js.Value) bool {
	if !strict.IsBool() || strict.ToBoolean() {
		return false
	}
	if e := u.sget(state, "ended"); !e.IsBool() || !e.ToBoolean() {
		return false
	}
	l := u.sget(state, "length")
	n, _ := l.ToNumber()
	return l.IsNumber() && n == 0
}

func (u *utils) isReadableEnded(stream js.Value) tri {
	if !u.isReadableNodeStream(stream, false) {
		return tri{}
	}
	if e := u.get(stream, "readableEnded"); e.IsBool() && e.ToBoolean() {
		return tri{true, true}
	}
	rs := u.get(stream, "_readableState")
	if !rs.ToBoolean() || u.sget(rs, "errored").ToBoolean() {
		return tri{false, true}
	}
	ended := u.sget(rs, "ended")
	if !ended.IsBool() {
		return tri{}
	}
	return tri{ended.ToBoolean(), true}
}

func (u *utils) isReadableFinished(stream, strict js.Value) tri {
	if !u.isReadableNodeStream(stream, false) {
		return tri{}
	}
	rs := u.get(stream, "_readableState")
	if u.sget(rs, "errored").ToBoolean() {
		return tri{false, true}
	}
	ee := u.sget(rs, "endEmitted")
	if !ee.IsBool() {
		return tri{}
	}
	return tri{ee.ToBoolean() || u.endedEmpty(strict, rs), true}
}

// isReadable is node's: stream[kIsReadable] when set, else true / false / null.
func (u *utils) isReadable(stream js.Value) js.Value {
	if stream.ToBoolean() {
		if v := u.getKey(stream, u.kIsReadable); !v.IsNullish() {
			return v
		}
	}
	readable := u.get(stream, "readable")
	if !readable.IsBool() {
		return u.null()
	}
	if d, _ := u.isDestroyed(stream); d {
		return u.bool(false)
	}
	return u.bool(u.isReadableNodeStream(stream, false) && readable.ToBoolean() && !u.isReadableFinished(stream, js.Value{}).v)
}

func (u *utils) isWritable(stream js.Value) js.Value {
	if stream.ToBoolean() {
		if v := u.getKey(stream, u.kIsWritable); !v.IsNullish() {
			return v
		}
	}
	writable := u.get(stream, "writable")
	if !writable.IsBool() {
		return u.null()
	}
	if d, _ := u.isDestroyed(stream); d {
		return u.bool(false)
	}
	return u.bool(u.isWritableNodeStream(stream) && writable.ToBoolean() && !u.isWritableEnded(stream).v)
}

func (u *utils) isFinished(stream, opts js.Value) js.Value {
	if !u.isNode(stream) {
		return u.null()
	}
	if d, _ := u.isDestroyed(stream); d {
		return u.bool(true)
	}
	notFalse := func(name string) bool {
		v := u.get(opts, name)
		return !(v.IsBool() && !v.ToBoolean())
	}
	if notFalse("readable") && u.isReadable(stream).ToBoolean() {
		return u.bool(false)
	}
	if notFalse("writable") && u.isWritable(stream).ToBoolean() {
		return u.bool(false)
	}
	return u.bool(true)
}

func (u *utils) erroredOf(stream js.Value, own, state string) js.Value {
	if !u.isNode(stream) {
		return u.null()
	}
	if e := u.get(stream, own); e.ToBoolean() {
		return e
	}
	if e := u.sget(u.get(stream, state), "errored"); !e.IsNullish() {
		return e
	}
	return u.null()
}

func (u *utils) isClosed(stream js.Value) js.Value {
	if !u.isNode(stream) {
		return u.null()
	}
	if c := u.get(stream, "closed"); c.IsBool() {
		return c
	}
	wc := u.sget(u.get(stream, "_writableState"), "closed")
	rc := u.sget(u.get(stream, "_readableState"), "closed")
	if wc.IsBool() || rc.IsBool() {
		if wc.ToBoolean() {
			return wc
		}
		return rc
	}
	if c := u.get(stream, "_closed"); c.IsBool() && u.isOutgoingMessage(stream) {
		return c
	}
	return u.null()
}

func (u *utils) isOutgoingMessage(stream js.Value) bool {
	for _, k := range []string{"_closed", "_defaultKeepAlive", "_removedConnection", "_removedContLen"} {
		if !u.get(stream, k).IsBool() {
			return false
		}
	}
	return true
}

func (u *utils) isServerResponse(stream js.Value) bool {
	return u.get(stream, "_sent100").IsBool() && u.isOutgoingMessage(stream)
}

func (u *utils) isServerRequest(stream js.Value) bool {
	return u.get(stream, "_consuming").IsBool() && u.get(stream, "_dumped").IsBool() &&
		u.get(u.get(stream, "req"), "upgradeOrConnect").IsUndefined()
}

func (u *utils) willEmitClose(stream js.Value) js.Value {
	if !u.isNode(stream) {
		return u.null()
	}
	state := u.state(stream)
	if !state.ToBoolean() && u.isServerResponse(stream) {
		return u.bool(true)
	}
	c := u.sget(state, "closed")
	return u.bool(u.sget(state, "autoDestroy").ToBoolean() && u.sget(state, "emitClose").ToBoolean() && c.IsBool() && !c.ToBoolean())
}

func (u *utils) isDisturbed(stream js.Value) bool {
	if !stream.ToBoolean() {
		return false
	}
	if v := u.getKey(stream, u.kIsDisturbed); !v.IsNullish() {
		return v.ToBoolean()
	}
	return u.get(stream, "readableDidRead").ToBoolean() || u.get(stream, "readableAborted").ToBoolean()
}

func (u *utils) isErrored(stream js.Value) bool {
	if !stream.ToBoolean() {
		return false
	}
	if v := u.getKey(stream, u.kIsErrored); !v.IsNullish() {
		return v.ToBoolean()
	}
	rs, ws := u.get(stream, "_readableState"), u.get(stream, "_writableState")
	for _, v := range []func() js.Value{
		func() js.Value { return u.get(stream, "readableErrored") },
		func() js.Value { return u.get(stream, "writableErrored") },
		func() js.Value { return u.sget(rs, "errorEmitted") },
		func() js.Value { return u.sget(ws, "errorEmitted") },
		func() js.Value { return u.sget(rs, "errored") },
		func() js.Value { return u.sget(ws, "errored") },
	} {
		if x := v(); !x.IsNullish() {
			return x.ToBoolean()
		}
	}
	return false
}

// is runs a predicate on u, returning the exception a property read in it threw.
func (u *utils) is(f func() bool) (bool, error) {
	u.err = nil
	v := f()
	err := u.err
	u.err = nil
	return v, err
}

// literal is an object literal of name, value pairs.
func literal(r *js.Runtime, kv ...any) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for i := 0; i < len(kv); i += 2 {
		if err := o.DefineDataProperty(kv[i].(string), kv[i+1].(js.Value), true, true, true); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// stateObject is an object of n internal fields: the state closures share.
func stateObject(r *js.Runtime, n int) (js.Value, error) {
	st, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	return st, st.SetInternalFieldCount(n)
}

func (u *utils) null() js.Value {
	v, _ := u.r.ToValue(nil)
	return v
}

func (u *utils) bool(b bool) js.Value {
	v, _ := u.r.ToValue(b)
	return v
}

func (u *utils) triValue(t tri) js.Value {
	if !t.ok {
		return u.null()
	}
	return u.bool(t.v)
}

// wrap runs fn with u's read error cleared, and returns it as fn's exception.
func (u *utils) wrap(fn func(c js.FunctionCall) js.Value) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		u.err = nil
		v := fn(c)
		if err := u.err; err != nil {
			u.err = nil
			return js.Value{}, err
		}
		return v, nil
	}
}

func loadUtils(r *js.Runtime, module js.Value) error {
	u, err := utilsOf(r)
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, s := range u.symbols {
		if err := exports.Set(s.name, s.sym); err != nil {
			return err
		}
	}
	a := func(c js.FunctionCall, i int) js.Value { return c.Argument(i) }
	for _, f := range []struct {
		name   string
		length int
		fn     func(c js.FunctionCall) js.Value
	}{
		{"isDestroyed", 1, func(c js.FunctionCall) js.Value {
			d, ok := u.isDestroyed(a(c, 0))
			return u.triValue(tri{d, ok})
		}},
		{"isDisturbed", 1, func(c js.FunctionCall) js.Value { return u.bool(u.isDisturbed(a(c, 0))) }},
		{"isErrored", 1, func(c js.FunctionCall) js.Value { return u.bool(u.isErrored(a(c, 0))) }},
		{"isReadable", 1, func(c js.FunctionCall) js.Value { return u.isReadable(a(c, 0)) }},
		{"isClosed", 1, func(c js.FunctionCall) js.Value { return u.isClosed(a(c, 0)) }},
		{"isDuplexNodeStream", 1, func(c js.FunctionCall) js.Value { return u.bool(u.isDuplexNodeStream(a(c, 0))) }},
		{"isFinished", 2, func(c js.FunctionCall) js.Value { return u.isFinished(a(c, 0), a(c, 1)) }},
		{"isReadableNodeStream", 1, func(c js.FunctionCall) js.Value {
			return u.bool(u.isReadableNodeStream(a(c, 0), a(c, 1).ToBoolean()))
		}},
		{"isReadableStream", 1, func(c js.FunctionCall) js.Value { return u.bool(u.isReadableStream(a(c, 0))) }},
		{"isReadableEnded", 1, func(c js.FunctionCall) js.Value { return u.triValue(u.isReadableEnded(a(c, 0))) }},
		{"isReadableFinished", 2, func(c js.FunctionCall) js.Value { return u.triValue(u.isReadableFinished(a(c, 0), a(c, 1))) }},
		{"isReadableErrored", 1, func(c js.FunctionCall) js.Value {
			return u.erroredOf(a(c, 0), "readableErrored", "_readableState")
		}},
		{"isNodeStream", 1, func(c js.FunctionCall) js.Value { return u.isNodeStream(a(c, 0)) }},
		{"isWebStream", 1, func(c js.FunctionCall) js.Value { return u.bool(u.isWebStream(a(c, 0))) }},
		{"isWritable", 1, func(c js.FunctionCall) js.Value { return u.isWritable(a(c, 0)) }},
		{"isWritableNodeStream", 1, func(c js.FunctionCall) js.Value { return u.bool(u.isWritableNodeStream(a(c, 0))) }},
		{"isWritableStream", 1, func(c js.FunctionCall) js.Value { return u.bool(u.isWritableStream(a(c, 0))) }},
		{"isWritableEnded", 1, func(c js.FunctionCall) js.Value { return u.triValue(u.isWritableEnded(a(c, 0))) }},
		{"isWritableFinished", 2, func(c js.FunctionCall) js.Value { return u.triValue(u.isWritableFinished(a(c, 0), a(c, 1))) }},
		{"isWritableErrored", 1, func(c js.FunctionCall) js.Value {
			return u.erroredOf(a(c, 0), "writableErrored", "_writableState")
		}},
		{"isServerRequest", 1, func(c js.FunctionCall) js.Value { return u.bool(u.isServerRequest(a(c, 0))) }},
		{"isServerResponse", 1, func(c js.FunctionCall) js.Value { return u.bool(u.isServerResponse(a(c, 0))) }},
		{"willEmitClose", 1, func(c js.FunctionCall) js.Value { return u.willEmitClose(a(c, 0)) }},
		{"isTransformStream", 1, func(c js.FunctionCall) js.Value { return u.bool(u.isTransformStream(a(c, 0))) }},
	} {
		fn, err := goutil.ScopedFunction(r, f.name, f.length, u.wrap(f.fn))
		if err != nil {
			return err
		}
		if err := exports.Set(f.name, fn); err != nil {
			return err
		}
	}
	isIterable, err := goutil.ScopedFunction(r, "isIterable", 2, func(c js.FunctionCall) (js.Value, error) {
		u.err = nil
		ok, err := u.isIterable(c.Argument(0), c.Argument(1))
		u.err = nil
		if err != nil {
			return js.Value{}, err
		}
		return u.bool(ok), nil
	})
	if err != nil {
		return err
	}
	if err := exports.Set("isIterable", isIterable); err != nil {
		return err
	}
	for i, name := range []string{"kObjectMode", "kErrorEmitted", "kAutoDestroy", "kEmitClose", "kDestroyed",
		"kClosed", "kCloseEmitted", "kErrored", "kConstructed"} {
		if err := exports.Set(name, 1<<i); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

func init() { builtin.RegisterInternal("internal/streams/utils", loadUtils) }

// symbol is the stream symbol name (kIsClosedPromise, kState, ...).
func (u *utils) symbol(name string) js.Value {
	for _, s := range u.symbols {
		if s.name == name {
			return s.sym
		}
	}
	return js.Value{}
}
