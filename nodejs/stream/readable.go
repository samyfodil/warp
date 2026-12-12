package stream

import (
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// readableMod is node's lib/internal/streams/readable.js (docs/78): Readable and ReadableState,
// with the state in ReadableState's internal fields.
type readableMod struct {
	r   *js.Runtime
	u   *utils
	d   *destroyMod
	hwm *highWaterMarks
	dbg *builtin.Debug

	ctor, proto, stateCtor, stateProto                    js.Value
	streamCtor, prependListener                           js.Value
	eeOn, eeRemoveListener, eeRemoveAll                   js.Value
	buffer, bufferFrom, bufferAlloc, bufferProto          js.Value
	bufferAllocUnsafe, bufferIsEncoding                   js.Value
	stringDecoder, set                                    js.Value
	parseInt, addAbortSignal, eos                         js.Value
	errUnknownEncoding, errInvalidArgType                 js.Value
	errMethodNotImplemented, errOutOfRange                js.Value
	errPushAfterEOF, errUnshiftAfterEnd                   js.Value
	abortError, aggregate                                 js.Value
	emitReadableNT, maybeReadMoreNT, resumeNT, nReadingNT js.Value
	updateListeningNT, endReadableNT, endWritableNT       js.Value
	iterResumeFn, iterYieldOK, iterRejected               js.Value
	iterReturnOK, iterReturnRejected, iterProto           js.Value
	promise                                               js.Value
	valueSyms                                             [4]js.Value
	f                                                     *fromMod

	// readFn, pushFn, onFn: Readable.prototype.read, push and on; underRead: a _read with a Go body
	// (Transform's); eeOnFn..eeRemoveAllFn: EventEmitter.prototype's on, removeListener,
	// removeAllListeners.
	readFn, pushFn, onFn, underRead   hostFn
	eeOnFn, eeRemoveFn, eeRemoveAllFn hostFn

	constructDone, disposeDone, wrapDestroy *js.FunctionTemplate
	pipeT                                   [rpSlots]*js.FunctionTemplate
	pipeDrain                               *js.FunctionTemplate
	wrapT                                   []wrapListener
	iterListener, iterEOS                   *js.FunctionTemplate
	fr                                      readableFrames
}

func (m *readableMod) str(s string) js.Value { return m.u.name(s) }

// debug is readable.js's debug(msg, ...args), a line on NODE_DEBUG=stream; a section that is off
// costs a test. A call site whose arguments cost something tests m.dbg.On() first.
func (m *readableMod) debug(msg string, args ...js.Value) error {
	if !m.dbg.On() {
		return nil
	}
	return m.dbg.Log(append([]js.Value{m.str(msg)}, args...)...)
}

func (m *readableMod) invoke(o js.Value, method string, args ...js.Value) (js.Value, error) {
	f, err := o.Get(method)
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(o, args...)
}

func (m *readableMod) emit(stream js.Value, event string, args ...js.Value) error {
	var buf [3]js.Value
	_, err := m.u.ee.Emit(stream, append(append(buf[:0], m.str(event)), args...)...)
	return err
}

func (m *readableMod) nextTick(fn js.Value, args ...js.Value) error {
	return m.u.nextTick(fn, args...)
}

func (m *readableMod) state(stream js.Value) (rs, error) {
	s, err := stream.GetProp(m.u.k.readableState)
	return newRS(m, s), err
}

func (m *readableMod) num(f float64) js.Value { return m.r.Number(f) }

// chunkLen is chunk.length as node's lib reads it, so that a Buffer's own length or a getter runs. A
// length that is no Number goes through ToPrimitive with no hint, as node's += takes it, and then
// counts as its number, where node's += would join a string to the state's length.
func chunkLen(chunk js.Value) (float64, error) {
	n, err := chunk.Get("length")
	if err != nil {
		return 0, err
	}
	if n.IsObject() {
		if n, err = chunk.Runtime().ToPrimitive(n); err != nil {
			return 0, err
		}
	}
	return n.ToNumber()
}

func (m *readableMod) newErr(ctor js.Value, args ...js.Value) (js.Value, error) {
	return m.r.New(ctor, args...)
}

func (m *readableMod) errorOrDestroy(stream js.Value, ctor js.Value, args ...js.Value) error {
	e, err := m.newErr(ctor, args...)
	if err != nil {
		return err
	}
	return m.d.errorOrDestroy(stream, e, false)
}

// readable is new Readable(options) on this.
func (m *readableMod) construct(c js.FunctionCall) (js.Value, error) {
	r := m.r
	this, options := c.This, c.Argument(0)
	if ok, err := r.InstanceOf(this, m.ctor); err != nil {
		return js.Value{}, err
	} else if !ok {
		return r.New(m.ctor, options)
	}
	if err := m.u.presetEvents(this, m.u.k.readableEvents); err != nil {
		return js.Value{}, err
	}
	st, err := r.NewObjectWithPrototype(m.stateProto)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.initState(st, options, r.Bool(false)); err != nil {
		return js.Value{}, err
	}
	if err := this.SetProp(m.u.k.readableState, st); err != nil {
		return js.Value{}, err
	}
	if options.ToBoolean() {
		for _, o := range []struct{ opt, prop string }{{"read", "_read"}, {"destroy", "_destroy"}, {"construct", "_construct"}} {
			f, err := options.Get(o.opt)
			if err != nil {
				return js.Value{}, err
			}
			if f.IsFunction() {
				if err := this.Set(o.prop, f); err != nil {
					return js.Value{}, err
				}
			}
		}
		signal, err := options.Get("signal")
		if err != nil {
			return js.Value{}, err
		}
		if signal.ToBoolean() {
			if _, err := m.addAbortSignal.Call(js.Value{}, signal, this); err != nil {
				return js.Value{}, err
			}
		}
	}
	if _, err := m.u.stream.call(m.streamCtor, this, options); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.constructIfAny(this)
}

// constructIfAny runs this._construct when there is one, then the state's kOnConstructed.
func (m *readableMod) constructIfAny(this js.Value) error {
	ctor, err := this.Get("_construct")
	if err != nil || ctor.IsNullish() {
		return err
	}
	done, err := m.constructDone.New(this)
	if err != nil {
		return err
	}
	return m.d.construct(this, done)
}

func (m *readableMod) onConstructed(c js.FunctionCall) (js.Value, error) {
	stream := c.Data
	st, err := stream.GetProp(m.u.k.readableState)
	if err != nil {
		return js.Value{}, err
	}
	f, err := st.GetKey(m.u.symbol("kOnConstructed"))
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(st, stream)
}

func (m *readableMod) push(c js.FunctionCall) (js.Value, error) {
	if m.dbg.On() {
		if err := m.debug("push", c.Argument(0)); err != nil {
			return js.Value{}, err
		}
	}
	v, err := m.state(c.This)
	if err != nil {
		return js.Value{}, err
	}
	var ok bool
	if v.has(kObjectMode) {
		err = m.r.InFrame(m.fr.pushObject, c.This, func() (err error) {
			ok, err = m.pushObject(c.This, v, c.Argument(0), c.Argument(1))
			return err
		})
	} else {
		err = m.r.InFrame(m.fr.push, c.This, func() (err error) {
			ok, err = m.pushBytes(c.This, v, c.Argument(0), c.Argument(1))
			return err
		})
	}
	return m.r.Bool(ok), err
}

func (m *readableMod) unshift(c js.FunctionCall) (js.Value, error) {
	stream, chunk, encoding := c.This, c.Argument(0), c.Argument(1)
	if m.dbg.On() {
		if err := m.debug("unshift", chunk); err != nil {
			return js.Value{}, err
		}
	}
	v, err := m.state(stream)
	if err != nil {
		return js.Value{}, err
	}
	var ok bool
	if v.has(kObjectMode) {
		err = m.r.InFrame(m.fr.unshiftObject, stream, func() (err error) {
			ok, err = m.unshiftObject(stream, v, chunk)
			return err
		})
	} else {
		err = m.r.InFrame(m.fr.unshift, stream, func() (err error) {
			ok, err = m.unshiftBytes(stream, v, chunk, encoding)
			return err
		})
	}
	return m.r.Bool(ok), err
}

// unshiftBytes is readableAddChunkUnshiftByteMode.
func (m *readableMod) unshiftBytes(stream js.Value, v rs, chunk, encoding js.Value) (ok bool, err error) {
	err = m.r.InFrame(m.fr.unshiftBytesValue, js.Value{}, func() (err error) {
		ok, err = m.unshiftBytesIn(stream, v, chunk, encoding)
		return err
	})
	return ok, err
}

func (m *readableMod) unshiftBytesIn(stream js.Value, v rs, chunk, encoding js.Value) (bool, error) {
	if chunk.IsNull() {
		v.off(rReading)
		m.r.MoveFrame(m.fr.unshiftBytesEOF)
		return false, m.onEofChunk(stream, v)
	}
	var err error
	switch {
	case chunk.IsString():
		if !encoding.ToBoolean() {
			encoding = v.defaultEncoding()
		}
		if cur := v.held(rEncoding, rfEncoding); !cur.StrictEquals(encoding) {
			b, err := m.bufferFrom.Call(m.buffer, chunk, encoding)
			if err != nil {
				return false, err
			}
			chunk = b
			if cur.ToBoolean() {
				if chunk, err = m.invoke(b, "toString", cur); err != nil {
					return false, err
				}
			}
		}
	case chunk.IsArrayBufferView():
		if chunk, err = m.toBuffer(chunk); err != nil {
			return false, err
		}
	case !chunk.IsUndefined():
		ok, err := m.r.InstanceOf(chunk, m.buffer)
		if err != nil {
			return false, err
		}
		if !ok {
			m.r.MoveFrame(m.fr.unshiftBytesInvalid)
			return false, m.invalidChunk(stream, chunk)
		}
	}
	if !chunk.ToBoolean() {
		return m.canPushMore(v), nil
	}
	if n, err := chunkLen(chunk); err != nil {
		return false, err
	} else if !(n > 0) {
		return m.canPushMore(v), nil
	}
	return m.unshiftValue(stream, v, chunk)
}

// unshiftObject is readableAddChunkUnshiftObjectMode.
func (m *readableMod) unshiftObject(stream js.Value, v rs, chunk js.Value) (ok bool, err error) {
	err = m.r.InFrame(m.fr.unshiftObjectValue, js.Value{}, func() (err error) {
		if chunk.IsNull() {
			v.off(rReading)
			m.r.MoveFrame(m.fr.unshiftObjectEOF)
			return m.onEofChunk(stream, v)
		}
		ok, err = m.unshiftValue(stream, v, chunk)
		return err
	})
	return ok, err
}

// unshiftValue is readableAddChunkUnshiftValue.
func (m *readableMod) unshiftValue(stream js.Value, v rs, chunk js.Value) (bool, error) {
	switch {
	case v.has(rEndEmitted):
		if err := m.r.InFrame(m.fr.unshiftValueAfterEnd, js.Value{}, func() error {
			return m.errorOrDestroy(stream, m.errUnshiftAfterEnd)
		}); err != nil {
			return false, err
		}
	case v.has(kDestroyed | kErrored):
		return false, nil
	default:
		if err := m.r.InFrame(m.fr.unshiftValue, js.Value{}, func() error {
			return m.addChunk(stream, v, chunk, true)
		}); err != nil {
			return false, err
		}
	}
	return m.canPushMore(v), nil
}

func (m *readableMod) invalidChunk(stream, chunk js.Value) error {
	types, err := m.r.NewArray(m.str("string"), m.str("Buffer"), m.str("TypedArray"), m.str("DataView"))
	if err != nil {
		return err
	}
	return m.errorOrDestroy(stream, m.errInvalidArgType, m.str("chunk"), types, chunk)
}

// toBuffer is Stream._uint8ArrayToBuffer for an ArrayBufferView that is no Buffer, the chunk
// itself for a Buffer.
func (m *readableMod) toBuffer(chunk js.Value) (js.Value, error) {
	ok, err := m.isBuffer(chunk)
	if err != nil || ok {
		return chunk, err
	}
	return m.invoke(m.streamCtor, "_uint8ArrayToBuffer", chunk)
}

// isBuffer is chunk instanceof Buffer, answered from the prototype for a plain Buffer.
func (m *readableMod) isBuffer(chunk js.Value) (bool, error) {
	if p, err := chunk.Prototype(); err == nil && p.StrictEquals(m.bufferProto) {
		return true, nil
	}
	return m.r.InstanceOf(chunk, m.buffer)
}

// pushBytes is readableAddChunkPushByteMode.
func (m *readableMod) pushBytes(stream js.Value, v rs, chunk, encoding js.Value) (ok bool, err error) {
	err = m.r.InFrame(m.fr.pushBytesAdd, js.Value{}, func() (err error) {
		ok, err = m.pushBytesIn(stream, v, chunk, encoding)
		return err
	})
	return ok, err
}

func (m *readableMod) pushBytesIn(stream js.Value, v rs, chunk, encoding js.Value) (bool, error) {
	r := m.r
	if chunk.IsNull() {
		v.off(rReading)
		r.MoveFrame(m.fr.pushBytesEOF)
		return false, m.onEofChunk(stream, v)
	}
	var err error
	switch {
	case chunk.IsString():
		if !encoding.ToBoolean() {
			encoding = v.defaultEncoding()
		}
		if !v.held(rEncoding, rfEncoding).StrictEquals(encoding) {
			if chunk, err = m.bufferFrom.Call(m.buffer, chunk, encoding); err != nil {
				return false, err
			}
			encoding = m.str("")
		}
	case chunk.IsArrayBufferView():
		if chunk, err = m.toBuffer(chunk); err != nil {
			return false, err
		}
		encoding = m.str("")
	case !chunk.IsUndefined():
		ok, err := r.InstanceOf(chunk, m.buffer)
		if err != nil {
			return false, err
		}
		if !ok {
			r.MoveFrame(m.fr.pushBytesInvalid)
			return false, m.invalidChunk(stream, chunk)
		}
		encoding = m.str("")
	}
	empty := !chunk.ToBoolean()
	if !empty {
		n, err := chunkLen(chunk)
		if err != nil {
			return false, err
		}
		empty = n <= 0
	}
	if empty {
		v.off(rReading)
		if err := m.maybeReadMore(stream, v); err != nil {
			return false, err
		}
		return m.canPushMore(v), nil
	}
	if v.has(rEnded) {
		r.MoveFrame(m.fr.pushBytesAfterEOF)
		return false, m.errorOrDestroy(stream, m.errPushAfterEOF)
	}
	if v.has(kDestroyed | kErrored) {
		return false, nil
	}
	v.off(rReading)
	if v.has(rDecoder) && !encoding.ToBoolean() {
		r.MoveFrame(m.fr.pushBytesDecode)
		if chunk, err = m.invoke(v.field(rfDecoder), "write", chunk); err != nil {
			return false, err
		}
		if n, err := chunkLen(chunk); err != nil {
			return false, err
		} else if n == 0 {
			if err := m.maybeReadMore(stream, v); err != nil {
				return false, err
			}
			return m.canPushMore(v), nil
		}
		r.MoveFrame(m.fr.pushBytesAdd)
	}
	if err := m.addChunk(stream, v, chunk, false); err != nil {
		return false, err
	}
	return m.canPushMore(v), nil
}

// pushObject is readableAddChunkPushObjectMode.
func (m *readableMod) pushObject(stream js.Value, v rs, chunk, encoding js.Value) (ok bool, err error) {
	err = m.r.InFrame(m.fr.pushObjectAdd, js.Value{}, func() (err error) {
		ok, err = m.pushObjectIn(stream, v, chunk, encoding)
		return err
	})
	return ok, err
}

func (m *readableMod) pushObjectIn(stream js.Value, v rs, chunk, encoding js.Value) (bool, error) {
	r := m.r
	if chunk.IsNull() {
		v.off(rReading)
		r.MoveFrame(m.fr.pushObjectEOF)
		return false, m.onEofChunk(stream, v)
	}
	if v.has(rEnded) {
		r.MoveFrame(m.fr.pushObjectAfterEOF)
		return false, m.errorOrDestroy(stream, m.errPushAfterEOF)
	}
	if v.has(kDestroyed | kErrored) {
		return false, nil
	}
	v.off(rReading)
	if v.has(rDecoder) && !encoding.ToBoolean() {
		r.MoveFrame(m.fr.pushObjectDecode)
		var err error
		if chunk, err = m.invoke(v.field(rfDecoder), "write", chunk); err != nil {
			return false, err
		}
		r.MoveFrame(m.fr.pushObjectAdd)
	}
	if err := m.addChunk(stream, v, chunk, false); err != nil {
		return false, err
	}
	return m.canPushMore(v), nil
}

func (m *readableMod) canPushMore(v rs) bool {
	l := v.length()
	return !v.has(rEnded) && (l < v.hwm() || l == 0)
}

func (m *readableMod) clearAwaitDrain(v rs) error {
	if v.has(rMultiAwaitDrain) {
		_, err := m.invoke(v.field(rfAwaitDrain), "clear")
		return err
	}
	return v.setField(rfAwaitDrain, m.u.null())
}

func (m *readableMod) addChunk(stream js.Value, v rs, chunk js.Value, front bool) error {
	if v.mask(rFlowing|rSync|rDataListening) == rFlowing|rDataListening && v.length() == 0 {
		if err := m.clearAwaitDrain(v); err != nil {
			return err
		}
		v.on(rDataEmitted)
		if err := m.r.InFrame(m.fr.addChunk, js.Value{}, func() error { return m.emit(stream, "data", chunk) }); err != nil {
			return err
		}
	} else {
		n := 1.0
		if !v.has(kObjectMode) {
			var err error
			if n, err = chunkLen(chunk); err != nil {
				return err
			}
		}
		v.setNum(rfLength, v.length()+n)
		buf := v.field(rfBuffer)
		switch idx := v.num(rfBufferIndex); {
		case front && idx > 0:
			v.setNum(rfBufferIndex, idx-1)
			if err := buf.SetIndex(int64(idx-1), chunk); err != nil {
				return err
			}
		case front:
			if _, err := m.invoke(buf, "unshift", chunk); err != nil {
				return err
			}
		default:
			if err := buf.Push(chunk); err != nil {
				return err
			}
		}
		if v.has(rNeedReadable) {
			if err := m.emitReadable(stream); err != nil {
				return err
			}
		}
	}
	return m.maybeReadMore(stream, v)
}

func (m *readableMod) onEofChunk(stream js.Value, v rs) error {
	if m.dbg.On() {
		if err := m.debug("onEofChunk"); err != nil {
			return err
		}
	}
	if v.has(rEnded) {
		return nil
	}
	if v.has(rDecoder) {
		var chunk js.Value
		err := m.r.InFrame(m.fr.eofDecode, js.Value{}, func() (err error) {
			chunk, err = m.invoke(v.field(rfDecoder), "end")
			return err
		})
		if err != nil {
			return err
		}
		if !chunk.IsNullish() {
			n, err := chunkLen(chunk)
			if err != nil {
				return err
			}
			if n != 0 && !math.IsNaN(n) {
				if err := v.field(rfBuffer).Push(chunk); err != nil {
					return err
				}
				if v.has(kObjectMode) {
					n = 1
				}
				v.setNum(rfLength, v.length()+n)
			}
		}
	}
	v.on(rEnded)
	if v.has(rSync) {
		return m.emitReadable(stream)
	}
	v.setBits(v.bits()&^rNeedReadable | rEmittedReadable)
	return m.r.InFrame(m.fr.eofReadable, js.Value{}, func() error { return m.emitReadableNow(stream) })
}

func (m *readableMod) emitReadable(stream js.Value) error {
	v, err := m.state(stream)
	if err != nil {
		return err
	}
	if m.dbg.On() {
		if err := m.debug("emitReadable"); err != nil {
			return err
		}
	}
	v.off(rNeedReadable)
	if !v.has(rEmittedReadable) {
		if m.dbg.On() {
			if err := m.debug("emitReadable", m.r.Bool(v.has(rFlowing))); err != nil {
				return err
			}
		}
		v.on(rEmittedReadable)
		return m.nextTick(m.emitReadableNT, stream)
	}
	return nil
}

// emitReadableNow is node's emitReadable_.
func (m *readableMod) emitReadableNow(stream js.Value) error {
	v, err := m.state(stream)
	if err != nil {
		return err
	}
	if m.dbg.On() {
		if err := m.debug("emitReadable_"); err != nil {
			return err
		}
	}
	return m.r.InFrame(m.fr.emitReadable, js.Value{}, func() error {
		if !v.has(kDestroyed|kErrored) && (v.length() != 0 || v.has(rEnded)) {
			if err := m.emit(stream, "readable"); err != nil {
				return err
			}
			v.off(rEmittedReadable)
		}
		if !v.has(rFlowing|rEnded) && v.length() <= v.hwm() {
			v.on(rNeedReadable)
		}
		m.r.MoveFrame(m.fr.emitReadableFlow)
		return m.flow(stream)
	})
}

func (m *readableMod) maybeReadMore(stream js.Value, v rs) error {
	if v.mask(rReadingMore|kConstructed) == kConstructed {
		v.on(rReadingMore)
		return m.nextTick(m.maybeReadMoreNT, stream, v.s)
	}
	return nil
}

// maybeReadMoreNow is node's maybeReadMore_.
func (m *readableMod) maybeReadMoreNow(stream js.Value, v rs) error {
	return m.r.InFrame(m.fr.maybeReadMore, js.Value{}, func() error { return m.maybeReadMoreIn(stream, v) })
}

func (m *readableMod) maybeReadMoreIn(stream js.Value, v rs) error {
	for !v.has(rReading|rEnded) && (v.length() < v.hwm() || v.has(rFlowing) && v.length() == 0) {
		l := v.length()
		if m.dbg.On() {
			if err := m.debug("maybeReadMore read 0"); err != nil {
				return err
			}
		}
		if _, err := m.readFn.invoke(stream, m.num(0)); err != nil {
			return err
		}
		if l == v.length() {
			break
		}
	}
	v.off(rReadingMore)
	return nil
}

const maxHWM = 0x40000000

func (m *readableMod) computeNewHighWaterMark(n float64) (float64, error) {
	if n > maxHWM {
		e, err := m.newErr(m.errOutOfRange, m.str("size"), m.str("<= 1GiB"), m.num(n))
		if err != nil {
			return 0, err
		}
		return 0, m.r.Throw(e)
	}
	x := uint32(int32(n)) - 1
	x |= x >> 1
	x |= x >> 2
	x |= x >> 4
	x |= x >> 8
	x |= x >> 16
	return float64(int32(x) + 1), nil
}

func (m *readableMod) howMuchToRead(n float64, v rs) float64 {
	l := v.length()
	if n <= 0 || l == 0 && v.has(rEnded) {
		return 0
	}
	if v.has(kObjectMode) {
		return 1
	}
	if math.IsNaN(n) {
		if v.has(rFlowing) && l != 0 {
			first, err := v.field(rfBuffer).GetKey(m.num(v.num(rfBufferIndex)))
			if err != nil {
				return l
			}
			f, err := chunkLen(first)
			if err != nil {
				return l
			}
			return f
		}
		return l
	}
	if n <= l {
		return n
	}
	if v.has(rEnded) {
		return l
	}
	return 0
}

// readN is read's n: NaN for undefined, NumberParseInt(n, 10) for what is no integer.
func (m *readableMod) readN(x js.Value) (float64, error) {
	if x.IsUndefined() {
		return math.NaN(), nil
	}
	if x.IsNumber() {
		f, _ := x.ToNumber()
		if f == math.Trunc(f) && !math.IsInf(f, 0) {
			return f, nil
		}
	}
	p, err := m.parseInt.Call(js.Value{}, x, m.num(10))
	if err != nil {
		return 0, err
	}
	return p.ToNumber()
}

func (m *readableMod) read(c js.FunctionCall) (js.Value, error) {
	this := c.This
	if m.dbg.On() {
		if err := m.debug("read", c.Argument(0)); err != nil {
			return js.Value{}, err
		}
	}
	n, err := m.readN(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	v, err := m.state(this)
	if err != nil {
		return js.Value{}, err
	}
	nOrig := n
	if n > v.hwm() {
		h, err := m.computeNewHighWaterMark(n)
		if err != nil {
			return js.Value{}, err
		}
		v.setNum(rfHWM, h)
	}
	if n != 0 {
		v.off(rEmittedReadable)
	}
	if n == 0 && v.has(rNeedReadable) {
		full := v.length() > 0
		if v.hwm() != 0 {
			full = v.length() >= v.hwm()
		}
		if full || v.has(rEnded) {
			if m.dbg.On() {
				if err := m.debug("read: emitReadable"); err != nil {
					return js.Value{}, err
				}
			}
			if v.length() == 0 && v.has(rEnded) {
				err = m.endReadable(this)
			} else {
				err = m.emitReadable(this)
			}
			return m.u.null(), err
		}
	}
	n = m.howMuchToRead(n, v)
	if n == 0 && v.has(rEnded) {
		if v.length() == 0 {
			if err := m.endReadable(this); err != nil {
				return js.Value{}, err
			}
		}
		return m.u.null(), nil
	}
	doRead := v.has(rNeedReadable)
	if m.dbg.On() {
		if err := m.debug("need readable", m.r.Bool(doRead)); err != nil {
			return js.Value{}, err
		}
	}
	if v.length() == 0 || v.length()-n < v.hwm() {
		doRead = true
		if m.dbg.On() {
			if err := m.debug("length less than watermark", m.r.Bool(doRead)); err != nil {
				return js.Value{}, err
			}
		}
	}
	if v.mask(rReading|rEnded|kDestroyed|kErrored|kConstructed) != kConstructed {
		doRead = false
		if m.dbg.On() {
			if err := m.debug("reading, ended or constructing", m.r.Bool(doRead)); err != nil {
				return js.Value{}, err
			}
		}
	} else if doRead {
		if m.dbg.On() {
			if err := m.debug("do read"); err != nil {
				return js.Value{}, err
			}
		}
		v.on(rReading | rSync)
		if v.length() == 0 {
			v.on(rNeedReadable)
		}
		if err := m.r.InFrame(m.fr.read, this, func() error {
			_, err := m.underRead.invoke(this, m.num(v.hwm()))
			ex, ok := err.(*js.Exception)
			if !ok {
				return err
			}
			m.r.MoveFrame(m.fr.readError)
			return m.d.errorOrDestroy(this, ex.Value(), false)
		}); err != nil {
			return js.Value{}, err
		}
		v.off(rSync)
		if !v.has(rReading) {
			n = m.howMuchToRead(nOrig, v)
		}
	}
	ret := m.u.null()
	if n > 0 {
		if ret, err = m.fromList(n, v); err != nil {
			return js.Value{}, err
		}
	}
	if ret.IsNull() {
		if v.length() <= v.hwm() {
			v.on(rNeedReadable)
		}
		n = 0
	} else {
		v.setNum(rfLength, v.length()-n)
		if err := m.clearAwaitDrain(v); err != nil {
			return js.Value{}, err
		}
	}
	if v.length() == 0 {
		if !v.has(rEnded) {
			v.on(rNeedReadable)
		}
		if nOrig != n && v.has(rEnded) {
			if err := m.endReadable(this); err != nil {
				return js.Value{}, err
			}
		}
	}
	if !ret.IsNull() && !v.has(kErrorEmitted|kCloseEmitted) {
		v.on(rDataEmitted)
		if err := m.r.InFrame(m.fr.readData, this, func() error { return m.emit(this, "data", ret) }); err != nil {
			return js.Value{}, err
		}
	}
	return ret, nil
}

// fromList takes n bytes (or one object, or everything for n 0) off the state's buffer.
func (m *readableMod) fromList(n float64, v rs) (js.Value, error) {
	if v.length() == 0 {
		return m.u.null(), nil
	}
	r := m.r
	buf := v.field(rfBuffer)
	l64, err := buf.Length()
	if err != nil {
		return js.Value{}, err
	}
	idx, l := int64(v.num(rfBufferIndex)), l64
	at := func(i int64) (js.Value, error) { return buf.GetKey(m.num(float64(i))) }
	take := func() (js.Value, error) {
		x, err := at(idx)
		if err != nil {
			return js.Value{}, err
		}
		err = buf.SetIndex(idx, m.u.null())
		idx++
		return x, err
	}
	var ret js.Value
	decoder := v.has(rDecoder)
	switch {
	case v.has(kObjectMode):
		if ret, err = take(); err != nil {
			return js.Value{}, err
		}
	case n == 0 || n >= v.length():
		switch {
		case decoder:
			ret = m.str("")
			for idx < l {
				x, err := take()
				if err != nil {
					return js.Value{}, err
				}
				if ret, err = goutil.Add(r, ret, x); err != nil {
					return js.Value{}, err
				}
			}
		case l-idx == 0:
			if ret, err = m.bufferAlloc.Call(m.buffer, m.num(0)); err != nil {
				return js.Value{}, err
			}
		case l-idx == 1:
			if ret, err = take(); err != nil {
				return js.Value{}, err
			}
		default:
			if ret, err = m.bufferAllocUnsafe.Call(m.buffer, m.num(v.length())); err != nil {
				return js.Value{}, err
			}
			dst := buffer(r, ret)
			i := 0
			for idx < l {
				x, err := take()
				if err != nil {
					return js.Value{}, err
				}
				i += copy(dst[i:], buffer(r, x))
			}
		}
	default:
		first, err := at(idx)
		if err != nil {
			return js.Value{}, err
		}
		fl, err := chunkLen(first)
		if err != nil {
			return js.Value{}, err
		}
		switch {
		case n < fl:
			if ret, err = m.invoke(first, "slice", m.num(0), m.num(n)); err != nil {
				return js.Value{}, err
			}
			rest, err := m.invoke(first, "slice", m.num(n))
			if err != nil {
				return js.Value{}, err
			}
			if err := buf.SetIndex(idx, rest); err != nil {
				return js.Value{}, err
			}
		case n == fl:
			if ret, err = take(); err != nil {
				return js.Value{}, err
			}
		case decoder:
			ret = m.str("")
			for idx < l {
				s, err := at(idx)
				if err != nil {
					return js.Value{}, err
				}
				sl, err := chunkLen(s)
				if err != nil {
					return js.Value{}, err
				}
				if n > sl {
					if ret, err = goutil.Add(r, ret, s); err != nil {
						return js.Value{}, err
					}
					n -= sl
					if _, err := take(); err != nil {
						return js.Value{}, err
					}
					continue
				}
				if n == float64(l) {
					if ret, err = goutil.Add(r, ret, s); err != nil {
						return js.Value{}, err
					}
					if _, err := take(); err != nil {
						return js.Value{}, err
					}
				} else {
					head, err := m.invoke(s, "slice", m.num(0), m.num(n))
					if err != nil {
						return js.Value{}, err
					}
					if ret, err = goutil.Add(r, ret, head); err != nil {
						return js.Value{}, err
					}
					tail, err := m.invoke(s, "slice", m.num(n))
					if err != nil {
						return js.Value{}, err
					}
					if err := buf.SetIndex(idx, tail); err != nil {
						return js.Value{}, err
					}
				}
				break
			}
		default:
			if ret, err = m.bufferAllocUnsafe.Call(m.buffer, m.num(n)); err != nil {
				return js.Value{}, err
			}
			dst := buffer(r, ret)
			retLen := int(n)
			for idx < l {
				data, err := at(idx)
				if err != nil {
					return js.Value{}, err
				}
				src := buffer(r, data)
				if int(n) > len(src) {
					copy(dst[retLen-int(n):], src)
					n -= float64(len(src))
					if _, err := take(); err != nil {
						return js.Value{}, err
					}
					continue
				}
				copy(dst[retLen-int(n):], src[:int(n)])
				if int(n) == len(src) {
					if _, err := take(); err != nil {
						return js.Value{}, err
					}
				} else {
					rest, err := m.invoke(data, "subarray", m.num(n))
					if err != nil {
						return js.Value{}, err
					}
					if err := buf.SetIndex(idx, rest); err != nil {
						return js.Value{}, err
					}
				}
				break
			}
		}
	}
	switch {
	case idx == l:
		if err := buf.Set("length", m.num(0)); err != nil {
			return js.Value{}, err
		}
		v.setNum(rfBufferIndex, 0)
	case idx > 1024:
		if _, err := m.invoke(buf, "splice", m.num(0), m.num(float64(idx))); err != nil {
			return js.Value{}, err
		}
		v.setNum(rfBufferIndex, 0)
	default:
		v.setNum(rfBufferIndex, float64(idx))
	}
	return ret, nil
}

// buffer is the bytes of an ArrayBufferView chunk, shared with it.
func buffer(r *js.Runtime, v js.Value) []byte {
	b, _ := r.Bytes(v)
	return b
}

func (m *readableMod) endReadable(stream js.Value) error {
	v, err := m.state(stream)
	if err != nil {
		return err
	}
	if m.dbg.On() {
		if err := m.debug("endReadable"); err != nil {
			return err
		}
	}
	if !v.has(rEndEmitted) {
		v.on(rEnded)
		return m.nextTick(m.endReadableNT, v.s, stream)
	}
	return nil
}

func (m *readableMod) endReadableNow(st, stream js.Value) error {
	if m.dbg.On() {
		if err := m.debug("endReadableNT"); err != nil {
			return err
		}
	}
	v := newRS(m, st)
	if v.has(kErrored|kCloseEmitted|rEndEmitted) || v.length() != 0 {
		return nil
	}
	v.on(rEndEmitted)
	if err := m.r.InFrame(m.fr.endEmit, js.Value{}, func() error { return m.emit(stream, "end") }); err != nil {
		return err
	}
	writable, err := stream.Get("writable")
	if err != nil {
		return err
	}
	if writable.ToBoolean() {
		half, err := stream.Get("allowHalfOpen")
		if err != nil {
			return err
		}
		if half.IsBool() && !half.ToBoolean() {
			return m.nextTick(m.endWritableNT, stream)
		}
	}
	if !v.has(kAutoDestroy) {
		return nil
	}
	ws, err := stream.GetProp(m.u.k.writableState)
	if err != nil {
		return err
	}
	auto := !ws.ToBoolean()
	if !auto {
		ad, err := ws.Get("autoDestroy")
		if err != nil {
			return err
		}
		if ad.ToBoolean() {
			finished, err := ws.Get("finished")
			if err != nil {
				return err
			}
			w, err := ws.Get("writable")
			if err != nil {
				return err
			}
			auto = finished.ToBoolean() || w.IsBool() && !w.ToBoolean()
		}
	}
	if auto {
		err = m.r.InFrame(m.fr.endDestroy, js.Value{}, func() error {
			_, err := m.invoke(stream, "destroy")
			return err
		})
	}
	return err
}

func (m *readableMod) endWritableNow(stream js.Value) error {
	for _, p := range []struct {
		name string
		want bool
	}{{"writable", true}, {"writableEnded", false}, {"destroyed", false}} {
		x, err := stream.Get(p.name)
		if err != nil || x.ToBoolean() != p.want {
			return err
		}
	}
	return m.r.InFrame(m.fr.endWritable, js.Value{}, func() error {
		_, err := m.invoke(stream, "end")
		return err
	})
}

func (m *readableMod) flow(stream js.Value) error {
	v, err := m.state(stream)
	if err != nil {
		return err
	}
	if m.dbg.On() {
		if err := m.debug("flow"); err != nil {
			return err
		}
	}
	if !v.has(rFlowing) {
		return nil
	}
	return m.r.InFrame(m.fr.flow, js.Value{}, func() error {
		for v.has(rFlowing) {
			x, err := m.readFn.invoke(stream)
			if err != nil {
				return err
			}
			if x.IsNull() {
				break
			}
		}
		return nil
	})
}

func (m *readableMod) setEncoding(c js.FunctionCall) (js.Value, error) {
	this := c.This
	v, err := m.state(this)
	if err != nil {
		return js.Value{}, err
	}
	decoder, err := m.r.New(m.stringDecoder, c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	if err := v.setHeld(rDecoder, rfDecoder, decoder); err != nil {
		return js.Value{}, err
	}
	enc, err := v.held(rDecoder, rfDecoder).Get("encoding")
	if err != nil {
		return js.Value{}, err
	}
	if err := v.setHeld(rEncoding, rfEncoding, enc); err != nil {
		return js.Value{}, err
	}
	buf := v.field(rfBuffer)
	l, err := buf.Length()
	if err != nil {
		return js.Value{}, err
	}
	content := m.str("")
	for i := int64(v.num(rfBufferIndex)); i < l; i++ {
		data, err := buf.GetKey(m.num(float64(i)))
		if err != nil {
			return js.Value{}, err
		}
		s, err := m.invoke(decoder, "write", data)
		if err != nil {
			return js.Value{}, err
		}
		if content, err = goutil.Add(m.r, content, s); err != nil {
			return js.Value{}, err
		}
	}
	if err := buf.Set("length", m.num(0)); err != nil {
		return js.Value{}, err
	}
	v.setNum(rfBufferIndex, 0)
	cl, err := chunkLen(content)
	if err != nil {
		return js.Value{}, err
	}
	if cl != 0 {
		if err := buf.Push(content); err != nil {
			return js.Value{}, err
		}
	}
	v.setNum(rfLength, cl)
	return this, nil
}

func (m *readableMod) isPaused(c js.FunctionCall) (js.Value, error) {
	v, err := m.state(c.This)
	if err != nil {
		return js.Value{}, err
	}
	return m.r.Bool(v.has(rPaused) || v.mask(rHasFlowing|rFlowing) == rHasFlowing), nil
}

func init() { builtin.RegisterInternal("internal/streams/readable", loadReadable) }
