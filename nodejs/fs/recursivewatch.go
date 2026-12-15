package fs

import (
	"slices"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// recursive_watch.js's FSWatcher: node's recursive watch where libuv watches no tree, an fs.watch of
// the root and of each file and directory under it, each file's birth time telling its removal from
// a change. It calls fs's own statSync, readdirSync and watch, as node's does.

// A recursive watcher's internal fields: what it reads of its options, and its watches by path
// (#watchers).
const (
	rwPersistent = iota
	rwSignal
	rwWatchers
	rwFields
)

// A watch's change listener's data: the recursive watcher, the path watched and its FSWatcher.
const (
	rcOwner = iota
	rcFile
	rcWatcher
)

// An async iterator's promise's data: the recursive watcher, the promise, the signal and the abort
// listener.
const (
	riOwner = iota
	riPromise
	riSignal
	riOnAbort
)

// rwState is a recursive watcher's #closed, #rootPath and #watchingFile, #files' keys in their order
// with the birth time of each one's Stats, and #symbolicFiles.
type rwState struct {
	closed       bool
	rootPath     string
	watchingFile bool
	files        []string
	births       map[string]float64
	symbolic     map[string]bool
}

func (s *rwState) has(f string) bool {
	_, ok := s.births[f]
	return ok
}

func (s *rwState) set(f string, birth float64) {
	if !s.has(f) {
		s.files = append(s.files, f)
	}
	s.births[f] = birth
}

func (s *rwState) remove(f string) {
	if s.has(f) {
		delete(s.births, f)
		s.files = slices.DeleteFunc(s.files, func(x string) bool { return x == f })
	}
}

// rwOf is this's state, or the TypeError of a read (write) of its private member.
func (a *api) rwOf(this js.Value, member string, write bool) (*rwState, error) {
	if d, ok := a.r.HostData(this); ok {
		if s, ok := d.(*rwState); ok {
			return s, nil
		}
	}
	if write {
		return nil, a.r.ThrowTypeError("Cannot write private member %s to an object whose class did not declare it", member)
	}
	return nil, a.r.ThrowTypeError("Cannot read private member %s from an object whose class did not declare it", member)
}

func (a *api) installRecursiveWatcher(ws *watchState, ee, eeProto js.Value) error {
	r := a.r
	var err error
	for _, t := range []struct {
		dst    **js.FunctionTemplate
		name   string
		length int
		fn     js.Func
	}{
		{&ws.rwChange, "", 2, a.rwChange},
		{&ws.rwNext, "next", 0, a.rwNext},
		{&ws.rwReturn, "return", 0, func(c js.FunctionCall) (js.Value, error) {
			if _, err := invoke(c.Data, "close"); err != nil {
				return js.Value{}, err
			}
			return a.doneResult()
		}},
		{&ws.rwSelf, "[Symbol.asyncIterator]", 0, func(c js.FunctionCall) (js.Value, error) { return c.This, nil }},
		{&ws.rwResolve, "", 2, a.rwResolve},
		{&ws.rwAbort, "onAbort", 0, a.rwOnAbort},
	} {
		if *t.dst, err = r.NewFunctionTemplate(t.name, t.length, t.fn); err != nil {
			return err
		}
	}
	ctor, err := goutil.Class(r, "FSWatcher", 0, r.NewScopedFunction, a.framed(sRWAssert, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, a.rwInit(ws, c.This, c.Argument(0))
	}))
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
	for _, m := range []struct {
		key    any
		name   string
		length int
		fn     js.Func
	}{
		{"close", "close", 0, a.framed(sRWCloseWatcher, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, a.rwClose(c.This)
		})},
		{ws.kFSWatchStart, "[kFSWatchStart]", 1, a.framed(sRWStartPath, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, a.rwStart(ws, c.This, c.Argument(0))
		})},
		{"ref", "ref", 0, a.rwRef},
		{"unref", "unref", 0, a.rwRef},
		{a.fh.symAsyncIterator, "[Symbol.asyncIterator]", 0, func(c js.FunctionCall) (js.Value, error) {
			return a.rwIterator(ws, c.This)
		}},
	} {
		f, err := r.NewScopedMethod(m.name, m.length, m.fn)
		if err != nil {
			return err
		}
		if err := proto.DefineDataProperty(m.key, f, true, false, true); err != nil {
			return err
		}
	}
	ws.nonNative = ctor
	return nil
}

// rwInit is the constructor(options = kEmptyObject).
func (a *api) rwInit(ws *watchState, this, options js.Value) error {
	r := a.r
	if err := this.SetInternalFieldCount(rwFields); err != nil {
		return err
	}
	if _, err := ws.eeInit(js.FunctionCall{This: this}); err != nil {
		return err
	}
	if options.IsUndefined() {
		options = a.emptyObject
	}
	if !options.IsObject() && !options.IsNull() {
		return a.in(sAssert, js.Value{}, func() error { return a.internalAssertion("") })
	}
	var persistent, recursive, signal, encoding js.Value
	for _, d := range []struct {
		dst *js.Value
		k   string
	}{{&persistent, "persistent"}, {&recursive, "recursive"}, {&signal, "signal"}, {&encoding, "encoding"}} {
		v, err := goutil.Get(r, options, a.val(d.k))
		if err != nil {
			return err
		}
		*d.dst = v
	}
	if !recursive.IsNullish() {
		a.at(sRWRecursive)
		if err := errors.ValidateBoolean(r, recursive, "options.recursive"); err != nil {
			return err
		}
	}
	if !persistent.IsNullish() {
		a.at(sRWPersistent)
		if err := errors.ValidateBoolean(r, persistent, "options.persistent"); err != nil {
			return err
		}
	}
	if !signal.IsNullish() {
		a.at(sRWSignal)
		if err := errors.ValidateAbortSignal(r, signal, "options.signal"); err != nil {
			return err
		}
	}
	if !encoding.IsNullish() && !encoding.IsString() {
		a.at(sRWEncoding)
		return errors.ArgValue(r, "options.encoding", encoding, "is invalid")
	}
	cwd, err := ws.resolve.Call(js.Value{})
	if err != nil {
		return err
	}
	watchers, err := r.NewObjectWithPrototype(a.null())
	if err != nil {
		return err
	}
	f := this.Fields()
	for i, v := range []js.Value{persistent, signal, watchers} {
		if err := f.Set(rwPersistent+i, v); err != nil {
			return err
		}
	}
	return r.SetHostData(this, &rwState{rootPath: cwd.String(), births: map[string]float64{}, symbolic: map[string]bool{}})
}

// rwClose is close(): every watch closed, and the close event at once.
func (a *api) rwClose(this js.Value) error {
	s, err := a.rwOf(this, "#closed", false)
	if err != nil || s.closed {
		return err
	}
	s.closed = true
	watchers := this.Fields().Get(rwWatchers)
	for _, f := range slices.Clone(s.files) {
		if err := a.rwUnwatch(watchers, f, sRWCloseWatcher); err != nil {
			return err
		}
	}
	s.files = nil
	clear(s.births)
	clear(s.symbolic)
	a.at(sRWCloseEmit)
	_, err = invoke(this, "emit", a.val("close"))
	return err
}

// rwUnwatch is `this.#watchers.get(file)?.close(); this.#watchers.delete(file)`, the close called at
// closeAt.
func (a *api) rwUnwatch(watchers js.Value, file string, closeAt fsite) error {
	w, err := watchers.Get(file)
	if err != nil {
		return err
	}
	if !w.IsNullish() {
		a.at(closeAt)
		if _, err := invoke(w, "close"); err != nil {
			return err
		}
	}
	return watchers.Delete(file)
}

// rwUnwatchFiles is #unwatchFiles(file): file and every path that starts as it does.
func (a *api) rwUnwatchFiles(this js.Value, s *rwState, file string) error {
	delete(s.symbolic, file)
	watchers := this.Fields().Get(rwWatchers)
	return a.in(sRWUnwatchWatcher, this, func() error {
		for _, f := range slices.Clone(s.files) {
			if strings.HasPrefix(f, file) {
				s.remove(f)
				if err := a.rwUnwatch(watchers, f, sRWUnwatchWatcher); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// rwEmit is this.emit('change', eventType, filename) called at s.
func (a *api) rwEmit(s fsite, this js.Value, eventType, filename string) error {
	a.at(s)
	_, err := invoke(this, "emit", a.val("change"), a.val(eventType), a.val(filename))
	return err
}

// pathFn is the path module's name(args...), a string.
func (a *api) pathFn(ws *watchState, name string, args ...string) (string, error) {
	fn := ws.pathRelative
	switch name {
	case "join":
		fn = ws.pathJoin
	case "basename":
		fn = ws.pathBasename
	}
	vs := make([]js.Value, len(args))
	for i, s := range args {
		vs[i] = a.val(s)
	}
	v, err := fn.Call(js.Value{}, vs...)
	if err != nil {
		return "", err
	}
	return v.String(), nil
}

// fsOwn is fs's own name(args...), looked up as node's lazyLoadFsSync() does, at each use.
func (a *api) fsOwn(name string, args ...js.Value) (js.Value, error) {
	return invoke(a.exports, name, args...)
}

// rwWatchFolder is #watchFolder(folder): a rename event for each entry not watched yet, and its
// watch, below it too for a directory; a failure is the watcher's error event.
func (a *api) rwWatchFolder(ws *watchState, this js.Value, s *rwState, folder string) error {
	return a.in(sRWFolderRead, this, func() error { return a.rwWatchFolderIn(ws, this, s, folder) })
}

func (a *api) rwWatchFolderIn(ws *watchState, this js.Value, s *rwState, folder string) error {
	err := func() error {
		opts, err := a.r.NewObject()
		if err != nil {
			return err
		}
		if err := opts.Set("withFileTypes", true); err != nil {
			return err
		}
		files, err := a.fsOwn("readdirSync", a.val(folder), opts)
		if err != nil {
			return err
		}
		n, err := files.Length()
		if err != nil {
			return err
		}
		for i := int64(0); i < n && !s.closed; i++ {
			file, err := files.GetIndex(i)
			if err != nil {
				return err
			}
			name, err := file.Get("name")
			if err != nil {
				return err
			}
			f, err := a.pathFn(ws, "join", folder, name.String())
			if err != nil {
				return err
			}
			if s.has(f) {
				continue
			}
			rel, err := a.pathFn(ws, "relative", s.rootPath, f)
			if err != nil {
				return err
			}
			if err := a.rwEmit(sRWFolderEmit, this, "rename", rel); err != nil {
				return err
			}
			a.at(sRWFolderLink)
			link, err := invoke(file, "isSymbolicLink")
			if err != nil {
				return err
			}
			if link.ToBoolean() {
				s.symbolic[f] = true
			}
			if err := a.rwWatchEntry(ws, this, s, file, f); err != nil {
				return err
			}
		}
		return nil
	}()
	ex, ok := caught(err)
	if !ok {
		return err
	}
	a.at(sRWFolderError)
	_, err = invoke(this, "emit", a.val("error"), ex)
	return err
}

// rwWatchEntry is a folder entry's watch, and its own entries' for a directory, an ENOENT ignored.
func (a *api) rwWatchEntry(ws *watchState, this js.Value, s *rwState, file js.Value, f string) error {
	err := func() error {
		a.at(sRWFolderWatch)
		if err := a.rwWatchFile(ws, this, s, f); err != nil {
			return err
		}
		a.at(sRWFolderIsDir)
		dir, err := invoke(file, "isDirectory")
		if err != nil || !dir.ToBoolean() {
			return err
		}
		a.at(sRWFolderIsLink)
		link, err := invoke(file, "isSymbolicLink")
		if err != nil || link.ToBoolean() {
			return err
		}
		a.at(sRWFolderRecurse)
		return a.rwWatchFolder(ws, this, s, f)
	}()
	ex, ok := caught(err)
	if !ok {
		return err
	}
	code, cerr := goutil.Get(a.r, ex, a.val("code"))
	if cerr != nil {
		return cerr
	}
	if code.IsString() && code.String() == "ENOENT" {
		return nil
	}
	return err
}

// birthtime is a Stats' birthtimeMs.
func birthtime(stats js.Value) (float64, error) {
	b, err := stats.Get("birthtimeMs")
	if err != nil {
		return 0, err
	}
	return b.ToNumber()
}

// rwWatchFile is #watchFile(file): its Stats' birth time kept, and an fs.watch of it.
func (a *api) rwWatchFile(ws *watchState, this js.Value, s *rwState, file string) error {
	if s.closed || s.has(file) {
		return nil
	}
	return a.in(sRWFileStat, this, func() error { return a.rwWatchFileIn(ws, this, s, file) })
}

func (a *api) rwWatchFileIn(ws *watchState, this js.Value, s *rwState, file string) error {
	stats, err := a.fsOwn("statSync", a.val(file))
	if err != nil {
		return err
	}
	birth, err := birthtime(stats)
	if err != nil {
		return err
	}
	s.set(file, birth)
	fields := this.Fields()
	opts, err := a.r.NewObject()
	if err != nil {
		return err
	}
	if err := opts.Set("persistent", fields.Get(rwPersistent)); err != nil {
		return err
	}
	data, err := a.fieldsObject(this, a.val(file), js.Value{})
	if err != nil {
		return err
	}
	listener, err := ws.rwChange.New(data)
	if err != nil {
		return err
	}
	a.at(sRWFileWatch)
	w, err := a.fsOwn("watch", a.val(file), opts, listener)
	if err != nil {
		return err
	}
	if err := data.Fields().Set(rcWatcher, w); err != nil {
		return err
	}
	return fields.Get(rwWatchers).Set(file, w)
}

// rwChange is a watch's listener: the file stated again, and what changed told.
func (a *api) rwChange(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, a.in(sRWChangeStat, c.This, func() error { return a.rwChangeIn(c) })
}

func (a *api) rwChangeIn(c js.FunctionCall) error {
	d := c.Data.Fields()
	this, file, watcher := d.Get(rcOwner), d.Get(rcFile).String(), d.Get(rcWatcher)
	s, err := a.rwOf(this, "#files", false)
	if err != nil {
		return err
	}
	ws := a.watch
	existing, had := s.births[file]
	stats, err := a.fsOwn("statSync", a.val(file))
	present := err == nil
	if _, ok := caught(err); err != nil && !ok {
		return err
	}
	var birth float64
	if present {
		if birth, err = birthtime(stats); err != nil {
			return err
		}
		s.set(file, birth)
	}
	if present && birth == 0 && !had {
		a.at(sRWChangeBirth)
		return a.r.ThrowTypeError("Cannot read properties of undefined (reading 'birthtimeMs')")
	}
	switch {
	case !present || birth == 0 && existing != 0:
		s.remove(file)
		watchers := this.Fields().Get(rwWatchers)
		if err := watchers.Delete(file); err != nil {
			return err
		}
		a.at(sRWChangeClose)
		if _, err := invoke(watcher, "close"); err != nil {
			return err
		}
		rel, err := a.pathFn(ws, "relative", s.rootPath, file)
		if err != nil {
			return err
		}
		if err := a.rwEmit(sRWChangeEmit, this, "rename", rel); err != nil {
			return err
		}
		a.at(sRWChangeUnwatch)
		return a.rwUnwatchFiles(this, s, file)
	case file == s.rootPath && s.watchingFile:
		base, err := a.pathFn(ws, "basename", file)
		if err != nil {
			return err
		}
		return a.rwEmit(sRWChangeEmitFile, this, "change", base)
	case s.symbolic[file]:
		rel, err := a.pathFn(ws, "relative", s.rootPath, file)
		if err != nil {
			return err
		}
		return a.rwEmit(sRWChangeEmitLink, this, "rename", rel)
	}
	a.at(sRWChangeIsDir)
	dir, err := invoke(stats, "isDirectory")
	if err != nil {
		return err
	}
	if dir.ToBoolean() {
		a.at(sRWChangeFolder)
		return a.rwWatchFolder(ws, this, s, file)
	}
	rel, err := a.pathFn(ws, "relative", s.rootPath, file)
	if err != nil {
		return err
	}
	return a.rwEmit(sRWChangeEmitChg, this, "change", rel)
}

// rwStart is [kFSWatchStart](filename): the root's watch, and its tree's for a directory. Only a
// missing root throws.
func (a *api) rwStart(ws *watchState, this, filename js.Value) error {
	root, err := a.resolvedWatchPath(ws, filename, sRWStartResolve)
	if err != nil {
		return err
	}
	err = func() error {
		a.at(sRWStartStat)
		stats, err := a.fsOwn("statSync", a.val(root))
		if err != nil {
			return err
		}
		s, err := a.rwOf(this, "#rootPath", true)
		if err != nil {
			return err
		}
		a.at(sRWStartIsFile)
		isFile, err := invoke(stats, "isFile")
		if err != nil {
			return err
		}
		s.rootPath, s.closed, s.watchingFile = root, false, isFile.ToBoolean()
		a.at(sRWStartWatch)
		if err := a.rwWatchFile(ws, this, s, root); err != nil {
			return err
		}
		a.at(sRWStartIsDir)
		dir, err := invoke(stats, "isDirectory")
		if err != nil || !dir.ToBoolean() {
			return err
		}
		a.at(sRWStartFolder)
		return a.rwWatchFolder(ws, this, s, root)
	}()
	ex, ok := caught(err)
	if !ok {
		return err
	}
	code, cerr := goutil.Get(a.r, ex, a.val("code"))
	if cerr != nil {
		return cerr
	}
	if !code.IsString() || code.String() != "ENOENT" {
		return nil
	}
	if serr := ex.Set("filename", root); serr != nil {
		return serr
	}
	return err
}

// rwRef is ref() and unref(): nothing, the watches' values being Stats, never StatWatchers.
func (a *api) rwRef(c js.FunctionCall) (js.Value, error) {
	_, err := a.rwOf(c.This, "#files", false)
	return js.Value{}, err
}

// doneResult is { __proto__: null, done: true }.
func (a *api) doneResult() (js.Value, error) {
	o, err := a.r.NewObjectWithPrototype(a.null())
	if err != nil {
		return js.Value{}, err
	}
	return o, o.Set("done", true)
}

// rwIterator is [Symbol.asyncIterator](): an iterator of the change events, each a promise.
func (a *api) rwIterator(ws *watchState, this js.Value) (js.Value, error) {
	if _, err := a.rwOf(this, "#options", false); err != nil {
		return js.Value{}, err
	}
	it, err := a.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	next, err := ws.rwNext.New(this)
	if err != nil {
		return js.Value{}, err
	}
	ret, err := ws.rwReturn.New(this)
	if err != nil {
		return js.Value{}, err
	}
	self, err := ws.rwSelf.New(it)
	if err != nil {
		return js.Value{}, err
	}
	if err := it.Set("next", next); err != nil {
		return js.Value{}, err
	}
	if err := it.Set("return", ret); err != nil {
		return js.Value{}, err
	}
	return it, it.SetKey(a.fh.symAsyncIterator, self)
}

// rwNext is the iterator's next(): done once closed, else a promise of the next change event,
// rejected by an abort.
func (a *api) rwNext(c js.FunctionCall) (js.Value, error) {
	r, ws := a.r, a.watch
	this := c.Data
	s, err := a.rwOf(this, "#closed", false)
	if err != nil {
		return js.Value{}, err
	}
	if s.closed {
		return a.doneResult()
	}
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	err = func() error {
		signal := this.Fields().Get(rwSignal)
		data, err := a.fieldsObject(this, p, signal, js.Value{})
		if err != nil {
			return err
		}
		if !signal.IsNullish() {
			onAbort, err := ws.rwAbort.New(data)
			if err != nil {
				return err
			}
			if err := data.Fields().Set(riOnAbort, onAbort); err != nil {
				return err
			}
			if ab, err := a.aborted(signal); err != nil || ab {
				if err != nil {
					return err
				}
				_, err = onAbort.Call(js.Value{})
				return err
			}
			opts, err := a.listenOptions(ws, true)
			if err != nil {
				return err
			}
			if _, err := invoke(signal, "addEventListener", a.val("abort"), onAbort, opts); err != nil {
				return err
			}
		}
		listener, err := ws.rwResolve.New(data)
		if err != nil {
			return err
		}
		_, err = invoke(this, "once", a.val("change"), listener)
		return err
	}()
	if ex, ok := caught(err); ok {
		return p, r.RejectPromise(p, ex)
	}
	return p, err
}

// rwResolve is a next promise's change listener: the abort listener removed, and the promise
// resolved with { __proto__: null, value: { eventType, filename } }.
func (a *api) rwResolve(c js.FunctionCall) (js.Value, error) {
	r := a.r
	d := c.Data.Fields()
	if signal := d.Get(riSignal); !signal.IsNullish() {
		if _, err := invoke(signal, "removeEventListener", a.val("abort"), d.Get(riOnAbort)); err != nil {
			return js.Value{}, err
		}
	}
	value, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := value.Set("eventType", c.Argument(0)); err != nil {
		return js.Value{}, err
	}
	if err := value.Set("filename", c.Argument(1)); err != nil {
		return js.Value{}, err
	}
	res, err := r.NewObjectWithPrototype(a.null())
	if err != nil {
		return js.Value{}, err
	}
	if err := res.Set("value", value); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, r.ResolvePromise(d.Get(riPromise), res)
}

// rwOnAbort is onAbort: the watcher closed, and the promise rejected with an AbortError.
func (a *api) rwOnAbort(c js.FunctionCall) (js.Value, error) {
	d := c.Data.Fields()
	if _, err := invoke(d.Get(riOwner), "close"); err != nil {
		return js.Value{}, err
	}
	e, err := a.abortError(d.Get(riSignal))
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, a.r.RejectPromise(d.Get(riPromise), e)
}
