// Package v8 is node's v8 module (lib/v8.js, node's own) over this engine: the heap statistics,
// spaces and code statistics the engine reports, its heap snapshots in V8's format, a GC profiler
// on its collections, and V8's serializer (internalBinding('serdes')).
package v8

import (
	"embed"
	"encoding/binary"
	"hash/fnv"
	"math"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

//go:embed all:lib
var lib embed.FS

func init() {
	builtin.RegisterFS(lib, "lib")
	builtin.CoreModule("v8", "v8")
	builtin.RegisterBinding("v8", v8Binding)
	builtin.RegisterBinding("heap_utils", heapUtilsBinding)
	builtin.RegisterBinding("internal_only_v8", internalOnlyBinding)
}

// The heap statistics buffers' layouts (src/node_v8.cc).
var (
	heapStatisticsFields = []string{
		"kTotalHeapSizeIndex", "kTotalHeapSizeExecutableIndex", "kTotalPhysicalSizeIndex",
		"kTotalAvailableSize", "kUsedHeapSizeIndex", "kHeapSizeLimitIndex", "kMallocedMemoryIndex",
		"kPeakMallocedMemoryIndex", "kDoesZapGarbageIndex", "kNumberOfNativeContextsIndex",
		"kNumberOfDetachedContextsIndex", "kTotalGlobalHandlesSizeIndex", "kUsedGlobalHandlesSizeIndex",
		"kExternalMemoryIndex",
	}
	heapSpaceFields = []string{"kSpaceSizeIndex", "kSpaceUsedSizeIndex", "kSpaceAvailableSizeIndex", "kPhysicalSpaceSizeIndex"}
	heapCodeFields  = []string{
		"kCodeAndMetadataSizeIndex", "kBytecodeAndMetadataSizeIndex", "kExternalScriptSourceSizeIndex",
		"kCPUProfilerMetaDataSizeIndex",
	}
)

// statistics is the heap as V8's HeapStatistics lists it, in heapStatisticsFields' order.
func statistics(r *js.Runtime) []float64 {
	s := r.HeapStatistics()
	return []float64{
		float64(s.TotalHeapSize), float64(s.TotalHeapSizeExecutable), float64(s.TotalHeapSize),
		float64(s.TotalAvailableSize), float64(s.UsedHeapSize), float64(s.HeapSizeLimit), 0, 0, 0,
		float64(s.NativeContexts), 0, 0, 0, float64(s.ExternalMemory),
	}
}

func v8Binding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	f64, err := r.Get("Float64Array")
	if err != nil {
		return js.Value{}, err
	}
	buffers := map[string]js.Value{}
	bufferNames := []string{"heapStatisticsBuffer", "heapCodeStatisticsBuffer", "heapSpaceStatisticsBuffer"}
	for i, n := range []int{len(heapStatisticsFields), len(heapCodeFields), len(heapSpaceFields)} {
		size, err := r.ToValue(n)
		if err != nil {
			return js.Value{}, err
		}
		if buffers[bufferNames[i]], err = r.New(f64, size); err != nil {
			return js.Value{}, err
		}
	}
	fill := func(name string, values []float64) {
		b, ok := r.Bytes(buffers[name])
		if !ok {
			return
		}
		for i, v := range values {
			binary.LittleEndian.PutUint64(b[i*8:], math.Float64bits(v))
		}
	}
	var spaceNames []string
	for _, s := range r.HeapSpaces() {
		spaceNames = append(spaceNames, s.Name)
	}
	fns := map[string]js.Func{
		// cachedDataVersionTag identifies the code cache's format, as V8's names its: here the
		// version compiled programs are marshaled under.
		"cachedDataVersionTag": func(call js.FunctionCall) (js.Value, error) {
			h := fnv.New32a()
			h.Write([]byte(js.BytecodeVersion()))
			return r.ToValue(h.Sum32())
		},
		"setFlagsFromString": func(call js.FunctionCall) (js.Value, error) {
			if msg := parseV8Flags(call.Argument(0).String()); msg != "" {
				if d, err := nodehost.Of(r).Get(2); err == nil {
					d.File.Write([]byte(msg))
				}
			}
			return js.Value{}, nil
		},
		// isStringOneByteRepresentation: whether every code unit fits a byte, the representation V8
		// keeps such a string in.
		"isStringOneByteRepresentation": func(call js.FunctionCall) (js.Value, error) {
			for _, c := range call.Argument(0).String() {
				if c > 0xFF {
					return r.ToValue(false)
				}
			}
			return r.ToValue(true)
		},
		"updateHeapStatisticsBuffer": func(call js.FunctionCall) (js.Value, error) {
			fill("heapStatisticsBuffer", statistics(r))
			return js.Value{}, nil
		},
		"updateHeapSpaceStatisticsBuffer": func(call js.FunctionCall) (js.Value, error) {
			i, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			spaces := r.HeapSpaces()
			if i < 0 || int(i) >= len(spaces) {
				return js.Value{}, nil
			}
			s := spaces[i]
			fill("heapSpaceStatisticsBuffer", []float64{float64(s.Size), float64(s.Used), float64(s.Available), float64(s.Size)})
			return js.Value{}, nil
		},
		"updateHeapCodeStatisticsBuffer": func(call js.FunctionCall) (js.Value, error) {
			c := r.CodeStatistics()
			fill("heapCodeStatisticsBuffer", []float64{float64(c.MachineCode), float64(c.Bytecode), float64(c.Source), 0})
			return js.Value{}, nil
		},
		"setHeapSnapshotNearHeapLimit": func(call js.FunctionCall) (js.Value, error) {
			n, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			nearHeapLimit(r, int(n))
			return js.Value{}, nil
		},
		// getCppHeapStatistics: this engine keeps no C++ heap, so cppgc's statistics are of an
		// empty one.
		"getCppHeapStatistics": func(call js.FunctionCall) (js.Value, error) {
			return nullProto(r, map[string]any{
				"committed_size_bytes": 0, "resident_size_bytes": 0, "used_size_bytes": 0,
				"space_statistics": []any{}, "type_names": []any{},
			}, []string{"committed_size_bytes", "resident_size_bytes", "used_size_bytes", "space_statistics", "type_names"})
		},
	}
	// node_v8.cc's order.
	setFns := func(names ...string) error {
		for _, name := range names {
			if err := goutil.SetFunc(r, o, name, fns[name]); err != nil {
				return err
			}
		}
		return nil
	}
	setFields := func(fields []string) error {
		for i, f := range fields {
			if err := o.Set(f, i); err != nil {
				return err
			}
		}
		return nil
	}
	for _, name := range bufferNames {
		if err := o.Set(name, buffers[name]); err != nil {
			return js.Value{}, err
		}
	}
	if err := setFns("cachedDataVersionTag", "setHeapSnapshotNearHeapLimit", "updateHeapStatisticsBuffer",
		"updateHeapCodeStatisticsBuffer", "getCppHeapStatistics"); err != nil {
		return js.Value{}, err
	}
	if err := o.Set("kHeapSpaces", spaceNames); err != nil {
		return js.Value{}, err
	}
	if err := setFns("updateHeapSpaceStatisticsBuffer"); err != nil {
		return js.Value{}, err
	}
	for _, fields := range [][]string{heapStatisticsFields, heapCodeFields, heapSpaceFields} {
		if err := setFields(fields); err != nil {
			return js.Value{}, err
		}
	}
	if err := setFns("setFlagsFromString", "isStringOneByteRepresentation"); err != nil {
		return js.Value{}, err
	}
	ctor, err := gcProfilerClass(r)
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("GCProfiler", ctor); err != nil {
		return js.Value{}, err
	}
	detail, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := detail.Set("DETAILED", 1); err != nil {
		return js.Value{}, err
	}
	if err := detail.Set("BRIEF", 0); err != nil {
		return js.Value{}, err
	}
	return o, o.DefineDataProperty("detailLevel", detail, false, true, false)
}

// nullProto is an object of null prototype with fields in order, as node builds the objects its
// C++ hands back.
func nullProto(r *js.Runtime, fields map[string]any, order []string) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	null, err := r.ToValue(nil)
	if err != nil {
		return js.Value{}, err
	}
	if err := o.SetPrototype(null); err != nil {
		return js.Value{}, err
	}
	for _, k := range order {
		if err := o.Set(k, fields[k]); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

func internalOnlyBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	err = goutil.SetFunc(r, o, "queryObjects", func(call js.FunctionCall) (js.Value, error) {
		proto := call.Argument(0)
		if !proto.IsObject() {
			return r.NewArray()
		}
		found, err := r.QueryObjects(proto)
		if err != nil {
			return js.Value{}, nerrors.Throw(r.NewError("Error", err.Error()))
		}
		return r.NewArray(found...)
	})
	return o, err
}
