package eventtarget

import (
	"sync"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// node's class Listener (lib/internal/event_target.js) is a listener record's prototype. Go reads a
// record's fields; its own keys (next, previous, listener, flags, callback) mirror them, as node's
// object has them, for whoever inspects it.

// handleEventCallback is the callback node makes for a listener object: async (...args) => { if
// (listener.handleEvent) await ReflectApply(listener.handleEvent, listener, args); }.
var handleEventCallback = sync.OnceValues(func() (*js.Program, error) {
	return js.Compile(js.InternalScript, "(ReflectApply) => (listener) => async (...args) => {\n"+
		"  if (listener.handleEvent)\n    await ReflectApply(listener.handleEvent, listener, args);\n};")
})

func (m *mod) setupListener() error {
	r := m.r
	m.listenerTemplate = r.NewObjectTemplate()
	for _, k := range []string{"next", "previous", "listener", "flags", "callback"} {
		if err := m.listenerTemplate.Set(m.str(k), m.null); err != nil {
			return err
		}
	}
	p, err := handleEventCallback()
	if err != nil {
		return err
	}
	factory, err := r.RunProgram(p)
	if err != nil {
		return err
	}
	callback, err := factory.Call(js.Value{}, m.reflectApply)
	if err != nil {
		return err
	}
	m.handleEventCallback = callback.Keep()
	ctor, err := goutil.Class(r, "Listener", 10, r.NewScopedFunction, m.constructListener)
	if err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	for _, g := range []struct {
		name string
		bit  int
	}{{"once", flagOnce}, {"capture", flagCapture}, {"passive", flagPassive}, {"isNodeStyleListener", flagNodeStyle},
		{"weak", flagWeak}, {"resistStopPropagation", flagResist}} {
		bit := g.bit
		if err := m.defineAccessor(proto, g.name, false, func(c js.FunctionCall) (js.Value, error) {
			flags, err := m.listenerFlags(c.This)
			return r.Bool(flags&bit != 0), err
		}, nil); err != nil {
			return err
		}
	}
	if err := m.defineAccessor(proto, "removed", false, func(c js.FunctionCall) (js.Value, error) {
		flags, err := m.listenerFlags(c.This)
		return r.Bool(flags&flagRemoved != 0), err
	}, func(c js.FunctionCall) (js.Value, error) {
		flags, err := m.listenerFlags(c.This)
		if err != nil {
			return js.Value{}, err
		}
		if c.Argument(0).ToBoolean() {
			flags |= flagRemoved
		} else {
			flags &^= flagRemoved
		}
		return js.Value{}, m.setListenerFlags(c.This, flags)
	}); err != nil {
		return err
	}
	if _, err := m.defineMethod(proto, "same", "same", 2, false, func(c js.FunctionCall) (js.Value, error) {
		same, err := m.sameListener(c.This, c.Argument(0), c.Argument(1))
		return r.Bool(same), err
	}); err != nil {
		return err
	}
	if _, err := m.defineMethod(proto, "remove", "remove", 0, false, func(c js.FunctionCall) (js.Value, error) {
		if _, ok := fieldsOf(c.This, liCount, brandListener); ok {
			return js.Value{}, m.removeRecord(c.This)
		}
		return js.Value{}, m.removeListenerObject(c.This)
	}); err != nil {
		return err
	}
	m.listenerProto = proto.Keep()
	return nil
}

// listenerRecord is a record of node's Listener: a Listener whose own keys hold previous, listener,
// flags and callback (next undefined), its fields the same.
func (m *mod) listenerRecord(previous, listener js.Value, flags int, callback js.Value) (js.Value, js.Fields, error) {
	rec, err := m.listenerTemplate.NewInstanceWith(m.listenerProto, js.Value{}, previous, listener, m.r.Number(float64(flags)), callback)
	if err != nil {
		return js.Value{}, js.Fields{}, err
	}
	if err := rec.SetInternalFieldCount(liCount); err != nil {
		return js.Value{}, js.Fields{}, err
	}
	f := rec.Fields()
	f.SetNumber(liBrand, brandListener)
	f.SetNumber(liFlags, float64(flags))
	if err := f.Set(liPrevious, previous); err != nil {
		return js.Value{}, js.Fields{}, err
	}
	if err := f.Set(liListener, listener); err != nil {
		return js.Value{}, js.Fields{}, err
	}
	return rec, f, f.Set(liCallback, callback)
}

// listenerFlags is this.flags, a record's from its fields.
func (m *mod) listenerFlags(this js.Value) (int, error) {
	if f, ok := fieldsOf(this, liCount, brandListener); ok {
		return flagsOf(f, liFlags), nil
	}
	v, err := this.GetProp(m.keys.flags)
	if err != nil {
		return 0, err
	}
	n, err := v.ToInt32()
	return int(n), err
}

// setListenerFlags is this.flags = flags.
func (m *mod) setListenerFlags(this js.Value, flags int) error {
	if f, ok := fieldsOf(this, liCount, brandListener); ok {
		f.SetNumber(liFlags, float64(flags))
	}
	return this.SetProp(m.keys.flags, m.r.Number(float64(flags)))
}

// sameListener is Listener.prototype.same(listener, capture).
func (m *mod) sameListener(this, listener, capture js.Value) (bool, error) {
	if f, ok := fieldsOf(this, liCount, brandListener); ok {
		if !capture.IsBool() {
			return false, nil
		}
		return m.same(f, listener, capture.ToBoolean())
	}
	weak, err := this.Get("weak")
	if err != nil {
		return false, err
	}
	mine, err := this.GetProp(m.keys.listener)
	if err != nil {
		return false, err
	}
	if weak.ToBoolean() {
		deref, err := mine.Get("deref")
		if err != nil {
			return false, err
		}
		if mine, err = m.r.Call(deref, mine); err != nil {
			return false, err
		}
	}
	if !mine.StrictEquals(listener) {
		return false, nil
	}
	mineCapture, err := this.GetProp(m.keys.capture)
	return mineCapture.StrictEquals(capture), err
}

// removeListenerObject is Listener.prototype.remove() of an object that is not a record.
func (m *mod) removeListenerObject(this js.Value) error {
	prev, err := this.GetProp(m.keys.previous)
	if err != nil {
		return err
	}
	if !prev.IsUndefined() {
		next, err := this.GetProp(m.keys.next)
		if err != nil {
			return err
		}
		if err := prev.SetProp(m.keys.next, next); err != nil {
			return err
		}
	}
	next, err := this.GetProp(m.keys.next)
	if err != nil {
		return err
	}
	if !next.IsUndefined() {
		if prev, err = this.GetProp(m.keys.previous); err != nil {
			return err
		}
		if err := next.SetProp(m.keys.previous, prev); err != nil {
			return err
		}
	}
	if err := this.Set("removed", true); err != nil {
		return err
	}
	weak, err := this.Get("weak")
	if err != nil || !weak.ToBoolean() {
		return err
	}
	registry, err := m.weakListeners()
	if err != nil {
		return err
	}
	_, err = m.registryUnregister.Call(js.Value{}, registry, this)
	return err
}

// constructListener is new Listener(eventTarget, eventType, previous, listener, once, capture,
// passive, isNodeStyleListener, weak, resistStopPropagation) from JS: the object it makes is no
// record, and no target's.
func (m *mod) constructListener(c js.FunctionCall) (js.Value, error) {
	r, this := m.r, c.This
	target, typ, previous, listener := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
	if err := this.SetProp(m.keys.next, js.Value{}); err != nil {
		return js.Value{}, err
	}
	if !previous.IsUndefined() {
		if err := previous.SetProp(m.keys.next, this); err != nil {
			return js.Value{}, err
		}
	}
	if err := this.SetProp(m.keys.previous, previous); err != nil {
		return js.Value{}, err
	}
	if err := this.SetProp(m.keys.listener, listener); err != nil {
		return js.Value{}, err
	}
	flags := 0
	for i, bit := range []int{flagOnce, flagCapture, flagPassive, flagNodeStyle, flagWeak, flagResist} {
		if c.Argument(4 + i).ToBoolean() {
			flags |= bit
		}
	}
	if err := this.SetProp(m.keys.flags, r.Number(float64(flags))); err != nil {
		return js.Value{}, err
	}
	if err := this.Set("removed", false); err != nil {
		return js.Value{}, err
	}
	weak, err := this.Get("weak")
	if err != nil {
		return js.Value{}, err
	}
	switch {
	case weak.ToBoolean():
		ref, err := r.New(m.weakRefCtor, listener)
		if err != nil {
			return js.Value{}, err
		}
		if err := this.SetProp(m.keys.callback, ref); err != nil {
			return js.Value{}, err
		}
		registry, err := m.weakListeners()
		if err != nil {
			return js.Value{}, err
		}
		targetRef, err := r.New(m.weakRefCtor, target)
		if err != nil {
			return js.Value{}, err
		}
		held, err := m.newData(targetRef, this, typ)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := m.registryRegister.Call(js.Value{}, registry, listener, held, this); err != nil {
			return js.Value{}, err
		}
		if _, err := m.weakMapSet.Call(js.Value{}, m.weakRetainers, c.Argument(8), listener); err != nil {
			return js.Value{}, err
		}
		cb, err := this.GetProp(m.keys.callback)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, this.SetProp(m.keys.listener, cb)
	case listener.IsFunction():
		if err := this.SetProp(m.keys.callback, listener); err != nil {
			return js.Value{}, err
		}
	default:
		cb, err := m.handleEventCallback.Call(js.Value{}, listener)
		if err != nil {
			return js.Value{}, err
		}
		if err := this.SetProp(m.keys.callback, cb); err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, this.SetProp(m.keys.listener, listener)
}
