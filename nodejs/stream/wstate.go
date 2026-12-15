package stream

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// WritableState bits beyond the shared ones (writable.js), in its bits field.
const (
	wSync = 1 << (9 + iota)
	wFinalCalled
	wNeedDrain
	wEnding
	wFinished
	wDecodeStrings
	wWriting
	wBufferProcessing
	wPrefinished
	wAllBuffers
	wAllNoop
	wOnFinished
	wHasWritable
	wWritable
	wCorked
	wDefaultUTF8Encoding
	wWriteCb
	wExpectWriteCb
	wAfterWriteTickInfo
	wAfterWritePending
	wBuffered
	wEnded
)

// A WritableState's internal fields (docs/78). The buffered writes are one array of
// chunk/encoding/callback triples; bufferedIndex counts triples.
const (
	wfBits = iota
	wfHWM
	wfLength
	wfCorked
	wfWritelen
	wfBufferedIndex
	wfPendingcb
	wfOnwrite
	wfWritecb
	wfTick
	wfBuffered
	wfErrored
	wfDefaultEncoding
	wfOnFinished
	wfCount
)

// ws is a WritableState's fields, found once (f) for the operation that holds it.
type ws struct {
	m *writableMod
	s js.Value
	f js.Fields
}

func newWS(m *writableMod, s js.Value) ws { return ws{m, s, s.Fields()} }

func (v ws) bits() int64 {
	f, _ := v.f.Number(wfBits)
	return int64(f)
}

func (v ws) setBits(b int64)    { v.f.SetNumber(wfBits, float64(b)) }
func (v ws) has(b int64) bool   { return v.bits()&b != 0 }
func (v ws) on(b int64)         { v.setBits(v.bits() | b) }
func (v ws) off(b int64)        { v.setBits(v.bits() &^ b) }
func (v ws) mask(b int64) int64 { return v.bits() & b }

func (v ws) num(i int) float64 {
	f, _ := v.f.Number(i)
	return f
}

func (v ws) setNum(i int, f float64) { v.f.SetNumber(i, f) }
func (v ws) add(i int, d float64)    { v.setNum(i, v.num(i)+d) }

func (v ws) field(i int) js.Value { return v.f.Get(i) }

func (v ws) setField(i int, x js.Value) error { return v.f.Set(i, x) }

func (v ws) errored() js.Value {
	if v.has(kErrored) {
		return v.field(wfErrored)
	}
	return v.m.u.null()
}

func (v ws) setErrored(x js.Value) error {
	if !x.ToBoolean() {
		v.off(kErrored)
		return nil
	}
	if err := v.setField(wfErrored, x); err != nil {
		return err
	}
	v.on(kErrored)
	return nil
}

func (v ws) defaultEncoding() js.Value {
	if v.has(wDefaultUTF8Encoding) {
		return v.m.u.k.utf8.Value()
	}
	return v.field(wfDefaultEncoding)
}

func (v ws) setDefaultEncoding(x js.Value) error {
	if x.IsString() {
		if s := x.String(); s == "utf8" || s == "utf-8" {
			v.on(wDefaultUTF8Encoding)
			return nil
		}
	}
	v.off(wDefaultUTF8Encoding)
	return v.setField(wfDefaultEncoding, x)
}

// writecb is state.writecb: nop when unset.
func (v ws) writecb() js.Value {
	if v.has(wWriteCb) {
		return v.field(wfWritecb)
	}
	return v.m.nop
}

func (v ws) setWritecb(x js.Value) error {
	if err := v.setField(wfWritecb, x); err != nil {
		return err
	}
	if x.ToBoolean() {
		v.on(wWriteCb)
	} else {
		v.off(wWriteCb)
	}
	return nil
}

// resetBuffer is node's.
func (v ws) resetBuffer() error {
	if err := v.setField(wfBuffered, v.m.u.null()); err != nil {
		return err
	}
	v.setNum(wfBufferedIndex, 0)
	v.setBits(v.bits()&^wBuffered | wAllBuffers | wAllNoop)
	return nil
}

// bufferedCount is the buffered writes not yet taken.
func (v ws) bufferedCount() (int64, error) {
	if !v.has(wBuffered) {
		return 0, nil
	}
	n, err := v.field(wfBuffered).Length()
	return n/3 - int64(v.num(wfBufferedIndex)), err
}

// entries is the buffered writes from triple i on as node's {chunk, encoding, callback} objects.
func (v ws) entries(from int64, withCallback bool) (js.Value, error) {
	r := v.m.r
	out, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	if !v.has(wBuffered) {
		return out, nil
	}
	buf := v.field(wfBuffered)
	n, err := buf.Length()
	if err != nil {
		return js.Value{}, err
	}
	for i := from * 3; i+2 < n; i += 3 {
		if at0(buf, int(i)).IsNull() {
			if err := out.Push(v.m.u.null()); err != nil {
				return js.Value{}, err
			}
			continue
		}
		keys := [3]js.PropKey{v.m.u.k.chunk, v.m.u.k.encoding, v.m.u.k.callback}
		vals := [3]js.Value{at0(buf, int(i)), at0(buf, int(i)+1)}
		props := 2
		if withCallback {
			vals[2], props = at0(buf, int(i)+2), 3
		}
		o, err := r.NewObjectWith(js.Value{}, keys[:props], vals[:props])
		if err != nil {
			return js.Value{}, err
		}
		if err := out.Push(o); err != nil {
			return js.Value{}, err
		}
	}
	return out, nil
}

// initState is new WritableState(options, stream, isDuplex) on the object st.
func (m *writableMod) initState(st, options, stream, isDuplex js.Value) error {
	if err := st.SetInternalFieldCount(wfCount); err != nil {
		return err
	}
	v := newWS(m, st)
	bits := int64(wSync | kConstructed | kEmitClose | kAutoDestroy)
	opts := options.ToBoolean()
	if opts {
		if om, err := options.Get("objectMode"); err != nil {
			return err
		} else if om.ToBoolean() {
			bits |= kObjectMode
		}
		if isDuplex.ToBoolean() {
			if om, err := options.Get("writableObjectMode"); err != nil {
				return err
			} else if om.ToBoolean() {
				bits |= kObjectMode
			}
		}
	}
	v.setBits(bits)
	hwm := m.hwm.defaultFor(false)
	if opts {
		var err error
		if hwm, err = m.hwm.compute(func() (bool, error) { return bits&kObjectMode != 0, nil }, options, m.u.name("writableHighWaterMark"), isDuplex.ToBoolean()); err != nil {
			return err
		}
	}
	v.setNum(wfHWM, hwm)
	decode := true
	if opts {
		for _, o := range []struct {
			name string
			bit  int64
		}{{"decodeStrings", wDecodeStrings}, {"emitClose", kEmitClose}, {"autoDestroy", kAutoDestroy}} {
			x, err := options.Get(o.name)
			if err != nil {
				return err
			}
			if x.IsBool() && !x.ToBoolean() {
				if o.bit == wDecodeStrings {
					decode = false
				} else {
					v.off(o.bit)
				}
			}
		}
	}
	if decode {
		v.on(wDecodeStrings)
	}
	var enc js.Value
	if opts {
		var err error
		if enc, err = options.Get("defaultEncoding"); err != nil {
			return err
		}
	}
	if enc.IsNullish() || enc.IsString() && (enc.String() == "utf8" || enc.String() == "utf-8") {
		v.on(wDefaultUTF8Encoding)
	} else if ok, err := m.isEncoding(enc); err != nil {
		return err
	} else if ok {
		v.off(wDefaultUTF8Encoding)
		if err := v.setField(wfDefaultEncoding, enc); err != nil {
			return err
		}
	} else {
		e, err := m.r.New(m.errUnknownEncoding, enc)
		if err != nil {
			return err
		}
		return m.r.Throw(e)
	}
	for _, i := range []int{wfLength, wfCorked, wfWritelen, wfPendingcb} {
		v.setNum(i, 0)
	}
	onwrite, err := m.onwriteT.New(stream)
	if err != nil {
		return err
	}
	if err := v.setField(wfOnwrite, onwrite); err != nil {
		return err
	}
	return v.resetBuffer()
}

func (m *writableMod) isEncoding(enc js.Value) (bool, error) {
	ok, err := m.bufferIsEncoding.Call(m.buffer, enc)
	return ok.ToBoolean(), err
}

// stateAccessors defines WritableState.prototype's accessors and methods.
func (m *writableMod) stateAccessors(proto js.Value) error {
	r := m.r
	type acc struct {
		get func(v ws) (js.Value, error)
		set func(v ws, x js.Value) error
	}
	bit := func(b int64) acc {
		return acc{
			get: func(v ws) (js.Value, error) { return r.Bool(v.has(b)), nil },
			set: func(v ws, x js.Value) error {
				if x.ToBoolean() {
					v.on(b)
				} else {
					v.off(b)
				}
				return nil
			},
		}
	}
	val := func(i int) acc {
		return acc{
			get: func(v ws) (js.Value, error) { return v.field(i), nil },
			set: func(v ws, x js.Value) error { return v.setField(i, x) },
		}
	}
	accs := []struct {
		key any
		acc
	}{
		{"objectMode", bit(kObjectMode)}, {"finalCalled", bit(wFinalCalled)}, {"needDrain", bit(wNeedDrain)},
		{"ending", bit(wEnding)}, {"ended", bit(wEnded)}, {"finished", bit(wFinished)},
		{"destroyed", bit(kDestroyed)}, {"decodeStrings", bit(wDecodeStrings)}, {"writing", bit(wWriting)},
		{"sync", bit(wSync)}, {"bufferProcessing", bit(wBufferProcessing)}, {"constructed", bit(kConstructed)},
		{"prefinished", bit(wPrefinished)}, {"errorEmitted", bit(kErrorEmitted)}, {"emitClose", bit(kEmitClose)},
		{"autoDestroy", bit(kAutoDestroy)}, {"closed", bit(kClosed)}, {"closeEmitted", bit(kCloseEmitted)},
		{"allBuffers", bit(wAllBuffers)}, {"allNoop", bit(wAllNoop)},
		{"errored", acc{
			get: func(v ws) (js.Value, error) { return v.errored(), nil },
			set: func(v ws, x js.Value) error { return v.setErrored(x) },
		}},
		{"writable", acc{
			get: func(v ws) (js.Value, error) {
				if !v.has(wHasWritable) {
					return js.Value{}, nil
				}
				return r.Bool(v.has(wWritable)), nil
			},
			set: func(v ws, x js.Value) error {
				switch {
				case x.IsNullish():
					v.off(wHasWritable | wWritable)
				case x.ToBoolean():
					v.on(wHasWritable | wWritable)
				default:
					v.setBits(v.bits()&^wWritable | wHasWritable)
				}
				return nil
			},
		}},
		{"defaultEncoding", acc{
			get: func(v ws) (js.Value, error) { return v.defaultEncoding(), nil },
			set: func(v ws, x js.Value) error { return v.setDefaultEncoding(x) },
		}},
		{"writecb", acc{
			get: func(v ws) (js.Value, error) { return v.writecb(), nil },
			set: func(v ws, x js.Value) error { return v.setWritecb(x) },
		}},
		{"afterWriteTickInfo", acc{
			get: func(v ws) (js.Value, error) {
				if !v.has(wAfterWriteTickInfo) {
					return m.u.null(), nil
				}
				return m.tickInfo(v)
			},
			set: func(v ws, x js.Value) error {
				if !x.ToBoolean() {
					v.off(wAfterWriteTickInfo)
					return v.setField(wfTick, x)
				}
				var fields [4]js.Value
				for i, name := range []string{"cb", "count", "stream", "state"} {
					f, err := x.Get(name)
					if err != nil {
						return err
					}
					fields[i] = f
				}
				info, err := m.r.NewArray(fields[:]...)
				if err != nil {
					return err
				}
				v.on(wAfterWriteTickInfo)
				return v.setField(wfTick, info)
			},
		}},
		{"buffered", acc{
			get: func(v ws) (js.Value, error) { return v.entries(0, true) },
			set: func(v ws, x js.Value) error {
				if !x.ToBoolean() {
					v.off(wBuffered)
					return v.setField(wfBuffered, x)
				}
				flat, err := m.r.NewArray()
				if err != nil {
					return err
				}
				n, err := x.Length()
				if err != nil {
					return err
				}
				for i := int64(0); i < n; i++ {
					e := at0(x, int(i))
					for _, name := range []string{"chunk", "encoding", "callback"} {
						f, err := e.Get(name)
						if err != nil {
							return err
						}
						if err := flat.Push(f); err != nil {
							return err
						}
					}
				}
				v.on(wBuffered)
				return v.setField(wfBuffered, flat)
			},
		}},
		{"bufferedRequestCount", acc{get: func(v ws) (js.Value, error) {
			n, err := v.bufferedCount()
			return r.Number(float64(n)), err
		}}},
		{"highWaterMark", val(wfHWM)}, {"length", val(wfLength)}, {"corked", val(wfCorked)},
		{"onwrite", val(wfOnwrite)}, {"writelen", val(wfWritelen)}, {"bufferedIndex", val(wfBufferedIndex)},
		{"pendingcb", val(wfPendingcb)},
		{m.u.symbol("kState"), acc{
			get: func(v ws) (js.Value, error) { return r.Number(float64(v.bits())), nil },
			set: func(v ws, x js.Value) error {
				f, err := x.ToNumber()
				if err != nil {
					return err
				}
				v.setBits(int64(f))
				return nil
			},
		}},
	}
	getBuffer, err := goutil.LentFunction(r, "getBuffer", 0, func(c js.FunctionCall) (js.Value, error) {
		v := newWS(m, c.This)
		return v.entries(int64(v.num(wfBufferedIndex)), true)
	})
	if err != nil {
		return err
	}
	for _, a := range accs {
		a := a
		// node defines getBuffer between buffered and bufferedRequestCount.
		if a.key == "bufferedRequestCount" {
			if err := proto.Set("getBuffer", getBuffer); err != nil {
				return err
			}
		}
		get, err := r.NewLentMethod("get", 0, func(c js.FunctionCall) (js.Value, error) { return a.get(newWS(m, c.This)) })
		if err != nil {
			return err
		}
		var set js.Value
		if a.set != nil {
			if set, err = r.NewLentMethod("set", 1, func(c js.FunctionCall) (js.Value, error) {
				return js.Value{}, a.set(newWS(m, c.This), c.Argument(0))
			}); err != nil {
				return err
			}
		}
		if err := proto.DefineAccessorProperty(a.key, get, set, false, false); err != nil {
			return err
		}
	}
	onConstructed, err := goutil.LentFunction(r, "onConstructed", 1, func(c js.FunctionCall) (js.Value, error) {
		stream, v := c.Argument(0), newWS(m, c.This)
		return js.Value{}, m.r.InFrame(m.fr.onConstructedClear, c.This, func() error {
			if !v.has(wWriting) {
				if err := m.clearBuffer(stream, v); err != nil {
					return err
				}
			}
			if !v.has(wEnding) {
				return nil
			}
			m.r.MoveFrame(m.fr.onConstructedFinish)
			return m.finishMaybe(stream, v, false)
		})
	})
	if err != nil {
		return err
	}
	return proto.SetKey(m.u.symbol("kOnConstructed"), onConstructed)
}

// tickInfo is node's afterWriteTickInfo object, made from the pending tick's [cb, count, stream,
// state].
func (m *writableMod) tickInfo(v ws) (js.Value, error) {
	info := v.field(wfTick)
	o, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, p := range []struct {
		name string
		v    js.Value
	}{{"count", at0(info, 1)}, {"cb", at0(info, 0)}, {"stream", at0(info, 2)}, {"state", at0(info, 3)}} {
		if err := o.Set(p.name, p.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// inspectState is WritableState.prototype[inspect.custom], node's shape as readable's is.
func (m *writableMod) inspectState(c js.FunctionCall) (js.Value, error) {
	r, st := m.r, c.This
	if st.InternalFieldCount() != wfCount {
		return st, nil
	}
	v := newWS(m, st)
	view, err := r.NewObjectWithPrototype(m.stateProto)
	if err != nil {
		return js.Value{}, err
	}
	for _, f := range []struct {
		name string
		i    int
	}{
		{"highWaterMark", wfHWM}, {"length", wfLength}, {"corked", wfCorked}, {"onwrite", wfOnwrite},
		{"writelen", wfWritelen}, {"bufferedIndex", wfBufferedIndex}, {"pendingcb", wfPendingcb},
	} {
		if err := view.DefineDataProperty(f.name, v.field(f.i), true, true, true); err != nil {
			return js.Value{}, err
		}
	}
	keys, err := st.Keys()
	if err != nil {
		return js.Value{}, err
	}
	for _, k := range keys {
		x, err := st.Get(k)
		if err != nil {
			return js.Value{}, err
		}
		if err := view.DefineDataProperty(k, x, true, true, true); err != nil {
			return js.Value{}, err
		}
	}
	if err := view.DefineDataProperty(m.u.symbol("kState"), r.Number(float64(v.bits())), true, true, true); err != nil {
		return js.Value{}, err
	}
	buffered := m.u.null()
	if v.has(wBuffered) {
		if buffered, err = v.entries(0, true); err != nil {
			return js.Value{}, err
		}
	}
	syms := []struct {
		sym js.Value
		x   js.Value
		on  bool
	}{
		{m.valueSyms[0], v.field(wfDefaultEncoding), !v.field(wfDefaultEncoding).IsUndefined()},
		{m.valueSyms[1], buffered, true},
		{m.valueSyms[2], v.field(wfWritecb), v.has(wWriteCb) || v.field(wfWritecb).IsNull()},
		{m.valueSyms[3], v.field(wfErrored), !v.field(wfErrored).IsUndefined()},
		{m.valueSyms[4], v.field(wfOnFinished), !v.field(wfOnFinished).IsUndefined()},
	}
	if !v.field(wfTick).IsUndefined() {
		info := m.u.null()
		if v.field(wfTick).IsObject() {
			if info, err = m.tickInfo(v); err != nil {
				return js.Value{}, err
			}
		}
		syms = append(syms, struct {
			sym js.Value
			x   js.Value
			on  bool
		}{m.valueSyms[5], info, true})
	}
	for _, s := range syms {
		if s.on {
			if err := view.DefineDataProperty(s.sym, s.x, true, true, true); err != nil {
				return js.Value{}, err
			}
		}
	}
	return view, nil
}

func (m *writableMod) inspectSetup(prim js.Value) error {
	r := m.r
	for i, name := range []string{"kDefaultEncodingValue", "kBufferedValue", "kWriteCbValue", "kErroredValue", "kOnFinishedValue", "kAfterWriteTickInfoValue"} {
		sym, err := r.NewSymbol(name)
		if err != nil {
			return err
		}
		m.valueSyms[i] = sym.Keep()
	}
	symFor, err := prim.Get("SymbolFor")
	if err != nil {
		return err
	}
	custom, err := symFor.Call(js.Value{}, m.u.name("nodejs.util.inspect.custom"))
	if err != nil {
		return err
	}
	fn, err := r.NewLentMethod("[nodejs.util.inspect.custom]", 2, m.inspectState)
	if err != nil {
		return err
	}
	return m.stateProto.DefineDataProperty(custom, fn, true, false, true)
}

// writableBits is the bits of a WritableState made here; ok false for another object.
func writableBits(st js.Value) (int64, bool) {
	f := st.Fields()
	if f.Len() != wfCount {
		return 0, false
	}
	n, _ := f.Number(wfBits)
	return int64(n), true
}

// writableGet is st[name] for a WritableState made here, read from its fields.
func (u *utils) writableGet(f js.Fields, b int64, name string) (js.Value, bool) {
	bit := func(m int64) (js.Value, bool) { return u.r.Bool(b&m != 0), true }
	field := func(i int) (js.Value, bool) { return f.Get(i), true }
	switch name {
	case "objectMode":
		return bit(kObjectMode)
	case "ended":
		return bit(wEnded)
	case "ending":
		return bit(wEnding)
	case "finished":
		return bit(wFinished)
	case "needDrain":
		return bit(wNeedDrain)
	case "constructed":
		return bit(kConstructed)
	case "errorEmitted":
		return bit(kErrorEmitted)
	case "emitClose":
		return bit(kEmitClose)
	case "autoDestroy":
		return bit(kAutoDestroy)
	case "destroyed":
		return bit(kDestroyed)
	case "closed":
		return bit(kClosed)
	case "closeEmitted":
		return bit(kCloseEmitted)
	case "errored":
		if b&kErrored == 0 {
			return u.null(), true
		}
		return field(wfErrored)
	case "writable":
		if b&wHasWritable == 0 {
			return js.Value{}, true
		}
		return bit(wWritable)
	case "length":
		return field(wfLength)
	case "pendingcb":
		return field(wfPendingcb)
	case "highWaterMark":
		return field(wfHWM)
	}
	return js.Value{}, false
}
