package sourcemap

import (
	"cmp"
	"math"
	"slices"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/source_map/source_map_cache_map: SourceMapCacheMap, source map entries by URL, each held
// by its module instance (as its [source_map_data_private_symbol]) and reached through a weak
// reference to that instance, so an entry goes when its module does. cacheMap is its state: node's
// map of key to WeakRef, in the order its keys came; an entry whose instance the collector took is
// dropped when the map is next sized or written (node's FinalizationRegistry cleanup). The source
// map cache's own map is a cacheMap with no object.

const cacheMapScript = "node:internal/source_map/source_map_cache_map"

type cacheMap struct {
	r       *js.Runtime
	sym     js.Value // source_map_data_private_symbol
	entries []mapEntry
	index   map[string]int // a string key's entry
	seq     uint64         // the last entry's seq
}

// A mapEntry is a key, a string's in name and any other value's, kept, in key, with the module
// instance its data is on. seq orders the entries as they came, which pruning keeps, so that an
// iterator goes on from the entry after the last one it gave.
type mapEntry struct {
	name  string
	key   js.Value
	isStr bool
	ref   js.Global
	seq   uint64
}

func newCacheMap(r *js.Runtime, sym js.Value) *cacheMap {
	return &cacheMap{r: r, sym: sym, index: map[string]int{}}
}

// find is the entry of key, -1 for none: Map's SameValueZero.
func (m *cacheMap) find(key js.Value) int {
	if key.IsString() {
		if i, ok := m.index[key.String()]; ok {
			return i
		}
		return -1
	}
	return slices.IndexFunc(m.entries, func(e mapEntry) bool {
		return !e.isStr && (e.key.StrictEquals(key) || isNaN(e.key) && isNaN(key))
	})
}

func isNaN(v js.Value) bool {
	if !v.IsNumber() {
		return false
	}
	f, err := v.ToNumber()
	return err == nil && math.IsNaN(f)
}

// put is #weakModuleMap.set(key, ref).
func (m *cacheMap) put(key js.Value, ref js.Global) {
	if i := m.find(key); i >= 0 {
		m.entries[i].ref = ref
		return
	}
	m.seq++
	e := mapEntry{ref: ref, isStr: key.IsString(), seq: m.seq}
	if e.isStr {
		e.name = key.String()
		m.index[e.name] = len(m.entries)
	} else {
		e.key = key.Keep()
	}
	m.entries = append(m.entries, e)
}

// after is the index of the first entry that came after the one with seq.
func (m *cacheMap) after(seq uint64) int {
	i, _ := slices.BinarySearchFunc(m.entries, seq+1, func(e mapEntry, s uint64) int { return cmp.Compare(e.seq, s) })
	return i
}

// weakRef is new SafeWeakRef(instance): a weak reference, or V8's TypeError for a target that
// cannot have one.
func weakRef(r *js.Runtime, instance js.Value) (js.Global, error) {
	if !instance.IsObject() {
		return js.Global{}, r.ThrowTypeError("WeakRef: invalid target")
	}
	g, err := r.NewGlobal(instance)
	if err != nil {
		return js.Global{}, err
	}
	g.SetWeak()
	return g, nil
}

// set is set(keys, sourceMapData, moduleInstance) for keys that are strings.
func (m *cacheMap) set(keys []string, data, instance js.Value) error {
	ref, err := weakRef(m.r, instance)
	if err != nil {
		return err
	}
	m.prune()
	for _, k := range keys {
		v, err := m.r.ToValue(k)
		if err != nil {
			return err
		}
		m.put(v, ref)
	}
	return instance.SetKey(m.sym, data)
}

// get is the data of key's instance, undefined when there is none or the collector took it.
func (m *cacheMap) get(key string) (js.Value, bool) {
	i, ok := m.index[key]
	if !ok {
		return js.Value{}, false
	}
	return m.data(m.entries[i])
}

func (m *cacheMap) data(e mapEntry) (js.Value, bool) {
	inst, ok := e.ref.Value()
	if !ok {
		return js.Value{}, false
	}
	v, err := inst.GetKey(m.sym)
	return v, err == nil
}

// prune drops the entries whose instance the collector took.
func (m *cacheMap) prune() {
	live := m.entries[:0]
	for _, e := range m.entries {
		if _, ok := e.ref.Value(); ok {
			live = append(live, e)
		}
	}
	if len(live) == len(m.entries) {
		return
	}
	clear(m.entries[len(live):])
	m.entries = live
	clear(m.index)
	for i, e := range m.entries {
		if e.isStr {
			m.index[e.name] = i
		}
	}
}

func (m *cacheMap) size() int {
	m.prune()
	return len(m.entries)
}

// each calls f with the string key and data of each live entry, in the map's order.
func (m *cacheMap) each(f func(key string, data js.Value) error) error {
	for _, e := range slices.Clone(m.entries) {
		if !e.isStr {
			continue
		}
		if v, ok := m.data(e); ok {
			if err := f(e.name, v); err != nil {
				return err
			}
		}
	}
	return nil
}

type cacheMapLib struct {
	r            *js.Runtime
	l            *goutil.Lib
	f            *goutil.Frames
	forEach, sym js.Value
}

func loadCacheMap(r *js.Runtime, module js.Value) error {
	m := &cacheMapLib{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, cacheMapScript)}
	if err := builtin.Take(r, m.l, builtin.Prim(&m.forEach, "ArrayPrototypeForEach")); err != nil {
		return err
	}
	sym, err := builtin.PrivateSymbol(r, "source_map_data_private_symbol")
	if err != nil {
		return err
	}
	m.sym = sym
	class, err := goutil.Class(r, "SourceMapCacheMap", 0, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		return c.This, r.SetHostData(c.This, newCacheMap(r, m.sym))
	})
	if err != nil {
		return err
	}
	proto, err := m.l.Get(class, "prototype")
	if err != nil {
		return err
	}
	iterator, err := r.Symbol("iterator")
	if err != nil {
		return err
	}
	if err := goutil.DefineMethods(r, proto,
		goutil.NewMethod("set", "set", 3, m.setJS),
		goutil.NewMethod("get", "get", 1, m.getJS),
		goutil.NewMethod("size", "get size", 0, m.sizeJS),
		goutil.NewMethod(iterator, "[Symbol.iterator]", 0, m.iteratorJS),
	); err != nil {
		return err
	}
	if err := proto.SetIntegrityLevel(true); err != nil {
		return err
	}
	exports, err := m.l.Scope("SourceMapCacheMap", class)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// state is this's map, or the TypeError of reading the private member member from an object that
// is no SourceMapCacheMap, at line:col.
func (m *cacheMapLib) state(x *goutil.Run, line, col int, this js.Value, member string) *cacheMap {
	if d, ok := m.r.HostData(this); ok {
		if s, ok := d.(*cacheMap); ok {
			return s
		}
	}
	x.Do(line, col, func() (js.Value, error) {
		return js.Value{}, m.r.ThrowTypeError("Cannot read private member %s from an object whose class did not declare it", member)
	})
	return nil
}

func (m *cacheMapLib) setJS(c js.FunctionCall) (js.Value, error) {
	keys, data, instance := c.Argument(0), c.Argument(1), c.Argument(2)
	return m.l.In(m.f, "set", 64, 21, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		var s *cacheMap
		var ref js.Global
		x.Do(64, 21, func() (js.Value, error) {
			var err error
			ref, err = weakRef(m.r, instance)
			return js.Value{}, err
		})
		if x.Err != nil {
			return js.Value{}
		}
		each, err := m.r.NewScopedMethod("", 1, func(call js.FunctionCall) (js.Value, error) {
			return m.l.In(m.f, "", 65, 47, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
				if s = m.state(y, 65, 47, c.This, "#weakModuleMap"); s != nil {
					s.put(call.Argument(0), ref)
				}
				return js.Value{}
			})
		})
		if x.Fail(err); err != nil {
			return js.Value{}
		}
		x.Prim(65, 5, m.forEach, keys, each)
		x.Do(66, 50, func() (js.Value, error) { return js.Value{}, instance.SetKey(m.sym, data) })
		if s == nil {
			s = m.state(x, 67, 10, c.This, "#finalizationRegistry")
		}
		return js.Value{}
	})
}

func (m *cacheMapLib) getJS(c js.FunctionCall) (js.Value, error) {
	key := c.Argument(0)
	return m.l.In(m.f, "get", 75, 26, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		s := m.state(x, 75, 26, c.This, "#weakModuleMap")
		if s == nil {
			return js.Value{}
		}
		i := s.find(key)
		if i < 0 {
			return js.Value{}
		}
		v, _ := s.data(s.entries[i])
		return v
	})
}

func (m *cacheMapLib) sizeJS(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "get size", 88, 17, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if s := m.state(x, 88, 17, c.This, "#weakModuleMap"); s != nil {
			return x.Number(float64(s.size()))
		}
		return js.Value{}
	})
}

// iteratorJS is [SymbolIterator](): an iterator of [key, data] over the live entries, which goes
// on through entries set while it iterates.
func (m *cacheMapLib) iteratorJS(c js.FunctionCall) (js.Value, error) {
	r := m.r
	return m.l.In(m.f, "[Symbol.iterator]", 92, 27, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		s := m.state(x, 92, 27, c.This, "#weakModuleMap")
		if s == nil {
			return js.Value{}
		}
		var last uint64
		done := false
		next, err := r.NewScopedMethod("next", 0, func(js.FunctionCall) (js.Value, error) {
			for i := s.after(last); !done && i < len(s.entries); i++ {
				e := s.entries[i]
				last = e.seq
				v, ok := s.data(e)
				if !ok {
					continue
				}
				key := e.key
				if e.isStr {
					var err error
					if key, err = r.ToValue(e.name); err != nil {
						return js.Value{}, err
					}
				}
				pair, err := r.NewArray(key, v)
				if err != nil {
					return js.Value{}, err
				}
				return m.l.Scope("done", r.Bool(false), "value", pair)
			}
			done = true
			return m.l.Scope("value", js.Value{}, "done", r.Bool(true))
		})
		if x.Fail(err); err != nil {
			return js.Value{}
		}
		self, err := r.NewScopedMethod("[Symbol.iterator]", 0, func(call js.FunctionCall) (js.Value, error) {
			return call.This, nil
		})
		if x.Fail(err); err != nil {
			return js.Value{}
		}
		iterator, err := r.Symbol("iterator")
		if x.Fail(err); err != nil {
			return js.Value{}
		}
		o := x.Object()
		x.Do(105, 7, func() (js.Value, error) { return js.Value{}, o.DefineDataProperty(iterator, self, true, true, true) })
		x.Do(106, 7, func() (js.Value, error) { return js.Value{}, m.l.Define(o, "next", next) })
		return o
	})
}
