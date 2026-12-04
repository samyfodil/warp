package fs

import (
	stderrors "errors"
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
)

// FileHandle (lib/internal/fs/promises.js), an EventEmitter. Its state is in internal fields, as
// node's is in the native FileHandle the JS class wraps.
const (
	fhFd = iota
	fhClosePromise
	fhRefs
	fhCloseResolve
	fhCloseReject
	fhFields
)

// promiseCtor is the global Promise.
func (a *api) promiseCtor() (js.Value, error) {
	g, err := a.r.GlobalObject()
	if err != nil {
		return js.Value{}, err
	}
	return g.Get("Promise")
}

// newPromise is new Promise((resolve, reject) => ...), handing out resolve and reject.
func (a *api) newPromise() (p, resolve, reject js.Value, err error) {
	ctor, err := a.promiseCtor()
	if err != nil {
		return
	}
	exec, err := a.r.NewScopedFunction("", func(c js.FunctionCall) (js.Value, error) {
		resolve, reject = c.Argument(0).Keep(), c.Argument(1).Keep()
		return js.Value{}, nil
	})
	if err != nil {
		return
	}
	p, err = a.r.New(ctor, exec)
	return
}

func (a *api) promiseStatic(method string, v js.Value) (js.Value, error) {
	ctor, err := a.promiseCtor()
	if err != nil {
		return js.Value{}, err
	}
	f, err := ctor.Get(method)
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(ctor, v)
}

// async settles a promise with what fn returns, as an async function's: an exception rejects it.
func (a *api) async(fn func() (js.Value, error)) (js.Value, error) {
	v, err := fn()
	if err != nil {
		var ex *js.Exception
		if stderrors.As(err, &ex) {
			return a.promiseStatic("reject", ex.Value())
		}
		return js.Value{}, err
	}
	return a.promiseStatic("resolve", v)
}

// promised runs binding op name off the loop, a promise of pick(result).
func (a *api) promised(name string, pick func(res any) (js.Value, error), args ...any) (js.Value, error) {
	p, resolve, reject, err := a.newPromise()
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run(name, func(res any, werr error) error {
		if werr != nil {
			e, err := a.errValue(werr)
			if err != nil {
				return err
			}
			return call(reject, e)
		}
		v, err := pick(res)
		if err != nil {
			return err
		}
		return call(resolve, v)
	}, args...)
	return p, err
}

// count is a read or write's result: n || 0.
func (a *api) count(res any) (js.Value, error) {
	v, err := a.b.toJS(res)
	if err != nil || !v.ToBoolean() {
		return a.val(0), err
	}
	return v, nil
}

// promisify is node's call(fn, args): fn, a callback-API function, called with args and a callback
// settling the promise with its first value.
func (a *api) promisify(fn js.Func, args []js.Value) (js.Value, error) {
	p, resolve, reject, err := a.newPromise()
	if err != nil {
		return js.Value{}, err
	}
	cb, err := a.r.NewScopedFunction("", func(c js.FunctionCall) (js.Value, error) {
		if e := c.Argument(0); e.ToBoolean() {
			return js.Value{}, call(reject, e)
		}
		return js.Value{}, call(resolve, c.Argument(1))
	})
	if err != nil {
		return js.Value{}, err
	}
	full := append(append(make([]js.Value, 0, len(args)+1), args...), cb)
	if _, err := fn(js.FunctionCall{Arguments: full}); err != nil {
		var ex *js.Exception
		if !stderrors.As(err, &ex) {
			return js.Value{}, err
		}
		if err := call(reject, ex.Value()); err != nil {
			return js.Value{}, err
		}
	}
	return p, nil
}

func (a *api) field(this js.Value, i int) (js.Value, error) {
	if !this.IsObject() || this.InternalFieldCount() != fhFields {
		return js.Value{}, a.r.ThrowTypeError("Illegal invocation")
	}
	return this.GetInternalField(i)
}

func (a *api) fhNumber(this js.Value, i int) (int, error) {
	v, err := a.field(this, i)
	if err != nil {
		return 0, err
	}
	f, err := v.ToNumber()
	return int(f), err
}

// check is the handle's fd for an operation, or node's "file closed" EBADF once it is closed.
func (a *api) check(this js.Value, syscall string) (int, error) {
	fd, err := a.fhNumber(this, fhFd)
	if err != nil {
		return 0, err
	}
	if fd == -1 {
		e, err := a.r.NewError("Error", "file closed")
		if err != nil {
			return 0, err
		}
		if err := e.Set("code", "EBADF"); err != nil {
			return 0, err
		}
		if err := e.Set("syscall", syscall); err != nil {
			return 0, err
		}
		return 0, a.r.Throw(e)
	}
	return fd, nil
}

// newFileHandle is new FileHandle(fd).
func (a *api) newFileHandle(fd js.Value) (js.Value, error) {
	return a.r.New(a.fileHandle, fd)
}

func (a *api) installFileHandle() error {
	r := a.r
	events, err := a.require("events")
	if err != nil {
		return err
	}
	ctor, err := r.NewScopedConstructor("FileHandle", func(c js.FunctionCall) (js.Value, error) {
		if c.NewTarget.IsUndefined() {
			return js.Value{}, r.ThrowTypeError("Class constructor FileHandle cannot be invoked without 'new'")
		}
		this := c.This
		if _, err := events.Call(this); err != nil {
			return js.Value{}, err
		}
		if err := this.SetInternalFieldCount(fhFields); err != nil {
			return js.Value{}, err
		}
		for i, v := range []js.Value{c.Argument(0), a.null(), a.val(1)} {
			if err := this.SetInternalField(i, v); err != nil {
				return js.Value{}, err
			}
		}
		return js.Value{}, nil
	})
	if err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("length", a.val(1), false, false, true); err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	parentProto, err := events.Get("prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(parentProto); err != nil {
		return err
	}
	if err := ctor.SetPrototype(events); err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("prototype", proto, false, false, false); err != nil {
		return err
	}
	a.fileHandle, a.fileHandleProto = ctor.Keep(), proto.Keep()

	getFd, err := r.NewScopedMethod("get fd", 0, func(c js.FunctionCall) (js.Value, error) {
		return a.field(c.This, fhFd)
	})
	if err != nil {
		return err
	}
	if err := proto.DefineAccessorProperty("fd", getFd, js.Value{}, false, true); err != nil {
		return err
	}

	kRef, err := r.NewSymbol("kRef")
	if err != nil {
		return err
	}
	kUnref, err := r.NewSymbol("kUnref")
	if err != nil {
		return err
	}
	a.kRef, a.kUnref = kRef.Keep(), kUnref.Keep()

	asyncDispose, err := a.asyncDisposeSymbol()
	if err != nil {
		return err
	}
	type method struct {
		key    any
		name   string
		length int
		fn     js.Func
	}
	methods := []method{
		{"close", "close", 0, a.fhClose},
		{a.kRef, "[kRef]", 0, a.fhRef},
		{a.kUnref, "[kUnref]", 0, a.fhUnref},
		{"writev", "writev", 2, a.fhWritev},
		{"createReadStream", "createReadStream", 0, a.fhCreateReadStream},
		{"createWriteStream", "createWriteStream", 0, a.fhCreateWriteStream},
		{"readLines", "readLines", 0, a.fhReadLines},
		{asyncDispose, "[Symbol.asyncDispose]", 0, func(c js.FunctionCall) (js.Value, error) {
			return a.async(func() (js.Value, error) { return a.fhClose(c) })
		}},
		{"read", "read", 4, a.fhRead},
		{"write", "write", 4, a.fhWrite},
		{"readFile", "readFile", 1, a.fhReadFile},
		{"writeFile", "writeFile", 2, a.fhWriteFile},
		{"appendFile", "appendFile", 2, a.fhWriteFile},
		{"stat", "stat", 1, a.fhPromisify("fstat", a.fstat, func(c js.FunctionCall) []js.Value {
			o := c.Argument(0)
			if o.IsNullish() {
				o, _ = a.options("bigint", false)()
			}
			return []js.Value{o}
		})},
		{"truncate", "truncate", 0, a.fhPromisify("ftruncate", a.ftruncate, func(c js.FunctionCall) []js.Value {
			l := c.Argument(0)
			if l.IsUndefined() {
				l = a.val(0)
			}
			return []js.Value{l}
		})},
		{"sync", "sync", 0, a.fhPromisify("fsync", a.fsyncFn, nil)},
		{"datasync", "datasync", 0, a.fhPromisify("fdatasync", a.fsyncFn, nil)},
		{"chmod", "chmod", 1, a.fhPromisify("fchmod", a.fchmod, func(c js.FunctionCall) []js.Value {
			return []js.Value{c.Argument(0)}
		})},
		{"utimes", "utimes", 2, a.fhPromisify("futime", a.futimes, func(c js.FunctionCall) []js.Value {
			return []js.Value{c.Argument(0), c.Argument(1)}
		})},
		{"readableWebStream", "readableWebStream", 0, func(js.FunctionCall) (js.Value, error) {
			return js.Value{}, errors.Coded(r, "Error", "ERR_METHOD_NOT_IMPLEMENTED",
				"The FileHandle.readableWebStream() method is not implemented: warp has no web streams")
		}},
	}
	for _, m := range methods {
		f, err := r.NewScopedMethod(m.name, m.length, m.fn)
		if err != nil {
			return err
		}
		if err := proto.DefineDataProperty(m.key, f, true, false, true); err != nil {
			return err
		}
	}
	return nil
}

func (a *api) asyncDisposeSymbol() (js.Value, error) {
	g, err := a.r.GlobalObject()
	if err != nil {
		return js.Value{}, err
	}
	sym, err := g.Get("Symbol")
	if err != nil {
		return js.Value{}, err
	}
	s, err := sym.Get("asyncDispose")
	if err != nil || s.ToBoolean() {
		return s, err
	}
	forFn, err := sym.Get("for")
	if err != nil {
		return js.Value{}, err
	}
	return forFn.Call(sym, a.val("nodejs.asyncDispose"))
}

// fhPromisify is an async method calling a callback-API function on the handle's fd.
func (a *api) fhPromisify(syscall string, fn js.Func, args func(js.FunctionCall) []js.Value) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		return a.async(func() (js.Value, error) {
			fd, err := a.check(c.This, syscall)
			if err != nil {
				return js.Value{}, err
			}
			full := []js.Value{a.val(fd)}
			if args != nil {
				full = append(full, args(c)...)
			}
			return a.promisify(fn, full)
		})
	}
}

func (a *api) fhClose(c js.FunctionCall) (js.Value, error) {
	this := c.This
	fd, err := a.fhNumber(this, fhFd)
	if err != nil {
		return js.Value{}, err
	}
	if fd == -1 {
		return a.promiseStatic("resolve", js.Value{})
	}
	if p, err := this.GetInternalField(fhClosePromise); err != nil || p.ToBoolean() {
		return p, err
	}
	refs, err := a.fhNumber(this, fhRefs)
	if err != nil {
		return js.Value{}, err
	}
	refs--
	if err := this.SetInternalField(fhRefs, a.val(refs)); err != nil {
		return js.Value{}, err
	}
	var p js.Value
	if refs == 0 {
		if p, err = a.fhCloseNow(this); err != nil {
			return js.Value{}, err
		}
	} else {
		var resolve, reject js.Value
		if p, resolve, reject, err = a.newPromise(); err != nil {
			return js.Value{}, err
		}
		if err := this.SetInternalField(fhCloseResolve, resolve); err != nil {
			return js.Value{}, err
		}
		if err := this.SetInternalField(fhCloseReject, reject); err != nil {
			return js.Value{}, err
		}
	}
	if err := this.SetInternalField(fhClosePromise, p); err != nil {
		return js.Value{}, err
	}
	emit, err := this.Get("emit")
	if err != nil {
		return js.Value{}, err
	}
	if _, err := emit.Call(this, a.val("close")); err != nil {
		return js.Value{}, err
	}
	return p, nil
}

func (a *api) fhCloseNow(this js.Value) (js.Value, error) {
	fd, err := a.fhNumber(this, fhFd)
	if err != nil {
		return js.Value{}, err
	}
	p, resolve, reject, err := a.newPromise()
	if err != nil {
		return js.Value{}, err
	}
	this = this.Keep()
	_, err = a.run("close", func(_ any, werr error) error {
		if err := this.SetInternalField(fhClosePromise, a.null()); err != nil {
			return err
		}
		if werr != nil {
			e, err := a.errValue(werr)
			if err != nil {
				return err
			}
			return call(reject, e)
		}
		if err := this.SetInternalField(fhFd, a.val(-1)); err != nil {
			return err
		}
		return call(resolve)
	}, fd)
	return p, err
}

func (a *api) fhRef(c js.FunctionCall) (js.Value, error) {
	refs, err := a.fhNumber(c.This, fhRefs)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, c.This.SetInternalField(fhRefs, a.val(refs+1))
}

func (a *api) fhUnref(c js.FunctionCall) (js.Value, error) {
	this := c.This
	refs, err := a.fhNumber(this, fhRefs)
	if err != nil {
		return js.Value{}, err
	}
	refs--
	if err := this.SetInternalField(fhRefs, a.val(refs)); err != nil {
		return js.Value{}, err
	}
	closing, err := this.GetInternalField(fhClosePromise)
	if err != nil {
		return js.Value{}, err
	}
	resolve, err := this.GetInternalField(fhCloseResolve)
	if err != nil {
		return js.Value{}, err
	}
	if refs != 0 || !closing.ToBoolean() || !resolve.ToBoolean() {
		return js.Value{}, nil
	}
	reject, err := this.GetInternalField(fhCloseReject)
	if err != nil {
		return js.Value{}, err
	}
	p, err := a.fhCloseNow(this)
	if err != nil {
		return js.Value{}, err
	}
	then, err := p.Get("then")
	if err != nil {
		return js.Value{}, err
	}
	_, err = then.Call(p, resolve, reject)
	return js.Value{}, err
}

// result is { __proto__: null, <countName>: n, <bufName>: buf }.
func (a *api) result(countName string, n js.Value, bufName string, buf js.Value) (js.Value, error) {
	o, err := a.r.NewObjectWithPrototype(a.null())
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set(countName, n); err != nil {
		return js.Value{}, err
	}
	return o, o.Set(bufName, buf)
}

// then is p.then(fn), fn a Go function of the fulfilled value.
func (a *api) thenGo(p js.Value, fn func(v js.Value) (js.Value, error)) (js.Value, error) {
	f, err := a.r.NewScopedFunction("", func(c js.FunctionCall) (js.Value, error) { return fn(c.Argument(0)) })
	if err != nil {
		return js.Value{}, err
	}
	then, err := p.Get("then")
	if err != nil {
		return js.Value{}, err
	}
	return then.Call(p, f)
}

func (a *api) fhWritev(c js.FunctionCall) (js.Value, error) {
	return a.async(func() (js.Value, error) {
		buffers := c.Argument(0)
		if err := a.validateBufferArray(buffers); err != nil {
			return js.Value{}, err
		}
		if n, err := buffers.Length(); err != nil || n == 0 {
			if err != nil {
				return js.Value{}, err
			}
			return a.result("bytesWritten", a.val(0), "buffers", buffers)
		}
		b, n, err := a.concatViews(buffers)
		if err != nil {
			return js.Value{}, err
		}
		fd, err := a.check(c.This, "write")
		if err != nil {
			return js.Value{}, err
		}
		buffers = buffers.Keep()
		p, err := a.promised("write", a.count, fd, b, 0, n, positionOrCurrent(c.Argument(1)))
		if err != nil {
			return js.Value{}, err
		}
		return a.thenGo(p, func(v js.Value) (js.Value, error) { return a.result("bytesWritten", v, "buffers", buffers) })
	})
}

func (a *api) streamOptions(this, options js.Value) (js.Value, error) {
	o, err := a.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if !options.IsNullish() {
		if o, err = a.spread(options); err != nil {
			return js.Value{}, err
		}
	}
	return o, o.DefineDataProperty("fd", this, true, true, true)
}

func (a *api) fhCreateReadStream(c js.FunctionCall) (js.Value, error) {
	if err := a.lazyStreams(); err != nil {
		return js.Value{}, err
	}
	o, err := a.streamOptions(c.This, c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	return a.r.New(a.readStream, js.Value{}, o)
}

func (a *api) fhCreateWriteStream(c js.FunctionCall) (js.Value, error) {
	if err := a.lazyStreams(); err != nil {
		return js.Value{}, err
	}
	o, err := a.streamOptions(c.This, c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	return a.r.New(a.writeStream, js.Value{}, o)
}

func (a *api) fhReadLines(c js.FunctionCall) (js.Value, error) {
	rl, err := a.require("readline")
	if err != nil {
		return js.Value{}, err
	}
	iface, err := rl.Get("Interface")
	if err != nil {
		return js.Value{}, err
	}
	createReadStream, err := c.This.Get("createReadStream")
	if err != nil {
		return js.Value{}, err
	}
	input, err := createReadStream.Call(c.This, c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	o, err := a.options("input", input, "crlfDelay", a.val(math.Inf(1)))()
	if err != nil {
		return js.Value{}, err
	}
	return a.r.New(iface, o)
}

func (a *api) fhRead(c js.FunctionCall) (js.Value, error) {
	return a.async(func() (js.Value, error) {
		buf, offset, length, position := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
		var err error
		if buf.IsNullish() || !buf.IsArrayBufferView() {
			options := a.emptyObject
			if !buf.IsNullish() {
				options = buf
			} else if !offset.IsNullish() {
				options = offset
			}
			if !options.SameAs(a.emptyObject) {
				if err := errors.ValidateObject(a.r, options, "options", 0); err != nil {
					return js.Value{}, err
				}
			}
			if buf, offset, length, position, err = a.readParams(options, js.Value{}, true); err != nil {
				return js.Value{}, err
			}
		} else if offset.IsObject() {
			if _, offset, length, position, err = a.readParams(offset, buf, false); err != nil {
				return js.Value{}, err
			}
		}
		if err := a.validateBuffer(buf, "buffer"); err != nil {
			return js.Value{}, err
		}
		if offset.IsNullish() {
			offset = a.val(0)
		} else if err := errors.ValidateIntegerIn(a.r, offset, "offset", 0, 1<<53-1); err != nil {
			return js.Value{}, err
		}
		bl, err := a.byteLengthOpt(buf)
		if err != nil {
			return js.Value{}, err
		}
		if length.IsNullish() {
			if length, err = a.subtract(a.val(bl), offset); err != nil {
				return js.Value{}, err
			}
		}
		if n, _ := length.ToNumber(); n == 0 {
			return a.result("bytesRead", length, "buffer", buf)
		}
		off, _ := offset.ToNumber()
		n, _ := length.ToNumber()
		if err := a.offsetLengthRead(off, n, bl); err != nil {
			return js.Value{}, err
		}
		if position.IsNullish() {
			position = a.val(-1)
		} else if err := a.validatePosition(position, "position"); err != nil {
			return js.Value{}, err
		}
		fd, err := a.check(c.This, "read")
		if err != nil {
			return js.Value{}, err
		}
		view, err := a.asBytes(buf)
		if err != nil {
			return js.Value{}, err
		}
		buf = buf.Keep()
		p, err := a.promised("read", a.count, fd, view, off, n, positionNumber(position))
		if err != nil {
			return js.Value{}, err
		}
		return a.thenGo(p, func(v js.Value) (js.Value, error) { return a.result("bytesRead", v, "buffer", buf) })
	})
}

func (a *api) fhWrite(c js.FunctionCall) (js.Value, error) {
	return a.async(func() (js.Value, error) {
		buf := c.Argument(0)
		b, off, n, pos, err := a.writeArgs(buf, c.Argument(1), c.Argument(2), c.Argument(3))
		if err != nil {
			return js.Value{}, err
		}
		if n == 0 {
			return a.result("bytesWritten", a.val(0), "buffer", buf)
		}
		fd, err := a.check(c.This, "write")
		if err != nil {
			return js.Value{}, err
		}
		buf = buf.Keep()
		p, err := a.promised("write", a.count, fd, b, off, n, pos)
		if err != nil {
			return js.Value{}, err
		}
		return a.thenGo(p, func(v js.Value) (js.Value, error) { return a.result("bytesWritten", v, "buffer", buf) })
	})
}

func (a *api) fhReadFile(c js.FunctionCall) (js.Value, error) {
	return a.async(func() (js.Value, error) {
		options, err := a.getOptions(c.Argument(0), a.options("flag", "r"))
		if err != nil {
			return js.Value{}, err
		}
		fd, err := a.check(c.This, "read")
		if err != nil {
			return js.Value{}, err
		}
		options = options.Keep()
		return a.promised("readFile", func(res any) (js.Value, error) {
			buf, err := a.b.toJS(res)
			if err != nil {
				return js.Value{}, err
			}
			enc, err := options.Get("encoding")
			if err != nil {
				return js.Value{}, err
			}
			return a.encodeData(buf, enc)
		}, fd, 0)
	})
}

func (a *api) fhWriteFile(c js.FunctionCall) (js.Value, error) {
	return a.async(func() (js.Value, error) {
		options, err := a.writeOptions(c.Argument(1), "w")
		if err != nil {
			return js.Value{}, err
		}
		enc, err := options.Get("encoding")
		if err != nil {
			return js.Value{}, err
		}
		bytes, view, err := a.toBuffer(c.Argument(0), enc)
		if err != nil {
			return js.Value{}, err
		}
		d, err := a.dataArg(bytes, view)
		if err != nil {
			return js.Value{}, err
		}
		fd, err := a.check(c.This, "write")
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("writeFile", func(any) (js.Value, error) { return js.Value{}, nil }, fd, d, 0, 0)
	})
}

// isFileHandle is v instanceof FileHandle.
func (a *api) isFileHandle(v js.Value) (bool, error) {
	if !v.IsObject() {
		return false, nil
	}
	return a.r.InstanceOf(v, a.fileHandle)
}
