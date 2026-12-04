package webstreams

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
)

// A writable stream's state.
const (
	wsWritable = iota
	wsClosed
	wsErroring
	wsErrored
)

// WritableStream slots: "controller", "writer", "storedError", "inFlightWrite", "closeRequest",
// "inFlightClose", "abortPromise", "abortReason", "writeRequests". A WritableStreamDefaultController's:
// "stream", "queue", "write", "close", "abort", "size", "abortController".

func (m *realm) isWritableLocked(stream js.Value) bool { return !field(stream, fWriter).IsUndefined() }

func (m *realm) initWritableStream(obj js.Value) error {
	reqs, err := m.r.NewArray()
	if err != nil {
		return err
	}
	if err := m.brand(obj, sWSFlags, wsWritable, numFields); err != nil {
		return err
	}
	return setSlots(obj, slotVal{sController, js.Value{}}, slotVal{sWriter, js.Value{}}, slotVal{sStoredError, js.Value{}}, slotVal{sInFlightWrite, js.Value{}}, slotVal{sCloseRequest, js.Value{}}, slotVal{sInFlightClose, js.Value{}}, slotVal{sAbortPromise, js.Value{}}, slotVal{sAbortReason, js.Value{}}, slotVal{sWriteRequests, reqs})
}

func (m *realm) constructWritable(c js.RawCall) (any, error) {
	r := m.r
	sink, strategy := c.Lend(c.Arg(0)), c.Lend(c.Arg(1))
	if sink.IsUndefined() {
		sink = js.Value{}
	} else if !sink.IsObject() {
		return nil, webidl.InvalidArgType(r, "sink", "of type object", sink)
	}
	if !strategy.IsNullish() && !strategy.IsObject() {
		return nil, webidl.InvalidArgType(r, "strategy", "of type object", strategy)
	}
	if sink.IsObject() {
		typ, err := sink.Get("type")
		if err != nil {
			return nil, err
		}
		if !typ.IsUndefined() {
			return nil, webidl.Coded(r, "RangeError", "ERR_INVALID_ARG_VALUE", "The argument 'type' is invalid. Received %s", webidl.Inspect(r, typ))
		}
	}
	this := c.Lend(c.This())
	if err := m.initWritableStream(this); err != nil {
		return nil, err
	}
	size, err := webidl.Dictionary(strategy, "size")
	if err != nil {
		return nil, err
	}
	if !size.IsUndefined() && !size.IsFunction() {
		return nil, webidl.InvalidArgType(r, "strategy.size", "of type function", size)
	}
	hwmV, err := webidl.Dictionary(strategy, "highWaterMark")
	if err != nil {
		return nil, err
	}
	hwm, err := m.highWaterMark(hwmV, 1)
	if err != nil {
		return nil, err
	}
	return nil, m.setupWritableControllerFromSink(this, sink, hwm, size)
}

func (m *realm) setupWritableControllerFromSink(stream, sink js.Value, hwm float64, size js.Value) error {
	controller, err := m.writableController.NewInstance()
	if err != nil {
		return err
	}
	start, err := m.sourceAlgorithm(sink, "start", "sink.start")
	if err != nil {
		return err
	}
	write, err := m.sourceAlgorithm(sink, "write", "sink.write")
	if err != nil {
		return err
	}
	closeAlg, err := m.sourceAlgorithm(sink, "close", "sink.close")
	if err != nil {
		return err
	}
	abort, err := m.sourceAlgorithm(sink, "abort", "sink.abort")
	if err != nil {
		return err
	}
	return m.setupWritableController(stream, controller, func() (js.Value, error) {
		if start.IsUndefined() {
			return js.Value{}, nil
		}
		return start.Call(sink, controller)
	}, write, closeAlg, abort, sink, hwm, size)
}

// abortController is a writable controller's [[abortController]], made when first needed: by its
// signal attribute, or by an abort, which signals it. Until then nothing can see it.
func (m *realm) abortController(controller js.Value) (js.Value, error) {
	if ac := slot(controller, sAbortController); !ac.IsUndefined() {
		return ac, nil
	}
	if m.abortCtor.IsUndefined() {
		if err := m.r.Unscoped(func() error {
			mod, err := builtin.Require(m.r, "internal/abort_controller")
			if err != nil {
				return err
			}
			m.abortCtor, err = mod.Get("AbortController")
			return err
		}); err != nil {
			return js.Value{}, err
		}
	}
	ac, err := m.r.New(m.abortCtor)
	if err != nil {
		return js.Value{}, err
	}
	return ac, setSlot(controller, sAbortController, ac)
}

func (m *realm) setupWritableController(stream, controller js.Value, start func() (js.Value, error), write, closeAlg, abort, this js.Value, hwm float64, size js.Value) error {
	if err := m.brand(controller, sWCFlags, 0, fAlgoThis+1); err != nil {
		return err
	}
	if err := setSlots(controller, slotVal{sHWM, m.r.Number(hwm)}, slotVal{sStream, stream}, slotVal{sWrite, write}, slotVal{sClose, closeAlg}, slotVal{sAbort, abort}, slotVal{sSize, size}); err != nil {
		return err
	}
	if err := setField(controller, fAlgoThis, this); err != nil {
		return err
	}
	if err := m.qReset(controller); err != nil {
		return err
	}
	if err := setField(stream, fController, controller); err != nil {
		return err
	}
	if err := m.updateBackpressure(stream, m.writableBackpressure(controller)); err != nil {
		return err
	}
	res, err := start()
	if err != nil {
		return err
	}
	return m.react(res, fnWritableStarted, fnWritableStartFailed, controller)
}

// ── WritableStream algorithms ───────────────────────────────────────────────────────────────────

func (m *realm) abortWritable(stream, reason js.Value) (js.Value, error) {
	s := m.ws(stream)
	if s.state() == wsClosed || s.state() == wsErrored {
		return m.resolved(js.Value{})
	}
	ac, err := m.abortController(field(stream, fController))
	if err != nil {
		return js.Value{}, err
	}
	abort, err := ac.Get("abort")
	if err != nil {
		return js.Value{}, err
	}
	if _, err := abort.Call(ac, reason); err != nil {
		return js.Value{}, err
	}
	if s.state() == wsClosed || s.state() == wsErrored {
		return m.resolved(js.Value{})
	}
	if s.abortPending() {
		return slot(stream, sAbortPromise), nil
	}
	wasAlreadyErroring := false
	if s.state() == wsErroring {
		wasAlreadyErroring = true
		reason = js.Value{}
	}
	p, err := m.newPromise()
	if err != nil {
		return js.Value{}, err
	}
	s.setAbortPending(true)
	s.setAbortWasAlreadyErroring(wasAlreadyErroring)
	if err := setSlots(stream, slotVal{sAbortPromise, p}, slotVal{sAbortReason, reason}); err != nil {
		return js.Value{}, err
	}
	if !wasAlreadyErroring {
		if err := m.startErroring(stream, reason); err != nil {
			return js.Value{}, err
		}
	}
	return p, nil
}

func (m *realm) closeWritable(stream js.Value) (js.Value, error) {
	s := m.ws(stream)
	if s.state() == wsClosed || s.state() == wsErrored {
		return m.rejected(m.invalidState("WritableStream is closed"))
	}
	p, err := m.newPromise()
	if err != nil {
		return js.Value{}, err
	}
	if err := setField(stream, fCloseRequest, p); err != nil {
		return js.Value{}, err
	}
	if writer := field(stream, fWriter); !writer.IsUndefined() && s.backpressure() && s.state() == wsWritable {
		if err := m.resolve(field(writer, fReady), js.Value{}); err != nil {
			return js.Value{}, err
		}
	}
	controller := field(stream, fController)
	if err := m.view(controller).qEnqueue(m.closeSentinel, 0); err != nil {
		return js.Value{}, err
	}
	return p, m.writableAdvanceQueue(controller)
}

func (m *realm) closeQueuedOrInFlight(stream js.Value) bool {
	return !field(stream, fCloseRequest).IsUndefined() || !field(stream, fInFlightClose).IsUndefined()
}

func (m *realm) dealWithRejection(stream, e js.Value) error {
	s := m.ws(stream)
	if s.state() == wsWritable {
		return m.startErroring(stream, e)
	}
	return m.finishErroring(stream)
}

func (m *realm) finishErroring(stream js.Value) error {
	s := m.ws(stream)
	s.setState(wsErrored)
	controller := field(stream, fController)
	if err := m.qReset(controller); err != nil {
		return err
	}
	stored := slot(stream, sStoredError)
	reqs := field(stream, fWriteRequests)
	fresh, err := m.r.NewArray()
	if err != nil {
		return err
	}
	if err := setField(stream, fWriteRequests, fresh); err != nil {
		return err
	}
	for i, n := 0, m.length(reqs); i < n; i++ {
		if err := m.reject(m.index(reqs, i), stored); err != nil {
			return err
		}
	}
	if !s.abortPending() {
		return m.rejectCloseAndClosed(stream)
	}
	abortPromise, reason := slot(stream, sAbortPromise), slot(stream, sAbortReason)
	s.setAbortPending(false)
	if err := setSlots(stream, slotVal{sAbortPromise, js.Value{}}, slotVal{sAbortReason, js.Value{}}); err != nil {
		return err
	}
	if s.abortWasAlreadyErroring() {
		if err := m.reject(abortPromise, stored); err != nil {
			return err
		}
		return m.rejectCloseAndClosed(stream)
	}
	res, err := m.callAlgorithm(controller, slot(controller, sAbort), reason)
	if err != nil {
		return err
	}
	if err := m.writableClearAlgorithms(controller); err != nil {
		return err
	}
	return m.react(res, fnAbortDone, fnAbortFailed, stream, abortPromise)
}

func (m *realm) finishInFlightClose(stream js.Value) error {
	if err := m.resolve(field(stream, fInFlightClose), js.Value{}); err != nil {
		return err
	}
	if err := setField(stream, fInFlightClose, js.Value{}); err != nil {
		return err
	}
	s := m.ws(stream)
	if s.state() == wsErroring {
		if err := setSlot(stream, sStoredError, js.Value{}); err != nil {
			return err
		}
		if s.abortPending() {
			if err := m.resolve(slot(stream, sAbortPromise), js.Value{}); err != nil {
				return err
			}
			s.setAbortPending(false)
			if err := setSlots(stream, slotVal{sAbortPromise, js.Value{}}, slotVal{sAbortReason, js.Value{}}); err != nil {
				return err
			}
		}
	}
	s.setState(wsClosed)
	if writer := field(stream, fWriter); !writer.IsUndefined() {
		if err := m.resolve(field(writer, fWriterClosed), js.Value{}); err != nil {
			return err
		}
	}
	return m.settleIsClosed(stream, false, js.Value{})
}

func (m *realm) finishInFlightCloseWithError(stream, e js.Value) error {
	if err := m.reject(field(stream, fInFlightClose), e); err != nil {
		return err
	}
	if err := setField(stream, fInFlightClose, js.Value{}); err != nil {
		return err
	}
	s := m.ws(stream)
	if s.abortPending() {
		if err := m.reject(slot(stream, sAbortPromise), e); err != nil {
			return err
		}
		s.setAbortPending(false)
		if err := setSlots(stream, slotVal{sAbortPromise, js.Value{}}, slotVal{sAbortReason, js.Value{}}); err != nil {
			return err
		}
	}
	return m.dealWithRejection(stream, e)
}

func (m *realm) hasOperationInFlight(stream js.Value) bool {
	return !field(stream, fInFlightWrite).IsUndefined() || !field(stream, fInFlightClose).IsUndefined()
}

func (m *realm) rejectCloseAndClosed(stream js.Value) error {
	stored := slot(stream, sStoredError)
	if cr := field(stream, fCloseRequest); !cr.IsUndefined() {
		if err := m.reject(cr, stored); err != nil {
			return err
		}
		if err := setField(stream, fCloseRequest, js.Value{}); err != nil {
			return err
		}
	}
	m.ws(stream).setBit(wsClosedRejected, true)
	if err := m.settleIsClosed(stream, true, stored); err != nil {
		return err
	}
	if writer := field(stream, fWriter); !writer.IsUndefined() {
		return m.rejectHandled(field(writer, fWriterClosed), stored)
	}
	return nil
}

func (m *realm) startErroring(stream, reason js.Value) error {
	s := m.ws(stream)
	controller := field(stream, fController)
	s.setState(wsErroring)
	if err := setSlot(stream, sStoredError, reason); err != nil {
		return err
	}
	if writer := field(stream, fWriter); !writer.IsUndefined() {
		if err := m.writerEnsureRejected(writer, sReady, reason); err != nil {
			return err
		}
	}
	if !m.hasOperationInFlight(stream) && m.wc(controller).started() {
		return m.finishErroring(stream)
	}
	return nil
}

func (m *realm) updateBackpressure(stream js.Value, backpressure bool) error {
	s := m.ws(stream)
	if writer := field(stream, fWriter); !writer.IsUndefined() && backpressure != s.backpressure() {
		if backpressure {
			p, err := m.newPromise()
			if err != nil {
				return err
			}
			if err := setField(writer, fReady, p); err != nil {
				return err
			}
		} else if err := m.resolve(field(writer, fReady), js.Value{}); err != nil {
			return err
		}
	}
	s.setBackpressure(backpressure)
	return nil
}

// ── writer ──────────────────────────────────────────────────────────────────────────────────────

func (m *realm) acquireWriter(stream js.Value) (js.Value, error) {
	writer, err := m.writer.NewInstance()
	if err != nil {
		return js.Value{}, err
	}
	if err := m.brand(writer, sWriterBrand, writerBrandBit, fWriterClosed+1); err != nil {
		return js.Value{}, err
	}
	return writer, m.setupWriter(writer, stream)
}

func (m *realm) setupWriter(writer, stream js.Value) error {
	if !m.isWritableStream(stream) {
		return webidl.InvalidArgType(m.r, "stream", "an instance of WritableStream", stream)
	}
	if m.isWritableLocked(stream) {
		return m.throwInvalidState("WritableStream is locked")
	}
	if err := setField(writer, fStream, stream); err != nil {
		return err
	}
	if err := setField(stream, fWriter, writer); err != nil {
		return err
	}
	s := m.ws(stream)
	var ready, closed js.Value
	var err error
	stored := slot(stream, sStoredError)
	switch s.state() {
	case wsWritable:
		if !m.closeQueuedOrInFlight(stream) && s.backpressure() {
			ready, err = m.newPromise()
		} else {
			ready, err = m.resolved(js.Value{})
		}
		if err == nil {
			closed, err = m.newPromise()
		}
	case wsErroring:
		if ready, err = m.rejectedHandled(stored); err == nil {
			closed, err = m.newPromise()
		}
	case wsClosed:
		if ready, err = m.resolved(js.Value{}); err == nil {
			closed, err = m.resolved(js.Value{})
		}
	default:
		if ready, err = m.rejectedHandled(stored); err == nil {
			closed, err = m.rejectedHandled(stored)
		}
	}
	if err != nil {
		return err
	}
	if err := setField(writer, fReady, ready); err != nil {
		return err
	}
	return setField(writer, fWriterClosed, closed)
}

// writerEnsureRejected is WritableStreamDefaultWriterEnsureReadyPromiseRejected (key "ready") and
// EnsureClosedPromiseRejected (key "closed").
func (m *realm) writerEnsureRejected(writer js.Value, key js.Private, e js.Value) error {
	p := m.writerSlot(writer, key)
	if st, _, ok, err := m.r.PromiseState(p); err != nil {
		return err
	} else if ok && st == js.PromisePending {
		return m.rejectHandled(p, e)
	}
	np, err := m.rejectedHandled(e)
	if err != nil {
		return err
	}
	if key == sReady {
		return setField(writer, fReady, np)
	}
	return setField(writer, fWriterClosed, np)
}

// writerSlot is the writer's ready promise (key sReady) or its closed promise, both fields.
func (m *realm) writerSlot(writer js.Value, key js.Private) js.Value {
	if key == sReady {
		return field(writer, fReady)
	}
	return field(writer, fWriterClosed)
}

func (m *realm) writerCloseWithErrorPropagation(writer js.Value) (js.Value, error) {
	stream := field(writer, fStream)
	s := m.ws(stream)
	if m.closeQueuedOrInFlight(stream) || s.state() == wsClosed {
		return m.resolved(js.Value{})
	}
	if s.state() == wsErrored {
		return m.rejected(slot(stream, sStoredError))
	}
	return m.closeWritable(stream)
}

func (m *realm) writerDesiredSize(writer js.Value) (float64, bool) {
	stream := field(writer, fStream)
	s := m.ws(stream)
	switch s.state() {
	case wsErrored, wsErroring:
		return 0, false
	case wsClosed:
		return 0, true
	}
	c := m.wc(s.get(fController))
	return c.hwm() - c.qTotal(), true
}

// releasedError is the error a released writer's promises are rejected with, the same for both: made
// once, when the first needs it.
func (m *realm) releasedError(writer js.Value) js.Value {
	e := slot(writer, sReleasedError)
	if e.IsUndefined() {
		e = m.invalidState("Writer has been released")
		setSlot(writer, sReleasedError, e)
	}
	return e
}

// writerPromise is the writer's ready or closed promise (key) as its user or a reaction gets it: a
// release leaves its rejection to be made when it is first asked for, as releaseClosed does for a
// reader's.
func (m *realm) writerPromise(writer js.Value, key js.Private) (js.Value, error) {
	used, left := writerReadyUsed, writerReadyReleased
	if key == sClosed {
		used, left = writerClosedUsed, writerClosedReleased
	}
	f := m.view(writer)
	if f.bit(left) {
		f.setBit(left, false)
		if err := m.writerEnsureRejected(writer, key, m.releasedError(writer)); err != nil {
			return js.Value{}, err
		}
	}
	f.setBit(used, true)
	return m.writerSlot(writer, key), nil
}

func (m *realm) writerRelease(writer js.Value) error {
	stream := field(writer, fStream)
	if stream.IsUndefined() {
		return nil
	}
	f := m.view(writer)
	for _, p := range []struct {
		key        js.Private
		used, left int
	}{{sReady, writerReadyUsed, writerReadyReleased}, {sClosed, writerClosedUsed, writerClosedReleased}} {
		if !f.bit(p.used) {
			f.setBit(p.left, true)
			continue
		}
		if err := m.writerEnsureRejected(writer, p.key, m.releasedError(writer)); err != nil {
			return err
		}
	}
	if err := setField(stream, fWriter, js.Value{}); err != nil {
		return err
	}
	return setField(writer, fStream, js.Value{})
}

func (m *realm) writerWrite(writer, chunk js.Value) (js.Value, error) {
	stream := field(writer, fStream)
	controller := field(stream, fController)
	size, err := m.writableChunkSize(controller, chunk)
	if err != nil {
		return js.Value{}, err
	}
	if !field(writer, fStream).SameAs(stream) {
		return m.rejected(m.invalidState("Mismatched WritableStreams"))
	}
	s := m.ws(stream)
	if s.state() == wsErrored {
		return m.rejected(slot(stream, sStoredError))
	}
	if m.closeQueuedOrInFlight(stream) || s.state() == wsClosed {
		return m.rejected(m.invalidState("WritableStream is closed"))
	}
	if s.state() == wsErroring {
		return m.rejected(slot(stream, sStoredError))
	}
	p, err := m.newPromise()
	if err != nil {
		return js.Value{}, err
	}
	if err := m.push(field(stream, fWriteRequests), p); err != nil {
		return js.Value{}, err
	}
	return p, m.writableWrite(controller, chunk, size)
}

// ── controller ──────────────────────────────────────────────────────────────────────────────────

func (m *realm) writableClearAlgorithms(controller js.Value) error {
	return setSlots(controller, slotVal{sWrite, js.Value{}}, slotVal{sClose, js.Value{}}, slotVal{sAbort, js.Value{}}, slotVal{sSize, js.Value{}})
}

func (m *realm) writableChunkSize(controller, chunk js.Value) (float64, error) {
	size, err := sizeOf(field(controller, fSize), chunk)
	if err == nil {
		return size, nil
	}
	e, ok := thrown(err)
	if !ok {
		return 0, err
	}
	return 1, m.writableErrorIfNeeded(controller, e)
}

func (m *realm) writableDesiredSize(controller js.Value) float64 {
	c := m.wc(controller)
	return c.hwm() - c.qTotal()
}

func (m *realm) writableBackpressure(controller js.Value) bool {
	return m.writableDesiredSize(controller) <= 0
}

func (m *realm) writableErrorIfNeeded(controller, e js.Value) error {
	stream := field(controller, fStream)
	if s := m.ws(stream); s.state() == wsWritable {
		return m.writableError(controller, e)
	}
	return nil
}

func (m *realm) writableError(controller, e js.Value) error {
	stream := field(controller, fStream)
	if err := m.writableClearAlgorithms(controller); err != nil {
		return err
	}
	return m.startErroring(stream, e)
}

func (m *realm) writableWrite(controller, chunk js.Value, size float64) error {
	if err := m.view(controller).qEnqueue(chunk, size); err != nil {
		e, ok := thrown(err)
		if !ok {
			return err
		}
		return m.writableErrorIfNeeded(controller, e)
	}
	stream := field(controller, fStream)
	if s := m.ws(stream); !m.closeQueuedOrInFlight(stream) && s.state() == wsWritable {
		if err := m.updateBackpressure(stream, m.writableBackpressure(controller)); err != nil {
			return err
		}
	}
	return m.writableAdvanceQueue(controller)
}

func (m *realm) writableAdvanceQueue(controller js.Value) error {
	c := m.wc(controller)
	s := m.ws(c.get(fStream))
	if !c.started() || !s.get(fInFlightWrite).IsUndefined() {
		return nil
	}
	if s.state() == wsErroring {
		return m.finishErroring(s.o)
	}
	if c.qLen() == 0 {
		return nil
	}
	v, err := c.qPeek()
	if err != nil {
		return err
	}
	if v.SameAs(m.closeSentinel) {
		return m.writableProcessClose(controller)
	}
	return m.writableProcessWrite(controller, v)
}

func (m *realm) writableProcessClose(controller js.Value) error {
	stream := field(controller, fStream)
	if err := setSlots(stream, slotVal{sInFlightClose, field(stream, fCloseRequest)}, slotVal{sCloseRequest, js.Value{}}); err != nil {
		return err
	}
	if _, err := m.view(controller).qDequeue(); err != nil {
		return err
	}
	res, err := m.callAlgorithm(controller, slot(controller, sClose))
	if err != nil {
		return err
	}
	if err := m.writableClearAlgorithms(controller); err != nil {
		return err
	}
	return m.react(res, fnSinkClosed, fnSinkCloseFailed, stream)
}

func (m *realm) writableProcessWrite(controller, chunk js.Value) error {
	stream := field(controller, fStream)
	first, err := m.shift(field(stream, fWriteRequests))
	if err != nil {
		return err
	}
	if err := setField(stream, fInFlightWrite, first); err != nil {
		return err
	}
	res, err := m.callAlgorithm(controller, field(controller, fAlgorithm), chunk, controller)
	if err != nil {
		return err
	}
	return m.react(res, fnSinkWrote, fnSinkWriteFailed, controller)
}

func (m *realm) writableFns() map[string]js.Func {
	return map[string]js.Func{
		"writableStarted": func(call js.FunctionCall) (js.Value, error) {
			controller := call.Argument(0)
			m.wc(controller).setStarted()
			return js.Value{}, m.writableAdvanceQueue(controller)
		},
		"writableStartFailed": func(call js.FunctionCall) (js.Value, error) {
			controller := call.Argument(0)
			m.wc(controller).setStarted()
			return js.Value{}, m.dealWithRejection(field(controller, fStream), call.Argument(1))
		},
		"abortDone": func(call js.FunctionCall) (js.Value, error) {
			stream, p := call.Argument(0), call.Argument(1)
			if err := m.resolve(p, js.Value{}); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.rejectCloseAndClosed(stream)
		},
		"abortFailed": func(call js.FunctionCall) (js.Value, error) {
			stream, p := call.Argument(0), call.Argument(1)
			if err := m.reject(p, call.Argument(2)); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.rejectCloseAndClosed(stream)
		},
		"sinkClosed": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.finishInFlightClose(call.Argument(0))
		},
		"sinkCloseFailed": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.finishInFlightCloseWithError(call.Argument(0), call.Argument(1))
		},
		"sinkWrote": func(call js.FunctionCall) (js.Value, error) {
			controller := call.Argument(0)
			stream := field(controller, fStream)
			if err := m.resolve(field(stream, fInFlightWrite), js.Value{}); err != nil {
				return js.Value{}, err
			}
			if err := setField(stream, fInFlightWrite, js.Value{}); err != nil {
				return js.Value{}, err
			}
			s := m.ws(stream)
			if _, err := m.view(controller).qDequeue(); err != nil {
				return js.Value{}, err
			}
			if !m.closeQueuedOrInFlight(stream) && s.state() == wsWritable {
				if err := m.updateBackpressure(stream, m.writableBackpressure(controller)); err != nil {
					return js.Value{}, err
				}
			}
			return js.Value{}, m.writableAdvanceQueue(controller)
		},
		"sinkWriteFailed": func(call js.FunctionCall) (js.Value, error) {
			controller, e := call.Argument(0), call.Argument(1)
			stream := field(controller, fStream)
			if s := m.ws(stream); s.state() == wsWritable {
				if err := m.writableClearAlgorithms(controller); err != nil {
					return js.Value{}, err
				}
			}
			if err := m.reject(field(stream, fInFlightWrite), e); err != nil {
				return js.Value{}, err
			}
			if err := setField(stream, fInFlightWrite, js.Value{}); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.dealWithRejection(stream, e)
		},
	}
}

// ── interfaces ──────────────────────────────────────────────────────────────────────────────────

func (m *realm) defineWritable() error {
	r := m.r
	var err error
	if m.writableStream, err = m.rawClass("WritableStream", 0, m.constructWritable); err != nil {
		return err
	}
	c := m.writableStream
	if err := c.Attribute("locked", func(call js.FunctionCall) (js.Value, error) {
		if !m.isWritableStream(call.This) {
			return js.Value{}, r.Throw(m.invalidThis("WritableStream"))
		}
		return r.ToValue(m.isWritableLocked(call.This))
	}, nil); err != nil {
		return err
	}
	if err := c.Method("abort", 0, func(call js.FunctionCall) (js.Value, error) {
		if !m.isWritableStream(call.This) {
			return m.rejected(m.invalidThis("WritableStream"))
		}
		if m.isWritableLocked(call.This) {
			return m.rejected(m.invalidState("WritableStream is locked"))
		}
		return m.settled(m.abortWritable(call.This, call.Argument(0)))
	}); err != nil {
		return err
	}
	if err := c.Method("close", 0, func(call js.FunctionCall) (js.Value, error) {
		if !m.isWritableStream(call.This) {
			return m.rejected(m.invalidThis("WritableStream"))
		}
		if m.isWritableLocked(call.This) {
			return m.rejected(m.invalidState("WritableStream is locked"))
		}
		if m.closeQueuedOrInFlight(call.This) {
			return m.rejected(m.invalidState("Failure closing WritableStream"))
		}
		return m.settled(m.closeWritable(call.This))
	}); err != nil {
		return err
	}
	if err := c.Method("getWriter", 0, func(call js.FunctionCall) (js.Value, error) {
		if !m.isWritableStream(call.This) {
			return js.Value{}, r.Throw(m.invalidThis("WritableStream"))
		}
		return m.acquireWriter(call.This)
	}); err != nil {
		return err
	}

	if m.writer, err = m.class("WritableStreamDefaultWriter", 1, func(call js.FunctionCall) (any, error) {
		if err := m.brand(call.This, sWriterBrand, writerBrandBit, fWriterClosed+1); err != nil {
			return nil, err
		}
		return nil, m.setupWriter(call.This, call.Argument(0))
	}); err != nil {
		return err
	}
	w := m.writer
	isWriter := func(v js.Value) bool { return v.HasPrivate(sWriterBrand) }
	unbound := func() js.Value { return m.invalidState("Writer is not bound to a WritableStream") }
	if err := w.Attribute("closed", func(call js.FunctionCall) (js.Value, error) {
		if !isWriter(call.This) {
			return m.rejected(m.invalidThis("WritableStreamDefaultWriter"))
		}
		return m.writerPromise(call.This, sClosed)
	}, nil); err != nil {
		return err
	}
	if err := w.Attribute("desiredSize", func(call js.FunctionCall) (js.Value, error) {
		if !isWriter(call.This) {
			return js.Value{}, r.Throw(m.invalidThis("WritableStreamDefaultWriter"))
		}
		if field(call.This, fStream).IsUndefined() {
			return js.Value{}, r.Throw(unbound())
		}
		d, ok := m.writerDesiredSize(call.This)
		if !ok {
			return r.ToValue(nil)
		}
		return r.ToValue(d)
	}, nil); err != nil {
		return err
	}
	if err := w.Attribute("ready", func(call js.FunctionCall) (js.Value, error) {
		if !isWriter(call.This) {
			return m.rejected(m.invalidThis("WritableStreamDefaultWriter"))
		}
		return m.writerPromise(call.This, sReady)
	}, nil); err != nil {
		return err
	}
	if err := w.Method("abort", 0, func(call js.FunctionCall) (js.Value, error) {
		if !isWriter(call.This) {
			return m.rejected(m.invalidThis("WritableStreamDefaultWriter"))
		}
		stream := field(call.This, fStream)
		if stream.IsUndefined() {
			return m.rejected(unbound())
		}
		return m.settled(m.abortWritable(stream, call.Argument(0)))
	}); err != nil {
		return err
	}
	if err := w.Method("close", 0, func(call js.FunctionCall) (js.Value, error) {
		if !isWriter(call.This) {
			return m.rejected(m.invalidThis("WritableStreamDefaultWriter"))
		}
		stream := field(call.This, fStream)
		if stream.IsUndefined() {
			return m.rejected(unbound())
		}
		if m.closeQueuedOrInFlight(stream) {
			return m.rejected(m.invalidState("Failure to close WritableStream"))
		}
		return m.settled(m.closeWritable(stream))
	}); err != nil {
		return err
	}
	if err := w.Method("releaseLock", 0, func(call js.FunctionCall) (js.Value, error) {
		if !isWriter(call.This) {
			return js.Value{}, r.Throw(m.invalidThis("WritableStreamDefaultWriter"))
		}
		return js.Value{}, m.writerRelease(call.This)
	}); err != nil {
		return err
	}
	if err := w.Method("write", 0, func(call js.FunctionCall) (js.Value, error) {
		if !isWriter(call.This) {
			return m.rejected(m.invalidThis("WritableStreamDefaultWriter"))
		}
		if field(call.This, fStream).IsUndefined() {
			return m.rejected(unbound())
		}
		return m.settled(m.writerWrite(call.This, call.Argument(0)))
	}); err != nil {
		return err
	}

	if m.writableController, err = m.class("WritableStreamDefaultController", 0, nil); err != nil {
		return err
	}
	wcThis := func(call js.FunctionCall) error {
		err := webidl.Branded(r, call.This, sWCFlags, "WritableStreamDefaultController")
		return err
	}
	if err := m.writableController.Attribute("signal", func(call js.FunctionCall) (js.Value, error) {
		if err := wcThis(call); err != nil {
			return js.Value{}, err
		}
		ac, err := m.abortController(call.This)
		if err != nil {
			return js.Value{}, err
		}
		return ac.Get("signal")
	}, nil); err != nil {
		return err
	}
	return m.writableController.Method("error", 0, func(call js.FunctionCall) (js.Value, error) {
		if err := wcThis(call); err != nil {
			return js.Value{}, err
		}
		stream := field(call.This, fStream)
		if s := m.ws(stream); s.state() != wsWritable {
			return js.Value{}, nil
		}
		return js.Value{}, m.writableError(call.This, call.Argument(0))
	})
}
