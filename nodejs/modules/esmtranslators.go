package modules

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

const translatorsScript = "node:internal/modules/esm/translators"

func init() { register("internal/modules/esm/translators", (*mod).translatorsExports) }

// How a CommonJS module's ModuleWrap loads the module when evaluated: createCJSModuleWrap's loadCJS.
const (
	loadCJSModule = iota // loadCJSModule: compiled here and given this file's require
	loadCJSCached        // requireCommonJS's arrow: CJSModule's own load of what the cache holds
	loadCJSNull          // commonjsStrategy's cjsLoader, for a source the load hook left null
)

// The internal fields of the data of a CommonJS module's evaluation callback.
const (
	ceModule = iota
	ceSource
	ceURL
	ceFilename
	ceIsMain
	ceExportNames
	ceLoad // a loadCJS* kind
	ceFields
)

// The internal fields of the data of loadCJSModule's require and require.resolve.
const (
	rqModule = iota
	rqURL
	rqLoader // the cascaded loader
	rqSelf
	rqFields
)

// esmTranslators is node's esm/translators: the map from a module format to the function that
// makes a ModuleWrap of a module's source.
type esmTranslators struct {
	m     *mod
	f     *frames
	debug *builtin.Debug

	translators, cjsCache   js.Value // SafeMaps; cjsCache maps a URL to the module require gives the exports of
	cjsParse, getSourceSync js.Value // read the first time they are needed, as node's are

	moduleFn, requireCJSFn, requireCJSArrow, requireCJSTSArrow, commonjsFn            js.Value
	builtinFn, jsonFn, wasmFn, addonFn, cjsTSFn, moduleTSFn, importModule, exportName js.Value

	compileForCJS, builtinModule, assert, readFileSync, dirname, extname            js.Value
	assertBufferSource, loadBuiltinModule, stringify, stripBOM, urlToFilename       js.Value
	stripTypeScript, cjsModule, wrapModuleLoad, findLongestRegisteredExtension      js.Value
	kIsCachedByESMLoader, kModuleSource, kModuleExport, kModuleExportNames          js.Value
	resolveForCJSWithHooks, loadSourceForCJSWithHooks, fileURLToPath, pathToURL     js.Value
	urlCtor, emitExperimentalWarning, kEmptyObject, setOwnProperty, isWindows       js.Value
	errInvalidReturnPropertyValue, errUnknownBuiltinModule, maybeCacheSourceMap     js.Value
	moduleWrap, process, webAssembly                                                js.Value
	arrayMap, arrayPush, functionCall, jsonParse, objectKeys, hasOwn, reflectApply  js.Value
	safeArrayIterator, safeSet, strIncludes, strReplaceAll, strSlice, strStartsWith js.Value

	cjsEval, cjsNoSourceEval, jsonCachedEval, jsonEval, wasmEval, requireT, resolveT *js.FunctionTemplate
}

func (m *mod) translatorsExports() (js.Value, error) {
	t := &esmTranslators{m: m, f: newFrames(m.r, translatorsScript), debug: builtin.Debuglog(m.r, "esm")}
	if err := t.setup(); err != nil {
		return js.Value{}, err
	}
	return m.object(js.Value{}, "translators", t.translators)
}

func (t *esmTranslators) setup() error {
	r := t.m.r
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	contextify, err := builtin.Binding(r, "contextify")
	if err != nil {
		return err
	}
	mods := map[string]js.Value{}
	for _, id := range []string{"internal/bootstrap/realm", "internal/assert", "fs", "path", "internal/modules/helpers",
		"internal/modules/typescript", "internal/modules/cjs/loader", "internal/url", "internal/util", "internal/errors",
		"internal/source_map/source_map_cache"} {
		if mods[id], err = builtin.Require(r, id); err != nil {
			return err
		}
	}
	codes, err := mods["internal/errors"].Get("codes")
	if err != nil {
		return err
	}
	binding, err := builtin.Binding(r, "module_wrap")
	if err != nil {
		return err
	}
	if t.process, err = require.Require(r, "process"); err != nil {
		return err
	}
	global, err := prim.Get("globalThis")
	if err != nil {
		return err
	}
	t.assert = mods["internal/assert"]
	cjs, helpers, util := mods["internal/modules/cjs/loader"], mods["internal/modules/helpers"], mods["internal/util"]
	for _, p := range []struct {
		dst  *js.Value
		from js.Value
		name string
	}{
		{&t.arrayMap, prim, "ArrayPrototypeMap"},
		{&t.arrayPush, prim, "ArrayPrototypePush"},
		{&t.functionCall, prim, "FunctionPrototypeCall"},
		{&t.jsonParse, prim, "JSONParse"},
		{&t.objectKeys, prim, "ObjectKeys"},
		{&t.hasOwn, prim, "ObjectPrototypeHasOwnProperty"},
		{&t.reflectApply, prim, "ReflectApply"},
		{&t.safeArrayIterator, prim, "SafeArrayIterator"},
		{&t.safeSet, prim, "SafeSet"},
		{&t.strIncludes, prim, "StringPrototypeIncludes"},
		{&t.strReplaceAll, prim, "StringPrototypeReplaceAll"},
		{&t.strSlice, prim, "StringPrototypeSlice"},
		{&t.strStartsWith, prim, "StringPrototypeStartsWith"},
		{&t.webAssembly, global, "WebAssembly"},
		{&t.compileForCJS, contextify, "compileFunctionForCJSLoader"},
		{&t.builtinModule, mods["internal/bootstrap/realm"], "BuiltinModule"},
		{&t.readFileSync, mods["fs"], "readFileSync"},
		{&t.dirname, mods["path"], "dirname"},
		{&t.extname, mods["path"], "extname"},
		{&t.assertBufferSource, helpers, "assertBufferSource"},
		{&t.loadBuiltinModule, helpers, "loadBuiltinModule"},
		{&t.stringify, helpers, "stringify"},
		{&t.stripBOM, helpers, "stripBOM"},
		{&t.urlToFilename, helpers, "urlToFilename"},
		{&t.stripTypeScript, mods["internal/modules/typescript"], "stripTypeScriptModuleTypes"},
		{&t.kIsCachedByESMLoader, cjs, "kIsCachedByESMLoader"},
		{&t.cjsModule, cjs, "Module"},
		{&t.wrapModuleLoad, cjs, "wrapModuleLoad"},
		{&t.kModuleSource, cjs, "kModuleSource"},
		{&t.kModuleExport, cjs, "kModuleExport"},
		{&t.kModuleExportNames, cjs, "kModuleExportNames"},
		{&t.findLongestRegisteredExtension, cjs, "findLongestRegisteredExtension"},
		{&t.resolveForCJSWithHooks, cjs, "resolveForCJSWithHooks"},
		{&t.loadSourceForCJSWithHooks, cjs, "loadSourceForCJSWithHooks"},
		{&t.fileURLToPath, mods["internal/url"], "fileURLToPath"},
		{&t.pathToURL, mods["internal/url"], "pathToFileURL"},
		{&t.urlCtor, mods["internal/url"], "URL"},
		{&t.emitExperimentalWarning, util, "emitExperimentalWarning"},
		{&t.kEmptyObject, util, "kEmptyObject"},
		{&t.setOwnProperty, util, "setOwnProperty"},
		{&t.isWindows, util, "isWindows"},
		{&t.errInvalidReturnPropertyValue, codes, "ERR_INVALID_RETURN_PROPERTY_VALUE"},
		{&t.errUnknownBuiltinModule, codes, "ERR_UNKNOWN_BUILTIN_MODULE"},
		{&t.maybeCacheSourceMap, mods["internal/source_map/source_map_cache"], "maybeCacheSourceMap"},
		{&t.moduleWrap, binding, "ModuleWrap"},
	} {
		if *p.dst, err = p.from.Get(p.name); err != nil {
			return err
		}
	}
	safeMap, err := prim.Get("SafeMap")
	if err != nil {
		return err
	}
	if t.translators, err = r.Construct(safeMap, js.Value{}); err != nil {
		return err
	}
	if t.cjsCache, err = r.Construct(safeMap, js.Value{}); err != nil {
		return err
	}
	for _, tp := range []struct {
		dst    **js.FunctionTemplate
		name   string
		length int
		ctor   bool
		fn     js.Func
	}{
		{&t.cjsEval, "", 0, false, t.cjsEvaluate},
		{&t.cjsNoSourceEval, "evaluationCallback", 0, false, t.cjsNoSourceEvaluate},
		{&t.jsonCachedEval, "", 0, false, t.jsonCachedEvaluate},
		{&t.jsonEval, "", 0, false, t.jsonEvaluate},
		{&t.wasmEval, "", 1, false, t.wasmEvaluate},
		{&t.requireT, "require", 1, true, t.require},
		{&t.resolveT, "resolve", 1, true, t.resolve},
	} {
		if tp.ctor {
			*tp.dst, err = r.NewConstructorTemplate(tp.name, tp.length, tp.fn)
		} else {
			*tp.dst, err = r.NewFunctionTemplate(tp.name, tp.length, tp.fn)
		}
		if err != nil {
			return err
		}
	}
	if t.importModule, err = r.NewScopedMethod("", 1, func(c js.FunctionCall) (out js.Value, err error) {
		err = t.f.in("", 506, 25, func() error {
			out, err = goutil.Destructure(r, c.Argument(0), "module", "")
			return err
		})
		return out, err
	}); err != nil {
		return err
	}
	if t.exportName, err = r.NewScopedMethod("", 1, func(c js.FunctionCall) (out js.Value, err error) {
		err = t.f.in("", 509, 23, func() error {
			out, err = goutil.Destructure(r, c.Argument(0), "name", "")
			return err
		})
		return out, err
	}); err != nil {
		return err
	}
	if t.wasmFn, err = goutil.AsyncFunction(r, "", 2, t.wasmStrategy); err != nil {
		return err
	}
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		arrow  bool
		fn     js.Func
	}{
		{&t.moduleFn, "moduleStrategy", 3, false, t.moduleStrategy},
		{&t.requireCJSFn, "requireCommonJS", 3, false, t.requireCommonJS},
		{&t.requireCJSArrow, "", 3, true, t.requireCommonJSArrow},
		{&t.requireCJSTSArrow, "", 3, true, t.requireCommonJSTypeScript},
		{&t.commonjsFn, "commonjsStrategy", 3, false, t.commonjsStrategy},
		{&t.builtinFn, "builtinStrategy", 1, false, t.builtinStrategy},
		{&t.jsonFn, "jsonStrategy", 2, false, t.jsonStrategy},
		{&t.addonFn, "translateAddon", 3, false, t.translateAddon},
		{&t.cjsTSFn, "", 2, false, t.commonjsTypeScript},
		{&t.moduleTSFn, "", 2, false, t.moduleTypeScript},
	} {
		if f.arrow {
			*f.dst, err = r.NewScopedMethod(f.name, f.length, f.fn)
		} else {
			*f.dst, err = goutil.ScopedFunction(r, f.name, f.length, f.fn)
		}
		if err != nil {
			return err
		}
	}
	for _, e := range []struct {
		format string
		fn     js.Value
	}{
		{"module", t.moduleFn},
		{"commonjs-sync", t.requireCJSFn},
		{"require-commonjs", t.requireCJSArrow},
		{"require-commonjs-typescript", t.requireCJSTSArrow},
		{"commonjs", t.commonjsFn},
		{"builtin", t.builtinFn},
		{"json", t.jsonFn},
		{"wasm", t.wasmFn},
		{"addon", t.addonFn},
		{"commonjs-typescript", t.cjsTSFn},
		{"module-typescript", t.moduleTSFn},
	} {
		if err := t.translators.MapSet(t.m.str(e.format), e.fn); err != nil {
			return err
		}
	}
	return nil
}

// call is f(...args) on this, or V8's TypeError naming f by src when it is no function.
func (t *esmTranslators) call(f js.Value, src string, this js.Value, args ...js.Value) (js.Value, error) {
	if !f.IsFunction() {
		return js.Value{}, t.m.r.ThrowTypeError("%s is not a function", src)
	}
	return t.m.r.Call(f, this, args...)
}

// invoke is o[key](...args), src naming o[key].
func (t *esmTranslators) invoke(o js.Value, key, src string, args ...js.Value) (js.Value, error) {
	f, err := goutil.Get(t.m.r, o, t.m.str(key))
	if err != nil {
		return js.Value{}, err
	}
	return t.call(f, src, o, args...)
}

// log is debug(`${prefix}${v}${suffix}`, ...extra): the message is made whether debug logs or not,
// as the template literal is.
func (t *esmTranslators) log(prefix string, v js.Value, suffix string, extra ...js.Value) error {
	s, err := v.ToString()
	if err != nil {
		return err
	}
	if !t.debug.On() {
		return nil
	}
	return t.debug.Log(append([]js.Value{t.m.str(prefix + s + suffix)}, extra...)...)
}

// startsWith is StringPrototypeStartsWith(s, prefix).
func (t *esmTranslators) startsWith(s js.Value, prefix string) (bool, error) {
	v, err := t.m.r.Call(t.strStartsWith, js.Value{}, s, t.m.str(prefix))
	return v.ToBoolean(), err
}

// data is an object carrying fields in its internal fields, for a FunctionTemplate's function.
func (t *esmTranslators) data(fields ...js.Value) (js.Value, error) {
	d, err := t.m.r.NewObjectWithPrototype(t.m.null)
	if err != nil {
		return js.Value{}, err
	}
	if err := d.SetInternalFieldCount(len(fields)); err != nil {
		return js.Value{}, err
	}
	for i, v := range fields {
		if err := d.SetInternalField(i, v); err != nil {
			return js.Value{}, err
		}
	}
	return d, nil
}

// fields are the n internal fields of a FunctionTemplate function's data.
func fields(d js.Value, n int) ([]js.Value, error) {
	out := make([]js.Value, n)
	for i := range out {
		v, err := d.GetInternalField(i)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// cache is CJSModule._cache[key], its _cache read at line:col and its key at kline:kcol of fn.
func (t *esmTranslators) cache(fn string, line, col, kline, kcol int, key js.Value) (js.Value, error) {
	t.f.at(fn, line, col)
	cache, err := t.cjsModule.Get("_cache")
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, kline, kcol)
	return goutil.Get(t.m.r, cache, key)
}

// getSource is getSource(url): esm/load's getSourceSync, read the first time.
func (t *esmTranslators) getSource(url js.Value) (out js.Value, err error) {
	const fn = "getSource"
	r := t.m.r
	err = t.f.in(fn, 68, 21, func() error {
		if t.getSourceSync.IsNullish() {
			load, err := builtin.Require(r, "internal/modules/esm/load")
			if err != nil {
				return err
			}
			g, err := load.Get("getSourceSync")
			if err != nil {
				return err
			}
			t.getSourceSync = g.Keep()
		}
		t.f.at(fn, 69, 10)
		out, err = t.call(t.getSourceSync, "getSourceSync", js.Value{}, url)
		return err
	})
	return out, err
}

// initCJSParseSync reads the CommonJS lexer's parse the first time.
func (t *esmTranslators) initCJSParseSync() error {
	if !t.cjsParse.IsUndefined() {
		return nil
	}
	return t.f.in("initCJSParseSync", 81, 16, func() error {
		lexer, err := builtin.Require(t.m.r, "internal/deps/cjs-module-lexer/lexer")
		if err != nil {
			return err
		}
		parse, err := lexer.Get("parse")
		if err != nil {
			return err
		}
		t.cjsParse = parse.Keep()
		return nil
	})
}

// errPath is errPath(url): a file: URL's path, or url.
func (t *esmTranslators) errPath(url js.Value) (out js.Value, err error) {
	const fn = "errPath"
	r := t.m.r
	err = t.f.in(fn, 93, 18, func() error {
		parsed, err := r.Construct(t.urlCtor, js.Value{}, url)
		if err != nil {
			return err
		}
		protocol, err := parsed.Get("protocol")
		if err != nil {
			return err
		}
		if !is(protocol, "file:") {
			out = url
			return nil
		}
		t.f.at(fn, 95, 12)
		out, err = r.Call(t.fileURLToPath, js.Value{}, parsed)
		return err
	})
	return out, err
}

// withPath is a catch's err.message = errPath(url) + ': ' + err.message; throw err, errPath called
// at line:col of fn and the message stored at line:scol.
func (t *esmTranslators) withPath(fn string, line, col, scol int, url, e js.Value) error {
	r := t.m.r
	t.f.at(fn, line, col)
	p, err := t.errPath(url)
	if err != nil {
		return err
	}
	head, err := goutil.Add(r, p, t.m.str(": "))
	if err != nil {
		return err
	}
	msg, err := goutil.Get(r, e, t.m.str("message"))
	if err != nil {
		return err
	}
	full, err := goutil.Add(r, head, msg)
	if err != nil {
		return err
	}
	t.f.at(fn, line, scol)
	if err := goutil.Set(r, e, t.m.str("message"), full); err != nil {
		return err
	}
	return r.Throw(e)
}

// moduleStrategy is the module translator: a source text module of the source.
func (t *esmTranslators) moduleStrategy(c js.FunctionCall) (out js.Value, err error) {
	const fn = "moduleStrategy"
	r := t.m.r
	url, source := c.Argument(0), c.Argument(1)
	err = t.f.method(fn, 102, 3, c.This, t.moduleFn, func() error {
		if _, err := r.Call(t.assertBufferSource, js.Value{}, source, r.Bool(true), t.m.str("load")); err != nil {
			return err
		}
		t.f.at(fn, 103, 12)
		src, err := r.Call(t.stringify, js.Value{}, source)
		if err != nil {
			return err
		}
		t.f.at(fn, 104, 3)
		if err := t.log("Translating StandardModule ", url, ""); err != nil {
			return err
		}
		t.f.at(fn, 105, 39)
		utils, err := builtin.Require(r, "internal/modules/esm/utils")
		if err != nil {
			return err
		}
		compile, err := utils.Get("compileSourceTextModule")
		if err != nil {
			return err
		}
		t.f.at(fn, 106, 18)
		out, err = t.call(compile, "compileSourceTextModule", js.Value{}, url, src, c.This)
		return err
	})
	return out, err
}

// loadCJS runs the loadCJS of kind on a CommonJS module, as its evaluation callback calls it.
func (t *esmTranslators) loadCJS(kind int, module, source, url, filename, isMain js.Value) error {
	switch kind {
	case loadCJSCached:
		return t.f.in("", 281, 5, func() error { return t.loadCached("", 281, module, filename, t.m.null, isMain) })
	case loadCJSNull:
		return t.f.in("cjsLoader", 314, 5, func() error {
			return t.loadCached("cjsLoader", 314, module, filename, js.Value{}, isMain)
		})
	}
	return t.loadCJSModule(module, source, url, filename, isMain)
}

// loadCached is the arrows' assert(module === CJSModule._cache[filename]) at line and
// wrapModuleLoad(filename, parent, isMain) on the next.
func (t *esmTranslators) loadCached(fn string, line int, module, filename, parent, isMain js.Value) error {
	r := t.m.r
	cached, err := t.cache(fn, line, 33, line, 39, filename)
	if err != nil {
		return err
	}
	t.f.at(fn, line, 5)
	if _, err := r.Call(t.assert, js.Value{}, r.Bool(module.StrictEquals(cached))); err != nil {
		return err
	}
	t.f.at(fn, line+1, 5)
	_, err = r.Call(t.wrapModuleLoad, js.Value{}, filename, parent, isMain)
	return err
}

// loadCJSModule compiles a CommonJS module's source and runs it with a require of its own, which
// asks the cascaded loader for the jobs of what it requires.
func (t *esmTranslators) loadCJSModule(module, source, url, filename, isMain js.Value) error {
	const fn = "loadCJSModule"
	r := t.m.r
	return t.f.in(fn, 122, 25, func() error {
		res, err := r.Call(t.compileForCJS, js.Value{}, source, filename, r.Bool(false), r.Bool(false))
		if err != nil {
			return err
		}
		compiled, err := goutil.Destructure(r, res, "function", "compileResult")
		if err != nil {
			return err
		}
		sourceMapURL, err := res.Get("sourceMapURL")
		if err != nil {
			return err
		}
		if sourceMapURL.ToBoolean() {
			t.f.at(fn, 127, 5)
			if _, err := r.Call(t.maybeCacheSourceMap, js.Value{}, url, source, module, r.Bool(false), js.Value{},
				sourceMapURL); err != nil {
				return err
			}
		}
		t.f.at(fn, 130, 26)
		esmLoader, err := builtin.Require(r, "internal/modules/esm/loader")
		if err != nil {
			return err
		}
		get, err := goutil.Get(r, esmLoader, t.m.str("getOrInitializeCascadedLoader"))
		if err != nil {
			return err
		}
		t.f.at(fn, 130, 65)
		loader, err := t.call(get, "require(...).getOrInitializeCascadedLoader", esmLoader)
		if err != nil {
			return err
		}
		t.f.at(fn, 131, 11)
		dir, err := r.Call(t.dirname, js.Value{}, filename)
		if err != nil {
			return err
		}
		requireFn, err := t.fnWithSelf(t.requireT, module, url, loader)
		if err != nil {
			return err
		}
		resolveFn, err := t.fnWithSelf(t.resolveT, module, url, loader)
		if err != nil {
			return err
		}
		t.f.at(fn, 153, 3)
		if _, err := r.Call(t.setOwnProperty, js.Value{}, requireFn, t.m.str("resolve"), resolveFn); err != nil {
			return err
		}
		main, err := t.process.Get("mainModule")
		if err != nil {
			return err
		}
		t.f.at(fn, 163, 3)
		if _, err := r.Call(t.setOwnProperty, js.Value{}, requireFn, t.m.str("main"), main); err != nil {
			return err
		}
		this, err := module.Get("exports")
		if err != nil {
			return err
		}
		exports, err := module.Get("exports")
		if err != nil {
			return err
		}
		args, err := r.NewArray(exports, requireFn, module, filename, dir)
		if err != nil {
			return err
		}
		t.f.at(fn, 165, 3)
		if _, err := r.Call(t.reflectApply, js.Value{}, compiled, this, args); err != nil {
			return err
		}
		t.f.at(fn, 167, 3)
		_, err = r.Call(t.setOwnProperty, js.Value{}, module, t.m.str("loaded"), r.Bool(true))
		return err
	})
}

// fnWithSelf is a function of tp whose data holds module, url and the cascaded loader, and itself.
func (t *esmTranslators) fnWithSelf(tp *js.FunctionTemplate, module, url, loader js.Value) (js.Value, error) {
	d, err := t.data(module, url, loader, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	f, err := tp.New(d)
	if err != nil {
		return js.Value{}, err
	}
	return f, d.SetInternalField(rqSelf, f)
}

// toURL is `${pathToFileURL(path)}`, called at line:col of fn.
func (t *esmTranslators) toURL(fn string, line, col int, path js.Value) (js.Value, error) {
	t.f.at(fn, line, col)
	u, err := t.m.r.Call(t.pathToURL, js.Value{}, path)
	if err != nil {
		return js.Value{}, err
	}
	s, err := u.ToString()
	if err != nil {
		return js.Value{}, err
	}
	return t.m.str(s), nil
}

// require is the require loadCJSModule gives a module: what it requires is a job of the cascaded
// loader, run synchronously; an addon goes to the CommonJS loader.
func (t *esmTranslators) require(c js.FunctionCall) (out js.Value, err error) {
	const fn = "require"
	r := t.m.r
	d, err := fields(c.Data, rqFields)
	if err != nil {
		return js.Value{}, err
	}
	module, url, loader := d[rqModule], d[rqURL], d[rqLoader]
	specifier := c.Argument(0)
	err = t.f.method(fn, 135, 10, c.This, d[rqSelf], func() error {
		attrs := t.kEmptyObject
		node, err := t.startsWith(specifier, "node:")
		if err != nil {
			return err
		}
		if !node {
			t.f.at(fn, 135, 74)
			id, err := t.invoke(t.builtinModule, "normalizeRequirableId", "BuiltinModule.normalizeRequirableId", specifier)
			if err != nil {
				return err
			}
			if !id.ToBoolean() {
				t.f.at(fn, 137, 30)
				path, err := t.invoke(t.cjsModule, "_resolveFilename", "CJSModule._resolveFilename", specifier, module)
				if err != nil {
					return err
				}
				t.f.at(fn, 138, 15)
				ext, err := r.Call(t.extname, js.Value{}, path)
				if err != nil {
					return err
				}
				switch {
				case is(ext, ".json"):
					if attrs, err = t.m.object(t.m.null, "type", t.m.str("json")); err != nil {
						return err
					}
				case is(ext, ".node"):
					t.f.at(fn, 143, 18)
					out, err = r.Call(t.wrapModuleLoad, js.Value{}, specifier, module)
					return err
				}
				if specifier, err = t.toURL(fn, 147, 22, path); err != nil {
					return err
				}
			}
		}
		t.f.at(fn, 149, 32)
		job, err := t.invoke(loader, "getModuleJobForRequireInImportedCJS",
			"cascadedLoader.getModuleJobForRequireInImportedCJS", specifier, url, attrs)
		if err != nil {
			return err
		}
		t.f.at(fn, 150, 9)
		if _, err := t.invoke(job, "runSync", "job.runSync"); err != nil {
			return err
		}
		get, err := t.cjsCache.Get("get")
		if err != nil {
			return err
		}
		jobURL, err := goutil.Get(r, job, t.m.str("url"))
		if err != nil {
			return err
		}
		t.f.at(fn, 151, 21)
		cached, err := t.call(get, "cjsCache.get", t.cjsCache, jobURL)
		if err != nil {
			return err
		}
		t.f.at(fn, 151, 34)
		out, err = goutil.Get(r, cached, t.m.str("exports"))
		return err
	})
	return out, err
}

// resolve is that require's resolve: the file the cascaded loader resolves the specifier to.
func (t *esmTranslators) resolve(c js.FunctionCall) (out js.Value, err error) {
	const fn = "resolve"
	r := t.m.r
	d, err := fields(c.Data, rqFields)
	if err != nil {
		return js.Value{}, err
	}
	module, url, loader := d[rqModule], d[rqURL], d[rqLoader]
	specifier := c.Argument(0)
	err = t.f.method(fn, 154, 10, c.This, d[rqSelf], func() error {
		node, err := t.startsWith(specifier, "node:")
		if err != nil {
			return err
		}
		if !node {
			t.f.at(fn, 155, 30)
			path, err := t.invoke(t.cjsModule, "_resolveFilename", "CJSModule._resolveFilename", specifier, module)
			if err != nil {
				return err
			}
			if !specifier.StrictEquals(path) {
				if specifier, err = t.toURL(fn, 157, 24, path); err != nil {
					return err
				}
			}
		}
		t.f.at(fn, 160, 49)
		res, err := t.invoke(loader, "resolveSync", "cascadedLoader.resolveSync", specifier, url, t.kEmptyObject)
		if err != nil {
			return err
		}
		resolved, err := goutil.Destructure(r, res, "url", "cascadedLoader.resolveSync(...)")
		if err != nil {
			return err
		}
		t.f.at(fn, 161, 12)
		out, err = r.Call(t.urlToFilename, js.Value{}, resolved)
		return err
	})
	return out, err
}

// createCJSModuleWrap is the ModuleWrap of a CommonJS module: its exports the names its source is
// seen to export, plus default and module.exports, set from module.exports once loadCJS loads it.
func (t *esmTranslators) createCJSModuleWrap(url, source, isMain js.Value, format string, load int) (out js.Value, err error) {
	const fn = "createCJSModuleWrap"
	r := t.m.r
	err = t.f.in(fn, 182, 3, func() error {
		if err := t.log("Translating CJSModule ", url, ""); err != nil {
			return err
		}
		t.f.at(fn, 184, 20)
		filename, err := r.Call(t.urlToFilename, js.Value{}, url)
		if err != nil {
			return err
		}
		if source.IsNullish() {
			t.f.at(fn, 186, 42)
			u, err := r.Construct(t.urlCtor, js.Value{}, url)
			if err != nil {
				return err
			}
			t.f.at(fn, 186, 32)
			got, err := t.getSource(u)
			if err != nil {
				return err
			}
			t.f.at(fn, 186, 56)
			if source, err = goutil.Get(r, got, t.m.str("source")); err != nil {
				return err
			}
		}
		t.f.at(fn, 186, 12)
		if source, err = r.Call(t.stringify, js.Value{}, source); err != nil {
			return err
		}
		t.f.at(fn, 188, 35)
		module, exportNames, err := t.preparse(filename, source, t.m.str(format))
		if err != nil {
			return err
		}
		t.f.at(fn, 189, 12)
		if _, err := t.invoke(t.cjsCache, "set", "cjsCache.set", url, module); err != nil {
			return err
		}
		t.f.at(fn, 191, 25)
		names, err := r.Iterate(exportNames)
		if err != nil {
			return err
		}
		wrapperNames, err := r.NewArray(names...)
		if err != nil {
			return err
		}
		for i, name := range []string{"default", "module.exports"} {
			t.f.at(fn, 192+3*i, 20)
			has, err := t.invoke(exportNames, "has", "exportNames.has", t.m.str(name))
			if err != nil {
				return err
			}
			if !has.ToBoolean() {
				t.f.at(fn, 193+3*i, 5)
				if _, err := r.Call(t.arrayPush, js.Value{}, wrapperNames, t.m.str(name)); err != nil {
					return err
				}
			}
		}
		if isMain.ToBoolean() {
			t.f.at(fn, 200, 5)
			if _, err := r.Call(t.setOwnProperty, js.Value{}, t.process, t.m.str("mainModule"), module); err != nil {
				return err
			}
		}
		d, err := t.data(module, source, url, filename, isMain, exportNames, r.Number(float64(load)))
		if err != nil {
			return err
		}
		cb, err := t.cjsEval.New(d)
		if err != nil {
			return err
		}
		t.f.at(fn, 203, 10)
		out, err = r.Construct(t.moduleWrap, js.Value{}, url, js.Value{}, wrapperNames, cb, module)
		return err
	})
	return out, err
}

// exportsOf is the evaluation callbacks' exports: module[kModuleExport], taken, or module.exports.
func (t *esmTranslators) exportsOf(module js.Value) (js.Value, error) {
	r := t.m.r
	v, err := module.GetKey(t.kModuleExport)
	if err != nil {
		return js.Value{}, err
	}
	if v.IsUndefined() {
		return goutil.Destructure(r, module, "exports", "module")
	}
	if v, err = module.GetKey(t.kModuleExport); err != nil {
		return js.Value{}, err
	}
	return v, goutil.Set(r, module, t.kModuleExport, js.Value{})
}

// setExports is this.setExport(name, exports) for default and module.exports, at line:col and the
// next line.
func (t *esmTranslators) setExports(fn string, line, col int, this, exports js.Value) error {
	for i, name := range []string{"default", "module.exports"} {
		t.f.at(fn, line+i, col)
		if _, err := t.invoke(this, "setExport", "this.setExport", t.m.str(name), exports); err != nil {
			return err
		}
	}
	return nil
}

// cjsEvaluate is createCJSModuleWrap's evaluation callback: the module loaded unless it is, and its
// exports set on the wrap, this.
func (t *esmTranslators) cjsEvaluate(c js.FunctionCall) (js.Value, error) {
	const fn = ""
	r := t.m.r
	d, err := fields(c.Data, ceFields)
	if err != nil {
		return js.Value{}, err
	}
	module, this := d[ceModule], c.This
	return js.Value{}, t.f.method(fn, 204, 5, this, js.Value{}, func() error {
		if err := t.log("Loading CJSModule ", d[ceURL], ""); err != nil {
			return err
		}
		loaded, err := module.Get("loaded")
		if err != nil {
			return err
		}
		if !loaded.ToBoolean() {
			kind, err := d[ceLoad].ToNumber()
			if err != nil {
				return err
			}
			t.f.at(fn, 207, 7)
			if err := t.loadCJS(int(kind), module, d[ceSource], d[ceURL], d[ceFilename],
				r.Bool(d[ceIsMain].ToBoolean())); err != nil {
				return err
			}
		}
		exports, err := t.exportsOf(module)
		if err != nil {
			return err
		}
		t.f.at(fn, 217, 30)
		if err := r.ForOf(d[ceExportNames], func(name js.Value) error {
			if is(name, "default") || is(name, "module.exports") {
				return nil
			}
			t.f.at(fn, 219, 12)
			own, err := r.Call(t.hasOwn, js.Value{}, exports, name)
			if err != nil {
				return err
			}
			if !own.ToBoolean() {
				return nil
			}
			value, err := goutil.Get(r, exports, name)
			if err != nil {
				if _, ok := goutil.Thrown(err); !ok {
					return err
				}
				value = js.Value{}
			}
			t.f.at(fn, 229, 12)
			_, err = t.invoke(this, "setExport", "this.setExport", name, value)
			return err
		}); err != nil {
			return err
		}
		return t.setExports(fn, 231, 10, this, exports)
	})
}

// createCJSNoSourceModuleWrap is the ModuleWrap of a CommonJS module with no source, an addon's,
// whose exports are default and module.exports alone.
func (t *esmTranslators) createCJSNoSourceModuleWrap(url, isMain js.Value) (out js.Value, err error) {
	const fn = "createCJSNoSourceModuleWrap"
	r := t.m.r
	err = t.f.in(fn, 243, 3, func() error {
		if err := t.log("Translating CJSModule without source ", url, ""); err != nil {
			return err
		}
		t.f.at(fn, 245, 20)
		filename, err := r.Call(t.urlToFilename, js.Value{}, url)
		if err != nil {
			return err
		}
		t.f.at(fn, 247, 18)
		module, err := t.emplace(filename)
		if err != nil {
			return err
		}
		t.f.at(fn, 248, 12)
		if _, err := t.invoke(t.cjsCache, "set", "cjsCache.set", url, module); err != nil {
			return err
		}
		if isMain.ToBoolean() {
			t.f.at(fn, 251, 5)
			if _, err := r.Call(t.setOwnProperty, js.Value{}, t.process, t.m.str("mainModule"), module); err != nil {
				return err
			}
		}
		names, err := r.NewArray(t.m.str("default"), t.m.str("module.exports"))
		if err != nil {
			return err
		}
		d, err := t.data(module, url, filename, isMain)
		if err != nil {
			return err
		}
		cb, err := t.cjsNoSourceEval.New(d)
		if err != nil {
			return err
		}
		t.f.at(fn, 256, 10)
		out, err = r.Construct(t.moduleWrap, js.Value{}, url, js.Value{}, names, cb, module)
		return err
	})
	return out, err
}

// cjsNoSourceEvaluate is createCJSNoSourceModuleWrap's evaluationCallback.
func (t *esmTranslators) cjsNoSourceEvaluate(c js.FunctionCall) (js.Value, error) {
	const fn = "evaluationCallback"
	r := t.m.r
	d, err := fields(c.Data, 4)
	if err != nil {
		return js.Value{}, err
	}
	module, url, filename, isMain := d[0], d[1], d[2], d[3]
	return js.Value{}, t.f.method(fn, 257, 5, c.This, js.Value{}, func() error {
		if err := t.log("Loading CJSModule ", url, ""); err != nil {
			return err
		}
		loaded, err := module.Get("loaded")
		if err != nil {
			return err
		}
		if !loaded.ToBoolean() {
			t.f.at(fn, 260, 7)
			if _, err := r.Call(t.wrapModuleLoad, js.Value{}, filename, t.m.null, isMain); err != nil {
				return err
			}
		}
		exports, err := t.exportsOf(module)
		if err != nil {
			return err
		}
		return t.setExports(fn, 272, 10, c.This, exports)
	})
}

// requireCommonJS is the commonjs-sync translator: the module the CommonJS cache holds, loaded by
// CJSModule.
func (t *esmTranslators) requireCommonJS(c js.FunctionCall) (out js.Value, err error) {
	const fn = "requireCommonJS"
	err = t.f.method(fn, 278, 3, c.This, t.requireCJSFn, func() error {
		if err := t.initCJSParseSync(); err != nil {
			return err
		}
		t.f.at(fn, 280, 10)
		out, err = t.createCJSModuleWrap(c.Argument(0), c.Argument(1), c.Argument(2), "commonjs", loadCJSCached)
		return err
	})
	return out, err
}

// requireCommonJSArrow is the require-commonjs translator, for a CommonJS module that require()
// reaches through the ESM loader.
func (t *esmTranslators) requireCommonJSArrow(c js.FunctionCall) (out js.Value, err error) {
	const fn = ""
	r := t.m.r
	err = t.f.method(fn, 289, 3, c.This, t.requireCJSArrow, func() error {
		if err := t.initCJSParseSync(); err != nil {
			return err
		}
		t.f.at(fn, 290, 3)
		if _, err := r.Call(t.assert, js.Value{}, t.cjsParse); err != nil {
			return err
		}
		t.f.at(fn, 292, 10)
		out, err = t.createCJSModuleWrap(c.Argument(0), c.Argument(1), c.Argument(2), "commonjs", loadCJSModule)
		return err
	})
	return out, err
}

// stripped is stripTypeScriptModuleTypes(stringify(source), url), stringify called at line:col of
// fn and the stripping at line:scol.
func (t *esmTranslators) stripped(fn string, line, col, scol int, source, url js.Value) (js.Value, error) {
	r := t.m.r
	t.f.at(fn, line, col)
	s, err := r.Call(t.stringify, js.Value{}, source)
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, line, scol)
	return r.Call(t.stripTypeScript, js.Value{}, s, url)
}

// requireCommonJSTypeScript is the require-commonjs-typescript translator.
func (t *esmTranslators) requireCommonJSTypeScript(c js.FunctionCall) (out js.Value, err error) {
	const fn = ""
	r := t.m.r
	url := c.Argument(0)
	err = t.f.method(fn, 298, 3, c.This, t.requireCJSTSArrow, func() error {
		if _, err := r.Call(t.assert, js.Value{}, t.cjsParse); err != nil {
			return err
		}
		code, err := t.stripped(fn, 299, 43, 16, c.Argument(1), url)
		if err != nil {
			return err
		}
		t.f.at(fn, 300, 10)
		out, err = t.createCJSModuleWrap(url, code, c.Argument(2), "commonjs-typescript", loadCJSModule)
		return err
	})
	return out, err
}

// commonjsStrategy is the commonjs translator, for a CommonJS module that import reaches: with no
// source from the load hook, the CommonJS loader loads it, whose exports are still seen in its file.
func (t *esmTranslators) commonjsStrategy(c js.FunctionCall) (out js.Value, err error) {
	const fn = "commonjsStrategy"
	r := t.m.r
	url, source := c.Argument(0), c.Argument(1)
	err = t.f.method(fn, 307, 5, c.This, t.commonjsFn, func() error {
		if !t.cjsParse.ToBoolean() {
			if err := t.initCJSParseSync(); err != nil {
				return err
			}
		}
		load := loadCJSModule
		if source.IsNullish() {
			load = loadCJSNull
			t.f.at(fn, 320, 29)
			u, err := r.Construct(t.urlCtor, js.Value{}, url)
			if err == nil {
				t.f.at(fn, 320, 16)
				var s js.Value
				if s, err = r.Call(t.readFileSync, js.Value{}, u, t.m.str("utf8")); err == nil {
					source = s
				}
			}
			if err != nil {
				if _, ok := goutil.Thrown(err); !ok {
					return err
				}
			}
		}
		t.f.at(fn, 324, 10)
		out, err = t.createCJSModuleWrap(url, source, c.Argument(2), "commonjs", load)
		return err
	})
	return out, err
}

// emplace is cjsEmplaceModuleCacheEntry(filename): the CommonJS cache's module for filename, made
// and cached when there is none.
func (t *esmTranslators) emplace(filename js.Value) (out js.Value, err error) {
	const fn = "cjsEmplaceModuleCacheEntry"
	r := t.m.r
	err = t.f.in(fn, 334, 26, func() error {
		cached, err := t.cache(fn, 334, 26, 334, 32, filename)
		if err != nil {
			return err
		}
		if cached.ToBoolean() {
			out = cached
			return nil
		}
		t.f.at(fn, 339, 12)
		m, err := r.Construct(t.cjsModule, js.Value{}, filename)
		if err != nil {
			return err
		}
		t.f.at(fn, 340, 10)
		if err := goutil.Set(r, m, t.m.str("filename"), filename); err != nil {
			return err
		}
		paths, err := goutil.Get(r, t.cjsModule, t.m.str("_nodeModulePaths"))
		if err != nil {
			return err
		}
		t.f.at(fn, 341, 52)
		path, err := goutil.Get(r, m, t.m.str("path"))
		if err != nil {
			return err
		}
		t.f.at(fn, 341, 28)
		if paths, err = t.call(paths, "CJSModule._nodeModulePaths", t.cjsModule, path); err != nil {
			return err
		}
		t.f.at(fn, 341, 10)
		if err := goutil.Set(r, m, t.m.str("paths"), paths); err != nil {
			return err
		}
		t.f.at(fn, 342, 9)
		if err := goutil.Set(r, m, t.kIsCachedByESMLoader, r.Bool(true)); err != nil {
			return err
		}
		t.f.at(fn, 343, 13)
		cache, err := t.cjsModule.Get("_cache")
		if err != nil {
			return err
		}
		t.f.at(fn, 343, 19)
		if err := goutil.Set(r, cache, filename, m); err != nil {
			return err
		}
		out = m
		return nil
	})
	return out, err
}

// preparse is cjsPreparseModuleExports(filename, source, format): the cache's module for filename
// and the names its source, and those of the CommonJS modules it re-exports, are seen to export.
func (t *esmTranslators) preparse(filename, source, format js.Value) (module, names js.Value, err error) {
	const fn = "cjsPreparseModuleExports"
	r := t.m.r
	err = t.f.in(fn, 355, 18, func() error {
		var err error
		if module, err = t.emplace(filename); err != nil {
			return err
		}
		t.f.at(fn, 356, 13)
		if names, err = module.GetKey(t.kModuleExportNames); err != nil {
			return err
		}
		if !names.IsUndefined() {
			t.f.at(fn, 357, 41)
			names, err = module.GetKey(t.kModuleExportNames)
			return err
		}
		if source.IsUndefined() {
			t.f.at(fn, 361, 19)
			res, err := r.Call(t.loadSourceForCJSWithHooks, js.Value{}, module, filename, format)
			if err != nil {
				return err
			}
			if source, err = goutil.Destructure(r, res, "source", "loadSourceForCJSWithHooks(...)"); err != nil {
				return err
			}
		}
		t.f.at(fn, 363, 9)
		if err := goutil.Set(r, module, t.kModuleSource, source); err != nil {
			return err
		}
		t.f.at(fn, 365, 3)
		if err := t.log("Preparsing exports of ", filename, ""); err != nil {
			return err
		}
		exports, reexports, err := t.parse(source)
		if err != nil {
			return err
		}
		t.f.at(fn, 374, 35)
		it, err := r.Construct(t.safeArrayIterator, js.Value{}, exports)
		if err != nil {
			return err
		}
		t.f.at(fn, 374, 23)
		if names, err = r.Construct(t.safeSet, js.Value{}, it); err != nil {
			return err
		}
		t.f.at(fn, 377, 9)
		if err := goutil.Set(r, module, t.kModuleExportNames, names); err != nil {
			return err
		}
		t.f.at(fn, 381, 17)
		n, err := goutil.Get(r, reexports, t.m.str("length"))
		if err != nil {
			return err
		}
		if !n.ToBoolean() {
			return nil
		}
		if err := t.defaultPaths(module, filename); err != nil {
			return err
		}
		for i := 0; ; i++ {
			t.f.at(fn, 385, 35)
			more, err := less(i, reexports)
			if err != nil {
				return err
			}
			if !more {
				return nil
			}
			if err := t.reexport(module, names, filename, reexports, i); err != nil {
				return err
			}
		}
	})
	return module, names, err
}

// parse is preparse's try of cjsParse on the source, or an empty one: the exports and re-exports the lexer
// finds, or none when it throws.
func (t *esmTranslators) parse(source js.Value) (exports, reexports js.Value, err error) {
	r := t.m.r
	arg := source
	if !source.ToBoolean() {
		arg = t.m.str("")
	}
	t.f.at("cjsPreparseModuleExports", 368, 31)
	res, err := t.call(t.cjsParse, "cjsParse", js.Value{}, arg)
	if err == nil {
		if exports, err = goutil.Destructure(r, res, "exports", "cjsParse(...)"); err == nil {
			reexports, err = res.Get("reexports")
		}
	}
	if err == nil {
		return exports, reexports, nil
	}
	if _, ok := goutil.Thrown(err); !ok {
		return js.Value{}, js.Value{}, err
	}
	if exports, err = r.NewArray(); err != nil {
		return js.Value{}, js.Value{}, err
	}
	reexports, err = r.NewArray()
	return exports, reexports, err
}

// defaultPaths is module.filename ??= filename; module.paths ??= CJSModule._nodeModulePaths(
// dirname(filename)), for the resolution of the re-exports.
func (t *esmTranslators) defaultPaths(module, filename js.Value) error {
	const fn = "cjsPreparseModuleExports"
	r := t.m.r
	cur, err := module.Get("filename")
	if err != nil {
		return err
	}
	if cur.IsNullish() {
		t.f.at(fn, 382, 12)
		if err := goutil.Set(r, module, t.m.str("filename"), filename); err != nil {
			return err
		}
	}
	if cur, err = module.Get("paths"); err != nil || !cur.IsNullish() {
		return err
	}
	paths, err := goutil.Get(r, t.cjsModule, t.m.str("_nodeModulePaths"))
	if err != nil {
		return err
	}
	t.f.at(fn, 383, 49)
	dir, err := r.Call(t.dirname, js.Value{}, filename)
	if err != nil {
		return err
	}
	t.f.at(fn, 383, 32)
	if paths, err = t.call(paths, "CJSModule._nodeModulePaths", t.cjsModule, dir); err != nil {
		return err
	}
	t.f.at(fn, 383, 12)
	return goutil.Set(r, module, t.m.str("paths"), paths)
}

// reexport is preparse's loop body for reexports[i]: the names of the CommonJS module it resolves
// to added to names, or nothing when it does not resolve.
func (t *esmTranslators) reexport(module, names, filename, reexports js.Value, i int) error {
	const fn = "cjsPreparseModuleExports"
	r := t.m.r
	t.f.at(fn, 386, 7)
	if err := t.log("Preparsing re-exports of '", filename, "'"); err != nil {
		return err
	}
	re, err := reexports.GetIndex(int64(i))
	if err != nil {
		return err
	}
	t.f.at(fn, 391, 43)
	res, err := r.Call(t.resolveForCJSWithHooks, js.Value{}, re, module, r.Bool(false))
	var format, resolved js.Value
	if err == nil {
		if format, err = goutil.Destructure(r, res, "format", "resolveForCJSWithHooks(...)"); err == nil {
			resolved, err = res.Get("filename")
		}
	}
	if err != nil {
		e, ok := goutil.Thrown(err)
		if !ok {
			return err
		}
		t.f.at(fn, 393, 9)
		return t.log("Failed to resolve '", re, "', skipping", e)
	}
	ok := is(format, "commonjs")
	if !ok {
		t.f.at(fn, 398, 25)
		id, err := t.invoke(t.builtinModule, "normalizeRequirableId", "BuiltinModule.normalizeRequirableId", resolved)
		if err != nil {
			return err
		}
		if !id.ToBoolean() {
			t.f.at(fn, 398, 60)
			ext, err := r.Call(t.findLongestRegisteredExtension, js.Value{}, resolved)
			if err != nil {
				return err
			}
			ok = is(ext, ".js")
		}
	}
	if !ok {
		return nil
	}
	t.f.at(fn, 399, 48)
	_, reexportNames, err := t.preparse(resolved, js.Value{}, format)
	if err != nil {
		return err
	}
	t.f.at(fn, 400, 28)
	return r.ForOf(reexportNames, func(name js.Value) error {
		t.f.at(fn, 401, 23)
		_, err := t.invoke(names, "add", "exportNames.add", name)
		return err
	})
}

// builtinStrategy is the builtin translator: the ESM facade of a node: builtin.
func (t *esmTranslators) builtinStrategy(c js.FunctionCall) (out js.Value, err error) {
	const fn = "builtinStrategy"
	r := t.m.r
	url := c.Argument(0)
	err = t.f.method(fn, 413, 3, c.This, t.builtinFn, func() error {
		if err := t.log("Translating BuiltinModule ", url, ""); err != nil {
			return err
		}
		t.f.at(fn, 415, 14)
		id, err := r.Call(t.strSlice, js.Value{}, url, r.Number(5))
		if err != nil {
			return err
		}
		t.f.at(fn, 416, 18)
		module, err := r.Call(t.loadBuiltinModule, js.Value{}, id, url)
		if err != nil {
			return err
		}
		t.f.at(fn, 417, 12)
		if _, err := t.invoke(t.cjsCache, "set", "cjsCache.set", url, module); err != nil {
			return err
		}
		t.f.at(fn, 418, 8)
		node, err := t.startsWith(url, "node:")
		if err != nil {
			return err
		}
		if !node || !module.ToBoolean() {
			t.f.at(fn, 419, 11)
			e, err := r.Construct(t.errUnknownBuiltinModule, js.Value{}, url)
			if err != nil {
				return err
			}
			return r.Throw(e)
		}
		t.f.at(fn, 421, 3)
		if err := t.log("Loading BuiltinModule ", url, ""); err != nil {
			return err
		}
		t.f.at(fn, 422, 17)
		out, err = t.invoke(module, "getESMFacade", "module.getESMFacade")
		return err
	})
	return out, err
}

// jsonStrategy is the json translator: a module whose default export is the parsed JSON, shared
// with the CommonJS cache for a file: URL with no query or fragment.
func (t *esmTranslators) jsonStrategy(c js.FunctionCall) (out js.Value, err error) {
	const fn = "jsonStrategy"
	r := t.m.r
	url, source := c.Argument(0), c.Argument(1)
	err = t.f.method(fn, 427, 3, c.This, t.jsonFn, func() error {
		if _, err := r.Call(t.assertBufferSource, js.Value{}, source, r.Bool(true), t.m.str("load")); err != nil {
			return err
		}
		t.f.at(fn, 428, 3)
		if err := t.log("Loading JSONModule ", url, ""); err != nil {
			return err
		}
		t.f.at(fn, 429, 20)
		file, err := t.startsWith(url, "file:")
		if err != nil {
			return err
		}
		pathname := t.m.null
		if file {
			t.f.at(fn, 430, 5)
			if pathname, err = r.Call(t.fileURLToPath, js.Value{}, url); err != nil {
				return err
			}
		}
		should := pathname.ToBoolean()
		for _, p := range []struct {
			col int
			s   string
		}{{18, "?"}, {56, "#"}} {
			if !should {
				break
			}
			t.f.at(fn, 433, p.col)
			has, err := r.Call(t.strIncludes, js.Value{}, url, t.m.str(p.s))
			if err != nil {
				return err
			}
			should = !has.ToBoolean()
		}
		modulePath := pathname
		if should && t.isWindows.ToBoolean() {
			t.f.at(fn, 438, 7)
			if modulePath, err = r.Call(t.strReplaceAll, js.Value{}, pathname, t.m.str("/"), t.m.str(`\`)); err != nil {
				return err
			}
		}
		var done bool
		if should {
			if out, done, err = t.jsonCached(url, modulePath, 439, 442); err != nil || done {
				return err
			}
		}
		t.f.at(fn, 447, 12)
		if source, err = r.Call(t.stringify, js.Value{}, source); err != nil {
			return err
		}
		if should {
			if out, done, err = t.jsonCached(url, modulePath, 453, 456); err != nil || done {
				return err
			}
		}
		t.f.at(fn, 462, 31)
		exports, err := r.Call(t.stripBOM, js.Value{}, source)
		if err == nil {
			t.f.at(fn, 462, 21)
			exports, err = r.Call(t.jsonParse, js.Value{}, exports)
		}
		if err != nil {
			e, ok := goutil.Thrown(err)
			if !ok {
				return err
			}
			return t.withPath(fn, 472, 19, 9, url, e)
		}
		module, err := t.m.object(js.Value{}, "exports", exports, "loaded", r.Bool(true))
		if err != nil {
			return err
		}
		if should {
			t.f.at(fn, 476, 15)
			cache, err := t.cjsModule.Get("_cache")
			if err != nil {
				return err
			}
			t.f.at(fn, 476, 21)
			if err := goutil.Set(r, cache, modulePath, module); err != nil {
				return err
			}
		}
		t.f.at(fn, 478, 12)
		if _, err := t.invoke(t.cjsCache, "set", "cjsCache.set", url, module); err != nil {
			return err
		}
		d, err := t.data(module, url)
		if err != nil {
			return err
		}
		cb, err := t.jsonEval.New(d)
		if err != nil {
			return err
		}
		return t.newWrap(fn, 479, 10, url, cb, &out)
	})
	return out, err
}

// jsonCached is the JSON module of what the CommonJS cache holds for modulePath once loaded, its
// _cache read on line and its ModuleWrap made on wline.
func (t *esmTranslators) jsonCached(url, modulePath js.Value, line, wline int) (out js.Value, done bool, err error) {
	const fn = "jsonStrategy"
	module, err := t.cache(fn, line, 24, line, 30, modulePath)
	if err != nil || module.IsNullish() {
		return js.Value{}, false, err
	}
	loaded, err := module.Get("loaded")
	if err != nil || !loaded.ToBoolean() {
		return js.Value{}, false, err
	}
	exports, err := module.Get("exports")
	if err != nil {
		return js.Value{}, false, err
	}
	d, err := t.data(exports)
	if err != nil {
		return js.Value{}, false, err
	}
	cb, err := t.jsonCachedEval.New(d)
	if err != nil {
		return js.Value{}, false, err
	}
	return out, true, t.newWrap(fn, wline, 14, url, cb, &out)
}

// newWrap is new ModuleWrap(url, undefined, ['default'], cb) at line:col of fn, into out.
func (t *esmTranslators) newWrap(fn string, line, col int, url, cb js.Value, out *js.Value) error {
	r := t.m.r
	names, err := r.NewArray(t.m.str("default"))
	if err != nil {
		return err
	}
	t.f.at(fn, line, col)
	*out, err = r.Construct(t.moduleWrap, js.Value{}, url, js.Value{}, names, cb)
	return err
}

// jsonCachedEvaluate is the callback of the JSON module of a cached CommonJS module.
func (t *esmTranslators) jsonCachedEvaluate(c js.FunctionCall) (js.Value, error) {
	exports, err := c.Data.GetInternalField(0)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, t.f.method("", 443, 14, c.This, js.Value{}, func() error {
		_, err := t.invoke(c.This, "setExport", "this.setExport", t.m.str("default"), exports)
		return err
	})
}

// jsonEvaluate is the JSON module's callback: its default export the module's exports.
func (t *esmTranslators) jsonEvaluate(c js.FunctionCall) (js.Value, error) {
	const fn = ""
	r := t.m.r
	d, err := fields(c.Data, 2)
	if err != nil {
		return js.Value{}, err
	}
	module, url := d[0], d[1]
	return js.Value{}, t.f.method(fn, 480, 5, c.This, js.Value{}, func() error {
		if err := t.log("Parsing JSONModule ", url, ""); err != nil {
			return err
		}
		set, err := goutil.Get(r, c.This, t.m.str("setExport"))
		if err != nil {
			return err
		}
		exports, err := goutil.Get(r, module, t.m.str("exports"))
		if err != nil {
			return err
		}
		t.f.at(fn, 481, 10)
		_, err = t.call(set, "this.setExport", c.This, t.m.str("default"), exports)
		return err
	})
}

// wasmStrategy is the wasm translator, an async function: a module of the compiled WebAssembly
// module's exports, instantiated with its imports when evaluated.
func (t *esmTranslators) wasmStrategy(c js.FunctionCall) (js.Value, error) {
	const fn = ""
	r := t.m.r
	url, source, this := c.Argument(0).Keep(), c.Argument(1).Keep(), c.This.Keep()
	return t.m.callAsync(t.f.site(fn, 487, 3), this, t.wasmFn, func(a asyncCall) error {
		if _, err := r.Call(t.emitExperimentalWarning, js.Value{}, t.m.str("Importing WebAssembly modules")); err != nil {
			return err
		}
		t.f.at(fn, 489, 3)
		if _, err := r.Call(t.assertBufferSource, js.Value{}, source, r.Bool(false), t.m.str("load")); err != nil {
			return err
		}
		t.f.at(fn, 491, 3)
		if err := t.log("Translating WASMModule ", url, ""); err != nil {
			return err
		}
		compile, err := goutil.Get(r, t.webAssembly, t.m.str("compile"))
		if err != nil {
			return t.wasmCaught(err, url)
		}
		t.f.at(fn, 498, 34)
		p, err := t.call(compile, "WebAssembly.compile", t.webAssembly, source)
		if err != nil {
			return t.wasmCaught(err, url)
		}
		return a.await(p, t.f.site(fn, 498, 16), this, func(ok bool, v js.Value) error {
			if !ok {
				return t.withPath(fn, 500, 19, 9, url, v)
			}
			compiled := v
			imports, err := t.wasmNames("imports", 505, 44, 7, compiled, t.importModule)
			if err != nil {
				return err
			}
			exports, err := t.wasmNames("exports", 508, 42, 5, compiled, t.exportName)
			if err != nil {
				return err
			}
			t.f.at(fn, 511, 31)
			create, err := builtin.Require(r, "internal/modules/esm/create_dynamic_module")
			if err != nil {
				return err
			}
			d, err := t.data(compiled)
			if err != nil {
				return err
			}
			evaluate, err := t.wasmEval.New(d)
			if err != nil {
				return err
			}
			t.f.at(fn, 513, 10)
			res, err := t.call(create, "createDynamicModule", js.Value{}, imports, exports, url, evaluate)
			if err != nil {
				return err
			}
			t.f.at(fn, 518, 6)
			module, err := goutil.Get(r, res, t.m.str("module"))
			if err != nil {
				return err
			}
			return a.ret(module)
		})
	})
}

// wasmCaught is the catch of the try around the compile, for what threw before its await.
func (t *esmTranslators) wasmCaught(err error, url js.Value) error {
	e, ok := goutil.Thrown(err)
	if !ok {
		return err
	}
	return t.withPath("", 500, 19, 9, url, e)
}

// wasmNames is ArrayPrototypeMap(WebAssembly.Module[which](compiled), pick), which called at
// line:col and the map at line:mcol.
func (t *esmTranslators) wasmNames(which string, line, col, mcol int, compiled, pick js.Value) (js.Value, error) {
	r := t.m.r
	module, err := goutil.Get(r, t.webAssembly, t.m.str("Module"))
	if err != nil {
		return js.Value{}, err
	}
	t.f.at("", line, col)
	list, err := t.invoke(module, which, "WebAssembly.Module."+which, compiled)
	if err != nil {
		return js.Value{}, err
	}
	t.f.at("", line, mcol)
	return r.Call(t.arrayMap, js.Value{}, list, pick)
}

// wasmEvaluate is the wasm module's evaluate: an instance of the compiled module, whose exports
// become the module's.
func (t *esmTranslators) wasmEvaluate(c js.FunctionCall) (js.Value, error) {
	const fn = ""
	r := t.m.r
	compiled, err := c.Data.GetInternalField(0)
	if err != nil {
		return js.Value{}, err
	}
	reflect := c.Argument(0)
	return js.Value{}, t.f.method(fn, 514, 25, c.This, js.Value{}, func() error {
		instance, err := goutil.Get(r, t.webAssembly, t.m.str("Instance"))
		if err != nil {
			return err
		}
		imports, err := goutil.Get(r, reflect, t.m.str("imports"))
		if err != nil {
			return err
		}
		t.f.at(fn, 514, 25)
		inst, err := r.Construct(instance, js.Value{}, compiled, imports)
		if err != nil {
			return err
		}
		exports, err := inst.Get("exports")
		if err != nil {
			return err
		}
		t.f.at(fn, 515, 24)
		keys, err := r.Call(t.objectKeys, js.Value{}, exports)
		if err != nil {
			return err
		}
		return r.ForOf(keys, func(name js.Value) error {
			slots, err := goutil.Get(r, reflect, t.m.str("exports"))
			if err != nil {
				return err
			}
			slot, err := goutil.Get(r, slots, name)
			if err != nil {
				return err
			}
			set, err := goutil.Get(r, slot, t.m.str("set"))
			if err != nil {
				return err
			}
			v, err := goutil.Get(r, exports, name)
			if err != nil {
				return err
			}
			t.f.at(fn, 516, 29)
			_, err = t.call(set, "reflect.exports[expt].set", slot, v)
			return err
		})
	})
}

// translateAddon is the addon translator: a module of an addon, which the CommonJS loader loads
// with dlopen when the module is evaluated.
func (t *esmTranslators) translateAddon(c js.FunctionCall) (out js.Value, err error) {
	const fn = "translateAddon"
	r := t.m.r
	url, source := c.Argument(0), c.Argument(1)
	err = t.f.method(fn, 523, 3, c.This, t.addonFn, func() error {
		if _, err := r.Call(t.emitExperimentalWarning, js.Value{}, t.m.str("Importing addons")); err != nil {
			return err
		}
		if !source.IsNull() {
			t.f.at(fn, 528, 11)
			e, err := r.Construct(t.errInvalidReturnPropertyValue, js.Value{}, t.m.str("null"), t.m.str("load"),
				t.m.str("source"), source)
			if err != nil {
				return err
			}
			return r.Throw(e)
		}
		t.f.at(fn, 535, 3)
		if err := t.log("Translating addon ", url, ""); err != nil {
			return err
		}
		t.f.at(fn, 537, 10)
		out, err = t.createCJSNoSourceModuleWrap(url, c.Argument(2))
		return err
	})
	return out, err
}

// typeScript is the commonjs-typescript and module-typescript translators, the TypeScript stripped
// of its types and handed to the format's translator, at line on.
func (t *esmTranslators) typeScript(c js.FunctionCall, callee js.Value, format string, line int) (out js.Value, err error) {
	const fn = ""
	r := t.m.r
	url, source := c.Argument(0), c.Argument(1)
	err = t.f.method(fn, line, 3, c.This, callee, func() error {
		if _, err := r.Call(t.assertBufferSource, js.Value{}, source, r.Bool(true), t.m.str("load")); err != nil {
			return err
		}
		code, err := t.stripped(fn, line+1, 43, 16, source, url)
		if err != nil {
			return err
		}
		t.f.at(fn, line+2, 3)
		if err := t.log("Translating TypeScript ", url, ""); err != nil {
			return err
		}
		t.f.at(fn, line+3, 44)
		translator, err := t.invoke(t.translators, "get", "translators.get", t.m.str(format))
		if err != nil {
			return err
		}
		t.f.at(fn, line+3, 10)
		out, err = r.Call(t.functionCall, js.Value{}, translator, c.This, url, code, r.Bool(false))
		return err
	})
	return out, err
}

func (t *esmTranslators) commonjsTypeScript(c js.FunctionCall) (js.Value, error) {
	return t.typeScript(c, t.cjsTSFn, "commonjs", 542)
}

func (t *esmTranslators) moduleTypeScript(c js.FunctionCall) (js.Value, error) {
	return t.typeScript(c, t.moduleTSFn, "module", 550)
}
