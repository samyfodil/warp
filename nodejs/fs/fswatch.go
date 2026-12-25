package fs

import (
	"runtime"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/agen"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
)

// fs.watch and fs.promises.watch: watchers.js's FSWatcher and watch over the binding's FSEvent
// (fs_event_wrap), which is libuv's uv_fs_event_t, the host's PathWatcher. A recursive watch on a
// host whose libuv watches no tree is recursive_watch.js's (recursivewatch.go).

// nonNativeRecursive is node's choice of recursive_watch.js for a recursive watch: libuv watches
// trees on macOS and Windows only.
const nonNativeRecursive = runtime.GOOS != "darwin" && runtime.GOOS != "windows"

// An FSEvent's state, HandleWrap's: closed until it starts (kClosed), then watching (kInitialized),
// then closing.
const (
	fsevNew = iota
	fsevWatching
	fsevClosing
)

// fsEvent is the binding's FSEvent, a HandleWrap. The host reports on a goroutine of its own; each
// change is posted to the loop, where the handle's onchange gets (status, eventType, filename).
type fsEvent struct {
	a       *api
	loop    *eventloop.EventLoop
	wrap    *eventloop.AsyncWrap
	handle  *eventloop.Handle
	state   int
	userRef bool
	enc     string // the filenames' encoding, as ParseEncoding reads it
	path    string
	stop    func()
	untrack func()
	unhook  func()
}

func (e *fsEvent) AsyncWrap() *eventloop.AsyncWrap { return e.wrap }

func (e *fsEvent) SetRef(ref bool) {
	if e.state != fsevNew {
		e.userRef = ref
		e.syncRef()
	}
}

func (e *fsEvent) HasRef() bool { return e.state == fsevWatching && e.userRef }

func (e *fsEvent) syncRef() {
	if e.HasRef() {
		e.handle.Ref()
	} else {
		e.handle.Unref()
	}
}

// CloseHandle is HandleWrap::Close: nothing unless watching.
func (e *fsEvent) CloseHandle(cb js.Value) error {
	if e.state != fsevWatching {
		return nil
	}
	e.state = fsevClosing
	e.stopWatch()
	e.handle.Close()
	e.unhook()
	return streambase.CloseWrapped(e.a.r, e.loop, e.wrap, cb, e.untrack)
}

func (e *fsEvent) stopWatch() {
	if e.stop != nil {
		e.stop()
		e.stop = nil
	}
}

// start is FSEventWrap::Start: 0, or the failure's errno with the handle closed.
func (e *fsEvent) start(path string, persistent, recursive bool, enc string) (int, error) {
	e.enc, e.state, e.userRef, e.path = enc, fsevWatching, persistent, path
	e.untrack = e.loop.TrackHandleWrap(e.wrap, e, e.HasRef)
	e.unhook = e.loop.AddCleanupHook(e.stopWatch)
	stop, err := e.a.watchPath(path, recursive, e.post)
	if err != nil {
		_, status := uvCode(err)
		return status, e.CloseHandle(js.Value{})
	}
	e.stop = stop
	e.syncRef()
	return 0, nil
}

// post takes a change from the host's goroutine to the loop.
func (e *fsEvent) post(ev hostos.PathEvent) {
	e.handle.Post(func(*js.Runtime) error { return e.changed(ev) })
}

// changed is FSEventWrap::OnEvent: onchange(status, eventType, filename), a rename before a change,
// the name in the watch's encoding or null when the host gives none.
func (e *fsEvent) changed(ev hostos.PathEvent) error {
	if e.state != fsevWatching {
		return nil
	}
	a := e.a
	status, eventType := 0, "change"
	switch {
	case ev.Err != nil:
		_, status = uvCode(ev.Err)
		eventType = ""
	case ev.Rename:
		eventType = "rename"
	}
	filename := a.null()
	if ev.Name != "" {
		var err error
		if filename, err = a.encodeResult(ev.Name, a.val(e.enc)); err != nil {
			return err
		}
	}
	obj := e.wrap.Object()
	onchange, err := obj.Get("onchange")
	if err != nil || !onchange.IsFunction() {
		return err
	}
	_, err = e.loop.MakeCallback(e.wrap, obj, onchange, a.val(status), a.val(eventType), filename)
	return err
}

// watchPath is uv_fs_event_start's watch of path, through the host.
func (a *api) watchPath(path string, recursive bool, events func(hostos.PathEvent)) (func(), error) {
	p, err := a.b.st.Abs(path)
	if err != nil {
		return nil, err
	}
	w, ok := a.b.st.Host.FS.(hostos.PathWatcher)
	if !ok {
		return nil, syscall.ENOSYS
	}
	return w.WatchPath(p, recursive, events)
}

func (a *api) fsEventOf(v js.Value) (*fsEvent, bool) {
	if d, ok := a.r.HostData(v); ok {
		e, ok := d.(*fsEvent)
		return e, ok
	}
	return nil, false
}

func (a *api) newFSEvent(this js.Value) error {
	loop := eventloop.Get(a.r)
	if loop == nil {
		return a.r.ThrowTypeError("FSEvent needs an event loop")
	}
	w, err := loop.NewAsyncWrap(this, eventloop.Provider("FSEVENTWRAP"))
	if err != nil {
		return err
	}
	e := &fsEvent{a: a, loop: loop, wrap: w, handle: loop.NewHandle()}
	e.handle.Unref()
	return a.r.SetHostData(this, e)
}

// fsEventStart is FSEvent.prototype.start(path, persistent, recursive, encoding).
func (a *api) fsEventStart(c js.FunctionCall) (js.Value, error) {
	e, ok := a.fsEventOf(c.This)
	if !ok {
		return js.Value{}, a.r.ThrowTypeError("Illegal invocation")
	}
	if e.state != fsevNew {
		return a.val(uvErrno("EINVAL")), nil
	}
	pv := c.Argument(0)
	u8, err := a.isUint8Array(pv)
	if err != nil {
		return js.Value{}, err
	}
	var path string
	if u8 {
		path = string(buffer.Bytes(a.r, pv))
	} else if path, err = pv.ToString(); err != nil {
		return js.Value{}, err
	}
	isTrue := func(v js.Value) bool { return v.IsBool() && v.ToBoolean() }
	enc := "utf8"
	if v := c.Argument(3); v.IsString() && (v.EqualsString("buffer") || a.isEncoding(v)) {
		enc = v.String()
	}
	status, err := e.start(path, isTrue(c.Argument(1)), isTrue(c.Argument(2)), enc)
	return a.val(status), err
}

// installFSEvent makes internalBinding('fs_event_wrap').FSEvent, and the owner accessor
// watchers.js puts on its prototype.
func (a *api) installFSEvent(ws *watchState) error {
	r := a.r
	handleProto, err := streambase.HandlePrototype(r)
	if err != nil {
		return err
	}
	ctor, err := r.NewScopedAPIConstructor("FSEvent", func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, a.newFSEvent(c.This)
	})
	if err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(handleProto); err != nil {
		return err
	}
	start, err := r.NewScopedMethod("start", 0, a.fsEventStart)
	if err != nil {
		return err
	}
	if err := proto.Set("start", start); err != nil {
		return err
	}
	initialized, err := r.NewScopedMethod("", 0, func(c js.FunctionCall) (js.Value, error) {
		e, ok := a.fsEventOf(c.This)
		if !ok {
			return js.Value{}, r.ThrowTypeError("Illegal invocation")
		}
		return r.Bool(e.state == fsevWatching), nil
	})
	if err != nil {
		return err
	}
	if err := proto.DefineAccessorProperty("initialized", initialized, js.Value{}, false, false); err != nil {
		return err
	}
	get, err := r.NewScopedMethod("get", 0, func(c js.FunctionCall) (js.Value, error) {
		return goutil.Get(r, c.This, a.watch.owner)
	})
	if err != nil {
		return err
	}
	set, err := r.NewScopedMethod("set", 1, func(c js.FunctionCall) (js.Value, error) {
		v := c.Argument(0)
		return v, c.This.SetKey(a.watch.owner, v)
	})
	if err != nil {
		return err
	}
	if err := proto.DefineAccessorProperty("owner", get, set, false, false); err != nil {
		return err
	}
	ws.fsEventCtor = ctor
	return nil
}

// ── FSWatcher ───────────────────────────────────────────────────────────────────────────────────

func (a *api) installFSWatcher(ws *watchState, ee, eeProto js.Value) error {
	r := a.r
	var err error
	if ws.fsOnchange, err = r.NewFunctionTemplate("", 3, a.fsWatcherOnchange); err != nil {
		return err
	}
	if ws.emitClose, err = goutil.ScopedFunction(r, "emitCloseNT", 1, func(c js.FunctionCall) (js.Value, error) {
		return inV(a, sEmitCloseNT, js.Value{}, func() (js.Value, error) { return invoke(c.Argument(0), "emit", a.val("close")) })
	}); err != nil {
		return err
	}
	ctor, err := goutil.ScopedFunction(r, "FSWatcher", 0, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, a.fsWatcherInit(ws, c.This)
	})
	if err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(eeProto); err != nil {
		return err
	}
	if err := ctor.SetPrototype(ee); err != nil {
		return err
	}
	ws.fsWatcher = ctor
	return a.assign(proto, []assigned{
		{ws.kFSWatchStart, 4, a.framed(sFSStartPath, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, a.fsWatcherStart(c.This, c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3))
		})},
		{"start", 0, nil},
		{"close", 0, a.framed(sFSCloseAssert, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, a.fsWatcherClose(ws, c.This)
		})},
		{"ref", 0, func(c js.FunctionCall) (js.Value, error) { return a.fsWatcherRef(c.This, "ref") }},
		{"unref", 0, func(c js.FunctionCall) (js.Value, error) { return a.fsWatcherRef(c.This, "unref") }},
	})
}

// fsWatcherInit is FSWatcher()'s body.
func (a *api) fsWatcherInit(ws *watchState, this js.Value) error {
	if _, err := ws.eeInit(js.FunctionCall{This: this}); err != nil {
		return err
	}
	h, err := a.r.New(ws.fsEventCtor)
	if err != nil {
		return err
	}
	if err := this.Set("_handle", h); err != nil {
		return err
	}
	if err := h.SetKey(ws.owner, this); err != nil {
		return err
	}
	onchange, err := ws.fsOnchange.New(this)
	if err != nil {
		return err
	}
	return h.Set("onchange", onchange)
}

// fsWatcherOnchange is an FSWatcher's handle's onchange(status, eventType, filename): an error
// closes the handle and is emitted, a change is.
func (a *api) fsWatcherOnchange(c js.FunctionCall) (js.Value, error) {
	return inV(a, sFSOnchangeEmit, c.This, func() (js.Value, error) { return a.fsWatcherOnchangeIn(c) })
}

func (a *api) fsWatcherOnchangeIn(c js.FunctionCall) (js.Value, error) {
	self := c.Data
	status, eventType, filename := c.Argument(0), c.Argument(1), c.Argument(2)
	if n, err := status.ToNumber(); err != nil {
		return js.Value{}, err
	} else if !(n < 0) {
		return invoke(self, "emit", a.val("change"), eventType, filename)
	}
	h, err := self.Get("_handle")
	if err != nil {
		return js.Value{}, err
	}
	if !h.IsNull() {
		a.at(sFSOnchangeClose)
		if _, err := invoke(h, "close"); err != nil {
			return js.Value{}, err
		}
		if err := self.Set("_handle", a.null()); err != nil {
			return js.Value{}, err
		}
	}
	a.at(sFSOnchangeError)
	e, err := a.watchError(status, filename, "")
	if err != nil {
		return js.Value{}, err
	}
	a.at(sFSOnchangeEmitErr)
	return invoke(self, "emit", a.val("error"), e)
}

// watchError is watchers.js's new UVException({ errno, syscall: 'watch', path, message }), with
// its filename the path.
func (a *api) watchError(errno, path js.Value, message string) (js.Value, error) {
	ctx, err := a.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		k string
		v js.Value
	}{{"errno", errno}, {"syscall", a.val("watch")}, {"path", path}, {"message", a.val(message)}} {
		if err := ctx.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	ctor, err := a.internalErrors("UVException")
	if err != nil {
		return js.Value{}, err
	}
	e, err := a.r.New(ctor, ctx)
	if err != nil {
		return js.Value{}, err
	}
	return e, e.Set("filename", path)
}

// startError is the UVException of the start's err for filename, ENOSPC's in node's own words.
func (a *api) startError(errno, filename js.Value) error {
	msg := ""
	if n, _ := errno.ToNumber(); int(n) == uvErrno("ENOSPC") {
		msg = "System limit for number of file watchers reached"
	}
	e, err := a.watchError(errno, filename, msg)
	if err != nil {
		return err
	}
	return a.r.Throw(e)
}

// fsHandle is an FSWatcher's _handle, nil when closed, asserted at assertAt to be an FSEvent.
func (a *api) fsHandle(this js.Value, assertAt fsite) (js.Value, bool, error) {
	h, err := this.Get("_handle")
	if err != nil || h.IsNull() {
		return js.Value{}, false, err
	}
	if _, ok := a.fsEventOf(h); !ok {
		a.at(assertAt)
		return js.Value{}, false, a.in(sAssert, js.Value{}, func() error { return a.internalAssertion("handle must be a FSEvent") })
	}
	return h, true, nil
}

// fsWatcherStart is FSWatcher.prototype[kFSWatchStart](filename, persistent, recursive, encoding):
// nothing for a watcher closed or started.
func (a *api) fsWatcherStart(this, filename, persistent, recursive, encoding js.Value) error {
	h, ok, err := a.fsHandle(this, sFSStartAssert)
	if err != nil || !ok {
		return err
	}
	if init, err := h.Get("initialized"); err != nil || init.ToBoolean() {
		return err
	}
	pv, err := a.toPathIfFileURL(filename)
	if err != nil {
		return err
	}
	a.at(sFSStartPath)
	p, err := a.validatedPath(pv, "filename")
	if err != nil {
		return err
	}
	a.at(sFSStartHandle)
	res, err := invoke(h, "start", a.val(a.b.st.NamespacedPath(p)), persistent, recursive, encoding)
	if err != nil || !res.ToBoolean() {
		return err
	}
	a.at(sFSStartError)
	return a.startError(res, pv)
}

// fsWatcherClose is FSWatcher.prototype.close(): its close event follows on the next tick.
func (a *api) fsWatcherClose(ws *watchState, this js.Value) error {
	h, ok, err := a.fsHandle(this, sFSCloseAssert)
	if err != nil || !ok {
		return err
	}
	if init, err := h.Get("initialized"); err != nil || !init.ToBoolean() {
		return err
	}
	a.at(sFSCloseHandle)
	if _, err := invoke(h, "close"); err != nil {
		return err
	}
	if err := this.Set("_handle", a.null()); err != nil {
		return err
	}
	a.at(sFSCloseTick)
	return a.nextTick(ws.emitClose, this)
}

// fsWatcherRef is FSWatcher.prototype.ref and unref.
func (a *api) fsWatcherRef(this js.Value, method string) (js.Value, error) {
	h, err := this.Get("_handle")
	if err != nil {
		return js.Value{}, err
	}
	if h.ToBoolean() {
		if _, err := invoke(h, method); err != nil {
			return js.Value{}, err
		}
	}
	return this, nil
}

// internalAssertion is internal/assert's assert failing with message ("" for none).
func (a *api) internalAssertion(message string) error {
	const suffix = "This is caused by either a bug in Node.js or incorrect usage of Node.js internals.\n" +
		"Please open an issue with this stack trace at https://github.com/nodejs/node/issues\n"
	if message != "" {
		message += "\n"
	}
	return errors.Coded(a.r, "Error", "ERR_INTERNAL_ASSERTION", message+suffix)
}

// listenOptions is the options of an abort listener node keeps from stopping: { __proto__: null,
// once, [kResistStopPropagation]: true }.
func (a *api) listenOptions(ws *watchState, once bool) (js.Value, error) {
	o, err := a.r.NewObjectWithPrototype(a.null())
	if err != nil {
		return js.Value{}, err
	}
	if once {
		if err := o.Set("once", true); err != nil {
			return js.Value{}, err
		}
	}
	return o, o.SetKey(ws.kResist, a.r.Bool(true))
}

// fieldsObject is a new object with internal fields holding vs, a closure's data.
func (a *api) fieldsObject(vs ...js.Value) (js.Value, error) {
	o, err := a.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := o.SetInternalFieldCount(len(vs)); err != nil {
		return js.Value{}, err
	}
	f := o.Fields()
	for i, v := range vs {
		if err := f.Set(i, v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// fsWatch is fs.watch(filename[, options][, listener]).
func (a *api) fsWatch(c js.FunctionCall) (js.Value, error) {
	r := a.r
	filename, options, listener := c.Argument(0), c.Argument(1), c.Argument(2)
	if options.IsFunction() {
		listener = options
	}
	o, err := a.getOptions(options, nil)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sWatchCopy)
	if o, err = a.copyObject(o); err != nil {
		return js.Value{}, err
	}
	for _, d := range []struct {
		k string
		v bool
	}{{"persistent", true}, {"recursive", false}} {
		v, err := o.Get(d.k)
		if err != nil {
			return js.Value{}, err
		}
		if v.IsUndefined() {
			if err := o.Set(d.k, d.v); err != nil {
				return js.Value{}, err
			}
		}
	}
	ws, err := a.watchers()
	if err != nil {
		return js.Value{}, err
	}
	a.at(sWatchPath)
	path, err := a.toPathIfFileURL(filename)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := a.validatedPath(path, "path"); err != nil {
		return js.Value{}, err
	}
	recursive, err := o.Get("recursive")
	if err != nil {
		return js.Value{}, err
	}
	var watcher js.Value
	if recursive.ToBoolean() && nonNativeRecursive {
		a.at(sWatchNewRecursive)
		if watcher, err = r.New(ws.nonNative, o); err != nil {
			return js.Value{}, err
		}
		a.at(sWatchStartRecursive)
		if _, err := invoke(watcher, ws.kFSWatchStart, path); err != nil {
			return js.Value{}, err
		}
	} else {
		a.at(sWatchNew)
		if watcher, err = r.New(ws.fsWatcher); err != nil {
			return js.Value{}, err
		}
		persistent, err := o.Get("persistent")
		if err != nil {
			return js.Value{}, err
		}
		encoding, err := o.Get("encoding")
		if err != nil {
			return js.Value{}, err
		}
		a.at(sWatchStart)
		if _, err := invoke(watcher, ws.kFSWatchStart, path, persistent, recursive, encoding); err != nil {
			return js.Value{}, err
		}
	}
	if listener.ToBoolean() {
		a.at(sWatchListener)
		if _, err := invoke(watcher, "addListener", a.val("change"), listener); err != nil {
			return js.Value{}, err
		}
	}
	signal, err := o.Get("signal")
	if err != nil || !signal.ToBoolean() {
		return watcher, err
	}
	closer, err := ws.closeWatcher.New(watcher)
	if err != nil {
		return js.Value{}, err
	}
	aborted, err := a.aborted(signal)
	if err != nil {
		return js.Value{}, err
	}
	if aborted {
		a.at(sWatchAborted)
		return watcher, a.nextTick(closer)
	}
	opts, err := a.listenOptions(ws, false)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sWatchAbortListen)
	if _, err := invoke(signal, "addEventListener", a.val("abort"), closer, opts); err != nil {
		return js.Value{}, err
	}
	data, err := a.fieldsObject(o, closer)
	if err != nil {
		return js.Value{}, err
	}
	unlisten, err := ws.unlistenAbort.New(data)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sWatchOnce)
	_, err = invoke(watcher, "once", a.val("close"), unlisten)
	return watcher, err
}

// installWatchClosures makes fs.watch's abort listener, () => watcher.close(), and its removal on
// close, () => options.signal.removeEventListener('abort', listener).
func (a *api) installWatchClosures(ws *watchState) error {
	r := a.r
	var err error
	if ws.closeWatcher, err = r.NewFunctionTemplate("listener", 0, func(c js.FunctionCall) (js.Value, error) {
		return invoke(c.Data, "close")
	}); err != nil {
		return err
	}
	ws.unlistenAbort, err = r.NewFunctionTemplate("", 0, func(c js.FunctionCall) (js.Value, error) {
		f := c.Data.Fields()
		signal, err := f.Get(0).Get("signal")
		if err != nil {
			return js.Value{}, err
		}
		return invoke(signal, "removeEventListener", a.val("abort"), f.Get(1))
	})
	return err
}

// ── fs.promises.watch ───────────────────────────────────────────────────────────────────────────

// The fields of a watch generator (watchers.js's watch): its arguments and receiver, then its
// variables.
const (
	wgFilename = agen.MFields + iota
	wgOptions
	wgThis
	wgSignal
	wgHandle
	wgPromise  // the event awaited
	wgOnCancel // the abort listener
	wgFieldsEnd
)

const wgWait = 1 // the generator's await of an event

// The fields of a _watch generator (fs/promises' own watch where the recursive watch is not
// libuv's): its arguments and receiver, the yield* it is at, and the iterator that yield* delegates
// to.
const (
	wdFilename = agen.MFields + iota
	wdOptions
	wdThis
	wdAt
	wdIter
	wdFieldsEnd = wdIter + agen.ItFields
)

const wdDelegate = 1 // the first of the delegation's phases

// watchGens is fs/promises' watch: watchers.js's watch, or the _watch that delegates to it or to a
// recursive watcher.
type watchGens struct {
	kWatch, kDelegate         int
	watchProto, delegateProto js.Value
	onchange, onCancel        *js.FunctionTemplate // a watch generator's
}

// installPromisesWatch puts the watch async generator function on promises.
func (a *api) installPromisesWatch(promises js.Value) error {
	r, m := a.r, a.fh.m
	g := &watchGens{}
	g.kWatch = m.Register(agen.Kind{Step: a.watchGenStep, Resume: a.watchGenResume})
	var err error
	if g.watchProto, err = m.FunctionPrototype("watch"); err != nil {
		return err
	}
	g.watchProto = g.watchProto.Keep()
	if g.onchange, err = r.NewFunctionTemplate("", 3, a.watchGenOnchange); err != nil {
		return err
	}
	if g.onCancel, err = r.NewFunctionTemplate("oncancel", 0, a.watchGenOnCancel); err != nil {
		return err
	}
	a.watchGen = g
	name, proto, body := "watch", g.watchProto, func(c js.FunctionCall) (js.Value, error) {
		return a.newWatchGen(c.This, c.Argument(0), c.Argument(1))
	}
	if nonNativeRecursive {
		g.kDelegate = m.Register(agen.Kind{Step: a.watchDelegateStep, Resume: a.watchDelegateResume})
		if g.delegateProto, err = m.FunctionPrototype("_watch"); err != nil {
			return err
		}
		g.delegateProto = g.delegateProto.Keep()
		name, proto, body = "_watch", g.delegateProto, func(c js.FunctionCall) (js.Value, error) {
			gen, err := m.GeneratorOf(g.kDelegate, wdFieldsEnd-agen.MFields, g.delegateProto)
			if err != nil {
				return js.Value{}, err
			}
			if err := gen.Fields().Set(wdThis, c.This); err != nil {
				return js.Value{}, err
			}
			return gen, a.setGenArgs(gen, wdFilename, c.Argument(0), c.Argument(1))
		}
	}
	fn, err := r.NewScopedMethod(name, 1, body)
	if err != nil {
		return err
	}
	if err := asyncGeneratorFunction(r, fn, proto); err != nil {
		return err
	}
	return promises.Set("watch", fn)
}

// setGenArgs puts (filename, options = kEmptyObject) in a generator's fields from first.
func (a *api) setGenArgs(g js.Value, first int, filename, options js.Value) error {
	if options.IsUndefined() {
		options = a.emptyObject
	}
	f := g.Fields()
	if err := f.Set(first, filename); err != nil {
		return err
	}
	return f.Set(first+1, options)
}

// newWatchGen is watch(filename, options) called with this.
func (a *api) newWatchGen(this, filename, options js.Value) (js.Value, error) {
	g, err := a.fh.m.GeneratorOf(a.watchGen.kWatch, wgFieldsEnd-agen.MFields, a.watchGen.watchProto)
	if err != nil {
		return js.Value{}, err
	}
	if err := g.Fields().Set(wgThis, this); err != nil {
		return js.Value{}, err
	}
	return g, a.setGenArgs(g, wgFilename, filename, options)
}

func (a *api) watchGenResume(g js.Value, c agen.Completion) error {
	this := g.Fields().Get(wgThis)
	if err := a.fh.m.MarkAt(g, a.site(sWatchGenAwait), this); err != nil {
		return err
	}
	return a.in(sWatchGenAwait, this, func() error { return a.watchGenResumeIn(g, c) })
}

func (a *api) watchGenResumeIn(g js.Value, c agen.Completion) error {
	if agen.IntField(g, agen.MPhase) == 0 {
		return a.watchGenStart(g)
	}
	if c.Type != agen.CompNormal {
		return a.watchGenFinally(g, c)
	}
	p, err := a.r.NewPendingPromise()
	if err != nil {
		return err
	}
	if err := g.Fields().Set(wgPromise, p); err != nil {
		return err
	}
	return a.watchGenWhile(g)
}

func (a *api) watchGenStep(g js.Value, phase int, ok bool, v js.Value) error {
	if !ok {
		return a.in(sWatchGenAwait, g.Fields().Get(wgThis), func() error { return a.watchGenFinally(g, agen.Throwing(v)) })
	}
	return a.fh.m.Yield(g, v)
}

// watchGenStart runs the body up to its first await: the checks, then the try's start.
func (a *api) watchGenStart(g js.Value) error {
	r, m := a.r, a.fh.m
	f := g.Fields()
	filename, options := f.Get(wgFilename), f.Get(wgOptions)
	ws, err := a.watchers()
	if err != nil {
		return err
	}
	var path, persistent, recursive, encoding, signal js.Value
	err = func() error {
		a.at(sWatchGenPath)
		p, err := a.validatedPath(filename, "path")
		if err != nil {
			return err
		}
		path = a.val(a.b.st.NamespacedPath(p))
		a.at(sWatchGenOptions)
		if err := errors.ValidateObject(r, options, "options", 0); err != nil {
			return err
		}
		for _, d := range []struct {
			dst *js.Value
			k   string
			def any
		}{{&persistent, "persistent", true}, {&recursive, "recursive", false}, {&encoding, "encoding", "utf8"}, {&signal, "signal", nil}} {
			if *d.dst, err = options.Get(d.k); err != nil {
				return err
			}
			if d.dst.IsUndefined() && d.def != nil {
				*d.dst = a.val(d.def)
			}
		}
		a.at(sWatchGenPersistent)
		if err := errors.ValidateBoolean(r, persistent, "options.persistent"); err != nil {
			return err
		}
		a.at(sWatchGenRecursive)
		if err := errors.ValidateBoolean(r, recursive, "options.recursive"); err != nil {
			return err
		}
		a.at(sWatchGenSignal)
		if err := errors.ValidateAbortSignal(r, signal, "options.signal"); err != nil {
			return err
		}
		if encoding.ToBoolean() && !a.isEncoding(encoding) {
			a.at(sWatchGenEncoding)
			return errors.ArgValue(r, "encoding", encoding, "is invalid encoding")
		}
		if signal.IsNullish() {
			return nil
		}
		if ab, err := a.aborted(signal); err != nil || !ab {
			return err
		}
		a.at(sWatchGenAborted)
		e, err := a.abortError(signal)
		if err != nil {
			return err
		}
		return r.Throw(e)
	}()
	if err != nil {
		return m.FinishErr(g, err)
	}
	handle, err := r.New(ws.fsEventCtor)
	if err != nil {
		return m.FinishErr(g, err)
	}
	promise, err := r.NewPendingPromise()
	if err != nil {
		return err
	}
	oncancel, err := a.watchGen.onCancel.New(g)
	if err != nil {
		return err
	}
	for i, v := range []js.Value{signal, handle, promise, oncancel} {
		if err := f.Set(wgSignal+i, v); err != nil {
			return err
		}
	}
	if err := a.watchGenTry(g, ws, path, persistent, recursive, encoding, filename); err != nil {
		c, err := agen.Thrown(err)
		if err != nil {
			return err
		}
		return a.watchGenFinally(g, c)
	}
	return a.watchGenWhile(g)
}

// watchGenTry is the start of the body's try: the abort listener, the handle's onchange, and its
// start.
func (a *api) watchGenTry(g js.Value, ws *watchState, path, persistent, recursive, encoding, filename js.Value) error {
	f := g.Fields()
	signal, handle := f.Get(wgSignal), f.Get(wgHandle)
	if signal.ToBoolean() {
		opts, err := a.listenOptions(ws, true)
		if err != nil {
			return err
		}
		a.at(sWatchGenListen)
		if _, err := invoke(signal, "addEventListener", a.val("abort"), f.Get(wgOnCancel), opts); err != nil {
			return err
		}
	}
	onchange, err := a.watchGen.onchange.New(g)
	if err != nil {
		return err
	}
	if err := handle.Set("onchange", onchange); err != nil {
		return err
	}
	a.at(sWatchGenStart)
	res, err := invoke(handle, "start", path, persistent, recursive, encoding)
	if err != nil || !res.ToBoolean() {
		return err
	}
	msg := ""
	if n, _ := res.ToNumber(); int(n) == uvErrno("ENOSPC") {
		msg = "System limit for number of file watchers reached"
	}
	a.at(sWatchGenError)
	e, err := a.watchError(res, filename, msg)
	if err != nil {
		return err
	}
	a.at(sWatchGenClose)
	if _, err := invoke(handle, "close"); err != nil {
		return err
	}
	return a.r.Throw(e)
}

// watchGenWhile is `while (!signal?.aborted) yield await promise`, and the AbortError after it.
func (a *api) watchGenWhile(g js.Value) error {
	f := g.Fields()
	signal := f.Get(wgSignal)
	if !signal.IsNullish() {
		ab, err := a.aborted(signal)
		if err == nil && ab {
			var e js.Value
			a.at(sWatchGenAbort)
			if e, err = a.abortError(signal); err == nil {
				return a.watchGenFinally(g, agen.Throwing(e))
			}
		}
		if err != nil {
			c, err := agen.Thrown(err)
			if err != nil {
				return err
			}
			return a.watchGenFinally(g, c)
		}
	}
	return a.fh.m.Await(g, f.Get(wgPromise), wgWait)
}

// watchGenFinally is the body's finally, then its completion c.
func (a *api) watchGenFinally(g js.Value, c agen.Completion) error {
	m := a.fh.m
	f := g.Fields()
	a.at(sWatchGenFinally)
	if _, err := invoke(f.Get(wgHandle), "close"); err != nil {
		return m.FinishErr(g, err)
	}
	if signal := f.Get(wgSignal); !signal.IsNullish() {
		a.at(sWatchGenUnlisten)
		if _, err := invoke(signal, "removeEventListener", a.val("abort"), f.Get(wgOnCancel)); err != nil {
			return m.FinishErr(g, err)
		}
	}
	return m.Finish(g, c)
}

// watchGenOnchange is a watch generator's handle's onchange: the event awaited settles.
func (a *api) watchGenOnchange(c js.FunctionCall) (js.Value, error) {
	return inV(a, sWatchGenOnchange, c.This, func() (js.Value, error) { return a.watchGenOnchangeIn(c) })
}

func (a *api) watchGenOnchangeIn(c js.FunctionCall) (js.Value, error) {
	r := a.r
	f := c.Data.Fields()
	status, eventType, filename := c.Argument(0), c.Argument(1), c.Argument(2)
	if n, err := status.ToNumber(); err != nil {
		return js.Value{}, err
	} else if n < 0 {
		e, err := a.watchError(status, filename, "")
		if err != nil {
			return js.Value{}, err
		}
		a.at(sWatchGenOnClose)
		if _, err := invoke(f.Get(wgHandle), "close"); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, r.RejectPromise(f.Get(wgPromise), e)
	}
	ev, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := ev.Set("eventType", eventType); err != nil {
		return js.Value{}, err
	}
	if err := ev.Set("filename", filename); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, r.ResolvePromise(f.Get(wgPromise), ev)
}

// watchGenOnCancel is oncancel: the handle closed and the event awaited rejected.
func (a *api) watchGenOnCancel(c js.FunctionCall) (js.Value, error) {
	f := c.Data.Fields()
	return js.Value{}, a.in(sWatchGenCancelEnd, c.This, func() error {
		if _, err := invoke(f.Get(wgHandle), "close"); err != nil {
			return err
		}
		a.at(sWatchGenCancel)
		e, err := a.abortError(f.Get(wgSignal))
		if err != nil {
			return err
		}
		return a.r.RejectPromise(f.Get(wgPromise), e)
	})
}

// watchDelegateResume runs _watch: its checks, then yield* over a recursive watcher or watch.
func (a *api) watchDelegateResume(g js.Value, c agen.Completion) error {
	m := a.fh.m
	this := g.Fields().Get(wdThis)
	end := func(c agen.Completion) error { return m.Finish(g, c) }
	if agen.IntField(g, agen.MPhase) != 0 {
		at := watchDelegateSite(g)
		if err := m.MarkAt(g, a.site(at), this); err != nil {
			return err
		}
		return a.in(at, this, func() error { return m.Delegate(g, wdIter, wdDelegate, c, end) })
	}
	return a.in(sPWatchOptions, this, func() error {
		src, err := a.watchDelegateSource(g)
		if err == nil {
			err = m.GetAsyncIterator(g, wdIter, src, true)
		}
		if err != nil {
			return m.FinishErr(g, err)
		}
		if err := m.MarkAt(g, a.site(watchDelegateSite(g)), this); err != nil {
			return err
		}
		return m.Delegate(g, wdIter, wdDelegate, agen.Normal(js.Value{}), end)
	})
}

func (a *api) watchDelegateStep(g js.Value, phase int, ok bool, v js.Value) error {
	m := a.fh.m
	return a.in(watchDelegateSite(g), g.Fields().Get(wdThis), func() error {
		return m.DelegateStep(g, wdDelegate, phase, ok, v, func(c agen.Completion) error { return m.Finish(g, c) })
	})
}

// watchDelegateSite is the yield* a _watch generator is at: over a recursive watcher or over watch.
func watchDelegateSite(g js.Value) fsite {
	if agen.IntField(g, wdAt) == 1 {
		return sPWatchYieldRecursive
	}
	return sPWatchYield
}

// watchDelegateSource is what _watch delegates to: a started recursive watcher for a recursive
// watch, else watch(filename, options).
func (a *api) watchDelegateSource(g js.Value) (js.Value, error) {
	r := a.r
	f := g.Fields()
	filename, options := f.Get(wdFilename), f.Get(wdOptions)
	if err := errors.ValidateObject(r, options, "options", 0); err != nil {
		return js.Value{}, err
	}
	recursive, err := options.Get("recursive")
	if err != nil {
		return js.Value{}, err
	}
	if !recursive.IsNullish() {
		a.at(sPWatchRecursive)
		if err := errors.ValidateBoolean(r, recursive, "options.recursive"); err != nil {
			return js.Value{}, err
		}
		if recursive.ToBoolean() {
			ws, err := a.watchers()
			if err != nil {
				return js.Value{}, err
			}
			a.at(sPWatchNewRecursive)
			w, err := r.New(ws.nonNative, options)
			if err != nil {
				return js.Value{}, err
			}
			a.at(sPWatchStartRecursive)
			if _, err = invoke(w, ws.kFSWatchStart, filename); err != nil {
				return js.Value{}, err
			}
			a.at(sPWatchYieldRecursive)
			return w, g.SetInternalFieldNumber(wdAt, 1)
		}
	}
	a.at(sPWatchYield)
	return a.newWatchGen(js.Value{}, filename, options)
}
