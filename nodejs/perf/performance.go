package perf

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// perfMod is internal/perf/performance.
type perfMod struct {
	brand                 js.Value // kPerformanceBrand
	ctor, proto, instance js.Value
	event, eventInit      js.Value // Event, and { [kTrustEvent]: true }
	convertToInt          js.Value
	// The literals of [inspect.custom] ({ nodeTiming, timeOrigin }) and toJSON (and eventLoopUtilization).
	inspectTemplate, jsonTemplate *js.ObjectTemplate
	exports                       js.Value
}

func (m *mod) performanceExports() (js.Value, error) {
	p, err := m.performance()
	if err != nil {
		return js.Value{}, err
	}
	return p.exports, nil
}

func (m *mod) performance() (*perfMod, error) {
	if m.perf != nil {
		return m.perf, nil
	}
	if _, err := m.timing(); err != nil {
		return nil, err
	}
	o := m.observer
	r, s := m.r, &m.sites
	p := &perfMod{inspectTemplate: r.NewObjectTemplate(), jsonTemplate: r.NewObjectTemplate()}
	if err := m.symbols([]*js.Value{&p.brand}, "performance"); err != nil {
		return nil, err
	}
	for i, k := range []string{"nodeTiming", "timeOrigin", "eventLoopUtilization"} {
		if i < 2 {
			if err := p.inspectTemplate.Set(m.str(k), js.Value{}); err != nil {
				return nil, err
			}
		}
		if err := p.jsonTemplate.Set(m.str(k), js.Value{}); err != nil {
			return nil, err
		}
	}
	required := map[string]js.Value{}
	for _, id := range []string{"internal/event_target", "internal/perf/resource_timing", "internal/perf/event_loop_utilization",
		"internal/perf/timerify", "internal/webidl"} {
		v, err := builtin.Require(r, id)
		if err != nil {
			return nil, err
		}
		required[id] = v
	}
	nodeTiming, err := m.nodeTimingEntry()
	if err != nil {
		return nil, err
	}
	et := required["internal/event_target"]
	var eventTarget, initEventTarget, defineEventHandler, kTrustEvent js.Value
	for _, x := range []struct {
		dst  *js.Value
		from js.Value
		name string
	}{
		{&eventTarget, et, "EventTarget"}, {&p.event, et, "Event"}, {&kTrustEvent, et, "kTrustEvent"},
		{&initEventTarget, et, "initEventTarget"}, {&defineEventHandler, et, "defineEventHandler"},
		{&p.convertToInt, required["internal/webidl"], "convertToInt"},
	} {
		if *x.dst, err = x.from.Get(x.name); err != nil {
			return nil, err
		}
	}
	p.event, p.convertToInt = p.event.Keep(), p.convertToInt.Keep()
	if p.eventInit, err = r.NewObject(); err != nil {
		return nil, err
	}
	if err := p.eventInit.SetKey(kTrustEvent, r.Bool(true)); err != nil {
		return nil, err
	}
	p.eventInit = p.eventInit.Keep()

	if p.ctor, err = goutil.Subclass(r, "Performance", 0, eventTarget, r.NewScopedFunction, func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.illegal(s.newPerformance, js.Value{})
	}); err != nil {
		return nil, err
	}
	p.ctor = p.ctor.Keep()
	if p.proto, err = prototypeOf(p.ctor); err != nil {
		return nil, err
	}
	m.perf = p
	if err := m.installPerformance(p, nodeTiming, required); err != nil {
		m.perf = nil
		return nil, err
	}
	if _, err := r.Call(defineEventHandler, js.Value{}, p.proto, m.str("resourcetimingbufferfull")); err != nil {
		m.perf = nil
		return nil, err
	}
	if p.instance, err = r.NewObjectWithPrototype(p.proto); err != nil {
		m.perf = nil
		return nil, err
	}
	if _, err := r.Call(initEventTarget, js.Value{}, p.instance); err != nil {
		m.perf = nil
		return nil, err
	}
	if err := p.instance.SetKey(p.brand, r.Bool(true)); err != nil {
		m.perf = nil
		return nil, err
	}
	p.instance = p.instance.Keep()
	full, err := goutil.ScopedFunction(r, "dispatchBufferFull", 1, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.dispatchBufferFull(c.Argument(0))
	})
	if err != nil {
		m.perf = nil
		return nil, err
	}
	o.dispatchBufferFull = full.Keep()
	if p.exports, err = m.exportsOf([]string{"Performance", "performance"}, p.ctor, p.instance); err != nil {
		m.perf = nil
		return nil, err
	}
	return p, nil
}

// installPerformance puts Performance's methods on its prototype, as its class body and node's
// ObjectDefineProperties of it do.
func (m *mod) installPerformance(p *perfMod, nodeTiming js.Value, required map[string]js.Value) error {
	r, s := m.r, &m.sites
	proto := p.proto
	if _, err := m.method(proto, m.inspectCustom, "[nodejs.util.inspect.custom]", 2, false, func(c js.FunctionCall) (js.Value, error) {
		this := c.This
		return m.customInspect(s.perfInspect, this, c.Argument(0), c.Argument(1), func() (string, error) {
			return "Performance", nil
		}, func() (js.Value, error) {
			r.MoveFrame(s.perfInspectNodeTiming)
			nt, err := goutil.Get(r, this, m.str("nodeTiming"))
			if err != nil {
				return js.Value{}, err
			}
			r.MoveFrame(s.perfInspectTimeOrigin)
			origin, err := goutil.Get(r, this, m.str("timeOrigin"))
			if err != nil {
				return js.Value{}, err
			}
			return m.object(p.inspectTemplate, nt, origin)
		})
	}); err != nil {
		return err
	}
	// in runs fn in the frame of a method at site once this is a Performance.
	in := func(site js.FrameSite, this js.Value, fn func() error) error {
		if err := m.internalField(site, this, p.brand, "Performance"); err != nil {
			return err
		}
		return r.InFrame(site, this, fn)
	}
	// toString is `${v}` at site, v as is when it is a string.
	toString := func(site js.FrameSite, v js.Value) (js.Value, error) {
		if v.IsString() {
			return v, nil
		}
		r.MoveFrame(site)
		str, err := v.ToString()
		return m.str(str), err
	}
	clear := func(typ string, validate, conv, call js.FrameSite) js.Func {
		kind := m.str(typ)
		return func(c js.FunctionCall) (js.Value, error) {
			n := c.Argument(0)
			return js.Value{}, in(validate, c.This, func() (err error) {
				if !n.IsUndefined() {
					if n, err = toString(conv, n); err != nil {
						return err
					}
				}
				if typ == "mark" {
					r.MoveFrame(s.perfClearMarkTimings)
					if err := m.clearMarkTimings(js.Value{}, n); err != nil {
						return err
					}
				}
				r.MoveFrame(call)
				return m.clearEntries(kind, n)
			})
		}
	}
	methods := []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"clearMarks", 0, clear("mark", s.perfClearMarks, s.perfClearMarksName, s.perfClearMarksBuffer)},
		{"clearMeasures", 0, clear("measure", s.perfClearMeasures, s.perfClearMeasuresName, s.perfClearMeasuresBuffer)},
		{"clearResourceTimings", 0, clear("resource", s.perfClearResources, s.perfClearResourcesName, s.perfClearResourcesBuffer)},
		{"getEntries", 0, func(c js.FunctionCall) (js.Value, error) {
			var out js.Value
			return out, in(s.perfGetEntries, c.This, func() (err error) {
				r.MoveFrame(s.perfGetEntriesCall)
				out, err = m.filterBuffers(js.Value{}, js.Value{})
				return err
			})
		}},
		{"getEntriesByName", 1, func(c js.FunctionCall) (js.Value, error) {
			var out js.Value
			return out, in(s.perfByName, c.This, func() error {
				if len(c.Arguments) == 0 {
					r.MoveFrame(s.perfByNameMissing)
					return nerrors.MissingArgs(r, "name")
				}
				name, err := toString(s.perfByNameName, c.Argument(0))
				if err != nil {
					return err
				}
				typ := c.Argument(1)
				if !typ.IsUndefined() {
					if typ, err = toString(s.perfByNameType, typ); err != nil {
						return err
					}
				}
				r.MoveFrame(s.perfByNameCall)
				out, err = m.filterBuffers(name, typ)
				return err
			})
		}},
		{"getEntriesByType", 1, func(c js.FunctionCall) (js.Value, error) {
			var out js.Value
			return out, in(s.perfByType, c.This, func() error {
				if len(c.Arguments) == 0 {
					r.MoveFrame(s.perfByTypeMissing)
					return nerrors.MissingArgs(r, "type")
				}
				typ, err := toString(s.perfByTypeType, c.Argument(0))
				if err != nil {
					return err
				}
				r.MoveFrame(s.perfByTypeCall)
				out, err = m.filterBuffers(js.Value{}, typ)
				return err
			})
		}},
		{"mark", 1, func(c js.FunctionCall) (js.Value, error) {
			var out js.Value
			return out, in(s.perfMark, c.This, func() (err error) {
				if len(c.Arguments) == 0 {
					r.MoveFrame(s.perfMarkMissing)
					return nerrors.MissingArgs(r, "name")
				}
				options := c.Argument(1)
				if options.IsUndefined() {
					options = m.emptyObject
				}
				r.MoveFrame(s.perfMarkCall)
				out, err = m.mark(js.Value{}, c.Argument(0), options)
				return err
			})
		}},
		{"measure", 1, func(c js.FunctionCall) (js.Value, error) {
			var out js.Value
			return out, in(s.perfMeasure, c.This, func() (err error) {
				if len(c.Arguments) == 0 {
					r.MoveFrame(s.perfMeasureMissing)
					return nerrors.MissingArgs(r, "name")
				}
				options := c.Argument(1)
				if options.IsUndefined() {
					options = m.emptyObject
				}
				r.MoveFrame(s.perfMeasureCall)
				out, err = m.measure(js.Value{}, c.Argument(0), options, c.Argument(2))
				return err
			})
		}},
	}
	for _, f := range methods {
		if _, err := m.method(proto, f.name, f.name, f.length, true, f.fn); err != nil {
			return err
		}
	}
	brand := p.brand.Raw()
	now, err := r.NewFastMethod("now", 0, func(c js.FastCall) (js.Raw, bool) {
		this := c.This()
		if !this.IsObject() || this.IsFunction() {
			return js.Raw{}, false
		}
		if has, ok := r.HasOwnProperty(this, brand); !ok || !has {
			return js.Raw{}, false
		}
		return eventloop.Now(), true
	}, func(c js.RawCall) (js.Raw, error) {
		this, err := c.Value(c.This())
		if err != nil {
			return js.Raw{}, err
		}
		if err := m.internalField(s.perfNow, this, p.brand, "Performance"); err != nil {
			return js.Raw{}, err
		}
		return eventloop.Now(), nil
	})
	if err != nil {
		return err
	}
	if err := proto.DefineDataProperty("now", now, true, true, true); err != nil {
		return err
	}
	if _, err := m.method(proto, "setResourceTimingBufferSize", "setResourceTimingBufferSize", 1, true, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, in(s.perfSetSize, c.This, func() error {
			if len(c.Arguments) == 0 {
				r.MoveFrame(s.perfSetSizeMissing)
				return nerrors.MissingArgs(r, "maxSize")
			}
			r.MoveFrame(s.perfSetSizeConvert)
			size, err := r.Call(p.convertToInt, js.Value{}, m.str("maxSize"), c.Argument(0), r.Number(32))
			if err != nil {
				return err
			}
			m.observer.limit = size.Keep()
			return nil
		})
	}); err != nil {
		return err
	}
	if err := m.getter(proto, "timeOrigin", "timeOrigin", true, func(c js.FunctionCall) (js.Value, error) {
		if err := m.internalField(s.perfTimeOrigin, c.This, p.brand, "Performance"); err != nil {
			return js.Value{}, err
		}
		t, err := m.timeOrigin()
		return r.Number(t), err
	}); err != nil {
		return err
	}
	if _, err := m.method(proto, "toJSON", "toJSON", 0, true, func(c js.FunctionCall) (js.Value, error) {
		this := c.This
		vals := make([]js.Value, 3)
		if err := in(s.perfToJSON, this, func() (err error) {
			r.MoveFrame(s.perfToJSONNodeTiming)
			if vals[0], err = goutil.Get(r, this, m.str("nodeTiming")); err != nil {
				return err
			}
			r.MoveFrame(s.perfToJSONTimeOrigin)
			if vals[1], err = goutil.Get(r, this, m.str("timeOrigin")); err != nil {
				return err
			}
			r.MoveFrame(s.perfToJSONELU)
			vals[2], err = m.callMethod(this, "eventLoopUtilization")
			return err
		}); err != nil {
			return js.Value{}, err
		}
		return m.object(p.jsonTemplate, vals...)
	}); err != nil {
		return err
	}
	if err := m.tag(proto, "Performance"); err != nil {
		return err
	}
	elu, err := required["internal/perf/event_loop_utilization"].Get("eventLoopUtilization")
	if err != nil {
		return err
	}
	markResourceTiming, err := required["internal/perf/resource_timing"].Get("markResourceTiming")
	if err != nil {
		return err
	}
	for _, d := range []struct {
		key string
		v   js.Value
	}{{"eventLoopUtilization", elu}, {"nodeTiming", nodeTiming}, {"markResourceTiming", markResourceTiming},
		{"timerify", required["internal/perf/timerify"]}} {
		if err := proto.DefineDataProperty(d.key, d.v, true, false, true); err != nil {
			return err
		}
	}
	return nil
}

// dispatchBufferFull is performance.js' dispatchBufferFull(type): a trusted Event of type dispatched
// on performance.
func (m *mod) dispatchBufferFull(typ js.Value) error {
	r, s, p := m.r, &m.sites, m.perf
	return r.InFrame(s.perfFullEvent, js.Value{}, func() error {
		event, err := r.New(p.event, typ, p.eventInit)
		if err != nil {
			return err
		}
		r.MoveFrame(s.perfFullDispatch)
		_, err = m.callMethod(p.instance, "dispatchEvent", event)
		return err
	})
}

// hooksExports is perf_hooks.
func (m *mod) hooksExports() (js.Value, error) {
	if m.hooks.IsObject() {
		return m.hooks, nil
	}
	p, err := m.performance()
	if err != nil {
		return js.Value{}, err
	}
	r := m.r
	vals := []js.Value{p.ctor, m.entry.ctor, m.ut.markCtor, m.ut.measureCtor, m.observer.ctor, m.observer.listCtor}
	for _, x := range []struct{ id, name string }{
		{"internal/perf/resource_timing", "PerformanceResourceTiming"}, {"internal/perf/event_loop_delay", ""},
		{"internal/histogram", "createHistogram"},
	} {
		v, err := builtin.Require(r, x.id)
		if err != nil {
			return js.Value{}, err
		}
		if x.name != "" {
			if v, err = v.Get(x.name); err != nil {
				return js.Value{}, err
			}
		}
		vals = append(vals, v)
	}
	vals = append(vals, p.instance)
	hooks, err := m.exportsOf([]string{"Performance", "PerformanceEntry", "PerformanceMark", "PerformanceMeasure",
		"PerformanceObserver", "PerformanceObserverEntryList", "PerformanceResourceTiming", "monitorEventLoopDelay",
		"createHistogram", "performance"}, vals...)
	if err != nil {
		return js.Value{}, err
	}
	constants, err := m.binding.Get("constants")
	if err != nil {
		return js.Value{}, err
	}
	if err := hooks.DefineDataProperty("constants", constants, false, true, false); err != nil {
		return js.Value{}, err
	}
	m.hooks = hooks
	return hooks, nil
}
