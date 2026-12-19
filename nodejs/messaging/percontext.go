package messaging

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

func init() { builtin.RegisterInternal("internal/per_context/messageport", loadPerContext) }

// perContext is node's internal/per_context/messageport, whose emitMessage a port's messages
// reach its listeners through.
type perContext struct {
	r                             *js.Runtime
	l                             *goutil.Lib
	f                             *goutil.Frames
	kHybrid, kPorts, messageEvent js.Value
}

func loadPerContext(r *js.Runtime, module js.Value) error {
	p := &perContext{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/per_context/messageport")}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	symbolFor, err := prim.Get("SymbolFor")
	if err != nil {
		return err
	}
	for _, s := range []struct {
		dst *js.Value
		key string
	}{{&p.kHybrid, "nodejs.internal.kHybridDispatch"}, {&p.kPorts, "nodejs.internal.kCurrentlyReceivingPorts"}} {
		sym, err := symbolFor.Call(js.Value{}, p.l.Key(s.key))
		if err != nil {
			return err
		}
		*s.dst = sym.Keep()
	}
	if p.messageEvent, err = goutil.Class(r, "MessageEvent", 4, r.NewScopedFunction, p.newMessageEvent); err != nil {
		return err
	}
	p.messageEvent = p.messageEvent.Keep()
	emit, err := p.l.Function("", 3, p.emitMessage)
	if err != nil {
		return err
	}
	exports, err := p.l.Scope("emitMessage", emit)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// newMessageEvent is class MessageEvent's constructor(data, target, type, ports).
func (p *perContext) newMessageEvent(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return js.Value{}, p.f.Construct("MessageEvent", 8, 15, this, func() error {
		if err := p.l.Set(this, "data", c.Argument(0)); err != nil {
			return err
		}
		p.f.ConstructAt("MessageEvent", 9, 17)
		if err := p.l.Set(this, "target", c.Argument(1)); err != nil {
			return err
		}
		p.f.ConstructAt("MessageEvent", 10, 15)
		if err := p.l.Set(this, "type", c.Argument(2)); err != nil {
			return err
		}
		ports := c.Argument(3)
		if ports.IsNullish() {
			var err error
			if ports, err = p.r.NewArray(); err != nil {
				return err
			}
		}
		p.f.ConstructAt("MessageEvent", 11, 16)
		return p.l.Set(this, "ports", ports)
	})
}

// emitMessage(data, ports, type), called on the port: its hybrid dispatch, with
// kCurrentlyReceivingPorts set while that runs, or, when it has none, a MessageEvent to onmessage,
// or to onmessageerror for any type but "message".
func (p *perContext) emitMessage(c js.FunctionCall) (js.Value, error) {
	this, data, ports, typ := c.This, c.Argument(0), c.Argument(1), c.Argument(2)
	return p.l.In(p.f, "", 20, 18, this, js.Value{}, func(x *goutil.Run) js.Value {
		if x.GetK(20, 18, this, p.kHybrid).IsFunction() {
			x.SetK(21, 36, this, p.kPorts, ports)
			if x.Err != nil {
				return js.Value{}
			}
			x.CallK(23, 11, 28, this, p.kHybrid, "this[kHybridDispatch]", data, typ, js.Value{})
			if _, thrown := goutil.Thrown(x.Err); x.Err == nil || thrown {
				err := x.Err
				x.Err = nil
				x.SetK(25, 38, this, p.kPorts, js.Value{})
				x.Fail(err)
			}
			return js.Value{}
		}
		event := x.Construct(30, 17, p.messageEvent, data, this, typ, ports)
		h := &eventHandlers[0]
		if !typ.IsString() || typ.String() != "message" {
			h = &eventHandlers[1]
		}
		if x.Get(h.line, 21, this, h.name).IsFunction() {
			x.Invoke(h.line+1, 12, this, h.name, h.expr, event)
		}
		return js.Value{}
	})
}

// eventHandlers are the handlers emitMessage hands a MessageEvent, read at line:21 and called on the
// line after.
var eventHandlers = [2]struct {
	name, expr string
	line       int
}{{"onmessage", "this.onmessage", 32}, {"onmessageerror", "this.onmessageerror", 36}}
