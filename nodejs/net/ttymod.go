package net

import (
	"math"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// tty, node 23.11.1's lib/tty.js in Go: isatty, and ReadStream and WriteStream, net.Sockets over
// tty_wrap's TTY handles, as node's constructor functions with their prototypes' methods. Their
// colors are internal/tty's (nodejs/util).

const ttyScript = "node:tty"

func init() { builtin.RegisterInternal("tty", loadTTYModule) }

// ttyModule is tty in a Runtime.
type ttyModule struct {
	r *js.Runtime
	l *goutil.Lib
	f *goutil.Frames

	net, ttyCtor, errnoException js.Value
	readStream, writeStream      js.Value
	readline                     js.Value // readline, required by the first cursor method
}

// ttyStreamLit is the options literal a stream gives net.Socket.call.
var ttyStreamLit = goutil.NewLiteral("readableHighWaterMark", "handle", "manualStart")

// ttyCursorMethods are WriteStream's methods that are readline's functions on the stream: each
// requires readline on its first line and calls it on the next.
var ttyCursorMethods = [...]struct {
	name   string
	length int
	line   int
}{{"cursorTo", 3, 149}, {"moveCursor", 3, 153}, {"clearLine", 2, 157}, {"clearScreenDown", 1, 161}}

func loadTTYModule(r *js.Runtime, module js.Value) error {
	m := &ttyModule{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, ttyScript)}
	n, err := builtin.Require(r, "net")
	if err := keepValue(&m.net, n, err); err != nil {
		return err
	}
	binding, err := builtin.Binding(r, "tty_wrap")
	if err != nil {
		return err
	}
	ctor, err := m.l.Get(binding, "TTY")
	if err := keepValue(&m.ttyCtor, ctor, err); err != nil {
		return err
	}
	var getColorDepth, hasColors js.Value
	if err := builtin.Take(r, m.l, builtin.Imp("internal/errors", &m.errnoException, "ErrnoException"),
		builtin.Imp("internal/tty", &getColorDepth, "getColorDepth"), builtin.Imp("internal/tty", &hasColors, "hasColors")); err != nil {
		return err
	}
	socket, err := m.l.Get(m.net, "Socket")
	if err != nil {
		return err
	}
	socketProto, err := m.l.Get(socket, "prototype")
	if err != nil {
		return err
	}
	var readProto, writeProto js.Value
	for _, c := range []struct {
		dst, proto *js.Value
		name       string
		length     int
		fn         js.Func
	}{{&m.readStream, &readProto, "ReadStream", 2, m.readStreamJS}, {&m.writeStream, &writeProto, "WriteStream", 1, m.writeStreamJS}} {
		t, err := r.NewConstructorTemplate(c.name, c.length, c.fn)
		if err != nil {
			return err
		}
		data, err := r.NewObject()
		if err != nil {
			return err
		}
		f, err := t.New(data)
		if err := keepValue(c.dst, f, err); err != nil {
			return err
		}
		if *c.proto, err = m.l.Get(f, "prototype"); err != nil {
			return err
		}
		if err := c.proto.SetPrototype(socketProto); err != nil {
			return err
		}
		if err := f.SetPrototype(socket); err != nil {
			return err
		}
		if c.name == "ReadStream" {
			if err := m.method(readProto, "setRawMode", 1, m.setRawModeJS); err != nil {
				return err
			}
		}
	}
	for _, p := range []struct {
		key string
		v   js.Value
	}{{"isTTY", r.Bool(true)}, {"getColorDepth", getColorDepth}, {"hasColors", hasColors}} {
		if err := m.l.Set(writeProto, p.key, p.v); err != nil {
			return err
		}
	}
	if err := m.method(writeProto, "_refreshSize", 0, m.refreshSizeJS); err != nil {
		return err
	}
	for _, c := range ttyCursorMethods {
		if err := m.method(writeProto, c.name, c.length, m.cursorJS(c.name, c.length, c.line)); err != nil {
			return err
		}
	}
	if err := m.method(writeProto, "getWindowSize", 0, m.getWindowSizeJS); err != nil {
		return err
	}
	isatty, err := m.l.Function("isatty", 1, m.isattyJS)
	if err != nil {
		return err
	}
	exports, err := m.l.Scope("isatty", isatty, "ReadStream", m.readStream, "WriteStream", m.writeStream)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// method is proto.name = function(...) {...}, an anonymous function of length's.
func (m *ttyModule) method(proto js.Value, name string, length int, fn js.Func) error {
	f, err := m.l.Function("", length, fn)
	if err != nil {
		return err
	}
	return m.l.Set(proto, name, f)
}

// isattyJS is isatty(fd): an integral fd from 0 to 2 ** 31 - 1 that is a terminal.
func (m *ttyModule) isattyJS(c js.FunctionCall) (js.Value, error) {
	fd := c.Argument(0)
	if !fd.IsNumber() {
		return m.r.Bool(false), nil
	}
	n, err := fd.ToNumber()
	if err != nil || n != math.Trunc(n) || n < 0 || n > math.MaxInt32 {
		return m.r.Bool(false), err
	}
	return m.r.Bool(builtin.IsTerminal(m.r, int(n))), nil
}

// readStreamJS is function ReadStream(fd, options), which new or a plain call runs.
func (m *ttyModule) readStreamJS(c js.FunctionCall) (js.Value, error) {
	return m.construct(c, "ReadStream", 52, m.readStream, func(x *goutil.Run) js.Value {
		this, fd, options := c.This, c.Argument(0), c.Argument(1)
		if !x.InstanceOf(52, 14, this, m.readStream) {
			return x.Construct(53, 12, m.readStream, fd, options)
		}
		tty := m.handle(x, 54, fd)
		socket := x.Get(63, 7, m.net, "Socket")
		call := x.Get(63, 14, socket, "call")
		opts := x.New(ttyStreamLit, x.Number(0), tty, x.Bool(true))
		copyInto(x, 67, 5, opts, options)
		x.CallFn(63, 14, call, socket, "net.Socket.call", this, opts)
		x.Set(70, 14, this, "isRaw", x.Bool(false))
		x.Set(71, 14, this, "isTTY", x.Bool(true))
		return js.Value{}
	})
}

// writeStreamJS is function WriteStream(fd), which new or a plain call runs: a blocking stream
// with the terminal's columns and rows.
func (m *ttyModule) writeStreamJS(c js.FunctionCall) (js.Value, error) {
	return m.construct(c, "WriteStream", 89, m.writeStream, func(x *goutil.Run) js.Value {
		this, fd := c.This, c.Argument(0)
		if !x.InstanceOf(89, 14, this, m.writeStream) {
			return x.Construct(90, 12, m.writeStream, fd)
		}
		tty := m.handle(x, 91, fd)
		socket := x.Get(100, 7, m.net, "Socket")
		call := x.Get(100, 14, socket, "call")
		x.CallFn(100, 14, call, socket, "net.Socket.call", this, x.New(ttyStreamLit, x.Number(0), tty, x.Bool(true)))
		x.Invoke(111, 16, x.Get(111, 8, this, "_handle"), "setBlocking", "this._handle.setBlocking", x.Bool(true))
		size := x.Array(x.Number(0), x.Number(0))
		err := x.Invoke(114, 28, x.Get(114, 20, this, "_handle"), "getWindowSize", "this._handle.getWindowSize", size)
		if x.Err == nil && !err.ToBoolean() {
			x.Set(116, 18, this, "columns", x.Get(116, 27, size, "0"))
			x.Set(117, 15, this, "rows", x.Get(117, 24, size, "1"))
		}
		return js.Value{}
	})
}

// construct runs body as the function name, in the frame new gives it or a plain call's: what body
// returns, an object, is the call's result.
func (m *ttyModule) construct(c js.FunctionCall, name string, line int, fn js.Value, body func(x *goutil.Run) js.Value) (js.Value, error) {
	var out js.Value
	x := &goutil.Run{L: m.l, F: m.f, Name: name, Ctor: !c.NewTarget.IsUndefined()}
	run := func() error {
		out = body(x)
		return x.Err
	}
	if x.Ctor {
		return out, m.f.Construct(name, line, 14, c.This, run)
	}
	return out, m.f.Method(name, line, 14, c.This, fn, run)
}

// handle checks fd, the `fd >> 0 !== fd || fd < 0` on line, and is the TTY handle new TTY(fd, ctx)
// makes for it, or throws what failed in ctx.
func (m *ttyModule) handle(x *goutil.Run, line int, fd js.Value) js.Value {
	n := x.Num(line, 10, fd)
	if x.Err != nil {
		return js.Value{}
	}
	if !fd.IsNumber() || n != math.Trunc(n) || n < 0 || n > math.MaxInt32 {
		x.Do(line+1, 11, func() (js.Value, error) { return js.Value{}, nerrors.ThrowNew(m.r, "", "ERR_INVALID_FD", fd) })
		return js.Value{}
	}
	ctx := x.Object()
	tty := x.Construct(line+4, 15, m.ttyCtor, fd, ctx)
	if !x.Get(line+5, 11, ctx, "code").IsUndefined() {
		x.Do(line+6, 11, func() (js.Value, error) { return js.Value{}, nerrors.ThrowNew(m.r, "", "ERR_TTY_INIT_FAILED", ctx) })
	}
	return tty
}

// setRawModeJS is ReadStream.prototype.setRawMode(flag): the handle's raw mode, or 'error'.
func (m *ttyModule) setRawModeJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.l.In(m.f, "ReadStream.setRawMode", 78, 3, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		flag := x.Bool(c.Argument(0).ToBoolean())
		var err js.Value
		if h := x.Get(79, 20, this, "_handle"); x.Err == nil && !h.IsNullish() {
			err = x.Invoke(79, 29, h, "setRawMode", "this._handle?.setRawMode", flag)
		}
		if x.Err != nil {
			return js.Value{}
		}
		if err.ToBoolean() {
			m.emitErrno(x, 81, this, err, "setRawMode")
			return this
		}
		x.Set(84, 14, this, "isRaw", flag)
		return this
	})
}

// emitErrno is this.emit('error', new ErrnoException(err, syscall)) on line.
func (m *ttyModule) emitErrno(x *goutil.Run, line int, this, err js.Value, syscall string) {
	emit := x.Get(line, 10, this, "emit")
	e := x.Construct(line, 24, m.errnoException, err, x.Str(syscall))
	x.CallFn(line, 10, emit, this, "this.emit", x.Str("error"), e)
}

// refreshSizeJS is WriteStream.prototype._refreshSize(): the terminal's size again, and 'resize'
// when it changed.
func (m *ttyModule) refreshSizeJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.l.In(m.f, "WriteStream._refreshSize", 131, 3, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		oldCols := x.Get(131, 24, this, "columns")
		oldRows := x.Get(132, 24, this, "rows")
		size := x.Array(x.Number(0), x.Number(0))
		err := x.Invoke(134, 28, x.Get(134, 20, this, "_handle"), "getWindowSize", "this._handle.getWindowSize", size)
		if x.Err != nil {
			return js.Value{}
		}
		if err.ToBoolean() {
			m.emitErrno(x, 136, this, err, "getWindowSize")
			return js.Value{}
		}
		newCols := x.Get(139, 11, size, "0")
		newRows := x.Get(139, 23, size, "1")
		if x.Err == nil && (!oldCols.StrictEquals(newCols) || !oldRows.StrictEquals(newRows)) {
			x.Set(141, 18, this, "columns", newCols)
			x.Set(142, 15, this, "rows", newRows)
			x.Invoke(143, 10, this, "emit", "this.emit", x.Str("resize"))
		}
		return js.Value{}
	})
}

// cursorJS is the WriteStream method name: readline's function of the same name on the stream and
// the method's length arguments, readline required on line.
func (m *ttyModule) cursorJS(name string, length, line int) js.Func {
	frame := "WriteStream." + name
	return func(c js.FunctionCall) (js.Value, error) {
		return m.l.In(m.f, frame, line, 3, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
			if m.readline.IsUndefined() {
				rl := x.Do(line, 42, func() (js.Value, error) { return builtin.Require(m.r, "readline") })
				if x.Err != nil {
					return js.Value{}
				}
				m.readline = rl.Keep()
			}
			args := make([]js.Value, length+1)
			args[0] = c.This
			for i := range length {
				args[i+1] = c.Argument(i)
			}
			return x.Invoke(line+1, 19, m.readline, name, "readline."+name, args...)
		})
	}
}

// getWindowSizeJS is WriteStream.prototype.getWindowSize(): [this.columns, this.rows].
func (m *ttyModule) getWindowSizeJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.l.In(m.f, "WriteStream.getWindowSize", 165, 3, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Array(x.Get(165, 16, this, "columns"), x.Get(165, 30, this, "rows"))
	})
}
