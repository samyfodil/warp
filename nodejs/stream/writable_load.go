package stream

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

// wstate is this._writableState for a Writable.prototype getter: its bits read from the fields,
// or from st[kState] for a state made elsewhere; present false when there is no state.
func (m *writableMod) wstate(this js.Value) (st js.Value, b int64, present bool, err error) {
	if st, err = this.GetProp(m.u.k.writableState); err != nil || !st.ToBoolean() {
		return st, 0, false, err
	}
	if bits, ok := writableBits(st); ok {
		return st, bits, true, nil
	}
	k, err := st.GetKey(m.u.symbol("kState"))
	if err != nil {
		return st, 0, true, err
	}
	f, _ := k.ToNumber()
	return st, int64(f), true, nil
}

// wfield is st[name], from the field i for a state made here.
func (m *writableMod) wfield(st js.Value, i int, name string) (js.Value, error) {
	if st.InternalFieldCount() == wfCount {
		return newWS(m, st).field(i), nil
	}
	return st.Get(name)
}

func (m *writableMod) getters(proto js.Value) error {
	r := m.r
	bitGetter := func(mask, want int64) func(c js.FunctionCall) (js.Value, error) {
		return func(c js.FunctionCall) (js.Value, error) {
			_, b, ok, err := m.wstate(c.This)
			return r.Bool(ok && b&mask == want), err
		}
	}
	tests := map[string]*fieldTest{
		"closed":             bitsAre(kClosed, kClosed),
		"destroyed":          bitsAre(kDestroyed, kDestroyed),
		"writable":           {wEnding | wEnded | kDestroyed | kErrored, 0, wHasWritable | wWritable, wHasWritable},
		"writableFinished":   bitsAre(wFinished, wFinished),
		"writableObjectMode": bitsAre(kObjectMode, kObjectMode),
		"writableEnded":      bitsAre(wEnding, wEnding),
		"writableNeedDrain":  bitsAre(kDestroyed|wEnding|wNeedDrain, wNeedDrain),
	}
	fieldGetter := func(i int, name string, noState js.Value) func(c js.FunctionCall) (js.Value, error) {
		return func(c js.FunctionCall) (js.Value, error) {
			st, _, ok, err := m.wstate(c.This)
			if err != nil || !ok {
				return noState, err
			}
			return m.wfield(st, i, name)
		}
	}
	for _, g := range []struct {
		name     string
		get, set func(c js.FunctionCall) (js.Value, error)
	}{
		{"closed", bitGetter(kClosed, kClosed), nil},
		{"destroyed", bitGetter(kDestroyed, kDestroyed), func(c js.FunctionCall) (js.Value, error) {
			st, b, ok, err := m.wstate(c.This)
			if err != nil || !ok {
				return js.Value{}, err
			}
			if c.Argument(0).ToBoolean() {
				b |= kDestroyed
			} else {
				b &^= kDestroyed
			}
			if st.InternalFieldCount() == wfCount {
				newWS(m, st).setBits(b)
				return js.Value{}, nil
			}
			return js.Value{}, st.SetKey(m.u.symbol("kState"), r.Number(float64(b)))
		}},
		{"writable", func(c js.FunctionCall) (js.Value, error) {
			st, b, ok, err := m.wstate(c.This)
			if err != nil || !ok {
				return r.Bool(false), err
			}
			w, err := m.u.stateGet(st, "writable")
			if err != nil {
				return js.Value{}, err
			}
			return r.Bool(!(w.IsBool() && !w.ToBoolean()) && b&(wEnding|wEnded|kDestroyed|kErrored) == 0), nil
		}, func(c js.FunctionCall) (js.Value, error) {
			st, err := c.This.GetProp(m.u.k.writableState)
			if err != nil || !st.ToBoolean() {
				return js.Value{}, err
			}
			x := r.Bool(c.Argument(0).ToBoolean())
			if st.InternalFieldCount() == wfCount {
				v := newWS(m, st)
				if x.ToBoolean() {
					v.on(wHasWritable | wWritable)
				} else {
					v.setBits(v.bits()&^wWritable | wHasWritable)
				}
				return js.Value{}, nil
			}
			return js.Value{}, st.Set("writable", x)
		}},
		{"writableFinished", bitGetter(wFinished, wFinished), nil},
		{"writableObjectMode", bitGetter(kObjectMode, kObjectMode), nil},
		{"writableBuffer", func(c js.FunctionCall) (js.Value, error) {
			st, _, ok, err := m.wstate(c.This)
			if err != nil || !ok {
				return st, err
			}
			if st.InternalFieldCount() == wfCount {
				v := newWS(m, st)
				return v.entries(int64(v.num(wfBufferedIndex)), true)
			}
			return m.invoke(st, "getBuffer")
		}, nil},
		{"writableEnded", bitGetter(wEnding, wEnding), nil},
		{"writableNeedDrain", bitGetter(kDestroyed|wEnding|wNeedDrain, wNeedDrain), nil},
		{"writableHighWaterMark", fieldGetter(wfHWM, "highWaterMark", js.Value{}), nil},
		{"writableCorked", fieldGetter(wfCorked, "corked", r.Number(0)), nil},
		{"writableLength", fieldGetter(wfLength, "length", js.Value{}), nil},
		{"errored", func(c js.FunctionCall) (js.Value, error) {
			st, _, ok, err := m.wstate(c.This)
			if err != nil || !ok {
				return m.u.null(), err
			}
			return m.u.stateGet(st, "errored")
		}, nil},
		{"writableAborted", func(c js.FunctionCall) (js.Value, error) {
			st, b, ok, err := m.wstate(c.This)
			if err != nil {
				return js.Value{}, err
			}
			if !ok {
				return js.Value{}, r.ThrowTypeError("Cannot read properties of %s (reading 'Symbol(kState)')", nullishName(st))
			}
			return r.Bool(b&(wHasWritable|wWritable) != wHasWritable && b&(kDestroyed|kErrored) != 0 && b&wFinished == 0), nil
		}, nil},
	} {
		var get js.Value
		var err error
		// node's writableAborted getter is a `get: function()`, the others are `get()` methods.
		if g.name == "writableAborted" {
			get, err = goutil.LentFunction(r, "get", 0, g.get)
		} else {
			get, err = r.NewLentMethod("get", 0, g.get)
		}
		if err != nil {
			return err
		}
		if t := tests[g.name]; t != nil {
			if err := setFieldTest(r, get, t, writableState); err != nil {
				return err
			}
		}
		var set js.Value
		if g.set != nil {
			if set, err = r.NewLentMethod("set", 1, g.set); err != nil {
				return err
			}
		}
		if err := proto.DefineAccessorProperty(g.name, get, set, false, false); err != nil {
			return err
		}
	}
	return nil
}

type writableKey struct{}

func loadWritable(r *js.Runtime, module js.Value) error {
	m, ok := r.Data(writableKey{}).(*writableMod)
	if !ok {
		var err error
		if err = r.Unscoped(func() (err error) {
			m, err = newWritable(r)
			return err
		}); err != nil {
			return err
		}
		r.SetData(writableKey{}, m)
	}
	return module.Set("exports", m.ctor)
}

func newWritable(r *js.Runtime) (*writableMod, error) {
	u, err := utilsOf(r)
	if err != nil {
		return nil, err
	}
	d, err := destroyOf(r)
	if err != nil {
		return nil, err
	}
	m := &writableMod{r: r, u: u, d: d, hwm: hwmOf(r), fr: newWritableFrames(r)}
	m.underWrite.k = u.k.uWrite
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
	code := func(name string) func() (js.Value, error) {
		return func() (js.Value, error) { return get("internal/errors", "codes", name) }
	}
	events, err := require.Require(r, "events")
	if err != nil {
		return nil, err
	}
	captureRejection, err := events.Get("captureRejectionSymbol")
	if err != nil {
		return nil, err
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return nil, err
	}
	for _, x := range []struct {
		dst *js.Value
		f   func() (js.Value, error)
	}{
		{&m.streamCtor, func() (js.Value, error) { return get("internal/streams/legacy", "Stream") }},
		{&m.buffer, func() (js.Value, error) { return get("buffer", "Buffer") }},
		{&m.bufferProto, func() (js.Value, error) { return get("buffer", "Buffer", "prototype") }},
		{&m.bufferFrom, func() (js.Value, error) { return get("buffer", "Buffer", "from") }},
		{&m.bufferIsEncoding, func() (js.Value, error) { return get("buffer", "Buffer", "isEncoding") }},
		{&m.eos, func() (js.Value, error) { return get("internal/streams/end-of-stream") }},
		{&m.addAbortSignal, func() (js.Value, error) { return get("internal/streams/add-abort-signal", "addAbortSignal") }},
		{&m.abortError, func() (js.Value, error) { return get("internal/errors", "AbortError") }},
		{&m.errInvalidArgType, code("ERR_INVALID_ARG_TYPE")},
		{&m.errMethodNotImplemented, code("ERR_METHOD_NOT_IMPLEMENTED")},
		{&m.errMultipleCallback, code("ERR_MULTIPLE_CALLBACK")},
		{&m.errAlreadyFinished, code("ERR_STREAM_ALREADY_FINISHED")},
		{&m.errCannotPipe, code("ERR_STREAM_CANNOT_PIPE")},
		{&m.errDestroyed, code("ERR_STREAM_DESTROYED")},
		{&m.errNullValues, code("ERR_STREAM_NULL_VALUES")},
		{&m.errWriteAfterEnd, code("ERR_STREAM_WRITE_AFTER_END")},
		{&m.errUnknownEncoding, code("ERR_UNKNOWN_ENCODING")},
		{&m.toLowerCase, func() (js.Value, error) { v, err := prim.Get("StringPrototypeToLowerCase"); return v.Keep(), err }},
	} {
		if *x.dst, err = x.f(); err != nil {
			return nil, err
		}
	}
	nop, err := goutil.LentFunction(r, "nop", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	if err != nil {
		return nil, err
	}
	m.nop = nop.Keep()
	num := func(x js.Value) float64 {
		f, _ := x.ToNumber()
		return f
	}
	for _, f := range []struct {
		dst *js.Value
		fn  func(c js.FunctionCall) error
	}{
		{&m.afterWriteNT, func(c js.FunctionCall) error {
			return m.afterWrite(c.Argument(0), newWS(m, c.Argument(1)), num(c.Argument(2)), c.Argument(3))
		}},
		{&m.afterWriteTickNT, func(c js.FunctionCall) error {
			info := c.Argument(0)
			return m.afterWriteTick(at0(info, 2), newWS(m, at0(info, 3)), info)
		}},
		{&m.onwriteErrorNT, func(c js.FunctionCall) error {
			return m.onwriteError(c.Argument(0), newWS(m, c.Argument(1)), c.Argument(2), c.Argument(3))
		}},
		{&m.finishNT, func(c js.FunctionCall) error { return m.finish(c.Argument(0), newWS(m, c.Argument(1))) }},
		{&m.finishMaybeNT, func(c js.FunctionCall) error {
			v := newWS(m, c.Argument(1))
			if m.needFinish(v) {
				return m.r.InFrame(m.fr.finishTick, js.Value{}, func() error { return m.finish(c.Argument(0), v) })
			}
			v.add(wfPendingcb, -1)
			return nil
		}},
		{&m.errorBufferNT, func(c js.FunctionCall) error { return m.errorBuffer(newWS(m, c.Argument(0))) }},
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
		{&m.onwriteT, "bound onwrite", 1, m.onwrite},
		{&m.constructDone, "", 0, func(c js.FunctionCall) (js.Value, error) {
			stream := c.Data
			st, err := stream.GetProp(m.u.k.writableState)
			if err != nil {
				return js.Value{}, err
			}
			var v js.Value
			err = m.r.InFrame(m.fr.constructed, c.This, func() (err error) {
				v, err = m.invokeKey(st, m.u.symbol("kOnConstructed"), stream)
				return err
			})
			return v, err
		}},
		{&m.finalDone, "", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.r.InFrame(m.fr.finalDone, js.Value{}, func() error {
				return m.onFinish(at0(c.Data, 0), newWS(m, at0(c.Data, 1)), c.Argument(0))
			})
		}},
		{&m.writevDone, "", 1, func(c js.FunctionCall) (js.Value, error) {
			buffered := at0(c.Data, 0)
			from := int64(num(at0(c.Data, 1)))
			n, err := buffered.Length()
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.r.InFrame(m.fr.writevCb, js.Value{}, func() error {
				for i := from*3 + 2; i < n; i += 3 {
					if err := m.call(at0(buffered, int(i)), c.Argument(0)); err != nil {
						return err
					}
				}
				return nil
			})
		}},
		{&m.disposeDone, "", 1, func(c js.FunctionCall) (js.Value, error) {
			p, e := at0(c.Data, 0), c.Argument(0)
			if e.ToBoolean() {
				name, err := e.Get("name")
				if err != nil {
					return js.Value{}, err
				}
				if !(name.IsString() && name.String() == "AbortError") {
					return js.Value{}, r.RejectPromise(p, e)
				}
			}
			return js.Value{}, r.ResolvePromise(p, m.u.null())
		}},
	} {
		if *t.dst, err = r.NewFunctionTemplate(t.name, t.length, t.fn); err != nil {
			return nil, err
		}
	}

	stateCtor, err := r.NewLentConstructor("WritableState", func(c js.FunctionCall) (js.Value, error) {
		if !c.This.IsObject() {
			return js.Value{}, r.ThrowTypeError("Class constructor WritableState cannot be invoked without 'new'")
		}
		return js.Value{}, m.initState(c.This, c.Argument(0), c.Argument(1), c.Argument(2))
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
	ctor, err := r.NewLentConstructor("Writable", m.construct)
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
		if err := l.fn.DefineDataProperty("length", r.Number(float64(l.n)), false, false, true); err != nil {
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
	hasInstanceSym, err := r.Symbol("hasInstance")
	if err != nil {
		return nil, err
	}
	hasInstance, err := goutil.LentFunction(r, "value", 1, m.hasInstance)
	if err != nil {
		return nil, err
	}
	if err := ctor.DefineDataProperty(hasInstanceSym, hasInstance, false, false, false); err != nil {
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
	for _, x := range []struct {
		key    any
		length int
		fn     js.Func
	}{
		{"pipe", 0, func(c js.FunctionCall) (js.Value, error) {
			e, err := r.New(m.errCannotPipe)
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.d.errorOrDestroy(c.This, e, false)
		}},
		{"write", 3, nil},
		{"cork", 0, m.cork},
		{"uncork", 0, m.uncork},
		{"setDefaultEncoding", 1, m.setDefaultEncoding},
		{"_write", 3, m.defaultWrite},
		{"_writev", 0, nil},
		{"end", 3, m.end},
		{"getters", 0, nil},
		{"destroy", 2, m.destroy},
		{"_undestroy", 0, nil},
		{"_destroy", 2, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.call(c.Argument(1), c.Argument(0))
		}},
		{captureRejection, 1, func(c js.FunctionCall) (js.Value, error) {
			_, err := m.invoke(c.This, "destroy", c.Argument(0))
			return js.Value{}, err
		}},
		{asyncDisposeSym, 0, m.asyncDispose},
	} {
		var fn js.Value
		switch x.key {
		case "getters":
			// node defines its accessors between end and destroy.
			if err := m.getters(proto); err != nil {
				return nil, err
			}
			continue
		case "write":
			if fn, err = goutil.RawFunction(r, "", x.length, m.write); err != nil {
				return nil, err
			}
		case "_writev":
			fn = m.u.null()
		case "_undestroy":
			fn = undestroy
		default:
			name := ""
			if x.key == "setDefaultEncoding" {
				name = "setDefaultEncoding"
			}
			if fn, err = goutil.LentFunction(r, name, x.length, x.fn); err != nil {
				return nil, err
			}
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
	}
	if err := ctor.Set("WritableState", stateCtor); err != nil {
		return nil, err
	}
	for _, s := range []struct {
		name   string
		length int
		fn     func(a *adaptersMod, c js.FunctionCall) (js.Value, error)
	}{
		{"fromWeb", 2, func(a *adaptersMod, c js.FunctionCall) (js.Value, error) {
			return a.writableFromWeb(c.Argument(0), c.Argument(1))
		}},
		{"toWeb", 1, func(a *adaptersMod, c js.FunctionCall) (js.Value, error) { return a.writableToWeb(c.Argument(0)) }},
	} {
		fn := s.fn
		static, err := goutil.LentFunction(r, "", s.length, func(c js.FunctionCall) (js.Value, error) {
			a, err := adaptersOf(r)
			if err != nil {
				return js.Value{}, err
			}
			return fn(a, c)
		})
		if err != nil {
			return nil, err
		}
		if err := ctor.Set(s.name, static); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func (m *writableMod) invokeKey(o, key js.Value, args ...js.Value) (js.Value, error) {
	f, err := o.GetKey(key)
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(o, args...)
}

func init() { builtin.RegisterInternal("internal/streams/writable", loadWritable) }
