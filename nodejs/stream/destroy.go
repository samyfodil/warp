package stream

import (
	stderrors "errors"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// Stream state bits (lib/internal/streams/utils.js), in each state's [kState].
const (
	kObjectMode = 1 << iota
	kErrorEmitted
	kAutoDestroy
	kEmitClose
	kDestroyed
	kClosed
	kCloseEmitted
	kErrored
	kConstructed
)

// destroyMod is node's lib/internal/streams/destroy.js: destroy and undestroy (stream methods),
// errorOrDestroy, construct and destroyer.
type destroyMod struct {
	r                                   *js.Runtime
	u                                   *utils
	kState, kDestroy, kConstruct        js.Value
	abortError, aggregate, multipleCall js.Value
	// made once, given their stream through process.nextTick's arguments
	emitErrorCloseNT, emitCloseNT, emitErrorNT, constructNT, emitCloseLegacy, emitErrorCloseLegacy js.Value
	// per-call functions: data [err, cb]; [self, cb, called]; [stream, called]; [onConstruct]
	deferred, onDestroyT, onConstructT, constructDone *js.FunctionTemplate
	fr                                                destroyFrames
}

func (d *destroyMod) str(s string) js.Value { return d.u.name(s) }

func (d *destroyMod) invoke(o js.Value, method string, args ...any) (js.Value, error) {
	f, err := o.Get(method)
	if err != nil {
		return js.Value{}, err
	}
	vals := make([]js.Value, len(args))
	for i, a := range args {
		switch x := a.(type) {
		case js.Value:
			vals[i] = x
		case string:
			vals[i] = d.str(x)
		}
	}
	return f.Call(o, vals...)
}

func (d *destroyMod) nextTick(fn js.Value, args ...js.Value) error {
	return d.u.nextTick(fn, args...)
}

// bits is state[kState], 0 for no state.
func (d *destroyMod) bits(state js.Value) (int64, error) {
	if !state.ToBoolean() {
		return 0, nil
	}
	if b, ok := stateBits(state); ok {
		return b, nil
	}
	v, err := state.GetKey(d.kState)
	if err != nil {
		return 0, err
	}
	n, _ := v.ToNumber()
	return int64(n), nil
}

func (d *destroyMod) has(state js.Value, bit int64) (bool, error) {
	b, err := d.bits(state)
	return b&bit != 0, err
}

// update sets state[kState] = (state[kState] | set) &^ clear when there is a state.
func (d *destroyMod) update(state js.Value, set, clear int64) error {
	if !state.ToBoolean() {
		return nil
	}
	if b, ok := stateBits(state); ok {
		setStateBits(state, (b|set)&^clear)
		return nil
	}
	b, err := d.bits(state)
	if err != nil {
		return err
	}
	v, err := d.r.ToValue(float64((b | set) &^ clear))
	if err != nil {
		return err
	}
	return state.SetKey(d.kState, v)
}

func (d *destroyMod) states(stream js.Value) (rs, ws js.Value, err error) {
	if rs, err = stream.GetProp(d.u.k.readableState); err != nil {
		return
	}
	ws, err = stream.GetProp(d.u.k.writableState)
	return
}

func (d *destroyMod) checkError(err, w, r js.Value) error {
	if !err.ToBoolean() {
		return nil
	}
	if _, e := err.Get("stack"); e != nil {
		return e
	}
	for _, s := range []js.Value{w, r} {
		if !s.ToBoolean() {
			continue
		}
		errored, e := d.u.stateGet(s, "errored")
		if e != nil {
			return e
		}
		if !errored.ToBoolean() {
			if e := d.u.stateSet(s, "errored", err); e != nil {
				return e
			}
		}
	}
	return nil
}

// destroy is Readable/Writable.prototype.destroy(err, cb).
func (d *destroyMod) destroy(c js.FunctionCall) (js.Value, error) {
	this, err, cb := c.This, c.Argument(0), c.Argument(1)
	r, w, e := d.states(this)
	if e != nil {
		return js.Value{}, e
	}
	s := w
	if !s.ToBoolean() {
		s = r
	}
	wd, e := d.has(w, kDestroyed)
	if e != nil {
		return js.Value{}, e
	}
	rd, e := d.has(r, kDestroyed)
	if e != nil {
		return js.Value{}, e
	}
	if wd || rd {
		if cb.IsFunction() {
			if e := d.r.InFrame(d.fr.destroyedCb, this, func() error {
				_, e := cb.Call(js.Value{})
				return e
			}); e != nil {
				return js.Value{}, e
			}
		}
		return this, nil
	}
	if e := d.checkError(err, w, r); e != nil {
		return js.Value{}, e
	}
	if e := d.update(w, kDestroyed, 0); e != nil {
		return js.Value{}, e
	}
	if e := d.update(r, kDestroyed, 0); e != nil {
		return js.Value{}, e
	}
	constructed, e := d.has(s, kConstructed)
	if e != nil {
		return js.Value{}, e
	}
	if !constructed {
		data, e := d.r.NewArray(err, cb)
		if e != nil {
			return js.Value{}, e
		}
		later, e := d.deferred.New(data)
		if e != nil {
			return js.Value{}, e
		}
		return this, d.r.InFrame(d.fr.destroyOnce, this, func() error {
			_, e := d.invoke(this, "once", d.kDestroy, later)
			return e
		})
	}
	return this, d.r.InFrame(d.fr.destroyNow, this, func() error { return d.doDestroy(this, err, cb) })
}

// doDestroy is node's _destroy(self, err, cb): self._destroy(err || null, onDestroy).
func (d *destroyMod) doDestroy(self, err, cb js.Value) error {
	data, e := d.r.NewArray(self, cb, js.Value{})
	if e != nil {
		return e
	}
	onDestroy, e := d.onDestroyT.New(data)
	if e != nil {
		return e
	}
	if !err.ToBoolean() {
		if err, e = d.r.ToValue(nil); e != nil {
			return e
		}
	}
	return d.r.InFrame(d.fr.underDestroy, js.Value{}, func() error {
		_, e := d.invoke(self, "_destroy", err, onDestroy)
		var ex *js.Exception
		if !stderrors.As(e, &ex) {
			return e
		}
		d.r.MoveFrame(d.fr.underThrew)
		_, e = onDestroy.Call(js.Value{}, ex.Value())
		return e
	})
}

func (d *destroyMod) onDestroy(self, err, cb js.Value) error {
	r, w, e := d.states(self)
	if e != nil {
		return e
	}
	if e := d.checkError(err, w, r); e != nil {
		return e
	}
	if e := d.update(w, kClosed, 0); e != nil {
		return e
	}
	if e := d.update(r, kClosed, 0); e != nil {
		return e
	}
	if cb.IsFunction() {
		if e := d.r.InFrame(d.fr.onDestroyCb, js.Value{}, func() error {
			_, e := cb.Call(js.Value{}, err)
			return e
		}); e != nil {
			return e
		}
	}
	if err.ToBoolean() {
		return d.nextTick(d.emitErrorCloseNT, self, err)
	}
	return d.nextTick(d.emitCloseNT, self)
}

func (d *destroyMod) doEmitClose(self js.Value) error {
	r, w, e := d.states(self)
	if e != nil {
		return e
	}
	if e := d.update(w, kCloseEmitted, 0); e != nil {
		return e
	}
	if e := d.update(r, kCloseEmitted, 0); e != nil {
		return e
	}
	wc, e := d.has(w, kEmitClose)
	if e != nil {
		return e
	}
	rc, e := d.has(r, kEmitClose)
	if e != nil {
		return e
	}
	if wc || rc {
		e = d.r.InFrame(d.fr.emitClose, js.Value{}, func() error {
			_, e := d.u.ee.Emit(self, d.str("close"))
			return e
		})
	}
	return e
}

func (d *destroyMod) doEmitError(self, err js.Value) error {
	r, w, e := d.states(self)
	if e != nil {
		return e
	}
	we, e := d.has(w, kErrorEmitted)
	if e != nil {
		return e
	}
	re, e := d.has(r, kErrorEmitted)
	if e != nil || we || re {
		return e
	}
	if e := d.update(w, kErrorEmitted, 0); e != nil {
		return e
	}
	if e := d.update(r, kErrorEmitted, 0); e != nil {
		return e
	}
	return d.r.InFrame(d.fr.emitError, js.Value{}, func() error {
		_, e := d.u.ee.Emit(self, d.str("error"), err)
		return e
	})
}

func (d *destroyMod) undestroy(c js.FunctionCall) (js.Value, error) {
	r, w, e := d.states(c.This)
	if e != nil {
		return js.Value{}, e
	}
	set := func(s js.Value, kv ...any) error {
		for i := 0; i+1 < len(kv); i += 2 {
			if e := s.Set(kv[i].(string), kv[i+1]); e != nil {
				return e
			}
		}
		return nil
	}
	sideFalse := func(s js.Value, side string) (bool, error) {
		v, e := s.Get(side)
		return v.IsBool() && !v.ToBoolean(), e
	}
	// A state made here takes the writes as its accessors do, in its bits; errored = null clears the
	// bit that says it holds one.
	reset := func(s js.Value, gone bool, clear, ended int64) {
		b, _ := stateBits(s)
		b = b&^(clear|ended) | kConstructed
		if gone {
			b |= ended
		}
		setStateBits(s, b)
	}
	const cleared = kClosed | kCloseEmitted | kDestroyed | kErrored | kErrorEmitted
	if r.ToBoolean() {
		gone, e := sideFalse(r, "readable")
		if e != nil {
			return js.Value{}, e
		}
		if _, ok := stateBits(r); ok {
			reset(r, gone, cleared|rReading, rEnded|rEndEmitted)
		} else if e := set(r, "constructed", true, "closed", false, "closeEmitted", false, "destroyed", false,
			"errored", nil, "errorEmitted", false, "reading", false, "ended", gone, "endEmitted", gone); e != nil {
			return js.Value{}, e
		}
	}
	if w.ToBoolean() {
		if b, ok := stateBits(w); ok {
			reset(w, b&(wHasWritable|wWritable) == wHasWritable, cleared|wFinalCalled|wPrefinished,
				wEnded|wEnding|wFinished)
			return js.Value{}, nil
		}
		gone, e := sideFalse(w, "writable")
		if e != nil {
			return js.Value{}, e
		}
		if e := set(w, "constructed", true, "destroyed", false, "closed", false, "closeEmitted", false, "errored", nil,
			"errorEmitted", false, "finalCalled", false, "prefinished", false, "ended", gone, "ending", gone,
			"finished", gone); e != nil {
			return js.Value{}, e
		}
	}
	return js.Value{}, nil
}

// destroyedFlag is state[kState] ? state[kState] & kDestroyed : state.destroyed.
func (d *destroyMod) destroyedFlag(s js.Value) (bool, error) {
	if !s.ToBoolean() {
		return false, nil
	}
	b, e := d.bits(s)
	if e != nil {
		return false, e
	}
	if b != 0 {
		return b&kDestroyed != 0, nil
	}
	v, e := d.u.stateGet(s, "destroyed")
	return v.ToBoolean(), e
}

func (d *destroyMod) errorOrDestroy(stream, err js.Value, sync bool) error {
	r, w, e := d.states(stream)
	if e != nil {
		return e
	}
	for _, s := range []js.Value{w, r} {
		if gone, e := d.destroyedFlag(s); e != nil || gone {
			return e
		}
	}
	ra, e := d.has(r, kAutoDestroy)
	if e != nil {
		return e
	}
	wa, e := d.has(w, kAutoDestroy)
	if e != nil {
		return e
	}
	if ra || wa {
		return d.r.InFrame(d.fr.autoDestroy, js.Value{}, func() error {
			_, e := d.invoke(stream, "destroy", err)
			return e
		})
	}
	if !err.ToBoolean() {
		return nil
	}
	if _, e := err.Get("stack"); e != nil {
		return e
	}
	for _, s := range []js.Value{w, r} {
		if !s.ToBoolean() {
			continue
		}
		if errored, e := d.has(s, kErrored); e != nil {
			return e
		} else if !errored {
			if e := d.u.stateSet(s, "errored", err); e != nil {
				return e
			}
		}
	}
	if sync {
		return d.nextTick(d.emitErrorNT, stream, err)
	}
	return d.r.InFrame(d.fr.emitErrorNow, js.Value{}, func() error { return d.doEmitError(stream, err) })
}

func (d *destroyMod) construct(stream, cb js.Value) error {
	ctor, e := stream.Get("_construct")
	if e != nil || !ctor.IsFunction() {
		return e
	}
	r, w, e := d.states(stream)
	if e != nil {
		return e
	}
	if e := d.update(r, 0, kConstructed); e != nil {
		return e
	}
	if e := d.update(w, 0, kConstructed); e != nil {
		return e
	}
	var n js.Value
	if e := d.r.InFrame(d.fr.constructOnce, js.Value{}, func() error {
		if _, e := d.invoke(stream, "once", d.kConstruct, cb); e != nil {
			return e
		}
		d.r.MoveFrame(d.fr.constructCount)
		var e error
		n, e = d.invoke(stream, "listenerCount", d.kConstruct)
		return e
	}); e != nil {
		return e
	}
	if f, _ := n.ToNumber(); f > 1 {
		return nil
	}
	return d.nextTick(d.constructNT, stream)
}

// deferredDestroy is the kDestroy listener destroy adds while the stream constructs.
func (d *destroyMod) deferredDestroy(c js.FunctionCall) (js.Value, error) {
	err, e := at(c.Data, 0)
	if e != nil {
		return js.Value{}, e
	}
	cb, e := at(c.Data, 1)
	if e != nil {
		return js.Value{}, e
	}
	agg, e := d.aggregate.Call(js.Value{}, c.Argument(0), err)
	if e != nil {
		return js.Value{}, e
	}
	return js.Value{}, d.r.InFrame(d.fr.deferred, c.This, func() error { return d.doDestroy(c.This, agg, cb) })
}

// onDestroyCall is _destroy's onDestroy callback; calls after the first do nothing.
func (d *destroyMod) onDestroyCall(c js.FunctionCall) (js.Value, error) {
	if ok, e := first(c.Data, 2); e != nil || !ok {
		return js.Value{}, e
	}
	self, e := at(c.Data, 0)
	if e != nil {
		return js.Value{}, e
	}
	cb, e := at(c.Data, 1)
	if e != nil {
		return js.Value{}, e
	}
	return js.Value{}, d.onDestroy(self, c.Argument(0), cb)
}

// onConstruct is constructNT's onConstruct.
func (d *destroyMod) onConstruct(c js.FunctionCall) (js.Value, error) {
	stream, e := at(c.Data, 0)
	if e != nil {
		return js.Value{}, e
	}
	err := c.Argument(0)
	ok, e := first(c.Data, 1)
	if e != nil {
		return js.Value{}, e
	}
	if !ok {
		return js.Value{}, d.r.InFrame(d.fr.constructMultiple, js.Value{}, func() error {
			if err.IsNullish() {
				d.r.MoveFrame(d.fr.constructMultipleNew)
				if err, e = d.r.New(d.multipleCall); e != nil {
					return e
				}
				d.r.MoveFrame(d.fr.constructMultiple)
			}
			return d.errorOrDestroy(stream, err, false)
		})
	}
	r, w, e := d.states(stream)
	if e != nil {
		return js.Value{}, e
	}
	s := w
	if !s.ToBoolean() {
		s = r
	}
	if e := d.update(r, kConstructed, 0); e != nil {
		return js.Value{}, e
	}
	if e := d.update(w, kConstructed, 0); e != nil {
		return js.Value{}, e
	}
	destroyed, e := d.u.stateGet(s, "destroyed")
	if e != nil {
		return js.Value{}, e
	}
	switch {
	case destroyed.ToBoolean():
		e = d.r.InFrame(d.fr.constructDestroy, js.Value{}, func() error {
			_, e := d.u.ee.Emit(stream, d.kDestroy, err)
			return e
		})
	case err.ToBoolean():
		e = d.r.InFrame(d.fr.constructError, js.Value{}, func() error { return d.errorOrDestroy(stream, err, true) })
	default:
		e = d.r.InFrame(d.fr.constructEmit, js.Value{}, func() error {
			_, e := d.u.ee.Emit(stream, d.kConstruct)
			return e
		})
	}
	return js.Value{}, e
}

func (d *destroyMod) doConstructNT(stream js.Value) error {
	data, e := d.r.NewArray(stream, js.Value{})
	if e != nil {
		return e
	}
	onConstruct, e := d.onConstructT.New(data)
	if e != nil {
		return e
	}
	holder, e := d.r.NewArray(onConstruct)
	if e != nil {
		return e
	}
	done, e := d.constructDone.New(holder)
	if e != nil {
		return e
	}
	if e := d.r.InFrame(d.fr.underConstruct, js.Value{}, func() error {
		_, e := d.invoke(stream, "_construct", done)
		return e
	}); e != nil {
		var ex *js.Exception
		if !stderrors.As(e, &ex) {
			return e
		}
		return d.nextTick(onConstruct, ex.Value())
	}
	return nil
}

func (d *destroyMod) isRequest(stream js.Value) (bool, error) {
	setHeader, e := stream.Get("setHeader")
	if e != nil || !setHeader.ToBoolean() {
		return false, e
	}
	abort, e := stream.Get("abort")
	return abort.IsFunction(), e
}

func (d *destroyMod) destroyer(stream, err js.Value) error {
	if !stream.ToBoolean() {
		return nil
	}
	u := d.u
	read := func(f func() bool) (bool, error) {
		u.err = nil
		v := f()
		e := u.err
		u.err = nil
		return v, e
	}
	gone, e := read(func() bool { g, _ := u.isDestroyed(stream); return g })
	if e != nil || gone {
		return e
	}
	if !err.ToBoolean() {
		finished, e := read(func() bool { return u.isFinished(stream, js.Value{}).ToBoolean() })
		if e != nil {
			return e
		}
		if !finished {
			if err, e = d.r.New(d.abortError); e != nil {
				return e
			}
		}
	}
	serverRequest, e := read(func() bool { return u.isServerRequest(stream) })
	if e != nil {
		return e
	}
	req, e := stream.Get("req")
	if e != nil {
		return e
	}
	isReq := false
	if !serverRequest {
		isReq, e = d.isRequest(stream)
	}
	if e != nil {
		return e
	}
	reqIsReq := false
	if !serverRequest && !isReq && req.ToBoolean() {
		if reqIsReq, e = d.isRequest(req); e != nil {
			return e
		}
	}
	r := d.r
	if e := r.InFrame(d.fr.destroyerReq, js.Value{}, func() error {
		switch {
		case serverRequest:
			if e := stream.Set("socket", nil); e != nil {
				return e
			}
			_, e := d.invoke(stream, "destroy", err)
			return e
		case isReq:
			r.MoveFrame(d.fr.destroyerAbort)
			_, e := d.invoke(stream, "abort")
			return e
		case reqIsReq:
			r.MoveFrame(d.fr.destroyerReqAbort)
			_, e := d.invoke(req, "abort")
			return e
		}
		destroy, e := stream.Get("destroy")
		if e != nil {
			return e
		}
		if destroy.IsFunction() {
			r.MoveFrame(d.fr.destroyerDestroy)
			_, e := destroy.Call(stream, err)
			return e
		}
		closeFn, e := stream.Get("close")
		switch {
		case e != nil:
			return e
		case closeFn.IsFunction():
			r.MoveFrame(d.fr.destroyerClose)
			_, e := closeFn.Call(stream)
			return e
		case err.ToBoolean():
			return d.nextTick(d.emitErrorCloseLegacy, stream, err)
		}
		return d.nextTick(d.emitCloseLegacy, stream)
	}); e != nil {
		return e
	}
	destroyed, e := stream.Get("destroyed")
	if e != nil || destroyed.ToBoolean() {
		return e
	}
	t, e := d.r.ToValue(true)
	if e != nil {
		return e
	}
	return stream.SetKey(u.kIsDestroyed, t)
}

type destroyKey struct{}

// destroyOf is r's destroy module, made on first use.
func destroyOf(r *js.Runtime) (*destroyMod, error) {
	if d, ok := r.Data(destroyKey{}).(*destroyMod); ok {
		return d, nil
	}
	var d *destroyMod
	err := r.Unscoped(func() (err error) {
		d, err = newDestroy(r)
		return err
	})
	if err != nil {
		return nil, err
	}
	r.SetData(destroyKey{}, d)
	return d, nil
}

func newDestroy(r *js.Runtime) (*destroyMod, error) {
	u, err := utilsOf(r)
	if err != nil {
		return nil, err
	}
	d := &destroyMod{r: r, u: u, kState: u.symbol("kState"), fr: newDestroyFrames(r)}
	for _, s := range []struct {
		dst  *js.Value
		name string
	}{{&d.kDestroy, "kDestroy"}, {&d.kConstruct, "kConstruct"}} {
		sym, err := r.NewSymbol(s.name)
		if err != nil {
			return nil, err
		}
		*s.dst = sym.Keep()
	}
	ie, err := builtin.Require(r, "internal/errors")
	if err != nil {
		return nil, err
	}
	if d.abortError, err = ie.Get("AbortError"); err != nil {
		return nil, err
	}
	if d.aggregate, err = ie.Get("aggregateTwoErrors"); err != nil {
		return nil, err
	}
	codes, err := ie.Get("codes")
	if err != nil {
		return nil, err
	}
	if d.multipleCall, err = codes.Get("ERR_MULTIPLE_CALLBACK"); err != nil {
		return nil, err
	}
	d.abortError, d.aggregate, d.multipleCall = d.abortError.Keep(), d.aggregate.Keep(), d.multipleCall.Keep()
	for _, t := range []struct {
		dst    **js.FunctionTemplate
		name   string
		length int
		fn     js.Func
	}{
		{&d.deferred, "", 1, d.deferredDestroy},
		{&d.onDestroyT, "onDestroy", 1, d.onDestroyCall},
		{&d.onConstructT, "onConstruct", 1, d.onConstruct},
		{&d.constructDone, "", 1, func(c js.FunctionCall) (js.Value, error) {
			onConstruct, e := at(c.Data, 0)
			if e != nil {
				return js.Value{}, e
			}
			return js.Value{}, d.nextTick(onConstruct, c.Argument(0))
		}},
	} {
		if *t.dst, err = r.NewFunctionTemplate(t.name, t.length, t.fn); err != nil {
			return nil, err
		}
	}
	for _, f := range []struct {
		dst *js.Value
		fn  func(c js.FunctionCall) error
	}{
		{&d.emitErrorCloseNT, func(c js.FunctionCall) error {
			return r.InFrame(d.fr.errorClose, js.Value{}, func() error {
				if e := d.doEmitError(c.Argument(0), c.Argument(1)); e != nil {
					return e
				}
				r.MoveFrame(d.fr.errorCloseClose)
				return d.doEmitClose(c.Argument(0))
			})
		}},
		{&d.emitCloseNT, func(c js.FunctionCall) error { return d.doEmitClose(c.Argument(0)) }},
		{&d.emitErrorNT, func(c js.FunctionCall) error { return d.doEmitError(c.Argument(0), c.Argument(1)) }},
		{&d.constructNT, func(c js.FunctionCall) error { return d.doConstructNT(c.Argument(0)) }},
		{&d.emitCloseLegacy, func(c js.FunctionCall) error {
			return r.InFrame(d.fr.legacyClose, js.Value{}, func() error {
				_, e := d.u.ee.Emit(c.Argument(0), d.str("close"))
				return e
			})
		}},
		{&d.emitErrorCloseLegacy, func(c js.FunctionCall) error {
			if e := r.InFrame(d.fr.legacyError, js.Value{}, func() error {
				_, e := d.u.ee.Emit(c.Argument(0), d.str("error"), c.Argument(1))
				return e
			}); e != nil {
				return e
			}
			return d.nextTick(d.emitCloseLegacy, c.Argument(0))
		}},
	} {
		fn := f.fn
		v, err := r.NewScopedMethod("", 0, func(c js.FunctionCall) (js.Value, error) { return js.Value{}, fn(c) })
		if err != nil {
			return nil, err
		}
		*f.dst = v.Keep()
	}
	return d, nil
}

func loadDestroy(r *js.Runtime, module js.Value) error {
	d, err := destroyOf(r)
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, f := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"construct", 2, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, d.construct(c.Argument(0), c.Argument(1))
		}},
		{"destroyer", 2, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, d.destroyer(c.Argument(0), c.Argument(1))
		}},
		{"destroy", 2, d.destroy},
		{"undestroy", 0, d.undestroy},
		{"errorOrDestroy", 3, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, d.errorOrDestroy(c.Argument(0), c.Argument(1), c.Argument(2).ToBoolean())
		}},
	} {
		fn, err := goutil.ScopedFunction(r, f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		if err := exports.Set(f.name, fn); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

func init() { builtin.RegisterInternal("internal/streams/destroy", loadDestroy) }
