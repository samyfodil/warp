package process

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// signalListeners are lib/internal/process/signal.js's startListeningIfSignal and
// stopListeningIfSignal, process's 'newListener' and 'removeListener' listeners: the first listener
// for a signal's name starts a Signal handle (unreferenced) whose deliveries emit the signal on
// process, and the last one's removal closes it.
func (p *proc) signalListeners(b *builder) {
	if p.loop == nil {
		return
	}
	r := p.r
	wraps := map[string]js.Value{}
	start := b.jsFn("startListeningIfSignal", 1, func(call js.FunctionCall) (js.Value, error) {
		t := call.Argument(0)
		if !t.IsString() {
			return js.Value{}, nil
		}
		name := t.String()
		signum, ok := builtin.SignalNumber(name)
		if !ok {
			return js.Value{}, nil
		}
		if _, has := wraps[name]; has {
			return js.Value{}, nil
		}
		binding, err := builtin.Binding(r, "signal_wrap")
		if err != nil {
			return js.Value{}, err
		}
		ctor, err := binding.Get("Signal")
		if err != nil {
			return js.Value{}, err
		}
		wrap, err := r.New(ctor)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := p.call(wrap, "unref"); err != nil {
			return js.Value{}, err
		}
		emit, err := p.o.Get("emit")
		if err != nil {
			return js.Value{}, err
		}
		onsignal, err := p.call(emit, "bind", p.o, t, t)
		if err != nil {
			return js.Value{}, err
		}
		if err := wrap.Set("onsignal", onsignal); err != nil {
			return js.Value{}, err
		}
		num, err := r.ToValue(signum)
		if err != nil {
			return js.Value{}, err
		}
		res, err := p.call(wrap, "start", num)
		if err != nil {
			return js.Value{}, err
		}
		if res.ToBoolean() {
			if _, err := p.call(wrap, "close"); err != nil {
				return js.Value{}, err
			}
			errs, err := builtin.Require(r, "internal/errors")
			if err != nil {
				return js.Value{}, err
			}
			ex, err := errs.Get("ErrnoException")
			if err != nil {
				return js.Value{}, err
			}
			sc, err := r.ToValue("uv_signal_start")
			if err != nil {
				return js.Value{}, err
			}
			e, err := r.New(ex, res, sc)
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, r.Throw(e)
		}
		wraps[name] = wrap
		return js.Value{}, nil
	})
	stop := b.jsFn("stopListeningIfSignal", 1, func(call js.FunctionCall) (js.Value, error) {
		t := call.Argument(0)
		if !t.IsString() {
			return js.Value{}, nil
		}
		wrap, ok := wraps[t.String()]
		if !ok {
			return js.Value{}, nil
		}
		n, err := p.call(p.o, "listenerCount", t)
		if err != nil {
			return js.Value{}, err
		}
		if c, _ := n.ToNumber(); c != 0 {
			return js.Value{}, nil
		}
		if _, err := p.call(wrap, "close"); err != nil {
			return js.Value{}, err
		}
		delete(wraps, t.String())
		return js.Value{}, nil
	})
	for _, l := range []struct {
		event string
		fn    js.Value
	}{{"newListener", start}, {"removeListener", stop}} {
		if b.err != nil {
			return
		}
		ev, err := r.ToValue(l.event)
		if err == nil {
			_, err = p.call(p.o, "on", ev, l.fn)
		}
		b.err = err
	}
}

// call is v[method](...args).
func (p *proc) call(v js.Value, method string, args ...js.Value) (js.Value, error) {
	m, err := goGet(p.r, v, method)
	if err != nil {
		return js.Value{}, err
	}
	return p.r.Call(m, v, args...)
}
