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
	construct, err := goutil.ScopedFunction(r, "_construct", 1, s.construct)
	if err != nil {
		return err
	}
	s.constructFn = construct.Keep()
	if err := s.defineRead(); err != nil {
		return err
	}
	return s.defineWrite()
}

// A method is a prototype function: key is its property, name its function name.
type method struct {
	key, name string
	length    int
	fn        js.Func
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
		} else if fn, err = goutil.ScopedFunction(r, m.name, m.length, m.fn); err != nil {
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
		{"_read", "", 1, s.read},
		{"_destroy", "", 2, s.destroy},
		{"close", "", 1, s.closeRead},
	})
	s.readStream = class
	return err
}

func (s *streams) defineWrite() error {
	class, err := s.defineClass("WriteStream", s.constructWrite, s.writable, s.openWrite, "_writableState", []method{
		{"_write", "", 3, s.write},
		{"_writev", "", 2, s.writev},
		{"_destroy", "", 2, s.destroy},
		{"close", "", 1, s.closeWrite},
		{"destroySoon", "", 0, nil},
	})
	s.writeStream = class
	return err
}

// importFd is node's importFd: the fs operations and descriptor of options.fd, a descriptor or a
// FileHandle.
func (s *streams) importFd(stream, options js.Value) (js.Value, error) {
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
				return js.Value{}, s.throw("ERR_METHOD_NOT_IMPLEMENTED", a.val("FileHandle with fs"))
			}
			return s.importHandle(stream, fd)
		}
	}
	return js.Value{}, errors.ArgType(s.r, "options.fd", []string{"number", "FileHandle"}, fd)
}

func (s *streams) importHandle(stream, handle js.Value) (js.Value, error) {
	a := s.a
	if err := stream.SetKey(s.kHandle, handle); err != nil {
		return js.Value{}, err
	}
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
	if _, err := a.invoke(handle, "on", a.val("close"), bound); err != nil {
		return js.Value{}, err
	}
	return handle.Get("fd")
}

// source sets the stream's descriptor, or its path, flags and mode and the fs operations it opens
// them with.
func (s *streams) source(this, path, options js.Value, flags string) error {
	a := s.a
	fd, err := options.Get("fd")
	if err != nil {
		return err
	}
	if !fd.IsNullish() {
		imported, err := s.importFd(this, options)
		if err != nil {
			return err
		}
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
	if err := errors.ValidateFunction(s.r, open, "options.fs.open"); err != nil {
		return err
	}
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
	_, err = a.validatedPath(p, "path")
	return err
}

// prepare is the head of both constructors: this, or a new stream when called as a plain function,
// and the copy of options. instance is false when the call has been answered by making a new one.
func (s *streams) prepare(c js.FunctionCall, class js.Value) (this, options, made js.Value, err error) {
	ok, err := s.r.InstanceOf(c.This, class)
	if err != nil {
		return
	}
	if !ok {
		made, err = s.r.New(class, c.Arguments...)
		return
	}
	if options, err = s.a.getOptions(c.Argument(1), nil); err != nil {
		return
	}
	options, err = s.a.copyObject(options)
	return c.This, options, js.Value{}, err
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
	a := s.a
	this, options, made, err := s.prepare(c, s.readStream)
	if err != nil || !made.IsUndefined() {
		return made, err
	}
	hwm, err := options.Get("highWaterMark")
	if err != nil {
		return js.Value{}, err
	}
	if hwm.IsUndefined() {
		if err := options.Set("highWaterMark", a.val(64*1024)); err != nil {
			return js.Value{}, err
		}
	}
	if err := s.source(this, c.Argument(0), options, "r"); err != nil {
		return js.Value{}, err
	}
	autoDestroy, err := s.autoDestroy(options)
	if err != nil {
		return js.Value{}, err
	}
	kfs, err := this.GetKey(s.kFs)
	if err != nil {
		return js.Value{}, err
	}
	read, err := kfs.Get("read")
	if err != nil {
		return js.Value{}, err
	}
	if err := errors.ValidateFunction(s.r, read, "options.fs.read"); err != nil {
		return js.Value{}, err
	}
	if autoDestroy.ToBoolean() {
		closeFn, err := kfs.Get("close")
		if err != nil {
			return js.Value{}, err
		}
		if err := errors.ValidateFunction(s.r, closeFn, "options.fs.close"); err != nil {
			return js.Value{}, err
		}
	}
	start, err := s.start(this, options)
	if err != nil {
		return js.Value{}, err
	}
	end, err := options.Get("end")
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		k string
		v js.Value
	}{{"end", end}, {"pos", js.Value{}}, {"bytesRead", a.val(0)}} {
		if err := this.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	if err := s.setIO(this, false); err != nil {
		return js.Value{}, err
	}
	if !start.IsUndefined() {
		if err := errors.ValidateIntegerIn(s.r, start, "start", 0, maxSafeInteger); err != nil {
			return js.Value{}, err
		}
		if err := this.Set("pos", start); err != nil {
			return js.Value{}, err
		}
	}
	inf := a.val(math.Inf(1))
	if end.IsUndefined() {
		if err := this.Set("end", inf); err != nil {
			return js.Value{}, err
		}
	} else if !end.StrictEquals(inf) {
		if err := errors.ValidateIntegerIn(s.r, end, "end", 0, maxSafeInteger); err != nil {
			return js.Value{}, err
		}
		if !start.IsUndefined() && number(start) > number(end) {
			return js.Value{}, errors.OutOfRange(s.r, "start", "<= \"end\" (here: "+end.String()+")", start, false)
		}
	}
	_, err = s.readable.Call(this, options)
	return js.Value{}, err
}

func (s *streams) constructWrite(c js.FunctionCall) (js.Value, error) {
	a := s.a
	this, options, made, err := s.prepare(c, s.writeStream)
	if err != nil || !made.IsUndefined() {
		return made, err
	}
	if err := options.Set("decodeStrings", a.val(true)); err != nil {
		return js.Value{}, err
	}
	if err := s.source(this, c.Argument(0), options, "w"); err != nil {
		return js.Value{}, err
	}
	autoDestroy, err := s.autoDestroy(options)
	if err != nil {
		return js.Value{}, err
	}
	kfs, err := this.GetKey(s.kFs)
	if err != nil {
		return js.Value{}, err
	}
	write, err := kfs.Get("write")
	if err != nil {
		return js.Value{}, err
	}
	writev, err := kfs.Get("writev")
	if err != nil {
		return js.Value{}, err
	}
	if !write.ToBoolean() && !writev.ToBoolean() {
		return js.Value{}, errors.ArgType(s.r, "options.fs.write", []string{"function"}, write)
	}
	if write.ToBoolean() {
		if err := errors.ValidateFunction(s.r, write, "options.fs.write"); err != nil {
			return js.Value{}, err
		}
	}
	if writev.ToBoolean() {
		if err := errors.ValidateFunction(s.r, writev, "options.fs.writev"); err != nil {
			return js.Value{}, err
		}
	}
	if autoDestroy.ToBoolean() {
		closeFn, err := kfs.Get("close")
		if err != nil {
			return js.Value{}, err
		}
		if err := errors.ValidateFunction(s.r, closeFn, "options.fs.close"); err != nil {
			return js.Value{}, err
		}
	}
	flush, err := options.Get("flush")
	if err != nil {
		return js.Value{}, err
	}
	if flush.IsNullish() {
		flush = a.val(false)
	} else {
		if err := errors.ValidateBoolean(s.r, flush, "options.flush"); err != nil {
			return js.Value{}, err
		}
		fsync, err := kfs.Get("fsync")
		if err != nil {
			return js.Value{}, err
		}
		if err := errors.ValidateFunction(s.r, fsync, "options.fs.fsync"); err != nil {
			return js.Value{}, err
		}
	}
	if err := this.Set("flush", flush); err != nil {
		return js.Value{}, err
	}
	for _, o := range []struct {
		name string
		v    js.Value
	}{{"_write", write}, {"_writev", writev}} {
		if !o.v.ToBoolean() {
			if err := this.Set(o.name, a.null()); err != nil {
				return js.Value{}, err
			}
		}
	}
	start, err := s.start(this, options)
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		k string
		v js.Value
	}{{"pos", js.Value{}}, {"bytesWritten", a.val(0)}} {
		if err := this.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	if err := s.setIO(this, false); err != nil {
		return js.Value{}, err
	}
	if !start.IsUndefined() {
		if err := errors.ValidateIntegerIn(s.r, start, "start", 0, maxSafeInteger); err != nil {
			return js.Value{}, err
		}
		if err := this.Set("pos", start); err != nil {
			return js.Value{}, err
		}
	}
	if _, err := s.writable.Call(this, options); err != nil {
		return js.Value{}, err
	}
	enc, err := options.Get("encoding")
	if err != nil || !enc.ToBoolean() {
		return js.Value{}, err
	}
	_, err = a.invoke(this, "setDefaultEncoding", enc)
	return js.Value{}, err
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
	_, err = a.call(kfs, fsOpen, "stream[kFs].open", args[0], args[1], args[2], done)
	return js.Value{}, err
}

func (s *streams) onEmit(c js.FunctionCall) (js.Value, error) {
	orgEmit, callback, this := field(c, 0), field(c, 1), c.This
	if name := c.Argument(0); name.IsString() {
		switch name.String() {
		case "open":
			if err := this.Set("emit", orgEmit); err != nil {
				return js.Value{}, err
			}
			if _, err := callback.Call(js.Value{}); err != nil {
				return js.Value{}, err
			}
			_, err := orgEmit.Call(this, c.Arguments...)
			return js.Value{}, err
		case "error":
			if err := this.Set("emit", orgEmit); err != nil {
				return js.Value{}, err
			}
			_, err := callback.Call(js.Value{}, c.Argument(1))
			return js.Value{}, err
		}
	}
	_, err := orgEmit.Call(this, c.Arguments...)
	return js.Value{}, err
}

func (s *streams) onOpen(c js.FunctionCall) (js.Value, error) {
	stream, callback := field(c, 0), field(c, 1)
	if er := c.Argument(0); er.ToBoolean() {
		_, err := callback.Call(js.Value{}, er)
		return js.Value{}, err
	}
	if err := stream.Set("fd", c.Argument(1)); err != nil {
		return js.Value{}, err
	}
	if _, err := callback.Call(js.Value{}); err != nil {
		return js.Value{}, err
	}
	fd, err := stream.Get("fd")
	if err != nil {
		return js.Value{}, err
	}
	if err := s.emit(stream, s.a.val("open"), fd); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, s.emit(stream, s.a.val("ready"))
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
		_, err := a.invoke(this, "push", a.null())
		return js.Value{}, err
	}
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

func (s *streams) onRead(c js.FunctionCall) (js.Value, error) {
	a, this := s.a, field(c, 0)
	er, bytesRead, buf := c.Argument(0), c.Argument(1), c.Argument(2)
	if err := s.setIO(this, false); err != nil {
		return js.Value{}, err
	}
	destroyed, err := this.GetProp(s.keys.destroyed)
	if err != nil {
		return js.Value{}, err
	}
	if destroyed.ToBoolean() {
		return js.Value{}, s.emit(this, s.kIoDone, er)
	}
	if er.ToBoolean() {
		_, err := s.errorOrDestroy.Call(js.Value{}, this, er)
		return js.Value{}, err
	}
	more, err := goutil.Positive(s.r, bytesRead)
	if err != nil {
		return js.Value{}, err
	}
	if !more {
		_, err := a.invoke(this, "push", a.null())
		return js.Value{}, err
	}
	if err := s.advance(this, local(bytesRead)); err != nil {
		return js.Value{}, err
	}
	if err := s.addTo(this, s.keys.bytesRead, local(bytesRead)); err != nil {
		return js.Value{}, err
	}
	length, err := buf.Get("length")
	if err != nil {
		return js.Value{}, err
	}
	if !bytesRead.StrictEquals(length) {
		dst, err := buffer.AllocUnsafeSlow(s.r, bytesRead)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := a.invoke(buf, "copy", dst, a.val(0), a.val(0), bytesRead); err != nil {
			return js.Value{}, err
		}
		buf = dst
	}
	_, err = a.invoke(this, "push", buf)
	return js.Value{}, err
}

// destroy is _destroy: the descriptor is closed once the pending I/O is done.
func (s *streams) destroy(c js.FunctionCall) (js.Value, error) {
	this, er, cb := c.This, c.Argument(0), c.Argument(1)
	busy, err := this.GetKey(s.kIO)
	if err != nil {
		return js.Value{}, err
	}
	if busy.ToBoolean() {
		h, err := s.bind(s.ioClosed, this, er, cb)
		if err != nil {
			return js.Value{}, err
		}
		_, err = s.a.invoke(this, "once", s.kIoDone, h)
		return js.Value{}, err
	}
	return js.Value{}, s.closeStream(this, er, cb)
}

func (s *streams) onIoClosed(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, s.closeStream(field(c, 0), or(field(c, 1), c.Argument(0)), field(c, 2))
}

func (s *streams) closeStream(stream, er, cb js.Value) error {
	fd, err := stream.GetProp(s.keys.fd)
	if err != nil {
		return err
	}
	if !fd.ToBoolean() {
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
	_, err = s.a.call(kfs, fsync, "stream[kFs].fsync", fd, done)
	return err
}

func (s *streams) onFlushed(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, s.closeFd(field(c, 0), or(field(c, 1), c.Argument(0)), field(c, 2))
}

func (s *streams) closeFd(stream, er, cb js.Value) error {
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
}

func (s *streams) onClosed(c js.FunctionCall) (js.Value, error) {
	_, err := field(c, 0).Call(js.Value{}, or(c.Argument(0), field(c, 1)))
	return js.Value{}, err
}

func (s *streams) closeRead(c js.FunctionCall) (js.Value, error) {
	if cb := c.Argument(0); cb.IsFunction() {
		if _, err := s.finished.Call(js.Value{}, c.This, cb); err != nil {
			return js.Value{}, err
		}
	}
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
			return js.Value{}, a.nextTick(cb)
		}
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
		if _, err := a.invoke(this, "on", a.val("finish"), destroy); err != nil {
			return js.Value{}, err
		}
	}
	_, err = a.invoke(this, "end")
	return js.Value{}, err
}

// writeAll is writeAll and writevAll: one fs.write (or fs.writev) of data, continued by onWrite
// until size bytes are written.
func (s *streams) writeAll(stream, data, size, pos, cb js.Value, retries float64, vectored bool) error {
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

func (s *streams) onWrite(c js.FunctionCall) (js.Value, error) {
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
			if er, err = s.newError("ERR_STREAM_DESTROYED", a.val(op)); err != nil {
				return js.Value{}, err
			}
		}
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
		e, err := s.newError("ERR_SYSTEM_ERROR", a.val(op+" failed"))
		if err != nil {
			return js.Value{}, err
		}
		_, err = cb.Call(js.Value{}, e)
		return js.Value{}, err
	case size.ToBoolean():
		var next js.Value
		if vectored {
			bufCtor, err := buffer.Constructor(a.r)
			if err != nil {
				return js.Value{}, err
			}
			joined, err := a.invoke(bufCtor, "concat", buf)
			if err != nil {
				return js.Value{}, err
			}
			rest, err := a.invoke(joined, "slice", bytesWritten)
			if err != nil {
				return js.Value{}, err
			}
			if next, err = a.r.NewArray(rest); err != nil {
				return js.Value{}, err
			}
		} else if next, err = a.invoke(buf, "slice", bytesWritten); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, s.writeAll(stream, next, size, pos, cb, retries, vectored)
	}
	_, err = cb.Call(js.Value{})
	return js.Value{}, err
}

func (s *streams) onIODone(c js.FunctionCall) (js.Value, error) {
	stream, cb, er := field(c, 0), field(c, 1), c.Argument(0)
	if err := s.setIO(stream, false); err != nil {
		return js.Value{}, err
	}
	destroyed, err := stream.GetProp(s.keys.destroyed)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := cb.Call(js.Value{}, er); err != nil || !destroyed.ToBoolean() {
		return js.Value{}, err
	}
	return js.Value{}, s.emit(stream, s.kIoDone, er)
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
	done, err := s.bind(s.ioDone, this, cb)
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
	done, err := s.bind(s.ioDone, this, cb)
	if err != nil {
		return js.Value{}, err
	}
	if err := s.writeAll(this, list, size, pos, done, 0, true); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, s.advance(this, local(size))
}

// The fs operations of a FileHandle stream, as node's FileHandleOperations makes them.

func (s *streams) fhOpenOp(js.FunctionCall) (js.Value, error) {
	return js.Value{}, s.throw("ERR_METHOD_NOT_IMPLEMENTED", s.a.val("open()"))
}

func (s *streams) fhCloseOp(c js.FunctionCall) (js.Value, error) {
	handle := field(c, 0)
	unref, err := handle.GetKey(s.a.fh.keys.kUnref)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := unref.Call(handle); err != nil {
		return js.Value{}, err
	}
	return s.fhThenOn(handle, "close", c.Argument(1), js.Value{}, "", "")
}

func (s *streams) fhFsyncOp(c js.FunctionCall) (js.Value, error) {
	return s.fhThenOn(field(c, 0), "sync", c.Argument(1), js.Value{}, "", "")
}

func (s *streams) fhReadOp(c js.FunctionCall) (js.Value, error) {
	return s.fhThenOn(field(c, 0), "read", c.Argument(5), c.Argument(1), "bytesRead", "buffer",
		c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4))
}

func (s *streams) fhWriteOp(c js.FunctionCall) (js.Value, error) {
	return s.fhThenOn(field(c, 0), "write", c.Argument(5), c.Argument(1), "bytesWritten", "buffer",
		c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4))
}

func (s *streams) fhWritevOp(c js.FunctionCall) (js.Value, error) {
	return s.fhThenOn(field(c, 0), "writev", c.Argument(3), c.Argument(1), "bytesWritten", "buffers",
		c.Argument(1), c.Argument(2))
}

func (s *streams) fhSettled(ok bool) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		cb, orig, bytes, buf, res := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4)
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
}

// fhThenOn is handle[method](args...) answered to cb: nothing when bytes is empty, else the
// result's bytes and buf fields.
func (s *streams) fhThenOn(handle js.Value, method string, cb, orig js.Value, bytes, buf string, args ...js.Value) (js.Value, error) {
	p, err := s.a.invoke(handle, method, args...)
	if err != nil {
		return js.Value{}, err
	}
	var keys [2]js.Value
	if bytes != "" {
		keys = [2]js.Value{s.a.val(bytes), s.a.val(buf)}
	}
	_, err = s.r.ThenBound(p, s.fhFulfilled, s.fhRejected, cb, orig, keys[0], keys[1])
	return js.Value{}, err
}
