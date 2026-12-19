package perf

import (
	"encoding/binary"
	"math"
	"strconv"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/util"
)

// An observer's #private fields.
const (
	obBrand = iota
	obCallback
	obBuffer // #buffer, the entries not yet dispatched
	obType   // #type: -1 for undefined, kTypeSingle or kTypeMultiple
	obTypes  // #entryTypes, an array of its values in the order the Set holds them
	obCount
)

const brandObserver = 87.51

const (
	typeNone     = -1
	typeSingle   = 0
	typeMultiple = 1
)

// node's PerformanceEntryType (src/node_perf_common.h): the observer counts' indexes.
const (
	entryTypeGC = iota
	entryTypeHTTP
	entryTypeHTTP2
	entryTypeNet
	entryTypeDNS
)

var supportedEntryTypes = []string{"dns", "function", "gc", "http", "http2", "mark", "measure", "net", "resource"}

// warnSize is kPerformanceEntryBufferWarnSize: the entries a user timing buffer holds before the
// warning.
const warnSize = 1e6

// observeMod is internal/perf/observe.
type observeMod struct {
	kBuffer, kDispatch, kMaybeBuffer, kDeprecatedFields, kSkipThrow js.Value
	ctor, proto, listCtor, listProto, supported                     js.Value
	// The module's own methods, which a lookup that finds them runs as Go.
	maybeBufferFn, dispatchFn, takeRecordsFn, disconnectFn js.Value
	immediateFn, fullFn, sorter                            js.Value
	inspectTemplate                                        *js.ObjectTemplate
	// observerCallback's deprecated accessors, whose data is [entry, key].
	fieldGet, fieldSet *js.FunctionTemplate

	// kObservers and kPending, in the order the Sets hold them.
	observers, pending []js.Value
	isPending          bool

	// The timeline buffers, the resource buffer's limit and what is past it.
	marks, measures, resources, secondary js.Value
	limit, dispatchBufferFull             js.Value
	fullPending, gcTracking               bool
	warned                                map[string]bool
	timers                                *eventloop.Timers
	exports                               js.Value
}

func (m *mod) observeExports() (js.Value, error) {
	o, err := m.observing()
	if err != nil {
		return js.Value{}, err
	}
	return o.exports, nil
}

func (m *mod) observing() (*observeMod, error) {
	if m.observer != nil {
		return m.observer, nil
	}
	if _, err := m.entries(); err != nil {
		return nil, err
	}
	r, s := m.r, &m.sites
	o := &observeMod{warned: map[string]bool{}}
	if err := m.symbols([]*js.Value{&o.kBuffer, &o.kDispatch, &o.kMaybeBuffer, &o.kDeprecatedFields, &o.kSkipThrow},
		"kBuffer", "kDispatch", "kMaybeBuffer", "kDeprecatedFields", "kSkipThrow"); err != nil {
		return nil, err
	}
	var err error
	if o.timers, err = eventloop.TimersOf(r); err != nil {
		return nil, err
	}
	for _, b := range []*js.Value{&o.marks, &o.measures, &o.resources, &o.secondary} {
		if *b, err = m.newArray(); err != nil {
			return nil, err
		}
	}
	o.limit = r.Number(250)
	names := make([]js.Value, len(supportedEntryTypes))
	for i, t := range supportedEntryTypes {
		names[i] = m.str(t)
	}
	if o.supported, err = r.NewArray(names...); err != nil {
		return nil, err
	}
	if _, err := m.objectFreeze.Call(js.Value{}, o.supported); err != nil {
		return nil, err
	}
	o.supported = o.supported.Keep()
	o.inspectTemplate = r.NewObjectTemplate()
	for _, k := range []string{"connected", "pending", "entryTypes", "buffer"} {
		if err := o.inspectTemplate.Set(m.str(k), js.Value{}); err != nil {
			return nil, err
		}
	}
	if o.sorter, err = r.NewScopedFunction("performanceObserverSorter", func(c js.FunctionCall) (js.Value, error) {
		return m.sortOrder(c.Argument(0), c.Argument(1))
	}); err != nil {
		return nil, err
	}
	o.sorter = o.sorter.Keep()
	if o.fieldGet, err = r.NewFunctionTemplate("", 0, func(c js.FunctionCall) (js.Value, error) {
		var v js.Value
		return v, r.InFrame(s.callbackGet, js.Value{}, func() error {
			fields, key, err := m.deprecatedFields(c.Data)
			if err == nil {
				v, err = fields.MapGet(key)
			}
			return err
		})
	}); err != nil {
		return nil, err
	}
	if o.fieldSet, err = r.NewFunctionTemplate("", 1, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.InFrame(s.callbackSet, js.Value{}, func() error {
			fields, key, err := m.deprecatedFields(c.Data)
			if err != nil {
				return err
			}
			return fields.MapSet(key, c.Argument(0))
		})
	}); err != nil {
		return nil, err
	}
	m.observer = o
	if err := m.installList(o); err != nil {
		m.observer = nil
		return nil, err
	}
	if err := m.installObserver(o); err != nil {
		m.observer = nil
		return nil, err
	}
	if o.immediateFn, err = r.NewScopedFunction("", func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.InFrame(s.immediate, c.This, m.dispatchPending)
	}); err != nil {
		return nil, err
	}
	o.immediateFn = o.immediateFn.Keep()
	if o.fullFn, err = r.NewScopedFunction("", func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.InFrame(s.bufferFullCall, c.This, m.drainSecondary)
	}); err != nil {
		return nil, err
	}
	o.fullFn = o.fullFn.Keep()

	fns := []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"enqueue", 1, func(c js.FunctionCall) (js.Value, error) { return js.Value{}, m.enqueue(c.Argument(0)) }},
		{"hasObserver", 1, func(c js.FunctionCall) (js.Value, error) {
			n, err := m.observedCount(c.Argument(0))
			return r.Bool(n > 0), err
		}},
		{"clearEntriesFromBuffer", 2, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.clearEntries(c.Argument(0), c.Argument(1))
		}},
		{"filterBufferMapByNameAndType", 2, func(c js.FunctionCall) (js.Value, error) {
			return m.filterBuffers(c.Argument(0), c.Argument(1))
		}},
		{"startPerf", 2, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.startPerf(c.Argument(0), c.Argument(1), c.Argument(2))
		}},
		{"stopPerf", 2, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.stopPerf(c.Argument(0), c.Argument(1), c.Argument(2))
		}},
		{"bufferUserTiming", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.bufferUserTiming(c.Argument(0))
		}},
		{"bufferResourceTiming", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.bufferResourceTiming(c.Argument(0))
		}},
		{"setResourceTimingBufferSize", 1, func(c js.FunctionCall) (js.Value, error) {
			o.limit = c.Argument(0).Keep()
			return js.Value{}, nil
		}},
		{"setDispatchBufferFull", 1, func(c js.FunctionCall) (js.Value, error) {
			o.dispatchBufferFull = c.Argument(0).Keep()
			return js.Value{}, nil
		}},
	}
	vals := []js.Value{o.ctor, o.listCtor}
	keys := []string{"PerformanceObserver", "PerformanceObserverEntryList"}
	for _, f := range fns {
		fn, err := goutil.ScopedFunction(r, f.name, f.length, f.fn)
		if err != nil {
			m.observer = nil
			return nil, err
		}
		keys, vals = append(keys, f.name), append(vals, fn)
	}
	if o.exports, err = m.exportsOf(keys, vals...); err != nil {
		m.observer = nil
		return nil, err
	}
	callback, err := goutil.ScopedFunction(r, "observerCallback", 5, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.observerCallback(c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4))
	})
	if err != nil {
		m.observer = nil
		return nil, err
	}
	setup, err := m.binding.Get("setupObservers")
	if err == nil {
		_, err = setup.Call(js.Value{}, callback)
	}
	if err != nil {
		m.observer = nil
		return nil, err
	}
	return o, nil
}

func (m *mod) newArray() (js.Value, error) {
	a, err := m.r.NewArray()
	return a.Keep(), err
}

// installList makes PerformanceObserverEntryList.
func (m *mod) installList(o *observeMod) error {
	r, s := m.r, &m.sites
	var err error
	if o.listCtor, err = goutil.Class(r, "PerformanceObserverEntryList", 0, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		if !c.Argument(0).StrictEquals(o.kSkipThrow) {
			return js.Value{}, m.illegal(s.newList, c.This)
		}
		entries := c.Argument(1)
		if entries.IsUndefined() {
			var err error
			if entries, err = r.NewArray(); err != nil {
				return js.Value{}, err
			}
		}
		return js.Value{}, m.initList(c.This, entries)
	}); err != nil {
		return err
	}
	o.listCtor = o.listCtor.Keep()
	if o.listProto, err = prototypeOf(o.listCtor); err != nil {
		return err
	}
	p := o.listProto
	if _, err := m.method(p, "getEntries", "getEntries", 0, true, func(c js.FunctionCall) (js.Value, error) {
		this := c.This
		if err := m.internalField(s.getEntries, this, o.kBuffer, "PerformanceObserverEntryList"); err != nil {
			return js.Value{}, err
		}
		buf, err := this.GetKey(o.kBuffer)
		if err != nil {
			return js.Value{}, err
		}
		var out js.Value
		return out, r.InFrame(s.getEntriesSlice, this, func() (err error) {
			out, err = m.slice(buf)
			return err
		})
	}); err != nil {
		return err
	}
	if _, err := m.method(p, "getEntriesByType", "getEntriesByType", 1, true, func(c js.FunctionCall) (js.Value, error) {
		this := c.This
		if err := m.internalField(s.byType, this, o.kBuffer, "PerformanceObserverEntryList"); err != nil {
			return js.Value{}, err
		}
		if len(c.Arguments) == 0 {
			return js.Value{}, r.InFrame(s.byTypeMissing, this, func() error { return nerrors.MissingArgs(r, "type") })
		}
		var out js.Value
		return out, r.InFrame(s.byTypeString, this, func() error {
			t, err := c.Argument(0).ToString()
			if err != nil {
				return err
			}
			typ := m.str(t)
			buf, err := this.GetKey(o.kBuffer)
			if err != nil {
				return err
			}
			r.MoveFrame(s.byTypeCall)
			out, err = m.filter(buf, func(entry js.Value) (bool, error) {
				var v js.Value
				err := r.InFrame(s.byTypeRead, js.Value{}, func() (err error) {
					v, err = goutil.Get(r, entry, m.str("entryType"))
					return err
				})
				return v.StrictEquals(typ), err
			})
			return err
		})
	}); err != nil {
		return err
	}
	if _, err := m.method(p, "getEntriesByName", "getEntriesByName", 1, true, func(c js.FunctionCall) (js.Value, error) {
		this := c.This
		if err := m.internalField(s.byName, this, o.kBuffer, "PerformanceObserverEntryList"); err != nil {
			return js.Value{}, err
		}
		if len(c.Arguments) == 0 {
			return js.Value{}, r.InFrame(s.byNameMissing, this, func() error { return nerrors.MissingArgs(r, "name") })
		}
		var out js.Value
		return out, r.InFrame(s.byNameString, this, func() error {
			n, err := c.Argument(0).ToString()
			if err != nil {
				return err
			}
			name, typ := m.str(n), c.Argument(1)
			buf, err := this.GetKey(o.kBuffer)
			if err != nil {
				return err
			}
			read := func(site js.FrameSite, entry js.Value, key string) (v js.Value, err error) {
				return v, r.InFrame(site, js.Value{}, func() (err error) {
					v, err = goutil.Get(r, entry, m.str(key))
					return err
				})
			}
			if !typ.IsNullish() {
				r.MoveFrame(s.byNameTyped)
				out, err = m.filter(buf, func(entry js.Value) (bool, error) {
					v, err := read(s.byNameTypedName, entry, "name")
					if err != nil || !v.StrictEquals(name) {
						return false, err
					}
					v, err = read(s.byNameTypedType, entry, "entryType")
					return v.StrictEquals(typ), err
				})
				return err
			}
			r.MoveFrame(s.byNameCall)
			out, err = m.filter(buf, func(entry js.Value) (bool, error) {
				v, err := read(s.byNameRead, entry, "name")
				return v.StrictEquals(name), err
			})
			return err
		})
	}); err != nil {
		return err
	}
	if _, err := m.method(p, m.inspectCustom, "[nodejs.util.inspect.custom]", 2, false, func(c js.FunctionCall) (js.Value, error) {
		this := c.This
		return m.customInspect(s.listInspect, this, c.Argument(0), c.Argument(1), func() (string, error) {
			return "PerformanceObserverEntryList", nil
		}, func() (js.Value, error) {
			r.MoveFrame(s.listBufferRead)
			return this.GetKey(o.kBuffer)
		})
	}); err != nil {
		return err
	}
	return m.tag(p, "PerformanceObserverEntryList")
}

// initList is the entry list's constructor past its check: this[kBuffer] = ArrayPrototypeSort(entries,
// performanceObserverSorter).
func (m *mod) initList(this, entries js.Value) error {
	return m.r.InFrame(m.sites.listSort, this, func() error {
		sorted, err := m.sort(entries)
		if err != nil {
			return err
		}
		return this.SetKey(m.observer.kBuffer, sorted)
	})
}

// sort is ArrayPrototypeSort(list, performanceObserverSorter).
func (m *mod) sort(list js.Value) (js.Value, error) {
	if list.IsArray() {
		if n, err := list.Length(); err == nil && n < 2 {
			return list, nil
		}
	}
	return m.arraySort.Call(js.Value{}, list, m.observer.sorter)
}

// sortOrder is performanceObserverSorter(first, second): first.startTime - second.startTime.
func (m *mod) sortOrder(first, second js.Value) (js.Value, error) {
	r, s := m.r, &m.sites
	var out js.Value
	return out, r.InFrame(s.sorterFirst, js.Value{}, func() error {
		a, err := goutil.Get(r, first, m.str("startTime"))
		if err != nil {
			return err
		}
		r.MoveFrame(s.sorterSecond)
		b, err := goutil.Get(r, second, m.str("startTime"))
		if err != nil {
			return err
		}
		out, err = goutil.Sub(r, a, b)
		return err
	})
}

// slice is ArrayPrototypeSlice(list).
func (m *mod) slice(list js.Value) (js.Value, error) {
	n, err := list.Length()
	if err != nil {
		return js.Value{}, err
	}
	vals := make([]js.Value, n)
	for i := range vals {
		if vals[i], err = list.GetIndex(int64(i)); err != nil {
			return js.Value{}, err
		}
	}
	return m.r.NewArray(vals...)
}

// filter is ArrayPrototypeFilter(list, keep) for list one of the module's arrays or a user's: the
// elements keep is true for, in order.
func (m *mod) filter(list js.Value, keep func(js.Value) (bool, error)) (js.Value, error) {
	n, err := list.Length()
	if err != nil {
		return js.Value{}, err
	}
	var out []js.Value
	for i := int64(0); i < n; i++ {
		v, err := list.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		ok, err := keep(v)
		if err != nil {
			return js.Value{}, err
		}
		if ok {
			out = append(out, v)
		}
	}
	return m.r.NewArray(out...)
}

// installObserver makes PerformanceObserver.
func (m *mod) installObserver(o *observeMod) error {
	r, s := m.r, &m.sites
	var err error
	if o.ctor, err = goutil.Class(r, "PerformanceObserver", 1, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		this, cb := c.This, c.Argument(0)
		if err := this.SetInternalFieldCount(obCount); err != nil {
			return js.Value{}, err
		}
		f := this.Fields()
		f.SetNumber(obBrand, brandObserver)
		f.SetNumber(obType, typeNone)
		for _, i := range []int{obBuffer, obTypes} {
			a, err := r.NewArray()
			if err != nil {
				return js.Value{}, err
			}
			if err := f.Set(i, a); err != nil {
				return js.Value{}, err
			}
		}
		if err := r.InFrame(s.newObserver, this, func() error { return nerrors.ValidateFunction(r, cb, "callback") }); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, f.Set(obCallback, cb)
	}); err != nil {
		return err
	}
	o.ctor = o.ctor.Keep()
	if o.proto, err = prototypeOf(o.ctor); err != nil {
		return err
	}
	p := o.proto
	if _, err := m.method(p, "observe", "observe", 0, true, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.observe(c.This, c.Argument(0))
	}); err != nil {
		return err
	}
	if o.disconnectFn, err = m.method(p, "disconnect", "disconnect", 0, true, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.disconnect(c.This)
	}); err != nil {
		return err
	}
	o.disconnectFn = o.disconnectFn.Keep()
	if o.takeRecordsFn, err = m.method(p, "takeRecords", "takeRecords", 0, true, func(c js.FunctionCall) (js.Value, error) {
		return m.takeRecords(c.This)
	}); err != nil {
		return err
	}
	o.takeRecordsFn = o.takeRecordsFn.Keep()
	get, err := r.NewScopedMethod("get supportedEntryTypes", 0, func(js.FunctionCall) (js.Value, error) { return o.supported, nil })
	if err != nil {
		return err
	}
	if err := o.ctor.DefineAccessorProperty("supportedEntryTypes", get, js.Value{}, false, true); err != nil {
		return err
	}
	if o.maybeBufferFn, err = m.method(p, o.kMaybeBuffer, "[kMaybeBuffer]", 1, false, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.maybeBuffer(c.This, c.Argument(0))
	}); err != nil {
		return err
	}
	o.maybeBufferFn = o.maybeBufferFn.Keep()
	if o.dispatchFn, err = m.method(p, o.kDispatch, "[kDispatch]", 0, false, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.dispatch(c.This)
	}); err != nil {
		return err
	}
	o.dispatchFn = o.dispatchFn.Keep()
	if _, err := m.method(p, m.inspectCustom, "[nodejs.util.inspect.custom]", 2, false, func(c js.FunctionCall) (js.Value, error) {
		this := c.This
		return m.customInspect(s.observerInspect, this, c.Argument(0), c.Argument(1), func() (string, error) {
			return "PerformanceObserver", nil
		}, func() (js.Value, error) {
			f, ok := observerFields(this)
			if !ok {
				r.MoveFrame(s.observerInspectTypes)
				return js.Value{}, privateRead(r, "#entryTypes")
			}
			types, err := m.slice(f.Get(obTypes))
			if err != nil {
				return js.Value{}, err
			}
			return m.object(o.inspectTemplate, r.Bool(index(o.observers, this) >= 0), r.Bool(index(o.pending, this) >= 0),
				types, f.Get(obBuffer))
		})
	}); err != nil {
		return err
	}
	return m.tag(p, "PerformanceObserver")
}

// observerFields is this's #private fields when this is an observer.
func observerFields(this js.Value) (js.Fields, bool) {
	if !this.IsObject() {
		return js.Fields{}, false
	}
	f := this.Fields()
	if f.Len() != obCount {
		return js.Fields{}, false
	}
	if b, ok := f.Number(obBrand); !ok || b != brandObserver {
		return js.Fields{}, false
	}
	return f, true
}

// privateRead is V8's TypeError for reading the private member name of an object without it.
func privateRead(r *js.Runtime, name string) error {
	return r.ThrowTypeError("Cannot read private member %s from an object whose class did not declare it", name)
}

// index is where list holds v, -1 when it does not.
func index(list []js.Value, v js.Value) int {
	for i, x := range list {
		if x.StrictEquals(v) {
			return i
		}
	}
	return -1
}

func remove(list []js.Value, v js.Value) []js.Value {
	if i := index(list, v); i >= 0 {
		return append(list[:i], list[i+1:]...)
	}
	return list
}

// sameValueZero is SameValueZero(a, b), the equality of a Set's members.
func sameValueZero(a, b js.Value) bool {
	if a.StrictEquals(b) {
		return true
	}
	if !a.IsNumber() || !b.IsNumber() {
		return false
	}
	x, _ := a.ToNumber()
	y, _ := b.ToNumber()
	return math.IsNaN(x) && math.IsNaN(y)
}

// setHas is set.has(v) for an observer's #entryTypes.
func setHas(set, v js.Value) (bool, error) {
	n, err := set.Length()
	if err != nil {
		return false, err
	}
	for i := int64(0); i < n; i++ {
		x, err := set.GetIndex(i)
		if err != nil {
			return false, err
		}
		if sameValueZero(x, v) {
			return true, nil
		}
	}
	return false, nil
}

// setAdd is set.add(v) for an observer's #entryTypes.
func setAdd(set, v js.Value) error {
	has, err := setHas(set, v)
	if err != nil || has {
		return err
	}
	return set.Push(v)
}

// supported is ArrayPrototypeIncludes(kSupportedEntryTypes, v).
func supported(v js.Value) bool {
	if !v.IsString() {
		return false
	}
	s := v.String()
	for _, t := range supportedEntryTypes {
		if t == s {
			return true
		}
	}
	return false
}

// observerType is getObserverType(type): the observer counts' index of the type, -1 for none.
func observerType(v js.Value) int {
	if !v.IsString() {
		return -1
	}
	switch v.String() {
	case "gc":
		return entryTypeGC
	case "http2":
		return entryTypeHTTP2
	case "http":
		return entryTypeHTTP
	case "net":
		return entryTypeNet
	case "dns":
		return entryTypeDNS
	}
	return -1
}

// count adds d to observerCounts[i], a Uint32Array's element, and returns it.
func (m *mod) count(i, d int) uint32 {
	b, ok := m.r.Bytes(m.observerCounts)
	if !ok || len(b) < 4*(i+1) {
		return 0
	}
	n := binary.NativeEndian.Uint32(b[4*i:]) + uint32(d)
	binary.NativeEndian.PutUint32(b[4*i:], n)
	return n
}

// observedCount is observerCounts[getObserverType(type)], 0 for a type it has no count of.
func (m *mod) observedCount(typ js.Value) (uint32, error) {
	i := observerType(typ)
	if i < 0 {
		return 0, nil
	}
	return m.count(i, 0), nil
}

// increment is maybeIncrementObserverCount(type).
func (m *mod) increment(typ js.Value) error {
	i := observerType(typ)
	if i < 0 {
		return nil
	}
	m.count(i, 1)
	o := m.observer
	if !o.gcTracking && i == entryTypeGC {
		if err := m.callBinding("installGarbageCollectionTracking"); err != nil {
			return err
		}
		o.gcTracking = true
	}
	return nil
}

// decrement is maybeDecrementObserverCounts(entryTypes).
func (m *mod) decrement(types js.Value) error {
	n, err := types.Length()
	if err != nil {
		return err
	}
	for k := int64(0); k < n; k++ {
		t, err := types.GetIndex(k)
		if err != nil {
			return err
		}
		i := observerType(t)
		if i < 0 {
			continue
		}
		if m.count(i, -1) == 0 && i == entryTypeGC {
			if err := m.callBinding("removeGarbageCollectionTracking"); err != nil {
				return err
			}
			m.observer.gcTracking = false
		}
	}
	return nil
}

func (m *mod) callBinding(name string) error {
	f, err := m.binding.Get(name)
	if err != nil {
		return err
	}
	_, err = m.r.Call(f, m.binding)
	return err
}

// observe is PerformanceObserver.prototype.observe(options).
func (m *mod) observe(this, options js.Value) error {
	r, s, o := m.r, &m.sites, m.observer
	if options.IsUndefined() {
		options = m.emptyObject
	}
	return r.InFrame(s.observeValidate, this, func() error {
		if err := nerrors.ValidateObject(r, options, "options", 0); err != nil {
			return err
		}
		r.MoveFrame(s.observeSpread)
		copied, err := r.NewObject()
		if err != nil {
			return err
		}
		if err := copied.CopyDataProperties(options); err != nil {
			return err
		}
		var entryTypes, typ, buffered js.Value
		for _, k := range []struct {
			dst  *js.Value
			name string
		}{{&entryTypes, "entryTypes"}, {&typ, "type"}, {&buffered, "buffered"}} {
			if *k.dst, err = copied.Get(k.name); err != nil {
				return err
			}
		}
		if entryTypes.IsUndefined() && typ.IsUndefined() {
			r.MoveFrame(s.observeMissing)
			return nerrors.MissingArgs(r, "options.entryTypes", "options.type")
		}
		if !entryTypes.IsNullish() && !typ.IsNullish() {
			r.MoveFrame(s.observeBoth)
			return nerrors.ArgValue(r, "options.entryTypes", entryTypes, "options.entryTypes can not set with options.type together")
		}
		f, ok := observerFields(this)
		if !ok {
			r.MoveFrame(s.observeType)
			return privateRead(r, "#type")
		}
		kind, _ := f.Number(obType)
		switch kind {
		case typeNone:
			if !entryTypes.IsUndefined() {
				kind = typeMultiple
			}
			if !typ.IsUndefined() {
				kind = typeSingle
			}
			f.SetNumber(obType, kind)
		case typeSingle:
			if !entryTypes.IsUndefined() {
				return m.domException(s.observeToMultiple, "PerformanceObserver can not change to multiple observations", "InvalidModificationError")
			}
		case typeMultiple:
			if !typ.IsUndefined() {
				return m.domException(s.observeToSingle, "PerformanceObserver can not change to single observation", "InvalidModificationError")
			}
		}
		if kind == typeMultiple {
			if !entryTypes.IsArray() {
				r.MoveFrame(s.observeNotArray)
				return nerrors.ArgType(r, "options.entryTypes", []string{"string[]"}, entryTypes)
			}
			if err := m.decrement(f.Get(obTypes)); err != nil {
				return err
			}
			types, err := r.NewArray()
			if err != nil {
				return err
			}
			if err := f.Set(obTypes, types); err != nil {
				return err
			}
			for n := int64(0); ; n++ {
				r.MoveFrame(s.observeLength)
				l, err := entryTypes.Get("length")
				if err != nil {
					return err
				}
				length, err := l.ToNumber()
				if err != nil {
					return err
				}
				if !(float64(n) < length) {
					break
				}
				r.MoveFrame(s.observeIncludes)
				v, err := entryTypes.GetIndex(n)
				if err != nil {
					return err
				}
				if !supported(v) {
					continue
				}
				r.MoveFrame(s.observeAdd)
				if v, err = entryTypes.GetIndex(n); err != nil {
					return err
				}
				if err := setAdd(types, v); err != nil {
					return err
				}
				r.MoveFrame(s.observeIncrement)
				if v, err = entryTypes.GetIndex(n); err != nil {
					return err
				}
				if err := m.increment(v); err != nil {
					return err
				}
			}
		} else {
			if !supported(typ) {
				return nil
			}
			types := f.Get(obTypes)
			if err := setAdd(types, typ); err != nil {
				return err
			}
			if err := m.increment(typ); err != nil {
				return err
			}
			if buffered.ToBoolean() {
				r.MoveFrame(s.observeBuffered)
				entries, err := m.filterBuffers(js.Value{}, typ)
				if err != nil {
					return err
				}
				list, err := m.slice(entries)
				if err != nil {
					return err
				}
				n, err := entries.Length()
				if err != nil {
					return err
				}
				buf := f.Get(obBuffer)
				for i := int64(0); i < n; i++ {
					v, err := list.GetIndex(i)
					if err != nil {
						return err
					}
					if err := buf.Push(v); err != nil {
						return err
					}
				}
				m.addPending(this)
				if err := m.queuePending(); err != nil {
					return err
				}
			}
		}
		size, err := f.Get(obTypes).Length()
		if err != nil {
			return err
		}
		if size > 0 {
			if index(o.observers, this) < 0 {
				o.observers = append(o.observers, this.Keep())
			}
			return nil
		}
		r.MoveFrame(s.observeDisconnect)
		fn, err := this.Get("disconnect")
		if err != nil {
			return err
		}
		if fn.StrictEquals(o.disconnectFn) {
			return m.disconnect(this)
		}
		_, err = r.Call(fn, this)
		return err
	})
}

// disconnect is PerformanceObserver.prototype.disconnect().
func (m *mod) disconnect(this js.Value) error {
	r, o := m.r, m.observer
	f, ok := observerFields(this)
	if !ok {
		return r.InFrame(m.sites.disconnect, this, func() error { return privateRead(r, "#entryTypes") })
	}
	if err := r.InFrame(m.sites.disconnect, this, func() error { return m.decrement(f.Get(obTypes)) }); err != nil {
		return err
	}
	o.observers = remove(o.observers, this)
	o.pending = remove(o.pending, this)
	for _, i := range []int{obBuffer, obTypes} {
		a, err := r.NewArray()
		if err != nil {
			return err
		}
		if err := f.Set(i, a); err != nil {
			return err
		}
	}
	f.SetNumber(obType, typeNone)
	return nil
}

// takeRecords is PerformanceObserver.prototype.takeRecords().
func (m *mod) takeRecords(this js.Value) (js.Value, error) {
	r := m.r
	f, ok := observerFields(this)
	if !ok {
		return js.Value{}, r.InFrame(m.sites.takeRecords, this, func() error { return privateRead(r, "#buffer") })
	}
	list := f.Get(obBuffer)
	a, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	return list, f.Set(obBuffer, a)
}

// maybeBuffer is PerformanceObserver.prototype[kMaybeBuffer](entry).
func (m *mod) maybeBuffer(this, entry js.Value) error {
	r, s := m.r, &m.sites
	f, ok := observerFields(this)
	if !ok {
		return r.InFrame(s.maybeBuffer, this, func() error { return privateRead(r, "#entryTypes") })
	}
	var typ js.Value
	if err := r.InFrameOf(s.maybeBufferRead, this, m.observer.maybeBufferFn, func() (err error) {
		typ, err = goutil.Get(r, entry, m.str("entryType"))
		return err
	}); err != nil {
		return err
	}
	if has, err := setHas(f.Get(obTypes), typ); err != nil || !has {
		return err
	}
	if err := f.Get(obBuffer).Push(entry); err != nil {
		return err
	}
	m.addPending(this)
	return m.queuePending()
}

// addPending is kPending.add(observer).
func (m *mod) addPending(observer js.Value) {
	o := m.observer
	if index(o.pending, observer) < 0 {
		o.pending = append(o.pending, observer.Keep())
	}
}

// queuePending is queuePending(): an immediate dispatching the pending observers, unless one is set.
func (m *mod) queuePending() error {
	o := m.observer
	if o.isPending {
		return nil
	}
	o.isPending = true
	_, err := o.timers.SetImmediate(o.immediateFn)
	return err
}

// dispatchPending is queuePending's immediate: each pending observer's [kDispatch]().
func (m *mod) dispatchPending() error {
	r, o := m.r, m.observer
	o.isPending = false
	pendings := o.pending
	o.pending = nil
	for _, p := range pendings {
		fn, err := p.GetKey(o.kDispatch)
		if err != nil {
			return err
		}
		if fn.StrictEquals(o.dispatchFn) {
			err = m.dispatch(p)
		} else {
			_, err = r.Call(fn, p)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// dispatch is PerformanceObserver.prototype[kDispatch](): the observer's callback called with a list
// of the entries it took.
func (m *mod) dispatch(this js.Value) error {
	r, s, o := m.r, &m.sites, m.observer
	return r.InFrameOf(s.dispatchTake, this, o.dispatchFn, func() error {
		fn, err := this.Get("takeRecords")
		if err != nil {
			return err
		}
		var records js.Value
		if fn.StrictEquals(o.takeRecordsFn) {
			records, err = m.takeRecords(this)
		} else {
			records, err = r.Call(fn, this)
		}
		if err != nil {
			return err
		}
		r.MoveFrame(s.dispatchNew)
		list, err := r.NewObjectWithPrototype(o.listProto)
		if err != nil {
			return err
		}
		if err := m.initList(list, records); err != nil {
			return err
		}
		f, ok := observerFields(this)
		if !ok {
			r.MoveFrame(s.dispatchCallback)
			return privateRead(r, "#callback")
		}
		r.MoveFrame(s.dispatchCall2)
		_, err = r.Call(f.Get(obCallback), this, list, this)
		return err
	})
}

// enqueue is enqueue(entry): the entry offered to each observer connected.
func (m *mod) enqueue(entry js.Value) error {
	r, s, o := m.r, &m.sites, m.observer
	is, err := m.isEntry(entry)
	if err != nil {
		return err
	}
	if !is {
		return r.InFrame(s.enqueueCheck, js.Value{}, func() error {
			return nerrors.ArgType(r, "entry", []string{"PerformanceEntry"}, entry)
		})
	}
	if len(o.observers) == 0 {
		return nil
	}
	return r.InFrame(s.enqueueCall, js.Value{}, func() error {
		for i := 0; i < len(o.observers); i++ {
			obs := o.observers[i]
			fn, err := obs.GetKey(o.kMaybeBuffer)
			if err != nil {
				return err
			}
			if fn.StrictEquals(o.maybeBufferFn) {
				err = m.maybeBuffer(obs, entry)
			} else {
				_, err = r.Call(fn, obs, entry)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// bufferUserTiming is bufferUserTiming(entry): a mark or measure added to its timeline buffer.
func (m *mod) bufferUserTiming(entry js.Value) error {
	r, s, o := m.r, &m.sites, m.observer
	var typ js.Value
	if err := r.InFrame(s.bufferRead, js.Value{}, func() (err error) {
		typ, err = goutil.Get(r, entry, m.str("entryType"))
		return err
	}); err != nil {
		return err
	}
	var buf js.Value
	var clear string
	switch {
	case typ.IsString() && typ.String() == "mark":
		buf, clear = o.marks, "performance.clearMarks"
	case typ.IsString() && typ.String() == "measure":
		buf, clear = o.measures, "performance.clearMeasures"
	default:
		return nil
	}
	if err := buf.Push(entry); err != nil {
		return err
	}
	count, err := buf.Length()
	if err != nil || count <= warnSize || o.warned[typ.String()] {
		return err
	}
	t := typ.String()
	o.warned[t] = true
	return r.InFrame(s.bufferWarning, js.Value{}, func() error {
		w, err := r.NewError("Error", "Possible perf_hooks memory leak detected. "+strconv.FormatInt(count, 10)+" "+t+
			" entries added to the global performance entry buffer. Use "+clear+" to clear the buffer.")
		if err != nil {
			return err
		}
		for _, kv := range []struct {
			k string
			v js.Value
		}{{"name", m.str("MaxPerformanceEntryBufferExceededWarning")}, {"entryType", typ}, {"count", r.Number(float64(count))}} {
			if err := w.Set(kv.k, kv.v); err != nil {
				return err
			}
		}
		r.MoveFrame(s.bufferEmit)
		_, err = m.callMethod(m.process, "emitWarning", w)
		return err
	})
}

// bufferResourceTiming is bufferResourceTiming(entry): a resource timing entry added to the buffer
// while it is under its limit, else held for the buffer-full dispatch.
func (m *mod) bufferResourceTiming(entry js.Value) error {
	r, o := m.r, m.observer
	n, err := o.resources.Length()
	if err != nil {
		return err
	}
	var under bool
	if o.limit.IsNumber() {
		l, _ := o.limit.ToNumber()
		under = float64(n) < l
	} else if err := r.InFrame(m.sites.limitCompare, js.Value{}, func() (err error) {
		under, err = r.LessThan(r.Number(float64(n)), o.limit)
		return err
	}); err != nil {
		return err
	}
	if under && !o.fullPending {
		return o.resources.Push(entry)
	}
	if !o.fullPending {
		o.fullPending = true
		if _, err := o.timers.SetImmediate(o.fullFn); err != nil {
			return err
		}
	}
	return o.secondary.Push(entry)
}

// drainSecondary is bufferResourceTiming's immediate: dispatchBufferFull('resourcetimingbufferfull')
// while entries wait, and as many of them as the limit then takes moved into the buffer.
func (m *mod) drainSecondary() error {
	r, s, o := m.r, &m.sites, m.observer
	for {
		before, err := o.secondary.Length()
		if err != nil {
			return err
		}
		if before == 0 {
			break
		}
		r.MoveFrame(s.bufferFullCall)
		if !o.dispatchBufferFull.IsFunction() {
			return r.ThrowTypeError("dispatchBufferFull is not a function")
		}
		if _, err := r.Call(o.dispatchBufferFull, js.Value{}, m.str("resourcetimingbufferfull")); err != nil {
			return err
		}
		n, err := o.resources.Length()
		if err != nil {
			return err
		}
		r.MoveFrame(s.limitSubtract)
		room, err := goutil.Sub(r, o.limit, r.Number(float64(n)))
		if err != nil {
			return err
		}
		waiting, err := o.secondary.Length()
		if err != nil {
			return err
		}
		free, _ := room.ToNumber()
		preserve := math.Max(math.Min(free, float64(waiting)), 0)
		after := float64(waiting) - preserve
		for i := int64(0); float64(i) < preserve; i++ {
			v, err := o.secondary.GetIndex(i)
			if err != nil {
				return err
			}
			if err := o.resources.Push(v); err != nil {
				return err
			}
		}
		if float64(before) <= after {
			if o.secondary, err = m.newArray(); err != nil {
				return err
			}
		}
	}
	o.fullPending = false
	return nil
}

// clearEntries is clearEntriesFromBuffer(type, name): a timeline buffer emptied, or rid of the
// entries named name.
func (m *mod) clearEntries(typ, name js.Value) error {
	o, s := m.observer, &m.sites
	if !typ.IsString() {
		return nil
	}
	var buf *js.Value
	var call, read js.FrameSite
	switch typ.String() {
	case "mark":
		buf, call, read = &o.marks, s.clearMark, s.clearMarkRead
	case "measure":
		buf, call, read = &o.measures, s.clearMeasure, s.clearMeasureRead
	case "resource":
		buf, call, read = &o.resources, s.clearResource, s.clearResourceRead
	default:
		return nil
	}
	if name.IsUndefined() {
		var err error
		*buf, err = m.newArray()
		return err
	}
	return m.r.InFrame(call, js.Value{}, func() error {
		kept, err := m.filter(*buf, func(entry js.Value) (bool, error) {
			v, err := m.readIn(read, entry, "name")
			return !v.StrictEquals(name), err
		})
		if err != nil {
			return err
		}
		*buf = kept.Keep()
		return nil
	})
}

// readIn is entry[key] read in the frame of an arrow function at site.
func (m *mod) readIn(site js.FrameSite, entry js.Value, key string) (v js.Value, err error) {
	return v, m.r.InFrame(site, js.Value{}, func() (err error) {
		v, err = goutil.Get(m.r, entry, m.str(key))
		return err
	})
}

// filterBuffers is filterBufferMapByNameAndType(name, type): the timeline's entries of type (all of
// them for undefined), those named name when it is not undefined, in start time order.
func (m *mod) filterBuffers(name, typ js.Value) (js.Value, error) {
	r, s, o := m.r, &m.sites, m.observer
	var list js.Value
	var err error
	switch {
	case typ.IsString() && typ.String() == "mark":
		list = o.marks
	case typ.IsString() && typ.String() == "measure":
		list = o.measures
	case typ.IsString() && typ.String() == "resource":
		list = o.resources
	case !typ.IsUndefined():
		return r.NewArray()
	default:
		var all []js.Value
		for _, b := range []js.Value{o.marks, o.measures, o.resources} {
			n, err := b.Length()
			if err != nil {
				return js.Value{}, err
			}
			for i := int64(0); i < n; i++ {
				v, err := b.GetIndex(i)
				if err != nil {
					return js.Value{}, err
				}
				all = append(all, v)
			}
		}
		if list, err = r.NewArray(all...); err != nil {
			return js.Value{}, err
		}
	}
	var out js.Value
	return out, r.InFrame(s.filterName, js.Value{}, func() (err error) {
		if !name.IsUndefined() {
			list, err = m.filter(list, func(entry js.Value) (bool, error) {
				v, err := m.readIn(s.filterNameRead, entry, "name")
				return v.StrictEquals(name), err
			})
		} else if !typ.IsUndefined() {
			list, err = m.slice(list)
		}
		if err != nil {
			return err
		}
		r.MoveFrame(s.filterSort)
		out, err = m.sort(list)
		return err
	})
}

// deprecatedFields is a deprecated accessor's entry[kDeprecatedFields] and key, from its data.
func (m *mod) deprecatedFields(data js.Value) (js.Value, js.Value, error) {
	entry, err := data.GetIndex(0)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	key, err := data.GetIndex(1)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	fields, err := entry.GetKey(m.observer.kDeprecatedFields)
	return fields, key, err
}

// observerCallback is the entry callback the binding calls (setupObservers): a PerformanceNodeEntry
// enqueued, whose details' keys are also deprecated accessors of its own (DEP0152).
func (m *mod) observerCallback(name, typ, start, duration, details js.Value) error {
	r, s, o := m.r, &m.sites, m.observer
	entry, err := m.newNodeEntry(name, typ, start, duration, details)
	if err != nil {
		return err
	}
	if !details.IsUndefined() {
		if err := r.InFrame(s.callbackKeys, js.Value{}, func() error {
			fields, err := r.New(m.safeMap)
			if err != nil {
				return err
			}
			if err := entry.SetKey(o.kDeprecatedFields, fields); err != nil {
				return err
			}
			keys, err := details.Keys()
			if err != nil {
				return err
			}
			type accessor struct{ key, get, set js.Value }
			props := make([]accessor, 0, len(keys))
			msg, code := m.str("Custom PerformanceEntry accessors are deprecated. Please use the detail property."), m.str("DEP0152")
			for _, k := range keys {
				key := m.str(k)
				r.MoveFrame(s.callbackRead)
				v, err := goutil.Get(r, details, key)
				if err != nil {
					return err
				}
				if err := fields.MapSet(key, v); err != nil {
					return err
				}
				data, err := r.NewArray(entry, key)
				if err != nil {
					return err
				}
				get, err := o.fieldGet.New(data)
				if err != nil {
					return err
				}
				set, err := o.fieldSet.New(data)
				if err != nil {
					return err
				}
				r.MoveFrame(s.callbackDeprecateGet)
				if get, err = util.Deprecate(r, get, msg, code); err != nil {
					return err
				}
				r.MoveFrame(s.callbackDeprecateSet)
				if set, err = util.Deprecate(r, set, msg, code); err != nil {
					return err
				}
				props = append(props, accessor{key, get, set})
			}
			r.MoveFrame(s.callbackDefine)
			for _, p := range props {
				if err := entry.DefineAccessorProperty(p.key, p.get, p.set, true, true); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return r.InFrame(s.callbackEnqueue, js.Value{}, func() error { return m.enqueue(entry) })
}

// startPerf is startPerf(target, key, context): target[key] = { ...context, startTime: now() }.
func (m *mod) startPerf(target, key, context js.Value) error {
	r, s := m.r, &m.sites
	return r.InFrame(s.startSpread, js.Value{}, func() error {
		ctx, err := r.NewObject()
		if err != nil {
			return err
		}
		if err := ctx.CopyDataProperties(context); err != nil {
			return err
		}
		r.MoveFrame(s.startNow)
		if err := ctx.DefineDataProperty("startTime", r.Number(now()), true, true, true); err != nil {
			return err
		}
		r.MoveFrame(s.startSet)
		return goutil.Set(r, target, key, ctx)
	})
}

// stopPerf is stopPerf(target, key, context): the entry of the time since startPerf's, enqueued.
func (m *mod) stopPerf(target, key, context js.Value) error {
	r, s := m.r, &m.sites
	return r.InFrame(s.stopRead, js.Value{}, func() error {
		ctx, err := goutil.Get(r, target, key)
		if err != nil || !ctx.ToBoolean() {
			return err
		}
		var start, name, typ, d1, d2 js.Value
		for _, rd := range []struct {
			site js.FrameSite
			dst  *js.Value
			key  string
		}{{s.stopStart, &start, "startTime"}, {s.stopName, &name, "name"}, {s.stopType, &typ, "type"}} {
			r.MoveFrame(rd.site)
			if *rd.dst, err = goutil.Get(r, ctx, m.str(rd.key)); err != nil {
				return err
			}
		}
		r.MoveFrame(s.stopNow)
		duration, err := goutil.Sub(r, r.Number(now()), start)
		if err != nil {
			return err
		}
		detail, err := r.NewObject()
		if err != nil {
			return err
		}
		r.MoveFrame(s.stopDetail)
		if d1, err = goutil.Get(r, ctx, m.str("detail")); err != nil {
			return err
		}
		if err := detail.CopyDataProperties(d1); err != nil {
			return err
		}
		if context.IsUndefined() {
			return m.stopEnqueue(name, typ, start, duration, detail)
		}
		r.MoveFrame(s.stopContextDetail)
		if d2, err = goutil.Get(r, context, m.str("detail")); err != nil {
			return err
		}
		if err := detail.CopyDataProperties(d2); err != nil {
			return err
		}
		return m.stopEnqueue(name, typ, start, duration, detail)
	})
}

func (m *mod) stopEnqueue(name, typ, start, duration, detail js.Value) error {
	r, s := m.r, &m.sites
	r.MoveFrame(s.stopCreate)
	entry, err := m.newNodeEntry(name, typ, start, duration, detail)
	if err != nil {
		return err
	}
	r.MoveFrame(s.stopEnqueue)
	return m.enqueue(entry)
}

// now is internal/perf/utils' now().
func now() float64 {
	n, _ := eventloop.Now().Number()
	return n
}
