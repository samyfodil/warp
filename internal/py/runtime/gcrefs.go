package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// referents is what the tp_traverse of v's type visits, in CPython's order (gc.get_referents): a
// list's or tuple's items last first, a dict's values (and keys, unless all are str), an instance's
// attribute values or its materialized dict, then its class, then what its builtin base visits.
// Atomic objects visit nothing.
func (r *Runtime) referents(v Value) ([]Value, error) {
	switch v[0] {
	case model.KNone, model.KBool, model.KInt, model.KFloat, value.KindString, model.KBytes, value.KindBigInt,
		model.KComplex, model.KByteArray, model.KType, model.KRange, model.KNotImplemented, model.KEllipsis:
		return nil, nil
	case model.KList, model.KTuple:
		xs, err := r.items(v)
		if err != nil {
			return nil, err
		}
		xs = slices.Clone(xs)
		slices.Reverse(xs)
		return xs, nil
	case model.KSet, model.KFrozenSet:
		return r.items(v)
	case model.KDict:
		keys, vals := r.dictRecords(mem.Ref(v[1]))
		strKeys := true
		for _, k := range keys {
			strKeys = strKeys && k[0] == value.KindString
		}
		var out []Value
		for i := range vals {
			out = append(out, vals[i])
			if !strKeys {
				out = append(out, keys[i])
			}
		}
		return out, nil
	case model.KObj:
		ref := mem.Ref(v[1])
		var out []Value
		if cell, off, ok := r.privateEntry(ref, pkDictObj); ok {
			out = append(out, r.heap.EntryRaw(cell, off).Pair())
		} else {
			r.heap.ForEachEntry(uint32(ref), func(c uint32, o int, _ uint32) bool {
				if r.m.ReadU32(mem.Ref(c), o+value.PropFlagsOff)&value.PropPrivate == 0 {
					out = append(out, r.heap.EntryRaw(c, o).Pair())
				}
				return true
			})
		}
		if cls := r.instClass(ref); cls[0] == model.KClass {
			out = append(out, cls)
		}
		if base := r.instBase(ref); base[0] != model.KNone && base[0] != model.KUnbound {
			more, err := r.referents(base)
			if err != nil {
				return nil, err
			}
			out = append(out, more...)
		}
		return out, nil
	case value.KindFunction:
		var out []Value
		if c, err := r.codeObject(r.funcIndex(v)); err == nil {
			out = append(out, c)
		}
		for _, n := range []string{"__globals__", "__builtins__", "__module__"} {
			if x, err := r.getAttr(v, n); err == nil {
				out = append(out, x)
			}
		}
		for _, p := range []string{pkDefaults, pkKwDefaults} {
			if x, ok := r.fnProp(v, p); ok && x[0] != model.KNone {
				out = append(out, x)
			}
		}
		for _, n := range []string{"__doc__", "__name__"} {
			if x, err := r.getAttr(v, n); err == nil {
				out = append(out, x)
			}
		}
		if x, ok := r.fnProp(v, pkDict); ok {
			out = append(out, x)
		}
		if x, err := r.getAttr(v, "__closure__"); err == nil && x[0] != model.KNone {
			out = append(out, x)
		}
		for _, p := range []string{pkAnnotations, pkTypeParams} {
			if x, ok := r.fnProp(v, p); ok && x[0] != model.KNone {
				out = append(out, x)
			}
		}
		if x, err := r.getAttr(v, "__qualname__"); err == nil {
			out = append(out, x)
		}
		return out, nil
	case model.KMeth:
		var out []Value
		for _, n := range []string{"__func__", "__self__"} {
			if x, err := r.getAttr(v, n); err == nil {
				out = append(out, x)
			}
		}
		return out, nil
	case model.KClass:
		var out []Value
		for _, n := range []string{"__dict__", "__mro__", "__bases__", "__base__"} {
			if x, err := r.getAttr(v, n); err == nil && x[0] != model.KNone {
				out = append(out, x)
			}
		}
		return out, nil
	case value.KindBox:
		if x := r.boxGet(uint32(v[1])); x[0] != model.KUnbound && !value.FromPair(x).IsMissing() {
			return []Value{x}, nil
		}
		return nil, nil
	}
	c, ok := counted(v)
	if !ok {
		return nil, nil
	}
	var out []Value
	r.forChildren(c, func(x Value) {
		if _, ok := counted(x); ok || x[0] == model.KInt || x[0] == model.KFloat || x[0] == value.KindString {
			out = append(out, x)
		}
	})
	return out, nil
}

// isTracked is gc.is_tracked: whether CPython's collector would track v. Atomic objects, the builtin
// types, object() and code objects are not tracked; a tuple or dict is when something in it may be
// (CPython untracks one holding only atomic values).
func (r *Runtime) isTracked(v Value) bool {
	switch v[0] {
	case model.KType:
		return false
	case model.KTuple, model.KDict:
		var xs []Value
		if v[0] == model.KDict {
			keys, vals := r.dictRecords(mem.Ref(v[1]))
			xs = append(keys, vals...)
		} else {
			xs, _ = r.items(v)
		}
		for _, x := range xs {
			if r.mayBeTracked(x) {
				return true
			}
		}
		return false
	case model.KObj:
		cls := r.instClass(mem.Ref(v[1]))
		if cls == typeValue(tyObject) {
			return false
		}
		if _, ok := r.structSeqNames[cls[1]]; ok && cls[0] == model.KClass {
			return r.isTracked(r.instBase(mem.Ref(v[1])))
		}
	}
	return r.gcType(v)
}

// mayBeTracked is _PyObject_GC_MAY_BE_TRACKED: x is of a type the collector tracks, and a tuple is
// tracked itself.
func (r *Runtime) mayBeTracked(x Value) bool {
	if x[0] == model.KTuple {
		return r.isTracked(x)
	}
	return x[0] == model.KType || r.gcType(x)
}

// gcType says whether v's type is one CPython's collector tracks instances of.
func (r *Runtime) gcType(v Value) bool {
	switch v[0] {
	case model.KNone, model.KBool, model.KInt, model.KFloat, value.KindString, model.KBytes, value.KindBigInt,
		model.KComplex, model.KByteArray, model.KType, model.KRange, model.KNotImplemented, model.KEllipsis:
		return false
	}
	if _, ok := r.codeFunc(v); ok {
		return false
	}
	return true
}
