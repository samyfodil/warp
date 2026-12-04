package stream

import (
	"strconv"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// composeMod is node's lib/internal/streams/compose.js and duplexify.js. compose and _duplexify
// wrap a Duplex around streams through closures sharing a state object (pd*); a web end's _write,
// _final and _read are async functions, machines of agen.go (wa*), as are the async generator
// duplexify hands a function body (sg*) and the async function a promise body's final waits in.
type composeMod struct {
	r  *js.Runtime
	u  *utils
	a  *asyncMachines
	d  *destroyMod
	dm *duplexMod
	pl *pipelineMod

	eos, abortError, abortController, isBlob, errArgType, errReturnValue js.Value
	compose, duplexify, duplexifyCtor, nop                               js.Value

	onfinished, write, final, drained, finished, readable, ended, read, destroy *js.FunctionTemplate
	eosWritable, eosReadable, webWrite, webFinal, webRead                       *js.FunctionTemplate
	sgWrite, sgFinal, sgDestroy, thenOK, thenErr, thenFinal, finalWait          *js.FunctionTemplate
	bodyOK, noRead                                                              *js.FunctionTemplate

	kWebWrite, kWebFinal, kWebRead, kSource, kFinalWait int
}

// A compose's or a _duplexify's state.
const (
	pdD      = iota
	pdHead   // compose's head; _duplexify's writable
	pdTail   // compose's tail; _duplexify's readable
	pdWriter // a web head's writer
	pdReader // a web tail's reader
	pdOndrain
	pdOnfinish
	pdOnreadable
	pdOnclose // undefined at first, then onfinished's null or _destroy's callback
	pdFlags
	pdCount
)

const (
	pdfReadable = 1 << iota
	pdfWritable
	pdfCompose
)

// A web end's async _write, _final and _read.
const (
	waState = mFields + iota
	waChunk
	waCallback
	waFieldsEnd
)

// The async generator duplexify gives a function body, and the closures write, final and destroy
// that feed it: resolve is the promise they resolve, the one the loop awaits.
const (
	sgPromise = mFields + iota // null once the loop took it
	sgResolve                  // null once write or final resolved it
	sgSignal
	sgAC
	sgFieldsEnd
)

// The async function a promise body's final waits in.
const (
	fwPromise = mFields + iota
	fwCallback
	fwFieldsEnd
)

// A then path's state: the Duplexify, the promise then returned, the generator.
const (
	tpD = iota
	tpPromise
	tpGen
	tpCount
)

const phAwaited = 1

type composeKey struct{}

func composeOf(r *js.Runtime) (*composeMod, error) {
	if m, ok := r.Data(composeKey{}).(*composeMod); ok {
		return m, nil
	}
	var m *composeMod
	err := r.Unscoped(func() (err error) {
		m, err = newCompose(r)
		return err
	})
	if err != nil {
		return nil, err
	}
	r.SetData(composeKey{}, m)
	return m, nil
}

func newCompose(r *js.Runtime) (*composeMod, error) {
	m := &composeMod{r: r}
	var err error
	if m.u, err = utilsOf(r); err != nil {
		return nil, err
	}
	if m.a, err = machinesOf(r); err != nil {
		return nil, err
	}
	if m.d, err = destroyOf(r); err != nil {
		return nil, err
	}
	if m.dm, err = duplexOf(r); err != nil {
		return nil, err
	}
	if m.pl, err = pipelineOf(r); err != nil {
		return nil, err
	}
	ie, err := builtin.Require(r, "internal/errors")
	if err != nil {
		return nil, err
	}
	codes, err := ie.Get("codes")
	if err != nil {
		return nil, err
	}
	for _, v := range []struct {
		dst      *js.Value
		from     js.Value
		id, name string
	}{
		{&m.abortError, ie, "", "AbortError"},
		{&m.errArgType, codes, "", "ERR_INVALID_ARG_TYPE"},
		{&m.errReturnValue, codes, "", "ERR_INVALID_RETURN_VALUE"},
		{&m.eos, js.Value{}, "internal/streams/end-of-stream", ""},
		{&m.abortController, js.Value{}, "internal/abort_controller", "AbortController"},
		{&m.isBlob, js.Value{}, "internal/blob", "isBlob"},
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
	for _, t := range []struct {
		dst    **js.FunctionTemplate
		name   string
		length int
		fn     func(c js.FunctionCall) error
	}{
		{&m.onfinished, "onfinished", 1, func(c js.FunctionCall) error { return m.onfinishedCall(c.Data, c.Argument(0)) }},
		{&m.write, "", 3, m.writeCall},
		{&m.final, "", 1, m.finalCall},
		{&m.drained, "", 0, func(c js.FunctionCall) error { return m.take(c.Data, pdOndrain) }},
		{&m.finished, "", 0, func(c js.FunctionCall) error { return m.take(c.Data, pdOnfinish) }},
		{&m.readable, "", 0, func(c js.FunctionCall) error { return m.take(c.Data, pdOnreadable) }},
		{&m.ended, "", 0, func(c js.FunctionCall) error {
			_, err := m.invoke(field0(c.Data, pdD), "push", m.u.null())
			return err
		}},
		{&m.read, "", 0, m.readCall},
		{&m.destroy, "", 2, m.destroyCall},
		{&m.eosWritable, "", 1, func(c js.FunctionCall) error { return m.eosSide(c.Data, pdfWritable, c.Argument(0)) }},
		{&m.eosReadable, "", 1, func(c js.FunctionCall) error { return m.eosSide(c.Data, pdfReadable, c.Argument(0)) }},
		{&m.sgWrite, "write", 3, func(c js.FunctionCall) error {
			return m.feed(c.Data, c.Argument(0), false, c.Argument(2))
		}},
		{&m.sgFinal, "final", 1, func(c js.FunctionCall) error { return m.feed(c.Data, js.Value{}, true, c.Argument(0)) }},
		{&m.sgDestroy, "destroy", 2, func(c js.FunctionCall) error {
			if _, err := m.invoke(field0(c.Data, sgAC), "abort"); err != nil {
				return err
			}
			_, err := c.Argument(1).Call(js.Value{}, c.Argument(0))
			return err
		}},
		{&m.thenOK, "", 1, func(c js.FunctionCall) error {
			if v := c.Argument(0); !v.IsNullish() {
				return m.throwNew(m.errReturnValue, m.u.name("nully"), m.u.name("body"), v)
			}
			return nil
		}},
		{&m.thenErr, "", 1, func(c js.FunctionCall) error { return m.d.destroyer(field0(c.Data, tpD), c.Argument(0)) }},
		{&m.thenFinal, "final", 1, m.thenFinalCall},
		{&m.bodyOK, "", 1, m.bodyOKCall},
		{&m.noRead, "read", 0, func(js.FunctionCall) error { return nil }},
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
	for _, t := range []struct {
		dst    **js.FunctionTemplate
		length int
		fn     js.Func
	}{
		{&m.webWrite, 3, m.webWriteCall},
		{&m.webFinal, 1, m.webFinalCall},
		{&m.webRead, 0, m.webReadCall},
		{&m.finalWait, 0, m.finalWaitCall},
	} {
		if *t.dst, err = r.NewFunctionTemplate("", t.length, t.fn); err != nil {
			return nil, err
		}
	}
	nop, err := r.NewScopedMethod("", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	if err != nil {
		return nil, err
	}
	m.nop = nop.Keep()
	m.kWebWrite = m.a.register(machineKind{step: m.webWriteStep})
	m.kWebFinal = m.a.register(machineKind{step: m.webFinalStep})
	m.kWebRead = m.a.register(machineKind{step: m.webReadStep})
	m.kFinalWait = m.a.register(machineKind{step: m.finalWaitStep})
	m.kSource = m.a.register(machineKind{step: m.sourceStep, resume: m.sourceResume})
	if err := m.duplexifyClass(); err != nil {
		return nil, err
	}
	compose, err := r.NewScopedMethod("compose", 0, m.composeCall)
	if err != nil {
		return nil, err
	}
	duplexify, err := r.NewScopedMethod("duplexify", 2, func(c js.FunctionCall) (js.Value, error) {
		return m.duplexifyOf(c.Argument(0), c.Argument(1))
	})
	if err != nil {
		return nil, err
	}
	m.compose, m.duplexify = compose.Keep(), duplexify.Keep()
	return m, nil
}

// duplexifyClass is class Duplexify extends Duplex, whose constructor ends what the options close
// as Duplex's does.
func (m *composeMod) duplexifyClass() error {
	r := m.r
	ctor, err := r.NewLentConstructor("Duplexify", func(c js.FunctionCall) (js.Value, error) {
		if c.NewTarget.IsUndefined() {
			return js.Value{}, r.ThrowTypeError("Class constructor Duplexify cannot be invoked without 'new'")
		}
		return js.Value{}, m.duplexifyInit(c.This, c.Argument(0))
	})
	if err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(m.dm.proto); err != nil {
		return err
	}
	if err := ctor.SetPrototype(m.dm.ctor); err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("length", r.Number(1), false, false, true); err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("prototype", proto, false, false, false); err != nil {
		return err
	}
	m.duplexifyCtor = ctor.Keep()
	return nil
}

func (m *composeMod) duplexifyInit(this, options js.Value) error {
	if err := m.dm.init(this, options); err != nil {
		return err
	}
	for _, s := range []struct {
		opt, state string
		props      []string
	}{
		{"readable", "_readableState", []string{"readable", "ended", "endEmitted"}},
		{"writable", "_writableState", []string{"writable", "ending", "ended", "finished"}},
	} {
		v, err := options.Get(s.opt)
		if err != nil {
			return err
		}
		if !v.IsBool() || v.ToBoolean() {
			continue
		}
		st, err := this.Get(s.state)
		if err != nil {
			return err
		}
		for i, p := range s.props {
			if err := st.Set(p, m.r.Bool(i > 0)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *composeMod) invoke(o js.Value, method string, args ...js.Value) (js.Value, error) {
	f, err := o.Get(method)
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(o, args...)
}

// is runs a utils predicate, returning the exception a property read in it threw.
func (m *composeMod) is(f func() bool) (bool, error) {
	u := m.u
	u.err = nil
	v := f()
	err := u.err
	u.err = nil
	return v, err
}

func (m *composeMod) throwNew(ctor js.Value, args ...js.Value) error {
	e, err := m.r.New(ctor, args...)
	if err != nil {
		return err
	}
	return m.r.Throw(e)
}

// object is an object literal of name, value pairs.
func (m *composeMod) object(kv ...any) (js.Value, error) {
	o, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for i := 0; i < len(kv); i += 2 {
		if err := o.DefineDataProperty(kv[i].(string), kv[i+1].(js.Value), true, true, true); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

func (m *composeMod) state(n int) (js.Value, error) {
	st, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	return st, st.SetInternalFieldCount(n)
}

// compose

func (m *composeMod) composeCall(c js.FunctionCall) (js.Value, error) {
	r, u := m.r, m.u
	streams := append([]js.Value(nil), c.Arguments...)
	n := len(streams)
	if n == 0 {
		return js.Value{}, errors.MissingArgs(r, "streams")
	}
	if n == 1 {
		return m.invoke(m.dm.ctor, "from", streams[0])
	}
	org := append([]js.Value(nil), streams...)
	for _, i := range []int{0, n - 1} {
		if streams[i].IsFunction() {
			s, err := m.invoke(m.dm.ctor, "from", streams[i])
			if err != nil {
				return js.Value{}, err
			}
			streams[i] = s
		}
	}
	for i, s := range streams {
		ok, err := m.is(func() bool { return u.isNode(s) || u.isWebStream(s) })
		if err != nil {
			return js.Value{}, err
		}
		if !ok {
			continue
		}
		if i < n-1 {
			ok, err := m.is(func() bool {
				return u.isReadable(s).ToBoolean() || u.isReadableStream(s) || u.isTransformStream(s)
			})
			if err != nil {
				return js.Value{}, err
			}
			if !ok {
				return js.Value{}, errors.ArgValue(r, "streams["+strconv.Itoa(i)+"]", org[i], "must be readable")
			}
		}
		if i > 0 {
			ok, err := m.is(func() bool {
				return u.isWritable(s).ToBoolean() || u.isWritableStream(s) || u.isTransformStream(s)
			})
			if err != nil {
				return js.Value{}, err
			}
			if !ok {
				return js.Value{}, errors.ArgValue(r, "streams["+strconv.Itoa(i)+"]", org[i], "must be writable")
			}
		}
	}

	st, err := m.state(pdCount)
	if err != nil {
		return js.Value{}, err
	}
	onfinished, err := m.onfinished.New(st)
	if err != nil {
		return js.Value{}, err
	}
	head := streams[0]
	tail, err := m.pl.impl(stages{args: streams}, onfinished, js.Value{}, true)
	if err != nil {
		return js.Value{}, err
	}
	writable, err := m.is(func() bool {
		return u.isWritable(head).ToBoolean() || u.isWritableStream(head) || u.isTransformStream(head)
	})
	if err != nil {
		return js.Value{}, err
	}
	readable, err := m.is(func() bool {
		return u.isReadable(tail).ToBoolean() || u.isReadableStream(tail) || u.isTransformStream(tail)
	})
	if err != nil {
		return js.Value{}, err
	}
	flags := pdfCompose
	if readable {
		flags |= pdfReadable
	}
	if writable {
		flags |= pdfWritable
	}
	wom, err := head.Get("writableObjectMode")
	if err != nil {
		return js.Value{}, err
	}
	rom, err := tail.Get("readableObjectMode")
	if err != nil {
		return js.Value{}, err
	}
	opts, err := m.object("writableObjectMode", r.Bool(wom.ToBoolean()), "readableObjectMode", r.Bool(rom.ToBoolean()),
		"writable", r.Bool(writable), "readable", r.Bool(readable))
	if err != nil {
		return js.Value{}, err
	}
	d, err := r.New(m.dm.ctor, opts)
	if err != nil {
		return js.Value{}, err
	}
	if err := setFields(st, field{pdD, d}, field{pdHead, head}, field{pdTail, tail}); err != nil {
		return js.Value{}, err
	}
	st.SetInternalFieldNumber(pdFlags, float64(flags))

	if writable {
		if err := m.composeHead(st, d, head); err != nil {
			return js.Value{}, err
		}
		toRead, err := m.webSide(tail, "readable")
		if err != nil {
			return js.Value{}, err
		}
		fin, err := m.finished.New(st)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := m.eos.Call(js.Value{}, toRead, fin); err != nil {
			return js.Value{}, err
		}
	}
	if readable {
		if err := m.composeTail(st, d, tail); err != nil {
			return js.Value{}, err
		}
	}
	return d, m.setMethods(st, d, "_destroy", m.destroy)
}

// webSide is a TransformStream's side, or s itself.
func (m *composeMod) webSide(s js.Value, side string) (js.Value, error) {
	ts, err := m.is(func() bool { return m.u.isTransformStream(s) })
	if err != nil || !ts {
		return s, err
	}
	return s.Get(side)
}

func (m *composeMod) setMethods(st, d js.Value, kv ...any) error {
	for i := 0; i < len(kv); i += 2 {
		f, err := kv[i+1].(*js.FunctionTemplate).New(st)
		if err != nil {
			return err
		}
		if err := d.Set(kv[i].(string), f); err != nil {
			return err
		}
	}
	return nil
}

// on is stream.on(event, a function of t over st).
func (m *composeMod) on(stream js.Value, event string, t *js.FunctionTemplate, st js.Value) error {
	f, err := t.New(st)
	if err != nil {
		return err
	}
	_, err = m.invoke(stream, "on", m.u.name(event), f)
	return err
}

func (m *composeMod) composeHead(st, d, head js.Value) error {
	u := m.u
	node, err := m.is(func() bool { return u.isNode(head) })
	if err != nil {
		return err
	}
	if node {
		if err := m.setMethods(st, d, "_write", m.write, "_final", m.final); err != nil {
			return err
		}
		return m.on(head, "drain", m.drained, st)
	}
	web, err := m.is(func() bool { return u.isWebStream(head) })
	if err != nil || !web {
		return err
	}
	w, err := m.webSide(head, "writable")
	if err != nil {
		return err
	}
	writer, err := m.invoke(w, "getWriter")
	if err != nil {
		return err
	}
	if err := st.SetInternalField(pdWriter, writer); err != nil {
		return err
	}
	return m.setMethods(st, d, "_write", m.webWrite, "_final", m.webFinal)
}

func (m *composeMod) composeTail(st, d, tail js.Value) error {
	u := m.u
	node, err := m.is(func() bool { return u.isNode(tail) })
	if err != nil {
		return err
	}
	if node {
		return m.nodeTail(st, d, tail)
	}
	web, err := m.is(func() bool { return u.isWebStream(tail) })
	if err != nil || !web {
		return err
	}
	rd, err := m.webSide(tail, "readable")
	if err != nil {
		return err
	}
	reader, err := m.invoke(rd, "getReader")
	if err != nil {
		return err
	}
	if err := st.SetInternalField(pdReader, reader); err != nil {
		return err
	}
	return m.setMethods(st, d, "_read", m.webRead)
}

// nodeTail reads d's data from a node stream: its 'readable' and 'end', and d's _read.
func (m *composeMod) nodeTail(st, d, tail js.Value) error {
	if err := m.on(tail, "readable", m.readable, st); err != nil {
		return err
	}
	if err := m.on(tail, "end", m.ended, st); err != nil {
		return err
	}
	return m.setMethods(st, d, "_read", m.read)
}

// onfinishedCall is the pipeline's callback in compose, and what _duplexify's streams' ends call.
func (m *composeMod) onfinishedCall(st, err js.Value) error {
	cb := field0(st, pdOnclose)
	if e := st.SetInternalField(pdOnclose, m.u.null()); e != nil {
		return e
	}
	d := field0(st, pdD)
	switch flags := flagsOf(st, pdFlags); {
	case cb.ToBoolean():
		_, e := cb.Call(js.Value{}, err)
		return e
	case err.ToBoolean():
		_, e := m.invoke(d, "destroy", err)
		return e
	case flags&pdfCompose != 0 && flags&(pdfReadable|pdfWritable) == 0:
		_, e := m.invoke(d, "destroy")
		return e
	}
	return nil
}

// writeCall is a node writable end's _write: on to it, the callback held for its 'drain' when it
// asks to wait.
func (m *composeMod) writeCall(c js.FunctionCall) error {
	st := c.Data
	ok, err := m.invoke(field0(st, pdHead), "write", c.Argument(0), c.Argument(1))
	if err != nil {
		return err
	}
	if ok.ToBoolean() {
		_, err := c.Argument(2).Call(js.Value{})
		return err
	}
	return st.SetInternalField(pdOndrain, c.Argument(2))
}

func (m *composeMod) finalCall(c js.FunctionCall) error {
	st := c.Data
	if _, err := m.invoke(field0(st, pdHead), "end"); err != nil {
		return err
	}
	return st.SetInternalField(pdOnfinish, c.Argument(0))
}

// take calls the callback held in field i once.
func (m *composeMod) take(st js.Value, i int) error {
	cb := field0(st, i)
	if !cb.ToBoolean() {
		return nil
	}
	if err := st.SetInternalField(i, m.u.null()); err != nil {
		return err
	}
	_, err := cb.Call(js.Value{})
	return err
}

// readCall is a node readable end's d._read: what it has is pushed on, until it has nothing, when
// its next 'readable' reads again.
func (m *composeMod) readCall(c js.FunctionCall) error {
	st := c.Data
	d, tail := field0(st, pdD), field0(st, pdTail)
	for {
		buf, err := m.invoke(tail, "read")
		if err != nil {
			return err
		}
		if buf.IsNull() {
			read, err := d.Get("_read")
			if err != nil {
				return err
			}
			return st.SetInternalField(pdOnreadable, read)
		}
		more, err := m.invoke(d, "push", buf)
		if err != nil || !more.ToBoolean() {
			return err
		}
	}
}

func (m *composeMod) destroyCall(c js.FunctionCall) error {
	st, err, callback := c.Data, c.Argument(0), c.Argument(1)
	onclose := field0(st, pdOnclose)
	if !err.ToBoolean() && !onclose.IsNull() {
		e, nerr := m.r.New(m.abortError)
		if nerr != nil {
			return nerr
		}
		err = e
	}
	null := m.u.null()
	if e := setFields(st, field{pdOnreadable, null}, field{pdOndrain, null}, field{pdOnfinish, null}); e != nil {
		return e
	}
	compose := flagsOf(st, pdFlags)&pdfCompose != 0
	if compose {
		tail := field0(st, pdTail)
		node, e := m.is(func() bool { return m.u.isNode(tail) })
		if e != nil {
			return e
		}
		if node {
			if e := m.d.destroyer(tail, err); e != nil {
				return e
			}
		}
		onclose = field0(st, pdOnclose)
	}
	if onclose.IsNull() {
		_, e := callback.Call(js.Value{}, err)
		return e
	}
	if e := st.SetInternalField(pdOnclose, callback); e != nil || compose {
		return e
	}
	if e := m.d.destroyer(field0(st, pdHead), err); e != nil {
		return e
	}
	return m.d.destroyer(field0(st, pdTail), err)
}

// The web ends' async functions.

func (m *composeMod) webAsync(kind int, c js.FunctionCall) (js.Value, js.Value, error) {
	st, err := m.a.async(kind, waFieldsEnd-mFields)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	return st, field0(st, mPromise), setFields(st, field{waState, c.Data})
}

// awaitReady awaits the writer's ready, the callback taking what that throws.
func (m *composeMod) awaitReady(st js.Value) error {
	ready, err := field0(field0(st, waState), pdWriter).Get("ready")
	if err != nil {
		return m.webCatchErr(st, err)
	}
	return m.a.await(st, ready, phAwaited)
}

// webCatch is a web _write's or _final's catch of e: the callback gets it.
func (m *composeMod) webCatch(st, e js.Value) error {
	if _, err := field0(st, waCallback).Call(js.Value{}, e); err != nil {
		return m.a.endErr(st, err)
	}
	return m.a.end(st, normal(js.Value{}))
}

// webCatchErr is webCatch of what err threw; an error that is no throw is Go's.
func (m *composeMod) webCatchErr(st js.Value, err error) error {
	c, err := thrown(err)
	if err != nil {
		return err
	}
	return m.webCatch(st, c.v)
}

// writeAndForget is writer[method](...args).catch(() => {}).
func (m *composeMod) writeAndForget(writer js.Value, method string, args ...js.Value) error {
	p, err := m.invoke(writer, method, args...)
	if err != nil {
		return err
	}
	_, err = m.invoke(p, "catch", m.nop)
	return err
}

func (m *composeMod) webWriteCall(c js.FunctionCall) (js.Value, error) {
	st, p, err := m.webAsync(m.kWebWrite, c)
	if err != nil {
		return js.Value{}, err
	}
	if err := setFields(st, field{waChunk, c.Argument(0)}, field{waCallback, c.Argument(2)}); err != nil {
		return js.Value{}, err
	}
	return p, m.awaitReady(st)
}

func (m *composeMod) webWriteStep(st js.Value, _ int, ok bool, v js.Value) error {
	if !ok {
		return m.webCatch(st, v)
	}
	writer := field0(field0(st, waState), pdWriter)
	if err := m.writeAndForget(writer, "write", field0(st, waChunk)); err != nil {
		return m.webCatchErr(st, err)
	}
	if _, err := field0(st, waCallback).Call(js.Value{}); err != nil {
		return m.webCatchErr(st, err)
	}
	return m.a.end(st, normal(js.Value{}))
}

func (m *composeMod) webFinalCall(c js.FunctionCall) (js.Value, error) {
	st, p, err := m.webAsync(m.kWebFinal, c)
	if err != nil {
		return js.Value{}, err
	}
	if err := setFields(st, field{waCallback, c.Argument(0)}); err != nil {
		return js.Value{}, err
	}
	return p, m.awaitReady(st)
}

func (m *composeMod) webFinalStep(st js.Value, _ int, ok bool, v js.Value) error {
	if !ok {
		return m.webCatch(st, v)
	}
	pd := field0(st, waState)
	if err := m.writeAndForget(field0(pd, pdWriter), "close"); err != nil {
		return m.webCatchErr(st, err)
	}
	if err := pd.SetInternalField(pdOnfinish, field0(st, waCallback)); err != nil {
		return err
	}
	return m.a.end(st, normal(js.Value{}))
}

// webReadCall is a web tail's d._read: reads pushed on until d asks for no more or the stream is
// done; any throw ends it.
func (m *composeMod) webReadCall(c js.FunctionCall) (js.Value, error) {
	st, p, err := m.webAsync(m.kWebRead, c)
	if err != nil {
		return js.Value{}, err
	}
	return p, m.webReadNext(st)
}

func (m *composeMod) webReadNext(st js.Value) error {
	res, err := m.invoke(field0(field0(st, waState), pdReader), "read")
	if err != nil {
		return m.webReadDone(st, err)
	}
	return m.a.await(st, res, phAwaited)
}

// webReadDone is the loop's catch, which returns: an exception ends the function, anything else is
// Go's.
func (m *composeMod) webReadDone(st js.Value, err error) error {
	if _, err := thrown(err); err != nil {
		return err
	}
	return m.a.end(st, normal(js.Value{}))
}

func (m *composeMod) webReadStep(st js.Value, _ int, ok bool, res js.Value) error {
	if !ok {
		return m.a.end(st, normal(js.Value{}))
	}
	if res.IsNullish() {
		return m.webReadDone(st, m.r.ThrowTypeError("Cannot destructure '(intermediate value)' as it is %s.", res.String()))
	}
	value, err := res.Get("value")
	if err != nil {
		return m.webReadDone(st, err)
	}
	done, err := res.Get("done")
	if err != nil {
		return m.webReadDone(st, err)
	}
	d := field0(field0(st, waState), pdD)
	more, err := m.invoke(d, "push", value)
	if err != nil {
		return m.webReadDone(st, err)
	}
	if !more.ToBoolean() {
		return m.a.end(st, normal(js.Value{}))
	}
	if done.ToBoolean() {
		if _, err := m.invoke(d, "push", m.u.null()); err != nil {
			return m.webReadDone(st, err)
		}
		return m.a.end(st, normal(js.Value{}))
	}
	return m.webReadNext(st)
}

// duplexify

var duplexifyBodies = []string{"Blob", "ReadableStream", "WritableStream", "Stream", "Iterable", "AsyncIterable",
	"Function", "{ readable, writable } pair", "Promise"}

func (m *composeMod) duplexifyOf(body, name js.Value) (js.Value, error) {
	u := m.u
	for _, k := range []struct {
		test func() bool
		r, w bool
	}{
		{func() bool { return u.isDuplexNodeStream(body) }, true, true},
		{func() bool { return u.isReadableNodeStream(body, false) }, true, false},
		{func() bool { return u.isWritableNodeStream(body) }, false, true},
		{func() bool { return u.isNode(body) }, false, false},
	} {
		ok, err := m.is(k.test)
		if err != nil {
			return js.Value{}, err
		}
		if !ok {
			continue
		}
		switch {
		case k.r && k.w:
			return body, nil
		case k.r:
			return m.pair(body, js.Value{})
		case k.w:
			return m.pair(js.Value{}, body)
		}
		return m.pair(m.r.Bool(false), m.r.Bool(false))
	}
	for _, k := range []struct {
		test func() bool
		ctor js.Value
		r    bool
	}{
		{func() bool { return u.isReadableStream(body) }, m.dm.rm.ctor, true},
		{func() bool { return u.isWritableStream(body) }, m.dm.wm.ctor, false},
	} {
		ok, err := m.is(k.test)
		if err != nil {
			return js.Value{}, err
		}
		if !ok {
			continue
		}
		s, err := m.invoke(k.ctor, "fromWeb", body)
		if err != nil {
			return js.Value{}, err
		}
		if k.r {
			return m.pair(s, js.Value{})
		}
		return m.pair(js.Value{}, s)
	}
	if body.IsFunction() {
		return m.fromFunction(body, name)
	}
	blob, err := m.isBlob.Call(js.Value{}, body)
	if err != nil {
		return js.Value{}, err
	}
	if blob.ToBoolean() {
		ab, err := m.invoke(body, "arrayBuffer")
		if err != nil {
			return js.Value{}, err
		}
		return m.duplexifyOf(ab, js.Value{})
	}
	if ok, err := m.iterable(body); err != nil || ok {
		if err != nil {
			return js.Value{}, err
		}
		opts, err := m.object("objectMode", m.r.Bool(true), "writable", m.r.Bool(false))
		if err != nil {
			return js.Value{}, err
		}
		return m.dm.rm.from(m.duplexifyCtor, body, opts)
	}
	if web, err := m.webPair(body); err != nil || web {
		if err != nil {
			return js.Value{}, err
		}
		return m.invoke(m.duplexifyCtor, "fromWeb", body)
	}
	if obj, err := m.objectPair(body); err != nil || obj {
		if err != nil {
			return js.Value{}, err
		}
		readable, err := m.pairSide(body, "readable", func(v js.Value) bool { return u.isReadableNodeStream(v, false) })
		if err != nil {
			return js.Value{}, err
		}
		writable, err := m.pairSide(body, "writable", u.isWritableNodeStream)
		if err != nil {
			return js.Value{}, err
		}
		return m.pair(readable, writable)
	}
	then, err := body.Get("then")
	if err != nil {
		return js.Value{}, err
	}
	if then.IsFunction() {
		return m.fromPromise(body, then)
	}
	expected, err := m.strings(duplexifyBodies)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.throwNew(m.errArgType, name, expected, body)
}

func (m *composeMod) strings(ss []string) (js.Value, error) {
	vs := make([]js.Value, len(ss))
	for i, s := range ss {
		vs[i] = m.u.name(s)
	}
	return m.r.NewArray(vs...)
}

func (m *composeMod) iterable(v js.Value) (bool, error) {
	m.u.err = nil
	ok, err := m.u.isIterable(v, js.Value{})
	m.u.err = nil
	return ok, err
}

// webPair is isReadableStream(body?.readable) && isWritableStream(body?.writable).
func (m *composeMod) webPair(body js.Value) (bool, error) {
	u := m.u
	for _, s := range []struct {
		name string
		test func(js.Value) bool
	}{{"readable", u.isReadableStream}, {"writable", u.isWritableStream}} {
		v, err := body.Get(s.name)
		if err != nil {
			return false, err
		}
		if ok, err := m.is(func() bool { return s.test(v) }); err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// objectPair is typeof body?.writable === 'object' || typeof body?.readable === 'object'.
func (m *composeMod) objectPair(body js.Value) (bool, error) {
	for _, name := range []string{"writable", "readable"} {
		v, err := body.Get(name)
		if err != nil {
			return false, err
		}
		if isObjectType(v) {
			return true, nil
		}
	}
	return false, nil
}

// pairSide is body?.[name] ? isNodeSide(body?.[name]) ? body?.[name] : duplexify(body[name]) :
// undefined, each read its own.
func (m *composeMod) pairSide(body js.Value, name string, isNodeSide func(js.Value) bool) (js.Value, error) {
	v, err := body.Get(name)
	if err != nil || !v.ToBoolean() {
		return js.Value{}, err
	}
	if v, err = body.Get(name); err != nil {
		return js.Value{}, err
	}
	node, err := m.is(func() bool { return isNodeSide(v) })
	if err != nil {
		return js.Value{}, err
	}
	if v, err = body.Get(name); err != nil || node {
		return v, err
	}
	return m.duplexifyOf(v, js.Value{})
}

// fromFunction is duplexify of a function: it gets an async generator of what is written, and what
// it returns is the stream, an iterable it reads from, or a promise the end waits for.
func (m *composeMod) fromFunction(body, name js.Value) (js.Value, error) {
	r := m.r
	g, value, err := m.fromAsyncGen(body)
	if err != nil {
		return js.Value{}, err
	}
	if ok, err := m.is(func() bool { return m.u.isDuplexNodeStream(value) }); err != nil || ok {
		return value, err
	}
	fns := make([]js.Value, 3)
	for i, t := range []*js.FunctionTemplate{m.sgWrite, m.sgFinal, m.sgDestroy} {
		if fns[i], err = t.New(g); err != nil {
			return js.Value{}, err
		}
	}
	if ok, err := m.iterable(value); err != nil || ok {
		if err != nil {
			return js.Value{}, err
		}
		opts, err := m.object("objectMode", r.Bool(true), "write", fns[0], "final", fns[1], "destroy", fns[2])
		if err != nil {
			return js.Value{}, err
		}
		return m.dm.rm.from(m.duplexifyCtor, value, opts)
	}
	then, err := value.Get("then")
	if err != nil {
		return js.Value{}, err
	}
	if !then.IsFunction() {
		return js.Value{}, m.throwNew(m.errReturnValue, m.u.name("Iterable, AsyncIterable or AsyncFunction"), name, value)
	}
	tp, err := m.state(tpCount)
	if err != nil {
		return js.Value{}, err
	}
	if err := tp.SetInternalField(tpGen, g); err != nil {
		return js.Value{}, err
	}
	ok, err := m.thenOK.New(tp)
	if err != nil {
		return js.Value{}, err
	}
	fail, err := m.thenErr.New(tp)
	if err != nil {
		return js.Value{}, err
	}
	promise, err := then.Call(value, ok, fail)
	if err != nil {
		return js.Value{}, err
	}
	if err := tp.SetInternalField(tpPromise, promise); err != nil {
		return js.Value{}, err
	}
	final, err := m.thenFinal.New(tp)
	if err != nil {
		return js.Value{}, err
	}
	opts, err := m.object("objectMode", r.Bool(true), "readable", r.Bool(false), "write", fns[0], "final", final,
		"destroy", fns[2])
	if err != nil {
		return js.Value{}, err
	}
	d, err := r.New(m.duplexifyCtor, opts)
	if err != nil {
		return js.Value{}, err
	}
	return d, tp.SetInternalField(tpD, d)
}

// thenFinalCall is a promise-returning body's final(cb): the generator ends, and once its consumer
// takes that, an async function waits for the body's promise and calls cb on the next tick.
func (m *composeMod) thenFinalCall(c js.FunctionCall) error {
	tp := c.Data
	hold, err := m.state(fwFieldsEnd)
	if err != nil {
		return err
	}
	if err := setFields(hold, field{fwPromise, field0(tp, tpPromise)}, field{fwCallback, c.Argument(0)}); err != nil {
		return err
	}
	wait, err := m.finalWait.New(hold)
	if err != nil {
		return err
	}
	return m.feed(field0(tp, tpGen), js.Value{}, true, wait)
}

func (m *composeMod) finalWaitCall(c js.FunctionCall) (js.Value, error) {
	st, err := m.a.async(m.kFinalWait, fwFieldsEnd-mFields)
	if err != nil {
		return js.Value{}, err
	}
	if err := setFields(st, field{fwPromise, field0(c.Data, fwPromise)}, field{fwCallback, field0(c.Data, fwCallback)}); err != nil {
		return js.Value{}, err
	}
	return field0(st, mPromise), m.a.await(st, field0(st, fwPromise), phAwaited)
}

func (m *composeMod) finalWaitStep(st js.Value, _ int, ok bool, v js.Value) error {
	cb := field0(st, fwCallback)
	arg := m.u.null()
	if !ok {
		arg = v
	}
	err := m.u.nextTick(cb, arg)
	if err != nil && ok {
		c, gerr := thrown(err)
		if gerr != nil {
			return gerr
		}
		err = m.u.nextTick(cb, c.v)
	}
	if err != nil {
		return m.a.endErr(st, err)
	}
	return m.a.end(st, normal(js.Value{}))
}

// fromPromise is duplexify of a thenable: a readable Duplexify of the value it fulfills with.
func (m *composeMod) fromPromise(body, then js.Value) (js.Value, error) {
	r := m.r
	tp, err := m.state(tpCount)
	if err != nil {
		return js.Value{}, err
	}
	ok, err := m.bodyOK.New(tp)
	if err != nil {
		return js.Value{}, err
	}
	fail, err := m.thenErr.New(tp)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := then.Call(body, ok, fail); err != nil {
		return js.Value{}, err
	}
	read, err := m.noRead.New(tp)
	if err != nil {
		return js.Value{}, err
	}
	opts, err := m.object("objectMode", r.Bool(true), "writable", r.Bool(false), "read", read)
	if err != nil {
		return js.Value{}, err
	}
	d, err := r.New(m.duplexifyCtor, opts)
	if err != nil {
		return js.Value{}, err
	}
	return d, tp.SetInternalField(tpD, d)
}

func (m *composeMod) bodyOKCall(c js.FunctionCall) error {
	d, val := field0(c.Data, tpD), c.Argument(0)
	if d.IsUndefined() {
		return m.r.ThrowTypeError("Cannot read properties of undefined (reading 'push')")
	}
	if !val.IsNullish() {
		if _, err := m.invoke(d, "push", val); err != nil {
			return err
		}
	}
	_, err := m.invoke(d, "push", m.u.null())
	return err
}

// fromAsyncGen calls fn with an async generator of the chunks write gives and its signal, which
// destroy aborts; the generator g holds what write, final and destroy share.
func (m *composeMod) fromAsyncGen(fn js.Value) (g, value js.Value, err error) {
	r := m.r
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	ac, err := r.New(m.abortController)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	signal, err := ac.Get("signal")
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	if g, err = m.a.generator(m.kSource, sgFieldsEnd-mFields); err != nil {
		return js.Value{}, js.Value{}, err
	}
	if err := setFields(g, field{sgPromise, p}, field{sgResolve, p}, field{sgSignal, signal}, field{sgAC, ac}); err != nil {
		return js.Value{}, js.Value{}, err
	}
	opts, err := m.object("signal", signal)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	value, err = fn.Call(js.Value{}, g, opts)
	return g, value, err
}

// feed is write's and final's _resolve({ chunk, done, cb }).
func (m *composeMod) feed(g, chunk js.Value, done bool, cb js.Value) error {
	p := field0(g, sgResolve)
	if !p.IsObject() {
		return m.r.ThrowTypeError("_resolve is not a function")
	}
	if err := g.SetInternalField(sgResolve, m.u.null()); err != nil {
		return err
	}
	var o js.Value
	var err error
	if done {
		o, err = m.object("done", m.r.Bool(true), "cb", cb)
	} else {
		o, err = m.object("chunk", chunk, "done", m.r.Bool(false), "cb", cb)
	}
	if err != nil {
		return err
	}
	return m.r.ResolvePromise(p, o)
}

// sourceResume runs the generator's loop: from its start, or on from its yield.
func (m *composeMod) sourceResume(g js.Value, c completion) error {
	if intField(g, mPhase) != 0 && c.kind != compNormal {
		return m.a.finish(g, c)
	}
	p := field0(g, sgPromise)
	if err := g.SetInternalField(sgPromise, m.u.null()); err != nil {
		return err
	}
	return m.a.await(g, p, phAwaited)
}

func (m *composeMod) sourceStep(g js.Value, _ int, ok bool, v js.Value) error {
	if !ok {
		return m.a.finish(g, throwing(v))
	}
	c, yield, err := m.sourceGot(g, v)
	if err != nil {
		return m.a.finishErr(g, err)
	}
	if !yield {
		return m.a.finish(g, c)
	}
	return m.a.yield(g, c.v)
}

// sourceGot is the loop's body once the promise gave { chunk, done, cb }: the chunk to yield, or
// how the generator ends.
func (m *composeMod) sourceGot(g, v js.Value) (completion, bool, error) {
	r := m.r
	if v.IsNullish() {
		return completion{}, false, r.ThrowTypeError("Cannot destructure '(intermediate value)' as it is %s.", v.String())
	}
	var got [3]js.Value
	for i, k := range []string{"chunk", "done", "cb"} {
		x, err := v.Get(k)
		if err != nil {
			return completion{}, false, err
		}
		got[i] = x
	}
	if err := m.u.nextTick(got[2]); err != nil {
		return completion{}, false, err
	}
	if got[1].ToBoolean() {
		return normal(js.Value{}), false, nil
	}
	signal := field0(g, sgSignal)
	aborted, err := signal.Get("aborted")
	if err != nil {
		return completion{}, false, err
	}
	if aborted.ToBoolean() {
		reason, err := signal.Get("reason")
		if err != nil {
			return completion{}, false, err
		}
		opts, err := m.object("cause", reason)
		if err != nil {
			return completion{}, false, err
		}
		e, err := r.New(m.abortError, js.Value{}, opts)
		if err != nil {
			return completion{}, false, err
		}
		return throwing(e), false, nil
	}
	p, err := r.NewPendingPromise()
	if err != nil {
		return completion{}, false, err
	}
	if err := setFields(g, field{sgPromise, p}, field{sgResolve, p}); err != nil {
		return completion{}, false, err
	}
	return normal(got[0]), true, nil
}

// _duplexify

// pair is _duplexify({ readable: rs, writable: w }): a Duplexify over a node readable, a node
// writable, or both.
func (m *composeMod) pair(rs, w js.Value) (js.Value, error) {
	r, u := m.r, m.u
	if rs.ToBoolean() {
		read, err := rs.Get("read")
		if err != nil {
			return js.Value{}, err
		}
		if !read.IsFunction() {
			if rs, err = m.invoke(m.dm.rm.ctor, "wrap", rs); err != nil {
				return js.Value{}, err
			}
		}
	}
	readable, err := m.is(func() bool { return u.isReadable(rs).ToBoolean() })
	if err != nil {
		return js.Value{}, err
	}
	writable, err := m.is(func() bool { return u.isWritable(w).ToBoolean() })
	if err != nil {
		return js.Value{}, err
	}
	st, err := m.state(pdCount)
	if err != nil {
		return js.Value{}, err
	}
	flags := 0
	if readable {
		flags |= pdfReadable
	}
	if writable {
		flags |= pdfWritable
	}
	st.SetInternalFieldNumber(pdFlags, float64(flags))
	rom, err := rs.Get("readableObjectMode")
	if err != nil {
		return js.Value{}, err
	}
	wom, err := w.Get("writableObjectMode")
	if err != nil {
		return js.Value{}, err
	}
	opts, err := m.object("readableObjectMode", r.Bool(rom.ToBoolean()), "writableObjectMode", r.Bool(wom.ToBoolean()),
		"readable", r.Bool(readable), "writable", r.Bool(writable))
	if err != nil {
		return js.Value{}, err
	}
	d, err := r.New(m.duplexifyCtor, opts)
	if err != nil {
		return js.Value{}, err
	}
	if err := setFields(st, field{pdD, d}, field{pdHead, w}, field{pdTail, rs}); err != nil {
		return js.Value{}, err
	}
	if writable {
		if err := m.eosOn(w, m.eosWritable, st); err != nil {
			return js.Value{}, err
		}
		if err := m.setMethods(st, d, "_write", m.write, "_final", m.final); err != nil {
			return js.Value{}, err
		}
		if err := m.on(w, "drain", m.drained, st); err != nil {
			return js.Value{}, err
		}
		if err := m.on(w, "finish", m.finished, st); err != nil {
			return js.Value{}, err
		}
	}
	if readable {
		if err := m.eosOn(rs, m.eosReadable, st); err != nil {
			return js.Value{}, err
		}
		if err := m.nodeTail(st, d, rs); err != nil {
			return js.Value{}, err
		}
	}
	return d, m.setMethods(st, d, "_destroy", m.destroy)
}

func (m *composeMod) eosOn(stream js.Value, t *js.FunctionTemplate, st js.Value) error {
	f, err := t.New(st)
	if err != nil {
		return err
	}
	_, err = m.eos.Call(js.Value{}, stream, f)
	return err
}

// eosSide is _duplexify's eos callback of its writable or readable: that side is done, an error
// destroys the readable, and onfinished runs.
func (m *composeMod) eosSide(st js.Value, side int, err js.Value) error {
	if e := setFlag(st, pdFlags, side, false); e != nil {
		return e
	}
	if err.ToBoolean() {
		if e := m.d.destroyer(field0(st, pdTail), err); e != nil {
			return e
		}
	}
	return m.onfinishedCall(st, err)
}

func loadCompose(r *js.Runtime, module js.Value) error {
	m, err := composeOf(r)
	if err != nil {
		return err
	}
	return module.Set("exports", m.compose)
}

func loadDuplexify(r *js.Runtime, module js.Value) error {
	m, err := composeOf(r)
	if err != nil {
		return err
	}
	return module.Set("exports", m.duplexify)
}

func init() {
	builtin.RegisterInternal("internal/streams/compose", loadCompose)
	builtin.RegisterInternal("internal/streams/duplexify", loadDuplexify)
}
