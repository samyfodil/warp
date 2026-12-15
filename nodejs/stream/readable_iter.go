package stream

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
)

// Readable's async iterator is node's createAsyncIterator, an async generator, as a state machine
// over the iterator object's internal fields: requests queue as an async generator's do, and each
// await the generator would make (yield, the wait for 'readable', return's value) is a reaction to
// a promise, so the ticks are the generator's.
const (
	ifStream = iota
	ifOptions
	ifState
	ifError
	ifQueue
	ifHead
	ifListener
	ifCleanup
	ifWait
	ifCount
)

const (
	itStart = iota
	itYield
	itRunning
	itDone
	itAwaitReturn
)

const (
	reqNext = iota
	reqReturn
	reqThrow
)

func (m *readableMod) iterTemplates() error {
	r := m.r
	var err error
	if m.iterListener, err = r.NewFunctionTemplate("next", 1, func(c js.FunctionCall) (js.Value, error) {
		if !c.This.StrictEquals(at0f(c.Data, ifStream)) {
			return js.Value{}, nil
		}
		return js.Value{}, m.iterWake(c.Data)
	}); err != nil {
		return err
	}
	if m.iterEOS, err = r.NewFunctionTemplate("", 1, func(c js.FunctionCall) (js.Value, error) {
		it, e := c.Data, c.Argument(0)
		errv := m.u.null()
		if e.ToBoolean() {
			agg, err := m.aggregate.Call(js.Value{}, at0f(it, ifError), e)
			if err != nil {
				return js.Value{}, err
			}
			errv = agg
		}
		if err := it.SetInternalField(ifError, errv); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.iterWake(it)
	}); err != nil {
		return err
	}
	for _, x := range []struct {
		dst  *js.Value
		name string
		fn   js.Func
	}{
		{&m.iterResumeFn, "", func(c js.FunctionCall) (js.Value, error) { return js.Value{}, m.iterLoop(c.Argument(0)) }},
		{&m.iterYieldOK, "", func(c js.FunctionCall) (js.Value, error) {
			it := c.Argument(0)
			if err := m.iterSettle(it, c.Argument(1), false, false); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.iterDrain(it)
		}},
		{&m.iterRejected, "", func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.iterCatch(c.Argument(0), c.Argument(1))
		}},
		{&m.iterReturnOK, "", func(c js.FunctionCall) (js.Value, error) {
			it := c.Argument(0)
			if s, _ := it.GetInternalFieldNumber(ifState); s == itAwaitReturn {
				it.SetInternalFieldNumber(ifState, itDone)
				if err := m.iterSettle(it, c.Argument(1), true, false); err != nil {
					return js.Value{}, err
				}
				return js.Value{}, m.iterDrain(it)
			}
			return js.Value{}, m.iterFinish(it, c.Argument(1), false)
		}},
		{&m.iterReturnRejected, "", func(c js.FunctionCall) (js.Value, error) {
			it := c.Argument(0)
			if s, _ := it.GetInternalFieldNumber(ifState); s == itAwaitReturn {
				it.SetInternalFieldNumber(ifState, itDone)
				if err := m.iterSettle(it, c.Argument(1), false, true); err != nil {
					return js.Value{}, err
				}
				return js.Value{}, m.iterDrain(it)
			}
			return js.Value{}, m.iterCatch(it, c.Argument(1))
		}},
	} {
		f, err := r.NewLentMethod(x.name, 0, x.fn)
		if err != nil {
			return err
		}
		*x.dst = f.Keep()
	}
	base, err := r.Intrinsic("AsyncIteratorPrototype")
	if err != nil {
		return err
	}
	proto, err := r.NewObjectWithPrototype(base)
	if err != nil {
		return err
	}
	if err := r.SetClassName(proto, "createAsyncIterator"); err != nil {
		return err
	}
	for i, name := range []string{"next", "return", "throw"} {
		kind, site := i, r.FrameSite(name, "", 0, 0)
		f, err := r.NewLentMethod(name, 1, func(c js.FunctionCall) (js.Value, error) {
			var p js.Value
			err := r.InFrame(site, c.This, func() (err error) {
				p, err = m.iterRequest(c.This, kind, c.Argument(0))
				return err
			})
			return p, err
		})
		if err != nil {
			return err
		}
		if err := proto.DefineDataProperty(name, f, true, false, true); err != nil {
			return err
		}
	}
	tag, err := r.Symbol("toStringTag")
	if err != nil {
		return err
	}
	if err := proto.DefineDataProperty(tag, m.str("AsyncGenerator"), false, false, true); err != nil {
		return err
	}
	m.iterProto = proto.Keep()
	return nil
}

func at0f(it js.Value, i int) js.Value {
	x, _ := it.GetInternalField(i)
	return x
}

// streamToAsyncIterator is node's: a non-Readable is wrapped first.
func (m *readableMod) streamToAsyncIterator(stream, options js.Value) (js.Value, error) {
	r := m.r
	read, err := stream.Get("read")
	if err != nil {
		return js.Value{}, err
	}
	if !read.IsFunction() {
		opts, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := opts.Set("objectMode", r.Bool(true)); err != nil {
			return js.Value{}, err
		}
		if stream, err = m.wrapStatic(stream, opts); err != nil {
			return js.Value{}, err
		}
	}
	it, err := r.NewObjectWithPrototype(m.iterProto)
	if err != nil {
		return js.Value{}, err
	}
	if err := it.SetInternalFieldCount(ifCount); err != nil {
		return js.Value{}, err
	}
	queue, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	for _, f := range []struct {
		i int
		v js.Value
	}{{ifStream, stream}, {ifOptions, options}, {ifQueue, queue}} {
		if err := it.SetInternalField(f.i, f.v); err != nil {
			return js.Value{}, err
		}
	}
	it.SetInternalFieldNumber(ifState, itStart)
	it.SetInternalFieldNumber(ifHead, 0)
	return it, it.Set("stream", stream)
}

func (m *readableMod) iterRequest(it js.Value, kind int, v js.Value) (js.Value, error) {
	r := m.r
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	if it.InternalFieldCount() != ifCount {
		return p, r.RejectPromise(p, exceptionValue(r.ThrowTypeError("next method called on incompatible receiver")))
	}
	queue := at0f(it, ifQueue)
	for _, x := range []js.Value{m.num(float64(kind)), v, p} {
		if err := queue.Push(x); err != nil {
			return js.Value{}, err
		}
	}
	if s, _ := it.GetInternalFieldNumber(ifState); s != itRunning && s != itAwaitReturn {
		if err := m.iterDrain(it); err != nil {
			return js.Value{}, err
		}
	}
	return p, nil
}

// iterHead is the oldest pending request.
func (m *readableMod) iterHead(it js.Value) (kind int, v, p js.Value, ok bool) {
	queue := at0f(it, ifQueue)
	head, _ := it.GetInternalFieldNumber(ifHead)
	n, _ := queue.Length()
	if int64(head) >= n {
		return 0, js.Value{}, js.Value{}, false
	}
	k, _ := at(queue, int(head))
	f, _ := k.ToNumber()
	return int(f), at0(queue, int(head)+1), at0(queue, int(head)+2), true
}

// iterSettle completes the oldest request: with {value, done}, or rejected with value.
func (m *readableMod) iterSettle(it, value js.Value, done, reject bool) error {
	r := m.r
	_, _, p, ok := m.iterHead(it)
	if !ok {
		return nil
	}
	queue := at0f(it, ifQueue)
	head, _ := it.GetInternalFieldNumber(ifHead)
	head += 3
	if n, _ := queue.Length(); int64(head) >= n {
		if err := queue.Set("length", m.num(0)); err != nil {
			return err
		}
		head = 0
	}
	it.SetInternalFieldNumber(ifHead, head)
	if s, _ := it.GetInternalFieldNumber(ifState); s == itRunning {
		next := itYield
		if done || reject {
			next = itDone
		}
		it.SetInternalFieldNumber(ifState, float64(next))
	}
	if reject {
		return r.RejectPromise(p, value)
	}
	res, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := res.Set("value", value); err != nil {
		return err
	}
	if err := res.Set("done", r.Bool(done)); err != nil {
		return err
	}
	return r.ResolvePromise(p, res)
}

// iterAwait reacts to v as await would, calling ok or rejected with (it, result): a promise
// whose constructor is not %Promise% is wrapped, as PromiseResolve does.
func (m *readableMod) iterAwait(it, v, ok, rejected js.Value) error {
	r := m.r
	p := v
	_, _, isPromise, err := r.PromiseState(v)
	if err != nil {
		return err
	}
	if isPromise {
		ctor, err := v.Get("constructor")
		if err != nil {
			return err
		}
		isPromise = ctor.StrictEquals(m.promise)
	}
	if !isPromise {
		if p, err = r.NewPendingPromise(); err != nil {
			return err
		}
		if err := r.ResolvePromise(p, v); err != nil {
			return err
		}
	}
	return r.React(p, ok, rejected, it)
}

func (m *readableMod) iterDrain(it js.Value) error {
	for {
		s, _ := it.GetInternalFieldNumber(ifState)
		if s == itRunning || s == itAwaitReturn {
			return nil
		}
		kind, v, _, ok := m.iterHead(it)
		if !ok {
			return nil
		}
		switch {
		case s == itStart && kind == reqNext:
			it.SetInternalFieldNumber(ifState, itRunning)
			if err := m.iterStart(it); err != nil {
				ex, ok := err.(*js.Exception)
				if !ok {
					return err
				}
				if err := m.iterSettle(it, ex.Value(), true, true); err != nil {
					return err
				}
				continue
			}
			return m.iterLoop(it)
		case s == itYield && kind == reqNext:
			it.SetInternalFieldNumber(ifState, itRunning)
			return m.iterLoop(it)
		case s == itYield && kind == reqReturn:
			it.SetInternalFieldNumber(ifState, itRunning)
			return m.iterAwait(it, v, m.iterReturnOK, m.iterReturnRejected)
		case s == itYield && kind == reqThrow:
			it.SetInternalFieldNumber(ifState, itRunning)
			return m.iterCatch(it, v)
		case kind == reqReturn:
			it.SetInternalFieldNumber(ifState, itAwaitReturn)
			return m.iterAwait(it, v, m.iterReturnOK, m.iterReturnRejected)
		case kind == reqThrow:
			it.SetInternalFieldNumber(ifState, itDone)
			if err := m.iterSettle(it, v, false, true); err != nil {
				return err
			}
		default:
			it.SetInternalFieldNumber(ifState, itDone)
			if err := m.iterSettle(it, js.Value{}, true, false); err != nil {
				return err
			}
		}
	}
}

func exceptionValue(err error) js.Value {
	if ex, ok := err.(*js.Exception); ok {
		return ex.Value()
	}
	return js.Value{}
}

// iterStart is the generator's prologue: the 'readable' listener and eos.
func (m *readableMod) iterStart(it js.Value) error {
	r := m.r
	stream := at0f(it, ifStream)
	listener, err := m.iterListener.New(it)
	if err != nil {
		return err
	}
	if err := it.SetInternalField(ifListener, listener); err != nil {
		return err
	}
	if _, err := m.invoke(stream, "on", m.str("readable"), listener); err != nil {
		return err
	}
	opts, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := opts.Set("writable", r.Bool(false)); err != nil {
		return err
	}
	cb, err := m.iterEOS.New(it)
	if err != nil {
		return err
	}
	cleanup, err := m.eos.Call(js.Value{}, stream, opts, cb)
	if err != nil {
		return err
	}
	return it.SetInternalField(ifCleanup, cleanup)
}

// iterWake is callback(): the generator, if waiting for 'readable' or the end, goes on.
func (m *readableMod) iterWake(it js.Value) error {
	wait := at0f(it, ifWait)
	if !wait.ToBoolean() {
		return nil
	}
	if err := it.SetInternalField(ifWait, js.Value{}); err != nil {
		return err
	}
	return m.r.ResolvePromise(wait, js.Value{})
}

// iterLoop is the generator's while loop, from its top.
func (m *readableMod) iterLoop(it js.Value) error {
	r := m.r
	stream := at0f(it, ifStream)
	destroyed, err := stream.Get("destroyed")
	if err != nil {
		return m.iterCatch(it, exceptionValue(err))
	}
	chunk := m.u.null()
	if !destroyed.ToBoolean() {
		if chunk, err = m.readFn.invoke(stream); err != nil {
			return m.iterCatch(it, exceptionValue(err))
		}
	}
	errv := at0f(it, ifError)
	switch {
	case !chunk.IsNull():
		return m.iterAwait(it, chunk, m.iterYieldOK, m.iterRejected)
	case errv.ToBoolean():
		return m.iterCatch(it, errv)
	case errv.IsNull():
		return m.iterFinish(it, js.Value{}, false)
	}
	wait, err := r.NewPendingPromise()
	if err != nil {
		return err
	}
	if err := it.SetInternalField(ifWait, wait); err != nil {
		return err
	}
	return r.React(wait, m.iterResumeFn, js.Value{}, it)
}

// iterCatch is the generator's catch: the error is aggregated and thrown on through finally.
func (m *readableMod) iterCatch(it, e js.Value) error {
	agg, err := m.aggregate.Call(js.Value{}, at0f(it, ifError), e)
	if err != nil {
		return err
	}
	if err := it.SetInternalField(ifError, agg); err != nil {
		return err
	}
	return m.iterFinish(it, agg, true)
}

// iterFinish runs the generator's finally, then completes the request with value (rejecting it
// when throwing), or with what finally threw.
func (m *readableMod) iterFinish(it, value js.Value, throwing bool) error {
	if err := m.iterFinally(it); err != nil {
		ex, ok := err.(*js.Exception)
		if !ok {
			return err
		}
		value, throwing = ex.Value(), true
	}
	if err := m.iterSettle(it, value, true, throwing); err != nil {
		return err
	}
	return m.iterDrain(it)
}

func (m *readableMod) iterFinally(it js.Value) error {
	stream, errv := at0f(it, ifStream), at0f(it, ifError)
	cond := errv.ToBoolean()
	if !cond {
		cond = true
		if opts := at0f(it, ifOptions); !opts.IsNullish() {
			d, err := opts.Get("destroyOnReturn")
			if err != nil {
				return err
			}
			cond = !(d.IsBool() && !d.ToBoolean())
		}
	}
	if cond && !errv.IsUndefined() {
		st, err := stream.GetProp(m.u.k.readableState)
		if err != nil {
			return err
		}
		ad, err := st.Get("autoDestroy")
		if err != nil {
			return err
		}
		cond = ad.ToBoolean()
	}
	if cond {
		return m.d.destroyer(stream, m.u.null())
	}
	if _, err := m.invoke(stream, "off", m.str("readable"), at0f(it, ifListener)); err != nil {
		return err
	}
	_, err := at0f(it, ifCleanup).Call(js.Value{})
	return err
}

func (m *readableMod) asyncIterator(c js.FunctionCall) (js.Value, error) {
	return m.streamToAsyncIterator(c.This, js.Value{})
}

func (m *readableMod) iterator(c js.FunctionCall) (js.Value, error) {
	options := c.Argument(0)
	if !options.IsUndefined() {
		if err := errors.ValidateObject(m.r, options, "options", 0); err != nil {
			return js.Value{}, err
		}
	}
	return m.streamToAsyncIterator(c.This, options)
}
