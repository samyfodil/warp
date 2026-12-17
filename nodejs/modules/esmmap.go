package modules

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

const moduleMapScript = "node:internal/modules/esm/module_map"

func init() { register("internal/modules/esm/module_map", (*mod).moduleMapExports) }

// resolveBrand is the brand of ResolveCache's private method #getModuleCachedImports, which its
// constructor gives the instance once SafeMap's has made it.
var resolveBrand = js.NewPrivate("ResolveCache")

// moduleMap is module_map: ResolveCache and LoadCache, the ES module loader's caches, classes
// extending SafeMap whose methods are Go.
type moduleMap struct {
	e     *esmMod
	r     *js.Runtime
	f     *frames
	debug *builtin.Debug

	safeMap, mapGet, mapSet       js.Value // SafeMap, and the Map.prototype methods super reaches
	sort, mapArray, join, toJSON  js.Value // primordials
	entryFn                       js.Value // serializeKey's (key) => JSONStringify(key) + JSONStringify(importAttributes[key])
	serializeKeyFn, rGet, rSet    js.Value
	rHas, lGet, lSet, lHas, lDrop js.Value
}

func (m *mod) moduleMapExports() (js.Value, error) {
	e, err := m.esmOf()
	if err != nil {
		return js.Value{}, err
	}
	r := m.r
	mm := &moduleMap{e: e, r: r, f: newFrames(r, moduleMapScript), debug: builtin.Debuglog(r, "esm")}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return js.Value{}, err
	}
	for _, p := range []struct {
		dst  *js.Value
		name string
	}{
		{&mm.safeMap, "SafeMap"}, {&mm.sort, "ArrayPrototypeSort"}, {&mm.mapArray, "ArrayPrototypeMap"},
		{&mm.join, "ArrayPrototypeJoin"}, {&mm.toJSON, "JSONStringify"},
	} {
		if *p.dst, err = prim.Get(p.name); err != nil {
			return js.Value{}, err
		}
	}
	proto, err := mm.safeMap.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if mm.mapGet, err = proto.Get("get"); err != nil {
		return js.Value{}, err
	}
	if mm.mapSet, err = proto.Get("set"); err != nil {
		return js.Value{}, err
	}
	if mm.entryFn, err = r.NewScopedFunction("", mm.serializeEntry); err != nil {
		return js.Value{}, err
	}
	resolveCache, err := mm.class("ResolveCache", 26, true, []method{
		{&mm.serializeKeyFn, "serializeKey", 2, 41, 18, func(c js.FunctionCall) (js.Value, error) {
			return mm.serializeKey(c.Argument(0), c.Argument(1))
		}},
		{&mm.rGet, "get", 2, 68, 17, func(c js.FunctionCall) (js.Value, error) {
			entry, err := mm.cachedImports("get", 68, 17, c.This, c.Argument(1))
			if err != nil {
				return js.Value{}, err
			}
			mm.f.at("get", 68, 51)
			return goutil.Get(r, entry, c.Argument(0))
		}},
		{&mm.rSet, "set", 3, 77, 10, func(c js.FunctionCall) (js.Value, error) {
			entry, err := mm.cachedImports("set", 77, 10, c.This, c.Argument(1))
			if err != nil {
				return js.Value{}, err
			}
			mm.f.at("set", 77, 60)
			return c.This, goutil.Set(r, entry, c.Argument(0), c.Argument(2))
		}},
		{&mm.rHas, "has", 2, 82, 34, func(c js.FunctionCall) (js.Value, error) {
			entry, err := mm.cachedImports("has", 82, 34, c.This, c.Argument(1))
			if err != nil {
				return js.Value{}, err
			}
			mm.f.at("has", 82, 26)
			has, err := entry.Has(c.Argument(0))
			return r.Bool(has), err
		}},
	})
	if err != nil {
		return js.Value{}, err
	}
	loadCache, err := mm.class("LoadCache", 90, false, []method{
		{&mm.lGet, "get", 1, 92, 5, func(c js.FunctionCall) (js.Value, error) {
			entry, err := mm.jobs("get", 92, 94, c)
			if err != nil || entry.IsNullish() {
				return js.Value{}, err
			}
			mm.f.at("get", 94, 28)
			return goutil.Get(r, entry, mm.typeOf(c))
		}},
		{&mm.lSet, "set", 1, 97, 5, mm.loadSet},
		{&mm.lHas, "has", 1, 113, 5, func(c js.FunctionCall) (js.Value, error) {
			entry, err := mm.jobs("has", 113, 115, c)
			if err != nil || entry.IsNullish() {
				return r.Bool(false), err
			}
			mm.f.at("has", 115, 28)
			job, err := goutil.Get(r, entry, mm.typeOf(c))
			return r.Bool(!job.IsUndefined()), err
		}},
		{&mm.lDrop, "delete", 1, 118, 26, func(c js.FunctionCall) (js.Value, error) {
			cached, err := mm.superGet(c.This, c.Argument(0))
			if err != nil || !cached.ToBoolean() {
				return js.Value{}, err
			}
			mm.f.at("delete", 120, 20)
			return js.Value{}, goutil.Set(r, cached, mm.typeOf(c), js.Value{})
		}},
	})
	if err != nil {
		return js.Value{}, err
	}
	return e.m.object(js.Value{}, "LoadCache", loadCache, "ResolveCache", resolveCache)
}

// method is a method of one of module_map's classes: fn runs in its frame, at line:col.
type method struct {
	dst       *js.Value
	name      string
	length    int
	line, col int
	fn        js.Func
}

// class makes `class name extends SafeMap { constructor(i) { super(i); } ... }`, whose constructor
// is at line and whose methods are ms; brand gives its instances ResolveCache's brand.
func (mm *moduleMap) class(name string, line int, brand bool, ms []method) (js.Value, error) {
	r := mm.r
	c, err := goutil.Subclass(r, name, 1, mm.safeMap, r.NewScopedFunction, func(c js.FunctionCall) (out js.Value, err error) {
		err = mm.f.construct(name, line, 20, js.Value{}, func() (err error) {
			out, err = r.Construct(mm.safeMap, c.NewTarget, c.Argument(0))
			return err
		})
		if err != nil || !brand {
			return out, err
		}
		return out, out.SetPrivate(resolveBrand, r.Bool(true))
	})
	if err != nil {
		return js.Value{}, err
	}
	proto, err := c.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	for _, m := range ms {
		f, err := r.NewScopedMethod(m.name, m.length, func(c js.FunctionCall) (out js.Value, err error) {
			err = mm.f.method(m.name, m.line, m.col, c.This, *m.dst, func() (err error) {
				out, err = m.fn(c)
				return err
			})
			return out, err
		})
		if err != nil {
			return js.Value{}, err
		}
		*m.dst = f
		if err := proto.DefineDataProperty(m.name, f, true, false, true); err != nil {
			return js.Value{}, err
		}
	}
	return c, nil
}

// serializeKey is ResolveCache's serializeKey(specifier, importAttributes): specifier and the
// attributes sorted by key, as the cache's key.
func (mm *moduleMap) serializeKey(specifier, attrs js.Value) (js.Value, error) {
	const fn = "serializeKey"
	r, f := mm.r, mm.f
	keys, err := r.Call(mm.e.objectKeys, js.Value{}, attrs)
	if err != nil {
		return js.Value{}, err
	}
	n, err := keys.Length()
	if err != nil {
		return js.Value{}, err
	}
	if n == 0 {
		f.at(fn, 44, 24)
		return mm.withColons(specifier)
	}
	f.at(fn, 47, 22)
	head, err := mm.withColons(specifier)
	if err != nil {
		return js.Value{}, err
	}
	if keys, err = r.Call(mm.sort, js.Value{}, keys); err != nil {
		return js.Value{}, err
	}
	f.at(fn, 48, 7)
	entries, err := r.Call(mm.mapArray, js.Value{}, keys, mm.entryFn, attrs)
	if err != nil {
		return js.Value{}, err
	}
	joined, err := r.Call(mm.join, js.Value{}, entries, mm.e.m.str(","))
	if err != nil {
		return js.Value{}, err
	}
	return mm.e.m.str(head.String() + joined.String()), nil
}

// withColons is specifier + '::'.
func (mm *moduleMap) withColons(specifier js.Value) (js.Value, error) {
	if specifier.IsString() {
		return mm.e.m.str(specifier.String() + "::"), nil
	}
	return goutil.Add(mm.r, specifier, mm.e.m.str("::"))
}

// serializeEntry is serializeKey's (key) => JSONStringify(key) + JSONStringify(importAttributes[key]),
// which ArrayPrototypeMap calls with the attributes as this.
func (mm *moduleMap) serializeEntry(c js.FunctionCall) (out js.Value, err error) {
	r, f := mm.r, mm.f
	err = f.in("", 50, 18, func() error {
		key := c.Argument(0)
		k, err := r.Call(mm.toJSON, js.Value{}, key)
		if err != nil {
			return err
		}
		f.at("", 50, 69)
		v, err := goutil.Get(r, c.This, key)
		if err != nil {
			return err
		}
		f.at("", 50, 39)
		if v, err = r.Call(mm.toJSON, js.Value{}, v); err != nil {
			return err
		}
		out, err = goutil.Add(r, k, v)
		return err
	})
	return out, err
}

// cachedImports is ResolveCache's this.#getModuleCachedImports(parentURL), at line:col of the
// method fn: the object of parentURL's resolutions, which it makes on the first.
func (mm *moduleMap) cachedImports(fn string, line, col int, this, parentURL js.Value) (js.Value, error) {
	r := mm.r
	if !this.IsObject() || !this.HasPrivate(resolveBrand) {
		mm.f.at(fn, line, col)
		if this.IsNullish() {
			return js.Value{}, r.ThrowTypeError("Cannot read properties of %s (reading 'ResolveCache')", this.String())
		}
		return js.Value{}, r.ThrowTypeError("Receiver must be an instance of class ResolveCache")
	}
	entry, err := this.MapGet(parentURL)
	if err != nil || !entry.IsNullish() {
		return entry, err
	}
	if entry, err = r.NewObjectWithPrototype(mm.e.m.null); err != nil {
		return js.Value{}, err
	}
	return entry, this.MapSet(parentURL, entry)
}

// typeOf is a LoadCache method's type argument, kImplicitTypeAttribute when undefined.
func (mm *moduleMap) typeOf(c js.FunctionCall) js.Value {
	if t := c.Argument(1); !t.IsUndefined() {
		return t
	}
	return mm.e.m.str(kImplicitTypeAttribute)
}

// jobs validates a LoadCache method's url and type, at line, and is super.get(url), at getLine.
func (mm *moduleMap) jobs(fn string, line, getLine int, c js.FunctionCall) (js.Value, error) {
	r, f := mm.r, mm.f
	url := c.Argument(0)
	if _, err := util.Validate(r, util.ValidateString, url, mm.e.m.str("url")); err != nil {
		return js.Value{}, err
	}
	f.at(fn, line+1, 5)
	if _, err := util.Validate(r, util.ValidateString, mm.typeOf(c), mm.e.m.str("type")); err != nil {
		return js.Value{}, err
	}
	f.at(fn, getLine, 18)
	return mm.superGet(c.This, url)
}

// superGet is a LoadCache method's super.get(key): Map.prototype.get, which throws for a receiver
// that is no Map.
func (mm *moduleMap) superGet(this, key js.Value) (js.Value, error) {
	if this.IsMap() {
		return this.MapGet(key)
	}
	return mm.r.Call(mm.mapGet, this, key)
}

// loadSet is LoadCache's set(url, type = kImplicitTypeAttribute, job): job, a ModuleJob or a
// function making one, stored for url and type.
func (mm *moduleMap) loadSet(c js.FunctionCall) (js.Value, error) {
	const fn = "set"
	r, f := mm.r, mm.f
	url, job := c.Argument(0), c.Argument(2)
	typ := mm.typeOf(c)
	if _, err := util.Validate(r, util.ValidateString, url, mm.e.m.str("url")); err != nil {
		return js.Value{}, err
	}
	f.at(fn, 98, 5)
	if _, err := util.Validate(r, util.ValidateString, typ, mm.e.m.str("type")); err != nil {
		return js.Value{}, err
	}
	moduleJob, err := builtin.Require(r, "internal/modules/esm/module_job")
	if err != nil {
		return js.Value{}, err
	}
	base, err := moduleJob.Get("ModuleJobBase")
	if err != nil {
		return js.Value{}, err
	}
	f.at(fn, 101, 13)
	is, err := r.InstanceOf(job, base)
	if err != nil {
		return js.Value{}, err
	}
	if !is && !job.IsFunction() {
		f.at(fn, 103, 13)
		return js.Value{}, nerrors.ThrowNew(r, "", "ERR_INVALID_ARG_TYPE", "job", "ModuleJob", job)
	}
	if mm.debug.On() {
		f.at(fn, 105, 5)
		kind := typ.String()
		if kind == kImplicitTypeAttribute {
			kind = "implicit type"
		}
		if err := mm.debug.Log(mm.e.m.str("Storing " + url.String() + " (" + kind + ") in ModuleLoadMap")); err != nil {
			return js.Value{}, err
		}
	}
	f.at(fn, 108, 36)
	cached, err := mm.superGet(c.This, url)
	if err != nil {
		return js.Value{}, err
	}
	if cached.IsNullish() {
		if cached, err = r.NewObjectWithPrototype(mm.e.m.null); err != nil {
			return js.Value{}, err
		}
	}
	f.at(fn, 109, 28)
	if err := goutil.Set(r, cached, typ, job); err != nil {
		return js.Value{}, err
	}
	f.at(fn, 110, 18)
	if c.This.IsMap() {
		return c.This, c.This.MapSet(url, cached)
	}
	return r.Call(mm.mapSet, c.This, url, cached)
}
