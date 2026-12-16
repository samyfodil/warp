package perf

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// nodeTimingNames are nodeTimingReadOnlyAttributes: the milestones a mark cannot be named, which
// measure reads from the node timing entry.
var nodeTimingNames = map[string]bool{
	"nodeStart": true, "v8Start": true, "environment": true, "loopStart": true, "loopExit": true, "bootstrapComplete": true,
}

// timingMod is internal/perf/usertiming.
type timingMod struct {
	kDetail                                        js.Value
	markCtor, markProto, measureCtor, measureProto js.Value
	// template is a mark's or measure's own keys, in the order its constructors assign them.
	template *js.ObjectTemplate
	// marks is markTimings, a SafeMap of a mark's name to its start time.
	marks           js.Value
	structuredClone js.Value
	exports         js.Value
}

func (m *mod) timingExports() (js.Value, error) {
	t, err := m.timing()
	if err != nil {
		return js.Value{}, err
	}
	return t.exports, nil
}

func (m *mod) timing() (*timingMod, error) {
	if m.ut != nil {
		return m.ut, nil
	}
	e, err := m.entries()
	if err != nil {
		return nil, err
	}
	if _, err := m.observing(); err != nil {
		return nil, err
	}
	r, s := m.r, &m.sites
	t := &timingMod{}
	if err := m.symbols([]*js.Value{&t.kDetail}, "kDetail"); err != nil {
		return nil, err
	}
	t.template = r.NewObjectTemplate()
	for _, k := range []js.Value{e.kName, e.kEntryType, e.kStartTime, e.kDuration, t.kDetail} {
		if err := t.template.Set(k, js.Value{}); err != nil {
			return nil, err
		}
	}
	if t.marks, err = r.New(m.safeMap); err != nil {
		return nil, err
	}
	t.marks = t.marks.Keep()
	transferable, err := builtin.Require(r, "internal/worker/js_transferable")
	if err != nil {
		return nil, err
	}
	if t.structuredClone, err = transferable.Get("structuredClone"); err != nil {
		return nil, err
	}
	t.structuredClone = t.structuredClone.Keep()

	if t.markCtor, err = goutil.Subclass(r, "PerformanceMark", 1, e.ctor, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		var out js.Value
		return out, r.InFrame(s.newMark, js.Value{}, func() (err error) {
			out, err = m.newMark(c.NewTarget, c.Arguments)
			return err
		})
	}); err != nil {
		return nil, err
	}
	t.markCtor = t.markCtor.Keep()
	if t.markProto, err = prototypeOf(t.markCtor); err != nil {
		return nil, err
	}
	if t.measureCtor, err = goutil.Subclass(r, "PerformanceMeasure", 0, e.ctor, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		if !c.Argument(0).StrictEquals(e.kSkipThrow) {
			return js.Value{}, r.InFrame(s.newMeasure, js.Value{}, func() error { return nerrors.ThrowNew(r, "", "ERR_ILLEGAL_CONSTRUCTOR") })
		}
		return r.Construct(e.ctor, c.NewTarget, c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4))
	}); err != nil {
		return nil, err
	}
	t.measureCtor = t.measureCtor.Keep()
	if t.measureProto, err = prototypeOf(t.measureCtor); err != nil {
		return nil, err
	}
	for _, p := range []struct {
		proto            js.Value
		class            string
		detail           js.FrameSite
		name, typ, start js.FrameSite
		duration         js.FrameSite
	}{
		{t.markProto, "PerformanceMark", s.markDetail, s.markJSONName, s.markJSONType, s.markJSONStart, s.markJSONDuration},
		{t.measureProto, "PerformanceMeasure", s.measureDetail, s.measureJSONName, s.measureJSONType, s.measureJSONStart, s.measureJSONDuration},
	} {
		if err := m.getter(p.proto, "detail", "detail", true, m.fieldGetter(p.detail, t.kDetail, p.class)); err != nil {
			return nil, err
		}
		reads := []js.FrameSite{p.name, p.typ, p.start, p.duration}
		if _, err := m.method(p.proto, "toJSON", "toJSON", 0, false, func(c js.FunctionCall) (js.Value, error) {
			return m.timingJSON(c.This, reads)
		}); err != nil {
			return nil, err
		}
		if err := m.tag(p.proto, p.class); err != nil {
			return nil, err
		}
	}

	clear, err := goutil.ScopedFunction(r, "clearMarkTimings", 1, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.clearMarkTimings(c.This, c.Argument(0))
	})
	if err != nil {
		return nil, err
	}
	mark, err := goutil.ScopedFunction(r, "mark", 2, func(c js.FunctionCall) (js.Value, error) {
		return m.mark(c.This, c.Argument(0), c.Argument(1))
	})
	if err != nil {
		return nil, err
	}
	measure, err := goutil.ScopedFunction(r, "measure", 3, func(c js.FunctionCall) (js.Value, error) {
		return m.measure(c.This, c.Argument(0), c.Argument(1), c.Argument(2))
	})
	if err != nil {
		return nil, err
	}
	m.ut = t
	if t.exports, err = m.exportsOf([]string{"PerformanceMark", "PerformanceMeasure", "clearMarkTimings", "mark", "measure"},
		t.markCtor, t.measureCtor, clear, mark, measure); err != nil {
		m.ut = nil
		return nil, err
	}
	return t, nil
}

// newMark is PerformanceMark's constructor for new.target newTarget, in its frame: the mark of
// args[0] at options' startTime, or now, holding a clone of options' detail.
func (m *mod) newMark(newTarget js.Value, args []js.Value) (js.Value, error) {
	r, s, t, e := m.r, &m.sites, m.ut, m.entry
	if len(args) == 0 {
		r.MoveFrame(s.markMissing)
		return js.Value{}, nerrors.MissingArgs(r, "name")
	}
	name, options := args[0], js.Value{}
	if len(args) > 1 {
		options = args[1]
	}
	if !name.IsString() {
		r.MoveFrame(s.markName)
		str, err := name.ToString()
		if err != nil {
			return js.Value{}, err
		}
		name = m.str(str)
	}
	if nodeTimingNames[name.String()] {
		r.MoveFrame(s.markReadOnly)
		return js.Value{}, nerrors.ArgValue(r, "name", name, "")
	}
	if !options.IsNullish() {
		r.MoveFrame(s.markOptions)
		if err := nerrors.ValidateObject(r, options, "options", 0); err != nil {
			return js.Value{}, err
		}
	}
	var start js.Value
	if !options.IsNullish() {
		r.MoveFrame(s.markStartRead)
		var err error
		if start, err = goutil.Get(r, options, m.str("startTime")); err != nil {
			return js.Value{}, err
		}
	}
	if start.IsNullish() {
		start = r.Number(now())
	}
	r.MoveFrame(s.markStart)
	if err := nerrors.ValidateNumber(r, start, "startTime", nil, nil); err != nil {
		return js.Value{}, err
	}
	if n, _ := start.ToNumber(); n < 0 {
		r.MoveFrame(s.markNegative)
		return js.Value{}, m.invalidTimestamp(start)
	}
	if err := t.marks.MapSet(name, start); err != nil {
		return js.Value{}, err
	}
	detail, err := m.detailOf(options, s.markDetailRead, s.markClone)
	if err != nil {
		return js.Value{}, err
	}
	r.MoveFrame(s.markSuper)
	if newTarget.StrictEquals(t.markCtor) {
		return t.template.NewInstanceWith(t.markProto, name, m.str("mark"), start, r.Number(0), detail)
	}
	mark, err := r.Construct(e.ctor, newTarget, e.kSkipThrow, name, m.str("mark"), start, r.Number(0))
	if err != nil {
		return js.Value{}, err
	}
	return mark, mark.SetKey(t.kDetail, detail)
}

// detailOf is `options?.detail` cloned with structuredClone, null for a nullish one.
func (m *mod) detailOf(options js.Value, read, clone js.FrameSite) (js.Value, error) {
	r := m.r
	var detail js.Value
	if !options.IsNullish() {
		r.MoveFrame(read)
		var err error
		if detail, err = goutil.Get(r, options, m.str("detail")); err != nil {
			return js.Value{}, err
		}
	}
	if detail.IsNullish() {
		return m.null, nil
	}
	r.MoveFrame(clone)
	return m.ut.structuredClone.Call(js.Value{}, detail)
}

// invalidTimestamp throws ERR_PERFORMANCE_INVALID_TIMESTAMP for t.
func (m *mod) invalidTimestamp(t js.Value) error {
	return nerrors.Throw(nerrors.New(m.r, "", "ERR_PERFORMANCE_INVALID_TIMESTAMP", t))
}

// timingJSON is a mark's or measure's toJSON(): { name, entryType, startTime, duration, detail } of
// this's getters and its kDetail.
func (m *mod) timingJSON(this js.Value, reads []js.FrameSite) (js.Value, error) {
	r := m.r
	vals := make([]js.Value, 5)
	keys := [...]string{"name", "entryType", "startTime", "duration"}
	if err := r.InFrame(reads[0], this, func() error {
		for i, k := range keys {
			r.MoveFrame(reads[i])
			v, err := goutil.Get(r, this, m.str(k))
			if err != nil {
				return err
			}
			vals[i] = v
		}
		var err error
		vals[4], err = this.GetKey(m.ut.kDetail)
		return err
	}); err != nil {
		return js.Value{}, err
	}
	return m.object(m.nodeObjectTemplate, vals...)
}

// mark is usertiming's mark(name, options): a mark made as `new PerformanceMark(name, options)`,
// enqueued and buffered.
func (m *mod) mark(this, name, options js.Value) (js.Value, error) {
	r, s := m.r, &m.sites
	var mark js.Value
	return mark, r.InFrame(s.mark, this, func() (err error) {
		if err := r.InFrame(s.newMark, js.Value{}, func() (err error) {
			mark, err = m.newMark(m.ut.markCtor, []js.Value{name, options})
			return err
		}); err != nil {
			return err
		}
		r.MoveFrame(s.markEnqueue)
		if err := m.enqueue(mark); err != nil {
			return err
		}
		r.MoveFrame(s.markBuffer)
		return m.bufferUserTiming(mark)
	})
}

// measure is usertiming's measure(name, startOrMeasureOptions, endMark).
func (m *mod) measure(this, name, options, endMark js.Value) (js.Value, error) {
	r, s, t := m.r, &m.sites, m.ut
	var measure js.Value
	return measure, r.InFrame(s.measureName, this, func() error {
		if err := nerrors.ValidateString(r, name, "name"); err != nil {
			return err
		}
		r.MoveFrame(s.measureCalc)
		start, duration, err := m.startDuration(options, endMark)
		if err != nil {
			return err
		}
		detail, err := m.detailOf(options, s.measureDetailRead, s.measureClone)
		if err != nil {
			return err
		}
		if measure, err = t.template.NewInstanceWith(t.measureProto, name, m.str("measure"), start, duration, detail); err != nil {
			return err
		}
		r.MoveFrame(s.measureEnqueue)
		if err := m.enqueue(measure); err != nil {
			return err
		}
		r.MoveFrame(s.measureBuffer)
		return m.bufferUserTiming(measure)
	})
}

// startDuration is calculateStartDuration(startOrMeasureOptions, endMark): the measure's start and
// duration.
func (m *mod) startDuration(options, endMark js.Value) (start, duration js.Value, err error) {
	r, s := m.r, &m.sites
	return start, duration, r.InFrame(s.calc, js.Value{}, func() error {
		if options.IsNullish() {
			options = r.Number(0)
		}
		var optStart, optEnd, optDuration js.Value
		valid := false
		if options.IsObject() && !options.IsFunction() {
			for _, rd := range []struct {
				site js.FrameSite
				dst  *js.Value
				key  string
			}{{s.calcStart, &optStart, "start"}, {s.calcEnd, &optEnd, "end"}, {s.calcDuration, &optDuration, "duration"}} {
				r.MoveFrame(rd.site)
				v, err := goutil.Get(r, options, m.str(rd.key))
				if err != nil {
					return err
				}
				*rd.dst = v
			}
			valid = !optStart.IsUndefined() || !optEnd.IsUndefined()
		}
		if valid {
			if !endMark.IsUndefined() {
				r.MoveFrame(s.calcEndMark)
				return nerrors.ThrowNew(r, "", "ERR_PERFORMANCE_MEASURE_INVALID_OPTIONS", "endMark must not be specified")
			}
			if !optStart.IsUndefined() && !optEnd.IsUndefined() && !optDuration.IsUndefined() {
				r.MoveFrame(s.calcAll)
				return nerrors.ThrowNew(r, "", "ERR_PERFORMANCE_MEASURE_INVALID_OPTIONS",
					"Must not have options.start, options.end, and options.duration specified")
			}
		}
		var end js.Value
		var err error
		switch {
		case !endMark.IsUndefined():
			r.MoveFrame(s.calcGetEndMark)
			end, err = m.getMark(endMark)
		case valid && !optEnd.IsUndefined():
			r.MoveFrame(s.calcGetEnd)
			end, err = m.getMark(optEnd)
		case valid && !optStart.IsUndefined() && !optDuration.IsUndefined():
			r.MoveFrame(s.calcGetStart)
			var a, b js.Value
			if a, err = m.getMark(optStart); err != nil {
				return err
			}
			r.MoveFrame(s.calcGetDuration)
			if b, err = m.getMark(optDuration); err != nil {
				return err
			}
			end, err = goutil.Add(r, a, b)
		default:
			end = r.Number(now())
		}
		if err != nil {
			return err
		}
		switch {
		case options.IsString():
			r.MoveFrame(s.calcGetOptions)
			start, err = m.getMark(options)
		case valid && !optStart.IsUndefined():
			r.MoveFrame(s.calcGetStart2)
			start, err = m.getMark(optStart)
		case valid && !optDuration.IsUndefined() && !end.IsUndefined():
			r.MoveFrame(s.calcGetDuration2)
			var d js.Value
			if d, err = m.getMark(optDuration); err != nil {
				return err
			}
			start, err = goutil.Sub(r, end, d)
		default:
			start = r.Number(0)
		}
		if err != nil {
			return err
		}
		duration, err = goutil.Sub(r, end, start)
		return err
	})
}

// getMark is getMark(name): undefined for undefined, a timestamp for a number, a node timing
// milestone for its name, else the time of the mark of that name.
func (m *mod) getMark(name js.Value) (js.Value, error) {
	r, s := m.r, &m.sites
	if name.IsUndefined() {
		return name, nil
	}
	if name.IsNumber() {
		if n, _ := name.ToNumber(); n < 0 {
			return js.Value{}, r.InFrame(s.getMarkNegative, js.Value{}, func() error { return m.invalidTimestamp(name) })
		}
		return name, nil
	}
	if !name.IsString() {
		if err := r.InFrame(s.getMarkString, js.Value{}, func() error {
			str, err := name.ToString()
			name = m.str(str)
			return err
		}); err != nil {
			return js.Value{}, err
		}
	}
	if nodeTimingNames[name.String()] {
		nt, err := m.nodeTimingEntry()
		if err != nil {
			return js.Value{}, err
		}
		var v js.Value
		return v, r.InFrame(s.getMarkNodeTiming, js.Value{}, func() (err error) {
			v, err = goutil.Get(r, nt, name)
			return err
		})
	}
	ts, err := m.ut.marks.MapGet(name)
	if err != nil {
		return js.Value{}, err
	}
	if ts.IsUndefined() {
		return js.Value{}, r.InFrame(s.getMarkMissing, js.Value{}, func() error {
			return nerrors.Throw(m.lazyDOMException.Call(js.Value{}, m.str(`The "`+name.String()+`" performance mark has not been set`), m.str("SyntaxError")))
		})
	}
	return ts, nil
}

// clearMarkTimings is clearMarkTimings(name): the time of the mark of that name forgotten, or every
// mark's for undefined.
func (m *mod) clearMarkTimings(this, name js.Value) error {
	r, s, t := m.r, &m.sites, m.ut
	if name.IsUndefined() {
		return t.marks.MapClear()
	}
	if !name.IsString() {
		if err := r.InFrame(s.clearMarkString, this, func() error {
			str, err := name.ToString()
			name = m.str(str)
			return err
		}); err != nil {
			return err
		}
	}
	if nodeTimingNames[name.String()] {
		return r.InFrame(s.clearMarkReadOnly, this, func() error { return nerrors.ArgValue(r, "name", name, "") })
	}
	_, err := t.marks.MapDelete(name)
	return err
}
