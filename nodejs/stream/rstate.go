package stream

import (
	"github.com/samyfodil/warp/js"
)

// ReadableState bits beyond the shared ones (readable.js), in its bits field.
const (
	rEnded = 1 << (9 + iota)
	rEndEmitted
	rReading
	rSync
	rNeedReadable
	rEmittedReadable
	rReadableListening
	rResumeScheduled
	rMultiAwaitDrain
	rReadingMore
	rDataEmitted
	rDefaultUTF8Encoding
	rDecoder
	rEncoding
	rHasFlowing
	rFlowing
	rHasPaused
	rPaused
	rDataListening
)

// A ReadableState keeps what readable.js keeps in properties in internal fields (docs/78), which
// Go reads by index; ReadableState.prototype's accessors show them to JS under node's names.
const (
	rfBits = iota
	rfHWM
	rfLength
	rfBufferIndex
	rfBuffer
	rfPipes
	rfAwaitDrain
	rfErrored
	rfDecoder
	rfEncoding
	rfDefaultEncoding
	rfCount
)

// rs is a ReadableState's fields, found once (f) for the operation that holds it.
type rs struct {
	m *readableMod
	s js.Value
	f js.Fields
}

func newRS(m *readableMod, s js.Value) rs { return rs{m, s, s.Fields()} }

func (v rs) bits() int64 {
	f, _ := v.f.Number(rfBits)
	return int64(f)
}

func (v rs) setBits(b int64)    { v.f.SetNumber(rfBits, float64(b)) }
func (v rs) has(b int64) bool   { return v.bits()&b != 0 }
func (v rs) on(b int64)         { v.setBits(v.bits() | b) }
func (v rs) off(b int64)        { v.setBits(v.bits() &^ b) }
func (v rs) mask(b int64) int64 { return v.bits() & b }

func (v rs) num(i int) float64 {
	f, _ := v.f.Number(i)
	return f
}

func (v rs) setNum(i int, f float64) { v.f.SetNumber(i, f) }

func (v rs) length() float64 { return v.num(rfLength) }
func (v rs) hwm() float64    { return v.num(rfHWM) }

func (v rs) field(i int) js.Value { return v.f.Get(i) }

func (v rs) setField(i int, x js.Value) error { return v.f.Set(i, x) }

// held is the value of a field whose presence a bit records (errored, decoder, encoding): null
// when the bit is clear.
func (v rs) held(bit int64, i int) js.Value {
	if v.has(bit) {
		return v.field(i)
	}
	return v.m.u.null()
}

func (v rs) setHeld(bit int64, i int, x js.Value) error {
	if !x.ToBoolean() {
		v.off(bit)
		return nil
	}
	if err := v.setField(i, x); err != nil {
		return err
	}
	v.on(bit)
	return nil
}

func (v rs) flowing() js.Value {
	if !v.has(rHasFlowing) {
		return v.m.u.null()
	}
	return v.m.r.Bool(v.has(rFlowing))
}

func (v rs) setFlowing(x js.Value) {
	switch {
	case x.IsNullish():
		v.off(rHasFlowing | rFlowing)
	case x.ToBoolean():
		v.on(rHasFlowing | rFlowing)
	default:
		v.setBits(v.bits()&^rFlowing | rHasFlowing)
	}
}

func (v rs) defaultEncoding() js.Value {
	if v.has(rDefaultUTF8Encoding) {
		return v.m.u.k.utf8.Value()
	}
	return v.field(rfDefaultEncoding)
}

func (v rs) setDefaultEncoding(x js.Value) error {
	if x.IsString() {
		if s := x.String(); s == "utf8" || s == "utf-8" {
			v.on(rDefaultUTF8Encoding)
			return nil
		}
	}
	v.off(rDefaultUTF8Encoding)
	return v.setField(rfDefaultEncoding, x)
}

// initState is new ReadableState(options, stream, isDuplex) on the object st.
func (m *readableMod) initState(st, options, isDuplex js.Value) error {
	if err := st.SetInternalFieldCount(rfCount); err != nil {
		return err
	}
	v := newRS(m, st)
	bits := int64(kEmitClose | kAutoDestroy | kConstructed | rSync)
	opts := options.ToBoolean()
	if opts {
		if om, err := options.Get("objectMode"); err != nil {
			return err
		} else if om.ToBoolean() {
			bits |= kObjectMode
		}
		if isDuplex.ToBoolean() {
			if om, err := options.Get("readableObjectMode"); err != nil {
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
		if hwm, err = m.hwm.compute(func() (bool, error) { return bits&kObjectMode != 0, nil }, options, m.u.name("readableHighWaterMark"), isDuplex.ToBoolean()); err != nil {
			return err
		}
	}
	v.setNum(rfHWM, hwm)
	buffer, err := m.r.NewArray()
	if err != nil {
		return err
	}
	pipes, err := m.r.NewArray()
	if err != nil {
		return err
	}
	if err := v.setField(rfBuffer, buffer); err != nil {
		return err
	}
	if err := v.setField(rfPipes, pipes); err != nil {
		return err
	}
	v.setNum(rfBufferIndex, 0)
	v.setNum(rfLength, 0)
	if err := v.setField(rfAwaitDrain, m.u.null()); err != nil {
		return err
	}
	if opts {
		for _, o := range []struct {
			name string
			bit  int64
		}{{"emitClose", kEmitClose}, {"autoDestroy", kAutoDestroy}} {
			x, err := options.Get(o.name)
			if err != nil {
				return err
			}
			if x.IsBool() && !x.ToBoolean() {
				v.off(o.bit)
			}
		}
	}
	var enc js.Value
	if opts {
		if enc, err = options.Get("defaultEncoding"); err != nil {
			return err
		}
	}
	if enc.IsNullish() || enc.IsString() && (enc.String() == "utf8" || enc.String() == "utf-8") {
		v.on(rDefaultUTF8Encoding)
	} else if ok, err := m.isEncoding(enc); err != nil {
		return err
	} else if ok {
		if err := v.setDefaultEncoding(enc); err != nil {
			return err
		}
	} else {
		e, err := m.r.New(m.errUnknownEncoding, enc)
		if err != nil {
			return err
		}
		return m.r.Throw(e)
	}
	if opts {
		encoding, err := options.Get("encoding")
		if err != nil {
			return err
		}
		if encoding.ToBoolean() {
			decoder, err := m.r.New(m.stringDecoder, encoding)
			if err != nil {
				return err
			}
			if err := v.setHeld(rDecoder, rfDecoder, decoder); err != nil {
				return err
			}
			if err := v.setHeld(rEncoding, rfEncoding, encoding); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *readableMod) isEncoding(enc js.Value) (bool, error) {
	ok, err := m.bufferIsEncoding.Call(m.buffer, enc)
	return ok.ToBoolean(), err
}

// stateAccessors defines ReadableState.prototype's accessors over the fields.
func (m *readableMod) stateAccessors(proto js.Value) error {
	r := m.r
	type acc struct {
		get func(v rs) (js.Value, error)
		set func(v rs, x js.Value) error
	}
	bit := func(b int64) acc {
		return acc{
			get: func(v rs) (js.Value, error) { return r.Bool(v.has(b)), nil },
			set: func(v rs, x js.Value) error {
				if x.ToBoolean() {
					v.on(b)
				} else {
					v.off(b)
				}
				return nil
			},
		}
	}
	num := func(i int) acc {
		return acc{
			get: func(v rs) (js.Value, error) { return v.field(i), nil },
			set: func(v rs, x js.Value) error {
				if x.IsNumber() {
					f, _ := x.ToNumber()
					v.setNum(i, f)
					return nil
				}
				return v.setField(i, x)
			},
		}
	}
	val := func(i int) acc {
		return acc{
			get: func(v rs) (js.Value, error) { return v.field(i), nil },
			set: func(v rs, x js.Value) error { return v.setField(i, x) },
		}
	}
	held := func(b int64, i int) acc {
		return acc{
			get: func(v rs) (js.Value, error) { return v.held(b, i), nil },
			set: func(v rs, x js.Value) error { return v.setHeld(b, i, x) },
		}
	}
	accs := []struct {
		key any
		acc
	}{
		{"objectMode", bit(kObjectMode)}, {"ended", bit(rEnded)}, {"endEmitted", bit(rEndEmitted)},
		{"reading", bit(rReading)}, {"constructed", bit(kConstructed)}, {"sync", bit(rSync)},
		{"needReadable", bit(rNeedReadable)}, {"emittedReadable", bit(rEmittedReadable)},
		{"readableListening", bit(rReadableListening)}, {"resumeScheduled", bit(rResumeScheduled)},
		{"errorEmitted", bit(kErrorEmitted)}, {"emitClose", bit(kEmitClose)}, {"autoDestroy", bit(kAutoDestroy)},
		{"destroyed", bit(kDestroyed)}, {"closed", bit(kClosed)}, {"closeEmitted", bit(kCloseEmitted)},
		{"multiAwaitDrain", bit(rMultiAwaitDrain)}, {"readingMore", bit(rReadingMore)},
		{"dataEmitted", bit(rDataEmitted)},
		{"errored", held(kErrored, rfErrored)},
		{"decoder", held(rDecoder, rfDecoder)},
		{"encoding", held(rEncoding, rfEncoding)},
		{"defaultEncoding", acc{
			get: func(v rs) (js.Value, error) { return v.defaultEncoding(), nil },
			set: func(v rs, x js.Value) error { return v.setDefaultEncoding(x) },
		}},
		{"flowing", acc{
			get: func(v rs) (js.Value, error) { return v.flowing(), nil },
			set: func(v rs, x js.Value) error { v.setFlowing(x); return nil },
		}},
		{"paused", acc{
			get: func(v rs) (js.Value, error) { return r.Bool(v.has(rPaused)), nil },
			set: func(v rs, x js.Value) error {
				b := v.bits() | rHasPaused
				if x.ToBoolean() {
					b |= rPaused
				} else {
					b &^= rPaused
				}
				v.setBits(b)
				return nil
			},
		}},
		{"pipesCount", acc{get: func(v rs) (js.Value, error) { return v.field(rfPipes).Get("length") }}},
		{"highWaterMark", num(rfHWM)}, {"length", num(rfLength)}, {"bufferIndex", num(rfBufferIndex)},
		{"buffer", val(rfBuffer)}, {"pipes", val(rfPipes)}, {"awaitDrainWriters", val(rfAwaitDrain)},
		{m.u.symbol("kState"), acc{
			get: func(v rs) (js.Value, error) { return r.Number(float64(v.bits())), nil },
			set: func(v rs, x js.Value) error {
				f, err := x.ToNumber()
				if err != nil {
					return err
				}
				v.setBits(int64(f))
				return nil
			},
		}},
	}
	for _, a := range accs {
		a := a
		name := ""
		if s, ok := a.key.(string); ok {
			name = s
		}
		get, err := r.NewLentMethod("get "+name, 0, func(c js.FunctionCall) (js.Value, error) { return a.get(newRS(m, c.This)) })
		if err != nil {
			return err
		}
		var set js.Value
		if a.set != nil {
			if set, err = r.NewLentMethod("set "+name, 1, func(c js.FunctionCall) (js.Value, error) {
				return js.Value{}, a.set(newRS(m, c.This), c.Argument(0))
			}); err != nil {
				return err
			}
		}
		if err := proto.DefineAccessorProperty(a.key, get, set, false, false); err != nil {
			return err
		}
	}
	onConstructed, err := r.NewLentMethod("onConstructed", 1, func(c js.FunctionCall) (js.Value, error) {
		v := newRS(m, c.This)
		if v.has(rNeedReadable) {
			return js.Value{}, m.maybeReadMore(c.Argument(0), v)
		}
		return js.Value{}, nil
	})
	if err != nil {
		return err
	}
	return proto.SetKey(m.u.symbol("kOnConstructed"), onConstructed)
}

// inspectState is ReadableState.prototype[inspect.custom]: what node's inspect shows of its
// ReadableState, whose fields are own properties there: an unbranded ReadableState of that shape.
func (m *readableMod) inspectState(c js.FunctionCall) (js.Value, error) {
	r, st := m.r, c.This
	if !m.own(st) {
		return st, nil
	}
	v := newRS(m, st)
	view, err := r.NewObjectWithPrototype(m.stateProto)
	if err != nil {
		return js.Value{}, err
	}
	for _, f := range []struct {
		name string
		i    int
	}{
		{"highWaterMark", rfHWM}, {"buffer", rfBuffer}, {"bufferIndex", rfBufferIndex},
		{"length", rfLength}, {"pipes", rfPipes}, {"awaitDrainWriters", rfAwaitDrain},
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
	for i, f := range []int{rfDefaultEncoding, rfDecoder, rfEncoding, rfErrored} {
		if x := v.field(f); !x.IsUndefined() {
			if err := view.DefineDataProperty(m.valueSyms[i], x, true, true, true); err != nil {
				return js.Value{}, err
			}
		}
	}
	return view, nil
}

// inspectSetup gives ReadableState.prototype its inspect.custom.
func (m *readableMod) inspectSetup(prim js.Value) error {
	r := m.r
	for i, name := range []string{"kDefaultEncodingValue", "kDecoderValue", "kEncodingValue", "kErroredValue"} {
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
	custom, err := symFor.Call(js.Value{}, m.str("nodejs.util.inspect.custom"))
	if err != nil {
		return err
	}
	fn, err := r.NewLentMethod("[nodejs.util.inspect.custom]", 2, m.inspectState)
	if err != nil {
		return err
	}
	return m.stateProto.DefineDataProperty(custom, fn, true, false, true)
}

// readableBits is the bits of a ReadableState made here; ok false for another object.
func readableBits(st js.Value) (int64, bool) {
	f := st.Fields()
	if f.Len() != rfCount {
		return 0, false
	}
	n, _ := f.Number(rfBits)
	return int64(n), true
}

// isState reports whether f are the fields of a ReadableState or WritableState made here; both keep
// their bits in field 0.
func isState(f js.Fields) bool { return f.Len() == rfCount || f.Len() == wfCount }

// stateBits is the bits of a ReadableState or WritableState made here.
func stateBits(st js.Value) (int64, bool) {
	f := st.Fields()
	if !isState(f) {
		return 0, false
	}
	n, _ := f.Number(rfBits)
	return int64(n), true
}

// setStateBits stores the bits of a state stateBits answered for.
func setStateBits(st js.Value, b int64) { st.Fields().SetNumber(rfBits, float64(b)) }

// stateField is st[name] for a ReadableState or WritableState made here, read from its fields as
// its accessor reads them; ok false for another object or a name that is no field.
func (u *utils) stateField(st js.Value, name string) (js.Value, bool) {
	f := st.Fields()
	n, _ := f.Number(rfBits)
	switch f.Len() {
	case rfCount:
		return u.readableGet(f, int64(n), name)
	case wfCount:
		return u.writableGet(f, int64(n), name)
	}
	return js.Value{}, false
}

func (u *utils) readableGet(f js.Fields, b int64, name string) (js.Value, bool) {
	bit := func(m int64) (js.Value, bool) { return u.r.Bool(b&m != 0), true }
	held := func(m int64, i int) (js.Value, bool) {
		if b&m == 0 {
			return u.null(), true
		}
		return f.Get(i), true
	}
	switch name {
	case "objectMode":
		return bit(kObjectMode)
	case "ended":
		return bit(rEnded)
	case "endEmitted":
		return bit(rEndEmitted)
	case "reading":
		return bit(rReading)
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
	case "resumeScheduled":
		return bit(rResumeScheduled)
	case "errored":
		return held(kErrored, rfErrored)
	case "length":
		return f.Get(rfLength), true
	case "highWaterMark":
		return f.Get(rfHWM), true
	}
	return js.Value{}, false
}

func (u *utils) stateGet(st js.Value, name string) (js.Value, error) {
	if v, ok := u.stateField(st, name); ok {
		return v, nil
	}
	return st.Get(name)
}

// stateSet is st[name] = x on a stream state; a state made here takes errored into its fields.
func (u *utils) stateSet(st js.Value, name string, x js.Value) error {
	if f := st.Fields(); name == "errored" && isState(f) {
		i := rfErrored
		if f.Len() == wfCount {
			i = wfErrored
		}
		n, _ := f.Number(rfBits)
		if !x.ToBoolean() {
			f.SetNumber(rfBits, float64(int64(n)&^kErrored))
			return nil
		}
		if err := f.Set(i, x); err != nil {
			return err
		}
		f.SetNumber(rfBits, float64(int64(n)|kErrored))
	}
	return st.Set(name, x)
}
