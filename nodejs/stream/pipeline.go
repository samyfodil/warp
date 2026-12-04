package stream

import (
	"strconv"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// pipelineMod is node's lib/internal/streams/pipeline.js. One pipeline call's closures share a state
// object (pl*); a stream's destroyer and a pipe() between two streams have one each (ds*, ps*). The
// async functions pumpToNode and pumpToWeb are state machines over a pump state object (pm*), each
// await a reaction to a promise, so the ticks are theirs.
//
// fromReadable, node's async generator over Readable.prototype[Symbol.asyncIterator], is that
// iterator itself here: a legacy stream piped into a function stage meets an iterator made at once
// rather than on its first next(), and fewer ticks per chunk. Making it the generator would need an
// async generator object made from Go.
type pipelineMod struct {
	r *js.Runtime
	u *utils
	d *destroyMod

	eos, duplex, abortController, addAbortListener, aggregate    js.Value
	abortError, errDestroyed, errPrematureClose, errUnableToPipe js.Value
	symAsync, symSync, symDispose, promise                       js.Value

	abort, onError, removeOnError, dsClose, dsEos            *js.FunctionTemplate
	pipeDstClose, endFn, pipeSrcEos, finish, thenOK, thenErr *js.FunctionTemplate
	resume                                                   *js.FunctionTemplate

	// shared functions: abort's and finish's next ticks, the callback's, the pumps' reactions, and the
	// no-op catch of a web writer's write
	abortTick, finishTick, deliver, pumpOK, pumpErr, nop js.Value
}

// A pipeline call's state.
const (
	plCallback = iota
	plError
	plValue
	plDestroys  // the destroyers' states, in order
	plDestroyed // how many of them destroy ran on
	plFinishCount
	plDisposable
	plAC // the AbortController, made when a function stage takes its signal
	plOuterSignal
	plLastCleanup
	plFinish // the finish function, made when something takes it
	plFlags
	plCount
)

const (
	plfOnce    = 1 << iota // the callback is once-wrapped
	plfCalled              // and has run
	plfAborted             // finishImpl aborted the controller
)

// A destroyer's state, and a pipe()'s.
const (
	dsStream = iota
	dsFinished
	dsCount
)

const (
	psSrc = iota
	psDst
	psPipeline
	psEnded
	psCount
)

// A pump's state.
const (
	pmPipeline = iota
	pmWritable // pumpToNode's writable; pumpToWeb's writer
	pmIter     // the iterable, then its iterator
	pmNext     // the iterator's next method
	pmError    // pumpToNode's error
	pmThrown   // the exception on its way to catch
	pmWait     // the promise wait() made, while it waits
	pmResume
	pmCleanup
	pmChunk
	pmFlags
	pmPhase
	pmCount
)

const (
	pfWeb      = 1 << iota
	pfEnd      // the end option
	pfSync     // the iterator is a sync one, as for await wraps it
	pfSyncDone // the done of the sync result whose value is awaited
	pfWaiting  // onresolve is set
)

// What the await a pump is in continues with.
const (
	phDrain      = iota // pumpToNode's wait for drain before the loop
	phNext              // the iterator's result
	phSyncValue         // a sync iterator's value
	phBody              // pumpToNode's wait in the loop; pumpToWeb's writer.ready in it
	phEnd               // pumpToNode's wait after end(); pumpToWeb's writer.ready after the loop
	phClose             // pumpToWeb's writer.close()
	phReturnSync        // a sync iterator's return, awaited as for await's wrapper does
	phReturn            // the iterator's return() as the loop throws
	phAbort             // pumpToWeb's writer.abort(err)
)

type pipelineKey struct{}

// pipelineOf is r's pipeline module, made on first use.
func pipelineOf(r *js.Runtime) (*pipelineMod, error) {
	if m, ok := r.Data(pipelineKey{}).(*pipelineMod); ok {
		return m, nil
	}
	var m *pipelineMod
	err := r.Unscoped(func() (err error) {
		m, err = newPipeline(r)
		return err
	})
	if err != nil {
		return nil, err
	}
	r.SetData(pipelineKey{}, m)
	return m, nil
}

func newPipeline(r *js.Runtime) (*pipelineMod, error) {
	u, err := utilsOf(r)
	if err != nil {
		return nil, err
	}
	d, err := destroyOf(r)
	if err != nil {
		return nil, err
	}
	m := &pipelineMod{r: r, u: u, d: d}
	ie, err := builtin.Require(r, "internal/errors")
	if err != nil {
		return nil, err
	}
	codes, err := ie.Get("codes")
	if err != nil {
		return nil, err
	}
	for _, v := range []struct {
		dst        *js.Value
		from, name string
	}{
		{&m.abortError, "", "AbortError"},
		{&m.aggregate, "", "aggregateTwoErrors"},
		{&m.errDestroyed, "codes", "ERR_STREAM_DESTROYED"},
		{&m.errPrematureClose, "codes", "ERR_STREAM_PREMATURE_CLOSE"},
		{&m.errUnableToPipe, "codes", "ERR_STREAM_UNABLE_TO_PIPE"},
	} {
		o := ie
		if v.from != "" {
			o = codes
		}
		x, err := o.Get(v.name)
		if err != nil {
			return nil, err
		}
		*v.dst = x.Keep()
	}
	for _, v := range []struct {
		dst      *js.Value
		id, name string
	}{
		{&m.eos, "internal/streams/end-of-stream", ""},
		{&m.duplex, "internal/streams/duplex", ""},
		{&m.abortController, "internal/abort_controller", "AbortController"},
		{&m.addAbortListener, "internal/events/abort_listener", "addAbortListener"},
	} {
		x, err := builtin.Require(r, v.id)
		if err != nil {
			return nil, err
		}
		if v.name != "" {
			if x, err = x.Get(v.name); err != nil {
				return nil, err
			}
		}
		*v.dst = x.Keep()
	}
	if m.promise, err = primordial(r, "Promise"); err != nil {
		return nil, err
	}
	for _, s := range []struct {
		dst  *js.Value
		name string
	}{{&m.symAsync, "asyncIterator"}, {&m.symSync, "iterator"}, {&m.symDispose, "dispose"}} {
		sym, err := r.Symbol(s.name)
		if err != nil {
			return nil, err
		}
		*s.dst = sym.Keep()
	}
	for _, t := range []struct {
		dst    **js.FunctionTemplate
		name   string
		length int
		fn     func(c js.FunctionCall) error
	}{
		{&m.abort, "abort", 0, func(c js.FunctionCall) error { return m.abortCall(c.Data) }},
		{&m.onError, "onError", 1, m.onErrorCall},
		{&m.removeOnError, "", 0, func(c js.FunctionCall) error {
			_, err := m.invoke(at0(c.Data, 0), "removeListener", m.u.name("error"), at0(c.Data, 1))
			return err
		}},
		{&m.dsClose, "", 0, func(c js.FunctionCall) error { return c.Data.SetInternalField(dsFinished, r.Bool(true)) }},
		{&m.dsEos, "", 1, func(c js.FunctionCall) error {
			return c.Data.SetInternalField(dsFinished, r.Bool(!c.Argument(0).ToBoolean()))
		}},
		{&m.pipeDstClose, "", 0, m.pipeDstCloseCall},
		{&m.endFn, "endFn", 0, m.endFnCall},
		{&m.pipeSrcEos, "", 1, m.pipeSrcEosCall},
		{&m.finish, "finish", 1, func(c js.FunctionCall) error { return m.finishCall(c.Data, c.Argument(0)) }},
		{&m.thenOK, "", 1, m.thenOKCall},
		{&m.thenErr, "", 1, m.thenErrCall},
		{&m.resume, "resume", 1, m.resumeCall},
	} {
		fn := t.fn
		tmpl, err := r.NewFunctionTemplate(t.name, t.length, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, fn(c)
		})
		if err != nil {
			return nil, err
		}
		*t.dst = tmpl
	}
	for _, f := range []struct {
		dst *js.Value
		fn  func(c js.FunctionCall) error
	}{
		{&m.abortTick, func(c js.FunctionCall) error { return m.abortCall(c.Argument(0)) }},
		{&m.finishTick, func(c js.FunctionCall) error { return m.finishCall(c.Argument(0), c.Argument(1)) }},
		{&m.deliver, m.deliverCall},
		{&m.pumpOK, func(c js.FunctionCall) error { return m.escape(m.pumpSettled(c.Argument(0), c.Argument(1), true)) }},
		{&m.pumpErr, func(c js.FunctionCall) error { return m.escape(m.pumpSettled(c.Argument(0), c.Argument(1), false)) }},
		{&m.nop, func(js.FunctionCall) error { return nil }},
	} {
		fn := f.fn
		v, err := r.NewScopedMethod("", 0, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, fn(c)
		})
		if err != nil {
			return nil, err
		}
		*f.dst = v.Keep()
	}
	return m, nil
}

func (m *pipelineMod) invoke(o js.Value, method string, args ...js.Value) (js.Value, error) {
	f, err := o.Get(method)
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(o, args...)
}

// check runs a utils predicate, returning the exception a property read in it threw.
func (m *pipelineMod) check(f func() bool) (bool, error) {
	u := m.u
	u.err = nil
	v := f()
	err := u.err
	u.err = nil
	return v, err
}

func (m *pipelineMod) iterable(v js.Value, isAsync js.Value) (bool, error) {
	m.u.err = nil
	ok, err := m.u.isIterable(v, isAsync)
	m.u.err = nil
	return ok, err
}

func (m *pipelineMod) state(n int) (js.Value, error) {
	st, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	return st, st.SetInternalFieldCount(n)
}

type field struct {
	i int
	v js.Value
}

func setFields(st js.Value, fs ...field) error {
	for _, f := range fs {
		if err := st.SetInternalField(f.i, f.v); err != nil {
			return err
		}
	}
	return nil
}

func flagsOf(st js.Value, i int) int {
	f, _ := st.GetInternalFieldNumber(i)
	return int(f)
}

func setFlag(st js.Value, i, flag int, on bool) error {
	f := flagsOf(st, i) &^ flag
	if on {
		f |= flag
	}
	return st.SetInternalFieldNumber(i, float64(f))
}

// escape is what an async function does with an exception none of its handlers caught: its
// promise, which nobody holds, rejects with it.
func (m *pipelineMod) escape(err error) error {
	ex, ok := err.(*js.Exception)
	if !ok {
		return err
	}
	p, err := m.r.NewPendingPromise()
	if err != nil {
		return err
	}
	return m.r.RejectPromise(p, ex.Value())
}

// stages is pipelineImpl's streams: the rest parameters of pipeline, or an array read as node reads
// it, its length and elements at each step.
type stages struct {
	arr  js.Value
	args []js.Value
}

func (s stages) len() (int, error) {
	if s.arr.IsUndefined() {
		return len(s.args), nil
	}
	n, err := s.arr.Length()
	return int(n), err
}

func (s stages) at(i int) (js.Value, error) {
	if s.arr.IsUndefined() {
		if i < len(s.args) {
			return s.args[i], nil
		}
		return js.Value{}, nil
	}
	return s.arr.GetIndex(int64(i))
}

// pipelineCall is pipeline(...streams): the last argument is the callback, called once.
func (m *pipelineMod) pipelineCall(c js.FunctionCall) (js.Value, error) {
	args := c.Arguments
	var last js.Value
	if len(args) > 0 {
		last = args[len(args)-1]
	}
	if err := errors.ValidateFunction(m.r, last, "streams[stream.length - 1]"); err != nil {
		return js.Value{}, err
	}
	return m.impl(stages{args: args[:len(args)-1]}, last, js.Value{}, true)
}

func (m *pipelineMod) implCall(c js.FunctionCall) (js.Value, error) {
	streams := c.Argument(0)
	s := stages{arr: streams}
	if !streams.IsObject() {
		s = stages{}
	}
	return m.impl(s, c.Argument(1), c.Argument(2), false)
}

func (m *pipelineMod) impl(streams stages, callback, opts js.Value, once bool) (js.Value, error) {
	r, u := m.r, m.u
	n, err := streams.len()
	if err != nil {
		return js.Value{}, err
	}
	if n == 1 {
		first, err := streams.at(0)
		if err != nil {
			return js.Value{}, err
		}
		if first.IsArray() {
			streams = stages{arr: first}
			if n, err = streams.len(); err != nil {
				return js.Value{}, err
			}
		}
	}
	if n < 2 {
		return js.Value{}, errors.MissingArgs(r, "streams")
	}
	var outerSignal js.Value
	if !opts.IsNullish() {
		if outerSignal, err = opts.Get("signal"); err != nil {
			return js.Value{}, err
		}
	}
	if err := errors.ValidateAbortSignal(r, outerSignal, "options.signal"); err != nil {
		return js.Value{}, err
	}
	pl, err := m.state(plCount)
	if err != nil {
		return js.Value{}, err
	}
	destroys, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	lastCleanup, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	if err := setFields(pl, field{plCallback, callback}, field{plOuterSignal, outerSignal}, field{plDestroys, destroys},
		field{plLastCleanup, lastCleanup}); err != nil {
		return js.Value{}, err
	}
	if once {
		if err := setFlag(pl, plFlags, plfOnce, true); err != nil {
			return js.Value{}, err
		}
	}
	if outerSignal.ToBoolean() {
		abort, err := m.abort.New(pl)
		if err != nil {
			return js.Value{}, err
		}
		disposable, err := m.addAbortListener.Call(js.Value{}, outerSignal, abort)
		if err != nil {
			return js.Value{}, err
		}
		if err := pl.SetInternalField(plDisposable, disposable); err != nil {
			return js.Value{}, err
		}
	}

	var ret js.Value
	for i := 0; ; i++ {
		if n, err = streams.len(); err != nil {
			return js.Value{}, err
		}
		if i >= n {
			break
		}
		stream, err := streams.at(i)
		if err != nil {
			return js.Value{}, err
		}
		reading, writing, isLast := i < n-1, i > 0, i == n-1
		next := u.null()
		if i+1 < n {
			if next, err = streams.at(i + 1); err != nil {
				return js.Value{}, err
			}
		}
		end := reading
		if !end {
			end = true
			if !opts.IsNullish() {
				e, err := opts.Get("end")
				if err != nil {
					return js.Value{}, err
				}
				end = !(e.IsBool() && !e.ToBoolean())
			}
		}
		isNode, err := m.check(func() bool { return u.isNode(stream) })
		if err != nil {
			return js.Value{}, err
		}
		if isNode {
			if err := m.checkNext(next); err != nil {
				return js.Value{}, err
			}
			if end {
				ds, cleanup, err := m.destroyer(stream, reading, writing)
				if err != nil {
					return js.Value{}, err
				}
				if err := destroys.Push(ds); err != nil {
					return js.Value{}, err
				}
				if err := m.lastCleanup(pl, stream, isLast, cleanup); err != nil {
					return js.Value{}, err
				}
			}
			onError, err := m.onError.New(pl)
			if err != nil {
				return js.Value{}, err
			}
			if _, err := m.invoke(stream, "on", u.name("error"), onError); err != nil {
				return js.Value{}, err
			}
			if isLast {
				data, err := r.NewArray(stream, onError)
				if err != nil {
					return js.Value{}, err
				}
				remove, err := m.removeOnError.New(data)
				if err != nil {
					return js.Value{}, err
				}
				if err := m.lastCleanup(pl, stream, true, remove); err != nil {
					return js.Value{}, err
				}
			}
		}

		switch {
		case i == 0:
			if ret, err = m.source(pl, stream); err != nil {
				return js.Value{}, err
			}
		case stream.IsFunction():
			if ret, err = m.functionStage(pl, stream, ret, i, reading, end, isLast); err != nil {
				return js.Value{}, err
			}
		default:
			if isNode, err = m.check(func() bool { return u.isNode(stream) }); err != nil {
				return js.Value{}, err
			}
			web := false
			if !isNode {
				if web, err = m.check(func() bool { return u.isWebStream(stream) }); err != nil {
					return js.Value{}, err
				}
			}
			switch {
			case isNode:
				err = m.toNode(pl, ret, stream, end, isLast)
				ret = stream
			case web:
				err = m.toWeb(pl, ret, stream, end)
				ret = stream
			default:
				ret, err = m.duplexFrom(stream)
			}
			if err != nil {
				return js.Value{}, err
			}
		}
	}

	aborted := flagsOf(pl, plFlags)&plfAborted != 0
	if !aborted && !outerSignal.IsNullish() {
		a, err := outerSignal.Get("aborted")
		if err != nil {
			return js.Value{}, err
		}
		aborted = a.ToBoolean()
	}
	if aborted {
		if err := u.nextTick(m.abortTick, pl); err != nil {
			return js.Value{}, err
		}
	}
	return ret, nil
}

// checkNext throws ERR_STREAM_UNABLE_TO_PIPE when the stream after a node stream is closed or
// destroyed.
func (m *pipelineMod) checkNext(next js.Value) error {
	if next.IsNull() || next.IsUndefined() {
		return nil
	}
	for _, name := range []string{"closed", "destroyed"} {
		v, err := next.Get(name)
		if err != nil {
			return err
		}
		if v.ToBoolean() {
			e, err := m.r.New(m.errUnableToPipe)
			if err != nil {
				return err
			}
			return m.r.Throw(e)
		}
	}
	return nil
}

// lastCleanup adds fn to what runs on success when stream is the last one and readable.
func (m *pipelineMod) lastCleanup(pl, stream js.Value, isLast bool, fn js.Value) error {
	if !isLast {
		return nil
	}
	readable, err := m.check(func() bool { return m.u.isReadable(stream).ToBoolean() })
	if err != nil || !readable {
		return err
	}
	list, err := pl.GetInternalField(plLastCleanup)
	if err != nil {
		return err
	}
	return list.Push(fn)
}

// signal is the pipeline's AbortController's signal, the controller made on first use.
func (m *pipelineMod) signal(pl js.Value) (js.Value, error) {
	ac, err := pl.GetInternalField(plAC)
	if err != nil {
		return js.Value{}, err
	}
	if ac.IsUndefined() {
		if ac, err = m.r.New(m.abortController); err != nil {
			return js.Value{}, err
		}
		if err := pl.SetInternalField(plAC, ac); err != nil {
			return js.Value{}, err
		}
		if flagsOf(pl, plFlags)&plfAborted != 0 {
			if _, err := m.invoke(ac, "abort"); err != nil {
				return js.Value{}, err
			}
		}
	}
	return ac.Get("signal")
}

func (m *pipelineMod) signalOpts(pl js.Value) (js.Value, error) {
	signal, err := m.signal(pl)
	if err != nil {
		return js.Value{}, err
	}
	o, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	return o, o.Set("signal", signal)
}

func (m *pipelineMod) duplexFrom(stream js.Value) (js.Value, error) {
	return m.invoke(m.duplex, "from", stream)
}

// source is the first stage's ret.
func (m *pipelineMod) source(pl, stream js.Value) (js.Value, error) {
	u := m.u
	if stream.IsFunction() {
		opts, err := m.signalOpts(pl)
		if err != nil {
			return js.Value{}, err
		}
		ret, err := stream.Call(js.Value{}, opts)
		if err != nil {
			return js.Value{}, err
		}
		ok, err := m.iterable(ret, js.Value{})
		if err != nil {
			return js.Value{}, err
		}
		if !ok {
			return js.Value{}, errors.InvalidReturnValue(m.r, "Iterable, AsyncIterable or Stream", "source", ret)
		}
		return ret, nil
	}
	ok, err := m.iterable(stream, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	if !ok {
		if ok, err = m.check(func() bool { return u.isReadableNodeStream(stream, false) || u.isTransformStream(stream) }); err != nil {
			return js.Value{}, err
		}
	}
	if ok {
		return stream, nil
	}
	return m.duplexFrom(stream)
}

// makeAsyncIterable is node's: an iterable as it is, a legacy readable as its async iterator.
func (m *pipelineMod) makeAsyncIterable(val js.Value) (js.Value, error) {
	ok, err := m.iterable(val, js.Value{})
	if err != nil || ok {
		return val, err
	}
	if ok, err = m.check(func() bool { return m.u.isReadableNodeStream(val, false) }); err != nil {
		return js.Value{}, err
	}
	if !ok {
		return js.Value{}, errors.ArgType(m.r, "val", []string{"Readable", "Iterable", "AsyncIterable"}, val)
	}
	readable, err := builtin.Require(m.r, "internal/streams/readable")
	if err != nil {
		return js.Value{}, err
	}
	proto, err := readable.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	iter, err := proto.GetKey(m.symAsync)
	if err != nil {
		return js.Value{}, err
	}
	return iter.Call(val)
}

// functionStage is a function after the first stage: a transform, or the destination, whose result
// a PassThrough in object mode carries on.
func (m *pipelineMod) functionStage(pl, stream, ret js.Value, i int, reading, end, isLast bool) (js.Value, error) {
	r, u := m.r, m.u
	transform, err := m.check(func() bool { return u.isTransformStream(ret) })
	if err != nil {
		return js.Value{}, err
	}
	if transform {
		if ret, err = ret.Get("readable"); err != nil {
			return js.Value{}, err
		}
	}
	if ret, err = m.makeAsyncIterable(ret); err != nil {
		return js.Value{}, err
	}
	opts, err := m.signalOpts(pl)
	if err != nil {
		return js.Value{}, err
	}
	if ret, err = stream.Call(js.Value{}, ret, opts); err != nil {
		return js.Value{}, err
	}
	if reading {
		ok, err := m.iterable(ret, r.Bool(true))
		if err != nil {
			return js.Value{}, err
		}
		if !ok {
			return js.Value{}, errors.InvalidReturnValue(r, "AsyncIterable", "transform["+strconv.Itoa(i-1)+"]", ret)
		}
		return ret, nil
	}
	ptCtor, err := builtin.Require(r, "internal/streams/passthrough")
	if err != nil {
		return js.Value{}, err
	}
	ptOpts, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := ptOpts.Set("objectMode", r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	pt, err := r.New(ptCtor, ptOpts)
	if err != nil {
		return js.Value{}, err
	}
	var then js.Value
	if !ret.IsNullish() {
		if then, err = ret.Get("then"); err != nil {
			return js.Value{}, err
		}
	}
	switch {
	case then.IsFunction():
		if err := m.addFinishCount(pl, 1); err != nil {
			return js.Value{}, err
		}
		okData, err := r.NewArray(pl, pt, r.Bool(end))
		if err != nil {
			return js.Value{}, err
		}
		onOK, err := m.thenOK.New(okData)
		if err != nil {
			return js.Value{}, err
		}
		errData, err := r.NewArray(pl, pt)
		if err != nil {
			return js.Value{}, err
		}
		onErr, err := m.thenErr.New(errData)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := then.Call(ret, onOK, onErr); err != nil {
			return js.Value{}, err
		}
	default:
		ok, err := m.iterable(ret, r.Bool(true))
		if err != nil {
			return js.Value{}, err
		}
		toRead := ret
		if !ok {
			if ok, err = m.check(func() bool { return u.isReadableStream(ret) || u.isTransformStream(ret) }); err != nil {
				return js.Value{}, err
			}
			if !ok {
				return js.Value{}, errors.InvalidReturnValue(r, "AsyncIterable or Promise", "destination", ret)
			}
			if toRead, err = m.readableOf(ret); err != nil {
				return js.Value{}, err
			}
		}
		if err := m.addFinishCount(pl, 1); err != nil {
			return js.Value{}, err
		}
		if err := m.pump(pl, toRead, pt, end, false); err != nil {
			return js.Value{}, err
		}
	}
	ds, cleanup, err := m.destroyer(pt, false, true)
	if err != nil {
		return js.Value{}, err
	}
	destroys, err := pl.GetInternalField(plDestroys)
	if err != nil {
		return js.Value{}, err
	}
	if err := destroys.Push(ds); err != nil {
		return js.Value{}, err
	}
	if isLast {
		list, err := pl.GetInternalField(plLastCleanup)
		if err != nil {
			return js.Value{}, err
		}
		if err := list.Push(cleanup); err != nil {
			return js.Value{}, err
		}
	}
	return pt, nil
}

// readableOf is ret.readable || ret.
func (m *pipelineMod) readableOf(ret js.Value) (js.Value, error) {
	v, err := ret.Get("readable")
	if err != nil || v.ToBoolean() {
		return v, err
	}
	return ret, nil
}

// toNode is a node stream after ret.
func (m *pipelineMod) toNode(pl, ret, stream js.Value, end, isLast bool) error {
	u := m.u
	ok, err := m.check(func() bool { return u.isReadableNodeStream(ret, false) })
	if err != nil {
		return err
	}
	if ok {
		if err := m.addFinishCount(pl, 2); err != nil {
			return err
		}
		cleanup, err := m.pipe(pl, ret, stream, end)
		if err != nil {
			return err
		}
		return m.lastCleanup(pl, stream, isLast, cleanup)
	}
	web, err := m.check(func() bool { return u.isTransformStream(ret) || u.isReadableStream(ret) })
	if err != nil {
		return err
	}
	toRead := ret
	if web {
		if toRead, err = m.readableOf(ret); err != nil {
			return err
		}
	} else {
		ok, err := m.iterable(ret, js.Value{})
		if err != nil {
			return err
		}
		if !ok {
			return errors.ArgType(m.r, "val", []string{"Readable", "Iterable", "AsyncIterable", "ReadableStream", "TransformStream"}, ret)
		}
	}
	if err := m.addFinishCount(pl, 1); err != nil {
		return err
	}
	return m.pump(pl, toRead, stream, end, false)
}

// toWeb is a web stream after ret.
func (m *pipelineMod) toWeb(pl, ret, stream js.Value, end bool) error {
	u := m.u
	node, err := m.check(func() bool { return u.isReadableNodeStream(ret, false) })
	if err != nil {
		return err
	}
	src := ret
	switch {
	case node:
		if src, err = m.makeAsyncIterable(ret); err != nil {
			return err
		}
	default:
		ok, err := m.check(func() bool { return u.isReadableStream(ret) })
		if err != nil {
			return err
		}
		if !ok {
			if ok, err = m.iterable(ret, js.Value{}); err != nil {
				return err
			}
		}
		if !ok {
			transform, err := m.check(func() bool { return u.isTransformStream(ret) })
			if err != nil {
				return err
			}
			if !transform {
				return errors.ArgType(m.r, "val", []string{"Readable", "Iterable", "AsyncIterable", "ReadableStream", "TransformStream"}, ret)
			}
			if src, err = ret.Get("readable"); err != nil {
				return err
			}
		}
	}
	if err := m.addFinishCount(pl, 1); err != nil {
		return err
	}
	return m.pump(pl, src, stream, end, true)
}

func (m *pipelineMod) addFinishCount(pl js.Value, n int) error {
	c, _ := pl.GetInternalFieldNumber(plFinishCount)
	return pl.SetInternalFieldNumber(plFinishCount, c+float64(n))
}

// destroyer is node's: what destroys stream when the pipeline fails, unless it finished.
func (m *pipelineMod) destroyer(stream js.Value, reading, writing bool) (ds, cleanup js.Value, err error) {
	r := m.r
	if ds, err = m.state(dsCount); err != nil {
		return
	}
	if err = ds.SetInternalField(dsStream, stream); err != nil {
		return
	}
	onClose, err := m.dsClose.New(ds)
	if err != nil {
		return
	}
	if _, err = m.invoke(stream, "on", m.u.name("close"), onClose); err != nil {
		return
	}
	opts, err := r.NewObject()
	if err != nil {
		return
	}
	if err = opts.Set("readable", r.Bool(reading)); err != nil {
		return
	}
	if err = opts.Set("writable", r.Bool(writing)); err != nil {
		return
	}
	cb, err := m.dsEos.New(ds)
	if err != nil {
		return
	}
	cleanup, err = m.eos.Call(js.Value{}, stream, opts, cb)
	return
}

func (m *pipelineMod) destroy(ds, err js.Value) error {
	finished, _ := ds.GetInternalField(dsFinished)
	if finished.ToBoolean() {
		return nil
	}
	if e := ds.SetInternalField(dsFinished, m.r.Bool(true)); e != nil {
		return e
	}
	if !err.ToBoolean() {
		var e error
		if err, e = m.r.New(m.errDestroyed, m.u.name("pipe")); e != nil {
			return e
		}
	}
	stream, _ := ds.GetInternalField(dsStream)
	return m.d.destroyer(stream, err)
}

func (m *pipelineMod) onErrorCall(c js.FunctionCall) error {
	err := c.Argument(0)
	if !err.ToBoolean() {
		return nil
	}
	name, e := err.Get("name")
	if e != nil {
		return e
	}
	if name.IsString() && name.String() == "AbortError" {
		return nil
	}
	premature, e := m.isPremature(err)
	if e != nil || premature {
		return e
	}
	return m.finishImpl(c.Data, err, false)
}

func (m *pipelineMod) isPremature(err js.Value) (bool, error) {
	code, e := err.Get("code")
	if e != nil {
		return false, e
	}
	return code.IsString() && code.String() == "ERR_STREAM_PREMATURE_CLOSE", nil
}

func (m *pipelineMod) abortCall(pl js.Value) error {
	signal, err := pl.GetInternalField(plOuterSignal)
	if err != nil {
		return err
	}
	var reason js.Value
	if !signal.IsNullish() {
		if reason, err = signal.Get("reason"); err != nil {
			return err
		}
	}
	opts, err := m.r.NewObject()
	if err != nil {
		return err
	}
	if err := opts.Set("cause", reason); err != nil {
		return err
	}
	e, err := m.r.New(m.abortError, js.Value{}, opts)
	if err != nil {
		return err
	}
	return m.finishImpl(pl, e, false)
}

// finishCall is finish(err): finishImpl, final when it is the last of the stages' finishes.
func (m *pipelineMod) finishCall(pl, err js.Value) error {
	c, _ := pl.GetInternalFieldNumber(plFinishCount)
	c--
	if e := pl.SetInternalFieldNumber(plFinishCount, c); e != nil {
		return e
	}
	return m.finishImpl(pl, err, c == 0)
}

func (m *pipelineMod) finishFn(pl js.Value) (js.Value, error) {
	f, err := pl.GetInternalField(plFinish)
	if err != nil || !f.IsUndefined() {
		return f, err
	}
	if f, err = m.finish.New(pl); err != nil {
		return js.Value{}, err
	}
	return f, pl.SetInternalField(plFinish, f)
}

func (m *pipelineMod) finishImpl(pl, err js.Value, final bool) error {
	if err.ToBoolean() {
		cur, e := pl.GetInternalField(plError)
		if e != nil {
			return e
		}
		replace := !cur.ToBoolean()
		if !replace {
			if replace, e = m.isPremature(cur); e != nil {
				return e
			}
		}
		if replace {
			if e := pl.SetInternalField(plError, err); e != nil {
				return e
			}
		}
	}
	cur, e := pl.GetInternalField(plError)
	if e != nil {
		return e
	}
	if !cur.ToBoolean() && !final {
		return nil
	}
	destroys, e := pl.GetInternalField(plDestroys)
	if e != nil {
		return e
	}
	for {
		n, e := destroys.Length()
		if e != nil {
			return e
		}
		done, _ := pl.GetInternalFieldNumber(plDestroyed)
		if int64(done) >= n {
			break
		}
		ds, e := destroys.GetIndex(int64(done))
		if e != nil {
			return e
		}
		if e := pl.SetInternalFieldNumber(plDestroyed, done+1); e != nil {
			return e
		}
		cur, e := pl.GetInternalField(plError)
		if e != nil {
			return e
		}
		if e := m.destroy(ds, cur); e != nil {
			return e
		}
	}
	disposable, e := pl.GetInternalField(plDisposable)
	if e != nil {
		return e
	}
	if !disposable.IsNullish() {
		dispose, e := disposable.GetKey(m.symDispose)
		if e != nil {
			return e
		}
		if _, e := dispose.Call(disposable); e != nil {
			return e
		}
	}
	if e := setFlag(pl, plFlags, plfAborted, true); e != nil {
		return e
	}
	if ac, e := pl.GetInternalField(plAC); e != nil {
		return e
	} else if !ac.IsUndefined() {
		if _, e := m.invoke(ac, "abort"); e != nil {
			return e
		}
	}
	if !final {
		return nil
	}
	errv, e := pl.GetInternalField(plError)
	if e != nil {
		return e
	}
	if !errv.ToBoolean() {
		list, e := pl.GetInternalField(plLastCleanup)
		if e != nil {
			return e
		}
		n, e := list.Length()
		if e != nil {
			return e
		}
		for i := range n {
			fn, e := list.GetIndex(i)
			if e != nil {
				return e
			}
			if _, e := fn.Call(js.Value{}); e != nil {
				return e
			}
		}
	}
	value, e := pl.GetInternalField(plValue)
	if e != nil {
		return e
	}
	return m.u.nextTick(m.deliver, pl, errv, value)
}

// deliverCall is the callback's tick: callback(error, value), once when pipeline wrapped it.
func (m *pipelineMod) deliverCall(c js.FunctionCall) error {
	pl := c.Argument(0)
	if f := flagsOf(pl, plFlags); f&plfOnce != 0 {
		if f&plfCalled != 0 {
			return nil
		}
		if err := setFlag(pl, plFlags, plfCalled, true); err != nil {
			return err
		}
	}
	cb, err := pl.GetInternalField(plCallback)
	if err != nil {
		return err
	}
	_, err = cb.Call(js.Value{}, c.Argument(1), c.Argument(2))
	return err
}

func (m *pipelineMod) thenOKCall(c js.FunctionCall) error {
	pl, pt, end := at0(c.Data, 0), at0(c.Data, 1), at0(c.Data, 2)
	val := c.Argument(0)
	if err := pl.SetInternalField(plValue, val); err != nil {
		return err
	}
	if !val.IsNullish() {
		if _, err := m.invoke(pt, "write", val); err != nil {
			return err
		}
	}
	if end.ToBoolean() {
		if _, err := m.invoke(pt, "end"); err != nil {
			return err
		}
	}
	return m.u.nextTick(m.finishTick, pl)
}

func (m *pipelineMod) thenErrCall(c js.FunctionCall) error {
	pl, pt := at0(c.Data, 0), at0(c.Data, 1)
	err := c.Argument(0)
	if _, e := m.invoke(pt, "destroy", err); e != nil {
		return e
	}
	return m.u.nextTick(m.finishTick, pl, err)
}

// pipe is node's pipe(src, dst, finish, finishOnlyHandleError, { end }): it returns the cleanup of
// eos on dst.
func (m *pipelineMod) pipe(pl, src, dst js.Value, end bool) (js.Value, error) {
	r, u := m.r, m.u
	ps, err := m.state(psCount)
	if err != nil {
		return js.Value{}, err
	}
	if err := setFields(ps, field{psSrc, src}, field{psDst, dst}, field{psPipeline, pl}); err != nil {
		return js.Value{}, err
	}
	onClose, err := m.pipeDstClose.New(ps)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.invoke(dst, "on", u.name("close"), onClose); err != nil {
		return js.Value{}, err
	}
	opts, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := opts.Set("end", r.Bool(false)); err != nil {
		return js.Value{}, err
	}
	if _, err := m.invoke(src, "pipe", dst, opts); err != nil {
		return js.Value{}, err
	}
	if end {
		endFn, err := m.endFn.New(ps)
		if err != nil {
			return js.Value{}, err
		}
		finished, err := m.check(func() bool { return u.isReadableFinished(src, js.Value{}).v })
		if err != nil {
			return js.Value{}, err
		}
		if finished {
			err = u.nextTick(endFn)
		} else {
			_, err = m.invoke(src, "once", u.name("end"), endFn)
		}
		if err != nil {
			return js.Value{}, err
		}
	} else if err := m.finishCall(pl, js.Value{}); err != nil {
		return js.Value{}, err
	}
	srcOpts, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := srcOpts.Set("readable", r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	if err := srcOpts.Set("writable", r.Bool(false)); err != nil {
		return js.Value{}, err
	}
	srcCb, err := m.pipeSrcEos.New(ps)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.eos.Call(js.Value{}, src, srcOpts, srcCb); err != nil {
		return js.Value{}, err
	}
	dstOpts, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := dstOpts.Set("readable", r.Bool(false)); err != nil {
		return js.Value{}, err
	}
	if err := dstOpts.Set("writable", r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	finish, err := m.finishFn(pl)
	if err != nil {
		return js.Value{}, err
	}
	return m.eos.Call(js.Value{}, dst, dstOpts, finish)
}

func (m *pipelineMod) pipeDstCloseCall(c js.FunctionCall) error {
	ps := c.Data
	if ended, _ := ps.GetInternalField(psEnded); ended.ToBoolean() {
		return nil
	}
	e, err := m.r.New(m.errPrematureClose)
	if err != nil {
		return err
	}
	return m.finishImpl(at0f(ps, psPipeline), e, false)
}

func (m *pipelineMod) endFnCall(c js.FunctionCall) error {
	ps := c.Data
	if err := ps.SetInternalField(psEnded, m.r.Bool(true)); err != nil {
		return err
	}
	_, err := m.invoke(at0f(ps, psDst), "end")
	return err
}

func (m *pipelineMod) pipeSrcEosCall(c js.FunctionCall) error {
	ps := c.Data
	src, pl := at0f(ps, psSrc), at0f(ps, psPipeline)
	err := c.Argument(0)
	if err.ToBoolean() {
		premature, e := m.isPremature(err)
		if e != nil {
			return e
		}
		if premature {
			late, e := m.endsLate(src)
			if e != nil {
				return e
			}
			if late {
				finish, e := m.finishFn(pl)
				if e != nil {
					return e
				}
				self, e := m.invoke(src, "once", m.u.name("end"), finish)
				if e != nil {
					return e
				}
				_, e = m.invoke(self, "once", m.u.name("error"), finish)
				return e
			}
		}
	}
	return m.finishCall(pl, err)
}

// endsLate says src's readable side ended without an error, so the 'end' a close came before is
// still to come.
func (m *pipelineMod) endsLate(src js.Value) (bool, error) {
	rs, err := src.Get("_readableState")
	if err != nil || rs.IsNullish() {
		return false, err
	}
	for _, f := range []struct {
		name string
		want bool
	}{{"ended", true}, {"errored", false}, {"errorEmitted", false}} {
		v, err := rs.Get(f.name)
		if err != nil {
			return false, err
		}
		if v.ToBoolean() != f.want {
			return false, nil
		}
	}
	return true, nil
}

// pump starts pumpToNode(iterable, writable, finish, { end }), or pumpToWeb when web.
func (m *pipelineMod) pump(pl, iterable, writable js.Value, end, web bool) error {
	r := m.r
	st, err := m.state(pmCount)
	if err != nil {
		return err
	}
	flags := 0
	if end {
		flags |= pfEnd
	}
	if web {
		flags |= pfWeb
	}
	if err := st.SetInternalFieldNumber(pmFlags, float64(flags)); err != nil {
		return err
	}
	if err := setFields(st, field{pmPipeline, pl}, field{pmIter, iterable}); err != nil {
		return err
	}
	if web {
		return m.escape(m.webStart(st, writable))
	}
	if err := st.SetInternalField(pmWritable, writable); err != nil {
		return err
	}
	resume, err := m.resume.New(st)
	if err != nil {
		return err
	}
	if err := st.SetInternalField(pmResume, resume); err != nil {
		return err
	}
	if _, err := m.invoke(writable, "on", m.u.name("drain"), resume); err != nil {
		return m.escape(err)
	}
	opts, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := opts.Set("readable", r.Bool(false)); err != nil {
		return err
	}
	cleanup, err := m.eos.Call(js.Value{}, writable, opts, resume)
	if err != nil {
		return m.escape(err)
	}
	if err := st.SetInternalField(pmCleanup, cleanup); err != nil {
		return err
	}
	needDrain, err := writable.Get("writableNeedDrain")
	if err != nil {
		return m.escape(m.catch(st, err))
	}
	if needDrain.ToBoolean() {
		return m.escape(m.wait(st, phDrain))
	}
	return m.escape(m.loopStart(st))
}

// webStart is pumpToWeb's start: its writer is got before its try.
func (m *pipelineMod) webStart(st, writable js.Value) error {
	transform, err := m.check(func() bool { return m.u.isTransformStream(writable) })
	if err != nil {
		return err
	}
	if transform {
		if writable, err = writable.Get("writable"); err != nil {
			return err
		}
	}
	writer, err := m.invoke(writable, "getWriter")
	if err != nil {
		return err
	}
	if err := st.SetInternalField(pmWritable, writer); err != nil {
		return err
	}
	return m.loopStart(st)
}

// await reacts to v, as await does, continuing with phase.
func (m *pipelineMod) await(st, v js.Value, phase int) error {
	r := m.r
	if err := st.SetInternalFieldNumber(pmPhase, float64(phase)); err != nil {
		return err
	}
	p := v
	isPromise := false
	if _, _, ok, err := r.PromiseState(v); err != nil {
		return err
	} else if ok {
		ctor, err := v.Get("constructor")
		if err != nil {
			return m.awaitRejected(st, err)
		}
		isPromise = ctor.StrictEquals(m.promise)
	}
	if !isPromise {
		var err error
		if p, err = r.NewPendingPromise(); err != nil {
			return err
		}
		if err := r.ResolvePromise(p, v); err != nil {
			return err
		}
	}
	return r.React(p, m.pumpOK, m.pumpErr, st)
}

// awaitRejected is the await of a promise rejected with what err threw, in the phase set.
func (m *pipelineMod) awaitRejected(st js.Value, err error) error {
	ex, ok := err.(*js.Exception)
	if !ok {
		return err
	}
	p, err := m.r.NewPendingPromise()
	if err != nil {
		return err
	}
	if err := m.r.React(p, m.pumpOK, m.pumpErr, st); err != nil {
		return err
	}
	return m.r.RejectPromise(p, ex.Value())
}

func phaseOf(st js.Value) int {
	p, _ := st.GetInternalFieldNumber(pmPhase)
	return int(p)
}

// pumpSettled continues a pump whose await settled with v (fulfilled when ok).
func (m *pipelineMod) pumpSettled(st, v js.Value, ok bool) error {
	web := flagsOf(st, pmFlags)&pfWeb != 0
	switch phase := phaseOf(st); {
	case phase == phReturn || phase == phReturnSync && !ok:
		thrown, _ := st.GetInternalField(pmThrown)
		return m.catchValue(st, thrown)
	case phase == phReturnSync:
		res, err := m.r.NewIterResult(js.Value{}, true)
		if err != nil {
			return err
		}
		return m.await(st, res, phReturn)
	case phase == phAbort && ok:
		return m.finishWeb(st, at0f(st, pmThrown))
	case phase == phAbort:
		return m.finishCall(at0f(st, pmPipeline), v)
	case !ok && phase == phBody:
		return m.close(st, v)
	case !ok:
		return m.catchValue(st, v)
	}
	switch phaseOf(st) {
	case phDrain:
		return m.loopStart(st)
	case phNext:
		return m.loopGot(st, v)
	case phSyncValue:
		res, err := m.r.NewIterResult(v, flagsOf(st, pmFlags)&pfSyncDone != 0)
		if err != nil {
			return err
		}
		return m.await(st, res, phNext)
	case phBody:
		if !web {
			return m.loopNext(st)
		}
		writer, chunk := at0f(st, pmWritable), at0f(st, pmChunk)
		if err := st.SetInternalField(pmChunk, js.Value{}); err != nil {
			return err
		}
		p, err := m.invoke(writer, "write", chunk)
		if err == nil {
			_, err = m.invoke(p, "catch", m.nop)
		}
		if err != nil {
			return m.closeErr(st, err)
		}
		return m.loopNext(st)
	case phEnd:
		if !web || flagsOf(st, pmFlags)&pfEnd == 0 {
			return m.finishOK(st)
		}
		p, err := m.invoke(at0f(st, pmWritable), "close")
		if err != nil {
			return m.catch(st, err)
		}
		return m.await(st, p, phClose)
	case phClose:
		return m.finishOK(st)
	}
	return nil
}

// loopStart is for await's GetIterator(iterable, async).
func (m *pipelineMod) loopStart(st js.Value) error {
	iterable := at0f(st, pmIter)
	method, err := iterable.GetKey(m.symAsync)
	if err != nil {
		return m.catch(st, err)
	}
	sync := method.IsNullish()
	if sync {
		if method, err = iterable.GetKey(m.symSync); err != nil {
			return m.catch(st, err)
		}
		if !method.IsFunction() {
			return m.catch(st, m.r.ThrowTypeError("%s is not async iterable", iterable.TypeOf()))
		}
	}
	iter, err := method.Call(iterable)
	if err != nil {
		return m.catch(st, err)
	}
	if !iter.IsObject() {
		return m.catch(st, m.r.ThrowTypeError("Result of the Symbol.asyncIterator method is not an object"))
	}
	next, err := iter.Get("next")
	if err != nil {
		return m.catch(st, err)
	}
	if err := setFlag(st, pmFlags, pfSync, sync); err != nil {
		return err
	}
	if err := st.SetInternalField(pmIter, iter); err != nil {
		return err
	}
	if err := st.SetInternalField(pmNext, next); err != nil {
		return err
	}
	return m.loopNext(st)
}

// loopNext awaits the iterator's next result; a sync iterator's as for await's wrapper makes it,
// its value awaited first.
func (m *pipelineMod) loopNext(st js.Value) error {
	iter, next := at0f(st, pmIter), at0f(st, pmNext)
	res, err := next.Call(iter)
	if err != nil {
		return m.catch(st, err)
	}
	if flagsOf(st, pmFlags)&pfSync == 0 {
		return m.await(st, res, phNext)
	}
	if err := st.SetInternalFieldNumber(pmPhase, phNext); err != nil {
		return err
	}
	if !res.IsObject() {
		return m.awaitRejected(st, m.r.ThrowTypeError("Iterator result %s is not an object", res.String()))
	}
	done, err := res.Get("done")
	if err != nil {
		return m.awaitRejected(st, err)
	}
	value, err := res.Get("value")
	if err != nil {
		return m.awaitRejected(st, err)
	}
	if err := setFlag(st, pmFlags, pfSyncDone, done.ToBoolean()); err != nil {
		return err
	}
	return m.await(st, value, phSyncValue)
}

func (m *pipelineMod) loopGot(st, res js.Value) error {
	if !res.IsObject() {
		return m.catch(st, m.r.ThrowTypeError("Iterator result %s is not an object", res.String()))
	}
	done, err := res.Get("done")
	if err != nil {
		return m.catch(st, err)
	}
	if done.ToBoolean() {
		return m.after(st)
	}
	chunk, err := res.Get("value")
	if err != nil {
		return m.catch(st, err)
	}
	if flagsOf(st, pmFlags)&pfWeb != 0 {
		if err := st.SetInternalField(pmChunk, chunk); err != nil {
			return err
		}
		ready, err := at0f(st, pmWritable).Get("ready")
		if err != nil {
			return m.closeErr(st, err)
		}
		return m.await(st, ready, phBody)
	}
	ok, err := m.invoke(at0f(st, pmWritable), "write", chunk)
	if err != nil {
		return m.closeErr(st, err)
	}
	if !ok.ToBoolean() {
		return m.wait(st, phBody)
	}
	return m.loopNext(st)
}

// after is what follows the loop.
func (m *pipelineMod) after(st js.Value) error {
	writable := at0f(st, pmWritable)
	if flagsOf(st, pmFlags)&pfWeb != 0 {
		ready, err := writable.Get("ready")
		if err != nil {
			return m.catch(st, err)
		}
		return m.await(st, ready, phEnd)
	}
	if flagsOf(st, pmFlags)&pfEnd == 0 {
		return m.finishOK(st)
	}
	if _, err := m.invoke(writable, "end"); err != nil {
		return m.catch(st, err)
	}
	return m.wait(st, phEnd)
}

func (m *pipelineMod) closeErr(st js.Value, err error) error {
	ex, ok := err.(*js.Exception)
	if !ok {
		return err
	}
	return m.close(st, ex.Value())
}

// close is AsyncIteratorClose as the loop's body throws thrown: the iterator's return() is called
// and awaited, and thrown goes on to catch. A sync iterator's return is for await's wrapper's, which
// always exists and settles a promise.
func (m *pipelineMod) close(st, thrown js.Value) error {
	if err := st.SetInternalField(pmThrown, thrown); err != nil {
		return err
	}
	iter := at0f(st, pmIter)
	sync := flagsOf(st, pmFlags)&pfSync != 0
	ret, err := iter.Get("return")
	switch {
	case err != nil && sync:
		return m.awaitRejected(m.setPhase(st, phReturn), err)
	case err != nil:
		return m.catchValue(st, thrown)
	case ret.IsNullish() && sync:
		res, err := m.r.NewIterResult(js.Value{}, true)
		if err != nil {
			return err
		}
		return m.await(st, res, phReturn)
	case ret.IsNullish():
		return m.catchValue(st, thrown)
	}
	res, err := ret.Call(iter)
	switch {
	case err != nil && sync:
		return m.awaitRejected(m.setPhase(st, phReturn), err)
	case err != nil:
		return m.catchValue(st, thrown)
	case sync && !res.IsObject():
		return m.awaitRejected(m.setPhase(st, phReturn), m.r.ThrowTypeError("Iterator result %s is not an object", res.String()))
	case sync:
		return m.await(st, res, phReturnSync)
	}
	return m.await(st, res, phReturn)
}

func (m *pipelineMod) setPhase(st js.Value, phase int) js.Value {
	st.SetInternalFieldNumber(pmPhase, float64(phase))
	return st
}

// wait is pumpToNode's `await wait()`: a promise that resume settles, rejected at once when an
// error came already.
func (m *pipelineMod) wait(st js.Value, phase int) error {
	r := m.r
	p, err := r.NewPendingPromise()
	if err != nil {
		return err
	}
	if err := m.setPhase(st, phase).SetInternalField(pmWait, p); err != nil {
		return err
	}
	if err := r.React(p, m.pumpOK, m.pumpErr, st); err != nil {
		return err
	}
	if e := at0f(st, pmError); e.ToBoolean() {
		return r.RejectPromise(p, e)
	}
	return setFlag(st, pmFlags, pfWaiting, true)
}

func (m *pipelineMod) resumeCall(c js.FunctionCall) error {
	st := c.Data
	if err := c.Argument(0); err.ToBoolean() {
		if e := st.SetInternalField(pmError, err); e != nil {
			return e
		}
	}
	if flagsOf(st, pmFlags)&pfWaiting == 0 {
		return nil
	}
	if err := setFlag(st, pmFlags, pfWaiting, false); err != nil {
		return err
	}
	p := at0f(st, pmWait)
	if err := st.SetInternalField(pmWait, js.Value{}); err != nil {
		return err
	}
	if e := at0f(st, pmError); e.ToBoolean() {
		return m.r.RejectPromise(p, e)
	}
	return m.r.ResolvePromise(p, js.Value{})
}

// finishOK is the try block's finish().
func (m *pipelineMod) finishOK(st js.Value) error {
	if err := m.finishCall(at0f(st, pmPipeline), js.Value{}); err != nil {
		return m.catch(st, err)
	}
	if flagsOf(st, pmFlags)&pfWeb != 0 {
		return nil
	}
	return m.finally(st, nil)
}

func (m *pipelineMod) catch(st js.Value, err error) error {
	ex, ok := err.(*js.Exception)
	if !ok {
		return err
	}
	return m.catchValue(st, ex.Value())
}

// catchValue is the catch block with err: pumpToNode finishes with it, pumpToWeb aborts its writer
// first.
func (m *pipelineMod) catchValue(st, err js.Value) error {
	pl := at0f(st, pmPipeline)
	if flagsOf(st, pmFlags)&pfWeb != 0 {
		if e := st.SetInternalField(pmThrown, err); e != nil {
			return e
		}
		p, e := m.invoke(at0f(st, pmWritable), "abort", err)
		if e != nil {
			ex, ok := e.(*js.Exception)
			if !ok {
				return e
			}
			return m.finishWeb(st, ex.Value())
		}
		return m.await(st, p, phAbort)
	}
	if prev := at0f(st, pmError); prev.ToBoolean() && !prev.StrictEquals(err) {
		var e error
		if err, e = m.aggregate.Call(js.Value{}, prev, err); e != nil {
			return m.finally(st, e)
		}
	}
	return m.finally(st, m.finishCall(pl, err))
}

// finishWeb is pumpToWeb's finish(err) in its catch, a throw from it caught to finish again.
func (m *pipelineMod) finishWeb(st, err js.Value) error {
	pl := at0f(st, pmPipeline)
	e := m.finishCall(pl, err)
	if ex, ok := e.(*js.Exception); ok {
		return m.finishCall(pl, ex.Value())
	}
	return e
}

// finally is pumpToNode's finally block, after the try or catch ended with pending.
func (m *pipelineMod) finally(st js.Value, pending error) error {
	if _, err := at0f(st, pmCleanup).Call(js.Value{}); err != nil {
		return err
	}
	if _, err := m.invoke(at0f(st, pmWritable), "off", m.u.name("drain"), at0f(st, pmResume)); err != nil {
		return err
	}
	return pending
}

func loadPipeline(r *js.Runtime, module js.Value) error {
	m, err := pipelineOf(r)
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	impl, err := r.NewScopedMethod("pipelineImpl", 3, m.implCall)
	if err != nil {
		return err
	}
	pipeline, err := r.NewScopedMethod("pipeline", 0, m.pipelineCall)
	if err != nil {
		return err
	}
	if err := exports.Set("pipelineImpl", impl); err != nil {
		return err
	}
	if err := exports.Set("pipeline", pipeline); err != nil {
		return err
	}
	return module.Set("exports", exports)
}

func init() { builtin.RegisterInternal("internal/streams/pipeline", loadPipeline) }
