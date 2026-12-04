package stream

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// Readable.from is node's lib/internal/streams/from.js. Its async functions are state machines over
// the internal fields of one state object, and each await is a reaction to a promise, so the ticks
// are the async functions'.
const (
	ffReadable = iota
	ffIterator
	ffFlags
	ffPromise
	ffError
	ffStep
	ffDone
	ffCount
)

const (
	flAsync = 1 << iota
	flReading
	flAsyncValues
)

const (
	closeThrow = iota
	closeThrowValue
	closeReturn
	closeReturnValue
)

// mixedOK and mixedErr are the reactions to a promise among a sync iterator's values: the one
// changeToAsyncValues and nextSyncWithAsyncValues each await come to the same steps.
type fromMod struct {
	read, destroy, readValue *js.FunctionTemplate
	thenOK, thenErr          *js.FunctionTemplate
	nextOK, nextErr          js.Value
	mixedOK, mixedErr        js.Value
	closeOK, closeErr        js.Value
	symAsync, symSync        js.Value
	errNullValues            js.Value
}

func (m *readableMod) fromFlags(st js.Value) int {
	f, _ := st.GetInternalFieldNumber(ffFlags)
	return int(f)
}

func (m *readableMod) fromSet(st js.Value, flag int, on bool) {
	f := m.fromFlags(st)
	if on {
		f |= flag
	} else {
		f &^= flag
	}
	st.SetInternalFieldNumber(ffFlags, float64(f))
}

// fromCatch runs body as the try block of from.js: an exception it throws destroys the stream.
func (m *readableMod) fromCatch(st js.Value, body func() (cont bool, err error)) (bool, error) {
	cont, err := body()
	if err == nil {
		return cont, nil
	}
	ex, ok := err.(*js.Exception)
	if !ok {
		return false, err
	}
	return false, m.fromDestroy(st, ex.Value())
}

func (m *readableMod) fromDestroy(st, e js.Value) error {
	readable := at0f(st, ffReadable)
	destroy, err := readable.Get("destroy")
	if err != nil {
		return err
	}
	_, err = destroy.Call(readable, e)
	return err
}

// fromCheck throws the TypeError of destructuring res; src is what V8 names res.
func (m *readableMod) fromCheck(res js.Value, src string) error {
	switch {
	case res.IsNull():
		return m.r.ThrowTypeError("Cannot destructure property 'value' of '%s' as it is null.", src)
	case res.IsUndefined():
		return m.r.ThrowTypeError("Cannot destructure property 'value' of '%s' as it is undefined.", src)
	}
	return nil
}

// fromResult is `const { value, done } = res`.
func (m *readableMod) fromResult(res js.Value, src string) (value js.Value, done bool, err error) {
	if err := m.fromCheck(res, src); err != nil {
		return js.Value{}, false, err
	}
	if value, err = res.Get("value"); err != nil {
		return js.Value{}, false, err
	}
	d, err := res.Get("done")
	if err != nil {
		return js.Value{}, false, err
	}
	return value, d.ToBoolean(), nil
}

func (m *readableMod) fromNext(st js.Value) (js.Value, error) {
	it := at0f(st, ffIterator)
	next, err := it.Get("next")
	if err != nil {
		return js.Value{}, err
	}
	if !next.IsFunction() {
		return js.Value{}, m.r.ThrowTypeError("iterator.next is not a function")
	}
	return next.Call(it)
}

func (m *readableMod) fromPushEnd(st js.Value) error {
	_, err := m.pushFn.invoke(at0f(st, ffReadable), m.u.null())
	return err
}

// fromPush pushes value, reporting whether the loop goes on.
func (m *readableMod) fromPush(st, value js.Value) (bool, error) {
	if value.IsNull() {
		m.fromSet(st, flReading, false)
		e, err := m.newErr(m.f.errNullValues)
		if err != nil {
			return false, err
		}
		return false, m.r.Throw(e)
	}
	ok, err := m.pushFn.invoke(at0f(st, ffReadable), value)
	if err != nil {
		return false, err
	}
	if ok.ToBoolean() {
		return true, nil
	}
	m.fromSet(st, flReading, false)
	return false, nil
}

func (m *readableMod) fromIsThenable(v js.Value) (bool, error) {
	if !v.ToBoolean() {
		return false, nil
	}
	then, err := v.Get("then")
	return then.IsFunction(), err
}

func (m *readableMod) fromNextSyncValues(st js.Value) error {
	for {
		cont, err := m.fromCatch(st, func() (bool, error) {
			res, err := m.fromNext(st)
			if err != nil {
				return false, err
			}
			value, done, err := m.fromResult(res, "iterator.next(...)")
			if err != nil {
				return false, err
			}
			if done {
				return false, m.fromPushEnd(st)
			}
			thenable, err := m.fromIsThenable(value)
			if err != nil {
				return false, err
			}
			if thenable {
				m.fromSet(st, flAsyncValues, true)
				return false, m.iterAwait(st, value, m.f.mixedOK, m.f.mixedErr)
			}
			return m.fromPush(st, value)
		})
		if err != nil || !cont {
			return err
		}
	}
}

func (m *readableMod) fromNextMixed(st js.Value) error {
	for {
		cont, err := m.fromCatch(st, func() (bool, error) {
			res, err := m.fromNext(st)
			if err != nil {
				return false, err
			}
			value, done, err := m.fromResult(res, "iterator.next(...)")
			if err != nil {
				return false, err
			}
			if done {
				return false, m.fromPushEnd(st)
			}
			thenable, err := m.fromIsThenable(value)
			if err != nil {
				return false, err
			}
			if thenable {
				return false, m.iterAwait(st, value, m.f.mixedOK, m.f.mixedErr)
			}
			return m.fromPush(st, value)
		})
		if err != nil || !cont {
			return err
		}
	}
}

func (m *readableMod) fromNextAsync(st js.Value) error {
	_, err := m.fromCatch(st, func() (bool, error) {
		res, err := m.fromNext(st)
		if err != nil {
			return false, err
		}
		return false, m.iterAwait(st, res, m.f.nextOK, m.f.nextErr)
	})
	return err
}

// fromAfter runs what follows an await in the loop, step being the await's reaction; the loop goes
// on through again.
func (m *readableMod) fromAfter(st js.Value, step func() (bool, error), again func(js.Value) error) error {
	cont, err := m.fromCatch(st, step)
	if err != nil || !cont {
		return err
	}
	return again(st)
}

func (m *readableMod) fromRead(c js.FunctionCall) (js.Value, error) {
	st := c.Data
	if m.fromFlags(st)&flReading != 0 {
		return js.Value{}, nil
	}
	m.fromSet(st, flReading, true)
	switch f := m.fromFlags(st); {
	case f&flAsync != 0:
		return js.Value{}, m.fromNextAsync(st)
	case f&flAsyncValues != 0:
		return js.Value{}, m.fromNextMixed(st)
	}
	return js.Value{}, m.fromNextSyncValues(st)
}

func (m *readableMod) fromDestroyFn(c js.FunctionCall) (js.Value, error) {
	st, e, cb := c.Data, c.Argument(0), c.Argument(1)
	p, err := m.fromClose(st, e)
	if err != nil {
		return js.Value{}, err
	}
	data, err := m.r.NewArray(cb, e)
	if err != nil {
		return js.Value{}, err
	}
	ok, err := m.f.thenOK.New(data)
	if err != nil {
		return js.Value{}, err
	}
	rj, err := m.f.thenErr.New(data)
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.r.PromiseThen(p, ok, rj)
	return js.Value{}, err
}

// fromClose is from.js's async close(error): the promise it returns.
func (m *readableMod) fromClose(st, e js.Value) (js.Value, error) {
	p, err := m.r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	if err := st.SetInternalField(ffPromise, p); err != nil {
		return js.Value{}, err
	}
	return p, m.fromCloseStep(st, func() error { return m.fromCloseBegin(st, e) })
}

// fromCloseStep runs a step of close: what it throws rejects close's promise.
func (m *readableMod) fromCloseStep(st js.Value, step func() error) error {
	err := step()
	ex, ok := err.(*js.Exception)
	if !ok {
		return err
	}
	return m.r.RejectPromise(at0f(st, ffPromise), ex.Value())
}

func (m *readableMod) fromCloseBegin(st, e js.Value) error {
	it := at0f(st, ffIterator)
	if !e.IsNullish() {
		throw, err := it.Get("throw")
		if err != nil {
			return err
		}
		if throw.IsFunction() {
			res, err := throw.Call(it, e)
			if err != nil {
				return err
			}
			st.SetInternalFieldNumber(ffStep, closeThrow)
			return m.iterAwait(st, res, m.f.closeOK, m.f.closeErr)
		}
	}
	return m.fromCloseReturn(st)
}

func (m *readableMod) fromCloseReturn(st js.Value) error {
	it := at0f(st, ffIterator)
	ret, err := it.Get("return")
	if err != nil {
		return err
	}
	if !ret.IsFunction() {
		return m.r.ResolvePromise(at0f(st, ffPromise), js.Value{})
	}
	if ret, err = it.Get("return"); err != nil {
		return err
	}
	res, err := ret.Call(it)
	if err != nil {
		return err
	}
	st.SetInternalFieldNumber(ffStep, closeReturn)
	return m.iterAwait(st, res, m.f.closeOK, m.f.closeErr)
}

func (m *readableMod) fromCloseNext(st, v js.Value) error {
	step, _ := st.GetInternalFieldNumber(ffStep)
	switch int(step) {
	case closeThrow:
		value, done, err := m.fromResult(v, "(intermediate value)")
		if err != nil {
			return err
		}
		st.SetInternalFieldNumber(ffDone, boolNumber(done))
		st.SetInternalFieldNumber(ffStep, closeThrowValue)
		return m.iterAwait(st, value, m.f.closeOK, m.f.closeErr)
	case closeThrowValue:
		if d, _ := st.GetInternalFieldNumber(ffDone); d != 0 {
			return m.r.ResolvePromise(at0f(st, ffPromise), js.Value{})
		}
		return m.fromCloseReturn(st)
	case closeReturn:
		if err := m.fromCheck(v, "(intermediate value)"); err != nil {
			return err
		}
		value, err := v.Get("value")
		if err != nil {
			return err
		}
		st.SetInternalFieldNumber(ffStep, closeReturnValue)
		return m.iterAwait(st, value, m.f.closeOK, m.f.closeErr)
	}
	return m.r.ResolvePromise(at0f(st, ffPromise), js.Value{})
}

// from is from(Readable, iterable, opts).
func (m *readableMod) from(ctor, iterable, opts js.Value) (js.Value, error) {
	r := m.r
	isBuffer := false
	if iterable.IsObject() {
		var err error
		if isBuffer, err = r.InstanceOf(iterable, m.buffer); err != nil {
			return js.Value{}, err
		}
	}
	if iterable.IsString() || isBuffer {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := o.DefineDataProperty("objectMode", r.Bool(true), true, true, true); err != nil {
			return js.Value{}, err
		}
		if err := goutil.CopyDataProperties(o, opts); err != nil {
			return js.Value{}, err
		}
		data, err := r.NewArray(iterable)
		if err != nil {
			return js.Value{}, err
		}
		read, err := m.f.readValue.New(data)
		if err != nil {
			return js.Value{}, err
		}
		if err := o.DefineDataProperty("read", read, true, true, true); err != nil {
			return js.Value{}, err
		}
		return r.New(ctor, o)
	}

	var iterator js.Value
	var flags int
	found := false
	if !iterable.IsNullish() {
		for _, s := range []struct {
			sym   js.Value
			flags int
			text  string
		}{{m.f.symAsync, flAsync, "iterable[SymbolAsyncIterator]"}, {m.f.symSync, 0, "iterable[SymbolIterator]"}} {
			method, err := iterable.GetKey(s.sym)
			if err != nil {
				return js.Value{}, err
			}
			if !method.ToBoolean() {
				continue
			}
			if !method.IsFunction() {
				return js.Value{}, r.ThrowTypeError("%s is not a function", s.text)
			}
			if iterator, err = method.Call(iterable); err != nil {
				return js.Value{}, err
			}
			flags, found = s.flags, true
			break
		}
	}
	if !found {
		return js.Value{}, errors.ArgType(r, "iterable", []string{"Iterable"}, iterable)
	}

	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := o.DefineDataProperty("objectMode", r.Bool(true), true, true, true); err != nil {
		return js.Value{}, err
	}
	if err := o.DefineDataProperty("highWaterMark", m.num(1), true, true, true); err != nil {
		return js.Value{}, err
	}
	if err := goutil.CopyDataProperties(o, opts); err != nil {
		return js.Value{}, err
	}
	readable, err := r.New(ctor, o)
	if err != nil {
		return js.Value{}, err
	}
	st, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := st.SetInternalFieldCount(ffCount); err != nil {
		return js.Value{}, err
	}
	if err := st.SetInternalField(ffReadable, readable); err != nil {
		return js.Value{}, err
	}
	if err := st.SetInternalField(ffIterator, iterator); err != nil {
		return js.Value{}, err
	}
	st.SetInternalFieldNumber(ffFlags, float64(flags))
	read, err := m.f.read.New(st)
	if err != nil {
		return js.Value{}, err
	}
	if err := readable.Set("_read", read); err != nil {
		return js.Value{}, err
	}
	destroy, err := m.f.destroy.New(st)
	if err != nil {
		return js.Value{}, err
	}
	return readable, readable.Set("_destroy", destroy)
}

func (m *readableMod) fromTemplates() error {
	r := m.r
	f := &fromMod{}
	m.f = f
	var err error
	for _, t := range []struct {
		dst    **js.FunctionTemplate
		name   string
		length int
		fn     js.Func
	}{
		{&f.read, "", 0, m.fromRead},
		{&f.destroy, "", 2, m.fromDestroyFn},
		{&f.readValue, "read", 0, func(c js.FunctionCall) (js.Value, error) {
			self := c.This
			push, err := self.Get("push")
			if err != nil {
				return js.Value{}, err
			}
			chunk, err := c.Data.GetIndex(0)
			if err != nil {
				return js.Value{}, err
			}
			if _, err := push.Call(self, chunk); err != nil {
				return js.Value{}, err
			}
			_, err = push.Call(self, m.u.null())
			return js.Value{}, err
		}},
		{&f.thenOK, "", 0, func(c js.FunctionCall) (js.Value, error) {
			cb, e := at0(c.Data, 0), at0(c.Data, 1)
			return js.Value{}, m.u.nextTick(cb, e)
		}},
		{&f.thenErr, "", 1, func(c js.FunctionCall) (js.Value, error) {
			cb, e := at0(c.Data, 0), at0(c.Data, 1)
			if reason := c.Argument(0); reason.ToBoolean() {
				e = reason
			}
			return js.Value{}, m.u.nextTick(cb, e)
		}},
	} {
		if *t.dst, err = r.NewFunctionTemplate(t.name, t.length, t.fn); err != nil {
			return err
		}
	}
	reaction := func(dst *js.Value, fn func(st, v js.Value) error) error {
		v, err := r.NewLentMethod("", 0, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, fn(c.Argument(0), c.Argument(1))
		})
		if err != nil {
			return err
		}
		*dst = v.Keep()
		return nil
	}
	for _, x := range []struct {
		dst *js.Value
		fn  func(st, v js.Value) error
	}{
		{&f.nextOK, func(st, res js.Value) error {
			return m.fromAfter(st, func() (bool, error) {
				value, done, err := m.fromResult(res, "(intermediate value)")
				if err != nil {
					return false, err
				}
				if done {
					return false, m.fromPushEnd(st)
				}
				return m.fromPush(st, value)
			}, m.fromNextAsync)
		}},
		{&f.mixedOK, func(st, res js.Value) error {
			return m.fromAfter(st, func() (bool, error) { return m.fromPush(st, res) }, m.fromNextMixed)
		}},
		{&f.closeOK, func(st, v js.Value) error {
			return m.fromCloseStep(st, func() error { return m.fromCloseNext(st, v) })
		}},
	} {
		if err := reaction(x.dst, x.fn); err != nil {
			return err
		}
	}
	for _, x := range []struct {
		dst *js.Value
		fn  func(st, e js.Value) error
	}{
		{&f.nextErr, m.fromDestroy},
		{&f.mixedErr, m.fromDestroy},
		{&f.closeErr, func(st, e js.Value) error { return m.r.RejectPromise(at0f(st, ffPromise), e) }},
	} {
		if err := reaction(x.dst, x.fn); err != nil {
			return err
		}
	}
	if f.symAsync, err = r.Symbol("asyncIterator"); err != nil {
		return err
	}
	f.symAsync = f.symAsync.Keep()
	if f.symSync, err = r.Symbol("iterator"); err != nil {
		return err
	}
	f.symSync = f.symSync.Keep()
	errs, err := builtin.Require(r, "internal/errors")
	if err != nil {
		return err
	}
	codes, err := errs.Get("codes")
	if err != nil {
		return err
	}
	if f.errNullValues, err = codes.Get("ERR_STREAM_NULL_VALUES"); err != nil {
		return err
	}
	f.errNullValues = f.errNullValues.Keep()
	return nil
}

func boolNumber(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func loadFrom(r *js.Runtime, module js.Value) error {
	m, err := readableOf(r)
	if err != nil {
		return err
	}
	from, err := r.NewScopedMethod("from", 3, func(c js.FunctionCall) (js.Value, error) {
		return m.from(c.Argument(0), c.Argument(1), c.Argument(2))
	})
	if err != nil {
		return err
	}
	return module.Set("exports", from)
}

func init() { builtin.RegisterInternal("internal/streams/from", loadFrom) }
