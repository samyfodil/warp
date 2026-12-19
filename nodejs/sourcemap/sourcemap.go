// Package sourcemap is node 23.11.1's lib/internal/source_map in Go: the SourceMap class
// (source_map.js), the cache of the maps the module loaders find (source_map_cache.js and
// source_map_cache_map.js), and the stack trace formatting that maps a trace's frames through them
// (prepare_stack_trace.js).
package sourcemap

import (
	"math"
	"slices"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

// internal/source_map/source_map: SourceMap decodes a Source Map V3 payload's mappings and finds the
// entry of a generated position. The mappings are Go's while their lines and columns are finite
// numbers, which they are unless a section's offset is something else; then, and once [kMappings]
// hands them out, they are node's array of arrays, and each operation is node's on it. The payload's
// values are read and converted as node reads them. The scratch objects node's code makes (the char
// iterator, the base64 table, the lists of a map's sources) are Go's: no code reaches them but a
// patch of the builtin prototypes, which node's lib does not defend against either.

const mapScript = "node:internal/source_map/source_map"

func init() { builtin.RegisterInternal("internal/source_map/source_map", loadSourceMap) }

// A SourceMap's private fields: the payload's clone, the lineLengths it was given, node's mappings
// (filled once they are JS's), and the sources and names Go's mappings refer to.
var (
	payloadField     = js.NewPrivate("#payload")
	lineLengthsField = js.NewPrivate("#lineLengths")
	mappingsField    = js.NewPrivate("#mappings")
	valuesField      = js.NewPrivate("#values")
)

// base64 is node's base64Map: a digit's value, -1 for a unit that is none (base64Map's undefined,
// which the decoding's bit operations take as 0).
var base64 = func() (t [128]int8) {
	for i := range t {
		t[i] = -1
	}
	for i, c := range "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/" {
		t[c] = int8(i)
	}
	return t
}()

type mapLib struct {
	r *js.Runtime
	l *goutil.Lib
	f *goutil.Frames

	arrayIsArray, arraySlice, arraySort, charAt js.Value // primordials
	kMappings, sourceMap                        js.Value
	compare                                     js.Value // compareSourceMapEntry, which node's sort of JS mappings calls
	entryLit                                    *goutil.Literal
}

// A sourceMap is a SourceMap's Go state: its mappings, sorted, while they are Go's.
type sourceMap struct {
	entries []entry
	js      bool // the mappings are #mappings
}

// An entry is one mapping: its generated line and column and, unless short, its source (an index
// in #values, -1 for undefined), original line and column, and name (likewise).
type entry struct {
	line, col, srcLine, srcCol float64
	src, name                  int32
	short                      bool
}

func libOf(r *js.Runtime) *mapLib {
	type key struct{}
	if m, ok := r.Data(key{}).(*mapLib); ok {
		return m
	}
	m := &mapLib{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, mapScript)}
	r.SetData(key{}, m)
	return m
}

func loadSourceMap(r *js.Runtime, module js.Value) error {
	m := libOf(r)
	if err := builtin.Take(r, m.l,
		builtin.Prim(&m.arrayIsArray, "ArrayIsArray"), builtin.Prim(&m.arraySlice, "ArrayPrototypeSlice"),
		builtin.Prim(&m.arraySort, "ArrayPrototypeSort"), builtin.Prim(&m.charAt, "StringPrototypeCharAt"),
		builtin.Imp("internal/validators", nil),
	); err != nil {
		return err
	}
	sym, err := r.NewSymbol("kMappings")
	if err != nil {
		return err
	}
	m.kMappings = sym.Keep()
	cmp, err := r.NewFunction("compareSourceMapEntry", m.compareJS)
	if err != nil {
		return err
	}
	if err := cmp.DefineDataProperty("length", r.Number(2), false, false, true); err != nil {
		return err
	}
	m.compare = cmp.Keep()
	m.entryLit = goutil.NewLiteral("generatedLine", "generatedColumn", "originalSource", "originalLine",
		"originalColumn", "name")
	class, err := goutil.Class(r, "SourceMap", 1, r.NewScopedFunction, m.construct)
	if err != nil {
		return err
	}
	m.sourceMap = class.Keep()
	proto, err := m.l.Get(class, "prototype")
	if err != nil {
		return err
	}
	if err := goutil.DefineMethods(r, proto,
		goutil.NewMethod("payload", "get payload", 0, m.payloadJS),
		goutil.NewMethod(m.kMappings, "get [kMappings]", 0, m.mappingsJS),
		goutil.NewMethod("lineLengths", "get lineLengths", 0, m.lineLengthsJS),
		goutil.NewMethod("findEntry", "findEntry", 2, m.findEntryJS),
		goutil.NewMethod("findOrigin", "findOrigin", 2, m.findOriginJS),
	); err != nil {
		return err
	}
	exports, err := m.l.Scope("kMappings", m.kMappings, "SourceMap", class)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// construct is SourceMap's constructor(payload, { lineLengths } = { __proto__: null }).
func (m *mapLib) construct(c js.FunctionCall) (js.Value, error) {
	r := m.r
	this, payload, options := c.This, c.Argument(0), c.Argument(1)
	x := &goutil.Run{L: m.l, F: m.f, Name: "SourceMap", Ctor: true}
	err := m.f.Construct("SourceMap", 137, 26, this, func() error {
		var lineLengths js.Value
		if !options.IsUndefined() {
			lineLengths = x.Do(137, 26, func() (js.Value, error) {
				return goutil.Destructure(r, options, "lineLengths",
					"(intermediate value)(intermediate value)(intermediate value)")
			})
		}
		clone := x.Do(145, 21, func() (js.Value, error) { return m.clone(payload) })
		if x.Err != nil {
			return x.Err
		}
		values, err := r.NewArray()
		if err != nil {
			return err
		}
		mappings, err := r.NewArray()
		if err != nil {
			return err
		}
		p := &parser{m: m, s: &sourceMap{}, values: values, mappings: mappings}
		x.Do(146, 30, func() (js.Value, error) {
			return m.l.In(m.f, "#parseMappingPayload", 174, 23, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
				p.parsePayload(y, clone)
				return js.Value{}
			})
		})
		if !x.Prim(147, 9, m.arrayIsArray, lineLengths).ToBoolean() || !x.Length(147, 50, lineLengths).ToBoolean() {
			lineLengths = js.Value{}
		}
		if x.Err != nil {
			return x.Err
		}
		for _, f := range []struct {
			field js.Private
			v     js.Value
		}{{payloadField, clone}, {lineLengthsField, lineLengths}, {valuesField, values}, {mappingsField, mappings}} {
			if err := this.SetPrivate(f.field, f.v); err != nil {
				return err
			}
		}
		return r.SetHostData(this, p.s)
	})
	return this, err
}

// clone is cloneSourceMapV3(payload): payload's own enumerable properties copied, and each that is
// an array sliced.
func (m *mapLib) clone(payload js.Value) (js.Value, error) {
	return m.l.In(m.f, "cloneSourceMapV3", 365, 3, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		x.Do(365, 3, func() (js.Value, error) {
			return util.Validate(m.r, util.ValidateObject, payload, x.Str("payload"))
		})
		o := x.Object()
		x.Do(366, 15, func() (js.Value, error) { return js.Value{}, o.CopyDataProperties(payload) })
		if x.Err != nil {
			return js.Value{}
		}
		keys, err := o.Keys()
		if x.Fail(err); x.Err != nil {
			return js.Value{}
		}
		for _, k := range keys {
			v := x.Get(369, 29, o, k)
			if x.Prim(369, 9, m.arrayIsArray, v).ToBoolean() {
				x.Set(370, 14, o, k, x.Prim(370, 22, m.arraySlice, v))
			}
			if x.Err != nil {
				return js.Value{}
			}
		}
		return o
	})
}

// state is this's Go state, or the TypeError of reading the private member member from an object
// that is no SourceMap, at line:col.
func (m *mapLib) state(x *goutil.Run, line, col int, this js.Value, member string) *sourceMap {
	if d, ok := m.r.HostData(this); ok {
		if s, ok := d.(*sourceMap); ok {
			return s
		}
	}
	x.Do(line, col, func() (js.Value, error) {
		return js.Value{}, m.r.ThrowTypeError("Cannot read private member %s from an object whose class did not declare it", member)
	})
	return nil
}

func (m *mapLib) payloadJS(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "get payload", 156, 34, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if m.state(x, 156, 34, c.This, "#payload") == nil {
			return js.Value{}
		}
		p, err := c.This.GetPrivate(payloadField)
		x.Fail(err)
		return x.Do(156, 12, func() (js.Value, error) { return m.clone(p) })
	})
}

func (m *mapLib) mappingsJS(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "get [kMappings]", 160, 17, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		s := m.state(x, 160, 17, c.This, "#mappings")
		if s == nil {
			return js.Value{}
		}
		return m.toJS(x, c.This, s)
	})
}

func (m *mapLib) lineLengthsJS(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "get lineLengths", 167, 14, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if m.state(x, 167, 14, c.This, "#lineLengths") == nil {
			return js.Value{}
		}
		ll, err := c.This.GetPrivate(lineLengthsField)
		if x.Fail(err); x.Err != nil || !ll.ToBoolean() {
			return js.Value{}
		}
		return x.Prim(168, 14, m.arraySlice, ll)
	})
}

// toJS is #mappings: node's array of arrays, made of Go's mappings the first time.
func (m *mapLib) toJS(x *goutil.Run, this js.Value, s *sourceMap) js.Value {
	arr, err := this.GetPrivate(mappingsField)
	if x.Fail(err); x.Err != nil || s.js {
		return arr
	}
	values, err := this.GetPrivate(valuesField)
	if x.Fail(err); x.Err != nil {
		return js.Value{}
	}
	if x.Fail(m.materialize(arr, values, s.entries)); x.Err != nil {
		return js.Value{}
	}
	s.entries, s.js = nil, true
	return arr
}

// materialize appends entries to arr as node's mappings, their sources and names from values.
func (m *mapLib) materialize(arr, values js.Value, entries []entry) error {
	r := m.r
	n, err := arr.Length()
	if err != nil {
		return err
	}
	return r.HandleScope(func() error {
		for i, e := range entries {
			var a js.Value
			if e.short {
				a, err = r.NewArray(r.Number(e.line), r.Number(e.col))
			} else {
				var src, name js.Value
				if src, err = valueAt(values, e.src); err != nil {
					return err
				}
				if name, err = valueAt(values, e.name); err != nil {
					return err
				}
				a, err = r.NewArray(r.Number(e.line), r.Number(e.col), src, r.Number(e.srcLine), r.Number(e.srcCol), name)
			}
			if err != nil {
				return err
			}
			if err := arr.SetIndex(n+int64(i), a); err != nil {
				return err
			}
		}
		return nil
	})
}

func valueAt(values js.Value, i int32) (js.Value, error) {
	if i < 0 {
		return js.Value{}, nil
	}
	return values.GetIndex(int64(i))
}

// findEntryJS is findEntry(lineOffset, columnOffset): the last mapping at or before the position,
// by binary search.
func (m *mapLib) findEntryJS(c js.FunctionCall) (js.Value, error) {
	lineOffset, columnOffset := c.Argument(0), c.Argument(1)
	return m.l.In(m.f, "findEntry", 199, 22, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		s := m.state(x, 199, 22, c.This, "#mappings")
		if s == nil {
			return js.Value{}
		}
		if s.js {
			return m.findEntryInJS(x, c.This, lineOffset, columnOffset)
		}
		return m.findEntryInGo(x, c.This, s, lineOffset, columnOffset)
	})
}

// before is lineOffset < line || (lineOffset === line && columnOffset < col), its comparisons at
// line:ltCol and line+1:colCol.
func before(x *goutil.Run, line, ltCol, colCol int, lineOffset, columnOffset js.Value, l, c float64) bool {
	if lineOffset.IsNumber() && columnOffset.IsNumber() {
		lo, _ := lineOffset.ToNumber()
		co, _ := columnOffset.ToNumber()
		return lo < l || lo == l && co < c
	}
	if x.Lt(line, ltCol, lineOffset, x.Number(l)) || x.Err != nil {
		return x.Err == nil
	}
	if !lineOffset.StrictEquals(x.Number(l)) {
		return false
	}
	return x.Lt(line+1, colCol, columnOffset, x.Number(c))
}

func (m *mapLib) findEntryInGo(x *goutil.Run, this js.Value, s *sourceMap, lineOffset, columnOffset js.Value) js.Value {
	first, count := 0, len(s.entries)
	for count > 1 {
		step := count >> 1
		middle := first + step
		e := &s.entries[middle]
		if before(x, 204, 22, 54, lineOffset, columnOffset, e.line, e.col) {
			count = step
		} else {
			first = middle
			count -= step
		}
		if x.Err != nil {
			return js.Value{}
		}
	}
	if len(s.entries) == 0 {
		return x.Object()
	}
	e := &s.entries[first]
	if first == 0 && before(x, 213, 40, 50, lineOffset, columnOffset, e.line, e.col) || x.Err != nil {
		return x.Object()
	}
	var src, name js.Value
	if !e.short {
		values, err := this.GetPrivate(valuesField)
		if err == nil {
			if src, err = valueAt(values, e.src); err == nil {
				name, err = valueAt(values, e.name)
			}
		}
		if x.Fail(err); x.Err != nil {
			return js.Value{}
		}
		return x.New(m.entryLit, x.Number(e.line), x.Number(e.col), src, x.Number(e.srcLine), x.Number(e.srcCol), name)
	}
	var undefined js.Value
	return x.New(m.entryLit, x.Number(e.line), x.Number(e.col), undefined, undefined, undefined, undefined)
}

// findEntryInJS is findEntry on node's mappings.
func (m *mapLib) findEntryInJS(x *goutil.Run, this, lineOffset, columnOffset js.Value) js.Value {
	arr, err := this.GetPrivate(mappingsField)
	x.Fail(err)
	at := func(line, col int, o js.Value, i float64) js.Value { return x.GetK(line, col, o, x.Number(i)) }
	// lineOffset < mapping[0] || (lineOffset === mapping[0] && columnOffset < mapping[1]), at line
	// and the next; idx are the columns of the three reads, lt of the two comparisons.
	before := func(line int, idx [3]int, lt [2]int, mapping js.Value) bool {
		if x.Lt(line, lt[0], lineOffset, at(line, idx[0], mapping, 0)) || x.Err != nil {
			return x.Err == nil
		}
		if !lineOffset.StrictEquals(at(line+1, idx[1], mapping, 0)) || x.Err != nil {
			return false
		}
		return x.Lt(line+1, lt[1], columnOffset, at(line+1, idx[2], mapping, 1))
	}
	count := x.Num(199, 32, x.Get(199, 32, arr, "length"))
	first := 0.0
	for count > 1 && x.Err == nil {
		step := float64(int32(count) >> 1)
		middle := first + step
		if before(204, [3]int{31, 34, 63}, [2]int{22, 54}, at(203, 37, arr, middle)) {
			count = step
		} else {
			first = middle
			count -= step
		}
	}
	entry := at(212, 33, arr, first)
	if x.Err != nil {
		return js.Value{}
	}
	if !entry.ToBoolean() || first == 0 && before(213, [3]int{47, 30, 57}, [2]int{40, 50}, entry) || x.Err != nil {
		return x.Object()
	}
	var fields [6]js.Value
	for i, col := range [6]int{27, 29, 28, 26, 28, 18} {
		fields[i] = at(220+i, col, entry, float64(i))
	}
	return x.New(m.entryLit, fields[:]...)
}

// findOriginJS is findOrigin(lineNumber, columnNumber): findEntry's mapping moved by the position's
// distance from it.
func (m *mapLib) findOriginJS(c js.FunctionCall) (js.Value, error) {
	lineNumber, columnNumber := c.Argument(0), c.Argument(1)
	return m.l.In(m.f, "findOrigin", 235, 24, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		find := x.Get(235, 24, c.This, "findEntry")
		one := x.Number(1)
		l, col := x.Sub(235, 45, lineNumber, one), x.Sub(235, 63, columnNumber, one)
		rng := x.CallFn(235, 33, find, c.This, "this.findEntry", l, col)
		for i, k := range []string{"originalSource", "originalLine", "originalColumn", "generatedLine", "generatedColumn"} {
			if x.Get(237+i, 13, rng, k).IsUndefined() || x.Err != nil {
				return x.Object()
			}
		}
		lineOffset := x.Sub(245, 35, lineNumber, x.Get(245, 43, rng, "generatedLine"))
		columnOffset := x.Sub(246, 39, columnNumber, x.Get(246, 47, rng, "generatedColumn"))
		name := x.Get(248, 7, rng, "name")
		fileName := x.Get(249, 23, rng, "originalSource")
		line := x.Add(250, 38, x.Get(250, 25, rng, "originalLine"), lineOffset)
		column := x.Add(251, 42, x.Get(251, 27, rng, "originalColumn"), columnOffset)
		if x.Err != nil {
			return js.Value{}
		}
		return x.Object("name", name, "fileName", fileName, "lineNumber", line, "columnNumber", column)
	})
}

// compareJS is compareSourceMapEntry(entry1, entry2), by line then column.
func (m *mapLib) compareJS(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "compareSourceMapEntry", 383, 48, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		var l, col [2]js.Value
		for i, e := range []js.Value{c.Argument(0), c.Argument(1)} {
			l[i], col[i] = x.GetK(383+i, 48, e, x.Number(0)), x.GetK(383+i, 48, e, x.Number(1))
		}
		if x.Err != nil {
			return js.Value{}
		}
		if !l[0].StrictEquals(l[1]) {
			return x.Sub(386, 24, l[0], l[1])
		}
		return x.Sub(388, 24, col[0], col[1])
	})
}

// A parser is a SourceMap's construction: its Go mappings, until it meets a section offset that is
// no finite number, and node's from then on.
type parser struct {
	m        *mapLib
	s        *sourceMap
	values   js.Value // #values
	nvals    int
	mappings js.Value // #mappings
}

// parsePayload is #parseMappingPayload: payload's sections, or payload as one map; then the sort.
func (p *parser) parsePayload(x *goutil.Run, payload js.Value) {
	m := p.m
	if x.Get(174, 23, payload, "sections").ToBoolean() {
		sections := x.Get(175, 41, payload, "sections")
		x.Do(175, 26, func() (js.Value, error) {
			return m.l.In(m.f, "#parseSections", 186, 34, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
				p.parseSections(y, sections)
				return js.Value{}
			})
		})
	} else if x.Err == nil {
		x.Do(177, 21, func() (js.Value, error) {
			return m.l.In(m.f, "#parseMap", 266, 29, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
				p.parseMap(y, payload, true, offsets{})
				return js.Value{}
			})
		})
	}
	if x.Err != nil {
		return
	}
	if p.s.js {
		x.Prim(179, 5, m.arraySort, p.mappings, m.compare)
		return
	}
	slices.SortStableFunc(p.s.entries, func(a, b entry) int {
		if a.line != b.line {
			return cmpFloat(a.line, b.line)
		}
		return cmpFloat(a.col, b.col)
	})
}

func cmpFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// offsets is where a map's mappings start: line and col, or lineV and colV when either is no finite
// number (generic: the mappings are node's from this map on).
type offsets struct {
	line, col   float64
	lineV, colV js.Value
	generic     bool
}

// parseSections is #parseSections(sections): each section's map, from its offset.
func (p *parser) parseSections(x *goutil.Run, sections js.Value) {
	m := p.m
	for i := 0.0; x.Err == nil; i++ {
		if !x.Lt(186, 23, x.Number(i), x.Get(186, 34, sections, "length")) || x.Err != nil {
			return
		}
		section := x.GetK(187, 31, sections, x.Number(i))
		mp := x.Get(188, 30, section, "map")
		line := x.Get(188, 50, x.Get(188, 43, section, "offset"), "line")
		col := x.Get(188, 71, x.Get(188, 64, section, "offset"), "column")
		if x.Err != nil {
			return
		}
		o := offsets{lineV: line, colV: col}
		var lok, cok bool
		o.line, lok = finite(line)
		o.col, cok = finite(col)
		o.generic = !lok || !cok
		x.Do(188, 21, func() (js.Value, error) {
			return m.l.In(m.f, "#parseMap", 266, 29, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
				p.parseMap(y, mp, false, o)
				return js.Value{}
			})
		})
	}
}

// finite is v's number when it is a finite one.
func finite(v js.Value) (float64, bool) {
	if !v.IsNumber() {
		return 0, false
	}
	f, _ := v.ToNumber()
	return f, !math.IsInf(f, 0) && !math.IsNaN(f)
}

// push appends v to #values and returns its index, -1 for undefined.
func (p *parser) push(x *goutil.Run, v js.Value) int32 {
	if v.IsUndefined() || x.Err != nil {
		return -1
	}
	x.Fail(p.values.SetIndex(int64(p.nvals), v))
	p.nvals++
	return int32(p.nvals - 1)
}

// pushJS appends the mapping of items to #mappings.
func (p *parser) pushJS(x *goutil.Run, items ...js.Value) {
	if x.Err != nil {
		return
	}
	a, err := p.m.r.NewArray(items...)
	if x.Fail(err); x.Err != nil {
		return
	}
	n, err := p.mappings.Length()
	if x.Fail(err); x.Err == nil {
		x.Fail(p.mappings.SetIndex(n, a))
	}
}

// parseMap is #parseMap(map, lineNumber, columnNumber): the map's sources, then its mappings
// decoded. own says map is the payload's clone, whose properties no code watches or changes: its
// names are then read once each where its names are a plain array.
func (p *parser) parseMap(x *goutil.Run, mp js.Value, own bool, o offsets) {
	if o.generic && !p.s.js {
		x.Fail(p.m.materialize(p.mappings, p.values, p.s.entries))
		p.s.entries, p.s.js = nil, true
	}
	srcStart, nsrc := p.nvals, 0
	var scratch js.Value
	for i := 0.0; x.Err == nil; i++ {
		srcs := x.Get(266, 29, mp, "sources")
		if !x.Lt(266, 23, x.Number(i), x.Get(266, 37, srcs, "length")) || x.Err != nil {
			break
		}
		url := x.GetK(267, 30, x.Get(267, 23, mp, "sources"), x.Number(i))
		if url.IsObject() {
			// The keys node's write-only maps take it as: its conversions are the user's code.
			if !scratch.IsObject() {
				scratch = x.Object()
			}
			x.SetK(268, 32, scratch, url, url)
			x.SetK(270, 20, scratch, url, x.Bool(true))
		}
		if x.Err != nil {
			break
		}
		x.Fail(p.values.SetIndex(int64(p.nvals), url))
		p.nvals++
		nsrc++
		if content := x.Get(272, 15, mp, "sourcesContent"); !content.IsNullish() && x.GetK(272, 31, content, x.Number(i)).ToBoolean() {
			v := x.GetK(273, 59, x.Get(273, 45, mp, "sourcesContent"), x.Number(i))
			if url.IsObject() {
				x.SetK(273, 33, scratch, url, v)
			}
		}
	}
	it := p.chars(x, x.Get(276, 59, mp, "mappings"))
	if x.Err != nil {
		return
	}
	sourceRef := func(i float64) int32 {
		if i < 0 || i >= float64(nsrc) {
			return -1
		}
		return int32(srcStart) + int32(i)
	}
	names := p.ownNames(x, mp, own)
	line, col, lineV, colV := o.line, o.col, o.lineV, o.colV
	var sourceIndex, sourceLine, sourceCol, nameIndex float64
	src := sourceRef(0)
	for x.Err == nil {
		if u, ok := it.peek(x, 279, 30); ok && u == ',' {
			it.next(x, 280, 28)
		} else {
			for x.Err == nil {
				if u, ok := it.peek(x, 282, 35); !ok || u != ';' {
					break
				}
				if o.generic {
					lineV, colV = x.Add(283, 22, lineV, x.Number(1)), x.Number(0)
				} else {
					line, col = line+1, 0
				}
				it.next(x, 285, 30)
			}
			if x.Err != nil || !it.hasNext(x, 287, 33) {
				break
			}
		}
		d := it.vlq(x, 291, 23)
		if o.generic {
			colV = x.Add(291, 20, colV, x.Number(d))
		} else {
			col += d
		}
		if u, ok := it.peek(x, 292, 42); ok && (u == ',' || u == ';') {
			if o.generic {
				p.pushJS(x, lineV, colV)
			} else {
				p.s.entries = append(p.s.entries, entry{line: line, col: col, short: true})
			}
			continue
		}
		if delta := it.vlq(x, 297, 32); delta != 0 {
			sourceIndex += delta
			src = sourceRef(sourceIndex)
		}
		sourceLine += it.vlq(x, 302, 27)
		sourceCol += it.vlq(x, 303, 29)
		name := int32(-1)
		if u, ok := it.peek(x, 306, 43); !ok || u != ',' && u != ';' {
			nameIndex += it.vlq(x, 307, 22)
			name = names.at(x, p, mp, nameIndex)
		}
		if x.Err != nil {
			return
		}
		if !o.generic {
			p.s.entries = append(p.s.entries, entry{line: line, col: col, src: src, srcLine: sourceLine,
				srcCol: sourceCol, name: name})
			continue
		}
		srcV, err := valueAt(p.values, src)
		var nameV js.Value
		if err == nil {
			nameV, err = valueAt(p.values, name)
		}
		if x.Fail(err); x.Err == nil {
			p.pushJS(x, lineV, colV, srcV, x.Number(sourceLine), x.Number(sourceCol), nameV)
		}
	}
}

// A nameReader reads map.names?.[nameIndex] for a map's mappings: from the payload's clone with
// a plain array of names, each index once; else as node reads it, each time.
type nameReader struct {
	own   bool
	names js.Value
	refs  map[float64]int32
}

func (p *parser) ownNames(x *goutil.Run, mp js.Value, own bool) *nameReader {
	n := &nameReader{}
	if !own {
		return n
	}
	names := x.Get(308, 20, mp, "names")
	if names.IsArray() {
		n.own, n.names, n.refs = true, names, map[float64]int32{}
	}
	return n
}

// at is the #values index of map.names?.[i], read at 308.
func (n *nameReader) at(x *goutil.Run, p *parser, mp js.Value, i float64) int32 {
	if !n.own {
		names := x.Get(308, 20, mp, "names")
		if names.IsNullish() {
			return -1
		}
		return p.push(x, x.GetK(308, 27, names, x.Number(i)))
	}
	if ref, ok := n.refs[i]; ok {
		return ref
	}
	v, isData, found, err := n.names.OwnDataProperty(x.Number(i))
	if x.Fail(err); x.Err != nil {
		return -1
	}
	if !found || !isData {
		return p.push(x, x.GetK(308, 27, n.names, x.Number(i)))
	}
	ref := p.push(x, v)
	n.refs[i] = ref
	return ref
}

// chars is node's StringCharIterator over a map's mappings: Go's over a string's units, node's
// StringPrototypeCharAt calls over anything else.
type chars struct {
	m     *mapLib
	units []uint16
	str   bool
	v     js.Value
	pos   float64
}

func (p *parser) chars(x *goutil.Run, v js.Value) *chars {
	c := &chars{m: p.m, v: v}
	if v.IsString() {
		units, err := v.AppendUnits(nil)
		x.Fail(err)
		c.units, c.str = units, true
	}
	return c
}

// at is StringPrototypeCharAt(this._string, pos) in the iterator's method name, called at
// line:col, at mline:mcol in it: the unit, ok false for "".
func (c *chars) at(x *goutil.Run, name string, line, col, mline, mcol int, pos float64) (uint16, bool) {
	if c.str {
		if pos < float64(len(c.units)) {
			return c.units[int(pos)], true
		}
		return 0, false
	}
	if x.Err != nil {
		return 0, false
	}
	s := x.Do(line, col, func() (js.Value, error) {
		return c.m.l.In(c.m.f, "StringCharIterator."+name, mline, mcol, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			return y.Prim(mline, mcol, c.m.charAt, c.v, y.Number(pos))
		})
	})
	var buf [2]uint16
	units, err := s.AppendUnits(buf[:0])
	if x.Fail(err); x.Err != nil || len(units) == 0 {
		return 0, false
	}
	return units[0], true
}

// peek is stringCharIterator.peek() called at line:col.
func (c *chars) peek(x *goutil.Run, line, col int) (uint16, bool) {
	return c.at(x, "peek", line, col, 110, 12, c.pos)
}

// next is stringCharIterator.next() called at line:col.
func (c *chars) next(x *goutil.Run, line, col int) (uint16, bool) {
	pos := c.pos
	c.pos++
	return c.at(x, "next", line, col, 103, 12, pos)
}

// hasNext is stringCharIterator.hasNext() called at line:col.
func (c *chars) hasNext(x *goutil.Run, line, col int) bool {
	if c.str {
		return c.pos < float64(len(c.units))
	}
	var more bool
	x.Do(line, col, func() (js.Value, error) {
		return c.m.l.In(c.m.f, "StringCharIterator.hasNext", 117, 42, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			more = y.Lt(117, 27, y.Number(c.pos), y.Get(117, 42, c.v, "length"))
			return js.Value{}
		})
	})
	return more && x.Err == nil
}

// vlq is decodeVLQ(stringCharIterator) called at line:col.
func (c *chars) vlq(x *goutil.Run, line, col int) float64 {
	digit := func(y *goutil.Run) int32 {
		u, ok := c.next(y, 338, 42)
		if !ok || u >= 128 || base64[u] < 0 {
			return 0
		}
		return int32(base64[u])
	}
	if c.str {
		return decodeVLQ(func() int32 { return digit(x) })
	}
	var out float64
	x.Do(line, col, func() (js.Value, error) {
		return c.m.l.In(c.m.f, "decodeVLQ", 338, 42, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			out = decodeVLQ(func() int32 { return digit(y) })
			return js.Value{}
		})
	})
	return out
}

// decodeVLQ is node's decodeVLQ over the digits next yields, with its JS number arithmetic: a
// digit shifted past 32 bits wraps, and the sign bit of a negative value is set, so that a value
// of 0 with the sign is -2^31.
func decodeVLQ(next func() int32) float64 {
	var result float64
	var shift uint32
	for {
		d := next()
		result += float64(int32(uint32(d&31) << (shift & 31)))
		shift += 5
		if d&32 == 0 {
			break
		}
	}
	n := int64(result)
	negative := int32(n) & 1
	v := uint32(n) >> 1
	if negative == 0 {
		return float64(v)
	}
	return float64(int32(-int64(v)) | math.MinInt32)
}
