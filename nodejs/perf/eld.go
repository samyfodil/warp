package perf

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
)

const eldScript = "node:internal/perf/event_loop_delay"

// eldExport is internal/perf/event_loop_delay: monitorEventLoopDelay, whose ELDHistogram is a
// Histogram over the binding's interval handle, started and stopped by enable and disable.
func (m *mod) eldExport() (js.Value, error) {
	if m.eld.IsObject() {
		return m.eld, nil
	}
	r := m.r
	h, err := m.histograms()
	if err != nil {
		return js.Value{}, err
	}
	at := func(fn string, line, column int) js.FrameSite { return r.FrameSite(fn, eldScript, line, column) }
	var kEnabled js.Value
	if err := m.symbols([]*js.Value{&kEnabled}, "kEnabled"); err != nil {
		return js.Value{}, err
	}
	newELD := r.ConstructFrameSite("ELDHistogram", eldScript, 42, 11)
	ctor, err := goutil.Subclass(r, "ELDHistogram", 1, h.ctor, r.NewScopedFunction, func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.illegal(newELD, js.Value{})
	})
	if err != nil {
		return js.Value{}, err
	}
	ctor = ctor.Keep()
	proto, err := prototypeOf(ctor)
	if err != nil {
		return js.Value{}, err
	}
	// toggle is enable (on) or disable at line: false when already so, else kEnabled set and
	// this[kHandle][method]() called.
	toggle := func(name, method string, line, checkColumn int, on bool) error {
		read, throw, check, assign := at(name, line+1, 13), at(name, line+2, 13), at(name, line+3, checkColumn), at(name, line+4, 20)
		handleRead, call, key := at(name, line+5, 9), at(name, line+5, 19), m.key(method)
		_, err := m.method(proto, name, name, 0, false, func(c js.FunctionCall) (js.Value, error) {
			var out js.Value
			return out, r.InFrame(read, c.This, func() error {
				v, err := goutil.Get(r, c.This, kEnabled)
				if err != nil {
					return err
				}
				if v.IsUndefined() {
					r.MoveFrame(throw)
					return nerrors.InvalidThis(r, "ELDHistogram")
				}
				if v, err = m.readAt(check, c.This, kEnabled); err != nil {
					return err
				}
				if v.ToBoolean() == on {
					out = r.Bool(false)
					return nil
				}
				r.MoveFrame(assign)
				if err := goutil.Set(r, c.This, kEnabled, r.Bool(on)); err != nil {
					return err
				}
				handle, err := m.readAt(handleRead, c.This, h.kHandle)
				if err != nil {
					return err
				}
				r.MoveFrame(call)
				f, err := goutil.Get(r, handle, key)
				if err != nil {
					return err
				}
				if !f.IsFunction() {
					return r.ThrowTypeError("this[kHandle].%s is not a function", method)
				}
				if _, err := r.Call(f, handle); err != nil {
					return err
				}
				out = r.Bool(true)
				return nil
			})
		})
		return err
	}
	if err := toggle("enable", "start", 48, 13, true); err != nil {
		return js.Value{}, err
	}
	if err := toggle("disable", "stop", 60, 14, false); err != nil {
		return js.Value{}, err
	}
	createELD, err := m.binding.Get("createELDHistogram")
	if err != nil {
		return js.Value{}, err
	}
	createELD = createELD.Keep()
	validate, read, check, construct := at("monitorEventLoopDelay", 77, 3), at("monitorEventLoopDelay", 79, 11),
		at("monitorEventLoopDelay", 80, 3), at("monitorEventLoopDelay", 82, 10)
	create, resolution := r.ConstructFrameSite("<anonymous>", eldScript, 86, 23), m.key("resolution")
	fn, err := goutil.ScopedFunction(r, "monitorEventLoopDelay", 0, func(c js.FunctionCall) (js.Value, error) {
		var out js.Value
		return out, r.InFrame(validate, js.Value{}, func() error {
			options := c.Argument(0)
			if options.IsUndefined() {
				options = m.emptyObject
			}
			if err := nerrors.ValidateObject(r, options, "options", 0); err != nil {
				return err
			}
			v, err := m.readAt(read, options, resolution)
			if err != nil {
				return err
			}
			if v.IsUndefined() {
				v = r.Number(10)
			}
			r.MoveFrame(check)
			if err := nerrors.ValidateIntegerIn(r, v, "options.resolution", 1, maxSafeInteger); err != nil {
				return err
			}
			r.MoveFrame(construct)
			o, err := r.NewObjectWithPrototype(proto)
			if err != nil {
				return err
			}
			if _, err := h.markTransferMode.Call(js.Value{}, o, r.Bool(true), r.Bool(false)); err != nil {
				return err
			}
			if err := o.SetKeyValue(kEnabled, r.Bool(false)); err != nil {
				return err
			}
			var handle js.Value
			if err := r.InFrame(create, o, func() (err error) {
				handle, err = createELD.Call(js.Value{}, v)
				return err
			}); err != nil {
				return err
			}
			if err := o.SetKeyValue(h.kHandle, handle); err != nil {
				return err
			}
			percentiles, err := r.New(m.safeMap)
			if err != nil {
				return err
			}
			out = o
			return o.SetKeyValue(h.kMap, percentiles)
		})
	})
	if err != nil {
		return js.Value{}, err
	}
	m.eld = fn.Keep()
	return m.eld, nil
}
