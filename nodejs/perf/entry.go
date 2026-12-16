package perf

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// node's milestones (src/node_perf_common.h) that the modules read.
const (
	milestoneTimeOriginTimestamp = 0
	milestoneTimeOrigin          = 1
)

// utilsExports is internal/perf/utils: now, getMilestoneTimestamp and getTimeOriginTimestamp.
func (m *mod) utilsExports() (js.Value, error) {
	if m.utils.IsObject() {
		return m.utils, nil
	}
	r := m.r
	getMilestone, err := goutil.ScopedFunction(r, "getMilestoneTimestamp", 1, func(c js.FunctionCall) (js.Value, error) {
		ns, err := m.milestones.GetKey(c.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		if ns.IsNumber() {
			if n, _ := ns.ToNumber(); n == -1 {
				return ns, nil
			}
		}
		n, err := ns.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		origin, err := m.milestone(milestoneTimeOrigin)
		return r.Number(n/1e6 - origin/1e6), err
	})
	if err != nil {
		return js.Value{}, err
	}
	getOrigin, err := goutil.ScopedFunction(r, "getTimeOriginTimestamp", 0, func(js.FunctionCall) (js.Value, error) {
		t, err := m.milestone(milestoneTimeOriginTimestamp)
		return r.Number(t / 1e3), err
	})
	if err != nil {
		return js.Value{}, err
	}
	m.utils, err = m.exportsOf([]string{"now", "getMilestoneTimestamp", "getTimeOriginTimestamp"}, m.now, getMilestone, getOrigin)
	return m.utils, err
}

// milestone is milestones[i].
func (m *mod) milestone(i int64) (float64, error) {
	v, err := m.milestones.GetIndex(i)
	if err != nil {
		return 0, err
	}
	return v.ToNumber()
}

// timeOrigin is getTimeOriginTimestamp().
func (m *mod) timeOrigin() (float64, error) {
	t, err := m.milestone(milestoneTimeOriginTimestamp)
	return t / 1e3, err
}

// entryMod is internal/perf/performance_entry.
type entryMod struct {
	kName, kEntryType, kStartTime, kDuration, kDetail, kSkipThrow js.Value
	ctor, proto, nodeCtor, nodeProto                              js.Value
	// The instances' own keys, in the order node's constructors assign them.
	template, nodeTemplate *js.ObjectTemplate
	exports                js.Value
}

func (m *mod) entryExports() (js.Value, error) {
	e, err := m.entries()
	if err != nil {
		return js.Value{}, err
	}
	return e.exports, nil
}

func (m *mod) entries() (*entryMod, error) {
	if m.entry != nil {
		return m.entry, nil
	}
	r, s := m.r, &m.sites
	e := &entryMod{}
	if err := m.symbols([]*js.Value{&e.kName, &e.kEntryType, &e.kStartTime, &e.kDuration, &e.kDetail, &e.kSkipThrow},
		"PerformanceEntry.Name", "PerformanceEntry.EntryType", "PerformanceEntry.StartTime", "PerformanceEntry.Duration",
		"NodePerformanceEntry.Detail", "kSkipThrow"); err != nil {
		return nil, err
	}
	e.template, e.nodeTemplate = r.NewObjectTemplate(), r.NewObjectTemplate()
	for i, k := range []js.Value{e.kName, e.kEntryType, e.kStartTime, e.kDuration, e.kDetail} {
		if i < 4 {
			if err := e.template.Set(k, js.Value{}); err != nil {
				return nil, err
			}
		}
		if err := e.nodeTemplate.Set(k, js.Value{}); err != nil {
			return nil, err
		}
	}
	var err error
	if e.ctor, err = goutil.Class(r, "PerformanceEntry", 0, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		if !c.Argument(0).StrictEquals(e.kSkipThrow) {
			return js.Value{}, m.illegal(s.newEntry, c.This)
		}
		return js.Value{}, m.initEntry(e.template, c.This, c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4))
	}); err != nil {
		return nil, err
	}
	e.ctor = e.ctor.Keep()
	if e.proto, err = prototypeOf(e.ctor); err != nil {
		return nil, err
	}
	for _, g := range []struct {
		name string
		site js.FrameSite
		key  js.Value
	}{{"name", s.entryName, e.kName}, {"entryType", s.entryType, e.kEntryType},
		{"startTime", s.entryStart, e.kStartTime}, {"duration", s.entryDuration, e.kDuration}} {
		if err := m.getter(e.proto, g.name, g.name, true, m.fieldGetter(g.site, g.key, "PerformanceEntry")); err != nil {
			return nil, err
		}
	}
	if _, err := m.method(e.proto, m.inspectCustom, "[nodejs.util.inspect.custom]", 2, false, func(c js.FunctionCall) (js.Value, error) {
		return m.entryInspect(c.This, c.Argument(0), c.Argument(1))
	}); err != nil {
		return nil, err
	}
	if _, err := m.method(e.proto, "toJSON", "toJSON", 0, true, func(c js.FunctionCall) (js.Value, error) {
		return m.entryJSON(s.entryToJSON, c.This, false)
	}); err != nil {
		return nil, err
	}

	if e.nodeCtor, err = goutil.Subclass(r, "PerformanceNodeEntry", 0, e.ctor, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		var out js.Value
		return out, r.InFrame(s.newNodeEntry, js.Value{}, func() (err error) {
			out, err = r.Construct(e.ctor, c.NewTarget, c.Arguments...)
			return err
		})
	}); err != nil {
		return nil, err
	}
	e.nodeCtor = e.nodeCtor.Keep()
	if e.nodeProto, err = prototypeOf(e.nodeCtor); err != nil {
		return nil, err
	}
	if err := m.getter(e.nodeProto, "detail", "detail", false, m.fieldGetter(s.nodeDetail, e.kDetail, "NodePerformanceEntry")); err != nil {
		return nil, err
	}
	if _, err := m.method(e.nodeProto, "toJSON", "toJSON", 0, false, func(c js.FunctionCall) (js.Value, error) {
		return m.entryJSON(s.nodeToJSON, c.This, true)
	}); err != nil {
		return nil, err
	}

	create, err := goutil.ScopedFunction(r, "createPerformanceEntry", 4, func(c js.FunctionCall) (js.Value, error) {
		return m.newEntry(c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3))
	})
	if err != nil {
		return nil, err
	}
	is, err := goutil.ScopedFunction(r, "isPerformanceEntry", 1, func(c js.FunctionCall) (js.Value, error) {
		ok, err := m.isEntry(c.Argument(0))
		return r.Bool(ok), err
	})
	if err != nil {
		return nil, err
	}
	createNode, err := goutil.ScopedFunction(r, "createPerformanceNodeEntry", 5, func(c js.FunctionCall) (js.Value, error) {
		return m.newNodeEntry(c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4))
	})
	if err != nil {
		return nil, err
	}
	m.entry = e
	if e.exports, err = m.exportsOf([]string{"createPerformanceEntry", "PerformanceEntry", "isPerformanceEntry",
		"PerformanceNodeEntry", "createPerformanceNodeEntry", "kSkipThrow"},
		create, e.ctor, is, e.nodeCtor, createNode, e.kSkipThrow); err != nil {
		m.entry = nil
		return nil, err
	}
	return e, nil
}

// initEntry assigns an entry's keys as node's constructor does: this[kName] = name, and on.
func (m *mod) initEntry(t *js.ObjectTemplate, this js.Value, vals ...js.Value) error {
	if ok, err := t.Configure(this, vals...); ok || err != nil {
		return err
	}
	e := m.entry
	for i, k := range []js.Value{e.kName, e.kEntryType, e.kStartTime, e.kDuration, e.kDetail}[:len(vals)] {
		if err := this.SetKey(k, vals[i]); err != nil {
			return err
		}
	}
	return nil
}

// newEntry is createPerformanceEntry(name, type, start, duration).
func (m *mod) newEntry(name, typ, start, duration js.Value) (js.Value, error) {
	e := m.entry
	o, err := m.r.NewObjectWithPrototype(e.proto)
	if err != nil {
		return js.Value{}, err
	}
	return o, m.initEntry(e.template, o, name, typ, start, duration)
}

// newNodeEntry is createPerformanceNodeEntry(name, type, start, duration, detail).
func (m *mod) newNodeEntry(name, typ, start, duration, detail js.Value) (js.Value, error) {
	e := m.entry
	o, err := m.r.NewObjectWithPrototype(e.nodeProto)
	if err != nil {
		return js.Value{}, err
	}
	return o, m.initEntry(e.nodeTemplate, o, name, typ, start, duration, detail)
}

// isEntry is isPerformanceEntry(obj): obj?.[kName] !== undefined.
func (m *mod) isEntry(obj js.Value) (bool, error) {
	if obj.IsNullish() {
		return false, nil
	}
	var v js.Value
	err := m.r.InFrame(m.sites.isEntry, js.Value{}, func() (err error) {
		v, err = obj.GetKey(m.entry.kName)
		return err
	})
	return !v.IsUndefined(), err
}

// fieldGetter is a getter returning this[key] once validateInternalField(this, key, class) passes.
func (m *mod) fieldGetter(site js.FrameSite, key js.Value, class string) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		if err := m.internalField(site, c.This, key, class); err != nil {
			return js.Value{}, err
		}
		return c.This.GetKey(key)
	}
}

// entryJSON is an entry's toJSON(): { name, entryType, startTime, duration } from this's keys, and
// detail for a PerformanceNodeEntry's.
func (m *mod) entryJSON(site js.FrameSite, this js.Value, detail bool) (js.Value, error) {
	e := m.entry
	if err := m.internalField(site, this, e.kName, "PerformanceEntry"); err != nil {
		return js.Value{}, err
	}
	keys := []js.Value{e.kName, e.kEntryType, e.kStartTime, e.kDuration, e.kDetail}
	t := m.objectTemplate
	if detail {
		t = m.nodeObjectTemplate
	} else {
		keys = keys[:4]
	}
	vals := make([]js.Value, len(keys))
	for i, k := range keys {
		v, err := this.GetKey(k)
		if err != nil {
			return js.Value{}, err
		}
		vals[i] = v
	}
	return m.object(t, vals...)
}

// entryInspect is PerformanceEntry.prototype[inspect.custom](depth, options):
// `${this.constructor.name} ${inspect(this.toJSON(), opts)}`.
func (m *mod) entryInspect(this, depth, options js.Value) (js.Value, error) {
	r, s := m.r, &m.sites
	return m.customInspect(s.entryInspect, this, depth, options, func() (string, error) {
		r.MoveFrame(s.entryCtorRead)
		c, err := goutil.Get(r, this, m.str("constructor"))
		if err != nil {
			return "", err
		}
		r.MoveFrame(s.entryNameRead)
		n, err := goutil.Get(r, c, m.str("name"))
		if err != nil {
			return "", err
		}
		return n.ToString()
	}, func() (js.Value, error) {
		r.MoveFrame(s.entryToJSONCall)
		return m.callMethod(this, "toJSON")
	})
}

// callMethod is this[name]().
func (m *mod) callMethod(this js.Value, name string, args ...js.Value) (js.Value, error) {
	f, err := goutil.Get(m.r, this, m.str(name))
	if err != nil {
		return js.Value{}, err
	}
	return m.r.Call(f, this, args...)
}
