package v8

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

// v8, node 23.11.1's lib/v8.js in Go: the heap's statistics and snapshots, V8's flags, the
// serializers whose host objects are array buffer views, GCProfiler, and the exports of
// internal/heap_utils, internal/v8/startup_snapshot and internal/promise_hooks it passes on.

const v8Script = "node:v8"

func init() { builtin.RegisterInternal("v8", loadV8) }

// viewTags are arrayBufferViewTypeToIndex's: each view's Object.prototype.toString tag and index;
// index 10 is FastBuffer's.
var viewTags = map[string]int{
	"[object Int8Array]": 0, "[object Uint8Array]": 1, "[object Uint8ClampedArray]": 2,
	"[object Int16Array]": 3, "[object Uint16Array]": 4, "[object Int32Array]": 5,
	"[object Uint32Array]": 6, "[object Float32Array]": 7, "[object Float64Array]": 8,
	"[object DataView]": 9, "[object BigInt64Array]": 11, "[object BigUint64Array]": 12,
	"[object Float16Array]": 13,
}

var (
	heapStatisticsLit = goutil.NewLiteral("total_heap_size", "total_heap_size_executable", "total_physical_size",
		"total_available_size", "used_heap_size", "heap_size_limit", "malloced_memory", "peak_malloced_memory",
		"does_zap_garbage", "number_of_native_contexts", "number_of_detached_contexts",
		"total_global_handles_size", "used_global_handles_size", "external_memory")
	heapSpaceLit = goutil.NewLiteral("space_name", "space_size", "space_used_size", "space_available_size",
		"physical_space_size")
	heapCodeLit = goutil.NewLiteral("code_and_metadata_size", "bytecode_and_metadata_size",
		"external_script_source_size", "cpu_profiler_metadata_size")
)

const privateProfiler = "Cannot read private member #profiler from an object whose class did not declare it"

// v8Mod is the v8 module in a Runtime.
type v8Mod struct {
	lib *v8Lib

	buffer, serializer, deserializer, startupSnapshot, profiler, inspect js.Value
	fastBuffer, getValidatedPath, assert, getOptionValue, promiseHooks   js.Value
	cachedDataVersionTag, objectToString, jsonParse, uint8, errorCtor    js.Value
	cppTypes                                                             js.Value
	views                                                                [14]js.Value // arrayBufferViewIndexToType's

	getHeapSnapshot, getHeapStatistics, getHeapSpaceStatistics, getHeapCodeStatistics js.Value
	getCppHeapStatistics, setFlagsFromString, isStringOneByte, setNearHeapLimit       js.Value
	writeHeapSnapshot, serialize, deserialize, readRawBytes                           js.Value
	defaultSerializer, defaultDeserializer, gcProfiler                                js.Value
	writeHostObject, readHostObject, gcStart, gcStop                                  js.Value

	nearHeapLimitAdded bool
}

// gcProfilerField is a GCProfiler's #profiler: the binding's profiler while it runs.
type gcProfilerField struct{ p *gcProfiler }

func loadV8(r *js.Runtime, module js.Value) error {
	lib := libOf(r)
	m := &v8Mod{lib: lib}
	var hasInspector, takeCoverage, stopCoverage js.Value
	v := &m.views
	if err := builtin.Take(lib.r, lib.l,
		builtin.Prim(&v[0], "Int8Array"), builtin.Prim(&v[1], "Uint8Array"), builtin.Prim(&v[2], "Uint8ClampedArray"),
		builtin.Prim(&v[3], "Int16Array"), builtin.Prim(&v[4], "Uint16Array"), builtin.Prim(&v[5], "Int32Array"),
		builtin.Prim(&v[6], "Uint32Array"), builtin.Prim(&v[7], "Float32Array"), builtin.Prim(&v[8], "Float64Array"),
		builtin.Prim(&v[9], "DataView"), builtin.Prim(&v[11], "BigInt64Array"), builtin.Prim(&v[12], "BigUint64Array"),
		builtin.Prim(&v[13], "globalThis", "Float16Array"), builtin.Prim(&m.errorCtor, "Error"), builtin.Prim(&m.jsonParse, "JSONParse"),
		builtin.Prim(&m.objectToString, "ObjectPrototypeToString"),
		builtin.Imp("buffer", &m.buffer, "Buffer"), builtin.Imp("internal/validators", nil),
		builtin.Bind("serdes", &m.serializer, "Serializer"), builtin.Bind("serdes", &m.deserializer, "Deserializer"),
		builtin.Imp("internal/v8/startup_snapshot", &m.startupSnapshot, "namespace"),
		builtin.Bind("config", &hasInspector, "hasInspector"),
	); err != nil {
		return err
	}
	m.uint8 = v[1]
	if hasInspector.ToBoolean() {
		if err := builtin.Take(lib.r, lib.l, builtin.Bind("profiler", &takeCoverage, "takeCoverage"), builtin.Bind("profiler", &stopCoverage, "stopCoverage")); err != nil {
			return err
		}
	}
	if err := builtin.Take(lib.r, lib.l,
		builtin.Imp("internal/assert", &m.assert), builtin.Imp("internal/util/inspect", &m.inspect, "inspect"),
		builtin.Imp("internal/buffer", &m.fastBuffer, "FastBuffer"), builtin.Imp("internal/fs/utils", &m.getValidatedPath, "getValidatedPath"),
		builtin.Imp("internal/heap_utils", nil), builtin.Imp("internal/promise_hooks", &m.promiseHooks),
		builtin.Imp("internal/options", &m.getOptionValue, "getOptionValue"),
		builtin.Bind("v8", &m.cachedDataVersionTag, "cachedDataVersionTag"),
	); err != nil {
		return err
	}
	v[10] = m.fastBuffer
	heap := lib.heap
	types, err := r.NewArray(lib.l.Key("brief"), lib.l.Key("detailed"))
	if err != nil {
		return err
	}
	m.cppTypes = types.Keep()
	if err := lib.l.Functions(
		goutil.Declare(&m.writeHeapSnapshot, "writeHeapSnapshot", 2, m.writeHeapSnapshotJS),
		goutil.Declare(&m.getHeapSnapshot, "getHeapSnapshot", 1, m.getHeapSnapshotJS),
		goutil.Declare(&m.setFlagsFromString, "setFlagsFromString", 1, m.setFlagsFromStringJS),
		goutil.Declare(&m.isStringOneByte, "isStringOneByteRepresentation", 1, m.isStringOneByteJS),
		goutil.Declare(&m.getHeapStatistics, "getHeapStatistics", 0, m.getHeapStatisticsJS),
		goutil.Declare(&m.getHeapSpaceStatistics, "getHeapSpaceStatistics", 0, m.getHeapSpaceStatisticsJS),
		goutil.Declare(&m.getHeapCodeStatistics, "getHeapCodeStatistics", 0, m.getHeapCodeStatisticsJS),
		goutil.Declare(&m.setNearHeapLimit, "setHeapSnapshotNearHeapLimit", 1, m.setNearHeapLimitJS),
		goutil.Declare(&m.getCppHeapStatistics, "getCppHeapStatistics", 0, m.getCppHeapStatisticsJS),
		goutil.Declare(&m.readRawBytes, "readRawBytes", 1, m.readRawBytesJS),
		goutil.Declare(&m.serialize, "serialize", 1, m.serializeJS),
		goutil.Declare(&m.deserialize, "deserialize", 1, m.deserializeJS),
	); err != nil {
		return err
	}
	if err := m.serdes(); err != nil {
		return err
	}
	if err := m.defineGCProfiler(); err != nil {
		return err
	}
	exports, err := lib.l.Scope(
		"cachedDataVersionTag", m.cachedDataVersionTag, "getHeapSnapshot", m.getHeapSnapshot,
		"getHeapStatistics", m.getHeapStatistics, "getHeapSpaceStatistics", m.getHeapSpaceStatistics,
		"getHeapCodeStatistics", m.getHeapCodeStatistics, "getCppHeapStatistics", m.getCppHeapStatistics,
		"setFlagsFromString", m.setFlagsFromString, "Serializer", m.serializer, "Deserializer", m.deserializer,
		"DefaultSerializer", m.defaultSerializer, "DefaultDeserializer", m.defaultDeserializer,
		"deserialize", m.deserialize, "takeCoverage", takeCoverage, "stopCoverage", stopCoverage,
		"serialize", m.serialize, "writeHeapSnapshot", m.writeHeapSnapshot, "promiseHooks", m.promiseHooks,
		"queryObjects", heap.queryObjects, "startupSnapshot", m.startupSnapshot,
		"setHeapSnapshotNearHeapLimit", m.setNearHeapLimit, "GCProfiler", m.gcProfiler,
		"isStringOneByteRepresentation", m.isStringOneByte,
	)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// serdes puts the JS methods on the binding's Serializer and Deserializer, and makes
// DefaultSerializer and DefaultDeserializer.
func (m *v8Mod) serdes() error {
	lib, r := m.lib, m.lib.r
	serProto, err := m.serializer.Get("prototype")
	if err != nil {
		return err
	}
	if err := lib.l.Set(serProto, "_getDataCloneError", m.errorCtor); err != nil {
		return err
	}
	desProto, err := m.deserializer.Get("prototype")
	if err != nil {
		return err
	}
	if err := lib.l.Set(desProto, "readRawBytes", m.readRawBytes); err != nil {
		return err
	}
	ser, err := goutil.Subclass(r, "DefaultSerializer", 0, m.serializer, r.NewScopedFunction, m.newDefaultSerializer)
	if err != nil {
		return err
	}
	m.defaultSerializer = ser.Keep()
	proto, err := ser.Get("prototype")
	if err != nil {
		return err
	}
	if err := goutil.DefineMethods(lib.r, proto, goutil.NewMethod("_writeHostObject", "_writeHostObject", 1, m.writeHostObjectJS).Into(&m.writeHostObject)); err != nil {
		return err
	}
	des, err := goutil.Subclass(r, "DefaultDeserializer", 0, m.deserializer, r.NewScopedFunction, m.newDefaultDeserializer)
	if err != nil {
		return err
	}
	m.defaultDeserializer = des.Keep()
	if proto, err = des.Get("prototype"); err != nil {
		return err
	}
	return goutil.DefineMethods(lib.r, proto, goutil.NewMethod("_readHostObject", "_readHostObject", 0, m.readHostObjectJS).Into(&m.readHostObject))
}

func (m *v8Mod) defineGCProfiler() error {
	r := m.lib.r
	class, err := goutil.Class(r, "GCProfiler", 0, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.SetHostData(c.This, &gcProfilerField{})
	})
	if err != nil {
		return err
	}
	m.gcProfiler = class.Keep()
	proto, err := class.Get("prototype")
	if err != nil {
		return err
	}
	return goutil.DefineMethods(m.lib.r, proto,
		goutil.NewMethod("start", "start", 0, m.gcStartJS).Into(&m.gcStart),
		goutil.NewMethod("stop", "stop", 0, m.gcStopJS).Into(&m.gcStop),
	)
}

// in runs body as the function name of node:v8, called on c.This, at line:col.
func (m *v8Mod) in(c js.FunctionCall, name string, line, col int, callee js.Value, body func(x *goutil.Run) js.Value) (js.Value, error) {
	return m.lib.l.In(m.lib.fv8, name, line, col, c.This, callee, body)
}

func (m *v8Mod) writeHeapSnapshotJS(c js.FunctionCall) (js.Value, error) {
	filename, options := c.Argument(0), c.Argument(1)
	return m.in(c, "writeHeapSnapshot", 86, 16, m.writeHeapSnapshot, func(x *goutil.Run) js.Value {
		if !filename.IsUndefined() {
			filename = x.Call(86, 16, m.getValidatedPath, js.Value{}, "getValidatedPath", filename)
		}
		_, numeric := m.lib.heap.snapshotOptions(x, 88, options)
		return x.Do(89, 10, func() (js.Value, error) { return triggerHeapSnapshot(m.lib.r, filename, numeric) })
	})
}

func (m *v8Mod) getHeapSnapshotJS(c js.FunctionCall) (js.Value, error) {
	return m.in(c, "getHeapSnapshot", 102, 23, m.getHeapSnapshot, func(x *goutil.Run) js.Value {
		_, numeric := m.lib.heap.snapshotOptions(x, 102, c.Argument(0))
		handle := x.Do(103, 18, func() (js.Value, error) { return createHeapSnapshotStream(m.lib.r, numeric) })
		if x.Err == nil && !handle.ToBoolean() {
			x.Call(104, 3, m.assert, js.Value{}, "assert", handle)
		}
		return x.Construct(105, 10, m.lib.heap.class, handle)
	})
}

func (m *v8Mod) setFlagsFromStringJS(c js.FunctionCall) (js.Value, error) {
	flags := c.Argument(0)
	return m.in(c, "setFlagsFromString", 165, 3, m.setFlagsFromString, func(x *goutil.Run) js.Value {
		x.Do(165, 3, func() (js.Value, error) { return util.Validate(m.lib.r, util.ValidateString, flags, x.Str("flags")) })
		x.Do(166, 3, func() (js.Value, error) { return js.Value{}, setFlags(m.lib.r, flags.String()) })
		return js.Value{}
	})
}

func (m *v8Mod) isStringOneByteJS(c js.FunctionCall) (js.Value, error) {
	content := c.Argument(0)
	return m.in(c, "isStringOneByteRepresentation", 175, 3, m.isStringOneByte, func(x *goutil.Run) js.Value {
		x.Do(175, 3, func() (js.Value, error) {
			return util.Validate(m.lib.r, util.ValidateString, content, x.Str("content"))
		})
		if x.Err != nil {
			return js.Value{}
		}
		return x.Bool(oneByte(content.String()))
	})
}

func (m *v8Mod) getHeapStatisticsJS(js.FunctionCall) (js.Value, error) {
	s := statistics(m.lib.r)
	var values [14]js.Value
	for i, f := range s {
		values[i] = m.lib.r.Number(f)
	}
	return m.lib.l.New(heapStatisticsLit, values[:]...)
}

func (m *v8Mod) getHeapSpaceStatisticsJS(js.FunctionCall) (js.Value, error) {
	r := m.lib.r
	spaces := r.HeapSpaces()
	items := make([]js.Value, len(spaces))
	for i, s := range spaces {
		name, err := r.ToValue(s.Name)
		if err != nil {
			return js.Value{}, err
		}
		if items[i], err = m.lib.l.New(heapSpaceLit, name, r.Number(float64(s.Size)), r.Number(float64(s.Used)),
			r.Number(float64(s.Available)), r.Number(float64(s.Size))); err != nil {
			return js.Value{}, err
		}
	}
	return r.NewArray(items...)
}

func (m *v8Mod) getHeapCodeStatisticsJS(js.FunctionCall) (js.Value, error) {
	r := m.lib.r
	s := r.CodeStatistics()
	return m.lib.l.New(heapCodeLit, r.Number(float64(s.MachineCode)), r.Number(float64(s.Bytecode)),
		r.Number(float64(s.Source)), r.Number(0))
}

func (m *v8Mod) setNearHeapLimitJS(c js.FunctionCall) (js.Value, error) {
	limit := c.Argument(0)
	r := m.lib.r
	return m.in(c, "setHeapSnapshotNearHeapLimit", 270, 3, m.setNearHeapLimit, func(x *goutil.Run) js.Value {
		x.Do(270, 3, func() (js.Value, error) {
			return util.Validate(r, util.ValidateUint32, limit, x.Str("limit"), x.Bool(true))
		})
		if x.Err != nil || m.nearHeapLimitAdded {
			return js.Value{}
		}
		opt := x.Call(272, 7, m.getOptionValue, js.Value{}, "getOptionValue", x.Str("--heapsnapshot-near-heap-limit"))
		if x.Err != nil || x.Num(272, 57, opt) > 0 {
			return js.Value{}
		}
		m.nearHeapLimitAdded = true
		n, _ := limit.ToNumber()
		nearHeapLimit(r, int(n))
		return js.Value{}
	})
}

func (m *v8Mod) getCppHeapStatisticsJS(c js.FunctionCall) (js.Value, error) {
	typ := c.Argument(0)
	return m.in(c, "getCppHeapStatistics", 287, 3, m.getCppHeapStatistics, func(x *goutil.Run) js.Value {
		if typ.IsUndefined() {
			typ = x.Str("detailed")
		}
		x.Do(287, 3, func() (js.Value, error) {
			return util.Validate(m.lib.r, util.ValidateOneOf, typ, x.Str("type"), m.cppTypes)
		})
		result := x.Do(288, 18, func() (js.Value, error) { return cppHeapStatistics(m.lib.r) })
		x.Set(289, 23, result, "detail_level", typ)
		return result
	})
}

// readRawBytesJS is Deserializer.prototype.readRawBytes(length): a FastBuffer over the bytes
// _readRawBytes skips, in this.buffer's memory.
func (m *v8Mod) readRawBytesJS(c js.FunctionCall) (js.Value, error) {
	length := c.Argument(0)
	return m.in(c, "readRawBytes", 304, 23, m.readRawBytes, func(x *goutil.Run) js.Value {
		offset := x.Invoke(304, 23, c.This, "_readRawBytes", "this._readRawBytes", length)
		ab := x.Get(307, 37, x.Get(307, 30, c.This, "buffer"), "buffer")
		start := x.Add(308, 48, x.Get(308, 37, x.Get(308, 30, c.This, "buffer"), "byteOffset"), offset)
		return x.Construct(307, 10, m.fastBuffer, ab, start, length)
	})
}

func (m *v8Mod) newDefaultSerializer(c js.FunctionCall) (js.Value, error) {
	lib := m.lib
	x := &goutil.Run{L: lib.l, F: lib.fv8, Name: "DefaultSerializer", Ctor: true}
	var this js.Value
	err := lib.fv8.Construct("DefaultSerializer", 351, 5, js.Value{}, func() error {
		this = x.Do(351, 5, func() (js.Value, error) { return lib.r.Construct(m.serializer, c.NewTarget) })
		x.Invoke(353, 10, this, "_setTreatArrayBufferViewsAsHostObjects", "this._setTreatArrayBufferViewsAsHostObjects", x.Bool(true))
		return x.Err
	})
	return this, err
}

// newDefaultDeserializer is DefaultDeserializer's implicit constructor(...args) { super(...args); }.
func (m *v8Mod) newDefaultDeserializer(c js.FunctionCall) (js.Value, error) {
	var this js.Value
	err := m.lib.fv8.Construct("DefaultDeserializer", 386, 1, js.Value{}, func() error {
		var err error
		this, err = m.lib.r.Construct(m.deserializer, c.NewTarget, c.Arguments...)
		return err
	})
	return this, err
}

// viewIndex is arrayBufferViewTypeToIndex(abView), called at 372:11: the index of abView's
// Object.prototype.toString tag, or -1.
func (m *v8Mod) viewIndex(x *goutil.Run, abView js.Value) int {
	i := -1
	x.Do(372, 11, func() (js.Value, error) {
		return m.lib.l.In(m.lib.fv8, "arrayBufferViewTypeToIndex", 313, 16, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			tag := y.Prim(313, 16, m.objectToString, abView)
			if n, ok := viewTags[tag.String()]; ok && tag.IsString() {
				i = n
			}
			return js.Value{}
		})
	})
	return i
}

// writeHostObjectJS is DefaultSerializer's _writeHostObject(abView): the view's type index, its
// length and its bytes; a Buffer is index 10, FastBuffer's.
func (m *v8Mod) writeHostObjectJS(c js.FunctionCall) (js.Value, error) {
	this, abView := c.This, c.Argument(0)
	return m.in(c, "_writeHostObject", 371, 16, m.writeHostObject, func(x *goutil.Run) js.Value {
		i := 10
		if ctor := x.Get(371, 16, abView, "constructor"); x.Err == nil && !ctor.SameAs(m.buffer) {
			if i = m.viewIndex(x, abView); i == -1 && x.Err == nil {
				ctor := x.Get(374, 24, this, "_getDataCloneError")
				shown := x.Call(375, 42, m.inspect, js.Value{}, "inspect", abView)
				msg := x.Add(375, 11, x.Str("Unserializable host object: "), x.ToStr(375, 11, shown))
				e := x.Construct(374, 15, ctor, msg)
				if x.Err == nil {
					x.Fail(m.lib.r.Throw(e))
				}
				return js.Value{}
			}
		}
		x.Invoke(378, 10, this, "writeUint32", "this.writeUint32", x.Number(float64(i)))
		write := x.Get(379, 10, this, "writeUint32")
		x.CallFn(379, 10, write, this, "this.writeUint32", x.Get(379, 29, abView, "byteLength"))
		write = x.Get(380, 10, this, "writeRawBytes")
		buffer := x.Get(380, 46, abView, "buffer")
		offset := x.Get(381, 46, abView, "byteOffset")
		length := x.Get(382, 46, abView, "byteLength")
		bytes := x.Construct(380, 24, m.uint8, buffer, offset, length)
		x.CallFn(380, 10, write, this, "this.writeRawBytes", bytes)
		return js.Value{}
	})
}

// viewType is arrayBufferViewIndexToType(index): the constructor of the view index names, or
// undefined.
func (m *v8Mod) viewType(index js.Value) js.Value {
	if !index.IsNumber() {
		return js.Value{}
	}
	n, _ := index.ToNumber()
	if i := int(n); float64(i) == n && i >= 0 && i < len(m.views) {
		return m.views[i]
	}
	return js.Value{}
}

// readHostObjectJS is DefaultDeserializer's _readHostObject(): a view of the type read over the
// bytes read, in this.buffer's memory when they are aligned for it, else in a copy.
func (m *v8Mod) readHostObjectJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	r := m.lib.r
	return m.in(c, "_readHostObject", 393, 28, m.readHostObject, func(x *goutil.Run) js.Value {
		ctor := m.viewType(x.Invoke(393, 28, this, "readUint32", "this.readUint32"))
		byteLength := x.Invoke(395, 29, this, "readUint32", "this.readUint32")
		byteOffset := x.Invoke(396, 29, this, "_readRawBytes", "this._readRawBytes", byteLength)
		size := x.Get(397, 36, ctor, "BYTES_PER_ELEMENT")
		if x.Err != nil {
			return js.Value{}
		}
		if !size.ToBoolean() {
			size = x.Number(1)
		}
		offset := x.Add(399, 43, x.Get(399, 32, x.Get(399, 25, this, "buffer"), "byteOffset"), byteOffset)
		rem := x.Do(400, 16, func() (js.Value, error) { return goutil.Mod(r, offset, size) })
		if x.Err != nil {
			return js.Value{}
		}
		if goutil.IsNumber(rem, 0) {
			ab := x.Get(401, 35, x.Get(401, 28, this, "buffer"), "buffer")
			n := x.Do(403, 34, func() (js.Value, error) { return goutil.Div(r, byteLength, size) })
			return x.Construct(401, 14, ctor, ab, offset, n)
		}
		alloc := x.Get(406, 32, m.buffer, "allocUnsafe")
		cp := x.CallFn(406, 32, alloc, m.buffer, "Buffer.allocUnsafe", byteLength)
		set := x.Get(407, 17, cp, "set")
		ab := x.Get(407, 48, x.Get(407, 41, this, "buffer"), "buffer")
		start := x.Add(407, 79, x.Get(407, 68, x.Get(407, 61, this, "buffer"), "byteOffset"), byteOffset)
		x.CallFn(407, 17, set, cp, "buffer_copy.set", x.Construct(407, 21, m.uint8, ab, start, byteLength))
		cab := x.Get(408, 33, cp, "buffer")
		cbo := x.Get(409, 33, cp, "byteOffset")
		n := x.Do(410, 32, func() (js.Value, error) { return goutil.Div(r, byteLength, size) })
		return x.Construct(408, 12, ctor, cab, cbo, n)
	})
}

func (m *v8Mod) serializeJS(c js.FunctionCall) (js.Value, error) {
	value := c.Argument(0)
	return m.in(c, "serialize", 421, 15, m.serialize, func(x *goutil.Run) js.Value {
		ser := x.Construct(421, 15, m.defaultSerializer)
		x.Invoke(422, 7, ser, "writeHeader", "ser.writeHeader")
		x.Invoke(423, 7, ser, "writeValue", "ser.writeValue", value)
		return x.Invoke(424, 14, ser, "releaseBuffer", "ser.releaseBuffer")
	})
}

func (m *v8Mod) deserializeJS(c js.FunctionCall) (js.Value, error) {
	buffer := c.Argument(0)
	return m.in(c, "deserialize", 434, 15, m.deserialize, func(x *goutil.Run) js.Value {
		der := x.Construct(434, 15, m.defaultDeserializer, buffer)
		x.Invoke(435, 7, der, "readHeader", "der.readHeader")
		return x.Invoke(436, 14, der, "readValue", "der.readValue")
	})
}

// profilerOf is this.#profiler's field, read at line:col: a TypeError when this is no GCProfiler.
func (m *v8Mod) profilerOf(x *goutil.Run, this js.Value, line, col int) *gcProfilerField {
	if d, ok := m.lib.r.HostData(this); ok {
		if f, ok := d.(*gcProfilerField); ok {
			return f
		}
	}
	x.Do(line, col, func() (js.Value, error) { return js.Value{}, m.lib.r.ThrowTypeError(privateProfiler) })
	return nil
}

func (m *v8Mod) gcStartJS(c js.FunctionCall) (js.Value, error) {
	return m.in(c, "start", 443, 15, m.gcStart, func(x *goutil.Run) js.Value {
		if f := m.profilerOf(x, c.This, 443, 15); f != nil && f.p == nil {
			f.p = newGCProfiler(m.lib.r)
			f.p.start()
		}
		return js.Value{}
	})
}

func (m *v8Mod) gcStopJS(c js.FunctionCall) (js.Value, error) {
	return m.in(c, "stop", 450, 14, m.gcStop, func(x *goutil.Run) js.Value {
		f := m.profilerOf(x, c.This, 450, 14)
		if f == nil || f.p == nil {
			return js.Value{}
		}
		data, _ := f.p.stop()
		f.p = nil
		return x.Prim(453, 14, m.jsonParse, x.Text(data))
	})
}
