package tls

import (
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// node 23.11.1's lib/internal/js_stream_socket.js in Go: JSStreamSocket, a net.Socket whose handle is
// a JSStream over a JS duplex stream, the stream's reads and writes the handle's, so a TLS session
// can sit on any stream. Each function runs in the frame node's has. A closure of node's carries its
// scope as its data: an object no script sees, with what the closure reads of it.

const jsStreamSocketScript = "node:internal/js_stream_socket"

func init() { builtin.RegisterInternal("internal/js_stream_socket", loadJSStreamSocket) }

const superNotCalled = "Must call super constructor in derived class before accessing 'this' or returning from derived constructor"

// jsStreamSocketState is js_stream_socket's: what it requires, its symbols, and the functions it made.
type jsStreamSocketState struct {
	f     *goutil.Frames
	debug *builtin.Debug

	setImmediate, assert, socket, jsStream, uv, ownerSymbol js.Value
	kCurrentWrite, kCurrentShutdown, kPendingShutdown       js.Value
	kPendingClose                                           js.Value
	class                                                   js.Value
	// the module's functions that each handle gets
	isClosingFn, onReadStart, onReadStop, onShutdown, onWrite js.Value
	// the class's methods
	isClosing, readStart, readStop, doShutdown, finishShutdown js.Value
	doWrite, finishWrite, doClose                              js.Value
	// the accessor of kBoundSession's key
	boundKey, getSession, setSession js.Value
	getName, setName                 string

	closeT, errorT, dataT, endT, closedT    *js.FunctionTemplate
	tickT, endedT, doneT, writtenT, cancelT *js.FunctionTemplate
}

func loadJSStreamSocket(r *js.Runtime, module js.Value) error {
	l, err := libOf(r)
	if err != nil {
		return err
	}
	j := &jsStreamSocketState{f: goutil.NewFrames(r, jsStreamSocketScript)}
	l.jss = j
	timers, err := builtin.Require(r, "timers")
	if err != nil {
		return err
	}
	v, err := l.get(timers, "setImmediate")
	if err := keep(&j.setImmediate, v, err); err != nil {
		return err
	}
	v, err = builtin.Require(r, "internal/assert")
	if err := keep(&j.assert, v, err); err != nil {
		return err
	}
	if err := l.requireKept(&j.socket, "net", "Socket"); err != nil {
		return err
	}
	jsStream, err := builtin.Binding(r, "js_stream")
	if err != nil {
		return err
	}
	v, err = l.get(jsStream, "JSStream")
	if err := keep(&j.jsStream, v, err); err != nil {
		return err
	}
	v, err = builtin.Binding(r, "uv")
	if err := keep(&j.uv, v, err); err != nil {
		return err
	}
	if _, err := builtin.Require(r, "internal/util/debuglog"); err != nil {
		return err
	}
	j.debug = builtin.Debuglog(r, "stream_socket")
	hooks, err := builtin.Require(r, "internal/async_hooks")
	if err != nil {
		return err
	}
	v, err = l.path(hooks, "symbols", "owner_symbol")
	if err := keep(&j.ownerSymbol, v, err); err != nil {
		return err
	}
	if _, err := builtin.Require(r, "internal/errors"); err != nil {
		return err
	}
	commons, err := builtin.Require(r, "internal/stream_base_commons")
	if err != nil {
		return err
	}
	bound, err := l.get(commons, "kBoundSession")
	if err != nil {
		return err
	}
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{
		{&j.kCurrentWrite, "kCurrentWriteRequest"}, {&j.kCurrentShutdown, "kCurrentShutdownRequest"},
		{&j.kPendingShutdown, "kPendingShutdownRequest"}, {&j.kPendingClose, "kPendingClose"},
	} {
		v, err := r.NewSymbol(s.desc)
		if err := keep(s.dst, v, err); err != nil {
			return err
		}
	}
	for _, f := range []struct {
		dst           *js.Value
		name, method  string
		line, keyCol  int
		callCol, argc int
	}{
		{&j.isClosingFn, "isClosing", "isClosing", 27, 35, 50, 0},
		{&j.onReadStart, "onreadstart", "readStart", 29, 37, 52, 0},
		{&j.onReadStop, "onreadstop", "readStop", 31, 36, 51, 0},
		{&j.onShutdown, "onshutdown", "doShutdown", 33, 39, 54, 1},
		{&j.onWrite, "onwrite", "doWrite", 35, 42, 57, 2},
	} {
		v, err := l.fn(f.name, f.argc, l.jssToOwner(f.dst, f.name, f.method, f.line, f.keyCol, f.callCol, f.argc))
		if err := keep(f.dst, v, err); err != nil {
			return err
		}
	}
	if err := l.defineJSStreamSocket(bound); err != nil {
		return err
	}
	return module.Set("exports", j.class)
}

// defineJSStreamSocket makes the class JSStreamSocket extends Socket, its accessor keyed by bound,
// kBoundSession as stream_base_commons exports it.
func (l *tlsLib) defineJSStreamSocket(bound js.Value) error {
	r, j := l.r, l.jss
	class, err := goutil.Subclass(r, "JSStreamSocket", 1, j.socket, r.NewLentFunction, l.jssCtor)
	if err := keep(&j.class, class, err); err != nil {
		return err
	}
	streamWrap, err := r.NewScopedMethod("get StreamWrap", 0, func(js.FunctionCall) (js.Value, error) {
		return j.class, nil
	})
	if err != nil {
		return err
	}
	if err := class.DefineAccessorProperty("StreamWrap", streamWrap, js.Value{}, false, true); err != nil {
		return err
	}
	proto, err := class.Get("prototype")
	if err != nil {
		return err
	}
	for _, m := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&j.isClosing, "isClosing", 0, l.jssIsClosing},
		{&j.readStart, "readStart", 0, l.jssReadStart},
		{&j.readStop, "readStop", 0, l.jssReadStop},
		{&j.doShutdown, "doShutdown", 1, l.jssDoShutdown},
		{&j.finishShutdown, "finishShutdown", 2, l.jssFinishShutdown},
		{&j.doWrite, "doWrite", 2, l.jssDoWrite},
		{&j.finishWrite, "finishWrite", 2, l.jssFinishWrite},
		{&j.doClose, "doClose", 1, l.jssDoClose},
	} {
		if err := l.classMethod(proto, m.dst, m.name, m.length, m.fn); err != nil {
			return err
		}
	}
	// node 23's stream_base_commons exports no kBoundSession, so the key is the string "undefined".
	key, name := bound, ""
	if key.IsSymbol() {
		name = "[" + strings.TrimSuffix(strings.TrimPrefix(key.String(), "Symbol("), ")") + "]"
	} else {
		if name, err = key.ToString(); err != nil {
			return err
		}
		key = l.str(name)
	}
	j.boundKey = key.Keep()
	j.getName, j.setName = "get "+name, "set "+name
	get, err := r.NewScopedMethod(j.getName, 0, l.jssGetSession)
	if err := keep(&j.getSession, get, err); err != nil {
		return err
	}
	set, err := r.NewScopedMethod(j.setName, 1, l.jssSetSession)
	if err := keep(&j.setSession, set, err); err != nil {
		return err
	}
	return proto.DefineAccessorProperty(key, get, set, false, true)
}

// jssToOwner is the module's function name, `return this[owner_symbol].method(...)` of its first argc
// arguments, which the handle calls.
func (l *tlsLib) jssToOwner(self *js.Value, name, method string, line, keyCol, callCol, argc int) js.Func {
	expr := "this[owner_symbol]." + method
	return func(c js.FunctionCall) (out js.Value, err error) {
		j := l.jss
		return out, j.f.Method(name, line, keyCol, c.This, *self, func() error {
			owner, err := goutil.Get(l.r, c.This, j.ownerSymbol)
			if err != nil {
				return err
			}
			args := make([]js.Value, argc)
			for i := range args {
				args[i] = c.Argument(i)
			}
			j.f.At(name, line, callCol)
			out, err = l.invoke(owner, method, expr, args...)
			return err
		})
	}
}

// jssScope is a closure's scope object, keys and values in pairs.
func (l *tlsLib) jssScope(kv ...any) (js.Value, error) {
	o, err := l.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for i := 0; i < len(kv); i += 2 {
		if err := l.define(o, kv[i].(string), kv[i+1].(js.Value)); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// jssThis is the constructor's this in one of its arrow functions: a ReferenceError until super
// returns.
func (l *tlsLib) jssThis(scope js.Value) (js.Value, error) {
	self, err := l.get(scope, "self")
	if err != nil || !self.IsUndefined() {
		return self, err
	}
	return js.Value{}, nerrors.Throw(l.r.NewError("ReferenceError", superNotCalled))
}

// jssCtor is JSStreamSocket's constructor(stream): a JSStream whose callbacks are the socket's,
// listeners on stream that feed it, and the Socket over it, reading.
func (l *tlsLib) jssCtor(c js.FunctionCall) (this js.Value, err error) {
	r, j := l.r, l.jss
	stream := c.Argument(0)
	const name = "JSStreamSocket"
	at := func(line, col int) { j.f.ConstructAt(name, line, col) }
	return this, j.f.Construct(name, 51, 20, js.Value{}, func() error {
		handle, err := r.Construct(j.jsStream, j.jsStream)
		if err != nil {
			return err
		}
		scope, err := l.jssScope("self", js.Value{}, "stream", stream)
		if err != nil {
			return err
		}
		closeFn, err := l.closure(&j.closeT, "", 1, l.jssHandleClose, scope)
		if err != nil {
			return err
		}
		for _, p := range []struct {
			key string
			v   js.Value
		}{
			{"close", closeFn}, {"isClosing", j.isClosingFn}, {"onreadstart", j.onReadStart},
			{"onreadstop", j.onReadStop}, {"onshutdown", j.onShutdown}, {"onwrite", j.onWrite},
		} {
			if err := l.set(handle, p.key, p.v); err != nil {
				return err
			}
		}
		at(64, 12)
		if _, err := l.invoke(stream, "pause", "stream.pause"); err != nil {
			return err
		}
		onError, err := l.closure(&j.errorT, "", 1, l.jssOnStreamError, scope)
		if err != nil {
			return err
		}
		at(65, 12)
		if _, err := l.invoke(stream, "on", "stream.on", l.key("error"), onError); err != nil {
			return err
		}
		ondata, err := l.closure(&j.dataT, "ondata", 1, l.jssOnData, scope)
		if err != nil {
			return err
		}
		if err := l.define(scope, "ondata", ondata); err != nil {
			return err
		}
		at(81, 12)
		if _, err := l.invoke(stream, "on", "stream.on", l.key("data"), ondata); err != nil {
			return err
		}
		for _, o := range []struct {
			t     **js.FunctionTemplate
			fn    js.Func
			event string
			line  int
		}{{&j.endT, l.jssOnStreamEnd, "end", 82}, {&j.closedT, l.jssOnStreamClose, "close", 88}} {
			f, err := l.closure(o.t, "", 0, o.fn, scope)
			if err != nil {
				return err
			}
			at(o.line, 12)
			if _, err := l.invoke(stream, "once", "stream.once", l.key(o.event), f); err != nil {
				return err
			}
		}
		opts, err := l.jssScope("handle", handle, "manualStart", r.Bool(true))
		if err != nil {
			return err
		}
		at(94, 5)
		if this, err = r.Construct(j.socket, c.NewTarget, opts); err != nil {
			return err
		}
		if err := l.define(scope, "self", this); err != nil {
			return err
		}
		at(95, 17)
		if err := l.set(this, "stream", stream); err != nil {
			return err
		}
		for i, s := range []struct {
			key, v js.Value
			col    int
		}{
			{j.kCurrentWrite, l.null, 32}, {j.kCurrentShutdown, l.null, 35},
			{j.kPendingShutdown, l.null, 35}, {j.kPendingClose, r.Bool(false), 25},
		} {
			at(96+i, s.col)
			if err := goutil.Set(r, this, s.key, s.v); err != nil {
				return err
			}
		}
		for i, key := range []string{"readable", "writable"} {
			at(100+i, 28)
			v, err := l.get(stream, key)
			if err != nil {
				return err
			}
			at(100+i, 19)
			if err := l.set(this, key, v); err != nil {
				return err
			}
		}
		at(104, 10)
		_, err = l.invoke(this, "read", "this.read", l.num(0))
		return err
	})
}

// jssHandleClose is the handle's close, (cb) => { debug('close'); this.doClose(cb); }.
func (l *tlsLib) jssHandleClose(c js.FunctionCall) (js.Value, error) {
	j, cb := l.jss, c.Argument(0)
	const name = "JSStreamSocket.handle.close"
	return js.Value{}, j.f.Method(name, 53, 7, c.This, js.Value{}, func() error {
		if j.debug.On() {
			if err := j.debug.Log(l.key("close")); err != nil {
				return err
			}
		}
		j.f.At(name, 54, 7)
		self, err := l.jssThis(c.Data)
		if err != nil {
			return err
		}
		j.f.At(name, 54, 12)
		_, err = l.invoke(self, "doClose", "this.doClose", cb)
		return err
	})
}

// jssOnStreamError is the stream's 'error' listener, (err) => this.emit('error', err).
func (l *tlsLib) jssOnStreamError(c js.FunctionCall) (out js.Value, err error) {
	j := l.jss
	return out, j.f.Method("", 65, 38, c.This, js.Value{}, func() error {
		self, err := l.jssThis(c.Data)
		if err != nil {
			return err
		}
		out, err = l.invoke(self, "emit", "this.emit", l.key("error"), c.Argument(0))
		return err
	})
}

// jssOnData is the stream's 'data' listener, ondata(chunk): a chunk for the handle to read, or, for a
// string or an object-mode stream, the end of the listener and the socket's ERR_STREAM_WRAP.
func (l *tlsLib) jssOnData(c js.FunctionCall) (js.Value, error) {
	r, j, scope, chunk := l.r, l.jss, c.Data, c.Argument(0)
	const name = "ondata"
	return js.Value{}, j.f.Method(name, 68, 18, c.This, js.Value{}, func() error {
		stream, err := l.get(scope, "stream")
		if err != nil {
			return err
		}
		wrap := chunk.IsString()
		if !wrap {
			objectMode, err := l.get(stream, "readableObjectMode")
			if err != nil {
				return err
			}
			wrap = objectMode.StrictEquals(r.Bool(true))
		}
		if wrap {
			j.f.At(name, 70, 16)
			if _, err := l.invoke(stream, "pause", "stream.pause"); err != nil {
				return err
			}
			ondata, err := l.get(scope, "ondata")
			if err != nil {
				return err
			}
			j.f.At(name, 71, 16)
			if _, err := l.invoke(stream, "removeListener", "stream.removeListener", l.key("data"), ondata); err != nil {
				return err
			}
			j.f.At(name, 73, 9)
			self, err := l.jssThis(scope)
			if err != nil {
				return err
			}
			j.f.At(name, 73, 14)
			emit, err := l.get(self, "emit")
			if err != nil {
				return err
			}
			j.f.At(name, 73, 28)
			e, err := nerrors.New(r, "", "ERR_STREAM_WRAP")
			if err != nil {
				return err
			}
			j.f.At(name, 73, 14)
			_, err = l.call(emit, self, "this.emit", l.key("error"), e)
			return err
		}
		j.f.At(name, 77, 27)
		n, err := l.get(chunk, "length")
		if err != nil {
			return err
		}
		if j.debug.On() {
			j.f.At(name, 77, 7)
			if err := j.debug.Log(l.key("data"), n); err != nil {
				return err
			}
		}
		j.f.At(name, 78, 7)
		self, err := l.jssThis(scope)
		if err != nil {
			return err
		}
		j.f.At(name, 78, 16)
		handle, err := l.get(self, "_handle")
		if err != nil || !handle.ToBoolean() {
			return err
		}
		j.f.At(name, 79, 14)
		if handle, err = l.get(self, "_handle"); err != nil {
			return err
		}
		j.f.At(name, 79, 22)
		_, err = l.invoke(handle, "readBuffer", "this._handle.readBuffer", chunk)
		return err
	})
}

// jssOnStreamEnd is the stream's 'end' listener: the handle's EOF.
func (l *tlsLib) jssOnStreamEnd(c js.FunctionCall) (js.Value, error) {
	j := l.jss
	return js.Value{}, j.f.Method("", 83, 7, c.This, js.Value{}, func() error {
		if j.debug.On() {
			if err := j.debug.Log(l.key("end")); err != nil {
				return err
			}
		}
		j.f.At("", 84, 7)
		self, err := l.jssThis(c.Data)
		if err != nil {
			return err
		}
		j.f.At("", 84, 16)
		handle, err := l.get(self, "_handle")
		if err != nil || !handle.ToBoolean() {
			return err
		}
		j.f.At("", 85, 14)
		if handle, err = l.get(self, "_handle"); err != nil {
			return err
		}
		j.f.At("", 85, 22)
		_, err = l.invoke(handle, "emitEOF", "this._handle.emitEOF")
		return err
	})
}

// jssOnStreamClose is the stream's 'close' listener: the socket destroyed.
func (l *tlsLib) jssOnStreamClose(c js.FunctionCall) (js.Value, error) {
	j := l.jss
	return js.Value{}, j.f.Method("", 91, 7, c.This, js.Value{}, func() error {
		self, err := l.jssThis(c.Data)
		if err != nil {
			return err
		}
		j.f.At("", 91, 12)
		_, err = l.invoke(self, "destroy", "this.destroy")
		return err
	})
}

// jssAssert is internal/assert's assert at line:col of the running function name, called only when
// ok is false: node asserts comparisons that hold unless the socket's state is broken.
func (l *tlsLib) jssAssert(name string, line, col int, ok bool) error {
	if ok {
		return nil
	}
	l.jss.f.At(name, line, col)
	_, err := l.call(l.jss.assert, js.Value{}, "assert", l.r.Bool(false))
	return err
}

// jssStreamCall is this.stream.method() of the running function name at line, the stream read at
// column 10.
func (l *tlsLib) jssStreamCall(this js.Value, name string, line int, method string) error {
	j := l.jss
	j.f.At(name, line, 10)
	stream, err := l.get(this, "stream")
	if err != nil {
		return err
	}
	j.f.At(name, line, 17)
	_, err = l.invoke(stream, method, "this.stream."+method)
	return err
}

// jssIsClosing is JSStreamSocket.prototype.isClosing(): whether the socket is not both readable and
// writable.
func (l *tlsLib) jssIsClosing(c js.FunctionCall) (out js.Value, err error) {
	j, this := l.jss, c.This
	return out, j.f.Method("isClosing", 114, 18, this, j.isClosing, func() error {
		readable, err := l.get(this, "readable")
		if err != nil {
			return err
		}
		if !readable.ToBoolean() {
			out = l.r.Bool(true)
			return nil
		}
		j.f.At("isClosing", 114, 36)
		writable, err := l.get(this, "writable")
		out = l.r.Bool(!writable.ToBoolean())
		return err
	})
}

// jssReadStart is JSStreamSocket.prototype.readStart(): the stream resumed.
func (l *tlsLib) jssReadStart(c js.FunctionCall) (out js.Value, err error) {
	j := l.jss
	return out, j.f.Method("readStart", 118, 10, c.This, j.readStart, func() error {
		out = l.num(0)
		return l.jssStreamCall(c.This, "readStart", 118, "resume")
	})
}

// jssReadStop is JSStreamSocket.prototype.readStop(): the stream paused.
func (l *tlsLib) jssReadStop(c js.FunctionCall) (out js.Value, err error) {
	j := l.jss
	return out, j.f.Method("readStop", 123, 10, c.This, j.readStop, func() error {
		out = l.num(0)
		return l.jssStreamCall(c.This, "readStop", 123, "pause")
	})
}

// jssDoShutdown is JSStreamSocket.prototype.doShutdown(req): the stream ended on the next tick and req
// finished when it has, or, while a write is out, req kept for when it is done.
func (l *tlsLib) jssDoShutdown(c js.FunctionCall) (out js.Value, err error) {
	r, j, this, req := l.r, l.jss, c.This, c.Argument(0)
	const name = "doShutdown"
	return out, j.f.Method(name, 137, 13, this, j.doShutdown, func() error {
		out = l.num(0)
		current, err := goutil.Get(r, this, j.kCurrentWrite)
		if err != nil {
			return err
		}
		if !current.IsNull() {
			j.f.At(name, 138, 37)
			return goutil.Set(r, this, j.kPendingShutdown, req)
		}
		for _, a := range []struct {
			key  js.Value
			line int
		}{{j.kCurrentWrite, 142}, {j.kCurrentShutdown, 143}} {
			j.f.At(name, a.line, 16)
			v, err := goutil.Get(r, this, a.key)
			if err != nil {
				return err
			}
			if err := l.jssAssert(name, a.line, 5, v.IsNull()); err != nil {
				return err
			}
		}
		j.f.At(name, 144, 35)
		if err := goutil.Set(r, this, j.kCurrentShutdown, req); err != nil {
			return err
		}
		j.f.At(name, 146, 13)
		closing, err := goutil.Get(r, this, j.kPendingClose)
		if err != nil || closing.ToBoolean() {
			return err
		}
		j.f.At(name, 152, 25)
		handle, err := l.get(this, "_handle")
		if err != nil {
			return err
		}
		if err := l.jssAssert(name, 153, 5, !handle.IsNull()); err != nil {
			return err
		}
		scope, err := l.jssScope("self", this, "handle", handle)
		if err != nil {
			return err
		}
		tick, err := l.closure(&j.tickT, "", 0, l.jssShutdownTick, scope)
		if err != nil {
			return err
		}
		j.f.At(name, 155, 13)
		_, err = l.invoke(l.process, "nextTick", "process.nextTick", tick)
		return err
	})
}

// jssShutdownTick is doShutdown's next tick: the stream ended.
func (l *tlsLib) jssShutdownTick(c js.FunctionCall) (js.Value, error) {
	j, scope := l.jss, c.Data
	return js.Value{}, j.f.Method("", 157, 12, c.This, js.Value{}, func() error {
		self, err := l.get(scope, "self")
		if err != nil {
			return err
		}
		stream, err := l.get(self, "stream")
		if err != nil {
			return err
		}
		ended, err := l.closure(&j.endedT, "", 0, l.jssShutdownEnded, scope)
		if err != nil {
			return err
		}
		j.f.At("", 157, 19)
		_, err = l.invoke(stream, "end", "this.stream.end", ended)
		return err
	})
}

// jssShutdownEnded is the stream's end callback: the shutdown finished.
func (l *tlsLib) jssShutdownEnded(c js.FunctionCall) (js.Value, error) {
	j, scope := l.jss, c.Data
	return js.Value{}, j.f.Method("", 158, 14, c.This, js.Value{}, func() error {
		self, err := l.get(scope, "self")
		if err != nil {
			return err
		}
		handle, err := l.get(scope, "handle")
		if err != nil {
			return err
		}
		_, err = l.invoke(self, "finishShutdown", "this.finishShutdown", handle, l.num(0))
		return err
	})
}

// finishSites are the lines of finishShutdown's or finishWrite's reads of the current request and
// its call of the handle, and the column of the request's clearing.
type finishSites struct {
	check, read, clear, call, clearCol int
}

// jssFinishRequest is the body of finishShutdown or finishWrite(handle, errCode), the method name:
// the current request of key, unless already cancelled, finished on handle. It reports whether there
// was one.
func (l *tlsLib) jssFinishRequest(c js.FunctionCall, key js.Value, name string, s finishSites) (bool, error) {
	r, j, this := l.r, l.jss, c.This
	current, err := goutil.Get(r, this, key)
	if err != nil || current.IsNull() {
		return false, err
	}
	j.f.At(name, s.read, 21)
	req, err := goutil.Get(r, this, key)
	if err != nil {
		return false, err
	}
	j.f.At(name, s.clear, s.clearCol)
	if err := goutil.Set(r, this, key, l.null); err != nil {
		return false, err
	}
	j.f.At(name, s.call, 12)
	_, err = l.invoke(c.Argument(0), name, "handle."+name, req, c.Argument(1))
	return err == nil, err
}

// jssFinishShutdown is JSStreamSocket.prototype.finishShutdown(handle, errCode).
func (l *tlsLib) jssFinishShutdown(c js.FunctionCall) (js.Value, error) {
	j := l.jss
	const name = "finishShutdown"
	return js.Value{}, j.f.Method(name, 167, 13, c.This, j.finishShutdown, func() error {
		_, err := l.jssFinishRequest(c, j.kCurrentShutdown, name, finishSites{167, 169, 170, 171, 35})
		return err
	})
}

// jssFinishWrite is JSStreamSocket.prototype.finishWrite(handle, errCode): the write finished, then a
// shutdown that waited for it.
func (l *tlsLib) jssFinishWrite(c js.FunctionCall) (js.Value, error) {
	r, j, this := l.r, l.jss, c.This
	const name = "finishWrite"
	return js.Value{}, j.f.Method(name, 229, 13, this, j.finishWrite, func() error {
		finished, err := l.jssFinishRequest(c, j.kCurrentWrite, name, finishSites{229, 231, 232, 234, 32})
		if err != nil || !finished {
			return err
		}
		j.f.At(name, 235, 13)
		pending, err := goutil.Get(r, this, j.kPendingShutdown)
		if err != nil || !pending.ToBoolean() {
			return err
		}
		j.f.At(name, 236, 23)
		req, err := goutil.Get(r, this, j.kPendingShutdown)
		if err != nil {
			return err
		}
		j.f.At(name, 237, 37)
		if err := goutil.Set(r, this, j.kPendingShutdown, l.null); err != nil {
			return err
		}
		j.f.At(name, 238, 12)
		_, err = l.invoke(this, "doShutdown", "this.doShutdown", req)
		return err
	})
}

// jssDoWrite is JSStreamSocket.prototype.doWrite(req, bufs): each buffer written to the stream,
// corked, and req finished once the stream has written them all, or at its first error.
func (l *tlsLib) jssDoWrite(c js.FunctionCall) (out js.Value, err error) {
	r, j, this := l.r, l.jss, c.This
	req, bufs := c.Argument(0), c.Argument(1)
	const name = "doWrite"
	return out, j.f.Method(name, 175, 16, this, j.doWrite, func() error {
		out = l.num(0)
		for _, a := range []struct {
			key  js.Value
			line int
		}{{j.kCurrentWrite, 175}, {j.kCurrentShutdown, 176}} {
			j.f.At(name, a.line, 16)
			v, err := goutil.Get(r, this, a.key)
			if err != nil {
				return err
			}
			if err := l.jssAssert(name, a.line, 5, v.IsNull()); err != nil {
				return err
			}
		}
		j.f.At(name, 178, 13)
		closing, err := goutil.Get(r, this, j.kPendingClose)
		if err != nil {
			return err
		}
		if closing.ToBoolean() {
			j.f.At(name, 181, 34)
			return goutil.Set(r, this, j.kCurrentWrite, req)
		}
		j.f.At(name, 183, 21)
		handle, err := l.get(this, "_handle")
		if err != nil || handle.IsNull() {
			return err
		}
		j.f.At(name, 189, 25)
		if handle, err = l.get(this, "_handle"); err != nil {
			return err
		}
		j.f.At(name, 193, 24)
		pending, err := l.get(bufs, "length")
		if err != nil {
			return err
		}
		scope, err := l.jssScope("self", this, "handle", handle, "pending", pending)
		if err != nil {
			return err
		}
		done, err := l.fnClosure(&j.doneT, "done", 1, l.jssWriteDone, scope)
		if err != nil {
			return err
		}
		if err := l.jssStreamCall(this, name, 195, "cork"); err != nil {
			return err
		}
		for i := 0; ; i++ {
			j.f.At(name, 198, 30)
			n, err := l.get(bufs, "length")
			if err != nil {
				return err
			}
			more, err := r.LessThan(l.num(float64(i)), n)
			if err != nil {
				return err
			}
			if !more {
				break
			}
			j.f.At(name, 199, 12)
			stream, err := l.get(this, "stream")
			if err != nil {
				return err
			}
			j.f.At(name, 199, 19)
			write, err := l.get(stream, "write")
			if err != nil {
				return err
			}
			j.f.At(name, 199, 29)
			buf, err := goutil.Get(r, bufs, l.num(float64(i)))
			if err != nil {
				return err
			}
			j.f.At(name, 199, 19)
			if _, err := l.call(write, stream, "this.stream.write", buf, done); err != nil {
				return err
			}
		}
		if err := l.jssStreamCall(this, name, 200, "uncork"); err != nil {
			return err
		}
		j.f.At(name, 203, 32)
		return goutil.Set(r, this, j.kCurrentWrite, req)
	})
}

// jssWriteDone is doWrite's done(err), each write's callback: once all are done, or at an error, the
// write finished on an immediate with the error's uv code, UV_EPIPE when it has none.
func (l *tlsLib) jssWriteDone(c js.FunctionCall) (js.Value, error) {
	r, j, scope, e := l.r, l.jss, c.Data, c.Argument(0)
	const name = "done"
	return js.Value{}, j.f.Method(name, 206, 19, c.This, js.Value{}, func() error {
		if !e.ToBoolean() {
			pending, err := l.get(scope, "pending")
			if err != nil {
				return err
			}
			n, err := r.ToNumeric(pending)
			if err != nil {
				return err
			}
			if !n.IsNumber() {
				// A BigInt count, which --pending never makes 0.
				return l.define(scope, "pending", n)
			}
			f, err := n.ToNumber()
			if err != nil {
				return err
			}
			if err := l.define(scope, "pending", l.num(f-1)); err != nil || f-1 != 0 {
				return err
			}
		}
		if err := l.define(scope, "pending", l.num(0)); err != nil {
			return err
		}
		errCode := l.num(0)
		if e.ToBoolean() {
			j.f.At(name, 214, 32)
			code, err := l.get(e, "code")
			if err != nil {
				return err
			}
			s, err := code.ToString()
			if err != nil {
				return err
			}
			j.f.At(name, 214, 21)
			if errCode, err = goutil.Get(r, j.uv, l.str("UV_"+s)); err != nil {
				return err
			}
			if !errCode.ToBoolean() {
				j.f.At(name, 214, 46)
				if errCode, err = l.get(j.uv, "UV_EPIPE"); err != nil {
					return err
				}
			}
		}
		self, err := l.get(scope, "self")
		if err != nil {
			return err
		}
		handle, err := l.get(scope, "handle")
		if err != nil {
			return err
		}
		written, err := l.jssScope("self", self, "handle", handle, "errCode", errCode)
		if err != nil {
			return err
		}
		f, err := l.closure(&j.writtenT, "", 0, l.jssWritten, written)
		if err != nil {
			return err
		}
		j.f.At(name, 218, 7)
		_, err = l.call(j.setImmediate, js.Value{}, "setImmediate", f)
		return err
	})
}

// jssWritten is done's immediate: the write finished with its code.
func (l *tlsLib) jssWritten(c js.FunctionCall) (js.Value, error) {
	j, scope := l.jss, c.Data
	return js.Value{}, j.f.Method("", 219, 14, c.This, js.Value{}, func() error {
		var v [3]js.Value
		for i, k := range []string{"self", "handle", "errCode"} {
			var err error
			if v[i], err = l.get(scope, k); err != nil {
				return err
			}
		}
		_, err := l.invoke(v[0], "finishWrite", "self.finishWrite", v[1], v[2])
		return err
	})
}

// jssDoClose is JSStreamSocket.prototype.doClose(cb): the stream destroyed, and on an immediate the
// write and the shutdown still out cancelled and cb called.
func (l *tlsLib) jssDoClose(c js.FunctionCall) (js.Value, error) {
	r, j, this, cb := l.r, l.jss, c.This, c.Argument(0)
	const name = "doClose"
	return js.Value{}, j.f.Method(name, 243, 25, this, j.doClose, func() error {
		if err := goutil.Set(r, this, j.kPendingClose, r.Bool(true)); err != nil {
			return err
		}
		j.f.At(name, 245, 25)
		handle, err := l.get(this, "_handle")
		if err != nil {
			return err
		}
		if err := l.jssStreamCall(this, name, 253, "destroy"); err != nil {
			return err
		}
		scope, err := l.jssScope("self", this, "handle", handle, "cb", cb)
		if err != nil {
			return err
		}
		f, err := l.closure(&j.cancelT, "", 0, l.jssCloseImmediate, scope)
		if err != nil {
			return err
		}
		j.f.At(name, 255, 5)
		_, err = l.call(j.setImmediate, js.Value{}, "setImmediate", f)
		return err
	})
}

// jssCloseImmediate is doClose's immediate: what is out cancelled with UV_ECANCELED, then cb.
func (l *tlsLib) jssCloseImmediate(c js.FunctionCall) (js.Value, error) {
	r, j, scope := l.r, l.jss, c.Data
	return js.Value{}, j.f.Method("", 257, 19, c.This, js.Value{}, func() error {
		var v [3]js.Value
		for i, k := range []string{"self", "handle", "cb"} {
			var err error
			if v[i], err = l.get(scope, k); err != nil {
				return err
			}
		}
		self, handle, cb := v[0], v[1], v[2]
		current, err := l.get(self, "_handle")
		if err != nil {
			return err
		}
		if err := l.jssAssert("", 257, 7, current.IsNull()); err != nil {
			return err
		}
		for i, m := range []string{"finishWrite", "finishShutdown"} {
			j.f.At("", 259+i, 35+3*i)
			code, err := l.get(j.uv, "UV_ECANCELED")
			if err != nil {
				return err
			}
			j.f.At("", 259+i, 12)
			if _, err := l.invoke(self, m, "this."+m, handle, code); err != nil {
				return err
			}
		}
		j.f.At("", 262, 27)
		if err := goutil.Set(r, self, j.kPendingClose, r.Bool(false)); err != nil {
			return err
		}
		j.f.At("", 264, 7)
		_, err = l.call(cb, js.Value{}, "cb")
		return err
	})
}

// jssGetSession is the getter of kBoundSession's key: the stream's.
func (l *tlsLib) jssGetSession(c js.FunctionCall) (out js.Value, err error) {
	j, this := l.jss, c.This
	return out, j.f.Method(j.getName, 269, 17, this, j.getSession, func() error {
		stream, err := l.get(this, "stream")
		if err != nil {
			return err
		}
		j.f.At(j.getName, 269, 23)
		out, err = goutil.Get(l.r, stream, j.boundKey)
		return err
	})
}

// jssSetSession is the setter of kBoundSession's key: the stream's set.
func (l *tlsLib) jssSetSession(c js.FunctionCall) (js.Value, error) {
	j, this := l.jss, c.This
	return js.Value{}, j.f.Method(j.setName, 273, 10, this, j.setSession, func() error {
		stream, err := l.get(this, "stream")
		if err != nil {
			return err
		}
		j.f.At(j.setName, 273, 32)
		return goutil.Set(l.r, stream, j.boundKey, c.Argument(0))
	})
}
