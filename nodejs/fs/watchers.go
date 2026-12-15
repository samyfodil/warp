package fs

import (
	"encoding/binary"
	"math"
	"time"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/events"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
)

// statLen is kFsStatsFieldsNumber, the fields of one stat in a stats array.
const statLen = 18

// watchState is node's internal/fs/watchers, loaded on the first watch, with fs.js's statWatchers.
type watchState struct {
	pollCtor    js.Value // internalBinding('fs').StatWatcher
	statWatcher js.Value // StatWatcher
	eeInit      js.Func
	resolve     js.Value // path.resolve
	owner       js.Value // owner_symbol
	onchange    js.Value
	emitStop    js.Value

	kOldStatus, kUseBigint, kStart, kRefCount, kMaxRefCount, kAddOrCleanRef js.Value

	// The binding's stats arrays, a stat poll's current stat then its previous one.
	statValues, bigintStatValues js.View

	statWatchers map[string]js.Value // by resolved path

	fsEventCtor js.Value // internalBinding('fs_event_wrap').FSEvent
	fsWatcher   js.Value // FSWatcher
	nonNative   js.Value // recursive_watch.js's FSWatcher, where node uses it

	kFSWatchStart, kResist, emitClose       js.Value
	pathRelative, pathJoin, pathBasename    js.Value
	fsOnchange, closeWatcher, unlistenAbort *js.FunctionTemplate
	rwChange, rwNext, rwReturn, rwSelf      *js.FunctionTemplate
	rwResolve, rwAbort                      *js.FunctionTemplate
}

func (a *api) watchers() (*watchState, error) {
	if a.watch != nil {
		return a.watch, nil
	}
	ws := &watchState{statWatchers: map[string]js.Value{}}
	if err := a.r.Unscoped(func() error { return a.installWatchers(ws) }); err != nil {
		return nil, err
	}
	a.watch = ws
	return ws, nil
}

func (a *api) installWatchers(ws *watchState) error {
	r := a.r
	ee, err := builtin.Require(r, "events")
	if err != nil {
		return err
	}
	var ok bool
	if ws.eeInit, ok = events.Method(r, ee); !ok {
		return r.ThrowTypeError("fs: events not loaded")
	}
	eeProto, err := ee.Get("prototype")
	if err != nil {
		return err
	}
	pathMod, err := a.require("path")
	if err != nil {
		return err
	}
	for _, f := range []struct {
		dst  *js.Value
		name string
	}{{&ws.resolve, "resolve"}, {&ws.pathRelative, "relative"}, {&ws.pathJoin, "join"}, {&ws.pathBasename, "basename"}} {
		if *f.dst, err = pathMod.Get(f.name); err != nil {
			return err
		}
	}
	et, err := builtin.Require(r, "internal/event_target")
	if err != nil {
		return err
	}
	if ws.kResist, err = et.Get("kResistStopPropagation"); err != nil {
		return err
	}
	symbols, err := builtin.Binding(r, "symbols")
	if err != nil {
		return err
	}
	if ws.owner, err = symbols.Get("owner_symbol"); err != nil {
		return err
	}
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{
		{&ws.kOldStatus, "kOldStatus"}, {&ws.kUseBigint, "kUseBigint"}, {&ws.kStart, "kFSStatWatcherStart"},
		{&ws.kRefCount, "KFSStatWatcherRefCount"}, {&ws.kMaxRefCount, "KFSStatWatcherMaxRefCount"},
		{&ws.kAddOrCleanRef, "kFSStatWatcherAddOrCleanRef"}, {&ws.kFSWatchStart, "kFSWatchStart"},
	} {
		if *s.dst, err = r.NewSymbol(s.desc); err != nil {
			return err
		}
	}
	for _, v := range []struct {
		dst  *js.View
		ctor string
	}{{&ws.statValues, "Float64Array"}, {&ws.bigintStatValues, "BigInt64Array"}} {
		if *v.dst, err = a.typedView(v.ctor, 2*statLen); err != nil {
			return err
		}
	}
	if err := a.installStatPoll(ws); err != nil {
		return err
	}
	if ws.onchange, err = goutil.ScopedFunction(r, "onchange", 2, a.statOnchange); err != nil {
		return err
	}
	if ws.emitStop, err = goutil.ScopedFunction(r, "emitStop", 1, func(c js.FunctionCall) (js.Value, error) {
		return events.Emit(r, c.Argument(0), a.val("stop"))
	}); err != nil {
		return err
	}

	ctor, err := goutil.ScopedFunction(r, "StatWatcher", 1, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, a.statWatcherInit(ws, c.This, c.Argument(0))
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
	ws.statWatcher = ctor
	if err := a.assign(proto, []assigned{
		{ws.kStart, 3, a.framed(sStatStartPath, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, a.statWatcherStart(ws, c.This, c.Argument(0), c.Argument(1), c.Argument(2))
		})},
		{"start", 0, nil},
		{"stop", 0, func(c js.FunctionCall) (js.Value, error) { return js.Value{}, a.statWatcherStop(ws, c.This) }},
		{ws.kAddOrCleanRef, 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, a.statWatcherAddOrCleanRef(ws, c.This, c.Argument(0))
		}},
		{"ref", 0, func(c js.FunctionCall) (js.Value, error) { return a.statWatcherRef(ws, c.This) }},
		{"unref", 0, func(c js.FunctionCall) (js.Value, error) { return a.statWatcherUnref(ws, c.This) }},
	}); err != nil {
		return err
	}
	if err := a.installFSEvent(ws); err != nil {
		return err
	}
	if err := a.installWatchClosures(ws); err != nil {
		return err
	}
	if err := a.installFSWatcher(ws, ee, eeProto); err != nil {
		return err
	}
	if nonNativeRecursive {
		return a.installRecursiveWatcher(ws, ee, eeProto)
	}
	return nil
}

// assigned is a method watchers.js assigns to a prototype: under a string or a symbol, and nil fn
// for start, an arrow function that does nothing.
type assigned struct {
	key    any
	length int
	fn     js.Func
}

// assign puts methods on proto as an assignment does: enumerable and anonymous.
func (a *api) assign(proto js.Value, methods []assigned) error {
	for _, m := range methods {
		var f js.Value
		var err error
		if m.fn == nil {
			f, err = a.r.NewScopedMethod("", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
		} else {
			f, err = goutil.ScopedFunction(a.r, "", m.length, m.fn)
		}
		if err != nil {
			return err
		}
		switch k := m.key.(type) {
		case string:
			err = proto.Set(k, f)
		case js.Value:
			err = proto.SetKey(k, f)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// typedView is a new ctor of n elements, as a View.
func (a *api) typedView(ctor string, n int) (js.View, error) {
	prim, err := builtin.Primordials(a.r)
	if err != nil {
		return js.View{}, err
	}
	c, err := prim.Get(ctor)
	if err != nil {
		return js.View{}, err
	}
	arr, err := a.r.New(c, a.val(n))
	if err != nil {
		return js.View{}, err
	}
	v, ok := a.r.NewView(arr)
	if !ok {
		return js.View{}, a.r.ThrowTypeError("fs: no view of a new %s", ctor)
	}
	return v, nil
}

// statWatcherInit is StatWatcher(bigint)'s body.
func (a *api) statWatcherInit(ws *watchState, this, bigint js.Value) error {
	if _, err := ws.eeInit(js.FunctionCall{This: this}); err != nil {
		return err
	}
	if err := this.Set("_handle", a.null()); err != nil {
		return err
	}
	for _, f := range []struct {
		key js.Value
		v   any
	}{{ws.kOldStatus, -1}, {ws.kUseBigint, bigint}, {ws.kRefCount, 1}, {ws.kMaxRefCount, 1}} {
		if err := this.SetKey(f.key, f.v); err != nil {
			return err
		}
	}
	return nil
}

// invoke is o[key](args...).
func invoke(o js.Value, key any, args ...js.Value) (js.Value, error) {
	var f js.Value
	var err error
	switch k := key.(type) {
	case string:
		f, err = o.Get(k)
	case js.Value:
		f, err = o.GetKey(k)
	}
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(o, args...)
}

// statWatcherStart is StatWatcher.prototype[kFSStatWatcherStart](filename, persistent, interval).
func (a *api) statWatcherStart(ws *watchState, this, filename, persistent, interval js.Value) error {
	r := a.r
	h, err := this.Get("_handle")
	if err != nil || !h.IsNull() {
		return err
	}
	bigint, err := this.GetKey(ws.kUseBigint)
	if err != nil {
		return err
	}
	if h, err = r.New(ws.pollCtor, bigint); err != nil {
		return err
	}
	if err := this.Set("_handle", h); err != nil {
		return err
	}
	if err := h.SetKey(ws.owner, this); err != nil {
		return err
	}
	if err := h.Set("onchange", ws.onchange); err != nil {
		return err
	}
	if !persistent.ToBoolean() {
		if _, err := invoke(this, "unref"); err != nil {
			return err
		}
	}
	if err := this.SetKey(ws.kOldStatus, -1); err != nil {
		return err
	}
	p, err := a.validatedPath(filename, "filename")
	if err != nil {
		return err
	}
	a.at(sStatStartInterval)
	if err := errors.ValidateUint32(r, interval, "interval", false); err != nil {
		return err
	}
	if h, err = this.Get("_handle"); err != nil {
		return err
	}
	a.at(sStatStartHandle)
	_, err = invoke(h, "start", a.val(a.b.st.NamespacedPath(p)), interval)
	return err
}

// statWatcherStop is StatWatcher.prototype.stop.
func (a *api) statWatcherStop(ws *watchState, this js.Value) error {
	h, err := this.Get("_handle")
	if err != nil || h.IsNull() {
		return err
	}
	id, err := invoke(h, "getAsyncId")
	if err != nil {
		return err
	}
	if loop := eventloop.Get(a.r); loop != nil {
		n, err := id.ToNumber()
		if err != nil {
			return err
		}
		if err := loop.WithDefaultTrigger(n, func() error { return loop.QueueTick(ws.emitStop, this) }); err != nil {
			return err
		}
	}
	if h, err = this.Get("_handle"); err != nil {
		return err
	}
	if _, err := invoke(h, "close"); err != nil {
		return err
	}
	return this.Set("_handle", a.null())
}

// refCount is the number in o[key], one of a StatWatcher's reference counts.
func refCount(o, key js.Value) (float64, error) {
	v, err := o.GetKey(key)
	if err != nil {
		return 0, err
	}
	return v.ToNumber()
}

// statWatcherAddOrCleanRef is StatWatcher.prototype[kFSStatWatcherAddOrCleanRef](operate).
func (a *api) statWatcherAddOrCleanRef(ws *watchState, this, operate js.Value) error {
	if !operate.IsString() {
		return nil
	}
	switch operate.String() {
	case "add":
		for _, k := range []js.Value{ws.kRefCount, ws.kMaxRefCount} {
			n, err := refCount(this, k)
			if err != nil {
				return err
			}
			if err := this.SetKey(k, n+1); err != nil {
				return err
			}
		}
	case "clean":
		n, err := refCount(this, ws.kMaxRefCount)
		if err != nil {
			return err
		}
		if err := this.SetKey(ws.kMaxRefCount, n-1); err != nil {
			return err
		}
		_, err = invoke(this, "unref")
		return err
	case "cleanAll":
		for _, k := range []js.Value{ws.kMaxRefCount, ws.kRefCount} {
			if err := this.SetKey(k, 0); err != nil {
				return err
			}
		}
		h, err := this.Get("_handle")
		if err != nil || h.IsNullish() {
			return err
		}
		_, err = invoke(h, "unref")
		return err
	}
	return nil
}

// statWatcherRef is StatWatcher.prototype.ref: the handle referenced when the count of references
// comes back from 0, the count never past the watcher's listeners.
func (a *api) statWatcherRef(ws *watchState, this js.Value) (js.Value, error) {
	n, err := refCount(this, ws.kRefCount)
	if err != nil {
		return js.Value{}, err
	}
	max, err := refCount(this, ws.kMaxRefCount)
	if err != nil || n == max {
		return this, err
	}
	h, err := this.Get("_handle")
	if err != nil || !h.ToBoolean() {
		return this, err
	}
	if err := this.SetKey(ws.kRefCount, n+1); err != nil {
		return js.Value{}, err
	}
	if n == 0 {
		if _, err := invoke(h, "ref"); err != nil {
			return js.Value{}, err
		}
	}
	return this, nil
}

// statWatcherUnref is StatWatcher.prototype.unref: the handle unreferenced when the count of
// references reaches 0.
func (a *api) statWatcherUnref(ws *watchState, this js.Value) (js.Value, error) {
	n, err := refCount(this, ws.kRefCount)
	if err != nil || n == 0 {
		return this, err
	}
	h, err := this.Get("_handle")
	if err != nil || !h.ToBoolean() {
		return this, err
	}
	if err := this.SetKey(ws.kRefCount, n-1); err != nil {
		return js.Value{}, err
	}
	if n-1 == 0 {
		if _, err := invoke(h, "unref"); err != nil {
			return js.Value{}, err
		}
	}
	return this, nil
}

// statOnchange is watchers.js's onchange(newStatus, stats), a stat poll's callback: the watcher's
// change event with the current and the previous Stats, except for a first poll that found as
// little as an earlier one.
func (a *api) statOnchange(c js.FunctionCall) (js.Value, error) {
	return inV(a, sStatOnchange, c.This, func() (js.Value, error) { return a.statOnchangeIn(c) })
}

func (a *api) statOnchangeIn(c js.FunctionCall) (js.Value, error) {
	ws := a.watch
	self, err := c.This.GetKey(ws.owner)
	if err != nil {
		return js.Value{}, err
	}
	newStatus, stats := c.Argument(0), c.Argument(1)
	old, err := self.GetKey(ws.kOldStatus)
	if err != nil {
		return js.Value{}, err
	}
	minus1 := a.val(-1)
	if old.StrictEquals(minus1) && newStatus.StrictEquals(minus1) {
		nlink, err := stats.GetIndex(2)
		if err != nil {
			return js.Value{}, err
		}
		oldNlink, err := stats.GetIndex(16)
		if err != nil {
			return js.Value{}, err
		}
		if nlink.StrictEquals(oldNlink) {
			return js.Value{}, nil
		}
	}
	if err := self.SetKey(ws.kOldStatus, newStatus); err != nil {
		return js.Value{}, err
	}
	curr, err := a.statsFromBinding(stats, 0)
	if err != nil {
		return js.Value{}, err
	}
	prev, err := a.statsFromBinding(stats, statLen)
	if err != nil {
		return js.Value{}, err
	}
	return events.Emit(a.r, self, a.val("change"), curr, prev)
}

// statsFromBinding is getStatsFromBinding(stats, offset): the Stats, or BigIntStats of a
// BigInt64Array, of the stat at offset.
func (a *api) statsFromBinding(stats js.Value, offset int) (js.Value, error) {
	big := a.r.TypedArrayName(stats) == "BigInt64Array"
	var s statVals
	set := func(i int, f float64) {
		if i < 10 {
			s[i] = int64(uint64(f))
		} else {
			s[i] = int64(f)
		}
	}
	b, ok := a.r.Bytes(stats)
	if !ok || len(b) < 8*(offset+statLen) {
		for i := range s {
			v, err := stats.GetIndex(int64(offset + i))
			if err != nil {
				return js.Value{}, err
			}
			f, err := v.ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			set(i, f)
		}
		return a.newStats(s, big)
	}
	for i := range s {
		x := binary.NativeEndian.Uint64(b[8*(offset+i):])
		if big {
			s[i] = int64(x)
		} else {
			set(i, math.Float64frombits(x))
		}
	}
	return a.newStats(s, big)
}

// watchFile is fs.watchFile(filename[, options], listener).
func (a *api) watchFile(c js.FunctionCall) (js.Value, error) {
	r := a.r
	ws, err := a.watchers()
	if err != nil {
		return js.Value{}, err
	}
	filename, err := a.resolvedWatchPath(ws, c.Argument(0), sWatchFileResolve)
	if err != nil {
		return js.Value{}, err
	}
	options, listener := c.Argument(1), c.Argument(2)
	if !options.IsObject() || options.IsFunction() {
		listener, options = options, a.null()
	}
	opts, err := a.options("interval", 5007, "persistent", true)()
	if err != nil {
		return js.Value{}, err
	}
	if err := opts.CopyDataProperties(options); err != nil {
		return js.Value{}, err
	}
	a.at(sWatchFileListener)
	if err := errors.ValidateFunction(r, listener, "listener"); err != nil {
		return js.Value{}, err
	}
	stat, ok := ws.statWatchers[filename]
	if !ok {
		bigint, err := opts.Get("bigint")
		if err != nil {
			return js.Value{}, err
		}
		a.at(sWatchFileNew)
		if stat, err = r.New(ws.statWatcher, bigint); err != nil {
			return js.Value{}, err
		}
		persistent, err := opts.Get("persistent")
		if err != nil {
			return js.Value{}, err
		}
		interval, err := opts.Get("interval")
		if err != nil {
			return js.Value{}, err
		}
		a.at(sWatchFileStart)
		if _, err := invoke(stat, ws.kStart, a.val(filename), persistent, interval); err != nil {
			return js.Value{}, err
		}
		ws.statWatchers[filename] = stat.Keep()
	} else {
		a.at(sWatchFileAddRef)
		if _, err := invoke(stat, ws.kAddOrCleanRef, a.val("add")); err != nil {
			return js.Value{}, err
		}
	}
	a.at(sWatchFileAdd)
	if _, err := invoke(stat, "addListener", a.val("change"), listener); err != nil {
		return js.Value{}, err
	}
	return stat, nil
}

// unwatchFile is fs.unwatchFile(filename[, listener]).
func (a *api) unwatchFile(c js.FunctionCall) (js.Value, error) {
	ws, err := a.watchers()
	if err != nil {
		return js.Value{}, err
	}
	filename, err := a.resolvedWatchPath(ws, c.Argument(0), sUnwatchFileResolve)
	if err != nil {
		return js.Value{}, err
	}
	stat, ok := ws.statWatchers[filename]
	if !ok {
		return js.Value{}, nil
	}
	change := a.val("change")
	listeners := func(at fsite) (float64, error) {
		a.at(at)
		n, err := invoke(stat, "listenerCount", change)
		if err != nil {
			return 0, err
		}
		return n.ToNumber()
	}
	if listener := c.Argument(1); listener.IsFunction() {
		before, err := listeners(sUnwatchFileBefore)
		if err != nil {
			return js.Value{}, err
		}
		a.at(sUnwatchFileRemove)
		if _, err := invoke(stat, "removeListener", change, listener); err != nil {
			return js.Value{}, err
		}
		after, err := listeners(sUnwatchFileAfter)
		if err != nil {
			return js.Value{}, err
		}
		if after < before {
			a.at(sUnwatchFileClean)
			if _, err := invoke(stat, ws.kAddOrCleanRef, a.val("clean")); err != nil {
				return js.Value{}, err
			}
		}
	} else {
		a.at(sUnwatchFileRemoveAl)
		if _, err := invoke(stat, "removeAllListeners", change); err != nil {
			return js.Value{}, err
		}
		a.at(sUnwatchFileCleanAll)
		if _, err := invoke(stat, ws.kAddOrCleanRef, a.val("cleanAll")); err != nil {
			return js.Value{}, err
		}
	}
	n, err := listeners(sUnwatchFileCount)
	if err != nil || n != 0 {
		return js.Value{}, err
	}
	a.at(sUnwatchFileStop)
	if _, err := invoke(stat, "stop"); err != nil {
		return js.Value{}, err
	}
	delete(ws.statWatchers, filename)
	return js.Value{}, nil
}

// resolvedWatchPath is pathModule.resolve(getValidatedPath(filename)), the resolve called at
// resolveAt.
func (a *api) resolvedWatchPath(ws *watchState, filename js.Value, resolveAt fsite) (string, error) {
	pv, err := a.toPathIfFileURL(filename)
	if err != nil {
		return "", err
	}
	if _, err := a.validatedPath(pv, "path"); err != nil {
		return "", err
	}
	a.at(resolveAt)
	p, err := ws.resolve.Call(js.Value{}, pv)
	if err != nil {
		return "", err
	}
	return p.String(), nil
}

// statPoll is the binding's StatWatcher: libuv's uv_fs_poll_t (fs-poll.c) over a path. Each poll
// stats the path off the loop; on the loop, a stat that differs from the last one that succeeded,
// or a failure other than the last one, calls the handle's onchange with the current and the
// previous stat, and the next poll starts an interval after the one before it began.
type statPoll struct {
	a        *api
	loop     *eventloop.EventLoop
	wrap     *eventloop.AsyncWrap
	handle   *eventloop.Handle
	bigint   bool
	userRef  bool
	active   bool
	closed   bool
	path     string
	interval time.Duration
	start    time.Time
	timer    *time.Timer
	prev     statVals // the last stat that succeeded; zero before one
	status   int      // fs-poll's busy_polling: 0 before a poll, 1 after a stat, else the failure's errno
	untrack  func()
	unhook   func()
}

func (p *statPoll) AsyncWrap() *eventloop.AsyncWrap { return p.wrap }

func (p *statPoll) SetRef(ref bool) {
	p.userRef = ref
	p.syncRef()
}

func (p *statPoll) HasRef() bool { return p.userRef && !p.closed }

func (p *statPoll) syncRef() {
	if p.userRef && p.active && !p.closed {
		p.handle.Ref()
	} else {
		p.handle.Unref()
	}
}

// CloseHandle is uv_close of the poll: stopped, cb from the closing phase.
func (p *statPoll) CloseHandle(cb js.Value) error {
	if p.closed {
		return nil
	}
	p.stop()
	p.closed = true
	p.handle.Close()
	if p.unhook != nil {
		p.unhook()
	}
	return streambase.CloseWrapped(p.a.r, p.loop, p.wrap, cb, p.untrack)
}

func (p *statPoll) stop() {
	p.active = false
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	p.syncRef()
}

// begin is uv_fs_poll_start: nothing for an active poll.
func (p *statPoll) begin(path string, ms uint32) {
	if p.active || p.closed {
		return
	}
	if ms == 0 {
		ms = 1
	}
	p.active, p.path, p.interval = true, path, time.Duration(ms)*time.Millisecond
	p.start, p.status, p.prev = time.Now(), 0, statVals{}
	p.syncRef()
	go p.stat()
}

func (p *statPoll) stat() {
	s, err := p.a.b.statPath(p.path, false)
	p.handle.Post(func(*js.Runtime) error { return p.polled(s, err) })
}

// polled is fs-poll's poll_cb, on the loop.
func (p *statPoll) polled(s statVals, serr error) error {
	if !p.active {
		return nil
	}
	var err error
	if serr != nil {
		_, status := uvCode(serr)
		if p.status != status {
			p.status = status
			err = p.changed(status, p.prev, statVals{})
		}
	} else {
		changed := p.status < 0 || p.status != 0 && !sameStat(p.prev, s)
		prev := p.prev
		p.prev, p.status = s, 1
		if changed {
			err = p.changed(0, prev, s)
		}
	}
	if p.active {
		p.timer = time.AfterFunc(p.interval-time.Since(p.start)%p.interval, p.stat)
	}
	return err
}

// sameStat is fs-poll's statbuf_eq: what a poll compares, not the access time or the link count.
func sameStat(a, b statVals) bool {
	for _, i := range [...]int{0, 1, 3, 4, 7, 8, 12, 13, 14, 15, 16, 17} {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// changed is node's StatWatcher::Callback: the stats array filled, curr then prev, and the
// handle's onchange(status, stats).
func (p *statPoll) changed(status int, prev, curr statVals) error {
	ws := p.a.watch
	v := &ws.statValues
	if p.bigint {
		v = &ws.bigintStatValues
	}
	b := v.Bytes()
	for half, s := range [2]statVals{curr, prev} {
		for i, x := range s {
			bits := math.Float64bits(s.num(i))
			if p.bigint {
				bits = uint64(x)
			}
			binary.NativeEndian.PutUint64(b[8*(half*statLen+i):], bits)
		}
	}
	obj := p.wrap.Object()
	onchange, err := obj.Get("onchange")
	if err != nil || !onchange.IsFunction() {
		return err
	}
	_, err = p.loop.MakeCallback(p.wrap, obj, onchange, p.a.val(status), v.Array())
	return err
}

// installStatPoll makes internalBinding('fs').StatWatcher, a HandleWrap.
func (a *api) installStatPoll(ws *watchState) error {
	r := a.r
	handleProto, err := streambase.HandlePrototype(r)
	if err != nil {
		return err
	}
	ctor, err := goutil.Class(r, "StatWatcher", 0, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, a.newStatPoll(c.This, c.Argument(0).StrictEquals(a.val(true)))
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
	start, err := r.NewScopedMethod("start", 0, func(c js.FunctionCall) (js.Value, error) {
		p, err := a.statPollOf(c.This)
		if err != nil {
			return js.Value{}, err
		}
		path, err := c.Argument(0).ToString()
		if err != nil {
			return js.Value{}, err
		}
		ms, err := c.Argument(1).ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		if p.active {
			return js.Value{}, nil
		}
		p.begin(path, uint32(ms))
		return a.val(0), nil
	})
	if err != nil {
		return err
	}
	if err := proto.Set("start", start); err != nil {
		return err
	}
	ws.pollCtor = ctor
	return nil
}

func (a *api) statPollOf(v js.Value) (*statPoll, error) {
	if d, ok := a.r.HostData(v); ok {
		if p, ok := d.(*statPoll); ok {
			return p, nil
		}
	}
	return nil, a.r.ThrowTypeError("Illegal invocation")
}

// newStatPoll makes this, a new StatWatcher, the handle of a poll not started.
func (a *api) newStatPoll(this js.Value, bigint bool) error {
	loop := eventloop.Get(a.r)
	if loop == nil {
		return a.r.ThrowTypeError("StatWatcher needs an event loop")
	}
	w, err := loop.NewAsyncWrap(this, eventloop.Provider("STATWATCHER"))
	if err != nil {
		return err
	}
	p := &statPoll{a: a, loop: loop, wrap: w, handle: loop.NewHandle(), bigint: bigint, userRef: true}
	p.handle.Unref()
	p.untrack = loop.TrackHandleWrap(w, p.HasRef)
	p.unhook = loop.AddCleanupHook(p.stop)
	return a.r.SetHostData(this, p)
}
