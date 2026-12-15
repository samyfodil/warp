package stream

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/webstreams"
)

// eosModule is node's lib/internal/streams/end-of-stream.js: eos(stream, options, callback) calls
// callback once the stream is done (ended, finished, closed or errored) and returns the cleanup
// that removes its listeners; finished is its promise form.
type eosModule struct {
	r                          *js.Runtime
	u                          *utils
	prematureClose, abortError js.Value
	emptyObject, nop           js.Value
	listeners                  [eSlots]*js.FunctionTemplate // by slot, for the state's functions
	// eosWeb's abort and closed-promise reaction (data: the state) and its next tick (data: [state,
	// args]); finished's executor (data: [stream, opts, autoCleanup]) and eos callback (data:
	// [resolve, reject, cleanup, autoCleanup])
	abort, webAbort, webSettled, webLater, executor, settle *js.FunctionTemplate
	fr                                                      eosFrames
}

// One eos call's listeners share this array as their closure data.
const (
	eStream = iota
	eCallback
	eDisposable
	eOnfinish
	eOnend
	eOnerror
	eOnclose
	eOnclosed
	eOnrequest
	eOnlegacyfinish
	eCleanup
	eSignal
	eFlags
	eSlots
)

// The eFlags bits: what node's closures share as let bindings.
const (
	fReadable = 1 << iota
	fWritable
	fWillEmitClose
	fReadableFinished
	fWritableFinished
	fClosed
	fDead    // cleanup ran: callback is nop
	fCalled  // the once-wrapped callback ran
	fAborted // eosWeb's signal aborted
)

// eosCall is one eos call's state array, read by its listeners.
type eosCall struct {
	m     *eosModule
	state js.Value
}

func (e eosCall) flags() int64 {
	v, _ := at(e.state, eFlags)
	n, _ := v.ToNumber()
	return int64(n)
}

func (e eosCall) flag(f int64) bool { return e.flags()&f != 0 }

func (e eosCall) set(f int64, on bool) error {
	b := e.flags() &^ f
	if on {
		b |= f
	}
	v, err := e.m.r.ToValue(b)
	if err != nil {
		return err
	}
	return e.state.SetIndex(eFlags, v)
}

func (m *eosModule) str(s string) js.Value { return m.u.name(s) }

func (m *eosModule) invoke(o js.Value, method string, args ...js.Value) (js.Value, error) {
	f, err := o.Get(method)
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(o, args...)
}

func (m *eosModule) nextTick(fn js.Value) error { return m.u.nextTick(fn) }

// call is callback.call(stream, args...): the once-wrapped callback, through the signal's dispose
// when there is one; force calls it after cleanup made it nop, as abort's saved endCallback does.
func (e eosCall) call(force bool, args ...js.Value) error {
	b := e.flags()
	if (b&fDead != 0 && !force) || b&fCalled != 0 {
		return nil
	}
	if err := e.set(fCalled, true); err != nil {
		return err
	}
	r, fr := e.m.r, &e.m.fr
	stream, err := at(e.state, eStream)
	if err != nil {
		return err
	}
	cb, err := at(e.state, eCallback)
	if err != nil {
		return err
	}
	callback := func() error {
		return r.InFrame(fr.once, stream, func() error {
			_, err := cb.Call(stream, args...)
			return err
		})
	}
	disposable, err := at(e.state, eDisposable)
	if err != nil || !disposable.IsObject() {
		if err != nil {
			return err
		}
		return callback()
	}
	// the signal's once wrapper around the callback's: dispose, then the callback
	return r.InFrame(fr.once, stream, func() error {
		return r.InFrame(fr.signalDispose, stream, func() error {
			dispose, err := r.Symbol("dispose")
			if err != nil {
				return err
			}
			f, err := disposable.GetKey(dispose)
			if err != nil {
				return err
			}
			if _, err := f.Call(disposable); err != nil {
				return err
			}
			r.MoveFrame(fr.signalApply)
			return callback()
		})
	})
}

// finishedSide is onfinish (side "writable", the writable side's bit fWritableFinished) and onend
// (side "readable"): mark the side finished, then call back unless the other side is still going
// or close will.
func (e eosCall) finishedSide(done, other, otherDone int64, otherSide string) error {
	if err := e.set(done, true); err != nil {
		return err
	}
	stream, err := at(e.state, eStream)
	if err != nil {
		return err
	}
	if destroyed, err := stream.Get("destroyed"); err != nil {
		return err
	} else if destroyed.ToBoolean() {
		if err := e.set(fWillEmitClose, false); err != nil {
			return err
		}
	}
	b := e.flags()
	if b&fWillEmitClose != 0 {
		v, err := stream.Get(otherSide)
		if err != nil {
			return err
		}
		if !v.ToBoolean() || b&other != 0 {
			return nil
		}
	}
	if b&other == 0 || b&otherDone != 0 {
		return e.call(false)
	}
	return nil
}

// onfinish and the other listeners run in their frame, with receiver this.
func (e eosCall) onfinish(this js.Value) error {
	return e.m.r.InFrame(e.m.fr.onfinish, this, func() error {
		return e.finishedSide(fWritableFinished, fReadable, fReadableFinished, "readable")
	})
}

func (e eosCall) onend(this js.Value) error {
	return e.m.r.InFrame(e.m.fr.onend, this, func() error {
		return e.finishedSide(fReadableFinished, fWritable, fWritableFinished, "writable")
	})
}

// errored is isWritableErrored(stream) || isReadableErrored(stream) when it is an error, not a boolean.
func (e eosCall) errored(stream js.Value) (js.Value, bool, error) {
	u := e.m.u
	u.err = nil
	v := u.erroredOf(stream, "writableErrored", "_writableState")
	if !v.ToBoolean() {
		v = u.erroredOf(stream, "readableErrored", "_readableState")
	}
	err := u.err
	u.err = nil
	return v, v.ToBoolean() && !v.IsBool(), err
}

func (e eosCall) onclose(this js.Value) error {
	if err := e.set(fClosed, true); err != nil {
		return err
	}
	return e.m.r.InFrame(e.m.fr.onclose, this, e.oncloseIn)
}

func (e eosCall) oncloseIn() error {
	r, fr := e.m.r, &e.m.fr
	stream, err := at(e.state, eStream)
	if err != nil {
		return err
	}
	if v, ok, err := e.errored(stream); err != nil || ok {
		if err != nil {
			return err
		}
		r.MoveFrame(fr.oncloseErrored)
		return e.call(false, v)
	}
	b := e.flags()
	u := e.m.u
	u.err = nil
	prematureRead := b&fReadable != 0 && b&fReadableFinished == 0 && u.isReadableNodeStream(stream, true) &&
		!u.isReadableFinished(stream, u.bool(false)).v
	prematureWrite := !prematureRead && b&fWritable != 0 && b&fWritableFinished == 0 &&
		!u.isWritableFinished(stream, u.bool(false)).v
	if err := u.err; err != nil {
		u.err = nil
		return err
	}
	if prematureRead || prematureWrite {
		newSite, callSite := fr.oncloseReadNew, fr.oncloseRead
		if prematureWrite {
			newSite, callSite = fr.oncloseWriteNew, fr.oncloseWrite
		}
		r.MoveFrame(newSite)
		pc, err := r.New(e.m.prematureClose)
		if err != nil {
			return err
		}
		r.MoveFrame(callSite)
		return e.call(false, pc)
	}
	r.MoveFrame(fr.onclose)
	return e.call(false)
}

func (e eosCall) onclosed(this js.Value) error {
	if err := e.set(fClosed, true); err != nil {
		return err
	}
	stream, err := at(e.state, eStream)
	if err != nil {
		return err
	}
	return e.m.r.InFrame(e.m.fr.onclosed, this, func() error {
		if v, ok, err := e.errored(stream); err != nil || ok {
			if err != nil {
				return err
			}
			e.m.r.MoveFrame(e.m.fr.onclosedErrored)
			return e.call(false, v)
		}
		return e.call(false)
	})
}

var eosRemovals = []struct {
	event string
	slot  int
}{
	{"aborted", eOnclose}, {"complete", eOnfinish}, {"abort", eOnclose}, {"request", eOnrequest},
	{"end", eOnlegacyfinish}, {"close", eOnlegacyfinish}, {"finish", eOnfinish}, {"end", eOnend},
	{"error", eOnerror}, {"close", eOnclose},
}

func (e eosCall) cleanup(this js.Value) error {
	if err := e.set(fDead, true); err != nil {
		return err
	}
	m := e.m
	stream, err := at(e.state, eStream)
	if err != nil {
		return err
	}
	remove := func(o js.Value, event string, slot int, site js.FrameSite) error {
		f, err := at(e.state, slot)
		if err != nil {
			return err
		}
		m.r.MoveFrame(site)
		_, err = m.invoke(o, "removeListener", m.str(event), f)
		return err
	}
	return m.r.InFrame(m.fr.cleanup[0], this, func() error {
		for i, x := range eosRemovals[:4] {
			if err := remove(stream, x.event, x.slot, m.fr.cleanup[i]); err != nil {
				return err
			}
		}
		req, err := stream.Get("req")
		if err != nil {
			return err
		}
		if req.ToBoolean() {
			if err := remove(req, "finish", eOnfinish, m.fr.cleanupReq); err != nil {
				return err
			}
		}
		for i, x := range eosRemovals[4:] {
			if err := remove(stream, x.event, x.slot, m.fr.cleanup[4+i]); err != nil {
				return err
			}
		}
		return nil
	})
}

func (e eosCall) abort(this js.Value) error {
	r, fr := e.m.r, &e.m.fr
	wasDead := e.flag(fDead)
	return r.InFrame(fr.abortCleanup, this, func() error {
		if err := e.cleanup(js.Value{}); err != nil {
			return err
		}
		if wasDead {
			return nil
		}
		signal, err := at(e.state, eSignal)
		if err != nil {
			return err
		}
		r.MoveFrame(fr.abortNew)
		ae, err := e.m.newAbortError(signal)
		if err != nil {
			return err
		}
		r.MoveFrame(fr.abortCall)
		return e.call(true, ae)
	})
}

func (e eosCall) onrequest(this js.Value) error {
	stream, err := at(e.state, eStream)
	if err != nil {
		return err
	}
	req, err := stream.Get("req")
	if err != nil {
		return err
	}
	onfinish, err := at(e.state, eOnfinish)
	if err != nil {
		return err
	}
	return e.m.r.InFrame(e.m.fr.request, this, func() error {
		_, err := e.m.invoke(req, "on", e.m.str("finish"), onfinish)
		return err
	})
}

func (e eosCall) onlegacyfinish(this js.Value) error {
	stream, err := at(e.state, eStream)
	if err != nil {
		return err
	}
	writable, err := stream.Get("writable")
	if err != nil || writable.ToBoolean() {
		return err
	}
	return e.m.r.InFrame(e.m.fr.legacy, this, func() error { return e.onfinish(js.Value{}) })
}

// newAbortError is new AbortError(undefined, { cause: signal.reason }).
func (m *eosModule) newAbortError(signal js.Value) (js.Value, error) {
	reason, err := signal.Get("reason")
	if err != nil {
		return js.Value{}, err
	}
	opts, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := opts.Set("cause", reason); err != nil {
		return js.Value{}, err
	}
	return m.r.New(m.abortError, js.Value{}, opts)
}

// optional is options[name] ?? def, as the boolean node uses, and whether it strictly equals def.
func optional(options js.Value, name string, def bool) (bool, bool, error) {
	v, err := options.Get(name)
	if err != nil {
		return false, false, err
	}
	if v.IsNullish() {
		return def, true, nil
	}
	return v.ToBoolean(), v.IsBool() && v.ToBoolean() == def, nil
}

// newState is the state array of an eos call, flags set.
func (m *eosModule) newState(stream, callback, signal js.Value, flags int64) (eosCall, error) {
	slots := make([]js.Value, eSlots)
	slots[eStream], slots[eCallback], slots[eSignal] = stream, callback, signal
	f, err := m.r.ToValue(flags)
	if err != nil {
		return eosCall{}, err
	}
	slots[eFlags] = f
	state, err := m.r.NewArray(slots...)
	if err != nil {
		return eosCall{}, err
	}
	return eosCall{m: m, state: state}, nil
}

// watchSignal runs abort, a function of the call's state, when signal aborts: on the next tick when
// it already has, else through addAbortListener, keeping the disposable to drop it.
func (m *eosModule) watchSignal(e eosCall, signal js.Value, abort *js.FunctionTemplate) error {
	abortFn, err := abort.New(e.state)
	if err != nil {
		return err
	}
	aborted, err := signal.Get("aborted")
	if err != nil {
		return err
	}
	if aborted.ToBoolean() {
		return m.nextTick(abortFn)
	}
	add, err := m.addAbortListener()
	if err != nil {
		return err
	}
	disposable, err := add.Call(js.Value{}, signal, abortFn)
	if err != nil {
		return err
	}
	return e.state.SetIndex(eDisposable, disposable)
}

// eos is eos(stream, options, callback); options is undefined when only two arguments came.
func (m *eosModule) eos(stream, options, callback js.Value, two bool) (js.Value, error) {
	r, u := m.r, m.u
	switch {
	case two:
		callback, options = options, m.emptyObject
	case options.IsNullish():
		options = m.emptyObject
	default:
		if err := errors.ValidateObject(r, options, "options", 0); err != nil {
			return js.Value{}, err
		}
	}
	if err := errors.ValidateFunction(r, callback, "callback"); err != nil {
		return js.Value{}, err
	}
	signal, err := options.Get("signal")
	if err != nil {
		return js.Value{}, err
	}
	if err := errors.ValidateAbortSignal(r, signal, "options.signal"); err != nil {
		return js.Value{}, err
	}
	u.err = nil
	web := u.isReadableStream(stream) || u.isWritableStream(stream)
	node := !web && u.isNode(stream)
	if err := u.err; err != nil {
		u.err = nil
		return js.Value{}, err
	}
	if web {
		return m.eosWeb(stream, signal, callback)
	}
	if !node {
		return js.Value{}, errors.ArgType(r, "stream", []string{"ReadableStream", "WritableStream", "Stream"}, stream)
	}

	u.err = nil
	isRNS, isWNS := u.isReadableNodeStream(stream, false), u.isWritableNodeStream(stream)
	if err := u.err; err != nil {
		u.err = nil
		return js.Value{}, err
	}
	readable, readableEq, err := optional(options, "readable", isRNS)
	if err != nil {
		return js.Value{}, err
	}
	writable, writableEq, err := optional(options, "writable", isWNS)
	if err != nil {
		return js.Value{}, err
	}
	wState, err := stream.GetProp(m.u.k.writableState)
	if err != nil {
		return js.Value{}, err
	}
	rState, err := stream.GetProp(m.u.k.readableState)
	if err != nil {
		return js.Value{}, err
	}
	u.err = nil
	var flags int64
	for _, f := range []struct {
		bit int64
		on  bool
	}{
		{fReadable, readable},
		{fWritable, writable},
		{fWillEmitClose, u.willEmitClose(stream).ToBoolean() && readableEq && writableEq},
		{fWritableFinished, u.isWritableFinished(stream, u.bool(false)).v},
		{fReadableFinished, u.isReadableFinished(stream, u.bool(false)).v},
		{fClosed, u.isClosed(stream).ToBoolean()},
	} {
		if f.on {
			flags |= f.bit
		}
	}
	if err := u.err; err != nil {
		u.err = nil
		return js.Value{}, err
	}
	e, err := m.newState(stream, callback, signal, flags)
	if err != nil {
		return js.Value{}, err
	}
	for slot, t := range m.listeners {
		if t == nil {
			continue
		}
		f, err := t.New(e.state)
		if err != nil {
			return js.Value{}, err
		}
		if err := e.state.SetIndex(int64(slot), f); err != nil {
			return js.Value{}, err
		}
	}
	fn := func(slot int) js.Value {
		v, _ := at(e.state, slot)
		return v
	}
	on := func(o js.Value, event string, slot int, site js.FrameSite) error {
		return m.r.InFrame(site, js.Value{}, func() error {
			_, err := m.invoke(o, "on", m.str(event), fn(slot))
			return err
		})
	}
	willEmitClose := flags&fWillEmitClose != 0

	setHeader, err := stream.Get("setHeader")
	if err != nil {
		return js.Value{}, err
	}
	abort, err := stream.Get("abort")
	if err != nil {
		return js.Value{}, err
	}
	if setHeader.ToBoolean() && abort.IsFunction() {
		if err := on(stream, "complete", eOnfinish, m.fr.onComplete); err != nil {
			return js.Value{}, err
		}
		if !willEmitClose {
			if err := on(stream, "abort", eOnclose, m.fr.onAbort); err != nil {
				return js.Value{}, err
			}
		}
		req, err := stream.Get("req")
		if err != nil {
			return js.Value{}, err
		}
		if req.ToBoolean() {
			if err := m.r.InFrame(m.fr.onRequestNow, js.Value{}, func() error { return e.onrequest(js.Value{}) }); err != nil {
				return js.Value{}, err
			}
		} else if err := on(stream, "request", eOnrequest, m.fr.onRequest); err != nil {
			return js.Value{}, err
		}
	} else if writable && !wState.ToBoolean() {
		if err := on(stream, "end", eOnlegacyfinish, m.fr.onLegacyEnd); err != nil {
			return js.Value{}, err
		}
		if err := on(stream, "close", eOnlegacyfinish, m.fr.onLegacyClose); err != nil {
			return js.Value{}, err
		}
	}
	aborted, err := stream.Get("aborted")
	if err != nil {
		return js.Value{}, err
	}
	if !willEmitClose && aborted.IsBool() {
		if err := on(stream, "aborted", eOnclose, m.fr.onAborted); err != nil {
			return js.Value{}, err
		}
	}
	if err := on(stream, "end", eOnend, m.fr.onEnd); err != nil {
		return js.Value{}, err
	}
	if err := on(stream, "finish", eOnfinish, m.fr.onFinish); err != nil {
		return js.Value{}, err
	}
	errOpt, err := options.Get("error")
	if err != nil {
		return js.Value{}, err
	}
	if !(errOpt.IsBool() && !errOpt.ToBoolean()) {
		if err := on(stream, "error", eOnerror, m.fr.onError); err != nil {
			return js.Value{}, err
		}
	}
	if err := on(stream, "close", eOnclose, m.fr.onClose); err != nil {
		return js.Value{}, err
	}

	tick, err := m.closedTick(flags, stream, wState, rState)
	if err != nil {
		return js.Value{}, err
	}
	if tick >= 0 {
		if err := m.nextTick(fn(tick)); err != nil {
			return js.Value{}, err
		}
	}
	if signal.ToBoolean() && flags&fClosed == 0 {
		if err := m.watchSignal(e, signal, m.abort); err != nil {
			return js.Value{}, err
		}
	}
	return fn(eCleanup), nil
}

// closedTick is the slot of the listener node queues with process.nextTick when the stream is
// already done, or -1.
func (m *eosModule) closedTick(flags int64, stream, wState, rState js.Value) (int, error) {
	if flags&fClosed != 0 {
		return eOnclose, nil
	}
	readable, writable := flags&fReadable != 0, flags&fWritable != 0
	willEmitClose := flags&fWillEmitClose != 0
	we, err := m.u.stateGet(wState, "errorEmitted")
	if err != nil {
		return 0, err
	}
	re, err := m.u.stateGet(rState, "errorEmitted")
	if err != nil {
		return 0, err
	}
	if we.ToBoolean() || re.ToBoolean() {
		if !willEmitClose {
			return eOnclosed, nil
		}
		return -1, nil
	}
	u := m.u
	u.err = nil
	defer func() { u.err = nil }()
	isFalse := func(v js.Value) bool { return v.IsBool() && !v.ToBoolean() }
	if !readable && (!willEmitClose || u.isReadable(stream).ToBoolean()) &&
		(flags&fWritableFinished != 0 || isFalse(u.isWritable(stream))) {
		ok := wState.IsNullish()
		if !ok {
			pcb, err := m.u.stateGet(wState, "pendingcb")
			if err != nil {
				return 0, err
			}
			n, _ := pcb.ToNumber()
			ok = pcb.IsUndefined() || pcb.IsNumber() && n == 0
		}
		if u.err != nil {
			return 0, u.err
		}
		if ok {
			return eOnclosed, nil
		}
	}
	if !writable && (!willEmitClose || u.isWritable(stream).ToBoolean()) &&
		(flags&fReadableFinished != 0 || isFalse(u.isReadable(stream))) {
		if u.err != nil {
			return 0, u.err
		}
		return eOnclosed, nil
	}
	if u.err != nil {
		return 0, u.err
	}
	if rState.ToBoolean() {
		req, err := stream.Get("req")
		if err != nil {
			return 0, err
		}
		aborted, err := stream.Get("aborted")
		if err != nil {
			return 0, err
		}
		if req.ToBoolean() && aborted.ToBoolean() {
			return eOnclosed, nil
		}
	}
	return -1, nil
}

func (m *eosModule) addAbortListener() (js.Value, error) {
	al, err := builtin.Require(m.r, "internal/events/abort_listener")
	if err != nil {
		return js.Value{}, err
	}
	return al.Get("addAbortListener")
}

// eosWeb is node's eosWeb: callback after the web stream's closed promise settles.
func (m *eosModule) eosWeb(stream, signal, callback js.Value) (js.Value, error) {
	e, err := m.newState(stream, callback, signal, 0)
	if err != nil {
		return js.Value{}, err
	}
	if signal.ToBoolean() {
		if err := m.watchSignal(e, signal, m.webAbort); err != nil {
			return js.Value{}, err
		}
	}
	settled, err := m.webSettled.New(e.state)
	if err != nil {
		return js.Value{}, err
	}
	promise, ok, err := webstreams.ClosedPromise(m.r, stream)
	if err != nil {
		return js.Value{}, err
	}
	if !ok {
		closed, err := stream.GetKey(m.u.symbol("kIsClosedPromise"))
		if err != nil {
			return js.Value{}, err
		}
		if promise, err = closed.Get("promise"); err != nil {
			return js.Value{}, err
		}
	}
	then, err := primordial(m.r, "PromisePrototypeThen")
	if err != nil {
		return js.Value{}, err
	}
	if _, err := then.Call(js.Value{}, promise, settled, settled); err != nil {
		return js.Value{}, err
	}
	return m.nop, nil
}

// webAbortCall is eosWeb's abort.
func (m *eosModule) webAbortCall(c js.FunctionCall) error {
	e := eosCall{m: m, state: c.Data}
	if err := e.set(fAborted, true); err != nil {
		return err
	}
	signal, err := at(c.Data, eSignal)
	if err != nil {
		return err
	}
	return m.r.InFrame(m.fr.webAbortNew, c.This, func() error {
		ae, err := m.newAbortError(signal)
		if err != nil {
			return err
		}
		m.r.MoveFrame(m.fr.webAbort)
		return e.call(true, ae)
	})
}

// webSettledCall is eosWeb's reaction to the closed promise: the callback, on the next tick.
func (m *eosModule) webSettledCall(c js.FunctionCall) error {
	if (eosCall{m: m, state: c.Data}).flag(fAborted) {
		return nil
	}
	args, err := m.r.NewArray(c.Arguments...)
	if err != nil {
		return err
	}
	holder, err := m.r.NewArray(c.Data, args)
	if err != nil {
		return err
	}
	later, err := m.webLater.New(holder)
	if err != nil {
		return err
	}
	return m.nextTick(later)
}

func (m *eosModule) webLaterCall(c js.FunctionCall) error {
	state, err := at(c.Data, 0)
	if err != nil {
		return err
	}
	args, err := at(c.Data, 1)
	if err != nil {
		return err
	}
	n, err := args.Get("length")
	if err != nil {
		return err
	}
	f, _ := n.ToNumber()
	vals := make([]js.Value, int(f))
	for i := range vals {
		if vals[i], err = at(args, i); err != nil {
			return err
		}
	}
	return m.r.InFrame(m.fr.webLater, js.Value{}, func() error { return eosCall{m: m, state: state}.call(true, vals...) })
}

// finished is node's finished(stream, opts): a promise of eos.
func (m *eosModule) finished(c js.FunctionCall) (js.Value, error) {
	r := m.r
	stream, opts := c.Argument(0), c.Argument(1)
	autoCleanup := false
	if opts.IsNull() {
		opts = m.emptyObject
	}
	cleanupOpt, err := opts.Get("cleanup")
	if err != nil {
		return js.Value{}, err
	}
	if cleanupOpt.ToBoolean() {
		if err := errors.ValidateBoolean(r, cleanupOpt, "cleanup"); err != nil {
			return js.Value{}, err
		}
		autoCleanup = true
	}
	auto, err := r.ToValue(autoCleanup)
	if err != nil {
		return js.Value{}, err
	}
	data, err := r.NewArray(stream, opts, auto)
	if err != nil {
		return js.Value{}, err
	}
	executor, err := m.executor.New(data)
	if err != nil {
		return js.Value{}, err
	}
	promise, err := primordial(r, "Promise")
	if err != nil {
		return js.Value{}, err
	}
	return r.New(promise, executor)
}

func (m *eosModule) executorCall(c js.FunctionCall) error {
	stream, err := at(c.Data, 0)
	if err != nil {
		return err
	}
	opts, err := at(c.Data, 1)
	if err != nil {
		return err
	}
	auto, err := at(c.Data, 2)
	if err != nil {
		return err
	}
	settle, err := m.r.NewArray(c.Argument(0), c.Argument(1), js.Value{}, auto)
	if err != nil {
		return err
	}
	cb, err := m.settle.New(settle)
	if err != nil {
		return err
	}
	cleanup, err := m.eos(stream, opts, cb, false)
	if err != nil {
		return err
	}
	return settle.SetIndex(2, cleanup)
}

func (m *eosModule) settleCall(c js.FunctionCall) error {
	return m.r.InFrame(m.fr.settleCleanup, c.This, func() error { return m.settled(c.Data, c.Argument(0)) })
}

func (m *eosModule) settled(data, e js.Value) error {
	if auto, err := at(data, 3); err != nil {
		return err
	} else if auto.ToBoolean() {
		cleanup, err := at(data, 2)
		if err != nil {
			return err
		}
		if _, err := cleanup.Call(js.Value{}); err != nil {
			return err
		}
	}
	if e.ToBoolean() {
		reject, err := at(data, 1)
		if err != nil {
			return err
		}
		m.r.MoveFrame(m.fr.settleReject)
		_, err = reject.Call(js.Value{}, e)
		return err
	}
	resolve, err := at(data, 0)
	if err != nil {
		return err
	}
	m.r.MoveFrame(m.fr.settleResolve)
	_, err = resolve.Call(js.Value{})
	return err
}

// templates makes the module's function templates.
func (m *eosModule) templates() error {
	state := func(fn func(e eosCall, this js.Value) error) func(c js.FunctionCall) error {
		return func(c js.FunctionCall) error { return fn(eosCall{m: m, state: c.Data}, c.This) }
	}
	for _, t := range []struct {
		dst    **js.FunctionTemplate
		name   string
		length int
		fn     func(c js.FunctionCall) error
	}{
		{&m.listeners[eOnfinish], "onfinish", 0, state(eosCall.onfinish)},
		{&m.listeners[eOnend], "onend", 0, state(eosCall.onend)},
		{&m.listeners[eOnerror], "onerror", 1, func(c js.FunctionCall) error {
			return m.r.InFrame(m.fr.onerror, c.This, func() error {
				return eosCall{m: m, state: c.Data}.call(false, c.Argument(0))
			})
		}},
		{&m.listeners[eOnclose], "onclose", 0, state(eosCall.onclose)},
		{&m.listeners[eOnclosed], "onclosed", 0, state(eosCall.onclosed)},
		{&m.listeners[eOnrequest], "onrequest", 0, state(eosCall.onrequest)},
		{&m.listeners[eOnlegacyfinish], "onlegacyfinish", 0, state(eosCall.onlegacyfinish)},
		{&m.listeners[eCleanup], "cleanup", 0, state(eosCall.cleanup)},
		{&m.abort, "abort", 0, state(eosCall.abort)},
		{&m.webAbort, "abort", 0, m.webAbortCall},
		{&m.webSettled, "resolverFn", 0, m.webSettledCall},
		{&m.webLater, "", 0, m.webLaterCall},
		{&m.executor, "", 2, m.executorCall},
		{&m.settle, "", 1, m.settleCall},
	} {
		fn := t.fn
		tmpl, err := m.r.NewFunctionTemplate(t.name, t.length, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, fn(c)
		})
		if err != nil {
			return err
		}
		*t.dst = tmpl
	}
	return nil
}

func loadEOS(r *js.Runtime, module js.Value) error {
	u, err := utilsOf(r)
	if err != nil {
		return err
	}
	m := &eosModule{r: r, u: u, fr: newEOSFrames(r)}
	if err := m.templates(); err != nil {
		return err
	}
	ie, err := builtin.Require(r, "internal/errors")
	if err != nil {
		return err
	}
	if m.abortError, err = ie.Get("AbortError"); err != nil {
		return err
	}
	codes, err := ie.Get("codes")
	if err != nil {
		return err
	}
	if m.prematureClose, err = codes.Get("ERR_STREAM_PREMATURE_CLOSE"); err != nil {
		return err
	}
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	if m.emptyObject, err = util.Get("kEmptyObject"); err != nil {
		return err
	}
	nop, err := r.NewScopedMethod("nop", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	if err != nil {
		return err
	}
	m.abortError, m.prematureClose, m.emptyObject, m.nop = m.abortError.Keep(), m.prematureClose.Keep(), m.emptyObject.Keep(), nop.Keep()
	eos, err := goutil.ScopedFunction(r, "eos", 3, func(c js.FunctionCall) (js.Value, error) {
		return m.eos(c.Argument(0), c.Argument(1), c.Argument(2), len(c.Arguments) == 2)
	})
	if err != nil {
		return err
	}
	finished, err := goutil.ScopedFunction(r, "finished", 2, m.finished)
	if err != nil {
		return err
	}
	if err := eos.Set("finished", finished); err != nil {
		return err
	}
	return module.Set("exports", eos)
}

func init() { builtin.RegisterInternal("internal/streams/end-of-stream", loadEOS) }
