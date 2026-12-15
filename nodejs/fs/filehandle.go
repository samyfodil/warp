package fs

import (
	stderrors "errors"
	"math"
	"strconv"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/agen"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
	"github.com/samyfodil/warp/nodejs/internal/warning"
)

// FileHandle (lib/internal/fs/promises.js) is an EventEmitter whose state is in symbol-keyed
// properties, as node's is: the native handle (kHandle), its descriptor (kFd, -1 from the close
// on), the references its operations hold (kRefs) and the close under way (kClosePromise). The
// native handle is node_file.cc's FileHandle (nativeHandle).

type fhKeys struct {
	kHandle, kFd, kRefs, kClosePromise, kCloseResolve, kCloseReject, kLocked, kRef, kUnref js.Value
	kTransfer, kTransferList, kDeserialize, transferMode                                   js.Value
}

// fhState is what FileHandle makes once.
type fhState struct {
	keys                   fhKeys
	native, closeReq       js.Value // the native handle's prototype; a close request's
	closeDone, finally     js.Value // (p, err) settling a close's promise; SafePromisePrototypeFinally
	closeT, executorT      *js.FunctionTemplate
	clearCloseT, clearAllT *js.FunctionTemplate
	gcWarnT, gcFailT       *js.FunctionTemplate
	gcWarned               bool // DEP0137 went out
	m                      *agen.Machines
	kFsCall, kReadFH       int
	kWriteFH, kPathOp      int
	kGoAsync               int
	conts                  map[int]func(ok bool, v js.Value) error // asyncCall's continuations
	nextCont               int

	symIterator, symAsyncIterator        js.Value
	arrayPush, arrayJoin                 js.Value // the primordials
	bufferCtor, bufferFrom, bufferConcat js.Value
	stringDecoder                        js.Value // made on first use

	handleErrorFromBinding js.Value
	rejectWith             js.Value // (p, e) rejecting p with e
	unawaited              js.Value // a pending promise nothing reacts to, where an async trace ends
}

// promiseStatic is Promise[method](v).
func (a *api) promiseStatic(method string, v js.Value) (js.Value, error) {
	g, err := a.r.GlobalObject()
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := g.Get("Promise")
	if err != nil {
		return js.Value{}, err
	}
	f, err := ctor.Get(method)
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(ctor, v)
}

// async is an async function's promise of what fn returns: a thrown exception rejects it, and a
// returned thenable is adopted.
func (a *api) async(fn func() (js.Value, error)) (js.Value, error) {
	p, err := a.r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	v, err := fn()
	if err != nil {
		var ex *js.Exception
		if !stderrors.As(err, &ex) {
			return js.Value{}, err
		}
		return p, a.r.RejectPromise(p, ex.Value())
	}
	return p, a.r.ResolvePromise(p, v)
}

// promised runs binding op name off the loop, a promise of pick(result), which its failure rejects
// as the await of the async function at at does (rejectAwaited); a zero at is no async function's.
func (a *api) promised(name string, at awaited, pick func(res any) (js.Value, error), args ...any) (js.Value, error) {
	var chain []awaited
	if at.site != 0 {
		chain = []awaited{at}
	}
	return a.promisedVia(name, chain, nil, pick, args...)
}

// awaitAt is the async function at its await at s, called with this.
func awaitAt(s fsite, this js.Value) awaited { return awaited{site: s, this: this} }

// promisedVia is promised with the binding's failure rejecting through chain (rejectAwaited), or
// through which(chain, failure) when which is not nil.
func (a *api) promisedVia(name string, chain []awaited, which func([]awaited, error) []awaited, pick func(res any) (js.Value, error), args ...any) (js.Value, error) {
	p, err := a.r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	kept := p.Keep()
	for i := range chain {
		chain[i].this, chain[i].promise = chain[i].this.Keep(), chain[i].promise.Keep()
	}
	_, err = a.run(name, func(res any, werr error) error {
		if werr != nil {
			e, err := a.errValue(werr)
			if err != nil {
				return err
			}
			if which != nil {
				return a.rejectAwaited(kept, e, which(chain, werr)...)
			}
			return a.rejectAwaited(kept, e, chain...)
		}
		v, err := pick(res)
		if err != nil {
			var ex *js.Exception
			if stderrors.As(err, &ex) {
				return a.r.RejectPromise(kept, ex.Value())
			}
			return err
		}
		return a.r.ResolvePromise(kept, v)
	}, args...)
	return p, err
}

func (a *api) none(any) (js.Value, error) { return js.Value{}, nil }

// count is a read or write's result: n || 0.
func (a *api) count(res any) (js.Value, error) {
	v, err := a.b.toJS(res)
	if err != nil || !v.ToBoolean() {
		return a.val(0), err
	}
	return v, nil
}

// rejected is the promise an async function's body that threw err returns.
func (a *api) rejected(err error) (js.Value, error) {
	var ex *js.Exception
	if !stderrors.As(err, &ex) {
		return js.Value{}, err
	}
	return a.promiseStatic("reject", ex.Value())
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

// isFileHandle is v instanceof FileHandle.
func (a *api) isFileHandle(v js.Value) (bool, error) {
	if !v.IsObject() {
		return false, nil
	}
	return a.r.InstanceOf(v, a.fileHandle)
}

// newFileHandle is new FileHandle(native).
func (a *api) newFileHandle(native js.Value) (js.Value, error) {
	return a.r.New(a.fileHandle, native)
}

// invokeKey is o[key]().
func (a *api) invokeKey(o, key js.Value) error {
	f, err := o.GetKey(key)
	if err != nil {
		return err
	}
	_, err = f.Call(o)
	return err
}

// ── the native handle ───────────────────────────────────────────────────────────────────────────

// nativeHandle is node_file.cc's FileHandle: the binding's descriptor until it is closed or released,
// an async resource (FILEHANDLE) until its object is collected, which closes a descriptor the
// program left open.
type nativeHandle struct {
	fd              int
	closing, closed bool
	wrap            *eventloop.AsyncWrap
}

// AsyncWrap is the handle's async resource, for AsyncWrap.prototype's methods.
func (h *nativeHandle) AsyncWrap() *eventloop.AsyncWrap { return h.wrap }

// fhClosing is the native handle's kClosingPromiseSlot: the promise of its close, from the close
// on.
var fhClosing = js.NewPrivate("filehandle_closing_promise")

func (a *api) nativeOf(v js.Value) (*nativeHandle, error) {
	if d, ok := a.r.HostData(v); ok {
		if h, ok := d.(*nativeHandle); ok {
			return h, nil
		}
	}
	return nil, a.r.ThrowTypeError("Illegal invocation")
}

// installNativeHandle makes the native FileHandle's class and its close request's, on
// AsyncWrap.prototype as node's are; the handle's own methods come before its constructor, as a
// template's prototype has them.
func (a *api) installNativeHandle() error {
	r, s := a.r, a.fh
	asyncProto, err := streambase.AsyncWrapPrototype(r)
	if err != nil {
		return err
	}
	illegal := func(js.FunctionCall) (js.Value, error) { return js.Value{}, r.ThrowTypeError("Illegal constructor") }
	ctor, err := goutil.Class(r, "FileHandle", 0, r.NewScopedFunction, illegal)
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
	if err := proto.Delete("constructor"); err != nil {
		return err
	}
	for _, m := range []struct {
		name string
		fn   func(h *nativeHandle, this js.Value) (js.Value, error)
	}{
		{"close", a.nativeClose},
		{"releaseFD", func(h *nativeHandle, _ js.Value) (js.Value, error) {
			h.closing, h.closed, h.fd = false, true, -1
			return js.Value{}, nil
		}},
	} {
		fn := m.fn
		f, err := r.NewScopedMethod(m.name, 0, func(c js.FunctionCall) (js.Value, error) {
			h, err := a.nativeOf(c.This)
			if err != nil {
				return js.Value{}, err
			}
			return fn(h, c.This)
		})
		if err != nil {
			return err
		}
		if err := proto.DefineDataProperty(m.name, f, true, false, true); err != nil {
			return err
		}
	}
	getFd, err := r.NewScopedMethod("get fd", 0, func(c js.FunctionCall) (js.Value, error) {
		h, err := a.nativeOf(c.This)
		if err != nil {
			return js.Value{}, err
		}
		return a.val(h.fd), nil
	})
	if err != nil {
		return err
	}
	if err := proto.DefineAccessorProperty("fd", getFd, js.Value{}, false, true); err != nil {
		return err
	}
	if err := proto.DefineDataProperty("constructor", ctor, true, false, true); err != nil {
		return err
	}
	s.native = proto.Keep()

	reqCtor, err := goutil.Class(r, "FileHandleCloseReq", 0, r.NewScopedFunction, illegal)
	if err != nil {
		return err
	}
	if s.closeReq, err = reqCtor.Get("prototype"); err != nil {
		return err
	}
	if err := s.closeReq.SetPrototype(asyncProto); err != nil {
		return err
	}
	s.closeReq = s.closeReq.Keep()
	closeDone, err := r.NewScopedMethod("", 2, func(c js.FunctionCall) (js.Value, error) {
		if e := c.Argument(1); !e.IsUndefined() {
			return js.Value{}, r.RejectPromise(c.Argument(0), e)
		}
		return js.Value{}, r.ResolvePromise(c.Argument(0), js.Value{})
	})
	if err != nil {
		return err
	}
	s.closeDone = closeDone.Keep()
	if s.gcWarnT, err = r.NewFunctionTemplate("", 0, a.gcWarning); err != nil {
		return err
	}
	s.gcFailT, err = r.NewFunctionTemplate("", 0, func(c js.FunctionCall) (js.Value, error) {
		e, err := c.Data.GetIndex(0)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, r.Throw(e)
	})
	return err
}

// newNativeHandle is the native handle of fd, an open descriptor of the binding's.
func (a *api) newNativeHandle(fd int) (js.Value, error) {
	h := &nativeHandle{fd: fd}
	obj, err := a.r.NewHostObject(a.fh.native, h)
	if err != nil {
		return js.Value{}, err
	}
	loop := eventloop.Get(a.r)
	if loop == nil {
		return obj, nil
	}
	if h.wrap, err = loop.NewAsyncWrap(obj, eventloop.Provider("FILEHANDLE")); err != nil {
		return js.Value{}, err
	}
	h.wrap.MakeWeak()
	return obj, loop.OnCollect(obj, func() error { return a.collectHandle(loop, h) })
}

// nativeClose is FileHandle::ClosePromise: the descriptor closed off the loop by a close request
// (FILEHANDLECLOSEREQ), whose callback scope settles the promise; a second call has the first's
// promise.
func (a *api) nativeClose(h *nativeHandle, this js.Value) (js.Value, error) {
	r := a.r
	if p, err := this.GetPrivate(fhClosing); err != nil || p.IsPromise() {
		return p, err
	}
	if h.closed || h.closing {
		return js.Value{}, errors.Coded(r, "Error", "ERR_INVALID_STATE", "Invalid state: The FileHandle is closed")
	}
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	h.closing = true
	if err := this.SetPrivate(fhClosing, p); err != nil {
		return js.Value{}, err
	}
	loop := eventloop.Get(r)
	if loop == nil {
		_, err := a.run("close", func(_ any, werr error) error {
			h.closing, h.closed, h.fd = false, true, -1
			return a.settleClose(werr, func(e js.Value) error {
				_, err := a.fh.closeDone.Call(js.Value{}, p, e)
				return err
			})
		}, h.fd)
		return p, err
	}
	req, err := r.NewObjectWithPrototype(a.fh.closeReq)
	if err != nil {
		return js.Value{}, err
	}
	if err := req.SetPrivate(fhClosing, p); err != nil {
		return js.Value{}, err
	}
	w, err := loop.NewAsyncWrap(req, eventloop.Provider("FILEHANDLECLOSEREQ"))
	if err != nil {
		return js.Value{}, err
	}
	untrack := loop.TrackRequestWrap(w)
	_, err = a.run("close", func(_ any, werr error) error {
		h.closing, h.closed, h.fd = false, true, -1
		untrack()
		req := w.Object()
		p, err := req.GetPrivate(fhClosing)
		if err != nil {
			return err
		}
		err = a.settleClose(werr, func(e js.Value) error {
			_, err := loop.MakeCallback(w, req, a.fh.closeDone, p, e)
			return err
		})
		w.MakeWeak()
		if derr := loop.EmitDestroy(w.ID); err == nil {
			err = derr
		}
		return err
	}, h.fd)
	return p, err
}

// settleClose settles a close with werr's UVException, or with no error.
func (a *api) settleClose(werr error, settle func(e js.Value) error) error {
	var e js.Value
	if werr != nil {
		var err error
		if e, err = a.errValue(werr); err != nil {
			return err
		}
	}
	return settle(e)
}

// collectHandle is the native handle's destructor: its destroy hook, and the descriptor the
// program left open closed at once, as FileHandle::Close does, with node's warning from an unref'd
// immediate, or the close's error thrown from one.
func (a *api) collectHandle(loop *eventloop.EventLoop, h *nativeHandle) error {
	if h.wrap != nil {
		if err := loop.EmitDestroy(h.wrap.ID); err != nil {
			return err
		}
	}
	if h.closed || h.closing {
		return nil
	}
	fd := h.fd
	cerr := a.b.closeFD(fd)
	h.closed, h.fd = true, -1
	if cerr != nil {
		e, err := a.errValue(&fsError{err: cerr, syscall: "close",
			msg: "Closing file descriptor " + strconv.Itoa(fd) + " on garbage collection failed"})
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
	data, err := a.r.NewArray(a.val(fd))
	if err != nil {
		return err
	}
	f, err := a.fh.gcWarnT.New(data)
	if err != nil {
		return err
	}
	return loop.SetUnrefImmediate(f)
}

func (a *api) gcWarning(c js.FunctionCall) (js.Value, error) {
	fd, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	if err := warning.Plain(a.r, "Closing file descriptor "+fd.String()+" on garbage collection"); err != nil {
		return js.Value{}, err
	}
	if a.fh.gcWarned {
		return js.Value{}, nil
	}
	a.fh.gcWarned = true
	return js.Value{}, warning.Emit(a.r, "Closing a FileHandle object on garbage collection is deprecated. "+
		"Please close FileHandle objects explicitly using FileHandle.prototype.close(). In the future, an error "+
		"will be thrown if a file descriptor is closed during garbage collection.", "DeprecationWarning", "DEP0137")
}

// ── FileHandle ──────────────────────────────────────────────────────────────────────────────────

func (a *api) installFileHandle() error {
	r := a.r
	a.fh = &fhState{}
	s, k := a.fh, &a.fh.keys
	for _, sym := range []struct {
		dst  *js.Value
		desc string
	}{{&k.kHandle, "kHandle"}, {&k.kFd, "kFd"}, {&k.kRefs, "kRefs"}, {&k.kClosePromise, "kClosePromise"},
		{&k.kCloseResolve, "kCloseResolve"}, {&k.kCloseReject, "kCloseReject"}, {&k.kLocked, "kLocked"},
		{&k.kRef, "kRef"}, {&k.kUnref, "kUnref"}} {
		v, err := r.NewSymbol(sym.desc)
		if err != nil {
			return err
		}
		*sym.dst = v.Keep()
	}
	syms, err := builtin.Binding(r, "symbols")
	if err != nil {
		return err
	}
	for _, sym := range []struct {
		dst  *js.Value
		name string
	}{{&k.kTransfer, "messaging_transfer_symbol"}, {&k.kTransferList, "messaging_transfer_list_symbol"},
		{&k.kDeserialize, "messaging_deserialize_symbol"}} {
		v, err := syms.Get(sym.name)
		if err != nil {
			return err
		}
		*sym.dst = v.Keep()
	}
	mode, err := builtin.PrivateSymbol(r, "transfer_mode_private_symbol")
	if err != nil {
		return err
	}
	k.transferMode = mode.Keep()
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	finally, err := prim.Get("SafePromisePrototypeFinally")
	if err != nil {
		return err
	}
	s.finally = finally.Keep()
	if err := a.installNativeHandle(); err != nil {
		return err
	}
	if err := a.installMachines(); err != nil {
		return err
	}
	if s.closeT, err = r.NewFunctionTemplate("close", 0, a.fhClose); err != nil {
		return err
	}
	if s.executorT, err = r.NewFunctionTemplate("", 2, func(c js.FunctionCall) (js.Value, error) {
		if err := c.Data.SetKey(k.kCloseResolve, c.Argument(0)); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, c.Data.SetKey(k.kCloseReject, c.Argument(1))
	}); err != nil {
		return err
	}
	if s.clearCloseT, err = r.NewFunctionTemplate("", 0, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, c.Data.SetKey(k.kClosePromise, js.Value{})
	}); err != nil {
		return err
	}
	if s.clearAllT, err = r.NewFunctionTemplate("", 0, func(c js.FunctionCall) (js.Value, error) {
		for _, key := range []js.Value{k.kClosePromise, k.kCloseReject, k.kCloseResolve} {
			if err := c.Data.SetKey(key, js.Value{}); err != nil {
				return js.Value{}, err
			}
		}
		return js.Value{}, nil
	}); err != nil {
		return err
	}

	events, err := a.require("events")
	if err != nil {
		return err
	}
	ctor, err := goutil.Class(r, "FileHandle", 1, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		this := c.This
		if _, err := events.Call(this); err != nil {
			return js.Value{}, err
		}
		closeFn, err := s.closeT.New(this)
		if err != nil {
			return js.Value{}, err
		}
		if err := this.Set("close", closeFn); err != nil {
			return js.Value{}, err
		}
		if err := this.SetKeyValue(k.transferMode, a.val(1)); err != nil {
			return js.Value{}, err
		}
		handle := c.Argument(0)
		fd := a.val(-1)
		if handle.ToBoolean() {
			if fd, err = handle.Get("fd"); err != nil {
				return js.Value{}, err
			}
		}
		for _, kv := range []struct{ k, v js.Value }{{k.kHandle, handle}, {k.kFd, fd}, {k.kRefs, a.val(1)}, {k.kClosePromise, a.null()}} {
			if err := this.SetKey(kv.k, kv.v); err != nil {
				return js.Value{}, err
			}
		}
		return js.Value{}, nil
	})
	if err != nil {
		return err
	}
	if err := goutil.Extends(ctor, events); err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	a.fileHandle, a.fileHandleProto = ctor.Keep(), proto.Keep()

	asyncDispose, err := a.asyncDisposeSymbol()
	if err != nil {
		return err
	}
	type method struct {
		key    any
		name   string
		length int
		fn     js.Func
		site   fsite // where its frame starts; 0 for none
	}
	// call is the method key returning the fsCall of node's function name of a handle, fn, in its
	// frame from s.
	call := func(key string, length int, name string, s fsite, fn func(this js.Value, args []js.Value) (js.Value, error)) method {
		return method{key, key, length, func(c js.FunctionCall) (js.Value, error) {
			return a.fsCall(name, c.This, func() (js.Value, error) { return fn(c.This, c.Arguments) })
		}, s}
	}
	methods := []method{
		{"getAsyncId", "getAsyncId", 0, func(c js.FunctionCall) (js.Value, error) {
			h, err := c.This.GetKey(k.kHandle)
			if err != nil {
				return js.Value{}, err
			}
			return a.invoke(h, "getAsyncId")
		}, 0},
		call("appendFile", 2, "writeFile", sFhAppendFile, a.hWriteFile),
		call("chmod", 1, "fchmod", sFhChmod, a.hChmod),
		call("chown", 2, "fchown", sFhChown, a.hChown),
		call("datasync", 0, "fdatasync", sFhDatasync, a.hFdOp("fdatasync", sPFdatasync)),
		call("sync", 0, "fsync", sFhSync, a.hFdOp("fsync", sPFsync)),
		call("read", 4, "read", sFhRead, a.hRead),
		call("readv", 2, "readv", sFhReadv, a.hReadv),
		call("readFile", 1, "readFile", sFhReadFile, func(this js.Value, args []js.Value) (js.Value, error) {
			return inV(a, sPReadFileOptions, js.Value{}, func() (js.Value, error) {
				return a.promisesReadFile(js.Value{}, this, arg(args, 0))
			})
		}),
		{"readLines", "readLines", 0, a.fhReadLines, 0},
		call("stat", 1, "fstat", sFhStat, a.hStat),
		call("truncate", 0, "ftruncate", sFhTruncate, a.hTruncate),
		call("utimes", 2, "futimes", sFhUtimes, a.hUtimes),
		call("write", 4, "write", sFhWrite, a.hWrite),
		call("writev", 2, "writev", sFhWritev, a.hWritev),
		call("writeFile", 2, "writeFile", sFhWriteFile, a.hWriteFile),
		{asyncDispose, "[Symbol.asyncDispose]", 0, func(c js.FunctionCall) (js.Value, error) {
			return a.async(func() (js.Value, error) { return a.invoke(c.This, "close") })
		}, 0},
		{"readableWebStream", "readableWebStream", 0, a.fhReadableWebStream, 0},
		{"createReadStream", "createReadStream", 0, a.fhCreateReadStream, sFhCreateReadStream},
		{"createWriteStream", "createWriteStream", 0, a.fhCreateWriteStream, sFhCreateWriteStream},
		{k.kTransfer, "[messaging_transfer_symbol]", 0, a.fhTransfer, 0},
		{k.kTransferList, "[messaging_transfer_list_symbol]", 0, func(c js.FunctionCall) (js.Value, error) {
			h, err := c.This.GetKey(k.kHandle)
			if err != nil {
				return js.Value{}, err
			}
			return r.NewArray(h)
		}, 0},
		{k.kDeserialize, "[messaging_deserialize_symbol]", 1, func(c js.FunctionCall) (js.Value, error) {
			h, err := c.Argument(0).Get("handle")
			if err != nil {
				return js.Value{}, err
			}
			fd, err := h.Get("fd")
			if err != nil {
				return js.Value{}, err
			}
			if err := c.This.SetKey(k.kHandle, h); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, c.This.SetKey(k.kFd, fd)
		}, 0},
		{k.kRef, "[kRef]", 0, a.fhRef, 0},
		{k.kUnref, "[kUnref]", 0, a.fhUnref, 0},
	}
	for i, m := range methods {
		var f js.Value
		var err error
		if m.site != 0 {
			f, err = a.framedFn(r.NewScopedMethod, m.name, m.length, m.site, m.fn)
		} else {
			f, err = r.NewScopedMethod(m.name, m.length, m.fn)
		}
		if err != nil {
			return err
		}
		if err := proto.DefineDataProperty(m.key, f, true, false, true); err != nil {
			return err
		}
		if i == 0 {
			getFd, err := r.NewScopedMethod("get fd", 0, func(c js.FunctionCall) (js.Value, error) {
				return c.This.GetKey(k.kFd)
			})
			if err != nil {
				return err
			}
			if err := proto.DefineAccessorProperty("fd", getFd, js.Value{}, false, true); err != nil {
				return err
			}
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

// numberKey is this[key] as a number.
func (a *api) numberKey(this, key js.Value) (float64, error) {
	v, err := this.GetKey(key)
	if err != nil {
		return 0, err
	}
	return v.ToNumber()
}

// fhClose is an instance's own close, an arrow function of the instance (its data).
func (a *api) fhClose(c js.FunctionCall) (js.Value, error) {
	this, s, k := c.Data, a.fh, &a.fh.keys
	fd, err := this.GetKey(k.kFd)
	if err != nil {
		return js.Value{}, err
	}
	if fd.StrictEquals(a.val(-1)) {
		return a.promiseStatic("resolve", js.Value{})
	}
	if p, err := this.GetKey(k.kClosePromise); err != nil || p.ToBoolean() {
		return p, err
	}
	refs, err := a.numberKey(this, k.kRefs)
	if err != nil {
		return js.Value{}, err
	}
	refs--
	if err := this.SetKey(k.kRefs, a.val(refs)); err != nil {
		return js.Value{}, err
	}
	var p, onFinally js.Value
	if refs == 0 {
		if err := this.SetKey(k.kFd, a.val(-1)); err != nil {
			return js.Value{}, err
		}
		h, err := this.GetKey(k.kHandle)
		if err != nil {
			return js.Value{}, err
		}
		if p, err = a.invoke(h, "close"); err != nil {
			return js.Value{}, err
		}
		if onFinally, err = s.clearCloseT.New(this); err != nil {
			return js.Value{}, err
		}
	} else {
		exec, err := s.executorT.New(this)
		if err != nil {
			return js.Value{}, err
		}
		g, err := a.r.GlobalObject()
		if err != nil {
			return js.Value{}, err
		}
		ctor, err := g.Get("Promise")
		if err != nil {
			return js.Value{}, err
		}
		if p, err = a.r.New(ctor, exec); err != nil {
			return js.Value{}, err
		}
		if onFinally, err = s.clearAllT.New(this); err != nil {
			return js.Value{}, err
		}
	}
	if p, err = s.finally.Call(js.Value{}, p, onFinally); err != nil {
		return js.Value{}, err
	}
	if err := this.SetKey(k.kClosePromise, p); err != nil {
		return js.Value{}, err
	}
	if _, err := a.invoke(this, "emit", a.val("close")); err != nil {
		return js.Value{}, err
	}
	return this.GetKey(k.kClosePromise)
}

func (a *api) fhRef(c js.FunctionCall) (js.Value, error) {
	k := &a.fh.keys
	refs, err := a.numberKey(c.This, k.kRefs)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, c.This.SetKey(k.kRefs, a.val(refs+1))
}

// fhUnref drops a reference; the last closes the native handle, settling a close that waited.
func (a *api) fhUnref(c js.FunctionCall) (js.Value, error) {
	this, k := c.This, &a.fh.keys
	refs, err := a.numberKey(this, k.kRefs)
	if err != nil {
		return js.Value{}, err
	}
	refs--
	if err := this.SetKey(k.kRefs, a.val(refs)); err != nil {
		return js.Value{}, err
	}
	if refs != 0 {
		return js.Value{}, nil
	}
	if err := this.SetKey(k.kFd, a.val(-1)); err != nil {
		return js.Value{}, err
	}
	h, err := this.GetKey(k.kHandle)
	if err != nil {
		return js.Value{}, err
	}
	p, err := a.invoke(h, "close")
	if err != nil {
		return js.Value{}, err
	}
	resolve, err := this.GetKey(k.kCloseResolve)
	if err != nil {
		return js.Value{}, err
	}
	reject, err := this.GetKey(k.kCloseReject)
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.r.PromiseThen(p, resolve, reject)
	return js.Value{}, err
}

// fhTransfer is [kTransfer]: the native handle moves to the receiver, this handle closed.
func (a *api) fhTransfer(c js.FunctionCall) (js.Value, error) {
	r, this, k := a.r, c.This, &a.fh.keys
	cp, err := this.GetKey(k.kClosePromise)
	if err != nil {
		return js.Value{}, err
	}
	refs, err := a.numberKey(this, k.kRefs)
	if err != nil {
		return js.Value{}, err
	}
	if cp.ToBoolean() || refs > 1 {
		dom, err := builtin.Require(r, "internal/per_context/domexception")
		if err != nil {
			return js.Value{}, err
		}
		ctor, err := dom.Get("DOMException")
		if err != nil {
			return js.Value{}, err
		}
		e, err := r.New(ctor, a.val("Cannot transfer FileHandle while in use"), a.val("DataCloneError"))
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, r.Throw(e)
	}
	h, err := this.GetKey(k.kHandle)
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct{ k, v js.Value }{{k.kFd, a.val(-1)}, {k.kHandle, a.null()}, {k.kRefs, a.val(0)}} {
		if err := this.SetKey(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	data, err := a.options("handle", h)()
	if err != nil {
		return js.Value{}, err
	}
	return a.options("data", data, "deserializeInfo", "internal/fs/promises:FileHandle")()
}

// ── fsCall ──────────────────────────────────────────────────────────────────────────────────────

// fsCall is node's fsCall(fn, handle, ...args), an async function, in its frame: the handle's
// checks, then body (fn's, a promise or what it threw) awaited between kRef and kUnref.
func (a *api) fsCall(name string, this js.Value, body func() (js.Value, error)) (js.Value, error) {
	return inV(a, sPFsCallAssert, js.Value{}, func() (js.Value, error) {
		m := a.fh.m
		st, err := m.Async(a.fh.kFsCall, fcFields)
		if err != nil {
			return js.Value{}, err
		}
		p := agen.Field(st, agen.MPromise)
		if err := a.fsCallCheck(name, this); err != nil {
			return p, m.EndErr(st, err)
		}
		a.at(sPFsCallRef)
		if err := a.invokeKey(this, a.fh.keys.kRef); err != nil {
			return p, m.EndErr(st, err)
		}
		if err := st.SetInternalField(fcHandle, this); err != nil {
			return js.Value{}, err
		}
		a.at(sPFsCallBody)
		v, err := body()
		if err != nil {
			if v, err = a.rejected(err); err != nil {
				return js.Value{}, err
			}
		}
		return p, m.AwaitAt(st, v, 0, a.site(sPFsCall), js.Value{})
	})
}

const (
	fcHandle = agen.MFields + iota
	fcEnd
	fcFields = fcEnd - agen.MFields
)

func (a *api) fsCallStep(st js.Value, _ int, ok bool, v js.Value) error {
	m := a.fh.m
	if err := a.in(sPFsCallUnref, js.Value{}, func() error {
		return a.invokeKey(agen.Field(st, fcHandle), a.fh.keys.kUnref)
	}); err != nil {
		return m.EndErr(st, err)
	}
	if !ok {
		return m.End(st, agen.Throwing(v))
	}
	return m.End(st, agen.Normal(v))
}

// fsCallCheck is fsCall's assertion and its "file closed" EBADF, named for the function.
func (a *api) fsCallCheck(name string, this js.Value) error {
	r := a.r
	if this.IsNullish() {
		a.at(sPFsCallRefs)
		return r.ThrowTypeError("Cannot read properties of %s (reading 'Symbol(kRefs)')", this.String())
	}
	refs := js.Value{}
	if this.IsObject() {
		var err error
		if refs, err = this.GetKey(a.fh.keys.kRefs); err != nil {
			return err
		}
	}
	if refs.IsUndefined() {
		return a.internalAssertion("handle must be an instance of FileHandle")
	}
	fd, err := this.Get("fd")
	if err != nil {
		return err
	}
	if !fd.StrictEquals(a.val(-1)) {
		return nil
	}
	a.at(sPFsCallClosed)
	e, err := r.NewError("Error", "file closed")
	if err != nil {
		return err
	}
	if err := e.Set("code", "EBADF"); err != nil {
		return err
	}
	if err := e.Set("syscall", name); err != nil {
		return err
	}
	return r.Throw(e)
}

// handleFd is handle.fd, as node's functions of a FileHandle read it for the binding.
func (a *api) handleFd(handle js.Value) (int, error) {
	v, err := handle.Get("fd")
	if err != nil {
		return 0, err
	}
	n, err := v.ToInteger()
	return int(n), err
}

// ── node's functions of a FileHandle: each an async function's body up to its binding call ──────

// Each runs in the frame of node's function, called with no receiver; its binding call is awaited
// at the function's await, its first call.

func (a *api) hFdOp(op string, await fsite) func(this js.Value, _ []js.Value) (js.Value, error) {
	return func(this js.Value, _ []js.Value) (js.Value, error) {
		return inV(a, await, js.Value{}, func() (js.Value, error) {
			fd, err := a.handleFd(this)
			if err != nil {
				return js.Value{}, err
			}
			return a.promised(op, awaitAt(await, js.Value{}), a.none, fd)
		})
	}
}

func (a *api) hChmod(this js.Value, args []js.Value) (js.Value, error) {
	return inV(a, sPFchmodMode, js.Value{}, func() (js.Value, error) {
		m, err := a.parseFileMode(arg(args, 0), "mode", 0, false)
		if err != nil {
			return js.Value{}, err
		}
		a.at(sPFchmod)
		fd, err := a.handleFd(this)
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("fchmod", awaitAt(sPFchmod, js.Value{}), a.none, fd, m)
	})
}

func (a *api) hChown(this js.Value, args []js.Value) (js.Value, error) {
	return inV(a, sPFchownUid, js.Value{}, func() (js.Value, error) {
		for i, name := range []string{"uid", "gid"} {
			a.at([]fsite{sPFchownUid, sPFchownGid}[i])
			if err := errors.ValidateIntegerIn(a.r, arg(args, i), name, -1, kMaxUserId); err != nil {
				return js.Value{}, err
			}
		}
		a.at(sPFchown)
		fd, err := a.handleFd(this)
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("fchown", awaitAt(sPFchown, js.Value{}), a.none, fd, arg(args, 0), arg(args, 1))
	})
}

func (a *api) hStat(this js.Value, args []js.Value) (js.Value, error) {
	return inV(a, sPFstat, js.Value{}, func() (js.Value, error) {
		fd, err := a.handleFd(this)
		if err != nil {
			return js.Value{}, err
		}
		a.at(sPFstatBigint)
		bigint, err := a.bigintOpt(arg(args, 0))
		if err != nil {
			return js.Value{}, err
		}
		a.at(sPFstat)
		return a.promised("fstat", awaitAt(sPFstat, js.Value{}), func(res any) (js.Value, error) {
			return a.newStats(res.(statVals), bigint)
		}, fd)
	})
}

func (a *api) hTruncate(this js.Value, args []js.Value) (js.Value, error) {
	return inV(a, sPFtruncateLen, js.Value{}, func() (js.Value, error) {
		l := arg(args, 0)
		if l.IsUndefined() {
			l = a.val(0)
		}
		if err := errors.ValidateInteger(a.r, l, "len"); err != nil {
			return js.Value{}, err
		}
		n, _ := l.ToNumber()
		a.at(sPFtruncate)
		fd, err := a.handleFd(this)
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("ftruncate", awaitAt(sPFtruncate, js.Value{}), a.none, fd, math.Max(0, n))
	})
}

func (a *api) hUtimes(this js.Value, args []js.Value) (js.Value, error) {
	return inV(a, sPFutimesAtime, js.Value{}, func() (js.Value, error) {
		at, err := a.toUnixTimestamp(arg(args, 0), "atime")
		if err != nil {
			return js.Value{}, err
		}
		a.at(sPFutimesMtime)
		mt, err := a.toUnixTimestamp(arg(args, 1), "mtime")
		if err != nil {
			return js.Value{}, err
		}
		a.at(sPFutimes)
		fd, err := a.handleFd(this)
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("futimes", awaitAt(sPFutimes, js.Value{}), a.none, fd, at, mt)
	})
}

// hRead is read(handle, bufferOrParams, offset, length, position).
func (a *api) hRead(this js.Value, args []js.Value) (js.Value, error) {
	return inV(a, sPReadOptions, js.Value{}, func() (js.Value, error) { return a.readBody(this, args) })
}

func (a *api) readBody(this js.Value, args []js.Value) (js.Value, error) {
	r := a.r
	buf, offset, length, position := arg(args, 0), arg(args, 1), arg(args, 2), arg(args, 3)
	var err error
	if !buf.IsArrayBufferView() {
		params := buf
		if !params.IsUndefined() {
			if err := errors.ValidateObject(r, params, "options", errors.AllowNullable); err != nil {
				return js.Value{}, err
			}
		}
		if params.IsNullish() {
			params = a.emptyObject
		}
		a.at(sPReadParams)
		if buf, offset, length, position, err = a.readParams(params, js.Value{}, true); err != nil {
			return js.Value{}, err
		}
		a.at(sPReadBuffer)
		if err := a.validateBuffer(buf, "buffer"); err != nil {
			return js.Value{}, err
		}
	}
	if offset.IsObject() {
		a.at(sPReadOffsets)
		if _, offset, length, position, err = a.readParams(offset, buf, false); err != nil {
			return js.Value{}, err
		}
	}
	if offset.IsNullish() {
		offset = a.val(0)
	} else {
		a.at(sPReadOffset)
		if err := errors.ValidateIntegerIn(r, offset, "offset", 0, 1<<53-1); err != nil {
			return js.Value{}, err
		}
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
	if length.StrictEquals(a.val(0)) {
		return a.result("bytesRead", length, "buffer", buf)
	}
	if bl == 0 {
		a.at(sPReadEmpty)
		return js.Value{}, errors.ArgValue(r, "buffer", buf, "is empty and cannot be written")
	}
	off, _ := offset.ToNumber()
	n, _ := length.ToNumber()
	a.at(sPReadLength)
	if err := a.offsetLengthRead(off, n, bl); err != nil {
		return js.Value{}, err
	}
	if position.IsNullish() {
		position = a.val(-1)
	} else {
		a.at(sPReadPosition)
		if err := a.validatePosition(position, "position"); err != nil {
			return js.Value{}, err
		}
	}
	a.at(sPRead)
	fd, err := a.handleFd(this)
	if err != nil {
		return js.Value{}, err
	}
	view, err := a.asBytes(buf)
	if err != nil {
		return js.Value{}, err
	}
	kept := buf.Keep()
	return a.promised("read", awaitAt(sPRead, js.Value{}), func(res any) (js.Value, error) {
		n, err := a.count(res)
		if err != nil {
			return js.Value{}, err
		}
		return a.result("bytesRead", n, "buffer", kept)
	}, fd, view, off, n, positionNumber(position))
}

func (a *api) hReadv(this js.Value, args []js.Value) (js.Value, error) {
	return inV(a, sPReadvBuffers, js.Value{}, func() (js.Value, error) {
		buffers := arg(args, 0)
		if err := a.validateBufferArray(buffers); err != nil {
			return js.Value{}, err
		}
		a.at(sPReadv)
		fd, err := a.handleFd(this)
		if err != nil {
			return js.Value{}, err
		}
		kept := buffers.Keep()
		return a.promised("readv", awaitAt(sPReadv, js.Value{}), func(res any) (js.Value, error) {
			n, err := a.count(res)
			if err != nil {
				return js.Value{}, err
			}
			return a.result("bytesRead", n, "buffers", kept)
		}, fd, buffers, positionOrCurrent(arg(args, 1)))
	})
}

// hWrite is write(handle, buffer, offsetOrOptions, length, position).
func (a *api) hWrite(this js.Value, args []js.Value) (js.Value, error) {
	return inV(a, sPWriteEmpty, js.Value{}, func() (js.Value, error) { return a.writeBody(this, args) })
}

func (a *api) writeBody(this js.Value, args []js.Value) (js.Value, error) {
	r := a.r
	buf, offset, length, position := arg(args, 0), arg(args, 1), arg(args, 2), arg(args, 3)
	if !buf.IsNullish() {
		bl, err := buf.Get("byteLength")
		if err != nil {
			return js.Value{}, err
		}
		if bl.StrictEquals(a.val(0)) {
			return a.result("bytesWritten", a.val(0), "buffer", buf)
		}
	}
	var view js.Value
	var off, n, pos float64
	await := sPWriteView
	if buf.IsArrayBufferView() {
		if offset.IsObject() || offset.IsNull() {
			params := offset
			if params.IsNull() {
				params = a.emptyObject
			}
			a.at(sPWriteParams)
			var err error
			if _, offset, length, position, err = a.readParams(params, buf, false); err != nil {
				return js.Value{}, err
			}
		}
		if offset.IsNullish() {
			offset = a.val(0)
		} else {
			a.at(sPWriteOffset)
			if err := errors.ValidateIntegerIn(r, offset, "offset", 0, 1<<53-1); err != nil {
				return js.Value{}, err
			}
		}
		bl, err := a.byteLengthOpt(buf)
		if err != nil {
			return js.Value{}, err
		}
		off, _ = offset.ToNumber()
		if !length.IsNumber() {
			length = a.val(bl - off)
		}
		n, _ = length.ToNumber()
		pos = positionOrCurrent(position)
		a.at(sPWriteLength)
		if err := a.offsetLengthWrite(off, n, length, bl); err != nil {
			return js.Value{}, err
		}
		if view, err = a.asBytes(buf); err != nil {
			return js.Value{}, err
		}
	} else {
		a.at(sPWriteString)
		if err := a.validateStringAfterView(buf, "buffer"); err != nil {
			return js.Value{}, err
		}
		a.at(sPWriteEncoding)
		if err := a.validateEncoding(buf, length); err != nil {
			return js.Value{}, err
		}
		var err error
		if view, n, err = a.stringBytes(buf, length); err != nil {
			return js.Value{}, err
		}
		pos = positionOrCurrent(offset)
		await = sPWriteStr
	}
	a.at(await)
	fd, err := a.handleFd(this)
	if err != nil {
		return js.Value{}, err
	}
	kept := buf.Keep()
	return a.promised("write", awaitAt(await, js.Value{}), func(res any) (js.Value, error) {
		n, err := a.count(res)
		if err != nil {
			return js.Value{}, err
		}
		return a.result("bytesWritten", n, "buffer", kept)
	}, fd, view, off, n, pos)
}

func (a *api) hWritev(this js.Value, args []js.Value) (js.Value, error) {
	return inV(a, sPWritevBuffers, js.Value{}, func() (js.Value, error) {
		buffers := arg(args, 0)
		if err := a.validateBufferArray(buffers); err != nil {
			return js.Value{}, err
		}
		pos := positionOrCurrent(arg(args, 1))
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
		a.at(sPWritev)
		fd, err := a.handleFd(this)
		if err != nil {
			return js.Value{}, err
		}
		kept := buffers.Keep()
		return a.promised("write", awaitAt(sPWritev, js.Value{}), func(res any) (js.Value, error) {
			n, err := a.count(res)
			if err != nil {
				return js.Value{}, err
			}
			return a.result("bytesWritten", n, "buffers", kept)
		}, fd, b, 0, n, pos)
	})
}

// hWriteFile is writeFile(handle, data, options) for a FileHandle, in writeFile's frame.
func (a *api) hWriteFile(this js.Value, args []js.Value) (js.Value, error) {
	return inV(a, sPWriteFileOptions, js.Value{}, func() (js.Value, error) {
		return a.promisesWriteFile(js.Value{}, this, arg(args, 0), arg(args, 1))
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
	rs, _, err := a.fsStreams()
	if err != nil {
		return js.Value{}, err
	}
	o, err := a.streamOptions(c.This, c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	return a.r.New(rs, js.Value{}, o)
}

func (a *api) fhCreateWriteStream(c js.FunctionCall) (js.Value, error) {
	_, ws, err := a.fsStreams()
	if err != nil {
		return js.Value{}, err
	}
	o, err := a.streamOptions(c.This, c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	return a.r.New(ws, js.Value{}, o)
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
	input, err := a.invoke(c.This, "createReadStream", c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	o, err := a.options("input", input, "crlfDelay", a.val(math.Inf(1)))()
	if err != nil {
		return js.Value{}, err
	}
	return a.r.New(iface, o)
}
