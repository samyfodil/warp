package util

import (
	"slices"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/legacy/processbinding (lib/internal/legacy/processbinding.js): what process.binding('util')
// and process.binding('natives') return, the legacy wrappers of bootstrap/realm's process.binding.
// util() is util.types' type checkers that the util binding once had; natives() is the builtins
// binding's sources (in warp, of the lib files it still runs as JS), with its configs.

func init() { builtin.RegisterInternal("internal/legacy/processbinding", loadProcessBinding) }

// legacyUtilTypes are the util.types predicates process.binding('util') has.
var legacyUtilTypes = []string{"isArrayBuffer", "isArrayBufferView", "isAsyncFunction", "isDataView", "isDate",
	"isExternal", "isMap", "isMapIterator", "isNativeError", "isPromise", "isRegExp", "isSet", "isSetIterator",
	"isTypedArray", "isUint8Array", "isAnyArrayBuffer"}

type processBinding struct {
	r *js.Runtime
	l *goutil.Lib
	f *goutil.Frames

	types                                     js.Value // require('util').types
	filter, entries, fromEntries, safeIterate js.Value
	utilFn, nativesFn                         js.Value

	utilT, nativesT, keyT *js.FunctionTemplate
}

func loadProcessBinding(r *js.Runtime, module js.Value) error {
	m := &processBinding{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/legacy/processbinding")}
	if err := builtin.Take(r, m.l,
		builtin.Prim(&m.filter, "ArrayPrototypeFilter"), builtin.Prim(&m.entries, "ObjectEntries"),
		builtin.Prim(&m.fromEntries, "ObjectFromEntries"), builtin.Prim(&m.safeIterate, "SafeArrayIterator"),
		builtin.Imp("util", &m.types, "types"),
	); err != nil {
		return err
	}
	var err error
	if m.utilFn, err = m.l.Closure(&m.utilT, "util", 0, m.util, js.Value{}, false); err != nil {
		return err
	}
	if m.nativesFn, err = m.l.Closure(&m.nativesT, "natives", 0, m.natives, js.Value{}, false); err != nil {
		return err
	}
	m.utilFn, m.nativesFn = m.utilFn.Keep(), m.nativesFn.Keep()
	exports, err := m.l.Scope("util", m.utilFn, "natives", m.nativesFn)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// util is util.types' legacy type checkers, in util.types' order.
func (m *processBinding) util(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "util", 14, 7, c.This, m.utilFn, func(x *goutil.Run) js.Value {
		entries := x.Call(14, 7, m.entries, js.Value{}, "ObjectEntries", m.types)
		keep := x.Closure(&m.keyT, "", 1, m.legacyKey, js.Value{}, false)
		kept := x.Call(13, 46, m.filter, js.Value{}, "ArrayPrototypeFilter", entries, keep)
		it := x.Construct(13, 30, m.safeIterate, kept)
		return x.Call(13, 12, m.fromEntries, js.Value{}, "ObjectFromEntries", it)
	})
}

// legacyKey is util's ({ 0: key }) => ArrayPrototypeIncludes([...], key).
func (m *processBinding) legacyKey(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "", 15, 7, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		key := x.GetK(15, 9, c.Argument(0), x.Number(0))
		return x.Bool(key.IsString() && slices.Contains(legacyUtilTypes, key.String()))
	})
}

// natives is the builtins binding's natives, with the binding's configs put on it.
func (m *processBinding) natives(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "natives", 37, 44, c.This, m.nativesFn, func(x *goutil.Run) js.Value {
		b := x.Do(37, 44, func() (js.Value, error) { return builtin.Binding(m.r, "builtins") })
		result := x.Get(37, 13, b, "natives")
		configs := x.Get(37, 29, b, "configs")
		x.Set(41, 20, result, "configs", configs)
		return result
	})
}
