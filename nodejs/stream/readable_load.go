package stream

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/events"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

// own reports whether st is a ReadableState made here, whose fields Go reads.
func (m *readableMod) own(st js.Value) bool { return st.InternalFieldCount() == rfCount }

// stateGetter is a Readable.prototype getter over this._readableState: own reads the fields;
// noState, when given, is the value for a stream with no state (node's `state ? ... : x`).
func (m *readableMod) stateGetter(this js.Value, name string, noState *js.Value, own func(v rs) js.Value) (js.Value, error) {
	st, err := this.GetProp(m.u.k.readableState)
	if err != nil {
		return js.Value{}, err
	}
	if m.own(st) {
		return own(newRS(m, st)), nil
	}
	if st.IsNullish() {
		if noState != nil {
			return *noState, nil
		}
		return js.Value{}, m.r.ThrowTypeError("Cannot read properties of %s (reading '%s')", nullishName(st), name)
	}
	if !st.ToBoolean() && noState != nil {
		return *noState, nil
	}
	return st.Get(name)
}

func (m *readableMod) getters(proto js.Value) error {
	r := m.r
	null, f, undef := m.u.null(), r.Bool(false), js.Value{}
	bitGetter := func(name string, bit int64, noState *js.Value) func(c js.FunctionCall) (js.Value, error) {
		return func(c js.FunctionCall) (js.Value, error) {
			return m.stateGetter(c.This, name, noState, func(v rs) js.Value { return r.Bool(v.has(bit)) })
		}
	}
	setState := func(name string, coerce bool) func(c js.FunctionCall) (js.Value, error) {
		return func(c js.FunctionCall) (js.Value, error) {
			st, err := c.This.GetProp(m.u.k.readableState)
			if err != nil || !st.ToBoolean() {
				return js.Value{}, err
			}
			x := c.Argument(0)
			if coerce {
				x = r.Bool(x.ToBoolean())
			}
			return js.Value{}, st.Set(name, x)
		}
	}
	tests := map[string]int64{"closed": kClosed, "destroyed": kDestroyed, "readableEnded": rEndEmitted, "readableObjectMode": kObjectMode}
	for _, g := range []struct {
		name string
		get  func(c js.FunctionCall) (js.Value, error)
		set  func(c js.FunctionCall) (js.Value, error)
	}{
		{"readable", func(c js.FunctionCall) (js.Value, error) {
			st, err := c.This.GetProp(m.u.k.readableState)
			if err != nil || !st.ToBoolean() {
				return f, err
			}
			readable, err := st.Get("readable")
			if err != nil || readable.IsBool() && !readable.ToBoolean() {
				return f, err
			}
			if m.own(st) {
				return r.Bool(!newRS(m, st).has(kDestroyed | kErrorEmitted | rEndEmitted)), nil
			}
			for _, name := range []string{"destroyed", "errorEmitted", "endEmitted"} {
				x, err := st.Get(name)
				if err != nil || x.ToBoolean() {
					return f, err
				}
			}
			return r.Bool(true), nil
		}, setState("readable", true)},
		{"readableDidRead", bitGetter("dataEmitted", rDataEmitted, nil), nil},
		{"readableAborted", func(c js.FunctionCall) (js.Value, error) {
			st, err := c.This.GetProp(m.u.k.readableState)
			if err != nil {
				return js.Value{}, err
			}
			readable, err := st.Get("readable")
			if err != nil || readable.IsBool() && !readable.ToBoolean() {
				return f, err
			}
			if m.own(st) {
				v := newRS(m, st)
				return r.Bool((v.has(kDestroyed) || v.held(kErrored, rfErrored).ToBoolean()) && !v.has(rEndEmitted)), nil
			}
			var vals [3]bool
			for i, name := range []string{"destroyed", "errored", "endEmitted"} {
				x, err := st.Get(name)
				if err != nil {
					return js.Value{}, err
				}
				vals[i] = x.ToBoolean()
			}
			return r.Bool((vals[0] || vals[1]) && !vals[2]), nil
		}, nil},
		{"readableHighWaterMark", func(c js.FunctionCall) (js.Value, error) {
			return m.stateGetter(c.This, "highWaterMark", nil, func(v rs) js.Value { return v.field(rfHWM) })
		}, nil},
		{"readableBuffer", func(c js.FunctionCall) (js.Value, error) {
			return m.stateGetter(c.This, "buffer", &undef, func(v rs) js.Value { return v.field(rfBuffer) })
		}, nil},
		{"readableFlowing", func(c js.FunctionCall) (js.Value, error) {
			return m.stateGetter(c.This, "flowing", nil, func(v rs) js.Value { return v.flowing() })
		}, setState("flowing", false)},
		{"readableLength", func(c js.FunctionCall) (js.Value, error) {
			return m.stateGetter(c.This, "length", nil, func(v rs) js.Value { return v.field(rfLength) })
		}, nil},
		{"readableObjectMode", bitGetter("objectMode", kObjectMode, &f), nil},
		{"readableEncoding", func(c js.FunctionCall) (js.Value, error) {
			return m.stateGetter(c.This, "encoding", &null, func(v rs) js.Value { return v.held(rEncoding, rfEncoding) })
		}, nil},
		{"errored", func(c js.FunctionCall) (js.Value, error) {
			return m.stateGetter(c.This, "errored", &null, func(v rs) js.Value { return v.held(kErrored, rfErrored) })
		}, nil},
		{"closed", bitGetter("closed", kClosed, &f), nil},
		{"destroyed", bitGetter("destroyed", kDestroyed, &f), setState("destroyed", false)},
		{"readableEnded", bitGetter("endEmitted", rEndEmitted, &f), nil},
	} {
		// node writes these accessors as `get: function()`, the others as `get()` methods.
		accessor := r.NewLentMethod
		switch g.name {
		case "readableAborted", "readableBuffer", "readableDidRead", "readableFlowing", "readableHighWaterMark":
			accessor = func(name string, length int, fn js.Func) (js.Value, error) {
				return goutil.LentFunction(r, name, length, fn)
			}
		}
		get, err := accessor("get", 0, g.get)
		if err != nil {
			return err
		}
		if bit, ok := tests[g.name]; ok {
			if err := setFieldTest(r, get, bitsSet(bit), readableState); err != nil {
				return err
			}
		}
		var set js.Value
		if g.set != nil {
			if set, err = accessor("set", 1, g.set); err != nil {
				return err
			}
		}
		if err := proto.DefineAccessorProperty(g.name, get, set, false, false); err != nil {
			return err
		}
	}
	return nil
}

func (m *readableMod) asyncDispose(c js.FunctionCall) (js.Value, error) {
	r := m.r
	this := c.This
	var errv js.Value
	destroyed, err := this.Get("destroyed")
	if err != nil {
		return js.Value{}, err
	}
	if !destroyed.ToBoolean() {
		ended, err := this.Get("readableEnded")
		if err != nil {
			return js.Value{}, err
		}
		errv = m.u.null()
		if !ended.ToBoolean() {
			if errv, err = r.New(m.abortError); err != nil {
				return js.Value{}, err
			}
		}
		if _, err := m.invoke(this, "destroy", errv); err != nil {
			return js.Value{}, err
		}
	}
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	data, err := r.NewArray(p, errv)
	if err != nil {
		return js.Value{}, err
	}
	cb, err := m.disposeDone.New(data)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.eos.Call(js.Value{}, this, cb); err != nil {
		ex, ok := err.(*js.Exception)
		if !ok {
			return js.Value{}, err
		}
		return p, r.RejectPromise(p, ex.Value())
	}
	return p, nil
}

func (m *readableMod) wrapStatic(src, options js.Value) (js.Value, error) {
	r := m.r
	om, err := src.Get("readableObjectMode")
	if err != nil {
		return js.Value{}, err
	}
	if om.IsNullish() {
		if om, err = src.Get("objectMode"); err != nil {
			return js.Value{}, err
		}
		if om.IsNullish() {
			om = r.Bool(true)
		}
	}
	opts, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := opts.DefineDataProperty("objectMode", om, true, true, true); err != nil {
		return js.Value{}, err
	}
	if err := opts.CopyDataProperties(options); err != nil {
		return js.Value{}, err
	}
	data, err := r.NewArray(src)
	if err != nil {
		return js.Value{}, err
	}
	destroy, err := m.wrapDestroy.New(data)
	if err != nil {
		return js.Value{}, err
	}
	if err := opts.DefineDataProperty("destroy", destroy, true, true, true); err != nil {
		return js.Value{}, err
	}
	readable, err := r.New(m.ctor, opts)
	if err != nil {
		return js.Value{}, err
	}
	return m.invoke(readable, "wrap", src)
}

func nullishName(v js.Value) string {
	if v.IsNull() {
		return "null"
	}
	return "undefined"
}

type readableKey struct{}

func readableOf(r *js.Runtime) (*readableMod, error) {
	m, ok := r.Data(readableKey{}).(*readableMod)
	if !ok {
		var err error
		if err = r.Unscoped(func() (err error) {
			m, err = newReadable(r)
			return err
		}); err != nil {
			return nil, err
		}
		r.SetData(readableKey{}, m)
	}
	return m, nil
}

// Method is the Go body of f when f is Readable.prototype's on, push or read as this module made
// it, for another module's Go to run directly while a stream's method is still f (docs/86).
func Method(r *js.Runtime, f js.Value) (js.Func, bool) {
	m, ok := r.Data(readableKey{}).(*readableMod)
	if !ok {
		return nil, false
	}
	for _, h := range [...]hostFn{m.onFn, m.pushFn, m.readFn} {
		if h.fn != nil && f.StrictEquals(h.v) {
			return h.fn, true
		}
	}
	return nil, false
}

func loadReadable(r *js.Runtime, module js.Value) error {
	m, err := readableOf(r)
	if err != nil {
		return err
	}
	return module.Set("exports", m.ctor)
}

func newReadable(r *js.Runtime) (*readableMod, error) {
	u, err := utilsOf(r)
	if err != nil {
		return nil, err
	}
	d, err := destroyOf(r)
	if err != nil {
		return nil, err
	}
	m := &readableMod{r: r, u: u, d: d, hwm: hwmOf(r), dbg: builtin.Debuglog(r, "stream"), fr: newReadableFrames(r)}
	m.readFn.k, m.pushFn.k, m.onFn.k, m.underRead.k = u.k.read, u.k.push, u.k.on, u.k.uRead
	get := func(mod string, path ...string) (js.Value, error) {
		v, err := builtin.Require(r, mod)
		if err != nil {
			return js.Value{}, err
		}
		for _, p := range path {
			if v, err = v.Get(p); err != nil {
				return js.Value{}, err
			}
		}
		return v.Keep(), nil
	}
	if m.promise, err = primordial(r, "Promise"); err != nil {
		return nil, err
	}
	ee, err := require.Require(r, "events")
	if err != nil {
		return nil, err
	}
	eeProto, err := ee.Get("prototype")
	if err != nil {
		return nil, err
	}
	captureRejection, err := ee.Get("captureRejectionSymbol")
	if err != nil {
		return nil, err
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return nil, err
	}
	primordial := func(name string) (js.Value, error) {
		v, err := prim.Get(name)
		return v.Keep(), err
	}
	for _, x := range []struct {
		dst *js.Value
		f   func() (js.Value, error)
	}{
		{&m.eeOn, func() (js.Value, error) { v, err := eeProto.Get("on"); return v.Keep(), err }},
		{&m.eeRemoveListener, func() (js.Value, error) { v, err := eeProto.Get("removeListener"); return v.Keep(), err }},
		{&m.eeRemoveAll, func() (js.Value, error) { v, err := eeProto.Get("removeAllListeners"); return v.Keep(), err }},
		{&m.streamCtor, func() (js.Value, error) { return get("internal/streams/legacy", "Stream") }},
		{&m.prependListener, func() (js.Value, error) { return get("internal/streams/legacy", "prependListener") }},
		{&m.buffer, func() (js.Value, error) { return get("buffer", "Buffer") }},
		{&m.bufferFrom, func() (js.Value, error) { return get("buffer", "Buffer", "from") }},
		{&m.bufferProto, func() (js.Value, error) { return get("buffer", "Buffer", "prototype") }},
		{&m.bufferAlloc, func() (js.Value, error) { return get("buffer", "Buffer", "alloc") }},
		{&m.bufferAllocUnsafe, func() (js.Value, error) { return get("buffer", "Buffer", "allocUnsafe") }},
		{&m.bufferIsEncoding, func() (js.Value, error) { return get("buffer", "Buffer", "isEncoding") }},
		{&m.stringDecoder, func() (js.Value, error) { return get("string_decoder", "StringDecoder") }},
		{&m.eos, func() (js.Value, error) { return get("internal/streams/end-of-stream") }},
		{&m.addAbortSignal, func() (js.Value, error) { return get("internal/streams/add-abort-signal", "addAbortSignal") }},
		{&m.abortError, func() (js.Value, error) { return get("internal/errors", "AbortError") }},
		{&m.aggregate, func() (js.Value, error) { return get("internal/errors", "aggregateTwoErrors") }},
		{&m.errUnknownEncoding, func() (js.Value, error) { return get("internal/errors", "codes", "ERR_UNKNOWN_ENCODING") }},
		{&m.errInvalidArgType, func() (js.Value, error) { return get("internal/errors", "codes", "ERR_INVALID_ARG_TYPE") }},
		{&m.errMethodNotImplemented, func() (js.Value, error) { return get("internal/errors", "codes", "ERR_METHOD_NOT_IMPLEMENTED") }},
		{&m.errOutOfRange, func() (js.Value, error) { return get("internal/errors", "codes", "ERR_OUT_OF_RANGE") }},
		{&m.errPushAfterEOF, func() (js.Value, error) { return get("internal/errors", "codes", "ERR_STREAM_PUSH_AFTER_EOF") }},
		{&m.errUnshiftAfterEnd, func() (js.Value, error) {
			return get("internal/errors", "codes", "ERR_STREAM_UNSHIFT_AFTER_END_EVENT")
		}},
		{&m.set, func() (js.Value, error) { return primordial("SafeSet") }},
		{&m.parseInt, func() (js.Value, error) { return primordial("NumberParseInt") }},
	} {
		if *x.dst, err = x.f(); err != nil {
			return nil, err
		}
	}
	for _, f := range []struct {
		dst *js.Value
		fn  func(c js.FunctionCall) error
	}{
		{&m.emitReadableNT, func(c js.FunctionCall) error { return m.emitReadableNow(c.Argument(0)) }},
		{&m.maybeReadMoreNT, func(c js.FunctionCall) error { return m.maybeReadMoreNow(c.Argument(0), newRS(m, c.Argument(1))) }},
		{&m.resumeNT, func(c js.FunctionCall) error { return m.resumeNow(c.Argument(0), newRS(m, c.Argument(1))) }},
		{&m.nReadingNT, func(c js.FunctionCall) error {
			if m.dbg.On() {
				if err := m.debug("readable nexttick read 0"); err != nil {
					return err
				}
			}
			return m.r.InFrame(m.fr.nReading, js.Value{}, func() error {
				_, err := m.readFn.invoke(c.Argument(0), m.num(0))
				return err
			})
		}},
		{&m.updateListeningNT, func(c js.FunctionCall) error { return m.updateReadableListening(c.Argument(0)) }},
		{&m.endReadableNT, func(c js.FunctionCall) error { return m.endReadableNow(c.Argument(0), c.Argument(1)) }},
		{&m.endWritableNT, func(c js.FunctionCall) error { return m.endWritableNow(c.Argument(0)) }},
	} {
		fn := f.fn
		v, err := r.NewLentMethod("", 0, func(c js.FunctionCall) (js.Value, error) { return js.Value{}, fn(c) })
		if err != nil {
			return nil, err
		}
		*f.dst = v.Keep()
	}
	for _, t := range []struct {
		dst    **js.FunctionTemplate
		name   string
		length int
		fn     js.Func
	}{
		{&m.constructDone, "", 0, m.onConstructed},
		{&m.disposeDone, "", 1, func(c js.FunctionCall) (js.Value, error) {
			p, e := at0(c.Data, 0), c.Argument(0)
			if e.ToBoolean() && !e.StrictEquals(at0(c.Data, 1)) {
				return js.Value{}, r.RejectPromise(p, e)
			}
			return js.Value{}, r.ResolvePromise(p, m.u.null())
		}},
		{&m.wrapDestroy, "destroy", 2, func(c js.FunctionCall) (js.Value, error) {
			e := c.Argument(0)
			if err := m.d.destroyer(at0(c.Data, 0), e); err != nil {
				return js.Value{}, err
			}
			_, err := c.Argument(1).Call(js.Value{}, e)
			return js.Value{}, err
		}},
	} {
		if *t.dst, err = r.NewFunctionTemplate(t.name, t.length, t.fn); err != nil {
			return nil, err
		}
	}
	for _, e := range []struct {
		dst *hostFn
		f   js.Value
	}{{&m.eeOnFn, m.eeOn}, {&m.eeRemoveFn, m.eeRemoveListener}, {&m.eeRemoveAllFn, m.eeRemoveAll}} {
		if fn, ok := events.Method(r, e.f); ok {
			e.dst.v, e.dst.fn = e.f, fn
		}
	}
	if err := m.pipeTemplates(); err != nil {
		return nil, err
	}
	if err := m.wrapTemplates(); err != nil {
		return nil, err
	}
	if err := m.iterTemplates(); err != nil {
		return nil, err
	}
	if err := m.fromTemplates(); err != nil {
		return nil, err
	}

	stateCtor, err := r.NewLentConstructor("ReadableState", func(c js.FunctionCall) (js.Value, error) {
		if !c.This.IsObject() {
			return js.Value{}, r.ThrowTypeError("Class constructor ReadableState cannot be invoked without 'new'")
		}
		return js.Value{}, m.initState(c.This, c.Argument(0), c.Argument(2))
	})
	if err != nil {
		return nil, err
	}
	if m.stateProto, err = stateCtor.Get("prototype"); err != nil {
		return nil, err
	}
	if err := m.stateAccessors(m.stateProto); err != nil {
		return nil, err
	}
	ctor, err := r.NewLentConstructor("Readable", m.construct)
	if err != nil {
		return nil, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return nil, err
	}
	m.ctor, m.proto, m.stateCtor, m.stateProto = ctor.Keep(), proto.Keep(), stateCtor.Keep(), m.stateProto.Keep()
	if err := m.inspectSetup(prim); err != nil {
		return nil, err
	}
	for _, l := range []struct {
		fn js.Value
		n  int
	}{{ctor, 1}, {stateCtor, 3}} {
		if err := l.fn.DefineDataProperty("length", m.num(float64(l.n)), false, false, true); err != nil {
			return nil, err
		}
	}
	streamProto, err := m.streamCtor.Get("prototype")
	if err != nil {
		return nil, err
	}
	if err := proto.SetPrototype(streamProto); err != nil {
		return nil, err
	}
	if err := ctor.SetPrototype(m.streamCtor); err != nil {
		return nil, err
	}
	if err := ctor.Set("ReadableState", stateCtor); err != nil {
		return nil, err
	}

	destroy, err := get("internal/streams/destroy", "destroy")
	if err != nil {
		return nil, err
	}
	undestroy, err := get("internal/streams/destroy", "undestroy")
	if err != nil {
		return nil, err
	}
	asyncDisposeSym, err := r.Symbol("asyncDispose")
	if err != nil {
		return nil, err
	}
	asyncIteratorSym, err := r.Symbol("asyncIterator")
	if err != nil {
		return nil, err
	}
	methods := []struct {
		key    any
		length int
		fn     js.Func
	}{
		{"_destroy", 2, func(c js.FunctionCall) (js.Value, error) {
			_, err := c.Argument(1).Call(js.Value{}, c.Argument(0))
			return js.Value{}, err
		}},
		{captureRejection, 1, func(c js.FunctionCall) (js.Value, error) {
			_, err := m.invoke(c.This, "destroy", c.Argument(0))
			return js.Value{}, err
		}},
		{asyncDisposeSym, 0, m.asyncDispose},
		{"push", 2, m.push},
		{"unshift", 2, m.unshift},
		{"isPaused", 0, m.isPaused},
		{"setEncoding", 1, m.setEncoding},
		{"read", 1, m.read},
		{"_read", 1, func(js.FunctionCall) (js.Value, error) {
			e, err := r.New(m.errMethodNotImplemented, m.str("_read()"))
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, r.Throw(e)
		}},
		{"pipe", 2, m.pipe},
		{"unpipe", 1, m.unpipe},
		{"on", 2, m.on},
		{"removeListener", 2, m.removeListener},
		{"removeAllListeners", 1, m.removeAllListeners},
		{"resume", 0, m.resume},
		{"pause", 0, m.pause},
		{"wrap", 1, m.wrap},
		{asyncIteratorSym, 0, m.asyncIterator},
		{"iterator", 1, m.iterator},
	}
	if err := proto.Set("destroy", destroy); err != nil {
		return nil, err
	}
	if err := proto.Set("_undestroy", undestroy); err != nil {
		return nil, err
	}
	for _, x := range methods {
		fn, err := goutil.LentFunction(r, "", x.length, x.fn)
		if err != nil {
			return nil, err
		}
		switch k := x.key.(type) {
		case string:
			err = proto.Set(k, fn)
		case js.Value:
			err = proto.SetKey(k, fn)
		}
		if err != nil {
			return nil, err
		}
		switch x.key {
		case "read":
			m.readFn.v, m.readFn.fn = fn.Keep(), x.fn
		case "push":
			m.pushFn.v, m.pushFn.fn = fn.Keep(), x.fn
		case "on":
			m.onFn.v, m.onFn.fn = fn.Keep(), x.fn
			err = proto.Set("addListener", fn)
		case "removeListener":
			err = proto.Set("off", fn)
		}
		if err != nil {
			return nil, err
		}
	}
	if err := m.getters(proto); err != nil {
		return nil, err
	}

	for _, s := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"_fromList", 2, func(c js.FunctionCall) (js.Value, error) {
			n, err := c.Argument(0).ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			return m.fromList(n, newRS(m, c.Argument(1)))
		}},
		{"from", 2, func(c js.FunctionCall) (js.Value, error) {
			return m.from(m.ctor, c.Argument(0), c.Argument(1))
		}},
		{"fromWeb", 2, func(c js.FunctionCall) (js.Value, error) {
			a, err := adaptersOf(r)
			if err != nil {
				return js.Value{}, err
			}
			return a.readableFromWeb(c.Argument(0), c.Argument(1))
		}},
		{"toWeb", 2, func(c js.FunctionCall) (js.Value, error) {
			a, err := adaptersOf(r)
			if err != nil {
				return js.Value{}, err
			}
			return a.readableToWeb(c.Argument(0), c.Argument(1))
		}},
		{"wrap", 2, func(c js.FunctionCall) (js.Value, error) { return m.wrapStatic(c.Argument(0), c.Argument(1)) }},
	} {
		name := ""
		if s.name == "_fromList" {
			name = "fromList"
		}
		fn, err := goutil.LentFunction(r, name, s.length, s.fn)
		if err != nil {
			return nil, err
		}
		if err := ctor.Set(s.name, fn); err != nil {
			return nil, err
		}
	}
	return m, nil
}
