package stream

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// duplexMod is node's lib/internal/streams/duplex.js, transform.js and passthrough.js (docs/78):
// Duplex keeps a ReadableState and a WritableState made by the Go readable and writable, and
// Transform's write path reads both from their fields.
type duplexMod struct {
	r  *js.Runtime
	u  *utils
	d  *destroyMod
	rm *readableMod
	wm *writableMod

	ctor, proto, tctor, tproto, pctor, pproto js.Value
	kCallback, final, prefinish               js.Value
	passTransform                             js.Value

	constructDone, transformDone, flushDone *js.FunctionTemplate
	fr                                      transformFrames
}

func (m *duplexMod) str(s string) js.Value { return m.u.name(s) }

// isInstance is o's prototype chain reaching proto.
func isInstance(o, proto js.Value) (bool, error) {
	if !o.IsObject() {
		return false, nil
	}
	for p, err := o.Prototype(); ; p, err = p.Prototype() {
		if err != nil || !p.IsObject() {
			return false, err
		}
		if p.StrictEquals(proto) {
			return true, nil
		}
	}
}

func (m *duplexMod) construct(c js.FunctionCall) (js.Value, error) {
	this, options := c.This, c.Argument(0)
	if ok, err := isInstance(this, m.proto); err != nil {
		return js.Value{}, err
	} else if !ok {
		return m.r.New(m.ctor, options)
	}
	return js.Value{}, m.init(this, options)
}

// init is Duplex.call(this, options).
func (m *duplexMod) init(this, options js.Value) error {
	r := m.r
	if err := m.u.presetEvents(this, m.u.k.duplexEvents); err != nil {
		return err
	}
	rst, err := r.NewObjectWithPrototype(m.rm.stateProto)
	if err != nil {
		return err
	}
	if err := m.rm.initState(rst, options, r.Bool(true)); err != nil {
		return err
	}
	if err := this.SetProp(m.u.k.readableState, rst); err != nil {
		return err
	}
	wst, err := r.NewObjectWithPrototype(m.wm.stateProto)
	if err != nil {
		return err
	}
	if err := m.wm.initState(wst, options, this, r.Bool(true)); err != nil {
		return err
	}
	if err := this.SetProp(m.u.k.writableState, wst); err != nil {
		return err
	}
	allowHalfOpen := true
	if options.ToBoolean() {
		get := func(name string) (js.Value, error) { return options.Get(name) }
		aho, err := get("allowHalfOpen")
		if err != nil {
			return err
		}
		allowHalfOpen = !(aho.IsBool() && !aho.ToBoolean())
		if err := this.SetValue("allowHalfOpen", r.Bool(allowHalfOpen)); err != nil {
			return err
		}
		readable, err := get("readable")
		if err != nil {
			return err
		}
		if readable.IsBool() && !readable.ToBoolean() {
			if err := rst.Set("readable", r.Bool(false)); err != nil {
				return err
			}
			newRS(m.rm, rst).on(rEnded | rEndEmitted)
		}
		writable, err := get("writable")
		if err != nil {
			return err
		}
		if writable.IsBool() && !writable.ToBoolean() {
			v := newWS(m.wm, wst)
			v.setBits(v.bits()&^wWritable | wHasWritable | wEnding | wEnded | wFinished)
		}
		for _, o := range []struct{ opt, prop string }{
			{"read", "_read"}, {"write", "_write"}, {"writev", "_writev"}, {"destroy", "_destroy"},
			{"final", "_final"}, {"construct", "_construct"},
		} {
			f, err := get(o.opt)
			if err != nil {
				return err
			}
			if f.IsFunction() {
				if err := this.Set(o.prop, f); err != nil {
					return err
				}
			}
		}
		signal, err := get("signal")
		if err != nil {
			return err
		}
		if signal.ToBoolean() {
			if _, err := m.rm.addAbortSignal.Call(js.Value{}, signal, this); err != nil {
				return err
			}
		}
	} else if err := this.SetValue("allowHalfOpen", r.Bool(true)); err != nil {
		return err
	}
	if _, err := m.u.stream.call(m.rm.streamCtor, this, options); err != nil {
		return err
	}
	ctor, err := this.Get("_construct")
	if err != nil || ctor.IsNullish() {
		return err
	}
	done, err := m.constructDone.New(this)
	if err != nil {
		return err
	}
	return m.d.construct(this, done)
}

func (m *duplexMod) onConstructed(c js.FunctionCall) (js.Value, error) {
	stream := c.Data
	for _, name := range []string{"_readableState", "_writableState"} {
		st, err := stream.Get(name)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := m.wm.invokeKey(st, m.u.symbol("kOnConstructed"), stream); err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, nil
}

func (m *duplexMod) destroyedGet(c js.FunctionCall) (js.Value, error) {
	rst, err := c.This.GetProp(m.u.k.readableState)
	if err != nil {
		return js.Value{}, err
	}
	wst, err := c.This.GetProp(m.u.k.writableState)
	if err != nil || rst.IsUndefined() || wst.IsUndefined() {
		return m.r.Bool(false), err
	}
	rd, err := m.u.stateGet(rst, "destroyed")
	if err != nil || !rd.ToBoolean() {
		return rd, err
	}
	return m.u.stateGet(wst, "destroyed")
}

func (m *duplexMod) destroyedSet(c js.FunctionCall) (js.Value, error) {
	rst, err := c.This.GetProp(m.u.k.readableState)
	if err != nil || !rst.ToBoolean() {
		return js.Value{}, err
	}
	wst, err := c.This.GetProp(m.u.k.writableState)
	if err != nil || !wst.ToBoolean() {
		return js.Value{}, err
	}
	on := c.Argument(0).ToBoolean()
	for _, st := range []js.Value{rst, wst} {
		if b, ok := stateBits(st); ok {
			if on {
				b |= kDestroyed
			} else {
				b &^= kDestroyed
			}
			setStateBits(st, b)
		} else if err := st.Set("destroyed", c.Argument(0)); err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, nil
}

func (m *duplexMod) transformConstruct(c js.FunctionCall) (js.Value, error) {
	this := c.This
	if ok, err := isInstance(this, m.tproto); err != nil {
		return js.Value{}, err
	} else if !ok {
		return m.r.New(m.tctor, c.Argument(0))
	}
	return js.Value{}, m.transformInit(this, c.Argument(0))
}

// transformInit is Transform.call(this, options).
func (m *duplexMod) transformInit(this, options js.Value) error {
	r := m.r
	if options.ToBoolean() {
		hwm, err := m.rm.hwm.compute(func() (bool, error) {
			om, err := this.Get("objectMode")
			return om.ToBoolean(), err
		}, options, m.str("readableHighWaterMark"), true)
		if err != nil {
			return err
		}
		if hwm == 0 {
			o, err := r.NewObject()
			if err != nil {
				return err
			}
			if err := o.CopyDataProperties(options); err != nil {
				return err
			}
			whwm, err := options.Get("writableHighWaterMark")
			if err != nil {
				return err
			}
			if !whwm.ToBoolean() {
				whwm = r.Number(0)
			}
			for _, p := range []struct {
				name string
				v    js.Value
			}{{"highWaterMark", m.u.null()}, {"readableHighWaterMark", r.Number(0)}, {"writableHighWaterMark", whwm}} {
				if err := o.DefineDataProperty(p.name, p.v, true, true, true); err != nil {
					return err
				}
			}
			options = o
		}
	}
	if err := m.init(this, options); err != nil {
		return err
	}
	rst, err := this.GetProp(m.u.k.readableState)
	if err != nil {
		return err
	}
	if rst.InternalFieldCount() == rfCount {
		newRS(m.rm, rst).off(rSync)
	} else if err := rst.Set("sync", r.Bool(false)); err != nil {
		return err
	}
	if err := this.SetKey(m.kCallback, m.u.null()); err != nil {
		return err
	}
	if options.ToBoolean() {
		for _, o := range []struct{ opt, prop string }{{"transform", "_transform"}, {"flush", "_flush"}} {
			f, err := options.Get(o.opt)
			if err != nil {
				return err
			}
			if f.IsFunction() {
				if err := this.Set(o.prop, f); err != nil {
					return err
				}
			}
		}
	}
	_, err = m.rm.onFn.invoke(this, m.str("prefinish"), m.prefinish)
	return err
}

// finalFlush is transform.js's final: _flush, then push(null), then cb. asFinal is its running as
// _final, rather than from prefinish.
func (m *duplexMod) finalFlush(this, cb js.Value, asFinal bool) error {
	r, fr := m.r, &m.fr
	flushSite, pushSite, cbSite := fr.final, fr.finalPush, fr.finalCb
	if asFinal {
		flushSite, pushSite, cbSite = fr.asFinal, fr.asFinalPush, fr.asFinalCb
	}
	flush, err := this.Get("_flush")
	if err != nil {
		return err
	}
	if flush.IsFunction() {
		destroyed, err := this.Get("destroyed")
		if err != nil {
			return err
		}
		if !destroyed.ToBoolean() {
			data, err := r.NewArray(this, cb)
			if err != nil {
				return err
			}
			done, err := m.flushDone.New(data)
			if err != nil {
				return err
			}
			return r.InFrame(flushSite, this, func() error {
				_, err := flush.Call(this, done)
				return err
			})
		}
	}
	return r.InFrame(pushSite, this, func() error {
		if _, err := m.rm.pushFn.invoke(this, m.u.null()); err != nil {
			return err
		}
		if !cb.ToBoolean() {
			return nil
		}
		r.MoveFrame(cbSite)
		return m.wm.call(cb)
	})
}

func (m *duplexMod) flushed(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.r.InFrame(m.fr.flushedPushEnd, js.Value{}, func() error {
		return m.flushedIn(at0(c.Data, 0), at0(c.Data, 1), c.Argument(0), c.Argument(1))
	})
}

func (m *duplexMod) flushedIn(this, cb, er, data js.Value) error {
	r := m.r
	if er.ToBoolean() {
		if cb.ToBoolean() {
			r.MoveFrame(m.fr.flushedCb)
			return m.wm.call(cb, er)
		}
		r.MoveFrame(m.fr.flushedDestroy)
		_, err := m.wm.invoke(this, "destroy", er)
		return err
	}
	if !data.IsNullish() {
		r.MoveFrame(m.fr.flushedPushData)
		if _, err := m.rm.pushFn.invoke(this, data); err != nil {
			return err
		}
	}
	r.MoveFrame(m.fr.flushedPushEnd)
	if _, err := m.rm.pushFn.invoke(this, m.u.null()); err != nil {
		return err
	}
	if !cb.ToBoolean() {
		return nil
	}
	r.MoveFrame(m.fr.flushedDone)
	return m.wm.call(cb)
}

// transformWrite is Transform.prototype._write.
func (m *duplexMod) transformWrite(c js.FunctionCall) (js.Value, error) {
	r, this, chunk, callback := m.r, c.This, c.Argument(0), c.Argument(2)
	rst, err := this.GetProp(m.u.k.readableState)
	if err != nil {
		return js.Value{}, err
	}
	wst, err := this.GetProp(m.u.k.writableState)
	if err != nil {
		return js.Value{}, err
	}
	length, err := m.u.stateGet(rst, "length")
	if err != nil {
		return js.Value{}, err
	}
	transform, err := this.GetProp(m.u.k.uTransform)
	if err != nil {
		return js.Value{}, err
	}
	if transform.StrictEquals(m.passTransform) {
		return js.Value{}, r.InFrame(m.fr.transform, this, func() error {
			return r.InFrame(m.fr.pass, this, func() error {
				return m.afterTransform(this, callback, rst, wst, length, js.Value{}, chunk)
			})
		})
	}
	data, err := r.NewArray(this, callback, rst, wst, length)
	if err != nil {
		return js.Value{}, err
	}
	done, err := m.transformDone.New(data)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, r.InFrame(m.fr.transform, this, func() error {
		_, err := transform.Call(this, chunk, c.Argument(1), done)
		return err
	})
}

// transformed is the callback transformWrite hands _transform.
func (m *duplexMod) transformed(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.afterTransform(at0(c.Data, 0), at0(c.Data, 1), at0(c.Data, 2), at0(c.Data, 3), at0(c.Data, 4),
		c.Argument(0), c.Argument(1))
}

// afterTransform is the callback _transform gets: callback is _write's, rst and wst the states and
// length the readable length when _write was called.
func (m *duplexMod) afterTransform(this, callback, rst, wst, length, er, val js.Value) error {
	return m.r.InFrame(m.fr.cbDone, js.Value{}, func() error {
		return m.afterTransformIn(this, callback, rst, wst, length, er, val)
	})
}

func (m *duplexMod) afterTransformIn(this, callback, rst, wst, length, er, val js.Value) error {
	r := m.r
	if er.ToBoolean() {
		r.MoveFrame(m.fr.cbError)
		return m.wm.callback(this, wst, callback, er)
	}
	if !val.IsNullish() {
		r.MoveFrame(m.fr.cbPush)
		if _, err := m.rm.pushFn.invoke(this, val); err != nil {
			return err
		}
	}
	get := func(st js.Value, name string) js.Value {
		v, _ := m.u.stateGet(st, name)
		return v
	}
	if get(rst, "ended").ToBoolean() {
		return m.wm.nextTick(callback)
	}
	now := get(rst, "length")
	if get(wst, "ended").ToBoolean() || now.StrictEquals(length) || lessThan(now, get(rst, "highWaterMark")) {
		r.MoveFrame(m.fr.cbDone)
		return m.wm.callback(this, wst, callback)
	}
	return this.SetKey(m.kCallback, callback)
}

// lessThan is a < b for the numbers a state's length and highWaterMark are.
func lessThan(a, b js.Value) bool {
	x, err := a.ToNumber()
	if err != nil {
		return false
	}
	y, err := b.ToNumber()
	return err == nil && x < y
}

func (m *duplexMod) transformRead(c js.FunctionCall) (js.Value, error) {
	cb, err := c.This.GetKey(m.kCallback)
	if err != nil || !cb.ToBoolean() {
		return js.Value{}, err
	}
	if err := c.This.SetKey(m.kCallback, m.u.null()); err != nil {
		return js.Value{}, err
	}
	wst, err := c.This.GetProp(m.u.k.writableState)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.r.InFrame(m.fr.read, c.This, func() error { return m.wm.callback(c.This, wst, cb) })
}

func (m *duplexMod) passThroughConstruct(c js.FunctionCall) (js.Value, error) {
	this := c.This
	if ok, err := isInstance(this, m.pproto); err != nil {
		return js.Value{}, err
	} else if !ok {
		return m.r.New(m.pctor, c.Argument(0))
	}
	return js.Value{}, m.transformInit(this, c.Argument(0))
}

type duplexKey struct{}

func duplexOf(r *js.Runtime) (*duplexMod, error) {
	if m, ok := r.Data(duplexKey{}).(*duplexMod); ok {
		return m, nil
	}
	var m *duplexMod
	if err := r.Unscoped(func() (err error) {
		m, err = newDuplex(r)
		return err
	}); err != nil {
		return nil, err
	}
	r.SetData(duplexKey{}, m)
	return m, nil
}

func newDuplex(r *js.Runtime) (*duplexMod, error) {
	u, err := utilsOf(r)
	if err != nil {
		return nil, err
	}
	d, err := destroyOf(r)
	if err != nil {
		return nil, err
	}
	readable, err := builtin.Require(r, "internal/streams/readable")
	if err != nil {
		return nil, err
	}
	writable, err := builtin.Require(r, "internal/streams/writable")
	if err != nil {
		return nil, err
	}
	m := &duplexMod{r: r, u: u, d: d, rm: r.Data(readableKey{}).(*readableMod), wm: r.Data(writableKey{}).(*writableMod),
		fr: newTransformFrames(r)}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return nil, err
	}
	getDescriptor, err := prim.Get("ObjectGetOwnPropertyDescriptor")
	if err != nil {
		return nil, err
	}
	objectKeys, err := prim.Get("ObjectKeys")
	if err != nil {
		return nil, err
	}
	kCallback, err := r.NewSymbol("kCallback")
	if err != nil {
		return nil, err
	}
	m.kCallback = kCallback.Keep()
	for _, t := range []struct {
		dst    **js.FunctionTemplate
		length int
		fn     js.Func
	}{
		{&m.constructDone, 0, m.onConstructed},
		{&m.transformDone, 2, m.transformed},
		{&m.flushDone, 2, m.flushed},
	} {
		if *t.dst, err = r.NewFunctionTemplate("", t.length, t.fn); err != nil {
			return nil, err
		}
	}

	ctor, err := r.NewLentConstructor("Duplex", m.construct)
	if err != nil {
		return nil, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return nil, err
	}
	m.ctor, m.proto = ctor.Keep(), proto.Keep()
	rproto, err := readable.Get("prototype")
	if err != nil {
		return nil, err
	}
	wproto, err := writable.Get("prototype")
	if err != nil {
		return nil, err
	}
	if err := proto.SetPrototype(rproto); err != nil {
		return nil, err
	}
	if err := ctor.SetPrototype(readable); err != nil {
		return nil, err
	}
	keys, err := objectKeys.Call(js.Value{}, wproto)
	if err != nil {
		return nil, err
	}
	n, err := keys.Length()
	if err != nil {
		return nil, err
	}
	for i := int64(0); i < n; i++ {
		k := at0(keys, int(i)).String()
		cur, err := proto.Get(k)
		if err != nil {
			return nil, err
		}
		if !cur.ToBoolean() {
			x, err := wproto.Get(k)
			if err != nil {
				return nil, err
			}
			if err := proto.Set(k, x); err != nil {
				return nil, err
			}
		}
	}
	destroy, err := wproto.Get("destroy")
	if err != nil {
		return nil, err
	}
	if err := proto.Set("destroy", destroy); err != nil {
		return nil, err
	}
	for _, name := range []string{"writable", "writableHighWaterMark", "writableObjectMode", "writableBuffer",
		"writableLength", "writableFinished", "writableCorked", "writableEnded", "writableNeedDrain"} {
		desc, err := getDescriptor.Call(js.Value{}, wproto, m.str(name))
		if err != nil {
			return nil, err
		}
		get, err := desc.Get("get")
		if err != nil {
			return nil, err
		}
		set, err := desc.Get("set")
		if err != nil {
			return nil, err
		}
		if err := proto.DefineAccessorProperty(name, get, set, false, false); err != nil {
			return nil, err
		}
	}
	dget, err := r.NewLentMethod("get", 0, m.destroyedGet)
	if err != nil {
		return nil, err
	}
	if err := setFieldTest(r, dget, bitsSet(kDestroyed), readableState, writableState); err != nil {
		return nil, err
	}
	dset, err := r.NewLentMethod("set", 1, m.destroyedSet)
	if err != nil {
		return nil, err
	}
	if err := proto.DefineAccessorProperty("destroyed", dget, dset, false, false); err != nil {
		return nil, err
	}
	for _, s := range []struct {
		name   string
		length int
		fn     func(a *adaptersMod, c js.FunctionCall) (js.Value, error)
	}{
		{"fromWeb", 2, func(a *adaptersMod, c js.FunctionCall) (js.Value, error) {
			return a.duplexFromWeb(c.Argument(0), c.Argument(1))
		}},
		{"toWeb", 1, func(a *adaptersMod, c js.FunctionCall) (js.Value, error) { return a.duplexToWeb(c.Argument(0)) }},
	} {
		fn := s.fn
		static, err := goutil.LentFunction(r, "", s.length, func(c js.FunctionCall) (js.Value, error) {
			a, err := adaptersOf(r)
			if err != nil {
				return js.Value{}, err
			}
			return fn(a, c)
		})
		if err != nil {
			return nil, err
		}
		if err := ctor.Set(s.name, static); err != nil {
			return nil, err
		}
	}
	from, err := goutil.LentFunction(r, "", 1, func(c js.FunctionCall) (js.Value, error) {
		duplexify, err := builtin.Require(r, "internal/streams/duplexify")
		if err != nil {
			return js.Value{}, err
		}
		return duplexify.Call(js.Value{}, c.Argument(0), m.str("body"))
	})
	if err != nil {
		return nil, err
	}
	if err := ctor.Set("from", from); err != nil {
		return nil, err
	}

	if err := m.transformSetup(); err != nil {
		return nil, err
	}
	for _, l := range []js.Value{m.ctor, m.tctor, m.pctor} {
		if err := l.DefineDataProperty("length", r.Number(1), false, false, true); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func (m *duplexMod) transformSetup() error {
	r := m.r
	tctor, err := r.NewLentConstructor("Transform", m.transformConstruct)
	if err != nil {
		return err
	}
	tproto, err := tctor.Get("prototype")
	if err != nil {
		return err
	}
	m.tctor, m.tproto = tctor.Keep(), tproto.Keep()
	if err := tproto.SetPrototype(m.proto); err != nil {
		return err
	}
	if err := tctor.SetPrototype(m.ctor); err != nil {
		return err
	}
	final, err := goutil.LentFunction(r, "final", 1, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.finalFlush(c.This, c.Argument(0), true)
	})
	if err != nil {
		return err
	}
	prefinish, err := goutil.LentFunction(r, "prefinish", 0, func(c js.FunctionCall) (js.Value, error) {
		f, err := c.This.Get("_final")
		if err != nil || f.StrictEquals(m.final) {
			return js.Value{}, err
		}
		return js.Value{}, r.InFrame(m.fr.prefinish, c.This, func() error { return m.finalFlush(c.This, js.Value{}, false) })
	})
	if err != nil {
		return err
	}
	m.final, m.prefinish = final.Keep(), prefinish.Keep()
	if err := tproto.Set("_final", final); err != nil {
		return err
	}
	for _, x := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"_transform", 3, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, r.InFrame(m.fr.notImplemented, c.This, func() error {
				return m.wm.throw(m.wm.errMethodNotImplemented, m.str("_transform()"))
			})
		}},
		{"_write", 3, m.transformWrite},
		{"_read", 0, m.transformRead},
	} {
		fn, err := goutil.LentFunction(r, "", x.length, x.fn)
		if err != nil {
			return err
		}
		switch x.name {
		case "_write":
			m.wm.underWrite.v, m.wm.underWrite.fn = fn.Keep(), x.fn
		case "_read":
			m.rm.underRead.v, m.rm.underRead.fn = fn.Keep(), x.fn
		}
		if err := tproto.Set(x.name, fn); err != nil {
			return err
		}
	}

	pctor, err := r.NewLentConstructor("PassThrough", m.passThroughConstruct)
	if err != nil {
		return err
	}
	pproto, err := pctor.Get("prototype")
	if err != nil {
		return err
	}
	m.pctor, m.pproto = pctor.Keep(), pproto.Keep()
	if err := pproto.SetPrototype(tproto); err != nil {
		return err
	}
	if err := pctor.SetPrototype(tctor); err != nil {
		return err
	}
	passTransform, err := goutil.LentFunction(r, "", 3, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.wm.call(c.Argument(2), m.u.null(), c.Argument(0))
	})
	if err != nil {
		return err
	}
	m.passTransform = passTransform.Keep()
	return pproto.Set("_transform", passTransform)
}

func loadDuplexModule(pick func(m *duplexMod) js.Value) func(r *js.Runtime, module js.Value) error {
	return func(r *js.Runtime, module js.Value) error {
		m, err := duplexOf(r)
		if err != nil {
			return err
		}
		return module.Set("exports", pick(m))
	}
}

// lazyTransform is lib/internal/streams/lazy_transform.js: a Transform whose stream state is made by
// accessors on its prototype the first time it is read, for the crypto classes that are streams
// only to the code that uses them as streams.
func (m *duplexMod) lazyTransform() (js.Value, error) {
	r := m.r
	ctor, err := r.NewLentConstructor("LazyTransform", func(c js.FunctionCall) (js.Value, error) {
		if !c.This.IsObject() {
			return js.Value{}, r.ThrowTypeError("Cannot set properties of undefined (setting '_options')")
		}
		return js.Value{}, c.This.Set("_options", c.Argument(0))
	})
	if err != nil {
		return js.Value{}, err
	}
	if err := ctor.DefineDataProperty("length", r.Number(1), false, false, true); err != nil {
		return js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := proto.SetPrototype(m.tproto); err != nil {
		return js.Value{}, err
	}
	if err := ctor.SetPrototype(m.tctor); err != nil {
		return js.Value{}, err
	}
	for _, name := range []string{"_readableState", "_writableState"} {
		get, err := goutil.LentFunction(r, "", 0, func(c js.FunctionCall) (js.Value, error) {
			options, err := c.This.Get("_options")
			if err != nil {
				return js.Value{}, err
			}
			if err := m.transformInit(c.This, options); err != nil {
				return js.Value{}, err
			}
			ws, err := c.This.Get("_writableState")
			if err != nil {
				return js.Value{}, err
			}
			if err := ws.Set("decodeStrings", r.Bool(false)); err != nil {
				return js.Value{}, err
			}
			return c.This.Get(name)
		})
		if err != nil {
			return js.Value{}, err
		}
		set, err := goutil.LentFunction(r, "", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, c.This.DefineDataProperty(name, c.Argument(0), true, true, true)
		})
		if err != nil {
			return js.Value{}, err
		}
		if err := proto.DefineAccessorProperty(name, get, set, true, true); err != nil {
			return js.Value{}, err
		}
	}
	return ctor, nil
}

func init() {
	builtin.RegisterInternal("internal/streams/lazy_transform", func(r *js.Runtime, module js.Value) error {
		m, err := duplexOf(r)
		if err != nil {
			return err
		}
		ctor, err := m.lazyTransform()
		if err != nil {
			return err
		}
		return module.Set("exports", ctor)
	})
	builtin.RegisterInternal("internal/streams/duplex", loadDuplexModule(func(m *duplexMod) js.Value { return m.ctor }))
	builtin.RegisterInternal("internal/streams/transform", loadDuplexModule(func(m *duplexMod) js.Value { return m.tctor }))
	builtin.RegisterInternal("internal/streams/passthrough", loadDuplexModule(func(m *duplexMod) js.Value { return m.pctor }))
}
