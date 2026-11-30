package fetch

import (
	"strconv"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
)

// MessageEvent is undici's, which node exposes: an Event (node's event_target.js) carrying its
// MessageEventInit dictionary in a private slot.

var eventInit = js.NewPrivate("MessageEvent eventInit")

const meCtor = "MessageEvent constructor"

func (s *state) defineMessageEvent() error {
	r := s.r
	et, err := builtin.Require(r, "internal/event_target")
	if err != nil {
		return err
	}
	event, err := et.Get("Event")
	if err != nil {
		return err
	}
	c, err := webidl.NewSubclass(r, "MessageEvent", "_MessageEvent", 1, event, func(call js.FunctionCall) (js.Value, error) {
		if err := argCount(r, call, 1, meCtor); err != nil {
			return js.Value{}, err
		}
		typ, err := s.domString(call.Argument(0), meCtor, "type")
		if err != nil {
			return js.Value{}, err
		}
		init := call.Argument(1)
		if len(call.Arguments) < 2 || init.IsUndefined() {
			if init, err = r.NewObject(); err != nil {
				return js.Value{}, err
			}
		}
		dict, err := s.messageEventInit(init, meCtor, "eventInitDict")
		if err != nil {
			return js.Value{}, err
		}
		return s.newMessageEvent(call.NewTarget, typ, dict)
	})
	if err != nil {
		return err
	}
	s.messageEventClass, s.eventCtor = c, event
	field := func(name string) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			d, err := s.eventInitOf(call.This)
			if err != nil {
				return js.Value{}, err
			}
			return d.Get(name)
		}
	}
	for _, name := range []string{"data", "origin", "lastEventId", "source"} {
		if err := c.Attribute(name, field(name), nil); err != nil {
			return err
		}
	}
	if err := c.Attribute("ports", func(call js.FunctionCall) (js.Value, error) {
		d, err := s.eventInitOf(call.This)
		if err != nil {
			return js.Value{}, err
		}
		ports, err := d.Get("ports")
		if err != nil || !ports.IsObject() {
			return ports, err
		}
		frozen, err := s.isFrozen.Call(js.Value{}, ports)
		if err != nil || frozen.ToBoolean() {
			return ports, err
		}
		_, err = s.freeze.Call(js.Value{}, ports)
		return ports, err
	}, nil); err != nil {
		return err
	}
	return c.Method("initMessageEvent", 1, func(call js.FunctionCall) (js.Value, error) {
		if _, err := s.eventInitOf(call.This); err != nil {
			return js.Value{}, err
		}
		if err := argCount(r, call, 1, "MessageEvent.initMessageEvent"); err != nil {
			return js.Value{}, err
		}
		init, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		defaults := []any{false, false, nil, "", "", nil, nil}
		for i, name := range []string{"bubbles", "cancelable", "data", "origin", "lastEventId", "source", "ports"} {
			v := call.Argument(i + 1)
			if v.IsUndefined() {
				if name == "ports" {
					v, err = r.NewArray()
				} else {
					v, err = r.ToValue(defaults[i])
				}
				if err != nil {
					return js.Value{}, err
				}
			}
			if err := init.Set(name, v); err != nil {
				return js.Value{}, err
			}
		}
		return r.New(c.Ctor, call.Argument(0), init)
	})
}

// newMessageEvent is super(type, dict) with new.target newTarget, then the dictionary kept and the
// event marked uncloneable.
func (s *state) newMessageEvent(newTarget js.Value, typ string, dict js.Value) (js.Value, error) {
	ev, err := s.r.Construct(s.eventCtor, newTarget, s.val(typ), dict)
	if err != nil {
		return js.Value{}, err
	}
	if err := s.markUncloneable(ev); err != nil {
		return js.Value{}, err
	}
	return ev, ev.SetPrivate(eventInit, dict)
}

// createFastMessageEvent is undici's: a MessageEvent over init itself, unconverted, its absent members
// filled in.
func (s *state) createFastMessageEvent(call js.FunctionCall) (js.Value, error) {
	r := s.r
	typ, init := call.Argument(0), call.Argument(1)
	ev, err := r.Construct(s.eventCtor, s.messageEventClass.Ctor, typ, init)
	if err != nil {
		return js.Value{}, err
	}
	if err := s.markUncloneable(ev); err != nil {
		return js.Value{}, err
	}
	for _, m := range []struct {
		name string
		def  any
	}{{"data", nil}, {"origin", ""}, {"lastEventId", ""}, {"source", nil}, {"ports", nil}} {
		v, err := init.Get(m.name)
		if err != nil {
			return js.Value{}, err
		}
		if !v.IsNullish() {
			continue
		}
		if m.name == "ports" {
			v, err = r.NewArray()
		} else {
			v, err = r.ToValue(m.def)
		}
		if err != nil {
			return js.Value{}, err
		}
		if err := init.Set(m.name, v); err != nil {
			return js.Value{}, err
		}
	}
	return ev, ev.SetPrivate(eventInit, init)
}

// eventInitOf is the brand check and the private read of an attribute: an instance of MessageEvent
// by its prototype chain, and one MessageEvent constructed.
func (s *state) eventInitOf(this js.Value) (js.Value, error) {
	ok, err := s.r.InstanceOf(this, s.messageEventClass.Ctor)
	if err != nil {
		return js.Value{}, err
	}
	if !ok {
		return js.Value{}, illegalInvocation(s.r)
	}
	if !this.HasPrivate(eventInit) {
		return js.Value{}, webidl.Throw(s.r, "TypeError", "Cannot read private member #eventInit from an object whose class did not declare it")
	}
	return this.GetPrivate(eventInit)
}

// markUncloneable is node's markAsUncloneable: structuredClone refuses the object.
func (s *state) markUncloneable(o js.Value) error {
	util, err := builtin.Binding(s.r, "util")
	if err != nil {
		return err
	}
	syms, err := util.Get("privateSymbols")
	if err != nil {
		return err
	}
	sym, err := syms.Get("transfer_mode_private_symbol")
	if err != nil {
		return err
	}
	return o.SetKey(sym, s.val(0))
}

// messageEventInit is undici's MessageEventInit dictionary converter (EventInit's members first).
func (s *state) messageEventInit(v js.Value, prefix, argument string) (js.Value, error) {
	r := s.r
	dict, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if v.IsNullish() {
		return dict, nil
	}
	if !v.IsObject() {
		str, err := v.ToString()
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, typeError(r, prefix, "Expected "+str+" to be one of: Null, Undefined, Object.")
	}
	for _, name := range []string{"bubbles", "cancelable", "composed"} {
		x, err := v.Get(name)
		if err != nil {
			return js.Value{}, err
		}
		if err := dict.Set(name, s.val(x.ToBoolean())); err != nil {
			return js.Value{}, err
		}
	}
	data, err := v.Get("data")
	if err != nil {
		return js.Value{}, err
	}
	if data.IsUndefined() {
		data = s.val(nil)
	}
	if err := dict.Set("data", data); err != nil {
		return js.Value{}, err
	}
	for _, name := range []string{"origin", "lastEventId"} {
		x, err := v.Get(name)
		if err != nil {
			return js.Value{}, err
		}
		str := ""
		if !x.IsUndefined() {
			if str, err = s.domString(x, prefix, argument+"."+name); err != nil {
				return js.Value{}, err
			}
			if name == "origin" {
				str = webidl.ToWellFormed(str)
			}
		}
		if err := dict.Set(name, s.val(str)); err != nil {
			return js.Value{}, err
		}
	}
	source, err := v.Get("source")
	if err != nil {
		return js.Value{}, err
	}
	if source.IsNullish() {
		source = s.val(nil)
	} else if err := s.messagePort(source, prefix, argument+".source"); err != nil {
		return js.Value{}, err
	}
	if err := dict.Set("source", source); err != nil {
		return js.Value{}, err
	}
	ports, err := v.Get("ports")
	if err != nil {
		return js.Value{}, err
	}
	seq, err := s.portSequence(ports, prefix, argument+".ports")
	if err != nil {
		return js.Value{}, err
	}
	return dict, dict.Set("ports", seq)
}

// portSequence is sequence<MessagePort>, an undefined value the empty sequence.
func (s *state) portSequence(v js.Value, prefix, argument string) (js.Value, error) {
	r := s.r
	seq, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	if v.IsUndefined() {
		return seq, nil
	}
	if !v.IsObject() {
		return js.Value{}, typeError(r, prefix, argument+" ("+s.stringify(v)+") is not iterable.")
	}
	iterSym, err := r.Symbol("iterator")
	if err != nil {
		return js.Value{}, err
	}
	method, err := v.GetKey(iterSym)
	if err != nil {
		return js.Value{}, err
	}
	var it, next js.Value
	if method.IsFunction() {
		if it, err = method.Call(v); err != nil {
			return js.Value{}, err
		}
		if next, err = it.Get("next"); err != nil {
			return js.Value{}, err
		}
	}
	if !next.IsFunction() {
		return js.Value{}, typeError(r, prefix, argument+" is not iterable.")
	}
	push, err := seq.Get("push")
	if err != nil {
		return js.Value{}, err
	}
	for i := 0; ; i++ {
		res, err := next.Call(it)
		if err != nil {
			return js.Value{}, err
		}
		done, err := res.Get("done")
		if err != nil {
			return js.Value{}, err
		}
		if done.ToBoolean() {
			return seq, nil
		}
		x, err := res.Get("value")
		if err != nil {
			return js.Value{}, err
		}
		if err := s.messagePort(x, prefix, argument+"["+strconv.Itoa(i)+"]"); err != nil {
			return js.Value{}, err
		}
		if _, err := push.Call(seq, x); err != nil {
			return js.Value{}, err
		}
	}
}

// messagePort is undici's interface converter for MessagePort.
func (s *state) messagePort(v js.Value, prefix, argument string) error {
	io, err := builtin.Require(s.r, "internal/worker/io")
	if err != nil {
		return err
	}
	port, err := io.Get("MessagePort")
	if err != nil {
		return err
	}
	ok, err := s.r.InstanceOf(v, port)
	if err != nil || ok {
		return err
	}
	return typeError(s.r, prefix, "Expected "+argument+" (\""+s.stringify(v)+"\") to be an instance of MessagePort.")
}

// domString is undici's DOMString converter.
func (s *state) domString(v js.Value, prefix, argument string) (string, error) {
	if v.IsSymbol() {
		return "", typeError(s.r, prefix, argument+" is a symbol, which cannot be converted to a DOMString.")
	}
	return v.ToString()
}

// stringify is undici's webidl.util.Stringify.
func (s *state) stringify(v js.Value) string {
	switch {
	case v.IsObject():
		return webidl.Inspect(s.r, v)
	case v.IsString():
		return "\"" + v.String() + "\""
	}
	return s.r.NoSideEffectsToString(v)
}
