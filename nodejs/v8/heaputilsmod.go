package v8

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

// internal/heap_utils, node 23.11.1's lib/internal/heap_utils.js in Go: getHeapSnapshotOptions,
// the class HeapSnapshotStream over a snapshot's handle, and queryObjects.

const heapUtilsScript = "node:internal/heap_utils"

func init() { builtin.RegisterInternal("internal/heap_utils", loadHeapUtils) }

// heapUtils is internal/heap_utils in a Runtime.
type heapUtils struct {
	lib *v8Lib

	readable, kUpdateTimer, onStreamRead, ownerSymbol, kHandle js.Value
	emitExperimental, inspect, inspectOptions, arrayMap, uint8 js.Value
	getOptions, class, read, destroy, queryObjects             js.Value
	inspectT                                                   *js.FunctionTemplate
}

func loadHeapUtils(r *js.Runtime, module js.Value) error {
	lib := libOf(r)
	h := &heapUtils{lib: lib}
	if err := builtin.Take(lib.r, lib.l,
		builtin.Prim(&h.arrayMap, "ArrayPrototypeMap"), builtin.Prim(&h.uint8, "Uint8Array"),
		builtin.Imp("internal/stream_base_commons", &h.kUpdateTimer, "kUpdateTimer"),
		builtin.Imp("internal/stream_base_commons", &h.onStreamRead, "onStreamRead"),
		builtin.Imp("internal/async_hooks", &h.ownerSymbol, "symbols", "owner_symbol"),
		builtin.Imp("stream", &h.readable, "Readable"),
		builtin.Imp("internal/validators", nil), builtin.Imp("internal/errors", nil),
		builtin.Imp("internal/util", &h.emitExperimental, "emitExperimentalWarning"),
		builtin.Bind("internal_only_v8", nil),
		builtin.Imp("internal/util/inspect", &h.inspect, "inspect"),
	); err != nil {
		return err
	}
	kHandle, err := r.NewSymbol("kHandle")
	if err != nil {
		return err
	}
	h.kHandle = kHandle.Keep()
	opts, err := nullProto(r, map[string]any{"depth": 0}, []string{"depth"})
	if err != nil {
		return err
	}
	h.inspectOptions = opts.Keep()
	if err := lib.l.Functions(
		goutil.Declare(&h.getOptions, "getHeapSnapshotOptions", 0, h.getOptionsJS),
		goutil.Declare(&h.queryObjects, "queryObjects", 1, h.queryObjectsJS),
	); err != nil {
		return err
	}
	if err := h.defineClass(); err != nil {
		return err
	}
	lib.heap = h
	exports, err := lib.l.Scope("getHeapSnapshotOptions", h.getOptions, "HeapSnapshotStream", h.class, "queryObjects", h.queryObjects)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// defineClass makes `class HeapSnapshotStream extends Readable`.
func (h *heapUtils) defineClass() error {
	r := h.lib.r
	class, err := goutil.Subclass(r, "HeapSnapshotStream", 1, h.readable, r.NewScopedFunction, h.construct)
	if err != nil {
		return err
	}
	h.class = class.Keep()
	proto, err := class.Get("prototype")
	if err != nil {
		return err
	}
	return goutil.DefineMethods(h.lib.r, proto,
		goutil.NewMethod("_read", "_read", 0, h.readJS).Into(&h.read),
		goutil.NewMethod("_destroy", "_destroy", 0, h.destroyJS).Into(&h.destroy),
		goutil.NewMethod(h.kUpdateTimer, "[kUpdateTimer]", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil }),
	)
}

// options is getHeapSnapshotOptions(options = kEmptyObject)'s checks, run in its frame x: the
// exposeInternals and exposeNumericValues it reads.
func (h *heapUtils) options(x *goutil.Run, options js.Value) (internals, numeric bool) {
	if options.IsUndefined() {
		return false, false
	}
	r := h.lib.r
	x.Do(33, 3, func() (js.Value, error) { return util.Validate(r, util.ValidateObject, options, x.Str("options")) })
	a := x.Get(35, 5, options, "exposeInternals")
	b := x.Get(36, 5, options, "exposeNumericValues")
	if x.Err != nil {
		return false, false
	}
	if a.IsUndefined() {
		a = r.Bool(false)
	}
	if b.IsUndefined() {
		b = r.Bool(false)
	}
	x.Do(38, 3, func() (js.Value, error) {
		return util.Validate(r, util.ValidateBoolean, a, x.Str("options.exposeInternals"))
	})
	x.Do(39, 3, func() (js.Value, error) {
		return util.Validate(r, util.ValidateBoolean, b, x.Str("options.exposeNumericValues"))
	})
	return a.ToBoolean(), b.ToBoolean()
}

// snapshotOptions is getHeapSnapshotOptions(options) called at line:23 of v8.
func (h *heapUtils) snapshotOptions(x *goutil.Run, line int, options js.Value) (internals, numeric bool) {
	x.Do(line, 23, func() (js.Value, error) {
		return h.lib.l.In(h.lib.fheap, "getHeapSnapshotOptions", 33, 3, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			internals, numeric = h.options(y, options)
			return js.Value{}
		})
	})
	return internals, numeric
}

func (h *heapUtils) getOptionsJS(c js.FunctionCall) (js.Value, error) {
	return h.lib.l.In(h.lib.fheap, "getHeapSnapshotOptions", 33, 3, c.This, h.getOptions, func(x *goutil.Run) js.Value {
		internals, numeric := h.options(x, c.Argument(0))
		bit := func(b bool) js.Value {
			if b {
				return x.Number(1)
			}
			return x.Number(0)
		}
		return x.Construct(40, 10, h.uint8, x.Array(bit(internals), bit(numeric)))
	})
}

// construct is HeapSnapshotStream's constructor(handle).
func (h *heapUtils) construct(c js.FunctionCall) (js.Value, error) {
	lib, handle := h.lib, c.Argument(0)
	x := &goutil.Run{L: lib.l, F: lib.fheap, Name: "HeapSnapshotStream", Ctor: true}
	var this js.Value
	err := lib.fheap.Construct("HeapSnapshotStream", 45, 5, js.Value{}, func() error {
		opts := x.Object("autoDestroy", x.Bool(true))
		this = x.Do(45, 5, func() (js.Value, error) { return lib.r.Construct(h.readable, c.NewTarget, opts) })
		x.SetK(46, 19, this, h.kHandle, handle)
		x.SetK(47, 26, handle, h.ownerSymbol, this)
		x.Set(48, 19, handle, "onread", h.onStreamRead)
		return x.Err
	})
	return this, err
}

func (h *heapUtils) readJS(c js.FunctionCall) (js.Value, error) {
	return h.lib.l.In(h.lib.fheap, "_read", 52, 13, c.This, h.read, func(x *goutil.Run) js.Value {
		if x.GetK(52, 13, c.This, h.kHandle).ToBoolean() {
			handle := x.GetK(53, 11, c.This, h.kHandle)
			x.Invoke(53, 21, handle, "readStart", "this[kHandle].readStart")
		}
		return js.Value{}
	})
}

// destroyJS is _destroy(), which releases the handle and never calls back, as node's.
func (h *heapUtils) destroyJS(c js.FunctionCall) (js.Value, error) {
	return h.lib.l.In(h.lib.fheap, "_destroy", 59, 9, c.This, h.destroy, func(x *goutil.Run) js.Value {
		handle := x.GetK(59, 9, c.This, h.kHandle)
		x.SetK(59, 33, handle, h.ownerSymbol, js.Value{})
		x.SetK(60, 19, c.This, h.kHandle, js.Value{})
		return js.Value{}
	})
}

// queryObjectsJS is queryObjects(ctor, options = kEmptyObject).
func (h *heapUtils) queryObjectsJS(c js.FunctionCall) (js.Value, error) {
	ctor, options := c.Argument(0), c.Argument(1)
	r := h.lib.r
	return h.lib.l.In(h.lib.fheap, "queryObjects", 73, 3, c.This, h.queryObjects, func(x *goutil.Run) js.Value {
		x.Do(73, 3, func() (js.Value, error) { return util.Validate(r, util.ValidateFunction, ctor, x.Str("constructor")) })
		var format js.Value
		if !options.IsUndefined() {
			x.Do(75, 5, func() (js.Value, error) { return util.Validate(r, util.ValidateObject, options, x.Str("options")) })
			format = x.Get(77, 26, options, "format")
		}
		if x.Err != nil {
			return js.Value{}
		}
		if !format.ToBoolean() {
			format = x.Str("count")
		}
		summary := goutil.Is(format, "summary")
		if !summary && !goutil.Is(format, "count") {
			x.Do(79, 11, func() (js.Value, error) {
				return js.Value{}, nerrors.ThrowNew(r, "", "ERR_INVALID_ARG_VALUE", "options.format", format)
			})
			return js.Value{}
		}
		x.Call(81, 3, h.emitExperimental, js.Value{}, "emitExperimentalWarning", x.Str("v8.queryObjects()"))
		proto := x.Get(83, 38, ctor, "prototype")
		objects := x.Do(83, 19, func() (js.Value, error) { return queryObjects(r, proto) })
		if x.Err != nil {
			return js.Value{}
		}
		if !summary {
			n, err := objects.Length()
			x.Fail(err)
			return x.Number(float64(n))
		}
		each := x.Closure(&h.inspectT, "", 1, h.inspectEach, js.Value{}, false)
		return x.Prim(88, 10, h.arrayMap, objects, each)
	})
}

// inspectEach is queryObjects' (object) => inspect(object, inspectOptions).
func (h *heapUtils) inspectEach(c js.FunctionCall) (js.Value, error) {
	return h.lib.l.In(h.lib.fheap, "", 88, 49, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Call(88, 49, h.inspect, js.Value{}, "inspect", c.Argument(0), h.inspectOptions)
	})
}
