package stream

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/agen"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodeutil"
	"github.com/samyfodil/warp/nodejs/webstreams"
)

// adaptersMod is node's lib/internal/webstreams/adapters.js: a web stream over a node stream
// (Readable.toWeb, Writable.toWeb, Duplex.toWeb), a node stream over web streams (fromWeb), and a
// web stream over a StreamBase handle. Each adapter's closures share a state object; the reactions
// to the web side's promises are module functions the state is bound to ahead of the value.
type adaptersMod struct {
	r  *js.Runtime
	u  *utils
	a  *agen.Machines
	d  *destroyMod
	rm *readableMod
	wm *writableMod
	dm *duplexMod

	eos, abortError, prematureClose, invalidState, errnoException js.Value
	typeError, uint8Array, encoder, emptyObject                   js.Value
	readableStream, writableStream, countStrategy, byteStrategy   js.Value
	safePromiseAll, safeFinally, withResolvers                    js.Value
	getBuffer, getByteOffset, getByteLength                       js.Value
	zlibFailures                                                  map[string]bool
	exports                                                       js.Value

	// Called with the state, and the like, ahead of a reaction's value.
	nop, ondone, truthy, thrower, destroyLater, settleOK, settleErr js.Value
	writevReady, writevDone, writeReady, writeDone                  js.Value
	finalDone, readOK, readErr, destroyDone                         js.Value
	wClosedOK, wClosedErr, rClosedOK, rClosedErr                    js.Value
	sbWriteNext, sbWriteErr, sbWriteComplete                        js.Value

	twDrain, twFinished, twStart, twWrite, twAbort, twClose, twClearBP *js.FunctionTemplate
	trData, trFinished, trStart, trPull, trCancel                      *js.FunctionTemplate
	nsWritev, nsWrite, nsFinal, nsRead, nsWriteChunk                   *js.FunctionTemplate
	fwDestroy, frDestroy, dfDestroy                                    *js.FunctionTemplate
	sbWrite, sbClose, sbShutdown, sbOnread, sbStart, sbPull, sbCancel  *js.FunctionTemplate

	sb *streamBaseBinding
}

// streamBaseBinding is what the StreamBase adapters take from internalBinding('stream_wrap') and
// internalBinding('uv'), read on their first use.
type streamBaseBinding struct {
	writeWrap, shutdownWrap, state      js.Value
	readBytesOrError, lastWriteWasAsync int64
	eof                                 float64
}

// Writable.toWeb's state: a web stream over a node Writable.
const (
	twStream = iota
	twController
	twBackpressure // the promise a write waits for 'drain' on, or undefined
	twClosed       // the promise close waits for the end on, or undefined
	twCleanup
	twCount
)

// Readable.toWeb's.
const (
	trStream = iota
	trController
	trCleanup
	trFlags
	trCount
)

const (
	trfCanceled = 1 << iota
	trfObjectMode
)

// A node stream over web streams: Writable.fromWeb's, Readable.fromWeb's, Duplex.fromWeb's.
const (
	nsStream = iota
	nsWriter
	nsReader
	nsWriteChunk // writev's (data) => writer.write(data.chunk), made on its first use
	nsFlags
	nsCount
)

const (
	nsfWritableClosed = 1 << iota
	nsfReadableClosed
	nsfDecodeStrings
	nsfObjectMode
)

// A web stream over a StreamBase.
const (
	sbHandle = iota
	sbController
	sbCurrent // the last write's promise
	sbOndone
	sbCount
)

type adaptersKey struct{}

func adaptersOf(r *js.Runtime) (*adaptersMod, error) {
	if m, ok := r.Data(adaptersKey{}).(*adaptersMod); ok {
		return m, nil
	}
	var m *adaptersMod
	err := r.Unscoped(func() (err error) {
		m, err = newAdapters(r)
		return err
	})
	if err != nil {
		return nil, err
	}
	r.SetData(adaptersKey{}, m)
	return m, nil
}

func newAdapters(r *js.Runtime) (*adaptersMod, error) {
	m := &adaptersMod{r: r}
	var err error
	if m.u, err = utilsOf(r); err != nil {
		return nil, err
	}
	if m.a, err = agen.Of(r); err != nil {
		return nil, err
	}
	if m.d, err = destroyOf(r); err != nil {
		return nil, err
	}
	if m.dm, err = duplexOf(r); err != nil {
		return nil, err
	}
	m.rm, m.wm = m.dm.rm, m.dm.wm
	ie, err := builtin.Require(r, "internal/errors")
	if err != nil {
		return nil, err
	}
	codes, err := ie.Get("codes")
	if err != nil {
		return nil, err
	}
	web, err := webstreams.Exports(r)
	if err != nil {
		return nil, err
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return nil, err
	}
	for _, v := range []struct {
		dst      *js.Value
		from     js.Value
		id, name string
	}{
		{&m.abortError, ie, "", "AbortError"},
		{&m.errnoException, ie, "", "ErrnoException"},
		{&m.prematureClose, codes, "", "ERR_STREAM_PREMATURE_CLOSE"},
		{&m.invalidState, codes, "", "ERR_INVALID_STATE"},
		{&m.eos, js.Value{}, "internal/streams/end-of-stream", ""},
		{&m.emptyObject, js.Value{}, "internal/util", "kEmptyObject"},
		{&m.readableStream, web, "", "ReadableStream"},
		{&m.writableStream, web, "", "WritableStream"},
		{&m.countStrategy, web, "", "CountQueuingStrategy"},
		{&m.byteStrategy, web, "", "ByteLengthQueuingStrategy"},
		{&m.typeError, prim, "", "TypeError"},
		{&m.uint8Array, prim, "", "Uint8Array"},
		{&m.safePromiseAll, prim, "", "SafePromiseAll"},
		{&m.safeFinally, prim, "", "SafePromisePrototypeFinally"},
		{&m.withResolvers, prim, "", "PromiseWithResolvers"},
		{&m.getBuffer, prim, "", "TypedArrayPrototypeGetBuffer"},
		{&m.getByteOffset, prim, "", "TypedArrayPrototypeGetByteOffset"},
		{&m.getByteLength, prim, "", "TypedArrayPrototypeGetByteLength"},
	} {
		x := v.from
		if v.id != "" {
			if x, err = builtin.Require(r, v.id); err != nil {
				return nil, err
			}
		}
		if v.name != "" {
			if x, err = x.Get(v.name); err != nil {
				return nil, err
			}
		}
		*v.dst = x.Keep()
	}
	enc, err := builtin.Require(r, "internal/encoding")
	if err != nil {
		return nil, err
	}
	encoderCtor, err := enc.Get("TextEncoder")
	if err != nil {
		return nil, err
	}
	if m.encoder, err = r.New(encoderCtor); err != nil {
		return nil, err
	}
	m.encoder = m.encoder.Keep()
	if err := m.zlibCodes(); err != nil {
		return nil, err
	}
	if err := m.functions(); err != nil {
		return nil, err
	}
	if err := m.templates(); err != nil {
		return nil, err
	}
	return m, m.exportsObject()
}

// zlibCodes is ZLIB_FAILURES: the names of zlib's negative constants, and Z_NEED_DICT.
func (m *adaptersMod) zlibCodes() error {
	m.zlibFailures = map[string]bool{"Z_NEED_DICT": true}
	constants, err := builtin.Binding(m.r, "constants")
	if err != nil {
		return err
	}
	zlib, err := constants.Get("zlib")
	if err != nil || !zlib.IsObject() {
		return err
	}
	keys, err := zlib.Keys()
	if err != nil {
		return err
	}
	for _, k := range keys {
		v, err := zlib.Get(k)
		if err != nil {
			return err
		}
		if n, _ := v.ToNumber(); v.IsNumber() && n < 0 {
			m.zlibFailures[k] = true
		}
	}
	return nil
}

func (m *adaptersMod) functions() error {
	r := m.r
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     func(c js.FunctionCall) (js.Value, error)
	}{
		{&m.nop, "", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil }},
		{&m.ondone, "ondone", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil }},
		{&m.truthy, "", 1, func(c js.FunctionCall) (js.Value, error) { return c.Argument(0), nil }},
		{&m.thrower, "", 1, func(c js.FunctionCall) (js.Value, error) { return js.Value{}, r.Throw(c.Argument(0)) }},
		{&m.destroyLater, "", 2, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.d.destroyer(c.Argument(0), c.Argument(1))
		}},
		{&m.settleOK, "", 2, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, r.ResolvePromise(c.Argument(0), js.Value{})
		}},
		{&m.settleErr, "", 2, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, r.RejectPromise(c.Argument(0), c.Argument(1))
		}},
		{&m.writevReady, "", 4, m.writevReadyCall},
		{&m.writevDone, "", 4, m.writevDoneCall},
		{&m.writeReady, "", 4, m.writeReadyCall},
		{&m.writeDone, "", 4, m.writeDoneCall},
		{&m.finalDone, "", 3, m.finalDoneCall},
		{&m.readOK, "", 2, m.readOKCall},
		{&m.readErr, "", 2, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.d.destroyer(agen.Field(c.Argument(0), nsStream), c.Argument(1))
		}},
		{&m.destroyDone, "", 4, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.destroyed(c.Argument(1), c.Argument(2))
		}},
		{&m.wClosedOK, "", 2, m.wClosedOKCall},
		{&m.wClosedErr, "", 2, m.closedErrCall},
		{&m.rClosedOK, "", 2, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, setFlag(c.Argument(0), nsFlags, nsfReadableClosed, true)
		}},
		{&m.rClosedErr, "", 2, m.closedErrCall},
		{&m.sbWriteNext, "", 4, func(c js.FunctionCall) (js.Value, error) {
			return m.doWrite(c.Argument(0), c.Argument(1), c.Argument(2))
		}},
		{&m.sbWriteErr, "", 4, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.callOn(c.Argument(2), "error", c.Argument(3))
		}},
		{&m.sbWriteComplete, "onWriteComplete", 1, m.writeCompleteCall},
	} {
		fn, err := r.NewScopedMethod(f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		*f.dst = fn.Keep()
	}
	return nil
}

func (m *adaptersMod) templates() error {
	r := m.r
	for _, t := range []struct {
		dst    **js.FunctionTemplate
		name   string
		length int
		fn     js.Func
	}{
		{&m.twDrain, "onDrain", 0, m.twDrainCall},
		{&m.twFinished, "", 1, m.twFinishedCall},
		{&m.twStart, "start", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, c.Data.SetInternalField(twController, c.Argument(0))
		}},
		{&m.twWrite, "write", 1, m.twWriteCall},
		{&m.twAbort, "abort", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.d.destroyer(agen.Field(c.Data, twStream), c.Argument(0))
		}},
		{&m.twClose, "close", 0, m.twCloseCall},
		{&m.twClearBP, "", 0, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, c.Data.SetInternalField(twBackpressure, js.Value{})
		}},
		{&m.trData, "onData", 1, m.trDataCall},
		{&m.trFinished, "", 1, m.trFinishedCall},
		{&m.trStart, "start", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, c.Data.SetInternalField(trController, c.Argument(0))
		}},
		{&m.trPull, "pull", 0, func(c js.FunctionCall) (js.Value, error) {
			_, err := invokeOn(agen.Field(c.Data, trStream), "resume")
			return js.Value{}, err
		}},
		{&m.trCancel, "cancel", 1, func(c js.FunctionCall) (js.Value, error) {
			if err := setFlag(c.Data, trFlags, trfCanceled, true); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.d.destroyer(agen.Field(c.Data, trStream), c.Argument(0))
		}},
		{&m.nsWritev, "writev", 2, m.nsWritevCall},
		{&m.nsWrite, "write", 3, m.nsWriteCall},
		{&m.nsFinal, "final", 1, m.nsFinalCall},
		{&m.nsRead, "read", 0, m.nsReadCall},
		{&m.nsWriteChunk, "", 1, m.nsWriteChunkCall},
		{&m.fwDestroy, "destroy", 2, m.fwDestroyCall},
		{&m.frDestroy, "destroy", 2, m.frDestroyCall},
		{&m.dfDestroy, "destroy", 2, m.dfDestroyCall},
		{&m.sbWrite, "write", 2, m.sbWriteCall},
		{&m.sbClose, "close", 0, m.sbCloseCall},
		{&m.sbShutdown, "", 0, func(c js.FunctionCall) (js.Value, error) { return invokeOn(c.Data, "resolve") }},
		{&m.sbOnread, "", 1, m.sbOnreadCall},
		{&m.sbStart, "start", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, c.Data.SetInternalField(sbController, c.Argument(0))
		}},
		{&m.sbPull, "pull", 0, func(c js.FunctionCall) (js.Value, error) {
			_, err := invokeOn(agen.Field(c.Data, sbHandle), "readStart")
			return js.Value{}, err
		}},
		{&m.sbCancel, "cancel", 0, m.sbCancelCall},
	} {
		tmpl, err := r.NewFunctionTemplate(t.name, t.length, t.fn)
		if err != nil {
			return err
		}
		*t.dst = tmpl
	}
	return nil
}

func (m *adaptersMod) exportsObject() error {
	r := m.r
	o, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, f := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"newWritableStreamFromStreamWritable", 1, func(c js.FunctionCall) (js.Value, error) {
			return m.writableToWeb(c.Argument(0))
		}},
		{"newReadableStreamFromStreamReadable", 1, func(c js.FunctionCall) (js.Value, error) {
			return m.readableToWeb(c.Argument(0), c.Argument(1))
		}},
		{"newStreamWritableFromWritableStream", 1, func(c js.FunctionCall) (js.Value, error) {
			return m.writableFromWeb(c.Argument(0), c.Argument(1))
		}},
		{"newStreamReadableFromReadableStream", 1, func(c js.FunctionCall) (js.Value, error) {
			return m.readableFromWeb(c.Argument(0), c.Argument(1))
		}},
		{"newReadableWritablePairFromDuplex", 1, func(c js.FunctionCall) (js.Value, error) {
			return m.duplexToWeb(c.Argument(0))
		}},
		{"newStreamDuplexFromReadableWritablePair", 0, func(c js.FunctionCall) (js.Value, error) {
			return m.duplexFromWeb(c.Argument(0), c.Argument(1))
		}},
		{"newWritableStreamFromStreamBase", 2, func(c js.FunctionCall) (js.Value, error) {
			return m.writableFromStreamBase(c.Argument(0), c.Argument(1))
		}},
		{"newReadableStreamFromStreamBase", 2, func(c js.FunctionCall) (js.Value, error) {
			return m.readableFromStreamBase(c.Argument(0), c.Argument(1), c.Argument(2))
		}},
	} {
		fn, err := goutil.ScopedFunction(r, f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		if err := o.Set(f.name, fn); err != nil {
			return err
		}
	}
	m.exports = o.Keep()
	return nil
}

// Helpers.

// invokeOn is o[method](...args).
func invokeOn(o js.Value, method string, args ...js.Value) (js.Value, error) {
	f, err := o.Get(method)
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(o, args...)
}

// callOn is o.method(...args) where o may be undefined: the TypeError reading the property throws.
func (m *adaptersMod) callOn(o js.Value, method string, args ...js.Value) error {
	if o.IsNullish() {
		return m.r.ThrowTypeError("Cannot read properties of %s (reading '%s')", o.String(), method)
	}
	_, err := invokeOn(o, method, args...)
	return err
}

func (m *adaptersMod) getOn(o js.Value, name string) (js.Value, error) {
	if o.IsNullish() {
		return js.Value{}, m.r.ThrowTypeError("Cannot read properties of %s (reading '%s')", o.String(), name)
	}
	return o.Get(name)
}

// resolved is a fresh promise fulfilled with undefined.
func (m *adaptersMod) resolved() (js.Value, error) {
	p, err := m.r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	return p, m.r.ResolvePromise(p, js.Value{})
}

// then is PromisePrototypeThen(p, f, rj) with f and rj closures over args.
func (m *adaptersMod) then(p, f, rj js.Value, args ...js.Value) (js.Value, error) {
	if _, _, ok, err := m.r.PromiseState(p); err != nil {
		return js.Value{}, err
	} else if !ok {
		return js.Value{}, m.r.ThrowTypeError("Method Promise.prototype.then called on incompatible receiver %s", p.String())
	}
	return m.r.ThenBound(p, f, rj, args...)
}

// options is an options argument whose default is kEmptyObject, validated as an object.
func (m *adaptersMod) options(v js.Value, name string) (js.Value, error) {
	if v.IsUndefined() {
		return m.emptyObject, nil
	}
	return v, errors.ValidateObject(m.r, v, name, 0)
}

// readOptions is options' properties in order, def[i] for one that is undefined.
func readOptions(options js.Value, names []string, def []js.Value) ([]js.Value, error) {
	out := make([]js.Value, len(names))
	for i, n := range names {
		v, err := options.Get(n)
		if err != nil {
			return nil, err
		}
		if v.IsUndefined() {
			v = def[i]
		}
		out[i] = v
	}
	return out, nil
}

func (m *adaptersMod) checkEncoding(enc js.Value) error {
	if enc.IsUndefined() {
		return nil
	}
	ok, err := invokeOn(m.wm.buffer, "isEncoding", enc)
	if err != nil {
		return err
	}
	if !ok.ToBoolean() {
		return errors.ArgValue(m.r, "options.encoding", enc, "")
	}
	return nil
}

// knownError is handleKnownInternalErrors: a premature close as an AbortError, a zlib failure as a
// TypeError of its code, anything else as it is.
func (m *adaptersMod) knownError(cause js.Value) (js.Value, error) {
	r := m.r
	code := func() (js.Value, error) {
		if cause.IsNullish() {
			return js.Value{}, nil
		}
		return cause.Get("code")
	}
	c, err := code()
	if err != nil {
		return js.Value{}, err
	}
	if c.IsString() && c.String() == "ERR_STREAM_PREMATURE_CLOSE" {
		opts, err := literal(m.r, "cause", cause)
		if err != nil {
			return js.Value{}, err
		}
		return r.New(m.abortError, js.Value{}, opts)
	}
	if c, err = code(); err != nil {
		return js.Value{}, err
	}
	if !c.IsString() || !m.zlibFailures[c.String()] {
		return cause, nil
	}
	opts, err := literal(m.r, "cause", cause)
	if err != nil {
		return js.Value{}, err
	}
	e, err := r.New(m.typeError, js.Value{}, opts)
	if err != nil {
		return js.Value{}, err
	}
	if c, err = cause.Get("code"); err != nil {
		return js.Value{}, err
	}
	return e, e.Set("code", c)
}

// destroyed is a destroy's done: callback(error), and what it throws thrown on a next tick.
func (m *adaptersMod) destroyed(e, callback js.Value) error {
	_, err := callback.Call(js.Value{}, e)
	if err == nil {
		return nil
	}
	c, err := agen.Thrown(err)
	if err != nil {
		return err
	}
	return m.u.nextTick(m.thrower, c.Value)
}

// Writable.toWeb

func (m *adaptersMod) writableToWeb(sw js.Value) (js.Value, error) {
	r, u := m.r, m.u
	ok := sw.ToBoolean()
	for _, name := range []string{"write", "on"} {
		if !ok {
			break
		}
		f, err := sw.Get(name)
		if err != nil {
			return js.Value{}, err
		}
		ok = f.IsFunction()
	}
	if !ok {
		return js.Value{}, errors.ArgType(r, "streamWritable", []string{"stream.Writable"}, sw)
	}
	gone, err := m.u.is(func() bool {
		d, _ := u.isDestroyed(sw)
		return d || !u.isWritable(sw).ToBoolean()
	})
	if err != nil {
		return js.Value{}, err
	}
	if gone {
		ws, err := r.New(m.writableStream)
		if err != nil {
			return js.Value{}, err
		}
		_, err = invokeOn(ws, "close")
		return ws, err
	}
	hwm, err := sw.Get("writableHighWaterMark")
	if err != nil {
		return js.Value{}, err
	}
	om, err := sw.Get("writableObjectMode")
	if err != nil {
		return js.Value{}, err
	}
	strategy, err := literal(m.r, "highWaterMark", hwm)
	if err != nil {
		return js.Value{}, err
	}
	if om.ToBoolean() {
		if strategy, err = r.New(m.countStrategy, strategy); err != nil {
			return js.Value{}, err
		}
	}
	st, err := stateObject(m.r, twCount)
	if err != nil {
		return js.Value{}, err
	}
	if err := st.SetInternalField(twStream, sw); err != nil {
		return js.Value{}, err
	}
	cb, err := m.twFinished.New(st)
	if err != nil {
		return js.Value{}, err
	}
	cleanup, err := m.eos.Call(js.Value{}, sw, cb)
	if err != nil {
		return js.Value{}, err
	}
	if err := st.SetInternalField(twCleanup, cleanup); err != nil {
		return js.Value{}, err
	}
	drain, err := m.twDrain.New(st)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := invokeOn(sw, "on", u.name("drain"), drain); err != nil {
		return js.Value{}, err
	}
	sink, err := m.methods(st, "start", m.twStart, "write", m.twWrite, "abort", m.twAbort, "close", m.twClose)
	if err != nil {
		return js.Value{}, err
	}
	return r.New(m.writableStream, sink, strategy)
}

// methods is an object literal of name, function of template over st pairs.
func (m *adaptersMod) methods(st js.Value, kv ...any) (js.Value, error) {
	o, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	return o, m.addMethods(o, st, kv...)
}

func (m *adaptersMod) addMethods(o, st js.Value, kv ...any) error {
	for i := 0; i < len(kv); i += 2 {
		f, err := kv[i+1].(*js.FunctionTemplate).New(st)
		if err != nil {
			return err
		}
		if err := o.DefineDataProperty(kv[i].(string), f, true, true, true); err != nil {
			return err
		}
	}
	return nil
}

func (m *adaptersMod) twDrainCall(c js.FunctionCall) (js.Value, error) {
	if bp := agen.Field(c.Data, twBackpressure); !bp.IsUndefined() {
		return js.Value{}, m.r.ResolvePromise(bp, js.Value{})
	}
	return js.Value{}, nil
}

// twFinishedCall is the end-of-stream callback: the web stream errors with the node stream's error,
// or its close resolves, or it errors with an AbortError when it ended unasked.
func (m *adaptersMod) twFinishedCall(c js.FunctionCall) (js.Value, error) {
	r, st := m.r, c.Data
	e, err := m.knownError(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	if _, err := agen.Field(st, twCleanup).Call(js.Value{}); err != nil {
		return js.Value{}, err
	}
	if _, err := invokeOn(agen.Field(st, twStream), "on", m.u.name("error"), m.nop); err != nil {
		return js.Value{}, err
	}
	closed := agen.Field(st, twClosed)
	if !e.IsNullish() {
		if bp := agen.Field(st, twBackpressure); !bp.IsUndefined() {
			if err := r.RejectPromise(bp, e); err != nil {
				return js.Value{}, err
			}
		}
		if !closed.IsUndefined() {
			if err := r.RejectPromise(closed, e); err != nil {
				return js.Value{}, err
			}
			if err := st.SetInternalField(twClosed, js.Value{}); err != nil {
				return js.Value{}, err
			}
		}
		if err := m.callOn(agen.Field(st, twController), "error", e); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, st.SetInternalField(twController, js.Value{})
	}
	if !closed.IsUndefined() {
		if err := r.ResolvePromise(closed, js.Value{}); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, st.SetInternalField(twClosed, js.Value{})
	}
	ctl := agen.Field(st, twController)
	if ctl.IsNullish() {
		return js.Value{}, m.callOn(ctl, "error")
	}
	abort, err := r.New(m.abortError)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.callOn(ctl, "error", abort); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, st.SetInternalField(twController, js.Value{})
}

// twWriteCall is the sink's write: it waits for 'drain' when the node stream wants it.
func (m *adaptersMod) twWriteCall(c js.FunctionCall) (js.Value, error) {
	st := c.Data
	sw := agen.Field(st, twStream)
	need, err := sw.Get("writableNeedDrain")
	if err != nil {
		return js.Value{}, err
	}
	if !need.ToBoolean() {
		ok, err := invokeOn(sw, "write", c.Argument(0))
		if err != nil || ok.ToBoolean() {
			return js.Value{}, err
		}
	}
	bp, err := m.r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	if err := st.SetInternalField(twBackpressure, bp); err != nil {
		return js.Value{}, err
	}
	clear, err := m.twClearBP.New(st)
	if err != nil {
		return js.Value{}, err
	}
	return m.safeFinally.Call(js.Value{}, bp, clear)
}

func (m *adaptersMod) twCloseCall(c js.FunctionCall) (js.Value, error) {
	st := c.Data
	sw := agen.Field(st, twStream)
	if agen.Field(st, twClosed).IsUndefined() {
		ended, err := m.u.is(func() bool { t := m.u.isWritableEnded(sw); return t.ok && t.v })
		if err != nil {
			return js.Value{}, err
		}
		if !ended {
			p, err := m.r.NewPendingPromise()
			if err != nil {
				return js.Value{}, err
			}
			if err := st.SetInternalField(twClosed, p); err != nil {
				return js.Value{}, err
			}
			if _, err := invokeOn(sw, "end"); err != nil {
				return js.Value{}, err
			}
			return p, nil
		}
	}
	if err := st.SetInternalField(twController, js.Value{}); err != nil {
		return js.Value{}, err
	}
	return m.resolved()
}

// Readable.toWeb

func (m *adaptersMod) readableToWeb(sr, options js.Value) (js.Value, error) {
	r, u := m.r, m.u
	var rstate js.Value
	if !sr.IsNullish() {
		var err error
		if rstate, err = sr.Get("_readableState"); err != nil {
			return js.Value{}, err
		}
	}
	if !isObjectType(rstate) {
		return js.Value{}, errors.ArgType(r, "streamReadable", []string{"stream.Readable"}, sr)
	}
	gone, err := m.u.is(func() bool {
		d, _ := u.isDestroyed(sr)
		return d || !u.isReadable(sr).ToBoolean()
	})
	if err != nil {
		return js.Value{}, err
	}
	if gone {
		rs, err := r.New(m.readableStream)
		if err != nil {
			return js.Value{}, err
		}
		_, err = invokeOn(rs, "cancel")
		return rs, err
	}
	om, err := sr.Get("readableObjectMode")
	if err != nil {
		return js.Value{}, err
	}
	hwm, err := sr.Get("readableHighWaterMark")
	if err != nil {
		return js.Value{}, err
	}
	var strategy js.Value
	if !options.IsNullish() {
		if strategy, err = options.Get("strategy"); err != nil {
			return js.Value{}, err
		}
	}
	if !strategy.ToBoolean() {
		hw, err := literal(m.r, "highWaterMark", hwm)
		if err != nil {
			return js.Value{}, err
		}
		ctor := m.byteStrategy
		if om.ToBoolean() {
			ctor = m.countStrategy
		}
		if strategy, err = r.New(ctor, hw); err != nil {
			return js.Value{}, err
		}
	}
	st, err := stateObject(m.r, trCount)
	if err != nil {
		return js.Value{}, err
	}
	if err := st.SetInternalField(trStream, sr); err != nil {
		return js.Value{}, err
	}
	if err := setFlag(st, trFlags, trfObjectMode, om.ToBoolean()); err != nil {
		return js.Value{}, err
	}
	if _, err := invokeOn(sr, "pause"); err != nil {
		return js.Value{}, err
	}
	cb, err := m.trFinished.New(st)
	if err != nil {
		return js.Value{}, err
	}
	cleanup, err := m.eos.Call(js.Value{}, sr, cb)
	if err != nil {
		return js.Value{}, err
	}
	if err := st.SetInternalField(trCleanup, cleanup); err != nil {
		return js.Value{}, err
	}
	data, err := m.trData.New(st)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := invokeOn(sr, "on", u.name("data"), data); err != nil {
		return js.Value{}, err
	}
	source, err := m.methods(st, "start", m.trStart, "pull", m.trPull, "cancel", m.trCancel)
	if err != nil {
		return js.Value{}, err
	}
	return r.New(m.readableStream, source, strategy)
}

// trDataCall is onData: a Buffer copied off its pool, enqueued, and the node stream paused once
// the web stream's queue is full.
func (m *adaptersMod) trDataCall(c js.FunctionCall) (js.Value, error) {
	st, chunk := c.Data, c.Argument(0)
	isBuf, err := invokeOn(m.wm.buffer, "isBuffer", chunk)
	if err != nil {
		return js.Value{}, err
	}
	if isBuf.ToBoolean() && flagsOf(st, trFlags)&trfObjectMode == 0 {
		if chunk, err = m.r.New(m.uint8Array, chunk); err != nil {
			return js.Value{}, err
		}
	}
	ctl := agen.Field(st, trController)
	if err := m.callOn(ctl, "enqueue", chunk); err != nil {
		return js.Value{}, err
	}
	ds, err := ctl.Get("desiredSize")
	if err != nil {
		return js.Value{}, err
	}
	if n, err := ds.ToNumber(); err != nil {
		return js.Value{}, err
	} else if n <= 0 {
		_, err = invokeOn(agen.Field(st, trStream), "pause")
		return js.Value{}, err
	}
	return js.Value{}, nil
}

func (m *adaptersMod) trFinishedCall(c js.FunctionCall) (js.Value, error) {
	st := c.Data
	e, err := m.knownError(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	if _, err := agen.Field(st, trCleanup).Call(js.Value{}); err != nil {
		return js.Value{}, err
	}
	if _, err := invokeOn(agen.Field(st, trStream), "on", m.u.name("error"), m.nop); err != nil {
		return js.Value{}, err
	}
	ctl := agen.Field(st, trController)
	if e.ToBoolean() {
		return js.Value{}, m.callOn(ctl, "error", e)
	}
	if flagsOf(st, trFlags)&trfCanceled != 0 {
		return js.Value{}, nil
	}
	return js.Value{}, m.callOn(ctl, "close")
}

// Writable.fromWeb, Readable.fromWeb and Duplex.fromWeb

func (m *adaptersMod) writableFromWeb(ws, options js.Value) (js.Value, error) {
	r := m.r
	if !webstreams.IsWritableStream(r, ws) {
		return js.Value{}, errors.ArgType(r, "writableStream", []string{"WritableStream"}, ws)
	}
	options, err := m.options(options, "options")
	if err != nil {
		return js.Value{}, err
	}
	o, err := readOptions(options, []string{"highWaterMark", "decodeStrings", "objectMode", "signal"},
		[]js.Value{{}, r.Bool(true), r.Bool(false), {}})
	if err != nil {
		return js.Value{}, err
	}
	hwm, ds, om, signal := o[0], o[1], o[2], o[3]
	if err := errors.ValidateBoolean(r, om, "options.objectMode"); err != nil {
		return js.Value{}, err
	}
	if err := errors.ValidateBoolean(r, ds, "options.decodeStrings"); err != nil {
		return js.Value{}, err
	}
	writer, err := invokeOn(ws, "getWriter")
	if err != nil {
		return js.Value{}, err
	}
	st, err := m.nodeState(writer, js.Value{}, ds, om)
	if err != nil {
		return js.Value{}, err
	}
	opts, err := literal(m.r, "highWaterMark", hwm, "objectMode", om, "decodeStrings", ds, "signal", signal)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.addMethods(opts, st, "writev", m.nsWritev, "write", m.nsWrite, "destroy", m.fwDestroy, "final", m.nsFinal); err != nil {
		return js.Value{}, err
	}
	w, err := r.New(m.wm.ctor, opts)
	if err != nil {
		return js.Value{}, err
	}
	if err := st.SetInternalField(nsStream, w); err != nil {
		return js.Value{}, err
	}
	return w, m.onClosed(st, writer, m.wClosedOK, m.wClosedErr)
}

func (m *adaptersMod) readableFromWeb(rs, options js.Value) (js.Value, error) {
	r := m.r
	if !webstreams.IsReadableStream(r, rs) {
		return js.Value{}, errors.ArgType(r, "readableStream", []string{"ReadableStream"}, rs)
	}
	options, err := m.options(options, "options")
	if err != nil {
		return js.Value{}, err
	}
	o, err := readOptions(options, []string{"highWaterMark", "encoding", "objectMode", "signal"},
		[]js.Value{{}, {}, r.Bool(false), {}})
	if err != nil {
		return js.Value{}, err
	}
	hwm, enc, om, signal := o[0], o[1], o[2], o[3]
	if err := m.checkEncoding(enc); err != nil {
		return js.Value{}, err
	}
	if err := errors.ValidateBoolean(r, om, "options.objectMode"); err != nil {
		return js.Value{}, err
	}
	reader, err := invokeOn(rs, "getReader")
	if err != nil {
		return js.Value{}, err
	}
	st, err := m.nodeState(js.Value{}, reader, js.Value{}, om)
	if err != nil {
		return js.Value{}, err
	}
	opts, err := literal(m.r, "objectMode", om, "highWaterMark", hwm, "encoding", enc, "signal", signal)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.addMethods(opts, st, "read", m.nsRead, "destroy", m.frDestroy); err != nil {
		return js.Value{}, err
	}
	readable, err := r.New(m.rm.ctor, opts)
	if err != nil {
		return js.Value{}, err
	}
	if err := st.SetInternalField(nsStream, readable); err != nil {
		return js.Value{}, err
	}
	return readable, m.onClosed(st, reader, m.rClosedOK, m.rClosedErr)
}

func (m *adaptersMod) duplexFromWeb(pair, options js.Value) (js.Value, error) {
	r := m.r
	pair, err := m.options(pair, "pair")
	if err != nil {
		return js.Value{}, err
	}
	rs, err := pair.Get("readable")
	if err != nil {
		return js.Value{}, err
	}
	ws, err := pair.Get("writable")
	if err != nil {
		return js.Value{}, err
	}
	if !webstreams.IsReadableStream(r, rs) {
		return js.Value{}, errors.ArgType(r, "pair.readable", []string{"ReadableStream"}, rs)
	}
	if !webstreams.IsWritableStream(r, ws) {
		return js.Value{}, errors.ArgType(r, "pair.writable", []string{"WritableStream"}, ws)
	}
	if options, err = m.options(options, "options"); err != nil {
		return js.Value{}, err
	}
	o, err := readOptions(options, []string{"allowHalfOpen", "objectMode", "encoding", "decodeStrings", "highWaterMark", "signal"},
		[]js.Value{r.Bool(false), r.Bool(false), {}, r.Bool(true), {}, {}})
	if err != nil {
		return js.Value{}, err
	}
	aho, om, enc, ds, hwm, signal := o[0], o[1], o[2], o[3], o[4], o[5]
	if err := errors.ValidateBoolean(r, om, "options.objectMode"); err != nil {
		return js.Value{}, err
	}
	if err := m.checkEncoding(enc); err != nil {
		return js.Value{}, err
	}
	writer, err := invokeOn(ws, "getWriter")
	if err != nil {
		return js.Value{}, err
	}
	reader, err := invokeOn(rs, "getReader")
	if err != nil {
		return js.Value{}, err
	}
	st, err := m.nodeState(writer, reader, ds, om)
	if err != nil {
		return js.Value{}, err
	}
	opts, err := literal(m.r, "allowHalfOpen", aho, "highWaterMark", hwm, "objectMode", om, "encoding", enc,
		"decodeStrings", ds, "signal", signal)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.addMethods(opts, st, "writev", m.nsWritev, "write", m.nsWrite, "final", m.nsFinal, "read", m.nsRead,
		"destroy", m.dfDestroy); err != nil {
		return js.Value{}, err
	}
	d, err := r.New(m.dm.ctor, opts)
	if err != nil {
		return js.Value{}, err
	}
	if err := st.SetInternalField(nsStream, d); err != nil {
		return js.Value{}, err
	}
	if err := m.onClosed(st, writer, m.wClosedOK, m.wClosedErr); err != nil {
		return js.Value{}, err
	}
	return d, m.onClosed(st, reader, m.rClosedOK, m.rClosedErr)
}

func (m *adaptersMod) nodeState(writer, reader, ds, om js.Value) (js.Value, error) {
	st, err := stateObject(m.r, nsCount)
	if err != nil {
		return js.Value{}, err
	}
	if err := setFields(st, field{nsWriter, writer}, field{nsReader, reader}); err != nil {
		return js.Value{}, err
	}
	flags := 0
	if ds.ToBoolean() {
		flags |= nsfDecodeStrings
	}
	if om.ToBoolean() {
		flags |= nsfObjectMode
	}
	return st, st.SetInternalFieldNumber(nsFlags, float64(flags))
}

// onClosed reacts to the writer's or reader's closed promise.
func (m *adaptersMod) onClosed(st, side, ok, rejected js.Value) error {
	closed, err := side.Get("closed")
	if err != nil {
		return err
	}
	_, err = m.then(closed, ok, rejected, st)
	return err
}

func (m *adaptersMod) wClosedOKCall(c js.FunctionCall) (js.Value, error) {
	st := c.Argument(0)
	if err := setFlag(st, nsFlags, nsfWritableClosed, true); err != nil {
		return js.Value{}, err
	}
	stream := agen.Field(st, nsStream)
	ended, err := m.u.is(func() bool { t := m.u.isWritableEnded(stream); return t.ok && t.v })
	if err != nil || ended {
		return js.Value{}, err
	}
	pc, err := m.r.New(m.prematureClose)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.d.destroyer(stream, pc)
}

func (m *adaptersMod) closedErrCall(c js.FunctionCall) (js.Value, error) {
	st := c.Argument(0)
	if err := setFlag(st, nsFlags, nsfWritableClosed|nsfReadableClosed, true); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.d.destroyer(agen.Field(st, nsStream), c.Argument(1))
}

func (m *adaptersMod) nsWritevCall(c js.FunctionCall) (js.Value, error) {
	st := c.Data
	ready, err := agen.Field(st, nsWriter).Get("ready")
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.then(ready, m.writevReady, m.writevDone, st, c.Argument(1), c.Argument(0))
	return js.Value{}, err
}

// writevReadyCall writes the chunks once the writer is ready (state, callback, chunks).
func (m *adaptersMod) writevReadyCall(c js.FunctionCall) (js.Value, error) {
	st := c.Argument(0)
	mapFn := agen.Field(st, nsWriteChunk)
	if mapFn.IsUndefined() {
		var err error
		if mapFn, err = m.nsWriteChunk.New(st); err != nil {
			return js.Value{}, err
		}
		if err := st.SetInternalField(nsWriteChunk, mapFn); err != nil {
			return js.Value{}, err
		}
	}
	all, err := m.safePromiseAll.Call(js.Value{}, c.Argument(2), mapFn)
	if err != nil {
		return js.Value{}, err
	}
	return m.then(all, m.writevDone, m.writevDone, st, c.Argument(1), c.Argument(2))
}

func (m *adaptersMod) nsWriteChunkCall(c js.FunctionCall) (js.Value, error) {
	chunk, err := m.getOn(c.Argument(0), "chunk")
	if err != nil {
		return js.Value{}, err
	}
	return invokeOn(agen.Field(c.Data, nsWriter), "write", chunk)
}

// writevDoneCall is writev's done (state, callback, chunks, error): the errors among the writes'
// results, or undefined for none.
func (m *adaptersMod) writevDoneCall(c js.FunctionCall) (js.Value, error) {
	r, st, e := m.r, c.Argument(0), c.Argument(3)
	filter, err := m.getOn(e, "filter")
	if err != nil {
		return js.Value{}, err
	}
	if !filter.IsFunction() {
		return js.Value{}, r.ThrowTypeError("error.filter is not a function")
	}
	if e, err = filter.Call(e, m.truthy); err != nil {
		return js.Value{}, err
	}
	n, err := m.getOn(e, "length")
	if err != nil {
		return js.Value{}, err
	}
	if f, _ := n.ToNumber(); n.IsNumber() && f == 0 {
		e = js.Value{}
	}
	return js.Value{}, m.calledBack(st, c.Argument(1), e, true)
}

// calledBack is callback(e), what it throws destroying the stream: on a next tick when later.
func (m *adaptersMod) calledBack(st, callback, e js.Value, later bool) error {
	_, err := callback.Call(js.Value{}, e)
	if err == nil {
		return nil
	}
	c, err := agen.Thrown(err)
	if err != nil {
		return err
	}
	if later {
		return m.u.nextTick(m.destroyLater, agen.Field(st, nsStream), c.Value)
	}
	return m.d.destroyer(agen.Field(st, nsStream), c.Value)
}

func (m *adaptersMod) nsWriteCall(c js.FunctionCall) (js.Value, error) {
	r, st := m.r, c.Data
	chunk, encoding := c.Argument(0), c.Argument(1)
	if f := flagsOf(st, nsFlags); chunk.IsString() && f&nsfDecodeStrings != 0 && f&nsfObjectMode == 0 {
		enc, ok, err := nodeutil.NormalizeEncoding(r, encoding)
		if err != nil {
			return js.Value{}, err
		}
		if ok && enc == "utf8" {
			if chunk, err = invokeOn(m.encoder, "encode", chunk); err != nil {
				return js.Value{}, err
			}
		} else {
			b, err := invokeOn(m.wm.buffer, "from", chunk, encoding)
			if err != nil {
				return js.Value{}, err
			}
			var view [3]js.Value
			for i, get := range []js.Value{m.getBuffer, m.getByteOffset, m.getByteLength} {
				if view[i], err = get.Call(js.Value{}, b); err != nil {
					return js.Value{}, err
				}
			}
			if chunk, err = r.New(m.uint8Array, view[:]...); err != nil {
				return js.Value{}, err
			}
		}
	}
	ready, err := agen.Field(st, nsWriter).Get("ready")
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.then(ready, m.writeReady, m.writeDone, st, c.Argument(2), chunk)
	return js.Value{}, err
}

// writeReadyCall writes the chunk once the writer is ready (state, callback, chunk).
func (m *adaptersMod) writeReadyCall(c js.FunctionCall) (js.Value, error) {
	st := c.Argument(0)
	p, err := invokeOn(agen.Field(st, nsWriter), "write", c.Argument(2))
	if err != nil {
		return js.Value{}, err
	}
	return m.then(p, m.writeDone, m.writeDone, st, c.Argument(1), c.Argument(2))
}

func (m *adaptersMod) writeDoneCall(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.calledBack(c.Argument(0), c.Argument(1), c.Argument(3), false)
}

func (m *adaptersMod) nsFinalCall(c js.FunctionCall) (js.Value, error) {
	st := c.Data
	if flagsOf(st, nsFlags)&nsfWritableClosed != 0 {
		return js.Value{}, nil
	}
	p, err := invokeOn(agen.Field(st, nsWriter), "close")
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.then(p, m.finalDone, m.finalDone, st, c.Argument(0))
	return js.Value{}, err
}

func (m *adaptersMod) finalDoneCall(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.calledBack(c.Argument(0), c.Argument(1), c.Argument(2), true)
}

func (m *adaptersMod) nsReadCall(c js.FunctionCall) (js.Value, error) {
	st := c.Data
	p, err := invokeOn(agen.Field(st, nsReader), "read")
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.then(p, m.readOK, m.readErr, st)
	return js.Value{}, err
}

// readOKCall pushes a read's value, or null at the end (state, result).
func (m *adaptersMod) readOKCall(c js.FunctionCall) (js.Value, error) {
	res := c.Argument(1)
	done, err := m.getOn(res, "done")
	if err != nil {
		return js.Value{}, err
	}
	v := m.u.null()
	if !done.ToBoolean() {
		if v, err = res.Get("value"); err != nil {
			return js.Value{}, err
		}
	}
	_, err = invokeOn(agen.Field(c.Argument(0), nsStream), "push", v)
	return js.Value{}, err
}

// fwDestroyCall is Writable.fromWeb's destroy: the writer aborted with the error, or closed.
func (m *adaptersMod) fwDestroyCall(c js.FunctionCall) (js.Value, error) {
	st, e, cb := c.Data, c.Argument(0), c.Argument(1)
	if flagsOf(st, nsFlags)&nsfWritableClosed != 0 {
		return js.Value{}, m.destroyed(e, cb)
	}
	writer := agen.Field(st, nsWriter)
	var p js.Value
	var err error
	if !e.IsNullish() {
		p, err = invokeOn(writer, "abort", e)
	} else {
		p, err = invokeOn(writer, "close")
	}
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.then(p, m.destroyDone, m.destroyDone, st, e, cb)
	return js.Value{}, err
}

func (m *adaptersMod) frDestroyCall(c js.FunctionCall) (js.Value, error) {
	st, e, cb := c.Data, c.Argument(0), c.Argument(1)
	if flagsOf(st, nsFlags)&nsfReadableClosed != 0 {
		return js.Value{}, m.destroyed(e, cb)
	}
	p, err := invokeOn(agen.Field(st, nsReader), "cancel", e)
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.then(p, m.destroyDone, m.destroyDone, st, e, cb)
	return js.Value{}, err
}

// dfDestroyCall is Duplex.fromWeb's destroy: the open sides' async closeWriter and closeReader,
// both awaited.
func (m *adaptersMod) dfDestroyCall(c js.FunctionCall) (js.Value, error) {
	st, e, cb := c.Data, c.Argument(0), c.Argument(1)
	f := flagsOf(st, nsFlags)
	if f&nsfWritableClosed != 0 && f&nsfReadableClosed != 0 {
		return js.Value{}, m.destroyed(e, cb)
	}
	pw, err := m.closeSide(st, nsfWritableClosed, agen.Field(st, nsWriter), "abort", e)
	if err != nil {
		return js.Value{}, err
	}
	pr, err := m.closeSide(st, nsfReadableClosed, agen.Field(st, nsReader), "cancel", e)
	if err != nil {
		return js.Value{}, err
	}
	both, err := m.r.NewArray(pw, pr)
	if err != nil {
		return js.Value{}, err
	}
	all, err := m.safePromiseAll.Call(js.Value{}, both)
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.then(all, m.destroyDone, m.destroyDone, st, e, cb)
	return js.Value{}, err
}

// closeSide is async () => { if (!closed) await side[method](e); }.
func (m *adaptersMod) closeSide(st js.Value, closed int, side js.Value, method string, e js.Value) (js.Value, error) {
	r := m.r
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	if flagsOf(st, nsFlags)&closed != 0 {
		return p, r.ResolvePromise(p, js.Value{})
	}
	rejectWith := func(err error) (js.Value, error) {
		c, err := agen.Thrown(err)
		if err != nil {
			return js.Value{}, err
		}
		return p, r.RejectPromise(p, c.Value)
	}
	v, err := invokeOn(side, method, e)
	if err != nil {
		return rejectWith(err)
	}
	q, err := m.a.PromiseResolve(v)
	if err != nil {
		return rejectWith(err)
	}
	return p, r.React(q, m.settleOK, m.settleErr, p)
}

// Duplex.toWeb

func (m *adaptersMod) duplexToWeb(duplex js.Value) (js.Value, error) {
	r, u := m.r, m.u
	ok := false
	if !duplex.IsNullish() {
		ws, err := duplex.Get("_writableState")
		if err != nil {
			return js.Value{}, err
		}
		if ok = isObjectType(ws); ok {
			rs, err := duplex.Get("_readableState")
			if err != nil {
				return js.Value{}, err
			}
			ok = isObjectType(rs)
		}
	}
	if !ok {
		return js.Value{}, errors.ArgType(r, "duplex", []string{"stream.Duplex"}, duplex)
	}
	gone, err := m.u.is(func() bool { d, _ := u.isDestroyed(duplex); return d })
	if err != nil {
		return js.Value{}, err
	}
	if gone {
		ws, err := r.New(m.writableStream)
		if err != nil {
			return js.Value{}, err
		}
		rs, err := r.New(m.readableStream)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := invokeOn(ws, "close"); err != nil {
			return js.Value{}, err
		}
		if _, err := invokeOn(rs, "cancel"); err != nil {
			return js.Value{}, err
		}
		return literal(m.r, "readable", rs, "writable", ws)
	}
	writable := func() (bool, error) { return m.u.is(func() bool { return u.isWritable(duplex).ToBoolean() }) }
	readable := func() (bool, error) { return m.u.is(func() bool { return u.isReadable(duplex).ToBoolean() }) }
	ws, err := m.side(writable, func() (js.Value, error) { return m.writableToWeb(duplex) }, m.writableStream, "close")
	if err != nil {
		return js.Value{}, err
	}
	rs, err := m.side(readable, func() (js.Value, error) { return m.readableToWeb(duplex, js.Value{}) }, m.readableStream, "cancel")
	if err != nil {
		return js.Value{}, err
	}
	return literal(m.r, "writable", ws, "readable", rs)
}

// side is one side of Duplex.toWeb: an adapter when the duplex is open that way, else a web stream
// of ctor ended with end; open is asked twice, as node does.
func (m *adaptersMod) side(open func() (bool, error), adapt func() (js.Value, error), ctor js.Value, end string) (js.Value, error) {
	ok, err := open()
	if err != nil {
		return js.Value{}, err
	}
	var s js.Value
	if ok {
		s, err = adapt()
	} else {
		s, err = m.r.New(ctor)
	}
	if err != nil {
		return js.Value{}, err
	}
	if ok, err = open(); err != nil || ok {
		return s, err
	}
	_, err = invokeOn(s, end)
	return s, err
}

// The StreamBase adapters

func (m *adaptersMod) streamBase() (*streamBaseBinding, error) {
	if m.sb != nil {
		return m.sb, nil
	}
	b, err := builtin.Binding(m.r, "stream_wrap")
	if err != nil {
		return nil, err
	}
	uv, err := builtin.Binding(m.r, "uv")
	if err != nil {
		return nil, err
	}
	sb := &streamBaseBinding{}
	for _, v := range []struct {
		dst  *js.Value
		name string
	}{{&sb.writeWrap, "WriteWrap"}, {&sb.shutdownWrap, "ShutdownWrap"}, {&sb.state, "streamBaseState"}} {
		x, err := b.Get(v.name)
		if err != nil {
			return nil, err
		}
		*v.dst = x.Keep()
	}
	num := func(o js.Value, name string) (float64, error) {
		x, err := o.Get(name)
		if err != nil {
			return 0, err
		}
		return x.ToNumber()
	}
	read, err := num(b, "kReadBytesOrError")
	if err != nil {
		return nil, err
	}
	async, err := num(b, "kLastWriteWasAsync")
	if err != nil {
		return nil, err
	}
	if sb.eof, err = num(uv, "UV_EOF"); err != nil {
		return nil, err
	}
	sb.readBytesOrError, sb.lastWriteWasAsync = int64(read), int64(async)
	m.sb = sb
	return sb, nil
}

func (m *adaptersMod) writableFromStreamBase(handle, strategy js.Value) (js.Value, error) {
	if err := errors.ValidateObject(m.r, handle, "streamBase", 0); err != nil {
		return js.Value{}, err
	}
	if _, err := m.streamBase(); err != nil {
		return js.Value{}, err
	}
	st, err := stateObject(m.r, sbCount)
	if err != nil {
		return js.Value{}, err
	}
	if err := st.SetInternalField(sbHandle, handle); err != nil {
		return js.Value{}, err
	}
	sink, err := m.methods(st, "write", m.sbWrite, "close", m.sbClose)
	if err != nil {
		return js.Value{}, err
	}
	return m.r.New(m.writableStream, sink, strategy)
}

// sbWriteCall chains each write after the last one; one that rejects errors the stream instead.
func (m *adaptersMod) sbWriteCall(c js.FunctionCall) (js.Value, error) {
	st, chunk, ctl := c.Data, c.Argument(0), c.Argument(1)
	var p js.Value
	var err error
	if cur := agen.Field(st, sbCurrent); !cur.IsUndefined() {
		p, err = m.then(cur, m.sbWriteNext, m.sbWriteErr, st, chunk, ctl)
	} else {
		p, err = m.doWrite(st, chunk, ctl)
	}
	if err != nil {
		return js.Value{}, err
	}
	return p, st.SetInternalField(sbCurrent, p)
}

// doWrite is one write through a WriteWrap: settled now unless the write went async, when its
// oncomplete settles it.
func (m *adaptersMod) doWrite(st, chunk, ctl js.Value) (js.Value, error) {
	r, sb, handle := m.r, m.sb, agen.Field(st, sbHandle)
	pwr, err := m.withResolvers.Call(js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	var ret, req js.Value
	err = func() error {
		var err error
		if req, err = r.New(sb.writeWrap); err != nil {
			return err
		}
		for _, p := range []struct {
			name string
			v    js.Value
		}{{"handle", handle}, {"oncomplete", m.sbWriteComplete}, {"async", r.Bool(false)}, {"bytes", r.Number(0)},
			{"buffer", m.u.null()}, {"controller", ctl}, {"promise", pwr}} {
			if err := req.Set(p.name, p.v); err != nil {
				return err
			}
		}
		if ret, err = invokeOn(handle, "writeBuffer", req, chunk); err != nil {
			return err
		}
		async, err := sb.state.GetIndex(sb.lastWriteWasAsync)
		if err != nil {
			return err
		}
		if async.ToBoolean() {
			if err := req.Set("buffer", chunk); err != nil {
				return err
			}
		}
		if async, err = sb.state.GetIndex(sb.lastWriteWasAsync); err != nil {
			return err
		}
		return req.Set("async", r.Bool(async.ToBoolean()))
	}()
	if err != nil {
		c, err := agen.Thrown(err)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := invokeOn(pwr, "reject", c.Value); err != nil {
			return js.Value{}, err
		}
	}
	if n, _ := ret.ToNumber(); !ret.IsNumber() || n != 0 {
		e, err := r.New(m.errnoException, ret, m.u.name("write"), req)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := invokeOn(pwr, "reject", e); err != nil {
			return js.Value{}, err
		}
	} else if async, err := req.Get("async"); err != nil {
		return js.Value{}, err
	} else if !async.ToBoolean() {
		if _, err := invokeOn(pwr, "resolve"); err != nil {
			return js.Value{}, err
		}
	}
	return pwr.Get("promise")
}

// writeCompleteCall is onWriteComplete, a WriteWrap's oncomplete (this the request).
func (m *adaptersMod) writeCompleteCall(c js.FunctionCall) (js.Value, error) {
	req, status := c.This, c.Argument(0)
	n, err := status.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	if !(n < 0) {
		pwr, err := req.Get("promise")
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.callOn(pwr, "resolve")
	}
	reqErr, err := req.Get("error")
	if err != nil {
		return js.Value{}, err
	}
	e, err := m.r.New(m.errnoException, status, m.u.name("write"), reqErr)
	if err != nil {
		return js.Value{}, err
	}
	pwr, err := req.Get("promise")
	if err != nil {
		return js.Value{}, err
	}
	if err := m.callOn(pwr, "reject", e); err != nil {
		return js.Value{}, err
	}
	ctl, err := req.Get("controller")
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.callOn(ctl, "error", e)
}

// shutdown is a ShutdownWrap through the handle's shutdown, its promise resolved on agen.Completion, or
// at once when the handle reports there is nothing to shut down.
func (m *adaptersMod) shutdown(handle, pwr js.Value) (js.Value, error) {
	req, err := m.r.New(m.sb.shutdownWrap)
	if err != nil {
		return js.Value{}, err
	}
	done, err := m.sbShutdown.New(pwr)
	if err != nil {
		return js.Value{}, err
	}
	if err := req.Set("oncomplete", done); err != nil {
		return js.Value{}, err
	}
	ret, err := invokeOn(handle, "shutdown", req)
	if err != nil {
		return js.Value{}, err
	}
	if n, _ := ret.ToNumber(); ret.IsNumber() && n == 1 {
		if _, err := invokeOn(pwr, "resolve"); err != nil {
			return js.Value{}, err
		}
	}
	return pwr.Get("promise")
}

func (m *adaptersMod) sbCloseCall(c js.FunctionCall) (js.Value, error) {
	pwr, err := m.withResolvers.Call(js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	return m.shutdown(agen.Field(c.Data, sbHandle), pwr)
}

func (m *adaptersMod) readableFromStreamBase(handle, strategy, options js.Value) (js.Value, error) {
	r := m.r
	if err := errors.ValidateObject(r, handle, "streamBase", 0); err != nil {
		return js.Value{}, err
	}
	options, err := m.options(options, "options")
	if err != nil {
		return js.Value{}, err
	}
	ondone, err := options.Get("ondone")
	if err != nil {
		return js.Value{}, err
	}
	if ondone.IsUndefined() {
		ondone = m.ondone
	}
	onread, err := handle.Get("onread")
	if err != nil {
		return js.Value{}, err
	}
	if onread.IsFunction() {
		msg, err := r.ToValue("StreamBase already has a consumer")
		if err != nil {
			return js.Value{}, err
		}
		e, err := r.New(m.invalidState, msg)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, r.Throw(e)
	}
	if err := errors.ValidateFunction(r, ondone, "options.ondone"); err != nil {
		return js.Value{}, err
	}
	if _, err := m.streamBase(); err != nil {
		return js.Value{}, err
	}
	st, err := stateObject(m.r, sbCount)
	if err != nil {
		return js.Value{}, err
	}
	if err := setFields(st, field{sbHandle, handle}, field{sbOndone, ondone}); err != nil {
		return js.Value{}, err
	}
	onreadFn, err := m.sbOnread.New(st)
	if err != nil {
		return js.Value{}, err
	}
	if err := handle.Set("onread", onreadFn); err != nil {
		return js.Value{}, err
	}
	source, err := m.methods(st, "start", m.sbStart, "pull", m.sbPull, "cancel", m.sbCancel)
	if err != nil {
		return js.Value{}, err
	}
	return r.New(m.readableStream, source, strategy)
}

// sbOnreadCall is the handle's onread: the bytes enqueued, reading stopped once the queue is full,
// and the stream closed at the end.
func (m *adaptersMod) sbOnreadCall(c js.FunctionCall) (js.Value, error) {
	st, sb := c.Data, m.sb
	nread, err := sb.state.GetIndex(sb.readBytesOrError)
	if err != nil {
		return js.Value{}, err
	}
	n, _ := nread.ToNumber()
	if nread.IsNumber() && n == 0 {
		return js.Value{}, nil
	}
	handle, ctl := agen.Field(st, sbHandle), agen.Field(st, sbController)
	err = func() error {
		if nread.IsNumber() && n == sb.eof {
			if err := m.callOn(ctl, "close"); err != nil {
				return err
			}
			if _, err := invokeOn(handle, "readStop"); err != nil {
				return err
			}
			if _, err := agen.Field(st, sbOndone).Call(js.Value{}); err != nil {
				c, err := agen.Thrown(err)
				if err != nil {
					return err
				}
				return m.callOn(ctl, "error", c.Value)
			}
			return nil
		}
		if err := m.callOn(ctl, "enqueue", c.Argument(0)); err != nil {
			return err
		}
		ds, err := ctl.Get("desiredSize")
		if err != nil {
			return err
		}
		if d, err := ds.ToNumber(); err != nil {
			return err
		} else if d <= 0 {
			_, err = invokeOn(handle, "readStop")
			return err
		}
		return nil
	}()
	if err == nil {
		return js.Value{}, nil
	}
	ex, err := agen.Thrown(err)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.callOn(ctl, "error", ex.Value); err != nil {
		return js.Value{}, err
	}
	_, err = invokeOn(handle, "readStop")
	return js.Value{}, err
}

func (m *adaptersMod) sbCancelCall(c js.FunctionCall) (js.Value, error) {
	st := c.Data
	pwr, err := m.withResolvers.Call(js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	if _, err := agen.Field(st, sbOndone).Call(js.Value{}); err != nil {
		c, err := agen.Thrown(err)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := invokeOn(pwr, "reject", c.Value); err != nil {
			return js.Value{}, err
		}
		return pwr.Get("promise")
	}
	return m.shutdown(agen.Field(st, sbHandle), pwr)
}

func loadAdapters(r *js.Runtime, module js.Value) error {
	m, err := adaptersOf(r)
	if err != nil {
		return err
	}
	return module.Set("exports", m.exports)
}

// ReadableWritablePairFromDuplex is node's newReadableWritablePairFromDuplex: an object with a
// readable and a writable web stream over duplex's two sides.
func ReadableWritablePairFromDuplex(r *js.Runtime, duplex js.Value) (js.Value, error) {
	m, err := adaptersOf(r)
	if err != nil {
		return js.Value{}, err
	}
	return m.duplexToWeb(duplex)
}

func init() { builtin.RegisterInternal("internal/webstreams/adapters", loadAdapters) }
