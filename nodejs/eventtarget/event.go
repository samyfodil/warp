package eventtarget

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

// now is internal/perf/utils' now(): milliseconds since the process's time origin.
func now() float64 { return float64(nodehost.Hrtime()) / 1e6 }

// privateRead and privateWrite are V8's TypeErrors for a private member of an object whose class did
// not declare it.
func (m *mod) privateRead(name string) error {
	return m.r.ThrowTypeError("Cannot read private member %s from an object whose class did not declare it", name)
}

func (m *mod) privateWrite(name string) error {
	return m.r.ThrowTypeError("Cannot write private member %s to an object whose class did not declare it", name)
}

// isEvent is node's: typeof value?.[kType] === 'string'.
func (m *mod) isEvent(v js.Value) (bool, error) {
	if v.IsNullish() {
		return false, nil
	}
	t, err := v.GetKey(m.kType)
	return err == nil && t.IsString(), err
}

// checkEvent throws ERR_INVALID_THIS at site unless this is an event.
func (m *mod) checkEvent(this js.Value, site js.FrameSite) error {
	ok, err := m.isEvent(this)
	if err != nil || ok {
		return err
	}
	return m.r.InFrame(site, this, func() error { return errors.InvalidThis(m.r, "Event") })
}

// eventFields is this's #private fields for a member at at that reads (or writes) the field named
// name: ERR_INVALID_THIS for a this that is no event, V8's private-member TypeError for one that only
// inherits an event's keys.
func (m *mod) eventFields(this js.Value, at member, name string, write bool) (js.Fields, error) {
	if err := m.checkEvent(this, at.this); err != nil {
		return js.Fields{}, err
	}
	if f, ok := fieldsOf(this, evCount, brandEvent); ok {
		return f, nil
	}
	return js.Fields{}, m.r.InFrame(at.field, this, func() error {
		if write {
			return m.privateWrite(name)
		}
		return m.privateRead(name)
	})
}

// makeEvent gives this, a new Event, its fields and own keys.
func (m *mod) makeEvent(this, typ js.Value, flags int, time float64) error {
	if err := this.SetInternalFieldCount(evCount); err != nil {
		return err
	}
	f := this.Fields()
	f.SetNumber(evBrand, brandEvent)
	f.SetNumber(evFlags, float64(flags))
	f.SetNumber(evTime, time)
	ok, err := m.eventTemplate.Configure(this, typ, m.null, m.r.Bool(false))
	if err != nil || ok {
		return err
	}
	for _, kv := range [...]struct{ k, v js.Value }{{m.kType, typ}, {m.kTarget, m.null}, {m.kIsBeingDispatched, m.r.Bool(false)}} {
		if err := goutil.Set(m.r, this, kv.k, kv.v); err != nil {
			return err
		}
	}
	return nil
}

// newEvent is a new event of type typ made by the module itself, as new Event(typ) (a trusted one
// for kTrustEvent) or new CustomEvent(typ, { detail }) when custom.
func (m *mod) newEvent(typ js.Value, flags int, custom bool, detail js.Value) (js.Value, error) {
	time := now()
	var ev js.Value
	var err error
	if custom {
		if detail.IsUndefined() {
			detail = m.null
		}
		ev, err = m.customTemplate.NewInstanceWith(m.customProto, typ, m.null, m.r.Bool(false), detail)
	} else {
		ev, err = m.eventTemplate.NewInstanceWith(m.eventProto, typ, m.null, m.r.Bool(false))
	}
	if err != nil {
		return js.Value{}, err
	}
	if err := ev.SetInternalFieldCount(evCount); err != nil {
		return js.Value{}, err
	}
	f := ev.Fields()
	f.SetNumber(evBrand, brandEvent)
	f.SetNumber(evFlags, float64(flags))
	f.SetNumber(evTime, time)
	return ev, nil
}

// initEventObject is Event's constructor on this with args.
func (m *mod) initEventObject(this js.Value, args []js.Value) error {
	r, s := m.r, &m.sites
	time := now()
	return r.InFrame(s.newEvent, this, func() error {
		if len(args) == 0 {
			return errors.MissingArgs(r, "type")
		}
		typ := args[0]
		var options js.Value
		if len(args) > 1 {
			options = args[1]
		}
		flags := 0
		if !options.IsNullish() {
			r.MoveFrame(s.newEventValidate)
			if err := errors.ValidateObject(r, options, "options", 0); err != nil {
				return err
			}
			for _, o := range [...]struct {
				site js.FrameSite
				key  string
				flag int
			}{{s.newEventBubbles, "bubbles", evBubbles}, {s.newEventCancelable, "cancelable", evCancelable},
				{s.newEventComposed, "composed", evComposed}} {
				r.MoveFrame(o.site)
				v, err := options.Get(o.key)
				if err != nil {
					return err
				}
				if v.ToBoolean() {
					flags |= o.flag
				}
			}
		}
		if !typ.IsString() {
			r.MoveFrame(s.newEventType)
			t, err := typ.ToString()
			if err != nil {
				return err
			}
			typ = m.str(t)
		}
		if !options.IsNullish() {
			r.MoveFrame(s.newEventTrust)
			v, err := options.GetKey(m.kTrustEvent)
			if err != nil {
				return err
			}
			if v.ToBoolean() {
				flags |= evTrusted
			}
		}
		return m.makeEvent(this, typ, flags, time)
	})
}

// initCustomEvent is CustomEvent's constructor on this with args.
func (m *mod) initCustomEvent(this js.Value, args []js.Value) error {
	r, s := m.r, &m.sites
	return r.InFrame(s.newCustom, this, func() error {
		if len(args) == 0 {
			return errors.MissingArgs(r, "type")
		}
		options := m.emptyObject
		if len(args) > 1 && !args[1].IsUndefined() {
			options = args[1]
		}
		r.MoveFrame(s.customSuper)
		if err := m.initEventObject(this, []js.Value{args[0], options}); err != nil {
			return err
		}
		detail := m.null
		if !options.IsNullish() {
			r.MoveFrame(s.customDetail)
			d, err := options.Get("detail")
			if err != nil {
				return err
			}
			if !d.IsNullish() {
				detail = d
			}
		}
		return goutil.Set(r, this, m.kDetail, detail)
	})
}

func (m *mod) installEvent() error {
	r, s := m.r, &m.sites
	var err error
	if m.eventCtor, err = goutil.Class(r, "Event", 1, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.initEventObject(c.This, c.Arguments)
	}); err != nil {
		return err
	}
	m.eventCtor = m.eventCtor.Keep()
	if m.eventProto, err = m.eventCtor.Get("prototype"); err != nil {
		return err
	}
	m.eventProto = m.eventProto.Keep()
	p := m.eventProto
	if _, err := m.defineMethod(p, "initEvent", "initEvent", 1, true, m.initEventMethod); err != nil {
		return err
	}
	if _, err := m.defineMethod(p, "stopImmediatePropagation", "stopImmediatePropagation", 0, true, m.stopImmediatePropagation); err != nil {
		return err
	}
	if _, err := m.defineMethod(p, "preventDefault", "preventDefault", 0, true, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.setEventFlag(c.This, s.preventDf, "#defaultPrevented", evDefaultPrevented)
	}); err != nil {
		return err
	}
	target := func(site js.FrameSite, dispatching bool) js.Func {
		return func(c js.FunctionCall) (js.Value, error) {
			if err := m.checkEvent(c.This, site); err != nil {
				return js.Value{}, err
			}
			if dispatching {
				d, err := c.This.GetKey(m.kIsBeingDispatched)
				if err != nil || !d.ToBoolean() {
					return m.null, err
				}
			}
			return c.This.GetKey(m.kTarget)
		}
	}
	flag := func(at member, name string, get func(flags int) bool) js.Func {
		return func(c js.FunctionCall) (js.Value, error) {
			f, err := m.eventFields(c.This, at, name, false)
			if err != nil {
				return js.Value{}, err
			}
			return r.Bool(get(flagsOf(f, evFlags))), nil
		}
	}
	has := func(bit int) func(int) bool { return func(flags int) bool { return flags&bit != 0 } }
	for _, a := range []struct {
		name string
		get  js.Func
	}{
		{"target", target(s.target, false)},
		{"currentTarget", target(s.currentTarget, true)},
		{"srcElement", target(s.srcElement, false)},
		{"type", func(c js.FunctionCall) (js.Value, error) {
			if err := m.checkEvent(c.This, s.typ); err != nil {
				return js.Value{}, err
			}
			return c.This.GetKey(m.kType)
		}},
		{"cancelable", flag(s.cancelable, "#cancelable", has(evCancelable))},
		{"defaultPrevented", flag(s.defaultPrevented, "#cancelable", func(f int) bool {
			return f&evCancelable != 0 && f&evDefaultPrevented != 0
		})},
		{"timeStamp", func(c js.FunctionCall) (js.Value, error) {
			f, err := m.eventFields(c.This, s.timeStamp, "#timestamp", false)
			if err != nil {
				return js.Value{}, err
			}
			t, _ := f.Number(evTime)
			return r.Number(t), nil
		}},
	} {
		if err := m.defineAccessor(p, a.name, true, a.get, nil); err != nil {
			return err
		}
	}
	if _, err := m.defineMethod(p, "composedPath", "composedPath", 0, true, func(c js.FunctionCall) (js.Value, error) {
		if err := m.checkEvent(c.This, s.composedPath); err != nil {
			return js.Value{}, err
		}
		d, err := c.This.GetKey(m.kIsBeingDispatched)
		if err != nil {
			return js.Value{}, err
		}
		if !d.ToBoolean() {
			return r.NewArray()
		}
		t, err := c.This.GetKey(m.kTarget)
		if err != nil {
			return js.Value{}, err
		}
		return r.NewArray(t)
	}); err != nil {
		return err
	}
	for _, a := range []struct {
		name string
		get  js.Func
		set  js.Func
	}{
		{"returnValue", flag(s.returnValue, "#cancelable", func(f int) bool {
			return f&evCancelable == 0 || f&evDefaultPrevented == 0
		}), nil},
		{"bubbles", flag(s.bubbles, "#bubbles", has(evBubbles)), nil},
		{"composed", flag(s.composed, "#composed", has(evComposed)), nil},
		{"eventPhase", func(c js.FunctionCall) (js.Value, error) {
			if err := m.checkEvent(c.This, s.eventPhase); err != nil {
				return js.Value{}, err
			}
			d, err := c.This.GetKey(m.kIsBeingDispatched)
			if err != nil {
				return js.Value{}, err
			}
			if d.ToBoolean() {
				return r.Number(2), nil
			}
			return r.Number(0), nil
		}, nil},
		{"cancelBubble", flag(s.cancelBubble, "#propagationStopped", has(evPropagationStopped)),
			func(c js.FunctionCall) (js.Value, error) {
				if err := m.checkEvent(c.This, s.setCancelBubble.this); err != nil {
					return js.Value{}, err
				}
				if !c.Argument(0).ToBoolean() {
					return js.Value{}, nil
				}
				return js.Value{}, m.setEventFlag(c.This, s.setCancelBubble, "#propagationStopped", evPropagationStopped)
			}},
	} {
		if err := m.defineAccessor(p, a.name, true, a.get, a.set); err != nil {
			return err
		}
	}
	if m.stopPropagation, err = m.defineMethod(p, "stopPropagation", "stopPropagation", 0, true, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.setEventFlag(c.This, s.stopPropagation, "#propagationStopped", evPropagationStopped)
	}); err != nil {
		return err
	}
	m.stopPropagation = m.stopPropagation.Keep()
	isTrusted, err := r.NewScopedMethod("get isTrusted", 0, func(c js.FunctionCall) (js.Value, error) {
		f, ok := fieldsOf(c.This, evCount, brandEvent)
		return r.Bool(ok && flagsOf(f, evFlags)&evTrusted != 0), nil
	})
	if err != nil {
		return err
	}
	if err := p.DefineAccessorProperty("isTrusted", isTrusted, js.Value{}, true, false); err != nil {
		return err
	}
	if _, err := m.defineMethod(p, m.inspectCustom, symbolName(m.inspectCustom), 2, false, m.eventInspect); err != nil {
		return err
	}
	if err := p.DefineDataProperty(m.toStringTag, m.str("Event"), false, false, true); err != nil {
		return err
	}
	for i, name := range []string{"NONE", "CAPTURING_PHASE", "AT_TARGET", "BUBBLING_PHASE"} {
		if err := m.eventCtor.DefineDataProperty(name, r.Number(float64(i)), false, true, false); err != nil {
			return err
		}
	}
	return m.installCustomEvent()
}

func (m *mod) installCustomEvent() error {
	r, s := m.r, &m.sites
	var err error
	if m.customCtor, err = goutil.Class(r, "CustomEvent", 1, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.initCustomEvent(c.This, c.Arguments)
	}); err != nil {
		return err
	}
	m.customCtor = m.customCtor.Keep()
	if err := goutil.Extends(m.customCtor, m.eventCtor); err != nil {
		return err
	}
	if m.customProto, err = m.customCtor.Get("prototype"); err != nil {
		return err
	}
	m.customProto = m.customProto.Keep()
	if err := m.defineAccessor(m.customProto, "detail", true, func(c js.FunctionCall) (js.Value, error) {
		ok, err := m.isEvent(c.This)
		if err != nil {
			return js.Value{}, err
		}
		var d js.Value
		if ok {
			if d, err = c.This.GetKey(m.kDetail); err != nil {
				return js.Value{}, err
			}
		}
		if !ok || d.IsUndefined() {
			return js.Value{}, r.InFrame(s.getDetail, c.This, func() error { return errors.InvalidThis(r, "CustomEvent") })
		}
		return d, nil
	}, nil); err != nil {
		return err
	}
	return m.customProto.DefineDataProperty(m.toStringTag, m.str("CustomEvent"), false, false, true)
}

// setEventFlag is `this.#name = true` for a member at at, setting bit.
func (m *mod) setEventFlag(this js.Value, at member, name string, bit int) error {
	f, err := m.eventFields(this, at, name, true)
	if err != nil {
		return err
	}
	f.SetNumber(evFlags, float64(flagsOf(f, evFlags)|bit))
	return nil
}

// initEventMethod is Event.prototype.initEvent(type, bubbles = false, cancelable = false).
func (m *mod) initEventMethod(c js.FunctionCall) (js.Value, error) {
	r, s := m.r, &m.sites
	this := c.This
	return js.Value{}, r.InFrame(s.initEvent, this, func() error {
		if len(c.Arguments) == 0 {
			return errors.MissingArgs(r, "type")
		}
		r.MoveFrame(s.initEventRead)
		d, err := goutil.Get(r, this, m.kIsBeingDispatched)
		if err != nil || d.ToBoolean() {
			return err
		}
		typ := c.Arguments[0]
		if !typ.IsString() {
			r.MoveFrame(s.initEventType)
			t, err := typ.ToString()
			if err != nil {
				return err
			}
			typ = m.str(t)
		}
		if err := goutil.Set(r, this, m.kType, typ); err != nil {
			return err
		}
		f, ok := fieldsOf(this, evCount, brandEvent)
		if !ok {
			r.MoveFrame(s.initEventWrite)
			return m.privateWrite("#bubbles")
		}
		flags := flagsOf(f, evFlags) &^ (evBubbles | evCancelable)
		if c.Argument(1).ToBoolean() {
			flags |= evBubbles
		}
		if c.Argument(2).ToBoolean() {
			flags |= evCancelable
		}
		f.SetNumber(evFlags, float64(flags))
		return nil
	})
}

// stopImmediatePropagation is Event.prototype.stopImmediatePropagation: this.stopPropagation(), then
// this[kStop] = true.
func (m *mod) stopImmediatePropagation(c js.FunctionCall) (js.Value, error) {
	r, s := m.r, &m.sites
	this := c.This
	if err := m.checkEvent(this, s.stopImmediate); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, r.InFrame(s.stopImmediateCall, this, func() error {
		f, own, err := m.method(this, m.keys.stopPropagation.Value(), m.stopPropagation)
		if err != nil {
			return err
		}
		if own {
			if err := m.setEventFlag(this, s.stopPropagation, "#propagationStopped", evPropagationStopped); err != nil {
				return err
			}
		} else if _, err := m.call(f, this, "this.stopPropagation"); err != nil {
			return err
		}
		return goutil.Set(r, this, m.kStop, r.Bool(true))
	})
}

// eventInspect is Event.prototype[inspect.custom](depth, options).
func (m *mod) eventInspect(c js.FunctionCall) (js.Value, error) {
	r, s := m.r, &m.sites
	this := c.This
	if err := m.checkEvent(this, s.eventInspect); err != nil {
		return js.Value{}, err
	}
	var out js.Value
	return out, r.InFrame(s.eventInspect, this, func() error {
		name, err := m.constructorName(this)
		if err != nil {
			return err
		}
		if neg, err := lessThanZero(c.Argument(0)); err != nil || neg {
			out = m.str(name)
			return err
		}
		typ, err := this.GetKey(m.kType)
		if err != nil {
			return err
		}
		f, ok := fieldsOf(this, evCount, brandEvent)
		if !ok {
			r.MoveFrame(s.eventInspectRead)
			return m.privateRead("#defaultPrevented")
		}
		flags := flagsOf(f, evFlags)
		t, _ := f.Number(evTime)
		obj, err := r.NewObject()
		if err != nil {
			return err
		}
		for _, kv := range [...]struct {
			k string
			v js.Value
		}{{"type", typ}, {"defaultPrevented", r.Bool(flags&evDefaultPrevented != 0)},
			{"cancelable", r.Bool(flags&evCancelable != 0)}, {"timeStamp", r.Number(t)}} {
			if err := obj.Set(kv.k, kv.v); err != nil {
				return err
			}
		}
		out, err = m.inspectAs(name, obj, c.Argument(1), m.integerDepth)
		return err
	})
}
