package stream

import (
	"github.com/samyfodil/warp/js"
)

// writableMod is node's lib/internal/streams/writable.js (docs/78): Writable and WritableState,
// with the state in WritableState's internal fields.
type writableMod struct {
	r   *js.Runtime
	u   *utils
	d   *destroyMod
	hwm *highWaterMarks

	ctor, proto, stateCtor, stateProto, streamCtor js.Value
	buffer, bufferFrom, bufferIsEncoding, nop      js.Value
	bufferProto                                    js.Value
	errInvalidArgType, errMethodNotImplemented     js.Value
	errMultipleCallback, errAlreadyFinished        js.Value
	errCannotPipe, errDestroyed, errNullValues     js.Value
	errWriteAfterEnd, errUnknownEncoding           js.Value
	abortError, eos, toLowerCase, addAbortSignal   js.Value
	afterWriteNT, afterWriteTickNT, onwriteErrorNT js.Value
	finishNT, finishMaybeNT, errorBufferNT         js.Value
	valueSyms                                      [6]js.Value

	// underWrite is a _write with a Go body (Transform's).
	underWrite hostFn

	onwriteT, finalDone, writevDone, disposeDone, constructDone *js.FunctionTemplate
}

func (m *writableMod) str(s string) js.Value { return m.u.name(s) }

func (m *writableMod) state(stream js.Value) (ws, error) {
	s, err := stream.GetProp(m.u.k.writableState)
	return newWS(m, s), err
}

func (m *writableMod) emit(stream js.Value, event string) error {
	_, err := m.u.ee.Emit(stream, m.str(event))
	return err
}

func (m *writableMod) nextTick(fn js.Value, args ...js.Value) error {
	return m.u.nextTick(fn, args...)
}

func (m *writableMod) newErr(ctor js.Value, args ...js.Value) (js.Value, error) {
	return m.r.New(ctor, args...)
}

func (m *writableMod) throw(ctor js.Value, args ...js.Value) error {
	e, err := m.newErr(ctor, args...)
	if err != nil {
		return err
	}
	return m.r.Throw(e)
}

// call is fn(...args); node's nop is not called.
func (m *writableMod) call(fn js.Value, args ...js.Value) error {
	if fn.StrictEquals(m.nop) {
		return nil
	}
	_, err := fn.Call(js.Value{}, args...)
	return err
}

// callback is a write's callback cb(...args) for stream, whose WritableState is st: its own onwrite
// runs with no JS call in between.
func (m *writableMod) callback(stream, st, cb js.Value, args ...js.Value) error {
	if f := st.Fields(); f.Len() == wfCount && cb.StrictEquals(f.Get(wfOnwrite)) {
		_, err := m.onwrite(js.FunctionCall{Data: stream, Arguments: args})
		return err
	}
	return m.call(cb, args...)
}

// construct is new Writable(options) on this.
func (m *writableMod) construct(c js.FunctionCall) (js.Value, error) {
	r := m.r
	this, options := c.This, c.Argument(0)
	if ok, err := m.isInstance(this); err != nil {
		return js.Value{}, err
	} else if !ok {
		return r.New(m.ctor, options)
	}
	events, err := this.Get("_events")
	if err != nil {
		return js.Value{}, err
	}
	if events.IsNullish() {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		for _, n := range []string{"close", "error", "prefinish", "finish", "drain"} {
			if err := o.Set(n, js.Value{}); err != nil {
				return js.Value{}, err
			}
		}
		if err := this.Set("_events", o); err != nil {
			return js.Value{}, err
		}
	}
	st, err := r.NewObjectWithPrototype(m.stateProto)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.initState(st, options, this, r.Bool(false)); err != nil {
		return js.Value{}, err
	}
	if err := this.Set("_writableState", st); err != nil {
		return js.Value{}, err
	}
	if options.ToBoolean() {
		for _, o := range []struct{ opt, prop string }{
			{"write", "_write"}, {"writev", "_writev"}, {"destroy", "_destroy"}, {"final", "_final"}, {"construct", "_construct"},
		} {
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
	if _, err := m.streamCtor.Call(this, options); err != nil {
		return js.Value{}, err
	}
	ctor, err := this.Get("_construct")
	if err != nil || ctor.IsNullish() {
		return js.Value{}, err
	}
	done, err := m.constructDone.New(this)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.d.construct(this, done)
}

// isInstance is o instanceof Writable.
func (m *writableMod) isInstance(o js.Value) (bool, error) {
	ok, err := m.instance(m.ctor, o)
	return ok.ToBoolean(), err
}

// hasInstance is Writable[Symbol.hasInstance].
func (m *writableMod) hasInstance(c js.FunctionCall) (js.Value, error) {
	return m.instance(c.This, c.Argument(0))
}

func (m *writableMod) instance(f, o js.Value) (js.Value, error) {
	r := m.r
	if ok, err := m.ordinaryHasInstance(f, o); err != nil || ok {
		return r.Bool(ok), err
	}
	if !f.StrictEquals(m.ctor) {
		return r.Bool(false), nil
	}
	if !o.ToBoolean() {
		return o, nil
	}
	st, err := o.Get("_writableState")
	if err != nil {
		return js.Value{}, err
	}
	if st.InternalFieldCount() == wfCount {
		return r.Bool(true), nil
	}
	ok, err := r.InstanceOf(st, m.stateCtor)
	return r.Bool(ok), err
}

// ordinaryHasInstance is Function.prototype[Symbol.hasInstance].call(f, o).
func (m *writableMod) ordinaryHasInstance(f, o js.Value) (bool, error) {
	if !f.IsFunction() || !o.IsObject() {
		return false, nil
	}
	p, err := f.Get("prototype")
	if err != nil || !p.IsObject() {
		return false, err
	}
	for q, err := o.Prototype(); ; q, err = q.Prototype() {
		if err != nil || !q.IsObject() {
			return false, err
		}
		if q.StrictEquals(p) {
			return true, nil
		}
	}
}

// writeChunk is node's _write: true or false, or the error it called back with.
func (m *writableMod) writeChunk(stream, chunk, encoding, cb js.Value) (js.Value, error) {
	r := m.r
	v, err := m.state(stream)
	if err != nil {
		return js.Value{}, err
	}
	if !cb.IsFunction() {
		cb = m.nop
	}
	if chunk.IsNull() {
		return js.Value{}, m.throw(m.errNullValues)
	}
	if !v.has(kObjectMode) {
		if !encoding.ToBoolean() {
			encoding = v.defaultEncoding()
		} else if !(encoding.IsString() && encoding.String() == "buffer") {
			if ok, err := m.isEncoding(encoding); err != nil {
				return js.Value{}, err
			} else if !ok {
				return js.Value{}, m.throw(m.errUnknownEncoding, encoding)
			}
		}
		switch {
		case chunk.IsString():
			if v.has(wDecodeStrings) {
				if chunk, err = m.bufferFrom.Call(m.buffer, chunk, encoding); err != nil {
					return js.Value{}, err
				}
				encoding = m.u.k.buffer.Value()
			}
		case chunk.IsArrayBufferView():
			ok, err := m.isBuffer(chunk)
			if err != nil {
				return js.Value{}, err
			}
			if !ok {
				if chunk, err = m.invokeStream("_uint8ArrayToBuffer", chunk); err != nil {
					return js.Value{}, err
				}
			}
			encoding = m.u.k.buffer.Value()
		default:
			if ok, err := m.isBuffer(chunk); err != nil {
				return js.Value{}, err
			} else if !ok {
				types, err := r.NewArray(m.str("string"), m.str("Buffer"), m.str("TypedArray"), m.str("DataView"))
				if err != nil {
					return js.Value{}, err
				}
				return js.Value{}, m.throw(m.errInvalidArgType, m.str("chunk"), types, chunk)
			}
			encoding = m.u.k.buffer.Value()
		}
	}
	var e js.Value
	switch {
	case v.has(wEnding):
		e, err = m.newErr(m.errWriteAfterEnd)
	case v.has(kDestroyed):
		e, err = m.newErr(m.errDestroyed, m.str("write"))
	}
	if err != nil {
		return js.Value{}, err
	}
	if e.IsObject() {
		if err := m.nextTick(cb, e); err != nil {
			return js.Value{}, err
		}
		return e, m.d.errorOrDestroy(stream, e, true)
	}
	v.add(wfPendingcb, 1)
	ok, err := m.writeOrBuffer(stream, v, chunk, encoding, cb)
	return r.Bool(ok), err
}

func (m *writableMod) isBuffer(chunk js.Value) (bool, error) {
	if p, err := chunk.Prototype(); err == nil && p.StrictEquals(m.bufferProto) {
		return true, nil
	}
	return m.r.InstanceOf(chunk, m.buffer)
}

func (m *writableMod) invokeStream(name string, args ...js.Value) (js.Value, error) {
	f, err := m.streamCtor.Get(name)
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(m.streamCtor, args...)
}

func (m *writableMod) write(c js.RawCall) (js.Raw, error) {
	chunk, encoding, cb := c.Lend(c.Arg(0)), c.Lend(c.Arg(1)), c.Lend(c.Arg(2))
	if encoding.IsFunction() {
		cb, encoding = encoding, m.u.null()
	}
	ret, err := m.writeChunk(c.Lend(c.This()), chunk, encoding, cb)
	if err != nil {
		return js.Raw{}, err
	}
	return js.BoolRaw(ret.IsBool() && ret.ToBoolean()), nil
}

func (m *writableMod) cork(c js.FunctionCall) (js.Value, error) {
	v, err := m.state(c.This)
	if err != nil {
		return js.Value{}, err
	}
	v.on(wCorked)
	v.add(wfCorked, 1)
	return js.Value{}, nil
}

func (m *writableMod) uncork(c js.FunctionCall) (js.Value, error) {
	v, err := m.state(c.This)
	if err != nil {
		return js.Value{}, err
	}
	if corked := v.num(wfCorked); corked != 0 {
		v.setNum(wfCorked, corked-1)
		if corked == 1 {
			v.off(wCorked)
		}
		if !v.has(wWriting) {
			return js.Value{}, m.clearBuffer(c.This, v)
		}
	}
	return js.Value{}, nil
}

func (m *writableMod) setDefaultEncoding(c js.FunctionCall) (js.Value, error) {
	enc := c.Argument(0)
	if enc.IsString() {
		var err error
		if enc, err = m.toLowerCase.Call(js.Value{}, enc); err != nil {
			return js.Value{}, err
		}
	}
	if ok, err := m.isEncoding(enc); err != nil {
		return js.Value{}, err
	} else if !ok {
		return js.Value{}, m.throw(m.errUnknownEncoding, enc)
	}
	st, err := c.This.GetProp(m.u.k.writableState)
	if err != nil {
		return js.Value{}, err
	}
	if st.InternalFieldCount() == wfCount {
		err = newWS(m, st).setDefaultEncoding(enc)
	} else {
		err = st.Set("defaultEncoding", enc)
	}
	return c.This, err
}

func (m *writableMod) writeOrBuffer(stream js.Value, v ws, chunk, encoding, cb js.Value) (bool, error) {
	n := 1.0
	if !v.has(kObjectMode) {
		var err error
		if n, err = chunkLen(chunk); err != nil {
			return false, err
		}
	}
	v.add(wfLength, n)
	if v.mask(wWriting|kErrored|wCorked|kConstructed) != kConstructed {
		if !v.has(wBuffered) {
			arr, err := m.r.NewArray()
			if err != nil {
				return false, err
			}
			if err := v.setField(wfBuffered, arr); err != nil {
				return false, err
			}
			v.on(wBuffered)
		}
		if err := v.field(wfBuffered).Push(chunk, encoding, cb); err != nil {
			return false, err
		}
		if v.has(wAllBuffers) && !(encoding.IsString() && encoding.String() == "buffer") {
			v.off(wAllBuffers)
		}
		if v.has(wAllNoop) && !cb.StrictEquals(m.nop) {
			v.off(wAllNoop)
		}
	} else {
		v.setNum(wfWritelen, n)
		if !cb.StrictEquals(m.nop) {
			if err := v.setWritecb(cb); err != nil {
				return false, err
			}
		}
		v.on(wWriting | wSync | wExpectWriteCb)
		if _, err := m.underWrite.invoke(stream, chunk, encoding, v.field(wfOnwrite)); err != nil {
			return false, err
		}
		v.off(wSync)
	}
	l := v.num(wfLength)
	ret := l < v.num(wfHWM) || l == 0
	if !ret {
		v.on(wNeedDrain)
	}
	return ret && !v.has(kDestroyed|kErrored), nil
}

func (m *writableMod) invoke(o js.Value, method string, args ...js.Value) (js.Value, error) {
	f, err := o.Get(method)
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(o, args...)
}

func (m *writableMod) doWrite(stream js.Value, v ws, writev bool, n float64, chunk, encoding, cb js.Value) error {
	v.setNum(wfWritelen, n)
	if !cb.StrictEquals(m.nop) {
		if err := v.setWritecb(cb); err != nil {
			return err
		}
	}
	v.on(wWriting | wSync | wExpectWriteCb)
	onwrite := v.field(wfOnwrite)
	var err error
	switch {
	case v.has(kDestroyed):
		var e js.Value
		if e, err = m.newErr(m.errDestroyed, m.str("write")); err == nil {
			err = m.call(onwrite, e)
		}
	case writev:
		_, err = m.invoke(stream, "_writev", chunk, onwrite)
	default:
		_, err = m.underWrite.invoke(stream, chunk, encoding, onwrite)
	}
	if err != nil {
		return err
	}
	v.off(wSync)
	return nil
}

func (m *writableMod) onwriteError(stream js.Value, v ws, er, cb js.Value) error {
	v.add(wfPendingcb, -1)
	if err := m.call(cb, er); err != nil {
		return err
	}
	if err := m.errorBuffer(v); err != nil {
		return err
	}
	return m.d.errorOrDestroy(stream, er, false)
}

// onwrite is node's onwrite, bound to the stream.
func (m *writableMod) onwrite(c js.FunctionCall) (js.Value, error) {
	stream, er := c.Data, c.Argument(0)
	v, err := m.state(stream)
	if err != nil {
		return js.Value{}, err
	}
	if !v.has(wExpectWriteCb) {
		e, err := m.newErr(m.errMultipleCallback)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.d.errorOrDestroy(stream, e, false)
	}
	sync := v.has(wSync)
	cb := v.writecb()
	if err := v.setWritecb(m.u.null()); err != nil {
		return js.Value{}, err
	}
	v.off(wWriting | wExpectWriteCb)
	v.add(wfLength, -v.num(wfWritelen))
	v.setNum(wfWritelen, 0)
	if er.ToBoolean() {
		if _, err := er.Get("stack"); err != nil {
			return js.Value{}, err
		}
		if !v.has(kErrored) {
			if err := v.setErrored(er); err != nil {
				return js.Value{}, err
			}
		}
		rst, err := stream.GetProp(m.u.k.readableState)
		if err != nil {
			return js.Value{}, err
		}
		if rst.ToBoolean() {
			errored, err := m.u.stateGet(rst, "errored")
			if err != nil {
				return js.Value{}, err
			}
			if !errored.ToBoolean() {
				if err := m.u.stateSet(rst, "errored", er); err != nil {
					return js.Value{}, err
				}
			}
		}
		if sync {
			return js.Value{}, m.nextTick(m.onwriteErrorNT, stream, v.s, er, cb)
		}
		return js.Value{}, m.onwriteError(stream, v, er, cb)
	}
	if v.has(wBuffered) {
		if err := m.clearBuffer(stream, v); err != nil {
			return js.Value{}, err
		}
	}
	if !sync {
		return js.Value{}, m.afterWrite(stream, v, 1, cb)
	}
	needDrain := v.has(wNeedDrain) && v.num(wfLength) == 0
	// node writes (state[kState] & kDestroyed !== 0), which is the objectMode bit.
	needTick := needDrain || v.has(kObjectMode) || !cb.StrictEquals(m.nop)
	switch {
	case cb.StrictEquals(m.nop):
		if !v.has(wAfterWritePending) && needTick {
			if err := m.nextTick(m.afterWriteNT, stream, v.s, m.r.Number(1), cb); err != nil {
				return js.Value{}, err
			}
			v.on(wAfterWritePending)
			return js.Value{}, nil
		}
	case v.has(wAfterWriteTickInfo) && at0(v.field(wfTick), 0).StrictEquals(cb):
		info := v.field(wfTick)
		n, _ := at0(info, 1).ToNumber()
		return js.Value{}, info.SetIndex(1, m.r.Number(n+1))
	case needTick:
		info, err := m.r.NewArray(cb, m.r.Number(1))
		if err != nil {
			return js.Value{}, err
		}
		if err := v.setField(wfTick, info); err != nil {
			return js.Value{}, err
		}
		if err := m.nextTick(m.afterWriteTickNT, stream, v.s, info); err != nil {
			return js.Value{}, err
		}
		v.on(wAfterWritePending | wAfterWriteTickInfo)
		return js.Value{}, nil
	}
	v.add(wfPendingcb, -1)
	if v.has(wEnding) {
		return js.Value{}, m.finishMaybe(stream, v, true)
	}
	return js.Value{}, nil
}

// afterWriteTick runs a tick's coalesced callbacks; info is its [cb, count].
func (m *writableMod) afterWriteTick(stream js.Value, v ws, info js.Value) error {
	count, _ := at0(info, 1).ToNumber()
	v.off(wAfterWriteTickInfo)
	if err := v.setField(wfTick, m.u.null()); err != nil {
		return err
	}
	return m.afterWrite(stream, v, count, at0(info, 0))
}

func (m *writableMod) afterWrite(stream js.Value, v ws, count float64, cb js.Value) error {
	v.off(wAfterWritePending)
	if v.mask(wEnding|wNeedDrain|kDestroyed) == wNeedDrain && v.num(wfLength) == 0 {
		v.off(wNeedDrain)
		if err := m.emit(stream, "drain"); err != nil {
			return err
		}
	}
	for ; count > 0; count-- {
		v.add(wfPendingcb, -1)
		if err := m.call(cb, m.u.null()); err != nil {
			return err
		}
	}
	if v.has(kDestroyed) {
		if err := m.errorBuffer(v); err != nil {
			return err
		}
	}
	if v.has(wEnding) {
		return m.finishMaybe(stream, v, true)
	}
	return nil
}

// orDestroyed is state.errored ?? new ERR_STREAM_DESTROYED(what).
func (m *writableMod) orDestroyed(v ws, what string) (js.Value, error) {
	if e := v.errored(); !e.IsNullish() {
		return e, nil
	}
	return m.newErr(m.errDestroyed, m.str(what))
}

func (m *writableMod) errorBuffer(v ws) error {
	if v.has(wWriting) {
		return nil
	}
	if v.has(wBuffered) {
		buf := v.field(wfBuffered)
		for n := int64(v.num(wfBufferedIndex)) * 3; ; n += 3 {
			l, err := buf.Length()
			if err != nil {
				return err
			}
			if n+2 >= l {
				break
			}
			chunk, cb := at0(buf, int(n)), at0(buf, int(n)+2)
			d := 1.0
			if !v.has(kObjectMode) {
				if d, err = chunkLen(chunk); err != nil {
					return err
				}
			}
			v.add(wfLength, -d)
			e, err := m.orDestroyed(v, "write")
			if err != nil {
				return err
			}
			if err := m.call(cb, e); err != nil {
				return err
			}
		}
	}
	e, err := m.orDestroyed(v, "end")
	if err != nil {
		return err
	}
	if err := m.callFinishedCallbacks(v, e); err != nil {
		return err
	}
	return v.resetBuffer()
}

func (m *writableMod) clearBuffer(stream js.Value, v ws) error {
	if v.mask(kDestroyed|wBufferProcessing|wCorked|wBuffered|kConstructed) != wBuffered|kConstructed {
		return nil
	}
	r := m.r
	objectMode := v.has(kObjectMode)
	buffered := v.field(wfBuffered)
	l, err := buffered.Length()
	if err != nil {
		return err
	}
	i := int64(v.num(wfBufferedIndex))
	count := l/3 - i
	if count == 0 {
		return nil
	}
	v.on(wBufferProcessing)
	writev, err := stream.Get("_writev")
	if err != nil {
		return err
	}
	if count > 1 && writev.ToBoolean() {
		v.add(wfPendingcb, -float64(count-1))
		callback := m.nop
		if !v.has(wAllNoop) {
			data, err := r.NewArray(buffered, r.Number(float64(i)))
			if err != nil {
				return err
			}
			if callback, err = m.writevDone.New(data); err != nil {
				return err
			}
		}
		chunks, err := v.entries(i, true)
		if err != nil {
			return err
		}
		if err := chunks.Set("allBuffers", r.Bool(v.has(wAllBuffers))); err != nil {
			return err
		}
		if err := m.doWrite(stream, v, true, v.num(wfLength), chunks, m.str(""), callback); err != nil {
			return err
		}
		if err := v.resetBuffer(); err != nil {
			return err
		}
	} else {
		for {
			chunk, encoding, cb := at0(buffered, int(i*3)), at0(buffered, int(i*3)+1), at0(buffered, int(i*3)+2)
			for j := 0; j < 3; j++ {
				if err := buffered.SetIndex(i*3+int64(j), m.u.null()); err != nil {
					return err
				}
			}
			i++
			n := 1.0
			if !objectMode {
				if n, err = chunkLen(chunk); err != nil {
					return err
				}
			}
			if err := m.doWrite(stream, v, false, n, chunk, encoding, cb); err != nil {
				return err
			}
			if l, err = buffered.Length(); err != nil {
				return err
			}
			if i*3 >= l || v.has(wWriting) {
				break
			}
		}
		switch {
		case i*3 == l:
			if err := v.resetBuffer(); err != nil {
				return err
			}
		case i > 256:
			if _, err := m.invoke(buffered, "splice", r.Number(0), r.Number(float64(i*3))); err != nil {
				return err
			}
			v.setNum(wfBufferedIndex, 0)
		default:
			v.setNum(wfBufferedIndex, float64(i))
		}
	}
	v.off(wBufferProcessing)
	return nil
}

func (m *writableMod) defaultWrite(c js.FunctionCall) (js.Value, error) {
	writev, err := c.This.Get("_writev")
	if err != nil {
		return js.Value{}, err
	}
	if !writev.ToBoolean() {
		return js.Value{}, m.throw(m.errMethodNotImplemented, m.str("_write()"))
	}
	o, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("chunk", c.Argument(0)); err != nil {
		return js.Value{}, err
	}
	if err := o.Set("encoding", c.Argument(1)); err != nil {
		return js.Value{}, err
	}
	arr, err := m.r.NewArray(o)
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.invoke(c.This, "_writev", arr, c.Argument(2))
	return js.Value{}, err
}

func (m *writableMod) end(c js.FunctionCall) (js.Value, error) {
	this, chunk, encoding, cb := c.This, c.Argument(0), c.Argument(1), c.Argument(2)
	v, err := m.state(this)
	if err != nil {
		return js.Value{}, err
	}
	switch {
	case chunk.IsFunction():
		cb, chunk, encoding = chunk, m.u.null(), m.u.null()
	case encoding.IsFunction():
		cb, encoding = encoding, m.u.null()
	}
	var e js.Value
	if !chunk.IsNullish() {
		ret, err := m.writeChunk(this, chunk, encoding, js.Value{})
		if err != nil {
			return js.Value{}, err
		}
		if ret.IsObject() {
			e = ret
		}
	}
	if v.has(wCorked) {
		v.setNum(wfCorked, 1)
		if _, err := m.invoke(this, "uncork"); err != nil {
			return js.Value{}, err
		}
	}
	switch {
	case e.IsObject():
	case !v.has(wEnding | kErrored):
		v.on(wEnding)
		if err := m.finishMaybe(this, v, true); err != nil {
			return js.Value{}, err
		}
		v.on(wEnded)
	case v.has(wFinished):
		e, err = m.newErr(m.errAlreadyFinished, m.str("end"))
	case v.has(kDestroyed):
		e, err = m.newErr(m.errDestroyed, m.str("end"))
	}
	if err != nil {
		return js.Value{}, err
	}
	if !cb.IsFunction() {
		return this, nil
	}
	switch {
	case e.IsObject():
		err = m.nextTick(cb, e)
	case v.has(kErrored):
		err = m.nextTick(cb, v.field(wfErrored))
	case v.has(wFinished):
		err = m.nextTick(cb, m.u.null())
	default:
		v.on(wOnFinished)
		list := v.field(wfOnFinished)
		if list.IsNullish() {
			if list, err = m.r.NewArray(); err != nil {
				return js.Value{}, err
			}
			if err := v.setField(wfOnFinished, list); err != nil {
				return js.Value{}, err
			}
		}
		err = list.Push(cb)
	}
	return this, err
}

func (m *writableMod) needFinish(v ws) bool {
	return v.mask(wEnding|kDestroyed|kConstructed|wFinished|wWriting|kErrorEmitted|kCloseEmitted|kErrored|wBuffered) ==
		wEnding|kConstructed && v.num(wfLength) == 0
}

func (m *writableMod) onFinish(stream js.Value, v ws, er js.Value) error {
	if v.has(wPrefinished) {
		if er.IsNullish() {
			var err error
			if er, err = m.newErr(m.errMultipleCallback); err != nil {
				return err
			}
		}
		return m.d.errorOrDestroy(stream, er, false)
	}
	v.add(wfPendingcb, -1)
	if er.ToBoolean() {
		if err := m.callFinishedCallbacks(v, er); err != nil {
			return err
		}
		return m.d.errorOrDestroy(stream, er, v.has(wSync))
	}
	if m.needFinish(v) {
		v.on(wPrefinished)
		if err := m.emit(stream, "prefinish"); err != nil {
			return err
		}
		v.add(wfPendingcb, 1)
		return m.nextTick(m.finishNT, stream, v.s)
	}
	return nil
}

func (m *writableMod) prefinish(stream js.Value, v ws) error {
	if v.has(wPrefinished | wFinalCalled) {
		return nil
	}
	final, err := stream.Get("_final")
	if err != nil {
		return err
	}
	if !final.IsFunction() || v.has(kDestroyed) {
		v.on(wFinalCalled | wPrefinished)
		return m.emit(stream, "prefinish")
	}
	v.on(wFinalCalled | wSync)
	v.add(wfPendingcb, 1)
	data, err := m.r.NewArray(stream, v.s)
	if err != nil {
		return err
	}
	done, err := m.finalDone.New(data)
	if err != nil {
		return err
	}
	if _, err := final.Call(stream, done); err != nil {
		ex, ok := err.(*js.Exception)
		if !ok {
			return err
		}
		if err := m.onFinish(stream, v, ex.Value()); err != nil {
			return err
		}
	}
	v.off(wSync)
	return nil
}

func (m *writableMod) finishMaybe(stream js.Value, v ws, sync bool) error {
	if !m.needFinish(v) {
		return nil
	}
	if err := m.prefinish(stream, v); err != nil {
		return err
	}
	if v.num(wfPendingcb) != 0 {
		return nil
	}
	if sync {
		v.add(wfPendingcb, 1)
		return m.nextTick(m.finishMaybeNT, stream, v.s)
	}
	if m.needFinish(v) {
		v.add(wfPendingcb, 1)
		return m.finish(stream, v)
	}
	return nil
}

func (m *writableMod) finish(stream js.Value, v ws) error {
	v.add(wfPendingcb, -1)
	v.on(wFinished)
	if err := m.callFinishedCallbacks(v, m.u.null()); err != nil {
		return err
	}
	if err := m.emit(stream, "finish"); err != nil {
		return err
	}
	if !v.has(kAutoDestroy) {
		return nil
	}
	rst, err := stream.GetProp(m.u.k.readableState)
	if err != nil {
		return err
	}
	auto := !rst.ToBoolean()
	if !auto {
		ad, err := m.u.stateGet(rst, "autoDestroy")
		if err != nil {
			return err
		}
		if ad.ToBoolean() {
			ee, err := m.u.stateGet(rst, "endEmitted")
			if err != nil {
				return err
			}
			auto = ee.ToBoolean()
			if !auto {
				readable, err := rst.Get("readable")
				if err != nil {
					return err
				}
				auto = readable.IsBool() && !readable.ToBoolean()
			}
		}
	}
	if auto {
		_, err = m.invoke(stream, "destroy")
	}
	return err
}

func (m *writableMod) callFinishedCallbacks(v ws, e js.Value) error {
	if !v.has(wOnFinished) {
		return nil
	}
	list := v.field(wfOnFinished)
	if err := v.setField(wfOnFinished, m.u.null()); err != nil {
		return err
	}
	v.off(wOnFinished)
	n, err := list.Length()
	if err != nil {
		return err
	}
	for i := int64(0); i < n; i++ {
		if err := m.call(at0(list, int(i)), e); err != nil {
			return err
		}
	}
	return nil
}

func (m *writableMod) destroy(c js.FunctionCall) (js.Value, error) {
	v, err := m.state(c.This)
	if err != nil {
		return js.Value{}, err
	}
	if v.has(wBuffered|wOnFinished) && !v.has(kDestroyed) {
		if err := m.nextTick(m.errorBufferNT, v.s); err != nil {
			return js.Value{}, err
		}
	}
	if _, err := m.d.destroy(js.FunctionCall{This: c.This, Arguments: c.Arguments}); err != nil {
		return js.Value{}, err
	}
	return c.This, nil
}

func (m *writableMod) asyncDispose(c js.FunctionCall) (js.Value, error) {
	r := m.r
	this := c.This
	destroyed, err := this.Get("destroyed")
	if err != nil {
		return js.Value{}, err
	}
	if !destroyed.ToBoolean() {
		finished, err := this.Get("writableFinished")
		if err != nil {
			return js.Value{}, err
		}
		e := m.u.null()
		if !finished.ToBoolean() {
			if e, err = r.New(m.abortError); err != nil {
				return js.Value{}, err
			}
		}
		if _, err := m.invoke(this, "destroy", e); err != nil {
			return js.Value{}, err
		}
	}
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	data, err := r.NewArray(p)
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
