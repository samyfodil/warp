package http

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// ihttpMod is node's "internal/http" (lib/internal/http.js): the symbols the outgoing message's
// fields use, the Date header's cache and the trace hooks.
type ihttpMod struct {
	r                         *js.Runtime
	dateCtor, setUnrefTimeout js.Value
	resetCache                js.Value
	cache                     js.Value
	enabled, trace            js.Value
	begin, end, category      js.Value
	traceEventID              float64
	toUTCString, getMillis    js.PropKey
}

type ihttpKey struct{}

func init() {
	builtin.RegisterInternal("internal/http", loadIHTTP)
}

// ihttpOf is the runtime's internal/http, loaded.
func ihttpOf(r *js.Runtime) (*ihttpMod, error) {
	if m, ok := r.Data(ihttpKey{}).(*ihttpMod); ok {
		return m, nil
	}
	if _, err := builtin.Require(r, "internal/http"); err != nil {
		return nil, err
	}
	m, _ := r.Data(ihttpKey{}).(*ihttpMod)
	return m, nil
}

func loadIHTTP(r *js.Runtime, module js.Value) error {
	m := &ihttpMod{r: r}
	timers, err := builtin.Require(r, "internal/timers")
	if err != nil {
		return err
	}
	consts, err := builtin.Require(r, "internal/constants")
	if err != nil {
		return err
	}
	binding, err := builtin.Binding(r, "trace_events")
	if err != nil {
		return err
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	symbol, err := prim.Get("Symbol")
	if err != nil {
		return err
	}
	getEnabled, err := binding.Get("getCategoryEnabledBuffer")
	if err != nil {
		return err
	}
	for _, g := range []struct {
		dst *js.Value
		o   js.Value
		key string
	}{
		{&m.dateCtor, prim, "Date"}, {&m.setUnrefTimeout, timers, "setUnrefTimeout"},
		{&m.trace, binding, "trace"}, {&m.begin, consts, "CHAR_LOWERCASE_B"}, {&m.end, consts, "CHAR_LOWERCASE_E"},
	} {
		if *g.dst, err = g.o.Get(g.key); err != nil {
			return err
		}
		*g.dst = g.dst.Keep()
	}
	if m.toUTCString, err = r.PropKey("toUTCString"); err != nil {
		return err
	}
	if m.getMillis, err = r.PropKey("getMilliseconds"); err != nil {
		return err
	}
	if m.category, err = r.ToValue("node,node.http"); err != nil {
		return err
	}
	m.category = m.category.Keep()
	node, err := r.ToValue("node.http")
	if err != nil {
		return err
	}
	if m.enabled, err = getEnabled.Call(js.Value{}, node); err != nil {
		return err
	}
	m.enabled = m.enabled.Keep()
	if m.resetCache, err = r.NewFunction("resetCache", func(js.FunctionCall) (js.Value, error) {
		m.cache = js.Value{}
		return js.Value{}, nil
	}); err != nil {
		return err
	}
	m.resetCache = m.resetCache.Keep()
	r.SetData(ihttpKey{}, m)

	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, name := range []string{"kOutHeaders", "kNeedDrain"} {
		desc, err := r.ToValue(name)
		if err != nil {
			return err
		}
		sym, err := symbol.Call(js.Value{}, desc)
		if err != nil {
			return err
		}
		if err := exports.Set(name, sym); err != nil {
			return err
		}
	}
	for _, f := range []struct {
		name string
		fn   js.Func
	}{
		{"utcDate", m.utcDateJS}, {"traceBegin", m.traceBeginJS}, {"traceEnd", m.traceEndJS},
		{"getNextTraceEventId", m.nextTraceIDJS}, {"isTraceHTTPEnabled", m.enabledJS},
	} {
		fn, err := goutil.LentFunction(r, f.name, 0, f.fn)
		if err != nil {
			return err
		}
		if err := exports.Set(f.name, fn); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

// utcDate is node's utcDate(): the Date header's value, made once a second.
func (m *ihttpMod) utcDate() (js.Value, error) {
	if m.cache.Runtime() != nil {
		return m.cache, nil
	}
	d, err := m.r.New(m.dateCtor)
	if err != nil {
		return js.Value{}, err
	}
	s, err := invoke(m.r, d, m.toUTCString)
	if err != nil {
		return js.Value{}, err
	}
	m.cache = s.Keep()
	ms, err := invoke(m.r, d, m.getMillis)
	if err != nil {
		return js.Value{}, err
	}
	n, err := ms.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.setUnrefTimeout.Call(js.Value{}, m.resetCache, m.r.Number(1000-n))
	return m.cache, err
}

func (m *ihttpMod) utcDateJS(js.FunctionCall) (js.Value, error) { return m.utcDate() }

func (m *ihttpMod) traceBeginJS(c js.FunctionCall) (js.Value, error) { return m.traceWith(m.begin, c) }

func (m *ihttpMod) traceEndJS(c js.FunctionCall) (js.Value, error) { return m.traceWith(m.end, c) }

func (m *ihttpMod) traceWith(phase js.Value, c js.FunctionCall) (js.Value, error) {
	return m.trace.Call(js.Value{}, append([]js.Value{phase, m.category}, c.Arguments...)...)
}

func (m *ihttpMod) nextTraceIDJS(js.FunctionCall) (js.Value, error) {
	m.traceEventID++
	return m.r.Number(m.traceEventID), nil
}

// traceEnabled is isTraceHTTPEnabled(): whether node.http's trace category is on.
func (m *ihttpMod) traceEnabled() (bool, error) {
	v, err := m.enabled.GetIndex(0)
	if err != nil {
		return false, err
	}
	n, err := v.ToNumber()
	return n > 0, err
}

func (m *ihttpMod) enabledJS(js.FunctionCall) (js.Value, error) {
	on, err := m.traceEnabled()
	return m.r.Bool(on), err
}
