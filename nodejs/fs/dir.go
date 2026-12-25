package fs

import (
	stderrors "errors"
	"io"
	iofs "io/fs"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/agen"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
	"github.com/samyfodil/warp/nodejs/internal/warning"
)

// dir.go is node's lib/internal/fs/dir.js (Dir, opendir, opendirSync) over node_dir.cc's
// DirHandle. A Dir keeps the class's #fields in private slots and calls its handle's read and close
// as node's does, so a handle the program made itself works as it does there.

// A Dir's #fields.
var (
	dirHandleField  = js.NewPrivate("#handle")
	dirPathField    = js.NewPrivate("#path")
	dirEntriesField = js.NewPrivate("#bufferedEntries")
	dirClosedField  = js.NewPrivate("#closed")
	dirOptionsField = js.NewPrivate("#options")
	dirReadPField   = js.NewPrivate("#readPromisified")
	dirClosePField  = js.NewPrivate("#closePromisified")
	dirQueueField   = js.NewPrivate("#operationQueue")
)

// The fields of an entries() generator, after agen's.
const (
	deDir = agen.MFields + iota
	deCompType
	deCompValue
	deFields
)

// The awaits of an entries() generator.
const (
	dePhRead = iota + 1
	dePhClose
)

type dirState struct {
	ctor, native, reqProto, entriesProto js.Value
	shift, push, join, promise           js.Value
	kEntries                             int
	// settleT is promisify's callback: data [resolve, reject]. completeT is a read request's oncomplete:
	// data [dir, callback]. opT is a queued operation: data [dir, kind, maybeSync, callback].
	// drainT runs a Dir's queued operations: data the Dir.
	settleT, completeT, opT, drainT *js.FunctionTemplate
	// gcWarn warns of a directory closed on garbage collection.
	gcWarn js.Value
}

// The kinds of a queued operation.
const (
	dirOpRead = iota
	dirOpClose
)

// nativeDir is node_dir.cc's DirHandle: an open directory read in chunks of the caller's size, a
// DIRHANDLE async resource until its object is collected, which closes a directory left open.
type nativeDir struct {
	f      hostos.File
	closed bool
	wrap   *eventloop.AsyncWrap
	unhook func() // takes back the loop's cleanup hook, which closes the directory at teardown
}

// AsyncWrap is the handle's async resource, for AsyncWrap.prototype's methods.
func (h *nativeDir) AsyncWrap() *eventloop.AsyncWrap { return h.wrap }

// read is uv_fs_readdir: up to n entries, none at the end. It may run off the loop.
func (h *nativeDir) read(n int) ([]iofs.DirEntry, error) {
	ents, err := h.f.ReadDir(n)
	if err == io.EOF {
		return nil, nil
	}
	return ents, err
}

// detach marks h closed, on the loop, and gives the directory to close: false when it was already.
func (h *nativeDir) detach() (hostos.File, bool) {
	if h.closed {
		return nil, false
	}
	h.closed = true
	if h.unhook != nil {
		h.unhook()
		h.unhook = nil
	}
	return h.f, true
}

func (h *nativeDir) close() error {
	f, ok := h.detach()
	if !ok {
		return iofs.ErrClosed
	}
	return f.Close()
}

// openDir is uv_fs_opendir: ENOTDIR for anything but a directory.
func (b *binding) openDir(path string) (*nativeDir, error) {
	p, err := b.st.Abs(path)
	if err != nil {
		return nil, err
	}
	f, err := b.st.Host.FS.Open(p)
	if err != nil {
		return nil, err
	}
	if fi, err := f.Stat(); err != nil || !fi.IsDir() {
		f.Close()
		if err == nil {
			err = hostos.ErrNotDir
		}
		return nil, err
	}
	return &nativeDir{f: f}, nil
}

// caught is what a catch gets of err: its exception, false for a Go error that is not one.
func caught(err error) (js.Value, bool) {
	var ex *js.Exception
	if stderrors.As(err, &ex) {
		return ex.Value(), true
	}
	return js.Value{}, false
}

func (a *api) installDir() error {
	r := a.r
	s := &dirState{}
	a.dir = s
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	for _, p := range []struct {
		dst  *js.Value
		name string
	}{{&s.shift, "ArrayPrototypeShift"}, {&s.push, "ArrayPrototypePush"}, {&s.promise, "Promise"}} {
		v, err := prim.Get(p.name)
		if err != nil {
			return err
		}
		*p.dst = v.Keep()
	}
	pathMod, err := a.require("path")
	if err != nil {
		return err
	}
	if s.join, err = pathMod.Get("join"); err != nil {
		return err
	}
	s.join = s.join.Keep()
	if err := a.installDirHandle(); err != nil {
		return err
	}
	if err := a.installDirTemplates(); err != nil {
		return err
	}
	m := a.fh.m
	s.kEntries = m.Register(agen.Kind{Step: a.dirEntriesStep, Resume: a.dirEntriesResume})
	if s.entriesProto, err = m.FunctionPrototype("entries"); err != nil {
		return err
	}
	s.entriesProto = s.entriesProto.Keep()

	ctor, err := goutil.Class(r, "Dir", 3, r.NewScopedFunction, a.dirConstruct)
	if err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	s.ctor = ctor.Keep()
	getPath, err := r.NewScopedMethod("get path", 0, func(c js.FunctionCall) (js.Value, error) {
		return a.dirField(c.This, dirPathField, "#path")
	})
	if err != nil {
		return err
	}
	if err := proto.DefineAccessorProperty("path", getPath, js.Value{}, false, true); err != nil {
		return err
	}
	for _, m := range []struct {
		name   string
		length int
		site   fsite
		fn     js.Func
	}{
		{"read", 1, sDirRead, func(c js.FunctionCall) (js.Value, error) {
			if !c.This.IsObject() || !c.This.HasPrivate(dirClosedField) {
				return js.Value{}, r.ThrowTypeError("Receiver must be an instance of class Dir")
			}
			return a.dirReadImpl(c.This, true, c.Argument(0))
		}},
		{"processReadResult", 2, 0, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, a.dirProcessReadResult(c.This, c.Argument(0), c.Argument(1))
		}},
		{"readSyncRecursive", 1, sDirRecurseOpen, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, a.dirReadSyncRecursive(c.This, c.Argument(0))
		}},
		{"readSync", 0, sDirReadSyncRead, func(c js.FunctionCall) (js.Value, error) { return a.dirReadSync(c.This) }},
		{"close", 1, sDirCloseHandle, func(c js.FunctionCall) (js.Value, error) { return a.dirClose(c.This, c.Argument(0)) }},
		{"closeSync", 0, sDirCloseSyncHandle, func(c js.FunctionCall) (js.Value, error) { return js.Value{}, a.dirCloseSync(c.This) }},
	} {
		var f js.Value
		var err error
		if m.site == 0 {
			f, err = r.NewScopedMethod(m.name, m.length, m.fn)
		} else {
			f, err = a.framedFn(r.NewScopedMethod, m.name, m.length, m.site, m.fn)
		}
		if err != nil {
			return err
		}
		if err := proto.DefineDataProperty(m.name, f, true, false, true); err != nil {
			return err
		}
	}
	// entries is an async generator function: no constructor, its generators' prototype its own.
	entries, err := r.NewScopedMethod("entries", 0, func(c js.FunctionCall) (js.Value, error) {
		g, err := a.fh.m.GeneratorOf(s.kEntries, deFields-agen.MFields, s.entriesProto)
		if err != nil {
			return js.Value{}, err
		}
		return g, g.Fields().Set(deDir, c.This)
	})
	if err != nil {
		return err
	}
	if err := entries.DefineDataProperty("prototype", s.entriesProto, true, false, false); err != nil {
		return err
	}
	if err := proto.DefineDataProperty("entries", entries, true, false, true); err != nil {
		return err
	}
	return proto.DefineDataProperty(a.fh.symAsyncIterator, entries, true, false, true)
}

// installDirHandle makes node_dir.cc's DirHandle class, on AsyncWrap.prototype, and the
// FSReqCallback class of the requests a Dir hands its handle.
func (a *api) installDirHandle() error {
	r, s := a.r, a.dir
	asyncProto, err := streambase.AsyncWrapPrototype(r)
	if err != nil {
		return err
	}
	illegal := func(js.FunctionCall) (js.Value, error) { return js.Value{}, r.ThrowTypeError("Illegal constructor") }
	ctor, err := r.NewScopedAPIConstructor("DirHandle", illegal)
	if err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(asyncProto); err != nil {
		return err
	}
	for _, m := range []struct {
		name string
		fn   func(h *nativeDir, c js.FunctionCall) (js.Value, error)
	}{{"read", a.dirHandleRead}, {"close", a.dirHandleClose}} {
		fn := m.fn
		f, err := r.NewScopedMethod(m.name, 0, func(c js.FunctionCall) (js.Value, error) {
			h, err := a.nativeDirOf(c.This)
			if err != nil {
				return js.Value{}, err
			}
			return fn(h, c)
		})
		if err != nil {
			return err
		}
		if err := proto.DefineDataProperty(m.name, f, true, false, true); err != nil {
			return err
		}
	}
	s.native = proto.Keep()
	req, err := r.NewScopedAPIConstructor("FSReqCallback", func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, nil
	})
	if err != nil {
		return err
	}
	if s.reqProto, err = req.Get("prototype"); err != nil {
		return err
	}
	s.reqProto = s.reqProto.Keep()
	return nil
}

func (a *api) installDirTemplates() error {
	r, s := a.r, a.dir
	var err error
	if s.settleT, err = r.NewFunctionTemplate("", 2, func(c js.FunctionCall) (js.Value, error) {
		d, err := indices(c.Data, 2)
		if err != nil {
			return js.Value{}, err
		}
		if e := c.Argument(0); e.ToBoolean() {
			return d[1].Call(js.Value{}, e)
		}
		return d[0].Call(js.Value{}, c.Argument(1))
	}); err != nil {
		return err
	}
	if s.completeT, err = r.NewFunctionTemplate("", 2, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, a.in(sDirReadEntry, c.This, func() error {
			return a.dirReadComplete(c.Data, c.Argument(0), c.Argument(1))
		})
	}); err != nil {
		return err
	}
	if s.opT, err = r.NewFunctionTemplate("", 0, func(c js.FunctionCall) (js.Value, error) {
		d, err := indices(c.Data, 4)
		if err != nil {
			return js.Value{}, err
		}
		if kind, _ := d[1].ToNumber(); kind == dirOpClose {
			return js.Value{}, a.in(sDirQueuedClose, js.Value{}, func() error {
				_, err := a.invoke(d[0], "close", d[3])
				return err
			})
		}
		return inV(a, sDirQueuedRead, js.Value{}, func() (js.Value, error) {
			return a.dirReadImpl(d[0], d[2].ToBoolean(), d[3])
		})
	}); err != nil {
		return err
	}
	if s.drainT, err = r.NewFunctionTemplate("", 0, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, a.in(sDirDrainOp, js.Value{}, func() error { return a.dirDrain(c.Data) })
	}); err != nil {
		return err
	}
	gcWarn, err := r.NewScopedMethod("", 0, func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, warning.Plain(r, "Closing directory handle on garbage collection")
	})
	s.gcWarn = gcWarn.Keep()
	return err
}

// indices reads arr's first n elements.
func indices(arr js.Value, n int) ([]js.Value, error) {
	vs := make([]js.Value, n)
	for i := range vs {
		v, err := arr.GetIndex(int64(i))
		if err != nil {
			return nil, err
		}
		vs[i] = v
	}
	return vs, nil
}

func (a *api) nativeDirOf(v js.Value) (*nativeDir, error) {
	if d, ok := a.r.HostData(v); ok {
		if h, ok := d.(*nativeDir); ok {
			return h, nil
		}
	}
	return nil, a.r.ThrowTypeError("Illegal invocation")
}

// newNativeDir is the DirHandle object of h, an open directory; h is closed when it cannot be made.
func (a *api) newNativeDir(h *nativeDir) (js.Value, error) {
	obj, err := a.r.NewHostObject(a.dir.native, h)
	if err != nil {
		h.close()
		return js.Value{}, err
	}
	loop := eventloop.Get(a.r)
	if loop == nil {
		return obj, nil
	}
	h.unhook = loop.AddCleanupHook(func() { h.close() })
	if h.wrap, err = loop.NewAsyncWrap(obj, eventloop.Provider("DIRHANDLE")); err != nil {
		return js.Value{}, err
	}
	h.wrap.MakeWeak()
	return obj, loop.OnCollect(obj, func() error { return a.collectDir(loop, h) })
}

// collectDir is DirHandle::GCClose: a directory left open closed, with a warning, or a failure
// thrown from an immediate.
func (a *api) collectDir(loop *eventloop.EventLoop, h *nativeDir) error {
	if h.wrap != nil {
		if err := loop.EmitDestroy(h.wrap.ID); err != nil {
			return err
		}
	}
	if h.closed {
		return nil
	}
	if cerr := h.close(); cerr != nil {
		e, err := a.errValue(&fsError{err: cerr, syscall: "close", msg: "Closing directory handle on garbage collection failed"})
		if err != nil {
			return err
		}
		data, err := a.r.NewArray(e)
		if err != nil {
			return err
		}
		f, err := a.fh.gcFailT.New(data)
		if err != nil {
			return err
		}
		return loop.SetImmediate(f)
	}
	return loop.SetUnrefImmediate(a.dir.gcWarn)
}

// direntList is a read's result as DirHandle::Read gives it: name and type pairs, null for none.
func (a *api) direntList(ents []iofs.DirEntry, enc js.Value) (js.Value, error) {
	if len(ents) == 0 {
		return a.null(), nil
	}
	vs := make([]js.Value, 0, 2*len(ents))
	for _, e := range ents {
		name, err := a.encodeResult(e.Name(), enc)
		if err != nil {
			return js.Value{}, err
		}
		vs = append(vs, name, a.val(direntType(e.Type())))
	}
	return a.r.NewArray(vs...)
}

// dirHandleRead is DirHandle.prototype.read(encoding, bufferSize[, req]): in place without req,
// else req.oncomplete gets the result.
func (a *api) dirHandleRead(h *nativeDir, c js.FunctionCall) (js.Value, error) {
	enc := c.Argument(0)
	size, err := c.Argument(1).ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	n := max(int(size), 1)
	closed := h.closed
	read := func() ([]iofs.DirEntry, error) {
		if closed {
			return nil, iofs.ErrClosed
		}
		return h.read(n)
	}
	req := c.Argument(2)
	if !req.IsObject() {
		a.b.printSyncTrace()
		ents, err := read()
		if err != nil {
			return js.Value{}, errors.Throw(jsError(a.r, wrap(err, "readdir", "")))
		}
		return a.direntList(ents, enc)
	}
	req, enc = req.Keep(), enc.Keep()
	return js.Value{}, a.b.later(func() (any, error) { return read() }, func(res any, werr error) error {
		if werr != nil {
			return a.oncomplete(req, wrap(werr, "readdir", ""))
		}
		ents, _ := res.([]iofs.DirEntry)
		v, err := a.direntList(ents, enc)
		if err != nil {
			return err
		}
		return a.oncomplete(req, nil, v)
	})
}

// dirHandleClose is DirHandle.prototype.close([req]).
func (a *api) dirHandleClose(h *nativeDir, c js.FunctionCall) (js.Value, error) {
	req := c.Argument(0)
	if !req.IsObject() {
		a.b.printSyncTrace()
		if err := h.close(); err != nil {
			return js.Value{}, errors.Throw(jsError(a.r, wrap(err, "closedir", "")))
		}
		return js.Value{}, nil
	}
	req = req.Keep()
	f, open := h.detach()
	return js.Value{}, a.b.later(func() (any, error) {
		if !open {
			return nil, iofs.ErrClosed
		}
		return nil, f.Close()
	}, func(_ any, werr error) error {
		if werr != nil {
			werr = wrap(werr, "closedir", "")
		}
		return a.oncomplete(req, werr)
	})
}

// oncomplete is a request's MakeCallback: req.oncomplete(err) on a failure, else
// req.oncomplete(null[, value]).
func (a *api) oncomplete(req js.Value, werr error, value ...js.Value) error {
	oncomplete, err := req.Get("oncomplete")
	if err != nil {
		return err
	}
	if werr != nil {
		e, err := a.errValue(werr)
		if err != nil {
			return err
		}
		_, err = oncomplete.Call(req, e)
		return err
	}
	_, err = oncomplete.Call(req, append([]js.Value{a.null()}, value...)...)
	return err
}

// newReq is new FSReqCallback() with oncomplete.
func (a *api) newReq(oncomplete js.Value) (js.Value, error) {
	req, err := a.r.NewObjectWithPrototype(a.dir.reqProto)
	if err != nil {
		return js.Value{}, err
	}
	return req, req.Set("oncomplete", oncomplete)
}

// dirField reads this's #field, which a Dir has: TypeError for anything else.
func (a *api) dirField(this js.Value, p js.Private, name string) (js.Value, error) {
	if !this.IsObject() || !this.HasPrivate(p) {
		return js.Value{}, a.r.ThrowTypeError("Cannot read private member %s from an object whose class did not declare it", name)
	}
	return this.GetPrivate(p)
}

func (a *api) dirClosedErr() error {
	return errors.Coded(a.r, "Error", "ERR_DIR_CLOSED", "Directory handle was closed")
}

func (a *api) dirConcurrentErr() error {
	return errors.Coded(a.r, "Error", "ERR_DIR_CONCURRENT_OPERATION",
		"Cannot do synchronous work on directory handle with concurrent asynchronous operations")
}

// dirConstruct is Dir's constructor(handle, path, options), in its frame.
func (a *api) dirConstruct(c js.FunctionCall) (js.Value, error) {
	return inV(a, sDirBufferSize, c.This, func() (js.Value, error) { return a.dirConstructIn(c) })
}

func (a *api) dirConstructIn(c js.FunctionCall) (js.Value, error) {
	r, this := a.r, c.This
	entries, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	for _, f := range []struct {
		p js.Private
		v js.Value
	}{{dirHandleField, js.Value{}}, {dirPathField, js.Value{}}, {dirEntriesField, entries},
		{dirClosedField, a.val(false)}, {dirOptionsField, js.Value{}}, {dirReadPField, js.Value{}},
		{dirClosePField, js.Value{}}, {dirQueueField, a.null()}} {
		if err := this.SetPrivate(f.p, f.v); err != nil {
			return js.Value{}, err
		}
	}
	handle := c.Argument(0)
	if handle.IsNullish() {
		a.at(sDirMissingHandle)
		return js.Value{}, errors.MissingArgs(r, "handle")
	}
	if err := this.SetPrivate(dirHandleField, handle); err != nil {
		return js.Value{}, err
	}
	if err := this.SetPrivate(dirPathField, c.Argument(1)); err != nil {
		return js.Value{}, err
	}
	a.at(sDirOptions)
	options, err := a.getOptions(c.Argument(2), a.options("encoding", "utf8"))
	if err != nil {
		return js.Value{}, err
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("bufferSize", 32); err != nil {
		return js.Value{}, err
	}
	if err := o.CopyDataProperties(options); err != nil {
		return js.Value{}, err
	}
	if err := this.SetPrivate(dirOptionsField, o); err != nil {
		return js.Value{}, err
	}
	size, err := o.Get("bufferSize")
	if err != nil {
		return js.Value{}, err
	}
	a.at(sDirBufferSize)
	if err := errors.ValidateUint32(r, size, "options.bufferSize", true); err != nil {
		return js.Value{}, err
	}
	if err := this.SetPrivate(dirReadPField, a.val(true)); err != nil {
		return js.Value{}, err
	}
	// promisify(this.close), as the constructor found it
	close, err := this.Get("close")
	if err != nil {
		return js.Value{}, err
	}
	if err := errors.ValidateFunction(r, close, "original"); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, this.SetPrivate(dirClosePField, close)
}

// promisified is the body of a function promisify made: a new Promise whose executor calls fn with
// promisify's callback, in the executor's frame; what fn throws rejects it. self, when not the zero
// Value, is the function's receiver, and the call is in its frame (Dir's bound #readPromisified and
// #closePromisified); else the caller is in that frame already.
func (a *api) promisified(self js.Value, fn func(cb js.Value) error) (js.Value, error) {
	executor, err := a.r.NewScopedMethod("", 2, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, a.in(sPromisifyCall, js.Value{}, func() error {
			data, err := a.r.NewArray(c.Argument(0), c.Argument(1))
			if err != nil {
				return err
			}
			cb, err := a.dir.settleT.New(data)
			if err != nil {
				return err
			}
			return fn(cb)
		})
	})
	if err != nil {
		return js.Value{}, err
	}
	if self.IsUndefined() {
		return a.r.New(a.dir.promise, executor)
	}
	return inV(a, sPromisifyFn, self, func() (js.Value, error) { return a.r.New(a.dir.promise, executor) })
}

// dirReadPromisified is this.#readPromisified().
func (a *api) dirReadPromisified(this js.Value) (js.Value, error) {
	if _, err := a.dirField(this, dirReadPField, "#readPromisified"); err != nil {
		return js.Value{}, err
	}
	return a.promisified(this, func(cb js.Value) error {
		_, err := a.dirReadImpl(this, false, cb)
		return err
	})
}

// dirClosePromisified is this.#closePromisified().
func (a *api) dirClosePromisified(this js.Value) (js.Value, error) {
	close, err := a.dirField(this, dirClosePField, "#closePromisified")
	if err != nil {
		return js.Value{}, err
	}
	return a.promisified(this, func(cb js.Value) error {
		_, err := close.Call(this, cb)
		return err
	})
}

// dirOptions is this.#options' encoding and bufferSize.
func (a *api) dirOptions(this js.Value) (enc, size js.Value, err error) {
	o, err := a.dirField(this, dirOptionsField, "#options")
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	if enc, err = o.Get("encoding"); err != nil {
		return js.Value{}, js.Value{}, err
	}
	size, err = o.Get("bufferSize")
	return enc, size, err
}

// dirShift is ArrayPrototypeShift(this.#bufferedEntries), with whether there was one.
func (a *api) dirShift(this js.Value) (js.Value, bool, error) {
	entries, err := a.dirField(this, dirEntriesField, "#bufferedEntries")
	if err != nil {
		return js.Value{}, false, err
	}
	n, err := entries.Length()
	if err != nil || n == 0 {
		return js.Value{}, false, err
	}
	v, err := a.dir.shift.Call(js.Value{}, entries)
	return v, true, err
}

// dirRecurse is `if (this.#options.recursive && dirent.isDirectory()) this.readSyncRecursive(dirent)`.
func (a *api) dirRecurse(this, dirent js.Value) error {
	o, err := a.dirField(this, dirOptionsField, "#options")
	if err != nil {
		return err
	}
	rec, err := o.Get("recursive")
	if err != nil || !rec.ToBoolean() {
		return err
	}
	isDir, err := dirent.Get("isDirectory")
	if err != nil {
		return err
	}
	yes, err := isDir.Call(dirent)
	if err != nil || !yes.ToBoolean() {
		return err
	}
	f, err := this.Get("readSyncRecursive")
	if err != nil {
		return err
	}
	_, err = f.Call(this, dirent)
	return err
}

// dirNext is a buffered entry taken: shifted, and read into when recursive.
func (a *api) dirNext(this js.Value) (js.Value, error) {
	dirent, _, err := a.dirShift(this)
	if err != nil {
		return js.Value{}, err
	}
	return dirent, a.dirRecurse(this, dirent)
}

// dirReadImpl is Dir's #readImpl(maybeSync, callback), in its frame.
func (a *api) dirReadImpl(this js.Value, maybeSync bool, cb js.Value) (js.Value, error) {
	return inV(a, sDirReadImplRead, this, func() (js.Value, error) { return a.dirReadImplIn(this, maybeSync, cb) })
}

func (a *api) dirReadImplIn(this js.Value, maybeSync bool, cb js.Value) (js.Value, error) {
	closed, err := a.dirField(this, dirClosedField, "#closed")
	if err != nil {
		return js.Value{}, err
	}
	if closed.StrictEquals(a.val(true)) {
		a.at(sDirReadImplClosed)
		return js.Value{}, a.dirClosedErr()
	}
	if cb.IsUndefined() {
		a.at(sDirReadImplPromise)
		return a.dirReadPromisified(this)
	}
	a.at(sDirReadImplCallback)
	if err := errors.ValidateFunction(a.r, cb, "callback"); err != nil {
		return js.Value{}, err
	}
	queue, err := a.dirField(this, dirQueueField, "#operationQueue")
	if err != nil {
		return js.Value{}, err
	}
	if !queue.IsNull() {
		data, err := a.r.NewArray(this, a.val(dirOpRead), a.val(maybeSync), cb)
		if err != nil {
			return js.Value{}, err
		}
		op, err := a.dir.opT.New(data)
		if err != nil {
			return js.Value{}, err
		}
		_, err = a.dir.push.Call(js.Value{}, queue, op)
		return js.Value{}, err
	}
	entries, err := a.dirField(this, dirEntriesField, "#bufferedEntries")
	if err != nil {
		return js.Value{}, err
	}
	if n, err := entries.Length(); err != nil {
		return js.Value{}, err
	} else if n > 0 {
		a.at(sDirReadImplRecurse)
		dirent, err := a.dirNext(this)
		if err == nil {
			if maybeSync {
				return js.Value{}, a.nextTick(cb, a.null(), dirent)
			}
			a.at(sDirReadImplBuffered)
			if _, err = cb.Call(js.Value{}, a.null(), dirent); err == nil {
				return js.Value{}, nil
			}
		}
		e, ok := caught(err)
		if !ok {
			return js.Value{}, err
		}
		a.at(sDirReadImplFailed)
		return cb.Call(js.Value{}, e)
	}
	data, err := a.r.NewArray(this, cb)
	if err != nil {
		return js.Value{}, err
	}
	oncomplete, err := a.dir.completeT.New(data)
	if err != nil {
		return js.Value{}, err
	}
	req, err := a.newReq(oncomplete)
	if err != nil {
		return js.Value{}, err
	}
	empty, err := a.r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	if err := this.SetPrivate(dirQueueField, empty); err != nil {
		return js.Value{}, err
	}
	handle, err := this.GetPrivate(dirHandleField)
	if err != nil {
		return js.Value{}, err
	}
	enc, size, err := a.dirOptions(this)
	if err != nil {
		return js.Value{}, err
	}
	read, err := handle.Get("read")
	if err != nil {
		return js.Value{}, err
	}
	a.at(sDirReadImplRead)
	_, err = read.Call(handle, enc, size, req)
	return js.Value{}, err
}

// dirReadComplete is the oncomplete of #readImpl's request: the queued operations from the next
// tick, and the callback given the first entry read.
func (a *api) dirReadComplete(data, werr, result js.Value) error {
	d, err := indices(data, 2)
	if err != nil {
		return err
	}
	this, cb := d[0], d[1]
	drain, err := a.dir.drainT.New(this)
	if err != nil {
		return err
	}
	if err := a.nextTick(drain); err != nil {
		return err
	}
	if werr.ToBoolean() || result.IsNull() {
		a.at(sDirReadDone)
		_, err := cb.Call(js.Value{}, werr, result)
		return err
	}
	err = func() error {
		process, err := this.Get("processReadResult")
		if err != nil {
			return err
		}
		path, err := a.dirField(this, dirPathField, "#path")
		if err != nil {
			return err
		}
		a.at(sDirReadResult)
		if _, err := process.Call(this, path, result); err != nil {
			return err
		}
		a.at(sDirReadRecurse)
		dirent, err := a.dirNext(this)
		if err != nil {
			return err
		}
		a.at(sDirReadEntry)
		_, err = cb.Call(js.Value{}, a.null(), dirent)
		return err
	}()
	e, ok := caught(err)
	if !ok {
		return err
	}
	a.at(sDirReadFailed)
	_, err = cb.Call(js.Value{}, e)
	return err
}

// dirDrain is the tick after a read: the operations queued meanwhile run, the queue gone.
func (a *api) dirDrain(this js.Value) error {
	queue, err := a.dirField(this, dirQueueField, "#operationQueue")
	if err != nil {
		return err
	}
	if err := this.SetPrivate(dirQueueField, a.null()); err != nil {
		return err
	}
	for i := int64(0); ; i++ {
		n, err := queue.Length()
		if err != nil || i >= n {
			return err
		}
		op, err := queue.GetIndex(i)
		if err != nil {
			return err
		}
		if _, err := op.Call(js.Value{}); err != nil {
			return err
		}
	}
}

// dirProcessReadResult is processReadResult(path, result): a Dirent buffered of each name and type.
func (a *api) dirProcessReadResult(this, path, result js.Value) error {
	for i := int64(0); ; i += 2 {
		n, err := result.Length()
		if err != nil || i >= n {
			return err
		}
		entries, err := a.dirField(this, dirEntriesField, "#bufferedEntries")
		if err != nil {
			return err
		}
		name, err := result.GetIndex(i)
		if err != nil {
			return err
		}
		typ, err := result.GetIndex(i + 1)
		if err != nil {
			return err
		}
		dirent, err := a.getDirent(path, name, typ)
		if err != nil {
			return err
		}
		if _, err := a.dir.push.Call(js.Value{}, entries, dirent); err != nil {
			return err
		}
	}
}

// getDirent is getDirent(path, name, type): an entry of unknown type is lstat'd.
func (a *api) getDirent(path, name, typ js.Value) (js.Value, error) {
	if t, _ := typ.ToNumber(); t != direntUnknown {
		o, err := a.r.NewObjectWithPrototype(a.direntProto)
		if err != nil {
			return js.Value{}, err
		}
		return o, a.initDirent(o, name, typ, path)
	}
	full, err := a.dir.join.Call(js.Value{}, path, name)
	if err != nil {
		return js.Value{}, err
	}
	lstat, err := a.exports.Get("lstatSync")
	if err != nil {
		return js.Value{}, err
	}
	st, err := lstat.Call(js.Value{}, full)
	if err != nil {
		return js.Value{}, err
	}
	return a.r.New(a.direntStats, name, st, path)
}

// dirReadSyncRecursive is readSyncRecursive(dirent): the subdirectory read whole into the buffer.
func (a *api) dirReadSyncRecursive(this, dirent js.Value) error {
	parent, err := dirent.Get("parentPath")
	if err != nil {
		return err
	}
	name, err := dirent.Get("name")
	if err != nil {
		return err
	}
	path, err := a.dir.join.Call(js.Value{}, parent, name)
	if err != nil {
		return err
	}
	if _, _, err := a.dirOptions(this); err != nil {
		return err
	}
	a.at(sDirRecurseOpen)
	h, err := a.b.openDir(path.String())
	if err != nil {
		return errors.Throw(jsError(a.r, wrap(err, "opendir", path.String())))
	}
	// a DirHandle as node's: left open by a throw, it is closed when collected
	if _, err := a.newNativeDir(h); err != nil {
		return err
	}
	for {
		enc, size, err := a.dirOptions(this)
		if err != nil {
			return err
		}
		n, err := size.ToNumber()
		if err != nil {
			return err
		}
		a.at(sDirRecurseRead)
		ents, err := h.read(max(int(n), 1))
		if err != nil {
			return errors.Throw(jsError(a.r, wrap(err, "readdir", "")))
		}
		if len(ents) == 0 {
			break
		}
		result, err := a.direntList(ents, enc)
		if err != nil {
			return err
		}
		process, err := this.Get("processReadResult")
		if err != nil {
			return err
		}
		a.at(sDirRecurseResult)
		if _, err := process.Call(this, path, result); err != nil {
			return err
		}
	}
	a.at(sDirRecurseClose)
	if err := h.close(); err != nil {
		return errors.Throw(jsError(a.r, wrap(err, "closedir", "")))
	}
	return nil
}

// dirSyncCheck is readSync's and closeSync's start: not closed, nothing in flight, their errors
// made at closedAt and concurrentAt.
func (a *api) dirSyncCheck(this js.Value, closedAt, concurrentAt fsite) error {
	closed, err := a.dirField(this, dirClosedField, "#closed")
	if err != nil {
		return err
	}
	if closed.StrictEquals(a.val(true)) {
		a.at(closedAt)
		return a.dirClosedErr()
	}
	queue, err := this.GetPrivate(dirQueueField)
	if err != nil {
		return err
	}
	if !queue.IsNull() {
		a.at(concurrentAt)
		return a.dirConcurrentErr()
	}
	return nil
}

// dirReadSync is readSync().
func (a *api) dirReadSync(this js.Value) (js.Value, error) {
	if err := a.dirSyncCheck(this, sDirReadSyncClosed, sDirReadSyncConcurrent); err != nil {
		return js.Value{}, err
	}
	dirent, ok, err := a.dirShift(this)
	if err != nil {
		return js.Value{}, err
	}
	if ok {
		a.at(sDirReadSyncRecurse)
		return dirent, a.dirRecurse(this, dirent)
	}
	handle, err := this.GetPrivate(dirHandleField)
	if err != nil {
		return js.Value{}, err
	}
	enc, size, err := a.dirOptions(this)
	if err != nil {
		return js.Value{}, err
	}
	read, err := handle.Get("read")
	if err != nil {
		return js.Value{}, err
	}
	a.at(sDirReadSyncRead)
	result, err := read.Call(handle, enc, size)
	if err != nil || result.IsNull() {
		return result, err
	}
	process, err := this.Get("processReadResult")
	if err != nil {
		return js.Value{}, err
	}
	path, err := this.GetPrivate(dirPathField)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sDirReadSyncResult)
	if _, err := process.Call(this, path, result); err != nil {
		return js.Value{}, err
	}
	a.at(sDirReadSyncRecurseNew)
	return a.dirNext(this)
}

// dirClose is close([callback]): a promise without a callback.
func (a *api) dirClose(this, cb js.Value) (js.Value, error) {
	if cb.IsUndefined() {
		closed, err := a.dirField(this, dirClosedField, "#closed")
		if err != nil {
			return js.Value{}, err
		}
		if closed.StrictEquals(a.val(true)) {
			a.at(sDirCloseClosedPromise)
			e, ok := caught(a.dirClosedErr())
			if !ok {
				return js.Value{}, a.dirClosedErr()
			}
			p, err := a.r.NewPendingPromise()
			if err != nil {
				return js.Value{}, err
			}
			return p, a.r.RejectPromise(p, e)
		}
		a.at(sDirClosePromisified)
		return a.dirClosePromisified(this)
	}
	a.at(sDirCloseCallback)
	if err := errors.ValidateFunction(a.r, cb, "callback"); err != nil {
		return js.Value{}, err
	}
	closed, err := a.dirField(this, dirClosedField, "#closed")
	if err != nil {
		return js.Value{}, err
	}
	if closed.StrictEquals(a.val(true)) {
		a.at(sDirCloseClosed)
		e, ok := caught(a.dirClosedErr())
		if !ok {
			return js.Value{}, a.dirClosedErr()
		}
		return js.Value{}, a.nextTick(cb, e)
	}
	queue, err := this.GetPrivate(dirQueueField)
	if err != nil {
		return js.Value{}, err
	}
	if !queue.IsNull() {
		data, err := a.r.NewArray(this, a.val(dirOpClose), a.val(false), cb)
		if err != nil {
			return js.Value{}, err
		}
		op, err := a.dir.opT.New(data)
		if err != nil {
			return js.Value{}, err
		}
		_, err = a.dir.push.Call(js.Value{}, queue, op)
		return js.Value{}, err
	}
	if err := this.SetPrivate(dirClosedField, a.val(true)); err != nil {
		return js.Value{}, err
	}
	req, err := a.newReq(cb)
	if err != nil {
		return js.Value{}, err
	}
	handle, err := this.GetPrivate(dirHandleField)
	if err != nil {
		return js.Value{}, err
	}
	close, err := handle.Get("close")
	if err != nil {
		return js.Value{}, err
	}
	a.at(sDirCloseHandle)
	_, err = close.Call(handle, req)
	return js.Value{}, err
}

// dirCloseSync is closeSync().
func (a *api) dirCloseSync(this js.Value) error {
	if err := a.dirSyncCheck(this, sDirCloseSyncClosed, sDirCloseSyncConcurrent); err != nil {
		return err
	}
	if err := this.SetPrivate(dirClosedField, a.val(true)); err != nil {
		return err
	}
	handle, err := this.GetPrivate(dirHandleField)
	if err != nil {
		return err
	}
	close, err := handle.Get("close")
	if err != nil {
		return err
	}
	a.at(sDirCloseSyncHandle)
	_, err = close.Call(handle)
	return err
}

// ── entries(): try { while (result = await read) yield result } finally { await close } ─────────

func (a *api) dirEntriesResume(g js.Value, c agen.Completion) error {
	if agen.IntField(g, agen.MPhase) == 0 || c.Type == agen.CompNormal {
		return a.dirEntriesRead(g)
	}
	return a.dirEntriesFinally(g, c)
}

func (a *api) dirEntriesStep(g js.Value, phase int, ok bool, v js.Value) error {
	m := a.fh.m
	if phase == dePhClose {
		if !ok {
			return m.Finish(g, agen.Throwing(v))
		}
		f := g.Fields()
		t, _ := f.Number(deCompType)
		return m.Finish(g, agen.Completion{Type: int(t), Value: f.Get(deCompValue)})
	}
	switch {
	case !ok:
		return a.dirEntriesFinally(g, agen.Throwing(v))
	case v.IsNull():
		return a.dirEntriesFinally(g, agen.Normal(js.Value{}))
	}
	return m.Yield(g, v)
}

func (a *api) dirEntriesRead(g js.Value) error {
	p, err := a.dirReadPromisified(g.Fields().Get(deDir))
	if err != nil {
		c, err := agen.Thrown(err)
		if err != nil {
			return err
		}
		return a.dirEntriesFinally(g, c)
	}
	return a.fh.m.Await(g, p, dePhRead)
}

func (a *api) dirEntriesFinally(g js.Value, c agen.Completion) error {
	f := g.Fields()
	f.SetNumber(deCompType, float64(c.Type))
	if err := f.Set(deCompValue, c.Value); err != nil {
		return err
	}
	p, err := a.dirClosePromisified(f.Get(deDir))
	if err != nil {
		return a.fh.m.FinishErr(g, err)
	}
	return a.fh.m.Await(g, p, dePhClose)
}

// ── opendir ─────────────────────────────────────────────────────────────────────────────────────

// opendirArgs is opendir's and opendirSync's path, validated, and options.
func (a *api) opendirArgs(path, options js.Value, pathAt, optionsAt fsite) (js.Value, string, js.Value, error) {
	a.at(pathAt)
	pv, err := a.toPathIfFileURL(path)
	if err != nil {
		return js.Value{}, "", js.Value{}, err
	}
	p, err := a.validatedPath(pv, "path")
	if err != nil {
		return js.Value{}, "", js.Value{}, err
	}
	a.at(optionsAt)
	o, err := a.getOptions(options, a.options("encoding", "utf8"))
	return pv, p, o, err
}

// opendir is fs.opendir(path[, options], callback).
func (a *api) opendir(c js.FunctionCall) (js.Value, error) {
	options, cb := c.Argument(1), c.Argument(2)
	if options.IsFunction() {
		cb = options
	}
	if err := errors.ValidateFunction(a.r, cb, "callback"); err != nil {
		return js.Value{}, err
	}
	pv, p, o, err := a.opendirArgs(c.Argument(0), options, sOpendirPath, sOpendirOptions)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sOpendir)
	cb, pv, o = cb.Keep(), pv.Keep(), o.Keep()
	return js.Value{}, a.b.later(func() (any, error) {
		h, err := a.b.openDir(p)
		return h, wrap(err, "opendir", p)
	}, func(res any, werr error) error {
		if werr != nil {
			e, err := a.errValue(werr)
			if err != nil {
				return err
			}
			return a.complete(viaOpendir.err, cb, e)
		}
		handle, err := a.newNativeDir(res.(*nativeDir))
		if err != nil {
			return err
		}
		req, err := a.reqObject()
		if err != nil {
			return err
		}
		return a.in(sOpendirCallbackDir, req, func() error {
			d, err := a.r.New(a.dir.ctor, handle, pv, o)
			if err != nil {
				return err
			}
			a.at(sOpendirCallbackOk)
			return call(cb, a.null(), d)
		})
	})
}

// opendirSync is fs.opendirSync(path[, options]).
func (a *api) opendirSync(c js.FunctionCall) (js.Value, error) {
	pv, p, o, err := a.opendirArgs(c.Argument(0), c.Argument(1), sOpendirSyncPath, sOpendirSyncOptions)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sOpendirSync)
	h, err := a.b.openDir(p)
	if err != nil {
		return js.Value{}, errors.Throw(jsError(a.r, wrap(err, "opendir", "")))
	}
	handle, err := a.newNativeDir(h)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sOpendirSyncDir)
	return a.r.New(a.dir.ctor, handle, pv, o)
}

// pOpendir is fs.promises.opendir: promisify(opendir), its callback after the arguments given.
func (a *api) pOpendir(c js.FunctionCall) (js.Value, error) {
	return a.promisified(js.Value{}, func(cb js.Value) error {
		return a.in(sOpendirCallback, c.This, func() error {
			_, err := a.opendir(js.FunctionCall{This: c.This, Arguments: append(append([]js.Value(nil), c.Arguments...), cb)})
			return err
		})
	})
}
