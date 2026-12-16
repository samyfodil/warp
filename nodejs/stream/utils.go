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
	sites                                                            utilsSites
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
	u := &utils{r: r, ee: events.Of(r), sites: newUtilsSites(r)}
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
	return u.r.Bool(b)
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

// utilsPred is a utils.js predicate called on this as callee with its first two arguments.
type utilsPred struct {
	length int
	fn     func(this, callee, a, b js.Value) js.Value
}

// preds are utils.js's predicates, by name.
func (u *utils) preds() map[string]utilsPred {
	bv := u.bool
	return map[string]utilsPred{
		"isDestroyed": {1, func(t, c, a, _ js.Value) js.Value { return u.isDestroyedOf(t, c, a) }},
		"isDisturbed": {1, func(t, c, a, _ js.Value) js.Value { return bv(u.isDisturbedOf(t, c, a)) }},
		"isErrored":   {1, func(t, c, a, _ js.Value) js.Value { return bv(u.isErroredOf(t, c, a)) }},
		"isReadable":  {1, func(t, c, a, _ js.Value) js.Value { return u.isReadableOf(t, c, a) }},
		"isClosed":    {1, func(t, c, a, _ js.Value) js.Value { return u.isClosedOf(t, c, a) }},
		"isDuplexNodeStream": {1, func(t, c, a, _ js.Value) js.Value {
			return bv(u.isDuplexNodeStreamOf(t, c, a))
		}},
		"isFinished": {2, func(t, c, a, b js.Value) js.Value { return u.isFinishedOf(t, c, a, b) }},
		"isIterable": {2, func(t, c, a, b js.Value) js.Value { return bv(u.isIterableOf(t, c, a, b)) }},
		"isReadableNodeStream": {1, func(t, c, a, b js.Value) js.Value {
			return bv(u.isReadableNodeStreamOf(t, c, a, b.ToBoolean()))
		}},
		"isReadableStream":   {1, func(t, c, a, _ js.Value) js.Value { return bv(u.isReadableStreamOf(t, c, a)) }},
		"isReadableEnded":    {1, func(t, c, a, _ js.Value) js.Value { return u.isReadableEndedOf(t, c, a) }},
		"isReadableFinished": {2, func(t, c, a, b js.Value) js.Value { return u.isReadableFinishedOf(t, c, a, b) }},
		"isReadableErrored": {1, func(t, c, a, _ js.Value) js.Value {
			return u.erroredOf(u.sites.readableErrored[:], t, c, a, "readableErrored", "_readableState")
		}},
		"isNodeStream": {1, func(t, c, a, _ js.Value) js.Value { return u.isNodeStreamOf(t, c, a) }},
		"isWebStream":  {1, func(t, c, a, _ js.Value) js.Value { return bv(u.isWebStreamOf(t, c, a)) }},
		"isWritable":   {1, func(t, c, a, _ js.Value) js.Value { return u.isWritableOf(t, c, a) }},
		"isWritableNodeStream": {1, func(t, c, a, _ js.Value) js.Value {
			return bv(u.isWritableNodeStreamOf(t, c, a))
		}},
		"isWritableStream":   {1, func(t, c, a, _ js.Value) js.Value { return bv(u.isWritableStreamOf(t, c, a)) }},
		"isWritableEnded":    {1, func(t, c, a, _ js.Value) js.Value { return u.isWritableEndedOf(t, c, a) }},
		"isWritableFinished": {2, func(t, c, a, b js.Value) js.Value { return u.isWritableFinishedOf(t, c, a, b) }},
		"isWritableErrored": {1, func(t, c, a, _ js.Value) js.Value {
			return u.erroredOf(u.sites.writableErrored[:], t, c, a, "writableErrored", "_writableState")
		}},
		"isServerRequest":   {1, func(t, c, a, _ js.Value) js.Value { return bv(u.isServerRequestOf(t, c, a)) }},
		"isServerResponse":  {1, func(t, c, a, _ js.Value) js.Value { return bv(u.isServerResponseOf(t, c, a)) }},
		"willEmitClose":     {1, func(t, c, a, _ js.Value) js.Value { return u.willEmitCloseOf(t, c, a) }},
		"isTransformStream": {1, func(t, c, a, _ js.Value) js.Value { return bv(u.isTransformStreamOf(t, c, a)) }},
	}
}

// utilsExports are utils.js's exports in its order, but for the bit constants after them.
var utilsExports = []string{"kOnConstructed", "isDestroyed", "kIsDestroyed", "isDisturbed", "kIsDisturbed",
	"isErrored", "kIsErrored", "isReadable", "kIsReadable", "kIsClosedPromise", "kControllerErrorFunction",
	"kIsWritable", "isClosed", "isDuplexNodeStream", "isFinished", "isIterable", "isReadableNodeStream",
	"isReadableStream", "isReadableEnded", "isReadableFinished", "isReadableErrored", "isNodeStream",
	"isWebStream", "isWritable", "isWritableNodeStream", "isWritableStream", "isWritableEnded",
	"isWritableFinished", "isWritableErrored", "isServerRequest", "isServerResponse", "willEmitClose",
	"isTransformStream", "kState"}

func loadUtils(r *js.Runtime, module js.Value) error {
	u, err := utilsOf(r)
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	preds := u.preds()
	for _, name := range utilsExports {
		p, ok := preds[name]
		if !ok {
			if err := exports.Set(name, u.symbol(name)); err != nil {
				return err
			}
			continue
		}
		var self js.Value
		fn, err := goutil.ScopedFunction(r, name, p.length, u.wrap(func(c js.FunctionCall) js.Value {
			return p.fn(c.This, self, c.Argument(0), c.Argument(1))
		}))
		if err != nil {
			return err
		}
		self = fn.Keep()
		if err := exports.Set(name, fn); err != nil {
			return err
		}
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
