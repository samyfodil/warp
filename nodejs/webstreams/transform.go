package webstreams

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
)

// TransformStream slots: "readable", "writable", "controller", "backpressureChange".
// TransformStreamDefaultController slots: "stream", "transform", "flush", "cancel", "finish".

func (m *realm) constructTransform(c js.RawCall) (any, error) {
	r := m.r
	transformer, wStrategy, rStrategy := c.Lend(c.Arg(0)), c.Lend(c.Arg(1)), c.Lend(c.Arg(2))
	if transformer.IsUndefined() {
		transformer = js.Value{}
	} else if !transformer.IsObject() {
		return nil, webidl.InvalidArgType(r, "transformer", "of type object", transformer)
	}
	if !wStrategy.IsNullish() && !wStrategy.IsObject() {
		return nil, webidl.InvalidArgType(r, "writableStrategy", "of type object", wStrategy)
	}
	if !rStrategy.IsNullish() && !rStrategy.IsObject() {
		return nil, webidl.InvalidArgType(r, "readableStrategy", "of type object", rStrategy)
	}
	var readableType, writableType, start js.Value
	var err error
	if transformer.IsObject() {
		if readableType, err = transformer.Get("readableType"); err != nil {
			return nil, err
		}
		if writableType, err = transformer.Get("writableType"); err != nil {
			return nil, err
		}
		if start, err = transformer.Get("start"); err != nil {
			return nil, err
		}
	}
	if !readableType.IsUndefined() {
		return nil, webidl.Coded(r, "RangeError", "ERR_INVALID_ARG_VALUE", "The property 'transformer.readableType' is invalid. Received %s", webidl.Inspect(r, readableType))
	}
	if !writableType.IsUndefined() {
		return nil, webidl.Coded(r, "RangeError", "ERR_INVALID_ARG_VALUE", "The property 'transformer.writableType' is invalid. Received %s", webidl.Inspect(r, writableType))
	}
	rHWMv, err := webidl.Dictionary(rStrategy, "highWaterMark")
	if err != nil {
		return nil, err
	}
	rSize, err := webidl.Dictionary(rStrategy, "size")
	if err != nil {
		return nil, err
	}
	wHWMv, err := webidl.Dictionary(wStrategy, "highWaterMark")
	if err != nil {
		return nil, err
	}
	wSize, err := webidl.Dictionary(wStrategy, "size")
	if err != nil {
		return nil, err
	}
	rHWM, err := m.highWaterMark(rHWMv, 0)
	if err != nil {
		return nil, err
	}
	if !rSize.IsUndefined() && !rSize.IsFunction() {
		return nil, webidl.InvalidArgType(r, "strategy.size", "of type function", rSize)
	}
	wHWM, err := m.highWaterMark(wHWMv, 1)
	if err != nil {
		return nil, err
	}
	if !wSize.IsUndefined() && !wSize.IsFunction() {
		return nil, webidl.InvalidArgType(r, "strategy.size", "of type function", wSize)
	}
	stream := c.Lend(c.This())
	startPromise, err := m.newPromise()
	if err != nil {
		return nil, err
	}
	if err := m.initTransform(stream, startPromise, wHWM, wSize, rHWM, rSize); err != nil {
		return nil, err
	}
	if err := m.setupTransformControllerFromTransformer(stream, transformer); err != nil {
		return nil, err
	}
	var res js.Value
	if !start.IsUndefined() {
		if res, err = start.Call(transformer, field(stream, fController)); err != nil {
			return nil, err
		}
	}
	return nil, m.resolve(startPromise, res)
}

func (m *realm) initTransform(stream, startPromise js.Value, wHWM float64, wSize js.Value, rHWM float64, rSize js.Value) error {
	if err := m.initTransformState(stream); err != nil {
		return err
	}
	writable, err := m.createWritable(startPromise, m.alg(algTSSinkWrite), m.alg(algTSSinkClose), m.alg(algTSSinkAbort), stream, wHWM, wSize)
	if err != nil {
		return err
	}
	readable, err := m.createReadableWithStart(startPromise, m.alg(algTSSourcePull), m.alg(algTSSourceCancel), stream, rHWM, rSize)
	if err != nil {
		return err
	}
	if err := setSlots(stream, slotVal{sReadable, readable}, slotVal{sWritable, writable}); err != nil {
		return err
	}
	return m.tsSetBackpressure(stream, true)
}

// createWritable is CreateWritableStream; start's result is what the start algorithm returns, and
// the algorithms are called on this.
func (m *realm) createWritable(start, write, closeAlg, abort, this js.Value, hwm float64, size js.Value) (js.Value, error) {
	stream, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := stream.SetPrototype(m.writableStream.Proto); err != nil {
		return js.Value{}, err
	}
	if err := m.initWritableStream(stream); err != nil {
		return js.Value{}, err
	}
	controller, err := m.writableController.NewInstance()
	if err != nil {
		return js.Value{}, err
	}
	return stream, m.setupWritableController(stream, controller, func() (js.Value, error) { return start, nil }, write, closeAlg, abort, this, hwm, size)
}

// createReadableWithStart is CreateReadableStream with a start algorithm returning start, and
// algorithms called on this.
func (m *realm) createReadableWithStart(start, pull, cancel, this js.Value, hwm float64, size js.Value) (js.Value, error) {
	stream, err := m.newReadableStream(false)
	if err != nil {
		return js.Value{}, err
	}
	controller, err := m.defaultController.NewInstance()
	if err != nil {
		return js.Value{}, err
	}
	return stream, m.setupDefaultController(stream, controller, func() (js.Value, error) { return start, nil }, pull, cancel, this, hwm, size)
}

func (m *realm) setupTransformControllerFromTransformer(stream, transformer js.Value) error {
	controller, err := m.transformController.NewInstance()
	if err != nil {
		return err
	}
	transform, err := m.sourceAlgorithm(transformer, "transform", "transformer.transform")
	if err != nil {
		return err
	}
	flush, err := m.sourceAlgorithm(transformer, "flush", "transformer.flush")
	if err != nil {
		return err
	}
	cancel, err := m.sourceAlgorithm(transformer, "cancel", "transformer.cancel")
	if err != nil {
		return err
	}
	if transform.IsUndefined() {
		transform = m.alg(algTSIdentity)
	}
	return m.setupTransformController(stream, controller, transform, flush, cancel, transformer)
}

func (m *realm) setupTransformController(stream, controller, transform, flush, cancel, this js.Value) error {
	if err := m.brand(controller, sTCBrand, 1, fAlgoThis+1); err != nil {
		return err
	}
	if err := setSlots(controller, slotVal{sStream, stream}, slotVal{sTransform, transform}, slotVal{sFlush, flush}, slotVal{sCancel, cancel}, slotVal{sFinish, js.Value{}}); err != nil {
		return err
	}
	if err := setField(controller, fAlgoThis, this); err != nil {
		return err
	}
	return setField(stream, fController, controller)
}

// initTransformState makes stream a TransformStream with no sides, controller or backpressure yet.
func (m *realm) initTransformState(stream js.Value) error {
	if err := m.brand(stream, sTSFlags, 0, fBackpressureChange+1); err != nil {
		return err
	}
	return setSlots(stream, slotVal{sReadable, js.Value{}}, slotVal{sWritable, js.Value{}}, slotVal{sController, js.Value{}}, slotVal{sBackpressureChange, js.Value{}})
}

func (m *realm) tsClearAlgorithms(controller js.Value) error {
	return setSlots(controller, slotVal{sTransform, js.Value{}}, slotVal{sFlush, js.Value{}}, slotVal{sCancel, js.Value{}})
}

func (m *realm) tsSetBackpressure(stream js.Value, bp bool) error {
	if p := field(stream, fBackpressureChange); !p.IsUndefined() {
		if err := m.resolve(p, js.Value{}); err != nil {
			return err
		}
	}
	p, err := m.newPromise()
	if err != nil {
		return err
	}
	if err := setField(stream, fBackpressureChange, p); err != nil {
		return err
	}
	t := m.ts(stream)
	t.setBackpressure(bp)
	t.setBackpressureSet()
	return nil
}

func (m *realm) tsError(stream, e js.Value) error {
	if err := m.defaultError(field(field(stream, fReadable), fController), e); err != nil {
		return err
	}
	return m.tsErrorWritableAndUnblockWrite(stream, e)
}

func (m *realm) tsErrorWritableAndUnblockWrite(stream, e js.Value) error {
	if err := m.tsClearAlgorithms(field(stream, fController)); err != nil {
		return err
	}
	if err := m.writableErrorIfNeeded(field(slot(stream, sWritable), fController), e); err != nil {
		return err
	}
	return m.tsUnblockWrite(stream)
}

func (m *realm) tsUnblockWrite(stream js.Value) error {
	if m.ts(stream).backpressure() {
		return m.tsSetBackpressure(stream, false)
	}
	return nil
}

func (m *realm) tsEnqueue(controller, chunk js.Value) error {
	stream := field(controller, fStream)
	readable := field(stream, fReadable)
	rc := field(readable, fController)
	if !m.defaultCanCloseOrEnqueue(rc) {
		return m.throwInvalidState("Unable to enqueue")
	}
	if err := m.defaultEnqueue(rc, chunk); err != nil {
		e, ok := thrown(err)
		if !ok {
			return err
		}
		if err := m.tsErrorWritableAndUnblockWrite(stream, e); err != nil {
			return err
		}
		return m.r.Throw(slot(readable, sStoredError))
	}
	if c := m.dc(rc); !m.defaultShouldPull(c, c.flags()) != m.ts(stream).backpressure() {
		return m.tsSetBackpressure(stream, true)
	}
	return nil
}

func (m *realm) tsTerminate(controller js.Value) error {
	stream := field(controller, fStream)
	if err := m.defaultClose(field(field(stream, fReadable), fController)); err != nil {
		return err
	}
	return m.tsErrorWritableAndUnblockWrite(stream, m.invalidState("TransformStream has been terminated"))
}

func (m *realm) tsPerformTransform(controller, chunk js.Value) (js.Value, error) {
	res, err := m.callAlgorithm(controller, field(controller, fAlgorithm), chunk, controller)
	if err != nil {
		return js.Value{}, err
	}
	// The result's value is the transform's, where the spec's is undefined: only the writable's
	// write steps react to it, and they do not read it.
	return m.then(res, fnNone, fnTsTransformFailed, field(controller, fStream))
}

// tsSinkWrite is TransformStreamDefaultSinkWriteAlgorithm.
func (m *realm) tsSinkWrite(stream, chunk js.Value) (js.Value, error) {
	controller := field(stream, fController)
	if m.ts(stream).backpressure() {
		p, err := m.newPromise()
		if err != nil {
			return js.Value{}, err
		}
		return p, m.react(field(stream, fBackpressureChange), fnTsWriteAfterBackpressure, fnRejectWith, p, stream, chunk)
	}
	return m.tsPerformTransform(controller, chunk)
}

// tsSinkClose is TransformStreamDefaultSinkCloseAlgorithm.
func (m *realm) tsSinkClose(stream js.Value) (js.Value, error) {
	controller := field(stream, fController)
	if f := slot(controller, sFinish); !f.IsUndefined() {
		return f, nil
	}
	finish, err := m.newPromise()
	if err != nil {
		return js.Value{}, err
	}
	if err := setSlot(controller, sFinish, finish); err != nil {
		return js.Value{}, err
	}
	res, err := m.callAlgorithm(controller, slot(controller, sFlush), controller)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.tsClearAlgorithms(controller); err != nil {
		return js.Value{}, err
	}
	return finish, m.react(res, fnTsFlushed, fnTsFlushFailed, stream, finish)
}

// tsSourcePull is TransformStreamDefaultSourcePullAlgorithm.
func (m *realm) tsSourcePull(stream js.Value) (js.Value, error) {
	if err := m.tsSetBackpressure(stream, false); err != nil {
		return js.Value{}, err
	}
	return field(stream, fBackpressureChange), nil
}

func (m *realm) transformFns() map[string]js.Func {
	return map[string]js.Func{
		// tsTransformFailed(stream, reason) errors the stream and rejects the transform's result.
		"tsTransformFailed": func(call js.FunctionCall) (js.Value, error) {
			stream, e := call.Argument(0), call.Argument(1)
			if err := m.tsError(stream, e); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.r.Throw(e)
		},
		// tsWriteAfterBackpressure(promise, stream, chunk)
		"tsWriteAfterBackpressure": func(call js.FunctionCall) (js.Value, error) {
			p, stream, chunk := call.Argument(0), call.Argument(1), call.Argument(2)
			writable := slot(stream, sWritable)
			if w := m.ws(writable); w.state() == wsErroring {
				return js.Value{}, m.reject(p, slot(writable, sStoredError))
			}
			res, err := m.tsPerformTransform(field(stream, fController), chunk)
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.resolve(p, res)
		},
		// The steps after the transformer's cancel or flush, each (stream, finish, value).
		"tsAbortCanceled": func(call js.FunctionCall) (js.Value, error) {
			stream, finish := call.Argument(0), call.Argument(1)
			reason := call.Argument(2)
			readable := field(stream, fReadable)
			if s := m.rs(readable); s.state() == stateErrored {
				return js.Value{}, m.reject(finish, slot(readable, sStoredError))
			}
			if err := m.defaultError(field(readable, fController), reason); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.resolve(finish, js.Value{})
		},
		"tsAbortCancelFailed": func(call js.FunctionCall) (js.Value, error) {
			stream, finish, e := call.Argument(0), call.Argument(1), call.Argument(3)
			if err := m.defaultError(field(field(stream, fReadable), fController), e); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.reject(finish, e)
		},
		"tsFlushed": func(call js.FunctionCall) (js.Value, error) {
			stream, finish := call.Argument(0), call.Argument(1)
			readable := field(stream, fReadable)
			if s := m.rs(readable); s.state() == stateErrored {
				return js.Value{}, m.reject(finish, slot(readable, sStoredError))
			}
			if err := m.defaultClose(field(readable, fController)); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.resolve(finish, js.Value{})
		},
		"tsFlushFailed": func(call js.FunctionCall) (js.Value, error) {
			stream, finish, e := call.Argument(0), call.Argument(1), call.Argument(2)
			if err := m.defaultError(field(field(stream, fReadable), fController), e); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.reject(finish, e)
		},
		"tsSourceCanceled": func(call js.FunctionCall) (js.Value, error) {
			stream, finish, reason := call.Argument(0), call.Argument(1), call.Argument(2)
			writable := slot(stream, sWritable)
			if w := m.ws(writable); w.state() == wsErrored {
				return js.Value{}, m.reject(finish, slot(writable, sStoredError))
			}
			if err := m.writableErrorIfNeeded(field(writable, fController), reason); err != nil {
				return js.Value{}, err
			}
			if err := m.tsUnblockWrite(stream); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.resolve(finish, js.Value{})
		},
		"tsSourceCancelFailed": func(call js.FunctionCall) (js.Value, error) {
			stream, finish, e := call.Argument(0), call.Argument(1), call.Argument(3)
			if err := m.writableErrorIfNeeded(field(slot(stream, sWritable), fController), e); err != nil {
				return js.Value{}, err
			}
			if err := m.tsUnblockWrite(stream); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.reject(finish, e)
		},
	}
}

// tsFinish runs the transformer's cancel algorithm once, for an abort of the writable side or a cancel
// of the readable side, settling the finish promise through onDone / onFailed (stream, finish,
// reason[, error]).
func (m *realm) tsFinish(stream js.Value, onDone, onFailed fnID, reason js.Value) (js.Value, error) {
	controller := field(stream, fController)
	if f := slot(controller, sFinish); !f.IsUndefined() {
		return f, nil
	}
	finish, err := m.newPromise()
	if err != nil {
		return js.Value{}, err
	}
	if err := setSlot(controller, sFinish, finish); err != nil {
		return js.Value{}, err
	}
	res, err := m.callAlgorithm(controller, slot(controller, sCancel), reason)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.tsClearAlgorithms(controller); err != nil {
		return js.Value{}, err
	}
	return finish, m.react(res, onDone, onFailed, stream, finish, reason)
}

func (m *realm) defineTransform() error {
	r := m.r
	var err error
	if m.transformStream, err = m.rawClass("TransformStream", 0, m.constructTransform); err != nil {
		return err
	}
	tsThis := func(call js.FunctionCall) error {
		err := webidl.Branded(r, call.This, sTSFlags, "TransformStream")
		return err
	}
	for _, side := range []struct {
		name string
		get  func(ts js.Value) js.Value
	}{{"readable", func(ts js.Value) js.Value { return field(ts, fReadable) }}, {"writable", func(ts js.Value) js.Value { return slot(ts, sWritable) }}} {
		if err := m.transformStream.Attribute(side.name, func(call js.FunctionCall) (js.Value, error) {
			if err := tsThis(call); err != nil {
				return js.Value{}, err
			}
			return side.get(call.This), nil
		}, nil); err != nil {
			return err
		}
	}
	if m.transformController, err = m.class("TransformStreamDefaultController", 0, nil); err != nil {
		return err
	}
	tcThis := func(call js.FunctionCall) error {
		err := webidl.Branded(r, call.This, sTCBrand, "TransformStreamDefaultController")
		return err
	}
	tc := m.transformController
	if err := tc.Attribute("desiredSize", func(call js.FunctionCall) (js.Value, error) {
		if err := tcThis(call); err != nil {
			return js.Value{}, err
		}
		rc := field(field(field(call.This, fStream), fReadable), fController)
		d, ok := m.defaultDesiredSize(rc)
		if !ok {
			return r.ToValue(nil)
		}
		return r.ToValue(d)
	}, nil); err != nil {
		return err
	}
	if err := tc.Method("enqueue", 0, func(call js.FunctionCall) (js.Value, error) {
		if err := tcThis(call); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.tsEnqueue(call.This, call.Argument(0))
	}); err != nil {
		return err
	}
	if err := tc.Method("error", 0, func(call js.FunctionCall) (js.Value, error) {
		if err := tcThis(call); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.tsError(field(call.This, fStream), call.Argument(0))
	}); err != nil {
		return err
	}
	return tc.Method("terminate", 0, func(call js.FunctionCall) (js.Value, error) {
		if err := tcThis(call); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.tsTerminate(call.This)
	})
}

// ── queuing strategies ──────────────────────────────────────────────────────────────────────────

func (m *realm) defineStrategies() error {
	r := m.r
	byteSize, err := r.NewScopedFunction("size", func(call js.FunctionCall) (js.Value, error) {
		return call.Argument(0).Get("byteLength")
	})
	if err != nil {
		return err
	}
	countSize, err := r.NewScopedFunction("size", func(js.FunctionCall) (js.Value, error) { return r.ToValue(1) })
	if err != nil {
		return err
	}
	for _, d := range []struct {
		name string
		size js.Value
		dst  **webidl.Class
	}{
		{"ByteLengthQueuingStrategy", byteSize, &m.byteLengthStrategy},
		{"CountQueuingStrategy", countSize, &m.countStrategy},
	} {
		c, err := m.class(d.name, 1, func(call js.FunctionCall) (any, error) {
			init := call.Argument(0)
			if !init.IsObject() {
				return nil, webidl.InvalidArgType(r, "init", "of type object", init)
			}
			hwm, err := init.Get("highWaterMark")
			if err != nil {
				return nil, err
			}
			if hwm.IsUndefined() {
				return nil, webidl.Coded(r, "TypeError", "ERR_MISSING_OPTION", "init.highWaterMark is required")
			}
			n, err := hwm.ToNumber()
			if err != nil {
				return nil, err
			}
			return nil, setSlots(call.This, slotVal{sStrategyBrand, r.Number(1)}, slotVal{sHWM, r.Number(n)})
		})
		if err != nil {
			return err
		}
		if err := c.Attribute("highWaterMark", func(call js.FunctionCall) (js.Value, error) {
			if err := webidl.Branded(r, call.This, sStrategyBrand, d.name); err != nil {
				return js.Value{}, err
			}
			return field(call.This, fHWM), nil
		}, nil); err != nil {
			return err
		}
		if err := c.Attribute("size", func(call js.FunctionCall) (js.Value, error) {
			if err := webidl.Branded(r, call.This, sStrategyBrand, d.name); err != nil {
				return js.Value{}, err
			}
			return d.size, nil
		}, nil); err != nil {
			return err
		}
		*d.dst = c
	}
	return nil
}
