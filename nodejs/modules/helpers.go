package modules

import (
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/textcodec"
	"github.com/samyfodil/warp/nodejs/require"
)

const helpersScript = "node:internal/modules/helpers"

func init() { register("internal/modules/helpers", (*mod).helpersExports) }

// helpersMod is internal/modules/helpers: what the CommonJS and ESM loaders share.
type helpersMod struct {
	m   *mod
	f   *frames
	fns map[string]js.Value // the exported functions, by name

	prim, process, fs js.Value
	builtinModule     js.Value // realm's BuiltinModule
	realpathCacheKey  js.Value
	realpathCache     js.Value // node's realpathCache, a SafeMap
	cjsConditions     js.Value // a SafeSet, once initializeCjsConditions ran
	module            js.Value // lazyModule's Module, once read
	tmpdir            js.Value // lazyTmpdir's, once read
	fileScheme, one   js.Value
	kRequire          js.PropKey
	debug             *builtin.Debug

	startedCJS, startedESM bool

	// the functions makeRequireFunction makes, their data the module
	requireT, resolveT, pathsT *js.FunctionTemplate
	// addBuiltinLibsToObject's: its forEach callback, data [object, dummyModule]; a builtin's getter
	// and setReal, data [object, name, dummyModule, setReal]; the getter of a loaded one, data [lib]
	eachT, getT, setRealT, libT *js.FunctionTemplate
}

func (m *mod) helpersExports() (js.Value, error) {
	r := m.r
	h := &helpersMod{m: m, f: newFrames(r, helpersScript), fns: map[string]js.Value{}, debug: builtin.Debuglog(r, "module")}
	var err error
	if err := h.setup(); err != nil {
		return js.Value{}, err
	}
	exports, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	constants, err := h.constants()
	if err != nil {
		return js.Value{}, err
	}
	flush, err := m.modulesBinding.Get("flushCompileCache")
	if err != nil {
		return js.Value{}, err
	}
	getBuiltin, err := GetBuiltinModule(r)
	if err != nil {
		return js.Value{}, err
	}
	for _, e := range []struct {
		name   string
		length int
		fn     js.Func
		value  js.Value
		method bool // an object literal's method: no prototype, no construct
	}{
		{"addBuiltinLibsToObject", 2, h.addBuiltinLibsToObject, js.Value{}, false},
		{"assertBufferSource", 3, h.assertBufferSourceCall, js.Value{}, false},
		{"constants", 0, nil, constants, false},
		{"enableCompileCache", 1, h.enableCompileCache, js.Value{}, false},
		{"flushCompileCache", 0, nil, flush, false},
		{"getBuiltinModule", 0, nil, getBuiltin, false},
		{"getCjsConditions", 0, h.getCjsConditions, js.Value{}, false},
		{"getCompileCacheDir", 0, h.getCompileCacheDir, js.Value{}, false},
		{"initializeCjsConditions", 0, h.initializeCjsConditions, js.Value{}, false},
		{"loadBuiltinModule", 1, h.loadBuiltinModule, js.Value{}, false},
		{"makeRequireFunction", 1, h.makeRequireFunction, js.Value{}, false},
		{"normalizeReferrerURL", 1, h.normalizeReferrerURL, js.Value{}, false},
		{"stringify", 1, h.stringify, js.Value{}, false},
		{"stripBOM", 1, h.stripBOM, js.Value{}, false},
		{"toRealPath", 1, h.toRealPath, js.Value{}, false},
		{"hasStartedUserCJSExecution", 0, func(js.FunctionCall) (js.Value, error) { return r.ToValue(h.startedCJS) }, js.Value{}, true},
		{"setHasStartedUserCJSExecution", 0, func(js.FunctionCall) (js.Value, error) {
			h.startedCJS = true
			return js.Value{}, nil
		}, js.Value{}, true},
		{"hasStartedUserESMExecution", 0, func(js.FunctionCall) (js.Value, error) { return r.ToValue(h.startedESM) }, js.Value{}, true},
		{"setHasStartedUserESMExecution", 0, func(js.FunctionCall) (js.Value, error) {
			h.startedESM = true
			return js.Value{}, nil
		}, js.Value{}, true},
		{"urlToFilename", 1, h.urlToFilename, js.Value{}, false},
	} {
		v := e.value
		switch {
		case e.fn == nil:
		case e.method:
			v, err = r.NewMethod(e.name, e.length, e.fn)
		default:
			v, err = goutil.Function(r, e.name, e.length, e.fn)
		}
		if err != nil {
			return js.Value{}, err
		}
		h.fns[e.name] = v
		if err := exports.Set(e.name, v); err != nil {
			return js.Value{}, err
		}
	}
	return exports, nil
}

// setup is what the module reads when it loads: its requires and the realpath cache.
func (h *helpersMod) setup() error {
	r := h.m.r
	var err error
	if h.kRequire, err = r.PropKey("require"); err != nil {
		return err
	}
	if h.prim, err = builtin.Primordials(r); err != nil {
		return err
	}
	realm, err := builtin.Require(r, "internal/bootstrap/realm")
	if err != nil {
		return err
	}
	if h.builtinModule, err = realm.Get("BuiltinModule"); err != nil {
		return err
	}
	if h.fs, err = builtin.Require(r, "fs"); err != nil {
		return err
	}
	fsUtils, err := builtin.Require(r, "internal/fs/utils")
	if err != nil {
		return err
	}
	if h.realpathCacheKey, err = fsUtils.Get("realpathCacheKey"); err != nil {
		return err
	}
	if h.process, err = require.Require(r, "process"); err != nil {
		return err
	}
	safeMap, err := h.prim.Get("SafeMap")
	if err != nil {
		return err
	}
	if h.realpathCache, err = r.New(safeMap); err != nil {
		return err
	}
	if h.fileScheme, err = r.ToValue("file://"); err != nil {
		return err
	}
	if h.one, err = r.ToValue(1); err != nil {
		return err
	}
	for _, t := range []struct {
		dst    **js.FunctionTemplate
		name   string
		length int
		fn     js.Func
		ctor   bool
	}{
		{&h.requireT, "require", 1, h.require, true},
		{&h.resolveT, "resolve", 2, h.resolve, true},
		{&h.pathsT, "paths", 1, h.paths, true},
		{&h.eachT, "", 1, h.addBuiltinLib, false},
		{&h.getT, "get", 0, h.builtinGetter, false},
		{&h.setRealT, "setReal", 1, h.setReal, false},
		{&h.libT, "get", 0, func(c js.FunctionCall) (js.Value, error) { return c.Data.GetIndex(0) }, false},
	} {
		if t.ctor {
			*t.dst, err = r.NewConstructorTemplate(t.name, t.length, t.fn)
		} else {
			*t.dst, err = r.NewFunctionTemplate(t.name, t.length, t.fn)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// call runs fn in the frame of the exported function name, called on c.This, at line:col.
func (h *helpersMod) call(name string, line, col int, c js.FunctionCall, fn func() (js.Value, error)) (js.Value, error) {
	var out js.Value
	err := h.f.method(name, line, col, c.This, h.fns[name], func() (err error) {
		out, err = fn()
		return err
	})
	return out, err
}

// primordial calls primordials[name](args...).
func (h *helpersMod) primordial(name string, args ...js.Value) (js.Value, error) {
	fn, err := h.prim.Get(name)
	if err != nil {
		return js.Value{}, err
	}
	return h.m.r.Call(fn, js.Value{}, args...)
}

// toRealPath is node's toRealPath(requestPath): fs.realpathSync(requestPath,
// { [realpathCacheKey]: realpathCache }), through fs's exports, which a program may patch.
func (h *helpersMod) toRealPath(c js.FunctionCall) (js.Value, error) {
	return h.call("toRealPath", 61, 13, c, func() (js.Value, error) {
		r := h.m.r
		realpathSync, err := h.fs.Get("realpathSync")
		if err != nil {
			return js.Value{}, err
		}
		options, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := options.SetKeyValue(h.realpathCacheKey, h.realpathCache); err != nil {
			return js.Value{}, err
		}
		return r.Call(realpathSync, h.fs, c.Argument(0), options)
	})
}

func (h *helpersMod) initializeCjsConditions(c js.FunctionCall) (js.Value, error) {
	return h.call("initializeCjsConditions", 72, 26, c, func() (js.Value, error) { return js.Value{}, h.initCjsConditions() })
}

// initCjsConditions is node's initializeCjsConditions, in its frame: the SafeSet of require, node,
// node-addons but with --no-addons, the --conditions, then module-sync with
// --experimental-require-module.
func (h *helpersMod) initCjsConditions() error {
	r := h.m.r
	names := []js.Value{}
	conds := []any{"require", "node"}
	if no, _ := builtin.OptionValue("--no-addons").(bool); !no {
		conds = append(conds, "node-addons")
	}
	if user, ok := builtin.OptionValue("--conditions").([]any); ok {
		conds = append(conds, user...)
	}
	for _, c := range conds {
		v, err := r.ToValue(c)
		if err != nil {
			return err
		}
		names = append(names, v)
	}
	list, err := r.NewArray(names...)
	if err != nil {
		return err
	}
	safeSet, err := h.prim.Get("SafeSet")
	if err != nil {
		return err
	}
	h.f.at("initializeCjsConditions", 76, 19)
	set, err := r.New(safeSet, list)
	if err != nil {
		return err
	}
	if on, _ := builtin.OptionValue("--experimental-require-module").(bool); on {
		h.f.at("initializeCjsConditions", 83, 19)
		v, err := r.ToValue("module-sync")
		if err != nil {
			return err
		}
		if err := set.SetAdd(v); err != nil {
			return err
		}
	}
	h.cjsConditions = set.Keep()
	return nil
}

func (h *helpersMod) getCjsConditions(c js.FunctionCall) (js.Value, error) {
	return h.call("getCjsConditions", 92, 5, c, func() (js.Value, error) {
		if !h.cjsConditions.IsObject() {
			if err := h.f.in("initializeCjsConditions", 72, 26, h.initCjsConditions); err != nil {
				return js.Value{}, err
			}
		}
		return h.cjsConditions, nil
	})
}

// loadBuiltinModule is node's loadBuiltinModule(id): the BuiltinModule of a public builtin, compiled
// for user code, else undefined.
func (h *helpersMod) loadBuiltinModule(c js.FunctionCall) (js.Value, error) {
	const fn = "loadBuiltinModule"
	return h.call(fn, 102, 22, c, func() (js.Value, error) {
		r := h.m.r
		id := c.Argument(0)
		can, err := h.method(h.builtinModule, "canBeRequiredByUsers", id)
		if err != nil || !can.ToBoolean() {
			return js.Value{}, err
		}
		h.f.at(fn, 106, 29)
		builtins, err := h.builtinModule.Get("map")
		if err != nil {
			return js.Value{}, err
		}
		h.f.at(fn, 106, 33)
		mod, err := builtins.MapGet(id)
		if err != nil {
			return js.Value{}, err
		}
		if h.debug.On() {
			h.f.at(fn, 107, 3)
			msg, err := r.ToValue("load built-in module %s")
			if err != nil {
				return js.Value{}, err
			}
			if err := h.debug.Log(msg, id); err != nil {
				return js.Value{}, err
			}
		}
		h.f.at(fn, 109, 7)
		if _, err := h.method(mod, "compileForPublicLoader"); err != nil {
			return js.Value{}, err
		}
		return mod, nil
	})
}

// method is o[name](args...).
func (h *helpersMod) method(o js.Value, name string, args ...js.Value) (js.Value, error) {
	fn, err := o.Get(name)
	if err != nil {
		return js.Value{}, err
	}
	return h.m.r.Call(fn, o, args...)
}

// lazyModule is node's lazyModule(): the CommonJS loader's Module, read once.
func (h *helpersMod) lazyModule() (js.Value, error) {
	if h.module.IsObject() {
		return h.module, nil
	}
	loader, err := builtin.Require(h.m.r, "internal/modules/cjs/loader")
	if err != nil {
		return js.Value{}, err
	}
	module, err := loader.Get("Module")
	if err != nil {
		return js.Value{}, err
	}
	h.module = module.Keep()
	return h.module, nil
}

// makeRequireFunction is node's makeRequireFunction(mod): the require of a CommonJS module, with
// resolve, resolve.paths, main, extensions and cache, each of its functions calling through what a
// program may patch (mod.require, Module._resolveFilename, Module._resolveLookupPaths).
func (h *helpersMod) makeRequireFunction(c js.FunctionCall) (js.Value, error) {
	const fn = "makeRequireFunction"
	return h.call(fn, 129, 18, c, func() (js.Value, error) {
		r := h.m.r
		mod := c.Argument(0)
		module, err := h.lazyModule()
		if err != nil {
			return js.Value{}, err
		}
		h.f.at(fn, 130, 11)
		is, err := r.InstanceOf(mod, module)
		if err != nil {
			return js.Value{}, err
		}
		if !is {
			h.f.at(fn, 131, 11)
			return js.Value{}, nerrors.ArgType(r, "mod", []string{"Module"}, mod)
		}
		require, err := h.requireT.New(mod)
		if err != nil {
			return js.Value{}, err
		}
		resolve, err := h.resolveT.New(mod)
		if err != nil {
			return js.Value{}, err
		}
		h.f.at(fn, 148, 19)
		if err := require.Set("resolve", resolve); err != nil {
			return js.Value{}, err
		}
		paths, err := h.pathsT.New(mod)
		if err != nil {
			return js.Value{}, err
		}
		h.f.at(fn, 159, 17)
		if err := resolve.Set("paths", paths); err != nil {
			return js.Value{}, err
		}
		h.f.at(fn, 161, 43)
		main, err := h.process.Get("mainModule")
		if err != nil {
			return js.Value{}, err
		}
		h.f.at(fn, 161, 3)
		if err := require.DefineDataProperty("main", main, true, true, true); err != nil {
			return js.Value{}, err
		}
		for _, p := range []struct {
			key, from string
			line, col int
		}{{"extensions", "_extensions", 164, 31}, {"cache", "_cache", 166, 26}} {
			h.f.at(fn, p.line, p.col)
			v, err := module.Get(p.from)
			if err != nil {
				return js.Value{}, err
			}
			if err := require.Set(p.key, v); err != nil {
				return js.Value{}, err
			}
		}
		return require, nil
	})
}

// require is a module's require(path): mod.require(path).
func (h *helpersMod) require(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := h.f.method("require", 135, 16, c.This, js.Value{}, func() (err error) {
		fn, err := c.Data.GetProp(h.kRequire)
		if err != nil {
			return err
		}
		out, err = h.m.r.Call(fn, c.Data, c.Argument(0))
		return err
	})
	return out, err
}

// resolve is require.resolve(request, options): Module._resolveFilename(request, mod, false,
// options).
func (h *helpersMod) resolve(c js.FunctionCall) (js.Value, error) {
	r := h.m.r
	var out js.Value
	err := h.f.method("resolve", 144, 5, c.This, js.Value{}, func() error {
		request := c.Argument(0)
		if err := nerrors.ValidateString(r, request, "request"); err != nil {
			return err
		}
		no, err := r.ToValue(false)
		if err != nil {
			return err
		}
		h.f.at("resolve", 145, 19)
		out, err = h.method(h.module, "_resolveFilename", request, c.Data, no, c.Argument(1))
		return err
	})
	return out, err
}

// paths is require.resolve.paths(request): Module._resolveLookupPaths(request, mod).
func (h *helpersMod) paths(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := h.f.method("paths", 155, 5, c.This, js.Value{}, func() error {
		request := c.Argument(0)
		if err := nerrors.ValidateString(h.m.r, request, "request"); err != nil {
			return err
		}
		h.f.at("paths", 156, 19)
		var err error
		out, err = h.method(h.module, "_resolveLookupPaths", request, c.Data)
		return err
	})
	return out, err
}

// stripBOM is node's stripBOM(content): content without a leading U+FEFF, the primordials making a
// content that is no string one, as node's do.
func (h *helpersMod) stripBOM(c js.FunctionCall) (js.Value, error) {
	return h.call("stripBOM", 178, 7, c, func() (js.Value, error) {
		content := c.Argument(0)
		code, err := h.primordial("StringPrototypeCharCodeAt", content)
		if err != nil {
			return js.Value{}, err
		}
		if f, err := code.ToNumber(); err != nil || f != 0xFEFF {
			return content, err
		}
		h.f.at("stripBOM", 179, 15)
		return h.primordial("StringPrototypeSlice", content, h.one)
	})
}

// addBuiltinLibsToObject is node's addBuiltinLibsToObject(object, dummyModuleName): on object, a
// lazy accessor for each public builtin without an underscore or slash in its name that object
// does not have, which a program may assign over.
func (h *helpersMod) addBuiltinLibsToObject(c js.FunctionCall) (js.Value, error) {
	const fn = "addBuiltinLibsToObject"
	return h.call(fn, 191, 18, c, func() (js.Value, error) {
		r := h.m.r
		loader, err := builtin.Require(r, "internal/modules/cjs/loader")
		if err != nil {
			return js.Value{}, err
		}
		module, err := loader.Get("Module")
		if err != nil {
			return js.Value{}, err
		}
		h.f.at(fn, 192, 11)
		builtinModules, err := module.Get("builtinModules")
		if err != nil {
			return js.Value{}, err
		}
		h.f.at(fn, 197, 23)
		dummy, err := r.New(module, c.Argument(1))
		if err != nil {
			return js.Value{}, err
		}
		data, err := r.NewArray(c.Argument(0), dummy)
		if err != nil {
			return js.Value{}, err
		}
		each, err := h.eachT.New(data)
		if err != nil {
			return js.Value{}, err
		}
		h.f.at(fn, 199, 3)
		_, err = h.primordial("ArrayPrototypeForEach", builtinModules, each)
		return js.Value{}, err
	})
}

// addBuiltinLib is addBuiltinLibsToObject's forEach callback, for the builtin name.
func (h *helpersMod) addBuiltinLib(c js.FunctionCall) (js.Value, error) {
	r := h.m.r
	name := c.Argument(0)
	object, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	dummy, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, h.f.in("", 202, 9, func() error {
		first, err := name.GetIndex(0)
		if err != nil {
			return err
		}
		if first.IsString() && first.String() == "_" {
			return nil
		}
		h.f.at("", 203, 9)
		slash, err := r.ToValue("/")
		if err != nil {
			return err
		}
		has, err := h.primordial("StringPrototypeIncludes", name, slash)
		if err != nil || has.ToBoolean() {
			return err
		}
		h.f.at("", 204, 9)
		own, err := h.hasOwn(object, name)
		if err != nil || own {
			return err
		}
		data, err := r.NewArray(object, name, dummy, js.Value{})
		if err != nil {
			return err
		}
		set, err := h.setRealT.New(data)
		if err != nil {
			return err
		}
		if err := data.SetIndex(3, set); err != nil {
			return err
		}
		get, err := h.getT.New(data)
		if err != nil {
			return err
		}
		h.f.at("", 220, 5)
		return object.DefineAccessorProperty(name, get, set, false, true)
	})
}

// hasOwn is ObjectPrototypeHasOwnProperty(o, key).
func (h *helpersMod) hasOwn(o, key js.Value) (bool, error) {
	r := h.m.r
	if o.IsObject() && !r.IsProxy(o) {
		if has, ok := r.HasOwnProperty(o.Raw(), key.Raw()); ok {
			return has, nil
		}
	}
	res, err := h.primordial("ObjectPrototypeHasOwnProperty", o, key)
	return res.ToBoolean(), err
}

// builtinGetter is a builtin's getter on the object: dummyModule.require(name), then the property
// redefined to return it, if it still can be.
func (h *helpersMod) builtinGetter(c js.FunctionCall) (js.Value, error) {
	var at [4]js.Value
	for i := range at {
		v, err := c.Data.GetIndex(int64(i))
		if err != nil {
			return js.Value{}, err
		}
		at[i] = v
	}
	object, name, dummy, set := at[0], at[1], at[2], at[3]
	var lib js.Value
	err := h.f.in("get", 223, 33, func() (err error) {
		if lib, err = h.method(dummy, "require", name); err != nil {
			return err
		}
		data, err := h.m.r.NewArray(lib)
		if err != nil {
			return err
		}
		get, err := h.libT.New(data)
		if err != nil {
			return err
		}
		h.f.at("get", 228, 11)
		if err := object.DefineAccessorProperty(name, get, set, false, true); err != nil {
			if _, ok := thrown(err); !ok {
				return err
			}
		}
		return nil
	})
	return lib, err
}

// setReal is a builtin's setter on the object: the accessor deleted, then the value assigned.
func (h *helpersMod) setReal(c js.FunctionCall) (js.Value, error) {
	object, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	name, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, h.f.in("setReal", 216, 7, func() error {
		if err := object.DeleteKey(name); err != nil {
			return err
		}
		h.f.at("setReal", 217, 20)
		return object.SetKeyValue(name, c.Argument(0))
	})
}

// normalizeReferrerURL is node's normalizeReferrerURL(referrerName): an absolute path's file URL, a
// URL as it is, else undefined; anything but a string, null or undefined fails an assertion.
func (h *helpersMod) normalizeReferrerURL(c js.FunctionCall) (js.Value, error) {
	const fn = "normalizeReferrerURL"
	return h.call(fn, 262, 14, c, func() (js.Value, error) {
		r := h.m.r
		ref := c.Argument(0)
		if ref.IsNullish() {
			return js.Value{}, nil
		}
		if ref.IsString() {
			abs, err := h.method(h.m.path.Module(), "isAbsolute", ref)
			if err != nil {
				return js.Value{}, err
			}
			if abs.ToBoolean() {
				h.f.at(fn, 263, 14)
				u, err := h.urlFn("pathToFileURL", ref)
				if err != nil {
					return js.Value{}, err
				}
				h.f.at(fn, 263, 42)
				return u.Get("href")
			}
			if strings.HasPrefix(ref.String(), "file://") {
				return ref, nil
			}
			h.f.at(fn, 267, 9)
			ok, err := r.Call(h.m.urlCanParse, js.Value{}, ref)
			if err != nil || !ok.ToBoolean() {
				return js.Value{}, err
			}
			return ref, nil
		}
		h.f.at(fn, 274, 48)
		util, err := builtin.Require(r, "internal/util/inspect")
		if err != nil {
			return js.Value{}, err
		}
		shown, err := h.method(util, "inspect", ref)
		if err != nil {
			return js.Value{}, err
		}
		prefix, err := r.ToValue("Unreachable code reached by ")
		if err != nil {
			return js.Value{}, err
		}
		msg, err := r.Concat(prefix, shown)
		if err != nil {
			return js.Value{}, err
		}
		h.f.at(fn, 274, 10)
		assert, err := builtin.Require(r, "internal/assert")
		if err != nil {
			return js.Value{}, err
		}
		_, err = h.method(assert, "fail", msg)
		return js.Value{}, err
	})
}

// urlFn calls internal/url's function name.
func (h *helpersMod) urlFn(name string, args ...js.Value) (js.Value, error) {
	fn, err := h.m.url.Get(name)
	if err != nil {
		return js.Value{}, err
	}
	return h.m.r.Call(fn, js.Value{}, args...)
}

// urlToFilename is node's urlToFilename(url): a file URL's path, anything else as it is.
func (h *helpersMod) urlToFilename(c js.FunctionCall) (js.Value, error) {
	return h.call("urlToFilename", 282, 14, c, func() (js.Value, error) {
		url := c.Argument(0)
		if !url.ToBoolean() {
			return url, nil
		}
		file := url.IsString() && strings.HasPrefix(url.String(), "file://")
		if !url.IsString() {
			res, err := h.primordial("StringPrototypeStartsWith", url, h.fileScheme)
			if err != nil {
				return js.Value{}, err
			}
			file = res.ToBoolean()
		}
		if !file {
			return url, nil
		}
		h.f.at("urlToFilename", 283, 12)
		return h.urlFn("fileURLToPath", url)
	})
}

func (h *helpersMod) assertBufferSourceCall(c js.FunctionCall) (js.Value, error) {
	return h.call("assertBufferSource", 337, 7, c, func() (js.Value, error) {
		return js.Value{}, h.assertBufferSource(c.Argument(0), c.Argument(1).ToBoolean(), c.Argument(2))
	})
}

// assertBufferSource is node's assertBufferSource(body, allowString, hookName), in its frame: body
// is a typed array, a DataView or an ArrayBuffer (shared or not), or a string when allowString.
func (h *helpersMod) assertBufferSource(body js.Value, allowString bool, hookName js.Value) error {
	r := h.m.r
	if allowString && body.IsString() {
		return nil
	}
	if body.IsArrayBufferView() || r.InternalClass(body) == "ArrayBuffer" || r.IsSharedArrayBuffer(body) {
		return nil
	}
	want := "array buffer, or typed array"
	if allowString {
		want = "string, " + want
	}
	h.f.at("assertBufferSource", 340, 9)
	return nerrors.ThrowNew(r, "", "ERR_INVALID_RETURN_PROPERTY_VALUE", want, hookName, "source", body)
}

// stringify is node's stringify(body): a string as it is, a buffer source decoded as TextDecoder's
// UTF-8 decodes it (a leading BOM dropped, a bad sequence U+FFFD).
func (h *helpersMod) stringify(c js.FunctionCall) (js.Value, error) {
	return h.call("stringify", 357, 3, c, func() (js.Value, error) {
		r := h.m.r
		body := c.Argument(0)
		if body.IsString() {
			return body, nil
		}
		load, err := r.ToValue("load")
		if err != nil {
			return js.Value{}, err
		}
		if err := h.f.in("assertBufferSource", 340, 9, func() error {
			return h.assertBufferSource(body, false, load)
		}); err != nil {
			return js.Value{}, err
		}
		h.f.at("stringify", 360, 18)
		b, _ := r.Bytes(body)
		return r.ToValue(textcodec.DecodeUTF8(b))
	})
}

// enableCompileCache is node's enableCompileCache(cacheDir): the binding's
// [status, message, directory] as { status, message, directory }, without an empty one.
func (h *helpersMod) enableCompileCache(c js.FunctionCall) (js.Value, error) {
	const fn = "enableCompileCache"
	return h.call(fn, 375, 24, c, func() (js.Value, error) {
		r := h.m.r
		dir := c.Argument(0)
		if dir.IsUndefined() {
			h.f.at(fn, 373, 21)
			tmp, err := h.lazyTmpdir()
			if err != nil {
				return js.Value{}, err
			}
			h.f.at(fn, 373, 16)
			if dir, err = r.ToValue(h.m.path.Join(tmp.String(), "node-compile-cache")); err != nil {
				return js.Value{}, err
			}
		}
		enable, err := h.m.modulesBinding.Get("enableCompileCache")
		if err != nil {
			return js.Value{}, err
		}
		h.f.at(fn, 375, 24)
		native, err := r.Call(enable, js.Value{}, dir)
		if err != nil {
			return js.Value{}, err
		}
		result, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		for i, key := range []string{"status", "message", "directory"} {
			v, err := native.GetIndex(int64(i))
			if err != nil {
				return js.Value{}, err
			}
			if i > 0 && !v.ToBoolean() {
				continue
			}
			if err := result.Set(key, v); err != nil {
				return js.Value{}, err
			}
		}
		return result, nil
	})
}

// lazyTmpdir is node's lazyTmpdir(): os.tmpdir(), read once.
func (h *helpersMod) lazyTmpdir() (js.Value, error) {
	if h.tmpdir.IsString() {
		return h.tmpdir, nil
	}
	os, err := builtin.Require(h.m.r, "os")
	if err != nil {
		return js.Value{}, err
	}
	tmp, err := h.method(os, "tmpdir")
	if err != nil {
		return js.Value{}, err
	}
	h.tmpdir = tmp.Keep()
	return h.tmpdir, nil
}

// getCompileCacheDir is node's getCompileCacheDir(): the binding's directory, or undefined.
func (h *helpersMod) getCompileCacheDir(c js.FunctionCall) (js.Value, error) {
	return h.call("getCompileCacheDir", 400, 10, c, func() (js.Value, error) {
		get, err := h.m.modulesBinding.Get("getCompileCacheDir")
		if err != nil {
			return js.Value{}, err
		}
		dir, err := h.m.r.Call(get, js.Value{})
		if err != nil || !dir.ToBoolean() {
			return js.Value{}, err
		}
		return dir, nil
	})
}

// constants is node's frozen { __proto__: null, compileCacheStatus }, compileCacheStatus the frozen
// null-prototype map of the binding's status names to their indices.
func (h *helpersMod) constants() (js.Value, error) {
	r := h.m.r
	names, err := h.m.modulesBinding.Get("compileCacheStatus")
	if err != nil {
		return js.Value{}, err
	}
	n, err := names.Length()
	if err != nil {
		return js.Value{}, err
	}
	status, err := r.NewObjectWithPrototype(h.m.null)
	if err != nil {
		return js.Value{}, err
	}
	for i := range n {
		name, err := names.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		v, err := r.ToValue(i)
		if err != nil {
			return js.Value{}, err
		}
		if err := status.SetKeyValue(name, v); err != nil {
			return js.Value{}, err
		}
	}
	if err := status.SetIntegrityLevel(true); err != nil {
		return js.Value{}, err
	}
	constants, err := r.NewObjectWithPrototype(h.m.null)
	if err != nil {
		return js.Value{}, err
	}
	if err := constants.Set("compileCacheStatus", status); err != nil {
		return js.Value{}, err
	}
	return constants, constants.SetIntegrityLevel(true)
}

type builtinsKey struct{}

// builtins is node's getBuiltinModule, which bootstrap/node.js makes process.getBuiltinModule as
// well: made for the process object, before internal/modules/helpers loads.
type builtins struct {
	r             *js.Runtime
	f             *frames
	fn            js.Value
	builtinModule js.Value
}

// GetBuiltinModule is internal/modules/helpers' getBuiltinModule, one function per runtime, which
// node's bootstrap makes process.getBuiltinModule.
func GetBuiltinModule(r *js.Runtime) (js.Value, error) {
	if b, ok := r.Data(builtinsKey{}).(*builtins); ok {
		return b.fn, nil
	}
	b := &builtins{r: r, f: newFrames(r, helpersScript)}
	fn, err := goutil.Function(r, "getBuiltinModule", 1, b.get)
	if err != nil {
		return js.Value{}, err
	}
	b.fn = fn.Keep()
	r.SetData(builtinsKey{}, b)
	return b.fn, nil
}

// get is getBuiltinModule(id): the exports of the public builtin id names, with or without the
// node: scheme (a node:-only one needs it), else undefined.
func (b *builtins) get(c js.FunctionCall) (js.Value, error) {
	r := b.r
	var out js.Value
	err := b.f.method("getBuiltinModule", 308, 3, c.This, b.fn, func() error {
		id := c.Argument(0)
		if err := nerrors.ValidateString(r, id, "id"); err != nil {
			return err
		}
		if !b.builtinModule.IsObject() {
			realm, err := builtin.Require(r, "internal/bootstrap/realm")
			if err != nil {
				return err
			}
			bm, err := realm.Get("BuiltinModule")
			if err != nil {
				return err
			}
			b.builtinModule = bm.Keep()
		}
		b.f.at("getBuiltinModule", 309, 38)
		normalize, err := b.builtinModule.Get("normalizeRequirableId")
		if err != nil {
			return err
		}
		normalized, err := r.Call(normalize, b.builtinModule, id)
		if err != nil || !normalized.ToBoolean() {
			return err
		}
		b.f.at("getBuiltinModule", 310, 25)
		out, err = builtin.Require(r, normalized.String())
		return err
	})
	return out, err
}
