// Package amaro is node's internal/deps/amaro/dist/index: amaro's TypeScript parser, swc built to
// wasm, which wazy runs with the glue wasm-bindgen wrote for it ported to Go. amaro.wasm.gz is the
// module node's dist/index.js holds in base64.
package amaro

import (
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"errors"
	"io"
	"path/filepath"
	"sync"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/wasm"
	"github.com/samyfodil/wazy"
	wa "github.com/samyfodil/wazy/api"
)

// Version is amaro's, process.versions.amaro.
const Version = "0.4.1"

const script = "node:internal/deps/amaro/dist/index"

//go:embed amaro.wasm.gz
var module []byte

func init() { builtin.RegisterInternal("internal/deps/amaro/dist/index", load) }

// compiled is amaro compiled once a process, into a wazy runtime whose host module serves every
// instance its imports: each call carries its instance in its context.
var compiled struct {
	once sync.Once
	rt   wazy.Runtime
	mod  wazy.CompiledModule
	err  error
}

// compile compiles amaro, keeping its machine code beside the units of r's compile cache when r
// has one on the host's own file system, so later processes load it instead of compiling it.
func compile(r *js.Runtime) (wazy.Runtime, wazy.CompiledModule, error) {
	c := &compiled
	c.once.Do(func() {
		ctx := context.Background()
		cfg := wazy.NewRuntimeConfig().WithCoreFeatures(wa.CoreFeaturesV2)
		if dir := r.CompileCacheRoot(); dir != "" && r.Host().FS == hostos.Real().FS {
			if cache, err := wazy.NewCompilationCacheWithDir(filepath.Join(dir, "wasm")); err == nil {
				cfg = cfg.WithCompilationCache(cache)
			}
		}
		c.rt = wazy.NewRuntimeWithConfig(ctx, cfg)
		var b []byte
		if b, c.err = gunzip(module); c.err != nil {
			return
		}
		if c.err = instantiateImports(ctx, c.rt); c.err != nil {
			return
		}
		c.mod, c.err = c.rt.CompileModule(ctx, b)
	})
	return c.rt, c.mod, c.err
}

func gunzip(b []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(zr)
}

// load runs the module: the bundle's lib/wasm.js, which instantiates amaro, required by its
// src/index.ts, which exports transformSync.
func load(r *js.Runtime, module js.Value) error {
	f := goutil.NewFrames(r, script)
	var exports js.Value
	err := f.In("", 485, 27, func() error {
		return f.In("__require", 9, 50, func() error {
			return f.In("lib/wasm.js", 470, 22, func() error {
				in, err := instantiate(r, f)
				if err != nil {
					return err
				}
				exports, err = in.exports()
				return err
			})
		})
	})
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// instance is amaro instantiated for one Runtime, and the state of its glue.
type instance struct {
	r   *js.Runtime
	f   *goutil.Frames
	ctx context.Context
	mod wa.Module
	mem wa.Memory

	heap     js.Value // the objects wasm holds: the one of index i at heap[i-firstObject]
	heapLen  int32    // firstObject plus heap's length
	free     []int32  // the indexes dropped, the last to be reused first
	vecLen   uint32   // WASM_VECTOR_LEN, the length of the string passStringToWasm0 passed last
	memory   js.Value // the WebAssembly.Memory over mem, made the first time wasm asks for it
	defaults js.Value // DEFAULT_OPTIONS
	fn       js.Value // transformSync
	null     js.Value

	malloc, realloc, exnStore, addToStackPointer, transformSync wa.Function
	stack                                                       [4]uint64
}

// The heap's first indexes: wasm-bindgen's stack of borrowed objects below 128, which this glue
// never lends, then undefined, null, true and false, then the objects it adds.
const (
	stackTop    = 128
	undefinedID = 128
	nullID      = 129
	trueID      = 130
	falseID     = 131
	firstObject = 132
)

type instanceKey struct{}

func instantiate(r *js.Runtime, f *goutil.Frames) (*instance, error) {
	if !wasm.Exposed(r) {
		return nil, throwNew(r, "ReferenceError", "WebAssembly is not defined")
	}
	rt, cm, err := compile(r)
	if err != nil {
		return nil, err
	}
	in := &instance{r: r, f: f, heapLen: firstObject}
	in.ctx = context.WithValue(context.Background(), instanceKey{}, in)
	if in.heap, err = r.NewArray(); err != nil {
		return nil, err
	}
	f.At("lib/wasm.js", 471, 24)
	if in.mod, err = rt.InstantiateModule(in.ctx, cm, wazy.NewModuleConfig().WithName("").WithStartFunctions()); err != nil {
		return nil, in.callErr(err)
	}
	in.mem = in.mod.Memory()
	for _, e := range []struct {
		fn   *wa.Function
		name string
	}{
		{&in.exnStore, "__wbindgen_export_0"},
		{&in.malloc, "__wbindgen_export_2"},
		{&in.realloc, "__wbindgen_export_3"},
		{&in.addToStackPointer, "__wbindgen_add_to_stack_pointer"},
		{&in.transformSync, "transformSync"},
	} {
		if *e.fn = in.mod.ExportedFunction(e.name); *e.fn == nil {
			return nil, errors.New("amaro: no export " + e.name)
		}
	}
	return in, nil
}

func of(ctx context.Context) *instance { return ctx.Value(instanceKey{}).(*instance) }

// exports is src/index.ts's exports as esbuild bundled them: __esModule, and transformSync behind
// the getter __copyProps gives it.
func (in *instance) exports() (js.Value, error) {
	r := in.r
	var err error
	if in.defaults, err = in.defaultOptions(); err != nil {
		return js.Value{}, err
	}
	if in.null, err = r.ToValue(nil); err != nil {
		return js.Value{}, err
	}
	if in.fn, err = goutil.ScopedFunction(r, "transformSync", 2, in.transformSyncJS); err != nil {
		return js.Value{}, err
	}
	get, err := r.NewMethod("get", 0, func(js.FunctionCall) (js.Value, error) { return in.fn, nil })
	if err != nil {
		return js.Value{}, err
	}
	exports, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := exports.DefineDataProperty("__esModule", r.Bool(true), false, false, false); err != nil {
		return js.Value{}, err
	}
	return exports, exports.DefineAccessorProperty("transformSync", get, js.Value{}, true, false)
}

// defaultOptions is DEFAULT_OPTIONS.
func (in *instance) defaultOptions() (js.Value, error) {
	r := in.r
	transform, err := object(r, "verbatimModuleSyntax", true, "nativeClassProperties", true,
		"noEmptyExport", true, "importNotUsedAsValues", "preserve")
	if err != nil {
		return js.Value{}, err
	}
	return object(r, "mode", "strip-only", "deprecatedTsModuleAsError", true, "transform", transform)
}

// object is a new object of the properties kv names and gives, in order.
func object(r *js.Runtime, kv ...any) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for i := 0; i < len(kv); i += 2 {
		if err := o.Set(kv[i].(string), kv[i+1]); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// transformSyncJS is src/transform.ts's transformSync(source, options): source as a string,
// options over DEFAULT_OPTIONS, to the wasm's.
func (in *instance) transformSyncJS(c js.FunctionCall) (out js.Value, err error) {
	r, f := in.r, in.f
	source, options := c.Argument(0), c.Argument(1)
	err = f.Method("transformSync", 498, 17, c.This, in.fn, func() error {
		input := ""
		if !source.IsNullish() {
			s, err := source.ToString()
			if err != nil {
				return err
			}
			input = s
		}
		inputV, err := r.ToValue(input)
		if err != nil {
			return err
		}
		opts, err := r.NewObject()
		if err != nil {
			return err
		}
		if err := opts.CopyDataProperties(in.defaults); err != nil {
			return err
		}
		f.At("transformSync", 501, 8)
		if err := opts.CopyDataProperties(options); err != nil {
			return err
		}
		f.At("transformSync", 499, 30)
		return f.In("module2.exports.transformSync", 232, 14, func() (err error) {
			out, err = in.transform(inputV, opts)
			return err
		})
	})
	return out, err
}

// transform is lib/wasm.js's transformSync: the wasm's, whose results it writes to the 16 bytes it
// is given off its stack, the value it made or the error it threw.
func (in *instance) transform(input, options js.Value) (js.Value, error) {
	retptr, err := in.call1(in.addToStackPointer, uint64(uint32(0xFFFFFFF0)))
	if err != nil {
		return js.Value{}, err
	}
	defer in.call1(in.addToStackPointer, 16)
	a, err := in.add(input)
	if err != nil {
		return js.Value{}, err
	}
	b, err := in.add(options)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := in.transformSync.Call(in.ctx, uint64(retptr), uint64(a), uint64(b)); err != nil {
		return js.Value{}, in.callErr(err)
	}
	r0, _ := in.mem.ReadUint32Le(retptr)
	r1, _ := in.mem.ReadUint32Le(retptr + 4)
	r2, _ := in.mem.ReadUint32Le(retptr + 8)
	if r2 != 0 {
		v, err := in.take(int32(r1))
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, in.r.Throw(v)
	}
	return in.take(int32(r0))
}

// call1 calls fn, an export of one i32 result, with up to three i32 params.
func (in *instance) call1(fn wa.Function, params ...uint64) (uint32, error) {
	st := in.stack[:max(len(params), 1)]
	copy(st, params)
	if err := fn.CallWithStack(in.ctx, st); err != nil {
		return 0, in.callErr(err)
	}
	return uint32(st[0]), nil
}

// thrown carries what JS threw, or the engine's failure, through wasm: an import panics with it,
// wazy recovers it into the error of the call to the export.
type thrown struct{ err error }

func (t *thrown) Error() string { return t.err.Error() }

func (t *thrown) Unwrap() error { return t.err }

// callErr is the error a call to an export failed with, as JS sees it: what an import threw, or the
// trap's error.
func (in *instance) callErr(err error) error {
	var t *thrown
	if errors.As(err, &t) {
		return t.err
	}
	return wasm.TrapError(in.r, err)
}

// must panics with err, from an import, unless it is nil.
func must(err error) {
	if err != nil {
		panic(&thrown{err})
	}
}

func throwNew(r *js.Runtime, kind, msg string) error {
	e, err := r.NewError(kind, msg)
	if err != nil {
		return err
	}
	return r.Throw(e)
}

// ── the heap ───────────────────────────────────────────────────────────────────────────────────

// get is getObject(idx).
func (in *instance) get(idx int32) (js.Value, error) {
	switch {
	case idx == nullID:
		return in.null, nil
	case idx == trueID:
		return in.r.Bool(true), nil
	case idx == falseID:
		return in.r.Bool(false), nil
	case idx < firstObject:
		return js.Value{}, nil
	}
	return in.heap.GetIndex(int64(idx - firstObject))
}

// add is addHeapObject(v).
func (in *instance) add(v js.Value) (int32, error) {
	idx := in.heapLen
	if n := len(in.free); n > 0 {
		idx = in.free[n-1]
		in.free = in.free[:n-1]
	} else {
		in.heapLen++
	}
	return idx, in.heap.SetIndex(int64(idx-firstObject), v)
}

// drop is dropObject(idx): the value is let go, its index reused.
func (in *instance) drop(idx int32) error {
	if idx < firstObject {
		return nil
	}
	in.free = append(in.free, idx)
	return in.heap.SetIndex(int64(idx-firstObject), js.Value{})
}

// take is takeObject(idx).
func (in *instance) take(idx int32) (js.Value, error) {
	v, err := in.get(idx)
	if err != nil {
		return js.Value{}, err
	}
	return v, in.drop(idx)
}
