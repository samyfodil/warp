package eventtarget

import (
	stderrors "errors"
	"strconv"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// thrown is the JS value err throws, false for an error that throws none.
func thrown(err error) (js.Value, bool) {
	var ex *js.Exception
	if stderrors.As(err, &ex) {
		return ex.Value(), true
	}
	return js.Value{}, false
}

// listenerOptions are what node's validateEventListenerOptions returns.
type listenerOptions struct {
	flags  int // flagOnce, flagCapture, flagPassive, flagNodeStyle, flagResist
	signal js.Value
	weak   js.Value // options[kWeakHandler]: the object that keeps a weak listener alive
	kind   int      // the object validateEventListenerOptions returns: all the options, or only capture, or none
}

const (
	optionsAll = iota
	optionsCapture
	optionsEmpty
)

// object is the object validateEventListenerOptions returns for o.
func (m *mod) optionsObject(o listenerOptions) (js.Value, error) {
	r := m.r
	if o.kind == optionsEmpty {
		return m.emptyObject, nil
	}
	obj, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if o.kind == optionsCapture {
		return obj, obj.Set("capture", o.flags&flagCapture != 0)
	}
	for _, kv := range [...]struct {
		k string
		v js.Value
	}{{"once", r.Bool(o.flags&flagOnce != 0)}, {"capture", r.Bool(o.flags&flagCapture != 0)},
		{"passive", r.Bool(o.flags&flagPassive != 0)}, {"signal", o.signal}, {"weak", o.weak},
		{"resistStopPropagation", r.Bool(o.flags&flagResist != 0)}, {"isNodeStyleListener", r.Bool(o.flags&flagNodeStyle != 0)}} {
		if err := obj.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	return obj, nil
}

// initTarget is node's initEventTarget(self).
func (m *mod) initTarget(self js.Value) error {
	events, err := m.newSafeMap()
	if err != nil {
		return err
	}
	max, err := m.emitter.Get("defaultMaxListeners")
	if err != nil {
		return err
	}
	handlers, err := m.newSafeMap()
	if err != nil {
		return err
	}
	return m.setTargetKeys(self, events, max, handlers)
}

// setTargetKeys gives self initEventTarget's keys: its listeners' and handlers' Maps, max listeners.
func (m *mod) setTargetKeys(self, events, max, handlers js.Value) error {
	r := m.r
	if ok, err := m.targetTemplate.Configure(self, events, max, r.Bool(false), handlers); err != nil || ok {
		return err
	}
	for _, kv := range [...]struct{ k, v js.Value }{{m.kEvents, events}, {m.kMaxListeners, max},
		{m.kMaxListenersWarned, r.Bool(false)}, {m.kHandlers, handlers}} {
		if err := goutil.Set(r, self, kv.k, kv.v); err != nil {
			return err
		}
	}
	return nil
}

// isEventTarget is node's: obj?.constructor?.[kIsEventTarget].
func (m *mod) isEventTargetValue(obj js.Value) (js.Value, error) {
	if obj.IsNullish() {
		return js.Value{}, nil
	}
	c, err := obj.GetProp(m.keys.constructor)
	if err != nil || c.IsNullish() {
		return js.Value{}, err
	}
	return c.GetKey(m.kIsEventTarget)
}

func (m *mod) isEventTarget(obj js.Value) (bool, error) {
	v, err := m.isEventTargetValue(obj)
	return v.ToBoolean(), err
}

func (m *mod) isNodeEventTarget(obj js.Value) (bool, error) {
	if obj.IsNullish() {
		return false, nil
	}
	c, err := obj.GetProp(m.keys.constructor)
	if err != nil || c.IsNullish() {
		return false, err
	}
	v, err := c.GetKey(m.kIsNodeEventTarget)
	return v.ToBoolean(), err
}

// newSafeMap is new SafeMap().
func (m *mod) newSafeMap() (js.Value, error) {
	mp, err := m.r.NewMap()
	if err != nil {
		return js.Value{}, err
	}
	return mp, mp.SetPrototype(m.safeMapProto)
}

// The operations node's code calls on a target's kEvents or kHandlers Map: Map.prototype's run as Go
// on a Map, another object's own method called as node's code would call it (expr names the object
// in the errors).

func (m *mod) mapGet(mp, k js.Value, expr string) (js.Value, error) {
	if mp.IsMap() {
		return mp.MapGet(k)
	}
	return m.mapCall(mp, "get", expr, k)
}

func (m *mod) mapSet(mp, k, v js.Value, expr string) error {
	if mp.IsMap() {
		return mp.MapSet(k, v)
	}
	_, err := m.mapCall(mp, "set", expr, k, v)
	return err
}

func (m *mod) mapDelete(mp, k js.Value, expr string) error {
	if mp.IsMap() {
		_, err := mp.MapDelete(k)
		return err
	}
	_, err := m.mapCall(mp, "delete", expr, k)
	return err
}

func (m *mod) mapCall(mp js.Value, method, expr string, args ...js.Value) (js.Value, error) {
	f, err := goutil.Get(m.r, mp, m.str(method))
	if err != nil {
		return js.Value{}, err
	}
	return m.call(f, mp, expr+"."+method, args...)
}

// eventsOf is this[kEvents].
func (m *mod) eventsOf(this js.Value) (js.Value, error) { return goutil.Get(m.r, this, m.kEvents) }

// rootOf is this[kEvents].get(typ): the type record of typ's listeners, undefined when there is none
// (or what is there is none of the module's).
func (m *mod) rootOf(this, typ js.Value) (js.Value, error) {
	events, err := m.eventsOf(this)
	if err != nil {
		return js.Value{}, err
	}
	root, err := m.mapGet(events, typ, "this[kEvents]")
	if err != nil {
		return js.Value{}, err
	}
	if _, ok := fieldsOf(root, tyCount, brandType); !ok {
		return js.Value{}, nil
	}
	return root, nil
}

// deleteRoot is this[kEvents].delete(typ).
func (m *mod) deleteRoot(this, typ js.Value) error {
	events, err := m.eventsOf(this)
	if err != nil {
		return err
	}
	return m.mapDelete(events, typ, "this[kEvents]")
}

// newRoot is a type record, node's `{ size: 1, next: undefined, resistStopPropagation }`: an object
// of those keys, which the record's fields mirror (Go reads the fields, inspection the keys).
func (m *mod) newRoot(resist bool) (js.Value, error) {
	r := m.r
	root, err := m.rootTemplate.NewInstanceWith(m.objectProto, r.Number(1), js.Value{}, r.Bool(resist))
	if err != nil {
		return js.Value{}, err
	}
	if err := root.SetInternalFieldCount(tyCount); err != nil {
		return js.Value{}, err
	}
	f := root.Fields()
	f.SetNumber(tyBrand, brandType)
	f.SetNumber(tySize, 1)
	return root, f.Set(tyResist, r.Bool(resist))
}

// addSize is root.size += by, returning the new size.
func (m *mod) addSize(root js.Value, by int) (int, error) {
	f := root.Fields()
	size := typeSize(f) + by
	f.SetNumber(tySize, float64(size))
	return size, root.SetProp(m.keys.size, m.r.Number(float64(size)))
}

// setNext is rec.next = next, rec a listener or a type record.
func (m *mod) setNext(rec, next js.Value) error {
	f := rec.Fields()
	if err := f.Set(liNext, next); err != nil {
		return err
	}
	if b, _ := f.Number(0); b != brandType {
		return nil
	}
	return rec.SetProp(m.keys.next, next)
}

// typeSize is root.size.
func typeSize(f js.Fields) int {
	n, _ := f.Number(tySize)
	return int(n)
}

// deref is ref.deref() of a WeakRef.
func (m *mod) deref(ref js.Value) (js.Value, error) { return m.weakRefDeref.Call(js.Value{}, ref) }

// same is node's Listener.prototype.same(listener, capture).
func (m *mod) same(rec js.Fields, listener js.Value, capture bool) (bool, error) {
	flags := flagsOf(rec, liFlags)
	mine := rec.Get(liListener)
	if flags&flagWeak != 0 {
		var err error
		if mine, err = m.deref(mine); err != nil {
			return false, err
		}
	}
	return mine.StrictEquals(listener) && (flags&flagCapture != 0) == capture, nil
}

// removeRecord is node's Listener.prototype.remove().
func (m *mod) removeRecord(rec js.Value) error {
	f := rec.Fields()
	prev, next := f.Get(liPrevious), f.Get(liNext)
	if prev.IsObject() {
		if err := m.setNext(prev, next); err != nil {
			return err
		}
	}
	if next.IsObject() {
		if err := next.Fields().Set(liPrevious, prev); err != nil {
			return err
		}
	}
	flags := flagsOf(f, liFlags)
	f.SetNumber(liFlags, float64(flags|flagRemoved))
	if flags&flagWeak != 0 {
		registry, err := m.weakListeners()
		if err != nil {
			return err
		}
		_, err = m.registryUnregister.Call(js.Value{}, registry, rec)
		return err
	}
	return nil
}

// weakListeners is node's weakListeners(): the registry that removes a weak listener once its
// function is collected, and the map that keeps that function alive while its retainer is.
func (m *mod) weakListeners() (js.Value, error) {
	if !m.weakRegistry.IsObject() {
		var reg, retainers js.Value
		err := m.r.Unscoped(func() (err error) {
			if reg, err = m.r.New(m.registryCtor, m.weakCleanup); err != nil {
				return err
			}
			retainers, err = m.r.New(m.weakMapCtor)
			return err
		})
		if err != nil {
			return js.Value{}, err
		}
		m.weakRegistry, m.weakRetainers = reg.Keep(), retainers.Keep()
	}
	return m.weakRegistry, nil
}

// cleanupWeakListener is the registry's callback: eventTarget.deref()?.[kRemoveWeakListenerHelper](
// eventType, listener) for the held value of a collected weak listener.
func (m *mod) cleanupWeakListener(c js.FunctionCall) (js.Value, error) {
	held := c.Argument(0).Fields()
	target, err := m.deref(held.Get(1))
	if err != nil || target.IsNullish() {
		return js.Value{}, err
	}
	f, own, err := m.method(target, m.kRemoveWeakListenerHelper, m.removeWeakHelper)
	if err != nil {
		return js.Value{}, err
	}
	if own {
		return js.Value{}, m.removeWeak(target, held.Get(3), held.Get(2))
	}
	_, err = m.call(f, target, "eventTarget.deref()?.[kRemoveWeakListenerHelper]", held.Get(3), held.Get(2))
	return js.Value{}, err
}

// newRecord is node's new Listener(eventTarget, eventType, previous, listener, ...): a record linked
// after previous.
func (m *mod) newRecord(target, typ, previous, listener js.Value, o *listenerOptions) error {
	r := m.r
	rec, f, err := m.record(liCount, brandListener)
	if err != nil {
		return err
	}
	if err := m.setNext(previous, rec); err != nil {
		return err
	}
	if err := f.Set(liPrevious, previous); err != nil {
		return err
	}
	flags := o.flags
	weak := o.weak.ToBoolean()
	if weak {
		flags |= flagWeak
	}
	f.SetNumber(liFlags, float64(flags))
	switch {
	case weak:
		registry, err := m.weakListeners()
		if err != nil {
			return err
		}
		ref, err := r.New(m.weakRefCtor, listener)
		if err != nil {
			return err
		}
		targetRef, err := r.New(m.weakRefCtor, target)
		if err != nil {
			return err
		}
		held, err := m.newData(targetRef, rec, typ)
		if err != nil {
			return err
		}
		if _, err := m.registryRegister.Call(js.Value{}, registry, listener, held, rec); err != nil {
			return err
		}
		if _, err := m.weakMapSet.Call(js.Value{}, m.weakRetainers, o.weak, listener); err != nil {
			return err
		}
		listener = ref
		fallthrough
	case listener.IsFunction():
		if err := f.Set(liCallback, listener); err != nil {
			return err
		}
	}
	return f.Set(liListener, listener)
}

// readOptions is node's validateEventListenerOptions(options).
func (m *mod) readOptions(options js.Value) (listenerOptions, error) {
	r, s := m.r, &m.sites
	var o listenerOptions
	switch {
	case options.IsBool():
		o.kind = optionsCapture
		if options.ToBoolean() {
			o.flags = flagCapture
		}
		return o, nil
	case options.IsNull():
		o.kind = optionsEmpty
		return o, nil
	}
	err := r.InFrame(s.validateOptions, js.Value{}, func() error {
		if err := errors.ValidateObject(r, options, "options", errors.AllowArray|errors.AllowFunction); err != nil {
			return err
		}
		for _, b := range [...]struct {
			site js.FrameSite
			key  js.PropKey
			flag int
		}{{s.optOnce, m.keys.once, flagOnce}, {s.optCapture, m.keys.capture, flagCapture}, {s.optPassive, m.keys.passive, flagPassive}} {
			r.MoveFrame(b.site)
			v, err := options.GetProp(b.key)
			if err != nil {
				return err
			}
			if v.ToBoolean() {
				o.flags |= b.flag
			}
		}
		var err error
		r.MoveFrame(s.optSignal)
		if o.signal, err = options.GetProp(m.keys.signal); err != nil {
			return err
		}
		r.MoveFrame(s.optWeak)
		if o.weak, err = options.GetKey(m.kWeakHandler); err != nil {
			return err
		}
		r.MoveFrame(s.optResist)
		resist, err := options.GetKey(m.kResistStopPropagation)
		if err != nil {
			return err
		}
		if resist.ToBoolean() {
			o.flags |= flagResist
		}
		r.MoveFrame(s.optNodeStyle)
		nodeStyle, err := options.GetKey(m.kIsNodeStyleListener)
		if err != nil {
			return err
		}
		if nodeStyle.ToBoolean() {
			o.flags |= flagNodeStyle
		}
		return nil
	})
	return o, err
}

// validateEventListener is node's: true for a function or an object with a handleEvent function or
// any other object, false for undefined and null, ERR_INVALID_ARG_TYPE for anything else.
func (m *mod) validateEventListener(listener js.Value) (bool, error) {
	if listener.IsFunction() {
		return true, nil
	}
	r, s := m.r, &m.sites
	if !listener.IsNullish() {
		var h js.Value
		err := r.InFrame(s.validateHandleEvent, js.Value{}, func() (err error) {
			h, err = listener.GetProp(m.keys.handleEvent)
			return err
		})
		if err != nil {
			return false, err
		}
		if h.IsFunction() || listener.IsObject() {
			return true, nil
		}
		return false, r.InFrame(s.validateListener, js.Value{}, func() error {
			return errors.ArgType(r, "listener", []string{"EventListener"}, listener)
		})
	}
	return false, nil
}

// domString is webidl.converters.DOMString(v): v itself for a string, which it would return as it is.
func (m *mod) domString(v js.Value) (js.Value, error) {
	if v.IsString() {
		return v, nil
	}
	converters, err := m.webidl.Get("converters")
	if err != nil {
		return js.Value{}, err
	}
	f, err := converters.Get("DOMString")
	if err != nil {
		return js.Value{}, err
	}
	return m.call(f, converters, "webidl.converters.DOMString", v)
}

// addListener is EventTarget.prototype.addEventListener(type, listener, options) on a target known to
// be one, from the arguments' check on, with its options read when parsed.
func (m *mod) addListener(this, typ, listener, options js.Value, parsed *listenerOptions) error {
	r, s := m.r, &m.sites
	var o listenerOptions
	// remover is the data of the signal option's listener, which reads type as it is when it runs.
	var remover js.Value
	switch {
	case parsed != nil:
		o = *parsed
	case !options.IsUndefined():
		r.MoveFrame(s.addOptions)
		var err error
		if o, err = m.readOptions(options); err != nil {
			return err
		}
		r.MoveFrame(s.addSignal)
		if err := errors.ValidateAbortSignal(r, o.signal, "options.signal"); err != nil {
			return err
		}
		if o.signal.ToBoolean() {
			r.MoveFrame(s.addAborted)
			aborted, err := o.signal.GetProp(m.keys.aborted)
			if err != nil || aborted.ToBoolean() {
				return err
			}
			r.MoveFrame(s.addOnAbort)
			if remover, err = m.removeOnSignal(this, typ, listener, o); err != nil {
				return err
			}
		}
	}
	r.MoveFrame(s.addValidate)
	ok, err := m.validateEventListener(listener)
	if err != nil {
		return err
	}
	if !ok {
		return m.warnNullishListener(this, typ, listener)
	}
	r.MoveFrame(s.addType)
	if typ, err = m.domString(typ); err != nil {
		return err
	}
	if remover.IsObject() {
		if err := remover.Fields().Set(2, typ); err != nil {
			return err
		}
	}
	r.MoveFrame(s.addEvents)
	root, err := m.rootOf(this, typ)
	if err != nil {
		return err
	}
	capture := o.flags&flagCapture != 0
	if !root.IsObject() {
		root, err := m.newRoot(o.flags&flagResist != 0)
		if err != nil {
			return err
		}
		if err := m.newRecord(this, typ, root, listener, &o); err != nil {
			return err
		}
		r.MoveFrame(s.addNewFirst)
		if err := m.callNewListener(this, 1, typ, listener, &o); err != nil {
			return err
		}
		events, err := m.eventsOf(this)
		if err != nil {
			return err
		}
		return m.mapSet(events, typ, root, "this[kEvents]")
	}
	previous := root
	for handler := root.Fields().Get(tyNext); handler.IsObject(); handler = handler.Fields().Get(liNext) {
		same, err := m.same(handler.Fields(), listener, capture)
		if err != nil || same {
			return err
		}
		previous = handler
	}
	if err := m.newRecord(this, typ, previous, listener, &o); err != nil {
		return err
	}
	size, err := m.addSize(root, 1)
	if err != nil {
		return err
	}
	if o.flags&flagResist != 0 {
		if err := root.Fields().Set(tyResist, r.Bool(true)); err != nil {
			return err
		}
		if err := root.Set("resistStopPropagation", r.Bool(true)); err != nil {
			return err
		}
	}
	r.MoveFrame(s.addNewLater)
	return m.callNewListener(this, size, typ, listener, &o)
}

// warnNullishListener is addEventListener's AddEventListenerArgumentTypeWarning.
func (m *mod) warnNullishListener(this, typ, listener js.Value) error {
	r, s := m.r, &m.sites
	r.MoveFrame(s.addWarning)
	w, err := r.NewError("Error", "addEventListener called with "+listener.String()+" which has no effect.")
	if err != nil {
		return err
	}
	for _, kv := range [...]struct {
		k string
		v js.Value
	}{{"name", m.str("AddEventListenerArgumentTypeWarning")}, {"target", this}, {"type", typ}} {
		if err := w.Set(kv.k, kv.v); err != nil {
			return err
		}
	}
	r.MoveFrame(s.addEmitWarning)
	return m.emitWarning(w)
}

// removeOnSignal is addEventListener's signal.addEventListener('abort', () => {
// this.removeEventListener(type, listener, options) }, { __proto__: null, once: true,
// [kWeakHandler]: this, [kResistStopPropagation]: true }).
func (m *mod) removeOnSignal(this, typ, listener js.Value, o listenerOptions) (js.Value, error) {
	r := m.r
	data, err := m.newData(this, typ, listener, r.Number(float64(o.flags)), o.signal, o.weak, r.Number(float64(o.kind)))
	if err != nil {
		return js.Value{}, err
	}
	remover, err := m.signalRemover.New(data)
	if err != nil {
		return js.Value{}, err
	}
	opts := listenerOptions{flags: flagOnce | flagResist, weak: this}
	return data, m.addOn(o.signal, m.abortStr, remover, &opts, func() (js.Value, error) {
		obj, err := m.r.NewObjectWithPrototype(m.null)
		if err != nil {
			return js.Value{}, err
		}
		if err := obj.Set("once", true); err != nil {
			return js.Value{}, err
		}
		if err := obj.SetKeyValue(m.kWeakHandler, this); err != nil {
			return js.Value{}, err
		}
		return obj, obj.SetKeyValue(m.kResistStopPropagation, m.r.Bool(true))
	})
}

// removeOnAbort is the signal option's listener: this.removeEventListener(type, listener, options).
func (m *mod) removeOnAbort(c js.FunctionCall) (js.Value, error) {
	d := c.Data.Fields()
	this, typ, listener := d.Get(1), d.Get(2), d.Get(3)
	o := listenerOptions{flags: flagsOf(d, 4), signal: d.Get(5), weak: d.Get(6), kind: flagsOf(d, 7)}
	f, own, err := m.method(this, m.keys.removeEventListener.Value(), m.removeEventListener)
	if err != nil {
		return js.Value{}, err
	}
	if own {
		return js.Value{}, m.removeOwn(this, typ, listener, o.flags&flagCapture != 0)
	}
	opts, err := m.optionsObject(o)
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.call(f, this, "this.removeEventListener", typ, listener, opts)
	return js.Value{}, err
}

// addOn is target.addEventListener(typ, listener, options): the module's own method run as Go with
// options o, any other called with the object makeOptions makes, or with no options for a nil one.
func (m *mod) addOn(target, typ, listener js.Value, o *listenerOptions, makeOptions func() (js.Value, error)) error {
	f, own, err := m.method(target, m.keys.addEventListener.Value(), m.addEventListener)
	if err != nil {
		return err
	}
	if own {
		return m.addEventListenerOn(target, []js.Value{typ, listener}, o)
	}
	if makeOptions == nil {
		_, err = m.call(f, target, "this.addEventListener", typ, listener)
		return err
	}
	opts, err := makeOptions()
	if err != nil {
		return err
	}
	_, err = m.call(f, target, "this.addEventListener", typ, listener, opts)
	return err
}

// addEventListenerOn is addEventListener on this with args, its options already read as o when o is
// not nil.
func (m *mod) addEventListenerOn(this js.Value, args []js.Value, o *listenerOptions) error {
	r, s := m.r, &m.sites
	return r.InFrame(s.add, this, func() error {
		is, err := m.isEventTarget(this)
		if err != nil {
			return err
		}
		if !is {
			return errors.InvalidThis(r, "EventTarget")
		}
		if len(args) < 2 {
			r.MoveFrame(s.addMissing)
			return errors.MissingArgs(r, "type", "listener")
		}
		var options js.Value
		if len(args) > 2 {
			options = args[2]
		}
		return m.addListener(this, args[0], args[1], options, o)
	})
}

// callNewListener is this[kNewListener](size, type, listener, once, capture, passive, weak).
func (m *mod) callNewListener(this js.Value, size int, typ, listener js.Value, o *listenerOptions) error {
	f, err := goutil.Get(m.r, this, m.kNewListener)
	if err != nil {
		return err
	}
	switch {
	case f.StrictEquals(m.newListener):
		return m.targetNewListener(this, size, typ)
	case m.abort != nil && f.StrictEquals(m.abort.newListener):
		return m.abort.signalNewListener(this, size, typ, o.weak)
	}
	_, err = m.call(f, this, "this[kNewListener]", m.r.Number(float64(size)), typ, listener,
		m.r.Bool(o.flags&flagOnce != 0), m.r.Bool(o.flags&flagCapture != 0), m.r.Bool(o.flags&flagPassive != 0), o.weak)
	return err
}

// callRemoveListener is this[kRemoveListener](size, type, listener, capture).
func (m *mod) callRemoveListener(this js.Value, size int, typ, listener js.Value, capture bool) error {
	f, err := goutil.Get(m.r, this, m.kRemoveListener)
	if err != nil {
		return err
	}
	switch {
	case f.StrictEquals(m.removeListener):
		return nil
	case m.abort != nil && f.StrictEquals(m.abort.removeListener):
		return m.abort.signalRemoveListener(this, size, typ)
	}
	_, err = m.call(f, this, "this[kRemoveListener]", m.r.Number(float64(size)), typ, listener, m.r.Bool(capture))
	return err
}

// targetNewListener is EventTarget.prototype[kNewListener]: the MaxListenersExceededWarning once a
// type's listeners pass the target's maximum.
func (m *mod) targetNewListener(this js.Value, size int, typ js.Value) error {
	r, s := m.r, &m.sites
	maxV, err := goutil.Get(r, this, m.kMaxListeners)
	if err != nil {
		return err
	}
	max, err := maxV.ToNumber()
	if err != nil || !(max > 0) || !(float64(size) > max) {
		return err
	}
	warned, err := goutil.Get(r, this, m.kMaxListenersWarned)
	if err != nil || warned.ToBoolean() {
		return err
	}
	return r.InFrame(s.newListenerWarning, this, func() error {
		if err := goutil.Set(r, this, m.kMaxListenersWarned, r.Bool(true)); err != nil {
			return err
		}
		opts, err := r.NewObject()
		if err != nil {
			return err
		}
		if err := opts.Set("depth", -1); err != nil {
			return err
		}
		name, err := m.inspect.Call(js.Value{}, this, opts)
		if err != nil {
			return err
		}
		maxV, err := goutil.Get(r, this, m.kMaxListeners)
		if err != nil {
			return err
		}
		maxS, err := maxV.ToString()
		if err != nil {
			return err
		}
		sz := strconv.Itoa(size)
		w, err := r.NewError("Error", "Possible EventTarget memory leak detected. "+sz+" "+typ.String()+" listeners added to "+
			name.String()+". MaxListeners is "+maxS+". Use events.setMaxListeners() to increase limit")
		if err != nil {
			return err
		}
		for _, kv := range [...]struct {
			k string
			v js.Value
		}{{"name", m.str("MaxListenersExceededWarning")}, {"target", this}, {"type", typ}, {"count", r.Number(float64(size))}} {
			if err := w.Set(kv.k, kv.v); err != nil {
				return err
			}
		}
		r.MoveFrame(s.newListenerEmit)
		return m.emitWarning(w)
	})
}

// removeOwn is EventTarget.prototype.removeEventListener(typ, listener, { capture }) run as Go.
func (m *mod) removeOwn(this, typ, listener js.Value, capture bool) error {
	r, s := m.r, &m.sites
	return r.InFrame(s.remove, this, func() error {
		is, err := m.isEventTarget(this)
		if err != nil {
			return err
		}
		if !is {
			return errors.InvalidThis(r, "EventTarget")
		}
		r.MoveFrame(s.removeValidate)
		ok, err := m.validateEventListener(listener)
		if err != nil || !ok {
			return err
		}
		r.MoveFrame(s.removeType)
		if typ, err = m.domString(typ); err != nil {
			return err
		}
		return m.removeFrom(this, typ, listener, capture)
	})
}

// removeFrom is removeEventListener's walk of this's listeners of typ.
func (m *mod) removeFrom(this, typ, listener js.Value, capture bool) error {
	r, s := m.r, &m.sites
	root, err := m.rootOf(this, typ)
	if err != nil {
		return err
	}
	if !root.IsObject() {
		return nil
	}
	for handler := root.Fields().Get(tyNext); handler.IsObject(); handler = handler.Fields().Get(liNext) {
		same, err := m.same(handler.Fields(), listener, capture)
		if err != nil {
			return err
		}
		if !same {
			continue
		}
		if err := m.removeRecord(handler); err != nil {
			return err
		}
		size, err := m.addSize(root, -1)
		if err != nil {
			return err
		}
		if size == 0 {
			if err := m.deleteRoot(this, typ); err != nil {
				return err
			}
		}
		r.MoveFrame(s.removeCall)
		return m.callRemoveListener(this, size, typ, listener, capture)
	}
	return nil
}

// removeWeak is EventTarget.prototype[kRemoveWeakListenerHelper](type, listener).
func (m *mod) removeWeak(this, typ, listener js.Value) error {
	r, s := m.r, &m.sites
	root, err := m.rootOf(this, typ)
	if err != nil {
		return err
	}
	if !root.IsObject() {
		return nil
	}
	var capture bool
	if lf, ok := fieldsOf(listener, liCount, brandListener); ok {
		capture = flagsOf(lf, liFlags)&flagCapture != 0
	} else {
		c, err := listener.GetProp(m.keys.capture)
		if err != nil {
			return err
		}
		capture = c.StrictEquals(r.Bool(true))
	}
	for handler := root.Fields().Get(tyNext); handler.IsObject(); handler = handler.Fields().Get(liNext) {
		if !handler.StrictEquals(listener) {
			continue
		}
		if err := m.removeRecord(handler); err != nil {
			return err
		}
		size, err := m.addSize(root, -1)
		if err != nil {
			return err
		}
		if size == 0 {
			if err := m.deleteRoot(this, typ); err != nil {
				return err
			}
		}
		return r.InFrame(s.removeWeak, this, func() error {
			return m.callRemoveListener(this, size, typ, js.Value{}, capture)
		})
	}
	return nil
}

// dispatchOn is EventTarget.prototype.dispatchEvent(event) on this with args.
func (m *mod) dispatchOn(this js.Value, args []js.Value) (js.Value, error) {
	r, s := m.r, &m.sites
	var out js.Value
	return out, r.InFrame(s.dispatch, this, func() error {
		is, err := m.isEventTarget(this)
		if err != nil {
			return err
		}
		if !is {
			return errors.InvalidThis(r, "EventTarget")
		}
		if len(args) < 1 {
			r.MoveFrame(s.dispatchMissing)
			return errors.MissingArgs(r, "event")
		}
		event := args[0]
		if ok, err := r.InstanceOf(event, m.eventCtor); err != nil || !ok {
			if err != nil {
				return err
			}
			r.MoveFrame(s.dispatchInstance)
			return errors.ArgType(r, "event", []string{"Event"}, event)
		}
		dispatching, err := event.GetKey(m.kIsBeingDispatched)
		if err != nil {
			return err
		}
		if dispatching.ToBoolean() {
			r.MoveFrame(s.dispatchRecursion)
			typ, err := event.GetProp(m.keys.typ)
			if err != nil {
				return err
			}
			t, err := toStr(typ)
			if err != nil {
				return err
			}
			return errors.Coded(r, "Error", "ERR_EVENT_RECURSION", `The event "`+t+`" is already being dispatched`)
		}
		r.MoveFrame(s.dispatchCall)
		f, own, err := m.method(this, m.kHybridDispatch, m.hybridDispatch)
		if err != nil {
			return err
		}
		r.MoveFrame(s.dispatchType)
		typ, err := event.GetProp(m.keys.typ)
		if err != nil {
			return err
		}
		r.MoveFrame(s.dispatchCall)
		if own {
			err = m.hybrid(this, event, typ, event)
		} else {
			_, err = m.call(f, this, "this[kHybridDispatch]", event, typ, event)
		}
		if err != nil {
			return err
		}
		prevented, err := event.GetProp(m.keys.defaultPrevented)
		if err != nil {
			return err
		}
		out = r.Bool(!prevented.StrictEquals(r.Bool(true)))
		return nil
	})
}

// hybrid is EventTarget.prototype[kHybridDispatch](nodeValue, type, event): event undefined for a
// node-style emit, whose event-style listeners get the event kCreateEvent makes.
func (m *mod) hybrid(this, nodeValue, typ, event js.Value) error {
	r, s := m.r, &m.sites
	return r.InFrame(s.hybrid, this, func() error {
		yes, no := r.Bool(true), r.Bool(false)
		if !event.IsUndefined() {
			if err := goutil.Set(r, event, m.kTarget, this); err != nil {
				return err
			}
			if err := goutil.Set(r, event, m.kIsBeingDispatched, yes); err != nil {
				return err
			}
		}
		root, err := m.rootOf(this, typ)
		if err != nil {
			return err
		}
		var handler js.Value
		if root.IsObject() {
			handler = root.Fields().Get(tyNext)
		}
		if !handler.IsObject() {
			if !event.IsUndefined() {
				return goutil.Set(r, event, m.kIsBeingDispatched, no)
			}
			return nil
		}
		stopped := func() (bool, error) {
			if event.IsUndefined() {
				return false, nil
			}
			stop, err := goutil.Get(r, event, m.kStop)
			return stop.StrictEquals(yes), err
		}
		for handler.IsObject() {
			hf := handler.Fields()
			flags := flagsOf(hf, liFlags)
			if !root.Fields().Get(tyResist).ToBoolean() && flags&flagPassive == 0 {
				stop, err := stopped()
				if err != nil {
					return err
				}
				if stop {
					break
				}
			}
			next := hf.Get(liNext)
			if flags&flagRemoved != 0 {
				handler = next
				continue
			}
			if flags&flagResist == 0 {
				stop, err := stopped()
				if err != nil {
					return err
				}
				if stop {
					handler = next
					continue
				}
			}
			if flags&flagOnce != 0 {
				if err := m.removeRecord(handler); err != nil {
					return err
				}
				size, err := m.addSize(root, -1)
				if err != nil {
					return err
				}
				r.MoveFrame(s.hybridOnce)
				listener := handler.Fields().Get(liListener)
				if err := m.callRemoveListener(this, size, typ, listener, flags&flagCapture != 0); err != nil {
					return err
				}
			}
			if err := m.callListener(this, handler, flags, nodeValue, typ, &event); err != nil {
				ex, ok := thrown(err)
				if !ok {
					return err
				}
				if err := m.emitUncaughtException(ex); err != nil {
					return err
				}
			}
			r.MoveFrame(s.hybrid)
			handler = next
		}
		if !event.IsUndefined() {
			return goutil.Set(r, event, m.kIsBeingDispatched, no)
		}
		return nil
	})
}

// callListener is the try block of dispatch's loop for handler: the listener called with the node
// value or the event (made on first need), and a promise it returns caught.
func (m *mod) callListener(this, handler js.Value, flags int, nodeValue, typ js.Value, event *js.Value) error {
	r, s := m.r, &m.sites
	var arg js.Value
	if flags&flagNodeStyle != 0 {
		arg = nodeValue
	} else {
		if event.IsUndefined() {
			r.MoveFrame(s.hybridCreate)
			f, own, err := m.method(this, m.kCreateEvent, m.createEvent)
			if err != nil {
				return err
			}
			var ev js.Value
			if own {
				ev, err = m.newEvent(typ, 0, true, nodeValue)
			} else {
				ev, err = m.call(f, this, "this[kCreateEvent]", nodeValue, typ)
			}
			if err != nil {
				return err
			}
			if err := goutil.Set(r, ev, m.kTarget, this); err != nil {
				return err
			}
			if err := goutil.Set(r, ev, m.kIsBeingDispatched, r.Bool(true)); err != nil {
				return err
			}
			*event = ev
		}
		arg = *event
	}
	hf := handler.Fields()
	callback := hf.Get(liCallback)
	if flags&flagWeak != 0 {
		var err error
		if callback, err = m.deref(callback); err != nil {
			return err
		}
	}
	listener := hf.Get(liListener)
	r.MoveFrame(s.hybrid)
	var result js.Value
	var err error
	switch {
	case flags&flagWeak == 0 && !listener.IsFunction():
		result, err = m.callHandleEvent(this, listener, arg)
	case callback.ToBoolean():
		result, err = r.Call(callback, this, arg)
	default:
		return nil
	}
	if err != nil {
		return err
	}
	if flags&flagNodeStyle == 0 {
		if err := goutil.Set(r, arg, m.kIsBeingDispatched, r.Bool(false)); err != nil {
			return err
		}
	}
	if result.IsNullish() {
		return nil
	}
	r.MoveFrame(s.hybridCatch)
	return m.addCatch(result)
}

// addCatch is node's: promise.then(undefined, (err) => emitUncaughtException(err)) when promise has a
// then function.
func (m *mod) addCatch(promise js.Value) error {
	then, err := promise.Get("then")
	if err != nil || !then.IsFunction() {
		return err
	}
	return m.r.InFrame(m.sites.addCatch, js.Value{}, func() error {
		_, err := then.Call(promise, js.Value{}, m.rejected)
		return err
	})
}

// callHandleEvent is the listener an object with handleEvent makes: async (...args) => { if
// (listener.handleEvent) await ReflectApply(listener.handleEvent, listener, args); }.
func (m *mod) callHandleEvent(this, listener, arg js.Value) (js.Value, error) {
	r, s := m.r, &m.sites
	cap, err := m.withResolvers.Call(js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	var promise, resolve, reject js.Value
	for _, p := range [...]struct {
		dst *js.Value
		key string
	}{{&promise, "promise"}, {&resolve, "resolve"}, {&reject, "reject"}} {
		if *p.dst, err = cap.Get(p.key); err != nil {
			return js.Value{}, err
		}
	}
	err = r.InFrame(s.handleEventRead, this, func() error {
		h, err := listener.GetProp(m.keys.handleEvent)
		if err != nil {
			return err
		}
		if !h.ToBoolean() {
			_, err := resolve.Call(js.Value{})
			return err
		}
		if h, err = listener.GetProp(m.keys.handleEvent); err != nil {
			return err
		}
		args, err := r.NewArray(arg)
		if err != nil {
			return err
		}
		r.MoveFrame(s.handleEvent)
		v, err := m.reflectApply.Call(js.Value{}, h, listener, args)
		if err != nil {
			return err
		}
		// await v: the function's promise settles as v does, a tick later.
		p, err := m.promiseResolve.Call(js.Value{}, v)
		if err != nil {
			return err
		}
		_, err = m.promiseThen.Call(js.Value{}, p, resolve, reject)
		return err
	})
	if ex, ok := thrown(err); ok {
		_, err = reject.Call(js.Value{}, ex)
	}
	return promise, err
}

func (m *mod) installTarget() error {
	r, s := m.r, &m.sites
	var err error
	if m.targetCtor, err = goutil.Class(r, "EventTarget", 0, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.initTarget(c.This)
	}); err != nil {
		return err
	}
	m.targetCtor = m.targetCtor.Keep()
	if err := m.targetCtor.DefineDataProperty(m.kIsEventTarget, r.Bool(true), true, true, true); err != nil {
		return err
	}
	if m.targetProto, err = m.targetCtor.Get("prototype"); err != nil {
		return err
	}
	m.targetProto = m.targetProto.Keep()
	p := m.targetProto
	for _, mt := range []struct {
		dst        *js.Value
		key        any
		name       string
		length     int
		enumerable bool
		fn         js.Func
	}{
		{&m.addEventListener, "addEventListener", "addEventListener", 2, true, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.addEventListenerOn(c.This, c.Arguments, nil)
		}},
		{&m.removeEventListener, "removeEventListener", "removeEventListener", 2, true, m.removeEventListenerFn},
		{&m.dispatchEvent, "dispatchEvent", "dispatchEvent", 1, true, func(c js.FunctionCall) (js.Value, error) {
			return m.dispatchOn(c.This, c.Arguments)
		}},
		{&m.newListener, m.kNewListener, symbolName(m.kNewListener), 7, false, func(c js.FunctionCall) (js.Value, error) {
			size, err := c.Argument(0).ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.targetNewListener(c.This, int(size), c.Argument(1))
		}},
		{&m.removeListener, m.kRemoveListener, symbolName(m.kRemoveListener), 4, false, func(js.FunctionCall) (js.Value, error) {
			return js.Value{}, nil
		}},
		{&m.removeWeakHelper, m.kRemoveWeakListenerHelper, symbolName(m.kRemoveWeakListenerHelper), 2, false,
			func(c js.FunctionCall) (js.Value, error) {
				return js.Value{}, m.removeWeak(c.This, c.Argument(0), c.Argument(1))
			}},
		{&m.hybridDispatch, m.kHybridDispatch, symbolName(m.kHybridDispatch), 3, false, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.hybrid(c.This, c.Argument(0), c.Argument(1), c.Argument(2))
		}},
		{&m.createEvent, m.kCreateEvent, symbolName(m.kCreateEvent), 2, false, func(c js.FunctionCall) (js.Value, error) {
			return r.New(m.customCtor, c.Argument(1), m.detailOptions(c.Argument(0)))
		}},
	} {
		fn, err := m.defineMethod(p, mt.key, mt.name, mt.length, mt.enumerable, mt.fn)
		if err != nil {
			return err
		}
		*mt.dst = fn.Keep()
	}
	if _, err := m.defineMethod(p, m.inspectCustom, symbolName(m.inspectCustom), 2, false, func(c js.FunctionCall) (js.Value, error) {
		this := c.This
		var out js.Value
		return out, r.InFrame(s.targetInspect, this, func() error {
			is, err := m.isEventTarget(this)
			if err != nil {
				return err
			}
			if !is {
				return errors.InvalidThis(r, "EventTarget")
			}
			name, err := m.constructorName(this)
			if err != nil {
				return err
			}
			if neg, err := lessThanZero(c.Argument(0)); err != nil || neg {
				out = m.str(name)
				return err
			}
			empty, err := r.NewObject()
			if err != nil {
				return err
			}
			out, err = m.inspectAs(name, empty, c.Argument(1), m.integerDepth)
			return err
		})
	}); err != nil {
		return err
	}
	return p.DefineDataProperty(m.toStringTag, m.str("EventTarget"), false, false, true)
}

// detailOptions is { detail: nodeValue }.
func (m *mod) detailOptions(nodeValue js.Value) js.Value {
	o, err := m.r.NewObject()
	if err != nil {
		return js.Value{}
	}
	if err := o.Set("detail", nodeValue); err != nil {
		return js.Value{}
	}
	return o
}

// removeEventListenerFn is EventTarget.prototype.removeEventListener(type, listener, options).
func (m *mod) removeEventListenerFn(c js.FunctionCall) (js.Value, error) {
	r, s := m.r, &m.sites
	this := c.This
	return js.Value{}, r.InFrame(s.remove, this, func() error {
		is, err := m.isEventTarget(this)
		if err != nil {
			return err
		}
		if !is {
			return errors.InvalidThis(r, "EventTarget")
		}
		if len(c.Arguments) < 2 {
			r.MoveFrame(s.removeMissing)
			return errors.MissingArgs(r, "type", "listener")
		}
		listener := c.Arguments[1]
		r.MoveFrame(s.removeValidate)
		ok, err := m.validateEventListener(listener)
		if err != nil || !ok {
			return err
		}
		r.MoveFrame(s.removeType)
		typ, err := m.domString(c.Arguments[0])
		if err != nil {
			return err
		}
		capture := false
		if options := c.Argument(2); !options.IsNullish() {
			r.MoveFrame(s.removeCapture)
			v, err := options.Get("capture")
			if err != nil {
				return err
			}
			capture = v.StrictEquals(r.Bool(true))
		}
		return m.removeFrom(this, typ, listener, capture)
	})
}

func (m *mod) installNodeTarget() error {
	r, s := m.r, &m.sites
	var err error
	if m.nodeTargetCtor, err = goutil.Class(r, "NodeEventTarget", 0, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.initTarget(c.This)
	}); err != nil {
		return err
	}
	m.nodeTargetCtor = m.nodeTargetCtor.Keep()
	if err := goutil.Extends(m.nodeTargetCtor, m.targetCtor); err != nil {
		return err
	}
	if err := m.nodeTargetCtor.DefineDataProperty("defaultMaxListeners", r.Number(10), true, true, true); err != nil {
		return err
	}
	if err := m.nodeTargetCtor.DefineDataProperty(m.kIsNodeEventTarget, r.Bool(true), true, true, true); err != nil {
		return err
	}
	if m.nodeTargetProto, err = m.nodeTargetCtor.Get("prototype"); err != nil {
		return err
	}
	m.nodeTargetProto = m.nodeTargetProto.Keep()
	// checked runs body in the frame at site, after node's isNodeEventTarget check.
	checked := func(site js.FrameSite, body func(c js.FunctionCall) (js.Value, error)) js.Func {
		return func(c js.FunctionCall) (js.Value, error) {
			var out js.Value
			return out, r.InFrame(site, c.This, func() error {
				is, err := m.isNodeEventTarget(c.This)
				if err != nil {
					return err
				}
				if !is {
					return errors.InvalidThis(r, "NodeEventTarget")
				}
				out, err = body(c)
				return err
			})
		}
	}
	remove := func(call js.FrameSite) func(c js.FunctionCall) (js.Value, error) {
		return func(c js.FunctionCall) (js.Value, error) {
			r.MoveFrame(call)
			f, err := goutil.Get(r, c.This, m.keys.removeEventListener.Value())
			if err != nil {
				return js.Value{}, err
			}
			_, err = m.call(f, c.This, "this.removeEventListener", c.Argument(0), c.Argument(1), c.Argument(2))
			return c.This, err
		}
	}
	add := func(call js.FrameSite, once bool) func(c js.FunctionCall) (js.Value, error) {
		return func(c js.FunctionCall) (js.Value, error) {
			r.MoveFrame(call)
			o := listenerOptions{flags: flagNodeStyle}
			if once {
				o.flags |= flagOnce
			}
			return c.This, m.addOn(c.This, c.Argument(0), c.Argument(1), &o, func() (js.Value, error) {
				obj, err := r.NewObject()
				if err != nil {
					return js.Value{}, err
				}
				if once {
					if err := obj.Set("once", true); err != nil {
						return js.Value{}, err
					}
				}
				return obj, obj.SetKeyValue(m.kIsNodeStyleListener, r.Bool(true))
			})
		}
	}
	p := m.nodeTargetProto
	for _, mt := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"setMaxListeners", 1, checked(s.setMax, func(c js.FunctionCall) (js.Value, error) {
			r.MoveFrame(s.setMaxCall)
			set, err := m.emitter.Get("setMaxListeners")
			if err != nil {
				return js.Value{}, err
			}
			_, err = m.call(set, m.emitter, "EventEmitter.setMaxListeners", c.Argument(0), c.This)
			return js.Value{}, err
		})},
		{"getMaxListeners", 0, checked(s.getMax, func(c js.FunctionCall) (js.Value, error) {
			return goutil.Get(r, c.This, m.kMaxListeners)
		})},
		{"eventNames", 0, checked(s.eventNames, func(c js.FunctionCall) (js.Value, error) {
			events, err := m.eventsOf(c.This)
			if err != nil {
				return js.Value{}, err
			}
			if !events.IsMap() {
				keys, err := m.mapCall(events, "keys", "this[kEvents]")
				if err != nil {
					return js.Value{}, err
				}
				names, err := r.Iterate(keys)
				if err != nil {
					return js.Value{}, err
				}
				return r.NewArray(names...)
			}
			entries, _, _, err := r.CollectionEntries(events)
			if err != nil {
				return js.Value{}, err
			}
			names := make([]js.Value, 0, len(entries)/2)
			for i := 0; i < len(entries); i += 2 {
				names = append(names, entries[i])
			}
			return r.NewArray(names...)
		})},
		{"listenerCount", 1, checked(s.listenerCount, func(c js.FunctionCall) (js.Value, error) {
			n, err := m.countOf(c.This, c.Argument(0))
			return r.Number(float64(n)), err
		})},
		{"off", 3, checked(s.off, remove(s.offCall))},
		{"removeListener", 3, checked(s.removeListenerM, remove(s.removeListenerCall))},
		{"on", 2, checked(s.on, add(s.onCall, false))},
		{"addListener", 2, checked(s.addListener, add(s.addLCall, false))},
		{"emit", 2, checked(s.emit, m.emit)},
		{"once", 2, checked(s.once, add(s.onceCall, true))},
		{"removeAllListeners", 1, checked(s.removeAll, func(c js.FunctionCall) (js.Value, error) {
			if typ := c.Argument(0); !typ.IsUndefined() {
				t, err := toStr(typ)
				if err != nil {
					return js.Value{}, err
				}
				return c.This, m.deleteRoot(c.This, m.str(t))
			}
			events, err := m.eventsOf(c.This)
			if err != nil {
				return js.Value{}, err
			}
			if events.IsMap() {
				return c.This, events.MapClear()
			}
			_, err = m.mapCall(events, "clear", "this[kEvents]")
			return c.This, err
		})},
	} {
		fn, err := m.defineMethod(p, mt.name, mt.name, mt.length, true, mt.fn)
		if err != nil {
			return err
		}
		if mt.name == "listenerCount" {
			m.listenerCount = fn.Keep()
		}
	}
	return nil
}

// countOf is listenerCount's root.size for String(type).
func (m *mod) countOf(this, typ js.Value) (int, error) {
	t, err := toStr(typ)
	if err != nil {
		return 0, err
	}
	root, err := m.rootOf(this, m.str(t))
	if err != nil || !root.IsObject() {
		return 0, err
	}
	return typeSize(root.Fields()), nil
}

// emit is NodeEventTarget.prototype.emit(type, arg), in its frame.
func (m *mod) emit(c js.FunctionCall) (js.Value, error) {
	r, s := m.r, &m.sites
	this, typ := c.This, c.Argument(0)
	r.MoveFrame(s.emitValidate)
	if err := errors.ValidateString(r, typ, "type"); err != nil {
		return js.Value{}, err
	}
	r.MoveFrame(s.emitCount)
	f, own, err := m.method(this, m.str("listenerCount"), m.listenerCount)
	if err != nil {
		return js.Value{}, err
	}
	var had bool
	if own {
		n, err := m.countOf(this, typ)
		if err != nil {
			return js.Value{}, err
		}
		had = n > 0
	} else {
		n, err := m.call(f, this, "this.listenerCount", typ)
		if err != nil {
			return js.Value{}, err
		}
		x, err := n.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		had = x > 0
	}
	r.MoveFrame(s.emitDispatch)
	h, own, err := m.method(this, m.kHybridDispatch, m.hybridDispatch)
	if err != nil {
		return js.Value{}, err
	}
	if own {
		err = m.hybrid(this, c.Argument(1), typ, js.Value{})
	} else {
		_, err = m.call(h, this, "this[kHybridDispatch]", c.Argument(1), typ)
	}
	return r.Bool(had), err
}

// defineEventHandlerFn is node's defineEventHandler(emitter, name, event = name): an on<name>
// accessor whose handler is the listener of an eventHandler wrapper the target adds once.
func (m *mod) defineEventHandlerFn(c js.FunctionCall) (js.Value, error) {
	r := m.r
	emitter, name := c.Argument(0), c.Argument(1)
	event := name
	if len(c.Arguments) > 2 && !c.Arguments[2].IsUndefined() {
		event = c.Arguments[2]
	}
	n, err := name.ToString()
	if err != nil {
		return js.Value{}, err
	}
	prop := "on" + n
	event = event.Keep()
	getSite := r.FrameSite("get "+prop, eventScript, 1121, 5)
	setSites := [...]js.FrameSite{r.FrameSite("set "+prop, eventScript, 1130, 5), r.FrameSite("set "+prop, eventScript, 1134, 34),
		r.FrameSite("set "+prop, eventScript, 1136, 30), r.FrameSite("set "+prop, eventScript, 1140, 34),
		r.FrameSite("set "+prop, eventScript, 1142, 27), r.FrameSite("set "+prop, eventScript, 1146, 12)}
	get, err := goutil.ScopedFunction(r, "get "+prop, 0, func(c js.FunctionCall) (js.Value, error) {
		var out js.Value
		return out, r.InFrame(getSite, c.This, func() error {
			if err := m.validateInternalField(c.This); err != nil {
				return err
			}
			wrapper, err := m.handlerOf(c.This, event)
			if err != nil {
				return err
			}
			out = m.null
			if !wrapper.IsNullish() {
				h, err := wrapper.GetProp(m.keys.handler)
				if err != nil {
					return err
				}
				if !h.IsNullish() {
					out = h
				}
			}
			return nil
		})
	})
	if err != nil {
		return js.Value{}, err
	}
	set, err := goutil.ScopedFunction(r, "set "+prop, 1, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.InFrame(setSites[0], c.This, func() error {
			return m.setHandler(c.This, event, c.Argument(0), setSites[1:])
		})
	})
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, emitter.DefineAccessorProperty(prop, get, set, true, true)
}

// validateInternalField is node's validateInternalField(this, kHandlers, 'EventTarget').
func (m *mod) validateInternalField(this js.Value) error {
	if !this.IsObject() || this.IsFunction() {
		return errors.ArgType(m.r, "this", []string{"EventTarget"}, this)
	}
	has, err := m.hasOwn.Call(js.Value{}, this, m.kHandlers)
	if err != nil {
		return err
	}
	if !has.ToBoolean() {
		return errors.ArgType(m.r, "this", []string{"EventTarget"}, this)
	}
	return nil
}

// handlerOf is this[kHandlers]?.get(event), the eventHandler wrapper of event's handler.
func (m *mod) handlerOf(this, event js.Value) (js.Value, error) {
	handlers, err := this.GetKey(m.kHandlers)
	if err != nil || handlers.IsNullish() {
		return js.Value{}, err
	}
	return m.mapGet(handlers, event, "this[kHandlers]?")
}

// setHandler is the on<name> setter's body: the handler swapped in the wrapper the target already
// has, or a wrapper added as a listener.
func (m *mod) setHandler(this, event, value js.Value, at []js.FrameSite) error {
	r := m.r
	if err := m.validateInternalField(this); err != nil {
		return err
	}
	wrapper, err := m.handlerOf(this, event)
	if err != nil {
		return err
	}
	if wrapper.ToBoolean() {
		handler := m.keys.handler.Value()
		old, err := goutil.Get(r, wrapper, handler)
		if err != nil {
			return err
		}
		if old.IsFunction() {
			r.MoveFrame(at[0])
			size, err := m.resize(this, event, -1)
			if err != nil {
				return err
			}
			r.MoveFrame(at[1])
			if old, err = goutil.Get(r, wrapper, handler); err != nil {
				return err
			}
			if err := m.callRemoveListener(this, size, event, old, false); err != nil {
				return err
			}
		}
		if err := goutil.Set(r, wrapper, handler, value); err != nil {
			return err
		}
		h, err := goutil.Get(r, wrapper, handler)
		if err != nil {
			return err
		}
		if h.IsFunction() {
			r.MoveFrame(at[2])
			size, err := m.resize(this, event, 1)
			if err != nil {
				return err
			}
			r.MoveFrame(at[3])
			if err := m.callNewListener(this, size, event, value, &listenerOptions{}); err != nil {
				return err
			}
		}
	} else {
		rec, hf, err := m.record(ehCount, brandHandler)
		if err != nil {
			return err
		}
		if wrapper, err = m.eventHandlerTemplate.New(rec); err != nil {
			return err
		}
		if err := hf.Set(ehWrapper, wrapper); err != nil {
			return err
		}
		if err := wrapper.SetProp(m.keys.handler, value); err != nil {
			return err
		}
		r.MoveFrame(at[4])
		if err := m.addOn(this, event, wrapper, &listenerOptions{}, nil); err != nil {
			return err
		}
	}
	handlers, err := this.GetKey(m.kHandlers)
	if err != nil {
		return err
	}
	return m.mapSet(handlers, event, wrapper, "this[kHandlers]")
}

// resize is this[kEvents].get(event).size += by, returning the new size.
func (m *mod) resize(this, event js.Value, by int) (int, error) {
	root, err := m.rootOf(this, event)
	if err != nil {
		return 0, err
	}
	if !root.IsObject() {
		return 0, m.r.ThrowTypeError("Cannot read properties of undefined (reading 'size')")
	}
	return m.addSize(root, by)
}

// runEventHandler is node's eventHandler(...args): the handler, while it is a function, applied to
// this and args.
func (m *mod) runEventHandler(c js.FunctionCall) (js.Value, error) {
	wrapper := c.Data.Fields().Get(ehWrapper)
	h, err := wrapper.GetProp(m.keys.handler)
	if err != nil || !h.IsFunction() {
		return js.Value{}, err
	}
	if h, err = wrapper.GetProp(m.keys.handler); err != nil {
		return js.Value{}, err
	}
	args, err := m.r.NewArray(c.Arguments...)
	if err != nil {
		return js.Value{}, err
	}
	var out js.Value
	return out, m.r.InFrame(m.sites.eventHandler, c.This, func() (err error) {
		out, err = m.reflectApply.Call(js.Value{}, h, c.This, args)
		return err
	})
}

// IsEventTarget is node's isEventTarget(obj): obj?.constructor?.[kIsEventTarget].
func IsEventTarget(r *js.Runtime, obj js.Value) (bool, error) {
	m, err := modOf(r)
	if err != nil {
		return false, err
	}
	return m.isEventTarget(obj)
}

// Listeners is events.getEventListeners(target, type) for an EventTarget: its listeners of type, a
// weak one's function as its WeakRef derefs it.
func Listeners(r *js.Runtime, target, typ js.Value) ([]js.Value, error) {
	m, err := modOf(r)
	if err != nil {
		return nil, err
	}
	events, err := goutil.Get(r, target, m.kEvents)
	if err != nil {
		return nil, err
	}
	root, err := m.mapGet(events, typ, "emitterOrTarget[kEvents]")
	if err != nil {
		return nil, err
	}
	if _, ok := fieldsOf(root, tyCount, brandType); !ok {
		return nil, nil
	}
	var out []js.Value
	for handler := root.Fields().Get(tyNext); handler.IsObject(); handler = handler.Fields().Get(liNext) {
		listener := handler.Fields().Get(liListener)
		if listener.IsUndefined() {
			break
		}
		if !listener.IsNullish() {
			deref, err := listener.Get("deref")
			if err != nil {
				return nil, err
			}
			if deref.ToBoolean() {
				if listener, err = m.call(deref, listener, "handler.listener.deref"); err != nil {
					return nil, err
				}
			}
		}
		out = append(out, listener)
	}
	return out, nil
}
