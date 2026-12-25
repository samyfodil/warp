package webstreams

import (
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
)

// A stream's state.
const (
	stateReadable = iota
	stateClosed
	stateErrored
)

// A read request's steps, the first argument its function is called with.
const (
	reqChunk = iota
	reqClose
	reqError
)

// Slots.

// ── ReadableStream ──────────────────────────────────────────────────────────────────────────────

// newReadableStream is a new ReadableStream, made without its constructor.
func (m *realm) newReadableStream(bytes bool) (js.Value, error) {
	stream, err := m.readableStream.NewInstance()
	if err != nil {
		return js.Value{}, err
	}
	if err := m.initReadableStream(stream); err != nil {
		return js.Value{}, err
	}
	if bytes {
		m.rs(stream).setBit(rsBytes, true)
	}
	return stream, nil
}

// initReadableStream makes obj a ReadableStream: readable, with no controller, reader or error yet.
func (m *realm) initReadableStream(obj js.Value) error {
	if err := m.brand(obj, sRSFlags, stateReadable, fReader+1); err != nil {
		return err
	}
	return setSlots(obj, slotVal{sController, js.Value{}}, slotVal{sReader, js.Value{}}, slotVal{sStoredError, js.Value{}})
}

// constructReadable is new ReadableStream(underlyingSource, strategy).
func (m *realm) constructReadable(c js.RawCall) (any, error) {
	r := m.r
	source, strategy := c.Lend(c.Arg(0)), c.Lend(c.Arg(1))
	if source.IsUndefined() {
		source = js.Value{}
	} else if !source.IsObject() {
		return nil, webidl.InvalidArgType(r, "source", "of type object", source)
	}
	if !strategy.IsNullish() && !strategy.IsObject() {
		return nil, webidl.InvalidArgType(r, "strategy", "of type object", strategy)
	}
	size, err := webidl.Dictionary(strategy, "size")
	if err != nil {
		return nil, err
	}
	hwmV, err := webidl.Dictionary(strategy, "highWaterMark")
	if err != nil {
		return nil, err
	}
	var typ js.Value
	if source.IsObject() {
		if typ, err = source.Get("type"); err != nil {
			return nil, err
		}
	}
	obj := c.Lend(c.This())
	if err := m.initReadableStream(obj); err != nil {
		return nil, err
	}
	isBytes := false
	if !typ.IsUndefined() {
		t, err := typ.ToString()
		if err != nil {
			return nil, err
		}
		isBytes = t == "bytes"
	}
	if isBytes {
		if !size.IsUndefined() {
			return nil, webidl.Coded(r, "RangeError", "ERR_INVALID_ARG_VALUE", "The property 'strategy.size' is invalid. Received %s", webidl.Inspect(r, size))
		}
		hwm, err := m.highWaterMark(hwmV, 0)
		if err != nil {
			return nil, err
		}
		return nil, m.setupByteControllerFromSource(obj, source, hwm)
	}
	if !typ.IsUndefined() {
		return nil, webidl.InvalidArgValue(r, "source.type", typ, "is invalid")
	}
	hwm, err := m.highWaterMark(hwmV, 1)
	if err != nil {
		return nil, err
	}
	if !size.IsUndefined() && !size.IsFunction() {
		return nil, webidl.InvalidArgType(r, "strategy.size", "of type function", size)
	}
	return nil, m.setupDefaultControllerFromSource(obj, source, hwm, size)
}

// sourceAlgorithm reads source[name], which must be a function when present: the algorithm calling
// it on source, its controller's fAlgoThis.
func (m *realm) sourceAlgorithm(source js.Value, name, what string) (js.Value, error) {
	if !source.IsObject() {
		return js.Value{}, nil
	}
	method, err := source.Get(name)
	if err != nil || method.IsUndefined() {
		return js.Value{}, err
	}
	if !method.IsFunction() {
		return js.Value{}, webidl.InvalidArgType(m.r, what, "of type function", method)
	}
	return method, nil
}

func (m *realm) isLocked(stream js.Value) bool { return !field(stream, fReader).IsUndefined() }

// cancelStream is ReadableStreamCancel.
func (m *realm) cancelStream(stream js.Value, reason js.Value) (js.Value, error) {
	s := m.rs(stream)
	s.setDisturbed()
	switch s.state() {
	case stateClosed:
		return m.resolved(js.Value{})
	case stateErrored:
		return m.rejected(slot(stream, sStoredError))
	}
	if err := m.closeStream(stream); err != nil {
		return js.Value{}, err
	}
	if reader := field(stream, fReader); !reader.IsUndefined() {
		if m.isBYOBReader(reader) {
			reqs, n, err := m.takeRequests(reader)
			if err != nil {
				return js.Value{}, err
			}
			for i := 0; i < n; i++ {
				if err := m.runRequest(m.index(reqs, i), reqClose, js.Value{}); err != nil {
					return js.Value{}, err
				}
			}
		}
	}
	controller := field(stream, fController)
	var res js.Value
	var err error
	if s.bytes() {
		res, err = m.byteCancelSteps(controller, reason)
	} else {
		res, err = m.defaultCancelSteps(controller, reason)
	}
	if err != nil {
		return js.Value{}, err
	}
	return m.thenUndefined(res)
}

// closeStream is ReadableStreamClose.
func (m *realm) closeStream(stream js.Value) error {
	s := m.rs(stream)
	s.setState(stateClosed)
	if err := m.settleIsClosed(stream, false, js.Value{}); err != nil {
		return err
	}
	reader := s.get(fReader)
	if reader.IsUndefined() {
		return nil
	}
	if err := m.resolve(slot(reader, sClosed), js.Value{}); err != nil {
		return err
	}
	if m.isDefaultReader(reader) {
		reqs, n, err := m.takeRequests(reader)
		if err != nil {
			return err
		}
		for i := 0; i < n; i++ {
			if err := m.runRequest(m.index(reqs, i), reqClose, js.Value{}); err != nil {
				return err
			}
		}
	}
	return nil
}

// errorStream is ReadableStreamError.
func (m *realm) errorStream(stream, e js.Value) error {
	s := m.rs(stream)
	s.setState(stateErrored)
	if err := setSlot(stream, sStoredError, e); err != nil {
		return err
	}
	if err := m.settleIsClosed(stream, true, e); err != nil {
		return err
	}
	reader := field(stream, fReader)
	if reader.IsUndefined() {
		return nil
	}
	if err := m.rejectHandled(slot(reader, sClosed), e); err != nil {
		return err
	}
	return m.errorRequests(reader, e)
}

// errorRequests runs every pending read (or read-into) request's error steps with e.
func (m *realm) errorRequests(reader, e js.Value) error {
	reqs, n, err := m.takeRequests(reader)
	if err != nil {
		return err
	}
	for i := 0; i < n; i++ {
		if err := m.runRequest(m.index(reqs, i), reqError, e); err != nil {
			return err
		}
	}
	return nil
}

// takeRequests empties the reader's requests: the array that held them, and how many.
func (m *realm) takeRequests(reader js.Value) (js.Value, int, error) {
	n := m.pendingReads(reader)
	if n == 0 {
		return js.Value{}, 0, nil
	}
	reqs := field(reader, fRequests)
	if err := setField(reader, fRequests, js.Value{}); err != nil {
		return js.Value{}, 0, err
	}
	return reqs, n, m.setFNum(reader, fReqCount, 0)
}

// addRequest appends req to the reader's requests, whose array the first one makes.
func (m *realm) addRequest(stream, req js.Value) error {
	reader := m.view(field(stream, fReader))
	reqs := reader.get(fRequests)
	if reqs.IsUndefined() {
		var err error
		if reqs, err = m.r.NewArray(); err != nil {
			return err
		}
		if err := reader.set(fRequests, reqs); err != nil {
			return err
		}
	}
	if err := m.push(reqs, req); err != nil {
		return err
	}
	reader.setNum(fReqCount, reader.num(fReqCount)+1)
	return nil
}

// shiftRequest removes and returns the first request of the stream's reader.
func (m *realm) shiftRequest(stream js.Value) (js.Value, error) {
	return m.shiftFrom(m.view(field(stream, fReader)))
}

// shiftFrom removes and returns the reader's first request.
func (m *realm) shiftFrom(reader view) (js.Value, error) {
	req, err := m.shift(reader.get(fRequests))
	if err != nil {
		return js.Value{}, err
	}
	reader.setNum(fReqCount, reader.num(fReqCount)-1)
	return req, nil
}

// pendingReads is how many requests the reader holds.
func (m *realm) pendingReads(reader js.Value) int { return int(m.fnum(reader, fReqCount)) }

// fulfillRequest is ReadableStreamFulfillReadRequest (and FulfillReadIntoRequest).
func (m *realm) fulfillRequest(stream, chunk js.Value, done bool) error {
	return m.fulfill(m.view(field(stream, fReader)), chunk, done)
}

// fulfill is ReadableStreamFulfillReadRequest on the stream's reader.
func (m *realm) fulfill(reader view, chunk js.Value, done bool) error {
	req, err := m.shiftFrom(reader)
	if err != nil {
		return err
	}
	kind := reqChunk
	if done {
		kind = reqClose
	}
	err = m.runRequest(req, kind, chunk)
	return err
}

// runRequest runs a read request's steps for kind with v. A default reader's read() is its
// promise, a pipe's or a tee's read its state and an async iterator's next() the iterator, so none
// needs a function made per read or a call through JS; any other request is a function called with
// (kind, v).
func (m *realm) runRequest(req js.Value, kind int, v js.Value) error {
	if req.IsFunction() {
		_, err := req.Call(js.Value{}, m.r.Number(float64(kind)), v)
		return err
	}
	flags, ok := req.GetInternalFieldNumber(fFlags)
	switch {
	case !ok:
		return m.readRequestSteps(req, kind, v)
	case int(flags)&stIterator != 0:
		return m.iterReadSteps(req, kind, v)
	case int(flags)&stTee != 0:
		return m.teeReadSteps(req, kind, v)
	}
	return m.pipeReadSteps(req, kind, v)
}

// ignoresError reports whether req is a pipe's or a tee's read request, whose error steps do not
// read the error.
func (m *realm) ignoresError(req js.Value) bool {
	if req.IsFunction() {
		return false
	}
	flags, ok := req.GetInternalFieldNumber(fFlags)
	return ok && int(flags)&stIterator == 0
}

// readRequestSteps are the steps of a default reader's read() request, whose promise is p.
func (m *realm) readRequestSteps(p js.Value, kind int, v js.Value) error {
	if kind == reqError {
		return m.reject(p, v)
	}
	if kind == reqClose {
		v = js.Value{}
	}
	res, err := m.iterResult(v, kind == reqClose)
	if err != nil {
		return err
	}
	return m.resolve(p, res)
}

func (m *realm) numRequests(stream js.Value) int {
	reader := field(stream, fReader)
	if reader.IsUndefined() {
		return 0
	}
	return m.pendingReads(reader)
}

func (m *realm) hasReader(stream js.Value, byob bool) bool {
	reader := field(stream, fReader)
	if reader.IsUndefined() {
		return false
	}
	return reader.HasPrivate(sReaderFlags) && m.isBYOBReader(reader) == byob
}

// ── readers ─────────────────────────────────────────────────────────────────────────────────────

// readerInit is ReadableStreamReaderGenericInitialize.
func (m *realm) readerInit(reader, stream js.Value) error {
	if err := setField(reader, fStream, stream); err != nil {
		return err
	}
	if err := setField(stream, fReader, reader); err != nil {
		return err
	}
	s := m.rs(stream)
	var closed js.Value
	var err error
	switch s.state() {
	case stateReadable:
		closed, err = m.newPromise()
	case stateClosed:
		closed, err = m.resolved(js.Value{})
	default:
		closed, err = m.rejectedHandled(slot(stream, sStoredError))
	}
	if err != nil {
		return err
	}
	return setSlot(reader, sClosed, closed)
}

// releaseClosed is the part of ReadableStreamReaderGenericRelease that rejects the reader's closed
// promise with a TypeError. While nothing has had the promise (the reader's closed attribute, a
// reaction), no one can see what it is rejected with, so the error is made when it is first asked
// for, by closedPromise.
func (m *realm) releaseClosed(reader js.Value, readable bool) error {
	f := m.view(reader)
	if !f.bit(readerFlagClosedUsed) {
		f.setBit(readerFlagReleasedReadable, readable)
		f.setBit(readerFlagReleasedOther, !readable)
		return nil
	}
	return m.rejectClosed(reader, readable)
}

func (m *realm) rejectClosed(reader js.Value, readable bool) error {
	released := m.invalidState("Reader released")
	if readable {
		return m.rejectHandled(slot(reader, sClosed), released)
	}
	p, err := m.rejectedHandled(released)
	if err != nil {
		return err
	}
	return setSlot(reader, sClosed, p)
}

// closedPromise is the reader's closed promise as its user or a reaction gets it: the rejection a
// release left to make is made now.
func (m *realm) closedPromise(reader js.Value) (js.Value, error) {
	f := m.view(reader)
	if f.bit(readerFlagReleasedReadable) || f.bit(readerFlagReleasedOther) {
		readable := f.bit(readerFlagReleasedReadable)
		f.setBit(readerFlagReleasedReadable, false)
		f.setBit(readerFlagReleasedOther, false)
		if err := m.rejectClosed(reader, readable); err != nil {
			return js.Value{}, err
		}
	}
	f.setBit(readerFlagClosedUsed, true)
	return slot(reader, sClosed), nil
}

// reactClosed is react on the reader's closed promise.
func (m *realm) reactClosed(reader js.Value, onFulfilled, onRejected fnID, state ...js.Value) error {
	closed, err := m.closedPromise(reader)
	if err != nil {
		return err
	}
	return m.react(closed, onFulfilled, onRejected, state...)
}

// readerRelease is ReadableStreamReaderGenericRelease followed by erroring the pending requests.
func (m *realm) readerRelease(reader js.Value) error {
	stream := field(reader, fStream)
	s := m.rs(stream)
	if err := m.releaseClosed(reader, s.state() == stateReadable); err != nil {
		return err
	}
	if s.bytes() {
		m.byteReleaseSteps(field(stream, fController))
	}
	if err := setSlots(stream, slotVal{sReader, js.Value{}}); err != nil {
		return err
	}
	if err := setSlots(reader, slotVal{sStream, js.Value{}}); err != nil {
		return err
	}
	// The error is made only for a request to receive (a pipe's or a tee's ignores it): an error
	// nothing holds is not observable.
	var releasing js.Value
	reqs := field(reader, fRequests)
	for i, n := 0, m.pendingReads(reader); i < n; i++ {
		if !m.ignoresError(m.index(reqs, i)) {
			releasing = m.invalidState("Releasing reader")
			break
		}
	}
	return m.errorRequests(reader, releasing)
}

// readerRead is ReadableStreamDefaultReaderRead.
func (m *realm) readerRead(reader, req js.Value) error {
	return m.readStream(field(reader, fStream), req)
}

// readStream is ReadableStreamDefaultReaderRead (and the read of a BYOB reader's) on the reader's
// stream.
func (m *realm) readStream(stream, req js.Value) error {
	s := m.rs(stream)
	f := s.flags()
	s.setFlags(f | rsDisturbed)
	switch f & stateMask {
	case stateClosed:
		return m.runRequest(req, reqClose, js.Value{})
	case stateErrored:
		return m.runRequest(req, reqError, slot(stream, sStoredError))
	}
	controller := s.get(fController)
	if f&rsBytes != 0 {
		return m.bytePullSteps(controller, req)
	}
	return m.defaultPullSteps(controller, req)
}

// newReader makes a reader of class c without running its constructor.
func (m *realm) newReader(c *webidl.Class, byob bool) (js.Value, error) {
	reader, err := c.NewInstance()
	if err != nil {
		return js.Value{}, err
	}
	flags := 0
	if byob {
		flags = readerFlagBYOB
	}
	return reader, m.brand(reader, sReaderFlags, flags, fRequests+1)
}

func (m *realm) newDefaultReader(stream js.Value, obj js.Value) error {
	if !m.isReadableStream(stream) {
		return webidl.InvalidArgType(m.r, "stream", "an instance of ReadableStream", stream)
	}
	if m.isLocked(stream) {
		return m.throwInvalidState("ReadableStream is locked")
	}
	return m.readerInit(obj, stream)
}

func (m *realm) acquireDefaultReader(stream js.Value) (js.Value, error) {
	reader, err := m.newReader(m.defaultReader, false)
	if err != nil {
		return js.Value{}, err
	}
	return reader, m.newDefaultReader(stream, reader)
}

func (m *realm) newBYOBReader(stream, obj js.Value) error {
	if !m.isReadableStream(stream) {
		return webidl.InvalidArgType(m.r, "stream", "an instance of ReadableStream", stream)
	}
	if m.isLocked(stream) {
		return m.throwInvalidState("ReadableStream is locked")
	}
	if s := m.rs(stream); !s.bytes() {
		return webidl.InvalidArgValue(m.r, "stream", stream, "must be a byte stream")
	}
	return m.readerInit(obj, stream)
}

func (m *realm) acquireBYOBReader(stream js.Value) (js.Value, error) {
	reader, err := m.newReader(m.byobReader, true)
	if err != nil {
		return js.Value{}, err
	}
	return reader, m.newBYOBReader(stream, reader)
}

// ── ReadableStreamDefaultController ─────────────────────────────────────────────────────────────

func (m *realm) setupDefaultControllerFromSource(stream, source js.Value, hwm float64, size js.Value) error {
	controller, err := m.defaultController.NewInstance()
	if err != nil {
		return err
	}
	start, err := m.sourceAlgorithm(source, "start", "source.start")
	if err != nil {
		return err
	}
	pull, err := m.sourceAlgorithm(source, "pull", "source.pull")
	if err != nil {
		return err
	}
	cancel, err := m.sourceAlgorithm(source, "cancel", "source.cancel")
	if err != nil {
		return err
	}
	var startResult js.Value
	return m.setupDefaultController(stream, controller, func() (js.Value, error) {
		if start.IsUndefined() {
			return startResult, nil
		}
		return start.Call(source, controller)
	}, pull, cancel, source, hwm, size)
}

// setupDefaultController is SetUpReadableStreamDefaultController; start runs synchronously, and its
// throw is the constructor's.
func (m *realm) setupDefaultController(stream, controller js.Value, start func() (js.Value, error), pull, cancel, this js.Value, hwm float64, size js.Value) error {
	if err := m.brand(controller, sDCFlags, 0, fAlgoThis+1); err != nil {
		return err
	}
	if err := setSlots(controller, slotVal{sHWM, m.r.Number(hwm)}, slotVal{sStream, stream},
		slotVal{sPull, pull}, slotVal{sCancel, cancel}, slotVal{sSize, size}); err != nil {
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
	res, err := start()
	if err != nil {
		return err
	}
	return m.react(res, fnDefaultStarted, fnDefaultStartFailed, controller)
}

// controlled is the controller's view and its stream's, and whether CanCloseOrEnqueue holds.
func (m *realm) controlled(controller js.Value) (dcView, rsView, bool) {
	c := m.dc(controller)
	s := m.rs(c.get(fStream))
	return c, s, !c.closeRequested() && s.state() == stateReadable
}

func (m *realm) defaultCanCloseOrEnqueue(controller js.Value) bool {
	_, _, ok := m.controlled(controller)
	return ok
}

func (m *realm) defaultDesiredSize(controller js.Value) (float64, bool) {
	c := m.dc(controller)
	switch m.rs(c.get(fStream)).state() {
	case stateErrored:
		return 0, false
	case stateClosed:
		return 0, true
	}
	return c.hwm() - c.qTotal(), true
}

// defaultShouldPull is ReadableStreamDefaultControllerShouldCallPull for a controller whose flags
// are flags, reading each slot once: CanCloseOrEnqueue, started, a pending read, the desired size.
func (m *realm) defaultShouldPull(c dcView, flags int) bool {
	if flags&dcCloseRequested != 0 || flags&dcStarted == 0 {
		return false
	}
	return m.streamWantsPull(c, m.rs(c.get(fStream)))
}

// shouldPullIn is defaultShouldPull of a controller whose stream's view is s.
func (m *realm) shouldPullIn(c dcView, s rsView, flags int) bool {
	return flags&(dcCloseRequested|dcStarted) == dcStarted && m.streamWantsPull(c, s)
}

// streamWantsPull is defaultShouldPull past the controller's flags: its stream s is readable, and a
// read is pending or the desired size is positive.
func (m *realm) streamWantsPull(c dcView, s rsView) bool {
	if s.state() != stateReadable {
		return false
	}
	if m.view(s.get(fReader)).num(fReqCount) > 0 {
		return true
	}
	return c.hwm()-c.qTotal() > 0
}

func (m *realm) defaultCallPullIfNeeded(controller js.Value) error {
	return m.pullIfNeeded(m.dc(controller))
}

// pullIfNeeded is ReadableStreamDefaultControllerCallPullIfNeeded.
func (m *realm) pullIfNeeded(c dcView) error {
	flags := c.flags()
	if !m.defaultShouldPull(c, flags) {
		return nil
	}
	return m.pull(c, flags)
}

// pullIfNeededIn is pullIfNeeded of a controller whose stream's view is s.
func (m *realm) pullIfNeededIn(c dcView, s rsView) error {
	flags := c.flags()
	if !m.shouldPullIn(c, s, flags) {
		return nil
	}
	return m.pull(c, flags)
}

// pull is pullIfNeeded's steps once the controller, whose flags are flags, should pull.
func (m *realm) pull(c dcView, flags int) error {
	if flags&dcPulling != 0 {
		c.setFlags(flags | dcPullAgain)
		return nil
	}
	c.setFlags(flags | dcPulling)
	p, err := m.callAlgorithm(c.o, c.get(fAlgorithm), c.o)
	if err != nil {
		return err
	}
	return m.react(p, fnDefaultPulled, fnDefaultPullFailed, c.o)
}

func (m *realm) defaultClearAlgorithms(controller js.Value) error {
	return setSlots(controller, slotVal{sPull, js.Value{}}, slotVal{sCancel, js.Value{}}, slotVal{sSize, js.Value{}})
}

func (m *realm) defaultClose(controller js.Value) error {
	if c, s, ok := m.controlled(controller); ok {
		return m.closeControlled(c, s)
	}
	return nil
}

// closeControlled is ReadableStreamDefaultControllerClose once CanCloseOrEnqueue holds.
func (m *realm) closeControlled(c dcView, s rsView) error {
	c.setCloseRequested()
	if c.qLen() == 0 {
		if err := m.defaultClearAlgorithms(c.o); err != nil {
			return err
		}
		return m.closeStream(s.o)
	}
	return nil
}

func (m *realm) defaultEnqueue(controller, chunk js.Value) error {
	if c, s, ok := m.controlled(controller); ok {
		return m.enqueueControlled(c, s, chunk)
	}
	return nil
}

// enqueueControlled is ReadableStreamDefaultControllerEnqueue once CanCloseOrEnqueue holds.
func (m *realm) enqueueControlled(c dcView, s rsView, chunk js.Value) error {
	if reader := m.view(s.get(fReader)); reader.num(fReqCount) > 0 {
		if err := m.fulfill(reader, chunk, false); err != nil {
			return err
		}
	} else {
		size, err := sizeOf(c.get(fSize), chunk)
		if err == nil {
			err = c.qEnqueue(chunk, size)
		}
		if err != nil {
			e, ok := thrown(err)
			if !ok {
				return err
			}
			if err := m.defaultError(c.o, e); err != nil {
				return err
			}
			return m.r.Throw(e)
		}
	}
	return m.pullIfNeededIn(c, s)
}

func (m *realm) defaultError(controller, e js.Value) error {
	stream := field(controller, fStream)
	s := m.rs(stream)
	if s.state() != stateReadable {
		return nil
	}
	if err := m.qReset(controller); err != nil {
		return err
	}
	if err := m.defaultClearAlgorithms(controller); err != nil {
		return err
	}
	return m.errorStream(stream, e)
}

func (m *realm) defaultCancelSteps(controller, reason js.Value) (js.Value, error) {
	if err := m.qReset(controller); err != nil {
		return js.Value{}, err
	}
	res, err := m.callAlgorithm(controller, slot(controller, sCancel), reason)
	if err != nil {
		return js.Value{}, err
	}
	return res, m.defaultClearAlgorithms(controller)
}

func (m *realm) defaultPullSteps(controller, req js.Value) error {
	c := m.dc(controller)
	if c.qLen() > 0 {
		chunk, err := c.qDequeue()
		if err != nil {
			return err
		}
		if c.closeRequested() && c.qLen() == 0 {
			if err := m.defaultClearAlgorithms(controller); err != nil {
				return err
			}
			if err := m.closeStream(c.get(fStream)); err != nil {
				return err
			}
		} else if err := m.pullIfNeeded(c); err != nil {
			return err
		}
		return m.runRequest(req, reqChunk, chunk)
	}
	if err := m.addRequest(c.get(fStream), req); err != nil {
		return err
	}
	return m.pullIfNeeded(c)
}

// ── ReadableByteStreamController ────────────────────────────────────────────────────────────────

type byteEntry struct{ off, n int }

// pullInto is a pull-into descriptor's numbers; its buffer and view constructor are the entry at the
// same index of the controller's pending slot, a [buffer, ctor] array.
type pullInto struct {
	bufferByteLength, byteOffset, byteLength, bytesFilled, minimumFill, elementSize int
	readerType                                                                      int
}

const (
	readerNone = iota
	readerDefault
	readerBYOB
)

// A byte controller's queue is the sQueue array of its entries' buffer, offset and length, three
// elements an entry (no array made per chunk), and its pending pull-into descriptors the sPending
// array of [buffer, constructor, then the numbers of a pullInto] ones.

const pullIntoFields = 7

// pullIntoValues is d's numbers, in the order of the entry's slots from index 2 on.
func (m *realm) pullIntoValues(d pullInto) [pullIntoFields]js.Value {
	r := m.r
	return [pullIntoFields]js.Value{r.Number(float64(d.bufferByteLength)), r.Number(float64(d.byteOffset)), r.Number(float64(d.byteLength)),
		r.Number(float64(d.bytesFilled)), r.Number(float64(d.minimumFill)), r.Number(float64(d.elementSize)), r.Number(float64(d.readerType))}
}

func (m *realm) pendingLen(controller js.Value) int { return m.length(slot(controller, sPending)) }

func (m *realm) numAt(a js.Value, i int) int {
	f, _ := m.index(a, i).ToNumber()
	return int(f)
}

// pendingView is the descriptor at an index of the pending array: a field is read when asked for.
type pendingView struct {
	m *realm
	e js.Value
}

const (
	piBufferByteLength = 2 + iota
	piByteOffset
	piByteLength
	piBytesFilled
	piMinimumFill
	piElementSize
	piReaderType
)

func (m *realm) pendingAt(controller js.Value, i int) pendingView {
	return pendingView{m, m.index(slot(controller, sPending), i)}
}

func (p pendingView) at(f int) int { return p.m.numAt(p.e, f) }

func (p pendingView) set(f, v int) error {
	return p.e.SetIndex(int64(f), p.m.r.Number(float64(v)))
}

func (p pendingView) bufferByteLength() int { return p.at(piBufferByteLength) }
func (p pendingView) byteOffset() int       { return p.at(piByteOffset) }
func (p pendingView) byteLength() int       { return p.at(piByteLength) }
func (p pendingView) bytesFilled() int      { return p.at(piBytesFilled) }
func (p pendingView) minimumFill() int      { return p.at(piMinimumFill) }
func (p pendingView) elementSize() int      { return p.at(piElementSize) }
func (p pendingView) readerType() int       { return p.at(piReaderType) }

// pullInto is every number of the descriptor.
func (p pendingView) pullInto() pullInto {
	return pullInto{bufferByteLength: p.bufferByteLength(), byteOffset: p.byteOffset(), byteLength: p.byteLength(),
		bytesFilled: p.bytesFilled(), minimumFill: p.minimumFill(), elementSize: p.elementSize(), readerType: p.readerType()}
}

// headEntry is the queue's first entry: its buffer, offset and length.
func (m *realm) headEntry(controller js.Value) (js.Value, byteEntry) {
	q := field(controller, fQueue)
	return m.index(q, 0), byteEntry{m.numAt(q, 1), m.numAt(q, 2)}
}

func (m *realm) setHeadEntry(controller js.Value, e byteEntry) error {
	q := field(controller, fQueue)
	if err := q.SetIndex(1, m.r.Number(float64(e.off))); err != nil {
		return err
	}
	return q.SetIndex(2, m.r.Number(float64(e.n)))
}

// shiftEntry removes the queue's first entry, and returns its buffer, offset and length.
func (m *realm) shiftEntry(controller js.Value) (js.Value, byteEntry, error) {
	buf, e := m.headEntry(controller)
	return buf, e, m.dropHeadEntry(controller)
}

// dropHeadEntry removes the queue's first entry.
func (m *realm) dropHeadEntry(controller js.Value) error {
	q := field(controller, fQueue)
	for range 3 {
		if _, err := m.shift(q); err != nil {
			return err
		}
	}
	return nil
}

func (m *realm) setupByteControllerFromSource(stream, source js.Value, hwm float64) error {
	controller, err := m.byteController.NewInstance()
	if err != nil {
		return err
	}
	start, err := m.sourceAlgorithm(source, "start", "source.start")
	if err != nil {
		return err
	}
	pull, err := m.sourceAlgorithm(source, "pull", "source.pull")
	if err != nil {
		return err
	}
	cancel, err := m.sourceAlgorithm(source, "cancel", "source.cancel")
	if err != nil {
		return err
	}
	auto := 0
	if source.IsObject() {
		a, err := source.Get("autoAllocateChunkSize")
		if err != nil {
			return err
		}
		if !a.IsUndefined() {
			n, err := webidl.UnsignedLongLong(m.r, a, true, "source.autoAllocateChunkSize")
			if err != nil {
				return err
			}
			if n == 0 {
				return webidl.InvalidArgValue(m.r, "source.autoAllocateChunkSize", a, "must be greater than 0")
			}
			auto = int(n)
		}
	}
	return m.setupByteController(stream, controller, func() (js.Value, error) {
		if start.IsUndefined() {
			return js.Value{}, nil
		}
		return start.Call(source, controller)
	}, pull, cancel, source, hwm, auto)
}

func (m *realm) setupByteController(stream, controller js.Value, start func() (js.Value, error), pull, cancel, this js.Value, hwm float64, auto int) error {
	m.rs(stream).setBit(rsBytes, true)
	q, err := m.r.NewArray()
	if err != nil {
		return err
	}
	pend, err := m.r.NewArray()
	if err != nil {
		return err
	}
	null, err := m.r.ToValue(nil)
	if err != nil {
		return err
	}
	if err := m.brand(controller, sBCFlags, 0, fAlgoThis+1); err != nil {
		return err
	}
	if err := setSlots(controller, slotVal{sHWM, m.r.Number(hwm)}, slotVal{sAuto, m.r.Number(float64(auto))},
		slotVal{sBTotal, m.r.Number(0)}, slotVal{sStream, stream}, slotVal{sPull, pull}, slotVal{sCancel, cancel}, slotVal{sQueue, q},
		slotVal{sPending, pend}, slotVal{sByobRequest, null}); err != nil {
		return err
	}
	if err := setField(controller, fAlgoThis, this); err != nil {
		return err
	}
	if err := setField(stream, fController, controller); err != nil {
		return err
	}
	res, err := start()
	if err != nil {
		return err
	}
	return m.react(res, fnByteStarted, fnByteStartFailed, controller)
}

func (m *realm) byteStream(controller js.Value) (js.Value, rsView) {
	stream := field(controller, fStream)
	s := m.rs(stream)
	return stream, s
}

func (m *realm) byteDesiredSize(controller js.Value) (float64, bool) {
	_, s := m.byteStream(controller)
	switch s.state() {
	case stateErrored:
		return 0, false
	case stateClosed:
		return 0, true
	}
	c := m.bc(controller)
	return c.hwm() - float64(c.total()), true
}

func (m *realm) byteShouldPull(controller js.Value) bool {
	stream, s := m.byteStream(controller)
	c := m.bc(controller)
	if s.state() != stateReadable || c.closeRequested() || !c.started() {
		return false
	}
	if m.hasReader(stream, false) && m.numRequests(stream) > 0 {
		return true
	}
	if m.hasReader(stream, true) && m.numRequests(stream) > 0 {
		return true
	}
	d, _ := m.byteDesiredSize(controller)
	return d > 0
}

func (m *realm) byteCallPullIfNeeded(controller js.Value) error {
	if !m.byteShouldPull(controller) {
		return nil
	}
	c := m.bc(controller)
	if c.pulling() {
		c.setPullAgain(true)
		return nil
	}
	c.setPulling(true)
	p, err := m.callAlgorithm(controller, field(controller, fAlgorithm), controller)
	if err != nil {
		return err
	}
	return m.react(p, fnBytePulled, fnBytePullFailed, controller)
}

func (m *realm) byteClearAlgorithms(controller js.Value) error {
	return setSlots(controller, slotVal{sPull, js.Value{}}, slotVal{sCancel, js.Value{}})
}

func (m *realm) byteClearPending(controller js.Value) error {
	if err := m.byteInvalidateRequest(controller); err != nil {
		return err
	}
	pend, err := m.r.NewArray()
	if err != nil {
		return err
	}
	return setSlot(controller, sPending, pend)
}

func (m *realm) byteResetQueue(controller js.Value) error {
	q, err := m.r.NewArray()
	if err != nil {
		return err
	}
	if err := m.setNum(controller, sBTotal, 0); err != nil {
		return err
	}
	return setField(controller, fQueue, q)
}

func (m *realm) byteInvalidateRequest(controller js.Value) error {
	req := slot(controller, sByobRequest)
	if req.IsNull() || req.IsUndefined() {
		return nil
	}
	if err := setSlots(req, slotVal{sController, js.Value{}}); err != nil {
		return err
	}
	null, err := m.r.ToValue(nil)
	if err != nil {
		return err
	}
	if err := setSlot(req, sView, null); err != nil {
		return err
	}
	return setSlot(controller, sByobRequest, null)
}

func (m *realm) pendingParts(controller js.Value, i int) (buffer, ctor js.Value) {
	e := m.index(slot(controller, sPending), i)
	return m.index(e, 0), m.index(e, 1)
}

func (m *realm) setPendingBuffer(controller js.Value, i int, buffer js.Value) error {
	return m.index(slot(controller, sPending), i).SetIndex(0, buffer)
}

func (m *realm) pushPending(controller js.Value, d pullInto, buffer, ctor js.Value) error {
	n := m.pullIntoValues(d)
	e, err := m.r.NewArray(buffer, ctor, n[0], n[1], n[2], n[3], n[4], n[5], n[6])
	if err != nil {
		return err
	}
	return m.push(slot(controller, sPending), e)
}

func (m *realm) shiftPending(controller js.Value) (pullInto, js.Value, js.Value, error) {
	e, err := m.shift(slot(controller, sPending))
	if err != nil {
		return pullInto{}, js.Value{}, js.Value{}, err
	}
	return pendingView{m, e}.pullInto(), m.index(e, 0), m.index(e, 1), nil
}

func (m *realm) byteClose(controller js.Value) error {
	stream, s := m.byteStream(controller)
	c := m.bc(controller)
	if c.closeRequested() || s.state() != stateReadable {
		return nil
	}
	if c.total() > 0 {
		c.setCloseRequested()
		return nil
	}
	if m.pendingLen(controller) > 0 {
		first := m.pendingAt(controller, 0)
		if first.bytesFilled()%first.elementSize() != 0 {
			e := m.invalidState("Partial read")
			if err := m.byteError(controller, e); err != nil {
				return err
			}
			return m.r.Throw(e)
		}
	}
	if err := m.byteClearAlgorithms(controller); err != nil {
		return err
	}
	return m.closeStream(stream)
}

func (m *realm) byteEnqueue(controller, chunk js.Value) error {
	stream, s := m.byteStream(controller)
	c := m.bc(controller)
	if c.closeRequested() || s.state() != stateReadable {
		return nil
	}
	buffer, off, n, err := m.viewParts(chunk)
	if err != nil {
		return err
	}
	if m.isDetached(buffer) {
		return m.throwInvalidState("Viewed ArrayBuffer is detached")
	}
	transferred, err := m.transferBuffer(buffer)
	if err != nil {
		return err
	}
	if m.pendingLen(controller) > 0 {
		pbuf, _ := m.pendingParts(controller, 0)
		if m.isDetached(pbuf) {
			return m.throwInvalidState("The BYOB request's buffer has been detached and so cannot be filled with an enqueued chunk")
		}
		if err := m.byteInvalidateRequest(controller); err != nil {
			return err
		}
		nb, err := m.transferBuffer(pbuf)
		if err != nil {
			return err
		}
		if err := m.setPendingBuffer(controller, 0, nb); err != nil {
			return err
		}
		if m.pendingAt(controller, 0).readerType() == readerNone {
			if err := m.byteEnqueueDetachedPullInto(controller); err != nil {
				return err
			}
		}
	}
	switch {
	case m.hasReader(stream, false):
		if err := m.byteProcessReadRequestsUsingQueue(controller); err != nil {
			return err
		}
		if m.numRequests(stream) == 0 {
			if err := m.byteEnqueueChunk(controller, transferred, off, n); err != nil {
				return err
			}
		} else {
			if m.pendingLen(controller) > 0 {
				if _, _, _, err := m.shiftPending(controller); err != nil {
					return err
				}
			}
			view, err := m.newView(m.uint8Array, transferred, off, n)
			if err != nil {
				return err
			}
			if err := m.fulfillRequest(stream, view, false); err != nil {
				return err
			}
		}
	case m.hasReader(stream, true):
		if err := m.byteEnqueueChunk(controller, transferred, off, n); err != nil {
			return err
		}
		if err := m.byteProcessPullIntosUsingQueue(controller); err != nil {
			return err
		}
	default:
		if err := m.byteEnqueueChunk(controller, transferred, off, n); err != nil {
			return err
		}
	}
	return m.byteCallPullIfNeeded(controller)
}

func (m *realm) byteEnqueueChunk(controller, buffer js.Value, off, n int) error {
	q := field(controller, fQueue)
	for _, v := range [3]js.Value{buffer, m.r.Number(float64(off)), m.r.Number(float64(n))} {
		if err := m.push(q, v); err != nil {
			return err
		}
	}
	c := m.bc(controller)
	return c.setTotal(c.total() + n)
}

func (m *realm) byteEnqueueClonedChunk(controller, buffer js.Value, off, n int) error {
	clone, err := m.r.New(m.arrayBuffer, m.r.Number(float64(n)))
	if err != nil {
		e, ok := thrown(err)
		if !ok {
			return err
		}
		if err := m.byteError(controller, e); err != nil {
			return err
		}
		return m.r.Throw(e)
	}
	m.copyBytes(clone, 0, buffer, off, n)
	return m.byteEnqueueChunk(controller, clone, 0, n)
}

func (m *realm) byteEnqueueDetachedPullInto(controller js.Value) error {
	first := m.pendingAt(controller, 0)
	if filled := first.bytesFilled(); filled > 0 {
		buf, _ := m.pendingParts(controller, 0)
		if err := m.byteEnqueueClonedChunk(controller, buf, first.byteOffset(), filled); err != nil {
			return err
		}
	}
	if _, _, _, err := m.shiftPending(controller); err != nil {
		return err
	}
	return nil
}

func (m *realm) byteError(controller, e js.Value) error {
	stream, s := m.byteStream(controller)
	if s.state() != stateReadable {
		return nil
	}
	if err := m.byteClearPending(controller); err != nil {
		return err
	}
	if err := m.byteResetQueue(controller); err != nil {
		return err
	}
	if err := m.byteClearAlgorithms(controller); err != nil {
		return err
	}
	return m.errorStream(stream, e)
}

// byteFillHeadPullInto is ReadableByteStreamControllerFillHeadPullIntoDescriptor.
func (m *realm) byteFillHeadPullInto(controller js.Value, size int) error {
	head := m.pendingAt(controller, 0)
	return head.set(piBytesFilled, head.bytesFilled()+size)
}

// byteFillPullIntoFromQueue is ReadableByteStreamControllerFillPullIntoDescriptorFromQueue for the
// descriptor at index i.
func (m *realm) byteFillPullIntoFromQueue(controller js.Value, i int) (bool, error) {
	c := m.bc(controller)
	p := m.pendingAt(controller, i)
	d := pullInto{byteOffset: p.byteOffset(), byteLength: p.byteLength(), bytesFilled: p.bytesFilled(), minimumFill: p.minimumFill(), elementSize: p.elementSize()}
	total := c.total()
	maxBytesToCopy := min(total, d.byteLength-d.bytesFilled)
	maxBytesFilled := d.bytesFilled + maxBytesToCopy
	totalBytesToCopyRemaining := maxBytesToCopy
	ready := false
	remainderBytes := maxBytesFilled % d.elementSize
	maxAlignedBytes := maxBytesFilled - remainderBytes
	if maxAlignedBytes >= d.minimumFill {
		totalBytesToCopyRemaining = maxAlignedBytes - d.bytesFilled
		ready = true
	}
	dst, _ := m.pendingParts(controller, i)
	for totalBytesToCopyRemaining > 0 {
		headBuf, head := m.headEntry(controller)
		bytesToCopy := min(totalBytesToCopyRemaining, head.n)
		destStart := d.byteOffset + d.bytesFilled
		m.copyBytes(dst, destStart, headBuf, head.off, bytesToCopy)
		if head.n == bytesToCopy {
			if err := m.dropHeadEntry(controller); err != nil {
				return false, err
			}
		} else {
			head.off += bytesToCopy
			head.n -= bytesToCopy
			if err := m.setHeadEntry(controller, head); err != nil {
				return false, err
			}
		}
		total -= bytesToCopy
		d.bytesFilled += bytesToCopy
		totalBytesToCopyRemaining -= bytesToCopy
	}
	if err := c.setTotal(total); err != nil {
		return false, err
	}
	return ready, p.set(piBytesFilled, d.bytesFilled)
}

func (m *realm) byteHandleQueueDrain(controller js.Value) error {
	c := m.bc(controller)
	stream, _ := m.byteStream(controller)
	if c.total() == 0 && c.closeRequested() {
		if err := m.byteClearAlgorithms(controller); err != nil {
			return err
		}
		return m.closeStream(stream)
	}
	return m.byteCallPullIfNeeded(controller)
}

func (m *realm) byteProcessPullIntosUsingQueue(controller js.Value) error {
	c := m.bc(controller)
	for m.pendingLen(controller) > 0 {
		if c.total() == 0 {
			return nil
		}
		ready, err := m.byteFillPullIntoFromQueue(controller, 0)
		if err != nil {
			return err
		}
		if ready {
			d, buf, ctor, err := m.shiftPending(controller)
			if err != nil {
				return err
			}
			stream, _ := m.byteStream(controller)
			if err := m.byteCommitPullInto(stream, d, buf, ctor); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *realm) byteProcessReadRequestsUsingQueue(controller js.Value) error {
	stream, _ := m.byteStream(controller)
	c := m.bc(controller)
	for m.numRequests(stream) > 0 {
		if c.total() == 0 {
			return nil
		}
		req, err := m.shiftRequest(stream)
		if err != nil {
			return err
		}
		if err := m.byteFillReadRequestFromQueue(controller, req); err != nil {
			return err
		}
	}
	return nil
}

func (m *realm) byteFillReadRequestFromQueue(controller, req js.Value) error {
	c := m.bc(controller)
	buf, e, err := m.shiftEntry(controller)
	if err != nil {
		return err
	}
	if err := c.setTotal(c.total() - e.n); err != nil {
		return err
	}
	if err := m.byteHandleQueueDrain(controller); err != nil {
		return err
	}
	view, err := m.newView(m.uint8Array, buf, e.off, e.n)
	if err != nil {
		return err
	}
	err = m.runRequest(req, reqChunk, view)
	return err
}

// byteConvertPullInto is ReadableByteStreamControllerConvertPullIntoDescriptor.
func (m *realm) byteConvertPullInto(d pullInto, buf, ctor js.Value) (js.Value, error) {
	nb, err := m.transferBuffer(buf)
	if err != nil {
		return js.Value{}, err
	}
	return m.newView(ctor, nb, d.byteOffset, d.bytesFilled/d.elementSize)
}

func (m *realm) byteCommitPullInto(stream js.Value, d pullInto, buf, ctor js.Value) error {
	s := m.rs(stream)
	done := s.state() == stateClosed
	view, err := m.byteConvertPullInto(d, buf, ctor)
	if err != nil {
		return err
	}
	return m.fulfillRequest(stream, view, done)
}

func (m *realm) byteGetBYOBRequest(controller js.Value) (js.Value, error) {
	req := slot(controller, sByobRequest)
	if (req.IsNull() || req.IsUndefined()) && m.pendingLen(controller) > 0 {
		d := m.pendingAt(controller, 0)
		buf, _ := m.pendingParts(controller, 0)
		view, err := m.newView(m.uint8Array, buf, d.byteOffset()+d.bytesFilled(), d.byteLength()-d.bytesFilled())
		if err != nil {
			return js.Value{}, err
		}
		if req, err = m.newBYOBRequest(); err != nil {
			return js.Value{}, err
		}
		if err := setSlots(req, slotVal{sController, controller}, slotVal{sView, view}); err != nil {
			return js.Value{}, err
		}
		if err := setSlot(controller, sByobRequest, req); err != nil {
			return js.Value{}, err
		}
	}
	return req, nil
}

func (m *realm) bytePullInto(controller, view, req js.Value, minimum int) error {
	stream, s := m.byteStream(controller)
	c := m.bc(controller)
	elementSize := 1
	ctor := m.dataView
	if t, size, ok := m.typedArrayKind(view); ok {
		ctor, elementSize = t, size
	}
	minimumFill := minimum * elementSize
	buf, off, n, err := m.viewParts(view)
	if err != nil {
		return err
	}
	transferred, err := m.transferBuffer(buf)
	if err != nil {
		e, ok := thrown(err)
		if !ok {
			return err
		}
		err = m.runRequest(req, reqError, e)
		return err
	}
	d := pullInto{
		bufferByteLength: m.byteLength(transferred), byteOffset: off, byteLength: n,
		minimumFill: minimumFill, elementSize: elementSize, readerType: readerBYOB,
	}
	if m.pendingLen(controller) > 0 {
		if err := m.pushPending(controller, d, transferred, ctor); err != nil {
			return err
		}
		return m.addRequest(stream, req)
	}
	if s.state() == stateClosed {
		empty, err := m.newView(ctor, transferred, off, 0)
		if err != nil {
			return err
		}
		err = m.runRequest(req, reqClose, empty)
		return err
	}
	if c.total() > 0 {
		if err := m.pushPending(controller, d, transferred, ctor); err != nil {
			return err
		}
		i := m.pendingLen(controller) - 1
		ready, err := m.byteFillPullIntoFromQueue(controller, i)
		if err != nil {
			return err
		}
		if ready {
			d, buf, ctor, err := m.shiftPending(controller)
			if err != nil {
				return err
			}
			if err := m.byteHandleQueueDrain(controller); err != nil {
				return err
			}
			view, err := m.byteConvertPullInto(d, buf, ctor)
			if err != nil {
				return err
			}
			err = m.runRequest(req, reqChunk, view)
			return err
		}
		if err := slot(controller, sPending).Set("length", i); err != nil {
			return err
		}
		if c.closeRequested() {
			e := m.invalidState("Partial read")
			if err := m.byteError(controller, e); err != nil {
				return err
			}
			err := m.runRequest(req, reqError, e)
			return err
		}
	}
	if err := m.pushPending(controller, d, transferred, ctor); err != nil {
		return err
	}
	if err := m.addRequest(stream, req); err != nil {
		return err
	}
	return m.byteCallPullIfNeeded(controller)
}

func (m *realm) byteRespondInClosedState(controller js.Value) error {
	if m.pendingAt(controller, 0).readerType() == readerNone {
		if _, _, _, err := m.shiftPending(controller); err != nil {
			return err
		}
	}
	stream, _ := m.byteStream(controller)
	if m.hasReader(stream, true) {
		for m.numRequests(stream) > 0 {
			d, buf, ctor, err := m.shiftPending(controller)
			if err != nil {
				return err
			}
			if err := m.byteCommitPullInto(stream, d, buf, ctor); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *realm) byteRespondInReadableState(controller js.Value, bytesWritten int) error {
	if err := m.byteFillHeadPullInto(controller, bytesWritten); err != nil {
		return err
	}
	first := m.pendingAt(controller, 0)
	if first.readerType() == readerNone {
		if err := m.byteEnqueueDetachedPullInto(controller); err != nil {
			return err
		}
		return m.byteProcessPullIntosUsingQueue(controller)
	}
	if first.bytesFilled() < first.minimumFill() {
		return nil
	}
	d, buf, ctor, err := m.shiftPending(controller)
	if err != nil {
		return err
	}
	remainder := d.bytesFilled % d.elementSize
	if remainder > 0 {
		end := d.byteOffset + d.bytesFilled
		if err := m.byteEnqueueClonedChunk(controller, buf, end-remainder, remainder); err != nil {
			return err
		}
	}
	d.bytesFilled -= remainder
	stream, _ := m.byteStream(controller)
	if err := m.byteCommitPullInto(stream, d, buf, ctor); err != nil {
		return err
	}
	return m.byteProcessPullIntosUsingQueue(controller)
}

func (m *realm) byteRespondInternal(controller js.Value, bytesWritten int) error {
	_, s := m.byteStream(controller)
	if err := m.byteInvalidateRequest(controller); err != nil {
		return err
	}
	if s.state() == stateClosed {
		if err := m.byteRespondInClosedState(controller); err != nil {
			return err
		}
	} else if err := m.byteRespondInReadableState(controller, bytesWritten); err != nil {
		return err
	}
	return m.byteCallPullIfNeeded(controller)
}

func (m *realm) byteRespond(controller js.Value, bytesWritten int) error {
	_, s := m.byteStream(controller)
	first := m.pendingAt(controller, 0)
	if s.state() == stateClosed {
		if bytesWritten != 0 {
			return webidl.Coded(m.r, "TypeError", "ERR_INVALID_ARG_VALUE", "The argument 'bytesWritten' is invalid. Received %d", bytesWritten)
		}
	} else {
		if bytesWritten == 0 {
			return webidl.Coded(m.r, "TypeError", "ERR_INVALID_ARG_VALUE", "The argument 'bytesWritten' is invalid. Received %d", bytesWritten)
		}
		if first.bytesFilled()+bytesWritten > first.byteLength() {
			return webidl.Coded(m.r, "RangeError", "ERR_INVALID_ARG_VALUE", "The argument 'bytesWritten' is invalid. Received %d", bytesWritten)
		}
	}
	buf, _ := m.pendingParts(controller, 0)
	nb, err := m.transferBuffer(buf)
	if err != nil {
		return err
	}
	if err := m.setPendingBuffer(controller, 0, nb); err != nil {
		return err
	}
	return m.byteRespondInternal(controller, bytesWritten)
}

// bytesWritten is respond's argument as node's readableByteStreamControllerRespond checks it, with
// no conversion first: 0 in a closed stream; else truthy, and within the view. Past those checks a
// value node would carry on with (a negative or fractional one, a string) gets the [EnforceRange]
// unsigned long long conversion.
func (m *realm) bytesWritten(controller, v js.Value) (int, error) {
	_, s := m.byteStream(controller)
	if s.state() == stateClosed {
		if f, _ := v.ToNumber(); v.IsNumber() && f == 0 {
			return 0, nil
		}
		return 0, webidl.InvalidArgValue(m.r, "bytesWritten", v, "is invalid")
	}
	if !v.ToBoolean() {
		return 0, webidl.InvalidArgValue(m.r, "bytesWritten", v, "is invalid")
	}
	f, err := v.ToNumber()
	if err != nil {
		return 0, err
	}
	if first := m.pendingAt(controller, 0); float64(first.bytesFilled())+f > float64(first.byteLength()) {
		return 0, webidl.Coded(m.r, "RangeError", "ERR_INVALID_ARG_VALUE", "The argument 'bytesWritten' is invalid. Received %s",
			webidl.Inspect(m.r, v))
	}
	n, err := webidl.UnsignedLongLong(m.r, m.val(f), true, "bytesWritten")
	return int(n), err
}

func (m *realm) byteRespondWithNewView(controller, view js.Value) error {
	_, s := m.byteStream(controller)
	first := m.pendingAt(controller, 0)
	vbuf, voff, vlen, err := m.viewParts(view)
	if err != nil {
		return err
	}
	if s.state() == stateClosed {
		if vlen != 0 {
			return m.throwInvalidState("View is not zero-length")
		}
	} else if vlen == 0 {
		return m.throwInvalidState("View is zero-length")
	}
	if first.byteOffset()+first.bytesFilled() != voff {
		return m.r.Throw(m.coded("RangeError", "ERR_INVALID_ARG_VALUE", "The argument 'view' is invalid."))
	}
	if first.bufferByteLength() != m.byteLength(vbuf) {
		return m.r.Throw(m.invalidStateRange("The buffer size is invalid"))
	}
	if first.bytesFilled()+vlen > first.byteLength() {
		return m.r.Throw(m.coded("RangeError", "ERR_INVALID_ARG_VALUE", "The argument 'view' is invalid."))
	}
	nb, err := m.transferBuffer(vbuf)
	if err != nil {
		return err
	}
	if err := m.setPendingBuffer(controller, 0, nb); err != nil {
		return err
	}
	return m.byteRespondInternal(controller, vlen)
}

func (m *realm) byteCancelSteps(controller, reason js.Value) (js.Value, error) {
	if err := m.byteClearPending(controller); err != nil {
		return js.Value{}, err
	}
	if err := m.byteResetQueue(controller); err != nil {
		return js.Value{}, err
	}
	res, err := m.callAlgorithm(controller, slot(controller, sCancel), reason)
	if err != nil {
		return js.Value{}, err
	}
	return res, m.byteClearAlgorithms(controller)
}

func (m *realm) bytePullSteps(controller, req js.Value) error {
	stream, _ := m.byteStream(controller)
	c := m.bc(controller)
	if c.total() > 0 {
		return m.byteFillReadRequestFromQueue(controller, req)
	}
	if auto := c.autoAllocate(); auto > 0 {
		buf, err := m.r.New(m.arrayBuffer, m.r.Number(float64(auto)))
		if err != nil {
			e, ok := thrown(err)
			if !ok {
				return err
			}
			err = m.runRequest(req, reqError, e)
			return err
		}
		d := pullInto{bufferByteLength: auto, byteLength: auto, minimumFill: 1, elementSize: 1, readerType: readerDefault}
		if err := m.pushPending(controller, d, buf, m.uint8Array); err != nil {
			return err
		}
	}
	if err := m.addRequest(stream, req); err != nil {
		return err
	}
	return m.byteCallPullIfNeeded(controller)
}

func (m *realm) byteReleaseSteps(controller js.Value) {
	if n := m.pendingLen(controller); n > 0 {
		if err := m.pendingAt(controller, 0).set(piReaderType, readerNone); err != nil {
			return
		}
		if n > 1 {
			pend := slot(controller, sPending)
			if err := pend.Set("length", 1); err != nil {
				return
			}
		}
	}
}

// newBYOBRequest is a ReadableStreamBYOBRequest, its slots yet to be set.
func (m *realm) newBYOBRequest() (js.Value, error) {
	req, err := m.byobRequest.NewInstance()
	if err != nil {
		return js.Value{}, err
	}
	return req, req.SetPrivate(sBYOBBrand, m.r.Number(1))
}

// ── shared functions ────────────────────────────────────────────────────────────────────────────

func (m *realm) readableFns() map[string]js.Func {
	return map[string]js.Func{
		"resolveUndefined": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.resolve(call.Argument(0), js.Value{})
		},
		// rejectWith(promise, ...state, reason) rejects promise with the last argument.
		"rejectWith": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.reject(call.Argument(0), call.Argument(len(call.Arguments)-1))
		},
		// readIntoRequest(promise, kind, value): a BYOB reader's read(view).
		"readIntoRequest": func(call js.FunctionCall) (js.Value, error) {
			p := call.Argument(0)
			k, _ := call.Argument(1).ToInteger()
			if k == reqError {
				return js.Value{}, m.reject(p, call.Argument(2))
			}
			res, err := m.iterResult(call.Argument(2), k == reqClose)
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.resolve(p, res)
		},
		"defaultStarted": func(call js.FunctionCall) (js.Value, error) {
			controller := call.Argument(0)
			m.dc(controller).setStarted()
			return js.Value{}, m.defaultCallPullIfNeeded(controller)
		},
		"defaultStartFailed": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.defaultError(call.Argument(0), call.Argument(1))
		},
		"defaultPulled": func(call js.FunctionCall) (js.Value, error) {
			controller := call.Argument(0)
			c := m.dc(controller)
			c.setPulling(false)
			if c.pullAgain() {
				c.setPullAgain(false)
				return js.Value{}, m.defaultCallPullIfNeeded(controller)
			}
			return js.Value{}, nil
		},
		"defaultPullFailed": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.defaultError(call.Argument(0), call.Argument(1))
		},
		"byteStarted": func(call js.FunctionCall) (js.Value, error) {
			controller := call.Argument(0)
			m.bc(controller).setStarted()
			return js.Value{}, m.byteCallPullIfNeeded(controller)
		},
		"byteStartFailed": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.byteError(call.Argument(0), call.Argument(1))
		},
		"bytePulled": func(call js.FunctionCall) (js.Value, error) {
			controller := call.Argument(0)
			c := m.bc(controller)
			c.setPulling(false)
			if c.pullAgain() {
				c.setPullAgain(false)
				return js.Value{}, m.byteCallPullIfNeeded(controller)
			}
			return js.Value{}, nil
		},
		"bytePullFailed": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.byteError(call.Argument(0), call.Argument(1))
		},
	}
}

// ── interfaces ──────────────────────────────────────────────────────────────────────────────────

func (m *realm) defineReadable() error {
	r := m.r
	var err error
	if m.readableStream, err = m.rawClass("ReadableStream", 0, m.constructReadable); err != nil {
		return err
	}
	rsThis := func(call js.FunctionCall) (js.Value, error) {
		return call.This, webidl.Branded(r, call.This, sRSFlags, "ReadableStream")
	}
	c := m.readableStream
	if err := c.Attribute("locked", func(call js.FunctionCall) (js.Value, error) {
		this, err := rsThis(call)
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(m.isLocked(this))
	}, nil); err != nil {
		return err
	}
	if err := c.Method("cancel", 0, func(call js.FunctionCall) (js.Value, error) {
		if !m.isReadableStream(call.This) {
			return m.rejected(m.invalidThis("ReadableStream"))
		}
		if m.isLocked(call.This) {
			return m.rejected(m.invalidState("ReadableStream is locked"))
		}
		return m.settled(m.cancelStream(call.This, call.Argument(0)))
	}); err != nil {
		return err
	}
	if err := c.RawMethod("getReader", 0, func(c js.RawCall) (js.Raw, error) {
		this := c.Lend(c.This())
		if err := webidl.Branded(r, this, sRSFlags, "ReadableStream"); err != nil {
			return js.Raw{}, err
		}
		opts := c.Lend(c.Arg(0))
		if !webidl.IsDictionary(opts) {
			return js.Raw{}, webidl.InvalidArgType(r, "options", "of type object", opts)
		}
		mode, err := webidl.Dictionary(opts, "mode")
		if err != nil {
			return js.Raw{}, err
		}
		if mode.IsUndefined() {
			return rawOf(m.acquireDefaultReader(this))
		}
		s, err := mode.ToString()
		if err != nil {
			return js.Raw{}, err
		}
		if s != "byob" {
			return js.Raw{}, webidl.InvalidArgValue(r, "options.mode", mode, "is invalid")
		}
		return rawOf(m.acquireBYOBReader(this))
	}); err != nil {
		return err
	}

	// ReadableStreamDefaultReader
	if m.defaultReader, err = m.class("ReadableStreamDefaultReader", 1, func(call js.FunctionCall) (any, error) {
		if err := m.brand(call.This, sReaderFlags, 0, fRequests+1); err != nil {
			return nil, err
		}
		return nil, m.newDefaultReader(call.Argument(0), call.This)
	}); err != nil {
		return err
	}
	if err := m.defaultReader.RawMethod("read", 0, func(c js.RawCall) (js.Raw, error) {
		this := c.Lend(c.This())
		reader := m.view(this)
		if !this.HasPrivate(sReaderFlags) || reader.flags()&readerFlagBYOB != 0 {
			return rawOf(m.rejected(m.invalidThis("ReadableStreamDefaultReader")))
		}
		stream := reader.get(fStream)
		if stream.IsUndefined() {
			return rawOf(m.rejected(m.invalidState("The reader is not attached to a stream")))
		}
		p, err := m.newPromise()
		if err != nil {
			return js.Raw{}, err
		}
		if err := m.readStream(stream, p); err != nil {
			return rawOf(m.rejectedWith(err))
		}
		return p.Raw(), nil
	}); err != nil {
		return err
	}
	if err := m.defineReaderCommon(m.defaultReader, "ReadableStreamDefaultReader", false); err != nil {
		return err
	}

	// ReadableStreamBYOBReader
	if m.byobReader, err = m.class("ReadableStreamBYOBReader", 1, func(call js.FunctionCall) (any, error) {
		if err := m.brand(call.This, sReaderFlags, readerFlagBYOB, fRequests+1); err != nil {
			return nil, err
		}
		return nil, m.newBYOBReader(call.Argument(0), call.This)
	}); err != nil {
		return err
	}
	if err := m.byobReader.Method("read", 1, func(call js.FunctionCall) (js.Value, error) {
		if !call.This.HasPrivate(sReaderFlags) || !m.isBYOBReader(call.This) {
			return m.rejected(m.invalidThis("ReadableStreamBYOBReader"))
		}
		return m.settled(m.byobRead(call.This, call.Argument(0), call.Argument(1)))
	}); err != nil {
		return err
	}
	if err := m.defineReaderCommon(m.byobReader, "ReadableStreamBYOBReader", true); err != nil {
		return err
	}

	// ReadableStreamDefaultController
	if m.defaultController, err = m.class("ReadableStreamDefaultController", 0, nil); err != nil {
		return err
	}
	dcThis := func(call js.FunctionCall) error {
		err := webidl.Branded(r, call.This, sDCFlags, "ReadableStreamDefaultController")
		return err
	}
	dco := m.defaultController
	if err := dco.Attribute("desiredSize", func(call js.FunctionCall) (js.Value, error) {
		if err := dcThis(call); err != nil {
			return js.Value{}, err
		}
		d, ok := m.defaultDesiredSize(call.This)
		if !ok {
			return r.ToValue(nil)
		}
		return r.ToValue(d)
	}, nil); err != nil {
		return err
	}
	if err := dco.RawMethod("close", 0, func(c js.RawCall) (js.Raw, error) {
		this := c.Lend(c.This())
		if err := webidl.Branded(r, this, sDCFlags, "ReadableStreamDefaultController"); err != nil {
			return js.Raw{}, err
		}
		ctl, s, ok := m.controlled(this)
		if !ok {
			return js.Raw{}, m.throwInvalidState("Controller is already closed")
		}
		return js.Raw{}, m.closeControlled(ctl, s)
	}); err != nil {
		return err
	}
	if err := dco.RawMethod("enqueue", 0, func(c js.RawCall) (js.Raw, error) {
		this := c.Lend(c.This())
		if err := webidl.Branded(r, this, sDCFlags, "ReadableStreamDefaultController"); err != nil {
			return js.Raw{}, err
		}
		ctl, s, ok := m.controlled(this)
		if !ok {
			return js.Raw{}, m.throwInvalidState("Controller is already closed")
		}
		return js.Raw{}, m.enqueueControlled(ctl, s, c.Lend(c.Arg(0)))
	}); err != nil {
		return err
	}
	if err := dco.Method("error", 0, func(call js.FunctionCall) (js.Value, error) {
		if err := dcThis(call); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.defaultError(call.This, call.Argument(0))
	}); err != nil {
		return err
	}

	// ReadableByteStreamController
	if m.byteController, err = m.class("ReadableByteStreamController", 0, nil); err != nil {
		return err
	}
	bcThis := func(call js.FunctionCall) error {
		err := webidl.Branded(r, call.This, sBCFlags, "ReadableByteStreamController")
		return err
	}
	bco := m.byteController
	if err := bco.Attribute("byobRequest", func(call js.FunctionCall) (js.Value, error) {
		if err := bcThis(call); err != nil {
			return js.Value{}, err
		}
		return m.byteGetBYOBRequest(call.This)
	}, nil); err != nil {
		return err
	}
	if err := bco.Attribute("desiredSize", func(call js.FunctionCall) (js.Value, error) {
		if err := bcThis(call); err != nil {
			return js.Value{}, err
		}
		d, ok := m.byteDesiredSize(call.This)
		if !ok {
			return r.ToValue(nil)
		}
		return r.ToValue(d)
	}, nil); err != nil {
		return err
	}
	if err := bco.Method("close", 0, func(call js.FunctionCall) (js.Value, error) {
		if err := bcThis(call); err != nil {
			return js.Value{}, err
		}
		c := m.bc(call.This)
		if c.closeRequested() {
			return js.Value{}, m.throwInvalidState("Controller is already closed")
		}
		if _, s := m.byteStream(call.This); s.state() != stateReadable {
			return js.Value{}, m.throwInvalidState("ReadableStream is already closed")
		}
		return js.Value{}, m.byteClose(call.This)
	}); err != nil {
		return err
	}
	if err := bco.Method("enqueue", 1, func(call js.FunctionCall) (js.Value, error) {
		if err := bcThis(call); err != nil {
			return js.Value{}, err
		}
		chunk := call.Argument(0)
		if !m.isView(chunk) {
			return js.Value{}, webidl.InvalidArgType(r, "chunk", "an instance of ArrayBuffer or ArrayBufferView", chunk)
		}
		buf, _, n, err := m.viewParts(chunk)
		if err != nil {
			return js.Value{}, err
		}
		if n == 0 {
			return js.Value{}, m.throwInvalidState("chunk ArrayBuffer is zero-length or detached")
		}
		if m.byteLength(buf) == 0 {
			return js.Value{}, m.throwInvalidState("chunk ArrayBuffer is zero-length or detached")
		}
		c := m.bc(call.This)
		if c.closeRequested() {
			return js.Value{}, m.throwInvalidState("Controller is already closed")
		}
		if _, s := m.byteStream(call.This); s.state() != stateReadable {
			return js.Value{}, m.throwInvalidState("ReadableStream is already closed")
		}
		return js.Value{}, m.byteEnqueue(call.This, chunk)
	}); err != nil {
		return err
	}
	if err := bco.Method("error", 0, func(call js.FunctionCall) (js.Value, error) {
		if err := bcThis(call); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.byteError(call.This, call.Argument(0))
	}); err != nil {
		return err
	}

	// ReadableStreamBYOBRequest
	if m.byobRequest, err = m.class("ReadableStreamBYOBRequest", 0, nil); err != nil {
		return err
	}
	brThis := func(call js.FunctionCall) error {
		err := webidl.Branded(r, call.This, sBYOBBrand, "ReadableStreamBYOBRequest")
		return err
	}
	if err := m.byobRequest.Attribute("view", func(call js.FunctionCall) (js.Value, error) {
		if err := brThis(call); err != nil {
			return js.Value{}, err
		}
		return slot(call.This, sView), nil
	}, nil); err != nil {
		return err
	}
	if err := m.byobRequest.Method("respond", 1, func(call js.FunctionCall) (js.Value, error) {
		if err := brThis(call); err != nil {
			return js.Value{}, err
		}
		controller := field(call.This, fController)
		if controller.IsUndefined() {
			return js.Value{}, m.throwInvalidState("This BYOB request has been invalidated")
		}
		buf, _, _, err := m.viewParts(slot(call.This, sView))
		if err != nil {
			return js.Value{}, err
		}
		if m.isDetached(buf) {
			return js.Value{}, m.throwInvalidState("Viewed ArrayBuffer is detached")
		}
		n, err := m.bytesWritten(controller, call.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.byteRespond(controller, n)
	}); err != nil {
		return err
	}
	return m.byobRequest.Method("respondWithNewView", 1, func(call js.FunctionCall) (js.Value, error) {
		if err := brThis(call); err != nil {
			return js.Value{}, err
		}
		view := call.Argument(0)
		if !m.isView(view) {
			return js.Value{}, webidl.InvalidArgType(r, "view", "an instance of ArrayBufferView", view)
		}
		controller := field(call.This, fController)
		if controller.IsUndefined() {
			return js.Value{}, m.throwInvalidState("This BYOB request has been invalidated")
		}
		buf, _, _, err := m.viewParts(view)
		if err != nil {
			return js.Value{}, err
		}
		if m.isDetached(buf) {
			return js.Value{}, m.throwInvalidState("Viewed ArrayBuffer is detached")
		}
		return js.Value{}, m.byteRespondWithNewView(controller, view)
	})
}

// defineReaderCommon defines what both readers have after read, in node's order: releaseLock,
// closed and cancel.
func (m *realm) defineReaderCommon(c *webidl.Class, iface string, byob bool) error {
	r := m.r
	check := func(this js.Value) bool {
		return this.HasPrivate(sReaderFlags) && m.isBYOBReader(this) == byob
	}
	if err := c.Method("releaseLock", 0, func(call js.FunctionCall) (js.Value, error) {
		if !check(call.This) {
			return js.Value{}, r.Throw(m.invalidThis(iface))
		}
		if field(call.This, fStream).IsUndefined() {
			return js.Value{}, nil
		}
		return js.Value{}, m.readerRelease(call.This)
	}); err != nil {
		return err
	}
	if err := c.Attribute("closed", func(call js.FunctionCall) (js.Value, error) {
		if !check(call.This) {
			return m.rejected(m.invalidThis(iface))
		}
		return m.closedPromise(call.This)
	}, nil); err != nil {
		return err
	}
	return c.Method("cancel", 0, func(call js.FunctionCall) (js.Value, error) {
		if !check(call.This) {
			return m.rejected(m.invalidThis(iface))
		}
		stream := field(call.This, fStream)
		if stream.IsUndefined() {
			return m.rejected(m.invalidState("The reader is not attached to a stream"))
		}
		return m.settled(m.cancelStream(stream, call.Argument(0)))
	})
}

// byobRead is ReadableStreamBYOBReader.prototype.read(view, options).
func (m *realm) byobRead(reader, view, opts js.Value) (js.Value, error) {
	r := m.r
	if !m.isView(view) {
		return js.Value{}, webidl.InvalidArgType(r, "view", "an instance of ArrayBufferView", view)
	}
	buf, _, n, err := m.viewParts(view)
	if err != nil {
		return js.Value{}, err
	}
	if n == 0 {
		return js.Value{}, m.throwInvalidState("View or Viewed ArrayBuffer is zero-length or detached")
	}
	if m.byteLength(buf) == 0 {
		return js.Value{}, m.throwInvalidState("View or Viewed ArrayBuffer is zero-length or detached")
	}
	if !webidl.IsDictionary(opts) {
		return js.Value{}, webidl.InvalidArgType(r, "options", "of type object", opts)
	}
	minimum := 1
	minV, err := webidl.Dictionary(opts, "min")
	if err != nil {
		return js.Value{}, err
	}
	if !minV.IsUndefined() {
		if !minV.IsNumber() {
			return js.Value{}, webidl.InvalidArgType(r, "options.min", "of type number", minV)
		}
		f, _ := minV.ToNumber()
		if f != math.Trunc(f) {
			return js.Value{}, webidl.InvalidArgValue(r, "options.min", minV, "must be an integer")
		}
		if f <= 0 {
			return js.Value{}, webidl.InvalidArgValue(r, "options.min", minV, "must be greater than 0")
		}
		if e, err := view.Get("BYTES_PER_ELEMENT"); err == nil && !e.IsUndefined() {
			l, err := view.Get("length")
			if err != nil {
				return js.Value{}, err
			}
			lf, _ := l.ToNumber()
			if f > lf {
				return js.Value{}, webidl.Coded(r, "RangeError", "ERR_OUT_OF_RANGE", "The value of \"options.min\" is out of range. It must be <= view.length. Received %s", webidl.Inspect(r, minV))
			}
		} else if f > float64(n) {
			return js.Value{}, webidl.Coded(r, "RangeError", "ERR_OUT_OF_RANGE", "The value of \"options.min\" is out of range. It must be <= view.byteLength. Received %s", webidl.Inspect(r, minV))
		}
		minimum = int(f)
	}
	stream := field(reader, fStream)
	if stream.IsUndefined() {
		return m.rejected(m.invalidState("The reader is not attached to a stream"))
	}
	p, err := m.newPromise()
	if err != nil {
		return js.Value{}, err
	}
	req, err := m.bind(fnReadIntoRequest, 2, p)
	if err != nil {
		return js.Value{}, err
	}
	s := m.rs(stream)
	s.setDisturbed()
	if s.state() == stateErrored {
		err := m.runRequest(req, reqError, slot(stream, sStoredError))
		return p, err
	}
	return p, m.bytePullInto(field(stream, fController), view, req, minimum)
}
