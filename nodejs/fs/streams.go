package fs

import (
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// The fs streams, node's lib/internal/fs/streams.js: ReadStream and WriteStream over the fs
// operations of the stream's `fs` option, of fs itself, or of a FileHandle. They are Readable and
// Writable subclasses whose state lives in the properties node gives them (fd, path, flags, mode,
// start, end, pos, bytesRead / bytesWritten, flush) and the symbols kFs and kIsPerformingIO, so a
// stream inspects and subclasses as node's does. The callbacks a stream hands to fs operations are
// function templates carrying their state in internal fields.

const maxSafeInteger = 1<<53 - 1

type streams struct {
	a *api
	r *js.Runtime

	readable, writable, finished, errorOrDestroy, codes js.Value
	kFs, kHandle, kIO, kIoDone                          js.Value
	openRead, openWrite                                 js.Value
	readStream, writeStream                             js.Value
	fhFulfilled, fhRejected                             js.Value
	functionBind, constructFn                           js.Value

	// keys are the stream properties each read and write goes through.
	keys struct{ pos, end, fd, destroyed, bytesRead, bytesWritten js.PropKey }

	openDone, emitOverride, readDone, writeDone, ioDone, ioClosed, flushed, closed *js.FunctionTemplate
	fhOpen, fhClose, fhFsync, fhRead, fhWrite, fhWritev                            *js.FunctionTemplate
}

func (s *streams) bind(t *js.FunctionTemplate, vals ...js.Value) (js.Value, error) {
	d, err := s.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := d.SetInternalFieldCount(len(vals)); err != nil {
		return js.Value{}, err
	}
	for i, v := range vals {
		if err := d.SetInternalField(i, v); err != nil {
			return js.Value{}, err
		}
	}
	return t.New(d)
}

func field(c js.FunctionCall, i int) js.Value {
	v, _ := c.Data.GetInternalField(i)
	return v
}

func (s *streams) newError(code string, args ...js.Value) (js.Value, error) {
	ctor, err := s.codes.Get(code)
	if err != nil {
		return js.Value{}, err
	}
	return s.r.New(ctor, args...)
}

func (s *streams) throw(code string, args ...js.Value) error {
	return errors.Throw(s.newError(code, args...))
}

// number is v, a value validated as a Number.
func number(v js.Value) float64 {
	f, err := v.ToNumber()
	if err != nil {
		return math.NaN()
	}
	return f
}

func (s *streams) emit(stream js.Value, args ...js.Value) error {
	_, err := s.a.invoke(stream, "emit", args...)
	return err
}

func (s *streams) setIO(stream js.Value, busy bool) error {
	return stream.SetKey(s.kIO, s.a.val(busy))
}

func (s *streams) load() error {
	a, r := s.a, s.r
	var err error
	get := func(o js.Value, name string) js.Value {
		if err != nil {
			return js.Value{}
		}
		var v js.Value
		if v, err = o.Get(name); err == nil {
			v = v.Keep()
		}
		return v
	}
	require := func(id string) js.Value {
		if err != nil {
			return js.Value{}
		}
		var v js.Value
		v, err = builtin.Require(r, id)
		return v
	}
	stream := require("stream")
	s.readable, s.writable, s.finished = get(stream, "Readable"), get(stream, "Writable"), get(stream, "finished")
	s.errorOrDestroy = get(require("internal/streams/destroy"), "errorOrDestroy")
	s.codes = get(require("internal/errors"), "codes")
	deprecate := get(require("internal/util"), "deprecate")
	if err != nil {
		return err
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	if s.functionBind = get(prim, "FunctionPrototypeBind"); err != nil {
		return err
	}
	for _, k := range []struct {
		slot *js.Value
		name string
	}{{&s.kFs, "kFs"}, {&s.kHandle, "kHandle"}, {&s.kIO, "kIsPerformingIO"}, {&s.kIoDone, "kIoDone"}} {
		sym, err := r.NewSymbol(k.name)
		if err != nil {
			return err
		}
		*k.slot = sym.Keep()
	}
	for _, k := range []struct {
		slot *js.PropKey
		name string
	}{{&s.keys.pos, "pos"}, {&s.keys.end, "end"}, {&s.keys.fd, "fd"}, {&s.keys.destroyed, "destroyed"},
		{&s.keys.bytesRead, "bytesRead"}, {&s.keys.bytesWritten, "bytesWritten"}} {
		if *k.slot, err = r.PropKey(k.name); err != nil {
			return err
		}
	}
	for _, t := range []struct {
		slot   **js.FunctionTemplate
		name   string
		length int
		fn     js.Func
	}{
		{&s.openDone, "", 2, s.onOpen},
		{&s.emitOverride, "", 0, s.onEmit},
		{&s.readDone, "", 3, s.onRead},
		{&s.writeDone, "", 3, s.onWrite},
		{&s.ioDone, "", 1, s.onIODone},
		{&s.ioClosed, "", 1, s.onIoClosed},
		{&s.flushed, "", 1, s.onFlushed},
		{&s.closed, "", 1, s.onClosed},
		{&s.fhOpen, "open", 4, s.fhOpenOp},
		{&s.fhClose, "close", 2, s.fhCloseOp},
		{&s.fhFsync, "fsync", 2, s.fhFsyncOp},
		{&s.fhRead, "read", 6, s.fhReadOp},
		{&s.fhWrite, "write", 6, s.fhWriteOp},
		{&s.fhWritev, "writev", 4, s.fhWritevOp},
	} {
		if *t.slot, err = r.NewFunctionTemplate(t.name, t.length, t.fn); err != nil {
			return err
		}
	}
	for _, h := range []struct {
		slot *js.Value
		ok   bool
	}{{&s.fhFulfilled, true}, {&s.fhRejected, false}} {
		f, err := r.NewScopedMethod("", 5, s.fhSettled(h.ok))
		if err != nil {
			return err
		}
		*h.slot = f.Keep()
	}
	noop, err := r.NewScopedMethod("", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	if err != nil {
		return err
	}
	for _, o := range []struct {
		slot *js.Value
		name string
	}{{&s.openRead, "ReadStream"}, {&s.openWrite, "WriteStream"}} {
		f, err := deprecate.Call(js.Value{}, noop, a.val(o.name+".prototype.open() is deprecated"), a.val("DEP0135"))
		if err != nil {
			return err
		}
		*o.slot = f.Keep()
	}
	construct, err := a.framedFn(a.function, "_construct", 1, sConstructDone, s.construct)
	if err != nil {
		return err
	}
	s.constructFn = construct
	if err := s.defineRead(); err != nil {
		return err
	}
	return s.defineWrite()
}

// A method is a prototype function: key is its property, name its function name, site where its
// frame starts.
type method struct {
	key, name string
	length    int
	fn        js.Func
	site      fsite
}

// defineClass makes the constructor name over base, with the autoClose accessor, open, the _construct
// both classes share, then methods, then pending, in the order node defines them.
func (s *streams) defineClass(name string, ctor js.Func, base, open js.Value, autoClose string, methods []method) (js.Value, error) {
	r := s.r
	class, err := r.NewScopedConstructor(name, ctor)
	if err != nil {
		return js.Value{}, err
	}
	class = class.Keep()
	if err := class.DefineDataProperty("length", r.Number(2), false, false, true); err != nil {
		return js.Value{}, err
	}
	proto, err := class.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	baseProto, err := base.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := proto.SetPrototype(baseProto); err != nil {
		return js.Value{}, err
	}
	if err := class.SetPrototype(base); err != nil {
		return js.Value{}, err
	}
	get, err := r.NewScopedMethod("get", 0, func(c js.FunctionCall) (js.Value, error) {
		st, err := c.This.Get(autoClose)
		if err != nil {
			return js.Value{}, err
		}
		return st.Get("autoDestroy")
	})
	if err != nil {
		return js.Value{}, err
	}
	set, err := r.NewScopedMethod("set", 1, func(c js.FunctionCall) (js.Value, error) {
		st, err := c.This.Get(autoClose)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, st.Set("autoDestroy", c.Argument(0))
	})
	if err != nil {
		return js.Value{}, err
	}
	if err := proto.DefineAccessorProperty("autoClose", get, set, false, false); err != nil {
		return js.Value{}, err
	}
	if err := proto.DefineDataProperty("open", open, true, true, true); err != nil {
		return js.Value{}, err
	}
	if err := proto.DefineDataProperty("_construct", s.constructFn, true, true, true); err != nil {
		return js.Value{}, err
	}
	for _, m := range methods {
		var fn js.Value
		if m.fn == nil {
			if fn, err = proto.Get("end"); err != nil {
				return js.Value{}, err
			}
		} else if fn, err = s.a.framedFn(s.a.function, m.name, m.length, m.site, m.fn); err != nil {
			return js.Value{}, err
		}
		if err := proto.DefineDataProperty(m.key, fn, true, true, true); err != nil {
			return js.Value{}, err
		}
	}
	pending, err := r.NewScopedMethod("get", 0, func(c js.FunctionCall) (js.Value, error) {
		fd, err := c.This.Get("fd")
		return s.a.val(fd.IsNull()), err
	})
	if err != nil {
		return js.Value{}, err
	}
	return class, proto.DefineAccessorProperty("pending", pending, js.Value{}, false, true)
}

func (s *streams) defineRead() error {
	class, err := s.defineClass("ReadStream", s.constructRead, s.readable, s.openRead, "_readableState", []method{
		{"_read", "", 1, s.read, sReadRead},
		{"_destroy", "", 2, s.destroy(sReadDestroyOnce, sReadDestroyed, sReadDestroyClose), sReadDestroyClose},
		{"close", "", 1, s.closeRead, sReadCloseDestroy},
	})
	s.readStream = class
	return err
}

func (s *streams) defineWrite() error {
	class, err := s.defineClass("WriteStream", s.constructWrite, s.writable, s.openWrite, "_writableState", []method{
		{"_write", "", 3, s.write, sWriteWriteAll},
		{"_writev", "", 2, s.writev, sWritevWriteAll},
		{"_destroy", "", 2, s.destroy(sWriteDestroyOnce, sWriteDestroyed, sWriteDestroyClose), sWriteDestroyClose},
		{"close", "", 1, s.closeWrite, sWriteCloseEnd},
		{"destroySoon", "", 0, nil, 0},
	})
	s.writeStream = class
	return err
}

// importFd is node's importFd, in its frame: the fs operations and descriptor of options.fd, a
// descriptor or a FileHandle.
func (s *streams) importFd(stream, options js.Value) (js.Value, error) {
	return inV(s.a, sImportFdType, js.Value{}, func() (js.Value, error) { return s.importFdIn(stream, options) })
}

func (s *streams) importFdIn(stream, options js.Value) (js.Value, error) {
	a := s.a
	fd, err := options.Get("fd")
	if err != nil {
		return js.Value{}, err
	}
	custom, err := options.Get("fs")
	if err != nil {
		return js.Value{}, err
	}
	if fd.IsNumber() {
		return fd, stream.SetKey(s.kFs, or(custom, a.exports))
	}
	if fd.IsObject() && !fd.IsFunction() {
		if ok, err := s.r.InstanceOf(fd, a.fileHandle); err != nil {
			return js.Value{}, err
		} else if ok {
			if custom.ToBoolean() {
				a.at(sImportFdHandleFs)
				return js.Value{}, s.throw("ERR_METHOD_NOT_IMPLEMENTED", a.val("FileHandle with fs"))
			}
			return s.importHandle(stream, fd)
		}
	}
	a.at(sImportFdType)
	return js.Value{}, errors.ArgType(s.r, "options.fd", []string{"number", "FileHandle"}, fd)
}

func (s *streams) importHandle(stream, handle js.Value) (js.Value, error) {
	a := s.a
	if err := stream.SetKey(s.kHandle, handle); err != nil {
		return js.Value{}, err
	}
	a.at(sImportFdOps)
	ops, err := s.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, o := range []struct {
		name string
		t    *js.FunctionTemplate
	}{{"open", s.fhOpen}, {"close", s.fhClose}, {"fsync", s.fhFsync}, {"read", s.fhRead}, {"write", s.fhWrite}, {"writev", s.fhWritev}} {
		f, err := s.bind(o.t, handle)
		if err != nil {
			return js.Value{}, err
		}
		if err := ops.Set(o.name, f); err != nil {
			return js.Value{}, err
		}
	}
	if err := stream.SetKey(s.kFs, ops); err != nil {
		return js.Value{}, err
	}
	ref, err := handle.GetKey(a.fh.keys.kRef)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sImportFdRef)
	if _, err := ref.Call(handle); err != nil {
		return js.Value{}, err
	}
	closeFn, err := stream.Get("close")
	if err != nil {
		return js.Value{}, err
	}
	bound, err := s.functionBind.Call(js.Value{}, closeFn, stream)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sImportFdOn)
	if _, err := a.invoke(handle, "on", a.val("close"), bound); err != nil {
		return js.Value{}, err
	}
	return handle.Get("fd")
}

// ctorSites are the calls of a stream's constructor: its call as a plain function, copyObject,
// getOptions, the checks of fs.open, the path and the descriptor, and importFd.
type ctorSites struct{ call, copy, options, open, url, path, fd, imp fsite }

var (
	readCtorAt = ctorSites{sReadStreamCall, sReadStreamCopy, sReadStreamOptions, sReadStreamOpen, sReadStreamURL,
		sReadStreamPath, sReadStreamFd, sReadStreamImport}
	writeCtorAt = ctorSites{sWriteStreamCall, sWriteStreamCopy, sWriteStreamOptions, sWriteStreamOpen, sWriteStreamURL,
		sWriteStreamPath, sWriteStreamFd, sWriteStreamImport}
)

// source sets the stream's descriptor, or its path, flags and mode and the fs operations it opens
// them with.
func (s *streams) source(this, path, options js.Value, flags string, at ctorSites) error {
	a := s.a
	fd, err := options.Get("fd")
	if err != nil {
		return err
	}
	if !fd.IsNullish() {
		a.at(at.imp)
		imported, err := s.importFd(this, options)
		if err != nil {
			return err
		}
		a.at(at.fd)
		n, err := a.validatedFd(imported, "fd")
		if err != nil {
			return err
		}
		return this.Set("fd", a.val(n))
	}
	if err := this.Set("fd", a.null()); err != nil {
		return err
	}
	custom, err := options.Get("fs")
	if err != nil {
		return err
	}
	kfs := or(custom, a.exports)
	if err := this.SetKey(s.kFs, kfs); err != nil {
		return err
	}
	open, err := kfs.Get("open")
	if err != nil {
		return err
	}
	a.at(at.open)
	if err := errors.ValidateFunction(s.r, open, "options.fs.open"); err != nil {
		return err
	}
	a.at(at.url)
	p, err := a.toPathIfFileURL(path)
	if err != nil {
		return err
	}
	if err := this.Set("path", p); err != nil {
		return err
	}
	for _, o := range []struct {
		name string
		def  js.Value
	}{{"flags", a.val(flags)}, {"mode", a.val(0o666)}} {
		v, err := options.Get(o.name)
		if err != nil {
			return err
		}
		if v.IsUndefined() {
			v = o.def
		}
		if err := this.Set(o.name, v); err != nil {
			return err
		}
	}
	a.at(at.path)
	_, err = a.validatedPath(p, "path")
	return err
}

// constructor is a stream's constructor class, its body run as new runs it, in its frame from the
// copy of options; called as a plain function, it makes the stream with new.
func (s *streams) constructor(c js.FunctionCall, class js.Value, at ctorSites, body func(this, options js.Value) error) (js.Value, error) {
	ok, err := s.r.InstanceOf(c.This, class)
	if err != nil {
		return js.Value{}, err
	}
	if !ok {
		return inV(s.a, at.call, c.This, func() (js.Value, error) { return s.r.New(class, c.Arguments...) })
	}
	return js.Value{}, s.a.in(at.options, c.This, func() error {
		options, err := s.a.getOptions(c.Argument(1), nil)
		if err != nil {
			return err
		}
		s.a.at(at.copy)
		if options, err = s.a.copyObject(options); err != nil {
			return err
		}
		return body(c.This, options)
	})
}

func (s *streams) autoDestroy(options js.Value) (js.Value, error) {
	v, err := options.Get("autoClose")
	if err != nil {
		return js.Value{}, err
	}
	if v.IsUndefined() {
		v = s.a.val(true)
	}
	return v, options.Set("autoDestroy", v)
}

// start sets start from options and returns it.
func (s *streams) start(this, options js.Value) (js.Value, error) {
	start, err := options.Get("start")
	if err != nil {
		return js.Value{}, err
	}
	if err := this.Set("start", start); err != nil {
		return js.Value{}, err
	}
	return start, nil
}

func (s *streams) constructRead(c js.FunctionCall) (js.Value, error) {
	return s.constructor(c, s.readStream, readCtorAt, func(this, options js.Value) error {
		return s.readStreamBody(this, c.Argument(0), options)
	})
}

func (s *streams) readStreamBody(this, path, options js.Value) error {
	a := s.a
	hwm, err := options.Get("highWaterMark")
	if err != nil {
		return err
	}
	if hwm.IsUndefined() {
		if err := options.Set("highWaterMark", a.val(64*1024)); err != nil {
			return err
		}
	}
	if err := s.source(this, path, options, "r", readCtorAt); err != nil {
		return err
	}
	autoDestroy, err := s.autoDestroy(options)
	if err != nil {
		return err
	}
	kfs, err := this.GetKey(s.kFs)
	if err != nil {
		return err
	}
	read, err := kfs.Get("read")
	if err != nil {
		return err
	}
	a.at(sReadStreamRead)
	if err := errors.ValidateFunction(s.r, read, "options.fs.read"); err != nil {
		return err
	}
	if autoDestroy.ToBoolean() {
		closeFn, err := kfs.Get("close")
		if err != nil {
			return err
		}
		a.at(sReadStreamClose)
		if err := errors.ValidateFunction(s.r, closeFn, "options.fs.close"); err != nil {
			return err
		}
	}
	start, err := s.start(this, options)
	if err != nil {
		return err
	}
	end, err := options.Get("end")
	if err != nil {
		return err
	}
	for _, kv := range []struct {
		k string
		v js.Value
	}{{"end", end}, {"pos", js.Value{}}, {"bytesRead", a.val(0)}} {
		if err := this.Set(kv.k, kv.v); err != nil {
			return err
		}
	}
	if err := s.setIO(this, false); err != nil {
		return err
	}
	if !start.IsUndefined() {
		a.at(sReadStreamStart)
		if err := errors.ValidateIntegerIn(s.r, start, "start", 0, maxSafeInteger); err != nil {
			return err
		}
		if err := this.Set("pos", start); err != nil {
			return err
		}
	}
	inf := a.val(math.Inf(1))
	if end.IsUndefined() {
		if err := this.Set("end", inf); err != nil {
			return err
		}
	} else if !end.StrictEquals(inf) {
		a.at(sReadStreamEnd)
		if err := errors.ValidateIntegerIn(s.r, end, "end", 0, maxSafeInteger); err != nil {
			return err
		}
		if !start.IsUndefined() && number(start) > number(end) {
			a.at(sReadStreamStartEnd)
			return errors.OutOfRange(s.r, "start", "<= \"end\" (here: "+end.String()+")", start, false)
		}
	}
	a.at(sReadStreamReadable)
	_, err = s.readable.Call(this, options)
	return err
}

func (s *streams) constructWrite(c js.FunctionCall) (js.Value, error) {
	return s.constructor(c, s.writeStream, writeCtorAt, func(this, options js.Value) error {
		return s.writeStreamBody(this, c.Argument(0), options)
	})
}

func (s *streams) writeStreamBody(this, path, options js.Value) error {
	a := s.a
	if err := options.Set("decodeStrings", a.val(true)); err != nil {
		return err
	}
	if err := s.source(this, path, options, "w", writeCtorAt); err != nil {
		return err
	}
	autoDestroy, err := s.autoDestroy(options)
	if err != nil {
		return err
	}
	kfs, err := this.GetKey(s.kFs)
	if err != nil {
		return err
	}
	write, err := kfs.Get("write")
	if err != nil {
		return err
	}
	writev, err := kfs.Get("writev")
	if err != nil {
		return err
	}
	if !write.ToBoolean() && !writev.ToBoolean() {
		a.at(sWriteStreamNoWrite)
		return errors.ArgType(s.r, "options.fs.write", []string{"function"}, write)
	}
	if write.ToBoolean() {
		a.at(sWriteStreamWrite)
		if err := errors.ValidateFunction(s.r, write, "options.fs.write"); err != nil {
			return err
		}
	}
	if writev.ToBoolean() {
		a.at(sWriteStreamWritev)
		if err := errors.ValidateFunction(s.r, writev, "options.fs.writev"); err != nil {
			return err
		}
	}
	if autoDestroy.ToBoolean() {
		closeFn, err := kfs.Get("close")
		if err != nil {
			return err
		}
		a.at(sWriteStreamClose)
		if err := errors.ValidateFunction(s.r, closeFn, "options.fs.close"); err != nil {
			return err
		}
	}
	flush, err := options.Get("flush")
	if err != nil {
		return err
	}
	if flush.IsNullish() {
		flush = a.val(false)
	} else {
		a.at(sWriteStreamFlush)
		if err := errors.ValidateBoolean(s.r, flush, "options.flush"); err != nil {
			return err
		}
		fsync, err := kfs.Get("fsync")
		if err != nil {
			return err
		}
		a.at(sWriteStreamFsync)
		if err := errors.ValidateFunction(s.r, fsync, "options.fs.fsync"); err != nil {
			return err
		}
	}
	if err := this.Set("flush", flush); err != nil {
		return err
	}
	for _, o := range []struct {
		name string
		v    js.Value
	}{{"_write", write}, {"_writev", writev}} {
		if !o.v.ToBoolean() {
			if err := this.Set(o.name, a.null()); err != nil {
				return err
			}
		}
	}
	start, err := s.start(this, options)
	if err != nil {
		return err
	}
	for _, kv := range []struct {
		k string
		v js.Value
	}{{"pos", js.Value{}}, {"bytesWritten", a.val(0)}} {
		if err := this.Set(kv.k, kv.v); err != nil {
			return err
		}
	}
	if err := s.setIO(this, false); err != nil {
		return err
	}
	if !start.IsUndefined() {
		a.at(sWriteStreamStart)
		if err := errors.ValidateIntegerIn(s.r, start, "start", 0, maxSafeInteger); err != nil {
			return err
		}
		if err := this.Set("pos", start); err != nil {
			return err
		}
	}
	a.at(sWriteStreamWritable)
	if _, err := s.writable.Call(this, options); err != nil {
		return err
	}
	enc, err := options.Get("encoding")
	if err != nil || !enc.ToBoolean() {
		return err
	}
	a.at(sWriteStreamEncoding)
	_, err = a.invoke(this, "setDefaultEncoding", enc)
	return err
}

// construct is _construct: open the file with the stream's fs, or through a patched open().
func (s *streams) construct(c js.FunctionCall) (js.Value, error) {
	a := s.a
	stream, callback := c.This, c.Argument(0)
	fd, err := stream.Get("fd")
	if err != nil {
		return js.Value{}, err
	}
	if fd.IsNumber() {
		a.at(sConstructDone)
		_, err := callback.Call(js.Value{})
		return js.Value{}, err
	}
	open, err := stream.Get("open")
	if err != nil {
		return js.Value{}, err
	}
	if !open.StrictEquals(s.openWrite) && !open.StrictEquals(s.openRead) {
		orgEmit, err := stream.Get("emit")
		if err != nil {
			return js.Value{}, err
		}
		override, err := s.bind(s.emitOverride, orgEmit, callback)
		if err != nil {
			return js.Value{}, err
		}
		if err := stream.Set("emit", override); err != nil {
			return js.Value{}, err
		}
		a.at(sConstructPatched)
		_, err = a.invoke(stream, "open")
		return js.Value{}, err
	}
	kfs, err := stream.GetKey(s.kFs)
	if err != nil {
		return js.Value{}, err
	}
	fsOpen, err := a.member(kfs, "open")
	if err != nil {
		return js.Value{}, err
	}
	var args [3]js.Value
	for i, name := range []string{"path", "flags", "mode"} {
		if args[i], err = stream.Get(name); err != nil {
			return js.Value{}, err
		}
	}
	done, err := s.bind(s.openDone, stream, callback)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sConstructOpen)
	_, err = a.call(kfs, fsOpen, "stream[kFs].open", args[0], args[1], args[2], done)
	return js.Value{}, err
}

// onEmit is the emit _construct patches onto a stream whose open() is patched, in its frame.
func (s *streams) onEmit(c js.FunctionCall) (js.Value, error) {
	return inV(s.a, sPatchedEmit, c.This, func() (js.Value, error) { return js.Value{}, s.patchedEmit(c) })
}

func (s *streams) patchedEmit(c js.FunctionCall) error {
	a, orgEmit, callback, this := s.a, field(c, 0), field(c, 1), c.This
	if name := c.Argument(0); name.IsString() {
		switch name.String() {
		case "open":
			if err := this.Set("emit", orgEmit); err != nil {
				return err
			}
			a.at(sPatchedEmitDone)
			if _, err := callback.Call(js.Value{}); err != nil {
				return err
			}
			a.at(sPatchedEmitOpen)
			_, err := orgEmit.Call(this, c.Arguments...)
			return err
		case "error":
			if err := this.Set("emit", orgEmit); err != nil {
				return err
			}
			a.at(sPatchedEmitFailed)
			_, err := callback.Call(js.Value{}, c.Argument(1))
			return err
		}
	}
	_, err := orgEmit.Call(this, c.Arguments...)
	return err
}

// onOpen is _construct's callback of fs.open, in its frame.
func (s *streams) onOpen(c js.FunctionCall) (js.Value, error) {
	return inV(s.a, sOpenedDone, js.Value{}, func() (js.Value, error) { return js.Value{}, s.opened(c) })
}

func (s *streams) opened(c js.FunctionCall) error {
	a, stream, callback := s.a, field(c, 0), field(c, 1)
	if er := c.Argument(0); er.ToBoolean() {
		a.at(sOpenedFailed)
		_, err := callback.Call(js.Value{}, er)
		return err
	}
	if err := stream.Set("fd", c.Argument(1)); err != nil {
		return err
	}
	if _, err := callback.Call(js.Value{}); err != nil {
		return err
	}
	fd, err := stream.Get("fd")
	if err != nil {
		return err
	}
	a.at(sOpenedOpen)
	if err := s.emit(stream, a.val("open"), fd); err != nil {
		return err
	}
	a.at(sOpenedReady)
	return s.emit(stream, a.val("ready"))
}

// read is ReadStream's _read.
func (s *streams) read(c js.FunctionCall) (js.Value, error) {
	a, this := s.a, c.This
	pos, err := this.GetProp(s.keys.pos)
	if err != nil {
		return js.Value{}, err
	}
	key := s.keys.bytesRead
	if !pos.IsUndefined() {
		key = s.keys.pos
	}
	n, err := s.remaining(this, key, c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	if n <= 0 {
		a.at(sReadEnded)
		_, err := a.invoke(this, "push", a.null())
		return js.Value{}, err
	}
	a.at(sReadAlloc)
	buf, err := buffer.AllocUnsafeSlow(s.r, a.val(n))
	if err != nil {
		return js.Value{}, err
	}
	if err := s.setIO(this, true); err != nil {
		return js.Value{}, err
	}
	kfs, err := this.GetKey(s.kFs)
	if err != nil {
		return js.Value{}, err
	}
	read, err := a.member(kfs, "read")
	if err != nil {
		return js.Value{}, err
	}
	fd, err := this.GetProp(s.keys.fd)
	if err != nil {
		return js.Value{}, err
	}
	if pos, err = this.GetProp(s.keys.pos); err != nil {
		return js.Value{}, err
	}
	cb, err := s.bind(s.readDone, this)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sReadRead)
	_, err = a.call(kfs, read, "this[kFs].read", fd, buf, a.val(0), a.val(n), pos, cb)
	return js.Value{}, err
}

// remaining is MathMin(this.end - this[key] + 1, n).
func (s *streams) remaining(this js.Value, key js.PropKey, n js.Value) (float64, error) {
	end, err := this.GetProp(s.keys.end)
	if err != nil {
		return 0, err
	}
	cur, err := this.GetProp(key)
	if err != nil {
		return 0, err
	}
	left, err := goutil.Sub(s.r, end, cur)
	if err != nil {
		return 0, err
	}
	if left, err = goutil.Add(s.r, left, s.r.Number(1)); err != nil {
		return 0, err
	}
	x, err := left.ToNumber()
	if err != nil {
		return 0, err
	}
	y, err := n.ToNumber()
	return math.Min(x, y), err
}

// onRead is _read's callback of the read, in its frame.
func (s *streams) onRead(c js.FunctionCall) (js.Value, error) {
	return inV(s.a, sReadPush, js.Value{}, func() (js.Value, error) { return js.Value{}, s.readDoneIn(c) })
}

func (s *streams) readDoneIn(c js.FunctionCall) error {
	a, this := s.a, field(c, 0)
	er, bytesRead, buf := c.Argument(0), c.Argument(1), c.Argument(2)
	if err := s.setIO(this, false); err != nil {
		return err
	}
	destroyed, err := this.GetProp(s.keys.destroyed)
	if err != nil {
		return err
	}
	if destroyed.ToBoolean() {
		a.at(sReadIoDone)
		return s.emit(this, s.kIoDone, er)
	}
	if er.ToBoolean() {
		a.at(sReadFailed)
		_, err := s.errorOrDestroy.Call(js.Value{}, this, er)
		return err
	}
	more, err := goutil.Positive(s.r, bytesRead)
	if err != nil {
		return err
	}
	if !more {
		a.at(sReadPushEnd)
		_, err := a.invoke(this, "push", a.null())
		return err
	}
	if err := s.advance(this, local(bytesRead)); err != nil {
		return err
	}
	if err := s.addTo(this, s.keys.bytesRead, local(bytesRead)); err != nil {
		return err
	}
	length, err := buf.Get("length")
	if err != nil {
		return err
	}
	if !bytesRead.StrictEquals(length) {
		a.at(sReadShrink)
		dst, err := buffer.AllocUnsafeSlow(s.r, bytesRead)
		if err != nil {
			return err
		}
		a.at(sReadCopy)
		if _, err := a.invoke(buf, "copy", dst, a.val(0), a.val(0), bytesRead); err != nil {
			return err
		}
		buf = dst
	}
	a.at(sReadPush)
	_, err = a.invoke(this, "push", buf)
	return err
}

// destroy is a class's _destroy, its frame from at close: the descriptor is closed once the pending
// I/O is done, by the listener at destroyed that once, at once, adds.
func (s *streams) destroy(once, destroyed, close fsite) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		this, er, cb := c.This, c.Argument(0), c.Argument(1)
		busy, err := this.GetKey(s.kIO)
		if err != nil {
			return js.Value{}, err
		}
		if busy.ToBoolean() {
			h, err := s.bind(s.ioClosed, this, er, cb, s.a.val(int(destroyed)))
			if err != nil {
				return js.Value{}, err
			}
			s.a.at(once)
			_, err = s.a.invoke(this, "once", s.kIoDone, h)
			return js.Value{}, err
		}
		s.a.at(close)
		return js.Value{}, s.closeStream(this, er, cb)
	}
}

// onIoClosed is _destroy's listener of the pending I/O's end, in its frame: an arrow, its receiver
// the stream emit calls it with.
func (s *streams) onIoClosed(c js.FunctionCall) (js.Value, error) {
	at, err := field(c, 3).ToInt32()
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, s.a.in(fsite(at), c.This, func() error {
		return s.closeStream(field(c, 0), or(field(c, 1), c.Argument(0)), field(c, 2))
	})
}

// closeStream is node's close(stream, err, cb), in its frame.
func (s *streams) closeStream(stream, er, cb js.Value) error {
	return s.a.in(sCloseClose, js.Value{}, func() error { return s.closeStreamIn(stream, er, cb) })
}

func (s *streams) closeStreamIn(stream, er, cb js.Value) error {
	fd, err := stream.GetProp(s.keys.fd)
	if err != nil {
		return err
	}
	if !fd.ToBoolean() {
		s.a.at(sCloseNoFd)
		_, err := cb.Call(js.Value{}, er)
		return err
	}
	flush, err := stream.Get("flush")
	if err != nil {
		return err
	}
	if !flush.ToBoolean() {
		return s.closeFd(stream, er, cb)
	}
	kfs, err := stream.GetKey(s.kFs)
	if err != nil {
		return err
	}
	fsync, err := s.a.member(kfs, "fsync")
	if err != nil {
		return err
	}
	if fd, err = stream.GetProp(s.keys.fd); err != nil {
		return err
	}
	done, err := s.bind(s.flushed, stream, er, cb)
	if err != nil {
		return err
	}
	s.a.at(sCloseFsync)
	_, err = s.a.call(kfs, fsync, "stream[kFs].fsync", fd, done)
	return err
}

// onFlushed is close's callback of the fsync, in its frame.
func (s *streams) onFlushed(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, s.a.in(sFlushedClose, js.Value{}, func() error {
		return s.closeFd(field(c, 0), or(field(c, 1), c.Argument(0)), field(c, 2))
	})
}

// closeFd is node's _close(stream, err, cb), in its frame.
func (s *streams) closeFd(stream, er, cb js.Value) error {
	return s.a.in(sCloseFdClose, js.Value{}, func() error {
		kfs, err := stream.GetKey(s.kFs)
		if err != nil {
			return err
		}
		closeFn, err := s.a.member(kfs, "close")
		if err != nil {
			return err
		}
		fd, err := stream.GetProp(s.keys.fd)
		if err != nil {
			return err
		}
		done, err := s.bind(s.closed, cb, er)
		if err != nil {
			return err
		}
		if _, err := s.a.call(kfs, closeFn, "stream[kFs].close", fd, done); err != nil {
			return err
		}
		return stream.Set("fd", s.a.null())
	})
}

// onClosed is _close's callback of the close, in its frame.
func (s *streams) onClosed(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, s.a.in(sClosedCallback, js.Value{}, func() error {
		_, err := field(c, 0).Call(js.Value{}, or(c.Argument(0), field(c, 1)))
		return err
	})
}

func (s *streams) closeRead(c js.FunctionCall) (js.Value, error) {
	if cb := c.Argument(0); cb.IsFunction() {
		s.a.at(sReadCloseFinished)
		if _, err := s.finished.Call(js.Value{}, c.This, cb); err != nil {
			return js.Value{}, err
		}
	}
	s.a.at(sReadCloseDestroy)
	_, err := s.a.invoke(c.This, "destroy")
	return js.Value{}, err
}

func (s *streams) closeWrite(c js.FunctionCall) (js.Value, error) {
	a, this, cb := s.a, c.This, c.Argument(0)
	if cb.ToBoolean() {
		closed, err := this.Get("closed")
		if err != nil {
			return js.Value{}, err
		}
		if closed.ToBoolean() {
			a.at(sWriteCloseTick)
			return js.Value{}, a.nextTick(cb)
		}
		a.at(sWriteCloseOn)
		if _, err := a.invoke(this, "on", a.val("close"), cb); err != nil {
			return js.Value{}, err
		}
	}
	autoClose, err := this.Get("autoClose")
	if err != nil {
		return js.Value{}, err
	}
	if !autoClose.ToBoolean() {
		destroy, err := this.Get("destroy")
		if err != nil {
			return js.Value{}, err
		}
		a.at(sWriteCloseFinish)
		if _, err := a.invoke(this, "on", a.val("finish"), destroy); err != nil {
			return js.Value{}, err
		}
	}
	a.at(sWriteCloseEnd)
	_, err = a.invoke(this, "end")
	return js.Value{}, err
}

// writeAll is writeAll and writevAll, called with this the stream, in their frames: one fs.write (or
// fs.writev) of data, continued by onWrite until size bytes are written.
func (s *streams) writeAll(stream, data, size, pos, cb js.Value, retries float64, vectored bool) error {
	at := sWriteAllWriteOp
	if vectored {
		at = sWritevAllWriteOp
	}
	return s.a.in(at, stream, func() error { return s.writeAllIn(stream, data, size, pos, cb, retries, vectored) })
}

func (s *streams) writeAllIn(stream, data, size, pos, cb js.Value, retries float64, vectored bool) error {
	a := s.a
	kfs, err := stream.GetKey(s.kFs)
	if err != nil {
		return err
	}
	name := "write"
	if vectored {
		name = "writev"
	}
	write, err := a.member(kfs, name)
	if err != nil {
		return err
	}
	fd, err := stream.GetProp(s.keys.fd)
	if err != nil {
		return err
	}
	done, err := s.bind(s.writeDone, stream, cb, size, pos, a.val(retries), a.val(vectored))
	if err != nil {
		return err
	}
	if !vectored {
		_, err = a.call(kfs, write, "this[kFs].write", fd, data, a.val(0), size, pos, done)
		return err
	}
	cur, err := stream.GetProp(s.keys.pos)
	if err != nil {
		return err
	}
	_, err = a.call(kfs, write, "this[kFs].writev", fd, data, cur, done)
	return err
}

// writeAllAt are the calls of writeAll's or writevAll's callback of the write: the error of a
// destroyed stream and the call of cb with it, the error past the retries and the call of cb with it,
// the rest of the data, the next write, and the call of cb once all is written.
type writeAllAt struct{ destroyed, failed, systemError, gaveUp, concat, rest, again, done fsite }

var (
	wroteAt  = writeAllAt{sWriteAllDestroyed, sWriteAllFailed, sWriteAllSystemError, sWriteAllGaveUp, 0, sWriteAllRest, sWriteAllAgain, sWriteAllDone}
	wrotevAt = writeAllAt{sWritevAllDestroyed, sWritevAllFailed, sWritevAllSystemError, sWritevAllGaveUp, sWritevAllConcat, sWritevAllRest, sWritevAllAgain, sWritevAllDone}
)

// onWrite is writeAll's or writevAll's callback of the write, in its frame.
func (s *streams) onWrite(c js.FunctionCall) (js.Value, error) {
	at := wroteAt
	if field(c, 5).ToBoolean() {
		at = wrotevAt
	}
	return inV(s.a, at.done, js.Value{}, func() (js.Value, error) { return s.wrote(c, at) })
}

func (s *streams) wrote(c js.FunctionCall, at writeAllAt) (js.Value, error) {
	a := s.a
	stream, cb := field(c, 0), field(c, 1)
	size, pos := field(c, 2), field(c, 3)
	retries, _ := field(c, 4).ToNumber()
	vectored := field(c, 5).ToBoolean()
	er, bytesWritten, buf := c.Argument(0), c.Argument(1), c.Argument(2)
	if er.IsObject() {
		code, err := er.Get("code")
		if err != nil {
			return js.Value{}, err
		}
		if code.IsString() && code.String() == "EAGAIN" {
			er, bytesWritten = js.Value{}, a.val(0)
		}
	}
	op := "write"
	if vectored {
		op = "writev"
	}
	destroyed, err := stream.GetProp(s.keys.destroyed)
	if err != nil {
		return js.Value{}, err
	}
	if destroyed.ToBoolean() || er.ToBoolean() {
		if !er.ToBoolean() {
			a.at(at.destroyed)
			if er, err = s.newError("ERR_STREAM_DESTROYED", a.val(op)); err != nil {
				return js.Value{}, err
			}
		}
		a.at(at.failed)
		_, err := cb.Call(js.Value{}, er)
		return js.Value{}, err
	}
	if err := s.addTo(stream, s.keys.bytesWritten, local(bytesWritten)); err != nil {
		return js.Value{}, err
	}
	if bytesWritten.ToBoolean() {
		retries = 0
	} else {
		retries++
	}
	if size, err = goutil.Sub(s.r, size, bytesWritten); err != nil {
		return js.Value{}, err
	}
	if pos, err = goutil.Add(s.r, pos, bytesWritten); err != nil {
		return js.Value{}, err
	}
	switch {
	case retries > 5:
		a.at(at.systemError)
		e, err := s.newError("ERR_SYSTEM_ERROR", a.val(op+" failed"))
		if err != nil {
			return js.Value{}, err
		}
		a.at(at.gaveUp)
		_, err = cb.Call(js.Value{}, e)
		return js.Value{}, err
	case size.ToBoolean():
		var next js.Value
		if vectored {
			bufCtor, err := buffer.Constructor(a.r)
			if err != nil {
				return js.Value{}, err
			}
			a.at(at.concat)
			joined, err := a.invoke(bufCtor, "concat", buf)
			if err != nil {
				return js.Value{}, err
			}
			a.at(at.rest)
			rest, err := a.invoke(joined, "slice", bytesWritten)
			if err != nil {
				return js.Value{}, err
			}
			if next, err = a.r.NewArray(rest); err != nil {
				return js.Value{}, err
			}
		} else {
			a.at(at.rest)
			if next, err = a.invoke(buf, "slice", bytesWritten); err != nil {
				return js.Value{}, err
			}
		}
		a.at(at.again)
		return js.Value{}, s.writeAll(stream, next, size, pos, cb, retries, vectored)
	}
	a.at(at.done)
	_, err = cb.Call(js.Value{})
	return js.Value{}, err
}

// ioDoneAt are the calls of _write's or _writev's callback of its writeAll: cb and the kIoDone
// emit of a destroyed stream, and cb otherwise.
type ioDoneAt struct{ destroyed, ioDone, done fsite }

var (
	wroteDoneAt  = ioDoneAt{sWroteDestroyed, sWroteIoDone, sWrote}
	wrotevDoneAt = ioDoneAt{sWrotevDestroyed, sWrotevIoDone, sWrotev}
)

// onIODone is _write's or _writev's callback of its writeAll, in its frame.
func (s *streams) onIODone(c js.FunctionCall) (js.Value, error) {
	at := wroteDoneAt
	if field(c, 2).ToBoolean() {
		at = wrotevDoneAt
	}
	return js.Value{}, s.a.in(at.done, js.Value{}, func() error {
		stream, cb, er := field(c, 0), field(c, 1), c.Argument(0)
		if err := s.setIO(stream, false); err != nil {
			return err
		}
		destroyed, err := stream.GetProp(s.keys.destroyed)
		if err != nil {
			return err
		}
		if !destroyed.ToBoolean() {
			_, err := cb.Call(js.Value{}, er)
			return err
		}
		s.a.at(at.destroyed)
		if _, err := cb.Call(js.Value{}, er); err != nil {
			return err
		}
		s.a.at(at.ioDone)
		return s.emit(stream, s.kIoDone, er)
	})
}

// advance is `if (this.pos !== undefined) this.pos += n()`.
func (s *streams) advance(this js.Value, n func() (js.Value, error)) error {
	pos, err := this.GetProp(s.keys.pos)
	if err != nil || pos.IsUndefined() {
		return err
	}
	return s.addTo(this, s.keys.pos, n)
}

// addTo is this[key] += n(), with n evaluated after this[key] is read.
func (s *streams) addTo(this js.Value, key js.PropKey, n func() (js.Value, error)) error {
	cur, err := this.GetProp(key)
	if err != nil {
		return err
	}
	v, err := n()
	if err != nil {
		return err
	}
	if cur, err = goutil.Add(s.r, cur, v); err != nil {
		return err
	}
	return this.SetProp(key, cur)
}

// local is the operand of a compound assignment that is a local variable.
func local(v js.Value) func() (js.Value, error) {
	return func() (js.Value, error) { return v, nil }
}

// write is WriteStream's _write.
func (s *streams) write(c js.FunctionCall) (js.Value, error) {
	this, data, cb := c.This, c.Argument(0), c.Argument(2)
	length, err := data.Get("length")
	if err != nil {
		return js.Value{}, err
	}
	pos, err := this.GetProp(s.keys.pos)
	if err != nil {
		return js.Value{}, err
	}
	if err := s.setIO(this, true); err != nil {
		return js.Value{}, err
	}
	done, err := s.bind(s.ioDone, this, cb, s.a.val(false))
	if err != nil {
		return js.Value{}, err
	}
	if err := s.writeAll(this, data, length, pos, done, 0, false); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, s.advance(this, func() (js.Value, error) { return data.Get("length") })
}

// writev is WriteStream's _writev.
func (s *streams) writev(c js.FunctionCall) (js.Value, error) {
	a, this, data, cb := s.a, c.This, c.Argument(0), c.Argument(1)
	n, err := data.Length()
	if err != nil {
		return js.Value{}, err
	}
	chunks := make([]js.Value, n)
	size := s.r.Number(0)
	for i := range chunks {
		entry, err := data.GetKey(a.val(i))
		if err != nil {
			return js.Value{}, err
		}
		if chunks[i], err = entry.Get("chunk"); err != nil {
			return js.Value{}, err
		}
		length, err := chunks[i].Get("length")
		if err != nil {
			return js.Value{}, err
		}
		if size, err = goutil.Add(s.r, size, length); err != nil {
			return js.Value{}, err
		}
	}
	list, err := s.r.NewArray(chunks...)
	if err != nil {
		return js.Value{}, err
	}
	pos, err := this.GetProp(s.keys.pos)
	if err != nil {
		return js.Value{}, err
	}
	if err := s.setIO(this, true); err != nil {
		return js.Value{}, err
	}
	done, err := s.bind(s.ioDone, this, cb, a.val(true))
	if err != nil {
		return js.Value{}, err
	}
	if err := s.writeAll(this, list, size, pos, done, 0, true); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, s.advance(this, local(size))
}

// The fs operations of a FileHandle stream, as node's FileHandleOperations makes them.

func (s *streams) fhOpenOp(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, s.a.in(sFhOpsOpen, c.This, func() error {
		return s.throw("ERR_METHOD_NOT_IMPLEMENTED", s.a.val("open()"))
	})
}

func (s *streams) fhCloseOp(c js.FunctionCall) (js.Value, error) {
	return inV(s.a, sFhOpsUnref, c.This, func() (js.Value, error) {
		handle := field(c, 0)
		unref, err := handle.GetKey(s.a.fh.keys.kUnref)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := unref.Call(handle); err != nil {
			return js.Value{}, err
		}
		s.a.at(sFhOpsClose)
		return s.fhThenOn(handle, "close", c.Argument(1), js.Value{}, "", "", fhOpsClosed)
	})
}

func (s *streams) fhFsyncOp(c js.FunctionCall) (js.Value, error) {
	return inV(s.a, sFhOpsSync, c.This, func() (js.Value, error) {
		return s.fhThenOn(field(c, 0), "sync", c.Argument(1), js.Value{}, "", "", fhOpsSynced)
	})
}

func (s *streams) fhReadOp(c js.FunctionCall) (js.Value, error) {
	return inV(s.a, sFhOpsRead, c.This, func() (js.Value, error) {
		return s.fhThenOn(field(c, 0), "read", c.Argument(5), c.Argument(1), "bytesRead", "buffer", fhOpsRead,
			c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4))
	})
}

func (s *streams) fhWriteOp(c js.FunctionCall) (js.Value, error) {
	return inV(s.a, sFhOpsWrite, c.This, func() (js.Value, error) {
		return s.fhThenOn(field(c, 0), "write", c.Argument(5), c.Argument(1), "bytesWritten", "buffer", fhOpsWrite,
			c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4))
	})
}

func (s *streams) fhWritevOp(c js.FunctionCall) (js.Value, error) {
	return inV(s.a, sFhOpsWritev, c.This, func() (js.Value, error) {
		return s.fhThenOn(field(c, 0), "writev", c.Argument(3), c.Argument(1), "bytesWritten", "buffers", fhOpsWritev,
			c.Argument(1), c.Argument(2))
	})
}

// fhSettledAt are the arrows that answer a FileHandle operation's promise to its callback, when it
// fulfills and when it rejects; none when the callback itself is the reaction.
type fhSettledAt struct{ ok, err fsite }

var (
	fhOpsClosed = fhSettledAt{sFhOpsClosed, 0}
	fhOpsSynced = fhSettledAt{sFhOpsSynced, 0}
	fhOpsRead   = fhSettledAt{sFhOpsReadOk, sFhOpsReadErr}
	fhOpsWrite  = fhSettledAt{sFhOpsWriteOk, sFhOpsWriteErr}
	fhOpsWritev = fhSettledAt{sFhOpsWritevOk, sFhOpsWritevErr}
)

func (s *streams) fhSettled(ok bool) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		cb, orig, bytes, buf, res := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(6)
		at := c.Argument(4)
		if !ok {
			at = c.Argument(5)
		}
		settle := func() (js.Value, error) {
			if !ok {
				if bytes.IsUndefined() {
					_, err := cb.Call(js.Value{}, res)
					return js.Value{}, err
				}
				_, err := cb.Call(js.Value{}, res, s.a.val(0), orig)
				return js.Value{}, err
			}
			if bytes.IsUndefined() {
				_, err := cb.Call(js.Value{})
				return js.Value{}, err
			}
			n, err := res.GetKey(bytes)
			if err != nil {
				return js.Value{}, err
			}
			b, err := res.GetKey(buf)
			if err != nil {
				return js.Value{}, err
			}
			_, err = cb.Call(js.Value{}, s.a.null(), n, b)
			return js.Value{}, err
		}
		site, err := at.ToInt32()
		if err != nil || site == 0 {
			return settle()
		}
		return inV(s.a, fsite(site), js.Value{}, settle)
	}
}

// fhThenOn is handle[method](args...) answered to cb under the arrows at: nothing when bytes is
// empty, else the result's bytes and buf fields.
func (s *streams) fhThenOn(handle js.Value, method string, cb, orig js.Value, bytes, buf string, at fhSettledAt, args ...js.Value) (js.Value, error) {
	p, err := s.a.invoke(handle, method, args...)
	if err != nil {
		return js.Value{}, err
	}
	var keys [2]js.Value
	if bytes != "" {
		keys = [2]js.Value{s.a.val(bytes), s.a.val(buf)}
	}
	_, err = s.r.ThenBound(p, s.fhFulfilled, s.fhRejected, cb, orig, keys[0], keys[1],
		s.a.val(int(at.ok)), s.a.val(int(at.err)))
	return js.Value{}, err
}
