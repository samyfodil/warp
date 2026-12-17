// Package perf is node's lib/perf_hooks.js, lib/internal/histogram.js and lib/internal/perf/*.js
// (v23.11.1) in Go: the performance timeline (PerformanceEntry and its kinds, the observers and the
// buffers), user timing, resource timing, node timing, timerify, the event loop's utilization and
// delay monitor, the histograms and the Performance object.
//
// What node keeps in module variables and #private fields is Go's: an observer's callback, buffer and
// entry types are its internal fields; the observers connected and pending, the timeline buffers and
// the marks' times are the module's. A property node keys by a symbol stays a property.
package perf

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

func init() {
	for _, m := range []struct {
		id   string
		load func(m *mod) (js.Value, error)
	}{
		{"internal/perf/utils", (*mod).utilsExports},
		{"internal/perf/performance_entry", (*mod).entryExports},
		{"internal/perf/observe", (*mod).observeExports},
		{"internal/perf/usertiming", (*mod).timingExports},
		{"internal/perf/nodetiming", (*mod).nodeTimingEntry},
		{"internal/histogram", (*mod).histogramExports},
		{"internal/perf/event_loop_delay", (*mod).eldExport},
		{"internal/perf/event_loop_utilization", (*mod).eluExports},
		{"internal/perf/timerify", (*mod).timerifyExport},
		{"internal/perf/resource_timing", (*mod).resourceExports},
		{"internal/perf/performance", (*mod).performanceExports},
		{"perf_hooks", (*mod).hooksExports},
	} {
		load := m.load
		builtin.RegisterInternal(m.id, func(r *js.Runtime, module js.Value) error {
			m, err := modOf(r)
			if err != nil {
				return err
			}
			var exports js.Value
			if err := r.Unscoped(func() (err error) {
				exports, err = load(m)
				return err
			}); err != nil {
				return err
			}
			return module.Set("exports", exports)
		})
	}
}

type modKey struct{}

// mod is the modules' state for one runtime. Each module's part is made when it is first loaded.
type mod struct {
	r     *js.Runtime
	sites sites

	null, inspectCustom, toStringTag, emptyObject, objectProto js.Value
	inspect, hasOwn, objectFreeze, arraySort, safeMap          js.Value
	lazyDOMException, process                                  js.Value
	binding, milestones, observerCounts, now                   js.Value
	objectTemplate                                             *js.ObjectTemplate // { name, entryType, startTime, duration }
	nodeObjectTemplate                                         *js.ObjectTemplate // and detail

	utils      js.Value
	entry      *entryMod
	observer   *observeMod
	ut         *timingMod
	nodeTiming js.Value
	hist       *histMod
	eld        js.Value
	elu        *eluMod
	timerify   *timerifyMod
	resource   *resourceMod
	perf       *perfMod
	hooks      js.Value
}

func modOf(r *js.Runtime) (*mod, error) {
	if m, ok := r.Data(modKey{}).(*mod); ok {
		return m, nil
	}
	m := &mod{r: r}
	if err := r.Unscoped(m.setup); err != nil {
		return nil, err
	}
	r.SetData(modKey{}, m)
	return m, nil
}

func (m *mod) setup() error {
	r := m.r
	var err error
	m.sites = newSites(r)
	if m.null, err = r.ToValue(nil); err != nil {
		return err
	}
	if m.toStringTag, err = r.Symbol("toStringTag"); err != nil {
		return err
	}
	o, err := r.NewObject()
	if err != nil {
		return err
	}
	if m.objectProto, err = o.Prototype(); err != nil {
		return err
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	for _, p := range []struct {
		dst  *js.Value
		name string
	}{
		{&m.hasOwn, "ObjectPrototypeHasOwnProperty"}, {&m.objectFreeze, "ObjectFreeze"},
		{&m.arraySort, "ArrayPrototypeSort"}, {&m.safeMap, "SafeMap"},
	} {
		if *p.dst, err = prim.Get(p.name); err != nil {
			return err
		}
		*p.dst = p.dst.Keep()
	}
	symbolFor, err := prim.Get("SymbolFor")
	if err != nil {
		return err
	}
	if m.inspectCustom, err = symbolFor.Call(js.Value{}, m.str("nodejs.util.inspect.custom")); err != nil {
		return err
	}
	m.inspectCustom = m.inspectCustom.Keep()
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	if m.emptyObject, err = util.Get("kEmptyObject"); err != nil {
		return err
	}
	if m.lazyDOMException, err = util.Get("lazyDOMException"); err != nil {
		return err
	}
	inspect, err := builtin.Require(r, "internal/util/inspect")
	if err != nil {
		return err
	}
	if m.inspect, err = inspect.Get("inspect"); err != nil {
		return err
	}
	if m.process, err = require.Require(r, "process"); err != nil {
		return err
	}
	if m.binding, err = builtin.Binding(r, "performance"); err != nil {
		return err
	}
	for _, b := range []struct {
		dst  *js.Value
		name string
	}{{&m.milestones, "milestones"}, {&m.observerCounts, "observerCounts"}, {&m.now, "now"}} {
		if *b.dst, err = m.binding.Get(b.name); err != nil {
			return err
		}
	}
	m.objectTemplate = r.NewObjectTemplate()
	m.nodeObjectTemplate = r.NewObjectTemplate()
	for i, k := range []string{"name", "entryType", "startTime", "duration", "detail"} {
		if i < 4 {
			if err := m.objectTemplate.Set(m.str(k), js.Value{}); err != nil {
				return err
			}
		}
		if err := m.nodeObjectTemplate.Set(m.str(k), js.Value{}); err != nil {
			return err
		}
	}
	for _, v := range []*js.Value{&m.null, &m.toStringTag, &m.emptyObject, &m.objectProto, &m.lazyDOMException, &m.inspect,
		&m.process, &m.binding, &m.milestones, &m.observerCounts, &m.now} {
		*v = v.Keep()
	}
	return nil
}

func (m *mod) str(s string) js.Value {
	v, err := m.r.ToValue(s)
	if err != nil {
		return js.Value{}
	}
	return v
}

// object makes { keys[0]: vals[0], ... } as an object literal does.
func (m *mod) object(t *js.ObjectTemplate, vals ...js.Value) (js.Value, error) {
	return t.NewInstanceWith(m.objectProto, vals...)
}

// internalField is validateInternalField(this, key, class), throwing at site: ERR_INVALID_ARG_TYPE
// unless this is an object that has key as its own.
func (m *mod) internalField(site js.FrameSite, this, key js.Value, class string) error {
	if this.IsObject() && !this.IsFunction() {
		has, ok := m.r.HasOwnProperty(this.Raw(), key.Raw())
		if !ok {
			v, err := m.hasOwn.Call(js.Value{}, this, key)
			if err != nil {
				return err
			}
			has = v.ToBoolean()
		}
		if has {
			return nil
		}
	}
	return m.r.InFrame(site, this, func() error { return nerrors.ArgType(m.r, "this", []string{class}, this) })
}

// illegal throws ERR_ILLEGAL_CONSTRUCTOR at site.
func (m *mod) illegal(site js.FrameSite, this js.Value) error {
	return m.r.InFrame(site, this, func() error { return nerrors.ThrowNew(m.r, "", "ERR_ILLEGAL_CONSTRUCTOR") })
}

// domException throws lazyDOMException(message, name), the current frame moved to site.
func (m *mod) domException(site js.FrameSite, message, name string) error {
	m.r.MoveFrame(site)
	return nerrors.Throw(m.lazyDOMException.Call(js.Value{}, m.str(message), m.str(name)))
}

// inspectSites are where a custom inspect compares depth, spreads options and reads their depth (to
// compare it with null and to subtract), and calls inspect.
type inspectSites struct{ fn, depth, spread, readDepth, minusDepth, call js.FrameSite }

// customInspect is the classes' [inspect.custom](depth, options): this when depth < 0, else
// `${label()} ${inspect(value(), { ...options, depth: options.depth == null ? null : options.depth - 1 })}`.
// label and value run in its frame.
func (m *mod) customInspect(at inspectSites, this, depth, options js.Value, label func() (string, error), value func() (js.Value, error)) (js.Value, error) {
	r := m.r
	out := this
	return out, r.InFrame(at.depth, this, func() error {
		if neg, err := lessThanZero(depth); err != nil || neg {
			return err
		}
		r.MoveFrame(at.spread)
		opts, err := r.NewObject()
		if err != nil {
			return err
		}
		if err := opts.CopyDataProperties(options); err != nil {
			return err
		}
		r.MoveFrame(at.readDepth)
		d, err := goutil.Get(r, options, m.str("depth"))
		if err != nil {
			return err
		}
		if d.IsNullish() {
			d = m.null
		} else {
			r.MoveFrame(at.minusDepth)
			if d, err = goutil.Get(r, options, m.str("depth")); err != nil {
				return err
			}
			if d, err = goutil.Sub(r, d, r.Number(1)); err != nil {
				return err
			}
		}
		if err := opts.DefineDataProperty("depth", d, true, true, true); err != nil {
			return err
		}
		s, err := label()
		if err != nil {
			return err
		}
		v, err := value()
		if err != nil {
			return err
		}
		r.MoveFrame(at.call)
		res, err := m.inspect.Call(js.Value{}, v, opts)
		if err != nil {
			return err
		}
		text, err := res.ToString()
		if err != nil {
			return err
		}
		out = m.str(s + " " + text)
		return nil
	})
}

// lessThanZero is `depth < 0`.
func lessThanZero(depth js.Value) (bool, error) {
	if depth.IsUndefined() {
		return false, nil
	}
	n, err := depth.ToNumber()
	return err == nil && n < 0, err
}

// method defines the method fn at o[key] as a class body does (writable, configurable), enumerable
// where node's ObjectDefineProperties makes it so.
func (m *mod) method(o js.Value, key any, name string, length int, enumerable bool, fn js.Func) (js.Value, error) {
	f, err := m.r.NewScopedMethod(name, length, fn)
	if err != nil {
		return js.Value{}, err
	}
	return f, o.DefineDataProperty(key, f, true, enumerable, true)
}

// getter defines the accessor `get name()` at o[key] as a class body does, enumerable where node
// makes it so.
func (m *mod) getter(o js.Value, key any, name string, enumerable bool, fn js.Func) error {
	g, err := m.r.NewScopedMethod("get "+name, 0, fn)
	if err != nil {
		return err
	}
	return o.DefineAccessorProperty(key, g, js.Value{}, enumerable, true)
}

// tag defines o[Symbol.toStringTag] as node's ObjectDefineProperties does: configurable only.
func (m *mod) tag(o js.Value, name string) error {
	return o.DefineDataProperty(m.toStringTag, m.str(name), false, false, true)
}

// symbols makes a symbol of each description.
func (m *mod) symbols(dsts []*js.Value, descs ...string) error {
	for i, d := range descs {
		s, err := m.r.NewSymbol(d)
		if err != nil {
			return err
		}
		*dsts[i] = s.Keep()
	}
	return nil
}

// exportsOf is an object holding vals under keys, in order.
func (m *mod) exportsOf(keys []string, vals ...js.Value) (js.Value, error) {
	o, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for i, k := range keys {
		if err := o.Set(k, vals[i]); err != nil {
			return js.Value{}, err
		}
	}
	return o.Keep(), nil
}

// prototypeOf is c.prototype.
func prototypeOf(c js.Value) (js.Value, error) {
	p, err := c.Get("prototype")
	return p.Keep(), err
}
