package webstreams

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
)

// createReadable is CreateReadableStream: a stream over algorithms, made without its constructor.
func (m *realm) createReadable(pull, cancel js.Value, hwm float64, size js.Value) (js.Value, error) {
	stream, err := m.newReadableStream(false)
	if err != nil {
		return js.Value{}, err
	}
	controller, err := m.defaultController.NewInstance()
	if err != nil {
		return js.Value{}, err
	}
	return stream, m.setupDefaultController(stream, controller, func() (js.Value, error) { return js.Value{}, nil }, pull, cancel, js.Value{}, hwm, size)
}

// createByteReadable is CreateReadableByteStream.
func (m *realm) createByteReadable(pull, cancel js.Value) (js.Value, error) {
	stream, err := m.newReadableStream(true)
	if err != nil {
		return js.Value{}, err
	}
	controller, err := m.byteController.NewInstance()
	if err != nil {
		return js.Value{}, err
	}
	return stream, m.setupByteController(stream, controller, func() (js.Value, error) { return js.Value{}, nil }, pull, cancel, js.Value{}, 0, 0)
}

// microtask runs fn(id) bound to state as a microtask.
func (m *realm) microtask(id fnID, state ...js.Value) error {
	return m.react(js.Value{}, id, fnNone, state...)
}

// ── tee ─────────────────────────────────────────────────────────────────────────────────────────

// tee slots: "stream", "reader", "branch1", "branch2", "reason1", "reason2", "cancelPromise".

func (m *realm) tee(stream js.Value) (js.Value, error) {
	s := m.rs(stream)
	flags := stTee
	if s.bytes() {
		flags |= stBytes
	}
	state, err := m.newState(flags)
	if err != nil {
		return js.Value{}, err
	}
	st := m.st(state)
	reader, err := m.acquireDefaultReader(stream)
	if err != nil {
		return js.Value{}, err
	}
	cancelPromise, err := m.newPromise()
	if err != nil {
		return js.Value{}, err
	}
	if err := setSlots(state, slotVal{sStream, stream}, slotVal{sReader, reader}, slotVal{sCancelPromise, cancelPromise}); err != nil {
		return js.Value{}, err
	}
	pull1, err := m.bind(fnTeePull, 1, state, m.r.Number(1))
	if err != nil {
		return js.Value{}, err
	}
	pull2, err := m.bind(fnTeePull, 1, state, m.r.Number(2))
	if err != nil {
		return js.Value{}, err
	}
	cancel1, err := m.bind(fnTeeCancel, 1, state, m.r.Number(1))
	if err != nil {
		return js.Value{}, err
	}
	cancel2, err := m.bind(fnTeeCancel, 1, state, m.r.Number(2))
	if err != nil {
		return js.Value{}, err
	}
	var b1, b2 js.Value
	if st.bytes() {
		if b1, err = m.createByteReadable(pull1, cancel1); err != nil {
			return js.Value{}, err
		}
		if b2, err = m.createByteReadable(pull2, cancel2); err != nil {
			return js.Value{}, err
		}
	} else {
		if b1, err = m.createReadable(pull1, cancel1, 1, js.Value{}); err != nil {
			return js.Value{}, err
		}
		if b2, err = m.createReadable(pull2, cancel2, 1, js.Value{}); err != nil {
			return js.Value{}, err
		}
	}
	if err := setSlots(state, slotVal{sBranch1, b1}, slotVal{sBranch2, b2}); err != nil {
		return js.Value{}, err
	}
	if err := m.reactClosed(reader, fnNone, fnTeeReaderErrored, state, reader); err != nil {
		return js.Value{}, err
	}
	return m.r.NewArray(b1, b2)
}

func (m *realm) teeBranchController(state js.Value, n int) js.Value {
	if n == 1 {
		return field(slot(state, sBranch1), fController)
	}
	return field(slot(state, sBranch2), fController)
}

func (m *realm) teeResolveCancel(state js.Value) error {
	st := m.st(state)
	if !st.canceled1() || !st.canceled2() {
		return m.resolve(slot(state, sCancelPromise), js.Value{})
	}
	return nil
}

func (m *realm) teeErrorBoth(state, e js.Value) error {
	st := m.st(state)
	for n := 1; n <= 2; n++ {
		c := m.teeBranchController(state, n)
		var err error
		if st.bytes() {
			err = m.byteError(c, e)
		} else {
			err = m.defaultError(c, e)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (m *realm) teeEnqueue(state js.Value, n int, chunk js.Value) error {
	st := m.st(state)
	if st.bytes() {
		return m.byteEnqueue(m.teeBranchController(state, n), chunk)
	}
	return m.defaultEnqueue(m.teeBranchController(state, n), chunk)
}

func (m *realm) teeClose(state js.Value, n int) error {
	st := m.st(state)
	c := m.teeBranchController(state, n)
	if st.bytes() {
		return m.byteClose(c)
	}
	return m.defaultClose(c)
}

// teePulled continues after a chunk was handed to the branches.
func (m *realm) teePulled(state js.Value) error {
	st := m.st(state)
	st.setReading(false)
	if st.readAgain1() {
		return m.teePull(state, 1)
	}
	if st.readAgain2() {
		return m.teePull(state, 2)
	}
	return nil
}

func (m *realm) teePull(state js.Value, n int) error {
	st := m.st(state)
	if st.reading() {
		if !st.bytes() || n == 1 {
			st.setReadAgain1(true)
		}
		if !st.bytes() || n == 2 {
			st.setReadAgain2(true)
		}
		return nil
	}
	st.setReading(true)
	if st.bytes() {
		req, err := m.byteGetBYOBRequest(m.teeBranchController(state, n))
		if err != nil {
			return err
		}
		if !req.IsNull() && !req.IsUndefined() {
			return m.teePullBYOB(state, slot(req, sView), n == 2)
		}
		return m.teePullDefault(state)
	}
	return m.readerRead(field(state, fReader), state)
}

// teeReadSteps are the steps of a tee's default read request: a chunk goes to the branches a
// microtask later; the source closing closes them; its error reaches them through its reader's
// closed promise.
func (m *realm) teeReadSteps(state js.Value, kind int, chunk js.Value) error {
	st := m.st(state)
	switch kind {
	case reqChunk:
		return m.microtask(fnTeeChunk, state, chunk)
	case reqClose:
		st.setReading(false)
		for n, canceled := range []bool{st.canceled1(), st.canceled2()} {
			if !canceled {
				if err := m.teeClose(state, n+1); err != nil {
					return err
				}
			}
		}
		if st.bytes() {
			for n := 1; n <= 2; n++ {
				c := m.teeBranchController(state, n)
				if m.pendingLen(c) > 0 {
					if err := m.byteRespond(c, 0); err != nil {
						return err
					}
				}
			}
		}
		return m.teeResolveCancel(state)
	}
	st.setReading(false)
	return nil
}

func (m *realm) teeSwapReader(state js.Value, byob bool) error {
	reader := field(state, fReader)
	if m.isBYOBReader(reader) == byob {
		return nil
	}
	if err := m.readerRelease(reader); err != nil {
		return err
	}
	stream := field(state, fStream)
	var err error
	if byob {
		reader, err = m.acquireBYOBReader(stream)
	} else {
		reader, err = m.acquireDefaultReader(stream)
	}
	if err != nil {
		return err
	}
	if err := setField(state, fReader, reader); err != nil {
		return err
	}
	return m.reactClosed(reader, fnNone, fnTeeReaderErrored, state, reader)
}

func (m *realm) teePullDefault(state js.Value) error {
	if err := m.teeSwapReader(state, false); err != nil {
		return err
	}
	return m.readerRead(field(state, fReader), state)
}

func (m *realm) teePullBYOB(state, view js.Value, forBranch2 bool) error {
	if err := m.teeSwapReader(state, true); err != nil {
		return err
	}
	req, err := m.bind(fnTeeReadInto, 2, state, m.val(forBranch2))
	if err != nil {
		return err
	}
	stream := field(state, fStream)
	s := m.rs(stream)
	s.setDisturbed()
	if s.state() == stateErrored {
		err := m.runRequest(req, reqError, slot(stream, sStoredError))
		return err
	}
	return m.bytePullInto(field(stream, fController), view, req, 1)
}

// cloneAsUint8Array is CloneAsUint8Array.
func (m *realm) cloneAsUint8Array(view js.Value) (js.Value, error) {
	buf, off, n, err := m.viewParts(view)
	if err != nil {
		return js.Value{}, err
	}
	clone, err := m.r.New(m.arrayBuffer, m.r.Number(float64(n)))
	if err != nil {
		return js.Value{}, err
	}
	m.copyBytes(clone, 0, buf, off, n)
	return m.newView(m.uint8Array, clone, 0, n)
}

func (m *realm) teeFns() map[string]js.Func {
	return map[string]js.Func{
		"teePull": func(call js.FunctionCall) (js.Value, error) {
			n, _ := call.Argument(1).ToInteger()
			if err := m.teePull(call.Argument(0), int(n)); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, nil
		},
		"teeCancel": func(call js.FunctionCall) (js.Value, error) {
			state, reason := call.Argument(0), call.Argument(2)
			n, _ := call.Argument(1).ToInteger()
			st := m.st(state)
			other := false
			if n == 1 {
				st.setCanceled1(true)
				other = st.canceled2()
				if err := setSlot(state, sReason1, reason); err != nil {
					return js.Value{}, err
				}
			} else {
				st.setCanceled2(true)
				other = st.canceled1()
				if err := setSlot(state, sReason2, reason); err != nil {
					return js.Value{}, err
				}
			}
			cancelPromise := slot(state, sCancelPromise)
			if other {
				composite, err := m.r.NewArray(slot(state, sReason1), slot(state, sReason2))
				if err != nil {
					return js.Value{}, err
				}
				res, err := m.cancelStream(field(state, fStream), composite)
				if err != nil {
					return js.Value{}, err
				}
				if err := m.resolve(cancelPromise, res); err != nil {
					return js.Value{}, err
				}
			}
			return cancelPromise, nil
		},
		"teeReaderErrored": func(call js.FunctionCall) (js.Value, error) {
			state, reader, e := call.Argument(0), call.Argument(1), call.Argument(2)
			if !field(state, fReader).SameAs(reader) {
				return js.Value{}, nil
			}
			if err := m.teeErrorBoth(state, e); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.teeResolveCancel(state)
		},
		// teeRead(state, kind, value) is the read request a tee issues.
		"teeChunk": func(call js.FunctionCall) (js.Value, error) {
			state, chunk := call.Argument(0), call.Argument(1)
			st := m.st(state)
			st.setReadAgain1(false)
			st.setReadAgain2(false)
			chunk2 := chunk
			if st.bytes() && !st.canceled1() && !st.canceled2() {
				clone, err := m.cloneAsUint8Array(chunk)
				if err != nil {
					e, ok := thrown(err)
					if !ok {
						return js.Value{}, err
					}
					return js.Value{}, m.teeCloneFailed(state, e)
				}
				chunk2 = clone
			}
			if !st.canceled1() {
				if err := m.teeEnqueue(state, 1, chunk); err != nil {
					return js.Value{}, err
				}
			}
			if !st.canceled2() {
				if err := m.teeEnqueue(state, 2, chunk2); err != nil {
					return js.Value{}, err
				}
			}
			return js.Value{}, m.teePulled(state)
		},
		// teeReadInto(state, forBranch2, kind, value) is the read-into request a byte tee issues.
		"teeReadInto": func(call js.FunctionCall) (js.Value, error) {
			state := call.Argument(0)
			forBranch2 := call.Argument(1).ToBoolean()
			st := m.st(state)
			k, _ := call.Argument(2).ToInteger()
			switch k {
			case reqChunk:
				return js.Value{}, m.microtask(fnTeeChunkInto, state, call.Argument(1), call.Argument(3))
			case reqClose:
				st.setReading(false)
				byobN, otherN := 1, 2
				byobCanceled, otherCanceled := st.canceled1(), st.canceled2()
				if forBranch2 {
					byobN, otherN = 2, 1
					byobCanceled, otherCanceled = st.canceled2(), st.canceled1()
				}
				if !byobCanceled {
					if err := m.byteClose(m.teeBranchController(state, byobN)); err != nil {
						return js.Value{}, err
					}
				}
				if !otherCanceled {
					if err := m.byteClose(m.teeBranchController(state, otherN)); err != nil {
						return js.Value{}, err
					}
				}
				if chunk := call.Argument(3); !chunk.IsUndefined() {
					if !byobCanceled {
						if err := m.byteRespondWithNewView(m.teeBranchController(state, byobN), chunk); err != nil {
							return js.Value{}, err
						}
					}
					oc := m.teeBranchController(state, otherN)
					if !otherCanceled && m.pendingLen(oc) > 0 {
						if err := m.byteRespond(oc, 0); err != nil {
							return js.Value{}, err
						}
					}
				}
				if !byobCanceled || !otherCanceled {
					return js.Value{}, m.resolve(slot(state, sCancelPromise), js.Value{})
				}
				return js.Value{}, nil
			}
			st.setReading(false)
			return js.Value{}, nil
		},
		"teeChunkInto": func(call js.FunctionCall) (js.Value, error) {
			state, chunk := call.Argument(0), call.Argument(2)
			forBranch2 := call.Argument(1).ToBoolean()
			st := m.st(state)
			st.setReadAgain1(false)
			st.setReadAgain2(false)
			byobN, otherN := 1, 2
			byobCanceled, otherCanceled := st.canceled1(), st.canceled2()
			if forBranch2 {
				byobN, otherN = 2, 1
				byobCanceled, otherCanceled = st.canceled2(), st.canceled1()
			}
			if !otherCanceled {
				clone, err := m.cloneAsUint8Array(chunk)
				if err != nil {
					e, ok := thrown(err)
					if !ok {
						return js.Value{}, err
					}
					return js.Value{}, m.teeCloneFailed(state, e)
				}
				if !byobCanceled {
					if err := m.byteRespondWithNewView(m.teeBranchController(state, byobN), chunk); err != nil {
						return js.Value{}, err
					}
				}
				if err := m.byteEnqueue(m.teeBranchController(state, otherN), clone); err != nil {
					return js.Value{}, err
				}
			} else if !byobCanceled {
				if err := m.byteRespondWithNewView(m.teeBranchController(state, byobN), chunk); err != nil {
					return js.Value{}, err
				}
			}
			return js.Value{}, m.teePulled(state)
		},
	}
}

func (m *realm) teeCloneFailed(state, e js.Value) error {
	if err := m.teeErrorBoth(state, e); err != nil {
		return err
	}
	res, err := m.cancelStream(field(state, fStream), e)
	if err != nil {
		return err
	}
	return m.resolve(slot(state, sCancelPromise), res)
}

// ── pipeTo ──────────────────────────────────────────────────────────────────────────────────────

// pipe actions, run when shutting down.
const (
	pipeNoAction = iota
	pipeAbortDest
	pipeCancelSource
	pipeCloseDest
	pipeAbortSignal
)

// pipe slots: "source", "dest", "reader", "writer", "promise", "currentWrite", "error", "signal",
// "abortAlgorithm".

// pipeTo is ReadableStreamPipeTo. The pipe's reader and writer are its own: nothing else can have
// their promises, so its reactions to them do not count as having them (releaseClosed,
// writerPromise), and releasing them when the pipe is done makes no error for them to reject with.
func (m *realm) pipeTo(source, dest js.Value, preventClose, preventAbort, preventCancel bool, signal js.Value) (js.Value, error) {
	flags := 0
	for _, f := range []struct {
		on  bool
		bit int
	}{{preventClose, stPreventClose}, {preventAbort, stPreventAbort}, {preventCancel, stPreventCancel}} {
		if f.on {
			flags |= f.bit
		}
	}
	state, err := m.newState(flags)
	if err != nil {
		return js.Value{}, err
	}
	st := m.st(state)
	reader, err := m.acquireDefaultReader(source)
	if err != nil {
		return js.Value{}, err
	}
	writer, err := m.acquireWriter(dest)
	if err != nil {
		return js.Value{}, err
	}
	s := m.rs(source)
	s.setDisturbed()
	promise, err := m.newPromise()
	if err != nil {
		return js.Value{}, err
	}
	current, err := m.resolved(js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	if err := setSlots(state, slotVal{sSource, source}, slotVal{sDest, dest}, slotVal{sReader, reader}, slotVal{sWriter, writer}, slotVal{sPromise, promise}, slotVal{sCurrentWrite, current}, slotVal{sSignal, signal}); err != nil {
		return js.Value{}, err
	}
	if !signal.IsUndefined() {
		abort, err := m.bind(fnPipeAbort, 0, state)
		if err != nil {
			return js.Value{}, err
		}
		if err := setSlot(state, sAbortAlgorithm, abort); err != nil {
			return js.Value{}, err
		}
		aborted, err := signal.Get("aborted")
		if err != nil {
			return js.Value{}, err
		}
		if aborted.ToBoolean() {
			if _, err := abort.Call(js.Value{}); err != nil {
				return js.Value{}, err
			}
			return promise, nil
		}
		add, err := signal.Get("addEventListener")
		if err != nil {
			return js.Value{}, err
		}
		opts, err := m.r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := opts.Set("once", true); err != nil {
			return js.Value{}, err
		}
		if _, err := add.Call(signal, m.val("abort"), abort, opts); err != nil {
			return js.Value{}, err
		}
	}
	srcState := m.rs(source)
	if srcState.state() == stateErrored {
		if err := m.pipeSourceErrored(state, slot(source, sStoredError)); err != nil {
			return js.Value{}, err
		}
	} else if err := m.react(slot(reader, sClosed), fnNone, fnPipeSourceErrored, state); err != nil {
		return js.Value{}, err
	}
	if w := m.ws(dest); w.state() == wsErrored {
		if err := m.pipeDestErrored(state, slot(dest, sStoredError)); err != nil {
			return js.Value{}, err
		}
	} else if err := m.react(field(writer, fWriterClosed), fnNone, fnPipeDestErrored, state); err != nil {
		return js.Value{}, err
	}
	if srcState.state() == stateClosed {
		if err := m.pipeSourceClosed(state); err != nil {
			return js.Value{}, err
		}
	} else if err := m.react(slot(reader, sClosed), fnPipeSourceClosed, fnNone, state); err != nil {
		return js.Value{}, err
	}
	if w := m.ws(dest); w.closeQueuedOrInFlight() || w.state() == wsClosed {
		e := m.invalidState("Destination WritableStream is closed")
		if !st.preventCancel() {
			if err := m.pipeShutdownWithAction(state, pipeCancelSource, e); err != nil {
				return js.Value{}, err
			}
		} else if err := m.pipeShutdown(state, true, e); err != nil {
			return js.Value{}, err
		}
	}
	return promise, m.pipeStep(state)
}

func (m *realm) pipeStep(state js.Value) error {
	st := m.st(state)
	if st.shuttingDown() {
		return nil
	}
	return m.react(field(field(state, fWriter), fReady), fnPipeReady, fnNone, state)
}

// pipeReadSteps are the steps of a pipe's read request: a chunk is written, and the next read waits
// for the writer's ready promise, which the write has already replaced if it made backpressure
// (ReadableStreamPipeTo leaves how the reads are made to the implementation, within its
// constraints: no read while the desired size is not positive). The source closing or erroring is
// seen through its reader's closed promise.
func (m *realm) pipeReadSteps(state js.Value, kind int, chunk js.Value) error {
	if kind != reqChunk {
		return nil
	}
	st := m.st(state)
	writer := st.get(fWriter)
	w, err := m.writerWrite(writer, chunk)
	if err != nil {
		return err
	}
	m.r.MarkPromiseHandled(w)
	if err := st.set(fCurrentWrite, w); err != nil {
		return err
	}
	if st.shuttingDown() {
		return nil
	}
	return m.react(field(writer, fReady), fnPipeReady, fnNone, state)
}

func (m *realm) pipeSourceErrored(state, e js.Value) error {
	st := m.st(state)
	if !st.preventAbort() {
		return m.pipeShutdownWithAction(state, pipeAbortDest, e)
	}
	return m.pipeShutdown(state, true, e)
}

func (m *realm) pipeDestErrored(state, e js.Value) error {
	st := m.st(state)
	if !st.preventCancel() {
		return m.pipeShutdownWithAction(state, pipeCancelSource, e)
	}
	return m.pipeShutdown(state, true, e)
}

func (m *realm) pipeSourceClosed(state js.Value) error {
	st := m.st(state)
	if !st.preventClose() {
		return m.pipeShutdownWithAction(state, pipeCloseDest, js.Value{})
	}
	return m.pipeShutdown(state, false, js.Value{})
}

// pipeShutdownWithAction is "shutdown with an action": the action runs once every chunk read has
// been written; err (when the action is an error's) is the outcome unless the action fails.
func (m *realm) pipeShutdownWithAction(state js.Value, action int, e js.Value) error {
	st := m.st(state)
	if st.shuttingDown() {
		return nil
	}
	st.setShuttingDown(true)
	st.setAction(action)
	st.setRejected(action != pipeCloseDest)
	if err := setSlot(state, sError, e); err != nil {
		return err
	}
	dest := slot(state, sDest)
	if w := m.ws(dest); w.state() == wsWritable && !w.closeQueuedOrInFlight() {
		return m.pipeWaitWrite(state)
	}
	return m.pipeRunAction(state)
}

func (m *realm) pipeShutdown(state js.Value, rejected bool, e js.Value) error {
	st := m.st(state)
	if st.shuttingDown() {
		return nil
	}
	st.setShuttingDown(true)
	st.setAction(pipeNoAction)
	st.setRejected(rejected)
	if err := setSlot(state, sError, e); err != nil {
		return err
	}
	dest := slot(state, sDest)
	if w := m.ws(dest); w.state() == wsWritable && !w.closeQueuedOrInFlight() {
		return m.pipeWaitWrite(state)
	}
	return m.pipeFinalize(state, st.rejected(), e)
}

func (m *realm) pipeWaitWrite(state js.Value) error {
	w := field(state, fCurrentWrite)
	return m.react(w, fnPipeWrote, fnPipeWrote, state, w)
}

func (m *realm) pipeRunAction(state js.Value) error {
	st := m.st(state)
	e := slot(state, sError)
	var p js.Value
	var err error
	switch st.action() {
	case pipeNoAction:
		return m.pipeFinalize(state, st.rejected(), e)
	case pipeAbortDest:
		p, err = m.abortWritable(slot(state, sDest), e)
	case pipeCancelSource:
		p, err = m.cancelStream(slot(state, sSource), e)
	case pipeCloseDest:
		p, err = m.writerCloseWithErrorPropagation(field(state, fWriter))
	case pipeAbortSignal:
		p, err = m.pipeAbortActions(state, e)
	}
	if err != nil {
		if p, err = m.rejectedWith(err); err != nil {
			return err
		}
	}
	return m.react(p, fnPipeActionDone, fnPipeActionFailed, state)
}

// pipeAbortActions waits for the actions an abort signal asks for.
func (m *realm) pipeAbortActions(state, e js.Value) (js.Value, error) {
	st := m.st(state)
	var ps []js.Value
	if !st.preventAbortSignal() {
		dest := slot(state, sDest)
		var p js.Value
		var err error
		if w := m.ws(dest); w.state() == wsWritable {
			p, err = m.abortWritable(dest, e)
		} else {
			p, err = m.resolved(js.Value{})
		}
		if err != nil {
			return js.Value{}, err
		}
		ps = append(ps, p)
	}
	if !st.preventCancelSignal() {
		source := slot(state, sSource)
		var p js.Value
		var err error
		if s := m.rs(source); s.state() == stateReadable {
			p, err = m.cancelStream(source, e)
		} else {
			p, err = m.resolved(js.Value{})
		}
		if err != nil {
			return js.Value{}, err
		}
		ps = append(ps, p)
	}
	all, err := m.r.NewArray(ps...)
	if err != nil {
		return js.Value{}, err
	}
	promise, err := m.r.Get("Promise")
	if err != nil {
		return js.Value{}, err
	}
	f, err := promise.Get("all")
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(promise, all)
}

func (m *realm) pipeFinalize(state js.Value, rejected bool, e js.Value) error {
	if err := m.writerRelease(field(state, fWriter)); err != nil {
		return err
	}
	if reader := field(state, fReader); !field(reader, fStream).IsUndefined() {
		if err := m.readerRelease(reader); err != nil {
			return err
		}
	}
	if signal := slot(state, sSignal); !signal.IsUndefined() {
		rm, err := signal.Get("removeEventListener")
		if err != nil {
			return err
		}
		if _, err := rm.Call(signal, m.val("abort"), slot(state, sAbortAlgorithm)); err != nil {
			return err
		}
	}
	if rejected {
		return m.reject(slot(state, sPromise), e)
	}
	return m.resolve(slot(state, sPromise), js.Value{})
}

func (m *realm) pipeFns() map[string]js.Func {
	return map[string]js.Func{
		"pipeReady": func(call js.FunctionCall) (js.Value, error) {
			state := call.Argument(0)
			st := m.st(state)
			if st.shuttingDown() {
				return js.Value{}, nil
			}
			return js.Value{}, m.readerRead(field(state, fReader), state)
		},
		"pipeSourceErrored": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.pipeSourceErrored(call.Argument(0), call.Argument(1))
		},
		"pipeDestErrored": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.pipeDestErrored(call.Argument(0), call.Argument(1))
		},
		"pipeSourceClosed": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.pipeSourceClosed(call.Argument(0))
		},
		// pipeWrote(state, write) runs when write settles: wait again if a newer write started.
		"pipeWrote": func(call js.FunctionCall) (js.Value, error) {
			state, w := call.Argument(0), call.Argument(1)
			if !field(state, fCurrentWrite).SameAs(w) {
				return js.Value{}, m.pipeWaitWrite(state)
			}
			return js.Value{}, m.pipeRunAction(state)
		},
		"pipeActionDone": func(call js.FunctionCall) (js.Value, error) {
			state := call.Argument(0)
			st := m.st(state)
			return js.Value{}, m.pipeFinalize(state, st.rejected(), slot(state, sError))
		},
		"pipeActionFailed": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.pipeFinalize(call.Argument(0), true, call.Argument(1))
		},
		"pipeAbort": func(call js.FunctionCall) (js.Value, error) {
			state := call.Argument(0)
			st := m.st(state)
			reason, err := slot(state, sSignal).Get("reason")
			if err != nil {
				return js.Value{}, err
			}
			st.setPreventAbortSignal(st.preventAbort())
			st.setPreventCancelSignal(st.preventCancel())
			return js.Value{}, m.pipeShutdownWithAction(state, pipeAbortSignal, reason)
		},
	}
}

// pipeOptions reads a pipe's options in the order node does.
func (m *realm) pipeOptions(opts js.Value) (preventClose, preventAbort, preventCancel bool, signal js.Value, err error) {
	if !webidl.IsDictionary(opts) {
		return false, false, false, js.Value{}, webidl.InvalidArgType(m.r, "options", "of type object", opts)
	}
	get := func(name string) (js.Value, error) { return webidl.Dictionary(opts, name) }
	a, err := get("preventAbort")
	if err != nil {
		return
	}
	c, err := get("preventCancel")
	if err != nil {
		return
	}
	cl, err := get("preventClose")
	if err != nil {
		return
	}
	if signal, err = get("signal"); err != nil {
		return
	}
	if !signal.IsUndefined() && !m.has(signal, "aborted") {
		return false, false, false, js.Value{}, webidl.InvalidArgType(m.r, "options.signal", "an instance of AbortSignal", signal)
	}
	return cl.ToBoolean(), a.ToBoolean(), c.ToBoolean(), signal, nil
}

// ── from ────────────────────────────────────────────────────────────────────────────────────────

// from is ReadableStreamFromIterable.
func (m *realm) from(iterable js.Value) (js.Value, error) {
	r := m.r
	asyncSym, err := r.Symbol("asyncIterator")
	if err != nil {
		return js.Value{}, err
	}
	method, err := iterable.GetKey(asyncSym)
	if err != nil {
		return js.Value{}, err
	}
	sync := false
	if method.IsNullish() {
		syncSym, err := r.Symbol("iterator")
		if err != nil {
			return js.Value{}, err
		}
		if method, err = iterable.GetKey(syncSym); err != nil {
			return js.Value{}, err
		}
		if method.IsNullish() {
			return js.Value{}, webidl.Coded(r, "TypeError", "ERR_ARG_NOT_ITERABLE", "%s must be iterable", iterable.String())
		}
		sync = true
	}
	if !method.IsFunction() {
		return js.Value{}, webidl.Coded(r, "TypeError", "ERR_ARG_NOT_ITERABLE", "%s must be iterable", iterable.String())
	}
	iterator, err := method.Call(iterable)
	if err != nil {
		return js.Value{}, err
	}
	if !iterator.IsObject() {
		return js.Value{}, r.Throw(m.invalidState("The iterator method must return an object"))
	}
	next, err := iterator.Get("next")
	if err != nil {
		return js.Value{}, err
	}
	flags := 0
	if sync {
		flags = stSync
	}
	state, err := m.newState(flags)
	if err != nil {
		return js.Value{}, err
	}
	if err := setSlots(state, slotVal{sIterator, iterator}, slotVal{sNext, next}); err != nil {
		return js.Value{}, err
	}
	pull, err := m.bind(fnFromPull, 1, state)
	if err != nil {
		return js.Value{}, err
	}
	cancel, err := m.bind(fnFromCancel, 1, state)
	if err != nil {
		return js.Value{}, err
	}
	stream, err := m.createReadable(pull, cancel, 0, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	return stream, setField(state, fStream, stream)
}

func (m *realm) fromFns() map[string]js.Func {
	r := m.r
	return map[string]js.Func{
		"fromPull": func(call js.FunctionCall) (js.Value, error) {
			state := call.Argument(0)
			res, err := slot(state, sNext).Call(slot(state, sIterator))
			if err != nil {
				return js.Value{}, err
			}
			if !res.IsObject() {
				if m.st(state).sync() {
					return js.Value{}, r.ThrowTypeError("Iterator result %s is not an object", res.String())
				}
				return js.Value{}, r.Throw(m.invalidState("The iterator.next() method must return an object"))
			}
			p, err := m.newPromise()
			if err != nil {
				return js.Value{}, err
			}
			return p, m.react(res, fnFromNext, fnRejectWith, state, p)
		},
		// fromNext(state, promise, result)
		"fromNext": func(call js.FunctionCall) (js.Value, error) {
			state, p, res := call.Argument(0), call.Argument(1), call.Argument(2)
			fail := func(err error) (js.Value, error) {
				e, ok := thrown(err)
				if !ok {
					return js.Value{}, err
				}
				return js.Value{}, m.reject(p, e)
			}
			if !res.IsObject() {
				return fail(r.Throw(m.invalidState("The promise returned by the iterator.next() method must fulfill with an object")))
			}
			done, err := res.Get("done")
			if err != nil {
				return fail(err)
			}
			controller := field(field(state, fStream), fController)
			if done.ToBoolean() {
				if err := m.defaultClose(controller); err != nil {
					return fail(err)
				}
				return js.Value{}, m.resolve(p, js.Value{})
			}
			v, err := res.Get("value")
			if err != nil {
				return fail(err)
			}
			if m.st(state).sync() {
				return js.Value{}, m.react(v, fnFromValue, fnRejectWith, state, p)
			}
			if err := m.defaultEnqueue(controller, v); err != nil {
				return fail(err)
			}
			return js.Value{}, m.resolve(p, js.Value{})
		},
		// fromValue(state, promise, value): a sync iterator's value, awaited.
		"fromValue": func(call js.FunctionCall) (js.Value, error) {
			state, p := call.Argument(0), call.Argument(1)
			if err := m.defaultEnqueue(field(field(state, fStream), fController), call.Argument(2)); err != nil {
				e, ok := thrown(err)
				if !ok {
					return js.Value{}, err
				}
				return js.Value{}, m.reject(p, e)
			}
			return js.Value{}, m.resolve(p, js.Value{})
		},
		"fromCancel": func(call js.FunctionCall) (js.Value, error) {
			state, reason := call.Argument(0), call.Argument(1)
			iterator := slot(state, sIterator)
			ret, err := iterator.Get("return")
			if err != nil {
				return m.rejectedWith(err)
			}
			if ret.IsNullish() {
				return m.resolved(js.Value{})
			}
			res, err := ret.Call(iterator, reason)
			if err != nil {
				return m.rejectedWith(err)
			}
			p, err := m.newPromise()
			if err != nil {
				return js.Value{}, err
			}
			return p, m.react(res, fnFromReturned, fnRejectWith, p)
		},
		"fromReturned": func(call js.FunctionCall) (js.Value, error) {
			p, res := call.Argument(0), call.Argument(1)
			if !res.IsObject() {
				e, err := r.NewError("TypeError", "The promise returned by the iterator.return() method must fulfill with an object")
				if err != nil {
					return js.Value{}, err
				}
				return js.Value{}, m.reject(p, e)
			}
			return js.Value{}, m.resolve(p, js.Value{})
		},
	}
}

// ── async iteration ─────────────────────────────────────────────────────────────────────────────

// iterator slots: "reader", "ongoing".

func (m *realm) values(stream, opts js.Value) (js.Value, error) {
	r := m.r
	if !webidl.IsDictionary(opts) {
		return js.Value{}, webidl.InvalidArgType(r, "options", "of type object", opts)
	}
	pc, err := webidl.Dictionary(opts, "preventCancel")
	if err != nil {
		return js.Value{}, err
	}
	reader, err := m.acquireDefaultReader(stream)
	if err != nil {
		return js.Value{}, err
	}
	it, err := r.NewObjectWithPrototype(m.asyncIteratorProto)
	if err != nil {
		return js.Value{}, err
	}
	flags := stIterator
	if pc.ToBoolean() {
		flags |= stPreventCancel
	}
	if err := m.brand(it, sIterFlags, flags, fReader+1); err != nil {
		return js.Value{}, err
	}
	return it, setSlots(it, slotVal{sReader, reader}, slotVal{sOngoing, js.Value{}})
}

func (m *realm) iterNextSteps(it js.Value) (js.Value, error) {
	st := m.iter(it)
	if st.finished() {
		res, err := m.iterResult(js.Value{}, true)
		if err != nil {
			return js.Value{}, err
		}
		return m.resolved(res)
	}
	p, err := m.newPromise()
	if err != nil {
		return js.Value{}, err
	}
	reader := field(it, fReader)
	if field(reader, fStream).IsUndefined() {
		return m.rejected(m.invalidState("The reader is not attached to a stream"))
	}
	if err := setSlot(it, sPromise, p); err != nil {
		return js.Value{}, err
	}
	if err := m.readerRead(reader, it); err != nil {
		return m.rejectedWith(err)
	}
	return p, nil
}

// iterReadSteps are the steps of next()'s read request, whose promise is in the iterator's
// promise slot.
func (m *realm) iterReadSteps(it js.Value, kind int, v js.Value) error {
	p := slot(it, sPromise)
	if err := setSlots(it, slotVal{sPromise, js.Value{}}, slotVal{sOngoing, js.Value{}}); err != nil {
		return err
	}
	if kind == reqChunk {
		res, err := m.iterResult(v, false)
		if err != nil {
			return err
		}
		return m.resolve(p, res)
	}
	m.iter(it).setFinished(true)
	if err := m.readerRelease(field(it, fReader)); err != nil {
		return err
	}
	if kind == reqError {
		return m.reject(p, v)
	}
	res, err := m.iterResult(js.Value{}, true)
	if err != nil {
		return err
	}
	return m.resolve(p, res)
}

func (m *realm) iterReturnSteps(it, value js.Value) (js.Value, error) {
	st := m.iter(it)
	if st.finished() {
		res, err := m.iterResult(value, true)
		if err != nil {
			return js.Value{}, err
		}
		return m.resolved(res)
	}
	st.setFinished(true)
	reader := field(it, fReader)
	if field(reader, fStream).IsUndefined() {
		return m.resolved(js.Value{})
	}
	if !st.preventCancel() {
		res, err := m.cancelStream(field(reader, fStream), value)
		if err != nil {
			return js.Value{}, err
		}
		if err := m.readerRelease(reader); err != nil {
			return js.Value{}, err
		}
		return res, nil
	}
	if err := m.readerRelease(reader); err != nil {
		return js.Value{}, err
	}
	return m.resolved(js.Value{})
}

func (m *realm) iterFns() map[string]js.Func {
	return map[string]js.Func{
		// iterChainNext(iterator, result, _): the ongoing promise settled; run next's steps.
		"iterChainNext": func(call js.FunctionCall) (js.Value, error) {
			it, result := call.Argument(0), call.Argument(1)
			p, err := m.iterNextSteps(it)
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.resolve(result, p)
		},
		"iterChainReturn": func(call js.FunctionCall) (js.Value, error) {
			it, result, value := call.Argument(0), call.Argument(1), call.Argument(2)
			p, err := m.iterReturnSteps(it, value)
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.resolve(result, p)
		},
		"iterReturned": func(call js.FunctionCall) (js.Value, error) {
			p, value := call.Argument(0), call.Argument(1)
			res, err := m.iterResult(value, true)
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.resolve(p, res)
		},
	}
}

func (m *realm) defineAsyncIterator() error {
	r := m.r
	base, err := r.Intrinsic("AsyncIteratorPrototype")
	if err != nil {
		return err
	}
	proto, err := r.NewHostObject(base, nil)
	if err != nil {
		return err
	}
	m.asyncIteratorProto = proto
	tag, err := r.Symbol("toStringTag")
	if err != nil {
		return err
	}
	if err := proto.DefineDataProperty(tag, m.val("ReadableStream AsyncIterator"), false, false, true); err != nil {
		return err
	}
	itThis := func(this js.Value) bool {
		return this.HasPrivate(sIterFlags)
	}
	next, err := r.NewScopedFunction("next", func(call js.FunctionCall) (js.Value, error) {
		it := call.This
		if !itThis(it) {
			return m.rejected(m.invalidThis("ReadableStreamAsyncIterator"))
		}
		ongoing := slot(it, sOngoing)
		var p js.Value
		var err error
		if ongoing.IsUndefined() {
			if p, err = m.iterNextSteps(it); err != nil {
				return js.Value{}, err
			}
		} else {
			if p, err = m.newPromise(); err != nil {
				return js.Value{}, err
			}
			if err := m.react(ongoing, fnIterChainNext, fnIterChainNext, it, p); err != nil {
				return js.Value{}, err
			}
		}
		return p, setSlot(it, sOngoing, p)
	})
	if err != nil {
		return err
	}
	ret, err := r.NewScopedFunction("return", func(call js.FunctionCall) (js.Value, error) {
		it, value := call.This, call.Argument(0)
		if !itThis(it) {
			return m.rejected(m.invalidThis("ReadableStreamAsyncIterator"))
		}
		ongoing := slot(it, sOngoing)
		var p js.Value
		var err error
		if ongoing.IsUndefined() {
			if p, err = m.iterReturnSteps(it, value); err != nil {
				return js.Value{}, err
			}
		} else {
			if p, err = m.newPromise(); err != nil {
				return js.Value{}, err
			}
			if err := m.react(ongoing, fnIterChainReturn, fnIterChainReturn, it, p, value); err != nil {
				return js.Value{}, err
			}
		}
		done, err := m.newPromise()
		if err != nil {
			return js.Value{}, err
		}
		return done, m.react(p, fnIterReturned, fnRejectWith, done, value)
	})
	if err != nil {
		return err
	}
	if err := proto.DefineDataProperty("next", next, true, true, true); err != nil {
		return err
	}
	return proto.DefineDataProperty("return", ret, true, true, true)
}

// defineReadableMethods defines ReadableStream's methods over pipes, tees and iteration.
func (m *realm) defineReadableMethods() error {
	r := m.r
	c := m.readableStream
	if err := c.RawMethod("pipeThrough", 1, func(c js.RawCall) (js.Raw, error) {
		this := c.Lend(c.This())
		if !m.isReadableStream(this) {
			return js.Raw{}, r.Throw(m.invalidThis("ReadableStream"))
		}
		transform := c.Lend(c.Arg(0))
		readable, err := webidl.Dictionary(transform, "readable")
		if err != nil {
			return js.Raw{}, err
		}
		if !m.isReadableStream(readable) {
			return js.Raw{}, webidl.InvalidArgType(r, "transform.readable", "an instance of ReadableStream", readable)
		}
		writable, err := webidl.Dictionary(transform, "writable")
		if err != nil {
			return js.Raw{}, err
		}
		if !m.isWritableStream(writable) {
			return js.Raw{}, webidl.InvalidArgType(r, "transform.writable", "an instance of WritableStream", writable)
		}
		pc, pa, pcan, signal, err := m.pipeOptions(c.Lend(c.Arg(1)))
		if err != nil {
			return js.Raw{}, err
		}
		if m.isLocked(this) {
			return js.Raw{}, m.throwInvalidState("The ReadableStream is locked")
		}
		if m.isWritableLocked(writable) {
			return js.Raw{}, m.throwInvalidState("The WritableStream is locked")
		}
		p, err := m.pipeTo(this, writable, pc, pa, pcan, signal)
		if err != nil {
			return js.Raw{}, err
		}
		r.MarkPromiseHandled(p)
		return readable.Raw(), nil
	}); err != nil {
		return err
	}
	if err := c.Method("pipeTo", 1, func(call js.FunctionCall) (js.Value, error) {
		this, dest := call.This, call.Argument(0)
		if !m.isReadableStream(this) {
			return m.rejected(m.invalidThis("ReadableStream"))
		}
		if !m.isWritableStream(dest) {
			return m.rejectedWith(webidl.InvalidArgType(r, "transform.writable", "an instance of WritableStream", dest))
		}
		pc, pa, pcan, signal, err := m.pipeOptions(call.Argument(1))
		if err != nil {
			return m.rejectedWith(err)
		}
		if m.isLocked(this) {
			return m.rejected(m.invalidState("The ReadableStream is locked"))
		}
		if m.isWritableLocked(dest) {
			return m.rejected(m.invalidState("The WritableStream is locked"))
		}
		return m.settled(m.pipeTo(this, dest, pc, pa, pcan, signal))
	}); err != nil {
		return err
	}
	if err := c.Method("tee", 0, func(call js.FunctionCall) (js.Value, error) {
		if !m.isReadableStream(call.This) {
			return js.Value{}, r.Throw(m.invalidThis("ReadableStream"))
		}
		return m.tee(call.This)
	}); err != nil {
		return err
	}
	if err := c.Method("values", 0, func(call js.FunctionCall) (js.Value, error) {
		if !m.isReadableStream(call.This) {
			return js.Value{}, r.Throw(m.invalidThis("ReadableStream"))
		}
		return m.values(call.This, call.Argument(0))
	}); err != nil {
		return err
	}
	asyncSym, err := r.Symbol("asyncIterator")
	if err != nil {
		return err
	}
	if err := c.Alias(asyncSym, "values"); err != nil {
		return err
	}
	return c.Static("from", 1, func(call js.FunctionCall) (js.Value, error) {
		return m.from(call.Argument(0))
	})
}
