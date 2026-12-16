package perf

import (
	"math"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

const timerifyScript = "node:internal/perf/timerify"

// timerifyMod is internal/perf/timerify. A timerified function is one of a constructor template
// whose data holds what node's closure does: fn, the histogram and the function itself.
type timerifyMod struct {
	fn, processComplete, bind, reflectConstruct, function js.Value
	template                                              *js.FunctionTemplate
	data                                                  literal // { fn, histogram, self }
	keys                                                  struct{ histogram, record, length, name, finally js.Value }

	validateFn, validateOptions, histogramRead, isHistogram, recordRead, invalid, lengthRead, nameRead js.FrameSite
	finallyRead, finallyRead2, bindName, bindCall, finallyCall                                         js.FrameSite
	// The timerified frame where it calls fn, reads fn.name and calls processComplete, the construct's
	// first.
	call, completeName, complete        [2]js.FrameSite
	record, newEntry, setIndex, enqueue js.FrameSite
}

func (m *mod) timerifyExport() (js.Value, error) {
	t, err := m.timerifier()
	if err != nil {
		return js.Value{}, err
	}
	return t.fn, nil
}

func (m *mod) timerifier() (*timerifyMod, error) {
	if m.timerify != nil {
		return m.timerify, nil
	}
	r := m.r
	if _, err := m.histograms(); err != nil {
		return nil, err
	}
	if _, err := m.entries(); err != nil {
		return nil, err
	}
	if _, err := m.observeExports(); err != nil {
		return nil, err
	}
	at := func(fn string, line, column int) js.FrameSite { return r.FrameSite(fn, timerifyScript, line, column) }
	callee := func(line, column int, construct bool) js.FrameSite {
		return r.CalleeFrameSite(timerifyScript, line, column, construct)
	}
	t := &timerifyMod{
		validateFn: at("timerify", 56, 3), validateOptions: at("timerify", 58, 3), histogramRead: at("timerify", 60, 5),
		isHistogram: at("timerify", 64, 9), recordRead: at("timerify", 64, 52), invalid: at("timerify", 65, 11),
		lengthRead: at("timerify", 96, 17), nameRead: at("timerify", 102, 31),
		finallyRead: callee(77, 44, false), finallyRead2: callee(78, 21, false), bindName: callee(82, 14, false),
		bindCall: callee(79, 9, false), finallyCall: callee(78, 28, false),
		call:         [2]js.FrameSite{callee(76, 7, false), callee(75, 7, true)},
		completeName: [2]js.FrameSite{callee(87, 24, false), callee(87, 24, true)},
		complete:     [2]js.FrameSite{callee(87, 5, false), callee(87, 5, true)},
		record:       at("processComplete", 40, 15), newEntry: at("processComplete", 42, 5),
		setIndex: at("processComplete", 50, 14), enqueue: at("processComplete", 52, 3),
	}
	var err error
	if t.data, err = m.literal("fn", "histogram", "self"); err != nil {
		return nil, err
	}
	t.keys.histogram, t.keys.record, t.keys.length = m.key("histogram"), m.key("record"), m.key("length")
	t.keys.name, t.keys.finally, t.function = m.key("name"), m.key("finally"), m.key("function")
	prim, err := builtin.Primordials(r)
	if err != nil {
		return nil, err
	}
	for _, p := range []struct {
		dst  *js.Value
		name string
	}{{&t.bind, "FunctionPrototypeBind"}, {&t.reflectConstruct, "ReflectConstruct"}} {
		if *p.dst, err = prim.Get(p.name); err != nil {
			return nil, err
		}
		*p.dst = p.dst.Keep()
	}
	if t.processComplete, err = goutil.ScopedFunction(r, "processComplete", 4, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.processComplete(c.This, c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3))
	}); err != nil {
		return nil, err
	}
	t.processComplete = t.processComplete.Keep()
	if t.template, err = r.NewConstructorTemplate("timerified", 0, m.callTimerified); err != nil {
		return nil, err
	}
	m.timerify = t
	if t.fn, err = goutil.ScopedFunction(r, "timerify", 1, func(c js.FunctionCall) (js.Value, error) {
		var out js.Value
		return out, r.InFrame(t.validateFn, c.This, func() (err error) {
			out, err = m.newTimerified(c.Argument(0), c.Argument(1))
			return err
		})
	}); err != nil {
		return nil, err
	}
	t.fn = t.fn.Keep()
	return t, nil
}

// newTimerified is timerify(fn, options = kEmptyObject)'s body, run in its frame.
func (m *mod) newTimerified(fn, options js.Value) (js.Value, error) {
	r, t := m.r, m.timerify
	if err := nerrors.ValidateFunction(r, fn, "fn"); err != nil {
		return js.Value{}, err
	}
	if options.IsUndefined() {
		options = m.emptyObject
	}
	r.MoveFrame(t.validateOptions)
	if err := nerrors.ValidateObject(r, options, "options", 0); err != nil {
		return js.Value{}, err
	}
	histogram, err := m.readAt(t.histogramRead, options, t.keys.histogram)
	if err != nil {
		return js.Value{}, err
	}
	if !histogram.IsUndefined() {
		r.MoveFrame(t.isHistogram)
		ok, err := m.isHistogram(histogram)
		if err != nil {
			return js.Value{}, err
		}
		if ok {
			record, err := m.readAt(t.recordRead, histogram, t.keys.record)
			if err != nil {
				return js.Value{}, err
			}
			ok = record.IsFunction()
		}
		if !ok {
			r.MoveFrame(t.invalid)
			return js.Value{}, nerrors.ArgType(r, "options.histogram", []string{"RecordableHistogram"}, histogram)
		}
	}
	data, err := m.object(t.data.t, fn, histogram, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	timerified, err := t.template.New(data)
	if err != nil {
		return js.Value{}, err
	}
	if err := data.SetKeyValue(t.data.keys[2], timerified); err != nil {
		return js.Value{}, err
	}
	length, err := m.readAt(t.lengthRead, fn, t.keys.length)
	if err != nil {
		return js.Value{}, err
	}
	name, err := m.readAt(t.nameRead, fn, t.keys.name)
	if err != nil {
		return js.Value{}, err
	}
	s, err := name.ToString()
	if err != nil {
		return js.Value{}, err
	}
	if err := timerified.DefineDataProperty("length", length, false, true, false); err != nil {
		return js.Value{}, err
	}
	return timerified, timerified.DefineDataProperty("name", m.str(goutil.Concat("timerified ", s)), false, true, false)
}

// callTimerified is a timerified function's body: fn called (or constructed) with the arguments, its
// time taken as an entry once done, which for a thenable is once it settles.
func (m *mod) callTimerified(c js.FunctionCall) (js.Value, error) {
	r, t := m.r, m.timerify
	var fields [3]js.Value
	for i, k := range t.data.keys {
		v, err := c.Data.GetKey(k)
		if err != nil {
			return js.Value{}, err
		}
		fields[i] = v
	}
	fn, histogram, self := fields[0], fields[1], fields[2]
	kind := 0
	if !c.NewTarget.IsUndefined() {
		kind = 1
	}
	now, _ := eventloop.Now().Number()
	start := r.Number(now)
	args, err := r.NewArray(c.Arguments...)
	if err != nil {
		return js.Value{}, err
	}
	var out js.Value
	return out, r.InFrameOf(t.call[kind], c.This, self, func() error {
		var result js.Value
		var err error
		if kind == 1 {
			result, err = t.reflectConstruct.Call(js.Value{}, fn, args, fn)
		} else {
			result, err = r.Call(fn, c.This, c.Arguments...)
		}
		if err != nil {
			return err
		}
		if kind == 0 && !result.IsNullish() {
			r.MoveFrame(t.finallyRead)
			finally, err := result.GetKey(t.keys.finally)
			if err != nil {
				return err
			}
			if finally.IsFunction() {
				r.MoveFrame(t.finallyRead2)
				if finally, err = result.GetKey(t.keys.finally); err != nil {
					return err
				}
				name, err := m.readAt(t.bindName, fn, t.keys.name)
				if err != nil {
					return err
				}
				r.MoveFrame(t.bindCall)
				done, err := t.bind.Call(js.Value{}, t.processComplete, result, name, start, args, histogram)
				if err != nil {
					return err
				}
				r.MoveFrame(t.finallyCall)
				if !finally.IsFunction() {
					return r.ThrowTypeError("result.finally is not a function")
				}
				out, err = r.Call(finally, result, done)
				return err
			}
		}
		name, err := m.readAt(t.completeName[kind], fn, t.keys.name)
		if err != nil {
			return err
		}
		r.MoveFrame(t.complete[kind])
		if err := m.processComplete(js.Value{}, name, start, args, histogram); err != nil {
			return err
		}
		out = result
		return nil
	})
}

// processComplete is processComplete(name, start, args, histogram): the duration since start recorded
// in the histogram, in nanoseconds, and enqueued as a 'function' entry whose detail and indices are
// the arguments.
func (m *mod) processComplete(this, name, start, args, histogram js.Value) error {
	r, t := m.r, m.timerify
	return r.InFrame(t.record, this, func() error {
		now, _ := eventloop.Now().Number()
		begin, err := start.ToNumber()
		if err != nil {
			return err
		}
		duration := now - begin
		if !histogram.IsUndefined() {
			record, err := goutil.Get(r, histogram, t.keys.record)
			if err != nil {
				return err
			}
			if !record.IsFunction() {
				return r.ThrowTypeError("histogram.record is not a function")
			}
			if _, err := r.Call(record, histogram, r.Number(math.Ceil(duration*1e6))); err != nil {
				return err
			}
		}
		r.MoveFrame(t.newEntry)
		entry, err := m.newNodeEntry(name, t.function, start, r.Number(duration), args)
		if err != nil {
			return err
		}
		n, err := args.Length()
		if err != nil {
			return err
		}
		r.MoveFrame(t.setIndex)
		for i := range int64(n) {
			v, err := args.GetIndex(i)
			if err != nil {
				return err
			}
			if err := entry.SetIndex(i, v); err != nil {
				return err
			}
		}
		r.MoveFrame(t.enqueue)
		return m.enqueue(entry)
	})
}
